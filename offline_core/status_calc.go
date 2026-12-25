package offlinecore

import (
	"encoding/json"
	"math"
	"sort"
	"strconv"
	"strings"
)

// EraRules captures all 8 auto-derived JP 5.1.0 progression caps for a Guild Quest Ex schedule.
type EraRules struct {
	MaxCharLevel            int            `json:"max_char_level"`
	MaxMasterRank           int            `json:"max_master_rank"`
	ClassUpCaps             map[string]int `json:"class_up_caps"`
	MaxTrainingBoard        int            `json:"max_training_board"`
	AllowAdditionalLink     bool           `json:"allow_additional_link"`
	AllowMemoryBookClassAtt bool           `json:"allow_memory_book_class_attr"`
	LegendMasteryMaxGroup   int            `json:"legend_mastery_max_group"`
	TenmeiMaxLevel          int            `json:"tenmei_max_level"`
	MasterMasteryMaxLevel   int            `json:"master_mastery_max_level"`
	AllowSuperEnchant       bool           `json:"allow_super_enchant"`
	AllowedEngageCount      int            `json:"allowed_engage_count"`
}

func (er *EraRules) ClassUpCapFor(soldierType int) int {
	if er == nil || er.ClassUpCaps == nil {
		return 4
	}
	if v, ok := er.ClassUpCaps[strconv.Itoa(soldierType)]; ok {
		return v
	}
	return 0
}

type CharStatusCurve struct {
	IsMain      bool              `json:"is_main"`
	Rarity      int               `json:"rarity"`
	SoldierType int               `json:"soldier_type"`
	ForceType   int               `json:"force_type"`
	SupportType int               `json:"support_type"`
	AttackType  int               `json:"attack_type"`
	TenmeiType  int               `json:"tenmei_type"`
	TenmeiType2 int               `json:"tenmei_type2"`
	Init        [6]float64        `json:"init"`
	LvUp        [6]float64        `json:"lv_up"`
	BlUp        [6]float64        `json:"bl_up"`
	TBB13Val    [6]int            `json:"tb_b13_val"`
	TBB13Pct    [6]int            `json:"tb_b13_pct"`
	TBB4Val     [6]int            `json:"tb_b4_val"`
	TBB4Pct     [6]int            `json:"tb_b4_pct"`
	TBNodes     map[string][12]int `json:"tb_nodes"`
}

type TBNodeMeta struct {
	Board    int    `json:"board"`
	NodeType string `json:"node_type"`
	Tree     string `json:"tree"`
}

type FavStep struct {
	Lv  int    `json:"lv"`
	Add [6]int `json:"add"`
}

type MBNodeMeta struct {
	ID       string   `json:"id"`
	Ver      string   `json:"ver"`
	BookID   string   `json:"book_id"`
	PageType int      `json:"page_type"`
	MaxLv    int      `json:"max_lv"`
	CumPct   [][6]int `json:"cum_pct"`
}

type LMGroupMeta struct {
	Ver     string `json:"ver"`
	MainPct [6]int `json:"main_pct"`
	SuppPct [6]int `json:"supp_pct"`
}

type LMNodeMeta struct {
	Group  int    `json:"group"`
	Node   int    `json:"node"`
	Ver    string `json:"ver"`
	CT     int    `json:"ct"`
	ST     int    `json:"st"`
	BST    int    `json:"bst"`
	LvVals []int  `json:"lv_vals"`
}

type StatusTables struct {
	Chars       map[string]*CharStatusCurve `json:"chars"`
	TBNodeMeta  map[string]TBNodeMeta       `json:"tb_node_meta"`
	ClassUp     map[string][6]int           `json:"class_up"`
	FavSteps    map[string][]FavStep        `json:"fav_steps"`
	MBNodes     []MBNodeMeta                `json:"mb_nodes"`
	MRBonus     []int                       `json:"mr_bonus"`
	LMGroups    map[string]LMGroupMeta      `json:"lm_groups"`
	LMNodes     []LMNodeMeta                `json:"lm_nodes"`
	TenmeiPower []int                       `json:"tenmei_power"`
}

type userTBEntry struct {
	NodeID string
	Level  int
}

