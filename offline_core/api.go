package offlinecore

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func writeCommonHeaders(w http.ResponseWriter) {
	now := time.Now().UTC()
	w.Header().Set("Date", now.Format(http.TimeFormat))
	w.Header().Set("x-server-timestamp", strconv.FormatInt(now.Unix(), 10))
	w.Header().Set("x-allowed-time-difference", "86400")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Headers", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
}

func marshalJSONLocked(payload any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(payload); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	b, _ := marshalJSONLocked(payload)
	writeRawJSON(w, status, b)
}

func writeRawJSON(w http.ResponseWriter, status int, raw []byte) {
	if dw, ok := w.(*delayedResponseWriter); ok {
		writeCommonHeaders(dw)
		dw.header.Set("Content-Type", "application/json; charset=utf-8")
		dw.header.Set("Content-Length", strconv.Itoa(len(raw)))
		dw.status = status
		dw.raw = raw
		dw.wroteHeader = true
		return
	}
	writeCommonHeaders(w)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(len(raw)))
	w.WriteHeader(status)
	_, _ = w.Write(raw)
}

// delayedResponseWriter buffers a single HTTP response so selective minimum RTT
// waiting executes strictly AFTER gs.mu is unlocked and BEFORE any header/body bytes
// hit the wire.
type delayedResponseWriter struct {
	w           http.ResponseWriter
	header      http.Header
	status      int
	raw         []byte
	buf         bytes.Buffer
	wroteHeader bool
	minRTT      time.Duration
}

func newDelayedResponseWriter(w http.ResponseWriter, minRTT time.Duration) *delayedResponseWriter {
	return &delayedResponseWriter{
		w:      w,
		header: make(http.Header),
		status: http.StatusOK,
		minRTT: minRTT,
	}
}

func (dw *delayedResponseWriter) Header() http.Header { return dw.header }

func (dw *delayedResponseWriter) WriteHeader(code int) {
	if dw.wroteHeader {
		return
	}
	dw.status = code
	dw.wroteHeader = true
}

func (dw *delayedResponseWriter) Write(p []byte) (int, error) {
	if !dw.wroteHeader {
		dw.wroteHeader = true
	}
	return dw.buf.Write(p)
}

func (dw *delayedResponseWriter) flush(r *http.Request, start time.Time) {
	if !waitMinRTT(r, start, dw.minRTT) {
		return
	}
	dst := dw.w.Header()
	for k, vals := range dw.header {
		dst[k] = vals
	}
	dw.w.WriteHeader(dw.status)
	if len(dw.raw) > 0 {
		_, _ = dw.w.Write(dw.raw)
	} else if dw.buf.Len() > 0 {
		_, _ = dw.w.Write(dw.buf.Bytes())
	}
}

func setResponseMinRTT(w http.ResponseWriter, d time.Duration) {
	if dw, ok := w.(*delayedResponseWriter); ok && d > dw.minRTT {
		dw.minRTT = d
	}
}

func waitMinRTT(r *http.Request, start time.Time, target time.Duration) bool {
	if target <= 0 {
		return true
	}
	rem := target - time.Since(start)
	if rem <= 0 {
		return true
	}
	t := time.NewTimer(rem)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-r.Context().Done():
		return false
	}
}

func (gs *GameState) isMinRTTMutationEndpoint(p string) bool {
	switch p {
	case "gacha/roll",
		"battle/win",
		"battle/fail",
		"quest/end",
		"quest/end_adv",
		"character/link",
		"character/link_support",
		"character/equip",
		"character/equip_equipment",
		"character/equip_amulet",
		"character/class_up",
		"class_up/level_up",
		"class_up/level_down",
		"character/engage",
		"character/enhance",
		"character/favorability",
		"character/enhance_bulk",
		"character/break_limit",
		"character/break_limit_bulk",
		"character/change_skill",
		"character/exchange_class_fragment",
		"character/receive_fragment",
		"baggage/enhanceEquipmentByItem",
		"baggage/enhance_equipment_bulk",
		"baggage/breakLimitEquipment",
		"baggage/enchantEquipmentStart",
		"baggage/enchantEquipmentFix",
		"baggage/enchant_equipment_start_bulk",
		"baggage/enhance_amulet_by_item",
		"baggage/enhance_amulet_bulk",
		"baggage/break_limit_amulet",
		"baggage/synthesis_amulet",
		"baggage/sell_equipment",
		"baggage/sell_amulet",
		"baggage/sell_item",
		"select_ticket/use",
		"training_board/upgrade_board",
		"master_rank/release_jewel",
		"memory_book/release_memory",
		"memory_book/release_memories",
		"legend_mastery/enhance_master",
		"legend_mastery/enhance_tenmei",
		"legend_mastery/enhance_legend",
		"tutorial/progress",
		"tutorial/skip",
		"board_game/roll",
		"slot/play",
		"abyssal_maze/reset",
		"abyssal_maze/select_door",
		"abyssal_maze/select_effect",
		"abyssal_maze/select_preset",
		"story/read",
		"contents_release/read",
		"contents_release_tutorial/read",
		"user/recover_stamina",
		"user/update_user_data":
		return true
	}
	return strings.HasPrefix(p, "gacha/select_character") ||
		strings.HasPrefix(p, "quest/skip") ||
		strings.HasPrefix(p, "shop/exchange") ||
		strings.HasPrefix(p, "mission/receive") ||
		strings.HasPrefix(p, "present/receive") ||
		strings.HasPrefix(p, "user/change_")
}

func readJSONBody(r *http.Request) map[string]any {
	out := map[string]any{}
	if r.Body == nil {
		return out
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	if err != nil || len(b) == 0 {
		return out
	}
	_ = json.Unmarshal(b, &out)
	return out
}

func strField(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			switch t := v.(type) {
			case string:
				if t != "" {
					return t
				}
			case float64:
				return strconv.FormatInt(int64(t), 10)
			}
		}
	}
	return ""
}

func intField(m map[string]any, def int, keys ...string) int {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			switch t := v.(type) {
			case float64:
				return int(t)
			case int:
				return t
			case string:
				if n, err := strconv.Atoi(t); err == nil {
					return n
				}
			}
		}
	}
	return def
}

