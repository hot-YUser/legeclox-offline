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

func writeJSON(w http.ResponseWriter, status int, payload any) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(payload)
	b := buf.Bytes()
	writeCommonHeaders(w)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	w.WriteHeader(status)
	_, _ = w.Write(b)
}

func writeRawJSON(w http.ResponseWriter, status int, raw []byte) {
	writeCommonHeaders(w)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(len(raw)))
	w.WriteHeader(status)
	_, _ = w.Write(raw)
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
		writeJSON(w, 200, map[string]any{"result": map[string]any{
			"idToken":     "offline-id-token-v600",
			"accessToken": "offline-access-token-v600",
		}})
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case strings.HasPrefix(p, "user/link_") ||
		strings.HasPrefix(p, "user/create_player_account") ||
		strings.HasPrefix(p, "user/create_dmm_") ||
		p == "user/verify_app_account":
		writeJSON(w, 200, map[string]any{"result": map[string]any{
			"playerId":                "100001",
			"applicationUserPassword": "offline-password-v600",
			"session":                 "offline-session-v600",
		}})
		gs.addLog(r.Method, "/v1/"+p, 200)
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
		hist := gs.GachaHist
		gs.mu.RUnlock()
		writeJSON(w, 200, map[string]any{"result": map[string]any{"gacha_emission_history": hist}})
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
		gs.mu.RLock()
		ud := gs.resultMapLocked()["UserData"]
		gs.mu.RUnlock()
		writeJSON(w, 200, map[string]any{"result": map[string]any{
			"userData":          ud,
			"InvasionQuestSlot": []any{},
		}})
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
		gs.mu.Unlock()
		writeJSON(w, 200, map[string]any{"result": map[string]any{
			"contents_release_tutorial": arr,
		}})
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
		writeJSON(w, 200, map[string]any{"result": map[string]any{
			"presentList":        []any{},
			"presentHistoryList": []any{},
			"PresentList":        []any{},
			"PresentHistoryList": []any{},
		}})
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
		writeJSON(w, 200, map[string]any{"result": map[string]any{"InvasionQuestSlot": []any{}}})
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
		gs.mu.RUnlock()
		writeJSON(w, 200, map[string]any{"result": map[string]any{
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
	now := time.Now().Unix()
	gs.syncDefaultPlayerNameLocked()
	if ud, ok := res["UserData"].(map[string]any); ok {
		ud["loginTime"] = now
		ud["lastStaminaRecoverUnixTime"] = now
		ud["lastLoginTime"] = time.Now().Format("2006-01-02 15:04:05")
	}
	gs.enforceInfiniteCapsLocked()
	// Preserve MissionProgressList, limited_mission_progress_list, and mission_total_reward_list
	// (already marked IsAchieved=true, IsReceived=true in full_max mode) so top-left MyPage entrances
	// remain visible with 0 red dots instead of vanishing!
	if gs.Cfg.HideRedDots {
		res["UserLoginBonusList"] = []any{}
		res["friend_apply_list"] = []any{}
	}
	b, err := json.Marshal(gs.UserData)
	gs.mu.Unlock()
	if err != nil {
		writeJSON(w, 500, map[string]any{"error": err.Error()})
		return
	}
	writeRawJSON(w, 200, b)
	gs.addLog(r.Method, "/v1/user/load_user_data", 200)
}

func (gs *GameState) handleLoadMypageData(w http.ResponseWriter, r *http.Request) {
	gs.mu.Lock()
	hideDots := gs.Cfg.HideRedDots
	guildInternal := gs.buildGuildInternalDataLocked()
	gs.mu.Unlock()

	presentCount := 0
	if !hideDots {
		presentCount = 0
	}
	writeJSON(w, 200, map[string]any{"result": map[string]any{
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
	res := gs.resultMapLocked()
	selList, _ := res["UserAssetSelectPickCharacterList"].([]any)
	if selList == nil {
		selList = []any{}
	}
	uaGacha, _ := res["UserAssetGachaGroupList"].([]any)
	if uaGacha == nil {
		uaGacha = []any{}
	}
	gs.mu.RUnlock()
	writeJSON(w, 200, map[string]any{"result": map[string]any{
		"UserAssetGachaGroupList":          uaGacha,
		"UserAssetBoxGachaGroupList":       []any{},
		"UserAssetSelectPickCharacterList": selList,
		"isGachaPeriod":                    true,
	}})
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
		if ch != nil && bLv < maxLv && addCharaExp > 0 {
			ch["level"] = aLv
			ch["exp"] = aTotalExp
			ch["battle_join_count"] = toInt(ch["battle_join_count"], 0) + 1
			if aLv != bLv {
				gs.recalcCharStatusLocked(ch, isSupp)
			}
			anyCharaGainedExp = true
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
	if dropRewardID != "" {
		for _, it := range gs.resolveRewardIDLocked(dropRewardID, 1) {
			if m, ok := it.(map[string]any); ok {
				normalDropItems = append(normalDropItems, m)
			}
		}
	}
	normalDropList := mergeItemFormats(normalDropItems)
	dailyDropList := []any{}
	if dailyRewardID != "" {
		dailyDropList = gs.resolveRewardIDLocked(dailyRewardID, 1)
	}
	var eventRewardInfo map[string]any
	if qEventID != "" {
		pts := 0
		for _, it := range normalDropList {
			if m, ok := it.(map[string]any); ok && strings.HasPrefix(strField(m, "master_id"), "Item_Eventpoint_") {
				pts += toInt(m["amount"], 0)
			}
		}
		if pts == 0 {
			pts = 100
		}
		eventRewardInfo = gs.recordEventPointsLocked(qEventID, pts)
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
			"coin_add_amount":        100,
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
	gs.mu.Unlock()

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
		"event_ticket_drop_list":                []any{},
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
		"daily_reward_received":               map[string]any{"quest_group_set_id": "", "daily_reward_received_count": 0},
		"mainCharacterList":                   updatedMains,
		"supportCharacterList":                updatedSupps,
		"userData":                            ud,
		"player_all_asset":                    pa,
		"userQuestTreasureBox":                newTreasureBoxes,
		"TowerQuestRecord":                    towerRec,
		"InvasionQuestSlot":                   []any{},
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
	writeJSON(w, 200, map[string]any{"result": outRes})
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
						eventRewardInfo = gs.recordEventPointsLocked(evID, 50)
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
	}
	gs.enforceInfiniteCapsLocked()
	if (qid != "" && isClear) || tutStage > 0 {
		_ = gs.saveUserDataLocked()
	}
	pa := gs.buildPlayerAllAssetLocked()
	gs.mu.Unlock()

	writeJSON(w, 200, map[string]any{"result": map[string]any{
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
	totalRankExp := 0
	totalGold := 0
	normalDropItems := []map[string]any{}
	dailyDropItems := []map[string]any{}
	userQuestList := []any{}
	var lastUserQuest map[string]any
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
			totalRankExp += toInt(qe["player_exp"], 0) * tg.Count
			g := toInt(qe["gold"], 0) * tg.Count
			totalGold += g
			if drid := strField(qe, "drop_reward_id"); drid != "" {
				for _, it := range gs.resolveRewardIDLocked(drid, tg.Count) {
					if m, ok2 := it.(map[string]any); ok2 {
						normalDropItems = append(normalDropItems, m)
					}
				}
			}
			if dyrid := strField(qe, "daily_reward_id"); dyrid != "" {
				for _, it := range gs.resolveRewardIDLocked(dyrid, 1) {
					if m, ok2 := it.(map[string]any); ok2 {
						dailyDropItems = append(dailyDropItems, m)
					}
				}
			}
			if evID := strField(qe, "event_id"); evID != "" {
				eventRewardInfo = gs.recordEventPointsLocked(evID, 100*tg.Count)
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
	gs.mu.Unlock()

	qResTemp := map[string]any{
		"before_user_rank":                      beforeLv,
		"after_user_rank":                       afterLv,
		"before_user_rank_exp":                  beforeShowRankExp,
		"after_user_rank_exp":                   afterShowRankExp,
		"before_need_user_rank_exp":             beforeNeed,
		"after_need_user_rank_exp":              afterNeed,
		"before_stamina":                        offlineMaxStaminaCap,
		"after_stamina":                         offlineMaxStaminaCap,
		"add_user_rank_exp":                     addRankExpOut,
		"add_character_exp":                     0,
		"character_exp_info_list":               []any{},
		"first_drop_list":                       []any{},
		"daily_drop_list":                       dailyDropList,
		"normal_drop_list":                      normalDropList,
		"event_ticket_drop_list":                []any{},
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
	dailyRecObj := map[string]any{
		"quest_group_set_id":          "",
		"daily_reward_received_count": 0,
	}
	weeklyObj := map[string]any{
		"MasterQuestGroupSetId": "",
		"MasterQuestType":       firstQType,
		"WeeklySkipCount":       0,
	}

	switch p {
	case "quest/skip_daily":
		writeJSON(w, 200, map[string]any{"result": map[string]any{
			"quest_result_temp":             qResTemp,
			"daily_reward_received_list":    []any{},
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
		}})
	case "quest/skip_tower_quest":
		writeJSON(w, 200, map[string]any{"result": map[string]any{
			"quest_result_temp":             qResTemp,
			"items":                         itemsObj,
			"userData":                      ud,
			"userQuestList":                 userQuestList,
			"TowerQuestRecord":              towerRec,
			"MissionProgressList":           missionProg,
			"limited_mission_progress_list": []any{},
		}})
	default:
		// quest/skip and quest/skip_sub_quest_bulk
		writeJSON(w, 200, map[string]any{"result": map[string]any{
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
			"InvasionQuestSlot":             []any{},
			"WeeklySkipQuest":               weeklyObj,
			"WeeklySkipQuestList":           []any{},
			"auto_sell_item_list":           []any{},
		}})
	}
	gs.addLog(r.Method, r.URL.Path, 200)
}

func (gs *GameState) handleStoryConfirm(w http.ResponseWriter, r *http.Request) {
	gs.mu.RLock()
	stories := gs.resultMapLocked()["UserCharacterStoryList"]
	gs.mu.RUnlock()
	if stories == nil {
		stories = []any{}
	}
	writeJSON(w, 200, map[string]any{"result": map[string]any{
		"UserCharacterStoryList": stories,
	}})
	gs.addLog(r.Method, "/v1/story/confirm", 200)
}

func (gs *GameState) handleStoryRead(w http.ResponseWriter, r *http.Request) {
	body := readJSONBody(r)
	storyID := strField(body, "story_id", "storyId", "StoryId")
	cid := strField(body, "master_character_id", "characterId", "MasterCharacterId")
	gs.mu.Lock()
	entry := map[string]any{
		"Id":                800001,
		"PlayerAccountId":   100001,
		"MasterCharacterId": cid,
		"StoryId":           storyID,
		"IsRead":            true,
		"IsConfirmed":       true,
	}
	res := gs.resultMapLocked()
	if arr, ok := res["UserCharacterStoryList"].([]any); ok {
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
	}
	_ = gs.saveUserDataLocked()
	pa := gs.buildPlayerAllAssetLocked()
	gs.mu.Unlock()

	writeJSON(w, 200, map[string]any{"result": map[string]any{
		"CharacterStory":                entry,
		"player_all_asset":              pa,
		"limited_mission_progress_list": []any{},
	}})
	gs.addLog(r.Method, "/v1/story/read", 200)
}

func (gs *GameState) handleUserProfileUpdate(w http.ResponseWriter, r *http.Request, p string) {
	body := readJSONBody(r)
	gs.mu.Lock()
	res := gs.resultMapLocked()
	ud, _ := res["UserData"].(map[string]any)
	newName := ""
	newMsg := ""
	if ud != nil {
		switch p {
		case "user/change_player_name", "user/change_name":
			if n := strField(body, "alterName", "name", "player_name", "playerName"); n != "" {
				ud["name"] = n
				res["offline_custom_player_name"] = true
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
			// Exact ChangeMyPageBackgroundApi+TemporaryParameter contract: {background_id, still_id, story_id, bgm_id} arrays
			bgMap, _ := res["UserMyPageBackgroundList"].(map[string]any)
			if bgMap == nil {
				bgMap = map[string]any{"background_id": []any{}, "still_id": []any{}, "story_id": []any{}, "bgm_id": []any{}}
				res["UserMyPageBackgroundList"] = bgMap
			}
			for _, k := range []string{"background_id", "still_id", "story_id", "bgm_id"} {
				if arr, ok := body[k].([]any); ok {
					bgMap[k] = arr
				} else if s, ok := body[k].(string); ok && s != "" {
					bgMap[k] = []any{s}
				}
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
	_ = gs.saveUserDataLocked()
	gs.mu.Unlock()

	switch p {
	case "user/change_player_name", "user/change_name":
		writeJSON(w, 200, map[string]any{"result": map[string]any{
			"alterName": newName,
			"userData":  ud,
		}})
	case "user/change_player_message":
		writeJSON(w, 200, map[string]any{"result": map[string]any{
			"player_message": newMsg,
			"userData":       ud,
		}})
	case "user/change_profile_character_frame":
		writeJSON(w, 200, map[string]any{"result": map[string]any{
			"userData":                      ud,
			"MissionProgressList":           []any{},
			"limited_mission_progress_list": []any{},
		}})
	case "user/recover_stamina":
		writeJSON(w, 200, map[string]any{"result": map[string]any{
			"userData":       ud,
			"PayGemAmount":   0,
			"NoPayGemAmount": 0,
			"ItemMasterId":   strField(body, "RecoveryItemType"),
			"ItemAmount":     0,
		}})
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
		writeJSON(w, 200, map[string]any{"result": map[string]any{
			"quest":                         lastQ,
			"UserData":                      ud,
			"userData":                      ud,
			"InvasionQuestSlot":             []any{},
			"achievementList":               pendingAch,
			"trialList":                     pendingTri,
			"unlock_content_list":           pendingUnlocks,
			"MissionProgressList":           []any{},
			"limited_mission_progress_list": []any{},
			"fragmentReceiveCountIncrease":  map[string]any{"increased_count": 0},
		}})
	}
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
	res := gs.resultMapLocked()
	out := emptyPlayerAllAsset()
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
