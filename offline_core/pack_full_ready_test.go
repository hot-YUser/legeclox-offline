package offlinecore

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestFullAssetsLaunchGatePartialAndEmptyCommon(t *testing.T) {
	coreDir := createMinimalCoreDir(t)
	tmp := t.TempDir()
	assetsRoot := filepath.Join(tmp, "assets")
	fakeExe := filepath.Join(tmp, "legeclox_cl.exe")
	if err := os.WriteFile(fakeExe, []byte("exe"), 0o644); err != nil {
		t.Fatal(err)
	}

	var launched atomic.Int32
	gs, err := NewGameState(Options{
		Platform:       "winr",
		Port:           19301,
		CoreDataSource: coreDir,
		AssetsRoot:     assetsRoot,
		SaveDir:        filepath.Join(tmp, "save"),
		GameExe:        fakeExe,
		LaunchGameFn: func(exe string) (int, func(), func() error, error) {
			launched.Add(1)
			return 9001, func() {}, func() error { return nil }, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer gs.Close()

	const sha1 = "1111111111111111111111111111111111111111111111111111111111111111"
	const sha2 = "2222222222222222222222222222222222222222222222222222222222222222"
	gs.Packs.SetManifest(LcpackManifest{
		Version: 1,
		Packs: []LcpackMeta{
			{ID: "common-core", File: "common-core.lcpack", Platform: "common", Tier: "common", Label: "Common Core", Size: 100, SHA256: sha1, FileCount: 2},
			{ID: "winr-core", File: "winr-core.lcpack", Platform: "winr", Tier: "winr", Label: "Winr Core", Size: 200, SHA256: sha2, FileCount: 3},
			{ID: "dgs-core", File: "dgs-core.lcpack", Platform: "dgs", Tier: "dgs", Label: "Dgs Core", Size: 300, SHA256: sha2, FileCount: 1},
		},
	})

	// Seed root manifest, exclusive banner, common dir, and ONLY 1 of 2 applicable packs (partial install).
	_ = os.MkdirAll(filepath.Join(assetsRoot, "common"), 0o755)
	_ = os.WriteFile(filepath.Join(assetsRoot, "common", "file.bin"), []byte("x"), 0o644)
	_ = os.MkdirAll(filepath.Join(assetsRoot, "winr", "ui", "gacha", "banner"), 0o755)
	_ = os.WriteFile(filepath.Join(assetsRoot, "winr", "winr"), []byte("root"), 0o644)
	_ = os.WriteFile(filepath.Join(assetsRoot, "winr", "ui", "gacha", "banner", "gch_sp99999.png"), []byte("png"), 0o644)

	gs.Packs.mu.Lock()
	gs.Packs.installed["common-core"] = LcpackInstalledRecord{SHA256: sha1, Size: 100, FileCount: 2}
	gs.Packs.mu.Unlock()

	h := gs.NewHandler()

	// Partial install: status reports not ready and needs_prompt=true
	if gs.IsFullAssetsReady() || gs.IsBaseAssetsReady() {
		t.Fatalf("partial install must not be ready")
	}
	snap := gs.Packs.Status()
	if snap.Ready || snap.BaseReady || !snap.NeedsPrompt || snap.InstalledPacks != 1 || snap.TotalPacks != 2 || snap.InstalledBytes != 100 || snap.OverallTotalBytes != 300 || snap.RemainingBytes != 200 {
		t.Fatalf("unexpected partial snapshot: %+v", snap)
	}

	// Partial install: /console/api/launch returns 409 ASSETS_NOT_READY without launching game
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:19301/console/api/launch", strings.NewReader(`{}`)))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "ASSETS_NOT_READY") {
		t.Fatalf("expected 409 ASSETS_NOT_READY on partial install, got %d %s", rec.Code, rec.Body.String())
	}
	if launched.Load() != 0 {
		t.Fatalf("LaunchGameFn must not run on partial install")
	}

	// Partial install: ConsumeLaunchTicket returns 403 ASSETS_NOT_READY
	tok := gs.IssueLaunchTicket()
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:19301/console/api/launch_ticket/consume",
		strings.NewReader(`{"token":"`+tok+`","pid":9001}`)))
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "ASSETS_NOT_READY") {
		t.Fatalf("expected 403 ASSETS_NOT_READY on partial install ticket, got %d %s", rec.Code, rec.Body.String())
	}

	// Install all applicable packs, then remove AssetsRoot/common content -> still NOT ready!
	gs.Packs.mu.Lock()
	gs.Packs.installed["winr-core"] = LcpackInstalledRecord{SHA256: sha2, Size: 200, FileCount: 3}
	gs.Packs.mu.Unlock()
	_ = os.Remove(filepath.Join(assetsRoot, "common", "file.bin"))
	if gs.IsFullAssetsReady() {
		t.Fatalf("IsFullAssetsReady() must be false when AssetsRoot/common is empty")
	}

	// Restore non-empty AssetsRoot/common -> ready and launch succeeds!
	_ = os.WriteFile(filepath.Join(assetsRoot, "common", "file.bin"), []byte("x"), 0o644)
	if !gs.IsFullAssetsReady() {
		t.Fatalf("expected IsFullAssetsReady() true once all packs verified and common non-empty")
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:19301/console/api/status", nil))
	var st map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if st["assets_ready"] != true || st["assets_base"] != true {
		t.Fatalf("expected assets_ready/assets_base true, got %v/%v", st["assets_ready"], st["assets_base"])
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:19301/console/api/launch", strings.NewReader(`{}`)))
	if rec.Code != http.StatusOK || launched.Load() != 1 {
		t.Fatalf("expected launch 200 after full install, got code=%d launched=%d body=%s", rec.Code, launched.Load(), rec.Body.String())
	}
}

func TestPackResumeSkipsVerifiedAndMonotonicProgress(t *testing.T) {
	coreDir := createMinimalCoreDir(t)
	tmp := t.TempDir()
	remoteDir := filepath.Join(tmp, "remote")
	_ = os.MkdirAll(remoteDir, 0o755)

	p1Sz, p1Sha, err := WriteLcpack(filepath.Join(remoteDir, "p1.lcpack"), "p1", "common", []LcpackWriteItem{
		{RelPath: "a.bin", TargetDir: "common", RawBytes: bytes.Repeat([]byte("A"), 4096), PlatOff: -1},
	})
	if err != nil {
		t.Fatal(err)
	}
	p2Sz, p2Sha, err := WriteLcpack(filepath.Join(remoteDir, "p2.lcpack"), "p2", "common", []LcpackWriteItem{
		{RelPath: "b.bin", TargetDir: "common", RawBytes: bytes.Repeat([]byte("B"), 64*1024), PlatOff: -1},
	})
	if err != nil {
		t.Fatal(err)
	}
	p3Sz, p3Sha, err := WriteLcpack(filepath.Join(remoteDir, "p3.lcpack"), "p3", "winr", []LcpackWriteItem{
		{RelPath: "winr", TargetDir: "winr", RawBytes: []byte("root"), PlatOff: -1},
		{RelPath: "ui/gacha/banner/gch_sp99999.png", TargetDir: "winr", RawBytes: []byte("png"), PlatOff: -1},
	})
	if err != nil {
		t.Fatal(err)
	}

	var p1Hits, p2Hits, p3Hits atomic.Int32
	fs := http.FileServer(http.Dir(remoteDir))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/p1.lcpack":
			p1Hits.Add(1)
		case "/p2.lcpack":
			p2Hits.Add(1)
		case "/p3.lcpack":
			p3Hits.Add(1)
		}
		fs.ServeHTTP(w, r)
	}))
	defer srv.Close()

	assetsRoot := filepath.Join(tmp, "assets")
	_ = os.MkdirAll(filepath.Join(assetsRoot, "common"), 0o755)
	_ = os.WriteFile(filepath.Join(assetsRoot, "common", "a.bin"), []byte("already"), 0o644)

	gs, err := NewGameState(Options{
		Platform:       "winr",
		Port:           19302,
		CoreDataSource: coreDir,
		AssetsRoot:     assetsRoot,
		SaveDir:        filepath.Join(tmp, "save"),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer gs.Close()

	gs.Packs.SetManifest(LcpackManifest{
		Version:    1,
		ReleaseURL: srv.URL,
		Packs: []LcpackMeta{
			{ID: "p1", File: "p1.lcpack", Platform: "common", Tier: "common", Label: "Pack 1", Size: p1Sz, SHA256: p1Sha, FileCount: 1},
			{ID: "p2", File: "p2.lcpack", Platform: "common", Tier: "common", Label: "Pack 2", Size: p2Sz, SHA256: p2Sha, FileCount: 1},
			{ID: "p3", File: "p3.lcpack", Platform: "winr", Tier: "winr", Label: "Pack 3", Size: p3Sz, SHA256: p3Sha, FileCount: 2},
		},
	})
	// Pre-seed p1 in lcpack_state.json as verified
	gs.Packs.mu.Lock()
	gs.Packs.installed["p1"] = LcpackInstalledRecord{SHA256: p1Sha, Size: p1Sz, FileCount: 1}
	gs.Packs.saveInstalledStateLocked()
	gs.Packs.mu.Unlock()

	// POST /console/api/packs/download with legacy scope="required" must skip p1 and fetch p2+p3
	h := gs.NewHandler()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:19302/console/api/packs/download",
		strings.NewReader(`{"scope":"required"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("download endpoint failed: %d %s", rec.Code, rec.Body.String())
	}

	prevOverall := p1Sz
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		st := gs.Packs.Status()
		if st.OverallDownloadedBytes < prevOverall {
			t.Fatalf("overall_downloaded_bytes regressed: %d -> %d (state=%s)", prevOverall, st.OverallDownloadedBytes, st.State)
		}
		prevOverall = st.OverallDownloadedBytes
		if st.State == "done" {
			break
		}
		if st.State == "error" {
			t.Fatalf("download error: %s", st.Error)
		}
		time.Sleep(5 * time.Millisecond)
	}

	if p1Hits.Load() != 0 {
		t.Fatalf("expected p1 skipped on resume (0 HTTP hits), got %d", p1Hits.Load())
	}
	if p2Hits.Load() == 0 || p3Hits.Load() == 0 {
		t.Fatalf("expected p2 and p3 downloaded, got p2=%d p3=%d", p2Hits.Load(), p3Hits.Load())
	}
	final := gs.Packs.Status()
	wantTotal := p1Sz + p2Sz + p3Sz
	if final.State != "done" || !final.Ready || final.OverallDownloadedBytes != wantTotal || final.OverallTotalBytes != wantTotal || final.RemainingBytes != 0 {
		t.Fatalf("unexpected final status: %+v (want total=%d)", final, wantTotal)
	}
	if final.TotalBytes != p2Sz+p3Sz || final.DownloadedBytes != p2Sz+p3Sz {
		t.Fatalf("expected session bytes equal only missing packs (%d), got %d/%d", p2Sz+p3Sz, final.DownloadedBytes, final.TotalBytes)
	}
}

func TestSlidingSpeedMeterAndETAAndPhases(t *testing.T) {
	meter := newSlidingSpeedMeter(8 * time.Second)
	// Initial anchor at 0 bytes
	if got := meter.Record(0, 0); got != 0 {
		t.Fatalf("expected initial speed 0, got %d", got)
	}
	// Constant 1000 B/s over 4s
	var spd int64
	for i := 0; i < 8; i++ {
		spd = meter.Record(500*time.Millisecond, int64(i+1)*500)
	}
	if spd != 1000 {
		t.Fatalf("expected 1000 B/s, got %d", spd)
	}
	// Feed another 8s at 2000 B/s; old 1000 B/s samples age out of 8s window.
	base := int64(4000)
	for i := 0; i < 16; i++ {
		spd = meter.Record(500*time.Millisecond, base+int64(i+1)*1000)
	}
	if spd != 2000 {
		t.Fatalf("expected smoothed 2000 B/s after 8s window turnover, got %d", spd)
	}

	// ETA rules
	if got := computeETASeconds("downloading", 1500*time.Millisecond, true, 2000, 10000); got != -1 {
		t.Fatalf("expected -1 during first 2s warmup, got %d", got)
	}
	if got := computeETASeconds("downloading", 3*time.Second, true, 0, 10000); got != -1 {
		t.Fatalf("expected -1 when speed is 0, got %d", got)
	}
	if got := computeETASeconds("downloading", 3*time.Second, true, 3000, 10000); got != 4 {
		t.Fatalf("expected ceil(10000/3000)=4, got %d", got)
	}
	if got := computeETASeconds("verifying", 3*time.Second, true, 2000, 5000); got != 3 {
		t.Fatalf("expected preserved ETA=3 during verifying, got %d", got)
	}
	if got := computeETASeconds("done", 3*time.Second, true, 0, 0); got != 0 {
		t.Fatalf("expected ETA=0 when remaining_bytes==0, got %d", got)
	}

	// Snapshot phase progress: verifying & extracting keep overall_downloaded_bytes == installed + activeSize
	gs := newTestPackGameState(t)
	fakeNow := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	gs.Packs.nowFn = func() time.Time { return fakeNow }
	gs.Packs.SetManifest(LcpackManifest{
		Version: 1,
		Packs: []LcpackMeta{
			{ID: "p1", File: "p1.lcpack", Platform: "common", Label: "P1", Size: 1000, SHA256: strings.Repeat("1", 64)},
			{ID: "p2", File: "p2.lcpack", Platform: "common", Label: "P2", Size: 2000, SHA256: strings.Repeat("2", 64)},
		},
	})
	gs.Packs.mu.Lock()
	gs.Packs.installed["p1"] = LcpackInstalledRecord{SHA256: strings.Repeat("1", 64), Size: 1000}
	gs.Packs.state = "verifying"
	gs.Packs.activePack = "p2"
	gs.Packs.activeLabel = "P2"
	gs.Packs.activeSize = 2000
	gs.Packs.activePackBytes.Store(2000)
	gs.Packs.speedBps.Store(500)
	gs.Packs.dlStartTime = fakeNow.Add(-4 * time.Second)
	gs.Packs.hasDLStart = true
	gs.Packs.mu.Unlock()

	snap := gs.Packs.Status()
	if snap.State != "verifying" || snap.ActivePackLabel != "P2" || snap.ActivePackProgress != 1.0 || snap.OverallDownloadedBytes != 3000 || snap.RemainingBytes != 0 || snap.ETASeconds != 0 {
		t.Fatalf("unexpected verifying snapshot: %+v", snap)
	}

	gs.Packs.mu.Lock()
	gs.Packs.state = "extracting"
	gs.Packs.activeExtractBytes.Store(500)
	gs.Packs.mu.Unlock()
	snap = gs.Packs.Status()
	if snap.State != "extracting" || snap.ActivePackProgress != 0.25 || snap.OverallDownloadedBytes != 3000 {
		t.Fatalf("unexpected extracting snapshot: %+v", snap)
	}
}

func TestLegacyAssetsSnapshotAndDefaultConfigAI(t *testing.T) {
	coreDir := createMinimalCoreDir(t)
	tmp := t.TempDir()
	saveDir := filepath.Join(tmp, "save")
	archiveDir := filepath.Join(tmp, "archive")

	// Build minimal legacy complete winr archive
	_ = os.MkdirAll(filepath.Join(archiveDir, "pc_jp", "legeclox_cl", "legeclox_cl_Data", "resource", "characters"), 0o755)
	_ = os.MkdirAll(filepath.Join(archiveDir, "tw_overlay", "ui", "gacha", "banner"), 0o755)
	_ = os.WriteFile(filepath.Join(archiveDir, "tw_overlay", "ui", "gacha", "banner", "gch_sp99999.png"), []byte("png"), 0o644)

	gs, err := NewGameState(Options{
		Platform:       "winr",
		Port:           19303,
		CoreDataSource: coreDir,
		ArchiveDir:     archiveDir,
		SaveDir:        saveDir,
		SysGameLang:    "zh-TW",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer gs.Close()

	// 1. Newly created config.json directly carries "translation_mode": "ai" and omits "auto_download"
	rawCfg, err := os.ReadFile(filepath.Join(saveDir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawCfg), `"translation_mode": "ai"`) {
		t.Fatalf("new config.json must default to translation_mode=ai, got:\n%s", string(rawCfg))
	}
	if strings.Contains(string(rawCfg), `"auto_download"`) {
		t.Fatalf("new config.json must not emit auto_download, got:\n%s", string(rawCfg))
	}

	// 2. Old config.json with auto_download field still loads cleanly without error
	_ = os.WriteFile(filepath.Join(saveDir, "config.json"), []byte(`{"language":"zh-TW","auto_download":false,"translation_mode":"official"}`), 0o644)
	gs2, err := NewGameState(Options{
		Platform:       "winr",
		Port:           19304,
		CoreDataSource: coreDir,
		ArchiveDir:     archiveDir,
		SaveDir:        saveDir,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer gs2.Close()
	if gs2.Cfg.TranslationMode != "official" {
		t.Fatalf("expected official mode preserved from config.json, got %q", gs2.Cfg.TranslationMode)
	}

	// 3. legacy_assets snapshot reports full installed counts and 0 remaining bytes
	gs.Packs.SetManifest(LcpackManifest{
		Version: 1,
		Packs: []LcpackMeta{
			{ID: "common-core", File: "common-core.lcpack", Platform: "common", Size: 1000, SHA256: strings.Repeat("a", 64)},
			{ID: "winr-core", File: "winr-core.lcpack", Platform: "winr", Size: 2000, SHA256: strings.Repeat("b", 64)},
		},
	})
	snap := gs.Packs.Status()
	if !snap.LegacyAssets || !snap.Ready || !snap.BaseReady || snap.InstalledPacks != snap.TotalPacks || snap.TotalPacks != 2 ||
		snap.InstalledBytes != 3000 || snap.OverallDownloadedBytes != 3000 || snap.OverallTotalBytes != 3000 || snap.RemainingBytes != 0 {
		t.Fatalf("unexpected legacy snapshot: %+v", snap)
	}

	// 4. Fallback notification HTML references complete asset pack (not common-core.lcpack)
	html := string(renderOfflineNotificationFallbackHTML("zh-TW"))
	if !strings.Contains(html, "完整資源包") || strings.Contains(html, "common-core.lcpack") {
		t.Fatalf("unexpected fallback html: %s", html)
	}
}

func TestPackCancelRestartRunIDGuardAndErrorLabelAndDirCheck(t *testing.T) {
	coreDir := createMinimalCoreDir(t)
	tmp := t.TempDir()
	remoteDir := filepath.Join(tmp, "remote")
	_ = os.MkdirAll(remoteDir, 0o755)

	p1Sz, p1Sha, err := WriteLcpack(filepath.Join(remoteDir, "common-core.lcpack"), "common-core", "common", []LcpackWriteItem{
		{RelPath: "a.bin", TargetDir: "common", RawBytes: bytes.Repeat([]byte("A"), 8192), PlatOff: -1},
	})
	if err != nil {
		t.Fatal(err)
	}
	p2Sz, p2Sha, err := WriteLcpack(filepath.Join(remoteDir, "winr-ui-core.lcpack"), "winr-ui-core", "winr", []LcpackWriteItem{
		{RelPath: "winr", TargetDir: "winr", RawBytes: []byte("root"), PlatOff: -1},
		{RelPath: "ui/gacha/banner/gch_sp99999.png", TargetDir: "winr", RawBytes: []byte("png"), PlatOff: -1},
	})
	if err != nil {
		t.Fatal(err)
	}

	var p1GetHits atomic.Int32
	blockFirst := make(chan struct{})
	firstEntered := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/common-core.lcpack":
			if r.Method == http.MethodGet && p1GetHits.Add(1) == 1 {
				close(firstEntered)
				select {
				case <-blockFirst:
				case <-r.Context().Done():
				}
				return
			}
			http.ServeFile(w, r, filepath.Join(remoteDir, "common-core.lcpack"))
		case "/winr-ui-core.lcpack":
			http.ServeFile(w, r, filepath.Join(remoteDir, "winr-ui-core.lcpack"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	assetsRoot := filepath.Join(tmp, "assets")
	gs, err := NewGameState(Options{
		Platform:       "winr",
		Port:           19305,
		CoreDataSource: coreDir,
		AssetsRoot:     assetsRoot,
		SaveDir:        filepath.Join(tmp, "save"),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer gs.Close()

	gs.Packs.SetManifest(LcpackManifest{
		Version:    1,
		ReleaseURL: srv.URL,
		Packs: []LcpackMeta{
			{ID: "common-core", File: "common-core.lcpack", Platform: "common", Tier: "common", Label: "核心音訊包", Size: p1Sz, SHA256: p1Sha, FileCount: 1},
			{ID: "winr-ui-core", File: "winr-ui-core.lcpack", Platform: "winr", Tier: "winr", Label: "介面基底包", Size: p2Sz, SHA256: p2Sha, FileCount: 2},
		},
	})

	// 1. CancelDownload immediately followed by StartDownload must wait for previous run and never let stale runID overwrite state.
	if err := gs.Packs.StartDownload("", nil); err != nil {
		t.Fatalf("first StartDownload failed: %v", err)
	}
	select {
	case <-firstEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("first download did not hit server")
	}
	gs.Packs.CancelDownload()
	close(blockFirst)
	if err := gs.Packs.StartDownload("", nil); err != nil {
		t.Fatalf("restart StartDownload failed: %v", err)
	}
	// Stale finishWith with old runID=1 must be ignored while runID=2 is active/done.
	gs.Packs.finishWith(1, "cancelled", "stale")
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		st := gs.Packs.Status()
		if st.State == "done" {
			break
		}
		if st.State == "error" || st.State == "cancelled" {
			t.Fatalf("unexpected restart terminal state: %+v", st)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if st := gs.Packs.Status(); st.State != "done" || !st.Ready {
		t.Fatalf("expected restart to finish done & ready, got %+v", st)
	}

	// 2. Manual deletion of AssetsRoot/common or winr manifest must invalidate common-core / winr-ui-core in Status().
	_ = os.Remove(filepath.Join(assetsRoot, "common", "a.bin"))
	st := gs.Packs.Status()
	if st.Ready || st.InstalledPacks != 1 || st.RemainingBytes != p1Sz {
		t.Fatalf("expected common-core invalidated when AssetsRoot/common emptied, got %+v", st)
	}
	_ = os.WriteFile(filepath.Join(assetsRoot, "common", "a.bin"), []byte("restored"), 0o644)
	_ = os.Remove(filepath.Join(assetsRoot, "winr", "winr"))
	st = gs.Packs.Status()
	if st.Ready || st.InstalledPacks != 1 || st.RemainingBytes != p2Sz {
		t.Fatalf("expected winr-ui-core invalidated when winr manifest removed, got %+v", st)
	}

	// 3. Error state retains active_pack & active_pack_label, and error does not duplicate raw pack ID prefix.
	badSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer badSrv.Close()
	gs.Packs.SetManifest(LcpackManifest{
		Version:    1,
		ReleaseURL: badSrv.URL,
		Packs: []LcpackMeta{
			{ID: "common-core", File: "common-core.lcpack", Platform: "common", Tier: "common", Label: "核心音訊包", Size: p1Sz, SHA256: p1Sha, FileCount: 1},
		},
	})
	_ = os.Remove(filepath.Join(assetsRoot, "common", "a.bin"))
	if err := gs.Packs.StartDownload("", nil); err != nil {
		t.Fatalf("error test StartDownload failed: %v", err)
	}
	deadline = time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		st = gs.Packs.Status()
		if st.State == "error" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if st.State != "error" || st.ActivePack != "common-core" || st.ActivePackLabel != "核心音訊包" {
		t.Fatalf("expected error state to preserve active pack & label, got %+v", st)
	}
	if strings.HasPrefix(st.Error, "common-core:") {
		t.Fatalf("error message must not duplicate raw pack ID prefix, got %q", st.Error)
	}
}
