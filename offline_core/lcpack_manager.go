package offlinecore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	defaultAssetsReleaseURL = "https://github.com/hot-YUser/legeclox-offline/releases/download/v6.0-assets"
	rangeWorkers            = 6
	minRangeSize            = 4 << 20                       // 4 MiB
	maxLcpackSize     int64 = (22 * (1 << 30)) / 10         // 2.2 GiB safety cap
)

var errRangeNotSupported = errors.New("server ignored Range header and returned 200 OK")

// LcpackMeta describes one .lcpack artifact in lcpack_manifest.json.
type LcpackMeta struct {
	ID        string   `json:"id"`
	File      string   `json:"file"`
	Platform  string   `json:"platform"` // "common", "winr", "dgs"
	Tier      string   `json:"tier"`     // unpack subdir: "common", "winr", "dgs"
	Scope     string   `json:"scope"`    // "required", "recommended", "optional"
	Lang      string   `json:"lang,omitempty"`
	Size      int64    `json:"size"`
	SHA256    string   `json:"sha256"`
	FileCount int      `json:"file_count"`
	Label     string   `json:"label,omitempty"`
	Files     []string `json:"files,omitempty"` // optional exact file list for on-demand lookup
}

// LcpackManifest is the semantic pack index shared across Windows and Android.
type LcpackManifest struct {
	Version    int          `json:"version"`
	AssetTag   string       `json:"asset_tag"` // e.g. "v6.0-assets"
	ReleaseURL string       `json:"release_url,omitempty"`
	Packs      []LcpackMeta `json:"packs"`
}

// LcpackInstalledRecord persists verified installed pack state on disk.
type LcpackInstalledRecord struct {
	SHA256      string `json:"sha256"`
	Size        int64  `json:"size"`
	FileCount   int    `json:"file_count"`
	InstalledAt int64  `json:"installed_at"`
}

// PackDownloadSnapshot is returned by /console/api/packs/status for unified progress bars.
type PackDownloadSnapshot struct {
	State           string         `json:"state"` // idle | downloading | extracting | done | error | cancelled
	Platform        string         `json:"platform"`
	BaseReady       bool           `json:"base_ready"`
	LegacyAssets    bool           `json:"legacy_assets"`
	NeedsPrompt     bool           `json:"needs_prompt"`
	ReleaseBaseURL  string         `json:"release_base_url"`
	ActivePack      string         `json:"active_pack"`
	CompletedPacks  int            `json:"completed_packs"`
	QueuedPacks     int            `json:"queued_packs"`
	DownloadedBytes int64          `json:"downloaded_bytes"`
	TotalBytes      int64          `json:"total_bytes"`
	SpeedBps        int64          `json:"speed_bps"`
	Error           string         `json:"error,omitempty"`
	Packs           []PackViewItem `json:"packs"`
}

type PackViewItem struct {
	ID        string `json:"id"`
	File      string `json:"file"`
	Platform  string `json:"platform"`
	Scope     string `json:"scope"`
	Lang      string `json:"lang,omitempty"`
	Label     string `json:"label,omitempty"`
	Size      int64  `json:"size"`
	FileCount int    `json:"file_count"`
	Installed bool   `json:"installed"`
}

type PackManager struct {
	mu          sync.RWMutex
	gs          *GameState
	manifest    LcpackManifest
	fileToPack  map[string]string // relSlash -> packID (filtered to common + gs.Platform)
	installed   map[string]LcpackInstalledRecord
	state       string
	activePack  string
	donePacks   int
	queuedPacks int
	dlBytes     atomic.Int64
	totalBytes  int64
	speedBps    atomic.Int64
	lastErr     string
	cancelFn    context.CancelFunc

	// Per-pack singleflight lock for on-demand auto-fetch
	ondemandMu sync.Mutex
	inFlight   map[string]*sync.Mutex
}

func NewPackManager(gs *GameState) *PackManager {
	pm := &PackManager{
		gs:         gs,
		fileToPack: map[string]string{},
		installed:  map[string]LcpackInstalledRecord{},
		state:      "idle",
		inFlight:   map[string]*sync.Mutex{},
	}
	pm.loadManifest()
	pm.loadInstalledState()
	return pm
}

