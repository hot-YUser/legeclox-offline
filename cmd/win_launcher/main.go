package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	offlinecore "legeclox_offline/offline_core"
)

func detectCoreDataSource(exeDir string) (string, bool) {
	// 1. Prefer portable sibling core_data.zip when running standalone
	zp := filepath.Join(exeDir, "core_data.zip")
	if _, err := os.Stat(zp); err == nil {
		return zp, true
	}
	// 2. Fallback to dev/repo directory containing generated/master/master_meta.json
	cands := []string{
		exeDir,
		filepath.Dir(exeDir),
		filepath.Dir(filepath.Dir(exeDir)),
		os.Getenv("LEGECLO_DATA"),
		`$LEGECLO_OFFLINE_DIR`,
	}
	for _, c := range cands {
		if c == "" {
			continue
		}
		if _, err := os.Stat(filepath.Join(c, "generated", "master", "master_meta.json")); err == nil {
			return c, false
		}
	}
	return exeDir, false
}

func hasLegacyJPBase(dir string) bool {
	if fi, err := os.Stat(filepath.Join(dir, "pc_jp", "legeclox_cl", "legeclox_cl_Data", "resource", "characters")); err == nil && fi.IsDir() {
		return true
	}
	if fi, err := os.Stat(filepath.Join(dir, "legeclox_cl_Data", "resource", "characters")); err == nil && fi.IsDir() {
		return true
	}
	return false
}

func hasArchiveOverlayOrBanners(dir string) bool {
	for _, p := range []string{
		filepath.Join(dir, "tw_overlay", "ui", "gacha", "banner", "gch_sp99999.png"),
		filepath.Join(dir, "en_overlay", "ui", "gacha", "banner", "gch_sp99999.png"),
		filepath.Join(dir, "tw_overlay"),
		filepath.Join(dir, "en_overlay"),
	} {
		if _, err := os.Stat(p); err == nil {
			return true
		}
	}
	return false
}

func detectArchiveDir(exeDir string, isPortable bool) string {
	if env := os.Getenv("LEGECLO_ARCHIVE"); env != "" && hasLegacyJPBase(env) {
		return env
	}
	if isPortable {
		// In portable standalone mode, never silently mount hardcoded $LEGECLO_ARCHIVE_DIR
		// or bare raw pc_jp directories lacking overlays / exclusive gacha banners.
		cands := []string{
			exeDir,
			filepath.Dir(exeDir),
			filepath.Dir(filepath.Dir(exeDir)),
		}
		for _, c := range cands {
			if c != "" && hasLegacyJPBase(c) && hasArchiveOverlayOrBanners(c) {
				return c
			}
		}
		return ""
	}
	cands := []string{
		exeDir,
		filepath.Dir(exeDir),
		filepath.Dir(filepath.Dir(exeDir)),
		`$LEGECLO_ARCHIVE_DIR`,
	}
	for _, c := range cands {
		if c != "" && hasLegacyJPBase(c) {
			return c
		}
	}
	return ""
}

func main() {
	exePath, _ := os.Executable()
	exeDir := filepath.Dir(exePath)

	port := flag.Int("port", 18590, "Local HTTP server port")
	baseDir := flag.String("data", "", "Offline core data root (dir or core_data.zip)")
	assetsRoot := flag.String("assets", "", "Unified writable assets directory (for .lcpack unpack)")
	archiveDir := flag.String("archive", "", "Optional read-only legacy archive directory")
	saveDir := flag.String("save", "", "Writable save directory")
	gameExe := flag.String("game", "", "Path to legeclox_cl.exe")
	noBrowser := flag.Bool("no-browser", false, "Do not auto-open console browser")
	flag.Parse()

	isPortable := false
	if *baseDir == "" {
		*baseDir, isPortable = detectCoreDataSource(exeDir)
	} else if st, err := os.Stat(*baseDir); err == nil && !st.IsDir() {
		isPortable = true
	}
	if *archiveDir == "" {
		*archiveDir = detectArchiveDir(exeDir, isPortable)
	}
	if *assetsRoot == "" {
		*assetsRoot = filepath.Join(exeDir, "assets")
	}
	if *saveDir == "" {
		*saveDir = filepath.Join(exeDir, "save_data")
	}
	if *gameExe == "" {
		cand := filepath.Join(exeDir, "legeclox_cl.exe")
		if _, err := os.Stat(cand); err == nil {
			*gameExe = cand
		}
	}

	clientResDir := filepath.Join(exeDir, "legeclox_cl_Data", "resource")
	if *gameExe != "" {
		clientResDir = filepath.Join(filepath.Dir(*gameExe), "legeclox_cl_Data", "resource")
	}

	sysGameLang, sysConsoleLang := detectWindowsSystemLocales()
	wv2Ready := detectWebView2Ready()

	var srv *http.Server
	gs, err := offlinecore.NewGameState(offlinecore.Options{
		Platform:          "winr",
		Port:              *port,
		CoreDataSource:    *baseDir,
		AssetsRoot:        *assetsRoot,
		ArchiveDir:        *archiveDir,
		SaveDir:           *saveDir,
		LocalResDir:       clientResDir,
		ClientResourceDir: clientResDir,
		GameExe:           *gameExe,
		SysGameLang:       sysGameLang,
		SysConsoleLang:    sysConsoleLang,
		WebView2Ready:     &wv2Ready,
		OnOpenDir:         openDirInExplorer,
		OnShutdown: func() {
			if srv != nil {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				_ = srv.Shutdown(ctx)
			}
		},
	})
	if err != nil {
		log.Fatalf("init state failed: %v", err)
	}
	defer gs.Close()

	addr := fmt.Sprintf("127.0.0.1:%d", *port)
	srv = &http.Server{
		Addr:              addr,
		Handler:           gs.NewHandler(),
		ReadHeaderTimeout: 15 * time.Second,
	}

	log.Printf("[LegecloOffline v6.0.0] listening on http://%s/ui (plat=%s lang=%s sys=%s/%s wv2=%v mode=%s core=%s assets=%s archive=%s)",
		addr, gs.Platform, gs.Cfg.Language, sysGameLang, sysConsoleLang, wv2Ready, gs.Cfg.SaveMode, gs.BaseDir, gs.AssetsRoot, gs.ArchiveDir)
	if !*noBrowser && runtime.GOOS == "windows" {
		_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", fmt.Sprintf("http://%s/ui", addr)).Start()
	}
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("server error: %v", err)
	}
}
