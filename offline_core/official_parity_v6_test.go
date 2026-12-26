package offlinecore

import (
	"fmt"
	"testing"
	"time"
)

func TestOfficialParityFreshSeedPurity(t *testing.T) {
	gs := newTestGameState(t, t.TempDir())
	h := gs.NewHandler()

	doJSONReq(t, h, "POST", "/console/api/slots/create", map[string]any{
		"name":   "FreshPurityTest",
		"mode":   "fresh",
		"switch": true,
	})

	ud := doJSONReq(t, h, "POST", "/v1/user/load_user_data", map[string]any{})["result"].(map[string]any)
	u := ud["UserData"].(map[string]any)

	// 2 main chars, 0 support chars
	cl := ud["CharacterList"].(map[string]any)
	mains, _ := cl["mainCharacterList"].([]any)
	supps, _ := cl["supportCharacterList"].([]any)
	if len(mains) != 2 {
		t.Fatalf("expected 2 main characters in fresh seed, got %d", len(mains))
	}
	if len(supps) != 0 {
		t.Fatalf("expected 0 support characters in fresh seed, got %d", len(supps))
	}

	// 0 equipment, 0 amulets
	il := ud["ItemList"].(map[string]any)
	eqs, _ := il["EquipmentList"].([]any)
	ams, _ := il["amulet_list"].([]any)
	if len(eqs) != 0 {
		t.Fatalf("expected 0 equipments in fresh seed, got %d", len(eqs))
	}
	if len(ams) != 0 {
		t.Fatalf("expected 0 amulets in fresh seed, got %d", len(ams))
	}

	// No Item_MyPageBGM_0000 and bgm_id == []
	if amt := getItemAmount(ud, "Item_MyPageBGM_0000"); amt != 0 {
		t.Fatalf("fresh seed must not contain Item_MyPageBGM_0000, got %d", amt)
	}
	bg, _ := u["my_page_background"].(map[string]any)
	if bg != nil {
		if bgms := strSliceFromAny(bg["bgm_id"]); len(bgms) != 0 {
			t.Fatalf("expected empty bgm_id in fresh seed, got %#v", bgms)
		}
	}

	// profileMessage == ""
	if msg := strField(u, "profileMessage", "profile_message"); msg != "" {
		t.Fatalf("expected empty profileMessage in fresh seed, got %q", msg)
	}

	// Currencies & stamina
	if free := getItemAmount(ud, "Item_Stone_Free"); free != 0 {
		t.Fatalf("expected Item_Stone_Free==0 in fresh seed, got %d", free)
	}
	if gold := getItemAmount(ud, "Item_Currency_Gold"); gold != 0 {
		t.Fatalf("expected Item_Currency_Gold==0 in fresh seed, got %d", gold)
	}
	if paid := getItemAmount(ud, "Item_Stone_Paid"); paid < 999999 {
		t.Fatalf("expected Item_Stone_Paid>=999999 in fresh seed, got %d", paid)
	}
	if stam := toInt(u["stamina"], 0); stam != 9999 {
		t.Fatalf("expected stamina==9999 in fresh seed, got %d", stam)
	}
}

