//go:build windows

package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"
)

const (
	hrOK          = 0x00000000
	hrNoInterface = 0x80004002
	hrPointer     = 0x80004003
)

type comGUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

var (
	// {00000000-0000-0000-C000-000000000046}
	iidIUnknown = comGUID{0x00000000, 0x0000, 0x0000, [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46}}
	// {4E8A3389-C9D8-4BD2-B6B5-124FEE6CC14D}
	iidEnvCompletedHandler = comGUID{0x4E8A3389, 0xC9D8, 0x4BD2, [8]byte{0xB6, 0xB5, 0x12, 0x4F, 0xEE, 0x6C, 0xC1, 0x4D}}
	// {6C4819F3-C9B7-4260-8127-C9F5BDE7F68C}
	iidCtrlCompletedHandler = comGUID{0x6C4819F3, 0xC9B7, 0x4260, [8]byte{0x81, 0x27, 0xC9, 0xF5, 0xBD, 0xE7, 0xF6, 0x8C}}
)

// Exact COM vtable indices per Microsoft WebView2.h:
// IUnknown: 0=QueryInterface, 1=AddRef, 2=Release
const (
	vtblIUnknownAddRef  = 1
	vtblIUnknownRelease = 2

	// ICoreWebView2Environment
	vtblEnvCreateController = 3

	// ICoreWebView2Controller
	vtblCtrlGetIsVisible  = 3
	vtblCtrlPutIsVisible  = 4
	vtblCtrlGetBounds     = 5
	vtblCtrlPutBounds     = 6
	vtblCtrlClose         = 24
	vtblCtrlGetCoreWV2    = 25

	// ICoreWebView2
	vtblWV2GetSettings   = 3
	vtblWV2Navigate      = 5
	vtblWV2ExecuteScript = 29

	// ICoreWebView2Settings
	vtblSettingsPutStatusBar   = 10
	vtblSettingsPutZoomControl = 18
)

type comHandlerVtbl struct {
	QueryInterface uintptr
	AddRef         uintptr
	Release        uintptr
	Invoke         uintptr
}

type comHandlerObj struct {
	vtbl   *comHandlerVtbl
	refCnt int32
	iid    comGUID
	host   *webView2Host
}

type winRect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type webView2Host struct {
	hwnd       uintptr
	targetURL  string
	env        uintptr
	controller uintptr
	webview    uintptr
	closed     atomic.Bool

	envVtbl     *comHandlerVtbl
	ctrlVtbl    *comHandlerVtbl
	envHandler  *comHandlerObj
	ctrlHandler *comHandlerObj
	pinner      runtime.Pinner
	unpinMu     sync.Mutex
	unpinned    bool

	onReady  func()
	onFailed func(error)
}

var (
	comCallbacksOnce sync.Once
	comQICb          uintptr
	comAddRefCb      uintptr
	comReleaseCb     uintptr
	comEnvInvokeCb   uintptr
	comCtrlInvokeCb  uintptr

	retainedHostsMu sync.Mutex
	retainedHosts   = map[*webView2Host]struct{}{}
)

func initCOMHandlerCallbacks() {
	comCallbacksOnce.Do(func() {
		comQICb = syscall.NewCallback(func(this, riid, ppv uintptr) uintptr {
			if ppv == 0 {
				return hrPointer
			}
			obj := (*comHandlerObj)(uintptrToPtr(this))
			if riid != 0 {
				g := *(*comGUID)(uintptrToPtr(riid))
				if g == iidIUnknown || g == obj.iid {
					*(*uintptr)(uintptrToPtr(ppv)) = this
					atomic.AddInt32(&obj.refCnt, 1)
					return hrOK
				}
			}
			*(*uintptr)(uintptrToPtr(ppv)) = 0
			return hrNoInterface
		})
		comAddRefCb = syscall.NewCallback(func(this uintptr) uintptr {
			obj := (*comHandlerObj)(uintptrToPtr(this))
			return uintptr(atomic.AddInt32(&obj.refCnt, 1))
		})
		comReleaseCb = syscall.NewCallback(func(this uintptr) uintptr {
			obj := (*comHandlerObj)(uintptrToPtr(this))
			rem := atomic.AddInt32(&obj.refCnt, -1)
			if rem <= 1 && obj.host != nil && obj.host.closed.Load() {
				obj.host.tryReleasePins()
			}
			return uintptr(rem)
		})
		comEnvInvokeCb = syscall.NewCallback(func(this, res, envPtr uintptr) uintptr {
			obj := (*comHandlerObj)(uintptrToPtr(this))
			obj.host.handleEnvCreated(int32(res), envPtr)
			return hrOK
		})
		comCtrlInvokeCb = syscall.NewCallback(func(this, res, ctrlPtr uintptr) uintptr {
			obj := (*comHandlerObj)(uintptrToPtr(this))
			obj.host.handleControllerCreated(int32(res), ctrlPtr)
			return hrOK
		})
	})
}

