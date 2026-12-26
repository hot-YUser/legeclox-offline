package offlinecore

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func (gs *GameState) handleConsoleAPI(w http.ResponseWriter, r *http.Request) {
	if !gs.checkConsoleSecurity(w, r, true) {
		return
	}
	w = &consoleResponseWriter{ResponseWriter: w}
	if r.Method == http.MethodOptions {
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
	if strings.HasPrefix(r.URL.Path, "/console/api/translations/") {
		gs.handleTranslationsConsoleAPI(w, r)
		return
	}
	if r.URL.Path == "/console/api/save/inspector" ||
		r.URL.Path == "/console/api/save/catalog" ||
		r.URL.Path == "/console/api/save/mutate" ||
		r.URL.Path == "/console/api/save/undo" {
		gs.handleSaveEditorAPI(w, r)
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
		ecoMode := "sandbox"
		if gs.Slots != nil {
			activeSlotID = gs.Slots.ActiveSlotID
			if sm := gs.findSlotMetaLocked(activeSlotID); sm != nil {
				ecoMode = normalizeEconomyMode(sm.EconomyMode, sm.Mode)
			}
		}
		rank, masterRank, tutDone := 1, 0, false
		if ud, ok := res["UserData"].(map[string]any); ok {
			rank = toInt(ud["level"], 1)
			masterRank = toInt(ud["master_rank"], 0)
			if toInt(ud["tutorialStage"], 0) >= 100 {
				tutDone = true
			}
		}
		if tp, ok := res["TutorialProgress"].(map[string]any); ok && toInt(tp["Stage"], 0) >= 100 {
			tutDone = true
		}
		mainPart, mainChapter := gs.computeMainProgressLocked(res)
		slotsList := gs.listSlotsLocked()
		resolvedCL := gs.resolvedConsoleLangLocked(r.Header.Get("Accept-Language"))
		gameRunning, gamePID, needsRestart := gs.GameProcessStatus()
		wv2Ready := gs.WebView2Ready
		embeddedWV := gs.embeddedWebView
		if embeddedWV {
			wv2Ready = true
		}
		if gs.Platform == "dgs" {
			wv2Ready = true
		}
		cfgSnap := gs.Cfg
		if cfgSnap.GachaPinnedIDs != nil {
			cfgSnap.GachaPinnedIDs = append([]string(nil), cfgSnap.GachaPinnedIDs...)
		}
		logsSnap := make([]RequestLogEntry, len(gs.LogBuf))
		copy(logsSnap, gs.LogBuf)
		assetsReady := gs.IsFullAssetsReady()
		out := map[string]any{
			"version":               ReleaseVersion,
			"platform":              gs.Platform,
			"port":                  gs.Port,
			"config":                cfgSnap,
			"resolved_console_lang": resolvedCL,
			"economy_mode":          ecoMode,
			"rank":                  rank,
			"master_rank":           masterRank,
			"main_part":             mainPart,
			"main_chapter":          mainChapter,
			"tutorial_done":         tutDone,
			"main_chars":            mainCnt,
			"supp_chars":            suppCnt,
			"stories":               storyCnt,
			"save_dir":              gs.SaveDir,
			"active_slot_id":        activeSlotID,
			"slots":                 slotsList,
			"base_dir":              gs.BaseDir,
			"assets_root":           gs.AssetsRoot,
			"archive_dir":           gs.ArchiveDir,
			"game_exe":              gs.GameExe,
			"game_running":          gameRunning,
			"game_pid":              gamePID,
			"webview2_ready":        wv2Ready,
			"embedded_webview":      embeddedWV,
			"needs_game_restart":    needsRestart,
			"assets_ready":          assetsReady,
			"assets_base":           assetsReady,
			"overlay_tw":            gs.hasOverlayDir("zh-TW"),
			"overlay_en":            gs.hasOverlayDir("en"),
			"logs":                  logsSnap,
		}
		gs.mu.Unlock()
		if gs.Packs != nil {
			out["packs"] = gs.Packs.Status()
		}
		trStatus := gs.TranslationStatus()
		out["translation_mode"] = trStatus.Mode
		out["translations"] = trStatus
		writeJSON(w, 200, out)

	case "/console/api/locales":
		lang := r.URL.Query().Get("lang")
		if lang == "" || strings.EqualFold(lang, "auto") {
			gs.mu.RLock()
			lang = gs.resolvedConsoleLangLocked(r.Header.Get("Accept-Language"))
			gs.mu.RUnlock()
		} else if norm := normalizeConsoleLang(lang); norm != "" {
			lang = norm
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
		rawBody, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
		if err != nil {
			writeJSON(w, 400, map[string]any{"error": err.Error()})
			return
		}
		var rawFields map[string]any
		if err := json.Unmarshal(rawBody, &rawFields); err != nil {
			writeJSON(w, 400, map[string]any{"error": err.Error()})
			return
		}
		applyConfigUpdate := func(base Config) (Config, error) {
			nc := base
			if nc.GachaPinnedIDs != nil {
				nc.GachaPinnedIDs = append([]string(nil), nc.GachaPinnedIDs...)
			}
			if err := json.Unmarshal(rawBody, &nc); err != nil {
				return nc, err
			}
			nc.Language = gs.langKey(nc.Language)
			nc.SaveMode = normalizeSlotMode(nc.SaveMode)
			if nc.ConsoleLang == "" {
				nc.ConsoleLang = "auto"
			} else if !strings.EqualFold(nc.ConsoleLang, "auto") {
				if norm := normalizeConsoleLang(nc.ConsoleLang); norm != "" {
					nc.ConsoleLang = norm
				} else {
					nc.ConsoleLang = "auto"
				}
			} else {
				nc.ConsoleLang = "auto"
			}
			nc.HideRedDots = true
			nc.ShowAllGachas = true
			nc.UnlimitedStamina = true
			nc.TranslationMode = normalizeTranslationMode(nc.TranslationMode)
			if nc.TranslationMode == "" {
				nc.TranslationMode = "ai"
			}
			nc.AssetsBaseURL = strings.TrimSpace(nc.AssetsBaseURL)
			nc.RemoteServerURL = strings.TrimSpace(nc.RemoteServerURL)
			nc.SocialServerURL = strings.TrimSpace(nc.SocialServerURL)
			if _, hasCommURL := rawFields["community_trans_url"]; hasCommURL {
				nc.CommunityTransURL = strings.TrimSpace(nc.CommunityTransURL)
				if nc.CommunityTransURL == "" {
					switchingFromEmptyJA := base.Language == "ja" && strings.TrimSpace(base.CommunityTransURL) == "" && nc.Language != "ja" && !base.CommunityTransURLCleared
					if !switchingFromEmptyJA {
						nc.CommunityTransURLCleared = true
					}
				} else {
					nc.CommunityTransURLCleared = false
				}
			} else {
				nc.CommunityTransURL = strings.TrimSpace(nc.CommunityTransURL)
			}
			if defURL := DefaultCommunityTransURLForLang(nc.Language); defURL != "" && !nc.CommunityTransURLCleared {
				if nc.CommunityTransURL == "" || isDefaultCommunityTransURL(nc.CommunityTransURL) {
					nc.CommunityTransURL = defURL
				}
			}
			return nc, nil
		}

		// Snapshot config under RLock and perform JSON/URL validation strictly outside gs.mu.Lock()
		gs.mu.RLock()
		cfgPreviewBase := gs.Cfg
		if cfgPreviewBase.GachaPinnedIDs != nil {
			cfgPreviewBase.GachaPinnedIDs = append([]string(nil), cfgPreviewBase.GachaPinnedIDs...)
		}
		gs.mu.RUnlock()

		previewCfg, err := applyConfigUpdate(cfgPreviewBase)
		if err != nil {
			writeJSON(w, 400, map[string]any{"error": err.Error()})
			return
		}
		for _, check := range []struct {
			field string
			val   string
		}{
			{"assets_base_url", previewCfg.AssetsBaseURL},
			{"community_trans_url", previewCfg.CommunityTransURL},
			{"remote_server_url", previewCfg.RemoteServerURL},
			{"social_server_url", previewCfg.SocialServerURL},
		} {
			if check.val != "" {
				if verr := validateExternalURL(check.val); verr != nil {
					writeJSON(w, http.StatusBadRequest, map[string]any{
						"error":  "INVALID_EXTERNAL_URL",
						"field":  check.field,
						"detail": verr.Error(),
					})
					return
				}
			}
		}

		gs.mu.Lock()
		nc, err := applyConfigUpdate(gs.Cfg) // re-apply onto live gs.Cfg so concurrent updates (e.g. GachaPinnedIDs) are preserved
		if err != nil {
			gs.mu.Unlock()
			writeJSON(w, 400, map[string]any{"error": err.Error()})
			return
		}
		prevLang := gs.Cfg.Language
		prevTMode := gs.Cfg.TranslationMode
		prevSkipOP := gs.Cfg.SkipOpeningMovie
		gs.Cfg = nc
		ncSnap := nc
		if ncSnap.GachaPinnedIDs != nil {
			ncSnap.GachaPinnedIDs = append([]string(nil), ncSnap.GachaPinnedIDs...)
		}
		if prevLang != nc.Language || prevTMode != nc.TranslationMode {
			gs.invalidateTranslationCachesLocked()
		}
		gs.syncDefaultPlayerNameLocked()
		gs.bumpGachaGenLocked()
		_ = gs.saveConfigLocked()
		gs.writeHookIniLocked()
		mgr := gs.I18n
		plat := gs.Platform
		gs.mu.Unlock()

		if plat == "winr" && gs.IsGameRunning() && (prevLang != nc.Language || prevSkipOP != nc.SkipOpeningMovie) {
			gs.SetNeedsGameRestart(true)
		}
		if prevLang != nc.Language || prevTMode != nc.TranslationMode {
			if mgr != nil {
				mgr.Reload(nc.Language)
			}
			gs.PurgeStaleCachedOverlayFiles("")
		}
		writeJSON(w, 200, map[string]any{"ok": true, "config": ncSnap})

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
		mode = normalizeSlotMode(mode)
		gs.Cfg.SaveMode = mode
		gs.Cfg.UnlimitedStamina = true
		if gs.Slots != nil {
			if sm := gs.findSlotMetaLocked(gs.Slots.ActiveSlotID); sm != nil {
				sm.Mode = mode
				sm.EconomyMode = defaultEconomyForMode(mode)
				if sm.PrefsEpoch <= 0 {
					sm.PrefsEpoch = 1
				}
				sm.PrefsEpoch++
			}
		}
		_ = gs.saveConfigLocked()
		gs.writeHookIniLocked()
		err := gs.loadSeedLocked(mode)
		gs.resetTransientBattleStateLocked()
		gs.enforceInfiniteCapsLocked()
		gs.syncDefaultPlayerNameLocked()
		if gs.Slots != nil && gs.Slots.ActiveSlotID != "" {
			_ = os.Remove(filepath.Join(gs.slotDir(gs.Slots.ActiveSlotID), "undo_state.json"))
		}
		gs.bumpGachaGenLocked()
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
		gs.UserData = gs.sanitizeImportedSaveLocked(parsed)
		gs.resetTransientBattleStateLocked()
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
		var req struct {
			Restart bool `json:"restart"`
		}
		if r.Body != nil {
			_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req)
		}
		pid, restarted, alreadyRunning, err := gs.LaunchOrRestartGame(req.Restart)
		if errors.Is(err, errAssetsNotReady) {
			writeJSON(w, http.StatusConflict, map[string]any{"error": "ASSETS_NOT_READY"})
			return
		}
		if alreadyRunning {
			writeJSON(w, http.StatusConflict, map[string]any{
				"error": "GAME_ALREADY_RUNNING",
				"pid":   pid,
			})
			return
		}
		if err != nil {
			code := http.StatusInternalServerError
			if err.Error() == "game executable not configured" {
				code = http.StatusBadRequest
			}
			writeJSON(w, code, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "pid": pid, "restarted": restarted})

	case "/console/api/open_dir":
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"error": "method not allowed"})
			return
		}
		if gs.Platform != "winr" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "DESKTOP_ONLY"})
			return
		}
		var req struct {
			Target string `json:"target"`
		}
		if r.Body != nil {
			_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req)
		}
		var targetDir string
		switch strings.ToLower(strings.TrimSpace(req.Target)) {
		case "save":
			targetDir = gs.SaveDir
			_ = os.MkdirAll(targetDir, 0o755)
		case "app":
			if gs.GameExe != "" {
				targetDir = filepath.Dir(gs.GameExe)
			} else if gs.AssetsRoot != "" {
				targetDir = filepath.Dir(gs.AssetsRoot)
			} else {
				targetDir = gs.SaveDir
			}
		default:
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "INVALID_TARGET"})
			return
		}
		var openErr error
		if gs.OnOpenDir != nil {
			openErr = gs.OnOpenDir(targetDir)
		} else {
			openErr = exec.Command("explorer.exe", targetDir).Start()
		}
		if openErr != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": openErr.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "path": targetDir})

	case "/console/api/ping":
		if r.Method != http.MethodGet {
			writeJSON(w, 405, map[string]any{"error": "method not allowed"})
			return
		}
		gs.mu.RLock()
		port := gs.Port
		exeDir := gs.ExeDir
		gs.mu.RUnlock()
		gameRunning, gamePID, _ := gs.GameProcessStatus()
		writeJSON(w, 200, map[string]any{
			"ok":           true,
			"app":          "legeclo_offline",
			"version":      ReleaseVersion,
			"port":         port,
			"exe_dir":      exeDir,
			"game_running": gameRunning,
			"game_pid":     gamePID,
		})

	case "/console/api/focus":
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"error": "method not allowed"})
			return
		}
		gs.mu.RLock()
		cb := gs.OnFocus
		gs.mu.RUnlock()
		if cb != nil {
			cb()
		}
		writeJSON(w, 200, map[string]any{"ok": true})

	case "/console/api/focus_game":
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"error": "method not allowed"})
			return
		}
		running, _, _ := gs.GameProcessStatus()
		gs.mu.RLock()
		cb := gs.OnFocusGame
		gs.mu.RUnlock()
		if running && cb != nil && cb() {
			writeJSON(w, 200, map[string]any{"ok": true})
			return
		}
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "GAME_NOT_RUNNING"})

	case "/console/api/launch_ticket/consume":
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"error": "method not allowed"})
			return
		}
		var req struct {
			Token string `json:"token"`
			PID   int    `json:"pid"`
		}
		if r.Body != nil {
			_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req)
		}
		ok, errCode := gs.ConsumeLaunchTicket(req.Token, req.PID)
		if !ok {
			writeJSON(w, http.StatusForbidden, map[string]any{"ok": false, "error": errCode})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})

	case "/console/api/shutdown":
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"error": "method not allowed"})
			return
		}
		if gs.Platform != "winr" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "DESKTOP_ONLY"})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
		if fl, ok := w.(http.Flusher); ok {
			fl.Flush()
		}
		if cb := gs.OnShutdown; cb != nil {
			time.AfterFunc(300*time.Millisecond, cb)
		}

	default:
		http.NotFound(w, r)
	}
}
