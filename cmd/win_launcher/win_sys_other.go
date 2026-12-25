//go:build !windows

package main

import (
	"errors"
	"os"
	"strings"
)

func detectWindowsSystemLocales() (gameLang, consoleLang string) {
	for _, env := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		v := strings.ToLower(strings.TrimSpace(os.Getenv(env)))
		if v == "" || v == "c" || v == "posix" {
			continue
		}
		v = strings.Split(v, ".")[0]
		v = strings.ReplaceAll(v, "_", "-")
		switch {
		case strings.HasPrefix(v, "zh-cn"), strings.HasPrefix(v, "zh-sg"), strings.HasPrefix(v, "zh-hans"):
			return "zh-TW", "zh-CN"
		case strings.HasPrefix(v, "zh"):
			return "zh-TW", "zh-TW"
		case strings.HasPrefix(v, "en"):
			return "en", "en"
		case strings.HasPrefix(v, "ja"):
			return "ja", "ja"
		}
	}
	return "ja", "ja"
}

func detectWebView2Ready() bool {
	return true
}

func openDirInExplorer(dir string) error {
	return errors.New("explorer.exe is only available on Windows")
}