func (gs *GameState) handleV1(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		writeCommonHeaders(w)
		w.WriteHeader(http.StatusNoContent)
		return
	}

	// Normalize /v1/{endpoint} or /api/{platform}/v1/{endpoint}
	p := r.URL.Path
	if idx := strings.Index(p, "/v1/"); idx >= 0 {
		p = p[idx+4:]
	}
	p = strings.TrimPrefix(p, "/")

	// If remote_server_url is configured (future full private server mode),
	// transparently proxy all /v1/* traffic and fall back to local core if unreachable.
	if remoteURL := gs.remoteServerURL(); remoteURL != "" && p != "tell-me-domain" {
		if gs.tryForwardRemote(w, r, remoteURL, p) {
			return
		}
	}

	// Selective minimum RTT protection for client state-transition mutation POST endpoints.
	// Buffers serialized bytes and sleeps strictly AFTER gs.mu is unlocked and BEFORE headers/body are sent.
	if r.Method == http.MethodPost && gs.isMinRTTMutationEndpoint(p) {
		minMut := gs.MinMutationRTT
		tutRTT := gs.TutorialGachaRTT
		if minMut > 0 || (p == "gacha/roll" && tutRTT > 0) {
			start := time.Now()
			dw := newDelayedResponseWriter(w, minMut)
			w = dw
			defer dw.flush(r, start)
		}
	}

	switch {
	case p == "tell-me-domain":
		writeCommonHeaders(w)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("prod"))
		gs.addLog(r.Method, "/v1/tell-me-domain", 200)
		return

	case p == "ping" || p == "maintenance" || p == "maintenance/status":
		writeJSON(w, 200, map[string]any{"result": map[string]any{"status": "ok"}})
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case p == "master_data/get_version" || p == "master/check":
		gs.mu.RLock()
		lang := gs.langKey(gs.Cfg.Language)
		gs.mu.RUnlock()
		guid := gs.EffectiveMasterVersionGUID(lang)
		writeJSON(w, 200, map[string]any{"result": map[string]any{"MasterDataVersionGuid": guid}})
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case p == "privacy_policy/get_version":
		writeJSON(w, 200, map[string]any{"result": map[string]any{
			"PrivacyPolicyVersion": "1.0.0",
			"TermsVersion":         "1.0.0",
			"GameCurrencyVersion":  "1.0.0",
		}})
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case p == "title/get_title_info":
		writeJSON(w, 200, map[string]any{"result": map[string]any{
			"background_prefab_name": "mo_title_fiveanniversary_01",
			"bgm_resource_id":        "bgm_page_0041",
			"logo_scale":             0.65,
		}})
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case p == "user/authenticate_player_account":
		gs.mu.Lock()
		if gs.rolloverPeriodicCountersLocked(time.Now()) {
			_ = gs.saveUserDataLocked()
		}
		gs.mu.Unlock()
		writeJSON(w, 200, map[string]any{"result": map[string]any{
			"idToken":     "offline-id-token-v600",
			"accessToken": "offline-access-token-v600",
		}})
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case strings.HasPrefix(p, "user/link_") ||
		p == "user/verify_app_account":
		writeJSON(w, 200, map[string]any{"result": map[string]any{
			"playerId":                "100001",
			"applicationUserPassword": "offline-password-v600",
			"session":                 "offline-session-v600",
		}})
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case strings.HasPrefix(p, "user/create_player_account") ||
		strings.HasPrefix(p, "user/create_dmm_"):
		gs.handleCreatePlayerAccount(w, r, p)
		return

	case p == "master/load_master_data":
		gs.handleLoadMasterData(w, r)
		return

	case strings.HasPrefix(p, "master/load_gacha_providing_ratio") || strings.Contains(p, "providing_ratio"):
		gs.handleGachaProvidingRatioV2(w, r)
		return

	case p == "user/load_user_data":
		gs.handleLoadUserData(w, r)
		return

	case p == "user/load_mypage_data":
		gs.handleLoadMypageData(w, r)
		return

	case strings.HasPrefix(p, "announcement/get_all"):
		gs.handleAnnouncements(w, r)
		return

	case p == "gacha/list":
		gs.handleGachaList(w, r)
		return

	case p == "gacha/roll":
		gs.handleGachaRollV2(w, r)
		return

	case p == "gacha/select_character" || p == "gacha/select_character_update":
		gs.handleGachaSelectCharacter(w, r)
		return

	case p == "gacha/emission_history":
		gs.mu.RLock()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{"gacha_emission_history": gs.GachaHist}})
		gs.mu.RUnlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case p == "quest/start":
		body := readJSONBody(r)
		if tutStage := intField(body, 0, "tutorialProgressType", "tutorial_progress_type"); tutStage > 0 {
			gs.mu.Lock()
			gs.advanceTutorialStageLocked(tutStage)
			_ = gs.saveUserDataLocked()
			gs.mu.Unlock()
		}
		seed := strconv.FormatUint(rand.Uint64()&0x7fffffffffffffff, 10)
		writeJSON(w, 200, map[string]any{"result": map[string]any{"quest_seed": seed}})
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case p == "battle/start":
		body := readJSONBody(r)
		qid := strField(body, "questId", "quest_id", "master_quest_id")
		bid := strField(body, "battleId", "battle_id")
		if bid == "" {
			bid = "btl_" + strconv.FormatInt(time.Now().UnixNano(), 10)
		}
		gs.mu.Lock()
		gs.ActiveBtl[bid] = qid
		gs.LastBattleWinQID = ""
		gs.mu.Unlock()
		writeJSON(w, 200, map[string]any{"result": map[string]any{
			"battle_id": bid,
			"quest_id":  qid,
		}})
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case p == "battle/win":
		gs.handleBattleWin(w, r)
		return

	case p == "battle/fail":
		body := readJSONBody(r)
		bid := strField(body, "battleId", "battle_id")
		gs.mu.Lock()
		if bid != "" {
			delete(gs.ActiveBtl, bid)
		}
		var ud any
		if res := gs.resultMapReadLocked(); res != nil {
			ud = res["UserData"]
		}
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"userData":          ud,
			"InvasionQuestSlot": gs.buildInvasionQuestSlotsLocked(),
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case p == "quest/end" || p == "quest/end_adv":
		gs.handleQuestEnd(w, r)
		return

	case p == "quest/sub_quest_skip_filter":
		gs.handleSubQuestSkipFilter(w, r)
		return

	case strings.HasPrefix(p, "quest/skip"):
		gs.handleQuestSkip(w, r, p)
		return

	case p == "adventure/read":
		body := readJSONBody(r)
		gid := strField(body, "master_quest_group_id", "quest_group_id")
		entry := map[string]any{
			"id":                    "adv_" + gid,
			"player_account_id":     100001,
			"master_quest_group_id": gid,
		}
		if gid != "" {
			gs.mu.Lock()
			res := gs.resultMapLocked()
			arr, _ := res["adventure_read_list"].([]any)
			found := false
			for _, it := range arr {
				if m, ok := it.(map[string]any); ok && strField(m, "master_quest_group_id") == gid {
					found = true
					break
				}
			}
			if !found {
				res["adventure_read_list"] = append(arr, entry)
				_ = gs.saveUserDataLocked()
			}
			gs.mu.Unlock()
		}
		writeJSON(w, 200, map[string]any{"result": map[string]any{
			"adventure_read": entry,
		}})
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case p == "contents_release_tutorial/read":
		body := readJSONBody(r)
		tid := strField(body, "tutorial_id", "tutorialId", "master_tutorial_id")
		gs.mu.Lock()
		res := gs.resultMapLocked()
		arr, _ := res["contents_release_tutorial"].([]any)
		if tid != "" {
			updated := false
			for _, it := range arr {
				if m, ok := it.(map[string]any); ok && strField(m, "tutorial_id") == tid {
					m["is_read"] = true
					updated = true
					break
				}
			}
			if !updated {
				arr = append(arr, map[string]any{"tutorial_id": tid, "is_read": true})
				res["contents_release_tutorial"] = arr
			}
			_ = gs.saveUserDataLocked()
		}
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"contents_release_tutorial": arr,
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case p == "story/confirm":
		gs.handleStoryConfirm(w, r)
		return

	case p == "story/read":
		gs.handleStoryRead(w, r)
		return

	case strings.HasPrefix(p, "character/") || strings.HasPrefix(p, "class_up/"):
		gs.handleCharacterMutationV2(w, r, p)
		return

	case strings.HasPrefix(p, "user/change_") || p == "user/update_user_data" || p == "user/recover_stamina":
		gs.handleUserProfileUpdate(w, r, p)
		return

	case p == "user/load_simple_user_data" || p == "user/expired_medal_exchanged" ||
		p == "user/account_logical_delete" || p == "user/receive_dmm_premium" ||
		strings.HasPrefix(p, "payment/") || p == "age/monthly_purchased" ||
		strings.HasPrefix(p, "account_link_auth/") || strings.HasPrefix(p, "account_link_un_auth/") ||
		p == "debug/debug_time":
		gs.handleAuxiliaryDefensive(w, r, p)
		return

	case p == "select_ticket/use":
		gs.handleSelectTicketUse(w, r)
		return

	case p == "contents_release/read":
		gs.handleContentsReleaseRead(w, r)
		return

	case p == "serial_code/use_serial_code":
		gs.handleSerialCode(w, r)
		return

	case p == "tutorial/progress":
		gs.handleTutorialProgress(w, r)
		return

	case p == "tutorial/skip":
		gs.handleTutorialSkip(w, r)
		return

	case p == "present/list":
		gs.mu.RLock()
		res := gs.resultMapReadLocked()
		pList := ensureSliceCopy(res, "present_list")
		hList := ensureSliceCopy(res, "present_history_list")
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"presentList":        pList,
			"presentHistoryList": hList,
			"PresentList":        pList,
			"PresentHistoryList": hList,
		}})
		gs.mu.RUnlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case strings.HasPrefix(p, "present/receive"):
		gs.handlePresentReceive(w, r, p)
		return

	case strings.HasPrefix(p, "abyssal_maze/") || strings.HasPrefix(p, "board_game/") ||
		strings.HasPrefix(p, "slot/") || strings.HasPrefix(p, "recollection/"):
		gs.handleSubModes(w, r, p)
		return

	case strings.HasPrefix(p, "chat/"):
		gs.activeSocialBackend().HandleChat(w, r, p)
		return

	case p == "quest/get_invasion":
		gs.mu.RLock()
		slots := gs.buildInvasionQuestSlotsLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{"InvasionQuestSlot": slots}})
		gs.mu.RUnlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case strings.HasPrefix(p, "shop/"):
		gs.handleShopV2(w, r, p)
		return

	case strings.HasPrefix(p, "baggage/") || strings.HasPrefix(p, "training_board/") ||
		strings.HasPrefix(p, "legend_mastery/") || strings.HasPrefix(p, "master_rank/") ||
		strings.HasPrefix(p, "memory_book/") || strings.HasPrefix(p, "preset/"):
		gs.handleBaggageAndGrowth(w, r, p)
		return

	case strings.HasPrefix(p, "mission/"):
		gs.handleMissionReceive(w, r, p)
		return

	case strings.HasPrefix(p, "login_bonus/"):
		gs.handleLoginBonusReceive(w, r, p)
		return

	case strings.HasPrefix(p, "friend/"):
		gs.activeSocialBackend().HandleFriend(w, r, p)
		return

	case strings.HasPrefix(p, "guild/"):
		gs.activeSocialBackend().HandleGuild(w, r, p)
		return

	case strings.HasPrefix(p, "oracle_liberator/"):
		gs.mu.RLock()
		pa := gs.buildPlayerAllAssetLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"oracle_liberator_into_list":             []any{},
			"oracle_liberator_stage_expedition_list": []any{},
			"oracle_liberator_stamina_expedition": map[string]any{
				"next_reward_stamina":   0,
				"available_rewards":     0,
				"weekly_earned_rewards": 0,
			},
			"oracle_liberator_into": map[string]any{
				"stage_id":                       0,
				"selected_main_oracle_effect_id": 0,
			},
			"oracle_liberator_stage_expedition": map[string]any{
				"stage_id":              0,
				"master_character_ids":  []any{},
				"start_at":              "2026-01-01 00:00:00",
				"receivable_count":      0,
			},
			"receive_reward_stamina_count": 0,
			"receive_reward_stage_list":    []any{},
			"received_count":               0,
			"player_all_asset":             pa,
			"item_format_list":             []any{},
			"present_item_format_list":     []any{},
		}})
		gs.mu.RUnlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case strings.Contains(p, "one_time_operation"):
		writeJSON(w, 200, map[string]any{"result": map[string]any{
			"present_count":                 0,
			"MissionProgressList":           []any{},
			"limited_mission_progress_list": []any{},
			"userQuestTreasureBox":          []any{},
			"CharacterList": map[string]any{
				"mainCharacterList":    []any{},
				"supportCharacterList": []any{},
			},
		}})
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case strings.HasPrefix(p, "ranking/"):
		gs.activeSocialBackend().HandleRanking(w, r, p)
		return

	default:
		// Safe catch-all so auxiliary endpoints never crash or soft-lock the client
		writeJSON(w, 200, map[string]any{"result": map[string]any{}})
		gs.addLog(r.Method, "/v1/"+p, 200)
	}
}

func (gs *GameState) handleLoadMasterData(w http.ResponseWriter, r *http.Request) {
	gs.mu.RLock()
	lang := gs.langKey(gs.Cfg.Language)
	gs.mu.RUnlock()
	b, err := gs.getMasterLoadBytes(lang)
	if err != nil {
		writeJSON(w, 200, map[string]any{"result": map[string]any{}})
		gs.addLog(r.Method, "/v1/master/load_master_data", 200)
		return
	}
	writeRawJSON(w, 200, b)
	gs.addLog(r.Method, "/v1/master/load_master_data", 200)
}

func (gs *GameState) handleLoadUserData(w http.ResponseWriter, r *http.Request) {
	gs.mu.Lock()
	res := gs.resultMapLocked()
	nowTime := time.Now()
	now := nowTime.Unix()
	gs.rolloverPeriodicCountersLocked(nowTime)
	gs.syncDefaultPlayerNameLocked()
	if ud, ok := res["UserData"].(map[string]any); ok {
		ud["loginTime"] = now
		ud["lastStaminaRecoverUnixTime"] = now
		ud["lastLoginTime"] = formatLastLoginJST(nowTime)
	}
	gs.syncLoginBonusStateLocked(nowTime)
	gs.enforceInfiniteCapsLocked()
	// Preserve MissionProgressList, limited_mission_progress_list, and mission_total_reward_list
	// (already marked IsAchieved=true, IsReceived=true in full_max mode) so top-left MyPage entrances
	// remain visible with 0 red dots instead of vanishing!
	tutStage := 0
	if tp, ok := res["TutorialProgress"].(map[string]any); ok {
		tutStage = toInt(tp["Stage"], 0)
	}
	origLB := res["UserLoginBonusList"]
	origFriendApply := res["friend_apply_list"]
	if gs.Cfg.HideRedDots {
		res["UserLoginBonusList"] = []any{}
		res["friend_apply_list"] = []any{}
	} else if tutStage < 100 {
		// Suppress login bonus popup while tutorial is still active so it never steals focus.
		res["UserLoginBonusList"] = []any{}
	}
	b, err := json.Marshal(gs.UserData)
	res["UserLoginBonusList"] = origLB
	res["friend_apply_list"] = origFriendApply
	gs.mu.Unlock()
	if err != nil {
		writeJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	writeRawJSON(w, 200, b)
	gs.addLog(r.Method, "/v1/user/load_user_data", 200)
}

func (gs *GameState) handleLoadMypageData(w http.ResponseWriter, r *http.Request) {
	gs.mu.RLock()
	hideDots := gs.Cfg.HideRedDots
	guildInternal := gs.buildGuildInternalDataLocked()
	presentCount := 0
	if !hideDots {
		if res := gs.resultMapReadLocked(); res != nil {
			if pl, ok := res["present_list"].([]any); ok {
				presentCount = len(pl)
			}
		}
	}
	raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
		"friend_notify_status": map[string]any{
			"has_friend_request":         false,
			"has_receivable_friend_coin": false,
			"has_sendable_friend_coin":   false,
		},
		"announce_list": map[string]any{
			"announce_parts_list":  []any{},
			"announce_banner_list": []any{},
			"announce_visual_list": []any{},
		},
		"present_count":                 presentCount,
		"expired_medal_exchanged_flag":  false,
		"limited_goods_popup_list":      []any{},
		"MissionProgressList":           []any{},
		"limited_mission_progress_list": []any{},
		"guild_internal_data":           guildInternal,
		"WeeklySkipQuestList":           []any{},
		"having_service_expire_list":    []any{},
	}})
	gs.mu.RUnlock()
	writeRawJSON(w, 200, raw)
	gs.addLog(r.Method, "/v1/user/load_mypage_data", 200)
}