func (pm *PackManager) loadManifest() {
	if pm.gs.CoreFS == nil {
		return
	}
	b, err := pm.gs.CoreFS.ReadFile("asset_union", "lcpack_manifest.json")
	if err != nil {
		return
	}
	var m LcpackManifest
	if err := json.Unmarshal(b, &m); err != nil {
		return
	}
	pm.mu.Lock()
	pm.manifest = m
	pm.rebuildIndexLocked()
	pm.mu.Unlock()
}

func (pm *PackManager) SetManifest(m LcpackManifest) {
	pm.mu.Lock()
	pm.manifest = m
	pm.rebuildIndexLocked()
	pm.mu.Unlock()
}

func (pm *PackManager) rebuildIndexLocked() {
	pm.fileToPack = make(map[string]string, 4096)
	plat := pm.gs.Platform
	for _, p := range pm.manifest.Packs {
		if p.Platform != "common" && p.Platform != plat {
			continue
		}
		for _, f := range p.Files {
			pm.fileToPack[f] = p.ID
		}
	}
}

func (pm *PackManager) stateFilePath() string {
	root := pm.gs.AssetsRoot
	if root == "" {
		root = pm.gs.SaveDir
	}
	return filepath.Join(root, "lcpack_state.json")
}

func (pm *PackManager) loadInstalledState() {
	b, err := os.ReadFile(pm.stateFilePath())
	if err != nil {
		return
	}
	var m map[string]LcpackInstalledRecord
	if err := json.Unmarshal(b, &m); err == nil && m != nil {
		pm.mu.Lock()
		pm.installed = m
		pm.mu.Unlock()
	}
}

func (pm *PackManager) saveInstalledStateLocked() {
	if pm.gs.AssetsRoot == "" {
		return
	}
	_ = os.MkdirAll(pm.gs.AssetsRoot, 0o755)
	b, err := json.MarshalIndent(pm.installed, "", "  ")
	if err != nil {
		return
	}
	_ = writeAtomic(pm.stateFilePath(), b)
}

func (pm *PackManager) effectiveReleaseBaseURLLocked(cfgURL string) string {
	if u := strings.TrimRight(strings.TrimSpace(cfgURL), "/"); u != "" {
		return u
	}
	if u := strings.TrimRight(strings.TrimSpace(pm.manifest.ReleaseURL), "/"); u != "" {
		return u
	}
	return defaultAssetsReleaseURL
}

func (pm *PackManager) effectiveReleaseBaseURL() string {
	pm.gs.mu.RLock()
	cfgURL := pm.gs.Cfg.AssetsBaseURL
	pm.gs.mu.RUnlock()

	pm.mu.RLock()
	res := pm.effectiveReleaseBaseURLLocked(cfgURL)
	pm.mu.RUnlock()
	return res
}

func (pm *PackManager) isPackInstalledLocked(p LcpackMeta, legacyReady bool) bool {
	if rec, ok := pm.installed[p.ID]; ok {
		if strings.TrimSpace(p.SHA256) != "" && strings.EqualFold(rec.SHA256, p.SHA256) {
			return true
		}
	}
	if legacyReady {
		if p.Platform == "common" || p.Platform == pm.gs.Platform {
			if p.Lang == "" {
				return true
			}
			if p.Lang == "zh-TW" && pm.gs.hasOverlayDir("zh-TW") {
				return true
			}
			if p.Lang == "en" && pm.gs.hasOverlayDir("en") {
				return true
			}
		}
	}
	return false
}

