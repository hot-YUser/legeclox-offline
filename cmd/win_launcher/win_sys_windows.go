//go:build windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

func detectWindowsSystemLocales() (gameLang, consoleLang string) {
	loc := queryWindowsLocaleName()
	if loc != "" {
		return mapLocaleTag(loc)
	}
	langID := queryWindowsUILangID()
	if langID != 0 {
		primary := langID & 0x3FF
		sub := (langID >> 10) & 0x3F
		switch primary {
		case 0x04: // LANG_CHINESE
			if sub == 0x02 || sub == 0x04 { // PRC / Singapore -> Simplified console, zh-TW game
				return "zh-TW", "zh-CN"
			}
			return "zh-TW", "zh-TW"
		case 0x09: // LANG_ENGLISH
			return "en", "en"
		case 0x11: // LANG_JAPANESE
			return "ja", "ja"
		}
	}
	return "ja", "ja"
}

func queryWindowsLocaleName() string {
	k32 := syscall.NewLazyDLL("kernel32.dll")
	proc := k32.NewProc("GetUserDefaultLocaleName")
	if err := proc.Find(); err != nil {
		return ""
	}
	var buf [85]uint16 // LOCALE_NAME_MAX_LENGTH = 85
	r1, _, _ := proc.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if r1 == 0 {
		return ""
	}
	return strings.TrimSpace(syscall.UTF16ToString(buf[:]))
}

func queryWindowsUILangID() uint16 {
	k32 := syscall.NewLazyDLL("kernel32.dll")
	proc := k32.NewProc("GetUserDefaultUILanguage")
	if err := proc.Find(); err != nil {
		return 0
	}
	r1, _, _ := proc.Call()
	return uint16(r1)
}

func mapLocaleTag(tag string) (gameLang, consoleLang string) {
	low := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(tag, "_", "-")))
	switch {
	case strings.HasPrefix(low, "zh-cn"), strings.HasPrefix(low, "zh-sg"), strings.HasPrefix(low, "zh-hans"):
		return "zh-TW", "zh-CN"
	case strings.HasPrefix(low, "zh"):
		return "zh-TW", "zh-TW"
	case strings.HasPrefix(low, "en"):
		return "en", "en"
	case strings.HasPrefix(low, "ja"):
		return "ja", "ja"
	default:
		return "ja", "ja"
	}
}

func readRegString(root syscall.Handle, subkey, valueName string) string {
	sk, err := syscall.UTF16PtrFromString(subkey)
	if err != nil {
		return ""
	}
	var h syscall.Handle
	if err := syscall.RegOpenKeyEx(root, sk, 0, syscall.KEY_READ, &h); err != nil {
		return ""
	}
	defer syscall.RegCloseKey(h)

	vn, err := syscall.UTF16PtrFromString(valueName)
	if err != nil {
		return ""
	}
	var typ uint32
	var buf [256]uint16
	n := uint32(len(buf) * 2)
	if err := syscall.RegQueryValueEx(h, vn, nil, &typ, (*byte)(unsafe.Pointer(&buf[0])), &n); err != nil {
		return ""
	}
	if typ != syscall.REG_SZ && typ != syscall.REG_EXPAND_SZ {
		return ""
	}
	return strings.TrimSpace(syscall.UTF16ToString(buf[:]))
}

func detectWebView2Ready() bool {
	const wv2GUID = `{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`
	regChecks := []struct {
		root   syscall.Handle
		subkey string
	}{
		{syscall.HKEY_LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\` + wv2GUID},
		{syscall.HKEY_LOCAL_MACHINE, `SOFTWARE\Microsoft\EdgeUpdate\Clients\` + wv2GUID},
		{syscall.HKEY_CURRENT_USER, `SOFTWARE\Microsoft\EdgeUpdate\Clients\` + wv2GUID},
		{syscall.HKEY_LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\ClientState\` + wv2GUID},
		{syscall.HKEY_LOCAL_MACHINE, `SOFTWARE\Microsoft\EdgeUpdate\ClientState\` + wv2GUID},
		{syscall.HKEY_CURRENT_USER, `SOFTWARE\Microsoft\EdgeUpdate\ClientState\` + wv2GUID},
	}
	for _, rc := range regChecks {
		pv := readRegString(rc.root, rc.subkey, "pv")
		if pv != "" && pv != "0.0.0.0" {
			return true
		}
	}
	if _, err := exec.LookPath("msedgewebview2.exe"); err == nil {
		return true
	}
	for _, base := range []string{
		os.Getenv("ProgramFiles(x86)"),
		os.Getenv("ProgramFiles"),
		os.Getenv("LocalAppData"),
	} {
		if base == "" {
			continue
		}
		appDir := filepath.Join(base, "Microsoft", "EdgeWebView", "Application")
		entries, err := os.ReadDir(appDir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			cand := filepath.Join(appDir, e.Name(), "msedgewebview2.exe")
			if st, serr := os.Stat(cand); serr == nil && !st.IsDir() {
				return true
			}
		}
	}
	return false
}

func readRegDWORD(root syscall.Handle, subkey, valueName string) (uint32, bool) {
	sk, err := syscall.UTF16PtrFromString(subkey)
	if err != nil {
		return 0, false
	}
	var h syscall.Handle
	if err := syscall.RegOpenKeyEx(root, sk, 0, syscall.KEY_READ, &h); err != nil {
		return 0, false
	}
	defer syscall.RegCloseKey(h)

	vn, err := syscall.UTF16PtrFromString(valueName)
	if err != nil {
		return 0, false
	}
	var typ uint32
	var val uint32
	n := uint32(unsafe.Sizeof(val))
	if err := syscall.RegQueryValueEx(h, vn, nil, &typ, (*byte)(unsafe.Pointer(&val)), &n); err != nil {
		return 0, false
	}
	if typ != syscall.REG_DWORD {
		return 0, false
	}
	return val, true
}

func isWindowsDarkMode() bool {
	if v, ok := readRegDWORD(syscall.HKEY_CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, "AppsUseLightTheme"); ok {
		return v == 0
	}
	return false
}

func defaultWebViewUserDataDir(saveDir string) string {
	if localApp := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localApp != "" {
		return filepath.Join(localApp, "LegecloOffline", "WebView2")
	}
	return filepath.Join(saveDir, "webview2_data")
}

func openDirInExplorer(dir string) error {
	return exec.Command("explorer.exe", dir).Start()
}
