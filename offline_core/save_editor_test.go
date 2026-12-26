package offlinecore

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func doJSONReqWithStatus(t *testing.T, h http.Handler, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func TestSaveEditorTutorialGuardAndComplete(t *testing.T) {
	gs := newTestGameState(t, t.TempDir())
	h := gs.NewHandler()

	// Create fresh slot
	st, cr := doJSONReqWithStatus(t, h, "POST", "/console/api/slots/create", map[string]any{
		"mode": "fresh", "name": "FreshTest", "switch": true,
	})
	if st != 200 || cr["ok"] != true {
		t.Fatalf("create fresh slot failed: %d %v", st, cr)
	}

	// Inspector reports tutorial_done=false
	st, insp := doJSONReqWithStatus(t, h, "GET", "/console/api/save/inspector", nil)
	if st != 200 || insp["tutorial_done"] != false {
		t.Fatalf("expected tutorial_done=false on fresh slot, got %d %v", st, insp)
	}

	// Invariant 1: mutating progress while tutorial is active must return 409 TUTORIAL_ACTIVE
	st, errRes := doJSONReqWithStatus(t, h, "POST", "/console/api/save/mutate", map[string]any{
		"op":     "set_account_progress",
		"params": map[string]any{"player_rank": 50},
	})
	if st != 409 || errRes["code"] != "TUTORIAL_ACTIVE" {
		t.Fatalf("expected 409 TUTORIAL_ACTIVE, got %d %v", st, errRes)
	}

	// Complete tutorial via save editor
	st, mut := doJSONReqWithStatus(t, h, "POST", "/console/api/save/mutate", map[string]any{
		"op": "complete_tutorial",
	})
	if st != 200 || mut["ok"] != true {
		t.Fatalf("complete_tutorial failed: %d %v", st, mut)
	}
	insp2 := mut["inspector"].(map[string]any)
	if insp2["tutorial_done"] != true || toInt(insp2["player_rank"], 0) < 3 || toInt(insp2["main_chapter"], 0) < 3 {
		t.Fatalf("unexpected post-tutorial inspector: %v", insp2)
	}
}

func TestSaveEditor36RuleGatesAndAutoUnlock(t *testing.T) {
	gs := newTestGameState(t, t.TempDir())
	h := gs.NewHandler()

	doJSONReq(t, h, "POST", "/console/api/slots/create", map[string]any{"mode": "fresh", "switch": true})
	doJSONReq(t, h, "POST", "/console/api/save/mutate", map[string]any{"op": "complete_tutorial"})
	doJSONReq(t, h, "POST", "/console/api/save/mutate", map[string]any{
		"op":     "set_account_progress",
		"params": map[string]any{"player_rank": 50, "main_part": 1, "main_chapter": 5},
	})

	// All locked features must return 409 PREREQUISITE_LOCKED without auto_unlock_prereqs
	lockedCases := []struct {
		name    string
		op      string
		params  map[string]any
		feature string
		reqP    int
		reqC    int
		reqR    int
	}{
		{"memory_book", "set_account_systems", map[string]any{"memory_book_level": 5}, "memory_book", 1, 54, 0},
		{"tower", "set_content_clears", map[string]any{"tower_floor": 20}, "tower", 1, 67, 0},
		{"class_up", "batch_characters", map[string]any{"class_level": 2}, "class_up", 1, 89, 0},
		{"master_rank", "set_account_progress", map[string]any{"master_rank": 5}, "master_rank", 0, 0, 100},
		{"legend_mastery", "set_account_systems", map[string]any{"legend_mastery_groups": 2}, "legend_mastery", 2, 120, 0},
		{"main_board", "batch_characters", map[string]any{"training_board": 1}, "main_board", 1, 7, 0},
	}
	for _, tc := range lockedCases {
		st, res := doJSONReqWithStatus(t, h, "POST", "/console/api/save/mutate", map[string]any{
			"op":                  tc.op,
			"auto_unlock_prereqs": false,
			"params":              tc.params,
		})
		if st != 409 || res["code"] != "PREREQUISITE_LOCKED" || res["feature"] != tc.feature {
			t.Fatalf("[%s] expected 409 PREREQUISITE_LOCKED(%s), got %d %v", tc.name, tc.feature, st, res)
		}
		if toInt(res["req_part"], -1) != tc.reqP || toInt(res["req_chapter"], -1) != tc.reqC || toInt(res["req_rank"], -1) != tc.reqR {
			t.Fatalf("[%s] gate req mismatch: got P%v-C%v R%v", tc.name, res["req_part"], res["req_chapter"], res["req_rank"])
		}
	}

	// auto_unlock_prereqs=true for master_rank raises Rank to 100 and grants 10 jewels
	st, res := doJSONReqWithStatus(t, h, "POST", "/console/api/save/mutate", map[string]any{
		"op":                  "set_account_progress",
		"auto_unlock_prereqs": true,
		"params":              map[string]any{"master_rank": 10},
	})
	if st != 200 || res["ok"] != true {
		t.Fatalf("auto unlock master_rank failed: %d %v", st, res)
	}
	insp := res["inspector"].(map[string]any)
	if toInt(insp["player_rank"], 0) != 100 || toInt(insp["master_rank"], 0) != 10 || toInt(insp["char_level_cap"], 0) != 110 {
		t.Fatalf("unexpected rank/mr after auto unlock: %v", insp)
	}

	// auto_unlock_prereqs=true for legend_mastery advances main story to 2-120 and excludes Group 3 Node 40
	st, res = doJSONReqWithStatus(t, h, "POST", "/console/api/save/mutate", map[string]any{
		"op":                  "set_account_systems",
		"auto_unlock_prereqs": true,
		"params":              map[string]any{"legend_mastery_groups": 3, "tenmei_level": 120, "master_mastery_level": 40},
	})
	if st != 200 || res["ok"] != true {
		t.Fatalf("auto unlock legend_mastery failed: %d %v", st, res)
	}
	insp = res["inspector"].(map[string]any)
	if toInt(insp["main_part"], 0) != 2 || toInt(insp["main_chapter"], 0) != 120 || insp["world_map_node_id"] != "233" {
		t.Fatalf("expected P2-120 node 233, got %v", insp)
	}
	// Verify max 119 safe nodes (ZERO Group 3 Node 40!) and empty unlock_content_list
	gs.mu.RLock()
	udRes := gs.resultMapLocked()
	lm := udRes["legend_mastery_list"].(map[string]any)
	lmArr := lm["legend_enhance_info_list"].([]any)
	if len(lmArr) != 119 {
		gs.mu.RUnlock()
		t.Fatalf("expected 119 safe legend_mastery nodes, got %d", len(lmArr))
	}
	for _, it := range lmArr {
		m := it.(map[string]any)
		if toInt(m["legend_mastery_group_id"], 0) == 3 && toInt(m["legend_mastery_node_id"], 0) == 40 {
			gs.mu.RUnlock()
			t.Fatalf("forbidden Group 3 Node 40 leaked into legend_mastery_list")
		}
	}
	if ucl, ok := udRes["unlock_content_list"].([]any); ok && len(ucl) != 0 {
		gs.mu.RUnlock()
		t.Fatalf("expected empty unlock_content_list to prevent popup storm, got %v", ucl)
	}
	gs.mu.RUnlock()
}

func TestSaveEditorRankMasterRankCharLevelTriangle(t *testing.T) {
	gs := newTestGameState(t, t.TempDir())
	h := gs.NewHandler()

	doJSONReq(t, h, "POST", "/console/api/slots/create", map[string]any{"mode": "fresh", "switch": true})
	doJSONReq(t, h, "POST", "/console/api/save/mutate", map[string]any{"op": "complete_tutorial"})
	doJSONReq(t, h, "POST", "/console/api/save/mutate", map[string]any{
		"op":     "set_account_progress",
		"params": map[string]any{"player_rank": 100, "master_rank": 15},
	})
	doJSONReq(t, h, "POST", "/console/api/save/mutate", map[string]any{
		"op":     "batch_characters",
		"params": map[string]any{"level": 115},
	})

	// Verify char reached Lv.115
	insp1 := doJSONReq(t, h, "GET", "/console/api/save/inspector", nil)
	for _, raw := range insp1["owned_chars"].([]any) {
		c := raw.(map[string]any)
		if toInt(c["level"], 0) != 115 {
			t.Fatalf("expected all chars at Lv.115, got %v", c)
		}
	}

	// Lower Player Rank to 60 -> MasterRank forced 0, all chars clamped to Lv.60, exact stats recomputed
	mut := doJSONReq(t, h, "POST", "/console/api/save/mutate", map[string]any{
		"op":     "set_account_progress",
		"params": map[string]any{"player_rank": 60},
	})
	insp2 := mut["inspector"].(map[string]any)
	if toInt(insp2["player_rank"], 0) != 60 || toInt(insp2["master_rank"], -1) != 0 || toInt(insp2["char_level_cap"], 0) != 60 {
		t.Fatalf("expected Rank=60, MR=0, Cap=60; got %v", insp2)
	}
	for _, raw := range insp2["owned_chars"].([]any) {
		c := raw.(map[string]any)
		if toInt(c["level"], 0) != 60 {
			t.Fatalf("expected char level clamped to 60, got %v", c)
		}
	}

	// Cross-check StatusList against ComputeExactCharStatus with 0 error
	gs.mu.RLock()
	udRes := gs.resultMapLocked()
	snap := buildUserProgSnapshot(udRes)
	cl := udRes["CharacterList"].(map[string]any)
	m0 := cl["mainCharacterList"].([]any)[0].(map[string]any)
	want, ok := gs.ComputeExactCharStatus(snap, m0, false, nil, "")
	gs.mu.RUnlock()
	if !ok {
		t.Fatalf("ComputeExactCharStatus failed")
	}
	if toInt(m0["TotalBattlePower"], 0) != want.BattlePower {
		t.Fatalf("BattlePower mismatch after clamp: got %v want %d", m0["TotalBattlePower"], want.BattlePower)
	}
}

func TestSaveEditorSafetyFiltersAndResources(t *testing.T) {
	gs := newTestGameState(t, t.TempDir())
	h := gs.NewHandler()

	doJSONReq(t, h, "POST", "/console/api/slots/create", map[string]any{"mode": "fresh", "switch": true})
	doJSONReq(t, h, "POST", "/console/api/save/mutate", map[string]any{"op": "complete_tutorial"})

	// Reject unknown item ID and protected Item_Stone_Paid
	for _, badID := range []string{"Item_Does_Not_Exist", "Item_Stone_Paid"} {
		st, res := doJSONReqWithStatus(t, h, "POST", "/console/api/save/mutate", map[string]any{
			"op": "grant_resources",
			"params": map[string]any{
				"items": []any{map[string]any{"id": badID, "amount": 100, "mode": "set"}},
			},
		})
		if st != 400 || res["code"] != "INVALID_ITEM_ID" {
			t.Fatalf("expected 400 INVALID_ITEM_ID for %s, got %d %v", badID, st, res)
		}
	}

	// Valid grant_resources updates free_stone, gold, and official item
	mut := doJSONReq(t, h, "POST", "/console/api/save/mutate", map[string]any{
		"op": "grant_resources",
		"params": map[string]any{
			"free_stone":   77777,
			"gold":         1234567,
			"supply_packs": []any{"enhance", "dice"},
			"items":        []any{map[string]any{"id": "Item_Material_Main_Exp_N", "amount": 999, "mode": "set"}},
		},
	})
	insp := mut["inspector"].(map[string]any)
	cur := insp["currencies"].(map[string]any)
	if toInt(cur["free_stone"], 0) != 77777 || toInt(cur["gold"], 0) != 1234567 {
		t.Fatalf("currency mismatch: %v", cur)
	}
	ia := insp["item_amounts"].(map[string]any)
	if toInt(ia["Item_Material_Main_Exp_N"], 0) != 999 {
		t.Fatalf("explicit item amount mismatch: %v", ia["Item_Material_Main_Exp_N"])
	}

	// Enforce 244 engageable whitelist on single-character edit
	var engageableID, nonEngageableID string
	for _, ec := range gs.EditorCat.Chars {
		if ec.Engageable && engageableID == "" {
			engageableID = ec.ID
		}
		if !ec.Engageable && nonEngageableID == "" {
			nonEngageableID = ec.ID
		}
	}
	st, res := doJSONReqWithStatus(t, h, "POST", "/console/api/save/mutate", map[string]any{
		"op":     "edit_character",
		"params": map[string]any{"character_id": nonEngageableID, "engage": true},
	})
	if st != 400 || res["code"] != "NOT_ENGAGEABLE" {
		t.Fatalf("expected 400 NOT_ENGAGEABLE for %s, got %d %v", nonEngageableID, st, res)
	}
	st, res = doJSONReqWithStatus(t, h, "POST", "/console/api/save/mutate", map[string]any{
		"op":     "edit_character",
		"params": map[string]any{"character_id": engageableID, "engage": true, "break_limit": 6},
	})
	if st != 200 || res["ok"] != true {
		t.Fatalf("engageable edit failed for %s: %d %v", engageableID, st, res)
	}
}

func TestPart1ClearPresetDuplicateEconomyAndUndo(t *testing.T) {
	gs := newTestGameState(t, t.TempDir())
	h := gs.NewHandler()

	// 1. Create Part 1 Clear preset
	cr := doJSONReq(t, h, "POST", "/console/api/slots/create", map[string]any{
		"mode": "part1_clear", "name": "Part1Clear", "switch": true,
	})
	slotID := cr["active_slot_id"].(string)

	insp := doJSONReq(t, h, "GET", "/console/api/save/inspector?slot_id="+slotID, nil)
	counts := insp["counts"].(map[string]any)
	unlocks := insp["unlocks"].(map[string]any)
	if insp["tutorial_done"] != true ||
		toInt(insp["player_rank"], 0) != 100 ||
		toInt(insp["master_rank"], -1) != 0 ||
		toInt(insp["main_part"], 0) != 1 ||
		toInt(insp["main_chapter"], 0) != 152 ||
		insp["world_map_node_id"] != "113" ||
		insp["economy_mode"] != "normal" {
		t.Fatalf("part1_clear preset invariants mismatch: %v", insp)
	}
	if toInt(counts["main_chars"], 0) != 127 || toInt(counts["supp_chars"], 0) != 90 {
		t.Fatalf("part1_clear expected 217 v1 chars (127 main + 90 supp), got %v", counts)
	}
	if toInt(counts["sub_quests"], 0) != 108 ||
		toInt(counts["sp_quests"], 0) != 90 ||
		toInt(counts["event_quests"], 0) != 0 ||
		toInt(insp["tower_highest_floor"], 0) != 50 ||
		toInt(counts["memory_book_lv_avg"], 0) != 5 ||
		toInt(counts["equipments"], 0) != 344 ||
		toInt(counts["amulets"], 0) != 24 ||
		toInt(counts["stories"], 0) != 432 ||
		toInt(counts["legend_mastery_groups"], 0) != 0 {
		t.Fatalf("part1_clear mid-game progression counts mismatch: counts=%v tower=%v", counts, insp["tower_highest_floor"])
	}
	for _, raw := range insp["owned_chars"].([]any) {
		c := raw.(map[string]any)
		if toInt(c["level"], 0) != 100 ||
			toInt(c["break_limit"], 0) < 4 ||
			toInt(c["favorability"], 0) != 10 ||
			toInt(c["class_level"], 0) != 2 ||
			toInt(c["board_max"], 0) != 2 ||
			c["engaged"] != false {
			t.Fatalf("part1_clear expected v1 chars Lv.100/★4/Fav10/Cls2/Board2/Engage=false, got %v", c)
		}
	}
	// Verify Invasion 50, Tower 200 (TOWER_* 1..50F), Equip/Amulet Lv.25 break_limit 3 MaxLevel 30, and 20 canonical Master Rank jewels
	gs.mu.RLock()
	resMap := gs.resultMapLocked()
	invCnt, twrCnt := 0, 0
	for _, it := range resMap["UserQuestList"].([]any) {
		m := it.(map[string]any)
		switch toInt(m["MasterQuestType"], 0) {
		case 3:
			invCnt++
		case 6:
			twrCnt++
		}
	}
	il := resMap["ItemList"].(map[string]any)
	eq0 := il["EquipmentList"].([]any)[0].(map[string]any)
	am0 := il["amulet_list"].([]any)[0].(map[string]any)
	mrd := resMap["master_rank_data"].(map[string]any)
	mrdJewels := mrd["jewel_list"].([]any)
	gs.mu.RUnlock()
	if invCnt != 50 || twrCnt != 200 {
		t.Fatalf("part1_clear expected 50 invasion + 200 tower quests, got inv=%d twr=%d", invCnt, twrCnt)
	}
	if toInt(eq0["CurrentLevel"], 0) != 25 || toInt(eq0["MaxLevel"], 0) != 30 || toInt(eq0["break_limit"], 0) != 3 {
		t.Fatalf("part1_clear equipment must be Lv.25 / MaxLevel 30 / break_limit 3 (PascalCase), got %v", eq0)
	}
	if toInt(am0["current_level"], 0) != 25 || toInt(am0["max_level"], 0) != 30 || toInt(am0["break_limit"], 0) != 3 {
		t.Fatalf("part1_clear amulet must be Lv.25 / max_level 30 / break_limit 3, got %v", am0)
	}
	if len(mrdJewels) != 20 || toInt(mrd["master_rank"], -1) != 0 {
		t.Fatalf("part1_clear must carry 20 canonical Master Rank jewels at MR 0, got len=%d mr=%v", len(mrdJewels), mrd["master_rank"])
	}
	if unlocks["part2"].(map[string]any)["unlocked"] != true || unlocks["legend_mastery"].(map[string]any)["unlocked"] != false {
		t.Fatalf("part1_clear unlock state mismatch: %v", unlocks)
	}

	// 2. Duplicate slot
	dup := doJSONReq(t, h, "POST", "/console/api/slots/duplicate", map[string]any{"slot_id": slotID, "name": "Part1Copy"})
	dupSlot := dup["slot"].(map[string]any)
	if dupSlot["id"] == slotID || toInt(dupSlot["rank"], 0) != 100 || toInt(dupSlot["main_chapter"], 0) != 152 {
		t.Fatalf("duplicate slot mismatch: %v", dupSlot)
	}

	// 3. Independent Economy Mode toggle (normal <-> sandbox) decoupled from slot mode
	gs.mu.RLock()
	beforeFresh := gs.isFreshModeLocked()
	gs.mu.RUnlock()
	if !beforeFresh {
		t.Fatalf("part1_clear default economy must be normal (isFreshModeLocked=true)")
	}
	doJSONReq(t, h, "POST", "/console/api/slots/economy", map[string]any{"slot_id": slotID, "economy_mode": "sandbox"})
	gs.mu.RLock()
	afterSandbox := gs.isFreshModeLocked()
	gs.mu.RUnlock()
	if afterSandbox {
		t.Fatalf("after switching economy_mode=sandbox, isFreshModeLocked must be false")
	}

	// 4. Mutate & Undo snapshot restoration + PrefsEpoch increment
	doJSONReq(t, h, "POST", "/console/api/save/mutate", map[string]any{
		"slot_id": slotID,
		"op":      "set_account_progress",
		"params":  map[string]any{"player_rank": 42},
	})
	inspAfter := doJSONReq(t, h, "GET", "/console/api/save/inspector?slot_id="+slotID, nil)
	if toInt(inspAfter["player_rank"], 0) != 42 || inspAfter["can_undo"] != true {
		t.Fatalf("expected Rank 42 & can_undo=true, got %v", inspAfter)
	}
	undoRes := doJSONReq(t, h, "POST", "/console/api/save/undo", map[string]any{"slot_id": slotID})
	inspUndone := undoRes["inspector"].(map[string]any)
	if toInt(inspUndone["player_rank"], 0) != 100 || inspUndone["can_undo"] != false {
		t.Fatalf("expected Undo to restore Rank 100 & can_undo=false, got %v", inspUndone)
	}
}

func TestConfigSkipOpeningMovieAndAutoConsoleLang(t *testing.T) {
	tmp := t.TempDir()
	fakeExe := filepath.Join(tmp, "legeclox_cl.exe")
	_ = os.WriteFile(fakeExe, []byte("exe"), 0o644)

	repoRoot, _ := filepath.Abs("..")
	gs, err := NewGameState(Options{
		Platform:       "winr",
		Port:           18598,
		CoreDataSource: repoRoot,
		SaveDir:        filepath.Join(tmp, "save"),
		GameExe:        fakeExe,
		SysGameLang:    "zh-TW",
		SysConsoleLang: "zh-TW",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = gs.Close() })
	h := gs.NewHandler()

	// Enable skip_opening_movie & set console_lang=auto
	doJSONReq(t, h, "POST", "/console/api/config", map[string]any{
		"skip_opening_movie": true,
		"console_lang":       "auto",
	})
	iniBytes, err := os.ReadFile(filepath.Join(tmp, "legeclo_offline.ini"))
	if err != nil || !strings.Contains(string(iniBytes), "skip_opening_movie=1") {
		t.Fatalf("expected skip_opening_movie=1 in ini, got %q (err=%v)", string(iniBytes), err)
	}

	// Verify /console/api/locales honors Accept-Language when console_lang=="auto"
	req := httptest.NewRequest("GET", "/console/api/locales", nil)
	req.Header.Set("Accept-Language", "ja-JP,ja;q=0.9")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "ゲーム起動") {
		t.Fatalf("expected auto locale to resolve ja via Accept-Language, got %d %s", rec.Code, rec.Body.String()[:min(160, rec.Body.Len())])
	}
}

