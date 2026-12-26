package offlinecore

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"
)

func getItemAmount(ud map[string]any, itemID string) int {
	il, _ := ud["ItemList"].(map[string]any)
	if il == nil {
		return 0
	}
	arr, _ := il["AllItemList"].([]any)
	for _, it := range arr {
		m, ok := it.(map[string]any)
		if ok && m["master_item_id"] == itemID {
			return toInt(m["amount"], 0)
		}
	}
	return 0
}

func TestFreshSlotIsolationEpochAndInfiniteCaps(t *testing.T) {
	gs := newTestGameState(t, t.TempDir())
	h := gs.NewHandler()

	// 1. Create fresh slot and verify /offline/slot/active returns slot_id + prefs_epoch=1 + mode="fresh"
	cr := doJSONReq(t, h, "POST", "/console/api/slots/create", map[string]any{
		"name":   "FreshIsoTest",
		"mode":   "fresh",
		"switch": true,
	})
	slotObj, _ := cr["slot"].(map[string]any)
	slotID := strField(slotObj, "id")
	if slotID == "" {
		t.Fatalf("expected created slot id, got %#v", cr)
	}

	act1 := doJSONReq(t, h, "GET", "/offline/slot/active", nil)
	if strField(act1, "slot_id") != slotID || toInt(act1["prefs_epoch"], 0) != 1 || strField(act1, "mode") != "fresh" {
		t.Fatalf("unexpected /offline/slot/active before reset: %#v", act1)
	}

	// 2. Verify fresh save has infinite caps (stamina=9999, Item_Stone_Paid>=999999) and clean SubQuestSkipFilter=[]
	ud := doJSONReq(t, h, "POST", "/v1/user/load_user_data", map[string]any{})["result"].(map[string]any)
	uData := ud["UserData"].(map[string]any)
	if toInt(uData["stamina"], 0) != offlineMaxStaminaCap {
		t.Fatalf("fresh stamina expected %d, got %v", offlineMaxStaminaCap, uData["stamina"])
	}
	if paid := getItemAmount(ud, "Item_Stone_Paid"); paid < offlinePaidStoneCap {
		t.Fatalf("fresh Item_Stone_Paid expected >= %d, got %d", offlinePaidStoneCap, paid)
	}
	sqf, _ := ud["SubQuestSkipFilter"].(map[string]any)
	if chSel, _ := sqf["chapter_selections"].([]any); len(chSel) != 0 {
		t.Fatalf("fresh SubQuestSkipFilter.chapter_selections must be empty [], got %#v", chSel)
	}

	// 3. Reset slot and verify prefs_epoch bumps to 2 (triggers cross-platform PlayerPrefs isolation flush)
	doJSONReq(t, h, "POST", "/console/api/save/reset", map[string]any{"mode": "fresh"})
	act2 := doJSONReq(t, h, "GET", "/offline/slot/active", nil)
	if toInt(act2["prefs_epoch"], 0) != 2 {
		t.Fatalf("expected prefs_epoch=2 after save/reset, got %#v", act2)
	}

	// 4. Verify status reports unlimited_stamina=true in fresh mode per confirmed spec
	st := doJSONReq(t, h, "GET", "/console/api/status", nil)
	cfg, _ := st["config"].(map[string]any)
	if cfg["unlimited_stamina"] != true {
		t.Fatalf("expected unlimited_stamina=true in fresh mode, got %#v", cfg["unlimited_stamina"])
	}

	// 5. Importing legacy poisoned SubQuestSkipFilter [1,2,3,4] auto-repairs to []
	poisoned := map[string]any{
		"UserData": map[string]any{"id": 100001, "name": "Poisoned", "level": 10, "exp": 500, "stamina": 10},
		"CharacterList": map[string]any{
			"mainCharacterList":    []any{},
			"supportCharacterList": []any{},
		},
		"ItemList": map[string]any{
			"AllItemList":   []any{},
			"EquipmentList": []any{},
			"amulet_list":   []any{},
		},
		"SubQuestSkipFilter": map[string]any{
			"chapter_selections": []any{1, 2, 3, 4},
		},
	}
	doJSONReq(t, h, "POST", "/console/api/save/import", poisoned)
	repaired := doJSONReq(t, h, "POST", "/v1/user/load_user_data", map[string]any{})["result"].(map[string]any)
	rsqf, _ := repaired["SubQuestSkipFilter"].(map[string]any)
	if chSel, _ := rsqf["chapter_selections"].([]any); len(chSel) != 0 {
		t.Fatalf("expected poisoned [1,2,3,4] chapter_selections repaired to [], got %#v", chSel)
	}
	if getItemAmount(repaired, "Item_Stone_Paid") < offlinePaidStoneCap {
		t.Fatalf("imported save must enforce Item_Stone_Paid cap >= %d", offlinePaidStoneCap)
	}
}

func TestTutorialSkipOfficialRewardsAndIdempotency(t *testing.T) {
	gs := newTestGameState(t, t.TempDir())
	h := gs.NewHandler()

	doJSONReq(t, h, "POST", "/console/api/slots/create", map[string]any{
		"name":   "FreshTutSkip",
		"mode":   "fresh",
		"switch": true,
	})

	udBefore := doJSONReq(t, h, "POST", "/v1/user/load_user_data", map[string]any{})["result"].(map[string]any)
	freeBefore := getItemAmount(udBefore, "Item_Stone_Free")
	goldBefore := getItemAmount(udBefore, "Item_Currency_Gold")

	// Call tutorial/skip once
	sk1 := doJSONReq(t, h, "POST", "/v1/tutorial/skip", map[string]any{})["result"].(map[string]any)
	cleared, ok := sk1["clearedQuest"].([]any)
	if !ok || len(cleared) < 3 {
		t.Fatalf("tutorial/skip must return clearedQuest array (>=3), got %#v", sk1["clearedQuest"])
	}
	ud1 := doJSONReq(t, h, "POST", "/v1/user/load_user_data", map[string]any{})["result"].(map[string]any)
	u1 := ud1["UserData"].(map[string]any)
	if toInt(u1["level"], 0) != 3 || toInt(u1["exp"], 0) != 30 {
		t.Fatalf("expected GroundRule AfterSkipUserRank=3 Exp=30, got lv=%v exp=%v", u1["level"], u1["exp"])
	}
	freeAfter1 := getItemAmount(ud1, "Item_Stone_Free")
	goldAfter1 := getItemAmount(ud1, "Item_Currency_Gold")
	if freeAfter1 <= freeBefore && goldAfter1 <= goldBefore {
		t.Fatalf("expected Reward_Tutorial_Skip_001 to grant free stone or gold (free %d->%d, gold %d->%d)",
			freeBefore, freeAfter1, goldBefore, goldAfter1)
	}
	// Verify Aren (Ch000100101) & Jeanne (Ch000200102) leveled to Lv 3 Exp 41
	cl1 := ud1["CharacterList"].(map[string]any)
	lv3Count := 0
	for _, it := range cl1["mainCharacterList"].([]any) {
		m := it.(map[string]any)
		cid := strField(m, "master_character_id")
		if cid == "Ch000100101" || cid == "Ch000200102" {
			if toInt(m["level"], 0) == 3 && toInt(m["exp"], 0) == 41 {
				lv3Count++
			}
		}
	}
	if lv3Count != 2 {
		t.Fatalf("expected Aren & Jeanne at Lv3 Exp41 after tutorial/skip, got %d matches", lv3Count)
	}

	// Idempotency check: calling tutorial/skip a second time must NOT double-grant Reward_Tutorial_Skip_001
	doJSONReq(t, h, "POST", "/v1/tutorial/skip", map[string]any{})
	ud2 := doJSONReq(t, h, "POST", "/v1/user/load_user_data", map[string]any{})["result"].(map[string]any)
	if getItemAmount(ud2, "Item_Stone_Free") != freeAfter1 || getItemAmount(ud2, "Item_Currency_Gold") != goldAfter1 {
		t.Fatalf("tutorial/skip not idempotent: free %d->%d, gold %d->%d",
			freeAfter1, getItemAmount(ud2, "Item_Stone_Free"), goldAfter1, getItemAmount(ud2, "Item_Currency_Gold"))
	}
}

func TestMainQuestRewardsFormationMemoryAndPersistence(t *testing.T) {
	gs := newTestGameState(t, t.TempDir())
	h := gs.NewHandler()

	doJSONReq(t, h, "POST", "/console/api/slots/create", map[string]any{
		"name":   "FreshQuestTest",
		"mode":   "fresh",
		"switch": true,
	})
	doJSONReq(t, h, "POST", "/v1/tutorial/skip", map[string]any{})

	ud0 := doJSONReq(t, h, "POST", "/v1/user/load_user_data", map[string]any{})["result"].(map[string]any)
	free0 := getItemAmount(ud0, "Item_Stone_Free")
	gold0 := getItemAmount(ud0, "Item_Currency_Gold")
	u0 := ud0["UserData"].(map[string]any)
	exp0 := toInt(u0["exp"], 0)

	// Start and win Main_004_01_m (not cleared by tutorial skip)
	doJSONReq(t, h, "POST", "/v1/quest/start", map[string]any{"quest_id": "Main_004_01_m"})
	bs := doJSONReq(t, h, "POST", "/v1/battle/start", map[string]any{
		"quest_id":            "Main_004_01_m",
		"mainCharacterIdList": []string{"Ch000100101", "Ch000100201"},
	})["result"].(map[string]any)
	bid := strField(bs, "battle_id")

	bw := doJSONReq(t, h, "POST", "/v1/battle/win", map[string]any{
		"battle_id":           bid,
		"quest_id":            "Main_004_01_m",
		"mainCharacterIdList": []string{"Ch000100101", "Ch000100201"},
		"achievementList":     []any{map[string]any{"battleConditionId": 1, "index": 0}},
	})["result"].(map[string]any)

	qrt := bw["quest_result_temp"].(map[string]any)
	firstDrops, _ := qrt["first_drop_list"].([]any)
	if len(firstDrops) == 0 {
		t.Fatalf("expected non-empty first_drop_list for Main_004_01_m, got %#v", qrt)
	}
	if toInt(qrt["add_user_rank_exp"], 0) <= 0 {
		t.Fatalf("expected positive add_user_rank_exp, got %#v", qrt["add_user_rank_exp"])
	}
	// Verify in-level gauge progress invariant: before_user_rank_exp < before_need_user_rank_exp
	bShow := toInt(qrt["before_user_rank_exp"], -1)
	bNeed := toInt(qrt["before_need_user_rank_exp"], 0)
	if bShow < 0 || bNeed <= 0 || bShow >= bNeed {
		t.Fatalf("rank gauge out of bounds: beforeShow=%d beforeNeed=%d", bShow, bNeed)
	}
	// Verify battle_formation_list has single-object battle_formation_info_list
	bfl, _ := bw["battle_formation_list"].([]any)
	if len(bfl) == 0 {
		t.Fatalf("expected persisted battle_formation_list in battle/win")
	}
	bf0 := bfl[0].(map[string]any)
	if _, isObj := bf0["battle_formation_info_list"].(map[string]any); !isObj {
		t.Fatalf("battle_formation_info_list MUST be single object (not array), got %T: %#v",
			bf0["battle_formation_info_list"], bf0["battle_formation_info_list"])
	}

	// Verify user/update_user_data delivers just-cleared quest + achievements
	upd := doJSONReq(t, h, "POST", "/v1/user/update_user_data", map[string]any{})["result"].(map[string]any)
	if qObj, ok := upd["quest"].(map[string]any); !ok || strField(qObj, "MasterQuestId", "master_quest_id") != "Main_004_01_m" {
		t.Fatalf("update_user_data missing cleared quest Main_004_01_m: %#v", upd["quest"])
	}

	// Reload user data and verify rewards + cumulative EXP + formation persistence
	ud1 := doJSONReq(t, h, "POST", "/v1/user/load_user_data", map[string]any{})["result"].(map[string]any)
	if getItemAmount(ud1, "Item_Stone_Free") <= free0 && getItemAmount(ud1, "Item_Currency_Gold") <= gold0 {
		t.Fatalf("expected rewards persisted after Main_004_01_m win (free %d->%d, gold %d->%d)",
			free0, getItemAmount(ud1, "Item_Stone_Free"), gold0, getItemAmount(ud1, "Item_Currency_Gold"))
	}
	u1 := ud1["UserData"].(map[string]any)
	if toInt(u1["exp"], 0) <= exp0 {
		t.Fatalf("expected cumulative UserData.exp to advance (%d -> %v)", exp0, u1["exp"])
	}
	if _, ok := u1["last_battle_formation"].(map[string]any); !ok {
		t.Fatalf("expected last_battle_formation persisted in UserData")
	}

	// In normal mode, skipping an uncleared quest MUST be rejected.
	skipUncleared := doJSONReq(t, h, "POST", "/v1/quest/skip", map[string]any{
		"quest_id":   "Sub_01_01_Normal_b",
		"skip_count": 1,
	})
	if skipUncleared["error"] == nil {
		t.Fatalf("expected quest/skip on uncleared Sub_01_01_Normal_b to be rejected in normal mode, got %#v", skipUncleared)
	}

	// Clear Sub_01_01_Normal_b once first, then test quest/skip (has gold + DropRewardId + FirstClearRewardId)
	doJSONReq(t, h, "POST", "/v1/battle/win", map[string]any{
		"quest_id":            "Sub_01_01_Normal_b",
		"mainCharacterIdList": []string{"Ch000100101", "Ch000100201"},
	})
	udPreSkip := doJSONReq(t, h, "POST", "/v1/user/load_user_data", map[string]any{})["result"].(map[string]any)
	goldPreSkip := getItemAmount(udPreSkip, "Item_Currency_Gold")
	skRes := doJSONReq(t, h, "POST", "/v1/quest/skip", map[string]any{
		"quest_id":   "Sub_01_01_Normal_b",
		"skip_count": 3,
	})["result"].(map[string]any)
	skQrt := skRes["quest_result_temp"].(map[string]any)
	if len(skQrt["normal_drop_list"].([]any)) == 0 {
		t.Fatalf("expected non-empty normal_drop_list on quest/skip Sub_01_01_Normal_b")
	}
	ud2 := doJSONReq(t, h, "POST", "/v1/user/load_user_data", map[string]any{})["result"].(map[string]any)
	if getItemAmount(ud2, "Item_Currency_Gold") <= goldPreSkip {
		t.Fatalf("expected gold increase on quest/skip Sub_01_01_Normal_b (%d -> %d)",
			goldPreSkip, getItemAmount(ud2, "Item_Currency_Gold"))
	}

	// Test adventure/read & contents_release_tutorial/read persistence
	doJSONReq(t, h, "POST", "/v1/adventure/read", map[string]any{"master_quest_group_id": "Main_01_01"})
	doJSONReq(t, h, "POST", "/v1/contents_release_tutorial/read", map[string]any{"content_id": 42})
	ud3 := doJSONReq(t, h, "POST", "/v1/user/load_user_data", map[string]any{})["result"].(map[string]any)
	advList, _ := ud3["adventure_read_list"].([]any)
	foundAdv := false
	for _, it := range advList {
		if m, ok := it.(map[string]any); ok && strField(m, "master_quest_group_id") == "Main_01_01" {
			foundAdv = true
		}
	}
	if !foundAdv {
		t.Fatalf("adventure/read did not persist Main_01_01 into adventure_read_list: %#v", advList)
	}
}

