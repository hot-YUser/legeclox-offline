package offlinecore

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// --- Auto-Derived Trilingual Editor Catalog (generated/seed/editor_catalog.json) ---

type EditorChar struct {
	ID          string `json:"id"`
	IsSupport   bool   `json:"is_support"`
	Rarity      int    `json:"rarity"`
	SoldierType int    `json:"soldier_type"`
	Ver         string `json:"ver"`
	Engageable  bool   `json:"engageable"`
	Ja          string `json:"ja"`
	TW          string `json:"tw"`
	EN          string `json:"en"`
}

type EditorMainChapter struct {
	Part      int      `json:"part"`
	Chapter   int      `json:"chapter"`
	NodeID    string   `json:"node_id"`
	QuestIDs  []string `json:"quest_ids"`
	Ja        string   `json:"ja"`
	TW        string   `json:"tw"`
	EN        string   `json:"en"`
	UnlockNos []int    `json:"unlock_nos"`
}

type EditorReleaseMilestone struct {
	No      int    `json:"no"`
	Part    int    `json:"part"`
	Chapter int    `json:"chapter"`
	Section int    `json:"section"`
	Rank    int    `json:"rank"`
	Unlock  int    `json:"unlock"`
	Ja      string `json:"ja"`
	TW      string `json:"tw"`
	EN      string `json:"en"`
}

type EditorItem struct {
	ID     string `json:"id"`
	Cat    int    `json:"cat"`
	Mid    int    `json:"mid"`
	Group  string `json:"group"`
	Rarity int    `json:"rarity"`
	Max    int    `json:"max"`
	Ja     string `json:"ja"`
	TW     string `json:"tw"`
	EN     string `json:"en"`
}

type EditorCatalog struct {
	Chars             []EditorChar             `json:"chars"`
	MainChapters      []EditorMainChapter      `json:"main_chapters"`
	ReleaseMilestones []EditorReleaseMilestone `json:"release_milestones"`
	Items             []EditorItem             `json:"items"`

	charByID    map[string]*EditorChar
	itemByID    map[string]*EditorItem
	chapterByPC map[[2]int]*EditorMainChapter
	questToPC   map[string][2]int
	milestoneNo map[int]*EditorReleaseMilestone
}

func (ec *EditorCatalog) buildLookup() {
	ec.charByID = make(map[string]*EditorChar, len(ec.Chars))
	for i := range ec.Chars {
		ec.charByID[ec.Chars[i].ID] = &ec.Chars[i]
	}
	ec.itemByID = make(map[string]*EditorItem, len(ec.Items))
	for i := range ec.Items {
		ec.itemByID[ec.Items[i].ID] = &ec.Items[i]
	}
	ec.chapterByPC = make(map[[2]int]*EditorMainChapter, len(ec.MainChapters))
	ec.questToPC = make(map[string][2]int, len(ec.MainChapters))
	for i := range ec.MainChapters {
		ch := &ec.MainChapters[i]
		ec.chapterByPC[[2]int{ch.Part, ch.Chapter}] = ch
		for _, qid := range ch.QuestIDs {
			ec.questToPC[qid] = [2]int{ch.Part, ch.Chapter}
		}
	}
	ec.milestoneNo = make(map[int]*EditorReleaseMilestone, len(ec.ReleaseMilestones))
	for i := range ec.ReleaseMilestones {
		ec.milestoneNo[ec.ReleaseMilestones[i].No] = &ec.ReleaseMilestones[i]
	}
}

// --- Structured Error Type for Rule Violations ---

type editorRuleError struct {
	HTTPStatus int
	Code       string
	Feature    string
	ReqPart    int
	ReqChapter int
	ReqRank    int
	Label      string
	Message    string
}

func (e *editorRuleError) Error() string { return e.Message }

// --- Pure Helpers ---

func deepCloneAny(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			out[k] = deepCloneAny(val)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, val := range t {
			out[i] = deepCloneAny(val)
		}
		return out
	default:
		return v
	}
}

func cumulativeExpForLevel(tbl [][2]int, targetLv int) int {
	if targetLv <= 1 {
		return 0
	}
	sum := 0
	for _, p := range tbl {
		if p[0] <= targetLv {
			sum += p[1]
		}
	}
	return sum
}

func maxStaminaForRank(rank int) int {
	if rank <= 1 {
		return 100
	}
	if rank >= 100 {
		return 240
	}
	return 100 + ((rank-1)*140)/99
}

func progAtLeast(curP, curC, reqP, reqC int) bool {
	if reqP <= 0 && reqC <= 0 {
		return true
	}
	if curP != reqP {
		return curP > reqP
	}
	return curC >= reqC
}

func localizedMilestoneLabel(m *EditorReleaseMilestone, lang string, fallback string) string {
	if m == nil {
		return fallback
	}
	switch lang {
	case "ja":
		if m.Ja != "" {
			return m.Ja
		}
	case "en":
		if m.EN != "" {
			return m.EN
		}
	default:
		if m.TW != "" {
			return m.TW
		}
	}
	if m.Ja != "" {
		return m.Ja
	}
	return fallback
}

// --- Progress & Unlock Rule Computation (Single Source of Truth) ---

type unlockRuleDef struct {
	Key        string
	No         int
	ReqPart    int
	ReqChapter int
	ReqRank    int
	Fallback   string
}

var canonicalUnlockDefs = []unlockRuleDef{
	{"main_board", 5, 1, 7, 0, "Main Training Board"},
	{"support_board", 7, 1, 12, 0, "Support Training Board"},
	{"sub_quest", 4, 1, 7, 0, "Sub Quest"},
	{"sp_quest", 6, 1, 8, 0, "SP Quest"},
	{"enchant", 14, 1, 33, 0, "Enchant"},
	{"guild", 23, 1, 49, 0, "Guild"},
	{"memory_book", 17, 1, 54, 0, "Memory Book"},
	{"tower", 19, 1, 67, 0, "Tower of Conquerors"},
	{"class_up", 33, 1, 89, 0, "Master Class Challenge"},
	{"master_rank", 29, 0, 0, 100, "Master Rank"},
	{"part2", 30, 1, 152, 0, "Main Quest Part 2"},
	{"legend_mastery", 36, 2, 120, 0, "Oracle Liberator"},
}

type unlockState struct {
	Unlocked   bool   `json:"unlocked"`
	ReqPart    int    `json:"req_part"`
	ReqChapter int    `json:"req_chapter"`
	ReqRank    int    `json:"req_rank"`
	Label      string `json:"label"`
}

func (gs *GameState) computeMainProgressLocked(res map[string]any) (int, int) {
	if res == nil {
		return 0, 0
	}
	maxP, maxC := 0, 0
	uqs, _ := res["UserQuestList"].([]any)
	qmap, _ := gs.Catalog["quests"].(map[string]any)
	for _, it := range uqs {
		m, ok := it.(map[string]any)
		if !ok || toInt(m["TotalClearCount"], 0) <= 0 {
			continue
		}
		qid := strField(m, "MasterQuestId")
		if qid == "" {
			continue
		}
		var p, c int
		if gs.EditorCat != nil {
			if pc, ok2 := gs.EditorCat.questToPC[qid]; ok2 {
				p, c = pc[0], pc[1]
			}
		}
		if p == 0 && qmap != nil {
			if qe, ok2 := qmap[qid].(map[string]any); ok2 && toInt(qe["type"], 0) == 1 {
				p = toInt(qe["part"], 0)
				c = toInt(qe["chapter"], 0)
			}
		}
		if p > 0 && c > 0 {
			if p > maxP || (p == maxP && c > maxC) {
				maxP, maxC = p, c
			}
		}
	}
	return maxP, maxC
}

func (gs *GameState) computeUnlocksLocked(res map[string]any, consoleLang string) map[string]unlockState {
	rank := 1
	if ud, ok := res["UserData"].(map[string]any); ok && ud != nil {
		rank = toInt(ud["level"], 1)
	}
	mp, mc := gs.computeMainProgressLocked(res)
	out := make(map[string]unlockState, len(canonicalUnlockDefs))
	for _, d := range canonicalUnlockDefs {
		var ms *EditorReleaseMilestone
		if gs.EditorCat != nil {
			ms = gs.EditorCat.milestoneNo[d.No]
		}
		unlocked := true
		if d.ReqPart > 0 || d.ReqChapter > 0 {
			if !progAtLeast(mp, mc, d.ReqPart, d.ReqChapter) {
				unlocked = false
			}
		}
		if d.ReqRank > 0 && rank < d.ReqRank {
			unlocked = false
		}
		out[d.Key] = unlockState{
			Unlocked:   unlocked,
			ReqPart:    d.ReqPart,
			ReqChapter: d.ReqChapter,
			ReqRank:    d.ReqRank,
			Label:      localizedMilestoneLabel(ms, consoleLang, d.Fallback),
		}
	}
	return out
}

func (gs *GameState) isTutorialDoneLocked(res map[string]any) (bool, int) {
	st := 0
	if tp, ok := res["TutorialProgress"].(map[string]any); ok && tp != nil {
		st = toInt(tp["Stage"], 0)
	}
	if ud, ok := res["UserData"].(map[string]any); ok && ud != nil {
		if us := toInt(ud["tutorialStage"], 0); us > st {
			st = us
		}
	}
	return st >= 100, st
}

// --- Core Atomic Save Mutation Primitives (Inv 1-5) ---