func (gs *GameState) handleAnnouncements(w http.ResponseWriter, r *http.Request) {
	gs.mu.RLock()
	suffix := gs.langFileSuffix(gs.Cfg.Language)
	port := gs.Port
	gs.mu.RUnlock()

	b, err := gs.CoreFS.ReadFile("seed", "announcements_"+suffix+".json")
	if err != nil {
		writeJSON(w, 200, map[string]any{"result": map[string]any{"announcements": []any{}}})
		gs.addLog(r.Method, r.URL.Path, 200)
		return
	}
	baseURL := fmt.Sprintf("http://127.0.0.1:%d", port)
	replaced := strings.ReplaceAll(string(b), "{{BASE_URL}}", baseURL)
	writeRawJSON(w, 200, []byte(replaced))
	gs.addLog(r.Method, r.URL.Path, 200)
}

func (gs *GameState) handleGachaList(w http.ResponseWriter, r *http.Request) {
	gs.mu.RLock()
	res := gs.resultMapReadLocked()
	var selList, uaGacha []any
	if res != nil {
		selList, _ = res["UserAssetSelectPickCharacterList"].([]any)
		uaGacha, _ = res["UserAssetGachaGroupList"].([]any)
	}
	if selList == nil {
		selList = []any{}
	}
	if uaGacha == nil {
		uaGacha = []any{}
	}
	raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
		"UserAssetGachaGroupList":          uaGacha,
		"UserAssetBoxGachaGroupList":       []any{},
		"UserAssetSelectPickCharacterList": selList,
		"isGachaPeriod":                    true,
	}})
	gs.mu.RUnlock()
	writeRawJSON(w, 200, raw)
	gs.addLog(r.Method, "/v1/gacha/list", 200)
}

func (gs *GameState) resolveQuestTypeLocked(qid string, body map[string]any) int {
	if qt := intField(body, 0, "questType", "quest_type", "masterQuestType", "master_quest_type"); qt > 0 {
		return qt
	}
	if qmap, ok := gs.Catalog["quests"].(map[string]any); ok {
		if qe, ok := qmap[qid].(map[string]any); ok {
			if qt := toInt(qe["type"], 0); qt > 0 {
				return qt
			}
		}
	}
	switch {
	case strings.HasPrefix(qid, "AbyssalMaze_"):
		return 17
	case strings.HasPrefix(qid, "Guild_"):
		return 9
	case strings.HasPrefix(qid, "Eve_"):
		return 8
	case strings.HasPrefix(qid, "Sub_"):
		return 2
	case strings.HasPrefix(qid, "Invasion_"):
		return 3
	case strings.HasPrefix(qid, "Sp_"):
		return 4
	case strings.HasPrefix(qid, "Character_"):
		return 5
	case strings.HasPrefix(qid, "TOWER_"):
		return 6
	case strings.HasPrefix(qid, "MasterQuest_"):
		return 10
	case strings.HasPrefix(qid, "STARFORCE_"):
		return 11
	case strings.HasPrefix(qid, "OtherworldCorridor"):
		return 14
	case strings.HasPrefix(qid, "Ccq_"):
		return 15
	case strings.HasPrefix(qid, "Recollection_"):
		return 16
	case strings.HasPrefix(qid, "OracleLiberator_"):
		return 18
	default:
		return 1
	}
}

