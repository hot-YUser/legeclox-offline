package offlinecore

import (
	"fmt"
	"math/rand"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// --- 1. Multi-language auto-localized protagonist name ---

func defaultNameForLang(lang string) string {
	if normalizeLang(lang) == "en" {
		return "Captain"
	}
	return "隊長"
}

func isDefaultPlayerName(name string) bool {
	switch strings.TrimSpace(name) {
	case "", "マスター", "隊長", "Captain":
		return true
	default:
		return false
	}
}

func (gs *GameState) resolvedPlayerNameLocked() string {
	res := gs.resultMapReadLocked()
	if res == nil {
		return defaultNameForLang(gs.Cfg.Language)
	}
	ud, _ := res["UserData"].(map[string]any)
	cur := strField(ud, "name")
	custom, _ := res["offline_custom_player_name"].(bool)
	if !custom && isDefaultPlayerName(cur) {
		return defaultNameForLang(gs.Cfg.Language)
	}
	if cur == "" {
		return defaultNameForLang(gs.Cfg.Language)
	}
	return cur
}

func (gs *GameState) syncDefaultPlayerNameLocked() {
	res := gs.resultMapLocked()
	ud, ok := res["UserData"].(map[string]any)
	if !ok || ud == nil {
		return
	}
	custom, _ := res["offline_custom_player_name"].(bool)
	if !custom && isDefaultPlayerName(strField(ud, "name")) {
		ud["name"] = defaultNameForLang(gs.Cfg.Language)
	}
}

// --- 2. Era Catalog & In-Game Guild Quest Ex (Rounds 1-57) + Active Event Switcher (125 Events) ---

type EraSchedule struct {
	ScheduleID     int               `json:"schedule_id"`
	RoundNo        int               `json:"round_no"`
	Version        string            `json:"version"`
	Start          string            `json:"start"`
	End            string            `json:"end"`
	ChallengeMaxLv int               `json:"challenge_max_lv"`
	Quests         map[string]string `json:"quests"`
	EraCharCount   int               `json:"era_char_count"`
	EraEquipCount  int               `json:"era_equip_count"`
	EraAmuletCount int               `json:"era_amulet_count"`
	EraRules       EraRules          `json:"era_rules"`
}

type EraEvent struct {
	EventID string `json:"event_id"`
	Pattern int    `json:"pattern"`
	Version string `json:"version"`
	Start   string `json:"start"`
	End     string `json:"end"`
	NameJa  string `json:"name_ja"`
	NameTW  string `json:"name_zh_tw"`
	NameEN  string `json:"name_en"`
	LogoID  string `json:"logo_id"`
	ShopID  string `json:"shop_id"`
}

type EraCatalog struct {
	GuildExSchedules  []EraSchedule     `json:"guild_ex_schedules"`
	CharacterVersions map[string]string `json:"character_versions"`
	EquipmentVersions map[string]string `json:"equipment_versions"`
	AmuletVersions    map[string]string `json:"amulet_versions"`
	EngageVersions    map[string]string `json:"engage_versions"`
	SkillCosts        map[string]int    `json:"skill_costs"`
	Events            []EraEvent        `json:"events"`
}

func parseSemverTuple(v string) [3]int {
	parts := strings.Split(strings.TrimSpace(v), ".")
	var out [3]int
	for i := 0; i < len(parts) && i < 3; i++ {
		if n, err := strconv.Atoi(parts[i]); err == nil {
			out[i] = n
		}
	}
	return out
}

func versionLE(a, b string) bool {
	va, vb := parseSemverTuple(a), parseSemverTuple(b)
	for i := 0; i < 3; i++ {
		if va[i] != vb[i] {
			return va[i] < vb[i]
		}
	}
	return true
}

func (gs *GameState) guildExStateMapLocked() map[string]any {
	res := gs.resultMapLocked()
	gx, _ := res["offline_guild_ex_state"].(map[string]any)
	if gx == nil {
		gx = map[string]any{
			"schedule_id": 60,   // default latest Round 57 (v4.24.0)
			"force_type":  1,    // 1=Zenith, 2=Origin, 3=Nadir
			"era_lock":    true, // default ON per user decision
			"scores":      map[string]any{},
		}
		res["offline_guild_ex_state"] = gx
	}
	if _, ok := gx["scores"].(map[string]any); !ok {
		gx["scores"] = map[string]any{}
	}
	return gx
}

func (gs *GameState) guildExStateMapReadLocked() map[string]any {
	res := gs.resultMapReadLocked()
	if res == nil {
		return nil
	}
	gx, _ := res["offline_guild_ex_state"].(map[string]any)
	return gx
}

func (gs *GameState) activeGuildExScheduleLocked() int {
	gx := gs.guildExStateMapReadLocked()
	if gx == nil {
		return 60
	}
	sid := toInt(gx["schedule_id"], 60)
	if sid < 1 || sid > 60 {
		sid = 60
	}
	return sid
}

func (gs *GameState) activeGuildExForceLocked() int {
	gx := gs.guildExStateMapReadLocked()
	if gx == nil {
		return 1
	}
	ft := toInt(gx["force_type"], 1)
	if ft < 1 || ft > 3 {
		ft = 1
	}
	return ft
}

func (gs *GameState) isGuildExEraLockLocked() bool {
	gx := gs.guildExStateMapReadLocked()
	if gx == nil {
		return true
	}
	if v, ok := gx["era_lock"].(bool); ok {
		return v
	}
	return true
}

func (gs *GameState) findEraScheduleLocked(sid int) *EraSchedule {
	if gs.Era == nil {
		return nil
	}
	for i := range gs.Era.GuildExSchedules {
		if gs.Era.GuildExSchedules[i].ScheduleID == sid {
			return &gs.Era.GuildExSchedules[i]
		}
	}
	if len(gs.Era.GuildExSchedules) > 0 {
		return &gs.Era.GuildExSchedules[len(gs.Era.GuildExSchedules)-1]
	}
	return nil
}

func (gs *GameState) eraAllowedListsLocked(ver string) (chars, equips, amulets []string) {
	chars, equips, amulets = []string{}, []string{}, []string{}
	if gs.Era == nil || ver == "" {
		return
	}
	for cid, cv := range gs.Era.CharacterVersions {
		if versionLE(cv, ver) {
			chars = append(chars, cid)
		}
	}
	for eid, ev := range gs.Era.EquipmentVersions {
		if versionLE(ev, ver) {
			equips = append(equips, eid)
		}
	}
	for aid, av := range gs.Era.AmuletVersions {
		if versionLE(av, ver) {
			amulets = append(amulets, aid)
		}
	}
	sort.Strings(chars)
	sort.Strings(equips)
	sort.Strings(amulets)
	return
}

func (gs *GameState) guildExScoresForScheduleLocked(sid int) map[int]int {
	out := map[int]int{1: 0, 2: 0, 3: 0}
	gx := gs.guildExStateMapReadLocked()
	if gx == nil {
		return out
	}
	scores, _ := gx["scores"].(map[string]any)
	if sEntry, ok := scores[strconv.Itoa(sid)].(map[string]any); ok {
		out[1] = toInt(sEntry["1"], 0)
		out[2] = toInt(sEntry["2"], 0)
		out[3] = toInt(sEntry["3"], 0)
	}
	return out
}

func (gs *GameState) guildExTotalScoreLocked(sid int) int {
	sc := gs.guildExScoresForScheduleLocked(sid)
	return sc[1] + sc[2] + sc[3]
}

func (gs *GameState) recordGuildExDamageLocked(sid, forceType, dmg int) (beforeScore, currentScore int) {
	if sid < 1 || sid > 60 {
		sid = gs.activeGuildExScheduleLocked()
	}
	if forceType < 1 || forceType > 3 {
		forceType = gs.activeGuildExForceLocked()
	}
	gx := gs.guildExStateMapLocked()
	scores, _ := gx["scores"].(map[string]any)
	key := strconv.Itoa(sid)
	sEntry, _ := scores[key].(map[string]any)
	if sEntry == nil {
		sEntry = map[string]any{"1": 0, "2": 0, "3": 0}
		scores[key] = sEntry
	}
	fk := strconv.Itoa(forceType)
	beforeScore = toInt(sEntry[fk], 0)
	currentScore = beforeScore
	if dmg > beforeScore {
		currentScore = dmg
		sEntry[fk] = dmg
	}
	return
}

func (gs *GameState) buildGuildQuestExDataLocked() map[string]any {
	sid := gs.activeGuildExScheduleLocked()
	sc := gs.guildExScoresForScheduleLocked(sid)
	total := sc[1] + sc[2] + sc[3]
	return map[string]any{
		"rank":  1,
		"score": total,
		"members_score_list": []any{
			map[string]any{
				"player_account_id": 100001,
				"symbol_score_list": []any{
					map[string]any{"id": 1, "best_score": sc[1]},
					map[string]any{"id": 2, "best_score": sc[2]},
					map[string]any{"id": 3, "best_score": sc[3]},
				},
			},
		},
	}
}

// validateGuildExEraLocked verifies main/support characters, attached equipment, and attached amulets
// obey the selected schedule's Version cap when era_lock is enabled.
func (gs *GameState) validateGuildExEraLocked(mainIDs, suppIDs []string) (bool, string) {
	if !gs.isGuildExEraLockLocked() || gs.Era == nil {
		return true, ""
	}
	sched := gs.findEraScheduleLocked(gs.activeGuildExScheduleLocked())
	if sched == nil || sched.Version == "" {
		return true, ""
	}
	ver := sched.Version
	charSet := map[string]bool{}
	for _, cid := range append(append([]string{}, mainIDs...), suppIDs...) {
		if cid == "" {
			continue
		}
		charSet[cid] = true
		if cv, ok := gs.Era.CharacterVersions[cid]; ok && !versionLE(cv, ver) {
			return false, fmt.Sprintf("character %s (v%s) exceeds Guild Ex #%d cap v%s", cid, cv, sched.RoundNo, ver)
		}
	}
	res := gs.resultMapLocked()
	if il, ok := res["ItemList"].(map[string]any); ok {
		if arr, ok := il["EquipmentList"].([]any); ok {
			for _, it := range arr {
				if em, ok := it.(map[string]any); ok {
					owner, _ := em["OwnerCharacterId"].(string)
					if owner != "" && charSet[owner] {
						mid, _ := em["MasterEquipmentId"].(string)
						if ev, ok := gs.Era.EquipmentVersions[mid]; ok && !versionLE(ev, ver) {
							return false, fmt.Sprintf("equipment %s (v%s) exceeds Guild Ex #%d cap v%s", mid, ev, sched.RoundNo, ver)
						}
					}
				}
			}
		}
		if arr, ok := il["amulet_list"].([]any); ok {
			for _, it := range arr {
				if am, ok := it.(map[string]any); ok {
					owner, _ := am["owner_character_id"].(string)
					if owner != "" && charSet[owner] {
						mid, _ := am["master_amulet_id"].(string)
						if av, ok := gs.Era.AmuletVersions[mid]; ok && !versionLE(av, ver) {
							return false, fmt.Sprintf("amulet %s (v%s) exceeds Guild Ex #%d cap v%s", mid, av, sched.RoundNo, ver)
						}
					}
				}
			}
		}
	}
	return true, ""
}

func (gs *GameState) activeEventIDLocked() string {
	res := gs.resultMapReadLocked()
	if res == nil {
		return "Eve_Story_115"
	}
	if s, ok := res["offline_active_event_id"].(string); ok && s != "" {
		return s
	}
	return "Eve_Story_115"
}

// handleOfflineInGameAPI serves /offline/guild_ex/* and /offline/event/* for hook_common/ingame_ui.c & il2cpp_hooks.c.
func (gs *GameState) handleOfflineInGameAPI(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		writeCommonHeaders(w)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	p := r.URL.Path
	if strings.HasPrefix(p, "/offline/gacha/") {
		gs.handleOfflineGachaAPI(w, r)
		return
	}

	switch p {
	case "/offline/slot/active":
		gs.mu.RLock()
		slotID := "slot_1"
		epoch := 1
		mode := gs.Cfg.SaveMode
		if gs.Slots != nil && gs.Slots.ActiveSlotID != "" {
			slotID = gs.Slots.ActiveSlotID
			if sm := gs.findSlotMetaLocked(slotID); sm != nil {
				if sm.PrefsEpoch > 0 {
					epoch = sm.PrefsEpoch
				}
				if sm.Mode != "" {
					mode = sm.Mode
				}
			}
		}
		raw, _ := marshalJSONLocked(map[string]any{
			"slot_id":     slotID,
			"prefs_epoch": epoch,
			"mode":        mode,
			"gacha_gen":   gs.GachaGen,
		})
		gs.mu.RUnlock()
		writeRawJSON(w, 200, raw)
		return

	case "/offline/guild_ex/state":
		gs.mu.Lock()
		sid := gs.activeGuildExScheduleLocked()
		ft := gs.activeGuildExForceLocked()
		eraLock := gs.isGuildExEraLockLocked()
		sched := gs.findEraScheduleLocked(sid)
		ver := "4.24.0"
		rnd := 57
		var eraCaps *EraRules
		if sched != nil {
			ver = sched.Version
			rnd = sched.RoundNo
			rc := sched.EraRules
			eraCaps = &rc
		}
		chars, equips, amulets := gs.eraAllowedListsLocked(ver)
		engages := gs.eraAllowedEngagesLocked(ver)
		var schedOut []map[string]any
		if gs.Era != nil {
			schedOut = make([]map[string]any, 0, len(gs.Era.GuildExSchedules))
			for _, s := range gs.Era.GuildExSchedules {
				schedOut = append(schedOut, map[string]any{
					"schedule_id":      s.ScheduleID,
					"round_no":         s.RoundNo,
					"version":          s.Version,
					"start":            s.Start,
					"end":              s.End,
					"era_char_count":   s.EraCharCount,
					"era_equip_count":  s.EraEquipCount,
					"era_amulet_count": s.EraAmuletCount,
					"max_char_level":   s.EraRules.MaxCharLevel,
					"best_total":       gs.guildExTotalScoreLocked(s.ScheduleID),
				})
			}
		}
		scores := gs.guildExScoresForScheduleLocked(sid)
		lang := gs.langKey(gs.Cfg.Language)
		gs.mu.Unlock()

		writeJSON(w, 200, map[string]any{
			"schedule_id":     sid,
			"round_no":        rnd,
			"force_type":      ft,
			"era_lock":        eraLock,
			"version":         ver,
			"lang":            lang,
			"scores":          map[string]int{"1": scores[1], "2": scores[2], "3": scores[3]},
			"best_total":      scores[1] + scores[2] + scores[3],
			"era_caps":        eraCaps,
			"allowed_chars":   chars,
			"allowed_equips":  equips,
			"allowed_amulets": amulets,
			"allowed_engages": engages,
			"schedules":       schedOut,
		})

	case "/offline/guild_ex/select":
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"error": "method not allowed"})
			return
		}
		body := readJSONBody(r)
		gs.mu.Lock()
		gx := gs.guildExStateMapLocked()
		if v, ok := body["schedule_id"]; ok {
			sid := toInt(v, 60)
			if sid >= 1 && sid <= 60 {
				gx["schedule_id"] = sid
			}
		}
		if v, ok := body["force_type"]; ok {
			ft := toInt(v, 1)
			if ft >= 1 && ft <= 3 {
				gx["force_type"] = ft
			}
		}
		if v, ok := body["era_lock"].(bool); ok {
			gx["era_lock"] = v
		}
		_ = gs.saveUserDataLocked()
		sid := gs.activeGuildExScheduleLocked()
		ft := gs.activeGuildExForceLocked()
		eraLock := gs.isGuildExEraLockLocked()
		sched := gs.findEraScheduleLocked(sid)
		ver := "4.24.0"
		rnd := 57
		var eraCaps *EraRules
		if sched != nil {
			ver = sched.Version
			rnd = sched.RoundNo
			rc := sched.EraRules
			eraCaps = &rc
		}
		chars, equips, amulets := gs.eraAllowedListsLocked(ver)
		engages := gs.eraAllowedEngagesLocked(ver)
		scores := gs.guildExScoresForScheduleLocked(sid)
		raw, _ := marshalJSONLocked(map[string]any{
			"ok":              true,
			"schedule_id":     sid,
			"round_no":        rnd,
			"force_type":      ft,
			"era_lock":        eraLock,
			"version":         ver,
			"scores":          map[string]int{"1": scores[1], "2": scores[2], "3": scores[3]},
			"best_total":      scores[1] + scores[2] + scores[3],
			"era_caps":        eraCaps,
			"allowed_chars":   chars,
			"allowed_equips":  equips,
			"allowed_amulets": amulets,
			"allowed_engages": engages,
		})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)

	case "/offline/guild_ex/era_projection":
		reqSid := 0
		if qs := strings.TrimSpace(r.URL.Query().Get("schedule_id")); qs != "" {
			if n, err := strconv.Atoi(qs); err == nil && n >= 1 && n <= 60 {
				reqSid = n
			}
		}
		gs.mu.RLock()
		proj := gs.buildGuildExEraProjectionLocked(reqSid)
		raw, _ := marshalJSONLocked(proj)
		gs.mu.RUnlock()
		writeRawJSON(w, 200, raw)

	case "/offline/event/state":
		gs.mu.RLock()
		active := gs.activeEventIDLocked()
		lang := gs.langKey(gs.Cfg.Language)
		evList := []map[string]any{}
		if gs.Era != nil {
			evList = make([]map[string]any, 0, len(gs.Era.Events))
			for _, e := range gs.Era.Events {
				nm := e.NameJa
				if lang == "zh-TW" && e.NameTW != "" {
					nm = e.NameTW
				} else if lang == "en" && e.NameEN != "" {
					nm = e.NameEN
				}
				evList = append(evList, map[string]any{
					"event_id": e.EventID,
					"pattern":  e.Pattern,
					"version":  e.Version,
					"start":    e.Start,
					"name":     nm,
					"logo_id":  e.LogoID,
				})
			}
		}
		raw, _ := marshalJSONLocked(map[string]any{
			"active_event_id": active,
			"lang":            lang,
			"events":          evList,
		})
		gs.mu.RUnlock()
		writeRawJSON(w, 200, raw)

	case "/offline/event/select":
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"error": "method not allowed"})
			return
		}
		body := readJSONBody(r)
		eid := strings.TrimSpace(strField(body, "event_id", "eventId"))
		if eid == "" {
			eid = "Eve_Story_115"
		}
		gs.mu.Lock()
		res := gs.resultMapLocked()
		res["offline_active_event_id"] = eid
		_ = gs.saveUserDataLocked()
		raw, _ := marshalJSONLocked(map[string]any{"ok": true, "active_event_id": eid})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)

	default:
		http.NotFound(w, r)
	}
}