func TestDualModeGachaPricingDuplicatesAndBonuses(t *testing.T) {
	gs := newTestGameState(t, t.TempDir())
	h := gs.NewHandler()

	// Part A: full_max slot must NOT deduct Free or Paid stones
	udFull0 := doJSONReq(t, h, "POST", "/v1/user/load_user_data", map[string]any{})["result"].(map[string]any)
	fullFree0 := getItemAmount(udFull0, "Item_Stone_Free")
	doJSONReq(t, h, "POST", "/v1/gacha/roll", map[string]any{
		"gachaGroupId": "NPick00297",
		"gachaId":      "NPick00297_01",
		"buttonId":     "無償魔宝石_10回引く",
	})
	udFull1 := doJSONReq(t, h, "POST", "/v1/user/load_user_data", map[string]any{})["result"].(map[string]any)
	if getItemAmount(udFull1, "Item_Stone_Free") != fullFree0 {
		t.Fatalf("full_max mode must never deduct Item_Stone_Free (%d -> %d)",
			fullFree0, getItemAmount(udFull1, "Item_Stone_Free"))
	}

	// Part B: fresh slot deducts Item_Stone_Free faithfully, errors 2001 when short, NEVER deducts Item_Stone_Paid
	doJSONReq(t, h, "POST", "/console/api/slots/create", map[string]any{
		"name":   "FreshGachaTest",
		"mode":   "fresh",
		"switch": true,
	})
	// Set exact Item_Stone_Free = 3500 so 1st 10-pull succeeds (leaves 500) and 2nd fails with error 2001
	gs.mu.Lock()
	gs.setItemAmountLocked("Item_Stone_Free", 3500)
	gs.enforceInfiniteCapsLocked()
	_ = gs.saveUserDataLocked()
	gs.mu.Unlock()

	r1 := doJSONReq(t, h, "POST", "/v1/gacha/roll", map[string]any{
		"gachaGroupId": "NPick00297",
		"gachaId":      "NPick00297_01",
		"buttonId":     "無償魔宝石_10回引く",
	})["result"].(map[string]any)
	newCount := 0
	for _, em := range r1["GachaEmisions"].(map[string]any)["GachaEmissions"].([]any) {
		if em.(map[string]any)["IsNew"] == true {
			newCount++
		}
	}
	wantFree := 500 + 50*newCount // 3500 - 3000 cost + official New_Acquisition_Character_Bonus_FreeGem (50/new char)
	if toInt(r1["freeStoneBalance"], -1) != wantFree {
		t.Fatalf("expected freeStoneBalance=%d (500 + 50*%d new chars) after 3000-stone pull from 3500, got %v", wantFree, newCount, r1["freeStoneBalance"])
	}
	if toInt(r1["paidStoneBalance"], 0) < offlinePaidStoneCap {
		t.Fatalf("expected paidStoneBalance>=%d, got %v", offlinePaidStoneCap, r1["paidStoneBalance"])
	}

	// Verify newly pulled characters have valid initial star count (1..3), skill_cost_limit=5, and InitialSkillId in SetSkillList
	udFresh := doJSONReq(t, h, "POST", "/v1/user/load_user_data", map[string]any{})["result"].(map[string]any)
	skillOwner := map[string]bool{}
	for _, sk := range udFresh["SetSkillList"].([]any) {
		if sm, ok := sk.(map[string]any); ok {
			skillOwner[strField(sm, "master_character_id")] = true
		}
	}
	for _, it := range udFresh["CharacterList"].(map[string]any)["mainCharacterList"].([]any) {
		m := it.(map[string]any)
		cid := strField(m, "master_character_id")
		bl := toInt(m["break_limit"], 0)
		if bl < 1 || bl > 6 {
			t.Fatalf("invalid break_limit=%d on fresh main char %s", bl, cid)
		}
		if toInt(m["skill_cost_limit"], 0) < 5 {
			t.Fatalf("invalid skill_cost_limit=%v on fresh main char %s", m["skill_cost_limit"], cid)
		}
		if !skillOwner[cid] {
			t.Fatalf("fresh main char %s missing InitialSkillId in top-level SetSkillList", cid)
		}
	}

	// Second free-stone 10-pull with only 500 free stones must fail with error code 2001
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/gacha/roll", strings.NewReader(`{"gachaGroupId":"NPick00297","gachaId":"NPick00297_01","buttonId":"無償魔宝石_10回引く"}`))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	var errResp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
		t.Fatalf("invalid json on insufficient gacha roll: %v", err)
	}
	errObj, _ := errResp["error"].(map[string]any)
	if errObj == nil || toInt(errObj["code"], 0) != 2001 {
		t.Fatalf("expected error code 2001 on insufficient free stone, got %#v", errResp)
	}

	// Paid-stone 10-pull MUST succeed in fresh mode and NEVER deduct Item_Stone_Paid!
	rPaid := doJSONReq(t, h, "POST", "/v1/gacha/roll", map[string]any{
		"gachaGroupId": "NPick00297",
		"gachaId":      "NPick00297_01",
		"buttonId":     "有償魔宝石_10回引く",
	})["result"].(map[string]any)
	if toInt(rPaid["paidStoneBalance"], 0) < offlinePaidStoneCap {
		t.Fatalf("fresh paid stone MUST NEVER be deducted: got %v", rPaid["paidStoneBalance"])
	}
	if len(rPaid["GachaEmisions"].(map[string]any)["GachaEmissions"].([]any)) != 10 {
		t.Fatalf("paid 10-pull did not emit 10 items")
	}

	// Verify gacha/list persists UserAssetGachaGroupList roll counts
	gl := doJSONReq(t, h, "GET", "/v1/gacha/list", nil)["result"].(map[string]any)
	uag, _ := gl["UserAssetGachaGroupList"].([]any)
	if len(uag) == 0 {
		t.Fatalf("expected non-empty UserAssetGachaGroupList after gacha rolls")
	}
}

func TestLegeroku500RollMonteCarloNoDeadlock(t *testing.T) {
	gs := newTestGameState(t, t.TempDir())
	h := gs.NewHandler()

	// Use compact fresh slot so 500 sequential disk persists complete in <2s
	doJSONReq(t, h, "POST", "/console/api/slots/create", map[string]any{
		"name":   "LegerokuStress",
		"mode":   "fresh",
		"switch": true,
	})

	// Verify official daily free regular rolls: GroundRule(3) + BoardGameCampaign #100019(3) = 6 free rolls.
	gs.mu.Lock()
	gs.setItemAmountLocked("Item_Dice_Regular_202610", 0)
	gs.mu.Unlock()
	for i := 0; i < 6; i++ {
		freeResp := doJSONReq(t, h, "POST", "/v1/board_game/roll", map[string]any{
			"master_board_game_id": "BoardGame_2026_10",
			"roll_type":            1,
		})
		if freeResp["error"] != nil {
			t.Fatalf("daily free roll %d/6 failed unexpectedly: %#v", i+1, freeResp)
		}
	}
	// Clear any dice randomly awarded while passing Start/landing during the 6 free rolls
	// so the 7th roll strictly tests 0 dice with daily free cap exhausted.
	gs.mu.Lock()
	gs.setItemAmountLocked("Item_Dice_Regular_202610", 0)
	gs.mu.Unlock()
	// 7th roll without dice MUST fail with error (2001).
	errRoll := doJSONReq(t, h, "POST", "/v1/board_game/roll", map[string]any{
		"master_board_game_id": "BoardGame_2026_10",
		"roll_type":            1,
	})
	if errRoll["error"] == nil {
		t.Fatalf("expected 7th roll with 0 dice to fail in normal mode, got %#v", errRoll)
	}

	// Grant exactly 500 Item_Dice_Regular_202610 for the 500-roll Monte Carlo stress test.
	gs.mu.Lock()
	gs.setItemAmountLocked("Item_Dice_Regular_202610", 500)
	gs.mu.Unlock()

	seenEvents := map[int]int{}
	gaugeRewardsGranted := 0
	for i := 0; i < 500; i++ {
		resp := doJSONReq(t, h, "POST", "/v1/board_game/roll", map[string]any{
			"master_board_game_id": "BoardGame_2026_10",
			"roll_type":            1,
		})["result"].(map[string]any)

		voList, _ := resp["boardGameResultValueObjectList"].([]any)
		if len(voList) < 2 {
			t.Fatalf("roll %d: expected >=2 entries in boardGameResultValueObjectList, got %d", i, len(voList))
		}
		for idx, raw := range voList {
			vo := raw.(map[string]any)
			evType := toInt(vo["invokeEventType"], 0)
			diceNum := toInt(vo["diceNumber"], 0)
			seenEvents[evType]++
			// CRITICAL INVARIANT: invokeEventType==5 (Roll-Again #14) MUST NEVER have diceNumber==0!
			if evType == 5 {
				if diceNum < 1 || diceNum > 6 {
					t.Fatalf("roll %d idx %d: DEADLOCK BUG invokeEventType=5 has illegal diceNumber=%d (must be 1..6)!", i, idx, diceNum)
				}
				if idx+1 >= len(voList) {
					t.Fatalf("roll %d idx %d: invokeEventType=5 must chain follow-up landing entry in same queue!", i, idx)
				}
			}
			if idx == 0 && (diceNum < 1 || diceNum > 6) {
				t.Fatalf("roll %d: initial entry diceNumber=%d out of 1..6", i, diceNum)
			}
		}
		if grl, ok := resp["newReceiveGaugeRewardList"].([]any); ok {
			for _, g := range grl {
				gm := g.(map[string]any)
				if strField(gm, "master_id") == "" || toInt(gm["amount"], 0) <= 0 {
					t.Fatalf("roll %d: invalid gauge reward item %#v", i, gm)
				}
				gaugeRewardsGranted++
			}
		}
	}

	// Over 500 rolls on a 24-tile board, every special tile type MUST be hit and all 5 gauge tiers unlocked
	for _, reqType := range []int{1, 3, 5, 7, 8} {
		if seenEvents[reqType] == 0 {
			t.Fatalf("over 500 rolls, expected to hit invokeEventType=%d at least once, counts=%#v", reqType, seenEvents)
		}
	}
	if gaugeRewardsGranted < 5 {
		t.Fatalf("expected >=5 gauge reward items granted across 24/48/72/96/120 milestones, got %d", gaugeRewardsGranted)
	}
}