func (gs *GameState) handleBattleWin(w http.ResponseWriter, r *http.Request) {
	body := readJSONBody(r)
	qid := strField(body, "questId", "quest_id")
	bid := strField(body, "battleId", "battle_id")

	gs.mu.Lock()
	if qid == "" && bid != "" {
		qid = gs.ActiveBtl[bid]
	}
	if bid != "" {
		delete(gs.ActiveBtl, bid)
	}
	qtype := gs.resolveQuestTypeLocked(qid, body)
	res := gs.resultMapLocked()
	ud, _ := res["UserData"].(map[string]any)
	level := 100
	exp := 120312
	stamina := offlineMaxStaminaCap
	addRankExp := 0
	addCharaExp := 0
	addGold := 0
	qGroupID := ""
	qEventID := ""
	dropRewardID := ""
	firstRewardID := ""
	dailyRewardID := ""
	if qmap, ok := gs.Catalog["quests"].(map[string]any); ok {
		if qe, ok := qmap[qid].(map[string]any); ok {
			addRankExp = toInt(qe["player_exp"], 0)
			addCharaExp = toInt(qe["chara_exp"], 0)
			addGold = toInt(qe["gold"], 0)
			qGroupID = strField(qe, "group_id")
			qEventID = strField(qe, "event_id")
			dropRewardID = strField(qe, "drop_reward_id")
			firstRewardID = strField(qe, "first_reward_id")
			dailyRewardID = strField(qe, "daily_reward_id")
		}
	}
	beforeLv, beforeExp, beforeStam := level, exp, stamina
	beforeShowRankExp, afterShowRankExp := 0, 0
	beforeNeedExp := beforeLv * 100
	afterNeedExp := beforeNeedExp
	expToGoldList := []any{}
	masterRank := 0
	rankTbl := gs.curveTableLocked("user_rank")
	if ud != nil {
		beforeLv = toInt(ud["level"], 1)
		beforeExp = toInt(ud["exp"], 0)
		beforeStam = offlineMaxStaminaCap
		masterRank = toInt(ud["master_rank"], 0)
		level, exp, stamina = beforeLv, beforeExp, offlineMaxStaminaCap
		if level < offlineUserLvMax && masterRank == 0 {
			var overflow int
			level, exp, beforeShowRankExp, beforeNeedExp, afterShowRankExp, afterNeedExp, overflow = applyCumulativeRankExp(rankTbl, beforeLv, beforeExp, addRankExp, offlineUserLvMax)
			ud["level"] = level
			ud["exp"] = exp
			if overflow > 0 {
				ovGold := overflow * offlineUserRankGoldMul
				gs.addOrIncrementItemLocked("Item_Currency_Gold", ovGold)
				expToGoldList = append(expToGoldList, map[string]any{
					"sheet_type": 1, "master_id": "Item_Currency_Gold", "amount": ovGold, "activate": "",
				})
			}
		} else {
			// Max user rank (or Master Rank active): ExpGauge is inactive, convert rank EXP to Gold per GroundRule.
			beforeNeedExp = curveNeedToNext(rankTbl, beforeLv, beforeLv*100)
			afterNeedExp = beforeNeedExp
			if addRankExp > 0 {
				ovGold := addRankExp * offlineUserRankGoldMul
				gs.addOrIncrementItemLocked("Item_Currency_Gold", ovGold)
				expToGoldList = append(expToGoldList, map[string]any{
					"sheet_type": 1, "master_id": "Item_Currency_Gold", "amount": ovGold, "activate": "",
				})
			}
			addRankExp = 0
		}
		ud["stamina"] = offlineMaxStaminaCap
	}

	// Build character_exp_info_list matching every participating main/support character ID
	// so BattleResultExpBehaviour.Initialize's Enumerable.First lookup always succeeds.
	extractIDs := func(keys ...string) []string {
		var ids []string
		for _, k := range keys {
			if arr, ok := body[k].([]any); ok {
				for _, v := range arr {
					s := strings.TrimSpace(fmt.Sprintf("%v", v))
					if s != "" && s != "<nil>" {
						ids = append(ids, s)
					}
				}
			}
		}
		return ids
	}
	mainIDs := extractIDs("mainCharacterIdList", "main_character_id_list")
	suppIDs := extractIDs("supportCharacterIdList", "support_character_id_list")
	if len(mainIDs) == 0 && ud != nil {
		if lbf, ok := ud["last_battle_formation"].(map[string]any); ok {
			if arr, ok := lbf["battle_formation"].([]any); ok {
				for _, v := range arr {
					s := strings.TrimSpace(fmt.Sprintf("%v", v))
					if s != "" && s != "<nil>" {
						mainIDs = append(mainIDs, s)
					}
				}
			}
		}
	}
	mainLookup := map[string]map[string]any{}
	suppLookup := map[string]map[string]any{}
	if cl, ok := res["CharacterList"].(map[string]any); ok {
		if arr, ok := cl["mainCharacterList"].([]any); ok {
			for _, it := range arr {
				if m, ok := it.(map[string]any); ok {
					if cid, _ := m["master_character_id"].(string); cid != "" {
						mainLookup[cid] = m
					}
				}
			}
		}
		if arr, ok := cl["supportCharacterList"].([]any); ok {
			for _, it := range arr {
				if m, ok := it.(map[string]any); ok {
					if cid, _ := m["master_character_id"].(string); cid != "" {
						suppLookup[cid] = m
					}
				}
			}
		}
	}
	charTbl1 := gs.curveTableLocked("char_lv_1")
	charTbl2 := gs.curveTableLocked("char_lv_2")
	charaExpList := make([]any, 0, len(mainIDs)+len(suppIDs))
	updatedMains := make([]any, 0)
	updatedSupps := make([]any, 0)
	seenCID := map[string]bool{}
	anyCharaGainedExp := false
	baseMaxCharaLv := gs.maxCharLevelForPlayerLocked()
	processChara := func(cid string, isMain bool) {
		if cid == "" || seenCID[cid] {
			return
		}
		seenCID[cid] = true
		var ch map[string]any
		isSupp := !isMain
		if isMain {
			ch = mainLookup[cid]
			if ch == nil {
				ch = suppLookup[cid]
				isSupp = (ch != nil)
			}
		} else {
			ch = suppLookup[cid]
			if ch == nil {
				ch = mainLookup[cid]
				isSupp = false
			}
		}
		bLv := baseMaxCharaLv
		bExp := 0
		if ch != nil {
			bLv = toInt(ch["level"], 1)
			bExp = toInt(ch["exp"], 0)
		}
		maxLv := baseMaxCharaLv
		if bLv > maxLv {
			maxLv = bLv
		}
		tbl := charTbl1
		if isSupp && len(charTbl2) > 0 {
			tbl = charTbl2
		}
		aLv, aTotalExp, bShowExp, bReq, aShowExp, aReq := applyCumulativeCharExp(tbl, bLv, bExp, addCharaExp, maxLv)
		if ch != nil {
			ch["battle_join_count"] = toInt(ch["battle_join_count"], 0) + 1
			if bLv < maxLv && addCharaExp > 0 {
				ch["level"] = aLv
				ch["exp"] = aTotalExp
				if aLv != bLv {
					gs.recalcCharStatusLocked(ch, isSupp)
				}
				anyCharaGainedExp = true
			}
			if isSupp {
				updatedSupps = append(updatedSupps, ch)
			} else {
				updatedMains = append(updatedMains, ch)
			}
		}
		charaExpList = append(charaExpList, map[string]any{
			"characterId":       cid,
			"beforeLevel":       bLv,
			"afterLevel":        aLv,
			"beforeExp":         bShowExp,
			"beforeRequiredExp": bReq,
			"afterExp":          aShowExp,
			"afterRequiredExp":  aReq,
			"maxLevel":          maxLv,
		})
	}
	for _, cid := range mainIDs {
		processChara(cid, true)
	}
	for _, cid := range suppIDs {
		processChara(cid, false)
	}
	if !anyCharaGainedExp {
		addCharaExp = 0
	}

	// Mark quest cleared & determine first-clear status
	wasFirstClear := false
	var clearedQuestObj map[string]any
	if qid != "" {
		wasFirstClear, clearedQuestObj = gs.recordQuestProgressFullLocked(qid, qtype, 1, 0)
	}

	// Resolve authoritative JP 5.1.0 Quest drops, first-clear rewards, daily drops, gold & event points
	firstDropList := []any{}
	if wasFirstClear && firstRewardID != "" {
		firstDropList = gs.resolveRewardIDLocked(firstRewardID, 1)
	}
	normalDropItems := []map[string]any{}
	if addGold > 0 {
		gs.addOrIncrementItemLocked("Item_Currency_Gold", addGold)
		normalDropItems = append(normalDropItems, map[string]any{
			"sheet_type": 1, "master_id": "Item_Currency_Gold", "amount": addGold, "activate": "",
		})
	}
	dropMul := 1
	if qtype == 2 || strings.HasPrefix(qid, "Sub_") {
		dropMul = activeCampaignValue(gs.Catalog, "quest", "417", 6)
		if dropMul < 1 {
			dropMul = 1
		}
	}
	if dropRewardID != "" {
		for _, it := range gs.resolveQuestDropWithCampaignLocked(dropRewardID, dropMul) {
			if m, ok := it.(map[string]any); ok {
				normalDropItems = append(normalDropItems, m)
			}
		}
	}
	normalDropList := mergeItemFormats(normalDropItems)
	dailyDropList := []any{}
	dailyRecObj := map[string]any{"quest_group_set_id": "", "daily_reward_received_count": 0}
	if dailyRewardID != "" {
		gsID, limit, hasLimit := gs.dailyRewardLimitAndGroupSetLocked(qid, qtype, qGroupID)
		curCount := gs.dailyRewardReceivedCountLocked(gsID)
		if !hasLimit || curCount < limit {
			dailyDropList = gs.resolveRewardIDLocked(dailyRewardID, 1)
			if gsID != "" {
				dailyRecObj = gs.incrementDailyRewardReceivedLocked(gsID, 1)
			}
		} else if gsID != "" {
			dailyRecObj = map[string]any{"quest_group_set_id": gsID, "daily_reward_received_count": curCount}
		}
	}
	eventTicketDropList := filterEventTicketDrops(normalDropList, firstDropList, dailyDropList)
	var eventRewardInfo map[string]any
	if qEventID != "" {
		pts := 0
		for _, it := range normalDropList {
			if m, ok := it.(map[string]any); ok && strings.HasPrefix(strField(m, "master_id"), "Item_Eventpoint_") {
				pts += toInt(m["amount"], 0)
			}
		}
		if pts > 0 {
			eventRewardInfo = gs.recordEventPointsLocked(qEventID, pts)
		}
	}

	// Persist 3-star achievements, trials, secret treasure boxes, newly unlocked contents & last battle formation
	newAchs, newTris, trialRews := gs.recordAchievementsAndTrialsLocked(qid, bid, qtype, body)
	newTreasureBoxes, boxRews := gs.recordSecretTreasureBoxesLocked(qid, qtype, body)
	if len(trialRews) > 0 {
		firstDropList = append(firstDropList, trialRews...)
	}
	if len(boxRews) > 0 {
		firstDropList = append(firstDropList, boxRews...)
	}
	newUnlocks := gs.evaluateUnlockContentsLocked()
	gs.LastBattleWinQID = qid
	gs.LastClearedQuest = clearedQuestObj
	gs.PendingAchievements = newAchs
	gs.PendingTrials = newTris
	gs.PendingUnlocks = newUnlocks
	battleFormationsOut := gs.saveBattleFormationLocked(qid, qGroupID, qtype, mainIDs, body)
	missionProgOut := gs.advanceMissionsOnActionLocked("quest_clear", qid, 1)
	gs.enforceInfiniteCapsLocked()

	// Guild Quest Ex damage aggregation & per-schedule best score persistence
	var guildExResult any
	var guildInternalOut any
	eraWarn := ""
	if strings.HasPrefix(qid, "Guild_Ex_") || body["guild_quest_ex_damage_info_list"] != nil {
		// Server-side era authenticity validation when era_lock is enabled
		if okEra, reason := gs.validateGuildExEraLocked(mainIDs, suppIDs); !okEra {
			eraWarn = reason
		}
		totalDmg := 0
		if dList, ok := body["guild_quest_ex_damage_info_list"].([]any); ok {
			for _, it := range dList {
				if dm, ok := it.(map[string]any); ok {
					totalDmg += toInt(dm["total_damage_amount"], 0)
				}
			}
		}
		forceType := gs.activeGuildExForceLocked()
		if strings.Contains(qid, "_Zenith_") {
			forceType = 1
		} else if strings.Contains(qid, "_Origin_") {
			forceType = 2
		} else if strings.Contains(qid, "_Nadir_") {
			forceType = 3
		}
		sid := gs.activeGuildExScheduleLocked()
		beforeSc, curSc := gs.recordGuildExDamageLocked(sid, forceType, totalDmg)
		guildExResult = map[string]any{
			"before_score":      beforeSc,
			"current_score":     curSc,
			"present_score":     totalDmg,
			"score_reward_list": []any{},
		}
		guildInternalOut = gs.buildGuildInternalDataLocked()
	}

	// Abyssal Maze post-battle state update
	var abyssObjOut any
	abyssDoorsOut := []any{}
	abyssEffsOut := []any{}
	abyssClearedOut := []any{}
	abyssCharsOut := []any{}
	if amID := strField(body, "abyssalMazeId", "master_abyssal_maze_id", "master_season_id"); amID != "" || strings.HasPrefix(qid, "AbyssalMaze_") {
		if amID == "" {
			amID = "AbyssalMaze_0012"
		}
		am := gs.abyssalMazeStateLocked(amID)
		cleared, _ := am["cleared"].([]any)
		cleared = append(cleared, map[string]any{
			"master_abyssal_maze_id": amID,
			"master_quest_id":        qid,
			"coin_add_amount":        gs.abyssalMazeCoinAmountLocked(qid),
		})
		am["cleared"] = cleared
		// Preserve remaining HP list if supplied
		if hpArr, ok := body["remainingHpList"].([]any); ok && len(hpArr) > 0 {
			am["chars"] = hpArr
		}
		// Official IL2CPP flow (BattleWinApi.PostRequest): winning a battle door advances now_position,
		// clears door/effect selection, and generates next-floor doors & effects.
		nextPos := toInt(am["now_position"], 1) + 1
		am["now_position"] = nextPos
		if nextPos > toInt(am["highest_position"], 1) {
			am["highest_position"] = nextPos
		}
		am["selected_door_id"] = 0
		am["selected_effect_id"] = 0
		am["doors"], am["effects"] = gs.generateAbyssalDoorsLocked(nextPos)

		if doors, ok := am["doors"].([]any); ok {
			abyssDoorsOut = doors
		}
		if effs, ok := am["effects"].([]any); ok {
			abyssEffsOut = effs
		}
		abyssObjOut = abyssalMazeSummaryObj(am)
		abyssClearedOut = cleared
		if chars, ok := am["chars"].([]any); ok {
			abyssCharsOut = chars
		}
	}

	_ = gs.saveUserDataLocked()
	pa := gs.buildPlayerAllAssetLocked()
	itemsObj := gs.buildTemporaryItemLocked()
	if guildInternalOut == nil {
		guildInternalOut = gs.buildGuildInternalDataLocked()
	}
	towerRec, _ := res["TowerQuestRecord"].(map[string]any)
	if towerRec == nil {
		towerRec = map[string]any{"HighestFloor": 0, "CurrentQuestGroupId": "TOWER_D", "CurrentClearedFloor": 0, "CurrentUpdatedAt": 0}
	}

	qResTemp := map[string]any{
		"before_user_rank":                      beforeLv,
		"after_user_rank":                       level,
		"before_user_rank_exp":                  beforeShowRankExp,
		"after_user_rank_exp":                   afterShowRankExp,
		"before_need_user_rank_exp":             beforeNeedExp,
		"after_need_user_rank_exp":              afterNeedExp,
		"before_stamina":                        beforeStam,
		"after_stamina":                         stamina,
		"add_user_rank_exp":                     addRankExp,
		"add_character_exp":                     addCharaExp,
		"character_exp_info_list":               charaExpList,
		"first_drop_list":                       firstDropList,
		"daily_drop_list":                       dailyDropList,
		"normal_drop_list":                      normalDropList,
		"event_ticket_drop_list":                eventTicketDropList,
		"achievement_total_reward_list":         []any{},
		"gold_quest_defeated_enemy_reward_list": []any{},
		"exp_to_gold_list":                      expToGoldList,
		"first_normal_drop_list":                []any{},
		"quest_group_clear_drop_list":           []any{},
		"quest_group_normal_clear_drop_list":    []any{},
		"stage_clear_drop_list":                 []any{},
		"before_guild_level":                    1,
		"before_guild_exp":                      0,
		"after_guild_level":                     1,
		"after_guild_exp":                       0,
		"add_guild_exp":                         0,
	}
	if eventRewardInfo != nil {
		qResTemp["event_reward_info"] = eventRewardInfo
	}
	if guildExResult != nil {
		qResTemp["guild_quest_ex_result_info"] = guildExResult
	}
	outRes := map[string]any{
		"quest_result_temp":                   qResTemp,
		"daily_reward_received":               dailyRecObj,
		"mainCharacterList":                   updatedMains,
		"supportCharacterList":                updatedSupps,
		"userData":                            ud,
		"player_all_asset":                    pa,
		"userQuestTreasureBox":                newTreasureBoxes,
		"TowerQuestRecord":                    towerRec,
		"InvasionQuestSlot":                   gs.buildInvasionQuestSlotsLocked(),
		"MissionProgressList":                 missionProgOut,
		"items":                               itemsObj,
		"battle_formation_list":               battleFormationsOut,
		"justReleasedQuestGroupId":            "",
		"guild_internal_data":                 guildInternalOut,
		"limited_mission_progress_list":       []any{},
		"abyssal_maze_selectable_door_list":   abyssDoorsOut,
		"abyssal_maze_selectable_effect_list": abyssEffsOut,
		"abyssal_maze_cleared_battle_list":    abyssClearedOut,
		"challenge_character_list":            abyssCharsOut,
		"event_score_attack":                  map[string]any{"master_event_score_attack_id": "", "now_score": 0, "before_score": 0},
		"auto_sell_item_list":                 []any{},
	}
	if abyssObjOut != nil {
		outRes["abyssal_maze"] = abyssObjOut
	}
	raw, _ := marshalJSONLocked(map[string]any{"result": outRes})
	gs.mu.Unlock()
	writeRawJSON(w, 200, raw)
	if eraWarn != "" {
		gs.addLog(r.Method, "/v1/battle/win [era-guard: "+eraWarn+"]", 200)
	}
	gs.addLog(r.Method, "/v1/battle/win", 200)
}

