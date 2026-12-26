package offlinecore

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"time"
)

// SocialBackend abstracts all Friend / Guild / Chat / Ranking APIs so the offline core
// runs self-contained locally today and can transparently proxy to a future private server
// when social_server_url or remote_server_url is configured in config.json.
type SocialBackend interface {
	HandleFriend(w http.ResponseWriter, r *http.Request, p string)
	HandleGuild(w http.ResponseWriter, r *http.Request, p string)
	HandleChat(w http.ResponseWriter, r *http.Request, p string)
	HandleRanking(w http.ResponseWriter, r *http.Request, p string)
}

func (gs *GameState) activeSocialBackend() SocialBackend {
	gs.mu.RLock()
	url := strings.TrimSpace(gs.Cfg.SocialServerURL)
	if url == "" {
		url = strings.TrimSpace(gs.Cfg.RemoteServerURL)
	}
	gs.mu.RUnlock()
	if url != "" {
		return &RemoteSocialProxy{baseURL: strings.TrimRight(url, "/"), gs: gs}
	}
	return &LocalSocialBackend{gs: gs}
}

// RemoteSocialProxy transparently forwards official client requests to a configured private server.
type RemoteSocialProxy struct {
	baseURL string
	gs      *GameState
}

func (gs *GameState) remoteServerURL() string {
	gs.mu.RLock()
	u := strings.TrimSpace(gs.Cfg.RemoteServerURL)
	gs.mu.RUnlock()
	return strings.TrimRight(u, "/")
}