func TestOfficialParityEquipmentAmuletFormulasEnchantAndSynthesis(t *testing.T) {
	gs := newTestGameState(t, t.TempDir())
	h := gs.NewHandler()

	doJSONReq(t, h, "POST", "/console/api/slots/create", map[string]any{
		"name":   "EquipParityTest",
		"mode":   "fresh",
		"switch": true,
	})

	// 1. Item_Equipment_R_01 Lv50 formula check (Hp:267, ATK:65, MATK:65)
	gs.mu.RLock()
	st := computeEquipmentStatusFromCatalog(gs.Catalog, "Item_Equipment_R_01", 50)
	maxLvs := []int{}
	for bl := 1; bl <= 5; bl++ {
		maxLvs = append(maxLvs, equipmentMaxLevelForBreakLimit(gs.Catalog, "Item_Equipment_R_01", bl))
	}
	gs.mu.RUnlock()
	if toInt(st["Hp"], 0) != 267 || toInt(st["PhysicalAttack"], 0) != 65 || toInt(st["MagicalAttack"], 0) != 65 {
		t.Fatalf("unexpected Item_Equipment_R_01 Lv50 status: %#v (want Hp:267 ATK:65 MATK:65)", st)
	}
	wantLvs := []int{10, 20, 30, 40, 50}
	for i, w := range wantLvs {
		if maxLvs[i] != w {
			t.Fatalf("break limit %d max level mismatch: got %d want %d (all=%v)", i+1, maxLvs[i], w, maxLvs)
		}
	}

	// 2. SSR equipment starts at break limit 2 (MaxLevel 20), R equipment starts at 1 (MaxLevel 10).
	gs.mu.Lock()
	gs.addEquipmentInstanceLocked("Item_Equipment_SSR_0001", 1)
	gs.addEquipmentInstanceLocked("Item_Equipment_R_01", 1)
	eqs := gs.resultMapLocked()["ItemList"].(map[string]any)["EquipmentList"].([]any)
	ssrEq := eqs[0].(map[string]any)
	rEq := eqs[1].(map[string]any)
	ssrEqID := toInt64(ssrEq["Id"], 0)
	rEqID := toInt64(rEq["Id"], 0)
	ssrBL := toInt(ssrEq["break_limit"], 0)
	ssrMaxLv := toInt(ssrEq["MaxLevel"], 0)
	rBL := toInt(rEq["break_limit"], 0)
	rMaxLv := toInt(rEq["MaxLevel"], 0)
	gs.mu.Unlock()
	if ssrBL != 2 || ssrMaxLv != 20 {
		t.Fatalf("expected SSR equipment initial BL=2 MaxLevel=20, got BL=%d MaxLevel=%d", ssrBL, ssrMaxLv)
	}
	if rBL != 1 || rMaxLv != 10 {
		t.Fatalf("expected R equipment initial BL=1 MaxLevel=10, got BL=%d MaxLevel=%d", rBL, rMaxLv)
	}

	// 3. Equipment enchant roll & fix (normal mode rejects missing material, succeeds with stone+gold)
	errEnch := doJSONReq(t, h, "POST", "/v1/baggage/enchantEquipmentStart", map[string]any{
		"targetEquipmentUserId": rEqID,
		"enchantItemMasterId":   "Item_Enchant_Stone_01",
	})
	if errEnch["error"] == nil {
		t.Fatalf("expected enchantEquipmentStart without material to fail in normal mode, got %#v", errEnch)
	}
	// Find a valid enchant stone and cost from catalog
	var stoneID string
	gs.mu.Lock()
	if gr, ok := gs.Catalog["growth_rules"].(map[string]any); ok {
		if enRoot, ok2 := gr["enchant"].(map[string]any); ok2 {
			if enchList, ok3 := enRoot["enchants"].([]any); ok3 && len(enchList) > 0 {
				if em, ok4 := enchList[0].(map[string]any); ok4 {
					stoneID = strField(em, "item_id")
				}
			} else if enchMap, ok3 := enRoot["enchants"].(map[string]any); ok3 {
				for _, v := range enchMap {
					if em, ok4 := v.(map[string]any); ok4 {
						if sid := strField(em, "item_id"); sid != "" {
							stoneID = sid
							break
						}
					}
				}
			}
		}
	}
	if stoneID == "" {
		stoneID = "Item_Enchant_Stone_01"
	}
	gs.setItemAmountLocked(stoneID, 2)
	gs.setItemAmountLocked("Item_Currency_Gold", 500000)
	gs.mu.Unlock()

	enchResp := doJSONReq(t, h, "POST", "/v1/baggage/enchantEquipmentStart", map[string]any{
		"targetEquipmentUserId": rEqID,
		"enchantItemMasterId":   stoneID,
	})
	if enchResp["error"] != nil {
		t.Fatalf("expected enchantEquipmentStart to succeed with %s, got %#v", stoneID, enchResp)
	}
	fixResp := doJSONReq(t, h, "POST", "/v1/baggage/enchantEquipmentFix", map[string]any{
		"targetEquipmentUserId": rEqID,
	})
	if fixResp["error"] != nil {
		t.Fatalf("expected enchantEquipmentFix to succeed, got %#v", fixResp)
	}
	_ = ssrEqID

	// 4. Amulet synthesis (normal mode rejects insufficient gold, succeeds with gold and removes consume amulet)
	gs.mu.Lock()
	gs.addAmuletInstanceLocked("Item_Amulet_R_0001", 2)
	ams := gs.resultMapLocked()["ItemList"].(map[string]any)["amulet_list"].([]any)
	amMainID := toInt64(ams[0].(map[string]any)["id"], 0)
	amSubID := toInt64(ams[1].(map[string]any)["id"], 0)
	gs.setItemAmountLocked("Item_Currency_Gold", 0)
	gs.mu.Unlock()

	errSyn := doJSONReq(t, h, "POST", "/v1/baggage/synthesis_amulet", map[string]any{
		"target_amulet_user_id":  amMainID,
		"consume_amulet_user_id": amSubID,
	})
	if errSyn["error"] == nil {
		t.Fatalf("expected synthesis_amulet with 0 gold to fail in normal mode, got %#v", errSyn)
	}
	gs.mu.Lock()
	gs.setItemAmountLocked("Item_Currency_Gold", 500000)
	gs.mu.Unlock()
	synResp := doJSONReq(t, h, "POST", "/v1/baggage/synthesis_amulet", map[string]any{
		"target_amulet_user_id":  amMainID,
		"consume_amulet_user_id": amSubID,
	})
	if synResp["error"] != nil {
		t.Fatalf("expected synthesis_amulet to succeed with gold, got %#v", synResp)
	}
	if rm := toInt64(synResp["result"].(map[string]any)["removed_amulet_user_id"], 0); rm != amSubID {
		t.Fatalf("expected removed_amulet_user_id=%d, got %d", amSubID, rm)
	}
}

