package offlinecore

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// SaveSlotMeta holds summary metadata for one independent save slot under <SaveDir>/slots/<id>/.
type SaveSlotMeta struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Mode        string `json:"mode"`         // "full_max", "part1_clear", or "fresh"
	EconomyMode string `json:"economy_mode"` // "normal" (authentic deduction) or "sandbox" (unlimited)
	PrefsEpoch  int    `json:"prefs_epoch"`
	PlayerName  string `json:"player_name"`
	Rank        int    `json:"rank"`
	MasterRank  int    `json:"master_rank"`
	MainPart    int    `json:"main_part"`
	MainChapter int    `json:"main_chapter"`
	MainChars   int    `json:"main_chars"`
	SuppChars   int    `json:"supp_chars"`
	CreatedAt   int64  `json:"created_at"`
	UpdatedAt   int64  `json:"updated_at"`
}

func defaultEconomyForMode(mode string) string {
	if mode == "fresh" || mode == "part1_clear" {
		return "normal"
	}
	return "sandbox"
}

func normalizeSlotMode(mode string) string {
	switch mode {
	case "fresh", "part1_clear", "full_max":
		return mode
	default:
		return "full_max"
	}
}

func normalizeEconomyMode(eco, fallbackMode string) string {
	switch eco {
	case "normal", "sandbox":
		return eco
	default:
		return defaultEconomyForMode(fallbackMode)
	}
}

type SlotsIndex struct {
	ActiveSlotID string          `json:"active_slot_id"`
	NextSeq      int             `json:"next_seq"`
	Slots        []*SaveSlotMeta `json:"slots"`
}

func (gs *GameState) slotsRootDir() string {
	return filepath.Join(gs.SaveDir, "slots")
}

func (gs *GameState) slotsIndexPath() string {
	return filepath.Join(gs.slotsRootDir(), "slots_index.json")
}

func (gs *GameState) slotDir(slotID string) string {
	return filepath.Join(gs.slotsRootDir(), slotID)
}

func (gs *GameState) activeSlotSavePathLocked() string {
	if gs.Slots != nil && gs.Slots.ActiveSlotID != "" {
		return filepath.Join(gs.slotDir(gs.Slots.ActiveSlotID), "save_state.json")
	}
	return filepath.Join(gs.SaveDir, "save_state.json")
}

func (gs *GameState) activeSlotGachaPathLocked() string {
	if gs.Slots != nil && gs.Slots.ActiveSlotID != "" {
		return filepath.Join(gs.slotDir(gs.Slots.ActiveSlotID), "gacha_history.json")
	}
	return filepath.Join(gs.SaveDir, "gacha_history.json")
}

func (gs *GameState) findSlotMetaLocked(slotID string) *SaveSlotMeta {
	if gs.Slots == nil {
		return nil
	}
	for _, s := range gs.Slots.Slots {
		if s.ID == slotID {
			return s
		}
	}
	return nil
}

