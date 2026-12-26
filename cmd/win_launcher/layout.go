package main

import (
	"bufio"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func fileExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir()
}

func dirExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

func isFilesystemRoot(p string) bool {
	clean := filepath.Clean(p)
	return clean == filepath.Dir(clean)
}

// resolveLayoutDirs detects whether LegecloOffline.exe lives inside the
// <gameRoot>/offline/ subdirectory layout or the legacy flat <gameRoot>/ layout.
func resolveLayoutDirs(exePath string) (gameRoot, offlineDir string) {
	exeDir := filepath.Clean(filepath.Dir(exePath))
	if strings.EqualFold(filepath.Base(exeDir), "offline") && !fileExists(filepath.Join(exeDir, "legeclox_cl.exe")) {
		parent := filepath.Clean(filepath.Dir(exeDir))
		if parent != exeDir {
			hasGameMarker := fileExists(filepath.Join(parent, "legeclox_cl.exe")) ||
				dirExists(filepath.Join(parent, "legeclox_cl_Data")) ||
				fileExists(filepath.Join(parent, "version.dll"))
			if hasGameMarker || (dirExists(parent) && !isFilesystemRoot(parent)) {
				return parent, exeDir
			}
		}
	}
	return exeDir, exeDir
}

func singleInstanceMutexName(gameRoot string) string {
	norm := strings.ToLower(filepath.Clean(gameRoot))
	sum := sha256.Sum256([]byte(norm))
	return fmt.Sprintf("Local\\LegecloOffline_%x", sum[:8])
}

func parsePortFromIni(iniPath string) (int, bool) {
	f, err := os.Open(iniPath)
	if err != nil {
		return 0, false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(strings.ToLower(line), "port=") {
			val := strings.TrimSpace(line[5:])
			if p, err := strconv.Atoi(val); err == nil && p > 0 && p <= 65535 {
				return p, true
			}
		}
	}
	return 0, false
}

// resolveRunningInstancePort reads the active port from offlineDir/legeclo_offline.ini,
// falling back to gameRoot/legeclo_offline.ini and then fallback (default 18590).
func resolveRunningInstancePort(gameRoot, offlineDir string, fallback int) int {
	if fallback <= 0 || fallback > 65535 {
		fallback = 18590
	}
	cands := make([]string, 0, 2)
	if offlineDir != "" {
		cands = append(cands, filepath.Join(offlineDir, "legeclo_offline.ini"))
	}
	if gameRoot != "" && filepath.Clean(gameRoot) != filepath.Clean(offlineDir) {
		cands = append(cands, filepath.Join(gameRoot, "legeclo_offline.ini"))
	}
	for _, iniPath := range cands {
		if p, ok := parsePortFromIni(iniPath); ok {
			return p
		}
	}
	return fallback
}
