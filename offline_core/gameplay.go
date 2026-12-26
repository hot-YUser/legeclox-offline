package offlinecore

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const foreverUnix int64 = 253402214399

func toInt(v any, def int) int {
	switch t := v.(type) {
	case float64:
		return int(t)
	case int:
		return t
	case int64:
		return int(t)
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(t)); err == nil {
			return n
		}
		if f, err := strconv.ParseFloat(strings.TrimSpace(t), 64); err == nil {
			return int(f)
		}
	}
	return def
}

func toInt64(v any, def int64) int64 {
	switch t := v.(type) {
	case float64:
		return int64(t)
	case int:
		return int64(t)
	case int64:
		return t
	case string:
		if n, err := strconv.ParseInt(strings.TrimSpace(t), 10, 64); err == nil {
			return n
		}
	}
	return def
}

func buildStatusBlock(hp, patk, pdef, matk, mdef, dex, pmatk int) map[string]any {
	return map[string]any{
		"Hp":                       hp,
		"PhysicalAttack":           patk,
		"PhysicalDefence":          pdef,
		"MagicalAttack":            matk,
		"MagicalDefence":           mdef,
		"Technique":                dex,
		"PhysicalAndMagicalAttack": pmatk,
	}
}

func (gs *GameState) charInitStatsLocked(cid string, isSupport bool) (int, int, int, int, int, int) {
	key := "main_chars"
	if isSupport {
		key = "support_chars"
	}
	hp, atk, def, matk, mdef, dex := 300, 40, 25, 25, 25, 25
	if cmap, ok := gs.Catalog[key].(map[string]any); ok {
		if entry, ok := cmap[cid].(map[string]any); ok {
			if init, ok := entry["init"].(map[string]any); ok {
				if v := toInt(init["HP"], 0); v > 0 {
					hp = v
				}
				if v := toInt(init["ATK"], 0); v > 0 {
					atk = v
				}
				if v := toInt(init["DEF"], 0); v > 0 {
					def = v
				}
				if v := toInt(init["MATK"], 0); v > 0 {
					matk = v
				}
				if v := toInt(init["MDEF"], 0); v > 0 {
					mdef = v
				}
				if v := toInt(init["DEX"], 0); v > 0 {
					dex = v
				}
			}
		}
	}
	return hp, atk, def, matk, mdef, dex
}

func (gs *GameState) recalcCharStatusLocked(ch map[string]any, isSupport bool) {
	if gs.StatusTables != nil && ch != nil {
		snap := buildUserProgSnapshot(gs.resultMapLocked())
		if r, ok := gs.ComputeExactCharStatus(snap, ch, isSupport, nil, ""); ok {
			applyExactResultToCharMap(ch, isSupport, r)
			return
		}
	}
	cid, _ := ch["master_character_id"].(string)
	bhp, batk, bdef, bmatk, bmdef, bdex := gs.charInitStatsLocked(cid, isSupport)
	lv := toInt(ch["level"], 1)
	if lv < 1 {
		lv = 1
	}
	bl := toInt(ch["break_limit"], 1)
	if bl < 1 {
		bl = 1
	}
	clsLv := toInt(ch["class_level"], 0)
	favLv := toInt(ch["favorability_level"], 1)

	scale := 1.0 + float64(lv-1)*0.14
	lvS := buildStatusBlock(
		int(float64(bhp)*scale), int(float64(batk)*(1.0+float64(lv-1)*0.11)),
		int(float64(bdef)*(1.0+float64(lv-1)*0.095)), int(float64(bmatk)*(1.0+float64(lv-1)*0.11)),
		int(float64(bmdef)*(1.0+float64(lv-1)*0.095)), int(float64(bdex)*(1.0+float64(lv-1)*0.075)), 0,
	)
	blMul := bl - 1
	if blMul < 0 {
		blMul = 0
	}
	blS := buildStatusBlock(bhp*blMul/2, batk*blMul/2, bdef*blMul/3, bmatk*blMul/2, bmdef*blMul/3, bdex*blMul/3, 0)
	clsS := buildStatusBlock(clsLv*400, clsLv*26, clsLv*16, clsLv*26, clsLv*16, clsLv*10, 0)
	favS := buildStatusBlock((favLv-1)*20, (favLv-1)*2, (favLv-1)*2, (favLv-1)*2, (favLv-1)*2, favLv-1, 0)
	zero := buildStatusBlock(0, 0, 0, 0, 0, 0, 0)

	baseTot := buildStatusBlock(
		toInt(lvS["Hp"], 0)+toInt(blS["Hp"], 0)+toInt(clsS["Hp"], 0)+toInt(favS["Hp"], 0),
		toInt(lvS["PhysicalAttack"], 0)+toInt(blS["PhysicalAttack"], 0)+toInt(clsS["PhysicalAttack"], 0)+toInt(favS["PhysicalAttack"], 0),
		toInt(lvS["PhysicalDefence"], 0)+toInt(blS["PhysicalDefence"], 0)+toInt(clsS["PhysicalDefence"], 0)+toInt(favS["PhysicalDefence"], 0),
		toInt(lvS["MagicalAttack"], 0)+toInt(blS["MagicalAttack"], 0)+toInt(clsS["MagicalAttack"], 0)+toInt(favS["MagicalAttack"], 0),
		toInt(lvS["MagicalDefence"], 0)+toInt(blS["MagicalDefence"], 0)+toInt(clsS["MagicalDefence"], 0)+toInt(favS["MagicalDefence"], 0),
		toInt(lvS["Technique"], 0)+toInt(blS["Technique"], 0)+toInt(clsS["Technique"], 0)+toInt(favS["Technique"], 0),
		0,
	)
	bp := toInt(baseTot["Hp"], 0)/3 + toInt(baseTot["PhysicalAttack"], 0)*2 + toInt(baseTot["MagicalAttack"], 0)*2 +
		toInt(baseTot["PhysicalDefence"], 0) + toInt(baseTot["MagicalDefence"], 0) + toInt(baseTot["Technique"], 0)
	if bp < 500 {
		bp = 500
	}

	if isSupport {
		ch["StatusList"] = map[string]any{
			"TotalStatus":                baseTot,
			"CharacterLevelStatus":       lvS,
			"CurrentBreakLimitStatus":    blS,
			"TrainingBoardStatusValue":   zero,
			"MemoryBookStatusPercent":    zero,
			"TrainingBoardStatusPercent": zero,
			"MasterRankStatusPercent":    zero,
			"LegendMasteryStatusPercent": zero,
			"FavorabilityStatus":         favS,
			"ClassUpStatus":              clsS,
			"total_base_status":          baseTot,
		}
		ch["additional_status"] = zero
		ch["CharaBattlePower"] = bp
	} else {
		ch["StatusList"] = map[string]any{
			"TotalStatus":                      baseTot,
			"CharacterLevelStatus":             lvS,
			"CurrentBreakLimitStatus":          blS,
			"TrainingBoardStatusValue":         zero,
			"MemoryBookStatusPercent":          zero,
			"TrainingBoardStatusPercent":       zero,
			"MasterRankStatusPercent":          zero,
			"LegendMasteryPercent":             zero,
			"FavorabilityStatus":               favS,
			"ClassUpStatus":                    clsS,
			"TenmeiMasteryEnhancementUpStatus": zero,
		}
		ch["AdditionalStatus"] = zero
		ch["TotalBattlePower"] = bp
	}
}

func (gs *GameState) addOrIncrementItemLocked(itemID string, delta int) {
	if itemID == "" || delta == 0 {
		return
	}
	res := gs.resultMapLocked()
	il, _ := res["ItemList"].(map[string]any)
	if il == nil {
		il = map[string]any{"AllItemList": []any{}, "EquipmentList": []any{}, "amulet_list": []any{}}
		res["ItemList"] = il
	}
	arr, _ := il["AllItemList"].([]any)
	for _, it := range arr {
		if m, ok := it.(map[string]any); ok && m["master_item_id"] == itemID {
			cur := toInt(m["amount"], 0) + delta
			if cur < 0 {
				cur = 0
			}
			m["amount"] = cur
			return
		}
	}
	if delta > 0 {
		needsExp := strings.HasPrefix(itemID, "Item_Ticket_") || strings.HasPrefix(itemID, "Item_Dice_")
		expAt := int64(0)
		if needsExp {
			expAt = foreverUnix
		}
		il["AllItemList"] = append(arr, map[string]any{
			"master_item_id": itemID,
			"amount":         delta,
			"has_expired_at": needsExp,
			"expired_at":     expAt,
			"has_locked":     false,
		})
	}
}

func (gs *GameState) addEquipmentInstanceLocked(masterID string, count int) {
	if masterID == "" || count <= 0 {
		return
	}
	res := gs.resultMapLocked()
	il, _ := res["ItemList"].(map[string]any)
	if il == nil {
		il = map[string]any{"AllItemList": []any{}, "EquipmentList": []any{}, "amulet_list": []any{}}
		res["ItemList"] = il
	}
	eqList, _ := il["EquipmentList"].([]any)
	nextID := 300000
	for _, it := range eqList {
		if m, ok := it.(map[string]any); ok {
			if id := toInt(m["Id"], 0); id >= nextID {
				nextID = id + 1
			}
		}
	}
	initBL := 1
	maxBL := 5
	if ec, ok := gs.Catalog["equipment_catalog"].(map[string]any); ok {
		if entry, ok2 := ec[masterID].(map[string]any); ok2 {
			if bl := toInt(entry["initial_break_limit"], 0); bl > 0 {
				initBL = bl
			}
			if mb := toInt(entry["max_break_limit"], 0); mb > 0 {
				maxBL = mb
			}
		}
	}
	maxLv := equipmentMaxLevelForBreakLimit(gs.Catalog, masterID, initBL)
	maxExp := equipmentMaxExpForLevel(gs.Catalog, masterID, maxLv)
	baseStatus := computeEquipmentStatusFromCatalog(gs.Catalog, masterID, 1)
	now := time.Now().Unix()
	for i := 0; i < count; i++ {
		eqList = append(eqList, map[string]any{
			"Id":                     nextID,
			"MasterEquipmentId":      masterID,
			"MaxLevel":               maxLv,
			"CurrentLevel":           1,
			"MaxExp":                 maxExp,
			"CurrentExp":             0,
			"MaxBreakLimitCount":     maxBL,
			"break_limit":            initBL,
			"OwnerCharacterCategory": 0,
			"OwnerCharacterId":       nil,
			"currentEnchantId":       nil,
			"previewEnchantId":       nil,
			"HasLocked":              false,
			"DateOfAcquisition":      now,
			"statusList": []any{
				map[string]any{
					"type":                     1,
					"Hp":                       baseStatus["Hp"],
					"PhysicalAttack":           baseStatus["PhysicalAttack"],
					"PhysicalDefence":          baseStatus["PhysicalDefence"],
					"MagicalAttack":            baseStatus["MagicalAttack"],
					"MagicalDefence":           baseStatus["MagicalDefence"],
					"Technique":                baseStatus["Technique"],
					"PhysicalAndMagicalAttack": 0,
				},
				map[string]any{"type": 2, "Hp": 0, "PhysicalAttack": 0, "PhysicalDefence": 0, "MagicalAttack": 0, "MagicalDefence": 0, "Technique": 0, "PhysicalAndMagicalAttack": 0},
				map[string]any{"type": 3, "Hp": 0, "PhysicalAttack": 0, "PhysicalDefence": 0, "MagicalAttack": 0, "MagicalDefence": 0, "Technique": 0, "PhysicalAndMagicalAttack": 0},
			},
			"enchantList": []any{},
		})
		nextID++
	}
	il["EquipmentList"] = eqList
}

var engageDefaultCosts = []struct {
	ItemID string
	Count  int
}{
	{"Item_Engage_Material_01", 825},
	{"Item_Engage_Material_02", 825},
	{"Item_Engage_Material_03", 825},
	{"Item_Engage_Material_04", 730},
	{"Item_Engage_Material_05", 120},
	{"Item_Engage_Material_06", 120},
}

func soldierTypeName(st int) string {
	switch st {
	case 1:
		return "Soldier"
	case 2:
		return "Lancer"
	case 3:
		return "Rider"
	case 4:
		return "Aerial"
	case 5:
		return "Saint"
	case 6:
		return "Sorcerer"
	case 7:
		return "Shooter"
	case 8:
		return "Assassin"
	default:
		return "Soldier"
	}
}

func (gs *GameState) characterSoldierTypeLocked(cid string) int {
	if gs.StatusTables != nil {
		if curve, ok := gs.StatusTables.Chars[cid]; ok && curve.SoldierType > 0 {
			return curve.SoldierType
		}
	}
	return 1
}

// checkAndConsumeGrowthCostLocked atomically validates & consumes a growth_rules cost object ({gold:[...], tags:[...]}).
func (gs *GameState) checkAndConsumeGrowthCostLocked(costObj map[string]any) (bool, string) {
	if len(costObj) == 0 || !gs.isFreshModeLocked() {
		return true, ""
	}
	type consumePlan struct {
		ItemID string
		Count  int
	}
	planned := make([]consumePlan, 0, 8)
	usedByItem := map[string]int{}
	available := func(iid string) int {
		rem := gs.itemAmountLocked(iid) - usedByItem[iid]
		if rem < 0 {
			return 0
		}
		return rem
	}

	if goldArr, ok := costObj["gold"].([]any); ok {
		for _, g := range goldArr {
			gm, ok2 := g.(map[string]any)
			if !ok2 {
				continue
			}
			iid := strField(gm, "item_id")
			cnt := toInt(gm["count"], 0)
			if iid == "" || cnt <= 0 {
				continue
			}
			if available(iid) < cnt {
				return false, "insufficient currency: " + iid
			}
			usedByItem[iid] += cnt
			planned = append(planned, consumePlan{ItemID: iid, Count: cnt})
		}
	}
	if tagArr, ok := costObj["tags"].([]any); ok {
		for _, t := range tagArr {
			tm, ok2 := t.(map[string]any)
			if !ok2 {
				continue
			}
			need := toInt(tm["count"], 0)
			if need <= 0 {
				continue
			}
			cands, _ := tm["candidates"].([]any)
			rem := need
			for _, c := range cands {
				if rem <= 0 {
					break
				}
				cm, ok3 := c.(map[string]any)
				if !ok3 {
					continue
				}
				iid := strField(cm, "item_id")
				if iid == "" {
					continue
				}
				avail := available(iid)
				if avail <= 0 {
					continue
				}
				take := avail
				if take > rem {
					take = rem
				}
				usedByItem[iid] += take
				planned = append(planned, consumePlan{ItemID: iid, Count: take})
				rem -= take
			}
			if rem > 0 {
				return false, "insufficient material for tag: " + strField(tm, "cost_tag")
			}
		}
	}
	for _, pl := range planned {
		gs.consumeItemLocked(pl.ItemID, pl.Count)
	}
	return true, ""
}

func (gs *GameState) characterBreakLimitCostLocked(ch map[string]any, isSupp bool, nextBL int) (string, int) {
	cid := strField(ch, "master_character_id")
	fragID, _ := gs.fragmentForDuplicateCharLocked(cid)
	if fragID == "" {
		if frags, ok := gs.Catalog["fragments"].(map[string]any); ok {
			if byChar, ok2 := frags["by_char"].(map[string]any); ok2 {
				fragID = strField(byChar, cid)
			}
		}
	}
	unitType := 1
	if isSupp {
		unitType = 2
	}
	_, _, rar := gs.charCatalogEntryLocked(cid)
	if rar < 1 {
		rar = 1
	}
	if rar > 4 {
		rar = 4
	}
	cost := 0
	if gr, ok := gs.Catalog["growth_rules"].(map[string]any); ok {
		if cbl, ok2 := gr["character_break_limit"].(map[string]any); ok2 {
			if tbl, ok3 := cbl[fmt.Sprintf("%d_%d", unitType, rar)].(map[string]any); ok3 {
				cost = toInt(tbl[strconv.Itoa(nextBL)], 0)
			}
		}
	}
	return fragID, cost
}

func (gs *GameState) fragmentExchangeRateLocked(itemID string) int {
	rar := 4
	if frags, ok := gs.Catalog["fragments"].(map[string]any); ok {
		if byChar, ok2 := frags["by_char"].(map[string]any); ok2 {
			for cid, fid := range byChar {
				if fs, ok3 := fid.(string); ok3 && fs == itemID {
					_, _, r := gs.charCatalogEntryLocked(cid)
					if r > 0 {
						rar = r
					}
					break
				}
			}
		}
	}
	if gr, ok := gs.Catalog["growth_rules"].(map[string]any); ok {
		if fe, ok2 := gr["fragment_exchange"].(map[string]any); ok2 {
			if rate := toInt(fe[strconv.Itoa(rar)], 0); rate > 0 {
				return rate
			}
		}
	}
	if rar >= 4 {
		return 30
	}
	if rar == 3 {
		return 10
	}
	return 1
}

func boardGameDiceItemID(bgID string, isLimited bool) string {
	prefix := "Item_Dice_Regular"
	if isLimited {
		prefix = "Item_Dice_Limited"
	}
	if strings.HasPrefix(bgID, "BoardGame_") {
		suffix := strings.TrimPrefix(bgID, "BoardGame_")
		compact := strings.ReplaceAll(suffix, "_", "")
		if len(compact) == 6 {
			if compact == "202408" {
				return prefix
			}
			return prefix + "_" + compact
		}
	}
	return prefix
}

func strSliceFromAny(v any) []string {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, it := range arr {
		if s, ok := it.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}

func (gs *GameState) resolveGachaGroupAndTableLocked(groupID, gachaOrTableID string) (string, string) {
	resolvedGroup := groupID
	resolvedFT := gachaOrTableID
	if gachaOrTableID != "" {
		if m, ok := gs.Catalog["gacha_id_to_first_table"].(map[string]any); ok {
			if ft, ok := m[gachaOrTableID].(string); ok && ft != "" {
				resolvedFT = ft
			}
		}
		if resolvedGroup == "" {
			if m, ok := gs.Catalog["gacha_id_to_group"].(map[string]any); ok {
				if g, ok := m[gachaOrTableID].(string); ok && g != "" {
					resolvedGroup = g
				}
			}
		}
		if resolvedGroup == "" {
			if m, ok := gs.Catalog["first_table_to_group"].(map[string]any); ok {
				for _, cand := range []string{resolvedFT, gachaOrTableID, strings.TrimPrefix(resolvedFT, "First_"), "First_" + strings.TrimPrefix(resolvedFT, "First_")} {
					if g, ok := m[cand].(string); ok && g != "" {
						resolvedGroup = g
						break
					}
				}
			}
		}
	}
	if resolvedFT == "" && resolvedGroup != "" {
		if spm, ok := gs.Catalog["select_pick_meta"].(map[string]any); ok {
			if meta, ok := spm[resolvedGroup].(map[string]any); ok {
				if ft, ok := meta["first_table_id"].(string); ok && ft != "" {
					resolvedFT = ft
				}
			}
		}
	}
	return resolvedGroup, resolvedFT
}

func (gs *GameState) isSelectPickBannerLocked(groupID string) bool {
	if groupID == "" {
		return false
	}
	if spm, ok := gs.Catalog["select_pick_meta"].(map[string]any); ok {
		_, exists := spm[groupID]
		return exists
	}
	return false
}

func (gs *GameState) selectedPickCharsLocked(groupID string) []string {
	if groupID == "" {
		return nil
	}
	res := gs.resultMapLocked()
	selArr, ok := res["UserAssetSelectPickCharacterList"].([]any)
	if !ok {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	add := func(cid string) {
		if cid != "" && !seen[cid] {
			seen[cid] = true
			out = append(out, cid)
		}
	}
	for _, it := range selArr {
		m, ok := it.(map[string]any)
		if !ok || (m["gacha_group_id"] != groupID && m["GachaGroupId"] != groupID) {
			continue
		}
		if cid, ok := m["master_character_id"].(string); ok {
			add(cid)
		}
		for _, cid := range strSliceFromAny(m["master_character_id_list"]) {
			add(cid)
		}
		for _, cid := range strSliceFromAny(m["user_select_character_list"]) {
			add(cid)
		}
	}
	return out
}

func lotteryTypeForSelection(nMain, nSupp, selectLimit int) (int, string) {
	switch {
	case nMain >= 1 && nSupp >= 1:
		return 1, "MainSupport"
	case nMain >= 2:
		return 2, "MainMain"
	case nSupp >= 2:
		return 3, "SupportSupport"
	case nMain == 1:
		return 4, "Main"
	case nSupp == 1:
		return 5, "Support"
	case selectLimit == 1:
		return 4, "Main"
	default:
		return 2, "MainMain"
	}
}

func toFloat64(v any, def float64) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case int:
		return float64(x)
	case int64:
		return float64(x)
	case string:
		if f, err := strconv.ParseFloat(strings.TrimSpace(x), 64); err == nil {
			return f
		}
	}
	return def
}

