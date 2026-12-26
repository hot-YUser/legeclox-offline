package offlinecore

import (
	"testing"
	"time"
)

func TestContractsFixSuite(t *testing.T) {
	gs := newTestGameState(t, t.TempDir())
	h := gs.NewHandler()

	newFreshSlot := func(t *testing.T, name string) {
		t.Helper()
		doJSONReq(t, h, "POST", "/console/api/slots/create", map[string]any{
			"name":   name,
			"mode":   "fresh",
			"switch": true,
		})
	}

	t.Run("InvasionQuestSlotsContract", func(t *testing.T) {
		newFreshSlot(t, "InvasionTest")
		now := time.Now().Unix()
		validateSlots := func(endpoint string, resp map[string]any) {
			t.Helper()
			res, ok := resp["result"].(map[string]any)
			if !ok {
				t.Fatalf("%s missing result object: %#v", endpoint, resp)
			}
			slots, ok := res["InvasionQuestSlot"].([]any)
			if !ok || len(slots) == 0 {
				t.Fatalf("%s expected non-empty InvasionQuestSlot, got %#v", endpoint, res["InvasionQuestSlot"])
			}
			seenTypes := map[int]bool{}
			for _, raw := range slots {
				sm, ok := raw.(map[string]any)
				if !ok {
					t.Fatalf("%s slot is not object: %#v", endpoint, raw)
				}
				qt := toInt(sm["InvasionQuestType"], 0)
				sg := toInt(sm["SubGroupNumber"], 0)
				vs := toInt64(sm["VisibleStartTime"], 0)
				ve := toInt64(sm["VisibleEndTime"], 0)
				if qt < 2 || qt > 6 {
					t.Fatalf("%s unexpected InvasionQuestType=%d", endpoint, qt)
				}
				if sg < 1 || sg > 3 {
					t.Fatalf("%s unexpected SubGroupNumber=%d", endpoint, sg)
				}
				if vs >= now || ve <= now {
					t.Fatalf("%s invalid window start=%d end=%d now=%d", endpoint, vs, ve, now)
				}
				seenTypes[qt] = true
			}
			if len(seenTypes) < 5 {
				t.Fatalf("%s expected all 5 invasion quest types (2..6), got %#v", endpoint, seenTypes)
			}
		}

		validateSlots("quest/get_invasion", doJSONReq(t, h, "POST", "/v1/quest/get_invasion", map[string]any{}))
		validateSlots("battle/fail", doJSONReq(t, h, "POST", "/v1/battle/fail", map[string]any{}))
		validateSlots("battle/win", doJSONReq(t, h, "POST", "/v1/battle/win", map[string]any{
			"questId":             "Invasion_CharaExp_01_01",
			"mainCharacterIdList": []string{"Ch000100101"},
		}))
		// Clear Invasion_Gold_01_01 before skipping it in normal mode.
		validateSlots("battle/win", doJSONReq(t, h, "POST", "/v1/battle/win", map[string]any{
			"questId":             "Invasion_Gold_01_01",
			"mainCharacterIdList": []string{"Ch000100101"},
		}))
		validateSlots("quest/skip", doJSONReq(t, h, "POST", "/v1/quest/skip", map[string]any{
			"questId":   "Invasion_Gold_01_01",
			"skipCount": 1,
		}))
		validateSlots("user/update_user_data", doJSONReq(t, h, "POST", "/v1/user/update_user_data", map[string]any{}))
	})

	t.Run("MasterRankUnlockExcludedFromBattle", func(t *testing.T) {
		newFreshSlot(t, "MasterRankUnlockTest")

		gs.mu.Lock()
		res := gs.resultMapLocked()
		ud := res["UserData"].(map[string]any)
		ud["level"] = 100
		// Seed No=29 (unlock=700) to confirm evaluateUnlockContentsLocked filters it out.
		res["unlock_content_list"] = []any{29}
		newly := gs.evaluateUnlockContentsLocked()
		pending, _ := res["unlock_content_list"].([]any)
		gs.mu.Unlock()

		for _, no := range newly {
			if no == 29 {
				t.Fatalf("evaluateUnlockContentsLocked must not emit No=29 (unlock=700)")
			}
		}
		for _, v := range pending {
			if toInt(v, 0) == 29 {
				t.Fatalf("unlock_content_list must not contain No=29 (unlock=700), got %#v", pending)
			}
		}

		// Battle settlement at rank 100 must also exclude No=29.
		doJSONReq(t, h, "POST", "/v1/battle/win", map[string]any{
			"questId":             "Main_001_01_m",
			"mainCharacterIdList": []string{"Ch000100101"},
		})
		upd := doJSONReq(t, h, "POST", "/v1/user/update_user_data", map[string]any{})["result"].(map[string]any)
		for _, v := range upd["unlock_content_list"].([]any) {
			if toInt(v, 0) == 29 {
				t.Fatalf("user/update_user_data unlock_content_list must exclude No=29 (unlock=700), got %#v", upd["unlock_content_list"])
			}
		}

		// contents_release/read with 700 remains fully compatible.
		readResp := doJSONReq(t, h, "POST", "/v1/contents_release/read", map[string]any{
			"unlock_content_list": []int{700},
		})
		if readResp["result"] == nil {
			t.Fatalf("expected contents_release/read to succeed, got %#v", readResp)
		}
	})

	t.Run("TrainingBoardStarterMaterials", func(t *testing.T) {
		newFreshSlot(t, "BoardMatsTest")

		// JP 5.1.0 official behavior (Q2): no extra 10x starter material top-up.
		// First-clear rewards of Main_004_03_m (Ch 7-1) and Main_006_01_m (Ch 12-1)
		// naturally grant Item_Material_Board_N_01 x 1 each.
		gs.mu.Lock()
		gs.setItemAmountLocked("Item_Material_Board_N_01", 0)
		gs.setItemAmountLocked("Item_Material_Board_N_08", 25)
		gs.mu.Unlock()

		doJSONReq(t, h, "POST", "/v1/battle/win", map[string]any{
			"questId":             "Main_004_03_m",
			"mainCharacterIdList": []string{"Ch000100101"},
		})
		gs.mu.RLock()
		n01After7 := gs.itemAmountLocked("Item_Material_Board_N_01")
		n08After7 := gs.itemAmountLocked("Item_Material_Board_N_08")
		gs.mu.RUnlock()
		if n01After7 != 1 {
			t.Fatalf("expected Item_Material_Board_N_01=1 from Main_004_03_m first-clear, got %d", n01After7)
		}
		if n08After7 != 25 {
			t.Fatalf("expected Item_Material_Board_N_08 to stay at 25 (no starter top-up), got %d", n08After7)
		}

		// Also verify Ch 12-1 (Main_006_01_m) naturally grants another Item_Material_Board_N_01 x 1.
		doJSONReq(t, h, "POST", "/v1/battle/win", map[string]any{
			"questId":             "Main_006_01_m",
			"mainCharacterIdList": []string{"Ch000100101"},
		})
		gs.mu.RLock()
		n01After12 := gs.itemAmountLocked("Item_Material_Board_N_01")
		n08After12 := gs.itemAmountLocked("Item_Material_Board_N_08")
		gs.mu.RUnlock()
		if n01After12 != 2 {
			t.Fatalf("expected Item_Material_Board_N_01=2 after Ch 7-1 + Ch 12-1 first-clears, got %d", n01After12)
		}
		if n08After12 != 25 {
			t.Fatalf("expected Item_Material_Board_N_08 to stay at 25, got %d", n08After12)
		}
	})

	t.Run("TutorialGachaDualBonusSafetyNet", func(t *testing.T) {
		newFreshSlot(t, "TutGachaSafetyTest")

		// Mark every character in catalog as already owned so len(newCharIDs) == 0.
		gs.mu.Lock()
		if mm, ok := gs.Catalog["main_chars"].(map[string]any); ok {
			for cid := range mm {
				if gs.findMainCharLocked(cid) == nil {
					gs.addMainCharLocked(cid)
				}
			}
		}
		if sm, ok := gs.Catalog["support_chars"].(map[string]any); ok {
			for cid := range sm {
				if gs.findSupportCharLocked(cid) == nil {
					gs.addSupportCharLocked(cid)
				}
			}
		}
		gs.mu.Unlock()

		resp := doJSONReq(t, h, "POST", "/v1/gacha/roll", map[string]any{
			"gachaGroupId": "Other_Tutorial1",
			"gachaId":      "Other_Tutorial1_01",
			"buttonId":     "チュートリアル_10回引く",
			"appearNumber": 1,
		})
		res := resp["result"].(map[string]any)
		bonuses, _ := res["BonusList"].([]any)
		hasFree, hasRune := false, false
		for _, raw := range bonuses {
			if m, ok := raw.(map[string]any); ok {
				switch strField(m, "master_id") {
				case "Item_Stone_Free":
					hasFree = true
				case "Item_rune_master_01":
					hasRune = true
				}
			}
		}
		if !hasFree || !hasRune {
			t.Fatalf("expected Other_Tutorial1 BonusList to always contain Item_Stone_Free and Item_rune_master_01, got %#v", bonuses)
		}
	})

	t.Run("PeriodicRolloverJST", func(t *testing.T) {
		newFreshSlot(t, "RolloverTest")

		dailyGoodsID := "Shop_Stone_01_0003"
		weeklyGoodsID := "Shop_Stone_01_0029"
		monthlyGoodsID := "Shop_Stone_01_0004"

		gs.mu.Lock()
		res := gs.resultMapLocked()
		delete(res, "offline_last_reset_day")
		delete(res, "offline_last_reset_week")
		delete(res, "offline_last_reset_month")
		res["UserQuestList"] = []any{
			map[string]any{"MasterQuestId": "Main_001_01_m", "DailyClearCount": 5, "DailySkipCount": 3, "TotalClearCount": 10},
		}
		res["UserAssetGachaGroupList"] = []any{
			map[string]any{
				"gachaGroupId": "NPick00001",
				"gachaList": []any{
					map[string]any{
						"gachaId": "G1",
						"buttonList": []any{
							map[string]any{"buttonId": "B1", "totalCount": 7, "dailyCount": 2},
						},
					},
				},
			},
		}
		res["TodayReceivedFragmentList"] = []any{
			map[string]any{"MasterCharacterId": "Ch000100101", "TotalReceiveCount": 9, "DailyReceiveCount": 4},
		}
		res["board_game_state"] = map[string]any{"daily_rolled_count": 3, "daily_dice_num": 12, "total_rolled_count": 20}
		res["shop_stock_info"] = map[string]any{
			"normal_goods": []any{
				map[string]any{"shop_id": "Shop_Stone_Regular_01", "goods_id": dailyGoodsID, "has_stock": true, "stock": 0},
				map[string]any{"shop_id": "Shop_Stone_Regular_01", "goods_id": weeklyGoodsID, "has_stock": true, "stock": 0},
				map[string]any{"shop_id": "Shop_Stone_Regular_01", "goods_id": monthlyGoodsID, "has_stock": true, "stock": 0},
			},
			"event_goods":        []any{},
			"shop_stone_product": []any{},
		}

		// 1. First initialization on Sunday 2026-05-03 23:00 JST MUST NOT clear existing progress.
		tSun := time.Date(2026, 5, 3, 23, 0, 0, 0, offlineJST)
		gs.rolloverPeriodicCountersLocked(tSun)
		if toInt(res["UserQuestList"].([]any)[0].(map[string]any)["DailyClearCount"], 0) != 5 {
			gs.mu.Unlock()
			t.Fatalf("first init must not wipe DailyClearCount")
		}

		stockOf := func(gid string) int {
			for _, it := range res["shop_stock_info"].(map[string]any)["normal_goods"].([]any) {
				m := it.(map[string]any)
				if strField(m, "goods_id") == gid {
					return toInt(m["stock"], -1)
				}
			}
			return -1
		}

		// 2. Roll over to Monday 2026-05-04 00:05 JST (day + week change, same month).
		tMon := time.Date(2026, 5, 4, 0, 5, 0, 0, offlineJST)
		gs.rolloverPeriodicCountersLocked(tMon)
		uq := res["UserQuestList"].([]any)[0].(map[string]any)
		if toInt(uq["DailyClearCount"], -1) != 0 || toInt(uq["DailySkipCount"], -1) != 0 || toInt(uq["TotalClearCount"], -1) != 10 {
			gs.mu.Unlock()
			t.Fatalf("unexpected UserQuestList after day rollover: %#v", uq)
		}
		bEntry := res["UserAssetGachaGroupList"].([]any)[0].(map[string]any)["gachaList"].([]any)[0].(map[string]any)["buttonList"].([]any)[0].(map[string]any)
		if toInt(bEntry["dailyCount"], -1) != 0 || toInt(bEntry["totalCount"], -1) != 7 {
			gs.mu.Unlock()
			t.Fatalf("unexpected gacha buttonList after day rollover: %#v", bEntry)
		}
		frag := res["TodayReceivedFragmentList"].([]any)[0].(map[string]any)
		if toInt(frag["DailyReceiveCount"], -1) != 0 || toInt(frag["TotalReceiveCount"], -1) != 9 {
			gs.mu.Unlock()
			t.Fatalf("unexpected TodayReceivedFragmentList after day rollover: %#v", frag)
		}
		bgs := res["board_game_state"].(map[string]any)
		if toInt(bgs["daily_rolled_count"], -1) != 0 || toInt(bgs["daily_dice_num"], -1) != 0 || toInt(bgs["total_rolled_count"], -1) != 20 {
			gs.mu.Unlock()
			t.Fatalf("unexpected board_game_state after day rollover: %#v", bgs)
		}
		if stockOf(dailyGoodsID) != 1 || stockOf(weeklyGoodsID) != 1 || stockOf(monthlyGoodsID) != 0 {
			gs.mu.Unlock()
			t.Fatalf("expected daily=1 weekly=1 monthly=0 after Mon rollover, got d=%d w=%d m=%d",
				stockOf(dailyGoodsID), stockOf(weeklyGoodsID), stockOf(monthlyGoodsID))
		}

		// 3. Roll over to next day Tuesday 2026-05-05 (day only, same week & month).
		for _, it := range res["shop_stock_info"].(map[string]any)["normal_goods"].([]any) {
			it.(map[string]any)["stock"] = 0
		}
		gs.rolloverPeriodicCountersLocked(time.Date(2026, 5, 5, 1, 0, 0, 0, offlineJST))
		if stockOf(dailyGoodsID) != 1 || stockOf(weeklyGoodsID) != 0 || stockOf(monthlyGoodsID) != 0 {
			gs.mu.Unlock()
			t.Fatalf("expected daily=1 weekly=0 monthly=0 after Tue rollover, got d=%d w=%d m=%d",
				stockOf(dailyGoodsID), stockOf(weeklyGoodsID), stockOf(monthlyGoodsID))
		}

		// 4. Roll over to next month 2026-06-01 (day + week + month).
		gs.rolloverPeriodicCountersLocked(time.Date(2026, 6, 1, 0, 1, 0, 0, offlineJST))
		if stockOf(dailyGoodsID) != 1 || stockOf(weeklyGoodsID) != 1 || stockOf(monthlyGoodsID) != 1 {
			gs.mu.Unlock()
			t.Fatalf("expected daily=1 weekly=1 monthly=1 after month rollover, got d=%d w=%d m=%d",
				stockOf(dailyGoodsID), stockOf(weeklyGoodsID), stockOf(monthlyGoodsID))
		}
		gs.mu.Unlock()

		// Verify load_user_data sets lastLoginTime matching JST format.
		udResp := doJSONReq(t, h, "POST", "/v1/user/load_user_data", map[string]any{})["result"].(map[string]any)
		ll := strField(udResp["UserData"].(map[string]any), "lastLoginTime")
		if _, err := time.ParseInLocation("2006-01-02 15:04:05", ll, offlineJST); err != nil {
			t.Fatalf("unexpected lastLoginTime format %q: %v", ll, err)
		}
	})

	t.Run("MissionLimitedNoDoubleClaim", func(t *testing.T) {
		newFreshSlot(t, "LimitedMissionTest")

		var targetMID string
		gs.mu.Lock()
		if mcat, ok := gs.Catalog["missions"].(map[string]any); ok {
			for mid, raw := range mcat {
				if mm, ok2 := raw.(map[string]any); ok2 && toInt(mm["type"], 0) == 1 && strField(mm, "reward_id") != "" {
					targetMID = mid
					break
				}
			}
		}
		res := gs.resultMapLocked()
		res["limited_mission_progress_list"] = []any{}
		gs.mu.Unlock()

		if targetMID == "" {
			t.Skip("no limited mission with reward_id found in catalog")
		}

		r1 := doJSONReq(t, h, "POST", "/v1/mission/receive_limited_reward", map[string]any{
			"mission_id_list": []string{targetMID},
		})["result"].(map[string]any)
		if items1, _ := r1["item_format_list"].([]any); len(items1) == 0 {
			t.Fatalf("expected first claim for %s to grant reward, got %#v", targetMID, r1)
		}

		gs.mu.RLock()
		foundReceived := false
		for _, it := range gs.resultMapReadLocked()["limited_mission_progress_list"].([]any) {
			if m, ok := it.(map[string]any); ok && strField(m, "mission_id") == targetMID && m["is_received"] == true {
				foundReceived = true
			}
		}
		gs.mu.RUnlock()
		if !foundReceived {
			t.Fatalf("expected limited_mission_progress_list to persist {mission_id:%s, is_received:true}", targetMID)
		}

		r2 := doJSONReq(t, h, "POST", "/v1/mission/receive_limited_reward", map[string]any{
			"mission_id_list": []string{targetMID},
		})["result"].(map[string]any)
		if items2, _ := r2["item_format_list"].([]any); len(items2) != 0 {
			t.Fatalf("expected second claim for %s to grant nothing, got %#v", targetMID, items2)
		}
	})

	t.Run("AmuletIndependentStatusMaps", func(t *testing.T) {
		newFreshSlot(t, "AmuletMapTest")
		gs.mu.Lock()
		res := gs.resultMapLocked()
		il := res["ItemList"].(map[string]any)
		il["amulet_list"] = []any{}
		gs.addAmuletInstanceLocked("Item_Amulet_SSR_0001", 2)
		arr := il["amulet_list"].([]any)
		if len(arr) != 2 {
			gs.mu.Unlock()
			t.Fatalf("expected 2 amulets, got %d", len(arr))
		}
		a0 := arr[0].(map[string]any)["status_list"].([]any)[0].(map[string]any)
		a1 := arr[1].(map[string]any)["status_list"].([]any)[0].(map[string]any)
		a0["Hp"] = 9999
		hp1 := toInt(a1["Hp"], 0)
		gs.mu.Unlock()
		if hp1 == 9999 {
			t.Fatalf("amulets share status_list map pointer; mutating a0 corrupted a1")
		}
	})

	t.Run("MemoryBookReleaseMemories", func(t *testing.T) {
		newFreshSlot(t, "MemoryBookTest")
		gs.mu.Lock()
		res := gs.resultMapLocked()
		res["memory_book"] = map[string]any{
			"memory_book_page_list": []any{},
			"memory_book_node_list": []any{
				map[string]any{"master_node_id": "Memory_Book_Class_1_PageType1_Node1", "level": 2},
			},
		}
		gs.setItemAmountLocked("Item_Currency_Gold", 0)
		gs.mu.Unlock()

		// 1. In normal mode without materials, release_memories MUST be rejected.
		errResp := doJSONReq(t, h, "POST", "/v1/memory_book/release_memories", map[string]any{
			"master_book_id":   "Memory_Book_Class_1",
			"master_page_type": 1,
		})
		if errResp["error"] == nil {
			t.Fatalf("expected error in normal mode with insufficient memory book materials, got %#v", errResp)
		}

		// 2. Grant exact required materials and gold, then verify upgrade & deduction.
		req1 := memoryBookNodeIDsForRequest(map[string]any{
			"master_book_id":   "Memory_Book_Class_1",
			"master_page_type": 1,
		})
		gs.mu.Lock()
		need1 := map[string]int{}
		for _, nid := range req1 {
			fromLv := 0
			if nid == "Memory_Book_Class_1_PageType1_Node1" {
				fromLv = 2
			}
			for k, v := range gs.memoryBookNodeCostMapLocked(nid, fromLv, 10) {
				need1[k] += v
			}
		}
		if len(need1) == 0 {
			gs.mu.Unlock()
			t.Fatalf("expected non-empty memory book cost map for Memory_Book_Class_1 page 1")
		}
		for k, v := range need1 {
			gs.setItemAmountLocked(k, v)
		}
		gs.mu.Unlock()

		resp := doJSONReq(t, h, "POST", "/v1/memory_book/release_memories", map[string]any{
			"master_book_id":   "Memory_Book_Class_1",
			"master_page_type": 1,
		})["result"].(map[string]any)
		mb := resp["memory_book"].(map[string]any)
		nodes := mb["memory_book_node_list"].([]any)
		got := map[string]int{}
		for _, it := range nodes {
			m := it.(map[string]any)
			got[strField(m, "master_node_id")] = toInt(m["level"], 0)
		}
		if len(got) != 6 {
			t.Fatalf("expected 6 nodes unlocked for Memory_Book_Class_1 page 1, got %#v", got)
		}
		if got["Memory_Book_Class_1_PageType1_Node1"] != 10 || got["Memory_Book_Class_1_PageType1_Node6"] != 10 {
			t.Fatalf("expected existing and newly created nodes at level 10, got %#v", got)
		}
		gs.mu.RLock()
		for k, v := range need1 {
			if rem := gs.itemAmountLocked(k); rem != 0 {
				gs.mu.RUnlock()
				t.Fatalf("expected %s deducted from %d to 0, got %d", k, v, rem)
			}
		}
		gs.mu.RUnlock()

		// 3. Repeat for master_book_type=4: grant required costs and verify deduction.
		req2 := memoryBookNodeIDsForRequest(map[string]any{"master_book_type": 4})
		gs.mu.Lock()
		need2 := map[string]int{}
		for _, nid := range req2 {
			for k, v := range gs.memoryBookNodeCostMapLocked(nid, 0, 10) {
				need2[k] += v
			}
		}
		for k, v := range need2 {
			gs.setItemAmountLocked(k, v)
		}
		gs.mu.Unlock()

		resp2 := doJSONReq(t, h, "POST", "/v1/memory_book/release_memories", map[string]any{
			"master_book_type": 4,
		})["result"].(map[string]any)
		nodes2 := resp2["memory_book"].(map[string]any)["memory_book_node_list"].([]any)
		foundAttr := false
		for _, it := range nodes2 {
			if strField(it.(map[string]any), "master_node_id") == "Memory_Book_Class_Attribute_1_PageType1_Node1" {
				foundAttr = true
			}
		}
		if !foundAttr {
			t.Fatalf("expected master_book_type=4 to unlock Memory_Book_Class_Attribute_1_PageType1_Node1")
		}
		gs.mu.RLock()
		for k, v := range need2 {
			if rem := gs.itemAmountLocked(k); rem != 0 {
				gs.mu.RUnlock()
				t.Fatalf("expected %s deducted from %d to 0 for master_book_type=4, got %d", k, v, rem)
			}
		}
		gs.mu.RUnlock()
	})

	t.Run("BaggageEnhanceNormalEconomy", func(t *testing.T) {
		newFreshSlot(t, "BaggageEconTest")

		gs.mu.Lock()
		gs.addEquipmentInstanceLocked("Item_Equipment_R_01", 1)
		res := gs.resultMapLocked()
		eqs := res["ItemList"].(map[string]any)["EquipmentList"].([]any)
		eqID := toInt64(eqs[len(eqs)-1].(map[string]any)["Id"], 0)
		eqs[len(eqs)-1].(map[string]any)["CurrentLevel"] = 1
		eqs[len(eqs)-1].(map[string]any)["CurrentExp"] = 0
		eqs[len(eqs)-1].(map[string]any)["MaxExp"] = 50000
		gs.setItemAmountLocked("Item_Material_Equipment_Exp_SR", 5)
		gs.setItemAmountLocked("Item_Currency_Gold", 100000)
		gs.mu.Unlock()

		resp := doJSONReq(t, h, "POST", "/v1/baggage/enhanceEquipmentByItem", map[string]any{
			"targetEquipmentUserId": eqID,
			"enhanceItemSettingList": []any{
				map[string]any{"item_master_id": "Item_Material_Equipment_Exp_SR", "item_count": 2},
			},
		})
		te := resp["result"].(map[string]any)["targetEquipment"].(map[string]any)
		if toInt(te["CurrentExp"], 0) != 960 {
			t.Fatalf("expected CurrentExp=960 (2*480), got %v", te["CurrentExp"])
		}
		if toInt(te["CurrentLevel"], 1) <= 1 {
			t.Fatalf("expected CurrentLevel > 1 after 960 exp, got %v", te["CurrentLevel"])
		}
		gs.mu.RLock()
		matRem := gs.itemAmountLocked("Item_Material_Equipment_Exp_SR")
		goldRem := gs.itemAmountLocked("Item_Currency_Gold")
		gs.mu.RUnlock()
		if matRem != 3 || goldRem != 80800 {
			t.Fatalf("expected matRem=3 goldRem=80800, got mat=%d gold=%d", matRem, goldRem)
		}

		errResp := doJSONReq(t, h, "POST", "/v1/baggage/enhanceEquipmentByItem", map[string]any{
			"targetEquipmentUserId": eqID,
			"enhanceItemSettingList": []any{
				map[string]any{"item_master_id": "Item_Material_Equipment_Exp_SR", "item_count": 99},
			},
		})
		if errResp["error"] == nil {
			t.Fatalf("expected error on insufficient material, got %#v", errResp)
		}
		gs.mu.RLock()
		if gs.itemAmountLocked("Item_Material_Equipment_Exp_SR") != 3 {
			gs.mu.RUnlock()
			t.Fatalf("material should not be deducted on error")
		}
		gs.mu.RUnlock()

		// Verify IL2CPP EnhanceEquipmentByItemApi camelCase payload ({itemMasterId, itemCount}).
		respCamel := doJSONReq(t, h, "POST", "/v1/baggage/enhanceEquipmentByItem", map[string]any{
			"targetEquipmentUserId": eqID,
			"enhanceItemSettingList": []any{
				map[string]any{"itemMasterId": "Item_Material_Equipment_Exp_SR", "itemCount": 1},
			},
		})
		teCamel := respCamel["result"].(map[string]any)["targetEquipment"].(map[string]any)
		if toInt(teCamel["CurrentExp"], 0) != 1440 {
			t.Fatalf("expected CurrentExp=1440 after camelCase enhanceItemSettingList (+480), got %v", teCamel["CurrentExp"])
		}
		gs.mu.RLock()
		matCamel := gs.itemAmountLocked("Item_Material_Equipment_Exp_SR")
		goldCamel := gs.itemAmountLocked("Item_Currency_Gold")
		gs.mu.RUnlock()
		if matCamel != 2 || goldCamel != 71200 {
			t.Fatalf("expected mat=2 gold=71200 after camelCase enhance, got mat=%d gold=%d", matCamel, goldCamel)
		}

		// Verify IL2CPP EnhanceEquipmentBulkApi payload (enhance_item_list: [{master_id, amount}]).
		respBulk := doJSONReq(t, h, "POST", "/v1/baggage/enhance_equipment_bulk", map[string]any{
			"target_equipment_user_id": eqID,
			"enhance_item_list": []any{
				map[string]any{"master_id": "Item_Material_Equipment_Exp_SR", "amount": 1},
			},
		})
		teBulk := respBulk["result"].(map[string]any)["target_equipment"].(map[string]any)
		if toInt(teBulk["CurrentExp"], 0) != 1920 {
			t.Fatalf("expected CurrentExp=1920 after enhance_item_list (+480), got %v", teBulk["CurrentExp"])
		}
		gs.mu.RLock()
		matBulk := gs.itemAmountLocked("Item_Material_Equipment_Exp_SR")
		goldBulk := gs.itemAmountLocked("Item_Currency_Gold")
		gs.mu.RUnlock()
		if matBulk != 1 || goldBulk != 61600 {
			t.Fatalf("expected mat=1 gold=61600 after bulk enhance, got mat=%d gold=%d", matBulk, goldBulk)
		}
	})

	t.Run("SelectTicketUse", func(t *testing.T) {
		newFreshSlot(t, "SelectTicketTest")

		gs.mu.Lock()
		gs.setItemAmountLocked("Item_Ticket_Select_Test", 2)
		il := gs.resultMapLocked()["ItemList"].(map[string]any)
		eqBefore := len(il["EquipmentList"].([]any))
		amBefore := len(il["amulet_list"].([]any))
		gs.mu.Unlock()

		doJSONReq(t, h, "POST", "/v1/select_ticket/use", map[string]any{
			"select_ticket": map[string]any{"sheet_type": 1, "master_id": "Item_Ticket_Select_Test", "amount": 1},
			"target_item":   map[string]any{"sheet_type": 1, "master_id": "Item_Equipment_R_01", "amount": 1},
		})
		doJSONReq(t, h, "POST", "/v1/select_ticket/use", map[string]any{
			"selectTicket": map[string]any{"sheet_type": 1, "master_id": "Item_Ticket_Select_Test", "amount": 1},
			"targetItem":   map[string]any{"sheet_type": 1, "master_id": "Item_Amulet_R_0001", "amount": 1},
		})

		gs.mu.RLock()
		tRem := gs.itemAmountLocked("Item_Ticket_Select_Test")
		eqAfter := len(gs.resultMapReadLocked()["ItemList"].(map[string]any)["EquipmentList"].([]any))
		amAfter := len(gs.resultMapReadLocked()["ItemList"].(map[string]any)["amulet_list"].([]any))
		gs.mu.RUnlock()
		if tRem != 0 || eqAfter != eqBefore+1 || amAfter != amBefore+1 {
			t.Fatalf("expected ticket=0 eq=+1 am=+1, got ticket=%d eq=%d->%d am=%d->%d", tRem, eqBefore, eqAfter, amBefore, amAfter)
		}

		errResp := doJSONReq(t, h, "POST", "/v1/select_ticket/use", map[string]any{
			"select_ticket": map[string]any{"sheet_type": 1, "master_id": "Item_Ticket_Select_Test", "amount": 1},
			"target_item":   map[string]any{"sheet_type": 1, "master_id": "Item_Equipment_R_01", "amount": 1},
		})
		if errResp["error"] == nil {
			t.Fatalf("expected error when ticket exhausted, got %#v", errResp)
		}
	})
}

