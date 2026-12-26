package offlinecore

import (
	"fmt"
	"math"
	"math/rand"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	offlineMaxStaminaCap   = 9999
	offlinePaidStoneCap    = 999999
	offlineUserLvMax       = 100
	offlineUserRankGoldMul = 100 // GroundRule.csv: UserRank_To_Gold_Rate = 100
)

var offlineJST = time.FixedZone("JST", 9*3600)

// contentTutorialUnlockTypes lists UnlockContent enum values that have a Content_* tutorial
// in JP 5.1.0 Tutorial/TutorialCondition.csv (Flag=True, IsMyPage=False; excludes MyPage_MasterRank=700).
// QuestMapPageBehaviour reads only _unlockModelList[0] when multiple features unlock in the same battle.
var contentTutorialUnlockTypes = map[int]bool{
	100: true, // Content_Mypage (No=3)
	200: true, // Content_SpQuest (No=6)
	203: true, // Content_Invasion (No=13)
	205: true, // Content_TowerQuest (No=19)
	206: true, // Content_SubQuest (No=4)
	301: true, // Content_SupportChara_TB_World (No=7)
	302: true, // Content_MemoryBook (No=17)
	303: true, // Content_Enchant_World (No=14)
}

func formatLastLoginJST(t time.Time) string {
	return t.In(offlineJST).Format("2006-01-02 15:04:05")
}

// buildInvasionQuestSlotsLocked builds always-available offline TemporaryInvasion slots
// matching JP 5.1.0 Assembly-CSharp__13.cpp TemporaryInvasion schema:
// {InvasionQuestType: int32, SubGroupNumber: int32, VisibleStartTime: int64, VisibleEndTime: int64}.
// VisibleStartTime/VisibleEndTime are Unix seconds (TimeUtility.ConvertDateTimeFromUnixTime).
// Types 2..6 correspond to Gold, CharaExp, Equipment, EquipExp, and MemoryBook in Quest/InvasionQuest.csv.
func (gs *GameState) buildInvasionQuestSlotsLocked() []any {
	now := time.Now().Unix()
	startSec := now - 86400
	endSec := now + 10*365*86400
	types := []int{2, 3, 4, 5, 6}
	out := make([]any, 0, len(types))
	for _, qt := range types {
		out = append(out, map[string]any{
			"InvasionQuestType": qt,
			"SubGroupNumber":    1,
			"VisibleStartTime":  startSec,
			"VisibleEndTime":    endSec,
		})
	}
	return out
}

// rolloverPeriodicCountersLocked resets daily/weekly/monthly offline counters on JST (UTC+9) boundaries.
// On first sight of missing offline_last_reset_* keys, it initializes them without clearing existing progress.
// Returns true if any state key or counter changed.
func (gs *GameState) rolloverPeriodicCountersLocked(now time.Time) bool {
	res := gs.resultMapLocked()
	jst := now.In(offlineJST)
	curDay := jst.Format("2006-01-02")
	isoYr, isoWk := jst.ISOWeek()
	curWeek := fmt.Sprintf("%04d-W%02d", isoYr, isoWk)
	curMonth := jst.Format("2006-01")

	lastDay := strField(res, "offline_last_reset_day")
	lastWeek := strField(res, "offline_last_reset_week")
	lastMonth := strField(res, "offline_last_reset_month")

	changed := false
	dayChanged := false
	weekChanged := false
	monthChanged := false

	if lastDay == "" {
		res["offline_last_reset_day"] = curDay
		changed = true
	} else if lastDay != curDay {
		res["offline_last_reset_day"] = curDay
		dayChanged = true
		changed = true
	}
	if lastWeek == "" {
		res["offline_last_reset_week"] = curWeek
		changed = true
	} else if lastWeek != curWeek {
		res["offline_last_reset_week"] = curWeek
		weekChanged = true
		changed = true
	}
	if lastMonth == "" {
		res["offline_last_reset_month"] = curMonth
		changed = true
	} else if lastMonth != curMonth {
		res["offline_last_reset_month"] = curMonth
		monthChanged = true
		changed = true
	}

	if dayChanged {
		if uqs, ok := res["UserQuestList"].([]any); ok {
			for _, it := range uqs {
				if m, ok2 := it.(map[string]any); ok2 {
					m["DailyClearCount"] = 0
					m["DailySkipCount"] = 0
				}
			}
		}
		if groups, ok := res["UserAssetGachaGroupList"].([]any); ok {
			for _, gi := range groups {
				gm, ok2 := gi.(map[string]any)
				if !ok2 {
					continue
				}
				if gList, ok3 := gm["gachaList"].([]any); ok3 {
					for _, ge := range gList {
						gem, ok4 := ge.(map[string]any)
						if !ok4 {
							continue
						}
						if bList, ok5 := gem["buttonList"].([]any); ok5 {
							for _, be := range bList {
								if bm, ok6 := be.(map[string]any); ok6 {
									bm["dailyCount"] = 0
								}
							}
						}
					}
				}
			}
		}
		if frags, ok := res["TodayReceivedFragmentList"].([]any); ok {
			for _, it := range frags {
				if m, ok2 := it.(map[string]any); ok2 {
					m["DailyReceiveCount"] = 0
				}
			}
		}
		if bgs, ok := res["board_game_state"].(map[string]any); ok && bgs != nil {
			bgs["daily_rolled_count"] = 0
			bgs["daily_free_roll_used"] = 0
			bgs["daily_limited_roll_used"] = 0
			bgs["daily_paid_roll_used"] = 0
			bgs["daily_dice_num"] = 0
		}
		res["daily_reward_received_list"] = []any{}
		res["shop_daily_update_counts"] = map[string]any{}
	}

	if dayChanged || weekChanged || monthChanged {
		sgMap, _ := gs.Catalog["shop_goods"].(map[string]any)
		if si, ok := res["shop_stock_info"].(map[string]any); ok && si != nil && len(sgMap) > 0 {
			for _, bucket := range []string{"normal_goods", "event_goods"} {
				arr, _ := si[bucket].([]any)
				for _, it := range arr {
					m, ok2 := it.(map[string]any)
					if !ok2 {
						continue
					}
					gid := strField(m, "goods_id")
					gm, ok3 := sgMap[gid].(map[string]any)
					if !ok3 {
						continue
					}
					if daily := toInt(gm["daily"], 0); daily > 0 && dayChanged {
						m["stock"] = daily
					} else if weekly := toInt(gm["weekly"], 0); weekly > 0 && weekChanged {
						m["stock"] = weekly
					} else if monthly := toInt(gm["monthly"], 0); monthly > 0 && monthChanged {
						m["stock"] = monthly
					}
				}
			}
		}
	}
	return changed
}

func (gs *GameState) activeSlotModeLocked() string {
	if gs.Slots != nil {
		if sm := gs.findSlotMetaLocked(gs.Slots.ActiveSlotID); sm != nil && sm.Mode != "" {
			return normalizeSlotMode(sm.Mode)
		}
	}
	return normalizeSlotMode(gs.Cfg.SaveMode)
}

func (gs *GameState) isFreshModeLocked() bool {
	if gs.Slots != nil {
		if sm := gs.findSlotMetaLocked(gs.Slots.ActiveSlotID); sm != nil {
			if sm.EconomyMode != "" {
				return sm.EconomyMode == "normal"
			}
			return sm.Mode == "fresh" || sm.Mode == "part1_clear"
		}
	}
	return gs.Cfg.SaveMode == "fresh" || gs.Cfg.SaveMode == "part1_clear"
}

// initialStarForRarity implements official GroundRule.csv StarInitialCountOfRarity_* (N/R=1, SR=2, SSR/UR=3).
func initialStarForRarity(rarity int) int {
	if rarity >= 4 {
		return 3
	}
	if rarity == 3 {
		return 2
	}
	return 1
}

// charCatalogEntryLocked returns the catalog record and rarity for a Main or Support character.
func (gs *GameState) charCatalogEntryLocked(cid string) (map[string]any, bool, int) {
	if mm, ok := gs.Catalog["main_chars"].(map[string]any); ok {
		if ce, ok2 := mm[cid].(map[string]any); ok2 {
			return ce, false, toInt(ce["rarity"], 4)
		}
	}
	if sm, ok := gs.Catalog["support_chars"].(map[string]any); ok {
		if ce, ok2 := sm[cid].(map[string]any); ok2 {
			return ce, true, toInt(ce["rarity"], 4)
		}
	}
	return nil, false, 4
}

