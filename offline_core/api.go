package offlinecore

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"os"
	"path/filepath"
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

	case p == "master_data/get_version":
		gs.mu.RLock()
		lang := gs.langKey(gs.Cfg.Language)
		guid := "60000000-0000-4000-8000-000000000001"
		if m, ok := gs.MasterMeta.Languages[lang]; ok && m.GUID != "" {
			guid = m.GUID
		}
		gs.mu.RUnlock()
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

	case p == "gacha/select_character":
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

	case strings.HasPrefix(p, "quest/skip") || p == "quest/sub_quest_skip_filter":
		gs.handleQuestSkip(w, r)
		return

	case p == "adventure/read":
		body := readJSONBody(r)
		gid := strField(body, "master_quest_group_id", "quest_group_id")
		writeJSON(w, 200, map[string]any{"result": map[string]any{
			"adventure_read": map[string]any{
				"id":                    "adv_" + gid,
				"player_account_id":     100001,
				"master_quest_group_id": gid,
			},
		}})
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case p == "story/confirm":
		gs.handleStoryConfirm(w, r)
		return

	case p == "story/read":
		gs.handleStoryRead(w, r)
		return

	case strings.HasPrefix(p, "character/"):
		gs.handleCharacterMutationV2(w, r, p)
		return

	case strings.HasPrefix(p, "user/change_") || p == "user/update_user_data" || p == "user/recover_stamina":
		gs.handleUserProfileUpdate(w, r, p)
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
		gs.mu.RLock()
		pa := gs.buildPlayerAllAssetLocked()
		gs.mu.RUnlock()
		writeJSON(w, 200, map[string]any{"result": map[string]any{
			"player_all_asset": pa,
			"PresentList":      []any{},
		}})
		gs.addLog(r.Method, "/v1/"+p, 200)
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

	case strings.HasPrefix(p, "mission/") || strings.HasPrefix(p, "login_bonus/"):
		gs.mu.RLock()
		pa := gs.buildPlayerAllAssetLocked()
		ud := gs.resultMapLocked()["UserData"]
		gs.mu.RUnlock()
		writeJSON(w, 200, map[string]any{"result": map[string]any{
			"player_all_asset":              pa,
			"userData":                      ud,
			"MissionProgressList":           []any{},
			"limited_mission_progress_list": []any{},
		}})
		gs.addLog(r.Method, "/v1/"+p, 200)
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

func (gs *GameState) handleGachaProvidingRatio(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	tid := q.Get("first_table_id")
	if tid == "" {
		tid = q.Get("gacha_group_id")
	}
	if tid != "" {
		cands := []string{
			filepath.Join(gs.ArchiveDir, "server_data", "live_api_captures", "gacha_ratios", tid+".json"),
			filepath.Join(gs.ArchiveDir, "server_data", "live_api_captures", "gacha_ratios", "select_"+tid+".json"),
		}
		for _, c := range cands {
			if b, err := os.ReadFile(c); err == nil {
				writeRawJSON(w, 200, b)
				gs.addLog(r.Method, r.URL.Path, 200)
				return
			}
		}
	}
	writeJSON(w, 200, map[string]any{"result": map[string]any{
		"providing_ratio_list": []any{},
	}})
	gs.addLog(r.Method, r.URL.Path, 200)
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
		if gs.Cfg.UnlimitedStamina {
			ud["stamina"] = 9999
		}
	}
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
	writeJSON(w, 200, map[string]any{"result": map[string]any{
		"UserAssetGachaGroupList":          []any{},
		"UserAssetBoxGachaGroupList":       []any{},
		"UserAssetSelectPickCharacterList": []any{},
		"isGachaPeriod":                    true,
	}})
	gs.addLog(r.Method, "/v1/gacha/list", 200)
}