func TestOfficialParityDuplicateFragmentsByRarity(t *testing.T) {
	gs := newTestGameState(t, t.TempDir())
	gs.mu.RLock()
	defer gs.mu.RUnlock()

	frags, _ := gs.Catalog["fragments"].(map[string]any)
	byChar, _ := frags["by_char"].(map[string]any)
	byCharacter, _ := frags["by_character"].(map[string]any)
	var ssrID, srID, rID string
	for cid := range byChar {
		_, _, rar := gs.charCatalogEntryLocked(cid)
		fc := toInt(byCharacter[cid], -1)
		if rar == 4 && fc == 50 && ssrID == "" {
			ssrID = cid
		} else if rar == 3 && fc == 20 && srID == "" {
			srID = cid
		} else if rar == 2 && fc == 5 && rID == "" {
			rID = cid
		}
		if ssrID != "" && srID != "" && rID != "" {
			break
		}
	}
	if ssrID == "" || srID == "" || rID == "" {
		t.Fatalf("could not locate sample SSR/SR/R chars with official fragment counts (ssr=%q sr=%q r=%q)", ssrID, srID, rID)
	}
	if _, cnt := gs.fragmentForDuplicateCharLocked(ssrID); cnt != 50 {
		t.Fatalf("SSR %s duplicate fragment count mismatch: got %d want 50", ssrID, cnt)
	}
	if _, cnt := gs.fragmentForDuplicateCharLocked(srID); cnt != 20 {
		t.Fatalf("SR %s duplicate fragment count mismatch: got %d want 20", srID, cnt)
	}
	if _, cnt := gs.fragmentForDuplicateCharLocked(rID); cnt != 5 {
		t.Fatalf("R %s duplicate fragment count mismatch: got %d want 5", rID, cnt)
	}
}

