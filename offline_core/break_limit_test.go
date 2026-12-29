package offlinecore

import "testing"

// The game sends the fragments it pays as requestCount: 30 raises an SR character from stage 2 to 3,
// and 100 raises an R character from stage 1 to 4 (20 + 30 + 50).
func TestCharacterBreakLimitCountsFragments(t *testing.T) {
	gs, err := NewGameState(Options{
		Platform:       "winr",
		Port:           18590,
		CoreDataSource: createMinimalCoreDir(t),
		SaveDir:        t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer gs.Close()
	h := gs.NewHandler()

	gs.mu.Lock()
	gs.Catalog = map[string]any{
		"main_chars":    map[string]any{"MainSR": map[string]any{"rarity": 3}},
		"support_chars": map[string]any{"SuppR": map[string]any{"rarity": 2}},
		"fragments":     map[string]any{"by_char": map[string]any{"MainSR": "FragMain", "SuppR": "FragSupp"}},
		"growth_rules": map[string]any{"character_break_limit": map[string]any{
			"1_3": map[string]any{"1": 0, "2": 0, "3": 30, "4": 50, "5": 100, "6": 150},
			"2_2": map[string]any{"1": 0, "2": 20, "3": 30, "4": 50, "5": 100, "6": 150},
		}},
	}
	gs.mu.Unlock()

	single := func(cid, frag string, count int) map[string]any {
		return map[string]any{"characterId": cid, "isMainCharacter": cid == "MainSR", "fragmentId": frag, "requestCount": count}
	}
	bulk := map[string]any{"bulkInfoList": []any{
		map[string]any{"characterId": "MainSR", "fragmentId": "FragMain", "requestCount": 30},
		map[string]any{"characterId": "SuppR", "fragmentId": "FragSupp", "requestCount": 100},
	}}

	type state struct{ mainStage, mainFrags, suppStage, suppFrags int }
	for _, tc := range []struct {
		name    string
		economy string
		path    string
		body    map[string]any
		start   state
		want    state
		wantErr bool
	}{
		{"single", "normal", "break_limit", single("MainSR", "FragMain", 30), state{2, 400, 1, 0}, state{3, 370, 1, 0}, false},
		{"single to the last stage", "normal", "break_limit", single("SuppR", "FragSupp", 150), state{2, 0, 5, 150}, state{2, 0, 6, 0}, false},
		{"single at the last stage", "normal", "break_limit", single("SuppR", "FragSupp", 0), state{2, 0, 6, 150}, state{2, 0, 6, 150}, false},
		{"single without enough fragments", "normal", "break_limit", single("MainSR", "FragMain", 30), state{2, 29, 1, 0}, state{2, 29, 1, 0}, true},
		{"single in sandbox mode", "sandbox", "break_limit", single("MainSR", "FragMain", 30), state{2, 0, 1, 0}, state{3, 0, 1, 0}, false},
		{"bulk", "normal", "break_limit_bulk", bulk, state{2, 40, 1, 130}, state{3, 10, 4, 30}, false},
		{"bulk without enough fragments", "normal", "break_limit_bulk", bulk, state{2, 40, 1, 99}, state{2, 40, 1, 99}, true},
		{"bulk in sandbox mode", "sandbox", "break_limit_bulk", bulk, state{2, 40, 1, 130}, state{3, 40, 4, 130}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gs.mu.Lock()
			gs.findSlotMetaLocked(gs.Slots.ActiveSlotID).EconomyMode = tc.economy
			gs.resultMapLocked()["CharacterList"] = map[string]any{
				"mainCharacterList":    []any{map[string]any{"master_character_id": "MainSR", "level": 1, "break_limit": tc.start.mainStage}},
				"supportCharacterList": []any{map[string]any{"master_character_id": "SuppR", "level": 1, "break_limit": tc.start.suppStage}},
			}
			gs.setItemAmountLocked("FragMain", tc.start.mainFrags)
			gs.setItemAmountLocked("FragSupp", tc.start.suppFrags)
			gs.mu.Unlock()

			resp := doJSONReq(t, h, "POST", "/v1/character/"+tc.path, tc.body)
			if gotErr := resp["error"] != nil; gotErr != tc.wantErr {
				t.Fatalf("error = %v, want error: %v", resp["error"], tc.wantErr)
			}

			gs.mu.RLock()
			defer gs.mu.RUnlock()
			mainChar, _ := gs.findCharLocked("MainSR", 0)
			suppChar, _ := gs.findCharLocked("SuppR", 0)
			got := state{
				toInt(mainChar["break_limit"], 0), gs.itemAmountLocked("FragMain"),
				toInt(suppChar["break_limit"], 0), gs.itemAmountLocked("FragSupp"),
			}
			if got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}
