//go:build windows

package main

import (
	"bufio"
	"crypto/sha256"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const errAlreadyExists = syscall.Errno(183)

var (
	modKernel32SI    = syscall.NewLazyDLL("kernel32.dll")
	procCreateMutexW = modKernel32SI.NewProc("CreateMutexW")
)

func singleInstanceMutexName(exeDir string) string {
	norm := strings.ToLower(filepath.Clean(exeDir))
	sum := sha256.Sum256([]byte(norm))
	return fmt.Sprintf("Local\\LegecloOffline_%x", sum[:8])
}

func parsePortFromIni(iniPath string, fallback int) int {
	if fallback <= 0 {
		fallback = 18590
	}
	f, err := os.Open(iniPath)
	if err != nil {
		return fallback
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(strings.ToLower(line), "port=") {
			val := strings.TrimSpace(line[5:])
			if p, err := strconv.Atoi(val); err == nil && p > 0 && p <= 65535 {
				return p
			}
		}
	}
	return fallback
}

// acquireSingleInstance creates a per-directory Named Mutex.
// If an instance is already running for exeDir, it wakes the existing launcher
// via POST /console/api/focus (retrying up to 2s) and returns alreadyRunning=true.
func acquireSingleInstance(exeDir string, defaultPort int) (release func(), alreadyRunning bool) {
	name := singleInstanceMutexName(exeDir)
	namePtr, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return func() {}, false
	}
	h, _, lastErr := procCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(namePtr)))
	if h == 0 {
		return func() {}, false
	}
	if lastErr == errAlreadyExists {
		_ = syscall.CloseHandle(syscall.Handle(h))
		iniPath := filepath.Join(exeDir, "legeclo_offline.ini")
		client := &http.Client{Timeout: 450 * time.Millisecond}
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			port := parsePortFromIni(iniPath, defaultPort)
			url := fmt.Sprintf("http://127.0.0.1:%d/console/api/focus", port)
			resp, reqErr := client.Post(url, "application/json", strings.NewReader("{}"))
			if reqErr == nil {
				_ = resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					return nil, true
				}
			}
			time.Sleep(120 * time.Millisecond)
		}
		return nil, true
	}
	return func() {
		_ = syscall.CloseHandle(syscall.Handle(h))
	}, false
}
