package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	offlinecore "legeclox_offline/offline_core"
)

func detectCoreDataSource(exeDir string) string {
	// 1. Prefer portable sibling core_data.zip when running standalone
	if _, err := os.Stat(filepath.Join(exeDir, "core_data.zip")); err == nil {
		return filepath.Join(exeDir, "core_data.zip")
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
			return c
		}
	}
	return exeDir
}

func detectArchiveDir(exeDir string) string {
	cands := []string{
		os.Getenv("LEGECLO_ARCHIVE"),
		exeDir,
		filepath.Dir(exeDir),
		filepath.Dir(filepath.Dir(exeDir)),
		`$LEGECLO_ARCHIVE_DIR`,
	}
	for _, c := range cands {
		if c == "" {
			continue
		}
		if fi, err := os.Stat(filepath.Join(c, "pc_jp", "legeclox_cl", "legeclox_cl_Data", "resource", "characters")); err == nil && fi.IsDir() {
			return c
		}
		if fi, err := os.Stat(filepath.Join(c, "legeclox_cl_Data", "resource", "characters")); err == nil && fi.IsDir() {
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

	if *baseDir == "" {
		*baseDir = detectCoreDataSource(exeDir)
	}
	if *archiveDir == "" {
		*archiveDir = detectArchiveDir(exeDir)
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

	gs, err := offlinecore.NewGameState(offlinecore.Options{
		Platform:       "winr",
		Port:           *port,
		CoreDataSource: *baseDir,
		AssetsRoot:     *assetsRoot,
		ArchiveDir:     *archiveDir,
		SaveDir:        *saveDir,
		GameExe:        *gameExe,
	})
	if err != nil {
		log.Fatalf("init state failed: %v", err)
	}
	defer gs.Close()

	addr := fmt.Sprintf("127.0.0.1:%d", *port)
	log.Printf("[LegecloOffline v6.0.0] listening on http://%s/ui (plat=%s lang=%s mode=%s core=%s assets=%s archive=%s)",
		addr, gs.Platform, gs.Cfg.Language, gs.Cfg.SaveMode, gs.BaseDir, gs.AssetsRoot, gs.ArchiveDir)
	if !*noBrowser && runtime.GOOS == "windows" {
		_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", fmt.Sprintf("http://%s/ui", addr)).Start()
	}
	if err := http.ListenAndServe(addr, gs.NewHandler()); err != nil {
		log.Fatalf("server error: %v", err)
	}
}
