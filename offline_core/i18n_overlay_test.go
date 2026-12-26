package offlinecore

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func strPtr(s string) *string { return &s }

// buildSyntheticEVSC creates a valid EVSC4.00 binary with non-dialogue opcodes,
// shared string offsets, Opcode 0x001F dialogue lines, and an optional debug trailer.
func buildSyntheticEVSC(bgName string, lines [][2]string, debugTrailer []byte) []byte {
	type cmdWord struct {
		tag uint32
		val uint32
	}
	var cmds []cmdWord
	var strBuf bytes.Buffer

	addStr := func(s string) uint32 {
		off := uint32(strBuf.Len())
		strBuf.WriteString(s)
		strBuf.WriteByte(0)
		for strBuf.Len()%4 != 0 {
			strBuf.WriteByte(0)
		}
		return off
	}

	// Opcode 0x0034 (BG load, argc=2: string + int)
	bgOff := addStr(bgName)
	cmds = append(cmds,
		cmdWord{evscTagOpcode, (2 << 16) | 0x0034},
		cmdWord{evscTagString, bgOff},
		cmdWord{0xFFFFFF01, 100},
	)

	// Shared empty string offset used by both non-0x001F and 0x001F instructions
	sharedEmptyOff := addStr("")
	cmds = append(cmds,
		cmdWord{evscTagOpcode, (1 << 16) | 0x0035},
		cmdWord{evscTagString, sharedEmptyOff},
	)

	// Opcode 0x001F dialogue lines (argc=4: speaker, text, int flag, voice cue)
	for idx, pair := range lines {
		var spkOff uint32
		if pair[0] == "" {
			spkOff = sharedEmptyOff
		} else {
			spkOff = addStr(pair[0])
		}
		txtOff := addStr(pair[1])
		cueOff := addStr("vo_test_" + string(rune('0'+idx)))
		cmds = append(cmds,
			cmdWord{evscTagOpcode, (4 << 16) | evscOpDialogue},
			cmdWord{evscTagString, spkOff},
			cmdWord{evscTagString, txtOff},
			cmdWord{0xFFFFFF01, uint32(idx + 1)},
			cmdWord{evscTagString, cueOff},
		)
	}

	// Trailing non-dialogue opcode with UTF-8 string
	endTagOff := addStr("bgm_keep_verbatim_01")
	cmds = append(cmds,
		cmdWord{evscTagOpcode, (1 << 16) | 0x0036},
		cmdWord{evscTagString, endTagOff},
	)

	cmdOff := uint32(evscHeaderSize)
	cmdCnt := uint32(len(cmds))
	strOff := cmdOff + cmdCnt*8
	strSz := uint32(strBuf.Len())
	totalSz := strOff + strSz + uint32(len(debugTrailer))
	var dbgOff, dbgEnd, dbgStrOff uint32
	if len(debugTrailer) > 0 {
		dbgOff = strOff + strSz
		dbgEnd = totalSz
		dbgStrOff = dbgOff + 4
	} else {
		dbgEnd = totalSz
	}

	var out bytes.Buffer
	var hdr [evscHeaderSize]byte
	copy(hdr[0:8], evscMagic)
	binary.LittleEndian.PutUint32(hdr[8:12], cmdOff)
	binary.LittleEndian.PutUint32(hdr[12:16], cmdCnt)
	binary.LittleEndian.PutUint32(hdr[16:20], strOff)
	binary.LittleEndian.PutUint32(hdr[20:24], strSz)
	binary.LittleEndian.PutUint32(hdr[24:28], totalSz)
	binary.LittleEndian.PutUint32(hdr[28:32], dbgOff)
	binary.LittleEndian.PutUint32(hdr[32:36], dbgEnd)
	binary.LittleEndian.PutUint32(hdr[36:40], dbgStrOff)
	binary.LittleEndian.PutUint32(hdr[40:44], 2048)
	out.Write(hdr[:])
	for _, c := range cmds {
		var cw [8]byte
		binary.LittleEndian.PutUint32(cw[0:4], c.tag)
		binary.LittleEndian.PutUint32(cw[4:8], c.val)
		out.Write(cw[:])
	}
	out.Write(strBuf.Bytes())
	out.Write(debugTrailer)
	return out.Bytes()
}

type parsedEVSC struct {
	cmdOff    uint32
	cmdCnt    uint32
	strOff    uint32
	strSz     uint32
	totalSz   uint32
	dbgOff    uint32
	dbgEnd    uint32
	dbgStrOff uint32
	reqStack  uint32
	allStrs   []string
	dialogues [][2]string
	voices    []string
	tail      []byte
}

func parseSyntheticEVSC(t *testing.T, raw []byte) parsedEVSC {
	t.Helper()
	if len(raw) < evscHeaderSize || string(raw[0:8]) != evscMagic {
		t.Fatalf("invalid EVSC header len=%d", len(raw))
	}
	p := parsedEVSC{
		cmdOff:    binary.LittleEndian.Uint32(raw[8:12]),
		cmdCnt:    binary.LittleEndian.Uint32(raw[12:16]),
		strOff:    binary.LittleEndian.Uint32(raw[16:20]),
		strSz:     binary.LittleEndian.Uint32(raw[20:24]),
		totalSz:   binary.LittleEndian.Uint32(raw[24:28]),
		dbgOff:    binary.LittleEndian.Uint32(raw[28:32]),
		dbgEnd:    binary.LittleEndian.Uint32(raw[32:36]),
		dbgStrOff: binary.LittleEndian.Uint32(raw[36:40]),
		reqStack:  binary.LittleEndian.Uint32(raw[40:44]),
	}
	if int(p.totalSz) != len(raw) {
		t.Fatalf("totalSz=%d != len(raw)=%d", p.totalSz, len(raw))
	}
	if p.strSz%4 != 0 {
		t.Fatalf("strSz=%d not 4-byte aligned", p.strSz)
	}
	strBlob := raw[p.strOff : p.strOff+p.strSz]
	p.tail = raw[p.strOff+p.strSz:]
	getStr := func(off uint32) string {
		if off%4 != 0 {
			t.Fatalf("string offset %d not 4-byte aligned", off)
		}
		if int(off) >= len(strBlob) {
			t.Fatalf("string offset %d out of range %d", off, len(strBlob))
		}
		end := bytes.IndexByte(strBlob[off:], 0)
		if end < 0 {
			t.Fatalf("string at %d missing NUL terminator", off)
		}
		return string(strBlob[off : int(off)+end])
	}
	for i := uint32(0); i < p.cmdCnt; {
		off := int(p.cmdOff) + int(i)*8
		tag := binary.LittleEndian.Uint32(raw[off : off+4])
		val := binary.LittleEndian.Uint32(raw[off+4 : off+8])
		if tag == evscTagOpcode {
			op := val & 0xFFFF
			argc := (val >> 16) & 0xFFFF
			for a := uint32(0); a < argc; a++ {
				aOff := int(p.cmdOff) + int(i+1+a)*8
				at := binary.LittleEndian.Uint32(raw[aOff : aOff+4])
				av := binary.LittleEndian.Uint32(raw[aOff+4 : aOff+8])
				if at == evscTagString {
					p.allStrs = append(p.allStrs, getStr(av))
				}
			}
			if op == evscOpDialogue && argc >= 4 {
				s0 := getStr(binary.LittleEndian.Uint32(raw[int(p.cmdOff)+int(i+1)*8+4:]))
				s1 := getStr(binary.LittleEndian.Uint32(raw[int(p.cmdOff)+int(i+2)*8+4:]))
				s3 := getStr(binary.LittleEndian.Uint32(raw[int(p.cmdOff)+int(i+4)*8+4:]))
				p.dialogues = append(p.dialogues, [2]string{s0, s1})
				p.voices = append(p.voices, s3)
			}
			i += 1 + argc
		} else {
			i++
		}
	}
	return p
}

// buildTestMasterZip encrypts csvFiles (relPath -> rows) using pure Go ZipCrypto.
func buildTestMasterZip(t *testing.T, csvFiles map[string][][]string) []byte {
	t.Helper()
	pw := []byte(masterZipPassword)
	entries := make([]rawZipEntry, 0, len(csvFiles))
	for name, rows := range csvFiles {
		b, err := dumpCSVBytes(false, rows)
		if err != nil {
			t.Fatalf("dumpCSVBytes(%s): %v", name, err)
		}
		e, err := makeEncryptedRawZipEntry(name, b, pw)
		if err != nil {
			t.Fatalf("makeEncryptedRawZipEntry(%s): %v", name, err)
		}
		entries = append(entries, e)
	}
	return writeRawZipArchive(entries)
}