// computeSelectPickRateTableLocked dynamically computes exact SelectPick per-character rates and LotteryType
// from the player's current UserAssetSelectPickCharacterList, preserving authentic limited/captured character rosters
// and matching official master_gacha.providing_ratio_display_parts.
func (gs *GameState) computeSelectPickRateTableLocked(groupID, firstTableID string) ([]rateEntry, int) {
	selectLimit := 2
	var meta map[string]any
	if spm, ok := gs.Catalog["select_pick_meta"].(map[string]any); ok {
		if m, ok := spm[groupID].(map[string]any); ok {
			meta = m
			if sl := toInt(m["select_limit"], 0); sl > 0 {
				selectLimit = sl
			}
		}
	}

	selected := gs.selectedPickCharsLocked(groupID)
	puSet := make(map[string]bool, len(selected))
	nMain, nSupp := 0, 0
	for _, cid := range selected {
		puSet[cid] = true
		if gs.isSupportCharLocked(cid) {
			nSupp++
		} else {
			nMain++
		}
	}
	lotteryType, ltName := lotteryTypeForSelection(nMain, nSupp, selectLimit)

	// Build authentic character roster across all 6 display parts buckets (ignoring any capturer's old is_pickup).
	var ssrMain, ssrSupp, srMain, srSupp, rMain, rSupp []string
	seenSSRM, seenSSRS := map[string]bool{}, map[string]bool{}
	seenSRM, seenSRS := map[string]bool{}, map[string]bool{}
	seenRM, seenRS := map[string]bool{}, map[string]bool{}

	addChar := func(cid string, rar int) {
		if cid == "" || gs.isNonGachaCharLocked(cid) {
			return
		}
		isSupp := gs.isSupportCharLocked(cid)
		switch {
		case rar == 4:
			if isSupp {
				if !seenSSRS[cid] {
					seenSSRS[cid] = true
					ssrSupp = append(ssrSupp, cid)
				}
			} else {
				if !seenSSRM[cid] {
					seenSSRM[cid] = true
					ssrMain = append(ssrMain, cid)
				}
			}
		case rar == 3:
			if isSupp {
				if !seenSRS[cid] {
					seenSRS[cid] = true
					srSupp = append(srSupp, cid)
				}
			} else {
				if !seenSRM[cid] {
					seenSRM[cid] = true
					srMain = append(srMain, cid)
				}
			}
		default:
			if isSupp {
				if !seenRS[cid] {
					seenRS[cid] = true
					rSupp = append(rSupp, cid)
				}
			} else {
				if !seenRM[cid] {
					seenRM[cid] = true
					rMain = append(rMain, cid)
				}
			}
		}
	}

	// 1. Prefer exact captured ratio table roster (preserves seasonal limited rosters like SelectPick00122)
	if gs.GachaRatios != nil && firstTableID != "" {
		baseFT := strings.TrimPrefix(firstTableID, "First_")
		for _, candKey := range []string{firstTableID, "First_" + baseFT, baseFT} {
			if rawEntry, ok := gs.GachaRatios[candKey].(map[string]any); ok {
				if arr, ok := rawEntry["items"].([]any); ok && len(arr) > 0 {
					for _, it := range arr {
						m, ok := it.(map[string]any)
						if !ok {
							continue
						}
						fmtM, _ := m["item_format"].(map[string]any)
						cid, _ := fmtM["master_id"].(string)
						if cid == "" || gs.isNonGachaCharLocked(cid) {
							continue
						}
						pt := toInt(m["gacha_display_parts_type"], 31)
						addChar(cid, rarityFromDisplayPartsType(pt))
					}
					break
				}
			}
		}
	}

	// 2. Always union player's selected chars + official select_pick_character_list candidates
	for _, cid := range selected {
		addChar(cid, 4)
	}
	if meta != nil {
		for _, cid := range strSliceFromAny(meta["candidates"]) {
			addChar(cid, 4)
		}
	}

	// 3. Fill any missing buckets (or ensure >=1 non-pickup SSR on both Main & Support sides) from gacha_pools
	if gp, ok := gs.Catalog["gacha_pools"].(map[string]any); ok {
		if entry, ok := gp[groupID].(map[string]any); ok {
			if len(ssrMain) < nMain+1 || len(ssrSupp) < nSupp+1 {
				for _, cid := range strSliceFromAny(entry["ssr"]) {
					addChar(cid, 4)
				}
			}
			if len(srMain) == 0 && len(srSupp) == 0 {
				for _, cid := range strSliceFromAny(entry["sr"]) {
					addChar(cid, 3)
				}
			}
			if len(rMain) == 0 && len(rSupp) == 0 {
				for _, cid := range strSliceFromAny(entry["r"]) {
					addChar(cid, 2)
				}
			}
		}
	}

	// 4. Defensive global fallback if any tier or non-pickup side is still missing
	if glob, ok := gs.Catalog["global_pools"].(map[string]any); ok {
		if len(ssrMain) < nMain+1 || len(ssrSupp) < nSupp+1 {
			for _, cid := range strSliceFromAny(glob["ssr"]) {
				addChar(cid, 4)
			}
		}
		if len(srMain) == 0 || len(srSupp) == 0 {
			for _, cid := range strSliceFromAny(glob["sr"]) {
				addChar(cid, 3)
			}
		}
		if len(rMain) == 0 || len(rSupp) == 0 {
			for _, cid := range strSliceFromAny(glob["r"]) {
				addChar(cid, 2)
			}
		}
	}

	// Resolve official display_parts target percentages for the active LotteryType
	var ssrM, ssrS, srM, srS, rM, rS float64
	switch ltName {
	case "Main":
		ssrM, ssrS = 2.7, 1.3
	case "Support":
		ssrM, ssrS = 1.3, 2.7
	case "MainSupport":
		ssrM, ssrS = 2.0, 2.0
	case "SupportSupport":
		ssrM, ssrS = 0.8, 3.2
	default: // MainMain
		ssrM, ssrS = 3.2, 0.8
	}
	srM, srS = 11.0, 11.0
	rM, rS = 37.0, 37.0
	if meta != nil {
		if dpAll, ok := meta["display_parts"].(map[string]any); ok {
			if dp, ok := dpAll[ltName].(map[string]any); ok {
				if v := toFloat64(dp["ssr_m"], 0); v > 0 {
					ssrM = v
				}
				if v := toFloat64(dp["ssr_s"], 0); v > 0 {
					ssrS = v
				}
				if v := toFloat64(dp["sr_m"], 0); v > 0 {
					srM = v
				}
				if v := toFloat64(dp["sr_s"], 0); v > 0 {
					srS = v
				}
				if v := toFloat64(dp["r_m"], 0); v > 0 {
					rM = v
				}
				if v := toFloat64(dp["r_s"], 0); v > 0 {
					rS = v
				}
			}
		}
	}

	// Partition SSR Main & Support into player's selected pickups vs non-pickups
	var puMain, npuMain, puSupp, npuSupp []string
	for _, cid := range ssrMain {
		if puSet[cid] {
			puMain = append(puMain, cid)
		} else {
			npuMain = append(npuMain, cid)
		}
	}
	for _, cid := range ssrSupp {
		if puSet[cid] {
			puSupp = append(puSupp, cid)
		} else {
			npuSupp = append(npuSupp, cid)
		}
	}

	out := make([]rateEntry, 0, len(ssrMain)+len(ssrSupp)+len(srMain)+len(srSupp)+len(rMain)+len(rSupp))
	if len(puMain) == 0 && len(puSupp) == 0 {
		if len(ssrMain) > 0 {
			each := ssrM / float64(len(ssrMain))
			for _, cid := range ssrMain {
				out = append(out, rateEntry{CharID: cid, Rarity: 4, IsPickup: false, Pct: each})
			}
		}
		if len(ssrSupp) > 0 {
			each := ssrS / float64(len(ssrSupp))
			for _, cid := range ssrSupp {
				out = append(out, rateEntry{CharID: cid, Rarity: 4, IsPickup: false, Pct: each})
			}
		}
	} else {
		var puMainEach, puSuppEach, npuMTot, npuSTot float64
		switch {
		case len(puMain) > 0 && len(puSupp) == 0:
			if len(npuSupp) > 0 {
				npuSTot = ssrS
			}
			if len(npuMain) > 0 {
				if ssrM > ssrS && ssrS > 0 {
					npuMTot = ssrS
				} else {
					npuMTot = ssrM * 0.40
				}
			}
			puMainEach = (ssrM - npuMTot) / float64(len(puMain))
		case len(puMain) == 0 && len(puSupp) > 0:
			if len(npuMain) > 0 {
				npuMTot = ssrM
			}
			if len(npuSupp) > 0 {
				if ssrS > ssrM && ssrM > 0 {
					npuSTot = ssrM
				} else {
					npuSTot = ssrS * 0.40
				}
			}
			puSuppEach = (ssrS - npuSTot) / float64(len(puSupp))
		default:
			totSSR := ssrM + ssrS
			baseNpu := totSSR * 0.20
			if len(npuMain) > 0 {
				if ssrM > baseNpu && baseNpu > 0 {
					npuMTot = baseNpu
				} else {
					npuMTot = ssrM * 0.40
				}
			}
			if len(npuSupp) > 0 {
				if ssrS > baseNpu && baseNpu > 0 {
					npuSTot = baseNpu
				} else {
					npuSTot = ssrS * 0.40
				}
			}
			puMainEach = (ssrM - npuMTot) / float64(len(puMain))
			puSuppEach = (ssrS - npuSTot) / float64(len(puSupp))
		}
		for _, cid := range puMain {
			out = append(out, rateEntry{CharID: cid, Rarity: 4, IsPickup: true, Pct: puMainEach})
		}
		for _, cid := range puSupp {
			out = append(out, rateEntry{CharID: cid, Rarity: 4, IsPickup: true, Pct: puSuppEach})
		}
		if len(npuMain) > 0 {
			each := npuMTot / float64(len(npuMain))
			for _, cid := range npuMain {
				out = append(out, rateEntry{CharID: cid, Rarity: 4, IsPickup: false, Pct: each})
			}
		}
		if len(npuSupp) > 0 {
			each := npuSTot / float64(len(npuSupp))
			for _, cid := range npuSupp {
				out = append(out, rateEntry{CharID: cid, Rarity: 4, IsPickup: false, Pct: each})
			}
		}
	}

	if len(srMain) > 0 {
		each := srM / float64(len(srMain))
		for _, cid := range srMain {
			out = append(out, rateEntry{CharID: cid, Rarity: 3, IsPickup: false, Pct: each})
		}
	}
	if len(srSupp) > 0 {
		each := srS / float64(len(srSupp))
		for _, cid := range srSupp {
			out = append(out, rateEntry{CharID: cid, Rarity: 3, IsPickup: false, Pct: each})
		}
	}
	if len(rMain) > 0 {
		each := rM / float64(len(rMain))
		for _, cid := range rMain {
			out = append(out, rateEntry{CharID: cid, Rarity: 2, IsPickup: false, Pct: each})
		}
	}
	if len(rSupp) > 0 {
		each := rS / float64(len(rSupp))
		for _, cid := range rSupp {
			out = append(out, rateEntry{CharID: cid, Rarity: 2, IsPickup: false, Pct: each})
		}
	}
	return out, lotteryType
}

func (gs *GameState) resolveBannerPoolsLocked(groupID, gachaID string) (pickups, ssr, sr, rPool []string) {
	groupID, _ = gs.resolveGachaGroupAndTableLocked(groupID, gachaID)
	isSP := gs.isSelectPickBannerLocked(groupID)
	filterEligible := func(src []string) []string {
		if len(src) == 0 {
			return nil
		}
		out := make([]string, 0, len(src))
		for _, c := range src {
			if c != "" && !gs.isNonGachaCharLocked(c) {
				out = append(out, c)
			}
		}
		return out
	}
	explicitSSROnly := false
	if gp, ok := gs.Catalog["gacha_pools"].(map[string]any); ok {
		if entry, ok := gp[groupID].(map[string]any); ok {
			if !isSP {
				pickups = filterEligible(strSliceFromAny(entry["pickups"]))
			}
			ssr = filterEligible(strSliceFromAny(entry["ssr"]))
			sr = filterEligible(strSliceFromAny(entry["sr"]))
			rPool = filterEligible(strSliceFromAny(entry["r"]))
			if len(ssr) > 0 && len(sr) == 0 && len(rPool) == 0 {
				explicitSSROnly = true
			}
		}
	}
	// Check user's selected PickUp characters for this banner (flat TemporaryUserSelectCharacterList[] + legacy fallback)
	seenPu := make(map[string]bool, len(pickups))
	for _, c := range pickups {
		seenPu[c] = true
	}
	seenSSR := make(map[string]bool, len(ssr))
	for _, c := range ssr {
		seenSSR[c] = true
	}
	addSelected := func(cid string) {
		if cid == "" || gs.isNonGachaCharLocked(cid) {
			return
		}
		if !seenPu[cid] {
			seenPu[cid] = true
			pickups = append(pickups, cid)
		}
		if !seenSSR[cid] {
			seenSSR[cid] = true
			ssr = append(ssr, cid)
		}
	}
	res := gs.resultMapLocked()
	if selArr, ok := res["UserAssetSelectPickCharacterList"].([]any); ok {
		for _, it := range selArr {
			if m, ok := it.(map[string]any); ok {
				if m["gacha_group_id"] == groupID || m["GachaGroupId"] == groupID {
					if cid, ok := m["master_character_id"].(string); ok && cid != "" {
						addSelected(cid)
					}
					for _, cid := range strSliceFromAny(m["master_character_id_list"]) {
						addSelected(cid)
					}
					for _, cid := range strSliceFromAny(m["user_select_character_list"]) {
						addSelected(cid)
					}
				}
			}
		}
	}
	// Global rarity fallbacks (preserve SSR-only banners without injecting SR/R!)
	if glob, ok := gs.Catalog["global_pools"].(map[string]any); ok {
		if len(ssr) == 0 {
			ssr = filterEligible(strSliceFromAny(glob["ssr"]))
		}
		if !explicitSSROnly {
			if len(sr) == 0 {
				sr = filterEligible(strSliceFromAny(glob["sr"]))
			}
			if len(rPool) == 0 {
				rPool = filterEligible(strSliceFromAny(glob["r"]))
			}
		}
	}
	if len(ssr) == 0 {
		if mm, ok := gs.Catalog["main_chars"].(map[string]any); ok {
			for k := range mm {
				if !gs.isNonGachaCharLocked(k) {
					ssr = append(ssr, k)
				}
			}
		}
	}
	if !explicitSSROnly {
		if len(sr) == 0 {
			sr = ssr
		}
		if len(rPool) == 0 {
			rPool = sr
		}
	}
	return
}

func rarityFromDisplayPartsType(pt int) int {
	switch {
	case pt >= 41 && pt <= 44:
		return 5
	case pt >= 31 && pt <= 34:
		return 4
	case pt >= 21 && pt <= 24:
		return 3
	case pt >= 11 && pt <= 14:
		return 2
	case pt >= 1 && pt <= 4:
		return 1
	default:
		return 2
	}
}

func (gs *GameState) isNonGachaCharLocked(cid string) bool {
	if cid == "Ch000100101" || cid == "Ch000200102" {
		return true
	}
	if mm, ok := gs.Catalog["main_chars"].(map[string]any); ok {
		if cm, ok := mm[cid].(map[string]any); ok && toInt(cm["rarity"], 4) > 4 {
			return true
		}
	}
	if sm, ok := gs.Catalog["support_chars"].(map[string]any); ok {
		if cm, ok := sm[cid].(map[string]any); ok && toInt(cm["rarity"], 4) > 4 {
			return true
		}
	}
	return false
}

func (gs *GameState) isSupportCharLocked(cid string) bool {
	if sm, ok := gs.Catalog["support_chars"].(map[string]any); ok {
		_, exists := sm[cid]
		return exists
	}
	return false
}

func displayPartsTypeForChar(rarity int, isSupport bool) int {
	switch {
	case rarity >= 4:
		if isSupport {
			return 32
		}
		return 31
	case rarity == 3:
		if isSupport {
			return 22
		}
		return 21
	default:
		if isSupport {
			return 12
		}
		return 11
	}
}

// sanitizeProvidingRatioItems guarantees the Unity ProvidingRatioOverviewPartsBehaviour.Initialize() invariant:
// whenever any item has is_pickup=true, both non-pickup SSR Main (31) and non-pickup SSR Support (32) MUST be non-empty,
// otherwise Unity calls Single.Parse(null) and permanently freezes ResourceCache.Update().
func sanitizeProvidingRatioItems(items []any) []any {
	if len(items) == 0 {
		return items
	}
	// Strip non-gacha Rarity=6 starters (Ch000100101 / Ch000200102) defensively
	filtered := make([]any, 0, len(items))
	for _, it := range items {
		if m, ok := it.(map[string]any); ok {
			if fmtM, ok2 := m["item_format"].(map[string]any); ok2 {
				if cid, _ := fmtM["master_id"].(string); cid == "Ch000100101" || cid == "Ch000200102" {
					continue
				}
			}
		}
		filtered = append(filtered, it)
	}
	items = filtered
	if len(items) == 0 {
		return items
	}
	hasPickup := false
	nonPickup31 := 0
	nonPickup32 := 0
	for _, it := range items {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		isPu, _ := m["is_pickup"].(bool)
		pt := toInt(m["gacha_display_parts_type"], 0)
		if isPu {
			hasPickup = true
		} else if pt == 31 {
			nonPickup31++
		} else if pt == 32 {
			nonPickup32++
		}
	}
	if !hasPickup || (nonPickup31 > 0 && nonPickup32 > 0) {
		return items
	}
	out := make([]any, len(items))
	for i, it := range items {
		m, ok := it.(map[string]any)
		if !ok {
			out[i] = it
			continue
		}
		cp := make(map[string]any, len(m))
		for k, v := range m {
			cp[k] = v
		}
		cp["is_pickup"] = false
		out[i] = cp
	}
	return out
}

type rateEntry struct {
	CharID   string
	Rarity   int // 4=SSR, 3=SR, 2=R
	IsPickup bool
	Pct      float64 // percentage 0..100
}

// computeBannerRateTableLocked computes exact per-character probability percentages shared between
// /v1/master/load_gacha_providing_ratio* and /v1/gacha/roll so displayed rates match real roll odds.
func (gs *GameState) computeBannerRateTableLocked(groupID, gachaOrTableID string) []rateEntry {
	resolvedGroup, resolvedFT := gs.resolveGachaGroupAndTableLocked(groupID, gachaOrTableID)

	// 0. SelectPick banners ALWAYS dynamically reflect the player's current UserAssetSelectPickCharacterList!
	if gs.isSelectPickBannerLocked(resolvedGroup) {
		entries, _ := gs.computeSelectPickRateTableLocked(resolvedGroup, resolvedFT)
		return entries
	}

	// 1. If an exact live-captured ratio table exists for this firstTableId, derive weights directly from it
	if gs.GachaRatios != nil && resolvedFT != "" {
		baseFT := strings.TrimPrefix(resolvedFT, "First_")
		for _, candKey := range []string{resolvedFT, "First_" + baseFT, baseFT} {
			if rawEntry, ok := gs.GachaRatios[candKey].(map[string]any); ok {
				if arr, ok := rawEntry["items"].([]any); ok && len(arr) > 0 {
					out := make([]rateEntry, 0, len(arr))
					for _, it := range arr {
						m, ok := it.(map[string]any)
						if !ok {
							continue
						}
						fmtM, _ := m["item_format"].(map[string]any)
						cid, _ := fmtM["master_id"].(string)
						if cid == "" || gs.isNonGachaCharLocked(cid) {
							continue
						}
						pct := 0.0
						if s, ok := m["providing_ratio"].(string); ok {
							if v, err := strconv.ParseFloat(strings.TrimSpace(s), 64); err == nil {
								pct = v
							}
						}
						pt := toInt(m["gacha_display_parts_type"], 31)
						rar := rarityFromDisplayPartsType(pt)
						isPu, _ := m["is_pickup"].(bool)
						out = append(out, rateEntry{CharID: cid, Rarity: rar, IsPickup: isPu, Pct: pct})
					}
					if len(out) > 0 {
						return out
					}
				}
			}
		}
	}

	// 2. Authoritative unified rate profile from game_catalog.json["gacha_rate_profiles"]
	//    (identical single source of truth used to synthesize master_load_*.json providing_ratio_display_parts)
	pickups, ssr, sr, rPool := gs.resolveBannerPoolsLocked(groupID, gachaOrTableID)
	puSet := make(map[string]bool, len(pickups))
	for _, c := range pickups {
		puSet[c] = true
	}
	var srMain, srSupp, rMain, rSupp []string
	for _, c := range sr {
		if gs.isSupportCharLocked(c) {
			srSupp = append(srSupp, c)
		} else {
			srMain = append(srMain, c)
		}
	}
	for _, c := range rPool {
		if gs.isSupportCharLocked(c) {
			rSupp = append(rSupp, c)
		} else {
			rMain = append(rMain, c)
		}
	}
	appendRoleSplit := func(out []rateEntry, rar int, mainList, suppList []string, mPct, sPct float64) []rateEntry {
		if len(mainList) == 0 && len(suppList) > 0 {
			sPct += mPct
			mPct = 0
		} else if len(mainList) > 0 && len(suppList) == 0 {
			mPct += sPct
			sPct = 0
		}
		if len(mainList) > 0 && mPct > 0 {
			each := mPct / float64(len(mainList))
			for _, c := range mainList {
				out = append(out, rateEntry{CharID: c, Rarity: rar, IsPickup: puSet[c], Pct: each})
			}
		}
		if len(suppList) > 0 && sPct > 0 {
			each := sPct / float64(len(suppList))
			for _, c := range suppList {
				out = append(out, rateEntry{CharID: c, Rarity: rar, IsPickup: puSet[c], Pct: each})
			}
		}
		return out
	}

	if profiles, ok := gs.Catalog["gacha_rate_profiles"].(map[string]any); ok {
		if rp, ok := profiles[resolvedGroup].(map[string]any); ok {
			puWeights, _ := rp["pu_weights"].(map[string]any)
			nonPuM := toFloat64(rp["non_pu_ssr_m"], 0)
			nonPuS := toFloat64(rp["non_pu_ssr_s"], 0)
			srM := toFloat64(rp["sr_m"], 0)
			srS := toFloat64(rp["sr_s"], 0)
			rM := toFloat64(rp["r_m"], 0)
			rS := toFloat64(rp["r_s"], 0)

			var puSSR, npuMain, npuSupp []string
			for _, c := range ssr {
				if puSet[c] {
					puSSR = append(puSSR, c)
				} else if gs.isSupportCharLocked(c) {
					npuSupp = append(npuSupp, c)
				} else {
					npuMain = append(npuMain, c)
				}
			}
			// Roll over non-PU SSR quota if one side is absent
			if len(npuMain) == 0 && len(npuSupp) > 0 {
				nonPuS += nonPuM
				nonPuM = 0
			} else if len(npuMain) > 0 && len(npuSupp) == 0 {
				nonPuM += nonPuS
				nonPuS = 0
			}
			extraPerPU := 0.0
			if len(npuMain) == 0 && len(npuSupp) == 0 && len(puSSR) > 0 && (nonPuM+nonPuS) > 0 {
				extraPerPU = (nonPuM + nonPuS) / float64(len(puSSR))
				nonPuM, nonPuS = 0, 0
			}

			out := make([]rateEntry, 0, len(ssr)+len(sr)+len(rPool))
			for _, c := range puSSR {
				w := toFloat64(puWeights[c], 0) + extraPerPU
				if w <= 0 && len(puSSR) > 0 {
					w = toFloat64(rp["ssr_total"], 4.0) / float64(len(puSSR))
				}
				out = append(out, rateEntry{CharID: c, Rarity: 4, IsPickup: true, Pct: w})
			}
			if len(npuMain) > 0 && nonPuM > 0 {
				each := nonPuM / float64(len(npuMain))
				for _, c := range npuMain {
					out = append(out, rateEntry{CharID: c, Rarity: 4, IsPickup: false, Pct: each})
				}
			}
			if len(npuSupp) > 0 && nonPuS > 0 {
				each := nonPuS / float64(len(npuSupp))
				for _, c := range npuSupp {
					out = append(out, rateEntry{CharID: c, Rarity: 4, IsPickup: false, Pct: each})
				}
			}
			out = appendRoleSplit(out, 3, srMain, srSupp, srM, srS)
			out = appendRoleSplit(out, 2, rMain, rSupp, rM, rS)
			if len(out) > 0 {
				return out
			}
		}
	}

	// 3. Official fallback formula if no rate profile exists:
	//    SSR-only pools -> 100.0% SSR; standard pools -> 4.0% SSR (1-PU: 1.0%+1.5%M+1.5%S; 2+ PU: 2.4%+0.8%M+0.8%S; 0-PU: 2.0%M+2.0%S),
	//    22.0% SR (11%M+11%S), 74.0% R (37%M+37%S).
	out := make([]rateEntry, 0, len(ssr)+len(sr)+len(rPool))
	isSSROnly := len(sr) == 0 && len(rPool) == 0
	ssrTotalPct := 4.0
	if isSSROnly {
		ssrTotalPct = 100.0
	}
	if len(ssr) > 0 {
		var puSSR, npuMain, npuSupp []string
		for _, c := range ssr {
			if puSet[c] {
				puSSR = append(puSSR, c)
			} else if gs.isSupportCharLocked(c) {
				npuSupp = append(npuSupp, c)
			} else {
				npuMain = append(npuMain, c)
			}
		}
		var puTot, npuM, npuS float64
		if len(puSSR) > 0 && (len(npuMain) > 0 || len(npuSupp) > 0) {
			if isSSROnly {
				puTot = 60.0
				npuM, npuS = 20.0, 20.0
			} else if len(puSSR) == 1 {
				puTot = 1.0
				npuM, npuS = 1.5, 1.5
			} else {
				puTot = 2.4
				npuM, npuS = 0.8, 0.8
			}
		} else if len(puSSR) > 0 {
			puTot = ssrTotalPct
		} else {
			npuM, npuS = ssrTotalPct/2.0, ssrTotalPct/2.0
		}
		if len(npuMain) == 0 && len(npuSupp) > 0 {
			npuS += npuM
			npuM = 0
		} else if len(npuMain) > 0 && len(npuSupp) == 0 {
			npuM += npuS
			npuS = 0
		}
		if len(puSSR) > 0 && puTot > 0 {
			each := puTot / float64(len(puSSR))
			for _, c := range puSSR {
				out = append(out, rateEntry{CharID: c, Rarity: 4, IsPickup: true, Pct: each})
			}
		}
		if len(npuMain) > 0 && npuM > 0 {
			each := npuM / float64(len(npuMain))
			for _, c := range npuMain {
				out = append(out, rateEntry{CharID: c, Rarity: 4, IsPickup: false, Pct: each})
			}
		}
		if len(npuSupp) > 0 && npuS > 0 {
			each := npuS / float64(len(npuSupp))
			for _, c := range npuSupp {
				out = append(out, rateEntry{CharID: c, Rarity: 4, IsPickup: false, Pct: each})
			}
		}
	}
	if !isSSROnly {
		out = appendRoleSplit(out, 3, srMain, srSupp, 11.0, 11.0)
		out = appendRoleSplit(out, 2, rMain, rSupp, 37.0, 37.0)
	}
	return out
}

