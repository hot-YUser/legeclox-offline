package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveLayoutDirs(t *testing.T) {
	t.Run("offline subdir with game exe marker", func(t *testing.T) {
		root := t.TempDir()
		offDir := filepath.Join(root, "offline")
		if err := os.MkdirAll(offDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "legeclox_cl.exe"), []byte("exe"), 0o644); err != nil {
			t.Fatal(err)
		}
		gotRoot, gotOff := resolveLayoutDirs(filepath.Join(offDir, "LegecloOffline.exe"))
		if gotRoot != root || gotOff != offDir {
			t.Fatalf("got (%q, %q), want (%q, %q)", gotRoot, gotOff, root, offDir)
		}
	})

	t.Run("mixed case Offline subdir with Data dir marker", func(t *testing.T) {
		root := t.TempDir()
		offDir := filepath.Join(root, "Offline")
		if err := os.MkdirAll(offDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(root, "legeclox_cl_Data"), 0o755); err != nil {
			t.Fatal(err)
		}
		gotRoot, gotOff := resolveLayoutDirs(filepath.Join(offDir, "LegecloOffline.exe"))
		if gotRoot != root || gotOff != offDir {
			t.Fatalf("got (%q, %q), want (%q, %q)", gotRoot, gotOff, root, offDir)
		}
	})

	t.Run("uppercase OFFLINE subdir with version.dll marker", func(t *testing.T) {
		root := t.TempDir()
		offDir := filepath.Join(root, "OFFLINE")
		if err := os.MkdirAll(offDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "version.dll"), []byte("dll"), 0o644); err != nil {
			t.Fatal(err)
		}
		gotRoot, gotOff := resolveLayoutDirs(filepath.Join(offDir, "LegecloOffline.exe"))
		if gotRoot != root || gotOff != offDir {
			t.Fatalf("got (%q, %q), want (%q, %q)", gotRoot, gotOff, root, offDir)
		}
	})

	t.Run("standalone offline subdir without game markers", func(t *testing.T) {
		root := t.TempDir()
		offDir := filepath.Join(root, "offline")
		if err := os.MkdirAll(offDir, 0o755); err != nil {
			t.Fatal(err)
		}
		gotRoot, gotOff := resolveLayoutDirs(filepath.Join(offDir, "LegecloOffline.exe"))
		if gotRoot != root || gotOff != offDir {
			t.Fatalf("got (%q, %q), want (%q, %q)", gotRoot, gotOff, root, offDir)
		}
	})

	t.Run("legacy flat layout in game root", func(t *testing.T) {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "legeclox_cl.exe"), []byte("exe"), 0o644); err != nil {
			t.Fatal(err)
		}
		gotRoot, gotOff := resolveLayoutDirs(filepath.Join(root, "LegecloOffline.exe"))
		if gotRoot != root || gotOff != root {
			t.Fatalf("got (%q, %q), want (%q, %q)", gotRoot, gotOff, root, root)
		}
	})

	t.Run("flat install inside folder named offline stays flat", func(t *testing.T) {
		parent := t.TempDir()
		flatOffDir := filepath.Join(parent, "offline")
		if err := os.MkdirAll(flatOffDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(flatOffDir, "legeclox_cl.exe"), []byte("exe"), 0o644); err != nil {
			t.Fatal(err)
		}
		gotRoot, gotOff := resolveLayoutDirs(filepath.Join(flatOffDir, "LegecloOffline.exe"))
		if gotRoot != flatOffDir || gotOff != flatOffDir {
			t.Fatalf("got (%q, %q), want (%q, %q)", gotRoot, gotOff, flatOffDir, flatOffDir)
		}
	})
}