// Status returns a snapshot of installed packs and live unified download progress.
func (pm *PackManager) Status() PackDownloadSnapshot {
	legacy := pm.gs.hasLegacyBaseAssets()
	baseReady := pm.gs.IsBaseAssetsReady()
	pm.gs.mu.RLock()
	cfgURL := pm.gs.Cfg.AssetsBaseURL
	pm.gs.mu.RUnlock()

	pm.mu.RLock()
	defer pm.mu.RUnlock()

	plat := pm.gs.Platform
	items := make([]PackViewItem, 0, len(pm.manifest.Packs))
	for _, p := range pm.manifest.Packs {
		if p.Platform != "common" && p.Platform != plat {
			continue
		}
		items = append(items, PackViewItem{
			ID:        p.ID,
			File:      p.File,
			Platform:  p.Platform,
			Scope:     p.Scope,
			Lang:      p.Lang,
			Label:     p.Label,
			Size:      p.Size,
			FileCount: p.FileCount,
			Installed: pm.isPackInstalledLocked(p, legacy),
		})
	}
	needsPrompt := !baseReady && len(items) > 0 && pm.state == "idle"
	return PackDownloadSnapshot{
		State:           pm.state,
		Platform:        plat,
		BaseReady:       baseReady,
		LegacyAssets:    legacy,
		NeedsPrompt:     needsPrompt,
		ReleaseBaseURL:  pm.effectiveReleaseBaseURLLocked(cfgURL),
		ActivePack:      pm.activePack,
		CompletedPacks:  pm.donePacks,
		QueuedPacks:     pm.queuedPacks,
		DownloadedBytes: pm.dlBytes.Load(),
		TotalBytes:      pm.totalBytes,
		SpeedBps:        pm.speedBps.Load(),
		Error:           pm.lastErr,
		Packs:           items,
	}
}

// StartDownload starts an async unified download of missing packs matching scope ("required", "recommended", "all")
// or an explicit list of packIDs.
func (pm *PackManager) StartDownload(scope string, packIDs []string) error {
	pm.mu.Lock()
	if pm.state == "downloading" || pm.state == "extracting" {
		pm.mu.Unlock()
		return errors.New("download already in progress")
	}
	legacy := pm.gs.hasLegacyBaseAssets()
	plat := pm.gs.Platform
	pm.gs.mu.RLock()
	curLang := pm.gs.langKey(pm.gs.Cfg.Language)
	pm.gs.mu.RUnlock()

	wantSet := map[string]bool{}
	for _, id := range packIDs {
		wantSet[id] = true
	}

	var queue []LcpackMeta
	var totalBytes int64
	for _, p := range pm.manifest.Packs {
		if p.Platform != "common" && p.Platform != plat {
			continue
		}
		if pm.isPackInstalledLocked(p, legacy) {
			continue
		}
		match := false
		if len(wantSet) > 0 {
			match = wantSet[p.ID]
		} else {
			switch scope {
			case "required":
				match = p.Scope == "required" || (p.Lang != "" && p.Lang == curLang)
			case "recommended":
				match = p.Scope == "required" || p.Scope == "recommended" || (p.Lang != "" && p.Lang == curLang)
			default: // "all"
				match = true
			}
		}
		if match {
			queue = append(queue, p)
			totalBytes += p.Size
		}
	}

	if len(queue) == 0 {
		pm.state = "done"
		pm.lastErr = ""
		pm.mu.Unlock()
		return nil
	}

	// Download smallest required packs first so base UI is ready rapidly
	sort.SliceStable(queue, func(i, j int) bool {
		ri := scopeRank(queue[i].Scope)
		rj := scopeRank(queue[j].Scope)
		if ri != rj {
			return ri < rj
		}
		return queue[i].Size < queue[j].Size
	})

	ctx, cancel := context.WithCancel(context.Background())
	pm.state = "downloading"
	pm.activePack = queue[0].ID
	pm.donePacks = 0
	pm.queuedPacks = len(queue)
	pm.totalBytes = totalBytes
	pm.dlBytes.Store(0)
	pm.speedBps.Store(0)
	pm.lastErr = ""
	pm.cancelFn = cancel
	pm.mu.Unlock()

	go pm.runDownloadQueue(ctx, queue)
	return nil
}

func scopeRank(s string) int {
	switch s {
	case "required":
		return 0
	case "recommended":
		return 1
	default:
		return 2
	}
}