func assertCanonicalMasterRankData(t *testing.T, mrd map[string]any, expectedMR int) {
	t.Helper()
	if mrd == nil {
		t.Fatalf("master_rank_data is nil")
	}
	if toInt(mrd["master_rank"], -1) != expectedMR {
		t.Fatalf("expected master_rank=%d, got %v", expectedMR, mrd["master_rank"])
	}
	jewels, ok := mrd["jewel_list"].([]any)
	if !ok || len(jewels) != 20 {
		t.Fatalf("expected exactly 20 master_rank jewels, got %d", len(jewels))
	}
	totalCosts := 0
	for i, raw := range jewels {
		jm, ok := raw.(map[string]any)
		if !ok {
			t.Fatalf("jewel[%d] not map", i)
		}
		wantID := fmt.Sprintf("Master_Rank_%02d", i+1)
		if strField(jm, "jewel_id") != wantID {
			t.Fatalf("jewel[%d] id=%q want %q", i, strField(jm, "jewel_id"), wantID)
		}
		rel, _ := jm["released"].(bool)
		if rel != (i < expectedMR) {
			t.Fatalf("jewel[%d] released=%v want %v", i, rel, i < expectedMR)
		}
		cl, ok2 := jm["release_cost_list"].([]any)
		if !ok2 || len(cl) == 0 {
			t.Fatalf("jewel[%d] missing release_cost_list", i)
		}
		totalCosts += len(cl)
		for _, rc := range cl {
			cm, ok3 := rc.(map[string]any)
			if !ok3 || strField(cm, "cost_id") == "" {
				t.Fatalf("jewel[%d] cost entry invalid: %#v", i, rc)
			}
			if _, ok4 := cm["completed"].(bool); !ok4 {
				t.Fatalf("jewel[%d] cost completed not bool: %#v", i, cm)
			}
		}
	}
	if totalCosts != 181 {
		t.Fatalf("expected 181 total MasterRankCost entries, got %d", totalCosts)
	}
}