// tryForwardRemote forwards a /v1/* request to baseURL. If the remote server is unreachable,
// it restores r.Body so the caller can seamlessly fall back to the local offline core.
func (gs *GameState) tryForwardRemote(w http.ResponseWriter, r *http.Request, baseURL, p string) bool {
	if err := validateExternalURL(baseURL); err != nil {
		return false
	}
	target := strings.TrimRight(baseURL, "/") + "/v1/" + strings.TrimPrefix(p, "/")
	if r.URL.RawQuery != "" {
		target += "?" + r.URL.RawQuery
	}
	var bodyBytes []byte
	if r.Body != nil {
		bodyBytes, _ = io.ReadAll(io.LimitReader(r.Body, 8<<20))
		r.Body = io.NopCloser(bytes.NewReader(bodyBytes))
	}
	req, err := http.NewRequestWithContext(r.Context(), r.Method, target, bytes.NewReader(bodyBytes))
	if err != nil {
		return false
	}
	for _, h := range []string{"Content-Type", "Authorization", "X-Id-Token", "X-Access-Token", "X-App-Version", "X-Platform"} {
		if v := r.Header.Get(h); v != "" {
			req.Header.Set(h, v)
		}
	}
	client := NewOutboundHTTPClient(15*time.Second, false)
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	writeCommonHeaders(w)
	if ct := resp.Header.Get("Content-Type"); ct != "" {
		w.Header().Set("Content-Type", ct)
	} else {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = w.Write(respBytes)
	gs.addLog(r.Method, "/v1/"+p+" [remote]", resp.StatusCode)
	return true
}

func (rp *RemoteSocialProxy) forward(w http.ResponseWriter, r *http.Request, p string) {
	if rp.gs.tryForwardRemote(w, r, rp.baseURL, p) {
		return
	}
	// Graceful fallback to LocalSocialBackend if remote private server is temporarily unreachable
	(&LocalSocialBackend{gs: rp.gs}).dispatchByPrefix(w, r, p)
}

func (rp *RemoteSocialProxy) HandleFriend(w http.ResponseWriter, r *http.Request, p string) {
	rp.forward(w, r, p)
}
func (rp *RemoteSocialProxy) HandleGuild(w http.ResponseWriter, r *http.Request, p string) {
	rp.forward(w, r, p)
}
func (rp *RemoteSocialProxy) HandleChat(w http.ResponseWriter, r *http.Request, p string) {
	rp.forward(w, r, p)
}
func (rp *RemoteSocialProxy) HandleRanking(w http.ResponseWriter, r *http.Request, p string) {
	rp.forward(w, r, p)
}

// LocalSocialBackend implements complete official IL2CPP DTO contracts locally with save persistence.
type LocalSocialBackend struct {
	gs *GameState
}

func (lb *LocalSocialBackend) dispatchByPrefix(w http.ResponseWriter, r *http.Request, p string) {
	switch {
	case strings.HasPrefix(p, "friend/"):
		lb.HandleFriend(w, r, p)
	case strings.HasPrefix(p, "guild/"):
		lb.HandleGuild(w, r, p)
	case strings.HasPrefix(p, "chat/"):
		lb.HandleChat(w, r, p)
	default:
		lb.HandleRanking(w, r, p)
	}
}

// --- Built-in deterministic offline candidate users & guilds (for realistic search/join testing) ---

func offlineCandidateUsers(now int64) []map[string]any {
	return []map[string]any{
		{
			"id":                       200001,
			"name":                     "ジャンヌ",
			"profileMessage":           "Legend Clover X Offline",
			"profileCharacterMasterId": "Ch000200102",
			"profileFrameMasterId":     "Item_PlayerIconFrame_0000",
			"level":                    100,
			"master_rank":              20,
			"loginTime":                now - 600,
			"guildId":                  200001,
		},
		{
			"id":                       200002,
			"name":                     "ミカエル",
			"profileMessage":           "Crusaders HQ",
			"profileCharacterMasterId": "Ch004900204",
			"profileFrameMasterId":     "Item_PlayerIconFrame_0000",
			"level":                    100,
			"master_rank":              20,
			"loginTime":                now - 1800,
			"guildId":                  200001,
		},
		{
			"id":                       200003,
			"name":                     "アーサー",
			"profileMessage":           "Round Table",
			"profileCharacterMasterId": "Ch000300101",
			"profileFrameMasterId":     "Item_PlayerIconFrame_0000",
			"level":                    100,
			"master_rank":              20,
			"loginTime":                now - 3600,
			"guildId":                  200002,
		},
	}
}

func defaultGuildSymbols() []any {
	return []any{
		map[string]any{"id": 1, "level": 10, "exp": 0},
		map[string]any{"id": 2, "level": 10, "exp": 0},
		map[string]any{"id": 3, "level": 10, "exp": 0},
	}
}

func offlineRecruitGuilds(now int64) []map[string]any {
	return []map[string]any{
		{
			"guild_id":            200001,
			"guild_name":          "クルセイダーズ",
			"guild_master_id":     200001,
			"guild_master_name":   "ジャンヌ",
			"guild_level":         30,
			"guild_exp":           99999,
			"joining_condition":   1, // 1 = auto-join
			"play_style":          1,
			"emblem_master_id":    1,
			"recruit_message":     "Legend Clover X Offline Guild",
			"information_message": "Welcome!",
			"last_guild_ranking":  1,
			"symbol_id":           1,
			"member_list": []any{
				map[string]any{
					"id":                          200001,
					"name":                        "ジャンヌ",
					"profile_character_master_id": "Ch000200102",
					"profile_frame_master_id":     "Item_PlayerIconFrame_0000",
					"level":                       100,
					"master_rank":                 20,
					"login_time":                  now - 600,
					"roll_master_id":              1,
					"earned_guild_exp":            50000,
				},
				map[string]any{
					"id":                          200002,
					"name":                        "ミカエル",
					"profile_character_master_id": "Ch004900204",
					"profile_frame_master_id":     "Item_PlayerIconFrame_0000",
					"level":                       100,
					"master_rank":                 20,
					"login_time":                  now - 1800,
					"roll_master_id":              2,
					"earned_guild_exp":            49999,
				},
			},
			"symbol_list": defaultGuildSymbols(),
		},
		{
			"guild_id":            200002,
			"guild_name":          "円卓の騎士団",
			"guild_master_id":     200003,
			"guild_master_name":   "アーサー",
			"guild_level":         30,
			"guild_exp":           88888,
			"joining_condition":   1,
			"play_style":          2,
			"emblem_master_id":    2,
			"recruit_message":     "Knights of the Round Table",
			"information_message": "Guild Quest Ex Practice",
			"last_guild_ranking":  2,
			"symbol_id":           2,
			"member_list": []any{
				map[string]any{
					"id":                          200003,
					"name":                        "アーサー",
					"profile_character_master_id": "Ch000300101",
					"profile_frame_master_id":     "Item_PlayerIconFrame_0000",
					"level":                       100,
					"master_rank":                 20,
					"login_time":                  now - 3600,
					"roll_master_id":              1,
					"earned_guild_exp":            88888,
				},
			},
			"symbol_list": defaultGuildSymbols(),
		},
	}
}

func (gs *GameState) socialStateLocked() map[string]any {
	res := gs.resultMapLocked()
	ss, _ := res["offline_social_state"].(map[string]any)
	if ss == nil {
		ss = map[string]any{
			"friends":       []any{},
			"requests":      []any{},
			"applied":       []any{},
			"blocked":       []any{},
			"chat_messages": []any{},
			"guild":         nil,
			"guild_reqs":    []any{},
		}
		res["offline_social_state"] = ss
	}
	return ss
}

func (gs *GameState) socialStateReadLocked() map[string]any {
	res := gs.resultMapReadLocked()
	if res == nil {
		return nil
	}
	ss, _ := res["offline_social_state"].(map[string]any)
	return ss
}

func (gs *GameState) selfGuildMemberLocked() map[string]any {
	var ud map[string]any
	if res := gs.resultMapReadLocked(); res != nil {
		ud, _ = res["UserData"].(map[string]any)
	}
	name := gs.resolvedPlayerNameLocked()
	charID := strField(ud, "profileCharacterMasterId")
	if charID == "" {
		charID = "Ch000100101"
	}
	frameID := strField(ud, "profileFrameMasterId")
	if frameID == "" {
		frameID = "Item_PlayerIconFrame_0000"
	}
	return map[string]any{
		"id":                          100001,
		"name":                        name,
		"profile_character_master_id": charID,
		"profile_frame_master_id":     frameID,
		"level":                       toInt(ud["level"], 100),
		"master_rank":                 toInt(ud["master_rank"], 20),
		"login_time":                  time.Now().Unix(),
		"roll_master_id":              1,
		"earned_guild_exp":            10000,
	}
}

// buildGuildInternalDataLocked returns the player's current guild_internal_data (with live Guild Ex scores)
// or {"guild_id": 0} if the player is not currently in a guild.
func (gs *GameState) buildGuildInternalDataLocked() map[string]any {
	ss := gs.socialStateReadLocked()
	if ss == nil {
		return map[string]any{"guild_id": 0}
	}
	g, ok := ss["guild"].(map[string]any)
	if !ok || g == nil || toInt(g["guild_id"], 0) <= 0 {
		return map[string]any{"guild_id": 0}
	}
	// Clone top-level map and inject up-to-date self member info & active schedule Guild Quest Ex score
	out := make(map[string]any, len(g)+6)
	for k, v := range g {
		out[k] = v
	}
	// Refresh player's own name/level inside member_list
	selfMem := gs.selfGuildMemberLocked()
	if toInt(out["guild_master_id"], 0) == 100001 {
		out["guild_master_name"] = selfMem["name"]
	}
	if mems, ok := out["member_list"].([]any); ok {
		updated := make([]any, 0, len(mems))
		for _, m := range mems {
			if mm, ok := m.(map[string]any); ok && toInt(mm["id"], 0) == 100001 {
				cp := make(map[string]any, len(selfMem))
				for k, v := range selfMem {
					cp[k] = v
				}
				if r := toInt(mm["roll_master_id"], 0); r > 0 {
					cp["roll_master_id"] = r
				}
				updated = append(updated, cp)
			} else {
				updated = append(updated, m)
			}
		}
		out["member_list"] = updated
	}
	if _, ok := out["symbol_list"]; !ok {
		out["symbol_list"] = defaultGuildSymbols()
	}
	if _, ok := out["join_request_list"]; !ok {
		out["join_request_list"] = []any{}
	}
	if _, ok := out["guild_quest_limit"]; !ok {
		out["guild_quest_limit"] = 3
	}
	if _, ok := out["guild_quest_limit_list"]; !ok {
		out["guild_quest_limit_list"] = []any{
			map[string]any{"id": 1, "quest_limit": 3, "quest_clear_count": 0},
			map[string]any{"id": 2, "quest_limit": 3, "quest_clear_count": 0},
			map[string]any{"id": 3, "quest_limit": 3, "quest_clear_count": 0},
		}
	}
	if _, ok := out["last_chat_message_id"]; !ok {
		out["last_chat_message_id"] = 0
	}
	out["guild_quest_ex_data"] = gs.buildGuildQuestExDataLocked()
	return out
}

func (lb *LocalSocialBackend) HandleFriend(w http.ResponseWriter, r *http.Request, p string) {
	body := readJSONBody(r)
	gs := lb.gs
	now := time.Now().Unix()

	gs.mu.Lock()
	ss := gs.socialStateLocked()
	friends, _ := ss["friends"].([]any)
	reqs, _ := ss["requests"].([]any)
	applied, _ := ss["applied"].([]any)
	blocked, _ := ss["blocked"].([]any)
	if friends == nil {
		friends = []any{}
	}
	if reqs == nil {
		reqs = []any{}
	}
	if applied == nil {
		applied = []any{}
	}
	if blocked == nil {
		blocked = []any{}
	}

	cands := offlineCandidateUsers(now)
	findCand := func(pid int) map[string]any {
		for _, c := range cands {
			if toInt(c["id"], 0) == pid {
				return c
			}
		}
		return nil
	}
	notifyStatus := map[string]any{
		"has_friend_request":         len(reqs) > 0,
		"has_receivable_friend_coin": false,
		"has_sendable_friend_coin":   false,
	}
	emptyItems := map[string]any{"AllItemList": []any{}, "EquipmentList": []any{}, "amulet_list": []any{}}

	switch p {
	case "friend/search_friend_candidate", "friend/search_player", "friend/search_user":
		q := strings.ToLower(strings.TrimSpace(strField(body, "player_name", "searchName", "name")))
		friendIDs := map[int]bool{}
		for _, f := range friends {
			if fm, ok := f.(map[string]any); ok {
				friendIDs[toInt(fm["id"], 0)] = true
			}
		}
		blockedIDs := map[int]bool{}
		for _, b := range blocked {
			if bm, ok := b.(map[string]any); ok {
				blockedIDs[toInt(bm["id"], 0)] = true
			}
		}
		userList := make([]any, 0, len(cands))
		for _, c := range cands {
			cid := toInt(c["id"], 0)
			if friendIDs[cid] || blockedIDs[cid] {
				continue
			}
			nm, _ := c["name"].(string)
			if q == "" || strings.Contains(strings.ToLower(nm), q) {
				userList = append(userList, c)
			}
		}
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"user_list": userList,
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "friend/apply_friend_request", "friend/apply":
		pid := intField(body, 0, "player_id", "target_player_id")
		if cand := findCand(pid); cand != nil {
			// In offline mode, applying immediately adds the candidate as a friend so the player can inspect them
			exists := false
			for _, f := range friends {
				if fm, ok := f.(map[string]any); ok && toInt(fm["id"], 0) == pid {
					exists = true
					break
				}
			}
			if !exists {
				sf := map[string]any{
					"id":                       cand["id"],
					"name":                     cand["name"],
					"profileMessage":           cand["profileMessage"],
					"profileCharacterMasterId": cand["profileCharacterMasterId"],
					"profileFrameMasterId":     cand["profileFrameMasterId"],
					"level":                    cand["level"],
					"master_rank":              cand["master_rank"],
					"loginTime":                cand["loginTime"],
					"isCoinSent":               false,
					"isCoinReceived":           false,
					"guildId":                  cand["guildId"],
				}
				friends = append(friends, sf)
				ss["friends"] = friends
				_ = gs.saveUserDataLocked()
			}
		}
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"friend_list":                   friends,
			"friend_apply_list":             applied,
			"friend_apply_status":           1,
			"target_deleted":                false,
			"friend_notify_status":          notifyStatus,
			"MissionProgressList":           []any{},
			"limited_mission_progress_list": []any{},
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "friend/accept_friend_request", "friend/accept":
		pid := intField(body, 0, "player_id", "target_player_id")
		kept := make([]any, 0, len(reqs))
		for _, rq := range reqs {
			if rm, ok := rq.(map[string]any); ok && toInt(rm["id"], 0) == pid {
				friends = append(friends, rm)
			} else {
				kept = append(kept, rq)
			}
		}
		ss["friends"] = friends
		ss["requests"] = kept
		_ = gs.saveUserDataLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"friend_list":                   friends,
			"friend_request_list":           kept,
			"friend_accept_status":          1,
			"friend_notify_status":          notifyStatus,
			"MissionProgressList":           []any{},
			"limited_mission_progress_list": []any{},
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "friend/reject_friend_request", "friend/reject":
		pid := intField(body, 0, "player_id", "target_player_id")
		kept := make([]any, 0, len(reqs))
		for _, rq := range reqs {
			if rm, ok := rq.(map[string]any); ok && toInt(rm["id"], 0) != pid {
				kept = append(kept, rq)
			}
		}
		ss["requests"] = kept
		_ = gs.saveUserDataLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"friend_request_list":  kept,
			"friend_notify_status": notifyStatus,
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "friend/reject_all_friend_request":
		ss["requests"] = []any{}
		_ = gs.saveUserDataLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"friend_request_list":  []any{},
			"friend_notify_status": map[string]any{"has_friend_request": false, "has_receivable_friend_coin": false, "has_sendable_friend_coin": false},
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "friend/release_friend", "friend/release":
		pid := intField(body, 0, "player_id", "target_player_id")
		kept := make([]any, 0, len(friends))
		for _, f := range friends {
			if fm, ok := f.(map[string]any); ok && toInt(fm["id"], 0) != pid {
				kept = append(kept, f)
			}
		}
		ss["friends"] = kept
		_ = gs.saveUserDataLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"friend_list":          kept,
			"friend_notify_status": notifyStatus,
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "friend/block_friend", "friend/block_player", "friend/block_user":
		pid := intField(body, 0, "player_id", "target_player_id")
		var blkObj any
		kept := make([]any, 0, len(friends))
		for _, f := range friends {
			if fm, ok := f.(map[string]any); ok && toInt(fm["id"], 0) == pid {
				blkObj = fm
			} else {
				kept = append(kept, f)
			}
		}
		if blkObj == nil {
			if cand := findCand(pid); cand != nil {
				blkObj = cand
			}
		}
		if blkObj != nil {
			blocked = append(blocked, blkObj)
		}
		ss["friends"] = kept
		ss["blocked"] = blocked
		_ = gs.saveUserDataLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"friend_list":          kept,
			"block_player":         blkObj,
			"friend_notify_status": notifyStatus,
			"target_deleted":       false,
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "friend/release_block_player", "friend/release_block_user":
		pid := intField(body, 0, "player_id", "target_player_id")
		kept := make([]any, 0, len(blocked))
		for _, b := range blocked {
			if bm, ok := b.(map[string]any); ok && toInt(bm["id"], 0) != pid {
				kept = append(kept, b)
			}
		}
		ss["blocked"] = kept
		_ = gs.saveUserDataLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "friend/send_friend_coin":
		for _, f := range friends {
			if fm, ok := f.(map[string]any); ok {
				fm["isCoinSent"] = true
			}
		}
		ss["friends"] = friends
		_ = gs.saveUserDataLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"get_friend_coin":               100,
			"daily_friend_coin":             100,
			"daily_send_friend_coin_number": len(friends),
			"items":                         emptyItems,
			"MissionProgressList":           []any{},
			"limited_mission_progress_list": []any{},
			"friend_notify_status":          notifyStatus,
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "friend/get_player_profile":
		pid := intField(body, 200001, "target_player_id", "player_id")
		cand := findCand(pid)
		if cand == nil {
			cand = cands[0]
		}
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"UserProfile": map[string]any{
				"user_id":                  cand["id"],
				"name":                     cand["name"],
				"profileMessage":           cand["profileMessage"],
				"profileCharacterMasterId": cand["profileCharacterMasterId"],
				"profileFrameMasterId":     cand["profileFrameMasterId"],
				"rank":                     cand["level"],
				"master_rank":              cand["master_rank"],
				"loginTime":                cand["loginTime"],
				"guildId":                  cand["guildId"],
			},
			"MainCharacterCount":              100,
			"SupportCharacterCount":           50,
			"AllTotalBattlePower":             999999,
			"TopNMainCharacterList":           []any{},
			"SupportCharacterListLinkedTopN":  []any{},
			"EquipmentList":                   []any{},
			"amulet_list":                     []any{},
			"SetSkillList":                    []any{},
			"LatestUserMainQuest": map[string]any{
				"MasterQuestId":     "",
				"MasterQuestType":   1,
				"TotalClearCount":   0,
				"DailyClearCount":   0,
				"DailySkipCount":    0,
				"DailyItemUseCount": 0,
			},
			"LatestUserSubQuest": map[string]any{
				"MasterQuestId":     "",
				"MasterQuestType":   2,
				"TotalClearCount":   0,
				"DailyClearCount":   0,
				"DailySkipCount":    0,
				"DailyItemUseCount": 0,
			},
			"SubQuestTrialHistoryCount":       0,
			"SubQuestAchievementHistoryCount": 0,
			"CharacterStoryCount":             0,
			"CharacterQuestCount":             0,
			"TowerQuestRecord":                map[string]any{"HighestFloor": 100, "CurrentQuestGroupId": "TOWER_D", "CurrentClearedFloor": 0, "CurrentUpdatedAt": 0},
			"target_deleted":                  false,
			"engaged_character_id_list":       []any{},
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "friend/get_friend_list":
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"friend_list": friends,
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	default:
		// friend/load_friend and any auxiliary friend endpoint
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"friend_list":                   friends,
			"friend_request_list":           reqs,
			"friend_apply_list":             applied,
			"block_player_list":             blocked,
			"get_friend_coin":               0,
			"daily_friend_coin":             0,
			"daily_send_friend_coin_number": 0,
			"items":                         emptyItems,
			"MissionProgressList":           []any{},
			"limited_mission_progress_list": []any{},
			"friend_notify_status":          notifyStatus,
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
	}
}

func (lb *LocalSocialBackend) HandleGuild(w http.ResponseWriter, r *http.Request, p string) {
	body := readJSONBody(r)
	gs := lb.gs
	now := time.Now().Unix()

	gs.mu.Lock()
	ss := gs.socialStateLocked()
	recruits := offlineRecruitGuilds(now)

	switch p {
	case "guild/get_guild_profile":
		gid := gs.buildGuildInternalDataLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"guild_internal_data": gid,
			"guild_master_force_change_data": map[string]any{
				"old_master_account_id": 0,
				"new_master_account_id": 0,
			},
			"join_restriction_release_date": 0,
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "guild/get_candidate_list", "guild/search_guild":
		qStr := strField(body, "guild_name")
		if qStr == "" {
			qStr = r.URL.Query().Get("guild_name")
		}
		q := strings.ToLower(strings.TrimSpace(qStr))
		recOut := make([]any, 0, len(recruits))
		for _, rg := range recruits {
			gn, _ := rg["guild_name"].(string)
			if q == "" || strings.Contains(strings.ToLower(gn), q) {
				recOut = append(recOut, rg)
			}
		}
		reqList, _ := ss["guild_reqs"].([]any)
		if reqList == nil {
			reqList = []any{}
		}
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"request_list": reqList,
			"recruit_list": recOut,
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "guild/get_profile", "guild/get_other_guild_profile":
		targetID := intField(body, 0, "guild_id")
		if targetID <= 0 {
			targetID = toInt(r.URL.Query().Get("guild_id"), 200001)
		}
		var found map[string]any
		for _, rg := range recruits {
			if toInt(rg["guild_id"], 0) == targetID {
				found = rg
				break
			}
		}
		if found == nil {
			found = recruits[0]
		}
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"guild_public_data": found,
			"guild_error_code":  0,
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "guild/create":
		gname := strings.TrimSpace(strField(body, "guild_name"))
		if gname == "" {
			gname = "Offline Guild"
		}
		joinCond := intField(body, 1, "joining_condition")
		playStyle := intField(body, 1, "play_style")
		emblem := intField(body, 1, "emblem_master_id")
		if emblem <= 0 {
			emblem = 1
		}
		selfMem := gs.selfGuildMemberLocked()
		newGuild := map[string]any{
			"guild_id":               100001,
			"guild_name":             gname,
			"guild_master_id":        100001,
			"guild_master_name":      selfMem["name"],
			"guild_level":            30,
			"guild_exp":              99999,
			"joining_condition":      joinCond,
			"play_style":             playStyle,
			"emblem_master_id":       emblem,
			"recruit_message":        "",
			"information_message":    "",
			"last_guild_ranking":     1,
			"symbol_id":              1,
			"member_list":            []any{selfMem},
			"symbol_list":            defaultGuildSymbols(),
			"guild_quest_limit":      3,
			"join_request_list":      []any{},
			"last_chat_message_id":   0,
			"guild_quest_limit_list": []any{
				map[string]any{"id": 1, "quest_limit": 3, "quest_clear_count": 0},
				map[string]any{"id": 2, "quest_limit": 3, "quest_clear_count": 0},
				map[string]any{"id": 3, "quest_limit": 3, "quest_clear_count": 0},
			},
		}
		ss["guild"] = newGuild
		ss["guild_reqs"] = []any{}
		_ = gs.saveUserDataLocked()
		gid := gs.buildGuildInternalDataLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"guild_internal_data": gid,
			"guild_error_code":    0,
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "guild/send_join_request":
		targetID := intField(body, 200001, "target_guild_id", "guild_id")
		var chosen map[string]any
		for _, rg := range recruits {
			if toInt(rg["guild_id"], 0) == targetID {
				chosen = rg
				break
			}
		}
		if chosen == nil {
			chosen = recruits[0]
		}
		// Clone recruit guild & append self member (auto-join in offline mode)
		joined := make(map[string]any, len(chosen)+4)
		for k, v := range chosen {
			joined[k] = v
		}
		selfMem := gs.selfGuildMemberLocked()
		selfMem["roll_master_id"] = 3
		mems, _ := joined["member_list"].([]any)
		newMems := make([]any, 0, len(mems)+1)
		newMems = append(newMems, mems...)
		newMems = append(newMems, selfMem)
		joined["member_list"] = newMems
		ss["guild"] = joined
		ss["guild_reqs"] = []any{}
		_ = gs.saveUserDataLocked()
		gid := gs.buildGuildInternalDataLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"guild_id":            toInt(joined["guild_id"], 200001),
			"request_list":        []any{},
			"guild_internal_data": gid,
			"guild_error_code":    0,
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "guild/cancel_join_request":
		targetID := intField(body, 0, "target_guild_id", "guild_id")
		ss["guild_reqs"] = []any{}
		_ = gs.saveUserDataLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"guild_id":         targetID,
			"request_list":     []any{},
			"guild_error_code": 0,
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "guild/update_setting", "guild/update_settings":
		if g, ok := ss["guild"].(map[string]any); ok && g != nil {
			if v, ok := body["joining_condition"]; ok {
				g["joining_condition"] = toInt(v, 1)
			}
			if v, ok := body["play_style"]; ok {
				g["play_style"] = toInt(v, 1)
			}
			if v, ok := body["emblem_master_id"]; ok {
				g["emblem_master_id"] = toInt(v, 1)
			}
			if v, ok := body["recruit_message"].(string); ok {
				g["recruit_message"] = v
			}
			if v, ok := body["symbol_id"]; ok && toInt(v, 0) > 0 {
				g["symbol_id"] = toInt(v, 1)
			}
			_ = gs.saveUserDataLocked()
		}
		gid := gs.buildGuildInternalDataLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"guild_internal_data": gid,
			"guild_error_code":    0,
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "guild/update_information_message":
		if g, ok := ss["guild"].(map[string]any); ok && g != nil {
			// Official UpdateInformationMessageApi+Parameter uses field name "name"
			msg := strField(body, "name", "information_message", "message")
			g["information_message"] = msg
			_ = gs.saveUserDataLocked()
		}
		gid := gs.buildGuildInternalDataLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"guild_internal_data": gid,
			"guild_error_code":    0,
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case "guild/leave", "guild/disband", "guild/dissolve", "guild/withdrawal":
		ss["guild"] = nil
		ss["guild_reqs"] = []any{}
		_ = gs.saveUserDataLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"guild_internal_data": map[string]any{"guild_id": 0},
			"guild_error_code":    0,
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	default:
		// accept_join_request, reject_join_request, change_roll, change_master, exile_member, etc.
		gid := gs.buildGuildInternalDataLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"guild_internal_data": gid,
			"guild_error_code":    0,
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
	}
}

func (lb *LocalSocialBackend) HandleChat(w http.ResponseWriter, r *http.Request, p string) {
	body := readJSONBody(r)
	gs := lb.gs
	gs.mu.Lock()
	ss := gs.socialStateLocked()
	msgs, _ := ss["chat_messages"].([]any)
	if msgs == nil {
		msgs = []any{}
	}

	switch {
	case p == "chat/message" || strings.Contains(p, "post_message"):
		roomID := intField(body, 1, "roomId", "room_id")
		msgType := intField(body, 1, "type")
		msgBody := strField(body, "body", "message")
		nextID := 1
		if g, ok := ss["guild"].(map[string]any); ok && g != nil {
			if last := toInt(g["last_chat_message_id"], 0); last+1 > nextID {
				nextID = last + 1
			}
		}
		for _, m := range msgs {
			if mm, ok := m.(map[string]any); ok {
				if id := toInt(mm["id"], 0); id+1 > nextID {
					nextID = id + 1
				}
			}
		}
		if cand := len(msgs) + 1; cand > nextID {
			nextID = cand
		}
		res := gs.resultMapLocked()
		ud, _ := res["UserData"].(map[string]any)
		entry := map[string]any{
			"id":         nextID,
			"originalId": nextID,
			"roomId":     roomID,
			"senderId":   100001,
			"receiverId": intField(body, 0, "receiverId"),
			"comment": map[string]any{
				"profile": map[string]any{
					"id":                       100001,
					"name":                     gs.resolvedPlayerNameLocked(),
					"profileCharacterMasterId": strField(ud, "profileCharacterMasterId"),
					"profileFrameMasterId":     strField(ud, "profileFrameMasterId"),
					"level":                    toInt(ud["level"], 100),
				},
				"type": msgType,
				"body": msgBody,
			},
		}
		msgs = append(msgs, entry)
		if len(msgs) > 100 {
			msgs = msgs[len(msgs)-100:]
		}
		ss["chat_messages"] = msgs
		if g, ok := ss["guild"].(map[string]any); ok && g != nil {
			g["last_chat_message_id"] = nextID
		}
		_ = gs.saveUserDataLocked()
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"errorMessage": "",
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case strings.Contains(p, "fetch_messages"):
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"messages":     msgs,
			"errorMessage": "",
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case p == "chat/read_state" || strings.Contains(p, "post_read_state"):
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"state": map[string]any{
				"id":            1,
				"accountId":     100001,
				"roomId":        intField(body, 1, "roomId"),
				"otherId":       intField(body, 0, "otherId"),
				"readMessageId": intField(body, len(msgs), "readMessageId"),
			},
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	case strings.Contains(p, "read_status"):
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"status": []any{},
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
		return

	default:
		// chat/rooms (client converts UserChatRoom.RoomType = chatRoom.type - 1, so type=3 => RoomType 2 Guild!)
		guildOwner := 100001
		if g, ok := ss["guild"].(map[string]any); ok && g != nil {
			if gid := toInt(g["guild_id"], 0); gid > 0 {
				guildOwner = gid
			}
		}
		raw, _ := marshalJSONLocked(map[string]any{"result": map[string]any{
			"rooms": []any{
				map[string]any{
					"id":                1,
					"iconResourceId":    "",
					"type":              1,
					"ownerId":           0,
					"topicId":           "offline-general-room",
					"title":             "General",
					"subscriptionToken": "",
				},
				map[string]any{
					"id":                2,
					"iconResourceId":    "",
					"type":              2,
					"ownerId":           0,
					"topicId":           "offline-recruit-room",
					"title":             "Recruit",
					"subscriptionToken": "",
				},
				map[string]any{
					"id":                3,
					"iconResourceId":    "",
					"type":              3,
					"ownerId":           guildOwner,
					"topicId":           "offline-guild-room",
					"title":             "Guild Chat",
					"subscriptionToken": "",
				},
			},
			"status":   []any{},
			"messages": msgs,
		}})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)
		gs.addLog(r.Method, "/v1/"+p, 200)
	}
}