func TestOfficialParityCampaignsAndDailyLimits(t *testing.T) {
	gs := newTestGameState(t, t.TempDir())
	h := gs.NewHandler()

	doJSONReq(t, h, "POST", "/console/api/slots/create", map[string]any{
		"name":   "CampaignParityTest",
		"mode":   "fresh",
		"switch": true,
	})

	// Verify active campaign values loaded from JP 5.1.0 catalog
	gs.mu.RLock()
	c417 := activeCampaignValue(gs.Catalog, "quest", "417", 0)
	c408 := activeCampaignValue(gs.Catalog, "quest", "408", 0)
	c418 := activeCampaignValue(gs.Catalog, "quest", "418", 0)
	c419 := activeCampaignValue(gs.Catalog, "quest", "419", 0)
	c15 := activeCampaignValue(gs.Catalog, "fragment", "15", 0)
	c100019 := activeCampaignValue(gs.Catalog, "board_game", "100019", 0)
	gs.mu.RUnlock()
	if c417 != 6 || c408 != 4 || c418 != 1 || c419 != 1 || c15 != 18 || c100019 != 3 {
		t.Fatalf("unexpected active campaign values: 417=%d 408=%d 418=%d 419=%d 15=%d 100019=%d",
			c417, c408, c418, c419, c15, c100019)
	}

	// Sub quest 6x drop campaign (417)
	gs.mu.Lock()
	gs.setItemAmountLocked("Item_Material_Board_N_01", 0)
	drops := gs.resolveQuestDropWithCampaignLocked("Sub_01_01_Normal_b", 6)
	_ = drops
	// Direct test with a known RewardList ID from catalog
	baseDrops := gs.resolveRewardIDLocked("Sub_01_01_Normal_b", 1)
	_ = baseDrops
	gs.mu.Unlock()

	// Find a non-unique drop reward ID for Sub_01_01_Normal_b
	var dropID string
	gs.mu.RLock()
	if qm, ok := gs.Catalog["quests"].(map[string]any); ok {
		if qe, ok2 := qm["Sub_01_01_Normal_b"].(map[string]any); ok2 {
			dropID = strField(qe, "drop_reward_id")
		}
	}
	gs.mu.RUnlock()
	if dropID != "" {
		gs.mu.Lock()
		single := gs.resolveQuestDropWithCampaignLocked(dropID, 1)
		singleAmt := 0
		var sampleID string
		for _, it := range single {
			m, ok := it.(map[string]any)
			if !ok {
				continue
			}
			mid := strField(m, "master_id")
			if mid != "" && toInt(m["sheet_type"], 1) == 1 {
				sampleID = mid
				singleAmt = toInt(m["amount"], 0)
				break
			}
		}
		multi := gs.resolveQuestDropWithCampaignLocked(dropID, 6)
		multiAmt := 0
		for _, it := range multi {
			if m, ok := it.(map[string]any); ok && strField(m, "master_id") == sampleID {
				multiAmt = toInt(m["amount"], 0)
				break
			}
		}
		gs.mu.Unlock()
		if sampleID != "" && singleAmt > 0 && (multiAmt < 6 || multiAmt%6 != 0) {
			t.Fatalf("expected 6x campaign drop multiple for %s: single=%d multi=%d", sampleID, singleAmt, multiAmt)
		}
	}

	// Daily mission stamina 4x (campaign 408)
	gs.mu.Lock()
	var campGroupID, campMissionID string
	if gr, ok := gs.Catalog["active_campaigns"].(map[string]any); ok {
		if qc, ok2 := gr["quest_campaigns"].(map[string]any); ok2 {
			if cObj, ok3 := qc["408"].(map[string]any); ok3 {
				if fl, ok4 := cObj["filters"].([]any); ok4 && len(fl) > 0 {
					campGroupID, _ = fl[0].(string)
				}
			}
		}
	}
	if missions, ok := gs.Catalog["missions"].(map[string]any); ok && campGroupID != "" {
		for mid, raw := range missions {
			mm, ok2 := raw.(map[string]any)
			if !ok2 {
				continue
			}
			if strField(mm, "group_id") == campGroupID {
				campMissionID = mid
				break
			}
		}
	}
	gs.mu.Unlock()
	if campMissionID != "" {
		mr := doJSONReq(t, h, "POST", "/v1/mission/receive_reward", map[string]any{
			"mission_id_list": []string{campMissionID},
		})
		if mr["error"] != nil {
			t.Fatalf("mission/receive_reward failed for %s: %#v", campMissionID, mr)
		}
	}

	// Fragment receive limit: 9 + 18 = 27 total per day, 3 per character
	gs.mu.Lock()
	res := gs.resultMapLocked()
	todayArr := []any{}
	for i := 0; i < 9; i++ {
		todayArr = append(todayArr, map[string]any{
			"MasterCharacterId": fmt.Sprintf("Ch999900%03d", i+1),
			"DailyReceiveCount": 3,
		})
	}
	res["TodayReceivedFragmentList"] = todayArr
	if ch, _ := gs.findCharLocked("Ch000100101", 0); ch != nil {
		ch["favorability_level"] = 10
	}
	gs.mu.Unlock()
	// Already 9*3 = 27 received today; 28th must fail.
	fragErr := doJSONReq(t, h, "POST", "/v1/character/receive_fragment", map[string]any{
		"masterCharacterId": "Ch000100101",
		"masterItemId":      "Item_Fragment_Ch000100101",
		"count":             1,
		"isMain":            true,
	})
	if fragErr["error"] == nil {
		t.Fatalf("expected receive_fragment #28 to be rejected (9+18=27 cap), got %#v", fragErr)
	}
	// With 26 received, #27 succeeds.
	gs.mu.Lock()
	todayArr[0].(map[string]any)["DailyReceiveCount"] = 2
	gs.mu.Unlock()
	fragOk := doJSONReq(t, h, "POST", "/v1/character/receive_fragment", map[string]any{
		"masterCharacterId": "Ch000100101",
		"masterItemId":      "Item_Fragment_Ch000100101",
		"count":             1,
		"isMain":            true,
	})
	if fragOk["error"] != nil {
		t.Fatalf("expected receive_fragment #27 to succeed, got %#v", fragOk)
	}

	// Daily rollover clears daily_reward_received_list, daily_free_roll_used, shop_daily_update_counts
	gs.mu.Lock()
	res = gs.resultMapLocked()
	res["daily_reward_received_list"] = []any{map[string]any{"daily_reward_group_id": "test", "daily_reward_received_count": 3}}
	res["shop_daily_update_counts"] = map[string]any{"Shop_001": 5}
	res["board_game_state"] = map[string]any{"daily_free_roll_used": 6, "daily_limited_roll_used": 2, "daily_paid_roll_used": 3}
	// Force previous JST day
	res["offline_last_reset_day"] = time.Now().In(offlineJST).AddDate(0, 0, -1).Format("2006-01-02")
	gs.rolloverPeriodicCountersLocked(time.Now())
	drl, _ := res["daily_reward_received_list"].([]any)
	shopCounts, _ := res["shop_daily_update_counts"].(map[string]any)
	freeUsed, limUsed, paidUsed := 0, 0, 0
	if bgs, ok := res["board_game_state"].(map[string]any); ok {
		freeUsed = toInt(bgs["daily_free_roll_used"], -1)
		limUsed = toInt(bgs["daily_limited_roll_used"], -1)
		paidUsed = toInt(bgs["daily_paid_roll_used"], -1)
	}
	gs.mu.Unlock()
	if len(drl) != 0 {
		t.Fatalf("expected daily_reward_received_list cleared on rollover, got %#v", drl)
	}
	if len(shopCounts) != 0 {
		t.Fatalf("expected shop_daily_update_counts cleared on rollover, got %#v", shopCounts)
	}
	if freeUsed != 0 || limUsed != 0 || paidUsed != 0 {
		t.Fatalf("expected board_game daily roll counts reset to 0 on rollover, got free=%d lim=%d paid=%d", freeUsed, limUsed, paidUsed)
	}
}