func makeMinimalOverlayWorkspace(t *testing.T, lang string) (*GameState, string, string) {
	t.Helper()
	root := t.TempDir()
	coreDir := filepath.Join(root, "core")
	saveDir := filepath.Join(root, "save")
	for _, sub := range []string{
		filepath.Join(coreDir, "generated", "master"),
		filepath.Join(coreDir, "generated", "seed"),
		filepath.Join(coreDir, "generated", "asset_union"),
		filepath.Join(coreDir, "locales", "zh-TW"),
	} {
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	// Official JA baseline Master ZIP
	jaMaster := buildTestMasterZip(t, map[string][][]string{
		"Version/Versions.csv": {
			{"バージョン"},
			{"Version"},
			{"5.1.0"},
		},
		"Character/Character.csv": {
			{"バージョン", "ID", "名前", "説明"},
			{"Version", "CharacterID", "CharacterName", "Explanation"},
			{"1.0.0", "Ch000100101", "アレン（マスター）", "風車村の青年"},
			{"4.5.0", "Ch016802106", "イゾルデ", "異界より来たりし騎士"},
			{"4.6.0", "Ch016802107", "トリスタン", "蒼の弓手"},
		},
		"Character/CharacterProfileText.csv": {
			{"バージョン", "ID", "IDX", "プロフィール"},
			{"Version", "CharacterID", "Index", "ProfileText"},
			{"4.5.0", "Ch016802106", "1", "王国の精鋭騎士プロフィール"},
		},
		"Engage/EngageSkill.csv": {
			{"バージョン", "ID", "効果説明", "前", "後"},
			{"Version", "CharacterID", "EffectDescription", "BeforeSkillGroupID", "AfterSkillGroupID"},
			{"4.5.0", "Ch016802106", "味方の物攻+20%", "100", "200"},
		},
		"ClassUp/ClassUpLevelParameter.csv": {
			{"バージョン", "CT", "ST", "LV", "名称", "効果"},
			{"Version", "CharacterType", "SoldierType", "Level", "ClassName", "EffectDescription"},
			{"4.5.0", "1", "1", "4", "グランドマスター", "攻撃時ダメージ+15%"},
		},
		"Skill/SkillListActive.csv": {
			{"V", "GID", "EGID", "IDX", "ST", "Main", "First", "Second"},
			{"Version", "SkillGroupId", "SkillEffectGroupingId", "SkillEffectIndex", "SkillSettingType", "MainSettingValue", "FirstSettingValue", "SecondSettingValue"},
			{"4.5.0", "5001", "1", "1", "2", "セイクリッドブレード", "", ""},
			{"4.5.0", "5001", "1", "2", "4", "敵単体に150%ダメージ", "150", ""},
			{"4.5.0", "5001", "1", "3", "20", "物攻アップ", "20", ""},
			{"4.5.0", "5001", "1", "4", "21", "特殊バフ説明", "", ""},
			{"4.5.0", "5001", "1", "5", "26", "光よ、切り裂け！", "", ""},
			{"4.5.0", "5001", "1", "6", "28", "物理攻撃上昇", "", ""},
		},
		"Skill/RandomSkillEffectSet.csv": {
			{"SID", "IDX", "ST", "M1", "V1"},
			{"SetId", "Index", "SkillSettingType", "FirstMainSettingValue", "FirstSettingValue"},
			{"Set9", "1", "20", "10", "魔攻+12%"},
		},
		"Tutorial/TutorialCommand.csv": {
			{"F", "TID", "Type", "Text"},
			{"Flag", "TutorialID", "TutorialCommandType", "Text"},
			{"True", "Tut_New", "7", "チュートリアル1行目"},
			{"True", "Tut_New", "7", "チュートリアル2行目"},
		},
		"GroundRule/DownloadTips.csv": {
			{"タイトル", "メッセージ"},
			{"Title", "Message"},
			{"新機能チップ", "詳細な遊び方の説明です"},
		},
	})

	// Official TW 4.3 baseline Master ZIP: Ch000100101 is officially translated; 4.5+ rows remain JP
	twMaster := buildTestMasterZip(t, map[string][][]string{
		"Version/Versions.csv": {
			{"バージョン"},
			{"Version"},
			{"5.1.0"},
		},
		"Character/Character.csv": {
			{"バージョン", "ID", "名前", "説明"},
			{"Version", "CharacterID", "CharacterName", "Explanation"},
			{"1.0.0", "Ch000100101", "艾倫（大師）", "來自風車村的青年"},
			{"4.5.0", "Ch016802106", "イゾルデ", "異界より来たりし騎士"},
			{"4.6.0", "Ch016802107", "トリスタン", "蒼の弓手"},
		},
		"Character/CharacterProfileText.csv": {
			{"バージョン", "ID", "IDX", "プロフィール"},
			{"Version", "CharacterID", "Index", "ProfileText"},
			{"4.5.0", "Ch016802106", "1", "王国の精鋭騎士プロフィール"},
		},
		"Engage/EngageSkill.csv": {
			{"バージョン", "ID", "効果説明", "前", "後"},
			{"Version", "CharacterID", "EffectDescription", "BeforeSkillGroupID", "AfterSkillGroupID"},
			{"4.5.0", "Ch016802106", "味方の物攻+20%", "100", "200"},
		},
		"ClassUp/ClassUpLevelParameter.csv": {
			{"バージョン", "CT", "ST", "LV", "名称", "効果"},
			{"Version", "CharacterType", "SoldierType", "Level", "ClassName", "EffectDescription"},
			{"4.5.0", "1", "1", "4", "グランドマスター", "攻撃時ダメージ+15%"},
		},
		"Skill/SkillListActive.csv": {
			{"V", "GID", "EGID", "IDX", "ST", "Main", "First", "Second"},
			{"Version", "SkillGroupId", "SkillEffectGroupingId", "SkillEffectIndex", "SkillSettingType", "MainSettingValue", "FirstSettingValue", "SecondSettingValue"},
			{"4.5.0", "5001", "1", "1", "2", "セイクリッドブレード", "", ""},
			{"4.5.0", "5001", "1", "2", "4", "敵単体に150%ダメージ", "150", ""},
			{"4.5.0", "5001", "1", "3", "20", "物攻アップ", "20", ""},
			{"4.5.0", "5001", "1", "4", "21", "特殊バフ説明", "", ""},
			{"4.5.0", "5001", "1", "5", "26", "光よ、切り裂け！", "", ""},
			{"4.5.0", "5001", "1", "6", "28", "物理攻撃上昇", "", ""},
		},
		"Skill/RandomSkillEffectSet.csv": {
			{"SID", "IDX", "ST", "M1", "V1"},
			{"SetId", "Index", "SkillSettingType", "FirstMainSettingValue", "FirstSettingValue"},
			{"Set9", "1", "20", "10", "魔攻+12%"},
		},
		"Tutorial/TutorialCommand.csv": {
			{"F", "TID", "Type", "Text"},
			{"Flag", "TutorialID", "TutorialCommandType", "Text"},
			{"True", "Tut_New", "7", "チュートリアル1行目"},
			{"True", "Tut_New", "7", "チュートリアル2行目"},
		},
		"GroundRule/DownloadTips.csv": {
			{"タイトル", "メッセージ"},
			{"Title", "Message"},
			{"新機能チップ", "詳細な遊び方の説明です"},
		},
	})

	_ = os.WriteFile(filepath.Join(coreDir, "generated", "master", "master_ja.zip"), jaMaster, 0o644)
	_ = os.WriteFile(filepath.Join(coreDir, "generated", "master", "master_zh_tw.zip"), twMaster, 0o644)
	_ = os.WriteFile(filepath.Join(coreDir, "generated", "master", "master_meta.json"), []byte(`{
  "version": "5.1.0",
  "languages": {
    "ja":    {"guid": "60000001-aaaa-4aaa-8aaa-000000000001", "zip_file": "master_ja.zip"},
    "zh-TW": {"guid": "60000002-bbbb-4bbb-8bbb-000000000002", "zip_file": "master_zh_tw.zip"},
    "en":    {"guid": "60000003-cccc-4ccc-8ccc-000000000003", "zip_file": "master_en.zip"}
  }
}`), 0o644)

	masterLoadJA := `{
  "result": {
    "master_gacha": {
      "gacha_group": [
        {"gacha_group_id": "NPick00001", "name": "公式ガチャ", "description": "公式説明", "gacha_tab_name": "tab_off", "button_id": "btn_1", "button_setting": {"cost": 3000}, "is_free": false},
        {"gacha_group_id": "NPick00297", "name": "イゾルデピックアップ", "description": "新キャラ登場！", "gacha_tab_name": "イゾルデタブ", "button_id": "btn_297", "button_setting": {"cost": 3000}, "is_free": false},
        {"gacha_group_id": "NPick00298", "name": "トリスタンピックアップ", "description": "蒼の弓手登場！", "gacha_tab_name": "トリスタンタブ", "button_id": "btn_298", "button_setting": {"cost": 3000}, "is_free": false}
      ],
      "first_basic_table": [
        {"sheet_type": 2, "reward_item_id": "Ch000100101", "name": "アレン（マスター）"},
        {"sheet_type": 2, "reward_item_id": "Ch016802106", "name": "イゾルデ"},
        {"sheet_type": 2, "reward_item_id": "Ch016802106", "name": ""}
      ]
    },
    "master_reward": {}
  }
}`
	masterLoadTW := `{
  "result": {
    "master_gacha": {
      "gacha_group": [
        {"gacha_group_id": "NPick00001", "name": "官方限定轉蛋", "description": "官方既定說明", "gacha_tab_name": "官方頁籤", "button_id": "btn_1", "button_setting": {"cost": 3000}, "is_free": false},
        {"gacha_group_id": "NPick00297", "name": "イゾルデピックアップ", "description": "新キャラ登場！", "gacha_tab_name": "イゾルデタブ", "button_id": "btn_297", "button_setting": {"cost": 3000}, "is_free": false},
        {"gacha_group_id": "NPick00298", "name": "トリスタンピックアップ", "description": "蒼の弓手登場！", "gacha_tab_name": "トリスタンタブ", "button_id": "btn_298", "button_setting": {"cost": 3000}, "is_free": false}
      ],
      "first_basic_table": [
        {"sheet_type": 2, "reward_item_id": "Ch000100101", "name": "艾倫（大師）"},
        {"sheet_type": 2, "reward_item_id": "Ch016802106", "name": "イゾルデ"},
        {"sheet_type": 2, "reward_item_id": "Ch016802106", "name": ""}
      ]
    },
    "master_reward": {}
  }
}`
	_ = os.WriteFile(filepath.Join(coreDir, "generated", "seed", "master_load_ja.json"), []byte(masterLoadJA), 0o644)
	_ = os.WriteFile(filepath.Join(coreDir, "generated", "seed", "master_load_zh_tw.json"), []byte(masterLoadTW), 0o644)
	_ = os.WriteFile(filepath.Join(coreDir, "generated", "seed", "full_max_user_data.json"), []byte(`{"result":{"UserData":{"level":100,"name":"隊長","stamina":9999}}}`), 0o644)
	_ = os.WriteFile(filepath.Join(coreDir, "generated", "seed", "fresh_start_user_data.json"), []byte(`{"result":{"UserData":{"level":1,"name":"隊長","stamina":9999}}}`), 0o644)
	_ = os.WriteFile(filepath.Join(coreDir, "generated", "seed", "game_catalog.json"), []byte(`{}`), 0o644)
	_ = os.WriteFile(filepath.Join(coreDir, "locales", "zh-TW", "console.json"), []byte(`{"app_title":"LegecloX"}`), 0o644)

	gs, err := NewGameState(Options{
		Platform:       "winr",
		Port:           18080,
		CoreDataSource: coreDir,
		SaveDir:        saveDir,
		SysGameLang:    lang,
	})
	if err != nil {
		t.Fatalf("NewGameState failed: %v", err)
	}
	t.Cleanup(func() { _ = gs.Close() })
	return gs, coreDir, saveDir
}

func writePackGzFile(t *testing.T, path string, pack *TranslationPack) []byte {
	t.Helper()
	pack.recomputeStats()
	gz, err := encodePackGzip(pack)
	if err != nil {
		t.Fatalf("encodePackGzip: %v", err)
	}
	if err := writeAtomic(path, gz); err != nil {
		t.Fatalf("writeAtomic(%s): %v", path, err)
	}
	return gz
}

func TestFourTierPriorityAndAutoMode(t *testing.T) {
	// 1. Unit check for 4-tier single-key priority
	v, src := ResolveLayeredText("官方譯文", "社群譯文", "AI譯文", "日文原文", "ai")
	if v != "官方譯文" || src != SourceOfficial {
		t.Fatalf("tier 1 failed: got (%q, %v)", v, src)
	}
	v, src = ResolveLayeredText("", "社群譯文", "AI譯文", "日文原文", "ai")
	if v != "社群譯文" || src != SourceHuman {
		t.Fatalf("tier 2 (ai mode) failed: got (%q, %v)", v, src)
	}
	v, src = ResolveLayeredText("", "社群譯文", "AI譯文", "日文原文", "community")
	if v != "社群譯文" || src != SourceHuman {
		t.Fatalf("tier 2 (community mode) failed: got (%q, %v)", v, src)
	}
	v, src = ResolveLayeredText("", "", "AI譯文", "日文原文", "ai")
	if v != "AI譯文" || src != SourceAI {
		t.Fatalf("tier 3 (ai mode) failed: got (%q, %v)", v, src)
	}
	v, src = ResolveLayeredText("", "", "AI譯文", "日文原文", "community")
	if v != "日文原文" || src != SourceJP {
		t.Fatalf("community mode must not fall back to AI: got (%q, %v)", v, src)
	}
	v, src = ResolveLayeredText("", "社群譯文", "AI譯文", "日文原文", "official")
	if v != "日文原文" || src != SourceJP {
		t.Fatalf("official mode must apply 0 overrides: got (%q, %v)", v, src)
	}

	// 2. Auto-mode detection & physical layer isolation (bundled vs local & wrong-layer rejection)
	gs, coreDir, saveDir := makeMinimalOverlayWorkspace(t, "zh-TW")
	// Clear configured mode to exercise auto-detection fallback (no packs -> official, community -> community, ai -> ai).
	gs.mu.Lock()
	gs.Cfg.TranslationMode = ""
	gs.mu.Unlock()

	// Neither AI nor community pack installed -> auto mode = "official"
	st := gs.TranslationStatus()
	if st.Mode != "official" || st.AIPack.Installed || st.CommunityPack.Installed {
		t.Fatalf("expected official mode with no packs, got %+v", st)
	}

	// Poison community file with layer="ai": MUST be rejected on load!
	writePackGzFile(t, filepath.Join(saveDir, "translations", "community_zh_tw.lctrans.gz"), &TranslationPack{
		Schema:  "legeclo_pack_v1",
		Layer:   "ai",
		Lang:    "zh-TW",
		Version: "poison-1",
		Gacha:   map[string]GachaGroupOverlay{"NPick00297": {Name: "毒化AI"}},
	})
	gs.I18n.Reload("zh-TW")
	st = gs.TranslationStatus()
	if st.CommunityPack.Installed || st.Mode != "official" {
		t.Fatalf("poisoned layer=ai inside community file must be rejected: %+v", st)
	}

	// Valid community pack (layer="human") -> auto mode = "community"
	writePackGzFile(t, filepath.Join(saveDir, "translations", "community_zh_tw.lctrans.gz"), &TranslationPack{
		Schema:  "legeclo_pack_v1",
		Layer:   "human",
		Lang:    "zh-TW",
		Version: "comm-v1",
		Gacha:   map[string]GachaGroupOverlay{"NPick00297": {Name: "社群名稱"}},
	})
	gs.I18n.Reload("zh-TW")
	st = gs.TranslationStatus()
	if !st.CommunityPack.Installed || st.CommunityPack.Source != "local" || st.Mode != "community" {
		t.Fatalf("expected auto mode=community, got %+v", st)
	}

	// Bundled AI pack in CoreFS -> auto mode switches to "ai" with source="bundled"
	writePackGzFile(t, filepath.Join(coreDir, "generated", "translations", "ai_zh_tw.lctrans.gz"), &TranslationPack{
		Schema:  "legeclo_pack_v1",
		Layer:   "ai",
		Lang:    "zh-TW",
		Version: "ai-bundled-v1",
		Gacha:   map[string]GachaGroupOverlay{"NPick00298": {Name: "AI內嵌名稱"}},
	})
	gs.I18n.Reload("zh-TW")
	st = gs.TranslationStatus()
	if !st.AIPack.Installed || st.AIPack.Source != "bundled" || st.AIPack.Version != "ai-bundled-v1" || st.Mode != "ai" {
		t.Fatalf("expected bundled AI pack & auto mode=ai, got %+v", st)
	}

	// Local AI pack overrides bundled AI pack
	writePackGzFile(t, filepath.Join(saveDir, "translations", "ai_zh_tw.lctrans.gz"), &TranslationPack{
		Schema:  "legeclo_pack_v1",
		Layer:   "ai",
		Lang:    "zh-TW",
		Version: "ai-local-v2",
		Gacha:   map[string]GachaGroupOverlay{"NPick00298": {Name: "AI本地名稱"}},
	})
	gs.I18n.Reload("zh-TW")
	st = gs.TranslationStatus()
	if st.AIPack.Source != "local" || st.AIPack.Version != "ai-local-v2" {
		t.Fatalf("expected local AI pack priority over bundled, got %+v", st.AIPack)
	}

	// Language "ja" always returns supported=false, mode=official, 0 overrides
	gs.mu.Lock()
	gs.Cfg.Language = "ja"
	gs.mu.Unlock()
	stJA := gs.TranslationStatus()
	if stJA.Supported || stJA.Mode != "official" || stJA.Coverage.AIEntries != 0 || stJA.Coverage.HumanEntries != 0 {
		t.Fatalf("ja must be unsupported with 0 overrides: %+v", stJA)
	}
}

func TestEVSCPatchRoundTripSentinelsAndHTTP(t *testing.T) {
	trailer := []byte{0xDE, 0xAD, 0xBE, 0xEF, 0x01, 0x02, 0x03, 0x04, 'D', 'B', 'G', 0x00}
	orig := buildSyntheticEVSC("bg_castle_night", [][2]string{
		{"イゾルデ", "ここから先は危険よ！"},
		{"", "（静寂が訪れる……とても長い日本語のセリフテキストをここに入れて短縮テストも兼ねる）"},
		{"アレン", "そのまま残る3行目。"},
	}, trailer)
	origParsed := parseSyntheticEVSC(t, orig)

	// Direct PatchEVSCBinary check: ord 0 = human (\uE002), ord 1 = AI (\uE001), ord 2 untouched
	patched, changed, err := PatchEVSCBinary(orig, map[int]ResolvedScenarioLine{
		0: {Speaker: "伊索德", HasSpeaker: true, Text: "前方非常危險，請小心！", HasText: true, Source: SourceHuman},
		1: {Speaker: "", HasSpeaker: true, Text: "（一片寂靜。）", HasText: true, Source: SourceAI},
	})
	if err != nil || !changed {
		t.Fatalf("PatchEVSCBinary failed: changed=%v err=%v", changed, err)
	}
	got := parseSyntheticEVSC(t, patched)

	// Verify header delta math & verbatim debug trailer
	delta := int64(got.strSz) - int64(origParsed.strSz)
	if int64(got.totalSz) != int64(origParsed.totalSz)+delta {
		t.Fatalf("totalSz delta mismatch: orig=%d got=%d delta=%d", origParsed.totalSz, got.totalSz, delta)
	}
	if int64(got.dbgOff) != int64(origParsed.dbgOff)+delta ||
		int64(got.dbgEnd) != int64(origParsed.dbgEnd)+delta ||
		int64(got.dbgStrOff) != int64(origParsed.dbgStrOff)+delta {
		t.Fatalf("debug offsets delta mismatch: orig=(%d,%d,%d) got=(%d,%d,%d) delta=%d",
			origParsed.dbgOff, origParsed.dbgEnd, origParsed.dbgStrOff,
			got.dbgOff, got.dbgEnd, got.dbgStrOff, delta)
	}
	if !bytes.Equal(got.tail, trailer) {
		t.Fatalf("debug trailer mutated: got=%x want=%x", got.tail, trailer)
	}
	if got.reqStack != 2048 || got.cmdOff != 44 || got.cmdCnt != origParsed.cmdCnt {
		t.Fatalf("header metadata unexpectedly changed")
	}

	// Non-0x001F strings preserved verbatim
	if got.allStrs[0] != "bg_castle_night" || got.allStrs[1] != "" || got.allStrs[len(got.allStrs)-1] != "bgm_keep_verbatim_01" {
		t.Fatalf("non-0x001F strings mutated: %+v", got.allStrs)
	}
	// Dialogue lines: speaker NEVER has sentinel; text has \uE002 (human) / \uE001 (AI); ord 2 untouched
	if got.dialogues[0][0] != "伊索德" || got.dialogues[0][1] != "\uE002前方非常危險，請小心！" {
		t.Fatalf("ord 0 mismatch: %q / %q", got.dialogues[0][0], got.dialogues[0][1])
	}
	if got.dialogues[1][0] != "" || got.dialogues[1][1] != "\uE001（一片寂靜。）" {
		t.Fatalf("ord 1 mismatch: %q / %q", got.dialogues[1][0], got.dialogues[1][1])
	}
	if got.dialogues[2][0] != "アレン" || got.dialogues[2][1] != "そのまま残る3行目。" {
		t.Fatalf("ord 2 must stay untouched: %q / %q", got.dialogues[2][0], got.dialogues[2][1])
	}
	for i := 0; i < 3; i++ {
		if got.voices[i] != origParsed.voices[i] {
			t.Fatalf("voice cue %d mutated: %q != %q", i, got.voices[i], origParsed.voices[i])
		}
	}

	// HTTP endpoint POST /offline/i18n/evsc?id=sc_test_01
	gs, _, saveDir := makeMinimalOverlayWorkspace(t, "zh-TW")
	writePackGzFile(t, filepath.Join(saveDir, "translations", "ai_zh_tw.lctrans.gz"), &TranslationPack{
		Schema:  "legeclo_pack_v1",
		Layer:   "ai",
		Lang:    "zh-TW",
		Version: "ai-evsc-1",
		Scenarios: map[string]map[string]ScenarioLineOverlay{
			"sc_test_01": {
				"0": {Speaker: strPtr("AI伊索德"), Text: strPtr("AI第0句")},
				"1": {Speaker: strPtr(""), Text: strPtr("AI第1句")},
			},
		},
	})
	writePackGzFile(t, filepath.Join(saveDir, "translations", "community_zh_tw.lctrans.gz"), &TranslationPack{
		Schema:  "legeclo_pack_v1",
		Layer:   "human",
		Lang:    "zh-TW",
		Version: "comm-evsc-1",
		Scenarios: map[string]map[string]ScenarioLineOverlay{
			"sc_test_01": {
				"0": {Speaker: strPtr("社群伊索德"), Text: strPtr("社群優先第0句")},
			},
		},
	})
	gs.I18n.Reload("zh-TW")
	h := gs.NewHandler()

	// 1) Auto mode ("ai"): ord 0 gets community (\uE002), ord 1 gets AI (\uE001), explicit Content-Length
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/offline/i18n/evsc?id=sc_test_01", bytes.NewReader(orig)))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if cl := rec.Header().Get("Content-Length"); cl == "" {
		t.Fatalf("missing Content-Length header on EVSC 200 response")
	}
	pAI := parseSyntheticEVSC(t, rec.Body.Bytes())
	if pAI.dialogues[0][0] != "社群伊索德" || pAI.dialogues[0][1] != "\uE002社群優先第0句" {
		t.Fatalf("HTTP ai mode ord 0 should prefer community: %+v", pAI.dialogues[0])
	}
	if pAI.dialogues[1][1] != "\uE001AI第1句" {
		t.Fatalf("HTTP ai mode ord 1 should use AI sentinel: %+v", pAI.dialogues[1])
	}

	// 2) Unknown scenario ID -> 204
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/offline/i18n/evsc?id=sc_missing", bytes.NewReader(orig)))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("unknown scenario expected 204, got %d", rec.Code)
	}

	// 3) Invalid EVSC magic -> 204
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/offline/i18n/evsc?id=sc_test_01", strings.NewReader("NOT_AN_EVSC_FILE")))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("invalid EVSC expected 204, got %d", rec.Code)
	}

	// 4) Community mode: only ord 0 patched, ord 1 stays original JP
	gs.mu.Lock()
	gs.Cfg.TranslationMode = "community"
	gs.mu.Unlock()
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/offline/i18n/evsc?id=sc_test_01", bytes.NewReader(orig)))
	if rec.Code != http.StatusOK {
		t.Fatalf("community mode expected 200, got %d", rec.Code)
	}
	pComm := parseSyntheticEVSC(t, rec.Body.Bytes())
	if pComm.dialogues[0][1] != "\uE002社群優先第0句" || pComm.dialogues[1][1] != origParsed.dialogues[1][1] {
		t.Fatalf("community mode mismatch: %+v", pComm.dialogues)
	}

	// 5) Official mode -> 204
	gs.mu.Lock()
	gs.Cfg.TranslationMode = "official"
	gs.mu.Unlock()
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/offline/i18n/evsc?id=sc_test_01", bytes.NewReader(orig)))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("official mode expected 204, got %d", rec.Code)
	}

	// 6) ja language -> 204 even if mode is ai
	gs.mu.Lock()
	gs.Cfg.Language = "ja"
	gs.Cfg.TranslationMode = "ai"
	gs.mu.Unlock()
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/offline/i18n/evsc?id=sc_test_01", bytes.NewReader(orig)))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("ja language expected 204, got %d", rec.Code)
	}
}

