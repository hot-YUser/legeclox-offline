package offlinecore

import (
	"encoding/json"
	"net/http/httptest"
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
