package offlinecore

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func doRawReq(h http.Handler, method, path string, body any) (int, []byte, time.Duration) {
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Host = "127.0.0.1:18590"
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	start := time.Now()
	h.ServeHTTP(rec, req)
	return rec.Code, rec.Body.Bytes(), time.Since(start)
}

func TestCoreRaceConcurrentEndpoints(t *testing.T) {
	saveDir := t.TempDir()
	gs := newTestGameState(t, saveDir)
	h := gs.NewHandler()

	// Ensure tests run against fresh missing keys first so any RLock write immediately triggers -race.
	gs.mu.Lock()
	res := gs.resultMapLocked()
	delete(res, "offline_social_state")
	delete(res, "offline_guild_ex_state")
	gs.mu.Unlock()

	var wg sync.WaitGroup
	errCh := make(chan string, 32)
	report := func(msg string) {
		select {
		case errCh <- msg:
		default:
		}
	}

	const workers = 6
	const iters = 8

	// 1. Concurrent HandleRanking (RLock path)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < iters; j++ {
				code, _, _ := doRawReq(h, "POST", "/v1/ranking/load_guild_quest_ex_ranking_data", map[string]any{
					"aggregation_type": 2,
				})
				if code != 200 {
					report(fmt.Sprintf("ranking status %d", code))
					return
				}
			}
		}()
	}

	// 2. Concurrent /offline/guild_ex/era_projection (RLock path)
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < iters; j++ {
				code, _, _ := doRawReq(h, "GET", "/offline/guild_ex/era_projection?schedule_id=60", nil)
				if code != 200 {
					report(fmt.Sprintf("era_projection status %d", code))
					return
				}
			}
		}()
	}

	// 3. Concurrent quest/end
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < iters; j++ {
				code, _, _ := doRawReq(h, "POST", "/v1/quest/end", map[string]any{
					"questId": "Main_001_01_m",
					"isClear": true,
				})
				if code != 200 {
					report(fmt.Sprintf("quest/end status %d", code))
					return
				}
			}
		}()
	}

	// 4. Concurrent gacha/roll
	wg.Add(1)
	go func() {
		defer wg.Done()
		for j := 0; j < 4; j++ {
			code, raw, _ := doRawReq(h, "POST", "/v1/gacha/roll", map[string]any{
				"gachaGroupId":  "Other_Tutorial1",
				"appearNumber":  1,
				"gachaId":       "Other_Tutorial1_01",
				"buttonId":      "チュートリアル_10回引く",
				"tryRollNumber": 10,
			})
			if code != 200 || !json.Valid(raw) {
				report(fmt.Sprintf("gacha/roll status %d valid=%v", code, json.Valid(raw)))
				return
			}
		}
	}()

	// 5. Concurrent /console/api/status & read-only v1 endpoints
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < iters; j++ {
				if code, raw, _ := doRawReq(h, "GET", "/console/api/status", nil); code != 200 || !json.Valid(raw) {
					report(fmt.Sprintf("console status %d valid=%v", code, json.Valid(raw)))
					return
				}
				if code, _, _ := doRawReq(h, "POST", "/v1/oracle_liberator/get_data", map[string]any{}); code != 200 {
					report(fmt.Sprintf("oracle_liberator status %d", code))
					return
				}
				if code, _, _ := doRawReq(h, "POST", "/v1/story/confirm", map[string]any{}); code != 200 {
					report(fmt.Sprintf("story/confirm status %d", code))
					return
				}
				if code, _, _ := doRawReq(h, "POST", "/v1/gacha/list", map[string]any{}); code != 200 {
					report(fmt.Sprintf("gacha/list status %d", code))
					return
				}
			}
		}()
	}

	// 6. Concurrent explicit saves
	wg.Add(1)
	go func() {
		defer wg.Done()
		for j := 0; j < 4; j++ {
			gs.mu.Lock()
			err := gs.saveUserDataLocked()
			gs.mu.Unlock()
			if err != nil {
				report(fmt.Sprintf("saveUserDataLocked err: %v", err))
				return
			}
		}
	}()

	wg.Wait()
	close(errCh)
	for msg := range errCh {
		t.Fatal(msg)
	}
}