func TestOfficialParityLoginBonusAndPresentBox(t *testing.T) {
	gs := newTestGameState(t, t.TempDir())
	h := gs.NewHandler()

	doJSONReq(t, h, "POST", "/console/api/slots/create", map[string]any{
		"name":   "LoginPresentTest",
		"mode":   "fresh",
		"switch": true,
	})

	// 1. tutorial_stage < 100 masks UserLoginBonusList in load_user_data response
	udPre := doJSONReq(t, h, "POST", "/v1/user/load_user_data", map[string]any{})["result"].(map[string]any)
	if lb, _ := udPre["UserLoginBonusList"].([]any); len(lb) != 0 {
		t.Fatalf("expected UserLoginBonusList masked while tutorial_stage < 100, got %#v", lb)
	}

	// 2. tutorial_stage == 100 (with HideRedDots=false) exposes permanent login bonuses and allows daily JST claim once
	gs.mu.Lock()
	gs.Cfg.HideRedDots = false
	gs.resultMapLocked()["TutorialProgress"] = map[string]any{"Stage": 100, "IsFinish": true}
	gs.mu.Unlock()
	udPost := doJSONReq(t, h, "POST", "/v1/user/load_user_data", map[string]any{})["result"].(map[string]any)
	lbPost, _ := udPost["UserLoginBonusList"].([]any)
	if len(lbPost) == 0 {
		t.Fatalf("expected non-empty UserLoginBonusList after tutorial_stage==100")
	}

	claim1 := doJSONReq(t, h, "POST", "/v1/login_bonus/receive", map[string]any{})["result"].(map[string]any)
	bl1, _ := claim1["BonusList"].([]any)
	if len(bl1) == 0 {
		t.Fatalf("expected first daily login_bonus/receive to grant bonuses, got %#v", claim1)
	}
	// Same-day second claim must not re-grant
	claim2 := doJSONReq(t, h, "POST", "/v1/login_bonus/receive", map[string]any{})["result"].(map[string]any)
	bl2, _ := claim2["BonusList"].([]any)
	if len(bl2) != 0 {
		t.Fatalf("expected same-day second login_bonus/receive to return empty BonusList, got %#v", bl2)
	}

	// 3. Present box lifecycle: add -> list -> receive -> receive_bulk -> history & balance
	gs.mu.Lock()
	res := gs.resultMapLocked()
	freeBefore := gs.itemAmountLocked("Item_Stone_Free")
	goldBefore := gs.itemAmountLocked("Item_Currency_Gold")
	id1 := addPresentItemLocked(res, "Test Gift 1", "Desc 1", "Item_Stone_Free", 123, 1)
	id2 := addPresentItemLocked(res, "Test Gift 2", "Desc 2", "Item_Currency_Gold", 456, 1)
	gs.mu.Unlock()
	if id1 <= 0 || id2 <= id1 {
		t.Fatalf("expected strictly increasing present IDs, got id1=%d id2=%d", id1, id2)
	}

	pl := doJSONReq(t, h, "POST", "/v1/present/list", map[string]any{})["result"].(map[string]any)
	if arr, _ := pl["presentList"].([]any); len(arr) != 2 {
		t.Fatalf("expected 2 presents in present/list, got %#v", pl["presentList"])
	}

	doJSONReq(t, h, "POST", "/v1/present/receive", map[string]any{"presentIdList": []int{id1}})
	gs.mu.RLock()
	freeMid := gs.itemAmountLocked("Item_Stone_Free")
	goldMid := gs.itemAmountLocked("Item_Currency_Gold")
	gs.mu.RUnlock()
	if freeMid != freeBefore+123 || goldMid != goldBefore {
		t.Fatalf("expected only present %d credited: free %d->%d gold %d->%d", id1, freeBefore, freeMid, goldBefore, goldMid)
	}

	doJSONReq(t, h, "POST", "/v1/present/receive_bulk", map[string]any{})
	plEnd := doJSONReq(t, h, "POST", "/v1/present/list", map[string]any{})["result"].(map[string]any)
	if arr, _ := plEnd["presentList"].([]any); len(arr) != 0 {
		t.Fatalf("expected 0 remaining presents after receive_bulk, got %#v", arr)
	}
	if hist, _ := plEnd["presentHistoryList"].([]any); len(hist) != 2 {
		t.Fatalf("expected 2 items in present history, got %#v", hist)
	}
	gs.mu.RLock()
	goldEnd := gs.itemAmountLocked("Item_Currency_Gold")
	gs.mu.RUnlock()
	if goldEnd != goldBefore+456 {
		t.Fatalf("expected present %d credited gold %d->%d", id2, goldBefore, goldEnd)
	}
}

