package offlinecore

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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
	if len(gotBgms) != 1 || gotBgms[0] != "Item_MyPageBGM_0000" {
		t.Fatalf("expected repaired default BGM, got %#v", gotBgms)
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