func (pm *PackManager) CancelDownload() {
	pm.mu.Lock()
	cancel := pm.cancelFn
	pm.cancelFn = nil
	if pm.state == "downloading" || pm.state == "extracting" {
		pm.state = "cancelled"
	}
	pm.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (pm *PackManager) acquirePackLock(packID string) *sync.Mutex {
	pm.ondemandMu.Lock()
	lk := pm.inFlight[packID]
	if lk == nil {
		lk = &sync.Mutex{}
		pm.inFlight[packID] = lk
	}
	pm.ondemandMu.Unlock()
	return lk
}

func (pm *PackManager) runDownloadQueue(ctx context.Context, queue []LcpackMeta) {
	baseURL := pm.effectiveReleaseBaseURL()
	tmpDir := filepath.Join(pm.gs.AssetsRoot, ".lcpack_tmp")
	_ = os.MkdirAll(tmpDir, 0o755)

	// Background speed meter (sampled every 500ms)
	meterStop := make(chan struct{})
	go func() {
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()
		prevBytes := pm.dlBytes.Load()
		prevTime := time.Now()
		for {
			select {
			case <-meterStop:
				pm.speedBps.Store(0)
				return
			case now := <-ticker.C:
				cur := pm.dlBytes.Load()
				dt := now.Sub(prevTime).Seconds()
				if dt > 0 {
					pm.speedBps.Store(int64(float64(cur-prevBytes) / dt))
				}
				prevBytes = cur
				prevTime = now
			}
		}
	}()
	defer close(meterStop)

	for _, p := range queue {
		if ctx.Err() != nil {
			pm.finishWith("cancelled", "")
			return
		}
		pm.mu.Lock()
		pm.state = "downloading"
		pm.activePack = p.ID
		pm.mu.Unlock()

		// Share per-pack singleflight lock with EnsurePackForAsset to avoid racing on .part files.
		lk := pm.acquirePackLock(p.ID)
		lk.Lock()
		if ctx.Err() != nil {
			lk.Unlock()
			pm.finishWith("cancelled", "")
			return
		}
		pm.mu.RLock()
		already := pm.isPackInstalledLocked(p, false)
		pm.mu.RUnlock()
		var err error
		if !already {
			err = pm.fetchAndInstallPack(ctx, baseURL, tmpDir, p, true)
		}
		lk.Unlock()

		if err != nil {
			if ctx.Err() != nil {
				pm.finishWith("cancelled", "")
				return
			}
			pm.finishWith("error", fmt.Sprintf("%s: %v", p.ID, err))
			return
		}

		pm.mu.Lock()
		pm.donePacks++
		pm.mu.Unlock()
	}

	// Ensure local root manifest (winr / dgs) is seeded right after unpacking
	pm.gs.SeedLocalRootManifest()
	pm.finishWith("done", "")
}

func (pm *PackManager) finishWith(st, errMsg string) {
	pm.mu.Lock()
	pm.state = st
	pm.lastErr = errMsg
	pm.activePack = ""
	pm.cancelFn = nil
	pm.mu.Unlock()
}

// EnsurePackForAsset downloads a single missing optional .lcpack on demand (with singleflight dedup).
func (pm *PackManager) EnsurePackForAsset(relSlash string) bool {
	pm.gs.mu.RLock()
	auto := pm.gs.Cfg.AutoDownload
	pm.gs.mu.RUnlock()
	if !auto {
		return false
	}
	pm.mu.RLock()
	packID := pm.fileToPack[relSlash]
	var target *LcpackMeta
	for i := range pm.manifest.Packs {
		if pm.manifest.Packs[i].ID == packID {
			cp := pm.manifest.Packs[i]
			target = &cp
			break
		}
	}
	pm.mu.RUnlock()
	if target == nil {
		return false
	}

	// Singleflight per packID so concurrent asset requests and queue downloads serialize cleanly.
	lk := pm.acquirePackLock(packID)
	lk.Lock()
	defer lk.Unlock()

	pm.mu.RLock()
	already := pm.isPackInstalledLocked(*target, false)
	pm.mu.RUnlock()
	if already {
		return true
	}

	tmpDir := filepath.Join(pm.gs.AssetsRoot, ".lcpack_tmp")
	_ = os.MkdirAll(tmpDir, 0o755)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	if err := pm.fetchAndInstallPack(ctx, pm.effectiveReleaseBaseURL(), tmpDir, *target, false); err != nil {
		return false
	}
	return true
}

func (pm *PackManager) fetchAndInstallPack(ctx context.Context, baseURL, tmpDir string, p LcpackMeta, trackGlobal bool) error {
	url := strings.TrimRight(baseURL, "/") + "/" + p.File
	if err := validateExternalURL(url); err != nil {
		return fmt.Errorf("invalid asset download URL: %w", err)
	}
	partPath := filepath.Join(tmpDir, p.File+".part")

	if err := pm.downloadFileHighSpeed(ctx, url, partPath, p.Size, trackGlobal); err != nil {
		return err
	}

	if err := VerifyFileSHA256(partPath, p.SHA256); err != nil {
		_ = os.Remove(partPath)
		return err
	}

	if trackGlobal {
		pm.mu.Lock()
		pm.state = "extracting"
		pm.mu.Unlock()
	}

	count, err := UnpackLcpack(partPath, pm.gs.AssetsRoot, pm.gs.Platform, nil)
	if err != nil {
		return err
	}
	_ = os.Remove(partPath)

	pm.mu.Lock()
	pm.installed[p.ID] = LcpackInstalledRecord{
		SHA256:      p.SHA256,
		Size:        p.Size,
		FileCount:   count,
		InstalledAt: time.Now().Unix(),
	}
	pm.saveInstalledStateLocked()
	pm.mu.Unlock()
	return nil
}

func (pm *PackManager) downloadFileHighSpeed(ctx context.Context, url, dstPath string, expectedSize int64, trackGlobal bool) error {
	client := getDownloadHTTPClient()

	// Check if server supports Range and verify HEAD Content-Length matches manifest p.Size
	var headLen int64 = -1
	supportsRange := false
	if req, err := http.NewRequestWithContext(ctx, http.MethodHead, url, nil); err == nil {
		if resp, err := client.Do(req); err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				headLen = resp.ContentLength
				if strings.Contains(strings.ToLower(resp.Header.Get("Accept-Ranges")), "bytes") {
					supportsRange = true
				}
			}
		}
	}

	if supportsRange && expectedSize >= minRangeSize && expectedSize <= maxLcpackSize && headLen == expectedSize {
		err := pm.downloadParallelRange(ctx, client, url, dstPath, expectedSize, trackGlobal)
		if errors.Is(err, errRangeNotSupported) {
			_ = os.Remove(dstPath)
			return pm.downloadSingleStream(ctx, client, url, dstPath, expectedSize, trackGlobal)
		}
		return err
	}
	return pm.downloadSingleStream(ctx, client, url, dstPath, expectedSize, trackGlobal)
}

