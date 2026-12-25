package offlinecore

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func (gs *GameState) findEquipmentLocked(id int64) (map[string]any, int) {
	if id <= 0 {
		return nil, -1
	}
	res := gs.resultMapLocked()
	if il, ok := res["ItemList"].(map[string]any); ok {
		if arr, ok := il["EquipmentList"].([]any); ok {
			for i, it := range arr {
				if em, ok := it.(map[string]any); ok && toInt64(em["Id"], -1) == id {
					return em, i
				}
			}
		}
	}
	return nil, -1
}

func (gs *GameState) removeEquipmentsLocked(ids map[int64]bool) []int64 {
	removed := []int64{}
	if len(ids) == 0 {
		return removed
	}
	res := gs.resultMapLocked()
	il, ok := res["ItemList"].(map[string]any)
	if !ok || il == nil {
		return removed
	}
	arr, _ := il["EquipmentList"].([]any)
	kept := make([]any, 0, len(arr))
	for _, it := range arr {
		if em, ok := it.(map[string]any); ok {
			eid := toInt64(em["Id"], -1)
			if ids[eid] {
				removed = append(removed, eid)
				continue
			}
		}
		kept = append(kept, it)
	}
	il["EquipmentList"] = kept
	return removed
}

func (gs *GameState) findAmuletLocked(id int64) (map[string]any, int) {
	if id <= 0 {
		return nil, -1
	}
	res := gs.resultMapLocked()
	if il, ok := res["ItemList"].(map[string]any); ok {
		if arr, ok := il["amulet_list"].([]any); ok {
			for i, it := range arr {
				if am, ok := it.(map[string]any); ok && toInt64(am["id"], -1) == id {
					return am, i
				}
			}
		}
	}
	return nil, -1
}

func (gs *GameState) removeAmuletsLocked(ids map[int64]bool) []int64 {
	removed := []int64{}
	if len(ids) == 0 {
		return removed
	}
	res := gs.resultMapLocked()
	il, ok := res["ItemList"].(map[string]any)
	if !ok || il == nil {
		return removed
	}
	arr, _ := il["amulet_list"].([]any)
	kept := make([]any, 0, len(arr))
	for _, it := range arr {
		if am, ok := it.(map[string]any); ok {
			aid := toInt64(am["id"], -1)
			if ids[aid] {
				removed = append(removed, aid)
				continue
			}
		}
		kept = append(kept, it)
	}
	il["amulet_list"] = kept
	return removed
}

func (gs *GameState) ownerMainOfEquipLocked(em map[string]any) any {
	if em == nil {
		return map[string]any{}
	}
	if oid := strField(em, "OwnerCharacterId"); oid != "" {
		if mc := gs.findMainCharLocked(oid); mc != nil {
			gs.recalcCharStatusLocked(mc, false)
			return mc
		}
	}
	return map[string]any{}
}

func (gs *GameState) ownersOfAmuletLocked(am map[string]any) (any, any) {
	var mainOut any = map[string]any{}
	var suppOut any = map[string]any{}
	if am == nil {
		return mainOut, suppOut
	}
	if oid := strField(am, "owner_character_id"); oid != "" {
		if sc := gs.findSupportCharLocked(oid); sc != nil {
			gs.recalcCharStatusLocked(sc, true)
			suppOut = sc
			if mid := strField(sc, "LinkedCharacterId"); mid != "" {
				if mc := gs.findMainCharLocked(mid); mc != nil {
					gs.recalcCharStatusLocked(mc, false)
					mainOut = mc
				}
			}
		}
	}
	return mainOut, suppOut
}

func defaultEmptyEquipmentObj() map[string]any {
	return map[string]any{
		"Id":                     0,
		"MasterEquipmentId":      "",
		"MaxLevel":               50,
		"CurrentLevel":           1,
		"MaxExp":                 50000,
		"CurrentExp":             0,
		"MaxBreakLimitCount":     5,
		"break_limit":            0,
		"OwnerCharacterCategory": 0,
		"OwnerCharacterId":       nil,
		"currentEnchantId":       nil,
		"previewEnchantId":       nil,
		"HasLocked":              false,
		"DateOfAcquisition":      0,
		"statusList":             []any{},
		"enchantList":            []any{},
	}
}

func defaultEmptyAmuletObj() map[string]any {
	return map[string]any{
		"id":                       0,
		"master_amulet_id":         "",
		"max_level":                50,
		"current_level":            1,
		"max_exp":                  50000,
		"current_exp":              0,
		"max_break_limit_count":    5,
		"break_limit":              0,
		"owner_character_category": 0,
		"owner_character_id":       nil,
		"has_locked":               false,
		"date_of_acquisition":      0,
		"status_list":              []any{},
	}
}

// enhanceMaterialExpGold returns (expPerItem, goldPerItem) from JP 5.1.0 Item/MaterialList.csv.
func enhanceMaterialExpGold(itemID string) (int, int) {
	switch itemID {
	case "Item_Material_Equipment_Exp_SSR", "Item_Material_Equipment_Exp_Abyss_SSR":
		return 2000, 40000
	case "Item_Material_Equipment_Exp_SR", "Item_Material_Equipment_Exp_Abyss_SR":
		return 480, 9600
	case "Item_Material_Equipment_Exp_R", "Item_Material_Equipment_Exp_Abyss_R":
		return 120, 2400
	case "Item_Material_Equipment_Exp_N", "Item_Material_Equipment_Exp_Abyss_N":
		return 30, 600
	case "Item_Material_Amulet_Exp_SSR":
		return 2000, 40000
	case "Item_Material_Amulet_Exp_SR":
		return 480, 9600
	case "Item_Material_Amulet_Exp_R":
		return 120, 2400
	case "Item_Material_Amulet_Exp_N":
		return 30, 600
	default:
		if strings.Contains(itemID, "_SSR") {
			return 2000, 0
		}
		if strings.Contains(itemID, "_SR") {
			return 480, 0
		}
		if strings.Contains(itemID, "_R") {
			return 120, 0
		}
		return 30, 0
	}
}

type enhanceMatEntry struct {
	ItemID string
	Count  int
}

func parseEnhanceItemSettingList(raw any) []enhanceMatEntry {
	arr, ok := raw.([]any)
	if !ok {
		return nil
	}
	out := make([]enhanceMatEntry, 0, len(arr))
	for _, it := range arr {
		m, ok2 := it.(map[string]any)
		if !ok2 {
			continue
		}
		iid := strField(m, "item_master_id", "itemMasterId", "master_id", "itemId")
		cnt := intField(m, 0, "item_count", "itemCount", "amount", "count")
		if iid != "" && cnt > 0 {
			out = append(out, enhanceMatEntry{ItemID: iid, Count: cnt})
		}
	}
	return out
}

func (gs *GameState) levelFromTotalExpLocked(curveKey string, totalExp, maxLv int) int {
	if maxLv < 1 {
		maxLv = 1
	}
	curveMap, _ := gs.Catalog[curveKey].(map[string]any)
	if curveMap == nil {
		return 1
	}
	var bestCurve []any
	for _, k := range []string{"4", "3", "2", "1"} {
		if arr, ok := curveMap[k].([]any); ok && len(arr) > 0 {
			bestCurve = arr
			break
		}
	}
	if len(bestCurve) == 0 {
		return 1
	}
	lv := 1
	for i := 0; i < len(bestCurve) && i+1 <= maxLv; i++ {
		if totalExp >= toInt(bestCurve[i], 0) {
			lv = i + 1
		} else {
			break
		}
	}
	if lv > maxLv {
		lv = maxLv
	}
	return lv
}