// --- 3. Abyssal Maze Complete 5-Endpoint State Machine ---

func (gs *GameState) abyssalPresetSlotsLocked(mazeID string) []any {
	res := gs.resultMapLocked()
	want := "17_" + mazeID
	if pl, ok := res["preset_list"].([]any); ok {
		for _, it := range pl {
			pm, ok := it.(map[string]any)
			if !ok {
				continue
			}
			slots, ok := pm["preset"].([]any)
			if !ok || len(slots) == 0 {
				continue
			}
			if first, ok := slots[0].(map[string]any); ok {
				mpid := strField(first, "master_preset_id")
				if mpid == want || strings.Contains(mpid, "AbyssalMaze") {
					return slots
				}
			}
		}
	}
	return nil
}

func (gs *GameState) abyssalMazeStateLocked(mazeID string) map[string]any {
	if mazeID == "" {
		mazeID = "AbyssalMaze_0012"
	}
	res := gs.resultMapLocked()
	am, _ := res["offline_abyssal_maze_state"].(map[string]any)
	if am == nil || am["master_abyssal_maze_id"] != mazeID {
		am = map[string]any{
			"master_abyssal_maze_id": mazeID,
			"now_position":           1,
			"selected_preset":        false,
			"preset_master_id":       "17_" + mazeID,
			"selected_door_id":       0,
			"selected_effect_id":     0,
			"highest_position":       1,
			"doors":                  []any{},
			"effects":                []any{},
			"cleared":                []any{},
			"gained":                 []any{},
			"chars":                  []any{},
		}
		res["offline_abyssal_maze_state"] = am
	}
	// Normalize legacy saves where selected_preset was stored as a string instead of bool
	if _, isBool := am["selected_preset"].(bool); !isBool {
		hasSlots := len(gs.abyssalPresetSlotsLocked(mazeID)) > 0
		am["selected_preset"] = hasSlots
		if !hasSlots {
			am["selected_door_id"] = 0
			am["selected_effect_id"] = 0
		}
	}
	if doors, _ := am["doors"].([]any); len(doors) == 0 {
		am["doors"], am["effects"] = gs.generateAbyssalDoorsLocked(toInt(am["now_position"], 1))
	}
	return am
}