func sampleRateTable(entries []rateEntry, minRarity int) (string, bool) {
	total := 0.0
	for _, e := range entries {
		if e.Rarity >= minRarity && e.Pct > 0 {
			total += e.Pct
		}
	}
	if total <= 0 {
		if minRarity > 0 {
			return sampleRateTable(entries, 0)
		}
		return "Ch002700103", false
	}
	r := rand.Float64() * total
	acc := 0.0
	last := entries[0]
	for _, e := range entries {
		if e.Rarity < minRarity || e.Pct <= 0 {
			continue
		}
		last = e
		acc += e.Pct
		if r <= acc {
			return e.CharID, e.IsPickup
		}
	}
	return last.CharID, last.IsPickup
}

func sampleRateTableFiltered(entries []rateEntry, pred func(rateEntry) bool) (string, bool, bool) {
	var matched []rateEntry
	total := 0.0
	for _, e := range entries {
		if pred(e) {
			matched = append(matched, e)
			if e.Pct > 0 {
				total += e.Pct
			}
		}
	}
	if len(matched) == 0 {
		return "", false, false
	}
	if total <= 0 {
		pick := matched[rand.Intn(len(matched))]
		return pick.CharID, pick.IsPickup, true
	}
	r := rand.Float64() * total
	acc := 0.0
	last := matched[0]
	for _, e := range matched {
		if e.Pct <= 0 {
			continue
		}
		last = e
		acc += e.Pct
		if r <= acc {
			return e.CharID, e.IsPickup, true
		}
	}
	return last.CharID, last.IsPickup, true
}

func (gs *GameState) previousGroupRollCountLocked(groupID string) int {
	if groupID == "" {
		return 0
	}
	res := gs.resultMapLocked()
	uaGroups, _ := res["UserAssetGachaGroupList"].([]any)
	gbMap, _ := gs.Catalog["gacha_buttons"].(map[string]any)
	total := 0
	for _, it := range uaGroups {
		m, ok := it.(map[string]any)
		if !ok || strField(m, "gachaGroupId") != groupID {
			continue
		}
		gList, _ := m["gachaList"].([]any)
		for _, gi := range gList {
			gm, ok := gi.(map[string]any)
			if !ok {
				continue
			}
			bList, _ := gm["buttonList"].([]any)
			for _, bi := range bList {
				bm, ok := bi.(map[string]any)
				if !ok {
					continue
				}
				tc := toInt(bm["totalCount"], 0)
				if tc <= 0 {
					continue
				}
				bid := strField(bm, "buttonId")
				rn := 10
				if gbMap != nil {
					if cfg, ok := gbMap[bid].(map[string]any); ok {
						if r := toInt(cfg["roll_number"], 0); r > 0 {
							rn = r
						}
					}
				} else if strings.Contains(bid, "1回") || strings.HasSuffix(bid, "_1") {
					rn = 1
				}
				total += tc * rn
			}
		}
	}
	return total
}

func (gs *GameState) handleGachaRollV2(w http.ResponseWriter, r *http.Request) {
	body := readJSONBody(r)
	groupID := strField(body, "gachaGroupId", "gacha_group_id", "GachaGroupId")
	gachaID := strField(body, "gachaId", "gacha_id", "GachaId")
	buttonID := strField(body, "buttonId", "button_id", "ButtonId")
	appearNum := intField(body, 1, "appearNumber", "appear_number", "AppearNumber")
	tutStage := intField(body, 0, "tutorialProgressType", "tutorial_progress_type")

	gs.mu.Lock()
	// Look up official button pricing & roll count from game_catalog.json -> gacha_buttons
	count := 10
	costItem := ""
	costAmt := 0
	if gbMap, ok := gs.Catalog["gacha_buttons"].(map[string]any); ok {
		if bm, ok2 := gbMap[buttonID].(map[string]any); ok2 {
			if rn := toInt(bm["roll_number"], 0); rn > 0 {
				count = rn
			}
			costItem = strField(bm, "master_id")
			costAmt = toInt(bm["amount"], 0)
		}
	}
	if costItem == "" {
		bLow := strings.ToLower(buttonID)
		if strings.Contains(buttonID, "1回") || strings.Contains(bLow, "single") || strings.HasSuffix(buttonID, "_1") {
			count = 1
		}
	}

	// Enforce confirmed dual-mode gacha pricing:
	//   - full_max: free/unlimited, never deducts.
	//   - fresh: Paid Magic Stone (Item_Stone_Paid) is capped & never deducted;
	//            Free Magic Stone (Item_Stone_Free) & Gacha Tickets are faithfully deducted (error if insufficient).
	if gs.isFreshModeLocked() && costItem != "" && costAmt > 0 && costItem != "Item_Stone_Paid" {
		if !gs.consumeItemLocked(costItem, costAmt) {
			gs.mu.Unlock()
			writeGameAPIError(w, 2001, "insufficient item: "+costItem)
			gs.addLog(r.Method, "/v1/gacha/roll [insufficient "+costItem+"]", 200)
			return
		}
	}

	suppMap, _ := gs.Catalog["support_chars"].(map[string]any)
	tableKey := gachaID
	if tableKey == "" {
		tableKey = groupID
	}
	rateTable := gs.computeBannerRateTableLocked(groupID, tableKey)

	ownedMain := map[string]bool{}
	ownedSupp := map[string]bool{}
	res := gs.resultMapLocked()
	cl, _ := res["CharacterList"].(map[string]any)
	if cl != nil {
		if arr, ok := cl["mainCharacterList"].([]any); ok {
			for _, it := range arr {
				if m, ok := it.(map[string]any); ok {
					if cid, ok := m["master_character_id"].(string); ok {
						ownedMain[cid] = true
					}
				}
			}
		}
		if arr, ok := cl["supportCharacterList"].([]any); ok {
			for _, it := range arr {
				if m, ok := it.(map[string]any); ok {
					if cid, ok := m["master_character_id"].(string); ok {
						ownedSupp[cid] = true
					}
				}
			}
		}
	}

	// Look up official per-banner guarantee rule from game_catalog.json -> gacha_guarantees
	resolvedGroup, _ := gs.resolveGachaGroupAndTableLocked(groupID, tableKey)
	var guarSlotMode, guarRole string
	var guarMinRar int
	var guarUnowned, guarPickupOnly bool
	if ggMap, ok := gs.Catalog["gacha_guarantees"].(map[string]any); ok {
		if gm, ok2 := ggMap[resolvedGroup].(map[string]any); ok2 {
			guarSlotMode = strField(gm, "slot_mode")
			guarRole = strField(gm, "role")
			guarMinRar = toInt(gm["min_rarity"], 4)
			guarUnowned, _ = gm["unowned_first"].(bool)
			guarPickupOnly, _ = gm["pickup_only"].(bool)
		}
	}
	poolPickupSet := map[string]bool{}
	if guarPickupOnly {
		if gpMap, ok := gs.Catalog["gacha_pools"].(map[string]any); ok {
			if pe, ok2 := gpMap[resolvedGroup].(map[string]any); ok2 {
				for _, pc := range strSliceFromAny(pe["pickups"]) {
					if !gs.isNonGachaCharLocked(pc) {
						poolPickupSet[pc] = true
					}
				}
			}
		}
	}
	prevGroupRolls := 0
	if guarSlotMode == "pity_100" {
		prevGroupRolls = gs.previousGroupRollCountLocked(groupID)
	}

	nowSec := time.Now().Unix()
	emissions := make([]map[string]any, 0, count)
	newCharIDs := make([]string, 0, count)
	hasPickup := false
	isTutorialGacha := (groupID == "Other_Tutorial1" || strings.HasPrefix(gachaID, "Other_Tutorial1"))
	if isTutorialGacha {
		setResponseMinRTT(w, gs.TutorialGachaRTT)
	}
	for i := 0; i < count; i++ {
		var cid string
		var isPu bool
		if isTutorialGacha && count >= 10 && i == count-1 {
			// Official Other_Tutorial1 10th slot guarantees featured SR Galahad (Ch002700103),
			// which is also in JoinedReword.csv (Item_rune_master_01 x 5).
			cid, isPu = "Ch002700103", true
		} else {
			triggerGuar := false
			switch guarSlotMode {
			case "all":
				triggerGuar = true
			case "last":
				triggerGuar = (i == count-1)
			case "pity_100":
				triggerGuar = ((prevGroupRolls + i + 1) % 100) == 0
			}
			if triggerGuar {
				basePred := func(e rateEntry) bool {
					if e.Rarity < guarMinRar || gs.isNonGachaCharLocked(e.CharID) {
						return false
					}
					if guarRole == "main" && gs.isSupportCharLocked(e.CharID) {
						return false
					}
					if guarRole == "support" && !gs.isSupportCharLocked(e.CharID) {
						return false
					}
					return true
				}
				picked := false
				if guarPickupOnly {
					if c, pu, ok := sampleRateTableFiltered(rateTable, func(e rateEntry) bool {
						return basePred(e) && (e.IsPickup || poolPickupSet[e.CharID])
					}); ok {
						cid, isPu, picked = c, (pu || poolPickupSet[c]), true
					}
				}
				if !picked && guarUnowned {
					if c, pu, ok := sampleRateTableFiltered(rateTable, func(e rateEntry) bool {
						return basePred(e) && !ownedMain[e.CharID] && !ownedSupp[e.CharID]
					}); ok {
						cid, isPu, picked = c, pu, true
					}
				}
				if !picked {
					if c, pu, ok := sampleRateTableFiltered(rateTable, basePred); ok {
						cid, isPu, picked = c, pu, true
					}
				}
				if !picked {
					// Fallback across global SSR pool matching role if banner rate table somehow lacked role SSRs
					var fallback []rateEntry
					if glob, ok := gs.Catalog["global_pools"].(map[string]any); ok {
						for _, gc := range strSliceFromAny(glob["ssr"]) {
							fallback = append(fallback, rateEntry{CharID: gc, Rarity: 4, Pct: 1.0})
						}
					}
					if c, pu, ok := sampleRateTableFiltered(fallback, basePred); ok {
						cid, isPu, picked = c, pu, true
					}
				}
				if !picked {
					cid, isPu = sampleRateTable(rateTable, guarMinRar)
				}
			} else {
				minRar := 0
				if count >= 10 && i == count-1 {
					minRar = 3 // 10th pull guaranteed SR+
				}
				cid, isPu = sampleRateTable(rateTable, minRar)
			}
		}
		if isPu {
			hasPickup = true
		}

		_, isSupp := suppMap[cid]
		var isNew bool
		if isSupp {
			isNew = !ownedSupp[cid]
			if isNew {
				ownedSupp[cid] = true
				newCharIDs = append(newCharIDs, cid)
				gs.addSupportCharLocked(cid)
			} else if fid, fcnt := gs.fragmentForDuplicateCharLocked(cid); fid != "" && fcnt > 0 {
				gs.addOrIncrementItemLocked(fid, fcnt)
			}
		} else {
			isNew = !ownedMain[cid]
			if isNew {
				ownedMain[cid] = true
				newCharIDs = append(newCharIDs, cid)
				gs.addMainCharLocked(cid)
			} else if fid, fcnt := gs.fragmentForDuplicateCharLocked(cid); fid != "" && fcnt > 0 {
				gs.addOrIncrementItemLocked(fid, fcnt)
			}
		}
		// Official schema: ALL characters (both Main AND Support) use SheetType = 2!
		emissions = append(emissions, map[string]any{
			"SheetType":            2,
			"ItemId":               cid,
			"Value":                1,
			"IsNew":                isNew,
			"EquipmentUserAssetId": 0,
		})
		// Official flat gacha_emission_history entry
		gs.GachaHist = append([]any{map[string]any{
			"gacha_group_id": groupID,
			"sheet_type":     2,
			"master_item_id": cid,
			"amount":         1,
			"created_at":     nowSec,
		}}, gs.GachaHist...)
	}
	if len(gs.GachaHist) > 200 {
		gs.GachaHist = gs.GachaHist[:200]
	}

	// Grant official gacha bonus_reward (e.g. Gacha Medals) from gacha_bonuses
	bonusItems := []map[string]any{}
	if gbBonuses, ok := gs.Catalog["gacha_bonuses"].(map[string]any); ok {
		bKey := gachaID + "|" + buttonID
		if rows, ok2 := gbBonuses[bKey].([]any); ok2 {
			for _, br := range rows {
				if row, ok3 := br.([]any); ok3 && len(row) >= 3 {
					st := toInt(row[0], 1)
					mid, _ := row[1].(string)
					amt := toInt(row[2], 0)
					if mid != "" && amt > 0 {
						bonusItems = append(bonusItems, gs.grantSingleAssetLocked(st, mid, amt)...)
					}
				}
			}
		}
	}
	// Grant official new-character acquisition bonuses in BonusList (matches JP 5.1.0 GachaResultPageBehaviour):
	//   1) GroundRule.csv New_Acquisition_Character_Bonus_FreeGem (50 Free Gems per newly acquired character)
	//      -> Bucket 2 BonusGrantPopup (ItemCategory != 12 && ItemMiddleType != 15)
	//   2) JoinedReword/JoinedReword.csv (Item_rune_master_01 x 5 per newly acquired character)
	//      -> Bucket 3 BonusGrantPopup (ItemCategory == 1 && ItemMiddleType == 15)
	// Both popups are also directly expected by JP 5.1.0 MyPage_Gacha tutorial commands [17] and [19] (CommonOKButton x2).
	if len(newCharIDs) > 0 {
		freeGemPerNew := toInt(gs.Catalog["new_char_bonus_free_gem"], 50)
		if freeGemPerNew > 0 {
			bonusItems = append(bonusItems, gs.grantSingleAssetLocked(1, "Item_Stone_Free", freeGemPerNew*len(newCharIDs))...)
		}
		if jrMap, ok := gs.Catalog["joined_rewards"].(map[string]any); ok {
			for _, cid := range newCharIDs {
				if jre, ok2 := jrMap[cid].(map[string]any); ok2 {
					iid := strField(jre, "item_id")
					amt := toInt(jre["amount"], 0)
					if iid != "" && amt > 0 {
						bonusItems = append(bonusItems, gs.grantSingleAssetLocked(1, iid, amt)...)
					}
				}
			}
		}
	}
	// Safety net for Other_Tutorial1: ensure both BonusGrantPopup buckets (Item_Stone_Free and Item_rune_master_01)
	// are always present even if an unusual save already owned all rolled characters, so MyPage_Gacha [17]/[19] never deadlock.
	if isTutorialGacha {
		hasFreeStone, hasRuneMaster := false, false
		for _, bi := range bonusItems {
			switch strField(bi, "master_id") {
			case "Item_Stone_Free":
				hasFreeStone = true
			case "Item_rune_master_01":
				hasRuneMaster = true
			}
		}
		if !hasFreeStone {
			freeGemPerNew := toInt(gs.Catalog["new_char_bonus_free_gem"], 50)
			if freeGemPerNew <= 0 {
				freeGemPerNew = 50
			}
			bonusItems = append(bonusItems, gs.grantSingleAssetLocked(1, "Item_Stone_Free", freeGemPerNew)...)
		}
		if !hasRuneMaster {
			bonusItems = append(bonusItems, gs.grantSingleAssetLocked(1, "Item_rune_master_01", 5)...)
		}
	}
	bonusListOut := mergeItemFormats(bonusItems)

	// Record UserAssetGachaGroupList roll counts
	uaGroups, _ := res["UserAssetGachaGroupList"].([]any)
	var targetGrp map[string]any
	for _, it := range uaGroups {
		if m, ok := it.(map[string]any); ok && strField(m, "gachaGroupId") == groupID {
			targetGrp = m
			break
		}
	}
	if targetGrp == nil && groupID != "" {
		targetGrp = map[string]any{
			"gachaGroupId":         groupID,
			"lastGachaId":          gachaID,
			"gachaList":            []any{},
			"selectPickResetCount": 0,
		}
		uaGroups = append(uaGroups, targetGrp)
		res["UserAssetGachaGroupList"] = uaGroups
	}
	if targetGrp != nil {
		if gachaID != "" {
			targetGrp["lastGachaId"] = gachaID
		}
		gList, _ := targetGrp["gachaList"].([]any)
		var gEntry map[string]any
		for _, gi := range gList {
			if gm, ok := gi.(map[string]any); ok && strField(gm, "gachaId") == gachaID {
				gEntry = gm
				break
			}
		}
		if gEntry == nil {
			gEntry = map[string]any{
				"gachaId":      gachaID,
				"appearNumber": appearNum,
				"buttonList":   []any{},
			}
			gList = append(gList, gEntry)
			targetGrp["gachaList"] = gList
		}
		bList, _ := gEntry["buttonList"].([]any)
		var bEntry map[string]any
		for _, bi := range bList {
			if bm, ok := bi.(map[string]any); ok && strField(bm, "buttonId") == buttonID {
				bEntry = bm
				break
			}
		}
		if bEntry == nil {
			bEntry = map[string]any{
				"buttonId":       buttonID,
				"totalCount":     0,
				"dailyCount":     0,
				"lastUpdateTime": nowSec,
			}
			bList = append(bList, bEntry)
			gEntry["buttonList"] = bList
		}
		bEntry["totalCount"] = toInt(bEntry["totalCount"], 0) + 1
		bEntry["dailyCount"] = toInt(bEntry["dailyCount"], 0) + 1
		bEntry["lastUpdateTime"] = nowSec
	}

	if tutStage > 0 {
		gs.advanceTutorialStageLocked(tutStage)
	}
	missionProgOut := gs.advanceMissionsOnActionLocked("gacha_roll", groupID, count)
	gs.enforceInfiniteCapsLocked()
	_ = gs.saveUserDataLocked()
	_ = gs.saveGachaHistLocked()
	pa := gs.buildPlayerAllAssetLocked()
	paBytes, _ := marshalJSONLocked(pa)
	paRaw := json.RawMessage(paBytes)
	paidBal, freeBal := gs.stoneBalancesLocked()
	uaGroupsOut := []any{}
	if targetGrp != nil {
		uaGroupsOut = []any{targetGrp}
	}
	raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
		"player_all_asset":       paRaw,
		"bonus_player_all_asset": paRaw,
		"CurrentGachaInfo": map[string]any{
			"GachaGroupId": groupID,
			"AppearNumber": appearNum,
			"GachaId":      gachaID,
			"ButtonId":     buttonID,
			"TryRollCount": count,
			"ForceReset":   false,
		},
		"BonusList": bonusListOut,
		"GachaEmisions": map[string]any{
			"GachaEmissions":            emissions,
			"IsContainsPickUpCharacter": hasPickup,
		},
		"UserAssetGachaGroupList":       uaGroupsOut,
		"UserAssetBoxGachaGroupList":    []any{},
		"isGachaPeriod":                 true,
		"MissionProgressList":           missionProgOut,
		"limited_mission_progress_list": []any{},
		"xgHttpStatus":                  200,
		"platformId":                    "offline",
		"deviceId":                      "offline",
		"ratingId":                      "r18",
		"type":                          "dmm",
		"paymentId":                     "",
		"status":                        "ok",
		"paidStoneBalance":              paidBal,
		"freeStoneBalance":              freeBal,
	}})
	gs.mu.Unlock()

	writeRawJSON(w, 200, raw)
	gs.addLog(r.Method, "/v1/gacha/roll", 200)
}

