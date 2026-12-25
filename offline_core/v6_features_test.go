package offlinecore

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func newTestGameState(t *testing.T, saveDir string) *GameState {
	t.Helper()
	repoRoot, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repoRoot, "generated", "seed", "era_catalog.json")); err != nil {
		t.Skip("generated/seed/era_catalog.json not present")
	}
	gs, err := NewGameState(Options{
		Platform:       "winr",
		Port:           18599,
		CoreDataSource: repoRoot,
		SaveDir:        saveDir,
		SysGameLang:    "zh-TW",
		SysConsoleLang: "zh-TW",
	})
	if err != nil {
		t.Fatalf("NewGameState failed: %v", err)
	}
	t.Cleanup(func() { _ = gs.Close() })
	return gs
}

func doJSONReq(t *testing.T, h http.Handler, method, path string, body any) map[string]any {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("%s %s status=%d body=%s", method, path, rec.Code, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s %s invalid json: %v", method, path, err)
	}
	return out
}

func TestSocialBackendFriendGuildChatRanking(t *testing.T) {
	gs := newTestGameState(t, t.TempDir())
	h := gs.NewHandler()

	// 1. Friend search returns standard "user_list"
	fr := doJSONReq(t, h, "POST", "/v1/friend/search_friend_candidate", map[string]any{"player_name": ""})
	fres := fr["result"].(map[string]any)
	ulist, ok := fres["user_list"].([]any)
	if !ok || len(ulist) == 0 {
		t.Fatalf("expected non-empty user_list, got %#v", fres)
	}

	// 2. Guild search returns standard "request_list" + "recruit_list"
	gr := doJSONReq(t, h, "POST", "/v1/guild/search_guild", map[string]any{"guild_name": ""})
	gres := gr["result"].(map[string]any)
	if _, ok := gres["request_list"].([]any); !ok {
		t.Fatalf("missing request_list in guild/search_guild")
	}
	rlist, ok := gres["recruit_list"].([]any)
	if !ok || len(rlist) == 0 {
		t.Fatalf("expected non-empty recruit_list in guild/search_guild")
	}

	// 3. Guild create produces non-zero guild_id & persists into load_mypage_data
	cr := doJSONReq(t, h, "POST", "/v1/guild/create", map[string]any{
		"guild_name":        "Test Offline Guild",
		"joining_condition": 1,
		"play_style":        1,
		"emblem_master_id":  2,
	})
	cres := cr["result"].(map[string]any)
	gid := cres["guild_internal_data"].(map[string]any)
	if toInt(gid["guild_id"], 0) <= 0 || gid["guild_name"] != "Test Offline Guild" {
		t.Fatalf("guild/create returned invalid guild_internal_data: %#v", gid)
	}
	mp := doJSONReq(t, h, "POST", "/v1/user/load_mypage_data", nil)
	mpGid := mp["result"].(map[string]any)["guild_internal_data"].(map[string]any)
	if toInt(mpGid["guild_id"], 0) != toInt(gid["guild_id"], 0) {
		t.Fatalf("guild did not persist in load_mypage_data: %#v", mpGid)
	}

	// 4. Chat post + fetch persists
	doJSONReq(t, h, "POST", "/v1/chat/post_message", map[string]any{"roomId": 1, "type": 1, "body": "Hello Guild"})
	ch := doJSONReq(t, h, "POST", "/v1/chat/fetch_messages", map[string]any{"roomId": 1})
	msgs := ch["result"].(map[string]any)["messages"].([]any)
	if len(msgs) != 1 {
		t.Fatalf("expected 1 persisted chat message, got %d", len(msgs))
	}
}