func (gs *GameState) handleQuestEnd(w http.ResponseWriter, r *http.Request) {
	body := readJSONBody(r)
	qid := strField(body, "questId", "quest_id", "masterQuestId", "master_quest_id")
	tutStage := intField(body, 0, "tutorialProgressType", "tutorial_progress_type")
	isClear := true
	if v, ok := body["isClear"].(bool); ok {
		isClear = v
	} else if v, ok := body["is_clear"].(bool); ok {
		isClear = v
	}
	gs.mu.Lock()
	qtype := gs.resolveQuestTypeLocked(qid, body)
	firstDropList := []any{}
	eventRewardInfo := map[string]any{
		"event_id":    "",
		"new_point":   0,
		"total_point": 0,
		"reward_list": []any{},
	}
	quests := []any{}
	missionProg := []any{}
	wasBattleWin := false
	if qid != "" && isClear {
		if gs.LastBattleWinQID == qid {
			// Victory flow calls battle/win followed immediately by quest/end; avoid double-counting clears & gold.
			wasBattleWin = true
			gs.LastBattleWinQID = ""
			if gs.LastClearedQuest != nil && strField(gs.LastClearedQuest, "MasterQuestId") == qid {
				quests = append(quests, gs.LastClearedQuest)
			} else if uqs, ok := gs.resultMapLocked()["UserQuestList"].([]any); ok {
				for _, it := range uqs {
					if m, ok2 := it.(map[string]any); ok2 && strField(m, "MasterQuestId") == qid {
						quests = append(quests, m)
						break
					}
				}
			}
		} else {
			wasFirst, uqObj := gs.recordQuestProgressFullLocked(qid, qtype, 1, 0)
			quests = append(quests, uqObj)
			if qmap, ok := gs.Catalog["quests"].(map[string]any); ok {
				if qe, ok2 := qmap[qid].(map[string]any); ok2 {
					if wasFirst {
						if frid := strField(qe, "first_reward_id"); frid != "" {
							firstDropList = gs.resolveRewardIDLocked(frid, 1)
						}
					}
					if gold := toInt(qe["gold"], 0); gold > 0 {
						gs.addOrIncrementItemLocked("Item_Currency_Gold", gold)
					}
					if evID := strField(qe, "event_id"); evID != "" {
						// Event points are awarded strictly from actual Item_Eventpoint_* drops in battle/win or skip.
						_ = evID
					}
				}
			}
			missionProg = gs.advanceMissionsOnActionLocked("quest_clear", qid, 1)
		}
	}
	if tutStage > 0 {
		gs.advanceTutorialStageLocked(tutStage)
	}
	newUnlocks := gs.evaluateUnlockContentsLocked()
	if len(newUnlocks) == 0 && wasBattleWin && len(gs.PendingUnlocks) > 0 {
		newUnlocks = append([]int(nil), gs.PendingUnlocks...)
		gs.PendingUnlocks = nil
	} else if len(newUnlocks) > 0 {
		gs.PendingUnlocks = nil
	}
	gs.enforceInfiniteCapsLocked()
	if (qid != "" && isClear) || tutStage > 0 {
		_ = gs.saveUserDataLocked()
	}
	pa := gs.buildPlayerAllAssetLocked()
	raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
		"quests":                        quests,
		"unlock_content_list":           newUnlocks,
		"MissionProgressList":           missionProg,
		"limited_mission_progress_list": []any{},
		"player_all_asset":              pa,
		"item_format_list":              firstDropList,
		"present_item_format_list":      []any{},
		"first_drop_list":               firstDropList,
		"event_reward_info":             eventRewardInfo,
	}})
	gs.mu.Unlock()

	writeRawJSON(w, 200, raw)
	gs.addLog(r.Method, "/v1/quest/end", 200)
}