func TestShopEnhanceMissionAndPackExpansion(t *testing.T) {
	gs := newTestGameState(t, t.TempDir())
	h := gs.NewHandler()

	doJSONReq(t, h, "POST", "/console/api/slots/create", map[string]any{
		"name":   "FreshEconomyTest",
		"mode":   "fresh",
		"switch": true,
	})
	// Raise player rank to 20 and grant materials + currencies for deterministic testing
	gs.mu.Lock()
	udMap := gs.resultMapLocked()["UserData"].(map[string]any)
	udMap["level"] = 20
	gs.setItemAmountLocked("Item_Material_Main_Exp_SR", 10)
	gs.setItemAmountLocked("Item_Currency_Equipment_EX", 500)
	gs.enforceInfiniteCapsLocked()
	_ = gs.saveUserDataLocked()
	gs.mu.Unlock()

	// 1. character/enhance uses real MaterialList.csv EXP, deducts material in fresh, respects player-rank cap
	enh := doJSONReq(t, h, "POST", "/v1/character/enhance", map[string]any{
		"characterId": "Ch000100101",
		"type":        0,
		"itemList":    []any{map[string]any{"itemId": "Item_Material_Main_Exp_SR", "requestCount": 2}},
	})["result"].(map[string]any)
	mc := enh["main_character"].(map[string]any)
	if toInt(mc["level"], 0) < 5 || toInt(mc["level"], 0) > 20 {
		t.Fatalf("expected Ch000100101 level in 5..20 after 2 SR EXP books, got %v", mc["level"])
	}
	ud1 := doJSONReq(t, h, "POST", "/v1/user/load_user_data", map[string]any{})["result"].(map[string]any)
	if rem := getItemAmount(ud1, "Item_Material_Main_Exp_SR"); rem != 8 {
		t.Fatalf("expected Item_Material_Main_Exp_SR deducted 10->8 in fresh mode, got %d", rem)
	}

	// 2. shop/exchange deducts non-paid currency and updates shop_stock_info
	sh1 := doJSONReq(t, h, "POST", "/v1/shop/exchange", map[string]any{
		"GoodsId":       "Shop_Exchange_EquipCoin_01_0006",
		"ExchangeCount": 1,
	})["result"].(map[string]any)
	if _, ok := sh1["shop_stock_info"].(map[string]any); !ok {
		t.Fatalf("expected shop_stock_info in shop/exchange response")
	}
	ud2 := doJSONReq(t, h, "POST", "/v1/user/load_user_data", map[string]any{})["result"].(map[string]any)
	if rem := getItemAmount(ud2, "Item_Currency_Equipment_EX"); rem != 300 {
		t.Fatalf("expected Item_Currency_Equipment_EX deducted 500->300, got %d", rem)
	}

	// 3. shop/exchange with Pack_* item paid in Item_Stone_Paid expands Pack contents and NEVER deducts Paid Stone
	doJSONReq(t, h, "POST", "/v1/shop/exchange", map[string]any{
		"GoodsId":       "Shop_Stone_01_0007",
		"ExchangeCount": 1,
	})
	ud3 := doJSONReq(t, h, "POST", "/v1/user/load_user_data", map[string]any{})["result"].(map[string]any)
	if getItemAmount(ud3, "Item_Stone_Paid") < offlinePaidStoneCap {
		t.Fatalf("Pack purchase MUST NEVER deduct Item_Stone_Paid")
	}

	// 4. mission/receive_reward resolves RewardId and persists IsReceived=true
	mr := doJSONReq(t, h, "POST", "/v1/mission/receive_reward", map[string]any{
		"mission_id_list": []string{"BeginnerMission_Day_01_001"},
	})["result"].(map[string]any)
	if items, _ := mr["item_format_list"].([]any); len(items) == 0 {
		t.Fatalf("expected non-empty item_format_list for BeginnerMission_Day_01_001 reward")
	}
}

func TestFreshTutorialFullLifecycleStage0To100(t *testing.T) {
	gs := newTestGameState(t, t.TempDir())
	h := gs.NewHandler()

	doJSONReq(t, h, "POST", "/console/api/slots/create", map[string]any{
		"name":   "FreshTutorialE2E",
		"mode":   "fresh",
		"switch": true,
	})

	intSet := func(raw any) map[int]bool {
		out := map[int]bool{}
		if arr, ok := raw.([]any); ok {
			for _, v := range arr {
				out[toInt(v, 0)] = true
			}
		}
		return out
	}

	// 1. quest/start advances tutorialProgressType=1
	doJSONReq(t, h, "POST", "/v1/quest/start", map[string]any{
		"quest_id":             "Main_001_01_m",
		"tutorialProgressType": 1,
	})
	ud := doJSONReq(t, h, "POST", "/v1/user/load_user_data", map[string]any{})["result"].(map[string]any)
	if st := toInt(ud["TutorialProgress"].(map[string]any)["Stage"], -1); st != 1 {
		t.Fatalf("expected Stage=1 after quest/start(1), got %d", st)
	}

	// 2. Ch1 battle/win -> quest/end(4): no double-count, SAVEPOINT_4 granted, unlock_content_list emits SettingNumber (1, 11) not UnlockContent (50, 500)
	b1 := doJSONReq(t, h, "POST", "/v1/battle/start", map[string]any{"questId": "Main_001_01_m"})["result"].(map[string]any)
	doJSONReq(t, h, "POST", "/v1/battle/win", map[string]any{
		"questId":             "Main_001_01_m",
		"battleId":            b1["battle_id"],
		"mainCharacterIdList": []string{"Ch000100101", "Ch000200102"},
	})
	qe1 := doJSONReq(t, h, "POST", "/v1/quest/end", map[string]any{
		"questId":              "Main_001_01_m",
		"isClear":              true,
		"tutorialProgressType": 4,
	})["result"].(map[string]any)
	u1 := intSet(qe1["unlock_content_list"])
	if !u1[1] || !u1[11] || u1[50] || u1[500] {
		t.Fatalf("Ch1 unlock_content_list must emit SettingNumbers [1,11] (not 50/500), got %v", qe1["unlock_content_list"])
	}
	if qs, _ := qe1["quests"].([]any); len(qs) != 1 || toInt(qs[0].(map[string]any)["TotalClearCount"], 0) != 1 {
		t.Fatalf("battle/win + quest/end must NOT double-count TotalClearCount, got %v", qe1["quests"])
	}
	doJSONReq(t, h, "POST", "/v1/contents_release/read", map[string]any{"content_id": []int{50, 500}})

	// 3. quest/end with isClear=false MUST NOT mark quest cleared
	doJSONReq(t, h, "POST", "/v1/quest/end", map[string]any{
		"questId": "Main_002_01_m",
		"isClear": false,
	})
	udCheck := doJSONReq(t, h, "POST", "/v1/user/load_user_data", map[string]any{})["result"].(map[string]any)
	for _, it := range udCheck["UserQuestList"].([]any) {
		if strField(it.(map[string]any), "MasterQuestId") == "Main_002_01_m" {
			t.Fatalf("quest/end(isClear=false) must not record clear for Main_002_01_m")
		}
	}

	// 4. Ch2 & Ch3 clears -> Ch3 emits SettingNumber 3 (MyPage unlock, NOT 100!)
	b2 := doJSONReq(t, h, "POST", "/v1/battle/start", map[string]any{"questId": "Main_002_01_m"})["result"].(map[string]any)
	doJSONReq(t, h, "POST", "/v1/battle/win", map[string]any{"questId": "Main_002_01_m", "battleId": b2["battle_id"]})
	qe2 := doJSONReq(t, h, "POST", "/v1/quest/end", map[string]any{"questId": "Main_002_01_m", "isClear": true, "tutorialProgressType": 8})["result"].(map[string]any)
	if u2 := intSet(qe2["unlock_content_list"]); !u2[2] {
		t.Fatalf("Ch2 unlock_content_list must contain SettingNumber 2, got %v", qe2["unlock_content_list"])
	}
	doJSONReq(t, h, "POST", "/v1/contents_release/read", map[string]any{"content_id": []int{1}})

	b3 := doJSONReq(t, h, "POST", "/v1/battle/start", map[string]any{"questId": "Main_003_01_m"})["result"].(map[string]any)
	doJSONReq(t, h, "POST", "/v1/battle/win", map[string]any{"questId": "Main_003_01_m", "battleId": b3["battle_id"]})
	qe3 := doJSONReq(t, h, "POST", "/v1/quest/end", map[string]any{"questId": "Main_003_01_m", "isClear": true, "tutorialProgressType": 13})["result"].(map[string]any)
	if u3 := intSet(qe3["unlock_content_list"]); !u3[3] || u3[100] {
		t.Fatalf("Ch3 unlock_content_list must contain SettingNumber 3 (not 100), got %v", qe3["unlock_content_list"])
	}
	doJSONReq(t, h, "POST", "/v1/contents_release/read", map[string]any{"content_id": []int{100}})
	udAfterRead := doJSONReq(t, h, "POST", "/v1/user/load_user_data", map[string]any{})["result"].(map[string]any)
	if rem := udAfterRead["unlock_content_list"].([]any); len(rem) != 0 {
		t.Fatalf("unlock_content_list must be empty after reading [50,500,1,100], got %v", rem)
	}

	// 5. MyPage open (Stage 14 -> 15) grants SAVEPOINT_15 (EXP books + stones + gold)
	doJSONReq(t, h, "POST", "/v1/tutorial/progress", map[string]any{"tutorialProgressType": 14})
	doJSONReq(t, h, "POST", "/v1/tutorial/progress", map[string]any{"tutorialProgressType": 15})
	ud15 := doJSONReq(t, h, "POST", "/v1/user/load_user_data", map[string]any{})["result"].(map[string]any)
	if getItemAmount(ud15, "Item_Material_Main_Exp_N") < 50 {
		t.Fatalf("expected SAVEPOINT_15 Item_Material_Main_Exp_N >= 50, got %d", getItemAmount(ud15, "Item_Material_Main_Exp_N"))
	}

	// 6. Tutorial Gacha (Other_Tutorial1, tutorialProgressType=16):
	//    must guarantee SSR Ch002700103, emit BOTH Item_Stone_Free (Bucket 2 popup #1) and Item_rune_master_01 (Bucket 3 popup #2), and persist Stage=16
	gr := doJSONReq(t, h, "POST", "/v1/gacha/roll", map[string]any{
		"gachaGroupId":         "Other_Tutorial1",
		"appearNumber":         1,
		"gachaId":              "Other_Tutorial1_01",
		"buttonId":             "チュートリアル_10回引く",
		"tryRollNumber":        10,
		"tutorialProgressType": 16,
	})["result"].(map[string]any)

	ems := gr["GachaEmisions"].(map[string]any)["GachaEmissions"].([]any)
	if len(ems) != 10 {
		t.Fatalf("expected 10 tutorial gacha emissions, got %d", len(ems))
	}
	foundSSR := false
	for _, e := range ems {
		if strField(e.(map[string]any), "ItemId") == "Ch002700103" {
			foundSSR = true
		}
	}
	if !foundSSR {
		t.Fatalf("expected Other_Tutorial1 10-roll to guarantee featured SSR Ch002700103")
	}

	bonusMap := map[string]int{}
	for _, b := range gr["BonusList"].([]any) {
		bm := b.(map[string]any)
		bonusMap[strField(bm, "master_id")] += toInt(bm["amount"], 0)
	}
	if bonusMap["Item_Stone_Free"] < 50 {
		t.Fatalf("Tutorial Gacha BonusList MUST contain Item_Stone_Free >= 50 (for BonusGrantPopup #1), got %v", bonusMap)
	}
	if bonusMap["Item_rune_master_01"] < 5 {
		t.Fatalf("Tutorial Gacha BonusList MUST contain Item_rune_master_01 >= 5 (for BonusGrantPopup #2), got %v", bonusMap)
	}

	ud16 := doJSONReq(t, h, "POST", "/v1/user/load_user_data", map[string]any{})["result"].(map[string]any)
	if st := toInt(ud16["TutorialProgress"].(map[string]any)["Stage"], -1); st != 16 {
		t.Fatalf("expected Stage=16 persisted after RollGachaApi(16), got %d", st)
	}
	if getItemAmount(ud16, "Item_rune_master_01") < 5 {
		t.Fatalf("expected Item_rune_master_01 granted to inventory, got %d", getItemAmount(ud16, "Item_rune_master_01"))
	}

	// 7. MyPage_EnhanceCharacter (Ch000200102 Jeanne, tutorialProgressType=100) completes tutorial
	doJSONReq(t, h, "POST", "/v1/character/enhance", map[string]any{
		"characterId":          "Ch000200102",
		"type":                 0,
		"itemList":             []any{map[string]any{"itemId": "Item_Material_Main_Exp_N", "requestCount": 1}},
		"tutorialProgressType": 100,
	})
	ud100 := doJSONReq(t, h, "POST", "/v1/user/load_user_data", map[string]any{})["result"].(map[string]any)
	if st := toInt(ud100["TutorialProgress"].(map[string]any)["Stage"], -1); st != 100 {
		t.Fatalf("expected Stage=100 after EnhanceCharacterApi(100), got %d", st)
	}
	if ud100["UserData"].(map[string]any)["tutorialCheck"] != true {
		t.Fatalf("expected UserData.tutorialCheck=true after Stage=100")
	}

	// 8. Monotonic guard: stale lower tutorialProgressType must NEVER regress Stage
	doJSONReq(t, h, "POST", "/v1/tutorial/progress", map[string]any{"tutorialProgressType": 13})
	udFinal := doJSONReq(t, h, "POST", "/v1/user/load_user_data", map[string]any{})["result"].(map[string]any)
	if st := toInt(udFinal["TutorialProgress"].(map[string]any)["Stage"], -1); st != 100 {
		t.Fatalf("tutorial stage regressed from 100 to %d", st)
	}
}

