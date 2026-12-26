package offlinecore

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
)

func doGachaJSON(t *testing.T, h http.Handler, method, target string, body any) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, target, &buf)
	req.Host = "127.0.0.1:18590"
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode %s %s (status=%d): %v body=%s", method, target, rec.Code, err, rec.Body.String())
		}
	}
	return rec.Code, out
}

func TestGachaFinderExactVersionsSearchSortPinAndConsoleSync(t *testing.T) {
	if _, err := os.Stat("../generated/seed/full_max_user_data.json"); err != nil {
		t.Skip("generated/seed not present")
	}
	saveDir := t.TempDir()
	gs, err := NewGameState(Options{
		Platform:       "winr",
		Port:           18590,
		CoreDataSource: "..",
		SaveDir:        saveDir,
		SysGameLang:    "zh-TW",
	})
	if err != nil {
		t.Fatalf("NewGameState failed: %v", err)
	}
	defer gs.Close()

	if gs.GachaIdx == nil {
		t.Fatal("gs.GachaIdx is nil; gacha_index.json failed to load")
	}
	if len(gs.GachaIdx.Pools) < 970 {
		t.Fatalf("expected >=970 pools in gacha_index.json, got %d", len(gs.GachaIdx.Pools))
	}
	if len(gs.GachaIdx.Versions) < 100 {
		t.Fatalf("expected >=100 distinct versions, got %d", len(gs.GachaIdx.Versions))
	}

	h := gs.NewHandler()

	// 1. Exact version filtering: 1.2.0, 4.3.0, 4.23.0 + major 1.x..4.x
	code, st120 := doGachaJSON(t, h, "GET", "/offline/gacha/state?ver=1.2.0&limit=20", nil)
	if code != 200 {
		t.Fatalf("ver=1.2.0 status=%d", code)
	}
	items120, _ := st120["items"].([]any)
	if len(items120) < 3 {
		t.Fatalf("expected >=3 pools for v1.2.0 (NPick00003 + Pick00001..), got %d: %v", len(items120), items120)
	}
	foundHalloween := false
	for _, it := range items120 {
		m := it.(map[string]any)
		if m["ver"] != "1.2.0" {
			t.Fatalf("ver=1.2.0 leaked pool with ver=%v: %v", m["ver"], m)
		}
		if m["id"] == "NPick00003" {
			foundHalloween = true
		}
	}
	if !foundHalloween {
		t.Fatalf("ver=1.2.0 missing NPick00003: %v", items120)
	}

	code, st430 := doGachaJSON(t, h, "GET", "/offline/gacha/state?ver=v4.3.0&limit=20", nil)
	if code != 200 {
		t.Fatalf("ver=v4.3.0 status=%d", code)
	}
	items430, _ := st430["items"].([]any)
	if len(items430) < 5 {
		t.Fatalf("expected >=5 pools for v4.3.0, got %d", len(items430))
	}
	ids430 := map[string]bool{}
	for _, it := range items430 {
		m := it.(map[string]any)
		if m["ver"] != "4.3.0" {
			t.Fatalf("ver=v4.3.0 returned wrong ver=%v", m["ver"])
		}
		ids430[m["id"].(string)] = true
	}
	if !ids430["NPick00230"] || !ids430["SelectPick_Wisdom_4_3_0"] {
		t.Fatalf("ver=4.3.0 missing expected pools: %v", ids430)
	}

	code, st423 := doGachaJSON(t, h, "GET", "/offline/gacha/state?ver=4.23.0", nil)
	if code != 200 || int(st423["total"].(float64)) < 1 {
		t.Fatalf("ver=4.23.0 failed: code=%d resp=%v", code, st423)
	}

	for _, maj := range []string{"1.x", "2.x", "3.x", "4.x"} {
		code, stm := doGachaJSON(t, h, "GET", "/offline/gacha/state?ver="+maj+"&lite=1", nil)
		if code != 200 || int(stm["total"].(float64)) < 50 {
			t.Fatalf("ver=%s expected >=50 pools, got code=%d total=%v", maj, code, stm["total"])
		}
	}

	// 2. Direct version token & multi-token AND in search query + trilingual character search
	code, stQVer := doGachaJSON(t, h, "GET", "/offline/gacha/state?q=4.3.0+%E8%87%AA%E9%81%B8&lite=1", nil)
	if code != 200 || int(stQVer["total"].(float64)) < 2 {
		t.Fatalf("query '4.3.0 自選' expected >=2 SelectPick pools, got code=%d resp=%v", code, stQVer)
	}
	for _, it := range stQVer["items"].([]any) {
		m := it.(map[string]any)
		if m["ver"] != "4.3.0" || m["cat"] != "select" {
			t.Fatalf("query '4.3.0 自選' returned non-matching pool: %v", m)
		}
	}

	// Trilingual character cross-search (關羽 / 関羽 / Guan Yu) must return identical sets
	var guanyuCounts [3]int
	for idx, q := range []string{"%E9%97%9C%E7%BE%BD", "%E9%96%A2%E7%BE%BD", "Guan+Yu"} {
		code, stC := doGachaJSON(t, h, "GET", "/offline/gacha/state?q="+q+"&lite=1", nil)
		if code != 200 {
			t.Fatalf("char search idx=%d status=%d", idx, code)
		}
		guanyuCounts[idx] = int(stC["total"].(float64))
		if guanyuCounts[idx] < 1 {
			t.Fatalf("expected >=1 gacha pool featuring Guan Yu for query idx=%d", idx)
		}
	}
	if guanyuCounts[0] != guanyuCounts[1] || guanyuCounts[1] != guanyuCounts[2] {
		t.Fatalf("trilingual character search counts diverged (tw/ja/en): %v", guanyuCounts)
	}

	// 3. Version-based newest/oldest sorting fixes TW vs JP start_date skew (v4.5.0 must precede v4.4.0 in newest)
	view := gs.getGachaOverlayView()
	gs.mu.RLock()
	newest := gs.queryGachaPoolsLocked(view, "", "", "newest", "")
	oldest := gs.queryGachaPoolsLocked(view, "", "", "oldest", "")
	gs.mu.RUnlock()
	pos := func(list []*GachaIndexPool, id string) int {
		for i, p := range list {
			if p.ID == id {
				return i
			}
		}
		return -1
	}
	p423 := pos(newest, "NPick00297")
	p45 := pos(newest, "NPick00237")
	p44 := pos(newest, "NPick00236")
	p10 := pos(newest, "Other_Premium1")
	if !(p423 >= 0 && p45 > p423 && p44 > p45 && p10 > p44) {
		t.Fatalf("newest version order broken: p423=%d p45=%d p44=%d p10=%d", p423, p45, p44, p10)
	}
	if oldest[0].VerNum != 10000 || oldest[len(oldest)-1].VerNum < 42300 {
		t.Fatalf("oldest version order broken: first=%s last=%s", oldest[0].Version, oldest[len(oldest)-1].Version)
	}

	// 4. Pin float-to-top + persistence across GameState reload
	code, pinResp := doGachaJSON(t, h, "POST", "/offline/gacha/pin", map[string]any{"id": "NPick00003"})
	if code != 200 || pinResp["pinned"] != true {
		t.Fatalf("pin NPick00003 failed: code=%d resp=%v", code, pinResp)
	}
	activeAfterPin, _ := pinResp["active_ids"].([]any)
	if len(activeAfterPin) == 0 || activeAfterPin[0] != "NPick00003" {
		t.Fatalf("pinned NPick00003 must float to index 0, got %v", activeAfterPin[:minInt(3, len(activeAfterPin))])
	}

	// 5. 0-match filter safety fallback invariant (never return empty active_ids)
	code, zeroResp := doGachaJSON(t, h, "POST", "/offline/gacha/apply", map[string]any{
		"cat": "npick", "ver": "1.2.0", "q": "NO_SUCH_POOL_XYZ_999",
	})
	if code != 200 || zeroResp["fallback_unfiltered"] != true {
		t.Fatalf("expected fallback_unfiltered=true on 0-match apply, got code=%d resp=%v", code, zeroResp)
	}
	if int(zeroResp["active_count"].(float64)) < 970 {
		t.Fatalf("expected full unfiltered fallback list, got active_count=%v", zeroResp["active_count"])
	}

	// 6. Reset preserves pinned_ids and resets sort to newest, then Console API catalog + prefs + one-shot jump_target_id
	code, rstResp := doGachaJSON(t, h, "POST", "/offline/gacha/apply", map[string]any{"reset": true})
	if code != 200 || rstResp["is_filtered"] != false || rstResp["sort"] != "newest" {
		t.Fatalf("reset failed: code=%d resp=%v", code, rstResp)
	}
	code, catResp := doGachaJSON(t, h, "GET", "/console/api/gacha/catalog", nil)
	if code != 200 || int(catResp["total_all"].(float64)) < 970 {
		t.Fatalf("console catalog failed: code=%d total_all=%v", code, catResp["total_all"])
	}
	code, prefsResp := doGachaJSON(t, h, "POST", "/console/api/gacha/prefs", map[string]any{
		"ver":            "4.3.0",
		"sort":           "newest",
		"jump_target_id": "NPick00003", // intentionally outside 4.3.0 to verify jump guarantee!
	})
	if code != 200 || prefsResp["ok"] != true {
		t.Fatalf("console prefs failed: code=%d resp=%v", code, prefsResp)
	}

	// Reload fresh GameState from same saveDir -> verify config.json persisted pinned + ver + jump_target
	gs2, err := NewGameState(Options{
		Platform:       "winr",
		Port:           18590,
		CoreDataSource: "..",
		SaveDir:        saveDir,
		SysGameLang:    "zh-TW",
	})
	if err != nil {
		t.Fatalf("reload NewGameState failed: %v", err)
	}
	defer gs2.Close()
	h2 := gs2.NewHandler()

	code, sync1 := doGachaJSON(t, h2, "GET", "/offline/gacha/state?sync=1&consume_jump=1", nil)
	if code != 200 || sync1["ver"] != "4.3.0" || sync1["sort"] != "newest" || sync1["jump_target"] != "NPick00003" {
		t.Fatalf("persisted state mismatch on sync1: code=%d ver=%v sort=%v jump=%v", code, sync1["ver"], sync1["sort"], sync1["jump_target"])
	}
	aids1, _ := sync1["active_ids"].([]any)
	foundJumpInActive := false
	for _, x := range aids1 {
		if x == "NPick00003" {
			foundJumpInActive = true
			break
		}
	}
	if !foundJumpInActive {
		t.Fatalf("jump_target NPick00003 must be guaranteed present in active_ids even under ver=4.3.0 filter")
	}

	// Second consume_jump=1 must observe empty jump_target (one-shot consumption)
	code, sync2 := doGachaJSON(t, h2, "GET", "/offline/gacha/state?sync=1&consume_jump=1&lite=1", nil)
	if code != 200 || sync2["jump_target"] != "" {
		t.Fatalf("jump_target was not consumed on first sync: %v", sync2["jump_target"])
	}
	pinned2, _ := sync2["pinned_ids"].([]any)
	if len(pinned2) != 1 || pinned2[0] != "NPick00003" {
		t.Fatalf("pinned_ids did not persist across reload: %v", pinned2)
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func containsKanaExcludingMiddleDot(s string) bool {
	for _, r := range s {
		if r == 0x30FB {
			continue
		}
		if (r >= 0x3041 && r <= 0x3096) || (r >= 0x30A1 && r <= 0x30FA) || r == 0x30FC {
			return true
		}
	}
	return false
}

func TestGachaFinderDefaultNewestSortAndReset(t *testing.T) {
	if _, err := os.Stat("../generated/seed/full_max_user_data.json"); err != nil {
		t.Skip("generated/seed not present")
	}
	gs, err := NewGameState(Options{
		Platform:       "winr",
		Port:           18590,
		CoreDataSource: "..",
		SaveDir:        t.TempDir(),
		SysGameLang:    "zh-TW",
	})
	if err != nil {
		t.Fatalf("NewGameState failed: %v", err)
	}
	defer gs.Close()
	h := gs.NewHandler()

	// Fresh state defaults to newest with NPick00297 (v4.23.0) first.
	code, st := doGachaJSON(t, h, "GET", "/offline/gacha/state?limit=5", nil)
	if code != 200 {
		t.Fatalf("state status=%d", code)
	}
	if st["sort"] != "newest" || st["saved_sort"] != "newest" {
		t.Fatalf("expected default sort=newest, got sort=%v saved_sort=%v", st["sort"], st["saved_sort"])
	}
	items, _ := st["items"].([]any)
	if len(items) == 0 || items[0].(map[string]any)["id"] != "NPick00297" {
		t.Fatalf("expected NPick00297 first in newest default state, got %v", items)
	}
	activeIDs, _ := st["active_ids"].([]any)
	if len(activeIDs) == 0 || activeIDs[0] != "NPick00297" {
		t.Fatalf("expected NPick00297 first in active_ids, got %v", activeIDs[:minInt(3, len(activeIDs))])
	}

	// Explicit sort=default remains supported.
	code, stDef := doGachaJSON(t, h, "GET", "/offline/gacha/state?sort=default&limit=5", nil)
	if code != 200 || stDef["sort"] != "default" {
		t.Fatalf("explicit sort=default failed: code=%d sort=%v", code, stDef["sort"])
	}
	code, appDef := doGachaJSON(t, h, "POST", "/offline/gacha/apply", map[string]any{"sort": "default"})
	if code != 200 || appDef["sort"] != "default" {
		t.Fatalf("apply sort=default failed: code=%d sort=%v", code, appDef["sort"])
	}

	// Reset via /offline/gacha/apply restores sort=newest with NPick00297 first.
	code, rst1 := doGachaJSON(t, h, "POST", "/offline/gacha/apply", map[string]any{"reset": true})
	if code != 200 || rst1["sort"] != "newest" {
		t.Fatalf("apply reset expected sort=newest, got code=%d sort=%v", code, rst1["sort"])
	}
	rstActive, _ := rst1["active_ids"].([]any)
	if len(rstActive) == 0 || rstActive[0] != "NPick00297" {
		t.Fatalf("apply reset expected NPick00297 first, got %v", rstActive[:minInt(3, len(rstActive))])
	}

	// Reset via /console/api/gacha/prefs also restores sort=newest.
	code, _ = doGachaJSON(t, h, "POST", "/console/api/gacha/prefs", map[string]any{"sort": "oldest"})
	if code != 200 {
		t.Fatalf("console prefs oldest status=%d", code)
	}
	code, rst2 := doGachaJSON(t, h, "POST", "/console/api/gacha/prefs", map[string]any{"reset": true})
	if code != 200 {
		t.Fatalf("console prefs reset status=%d", code)
	}
	prefs, _ := rst2["prefs"].(map[string]any)
	if prefs["sort"] != "newest" {
		t.Fatalf("console prefs reset expected sort=newest, got %v", prefs["sort"])
	}

	// Pinned sort with 0 pinned pools falls back to newest (NPick00297 first).
	code, pinFb := doGachaJSON(t, h, "POST", "/offline/gacha/apply", map[string]any{"sort": "pinned"})
	if code != 200 || pinFb["fallback_unfiltered"] != true {
		t.Fatalf("expected pinned empty fallback_unfiltered=true, got code=%d resp=%v", code, pinFb)
	}
	fbActive, _ := pinFb["active_ids"].([]any)
	if len(fbActive) == 0 || fbActive[0] != "NPick00297" {
		t.Fatalf("pinned empty fallback expected NPick00297 first (newest), got %v", fbActive[:minInt(3, len(fbActive))])
	}
}

func TestGachaFinderTrilingualSearchAndPunctuationNormalization(t *testing.T) {
	if _, err := os.Stat("../generated/seed/full_max_user_data.json"); err != nil {
		t.Skip("generated/seed not present")
	}

	// Verify punctuation normalization preserves numeric periods while folding dots/middle-dots.
	if got := normalizeSearchText("４．３．０"); got != "4.3.0" {
		t.Fatalf("expected ４．３．０ -> 4.3.0, got %q", got)
	}
	if got := normalizeSearchText("尼古拉・弗拉梅爾"); got != "尼古拉 弗拉梅爾" {
		t.Fatalf("expected middle dot fold, got %q", got)
	}
	if got := normalizeSearchText("尼古拉．弗拉梅爾"); got != "尼古拉 弗拉梅爾" {
		t.Fatalf("expected full-width period fold between non-digits, got %q", got)
	}
	if got := normalizeSearchText("尼古拉‧弗拉梅爾"); got != "尼古拉 弗拉梅爾" {
		t.Fatalf("expected U+2027 fold, got %q", got)
	}
	if got := normalizeSearchText("尼古拉·弗拉梅爾"); got != "尼古拉 弗拉梅爾" {
		t.Fatalf("expected U+00B7 fold, got %q", got)
	}

	nicolasQueries := []string{
		"尼古拉",
		"ニコラ",
		"二コラ",
		"尼古拉・弗拉梅爾",
		"尼古拉．弗拉梅爾",
		"尼古拉 弗拉梅爾",
	}
	siegfriedQueries := []string{
		"Siegfried",
		"齊格弗里德",
		"ジークフリート",
	}

	for _, lang := range []string{"zh-TW", "ja", "en"} {
		t.Run("lang="+lang, func(t *testing.T) {
			gs, err := NewGameState(Options{
				Platform:       "winr",
				Port:           18590,
				CoreDataSource: "..",
				SaveDir:        t.TempDir(),
				SysGameLang:    lang,
			})
			if err != nil {
				t.Fatalf("NewGameState(%s) failed: %v", lang, err)
			}
			defer gs.Close()
			h := gs.NewHandler()

			hasPoolID := func(q, targetID string) bool {
				code, resp := doGachaJSON(t, h, "GET", "/offline/gacha/state?limit=50&q="+url.QueryEscape(q), nil)
				if code != 200 {
					t.Fatalf("lang=%s query=%q status=%d", lang, q, code)
				}
				items, _ := resp["items"].([]any)
				for _, it := range items {
					if it.(map[string]any)["id"] == targetID {
						return true
					}
				}
				return false
			}

			for _, q := range nicolasQueries {
				if !hasPoolID(q, "NPick00297") {
					t.Fatalf("lang=%s query=%q failed to match NPick00297", lang, q)
				}
			}
			for _, q := range siegfriedQueries {
				if !hasPoolID(q, "NPick00242") {
					t.Fatalf("lang=%s query=%q failed to match 2026 New Year Siegfried pool NPick00242", lang, q)
				}
			}
		})
	}
}

func TestGachaFinderI18nOverlayDisplayAndOfficialFallback(t *testing.T) {
	if _, err := os.Stat("../generated/seed/full_max_user_data.json"); err != nil {
		t.Skip("generated/seed not present")
	}
	gs, err := NewGameState(Options{
		Platform:       "winr",
		Port:           18590,
		CoreDataSource: "..",
		SaveDir:        t.TempDir(),
		SysGameLang:    "zh-TW",
	})
	if err != nil {
		t.Fatalf("NewGameState failed: %v", err)
	}
	defer gs.Close()
	h := gs.NewHandler()

	// Cache reuse check: repeated view retrieval without mode/pack changes returns identical cached pointer.
	v1 := gs.getGachaOverlayView()
	v2 := gs.getGachaOverlayView()
	if v1 == nil || v1 != v2 {
		t.Fatalf("expected cached gachaOverlayView pointer reuse, got v1=%p v2=%p", v1, v2)
	}

	// 1. In zh-TW default (ai) mode, NPick00297 must display translated TW pool and char names.
	code, st297 := doGachaJSON(t, h, "GET", "/offline/gacha/state?q=NPick00297", nil)
	if code != 200 {
		t.Fatalf("state NPick00297 status=%d", code)
	}
	items297, _ := st297["items"].([]any)
	if len(items297) != 1 {
		t.Fatalf("expected 1 item for NPick00297, got %d", len(items297))
	}
	m297 := items297[0].(map[string]any)
	const wantPool297 = "思念遙遠時光轉蛋（尼古拉・弗拉梅爾）"
	const wantChar297 = "尼古拉．弗拉梅爾"
	if m297["name"] != wantPool297 {
		t.Fatalf("NPick00297 name = %q, want %q", m297["name"], wantPool297)
	}
	if m297["chars"] != wantChar297 {
		t.Fatalf("NPick00297 chars = %q, want %q", m297["chars"], wantChar297)
	}

	// 2. Verify all 61 latest pools (v4.5.0-v4.23.0) have zero hiragana/katakana (excluding middle dot ・)
	// in both /offline/gacha/state and /console/api/gacha/catalog.
	code, catResp := doGachaJSON(t, h, "GET", "/console/api/gacha/catalog", nil)
	if code != 200 {
		t.Fatalf("console catalog status=%d", code)
	}
	catPools, _ := catResp["pools"].([]any)
	catChars, _ := catResp["chars"].(map[string]any)
	if c297, ok := catChars["Ch020300105"].(map[string]any); !ok || c297["tw"] != wantChar297 {
		t.Fatalf("catalog Ch020300105 tw = %v, want %q", catChars["Ch020300105"], wantChar297)
	}

	latest61 := map[string]bool{}
	for _, raw := range catPools {
		pm := raw.(map[string]any)
		id := pm["id"].(string)
		verNum := int(pm["ver_num"].(float64))
		nameTW, _ := pm["name_tw"].(string)
		if id == "NPick00297" && nameTW != wantPool297 {
			t.Fatalf("catalog NPick00297 name_tw = %q, want %q", nameTW, wantPool297)
		}
		if id == "NPick00210" || id == "NPick00211" || id == "NPick00212" || id == "HNPick90017" {
			if containsKanaExcludingMiddleDot(nameTW) {
				t.Fatalf("catalog %s name_tw still contains kana: %q", id, nameTW)
			}
		}
		if verNum < 40500 {
			continue
		}
		latest61[id] = true
		if containsKanaExcludingMiddleDot(nameTW) {
			t.Fatalf("catalog latest pool %s (%v) name_tw contains kana: %q", id, pm["version"], nameTW)
		}
		if cids, ok := pm["char_ids"].([]any); ok {
			for _, rawCID := range cids {
				cid := rawCID.(string)
				cm, _ := catChars[cid].(map[string]any)
				ctw, _ := cm["tw"].(string)
				if containsKanaExcludingMiddleDot(ctw) {
					t.Fatalf("catalog latest pool %s char %s tw contains kana: %q", id, cid, ctw)
				}
			}
		}
	}
	if len(latest61) != 61 {
		t.Fatalf("expected 61 pools in v4.5.0-v4.23.0, got %d", len(latest61))
	}

	// Check the same 61 latest pools via /offline/gacha/state (pages 1..2 with limit=50 under default newest sort).
	seenInState := 0
	for _, pg := range []string{"1", "2"} {
		code, stPg := doGachaJSON(t, h, "GET", "/offline/gacha/state?limit=50&page="+pg, nil)
		if code != 200 {
			t.Fatalf("state page=%s status=%d", pg, code)
		}
		for _, raw := range stPg["items"].([]any) {
			im := raw.(map[string]any)
			id := im["id"].(string)
			if !latest61[id] {
				continue
			}
			seenInState++
			nm, _ := im["name"].(string)
			chs, _ := im["chars"].(string)
			if containsKanaExcludingMiddleDot(nm) {
				t.Fatalf("state latest pool %s name contains kana: %q", id, nm)
			}
			if containsKanaExcludingMiddleDot(chs) {
				t.Fatalf("state latest pool %s chars contains kana: %q", id, chs)
			}
		}
	}
	if seenInState != 61 {
		t.Fatalf("expected all 61 latest pools in top 100 newest state items, saw %d", seenInState)
	}

	// 3. Explicit official mode keeps 4.3 baseline display while preserving trilingual search.
	gs.mu.Lock()
	gs.Cfg.TranslationMode = "official"
	gs.mu.Unlock()
	vOff := gs.getGachaOverlayView()
	if vOff == nil || vOff == v1 {
		t.Fatalf("expected new overlay view after switching to official mode")
	}
	code, stOff := doGachaJSON(t, h, "GET", "/offline/gacha/state?q="+url.QueryEscape("尼古拉"), nil)
	if code != 200 {
		t.Fatalf("official mode search status=%d", code)
	}
	itemsOff, _ := stOff["items"].([]any)
	if len(itemsOff) != 1 || itemsOff[0].(map[string]any)["id"] != "NPick00297" {
		t.Fatalf("official mode trilingual search '尼古拉' failed: %v", itemsOff)
	}
	if itemsOff[0].(map[string]any)["name"] != "遥けき時を想うガチャ（二コラ・フラメル）" {
		t.Fatalf("official mode expected 4.3 baseline name, got %q", itemsOff[0].(map[string]any)["name"])
	}

	// 4. EN mode falls back to same-ja official EN character name for post-4.3 alt outfits.
	gs.mu.Lock()
	gs.Cfg.Language = "en"
	gs.Cfg.TranslationMode = "ai"
	gs.mu.Unlock()
	code, stEN := doGachaJSON(t, h, "GET", "/offline/gacha/state?q=NPick00242", nil)
	if code != 200 {
		t.Fatalf("en mode NPick00242 status=%d", code)
	}
	itemsEN, _ := stEN["items"].([]any)
	if len(itemsEN) != 1 || itemsEN[0].(map[string]any)["chars"] != "Siegfried" {
		t.Fatalf("en mode NPick00242 expected chars=Siegfried, got %v", itemsEN)
	}
}