func (gs *GameState) handleQuestSkip(w http.ResponseWriter, r *http.Request, p string) {
	body := readJSONBody(r)
	type skipTarget struct {
		QID   string
		Count int
	}
	var targets []skipTarget
	if qid := strField(body, "questId", "quest_id", "masterQuestId", "master_quest_id"); qid != "" {
		cnt := intField(body, 1, "skipCount", "skip_count", "count", "number")
		if cnt < 1 {
			cnt = 1
		}
		targets = append(targets, skipTarget{QID: qid, Count: cnt})
	}
	for _, listKey := range []string{"skipQuestList", "skip_quest_list", "quest_skip_list", "skipList"} {
		if arr, ok := body[listKey].([]any); ok {
			for _, it := range arr {
				if m, ok2 := it.(map[string]any); ok2 {
					sqid := strField(m, "questId", "quest_id", "masterQuestId", "master_quest_id")
					scnt := intField(m, 1, "skipCount", "skip_count", "count", "number")
					if sqid != "" && scnt > 0 {
						targets = append(targets, skipTarget{QID: sqid, Count: scnt})
					}
				}
			}
		}
	}
	for _, listKey := range []string{"questIdList", "quest_id_list"} {
		if arr, ok := body[listKey].([]any); ok {
			for _, v := range arr {
				if sqid, ok2 := v.(string); ok2 && sqid != "" {
					targets = append(targets, skipTarget{QID: sqid, Count: 1})
				}
			}
		}
	}

	gs.mu.Lock()
	res := gs.resultMapLocked()
	ud, _ := res["UserData"].(map[string]any)
	beforeLv := 100
	beforeExp := 120312
	masterRank := 0
	if ud != nil {
		beforeLv = toInt(ud["level"], 1)
		beforeExp = toInt(ud["exp"], 0)
		masterRank = toInt(ud["master_rank"], 0)
	}
	qmap, _ := gs.Catalog["quests"].(map[string]any)
	// Pre-validate skip eligibility in normal economy mode before mutating any state.
	if gs.isFreshModeLocked() && len(targets) > 0 {
		for _, tg := range targets {
			totalClr, dailyClr := gs.questTotalAndDailyClearLocked(tg.QID)
			if totalClr <= 0 {
				gs.mu.Unlock()
				writeGameAPIError(w, 400, "quest not cleared: "+tg.QID)
				gs.addLog(r.Method, r.URL.Path, 200)
				return
			}
			qt := gs.resolveQuestTypeLocked(tg.QID, body)
			qGrp := ""
			if qe, ok := qmap[tg.QID].(map[string]any); ok {
				qGrp = strField(qe, "group_id")
			}
			if lim, hasLim := gs.dailyClearLimitLocked(tg.QID, qt, qGrp); hasLim && dailyClr+tg.Count > lim {
				gs.mu.Unlock()
				writeGameAPIError(w, 400, fmt.Sprintf("daily clear limit exceeded: %s (%d+%d>%d)", tg.QID, dailyClr, tg.Count, lim))
				gs.addLog(r.Method, r.URL.Path, 200)
				return
			}
		}
	}

	totalRankExp := 0
	totalGold := 0
	normalDropItems := []map[string]any{}
	dailyDropItems := []map[string]any{}
	userQuestList := []any{}
	dailyRecList := []any{}
	var lastUserQuest map[string]any
	lastDailyRec := map[string]any{"quest_group_set_id": "", "daily_reward_received_count": 0}
	missionProg := []any{}
	firstQID := ""
	firstQType := 1
	var eventRewardInfo map[string]any

	for _, tg := range targets {
		if firstQID == "" {
			firstQID = tg.QID
			firstQType = gs.resolveQuestTypeLocked(tg.QID, body)
		}
		qt := gs.resolveQuestTypeLocked(tg.QID, body)
		_, uqObj := gs.recordQuestProgressFullLocked(tg.QID, qt, tg.Count, tg.Count)
		userQuestList = append(userQuestList, uqObj)
		lastUserQuest = uqObj
		if qe, ok := qmap[tg.QID].(map[string]any); ok {
			qGrp := strField(qe, "group_id")
			totalRankExp += toInt(qe["player_exp"], 0) * tg.Count
			g := toInt(qe["gold"], 0) * tg.Count
			totalGold += g
			dropMul := 1
			if qt == 2 || strings.HasPrefix(tg.QID, "Sub_") {
				dropMul = activeCampaignValue(gs.Catalog, "quest", "417", 6)
				if dropMul < 1 {
					dropMul = 1
				}
			}
			var qDrops []any
			if drid := strField(qe, "drop_reward_id"); drid != "" {
				for i := 0; i < tg.Count; i++ {
					for _, it := range gs.resolveQuestDropWithCampaignLocked(drid, dropMul) {
						qDrops = append(qDrops, it)
						if m, ok2 := it.(map[string]any); ok2 {
							normalDropItems = append(normalDropItems, m)
						}
					}
				}
			}
			if dyrid := strField(qe, "daily_reward_id"); dyrid != "" {
				gsID, limit, hasLimit := gs.dailyRewardLimitAndGroupSetLocked(tg.QID, qt, qGrp)
				if gsID == "" {
					if qGrp != "" {
						gsID = qGrp
					} else {
						gsID = tg.QID
					}
				}
				curCount := gs.dailyRewardReceivedCountLocked(gsID)
				grants := tg.Count
				if hasLimit {
					rem := limit - curCount
					if rem < 0 {
						rem = 0
					}
					if grants > rem {
						grants = rem
					}
				}
				if grants > 0 {
					for _, it := range gs.resolveRewardIDLocked(dyrid, grants) {
						if m, ok2 := it.(map[string]any); ok2 {
							dailyDropItems = append(dailyDropItems, m)
						}
					}
					if gsID != "" {
						rec := gs.incrementDailyRewardReceivedLocked(gsID, grants)
						dailyRecList = append(dailyRecList, rec)
						lastDailyRec = rec
					}
				} else if gsID != "" {
					rec := map[string]any{"quest_group_set_id": gsID, "daily_reward_received_count": curCount}
					dailyRecList = append(dailyRecList, rec)
					lastDailyRec = rec
				}
			}
			if evID := strField(qe, "event_id"); evID != "" {
				pts := 0
				for _, it := range qDrops {
					if m, ok2 := it.(map[string]any); ok2 && strings.HasPrefix(strField(m, "master_id"), "Item_Eventpoint_") {
						pts += toInt(m["amount"], 0)
					}
				}
				if pts > 0 {
					eventRewardInfo = gs.recordEventPointsLocked(evID, pts)
				}
			}
		}
		missionProg = append(missionProg, gs.advanceMissionsOnActionLocked("quest_clear", tg.QID, tg.Count)...)
	}
	if totalGold > 0 {
		gs.addOrIncrementItemLocked("Item_Currency_Gold", totalGold)
		normalDropItems = append([]map[string]any{{
			"sheet_type": 1, "master_id": "Item_Currency_Gold", "amount": totalGold, "activate": "",
		}}, normalDropItems...)
	}
	normalDropList := mergeItemFormats(normalDropItems)
	dailyDropList := mergeItemFormats(dailyDropItems)
	eventTicketDropList := filterEventTicketDrops(normalDropList, dailyDropList)

	rankTbl := gs.curveTableLocked("user_rank")
	afterLv, afterExp := beforeLv, beforeExp
	beforeShowRankExp, afterShowRankExp := 0, 0
	beforeNeed := curveNeedToNext(rankTbl, beforeLv, beforeLv*100)
	afterNeed := beforeNeed
	expToGoldList := []any{}
	addRankExpOut := totalRankExp
	if ud != nil && totalRankExp > 0 {
		if beforeLv < offlineUserLvMax && masterRank == 0 {
			var ov int
			afterLv, afterExp, beforeShowRankExp, beforeNeed, afterShowRankExp, afterNeed, ov = applyCumulativeRankExp(rankTbl, beforeLv, beforeExp, totalRankExp, offlineUserLvMax)
			ud["level"] = afterLv
			ud["exp"] = afterExp
			if ov > 0 {
				ovGold := ov * offlineUserRankGoldMul
				gs.addOrIncrementItemLocked("Item_Currency_Gold", ovGold)
				expToGoldList = append(expToGoldList, map[string]any{
					"sheet_type": 1, "master_id": "Item_Currency_Gold", "amount": ovGold, "activate": "",
				})
			}
		} else {
			ovGold := totalRankExp * offlineUserRankGoldMul
			gs.addOrIncrementItemLocked("Item_Currency_Gold", ovGold)
			expToGoldList = append(expToGoldList, map[string]any{
				"sheet_type": 1, "master_id": "Item_Currency_Gold", "amount": ovGold, "activate": "",
			})
			addRankExpOut = 0
		}
	}
	gs.enforceInfiniteCapsLocked()
	_ = gs.saveUserDataLocked()
	pa := gs.buildPlayerAllAssetLocked()
	itemsObj := gs.buildTemporaryItemLocked()
	gid := gs.buildGuildInternalDataLocked()
	towerRec, _ := res["TowerQuestRecord"].(map[string]any)
	if towerRec == nil {
		towerRec = map[string]any{"HighestFloor": 0, "CurrentQuestGroupId": "TOWER_D", "CurrentClearedFloor": 0, "CurrentUpdatedAt": 0}
	}

	curStamina := offlineMaxStaminaCap
	if ud != nil {
		if sv := toInt(ud["stamina"], 0); sv > 0 {
			curStamina = sv
		}
	}
	qResTemp := map[string]any{
		"before_user_rank":                      beforeLv,
		"after_user_rank":                       afterLv,
		"before_user_rank_exp":                  beforeShowRankExp,
		"after_user_rank_exp":                   afterShowRankExp,
		"before_need_user_rank_exp":             beforeNeed,
		"after_need_user_rank_exp":              afterNeed,
		"before_stamina":                        curStamina,
		"after_stamina":                         curStamina,
		"add_user_rank_exp":                     addRankExpOut,
		"add_character_exp":                     0,
		"character_exp_info_list":               []any{},
		"first_drop_list":                       []any{},
		"daily_drop_list":                       dailyDropList,
		"normal_drop_list":                      normalDropList,
		"event_ticket_drop_list":                eventTicketDropList,
		"achievement_total_reward_list":         []any{},
		"gold_quest_defeated_enemy_reward_list": []any{},
		"exp_to_gold_list":                      expToGoldList,
		"first_normal_drop_list":                []any{},
		"quest_group_clear_drop_list":           []any{},
		"quest_group_normal_clear_drop_list":    []any{},
		"stage_clear_drop_list":                 []any{},
		"before_guild_level":                    1,
		"before_guild_exp":                      0,
		"after_guild_level":                     1,
		"after_guild_exp":                       0,
		"add_guild_exp":                         0,
	}
	if eventRewardInfo != nil {
		qResTemp["event_reward_info"] = eventRewardInfo
	}
	userQuestObj := lastUserQuest
	if userQuestObj == nil {
		userQuestObj = map[string]any{
			"MasterQuestId":     firstQID,
			"MasterQuestType":   firstQType,
			"TotalClearCount":   1,
			"DailyClearCount":   1,
			"DailySkipCount":    1,
			"DailyItemUseCount": 0,
		}
	}
	dailyRecObj := lastDailyRec
	weeklyObj := map[string]any{
		"MasterQuestGroupSetId": "",
		"MasterQuestType":       firstQType,
		"WeeklySkipCount":       0,
	}

	var payload map[string]any
	switch p {
	case "quest/skip_daily":
		payload = map[string]any{"result": map[string]any{
			"quest_result_temp":             qResTemp,
			"daily_reward_received_list":    dailyRecList,
			"user_quest_list":               userQuestList,
			"achievement_list":              []any{},
			"trial_list":                    []any{},
			"user_data":                     ud,
			"player_all_asset":              pa,
			"mission_progress_list":         missionProg,
			"guild_internal_data":           gid,
			"limited_mission_progress_list": []any{},
			"WeeklySkipQuestList":           []any{},
			"auto_sell_item_list":           []any{},
		}}
	case "quest/skip_tower_quest":
		payload = map[string]any{"result": map[string]any{
			"quest_result_temp":             qResTemp,
			"items":                         itemsObj,
			"userData":                      ud,
			"userQuestList":                 userQuestList,
			"TowerQuestRecord":              towerRec,
			"MissionProgressList":           missionProg,
			"limited_mission_progress_list": []any{},
		}}
	default:
		// quest/skip and quest/skip_sub_quest_bulk
		payload = map[string]any{"result": map[string]any{
			"quest_result_temp":             qResTemp,
			"daily_reward_received":         dailyRecObj,
			"player_all_asset":              pa,
			"userQuest":                     userQuestObj,
			"AchievementList":               []any{},
			"TrialList":                     []any{},
			"MissionProgressList":           missionProg,
			"UserData":                      ud,
			"userData":                      ud,
			"items":                         itemsObj,
			"userQuestList":                 userQuestList,
			"TowerQuestRecord":              towerRec,
			"guild_internal_data":           gid,
			"limited_mission_progress_list": []any{},
			"InvasionQuestSlot":             gs.buildInvasionQuestSlotsLocked(),
			"WeeklySkipQuest":               weeklyObj,
			"WeeklySkipQuestList":           []any{},
			"auto_sell_item_list":           []any{},
		}}
	}
	raw, _ := marshalJSONLocked(payload)
	gs.mu.Unlock()
	writeRawJSON(w, 200, raw)
	gs.addLog(r.Method, r.URL.Path, 200)
}

func (gs *GameState) handleStoryConfirm(w http.ResponseWriter, r *http.Request) {
	gs.mu.RLock()
	var stories any
	if res := gs.resultMapReadLocked(); res != nil {
		stories = res["UserCharacterStoryList"]
	}
	if stories == nil {
		stories = []any{}
	}
	raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
		"UserCharacterStoryList": stories,
	}})
	gs.mu.RUnlock()
	writeRawJSON(w, 200, raw)
	gs.addLog(r.Method, "/v1/story/confirm", 200)
}

func (gs *GameState) handleStoryRead(w http.ResponseWriter, r *http.Request) {
	body := readJSONBody(r)
	storyID := strField(body, "story_id", "storyId", "StoryId")
	cid := strField(body, "master_character_id", "characterId", "MasterCharacterId")
	gs.mu.Lock()
	res := gs.resultMapLocked()
	arr, _ := res["UserCharacterStoryList"].([]any)
	nextID := 850001
	if cand := 850000 + len(arr) + 1; cand > nextID {
		nextID = cand
	}
	for _, it := range arr {
		if m, ok := it.(map[string]any); ok {
			if id := toInt(m["Id"], 0); id >= nextID {
				nextID = id + 1
			}
		}
	}
	entry := map[string]any{
		"Id":                nextID,
		"PlayerAccountId":   100001,
		"MasterCharacterId": cid,
		"StoryId":           storyID,
		"IsRead":            true,
		"IsConfirmed":       true,
	}
	if arr != nil {
		found := false
		for _, it := range arr {
			if m, ok := it.(map[string]any); ok && m["StoryId"] == storyID {
				m["IsRead"] = true
				m["IsConfirmed"] = true
				entry = m
				found = true
				break
			}
		}
		if !found && storyID != "" {
			res["UserCharacterStoryList"] = append(arr, entry)
		}
	} else if storyID != "" {
		res["UserCharacterStoryList"] = []any{entry}
	}
	_ = gs.saveUserDataLocked()
	pa := gs.buildPlayerAllAssetLocked()
	raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
		"CharacterStory":                entry,
		"player_all_asset":              pa,
		"limited_mission_progress_list": []any{},
	}})
	gs.mu.Unlock()

	writeRawJSON(w, 200, raw)
	gs.addLog(r.Method, "/v1/story/read", 200)
}