// applyEnhanceMaterialsLocked consumes enhancement materials in normal economy mode and updates EXP/level.
// In infinite mode it preserves the legacy level bump without consuming items.
// Returns (ok, errMsg).
func (gs *GameState) applyEnhanceMaterialsLocked(target map[string]any, body map[string]any, isAmulet bool, infiniteLevelDelta int) (bool, string) {
	lvKey, maxLvKey, expKey, maxExpKey, curveKey := "CurrentLevel", "MaxLevel", "CurrentExp", "MaxExp", "equip_lv_exp"
	if isAmulet {
		lvKey, maxLvKey, expKey, maxExpKey, curveKey = "current_level", "max_level", "current_exp", "max_exp", "amulet_lv_exp"
	}
	maxLv := toInt(target[maxLvKey], 50)
	if maxLv < 1 {
		maxLv = 50
	}
	mats := parseEnhanceItemSettingList(body["enhanceItemSettingList"])
	if len(mats) == 0 {
		mats = parseEnhanceItemSettingList(body["enhance_item_setting_list"])
	}
	if len(mats) == 0 {
		mats = parseEnhanceItemSettingList(body["enhance_item_list"])
	}

	if !gs.isFreshModeLocked() {
		if maxLv < 50 {
			maxLv = 50
		}
		cur := toInt(target[lvKey], 1) + infiniteLevelDelta
		if cur > maxLv {
			cur = maxLv
		}
		target[lvKey] = cur
		return true, ""
	}

	if len(mats) == 0 {
		return true, ""
	}
	// Validate balances first so partial deductions never happen.
	needItems := map[string]int{}
	totalExp := 0
	totalGold := 0
	for _, e := range mats {
		needItems[e.ItemID] += e.Count
		expUnit, goldUnit := enhanceMaterialExpGold(e.ItemID)
		totalExp += expUnit * e.Count
		totalGold += goldUnit * e.Count
	}
	for iid, cnt := range needItems {
		if gs.itemAmountLocked(iid) < cnt {
			return false, "insufficient material: " + iid
		}
	}
	if totalGold > 0 && gs.itemAmountLocked("Item_Currency_Gold") < totalGold {
		return false, "insufficient currency: Item_Currency_Gold"
	}
	for iid, cnt := range needItems {
		gs.consumeItemLocked(iid, cnt)
	}
	if totalGold > 0 {
		gs.consumeItemLocked("Item_Currency_Gold", totalGold)
	}
	newExp := toInt(target[expKey], 0) + totalExp
	if maxExp := toInt(target[maxExpKey], 0); maxExp > 0 && newExp > maxExp {
		newExp = maxExp
	}
	target[expKey] = newExp
	newLv := gs.levelFromTotalExpLocked(curveKey, newExp, maxLv)
	if newLv > toInt(target[lvKey], 1) {
		target[lvKey] = newLv
	}
	return true, ""
}

// memoryBookNodeIDsForRequest resolves official JP 5.1.0 MemoryBookNode.csv node IDs
// for memory_book/release_memories requests so missing nodes can be created cleanly.
func memoryBookNodeIDsForRequest(body map[string]any) []string {
	if explicit := strSliceFromAny(body["master_node_id_list"]); len(explicit) > 0 {
		return explicit
	}
	bookPages := func(bookID string, pages []int) []string {
		out := make([]string, 0, len(pages)*6)
		for _, pt := range pages {
			for n := 1; n <= 6; n++ {
				out = append(out, fmt.Sprintf("%s_PageType%d_Node%d", bookID, pt, n))
			}
		}
		return out
	}
	if bookID := strField(body, "master_book_id", "book_id"); bookID != "" {
		pt := intField(body, 0, "master_page_type", "page_type")
		if pt > 0 {
			if bookID == "Memory_Book_Class_Attribute_1" && pt >= 5 && pt <= 8 {
				pt -= 4
			}
			return bookPages(bookID, []int{pt})
		}
		switch {
		case strings.HasPrefix(bookID, "Memory_Book_Class_"):
			return bookPages(bookID, []int{1, 2, 3, 4})
		case strings.HasPrefix(bookID, "Memory_Book_Symbol_"), strings.HasPrefix(bookID, "Memory_Book_Supporttype_"):
			return bookPages(bookID, []int{1, 2, 3})
		}
		return nil
	}
	switch intField(body, 0, "master_book_type", "book_type") {
	case 1:
		return append(bookPages("Memory_Book_Class_1", []int{1, 2, 3, 4}), bookPages("Memory_Book_Class_2", []int{1, 2, 3, 4})...)
	case 2:
		return append(bookPages("Memory_Book_Symbol_1", []int{1, 2, 3}), bookPages("Memory_Book_Symbol_2", []int{1, 2, 3})...)
	case 3:
		return append(bookPages("Memory_Book_Supporttype_1", []int{1, 2, 3}), bookPages("Memory_Book_Supporttype_2", []int{1, 2, 3})...)
	case 4:
		return bookPages("Memory_Book_Class_Attribute_1", []int{1, 2, 3, 4})
	}
	return nil
}