func (gs *GameState) handleGachaSelectCharacter(w http.ResponseWriter, r *http.Request) {
	body := readJSONBody(r)
	gid := strField(body, "gacha_group_id", "gachaGroupId", "GachaGroupId")
	ids := strSliceFromAny(body["master_character_id_list"])
	if len(ids) == 0 {
		ids = strSliceFromAny(body["masterCharacterIdList"])
	}
	if len(ids) == 0 {
		ids = strSliceFromAny(body["character_id_list"])
	}
	if len(ids) == 0 {
		ids = strSliceFromAny(body["user_select_character_list"])
	}
	if len(ids) == 0 {
		ids = strSliceFromAny(body["userSelectCharacterList"])
	}
	isUpdate := strings.Contains(strings.ToLower(r.URL.Path), "select_character_update")

	gs.mu.Lock()
	res := gs.resultMapLocked()
	arr, _ := res["UserAssetSelectPickCharacterList"].([]any)
	resetCount := 0
	kept := make([]any, 0, len(arr)+len(ids))
	for _, it := range arr {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		if m["gacha_group_id"] == gid || m["GachaGroupId"] == gid {
			if rc := toInt(m["select_pick_reset_count"], 0); rc > resetCount {
				resetCount = rc
			}
			continue
		}
		kept = append(kept, m)
	}
	if isUpdate {
		// SelectPickGachaPopupBehaviour compares afterResetCount == beforeResetCount to confirm
		// the re-selection succeeded and close the popup. Advance monotonically and wrap 998 -> 1
		// so after != before always holds AND count always stays strictly below select_reset_limit (999),
		// granting truly unlimited re-selections forever.
		resetCount++
		if resetCount >= 998 {
			resetCount = 1
		}
	}
	if gid != "" {
		for _, cid := range ids {
			if cid == "" {
				continue
			}
			kept = append(kept, map[string]any{
				"gacha_group_id":          gid,
				"master_character_id":     cid,
				"select_pick_reset_count": resetCount,
			})
		}
	}
	res["UserAssetSelectPickCharacterList"] = kept
	_ = gs.saveUserDataLocked()
	if ids == nil {
		ids = []string{}
	}
	raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
		"gacha_group_id":             gid,
		"user_select_character_list": ids,
		"select_pick_reset_count":    resetCount,
	}})
	gs.mu.Unlock()

	writeRawJSON(w, 200, raw)
	gs.addLog(r.Method, r.URL.Path, 200)
}

func (gs *GameState) handleGachaProvidingRatioV2(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	// Client uses camelCase firstTableId=First_... (verified from IL2CPP string literal #17743)
	tid := q.Get("firstTableId")
	if tid == "" {
		tid = q.Get("first_table_id")
	}
	gid := q.Get("gachaGroupId")
	if gid == "" {
		gid = q.Get("gacha_group_id")
	}
	if tid == "" {
		tid = gid
	}

	gs.mu.RLock()
	resolvedGroup, resolvedFT := gs.resolveGachaGroupAndTableLocked(gid, tid)
	isSelectPick := strings.Contains(strings.ToLower(r.URL.Path), "select_pick") || gs.isSelectPickBannerLocked(resolvedGroup)

	// 0. SelectPick banners MUST dynamically recompute pickups, LotteryType & rates from the player's
	//    current UserAssetSelectPickCharacterList — never return a static capture baked to another account's pick!
	if isSelectPick {
		entries, lotteryType := gs.computeSelectPickRateTableLocked(resolvedGroup, resolvedFT)
		respFT := tid
		if respFT == "" {
			respFT = resolvedFT
		}
		items := make([]any, 0, len(entries))
		for _, e := range entries {
			isSupp := gs.isSupportCharLocked(e.CharID)
			partType := displayPartsTypeForChar(e.Rarity, isSupp)
			items = append(items, map[string]any{
				"gacha_type":               3,
				"first_table_id":           respFT,
				"lottery_type":             lotteryType,
				"gacha_display_parts_type": partType,
				"is_pickup":                e.IsPickup,
				"item_format":              map[string]any{"sheet_type": 2, "master_id": e.CharID, "amount": 1},
				"providing_ratio":          fmt.Sprintf("%.5f", e.Pct),
				"valid_date":               "",
			})
		}
		gs.mu.RUnlock()

		safeItems := sanitizeProvidingRatioItems(items)
		mgOut := map[string]any{
			"providing_ratio_item":             safeItems,
			"select_pick_providing_ratio_item": safeItems,
		}
		writeJSON(w, 200, map[string]any{"result": map[string]any{
			"master_gacha":         mgOut,
			"providing_ratio_list": safeItems,
		}})
		gs.addLog(r.Method, r.URL.Path, 200)
		return
	}

	// 1. Check bundled official live-captured providing ratio tables for non-SelectPick banners (identical on Android & Windows!)
	if gs.GachaRatios != nil && resolvedFT != "" {
		baseFT := strings.TrimPrefix(resolvedFT, "First_")
		for _, key := range []string{resolvedFT, baseFT, "First_" + baseFT} {
			if rawEntry, ok := gs.GachaRatios[key].(map[string]any); ok {
				items, _ := rawEntry["items"].([]any)
				selItems, _ := rawEntry["select_pick_items"].([]any)
				if len(items) > 0 || len(selItems) > 0 {
					gs.mu.RUnlock()
					safeItems := sanitizeProvidingRatioItems(items)
					safeSelItems := sanitizeProvidingRatioItems(selItems)
					mgOut := map[string]any{
						"providing_ratio_item": safeItems,
					}
					if len(safeSelItems) > 0 {
						mgOut["select_pick_providing_ratio_item"] = safeSelItems
					}
					writeJSON(w, 200, map[string]any{"result": map[string]any{
						"master_gacha":         mgOut,
						"providing_ratio_list": safeItems,
					}})
					gs.addLog(r.Method, r.URL.Path, 200)
					return
				}
			}
		}
	}

	// 2. Fallback to disk archive capture (keeping First_ prefix intact and sanitizing before return!)
	if resolvedFT != "" && gs.ArchiveDir != "" {
		baseTid := strings.TrimPrefix(resolvedFT, "First_")
		cands := []string{
			filepath.Join(gs.ArchiveDir, "server_data", "live_api_captures", "gacha_ratios", "ratio_"+resolvedFT+".json"),
			filepath.Join(gs.ArchiveDir, "server_data", "live_api_captures", "gacha_ratios", "ratio_"+baseTid+".json"),
			filepath.Join(gs.ArchiveDir, "server_data", "live_api_captures", "gacha_ratios", resolvedFT+".json"),
		}
		for _, c := range cands {
			if b, err := os.ReadFile(c); err == nil {
				gs.mu.RUnlock()
				var parsed map[string]any
				if json.Unmarshal(b, &parsed) == nil {
					if resObj, ok := parsed["result"].(map[string]any); ok {
						if mgObj, ok := resObj["master_gacha"].(map[string]any); ok {
							if items, ok := mgObj["providing_ratio_item"].([]any); ok {
								mgObj["providing_ratio_item"] = sanitizeProvidingRatioItems(items)
							}
							if selItems, ok := mgObj["select_pick_providing_ratio_item"].([]any); ok {
								mgObj["select_pick_providing_ratio_item"] = sanitizeProvidingRatioItems(selItems)
							}
						}
					}
					writeJSON(w, 200, parsed)
				} else {
					writeRawJSON(w, 200, b)
				}
				gs.addLog(r.Method, r.URL.Path, 200)
				return
			}
		}
	}

	// 3. Unified synthesized table matching computeBannerRateTableLocked (identical odds to handleGachaRollV2)
	entries := gs.computeBannerRateTableLocked(resolvedGroup, resolvedFT)
	items := make([]any, 0, len(entries))
	for _, e := range entries {
		isSupp := gs.isSupportCharLocked(e.CharID)
		partType := displayPartsTypeForChar(e.Rarity, isSupp)
		items = append(items, map[string]any{
			"gacha_type":               1,
			"first_table_id":           tid,
			"gacha_display_parts_type": partType,
			"is_pickup":                e.IsPickup,
			"item_format":              map[string]any{"sheet_type": 2, "master_id": e.CharID, "amount": 1},
			"providing_ratio":          fmt.Sprintf("%.5f", e.Pct),
			"valid_date":               "",
		})
	}
	gs.mu.RUnlock()

	safeItems := sanitizeProvidingRatioItems(items)
	mgOut := map[string]any{"providing_ratio_item": safeItems}
	writeJSON(w, 200, map[string]any{"result": map[string]any{
		"master_gacha":         mgOut,
		"providing_ratio_list": safeItems,
	}})
	gs.addLog(r.Method, r.URL.Path, 200)
}

func (gs *GameState) findCharLocked(cid string, userCharID int) (map[string]any, bool) {
	res := gs.resultMapLocked()
	cl, _ := res["CharacterList"].(map[string]any)
	if cl == nil {
		return nil, false
	}
	for _, pair := range []struct {
		key  string
		supp bool
	}{{"mainCharacterList", false}, {"supportCharacterList", true}} {
		if arr, ok := cl[pair.key].([]any); ok {
			for _, it := range arr {
				if m, ok := it.(map[string]any); ok {
					if (cid != "" && m["master_character_id"] == cid) || (userCharID > 0 && toInt(m["id"], -1) == userCharID) {
						return m, pair.supp
					}
				}
			}
		}
	}
	return nil, false
}

func (gs *GameState) unlockStoriesForCharLocked(cid string) {
	if cid == "" {
		return
	}
	res := gs.resultMapLocked()
	arr, _ := res["UserCharacterStoryList"].([]any)
	existing := map[string]bool{}
	for _, it := range arr {
		if m, ok := it.(map[string]any); ok {
			if sid, ok := m["StoryId"].(string); ok {
				existing[sid] = true
			}
		}
	}
	if cs, ok := gs.Catalog["char_stories"].(map[string]any); ok {
		for _, sid := range strSliceFromAny(cs[cid]) {
			if !existing[sid] {
				arr = append(arr, map[string]any{
					"Id":                850000 + len(arr),
					"PlayerAccountId":   100001,
					"MasterCharacterId": cid,
					"StoryId":           sid,
					"IsRead":            false,
					"IsConfirmed":       true,
				})
				existing[sid] = true
			}
		}
	}
	res["UserCharacterStoryList"] = arr
}

func int64SliceFromAny(v any) []int64 {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]int64, 0, len(arr))
	for _, it := range arr {
		if n := toInt64(it, 0); n > 0 {
			out = append(out, n)
		}
	}
	return out
}

func cloneShallowMap(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	cp := make(map[string]any, len(m))
	for k, v := range m {
		cp[k] = v
	}
	return cp
}

func (gs *GameState) buildTemporaryItemLocked() map[string]any {
	res := gs.resultMapReadLocked()
	allItems := []any{}
	eqList := []any{}
	amList := []any{}
	if res != nil {
		if il, ok := res["ItemList"].(map[string]any); ok && il != nil {
			if v, ok := il["AllItemList"].([]any); ok && v != nil {
				allItems = v
			}
			if v, ok := il["EquipmentList"].([]any); ok && v != nil {
				eqList = v
			}
			if v, ok := il["amulet_list"].([]any); ok && v != nil {
				amList = v
			}
		}
	}
	return map[string]any{
		"AllItemList":   allItems,
		"EquipmentList": eqList,
		"amulet_list":   amList,
	}
}

func (gs *GameState) buildTemporaryCharacterLocked() map[string]any {
	res := gs.resultMapReadLocked()
	mains := []any{}
	supps := []any{}
	voices := []any{}
	stories := []any{}
	if res != nil {
		if cl, ok := res["CharacterList"].(map[string]any); ok && cl != nil {
			if v, ok := cl["mainCharacterList"].([]any); ok && v != nil {
				mains = v
			}
			if v, ok := cl["supportCharacterList"].([]any); ok && v != nil {
				supps = v
			}
			if v, ok := cl["characterProfileVoiceHistoryList"].([]any); ok && v != nil {
				voices = v
			}
			if v, ok := cl["characterTextStoryHistoryList"].([]any); ok && v != nil {
				stories = v
			}
		}
	}
	return map[string]any{
		"mainCharacterList":                mains,
		"supportCharacterList":             supps,
		"characterProfileVoiceHistoryList": voices,
		"characterTextStoryHistoryList":    stories,
	}
}

func (gs *GameState) findMainCharLocked(cid string) map[string]any {
	if cid == "" {
		return nil
	}
	res := gs.resultMapLocked()
	if cl, ok := res["CharacterList"].(map[string]any); ok {
		if arr, ok := cl["mainCharacterList"].([]any); ok {
			for _, it := range arr {
				if m, ok := it.(map[string]any); ok && m["master_character_id"] == cid {
					return m
				}
			}
		}
	}
	return nil
}

func (gs *GameState) findSupportCharLocked(cid string) map[string]any {
	if cid == "" {
		return nil
	}
	res := gs.resultMapLocked()
	if cl, ok := res["CharacterList"].(map[string]any); ok {
		if arr, ok := cl["supportCharacterList"].([]any); ok {
			for _, it := range arr {
				if m, ok := it.(map[string]any); ok && m["master_character_id"] == cid {
					return m
				}
			}
		}
	}
	return nil
}