func TestFreshStuckSlot7AutoHealAndIdempotency(t *testing.T) {
	saveDir := t.TempDir()
	gs := newTestGameState(t, saveDir)
	h := gs.NewHandler()

	doJSONReq(t, h, "POST", "/console/api/slots/create", map[string]any{
		"name":   "StuckSlot7",
		"mode":   "fresh",
		"switch": true,
	})
	// Simulate exact legacy broken slot_7 state on disk: Stage=13, Other_Tutorial1 already rolled once,
	// SAVEPOINT_15 unclaimed, unlock_content_list polluted with [50, 500, 1, 100].
	gs.mu.Lock()
	res := gs.resultMapLocked()
	res["TutorialProgress"] = map[string]any{"Stage": 13, "TutorialEndTime": 0}
	res["UserData"].(map[string]any)["tutorialStage"] = 13
	res["UserData"].(map[string]any)["tutorialCheck"] = false
	res["unlock_content_list"] = []any{50, 500, 1, 100}
	res["contents_release_read_list"] = []any{50, 1}
	res["offline_tutorial_claimed"] = map[string]any{"SAVEPOINT_4": true}
	res["UserAssetGachaGroupList"] = []any{
		map[string]any{
			"gachaGroupId": "Other_Tutorial1",
			"lastGachaId":  "Other_Tutorial1_01",
			"gachaList": []any{
				map[string]any{
					"gachaId":      "Other_Tutorial1_01",
					"appearNumber": 1,
					"buttonList": []any{
						map[string]any{"buttonId": "チュートリアル_10回引く", "totalCount": 1, "dailyCount": 1},
					},
				},
			},
		},
	}
	smBefore := gs.findSlotMetaLocked(gs.Slots.ActiveSlotID)
	epochBefore := smBefore.PrefsEpoch
	_ = gs.saveUserDataLocked()
	_ = gs.saveSlotsIndexLocked()
	gs.mu.Unlock()

	// Reopen from disk -> must auto-heal ONCE to Stage 16, grant SAVEPOINT_15, clean unlock_content_list, bump prefs_epoch
	gs2 := newTestGameState(t, saveDir)
	h2 := gs2.NewHandler()
	ud2 := doJSONReq(t, h2, "POST", "/v1/user/load_user_data", map[string]any{})["result"].(map[string]any)
	if st := toInt(ud2["TutorialProgress"].(map[string]any)["Stage"], -1); st != 16 {
		t.Fatalf("expected auto-healed Stage=16, got %d", st)
	}
	if getItemAmount(ud2, "Item_Material_Main_Exp_N") < 50 {
		t.Fatalf("expected auto-healed SAVEPOINT_15 EXP mats >= 50, got %d", getItemAmount(ud2, "Item_Material_Main_Exp_N"))
	}
	for _, v := range ud2["unlock_content_list"].([]any) {
		if toInt(v, 0) >= 50 {
			t.Fatalf("polluted UnlockContent %v remained in unlock_content_list after auto-heal", v)
		}
	}
	gs2.mu.RLock()
	epochAfter1 := gs2.findSlotMetaLocked(gs2.Slots.ActiveSlotID).PrefsEpoch
	gs2.mu.RUnlock()
	if epochAfter1 != epochBefore+1 {
		t.Fatalf("expected prefs_epoch bumped %d -> %d to wipe stale Key 41, got %d", epochBefore, epochBefore+1, epochAfter1)
	}

	// Reopen a SECOND time -> must be 100% idempotent (prefs_epoch must NOT bump again)
	gs3 := newTestGameState(t, saveDir)
	gs3.mu.RLock()
	epochAfter2 := gs3.findSlotMetaLocked(gs3.Slots.ActiveSlotID).PrefsEpoch
	gs3.mu.RUnlock()
	if epochAfter2 != epochAfter1 {
		t.Fatalf("expected prefs_epoch idempotent (%d), got %d on second reload", epochAfter1, epochAfter2)
	}
}

func TestSelectPickDynamicProvidingRatioAndRoll(t *testing.T) {
	gs := newTestGameState(t, t.TempDir())
	h := gs.NewHandler()

	fetchSelectPickRatio := func(ft string) []map[string]any {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/v1/master/load_gacha_providing_ratio_select_pick_master_data?firstTableId="+ft, nil))
		if rec.Code != 200 {
			t.Fatalf("providing_ratio %s HTTP %d", ft, rec.Code)
		}
		var resp map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("unmarshal %s: %v", ft, err)
		}
		mg := resp["result"].(map[string]any)["master_gacha"].(map[string]any)
		rawItems := mg["providing_ratio_item"].([]any)
		out := make([]map[string]any, 0, len(rawItems))
		for _, it := range rawItems {
			out = append(out, it.(map[string]any))
		}
		return out
	}

	analyzeRatio := func(items []map[string]any) (pickups map[string]string, byID map[string]map[string]any, npu31, npu32 int, totalPct float64) {
		pickups = map[string]string{}
		byID = map[string]map[string]any{}
		for _, m := range items {
			cid := m["item_format"].(map[string]any)["master_id"].(string)
			byID[cid] = m
			rStr, _ := m["providing_ratio"].(string)
			v, _ := strconv.ParseFloat(rStr, 64)
			totalPct += v
			isPu, _ := m["is_pickup"].(bool)
			pt := toInt(m["gacha_display_parts_type"], 0)
			if isPu {
				pickups[cid] = rStr
			} else if pt == 31 {
				npu31++
			} else if pt == 32 {
				npu32++
			}
		}
		return
	}

	// 1. SelectPick00122 (限定自選轉蛋 夏天, select_limit=1, captured seasonal 71-item pool):
	//    1a. Unselected -> ZERO pickups (capturer's Ch000205105 must NOT appear as pickup!)
	items0 := fetchSelectPickRatio("First_SelectPick00122_01")
	pu0, byID0, _, _, tot0 := analyzeRatio(items0)
	if len(items0) != 71 {
		t.Fatalf("SelectPick00122 expected 71 authentic summer items, got %d", len(items0))
	}
	if len(pu0) != 0 {
		t.Fatalf("SelectPick00122 unselected must have 0 pickups, got %v", pu0)
	}
	if math.Abs(tot0-100.0) > 0.2 {
		t.Fatalf("SelectPick00122 unselected total ratio=%.4f, want ~100", tot0)
	}
	if byID0["Ch000205105"]["is_pickup"].(bool) {
		t.Fatalf("Ch000205105 must not be pickup when unselected")
	}

	//    1b. Select Ch004905105 (米迦勒(女僕), Main) -> ONLY Ch004905105 is pickup at 1.40000%, lottery_type=4
	//        Ch000205105 (貞德(花嫁)) must become non-pickup at 0.05909%
	doJSONReq(t, h, "POST", "/v1/gacha/select_character", map[string]any{
		"gacha_group_id":           "SelectPick00122",
		"master_character_id_list": []string{"Ch004905105"},
	})
	items1 := fetchSelectPickRatio("First_SelectPick00122_01")
	pu1, byID1, npu31_1, npu32_1, tot1 := analyzeRatio(items1)
	if len(items1) != 71 || len(pu1) != 1 || pu1["Ch004905105"] != "1.40000" {
		t.Fatalf("SelectPick00122 pick Ch004905105 mismatch: len=%d pickups=%v", len(items1), pu1)
	}
	if toInt(byID1["Ch004905105"]["lottery_type"], 0) != 4 || toInt(byID1["Ch004905105"]["gacha_display_parts_type"], 0) != 31 {
		t.Fatalf("Ch004905105 expected lottery_type=4 pt=31, got %v", byID1["Ch004905105"])
	}
	if byID1["Ch000205105"]["is_pickup"].(bool) || byID1["Ch000205105"]["providing_ratio"].(string) != "0.05909" {
		t.Fatalf("Ch000205105 expected non-pickup 0.05909, got %v", byID1["Ch000205105"])
	}
	if npu31_1 != 22 || npu32_1 != 7 || math.Abs(tot1-100.0) > 0.2 {
		t.Fatalf("SelectPick00122 main-pick counts/sum mismatch: npu31=%d npu32=%d tot=%.4f", npu31_1, npu32_1, tot1)
	}

	//    1c. Verify gacha/roll rate table for gachaId=SelectPick00122_1 matches the exact 71-char summer pool & Ch004905105 pickup
	gs.mu.RLock()
	rollTbl := gs.computeBannerRateTableLocked("SelectPick00122", "SelectPick00122_1")
	gs.mu.RUnlock()
	if len(rollTbl) != 71 {
		t.Fatalf("SelectPick00122_1 roll table expected 71 summer chars, got %d", len(rollTbl))
	}
	allowed122 := map[string]bool{}
	var rollPu []string
	for _, e := range rollTbl {
		allowed122[e.CharID] = true
		if e.IsPickup {
			rollPu = append(rollPu, e.CharID)
		}
	}
	if len(rollPu) != 1 || rollPu[0] != "Ch004905105" {
		t.Fatalf("SelectPick00122_1 roll pickups=%v, want [Ch004905105]", rollPu)
	}
	rollResp := doJSONReq(t, h, "POST", "/v1/gacha/roll", map[string]any{
		"gachaGroupId": "SelectPick00122",
		"gachaId":      "SelectPick00122_1",
		"buttonId":     "無償魔宝石_10回引く",
	})
	ems := rollResp["result"].(map[string]any)["GachaEmisions"].(map[string]any)["GachaEmissions"].([]any)
	for _, em := range ems {
		cid := em.(map[string]any)["ItemId"].(string)
		if !allowed122[cid] {
			t.Fatalf("SelectPick00122_1 rolled out-of-pool char %s", cid)
		}
	}

	//    1d. Switch to Support char Ch004200208 -> lottery_type=5, Ch004200208 is ONLY pickup at 1.40000%, both Mains non-pickup at 0.05652%
	upd := doJSONReq(t, h, "POST", "/v1/gacha/select_character_update", map[string]any{
		"gacha_group_id":           "SelectPick00122",
		"master_character_id_list": []string{"Ch004200208"},
	})
	if toInt(upd["result"].(map[string]any)["select_pick_reset_count"], 0) != 1 {
		t.Fatalf("expected select_pick_reset_count=1, got %v", upd["result"])
	}
	items2 := fetchSelectPickRatio("First_SelectPick00122_01")
	pu2, byID2, npu31_2, npu32_2, tot2 := analyzeRatio(items2)
	if len(pu2) != 1 || pu2["Ch004200208"] != "1.40000" {
		t.Fatalf("SelectPick00122 support pick mismatch: pickups=%v", pu2)
	}
	if toInt(byID2["Ch004200208"]["lottery_type"], 0) != 5 || toInt(byID2["Ch004200208"]["gacha_display_parts_type"], 0) != 32 {
		t.Fatalf("Ch004200208 expected lottery_type=5 pt=32, got %v", byID2["Ch004200208"])
	}
	if byID2["Ch004905105"]["is_pickup"].(bool) || byID2["Ch004905105"]["providing_ratio"].(string) != "0.05652" {
		t.Fatalf("Ch004905105 expected non-pickup 0.05652, got %v", byID2["Ch004905105"])
	}
	if npu31_2 != 23 || npu32_2 != 6 || math.Abs(tot2-100.0) > 0.2 {
		t.Fatalf("SelectPick00122 support-pick counts/sum mismatch: npu31=%d npu32=%d tot=%.4f", npu31_2, npu32_2, tot2)
	}

	// 2. SelectPick00137 (2-pick 4% captured pool): test switching away from capturer's (Ch002402106, Ch015201204)
	//    across MainMain (2), SupportSupport (3), and MainSupport (1)
	gs.mu.RLock()
	spMetaAll := gs.Catalog["select_pick_meta"].(map[string]any)
	cands137 := strSliceFromAny(spMetaAll["SelectPick00137"].(map[string]any)["candidates"])
	var m137, s137 []string
	for _, c := range cands137 {
		if c == "Ch002402106" || c == "Ch015201204" {
			continue
		}
		if gs.isSupportCharLocked(c) {
			s137 = append(s137, c)
		} else {
			m137 = append(m137, c)
		}
	}
	gs.mu.RUnlock()
	if len(m137) < 2 || len(s137) < 2 {
		t.Fatalf("SelectPick00137 expected >=2 alt mains & >=2 alt supports, got m=%d s=%d", len(m137), len(s137))
	}
	for _, tc := range []struct {
		name   string
		picks  []string
		wantLT int
	}{
		{"MainMain", []string{m137[0], m137[1]}, 2},
		{"SupportSupport", []string{s137[0], s137[1]}, 3},
		{"MainSupport", []string{m137[0], s137[0]}, 1},
	} {
		doJSONReq(t, h, "POST", "/v1/gacha/select_character", map[string]any{
			"gacha_group_id":           "SelectPick00137",
			"master_character_id_list": tc.picks,
		})
		its := fetchSelectPickRatio("First_SelectPick00137_01")
		pus, byID, n31, n32, tot := analyzeRatio(its)
		if len(pus) != 2 || pus[tc.picks[0]] != "1.20000" || pus[tc.picks[1]] != "1.20000" {
			t.Fatalf("SelectPick00137 %s pickups=%v, want %v @ 1.20000", tc.name, pus, tc.picks)
		}
		if byID["Ch002402106"]["is_pickup"].(bool) || byID["Ch015201204"]["is_pickup"].(bool) {
			t.Fatalf("SelectPick00137 %s leaked capturer's old pickups!", tc.name)
		}
		if toInt(byID[tc.picks[0]]["lottery_type"], 0) != tc.wantLT || n31 < 1 || n32 < 1 || math.Abs(tot-100.0) > 0.25 {
			t.Fatalf("SelectPick00137 %s bad lt/counts/sum: lt=%v n31=%d n32=%d tot=%.4f", tc.name, byID[tc.picks[0]]["lottery_type"], n31, n32, tot)
		}
	}

	// 3. SelectPick00185 (2-pick 10% SSR non-captured pool): verify 3.00000% per pickup & 2.00% non-pickup each side
	cands185 := strSliceFromAny(spMetaAll["SelectPick00185"].(map[string]any)["candidates"])
	var m185 []string
	gs.mu.RLock()
	for _, c := range cands185 {
		if !gs.isSupportCharLocked(c) {
			m185 = append(m185, c)
		}
	}
	gs.mu.RUnlock()
	doJSONReq(t, h, "POST", "/v1/gacha/select_character", map[string]any{
		"gacha_group_id":           "SelectPick00185",
		"master_character_id_list": []string{m185[0], m185[1]},
	})
	its185 := fetchSelectPickRatio("First_SelectPick00185_01")
	pus185, _, n31_185, n32_185, tot185 := analyzeRatio(its185)
	if len(pus185) != 2 || pus185[m185[0]] != "3.00000" || pus185[m185[1]] != "3.00000" {
		t.Fatalf("SelectPick00185 10%% SSR pickups=%v, want 3.00000 each", pus185)
	}
	if n31_185 < 1 || n32_185 < 1 || math.Abs(tot185-100.0) > 0.25 {
		t.Fatalf("SelectPick00185 counts/sum mismatch: n31=%d n32=%d tot=%.4f", n31_185, n32_185, tot185)
	}

	// 4. Exhaustive sweep across ALL 231 SelectPick banners in select_pick_meta:
	//    Verify EVERY banner reflects ONLY the chosen candidate(s), preserves nonPickup31>=1 & nonPickup32>=1, and sums to ~100%.
	tested := 0
	for ggid, rawMeta := range spMetaAll {
		meta := rawMeta.(map[string]any)
		ft := strField(meta, "first_table_id")
		sl := toInt(meta["select_limit"], 2)
		cands := strSliceFromAny(meta["candidates"])
		if ft == "" || len(cands) == 0 {
			continue
		}
		if len(cands) < sl {
			sl = len(cands)
		}
		// Pick from the tail of candidates so we explicitly differ from any default first-element display char
		picks := cands[len(cands)-sl:]
		gs.mu.Lock()
		res := gs.resultMapLocked()
		selList := make([]any, 0, len(picks))
		for _, cid := range picks {
			selList = append(selList, map[string]any{
				"gacha_group_id":          ggid,
				"master_character_id":     cid,
				"select_pick_reset_count": 0,
			})
		}
		res["UserAssetSelectPickCharacterList"] = selList
		gs.mu.Unlock()

		its := fetchSelectPickRatio(ft)
		pus, _, n31, n32, tot := analyzeRatio(its)
		if len(pus) != len(picks) {
			t.Fatalf("SelectPick %s (%s): pickup count=%d (%v), want %d (%v)", ggid, ft, len(pus), pus, len(picks), picks)
		}
		for _, cid := range picks {
			if _, ok := pus[cid]; !ok {
				t.Fatalf("SelectPick %s (%s): chosen %s missing from pickups %v", ggid, ft, cid, pus)
			}
		}
		if n31 < 1 || n32 < 1 {
			t.Fatalf("SelectPick %s (%s): Single.Parse(null) risk! nonPickup31=%d nonPickup32=%d", ggid, ft, n31, n32)
		}
		if math.Abs(tot-100.0) > 0.5 {
			t.Fatalf("SelectPick %s (%s): total ratio=%.4f out of range", ggid, ft, tot)
		}
		tested++
	}
	if tested < 230 {
		t.Fatalf("expected >=230 SelectPick banners tested, got %d", tested)
	}
}