func (pm *PackManager) downloadParallelRange(ctx context.Context, client *http.Client, url, dstPath string, totalSize int64, trackGlobal bool) error {
	if totalSize <= 0 || totalSize > maxLcpackSize {
		return fmt.Errorf("invalid parallel download size: %d", totalSize)
	}
	f, err := os.OpenFile(dstPath, os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	succeeded := false
	defer func() {
		_ = f.Close()
		if !succeeded {
			_ = os.Remove(dstPath)
		}
	}()
	if err := f.Truncate(totalSize); err != nil {
		return err
	}

	workers := rangeWorkers
	chunkSize := (totalSize + int64(workers) - 1) / int64(workers)
	var wg sync.WaitGroup
	var firstErr error
	var errMu sync.Mutex
	wctx, cancel := context.WithCancel(ctx)
	defer cancel()

	setErr := func(e error) {
		errMu.Lock()
		if firstErr == nil {
			firstErr = e
			cancel()
		}
		errMu.Unlock()
	}

	for i := 0; i < workers; i++ {
		start := int64(i) * chunkSize
		if start >= totalSize {
			break
		}
		end := start + chunkSize - 1
		if end >= totalSize {
			end = totalSize - 1
		}
		wg.Add(1)
		go func(s, e int64) {
			defer wg.Done()
			buf := make([]byte, 128*1024)
			var lastErr error
			for attempt := 0; attempt < 3; attempt++ {
				if wctx.Err() != nil {
					return
				}
				cur := s
				req, rerr := http.NewRequestWithContext(wctx, http.MethodGet, url, nil)
				if rerr != nil {
					lastErr = rerr
					break
				}
				req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", cur, e))
				resp, derr := client.Do(req)
				if derr != nil {
					lastErr = derr
					time.Sleep(time.Duration(attempt+1) * 500 * time.Millisecond)
					continue
				}
				if resp.StatusCode == http.StatusOK {
					_ = resp.Body.Close()
					setErr(errRangeNotSupported)
					return
				}
				if resp.StatusCode != http.StatusPartialContent {
					_ = resp.Body.Close()
					lastErr = fmt.Errorf("HTTP %d on range %d-%d", resp.StatusCode, cur, e)
					time.Sleep(time.Duration(attempt+1) * 500 * time.Millisecond)
					continue
				}
				var readErr error
				for {
					n, nerr := resp.Body.Read(buf)
					if n > 0 {
						if cur+int64(n) > e+1 {
							n = int(e + 1 - cur)
						}
						if _, werr := f.WriteAt(buf[:n], cur); werr != nil {
							readErr = werr
							break
						}
						cur += int64(n)
						if trackGlobal {
							pm.dlBytes.Add(int64(n))
						}
						if cur > e {
							break
						}
					}
					if nerr != nil {
						if nerr != io.EOF {
							readErr = nerr
						}
						break
					}
				}
				_ = resp.Body.Close()
				if readErr == nil && cur > e {
					return
				}
				if readErr != nil {
					lastErr = readErr
				} else {
					lastErr = fmt.Errorf("short range read: got %d want %d", cur-s, e-s+1)
				}
				// Resume from cur on next retry
				s = cur
				time.Sleep(time.Duration(attempt+1) * 500 * time.Millisecond)
			}
			if lastErr != nil {
				setErr(lastErr)
			}
		}(start, end)
	}
	wg.Wait()
	if firstErr != nil {
		return firstErr
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err := f.Sync(); err != nil {
		return err
	}
	succeeded = true
	return nil
}

func (pm *PackManager) downloadSingleStream(ctx context.Context, client *http.Client, url, dstPath string, expectedSize int64, trackGlobal bool) error {
	streamLimit := maxLcpackSize
	if expectedSize > 0 && expectedSize+(1<<20) > streamLimit {
		streamLimit = expectedSize + (1 << 20)
	}

	var existing int64
	if st, err := os.Stat(dstPath); err == nil && st.Size() > 0 {
		if (expectedSize > 0 && st.Size() >= expectedSize) || st.Size() >= streamLimit {
			_ = os.Remove(dstPath)
		} else {
			existing = st.Size()
		}
	}

	var resp *http.Response
	for attempt := 0; attempt < 2; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return err
		}
		if existing > 0 {
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-", existing))
		}
		r, err := client.Do(req)
		if err != nil {
			return err
		}
		if r.StatusCode == http.StatusRequestedRangeNotSatisfiable && existing > 0 {
			_ = r.Body.Close()
			_ = os.Remove(dstPath)
			existing = 0
			continue
		}
		resp = r
		break
	}
	if resp == nil {
		return fmt.Errorf("failed downloading %s", url)
	}
	defer resp.Body.Close()

	flags := os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	writtenTotal := int64(0)
	if resp.StatusCode == http.StatusPartialContent && existing > 0 {
		flags = os.O_CREATE | os.O_WRONLY | os.O_APPEND
		writtenTotal = existing
		if trackGlobal {
			pm.dlBytes.Add(existing)
		}
	} else if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d downloading %s", resp.StatusCode, url)
	} else {
		existing = 0
	}

	f, err := os.OpenFile(dstPath, flags, 0o644)
	if err != nil {
		return err
	}
	limitExceeded := false
	defer func() {
		_ = f.Close()
		if limitExceeded {
			_ = os.Remove(dstPath)
		}
	}()

	remaining := streamLimit - writtenTotal
	if remaining < 0 {
		limitExceeded = true
		return fmt.Errorf("download exceeds max size limit (%d bytes)", streamLimit)
	}
	lr := io.LimitReader(resp.Body, remaining+1)
	buf := make([]byte, 128*1024)
	for {
		n, rerr := lr.Read(buf)
		if n > 0 {
			writtenTotal += int64(n)
			if writtenTotal > streamLimit {
				limitExceeded = true
				return fmt.Errorf("download exceeded max size limit (%d bytes)", streamLimit)
			}
			if _, werr := f.Write(buf[:n]); werr != nil {
				return werr
			}
			if trackGlobal {
				pm.dlBytes.Add(int64(n))
			}
		}
		if rerr != nil {
			if rerr == io.EOF {
				break
			}
			return rerr
		}
	}
	return f.Sync()
}