// handleBaggageV2 implements all 16 baggage/* endpoints with exact JP 5.1.0 IL2CPP contracts.
func (gs *GameState) handleBaggageV2(w http.ResponseWriter, r *http.Request, p string) {
	body := readJSONBody(r)
	gs.mu.Lock()
	res := gs.resultMapLocked()

	switch p {
	case "baggage/enhanceEquipmentByItem":
		eqID := toInt64(body["targetEquipmentUserId"], toInt64(body["target_equipment_user_id"], toInt64(body["id"], 0)))
		em, _ := gs.findEquipmentLocked(eqID)
		var targetEq any = defaultEmptyEquipmentObj()
		if em != nil {
			if ok, errMsg := gs.applyEnhanceMaterialsLocked(em, body, false, 5); !ok {
				gs.mu.Unlock()
				writeGameAPIError(w, 400, errMsg)
				gs.addLog(r.Method, "/v1/"+p, 200)
				return
			}
			targetEq = em
		}
		mainOut := gs.ownerMainOfEquipLocked(em)
		_ = gs.saveUserDataLocked()
		itemsObj := gs.buildTemporaryItemLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"main_character":                mainOut,
			"items":                         itemsObj,
			"targetEquipment":               targetEq,
			"MissionProgressList":           []any{},
			"limited_mission_progress_list": []any{},
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "baggage/enhance_equipment_bulk":
		eqID := toInt64(body["target_equipment_user_id"], toInt64(body["targetEquipmentUserId"], toInt64(body["id"], 0)))
		em, _ := gs.findEquipmentLocked(eqID)
		blConsumed := int64SliceFromAny(body["breaklimit_equipment_user_id_list"])
		altMats := strSliceFromAny(body["breaklimit_alternative_material_id_list"])
		if em != nil {
			if ok, errMsg := gs.applyEnhanceMaterialsLocked(em, body, false, 10); !ok {
				gs.mu.Unlock()
				writeGameAPIError(w, 400, errMsg)
				gs.addLog(r.Method, "/v1/"+p, 200)
				return
			}
		}
		rmSet := map[int64]bool{}
		for _, rid := range blConsumed {
			if rid > 0 && rid != eqID {
				rmSet[rid] = true
			}
		}
		removed := gs.removeEquipmentsLocked(rmSet)
		var targetEq any = defaultEmptyEquipmentObj()
		if em != nil {
			if addBL := len(removed) + len(altMats); addBL > 0 {
				bl := toInt(em["break_limit"], 0) + addBL
				if bl > 5 {
					bl = 5
				}
				em["break_limit"] = bl
				em["MaxLevel"] = 50
			}
			targetEq = em
		}
		mainOut := gs.ownerMainOfEquipLocked(em)
		_ = gs.saveUserDataLocked()
		itemsObj := gs.buildTemporaryItemLocked()
		presets := sanitizePresetList(res["preset_list"])
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"main_character":                 mainOut,
			"target_equipment":               targetEq,
			"items":                          itemsObj,
			"removed_equipment_user_id_list": removed,
			"mission_progress_list":          []any{},
			"preset_list":                    presets,
			"limited_mission_progress_list":  []any{},
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "baggage/breakLimitEquipment":
		eqID := toInt64(body["targetEquipmentUserId"], toInt64(body["target_equipment_user_id"], 0))
		consumeID := toInt64(body["consumeEquipmentUserId"], 0)
		em, _ := gs.findEquipmentLocked(eqID)
		var removedID int64
		if consumeID > 0 && consumeID != eqID {
			if rm := gs.removeEquipmentsLocked(map[int64]bool{consumeID: true}); len(rm) > 0 {
				removedID = rm[0]
			}
		}
		var targetEq any = defaultEmptyEquipmentObj()
		if em != nil {
			bl := toInt(em["break_limit"], 0) + 1
			if bl > 5 {
				bl = 5
			}
			em["break_limit"] = bl
			em["MaxLevel"] = 50
			targetEq = em
		}
		mainOut := gs.ownerMainOfEquipLocked(em)
		_ = gs.saveUserDataLocked()
		itemsObj := gs.buildTemporaryItemLocked()
		presets := sanitizePresetList(res["preset_list"])
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"main_character":                mainOut,
			"items":                         itemsObj,
			"targetEquipment":               targetEq,
			"removedEquipmentUserId":        removedID,
			"MissionProgressList":           []any{},
			"preset_list":                   presets,
			"limited_mission_progress_list": []any{},
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "baggage/enchantEquipmentStart":
		eqID := toInt64(body["targetEquipmentUserId"], toInt64(body["target_equipment_user_id"], 0))
		em, _ := gs.findEquipmentLocked(eqID)
		var targetEq any = defaultEmptyEquipmentObj()
		if em != nil {
			enchID := strField(body, "enchantItemMasterId", "enchantId", "master_enchant_id")
			if enchID == "" {
				enchID = "Enchant_04"
			}
			em["previewEnchantId"] = enchID
			if _, ok := em["enchantList"].([]any); !ok {
				em["enchantList"] = []any{}
			}
			targetEq = em
		}
		_ = gs.saveUserDataLocked()
		pa := gs.buildPlayerAllAssetLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"player_all_asset":              pa,
			"targetEquipment":               targetEq,
			"MissionProgressList":           []any{},
			"limited_mission_progress_list": []any{},
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "baggage/enchantEquipmentFix":
		eqID := toInt64(body["targetEquipmentUserId"], toInt64(body["target_equipment_user_id"], 0))
		em, _ := gs.findEquipmentLocked(eqID)
		var targetEq any = defaultEmptyEquipmentObj()
		if em != nil {
			if prev, ok := em["previewEnchantId"].(string); ok && prev != "" {
				em["currentEnchantId"] = prev
			}
			em["previewEnchantId"] = nil
			targetEq = em
		}
		mainOut := gs.ownerMainOfEquipLocked(em)
		_ = gs.saveUserDataLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"main_character":                mainOut,
			"targetEquipment":               targetEq,
			"MissionProgressList":           []any{},
			"limited_mission_progress_list": []any{},
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "baggage/enchant_equipment_start_bulk":
		eqID := toInt64(body["target_equipment_user_id"], toInt64(body["targetEquipmentUserId"], 0))
		em, _ := gs.findEquipmentLocked(eqID)
		var targetEq any = defaultEmptyEquipmentObj()
		if em != nil {
			enchID := strField(body, "enchant_item_master_id", "enchantItemMasterId")
			if enchID == "" {
				enchID = "Enchant_04"
			}
			em["previewEnchantId"] = enchID
			if _, ok := em["enchantList"].([]any); !ok {
				em["enchantList"] = []any{}
			}
			targetEq = em
		}
		_ = gs.saveUserDataLocked()
		pa := gs.buildPlayerAllAssetLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"cost_items":                    []any{},
			"player_all_asset":              pa,
			"targetEquipment":               targetEq,
			"MissionProgressList":           []any{},
			"as_requested":                  true,
			"limited_mission_progress_list": []any{},
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "baggage/enhance_amulet_by_item":
		amID := toInt64(body["target_amulet_user_id"], toInt64(body["targetAmuletUserId"], 0))
		am, _ := gs.findAmuletLocked(amID)
		var targetAm any = defaultEmptyAmuletObj()
		if am != nil {
			if ok, errMsg := gs.applyEnhanceMaterialsLocked(am, body, true, 5); !ok {
				gs.mu.Unlock()
				writeGameAPIError(w, 400, errMsg)
				gs.addLog(r.Method, "/v1/"+p, 200)
				return
			}
			targetAm = am
		}
		mainOut, suppOut := gs.ownersOfAmuletLocked(am)
		_ = gs.saveUserDataLocked()
		itemsObj := gs.buildTemporaryItemLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"main_character":    mainOut,
			"support_character": suppOut,
			"target_amulet":     targetAm,
			"items":             itemsObj,
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "baggage/enhance_amulet_bulk":
		amID := toInt64(body["target_amulet_user_id"], toInt64(body["targetAmuletUserId"], 0))
		am, _ := gs.findAmuletLocked(amID)
		altMats := strSliceFromAny(body["breaklimit_alternative_material_id_list"])
		var targetAm any = defaultEmptyAmuletObj()
		if am != nil {
			if ok, errMsg := gs.applyEnhanceMaterialsLocked(am, body, true, 10); !ok {
				gs.mu.Unlock()
				writeGameAPIError(w, 400, errMsg)
				gs.addLog(r.Method, "/v1/"+p, 200)
				return
			}
			if len(altMats) > 0 {
				bl := toInt(am["break_limit"], 0) + len(altMats)
				if bl > 5 {
					bl = 5
				}
				am["break_limit"] = bl
				am["max_level"] = 50
			}
			targetAm = am
		}
		mainOut, suppOut := gs.ownersOfAmuletLocked(am)
		_ = gs.saveUserDataLocked()
		itemsObj := gs.buildTemporaryItemLocked()
		presets := sanitizePresetList(res["preset_list"])
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"main_character":                mainOut,
			"support_character":             suppOut,
			"target_amulet":                 targetAm,
			"items":                         itemsObj,
			"mission_progress_list":         []any{},
			"preset_list":                   presets,
			"limited_mission_progress_list": []any{},
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "baggage/break_limit_amulet":
		amID := toInt64(body["target_amulet_user_id"], toInt64(body["targetAmuletUserId"], 0))
		consumeID := toInt64(body["consume_amulet_user_id"], 0)
		am, _ := gs.findAmuletLocked(amID)
		var removedID int64
		if consumeID > 0 && consumeID != amID {
			if rm := gs.removeAmuletsLocked(map[int64]bool{consumeID: true}); len(rm) > 0 {
				removedID = rm[0]
			}
		}
		var targetAm any = defaultEmptyAmuletObj()
		if am != nil {
			bl := toInt(am["break_limit"], 0) + 1
			if bl > 5 {
				bl = 5
			}
			am["break_limit"] = bl
			am["max_level"] = 50
			targetAm = am
		}
		_, suppOut := gs.ownersOfAmuletLocked(am)
		_ = gs.saveUserDataLocked()
		itemsObj := gs.buildTemporaryItemLocked()
		presets := sanitizePresetList(res["preset_list"])
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"support_character":             suppOut,
			"target_amulet":                 targetAm,
			"removed_amulet_user_id":        removedID,
			"items":                         itemsObj,
			"preset_list":                   presets,
			"mission_progress_list":         []any{},
			"limited_mission_progress_list": []any{},
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "baggage/synthesis_amulet":
		amID := toInt64(body["target_amulet_user_id"], toInt64(body["targetAmuletUserId"], 0))
		consumeID := toInt64(body["consume_amulet_user_id"], 0)
		am, _ := gs.findAmuletLocked(amID)
		var removedID int64
		if consumeID > 0 && consumeID != amID {
			if rm := gs.removeAmuletsLocked(map[int64]bool{consumeID: true}); len(rm) > 0 {
				removedID = rm[0]
			}
		}
		var targetAm any = defaultEmptyAmuletObj()
		if am != nil {
			targetAm = am
		}
		mainOut, suppOut := gs.ownersOfAmuletLocked(am)
		_ = gs.saveUserDataLocked()
		pa := gs.buildPlayerAllAssetLocked()
		presets := sanitizePresetList(res["preset_list"])
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"main_character":         mainOut,
			"support_character":      suppOut,
			"target_amulet":          targetAm,
			"removed_amulet_user_id": removedID,
			"player_all_asset":       pa,
			"preset_list":            presets,
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "baggage/lock":
		// Shared by LockApi (equipmentIdList + amulet_id_list) & LockEquipApi (equipmentIdList)
		eqIDs := int64SliceFromAny(body["equipmentIdList"])
		amIDs := int64SliceFromAny(body["amulet_id_list"])
		eqSet := map[int64]bool{}
		for _, id := range eqIDs {
			eqSet[id] = true
		}
		amSet := map[int64]bool{}
		for _, id := range amIDs {
			amSet[id] = true
		}
		updatedEqs := []any{}
		updatedAms := []any{}
		if il, ok := res["ItemList"].(map[string]any); ok {
			if arr, ok := il["EquipmentList"].([]any); ok {
				for _, it := range arr {
					if em, ok := it.(map[string]any); ok && eqSet[toInt64(em["Id"], -1)] {
						cur, _ := em["HasLocked"].(bool)
						em["HasLocked"] = !cur
						updatedEqs = append(updatedEqs, em)
					}
				}
			}
			if arr, ok := il["amulet_list"].([]any); ok {
				for _, it := range arr {
					if am, ok := it.(map[string]any); ok && amSet[toInt64(am["id"], -1)] {
						cur, _ := am["has_locked"].(bool)
						am["has_locked"] = !cur
						updatedAms = append(updatedAms, am)
					}
				}
			}
		}
		_ = gs.saveUserDataLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"equipmentList": updatedEqs,
			"amulet_list":   updatedAms,
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "baggage/lock_item":
		itemIDs := strSliceFromAny(body["item_id_list"])
		idSet := map[string]bool{}
		for _, s := range itemIDs {
			idSet[s] = true
		}
		updatedItems := []any{}
		if il, ok := res["ItemList"].(map[string]any); ok {
			if arr, ok := il["AllItemList"].([]any); ok {
				for _, it := range arr {
					if im, ok := it.(map[string]any); ok {
						if mid, _ := im["master_item_id"].(string); idSet[mid] {
							cur, _ := im["has_locked"].(bool)
							im["has_locked"] = !cur
							updatedItems = append(updatedItems, im)
						}
					}
				}
			}
		}
		_ = gs.saveUserDataLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"item_list": updatedItems,
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "baggage/sell_equipment":
		ids := int64SliceFromAny(body["equipmentUserIdList"])
		rmSet := map[int64]bool{}
		for _, id := range ids {
			rmSet[id] = true
		}
		removed := gs.removeEquipmentsLocked(rmSet)
		gold := len(removed) * 1000
		fmtList := []any{}
		if gold > 0 {
			gs.addOrIncrementItemLocked("Item_Currency_Gold", gold)
			fmtList = append(fmtList, map[string]any{
				"sheet_type": 1,
				"master_id":  "Item_Currency_Gold",
				"amount":     gold,
				"activate":   "",
			})
		}
		_ = gs.saveUserDataLocked()
		pa := gs.buildPlayerAllAssetLocked()
		presets := sanitizePresetList(res["preset_list"])
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"item_format_list":              fmtList,
			"player_all_asset":              pa,
			"preset_list":                   presets,
			"MissionProgressList":           []any{},
			"present_item_format_list":      []any{},
			"limited_mission_progress_list": []any{},
			"auto_sell_item_list":           []any{},
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "baggage/sell_amulet":
		ids := int64SliceFromAny(body["amulet_user_id_list"])
		rmSet := map[int64]bool{}
		for _, id := range ids {
			rmSet[id] = true
		}
		removed := gs.removeAmuletsLocked(rmSet)
		gold := len(removed) * 1000
		fmtList := []any{}
		if gold > 0 {
			gs.addOrIncrementItemLocked("Item_Currency_Gold", gold)
			fmtList = append(fmtList, map[string]any{
				"sheet_type": 1,
				"master_id":  "Item_Currency_Gold",
				"amount":     gold,
				"activate":   "",
			})
		}
		_ = gs.saveUserDataLocked()
		pa := gs.buildPlayerAllAssetLocked()
		presets := sanitizePresetList(res["preset_list"])
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"player_all_asset":              pa,
			"item_format_list":              fmtList,
			"present_item_format_list":      []any{},
			"preset_list":                   presets,
			"mission_progress_list":         []any{},
			"limited_mission_progress_list": []any{},
			"auto_sell_item_list":           []any{},
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "baggage/sell_item":
		totalSold := 0
		if arr, ok := body["item_data_list"].([]any); ok {
			for _, it := range arr {
				if im, ok := it.(map[string]any); ok {
					mid := strField(im, "master_id", "master_item_id")
					amt := toInt(im["amount"], 0)
					if mid != "" && amt > 0 {
						gs.addOrIncrementItemLocked(mid, -amt)
						totalSold += amt
					}
				}
			}
		}
		gold := totalSold * 100
		fmtList := []any{}
		if gold > 0 {
			gs.addOrIncrementItemLocked("Item_Currency_Gold", gold)
			fmtList = append(fmtList, map[string]any{
				"sheet_type": 1,
				"master_id":  "Item_Currency_Gold",
				"amount":     gold,
				"activate":   "",
			})
		}
		_ = gs.saveUserDataLocked()
		pa := gs.buildPlayerAllAssetLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"player_all_asset":         pa,
			"item_format_list":         fmtList,
			"present_item_format_list": []any{},
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "baggage/set_auto_sell_item":
		var outIDs []string
		if raw, ok := body["master_item_id_list"]; ok {
			outIDs = strSliceFromAny(raw)
		} else if raw, ok := body["auto_sell_item_id_list"]; ok {
			outIDs = strSliceFromAny(raw)
		} else {
			outIDs = strSliceFromAny(res["auto_sell_item_id_list"])
		}
		if outIDs == nil {
			outIDs = []string{}
		}
		outAny := make([]any, len(outIDs))
		for i, s := range outIDs {
			outAny[i] = s
		}
		res["auto_sell_item_id_list"] = outAny
		_ = gs.saveUserDataLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"auto_sell_item_id_list": outIDs,
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	default:
		pa := gs.buildPlayerAllAssetLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"player_all_asset":              pa,
			"MissionProgressList":           []any{},
			"limited_mission_progress_list": []any{},
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
	}
}

