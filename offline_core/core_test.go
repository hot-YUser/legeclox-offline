package offlinecore

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCoreDataFSZipAndGzip(t *testing.T) {
	tmp := t.TempDir()
	zp := filepath.Join(tmp, "core_data.zip")
	f, err := os.Create(zp)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)

	w1, _ := zw.Create("assets/offline_master/master_meta.json")
	_, _ = w1.Write([]byte(`{"version":"6.0.0","languages":{}}`))

	var gzBuf bytes.Buffer
	gw := gzip.NewWriter(&gzBuf)
	_, _ = gw.Write([]byte(`{"result":{"master_gacha":{"gacha_group":[]}}}`))
	_ = gw.Close()
	w2, _ := zw.Create("assets/offline_seed/master_load_ja.json.gz")
	_, _ = w2.Write(gzBuf.Bytes())

	w3, _ := zw.Create("assets/offline_locales/zh-TW/console.json")
	_, _ = w3.Write([]byte(`{"app_title":"傳奇四葉草 X"}`))
	_ = zw.Close()
	_ = f.Close()

	cfs, err := OpenCoreData(zp)
	if err != nil {
		t.Fatalf("OpenCoreData zip failed: %v", err)
	}
	defer cfs.Close()

	b1, err := cfs.ReadFile("master", "master_meta.json")
	if err != nil || !bytes.Contains(b1, []byte("6.0.0")) {
		t.Fatalf("master_meta read failed: %v %s", err, string(b1))
	}
	// Transparent .json -> .json.gz decompression
	b2, err := cfs.ReadFile("seed", "master_load_ja.json")
	if err != nil || !bytes.Contains(b2, []byte("master_gacha")) {
		t.Fatalf("transparent gz read failed: %v %s", err, string(b2))
	}
	b3, err := cfs.ReadFile("locales", "zh-TW/console.json")
	if err != nil || !bytes.Contains(b3, []byte("傳奇四葉草")) {
		t.Fatalf("locale read failed: %v %s", err, string(b3))
	}
}

func TestLcpackWriteUnpackAndPlatformPatch(t *testing.T) {
	tmp := t.TempDir()
	// Synthetic UnityFS payload with m_TargetPlatform=13 at offset 64
	payload := make([]byte, 128)
	copy(payload[0:], "UnityFS")
	copy(payload[52:], "2022.3.62f2\x00")
	binary.LittleEndian.PutUint32(payload[64:68], 13)

	rawBin := []byte("plain-non-unity-file-data")

	packPath := filepath.Join(tmp, "common-core.lcpack")
	sz, sha, err := WriteLcpack(packPath, "common-core", "common", []LcpackWriteItem{
		{RelPath: "sound/native/se/se_ui.acb.bytes", TargetDir: "common", RawBytes: payload, PlatOff: 64},
		{RelPath: "misc/info.txt", TargetDir: "common", RawBytes: rawBin, PlatOff: -1},
	})
	if err != nil {
		t.Fatalf("WriteLcpack failed: %v", err)
	}
	if sz <= 0 || len(sha) != 64 {
		t.Fatalf("unexpected size=%d sha=%s", sz, sha)
	}
	if err := VerifyFileSHA256(packPath, sha); err != nil {
		t.Fatalf("SHA256 verify failed: %v", err)
	}

	// Unpack for Windows (winr -> m_TargetPlatform must become 19)
	winOut := filepath.Join(tmp, "win_assets")
	n, err := UnpackLcpack(packPath, winOut, "winr", nil)
	if err != nil || n != 2 {
		t.Fatalf("UnpackLcpack winr failed: n=%d err=%v", n, err)
	}
	gotWin, err := os.ReadFile(filepath.Join(winOut, "common", "sound", "native", "se", "se_ui.acb.bytes"))
	if err != nil {
		t.Fatal(err)
	}
	if plat := binary.LittleEndian.Uint32(gotWin[64:68]); plat != 19 {
		t.Fatalf("expected winr m_TargetPlatform=19, got %d", plat)
	}

	// Unpack for Android (dgs -> m_TargetPlatform stays 13)
	andOut := filepath.Join(tmp, "and_assets")
	n, err = UnpackLcpack(packPath, andOut, "dgs", nil)
	if err != nil || n != 2 {
		t.Fatalf("UnpackLcpack dgs failed: n=%d err=%v", n, err)
	}
	gotAnd, err := os.ReadFile(filepath.Join(andOut, "common", "sound", "native", "se", "se_ui.acb.bytes"))
	if err != nil {
		t.Fatal(err)
	}
	if plat := binary.LittleEndian.Uint32(gotAnd[64:68]); plat != 13 {
		t.Fatalf("expected dgs m_TargetPlatform=13, got %d", plat)
	}
}