func (gs *GameState) handleCharacterMutationV2(w http.ResponseWriter, r *http.Request, p string) {
	body := readJSONBody(r)
	cid := strField(body, "characterId", "character_id", "master_character_id", "MasterCharacterId", "master_main_character_id", "masterCharacterId")
	uid := intField(body, 0, "userCharacterId", "user_character_id", "id")

	gs.mu.Lock()
	res := gs.resultMapLocked()

	switch p {
	case "character/favorite":
		// Exact UpdateCharacterFavoriteApi contract:
		// Req:  {"favoriteCharacterIds": string[]}
		// Resp: {"result": string[], "MissionProgressList": []}
		var favOut []string
		if raw, exists := body["favoriteCharacterIds"]; exists {
			favOut = strSliceFromAny(raw)
			if favOut == nil {
				favOut = []string{}
			}
			favAny := make([]any, len(favOut))
			for i, s := range favOut {
				favAny[i] = s
			}
			res["FavoriteUserCharacter"] = favAny
		} else {
			favOut = strSliceFromAny(res["FavoriteUserCharacter"])
			if favOut == nil {
				favOut = []string{}
			}
		}
		_ = gs.saveUserDataLocked()
		raw, _ := marshalJSONLocked(map[string]any{
			"result":              favOut,
			"MissionProgressList": []any{},
		})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "character/link", "character/link_support":
		// Exact LinkCharacterApi contract:
		// Req:  {"mainCharacterMasterId": string|null, "supportCharacterMasterId": string}
		// Resp: {"result": {linkedMainCharacter, forcedMainCharacter, linkedSupportCharacter, forcedSupportCharacter, link_change_list, MissionProgressList, limited_mission_progress_list}}
		// PostRequest calls NullCheck on all 4 character objects and checks .master_character_id != null before importing,
		// so unused slots MUST be {} (not null, and NOT {"master_character_id": ""}).
		suppCID := strField(body, "supportCharacterMasterId", "support_character_id", "supportCharacterId", "master_character_id")
		mainCID := strField(body, "mainCharacterMasterId", "main_character_id", "mainCharacterId", "linked_character_id")

		var linkedMain any = map[string]any{}
		var forcedMain any = map[string]any{}
		var linkedSupp any = map[string]any{}
		var forcedSupp any = map[string]any{}
		linkChanges := []any{}

		suppCh := gs.findSupportCharLocked(suppCID)
		oldMainOfSupp := ""
		if suppCh != nil {
			oldMainOfSupp = strField(suppCh, "LinkedCharacterId")
		}

		if mainCID == "" {
			// Unlink support from its previous main character
			if suppCh != nil {
				suppCh["LinkedCharacterId"] = ""
				suppCh["LinkedCharacterType"] = 0
				linkedSupp = suppCh
			}
			if oldMainOfSupp != "" {
				if oldMC := gs.findMainCharLocked(oldMainOfSupp); oldMC != nil {
					linkedMain = oldMC
				}
				linkChanges = append(linkChanges, map[string]any{
					"main_character_id":    oldMainOfSupp,
					"support_character_id": "",
				})
			}
		} else {
			// Check if target main currently has a different support linked -> displace it into forcedSupportCharacter
			if cl, ok := res["CharacterList"].(map[string]any); ok {
				if arr, ok := cl["supportCharacterList"].([]any); ok {
					for _, it := range arr {
						if sm, ok := it.(map[string]any); ok {
							if strField(sm, "LinkedCharacterId") == mainCID && strField(sm, "master_character_id") != suppCID {
								sm["LinkedCharacterId"] = ""
								sm["LinkedCharacterType"] = 0
								forcedSupp = sm
							}
						}
					}
				}
			}
			// Check if target support was previously linked to another main -> clear that main's link & report forcedMainCharacter
			if oldMainOfSupp != "" && oldMainOfSupp != mainCID {
				if oldMC := gs.findMainCharLocked(oldMainOfSupp); oldMC != nil {
					forcedMain = oldMC
				}
				linkChanges = append(linkChanges, map[string]any{
					"main_character_id":    oldMainOfSupp,
					"support_character_id": "",
				})
			}
			if suppCh != nil {
				suppCh["LinkedCharacterId"] = mainCID
				suppCh["LinkedCharacterType"] = 1
				linkedSupp = suppCh
			}
			if mc := gs.findMainCharLocked(mainCID); mc != nil {
				linkedMain = mc
			}
			linkChanges = append(linkChanges, map[string]any{
				"main_character_id":    mainCID,
				"support_character_id": suppCID,
			})
		}

		_ = gs.saveUserDataLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"linkedMainCharacter":           linkedMain,
			"forcedMainCharacter":           forcedMain,
			"linkedSupportCharacter":        linkedSupp,
			"forcedSupportCharacter":        forcedSupp,
			"link_change_list":              linkChanges,
			"MissionProgressList":           []any{},
			"limited_mission_progress_list": []any{},
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "character/equip", "character/equip_equipment":
		// Exact EquipCharacterApi contract:
		// Req:  {"characterId": string, "attachingEquipmentIdList": int64[], "detachingEquipmentIdList": int64[]}
		// Resp: {"result": {invalidated_character_list, attachingEquipmentList, detachingEquipmentList, change_equipment_data_list, MissionProgressList, limited_mission_progress_list}}
		attachIDs := int64SliceFromAny(body["attachingEquipmentIdList"])
		detachIDs := int64SliceFromAny(body["detachingEquipmentIdList"])
		if single := toInt64(body["equipment_user_asset_id"], toInt64(body["equipmentUserAssetId"], toInt64(body["targetEquipmentUserId"], 0))); single > 0 {
			if cid == "" {
				detachIDs = append(detachIDs, single)
			} else {
				attachIDs = append(attachIDs, single)
			}
		}
		attachSet := map[int64]bool{}
		for _, id := range attachIDs {
			attachSet[id] = true
		}
		detachSet := map[int64]bool{}
		for _, id := range detachIDs {
			detachSet[id] = true
		}

		affectedOrder := []string{}
		affectedSeen := map[string]bool{}
		addAffected := func(owner string) {
			if owner != "" && !affectedSeen[owner] {
				affectedSeen[owner] = true
				affectedOrder = append(affectedOrder, owner)
			}
		}
		addAffected(cid)

		attachedList := []any{}
		detachedList := []any{}
		if il, ok := res["ItemList"].(map[string]any); ok {
			if arr, ok := il["EquipmentList"].([]any); ok {
				for _, it := range arr {
					em, ok := it.(map[string]any)
					if !ok {
						continue
					}
					eid := toInt64(em["Id"], -1)
					oldOwner := strField(em, "OwnerCharacterId")
					if detachSet[eid] {
						addAffected(oldOwner)
						em["OwnerCharacterId"] = nil
						em["OwnerCharacterCategory"] = 0
						detachedList = append(detachedList, em)
					} else if attachSet[eid] {
						if oldOwner != "" && oldOwner != cid {
							addAffected(oldOwner)
						}
						em["OwnerCharacterId"] = cid
						em["OwnerCharacterCategory"] = 1
						attachedList = append(attachedList, em)
					}
				}
			}
		}

		// Rebuild TemporaryEquipChangeData[] = [{main_character_id, equipment_id_list}] for all affected mains
		ownerEquips := map[string][]int64{}
		if il, ok := res["ItemList"].(map[string]any); ok {
			if arr, ok := il["EquipmentList"].([]any); ok {
				for _, it := range arr {
					if em, ok := it.(map[string]any); ok {
						if owner := strField(em, "OwnerCharacterId"); owner != "" && affectedSeen[owner] {
							if eid := toInt64(em["Id"], 0); eid > 0 {
								ownerEquips[owner] = append(ownerEquips[owner], eid)
							}
						}
					}
				}
			}
		}
		changeList := make([]any, 0, len(affectedOrder))
		invalidated := make([]any, 0, len(affectedOrder))
		for _, owner := range affectedOrder {
			eqIDs := ownerEquips[owner]
			if eqIDs == nil {
				eqIDs = []int64{}
			}
			changeList = append(changeList, map[string]any{
				"main_character_id": owner,
				"equipment_id_list": eqIDs,
			})
			if mc := gs.findMainCharLocked(owner); mc != nil {
				gs.recalcCharStatusLocked(mc, false)
				invalidated = append(invalidated, mc)
			}
		}

		_ = gs.saveUserDataLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"invalidated_character_list":    invalidated,
			"attachingEquipmentList":        attachedList,
			"detachingEquipmentList":        detachedList,
			"change_equipment_data_list":    changeList,
			"MissionProgressList":           []any{},
			"limited_mission_progress_list": []any{},
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "character/equip_amulet":
		// Exact EquipAmuletApi contract:
		// Req:  {"character_id": string, "attaching_amulet_id_list": int64[], "detaching_amulet_id_list": int64[]}
		// CRITICAL PostRequest semantics (EquipAmuletApi.cs:128-129):
		//   Client reads amulet.owner_character_id from detaching_amulet_list to call RemoveUserSupportCharacterAmuletIndex(owner_id, id),
		//   and ONLY AFTER THAT sets amulet.owner_character_id = null itself!
		//   Therefore detaching_amulet_list snapshots MUST retain their PRE-DETACH owner_character_id while saved state is cleared to nil.
		attachIDs := int64SliceFromAny(body["attaching_amulet_id_list"])
		detachIDs := int64SliceFromAny(body["detaching_amulet_id_list"])
		if single := toInt64(body["amulet_user_asset_id"], toInt64(body["amuletUserAssetId"], toInt64(body["targetAmuletUserId"], 0))); single > 0 {
			if cid == "" {
				detachIDs = append(detachIDs, single)
			} else {
				attachIDs = append(attachIDs, single)
			}
		}
		attachSet := map[int64]bool{}
		for _, id := range attachIDs {
			attachSet[id] = true
		}
		detachSet := map[int64]bool{}
		for _, id := range detachIDs {
			detachSet[id] = true
		}

		affectedSuppOrder := []string{}
		affectedSuppSeen := map[string]bool{}
		addAffectedSupp := func(owner string) {
			if owner != "" && !affectedSuppSeen[owner] {
				affectedSuppSeen[owner] = true
				affectedSuppOrder = append(affectedSuppOrder, owner)
			}
		}
		addAffectedSupp(cid)

		attachedList := []any{}
		detachedList := []any{}
		if il, ok := res["ItemList"].(map[string]any); ok {
			if arr, ok := il["amulet_list"].([]any); ok {
				for _, it := range arr {
					am, ok := it.(map[string]any)
					if !ok {
						continue
					}
					aid := toInt64(am["id"], -1)
					oldOwner := strField(am, "owner_character_id")
					if detachSet[aid] {
						if oldOwner != "" {
							addAffectedSupp(oldOwner)
							// Snapshot BEFORE clearing owner_character_id!
							detachedList = append(detachedList, cloneShallowMap(am))
						}
						am["owner_character_id"] = nil
						am["owner_character_category"] = 0
					} else if attachSet[aid] {
						if oldOwner != "" && oldOwner != cid {
							addAffectedSupp(oldOwner)
							// Stealing from another support: emit pre-detach snapshot so client removes old support's index
							detachedList = append(detachedList, cloneShallowMap(am))
						}
						am["owner_character_id"] = cid
						am["owner_character_category"] = 2
						attachedList = append(attachedList, cloneShallowMap(am))
					}
				}
			}
		}

		invalidatedSupp := make([]any, 0, len(affectedSuppOrder))
		invalidatedMain := []any{}
		seenMain := map[string]bool{}
		for _, scid := range affectedSuppOrder {
			if sc := gs.findSupportCharLocked(scid); sc != nil {
				gs.recalcCharStatusLocked(sc, true)
				invalidatedSupp = append(invalidatedSupp, sc)
				if linkedMainID := strField(sc, "LinkedCharacterId"); linkedMainID != "" && !seenMain[linkedMainID] {
					seenMain[linkedMainID] = true
					if mc := gs.findMainCharLocked(linkedMainID); mc != nil {
						gs.recalcCharStatusLocked(mc, false)
						invalidatedMain = append(invalidatedMain, mc)
					}
				}
			}
		}

		_ = gs.saveUserDataLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"attaching_amulet_list":             attachedList,
			"detaching_amulet_list":             detachedList,
			"invalidated_character_list":        invalidatedSupp,
			"invalidated_linked_character_list": invalidatedMain,
			"mission_progress_list":             []any{},
			"limited_mission_progress_list":     []any{},
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "class_up/level_up", "class_up/level_down", "character/class_up":
		// Exact LevelUp / LevelDown contract (inherits BreakLimitCharacterApi.PostRequest):
		// Req:  {"master_character_id": string}
		// Resp: {"result": {main_character, support_character, player_all_asset, MissionProgressList, limited_mission_progress_list}}
		delta := 1
		if p == "class_up/level_down" {
			delta = -1
		}
		var mainOut any = map[string]any{}
		var suppOut any = map[string]any{}
		if ch, isSupp := gs.findCharLocked(cid, uid); ch != nil {
			curLv := toInt(ch["class_level"], 0)
			clv := curLv + delta
			if clv < 0 {
				clv = 0
			}
			if clv > 4 {
				clv = 4
			}
			if clv != curLv && gs.isFreshModeLocked() {
				gr, _ := gs.Catalog["growth_rules"].(map[string]any)
				cuRules, _ := gr["class_up"].(map[string]any)
				if delta > 0 && cuRules != nil {
					prefix := "Main"
					if isSupp {
						prefix = "Support"
					}
					stName := soldierTypeName(gs.characterSoldierTypeLocked(strField(ch, "master_character_id")))
					key := fmt.Sprintf("%s_%s_%d", prefix, stName, clv)
					if costs, ok := cuRules["costs"].(map[string]any); ok {
						if costObj, ok2 := costs[key].(map[string]any); ok2 {
							if okCost, errMsg := gs.checkAndConsumeGrowthCostLocked(costObj); !okCost {
								gs.mu.Unlock()
								writeGameAPIError(w, 2001, errMsg)
								gs.addLog(r.Method, "/v1/"+p+" ["+errMsg+"]", 200)
								return
							}
						}
					}
				} else if delta < 0 && cuRules != nil {
					admitStep := gs.groundRuleIntLocked("ClassBack_Admit_Step", 4)
					backKey := "ClassBack_2"
					if curLv == admitStep {
						backKey = "ClassBack_1"
					}
					if bcosts, ok := cuRules["back_costs"].(map[string]any); ok {
						if costObj, ok2 := bcosts[backKey].(map[string]any); ok2 {
							if okCost, errMsg := gs.checkAndConsumeGrowthCostLocked(costObj); !okCost {
								gs.mu.Unlock()
								writeGameAPIError(w, 2001, errMsg)
								gs.addLog(r.Method, "/v1/"+p+" ["+errMsg+"]", 200)
								return
							}
						}
					}
				}
			}
			ch["class_level"] = clv
			gs.recalcCharStatusLocked(ch, isSupp)
			if isSupp {
				suppOut = ch
			} else {
				mainOut = ch
			}
		}
		_ = gs.saveUserDataLocked()
		pa := gs.buildPlayerAllAssetLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"main_character":                mainOut,
			"support_character":             suppOut,
			"player_all_asset":              pa,
			"MissionProgressList":           []any{},
			"limited_mission_progress_list": []any{},
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "character/engage":
		// Exact EngageApi contract:
		// Req:  {"master_main_character_id": string}
		// Resp: {"result": {main_character, engaged_character_id_list, player_all_asset, mission_progress_list, limited_mission_progress_list, SkillIdList, preset_list}}
		var mainOut any = map[string]any{}
		if cid != "" {
			arr, _ := res["engaged_character_id_list"].([]any)
			found := false
			for _, v := range arr {
				if v == cid {
					found = true
					break
				}
			}
			mc := gs.findMainCharLocked(cid)
			if !found && gs.isFreshModeLocked() {
				if mc == nil {
					gs.mu.Unlock()
					writeGameAPIError(w, 2001, "character not owned: "+cid)
					gs.addLog(r.Method, "/v1/"+p+" [not owned]", 200)
					return
				}
				reqBL := gs.groundRuleIntLocked("PossibleEngageCharaLimitBreakCount", 5)
				reqCL := gs.groundRuleIntLocked("PossibleEngageCharaClassUpCount", 3)
				reqFav := gs.groundRuleIntLocked("CharaFavorite", 10)
				if toInt(mc["break_limit"], 0) < reqBL {
					gs.mu.Unlock()
					writeGameAPIError(w, 2001, "break limit too low for engage")
					gs.addLog(r.Method, "/v1/"+p+" [bl low]", 200)
					return
				}
				if toInt(mc["class_level"], 0) < reqCL {
					gs.mu.Unlock()
					writeGameAPIError(w, 2001, "class level too low for engage")
					gs.addLog(r.Method, "/v1/"+p+" [cl low]", 200)
					return
				}
				if toInt(mc["favorability_level"], 1) < reqFav {
					gs.mu.Unlock()
					writeGameAPIError(w, 2001, "favorability too low for engage")
					gs.addLog(r.Method, "/v1/"+p+" [fav low]", 200)
					return
				}
				for _, ec := range engageDefaultCosts {
					if gs.itemAmountLocked(ec.ItemID) < ec.Count {
						gs.mu.Unlock()
						writeGameAPIError(w, 2001, "insufficient engage material: "+ec.ItemID)
						gs.addLog(r.Method, "/v1/"+p+" [insufficient "+ec.ItemID+"]", 200)
						return
					}
				}
				for _, ec := range engageDefaultCosts {
					gs.consumeItemLocked(ec.ItemID, ec.Count)
				}
			}
			if !found {
				arr = append(arr, cid)
				res["engaged_character_id_list"] = arr
			}
			if mc != nil {
				gs.recalcCharStatusLocked(mc, false)
				mainOut = mc
			}
		}
		_ = gs.saveUserDataLocked()
		pa := gs.buildPlayerAllAssetLocked()
		engList, _ := res["engaged_character_id_list"].([]any)
		if engList == nil {
			engList = []any{}
		}
		presets := sanitizePresetList(res["preset_list"])
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"main_character":                mainOut,
			"engaged_character_id_list":     engList,
			"player_all_asset":              pa,
			"mission_progress_list":         []any{},
			"limited_mission_progress_list": []any{},
			"SkillIdList":                   []int{},
			"preset_list":                   presets,
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "character/enhance", "character/favorability":
		// Exact EnhanceCharacterApi contract:
		// Req:  {"characterId": string, "type": int32, "itemList": [{itemId, requestCount}], "tutorialProgressType": int32}
		// Resp: {"result": {main_character, support_character, player_all_asset, MissionProgressList, guild_internal_data, limited_mission_progress_list}}
		enhType := intField(body, 0, "type")
		items, _ := body["itemList"].([]any)
		isFav := (p == "character/favorability") || (enhType == 1)
		type enhItem struct {
			ID  string
			Cnt int
		}
		var reqItems []enhItem
		totalExp := 0
		for _, it := range items {
			if im, ok := it.(map[string]any); ok {
				iid := strField(im, "itemId", "item_id", "master_item_id")
				cnt := toInt(im["requestCount"], toInt(im["amount"], toInt(im["useCount"], 0)))
				if iid != "" && cnt > 0 {
					reqItems = append(reqItems, enhItem{ID: iid, Cnt: cnt})
					if strings.Contains(iid, "Favorite") || strings.Contains(iid, "Favorability") || strings.Contains(iid, "Present") {
						isFav = true
					} else if strings.Contains(iid, "Exp") {
						isFav = false
					}
					if eff, okMat := gs.materialExpValueLocked(iid); okMat && eff > 0 {
						totalExp += eff * cnt
					} else if isFav {
						totalExp += 100 * cnt
					} else {
						totalExp += 50 * cnt
					}
				}
			}
		}
		// In fresh mode verify & consume materials before applying EXP
		if gs.isFreshModeLocked() {
			for _, ri := range reqItems {
				if gs.itemAmountLocked(ri.ID) < ri.Cnt {
					gs.mu.Unlock()
					writeGameAPIError(w, 2002, "insufficient enhance material: "+ri.ID)
					gs.addLog(r.Method, "/v1/"+p+" [insufficient "+ri.ID+"]", 200)
					return
				}
			}
			for _, ri := range reqItems {
				gs.consumeItemLocked(ri.ID, ri.Cnt)
			}
		}
		var mainOut any = map[string]any{}
		var suppOut any = map[string]any{}
		missionProgOut := []any{}
		if ch, isSupp := gs.findCharLocked(cid, uid); ch != nil {
			if totalExp > 0 {
				if isFav {
					favTbl := gs.curveTableLocked("favorite_lv")
					bLv := toInt(ch["favorability_level"], 1)
					bExp := toInt(ch["favorability_exp"], 0)
					aLv, aTotalExp, _, _, _, _ := applyCumulativeCharExp(favTbl, bLv, bExp, totalExp, 20)
					ch["favorability_level"] = aLv
					ch["favorability_exp"] = aTotalExp
					gs.unlockStoriesForCharLocked(strField(ch, "master_character_id"))
				} else {
					tbl := gs.curveTableLocked("char_lv_1")
					if isSupp {
						if t2 := gs.curveTableLocked("char_lv_2"); len(t2) > 0 {
							tbl = t2
						}
					}
					bLv := toInt(ch["level"], 1)
					bExp := toInt(ch["exp"], 0)
					maxLv := gs.maxCharLevelForPlayerLocked()
					if bLv > maxLv {
						maxLv = bLv
					}
					aLv, aTotalExp, _, _, _, _ := applyCumulativeCharExp(tbl, bLv, bExp, totalExp, maxLv)
					ch["level"] = aLv
					ch["exp"] = aTotalExp
				}
				gs.recalcCharStatusLocked(ch, isSupp)
				missionProgOut = gs.advanceMissionsOnActionLocked("char_enhance", strField(ch, "master_character_id"), 1)
			}
			if isSupp {
				suppOut = ch
			} else {
				mainOut = ch
			}
		}
		if tutStage := intField(body, 0, "tutorialProgressType", "tutorial_progress_type"); tutStage > 0 {
			gs.advanceTutorialStageLocked(tutStage)
		}
		_ = gs.saveUserDataLocked()
		pa := gs.buildPlayerAllAssetLocked()
		gid := gs.buildGuildInternalDataLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"main_character":                mainOut,
			"support_character":             suppOut,
			"player_all_asset":              pa,
			"MissionProgressList":           missionProgOut,
			"guild_internal_data":           gid,
			"limited_mission_progress_list": []any{},
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "character/enhance_bulk":
		// Exact EnhanceCharacterBulkApi contract:
		// Req:  {"type": int32, "bulkInfoList": [{characterId, itemList}]}
		// Resp: {"result": {main_character_list, support_character_list, player_all_asset, MissionProgressList, guild_internal_data, limited_mission_progress_list}}
		enhType := intField(body, 0, "type")
		mainList := []any{}
		suppList := []any{}
		missionProgOut := []any{}
		favTbl := gs.curveTableLocked("favorite_lv")
		charTbl1 := gs.curveTableLocked("char_lv_1")
		charTbl2 := gs.curveTableLocked("char_lv_2")
		maxLvCap := gs.maxCharLevelForPlayerLocked()
		type enhBulkPlan struct {
			ch       map[string]any
			isSupp   bool
			isFav    bool
			totalExp int
		}
		var plans []enhBulkPlan
		needItems := map[string]int{}
		collectOne := func(targetCID string, targetUID int, items []any) {
			ch, isSupp := gs.findCharLocked(targetCID, targetUID)
			if ch == nil {
				return
			}
			isFav := enhType == 1
			totalExp := 0
			for _, it := range items {
				if im, ok := it.(map[string]any); ok {
					iid := strField(im, "itemId", "item_id", "master_item_id")
					cnt := toInt(im["requestCount"], toInt(im["amount"], toInt(im["useCount"], 0)))
					if iid != "" && cnt > 0 {
						needItems[iid] += cnt
						if strings.Contains(iid, "Favorite") || strings.Contains(iid, "Favorability") || strings.Contains(iid, "Present") {
							isFav = true
						} else if strings.Contains(iid, "Exp") {
							isFav = false
						}
						if eff, okMat := gs.materialExpValueLocked(iid); okMat && eff > 0 {
							totalExp += eff * cnt
						} else if isFav {
							totalExp += 100 * cnt
						} else {
							totalExp += 50 * cnt
						}
					}
				}
			}
			if totalExp > 0 {
				plans = append(plans, enhBulkPlan{ch: ch, isSupp: isSupp, isFav: isFav, totalExp: totalExp})
			}
		}
		if bulk, ok := body["bulkInfoList"].([]any); ok && len(bulk) > 0 {
			for _, bi := range bulk {
				if bm, ok := bi.(map[string]any); ok {
					items, _ := bm["itemList"].([]any)
					collectOne(strField(bm, "characterId", "master_character_id"), intField(bm, 0, "userCharacterId"), items)
				}
			}
		} else if cid != "" || uid > 0 {
			items, _ := body["itemList"].([]any)
			collectOne(cid, uid, items)
		}
		// Phase 1: atomic full validation before consuming any material
		if gs.isFreshModeLocked() {
			for iid, need := range needItems {
				if gs.itemAmountLocked(iid) < need {
					gs.mu.Unlock()
					writeGameAPIError(w, 2002, "insufficient enhance material: "+iid)
					gs.addLog(r.Method, "/v1/"+p+" [insufficient "+iid+"]", 200)
					return
				}
			}
			// Phase 2: consume all materials
			for iid, need := range needItems {
				gs.consumeItemLocked(iid, need)
			}
		}
		// Apply EXP & recalculate status
		for _, pl := range plans {
			if pl.isFav {
				bLv := toInt(pl.ch["favorability_level"], 1)
				bExp := toInt(pl.ch["favorability_exp"], 0)
				aLv, aTotalExp, _, _, _, _ := applyCumulativeCharExp(favTbl, bLv, bExp, pl.totalExp, 20)
				pl.ch["favorability_level"] = aLv
				pl.ch["favorability_exp"] = aTotalExp
				gs.unlockStoriesForCharLocked(strField(pl.ch, "master_character_id"))
			} else {
				tbl := charTbl1
				if pl.isSupp && len(charTbl2) > 0 {
					tbl = charTbl2
				}
				bLv := toInt(pl.ch["level"], 1)
				bExp := toInt(pl.ch["exp"], 0)
				maxLv := maxLvCap
				if bLv > maxLv {
					maxLv = bLv
				}
				aLv, aTotalExp, _, _, _, _ := applyCumulativeCharExp(tbl, bLv, bExp, pl.totalExp, maxLv)
				pl.ch["level"] = aLv
				pl.ch["exp"] = aTotalExp
			}
			gs.recalcCharStatusLocked(pl.ch, pl.isSupp)
			if pl.isSupp {
				suppList = append(suppList, pl.ch)
			} else {
				mainList = append(mainList, pl.ch)
			}
			missionProgOut = append(missionProgOut, gs.advanceMissionsOnActionLocked("char_enhance", strField(pl.ch, "master_character_id"), 1)...)
		}
		_ = gs.saveUserDataLocked()
		pa := gs.buildPlayerAllAssetLocked()
		gid := gs.buildGuildInternalDataLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"main_character_list":           mainList,
			"support_character_list":        suppList,
			"player_all_asset":              pa,
			"MissionProgressList":           missionProgOut,
			"guild_internal_data":           gid,
			"limited_mission_progress_list": []any{},
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "character/break_limit":
		// Exact BreakLimitCharacterApi contract:
		// Req:  {"characterId", "isMainCharacter", "fragmentId", "requestCount"}
		// Resp: {"result": {main_character, support_character, player_all_asset, MissionProgressList, limited_mission_progress_list}}
		var mainOut any = map[string]any{}
		var suppOut any = map[string]any{}
		step := intField(body, 1, "requestCount", "count")
		if step < 1 {
			step = 1
		}
		reqFragID := strField(body, "fragmentId", "fragment_id")
		if ch, isSupp := gs.findCharLocked(cid, uid); ch != nil {
			curBL := toInt(ch["break_limit"], 1)
			targetBL := curBL + step
			if targetBL > 6 {
				targetBL = 6
			}
			if gs.isFreshModeLocked() && targetBL > curBL {
				needFrags := map[string]int{}
				for nbl := curBL + 1; nbl <= targetBL; nbl++ {
					fid, cost := gs.characterBreakLimitCostLocked(ch, isSupp, nbl)
					if reqFragID != "" {
						fid = reqFragID
					}
					if fid != "" && cost > 0 {
						needFrags[fid] += cost
					}
				}
				for fid, need := range needFrags {
					if gs.itemAmountLocked(fid) < need {
						gs.mu.Unlock()
						writeGameAPIError(w, 2001, "insufficient fragment: "+fid)
						gs.addLog(r.Method, "/v1/"+p+" [insufficient "+fid+"]", 200)
						return
					}
				}
				for fid, need := range needFrags {
					gs.consumeItemLocked(fid, need)
				}
			}
			ch["break_limit"] = targetBL
			gs.recalcCharStatusLocked(ch, isSupp)
			if isSupp {
				suppOut = ch
			} else {
				mainOut = ch
			}
		}
		_ = gs.saveUserDataLocked()
		pa := gs.buildPlayerAllAssetLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"main_character":                mainOut,
			"support_character":             suppOut,
			"player_all_asset":              pa,
			"MissionProgressList":           []any{},
			"limited_mission_progress_list": []any{},
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "character/break_limit_bulk":
		// Exact BreakLimitCharacterBulkApi contract:
		// Req:  {"bulkInfoList": [...]}
		// Resp: {"result": {main_characters, support_characters, player_all_asset, MissionProgressList, limited_mission_progress_list}}
		mainChars := []any{}
		suppChars := []any{}
		type blPlan struct {
			ch       map[string]any
			isSupp   bool
			targetBL int
		}
		var blPlans []blPlan
		needFrags := map[string]int{}
		collectBL := func(targetCID string, targetUID int, step int, reqFragID string) {
			if step < 1 {
				step = 1
			}
			ch, isSupp := gs.findCharLocked(targetCID, targetUID)
			if ch == nil {
				return
			}
			curBL := toInt(ch["break_limit"], 1)
			targetBL := curBL + step
			if targetBL > 6 {
				targetBL = 6
			}
			for nbl := curBL + 1; nbl <= targetBL; nbl++ {
				fid, cost := gs.characterBreakLimitCostLocked(ch, isSupp, nbl)
				if reqFragID != "" {
					fid = reqFragID
				}
				if fid != "" && cost > 0 {
					needFrags[fid] += cost
				}
			}
			blPlans = append(blPlans, blPlan{ch: ch, isSupp: isSupp, targetBL: targetBL})
		}
		if bulk, ok := body["bulkInfoList"].([]any); ok && len(bulk) > 0 {
			for _, bi := range bulk {
				if bm, ok := bi.(map[string]any); ok {
					collectBL(
						strField(bm, "characterId", "master_character_id"),
						intField(bm, 0, "userCharacterId"),
						intField(bm, 1, "requestCount", "count"),
						strField(bm, "fragmentId", "fragment_id"),
					)
				}
			}
		} else if cid != "" || uid > 0 {
			collectBL(cid, uid, intField(body, 1, "requestCount", "count"), strField(body, "fragmentId", "fragment_id"))
		}
		if gs.isFreshModeLocked() {
			for fid, need := range needFrags {
				if gs.itemAmountLocked(fid) < need {
					gs.mu.Unlock()
					writeGameAPIError(w, 2001, "insufficient fragment: "+fid)
					gs.addLog(r.Method, "/v1/"+p+" [insufficient "+fid+"]", 200)
					return
				}
			}
			for fid, need := range needFrags {
				gs.consumeItemLocked(fid, need)
			}
		}
		for _, pl := range blPlans {
			pl.ch["break_limit"] = pl.targetBL
			gs.recalcCharStatusLocked(pl.ch, pl.isSupp)
			if pl.isSupp {
				suppChars = append(suppChars, pl.ch)
			} else {
				mainChars = append(mainChars, pl.ch)
			}
		}
		_ = gs.saveUserDataLocked()
		pa := gs.buildPlayerAllAssetLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"main_characters":               mainChars,
			"support_characters":            suppChars,
			"player_all_asset":              pa,
			"MissionProgressList":           []any{},
			"limited_mission_progress_list": []any{},
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "character/change_skill":
		// Exact SetSkillAPI contract: Param {characterId, skillIdList} -> Result {SkillIdList, main_character}
		skRaw := body["skillIdList"]
		if skRaw == nil {
			skRaw = body["skill_id_list"]
		}
		newSkills := []string{}
		var mainOut any = map[string]any{}
		if cid != "" {
			if skList, ok := skRaw.([]any); ok {
				arr, _ := res["SetSkillList"].([]any)
				kept := make([]any, 0, len(arr))
				for _, it := range arr {
					if sm, ok := it.(map[string]any); ok && sm["master_character_id"] != cid {
						kept = append(kept, sm)
					}
				}
				for i, sk := range skList {
					if s, ok := sk.(string); ok && s != "" {
						newSkills = append(newSkills, s)
						kept = append(kept, map[string]any{
							"id":                  60000 + len(kept) + i,
							"player_account_id":   100001,
							"master_character_id": cid,
							"master_skill_id":     s,
						})
					}
				}
				res["SetSkillList"] = kept
			}
			if mc := gs.findMainCharLocked(cid); mc != nil {
				mainOut = mc
			}
		}
		_ = gs.saveUserDataLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"SkillIdList":    newSkills,
			"main_character": mainOut,
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "character/exchange_class_fragment":
		// Exact ExchangeClassFragmentApi contract:
		// Req:  {"master_item_id": string, "exchange_count": int32}
		// Resp: {"result": {items, item_format_list, present_item_format_list, player_all_asset}}
		itemID := strField(body, "master_item_id", "item_id")
		cnt := intField(body, 1, "exchange_count", "count")
		if cnt < 1 {
			cnt = 1
		}
		fmtList := []any{}
		if itemID != "" {
			if gs.isFreshModeLocked() {
				medalID := gs.groundRuleStringLocked("Item_Fragment_Medal", "Item_Currency_Character_Main")
				unitCost := gs.fragmentExchangeRateLocked(itemID)
				totalCost := unitCost * cnt
				if gs.itemAmountLocked(medalID) < totalCost {
					gs.mu.Unlock()
					writeGameAPIError(w, 2001, "insufficient fragment medal: "+medalID)
					gs.addLog(r.Method, "/v1/"+p+" [insufficient "+medalID+"]", 200)
					return
				}
				gs.consumeItemLocked(medalID, totalCost)
			}
			gs.addOrIncrementItemLocked(itemID, cnt)
			fmtList = append(fmtList, map[string]any{
				"sheet_type": 1,
				"master_id":  itemID,
				"amount":     cnt,
				"activate":   "",
			})
		}
		_ = gs.saveUserDataLocked()
		itemsObj := gs.buildTemporaryItemLocked()
		pa := gs.buildPlayerAllAssetLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"items":                    itemsObj,
			"item_format_list":         fmtList,
			"present_item_format_list": []any{},
			"player_all_asset":         pa,
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "character/receive_fragment":
		// Exact ReceiveFragmentAPI contract:
		// Req:  {"masterCharacterId": string, "count": int32, "isMain": bool, "masterItemId": string}
		// Resp: {"result": {items, item_format_list, TodayReceivedFragmentList, MissionProgressList, LimitedMissionProgressList}}
		charID := strField(body, "masterCharacterId", "master_character_id", "characterId")
		itemID := strField(body, "masterItemId", "master_item_id")
		cnt := intField(body, 1, "count")
		if cnt < 1 {
			cnt = 1
		}
		todayArr, _ := res["TodayReceivedFragmentList"].([]any)
		if gs.isFreshModeLocked() {
			baseTotal := gs.groundRuleIntLocked("Fragment_Receive_Today_Receivable_Count", 9)
			campBonus := activeCampaignValue(gs.Catalog, "fragment", "15", 18)
			totalCap := baseTotal + campBonus
			totalUsed := 0
			charUsed := 0
			for _, it := range todayArr {
				if tm, ok := it.(map[string]any); ok {
					dc := toInt(tm["DailyReceiveCount"], 0)
					totalUsed += dc
					if charID != "" && strField(tm, "MasterCharacterId") == charID {
						charUsed = dc
					}
				}
			}
			if totalUsed+cnt > totalCap {
				gs.mu.Unlock()
				writeGameAPIError(w, 2001, "daily fragment receive limit reached")
				gs.addLog(r.Method, "/v1/"+p+" [daily limit]", 200)
				return
			}
			if charID != "" {
				charCap := 3
				if gr, ok := gs.Catalog["growth_rules"].(map[string]any); ok {
					if rfl, ok2 := gr["receive_fragment_limits"].(map[string]any); ok2 {
						if ce, ok3 := rfl[charID].(map[string]any); ok3 {
							if lim := toInt(ce["daily_receive_limit"], 0); lim > 0 {
								charCap = lim
							}
						}
					}
				}
				if charUsed+cnt > charCap {
					gs.mu.Unlock()
					writeGameAPIError(w, 2001, "character daily fragment receive limit reached")
					gs.addLog(r.Method, "/v1/"+p+" [char daily limit]", 200)
					return
				}
				if ch, _ := gs.findCharLocked(charID, 0); ch != nil {
					reqFav := gs.groundRuleIntLocked("Fragment_Receive_Favorability_Level", 10)
					if toInt(ch["favorability_level"], 1) < reqFav {
						gs.mu.Unlock()
						writeGameAPIError(w, 2001, "favorability level too low to receive fragment")
						gs.addLog(r.Method, "/v1/"+p+" [fav low]", 200)
						return
					}
				}
			}
		}
		fmtList := []any{}
		if itemID != "" {
			gs.addOrIncrementItemLocked(itemID, cnt)
			fmtList = append(fmtList, map[string]any{
				"sheet_type": 1,
				"master_id":  itemID,
				"amount":     cnt,
				"activate":   "",
			})
		}
		if charID != "" {
			updated := false
			for _, it := range todayArr {
				if tm, ok := it.(map[string]any); ok && tm["MasterCharacterId"] == charID {
					tm["TotalReceiveCount"] = toInt(tm["TotalReceiveCount"], 0) + cnt
					tm["DailyReceiveCount"] = toInt(tm["DailyReceiveCount"], 0) + cnt
					updated = true
					break
				}
			}
			if !updated {
				todayArr = append(todayArr, map[string]any{
					"MasterCharacterId": charID,
					"TotalReceiveCount": cnt,
					"DailyReceiveCount": cnt,
					"DailyItemUseCount": 0,
				})
				res["TodayReceivedFragmentList"] = todayArr
			}
		}
		if todayArr == nil {
			todayArr = []any{}
		}
		_ = gs.saveUserDataLocked()
		itemsObj := gs.buildTemporaryItemLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"items":                      itemsObj,
			"item_format_list":           fmtList,
			"TodayReceivedFragmentList":  todayArr,
			"MissionProgressList":        []any{},
			"LimitedMissionProgressList": []any{},
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "character/update_profile":
		// Exact UpdateCharacterProfileApi contract:
		// Req:  {"confirmCategory": int32, "confirmedValueList": [{characterType, characterId, valueId}]}
		// Resp: {"result": {newProfileVoiceList, newTextStoryList}}
		cat := intField(body, 0, "confirmCategory")
		newVoices := []any{}
		newStories := []any{}
		if cl, ok := res["CharacterList"].(map[string]any); ok {
			if vals, ok := body["confirmedValueList"].([]any); ok {
				for _, v := range vals {
					if vm, ok := v.(map[string]any); ok {
						entry := map[string]any{
							"CharacterCategory": intField(vm, 1, "characterType", "CharacterCategory"),
							"CharacterId":       strField(vm, "characterId", "CharacterId"),
							"ReferenceId":       intField(vm, 0, "valueId", "ReferenceId"),
						}
						if cat == 1 {
							newVoices = append(newVoices, entry)
							cur, _ := cl["characterProfileVoiceHistoryList"].([]any)
							cl["characterProfileVoiceHistoryList"] = append(cur, entry)
						} else {
							newStories = append(newStories, entry)
							cur, _ := cl["characterTextStoryHistoryList"].([]any)
							cl["characterTextStoryHistoryList"] = append(cur, entry)
						}
					}
				}
			}
		}
		_ = gs.saveUserDataLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"newProfileVoiceList": newVoices,
			"newTextStoryList":    newStories,
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	default:
		_ = gs.saveUserDataLocked()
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

func (gs *GameState) handleBaggageAndGrowth(w http.ResponseWriter, r *http.Request, p string) {
	if strings.HasPrefix(p, "baggage/") {
		gs.handleBaggageV2(w, r, p)
		return
	}
	if strings.HasPrefix(p, "training_board/") || strings.HasPrefix(p, "memory_book/") ||
		strings.HasPrefix(p, "master_rank/") || strings.HasPrefix(p, "legend_mastery/") {
		gs.handleGrowthV2(w, r, p)
		return
	}
	body := readJSONBody(r)
	gs.mu.Lock()
	res := gs.resultMapLocked()
	var presetResp []any

	presetMutated := false
	switch {
	case strings.HasPrefix(p, "preset/"):
		pid := strField(body, "presetMasterId", "preset_master_id")
		isCreateEmpty := intField(body, 0, "create_empty", "isCreateEmpty", "is_create_empty")
		arr := sanitizePresetList(res["preset_list"])
		prevArrLen := len(arr)
		var prevEntryJSON []byte
		if orig, ok := res["preset_list"].([]any); ok && len(orig) != len(arr) {
			presetMutated = true
		}

		findIdx := -1
		var curSlots []any
		for i, it := range arr {
			if pm, ok := it.(map[string]any); ok {
				if sl, ok2 := pm["preset"].([]any); ok2 && len(sl) > 0 {
					if s0, ok3 := sl[0].(map[string]any); ok3 && strField(s0, "master_preset_id") == pid {
						findIdx = i
						curSlots = sl
						break
					}
				}
			}
		}

		if findIdx >= 0 {
			prevEntryJSON, _ = marshalJSONLocked(arr[findIdx])
		}
		switch {
		case strings.Contains(p, "update_formation"):
			presetMutated = true
			var fp []any
			for _, k := range []string{"formations", "formationParameter", "formation_parameter"} {
				if v, ok := body[k].([]any); ok {
					fp = v
					break
				}
			}
			if fp != nil {
				next := make([]any, 0, len(fp))
				for idx, raw := range fp {
					fm, ok := raw.(map[string]any)
					if !ok {
						continue
					}
					cid := strField(fm, "character_id", "master_main_character_id")
					sn := intField(fm, idx+1, "slot_num")
					fid := strField(fm, "formation_id")
					var prev map[string]any
					for _, os := range curSlots {
						if om, ok := os.(map[string]any); ok && toInt(om["slot_num"], -1) == sn {
							prev = om
							break
						}
					}
					slot := map[string]any{
						"master_preset_id":            pid,
						"master_main_character_id":    cid,
						"master_support_character_id": "",
						"slot_num":                    sn,
						"skill_ids":                   []any{},
						"equipment_ids":               []any{0, 0, 0, 0},
						"amulet_ids":                  []any{0, 0, 0, 0},
						"totalBattlePower":            10000,
						"mainOnlyTotalBattlePower":    8000,
						"formation_id":                fid,
					}
					if prev != nil {
						for _, k := range []string{"master_support_character_id", "skill_ids", "equipment_ids", "amulet_ids", "totalBattlePower", "mainOnlyTotalBattlePower"} {
							if v, exists := prev[k]; exists && v != nil {
								slot[k] = v
							}
						}
					}
					next = append(next, slot)
				}
				curSlots = next
			}

		case strings.Contains(p, "restore"):
			presetMutated = true
			if params, ok := body["parameters"].([]any); ok {
				next := make([]any, 0, len(params))
				for idx, raw := range params {
					pm, ok := raw.(map[string]any)
					if !ok {
						continue
					}
					skills, _ := pm["skills"].([]any)
					if skills == nil {
						skills = []any{}
					}
					equips, _ := pm["equipments"].([]any)
					if equips == nil {
						equips = []any{0, 0, 0, 0}
					}
					amulets, _ := pm["amulets"].([]any)
					if amulets == nil {
						amulets = []any{0, 0, 0, 0}
					}
					next = append(next, map[string]any{
						"master_preset_id":            pid,
						"master_main_character_id":    strField(pm, "master_main_character_id"),
						"master_support_character_id": strField(pm, "master_support_character_id"),
						"slot_num":                    intField(pm, idx+1, "slot_num"),
						"skill_ids":                   skills,
						"equipment_ids":               equips,
						"amulet_ids":                  amulets,
						"totalBattlePower":            10000,
						"mainOnlyTotalBattlePower":    8000,
						"formation_id":                "",
					})
				}
				curSlots = next
			}

		default:
			// preset/get_or_new: return existing slots or empty slice (safe for TemporarySlotExtend.AddOrUpdate)
			if curSlots == nil && isCreateEmpty == 0 {
				curSlots = []any{}
			}
			// If Guild Ex era_lock is active, strip out-of-era characters, equipment, and amulets from returned Guild Ex preset slots
			if len(curSlots) > 0 && strings.Contains(strings.ToLower(pid), "guild") && gs.isGuildExEraLockLocked() && gs.Era != nil {
				if sched := gs.findEraScheduleLocked(gs.activeGuildExScheduleLocked()); sched != nil && sched.Version != "" {
					equipMasterByID := map[int]string{}
					amuletMasterByID := map[int]string{}
					if il, ok := res["ItemList"].(map[string]any); ok {
						if eqs, ok := il["EquipmentList"].([]any); ok {
							for _, it := range eqs {
								if em, ok := it.(map[string]any); ok {
									if id := toInt(em["Id"], 0); id > 0 {
										equipMasterByID[id] = strField(em, "MasterEquipmentId")
									}
								}
							}
						}
						if ams, ok := il["amulet_list"].([]any); ok {
							for _, it := range ams {
								if am, ok := it.(map[string]any); ok {
									if id := toInt(am["id"], 0); id > 0 {
										amuletMasterByID[id] = strField(am, "master_amulet_id")
									}
								}
							}
						}
					}
					filtered := make([]any, 0, len(curSlots))
					for _, raw := range curSlots {
						sm, ok := raw.(map[string]any)
						if !ok {
							continue
						}
						mcid := strField(sm, "master_main_character_id")
						if mcid != "" {
							if cv, exists := gs.Era.CharacterVersions[mcid]; exists && !versionLE(cv, sched.Version) {
								continue
							}
						}
						scid := strField(sm, "master_support_character_id")
						if scid != "" {
							if cv, exists := gs.Era.CharacterVersions[scid]; exists && !versionLE(cv, sched.Version) {
								sm["master_support_character_id"] = ""
							}
						}
						if eqArr, ok := sm["equipment_ids"].([]any); ok {
							for k, v := range eqArr {
								eid := toInt(v, 0)
								if eid <= 0 {
									continue
								}
								if mid, ok := equipMasterByID[eid]; ok && mid != "" {
									if ev, exists := gs.Era.EquipmentVersions[mid]; exists && !versionLE(ev, sched.Version) {
										eqArr[k] = 0
									}
								}
							}
						}
						if amArr, ok := sm["amulet_ids"].([]any); ok {
							for k, v := range amArr {
								aid := toInt(v, 0)
								if aid <= 0 {
									continue
								}
								if mid, ok := amuletMasterByID[aid]; ok && mid != "" {
									if av, exists := gs.Era.AmuletVersions[mid]; exists && !versionLE(av, sched.Version) {
										amArr[k] = 0
									}
								}
							}
						}
						// Enforce Cost 5 skill limit when character's class has no Master Class yet in this era
						if mcid != "" && gs.StatusTables != nil {
							if ci, ok := gs.StatusTables.Chars[mcid]; ok && sched.EraRules.ClassUpCapFor(ci.SoldierType) == 0 {
								if skArr, ok := sm["skill_ids"].([]any); ok && len(skArr) > 0 {
									sm["skill_ids"] = gs.trimSkillsForEraCostLocked(skArr, 5)
								}
							}
						}
						filtered = append(filtered, sm)
					}
					curSlots = filtered
				}
			}
		}

		if curSlots == nil {
			curSlots = []any{}
		}
		// Compute real battle power for each preset slot (era-projected for Guild Ex when era_lock is active)
		var eraRulesForBP *EraRules
		var eraVerForBP string
		if strings.Contains(strings.ToLower(pid), "guild") && gs.isGuildExEraLockLocked() && gs.Era != nil {
			if sched := gs.findEraScheduleLocked(gs.activeGuildExScheduleLocked()); sched != nil && sched.Version != "" {
				r := sched.EraRules
				eraRulesForBP = &r
				eraVerForBP = sched.Version
			}
		}
		gs.refreshPresetSlotsBPLocked(curSlots, eraRulesForBP, eraVerForBP)
		presetResp = curSlots
		if pid != "" {
			if len(curSlots) > 0 {
				entry := map[string]any{"preset": curSlots}
				if findIdx >= 0 {
					arr[findIdx] = entry
					if nextJSON, err := marshalJSONLocked(entry); err == nil && !bytes.Equal(prevEntryJSON, nextJSON) {
						presetMutated = true
					}
				} else {
					arr = append(arr, entry)
					presetMutated = true
				}
			} else if findIdx >= 0 {
				arr = append(arr[:findIdx], arr[findIdx+1:]...)
				presetMutated = true
			}
		}
		if presetMutated || len(arr) != prevArrLen {
			res["preset_list"] = arr
			presetMutated = true
		}
	}

	if presetMutated {
		_ = gs.saveUserDataLocked()
	}
	pa := gs.buildPlayerAllAssetLocked()
	ud := res["UserData"]
	tb := res["TrainingNode"]
	mb := res["memory_book"]
	mrd := res["master_rank_data"]
	lm := res["legend_mastery_list"]
	presets := res["preset_list"]
	if presetResp == nil {
		presetResp = []any{}
	}
	raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
		"player_all_asset":              pa,
		"userData":                      ud,
		"UserData":                      ud,
		"TrainingNode":                  tb,
		"memory_book":                   mb,
		"master_rank_data":              mrd,
		"legend_mastery_list":           lm,
		"preset":                        presetResp,
		"preset_list":                   presets,
		"MissionProgressList":           []any{},
		"limited_mission_progress_list": []any{},
	}})
	gs.mu.Unlock()

	writeRawJSON(w, 200, raw)
	gs.addLog(r.Method, "/v1/"+p, 200)
}