func TestTutorialAndMutationRTT(t *testing.T) {
	saveDir := t.TempDir()
	gs := newTestGameState(t, saveDir)
	// Confirm testing.Testing() keeps defaults at 0.
	if gs.MinMutationRTT != 0 || gs.TutorialGachaRTT != 0 {
		t.Fatalf("expected 0 default RTT under go test, got min=%v tut=%v", gs.MinMutationRTT, gs.TutorialGachaRTT)
	}
	gs.MinMutationRTT = 240 * time.Millisecond
	gs.TutorialGachaRTT = 400 * time.Millisecond
	h := gs.NewHandler()

	// Fresh slot so Other_Tutorial1 yields newly acquired Ch002700103 + both bonus popup items.
	doJSONReq(t, h, "POST", "/console/api/slots/create", map[string]any{
		"name":   "RTTFresh",
		"mode":   "fresh",
		"switch": true,
	})

	// 1. Other_Tutorial1 gacha/roll -> >= 360ms, contains Item_Stone_Free, Item_rune_master_01, Ch002700103
	code, raw, elapsed := doRawReq(h, "POST", "/v1/gacha/roll", map[string]any{
		"gachaGroupId":         "Other_Tutorial1",
		"appearNumber":         1,
		"gachaId":              "Other_Tutorial1_01",
		"buttonId":             "チュートリアル_10回引く",
		"tryRollNumber":        10,
		"tutorialProgressType": 16,
	})
	if code != 200 {
		t.Fatalf("tutorial gacha roll status %d", code)
	}
	if elapsed < 360*time.Millisecond {
		t.Fatalf("expected tutorial gacha RTT >= 360ms, got %v", elapsed)
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("invalid tutorial gacha JSON: %v", err)
	}
	res := parsed["result"].(map[string]any)
	foundSSR := false
	for _, e := range res["GachaEmisions"].(map[string]any)["GachaEmissions"].([]any) {
		if strField(e.(map[string]any), "ItemId") == "Ch002700103" {
			foundSSR = true
		}
	}
	if !foundSSR {
		t.Fatalf("expected Ch002700103 in Other_Tutorial1 emissions")
	}
	bonusMap := map[string]int{}
	for _, b := range res["BonusList"].([]any) {
		bm := b.(map[string]any)
		bonusMap[strField(bm, "master_id")] += toInt(bm["amount"], 0)
	}
	if bonusMap["Item_Stone_Free"] < 50 {
		t.Fatalf("expected Item_Stone_Free >= 50 in BonusList, got %v", bonusMap)
	}
	if bonusMap["Item_rune_master_01"] < 5 {
		t.Fatalf("expected Item_rune_master_01 >= 5 in BonusList, got %v", bonusMap)
	}
	// Verify player_all_asset and bonus_player_all_asset are both present and identical.
	paJSON, _ := json.Marshal(res["player_all_asset"])
	bpaJSON, _ := json.Marshal(res["bonus_player_all_asset"])
	if !bytes.Equal(paJSON, bpaJSON) || len(paJSON) <= 2 {
		t.Fatalf("expected identical non-empty player_all_asset and bonus_player_all_asset")
	}

	// 2. Normal mutation (user/recover_stamina) -> >= 200ms
	code, _, elapsed = doRawReq(h, "POST", "/v1/user/recover_stamina", map[string]any{})
	if code != 200 {
		t.Fatalf("recover_stamina status %d", code)
	}
	if elapsed < 200*time.Millisecond {
		t.Fatalf("expected recover_stamina RTT >= 200ms, got %v", elapsed)
	}

	// 3. Non-delayed paths must never receive MinMutationRTT delay.
	for _, tc := range []struct {
		method string
		path   string
	}{
		{"GET", "/offline/slot/active"},
		{"POST", "/v1/user/load_user_data"},
	} {
		code, _, elapsed = doRawReq(h, tc.method, tc.path, map[string]any{})
		if code != 200 {
			t.Fatalf("%s %s status %d", tc.method, tc.path, code)
		}
		if elapsed >= 100*time.Millisecond {
			t.Fatalf("expected non-delayed path %s %s < 100ms, got %v", tc.method, tc.path, elapsed)
		}
	}
	// /console/api/status bypasses handleV1/MinMutationRTT entirely (verify zero added RTT vs MinMutationRTT=0).
	gs.MinMutationRTT = 0
	code, _, statusBase := doRawReq(h, "GET", "/console/api/status", nil)
	if code != 200 {
		t.Fatalf("GET /console/api/status baseline status %d", code)
	}
	gs.MinMutationRTT = 500 * time.Millisecond
	code, _, statusWithRTT := doRawReq(h, "GET", "/console/api/status", nil)
	if code != 200 {
		t.Fatalf("GET /console/api/status with RTT status %d", code)
	}
	if statusWithRTT >= 450*time.Millisecond && statusWithRTT-statusBase >= 250*time.Millisecond {
		t.Fatalf("GET /console/api/status appears delayed by MinMutationRTT (base=%v withRTT=%v)", statusBase, statusWithRTT)
	}
	gs.MinMutationRTT = 240 * time.Millisecond
	// Double-check endpoint classifier directly.
	for _, ro := range []string{"user/load_user_data", "user/load_mypage_data", "gacha/list", "gacha/get_providing_ratio", "story/confirm"} {
		if gs.isMinRTTMutationEndpoint(ro) {
			t.Fatalf("read-only endpoint %q must not be in MinMutationRTT list", ro)
		}
	}

	// 4. Context cancellation aborts RTT wait cleanly.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	req := httptest.NewRequest("POST", "/v1/user/recover_stamina", strings.NewReader("{}")).WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	start := time.Now()
	h.ServeHTTP(rec, req)
	if d := time.Since(start); d >= 180*time.Millisecond {
		t.Fatalf("expected cancelled request to return early, got %v", d)
	}
}