func TestMasterRankContractAutoHealAndReleaseJewel(t *testing.T) {
	gs := newTestGameState(t, t.TempDir())
	h := gs.NewHandler()

	// 1. Fresh, part1_clear, full_max, and MR mutations (0 -> 5 -> 20 -> 0, Rank 99) ALL preserve 20 jewels + 181 costs
	for _, mode := range []struct {
		mode   string
		wantMR int
	}{
		{"fresh", 0},
		{"part1_clear", 0},
		{"full_max", 20},
	} {
		cr := doJSONReq(t, h, "POST", "/console/api/slots/create", map[string]any{
			"mode": mode.mode, "name": "MR_" + mode.mode, "switch": true,
		})
		_ = cr
		gs.mu.RLock()
		mrd, _ := gs.resultMapLocked()["master_rank_data"].(map[string]any)
		gs.mu.RUnlock()
		assertCanonicalMasterRankData(t, mrd, mode.wantMR)
	}

	// Switch to part1_clear and test MR edits 5 -> 20 -> 0 and Rank 99 clamping
	cr := doJSONReq(t, h, "POST", "/console/api/slots/create", map[string]any{
		"mode": "part1_clear", "name": "MR_Edit", "switch": true,
	})
	slotID := cr["active_slot_id"].(string)
	for _, targetMR := range []int{5, 20, 0} {
		doJSONReq(t, h, "POST", "/console/api/save/mutate", map[string]any{
			"slot_id": slotID,
			"op":      "set_account_progress",
			"params":  map[string]any{"master_rank": targetMR},
		})
		gs.mu.RLock()
		mrd, _ := gs.resultMapLocked()["master_rank_data"].(map[string]any)
		gs.mu.RUnlock()
		assertCanonicalMasterRankData(t, mrd, targetMR)
	}
	doJSONReq(t, h, "POST", "/console/api/save/mutate", map[string]any{
		"slot_id": slotID,
		"op":      "set_account_progress",
		"params":  map[string]any{"player_rank": 99},
	})
	gs.mu.RLock()
	mrd99, _ := gs.resultMapLocked()["master_rank_data"].(map[string]any)
	gs.mu.RUnlock()
	assertCanonicalMasterRankData(t, mrd99, 0)

	// Restore Rank 100
	doJSONReq(t, h, "POST", "/console/api/save/mutate", map[string]any{
		"slot_id": slotID,
		"op":      "set_account_progress",
		"params":  map[string]any{"player_rank": 100},
	})

	// 2. Simulate 實機 slot_17 broken master_rank_data (only 2 jewels, empty release_cost_list, missing 03..20)
	gs.mu.Lock()
	broken := deepCloneAny(gs.UserData).(map[string]any)
	bRes := broken["result"].(map[string]any)
	bRes["UserData"].(map[string]any)["master_rank"] = 2
	bRes["master_rank_data"] = map[string]any{
		"master_rank": 2,
		"completed":   false,
		"jewel_list": []any{
			map[string]any{"jewel_id": "Master_Rank_01", "released": true, "released_at": 1700000000, "completed_count": 1, "release_cost_list": []any{}},
			map[string]any{"jewel_id": "Master_Rank_02", "released": true, "released_at": 1700000000, "completed_count": 1, "release_cost_list": []any{}},
		},
	}
	healed := gs.normalizeImportedSaveLocked(broken)
	gs.mu.Unlock()
	assertCanonicalMasterRankData(t, healed["result"].(map[string]any)["master_rank_data"].(map[string]any), 2)

	// 3. Test real /v1/master_rank/release_jewel: deducts RequiredCost in normal mode, promotes MR 0 -> 1
	// Master_Rank_01_Cost_01 requires Item_Equipment_MasterRank_01 x 100
	gs.mu.Lock()
	gs.setItemAmountLocked("Item_Equipment_MasterRank_01", 150)
	gs.mu.Unlock()

	relResp := doJSONReq(t, h, "POST", "/v1/master_rank/release_jewel", map[string]any{
		"master_cost_id_list": []string{"Master_Rank_01_Cost_01"},
	})
	relRes := relResp["result"].(map[string]any)
	if toInt(relRes["before_master_rank"], -1) != 0 || toInt(relRes["after_master_rank"], -1) != 1 {
		t.Fatalf("release_jewel expected MR 0 -> 1, got %v -> %v", relRes["before_master_rank"], relRes["after_master_rank"])
	}
	assertCanonicalMasterRankData(t, relRes["master_rank_data"].(map[string]any), 1)
	gs.mu.RLock()
	remItem := gs.itemAmountLocked("Item_Equipment_MasterRank_01")
	gs.mu.RUnlock()
	if remItem != 50 {
		t.Fatalf("release_jewel in normal mode must deduct 100 Item_Equipment_MasterRank_01 (150 -> 50), got %d", remItem)
	}
}