func sanitizePresetList(raw any) []any {
	arr, _ := raw.([]any)
	clean := make([]any, 0, len(arr))
	for _, it := range arr {
		if pm, ok := it.(map[string]any); ok {
			if sl, ok2 := pm["preset"].([]any); ok2 && len(sl) > 0 {
				clean = append(clean, pm)
			}
		}
	}
	return clean
}

func (gs *GameState) handleShopV2(w http.ResponseWriter, r *http.Request, p string) {
	body := readJSONBody(r)
	gs.mu.Lock()
	res := gs.resultMapLocked()
	fmtList := []any{}

	switch p {
	case "shop/exchange":
		goodsID := strField(body, "GoodsId", "goodsId", "goods_id", "master_item_id", "item_id")
		qty := intField(body, 1, "ExchangeCount", "exchange_count", "count", "amount", "buyCount")
		if qty < 1 {
			qty = 1
		}
		if goodsID != "" {
			granted, okEx, errMsg := gs.exchangeShopGoodsLocked(goodsID, qty)
			if !okEx {
				gs.mu.Unlock()
				writeGameAPIError(w, 2003, errMsg)
				gs.addLog(r.Method, "/v1/"+p+" ["+errMsg+"]", 200)
				return
			}
			fmtList = mergeItemFormats(granted)
			gs.enforceInfiniteCapsLocked()
			_ = gs.saveUserDataLocked()
		}
	case "shop/exchange_list", "shop/exchange_bulk":
		var rawList []any
		for _, lk := range []string{"ExchangeList", "exchange_list", "exchangeList", "goods_list"} {
			if arr, ok := body[lk].([]any); ok && len(arr) > 0 {
				rawList = arr
				break
			}
		}
		allGranted := []map[string]any{}
		for _, it := range rawList {
			if em, ok := it.(map[string]any); ok {
				gid := strField(em, "GoodsId", "goodsId", "goods_id")
				qty := intField(em, 1, "ExchangeCount", "exchange_count", "count", "amount")
				if gid != "" && qty > 0 {
					granted, okEx, errMsg := gs.exchangeShopGoodsLocked(gid, qty)
					if !okEx {
						gs.mu.Unlock()
						writeGameAPIError(w, 2003, errMsg)
						gs.addLog(r.Method, "/v1/"+p+" ["+errMsg+"]", 200)
						return
					}
					allGranted = append(allGranted, granted...)
				}
			}
		}
		fmtList = mergeItemFormats(allGranted)
		gs.enforceInfiniteCapsLocked()
		_ = gs.saveUserDataLocked()
	case "shop/fragment_exchange":
		reqIDs := strSliceFromAny(body["item_id_list"])
		medalID := gs.groundRuleStringLocked("Item_Fragment_Medal", "Item_Currency_Character_Main")
		allGranted := []map[string]any{}
		if gs.isFreshModeLocked() {
			type fragPlan struct {
				ItemID string
				Amount int
				Medals int
			}
			plans := make([]fragPlan, 0, len(reqIDs))
			seen := map[string]bool{}
			for _, iid := range reqIDs {
				if iid == "" || seen[iid] {
					continue
				}
				seen[iid] = true
				if !strings.HasPrefix(iid, "Item_Fragment_") {
					gs.mu.Unlock()
					writeGameAPIError(w, 2001, "invalid fragment item: "+iid)
					gs.addLog(r.Method, "/v1/"+p+" [invalid "+iid+"]", 200)
					return
				}
				owned := gs.itemAmountLocked(iid)
				if owned <= 0 {
					gs.mu.Unlock()
					writeGameAPIError(w, 2001, "insufficient fragment: "+iid)
					gs.addLog(r.Method, "/v1/"+p+" [insufficient "+iid+"]", 200)
					return
				}
				medals := owned * gs.fragmentExchangeRateLocked(iid)
				plans = append(plans, fragPlan{ItemID: iid, Amount: owned, Medals: medals})
			}
			for _, pl := range plans {
				gs.consumeItemLocked(pl.ItemID, pl.Amount)
				allGranted = append(allGranted, gs.grantSingleAssetLocked(1, medalID, pl.Medals)...)
			}
		} else {
			seen := map[string]bool{}
			for _, iid := range reqIDs {
				if iid == "" || seen[iid] || !strings.HasPrefix(iid, "Item_Fragment_") {
					continue
				}
				seen[iid] = true
				qty := gs.itemAmountLocked(iid)
				if qty <= 0 {
					qty = 1
				}
				medals := qty * gs.fragmentExchangeRateLocked(iid)
				allGranted = append(allGranted, gs.grantSingleAssetLocked(1, medalID, medals)...)
			}
		}
		fmtList = mergeItemFormats(allGranted)
		_ = gs.saveUserDataLocked()
	case "shop/update":
		shopID := strField(body, "shop_id", "shopId", "ShopId")
		shopKey := shopID
		if shopKey == "" {
			shopKey = "__default__"
		}
		if gs.isFreshModeLocked() {
			updLimit := gs.groundRuleIntLocked("Shop_TimeUpdate_UpdateLimit", 30)
			updCounts, _ := res["shop_daily_update_counts"].(map[string]any)
			if updCounts == nil {
				updCounts = map[string]any{}
			}
			updUsed := toInt(updCounts[shopKey], 0)
			if updUsed >= updLimit {
				gs.mu.Unlock()
				writeGameAPIError(w, 2001, "shop daily update limit reached")
				gs.addLog(r.Method, "/v1/"+p+" [update limit]", 200)
				return
			}
			stoneCost := gs.groundRuleIntLocked("Shop_TimeUpdate_Stone_Cost", 5)
			if stoneCost > 0 && !gs.consumeItemLocked("Item_Stone_Free", stoneCost) {
				gs.mu.Unlock()
				writeGameAPIError(w, 2001, "insufficient free stone for shop update")
				gs.addLog(r.Method, "/v1/"+p+" [insufficient stone]", 200)
				return
			}
			updCounts[shopKey] = updUsed + 1
			res["shop_daily_update_counts"] = updCounts
		}
		sgMap, _ := gs.Catalog["shop_goods"].(map[string]any)
		if si, ok := res["shop_stock_info"].(map[string]any); ok && si != nil && len(sgMap) > 0 {
			for _, bucket := range []string{"normal_goods", "event_goods"} {
				arr, _ := si[bucket].([]any)
				for _, it := range arr {
					m, ok2 := it.(map[string]any)
					if !ok2 {
						continue
					}
					if shopID != "" && strField(m, "shop_id") != shopID {
						continue
					}
					gid := strField(m, "goods_id")
					gm, ok3 := sgMap[gid].(map[string]any)
					if !ok3 {
						continue
					}
					// Only refresh daily-reset goods; never restore one-time limited event stock.
					if daily := toInt(gm["daily"], 0); daily > 0 {
						m["stock"] = daily
					}
				}
			}
		}
		gs.enforceInfiniteCapsLocked()
		_ = gs.saveUserDataLocked()
	}

	pa := gs.buildPlayerAllAssetLocked()
	itemsObj := gs.buildTemporaryItemLocked()
	paidBal, freeBal := gs.stoneBalancesLocked()
	shopServices, _ := res["shop_service_available_list"].([]any)
	if shopServices == nil {
		shopServices = []any{}
	}
	stockInfo, _ := res["shop_stock_info"].(map[string]any)
	if stockInfo == nil {
		stockInfo = map[string]any{
			"normal_goods":       []any{},
			"shop_stone_product": []any{},
			"event_goods":        []any{},
		}
	}
	// Both re_event_goods and old_event_goods use TemporaryShopStoneGoods DTO per Assembly-CSharp__13.cpp.
	buildReEventGoods := func() []any {
		evArr, _ := stockInfo["event_goods"].([]any)
		out := make([]any, 0, len(evArr))
		for _, it := range evArr {
			m, ok := it.(map[string]any)
			if !ok {
				continue
			}
			out = append(out, map[string]any{
				"shop_id":                       strField(m, "shop_id"),
				"goods_id":                      strField(m, "goods_id"),
				"has_stock":                     true,
				"stock":                         toInt(m["stock"], 0),
				"has_per_day_exchangeable_time": false,
				"per_day_exchangeable_time":     0,
				"has_service_expired_time":      false,
				"service_expired_time":          0,
				"user_exchange_period_time":     0,
			})
		}
		return out
	}
	var payload map[string]any
	switch p {
	case "shop/fragment_exchange":
		payload = map[string]any{"result": map[string]any{
			"items":                    itemsObj,
			"item_format_list":         fmtList,
			"present_item_format_list": []any{},
		}}
	case "shop/get_re_event_shop_old_stock_info":
		payload = map[string]any{"result": map[string]any{
			"old_event_goods": buildReEventGoods(),
		}}
	case "shop/get_re_event_shop_stock_info":
		payload = map[string]any{"result": map[string]any{
			"re_event_goods": buildReEventGoods(),
		}}
	case "shop/exchange_bulk":
		payload = map[string]any{"result": map[string]any{
			"player_all_asset":         pa,
			"shop_stock_info":          stockInfo,
			"item_format_list":         fmtList,
			"present_item_format_list": []any{},
		}}
	default:
		// shop/exchange & shop/exchange_list (GameUseStoneApi)
		payload = map[string]any{"result": map[string]any{
			"player_all_asset":            pa,
			"shop_stock_info":             stockInfo,
			"item_format_list":            fmtList,
			"present_item_format_list":    []any{},
			"shop_service_available_list": shopServices,
			"xgHttpStatus":                200,
			"platformId":                  "offline",
			"deviceId":                    "offline",
			"ratingId":                    "r18",
			"type":                        "dmm",
			"paymentId":                   "",
			"status":                      "ok",
			"paidStoneBalance":            paidBal,
			"freeStoneBalance":            freeBal,
		}}
	}
	raw, _ := marshalJSONLocked(payload)
	gs.mu.Unlock()
	writeRawJSON(w, 200, raw)
	gs.addLog(r.Method, "/v1/"+p, 200)
}