func TestDetectCoreDataSourcePriority(t *testing.T) {
	root := t.TempDir()
	offDir := filepath.Join(root, "offline")
	if err := os.MkdirAll(offDir, 0o755); err != nil {
		t.Fatal(err)
	}
	rootZip := filepath.Join(root, "core_data.zip")
	offZip := filepath.Join(offDir, "core_data.zip")

	// Only gameRoot has core_data.zip -> fallback to gameRoot
	if err := os.WriteFile(rootZip, []byte("zip-root"), 0o644); err != nil {
		t.Fatal(err)
	}
	src, portable := detectCoreDataSource(root, offDir)
	if !portable || src != rootZip {
		t.Fatalf("expected fallback (%q, true), got (%q, %v)", rootZip, src, portable)
	}

	// Both exist -> offlineDir wins
	if err := os.WriteFile(offZip, []byte("zip-off"), 0o644); err != nil {
		t.Fatal(err)
	}
	src, portable = detectCoreDataSource(root, offDir)
	if !portable || src != offZip {
		t.Fatalf("expected offlineDir (%q, true), got (%q, %v)", offZip, src, portable)
	}
}

func TestResolveRunningInstancePortPriority(t *testing.T) {
	root := t.TempDir()
	offDir := filepath.Join(root, "offline")
	if err := os.MkdirAll(offDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Neither exists -> default 18590
	if got := resolveRunningInstancePort(root, offDir, 0); got != 18590 {
		t.Fatalf("default port=%d, want 18590", got)
	}
	if got := resolveRunningInstancePort(root, offDir, 18599); got != 18599 {
		t.Fatalf("fallback port=%d, want 18599", got)
	}

	// Only gameRoot ini exists
	if err := os.WriteFile(filepath.Join(root, "legeclo_offline.ini"), []byte("port=19001\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := resolveRunningInstancePort(root, offDir, 18590); got != 19001 {
		t.Fatalf("root ini port=%d, want 19001", got)
	}

	// Both exist -> offlineDir ini takes priority
	if err := os.WriteFile(filepath.Join(offDir, "legeclo_offline.ini"), []byte("port=19002\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := resolveRunningInstancePort(root, offDir, 18590); got != 19002 {
		t.Fatalf("offline ini port=%d, want 19002", got)
	}
}

func TestSingleInstanceMutexSharedAcrossLayouts(t *testing.T) {
	root := t.TempDir()
	offDir := filepath.Join(root, "offline")
	if err := os.MkdirAll(offDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "legeclox_cl.exe"), []byte("exe"), 0o644); err != nil {
		t.Fatal(err)
	}

	rootFromSubdir, _ := resolveLayoutDirs(filepath.Join(offDir, "LegecloOffline.exe"))
	rootFromFlat, _ := resolveLayoutDirs(filepath.Join(root, "LegecloOffline.exe"))
	m1 := singleInstanceMutexName(rootFromSubdir)
	m2 := singleInstanceMutexName(rootFromFlat)
	if m1 != m2 {
		t.Fatalf("mutex mismatch across layouts: %q vs %q", m1, m2)
	}
	if !strings.HasPrefix(m1, "Local\\LegecloOffline_") || len(m1) != len("Local\\LegecloOffline_")+16 {
		t.Fatalf("unexpected mutex format: %q", m1)
	}
	if m3 := singleInstanceMutexName(strings.ToUpper(root)); m3 != m1 {
		t.Fatalf("mutex not case-insensitive: %q vs %q", m3, m1)
	}
}

func TestSetupLauncherLogWritesToOfflineDir(t *testing.T) {
	root := t.TempDir()
	offDir := filepath.Join(root, "offline")
	saveDir := filepath.Join(root, "save_data")
	if err := os.MkdirAll(offDir, 0o755); err != nil {
		t.Fatal(err)
	}
	f := setupLauncherLog(offDir, saveDir)
	if f == nil {
		t.Fatal("setupLauncherLog returned nil")
	}
	_ = f.Close()

	if !fileExists(filepath.Join(offDir, "legeclo_launcher.log")) {
		t.Fatalf("expected legeclo_launcher.log in %s", offDir)
	}
	if fileExists(filepath.Join(root, "legeclo_launcher.log")) {
		t.Fatalf("unexpected legeclo_launcher.log residue in gameRoot %s", root)
	}
}