// handleGrowthV2 implements all 7 growth system endpoints (training_board, memory_book, master_rank, legend_mastery).
func (gs *GameState) handleGrowthV2(w http.ResponseWriter, r *http.Request, p string) {
	body := readJSONBody(r)
	gs.mu.Lock()
	res := gs.resultMapLocked()

	switch {
	case strings.HasPrefix(p, "training_board/"):
		// Exact TrainingBoardApi contract:
		// Req:  {"CharacterId": string, "Nodes": [{NodeId, Level}]}
		// Resp: {"result": {MainCharacter, SupportCharacter, SkillList, TrainingNodes, player_all_asset, MissionProgressList, limited_mission_progress_list}}
		cid := strField(body, "CharacterId", "characterId", "master_character_id", "MasterCharacterId")
		ch, isSupp := gs.findCharLocked(cid, 0)
		statusCode := "ユーザ用1"
		if isSupp {
			statusCode = "ユーザ用サポート1"
		}
		arr, _ := res["TrainingNode"].([]any)
		updatedNodes := []any{}
		upsertNode := func(nid string, targetLv int) {
			if cid == "" || nid == "" {
				return
			}
			for _, it := range arr {
				if m, ok := it.(map[string]any); ok && m["MasterCharacterId"] == cid && m["NodeId"] == nid {
					if targetLv > 0 {
						m["Level"] = targetLv
					} else {
						m["Level"] = toInt(m["Level"], 0) + 1
					}
					updatedNodes = append(updatedNodes, m)
					return
				}
			}
			lv := targetLv
			if lv <= 0 {
				lv = 1
			}
			node := map[string]any{
				"MasterCharacterId": cid,
				"MasterStatusCode":  statusCode,
				"NodeId":            nid,
				"BoardType":         intField(body, 1, "board_type", "boardType", "BoardType"),
				"NodeMassX":         intField(body, 1, "node_mass_x", "NodeMassX"),
				"NodeMassY":         intField(body, 1, "node_mass_y", "NodeMassY"),
				"Level":             lv,
			}
			arr = append(arr, node)
			updatedNodes = append(updatedNodes, node)
		}
		if nodes, ok := body["Nodes"].([]any); ok && len(nodes) > 0 {
			for _, n := range nodes {
				if nm, ok := n.(map[string]any); ok {
					upsertNode(strField(nm, "NodeId", "node_id", "nodeId"), intField(nm, 1, "Level", "level"))
				}
			}
		} else if nid := strField(body, "node_id", "nodeId", "NodeId"); nid != "" {
			upsertNode(nid, intField(body, 0, "Level", "level"))
		}
		res["TrainingNode"] = arr

		var mainOut any = map[string]any{}
		var suppOut any = map[string]any{}
		if ch != nil {
			gs.recalcCharStatusLocked(ch, isSupp)
			if isSupp {
				suppOut = ch
			} else {
				mainOut = ch
			}
		}
		skillList := []any{}
		if sArr, ok := res["SetSkillList"].([]any); ok && cid != "" {
			for _, it := range sArr {
				if sm, ok := it.(map[string]any); ok && sm["master_character_id"] == cid {
					skillList = append(skillList, sm)
				}
			}
		}
		_ = gs.saveUserDataLocked()
		pa := gs.buildPlayerAllAssetLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"MainCharacter":                 mainOut,
			"SupportCharacter":              suppOut,
			"SkillList":                     skillList,
			"TrainingNodes":                 updatedNodes,
			"player_all_asset":              pa,
			"MissionProgressList":           []any{},
			"limited_mission_progress_list": []any{},
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case p == "memory_book/release_memory":
		// Exact MemoryBookNodeLvUpApi contract:
		// Req:  {"master_node_id": string}
		// Resp: {"result": {main_character_list, support_character_list, memory_book: TemporaryMemoryBook, items, MissionProgressList, limited_mission_progress_list}}
		mb, _ := res["memory_book"].(map[string]any)
		if mb == nil {
			mb = map[string]any{"memory_book_page_list": []any{}, "memory_book_node_list": []any{}}
			res["memory_book"] = mb
		}
		nid := strField(body, "master_node_id", "node_id", "nodeId")
		nodeObj := map[string]any{"master_node_id": nid, "level": 1}
		if nid != "" {
			arr, _ := mb["memory_book_node_list"].([]any)
			found := false
			for _, it := range arr {
				if m, ok := it.(map[string]any); ok && m["master_node_id"] == nid {
					lv := toInt(m["level"], 0) + 1
					if lv > 10 {
						lv = 10
					}
					m["level"] = lv
					nodeObj = m
					found = true
					break
				}
			}
			if !found {
				mb["memory_book_node_list"] = append(arr, nodeObj)
			}
		}
		_ = gs.saveUserDataLocked()
		itemsObj := gs.buildTemporaryItemLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"main_character_list":    []any{},
			"support_character_list": []any{},
			"memory_book": map[string]any{
				"memory_book_node": nodeObj,
				"memory_book_page": map[string]any{"master_page_id": "", "completed": false},
			},
			"items":                         itemsObj,
			"MissionProgressList":           []any{},
			"limited_mission_progress_list": []any{},
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case strings.HasPrefix(p, "memory_book/"):
		// memory_book/release_memories (MemoriesBookNodeLvUpApi / MemoriesBookNodeLvUpByBookTypeApi)
		mb, _ := res["memory_book"].(map[string]any)
		if mb == nil {
			mb = map[string]any{"memory_book_page_list": []any{}, "memory_book_node_list": []any{}}
			res["memory_book"] = mb
		}
		arr, _ := mb["memory_book_node_list"].([]any)
		byID := map[string]map[string]any{}
		for _, it := range arr {
			if m, ok := it.(map[string]any); ok {
				if id := strField(m, "master_node_id"); id != "" {
					byID[id] = m
				}
				if toInt(m["level"], 0) < 10 {
					m["level"] = 10
				}
			}
		}
		for _, nid := range memoryBookNodeIDsForRequest(body) {
			if nid == "" {
				continue
			}
			if m, exists := byID[nid]; exists {
				if toInt(m["level"], 0) < 10 {
					m["level"] = 10
				}
			} else {
				node := map[string]any{"master_node_id": nid, "level": 10}
				byID[nid] = node
				arr = append(arr, node)
			}
		}
		mb["memory_book_node_list"] = arr
		_ = gs.saveUserDataLocked()
		itemsObj := gs.buildTemporaryItemLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"main_character_list":           []any{},
			"support_character_list":        []any{},
			"memory_book":                   mb,
			"items":                         itemsObj,
			"MissionProgressList":           []any{},
			"limited_mission_progress_list": []any{},
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case strings.HasPrefix(p, "master_rank/"):
		// Exact ReleaseJewelApi contract:
		// Req:  {"master_cost_id_list": string[]}
		// Resp: {"result": {user_data, target_cost_id_list, before_master_rank, after_master_rank, master_rank_data, player_all_items, mission_progress_list, limited_mission_progress_list, userCharacterList}}
		gs.healMasterRankDataLocked(res)
		mrd, _ := res["master_rank_data"].(map[string]any)
		beforeMR := toInt(mrd["master_rank"], 0)
		costIDs := strSliceFromAny(body["master_cost_id_list"])
		if costIDs == nil {
			costIDs = []string{}
		}

		// Map cost_id -> (jewel index, cost entry map, RequiredCost)
		defs := gs.masterRankCatalogLocked()
		reqCostByID := map[string]string{}
		for _, d := range defs {
			for _, c := range d.Costs {
				reqCostByID[c.CostID] = c.RequiredCost
			}
		}
		jewels, _ := mrd["jewel_list"].([]any)
		type costRef struct {
			jewelIdx int
			entry    map[string]any
		}
		costRefs := map[string]costRef{}
		for jIdx, rawJ := range jewels {
			jm, ok := rawJ.(map[string]any)
			if !ok {
				continue
			}
			if cl, ok2 := jm["release_cost_list"].([]any); ok2 {
				for _, rawC := range cl {
					if cm, ok3 := rawC.(map[string]any); ok3 {
						if cid := strField(cm, "cost_id"); cid != "" {
							costRefs[cid] = costRef{jewelIdx: jIdx, entry: cm}
						}
					}
				}
			}
		}

		// Deduplicate requested uncompleted costs and verify item balance in normal economy mode
		neededItems := map[string]int{}
		toApply := make([]string, 0, len(costIDs))
		seenReq := map[string]bool{}
		for _, cid := range costIDs {
			if seenReq[cid] {
				continue
			}
			seenReq[cid] = true
			ref, ok := costRefs[cid]
			if !ok {
				continue
			}
			if done, _ := ref.entry["completed"].(bool); done {
				continue
			}
			toApply = append(toApply, cid)
			if rc := strings.TrimSpace(reqCostByID[cid]); strings.HasPrefix(rc, "Item:") {
				rest := strings.TrimPrefix(rc, "Item:")
				if xIdx := strings.LastIndex(rest, "x"); xIdx > 0 {
					iid := rest[:xIdx]
					if amt, err := strconv.Atoi(rest[xIdx+1:]); err == nil && iid != "" && amt > 0 {
						neededItems[iid] += amt
					}
				}
			}
		}
		if gs.isFreshModeLocked() && len(neededItems) > 0 {
			for iid, amt := range neededItems {
				if iid != "Item_Stone_Paid" && gs.itemAmountLocked(iid) < amt {
					gs.mu.Unlock()
					writeGameAPIError(w, 400, "insufficient item for master rank: "+iid)
					gs.addLog(r.Method, "/v1/"+p, 400)
					return
				}
			}
			for iid, amt := range neededItems {
				_ = gs.consumeItemLocked(iid, amt)
			}
		}

		touchedJewels := map[int]bool{}
		for _, cid := range toApply {
			ref := costRefs[cid]
			ref.entry["completed"] = true
			touchedJewels[ref.jewelIdx] = true
		}
		now := time.Now().Unix()
		for jIdx := range touchedJewels {
			jm, ok := jewels[jIdx].(map[string]any)
			if !ok {
				continue
			}
			cl, _ := jm["release_cost_list"].([]any)
			doneCnt := 0
			for _, rawC := range cl {
				if cm, ok2 := rawC.(map[string]any); ok2 {
					if d, _ := cm["completed"].(bool); d {
						doneCnt++
					}
				}
			}
			jm["completed_count"] = doneCnt
			if len(cl) > 0 && doneCnt >= len(cl) {
				if rel, _ := jm["released"].(bool); !rel {
					jm["released"] = true
					jm["released_at"] = now
				}
			}
		}

		afterMR := 0
		for _, rawJ := range jewels {
			if jm, ok := rawJ.(map[string]any); ok {
				if rel, _ := jm["released"].(bool); rel {
					afterMR++
				}
			}
		}
		mrd["master_rank"] = afterMR
		mrd["completed"] = len(jewels) > 0 && afterMR >= len(jewels)
		if ud, ok := res["UserData"].(map[string]any); ok {
			ud["master_rank"] = afterMR
		}
		if afterMR != beforeMR {
			gs.recalcAllOwnedCharsLocked()
		}
		_ = gs.saveUserDataLocked()
		ud := res["UserData"]
		itemsObj := gs.buildTemporaryItemLocked()
		charsObj := gs.buildTemporaryCharacterLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"user_data":                     ud,
			"target_cost_id_list":           costIDs,
			"before_master_rank":            beforeMR,
			"after_master_rank":             afterMR,
			"master_rank_data":              mrd,
			"player_all_items":              itemsObj,
			"mission_progress_list":         []any{},
			"limited_mission_progress_list": []any{},
			"userCharacterList":             charsObj,
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case strings.HasPrefix(p, "legend_mastery/"):
		lm, _ := res["legend_mastery_list"].(map[string]any)
		if lm == nil {
			lm = map[string]any{
				"legend_enhance_info_list": []any{},
				"master_enhance_info":      nil,
				"tenmei_enhance_info_list": []any{},
			}
			res["legend_mastery_list"] = lm
		}
		switch p {
		case "legend_mastery/enhance_master":
			mlv := intField(body, 1, "master_enhance_level", "master_mastery_level")
			if mlv < 1 {
				mlv = 1
			}
			mInfo := map[string]any{"master_mastery_level": mlv}
			lm["master_enhance_info"] = mInfo
			_ = gs.saveUserDataLocked()
			pa := gs.buildPlayerAllAssetLocked()
			charsObj := gs.buildTemporaryCharacterLocked()
			raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
				"update_character_info": charsObj,
				"master_enhance_info":   mInfo,
				"player_all_asset":      pa,
			}})
			gs.mu.Unlock()
			writeRawJSON(w, 200, raw)
			gs.addLog(r.Method, "/v1/"+p, 200)
			return

		case "legend_mastery/enhance_tenmei":
			tgid := intField(body, 1, "tenmei_enhance_group_id", "tenmei_mastery_group_id")
			tlv := intField(body, 1, "tenmei_enhance_level", "tenmei_mastery_level")
			tInfo := map[string]any{
				"tenmei_mastery_group_id": tgid,
				"tenmei_mastery_level":    tlv,
			}
			arr, _ := lm["tenmei_enhance_info_list"].([]any)
			updated := false
			for _, it := range arr {
				if m, ok := it.(map[string]any); ok && toInt(m["tenmei_mastery_group_id"], 0) == tgid {
					m["tenmei_mastery_level"] = tlv
					tInfo = m
					updated = true
					break
				}
			}
			if !updated && tgid > 0 {
				lm["tenmei_enhance_info_list"] = append(arr, tInfo)
			}
			_ = gs.saveUserDataLocked()
			pa := gs.buildPlayerAllAssetLocked()
			charsObj := gs.buildTemporaryCharacterLocked()
			raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
				"update_character_info": charsObj,
				"tenmei_enhance_info":   tInfo,
				"player_all_asset":      pa,
			}})
			gs.mu.Unlock()
			writeRawJSON(w, 200, raw)
			gs.addLog(r.Method, "/v1/"+p, 200)
			return

		default:
			// legend_mastery/enhance_legend
			arr, _ := lm["legend_enhance_info_list"].([]any)
			changed := []any{}
			if list, ok := body["legend_enhance_list"].([]any); ok {
				for _, it := range list {
					if bm, ok := it.(map[string]any); ok {
						gid := toInt(bm["legend_mastery_group_id"], 0)
						nid := toInt(bm["legend_mastery_node_id"], 0)
						ulv := toInt(bm["update_level"], 1)
						// Guard against unimplemented placeholder Group 3 / Node 40 (EffectID 999999999)
						if gid == 3 && nid == 40 {
							continue
						}
						if gid <= 0 || nid <= 0 {
							continue
						}
						found := false
						for _, ex := range arr {
							if em, ok := ex.(map[string]any); ok && toInt(em["legend_mastery_group_id"], 0) == gid && toInt(em["legend_mastery_node_id"], 0) == nid {
								em["legend_mastery_node_level"] = ulv
								changed = append(changed, em)
								found = true
								break
							}
						}
						if !found {
							entry := map[string]any{
								"legend_mastery_group_id":   gid,
								"legend_mastery_node_id":    nid,
								"legend_mastery_node_level": ulv,
							}
							arr = append(arr, entry)
							changed = append(changed, entry)
						}
					}
				}
				lm["legend_enhance_info_list"] = arr
			}
			_ = gs.saveUserDataLocked()
			pa := gs.buildPlayerAllAssetLocked()
			charsObj := gs.buildTemporaryCharacterLocked()
			raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
				"update_character_info":    charsObj,
				"legend_enhance_info_list": changed,
				"player_all_asset":         pa,
			}})
			gs.mu.Unlock()
			writeRawJSON(w, 200, raw)
			gs.addLog(r.Method, "/v1/"+p, 200)
			return
		}
	}
}