func TestUnlimitedSelectPickResetAndTopFreeGachas(t *testing.T) {
	gs := newTestGameState(t, t.TempDir())
	h := gs.NewHandler()
	doJSONReq(t, h, "POST", "/console/api/slots/create", map[string]any{
		"name":   "UnlimitedFreeTest",
		"mode":   "fresh",
		"switch": true,
	})

	// 1. Verify ALL 3 languages' master_load expose select_reset_limit=999 on all 231 SelectPick banners
	//    and zero-cost unlimited configuration on all 29 top free gacha banners (both hide_red_dots=true & false).
	topFreeIDs := []string{
		"Sp00034", "Sp00033", "Sp00032", "Sp00031", "Sp00030", "Sp00029", "Sp00028",
		"Sp00027", "Sp00026", "Sp00025", "Sp00024", "Sp00023", "Sp00022", "Sp00021",
		"Sp00020", "Sp00019", "Sp00018", "Sp00017", "Sp00016", "Sp00015", "Sp00014",
		"Sp99999", "Sp00012", "Sp00010", "Sp00009", "Sp00008", "Sp00006", "Sp90001", "Sp00003",
	}
	topFreeSet := make(map[string]bool, len(topFreeIDs))
	for _, id := range topFreeIDs {
		topFreeSet[id] = true
	}

	for _, hideDots := range []bool{true, false} {
		gs.mu.Lock()
		gs.Cfg.HideRedDots = hideDots
		gs.MasterCache = map[string][]byte{}
		gs.mu.Unlock()
		for _, lang := range []string{"ja", "zh-TW", "en"} {
			raw, err := gs.getMasterLoadBytes(lang)
			if err != nil {
				t.Fatalf("getMasterLoadBytes(%s, hideDots=%v): %v", lang, hideDots, err)
			}
			var ml map[string]any
			if err := json.Unmarshal(raw, &ml); err != nil {
				t.Fatalf("unmarshal master_load %s: %v", lang, err)
			}
			mg := ml["result"].(map[string]any)["master_gacha"].(map[string]any)
			spCount := 0
			freeSeen := 0
			freeGachaIDs := map[string]bool{}
			for _, it := range mg["gacha_group"].([]any) {
				gg := it.(map[string]any)
				ggid := strField(gg, "gacha_group_id")
				if toInt(gg["gacha_type"], 1) == 3 {
					spCount++
					if lim := toInt(gg["select_reset_limit"], -1); lim != 999 {
						t.Fatalf("%s SelectPick %s select_reset_limit=%d, want 999", lang, ggid, lim)
					}
				}
				if topFreeSet[ggid] {
					freeSeen++
					if boolFromAny(gg["is_free"], true) || toInt(gg["max_roll_number"], -1) != 0 {
						t.Fatalf("%s top free %s not unlimited: is_free=%v max_roll_number=%v", lang, ggid, gg["is_free"], gg["max_roll_number"])
					}
				}
			}
			if spCount < 230 || freeSeen != len(topFreeIDs) {
				t.Fatalf("%s hideDots=%v unexpected counts: sp=%d freeSeen=%d/%d", lang, hideDots, spCount, freeSeen, len(topFreeIDs))
			}
			for _, it := range mg["gacha_group_setting"].([]any) {
				s := it.(map[string]any)
				if topFreeSet[strField(s, "gacha_group_id")] {
					freeGachaIDs[strField(s, "gacha_id")] = true
				}
			}
			freeBtnIDs := map[string]bool{}
			for _, it := range mg["gacha_detail_info"].([]any) {
				di := it.(map[string]any)
				if freeGachaIDs[strField(di, "gacha_id")] {
					if st := strField(di, "button_sales_text"); st != "" {
						t.Fatalf("%s free gacha %s still has button_sales_text=%q", lang, di["gacha_id"], st)
					}
					freeBtnIDs[strField(di, "button_setting")] = true
				}
			}
			checkedBtns := 0
			for _, it := range mg["gacha_button_setting"].([]any) {
				b := it.(map[string]any)
				if !freeBtnIDs[strField(b, "button_id")] {
					continue
				}
				checkedBtns++
				pr, _ := b["price"].(map[string]any)
				if strField(pr, "master_id") != "Item_Stone_Free" || toInt(pr["amount"], -1) != 0 {
					t.Fatalf("%s free gacha button %s price=%v, want Item_Stone_Free:0", lang, b["button_id"], pr)
				}
			}
			if checkedBtns != len(freeBtnIDs) || checkedBtns < 28 {
				t.Fatalf("%s checkedBtns=%d freeBtnIDs=%d", lang, checkedBtns, len(freeBtnIDs))
			}
		}
	}

	// 2. SelectPick truly unlimited re-selection (even on SelectPick00082 which originally had select_reset_limit=0):
	//    Verify 1,005 consecutive select_character_update calls ALWAYS satisfy after != before AND 0 < after < 999!
	sel0 := doJSONReq(t, h, "POST", "/v1/gacha/select_character", map[string]any{
		"gacha_group_id":           "SelectPick00082",
		"master_character_id_list": []string{"Ch000100101", "Ch000200101"},
	})
	prevRC := toInt(sel0["result"].(map[string]any)["select_pick_reset_count"], -1)
	if prevRC != 0 {
		t.Fatalf("initial select_pick_reset_count=%d, want 0", prevRC)
	}
	wrapped := false
	for i := 1; i <= 1005; i++ {
		upd := doJSONReq(t, h, "POST", "/v1/gacha/select_character_update", map[string]any{
			"gacha_group_id":           "SelectPick00082",
			"master_character_id_list": []string{"Ch000100101", "Ch000200101"},
		})
		rc := toInt(upd["result"].(map[string]any)["select_pick_reset_count"], -1)
		if rc == prevRC {
			t.Fatalf("iter %d: select_pick_reset_count did not change (%d == %d), would trigger client ShowRestore()", i, rc, prevRC)
		}
		if rc <= 0 || rc >= 999 {
			t.Fatalf("iter %d: select_pick_reset_count=%d out of valid (0, 999) range", i, rc)
		}
		if rc < prevRC {
			wrapped = true
		}
		prevRC = rc
	}
	if !wrapped {
		t.Fatalf("expected select_pick_reset_count wrap-around across 1005 re-selections")
	}

	// Verify normalizeImportedSaveLocked resets persisted select_pick_reset_count back to 0 while keeping picked characters
	gs.mu.Lock()
	norm := gs.normalizeImportedSaveLocked(gs.UserData)
	spList := norm["result"].(map[string]any)["UserAssetSelectPickCharacterList"].([]any)
	gs.mu.Unlock()
	if len(spList) != 2 {
		t.Fatalf("expected 2 preserved SelectPick entries after normalize, got %d", len(spList))
	}
	for _, it := range spList {
		if rc := toInt(it.(map[string]any)["select_pick_reset_count"], -1); rc != 0 {
			t.Fatalf("expected normalized select_pick_reset_count=0, got %d", rc)
		}
	}

	// 3. Top free gachas in FRESH mode with 0 Free Magic Stones:
	//    Drain Item_Stone_Free to 0 before EVERY roll and roll representative top free gachas 15x each (exceeding original max_roll_number 5/10/12).
	for _, tc := range []struct {
		ggid, gid, bid string
		wantCount      int
	}{
		{"Sp00034", "Sp00034_01", "4周年無料10連_10回引く_4.2.0", 10},
		{"Sp00031", "Sp00031_01", "サマーカーニバル記念！無料10連_10回引く_3.22.0", 10},
		{"Sp99999", "Sp99999_01", "れじぇくろ！1日1回SSR1体確定10連_10回引く_4.24.0", 10},
		{"Sp90001", "Sp90001_01", "無料1連_1回引く_旧正月2023", 1},
		{"Sp00003", "Sp00003_01", "無料10連_10回引く", 10},
	} {
		for r := 0; r < 15; r++ {
			gs.mu.Lock()
			gs.setItemAmountLocked("Item_Stone_Free", 0)
			gs.resultMapLocked()["freeStoneBalance"] = 0
			gs.mu.Unlock()
			resp := doJSONReq(t, h, "POST", "/v1/gacha/roll", map[string]any{
				"gachaGroupId": tc.ggid,
				"gachaId":      tc.gid,
				"buttonId":     tc.bid,
			})
			if resp["error"] != nil {
				t.Fatalf("free gacha %s roll #%d failed with 0 free stones: %v", tc.ggid, r+1, resp["error"])
			}
			ems := resp["result"].(map[string]any)["GachaEmisions"].(map[string]any)["GachaEmissions"].([]any)
			if len(ems) != tc.wantCount {
				t.Fatalf("free gacha %s roll #%d emitted %d chars, want %d", tc.ggid, r+1, len(ems), tc.wantCount)
			}
		}
	}
	gs.mu.RLock()
	paidAfter, freeAfter := gs.stoneBalancesLocked()
	gs.mu.RUnlock()
	if paidAfter < 999999 || freeAfter < 0 {
		t.Fatalf("unexpected stone balances after free gachas: paid=%d free=%d", paidAfter, freeAfter)
	}
}