func (gs *GameState) recalcAllOwnedCharsLocked() {
	if gs.StatusTables == nil {
		return
	}
	res := gs.resultMapLocked()
	cl, _ := res["CharacterList"].(map[string]any)
	if cl == nil {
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
		arr, _ := cl[spec.key].([]any)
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
}

func (gs *GameState) clampAllCharLevelsToCapLocked() {
	res := gs.resultMapLocked()
	ud, _ := res["UserData"].(map[string]any)
	if ud == nil {
		return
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
	cl, _ := res["CharacterList"].(map[string]any)
	if cl == nil {
		return
	}
	tblMain := gs.curveTableLocked("char_lv_1")
	tblSupp := gs.curveTableLocked("char_lv_2")
	for _, spec := range []struct {
		key string
		tbl [][2]int
	}{
		{"mainCharacterList", tblMain},
		{"supportCharacterList", tblSupp},
	} {
		arr, _ := cl[spec.key].([]any)
		for _, it := range arr {
			ch, ok := it.(map[string]any)
			if !ok {
				continue
			}
			lv := toInt(ch["level"], 1)
			if lv > capLv {
				ch["level"] = capLv
				ch["exp"] = cumulativeExpForLevel(spec.tbl, capLv)
			} else if lv < 1 {
				ch["level"] = 1
				ch["exp"] = 0
			}
		}
	}
}

const (
	questTypeMain     = 1
	questTypeSub      = 2
	questTypeInvasion = 3
	questTypeSP       = 4
	questTypeChara    = 5
	questTypeTower    = 6
	questTypeEvent    = 8
)

type masterRankCostDef struct {
	CostID       string
	RequiredCost string
}

type masterRankJewelDef struct {
	JewelID string
	Costs   []masterRankCostDef
}

func (gs *GameState) masterRankCatalogLocked() []masterRankJewelDef {
	if gs.Catalog != nil {
		if raw, ok := gs.Catalog["master_rank_jewels"].([]any); ok && len(raw) > 0 {
			out := make([]masterRankJewelDef, 0, len(raw))
			for _, it := range raw {
				jm, ok2 := it.(map[string]any)
				if !ok2 {
					continue
				}
				jid := strField(jm, "jewel_id")
				if jid == "" {
					continue
				}
				var costs []masterRankCostDef
				if carrs, ok3 := jm["costs"].([]any); ok3 {
					costs = make([]masterRankCostDef, 0, len(carrs))
					for _, ci := range carrs {
						if cm, ok4 := ci.(map[string]any); ok4 {
							cid := strField(cm, "cost_id")
							if cid != "" {
								costs = append(costs, masterRankCostDef{
									CostID:       cid,
									RequiredCost: strField(cm, "required_cost"),
								})
							}
						}
					}
				}
				out = append(out, masterRankJewelDef{JewelID: jid, Costs: costs})
			}
			if len(out) > 0 {
				return out
			}
		}
	}
	// Fallback when unit tests construct GameState without full game_catalog.json
	out := make([]masterRankJewelDef, 20)
	for i := 0; i < 20; i++ {
		out[i] = masterRankJewelDef{
			JewelID: fmt.Sprintf("Master_Rank_%02d", i+1),
		}
	}
	return out
}

// buildCanonicalMasterRankDataLocked constructs a complete 20-jewel master_rank_data payload
// satisfying CharacterPageTopBehaviour.Setup() -> MasterRankUseCase.CanReleaseMasterRankCost().
func (gs *GameState) buildCanonicalMasterRankDataLocked(mr int, existing map[string]any) map[string]any {
	defs := gs.masterRankCatalogLocked()
	if mr < 0 {
		mr = 0
	}
	if mr > len(defs) {
		mr = len(defs)
	}
	prevReleasedAt := map[string]int64{}
	prevCostDone := map[string]bool{}
	if existing != nil {
		if arr, ok := existing["jewel_list"].([]any); ok {
			for _, it := range arr {
				jm, ok2 := it.(map[string]any)
				if !ok2 {
					continue
				}
				jid := strField(jm, "jewel_id")
				if ra := int64(toInt(jm["released_at"], 0)); jid != "" && ra > 0 {
					prevReleasedAt[jid] = ra
				}
				if cl, ok3 := jm["release_cost_list"].([]any); ok3 {
					for _, ci := range cl {
						if cm, ok4 := ci.(map[string]any); ok4 {
							cid := strField(cm, "cost_id")
							done, _ := cm["completed"].(bool)
							if cid != "" && done {
								prevCostDone[cid] = true
							}
						}
					}
				}
			}
		}
	}
	now := time.Now().Unix()
	jewels := make([]any, 0, len(defs))
	for idx, def := range defs {
		isReleased := idx < mr
		relAt := int64(0)
		if isReleased {
			relAt = prevReleasedAt[def.JewelID]
			if relAt <= 0 {
				relAt = now
			}
		}
		costList := make([]any, 0, len(def.Costs))
		completedCnt := 0
		for _, c := range def.Costs {
			done := isReleased || prevCostDone[c.CostID]
			if done {
				completedCnt++
			}
			costList = append(costList, map[string]any{
				"cost_id":   c.CostID,
				"completed": done,
			})
		}
		// Prevent an unreleased jewel from having all costs marked completed out of sync
		if !isReleased && len(def.Costs) > 0 && completedCnt >= len(def.Costs) {
			completedCnt = 0
			for _, ci := range costList {
				ci.(map[string]any)["completed"] = false
			}
		}
		jewels = append(jewels, map[string]any{
			"jewel_id":          def.JewelID,
			"released":          isReleased,
			"released_at":       relAt,
			"completed_count":   completedCnt,
			"release_cost_list": costList,
		})
	}
	return map[string]any{
		"master_rank": mr,
		"jewel_list":  jewels,
		"completed":   len(defs) > 0 && mr >= len(defs),
	}
}

// healMasterRankDataLocked unconditionally repairs missing, truncated, or malformed master_rank_data
// (e.g. legacy saves missing unreleased Master_Rank_03..20 or carrying empty/string release_cost_list).
func (gs *GameState) healMasterRankDataLocked(res map[string]any) {
	if res == nil {
		return
	}
	ud, _ := res["UserData"].(map[string]any)
	oldMrd, _ := res["master_rank_data"].(map[string]any)
	mr := 0
	if oldMrd != nil {
		mr = toInt(oldMrd["master_rank"], 0)
	}
	if ud != nil {
		if umr := toInt(ud["master_rank"], 0); umr > mr && oldMrd == nil {
			mr = umr
		}
		if toInt(ud["level"], 1) < 100 {
			mr = 0
		}
	}
	canonical := gs.buildCanonicalMasterRankDataLocked(mr, oldMrd)
	res["master_rank_data"] = canonical
	if ud != nil {
		ud["master_rank"] = toInt(canonical["master_rank"], 0)
	}
}

func towerQuestFloor(qid string) int {
	idx := strings.LastIndex(qid, "_")
	if idx < 0 || idx+1 >= len(qid) {
		return 0
	}
	n, err := strconv.Atoi(qid[idx+1:])
	if err != nil {
		return 0
	}
	return n
}

func (gs *GameState) equipExpAtLevelLocked(isAmulet bool, maxExp50 int, lv int) int {
	if lv <= 1 {
		return 0
	}
	if lv > 50 {
		lv = 50
	}
	maxKey := "equip_max_exp"
	curveKey := "equip_lv_exp"
	if isAmulet {
		maxKey = "amulet_max_exp"
		curveKey = "amulet_lv_exp"
	}
	rarityKey := ""
	if gs.Catalog != nil {
		if mm, ok := gs.Catalog[maxKey].(map[string]any); ok {
			for rk, rv := range mm {
				if toInt(rv, 0) == maxExp50 {
					rarityKey = rk
					break
				}
			}
		}
		if rarityKey == "" {
			if isAmulet {
				rarityKey = "3"
			} else {
				rarityKey = "3"
			}
		}
		if cm, ok := gs.Catalog[curveKey].(map[string]any); ok {
			if arr, ok2 := cm[rarityKey].([]any); ok2 && lv-1 < len(arr) {
				return toInt(arr[lv-1], 0)
			}
		}
	}
	if maxExp50 <= 0 {
		maxExp50 = 46230
	}
	return maxExp50 * lv / 50
}

func (gs *GameState) setPlayerRankLocked(rank int) {
	if rank < 1 {
		rank = 1
	}
	if rank > offlineUserLvMax {
		rank = offlineUserLvMax
	}
	res := gs.resultMapLocked()
	ud, _ := res["UserData"].(map[string]any)
	if ud == nil {
		return
	}
	ud["level"] = rank
	ud["exp"] = cumulativeExpForLevel(gs.curveTableLocked("user_rank"), rank)
	ud["maxStamina"] = maxStaminaForRank(rank)
	if rank < 100 {
		ud["master_rank"] = 0
		res["master_rank_data"] = gs.buildCanonicalMasterRankDataLocked(0, nil)
	}
	gs.syncReleaseReadListsLocked()
	gs.clampAllCharLevelsToCapLocked()
}

func (gs *GameState) setMasterRankLocked(mr int) error {
	if mr < 0 {
		mr = 0
	}
	if mr > 20 {
		mr = 20
	}
	res := gs.resultMapLocked()
	ud, _ := res["UserData"].(map[string]any)
	if ud == nil {
		return nil
	}
	if toInt(ud["level"], 1) < 100 {
		mr = 0
	}
	canonical := gs.buildCanonicalMasterRankDataLocked(mr, nil)
	ud["master_rank"] = toInt(canonical["master_rank"], 0)
	res["master_rank_data"] = canonical
	gs.clampAllCharLevelsToCapLocked()
	return nil
}

func (gs *GameState) syncReleaseReadListsLocked() {
	res := gs.resultMapLocked()
	mp, mc := gs.computeMainProgressLocked(res)
	rank := 1
	if ud, ok := res["UserData"].(map[string]any); ok && ud != nil {
		rank = toInt(ud["level"], 1)
	}
	readSet := map[int]bool{}
	if arr, ok := res["contents_release_read_list"].([]any); ok {
		for _, v := range arr {
			if n := toInt(v, 0); n > 0 {
				readSet[n] = true
			}
		}
	}
	if gs.EditorCat != nil {
		for _, m := range gs.EditorCat.ReleaseMilestones {
			ok := true
			if m.Part > 0 || m.Chapter > 0 {
				if !progAtLeast(mp, mc, m.Part, m.Chapter) {
					ok = false
				}
			}
			if m.Rank > 0 && rank < m.Rank {
				ok = false
			}
			if ok {
				readSet[m.No] = true
				readSet[m.Unlock] = true
			}
		}
	}
	readIDs := make([]int, 0, len(readSet))
	for id := range readSet {
		readIDs = append(readIDs, id)
	}
	sort.Ints(readIDs)
	readAny := make([]any, len(readIDs))
	for i, id := range readIDs {
		readAny[i] = id
	}
	res["contents_release_read_list"] = readAny
	res["unlock_content_list"] = []any{}
	gs.PendingUnlocks = nil

	// Also mark matching contents_release_tutorial read so players never hit stale tutorial dialogs
	if tpl, err := gs.loadFullMaxTemplateLocked(); err == nil {
		if tArr, ok := tpl["contents_release_tutorial"].([]any); ok {
			// Gate each tutorial ID by its corresponding progression milestone
			allowTut := func(tid string) bool {
				switch tid {
				case "Battle_Chapter01", "Battle_Chapter02", "Battle_Chapter03", "Content_Mypage", "MyPage_EnhanceCharacter", "MyPage_Gacha", "WorldMap01":
					return progAtLeast(mp, mc, 1, 3)
				case "Battle_Chapter05", "Content_SubQuest":
					return progAtLeast(mp, mc, 1, 7)
				case "Content_SpQuest":
					return progAtLeast(mp, mc, 1, 8)
				case "Content_SupportChara_TB_World":
					return progAtLeast(mp, mc, 1, 12)
				case "Content_Invasion":
					return progAtLeast(mp, mc, 1, 32)
				case "Content_Enchant_World":
					return progAtLeast(mp, mc, 1, 33)
				case "Content_MemoryBook":
					return progAtLeast(mp, mc, 1, 54)
				case "Content_TowerQuest":
					return progAtLeast(mp, mc, 1, 67)
				case "MyPage_MasterRank":
					return rank >= 100
				case "WorldMap02":
					return progAtLeast(mp, mc, 1, 152)
				default:
					return progAtLeast(mp, mc, 1, 3)
				}
			}
			outTut := make([]any, 0, len(tArr))
			for _, it := range tArr {
				if m, ok2 := it.(map[string]any); ok2 && allowTut(strField(m, "tutorial_id")) {
					outTut = append(outTut, deepCloneAny(m))
				}
			}
			res["contents_release_tutorial"] = outTut
		}
	}
}

func (gs *GameState) setMainStoryProgressLocked(targetPart, targetChapter int) {
	if targetPart <= 0 {
		targetPart = 0
		targetChapter = 0
	} else if targetPart == 1 {
		if targetChapter < 0 {
			targetChapter = 0
		}
		if targetChapter > 152 {
			targetChapter = 152
		}
		if targetChapter == 0 {
			targetPart = 0
		}
	} else {
		targetPart = 2
		if targetChapter <= 0 {
			targetPart = 1
			targetChapter = 152
		} else if targetChapter > 205 {
			targetChapter = 205
		}
	}

	res := gs.resultMapLocked()
	// Keep all non-Main quests (MasterQuestType != 1) intact
	existing, _ := res["UserQuestList"].([]any)
	kept := make([]any, 0, len(existing)+360)
	for _, it := range existing {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		if toInt(m["MasterQuestType"], 0) == 1 {
			continue
		}
		kept = append(kept, m)
	}

	nodeID := "1"
	if targetPart > 0 && gs.EditorCat != nil {
		for _, ch := range gs.EditorCat.MainChapters {
			if ch.Part < targetPart || (ch.Part == targetPart && ch.Chapter <= targetChapter) {
				for _, qid := range ch.QuestIDs {
					kept = append(kept, map[string]any{
						"MasterQuestId":     qid,
						"MasterQuestType":   1,
						"TotalClearCount":   1,
						"DailyClearCount":   1,
						"DailySkipCount":    0,
						"DailyItemUseCount": 0,
					})
				}
				if ch.NodeID != "" {
					nodeID = ch.NodeID
				}
			}
		}
	}
	res["UserQuestList"] = kept
	if ud, ok := res["UserData"].(map[string]any); ok && ud != nil {
		ud["worldMapNodeId"] = nodeID
	}
	if tpl, err := gs.loadFullMaxTemplateLocked(); err == nil {
		syncQuestRewardsForClearedQuests(res, tpl, map[int]bool{1: true})
	}
	gs.syncReleaseReadListsLocked()
}

func canonicalRewardQuestType(qt int) int {
	if qt == 12 {
		return questTypeEvent
	}
	return qt
}

// syncQuestRewardsForClearedQuests synchronizes AchievementList, TrialList, and userQuestTreasureBox
// for the specified canonical quest types against the currently cleared quests in res["UserQuestList"],
// cloning authoritative entries from tpl (full_max_user_data.json result).
func syncQuestRewardsForClearedQuests(res, tpl map[string]any, qtypes map[int]bool) {
	if res == nil || tpl == nil || len(qtypes) == 0 {
		return
	}
	clearedQIDs := map[string]bool{}
	if uqs, ok := res["UserQuestList"].([]any); ok {
		for _, it := range uqs {
			if m, ok2 := it.(map[string]any); ok2 && toInt(m["TotalClearCount"], 0) > 0 {
				if qid := strField(m, "MasterQuestId"); qid != "" {
					clearedQIDs[qid] = true
				}
			}
		}
	}
	syncList := func(fieldKey, qidKey string) {
		cur, _ := res[fieldKey].([]any)
		out := make([]any, 0, len(cur))
		for _, it := range cur {
			if m, ok := it.(map[string]any); ok && qtypes[canonicalRewardQuestType(toInt(m["quest_type"], 0))] {
				continue
			}
			out = append(out, it)
		}
		if tArr, ok := tpl[fieldKey].([]any); ok {
			for _, it := range tArr {
				m, ok2 := it.(map[string]any)
				if !ok2 {
					continue
				}
				if !qtypes[canonicalRewardQuestType(toInt(m["quest_type"], 0))] {
					continue
				}
				if clearedQIDs[strField(m, qidKey)] {
					out = append(out, deepCloneAny(m))
				}
			}
		}
		res[fieldKey] = out
	}
	syncList("AchievementList", "MasterQuestId")
	syncList("TrialList", "MasterQuestId")
	syncList("userQuestTreasureBox", "master_quest_id")
}

func (gs *GameState) ensureMainAtLeastLocked(reqPart, reqChapter int) {
	if reqPart <= 0 && reqChapter <= 0 {
		return
	}
	res := gs.resultMapLocked()
	curP, curC := gs.computeMainProgressLocked(res)
	if !progAtLeast(curP, curC, reqPart, reqChapter) {
		gs.setMainStoryProgressLocked(reqPart, reqChapter)
	}
}

func (gs *GameState) ensureRankAtLeastLocked(reqRank int) {
	if reqRank <= 0 {
		return
	}
	res := gs.resultMapLocked()
	if ud, ok := res["UserData"].(map[string]any); ok && ud != nil {
		if toInt(ud["level"], 1) < reqRank {
			gs.setPlayerRankLocked(reqRank)
		}
	}
}

func (gs *GameState) checkGateLocked(featureKey string, autoUnlock bool, consoleLang string) error {
	res := gs.resultMapLocked()
	unlocks := gs.computeUnlocksLocked(res, consoleLang)
	st, exists := unlocks[featureKey]
	if !exists || st.Unlocked {
		return nil
	}
	if autoUnlock {
		gs.ensureMainAtLeastLocked(st.ReqPart, st.ReqChapter)
		gs.ensureRankAtLeastLocked(st.ReqRank)
		return nil
	}
	return &editorRuleError{
		HTTPStatus: http.StatusConflict,
		Code:       "PREREQUISITE_LOCKED",
		Feature:    featureKey,
		ReqPart:    st.ReqPart,
		ReqChapter: st.ReqChapter,
		ReqRank:    st.ReqRank,
		Label:      st.Label,
		Message:    fmt.Sprintf("feature %q requires P%d-Ch%d / Rank %d", featureKey, st.ReqPart, st.ReqChapter, st.ReqRank),
	}
}

func (gs *GameState) setCharTrainingBoardsForSetLocked(cids map[string]bool, maxBoard int) error {
	if maxBoard < 0 {
		maxBoard = 0
	}
	if maxBoard > 4 {
		maxBoard = 4
	}
	res := gs.resultMapLocked()
	curNodes, _ := res["TrainingNode"].([]any)
	kept := make([]any, 0, len(curNodes))
	for _, it := range curNodes {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		if cids[strField(m, "MasterCharacterId")] {
			continue
		}
		kept = append(kept, m)
	}
	if maxBoard > 0 {
		tpl, err := gs.loadFullMaxTemplateLocked()
		if err != nil {
			return err
		}
		if tNodes, ok := tpl["TrainingNode"].([]any); ok {
			for _, it := range tNodes {
				m, ok2 := it.(map[string]any)
				if !ok2 {
					continue
				}
				cid := strField(m, "MasterCharacterId")
				if !cids[cid] {
					continue
				}
				if toInt(m["BoardType"], 1) <= maxBoard {
					kept = append(kept, deepCloneAny(m))
				}
			}
		}
	}
	res["TrainingNode"] = kept

	// Sync SupportCharacter additional_link_soldier_type_list (Board 4 unlocks all soldier links)
	if cl, ok := res["CharacterList"].(map[string]any); ok && cl != nil {
		if arr, ok2 := cl["supportCharacterList"].([]any); ok2 {
			for _, it := range arr {
				ch, ok3 := it.(map[string]any)
				if !ok3 || !cids[strField(ch, "master_character_id")] {
					continue
				}
				if maxBoard >= 4 {
					ch["additional_link_soldier_type_list"] = []any{1, 2, 3, 4, 5, 6, 7, 8}
				} else {
					ch["additional_link_soldier_type_list"] = []any{}
				}
			}
		}
	}
	return nil
}

func (gs *GameState) setCharEngageLocked(cid string, engage bool) error {
	res := gs.resultMapLocked()
	if engage {
		// Strict 244 official engageable whitelist
		allowed := false
		if gs.Era != nil && gs.Era.EngageVersions != nil {
			_, allowed = gs.Era.EngageVersions[cid]
		} else if gs.EditorCat != nil {
			if ec := gs.EditorCat.charByID[cid]; ec != nil {
				allowed = ec.Engageable
			}
		}
		if !allowed {
			return nil // silently skip non-engageable characters in batch; single-char UI disables toggle
		}
	}
	arr, _ := res["engaged_character_id_list"].([]any)
	found := false
	out := make([]any, 0, len(arr)+1)
	for _, it := range arr {
		s, _ := it.(string)
		if s == "" {
			continue
		}
		if s == cid {
			found = true
			if !engage {
				continue
			}
		}
		out = append(out, s)
	}
	if engage && !found {
		out = append(out, cid)
	}
	res["engaged_character_id_list"] = out
	return nil
}

func (gs *GameState) acquireCharIfMissingLocked(cid string) (map[string]any, bool, bool) {
	if ch, isSupp := gs.findCharLocked(cid, 0); ch != nil {
		return ch, isSupp, false
	}
	_, isSupp, _ := gs.charCatalogEntryLocked(cid)
	if isSupp {
		gs.addSupportCharLocked(cid)
	} else {
		gs.addMainCharLocked(cid)
	}
	ch, isSupp := gs.findCharLocked(cid, 0)
	return ch, isSupp, true
}

func (gs *GameState) applyCharStatsFieldsLocked(ch map[string]any, isSupp bool, lvPtr, blPtr, favPtr, clsPtr *int) {
	res := gs.resultMapLocked()
	ud, _ := res["UserData"].(map[string]any)
	rk := 100
	mr := 0
	if ud != nil {
		rk = toInt(ud["level"], 1)
		mr = toInt(ud["master_rank"], 0)
		if rk < 100 {
			mr = 0
		}
	}
	capLv := rk + mr
	if capLv < 1 {
		capLv = 1
	}
	if capLv > 120 {
		capLv = 120
	}

	if lvPtr != nil {
		lv := *lvPtr
		if lv < 1 {
			lv = 1
		}
		if lv > capLv {
			lv = capLv
		}
		ch["level"] = lv
		curveKey := "char_lv_1"
		if isSupp {
			curveKey = "char_lv_2"
		}
		ch["exp"] = cumulativeExpForLevel(gs.curveTableLocked(curveKey), lv)
	}
	if blPtr != nil {
		bl := *blPtr
		_, _, rar := gs.charCatalogEntryLocked(strField(ch, "master_character_id"))
		minStar := initialStarForRarity(rar)
		if bl < minStar {
			bl = minStar
		}
		if bl > 6 {
			bl = 6
		}
		ch["break_limit"] = bl
	}
	if favPtr != nil {
		fav := *favPtr
		if fav < 1 {
			fav = 1
		}
		if fav > 20 {
			fav = 20
		}
		ch["favorability_level"] = fav
		ch["favorability_exp"] = cumulativeExpForLevel(gs.curveTableLocked("favorite_lv"), fav)
	}
	if clsPtr != nil {
		cls := *clsPtr
		if cls < 0 {
			cls = 0
		}
		if cls > 4 {
			cls = 4
		}
		ch["class_level"] = cls
		if !isSupp {
			if cls >= 1 {
				ch["skill_cost_limit"] = 6
			} else {
				ch["skill_cost_limit"] = 5
			}
		}
	}
}

// applyPart1ClearPresetLocked transforms a fresh_start save into the authentic Part 1 Clear mid-game preset:
// Tutorial done, Main Part 1 (1-152) cleared (worldMapNodeId="113"), Rank 100, Master Rank 0 (20 canonical jewels),
// Part 1 era (ver < 2.0.0) 217 characters (127 Main + 90 Support) at Lv.100 / ★4 / Fav 10 / Board 1-2 / Class Lv.2,
// Sub Ch 1-6 (108/216), SP first 90 non-True (90/180), Invasion first 50 (50/99), Tower 50F (TOWER_* 1..50),
// Memory Book all 144 nodes Lv.5, Part 1 equipments (344) + all 24 amulets at Lv.25 / break_limit 3 / MaxLevel 30,
// Character Stories _1&_2 of owned chars (~432), Events 0, Oracle Liberator 0.
func (gs *GameState) applyPart1ClearPresetLocked() error {
	gs.applyTutorialSkipLocked()
	gs.setMainStoryProgressLocked(1, 152)
	gs.setPlayerRankLocked(100)
	if err := gs.setMasterRankLocked(0); err != nil {
		return err
	}

	res := gs.resultMapLocked()
	tpl, err := gs.loadFullMaxTemplateLocked()
	if err != nil {
		return err
	}

	// 1. Acquire Part 1 era characters (ver < 2.0.0 -> 217 chars: 127 Main + 90 Support)
	//    at Lv.100, ★4 (clamped >= initial star), Fav Lv.10, Master Class Lv.2, Training Boards 1-2, Engage [].
	lv100, bl4, fav10, cls2 := 100, 4, 10, 2
	ownedSet := map[string]bool{}
	acquireAndUpgrade := func(cid string) {
		ch, isSupp, _ := gs.acquireCharIfMissingLocked(cid)
		if ch != nil {
			gs.applyCharStatsFieldsLocked(ch, isSupp, &lv100, &bl4, &fav10, &cls2)
			ch["is_new"] = false
			ownedSet[cid] = true
		}
	}
	if gs.EditorCat != nil && len(gs.EditorCat.Chars) > 0 {
		for _, ec := range gs.EditorCat.Chars {
			if parseSemverTuple(ec.Ver)[0] < 2 {
				acquireAndUpgrade(ec.ID)
			}
		}
	} else if gs.Era != nil && len(gs.Era.CharacterVersions) > 0 {
		for cid, ver := range gs.Era.CharacterVersions {
			if parseSemverTuple(ver)[0] < 2 {
				acquireAndUpgrade(cid)
			}
		}
	} else if gs.Catalog != nil {
		for _, key := range []string{"main_chars", "support_chars"} {
			if m, ok := gs.Catalog[key].(map[string]any); ok {
				for cid := range m {
					acquireAndUpgrade(cid)
				}
			}
		}
	}
	// Ensure any starter characters already present are also upgraded and included in ownedSet
	if cl, ok := res["CharacterList"].(map[string]any); ok && cl != nil {
		for _, spec := range []struct {
			key    string
			isSupp bool
		}{{"mainCharacterList", false}, {"supportCharacterList", true}} {
			if arr, ok2 := cl[spec.key].([]any); ok2 {
				for _, it := range arr {
					if ch, ok3 := it.(map[string]any); ok3 {
						cid := strField(ch, "master_character_id")
						if cid != "" && !ownedSet[cid] {
							gs.applyCharStatsFieldsLocked(ch, spec.isSupp, &lv100, &bl4, &fav10, &cls2)
							ch["is_new"] = false
							ownedSet[cid] = true
						}
					}
				}
			}
		}
	}
	if len(ownedSet) > 0 {
		if err := gs.setCharTrainingBoardsForSetLocked(ownedSet, 2); err != nil {
			return err
		}
	}
	res["engaged_character_id_list"] = []any{}

	// 2. Permanent Quest Clears (~50% mid-game): Sub Ch 1-6 (108), SP first 90 non-True, Invasion first 50, Tower 50F, Events 0
	curQuests, _ := res["UserQuestList"].([]any)
	keptQuests := make([]any, 0, len(curQuests)+460)
	for _, it := range curQuests {
		if m, ok := it.(map[string]any); ok {
			qt := toInt(m["MasterQuestType"], 0)
			if qt == questTypeSub || qt == questTypeInvasion || qt == questTypeSP || qt == questTypeTower || qt == questTypeEvent {
				continue
			}
		}
		keptQuests = append(keptQuests, it)
	}
	if tq, ok := tpl["UserQuestList"].([]any); ok {
		spAdded, invAdded := 0, 0
		for _, it := range tq {
			m, ok2 := it.(map[string]any)
			if !ok2 {
				continue
			}
			qt := toInt(m["MasterQuestType"], 0)
			qid := strField(m, "MasterQuestId")
			switch qt {
			case questTypeSub:
				if strings.HasPrefix(qid, "Sub_01_") || strings.HasPrefix(qid, "Sub_02_") ||
					strings.HasPrefix(qid, "Sub_03_") || strings.HasPrefix(qid, "Sub_04_") ||
					strings.HasPrefix(qid, "Sub_05_") || strings.HasPrefix(qid, "Sub_06_") {
					keptQuests = append(keptQuests, deepCloneAny(m))
				}
			case questTypeInvasion:
				if invAdded < 50 {
					keptQuests = append(keptQuests, deepCloneAny(m))
					invAdded++
				}
			case questTypeSP:
				if spAdded < 90 && !strings.HasPrefix(qid, "Sp_True") {
					keptQuests = append(keptQuests, deepCloneAny(m))
					spAdded++
				}
			case questTypeTower:
				if fl := towerQuestFloor(qid); fl > 0 && fl <= 50 {
					keptQuests = append(keptQuests, deepCloneAny(m))
				}
			}
		}
	}
	res["UserQuestList"] = keptQuests
	syncQuestRewardsForClearedQuests(res, tpl, map[int]bool{1: true, questTypeSub: true, questTypeEvent: true})
	res["event_info_list"] = []any{}
	res["TowerQuestRecord"] = map[string]any{
		"HighestFloor":        50,
		"CurrentQuestGroupId": "TOWER_D",
		"CurrentClearedFloor": 0,
		"CurrentUpdatedAt":    0,
	}

	// 3. Memory Book: all 144 nodes at Lv.5 (50%), pages empty
	if tmb, ok := tpl["memory_book"].(map[string]any); ok {
		nodesOut := []any{}
		if tn, ok2 := tmb["memory_book_node_list"].([]any); ok2 {
			nodesOut = make([]any, 0, len(tn))
			for _, it := range tn {
				if m, ok3 := it.(map[string]any); ok3 {
					c := deepCloneAny(m).(map[string]any)
					if toInt(c["level"], 10) > 5 {
						c["level"] = 5
					}
					nodesOut = append(nodesOut, c)
				}
			}
		}
		res["memory_book"] = map[string]any{
			"memory_book_page_list": []any{},
			"memory_book_node_list": nodesOut,
		}
	}

	// 4. Equipments (Part 1 era ver < 2.0.0 -> 344) & Amulets (all 24, v1.13-v1.18.5) at Lv.25 / break_limit 3 / MaxLevel 30
	il, _ := res["ItemList"].(map[string]any)
	if il == nil {
		il = map[string]any{"EquipmentList": []any{}, "amulet_list": []any{}, "AllItemList": []any{}}
		res["ItemList"] = il
	}
	if til, ok := tpl["ItemList"].(map[string]any); ok && til != nil {
		if teq, ok2 := til["EquipmentList"].([]any); ok2 {
			eqOut := make([]any, 0, 350)
			for idx, it := range teq {
				m, ok3 := it.(map[string]any)
				if !ok3 {
					continue
				}
				eid := strField(m, "MasterEquipmentId")
				include := false
				if gs.Era != nil && len(gs.Era.EquipmentVersions) > 0 {
					if ver, ok4 := gs.Era.EquipmentVersions[eid]; ok4 && parseSemverTuple(ver)[0] < 2 {
						include = true
					}
				} else {
					include = idx < len(teq)/2
				}
				if !include {
					continue
				}
				c := deepCloneAny(m).(map[string]any)
				maxExp50 := toInt(c["MaxExp"], 46230)
				c["CurrentLevel"] = 25
				c["MaxLevel"] = 30
				c["break_limit"] = 3
				c["CurrentExp"] = gs.equipExpAtLevelLocked(false, maxExp50, 25)
				c["MaxExp"] = gs.equipExpAtLevelLocked(false, maxExp50, 30)
				c["OwnerCharacterCategory"] = 0
				c["OwnerCharacterId"] = nil
				eqOut = append(eqOut, c)
			}
			il["EquipmentList"] = eqOut
		}
		if tam, ok2 := til["amulet_list"].([]any); ok2 {
			amOut := make([]any, 0, len(tam))
			for _, it := range tam {
				m, ok3 := it.(map[string]any)
				if !ok3 {
					continue
				}
				c := deepCloneAny(m).(map[string]any)
				maxExp50 := toInt(c["max_exp"], 46230)
				c["current_level"] = 25
				c["max_level"] = 30
				c["break_limit"] = 3
				c["current_exp"] = gs.equipExpAtLevelLocked(true, maxExp50, 25)
				c["max_exp"] = gs.equipExpAtLevelLocked(true, maxExp50, 30)
				c["owner_character_category"] = 0
				c["owner_character_id"] = nil
				amOut = append(amOut, c)
			}
			il["amulet_list"] = amOut
		}
	}

	// 5. Character Stories: _1 and _2 of owned Part 1 characters (~432/1294, leaving _3 unread)
	if tcs, ok := tpl["UserCharacterStoryList"].([]any); ok {
		stOut := make([]any, 0, len(ownedSet)*2)
		for _, it := range tcs {
			m, ok2 := it.(map[string]any)
			if !ok2 {
				continue
			}
			cid := strField(m, "MasterCharacterId")
			sid := strField(m, "StoryId")
			if ownedSet[cid] && (strings.HasSuffix(sid, "_1") || strings.HasSuffix(sid, "_2")) {
				stOut = append(stOut, deepCloneAny(m))
			}
		}
		res["UserCharacterStoryList"] = stOut
	}

	// 6. Oracle Liberator / Legend Mastery strictly 0 (unlocks at Part 2-120)
	res["legend_mastery_list"] = map[string]any{
		"legend_enhance_info_list": []any{},
		"master_enhance_info":      nil,
		"tenmei_enhance_info_list": []any{},
	}

	// 7. Mid-game treasury & moderate supplies
	gs.setItemAmountLocked("Item_Stone_Free", 30000)
	gs.setItemAmountLocked("Item_Currency_Gold", 5000000)
	res["freeStoneBalance"] = 30000
	if gs.EditorCat != nil {
		for _, it := range gs.EditorCat.Items {
			add := 0
			switch it.Group {
			case "enhance":
				add = 300
			case "board_book":
				add = 300
			case "enchant":
				add = 60
			case "favor_engage":
				add = 100
			}
			if add > 0 {
				if it.Max > 0 && add > it.Max {
					add = it.Max
				}
				gs.setItemAmountLocked(it.ID, gs.itemAmountLocked(it.ID)+add)
			}
		}
	}

	gs.recalcAllOwnedCharsLocked()
	gs.UserData = gs.normalizeImportedSaveForModeLocked(gs.UserData, "part1_clear")
	gs.enforceInfiniteCapsLocked()
	return nil
}

// fullMaxDowngradeSnapshot preserves the 4 progression fields that
// normalizeImportedSaveForModeLocked("full_max") unconditionally raises back to cap.
type fullMaxDowngradeSnapshot struct {
	mainClassLevels    []int
	supportClassLevels []int
	memoryNodeLevels   []int
	amuletStats        [][4]int // current_level, max_level, current_exp, max_exp
	equipStats         [][4]int // CurrentLevel, MaxLevel, CurrentExp, MaxExp
}

func captureFullMaxDowngradeFields(root map[string]any) *fullMaxDowngradeSnapshot {
	res, _ := root["result"].(map[string]any)
	if res == nil {
		res = root
	}
	snap := &fullMaxDowngradeSnapshot{}
	if cl, ok := res["CharacterList"].(map[string]any); ok {
		if arr, ok := cl["mainCharacterList"].([]any); ok {
			snap.mainClassLevels = make([]int, len(arr))
			for i, it := range arr {
				if ch, ok := it.(map[string]any); ok {
					snap.mainClassLevels[i] = toInt(ch["class_level"], -1)
				} else {
					snap.mainClassLevels[i] = -1
				}
			}
		}
		if arr, ok := cl["supportCharacterList"].([]any); ok {
			snap.supportClassLevels = make([]int, len(arr))
			for i, it := range arr {
				if ch, ok := it.(map[string]any); ok {
					snap.supportClassLevels[i] = toInt(ch["class_level"], -1)
				} else {
					snap.supportClassLevels[i] = -1
				}
			}
		}
	}
	if mb, ok := res["memory_book"].(map[string]any); ok {
		if arr, ok := mb["memory_book_node_list"].([]any); ok {
			snap.memoryNodeLevels = make([]int, len(arr))
			for i, it := range arr {
				if m, ok := it.(map[string]any); ok {
					snap.memoryNodeLevels[i] = toInt(m["level"], -1)
				} else {
					snap.memoryNodeLevels[i] = -1
				}
			}
		}
	}
	if il, ok := res["ItemList"].(map[string]any); ok {
		if arr, ok := il["amulet_list"].([]any); ok {
			snap.amuletStats = make([][4]int, len(arr))
			for i, it := range arr {
				if am, ok := it.(map[string]any); ok {
					snap.amuletStats[i] = [4]int{
						toInt(am["current_level"], -1),
						toInt(am["max_level"], -1),
						toInt(am["current_exp"], -1),
						toInt(am["max_exp"], -1),
					}
				} else {
					snap.amuletStats[i] = [4]int{-1, -1, -1, -1}
				}
			}
		}
		if arr, ok := il["EquipmentList"].([]any); ok {
			snap.equipStats = make([][4]int, len(arr))
			for i, it := range arr {
				if eq, ok := it.(map[string]any); ok {
					snap.equipStats[i] = [4]int{
						toInt(eq["CurrentLevel"], -1),
						toInt(eq["MaxLevel"], -1),
						toInt(eq["CurrentExp"], -1),
						toInt(eq["MaxExp"], -1),
					}
				} else {
					snap.equipStats[i] = [4]int{-1, -1, -1, -1}
				}
			}
		}
	}
	return snap
}

func (s *fullMaxDowngradeSnapshot) restore(root map[string]any) {
	if s == nil {
		return
	}
	res, _ := root["result"].(map[string]any)
	if res == nil {
		res = root
	}
	if cl, ok := res["CharacterList"].(map[string]any); ok {
		if arr, ok := cl["mainCharacterList"].([]any); ok && len(arr) == len(s.mainClassLevels) {
			for i, it := range arr {
				if ch, ok := it.(map[string]any); ok && s.mainClassLevels[i] >= 0 {
					ch["class_level"] = s.mainClassLevels[i]
				}
			}
		}
		if arr, ok := cl["supportCharacterList"].([]any); ok && len(arr) == len(s.supportClassLevels) {
			for i, it := range arr {
				if ch, ok := it.(map[string]any); ok && s.supportClassLevels[i] >= 0 {
					ch["class_level"] = s.supportClassLevels[i]
				}
			}
		}
	}
	if mb, ok := res["memory_book"].(map[string]any); ok {
		if arr, ok := mb["memory_book_node_list"].([]any); ok && len(arr) == len(s.memoryNodeLevels) {
			for i, it := range arr {
				if m, ok := it.(map[string]any); ok && s.memoryNodeLevels[i] >= 0 {
					m["level"] = s.memoryNodeLevels[i]
				}
			}
		}
	}
	if il, ok := res["ItemList"].(map[string]any); ok {
		if arr, ok := il["amulet_list"].([]any); ok && len(arr) == len(s.amuletStats) {
			for i, it := range arr {
				if am, ok := it.(map[string]any); ok && s.amuletStats[i][0] >= 0 {
					am["current_level"] = s.amuletStats[i][0]
					if s.amuletStats[i][1] >= 0 {
						am["max_level"] = s.amuletStats[i][1]
					}
					if s.amuletStats[i][2] >= 0 {
						am["current_exp"] = s.amuletStats[i][2]
					}
					if s.amuletStats[i][3] >= 0 {
						am["max_exp"] = s.amuletStats[i][3]
					}
				}
			}
		}
		if arr, ok := il["EquipmentList"].([]any); ok && len(arr) == len(s.equipStats) {
			for i, it := range arr {
				if eq, ok := it.(map[string]any); ok && s.equipStats[i][0] >= 0 {
					eq["CurrentLevel"] = s.equipStats[i][0]
					if s.equipStats[i][1] >= 0 {
						eq["MaxLevel"] = s.equipStats[i][1]
					}
					if s.equipStats[i][2] >= 0 {
						eq["CurrentExp"] = s.equipStats[i][2]
					}
					if s.equipStats[i][3] >= 0 {
						eq["MaxExp"] = s.equipStats[i][3]
					}
				}
			}
		}
	}
}

// --- Slot Context Runner (Supports Both Active & Inactive Slots Atomically with Undo Snapshot) ---

func (gs *GameState) withSlotStateLocked(slotID string, saveUndo bool, fn func(sm *SaveSlotMeta) error) error {
	if gs.Slots == nil {
		return fmt.Errorf("slots not initialized")
	}
	if slotID == "" {
		slotID = gs.Slots.ActiveSlotID
	}
	sm := gs.findSlotMetaLocked(slotID)
	if sm == nil {
		return &editorRuleError{HTTPStatus: 404, Code: "SLOT_NOT_FOUND", Message: "slot not found"}
	}
	isActive := (slotID == gs.Slots.ActiveSlotID)

	var beforeBytes []byte
	var origUD map[string]any
	if isActive {
		beforeBytes, _ = json.Marshal(gs.UserData)
	} else {
		savePath := filepath.Join(gs.slotDir(slotID), "save_state.json")
		raw, err := os.ReadFile(savePath)
		if err != nil {
			return fmt.Errorf("read slot %s: %w", slotID, err)
		}
		var parsed map[string]any
		if err := json.Unmarshal(raw, &parsed); err != nil {
			return fmt.Errorf("parse slot %s: %w", slotID, err)
		}
		beforeBytes = raw
		origUD = gs.UserData
		gs.UserData = parsed
	}

	err := fn(sm)
	if err != nil {
		// Atomic rollback on any error
		if isActive {
			var restored map[string]any
			if json.Unmarshal(beforeBytes, &restored) == nil {
				gs.UserData = restored
			}
		} else {
			gs.UserData = origUD
		}
		return err
	}

	// Post-mutation invariant normalization & recalculation.
	// On full_max slots, preserve editor-edited class_level, memory_book_node_list,
	// EquipmentList, and amulet_list levels so deliberate downgrades are not overwritten
	// back to max caps by normalizeImportedSaveForModeLocked.
	var editorSnap *fullMaxDowngradeSnapshot
	if normalizeSlotMode(sm.Mode) == "full_max" {
		editorSnap = captureFullMaxDowngradeFields(gs.UserData)
	}
	gs.UserData = gs.normalizeImportedSaveForModeLocked(gs.UserData, sm.Mode)
	if editorSnap != nil {
		editorSnap.restore(gs.UserData)
	}
	gs.enforceInfiniteCapsLocked()
	gs.recalcAllOwnedCharsLocked()

	if saveUndo && len(beforeBytes) > 2 {
		_ = writeAtomic(filepath.Join(gs.slotDir(slotID), "undo_state.json"), beforeBytes)
	}

	if isActive {
		if err := gs.saveUserDataLocked(); err != nil {
			return err
		}
	} else {
		afterBytes, err := json.Marshal(gs.UserData)
		if err != nil {
			gs.UserData = origUD
			return err
		}
		if err := writeAtomic(filepath.Join(gs.slotDir(slotID), "save_state.json"), afterBytes); err != nil {
			gs.UserData = origUD
			return err
		}
		gs.refreshSlotMetaSummaryLocked(sm, gs.UserData)
		_ = gs.saveSlotsIndexLocked()
		gs.UserData = origUD
	}
	return nil
}

// --- Inspector Builder ---

func (gs *GameState) buildInspectorLocked(slotID, consoleLang string) (map[string]any, error) {
	if gs.Slots == nil {
		return nil, fmt.Errorf("slots not initialized")
	}
	if slotID == "" {
		slotID = gs.Slots.ActiveSlotID
	}
	sm := gs.findSlotMetaLocked(slotID)
	if sm == nil {
		return nil, &editorRuleError{HTTPStatus: 404, Code: "SLOT_NOT_FOUND", Message: "slot not found"}
	}

	var udRoot map[string]any
	if slotID == gs.Slots.ActiveSlotID {
		udRoot = gs.UserData
	} else {
		raw, err := os.ReadFile(filepath.Join(gs.slotDir(slotID), "save_state.json"))
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &udRoot); err != nil {
			return nil, err
		}
	}
	res, _ := udRoot["result"].(map[string]any)
	if res == nil {
		res = udRoot
	}

	tutDone, tutStage := gs.isTutorialDoneLocked(res)
	ud, _ := res["UserData"].(map[string]any)
	rank := toInt(ud["level"], 1)
	mr := toInt(ud["master_rank"], 0)
	if rank < 100 {
		mr = 0
	}
	nodeID := strField(ud, "worldMapNodeId")
	activePass, _ := ud["activeLegendPass"].(bool)
	mp, mc := gs.computeMainProgressLocked(res)

	towerFloor := 0
	if tqr, ok := res["TowerQuestRecord"].(map[string]any); ok && tqr != nil {
		towerFloor = toInt(tqr["HighestFloor"], 0)
	}

	// Count quest types (official MasterQuestType: 2=Sub, 3=Invasion, 4=SP, 6=Tower, 8=Event)
	subCnt, spCnt, evCnt := 0, 0, 0
	if uqs, ok := res["UserQuestList"].([]any); ok {
		for _, it := range uqs {
			if m, ok2 := it.(map[string]any); ok2 && toInt(m["TotalClearCount"], 0) > 0 {
				switch toInt(m["MasterQuestType"], 0) {
				case questTypeSub:
					subCnt++
				case questTypeSP:
					spCnt++
				case questTypeEvent:
					evCnt++
				}
			}
		}
	}

	// Engaged set & max TrainingBoard per character
	engagedSet := map[string]bool{}
	if arr, ok := res["engaged_character_id_list"].([]any); ok {
		for _, it := range arr {
			if s, ok2 := it.(string); ok2 && s != "" {
				engagedSet[s] = true
			}
		}
	}
	boardMaxByChar := map[string]int{}
	if arr, ok := res["TrainingNode"].([]any); ok {
		for _, it := range arr {
			if m, ok2 := it.(map[string]any); ok2 && toInt(m["Level"], 0) > 0 {
				cid := strField(m, "MasterCharacterId")
				bt := toInt(m["BoardType"], 1)
				if bt > boardMaxByChar[cid] {
					boardMaxByChar[cid] = bt
				}
			}
		}
	}

	// Owned characters summary
	ownedChars := []map[string]any{}
	mainCnt, suppCnt := 0, 0
	if cl, ok := res["CharacterList"].(map[string]any); ok && cl != nil {
		collect := func(key string, isSupp bool) int {
			arr, _ := cl[key].([]any)
			for _, it := range arr {
				ch, ok2 := it.(map[string]any)
				if !ok2 {
					continue
				}
				cid := strField(ch, "master_character_id")
				if cid == "" {
					continue
				}
				ownedChars = append(ownedChars, map[string]any{
					"id":           cid,
					"is_support":   isSupp,
					"level":        toInt(ch["level"], 1),
					"break_limit":  toInt(ch["break_limit"], 1),
					"favorability": toInt(ch["favorability_level"], 1),
					"class_level":  toInt(ch["class_level"], 0),
					"board_max":    boardMaxByChar[cid],
					"engaged":      engagedSet[cid],
				})
			}
			return len(arr)
		}
		mainCnt = collect("mainCharacterList", false)
		suppCnt = collect("supportCharacterList", true)
	}

	// Item counts & currencies
	equipCnt, amuletCnt := 0, 0
	freeStone, gold := 0, 0
	itemAmounts := map[string]int{}
	if il, ok := res["ItemList"].(map[string]any); ok && il != nil {
		if a, ok2 := il["EquipmentList"].([]any); ok2 {
			equipCnt = len(a)
		}
		if a, ok2 := il["amulet_list"].([]any); ok2 {
			amuletCnt = len(a)
		}
		if a, ok2 := il["AllItemList"].([]any); ok2 {
			for _, it := range a {
				if m, ok3 := it.(map[string]any); ok3 {
					iid := strField(m, "master_item_id")
					amt := toInt(m["amount"], 0)
					if iid != "" && amt > 0 {
						itemAmounts[iid] = amt
					}
					if iid == "Item_Stone_Free" {
						freeStone = amt
					} else if iid == "Item_Currency_Gold" {
						gold = amt
					}
				}
			}
		}
	}

	storyCnt := 0
	if a, ok := res["UserCharacterStoryList"].([]any); ok {
		storyCnt = len(a)
	}

	// Memory Book average level
	mbAvg := 0
	if mb, ok := res["memory_book"].(map[string]any); ok && mb != nil {
		if arr, ok2 := mb["memory_book_node_list"].([]any); ok2 && len(arr) > 0 {
			sum := 0
			for _, it := range arr {
				if m, ok3 := it.(map[string]any); ok3 {
					sum += toInt(m["level"], 0)
				}
			}
			mbAvg = sum / len(arr)
		}
	}

	// Oracle Liberator / Legend Mastery
	lmGroups, tenmeiMax, mmLv := 0, 0, 0
	if lm, ok := res["legend_mastery_list"].(map[string]any); ok && lm != nil {
		if arr, ok2 := lm["legend_enhance_info_list"].([]any); ok2 {
			for _, it := range arr {
				if m, ok3 := it.(map[string]any); ok3 {
					if g := toInt(m["legend_mastery_group_id"], 0); g > lmGroups {
						lmGroups = g
					}
				}
			}
		}
		if arr, ok2 := lm["tenmei_enhance_info_list"].([]any); ok2 {
			for _, it := range arr {
				if m, ok3 := it.(map[string]any); ok3 {
					if lv := toInt(m["tenmei_mastery_level"], 0); lv > tenmeiMax {
						tenmeiMax = lv
					}
				}
			}
		}
		if me, ok2 := lm["master_enhance_info"].(map[string]any); ok2 && me != nil {
			mmLv = toInt(me["master_mastery_level"], 0)
		}
	}

	totalChars := 439
	if gs.EditorCat != nil && len(gs.EditorCat.Chars) > 0 {
		totalChars = len(gs.EditorCat.Chars)
	}
	_, undoErr := os.Stat(filepath.Join(gs.slotDir(slotID), "undo_state.json"))
	canUndo := (undoErr == nil)

	return map[string]any{
		"slot_id":              slotID,
		"slot_name":            sm.Name,
		"slot_mode":            sm.Mode,
		"economy_mode":         normalizeEconomyMode(sm.EconomyMode, sm.Mode),
		"can_undo":             canUndo,
		"tutorial_done":        tutDone,
		"tutorial_stage":       tutStage,
		"player_rank":          rank,
		"master_rank":          mr,
		"char_level_cap":       rank + mr,
		"main_part":            mp,
		"main_chapter":         mc,
		"world_map_node_id":    nodeID,
		"tower_highest_floor":  towerFloor,
		"active_legend_pass":   activePass,
		"counts": map[string]any{
			"main_chars":            mainCnt,
			"supp_chars":            suppCnt,
			"total_chars":           totalChars,
			"equipments":            equipCnt,
			"amulets":               amuletCnt,
			"stories":               storyCnt,
			"sub_quests":            subCnt,
			"sp_quests":             spCnt,
			"event_quests":          evCnt,
			"memory_book_lv_avg":    mbAvg,
			"legend_mastery_groups": lmGroups,
			"tenmei_max_lv":         tenmeiMax,
			"master_mastery_lv":     mmLv,
		},
		"currencies": map[string]any{
			"free_stone": freeStone,
			"gold":       gold,
		},
		"unlocks":      gs.computeUnlocksLocked(res, consoleLang),
		"owned_chars":  ownedChars,
		"item_amounts": itemAmounts,
	}, nil
}

// --- Mutation Request Dispatcher ---

type saveMutateRequest struct {
	SlotID            string         `json:"slot_id"`
	Op                string         `json:"op"`
	AutoUnlockPrereqs bool           `json:"auto_unlock_prereqs"`
	Params            map[string]any `json:"params"`
}

func optIntParam(m map[string]any, key string) *int {
	if m == nil {
		return nil
	}
	v, exists := m[key]
	if !exists || v == nil {
		return nil
	}
	n := toInt(v, 0)
	return &n
}

func optBoolParam(m map[string]any, key string) *bool {
	if m == nil {
		return nil
	}
	v, exists := m[key]
	if !exists || v == nil {
		return nil
	}
	b := boolFromAny(v, false)
	return &b
}

func (gs *GameState) executeSaveMutateLocked(req saveMutateRequest, consoleLang string) error {
	p := req.Params
	if p == nil {
		p = map[string]any{}
	}
	res := gs.resultMapLocked()

	// Invariant 1: Tutorial guard (Stage < 100 blocks all mutations except complete_tutorial)
	tutDone, _ := gs.isTutorialDoneLocked(res)
	if !tutDone && req.Op != "complete_tutorial" {
		return &editorRuleError{
			HTTPStatus: http.StatusConflict,
			Code:       "TUTORIAL_ACTIVE",
			Message:    "prologue tutorial is active; complete tutorial first before editing save progress",
		}
	}

	switch req.Op {
	case "complete_tutorial":
		gs.applyTutorialSkipLocked()
		return nil

	case "set_account_progress":
		// 1. Main story first (may unlock Part 2 or features)
		mpPtr := optIntParam(p, "main_part")
		mcPtr := optIntParam(p, "main_chapter")
		if mpPtr != nil || mcPtr != nil {
			curP, curC := gs.computeMainProgressLocked(res)
			tp := curP
			tc := curC
			if mpPtr != nil {
				tp = *mpPtr
			}
			if mcPtr != nil {
				tc = *mcPtr
			}
			gs.setMainStoryProgressLocked(tp, tc)
		}
		// 2. Player Rank
		rkPtr := optIntParam(p, "player_rank")
		if rkPtr != nil {
			gs.setPlayerRankLocked(*rkPtr)
		}
		// 3. Master Rank (requires Player Rank == 100)
		mrPtr := optIntParam(p, "master_rank")
		if mrPtr != nil {
			targetMR := *mrPtr
			if targetMR > 0 {
				if err := gs.checkGateLocked("master_rank", req.AutoUnlockPrereqs, consoleLang); err != nil {
					return err
				}
			}
			if err := gs.setMasterRankLocked(targetMR); err != nil {
				return err
			}
		}
		return nil

	case "set_content_clears":
		tpl, err := gs.loadFullMaxTemplateLocked()
		if err != nil {
			return err
		}
		subMode := strField(p, "sub_quests")     // "", "none", "all"
		spMode := strField(p, "sp_quests")       // "", "none", "all"
		evMode := strField(p, "event_quests")    // "", "none", "all"
		towerPtr := optIntParam(p, "tower_floor") // nil or 0..100

		if subMode == "all" {
			if err := gs.checkGateLocked("sub_quest", req.AutoUnlockPrereqs, consoleLang); err != nil {
				return err
			}
		}
		if spMode == "all" {
			if err := gs.checkGateLocked("sp_quest", req.AutoUnlockPrereqs, consoleLang); err != nil {
				return err
			}
		}
		if towerPtr != nil && *towerPtr > 0 {
			if err := gs.checkGateLocked("tower", req.AutoUnlockPrereqs, consoleLang); err != nil {
				return err
			}
		}

		replaceQuestType := func(qtype int, fillAll bool) {
			cur, _ := res["UserQuestList"].([]any)
			kept := make([]any, 0, len(cur))
			for _, it := range cur {
				if m, ok := it.(map[string]any); ok && toInt(m["MasterQuestType"], 0) == qtype {
					continue
				}
				kept = append(kept, it)
			}
			if fillAll {
				if tq, ok := tpl["UserQuestList"].([]any); ok {
					for _, it := range tq {
						if m, ok2 := it.(map[string]any); ok2 && toInt(m["MasterQuestType"], 0) == qtype {
							kept = append(kept, deepCloneAny(m))
						}
					}
				}
			}
			res["UserQuestList"] = kept
		}

		if subMode == "none" {
			replaceQuestType(questTypeSub, false)
			syncQuestRewardsForClearedQuests(res, tpl, map[int]bool{questTypeSub: true})
		} else if subMode == "all" {
			replaceQuestType(questTypeSub, true)
			syncQuestRewardsForClearedQuests(res, tpl, map[int]bool{questTypeSub: true})
		}
		if spMode == "none" {
			replaceQuestType(questTypeSP, false)
		} else if spMode == "all" {
			replaceQuestType(questTypeSP, true)
		}
		if evMode == "none" {
			replaceQuestType(questTypeEvent, false)
			syncQuestRewardsForClearedQuests(res, tpl, map[int]bool{questTypeEvent: true})
			res["event_info_list"] = []any{}
		} else if evMode == "all" {
			replaceQuestType(questTypeEvent, true)
			syncQuestRewardsForClearedQuests(res, tpl, map[int]bool{questTypeEvent: true})
			if te, ok := tpl["event_info_list"].([]any); ok {
				res["event_info_list"] = deepCloneAny(te)
			}
		}
		if towerPtr != nil {
			fl := *towerPtr
			if fl < 0 {
				fl = 0
			}
			if fl > 100 {
				fl = 100
			}
			res["TowerQuestRecord"] = map[string]any{
				"HighestFloor":        fl,
				"CurrentQuestGroupId": "TOWER_D",
				"CurrentClearedFloor": 0,
				"CurrentUpdatedAt":    0,
			}
			// Sync MasterQuestType == 6 (Tower: TOWER_A..D_001..080) up to fl
			cur, _ := res["UserQuestList"].([]any)
			kept := make([]any, 0, len(cur))
			for _, it := range cur {
				if m, ok := it.(map[string]any); ok && toInt(m["MasterQuestType"], 0) == questTypeTower {
					continue
				}
				kept = append(kept, it)
			}
			if fl > 0 {
				if tq, ok := tpl["UserQuestList"].([]any); ok {
					for _, it := range tq {
						if m, ok2 := it.(map[string]any); ok2 && toInt(m["MasterQuestType"], 0) == questTypeTower {
							qfl := towerQuestFloor(strField(m, "MasterQuestId"))
							if qfl > 0 && qfl <= fl {
								kept = append(kept, deepCloneAny(m))
							}
						}
					}
				}
			}
			res["UserQuestList"] = kept
		}
		return nil

	case "grant_resources":
		if fsPtr := optIntParam(p, "free_stone"); fsPtr != nil {
			v := *fsPtr
			if v < 0 {
				v = 0
			}
			if v > 9999999 {
				v = 9999999
			}
			gs.setItemAmountLocked("Item_Stone_Free", v)
			res["freeStoneBalance"] = v
		}
		if gPtr := optIntParam(p, "gold"); gPtr != nil {
			v := *gPtr
			if v < 0 {
				v = 0
			}
			if v > 999999999 {
				v = 999999999
			}
			gs.setItemAmountLocked("Item_Currency_Gold", v)
		}
		// Curated official supply packs derived from EditorCat.Items
		if rawPacks, ok := p["supply_packs"].([]any); ok && gs.EditorCat != nil {
			for _, rp := range rawPacks {
				pk, _ := rp.(string)
				switch pk {
				case "tickets":
					for _, it := range gs.EditorCat.Items {
						if it.Group == "ticket" && (strings.HasPrefix(it.ID, "Item_Ticket_Gacha_") || strings.HasPrefix(it.ID, "Item_SelectTicket_")) {
							gs.setItemAmountLocked(it.ID, gs.itemAmountLocked(it.ID)+10)
						}
					}
				case "enhance":
					for _, it := range gs.EditorCat.Items {
						if it.Group == "enhance" {
							gs.setItemAmountLocked(it.ID, gs.itemAmountLocked(it.ID)+500)
						}
					}
				case "board_book":
					for _, it := range gs.EditorCat.Items {
						if it.Group == "board_book" {
							gs.setItemAmountLocked(it.ID, gs.itemAmountLocked(it.ID)+500)
						}
					}
				case "enchant":
					for _, it := range gs.EditorCat.Items {
						if it.Group == "enchant" {
							gs.setItemAmountLocked(it.ID, gs.itemAmountLocked(it.ID)+100)
						}
					}
				case "favor_engage":
					for _, it := range gs.EditorCat.Items {
						if it.Group == "favor_engage" {
							gs.setItemAmountLocked(it.ID, gs.itemAmountLocked(it.ID)+200)
						}
					}
				case "dice":
					for _, it := range gs.EditorCat.Items {
						if strings.HasPrefix(it.ID, "Item_Dice_") {
							gs.setItemAmountLocked(it.ID, gs.itemAmountLocked(it.ID)+100)
						}
					}
				case "fragments":
					// Grant +100 fragments for all currently owned characters
					if cl, ok2 := res["CharacterList"].(map[string]any); ok2 {
						for _, k := range []string{"mainCharacterList", "supportCharacterList"} {
							if arr, ok3 := cl[k].([]any); ok3 {
								for _, ci := range arr {
									if ch, ok4 := ci.(map[string]any); ok4 {
										if fid, _ := gs.fragmentForDuplicateCharLocked(strField(ch, "master_character_id")); fid != "" {
											gs.setItemAmountLocked(fid, gs.itemAmountLocked(fid)+100)
										}
									}
								}
							}
						}
					}
				}
			}
		}
		// Explicit item list (strictly validated against EditorCat.itemByID)
		if rawItems, ok := p["items"].([]any); ok {
			for _, ri := range rawItems {
				im, ok2 := ri.(map[string]any)
				if !ok2 {
					continue
				}
				iid := strField(im, "id", "item_id", "master_item_id")
				if iid == "" || iid == "Item_Stone_Paid" {
					return &editorRuleError{HTTPStatus: 400, Code: "INVALID_ITEM_ID", Message: "invalid or protected item id: " + iid}
				}
				var itemDef *EditorItem
				if gs.EditorCat != nil {
					itemDef = gs.EditorCat.itemByID[iid]
				}
				if itemDef == nil {
					return &editorRuleError{HTTPStatus: 400, Code: "INVALID_ITEM_ID", Message: "unknown official item id: " + iid}
				}
				amt := toInt(im["amount"], 0)
				mode := strField(im, "mode")
				target := amt
				if mode == "add" {
					target = gs.itemAmountLocked(iid) + amt
				}
				if target < 0 {
					target = 0
				}
				if itemDef.Max > 0 && target > itemDef.Max {
					target = itemDef.Max
				}
				gs.setItemAmountLocked(iid, target)
				if iid == "Item_Stone_Free" {
					res["freeStoneBalance"] = target
				}
			}
		}
		return nil

	case "batch_characters":
		// 1. Optional acquisition: "all", "ssr", "sr", "r", "by_version"
		acquire := strField(p, "acquire")
		maxVer := strField(p, "max_version")
		if acquire != "" && gs.EditorCat != nil {
			for _, ec := range gs.EditorCat.Chars {
				match := false
				switch acquire {
				case "all":
					match = true
				case "ssr":
					match = ec.Rarity >= 4
				case "sr":
					match = ec.Rarity == 3
				case "r":
					match = ec.Rarity <= 2
				case "by_version":
					match = maxVer != "" && versionLE(ec.Ver, maxVer)
				}
				if match {
					ch, _, added := gs.acquireCharIfMissingLocked(ec.ID)
					if added && ch != nil {
						ch["is_new"] = false
					}
				}
			}
		}

		// 2. Check unlock gates for gated batch upgrades
		tbPtr := optIntParam(p, "training_board")
		clsPtr := optIntParam(p, "class_level")
		lvPtr := optIntParam(p, "level")
		blPtr := optIntParam(p, "break_limit")
		favPtr := optIntParam(p, "favorability")
		engPtr := optBoolParam(p, "engage")

		if tbPtr != nil && *tbPtr > 0 {
			if err := gs.checkGateLocked("main_board", req.AutoUnlockPrereqs, consoleLang); err != nil {
				return err
			}
			// Support board unlocks at 1-12; if unlocked or auto-unlock, apply to supports too
			if err := gs.checkGateLocked("support_board", req.AutoUnlockPrereqs, consoleLang); err != nil {
				return err
			}
		}
		if clsPtr != nil && *clsPtr > 0 {
			if err := gs.checkGateLocked("class_up", req.AutoUnlockPrereqs, consoleLang); err != nil {
				return err
			}
		}

		// 3. Apply stats to all owned characters
		affectedIDs := map[string]bool{}
		if cl, ok := res["CharacterList"].(map[string]any); ok && cl != nil {
			for _, spec := range []struct {
				key    string
				isSupp bool
			}{
				{"mainCharacterList", false},
				{"supportCharacterList", true},
			} {
				arr, _ := cl[spec.key].([]any)
				for _, it := range arr {
					ch, ok2 := it.(map[string]any)
					if !ok2 {
						continue
					}
					cid := strField(ch, "master_character_id")
					affectedIDs[cid] = true
					gs.applyCharStatsFieldsLocked(ch, spec.isSupp, lvPtr, blPtr, favPtr, clsPtr)
					if engPtr != nil {
						_ = gs.setCharEngageLocked(cid, *engPtr)
					}
				}
			}
		}
		if tbPtr != nil && len(affectedIDs) > 0 {
			if err := gs.setCharTrainingBoardsForSetLocked(affectedIDs, *tbPtr); err != nil {
				return err
			}
		}
		return nil

	case "edit_character":
		cid := strField(p, "character_id", "id")
		if cid == "" {
			return &editorRuleError{HTTPStatus: 400, Code: "INVALID_CHARACTER_ID", Message: "character_id required"}
		}
		if gs.EditorCat != nil && gs.EditorCat.charByID[cid] == nil {
			return &editorRuleError{HTTPStatus: 400, Code: "INVALID_CHARACTER_ID", Message: "unknown official character: " + cid}
		}
		_, isSupp, _ := gs.charCatalogEntryLocked(cid)
		tbPtr := optIntParam(p, "training_board")
		clsPtr := optIntParam(p, "class_level")
		if tbPtr != nil && *tbPtr > 0 {
			gate := "main_board"
			if isSupp {
				gate = "support_board"
			}
			if err := gs.checkGateLocked(gate, req.AutoUnlockPrereqs, consoleLang); err != nil {
				return err
			}
		}
		if clsPtr != nil && *clsPtr > 0 {
			if err := gs.checkGateLocked("class_up", req.AutoUnlockPrereqs, consoleLang); err != nil {
				return err
			}
		}

		ch, isSupp, added := gs.acquireCharIfMissingLocked(cid)
		if ch == nil {
			return &editorRuleError{HTTPStatus: 400, Code: "INVALID_CHARACTER_ID", Message: "failed to acquire character: " + cid}
		}
		if added {
			ch["is_new"] = false
		}
		gs.applyCharStatsFieldsLocked(
			ch, isSupp,
			optIntParam(p, "level"),
			optIntParam(p, "break_limit"),
			optIntParam(p, "favorability"),
			clsPtr,
		)
		if tbPtr != nil {
			if err := gs.setCharTrainingBoardsForSetLocked(map[string]bool{cid: true}, *tbPtr); err != nil {
				return err
			}
		}
		if engPtr := optBoolParam(p, "engage"); engPtr != nil {
			if *engPtr {
				// Enforce 244 official engageable list strictly on single-char edit
				if gs.Era != nil && gs.Era.EngageVersions != nil {
					if _, ok := gs.Era.EngageVersions[cid]; !ok {
						return &editorRuleError{HTTPStatus: 400, Code: "NOT_ENGAGEABLE", Message: "character does not have an official engage in JP 5.1.0"}
					}
				}
			}
			_ = gs.setCharEngageLocked(cid, *engPtr)
		}
		return nil

	case "set_account_systems":
		tpl, err := gs.loadFullMaxTemplateLocked()
		if err != nil {
			return err
		}

		mbLvPtr := optIntParam(p, "memory_book_level")
		lmGrpPtr := optIntParam(p, "legend_mastery_groups")
		tmLvPtr := optIntParam(p, "tenmei_level")
		mmLvPtr := optIntParam(p, "master_mastery_level")
		eqMode := strField(p, "equipments") // "", "all_lv1", "all_max"
		amMode := strField(p, "amulets")    // "", "all_lv1", "all_max"
		passPtr := optBoolParam(p, "active_legend_pass")

		if mbLvPtr != nil && *mbLvPtr > 0 {
			if err := gs.checkGateLocked("memory_book", req.AutoUnlockPrereqs, consoleLang); err != nil {
				return err
			}
		}
		if (lmGrpPtr != nil && *lmGrpPtr > 0) || (tmLvPtr != nil && *tmLvPtr > 0) || (mmLvPtr != nil && *mmLvPtr > 0) {
			if err := gs.checkGateLocked("legend_mastery", req.AutoUnlockPrereqs, consoleLang); err != nil {
				return err
			}
		}

		// 1. Memory Book
		if mbLvPtr != nil {
			lv := *mbLvPtr
			if lv < 0 {
				lv = 0
			}
			if lv > 10 {
				lv = 10
			}
			if lv == 0 {
				res["memory_book"] = map[string]any{
					"memory_book_page_list": []any{},
					"memory_book_node_list": []any{},
				}
			} else if tmb, ok := tpl["memory_book"].(map[string]any); ok {
				nodesOut := []any{}
				if tn, ok2 := tmb["memory_book_node_list"].([]any); ok2 {
					for _, it := range tn {
						if m, ok3 := it.(map[string]any); ok3 {
							c := deepCloneAny(m).(map[string]any)
							maxLv := toInt(c["level"], 10)
							if lv < maxLv {
								c["level"] = lv
							}
							nodesOut = append(nodesOut, c)
						}
					}
				}
				pagesOut := []any{}
				if lv >= 10 {
					if tp, ok2 := tmb["memory_book_page_list"].([]any); ok2 {
						pagesOut = deepCloneAny(tp).([]any)
					}
				}
				res["memory_book"] = map[string]any{
					"memory_book_page_list": pagesOut,
					"memory_book_node_list": nodesOut,
				}
			}
		}

		// 2. Equipments & Amulets
		il, _ := res["ItemList"].(map[string]any)
		if il == nil {
			il = map[string]any{"EquipmentList": []any{}, "amulet_list": []any{}, "AllItemList": []any{}}
			res["ItemList"] = il
		}
		til, _ := tpl["ItemList"].(map[string]any)
		if (eqMode == "all_lv1" || eqMode == "all_max") && til != nil {
			if teq, ok := til["EquipmentList"].([]any); ok {
				// EquipmentList uses PascalCase keys (Id, MasterEquipmentId, CurrentLevel, MaxLevel, CurrentExp, OwnerCharacterCategory, OwnerCharacterId)
				ownedLinks := map[string]map[string]any{}
				if curEq, ok2 := il["EquipmentList"].([]any); ok2 {
					for _, it := range curEq {
						if m, ok3 := it.(map[string]any); ok3 {
							if strField(m, "OwnerCharacterId") != "" {
								ownedLinks[strField(m, "MasterEquipmentId")] = m
							}
						}
					}
				}
				out := make([]any, 0, len(teq))
				for _, it := range teq {
					m, ok2 := it.(map[string]any)
					if !ok2 {
						continue
					}
					c := deepCloneAny(m).(map[string]any)
					if eqMode == "all_lv1" {
						maxExp50 := toInt(c["MaxExp"], 46230)
						c["CurrentLevel"] = 1
						c["MaxLevel"] = 10
						c["CurrentExp"] = 0
						c["MaxExp"] = gs.equipExpAtLevelLocked(false, maxExp50, 10)
						c["break_limit"] = 1
					}
					if prev := ownedLinks[strField(c, "MasterEquipmentId")]; prev != nil {
						c["OwnerCharacterCategory"] = prev["OwnerCharacterCategory"]
						c["OwnerCharacterId"] = prev["OwnerCharacterId"]
						c["Id"] = prev["Id"]
					}
					out = append(out, c)
				}
				il["EquipmentList"] = out
			}
		}
		if (amMode == "all_lv1" || amMode == "all_max") && til != nil {
			if tam, ok := til["amulet_list"].([]any); ok {
				// Preserve currently equipped amulet links by master_amulet_id (snake_case)
				ownedAmLinks := map[string]map[string]any{}
				if curAm, ok2 := il["amulet_list"].([]any); ok2 {
					for _, it := range curAm {
						if m, ok3 := it.(map[string]any); ok3 {
							if strField(m, "owner_character_id") != "" {
								ownedAmLinks[strField(m, "master_amulet_id")] = m
							}
						}
					}
				}
				out := make([]any, 0, len(tam))
				for _, it := range tam {
					m, ok2 := it.(map[string]any)
					if !ok2 {
						continue
					}
					c := deepCloneAny(m).(map[string]any)
					if amMode == "all_lv1" {
						maxExp50 := toInt(c["max_exp"], 46230)
						c["current_level"] = 1
						c["max_level"] = 10
						c["current_exp"] = 0
						c["max_exp"] = gs.equipExpAtLevelLocked(true, maxExp50, 10)
						c["break_limit"] = 1
					}
					if prev := ownedAmLinks[strField(c, "master_amulet_id")]; prev != nil {
						c["owner_character_category"] = prev["owner_character_category"]
						c["owner_character_id"] = prev["owner_character_id"]
						c["id"] = prev["id"]
					}
					out = append(out, c)
				}
				il["amulet_list"] = out
			}
		}

		// 3. Oracle Liberator / Legend Mastery (strictly excluding Group 3 Node 40 bad placeholder!)
		lm, _ := res["legend_mastery_list"].(map[string]any)
		if lm == nil {
			lm = map[string]any{
				"legend_enhance_info_list": []any{},
				"master_enhance_info":      nil,
				"tenmei_enhance_info_list": []any{},
			}
			res["legend_mastery_list"] = lm
		}
		tlm, _ := tpl["legend_mastery_list"].(map[string]any)
		if lmGrpPtr != nil {
			gMax := *lmGrpPtr
			if gMax < 0 {
				gMax = 0
			}
			if gMax > 3 {
				gMax = 3
			}
			out := []any{}
			if gMax > 0 && tlm != nil {
				if arr, ok := tlm["legend_enhance_info_list"].([]any); ok {
					for _, it := range arr {
						m, ok2 := it.(map[string]any)
						if !ok2 {
							continue
						}
						g := toInt(m["legend_mastery_group_id"], 0)
						n := toInt(m["legend_mastery_node_id"], 0)
						if g == 3 && n == 40 {
							continue // hard safety exclusion
						}
						if g >= 1 && g <= gMax {
							out = append(out, deepCloneAny(m))
						}
					}
				}
			}
			lm["legend_enhance_info_list"] = out
		}
		if tmLvPtr != nil {
			tlv := *tmLvPtr
			if tlv < 0 {
				tlv = 0
			}
			if tlv > 120 {
				tlv = 120
			}
			out := []any{}
			if tlv > 0 {
				for g := 1; g <= 6; g++ {
					out = append(out, map[string]any{
						"tenmei_mastery_group_id": g,
						"tenmei_mastery_level":    tlv,
					})
				}
			}
			lm["tenmei_enhance_info_list"] = out
		}
		if mmLvPtr != nil {
			mlv := *mmLvPtr
			if mlv < 0 {
				mlv = 0
			}
			if mlv > 40 {
				mlv = 40
			}
			if mlv == 0 {
				lm["master_enhance_info"] = nil
			} else {
				lm["master_enhance_info"] = map[string]any{"master_mastery_level": mlv}
			}
		}

		// 4. Legend Pass & Shop Services
		if passPtr != nil {
			if ud, ok := res["UserData"].(map[string]any); ok && ud != nil {
				ud["activeLegendPass"] = *passPtr
			}
			if *passPtr {
				if sv, ok := tpl["shop_service_available_list"].([]any); ok {
					res["shop_service_available_list"] = deepCloneAny(sv)
				}
			} else {
				res["shop_service_available_list"] = []any{}
			}
		}
		return nil

	default:
		return &editorRuleError{HTTPStatus: 400, Code: "UNKNOWN_OP", Message: "unknown save editor op: " + req.Op}
	}
}

// --- HTTP Handler for /console/api/save/{inspector,catalog,mutate,undo} ---

func writeEditorError(w http.ResponseWriter, err error) {
	if re, ok := err.(*editorRuleError); ok {
		status := re.HTTPStatus
		if status <= 0 {
			status = 400
		}
		writeJSON(w, status, map[string]any{
			"ok":          false,
			"error":       re.Message,
			"code":        re.Code,
			"feature":     re.Feature,
			"req_part":    re.ReqPart,
			"req_chapter": re.ReqChapter,
			"req_rank":    re.ReqRank,
			"label":       re.Label,
		})
		return
	}
	writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
}

func (gs *GameState) handleSaveEditorAPI(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/console/api/save/catalog":
		b, err := gs.CoreFS.ReadFile("seed", "editor_catalog.json")
		if err != nil {
			writeJSON(w, 404, map[string]any{"error": "editor catalog unavailable"})
			return
		}
		writeRawJSON(w, 200, b)

	case "/console/api/save/inspector":
		slotID := r.URL.Query().Get("slot_id")
		gs.mu.RLock()
		cl := gs.resolvedConsoleLangLocked(r.Header.Get("Accept-Language"))
		insp, err := gs.buildInspectorLocked(slotID, cl)
		gs.mu.RUnlock()
		if err != nil {
			writeEditorError(w, err)
			return
		}
		writeJSON(w, 200, insp)

	case "/console/api/save/mutate":
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"error": "method not allowed"})
			return
		}
		var req saveMutateRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		gs.mu.Lock()
		cl := gs.resolvedConsoleLangLocked(r.Header.Get("Accept-Language"))
		slotID := req.SlotID
		if slotID == "" && gs.Slots != nil {
			slotID = gs.Slots.ActiveSlotID
		}
		err := gs.withSlotStateLocked(slotID, true, func(sm *SaveSlotMeta) error {
			return gs.executeSaveMutateLocked(req, cl)
		})
		if err != nil {
			gs.mu.Unlock()
			writeEditorError(w, err)
			return
		}
		insp, err2 := gs.buildInspectorLocked(slotID, cl)
		slotsList := gs.listSlotsLocked()
		gs.mu.Unlock()
		if err2 != nil {
			writeEditorError(w, err2)
			return
		}
		writeJSON(w, 200, map[string]any{
			"ok":        true,
			"inspector": insp,
			"slots":     slotsList,
		})

	case "/console/api/save/undo":
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"error": "method not allowed"})
			return
		}
		body := readJSONBody(r)
		slotID := strField(body, "slot_id", "id")
		gs.mu.Lock()
		cl := gs.resolvedConsoleLangLocked(r.Header.Get("Accept-Language"))
		if slotID == "" && gs.Slots != nil {
			slotID = gs.Slots.ActiveSlotID
		}
		sm := gs.findSlotMetaLocked(slotID)
		if sm == nil {
			gs.mu.Unlock()
			writeJSON(w, 404, map[string]any{"ok": false, "error": "slot not found"})
			return
		}
		undoPath := filepath.Join(gs.slotDir(slotID), "undo_state.json")
		raw, err := os.ReadFile(undoPath)
		if err != nil || len(raw) < 2 {
			gs.mu.Unlock()
			writeJSON(w, 404, map[string]any{"ok": false, "code": "NO_UNDO", "error": "no undo snapshot available"})
			return
		}
		var restored map[string]any
		if err := json.Unmarshal(raw, &restored); err != nil {
			gs.mu.Unlock()
			writeJSON(w, 500, map[string]any{"ok": false, "error": "corrupted undo snapshot"})
			return
		}
		norm := gs.normalizeImportedSaveForModeLocked(restored, sm.Mode)
		b, _ := json.Marshal(norm)
		_ = writeAtomic(filepath.Join(gs.slotDir(slotID), "save_state.json"), b)
		_ = os.Remove(undoPath)
		if sm.PrefsEpoch <= 0 {
			sm.PrefsEpoch = 1
		}
		sm.PrefsEpoch++
		if slotID == gs.Slots.ActiveSlotID {
			gs.UserData = norm
			gs.enforceInfiniteCapsLocked()
			_ = gs.saveUserDataLocked()
		} else {
			gs.refreshSlotMetaSummaryLocked(sm, norm)
			_ = gs.saveSlotsIndexLocked()
		}
		insp, _ := gs.buildInspectorLocked(slotID, cl)
		slotsList := gs.listSlotsLocked()
		gs.mu.Unlock()
		writeJSON(w, 200, map[string]any{
			"ok":        true,
			"inspector": insp,
			"slots":     slotsList,
		})

	default:
		http.NotFound(w, r)
	}
}