// generateAbyssalDoorsLocked derives valid Master BattleCategoryId, QuestId, and BuffEffect entries for a given floor.
func (gs *GameState) generateAbyssalDoorsLocked(pos int) (doors []any, effects []any) {
	cat, _ := gs.Catalog["abyssal_maze"].(map[string]any)
	if cat == nil {
		// Safe non-empty fallback using known JP 5.1.0 Season 12 IDs
		doors = []any{
			map[string]any{"door_id": 1, "master_battle_category_id": "BattleCategory_1", "master_quest_id": "AbyssalMaze_quest01"},
			map[string]any{"door_id": 2, "master_battle_category_id": "BattleCategory_2", "master_quest_id": "AbyssalMaze_quest02"},
			map[string]any{"door_id": 3, "master_battle_category_id": "BattleCategory_3", "master_quest_id": "AbyssalMaze_quest03"},
		}
		effects = []any{
			map[string]any{"effect_id": 1, "abyssal_maze_selectable_door_id": 1, "master_buff_effect_category_group_id": "BuffEffectGroup_normal_0001", "master_buff_effect_skill_id": "BuffEffectSkillId_1", "value": 0},
			map[string]any{"effect_id": 2, "abyssal_maze_selectable_door_id": 2, "master_buff_effect_category_group_id": "BuffEffectGroup_normal_0002", "master_buff_effect_skill_id": "BuffEffectSkillId_2", "value": 0},
			map[string]any{"effect_id": 3, "abyssal_maze_selectable_door_id": 3, "master_buff_effect_category_group_id": "BuffEffectGroup_normal_0001", "master_buff_effect_skill_id": "BuffEffectSkillId_3", "value": 0},
		}
		return
	}

	// Pick layer slot_group_id matching current floor pos
	slotGrpID := ""
	if layers, ok := cat["layers"].([]any); ok {
		for _, it := range layers {
			lm, _ := it.(map[string]any)
			st, ed := toInt(lm["start"], 1), toInt(lm["end"], 1)
			if pos >= st && pos <= ed {
				slotGrpID, _ = lm["slot_group_id"].(string)
				break
			}
		}
		if slotGrpID == "" && len(layers) > 0 {
			lm, _ := layers[(pos-1)%len(layers)].(map[string]any)
			slotGrpID, _ = lm["slot_group_id"].(string)
		}
	}

	slotsMap, _ := cat["slots"].(map[string]any)
	gsetsMap, _ := cat["group_sets"].(map[string]any)
	cgrpsMap, _ := cat["category_groups"].(map[string]any)
	qByGrp, _ := cat["quests_by_group"].(map[string]any)
	bSlots, _ := cat["buff_slots"].(map[string]any)
	bByGrp, _ := cat["buffs_by_group"].(map[string]any)

	var cands []map[string]any
	numDoors := 3
	if slList, ok := slotsMap[slotGrpID].([]any); ok && len(slList) > 0 {
		sm, _ := slList[0].(map[string]any)
		numDoors = toInt(sm["slots"], 3)
		if numDoors < 1 {
			numDoors = 1
		}
		if numDoors > 3 {
			numDoors = 3
		}
		gsid, _ := sm["group_set_id"].(string)
		if gids, ok := gsetsMap[gsid].([]any); ok {
			for _, g := range gids {
				if gidStr, ok := g.(string); ok {
					if arr, ok := cgrpsMap[gidStr].([]any); ok {
						for _, ci := range arr {
							if cm, ok := ci.(map[string]any); ok {
								cands = append(cands, cm)
							}
						}
					}
				}
			}
		}
	}
	if len(cands) == 0 {
		for _, arrAny := range cgrpsMap {
			if arr, ok := arrAny.([]any); ok {
				for _, ci := range arr {
					if cm, ok := ci.(map[string]any); ok {
						cands = append(cands, cm)
						if len(cands) >= 6 {
							break
						}
					}
				}
			}
			if len(cands) >= 6 {
				break
			}
		}
	}

	doors = make([]any, 0, numDoors)
	effects = make([]any, 0, numDoors*3)
	effID := 1
	for i := 0; i < numDoors && len(cands) > 0; i++ {
		cm := cands[(pos+i)%len(cands)]
		bcatID, _ := cm["battle_category_id"].(string)
		qgrp, _ := cm["quest_group_id"].(string)
		bsgrp, _ := cm["buff_slot_group_id"].(string)

		qid := "AbyssalMaze_quest01"
		if ql, ok := qByGrp[qgrp].([]any); ok && len(ql) > 0 {
			if s, ok := ql[(pos+i)%len(ql)].(string); ok && s != "" {
				qid = s
			}
		}
		doorID := i + 1
		doors = append(doors, map[string]any{
			"door_id":                   doorID,
			"master_battle_category_id": bcatID,
			"master_quest_id":           qid,
		})

		// Pick up to 3 BuffEffect entries for this door
		var bGrps []string
		if arr, ok := bSlots[bsgrp].([]any); ok {
			for _, v := range arr {
				if s, ok := v.(string); ok && s != "" {
					bGrps = append(bGrps, s)
				}
			}
		}
		if len(bGrps) == 0 {
			bGrps = []string{"BuffEffectGroup_normal_0001"}
		}
		addedForDoor := 0
		for _, bg := range bGrps {
			if skills, ok := bByGrp[bg].([]any); ok {
				for j := 0; j < len(skills) && addedForDoor < 3; j++ {
					sk, _ := skills[(pos+i+j)%len(skills)].(string)
					if sk == "" {
						continue
					}
					effects = append(effects, map[string]any{
						"effect_id":                            effID,
						"abyssal_maze_selectable_door_id":      doorID,
						"master_buff_effect_category_group_id": bg,
						"master_buff_effect_skill_id":          sk,
						"value":                                0,
					})
					effID++
					addedForDoor++
				}
			}
			if addedForDoor >= 3 {
				break
			}
		}
	}
	return
}