// --- Stage 3: Select Ticket, Present, Mission, Login Bonus, SubQuestSkipFilter, ContentsRelease, SerialCode, Defensive P2 ---

func stoneBalancesFromResult(res map[string]any) (int64, int64) {
	var paid, free int64
	if res == nil {
		return 0, 0
	}
	if il, ok := res["ItemList"].(map[string]any); ok {
		if arr, ok := il["AllItemList"].([]any); ok {
			for _, it := range arr {
				if im, ok := it.(map[string]any); ok {
					switch im["master_item_id"] {
					case "Item_Stone_Paid":
						paid = toInt64(im["amount"], 0)
					case "Item_Stone_Free":
						free = toInt64(im["amount"], 0)
					}
				}
			}
		}
	}
	return paid, free
}

func (gs *GameState) stoneBalancesLocked() (int64, int64) {
	return stoneBalancesFromResult(gs.resultMapReadLocked())
}

func (gs *GameState) grantItemFormatLocked(sheetType int, masterID string, amount int) {
	if masterID == "" {
		return
	}
	if amount <= 0 {
		amount = 1
	}
	switch {
	case sheetType == 2 || strings.HasPrefix(masterID, "Ch"):
		if gs.isSupportCharLocked(masterID) {
			if gs.findSupportCharLocked(masterID) == nil {
				gs.addSupportCharLocked(masterID)
			}
		} else if gs.findMainCharLocked(masterID) == nil {
			gs.addMainCharLocked(masterID)
		}
	case sheetType == 3 || strings.HasPrefix(masterID, "Item_Equipment_") || strings.HasPrefix(masterID, "Equip_") || strings.HasPrefix(masterID, "Equipment_"):
		gs.addEquipmentInstanceLocked(masterID, amount)
	case strings.HasPrefix(masterID, "Item_Amulet_"):
		gs.addAmuletInstanceLocked(masterID, amount)
	default:
		gs.addOrIncrementItemLocked(masterID, amount)
	}
}

