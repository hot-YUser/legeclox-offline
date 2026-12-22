package offlinecore

import (
	"encoding/json"
	"io"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
)

func (gs *GameState) handleConsoleAPI(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		writeCommonHeaders(w)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/console/api/slots") {
		gs.handleSlotsConsoleAPI(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/console/api/gacha/") {
		gs.handleConsoleGachaAPI(w, r)
		return
	}

	switch r.URL.Path {
	case "/console/api/status":
		gs.mu.Lock()
		res := gs.resultMapLocked()
		mainCnt, suppCnt, storyCnt := 0, 0, 0
		if cl, ok := res["CharacterList"].(map[string]any); ok {
			if a, ok := cl["mainCharacterList"].([]any); ok {
				mainCnt = len(a)
			}
			if a, ok := cl["supportCharacterList"].([]any); ok {
				suppCnt = len(a)
			}
		}
		if a, ok := res["UserCharacterStoryList"].([]any); ok {
			storyCnt = len(a)
		}
		activeSlotID := ""
		if gs.Slots != nil {
			activeSlotID = gs.Slots.ActiveSlotID
		}
		slotsList := gs.listSlotsLocked()
		out := map[string]any{
			"platform":       gs.Platform,
			"port":           gs.Port,
			"config":         gs.Cfg,
			"main_chars":     mainCnt,
			"supp_chars":     suppCnt,
			"stories":        storyCnt,
			"save_dir":       gs.SaveDir,
			"active_slot_id": activeSlotID,
			"slots":          slotsList,
			"base_dir":       gs.BaseDir,
			"assets_root":    gs.AssetsRoot,
			"archive_dir":    gs.ArchiveDir,
			"game_exe":       gs.GameExe,
			"assets_base":    gs.IsBaseAssetsReady(),
			"overlay_tw":     gs.hasOverlayDir("zh-TW"),
			"overlay_en":     gs.hasOverlayDir("en"),
			"logs":           gs.LogBuf,
		}
		gs.mu.Unlock()
		if gs.Packs != nil {
			out["packs"] = gs.Packs.Status()
		}
		writeJSON(w, 200, out)

	case "/console/api/locales":
		lang := r.URL.Query().Get("lang")
		if lang == "" {
			gs.mu.RLock()
			lang = gs.Cfg.ConsoleLang
			gs.mu.RUnlock()
		}
		b, err := gs.CoreFS.ReadFile("locales", lang+"/console.json")
		if err != nil {
			b, _ = gs.CoreFS.ReadFile("locales", "zh-TW/console.json")
		}
		if len(b) == 0 {
			b = []byte("{}")
		}
		writeRawJSON(w, 200, b)

	case "/console/api/ui_dict":
		// Runtime string-guessing dictionary permanently removed in trilingual 5.1.0 architecture.
		writeRawJSON(w, 200, []byte("{}"))

	case "/console/api/config":
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"error": "method not allowed"})
			return
		}
		gs.mu.Lock()
		nc := gs.Cfg // preserve omitted fields cleanly
		if err := json.NewDecoder(r.Body).Decode(&nc); err != nil {
			gs.mu.Unlock()
			writeJSON(w, 400, map[string]any{"error": err.Error()})
			return
		}
		nc.Language = gs.langKey(nc.Language)
		if nc.SaveMode != "fresh" {
			nc.SaveMode = "full_max"
		}
		if nc.ConsoleLang == "" {
			nc.ConsoleLang = "zh-TW"
		}
		gs.Cfg = nc
		gs.syncDefaultPlayerNameLocked()
		_ = gs.saveConfigLocked()
		gs.writeHookIniLocked()
		gs.mu.Unlock()
		writeJSON(w, 200, map[string]any{"ok": true, "config": nc})

	case "/console/api/save/reset":
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"error": "method not allowed"})
			return
		}
		body := readJSONBody(r)
		mode := strField(body, "mode")
		gs.mu.Lock()
		if mode == "" {
			mode = gs.Cfg.SaveMode
		}
		if mode != "fresh" {
			mode = "full_max"
		}
		gs.Cfg.SaveMode = mode
		gs.Cfg.UnlimitedStamina = true
		if gs.Slots != nil {
			if sm := gs.findSlotMetaLocked(gs.Slots.ActiveSlotID); sm != nil {
				sm.Mode = mode
				if sm.PrefsEpoch <= 0 {
					sm.PrefsEpoch = 1
				}
				sm.PrefsEpoch++
			}
		}
		_ = gs.saveConfigLocked()
		gs.writeHookIniLocked()
		err := gs.loadSeedLocked(mode)
		gs.enforceInfiniteCapsLocked()
		_ = gs.saveUserDataLocked()
		gs.GachaHist = []any{}
		_ = gs.saveGachaHistLocked()
		_ = gs.saveSlotsIndexLocked()
		gs.mu.Unlock()
		if err != nil {
			writeJSON(w, 500, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "mode": mode})

	case "/console/api/save/export":
		gs.mu.RLock()
		b, _ := json.MarshalIndent(gs.UserData, "", "  ")
		gs.mu.RUnlock()
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Content-Disposition", "attachment; filename=legeclo_offline_save.json")
		_, _ = w.Write(b)

	case "/console/api/save/import":
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"error": "method not allowed"})
			return
		}
		raw, err := io.ReadAll(io.LimitReader(r.Body, 32<<20))
		if err != nil {
			writeJSON(w, 400, map[string]any{"error": err.Error()})
			return
		}
		var parsed map[string]any
		if err := json.Unmarshal(raw, &parsed); err != nil {
			writeJSON(w, 400, map[string]any{"error": "invalid json"})
			return
		}
		if parsed["result"] == nil {
			if parsed["UserData"] != nil {
				parsed = map[string]any{"result": parsed}
			} else {
				writeJSON(w, 400, map[string]any{"error": "missing result/UserData"})
				return
			}
		}
		gs.mu.Lock()
		gs.UserData = gs.normalizeImportedSaveLocked(parsed)
		_ = gs.saveUserDataLocked()
		gs.mu.Unlock()
		writeJSON(w, 200, map[string]any{"ok": true})

	case "/console/api/packs/status":
		if gs.Packs == nil {
			writeJSON(w, 200, map[string]any{"state": "idle", "packs": []any{}})
			return
		}
		writeJSON(w, 200, gs.Packs.Status())

	case "/console/api/packs/download":
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"error": "method not allowed"})
			return
		}
		if gs.Packs == nil {
			writeJSON(w, 400, map[string]any{"error": "pack manager unavailable"})
			return
		}
		var req struct {
			Scope   string   `json:"scope"`
			PackIDs []string `json:"pack_ids"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Scope == "" && len(req.PackIDs) == 0 {
			req.Scope = "required"
		}
		if err := gs.Packs.StartDownload(req.Scope, req.PackIDs); err != nil {
			writeJSON(w, 409, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "status": gs.Packs.Status()})

	case "/console/api/packs/cancel":
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"error": "method not allowed"})
			return
		}
		if gs.Packs != nil {
			gs.Packs.CancelDownload()
		}
		writeJSON(w, 200, map[string]any{"ok": true})

	case "/console/api/launch":
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"error": "method not allowed"})
			return
		}
		gs.mu.Lock()
		gs.writeHookIniLocked()
		exe := gs.GameExe
		gs.mu.Unlock()
		if exe == "" {
			writeJSON(w, 400, map[string]any{"error": "game executable not configured"})
			return
		}
		cmd := exec.Command(exe, "/open_id=100001", "/pf_access_token=offline-token")
		cmd.Dir = filepath.Dir(exe)
		if err := cmd.Start(); err != nil {
			writeJSON(w, 500, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "pid": cmd.Process.Pid})

	default:
		http.NotFound(w, r)
	}
}