func TestSaveEditorQuestTypesAndEquipmentPascalCase(t *testing.T) {
	gs := newTestGameState(t, t.TempDir())
	h := gs.NewHandler()

	cr := doJSONReq(t, h, "POST", "/console/api/slots/create", map[string]any{
		"mode": "part1_clear", "name": "QuestEquipFix", "switch": true,
	})
	slotID := cr["active_slot_id"].(string)

	// 1. Verify set_content_clears: sp_quests uses type=4, tower_floor uses type=6
	doJSONReq(t, h, "POST", "/console/api/save/mutate", map[string]any{
		"slot_id": slotID,
		"op":      "set_content_clears",
		"params":  map[string]any{"sp_quests": "none", "tower_floor": 80},
	})
	insp := doJSONReq(t, h, "GET", "/console/api/save/inspector?slot_id="+slotID, nil)
	counts := insp["counts"].(map[string]any)
	if toInt(counts["sp_quests"], -1) != 0 || toInt(insp["tower_highest_floor"], -1) != 80 {
		t.Fatalf("expected sp_quests=0 & tower=80, got sp=%v tower=%v", counts["sp_quests"], insp["tower_highest_floor"])
	}
	gs.mu.RLock()
	uqs := gs.resultMapLocked()["UserQuestList"].([]any)
	type3Cnt, type4Cnt, type6Cnt := 0, 0, 0
	for _, it := range uqs {
		m := it.(map[string]any)
		switch toInt(m["MasterQuestType"], 0) {
		case 3:
			type3Cnt++
		case 4:
			type4Cnt++
		case 6:
			type6Cnt++
		}
	}
	gs.mu.RUnlock()
	if type4Cnt != 0 || type6Cnt != 320 || type3Cnt != 50 {
		t.Fatalf("MasterQuestType mismatch: invasion(3)=%d sp(4)=%d tower(6)=%d (want 50/0/320)", type3Cnt, type4Cnt, type6Cnt)
	}

	// Set sp_quests="all" -> 180 SP quests (type=4), without altering invasion(3) or tower(6)
	doJSONReq(t, h, "POST", "/console/api/save/mutate", map[string]any{
		"slot_id": slotID,
		"op":      "set_content_clears",
		"params":  map[string]any{"sp_quests": "all"},
	})
	insp2 := doJSONReq(t, h, "GET", "/console/api/save/inspector?slot_id="+slotID, nil)
	if toInt(insp2["counts"].(map[string]any)["sp_quests"], -1) != 180 {
		t.Fatalf("expected sp_quests=180 after all, got %v", insp2["counts"])
	}

	// 2. Equip an equipment onto a character, then run equipments:"all_lv1" & amulets:"all_lv1"
	gs.mu.Lock()
	il := gs.resultMapLocked()["ItemList"].(map[string]any)
	eq0 := il["EquipmentList"].([]any)[0].(map[string]any)
	eq0["OwnerCharacterCategory"] = 1
	eq0["OwnerCharacterId"] = "Ch000100101"
	targetEqMasterID := strField(eq0, "MasterEquipmentId")
	targetEqID := toInt64(eq0["Id"], 0)
	_ = gs.saveUserDataLocked()
	gs.mu.Unlock()

	doJSONReq(t, h, "POST", "/console/api/save/mutate", map[string]any{
		"slot_id": slotID,
		"op":      "set_account_systems",
		"params":  map[string]any{"equipments": "all_lv1", "amulets": "all_lv1"},
	})
	gs.mu.RLock()
	ilAfter := gs.resultMapLocked()["ItemList"].(map[string]any)
	eqsAfter := ilAfter["EquipmentList"].([]any)
	amsAfter := ilAfter["amulet_list"].([]any)
	gs.mu.RUnlock()

	foundOwner := false
	for _, raw := range eqsAfter {
		em := raw.(map[string]any)
		if toInt(em["CurrentLevel"], -1) != 1 || toInt(em["MaxLevel"], -1) != 10 || toInt(em["CurrentExp"], -1) != 0 || toInt(em["break_limit"], -1) != 1 {
			t.Fatalf("equipments all_lv1 must set PascalCase CurrentLevel=1 MaxLevel=10 CurrentExp=0 break_limit=1, got %v", em)
		}
		if _, hasLower := em["current_level"]; hasLower {
			t.Fatalf("EquipmentList must NOT carry bogus snake_case current_level: %v", em)
		}
		if strField(em, "MasterEquipmentId") == targetEqMasterID {
			if strField(em, "OwnerCharacterId") != "Ch000100101" || toInt64(em["Id"], 0) != targetEqID {
				t.Fatalf("EquipmentList owner link not preserved: %v", em)
			}
			foundOwner = true
		}
	}
	if !foundOwner {
		t.Fatalf("expected equipped %s to be preserved", targetEqMasterID)
	}
	am0 := amsAfter[0].(map[string]any)
	if toInt(am0["current_level"], -1) != 1 || toInt(am0["max_level"], -1) != 10 || toInt(am0["break_limit"], -1) != 1 {
		t.Fatalf("amulets all_lv1 must set current_level=1 max_level=10 break_limit=1, got %v", am0)
	}
}

