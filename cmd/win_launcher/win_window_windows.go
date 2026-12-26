//go:build windows

package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	offlinecore "legeclox_offline/offline_core"
)

const (
	wsOverlappedWindow = 0x00CF0000
	csHRedraw          = 0x0002
	csVRedraw          = 0x0001
	idcArrow           = 32512
	imageIcon          = 1
	lrDefaultColor     = 0x0000
	smCxIcon           = 11
	smCyIcon           = 12
	smCxSmIcon         = 49
	smCySmIcon         = 50
	spiGetWorkArea     = 0x0030
	swHide             = 0
	swShow             = 5
	swRestore          = 9
	sizeMinimized      = 1
	gwOwner            = 4

	wmDestroy       = 0x0002
	wmSize          = 0x0005
	wmClose         = 0x0010
	wmGetMinMaxInfo = 0x0024
	wmSetIcon       = 0x0080
	iconSmall       = 0
	iconBig         = 1

	wmApp              = 0x8000
	wmAppHide          = wmApp + 1
	wmAppShow          = wmApp + 2
	wmAppWake          = wmApp + 3
	wmAppQuit          = wmApp + 4
	wmAppWebViewFailed = wmApp + 5

	swpNoSize     = 0x0001
	swpNoMove     = 0x0002
	swpShowWindow = 0x0040

	coinitApartmentThreaded = 0x2
	dwmwaUseImmersiveDark   = 20
	dwmwaUseImmersiveDark19 = 19

	defaultLogicalWidth  = 980
	defaultLogicalHeight = 740
	minLogicalWidth      = 680
	minLogicalHeight     = 560
)

var (
	modUser32   = syscall.NewLazyDLL("user32.dll")
	modGdi32    = syscall.NewLazyDLL("gdi32.dll")
	modKernel32 = syscall.NewLazyDLL("kernel32.dll")
	modOle32    = syscall.NewLazyDLL("ole32.dll")
	modDwmAPI   = syscall.NewLazyDLL("dwmapi.dll")

	procGetModuleHandleW             = modKernel32.NewProc("GetModuleHandleW")
	procCoInitializeEx               = modOle32.NewProc("CoInitializeEx")
	procCoUninitialize               = modOle32.NewProc("CoUninitialize")
	procDwmSetWindowAttribute        = modDwmAPI.NewProc("DwmSetWindowAttribute")
	procCreateSolidBrush             = modGdi32.NewProc("CreateSolidBrush")
	procDeleteObject                 = modGdi32.NewProc("DeleteObject")
	procSetProcessDpiAwarenessCtx    = modUser32.NewProc("SetProcessDpiAwarenessContext")
	procSetProcessDPIAware           = modUser32.NewProc("SetProcessDPIAware")
	procGetDpiForSystem              = modUser32.NewProc("GetDpiForSystem")
	procGetDpiForWindow              = modUser32.NewProc("GetDpiForWindow")
	procRegisterClassExW             = modUser32.NewProc("RegisterClassExW")
	procCreateWindowExW              = modUser32.NewProc("CreateWindowExW")
	procDefWindowProcW               = modUser32.NewProc("DefWindowProcW")
	procDestroyWindow                = modUser32.NewProc("DestroyWindow")
	procPostQuitMessage              = modUser32.NewProc("PostQuitMessage")
	procPostMessageW                 = modUser32.NewProc("PostMessageW")
	procSendMessageW                 = modUser32.NewProc("SendMessageW")
	procGetMessageW                  = modUser32.NewProc("GetMessageW")
	procTranslateMessage             = modUser32.NewProc("TranslateMessage")
	procDispatchMessageW             = modUser32.NewProc("DispatchMessageW")
	procShowWindow                   = modUser32.NewProc("ShowWindow")
	procUpdateWindow                 = modUser32.NewProc("UpdateWindow")
	procSetForegroundWindow          = modUser32.NewProc("SetForegroundWindow")
	procBringWindowToTop             = modUser32.NewProc("BringWindowToTop")
	procSetWindowPos                 = modUser32.NewProc("SetWindowPos")
	procGetClientRect                = modUser32.NewProc("GetClientRect")
	procSystemParametersInfoW        = modUser32.NewProc("SystemParametersInfoW")
	procLoadCursorW                  = modUser32.NewProc("LoadCursorW")
	procLoadIconW                    = modUser32.NewProc("LoadIconW")
	procLoadImageW                   = modUser32.NewProc("LoadImageW")
	procGetSystemMetrics             = modUser32.NewProc("GetSystemMetrics")
	procEnumWindows                  = modUser32.NewProc("EnumWindows")
	procGetWindowThreadProcessId     = modUser32.NewProc("GetWindowThreadProcessId")
	procIsWindowVisible              = modUser32.NewProc("IsWindowVisible")
	procGetWindow                    = modUser32.NewProc("GetWindow")
)