func TestQuestEndPendingUnlocksAndSlotReset(t *testing.T) {
	saveDir := t.TempDir()
	gs := newTestGameState(t, saveDir)
	h := gs.NewHandler()

	// Seed ActiveBtl via battle/start and verify battle/win deletes it.
	startRes := doJSONReq(t, h, "POST", "/v1/battle/start", map[string]any{
		"questId":  "Main_001_01_m",
		"battleId": "btl_win_1",
	})["result"].(map[string]any)
	if strField(startRes, "battle_id") != "btl_win_1" {
		t.Fatalf("unexpected battle_id: %v", startRes)
	}
	doJSONReq(t, h, "POST", "/v1/battle/win", map[string]any{
		"questId":  "Main_001_01_m",
		"battleId": "btl_win_1",
	})
	gs.mu.RLock()
	_, stillWin := gs.ActiveBtl["btl_win_1"]
	gs.mu.RUnlock()
	if stillWin {
		t.Fatalf("expected battle/win to delete ActiveBtl[btl_win_1]")
	}

	// Seed PendingUnlocks and verify quest/end consumes and clears it so user/update_user_data doesn't repeat it.
	gs.mu.Lock()
	gs.LastBattleWinQID = "Main_001_01_m"
	gs.PendingUnlocks = []int{500, 501}
	gs.mu.Unlock()

	qEnd := doJSONReq(t, h, "POST", "/v1/quest/end", map[string]any{
		"questId": "Main_001_01_m",
		"isClear": true,
	})["result"].(map[string]any)
	ulEnd, _ := qEnd["unlock_content_list"].([]any)
	if len(ulEnd) < 2 {
		t.Fatalf("expected quest/end to return PendingUnlocks, got %v", ulEnd)
	}

	upd := doJSONReq(t, h, "POST", "/v1/user/update_user_data", map[string]any{})["result"].(map[string]any)
	ulUpd, _ := upd["unlock_content_list"].([]any)
	if len(ulUpd) != 0 {
		t.Fatalf("expected user/update_user_data NOT to repeat unlock_content_list, got %v", ulUpd)
	}

	// Verify battle/fail also deletes ActiveBtl[bid].
	doJSONReq(t, h, "POST", "/v1/battle/start", map[string]any{
		"questId":  "Main_001_01_m",
		"battleId": "btl_fail_1",
	})
	doJSONReq(t, h, "POST", "/v1/battle/fail", map[string]any{
		"battleId": "btl_fail_1",
	})
	gs.mu.RLock()
	_, stillFail := gs.ActiveBtl["btl_fail_1"]
	gs.mu.RUnlock()
	if stillFail {
		t.Fatalf("expected battle/fail to delete ActiveBtl[btl_fail_1]")
	}

	// Populate all transient fields, then create & switch to a new slot -> all must be cleared.
	gs.mu.Lock()
	gs.ActiveBtl["stale"] = "Main_001_01_m"
	gs.LastBattleWinQID = "Main_001_01_m"
	gs.LastClearedQuest = map[string]any{"MasterQuestId": "Main_001_01_m"}
	gs.PendingAchievements = []any{"a"}
	gs.PendingTrials = []any{"t"}
	gs.PendingUnlocks = []int{99}
	gs.mu.Unlock()

	doJSONReq(t, h, "POST", "/console/api/slots/create", map[string]any{
		"name":   "CleanSlot",
		"mode":   "fresh",
		"switch": true,
	})
	gs.mu.RLock()
	defer gs.mu.RUnlock()
	if len(gs.ActiveBtl) != 0 || gs.LastBattleWinQID != "" || gs.LastClearedQuest != nil ||
		len(gs.PendingAchievements) != 0 || len(gs.PendingTrials) != 0 || len(gs.PendingUnlocks) != 0 {
		t.Fatalf("expected transient battle state cleared after slot switch")
	}
}