func TestPackManagerFullDownloadAndNoOnDemand(t *testing.T) {
	tmp := t.TempDir()
	packDir := filepath.Join(tmp, "remote")
	_ = os.MkdirAll(packDir, 0o755)

	// Build a >= 4.5 MiB pack to exercise 6-worker parallel HTTP Range download!
	bigPayload := bytes.Repeat([]byte("AB12CD34"), 600*1024) // ~4.8 MiB
	binary.LittleEndian.PutUint32(bigPayload[64:68], 13)
	p1Path := filepath.Join(packDir, "common-core.lcpack")
	p1Sz, p1Sha, err := WriteLcpack(p1Path, "common-core", "common", []LcpackWriteItem{
		{RelPath: "sound/native/se/se_ui.acb.bytes", TargetDir: "common", RawBytes: bigPayload, PlatOff: 64},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Build a second pack previously tagged "optional" + platform root & sentinel banner
	optPayload := []byte("optional-movie-bytes-12345678")
	p2Path := filepath.Join(packDir, "common-movie-adv-1.lcpack")
	p2Sz, p2Sha, err := WriteLcpack(p2Path, "common-movie-adv-1", "common", []LcpackWriteItem{
		{RelPath: "adv/movie/hs_test_01.usm.bytes", TargetDir: "common", RawBytes: optPayload, PlatOff: -1},
	})
	if err != nil {
		t.Fatal(err)
	}

	p3Path := filepath.Join(packDir, "winr-core.lcpack")
	p3Sz, p3Sha, err := WriteLcpack(p3Path, "winr-core", "winr", []LcpackWriteItem{
		{RelPath: "winr", TargetDir: "winr", RawBytes: []byte("root-manifest"), PlatOff: -1},
		{RelPath: "ui/gacha/banner/gch_sp99999.png", TargetDir: "winr", RawBytes: []byte("png"), PlatOff: -1},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Serve remote packs with standard http.FileServer (supports HEAD + Range!)
	srv := httptest.NewServer(http.FileServer(http.Dir(packDir)))
	defer srv.Close()

	// Minimal core data dir
	coreDir := filepath.Join(tmp, "core")
	_ = os.MkdirAll(filepath.Join(coreDir, "generated", "master"), 0o755)
	_ = os.MkdirAll(filepath.Join(coreDir, "generated", "seed"), 0o755)
	_ = os.MkdirAll(filepath.Join(coreDir, "generated", "asset_union"), 0o755)
	_ = os.MkdirAll(filepath.Join(coreDir, "locales", "zh-TW"), 0o755)
	_ = os.WriteFile(filepath.Join(coreDir, "generated", "master", "master_meta.json"), []byte(`{"version":"6.0.0","languages":{}}`), 0o644)
	_ = os.WriteFile(filepath.Join(coreDir, "generated", "seed", "full_max_user_data.json"), []byte(`{"result":{"UserData":{"id":1}}}`), 0o644)
	_ = os.WriteFile(filepath.Join(coreDir, "generated", "seed", "game_catalog.json"), []byte(`{}`), 0o644)
	_ = os.WriteFile(filepath.Join(coreDir, "locales", "zh-TW", "console.json"), []byte(`{}`), 0o644)

	manifest := LcpackManifest{
		Version:    1,
		AssetTag:   "v6.0-assets",
		ReleaseURL: srv.URL,
		Packs: []LcpackMeta{
			{ID: "common-core", File: "common-core.lcpack", Platform: "common", Tier: "common", Scope: "required", Label: "Core", Size: p1Sz, SHA256: p1Sha, FileCount: 1, Files: []string{"sound/native/se/se_ui.acb.bytes"}},
			{ID: "common-movie-adv-1", File: "common-movie-adv-1.lcpack", Platform: "common", Tier: "common", Scope: "optional", Label: "Movie", Size: p2Sz, SHA256: p2Sha, FileCount: 1, Files: []string{"adv/movie/hs_test_01.usm.bytes"}},
			{ID: "winr-core", File: "winr-core.lcpack", Platform: "winr", Tier: "winr", Scope: "required", Label: "Winr", Size: p3Sz, SHA256: p3Sha, FileCount: 2},
			{ID: "dgs-core", File: "dgs-core.lcpack", Platform: "dgs", Tier: "dgs", Scope: "required", Size: 123, SHA256: strings.Repeat("a", 64), FileCount: 1},
		},
	}
	mb, _ := json.Marshal(manifest)
	_ = os.WriteFile(filepath.Join(coreDir, "generated", "asset_union", "lcpack_manifest.json"), mb, 0o644)

	assetsOut := filepath.Join(tmp, "assets")
	saveOut := filepath.Join(tmp, "save")
	gs, err := NewGameState(Options{
		Platform:       "winr",
		Port:           18590,
		CoreDataSource: coreDir,
		AssetsRoot:     assetsOut,
		SaveDir:        saveOut,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer gs.Close()

	// 1. Before downloading, requesting a missing asset must NOT trigger on-demand fetch.
	h := gs.NewHandler()
	req := httptest.NewRequest(http.MethodGet, "/assets/winr/adv/movie/hs_test_01.usm.bytes", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 with on-demand download removed, got code=%d len=%d", rec.Code, rec.Body.Len())
	}

	// 2. Trigger StartDownload with legacy scope="required"; it must download ALL 3 applicable winr+common packs!
	totalWant := p1Sz + p2Sz + p3Sz
	if err := gs.Packs.StartDownload("required", []string{"common-core"}); err != nil {
		t.Fatalf("StartDownload failed: %v", err)
	}
	var prevOverall int64
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		st := gs.Packs.Status()
		if st.OverallDownloadedBytes < prevOverall {
			t.Fatalf("overall_downloaded_bytes regressed: prev=%d cur=%d state=%s", prevOverall, st.OverallDownloadedBytes, st.State)
		}
		prevOverall = st.OverallDownloadedBytes
		if st.State == "done" {
			break
		}
		if st.State == "error" {
			t.Fatalf("download error: %s", st.Error)
		}
		time.Sleep(15 * time.Millisecond)
	}
	st := gs.Packs.Status()
	if st.State != "done" || !st.Ready || !st.BaseReady || st.NeedsPrompt {
		t.Fatalf("unexpected download state: %+v", st)
	}
	if st.InstalledPacks != 3 || st.TotalPacks != 3 || st.CompletedPacks != 3 || st.QueuedPacks != 3 {
		t.Fatalf("unexpected pack counts: %+v", st)
	}
	if st.OverallDownloadedBytes != totalWant || st.OverallTotalBytes != totalWant || st.InstalledBytes != totalWant || st.RemainingBytes != 0 || st.ETASeconds != 0 {
		t.Fatalf("unexpected overall byte counters: %+v (want %d)", st, totalWant)
	}
	if st.DownloadedBytes != totalWant || st.TotalBytes != totalWant {
		t.Fatalf("unexpected session byte counters: got %d/%d want %d", st.DownloadedBytes, st.TotalBytes, totalWant)
	}
	unpacked, err := os.ReadFile(filepath.Join(assetsOut, "common", "sound", "native", "se", "se_ui.acb.bytes"))
	if err != nil || binary.LittleEndian.Uint32(unpacked[64:68]) != 19 {
		t.Fatalf("unpacked winr file invalid: err=%v", err)
	}

	// 3. Previously "optional" pack is now installed and served directly.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/assets/winr/adv/movie/hs_test_01.usm.bytes", nil))
	if rec.Code != 200 || !bytes.Equal(rec.Body.Bytes(), optPayload) {
		t.Fatalf("expected installed movie pack served 200, got code=%d len=%d", rec.Code, rec.Body.Len())
	}
}

func TestUnifiedCoreAPIWithRealSeed(t *testing.T) {
	repoRoot := filepath.Dir(mustWd(t))
	if _, err := os.Stat(filepath.Join(repoRoot, "generated", "master", "master_meta.json")); err != nil {
		t.Skip("real generated/ seed not present")
	}
	tmp := t.TempDir()
	gs, err := NewGameState(Options{
		Platform:       "dgs",
		Port:           18593,
		CoreDataSource: repoRoot,
		AssetsRoot:     filepath.Join(tmp, "assets"),
		SaveDir:        filepath.Join(tmp, "save"),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer gs.Close()

	h := gs.NewHandler()
	// Verify tell-me-domain, 5.1.0 title info, 10/10 official JP 4.23 gacha, battle/win maxed XP protection
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/tell-me-domain", nil))
	if rec.Code != 200 || rec.Body.String() != "prod" {
		t.Fatalf("tell-me-domain failed: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/title/get_title_info", nil))
	if rec.Code != 200 {
		t.Fatalf("title/get_title_info status %d", rec.Code)
	}
	var tResp map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &tResp)
	tRes := tResp["result"].(map[string]any)
	if tRes["background_prefab_name"] != "mo_title_fiveanniversary_01" || tRes["bgm_resource_id"] != "bgm_page_0041" {
		t.Fatalf("expected JP 5.1.0 title screen, got %v", tRes)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/gacha/roll", bytes.NewBufferString(`{"gachaGroupId":"NPick00297","gachaId":"NPick00297_01","buttonId":"10回"}`)))
	if rec.Code != 200 {
		t.Fatalf("gacha/roll status %d", rec.Code)
	}
	var gResp map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &gResp)
	ems := gResp["result"].(map[string]any)["GachaEmisions"].(map[string]any)["GachaEmissions"].([]any)
	if len(ems) != 10 {
		t.Fatalf("expected 10 gacha emissions, got %d", len(ems))
	}

	// Verify battle/win populates character_exp_info_list and zeros maxed add_user_rank_exp
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/battle/win", bytes.NewBufferString(`{"battle_id":"b1","quest_id":"10101"}`)))
	if rec.Code != 200 {
		t.Fatalf("battle/win status %d", rec.Code)
	}
	var bResp map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &bResp)
	qrt := bResp["result"].(map[string]any)["quest_result_temp"].(map[string]any)
	if int(qrt["add_user_rank_exp"].(float64)) != 0 {
		t.Fatalf("expected add_user_rank_exp=0 for maxed full_max save, got %v", qrt["add_user_rank_exp"])
	}
	cexp := qrt["character_exp_info_list"].([]any)
	if len(cexp) == 0 {
		t.Fatalf("expected non-empty character_exp_info_list")
	}

	// Verify /console/api/ui_dict returns empty JSON (runtime dictionary permanently purged)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18593/console/api/ui_dict?lang=zh-TW", nil))
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != "{}" {
		t.Fatalf("ui_dict should return {}, got code=%d body=%q", rec.Code, rec.Body.String())
	}

	// Verify SetSkillAPI camelCase contract (character/change_skill -> SkillIdList + main_character)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/character/change_skill",
		bytes.NewBufferString(`{"characterId":"Ch000100101","skillIdList":["Sk_Test_01","Sk_Test_02"]}`)))
	if rec.Code != 200 {
		t.Fatalf("character/change_skill status %d", rec.Code)
	}
	var skResp map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &skResp)
	skRes := skResp["result"].(map[string]any)
	if skList, ok := skRes["SkillIdList"].([]any); !ok || len(skList) != 2 {
		t.Fatalf("expected SkillIdList len=2, got %v", skRes["SkillIdList"])
	}
	if skRes["main_character"] == nil {
		t.Fatalf("expected main_character in character/change_skill response")
	}

	// Verify BoardGame (Legeroku) update -> roll -> reward_receipt_history exact IL2CPP contract
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/board_game/update",
		bytes.NewBufferString(`{"master_board_game_id":"BoardGame_2026_10"}`)))
	var bgUpd map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &bgUpd)
	bgU := bgUpd["result"].(map[string]any)["boardGame"].(map[string]any)
	if bgU["master_board_game_id"] != "BoardGame_2026_10" || int(bgU["now_position"].(float64)) != 1 {
		t.Fatalf("unexpected board_game/update boardGame=%v", bgU)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/board_game/roll",
		bytes.NewBufferString(`{"master_board_game_id":"BoardGame_2026_10","roll_type":2,"limited_dice_number":4}`)))
	var bgRoll map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &bgRoll)
	bgR := bgRoll["result"].(map[string]any)
	if int(bgR["boardGame"].(map[string]any)["now_position"].(float64)) != 5 {
		t.Fatalf("expected board_game/roll pos=5, got %v", bgR["boardGame"])
	}
	voList := bgR["boardGameResultValueObjectList"].([]any)
	if len(voList) != 2 || int(voList[0].(map[string]any)["diceNumber"].(float64)) != 4 || int(voList[1].(map[string]any)["stopMassIndex"].(float64)) != 5 {
		t.Fatalf("unexpected boardGameResultValueObjectList=%v", voList)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/board_game/reward_receipt_history",
		bytes.NewBufferString(`{"master_board_game_id":"BoardGame_2026_10"}`)))
	var bgHist map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &bgHist)
	if hist := bgHist["result"].(map[string]any)["boardGameRewardReceiptHistoryList"].([]any); len(hist) != 1 {
		t.Fatalf("expected 1 boardGameRewardReceiptHistory entry, got %d", len(hist))
	}

	// Verify /v1/master/load_gacha_providing_ratio?firstTableId=... (both captured & synthesized)
	for _, ft := range []string{"First_NPick00214_01", "First_NPick00297_01"} {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/master/load_gacha_providing_ratio?firstTableId="+ft, nil))
		if rec.Code != 200 {
			t.Fatalf("providing_ratio %s status %d", ft, rec.Code)
		}
		var pr map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &pr)
		items := pr["result"].(map[string]any)["master_gacha"].(map[string]any)["providing_ratio_item"].([]any)
		if len(items) < 20 {
			t.Fatalf("expected >=20 providing_ratio_item for %s, got %d", ft, len(items))
		}
	}

	// Verify /misc/gacha-info/gacha_info.html serves official rescued JP HTML with local offline jQuery
	if _, err := os.Stat(filepath.Join(repoRoot, "assets_rescued", "jp_misc", "gacha-info", "gacha_info.html")); err == nil {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/misc/gacha-info/gacha_info.html", nil))
		bodyStr := rec.Body.String()
		if rec.Code != 200 || !strings.Contains(bodyStr, "/misc/contents/script/jquery.min.js") || strings.Contains(bodyStr, "googleapis.com") {
			t.Fatalf("gacha_info.html offline rewrite failed: code=%d len=%d", rec.Code, len(bodyStr))
		}
	}
}

func mustWd(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return wd
}
