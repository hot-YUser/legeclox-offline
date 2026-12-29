package offlinecore

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func seedCompleteWinrAssetsForTest(t *testing.T, gs *GameState) {
	t.Helper()
	assetsRoot := gs.AssetsRoot
	commonDir := filepath.Join(assetsRoot, "common")
	winrDir := filepath.Join(assetsRoot, "winr")
	if err := os.MkdirAll(commonDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(commonDir, "marker.bin"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(winrDir, "ui", "gacha", "banner"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(winrDir, "winr"), []byte("root-manifest"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(winrDir, "ui", "gacha", "banner", "gch_sp99999.png"), []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	const sha = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	gs.Packs.SetManifest(LcpackManifest{
		Version: 1,
		Packs: []LcpackMeta{
			{ID: "common-core", File: "common-core.lcpack", Platform: "common", Tier: "common", Size: 10, SHA256: sha},
			{ID: "winr-core", File: "winr-core.lcpack", Platform: "winr", Tier: "winr", Size: 10, SHA256: sha},
		},
	})
	gs.Packs.mu.Lock()
	gs.Packs.installed["common-core"] = LcpackInstalledRecord{SHA256: sha, Size: 10, FileCount: 1}
	gs.Packs.installed["winr-core"] = LcpackInstalledRecord{SHA256: sha, Size: 10, FileCount: 1}
	gs.Packs.saveInstalledStateLocked()
	gs.Packs.mu.Unlock()
}

func TestWinLauncherGuardTicketsAndEndpoints(t *testing.T) {
	coreDir := createMinimalCoreDir(t)
	tmp := t.TempDir()
	assetsRoot := filepath.Join(tmp, "assets")
	exeDir := filepath.Join(tmp, "app")
	if err := os.MkdirAll(exeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	fakeExe := filepath.Join(exeDir, "legeclox_cl.exe")
	if err := os.WriteFile(fakeExe, []byte("exe"), 0o644); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	fakeNow := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	getNow := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return fakeNow
	}
	advanceNow := func(d time.Duration) {
		mu.Lock()
		fakeNow = fakeNow.Add(d)
		mu.Unlock()
	}

	var focused atomic.Bool
	var focusedGame atomic.Bool
	var startedPID atomic.Int32
	var exitedCount atomic.Int32
	var stopGameCh chan struct{}
	wv2False := false

	gs, err := NewGameState(Options{
		Platform:       "winr",
		Port:           19123,
		CoreDataSource: coreDir,
		AssetsRoot:     assetsRoot,
		SaveDir:        filepath.Join(tmp, "save"),
		GameExe:        fakeExe,
		ExeDir:         exeDir,
		WebView2Ready:  &wv2False,
		OnFocus: func() {
			focused.Store(true)
		},
		OnFocusGame: func() bool {
			focusedGame.Store(true)
			return true
		},
		OnGameStarted: func(pid int) {
			startedPID.Store(int32(pid))
		},
		OnGameExited: func() {
			exitedCount.Add(1)
		},
		LaunchGameFn: func(exe string) (int, func(), func() error, error) {
			ch := make(chan struct{})
			mu.Lock()
			stopGameCh = ch
			mu.Unlock()
			return 5150,
				func() { <-ch },
				func() error {
					select {
					case <-ch:
					default:
						close(ch)
					}
					return nil
				},
				nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer gs.Close()
	gs.nowFn = getNow
	h := gs.NewHandler()

	// 1. EnsureHookIniSynced writes actual port to legeclo_offline.ini
	gs.EnsureHookIniSynced()
	iniBytes, err := os.ReadFile(filepath.Join(exeDir, "legeclo_offline.ini"))
	if err != nil {
		t.Fatalf("read legeclo_offline.ini: %v", err)
	}
	if !strings.Contains(string(iniBytes), "port=19123\n") {
		t.Fatalf("expected port=19123 in ini, got:\n%s", string(iniBytes))
	}

	// 2. GET /console/api/ping
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:19123/console/api/ping", nil))
	if rec.Code != 200 {
		t.Fatalf("ping status=%d body=%s", rec.Code, rec.Body.String())
	}
	var ping map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &ping); err != nil {
		t.Fatal(err)
	}
	if ping["ok"] != true || ping["app"] != "legeclo_offline" || ping["version"] != ReleaseVersion ||
		toInt(ping["port"], 0) != 19123 || ping["exe_dir"] != exeDir || ping["game_running"] != false {
		t.Fatalf("unexpected ping payload: %#v", ping)
	}

	// 3. POST /console/api/focus invokes OnFocus
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:19123/console/api/focus", nil))
	if rec.Code != 200 || !focused.Load() {
		t.Fatalf("focus failed: code=%d focused=%v", rec.Code, focused.Load())
	}

	// 4. POST /console/api/focus_game returns 404 when game is not running
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:19123/console/api/focus_game", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 when game not running, got %d", rec.Code)
	}

	// 5. Missing base assets blocks ticket consumption with 403 ASSETS_NOT_READY
	tokMissingAssets := gs.IssueLaunchTicket()
	if len(tokMissingAssets) != 32 {
		t.Fatalf("expected 32-char hex token, got %q", tokMissingAssets)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:19123/console/api/launch_ticket/consume",
		strings.NewReader(`{"token":"`+tokMissingAssets+`","pid":9001}`)))
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "ASSETS_NOT_READY") {
		t.Fatalf("expected 403 ASSETS_NOT_READY, got %d %s", rec.Code, rec.Body.String())
	}

	// 6. Seed complete assets -> ticket consumes once, updates PID, rejects replay
	seedCompleteWinrAssetsForTest(t, gs)
	tok := gs.IssueLaunchTicket()
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:19123/console/api/launch_ticket/consume",
		strings.NewReader(`{"token":"`+tok+`","pid":7777}`)))
	if rec.Code != 200 {
		t.Fatalf("expected 200 on valid ticket, got %d %s", rec.Code, rec.Body.String())
	}
	_, curPID, _ := gs.GameProcessStatus()
	if curPID != 7777 {
		t.Fatalf("expected gamePID=7777 after consume, got %d", curPID)
	}
	// Replay must fail with 403 INVALID_TOKEN
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:19123/console/api/launch_ticket/consume",
		strings.NewReader(`{"token":"`+tok+`","pid":7777}`)))
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "INVALID_TOKEN") {
		t.Fatalf("expected 403 INVALID_TOKEN on replay, got %d %s", rec.Code, rec.Body.String())
	}

	// 7. Expired ticket fails with 403 TOKEN_EXPIRED
	tokExp := gs.IssueLaunchTicket()
	advanceNow(46 * time.Second)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:19123/console/api/launch_ticket/consume",
		strings.NewReader(`{"token":"`+tokExp+`","pid":8888}`)))
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "TOKEN_EXPIRED") {
		t.Fatalf("expected 403 TOKEN_EXPIRED, got %d %s", rec.Code, rec.Body.String())
	}

	// 8. Concurrent consume race safety: exactly one goroutine succeeds
	tokRace := gs.IssueLaunchTicket()
	var wins atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			if ok, _ := gs.ConsumeLaunchTicket(tokRace, 6000+id); ok {
				wins.Add(1)
			}
		}(i)
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatalf("expected exactly 1 concurrent consume win, got %d", wins.Load())
	}

	// 9. embedded_webview + webview2_ready in /console/api/status
	gs.SetEmbeddedWebView(true)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:19123/console/api/status", nil))
	var st map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &st)
	if st["embedded_webview"] != true || st["webview2_ready"] != true {
		t.Fatalf("expected embedded_webview=true and webview2_ready=true, got %v / %v", st["embedded_webview"], st["webview2_ready"])
	}

	// 10. Launch lifecycle: OnGameStarted, focus_game=200, OnGameExited on exit
	pid, _, already, err := gs.LaunchOrRestartGame(false)
	if err != nil || already || pid != 5150 {
		t.Fatalf("launch failed: pid=%d already=%v err=%v", pid, already, err)
	}
	deadline := time.Now().Add(500 * time.Millisecond)
	for startedPID.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if startedPID.Load() != 5150 {
		t.Fatalf("expected OnGameStarted(5150), got %d", startedPID.Load())
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:19123/console/api/focus_game", nil))
	if rec.Code != 200 || !focusedGame.Load() {
		t.Fatalf("expected focus_game=200 while running, got %d focused=%v", rec.Code, focusedGame.Load())
	}
	// Simulate game exit
	mu.Lock()
	close(stopGameCh)
	mu.Unlock()
	deadline = time.Now().Add(500 * time.Millisecond)
	for exitedCount.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if exitedCount.Load() != 1 {
		t.Fatalf("expected OnGameExited to fire once, got %d", exitedCount.Load())
	}
	if gs.IsGameRunning() {
		t.Fatalf("expected gameRunning=false after exit")
	}

	// 11. Child env builder strips stale keys and injects fresh ticket + port
	env := buildChildEnvWithLaunchTicket([]string{
		"PATH=/usr/bin",
		"LEGECLO_LAUNCH_TOKEN=stale",
		"legeclo_console_port=9999",
	}, "fresh123", 19123)
	joined := strings.Join(env, "\n")
	if strings.Contains(joined, "stale") || strings.Contains(joined, "9999") {
		t.Fatalf("stale env vars not stripped: %v", env)
	}
	if !strings.Contains(joined, "LEGECLO_LAUNCH_TOKEN=fresh123") || !strings.Contains(joined, "LEGECLO_CONSOLE_PORT=19123") {
		t.Fatalf("missing fresh env vars: %v", env)
	}
}

