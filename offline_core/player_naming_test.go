package offlinecore

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func getActiveSlotNeedsName(t *testing.T, h http.Handler) bool {
	t.Helper()
	resp := doJSONReq(t, h, http.MethodGet, "/offline/slot/active", nil)
	v, ok := resp["needs_player_name"].(bool)
	if !ok {
		t.Fatalf("GET /offline/slot/active missing boolean needs_player_name: %#v", resp)
	}
	return v
}

func readSlotsIndexFile(t *testing.T, saveDir string) SlotsIndex {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(saveDir, "slots", "slots_index.json"))
	if err != nil {
		t.Fatalf("read slots_index.json: %v", err)
	}
	var idx SlotsIndex
	if err := json.Unmarshal(b, &idx); err != nil {
		t.Fatalf("parse slots_index.json: %v", err)
	}
	return idx
}

func findSlotMetaInIndex(idx SlotsIndex, id string) *SaveSlotMeta {
	for _, s := range idx.Slots {
		if s.ID == id {
			return s
		}
	}
	return nil
}

func doRawJSONStatus(t *testing.T, h http.Handler, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s %s invalid JSON (status=%d): %v body=%s", method, path, rec.Code, err, rec.Body.String())
	}
	return rec.Code, out
}

func TestPlayerNamingInitialCreateAndResetModes(t *testing.T) {
	modes := []string{"full_max", "part1_clear", "fresh"}

	// 1. Initial creation via NewGameState (loadSeedLocked) for each mode
	for _, mode := range modes {
		t.Run("init_"+mode, func(t *testing.T) {
			saveDir := t.TempDir()
			cfg := DefaultConfig("zh-TW", "zh-TW")
			cfg.SaveMode = mode
			cfgBytes, err := json.Marshal(cfg)
			if err != nil {
				t.Fatalf("marshal config: %v", err)
			}
			if err := os.WriteFile(filepath.Join(saveDir, "config.json"), cfgBytes, 0o644); err != nil {
				t.Fatalf("write config: %v", err)
			}
			gs := newTestGameState(t, saveDir)
			h := gs.NewHandler()
			if !getActiveSlotNeedsName(t, h) {
				t.Fatalf("mode %s initial slot must require player name", mode)
			}
			gs.mu.RLock()
			res := gs.resultMapReadLocked()
			flag, _ := res["offline_needs_player_name"].(bool)
			gs.mu.RUnlock()
			if !flag {
				t.Fatalf("mode %s initial save missing offline_needs_player_name=true", mode)
			}
		})
	}

	// 2. buildSeedObjectLocked bytes, slot create (switch true/false), and slot reset for all 3 modes
	saveDir := t.TempDir()
	gs := newTestGameState(t, saveDir)
	h := gs.NewHandler()

	for _, mode := range modes {
		gs.mu.Lock()
		seedObj, seedBytes, err := gs.buildSeedObjectLocked(mode)
		gs.mu.Unlock()
		if err != nil {
			t.Fatalf("buildSeedObjectLocked(%s): %v", mode, err)
		}
		if res, _ := seedObj["result"].(map[string]any); res["offline_needs_player_name"] != true {
			t.Fatalf("buildSeedObjectLocked(%s) seedObj missing offline_needs_player_name=true", mode)
		}
		var decoded map[string]any
		if err := json.Unmarshal(seedBytes, &decoded); err != nil {
			t.Fatalf("unmarshal seedBytes(%s): %v", mode, err)
		}
		if res, _ := decoded["result"].(map[string]any); res["offline_needs_player_name"] != true {
			t.Fatalf("buildSeedObjectLocked(%s) seedBytes missing offline_needs_player_name=true", mode)
		}

		// Create inactive slot then switch
		crOff := doJSONReq(t, h, http.MethodPost, "/console/api/slots/create", map[string]any{
			"name":   "BG_" + mode,
			"mode":   mode,
			"switch": false,
		})
		bgID := crOff["slot"].(map[string]any)["id"].(string)
		doJSONReq(t, h, http.MethodPost, "/console/api/slots/select", map[string]any{"slot_id": bgID})
		if !getActiveSlotNeedsName(t, h) {
			t.Fatalf("created (switch=false) mode %s slot must require player name", mode)
		}

		// Create active slot
		cr := doJSONReq(t, h, http.MethodPost, "/console/api/slots/create", map[string]any{
			"name":   "Create_" + mode,
			"mode":   mode,
			"switch": true,
		})
		slotID := cr["active_slot_id"].(string)
		if !getActiveSlotNeedsName(t, h) {
			t.Fatalf("created mode %s slot must require player name", mode)
		}

		// Satisfy naming then reset slot -> must require player name again
		doJSONReq(t, h, http.MethodPost, "/v1/user/create_player_account", map[string]any{
			"playerName": "Named_" + mode,
		})
		if getActiveSlotNeedsName(t, h) {
			t.Fatalf("mode %s slot should clear needs_player_name after create_player_account", mode)
		}
		doJSONReq(t, h, http.MethodPost, "/console/api/slots/reset", map[string]any{
			"slot_id": slotID,
			"mode":    mode,
		})
		if !getActiveSlotNeedsName(t, h) {
			t.Fatalf("reset mode %s slot must require player name again", mode)
		}
	}
}