// sanitizeMyPageIDList normalizes a UserMyPageBackgroundList field update.
// Returns (cleaned, provided): provided is false when input is missing, empty string, or empty array
// (Unity sends [] for fields that were not changed). Entries equal to "none" or "" are filtered out.
func sanitizeMyPageIDList(v any) ([]any, bool) {
	switch tv := v.(type) {
	case []any:
		if len(tv) == 0 {
			return nil, false
		}
		out := make([]any, 0, len(tv))
		for _, it := range tv {
			s, ok := it.(string)
			if !ok {
				continue
			}
			s = strings.TrimSpace(s)
			if s == "" || s == "none" {
				continue
			}
			out = append(out, s)
		}
		return out, true
	case []string:
		if len(tv) == 0 {
			return nil, false
		}
		out := make([]any, 0, len(tv))
		for _, s := range tv {
			s = strings.TrimSpace(s)
			if s == "" || s == "none" {
				continue
			}
			out = append(out, s)
		}
		return out, true
	case string:
		s := strings.TrimSpace(tv)
		if s == "" {
			return nil, false
		}
		if s == "none" {
			return []any{}, true
		}
		return []any{s}, true
	default:
		return nil, false
	}
}

func hasNonEmptyMyPageID(v any) bool {
	cleaned, provided := sanitizeMyPageIDList(v)
	return provided && len(cleaned) > 0
}

func extractPlayerNameField(body map[string]any) (string, bool) {
	keys := []string{"playerName", "player_name", "alterName", "name"}
	for _, k := range keys {
		if v, ok := body[k]; ok {
			if s, okStr := v.(string); okStr {
				if t := strings.TrimSpace(s); t != "" {
					return t, true
				}
			}
		}
	}
	for _, k := range keys {
		if _, ok := body[k]; ok {
			return "", true
		}
	}
	return "", false
}

func (gs *GameState) handleCreatePlayerAccount(w http.ResponseWriter, r *http.Request, p string) {
	body := readJSONBody(r)
	trimmedName, nameProvided := extractPlayerNameField(body)
	if nameProvided && trimmedName == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "EMPTY_PLAYER_NAME"})
		gs.addLog(r.Method, "/v1/"+p, http.StatusBadRequest)
		return
	}
	if trimmedName != "" {
		gs.mu.Lock()
		res := gs.resultMapLocked()
		ud, _ := res["UserData"].(map[string]any)
		if ud == nil {
			ud = map[string]any{}
			res["UserData"] = ud
		}
		ud["name"] = trimmedName
		res["offline_custom_player_name"] = true
		delete(res, "offline_needs_player_name")
		gs.refreshActiveSlotSummaryLocked()
		_ = gs.saveUserDataLocked()
		_ = gs.saveSlotsIndexLocked()
		gs.mu.Unlock()
	}
	writeJSON(w, 200, map[string]any{"result": map[string]any{
		"playerId":                "100001",
		"applicationUserPassword": "offline-password-v600",
		"session":                 "offline-session-v600",
	}})
	gs.addLog(r.Method, "/v1/"+p, 200)
}

func (gs *GameState) handleUserProfileUpdate(w http.ResponseWriter, r *http.Request, p string) {
	body := readJSONBody(r)
	gs.mu.Lock()
	res := gs.resultMapLocked()
	ud, _ := res["UserData"].(map[string]any)
	newName := ""
	newMsg := ""
	nameUpdated := false
	if ud != nil {
		switch p {
		case "user/change_player_name", "user/change_name":
			if n := strings.TrimSpace(strField(body, "alterName", "name", "player_name", "playerName")); n != "" {
				ud["name"] = n
				res["offline_custom_player_name"] = true
				delete(res, "offline_needs_player_name")
				nameUpdated = true
			}
			newName = strField(ud, "name")
		case "user/change_player_message":
			if v, exists := body["player_message"]; exists {
				if s, ok := v.(string); ok {
					ud["profileMessage"] = s
				}
			} else if m := strField(body, "message", "profileMessage", "profile_message"); m != "" {
				ud["profileMessage"] = m
			}
			newMsg = strField(ud, "profileMessage")
		case "user/change_profile_character_frame":
			if ch := strField(body, "master_character_id", "profileCharacterMasterId", "character_id"); ch != "" {
				ud["profileCharacterMasterId"] = ch
			}
			if f := strField(body, "master_item_id", "frame_id", "profileFrameMasterId"); f != "" {
				ud["profileFrameMasterId"] = f
			}
		case "user/change_mypage_background":
			// Exact ChangeMyPageBackgroundApi+TemporaryParameter contract: {background_id, still_id, story_id, bgm_id} arrays.
			// Unity sends [] for unchanged fields and ["none"] to clear a field, so empty inputs must preserve existing values.
			bgMap, _ := res["UserMyPageBackgroundList"].(map[string]any)
			if bgMap == nil {
				bgMap = map[string]any{
					"background_id": []any{"Item_MyPageBackground_0000"},
					"still_id":      []any{},
					"story_id":      []any{},
					"bgm_id":        []any{},
				}
				res["UserMyPageBackgroundList"] = bgMap
			}
			setStill := false
			setStory := false
			for _, k := range []string{"background_id", "still_id", "story_id", "bgm_id"} {
				cleaned, provided := sanitizeMyPageIDList(body[k])
				if !provided {
					continue
				}
				bgMap[k] = cleaned
				if k == "still_id" && len(cleaned) > 0 {
					setStill = true
				} else if k == "story_id" && len(cleaned) > 0 {
					setStory = true
				}
			}
			// SaveMyPageMemoryItemId and SaveMyPageClimaxStoryIdList clear the opposite list locally
			// and send [] (not ["none"]) on the wire; enforce mutual exclusion so stale Story never
			// shadows a newly selected Still on reload (MissionBehaviour checks climaxList first).
			if setStill && !setStory {
				bgMap["story_id"] = []any{}
			} else if setStory && !setStill {
				bgMap["still_id"] = []any{}
			}
			if !hasNonEmptyMyPageID(bgMap["background_id"]) && !hasNonEmptyMyPageID(bgMap["still_id"]) && !hasNonEmptyMyPageID(bgMap["story_id"]) {
				bgMap["background_id"] = []any{"Item_MyPageBackground_0000"}
			}
		case "user/recover_stamina":
			ud["stamina"] = 9999
		}
	}
	var lastQ map[string]any
	pendingAch := []any{}
	pendingTri := []any{}
	pendingUnlocks := []int{}
	if p == "user/update_user_data" {
		gs.enforceInfiniteCapsLocked()
		lastQ = gs.LastClearedQuest
		if len(gs.PendingAchievements) > 0 {
			pendingAch = gs.PendingAchievements
		}
		if len(gs.PendingTrials) > 0 {
			pendingTri = gs.PendingTrials
		}
		if len(gs.PendingUnlocks) > 0 {
			pendingUnlocks = gs.PendingUnlocks
		}
		gs.LastClearedQuest = nil
		gs.PendingAchievements = nil
		gs.PendingTrials = nil
		gs.PendingUnlocks = nil
	}
	if nameUpdated {
		gs.refreshActiveSlotSummaryLocked()
	}
	_ = gs.saveUserDataLocked()
	if nameUpdated {
		_ = gs.saveSlotsIndexLocked()
	}

	var payload map[string]any
	switch p {
	case "user/change_player_name", "user/change_name":
		payload = map[string]any{"result": map[string]any{
			"alterName": newName,
			"userData":  ud,
		}}
	case "user/change_player_message":
		payload = map[string]any{"result": map[string]any{
			"player_message": newMsg,
			"userData":       ud,
		}}
	case "user/change_profile_character_frame":
		payload = map[string]any{"result": map[string]any{
			"userData":                      ud,
			"MissionProgressList":           []any{},
			"limited_mission_progress_list": []any{},
		}}
	case "user/recover_stamina":
		payload = map[string]any{"result": map[string]any{
			"userData":       ud,
			"PayGemAmount":   0,
			"NoPayGemAmount": 0,
			"ItemMasterId":   strField(body, "RecoveryItemType"),
			"ItemAmount":     0,
		}}
	default:
		// user/update_user_data & user/change_mypage_background
		if lastQ == nil {
			lastQ = map[string]any{
				"MasterQuestId":     "",
				"MasterQuestType":   0,
				"TotalClearCount":   0,
				"DailyClearCount":   0,
				"DailySkipCount":    0,
				"DailyItemUseCount": 0,
			}
		}
		payload = map[string]any{"result": map[string]any{
			"quest":                         lastQ,
			"UserData":                      ud,
			"userData":                      ud,
			"InvasionQuestSlot":             gs.buildInvasionQuestSlotsLocked(),
			"achievementList":               pendingAch,
			"trialList":                     pendingTri,
			"unlock_content_list":           pendingUnlocks,
			"MissionProgressList":           []any{},
			"limited_mission_progress_list": []any{},
			"fragmentReceiveCountIncrease":  map[string]any{"increased_count": 0},
		}}
	}
	raw, _ := marshalJSONLocked(payload)
	gs.mu.Unlock()
	writeRawJSON(w, 200, raw)
	gs.addLog(r.Method, "/v1/"+p, 200)
}

func (gs *GameState) recordQuestClearLocked(qid string, qtype int) {
	res := gs.resultMapLocked()
	arr, _ := res["UserQuestList"].([]any)
	for _, it := range arr {
		if m, ok := it.(map[string]any); ok && m["MasterQuestId"] == qid {
			if qtype > 0 {
				m["MasterQuestType"] = qtype
			}
			m["TotalClearCount"] = toInt(m["TotalClearCount"], 0) + 1
			return
		}
	}
	res["UserQuestList"] = append(arr, map[string]any{
		"MasterQuestId":     qid,
		"MasterQuestType":   qtype,
		"TotalClearCount":   1,
		"DailyClearCount":   1,
		"DailySkipCount":    0,
		"DailyItemUseCount": 0,
	})
}

func (gs *GameState) addMainCharLocked(cid string) {
	res := gs.resultMapLocked()
	cl, _ := res["CharacterList"].(map[string]any)
	if cl == nil {
		return
	}
	arr, _ := cl["mainCharacterList"].([]any)
	_, _, rar := gs.charCatalogEntryLocked(cid)
	ch := map[string]any{
		"id":                  10000 + len(arr),
		"player_account_id":   100001,
		"master_character_id": cid,
		"master_status_code":  "ユーザ用1",
		"level":               1,
		"exp":                 0,
		"DateOfAcquisition":   time.Now().Unix(),
		"break_limit":         initialStarForRarity(rar),
		"favorability_level":  1,
		"favorability_exp":    0,
		"class_level":         0,
		"is_new":              true,
		"battle_join_count":   0,
		"skill_cost_limit":    5,
	}
	gs.recalcCharStatusLocked(ch, false)
	cl["mainCharacterList"] = append(arr, ch)
	gs.ensureInitialSkillsLocked(cid)
}

