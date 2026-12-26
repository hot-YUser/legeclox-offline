//go:build windows

package main

import (
	"fmt"
	"net/http"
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

// acquireSingleInstance creates a per-gameRoot Named Mutex.
// If an instance is already running for gameRoot, it wakes the existing launcher
// via POST /console/api/focus (retrying up to 2s) and returns alreadyRunning=true.
func acquireSingleInstance(gameRoot, offlineDir string, defaultPort int) (release func(), alreadyRunning bool) {
	name := singleInstanceMutexName(gameRoot)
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
		client := &http.Client{Timeout: 450 * time.Millisecond}
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			port := resolveRunningInstancePort(gameRoot, offlineDir, defaultPort)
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