func TestPlayerNamingCreateAccountPersistenceAndValidation(t *testing.T) {
	saveDir := t.TempDir()
	gs := newTestGameState(t, saveDir)
	h := gs.NewHandler()

	// Empty {} keeps contract compatibility (200) and does NOT clear flag
	code, resp := doRawJSONStatus(t, h, http.MethodPost, "/v1/user/create_player_account", map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("empty {} expected 200, got %d body=%#v", code, resp)
	}
	resObj := resp["result"].(map[string]any)
	if resObj["playerId"] != "100001" || resObj["applicationUserPassword"] == "" || resObj["session"] == "" {
		t.Fatalf("empty {} missing contract fields: %#v", resObj)
	}
	if !getActiveSlotNeedsName(t, h) {
		t.Fatalf("empty {} must NOT clear needs_player_name")
	}

	// Whitespace-only playerName returns 400 EMPTY_PLAYER_NAME and keeps flag
	code, errResp := doRawJSONStatus(t, h, http.MethodPost, "/v1/user/create_player_account", map[string]any{
		"playerName": "   ",
	})
	if code != http.StatusBadRequest || errResp["error"] != "EMPTY_PLAYER_NAME" {
		t.Fatalf("whitespace playerName expected 400 EMPTY_PLAYER_NAME, got %d body=%#v", code, errResp)
	}
	if !getActiveSlotNeedsName(t, h) {
		t.Fatalf("whitespace playerName must NOT clear needs_player_name")
	}

	// Set Traditional Chinese name
	code, resp = doRawJSONStatus(t, h, http.MethodPost, "/v1/user/create_player_account", map[string]any{
		"playerName": "  傳奇隊長  ",
	})
	if code != http.StatusOK {
		t.Fatalf("valid zh-TW name expected 200, got %d body=%#v", code, resp)
	}
	if getActiveSlotNeedsName(t, h) {
		t.Fatalf("needs_player_name should be false after setting zh-TW name")
	}

	// Verify in-memory state, save_state.json, slots_index.json summary
	gs.mu.RLock()
	res := gs.resultMapReadLocked()
	ud := res["UserData"].(map[string]any)
	gotName := ud["name"]
	customFlag, _ := res["offline_custom_player_name"].(bool)
	_, hasNeeds := res["offline_needs_player_name"]
	gs.mu.RUnlock()
	if gotName != "傳奇隊長" || !customFlag || hasNeeds {
		t.Fatalf("unexpected saved state: name=%v custom=%v hasNeeds=%v", gotName, customFlag, hasNeeds)
	}
	idx := readSlotsIndexFile(t, saveDir)
	sm := findSlotMetaInIndex(idx, idx.ActiveSlotID)
	if sm == nil || sm.PlayerName != "傳奇隊長" {
		t.Fatalf("slots_index.json summary mismatch: %#v", sm)
	}

	// Switch language and reload user data -> name must remain unchanged
	gs.mu.Lock()
	gs.Cfg.Language = "en"
	gs.syncDefaultPlayerNameLocked()
	_ = gs.saveConfigLocked()
	gs.mu.Unlock()

	udResp := doJSONReq(t, h, http.MethodPost, "/v1/user/load_user_data", nil)["result"].(map[string]any)
	if udResp["UserData"].(map[string]any)["name"] != "傳奇隊長" {
		t.Fatalf("load_user_data overwrote custom zh-TW name: %#v", udResp["UserData"].(map[string]any)["name"])
	}

	// Reload from disk in a fresh GameState
	gs2 := newTestGameState(t, saveDir)
	h2 := gs2.NewHandler()
	if getActiveSlotNeedsName(t, h2) {
		t.Fatalf("reloaded named slot must keep needs_player_name=false")
	}
	udResp2 := doJSONReq(t, h2, http.MethodPost, "/v1/user/load_user_data", nil)["result"].(map[string]any)
	if udResp2["UserData"].(map[string]any)["name"] != "傳奇隊長" {
		t.Fatalf("reloaded GameState lost custom zh-TW name: %#v", udResp2["UserData"].(map[string]any)["name"])
	}

	// Japanese name on a fresh slot via create_dmm_*
	doJSONReq(t, h2, http.MethodPost, "/console/api/slots/create", map[string]any{
		"name":   "JP Slot",
		"mode":   "fresh",
		"switch": true,
	})
	if !getActiveSlotNeedsName(t, h2) {
		t.Fatalf("new JP slot must require player name")
	}
	code, resp = doRawJSONStatus(t, h2, http.MethodPost, "/v1/user/create_dmm_player_account", map[string]any{
		"player_name": "エル",
	})
	if code != http.StatusOK {
		t.Fatalf("create_dmm_player_account expected 200, got %d body=%#v", code, resp)
	}
	if getActiveSlotNeedsName(t, h2) {
		t.Fatalf("needs_player_name should be false after create_dmm_player_account")
	}
	gs2.mu.Lock()
	gs2.Cfg.Language = "ja"
	gs2.syncDefaultPlayerNameLocked()
	gs2.mu.Unlock()
	idx2 := readSlotsIndexFile(t, saveDir)
	sm2 := findSlotMetaInIndex(idx2, idx2.ActiveSlotID)
	if sm2 == nil || sm2.PlayerName != "エル" {
		t.Fatalf("slots_index.json summary mismatch for JP name: %#v", sm2)
	}
	udJP := doJSONReq(t, h2, http.MethodPost, "/v1/user/load_user_data", nil)["result"].(map[string]any)
	if udJP["UserData"].(map[string]any)["name"] != "エル" {
		t.Fatalf("load_user_data overwrote JP name: %#v", udJP["UserData"].(map[string]any)["name"])
	}

	// Default-looking custom name ("Captain") under zh-TW must stay "Captain"
	doJSONReq(t, h2, http.MethodPost, "/console/api/slots/create", map[string]any{
		"name":   "DefaultLike",
		"mode":   "fresh",
		"switch": true,
	})
	doJSONReq(t, h2, http.MethodPost, "/v1/user/create_player_account", map[string]any{
		"name": "Captain",
	})
	gs2.mu.Lock()
	gs2.Cfg.Language = "zh-TW"
	gs2.syncDefaultPlayerNameLocked()
	gs2.mu.Unlock()
	udDefLike := doJSONReq(t, h2, http.MethodPost, "/v1/user/load_user_data", nil)["result"].(map[string]any)
	if udDefLike["UserData"].(map[string]any)["name"] != "Captain" {
		t.Fatalf("custom name 'Captain' must not be overwritten on zh-TW switch: %#v", udDefLike["UserData"].(map[string]any)["name"])
	}
	idx3 := readSlotsIndexFile(t, saveDir)
	if sm3 := findSlotMetaInIndex(idx3, idx3.ActiveSlotID); sm3 == nil || sm3.PlayerName != "Captain" {
		t.Fatalf("slots_index.json summary overwrote custom 'Captain': %#v", sm3)
	}
}