// userProgSnapshot pre-indexes a save's shared progression tables once for O(1) per-character computation.
type userProgSnapshot struct {
	MasterRank int
	Engaged    map[string]bool
	TBByChar   map[string][]userTBEntry
	MBLevels   map[string]int
	LMLevels   map[[2]int]int // [group, node] -> level
	TMLevels   map[int]int    // tenmei_group -> level
}

// ExactCharResult holds all official JP 5.1.0 StatusList components and clamped era attributes.
type ExactCharResult struct {
	CharID              string
	IsMain              bool
	Level               int
	ClassLevel          int
	SkillCostLimit      int
	IsEngaged           bool
	AllowAdditionalLink bool
	BattlePower         int
	MRVal               int
	TenmeiVal           int
	Total               [6]int
	LevelS              [6]int
	BreakLimitS         [6]int
	TBVal               [6]int
	TBPct               [6]int
	MBPct               [6]int
	MRPct               [6]int
	LMPct               [6]int
	FavS                [6]int
	ClassUpS            [6]int
	TenmeiS             [6]int
	TotalBase           [6]int
}

func halfUp(x float64) int {
	return int(math.Floor(x + 0.5))
}

func vecToStatusBlock(v [6]int, pmatk int) map[string]any {
	return map[string]any{
		"Hp":                       v[0],
		"PhysicalAttack":           v[1],
		"PhysicalDefence":          v[2],
		"MagicalAttack":            v[3],
		"MagicalDefence":           v[4],
		"Technique":                v[5],
		"PhysicalAndMagicalAttack": pmatk,
	}
}

func soldierToMBPage(soldierType int) int {
	switch soldierType {
	case 1, 2:
		return 1
	case 3, 7:
		return 2
	case 4, 5:
		return 3
	case 6, 8:
		return 4
	default:
		return 0
	}
}

func mbMatches(bookID string, pageType int, isMain bool, soldierType, forceType, supportType int) bool {
	if strings.HasPrefix(bookID, "Memory_Book_Class_Attribute") {
		return false
	}
	if strings.HasPrefix(bookID, "Memory_Book_Class_") {
		return soldierToMBPage(soldierType) == pageType
	}
	if strings.HasPrefix(bookID, "Memory_Book_Symbol_") {
		return forceType == pageType
	}
	if strings.HasPrefix(bookID, "Memory_Book_Supporttype_") {
		return !isMain && supportType == pageType
	}
	return false
}