func TestGachaNoProtagonistGuaranteesAndJPButtonUnit(t *testing.T) {
	gs := newTestGameState(t, t.TempDir())
	h := gs.NewHandler()

	// 1. ZERO Ch000100101 (Protagonist) or Ch000200102 (Starter Jeanne) in ANY gacha pool or rate table!
	gs.mu.RLock()
	glob := gs.Catalog["global_pools"].(map[string]any)
	for _, bk := range []string{"ssr", "sr", "r"} {
		for _, cid := range strSliceFromAny(glob[bk]) {
			if cid == "Ch000100101" || cid == "Ch000200102" {
				t.Fatalf("non-gacha starter %s leaked into global_pools.%s", cid, bk)
			}
		}
	}
	if len(strSliceFromAny(glob["ssr"])) != 124 || len(strSliceFromAny(glob["sr"])) != 22 || len(strSliceFromAny(glob["r"])) != 19 {
		t.Fatalf("expected canonical permanent global_pools 124 SSR / 22 SR / 19 R, got %d / %d / %d",
			len(strSliceFromAny(glob["ssr"])), len(strSliceFromAny(glob["sr"])), len(strSliceFromAny(glob["r"])))
	}
	allPools := gs.Catalog["gacha_pools"].(map[string]any)
	for ggid, raw := range allPools {
		pm := raw.(map[string]any)
		for _, bk := range []string{"pickups", "ssr", "sr", "r"} {
			for _, cid := range strSliceFromAny(pm[bk]) {
				if cid == "Ch000100101" || cid == "Ch000200102" {
					t.Fatalf("non-gacha starter %s leaked into gacha_pools[%s].%s", cid, ggid, bk)
				}
			}
		}
	}
	charRarity := func(cid string) int {
		if mm, ok := gs.Catalog["main_chars"].(map[string]any); ok {
			if cm, ok := mm[cid].(map[string]any); ok {
				return toInt(cm["rarity"], 0)
			}
		}
		if sm, ok := gs.Catalog["support_chars"].(map[string]any); ok {
			if cm, ok := sm[cid].(map[string]any); ok {
				return toInt(cm["rarity"], 0)
			}
		}
		return 0
	}
	isSupp := func(cid string) bool {
		return gs.isSupportCharLocked(cid)
	}
	gs.mu.RUnlock()

	// Check live providing_ratio endpoint for Sp90050, Sp90003, Sp90070, Special_Chara1
	for _, ft := range []string{"First_Sp90050_01", "Unowned_SSR_01", "Fafnir_guaranteed_Global_01", "First_Special_Chara1_01"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/v1/master/load_gacha_providing_ratio_master_data?firstTableId="+url.QueryEscape(ft), nil))
		if rec.Code != 200 {
			t.Fatalf("providing_ratio %s HTTP %d", ft, rec.Code)
		}
		var resp map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("unmarshal %s: %v", ft, err)
		}
		items := resp["result"].(map[string]any)["master_gacha"].(map[string]any)["providing_ratio_item"].([]any)
		if len(items) == 0 {
			t.Fatalf("providing_ratio %s returned 0 items", ft)
		}
		for _, it := range items {
			cid := it.(map[string]any)["item_format"].(map[string]any)["master_id"].(string)
			if cid == "Ch000100101" || cid == "Ch000200102" {
				t.Fatalf("providing_ratio %s leaked non-gacha starter %s", ft, cid)
			}
		}
	}

	// 2. Verify Japanese master_load_ja uses official counter "回" (ZERO "次") across ALL 512 buttons
	gs.mu.Lock()
	gs.Cfg.Language = "ja"
	gs.mu.Unlock()
	mlJA := doJSONReq(t, h, "POST", "/v1/master/load_master_data", map[string]any{})
	btnsJA := mlJA["result"].(map[string]any)["master_gacha"].(map[string]any)["gacha_button_setting"].([]any)
	if len(btnsJA) < 500 {
		t.Fatalf("expected >=500 JA gacha buttons, got %d", len(btnsJA))
	}
	for _, b := range btnsJA {
		bm := b.(map[string]any)
		if bt := strField(bm, "button_text"); bt != "回" {
			t.Fatalf("JA button %s button_text=%q, want '回'", bm["button_id"], bt)
		}
	}
	gs.mu.Lock()
	gs.Cfg.Language = "zh-TW"
	gs.mu.Unlock()

	// Switch to full_max first (unlimited stones/tickets) to test all guarantee categories cleanly
	rollBanner := func(ggid, gid, bid string) []map[string]any {
		t.Helper()
		resp := doJSONReq(t, h, "POST", "/v1/gacha/roll", map[string]any{
			"gachaGroupId": ggid,
			"gachaId":      gid,
			"buttonId":     bid,
		})
		if resp["error"] != nil {
			t.Fatalf("roll %s/%s failed: %v", ggid, bid, resp["error"])
		}
		raw := resp["result"].(map[string]any)["GachaEmisions"].(map[string]any)["GachaEmissions"].([]any)
		out := make([]map[string]any, 0, len(raw))
		for _, it := range raw {
			m := it.(map[string]any)
			cid := strField(m, "ItemId")
			if cid == "Ch000100101" || cid == "Ch000200102" {
				t.Fatalf("roll %s emitted non-gacha starter %s", ggid, cid)
			}
			out = append(out, m)
		}
		return out
	}

	// Look up a valid button_id & gacha_id for any gacha_group_id from master_load_zh_tw
	mlTW := doJSONReq(t, h, "POST", "/v1/master/load_master_data", map[string]any{})["result"].(map[string]any)["master_gacha"].(map[string]any)
	gidByGG := map[string]string{}
	for _, it := range mlTW["gacha_group_setting"].([]any) {
		m := it.(map[string]any)
		if _, ok := gidByGG[strField(m, "gacha_group_id")]; !ok {
			gidByGG[strField(m, "gacha_group_id")] = strField(m, "gacha_id")
		}
	}
	bidByGID := map[string]string{}
	for _, it := range mlTW["gacha_detail_info"].([]any) {
		m := it.(map[string]any)
		if _, ok := bidByGID[strField(m, "gacha_id")]; !ok {
			bidByGID[strField(m, "gacha_id")] = strField(m, "button_setting")
		}
	}
	rollGroup := func(ggid string) []map[string]any {
		t.Helper()
		gid := gidByGG[ggid]
		bid := bidByGID[gid]
		if gid == "" || bid == "" {
			t.Fatalf("missing gacha_id/button_setting for %s (gid=%q bid=%q)", ggid, gid, bid)
		}
		return rollBanner(ggid, gid, bid)
	}

	// Verify Sp90050 all-owned fallback in full_max mode first (3x 10-roll -> still 100% SSR on 10th slot)
	for k := 0; k < 3; k++ {
		ems := rollGroup("Sp90050")
		if len(ems) != 10 {
			t.Fatalf("Sp90050 full_max expected 10 emissions, got %d", len(ems))
		}
		lastCID := strField(ems[9], "ItemId")
		if charRarity(lastCID) != 4 {
			t.Fatalf("Sp90050 full_max iter %d 10th slot emitted non-SSR %s (rarity=%d)", k, lastCID, charRarity(lastCID))
		}
	}

	// Switch to a fresh slot (200 KB save vs 7.5 MB full_max) for fast, high-repetition testing of all 6 guarantee categories.
	doJSONReq(t, h, "POST", "/console/api/slots/create", map[string]any{
		"name":   "GachaGuaranteeTest",
		"mode":   "fresh",
		"switch": true,
	})
	// Grant ample Free Stones and all required gacha ticket items so fresh-mode pricing passes cleanly
	gs.mu.Lock()
	gs.setItemAmountLocked("Item_Stone_Free", 9999999)
	gs.resultMapLocked()["freeStoneBalance"] = 9999999
	for _, b := range mlTW["gacha_button_setting"].([]any) {
		if pr, ok := b.(map[string]any)["price"].(map[string]any); ok {
			if mid := strField(pr, "master_id"); mid != "" && mid != "Item_Stone_Free" && mid != "Item_Stone_Paid" {
				gs.setItemAmountLocked(mid, 9999)
			}
		}
	}
	gs.mu.Unlock()

	// Cat 4: Unowned-first guaranteed SSR in FRESH mode (Sp90050 & Sp90003) — run BEFORE acquiring many SSRs
	for _, ggid := range []string{"Sp90050", "Sp90003"} {
		for k := 0; k < 5; k++ {
			ems := rollGroup(ggid)
			last := ems[9]
			lastCID := strField(last, "ItemId")
			isNew, _ := last["IsNew"].(bool)
			if charRarity(lastCID) != 4 || !isNew {
				t.Fatalf("%s fresh iter %d 10th slot expected UNOWNED SSR, got cid=%s rarity=%d isNew=%v", ggid, k, lastCID, charRarity(lastCID), isNew)
			}
		}
	}

	// Cat 1: All-SSR 1-pull banners
	for _, tc := range []struct {
		ggid string
		role string
	}{
		{"Other_Ticket_Gacha_SSR_01", ""},
		{"Other_Ticket_Gacha_SSR_02", "main"},
		{"Other_Ticket_Gacha_SSR_03", "support"},
		{"Sp90036", ""},
		{"Sp90070", "support"},
		{"Sp90037_Step3", ""},
		{"Sp90049_Step3", ""},
		{"ticket_SSR_10", ""},
	} {
		for k := 0; k < 10; k++ {
			ems := rollGroup(tc.ggid)
			if len(ems) != 1 {
				t.Fatalf("%s expected 1 emission, got %d", tc.ggid, len(ems))
			}
			cid := strField(ems[0], "ItemId")
			if charRarity(cid) != 4 {
				t.Fatalf("%s iter %d emitted non-SSR %s (rarity=%d)", tc.ggid, k, cid, charRarity(cid))
			}
			if tc.role == "main" && isSupp(cid) {
				t.Fatalf("%s iter %d expected Main SSR, got Support %s", tc.ggid, k, cid)
			}
			if tc.role == "support" && !isSupp(cid) {
				t.Fatalf("%s iter %d expected Support SSR, got Main %s", tc.ggid, k, cid)
			}
			if tc.ggid == "Sp90070" && cid != "Ch016100207" && cid != "Ch016101206" {
				t.Fatalf("Sp90070 iter %d expected Fafnir, got %s", k, cid)
			}
		}
	}

	// Cat 2 & Cat 3: 10th-slot guaranteed SSR (any / Main-only / Support-only)
	for _, tc := range []struct {
		ggid string
		role string
	}{
		{"Special_Chara1", ""},
		{"Sp99999", ""},
		{"Sp90005", ""},
		{"Sp90009", ""},
		{"Sp00004", "main"},
		{"Sp90051", "main"},
		{"Other_Ticket_Gacha_SSR10_01", "main"},
		{"Sp00005", "support"},
		{"Sp90060", "support"},
		{"Other_Ticket_Gacha_SSR10_02", "support"},
	} {
		for k := 0; k < 5; k++ {
			ems := rollGroup(tc.ggid)
			if len(ems) != 10 {
				t.Fatalf("%s expected 10 emissions, got %d", tc.ggid, len(ems))
			}
			lastCID := strField(ems[9], "ItemId")
			if charRarity(lastCID) != 4 {
				t.Fatalf("%s iter %d 10th slot emitted non-SSR %s (rarity=%d)", tc.ggid, k, lastCID, charRarity(lastCID))
			}
			if tc.role == "main" && isSupp(lastCID) {
				t.Fatalf("%s iter %d 10th slot expected Main SSR, got Support %s", tc.ggid, k, lastCID)
			}
			if tc.role == "support" && !isSupp(lastCID) {
				t.Fatalf("%s iter %d 10th slot expected Support SSR, got Main %s", tc.ggid, k, lastCID)
			}
		}
	}

	// Cat 5: Step-Up Step5 guaranteed Pickup SSR
	for _, ggid := range []string{"Sp90027_Step5", "Sp90071_step5"} {
		gs.mu.RLock()
		puList := strSliceFromAny(allPools[ggid].(map[string]any)["pickups"])
		gs.mu.RUnlock()
		puSet := map[string]bool{}
		for _, c := range puList {
			puSet[c] = true
		}
		if len(puSet) == 0 {
			t.Fatalf("%s has empty pickups", ggid)
		}
		for k := 0; k < 10; k++ {
			ems := rollGroup(ggid)
			lastCID := strField(ems[9], "ItemId")
			if !puSet[lastCID] {
				t.Fatalf("%s iter %d 10th slot emitted %s, want one of pickups %v", ggid, k, lastCID, puList)
			}
		}
	}

	// Cat 6: 100th-pull pity SSR (Sp00016 & Sp00019)
	for _, ggid := range []string{"Sp00016", "Sp00019"} {
		for r := 1; r <= 10; r++ {
			ems := rollGroup(ggid)
			if r == 10 {
				lastCID := strField(ems[9], "ItemId")
				if charRarity(lastCID) != 4 {
					t.Fatalf("%s 100th pull emitted non-SSR %s (rarity=%d)", ggid, lastCID, charRarity(lastCID))
				}
			}
		}
	}
}