func TestAbyssalMazeAndSlotAndTutorialFlow(t *testing.T) {
	gs := newTestGameState(t, t.TempDir())
	h := gs.NewHandler()

	// 1. Abyssal Maze official lifecycle: update (selected_preset=false) -> select_preset (true) -> select_door -> select_effect (stays pos 1) -> battle/win (pos 2)
	amUpd := doJSONReq(t, h, "POST", "/v1/abyssal_maze/update", map[string]any{"master_season_id": "AbyssalMaze_0012", "preset_master_id": "17_AbyssalMaze_0012"})
	amRes := amUpd["result"].(map[string]any)
	amObj0, ok := amRes["abyssal_maze"].(map[string]any)
	if !ok {
		t.Fatalf("abyssal_maze/update missing abyssal_maze object")
	}
	if selB, isBool := amObj0["selected_preset"].(bool); !isBool || selB {
		t.Fatalf("abyssal_maze.selected_preset must initially be bool false, got %#v (%T)", amObj0["selected_preset"], amObj0["selected_preset"])
	}
	selP := doJSONReq(t, h, "POST", "/v1/abyssal_maze/select_preset", map[string]any{"master_abyssal_maze_id": "AbyssalMaze_0012", "master_season_id": "AbyssalMaze_0012"})
	if selB, isBool := selP["result"].(map[string]any)["abyssal_maze"].(map[string]any)["selected_preset"].(bool); !isBool || !selB {
		t.Fatalf("abyssal_maze/select_preset must set selected_preset=bool true")
	}
	if _, ok := amRes["preset"].([]any); !ok {
		t.Fatalf("abyssal_maze/update result.preset must be TemporarySlot[] array, got %T", amRes["preset"])
	}
	doors := amRes["abyssal_maze_selectable_door_list"].([]any)
	if len(doors) == 0 {
		t.Fatalf("abyssal_maze/update returned 0 selectable doors")
	}
	door1Quest, _ := doors[0].(map[string]any)["master_quest_id"].(string)
	selD := doJSONReq(t, h, "POST", "/v1/abyssal_maze/select_door", map[string]any{"master_abyssal_maze_id": "AbyssalMaze_0012", "door_id": 1})
	if selD["result"].(map[string]any)["abyssal_maze_selected_door"] == nil {
		t.Fatalf("select_door did not return abyssal_maze_selected_door")
	}
	effs := selD["result"].(map[string]any)["abyssal_maze_selectable_effect_list"].([]any)
	if len(effs) == 0 {
		t.Fatalf("select_door returned 0 effects")
	}
	effID := toInt(effs[0].(map[string]any)["effect_id"], 1)
	selE := doJSONReq(t, h, "POST", "/v1/abyssal_maze/select_effect", map[string]any{"master_abyssal_maze_id": "AbyssalMaze_0012", "effect_id": effID})
	selEObj := selE["result"].(map[string]any)["abyssal_maze"].(map[string]any)
	if toInt(selEObj["now_position"], 0) != 1 || toInt(selEObj["selected_effect_id"], 0) != effID {
		t.Fatalf("battle door select_effect must stay on floor 1 until battle/win, got %#v", selEObj)
	}
	// Complete the door's battle -> floor advances to 2 and fresh doors are generated
	winRes := doJSONReq(t, h, "POST", "/v1/battle/win", map[string]any{
		"questId":       door1Quest,
		"abyssalMazeId": "AbyssalMaze_0012",
	})["result"].(map[string]any)
	qeRes := doJSONReq(t, h, "POST", "/v1/quest/end", map[string]any{
		"quest_id": door1Quest,
		"is_clear": true,
	})["result"].(map[string]any)
	qeQuests := qeRes["quests"].([]any)
	if len(qeQuests) != 1 || toInt(qeQuests[0].(map[string]any)["MasterQuestType"], 0) != 17 {
		t.Fatalf("quest/end for AbyssalMaze must return MasterQuestType=17, got %#v", qeQuests)
	}
	winAm := winRes["abyssal_maze"].(map[string]any)
	if toInt(winAm["now_position"], 0) != 2 || toInt(winAm["selected_door_id"], -1) != 0 {
		t.Fatalf("battle/win must advance Abyssal Maze to floor 2 & clear selection, got %#v", winAm)
	}
	if len(winRes["abyssal_maze_selectable_door_list"].([]any)) == 0 {
		t.Fatalf("battle/win did not generate floor 2 doors")
	}
	amUpd2 := doJSONReq(t, h, "POST", "/v1/abyssal_maze/update", map[string]any{"master_season_id": "AbyssalMaze_0012"})["result"].(map[string]any)
	if len(amUpd2["abyssal_maze_gained_effect_list"].([]any)) != 1 {
		t.Fatalf("expected 1 persisted gained buff on floor 2, got %#v", amUpd2["abyssal_maze_gained_effect_list"])
	}

	// 1b. Preset get_or_new contract (must return result.preset array and never corrupt preset_list)
	pg := doJSONReq(t, h, "POST", "/v1/preset/get_or_new", map[string]any{"presetMasterId": "AbyssalMaze_01"})
	if _, ok := pg["result"].(map[string]any)["preset"].([]any); !ok {
		t.Fatalf("preset/get_or_new missing result.preset array: %v", pg)
	}
	udChk := doJSONReq(t, h, "POST", "/v1/user/load_user_data", nil)["result"].(map[string]any)
	for _, it := range udChk["preset_list"].([]any) {
		if pm, ok := it.(map[string]any); !ok || pm["preset"] == nil {
			t.Fatalf("corrupt preset_list entry found: %v", it)
		}
	}

	// 2. Slot minigame (れじぇスロ！)
	sg := doJSONReq(t, h, "POST", "/v1/slot/get_data", map[string]any{"event_id": "Eve_Slot_001"})
	if sg["result"].(map[string]any)["slot_user_data"] == nil {
		t.Fatalf("slot/get_data missing slot_user_data")
	}
	sp := doJSONReq(t, h, "POST", "/v1/slot/play", map[string]any{"event_id": "Eve_Slot_001"})
	if sp["result"].(map[string]any)["slot_play_data"] == nil {
		t.Fatalf("slot/play missing slot_play_data")
	}

	// 3. Fresh Start slot -> authentic tutorial progression (Stage 0 -> 4 -> 15 -> 100)
	doJSONReq(t, h, "POST", "/console/api/slots/create", map[string]any{"name": "Fresh Test", "mode": "fresh", "switch": true})
	ud0 := doJSONReq(t, h, "POST", "/v1/user/load_user_data", nil)["result"].(map[string]any)
	tp0 := ud0["TutorialProgress"].(map[string]any)
	if toInt(tp0["Stage"], -1) != 0 {
		t.Fatalf("expected fresh start Stage=0, got %#v", tp0)
	}
	tp4 := doJSONReq(t, h, "POST", "/v1/tutorial/progress", map[string]any{"tutorialProgressType": 4})
	if toInt(tp4["result"].(map[string]any)["TutorialProgress"].(map[string]any)["Stage"], -1) != 4 {
		t.Fatalf("expected Stage=4 after tutorial/progress(4)")
	}
	skipRes := doJSONReq(t, h, "POST", "/v1/tutorial/skip", nil)["result"].(map[string]any)
	clearedArr, isArr := skipRes["clearedQuest"].([]any)
	if skipRes["michael"] == nil || !isArr || len(clearedArr) < 5 {
		t.Fatalf("tutorial/skip must return michael and clearedQuest[] (Ch 1-3), got %#v", skipRes["clearedQuest"])
	}
	// Verify SAVEPOINT_15 instantiated starter EquipmentList items (not just AllItemList)
	udAfterSkip := doJSONReq(t, h, "POST", "/v1/user/load_user_data", nil)["result"].(map[string]any)
	eqsAfterSkip := udAfterSkip["ItemList"].(map[string]any)["EquipmentList"].([]any)
	if len(eqsAfterSkip) < 10 {
		t.Fatalf("expected SAVEPOINT_15 to grant starter equipment instances in EquipmentList, got %d", len(eqsAfterSkip))
	}
}

func TestMultiSlotSavesAndLosslessMigration(t *testing.T) {
	saveDir := t.TempDir()
	// Seed a legacy root save_state.json with 153 BGMs and 99999 dice to test migration + auto-repair
	bgms := make([]string, 15)
	for i := range bgms {
		bgms[i] = "Item_MyPageBGM_0001"
	}
	legacy := map[string]any{
		"result": map[string]any{
			"UserData": map[string]any{
				"id": 100001, "name": "マスター", "level": 100,
			},
			"UserMyPageBackgroundList": map[string]any{
				"background_id": []string{"Item_MyPageBackground_0000"},
				"bgm_id":        bgms,
			},
			"ItemList": map[string]any{
				"EquipmentList": []any{},
				"amulet_list":   []any{},
				"AllItemList": []any{
					map[string]any{"master_item_id": "Item_Dice_Regular", "amount": 99999},
				},
			},
		},
	}
	raw, _ := json.Marshal(legacy)
	_ = os.WriteFile(filepath.Join(saveDir, "save_state.json"), raw, 0o644)

	gs := newTestGameState(t, saveDir)
	h := gs.NewHandler()

	// Verify legacy save migrated to slot_1, BGM reset to default, dice capped at 9999, name localized to 隊長
	ud := doJSONReq(t, h, "POST", "/v1/user/load_user_data", nil)["result"].(map[string]any)
	if ud["UserData"].(map[string]any)["name"] != "隊長" {
		t.Fatalf("expected localized default name 隊長, got %v", ud["UserData"].(map[string]any)["name"])
	}
	gotBgms := ud["UserMyPageBackgroundList"].(map[string]any)["bgm_id"].([]any)
	if len(gotBgms) != 0 {
		t.Fatalf("expected repaired default BGM [], got %#v", gotBgms)
	}
	diceItem := ud["ItemList"].(map[string]any)["AllItemList"].([]any)[0].(map[string]any)
	if toInt(diceItem["amount"], 0) != 9999 {
		t.Fatalf("expected dice capped at 9999, got %v", diceItem["amount"])
	}
	// Verify missions & shop services were backfilled with exact official IL2CPP DTO types!
	mpList := ud["MissionProgressList"].([]any)
	lmList := ud["limited_mission_progress_list"].([]any)
	if len(mpList) == 0 || len(lmList) == 0 || len(ud["shop_service_available_list"].([]any)) == 0 {
		t.Fatalf("expected full_max missions and shop services to remain populated")
	}
	begFound := false
	for _, it := range mpList {
		mm := it.(map[string]any)
		if mid, _ := mm["MissionId"].(string); len(mid) > 15 && mid[:16] == "BeginnerMission_" {
			begFound = true
			if toInt(mm["MissionType"], 0) != 3 {
				t.Fatalf("BeginnerMission %s must have MissionType=3, got %v", mid, mm["MissionType"])
			}
		}
	}
	if !begFound {
		t.Fatalf("expected BeginnerMission_* entries in MissionProgressList")
	}
	lm0 := lmList[0].(map[string]any)
	if _, isNum := lm0["group_id"].(float64); !isNum {
		t.Fatalf("limited_mission_progress_list group_id must be integer, got %T (%v)", lm0["group_id"], lm0["group_id"])
	}
	if s, isStr := lm0["start_at"].(string); !isStr || len(s) < 10 {
		t.Fatalf("limited_mission_progress_list start_at must be DateTime string, got %T (%v)", lm0["start_at"], lm0["start_at"])
	}

	// Customize player name in slot_1, create slot_2 (fresh), switch back -> slot_1 custom name preserved!
	doJSONReq(t, h, "POST", "/v1/user/change_player_name", map[string]any{"name": "MyCustomHero"})
	cr2 := doJSONReq(t, h, "POST", "/console/api/slots/create", map[string]any{"name": "Slot 2", "mode": "fresh", "switch": true})
	slot2ID := cr2["active_slot_id"].(string)
	ud2 := doJSONReq(t, h, "POST", "/v1/user/load_user_data", nil)["result"].(map[string]any)
	if toInt(ud2["UserData"].(map[string]any)["level"], 0) != 1 {
		t.Fatalf("expected slot 2 fresh start Rank=1")
	}
	doJSONReq(t, h, "POST", "/console/api/slots/select", map[string]any{"slot_id": "slot_1"})
	ud1Again := doJSONReq(t, h, "POST", "/v1/user/load_user_data", nil)["result"].(map[string]any)
	if ud1Again["UserData"].(map[string]any)["name"] != "MyCustomHero" {
		t.Fatalf("slot_1 custom name was lost after switching slots: %v", ud1Again["UserData"].(map[string]any)["name"])
	}

	// Delete slot_2 succeeds, deleting last remaining slot_1 must be rejected (400)
	doJSONReq(t, h, "POST", "/console/api/slots/delete", map[string]any{"slot_id": slot2ID})
	req := httptest.NewRequest("POST", "/console/api/slots/delete", bytes.NewBufferString(`{"slot_id":"slot_1"}`))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 400 {
		t.Fatalf("expected 400 when deleting last slot, got %d", rec.Code)
	}
}