// ensureInitialSkillsLocked ensures a character's official InitialSkillId list is registered in SetSkillList.
func (gs *GameState) ensureInitialSkillsLocked(cid string) {
	ce, _, _ := gs.charCatalogEntryLocked(cid)
	if ce == nil {
		return
	}
	initSkills := strSliceFromAny(ce["initial_skills"])
	if len(initSkills) == 0 {
		return
	}
	res := gs.resultMapLocked()
	arr, _ := res["SetSkillList"].([]any)
	has := map[string]bool{}
	maxID := 50000
	for _, it := range arr {
		if m, ok := it.(map[string]any); ok {
			if id := toInt(m["id"], 0); id >= maxID {
				maxID = id + 1
			}
			if strField(m, "master_character_id") == cid {
				has[strField(m, "master_skill_id")] = true
			}
		}
	}
	changed := false
	for _, sk := range initSkills {
		if sk != "" && !has[sk] {
			arr = append(arr, map[string]any{
				"id":                  maxID,
				"player_account_id":   100001,
				"master_character_id": cid,
				"master_skill_id":     sk,
			})
			maxID++
			has[sk] = true
			changed = true
		}
	}
	if changed {
		res["SetSkillList"] = arr
	}
}

// itemAmountLocked returns the current owned stack count for master_item_id.
func (gs *GameState) itemAmountLocked(itemID string) int {
	res := gs.resultMapReadLocked()
	if res == nil {
		return 0
	}
	il, _ := res["ItemList"].(map[string]any)
	if il == nil {
		return 0
	}
	arr, _ := il["AllItemList"].([]any)
	for _, it := range arr {
		if m, ok := it.(map[string]any); ok && strField(m, "master_item_id") == itemID {
			return toInt(m["amount"], 0)
		}
	}
	return 0
}

// setItemAmountLocked sets an exact item amount in AllItemList (creating the entry if absent).
func (gs *GameState) setItemAmountLocked(itemID string, amount int) {
	if itemID == "" {
		return
	}
	if amount < 0 {
		amount = 0
	}
	res := gs.resultMapLocked()
	il, _ := res["ItemList"].(map[string]any)
	if il == nil {
		il = map[string]any{"EquipmentList": []any{}, "amulet_list": []any{}, "AllItemList": []any{}}
		res["ItemList"] = il
	}
	arr, _ := il["AllItemList"].([]any)
	for _, it := range arr {
		if m, ok := it.(map[string]any); ok && strField(m, "master_item_id") == itemID {
			m["amount"] = amount
			return
		}
	}
	hasExp := strings.HasPrefix(itemID, "Item_Ticket_") || strings.HasPrefix(itemID, "Item_Dice_")
	expAt := int64(0)
	if hasExp {
		expAt = foreverUnix
	}
	il["AllItemList"] = append(arr, map[string]any{
		"master_item_id": itemID,
		"amount":         amount,
		"has_expired_at": hasExp,
		"expired_at":     expAt,
		"has_locked":     false,
	})
}

// enforceInfiniteCapsLocked guarantees confirmed offline policy in BOTH full_max and fresh modes:
//   - Stamina is ALWAYS capped at 9999 and never consumed.
//   - Paid Magic Jewels (Item_Stone_Paid / paidStoneBalance) are ALWAYS capped (>= 999999) and never consumed.
//   - freeStoneBalance is kept strictly synchronized with Item_Stone_Free.
func (gs *GameState) enforceInfiniteCapsLocked() {
	res := gs.resultMapLocked()
	if ud, ok := res["UserData"].(map[string]any); ok && ud != nil {
		ud["stamina"] = offlineMaxStaminaCap
	}
	paidCur := gs.itemAmountLocked("Item_Stone_Paid")
	if paidCur < offlinePaidStoneCap {
		gs.setItemAmountLocked("Item_Stone_Paid", offlinePaidStoneCap)
		paidCur = offlinePaidStoneCap
	}
	freeCur := gs.itemAmountLocked("Item_Stone_Free")
	res["paidStoneBalance"] = paidCur
	res["freeStoneBalance"] = freeCur
}

// consumeItemLocked deducts amount of itemID following the confirmed dual-mode rules:
//   - full_max mode: never deducts anything; always returns true.
//   - fresh mode: Item_Stone_Paid is NEVER deducted (always kept at cap); all other items
//     (Item_Stone_Free, gacha tickets, EXP books, gold, event tokens, etc.) are checked and deducted.
func (gs *GameState) consumeItemLocked(itemID string, amount int) bool {
	if amount <= 0 || itemID == "" {
		return true
	}
	if !gs.isFreshModeLocked() {
		return true
	}
	if itemID == "Item_Stone_Paid" {
		gs.enforceInfiniteCapsLocked()
		return true
	}
	cur := gs.itemAmountLocked(itemID)
	if cur < amount {
		return false
	}
	gs.setItemAmountLocked(itemID, cur-amount)
	if itemID == "Item_Stone_Free" {
		gs.resultMapLocked()["freeStoneBalance"] = cur - amount
	}
	return true
}

func writeGameAPIError(w http.ResponseWriter, errCode int, msg string) {
	writeJSON(w, 200, map[string]any{
		"result": nil,
		"error": map[string]any{
			"code":    errCode,
			"message": msg,
		},
	})
}

func halfUpInt(v float64) int {
	return int(math.Floor(v + 0.5))
}

func addStatusTypeFloat(acc map[string]float64, statusType int, val float64) {
	switch statusType {
	case 1:
		acc["Hp"] += val
	case 2:
		acc["PhysicalAttack"] += val
	case 3:
		acc["PhysicalDefence"] += val
	case 4:
		acc["MagicalAttack"] += val
	case 5:
		acc["MagicalDefence"] += val
	case 6:
		acc["Technique"] += val
	case 8:
		acc["PhysicalAttack"] += val
		acc["MagicalAttack"] += val
	case 9:
		acc["PhysicalDefence"] += val
		acc["MagicalDefence"] += val
	}
}

func computeItemStatusFromCatalogSection(cat map[string]any, section, masterID string, level int) map[string]any {
	if level < 1 {
		level = 1
	}
	acc := map[string]float64{
		"Hp":              0,
		"PhysicalAttack":  0,
		"PhysicalDefence": 0,
		"MagicalAttack":   0,
		"MagicalDefence":  0,
		"Technique":       0,
	}
	if sec, ok := cat[section].(map[string]any); ok {
		if entry, ok2 := sec[masterID].(map[string]any); ok2 {
			steps := float64(level - 1)
			st1 := toInt(entry["status_type_1"], 0)
			if st1 > 0 {
				addStatusTypeFloat(acc, st1, toFloat64(entry["init_status_1"], 0)+steps*toFloat64(entry["up_status_1"], 0))
			}
			st2 := toInt(entry["status_type_2"], 0)
			if st2 > 0 {
				addStatusTypeFloat(acc, st2, toFloat64(entry["init_status_2"], 0)+steps*toFloat64(entry["up_status_2"], 0))
			}
		}
	}
	return map[string]any{
		"Hp":              halfUpInt(acc["Hp"]),
		"PhysicalAttack":  halfUpInt(acc["PhysicalAttack"]),
		"PhysicalDefence": halfUpInt(acc["PhysicalDefence"]),
		"MagicalAttack":   halfUpInt(acc["MagicalAttack"]),
		"MagicalDefence":  halfUpInt(acc["MagicalDefence"]),
		"Technique":       halfUpInt(acc["Technique"]),
	}
}

func computeEquipmentStatusFromCatalog(cat map[string]any, masterID string, level int) map[string]any {
	return computeItemStatusFromCatalogSection(cat, "equipment_catalog", masterID, level)
}

func computeAmuletStatusFromCatalog(cat map[string]any, masterID string, level int) map[string]any {
	return computeItemStatusFromCatalogSection(cat, "amulet_catalog", masterID, level)
}

func itemMaxLevelForBreakLimit(cat map[string]any, section, masterID string, bl int) int {
	if bl < 1 {
		bl = 1
	}
	if sec, ok := cat[section].(map[string]any); ok {
		if entry, ok2 := sec[masterID].(map[string]any); ok2 {
			if byBL, ok3 := entry["max_level_by_break_limit"].(map[string]any); ok3 {
				if lv := toInt(byBL[fmt.Sprint(bl)], 0); lv > 0 {
					return lv
				}
			}
		}
	}
	lv := bl * 10
	if lv > 50 {
		lv = 50
	}
	if lv < 10 {
		lv = 10
	}
	return lv
}

func equipmentMaxLevelForBreakLimit(cat map[string]any, masterID string, bl int) int {
	return itemMaxLevelForBreakLimit(cat, "equipment_catalog", masterID, bl)
}

func amuletMaxLevelForBreakLimit(cat map[string]any, masterID string, bl int) int {
	return itemMaxLevelForBreakLimit(cat, "amulet_catalog", masterID, bl)
}