func (gs *GameState) handleGachaRoll(w http.ResponseWriter, r *http.Request) {
	body := readJSONBody(r)
	groupID := strField(body, "gachaGroupId", "gacha_group_id", "GachaGroupId")
	gachaID := strField(body, "gachaId", "gacha_id", "GachaId")
	buttonID := strField(body, "buttonId", "button_id", "ButtonId")
	appearNum := intField(body, 1, "appearNumber", "appear_number", "AppearNumber")
	count := 10
	if strings.Contains(buttonID, "1回") || strings.Contains(strings.ToLower(buttonID), "single") || strings.HasSuffix(buttonID, "_1") {
		count = 1
	}

	gs.mu.Lock()
	mainMap, _ := gs.Catalog["main_chars"].(map[string]any)
	suppMap, _ := gs.Catalog["support_chars"].(map[string]any)

	mainIDs := make([]string, 0, len(mainMap))
	for k := range mainMap {
		mainIDs = append(mainIDs, k)
	}
	suppIDs := make([]string, 0, len(suppMap))
	for k := range suppMap {
		suppIDs = append(suppIDs, k)
	}

	// Build owned set to determine IsNew accurately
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

	emissions := make([]map[string]any, 0, count)
	hasPickup := false
	for i := 0; i < count; i++ {
		// 70% main character, 30% support character
		isMain := len(mainIDs) > 0 && (len(suppIDs) == 0 || rand.Intn(10) < 7)
		var cid string
		var sheetType int
		var isNew bool
		if isMain {
			cid = mainIDs[rand.Intn(len(mainIDs))]
			sheetType = 2 // Main character
			isNew = !ownedMain[cid]
			if isNew {
				ownedMain[cid] = true
				gs.addMainCharLocked(cid)
			}
		} else if len(suppIDs) > 0 {
			cid = suppIDs[rand.Intn(len(suppIDs))]
			sheetType = 3 // Support character
			isNew = !ownedSupp[cid]
			if isNew {
				ownedSupp[cid] = true
				gs.addSupportCharLocked(cid)
			}
		}
		if i == count-1 {
			hasPickup = true
		}
		emissions = append(emissions, map[string]any{
			"SheetType":            sheetType,
			"ItemId":               cid,
			"Value":                1,
			"IsNew":                isNew,
			"EquipmentUserAssetId": 0,
		})
	}

	gs.GachaHist = append([]any{map[string]any{
		"gachaGroupId": groupID,
		"gachaId":      gachaID,
		"rollTime":     time.Now().Unix(),
		"emissions":    emissions,
	}}, gs.GachaHist...)
	if len(gs.GachaHist) > 50 {
		gs.GachaHist = gs.GachaHist[:50]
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
	stamina := 9999
	addRankExp := 100
	addCharaExp := 200
	addGold := 1000
	costStam := 0
	if qmap, ok := gs.Catalog["quests"].(map[string]any); ok {
		if qe, ok := qmap[qid].(map[string]any); ok {
			if v := toInt(qe["player_exp"], 0); v > 0 {
				addRankExp = v
			}
			if v := toInt(qe["chara_exp"], 0); v > 0 {
				addCharaExp = v
			}
			if v := toInt(qe["gold"], 0); v > 0 {
				addGold = v
			}
			costStam = toInt(qe["stamina"], 0)
		}
	}
	beforeLv, beforeExp, beforeStam := level, exp, stamina
	masterRank := 0
	if ud != nil {
		beforeLv = toInt(ud["level"], 1)
		beforeExp = toInt(ud["exp"], 0)
		beforeStam = toInt(ud["stamina"], 100)
		masterRank = toInt(ud["master_rank"], 0)
		level, exp, stamina = beforeLv, beforeExp, beforeStam
		if level < 100 && masterRank == 0 {
			exp += addRankExp
			for exp >= level*500 && level < 100 {
				exp -= level * 500
				level++
			}
			ud["level"] = level
			ud["exp"] = exp
		} else {
			// Max user rank (or Master Rank active): ExpGauge is inactive, so client must skip UserRankUpDirecting.
			addRankExp = 0
		}
		if !gs.Cfg.UnlimitedStamina && costStam > 0 {
			stamina -= costStam
			if stamina < 0 {
				stamina = 0
			}
			ud["stamina"] = stamina
		}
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
	charaExpList := make([]any, 0, len(mainIDs)+len(suppIDs))
	updatedMains := make([]any, 0)
	updatedSupps := make([]any, 0)
	seenCID := map[string]bool{}
	anyCharaGainedExp := false
	baseMaxCharaLv := 100 + masterRank
	if baseMaxCharaLv < 100 {
		baseMaxCharaLv = 100
	}
	processChara := func(cid string, isMain bool) {
		if cid == "" || seenCID[cid] {
			return
		}
		seenCID[cid] = true
		var ch map[string]any
		if isMain {
			ch = mainLookup[cid]
			if ch == nil {
				ch = suppLookup[cid]
			}
		} else {
			ch = suppLookup[cid]
			if ch == nil {
				ch = mainLookup[cid]
			}
		}
		bLv := baseMaxCharaLv
		bExp := 0
		if ch != nil {
			bLv = toInt(ch["level"], baseMaxCharaLv)
			bExp = toInt(ch["exp"], 0)
		}
		maxLv := baseMaxCharaLv
		if bLv > maxLv {
			maxLv = bLv
		}
		aLv := bLv
		bReq := 100
		aReq := 100
		bShowExp := 0
		aShowExp := 0
		if ch != nil && bLv < maxLv && addCharaExp > 0 {
			bReq = bLv * 500
			if bReq < 100 {
				bReq = 100
			}
			bShowExp = bExp % bReq
			totalExp := bExp + addCharaExp
			curShow := bShowExp + addCharaExp
			for curShow >= aLv*500 && aLv < maxLv {
				curShow -= aLv * 500
				aLv++
			}
			aReq = aLv * 500
			if aReq < 100 {
				aReq = 100
			}
			if aLv >= maxLv {
				aShowExp = 0
			} else {
				aShowExp = curShow
			}
			ch["level"] = aLv
			ch["exp"] = totalExp
			anyCharaGainedExp = true
			if isMain {
				updatedMains = append(updatedMains, ch)
			} else {
				updatedSupps = append(updatedSupps, ch)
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

	gs.addOrIncrementItemLocked("Item_Currency_Gold", addGold)
	// Mark quest cleared if not already present
	if qid != "" {
		gs.recordQuestClearLocked(qid, qtype)
	}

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
	gs.mu.Unlock()

	qResTemp := map[string]any{
		"before_user_rank":                      beforeLv,
		"after_user_rank":                       level,
		"before_user_rank_exp":                  beforeExp,
		"after_user_rank_exp":                   exp,
		"before_need_user_rank_exp":             beforeLv * 500,
		"after_need_user_rank_exp":              level * 500,
		"before_stamina":                        beforeStam,
		"after_stamina":                         stamina,
		"add_user_rank_exp":                     addRankExp,
		"add_character_exp":                     addCharaExp,
		"character_exp_info_list":               charaExpList,
		"first_drop_list":                       []any{},
		"daily_drop_list":                       []any{},
		"normal_drop_list":                      []any{},
		"event_ticket_drop_list":                []any{},
		"achievement_total_reward_list":         []any{},
		"gold_quest_defeated_enemy_reward_list": []any{},
		"exp_to_gold_list":                      []any{},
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
	if guildExResult != nil {
		qResTemp["guild_quest_ex_result_info"] = guildExResult
	}
	outRes := map[string]any{
		"quest_result_temp":                   qResTemp,
		"mainCharacterList":                   updatedMains,
		"supportCharacterList":                updatedSupps,
		"userData":                            ud,
		"player_all_asset":                    pa,
		"userQuestTreasureBox":                []any{},
		"InvasionQuestSlot":                   []any{},
		"MissionProgressList":                 []any{},
		"battle_formation_list":               []any{},
		"justReleasedQuestGroupId":            "",
		"limited_mission_progress_list":       []any{},
		"abyssal_maze_selectable_door_list":   abyssDoorsOut,
		"abyssal_maze_selectable_effect_list": abyssEffsOut,
		"abyssal_maze_cleared_battle_list":    abyssClearedOut,
		"challenge_character_list":            abyssCharsOut,
		"auto_sell_item_list":                 []any{},
	}
	if guildInternalOut != nil {
		outRes["guild_internal_data"] = guildInternalOut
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
	gs.mu.Lock()
	qtype := gs.resolveQuestTypeLocked(qid, body)
	if qid != "" {
		gs.recordQuestClearLocked(qid, qtype)
	}
	if tutStage > 0 {
		res := gs.resultMapLocked()
		if tutStage >= 4 {
			gs.grantTutorialSavePointLocked("SAVEPOINT_4")
		}
		if tutStage >= 15 {
			gs.grantTutorialSavePointLocked("SAVEPOINT_15")
		}
		isDone := (tutStage >= 17 || tutStage == 100)
		endTime := int64(0)
		if isDone {
			tutStage = 100
			endTime = time.Now().Unix()
		}
		res["TutorialProgress"] = map[string]any{"Stage": tutStage, "TutorialEndTime": endTime}
		if ud, ok := res["UserData"].(map[string]any); ok {
			ud["tutorialStage"] = tutStage
			ud["tutorialCheck"] = isDone
		}
	}
	if qid != "" || tutStage > 0 {
		_ = gs.saveUserDataLocked()
	}
	pa := gs.buildPlayerAllAssetLocked()
	gs.mu.Unlock()

	quests := []any{}
	if qid != "" {
		quests = append(quests, map[string]any{
			"MasterQuestId":     qid,
			"MasterQuestType":   qtype,
			"TotalClearCount":   1,
			"DailyClearCount":   1,
			"DailySkipCount":    0,
			"DailyItemUseCount": 0,
		})
	}
	writeJSON(w, 200, map[string]any{"result": map[string]any{
		"quests":                        quests,
		"unlock_content_list":           []any{},
		"MissionProgressList":           []any{},
		"limited_mission_progress_list": []any{},
		"player_all_asset":              pa,
		"item_format_list":              []any{},
		"present_item_format_list":      []any{},
		"first_drop_list":               []any{},
	}})
	gs.addLog(r.Method, "/v1/quest/end", 200)
}

func (gs *GameState) handleQuestSkip(w http.ResponseWriter, r *http.Request) {
	gs.mu.RLock()
	ud, _ := gs.resultMapLocked()["UserData"].(map[string]any)
	lv := 100
	exp := 120312
	stam := 9999
	if ud != nil {
		lv = toInt(ud["level"], 100)
		exp = toInt(ud["exp"], 120312)
		stam = toInt(ud["stamina"], 9999)
	}
	pa := gs.buildPlayerAllAssetLocked()
	gs.mu.RUnlock()
	writeJSON(w, 200, map[string]any{"result": map[string]any{
		"quest_result_temp": map[string]any{
			"before_user_rank":                      lv,
			"after_user_rank":                       lv,
			"before_user_rank_exp":                  exp,
			"after_user_rank_exp":                   exp,
			"before_need_user_rank_exp":             lv * 500,
			"after_need_user_rank_exp":              lv * 500,
			"before_stamina":                        stam,
			"after_stamina":                         stam,
			"add_user_rank_exp":                     0,
			"add_character_exp":                     0,
			"character_exp_info_list":               []any{},
			"first_drop_list":                       []any{},
			"daily_drop_list":                       []any{},
			"normal_drop_list":                      []any{},
			"event_ticket_drop_list":                []any{},
			"achievement_total_reward_list":         []any{},
			"gold_quest_defeated_enemy_reward_list": []any{},
			"exp_to_gold_list":                      []any{},
			"first_normal_drop_list":                []any{},
			"quest_group_clear_drop_list":           []any{},
			"quest_group_normal_clear_drop_list":    []any{},
			"stage_clear_drop_list":                 []any{},
			"before_guild_level":                    1,
			"before_guild_exp":                      0,
			"after_guild_level":                     1,
			"after_guild_exp":                       0,
			"add_guild_exp":                         0,
		},
		"UserData":                      ud,
		"userData":                      ud,
		"user_data":                     ud,
		"player_all_asset":              pa,
		"drop_item_list":                []any{},
		"MissionProgressList":           []any{},
		"mission_progress_list":         []any{},
		"limited_mission_progress_list": []any{},
		"InvasionQuestSlot":             []any{},
		"auto_sell_item_list":           []any{},
	}})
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

func (gs *GameState) handleCharacterMutation(w http.ResponseWriter, r *http.Request, p string) {
	body := readJSONBody(r)
	cid := strField(body, "master_character_id", "character_id", "characterId")
	gs.mu.Lock()
	res := gs.resultMapLocked()
	if p == "character/favorite" && cid != "" {
		res["FavoriteUserCharacter"] = map[string]any{
			"master_character_id": cid,
			"favorite_type":       intField(body, 1, "favorite_type", "type"),
		}
	} else if p == "character/engage" && cid != "" {
		if arr, ok := res["engaged_character_id_list"].([]any); ok {
			exists := false
			for _, v := range arr {
				if v == cid {
					exists = true
					break
				}
			}
			if !exists {
				res["engaged_character_id_list"] = append(arr, cid)
			}
		}
	}
	_ = gs.saveUserDataLocked()
	pa := gs.buildPlayerAllAssetLocked()
	gs.mu.Unlock()

	writeJSON(w, 200, map[string]any{"result": map[string]any{
		"player_all_asset":              pa,
		"FavoriteUserCharacter":         res["FavoriteUserCharacter"],
		"engaged_character_id_list":     res["engaged_character_id_list"],
		"MissionProgressList":           []any{},
		"limited_mission_progress_list": []any{},
	}})
	gs.addLog(r.Method, "/v1/"+p, 200)
}

func (gs *GameState) handleUserProfileUpdate(w http.ResponseWriter, r *http.Request, p string) {
	body := readJSONBody(r)
	gs.mu.Lock()
	res := gs.resultMapLocked()
	ud, _ := res["UserData"].(map[string]any)
	if ud != nil {
		if p == "user/change_player_name" || p == "user/change_name" {
			if n := strField(body, "name", "player_name", "playerName"); n != "" {
				ud["name"] = n
				res["offline_custom_player_name"] = true
			}
		} else if p == "user/change_player_message" {
			if m := strField(body, "message", "profileMessage", "profile_message"); m != "" {
				ud["profileMessage"] = m
			}
		} else if p == "user/change_profile_character_frame" {
			if f := strField(body, "frame_id", "profileFrameMasterId"); f != "" {
				ud["profileFrameMasterId"] = f
			}
		} else if p == "user/change_mypage_background" {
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
		} else if p == "user/recover_stamina" {
			ud["stamina"] = 9999
		}
	}
	_ = gs.saveUserDataLocked()
	gs.mu.Unlock()

	writeJSON(w, 200, map[string]any{"result": map[string]any{
		"UserData":                      ud,
		"userData":                      ud,
		"InvasionQuestSlot":             []any{},
		"achievementList":               []any{},
		"trialList":                     []any{},
		"unlock_content_list":           []any{},
		"MissionProgressList":           []any{},
		"limited_mission_progress_list": []any{},
		"fragmentReceiveCountIncrease":  map[string]any{"increased_count": 0},
	}})
	gs.addLog(r.Method, "/v1/"+p, 200)
}

func (gs *GameState) handleShop(w http.ResponseWriter, r *http.Request, p string) {
	gs.mu.RLock()
	pa := gs.buildPlayerAllAssetLocked()
	gs.mu.RUnlock()
	writeJSON(w, 200, map[string]any{"result": map[string]any{
		"normal_goods":                  []any{},
		"shop_stone_product":            []any{},
		"event_goods":                   []any{},
		"player_all_asset":              pa,
		"MissionProgressList":           []any{},
		"limited_mission_progress_list": []any{},
	}})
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
	ch := map[string]any{
		"id":                  10000 + len(arr),
		"player_account_id":   100001,
		"master_character_id": cid,
		"master_status_code":  "ユーザ用1",
		"level":               1,
		"exp":                 0,
		"DateOfAcquisition":   time.Now().Unix(),
		"break_limit":         1,
		"favorability_level":  1,
		"favorability_exp":    0,
		"class_level":         0,
		"is_new":              true,
		"battle_join_count":   0,
		"skill_cost_limit":    6,
	}
	gs.recalcCharStatusLocked(ch, false)
	cl["mainCharacterList"] = append(arr, ch)
}

func (gs *GameState) addSupportCharLocked(cid string) {
	res := gs.resultMapLocked()
	cl, _ := res["CharacterList"].(map[string]any)
	if cl == nil {
		return
	}
	arr, _ := cl["supportCharacterList"].([]any)
	ch := map[string]any{
		"id":                              20000 + len(arr),
		"player_account_id":               100001,
		"master_character_id":             cid,
		"LinkedCharacterType":             0,
		"LinkedCharacterId":               "",
		"master_status_code":              "ユーザ用サポート1",
		"level":                           1,
		"exp":                             0,
		"break_limit":                     1,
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