func TestTrilingualGachaAnnouncementsAndMiscServing(t *testing.T) {
	gs := newTestGameState(t, t.TempDir())
	if _, err := os.Stat("$LEGECLO_ARCHIVE_DIR"); err == nil {
		gs.ArchiveDir = "$LEGECLO_ARCHIVE_DIR"
	}
	h := gs.NewHandler()

	// 1. Verify ja master_load_data: union preserves 982 pools (incl. TW-exclusive Sp90023 verbatim),
	//    while JP-native banners have official JP name/description/button_sales_text and zero TW strings.
	gs.mu.Lock()
	gs.Cfg.Language = "ja"
	gs.mu.Unlock()
	mlJA := doJSONReq(t, h, "GET", "/v1/master/load_master_data", nil)
	resJA, _ := mlJA["result"].(map[string]any)
	mgJA, _ := resJA["master_gacha"].(map[string]any)
	ggsJA, _ := mgJA["gacha_group"].([]any)
	if len(ggsJA) != 982 {
		t.Fatalf("ja expected full union 982 gacha groups, got %d", len(ggsJA))
	}
	ggByID := map[string]map[string]any{}
	for _, x := range ggsJA {
		if m, ok := x.(map[string]any); ok {
			ggByID[strField(m, "gacha_group_id")] = m
		}
	}
	// TW-exclusive union banner preserved verbatim in ja
	sp90023 := ggByID["Sp90023"]
	if sp90023 == nil || !strings.Contains(strField(sp90023, "name"), "限定角色自選") {
		t.Fatalf("ja union must retain TW-exclusive Sp90023 verbatim, got %#v", sp90023)
	}
	// JP-native banners localized to official JP
	for _, tc := range []struct {
		ggid, wantNameSub, wantDescSub string
	}{
		{"Other_Premium1", "プレミアムガチャ", "魔宝石を使用してガチャを引く"},
		{"Other_Normal1", "ノーマルガチャ", "フレンドコインを使用してガチャを引く"},
		{"Special_Chara1", "リリース記念ガチャ", "SSRキャラが1体確定"},
		{"Sp00034", "4th Anniversary", "100連目にはSSRキャラが1体確定"},
		{"NPick00001", "ピックアップガチャ", "ナイチンゲール"},
		{"NPick00236", "希望を賭ける愛しき者たちガチャ", "アルテミス"},
		{"SelectPick00028", "選べるソルジャーピックアップガチャ", "ピックアップキャラを2体選択できるガチャ"},
		{"Other_Ticket_Gacha_SSR10_01", "SSRメイン1体確定", "SSRメインキャラが1体以上確定"},
	} {
		g := ggByID[tc.ggid]
		if g == nil {
			t.Fatalf("missing JP-native %s", tc.ggid)
		}
		nm, ds := strField(g, "name"), strField(g, "description")
		if !strings.Contains(nm, tc.wantNameSub) || !strings.Contains(ds, tc.wantDescSub) {
			t.Fatalf("%s mismatch: name=%q desc=%q", tc.ggid, nm, ds)
		}
		for _, bad := range []string{"轉蛋", "精選", "必出", "限購", "免費"} {
			if strings.Contains(nm, bad) || strings.Contains(ds, bad) {
				t.Fatalf("%s leaked TW token %q: name=%q desc=%q", tc.ggid, bad, nm, ds)
			}
		}
	}
	// Verify JP-native button_sales_text uses official JP ribbons
	gsToGG := map[string]string{}
	for _, x := range mgJA["gacha_group_setting"].([]any) {
		m, _ := x.(map[string]any)
		gsToGG[strField(m, "gacha_id")] = strField(m, "gacha_group_id")
	}
	seenJPSales := map[string]bool{}
	for _, x := range mgJA["gacha_detail_info"].([]any) {
		m, _ := x.(map[string]any)
		ggid := gsToGG[strField(m, "gacha_id")]
		if ggid == "Other_Premium1" || ggid == "NPick00001" || ggid == "NPick00043" || ggid == "Other_Ticket_Gacha_SSR10_01" {
			st := strField(m, "button_sales_text")
			if st != "" {
				seenJPSales[st] = true
				for _, bad := range []string{"必出", "限購"} {
					if strings.Contains(st, bad) {
						t.Fatalf("JP-native %s leaked TW button_sales_text %q", ggid, st)
					}
				}
			}
		}
	}
	for _, req := range []string{"SR以上1体確定", "1日1回限定", "期間中1回限定", "SSRメイン1体確定"} {
		if !seenJPSales[req] {
			t.Fatalf("expected official JP button_sales_text %q in ja master_load, got %#v", req, seenJPSales)
		}
	}

	// 2. Verify en NPick00070 & NPick00071 official English names
	gs.mu.Lock()
	gs.Cfg.Language = "en"
	gs.mu.Unlock()
	mlEN := doJSONReq(t, h, "GET", "/v1/master/load_master_data", nil)
	resEN, _ := mlEN["result"].(map[string]any)
	mgEN, _ := resEN["master_gacha"].(map[string]any)
	enNames := map[string]string{}
	for _, x := range mgEN["gacha_group"].([]any) {
		if m, ok := x.(map[string]any); ok {
			enNames[strField(m, "gacha_group_id")] = strField(m, "name")
		}
	}
	if enNames["NPick00070"] != "Yin & Yang Cheering Squad Gacha" {
		t.Fatalf("EN NPick00070 unexpected name %q", enNames["NPick00070"])
	}
	if enNames["NPick00071"] != "The Great Grand Wizard Gacha" {
		t.Fatalf("EN NPick00071 unexpected name %q", enNames["NPick00071"])
	}

	// 3. Verify trilingual announcements + HTTP 200 notification HTML serving (with offline URL rewrites)
	for _, tc := range []struct {
		lang       string
		minParts   int
		wantSub    string
		forbidSub  string
		wantNoHost string
	}{
		{"ja", 7, "サービス終了", "傳奇四葉草", "misc.legend-clover.net"},
		{"zh-TW", 15, "傳奇四葉草", "", "googleapis.com"},
		{"en", 15, "Legend Clover", "", "googleapis.com"},
	} {
		gs.mu.Lock()
		gs.Cfg.Language = tc.lang
		gs.mu.Unlock()
		ann := doJSONReq(t, h, "GET", "/v1/announcement/get_all/dgs", nil)
		al, _ := ann["result"].(map[string]any)["announce_list"].(map[string]any)
		parts, _ := al["announce_parts_list"].([]any)
		if len(parts) < tc.minParts {
			t.Fatalf("%s expected >=%d announcements, got %d", tc.lang, tc.minParts, len(parts))
		}
		foundSub := false
		for i, pAny := range parts {
			pm, _ := pAny.(map[string]any)
			title := strField(pm, "title")
			if strings.Contains(title, tc.wantSub) {
				foundSub = true
			}
			if tc.forbidSub != "" && strings.Contains(title, tc.forbidSub) {
				t.Fatalf("%s announcement leaked forbidden text %q in %q", tc.lang, tc.forbidSub, title)
			}
			if i == 0 {
				rawURL := strField(pm, "url")
				u, err := url.Parse(rawURL)
				if err != nil || !strings.HasPrefix(u.Path, "/notification/") {
					t.Fatalf("%s bad announcement url %q", tc.lang, rawURL)
				}
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, u.Path, nil))
				if rec.Code != 200 {
					t.Fatalf("%s GET %s returned %d (expected 200)", tc.lang, u.Path, rec.Code)
				}
				body := rec.Body.String()
				if len(body) < 200 {
					t.Fatalf("%s GET %s body unexpectedly small (%d B)", tc.lang, u.Path, len(body))
				}
				if tc.wantNoHost != "" && strings.Contains(body, tc.wantNoHost) {
					t.Fatalf("%s GET %s failed to rewrite external host %q", tc.lang, u.Path, tc.wantNoHost)
				}
			}
		}
		if !foundSub {
			t.Fatalf("%s announcements missing expected title substring %q", tc.lang, tc.wantSub)
		}
	}

	// 4. Verify trilingual /misc/ serving (TW serves el_tw_misc, EN serves el_en_misc, JP serves jp_misc)
	for _, tc := range []struct {
		lang, path, wantSub string
	}{
		{"ja", "/misc/gacha-info/gacha_info.html", "注意事項"},
		{"zh-TW", "/misc/contents/tab_contents2.html", "utf-8"},
		{"en", "/misc/contents/tab_contents2.html", "utf-8"},
	} {
		gs.mu.Lock()
		gs.Cfg.Language = tc.lang
		gs.mu.Unlock()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if rec.Code != 200 || !strings.Contains(strings.ToLower(rec.Body.String()), strings.ToLower(tc.wantSub)) {
			t.Fatalf("%s GET %s failed: status=%d", tc.lang, tc.path, rec.Code)
		}
	}
}