func itemMaxExpForLevel(cat map[string]any, section, masterID string, maxLv int) int {
	if maxLv < 1 {
		maxLv = 1
	}
	if sec, ok := cat[section].(map[string]any); ok {
		if entry, ok2 := sec[masterID].(map[string]any); ok2 {
			if tbl, ok3 := entry["exp_table"].([]any); ok3 && len(tbl) > 0 {
				idx := maxLv - 1
				if idx >= len(tbl) {
					idx = len(tbl) - 1
				}
				if exp := toInt(tbl[idx], 0); exp > 0 {
					return exp
				}
			}
			if exp := toInt(entry["max_exp"], 0); exp > 0 {
				return exp
			}
		}
	}
	return maxLv * 100
}

func equipmentMaxExpForLevel(cat map[string]any, masterID string, maxLv int) int {
	return itemMaxExpForLevel(cat, "equipment_catalog", masterID, maxLv)
}

func amuletMaxExpForLevel(cat map[string]any, masterID string, maxLv int) int {
	return itemMaxExpForLevel(cat, "amulet_catalog", masterID, maxLv)
}

func activeCampaignValue(cat map[string]any, kind string, id string, fallback int) int {
	ac, _ := cat["active_campaigns"].(map[string]any)
	if ac == nil {
		return fallback
	}
	var bucketKey string
	switch kind {
	case "quest":
		bucketKey = "quest_campaigns"
	case "fragment":
		bucketKey = "receive_fragment_campaigns"
	case "board_game":
		bucketKey = "board_game_campaigns"
	default:
		return fallback
	}
	bucket, _ := ac[bucketKey].(map[string]any)
	if bucket == nil {
		return fallback
	}
	entry, _ := bucket[id].(map[string]any)
	if entry == nil {
		return fallback
	}
	if raw, ok := entry["content_fixed_value"]; ok {
		return toInt(raw, fallback)
	}
	if raw, ok := entry["value"]; ok {
		return toInt(raw, fallback)
	}
	return fallback
}

func addPresentItemLocked(res map[string]any, title, desc, itemID string, amount, sheetType int) int {
	if res == nil || itemID == "" || amount <= 0 {
		return 0
	}
	if sheetType <= 0 {
		sheetType = 1
	}
	maxID := 0
	list, _ := res["present_list"].([]any)
	for _, it := range list {
		if m, ok := it.(map[string]any); ok {
			if id := toInt(m["id"], 0); id > maxID {
				maxID = id
			}
		}
	}
	if hist, ok := res["present_history_list"].([]any); ok {
		for _, it := range hist {
			if m, ok2 := it.(map[string]any); ok2 {
				if id := toInt(m["presentId"], toInt(m["id"], 0)); id > maxID {
					maxID = id
				}
			}
		}
	}
	nextID := maxID + 1
	msg := desc
	if msg == "" {
		msg = title
	}
	now := time.Now().Unix()
	entry := map[string]any{
		"id":                nextID,
		"sheetType":         sheetType,
		"masterContentId":   itemID,
		"amount":            amount,
		"message":           msg,
		"reservedAt":        now,
		"receiptDeadlineAt": now + 9999*86400,
	}
	res["present_list"] = append(list, entry)
	return nextID
}

// groundRuleIntLocked reads a JP 5.1.0 GroundRule.csv constant exported to growth_rules.ground_rule.
func (gs *GameState) groundRuleIntLocked(key string, fallback int) int {
	if gr, ok := gs.Catalog["growth_rules"].(map[string]any); ok {
		if rules, ok2 := gr["ground_rule"].(map[string]any); ok2 {
			if raw, exists := rules[key]; exists {
				return toInt(raw, fallback)
			}
		}
	}
	return fallback
}

func (gs *GameState) groundRuleStringLocked(key string, fallback string) string {
	if gr, ok := gs.Catalog["growth_rules"].(map[string]any); ok {
		if rules, ok2 := gr["ground_rule"].(map[string]any); ok2 {
			if s, ok3 := rules[key].(string); ok3 && s != "" {
				return s
			}
		}
	}
	return fallback
}

// addAmuletInstanceLocked adds count instances of masterID to ItemList.amulet_list using official amulet_catalog stats.
func (gs *GameState) addAmuletInstanceLocked(masterID string, count int) {
	if masterID == "" || count <= 0 {
		return
	}
	res := gs.resultMapLocked()
	il, _ := res["ItemList"].(map[string]any)
	if il == nil {
		il = map[string]any{"EquipmentList": []any{}, "amulet_list": []any{}, "AllItemList": []any{}}
		res["ItemList"] = il
	}
	arr, _ := il["amulet_list"].([]any)
	maxID := 400000
	for _, it := range arr {
		if m, ok := it.(map[string]any); ok {
			if id := toInt(m["id"], 0); id >= maxID {
				maxID = id + 1
			}
		}
	}
	initBL := 1
	maxBL := 5
	if ac, ok := gs.Catalog["amulet_catalog"].(map[string]any); ok {
		if entry, ok2 := ac[masterID].(map[string]any); ok2 {
			if bl := toInt(entry["initial_break_limit"], 0); bl > 0 {
				initBL = bl
			}
			if mb := toInt(entry["max_break_limit"], 0); mb > 0 {
				maxBL = mb
			}
		}
	}
	maxLv := amuletMaxLevelForBreakLimit(gs.Catalog, masterID, initBL)
	maxExp := amuletMaxExpForLevel(gs.Catalog, masterID, maxLv)
	baseStatus := computeAmuletStatusFromCatalog(gs.Catalog, masterID, 1)
	now := time.Now().Unix()
	for i := 0; i < count; i++ {
		st1 := map[string]any{
			"type":            1,
			"Hp":              baseStatus["Hp"],
			"PhysicalAttack":  baseStatus["PhysicalAttack"],
			"PhysicalDefence": baseStatus["PhysicalDefence"],
			"MagicalAttack":   baseStatus["MagicalAttack"],
			"MagicalDefence":  baseStatus["MagicalDefence"],
			"Technique":       baseStatus["Technique"],
		}
		st2 := map[string]any{"type": 2, "Hp": 0, "PhysicalAttack": 0, "PhysicalDefence": 0, "MagicalAttack": 0, "MagicalDefence": 0, "Technique": 0}
		st3 := map[string]any{"type": 3, "Hp": 0, "PhysicalAttack": 0, "PhysicalDefence": 0, "MagicalAttack": 0, "MagicalDefence": 0, "Technique": 0}
		arr = append(arr, map[string]any{
			"id":                       maxID,
			"master_amulet_id":         masterID,
			"max_level":                maxLv,
			"current_level":            1,
			"max_exp":                  maxExp,
			"current_exp":              0,
			"max_break_limit_count":    maxBL,
			"break_limit":              initBL,
			"owner_character_category": 0,
			"owner_character_id":       nil,
			"has_locked":               false,
			"date_of_acquisition":      now,
			"skill_id":                 nil,
			"skill_effect_value":       0,
			"skill_effect_grade":       0,
			"status_type":              0,
			"status_effect_value":      0,
			"status_effect_grade":      0,
			"status_list":              []any{st1, st2, st3},
		})
		maxID++
	}
	il["amulet_list"] = arr
}

// fragmentForDuplicateCharLocked returns (fragmentItemID, fragmentCount) from official Character.csv FragmentCount.
// Prioritizes fragments.by_character[cid] (respecting explicit 0 for starter/welfare characters),
// then falls back to fragments.by_rarity[rarity] (SSR=50, SR=20, R=5, N/UR=0).
func (gs *GameState) fragmentForDuplicateCharLocked(cid string) (string, int) {
	frags, _ := gs.Catalog["fragments"].(map[string]any)
	if frags == nil {
		return "", 0
	}
	byChar, _ := frags["by_char"].(map[string]any)
	byCharacter, _ := frags["by_character"].(map[string]any)
	byRar, _ := frags["by_rarity"].(map[string]any)
	fragID := strField(byChar, cid)
	if fragID == "" {
		return "", 0
	}
	if byCharacter != nil {
		if raw, ok := byCharacter[cid]; ok {
			cnt := toInt(raw, 0)
			if cnt <= 0 {
				return "", 0
			}
			return fragID, cnt
		}
	}
	_, _, rar := gs.charCatalogEntryLocked(cid)
	cnt := toInt(byRar[strconv.Itoa(rar)], 0)
	if cnt <= 0 {
		return "", 0
	}
	return fragID, cnt
}

// grantPackLocked expands a Pack_* item using official Item/PackItemList.csv and grants every contained item.
func (gs *GameState) grantPackLocked(packID string, qty int) []map[string]any {
	packs, _ := gs.Catalog["packs"].(map[string]any)
	if packs == nil {
		return nil
	}
	entries, _ := packs[packID].([]any)
	if len(entries) == 0 {
		return nil
	}
	out := make([]map[string]any, 0, len(entries))
	for _, e := range entries {
		row, ok := e.([]any)
		if !ok || len(row) < 2 {
			continue
		}
		oid, _ := row[0].(string)
		cnt := toInt(row[1], 1) * qty
		if oid == "" || cnt <= 0 {
			continue
		}
		out = append(out, gs.grantSingleAssetLocked(1, oid, cnt)...)
	}
	return out
}