func (lb *LocalSocialBackend) HandleRanking(w http.ResponseWriter, r *http.Request, p string) {
	body := readJSONBody(r)
	gs := lb.gs

	gs.mu.RLock()
	var ud map[string]any
	if res := gs.resultMapReadLocked(); res != nil {
		ud, _ = res["UserData"].(map[string]any)
	}
	name := gs.resolvedPlayerNameLocked()
	charID := strField(ud, "profileCharacterMasterId")
	if charID == "" {
		charID = "Ch000100101"
	}
	frameID := strField(ud, "profileFrameMasterId")
	if frameID == "" {
		frameID = "Item_PlayerIconFrame_0000"
	}
	lvl := toInt(ud["level"], 100)
	mrank := toInt(ud["master_rank"], 20)
	gid := gs.buildGuildInternalDataLocked()
	exTotal := gs.guildExTotalScoreLocked(intField(body, gs.activeGuildExScheduleLocked(), "schedule_id"))
	gs.mu.RUnlock()

	if p == "ranking/load_abyssal_maze_ranking_data" || p == "ranking/load_event_score_attack_ranking_data" {
		writeJSON(w, 200, map[string]any{"result": []any{}})
		gs.addLog(r.Method, "/v1/"+p, 200)
		return
	}

	if strings.Contains(p, "schedule") {
		writeJSON(w, 200, map[string]any{"result": map[string]any{
			"ranking_schedule_list": []any{},
		}})
		gs.addLog(r.Method, "/v1/"+p, 200)
		return
	}

	if strings.Contains(p, "guild_quest_ex") {
		aggType := intField(body, 1, "aggregation_type")
		if aggType == 2 { // Guild ranking
			gName, _ := gid["guild_name"].(string)
			gID := toInt(gid["guild_id"], 0)
			emb := toInt(gid["emblem_master_id"], 1)
			var selfR any
			list := []any{}
			if gID > 0 {
				selfR = map[string]any{
					"rank":            1,
					"before_rank":     1,
					"rank_value":      exTotal,
					"guild_id":        gID,
					"guild_name":      gName,
					"guild_emblem_id": emb,
				}
				list = append(list, selfR)
			}
			writeJSON(w, 200, map[string]any{"result": map[string]any{
				"value_description": "",
				"ranking_mater_id":  "1",
				"self_ranking":      selfR,
				"ranking_list":      list,
			}})
			gs.addLog(r.Method, "/v1/"+p, 200)
			return
		}
		selfR := map[string]any{
			"rank":                        1,
			"before_rank":                 1,
			"rank_value":                  exTotal,
			"player_account_id":           100001,
			"player_name":                 name,
			"profile_character_master_id": charID,
			"profile_frame_master_id":     frameID,
			"master_rank":                 mrank,
			"user_rank":                   lvl,
		}
		writeJSON(w, 200, map[string]any{"result": map[string]any{
			"value_description": "",
			"ranking_mater_id":  "1",
			"self_ranking":      selfR,
			"ranking_list":      []any{selfR},
		}})
		gs.addLog(r.Method, "/v1/"+p, 200)
		return
	}

	selfR := map[string]any{
		"rank":                        1,
		"before_rank":                 1,
		"rank_value":                  100,
		"player_account_id":           100001,
		"player_name":                 name,
		"profile_character_master_id": charID,
		"profile_frame_master_id":     frameID,
		"master_rank":                 mrank,
		"user_rank":                   lvl,
	}
	writeJSON(w, 200, map[string]any{"result": map[string]any{
		"schedule_id":       intField(body, 1, "schedule_id"),
		"value_description": "",
		"ranking_mater_id":  "1",
		"self_ranking":      selfR,
		"ranking_list":      []any{selfR},
	}})
	gs.addLog(r.Method, "/v1/"+p, 200)
}