func abyssalMazeSummaryObj(am map[string]any) map[string]any {
	selPreset, _ := am["selected_preset"].(bool)
	return map[string]any{
		"master_abyssal_maze_id": am["master_abyssal_maze_id"],
		"now_position":           toInt(am["now_position"], 1),
		"selected_preset":        selPreset,
		"selected_door_id":       toInt(am["selected_door_id"], 0),
		"selected_effect_id":     toInt(am["selected_effect_id"], 0),
		"highest_position":       toInt(am["highest_position"], 1),
	}
}

func findSelectedDoorObj(am map[string]any) any {
	selID := toInt(am["selected_door_id"], 0)
	if selID <= 0 {
		return nil
	}
	if arr, ok := am["doors"].([]any); ok {
		for _, it := range arr {
			if m, ok := it.(map[string]any); ok && toInt(m["door_id"], 0) == selID {
				return m
			}
		}
	}
	return nil
}

func findSelectedEffectObj(am map[string]any) any {
	selID := toInt(am["selected_effect_id"], 0)
	if selID <= 0 {
		return nil
	}
	if arr, ok := am["effects"].([]any); ok {
		for _, it := range arr {
			if m, ok := it.(map[string]any); ok && toInt(m["effect_id"], 0) == selID {
				return m
			}
		}
	}
	return nil
}