func TestPlayerNamingDuplicateImportAndLegacyNoSelfHeal(t *testing.T) {
	saveDir := t.TempDir()
	gs := newTestGameState(t, saveDir)
	h := gs.NewHandler()

	// slot_1 starts unnamed
	if !getActiveSlotNeedsName(t, h) {
		t.Fatalf("slot_1 should initially require player name")
	}

	// Duplicate unnamed slot -> copy remains unnamed
	dupUnnamed := doJSONReq(t, h, http.MethodPost, "/console/api/slots/duplicate", map[string]any{
		"slot_id": "slot_1",
		"name":    "Unnamed Copy",
	})
	dupUnnamedID := dupUnnamed["slot"].(map[string]any)["id"].(string)
	doJSONReq(t, h, http.MethodPost, "/console/api/slots/select", map[string]any{"slot_id": dupUnnamedID})
	if !getActiveSlotNeedsName(t, h) {
		t.Fatalf("duplicate of unnamed slot must remain needs_player_name=true")
	}

	// Name slot_1 then duplicate -> copy does NOT require naming
	doJSONReq(t, h, http.MethodPost, "/console/api/slots/select", map[string]any{"slot_id": "slot_1"})
	doJSONReq(t, h, http.MethodPost, "/v1/user/create_player_account", map[string]any{"playerName": "已取名"})
	dupNamed := doJSONReq(t, h, http.MethodPost, "/console/api/slots/duplicate", map[string]any{
		"slot_id": "slot_1",
		"name":    "Named Copy",
	})
	dupNamedID := dupNamed["slot"].(map[string]any)["id"].(string)
	doJSONReq(t, h, http.MethodPost, "/console/api/slots/select", map[string]any{"slot_id": dupNamedID})
	if getActiveSlotNeedsName(t, h) {
		t.Fatalf("duplicate of named slot must NOT require player name")
	}

	// Import save without offline_needs_player_name -> must NOT force needs_player_name=true
	imported := map[string]any{
		"result": map[string]any{
			"UserData": map[string]any{
				"name":  "導入隊長",
				"level": 50,
			},
		},
	}
	doJSONReq(t, h, http.MethodPost, "/console/api/slots/import?slot_id="+dupUnnamedID, imported)
	doJSONReq(t, h, http.MethodPost, "/console/api/slots/select", map[string]any{"slot_id": dupUnnamedID})
	if getActiveSlotNeedsName(t, h) {
		t.Fatalf("imported save without flag must NOT force needs_player_name=true")
	}

	// Legacy save on disk without offline_needs_player_name -> no self-heal
	legacyDir := t.TempDir()
	legacySlotDir := filepath.Join(legacyDir, "slots", "slot_1")
	if err := os.MkdirAll(legacySlotDir, 0o755); err != nil {
		t.Fatalf("mkdir legacy slot: %v", err)
	}
	legacySave := map[string]any{
		"result": map[string]any{
			"UserData": map[string]any{
				"name":  "隊長",
				"level": 10,
			},
		},
	}
	legacySaveBytes, _ := json.Marshal(legacySave)
	if err := os.WriteFile(filepath.Join(legacySlotDir, "save_state.json"), legacySaveBytes, 0o644); err != nil {
		t.Fatalf("write legacy save: %v", err)
	}
	legacyIdx := SlotsIndex{
		ActiveSlotID: "slot_1",
		NextSeq:      2,
		Slots: []*SaveSlotMeta{
			{ID: "slot_1", Name: "Legacy", Mode: "full_max", EconomyMode: "sandbox", PrefsEpoch: 1},
		},
	}
	legacyIdxBytes, _ := json.Marshal(legacyIdx)
	if err := os.WriteFile(filepath.Join(legacyDir, "slots", "slots_index.json"), legacyIdxBytes, 0o644); err != nil {
		t.Fatalf("write legacy index: %v", err)
	}
	gsLegacy := newTestGameState(t, legacyDir)
	if getActiveSlotNeedsName(t, gsLegacy.NewHandler()) {
		t.Fatalf("legacy save without offline_needs_player_name must NOT auto-heal to needs_player_name=true")
	}
}