// grantSingleAssetLocked grants one (sheetType, masterID, amount) entry into save state and returns TemporaryItemFormat entries.
func (gs *GameState) grantSingleAssetLocked(sheetType int, masterID string, amount int) []map[string]any {
	if masterID == "" || amount <= 0 {
		return nil
	}
	// Resolve DropBox_* weighted random box if referenced directly
	if sheetType == 3 || strings.HasPrefix(masterID, "DropBox_") {
		if rw, ok := gs.Catalog["rewards"].(map[string]any); ok {
			if boxMap, ok2 := rw["box"].(map[string]any); ok2 {
				if pool, ok3 := boxMap[masterID].([]any); ok3 && len(pool) > 0 {
					var out []map[string]any
					for i := 0; i < amount; i++ {
						st, mid, cnt := pickWeightedRewardRow(pool)
						if mid != "" && cnt > 0 {
							out = append(out, gs.grantSingleAssetLocked(st, mid, cnt)...)
						}
					}
					return out
				}
			}
		}
		return nil
	}

	switch sheetType {
	case 2: // Character (Main or Support)
		_, isSupp, _ := gs.charCatalogEntryLocked(masterID)
		if ch, _ := gs.findCharLocked(masterID, 0); ch == nil {
			if isSupp {
				gs.addSupportCharLocked(masterID)
			} else {
				gs.addMainCharLocked(masterID)
			}
			// Additional copies become fragments
			if amount > 1 {
				if fid, fcnt := gs.fragmentForDuplicateCharLocked(masterID); fid != "" {
					gs.addOrIncrementItemLocked(fid, fcnt*(amount-1))
				}
			}
			return []map[string]any{{"sheet_type": 2, "master_id": masterID, "amount": 1, "activate": ""}}
		}
		// Duplicate character -> official fragments
		if fid, fcnt := gs.fragmentForDuplicateCharLocked(masterID); fid != "" {
			tot := fcnt * amount
			gs.addOrIncrementItemLocked(fid, tot)
			return []map[string]any{{"sheet_type": 1, "master_id": fid, "amount": tot, "activate": ""}}
		}
		return []map[string]any{{"sheet_type": 2, "master_id": masterID, "amount": amount, "activate": ""}}

	default: // sheet_type == 1 (Item, Equipment, Amulet, Pack)
		if strings.HasPrefix(masterID, "Pack_") {
			if expanded := gs.grantPackLocked(masterID, amount); len(expanded) > 0 {
				return expanded
			}
		}
		if strings.HasPrefix(masterID, "Item_Equipment_") {
			gs.addEquipmentInstanceLocked(masterID, amount)
		} else if strings.HasPrefix(masterID, "Item_Amulet_") {
			gs.addAmuletInstanceLocked(masterID, amount)
		} else {
			gs.addOrIncrementItemLocked(masterID, amount)
			if masterID == "Item_Stone_Free" {
				gs.resultMapLocked()["freeStoneBalance"] = gs.itemAmountLocked("Item_Stone_Free")
			}
		}
		return []map[string]any{{"sheet_type": 1, "master_id": masterID, "amount": amount, "activate": ""}}
	}
}

func pickWeightedRewardRow(rows []any) (int, string, int) {
	totalW := 0
	for _, it := range rows {
		if r, ok := it.([]any); ok && len(r) >= 4 {
			w := toInt(r[3], 1)
			if w > 0 {
				totalW += w
			}
		}
	}
	if totalW <= 0 {
		if len(rows) > 0 {
			if r, ok := rows[0].([]any); ok && len(r) >= 3 {
				mid, _ := r[1].(string)
				return toInt(r[0], 1), mid, toInt(r[2], 1)
			}
		}
		return 0, "", 0
	}
	roll := rand.Intn(totalW)
	acc := 0
	for _, it := range rows {
		r, ok := it.([]any)
		if !ok || len(r) < 4 {
			continue
		}
		w := toInt(r[3], 1)
		if w <= 0 {
			continue
		}
		acc += w
		if roll < acc {
			mid, _ := r[1].(string)
			return toInt(r[0], 1), mid, toInt(r[2], 1)
		}
	}
	return 0, "", 0
}

// mergeItemFormats coalesces duplicate (sheet_type, master_id) entries preserving order.
func mergeItemFormats(items []map[string]any) []any {
	if len(items) == 0 {
		return []any{}
	}
	order := make([]string, 0, len(items))
	merged := make(map[string]map[string]any, len(items))
	for _, it := range items {
		st := toInt(it["sheet_type"], 1)
		mid, _ := it["master_id"].(string)
		amt := toInt(it["amount"], 0)
		if mid == "" || amt <= 0 {
			continue
		}
		k := fmt.Sprintf("%d:%s", st, mid)
		if cur, ok := merged[k]; ok {
			cur["amount"] = toInt(cur["amount"], 0) + amt
		} else {
			order = append(order, k)
			merged[k] = map[string]any{
				"sheet_type": st,
				"master_id":  mid,
				"amount":     amt,
				"activate":   "",
			}
		}
	}
	out := make([]any, 0, len(order))
	for _, k := range order {
		out = append(out, merged[k])
	}
	return out
}

// resolveRewardIDLocked resolves a JP 5.1.0 RewardId via RewardList -> Decision/Random/Box tables,
// grants all items into save state, and returns merged TemporaryItemFormat entries.
func (gs *GameState) resolveRewardIDLocked(rewardID string, multiplier int) []any {
	if rewardID == "" || multiplier <= 0 {
		return []any{}
	}
	rw, _ := gs.Catalog["rewards"].(map[string]any)
	if rw == nil {
		return []any{}
	}
	rlMap, _ := rw["list"].(map[string]any)
	decMap, _ := rw["decision"].(map[string]any)
	rndMap, _ := rw["random"].(map[string]any)

	var granted []map[string]any
	entries, _ := rlMap[rewardID].([]any)
	if len(entries) == 0 {
		// Direct table ID fallback (e.g. RewardTableId passed directly)
		if decRows, ok := decMap[rewardID].([]any); ok && len(decRows) > 0 {
			entries = []any{[]any{1, rewardID, 1}}
		} else if rndRows, ok := rndMap[rewardID].([]any); ok && len(rndRows) > 0 {
			entries = []any{[]any{2, rewardID, 1}}
		}
	}
	for _, e := range entries {
		row, ok := e.([]any)
		if !ok || len(row) < 2 {
			continue
		}
		rtype := toInt(row[0], 1)
		tid, _ := row[1].(string)
		lcnt := 1
		if len(row) >= 3 {
			lcnt = toInt(row[2], 1)
			if lcnt < 1 {
				lcnt = 1
			}
		}
		if rtype == 1 { // DecisionRewardTable
			if rows, ok := decMap[tid].([]any); ok {
				for _, dr := range rows {
					if d, ok2 := dr.([]any); ok2 && len(d) >= 3 {
						st := toInt(d[0], 1)
						mid, _ := d[1].(string)
						cnt := toInt(d[2], 1) * multiplier
						granted = append(granted, gs.grantSingleAssetLocked(st, mid, cnt)...)
					}
				}
			}
		} else if rtype == 2 { // RandomRewardTable
			if rows, ok := rndMap[tid].([]any); ok && len(rows) > 0 {
				draws := lcnt * multiplier
				for i := 0; i < draws; i++ {
					st, mid, cnt := pickWeightedRewardRow(rows)
					if mid != "" && cnt > 0 {
						granted = append(granted, gs.grantSingleAssetLocked(st, mid, cnt)...)
					}
				}
			}
		}
	}
	return mergeItemFormats(granted)
}

// --- Official Level-Up Curves ---

// curveNeedExpLocked returns the EXP required to advance from lv to lv+1 (or cumulative thresholds).
// Official Fusion/{UserRankLevelUp,CharacterLevelUp,FavoriteLevelUp}.csv rows store [lv, needExp_to_reach_lv].
func (gs *GameState) curveTableLocked(key string) [][2]int {
	curves, _ := gs.Catalog["curves"].(map[string]any)
	if curves == nil {
		return nil
	}
	raw, _ := curves[key].([]any)
	if len(raw) == 0 {
		return nil
	}
	out := make([][2]int, 0, len(raw))
	for _, it := range raw {
		if pair, ok := it.([]any); ok && len(pair) >= 2 {
			out = append(out, [2]int{toInt(pair[0], 0), toInt(pair[1], 0)})
		}
	}
	return out
}