func (gs *GameState) handleAbyssalMaze(w http.ResponseWriter, r *http.Request, p string) {
	body := readJSONBody(r)
	mazeID := strField(body, "master_abyssal_maze_id", "master_season_id", "abyssalMazeId")
	if mazeID == "" {
		mazeID = "AbyssalMaze_0012"
	}

	gs.mu.Lock()
	am := gs.abyssalMazeStateLocked(mazeID)

	switch p {
	case "abyssal_maze/select_preset":
		if pid := strField(body, "preset_master_id", "master_preset_id"); pid != "" {
			am["preset_master_id"] = pid
		} else if strField(am, "preset_master_id") == "" {
			am["preset_master_id"] = "17_" + mazeID
		}
		am["selected_preset"] = true
		// Seed challenge_character_list with full HP for all party characters in the selected Abyssal Maze preset
		if slots := gs.abyssalPresetSlotsLocked(mazeID); len(slots) > 0 {
			seen := map[string]bool{}
			chars := make([]any, 0, len(slots)*2)
			for _, it := range slots {
				sm, ok := it.(map[string]any)
				if !ok {
					continue
				}
				if mc := strField(sm, "master_main_character_id"); mc != "" && !seen[mc] {
					seen[mc] = true
					chars = append(chars, map[string]any{"is_main": true, "master_character_id": mc, "remaining_hp_ratio": 1.0})
				}
				if sc := strField(sm, "master_support_character_id"); sc != "" && !seen[sc] {
					seen[sc] = true
					chars = append(chars, map[string]any{"is_main": false, "master_character_id": sc, "remaining_hp_ratio": 1.0})
				}
			}
			am["chars"] = chars
		}
		_ = gs.saveUserDataLocked()
		obj := abyssalMazeSummaryObj(am)
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"abyssal_maze": obj,
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "abyssal_maze/select_door":
		doorID := intField(body, 1, "door_id")
		if pid := strField(body, "preset_master_id"); pid != "" {
			am["preset_master_id"] = pid
		}
		am["selected_preset"] = true
		am["selected_door_id"] = doorID
		am["selected_effect_id"] = 0
		_ = gs.saveUserDataLocked()
		obj := abyssalMazeSummaryObj(am)
		selDoor := findSelectedDoorObj(am)
		// Filter effects belonging to the selected door
		doorEffs := []any{}
		if arr, ok := am["effects"].([]any); ok {
			for _, it := range arr {
				if m, ok := it.(map[string]any); ok && toInt(m["abyssal_maze_selectable_door_id"], 0) == doorID {
					doorEffs = append(doorEffs, m)
				}
			}
		}
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"abyssal_maze":                        obj,
			"abyssal_maze_selected_door":          selDoor,
			"abyssal_maze_selectable_effect_list": doorEffs,
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "abyssal_maze/select_effect":
		effID := intField(body, 1, "effect_id")
		am["selected_effect_id"] = effID
		selDoor := findSelectedDoorObj(am)
		selEff := findSelectedEffectObj(am)
		curPos := toInt(am["now_position"], 1)
		var gainedObj any
		if em, ok := selEff.(map[string]any); ok {
			gained := map[string]any{
				"master_abyssal_maze_id":               mazeID,
				"gained_position":                      curPos,
				"effect_skill_level":                   1,
				"master_buff_effect_category_group_id": em["master_buff_effect_category_group_id"],
				"master_buff_effect_skill_id":          em["master_buff_effect_skill_id"],
				"value":                                toInt(em["value"], 0),
			}
			gainedObj = gained
			gList, _ := am["gained"].([]any)
			dup := false
			for _, g := range gList {
				if gm, ok := g.(map[string]any); ok &&
					toInt(gm["gained_position"], 0) == curPos &&
					gm["master_buff_effect_skill_id"] == gained["master_buff_effect_skill_id"] {
					dup = true
					break
				}
			}
			if !dup {
				am["gained"] = append(gList, gained)
			}
		}
		// Official IL2CPP flow (AbyssalMazeMainPageBehaviour.OnUpdateQuestSelectState):
		// For battle doors (master_quest_id != ""), select_effect runs BEFORE battle ->
		// keep now_position, selected_door_id, selected_effect_id, and doors intact until battle/win!
		// Only non-battle doors (Heal/Upgrade with empty master_quest_id) advance immediately here.
		questID := ""
		if dm, ok := selDoor.(map[string]any); ok {
			questID = strField(dm, "master_quest_id")
		}
		if questID == "" {
			nextPos := curPos + 1
			am["now_position"] = nextPos
			if nextPos > toInt(am["highest_position"], 1) {
				am["highest_position"] = nextPos
			}
			am["selected_door_id"] = 0
			am["selected_effect_id"] = 0
			am["doors"], am["effects"] = gs.generateAbyssalDoorsLocked(nextPos)
		}
		_ = gs.saveUserDataLocked()

		obj := abyssalMazeSummaryObj(am)
		chars, _ := am["chars"].([]any)
		if chars == nil {
			chars = []any{}
		}
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"abyssal_maze":                          obj,
			"abyssal_maze_selected_effect":          selEff,
			"abyssal_maze_gained_effect":            gainedObj,
			"abyssal_maze_challenge_character_list": chars,
			"before_levelup_abyssal_maze_gained_effect": nil,
			"leveluped_abyssal_maze_gained_effect":      nil,
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "abyssal_maze/reset":
		am["now_position"] = 1
		am["selected_preset"] = false
		am["selected_door_id"] = 0
		am["selected_effect_id"] = 0
		am["cleared"] = []any{}
		am["gained"] = []any{}
		am["chars"] = []any{}
		am["doors"], am["effects"] = gs.generateAbyssalDoorsLocked(1)
		_ = gs.saveUserDataLocked()
		obj := abyssalMazeSummaryObj(am)
		doors, _ := am["doors"].([]any)
		effs, _ := am["effects"].([]any)
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"abyssal_maze":                        obj,
			"abyssal_maze_selected_door":          nil,
			"abyssal_maze_selected_effect":        nil,
			"abyssal_maze_selectable_door_list":   doors,
			"abyssal_maze_selectable_effect_list": effs,
			"abyssal_maze_cleared_battle_list":    []any{},
			"abyssal_maze_gained_effect_list":     []any{},
			"challenge_character_list":            []any{},
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	default:
		// abyssal_maze/update
		changed := false
		if pid := strField(body, "preset_master_id"); pid != "" && strField(am, "preset_master_id") != pid {
			am["preset_master_id"] = pid
			changed = true
		}
		if changed {
			_ = gs.saveUserDataLocked()
		}
		obj := abyssalMazeSummaryObj(am)
		selDoor := findSelectedDoorObj(am)
		selEff := findSelectedEffectObj(am)
		doors, _ := am["doors"].([]any)
		effs, _ := am["effects"].([]any)
		cleared, _ := am["cleared"].([]any)
		gained, _ := am["gained"].([]any)
		chars, _ := am["chars"].([]any)
		if cleared == nil {
			cleared = []any{}
		}
		if gained == nil {
			gained = []any{}
		}
		if chars == nil {
			chars = []any{}
		}
		res := gs.resultMapLocked()
		presetSlots := []any{}
		if pl, ok := res["preset_list"].([]any); ok {
			selP := strField(body, "preset_master_id")
			if selP == "" {
				selP = strField(am, "preset_master_id")
			}
			for _, it := range pl {
				pm, ok := it.(map[string]any)
				if !ok {
					continue
				}
				slots, ok := pm["preset"].([]any)
				if !ok || len(slots) == 0 {
					continue
				}
				if first, ok := slots[0].(map[string]any); ok {
					if selP != "" && strField(first, "master_preset_id") == selP {
						presetSlots = slots
						break
					}
				}
			}
		}
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"abyssal_maze":                        obj,
			"abyssal_maze_selected_door":          selDoor,
			"abyssal_maze_selected_effect":        selEff,
			"abyssal_maze_selectable_door_list":   doors,
			"abyssal_maze_selectable_effect_list": effs,
			"abyssal_maze_cleared_battle_list":    cleared,
			"abyssal_maze_gained_effect_list":     gained,
			"challenge_character_list":            chars,
			"highest_position":                    toInt(am["highest_position"], 1),
			"preset":                              presetSlots,
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
	}
}