func TestEconomyModeDecoupledFromSaveMode(t *testing.T) {
	gs := newTestGameState(t, t.TempDir())
	h := gs.NewHandler()

	// Create fresh slot (Rank 1, mode="fresh", economy="normal")
	cr := doJSONReq(t, h, "POST", "/console/api/slots/create", map[string]any{
		"mode": "fresh", "name": "FreshDecoupled", "switch": true,
	})
	slotID := cr["active_slot_id"].(string)

	// Toggle economy to sandbox: MUST NOT mutate sm.Mode or gs.Cfg.SaveMode to full_max,
	// MUST NOT trigger full_max normalize backfill, and MUST keep maxCharLevelForPlayerLocked() == Rank (1).
	ecoResp := doJSONReq(t, h, "POST", "/console/api/slots/economy", map[string]any{
		"slot_id": slotID, "economy_mode": "sandbox",
	})
	if ecoResp["economy_mode"] != "sandbox" {
		t.Fatalf("expected economy_mode=sandbox, got %v", ecoResp)
	}
	gs.mu.Lock()
	sm := gs.findSlotMetaLocked(slotID)
	cfgMode := gs.Cfg.SaveMode
	actMode := gs.activeSlotModeLocked()
	isFreshEco := gs.isFreshModeLocked()
	capLv := gs.maxCharLevelForPlayerLocked()
	normed := gs.normalizeImportedSaveLocked(deepCloneAny(gs.UserData).(map[string]any))
	gs.mu.Unlock()

	if sm.Mode != "fresh" || cfgMode != "fresh" || actMode != "fresh" {
		t.Fatalf("toggling economy_mode must NOT alter slot/cfg mode: sm=%q cfg=%q act=%q", sm.Mode, cfgMode, actMode)
	}
	if isFreshEco {
		t.Fatalf("sandbox economy must set isFreshModeLocked=false")
	}
	if capLv != 1 {
		t.Fatalf("maxCharLevelForPlayerLocked at Rank 1 must stay 1 in sandbox economy, got %d", capLv)
	}
	if mp, _ := normed["result"].(map[string]any)["MissionProgressList"].([]any); len(mp) > 0 {
		t.Fatalf("fresh slot in sandbox economy must NOT receive full_max MissionProgressList backfill (len=%d)", len(mp))
	}
}