func (gs *GameState) addSupportCharLocked(cid string) {
	res := gs.resultMapLocked()
	cl, _ := res["CharacterList"].(map[string]any)
	if cl == nil {
		return
	}
	arr, _ := cl["supportCharacterList"].([]any)
	_, _, rar := gs.charCatalogEntryLocked(cid)
	ch := map[string]any{
		"id":                              20000 + len(arr),
		"player_account_id":               100001,
		"master_character_id":             cid,
		"LinkedCharacterType":             0,
		"LinkedCharacterId":               "",
		"master_status_code":              "ユーザ用サポート1",
		"level":                           1,
		"exp":                             0,
		"break_limit":                     initialStarForRarity(rar),
		"DateOfAcquisition":               time.Now().Unix(),
		"favorability_level":              1,
		"favorability_exp":                0,
		"class_level":                     0,
		"is_new":                          true,
		"battle_join_count":               0,
		"additional_link_soldier_type_list": []any{},
	}
	gs.recalcCharStatusLocked(ch, true)
	cl["supportCharacterList"] = append(arr, ch)
	gs.ensureInitialSkillsLocked(cid)
}

func emptyPlayerAllAsset() map[string]any {
	return map[string]any{
		"MainCharacter":      []any{},
		"MainCharacterSkill": []any{},
		"SupportCharacter":   []any{},
		"AllItemList":        []any{},
		"amulet_list":        []any{},
		"EquipmentList":      []any{},
	}
}

func (gs *GameState) buildPlayerAllAssetLocked() map[string]any {
	res := gs.resultMapReadLocked()
	out := emptyPlayerAllAsset()
	if res == nil {
		return out
	}
	if cl, ok := res["CharacterList"].(map[string]any); ok {
		if v, ok := cl["mainCharacterList"]; ok {
			out["MainCharacter"] = v
		}
		if v, ok := cl["supportCharacterList"]; ok {
			out["SupportCharacter"] = v
		}
	}
	if v, ok := res["SetSkillList"]; ok {
		out["MainCharacterSkill"] = v
	}
	if il, ok := res["ItemList"].(map[string]any); ok {
		if v, ok := il["AllItemList"]; ok {
			out["AllItemList"] = v
		}
		if v, ok := il["amulet_list"]; ok {
			out["amulet_list"] = v
		}
		if v, ok := il["EquipmentList"]; ok {
			out["EquipmentList"] = v
		}
	}
	return out
}

// --- Wave 1B helpers: campaign drops, daily limits, login bonus & present box ---

func ensureSliceCopy(m map[string]any, key string) []any {
	if m == nil {
		return []any{}
	}
	arr, ok := m[key].([]any)
	if !ok || len(arr) == 0 {
		return []any{}
	}
	out := make([]any, len(arr))
	copy(out, arr)
	return out
}

func (gs *GameState) syncLoginBonusStateLocked(now time.Time) {
	_ = now
	res := gs.resultMapLocked()
	lbc, _ := gs.Catalog["login_bonus_catalog"].(map[string]any)
	if lbc == nil {
		return
	}
	permRaw, _ := lbc["permanent_ids"].([]any)
	if len(permRaw) == 0 {
		return
	}
	arr, _ := res["UserLoginBonusList"].([]any)
	seen := map[string]bool{}
	for _, it := range arr {
		if m, ok := it.(map[string]any); ok {
			if gid := strField(m, "login_bonus_group_id"); gid != "" {
				seen[gid] = true
			}
		}
	}
	for _, v := range permRaw {
		gid, _ := v.(string)
		if gid == "" || seen[gid] {
			continue
		}
		arr = append(arr, map[string]any{
			"login_bonus_group_id": gid,
			"day_progress":         0,
			"last_received":        int64(0),
		})
		seen[gid] = true
	}
	res["UserLoginBonusList"] = arr
}

// resolveQuestDropWithCampaignLocked resolves dropRewardID once and applies QuestCampaign drop
// multiplier strictly to non-character, non-unique-equipment/amulet item quantities.
func (gs *GameState) resolveQuestDropWithCampaignLocked(dropRewardID string, dropMul int) []any {
	base := gs.resolveRewardIDLocked(dropRewardID, 1)
	if dropMul <= 1 || len(base) == 0 {
		return base
	}
	extraMul := dropMul - 1
	out := make([]any, 0, len(base))
	for _, it := range base {
		m, ok := it.(map[string]any)
		if !ok {
			out = append(out, it)
			continue
		}
		st := toInt(m["sheet_type"], 1)
		mid := strField(m, "master_id")
		amt := toInt(m["amount"], 0)
		isUnique := st == 2 || st == 3 ||
			strings.HasPrefix(mid, "Ch") ||
			strings.HasPrefix(mid, "Item_Equipment_") ||
			strings.HasPrefix(mid, "Equip_") ||
			strings.HasPrefix(mid, "Equipment_") ||
			strings.HasPrefix(mid, "Item_Amulet_")
		if !isUnique && mid != "" && amt > 0 {
			gs.grantItemFormatLocked(st, mid, amt*extraMul)
			cp := map[string]any{}
			for k, v := range m {
				cp[k] = v
			}
			cp["amount"] = amt * dropMul
			out = append(out, cp)
		} else {
			out = append(out, m)
		}
	}
	return out
}

func isEventTicketItemID(mid string) bool {
	low := strings.ToLower(mid)
	return strings.HasPrefix(low, "item_eventticket_") || strings.HasPrefix(low, "item_re_eventticket")
}

func filterEventTicketDrops(lists ...[]any) []any {
	var items []map[string]any
	for _, lst := range lists {
		for _, it := range lst {
			m, ok := it.(map[string]any)
			if !ok {
				continue
			}
			if isEventTicketItemID(strField(m, "master_id")) {
				items = append(items, m)
			}
		}
	}
	if len(items) == 0 {
		return []any{}
	}
	return mergeItemFormats(items)
}

func matchQuestGroupSetID(qGroupID, qid, target string) bool {
	if target == "" {
		return false
	}
	nt := strings.ToLower(strings.ReplaceAll(target, "_group_", "_"))
	for _, cand := range []string{qGroupID, qid} {
		if cand == "" {
			continue
		}
		nc := strings.ToLower(strings.ReplaceAll(cand, "_group_", "_"))
		if nc == nt || strings.HasPrefix(nc, nt+"_") {
			return true
		}
	}
	return false
}

func (gs *GameState) dailyRewardLimitAndGroupSetLocked(qid string, qtype int, qGroupID string) (string, int, bool) {
	gr, _ := gs.Catalog["growth_rules"].(map[string]any)
	qdl, _ := gr["quest_daily_limits"].(map[string]any)
	rows, _ := qdl["daily_rewards"].([]any)
	for _, raw := range rows {
		rm, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if toInt(rm["quest_type"], 0) != qtype {
			continue
		}
		if endAt := strField(rm, "end_at"); endAt != "" && endAt < "2026-01-01" {
			continue
		}
		baseLim := toInt(rm["daily_reward_limit"], 0)
		if baseLim <= 0 {
			continue
		}
		targets, _ := rm["target_quest_group_set_ids"].([]any)
		matched := ""
		for _, tv := range targets {
			ts, _ := tv.(string)
			if matchQuestGroupSetID(qGroupID, qid, ts) {
				matched = ts
				break
			}
		}
		if matched == "" {
			continue
		}
		bonus := 0
		if qtype == 4 { // SP quest campaign 418 (+1)
			bonus = activeCampaignValue(gs.Catalog, "quest", "418", 1)
		} else if qtype == 10 { // Master quest campaign 419 (+1)
			bonus = activeCampaignValue(gs.Catalog, "quest", "419", 1)
		}
		return matched, baseLim + bonus, true
	}
	if qGroupID != "" {
		return qGroupID, 0, false
	}
	return qid, 0, false
}

func (gs *GameState) dailyClearLimitLocked(qid string, qtype int, qGroupID string) (int, bool) {
	gr, _ := gs.Catalog["growth_rules"].(map[string]any)
	qdl, _ := gr["quest_daily_limits"].(map[string]any)
	rows, _ := qdl["clear_limits"].([]any)
	for _, raw := range rows {
		rm, ok := raw.(map[string]any)
		if !ok || rm["is_limit"] != true {
			continue
		}
		lim := toInt(rm["daily_group_set_clear_limit"], 0)
		if lim <= 0 {
			continue
		}
		targets, _ := rm["target_quest_group_set_ids"].([]any)
		isCharaRule := false
		matched := false
		for _, tv := range targets {
			ts, _ := tv.(string)
			if ts == "CHA_001" {
				isCharaRule = true
			}
			if matchQuestGroupSetID(qGroupID, qid, ts) {
				matched = true
				break
			}
		}
		if matched || (isCharaRule && (qtype == 5 || strings.HasPrefix(qid, "Character_"))) {
			return lim, true
		}
		if len(targets) == 0 && toInt(rm["quest_type"], 0) == qtype {
			return lim, true
		}
	}
	return 0, false
}

func (gs *GameState) dailyRewardReceivedCountLocked(groupSetID string) int {
	if groupSetID == "" {
		return 0
	}
	res := gs.resultMapReadLocked()
	if res == nil {
		return 0
	}
	arr, _ := res["daily_reward_received_list"].([]any)
	for _, it := range arr {
		if m, ok := it.(map[string]any); ok && strField(m, "quest_group_set_id") == groupSetID {
			return toInt(m["daily_reward_received_count"], 0)
		}
	}
	return 0
}

func (gs *GameState) incrementDailyRewardReceivedLocked(groupSetID string, delta int) map[string]any {
	res := gs.resultMapLocked()
	arr, _ := res["daily_reward_received_list"].([]any)
	for _, it := range arr {
		if m, ok := it.(map[string]any); ok && strField(m, "quest_group_set_id") == groupSetID {
			m["daily_reward_received_count"] = toInt(m["daily_reward_received_count"], 0) + delta
			return m
		}
	}
	entry := map[string]any{
		"quest_group_set_id":          groupSetID,
		"daily_reward_received_count": delta,
	}
	res["daily_reward_received_list"] = append(arr, entry)
	return entry
}

func (gs *GameState) questTotalAndDailyClearLocked(qid string) (int, int) {
	if qid == "" {
		return 0, 0
	}
	res := gs.resultMapReadLocked()
	if res == nil {
		return 0, 0
	}
	uqs, _ := res["UserQuestList"].([]any)
	for _, it := range uqs {
		if m, ok := it.(map[string]any); ok && strField(m, "MasterQuestId") == qid {
			return toInt(m["TotalClearCount"], 0), toInt(m["DailyClearCount"], 0)
		}
	}
	return 0, 0
}

func (gs *GameState) abyssalMazeCoinAmountLocked(qid string) int {
	if gr, ok := gs.Catalog["growth_rules"].(map[string]any); ok {
		if coins, ok := gr["abyssal_maze_coins"].(map[string]any); ok {
			if v := toInt(coins[qid], 0); v > 0 {
				return v
			}
		}
	}
	return 100
}