// --- 4. Slot Minigame (れじぇスロ！ Eve_Slot_001) ---

func (gs *GameState) handleSlot(w http.ResponseWriter, r *http.Request, p string) {
	gs.mu.Lock()
	res := gs.resultMapLocked()
	st, _ := res["offline_slot_state"].(map[string]any)
	if st == nil {
		st = map[string]any{
			"total_play_count":                     0,
			"is_bonus":                             false,
			"play_bonus_game_count":                0,
			"rest_bonus_game_count":                0,
			"last_design_id":                       0,
			"total_design_reward_item_format_list": []any{},
		}
		res["offline_slot_state"] = st
	}

	if strings.Contains(p, "get_data") {
		userOut := map[string]any{
			"total_play_count":                     toInt(st["total_play_count"], 0),
			"is_bonus":                             st["is_bonus"],
			"play_bonus_game_count":                toInt(st["play_bonus_game_count"], 0),
			"rest_bonus_game_count":                toInt(st["rest_bonus_game_count"], 0),
			"last_design_id":                       toInt(st["last_design_id"], 0),
			"total_design_reward_item_format_list": st["total_design_reward_item_format_list"],
		}
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"slot_user_data": userOut,
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return
	}

	// slot/play: weighted roll from Slot/SlotRateSetting.csv
	isBonus, _ := st["is_bonus"].(bool)
	restBonus := toInt(st["rest_bonus_game_count"], 0)
	playBonus := toInt(st["play_bonus_game_count"], 0)
	totalPlay := toInt(st["total_play_count"], 0) + 1

	designID := 2
	bonusTriggered := false
	if slotCat, ok := gs.Catalog["slot"].(map[string]any); ok {
		if rates, ok := slotCat["rates"].([]any); ok && len(rates) > 0 {
			rateKey := "normal_rate"
			if isBonus {
				rateKey = "bonus_rate"
			}
			totW := 0
			for _, rt := range rates {
				if rm, ok := rt.(map[string]any); ok {
					totW += toInt(rm[rateKey], 0)
				}
			}
			if totW > 0 {
				pick := rand.Intn(totW)
				acc := 0
				for _, rt := range rates {
					if rm, ok := rt.(map[string]any); ok {
						wgt := toInt(rm[rateKey], 0)
						if wgt <= 0 {
							continue
						}
						acc += wgt
						if pick < acc {
							designID = toInt(rm["design_id"], 2)
							bonusTriggered, _ = rm["bonus_design"].(bool)
							break
						}
					}
				}
			}
		}
	}

	addedBonus := 0
	if bonusTriggered {
		isBonus = true
		addedBonus = 5
		restBonus += addedBonus
	} else if isBonus {
		playBonus++
		restBonus--
		if restBonus <= 0 {
			isBonus = false
			restBonus = 0
		}
	}

	rewardItems := []any{}
	if designID > 0 {
		gs.addOrIncrementItemLocked("Item_Currency_Gold", 10000)
		rewardItems = append(rewardItems, map[string]any{
			"sheet_type": 1,
			"master_id":  "Item_Currency_Gold",
			"amount":     10000,
		})
	}
	st["total_play_count"] = totalPlay
	st["is_bonus"] = isBonus
	st["play_bonus_game_count"] = playBonus
	st["rest_bonus_game_count"] = restBonus
	st["last_design_id"] = designID
	_ = gs.saveUserDataLocked()

	userOut := map[string]any{
		"total_play_count":                     totalPlay,
		"is_bonus":                             isBonus,
		"play_bonus_game_count":                playBonus,
		"rest_bonus_game_count":                restBonus,
		"last_design_id":                       designID,
		"total_design_reward_item_format_list": rewardItems,
	}
	il, _ := res["ItemList"].(map[string]any)
	raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
		"slot_user_data": userOut,
		"slot_play_data": map[string]any{
			"design_id": designID,
			"bonus_result": map[string]any{
				"play_count":                     playBonus,
				"added_count":                    addedBonus,
				"design_reward_item_format_list": rewardItems,
			},
			"design_reward_item_format_list": rewardItems,
			"total_reward_item_format_list":  rewardItems,
			"items":                          il,
		},
	}})
	gs.mu.Unlock()

	writeRawJSON(w, 200, raw)
	gs.addLog(r.Method, "/v1/"+p, 200)
}