func curveNeedToNext(tbl [][2]int, lv int, fallback int) int {
	for _, p := range tbl {
		if p[0] == lv+1 && p[1] > 0 {
			return p[1]
		}
	}
	if fallback <= 0 {
		return lv * 100
	}
	return fallback
}

// applyCumulativeRankExp advances (beforeLv, beforeTotalExp) where UserData.exp stores cumulative total EXP,
// returning (afterLv, afterTotalExp, beforeShowExp, beforeNeedExp, afterShowExp, afterNeedExp, overflowExp).
func applyCumulativeRankExp(tbl [][2]int, beforeLv, beforeTotalExp, addExp, maxLv int) (afterLv, afterTotalExp, beforeShow, beforeNeed, afterShow, afterNeed, overflow int) {
	if beforeLv < 1 {
		beforeLv = 1
	}
	cumAt := func(targetLv int) int {
		sum := 0
		for _, p := range tbl {
			if p[0] <= targetLv {
				sum += p[1]
			}
		}
		return sum
	}
	bFloor := cumAt(beforeLv)
	beforeNeed = curveNeedToNext(tbl, beforeLv, beforeLv*100)
	if beforeTotalExp < bFloor {
		beforeTotalExp = bFloor
	}
	beforeShow = beforeTotalExp - bFloor
	if beforeNeed > 0 && beforeShow >= beforeNeed {
		beforeShow = beforeNeed - 1
	}
	if beforeLv >= maxLv {
		return beforeLv, beforeTotalExp, 0, beforeNeed, 0, beforeNeed, addExp
	}
	if addExp <= 0 {
		return beforeLv, beforeTotalExp, beforeShow, beforeNeed, beforeShow, beforeNeed, 0
	}
	rawTotal := beforeTotalExp + addExp
	maxCum := cumAt(maxLv)
	if maxCum > 0 && rawTotal > maxCum {
		overflow = rawTotal - maxCum
		afterTotalExp = maxCum
	} else {
		afterTotalExp = rawTotal
	}
	afterLv = beforeLv
	for afterLv < maxLv {
		nextFloor := cumAt(afterLv + 1)
		if nextFloor <= 0 || afterTotalExp < nextFloor {
			break
		}
		afterLv++
	}
	aFloor := cumAt(afterLv)
	afterNeed = curveNeedToNext(tbl, afterLv, afterLv*100)
	if afterLv >= maxLv {
		afterShow = 0
	} else {
		afterShow = afterTotalExp - aFloor
		if afterShow < 0 {
			afterShow = 0
		}
	}
	return
}

// applyCumulativeCharExp advances a character whose stored exp is cumulative total EXP.
func applyCumulativeCharExp(tbl [][2]int, beforeLv, beforeTotalExp, addExp, maxLv int) (afterLv, afterTotalExp, beforeShow, beforeNeed, afterShow, afterNeed int) {
	if beforeLv < 1 {
		beforeLv = 1
	}
	// Compute cumulative EXP required to reach each level from tbl (NeedExp at row lv is delta to reach lv).
	cumAt := func(targetLv int) int {
		sum := 0
		for _, p := range tbl {
			if p[0] <= targetLv {
				sum += p[1]
			}
		}
		return sum
	}
	bFloor := cumAt(beforeLv)
	bNeed := curveNeedToNext(tbl, beforeLv, beforeLv*100)
	if beforeTotalExp < bFloor {
		beforeTotalExp = bFloor
	}
	beforeShow = beforeTotalExp - bFloor
	if beforeShow >= bNeed && bNeed > 0 {
		beforeShow = bNeed - 1
	}
	if beforeLv >= maxLv || addExp <= 0 {
		return beforeLv, beforeTotalExp, beforeShow, bNeed, beforeShow, bNeed
	}
	afterTotalExp = beforeTotalExp + addExp
	maxCum := cumAt(maxLv)
	if maxCum > 0 && afterTotalExp > maxCum {
		afterTotalExp = maxCum
	}
	afterLv = beforeLv
	for afterLv < maxLv {
		nextFloor := cumAt(afterLv + 1)
		if nextFloor <= 0 || afterTotalExp < nextFloor {
			break
		}
		afterLv++
	}
	aFloor := cumAt(afterLv)
	afterNeed = curveNeedToNext(tbl, afterLv, afterLv*100)
	if afterLv >= maxLv {
		afterShow = 0
	} else {
		afterShow = afterTotalExp - aFloor
		if afterShow < 0 {
			afterShow = 0
		}
	}
	return
}

// maxCharLevelForPlayerLocked returns the legal character level cap for the current account.
// In Legend Clover X, a character's max level is player UserRank (+ MasterRank when UserRank == 100).
func (gs *GameState) maxCharLevelForPlayerLocked() int {
	res := gs.resultMapLocked()
	ud, _ := res["UserData"].(map[string]any)
	if ud == nil {
		return 100
	}
	rk := toInt(ud["level"], 1)
	mr := toInt(ud["master_rank"], 0)
	if rk < 100 {
		mr = 0
	}
	capLv := rk + mr
	if capLv < 1 {
		capLv = 1
	}
	if capLv > 120 {
		capLv = 120
	}
	return capLv
}

// materialExpValueLocked returns the official EffectValue from Item/MaterialList.csv.
func (gs *GameState) materialExpValueLocked(itemID string) (int, bool) {
	curves, _ := gs.Catalog["curves"].(map[string]any)
	if curves == nil {
		return 0, false
	}
	mats, _ := curves["exp_materials"].(map[string]any)
	if mats == nil {
		return 0, false
	}
	if m, ok := mats[itemID].(map[string]any); ok {
		return toInt(m["effect"], 0), true
	}
	return 0, false
}

// --- Achievements, Trials, Release Contents, Battle Formation Memory ---

// recordQuestProgressFullLocked marks a quest cleared and returns (wasFirstClear, updatedUserQuestEntry).
func (gs *GameState) recordQuestProgressFullLocked(qid string, qtype int, clearDelta int, skipDelta int) (bool, map[string]any) {
	if clearDelta < 0 {
		clearDelta = 0
	}
	if skipDelta < 0 {
		skipDelta = 0
	}
	res := gs.resultMapLocked()
	arr, _ := res["UserQuestList"].([]any)
	for _, it := range arr {
		if m, ok := it.(map[string]any); ok && strField(m, "MasterQuestId") == qid {
			prev := toInt(m["TotalClearCount"], 0)
			if qtype > 0 {
				m["MasterQuestType"] = qtype
			}
			m["TotalClearCount"] = prev + clearDelta
			m["DailyClearCount"] = toInt(m["DailyClearCount"], 0) + clearDelta
			m["DailySkipCount"] = toInt(m["DailySkipCount"], 0) + skipDelta
			return prev == 0, m
		}
	}
	entry := map[string]any{
		"MasterQuestId":     qid,
		"MasterQuestType":   qtype,
		"TotalClearCount":   clearDelta,
		"DailyClearCount":   clearDelta,
		"DailySkipCount":    skipDelta,
		"DailyItemUseCount": 0,
	}
	res["UserQuestList"] = append(arr, entry)
	return true, entry
}

// recordAchievementsAndTrialsLocked saves BattleWinApi's achievementList and trialList into save state,
// grants first-time trial rewards, and returns newly added achievements, trials, and trial reward items.
func (gs *GameState) recordAchievementsAndTrialsLocked(qid, bid string, qtype int, body map[string]any) ([]any, []any, []any) {
	res := gs.resultMapLocked()
	achArr, _ := res["AchievementList"].([]any)
	triArr, _ := res["TrialList"].([]any)

	existingAch := map[string]bool{}
	for _, it := range achArr {
		if m, ok := it.(map[string]any); ok {
			k := fmt.Sprintf("%s|%s|%d", strField(m, "MasterQuestId"), strField(m, "MasterAchievementId"), toInt(m["AchievementIndex"], -1))
			existingAch[k] = true
		}
	}
	existingTri := map[string]bool{}
	for _, it := range triArr {
		if m, ok := it.(map[string]any); ok {
			k := fmt.Sprintf("%s|%s|%d", strField(m, "MasterQuestId"), strField(m, "MasterTrialId"), toInt(m["TrialIndex"], -1))
			existingTri[k] = true
		}
	}

	newAchs := []any{}
	if rawA, ok := body["achievementList"].([]any); ok {
		for _, it := range rawA {
			m, ok2 := it.(map[string]any)
			if !ok2 {
				continue
			}
			cid := strField(m, "battleConditionId", "MasterAchievementId", "achievementConditionId")
			idx := toInt(m["index"], toInt(m["AchievementIndex"], 0))
			k := fmt.Sprintf("%s|%s|%d", qid, cid, idx)
			entry := map[string]any{
				"quest_type":          qtype,
				"MasterQuestId":       qid,
				"MasterAchievementId": cid,
				"BattleId":            bid,
				"AchievementIndex":    idx,
			}
			if !existingAch[k] {
				existingAch[k] = true
				achArr = append(achArr, entry)
				newAchs = append(newAchs, entry)
			}
		}
	}
	res["AchievementList"] = achArr

	newTris := []any{}
	var trialRewards []any
	if rawT, ok := body["trialList"].([]any); ok {
		for _, it := range rawT {
			m, ok2 := it.(map[string]any)
			if !ok2 {
				continue
			}
			cid := strField(m, "battleConditionId", "MasterTrialId", "trialConditionId")
			idx := toInt(m["index"], toInt(m["TrialIndex"], 0))
			rewID := strField(m, "rewardId", "RewardId")
			k := fmt.Sprintf("%s|%s|%d", qid, cid, idx)
			entry := map[string]any{
				"quest_type":    qtype,
				"MasterQuestId": qid,
				"MasterTrialId": cid,
				"BattleId":      bid,
				"TrialIndex":    idx,
			}
			if !existingTri[k] {
				existingTri[k] = true
				triArr = append(triArr, entry)
				newTris = append(newTris, entry)
				if rewID != "" {
					trialRewards = append(trialRewards, gs.resolveRewardIDLocked(rewID, 1)...)
				}
			}
		}
	}
	res["TrialList"] = triArr
	return newAchs, newTris, trialRewards
}