func TestWinLauncherGuardRestartAndConcurrencyRaces(t *testing.T) {
	coreDir := createMinimalCoreDir(t)
	tmp := t.TempDir()
	exeDir := filepath.Join(tmp, "app")
	if err := os.MkdirAll(exeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	fakeExe := filepath.Join(exeDir, "legeclox_cl.exe")
	if err := os.WriteFile(fakeExe, []byte("exe"), 0o644); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var stopChans []chan struct{}
	var launchCalls atomic.Int32
	var startedEvents atomic.Int32
	var exitedEvents atomic.Int32
	var failNextLaunch atomic.Bool

	gs, err := NewGameState(Options{
		Platform:       "winr",
		Port:           19124,
		CoreDataSource: coreDir,
		AssetsRoot:     filepath.Join(tmp, "assets"),
		SaveDir:        filepath.Join(tmp, "save"),
		GameExe:        fakeExe,
		ExeDir:         exeDir,
		OnGameStarted: func(pid int) {
			startedEvents.Add(1)
		},
		OnGameExited: func() {
			exitedEvents.Add(1)
		},
		LaunchGameFn: func(exe string) (int, func(), func() error, error) {
			if failNextLaunch.Swap(false) {
				return 0, nil, nil, errors.New("simulated launch failure")
			}
			// Simulate realistic spawn latency to expose concurrent launch races
			time.Sleep(15 * time.Millisecond)
			id := int(launchCalls.Add(1))
			ch := make(chan struct{})
			mu.Lock()
			stopChans = append(stopChans, ch)
			mu.Unlock()
			return 7000 + id,
				func() { <-ch },
				func() error {
					select {
					case <-ch:
					default:
						close(ch)
					}
					return nil
				},
				nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer gs.Close()
	seedCompleteWinrAssetsForTest(t, gs)

	// 1. Concurrent LaunchOrRestartGame(false): strictly 1 spawns, 7 get alreadyRunning=true
	var wins, alreadyCnt atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, already, lerr := gs.LaunchOrRestartGame(false)
			if lerr != nil {
				t.Errorf("unexpected launch err: %v", lerr)
				return
			}
			if already {
				alreadyCnt.Add(1)
			} else {
				wins.Add(1)
			}
		}()
	}
	wg.Wait()
	if wins.Load() != 1 || alreadyCnt.Load() != 7 || launchCalls.Load() != 1 {
		t.Fatalf("concurrent launch serialization failed: wins=%d already=%d calls=%d",
			wins.Load(), alreadyCnt.Load(), launchCalls.Load())
	}

	// 2. Restart (restart=true) must NOT trigger OnGameExited for the stopped old process
	pid2, restarted, already, err := gs.LaunchOrRestartGame(true)
	if err != nil || !restarted || already || pid2 != 7002 {
		t.Fatalf("restart failed: pid=%d restarted=%v already=%v err=%v", pid2, restarted, already, err)
	}
	time.Sleep(40 * time.Millisecond)
	if exitedEvents.Load() != 0 {
		t.Fatalf("expected OnGameExited suppressed during restart, got %d", exitedEvents.Load())
	}

	// 3. When the restarted process exits naturally, OnGameExited fires exactly once
	mu.Lock()
	close(stopChans[len(stopChans)-1])
	mu.Unlock()
	deadline := time.Now().Add(500 * time.Millisecond)
	for exitedEvents.Load() < 1 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if exitedEvents.Load() != 1 {
		t.Fatalf("expected OnGameExited=1 after natural exit, got %d", exitedEvents.Load())
	}

	// 4. Failed restart (old stopped, new launch fails) must still wake launcher via OnGameExited
	_, _, _, err = gs.LaunchOrRestartGame(false)
	if err != nil {
		t.Fatalf("launch before failed restart: %v", err)
	}
	failNextLaunch.Store(true)
	_, restarted, _, err = gs.LaunchOrRestartGame(true)
	if err == nil || !restarted {
		t.Fatalf("expected failed restart error, got restarted=%v err=%v", restarted, err)
	}
	if exitedEvents.Load() != 2 {
		t.Fatalf("expected OnGameExited=2 after failed restart so launcher wakes, got %d", exitedEvents.Load())
	}

	// 5. Instant exit (< OnGameStarted delay) must NOT fire OnGameStarted after exit, even if saving the exit is slow
	startedBefore := startedEvents.Load()
	exitedBefore := exitedEvents.Load()
	gs.mu.Lock()
	gs.LaunchGameFn = func(exe string) (int, func(), func() error, error) {
		// The exit is saved under this lock, so the save now outlasts the OnGameStarted delay.
		gs.mu.Lock()
		time.AfterFunc(50*time.Millisecond, gs.mu.Unlock)
		return 8888, func() {}, func() error { return nil }, nil
	}
	gs.mu.Unlock()
	if _, _, _, err := gs.LaunchOrRestartGame(false); err != nil {
		t.Fatalf("instant exit launch err: %v", err)
	}
	deadline = time.Now().Add(5 * time.Second)
	for exitedEvents.Load() == exitedBefore && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if exitedEvents.Load() != exitedBefore+1 {
		t.Fatalf("expected OnGameExited to fire on instant exit, got %d", exitedEvents.Load()-exitedBefore)
	}
	if startedEvents.Load() != startedBefore {
		t.Fatalf("expected OnGameStarted NOT to fire after instant exit, delta=%d", startedEvents.Load()-startedBefore)
	}
}

func TestWinLauncherGuardOfflineDirIniLayout(t *testing.T) {
	coreDir := createMinimalCoreDir(t)
	tmp := t.TempDir()
	gameRoot := filepath.Join(tmp, "game")
	offlineDir := filepath.Join(gameRoot, "offline")
	if err := os.MkdirAll(gameRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	fakeExe := filepath.Join(gameRoot, "legeclox_cl.exe")
	if err := os.WriteFile(fakeExe, []byte("exe"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. Subdir layout: OfflineDir set (even if not yet created on disk) -> writes offline/legeclo_offline.ini with zero root residue
	gs, err := NewGameState(Options{
		Platform:       "winr",
		Port:           19234,
		CoreDataSource: coreDir,
		AssetsRoot:     filepath.Join(gameRoot, "assets"),
		SaveDir:        filepath.Join(gameRoot, "save_data"),
		GameExe:        fakeExe,
		ExeDir:         gameRoot,
		OfflineDir:     offlineDir,
		LaunchGameFn: func(exe string) (int, func(), func() error, error) {
			if exe != fakeExe {
				t.Errorf("expected exe=%s, got %s", fakeExe, exe)
			}
			return 6201, func() {}, func() error { return nil }, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer gs.Close()
	seedCompleteWinrAssetsForTest(t, gs)

	expectedIni := filepath.Join(offlineDir, "legeclo_offline.ini")
	if got := gs.HookIniPath(); got != expectedIni {
		t.Fatalf("HookIniPath()=%q, want %q", got, expectedIni)
	}
	gs.EnsureHookIniSynced()

	iniBytes, err := os.ReadFile(expectedIni)
	if err != nil {
		t.Fatalf("read offline/legeclo_offline.ini: %v", err)
	}
	if !strings.Contains(string(iniBytes), "port=19234\n") {
		t.Fatalf("expected port=19234 in offline ini, got:\n%s", string(iniBytes))
	}
	rootIni := filepath.Join(gameRoot, "legeclo_offline.ini")
	if _, err := os.Stat(rootIni); !os.IsNotExist(err) {
		t.Fatalf("expected zero legeclo_offline.ini residue in game root, stat err=%v", err)
	}

	// LaunchOrRestartGame also rewrites hook ini without leaving any residue in gameRoot
	if _, _, _, err := gs.LaunchOrRestartGame(false); err != nil {
		t.Fatalf("LaunchOrRestartGame err: %v", err)
	}
	if _, err := os.Stat(rootIni); !os.IsNotExist(err) {
		t.Fatalf("expected zero legeclo_offline.ini residue in game root after launch, stat err=%v", err)
	}

	// 2. Flat layout fallback: OfflineDir empty -> writes gameRoot/legeclo_offline.ini
	flatRoot := filepath.Join(tmp, "flat_game")
	if err := os.MkdirAll(flatRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	flatExe := filepath.Join(flatRoot, "legeclox_cl.exe")
	if err := os.WriteFile(flatExe, []byte("exe"), 0o644); err != nil {
		t.Fatal(err)
	}
	gsFlat, err := NewGameState(Options{
		Platform:       "winr",
		Port:           19235,
		CoreDataSource: coreDir,
		SaveDir:        filepath.Join(flatRoot, "save_data"),
		GameExe:        flatExe,
		ExeDir:         flatRoot,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer gsFlat.Close()

	wantFlatIni := filepath.Join(flatRoot, "legeclo_offline.ini")
	if got := gsFlat.HookIniPath(); got != wantFlatIni {
		t.Fatalf("flat HookIniPath()=%q, want %q", got, wantFlatIni)
	}
	flatBytes, err := os.ReadFile(wantFlatIni)
	if err != nil {
		t.Fatalf("read flat legeclo_offline.ini: %v", err)
	}
	if !strings.Contains(string(flatBytes), "port=19235\n") {
		t.Fatalf("expected port=19235 in flat ini, got:\n%s", string(flatBytes))
	}
}