func TestDefaultNameAutoLocalizationAndGuildExEraFilter(t *testing.T) {
	gs := newTestGameState(t, t.TempDir())
	h := gs.NewHandler()

	// Switch to EN -> default name becomes "Captain"
	doJSONReq(t, h, "POST", "/console/api/config", map[string]any{"language": "en"})
	udEN := doJSONReq(t, h, "POST", "/v1/user/load_user_data", nil)["result"].(map[string]any)
	if udEN["UserData"].(map[string]any)["name"] != "Captain" {
		t.Fatalf("expected EN default name Captain, got %v", udEN["UserData"].(map[string]any)["name"])
	}

	// Guild Ex Round 1 (schedule_id=1, v1.7.0) era filter
	sel1 := doJSONReq(t, h, "POST", "/offline/guild_ex/select", map[string]any{"schedule_id": 1, "force_type": 1, "era_lock": true})
	chars1 := sel1["allowed_chars"].([]any)
	if len(chars1) < 50 || len(chars1) > 150 {
		t.Fatalf("expected ~88 era chars for v1.7.0, got %d", len(chars1))
	}
	// Record battle win damage on schedule 1 vs schedule 60 independently
	doJSONReq(t, h, "POST", "/v1/battle/win", map[string]any{
		"questId": "Guild_Ex_Zenith_01",
		"guild_quest_ex_damage_info_list": []any{
			map[string]any{"total_damage_amount": 123456},
		},
	})
	st1 := doJSONReq(t, h, "GET", "/offline/guild_ex/state", nil)
	if toInt(st1["best_total"], 0) != 123456 {
		t.Fatalf("expected schedule 1 best_total=123456, got %v", st1["best_total"])
	}
	doJSONReq(t, h, "POST", "/offline/guild_ex/select", map[string]any{"schedule_id": 60, "force_type": 1, "era_lock": true})
	st60 := doJSONReq(t, h, "GET", "/offline/guild_ex/state", nil)
	if toInt(st60["best_total"], -1) != 0 {
		t.Fatalf("expected schedule 60 independent best_total=0, got %v", st60["best_total"])
	}

	// Verify Guild Ex preset/get_or_new strips out-of-era equipment_ids and amulet_ids when era_lock=true
	doJSONReq(t, h, "POST", "/offline/guild_ex/select", map[string]any{"schedule_id": 1, "force_type": 1, "era_lock": true})
	// Find one in-era (v1.0.0) equipment ID and one future-era (>v1.7.0) equipment ID + amulet ID from save
	udFull := doJSONReq(t, h, "POST", "/v1/user/load_user_data", nil)["result"].(map[string]any)
	ilFull := udFull["ItemList"].(map[string]any)
	inEraEq, outEraEq, outEraAm := 0, 0, 0
	for _, raw := range ilFull["EquipmentList"].([]any) {
		em := raw.(map[string]any)
		mid := strField(em, "MasterEquipmentId")
		ev := gs.Era.EquipmentVersions[mid]
		if ev != "" && versionLE(ev, "1.7.0") && inEraEq == 0 {
			inEraEq = toInt(em["Id"], 0)
		} else if ev != "" && !versionLE(ev, "1.7.0") && outEraEq == 0 {
			outEraEq = toInt(em["Id"], 0)
		}
	}
	for _, raw := range ilFull["amulet_list"].([]any) {
		am := raw.(map[string]any)
		mid := strField(am, "master_amulet_id")
		av := gs.Era.AmuletVersions[mid]
		if av != "" && !versionLE(av, "1.7.0") && outEraAm == 0 {
			outEraAm = toInt(am["id"], 0)
		}
	}
	if inEraEq == 0 || outEraEq == 0 || outEraAm == 0 {
		t.Fatalf("failed to locate era test gear: inEraEq=%d outEraEq=%d outEraAm=%d", inEraEq, outEraEq, outEraAm)
	}
	doJSONReq(t, h, "POST", "/v1/preset/restore", map[string]any{
		"presetMasterId": "GuildEx_Zenith_01",
		"parameters": []any{
			map[string]any{
				"slot_num":                    1,
				"master_main_character_id":    "Ch000100101",
				"master_support_character_id": "",
				"skills":                      []any{},
				"equipments":                  []any{inEraEq, outEraEq, 0, 0},
				"amulets":                     []any{outEraAm, 0, 0, 0},
			},
		},
	})
	pgEx := doJSONReq(t, h, "POST", "/v1/preset/get_or_new", map[string]any{"presetMasterId": "GuildEx_Zenith_01"})["result"].(map[string]any)
	slotsEx := pgEx["preset"].([]any)
	if len(slotsEx) != 1 {
		t.Fatalf("expected 1 filtered slot, got %d", len(slotsEx))
	}
	slot0 := slotsEx[0].(map[string]any)
	eqOut := slot0["equipment_ids"].([]any)
	amOut := slot0["amulet_ids"].([]any)
	if toInt(eqOut[0], 0) != inEraEq || toInt(eqOut[1], -1) != 0 || toInt(amOut[0], -1) != 0 {
		t.Fatalf("era_lock failed to strip future equipment/amulet: eq=%#v am=%#v", eqOut, amOut)
	}
}