// recordSecretTreasureBoxesLocked persists newly collected battle secret treasure boxes
// (BattleWinApi.simulationTreasureEventIdList) into res["userQuestTreasureBox"], resolves their
// official RewardList drop rewards, and returns (newlyAcquiredBoxes, grantedRewardItems).
func (gs *GameState) recordSecretTreasureBoxesLocked(qid string, qtype int, body map[string]any) ([]any, []any) {
	raw, ok := body["simulationTreasureEventIdList"].([]any)
	if !ok || len(raw) == 0 {
		return []any{}, nil
	}
	res := gs.resultMapLocked()
	boxArr, _ := res["userQuestTreasureBox"].([]any)
	existing := map[string]bool{}
	for _, it := range boxArr {
		if m, ok2 := it.(map[string]any); ok2 {
			k := fmt.Sprintf("%s|%s", strField(m, "master_quest_id"), strField(m, "master_secret_treasure_id"))
			existing[k] = true
		}
	}
	newBoxes := []any{}
	var boxRewards []any
	for _, v := range raw {
		boxID, _ := v.(string)
		boxID = strings.TrimSpace(boxID)
		if boxID == "" {
			continue
		}
		k := fmt.Sprintf("%s|%s", qid, boxID)
		if existing[k] {
			continue
		}
		existing[k] = true
		entry := map[string]any{
			"quest_type":                qtype,
			"master_quest_id":           qid,
			"master_secret_treasure_id": boxID,
		}
		boxArr = append(boxArr, entry)
		newBoxes = append(newBoxes, entry)
		boxRewards = append(boxRewards, gs.resolveRewardIDLocked(boxID, 1)...)
	}
	res["userQuestTreasureBox"] = boxArr
	return newBoxes, boxRewards
}

// releaseContentRuleMapsLocked returns (no -> unlock, unlock -> []no) from ReleaseContentsSetting.csv catalog rules.
func (gs *GameState) releaseContentRuleMapsLocked() (map[int]int, map[int][]int) {
	noToUnlock := map[int]int{}
	unlockToNos := map[int][]int{}
	rules, _ := gs.Catalog["release_contents"].([]any)
	for _, it := range rules {
		rm, ok := it.(map[string]any)
		if !ok {
			continue
		}
		no := toInt(rm["no"], 0)
		uc := toInt(rm["unlock"], 0)
		if no > 0 && uc > 0 {
			noToUnlock[no] = uc
			unlockToNos[uc] = append(unlockToNos[uc], no)
		}
	}
	return noToUnlock, unlockToNos
}

// markContentsReleaseReadLocked adds UnlockContent enum values to contents_release_read_list
// and removes any corresponding SettingNumber (No) from unlock_content_list and PendingUnlocks.
func (gs *GameState) markContentsReleaseReadLocked(unlockIDs ...int) []int {
	res := gs.resultMapLocked()
	existing := map[int]bool{}
	out := []int{}
	if arr, ok := res["contents_release_read_list"].([]any); ok {
		for _, v := range arr {
			n := toInt(v, 0)
			if n > 0 && !existing[n] {
				existing[n] = true
				out = append(out, n)
			}
		}
	}
	for _, n := range unlockIDs {
		if n > 0 && !existing[n] {
			existing[n] = true
			out = append(out, n)
		}
	}
	anyOut := make([]any, len(out))
	for i, n := range out {
		anyOut[i] = n
	}
	res["contents_release_read_list"] = anyOut

	noToUnlock, _ := gs.releaseContentRuleMapsLocked()
	if arr, ok := res["unlock_content_list"].([]any); ok && len(arr) > 0 {
		filtered := make([]any, 0, len(arr))
		seenNo := map[int]bool{}
		for _, v := range arr {
			no := toInt(v, 0)
			uc, validNo := noToUnlock[no]
			if !validNo || existing[uc] || seenNo[no] {
				continue
			}
			seenNo[no] = true
			filtered = append(filtered, no)
		}
		res["unlock_content_list"] = filtered
	}
	if len(gs.PendingUnlocks) > 0 {
		pend := make([]int, 0, len(gs.PendingUnlocks))
		for _, no := range gs.PendingUnlocks {
			if uc, validNo := noToUnlock[no]; validNo && !existing[uc] {
				pend = append(pend, no)
			}
		}
		gs.PendingUnlocks = pend
	}
	return out
}

// evaluateUnlockContentsLocked checks ReleaseContentsSetting.csv rules against cleared main quests and player rank,
// returning newly unlocked SettingNumber (No) IDs (per IL2CPP ReleaseContentUseCase.SetReleaseContentCache contract)
// and recording unread SettingNumbers in res["unlock_content_list"].
func (gs *GameState) evaluateUnlockContentsLocked() []int {
	rules, _ := gs.Catalog["release_contents"].([]any)
	if len(rules) == 0 {
		return []int{}
	}
	res := gs.resultMapLocked()
	ud, _ := res["UserData"].(map[string]any)
	rank := 1
	if ud != nil {
		rank = toInt(ud["level"], 1)
	}
	qmap, _ := gs.Catalog["quests"].(map[string]any)
	noToUnlock, _ := gs.releaseContentRuleMapsLocked()

	// Build cleared main quest (part, chapter, section) set
	clearedPCS := map[[3]int]bool{}
	maxPart, maxChap := 0, 0
	if uqs, ok := res["UserQuestList"].([]any); ok {
		for _, it := range uqs {
			m, ok2 := it.(map[string]any)
			if !ok2 || toInt(m["TotalClearCount"], 0) <= 0 {
				continue
			}
			qid := strField(m, "MasterQuestId")
			if qe, ok3 := qmap[qid].(map[string]any); ok3 && toInt(qe["type"], 0) == 1 {
				p := toInt(qe["part"], 0)
				c := toInt(qe["chapter"], 0)
				s := toInt(qe["section"], 0)
				clearedPCS[[3]int{p, c, s}] = true
				if p > maxPart || (p == maxPart && c > maxChap) {
					maxPart, maxChap = p, c
				}
			}
		}
	}

	readUnlock := map[int]bool{}
	if arr, ok := res["contents_release_read_list"].([]any); ok {
		for _, v := range arr {
			if n := toInt(v, 0); n > 0 {
				readUnlock[n] = true
			}
		}
	}

	// Retain only valid unread SettingNumber (No) entries already pending in unlock_content_list.
	// Exclude unlock=700 (MyPage_MasterRank, No=29): JP 5.1.0 MyPageTopBehaviour.IsOpenMasterRank()
	// handles Master Rank unlocking on MyPage instead of battle settlement.
	alreadyNo := map[int]bool{}
	cleanPending := []any{}
	if arr, ok := res["unlock_content_list"].([]any); ok {
		for _, v := range arr {
			no := toInt(v, 0)
			uc, validNo := noToUnlock[no]
			if !validNo || uc == 700 || readUnlock[uc] || alreadyNo[no] {
				continue
			}
			alreadyNo[no] = true
			cleanPending = append(cleanPending, no)
		}
	}

	newly := []int{}
	for _, it := range rules {
		rm, ok := it.(map[string]any)
		if !ok {
			continue
		}
		no := toInt(rm["no"], 0)
		uc := toInt(rm["unlock"], 0)
		if no <= 0 || uc <= 0 || uc == 700 || readUnlock[uc] || alreadyNo[no] {
			continue
		}
		rp := toInt(rm["part"], 0)
		rc := toInt(rm["chapter"], 0)
		rs := toInt(rm["section"], 0)
		rr := toInt(rm["rank"], 0)

		okCond := false
		if rr > 0 && rank >= rr {
			okCond = true
		}
		if rp > 0 && rc > 0 {
			if rs > 0 && clearedPCS[[3]int{rp, rc, rs}] {
				okCond = true
			} else if maxPart > rp || (maxPart == rp && maxChap >= rc) {
				okCond = true
			}
		}
		if okCond {
			alreadyNo[no] = true
			newly = append(newly, no)
			cleanPending = append(cleanPending, no)
		}
	}
	if len(cleanPending) > 1 {
		sort.SliceStable(cleanPending, func(i, j int) bool {
			ui := noToUnlock[toInt(cleanPending[i], 0)]
			uj := noToUnlock[toInt(cleanPending[j], 0)]
			return contentTutorialUnlockTypes[ui] && !contentTutorialUnlockTypes[uj]
		})
	}
	if len(newly) > 1 {
		sort.SliceStable(newly, func(i, j int) bool {
			ui := noToUnlock[newly[i]]
			uj := noToUnlock[newly[j]]
			return contentTutorialUnlockTypes[ui] && !contentTutorialUnlockTypes[uj]
		})
	}
	res["unlock_content_list"] = cleanPending
	return newly
}