type winPoint struct {
	X int32
	Y int32
}

type winMinMaxInfo struct {
	PtReserved     winPoint
	PtMaxSize      winPoint
	PtMaxPosition  winPoint
	PtMinTrackSize winPoint
	PtMaxTrackSize winPoint
}

type winWndClassExW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type winMSG struct {
	HWnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      winPoint
}

type launcherUI struct {
	hwnd         atomic.Uintptr
	fallbackMode atomic.Bool
	quitReq      atomic.Bool
	quitCh       chan struct{}
	quitOnce     sync.Once

	gs   *offlinecore.GameState
	url  string
	wv   *webView2Host
	dpi  int32
}

var (
	activeUIMu sync.RWMutex
	activeUI   *launcherUI
)

func newLauncherUI() *launcherUI {
	return &launcherUI{
		quitCh: make(chan struct{}),
		dpi:    96,
	}
}

func (u *launcherUI) Focus() {
	if u.fallbackMode.Load() {
		if u.url != "" {
			openFallbackBrowser(u.url)
		}
		return
	}
	if h := u.hwnd.Load(); h != 0 {
		_, _, _ = procPostMessageW.Call(h, wmAppShow, 0, 0)
	}
}

func (u *launcherUI) HideForGame() {
	if u.fallbackMode.Load() {
		return
	}
	if h := u.hwnd.Load(); h != 0 {
		_, _, _ = procPostMessageW.Call(h, wmAppHide, 0, 0)
	}
}

func (u *launcherUI) ShowAndWake() {
	if u.fallbackMode.Load() {
		return
	}
	if h := u.hwnd.Load(); h != 0 {
		_, _, _ = procPostMessageW.Call(h, wmAppWake, 0, 0)
	}
}

func (u *launcherUI) RequestQuit() {
	u.quitReq.Store(true)
	u.quitOnce.Do(func() { close(u.quitCh) })
	if h := u.hwnd.Load(); h != 0 {
		_, _, _ = procPostMessageW.Call(h, wmAppQuit, 0, 0)
	}
}

func setProcessDpiAwarenessPerMonitorV2() {
	// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = (DPI_AWARENESS_CONTEXT)-4
	if procSetProcessDpiAwarenessCtx.Find() == nil {
		r, _, _ := procSetProcessDpiAwarenessCtx.Call(^uintptr(3))
		if r != 0 {
			return
		}
	}
	if procSetProcessDPIAware.Find() == nil {
		_, _, _ = procSetProcessDPIAware.Call()
	}
}

func currentSystemDPI() int32 {
	if procGetDpiForSystem.Find() == nil {
		if r, _, _ := procGetDpiForSystem.Call(); r >= 96 {
			return int32(r)
		}
	}
	return 96
}

func (u *launcherUI) scaleDPI(px int32) int32 {
	d := u.dpi
	if h := u.hwnd.Load(); h != 0 && procGetDpiForWindow.Find() == nil {
		if r, _, _ := procGetDpiForWindow.Call(h); r >= 96 {
			d = int32(r)
		}
	}
	if d <= 0 {
		d = 96
	}
	return (px*d + 48) / 96
}

func bringWindowToFront(hwnd uintptr) {
	_, _, _ = procShowWindow.Call(hwnd, swShow)
	_, _, _ = procShowWindow.Call(hwnd, swRestore)
	_, _, _ = procSetWindowPos.Call(hwnd, ^uintptr(0), 0, 0, 0, 0, swpNoMove|swpNoSize|swpShowWindow)
	_, _, _ = procSetWindowPos.Call(hwnd, ^uintptr(1), 0, 0, 0, 0, swpNoMove|swpNoSize|swpShowWindow)
	_, _, _ = procBringWindowToTop.Call(hwnd)
	_, _, _ = procSetForegroundWindow.Call(hwnd)
}

func launcherWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	activeUIMu.RLock()
	u := activeUI
	activeUIMu.RUnlock()
	if u == nil {
		r, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
		return r
	}

	switch uint32(msg) {
	case wmSize:
		if wParam != sizeMinimized && u.wv != nil {
			var rc winRect
			_, _, _ = procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
			u.wv.SetBounds(rc)
		}
		return 0

	case wmGetMinMaxInfo:
		if lParam != 0 {
			mmi := (*winMinMaxInfo)(uintptrToPtr(lParam))
			mmi.PtMinTrackSize.X = u.scaleDPI(minLogicalWidth)
			mmi.PtMinTrackSize.Y = u.scaleDPI(minLogicalHeight)
		}
		return 0

	case wmAppHide:
		if u.gs != nil && !u.gs.IsGameRunning() {
			log.Printf("[win_launcher] WM_APP_HIDE ignored (game no longer running)")
			return 0
		}
		log.Printf("[win_launcher] WM_APP_HIDE (game started)")
		if u.wv != nil {
			u.wv.SetVisible(false)
		}
		_, _, _ = procShowWindow.Call(hwnd, swHide)
		return 0

	case wmAppShow:
		log.Printf("[win_launcher] WM_APP_SHOW (focus requested)")
		bringWindowToFront(hwnd)
		if u.wv != nil {
			u.wv.SetVisible(true)
			u.wv.ExecuteScript("window.__legecloOnLauncherWake && window.__legecloOnLauncherWake()")
		}
		return 0

	case wmAppWake:
		if u.gs != nil && u.gs.IsGameRunning() {
			log.Printf("[win_launcher] WM_APP_WAKE ignored (game currently running)")
			return 0
		}
		log.Printf("[win_launcher] WM_APP_WAKE (game exited)")
		bringWindowToFront(hwnd)
		if u.wv != nil {
			u.wv.SetVisible(true)
			u.wv.ExecuteScript("window.__legecloOnLauncherWake && window.__legecloOnLauncherWake()")
		}
		return 0

	case wmAppWebViewFailed:
		log.Printf("[win_launcher] WebView2 async init failed; switching to fallback browser")
		u.fallbackMode.Store(true)
		if u.gs != nil {
			u.gs.SetEmbeddedWebView(false)
		}
		if u.wv != nil {
			u.wv.Close()
		}
		_, _, _ = procDestroyWindow.Call(hwnd)
		return 0

	case wmAppQuit:
		log.Printf("[win_launcher] WM_APP_QUIT (shutdown requested)")
		if u.wv != nil {
			u.wv.Close()
		}
		_, _, _ = procDestroyWindow.Call(hwnd)
		return 0

	case wmClose:
		if u.gs != nil && u.gs.IsGameRunning() {
			log.Printf("[win_launcher] WM_CLOSE while game running -> hiding launcher only")
			if u.wv != nil {
				u.wv.SetVisible(false)
			}
			_, _, _ = procShowWindow.Call(hwnd, swHide)
			return 0
		}
		log.Printf("[win_launcher] WM_CLOSE while idle -> full exit")
		if u.wv != nil {
			u.wv.Close()
		}
		_, _, _ = procDestroyWindow.Call(hwnd)
		return 0

	case wmDestroy:
		u.hwnd.Store(0)
		_, _, _ = procPostQuitMessage.Call(0)
		return 0
	}

	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return r
}