func TestHistoricalGachaEraRostersAndRates(t *testing.T) {
	gs := newTestGameState(t, t.TempDir())
	h := gs.NewHandler()

	// Load built master_load_zh_tw & era_catalog character_versions
	mlTW := doJSONReq(t, h, "POST", "/v1/master/load_master_data", map[string]any{})["result"].(map[string]any)["master_gacha"].(map[string]any)
	gidToGG := map[string]string{}
	for _, it := range mlTW["gacha_group_setting"].([]any) {
		m := it.(map[string]any)
		gidToGG[strField(m, "gacha_id")] = strField(m, "gacha_group_id")
	}
	ggToPrimaryFT := map[string]string{}
	for _, it := range mlTW["gacha_base_info"].([]any) {
		m := it.(map[string]any)
		ggid := gidToGG[strField(m, "gacha_id")]
		ft := strField(m, "first_table_id")
		if ggid != "" && ft != "" && ggToPrimaryFT[ggid] == "" {
			ggToPrimaryFT[ggid] = ft
		}
	}
	// Index non-SelectPick providing_ratio_display_parts by first_table_id -> rarity -> [main, supp]
	dpByFT := map[string]map[int][2]float64{}
	for _, it := range mlTW["providing_ratio_display_parts"].([]any) {
		m := it.(map[string]any)
		if strField(m, "LotteryType") != "" {
			continue
		}
		ft := strField(m, "first_table_id")
		rar := toInt(m["rarity_type"], 0)
		if ft == "" || rar == 0 {
			continue
		}
		mv, _ := strconv.ParseFloat(strField(m, "main_providing_ratio"), 64)
		sv, _ := strconv.ParseFloat(strField(m, "support_providing_ratio"), 64)
		if dpByFT[ft] == nil {
			dpByFT[ft] = map[int][2]float64{}
		}
		dpByFT[ft][rar] = [2]float64{mv, sv}
	}

	if gs.Era == nil || len(gs.Era.CharacterVersions) == 0 {
		t.Fatalf("missing gs.Era.CharacterVersions")
	}
	charVers := gs.Era.CharacterVersions
	parseVer := func(s string) int {
		parts := strings.Split(strings.TrimSpace(s), ".")
		if len(parts) < 2 {
			return 0
		}
		a, _ := strconv.Atoi(parts[0])
		b, _ := strconv.Atoi(parts[1])
		c := 0
		if len(parts) >= 3 {
			c, _ = strconv.Atoi(parts[2])
		}
		return a*10000 + b*100 + c
	}

	fetchRatios := func(ft string) []map[string]any {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/v1/master/load_gacha_providing_ratio_master_data?firstTableId="+url.QueryEscape(ft), nil))
		if rec.Code != 200 {
			t.Fatalf("providing_ratio %s HTTP %d", ft, rec.Code)
		}
		var resp map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("unmarshal %s: %v", ft, err)
		}
		raw := resp["result"].(map[string]any)["master_gacha"].(map[string]any)["providing_ratio_item"].([]any)
		out := make([]map[string]any, 0, len(raw))
		for _, x := range raw {
			out = append(out, x.(map[string]any))
		}
		return out
	}

	// 1. Era truncation monotonicity: v1.0.0 NPick00001 < v2.16.0 NPick00100 < v3.20.0 NPick00203 < v4.23.0 NPick00297
	gs.mu.RLock()
	allPools := gs.Catalog["gacha_pools"].(map[string]any)
	globSR := map[string]bool{}
	for _, c := range strSliceFromAny(gs.Catalog["global_pools"].(map[string]any)["sr"]) {
		globSR[c] = true
	}
	rateProfiles := gs.Catalog["gacha_rate_profiles"].(map[string]any)
	gs.mu.RUnlock()

	ssrCount := func(ggid string) int {
		return len(strSliceFromAny(allPools[ggid].(map[string]any)["ssr"]))
	}
	c001 := ssrCount("NPick00001")
	c100 := ssrCount("NPick00100")
	c203 := ssrCount("NPick00203")
	c297 := ssrCount("NPick00297")
	if !(c001 >= 15 && c001 <= 21 && c001 < c100 && c100 < c203 && c203 < c297 && c297 <= 126) {
		t.Fatalf("expected strict monotonic era SSR growth: NPick00001=%d, NPick00100=%d, NPick00203=%d, NPick00297=%d", c001, c100, c203, c297)
	}
	// Verify NPick00001 (v1.0.0) non-PU SSRs are strictly <= v1.0.0 and zero welfare SRs leak
	np1Items := fetchRatios(ggToPrimaryFT["NPick00001"])
	for _, it := range np1Items {
		cid := it["item_format"].(map[string]any)["master_id"].(string)
		pt := toInt(it["gacha_display_parts_type"], 31)
		isPu, _ := it["is_pickup"].(bool)
		if (pt == 31 || pt == 32) && !isPu {
			if v := parseVer(charVers[cid]); v > 10000 {
				t.Fatalf("NPick00001 (v1.0.0) leaked future non-PU SSR %s (ver=%s)", cid, charVers[cid])
			}
		}
		if pt == 21 || pt == 22 {
			if !globSR[cid] {
				t.Fatalf("NPick00001 leaked non-permanent/welfare SR %s", cid)
			}
		}
	}

	// 2. Frozen Second_* table reuse (SelectPick00138 & SelectPick00176 keep seasonal limited SSR roster, not 340)
	for _, spGG := range []string{"SelectPick00138", "SelectPick00176"} {
		n := ssrCount(spGG)
		if n < 10 || n >= 60 {
			t.Fatalf("%s expected frozen seasonal limited SSR roster (10..59), got %d", spGG, n)
		}
	}

	// 3. Official rate curves & exact alignment with providing_ratio_display_parts
	checkBanner := func(ggid string, wantSSR, wantSR, wantR float64, wantSortedPUs []float64) {
		t.Helper()
		ft := ggToPrimaryFT[ggid]
		if ft == "" {
			t.Fatalf("missing primary first_table_id for %s", ggid)
		}
		items := fetchRatios(ft)
		var sums [5][2]float64 // [rarity][0=main,1=supp]
		var puPcts []float64
		for _, it := range items {
			pt := toInt(it["gacha_display_parts_type"], 31)
			rv, err := strconv.ParseFloat(strField(it, "providing_ratio"), 64)
			if err != nil {
				t.Fatalf("%s bad ratio %q", ggid, it["providing_ratio"])
			}
			rar := rarityFromDisplayPartsType(pt)
			isSupp := (pt%10 == 2)
			idx := 0
			if isSupp {
				idx = 1
			}
			sums[rar][idx] += rv
			if isPu, _ := it["is_pickup"].(bool); isPu && rar == 4 {
				puPcts = append(puPcts, rv)
			}
		}
		totSSR := sums[4][0] + sums[4][1]
		totSR := sums[3][0] + sums[3][1]
		totR := sums[2][0] + sums[2][1]
		totAll := totSSR + totSR + totR
		if math.Abs(totAll-100.0) > 0.02 {
			t.Fatalf("%s total=%.5f != 100.0", ggid, totAll)
		}
		if math.Abs(totSSR-wantSSR) > 0.02 || math.Abs(totSR-wantSR) > 0.02 || math.Abs(totR-wantR) > 0.02 {
			t.Fatalf("%s tier sums=(%.3f/%.3f/%.3f), want (%.1f/%.1f/%.1f)", ggid, totSSR, totSR, totR, wantSSR, wantSR, wantR)
		}
		if wantSortedPUs != nil {
			sort.Float64s(puPcts)
			if len(puPcts) != len(wantSortedPUs) {
				t.Fatalf("%s pickup count=%d (%v), want %v", ggid, len(puPcts), puPcts, wantSortedPUs)
			}
			for i := range wantSortedPUs {
				if math.Abs(puPcts[i]-wantSortedPUs[i]) > 0.005 {
					t.Fatalf("%s sorted PU rates=%v, want %v", ggid, puPcts, wantSortedPUs)
				}
			}
		}
		// Compare against master_load providing_ratio_display_parts per rarity & role
		dp := dpByFT[ft]
		for _, rar := range []int{4, 3, 2} {
			if sums[rar][0]+sums[rar][1] == 0 {
				continue
			}
			gotDP, ok := dp[rar]
			if !ok {
				t.Fatalf("%s (%s) missing display_parts for rarity %d", ggid, ft, rar)
			}
			if math.Abs(sums[rar][0]-gotDP[0]) > 0.01 || math.Abs(sums[rar][1]-gotDP[1]) > 0.01 {
				t.Fatalf("%s (%s) rar=%d detail=(%.5f,%.5f) != display_parts=(%.5f,%.5f)",
					ggid, ft, rar, sums[rar][0], sums[rar][1], gotDP[0], gotDP[1])
			}
		}
	}

	checkBanner("NPick00001", 4.0, 22.0, 74.0, []float64{1.2, 1.2})                // 2-PU v1.0.0 standard equal
	checkBanner("NPick00241", 4.0, 22.0, 74.0, []float64{0.8, 0.8, 0.8})           // 3-PU JP 4.6 standard equal
	checkBanner("NPick00237", 4.0, 22.0, 74.0, []float64{1.2, 1.2})                // 2-PU JP 4.5 equal
	checkBanner("NPick00238", 4.0, 22.0, 74.0, []float64{1.0})                     // 1-PU JP 4.5 single
	checkBanner("NPick00203", 4.0, 22.0, 74.0, []float64{0.8, 1.6})                // 2-PU solo focus (Gabriel 1.6%)
	checkBanner("NPick00204", 4.0, 22.0, 74.0, []float64{0.8, 1.6})                // 2-PU solo focus swapped (Sugawara 1.6%)
	checkBanner("NPick00109", 4.0, 22.0, 74.0, []float64{0.45, 0.45, 1.5})         // 3-PU solo focus
	checkBanner("Sp90002", 6.0, 20.0, 74.0, nil)                                   // 1.5x Legend Fes (6% SSR / 20% SR / 74% R)
	checkBanner("Sp90070", 100.0, 0.0, 0.0, nil)                                   // 100% SSR-only 2 Fafnirs (50% each)
	if fafItems := fetchRatios(ggToPrimaryFT["Sp90070"]); len(fafItems) != 2 || strField(fafItems[0], "providing_ratio") != "50.00000" || strField(fafItems[1], "providing_ratio") != "50.00000" {
		t.Fatalf("Sp90070 expected 2x 50.00000%% Fafnirs, got %v", fafItems)
	}

	// Verify NPick00203 & NPick00204 assign 1.6% to DIFFERENT focus characters
	focusOf := func(ggid string) string {
		for _, it := range fetchRatios(ggToPrimaryFT[ggid]) {
			if isPu, _ := it["is_pickup"].(bool); isPu && strField(it, "providing_ratio") == "1.60000" {
				return it["item_format"].(map[string]any)["master_id"].(string)
			}
		}
		return ""
	}
	f203, f204 := focusOf("NPick00203"), focusOf("NPick00204")
	if f203 == "" || f204 == "" || f203 == f204 {
		t.Fatalf("expected distinct 1.6%% focus chars for NPick00203 (%s) vs NPick00204 (%s)", f203, f204)
	}

	// 4. Exhaustive cross-check across ALL 680 gacha_rate_profiles: detail sums match display_parts & total==100.0%
	checked := 0
	for ggid := range rateProfiles {
		ft := ggToPrimaryFT[ggid]
		if ft == "" {
			continue
		}
		// Skip multi-banner shared first_table_ids where primary mapping points to a different group
		gs.mu.RLock()
		resolvedGG, _ := gs.resolveGachaGroupAndTableLocked("", ft)
		gs.mu.RUnlock()
		if resolvedGG != ggid {
			continue
		}
		items := fetchRatios(ft)
		var sums [5][2]float64
		for _, it := range items {
			pt := toInt(it["gacha_display_parts_type"], 31)
			rv, _ := strconv.ParseFloat(strField(it, "providing_ratio"), 64)
			rar := rarityFromDisplayPartsType(pt)
			idx := 0
			if pt%10 == 2 {
				idx = 1
			}
			sums[rar][idx] += rv
		}
		tot := sums[4][0] + sums[4][1] + sums[3][0] + sums[3][1] + sums[2][0] + sums[2][1]
		if math.Abs(tot-100.0) > 0.02 {
			t.Fatalf("profile %s (%s) sum=%.5f != 100.0", ggid, ft, tot)
		}
		dp := dpByFT[ft]
		for _, rar := range []int{4, 3, 2} {
			if sums[rar][0]+sums[rar][1] == 0 {
				continue
			}
			gotDP, ok := dp[rar]
			if !ok {
				t.Fatalf("profile %s (%s) missing display_parts rar=%d", ggid, ft, rar)
			}
			if math.Abs(sums[rar][0]-gotDP[0]) > 0.015 || math.Abs(sums[rar][1]-gotDP[1]) > 0.015 {
				t.Fatalf("profile %s (%s) rar=%d detail=(%.5f,%.5f) != dp=(%.5f,%.5f)",
					ggid, ft, rar, sums[rar][0], sums[rar][1], gotDP[0], gotDP[1])
			}
		}
		checked++
	}
	if checked < 520 {
		t.Fatalf("expected >=520 unique rate_profile first_table_ids checked, got %d", checked)
	}
	t.Logf("Verified %d unique non-captured rate_profile tables match display_parts within 0.015%% (sum==100.0%%)", checked)
}