func TestWriteAtomicConcurrent(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "concurrent.json")

	var wg sync.WaitGroup
	errCh := make(chan error, 64)
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				payload, _ := json.Marshal(map[string]any{
					"worker": id,
					"iter":   j,
					"pad":    strings.Repeat("x", 1024),
				})
				if err := writeAtomic(target, payload); err != nil {
					errCh <- err
					return
				}
			}
		}(i)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent writeAtomic failed: %v", err)
	}

	b, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read target failed: %v", err)
	}
	var obj map[string]any
	if err := json.Unmarshal(b, &obj); err != nil {
		t.Fatalf("target JSON corrupted: %v", err)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp.") {
			t.Fatalf("leftover temp file found: %s", e.Name())
		}
	}
}

func TestStoryReadUniqueIDs(t *testing.T) {
	saveDir := t.TempDir()
	gs := newTestGameState(t, saveDir)
	h := gs.NewHandler()

	seen := map[int]bool{}
	for i := 1; i <= 5; i++ {
		r := doJSONReq(t, h, "POST", "/v1/story/read", map[string]any{
			"story_id":            fmt.Sprintf("TestStory_%d", i),
			"master_character_id": "Ch000100101",
		})["result"].(map[string]any)
		cs := r["CharacterStory"].(map[string]any)
		id := toInt(cs["Id"], 0)
		if id <= 0 {
			t.Fatalf("invalid story Id: %v", cs)
		}
		if seen[id] {
			t.Fatalf("duplicate story Id %d on iteration %d", id, i)
		}
		seen[id] = true
	}
}