func (u *launcherUI) Run(url string, gs *offlinecore.GameState, userDataDir string, noBrowser bool) {
	u.gs = gs
	u.url = url

	if noBrowser {
		<-u.quitCh
		return
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	setProcessDpiAwarenessPerMonitorV2()
	u.dpi = currentSystemDPI()

	hrCom, _, _ := procCoInitializeEx.Call(0, coinitApartmentThreaded)
	if int32(hrCom) >= 0 {
		defer procCoUninitialize.Call()
	}

	dllPath := findWebView2DLL()
	if dllPath == "" {
		log.Printf("[win_launcher] WebView2 Runtime not found; launching fallback browser")
		u.fallbackMode.Store(true)
		gs.SetEmbeddedWebView(false)
		if !u.quitReq.Load() {
			openFallbackBrowser(url)
		}
		<-u.quitCh
		return
	}

	hInst, _, _ := procGetModuleHandleW.Call(0)
	cxBig, _, _ := procGetSystemMetrics.Call(smCxIcon)
	cyBig, _, _ := procGetSystemMetrics.Call(smCyIcon)
	cxSm, _, _ := procGetSystemMetrics.Call(smCxSmIcon)
	cySm, _, _ := procGetSystemMetrics.Call(smCySmIcon)

	hIconBig, _, _ := procLoadImageW.Call(hInst, 1, imageIcon, cxBig, cyBig, lrDefaultColor)
	if hIconBig == 0 {
		hIconBig, _, _ = procLoadIconW.Call(hInst, 1)
	}
	hIconSm, _, _ := procLoadImageW.Call(hInst, 1, imageIcon, cxSm, cySm, lrDefaultColor)
	if hIconSm == 0 {
		hIconSm = hIconBig
	}
	hCursor, _, _ := procLoadCursorW.Call(0, idcArrow)

	dark := isWindowsDarkMode()
	var bgBrush uintptr
	if dark {
		bgBrush, _, _ = procCreateSolidBrush.Call(0x00201C1A) // subtle dark slate
	} else {
		bgBrush, _, _ = procCreateSolidBrush.Call(0x00F6F5F2) // soft light neutral
	}
	if bgBrush != 0 {
		defer procDeleteObject.Call(bgBrush)
	}

	className, _ := syscall.UTF16PtrFromString("LegecloOfflineLauncherClass")
	titlePtr, _ := syscall.UTF16PtrFromString("Legend Clover X Offline")

	wc := winWndClassExW{
		CbSize:        uint32(unsafe.Sizeof(winWndClassExW{})),
		Style:         csHRedraw | csVRedraw,
		LpfnWndProc:   syscall.NewCallback(launcherWndProc),
		HInstance:     hInst,
		HIcon:         hIconBig,
		HCursor:       hCursor,
		HbrBackground: bgBrush,
		LpszClassName: className,
		HIconSm:       hIconSm,
	}
	_, _, _ = procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	var work winRect
	_, _, _ = procSystemParametersInfoW.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&work)), 0)
	workW := work.Right - work.Left
	workH := work.Bottom - work.Top
	if workW <= 0 || workH <= 0 {
		work.Left, work.Top, workW, workH = 0, 0, 1280, 800
	}

	winW := u.scaleDPI(defaultLogicalWidth)
	winH := u.scaleDPI(defaultLogicalHeight)
	if maxW := workW - 40; maxW > 400 && winW > maxW {
		winW = maxW
	}
	if maxH := workH - 40; maxH > 320 && winH > maxH {
		winH = maxH
	}
	posX := work.Left + (workW-winW)/2
	posY := work.Top + (workH-winH)/2

	activeUIMu.Lock()
	activeUI = u
	activeUIMu.Unlock()
	defer func() {
		activeUIMu.Lock()
		if activeUI == u {
			activeUI = nil
		}
		activeUIMu.Unlock()
	}()

	if u.quitReq.Load() {
		log.Printf("[win_launcher] Shutdown already requested before CreateWindowExW; exiting")
		return
	}

	hwnd, _, winErr := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(titlePtr)),
		wsOverlappedWindow,
		uintptr(posX),
		uintptr(posY),
		uintptr(winW),
		uintptr(winH),
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		log.Printf("[win_launcher] CreateWindowExW failed (%v); launching fallback browser", winErr)
		u.fallbackMode.Store(true)
		gs.SetEmbeddedWebView(false)
		if !u.quitReq.Load() {
			openFallbackBrowser(url)
		}
		<-u.quitCh
		return
	}
	u.hwnd.Store(hwnd)
	if u.quitReq.Load() {
		log.Printf("[win_launcher] Shutdown requested during CreateWindowExW; posting WM_APP_QUIT")
		_, _, _ = procPostMessageW.Call(hwnd, wmAppQuit, 0, 0)
	}

	if hIconBig != 0 {
		_, _, _ = procSendMessageW.Call(hwnd, wmSetIcon, iconBig, hIconBig)
	}
	if hIconSm != 0 {
		_, _, _ = procSendMessageW.Call(hwnd, wmSetIcon, iconSmall, hIconSm)
	}
	if dark && procDwmSetWindowAttribute.Find() == nil {
		var val int32 = 1
		hrDwm, _, _ := procDwmSetWindowAttribute.Call(hwnd, dwmwaUseImmersiveDark, uintptr(unsafe.Pointer(&val)), 4)
		if int32(hrDwm) < 0 {
			_, _, _ = procDwmSetWindowAttribute.Call(hwnd, dwmwaUseImmersiveDark19, uintptr(unsafe.Pointer(&val)), 4)
		}
	}

	_, _, _ = procShowWindow.Call(hwnd, swShow)
	_, _, _ = procUpdateWindow.Call(hwnd)

	u.wv = newWebView2Host(
		hwnd,
		url,
		func() {
			gs.SetEmbeddedWebView(true)
			log.Printf("[win_launcher] Native WebView2 window ready (hwnd=0x%x url=%s)", hwnd, url)
		},
		func(err error) {
			log.Printf("[win_launcher] WebView2 error: %v", err)
			if cur := u.hwnd.Load(); cur != 0 {
				_, _, _ = procPostMessageW.Call(cur, wmAppWebViewFailed, 0, 0)
			}
		},
	)
	if err := u.wv.Start(dllPath, userDataDir); err != nil {
		log.Printf("[win_launcher] WebView2 Start failed (%v); switching to fallback browser", err)
		u.wv.Close()
		u.wv = nil
		u.fallbackMode.Store(true)
		gs.SetEmbeddedWebView(false)
		_, _, _ = procDestroyWindow.Call(hwnd)
		openFallbackBrowser(url)
		<-u.quitCh
		return
	}

	var msg winMSG
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}

	if u.wv != nil {
		u.wv.Close()
		u.wv = nil
	}

	if u.fallbackMode.Load() && !u.quitReq.Load() {
		openFallbackBrowser(url)
		<-u.quitCh
	}
}