func parseStatusTablesFromCatalog(catalog map[string]any) *StatusTables {
	raw, ok := catalog["status_tables"]
	if !ok || raw == nil {
		return nil
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var st StatusTables
	if err := json.Unmarshal(b, &st); err != nil || len(st.Chars) == 0 {
		return nil
	}
	return &st
}

func buildUserProgSnapshot(res map[string]any) *userProgSnapshot {
	snap := &userProgSnapshot{
		Engaged:  map[string]bool{},
		TBByChar: map[string][]userTBEntry{},
		MBLevels: map[string]int{},
		LMLevels: map[[2]int]int{},
		TMLevels: map[int]int{},
	}
	if res == nil {
		return snap
	}
	if ud, ok := res["UserData"].(map[string]any); ok {
		snap.MasterRank = toInt(ud["master_rank"], 0)
	}
	if mrd, ok := res["master_rank_data"].(map[string]any); ok {
		if mr := toInt(mrd["master_rank"], 0); mr > snap.MasterRank {
			snap.MasterRank = mr
		}
	}
	if arr, ok := res["engaged_character_id_list"].([]any); ok {
		for _, it := range arr {
			if cid, ok := it.(string); ok && cid != "" {
				snap.Engaged[cid] = true
			}
		}
	}
	if arr, ok := res["TrainingNode"].([]any); ok {
		for _, it := range arr {
			if m, ok := it.(map[string]any); ok {
				cid := strField(m, "MasterCharacterId")
				nid := strField(m, "NodeId")
				lv := toInt(m["Level"], 0)
				if cid != "" && nid != "" && lv > 0 {
					snap.TBByChar[cid] = append(snap.TBByChar[cid], userTBEntry{NodeID: nid, Level: lv})
				}
			}
		}
	}
	if mb, ok := res["memory_book"].(map[string]any); ok {
		if arr, ok := mb["memory_book_node_list"].([]any); ok {
			for _, it := range arr {
				if m, ok := it.(map[string]any); ok {
					nid := strField(m, "master_node_id")
					lv := toInt(m["level"], 0)
					if nid != "" && lv > 0 {
						snap.MBLevels[nid] = lv
					}
				}
			}
		}
	}
	if lm, ok := res["legend_mastery_list"].(map[string]any); ok {
		if arr, ok := lm["legend_enhance_info_list"].([]any); ok {
			for _, it := range arr {
				if m, ok := it.(map[string]any); ok {
					g := toInt(m["legend_mastery_group_id"], 0)
					n := toInt(m["legend_mastery_node_id"], 0)
					lv := toInt(m["legend_mastery_node_level"], 0)
					if g > 0 && n > 0 && lv > 0 {
						snap.LMLevels[[2]int{g, n}] = lv
					}
				}
			}
		}
		if arr, ok := lm["tenmei_enhance_info_list"].([]any); ok {
			for _, it := range arr {
				if m, ok := it.(map[string]any); ok {
					g := toInt(m["tenmei_mastery_group_id"], 0)
					lv := toInt(m["tenmei_mastery_level"], 0)
					if g > 0 && lv > 0 {
						snap.TMLevels[g] = lv
					}
				}
			}
		}
	}
	return snap
}

// ComputeExactCharStatus computes the official JP 5.1.0 StatusList and BattlePower for a character.
// When era != nil, all 8 progression systems are clamped to the era rules without mutating save state.
func (gs *GameState) ComputeExactCharStatus(
	snap *userProgSnapshot,
	ch map[string]any,
	isSupport bool,
	era *EraRules,
	eraVer string,
) (ExactCharResult, bool) {
	var out ExactCharResult
	if gs.StatusTables == nil || ch == nil {
		return out, false
	}
	cid := strField(ch, "master_character_id")
	ci, ok := gs.StatusTables.Chars[cid]
	if !ok || ci == nil {
		return out, false
	}
	isMain := !isSupport
	ct := 1
	if isSupport {
		ct = 2
	}

	lv := toInt(ch["level"], 1)
	if lv < 1 {
		lv = 1
	}
	bl := toInt(ch["break_limit"], 1)
	if bl < 1 {
		bl = 1
	}
	fav := toInt(ch["favorability_level"], 1)
	if fav < 1 {
		fav = 1
	}
	clsLv := toInt(ch["class_level"], 0)
	if clsLv < 0 {
		clsLv = 0
	}
	mr := snap.MasterRank
	engaged := snap.Engaged[cid]
	tbMaxBoard := 4
	allowAddLink := true
	lmMaxGroup := 3
	tmMaxLv := 120

	if era != nil {
		if era.MaxCharLevel > 0 && lv > era.MaxCharLevel {
			lv = era.MaxCharLevel
		}
		if mr > era.MaxMasterRank {
			mr = era.MaxMasterRank
		}
		clsCap := era.ClassUpCapFor(ci.SoldierType)
		if clsLv > clsCap {
			clsLv = clsCap
		}
		tbMaxBoard = era.MaxTrainingBoard
		allowAddLink = era.AllowAdditionalLink
		lmMaxGroup = era.LegendMasteryMaxGroup
		tmMaxLv = era.TenmeiMaxLevel
		if engaged && eraVer != "" && gs.Era != nil {
			if ev, exists := gs.Era.EngageVersions[cid]; !exists || !versionLE(ev, eraVer) {
				engaged = false
			}
		} else if eraVer != "" {
			engaged = false
		}
	}
	skillCostLimit := 5
	if clsLv >= 1 {
		skillCostLimit = 6
	}

	// 1. Level & BreakLimit status (half_up exact official rounding)
	for i := 0; i < 6; i++ {
		out.LevelS[i] = halfUp(ci.Init[i] + float64(lv-1)*ci.LvUp[i])
		out.BreakLimitS[i] = halfUp(float64(bl) * ci.BlUp[i])
	}

	// 2. ClassUpStatus
	if clsLv > 0 {
		key := strconv.Itoa(ct) + "_" + strconv.Itoa(ci.SoldierType) + "_" + strconv.Itoa(clsLv)
		if v, exists := gs.StatusTables.ClassUp[key]; exists {
			out.ClassUpS = v
		}
	}

	// 3. FavorabilityStatus
	fkey := strconv.Itoa(ct) + "_" + strconv.Itoa(ci.Rarity)
	for _, step := range gs.StatusTables.FavSteps[fkey] {
		if step.Lv <= fav {
			for i := 0; i < 6; i++ {
				out.FavS[i] += step.Add[i]
			}
		}
	}

	// 4. TrainingBoardStatusValue / TrainingBoardStatusPercent (exact per-node, filtered by tbMaxBoard)
	for _, ent := range snap.TBByChar[cid] {
		if ent.Level <= 0 {
			continue
		}
		meta, exists := gs.StatusTables.TBNodeMeta[ent.NodeID]
		if !exists || meta.Board > tbMaxBoard {
			continue
		}
		delta, ok := ci.TBNodes[meta.NodeType]
		if !ok {
			continue
		}
		for i := 0; i < 6; i++ {
			out.TBVal[i] += delta[i] * ent.Level
			out.TBPct[i] += delta[6+i] * ent.Level
		}
	}

	// 5. MemoryBookStatusPercent (exact per-node, filtered by eraVer when era != nil)
	if len(snap.MBLevels) > 0 {
		for idx := range gs.StatusTables.MBNodes {
			mn := &gs.StatusTables.MBNodes[idx]
			nlv := snap.MBLevels[mn.ID]
			if nlv <= 0 {
				continue
			}
			if era != nil && eraVer != "" && !versionLE(mn.Ver, eraVer) {
				continue
			}
			if !mbMatches(mn.BookID, mn.PageType, isMain, ci.SoldierType, ci.ForceType, ci.SupportType) {
				continue
			}
			if nlv >= len(mn.CumPct) {
				nlv = len(mn.CumPct) - 1
			}
			for i := 0; i < 6; i++ {
				out.MBPct[i] += mn.CumPct[nlv][i]
			}
		}
	}

	// 6. MasterRankStatusPercent
	mrClamped := mr
	if mrClamped < 0 {
		mrClamped = 0
	}
	if len(gs.StatusTables.MRBonus) > 0 {
		if mrClamped >= len(gs.StatusTables.MRBonus) {
			mrClamped = len(gs.StatusTables.MRBonus) - 1
		}
		out.MRVal = gs.StatusTables.MRBonus[mrClamped]
		for i := 0; i < 6; i++ {
			out.MRPct[i] = out.MRVal
		}
	}

	// 7. LegendMasteryPercent (filtered by lmMaxGroup)
	if lmMaxGroup > 0 && len(snap.LMLevels) > 0 {
		for idx := range gs.StatusTables.LMNodes {
			ln := &gs.StatusTables.LMNodes[idx]
			if ln.Group > lmMaxGroup {
				continue
			}
			nlv := snap.LMLevels[[2]int{ln.Group, ln.Node}]
			if nlv <= 0 {
				continue
			}
			if ln.CT != ct && ln.CT != 5 {
				continue
			}
			if ln.ST != ci.SoldierType && ln.ST != 98 {
				continue
			}
			if nlv >= len(ln.LvVals) {
				nlv = len(ln.LvVals) - 1
			}
			val := ln.LvVals[nlv]
			if val <= 0 {
				continue
			}
			switch ln.BST {
			case 1:
				out.LMPct[0] += val
			case 8:
				out.LMPct[1] += val
				out.LMPct[3] += val
			case 9:
				out.LMPct[2] += val
				out.LMPct[4] += val
			}
		}
	}

	// 8. TenmeiMasteryEnhancementUpStatus (Main characters only; flat ATK & MATK bonus after percent)
	if isMain && tmMaxLv > 0 && len(gs.StatusTables.TenmeiPower) > 0 {
		addTenmei := func(tt int) {
			if tt <= 0 {
				return
			}
			tlv := snap.TMLevels[tt]
			if tlv <= 0 {
				return
			}
			if tlv > tmMaxLv {
				tlv = tmMaxLv
			}
			if tlv >= len(gs.StatusTables.TenmeiPower) {
				tlv = len(gs.StatusTables.TenmeiPower) - 1
			}
			out.TenmeiVal += gs.StatusTables.TenmeiPower[tlv]
		}
		addTenmei(ci.TenmeiType)
		if ci.TenmeiType2 > 0 && ci.TenmeiType2 != ci.TenmeiType {
			addTenmei(ci.TenmeiType2)
		}
		out.TenmeiS[1] = out.TenmeiVal
		out.TenmeiS[3] = out.TenmeiVal
	}

	// 9. Combine TotalBase & TotalStatus
	for i := 0; i < 6; i++ {
		out.TotalBase[i] = out.LevelS[i] + out.BreakLimitS[i] + out.TBVal[i] + out.FavS[i] + out.ClassUpS[i]
		pctSum := out.MBPct[i] + out.TBPct[i] + out.MRPct[i] + out.LMPct[i]
		out.Total[i] = halfUp(float64(out.TotalBase[i]*(100+pctSum))/100.0) + out.TenmeiS[i]
	}

	// 10. Official CombatPowerCalculation.csv weights
	atkVal := out.Total[1]
	if ci.AttackType == 2 {
		atkVal = out.Total[3]
	}
	baseCP := float64(out.Total[0])*0.05 + float64(atkVal)*2.0 + float64(out.Total[2])*2.0 + float64(out.Total[4])*2.0
	mult := 1.0 + 0.1*float64(bl) + 0.1*float64(clsLv)
	if engaged {
		mult += 0.05
	}
	bp := halfUp(baseCP * mult)
	if bp < 1 {
		bp = 1
	}

	out.CharID = cid
	out.IsMain = isMain
	out.Level = lv
	out.ClassLevel = clsLv
	out.SkillCostLimit = skillCostLimit
	out.IsEngaged = engaged
	out.AllowAdditionalLink = allowAddLink
	out.BattlePower = bp
	return out, true
}

func applyExactResultToCharMap(ch map[string]any, isSupport bool, r ExactCharResult) {
	zero := vecToStatusBlock([6]int{}, 0)
	if isSupport {
		ch["StatusList"] = map[string]any{
			"TotalStatus":                vecToStatusBlock(r.Total, 0),
			"CharacterLevelStatus":       vecToStatusBlock(r.LevelS, 0),
			"CurrentBreakLimitStatus":    vecToStatusBlock(r.BreakLimitS, 0),
			"TrainingBoardStatusValue":   vecToStatusBlock(r.TBVal, 0),
			"MemoryBookStatusPercent":    vecToStatusBlock(r.MBPct, 0),
			"TrainingBoardStatusPercent": vecToStatusBlock(r.TBPct, 0),
			"MasterRankStatusPercent":    vecToStatusBlock(r.MRPct, r.MRVal),
			"LegendMasteryStatusPercent": vecToStatusBlock(r.LMPct, 0),
			"FavorabilityStatus":         vecToStatusBlock(r.FavS, 0),
			"ClassUpStatus":              vecToStatusBlock(r.ClassUpS, 0),
			"total_base_status":          vecToStatusBlock(r.TotalBase, 0),
		}
		ch["additional_status"] = zero
		ch["CharaBattlePower"] = r.BattlePower
	} else {
		ch["StatusList"] = map[string]any{
			"TotalStatus":                      vecToStatusBlock(r.Total, 0),
			"CharacterLevelStatus":             vecToStatusBlock(r.LevelS, 0),
			"CurrentBreakLimitStatus":          vecToStatusBlock(r.BreakLimitS, 0),
			"TrainingBoardStatusValue":         vecToStatusBlock(r.TBVal, 0),
			"MemoryBookStatusPercent":          vecToStatusBlock(r.MBPct, 0),
			"TrainingBoardStatusPercent":       vecToStatusBlock(r.TBPct, 0),
			"MasterRankStatusPercent":          vecToStatusBlock(r.MRPct, r.MRVal),
			"LegendMasteryPercent":             vecToStatusBlock(r.LMPct, 0),
			"FavorabilityStatus":               vecToStatusBlock(r.FavS, 0),
			"ClassUpStatus":                    vecToStatusBlock(r.ClassUpS, 0),
			"TenmeiMasteryEnhancementUpStatus": vecToStatusBlock(r.TenmeiS, r.TenmeiVal),
		}
		ch["AdditionalStatus"] = zero
		ch["TotalBattlePower"] = r.BattlePower
		ch["skill_cost_limit"] = r.SkillCostLimit
	}
}

// migrateSaveStatusFormulaLocked losslessly upgrades pre-v6 exact-formula saves to exact JP 5.1.0 StatusList.
func (gs *GameState) migrateSaveStatusFormulaLocked(res map[string]any) {
	if gs.StatusTables == nil || res == nil {
		return
	}
	if toInt(res["offline_status_formula_ver"], 0) >= 2 {
		return
	}
	cl, ok := res["CharacterList"].(map[string]any)
	if !ok || cl == nil {
		res["offline_status_formula_ver"] = 2
		return
	}
	snap := buildUserProgSnapshot(res)
	for _, spec := range []struct {
		key    string
		isSupp bool
	}{
		{"mainCharacterList", false},
		{"supportCharacterList", true},
	} {
		arr, ok := cl[spec.key].([]any)
		if !ok {
			continue
		}
		for _, it := range arr {
			ch, ok := it.(map[string]any)
			if !ok {
				continue
			}
			if r, ok2 := gs.ComputeExactCharStatus(snap, ch, spec.isSupp, nil, ""); ok2 {
				applyExactResultToCharMap(ch, spec.isSupp, r)
			}
		}
	}
	// Refresh encyclopedia max status preview from exact seed if available
	if b, err := gs.CoreFS.ReadFile("seed", "full_max_user_data.json"); err == nil {
		var seed map[string]any
		if json.Unmarshal(b, &seed) == nil {
			if sr, ok := seed["result"].(map[string]any); ok {
				if sv := sr["all_character_max_status_list"]; sv != nil {
					res["all_character_max_status_list"] = sv
				}
			}
		}
	}
	res["offline_status_formula_ver"] = 2
}

func (gs *GameState) eraAllowedEngagesLocked(ver string) []string {
	out := []string{}
	if gs.Era == nil || ver == "" {
		return out
	}
	for cid, ev := range gs.Era.EngageVersions {
		if versionLE(ev, ver) {
			out = append(out, cid)
		}
	}
	sort.Strings(out)
	return out
}

// buildGuildExEraProjectionLocked computes read-only era-rolled-back attributes for every allowed
// character in the active (or specified) Guild Quest Ex schedule without modifying permanent save state.
func (gs *GameState) buildGuildExEraProjectionLocked(sid int) map[string]any {
	if sid < 1 || sid > 60 {
		sid = gs.activeGuildExScheduleLocked()
	}
	eraLock := gs.isGuildExEraLockLocked()
	sched := gs.findEraScheduleLocked(sid)
	ver := "4.24.0"
	rnd := 57
	var rules *EraRules
	if sched != nil {
		ver = sched.Version
		rnd = sched.RoundNo
		rCopy := sched.EraRules
		rules = &rCopy
	}
	engages := gs.eraAllowedEngagesLocked(ver)
	charsOut := make([]map[string]any, 0, 256)

	res := gs.resultMapReadLocked()
	if res != nil {
		if cl, ok := res["CharacterList"].(map[string]any); ok && gs.StatusTables != nil {
			snap := buildUserProgSnapshot(res)
			appendList := func(key string, isSupp bool) {
				arr, _ := cl[key].([]any)
				for _, it := range arr {
					ch, ok := it.(map[string]any)
					if !ok {
						continue
					}
					cid := strField(ch, "master_character_id")
					if cid == "" {
						continue
					}
					if gs.Era != nil && ver != "" {
						if cv, exists := gs.Era.CharacterVersions[cid]; exists && !versionLE(cv, ver) {
							continue
						}
					}
					r, ok2 := gs.ComputeExactCharStatus(snap, ch, isSupp, rules, ver)
					if !ok2 {
						continue
					}
					mFlag := 1
					if isSupp {
						mFlag = 0
					}
					charsOut = append(charsOut, map[string]any{
						"id":  cid,
						"m":   mFlag,
						"lv":  r.Level,
						"cl":  r.ClassLevel,
						"sc":  r.SkillCostLimit,
						"en":  boolToInt(r.IsEngaged),
						"al":  boolToInt(r.AllowAdditionalLink),
						"bp":  r.BattlePower,
						"tot": r.Total[:],
						"lvs": r.LevelS[:],
						"bls": r.BreakLimitS[:],
						"tbv": r.TBVal[:],
						"tbp": r.TBPct[:],
						"mbp": r.MBPct[:],
						"fav": r.FavS[:],
						"cls": r.ClassUpS[:],
						"tbs": r.TotalBase[:],
					})
				}
			}
			appendList("mainCharacterList", false)
			appendList("supportCharacterList", true)
		}
	}

	return map[string]any{
		"schedule_id":     sid,
		"round_no":        rnd,
		"version":         ver,
		"era_lock":        eraLock,
		"era_caps":        rules,
		"allowed_engages": engages,
		"chars":           charsOut,
	}
}

// trimSkillsForEraCostLocked trims a Guild Ex preset slot's skill_ids so cumulative cost <= limit.
// Does NOT modify the player's permanent SetSkillList.
func (gs *GameState) trimSkillsForEraCostLocked(skills []any, limit int) []any {
	if limit <= 0 || len(skills) == 0 {
		return skills
	}
	out := make([]any, 0, len(skills))
	used := 0
	for _, raw := range skills {
		sid := ""
		switch v := raw.(type) {
		case string:
			sid = strings.TrimSpace(v)
		case float64:
			sid = strconv.Itoa(int(v))
		case int:
			sid = strconv.Itoa(v)
		}
		if sid == "" {
			continue
		}
		cost := 2
		if gs.Era != nil {
			if c, ok := gs.Era.SkillCosts[sid]; ok && c > 0 {
				cost = c
			}
		}
		if used+cost <= limit {
			out = append(out, raw)
			used += cost
		}
	}
	return out
}

// refreshPresetSlotsBPLocked computes real mainOnlyTotalBattlePower and totalBattlePower
// for preset slots using exact official status math (or era-projected rules when eraRules != nil).
func (gs *GameState) refreshPresetSlotsBPLocked(slots []any, eraRules *EraRules, eraVer string) {
	if len(slots) == 0 {
		return
	}
	res := gs.resultMapLocked()
	cl, _ := res["CharacterList"].(map[string]any)
	mainByID := map[string]map[string]any{}
	suppByID := map[string]map[string]any{}
	if cl != nil {
		if arr, ok := cl["mainCharacterList"].([]any); ok {
			for _, it := range arr {
				if m, ok := it.(map[string]any); ok {
					if cid := strField(m, "master_character_id"); cid != "" {
						mainByID[cid] = m
					}
				}
			}
		}
		if arr, ok := cl["supportCharacterList"].([]any); ok {
			for _, it := range arr {
				if m, ok := it.(map[string]any); ok {
					if cid := strField(m, "master_character_id"); cid != "" {
						suppByID[cid] = m
					}
				}
			}
		}
	}
	var snap *userProgSnapshot
	if gs.StatusTables != nil {
		snap = buildUserProgSnapshot(res)
	}
	for _, raw := range slots {
		sm, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		mcid := strField(sm, "master_main_character_id")
		scid := strField(sm, "master_support_character_id")
		mainBP := 0
		if mch := mainByID[mcid]; mch != nil {
			if snap != nil {
				if r, ok2 := gs.ComputeExactCharStatus(snap, mch, false, eraRules, eraVer); ok2 {
					mainBP = r.BattlePower
				}
			}
			if mainBP <= 0 {
				mainBP = toInt(mch["TotalBattlePower"], 0)
			}
		}
		suppBP := 0
		if scid != "" {
			if sch := suppByID[scid]; sch != nil {
				if snap != nil {
					if r, ok2 := gs.ComputeExactCharStatus(snap, sch, true, eraRules, eraVer); ok2 {
						suppBP = r.BattlePower
					}
				}
				if suppBP <= 0 {
					suppBP = toInt(sch["CharaBattlePower"], 0)
				}
			}
		}
		sm["mainOnlyTotalBattlePower"] = mainBP
		sm["totalBattlePower"] = mainBP + suppBP
	}
}
