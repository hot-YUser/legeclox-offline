package offlinecore

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
	gs.mu.RLock()
	newest := gs.queryGachaPoolsLocked("", "", "newest", "")
	oldest := gs.queryGachaPoolsLocked("", "", "oldest", "")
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

	// 6. Reset preserves pinned_ids, then Console API catalog + prefs + one-shot jump_target_id
	code, rstResp := doGachaJSON(t, h, "POST", "/offline/gacha/apply", map[string]any{"reset": true})
	if code != 200 || rstResp["is_filtered"] != false {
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