// --- 5. Authentic Fresh Start Tutorial Progression (/v1/tutorial/progress & /v1/tutorial/skip) ---

func (gs *GameState) grantTutorialSavePointLocked(spName string) {
	res := gs.resultMapLocked()
	claimed, _ := res["offline_tutorial_claimed"].(map[string]any)
	if claimed == nil {
		claimed = map[string]any{}
		res["offline_tutorial_claimed"] = claimed
	}
	if done, _ := claimed[spName].(bool); done {
		return
	}
	spMap, _ := gs.Catalog["tutorial_savepoints"].(map[string]any)
	entries, _ := spMap[spName].([]any)
	suppMap, _ := gs.Catalog["support_chars"].(map[string]any)

	for _, it := range entries {
		em, ok := it.(map[string]any)
		if !ok {
			continue
		}
		st := toInt(em["sheet_type"], 1)
		iid, _ := em["item_id"].(string)
		cnt := toInt(em["count"], 1)
		if iid == "" {
			continue
		}
		switch st {
		case 1: // Item (instantiate EquipmentList entries for Item_Equipment_* rewards)
			if strings.HasPrefix(iid, "Item_Equipment_") {
				gs.addEquipmentInstanceLocked(iid, cnt)
			} else {
				gs.addOrIncrementItemLocked(iid, cnt)
			}
		case 2: // Character (Main or Support)
			if ch, _ := gs.findCharLocked(iid, 0); ch == nil {
				if _, isSupp := suppMap[iid]; isSupp {
					gs.addSupportCharLocked(iid)
				} else {
					gs.addMainCharLocked(iid)
				}
			}
			if ch, isSupp := gs.findCharLocked(iid, 0); ch != nil {
				if lv := toInt(em["level"], 1); lv > toInt(ch["level"], 1) {
					ch["level"] = lv
					ch["exp"] = toInt(em["exp"], 0)
					gs.recalcCharStatusLocked(ch, isSupp)
				}
			}
		case 3: // Support character
			if ch, _ := gs.findCharLocked(iid, 0); ch == nil {
				gs.addSupportCharLocked(iid)
			}
		}
	}
	claimed[spName] = true
}