func TestSubQuestStarsTrialsAndSecretBoxesAcrossPresetsAndBattleWin(t *testing.T) {
	gs := newTestGameState(t, t.TempDir())
	h := gs.NewHandler()

	countRewards := func(res map[string]any) (subAch, subTri, subBox, mainBox int) {
		if arr, ok := res["AchievementList"].([]any); ok {
			for _, it := range arr {
				if m, ok2 := it.(map[string]any); ok2 && toInt(m["quest_type"], 0) == 2 {
					subAch++
				}
			}
		}
		if arr, ok := res["TrialList"].([]any); ok {
			for _, it := range arr {
				if m, ok2 := it.(map[string]any); ok2 && toInt(m["quest_type"], 0) == 2 {
					subTri++
				}
			}
		}
		if arr, ok := res["userQuestTreasureBox"].([]any); ok {
			for _, it := range arr {
				if m, ok2 := it.(map[string]any); ok2 {
					switch toInt(m["quest_type"], 0) {
					case 1:
						mainBox++
					case 2:
						subBox++
					}
				}
			}
		}
		return
	}

	// 1. Default full_max slot must have 100% SubQuest stars (504 -> unlocks all 12 Hard + 7/14/21 chests),
	//    trials (336 -> 2/2 per battle), secret boxes (120 -> 5/5 per group), and Main secret boxes (109).
	gs.mu.RLock()
	sa, st, sb, mb := countRewards(gs.resultMapLocked())
	gs.mu.RUnlock()
	if sa != 504 || st != 336 || sb != 120 || mb != 109 {
		t.Fatalf("full_max rewards mismatch: subAch=%d subTri=%d subBox=%d mainBox=%d (want 504/336/120/109)", sa, st, sb, mb)
	}

	// 2. Legacy full_max save with empty AchievementList/TrialList/userQuestTreasureBox auto-heals losslessly
	gs.mu.Lock()
	legacyFull := deepCloneAny(gs.UserData).(map[string]any)
	lRes := legacyFull["result"].(map[string]any)
	lRes["AchievementList"] = []any{}
	lRes["TrialList"] = []any{}
	lRes["userQuestTreasureBox"] = []any{}
	healedFull := gs.normalizeImportedSaveForModeLocked(legacyFull, "full_max")
	gs.mu.Unlock()
	sa, st, sb, mb = countRewards(healedFull["result"].(map[string]any))
	if sa != 504 || st != 336 || sb != 120 || mb != 109 {
		t.Fatalf("legacy full_max auto-heal failed: subAch=%d subTri=%d subBox=%d mainBox=%d", sa, st, sb, mb)
	}

	// 3. part1_clear (R100) preset: Sub Ch 1-6 (half) have 252 stars (21 per Normal/Hard -> Hard 1-6 unlocked),
	//    168 trials (2/2), 60 secret boxes (5/5), Ch 7-12 stay 0, and Main Part 1 has all 109 secret boxes.
	cr := doJSONReq(t, h, "POST", "/console/api/slots/create", map[string]any{
		"mode": "part1_clear", "name": "R100SubCheck", "switch": true,
	})
	slotID := cr["active_slot_id"].(string)
	gs.mu.RLock()
	p1Res := gs.resultMapLocked()
	sa, st, sb, mb = countRewards(p1Res)
	// Verify Ch 7-12 have zero stars/trials/boxes in part1_clear
	for _, key := range []struct{ f, q string }{{"AchievementList", "MasterQuestId"}, {"TrialList", "MasterQuestId"}, {"userQuestTreasureBox", "master_quest_id"}} {
		for _, it := range p1Res[key.f].([]any) {
			qid := strField(it.(map[string]any), key.q)
			if strings.HasPrefix(qid, "Sub_07_") || strings.HasPrefix(qid, "Sub_12_") {
				gs.mu.RUnlock()
				t.Fatalf("part1_clear must not pre-claim Ch 7-12 %s: %s", key.f, qid)
			}
		}
	}
	// Verify legacy part1_clear auto-heal also restores exact 252/168/60/109
	legacyP1 := deepCloneAny(gs.UserData).(map[string]any)
	gs.mu.RUnlock()
	if sa != 252 || st != 168 || sb != 60 || mb != 109 {
		t.Fatalf("part1_clear rewards mismatch: subAch=%d subTri=%d subBox=%d mainBox=%d (want 252/168/60/109)", sa, st, sb, mb)
	}
	lpRes := legacyP1["result"].(map[string]any)
	lpRes["AchievementList"] = []any{}
	lpRes["TrialList"] = []any{}
	lpRes["userQuestTreasureBox"] = []any{}
	gs.mu.Lock()
	healedP1 := gs.normalizeImportedSaveForModeLocked(legacyP1, "part1_clear")
	gs.mu.Unlock()
	sa, st, sb, mb = countRewards(healedP1["result"].(map[string]any))
	if sa != 252 || st != 168 || sb != 60 || mb != 109 {
		t.Fatalf("legacy part1_clear auto-heal failed: subAch=%d subTri=%d subBox=%d mainBox=%d", sa, st, sb, mb)
	}

	// 4. Save Editor set_content_clears sub_quests="all" -> 504/336/120, sub_quests="none" -> 0/0/0
	doJSONReq(t, h, "POST", "/console/api/save/mutate", map[string]any{
		"slot_id": slotID, "op": "set_content_clears", "params": map[string]any{"sub_quests": "all"},
	})
	gs.mu.RLock()
	sa, st, sb, _ = countRewards(gs.resultMapLocked())
	gs.mu.RUnlock()
	if sa != 504 || st != 336 || sb != 120 {
		t.Fatalf("editor sub_quests=all mismatch: %d/%d/%d (want 504/336/120)", sa, st, sb)
	}
	doJSONReq(t, h, "POST", "/console/api/save/mutate", map[string]any{
		"slot_id": slotID, "op": "set_content_clears", "params": map[string]any{"sub_quests": "none"},
	})
	gs.mu.RLock()
	sa, st, sb, _ = countRewards(gs.resultMapLocked())
	gs.mu.RUnlock()
	if sa != 0 || st != 0 || sb != 0 {
		t.Fatalf("editor sub_quests=none mismatch: %d/%d/%d (want 0/0/0)", sa, st, sb)
	}

	// 5. Real /v1/battle/win: two trials sharing index=0 (Sub_01_01_Normal_b_01 & _02) MUST BOTH persist,
	//    and simulationTreasureEventIdList MUST persist & echo back in userQuestTreasureBox.
	bw := doJSONReq(t, h, "POST", "/v1/battle/win", map[string]any{
		"questId":                       "Sub_01_01_Normal_b",
		"battleId":                      "Sub_01_01_Normal_b",
		"mainCharacterIdList":           []string{"Ch000100101"},
		"simulationTreasureEventIdList": []string{"Sub_01_01_Normal_b_Box_01"},
		"achievementList": []any{
			map[string]any{"battleConditionId": "BattleCondition_Def_Sub_Achievement_01", "index": 0},
			map[string]any{"battleConditionId": "BattleCondition_Def_Sub_Achievement_01", "index": 1},
			map[string]any{"battleConditionId": "BattleCondition_Def_Sub_Achievement_01", "index": 2},
		},
		"trialList": []any{
			map[string]any{"battleConditionId": "Sub_01_01_Normal_b_01", "index": 0, "rewardId": "Reward_Trial_Sub_01_01_Normal_b_01"},
			map[string]any{"battleConditionId": "Sub_01_01_Normal_b_02", "index": 0, "rewardId": "Reward_Trial_Sub_01_01_Normal_b_02"},
		},
	})["result"].(map[string]any)
	respBoxes, _ := bw["userQuestTreasureBox"].([]any)
	if len(respBoxes) != 1 || strField(respBoxes[0].(map[string]any), "master_secret_treasure_id") != "Sub_01_01_Normal_b_Box_01" {
		t.Fatalf("battle/win must return acquired userQuestTreasureBox, got %v", respBoxes)
	}
	gs.mu.RLock()
	sa, st, sb, _ = countRewards(gs.resultMapLocked())
	gs.mu.RUnlock()
	if sa != 3 || st != 2 || sb != 1 {
		t.Fatalf("battle/win persistence mismatch: subAch=%d subTri=%d subBox=%d (want 3/2/1)", sa, st, sb)
	}
}