func TestRemoteServerURLProxyAndFallback(t *testing.T) {
	gs := newTestGameState(t, t.TempDir())
	h := gs.NewHandler()

	// Spin up a mock remote private server for /v1/*
	mockSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"result":{"proxied_path":"` + r.URL.Path + `"}}`))
	}))
	defer mockSrv.Close()

	doJSONReq(t, h, "POST", "/console/api/config", map[string]any{"remote_server_url": mockSrv.URL})
	proxied := doJSONReq(t, h, "POST", "/v1/ping", nil)["result"].(map[string]any)
	if proxied["proxied_path"] != "/v1/ping" {
		t.Fatalf("expected remote_server_url to proxy /v1/ping, got %#v", proxied)
	}

	// Close mock remote server -> must gracefully fall back to local offline core
	mockSrv.Close()
	fallback := doJSONReq(t, h, "POST", "/v1/ping", nil)["result"].(map[string]any)
	if fallback["status"] != "ok" {
		t.Fatalf("expected graceful fallback to local /v1/ping, got %#v", fallback)
	}
}

func TestExactStatusFormulaAndGuildEx8SystemEraRollback(t *testing.T) {
	gs := newTestGameState(t, t.TempDir())
	h := gs.NewHandler()

	// 1. Verify exact bit-for-bit parity between Go ComputeExactCharStatus and Python full_max_user_data.json across ALL 439 chars
	gs.mu.RLock()
	res := gs.resultMapLocked()
	cl := res["CharacterList"].(map[string]any)
	snap := buildUserProgSnapshot(res)
	mainList := cl["mainCharacterList"].([]any)
	suppList := cl["supportCharacterList"].([]any)
	if len(mainList) != 301 || len(suppList) != 138 {
		gs.mu.RUnlock()
		t.Fatalf("expected 301 mains & 138 supps, got %d / %d", len(mainList), len(suppList))
	}
	statKeys := [6]string{"Hp", "PhysicalAttack", "PhysicalDefence", "MagicalAttack", "MagicalDefence", "Technique"}
	for _, spec := range []struct {
		list   []any
		isSupp bool
	}{
		{mainList, false},
		{suppList, true},
	} {
		for _, raw := range spec.list {
			ch := raw.(map[string]any)
			got, ok := gs.ComputeExactCharStatus(snap, ch, spec.isSupp, nil, "")
			if !ok {
				gs.mu.RUnlock()
				t.Fatalf("ComputeExactCharStatus failed for %v", ch["master_character_id"])
			}
			sl := ch["StatusList"].(map[string]any)
			tot := sl["TotalStatus"].(map[string]any)
			for i, k := range statKeys {
				if want := toInt(tot[k], -1); got.Total[i] != want {
					gs.mu.RUnlock()
					t.Fatalf("Go vs Python TotalStatus mismatch for %v.%s: go=%d py=%d", ch["master_character_id"], k, got.Total[i], want)
				}
			}
		}
	}
	// Snapshot permanent Ch000100101 Lv & TotalStatus before Guild Ex era rollback checks
	ch0Before := mainList[0].(map[string]any)
	ch0LvBefore := toInt(ch0Before["level"], 0)
	ch0HpBefore := toInt(ch0Before["StatusList"].(map[string]any)["TotalStatus"].(map[string]any)["Hp"], 0)
	ch0AtkBefore := toInt(ch0Before["StatusList"].(map[string]any)["TotalStatus"].(map[string]any)["PhysicalAttack"], 0)
	gs.mu.RUnlock()

	if ch0LvBefore != 120 || ch0AtkBefore <= 0 || ch0AtkBefore > 1600 {
		t.Fatalf("unexpected official Ch000100101 full max baseline: lv=%d hp=%d atk=%d", ch0LvBefore, ch0HpBefore, ch0AtkBefore)
	}

	// 2. Verify all 8-system era rollback milestones across key schedules via /offline/guild_ex/era_projection
	findCharProj := func(proj map[string]any, cid string) map[string]any {
		for _, it := range proj["chars"].([]any) {
			m := it.(map[string]any)
			if m["id"] == cid {
				return m
			}
		}
		return nil
	}

	// Schedule 1 (v1.7.0, Round 1): Lv100, MR0, ClassUp all 0, Cost 5, TB3, link=0, 0 Amulets, 0 Engages, LM0/TM0, SE=0
	doJSONReq(t, h, "POST", "/offline/guild_ex/select", map[string]any{"schedule_id": 1, "force_type": 1, "era_lock": true})
	st1 := doJSONReq(t, h, "GET", "/offline/guild_ex/state", nil)
	if len(st1["allowed_amulets"].([]any)) != 0 {
		t.Fatalf("Schedule 1 (v1.7.0) must allow 0 amulets, got %d", len(st1["allowed_amulets"].([]any)))
	}
	if len(st1["allowed_engages"].([]any)) != 0 {
		t.Fatalf("Schedule 1 (v1.7.0) must allow 0 engages, got %d", len(st1["allowed_engages"].([]any)))
	}
	p1 := doJSONReq(t, h, "GET", "/offline/guild_ex/era_projection", nil)
	caps1 := p1["era_caps"].(map[string]any)
	if toInt(caps1["max_char_level"], 0) != 100 || toInt(caps1["max_training_board"], 0) != 3 ||
		caps1["allow_additional_link"].(bool) || caps1["allow_memory_book_class_attr"].(bool) ||
		caps1["allow_super_enchant"].(bool) || toInt(caps1["legend_mastery_max_group"], -1) != 0 {
		t.Fatalf("Schedule 1 era_caps mismatch: %#v", caps1)
	}
	c1 := findCharProj(p1, "Ch000100101")
	if c1 == nil || toInt(c1["lv"], 0) != 100 || toInt(c1["cl"], -1) != 0 || toInt(c1["sc"], 0) != 5 || toInt(c1["al"], -1) != 0 {
		t.Fatalf("Schedule 1 Ch000100101 projection mismatch: %#v", c1)
	}
	c1Atk := toInt(c1["tot"].([]any)[1], 0)
	if c1Atk <= 0 || c1Atk >= ch0AtkBefore {
		t.Fatalf("Schedule 1 projected ATK (%d) must be strictly less than Lv120 ATK (%d)", c1Atk, ch0AtkBefore)
	}

	// Schedule 2 (v1.10.5): Soldier/Saint=3 (sc=6), Shooter(6)/Assassin(8)=0 (sc=5), still 0 amulets
	p2 := doJSONReq(t, h, "GET", "/offline/guild_ex/era_projection?schedule_id=2", nil)
	caps2 := p2["era_caps"].(map[string]any)["class_up_caps"].(map[string]any)
	if toInt(caps2["1"], -1) != 3 || toInt(caps2["4"], -1) != 3 || toInt(caps2["6"], -1) != 0 || toInt(caps2["8"], -1) != 0 {
		t.Fatalf("Schedule 2 class_up_caps mismatch: %#v", caps2)
	}
	// Schedule 4 (v1.14.0): 6 amulets (0001..0002)
	doJSONReq(t, h, "POST", "/offline/guild_ex/select", map[string]any{"schedule_id": 4, "force_type": 1, "era_lock": true})
	st4 := doJSONReq(t, h, "GET", "/offline/guild_ex/state", nil)
	if len(st4["allowed_amulets"].([]any)) != 6 {
		t.Fatalf("Schedule 4 (v1.14.0) must allow 6 amulets, got %d", len(st4["allowed_amulets"].([]any)))
	}
	// Schedule 10 (v1.29.0) vs Schedule 11 (v1.31.1): TB3/link=false vs TB4/link=true
	p10 := doJSONReq(t, h, "GET", "/offline/guild_ex/era_projection?schedule_id=10", nil)
	p11 := doJSONReq(t, h, "GET", "/offline/guild_ex/era_projection?schedule_id=11", nil)
	if p10["era_caps"].(map[string]any)["allow_additional_link"].(bool) || !p11["era_caps"].(map[string]any)["allow_additional_link"].(bool) {
		t.Fatalf("TB4/AdditionalLink watershed failed between schedule 10 and 11")
	}
	// Schedule 24 (Lv115 + engages), 34 (SuperEnchant=true), 35 (Lv120), 45 (ClassUp 4), 51 (LM2/TM100), 60 (LM3/TM120)
	p24 := doJSONReq(t, h, "GET", "/offline/guild_ex/era_projection?schedule_id=24", nil)
	p34 := doJSONReq(t, h, "GET", "/offline/guild_ex/era_projection?schedule_id=34", nil)
	p35 := doJSONReq(t, h, "GET", "/offline/guild_ex/era_projection?schedule_id=35", nil)
	p45 := doJSONReq(t, h, "GET", "/offline/guild_ex/era_projection?schedule_id=45", nil)
	p51 := doJSONReq(t, h, "GET", "/offline/guild_ex/era_projection?schedule_id=51", nil)
	p60 := doJSONReq(t, h, "GET", "/offline/guild_ex/era_projection?schedule_id=60", nil)
	if toInt(p24["era_caps"].(map[string]any)["max_char_level"], 0) != 115 || len(p24["allowed_engages"].([]any)) == 0 {
		t.Fatalf("Schedule 24 caps mismatch: %#v", p24["era_caps"])
	}
	if !p34["era_caps"].(map[string]any)["allow_super_enchant"].(bool) {
		t.Fatalf("Schedule 34 must allow super enchant")
	}
	if toInt(p35["era_caps"].(map[string]any)["max_char_level"], 0) != 120 {
		t.Fatalf("Schedule 35 must allow Lv120")
	}
	if toInt(p45["era_caps"].(map[string]any)["class_up_caps"].(map[string]any)["1"], 0) != 4 {
		t.Fatalf("Schedule 45 must allow ClassUp 4")
	}
	if toInt(p51["era_caps"].(map[string]any)["legend_mastery_max_group"], 0) != 2 || toInt(p51["era_caps"].(map[string]any)["tenmei_max_level"], 0) != 100 {
		t.Fatalf("Schedule 51 must cap LM=2, TM=100")
	}
	c60 := findCharProj(p60, "Ch000100101")
	if c60 == nil || toInt(c60["tot"].([]any)[1], 0) != ch0AtkBefore {
		t.Fatalf("Schedule 60 (v4.24.0) projected Ch000100101 ATK (%v) should equal full max ATK (%d)", c60, ch0AtkBefore)
	}

	// 3. Verify Cost 5 skill trimming in Guild Ex preset/get_or_new on Schedule 1 without mutating SetSkillList
	doJSONReq(t, h, "POST", "/offline/guild_ex/select", map[string]any{"schedule_id": 1, "force_type": 1, "era_lock": true})
	doJSONReq(t, h, "POST", "/v1/preset/restore", map[string]any{
		"presetMasterId": "GuildEx_Zenith_01",
		"parameters": []any{
			map[string]any{
				"slot_num":                    1,
				"master_main_character_id":    "Ch000100101",
				"master_support_character_id": "",
				// 3 Cost-2 skills = total Cost 6 -> must trim to 2 skills (Cost 4 <= 5) on Schedule 1!
				"skills":     []any{"1100001", "1100002", "1100003"},
				"equipments": []any{0, 0, 0, 0},
				"amulets":    []any{0, 0, 0, 0},
			},
		},
	})
	pgCost := doJSONReq(t, h, "POST", "/v1/preset/get_or_new", map[string]any{"presetMasterId": "GuildEx_Zenith_01"})["result"].(map[string]any)
	slot0 := pgCost["preset"].([]any)[0].(map[string]any)
	skOut := slot0["skill_ids"].([]any)
	if len(skOut) != 2 {
		t.Fatalf("Schedule 1 Cost 5 cap failed to trim 3xCost2 skills: got %#v", skOut)
	}
	if bpOut := toInt(slot0["totalBattlePower"], 0); bpOut <= 0 || bpOut == 10000 || bpOut != toInt(c1["bp"], 0) {
		t.Fatalf("Schedule 1 preset slot totalBattlePower=%d expected exact era BP %v (not fake 10000)", bpOut, c1["bp"])
	}

	// 4. Verify ZERO permanent mutation to Ch000100101 in real save
	gs.mu.RLock()
	ch0After := gs.resultMapLocked()["CharacterList"].(map[string]any)["mainCharacterList"].([]any)[0].(map[string]any)
	ch0LvAfter := toInt(ch0After["level"], 0)
	ch0HpAfter := toInt(ch0After["StatusList"].(map[string]any)["TotalStatus"].(map[string]any)["Hp"], 0)
	ch0AtkAfter := toInt(ch0After["StatusList"].(map[string]any)["TotalStatus"].(map[string]any)["PhysicalAttack"], 0)
	gs.mu.RUnlock()
	if ch0LvAfter != ch0LvBefore || ch0HpAfter != ch0HpBefore || ch0AtkAfter != ch0AtkBefore {
		t.Fatalf("Permanent save mutated after Guild Ex era projection: before=(%d,%d,%d) after=(%d,%d,%d)",
			ch0LvBefore, ch0HpBefore, ch0AtkBefore, ch0LvAfter, ch0HpAfter, ch0AtkAfter)
	}

	// 5. Verify legacy rough-multiplier save auto-migration
	legacySave := map[string]any{
		"result": map[string]any{
			"UserData": map[string]any{"id": 100001, "name": "隊長", "level": 100, "master_rank": 20},
			"CharacterList": map[string]any{
				"mainCharacterList": []any{
					map[string]any{
						"id": 10000, "master_character_id": "Ch000100101",
						"level": 120, "break_limit": 6, "favorability_level": 20, "class_level": 4,
						"StatusList": map[string]any{"TotalStatus": map[string]any{"Hp": 99999, "PhysicalAttack": 9999}},
					},
				},
				"supportCharacterList": []any{},
			},
			"TrainingNode": []any{},
		},
	}
	gs.mu.Lock()
	migrated := gs.normalizeImportedSaveLocked(legacySave)
	gs.mu.Unlock()
	mRes := migrated["result"].(map[string]any)
	if toInt(mRes["offline_status_formula_ver"], 0) != 2 {
		t.Fatalf("expected migrated save offline_status_formula_ver=2, got %v", mRes["offline_status_formula_ver"])
	}
	mCh0 := mRes["CharacterList"].(map[string]any)["mainCharacterList"].([]any)[0].(map[string]any)
	mAtk := toInt(mCh0["StatusList"].(map[string]any)["TotalStatus"].(map[string]any)["PhysicalAttack"], 0)
	if mAtk == 9999 || mAtk <= 0 {
		t.Fatalf("legacy save migration failed to recompute exact status: atk=%d", mAtk)
	}
}

func TestAllGachaProvidingRatiosNeverFreeze(t *testing.T) {
	gs := newTestGameState(t, t.TempDir())
	h := gs.NewHandler()

	repoRoot, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	mlBytes, err := os.ReadFile(filepath.Join(repoRoot, "generated", "seed", "master_load_zh_tw.json"))
	if err != nil {
		t.Fatalf("read master_load_zh_tw.json failed: %v", err)
	}
	var mlDoc map[string]any
	if err := json.Unmarshal(mlBytes, &mlDoc); err != nil {
		t.Fatalf("unmarshal master_load_zh_tw.json failed: %v", err)
	}
	mg := mlDoc["result"].(map[string]any)["master_gacha"].(map[string]any)

	// Index active groups, gacha_id -> group_id, fbt/fsp, and SelectPick LotteryType display parts
	gtypeByGroup := map[string]int{}
	selLimitByGroup := map[string]int{}
	isRatioByGroup := map[string]bool{}
	for _, it := range mg["gacha_group"].([]any) {
		m := it.(map[string]any)
		ggid, _ := m["gacha_group_id"].(string)
		gtypeByGroup[ggid] = toInt(m["gacha_type"], 1)
		selLimitByGroup[ggid] = toInt(m["select_limit"], 0)
		isRatioByGroup[ggid], _ = m["is_ratio"].(bool)
	}
	if len(gtypeByGroup) != 982 {
		t.Fatalf("expected 982 active gacha_groups, got %d", len(gtypeByGroup))
	}
	if !isRatioByGroup["NPick00297"] {
		t.Fatalf("expected NPick00297 is_ratio=true")
	}

	gidToGroup := map[string]string{}
	for _, it := range mg["gacha_group_setting"].([]any) {
		m := it.(map[string]any)
		gid, _ := m["gacha_id"].(string)
		ggid, _ := m["gacha_group_id"].(string)
		if _, ok := gtypeByGroup[ggid]; ok {
			gidToGroup[gid] = ggid
		}
	}

	fbtSet := map[string]bool{}
	for _, it := range mg["first_basic_table"].([]any) {
		if ft, _ := it.(map[string]any)["first_table_id"].(string); ft != "" {
			fbtSet[ft] = true
		}
	}
	fspSet := map[string]bool{}
	for _, it := range mg["first_select_pick_table"].([]any) {
		if ft, _ := it.(map[string]any)["first_table_id"].(string); ft != "" {
			fspSet[ft] = true
		}
	}
	spDPLTypes := map[string]map[string]bool{}
	for _, it := range mg["providing_ratio_display_parts"].([]any) {
		m := it.(map[string]any)
		ft, _ := m["first_table_id"].(string)
		lt, _ := m["LotteryType"].(string)
		if ft != "" && lt != "" {
			if spDPLTypes[ft] == nil {
				spDPLTypes[ft] = map[string]bool{}
			}
			spDPLTypes[ft][lt] = true
		}
	}

	validParts := map[int]bool{
		4: true, 11: true, 12: true, 13: true, 14: true,
		21: true, 22: true, 23: true, 24: true,
		31: true, 32: true, 33: true, 34: true,
		41: true, 42: true,
	}

	verifyRatioResp := func(label, ep, ft, ggid string) {
		t.Helper()
		q := url.Values{}
		q.Set("firstTableId", ft)
		if ggid != "" {
			q.Set("gachaGroupId", ggid)
		}
		resp := doJSONReq(t, h, "GET", ep+"?"+q.Encode(), nil)
		resObj, ok := resp["result"].(map[string]any)
		if !ok {
			t.Fatalf("%s: missing result", label)
		}
		mgObj, ok := resObj["master_gacha"].(map[string]any)
		if !ok {
			t.Fatalf("%s: missing result.master_gacha", label)
		}
		items, ok := mgObj["providing_ratio_item"].([]any)
		if !ok || len(items) == 0 {
			t.Fatalf("%s: empty providing_ratio_item", label)
		}
		hasPickup := false
		nonPu31, nonPu32 := 0, 0
		for _, raw := range items {
			m, ok := raw.(map[string]any)
			if !ok {
				t.Fatalf("%s: non-object item", label)
			}
			pt := toInt(m["gacha_display_parts_type"], -1)
			if !validParts[pt] {
				t.Fatalf("%s: invalid gacha_display_parts_type=%d", label, pt)
			}
			rs, _ := m["providing_ratio"].(string)
			rv, err := strconv.ParseFloat(strings.TrimSpace(rs), 64)
			if err != nil || rv < 0 {
				t.Fatalf("%s: invalid providing_ratio=%q err=%v", label, rs, err)
			}
			isPu, _ := m["is_pickup"].(bool)
			if isPu {
				hasPickup = true
			} else if pt == 31 {
				nonPu31++
			} else if pt == 32 {
				nonPu32++
			}
		}
		if hasPickup && (nonPu31 == 0 || nonPu32 == 0) {
			t.Fatalf("%s: freeze invariant violated! hasPickup=true nonPu31=%d nonPu32=%d", label, nonPu31, nonPu32)
		}
	}

	// 1. Exhaustive sweep across ALL active banners' first_table_ids
	testedFTs := map[string]bool{}
	testedGroups := map[string]bool{}
	for _, it := range mg["gacha_base_info"].([]any) {
		m := it.(map[string]any)
		gid, _ := m["gacha_id"].(string)
		ggid, active := gidToGroup[gid]
		if !active {
			continue
		}
		ft, _ := m["first_table_id"].(string)
		if ft == "" {
			continue
		}
		testedGroups[ggid] = true
		if testedFTs[ft] {
			continue
		}
		testedFTs[ft] = true

		gtype := gtypeByGroup[ggid]
		if !fbtSet[ft] && !fspSet[ft] {
			t.Fatalf("active banner %s (%s) missing from both fbt and fsp", ggid, ft)
		}
		ep := "/v1/master/load_gacha_providing_ratio_master_data"
		if gtype == 3 {
			if !fspSet[ft] {
				t.Fatalf("SelectPick %s (%s) missing from first_select_pick_table", ggid, ft)
			}
			reqLTs := []string{"MainSupport", "MainMain", "SupportSupport"}
			if selLimitByGroup[ggid] == 1 {
				reqLTs = []string{"Main", "Support"}
			}
			for _, lt := range reqLTs {
				if !spDPLTypes[ft][lt] {
					t.Fatalf("SelectPick %s (%s) missing LotteryType=%s in providing_ratio_display_parts", ggid, ft, lt)
				}
			}
			ep = "/v1/master/load_gacha_providing_ratio_select_pick_master_data"
		}
		verifyRatioResp(ggid+"/"+ft, ep, ft, ggid)
	}
	if len(testedGroups) != 982 {
		t.Fatalf("expected all 982 active gacha_groups covered, got %d", len(testedGroups))
	}
	if len(testedFTs) < 800 {
		t.Fatalf("expected >= 800 unique active first_table_ids tested, got %d", len(testedFTs))
	}

	// 2. Explicit spot checks on previously crashing / broken banners
	verifyRatioResp("First_SelectPick00090_01", "/v1/master/load_gacha_providing_ratio_select_pick_master_data", "First_SelectPick00090_01", "SelectPick00090")
	verifyRatioResp("Sp90027_Step1", "/v1/master/load_gacha_providing_ratio_master_data", "First_Sp90027_Step1_01", "Sp90027_Step1")
	verifyRatioResp("NPick00297", "/v1/master/load_gacha_providing_ratio_master_data", "First_NPick00297_01", "NPick00297")

	// 3. Full SelectPick round-trip: select_character -> gacha/list (flat schema) -> ratio -> select_character_update
	selResp := doJSONReq(t, h, "POST", "/v1/gacha/select_character", map[string]any{
		"gacha_group_id":           "SelectPick00001",
		"master_character_id_list": []string{"Ch000100101", "Ch000200101"},
	})
	selRes := selResp["result"].(map[string]any)
	if selRes["gacha_group_id"] != "SelectPick00001" {
		t.Fatalf("select_character wrong gacha_group_id: %#v", selRes)
	}
	if gotIDs := strSliceFromAny(selRes["user_select_character_list"]); len(gotIDs) != 2 {
		t.Fatalf("select_character wrong user_select_character_list: %#v", selRes)
	}

	listResp := doJSONReq(t, h, "POST", "/v1/gacha/list", nil)
	flatRows := listResp["result"].(map[string]any)["UserAssetSelectPickCharacterList"].([]any)
	if len(flatRows) != 2 {
		t.Fatalf("gacha/list expected 2 flat TemporaryUserSelectCharacterList rows, got %d: %#v", len(flatRows), flatRows)
	}
	for _, r := range flatRows {
		rm := r.(map[string]any)
		if rm["gacha_group_id"] != "SelectPick00001" || rm["master_character_id"] == "" {
			t.Fatalf("gacha/list invalid flat row: %#v", rm)
		}
	}

	verifyRatioResp("SelectPick00001-selected", "/v1/master/load_gacha_providing_ratio_select_pick_master_data", "First_SelectPick00001_01", "SelectPick00001")

	updResp := doJSONReq(t, h, "POST", "/v1/gacha/select_character_update", map[string]any{
		"gacha_group_id":           "SelectPick00001",
		"master_character_id_list": []string{"Ch000100101"},
	})
	updRes := updResp["result"].(map[string]any)
	if toInt(updRes["select_pick_reset_count"], 0) != 1 {
		t.Fatalf("select_character_update expected select_pick_reset_count=1, got %#v", updRes)
	}
	if gotIDs := strSliceFromAny(updRes["user_select_character_list"]); len(gotIDs) != 1 {
		t.Fatalf("select_character_update expected 1 char, got %#v", updRes)
	}
}

func TestMyPageBgmMigrationAndChangeContract(t *testing.T) {
	// 1. Legacy save with hardcoded ["Item_MyPageBGM_0000"] migrates once to [] and sets flag.
	saveDir := t.TempDir()
	legacy := map[string]any{
		"result": map[string]any{
			"UserData": map[string]any{"id": 100001, "name": "隊長", "level": 100},
			"UserMyPageBackgroundList": map[string]any{
				"background_id": []string{"Item_MyPageBackground_0000"},
				"still_id":      []string{},
				"story_id":      []string{},
				"bgm_id":        []string{"Item_MyPageBGM_0000"},
			},
		},
	}
	raw, _ := json.Marshal(legacy)
	_ = os.WriteFile(filepath.Join(saveDir, "save_state.json"), raw, 0o644)

	gs := newTestGameState(t, saveDir)
	h := gs.NewHandler()
	ud := doJSONReq(t, h, "POST", "/v1/user/load_user_data", nil)["result"].(map[string]any)
	bg := ud["UserMyPageBackgroundList"].(map[string]any)
	if got := strSliceFromAny(bg["bgm_id"]); len(got) != 0 {
		t.Fatalf("expected one-time migration to reset legacy Item_MyPageBGM_0000 to [], got %#v", got)
	}

	// 2. Setting bgm_id must NOT wipe background_id, and survives reload (including choosing Item_MyPageBGM_0000 explicitly).
	doJSONReq(t, h, "POST", "/v1/user/change_mypage_background", map[string]any{
		"background_id": []any{},
		"still_id":      []any{},
		"story_id":      []any{},
		"bgm_id":        []any{"Item_MyPageBGM_0005"},
	})
	gs2 := newTestGameState(t, saveDir)
	h2 := gs2.NewHandler()
	ud2 := doJSONReq(t, h2, "POST", "/v1/user/load_user_data", nil)["result"].(map[string]any)
	bg2 := ud2["UserMyPageBackgroundList"].(map[string]any)
	if got := strSliceFromAny(bg2["bgm_id"]); len(got) != 1 || got[0] != "Item_MyPageBGM_0005" {
		t.Fatalf("expected chosen BGM Item_MyPageBGM_0005 to persist across reload, got %#v", got)
	}
	if got := strSliceFromAny(bg2["background_id"]); len(got) != 1 || got[0] != "Item_MyPageBackground_0000" {
		t.Fatalf("expected background_id preserved when changing BGM, got %#v", got)
	}

	// 3. Changing background with empty bgm_id must NOT wipe chosen BGM.
	doJSONReq(t, h2, "POST", "/v1/user/change_mypage_background", map[string]any{
		"background_id": []any{"Item_MyPageBackground_0002"},
		"still_id":      []any{},
		"story_id":      []any{},
		"bgm_id":        []any{},
	})
	ud3 := doJSONReq(t, h2, "POST", "/v1/user/load_user_data", nil)["result"].(map[string]any)
	bg3 := ud3["UserMyPageBackgroundList"].(map[string]any)
	if got := strSliceFromAny(bg3["background_id"]); len(got) != 1 || got[0] != "Item_MyPageBackground_0002" {
		t.Fatalf("expected updated background_id Item_MyPageBackground_0002, got %#v", got)
	}
	if got := strSliceFromAny(bg3["bgm_id"]); len(got) != 1 || got[0] != "Item_MyPageBGM_0005" {
		t.Fatalf("expected bgm_id preserved when changing background, got %#v", got)
	}

	// 4. Sending bgm_id:["none"] converts to [] without wiping background_id.
	doJSONReq(t, h2, "POST", "/v1/user/change_mypage_background", map[string]any{
		"background_id": []any{},
		"still_id":      []any{},
		"story_id":      []any{},
		"bgm_id":        []any{"none"},
	})
	ud4 := doJSONReq(t, h2, "POST", "/v1/user/load_user_data", nil)["result"].(map[string]any)
	bg4 := ud4["UserMyPageBackgroundList"].(map[string]any)
	if got := strSliceFromAny(bg4["bgm_id"]); len(got) != 0 {
		t.Fatalf("expected bgm_id:['none'] to normalize to [], got %#v", got)
	}
	if got := strSliceFromAny(bg4["background_id"]); len(got) != 1 || got[0] != "Item_MyPageBackground_0002" {
		t.Fatalf("expected background_id preserved when clearing BGM with ['none'], got %#v", got)
	}

	// 5. Explicitly choosing Item_MyPageBGM_0000 after migration must NOT be wiped back to [].
	doJSONReq(t, h2, "POST", "/v1/user/change_mypage_background", map[string]any{
		"bgm_id": []any{"Item_MyPageBGM_0000"},
	})
	gs3 := newTestGameState(t, saveDir)
	h3 := gs3.NewHandler()
	ud5 := doJSONReq(t, h3, "POST", "/v1/user/load_user_data", nil)["result"].(map[string]any)
	bg5 := ud5["UserMyPageBackgroundList"].(map[string]any)
	if got := strSliceFromAny(bg5["bgm_id"]); len(got) != 1 || got[0] != "Item_MyPageBGM_0000" {
		t.Fatalf("expected explicit user choice Item_MyPageBGM_0000 to survive reload, got %#v", got)
	}

	// 5b. Still <-> Story mutual exclusion: switching sends [] for the opposite field (not ["none"]).
	doJSONReq(t, h3, "POST", "/v1/user/change_mypage_background", map[string]any{
		"background_id": []any{},
		"still_id":      []any{},
		"story_id":      []any{"ClimaxStory_0001"},
		"bgm_id":        []any{},
	})
	udStory := doJSONReq(t, h3, "POST", "/v1/user/load_user_data", nil)["result"].(map[string]any)
	bgStory := udStory["UserMyPageBackgroundList"].(map[string]any)
	if got := strSliceFromAny(bgStory["story_id"]); len(got) != 1 || got[0] != "ClimaxStory_0001" {
		t.Fatalf("expected story_id ClimaxStory_0001, got %#v", got)
	}
	if got := strSliceFromAny(bgStory["still_id"]); len(got) != 0 {
		t.Fatalf("expected still_id cleared when setting story_id, got %#v", got)
	}
	if got := strSliceFromAny(bgStory["background_id"]); len(got) != 1 || got[0] != "Item_MyPageBackground_0002" {
		t.Fatalf("expected background_id preserved when setting story_id, got %#v", got)
	}
	if got := strSliceFromAny(bgStory["bgm_id"]); len(got) != 1 || got[0] != "Item_MyPageBGM_0000" {
		t.Fatalf("expected bgm_id preserved when setting story_id, got %#v", got)
	}

	doJSONReq(t, h3, "POST", "/v1/user/change_mypage_background", map[string]any{
		"background_id": []any{},
		"still_id":      []any{"Item_Still_0001"},
		"story_id":      []any{},
		"bgm_id":        []any{},
	})
	udStill := doJSONReq(t, h3, "POST", "/v1/user/load_user_data", nil)["result"].(map[string]any)
	bgStill := udStill["UserMyPageBackgroundList"].(map[string]any)
	if got := strSliceFromAny(bgStill["still_id"]); len(got) != 1 || got[0] != "Item_Still_0001" {
		t.Fatalf("expected still_id Item_Still_0001, got %#v", got)
	}
	if got := strSliceFromAny(bgStill["story_id"]); len(got) != 0 {
		t.Fatalf("expected story_id cleared when switching to still_id, got %#v", got)
	}
	if got := strSliceFromAny(bgStill["background_id"]); len(got) != 1 || got[0] != "Item_MyPageBackground_0002" {
		t.Fatalf("expected background_id preserved when setting still_id, got %#v", got)
	}
	if got := strSliceFromAny(bgStill["bgm_id"]); len(got) != 1 || got[0] != "Item_MyPageBGM_0000" {
		t.Fatalf("expected bgm_id preserved when setting still_id, got %#v", got)
	}

	doJSONReq(t, h3, "POST", "/v1/user/change_mypage_background", map[string]any{
		"background_id": []any{},
		"still_id":      []any{},
		"story_id":      []any{"ClimaxStory_0002"},
		"bgm_id":        []any{},
	})
	udStory2 := doJSONReq(t, h3, "POST", "/v1/user/load_user_data", nil)["result"].(map[string]any)
	bgStory2 := udStory2["UserMyPageBackgroundList"].(map[string]any)
	if got := strSliceFromAny(bgStory2["story_id"]); len(got) != 1 || got[0] != "ClimaxStory_0002" {
		t.Fatalf("expected story_id ClimaxStory_0002, got %#v", got)
	}
	if got := strSliceFromAny(bgStory2["still_id"]); len(got) != 0 {
		t.Fatalf("expected still_id cleared when switching back to story_id, got %#v", got)
	}
	if got := strSliceFromAny(bgStory2["background_id"]); len(got) != 1 || got[0] != "Item_MyPageBackground_0002" {
		t.Fatalf("expected background_id preserved when switching back to story_id, got %#v", got)
	}
	if got := strSliceFromAny(bgStory2["bgm_id"]); len(got) != 1 || got[0] != "Item_MyPageBGM_0000" {
		t.Fatalf("expected bgm_id preserved when switching back to story_id, got %#v", got)
	}

	// 6. Corrupted slot_3 scenario: background_id=[], still_id=[], story_id=[], bgm_id=["none"] auto-heals.
	saveDirSlot3 := t.TempDir()
	corrupt := map[string]any{
		"result": map[string]any{
			"UserData": map[string]any{"id": 100001, "name": "隊長", "level": 1},
			"UserMyPageBackgroundList": map[string]any{
				"background_id": []string{},
				"still_id":      []string{},
				"story_id":      []string{},
				"bgm_id":        []string{"none"},
			},
		},
	}
	rawCorrupt, _ := json.Marshal(corrupt)
	_ = os.WriteFile(filepath.Join(saveDirSlot3, "save_state.json"), rawCorrupt, 0o644)
	gsCorrupt := newTestGameState(t, saveDirSlot3)
	hCorrupt := gsCorrupt.NewHandler()
	udCorrupt := doJSONReq(t, hCorrupt, "POST", "/v1/user/load_user_data", nil)["result"].(map[string]any)
	bgCorrupt := udCorrupt["UserMyPageBackgroundList"].(map[string]any)
	if got := strSliceFromAny(bgCorrupt["bgm_id"]); len(got) != 0 {
		t.Fatalf("expected corrupted ['none'] bgm_id to heal to [], got %#v", got)
	}
	if got := strSliceFromAny(bgCorrupt["background_id"]); len(got) != 1 || got[0] != "Item_MyPageBackground_0000" {
		t.Fatalf("expected empty background_id to heal to Item_MyPageBackground_0000, got %#v", got)
	}
}

func TestFreshStartOfficialStarterPair(t *testing.T) {
	saveDir := t.TempDir()
	gs := newTestGameState(t, saveDir)
	b, err := gs.CoreFS.ReadFile("seed", "fresh_start_user_data.json")
	if err != nil {
		t.Fatalf("read fresh_start_user_data.json: %v", err)
	}
	var seed map[string]any
	if err := json.Unmarshal(b, &seed); err != nil {
		t.Fatalf("unmarshal fresh_start_user_data.json: %v", err)
	}
	res := seed["result"].(map[string]any)
	cl := res["CharacterList"].(map[string]any)
	mains := cl["mainCharacterList"].([]any)
	supps := cl["supportCharacterList"].([]any)
	if len(mains) != 2 || len(supps) != 0 {
		t.Fatalf("expected 2 main + 0 support starters, got %d main + %d support", len(mains), len(supps))
	}
	gotMains := []string{
		mains[0].(map[string]any)["master_character_id"].(string),
		mains[1].(map[string]any)["master_character_id"].(string),
	}
	if gotMains[0] != "Ch000100101" || gotMains[1] != "Ch000200102" {
		t.Fatalf("expected starters [Ch000100101 Ch000200102], got %v", gotMains)
	}
	form := res["UserData"].(map[string]any)["last_battle_formation"].(map[string]any)
	bf := strSliceFromAny(form["battle_formation"])
	fid := strSliceFromAny(form["formation_id"])
	prio := form["action_priority"].([]any)
	if len(bf) != 2 || len(fid) != 2 || len(prio) != 2 || bf[0] != "Ch000100101" || bf[1] != "Ch000200102" {
		t.Fatalf("unexpected fresh_formation: %#v", form)
	}
	bg := res["UserMyPageBackgroundList"].(map[string]any)
	if got := strSliceFromAny(bg["bgm_id"]); len(got) != 0 {
		t.Fatalf("expected fresh seed bgm_id=[], got %#v", got)
	}
}

func TestTutorialAndMutationRTTNarrowing(t *testing.T) {
	gs := newTestGameState(t, t.TempDir())
	excluded := []string{
		"abyssal_maze/update",
		"character/favorite",
		"character/update_profile",
		"baggage/lock",
		"baggage/lock_item",
		"baggage/set_auto_sell_item",
		"training_board/get_info",
		"memory_book/list",
		"master_rank/info",
		"legend_mastery/info",
	}
	for _, ep := range excluded {
		if gs.isMinRTTMutationEndpoint(ep) {
			t.Fatalf("non-mutation endpoint %q must be excluded from MinMutationRTT", ep)
		}
	}
	included := []string{
		"gacha/roll",
		"gacha/select_character",
		"gacha/select_character_update",
		"battle/win",
		"battle/fail",
		"quest/end",
		"quest/end_adv",
		"quest/skip",
		"tutorial/progress",
		"tutorial/skip",
		"board_game/roll",
		"slot/play",
		"shop/exchange",
		"mission/receive_limited_reward",
		"present/receive_all",
		"select_ticket/use",
		"abyssal_maze/reset",
		"abyssal_maze/select_door",
		"abyssal_maze/select_effect",
		"abyssal_maze/select_preset",
		"character/enhance",
		"baggage/enhanceEquipmentByItem",
		"training_board/upgrade_board",
		"master_rank/release_jewel",
		"memory_book/release_memory",
		"legend_mastery/enhance_legend",
		"user/change_mypage_background",
	}
	for _, ep := range included {
		if !gs.isMinRTTMutationEndpoint(ep) {
			t.Fatalf("mutation endpoint %q must remain in MinMutationRTT", ep)
		}
	}
}