func (h *webView2Host) tryReleasePins() {
	h.unpinMu.Lock()
	defer h.unpinMu.Unlock()
	if h.unpinned || !h.closed.Load() {
		return
	}
	envRefs := atomic.LoadInt32(&h.envHandler.refCnt)
	ctrlRefs := atomic.LoadInt32(&h.ctrlHandler.refCnt)
	if envRefs <= 1 && ctrlRefs <= 1 {
		h.pinner.Unpin()
		h.unpinned = true
		retainedHostsMu.Lock()
		delete(retainedHosts, h)
		retainedHostsMu.Unlock()
	}
}

// uintptrToPtr converts a native Win32/COM pointer (or runtime.Pinner-pinned callback object)
// received as uintptr from syscall.NewCallback or COM vtable into unsafe.Pointer.
func uintptrToPtr(p uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&p))
}

func comMethod(obj uintptr, idx uintptr) uintptr {
	vtbl := *(*uintptr)(uintptrToPtr(obj))
	return *(*uintptr)(unsafe.Add(uintptrToPtr(vtbl), idx*unsafe.Sizeof(uintptr(0))))
}

func comAddRef(obj uintptr) {
	if obj != 0 {
		_, _, _ = syscall.SyscallN(comMethod(obj, vtblIUnknownAddRef), obj)
	}
}

func comRelease(obj uintptr) {
	if obj != 0 {
		_, _, _ = syscall.SyscallN(comMethod(obj, vtblIUnknownRelease), obj)
	}
}