func TestZipCryptoMasterOverlayAndPythonRoundTrip(t *testing.T) {
	gs, _, saveDir := makeMinimalOverlayWorkspace(t, "zh-TW")

	// AI pack tries to cover official Ch000100101 (must be ignored!) + 4.5+ untranslated entries across all rule kinds
	writePackGzFile(t, filepath.Join(saveDir, "translations", "ai_zh_tw.lctrans.gz"), &TranslationPack{
		Schema:  "legeclo_pack_v1",
		Layer:   "ai",
		Lang:    "zh-TW",
		Version: "ai-master-v1",
		Master: map[string]map[string]map[string]string{
			"Character/Character.csv": {
				"Ch000100101": {"CharacterName": "不該覆蓋官方", "Explanation": "不該覆蓋官方說明"},
				"Ch016802106": {"CharacterName": "伊索德", "Explanation": "來自異界的騎士"},
				"Ch016802107": {"CharacterName": "AI崔斯坦", "Explanation": "AI蒼之弓手"},
			},
			"Character/CharacterProfileText.csv": {
				"Ch016802106|1": {"ProfileText": "王國的精銳騎士簡介"},
			},
			"EngageSkill/EngageSkill.csv": { // alias path test
				"Ch016802106|100|200": {"EffectDescription": "我方物攻+20%"},
			},
			"ClassUp/ClassUpLevelParameter.csv": {
				"1|1|4": {"ClassName": "大宗師", "EffectDescription": "攻擊時傷害+15%"},
			},
			"Skill/SkillListActive.csv": {
				"5001|1|1|2":  {"MainSettingValue": "聖潔之刃"},
				"5001|1|2|4":  {"MainSettingValue": "對單體敵人造成150%傷害", "FirstSettingValue": "999"}, // FirstSettingValue is numeric -> must NOT change
				"5001|1|3|20": {"MainSettingValue": "物攻提升", "FirstSettingValue": "不應覆蓋數值"},
				"5001|1|4|21": {"MainSettingValue": "特殊增益效果"},
				"5001|1|5|26": {"MainSettingValue": "光啊，斬裂吧！"},
				"5001|1|6|28": {"MainSettingValue": "物理攻擊上升"},
			},
			"Skill/RandomSkillEffectSet.csv": {
				"Set9|1|20": {"FirstSettingValue": "魔攻+12%"},
			},
			"Tutorial/TutorialCommand.csv": {
				"Tut_New#1": {"Text": "教學第二行"},
			},
			"GroundRule/DownloadTips.csv": {
				"#0": {"Title": "新功能提示", "Message": "詳細玩法說明"},
			},
		},
	})

	// Community human pack overrides Ch016802107 (must win over AI and carry ZERO AI badge!)
	writePackGzFile(t, filepath.Join(saveDir, "translations", "community_zh_tw.lctrans.gz"), &TranslationPack{
		Schema:  "legeclo_pack_v1",
		Layer:   "human",
		Lang:    "zh-TW",
		Version: "comm-master-v1",
		Master: map[string]map[string]map[string]string{
			"Character/Character.csv": {
				"Ch016802107": {"CharacterName": "社群崔斯坦", "Explanation": "社群精校蒼之弓手"},
			},
		},
	})
	gs.I18n.Reload("zh-TW")

	uuidV4Re := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	h := gs.NewHandler()

	// Check GUID across official / community / ai modes via /v1/master_data/get_version & /v1/master/check
	getGUID := func(path string) string {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s returned %d", path, rec.Code)
		}
		var out struct {
			Result struct {
				GUID string `json:"MasterDataVersionGuid"`
			} `json:"result"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		return out.Result.GUID
	}

	guidAI := getGUID("/v1/master_data/get_version")
	guidAICheck := getGUID("/v1/master/check")
	if guidAI != guidAICheck || !uuidV4Re.MatchString(guidAI) {
		t.Fatalf("invalid AI overlay GUID: get_version=%q check=%q", guidAI, guidAICheck)
	}
	if guidAI == "60000002-bbbb-4bbb-8bbb-000000000002" {
		t.Fatalf("AI overlay GUID must differ from pure official GUID")
	}

	// Serve overlay master ZIP by GUID and verify cache file creation
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/master/"+guidAI+".zip", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /master/%s.zip returned %d", guidAI, rec.Code)
	}
	aiZipBytes := rec.Body.Bytes()
	cacheMatches, _ := filepath.Glob(filepath.Join(saveDir, "cache", "master_overlay_zh_tw_ai_*.zip"))
	if len(cacheMatches) != 1 {
		t.Fatalf("expected 1 cached AI master zip, found %v", cacheMatches)
	}

	// Switch to community mode -> GUID changes & old cache zip cleaned up after build
	gs.mu.Lock()
	gs.Cfg.TranslationMode = "community"
	gs.mu.Unlock()
	guidComm := getGUID("/v1/master_data/get_version")
	if guidComm == guidAI || guidComm == "60000002-bbbb-4bbb-8bbb-000000000002" || !uuidV4Re.MatchString(guidComm) {
		t.Fatalf("community GUID mismatch: comm=%q ai=%q", guidComm, guidAI)
	}
	_, _, _, err := gs.GetOrBuildOverlayMasterZip("zh-TW")
	if err != nil {
		t.Fatalf("GetOrBuildOverlayMasterZip(community) failed: %v", err)
	}
	allCaches, _ := filepath.Glob(filepath.Join(saveDir, "cache", "master_overlay_zh_tw_*.zip"))
	if len(allCaches) != 1 || !strings.Contains(filepath.Base(allCaches[0]), "_community_") {
		t.Fatalf("old cache file was not cleaned up: %v", allCaches)
	}

	// Official mode restores pure official GUID
	gs.mu.Lock()
	gs.Cfg.TranslationMode = "official"
	gs.mu.Unlock()
	guidOff := getGUID("/v1/master_data/get_version")
	if guidOff != "60000002-bbbb-4bbb-8bbb-000000000002" {
		t.Fatalf("official mode must return official GUID, got %q", guidOff)
	}

	// Verify real Python3 stdlib zipfile password decryption on Go-generated ZipCrypto archive!
	zipOutPath := filepath.Join(t.TempDir(), "overlay_ai_test.zip")
	if err := os.WriteFile(zipOutPath, aiZipBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	pyScript := `
import csv, io, json, sys, zipfile
pw = b"ajR%Lv3x-_6W$c@E"
out = {}
with zipfile.ZipFile(sys.argv[1], "r") as zf:
    for name in sorted(zf.namelist()):
        raw = zf.read(name, pwd=pw)
        rows = list(csv.reader(io.StringIO(raw.decode("utf-8-sig"))))
        out[name] = rows
print(json.dumps(out, ensure_ascii=False))
`
	cmd := exec.Command("python3", "-c", pyScript, zipOutPath)
	pyOut, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("python3 zipfile decryption failed: %v\noutput: %s", err, string(pyOut))
	}
	var parsed map[string][][]string
	if err := json.Unmarshal(pyOut, &parsed); err != nil {
		t.Fatalf("decode python output: %v", err)
	}

	// Assert Version/Versions.csv untouched
	if parsed["Version/Versions.csv"][2][0] != "5.1.0" {
		t.Fatalf("Versions.csv corrupted: %+v", parsed["Version/Versions.csv"])
	}
	// Assert Character.csv: official protected, AI short name zero badge, AI explanation plain badge, community wins with zero badge
	ch := parsed["Character/Character.csv"]
	if ch[2][2] != "艾倫（大師）" || ch[2][3] != "來自風車村的青年" {
		t.Fatalf("official existing translation was overwritten: %+v", ch[2])
	}
	if ch[3][2] != "伊索德" || ch[3][3] != "來自異界的騎士 [AI機翻]" {
		t.Fatalf("AI character mismatch: %+v", ch[3])
	}
	if ch[4][2] != "社群崔斯坦" || ch[4][3] != "社群精校蒼之弓手" {
		t.Fatalf("community character must beat AI with zero badge: %+v", ch[4])
	}
	// ProfileText -> plain text badge
	if parsed["Character/CharacterProfileText.csv"][2][3] != "王國的精銳騎士簡介 [AI機翻]" {
		t.Fatalf("ProfileText mismatch: %+v", parsed["Character/CharacterProfileText.csv"][2])
	}
	// EngageSkill & ClassUp EffectDescription -> RichText badge; ClassName -> zero badge
	if parsed["Engage/EngageSkill.csv"][2][2] != "我方物攻+20% <color=#6B9BD2>[AI機翻]</color>" {
		t.Fatalf("EngageSkill mismatch: %+v", parsed["Engage/EngageSkill.csv"][2])
	}
	cu := parsed["ClassUp/ClassUpLevelParameter.csv"][2]
	if cu[4] != "大宗師" || cu[5] != "攻擊時傷害+15% <color=#6B9BD2>[AI機翻]</color>" {
		t.Fatalf("ClassUp mismatch: %+v", cu)
	}
	// SkillListActive: st=2 no badge, st=4/20/21/28 RichText badge, st=26 plain badge, numeric cells untouched
	sk := parsed["Skill/SkillListActive.csv"]
	if sk[2][5] != "聖潔之刃" {
		t.Fatalf("Skill st=2 short name must not have badge: %q", sk[2][5])
	}
	if sk[3][5] != "對單體敵人造成150%傷害 <color=#6B9BD2>[AI機翻]</color>" || sk[3][6] != "150" {
		t.Fatalf("Skill st=4 mismatch or numeric mutated: %+v", sk[3])
	}
	if sk[4][5] != "物攻提升 <color=#6B9BD2>[AI機翻]</color>" || sk[4][6] != "20" {
		t.Fatalf("Skill st=20 mismatch or numeric mutated: %+v", sk[4])
	}
	if sk[5][5] != "特殊增益效果 <color=#6B9BD2>[AI機翻]</color>" {
		t.Fatalf("Skill st=21 mismatch: %q", sk[5][5])
	}
	if sk[6][5] != "光啊，斬裂吧！ [AI機翻]" {
		t.Fatalf("Skill st=26 must use plain badge: %q", sk[6][5])
	}
	if sk[7][5] != "物理攻擊上升 <color=#6B9BD2>[AI機翻]</color>" {
		t.Fatalf("Skill st=28 must use RichText badge: %q", sk[7][5])
	}
	// RandomSkillEffectSet st=20 -> RichText badge
	if parsed["Skill/RandomSkillEffectSet.csv"][2][4] != "魔攻+12% <color=#6B9BD2>[AI機翻]</color>" {
		t.Fatalf("RandomSkillEffectSet mismatch: %+v", parsed["Skill/RandomSkillEffectSet.csv"][2])
	}
	// TutorialCommand grouped ordinal key
	tc := parsed["Tutorial/TutorialCommand.csv"]
	if tc[2][3] != "チュートリアル1行目" || tc[3][3] != "教學第二行 [AI機翻]" {
		t.Fatalf("TutorialCommand mismatch: r2=%+v r3=%+v", tc[2], tc[3])
	}
	// DownloadTips row index key
	dt := parsed["GroundRule/DownloadTips.csv"][2]
	if dt[0] != "新功能提示" || dt[1] != "詳細玩法說明 [AI機翻]" {
		t.Fatalf("DownloadTips mismatch: %+v", dt)
	}
}

func TestMasterLoadMemoryOverlay(t *testing.T) {
	gs, _, saveDir := makeMinimalOverlayWorkspace(t, "zh-TW")

	writePackGzFile(t, filepath.Join(saveDir, "translations", "ai_zh_tw.lctrans.gz"), &TranslationPack{
		Schema:  "legeclo_pack_v1",
		Layer:   "ai",
		Lang:    "zh-TW",
		Version: "ai-ml-1",
		Master: map[string]map[string]map[string]string{
			"Character/Character.csv": {
				"Ch000100101": {"CharacterName": "不該覆蓋艾倫"},
				"Ch016802106": {"CharacterName": "伊索德"},
			},
		},
		Gacha: map[string]GachaGroupOverlay{
			"NPick00001": {Name: "不該覆蓋官方轉蛋", Description: "不該覆蓋官方說明", TabName: "不該覆蓋"},
			"NPick00297": {Name: "伊索德精選轉蛋", Description: "新角色登場！", TabName: "伊索德精選"},
			"NPick00298": {Name: "AI崔斯坦轉蛋", Description: "AI弓手登場！", TabName: "AI崔斯坦"},
		},
	})
	writePackGzFile(t, filepath.Join(saveDir, "translations", "community_zh_tw.lctrans.gz"), &TranslationPack{
		Schema:  "legeclo_pack_v1",
		Layer:   "human",
		Lang:    "zh-TW",
		Version: "comm-ml-1",
		Gacha: map[string]GachaGroupOverlay{
			"NPick00298": {Name: "社群崔斯坦轉蛋", Description: "社群精校弓手登場！", TabName: "社群頁籤"},
		},
	})
	gs.I18n.Reload("zh-TW")
	h := gs.NewHandler()

	fetchML := func() map[string]any {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/master/load_master_data", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("load_master_data returned %d", rec.Code)
		}
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out["result"].(map[string]any)["master_gacha"].(map[string]any)
	}

	mg := fetchML()
	ggs := mg["gacha_group"].([]any)
	g0 := ggs[0].(map[string]any)
	g1 := ggs[1].(map[string]any)
	g2 := ggs[2].(map[string]any)

	// Official gacha protected & button_id/button_setting untouched
	if g0["name"] != "官方限定轉蛋" || g0["description"] != "官方既定說明" || g0["gacha_tab_name"] != "官方頁籤" {
		t.Fatalf("official gacha overwritten: %+v", g0)
	}
	if g1["button_id"] != "btn_297" || g1["button_setting"].(map[string]any)["cost"].(float64) != 3000 {
		t.Fatalf("button_id/button_setting mutated: %+v", g1)
	}
	// AI gacha: name/tab_name zero prefix, description has \n<color=#6B9BD2>[AI機翻]</color>
	if g1["name"] != "伊索德精選轉蛋" || g1["gacha_tab_name"] != "伊索德精選" {
		t.Fatalf("AI gacha short names should have zero prefix: %+v", g1)
	}
	if g1["description"] != "新角色登場！\n<color=#6B9BD2>[AI機翻]</color>" {
		t.Fatalf("AI gacha description mismatch: %q", g1["description"])
	}
	// Community gacha wins over AI and has zero AI tag
	if g2["name"] != "社群崔斯坦轉蛋" || g2["gacha_tab_name"] != "社群頁籤" || g2["description"] != "社群精校弓手登場！" {
		t.Fatalf("community gacha mismatch: %+v", g2)
	}
	// first_basic_table linked with Character.csv: official protected, untranslated updated, empty stays empty
	fbt := mg["first_basic_table"].([]any)
	if fbt[0].(map[string]any)["name"] != "艾倫（大師）" {
		t.Fatalf("official first_basic_table name overwritten: %+v", fbt[0])
	}
	if fbt[1].(map[string]any)["name"] != "伊索德" {
		t.Fatalf("untranslated first_basic_table name not updated: %+v", fbt[1])
	}
	if fbt[2].(map[string]any)["name"] != "" {
		t.Fatalf("empty first_basic_table name must remain empty: %+v", fbt[2])
	}

	// Switch to official mode -> cache key changes, returns raw official JSON
	gs.mu.Lock()
	gs.Cfg.TranslationMode = "official"
	gs.mu.Unlock()
	mgOff := fetchML()
	if mgOff["gacha_group"].([]any)[1].(map[string]any)["name"] != "イゾルデピックアップ" {
		t.Fatalf("official mode should bypass overlay cache")
	}
}

func TestConsoleTranslationsAPIsAndLayerGuard(t *testing.T) {
	gs, _, saveDir := makeMinimalOverlayWorkspace(t, "zh-TW")
	h := gs.NewHandler()

	// 1. GET /console/api/status embeds translation_mode, translations & default zh-TW community URL
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18590/console/api/status", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("console status failed: %d", rec.Code)
	}
	var cStatus map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &cStatus)
	if cStatus["translation_mode"] != "ai" {
		t.Fatalf("expected default translation_mode=ai, got %v", cStatus["translation_mode"])
	}
	transObj, ok := cStatus["translations"].(map[string]any)
	if !ok {
		t.Fatalf("missing translations object in /console/api/status")
	}
	if transObj["community_url"] != DefaultCommunityTransURL {
		t.Fatalf("expected default zh-TW community_url=%q, got %v", DefaultCommunityTransURL, transObj["community_url"])
	}
	if got := DefaultConfig("zh-TW", "zh-TW").CommunityTransURL; got != DefaultCommunityTransURL {
		t.Fatalf("DefaultConfig(zh-TW) CommunityTransURL=%q, want %q", got, DefaultCommunityTransURL)
	}
	if got := DefaultConfig("ja", "ja").CommunityTransURL; got != "" {
		t.Fatalf("DefaultConfig(ja) CommunityTransURL=%q, want empty", got)
	}
	if got := DefaultConfig("en", "en").CommunityTransURL; got != DefaultCommunityTransURLEn {
		t.Fatalf("DefaultConfig(en) CommunityTransURL=%q, want %q", got, DefaultCommunityTransURLEn)
	}

	// 2. POST /console/api/translations/sync with explicitly cleared URL -> 400 COMMUNITY_URL_NOT_CONFIGURED
	gs.mu.Lock()
	gs.Cfg.CommunityTransURL = ""
	gs.mu.Unlock()
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/translations/sync", strings.NewReader(`{}`)))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "COMMUNITY_URL_NOT_CONFIGURED") {
		t.Fatalf("expected 400 COMMUNITY_URL_NOT_CONFIGURED, got %d %s", rec.Code, rec.Body.String())
	}

	// 3. Remote sync server: rejects AI pack, rejects bad sha256, accepts valid human pack
	aiGz, _ := encodePackGzip(&TranslationPack{
		Schema: "legeclo_pack_v1", Layer: "ai", Lang: "zh-TW", Version: "bad-ai",
		Gacha: map[string]GachaGroupOverlay{"NPick00297": {Name: "非法AI"}},
	})
	commPack := &TranslationPack{
		Schema: "legeclo_pack_v1", Layer: "human", Lang: "zh-TW", Version: "sync-v1",
		Stats: TranslationPackStats{TotalMissingBaseline: 33933},
		Gacha: map[string]GachaGroupOverlay{"NPick00297": {Name: "同步社群轉蛋"}},
	}
	commPack.recomputeStats()
	commGz, _ := encodePackGzip(commPack)
	commSum := sha256.Sum256(commGz)
	commSHA := hex.EncodeToString(commSum[:])

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ai.gz":
			_, _ = w.Write(aiGz)
		case "/comm.gz":
			_, _ = w.Write(commGz)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// Reject layer=ai on sync
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/translations/sync",
		strings.NewReader(`{"url":"`+srv.URL+`/ai.gz"}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("sync must reject layer=ai, got %d %s", rec.Code, rec.Body.String())
	}

	// Reject sha256 mismatch
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/translations/sync",
		strings.NewReader(`{"url":"`+srv.URL+`/comm.gz","sha256":"0000000000000000000000000000000000000000000000000000000000000000"}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("sync must reject sha256 mismatch, got %d %s", rec.Code, rec.Body.String())
	}

	// Accept valid human sync with matching sha256
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/translations/sync",
		strings.NewReader(`{"url":"`+srv.URL+`/comm.gz","sha256":"`+commSHA+`"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("valid sync failed: %d %s", rec.Code, rec.Body.String())
	}
	var st TranslationStatusResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &st)
	if !st.CommunityPack.Installed || st.CommunityPack.Version != "sync-v1" || st.Mode != "ai" {
		t.Fatalf("unexpected status after sync: %+v", st)
	}

	// 4. POST /console/api/translations/import:
	// 4a. Reject AI pack uploaded to default ?layer=community
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/translations/import", bytes.NewReader(aiGz)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("import must reject AI pack into community layer: %d %s", rec.Code, rec.Body.String())
	}
	// 4b. Reject AI single-file legeclo_trans_v1 into community layer
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/translations/import?layer=community",
		strings.NewReader(`{"schema":"legeclo_trans_v1","layer":"ai","lang":"zh-TW","category":"scenario","file_id":"sc_1","entries":{}}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("import must reject AI single-file into community layer: %d %s", rec.Code, rec.Body.String())
	}
	// 4c. Reject human pack into ?layer=ai
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/translations/import?layer=ai", bytes.NewReader(commGz)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("import must reject human pack into AI layer: %d %s", rec.Code, rec.Body.String())
	}

	// 4d. Multipart upload of valid AI pack into ?layer=ai
	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	fw, _ := mw.CreateFormFile("file", "ai_zh_tw.lctrans.gz")
	_, _ = fw.Write(aiGz)
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/translations/import?layer=ai", &mpBuf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("multipart AI import failed: %d %s", rec.Code, rec.Body.String())
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &st)
	if !st.AIPack.Installed || st.AIPack.Version != "bad-ai" || st.Mode != "ai" {
		t.Fatalf("unexpected status after multipart AI import: %+v", st)
	}

	// 4e. Single-file legeclo_trans_v1 (scenario) merges cleanly into existing community pack
	singleTrans := `{
  "schema": "legeclo_trans_v1",
  "layer": "community",
  "lang": "zh-TW",
  "category": "scenario",
  "file_id": "sc_translator_test",
  "entries": {
    "evsc:sc_translator_test#0000": {
      "ord": 0,
      "speaker_jp": "イゾルデ",
      "speaker_tw": "伊索德",
      "jp": "テスト",
      "tw": "譯者即時測試句",
      "status": "reviewed"
    }
  }
}`
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/translations/import?layer=community",
		strings.NewReader(singleTrans)))
	if rec.Code != http.StatusOK {
		t.Fatalf("single-file legeclo_trans_v1 import failed: %d %s", rec.Code, rec.Body.String())
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &st)
	// Must retain earlier synced gacha entry AND add the new scenario line!
	if st.CommunityPack.GachaFields != 1 || st.CommunityPack.ScenarioLines != 1 || st.CommunityPack.ScenarioFiles != 1 {
		t.Fatalf("single-file merge lost previous entries or missed new ones: %+v", st.CommunityPack)
	}

	// 5. POST /console/api/translations/mode persists to config.json and rejects invalid mode
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/translations/mode", strings.NewReader(`{"mode":"bogus"}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid mode, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/translations/mode", strings.NewReader(`{"mode":"community"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("mode switch to community failed: %d %s", rec.Code, rec.Body.String())
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &st)
	if st.Mode != "community" || st.ConfiguredMode != "community" || st.Coverage.AIEntries != 0 || st.Coverage.HumanEntries != 2 {
		t.Fatalf("unexpected status after mode=community: %+v", st)
	}
	// Verify persistence in config.json
	cfgBytes, err := os.ReadFile(filepath.Join(saveDir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var savedCfg Config
	if err := json.Unmarshal(cfgBytes, &savedCfg); err != nil {
		t.Fatal(err)
	}
	if savedCfg.TranslationMode != "community" {
		t.Fatalf("config.json did not persist translation_mode: %+v", savedCfg)
	}
	if savedCfg.CommunityTransURL != srv.URL+"/comm.gz" {
		t.Fatalf("config.json did not preserve overridden community_trans_url: %+v", savedCfg)
	}
}

func TestReal410TableMasterOverlayAndSmokePacks(t *testing.T) {
	twPath := filepath.Join("..", "generated", "master", "master_zh_tw.zip")
	jaPath := filepath.Join("..", "generated", "master", "master_ja.zip")
	twBytes, err := os.ReadFile(twPath)
	if err != nil {
		t.Skip("generated/master/master_zh_tw.zip not present in workspace")
	}
	jaBytes, _ := os.ReadFile(jaPath)

	overrides := map[string]map[string]map[string]ResolvedCell{
		"Character/Character.csv": {
			"Ch000100101": {
				"CharacterName": {Value: "不應覆蓋艾倫", Source: SourceAI},
			},
			"Ch016802106": {
				"CharacterName": {Value: "伊索德", Source: SourceAI},
			},
		},
		"Character/CharacterProfileText.csv": {
			"Ch016802106|1": {
				"ProfileText": {Value: "來自異界的精銳騎士簡介。", Source: SourceAI},
			},
		},
	}

	outZip, applied, err := BuildOverlayMasterZip(twBytes, jaBytes, overrides)
	if err != nil {
		t.Fatalf("BuildOverlayMasterZip on real 410-CSV master failed: %v", err)
	}
	if applied < 2 {
		t.Fatalf("expected >= 2 applied cells on real master, got %d", applied)
	}

	tmpZip := filepath.Join(t.TempDir(), "real_overlay_410.zip")
	if err := os.WriteFile(tmpZip, outZip, 0o644); err != nil {
		t.Fatal(err)
	}

	pyVerify := `
import csv, io, json, sys, zipfile
pw = b"ajR%Lv3x-_6W$c@E"
with zipfile.ZipFile(sys.argv[1], "r") as zf:
    names = zf.namelist()
    # Verify all 410 entries decrypt cleanly with official ZipCrypto password
    for n in names:
        _ = zf.read(n, pwd=pw)
    ch = list(csv.reader(io.StringIO(zf.read("Character/Character.csv", pwd=pw).decode("utf-8-sig"))))
    pr = list(csv.reader(io.StringIO(zf.read("Character/CharacterProfileText.csv", pwd=pw).decode("utf-8-sig"))))
    ch_h, pr_h = ch[1], pr[1]
    cid_i, cn_i = ch_h.index("CharacterID"), ch_h.index("CharacterName")
    ch_map = {r[cid_i]: r[cn_i] for r in ch[2:] if len(r) > max(cid_i, cn_i)}
    p_cid, p_idx, p_txt = pr_h.index("CharacterID"), pr_h.index("Index"), pr_h.index("ProfileText")
    pr_map = {f"{r[p_cid]}|{r[p_idx]}": r[p_txt] for r in pr[2:] if len(r) > max(p_cid, p_idx, p_txt)}
    print(json.dumps({
        "count": len(names),
        "allen": ch_map.get("Ch000100101", ""),
        "isolde": ch_map.get("Ch016802106", ""),
        "isolde_prof": pr_map.get("Ch016802106|1", ""),
    }, ensure_ascii=False))
`
	cmd := exec.Command("python3", "-c", pyVerify, tmpZip)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("python3 full 410-CSV decrypt failed: %v\n%s", err, string(out))
	}
	var res struct {
		Count      int    `json:"count"`
		Allen      string `json:"allen"`
		Isolde     string `json:"isolde"`
		IsoldeProf string `json:"isolde_prof"`
	}
	if err := json.Unmarshal(out, &res); err != nil {
		t.Fatal(err)
	}
	if res.Count != 410 {
		t.Fatalf("expected 410 CSVs, got %d", res.Count)
	}
	if res.Allen != "艾倫（大師）" {
		t.Fatalf("official Ch000100101 was overwritten: %q", res.Allen)
	}
	if res.Isolde != "伊索德" {
		t.Fatalf("expected Ch016802106 short name without badge, got %q", res.Isolde)
	}
	if res.IsoldeProf != "來自異界的精銳騎士簡介。 [AI機翻]" {
		t.Fatalf("expected Ch016802106 ProfileText with plain AI badge, got %q", res.IsoldeProf)
	}

	// Bonus interop check if Phase A smoke packs from trans-repo exist in /tmp/legeclo_smoke_packs
	aiSmoke, errAI := os.ReadFile("/tmp/legeclo_smoke_packs/ai_zh_tw.lctrans.gz")
	commSmoke, errComm := os.ReadFile("/tmp/legeclo_smoke_packs/community_zh_tw.lctrans.gz")
	if errAI == nil && errComm == nil {
		pAI, err := decodePackBytes(aiSmoke)
		if err != nil || !isAILayer(pAI.Layer) {
			t.Fatalf("smoke ai_zh_tw.lctrans.gz failed decode/layer check: err=%v pack=%+v", err, pAI)
		}
		pComm, err := decodePackBytes(commSmoke)
		if err != nil || !isHumanLayer(pComm.Layer) {
			t.Fatalf("smoke community_zh_tw.lctrans.gz failed decode/layer check: err=%v pack=%+v", err, pComm)
		}
		if len(pAI.Scenarios) == 0 || len(pComm.Scenarios) == 0 {
			t.Fatalf("smoke packs missing scenario entries")
		}
	}
}