func (gs *GameState) handleBoardGame(w http.ResponseWriter, r *http.Request, p string) {
	body := readJSONBody(r)
	bgID := strField(body, "master_board_game_id", "board_game_id", "boardGameId")
	if bgID == "" {
		bgID = "BoardGame_2026_10"
	}

	gs.mu.Lock()
	res := gs.resultMapLocked()
	bgs, _ := res["board_game_state"].(map[string]any)
	if bgs == nil {
		bgs = map[string]any{
			"master_board_game_id": bgID,
			"total_dice_num":       0,
			"daily_dice_num":       0,
			"total_rolled_count":   0,
			"daily_rolled_count":   0,
			"now_position":         1,
			"history":              []any{},
		}
		res["board_game_state"] = bgs
	}
	bgs["master_board_game_id"] = bgID
	nowPos := toInt(bgs["now_position"], 1)
	if nowPos < 1 || nowPos > 24 {
		nowPos = 1
		bgs["now_position"] = 1
	}

	makeBoardGameObj := func() map[string]any {
		return map[string]any{
			"master_board_game_id": bgID,
			"total_dice_num":       toInt(bgs["total_dice_num"], 0),
			"daily_dice_num":       toInt(bgs["daily_dice_num"], 0),
			"total_rolled_count":   toInt(bgs["total_rolled_count"], 0),
			"daily_rolled_count":   toInt(bgs["daily_rolled_count"], 0),
			"now_position":         toInt(bgs["now_position"], 1),
		}
	}

	switch p {
	case "board_game/reward_receipt_history":
		hist, _ := bgs["history"].([]any)
		if hist == nil {
			hist = []any{}
		}
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"boardGameRewardReceiptHistoryList": hist,
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "board_game/roll":
		rollTypeStr := strings.ToUpper(strField(body, "roll_type", "rollType"))
		limNum := intField(body, 0, "limited_dice_number", "limitedDiceNumber")
		rawItemID := strField(body, "master_item_id", "masterItemId")
		// Official JP 5.1.0 client (Assembly-CSharp__59.cpp + global-metadata.dat):
		// - Regular dice sends roll_type="Regular" (limited_dice_number=0), with master_item_id=""
		//   when using daily free rolls or master_item_id="Item_Dice_Regular_*" when consuming a dice item.
		// - Limited dice sends roll_type="Limited" with limited_dice_number=1..6.
		// - Response roll_type enum (BoardGameUseCase.cs:552,568 / LegerokuDiceButtonViewItemModel.cs:104):
		//   0 = Free Regular, 1 = Limited, 2 = Regular Item/Paid.
		// Existing tests send integer roll_type=1 (regular) or roll_type=2+limited_dice_number (limited).
		isLimited := strings.Contains(rollTypeStr, "LIMITED") ||
			strings.Contains(strings.ToUpper(rawItemID), "LIMITED") ||
			(limNum >= 1 && limNum <= 6 && !strings.Contains(rollTypeStr, "REGULAR"))
		forceItemRegular := !isLimited && strings.Contains(strings.ToUpper(rawItemID), "REGULAR")
		diceItemID := rawItemID
		if diceItemID == "" {
			diceItemID = boardGameDiceItemID(bgID, isLimited)
		}
		// Free regular cap = Regular_Dice_Receive_Today_Receivable_Count (3) + BoardGameCampaign #100019 (3) = 6.
		freeCap := 0
		if !isLimited {
			freeCap = gs.groundRuleIntLocked("Regular_Dice_Receive_Today_Receivable_Count", 3) +
				activeCampaignValue(gs.Catalog, "board_game", "100019", 3)
		}
		freeUsed := toInt(bgs["daily_free_roll_used"], 0)
		respRollType := 0
		respDailyCnt := 0
		if !isLimited && !forceItemRegular && freeUsed < freeCap {
			freeUsed++
			bgs["daily_free_roll_used"] = freeUsed
			respRollType = 0
			respDailyCnt = freeUsed
		} else {
			if gs.isFreshModeLocked() {
				if gs.itemAmountLocked(diceItemID) < 1 {
					gs.mu.Unlock()
					writeGameAPIError(w, 2001, "insufficient dice: "+diceItemID)
					gs.addLog(r.Method, "/v1/"+p+" [insufficient "+diceItemID+"]", 200)
					return
				}
				gs.consumeItemLocked(diceItemID, 1)
			}
			if isLimited {
				limUsed := toInt(bgs["daily_limited_roll_used"], 0) + 1
				bgs["daily_limited_roll_used"] = limUsed
				respRollType = 1
				respDailyCnt = limUsed
			} else {
				paidUsed := toInt(bgs["daily_paid_roll_used"], 0) + 1
				bgs["daily_paid_roll_used"] = paidUsed
				respRollType = 2
				respDailyCnt = paidUsed
			}
		}
		firstDice := limNum
		if firstDice < 1 || firstDice > 6 {
			firstDice = rand.Intn(6) + 1
		}

		// Index all 24 BoardGame_2026_10 spaces & safe warp targets (excluding Start/RollAgain/Double/Warp)
		type bgSpace struct {
			Index    int
			EventID  int
			EventTyp int
			ItemID   string
			RewardID string
		}
		spaceMap := map[int]bgSpace{}
		var warpTargets []int
		if spaces, ok := gs.Catalog["board_game_2026_10"].([]any); ok {
			for _, sp := range spaces {
				if sm, ok2 := sp.(map[string]any); ok2 {
					idx := toInt(sm["index"], 0)
					et := toInt(sm["event_type"], 0)
					spaceMap[idx] = bgSpace{
						Index:    idx,
						EventID:  toInt(sm["event_id"], 0),
						EventTyp: et,
						ItemID:   strField(sm, "item_id"),
						RewardID: strField(sm, "reward_id"),
					}
					if idx >= 1 && idx <= 24 && et != 1 && et != 5 && et != 7 && et != 8 {
						warpTargets = append(warpTargets, idx)
					}
				}
			}
		}
		if len(warpTargets) == 0 {
			warpTargets = []int{3, 4, 5, 6, 8, 10, 11, 12}
		}

		// Load active double-reward effect counter from persistent board_game_state
		activeEffects, _ := bgs["effects"].([]any)
		getDoubleEffect := func() map[string]any {
			for _, it := range activeEffects {
				if em, ok := it.(map[string]any); ok && toInt(em["event_type"], 0) == 7 && toInt(em["value2"], 0) > 0 {
					return em
				}
			}
			return nil
		}
		consumeDoubleMult := func() int {
			em := getDoubleEffect()
			if em == nil {
				return 1
			}
			mul := toInt(em["value1"], 2)
			if mul < 2 {
				mul = 2
			}
			rem := toInt(em["value2"], 1) - 1
			em["value2"] = rem
			if rem <= 0 {
				kept := make([]any, 0, len(activeEffects))
				for _, it := range activeEffects {
					if m, ok := it.(map[string]any); ok && toInt(m["value2"], 0) > 0 {
						kept = append(kept, m)
					}
				}
				activeEffects = kept
			}
			return mul
		}

		nowSec := time.Now().Unix()
		histOut := []any{}
		appendHistory := func(items []any) {
			hist, _ := bgs["history"].([]any)
			for _, it := range items {
				m, ok := it.(map[string]any)
				if !ok {
					continue
				}
				he := map[string]any{
					"master_board_game_id": bgID,
					"sheet_type":           toInt(m["sheet_type"], 1),
					"master_content_id":    strField(m, "master_id"),
					"amount":               toInt(m["amount"], 1),
					"message":              "",
					"received_at":          nowSec,
				}
				histOut = append(histOut, he)
				hist = append([]any{he}, hist...)
			}
			if len(hist) > 100 {
				hist = hist[:100]
			}
			bgs["history"] = hist
		}

		resolveSpaceReward := func(sp bgSpace, mult int) []any {
			if sp.RewardID != "" {
				if items := gs.resolveRewardIDLocked(sp.RewardID, mult); len(items) > 0 {
					appendHistory(items)
					return items
				}
			}
			// Safe fallback if a space has no ReceiveRewardId
			iid, amt := "Item_Currency_Gold", 10000
			if sp.EventTyp == 1 {
				iid, amt = "Item_Material_Book_SSR_01", 1000
			} else if sp.EventTyp == 6 {
				iid, amt = "Item_Currency_Gold", 100000
			}
			items := mergeItemFormats(gs.grantSingleAssetLocked(1, iid, amt*mult))
			appendHistory(items)
			return items
		}

		// Entry[0]: initial dice animation + movement from nowPos by firstDice
		voList := []any{
			map[string]any{
				"stopMassIndex":     0,
				"invokeEventId":     0,
				"invokeEventType":   0,
				"diceNumber":        firstDice,
				"receiveMassReward": []any{},
			},
		}

		curPos := nowPos
		stepDice := firstDice
		totalDiceAdded := 0
		fragIncrease := 0

		for chain := 0; chain < 10; chain++ {
			if stepDice > 0 {
				prevPos := curPos
				curPos = ((curPos - 1 + stepDice) % 24) + 1
				totalDiceAdded += stepDice
				// Passing Start space (#01) without landing on it grants start-pass reward into inventory
				if prevPos+stepDice > 24 && curPos != 1 {
					if startSp, ok := spaceMap[1]; ok && startSp.RewardID != "" {
						passItems := gs.resolveRewardIDLocked(startSp.RewardID, 1)
						appendHistory(passItems)
					}
				}
				stepDice = 0
			}

			sp := spaceMap[curPos]
			switch sp.EventTyp {
			case 5: // #14 もう1回マス (Roll Again!)
				// CRITICAL: LegerokuPageBehaviour jumps directly to State 16 reading THIS entry's diceNumber
				// to load UILegeroku_NormalDiceRoll_{diceNumber:02d}; diceNumber MUST be 1..6 (never 0!).
				nextDice := rand.Intn(6) + 1
				if chain >= 8 {
					nextDice = 1 // force landing on #15 to guarantee loop termination
				}
				voList = append(voList, map[string]any{
					"stopMassIndex":     curPos,
					"invokeEventId":     sp.EventID,
					"invokeEventType":   5,
					"diceNumber":        nextDice,
					"receiveMassReward": []any{},
				})
				stepDice = nextDice
				continue

			case 8: // #09 ワープマス (Warp!)
				targetPos := warpTargets[rand.Intn(len(warpTargets))]
				voList = append(voList, map[string]any{
					"stopMassIndex":     targetPos,
					"invokeEventId":     sp.EventID,
					"invokeEventType":   8,
					"diceNumber":        0,
					"receiveMassReward": []any{},
				})
				curPos = targetPos
				continue

			case 7: // #02/#13 2倍報酬マス (Double next space reward)
				if em := getDoubleEffect(); em != nil {
					em["value2"] = toInt(em["value2"], 0) + 1
				} else {
					activeEffects = append(activeEffects, map[string]any{
						"master_board_game_id": bgID,
						"event_type":           7,
						"value1":               2,
						"value2":               1,
					})
				}
				voList = append(voList, map[string]any{
					"stopMassIndex":     curPos,
					"invokeEventId":     sp.EventID,
					"invokeEventType":   7,
					"diceNumber":        0,
					"receiveMassReward": []any{},
				})

			case 3: // #07/#19 虹の煌めきマス (Fragment receive count +1)
				fragIncrease++
				voList = append(voList, map[string]any{
					"stopMassIndex":     curPos,
					"invokeEventId":     sp.EventID,
					"invokeEventType":   3,
					"diceNumber":        0,
					"receiveMassReward": []any{},
				})

			default: // Start (1), Normal (2), Gold (6)
				mult := consumeDoubleMult()
				rewFmt := resolveSpaceReward(sp, mult)
				voList = append(voList, map[string]any{
					"stopMassIndex":     curPos,
					"invokeEventId":     sp.EventID,
					"invokeEventType":   sp.EventTyp,
					"diceNumber":        0,
					"receiveMassReward": rewFmt,
				})
			}
			break
		}

		newTotalDice := toInt(bgs["total_dice_num"], 0) + totalDiceAdded
		bgs["now_position"] = curPos
		bgs["total_dice_num"] = newTotalDice
		bgs["daily_dice_num"] = toInt(bgs["daily_dice_num"], 0) + totalDiceAdded
		bgs["total_rolled_count"] = toInt(bgs["total_rolled_count"], 0) + 1
		dailyCnt := toInt(bgs["daily_rolled_count"], 0) + 1
		bgs["daily_rolled_count"] = dailyCnt
		bgs["effects"] = activeEffects

		// Check cumulative BoardGameTotalReward milestones (24/48/72/96/120 -> Reward_BoardGame_027_Totalpoint_001..005)
		receivedPts := map[int]bool{}
		if rpArr, ok := bgs["received_gauge_points"].([]any); ok {
			for _, v := range rpArr {
				if pt := toInt(v, 0); pt > 0 {
					receivedPts[pt] = true
				}
			}
		}
		gaugeGranted := []map[string]any{}
		if totRews, ok := gs.Catalog["board_game_2026_10_total_rewards"].([]any); ok {
			for _, tr := range totRews {
				tm, ok2 := tr.(map[string]any)
				if !ok2 {
					continue
				}
				pt := toInt(tm["point"], 0)
				rid := strField(tm, "reward_id")
				if pt > 0 && newTotalDice >= pt && !receivedPts[pt] && rid != "" {
					receivedPts[pt] = true
					items := gs.resolveRewardIDLocked(rid, 1)
					appendHistory(items)
					for _, it := range items {
						if m, ok3 := it.(map[string]any); ok3 {
							gaugeGranted = append(gaugeGranted, m)
						}
					}
				}
			}
		}
		rpList := make([]any, 0, len(receivedPts))
		for pt := range receivedPts {
			rpList = append(rpList, pt)
		}
		bgs["received_gauge_points"] = rpList
		newGaugeRewsOut := mergeItemFormats(gaugeGranted)
		effectsOut := activeEffects
		if effectsOut == nil {
			effectsOut = []any{}
		}

		gs.enforceInfiniteCapsLocked()
		_ = gs.saveUserDataLocked()
		bgObj := makeBoardGameObj()
		pa := gs.buildPlayerAllAssetLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"boardGame": bgObj,
			"boardGameDailyRolledCount": map[string]any{
				"roll_type":          respRollType,
				"daily_rolled_count": respDailyCnt,
			},
			"fragmentReceiveCountIncrease":      map[string]any{"increased_count": fragIncrease},
			"boardGameResultValueObjectList":    voList,
			"boardGameRewardReceiptHistoryList": histOut,
			"player_all_asset":                  pa,
			"newReceiveGaugeRewardList":         newGaugeRewsOut,
			"boardGameEffectEventList":          effectsOut,
			"auto_sell_item_list":               []any{},
			"MissionProgressList":               []any{},
			"limited_mission_progress_list":     []any{},
		}})
		gs.mu.Unlock()

		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	default:
		// board_game/update
		bgObj := makeBoardGameObj()
		effectsOut, _ := bgs["effects"].([]any)
		if effectsOut == nil {
			effectsOut = []any{}
		}
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"boardGame": bgObj,
			"boardGameDailyRolledCountList": []any{
				map[string]any{"roll_type": 0, "daily_rolled_count": toInt(bgs["daily_free_roll_used"], 0)},
				map[string]any{"roll_type": 1, "daily_rolled_count": toInt(bgs["daily_limited_roll_used"], 0)},
				map[string]any{"roll_type": 2, "daily_rolled_count": toInt(bgs["daily_paid_roll_used"], 0)},
			},
			"fragmentReceiveCountIncrease": map[string]any{"increased_count": 0},
			"boardGameEffectEventList":     effectsOut,
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return
	}
}

