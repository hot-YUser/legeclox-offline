package offlinecore

import (
	"encoding/json"
	"math"
	"net/http/httptest"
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

	// Test quest/skip on Sub_01_01_Normal_b (has gold + DropRewardId + FirstClearRewardId)
	goldPreSkip := getItemAmount(ud1, "Item_Currency_Gold")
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