func TestChatMessageMonotonicIDs(t *testing.T) {
	saveDir := t.TempDir()
	gs := newTestGameState(t, saveDir)
	h := gs.NewHandler()

	// Use a fresh slot to avoid rewriting an 8 MB full_max save 105 times under -race.
	doJSONReq(t, h, "POST", "/console/api/slots/create", map[string]any{
		"name":   "ChatFresh",
		"mode":   "fresh",
		"switch": true,
	})

	// Send 105 messages without joining a guild (exercises pure msgs-based monotonicity past 100-item trim).
	for i := 1; i <= 105; i++ {
		doJSONReq(t, h, "POST", "/v1/chat/message", map[string]any{
			"roomId": 1,
			"type":   1,
			"body":   fmt.Sprintf("msg-%d", i),
		})
	}
	res := doJSONReq(t, h, "POST", "/v1/chat/fetch_messages", map[string]any{"roomId": 1})["result"].(map[string]any)
	msgs := res["messages"].([]any)
	if len(msgs) != 100 {
		t.Fatalf("expected 100 trimmed messages, got %d", len(msgs))
	}
	firstID := toInt(msgs[0].(map[string]any)["id"], 0)
	lastID := toInt(msgs[len(msgs)-1].(map[string]any)["id"], 0)
	if firstID != 6 || lastID != 105 {
		t.Fatalf("expected monotonic IDs 6..105 after 105 messages, got %d..%d", firstID, lastID)
	}
	prev := 0
	for _, m := range msgs {
		id := toInt(m.(map[string]any)["id"], 0)
		if id <= prev {
			t.Fatalf("non-monotonic chat message ID %d after %d", id, prev)
		}
		prev = id
	}
}

func TestNoOpSaveSkipped(t *testing.T) {
	saveDir := t.TempDir()
	gs := newTestGameState(t, saveDir)
	h := gs.NewHandler()

	// Ensure save file exists and capture its modtime after an initial query initializes abyssal state.
	doJSONReq(t, h, "POST", "/v1/abyssal_maze/update", map[string]any{})
	doJSONReq(t, h, "POST", "/v1/preset/get_or_new", map[string]any{"preset_master_id": "1_1"})

	gs.mu.RLock()
	savePath := gs.activeSlotSavePathLocked()
	gs.mu.RUnlock()
	before, err := os.Stat(savePath)
	if err != nil {
		t.Fatalf("stat savePath failed: %v", err)
	}
	time.Sleep(25 * time.Millisecond)

	// Re-running no-op abyssal_maze/update and preset/get_or_new must not rewrite save_state.json.
	doJSONReq(t, h, "POST", "/v1/abyssal_maze/update", map[string]any{})
	doJSONReq(t, h, "POST", "/v1/preset/get_or_new", map[string]any{"preset_master_id": "1_1"})

	after, err := os.Stat(savePath)
	if err != nil {
		t.Fatalf("stat savePath after failed: %v", err)
	}
	if !after.ModTime().Equal(before.ModTime()) {
		t.Fatalf("expected no-op update/get_or_new to skip save (before=%v after=%v)", before.ModTime(), after.ModTime())
	}
}