func (gs *GameState) handleSubModes(w http.ResponseWriter, r *http.Request, p string) {
	if strings.HasPrefix(p, "board_game/") {
		gs.handleBoardGame(w, r, p)
		return
	}
	if strings.HasPrefix(p, "abyssal_maze/") {
		gs.handleAbyssalMaze(w, r, p)
		return
	}
	if strings.HasPrefix(p, "slot/") {
		gs.handleSlot(w, r, p)
		return
	}

	gs.mu.RLock()
	pa := gs.buildPlayerAllAssetLocked()
	var payload map[string]any
	switch {
	case strings.HasPrefix(p, "recollection/"):
		payload = map[string]any{"result": map[string]any{
			"recollection_cleard_characters": []any{},
			"recollection_list":              []any{},
			"player_all_asset":               pa,
		}}
	default:
		payload = map[string]any{"result": map[string]any{"player_all_asset": pa}}
	}
	raw, _ := marshalJSONLocked(payload)
	gs.mu.RUnlock()
	writeRawJSON(w, 200, raw)
	gs.addLog(r.Method, "/v1/"+p, 200)
}

// normalizeImportedSave upgrades older TW 4.3.0 / EN 4.3.0 personal saves to 5.1.0 schema cleanly.
func (gs *GameState) normalizeImportedSaveLocked(parsed map[string]any) map[string]any {
	return gs.normalizeImportedSaveForModeLocked(parsed, gs.activeSlotModeLocked())
}

func (gs *GameState) normalizeImportedSaveForModeLocked(parsed map[string]any, slotMode string) map[string]any {
	res, ok := parsed["result"].(map[string]any)
	if !ok || res == nil {
		res = parsed
		parsed = map[string]any{"result": res}
	}
	setDef := func(k string, v any) {
		if _, exists := res[k]; !exists || res[k] == nil {
			res[k] = v
		}
	}
	setDef("legend_mastery_list", map[string]any{
		"legend_enhance_info_list": []any{},
		"master_enhance_info":      nil,
		"tenmei_enhance_info_list": []any{},
	})
	setDef("SubQuestSkipFilter", map[string]any{
		"chapter_selections":           []any{},
		"item_tool_stamina_enabled_r":  true,
		"item_tool_stamina_enabled_sr": true,
		"normal_skip_count":            0,
		"normal_assault_skip_count":    5,
		"hard_skip_count":              0,
		"hard_assault_skip_count":      5,
	})
	// Migrate legacy wrong SubQuestSkipFilter field names, int values & poisoned 1-based [1,2,3,4] chapter_selections
	if sqf, ok := res["SubQuestSkipFilter"].(map[string]any); ok && sqf != nil {
		if arr, ok2 := sqf["chapter_selections"].([]any); ok2 && len(arr) == 4 &&
			toInt(arr[0], -1) == 1 && toInt(arr[1], -1) == 2 && toInt(arr[2], -1) == 3 && toInt(arr[3], -1) == 4 {
			sqf["chapter_selections"] = []any{}
		}
		if _, hasNew := sqf["item_tool_stamina_enabled_r"]; !hasNew {
			if old, ok2 := sqf["item_tool_stamina_r_enabled"]; ok2 {
				sqf["item_tool_stamina_enabled_r"] = boolFromAny(old, true)
			} else {
				sqf["item_tool_stamina_enabled_r"] = true
			}
		}
		if _, hasNew := sqf["item_tool_stamina_enabled_sr"]; !hasNew {
			if old, ok2 := sqf["item_tool_stamina_sr_enabled"]; ok2 {
				sqf["item_tool_stamina_enabled_sr"] = boolFromAny(old, true)
			} else {
				sqf["item_tool_stamina_enabled_sr"] = true
			}
		}
		delete(sqf, "item_tool_stamina_r_enabled")
		delete(sqf, "item_tool_stamina_sr_enabled")
	}
	// Strip unimplemented LegendMastery Group 3 / Node 40 placeholder lock node (EffectID 999999999)
	// to prevent official LegendMasteryPageBehaviour.OnUpdateState() FirstOrDefault()==0 NRE.
	if lm, ok := res["legend_mastery_list"].(map[string]any); ok && lm != nil {
		if arr, ok := lm["legend_enhance_info_list"].([]any); ok {
			kept := make([]any, 0, len(arr))
			for _, it := range arr {
				if em, ok := it.(map[string]any); ok {
					if toInt(em["legend_mastery_group_id"], 0) == 3 && toInt(em["legend_mastery_node_id"], 0) == 40 {
						continue
					}
				}
				kept = append(kept, it)
			}
			lm["legend_enhance_info_list"] = kept
		}
	}
	// Auto-repair FavoriteUserCharacter if corrupted into a map object by legacy character/favorite handler
	switch fv := res["FavoriteUserCharacter"].(type) {
	case []any:
		// valid
	case map[string]any:
		if cid := strField(fv, "master_character_id", "characterId"); cid != "" {
			res["FavoriteUserCharacter"] = []any{cid}
		} else {
			res["FavoriteUserCharacter"] = []any{}
		}
	default:
		res["FavoriteUserCharacter"] = []any{}
	}
	// Ensure MonthlyPurchased is an object (not legacy []) and UserAssetBoxGachaGroupList is [] (not null)
	if _, ok := res["MonthlyPurchased"].(map[string]any); !ok {
		res["MonthlyPurchased"] = map[string]any{"ageType": 0, "amount": 0}
	}
	// Reset persisted SelectPick re-selection counters on save load so existing saves immediately
	// unlock unlimited re-selection (paired with select_reset_limit=999 and runtime wrap-around).
	if spArr, ok := res["UserAssetSelectPickCharacterList"].([]any); ok {
		for _, it := range spArr {
			if m, ok2 := it.(map[string]any); ok2 {
				if toInt(m["select_pick_reset_count"], 0) != 0 {
					m["select_pick_reset_count"] = 0
				}
			}
		}
	}
	setDef("UserAssetBoxGachaGroupList", []any{})
	setDef("xgHttpStatus", 200)
	if _, ok := res["paidStoneBalance"]; !ok {
		paidBal, freeBal := stoneBalancesFromResult(res)
		res["paidStoneBalance"] = paidBal
		res["freeStoneBalance"] = freeBal
	}
	setDef("UserMyPageBackgroundList", map[string]any{
		"background_id": []any{"Item_MyPageBackground_0000"},
		"still_id":      []any{},
		"story_id":      []any{},
		"bgm_id":        []any{},
	})
	setDef("daily_reward_received_list", []any{})
	setDef("TrainingNode", []any{})
	setDef("auto_sell_item_id_list", []any{})
	setDef("quest_bonus_list", []any{})
	setDef("having_mission_list", []any{})
	setDef("having_shop_list", []any{})
	setDef("item_format_list", []any{})
	setDef("present_item_format_list", []any{})
	setDef("TodayReceivedFragmentList", []any{})
	setDef("UserAssetSelectPickCharacterList", []any{})
	setDef("UserAssetGachaGroupList", []any{})
	setDef("battle_formation_list", []any{})
	setDef("preset_list", []any{})
	setDef("adventure_read_list", []any{})
	setDef("event_info_list", []any{})
	setDef("contents_release_read_list", []any{})
	setDef("contents_release_tutorial", []any{})
	setDef("engaged_character_id_list", []any{})
	setDef("UserCharacterStoryList", []any{})
	setDef("UserQuestList", []any{})
	setDef("AchievementList", []any{})
	setDef("TrialList", []any{})
	setDef("userQuestTreasureBox", []any{})
	setDef("SetSkillList", []any{})

	// Backfill all_character_max_status_list / all_equipment_max_status_list from 5.1.0 seed if missing
	if res["all_character_max_status_list"] == nil || res["all_equipment_max_status_list"] == nil {
		if b, err := gs.CoreFS.ReadFile("seed", "full_max_user_data.json"); err == nil {
			var seed map[string]any
			if json.Unmarshal(b, &seed) == nil {
				if sr, ok := seed["result"].(map[string]any); ok {
					if res["all_character_max_status_list"] == nil && sr["all_character_max_status_list"] != nil {
						res["all_character_max_status_list"] = sr["all_character_max_status_list"]
					}
					if res["all_equipment_max_status_list"] == nil && sr["all_equipment_max_status_list"] != nil {
						res["all_equipment_max_status_list"] = sr["all_equipment_max_status_list"]
					}
				}
			}
		}
	}

	// Sanitize ticket/dice expired_at so GachaPageBehaviour.Setup() Int64.Parse never fails,
	// and cap Legeroku dice at 9999 ("9,999") so the 5-char counter never wraps in UI.
	if il, ok := res["ItemList"].(map[string]any); ok {
		if arr, ok := il["AllItemList"].([]any); ok {
			for _, it := range arr {
				if m, ok := it.(map[string]any); ok {
					iid, _ := m["master_item_id"].(string)
					hasExp, _ := m["has_expired_at"].(bool)
					if hasExp || strings.HasPrefix(iid, "Item_Ticket_") || strings.HasPrefix(iid, "Item_Dice_") {
						m["has_expired_at"] = true
						m["expired_at"] = foreverUnix
					}
					if strings.HasPrefix(iid, "Item_Dice_") && toInt(m["amount"], 0) > 9999 {
						m["amount"] = 9999
					}
				}
			}
		}
	}

	// Auto-repair legacy UserMyPageBackgroundList saves:
	// - Empty bgm_id is the official default (per-tab BGM); ["Item_MyPageBGM_0000"] locks all tabs to bgm_page_0002.
	// - Strip "none" sent by older clients / SaveMyPageBgmItemIdList.
	// - Run one-time migration for legacy hardcoded ["Item_MyPageBGM_0000"] unless the user explicitly chose a BGM.
	// - Backfill default background if background_id/still_id/story_id are all empty (e.g. wiped by older change_mypage_background).
	if bgMap, ok := res["UserMyPageBackgroundList"].(map[string]any); ok {
		if bgms, ok := bgMap["bgm_id"].([]any); ok {
			if len(bgms) > 10 {
				bgMap["bgm_id"] = []any{}
			} else if cleaned, provided := sanitizeMyPageIDList(bgms); provided {
				bgMap["bgm_id"] = cleaned
			}
		}
		if res["offline_bgm_default_migrated"] != true && res["offline_user_chose_bgm"] != true {
			if bgms, ok := bgMap["bgm_id"].([]any); ok && len(bgms) == 1 && bgms[0] == "Item_MyPageBGM_0000" {
				bgMap["bgm_id"] = []any{}
			}
			res["offline_bgm_default_migrated"] = true
		}
		if bgs, ok := bgMap["background_id"].([]any); ok && len(bgs) > 10 {
			bgMap["background_id"] = []any{"Item_MyPageBackground_0000"}
		}
		if !hasNonEmptyMyPageID(bgMap["background_id"]) && !hasNonEmptyMyPageID(bgMap["still_id"]) && !hasNonEmptyMyPageID(bgMap["story_id"]) {
			bgMap["background_id"] = []any{"Item_MyPageBackground_0000"}
		}
	}

	if ud, ok := res["UserData"].(map[string]any); ok {
		nowTime := time.Now()
		now := nowTime.Unix()
		ud["loginTime"] = now
		ud["lastStaminaRecoverUnixTime"] = now
		ud["lastLoginTime"] = formatLastLoginJST(nowTime)
		if ud["isDeleted"] == true {
			ud["isDeleted"] = false
		}
		custom, _ := res["offline_custom_player_name"].(bool)
		if !custom && isDefaultPlayerName(strField(ud, "name")) {
			ud["name"] = defaultNameForLang(gs.Cfg.Language)
		}
	}

	// Auto-upgrade existing full_max saves to true JP 5.1.0 progression caps AND backfill completed missions / shop services
	// so top-left MyPage entrances stay visible with 0 red dots without wiping existing saves:
	if normalizeSlotMode(slotMode) == "full_max" {
		needSeedBackfill := false
		needLimitedRefresh := false
		needQuestRewardBackfill := false
		for _, k := range []string{"MissionProgressList", "limited_mission_progress_list", "mission_total_reward_list", "shop_service_available_list"} {
			if arr, ok := res[k].([]any); !ok || len(arr) == 0 {
				needSeedBackfill = true
				break
			}
		}
		// Detect legacy full_max saves missing SubQuest/MainQuest stars, trials, or secret treasure boxes
		subAchCnt, subTriCnt, subBoxCnt, mainBoxCnt := 0, 0, 0, 0
		if arr, ok := res["AchievementList"].([]any); ok {
			for _, it := range arr {
				if m, ok2 := it.(map[string]any); ok2 && toInt(m["quest_type"], 0) == 2 {
					subAchCnt++
				}
			}
		}
		if arr, ok := res["TrialList"].([]any); ok {
			for _, it := range arr {
				if m, ok2 := it.(map[string]any); ok2 && toInt(m["quest_type"], 0) == 2 {
					subTriCnt++
				}
			}
		}
		if arr, ok := res["userQuestTreasureBox"].([]any); ok {
			for _, it := range arr {
				if m, ok2 := it.(map[string]any); ok2 {
					switch toInt(m["quest_type"], 0) {
					case 1:
						mainBoxCnt++
					case 2:
						subBoxCnt++
					}
				}
			}
		}
		if subAchCnt < 504 || subTriCnt < 336 || subBoxCnt < 120 || mainBoxCnt < 109 {
			needQuestRewardBackfill = true
		}
		// Detect legacy limited_mission_progress_list with string group_id or numeric start_at
		if lmArr, ok := res["limited_mission_progress_list"].([]any); ok && len(lmArr) > 0 {
			if m0, ok2 := lmArr[0].(map[string]any); ok2 {
				if _, isStrGid := m0["group_id"].(string); isStrGid {
					needLimitedRefresh = true
				}
				if _, isStrStart := m0["start_at"].(string); !isStrStart {
					needLimitedRefresh = true
				}
			}
		}
		if needSeedBackfill || needLimitedRefresh || needQuestRewardBackfill {
			if b, err := gs.CoreFS.ReadFile("seed", "full_max_user_data.json"); err == nil {
				var seed map[string]any
				if json.Unmarshal(b, &seed) == nil {
					if sr, ok := seed["result"].(map[string]any); ok {
						for _, k := range []string{"MissionProgressList", "limited_mission_progress_list", "mission_total_reward_list", "shop_service_available_list"} {
							arr, ok := res[k].([]any)
							if (!ok || len(arr) == 0) || (k == "limited_mission_progress_list" && needLimitedRefresh) {
								if sv, ok2 := sr[k]; ok2 && sv != nil {
									res[k] = sv
								}
							}
						}
						if needQuestRewardBackfill {
							for _, k := range []string{"AchievementList", "TrialList", "userQuestTreasureBox"} {
								if sv, ok2 := sr[k].([]any); ok2 && len(sv) > 0 {
									res[k] = deepCloneAny(sv)
								}
							}
						}
					}
				}
			}
		}
		// Auto-fix BeginnerMission_* MissionType=3 (official IL2CPP _userMissionBeginnerDictionary key)
		if mpArr, ok := res["MissionProgressList"].([]any); ok {
			for _, it := range mpArr {
				if mm, ok := it.(map[string]any); ok {
					if mid, _ := mm["MissionId"].(string); strings.HasPrefix(mid, "BeginnerMission_") {
						mm["MissionType"] = 3
					}
				}
			}
		}
		if cl, ok := res["CharacterList"].(map[string]any); ok {
			for _, key := range []string{"mainCharacterList", "supportCharacterList"} {
				if arr, ok := cl[key].([]any); ok {
					for _, it := range arr {
						if ch, ok := it.(map[string]any); ok {
							if toInt(ch["level"], 1) >= 120 && toInt(ch["class_level"], 0) < 4 {
								ch["class_level"] = 4
							}
						}
					}
				}
			}
		}
		if mb, ok := res["memory_book"].(map[string]any); ok {
			if arr, ok := mb["memory_book_node_list"].([]any); ok {
				for _, it := range arr {
					if m, ok := it.(map[string]any); ok && toInt(m["level"], 0) < 10 {
						m["level"] = 10
					}
				}
			}
		}
		if il, ok := res["ItemList"].(map[string]any); ok {
			if arr, ok := il["amulet_list"].([]any); ok {
				for _, it := range arr {
					if am, ok := it.(map[string]any); ok {
						if toInt(am["max_level"], 0) < 50 {
							am["max_level"] = 50
						}
						if toInt(am["current_level"], 0) < 50 {
							am["current_level"] = 50
						}
						if toInt(am["max_exp"], 0) < 50000 {
							am["max_exp"] = 50000
							am["current_exp"] = 50000
						}
					}
				}
			}
			if arr, ok := il["EquipmentList"].([]any); ok {
				for _, it := range arr {
					if eq, ok := it.(map[string]any); ok {
						if toInt(eq["MaxLevel"], 0) < 50 {
							eq["MaxLevel"] = 50
						}
						if toInt(eq["CurrentLevel"], 0) < 50 {
							eq["CurrentLevel"] = 50
						}
						if toInt(eq["MaxExp"], 0) < 50000 {
							eq["MaxExp"] = 50000
							eq["CurrentExp"] = 50000
						}
					}
				}
			}
		}
	} else if normalizeSlotMode(slotMode) == "part1_clear" {
		// Losslessly backfill stars/trials/secret boxes for legacy part1_clear saves that cleared Sub Ch 1-6 without rewards
		hasClearedSub1 := false
		if uqs, ok := res["UserQuestList"].([]any); ok {
			for _, it := range uqs {
				if m, ok2 := it.(map[string]any); ok2 && strField(m, "MasterQuestId") == "Sub_01_01_Normal_b" && toInt(m["TotalClearCount"], 0) > 0 {
					hasClearedSub1 = true
					break
				}
			}
		}
		hasSubAch := false
		if arr, ok := res["AchievementList"].([]any); ok {
			for _, it := range arr {
				if m, ok2 := it.(map[string]any); ok2 && toInt(m["quest_type"], 0) == 2 {
					hasSubAch = true
					break
				}
			}
		}
		if hasClearedSub1 && !hasSubAch {
			if b, err := gs.CoreFS.ReadFile("seed", "full_max_user_data.json"); err == nil {
				var seed map[string]any
				if json.Unmarshal(b, &seed) == nil {
					if sr, ok := seed["result"].(map[string]any); ok {
						if sv, ok2 := sr["AchievementList"].([]any); ok2 && len(sv) > 0 {
							syncQuestRewardsForClearedQuests(res, sr, map[int]bool{1: true, questTypeSub: true})
						}
					}
				}
			}
		}
	}
	if _, ok := res["preset_list"]; ok {
		res["preset_list"] = sanitizePresetList(res["preset_list"])
	}
	// Always ensure master_rank_data carries the complete 20-jewel + 181-cost contract
	// (prevents CharacterPageTopBehaviour.Setup() L299 NullReferenceException & stuck header resource bar).
	gs.healMasterRankDataLocked(res)
	// Losslessly upgrade legacy rough-multiplier saves to exact JP 5.1.0 official StatusList
	gs.migrateSaveStatusFormulaLocked(res)
	// Ensure owned characters all carry their official InitialSkillId in SetSkillList
	if cl, ok := res["CharacterList"].(map[string]any); ok && cl != nil {
		prevUD := gs.UserData
		gs.UserData = parsed
		for _, ck := range []string{"mainCharacterList", "supportCharacterList"} {
			if arr, ok2 := cl[ck].([]any); ok2 {
				for _, it := range arr {
					if ch, ok3 := it.(map[string]any); ok3 {
						if cid := strField(ch, "master_character_id"); cid != "" {
							gs.ensureInitialSkillsLocked(cid)
						}
					}
				}
			}
		}
		gs.enforceInfiniteCapsLocked()
		gs.UserData = prevUD
	}
	return parsed
}