func TestSaveEditorFullMaxDowngradePreserved(t *testing.T) {
	gs := newTestGameState(t, t.TempDir())
	h := gs.NewHandler()

	// Create full_max slot and switch to it
	st, cr := doJSONReqWithStatus(t, h, "POST", "/console/api/slots/create", map[string]any{
		"mode": "full_max", "name": "FullMaxDowngrade", "switch": true,
	})
	if st != 200 || cr["ok"] != true {
		t.Fatalf("create full_max slot failed: %d %v", st, cr)
	}

	// Downgrade Lv.120 character class_level=2
	st, mutChar := doJSONReqWithStatus(t, h, "POST", "/console/api/save/mutate", map[string]any{
		"op":     "batch_characters",
		"params": map[string]any{"class_level": 2},
	})
	if st != 200 || mutChar["ok"] != true {
		t.Fatalf("batch_characters class_level=2 failed: %d %v", st, mutChar)
	}

	// Downgrade memory_book_level=3, equipments=all_lv1, amulets=all_lv1
	st, mutSys := doJSONReqWithStatus(t, h, "POST", "/console/api/save/mutate", map[string]any{
		"op": "set_account_systems",
		"params": map[string]any{
			"memory_book_level": 3,
			"equipments":        "all_lv1",
			"amulets":           "all_lv1",
		},
	})
	if st != 200 || mutSys["ok"] != true {
		t.Fatalf("set_account_systems downgrade failed: %d %v", st, mutSys)
	}

	gs.mu.RLock()
	res := gs.resultMapLocked()
	// Verify Lv.120 characters kept class_level == 2
	checkedChars := 0
	if cl, ok := res["CharacterList"].(map[string]any); ok {
		for _, ck := range []string{"mainCharacterList", "supportCharacterList"} {
			if arr, ok := cl[ck].([]any); ok {
				for _, it := range arr {
					if ch, ok := it.(map[string]any); ok && toInt(ch["level"], 0) >= 120 {
						checkedChars++
						if got := toInt(ch["class_level"], -1); got != 2 {
							gs.mu.RUnlock()
							t.Fatalf("full_max downgrade overwritten: %s %s level=%v class_level=%d (want 2)",
								ck, strField(ch, "master_character_id"), ch["level"], got)
						}
					}
				}
			}
		}
	}
	if checkedChars == 0 {
		gs.mu.RUnlock()
		t.Fatalf("expected at least one Lv.120 character in full_max save")
	}

	// Verify memory_book_node_list kept level <= 3
	if mb, ok := res["memory_book"].(map[string]any); ok {
		if arr, ok := mb["memory_book_node_list"].([]any); ok && len(arr) > 0 {
			for i, it := range arr {
				if m, ok := it.(map[string]any); ok {
					if got := toInt(m["level"], -1); got != 3 {
						gs.mu.RUnlock()
						t.Fatalf("memory_book_node_list[%d] level=%d (want 3)", i, got)
					}
				}
			}
		} else {
			gs.mu.RUnlock()
			t.Fatalf("expected non-empty memory_book_node_list")
		}
	}

	// Verify equipments and amulets stayed at Lv.1
	if il, ok := res["ItemList"].(map[string]any); ok {
		if arr, ok := il["EquipmentList"].([]any); ok && len(arr) > 0 {
			eq := arr[0].(map[string]any)
			if toInt(eq["CurrentLevel"], -1) != 1 {
				gs.mu.RUnlock()
				t.Fatalf("EquipmentList[0].CurrentLevel=%v (want 1)", eq["CurrentLevel"])
			}
		}
		if arr, ok := il["amulet_list"].([]any); ok && len(arr) > 0 {
			am := arr[0].(map[string]any)
			if toInt(am["current_level"], -1) != 1 {
				gs.mu.RUnlock()
				t.Fatalf("amulet_list[0].current_level=%v (want 1)", am["current_level"])
			}
		}
	}
	gs.mu.RUnlock()
}