func TestGachaGenAndLiteSyncConsistency(t *testing.T) {
	saveDir := t.TempDir()
	gs := newTestGameState(t, saveDir)
	h := gs.NewHandler()

	// (a) /offline/slot/active returns initial gacha_gen >= 1
	act0 := doJSONReq(t, h, "GET", "/offline/slot/active", nil)
	gen0 := uint64(toInt(act0["gacha_gen"], 0))
	if gen0 < 1 {
		t.Fatalf("expected /offline/slot/active gacha_gen >= 1, got %v", act0)
	}

	// Apply filter -> gacha_gen increments
	applyResp := doJSONReq(t, h, "POST", "/offline/gacha/apply", map[string]any{
		"cat": "npick", "ver": "1.2.0", "q": "NO_SUCH_POOL_XYZ_999",
	})
	act1 := doJSONReq(t, h, "GET", "/offline/slot/active", nil)
	gen1 := uint64(toInt(act1["gacha_gen"], 0))
	if gen1 <= gen0 || uint64(toInt(applyResp["gacha_gen"], 0)) != gen1 {
		t.Fatalf("expected gacha_gen to increment on apply: gen0=%d gen1=%d apply=%v", gen0, gen1, applyResp["gacha_gen"])
	}

	// (b) On 0-match filter, lite+sync must match full mode's is_filtered/fallback_unfiltered
	full0 := doJSONReq(t, h, "GET", "/offline/gacha/state?sync=1&page=1&limit=1", nil)
	lite0 := doJSONReq(t, h, "GET", "/offline/gacha/state?sync=1&page=1&limit=1&lite=1", nil)
	if full0["is_filtered"] != false || full0["fallback_unfiltered"] != true {
		t.Fatalf("expected full 0-match fallback, got is_filtered=%v fallback=%v", full0["is_filtered"], full0["fallback_unfiltered"])
	}
	if lite0["is_filtered"] != full0["is_filtered"] || lite0["fallback_unfiltered"] != full0["fallback_unfiltered"] {
		t.Fatalf("lite/full mismatch on 0-match filter: lite=(%v,%v) full=(%v,%v)",
			lite0["is_filtered"], lite0["fallback_unfiltered"], full0["is_filtered"], full0["fallback_unfiltered"])
	}
	if items, ok := lite0["items"].([]any); !ok || len(items) != 0 {
		t.Fatalf("expected empty items for sync+lite poll, got %v", lite0["items"])
	}

	// Pin -> gacha_gen increments
	doJSONReq(t, h, "POST", "/offline/gacha/pin", map[string]any{"id": "NPick00003"})
	act2 := doJSONReq(t, h, "GET", "/offline/slot/active", nil)
	gen2 := uint64(toInt(act2["gacha_gen"], 0))
	if gen2 <= gen1 {
		t.Fatalf("expected gacha_gen to increment on pin: gen1=%d gen2=%d", gen1, gen2)
	}

	// Set jump_target_id -> gacha_gen increments; consume_jump=1&lite=1 MUST NOT clear it
	doJSONReq(t, h, "POST", "/console/api/gacha/prefs", map[string]any{"jump_target_id": "NPick00003"})
	act3 := doJSONReq(t, h, "GET", "/offline/slot/active", nil)
	gen3 := uint64(toInt(act3["gacha_gen"], 0))
	if gen3 <= gen2 {
		t.Fatalf("expected gacha_gen to increment on jump_target set: gen2=%d gen3=%d", gen2, gen3)
	}

	liteJump := doJSONReq(t, h, "GET", "/offline/gacha/state?sync=1&lite=1&consume_jump=1", nil)
	if liteJump["jump_target"] != "NPick00003" {
		t.Fatalf("expected lite poll to observe jump_target NPick00003, got %v", liteJump["jump_target"])
	}
	actAfterLite := doJSONReq(t, h, "GET", "/offline/slot/active", nil)
	if uint64(toInt(actAfterLite["gacha_gen"], 0)) != gen3 {
		t.Fatalf("lite poll with consume_jump=1 must not mutate gacha_gen (want %d got %v)", gen3, actAfterLite["gacha_gen"])
	}

	// Non-lite consume_jump=1 returns jump_target once, clears it, and increments gacha_gen
	fullConsume := doJSONReq(t, h, "GET", "/offline/gacha/state?sync=1&consume_jump=1", nil)
	if fullConsume["jump_target"] != "NPick00003" {
		t.Fatalf("expected non-lite consume_jump to return NPick00003, got %v", fullConsume["jump_target"])
	}
	act4 := doJSONReq(t, h, "GET", "/offline/slot/active", nil)
	gen4 := uint64(toInt(act4["gacha_gen"], 0))
	if gen4 <= gen3 {
		t.Fatalf("expected gacha_gen to increment on consume_jump clear: gen3=%d gen4=%d", gen3, gen4)
	}
	checkCleared := doJSONReq(t, h, "GET", "/offline/gacha/state?sync=1&lite=1", nil)
	if checkCleared["jump_target"] != "" {
		t.Fatalf("expected jump_target cleared after non-lite consume, got %v", checkCleared["jump_target"])
	}

	// Concurrent -race smoke check across RLock readers and Lock writers
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				if id%2 == 0 {
					doJSONReq(t, h, "GET", "/offline/slot/active", nil)
					doJSONReq(t, h, "GET", "/offline/gacha/state?sync=1&lite=1&consume_jump=1", nil)
				} else {
					doJSONReq(t, h, "POST", "/offline/gacha/apply", map[string]any{"cat": "npick"})
					doJSONReq(t, h, "POST", "/offline/gacha/apply", map[string]any{"reset": true})
				}
			}
		}(i)
	}
	wg.Wait()
}