func TestOfficialParityBattleRewardsAndGrowthAtomicity(t *testing.T) {
	gs := newTestGameState(t, t.TempDir())
	h := gs.NewHandler()

	doJSONReq(t, h, "POST", "/console/api/slots/create", map[string]any{
		"name":   "GrowthAtomicTest",
		"mode":   "fresh",
		"switch": true,
	})

	// 1. abyssalMazeCoinAmountLocked returns real catalog values
	gs.mu.RLock()
	var sampleAbyssID string
	var sampleAbyssCoin int
	if gr, ok := gs.Catalog["growth_rules"].(map[string]any); ok {
		if coins, ok2 := gr["abyssal_maze_coins"].(map[string]any); ok2 {
			for qid, raw := range coins {
				if v := toInt(raw, 0); v > 0 && v != 100 {
					sampleAbyssID = qid
					sampleAbyssCoin = v
					break
				}
			}
		}
	}
	gotCoin := gs.abyssalMazeCoinAmountLocked(sampleAbyssID)
	gs.mu.RUnlock()
	if sampleAbyssID != "" && gotCoin != sampleAbyssCoin {
		t.Fatalf("abyssalMazeCoinAmountLocked(%s) = %d, want %d", sampleAbyssID, gotCoin, sampleAbyssCoin)
	}

	// 2. battle_join_count increments even at max level
	gs.mu.Lock()
	ch, _ := gs.findCharLocked("Ch000100101", 0)
	ch["level"] = 120
	ch["battle_join_count"] = 7
	gs.mu.Unlock()
	doJSONReq(t, h, "POST", "/v1/battle/win", map[string]any{
		"questId":             "Main_001_01_m",
		"mainCharacterIdList": []string{"Ch000100101"},
	})
	gs.mu.RLock()
	chAfter, _ := gs.findCharLocked("Ch000100101", 0)
	jcAfter := toInt(chAfter["battle_join_count"], 0)
	gs.mu.RUnlock()
	if jcAfter != 8 {
		t.Fatalf("expected battle_join_count to increment at max level (7->8), got %d", jcAfter)
	}

	// 3. character/enhance with empty itemList must NOT grant free EXP
	gs.mu.Lock()
	chAfter["level"] = 1
	chAfter["exp"] = 0
	gs.mu.Unlock()
	doJSONReq(t, h, "POST", "/v1/character/enhance", map[string]any{
		"masterCharacterId": "Ch000100101",
		"itemList":          []any{},
	})
	gs.mu.RLock()
	chNoFree, _ := gs.findCharLocked("Ch000100101", 0)
	expNoFree := toInt(chNoFree["exp"], -1)
	gs.mu.RUnlock()
	if expNoFree != 0 {
		t.Fatalf("empty itemList character/enhance must not grant free exp, got %d", expNoFree)
	}

	// 4. character/enhance_bulk two-phase atomic deduction (official bulkInfoList contract)
	gs.mu.Lock()
	gs.setItemAmountLocked("Item_Material_Main_Exp_N", 1)
	gs.setItemAmountLocked("Item_Material_Main_Exp_R", 0)
	gs.mu.Unlock()
	ebErr := doJSONReq(t, h, "POST", "/v1/character/enhance_bulk", map[string]any{
		"type": 0,
		"bulkInfoList": []any{
			map[string]any{
				"characterId": "Ch000100101",
				"itemList": []any{
					map[string]any{"itemId": "Item_Material_Main_Exp_N", "requestCount": 1},
					map[string]any{"itemId": "Item_Material_Main_Exp_R", "requestCount": 5},
				},
			},
		},
	})
	if ebErr["error"] == nil {
		t.Fatalf("expected character/enhance_bulk to fail atomically on missing R material, got %#v", ebErr)
	}
	gs.mu.RLock()
	remN := gs.itemAmountLocked("Item_Material_Main_Exp_N")
	gs.mu.RUnlock()
	if remN != 1 {
		t.Fatalf("expected atomic rollback on enhance_bulk failure: N material should remain 1, got %d", remN)
	}

	// 5. character/break_limit rejects insufficient fragment
	blErr := doJSONReq(t, h, "POST", "/v1/character/break_limit", map[string]any{
		"masterCharacterId": "Ch000100101",
	})
	if blErr["error"] == nil {
		t.Fatalf("expected character/break_limit without fragments to fail in normal mode, got %#v", blErr)
	}

	// 6. character/class_up rejects insufficient materials
	gs.mu.Lock()
	gs.setItemAmountLocked("Item_Currency_Gold", 0)
	gs.mu.Unlock()
	cuErr := doJSONReq(t, h, "POST", "/v1/character/class_up", map[string]any{
		"masterCharacterId": "Ch000100101",
	})
	if cuErr["error"] == nil {
		t.Fatalf("expected character/class_up without materials to fail in normal mode, got %#v", cuErr)
	}

	// 7. character/engage rejects when requirements unmet
	engErr := doJSONReq(t, h, "POST", "/v1/character/engage", map[string]any{
		"masterCharacterId": "Ch000100101",
	})
	if engErr["error"] == nil {
		t.Fatalf("expected character/engage without BL/class/fav/materials to fail in normal mode, got %#v", engErr)
	}

	// 8. training_board/release rejects without materials
	tbErr := doJSONReq(t, h, "POST", "/v1/training_board/release", map[string]any{
		"master_character_id": "Ch000100101",
		"node_id":             "Node_Main_1_1",
		"board_type":          1,
		"node_type":           101,
		"level":               1,
	})
	if tbErr["error"] == nil {
		t.Fatalf("expected training_board/release without materials to fail in normal mode, got %#v", tbErr)
	}

	// 9. legend_mastery/enhance_master rejects without materials
	lmErr := doJSONReq(t, h, "POST", "/v1/legend_mastery/enhance_master", map[string]any{
		"master_enhance_level": 1,
	})
	if lmErr["error"] == nil {
		t.Fatalf("expected legend_mastery/enhance_master without materials to fail in normal mode, got %#v", lmErr)
	}

	// 10. shop/fragment_exchange rejects missing fragment & succeeds with fragment
	feErr := doJSONReq(t, h, "POST", "/v1/shop/fragment_exchange", map[string]any{
		"item_id_list": []string{"Item_Fragment_Ch000100101"},
	})
	if feErr["error"] == nil {
		t.Fatalf("expected shop/fragment_exchange without fragment to fail in normal mode, got %#v", feErr)
	}
	gs.mu.Lock()
	gs.setItemAmountLocked("Item_Fragment_Ch000100101", 3)
	gs.mu.Unlock()
	feOk := doJSONReq(t, h, "POST", "/v1/shop/fragment_exchange", map[string]any{
		"item_id_list": []string{"Item_Fragment_Ch000100101"},
	})
	if feOk["error"] != nil {
		t.Fatalf("expected shop/fragment_exchange with fragment to succeed, got %#v", feOk)
	}
	gs.mu.RLock()
	if rem := gs.itemAmountLocked("Item_Fragment_Ch000100101"); rem != 0 {
		gs.mu.RUnlock()
		t.Fatalf("expected exchanged fragment consumed to 0, got %d", rem)
	}
	gs.mu.RUnlock()

	// 11. shop/update rejects insufficient free stone & deducts 5 when sufficient
	gs.mu.Lock()
	gs.setItemAmountLocked("Item_Stone_Free", 0)
	gs.mu.Unlock()
	suErr := doJSONReq(t, h, "POST", "/v1/shop/update", map[string]any{
		"shop_id": "Shop_001",
	})
	if suErr["error"] == nil {
		t.Fatalf("expected shop/update with 0 free stone to fail in normal mode, got %#v", suErr)
	}
	gs.mu.Lock()
	gs.setItemAmountLocked("Item_Stone_Free", 20)
	gs.mu.Unlock()
	suOk := doJSONReq(t, h, "POST", "/v1/shop/update", map[string]any{
		"shop_id": "Shop_001",
	})
	if suOk["error"] != nil {
		t.Fatalf("expected shop/update with 20 free stone to succeed, got %#v", suOk)
	}
	gs.mu.RLock()
	if rem := gs.itemAmountLocked("Item_Stone_Free"); rem != 15 {
		gs.mu.RUnlock()
		t.Fatalf("expected shop/update to deduct 5 free stone (20->15), got %d", rem)
	}
	gs.mu.RUnlock()
}