type focusWindowSearch struct {
	targetPID uint32
	foundHwnd uintptr
}

var (
	focusEnumOnce sync.Once
	focusEnumCb   uintptr
)

func getFocusEnumCallback() uintptr {
	focusEnumOnce.Do(func() {
		focusEnumCb = syscall.NewCallback(func(hwnd, lParam uintptr) uintptr {
			st := (*focusWindowSearch)(uintptrToPtr(lParam))
			var wpid uint32
			_, _, _ = procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&wpid)))
			if wpid != st.targetPID {
				return 1
			}
			vis, _, _ := procIsWindowVisible.Call(hwnd)
			if vis == 0 {
				return 1
			}
			owner, _, _ := procGetWindow.Call(hwnd, gwOwner)
			if owner != 0 {
				return 1
			}
			st.foundHwnd = hwnd
			return 0 // stop enumeration
		})
	})
	return focusEnumCb
}

func openFallbackBrowser(url string) {
	cands := []string{
		`C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`,
		`C:\Program Files\Microsoft\Edge\Application\msedge.exe`,
	}
	if pf86 := os.Getenv("ProgramFiles(x86)"); pf86 != "" {
		cands = append(cands, filepath.Join(pf86, "Microsoft", "Edge", "Application", "msedge.exe"))
	}
	if pf := os.Getenv("ProgramFiles"); pf != "" {
		cands = append(cands, filepath.Join(pf, "Microsoft", "Edge", "Application", "msedge.exe"))
	}
	if p, err := exec.LookPath("msedge.exe"); err == nil && p != "" {
		cands = append(cands, p)
	}
	for _, edge := range cands {
		if st, err := os.Stat(edge); err == nil && !st.IsDir() {
			log.Printf("[win_launcher] Fallback launching Edge app window: %s --app=%s", edge, url)
			if err := exec.Command(edge, "--app="+url, fmt.Sprintf("--window-size=%d,%d", defaultLogicalWidth, defaultLogicalHeight)).Start(); err == nil {
				return
			}
		}
	}
	log.Printf("[win_launcher] Fallback launching default browser: %s", url)
	_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}

func focusProcessWindow(pid int) bool {
	if pid <= 0 {
		return false
	}
	search := &focusWindowSearch{targetPID: uint32(pid)}
	var pin runtime.Pinner
	pin.Pin(search)
	_, _, _ = procEnumWindows.Call(getFocusEnumCallback(), uintptr(unsafe.Pointer(search)))
	pin.Unpin()
	runtime.KeepAlive(search)
	if search.foundHwnd == 0 {
		return false
	}
	_, _, _ = procShowWindow.Call(search.foundHwnd, swRestore)
	_, _, _ = procSetForegroundWindow.Call(search.foundHwnd)
	return true
}
