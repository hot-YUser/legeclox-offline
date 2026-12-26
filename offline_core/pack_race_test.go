package offlinecore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func newTestPackGameState(t *testing.T) *GameState {
	t.Helper()
	dir := t.TempDir()
	gs := &GameState{
		Platform:    "winr",
		AssetsRoot:  filepath.Join(dir, "assets"),
		SaveDir:     filepath.Join(dir, "save"),
		MasterCache: map[string][]byte{},
		Cfg: Config{
			Language:        "zh-TW",
			TranslationMode: "ai",
		},
	}
	gs.I18n = NewTranslationOverlayManager(gs)
	gs.Packs = NewPackManager(gs)
	return gs
}

func TestPackStatusNoDeadlock(t *testing.T) {
	gs := newTestPackGameState(t)
	pm := gs.Packs
	pm.SetManifest(LcpackManifest{
		Version:    1,
		ReleaseURL: "https://example.invalid/releases",
		Packs: []LcpackMeta{
			{
				ID:       "p1",
				File:     "p1.lcpack",
				Platform: "common",
				Scope:    "required",
				Size:     1024,
			},
		},
	})

	done := make(chan struct{})
	var wg sync.WaitGroup

	// Concurrent readers calling Status()
	for r := 0; r < 6; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				snap := pm.Status()
				if snap.ReleaseBaseURL == "" {
					t.Errorf("expected non-empty ReleaseBaseURL")
					return
				}
			}
		}()
	}

	// Concurrent pm.mu writers (previously triggered permanent deadlock on re-entrant pm.mu.RLock)
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 250; i++ {
			pm.mu.Lock()
			pm.activePack = fmt.Sprintf("p-%d", i%3)
			pm.mu.Unlock()
		}
	}()

	// Concurrent gs.mu writers mutating AssetsBaseURL
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 250; i++ {
			gs.mu.Lock()
			if i%2 == 0 {
				gs.Cfg.AssetsBaseURL = "https://mirror.invalid/v1"
			} else {
				gs.Cfg.AssetsBaseURL = ""
			}
			gs.mu.Unlock()
		}
	}()

	go func() {
		wg.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("deadlock detected in PackManager.Status() under concurrent pm.mu / gs.mu writes")
	}
}

func TestPackConcurrentQueueAndStatusSnapshots(t *testing.T) {
	gs := newTestPackGameState(t)
	tmpSrc := t.TempDir()
	packPath := filepath.Join(tmpSrc, "shared.lcpack")
	wantPayload := bytes.Repeat([]byte("LCPK_RACE_OK_0123456789"), 4096)

	packSize, packSHA, err := WriteLcpack(packPath, "shared_pack", "common", []LcpackWriteItem{
		{
			RelPath:   "bundles/shared_asset.bin",
			TargetDir: "common",
			RawBytes:  wantPayload,
			PlatOff:   -1,
		},
	})
	if err != nil {
		t.Fatalf("WriteLcpack failed: %v", err)
	}
	packBytes, err := os.ReadFile(packPath)
	if err != nil {
		t.Fatalf("read pack: %v", err)
	}

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/shared.lcpack" {
			http.NotFound(w, r)
			return
		}
		if r.Method == http.MethodHead {
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(packBytes)))
			w.WriteHeader(http.StatusOK)
			return
		}
		hits.Add(1)
		time.Sleep(40 * time.Millisecond)
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(packBytes)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(packBytes)
	}))
	defer srv.Close()

	gs.Cfg.AssetsBaseURL = srv.URL
	meta := LcpackMeta{
		ID:        "shared_pack",
		File:      "shared.lcpack",
		Platform:  "common",
		Tier:      "common",
		Label:     "Shared Pack",
		Size:      packSize,
		SHA256:    packSHA,
		FileCount: 1,
		Files:     []string{"bundles/shared_asset.bin"},
	}
	gs.Packs.SetManifest(LcpackManifest{
		Version:    1,
		ReleaseURL: srv.URL,
		Packs:      []LcpackMeta{meta},
	})

	if err := gs.Packs.StartDownload("all", nil); err != nil {
		t.Fatalf("StartDownload failed: %v", err)
	}

	// Concurrent StartDownload calls while active must be rejected without starting duplicate downloads.
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = gs.Packs.StartDownload("required", nil)
		}()
	}

	// Concurrent Status() polling must never race or show overall_downloaded_bytes dipping backward.
	stopPoll := make(chan struct{})
	var pollErr atomic.Value
	for r := 0; r < 4; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var prev int64
			for {
				select {
				case <-stopPoll:
					return
				default:
					snap := gs.Packs.Status()
					if snap.OverallDownloadedBytes < prev {
						pollErr.Store(fmt.Sprintf("overall progress regressed: %d -> %d (state=%s)", prev, snap.OverallDownloadedBytes, snap.State))
						return
					}
					prev = snap.OverallDownloadedBytes
				}
			}
		}()
	}

	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		snap := gs.Packs.Status()
		if snap.State == "done" || snap.State == "error" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	close(stopPoll)
	wg.Wait()

	if msg, ok := pollErr.Load().(string); ok && msg != "" {
		t.Fatal(msg)
	}
	if got := hits.Load(); got != 1 {
		t.Errorf("expected single download hit count = 1, got %d", got)
	}
	snap := gs.Packs.Status()
	if snap.State != "done" || snap.Error != "" {
		t.Fatalf("unexpected pack status: state=%q err=%q", snap.State, snap.Error)
	}
	unpackedPath := filepath.Join(gs.AssetsRoot, "common", "bundles", "shared_asset.bin")
	gotBytes, err := os.ReadFile(unpackedPath)
	if err != nil {
		t.Fatalf("read unpacked file: %v", err)
	}
	if !bytes.Equal(gotBytes, wantPayload) {
		t.Fatalf("unpacked payload mismatch: got %d bytes, want %d bytes", len(gotBytes), len(wantPayload))
	}
}

