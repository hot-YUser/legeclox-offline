package offlinecore

import (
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

func (gs *GameState) resolveBannerPoolsLocked(groupID, gachaID string) (pickups, ssr, sr, rPool []string) {
	if groupID == "" && gachaID != "" {
		if m, ok := gs.Catalog["gacha_id_to_group"].(map[string]any); ok {
			if g, ok := m[gachaID].(string); ok {
				groupID = g
			}
		}
	}
	if gp, ok := gs.Catalog["gacha_pools"].(map[string]any); ok {
		if entry, ok := gp[groupID].(map[string]any); ok {
			pickups = strSliceFromAny(entry["pickups"])
			ssr = strSliceFromAny(entry["ssr"])
			sr = strSliceFromAny(entry["sr"])
			rPool = strSliceFromAny(entry["r"])
		}
	}
	// Check user's selected PickUp characters for this banner
	res := gs.resultMapLocked()
	if selArr, ok := res["UserAssetSelectPickCharacterList"].([]any); ok {
		for _, it := range selArr {
			if m, ok := it.(map[string]any); ok {
				if m["gacha_group_id"] == groupID || m["GachaGroupId"] == groupID {
					for _, cid := range strSliceFromAny(m["master_character_id_list"]) {
						pickups = append(pickups, cid)
					}
				}
			}
		}
	}
	// Global rarity fallbacks
	if glob, ok := gs.Catalog["global_pools"].(map[string]any); ok {
		if len(ssr) == 0 {
			ssr = strSliceFromAny(glob["ssr"])
		}
		if len(sr) == 0 {
			sr = strSliceFromAny(glob["sr"])
		}
		if len(rPool) == 0 {
			rPool = strSliceFromAny(glob["r"])
		}
	}
	if len(ssr) == 0 {
		if mm, ok := gs.Catalog["main_chars"].(map[string]any); ok {
			for k := range mm {
				ssr = append(ssr, k)
			}
		}
	}
	if len(sr) == 0 {
		sr = ssr
	}
	if len(rPool) == 0 {
		rPool = sr
	}
	return
}

func (gs *GameState) handleGachaRollV2(w http.ResponseWriter, r *http.Request) {
	body := readJSONBody(r)
	groupID := strField(body, "gachaGroupId", "gacha_group_id", "GachaGroupId")
	gachaID := strField(body, "gachaId", "gacha_id", "GachaId")
	buttonID := strField(body, "buttonId", "button_id", "ButtonId")
	appearNum := intField(body, 1, "appearNumber", "appear_number", "AppearNumber")
	count := 10
	bLow := strings.ToLower(buttonID)
	if strings.Contains(buttonID, "1回") || strings.Contains(bLow, "single") || strings.HasSuffix(buttonID, "_1") {
		count = 1
	}

	gs.mu.Lock()
	suppMap, _ := gs.Catalog["support_chars"].(map[string]any)
	pickups, ssrPool, srPool, rPool := gs.resolveBannerPoolsLocked(groupID, gachaID)
	pickupSet := make(map[string]bool, len(pickups))
	for _, p := range pickups {
		pickupSet[p] = true
	}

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

	nowSec := time.Now().Unix()
	emissions := make([]map[string]any, 0, count)
	hasPickup := false
	for i := 0; i < count; i++ {
		roll := rand.Intn(1000)
		var cid string
		if roll < 30 { // 3.0% SSR
			if len(pickups) > 0 && rand.Intn(100) < 55 {
				cid = pickups[rand.Intn(len(pickups))]
			} else if len(ssrPool) > 0 {
				cid = ssrPool[rand.Intn(len(ssrPool))]
			}
		} else if roll < 210 || (count >= 10 && i == count-1) { // 18% SR (10th pull guaranteed SR+)
			if len(srPool) > 0 {
				cid = srPool[rand.Intn(len(srPool))]
			}
		} else {
			if len(rPool) > 0 {
				cid = rPool[rand.Intn(len(rPool))]
			}
		}
		if cid == "" && len(ssrPool) > 0 {
			cid = ssrPool[rand.Intn(len(ssrPool))]
		}
		if cid == "" {
			cid = "Ch002700103"
		}
		if pickupSet[cid] {
			hasPickup = true
		}

		_, isSupp := suppMap[cid]
		var isNew bool
		if isSupp {
			isNew = !ownedSupp[cid]
			if isNew {
				ownedSupp[cid] = true
				gs.addSupportCharLocked(cid)
			}
		} else {
			isNew = !ownedMain[cid]
			if isNew {
				ownedMain[cid] = true
				gs.addMainCharLocked(cid)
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
	_ = gs.saveUserDataLocked()
	_ = gs.saveGachaHistLocked()
	pa := gs.buildPlayerAllAssetLocked()
	gs.mu.Unlock()

	writeJSON(w, 200, map[string]any{"result": map[string]any{
		"player_all_asset":       pa,
		"bonus_player_all_asset": emptyPlayerAllAsset(),
		"CurrentGachaInfo": map[string]any{
			"GachaGroupId": groupID,
			"AppearNumber": appearNum,
			"GachaId":      gachaID,
			"ButtonId":     buttonID,
			"TryRollCount": count,
			"ForceReset":   false,
		},
		"BonusList": []any{},
		"GachaEmisions": map[string]any{
			"GachaEmissions":            emissions,
			"IsContainsPickUpCharacter": hasPickup,
		},
		"UserAssetGachaGroupList":       []any{},
		"UserAssetBoxGachaGroupList":    []any{},
		"isGachaPeriod":                 true,
		"MissionProgressList":           []any{},
		"limited_mission_progress_list": []any{},
	}})
	gs.addLog(r.Method, "/v1/gacha/roll", 200)
}

func (gs *GameState) handleGachaSelectCharacter(w http.ResponseWriter, r *http.Request) {
	body := readJSONBody(r)
	gid := strField(body, "gacha_group_id", "gachaGroupId", "GachaGroupId")
	ids := strSliceFromAny(body["master_character_id_list"])
	if len(ids) == 0 {
		ids = strSliceFromAny(body["character_id_list"])
	}
	gs.mu.Lock()
	res := gs.resultMapLocked()
	arr, _ := res["UserAssetSelectPickCharacterList"].([]any)
	entry := map[string]any{
		"gacha_group_id":           gid,
		"master_character_id_list": ids,
	}
	replaced := false
	for i, it := range arr {
		if m, ok := it.(map[string]any); ok && m["gacha_group_id"] == gid {
			arr[i] = entry
			replaced = true
			break
		}
	}
	if !replaced && gid != "" {
		arr = append(arr, entry)
	}
	res["UserAssetSelectPickCharacterList"] = arr
	_ = gs.saveUserDataLocked()
	gs.mu.Unlock()
	writeJSON(w, 200, map[string]any{"result": map[string]any{
		"UserAssetSelectPickCharacterList": arr,
	}})
	gs.addLog(r.Method, "/v1/gacha/select_character", 200)
}

func (gs *GameState) handleGachaProvidingRatioV2(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	tid := q.Get("first_table_id")
	gid := q.Get("gacha_group_id")
	if tid == "" {
		tid = gid
	}
	if tid != "" {
		baseTid := strings.TrimPrefix(tid, "First_")
		cands := []string{
			filepath.Join(gs.ArchiveDir, "server_data", "live_api_captures", "gacha_ratios", "ratio_"+baseTid+".json"),
			filepath.Join(gs.ArchiveDir, "server_data", "live_api_captures", "gacha_ratios", tid+".json"),
			filepath.Join(gs.ArchiveDir, "server_data", "live_api_captures", "gacha_ratios", "select_"+baseTid+".json"),
		}
		for _, c := range cands {
			if b, err := os.ReadFile(c); err == nil {
				writeRawJSON(w, 200, b)
				gs.addLog(r.Method, r.URL.Path, 200)
				return
			}
		}
	}
	// Synthesize accurate providing_ratio_item list from game_catalog.json
	gs.mu.RLock()
	pickups, ssr, sr, rPool := gs.resolveBannerPoolsLocked(gid, strings.TrimPrefix(tid, "First_"))
	gs.mu.RUnlock()
	puSet := map[string]bool{}
	for _, c := range pickups {
		puSet[c] = true
	}
	items := make([]map[string]any, 0, len(ssr)+len(sr)+len(rPool))
	addTier := func(list []string, totalPct float64, partType int) {
		if len(list) == 0 {
			return
		}
		each := totalPct / float64(len(list))
		ratioStr := fmt.Sprintf("%.5f", each)
		for _, cid := range list {
			items = append(items, map[string]any{
				"gacha_type":               1,
				"first_table_id":           tid,
				"gacha_display_parts_type": partType,
				"is_pickup":                puSet[cid],
				"item_format":              map[string]any{"sheet_type": 2, "master_id": cid, "amount": 1},
				"providing_ratio":          ratioStr,
				"valid_date":               "",
			})
		}
	}
	addTier(ssr, 3.0, 31)
	addTier(sr, 18.0, 32)
	addTier(rPool, 79.0, 33)
	writeJSON(w, 200, map[string]any{"result": map[string]any{
		"master_gacha":         map[string]any{"providing_ratio_item": items},
		"providing_ratio_list": items,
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

func (gs *GameState) handleCharacterMutationV2(w http.ResponseWriter, r *http.Request, p string) {
	body := readJSONBody(r)
	cid := strField(body, "master_character_id", "character_id", "characterId", "MasterCharacterId")
	uid := intField(body, 0, "userCharacterId", "user_character_id", "id")

	gs.mu.Lock()
	res := gs.resultMapLocked()
	switch p {
	case "character/favorite":
		if cid != "" {
			res["FavoriteUserCharacter"] = map[string]any{
				"master_character_id": cid,
				"favorite_type":       intField(body, 1, "favorite_type", "type"),
			}
		}
	case "character/engage":
		if cid != "" {
			arr, _ := res["engaged_character_id_list"].([]any)
			found := false
			for _, v := range arr {
				if v == cid {
					found = true
					break
				}
			}
			if !found {
				res["engaged_character_id_list"] = append(arr, cid)
			}
		}
	case "character/enhance", "character/enhance_bulk":
		applyEnh := func(targetCID string, targetUID int, items []any) {
			if ch, isSupp := gs.findCharLocked(targetCID, targetUID); ch != nil {
				addLv := 5
				if len(items) > 0 {
					total := 0
					for _, it := range items {
						if im, ok := it.(map[string]any); ok {
							total += toInt(im["amount"], toInt(im["useCount"], 1))
						}
					}
					if total > 0 {
						addLv = total
					}
				}
				lv := toInt(ch["level"], 1) + addLv
				if lv > 120 {
					lv = 120
				}
				ch["level"] = lv
				ch["exp"] = lv * lv * 650
				gs.recalcCharStatusLocked(ch, isSupp)
			}
		}
		if bulk, ok := body["bulkInfoList"].([]any); ok && len(bulk) > 0 {
			for _, bi := range bulk {
				if bm, ok := bi.(map[string]any); ok {
					items, _ := bm["itemList"].([]any)
					applyEnh(strField(bm, "characterId", "master_character_id"), intField(bm, 0, "userCharacterId"), items)
				}
			}
		} else {
			items, _ := body["itemList"].([]any)
			applyEnh(cid, uid, items)
		}
	case "character/break_limit", "character/break_limit_bulk":
		if ch, isSupp := gs.findCharLocked(cid, uid); ch != nil {
			bl := toInt(ch["break_limit"], 1) + 1
			if bl > 6 {
				bl = 6
			}
			ch["break_limit"] = bl
			gs.recalcCharStatusLocked(ch, isSupp)
		}
	case "character/class_up":
		if ch, isSupp := gs.findCharLocked(cid, uid); ch != nil {
			clv := toInt(ch["class_level"], 0) + 1
			if clv > 3 {
				clv = 3
			}
			ch["class_level"] = clv
			gs.recalcCharStatusLocked(ch, isSupp)
		}
	case "character/favorability":
		if ch, isSupp := gs.findCharLocked(cid, uid); ch != nil {
			flv := toInt(ch["favorability_level"], 1) + 1
			if flv > 20 {
				flv = 20
			}
			ch["favorability_level"] = flv
			ch["favorability_exp"] = flv * 4500
			gs.recalcCharStatusLocked(ch, isSupp)
			gs.unlockStoriesForCharLocked(strField(ch, "master_character_id"))
		}
	case "character/equip_equipment":
		eqID := toInt64(body["equipment_user_asset_id"], toInt64(body["equipmentUserAssetId"], toInt64(body["targetEquipmentUserId"], 0)))
		cat := intField(body, 1, "owner_character_category", "characterCategory", "type")
		if il, ok := res["ItemList"].(map[string]any); ok {
			if arr, ok := il["EquipmentList"].([]any); ok {
				for _, it := range arr {
					if em, ok := it.(map[string]any); ok && toInt64(em["Id"], -1) == eqID {
						if cid == "" {
							em["OwnerCharacterId"] = nil
							em["OwnerCharacterCategory"] = 0
						} else {
							em["OwnerCharacterId"] = cid
							em["OwnerCharacterCategory"] = cat
						}
					}
				}
			}
		}
	case "character/equip_amulet":
		amID := toInt64(body["amulet_user_asset_id"], toInt64(body["amuletUserAssetId"], toInt64(body["targetAmuletUserId"], 0)))
		cat := intField(body, 1, "owner_character_category", "characterCategory", "type")
		if il, ok := res["ItemList"].(map[string]any); ok {
			if arr, ok := il["amulet_list"].([]any); ok {
				for _, it := range arr {
					if am, ok := it.(map[string]any); ok && toInt64(am["id"], -1) == amID {
						if cid == "" {
							am["owner_character_id"] = nil
							am["owner_character_category"] = 0
						} else {
							am["owner_character_id"] = cid
							am["owner_character_category"] = cat
						}
					}
				}
			}
		}
	case "character/link_support":
		suppCID := strField(body, "support_character_id", "supportCharacterId", "master_character_id")
		mainCID := strField(body, "main_character_id", "mainCharacterId", "linked_character_id")
		if ch, _ := gs.findCharLocked(suppCID, 0); ch != nil {
			ch["LinkedCharacterId"] = mainCID
			if mainCID != "" {
				ch["LinkedCharacterType"] = 1
			} else {
				ch["LinkedCharacterType"] = 0
			}
		}
	case "character/change_skill":
		if cid != "" {
			if skList, ok := body["skill_id_list"].([]any); ok {
				arr, _ := res["SetSkillList"].([]any)
				kept := make([]any, 0, len(arr))
				for _, it := range arr {
					if sm, ok := it.(map[string]any); ok && sm["master_character_id"] != cid {
						kept = append(kept, sm)
					}
				}
				for i, sk := range skList {
					if s, ok := sk.(string); ok && s != "" {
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
		}
	}
	_ = gs.saveUserDataLocked()
	pa := gs.buildPlayerAllAssetLocked()
	fav := res["FavoriteUserCharacter"]
	eng := res["engaged_character_id_list"]
	stories := res["UserCharacterStoryList"]
	gs.mu.Unlock()

	writeJSON(w, 200, map[string]any{"result": map[string]any{
		"player_all_asset":              pa,
		"FavoriteUserCharacter":         fav,
		"engaged_character_id_list":     eng,
		"UserCharacterStoryList":        stories,
		"MissionProgressList":           []any{},
		"limited_mission_progress_list": []any{},
	}})
	gs.addLog(r.Method, "/v1/"+p, 200)
}

func (gs *GameState) handleBaggageAndGrowth(w http.ResponseWriter, r *http.Request, p string) {
	body := readJSONBody(r)
	gs.mu.Lock()
	res := gs.resultMapLocked()

	switch {
	case strings.HasPrefix(p, "baggage/"):
		il, _ := res["ItemList"].(map[string]any)
		if p == "baggage/set_auto_sell_item" {
			if arr, ok := body["auto_sell_item_id_list"].([]any); ok {
				res["auto_sell_item_id_list"] = arr
			}
		} else if il != nil {
			eqID := toInt64(body["targetEquipmentUserId"], toInt64(body["equipment_user_asset_id"], toInt64(body["id"], 0)))
			amID := toInt64(body["targetAmuletUserId"], toInt64(body["amulet_user_asset_id"], toInt64(body["id"], 0)))
			if strings.Contains(strings.ToLower(p), "equipment") && eqID > 0 {
				if arr, ok := il["EquipmentList"].([]any); ok {
					for _, it := range arr {
						if em, ok := it.(map[string]any); ok && toInt64(em["Id"], -1) == eqID {
							lp := strings.ToLower(p)
							if strings.Contains(lp, "enhance") {
								maxLv := toInt(em["MaxLevel"], 50)
								cur := toInt(em["CurrentLevel"], 1) + 5
								if cur > maxLv {
									cur = maxLv
								}
								em["CurrentLevel"] = cur
							} else if strings.Contains(lp, "breaklimit") {
								bl := toInt(em["break_limit"], 0) + 1
								if bl > 5 {
									bl = 5
								}
								em["break_limit"] = bl
							} else if strings.Contains(lp, "enchant") && strings.Contains(lp, "start") {
								em["previewEnchantId"] = strField(body, "enchantId", "master_enchant_id")
								if em["previewEnchantId"] == "" {
									em["previewEnchantId"] = "Enchant_04"
								}
							} else if strings.Contains(lp, "enchant") && strings.Contains(lp, "fix") {
								if prev, ok := em["previewEnchantId"].(string); ok && prev != "" {
									em["currentEnchantId"] = prev
								}
								em["previewEnchantId"] = nil
							} else if strings.Contains(lp, "lock") {
								cur, _ := em["HasLocked"].(bool)
								em["HasLocked"] = !cur
							}
						}
					}
				}
			}
			if strings.Contains(strings.ToLower(p), "amulet") && amID > 0 {
				if arr, ok := il["amulet_list"].([]any); ok {
					for _, it := range arr {
						if am, ok := it.(map[string]any); ok && toInt64(am["id"], -1) == amID {
							lp := strings.ToLower(p)
							if strings.Contains(lp, "enhance") {
								cur := toInt(am["current_level"], 1) + 5
								if cur > 20 {
									cur = 20
								}
								am["current_level"] = cur
							} else if strings.Contains(lp, "break") {
								bl := toInt(am["break_limit"], 0) + 1
								if bl > 5 {
									bl = 5
								}
								am["break_limit"] = bl
							} else if strings.Contains(lp, "lock") {
								cur, _ := am["has_locked"].(bool)
								am["has_locked"] = !cur
							}
						}
					}
				}
			}
		}

	case strings.HasPrefix(p, "training_board/"):
		cid := strField(body, "master_character_id", "characterId", "MasterCharacterId")
		nid := strField(body, "node_id", "nodeId", "NodeId")
		if cid != "" && nid != "" {
			arr, _ := res["TrainingNode"].([]any)
			updated := false
			for _, it := range arr {
				if m, ok := it.(map[string]any); ok && m["MasterCharacterId"] == cid && m["NodeId"] == nid {
					m["Level"] = toInt(m["Level"], 0) + 1
					updated = true
					break
				}
			}
			if !updated {
				arr = append(arr, map[string]any{
					"MasterCharacterId": cid,
					"MasterStatusCode":  "ユーザ用1",
					"NodeId":            nid,
					"BoardType":         intField(body, 1, "board_type", "boardType", "BoardType"),
					"NodeMassX":         intField(body, 1, "node_mass_x", "NodeMassX"),
					"NodeMassY":         intField(body, 1, "node_mass_y", "NodeMassY"),
					"Level":             1,
				})
				res["TrainingNode"] = arr
			}
		}

	case strings.HasPrefix(p, "memory_book/"):
		mb, _ := res["memory_book"].(map[string]any)
		if mb == nil {
			mb = map[string]any{"memory_book_page_list": []any{}, "memory_book_node_list": []any{}}
			res["memory_book"] = mb
		}
		nid := strField(body, "master_node_id", "node_id", "nodeId")
		if nid != "" {
			arr, _ := mb["memory_book_node_list"].([]any)
			found := false
			for _, it := range arr {
				if m, ok := it.(map[string]any); ok && m["master_node_id"] == nid {
					m["level"] = toInt(m["level"], 0) + 1
					found = true
					break
				}
			}
			if !found {
				mb["memory_book_node_list"] = append(arr, map[string]any{"master_node_id": nid, "level": 1})
			}
		}

	case strings.HasPrefix(p, "master_rank/"):
		mrd, _ := res["master_rank_data"].(map[string]any)
		if mrd == nil {
			mrd = map[string]any{"master_rank": 0, "jewel_list": []any{}, "completed": false}
			res["master_rank_data"] = mrd
		}
		jid := strField(body, "jewel_id", "master_rank_id", "jewelId")
		if jid != "" {
			arr, _ := mrd["jewel_list"].([]any)
			arr = append(arr, map[string]any{
				"jewel_id":          jid,
				"released":          true,
				"released_at":       time.Now().Unix(),
				"completed_count":   1,
				"release_cost_list": []any{},
			})
			mrd["jewel_list"] = arr
			mrd["master_rank"] = len(arr)
		}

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
		if mlv := intField(body, 0, "master_enhance_level", "master_mastery_level"); mlv > 0 {
			lm["master_enhance_info"] = map[string]any{"master_mastery_level": mlv}
		}
		if tgid := intField(body, 0, "tenmei_enhance_group_id", "tenmei_mastery_group_id"); tgid > 0 {
			tlv := intField(body, 1, "tenmei_enhance_level", "tenmei_mastery_level")
			arr, _ := lm["tenmei_enhance_info_list"].([]any)
			updated := false
			for _, it := range arr {
				if m, ok := it.(map[string]any); ok && toInt(m["tenmei_mastery_group_id"], 0) == tgid {
					m["tenmei_mastery_level"] = tlv
					updated = true
					break
				}
			}
			if !updated {
				lm["tenmei_enhance_info_list"] = append(arr, map[string]any{
					"tenmei_mastery_group_id": tgid,
					"tenmei_mastery_level":    tlv,
				})
			}
		}
		if list, ok := body["legend_enhance_list"].([]any); ok {
			arr, _ := lm["legend_enhance_info_list"].([]any)
			for _, it := range list {
				if bm, ok := it.(map[string]any); ok {
					gid := toInt(bm["legend_mastery_group_id"], 0)
					nid := toInt(bm["legend_mastery_node_id"], 0)
					ulv := toInt(bm["update_level"], 1)
					found := false
					for _, ex := range arr {
						if em, ok := ex.(map[string]any); ok && toInt(em["legend_mastery_group_id"], 0) == gid && toInt(em["legend_mastery_node_id"], 0) == nid {
							em["legend_mastery_node_level"] = ulv
							found = true
							break
						}
					}
					if !found && gid > 0 && nid > 0 {
						arr = append(arr, map[string]any{
							"legend_mastery_group_id":   gid,
							"legend_mastery_node_id":    nid,
							"legend_mastery_node_level": ulv,
						})
					}
				}
			}
			lm["legend_enhance_info_list"] = arr
		}

	case strings.HasPrefix(p, "preset/"):
		pid := strField(body, "presetMasterId", "preset_master_id")
		if pid != "" {
			arr, _ := res["preset_list"].([]any)
			entry := map[string]any{
				"preset_master_id": pid,
				"formation":        body["formationParameter"],
				"parameters":       body["parameters"],
			}
			updated := false
			for i, it := range arr {
				if m, ok := it.(map[string]any); ok && m["preset_master_id"] == pid {
					arr[i] = entry
					updated = true
					break
				}
			}
			if !updated {
				arr = append(arr, entry)
			}
			res["preset_list"] = arr
		}
	}

	_ = gs.saveUserDataLocked()
	pa := gs.buildPlayerAllAssetLocked()
	ud := res["UserData"]
	tb := res["TrainingNode"]
	mb := res["memory_book"]
	mrd := res["master_rank_data"]
	lm := res["legend_mastery_list"]
	presets := res["preset_list"]
	gs.mu.Unlock()

	writeJSON(w, 200, map[string]any{"result": map[string]any{
		"player_all_asset":              pa,
		"userData":                      ud,
		"UserData":                      ud,
		"TrainingNode":                  tb,
		"memory_book":                   mb,
		"master_rank_data":              mrd,
		"legend_mastery_list":           lm,
		"preset_list":                   presets,
		"MissionProgressList":           []any{},
		"limited_mission_progress_list": []any{},
	}})
	gs.addLog(r.Method, "/v1/"+p, 200)
}

func (gs *GameState) handleShopV2(w http.ResponseWriter, r *http.Request, p string) {
	body := readJSONBody(r)
	gs.mu.Lock()
	if strings.Contains(p, "exchange") && !strings.Contains(p, "list") {
		itemID := strField(body, "master_item_id", "item_id", "goods_id", "goodsId")
		qty := intField(body, 1, "count", "amount", "exchange_count", "buyCount")
		if itemID != "" {
			gs.addOrIncrementItemLocked(itemID, qty)
			_ = gs.saveUserDataLocked()
		}
	}
	pa := gs.buildPlayerAllAssetLocked()
	ud := gs.resultMapLocked()["UserData"]
	gs.mu.Unlock()
	writeJSON(w, 200, map[string]any{"result": map[string]any{
		"normal_goods":                  []any{},
		"shop_stone_product":            []any{},
		"event_goods":                   []any{},
		"re_event_goods":                []any{},
		"exchange_list":                 []any{},
		"player_all_asset":              pa,
		"userData":                      ud,
		"MissionProgressList":           []any{},
		"limited_mission_progress_list": []any{},
	}})
	gs.addLog(r.Method, "/v1/"+p, 200)
}

func (gs *GameState) handleSubModes(w http.ResponseWriter, r *http.Request, p string) {
	gs.mu.RLock()
	pa := gs.buildPlayerAllAssetLocked()
	ud := gs.resultMapLocked()["UserData"]
	gs.mu.RUnlock()

	switch {
	case strings.HasPrefix(p, "abyssal_maze/"):
		writeJSON(w, 200, map[string]any{"result": map[string]any{
			"abyssal_maze_info":                   map[string]any{"current_stage": 1, "is_playing": false},
			"abyssal_maze_selectable_door_list":   []any{},
			"abyssal_maze_selectable_effect_list": []any{},
			"abyssal_maze_cleared_battle_list":    []any{},
			"ranking_list":                        []any{},
			"player_all_asset":                    pa,
			"userData":                            ud,
		}})
	case strings.HasPrefix(p, "board_game/"):
		writeJSON(w, 200, map[string]any{"result": map[string]any{
			"board_game_info": map[string]any{"current_mass_index": 0, "lap_count": 1},
			"board_game_result": map[string]any{
				"stopMassIndex":     1,
				"invokeEventId":     0,
				"invokeEventType":   0,
				"diceNumber":        rand.Intn(6) + 1,
				"receiveMassReward": []any{},
			},
			"reward_history_list": []any{},
			"player_all_asset":    pa,
			"userData":            ud,
		}})
	case strings.HasPrefix(p, "slot/"):
		writeJSON(w, 200, map[string]any{"result": map[string]any{
			"slot_data": map[string]any{"play_count": 0, "bonus_point": 0},
			"slot_bonus_result": map[string]any{
				"play_count":                     1,
				"added_count":                    1,
				"design_reward_item_format_list": []any{},
			},
			"item_format_list": []any{},
			"player_all_asset": pa,
			"userData":         ud,
		}})
	case strings.HasPrefix(p, "recollection/"):
		writeJSON(w, 200, map[string]any{"result": map[string]any{
			"recollection_cleard_characters": []any{},
			"recollection_list":              []any{},
			"player_all_asset":               pa,
		}})
	default:
		writeJSON(w, 200, map[string]any{"result": map[string]any{"player_all_asset": pa}})
	}
	gs.addLog(r.Method, "/v1/"+p, 200)
}

// normalizeImportedSave upgrades older TW 4.3.0 / EN 4.3.0 personal saves to 5.1.0 schema cleanly.
func (gs *GameState) normalizeImportedSaveLocked(parsed map[string]any) map[string]any {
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
		"player_account_id":           100001,
		"chapter_selections":          []any{1, 2, 3, 4},
		"item_tool_stamina_r_enabled": 1,
		"item_tool_stamina_sr_enabled": 1,
		"normal_skip_count":           0,
		"normal_assault_skip_count":   5,
		"hard_skip_count":             0,
		"hard_assault_skip_count":     5,
	})
	setDef("UserMyPageBackgroundList", map[string]any{
		"background_id": []any{"Item_MyPageBackground_0000"},
		"still_id":      []any{},
		"story_id":      []any{},
		"bgm_id":        []any{"Item_MyPageBGM_0000"},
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

	// Sanitize ticket/dice expired_at so GachaPageBehaviour.Setup() Int64.Parse never fails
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
				}
			}
		}
	}
	if ud, ok := res["UserData"].(map[string]any); ok {
		now := time.Now().Unix()
		ud["loginTime"] = now
		ud["lastStaminaRecoverUnixTime"] = now
		ud["lastLoginTime"] = time.Now().Format("2006-01-02 15:04:05")
		if ud["isDeleted"] == true {
			ud["isDeleted"] = false
		}
	}
	return parsed
}