func TestEnglishCommunityTransURLSwitchAndClear(t *testing.T) {
	if got := DefaultCommunityTransURLForLang("zh-TW"); got != DefaultCommunityTransURL {
		t.Fatalf("DefaultCommunityTransURLForLang(zh-TW)=%q, want %q", got, DefaultCommunityTransURL)
	}
	if got := DefaultCommunityTransURLForLang("en"); got != DefaultCommunityTransURLEn {
		t.Fatalf("DefaultCommunityTransURLForLang(en)=%q, want %q", got, DefaultCommunityTransURLEn)
	}
	if got := DefaultCommunityTransURLForLang("ja"); got != "" {
		t.Fatalf("DefaultCommunityTransURLForLang(ja)=%q, want empty", got)
	}
	if got := DefaultConfig("en", "en").CommunityTransURL; got != DefaultCommunityTransURLEn {
		t.Fatalf("DefaultConfig(en) CommunityTransURL=%q, want %q", got, DefaultCommunityTransURLEn)
	}

	gs, coreDir, saveDir := makeMinimalOverlayWorkspace(t, "zh-TW")
	h := gs.NewHandler()

	// 1. zh-TW (default URL) -> en switches to DefaultCommunityTransURLEn even if caller sends old default URL
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/config",
		strings.NewReader(`{"language":"en","community_trans_url":"`+DefaultCommunityTransURL+`"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("switch zh-TW->en failed: %d %s", rec.Code, rec.Body.String())
	}
	if gs.Cfg.CommunityTransURL != DefaultCommunityTransURLEn {
		t.Fatalf("expected DefaultCommunityTransURLEn after zh-TW->en, got %q", gs.Cfg.CommunityTransURL)
	}

	// 2. en -> zh-TW switches back to DefaultCommunityTransURL when only language is sent
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/config",
		strings.NewReader(`{"language":"zh-TW"}`)))
	if rec.Code != http.StatusOK || gs.Cfg.CommunityTransURL != DefaultCommunityTransURL {
		t.Fatalf("expected DefaultCommunityTransURL after en->zh-TW, code=%d url=%q", rec.Code, gs.Cfg.CommunityTransURL)
	}

	// 3. Reload config.json with language="en" and old default zh-TW URL -> auto-updates to DefaultCommunityTransURLEn
	_ = gs.Close()
	cfgPath := filepath.Join(saveDir, "config.json")
	staleCfg := `{"language":"en","community_trans_url":"` + DefaultCommunityTransURL + `","translation_mode":"ai"}`
	if err := os.WriteFile(cfgPath, []byte(staleCfg), 0o644); err != nil {
		t.Fatal(err)
	}
	gs2, err := NewGameState(Options{
		Platform:       "winr",
		Port:           18590,
		CoreDataSource: coreDir,
		SaveDir:        saveDir,
		SysGameLang:    "en",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer gs2.Close()
	if gs2.Cfg.CommunityTransURL != DefaultCommunityTransURLEn {
		t.Fatalf("expected stale zh-TW default URL to update to EN default on load, got %q", gs2.Cfg.CommunityTransURL)
	}
	h2 := gs2.NewHandler()

	// 4. Custom URL is preserved across en <-> zh-TW switches
	customURL := "https://example.com/my_custom_pack.lctrans.gz"
	rec = httptest.NewRecorder()
	h2.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/translations/config",
		strings.NewReader(`{"community_trans_url":"`+customURL+`"}`)))
	if rec.Code != http.StatusOK || gs2.Cfg.CommunityTransURL != customURL {
		t.Fatalf("custom URL set failed: %d %q", rec.Code, gs2.Cfg.CommunityTransURL)
	}
	rec = httptest.NewRecorder()
	h2.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/config",
		strings.NewReader(`{"language":"zh-TW"}`)))
	if rec.Code != http.StatusOK || gs2.Cfg.CommunityTransURL != customURL {
		t.Fatalf("custom URL overwritten on en->zh-TW: code=%d url=%q", rec.Code, gs2.Cfg.CommunityTransURL)
	}

	// 5. Explicit clear is NOT refilled when switching zh-TW -> en
	rec = httptest.NewRecorder()
	h2.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/translations/config",
		strings.NewReader(`{"community_trans_url":""}`)))
	if rec.Code != http.StatusOK || !gs2.Cfg.CommunityTransURLCleared || gs2.Cfg.CommunityTransURL != "" {
		t.Fatalf("clear failed: code=%d url=%q cleared=%v", rec.Code, gs2.Cfg.CommunityTransURL, gs2.Cfg.CommunityTransURLCleared)
	}
	rec = httptest.NewRecorder()
	h2.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/config",
		strings.NewReader(`{"language":"en"}`)))
	if rec.Code != http.StatusOK || gs2.Cfg.CommunityTransURL != "" || !gs2.Cfg.CommunityTransURLCleared {
		t.Fatalf("cleared URL was refilled on zh-TW->en: code=%d url=%q cleared=%v", rec.Code, gs2.Cfg.CommunityTransURL, gs2.Cfg.CommunityTransURLCleared)
	}

	// 6. Full-config POST from ja with carried-over empty community_trans_url must auto-fill (not mark cleared)
	for _, tc := range []struct {
		target string
		want   string
	}{
		{"en", DefaultCommunityTransURLEn},
		{"zh-TW", DefaultCommunityTransURL},
	} {
		gsJA, _, _ := makeMinimalOverlayWorkspace(t, "ja")
		hJA := gsJA.NewHandler()
		rec = httptest.NewRecorder()
		hJA.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/config",
			strings.NewReader(`{"language":"`+tc.target+`","community_trans_url":""}`)))
		if rec.Code != http.StatusOK {
			t.Fatalf("ja->%s full POST failed: %d %s", tc.target, rec.Code, rec.Body.String())
		}
		if gsJA.Cfg.CommunityTransURL != tc.want || gsJA.Cfg.CommunityTransURLCleared {
			t.Fatalf("ja->%s full POST with empty URL must auto-fill: url=%q want=%q cleared=%v",
				tc.target, gsJA.Cfg.CommunityTransURL, tc.want, gsJA.Cfg.CommunityTransURLCleared)
		}

		// Explicitly clearing non-empty URL via /console/api/config MUST set CommunityTransURLCleared=true and stay empty
		rec = httptest.NewRecorder()
		hJA.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/config",
			strings.NewReader(`{"language":"`+tc.target+`","community_trans_url":""}`)))
		if rec.Code != http.StatusOK || gsJA.Cfg.CommunityTransURL != "" || !gsJA.Cfg.CommunityTransURLCleared {
			t.Fatalf("explicit clear on %s via /console/api/config failed: code=%d url=%q cleared=%v",
				tc.target, rec.Code, gsJA.Cfg.CommunityTransURL, gsJA.Cfg.CommunityTransURLCleared)
		}

		// Returning to ja and switching back with empty URL must preserve CommunityTransURLCleared=true
		rec = httptest.NewRecorder()
		hJA.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/config",
			strings.NewReader(`{"language":"ja","community_trans_url":""}`)))
		if rec.Code != http.StatusOK {
			t.Fatalf("switch back to ja failed: %d %s", rec.Code, rec.Body.String())
		}
		rec = httptest.NewRecorder()
		hJA.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/config",
			strings.NewReader(`{"language":"`+tc.target+`","community_trans_url":""}`)))
		if rec.Code != http.StatusOK || gsJA.Cfg.CommunityTransURL != "" || !gsJA.Cfg.CommunityTransURLCleared {
			t.Fatalf("previously cleared URL was refilled on ja->%s: code=%d url=%q cleared=%v",
				tc.target, rec.Code, gsJA.Cfg.CommunityTransURL, gsJA.Cfg.CommunityTransURLCleared)
		}
		_ = gsJA.Close()
	}

	// 7. Sanity check embedded console UI strips unchanged community_trans_url in saveConfig
	recUI := httptest.NewRecorder()
	h2.ServeHTTP(recUI, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18590/", nil))
	if recUI.Code != http.StatusOK || !strings.Contains(recUI.Body.String(), "delete cur.community_trans_url;") {
		t.Fatalf("console UI saveConfig missing delete cur.community_trans_url guard (code=%d)", recUI.Code)
	}
}

func TestEnglishSingleFileImportAndCommunityOnlyStatus(t *testing.T) {
	gs, coreDir, saveDir := makeMinimalOverlayWorkspace(t, "en")

	// Prepare EN official baseline master ZIP and master_load_en.json (4.5+ rows untranslated JP)
	enMaster := buildTestMasterZip(t, map[string][][]string{
		"Character/Character.csv": {
			{"バージョン", "ID", "名前", "説明"},
			{"Version", "CharacterID", "CharacterName", "Explanation"},
			{"1.0.0", "Ch000100101", "Allen (Master)", "Youth from the windmill village"},
			{"4.5.0", "Ch016802106", "イゾルデ", "異界より来たりし騎士"},
		},
	})
	if err := os.WriteFile(filepath.Join(coreDir, "generated", "master", "master_en.zip"), enMaster, 0o644); err != nil {
		t.Fatal(err)
	}
	masterLoadEN := `{
  "result": {
    "master_gacha": {
      "gacha_group": [
        {"gacha_group_id": "NPick00297", "name": "イゾルデピックアップ", "description": "新キャラ登場！", "gacha_tab_name": "イゾルデタブ", "button_id": "btn_297", "button_setting": {"cost": 3000}}
      ],
      "first_basic_table": [
        {"sheet_type": 2, "reward_item_id": "Ch016802106", "name": "イゾルデ"}
      ]
    }
  }
}`
	if err := os.WriteFile(filepath.Join(coreDir, "generated", "seed", "master_load_en.json"), []byte(masterLoadEN), 0o644); err != nil {
		t.Fatal(err)
	}

	if gs.Cfg.TranslationMode != "ai" {
		t.Fatalf("expected default TranslationMode=ai, got %q", gs.Cfg.TranslationMode)
	}
	h := gs.NewHandler()

	// 1. Direct mergeSingleTransIntoPack preference check (EN prefers speaker_en/en over speaker_tw/tw)
	directPack := &TranslationPack{Schema: "legeclo_pack_v1", Layer: "human", Lang: "en"}
	cnt, err := mergeSingleTransIntoPack(directPack, &singleTransFile{
		Schema:   "legeclo_trans_v1",
		Layer:    "community",
		Lang:     "en",
		Category: "scenario",
		FileID:   "sc_pref",
		Entries: map[string]json.RawMessage{
			"0": json.RawMessage(`{"ord":0,"speaker_tw":"TW名","speaker_en":"EN Name","tw":"TW文","en":"EN Line"}`),
			"1": json.RawMessage(`{"ord":1,"speaker_tw":"TW名","speaker_en":"","tw":"TW文","en":""}`),
			"2": json.RawMessage(`{"ord":2,"s":"ShortSpk","t":"ShortText"}`),
		},
	})
	if err != nil || cnt != 3 {
		t.Fatalf("mergeSingleTransIntoPack failed: cnt=%d err=%v", cnt, err)
	}
	if *directPack.Scenarios["sc_pref"]["0"].Speaker != "EN Name" || *directPack.Scenarios["sc_pref"]["0"].Text != "EN Line" {
		t.Fatalf("EN fields should win over TW: %+v", directPack.Scenarios["sc_pref"]["0"])
	}
	if *directPack.Scenarios["sc_pref"]["1"].Speaker != "" || *directPack.Scenarios["sc_pref"]["1"].Text != "" {
		t.Fatalf("explicit empty speaker_en/en should not fall back to TW: %+v", directPack.Scenarios["sc_pref"]["1"])
	}
	if *directPack.Scenarios["sc_pref"]["2"].Speaker != "ShortSpk" || *directPack.Scenarios["sc_pref"]["2"].Text != "ShortText" {
		t.Fatalf("short keys s/t fallback failed: %+v", directPack.Scenarios["sc_pref"]["2"])
	}

	// 2. HTTP import of scenario, master, and gacha legeclo_trans_v1 JSONs for lang="en"
	imports := []string{
		`{
  "schema": "legeclo_trans_v1",
  "layer": "community",
  "lang": "en",
  "category": "scenario",
  "file_id": "sc_en_01",
  "entries": {
    "evsc:sc_en_01#0000": {
      "ord": 0,
      "speaker_en": "Isolde",
      "en": "Watch your step ahead!"
    }
  }
}`,
		`{
  "schema": "legeclo_trans_v1",
  "layer": "community",
  "lang": "en",
  "category": "master",
  "entries": {
    "m1": {
      "csv_rel": "Character/Character.csv",
      "row_key": "Ch016802106",
      "col_name": "CharacterName",
      "en": "Isolde"
    },
    "m2": {
      "csv_rel": "Character/Character.csv",
      "row_key": "Ch016802106",
      "col_name": "Explanation",
      "en": "A knight from another world"
    }
  }
}`,
		`{
  "schema": "legeclo_trans_v1",
  "layer": "community",
  "lang": "en",
  "category": "gacha",
  "entries": {
    "g1": {
      "gacha_group_id": "NPick00297",
      "field": "name",
      "en": "Isolde Pickup"
    },
    "g2": {
      "gacha_group_id": "NPick00297",
      "field": "description",
      "en": "A new knight arrives!"
    },
    "g3": {
      "gacha_group_id": "NPick00297",
      "field": "gacha_tab_name",
      "en": "Isolde Tab"
    }
  }
}`,
	}
	for i, body := range imports {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/translations/import?layer=community", strings.NewReader(body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("EN import #%d failed: %d %s", i, rec.Code, rec.Body.String())
		}
	}

	commFile := filepath.Join(saveDir, "translations", "community_en.lctrans.gz")
	if _, err := os.Stat(commFile); err != nil {
		t.Fatalf("expected community_en.lctrans.gz to exist: %v", err)
	}

	// 3. Status check with TranslationMode="ai", community_en installed, no AI pack
	st := gs.TranslationStatus()
	if !st.Supported || st.Language != "en" || st.CommunityURL != DefaultCommunityTransURLEn {
		t.Fatalf("unexpected EN status header: %+v", st)
	}
	if !st.CommunityPack.Installed || st.CommunityPack.Source != "local" || st.AIPack.Installed {
		t.Fatalf("expected community installed & ai uninstalled: %+v", st)
	}
	if st.CommunityPack.ScenarioLines != 1 || st.CommunityPack.MasterCells != 2 || st.CommunityPack.GachaFields != 3 {
		t.Fatalf("unexpected EN community pack counts: %+v", st.CommunityPack)
	}
	if st.Coverage.HumanEntries != 6 || st.Coverage.AIEntries != 0 {
		t.Fatalf("unexpected EN coverage counts: %+v", st.Coverage)
	}

	// 4. Verify ResolveScenarioOverrides, ResolveMasterOverrides, and applyMasterLoadOverlayToRoot (zero [AI機翻])
	scOv := gs.I18n.ResolveScenarioOverrides("en", "ai", "sc_en_01")
	if scOv == nil || scOv[0].Speaker != "Isolde" || scOv[0].Text != "Watch your step ahead!" || scOv[0].Source != SourceHuman {
		t.Fatalf("ResolveScenarioOverrides(en) mismatch: %+v", scOv)
	}

	mOv, effMode, mHash := gs.I18n.ResolveMasterOverrides("en", "ai")
	if effMode != "ai" || mHash == "" {
		t.Fatalf("ResolveMasterOverrides(en) unexpected mode=%q hash=%q", effMode, mHash)
	}
	if cell := mOv["Character/Character.csv"]["Ch016802106"]["Explanation"]; cell.Value != "A knight from another world" || cell.Source != SourceHuman {
		t.Fatalf("ResolveMasterOverrides(en) cell mismatch: %+v", cell)
	}
	// Apply to real EN master CSV and confirm zero [AI機翻]
	builtEN, applied, err := BuildOverlayMasterZip(enMaster, nil, mOv)
	if err != nil || applied != 2 {
		t.Fatalf("BuildOverlayMasterZip(en) failed: applied=%d err=%v", applied, err)
	}
	if len(builtEN) == 0 {
		t.Fatalf("BuildOverlayMasterZip(en) returned empty zip")
	}
	if ApplyMasterAIMarker("Character/Character.csv", "Explanation", "", "A knight from another world", SourceHuman) != "A knight from another world" {
		t.Fatalf("human master marker must not append AI badge")
	}

	var root map[string]any
	if err := json.Unmarshal([]byte(masterLoadEN), &root); err != nil {
		t.Fatal(err)
	}
	_, _, gachaOv, charNames := gs.I18n.resolveMasterLoadOverrides("en", "ai")
	if !gs.I18n.applyMasterLoadOverlayToRoot(root, gachaOv, charNames) {
		t.Fatalf("applyMasterLoadOverlayToRoot(en) returned false")
	}
	mg := root["result"].(map[string]any)["master_gacha"].(map[string]any)
	g0 := mg["gacha_group"].([]any)[0].(map[string]any)
	if g0["name"] != "Isolde Pickup" || g0["description"] != "A new knight arrives!" || g0["gacha_tab_name"] != "Isolde Tab" {
		t.Fatalf("master_load EN gacha mismatch or unexpected AI badge: %+v", g0)
	}
	if strings.Contains(g0["description"].(string), "[AI機翻]") {
		t.Fatalf("community EN gacha description must not contain [AI機翻]: %q", g0["description"])
	}
	fb0 := mg["first_basic_table"].([]any)[0].(map[string]any)
	if fb0["name"] != "Isolde" {
		t.Fatalf("master_load EN first_basic_table mismatch: %+v", fb0)
	}
}