func TestUnlockContentListTutorialFirst(t *testing.T) {
	gs := newTestGameState(t, t.TempDir())
	h := gs.NewHandler()

	doJSONReq(t, h, "POST", "/console/api/slots/create", map[string]any{
		"name":   "UnlockOrderTest",
		"mode":   "fresh",
		"switch": true,
	})

	gs.mu.Lock()
	res := gs.resultMapLocked()
	// Seed pending unlocks with non-tutorial entries before a Content_* tutorial entry:
	// No=1 (050 WorldMap01), No=5 (300 Main TrainingBoard), No=11 (500 CharaQuest),
	// followed by No=13 (203 Content_Invasion) and No=14 (303 Content_Enchant_World).
	res["unlock_content_list"] = []any{1, 5, 11, 13, 14}
	// Clear Main_004_03_m (Ch 7-1) so newly unlocks No=4 (206 Content_SubQuest) along with non-tutorial items.
	// Also clear Main_001_01_m? Already No=1 is in pending, keep only unread check clean.
	res["contents_release_read_list"] = []any{}
	gs.recordQuestClearLocked("Main_004_03_m", 1)
	newly := gs.evaluateUnlockContentsLocked()
	pending, _ := res["unlock_content_list"].([]any)
	noToUnlock, _ := gs.releaseContentRuleMapsLocked()
	gs.mu.Unlock()

	if len(pending) < 5 {
		t.Fatalf("expected at least 5 pending unlocks, got %#v", pending)
	}
	firstPendingNo := toInt(pending[0], 0)
	firstPendingUC := noToUnlock[firstPendingNo]
	if !contentTutorialUnlockTypes[firstPendingUC] {
		t.Fatalf("expected pending[0] to have a Content_* tutorial, got No=%d (unlock=%d) in %#v", firstPendingNo, firstPendingUC, pending)
	}
	// Verify stable partition: all tutorial unlocks come before all non-tutorial unlocks,
	// and relative order within each group is preserved (e.g. 13 before 14, 1 before 5 before 11).
	seenNonTut := false
	pos := map[int]int{}
	for i, v := range pending {
		no := toInt(v, 0)
		pos[no] = i
		uc := noToUnlock[no]
		if contentTutorialUnlockTypes[uc] {
			if seenNonTut {
				t.Fatalf("tutorial unlock No=%d (unlock=%d) appeared after non-tutorial item in %#v", no, uc, pending)
			}
		} else {
			seenNonTut = true
		}
	}
	if !(pos[13] < pos[14] && pos[1] < pos[5] && pos[5] < pos[11]) {
		t.Fatalf("relative order not preserved within groups: %#v", pending)
	}
	if len(newly) > 0 && !contentTutorialUnlockTypes[noToUnlock[newly[0]]] {
		t.Fatalf("expected newly[0] to have a Content_* tutorial, got No=%d (unlock=%d) in %#v", newly[0], noToUnlock[newly[0]], newly)
	}
}