func findWebView2DLL() string {
	const wv2GUID = `{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`
	regChecks := []struct {
		root   syscall.Handle
		subkey string
	}{
		{syscall.HKEY_LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\` + wv2GUID},
		{syscall.HKEY_LOCAL_MACHINE, `SOFTWARE\Microsoft\EdgeUpdate\Clients\` + wv2GUID},
		{syscall.HKEY_CURRENT_USER, `SOFTWARE\Microsoft\EdgeUpdate\Clients\` + wv2GUID},
	}
	for _, rc := range regChecks {
		loc := readRegString(rc.root, rc.subkey, "location")
		pv := readRegString(rc.root, rc.subkey, "pv")
		if loc != "" && pv != "" && pv != "0.0.0.0" {
			cands := []string{
				filepath.Join(loc, pv, "EBWebView", "x64", "EmbeddedBrowserWebView.dll"),
				filepath.Join(loc, "EBWebView", "x64", "EmbeddedBrowserWebView.dll"),
			}
			for _, c := range cands {
				if st, err := os.Stat(c); err == nil && !st.IsDir() {
					return c
				}
			}
		}
	}

	// Fallback directory scan across standard Evergreen install roots
	roots := []string{
		`C:\Program Files (x86)`,
		os.Getenv("ProgramFiles(x86)"),
		os.Getenv("ProgramFiles"),
		os.Getenv("LocalAppData"),
	}
	seen := map[string]bool{}
	for _, base := range roots {
		if base == "" || seen[base] {
			continue
		}
		seen[base] = true
		appDir := filepath.Join(base, "Microsoft", "EdgeWebView", "Application")
		entries, err := os.ReadDir(appDir)
		if err != nil {
			continue
		}
		dirs := make([]string, 0, len(entries))
		for _, e := range entries {
			if e.IsDir() {
				dirs = append(dirs, e.Name())
			}
		}
		sort.Sort(sort.Reverse(sort.StringSlice(dirs)))
		for _, ver := range dirs {
			cand := filepath.Join(appDir, ver, "EBWebView", "x64", "EmbeddedBrowserWebView.dll")
			if st, serr := os.Stat(cand); serr == nil && !st.IsDir() {
				return cand
			}
		}
	}
	return ""
}

func newWebView2Host(hwnd uintptr, targetURL string, onReady func(), onFailed func(error)) *webView2Host {
	initCOMHandlerCallbacks()
	h := &webView2Host{
		hwnd:      hwnd,
		targetURL: targetURL,
		onReady:   onReady,
		onFailed:  onFailed,
	}

	h.envVtbl = &comHandlerVtbl{
		QueryInterface: comQICb,
		AddRef:         comAddRefCb,
		Release:        comReleaseCb,
		Invoke:         comEnvInvokeCb,
	}
	h.ctrlVtbl = &comHandlerVtbl{
		QueryInterface: comQICb,
		AddRef:         comAddRefCb,
		Release:        comReleaseCb,
		Invoke:         comCtrlInvokeCb,
	}
	h.envHandler = &comHandlerObj{
		vtbl:   h.envVtbl,
		refCnt: 1,
		iid:    iidEnvCompletedHandler,
		host:   h,
	}
	h.ctrlHandler = &comHandlerObj{
		vtbl:   h.ctrlVtbl,
		refCnt: 1,
		iid:    iidCtrlCompletedHandler,
		host:   h,
	}

	h.pinner.Pin(h.envVtbl)
	h.pinner.Pin(h.ctrlVtbl)
	h.pinner.Pin(h.envHandler)
	h.pinner.Pin(h.ctrlHandler)
	retainedHostsMu.Lock()
	retainedHosts[h] = struct{}{}
	retainedHostsMu.Unlock()
	return h
}

func (h *webView2Host) Start(dllPath, userDataFolder string) error {
	if dllPath == "" {
		return errors.New("EmbeddedBrowserWebView.dll not found")
	}
	if err := os.MkdirAll(userDataFolder, 0o755); err != nil {
		return fmt.Errorf("create webview2 user data dir: %w", err)
	}
	dll := syscall.NewLazyDLL(dllPath)
	proc := dll.NewProc("CreateWebViewEnvironmentWithOptionsInternal")
	if err := proc.Find(); err != nil {
		return fmt.Errorf("lookup CreateWebViewEnvironmentWithOptionsInternal in %s: %w", dllPath, err)
	}
	udfPtr, err := syscall.UTF16PtrFromString(userDataFolder)
	if err != nil {
		return err
	}
	log.Printf("[webview2] Loading %s (userData=%s)", dllPath, userDataFolder)
	hr, _, _ := proc.Call(
		1, // checkRunningInstance = TRUE
		0, // runtimeType = 0 (Evergreen)
		uintptr(unsafe.Pointer(udfPtr)),
		0, // environmentOptions = NULL
		uintptr(unsafe.Pointer(h.envHandler)),
	)
	log.Printf("[webview2] CreateWebViewEnvironmentWithOptionsInternal hr=0x%08x", uint32(hr))
	if int32(hr) < 0 {
		return fmt.Errorf("CreateWebViewEnvironmentWithOptionsInternal failed: hr=0x%08x", uint32(hr))
	}
	return nil
}

func (h *webView2Host) handleEnvCreated(hr int32, envPtr uintptr) {
	log.Printf("[webview2] EnvironmentCompleted hr=0x%08x env=0x%x", uint32(hr), envPtr)
	if h.closed.Load() {
		return
	}
	if hr < 0 || envPtr == 0 {
		if h.onFailed != nil {
			h.onFailed(fmt.Errorf("EnvironmentCompleted failed: hr=0x%08x", uint32(hr)))
		}
		return
	}
	h.env = envPtr
	comAddRef(h.env)
	hr2, _, _ := syscall.SyscallN(
		comMethod(h.env, vtblEnvCreateController),
		h.env,
		h.hwnd,
		uintptr(unsafe.Pointer(h.ctrlHandler)),
	)
	log.Printf("[webview2] CreateCoreWebView2Controller hr=0x%08x", uint32(hr2))
	if int32(hr2) < 0 && h.onFailed != nil {
		h.onFailed(fmt.Errorf("CreateCoreWebView2Controller failed: hr=0x%08x", uint32(hr2)))
	}
}

func (h *webView2Host) handleControllerCreated(hr int32, ctrlPtr uintptr) {
	log.Printf("[webview2] ControllerCompleted hr=0x%08x ctrl=0x%x", uint32(hr), ctrlPtr)
	if h.closed.Load() {
		return
	}
	if hr < 0 || ctrlPtr == 0 {
		if h.onFailed != nil {
			h.onFailed(fmt.Errorf("ControllerCompleted failed: hr=0x%08x", uint32(hr)))
		}
		return
	}
	h.controller = ctrlPtr
	comAddRef(h.controller)

	var wvPtr uintptr
	hrWV, _, _ := syscall.SyscallN(
		comMethod(h.controller, vtblCtrlGetCoreWV2),
		h.controller,
		uintptr(unsafe.Pointer(&wvPtr)),
	)
	log.Printf("[webview2] get_CoreWebView2 hr=0x%08x wv=0x%x", uint32(hrWV), wvPtr)
	if int32(hrWV) < 0 || wvPtr == 0 {
		if h.onFailed != nil {
			h.onFailed(fmt.Errorf("get_CoreWebView2 failed: hr=0x%08x", uint32(hrWV)))
		}
		return
	}
	h.webview = wvPtr

	// Apply clean native app WebView2 settings (hide hover URL status bar & Ctrl+scroll zoom)
	var settingsPtr uintptr
	hrSet, _, _ := syscall.SyscallN(
		comMethod(h.webview, vtblWV2GetSettings),
		h.webview,
		uintptr(unsafe.Pointer(&settingsPtr)),
	)
	if int32(hrSet) >= 0 && settingsPtr != 0 {
		_, _, _ = syscall.SyscallN(comMethod(settingsPtr, vtblSettingsPutStatusBar), settingsPtr, 0)
		_, _, _ = syscall.SyscallN(comMethod(settingsPtr, vtblSettingsPutZoomControl), settingsPtr, 0)
		comRelease(settingsPtr)
	}

	// Size WebView2 to fill current client area and make it visible
	var rc winRect
	_, _, _ = procGetClientRect.Call(h.hwnd, uintptr(unsafe.Pointer(&rc)))
	h.SetBounds(rc)
	h.SetVisible(true)

	// Navigate to local console UI
	urlPtr, err := syscall.UTF16PtrFromString(h.targetURL)
	if err == nil {
		hrNav, _, _ := syscall.SyscallN(
			comMethod(h.webview, vtblWV2Navigate),
			h.webview,
			uintptr(unsafe.Pointer(urlPtr)),
		)
		log.Printf("[webview2] Navigate(%s) hr=0x%08x", h.targetURL, uint32(hrNav))
	}

	if h.onReady != nil {
		h.onReady()
	}
}

func (h *webView2Host) SetBounds(rc winRect) {
	if h == nil || h.controller == 0 || h.closed.Load() {
		return
	}
	if rc.Right <= rc.Left || rc.Bottom <= rc.Top {
		return
	}
	// On Win64 ABI, 16-byte RECT struct is passed by pointer in RDX.
	hr, _, _ := syscall.SyscallN(
		comMethod(h.controller, vtblCtrlPutBounds),
		h.controller,
		uintptr(unsafe.Pointer(&rc)),
	)
	if int32(hr) < 0 {
		log.Printf("[webview2] put_Bounds hr=0x%08x", uint32(hr))
	}
}

func (h *webView2Host) SetVisible(visible bool) {
	if h == nil || h.controller == 0 || h.closed.Load() {
		return
	}
	var v uintptr
	if visible {
		v = 1
	}
	hr, _, _ := syscall.SyscallN(
		comMethod(h.controller, vtblCtrlPutIsVisible),
		h.controller,
		v,
	)
	if int32(hr) < 0 {
		log.Printf("[webview2] put_IsVisible(%v) hr=0x%08x", visible, uint32(hr))
	}
}

func (h *webView2Host) ExecuteScript(script string) {
	if h == nil || h.webview == 0 || h.closed.Load() {
		return
	}
	ptr, err := syscall.UTF16PtrFromString(script)
	if err != nil {
		return
	}
	hr, _, _ := syscall.SyscallN(
		comMethod(h.webview, vtblWV2ExecuteScript),
		h.webview,
		uintptr(unsafe.Pointer(ptr)),
		0, // NULL completion handler allowed by WebView2 spec
	)
	if int32(hr) < 0 {
		log.Printf("[webview2] ExecuteScript hr=0x%08x", uint32(hr))
	}
}

func (h *webView2Host) Close() {
	if h == nil || !h.closed.CompareAndSwap(false, true) {
		return
	}
	if h.controller != 0 {
		_, _, _ = syscall.SyscallN(comMethod(h.controller, vtblCtrlClose), h.controller)
	}
	if h.webview != 0 {
		comRelease(h.webview)
		h.webview = 0
	}
	if h.controller != 0 {
		comRelease(h.controller)
		h.controller = 0
	}
	if h.env != 0 {
		comRelease(h.env)
		h.env = 0
	}
	// Only unpin once COM has released all external references to envHandler/ctrlHandler.
	// Otherwise retainedHosts keeps h alive until comReleaseCb drops refCnt <= 1.
	h.tryReleasePins()
}