func (gs *GameState) handleSelectTicketUse(w http.ResponseWriter, r *http.Request) {
	body := readJSONBody(r)
	gs.mu.Lock()
	var ticketMap map[string]any
	if tm, ok := body["select_ticket"].(map[string]any); ok && tm != nil {
		ticketMap = tm
	} else if tm, ok := body["selectTicket"].(map[string]any); ok && tm != nil {
		ticketMap = tm
	}
	var targetMap map[string]any
	if tm, ok := body["target_item"].(map[string]any); ok && tm != nil {
		targetMap = tm
	} else if tm, ok := body["targetItem"].(map[string]any); ok && tm != nil {
		targetMap = tm
	}
	// In normal economy mode, deduct the consumed select ticket before granting target_item.
	if gs.isFreshModeLocked() && ticketMap != nil {
		tID := strField(ticketMap, "master_id", "ItemId", "item_id")
		tAmt := intField(ticketMap, 1, "amount", "Value", "value")
		if tID != "" && tAmt > 0 && !gs.consumeItemLocked(tID, tAmt) {
			gs.mu.Unlock()
			writeGameAPIError(w, 400, "insufficient ticket: "+tID)
			gs.addLog(r.Method, "/v1/select_ticket/use", 200)
			return
		}
	}
	fmtList := []any{}
	grantSrc := targetMap
	if grantSrc == nil {
		grantSrc = ticketMap
	}
	if grantSrc != nil {
		st := intField(grantSrc, 1, "sheet_type", "SheetType")
		mid := strField(grantSrc, "master_id", "ItemId", "item_id")
		amt := intField(grantSrc, 1, "amount", "Value", "value")
		if mid != "" {
			gs.grantItemFormatLocked(st, mid, amt)
			fmtList = append(fmtList, map[string]any{
				"sheet_type": st,
				"master_id":  mid,
				"amount":     amt,
				"activate":   "",
			})
		}
	}
	_ = gs.saveUserDataLocked()
	pa := gs.buildPlayerAllAssetLocked()
	raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
		"player_all_asset":         pa,
		"item_format_list":         fmtList,
		"present_item_format_list": []any{},
	}})
	gs.mu.Unlock()
	writeRawJSON(w, 200, raw)
	gs.addLog(r.Method, "/v1/select_ticket/use", 200)
}