// advanceTutorialStageLocked monotonically advances TutorialProgress.Stage, grants SAVEPOINT_4/15 idempotently,
// and keeps UserData.tutorialStage/tutorialCheck synchronized.
func (gs *GameState) advanceTutorialStageLocked(stage int) map[string]any {
	res := gs.resultMapLocked()
	curStage := 0
	curEnd := int64(0)
	if tpOld, ok := res["TutorialProgress"].(map[string]any); ok {
		curStage = toInt(tpOld["Stage"], 0)
		if et, ok2 := tpOld["TutorialEndTime"].(float64); ok2 {
			curEnd = int64(et)
		} else if et, ok2 := tpOld["TutorialEndTime"].(int64); ok2 {
			curEnd = et
		}
	}
	if ud, ok := res["UserData"].(map[string]any); ok {
		if uStage := toInt(ud["tutorialStage"], 0); uStage > curStage {
			curStage = uStage
		}
	}
	target := curStage
	if stage > target {
		target = stage
	}
	if target >= 17 {
		target = 100
	}
	if target >= 4 {
		gs.grantTutorialSavePointLocked("SAVEPOINT_4")
	}
	if target >= 15 {
		gs.grantTutorialSavePointLocked("SAVEPOINT_15")
	}
	isDone := (target >= 100)
	endTime := curEnd
	if isDone {
		if endTime <= 0 {
			endTime = time.Now().Unix()
		}
		gs.recordQuestClearLocked("Main_001_01_m", 1)
	}
	tp := map[string]any{
		"Stage":           target,
		"TutorialEndTime": endTime,
	}
	res["TutorialProgress"] = tp
	if ud, ok := res["UserData"].(map[string]any); ok {
		ud["tutorialStage"] = target
		ud["tutorialCheck"] = isDone
		if isDone && strField(ud, "worldMapNodeId") == "1" {
			ud["worldMapNodeId"] = "2"
		}
	}
	return tp
}

// sanitizeFreshTutorialStateLocked auto-heals legacy polluted unlock_content_list (UnlockContent enums instead of SettingNumber No)
// and recovers mid-tutorial Fresh slots that already rolled Other_Tutorial1 while stuck at Stage < 16 without SAVEPOINT_15.
func (gs *GameState) sanitizeFreshTutorialStateLocked() (changed bool, bumpPrefsEpoch bool) {
	res := gs.resultMapLocked()
	if gs.activeSlotModeLocked() != "fresh" {
		if arr, ok := res["unlock_content_list"].([]any); ok && len(arr) > 0 {
			res["unlock_content_list"] = []any{}
			return true, false
		}
		return false, false
	}

	noToUnlock, _ := gs.releaseContentRuleMapsLocked()
	if arr, ok := res["unlock_content_list"].([]any); ok && len(arr) > 0 {
		for _, v := range arr {
			no := toInt(v, 0)
			if _, validNo := noToUnlock[no]; !validNo {
				changed = true
				bumpPrefsEpoch = true
				break
			}
		}
	}

	curStage := 0
	if tp, ok := res["TutorialProgress"].(map[string]any); ok {
		curStage = toInt(tp["Stage"], 0)
	}
	if ud, ok := res["UserData"].(map[string]any); ok {
		if us := toInt(ud["tutorialStage"], 0); us > curStage {
			curStage = us
		}
	}

	// Check whether Other_Tutorial1 was already rolled in this fresh slot.
	tutGachaRolled := false
	if groups, ok := res["UserAssetGachaGroupList"].([]any); ok {
		for _, gi := range groups {
			gm, ok2 := gi.(map[string]any)
			if !ok2 || strField(gm, "gachaGroupId") != "Other_Tutorial1" {
				continue
			}
			if gList, ok3 := gm["gachaList"].([]any); ok3 {
				for _, ge := range gList {
					if gem, ok4 := ge.(map[string]any); ok4 {
						if bList, ok5 := gem["buttonList"].([]any); ok5 {
							for _, be := range bList {
								if bm, ok6 := be.(map[string]any); ok6 && toInt(bm["totalCount"], 0) > 0 {
									tutGachaRolled = true
									break
								}
							}
						}
					}
				}
			}
		}
	}

	if curStage < 16 && tutGachaRolled {
		// Recover stuck post-tutorial-gacha save (e.g. slot_7): mark Ch1-3 unlocks read, grant SAVEPOINT_4/15, advance to Stage 16.
		gs.markContentsReleaseReadLocked(50, 500, 1, 100)
		gs.advanceTutorialStageLocked(16)
		changed = true
		bumpPrefsEpoch = true
	} else if curStage >= 15 {
		claimed, _ := res["offline_tutorial_claimed"].(map[string]any)
		if claimed == nil || claimed["SAVEPOINT_15"] != true {
			gs.grantTutorialSavePointLocked("SAVEPOINT_4")
			gs.grantTutorialSavePointLocked("SAVEPOINT_15")
			changed = true
		}
	}

	if changed {
		gs.evaluateUnlockContentsLocked()
	}
	return changed, bumpPrefsEpoch
}

// saveBattleFormationLocked persists the player's last sortie formation per (quest_type, quest_group_id, quest_id)
// using the exact IL2CPP TemporaryBattleFormation schema (battle_formation_info_list is a SINGLE object, not an array!).
func (gs *GameState) saveBattleFormationLocked(qid, qgroup string, qtype int, mainIDs []string, body map[string]any) []any {
	res := gs.resultMapLocked()
	arr, _ := res["battle_formation_list"].([]any)
	if len(mainIDs) == 0 {
		if arr == nil {
			return []any{}
		}
		return arr
	}

	// Build action_priority & formation_id arrays matching mainIDs
	prio := []any{}
	if rawP, ok := body["actionPriority"].([]any); ok && len(rawP) > 0 {
		for _, v := range rawP {
			prio = append(prio, toInt(v, 0))
		}
	} else {
		for i := range mainIDs {
			prio = append(prio, i+1)
		}
	}
	formIDs := []any{}
	if rawF, ok := body["formationId"].([]any); ok && len(rawF) > 0 {
		for _, v := range rawF {
			formIDs = append(formIDs, fmt.Sprintf("%v", v))
		}
	} else {
		defPos := []string{"A02", "A03", "A04", "A05", "A06"}
		for i := range mainIDs {
			if i < len(defPos) {
				formIDs = append(formIDs, defPos[i])
			} else {
				formIDs = append(formIDs, fmt.Sprintf("A%02d", i+2))
			}
		}
	}
	bfAny := make([]any, len(mainIDs))
	for i, cid := range mainIDs {
		bfAny[i] = cid
	}
	infoObj := map[string]any{
		"battle_formation": bfAny,
		"action_priority":  prio,
		"formation_id":     formIDs,
	}

	// Always update UserData.last_battle_formation as universal fallback
	if ud, ok := res["UserData"].(map[string]any); ok && ud != nil {
		ud["last_battle_formation"] = infoObj
	}

	// Upsert both quest-specific and quest-group-level records so the client finds a match
	// whether it queries by quest_id or by (quest_type, quest_group_id).
	upsert := func(tGroup, tQuest string) {
		entry := map[string]any{
			"type": map[string]any{
				"has_setting":    true,
				"quest_type":     qtype,
				"quest_group_id": tGroup,
				"quest_id":       tQuest,
			},
			"battle_formation_info_list": infoObj,
		}
		for i, it := range arr {
			em, ok := it.(map[string]any)
			if !ok {
				continue
			}
			tm, ok2 := em["type"].(map[string]any)
			if !ok2 {
				continue
			}
			if toInt(tm["quest_type"], 0) == qtype && strField(tm, "quest_group_id") == tGroup && strField(tm, "quest_id") == tQuest {
				arr[i] = entry
				return
			}
		}
		arr = append(arr, entry)
	}
	if qid != "" {
		upsert(qgroup, qid)
	}
	if qgroup != "" {
		upsert(qgroup, "")
	}
	// Keep list bounded
	if len(arr) > 200 {
		arr = arr[len(arr)-200:]
	}
	res["battle_formation_list"] = arr
	return arr
}