func TestSaveResetClearsUndoAndSyncsDefaultName(t *testing.T) {
	saveDir := t.TempDir()
	gs := newTestGameState(t, saveDir)
	h := gs.NewHandler()

	// Switch game language to en so default player name differs from ja/zh-TW
	doJSONReq(t, h, "POST", "/console/api/config", map[string]any{"language": "en"})

	// Create an undo_state.json in the active slot directory
	gs.mu.RLock()
	activeID := gs.Slots.ActiveSlotID
	undoPath := filepath.Join(gs.slotDir(activeID), "undo_state.json")
	genBefore := gs.GachaGen
	gs.mu.RUnlock()
	if err := os.WriteFile(undoPath, []byte(`{"result":{}}`), 0o644); err != nil {
		t.Fatalf("seed undo_state.json failed: %v", err)
	}

	st, rst := doJSONReqWithStatus(t, h, "POST", "/console/api/save/reset", map[string]any{"mode": "fresh"})
	if st != 200 || rst["ok"] != true {
		t.Fatalf("/console/api/save/reset failed: %d %v", st, rst)
	}

	if _, err := os.Stat(undoPath); !os.IsNotExist(err) {
		t.Fatalf("expected undo_state.json to be removed by /console/api/save/reset, err=%v", err)
	}

	gs.mu.RLock()
	ud, _ := gs.resultMapLocked()["UserData"].(map[string]any)
	gotName := strField(ud, "name")
	wantName := defaultNameForLang("en")
	genAfter := gs.GachaGen
	gs.mu.RUnlock()
	if gotName != wantName {
		t.Fatalf("expected default player name %q after reset, got %q", wantName, gotName)
	}
	if genAfter <= genBefore {
		t.Fatalf("expected gacha_gen to increment on /console/api/save/reset: before=%d after=%d", genBefore, genAfter)
	}
}