func (gs *GameState) handlePresentReceive(w http.ResponseWriter, r *http.Request, p string) {
	gs.mu.RLock()
	pa := gs.buildPlayerAllAssetLocked()
	raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
		"successfulPresentList":              []any{},
		"failedPresentListByReceiptDeadline": []any{},
		"failedPresentListByExpiration":      []any{},
		"failedPresentListByPossessionLimit": []any{},
		"player_all_asset":                   pa,
		"item_format_list":                   []any{},
		"present_count":                      0,
	}})
	gs.mu.RUnlock()
	writeRawJSON(w, 200, raw)
	gs.addLog(r.Method, "/v1/"+p, 200)
}

func (gs *GameState) handleMissionReceive(w http.ResponseWriter, r *http.Request, p string) {
	body := readJSONBody(r)
	gs.mu.Lock()
	res := gs.resultMapLocked()
	grantedItems := []map[string]any{}
	updatedMissions := []any{}
	updatedLimited := []any{}
	updatedTotals := []any{}

	switch p {
	case "mission/receive_total_reward":
		totIDs := strSliceFromAny(body["total_reward_id_list"])
		if len(totIDs) == 0 {
			totIDs = strSliceFromAny(body["missionTotalRewardIdList"])
		}
		totCat, _ := gs.Catalog["mission_total_rewards"].(map[string]any)
		arr, _ := res["mission_total_reward_list"].([]any)
		for _, trid := range totIDs {
			if trid == "" {
				continue
			}
			var entry map[string]any
			for _, it := range arr {
				if m, ok := it.(map[string]any); ok && strField(m, "beginner_mission_total_reward_id") == trid {
					entry = m
					break
				}
			}
			alreadyRec := entry != nil && entry["is_received"] == true
			if entry == nil {
				entry = map[string]any{"beginner_mission_total_reward_id": trid, "is_received": true}
				arr = append(arr, entry)
			} else {
				entry["is_received"] = true
			}
			if !alreadyRec && totCat != nil {
				if tc, ok := totCat[trid].(map[string]any); ok {
					if rid := strField(tc, "reward_id"); rid != "" {
						for _, gi := range gs.resolveRewardIDLocked(rid, 1) {
							if gm, ok2 := gi.(map[string]any); ok2 {
								grantedItems = append(grantedItems, gm)
							}
						}
					}
				}
			}
			updatedTotals = append(updatedTotals, entry)
		}
		res["mission_total_reward_list"] = arr

	case "mission/receive_limited_reward":
		mids := strSliceFromAny(body["mission_id_list"])
		mcat, _ := gs.Catalog["missions"].(map[string]any)
		arr, _ := res["limited_mission_progress_list"].([]any)
		for _, mid := range mids {
			if mid == "" {
				continue
			}
			var entry map[string]any
			for _, it := range arr {
				if m, ok := it.(map[string]any); ok && strField(m, "mission_id") == mid {
					entry = m
					break
				}
			}
			alreadyRec := entry != nil && entry["is_received"] == true
			if entry == nil {
				entry = map[string]any{
					"mission_id":  mid,
					"progress":    1,
					"is_achieved": true,
					"is_received": true,
				}
				arr = append(arr, entry)
			} else {
				entry["is_achieved"] = true
				entry["is_received"] = true
			}
			updatedLimited = append(updatedLimited, entry)
			if !alreadyRec && mcat != nil {
				if mc, ok := mcat[mid].(map[string]any); ok {
					if rid := strField(mc, "reward_id"); rid != "" {
						for _, gi := range gs.resolveRewardIDLocked(rid, 1) {
							if gm, ok2 := gi.(map[string]any); ok2 {
								grantedItems = append(grantedItems, gm)
							}
						}
					}
				}
			}
		}
		res["limited_mission_progress_list"] = arr

	default: // mission/receive_reward
		mids := strSliceFromAny(body["mission_id_list"])
		mcat, _ := gs.Catalog["missions"].(map[string]any)
		arr, _ := res["MissionProgressList"].([]any)
		for _, mid := range mids {
			if mid == "" {
				continue
			}
			var entry map[string]any
			for _, it := range arr {
				if m, ok := it.(map[string]any); ok && strField(m, "MissionId") == mid {
					entry = m
					break
				}
			}
			alreadyRec := entry != nil && entry["IsReceived"] == true
			mtype := 2
			rewID := ""
			if mcat != nil {
				if mc, ok := mcat[mid].(map[string]any); ok {
					mtype = toInt(mc["type"], 2)
					rewID = strField(mc, "reward_id")
				}
			}
			if entry == nil {
				entry = map[string]any{
					"MissionId":   mid,
					"Progress":    1,
					"IsAchieved":  true,
					"IsReceived":  true,
					"MissionType": mtype,
				}
				arr = append(arr, entry)
			} else {
				entry["IsAchieved"] = true
				entry["IsReceived"] = true
			}
			if !alreadyRec && rewID != "" {
				for _, gi := range gs.resolveRewardIDLocked(rewID, 1) {
					if gm, ok2 := gi.(map[string]any); ok2 {
						grantedItems = append(grantedItems, gm)
					}
				}
			}
			updatedMissions = append(updatedMissions, entry)
		}
		res["MissionProgressList"] = arr
	}

	gs.enforceInfiniteCapsLocked()
	_ = gs.saveUserDataLocked()
	pa := gs.buildPlayerAllAssetLocked()
	ud := res["UserData"]
	out := map[string]any{
		"item_format_list":              mergeItemFormats(grantedItems),
		"present_item_format_list":      []any{},
		"player_all_asset":              pa,
		"MissionProgressList":           updatedMissions,
		"limited_mission_progress_list": updatedLimited,
		"userData":                      ud,
	}
	if p == "mission/receive_total_reward" {
		out["mission_total_reward_list"] = updatedTotals
	}
	raw, _ := marshalJSONLocked(map[string]any{"result": out})
	gs.mu.Unlock()
	writeRawJSON(w, 200, raw)
	gs.addLog(r.Method, "/v1/"+p, 200)
}

func (gs *GameState) handleLoginBonusReceive(w http.ResponseWriter, r *http.Request, p string) {
	gs.mu.RLock()
	var bonusDay int64 = 1
	if res := gs.resultMapReadLocked(); res != nil {
		bonusDay = toInt64(res["LoginDay"], 1)
	}
	pa := gs.buildPlayerAllAssetLocked()
	raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
		"BonusDay":         bonusDay,
		"BonusList":        []any{},
		"player_all_asset": pa,
		"present_count":    0,
	}})
	gs.mu.RUnlock()
	writeRawJSON(w, 200, raw)
	gs.addLog(r.Method, "/v1/"+p, 200)
}

func boolFromAny(v any, def bool) bool {
	switch t := v.(type) {
	case bool:
		return t
	case float64:
		return t != 0
	case int:
		return t != 0
	case int64:
		return t != 0
	}
	return def
}