// --- Shop Exchange Engine ---

// parseShopCost parses official CSV Cost strings like "Item:Item_Eventpoint_01x100" or "Item:Item_Stone_Paidx4900".
func parseShopCost(raw string) []struct {
	ItemID string
	Amount int
} {
	var out []struct {
		ItemID string
		Amount int
	}
	for _, tok := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ';' || r == '\n' || r == '\r' }) {
		tok = strings.TrimSpace(tok)
		if tok == "" {
			continue
		}
		if idx := strings.IndexByte(tok, ':'); idx >= 0 {
			tok = tok[idx+1:]
		}
		xIdx := strings.LastIndexByte(tok, 'x')
		if xIdx <= 0 {
			continue
		}
		iid := strings.TrimSpace(tok[:xIdx])
		amt, err := strconv.Atoi(strings.TrimSpace(tok[xIdx+1:]))
		if err == nil && iid != "" && amt > 0 {
			out = append(out, struct {
				ItemID string
				Amount int
			}{ItemID: iid, Amount: amt})
		}
	}
	return out
}

// exchangeShopGoodsLocked looks up goodsID in official Shop/*GoodsTable.csv catalog, verifies & deducts cost in fresh mode
// (keeping Item_Stone_Paid uncapped/undeducted), grants actual ItemId/Pack/Equipment/Character, and updates shop_stock_info.
func (gs *GameState) exchangeShopGoodsLocked(goodsID string, qty int) ([]map[string]any, bool, string) {
	if goodsID == "" || qty <= 0 {
		return nil, false, "invalid goods"
	}
	sgMap, _ := gs.Catalog["shop_goods"].(map[string]any)
	gm, ok := sgMap[goodsID].(map[string]any)
	if !ok {
		// Graceful fallback if an unknown/custom goods ID is passed
		return gs.grantSingleAssetLocked(1, goodsID, qty), true, ""
	}
	// 1. Validate & deduct cost in fresh mode
	costs := parseShopCost(strField(gm, "cost"))
	if gs.isFreshModeLocked() {
		for _, c := range costs {
			if c.ItemID == "Item_Stone_Paid" {
				continue
			}
			if gs.itemAmountLocked(c.ItemID) < c.Amount*qty {
				return nil, false, "insufficient currency: " + c.ItemID
			}
		}
		for _, c := range costs {
			gs.consumeItemLocked(c.ItemID, c.Amount*qty)
		}
	}
	// 2. Grant actual goods item (expanding Pack_*, Equipment, Character, etc.)
	st := toInt(gm["sheet_type"], 1)
	iid := strField(gm, "item_id")
	cnt := toInt(gm["count"], 1) * qty
	granted := gs.grantSingleAssetLocked(st, iid, cnt)

	// 3. Update shop_stock_info if the item has a purchase limit
	lim := toInt(gm["limit"], 0)
	if lim == 0 {
		lim = toInt(gm["monthly"], 0)
	}
	if lim == 0 {
		lim = toInt(gm["weekly"], 0)
	}
	if lim == 0 {
		lim = toInt(gm["daily"], 0)
	}
	shopID := strField(gm, "shop_id")
	isEv, _ := gm["is_event"].(bool)
	if lim > 0 && shopID != "" {
		gs.recordShopStockLocked(shopID, goodsID, lim, qty, isEv)
	}
	return granted, true, ""
}

func (gs *GameState) recordShopStockLocked(shopID, goodsID string, maxLim, bought int, isEvent bool) {
	res := gs.resultMapLocked()
	si, _ := res["shop_stock_info"].(map[string]any)
	if si == nil {
		si = map[string]any{
			"normal_goods":       []any{},
			"shop_stone_product": []any{},
			"event_goods":        []any{},
		}
		res["shop_stock_info"] = si
	}
	bucketKey := "normal_goods"
	if isEvent {
		bucketKey = "event_goods"
	}
	arr, _ := si[bucketKey].([]any)
	for _, it := range arr {
		if m, ok := it.(map[string]any); ok && strField(m, "goods_id") == goodsID {
			rem := toInt(m["stock"], maxLim) - bought
			if rem < 0 {
				rem = 0
			}
			m["stock"] = rem
			return
		}
	}
	rem := maxLim - bought
	if rem < 0 {
		rem = 0
	}
	arr = append(arr, map[string]any{
		"shop_id":                       shopID,
		"goods_id":                      goodsID,
		"has_stock":                     true,
		"stock":                         rem,
		"has_per_day_exchangeable_time": false,
		"per_day_exchangeable_time":     0,
		"has_service_expired_time":      false,
		"service_expired_time":          0,
		"user_exchange_period_time":     0,
	})
	si[bucketKey] = arr
}

// --- Mission Progress & Receive Engine ---

// advanceMissionsOnActionLocked increments progress for matching fresh-mode missions (quest clear, enhance, gacha)
// and returns the updated MissionProgressList entries for the API response.
func (gs *GameState) advanceMissionsOnActionLocked(action string, targetID string, delta int) []any {
	if gs.activeSlotModeLocked() == "full_max" || delta <= 0 {
		return []any{}
	}
	mcat, _ := gs.Catalog["missions"].(map[string]any)
	if len(mcat) == 0 {
		return []any{}
	}
	res := gs.resultMapLocked()
	mpArr, _ := res["MissionProgressList"].([]any)
	byID := map[string]map[string]any{}
	for _, it := range mpArr {
		if m, ok := it.(map[string]any); ok {
			if mid := strField(m, "MissionId"); mid != "" {
				byID[mid] = m
			}
		}
	}

	updated := []any{}
	for mid, raw := range mcat {
		mm, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		mtype := toInt(mm["type"], 2)
		if mtype == 1 {
			continue // limited missions tracked separately
		}
		ctype := toInt(mm["content_type"], 0)
		v1 := strField(mm, "v1")
		v2 := toInt(mm["v2"], 1)
		if v2 < 1 {
			v2 = 1
		}

		matched := false
		switch action {
		case "quest_clear":
			// Common MissionContentTypes: 1=Clear specific quest (v1==qid), 2/3/4=Clear N quests
			if v1 != "" && v1 == targetID {
				matched = true
			} else if v1 == "" && (ctype == 2 || ctype == 3 || ctype == 4) {
				matched = true
			}
		case "gacha_roll":
			if ctype == 7 || ctype == 8 || strings.Contains(mid, "Gacha") {
				matched = true
			}
		case "char_enhance":
			if ctype == 10 || ctype == 11 || strings.Contains(mid, "Enhance") {
				matched = true
			}
		}
		if !matched {
			continue
		}
		cur := byID[mid]
		if cur == nil {
			cur = map[string]any{
				"MissionId":   mid,
				"Progress":    0,
				"IsAchieved":  false,
				"IsReceived":  false,
				"MissionType": mtype,
			}
			byID[mid] = cur
			mpArr = append(mpArr, cur)
		}
		if cur["IsReceived"] == true {
			continue
		}
		prog := toInt(cur["Progress"], 0) + delta
		if prog >= v2 {
			prog = v2
			cur["IsAchieved"] = true
		}
		cur["Progress"] = prog
		updated = append(updated, cur)
	}
	res["MissionProgressList"] = mpArr
	return updated
}

// recordEventPointsLocked adds event points to res["event_info_list"] and returns event_reward_info.
func (gs *GameState) recordEventPointsLocked(eventID string, addPts int) map[string]any {
	if eventID == "" || addPts <= 0 {
		return map[string]any{
			"event_id":    "",
			"new_point":   0,
			"total_point": 0,
			"reward_list": []any{},
		}
	}
	res := gs.resultMapLocked()
	arr, _ := res["event_info_list"].([]any)
	tot := addPts
	found := false
	for _, it := range arr {
		if m, ok := it.(map[string]any); ok && strField(m, "event_id") == eventID {
			tot = toInt(m["total_point"], 0) + addPts
			m["total_point"] = tot
			found = true
			break
		}
	}
	if !found {
		arr = append(arr, map[string]any{
			"event_id":    eventID,
			"total_point": tot,
		})
		res["event_info_list"] = arr
	}
	return map[string]any{
		"event_id":    eventID,
		"new_point":   addPts,
		"total_point": tot,
		"reward_list": []any{},
	}
}