func TestPackDownloadParallelRangeRejects200OK(t *testing.T) {
	gs := newTestPackGameState(t)
	pm := gs.Packs
	payload := make([]byte, minRangeSize+4096)
	for i := range payload {
		payload[i] = byte(i % 251)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(payload)))
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusOK)
			return
		}
		// Intentionally ignore Range header and return 200 OK with full body.
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// Direct call to downloadParallelRange must reject 200 OK rather than corrupting non-zero offsets.
	directDst := filepath.Join(t.TempDir(), "direct.part")
	err := pm.downloadParallelRange(ctx, srv.Client(), srv.URL+"/file.lcpack", directDst, int64(len(payload)), false)
	if !errors.Is(err, errRangeNotSupported) {
		t.Fatalf("expected errRangeNotSupported, got %v", err)
	}

	// High-level downloadFileHighSpeed must cleanly fall back to single stream and match payload byte-for-byte.
	fallbackDst := filepath.Join(t.TempDir(), "fallback.part")
	if err := pm.downloadFileHighSpeed(ctx, srv.URL+"/file.lcpack", fallbackDst, int64(len(payload)), true); err != nil {
		t.Fatalf("downloadFileHighSpeed fallback failed: %v", err)
	}
	got, err := os.ReadFile(fallbackDst)
	if err != nil {
		t.Fatalf("read fallback file: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("fallback payload mismatch: got %d bytes, want %d bytes", len(got), len(payload))
	}
}

func TestPackTranslationImportConcurrent(t *testing.T) {
	gs := newTestPackGameState(t)
	const workers = 12

	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			body := fmt.Sprintf(`{
				"schema": "legeclo_trans_v1",
				"layer": "human",
				"lang": "zh-TW",
				"category": "gacha",
				"entries": {
					"g_%d": {"gacha_group_id": "g_%d", "field": "name", "tw": "卡池-%d"}
				}
			}`, idx, idx, idx)
			req := httptest.NewRequest(http.MethodPost, "/console/api/translations/import?layer=community", bytes.NewBufferString(body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			gs.handleTranslationsConsoleAPI(rec, req)
			if rec.Code != http.StatusOK {
				errs <- fmt.Errorf("worker %d: status=%d body=%s", idx, rec.Code, rec.Body.String())
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}

	dstPath := filepath.Join(gs.SaveDir, "translations", "community_zh_tw.lctrans.gz")
	raw, err := os.ReadFile(dstPath)
	if err != nil {
		t.Fatalf("read merged community pack: %v", err)
	}
	pack, err := decodePackBytes(raw)
	if err != nil {
		t.Fatalf("decode merged community pack: %v", err)
	}
	if len(pack.Gacha) != workers {
		rawJSON, _ := json.Marshal(pack.Gacha)
		t.Fatalf("expected %d merged gacha entries, got %d: %s", workers, len(pack.Gacha), string(rawJSON))
	}
	for i := 0; i < workers; i++ {
		key := fmt.Sprintf("g_%d", i)
		want := fmt.Sprintf("卡池-%d", i)
		if got := pack.Gacha[key].Name; got != want {
			t.Errorf("entry %s: got %q want %q", key, got, want)
		}
	}
}