func (gs *GameState) handleSubQuestSkipFilter(w http.ResponseWriter, r *http.Request) {
	body := readJSONBody(r)
	gs.mu.Lock()
	res := gs.resultMapLocked()
	cur, _ := res["SubQuestSkipFilter"].(map[string]any)
	if cur == nil {
		cur = map[string]any{
			"chapter_selections":            []any{},
			"item_tool_stamina_enabled_r":   true,
			"item_tool_stamina_enabled_sr":  true,
			"normal_skip_count":             0,
			"normal_assault_skip_count":     5,
			"hard_skip_count":               0,
			"hard_assault_skip_count":       5,
		}
	}
	if arr, ok := body["chapter_selections"].([]any); ok {
		cur["chapter_selections"] = arr
	}
	if v, ok := body["item_tool_stamina_enabled_r"]; ok {
		cur["item_tool_stamina_enabled_r"] = boolFromAny(v, true)
	} else if v, ok := body["item_tool_stamina_r_enabled"]; ok {
		cur["item_tool_stamina_enabled_r"] = boolFromAny(v, true)
	}
	if v, ok := body["item_tool_stamina_enabled_sr"]; ok {
		cur["item_tool_stamina_enabled_sr"] = boolFromAny(v, true)
	} else if v, ok := body["item_tool_stamina_sr_enabled"]; ok {
		cur["item_tool_stamina_enabled_sr"] = boolFromAny(v, true)
	}
	for _, k := range []string{"normal_skip_count", "normal_assault_skip_count", "hard_skip_count", "hard_assault_skip_count"} {
		if v, ok := body[k]; ok {
			cur[k] = toInt(v, 0)
		}
	}
	// Strip legacy wrong keys if present
	delete(cur, "item_tool_stamina_r_enabled")
	delete(cur, "item_tool_stamina_sr_enabled")
	res["SubQuestSkipFilter"] = cur
	_ = gs.saveUserDataLocked()
	raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
		"SubQuestSkipFilter": cur,
	}})
	gs.mu.Unlock()
	writeRawJSON(w, 200, raw)
	gs.addLog(r.Method, "/v1/quest/sub_quest_skip_filter", 200)
}

func (gs *GameState) handleContentsReleaseRead(w http.ResponseWriter, r *http.Request) {
	body := readJSONBody(r)
	reqIDs := []int{}
	if reqArr, ok := body["content_id"].([]any); ok {
		for _, v := range reqArr {
			if n := toInt(v, 0); n > 0 {
				reqIDs = append(reqIDs, n)
			}
		}
	}
	gs.mu.Lock()
	out := gs.markContentsReleaseReadLocked(reqIDs...)
	_ = gs.saveUserDataLocked()
	raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
		"contents_release_read_list": out,
	}})
	gs.mu.Unlock()
	writeRawJSON(w, 200, raw)
	gs.addLog(r.Method, "/v1/contents_release/read", 200)
}

func (gs *GameState) handleSerialCode(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"result": map[string]any{
		"error_code":       0,
		"item_format_list": []any{},
	}})
	gs.addLog(r.Method, "/v1/serial_code/use_serial_code", 200)
}

func (gs *GameState) handleAuxiliaryDefensive(w http.ResponseWriter, r *http.Request, p string) {
	body := readJSONBody(r)
	gs.mu.RLock()
	var ud map[string]any
	if res := gs.resultMapReadLocked(); res != nil {
		ud, _ = res["UserData"].(map[string]any)
	}
	paidBal, freeBal := gs.stoneBalancesLocked()
	pa := gs.buildPlayerAllAssetLocked()
	itemsObj := gs.buildTemporaryItemLocked()
	pName := gs.resolvedPlayerNameLocked()
	pRank := toInt(ud["level"], 100)
	pMR := toInt(ud["master_rank"], 20)
	pLastLogin := strField(ud, "lastLoginTime")
	if pLastLogin == "" {
		pLastLogin = time.Now().Format("2006-01-02 15:04:05")
	}
	pChar := strField(ud, "profileCharacterMasterId")
	if pChar == "" {
		pChar = "Ch000100101"
	}
	pFrame := strField(ud, "profileFrameMasterId")
	if pFrame == "" {
		pFrame = "Item_PlayerIconFrame_0000"
	}

	payParam := func() map[string]any {
		return map[string]any{
			"xgHttpStatus":     200,
			"platformId":       "offline",
			"deviceId":         "offline",
			"ratingId":         "r18",
			"type":             "dmm",
			"paymentId":        strField(body, "paymentId"),
			"status":           "ok",
			"paidStoneBalance": paidBal,
			"freeStoneBalance": freeBal,
		}
	}

	var payload map[string]any
	switch {
	case p == "user/load_simple_user_data":
		payload = map[string]any{"result": map[string]any{
			"UserData":         ud,
			"paidStoneBalance": paidBal,
		}}

	case p == "user/expired_medal_exchanged":
		payload = map[string]any{"result": map[string]any{
			"player_all_asset": pa,
			"expired_medal_exchanged": map[string]any{
				"sheet_type": 0,
				"master_id":  "",
				"amount":     0,
				"activate":   "",
			},
		}}

	case p == "user/account_logical_delete":
		payload = map[string]any{"result": map[string]any{}}

	case p == "user/receive_dmm_premium":
		payload = map[string]any{"result": map[string]any{
			"player_all_asset": pa,
		}}

	case p == "age/monthly_purchased":
		payload = map[string]any{"result": map[string]any{
			"MonthlyPurchased": map[string]any{"ageType": 0, "amount": 0},
		}}

	case p == "payment/delete_payment_info":
		payload = map[string]any{"result": map[string]any{
			"xgHttpStatus": 200,
		}}

	case p == "payment/get_payment_info":
		out := payParam()
		out["productList"] = []any{}
		payload = map[string]any{"result": out}

	case p == "payment/get_product_purchase_reservation":
		payload = map[string]any{"result": map[string]any{
			"unprocessedList": []any{},
		}}

	case p == "payment/get_stone_balance_detail":
		payload = map[string]any{"result": map[string]any{
			"xgHttpStatus":       200,
			"PaymentBalanceList": []any{},
		}}

	case p == "payment/start_purchasing" || p == "payment/update_free_currency":
		payload = map[string]any{"result": payParam()}

	case p == "payment/update_purchasing":
		out := payParam()
		out["MonthlyPurchased"] = map[string]any{"ageType": 0, "amount": 0}
		out["shop_stock_info"] = map[string]any{
			"normal_goods":       []any{},
			"shop_stone_product": []any{},
			"event_goods":        []any{},
		}
		out["shop_service_available_list"] = []any{}
		out["present_count"] = 0
		out["items"] = itemsObj
		out["item_format_list"] = []any{}
		out["present_item_format_list"] = []any{}
		payload = map[string]any{"result": out}

	case p == "payment/update_use_currency":
		out := payParam()
		out["unprocessedList"] = []any{}
		payload = map[string]any{"result": out}

	case p == "account_link_auth/create_code" || p == "account_link_auth/exist_id":
		payload = map[string]any{"result": map[string]any{
			"account_link_code": "OFFLINE000000",
			"expiration_date":   "9999-12-30 23:59:59",
		}}

	case p == "account_link_auth/player_profile" || p == "account_link_un_auth/exist_code":
		payload = map[string]any{"result": map[string]any{
			"find_result":                 true,
			"is_deleted":                  false,
			"player_account_id":           100001,
			"name":                        pName,
			"rank":                        pRank,
			"master_rank":                 pMR,
			"last_login_time":             pLastLogin,
			"profile_character_master_id": pChar,
			"profile_frame_resource_id":   pFrame,
		}}

	case p == "account_link_un_auth/delete_code":
		payload = map[string]any{"result": map[string]any{}}

	case p == "account_link_un_auth/account_link" || p == "account_link_un_auth/account_link_for_make_request":
		payload = map[string]any{"result": map[string]any{
			"player_account_id":         "100001",
			"application_user_password": "offline-password-v600",
			"reason":                    "",
			"is_deleted":                false,
		}}

	case p == "debug/debug_time":
		ts := toInt64(body["timeStamp"], time.Now().Unix())
		payload = map[string]any{"result": map[string]any{
			"debugUserTimeStamp": ts,
		}}

	default:
		payload = map[string]any{"result": map[string]any{}}
	}
	raw, _ := marshalJSONLocked(payload)
	gs.mu.RUnlock()
	writeRawJSON(w, 200, raw)
	gs.addLog(r.Method, "/v1/"+p, 200)
}