func (gs *GameState) saveSlotsIndexLocked() error {
	if gs.Slots == nil {
		return nil
	}
	if err := os.MkdirAll(gs.slotsRootDir(), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(gs.Slots, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(gs.slotsIndexPath(), b)
}

func summarizeUserData(udRoot map[string]any, fallbackLang string) (playerName string, rank int, mainCnt int, suppCnt int) {
	if udRoot == nil {
		return defaultNameForLang(fallbackLang), 1, 0, 0
	}
	res, _ := udRoot["result"].(map[string]any)
	if res == nil {
		res = udRoot
	}
	if ud, ok := res["UserData"].(map[string]any); ok {
		playerName = strField(ud, "name")
		rank = toInt(ud["level"], 1)
	}
	if playerName == "" || isDefaultPlayerName(playerName) {
		playerName = defaultNameForLang(fallbackLang)
	}
	if cl, ok := res["CharacterList"].(map[string]any); ok {
		if a, ok := cl["mainCharacterList"].([]any); ok {
			mainCnt = len(a)
		}
		if a, ok := cl["supportCharacterList"].([]any); ok {
			suppCnt = len(a)
		}
	}
	return
}

func (gs *GameState) refreshSlotMetaSummaryLocked(sm *SaveSlotMeta, udRoot map[string]any) {
	if sm == nil {
		return
	}
	pn, rk, mc, sc := summarizeUserData(udRoot, gs.Cfg.Language)
	sm.PlayerName = pn
	sm.Rank = rk
	sm.MainChars = mc
	sm.SuppChars = sc
	sm.EconomyMode = normalizeEconomyMode(sm.EconomyMode, sm.Mode)
	if udRoot != nil {
		res, _ := udRoot["result"].(map[string]any)
		if res == nil {
			res = udRoot
		}
		if ud, ok := res["UserData"].(map[string]any); ok {
			sm.MasterRank = toInt(ud["master_rank"], 0)
		}
		mp, mch := gs.computeMainProgressLocked(res)
		sm.MainPart = mp
		sm.MainChapter = mch
	}
	sm.UpdatedAt = time.Now().Unix()
}

func (gs *GameState) refreshActiveSlotSummaryLocked() {
	if gs.Slots == nil {
		return
	}
	sm := gs.findSlotMetaLocked(gs.Slots.ActiveSlotID)
	if sm == nil {
		return
	}
	gs.refreshSlotMetaSummaryLocked(sm, gs.UserData)
}

// buildSeedObjectLocked constructs a clean initial save object for "fresh", "part1_clear", or "full_max"
// without touching the currently active slot's in-memory gs.UserData.
func (gs *GameState) buildSeedObjectLocked(mode string) (map[string]any, []byte, error) {
	mode = normalizeSlotMode(mode)
	seedFile := "full_max_user_data.json"
	if mode == "fresh" || mode == "part1_clear" {
		seedFile = "fresh_start_user_data.json"
	}
	seedBytes, err := gs.CoreFS.ReadFile("seed", seedFile)
	if err != nil {
		return nil, nil, err
	}
	var seedObj map[string]any
	if err := json.Unmarshal(seedBytes, &seedObj); err != nil {
		return nil, nil, err
	}
	if mode == "part1_clear" {
		origUD := gs.UserData
		gs.UserData = seedObj
		err = gs.applyPart1ClearPresetLocked()
		seedObj = gs.UserData
		gs.UserData = origUD
		if err != nil {
			return nil, nil, err
		}
		seedBytes, err = json.Marshal(seedObj)
		if err != nil {
			return nil, nil, err
		}
	}
	return seedObj, seedBytes, nil
}

// initSlotsLocked initializes multi-slot storage, losslessly migrating any legacy root save_state.json -> slot_1.
func (gs *GameState) initSlotsLocked() error {
	if err := os.MkdirAll(gs.slotsRootDir(), 0o755); err != nil {
		return err
	}
	idxPath := gs.slotsIndexPath()
	if b, err := os.ReadFile(idxPath); err == nil {
		var idx SlotsIndex
		if err := json.Unmarshal(b, &idx); err == nil && len(idx.Slots) > 0 {
			if idx.NextSeq <= len(idx.Slots) {
				idx.NextSeq = len(idx.Slots) + 1
			}
			gs.Slots = &idx
			for _, s := range gs.Slots.Slots {
				if s.PrefsEpoch <= 0 {
					s.PrefsEpoch = 1
				}
				s.Mode = normalizeSlotMode(s.Mode)
				s.EconomyMode = normalizeEconomyMode(s.EconomyMode, s.Mode)
			}
			if gs.findSlotMetaLocked(gs.Slots.ActiveSlotID) == nil {
				gs.Slots.ActiveSlotID = gs.Slots.Slots[0].ID
			}
			return gs.loadActiveSlotFromDiskLocked()
		}
	}

	// First-time multi-slot setup: migrate legacy root save_state.json & gacha_history.json into slot_1 losslessly.
	now := time.Now().Unix()
	slot1Dir := gs.slotDir("slot_1")
	if err := os.MkdirAll(slot1Dir, 0o755); err != nil {
		return err
	}
	legacySave := filepath.Join(gs.SaveDir, "save_state.json")
	legacyGacha := filepath.Join(gs.SaveDir, "gacha_history.json")
	slot1Save := filepath.Join(slot1Dir, "save_state.json")
	slot1Gacha := filepath.Join(slot1Dir, "gacha_history.json")

	mode := normalizeSlotMode(gs.Cfg.SaveMode)
	if raw, err := os.ReadFile(legacySave); err == nil && len(raw) > 2 {
		_ = writeAtomic(slot1Save, raw)
		// Keep a one-time backup name rather than deleting in case external tools ever inspect it
		_ = os.Rename(legacySave, filepath.Join(gs.SaveDir, "save_state.legacy.bak"))
	}
	if raw, err := os.ReadFile(legacyGacha); err == nil && len(raw) > 1 {
		_ = writeAtomic(slot1Gacha, raw)
		_ = os.Rename(legacyGacha, filepath.Join(gs.SaveDir, "gacha_history.legacy.bak"))
	}

	slotName := "Slot 1"
	if mode == "fresh" {
		slotName = "Slot 1 (Fresh)"
	}
	gs.Slots = &SlotsIndex{
		ActiveSlotID: "slot_1",
		NextSeq:      2,
		Slots: []*SaveSlotMeta{
			{
				ID:          "slot_1",
				Name:        slotName,
				Mode:        mode,
				EconomyMode: defaultEconomyForMode(mode),
				PrefsEpoch:  1,
				CreatedAt:   now,
				UpdatedAt:   now,
			},
		},
	}
	if err := gs.loadActiveSlotFromDiskLocked(); err != nil {
		return err
	}
	return gs.saveSlotsIndexLocked()
}

func (gs *GameState) loadActiveSlotFromDiskLocked() error {
	gs.resetTransientBattleStateLocked()
	sm := gs.findSlotMetaLocked(gs.Slots.ActiveSlotID)
	if sm == nil {
		return fmt.Errorf("active slot %q not found", gs.Slots.ActiveSlotID)
	}
	if err := os.MkdirAll(gs.slotDir(sm.ID), 0o755); err != nil {
		return err
	}
	savePath := gs.activeSlotSavePathLocked()
	if b, err := os.ReadFile(savePath); err == nil {
		var parsed map[string]any
		if err := json.Unmarshal(b, &parsed); err == nil && (parsed["result"] != nil || parsed["UserData"] != nil) {
			if parsed["result"] == nil && parsed["UserData"] != nil {
				parsed = map[string]any{"result": parsed}
			}
			gs.UserData = gs.normalizeImportedSaveForModeLocked(parsed, sm.Mode)
		} else {
			if err2 := gs.loadSeedLocked(sm.Mode); err2 != nil {
				return err2
			}
		}
	} else {
		if err2 := gs.loadSeedLocked(sm.Mode); err2 != nil {
			return err2
		}
	}

	gs.GachaHist = []any{}
	if b, err := os.ReadFile(gs.activeSlotGachaPathLocked()); err == nil {
		_ = json.Unmarshal(b, &gs.GachaHist)
	}
	gs.Cfg.SaveMode = sm.Mode
	gs.Cfg.UnlimitedStamina = true
	gs.enforceInfiniteCapsLocked()
	if _, bumpEpoch := gs.sanitizeFreshTutorialStateLocked(); bumpEpoch {
		if sm.PrefsEpoch <= 0 {
			sm.PrefsEpoch = 1
		}
		sm.PrefsEpoch++
	}
	gs.refreshActiveSlotSummaryLocked()
	_ = gs.saveUserDataLocked()
	_ = gs.saveSlotsIndexLocked()
	return nil
}

func (gs *GameState) listSlotsLocked() []map[string]any {
	if gs.Slots == nil {
		return []map[string]any{}
	}
	gs.refreshActiveSlotSummaryLocked()
	out := make([]map[string]any, 0, len(gs.Slots.Slots))
	for _, s := range gs.Slots.Slots {
		out = append(out, map[string]any{
			"id":           s.ID,
			"name":         s.Name,
			"mode":         s.Mode,
			"economy_mode": normalizeEconomyMode(s.EconomyMode, s.Mode),
			"prefs_epoch":  s.PrefsEpoch,
			"player_name":  s.PlayerName,
			"rank":         s.Rank,
			"master_rank":  s.MasterRank,
			"main_part":    s.MainPart,
			"main_chapter": s.MainChapter,
			"main_chars":   s.MainChars,
			"supp_chars":   s.SuppChars,
			"created_at":   s.CreatedAt,
			"updated_at":   s.UpdatedAt,
			"active":       s.ID == gs.Slots.ActiveSlotID,
		})
	}
	return out
}

func (gs *GameState) handleSlotsConsoleAPI(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	switch p {
	case "/console/api/slots":
		gs.mu.Lock()
		list := gs.listSlotsLocked()
		active := ""
		if gs.Slots != nil {
			active = gs.Slots.ActiveSlotID
		}
		gs.mu.Unlock()
		writeJSON(w, 200, map[string]any{
			"active_slot_id": active,
			"slots":          list,
		})

	case "/console/api/slots/create":
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"error": "method not allowed"})
			return
		}
		body := readJSONBody(r)
		mode := normalizeSlotMode(strField(body, "mode"))
		ecoMode := normalizeEconomyMode(strField(body, "economy_mode"), mode)
		name := strings.TrimSpace(strField(body, "name"))
		switchNow := true
		if v, ok := body["switch"].(bool); ok {
			switchNow = v
		}

		gs.mu.Lock()
		// Persist current active slot cleanly before creating/switching
		_ = gs.saveUserDataLocked()
		_ = gs.saveGachaHistLocked()

		seq := gs.Slots.NextSeq
		if seq <= 0 {
			seq = len(gs.Slots.Slots) + 1
		}
		newID := fmt.Sprintf("slot_%d", seq)
		gs.Slots.NextSeq = seq + 1
		if name == "" {
			switch mode {
			case "fresh":
				name = fmt.Sprintf("Slot %d (Fresh)", seq)
			case "part1_clear":
				name = fmt.Sprintf("Slot %d (Part 1)", seq)
			default:
				name = fmt.Sprintf("Slot %d", seq)
			}
		}

		seedObj, seedBytes, err := gs.buildSeedObjectLocked(mode)
		if err != nil {
			gs.mu.Unlock()
			writeJSON(w, 500, map[string]any{"error": err.Error()})
			return
		}
		dir := gs.slotDir(newID)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			gs.mu.Unlock()
			writeJSON(w, 500, map[string]any{"error": err.Error()})
			return
		}
		if err := writeAtomic(filepath.Join(dir, "save_state.json"), seedBytes); err != nil {
			gs.mu.Unlock()
			writeJSON(w, 500, map[string]any{"error": err.Error()})
			return
		}
		_ = writeAtomic(filepath.Join(dir, "gacha_history.json"), []byte("[]"))

		now := time.Now().Unix()
		meta := &SaveSlotMeta{
			ID:          newID,
			Name:        name,
			Mode:        mode,
			EconomyMode: ecoMode,
			PrefsEpoch:  1,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		gs.refreshSlotMetaSummaryLocked(meta, seedObj)
		gs.Slots.Slots = append(gs.Slots.Slots, meta)
		if switchNow {
			gs.Slots.ActiveSlotID = newID
			gs.UserData = seedObj
			gs.GachaHist = []any{}
			gs.resetTransientBattleStateLocked()
			gs.Cfg.SaveMode = mode
			gs.Cfg.UnlimitedStamina = true
			gs.enforceInfiniteCapsLocked()
			gs.syncDefaultPlayerNameLocked()
			_ = gs.saveUserDataLocked()
			gs.refreshActiveSlotSummaryLocked()
			gs.bumpGachaGenLocked()
			_ = gs.saveConfigLocked()
			gs.writeHookIniLocked()
		}
		_ = gs.saveSlotsIndexLocked()
		list := gs.listSlotsLocked()
		active := gs.Slots.ActiveSlotID
		raw, _ := marshalJSONLocked(map[string]any{"ok": true, "slot": meta, "active_slot_id": active, "slots": list})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)

	case "/console/api/slots/duplicate":
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"error": "method not allowed"})
			return
		}
		body := readJSONBody(r)
		srcID := strField(body, "slot_id", "id")
		newName := strings.TrimSpace(strField(body, "name"))
		gs.mu.Lock()
		if srcID == "" {
			srcID = gs.Slots.ActiveSlotID
		}
		srcMeta := gs.findSlotMetaLocked(srcID)
		if srcMeta == nil {
			gs.mu.Unlock()
			writeJSON(w, 404, map[string]any{"error": "slot not found"})
			return
		}
		var saveBytes, gachaBytes []byte
		if srcID == gs.Slots.ActiveSlotID {
			_ = gs.saveUserDataLocked()
			_ = gs.saveGachaHistLocked()
			saveBytes, _ = json.Marshal(gs.UserData)
			gachaBytes, _ = json.Marshal(gs.GachaHist)
		} else {
			saveBytes, _ = os.ReadFile(filepath.Join(gs.slotDir(srcID), "save_state.json"))
			gachaBytes, _ = os.ReadFile(filepath.Join(gs.slotDir(srcID), "gacha_history.json"))
		}
		if len(saveBytes) == 0 {
			gs.mu.Unlock()
			writeJSON(w, 500, map[string]any{"error": "source save data unreadable"})
			return
		}
		if len(gachaBytes) == 0 {
			gachaBytes = []byte("[]")
		}
		seq := gs.Slots.NextSeq
		if seq <= 0 {
			seq = len(gs.Slots.Slots) + 1
		}
		newID := fmt.Sprintf("slot_%d", seq)
		gs.Slots.NextSeq = seq + 1
		if newName == "" {
			newName = srcMeta.Name + " (Copy)"
		}
		dir := gs.slotDir(newID)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			gs.mu.Unlock()
			writeJSON(w, 500, map[string]any{"error": err.Error()})
			return
		}
		if err := writeAtomic(filepath.Join(dir, "save_state.json"), saveBytes); err != nil {
			gs.mu.Unlock()
			writeJSON(w, 500, map[string]any{"error": err.Error()})
			return
		}
		_ = writeAtomic(filepath.Join(dir, "gacha_history.json"), gachaBytes)
		var clonedObj map[string]any
		_ = json.Unmarshal(saveBytes, &clonedObj)
		now := time.Now().Unix()
		meta := &SaveSlotMeta{
			ID:          newID,
			Name:        newName,
			Mode:        srcMeta.Mode,
			EconomyMode: normalizeEconomyMode(srcMeta.EconomyMode, srcMeta.Mode),
			PrefsEpoch:  1,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		gs.refreshSlotMetaSummaryLocked(meta, clonedObj)
		gs.Slots.Slots = append(gs.Slots.Slots, meta)
		_ = gs.saveSlotsIndexLocked()
		list := gs.listSlotsLocked()
		active := gs.Slots.ActiveSlotID
		raw, _ := marshalJSONLocked(map[string]any{"ok": true, "slot": meta, "active_slot_id": active, "slots": list})
		gs.mu.Unlock()
		writeRawJSON(w, 200, raw)

	case "/console/api/slots/economy":
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"error": "method not allowed"})
			return
		}
		body := readJSONBody(r)
		targetID := strField(body, "slot_id", "id")
		eco := strField(body, "economy_mode")
		if eco != "normal" && eco != "sandbox" {
			writeJSON(w, 400, map[string]any{"error": "economy_mode must be 'normal' or 'sandbox'"})
			return
		}
		gs.mu.Lock()
		if targetID == "" {
			targetID = gs.Slots.ActiveSlotID
		}
		sm := gs.findSlotMetaLocked(targetID)
		if sm == nil {
			gs.mu.Unlock()
			writeJSON(w, 404, map[string]any{"error": "slot not found"})
			return
		}
		sm.EconomyMode = eco
		sm.UpdatedAt = time.Now().Unix()
		_ = gs.saveSlotsIndexLocked()
		list := gs.listSlotsLocked()
		gs.mu.Unlock()
		writeJSON(w, 200, map[string]any{"ok": true, "economy_mode": eco, "slots": list})

	case "/console/api/slots/select":
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"error": "method not allowed"})
			return
		}
		body := readJSONBody(r)
		targetID := strField(body, "slot_id", "id")
		gs.mu.Lock()
		target := gs.findSlotMetaLocked(targetID)
		if target == nil {
			gs.mu.Unlock()
			writeJSON(w, 404, map[string]any{"error": "slot not found"})
			return
		}
		if targetID != gs.Slots.ActiveSlotID {
			// Save outgoing slot cleanly first so progress is NEVER lost or overwritten
			gs.refreshActiveSlotSummaryLocked()
			_ = gs.saveUserDataLocked()
			_ = gs.saveGachaHistLocked()

			gs.Slots.ActiveSlotID = targetID
			if err := gs.loadActiveSlotFromDiskLocked(); err != nil {
				gs.mu.Unlock()
				writeJSON(w, 500, map[string]any{"error": err.Error()})
				return
			}
			gs.Cfg.SaveMode = target.Mode
			gs.Cfg.UnlimitedStamina = true
			gs.bumpGachaGenLocked()
			_ = gs.saveConfigLocked()
			gs.writeHookIniLocked()
		}
		list := gs.listSlotsLocked()
		gs.mu.Unlock()
		writeJSON(w, 200, map[string]any{"ok": true, "active_slot_id": targetID, "slots": list})

	case "/console/api/slots/rename":
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"error": "method not allowed"})
			return
		}
		body := readJSONBody(r)
		targetID := strField(body, "slot_id", "id")
		newName := strings.TrimSpace(strField(body, "name"))
		if newName == "" {
			writeJSON(w, 400, map[string]any{"error": "name required"})
			return
		}
		gs.mu.Lock()
		sm := gs.findSlotMetaLocked(targetID)
		if sm == nil {
			gs.mu.Unlock()
			writeJSON(w, 404, map[string]any{"error": "slot not found"})
			return
		}
		sm.Name = newName
		sm.UpdatedAt = time.Now().Unix()
		_ = gs.saveSlotsIndexLocked()
		list := gs.listSlotsLocked()
		gs.mu.Unlock()
		writeJSON(w, 200, map[string]any{"ok": true, "slots": list})

	case "/console/api/slots/reset":
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"error": "method not allowed"})
			return
		}
		body := readJSONBody(r)
		targetID := strField(body, "slot_id", "id")
		mode := strField(body, "mode")
		gs.mu.Lock()
		if targetID == "" {
			targetID = gs.Slots.ActiveSlotID
		}
		sm := gs.findSlotMetaLocked(targetID)
		if sm == nil {
			gs.mu.Unlock()
			writeJSON(w, 404, map[string]any{"error": "slot not found"})
			return
		}
		if mode == "" {
			mode = sm.Mode
		}
		mode = normalizeSlotMode(mode)
		sm.Mode = mode
		sm.EconomyMode = defaultEconomyForMode(mode)
		if sm.PrefsEpoch <= 0 {
			sm.PrefsEpoch = 1
		}
		sm.PrefsEpoch++
		seedObj, seedBytes, err := gs.buildSeedObjectLocked(mode)
		if err != nil {
			gs.mu.Unlock()
			writeJSON(w, 500, map[string]any{"error": err.Error()})
			return
		}
		_ = os.MkdirAll(gs.slotDir(targetID), 0o755)
		_ = writeAtomic(filepath.Join(gs.slotDir(targetID), "save_state.json"), seedBytes)
		_ = writeAtomic(filepath.Join(gs.slotDir(targetID), "gacha_history.json"), []byte("[]"))
		_ = os.Remove(filepath.Join(gs.slotDir(targetID), "undo_state.json"))
		gs.refreshSlotMetaSummaryLocked(sm, seedObj)
		if targetID == gs.Slots.ActiveSlotID {
			gs.UserData = seedObj
			gs.GachaHist = []any{}
			gs.resetTransientBattleStateLocked()
			gs.Cfg.SaveMode = mode
			gs.Cfg.UnlimitedStamina = true
			gs.enforceInfiniteCapsLocked()
			gs.syncDefaultPlayerNameLocked()
			_ = gs.saveUserDataLocked()
			gs.refreshActiveSlotSummaryLocked()
			gs.bumpGachaGenLocked()
			_ = gs.saveConfigLocked()
			gs.writeHookIniLocked()
		}
		_ = gs.saveSlotsIndexLocked()
		list := gs.listSlotsLocked()
		gs.mu.Unlock()
		writeJSON(w, 200, map[string]any{"ok": true, "mode": mode, "slots": list})

	case "/console/api/slots/delete":
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"error": "method not allowed"})
			return
		}
		body := readJSONBody(r)
		targetID := strField(body, "slot_id", "id")
		gs.mu.Lock()
		if len(gs.Slots.Slots) <= 1 {
			gs.mu.Unlock()
			writeJSON(w, 400, map[string]any{"error": "cannot delete last remaining save slot"})
			return
		}
		kept := make([]*SaveSlotMeta, 0, len(gs.Slots.Slots)-1)
		found := false
		for _, s := range gs.Slots.Slots {
			if s.ID == targetID {
				found = true
				continue
			}
			kept = append(kept, s)
		}
		if !found {
			gs.mu.Unlock()
			writeJSON(w, 404, map[string]any{"error": "slot not found"})
			return
		}
		gs.Slots.Slots = kept
		_ = os.RemoveAll(gs.slotDir(targetID))
		if gs.Slots.ActiveSlotID == targetID {
			gs.Slots.ActiveSlotID = kept[0].ID
			_ = gs.loadActiveSlotFromDiskLocked()
			gs.bumpGachaGenLocked()
		}
		_ = gs.saveSlotsIndexLocked()
		list := gs.listSlotsLocked()
		active := gs.Slots.ActiveSlotID
		gs.mu.Unlock()
		writeJSON(w, 200, map[string]any{"ok": true, "active_slot_id": active, "slots": list})

	case "/console/api/slots/export":
		targetID := r.URL.Query().Get("slot_id")
		gs.mu.RLock()
		if targetID == "" {
			targetID = gs.Slots.ActiveSlotID
		}
		var b []byte
		if targetID == gs.Slots.ActiveSlotID {
			b, _ = json.MarshalIndent(gs.UserData, "", "  ")
		} else {
			b, _ = os.ReadFile(filepath.Join(gs.slotDir(targetID), "save_state.json"))
		}
		gs.mu.RUnlock()
		if len(b) == 0 {
			writeJSON(w, 404, map[string]any{"error": "slot save not found"})
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=legeclo_%s.json", targetID))
		_, _ = w.Write(b)

	case "/console/api/slots/import":
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]any{"error": "method not allowed"})
			return
		}
		targetID := r.URL.Query().Get("slot_id")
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
		if targetID == "" {
			targetID = gs.Slots.ActiveSlotID
		}
		sm := gs.findSlotMetaLocked(targetID)
		if sm == nil {
			gs.mu.Unlock()
			writeJSON(w, 404, map[string]any{"error": "slot not found"})
			return
		}
		norm := gs.normalizeImportedSaveForModeLocked(parsed, sm.Mode)
		b, _ := json.Marshal(norm)
		_ = os.MkdirAll(gs.slotDir(targetID), 0o755)
		_ = writeAtomic(filepath.Join(gs.slotDir(targetID), "save_state.json"), b)
		gs.refreshSlotMetaSummaryLocked(sm, norm)
		if targetID == gs.Slots.ActiveSlotID {
			gs.UserData = norm
			gs.resetTransientBattleStateLocked()
			gs.bumpGachaGenLocked()
		}
		_ = gs.saveSlotsIndexLocked()
		list := gs.listSlotsLocked()
		gs.mu.Unlock()
		writeJSON(w, 200, map[string]any{"ok": true, "slots": list})

	default:
		http.NotFound(w, r)
	}
}