func TestPlayerNamingChangeNameClearsFlagAndUpdatesSummary(t *testing.T) {
	saveDir := t.TempDir()
	gs := newTestGameState(t, saveDir)
	h := gs.NewHandler()

	if !getActiveSlotNeedsName(t, h) {
		t.Fatalf("expected initial needs_player_name=true")
	}
	// Whitespace-only rename must not clear flag
	doJSONReq(t, h, http.MethodPost, "/v1/user/change_player_name", map[string]any{"alterName": "   "})
	if !getActiveSlotNeedsName(t, h) {
		t.Fatalf("whitespace change_player_name must NOT clear needs_player_name")
	}

	// Valid rename clears flag and updates slot summary on disk
	resp := doJSONReq(t, h, http.MethodPost, "/v1/user/change_player_name", map[string]any{"alterName": "新名稱"})
	if resp["result"].(map[string]any)["alterName"] != "新名稱" {
		t.Fatalf("unexpected change_player_name response: %#v", resp)
	}
	if getActiveSlotNeedsName(t, h) {
		t.Fatalf("change_player_name must clear needs_player_name")
	}
	idx := readSlotsIndexFile(t, saveDir)
	sm := findSlotMetaInIndex(idx, idx.ActiveSlotID)
	if sm == nil || sm.PlayerName != "新名稱" {
		t.Fatalf("slots_index.json summary not updated after change_player_name: %#v", sm)
	}
}

func TestPlayerNamingCreateAccountZeroMinMutationRTT(t *testing.T) {
	saveDir := t.TempDir()
	gs := newTestGameState(t, saveDir)
	gs.MinMutationRTT = 250 * time.Millisecond
	h := gs.NewHandler()

	start := time.Now()
	code, resp := doRawJSONStatus(t, h, http.MethodPost, "/v1/user/create_player_account", map[string]any{
		"playerName": "即時隊長",
	})
	elapsed := time.Since(start)
	if code != http.StatusOK {
		t.Fatalf("create_player_account expected 200, got %d body=%#v", code, resp)
	}
	if elapsed >= 100*time.Millisecond {
		t.Fatalf("create_player_account must bypass MinMutationRTT (250ms), took %v", elapsed)
	}
}