func (gs *GameState) handleTutorialProgress(w http.ResponseWriter, r *http.Request) {
	body := readJSONBody(r)
	stage := intField(body, 0, "tutorialProgressType", "tutorial_progress_type", "stage")

	gs.mu.Lock()
	tp := gs.advanceTutorialStageLocked(stage)
	_ = gs.saveUserDataLocked()
	pa := gs.buildPlayerAllAssetLocked()
	raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
		"TutorialProgress": tp,
		"player_all_asset": pa,
	}})
	gs.mu.Unlock()

	writeRawJSON(w, 200, raw)
	gs.addLog(r.Method, "/v1/tutorial/progress", 200)
}

// applyTutorialSkipLocked completes the prologue using official GroundRule.csv skip rewards (idempotent).
func (gs *GameState) applyTutorialSkipLocked() (map[string]any, map[string]any, []any) {
	res := gs.resultMapLocked()
	gs.grantTutorialSavePointLocked("SAVEPOINT_4")
	gs.grantTutorialSavePointLocked("SAVEPOINT_15")
	// Official Skip Tutorial clears Main Quest Chapters 1..3 (unlocks MyPage & all footer tabs per ReleaseContentsSetting.csv)
	skipQuests := []string{
		"Main_001_01_m",
		"Main_002_01_m",
		"Main_003_01_m",
		"Main_003_02_s",
		"Main_003_02_m",
	}
	clearedList := make([]any, 0, len(skipQuests))
	for _, sq := range skipQuests {
		gs.recordQuestClearLocked(sq, 1)
		clearedList = append(clearedList, map[string]any{
			"MasterQuestId":     sq,
			"MasterQuestType":   1,
			"TotalClearCount":   1,
			"DailyClearCount":   1,
			"DailySkipCount":    0,
			"DailyItemUseCount": 0,
		})
	}

	now := time.Now().Unix()
	tp := map[string]any{
		"Stage":           100,
		"TutorialEndTime": now,
	}
	res["TutorialProgress"] = tp
	ud, _ := res["UserData"].(map[string]any)
	if ud != nil {
		ud["tutorialStage"] = 100
		ud["tutorialCheck"] = true
		// Official GroundRule.csv: AfterSkipUserRank=3, AfterSkipUserExp=30
		if toInt(ud["level"], 1) < 3 {
			ud["level"] = 3
			ud["exp"] = 30
		}
		if curNode := strField(ud, "worldMapNodeId"); curNode == "" || curNode == "1" || curNode == "2" {
			ud["worldMapNodeId"] = "5"
		}
	}
	// Official GroundRule.csv: AfterSkipHeroLevel/JeanneLevel/MichaelLevel = 3 (Exp = 41)
	for _, cid := range []string{"Ch000100101", "Ch000200102", "Ch004900204"} {
		if ch, isSupp := gs.findCharLocked(cid, 0); ch != nil {
			if toInt(ch["level"], 1) < 3 {
				ch["level"] = 3
				ch["exp"] = 41
				gs.recalcCharStatusLocked(ch, isSupp)
			}
		}
	}
	// Official GroundRule.csv: AfterSkipAcquireItem = Reward_Tutorial_Skip_001 (idempotent once per save)
	skipClaimed, _ := res["offline_tutorial_skip_rewarded"].(bool)
	if !skipClaimed {
		gs.resolveRewardIDLocked("Reward_Tutorial_Skip_001", 1)
		res["offline_tutorial_skip_rewarded"] = true
	}
	// Mark tutorial-skipped Chapter 1-3 unlocks (WorldMap=50, CharaQuest=500, MainCh2=1, MyPage=100) read
	// so skipping tutorial does not emit stale unlock popups.
	gs.markContentsReleaseReadLocked(50, 500, 1, 100)
	gs.evaluateUnlockContentsLocked()
	gs.enforceInfiniteCapsLocked()
	return ud, tp, clearedList
}

func (gs *GameState) handleTutorialSkip(w http.ResponseWriter, r *http.Request) {
	gs.mu.Lock()
	ud, tp, clearedList := gs.applyTutorialSkipLocked()
	aren, _ := gs.findCharLocked("Ch000100101", 0)
	jeanne, _ := gs.findCharLocked("Ch000200102", 0)
	michael, _ := gs.findCharLocked("Ch004900204", 0)
	_ = gs.saveUserDataLocked()
	pa := gs.buildPlayerAllAssetLocked()
	// Official IL2CPP SkipTutorialApi.TemporaryResult: clearedQuest is TemporaryQuest[] (JSON array)!
	raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
		"userData":         ud,
		"TutorialProgress": tp,
		"aren":             aren,
		"jeanne":           jeanne,
		"michael":          michael,
		"clearedQuest":     clearedList,
		"player_all_asset": pa,
	}})
	gs.mu.Unlock()

	writeRawJSON(w, 200, raw)
	gs.addLog(r.Method, "/v1/tutorial/skip", 200)
}
