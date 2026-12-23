package offlinecore

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (gs *GameState) serveMasterZip(w http.ResponseWriter, r *http.Request) {
	name := filepath.Base(r.URL.Path)
	gs.mu.RLock()
	lang := gs.langKey(gs.Cfg.Language)
	meta := gs.MasterMeta
	gs.mu.RUnlock()

	guid := strings.TrimSuffix(name, ".zip")
	// 1. Check if request matches an active dynamic overlay Master GUID.
	for _, candLang := range []string{lang, "zh-TW", "en"} {
		if candLang == "ja" {
			continue
		}
		effGUID := gs.EffectiveMasterVersionGUID(candLang)
		if strings.EqualFold(effGUID, guid) {
			if _, ovBytes, _, err := gs.GetOrBuildOverlayMasterZip(candLang); err == nil && len(ovBytes) > 0 {
				gs.addLog(r.Method, r.URL.Path+" -> overlay("+candLang+")", 200)
				w.Header().Set("Content-Type", "application/zip")
				http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(ovBytes))
				return
			}
			break
		}
	}

	zipFile := ""
	matchedOfficialLang := ""
	for lKey, m := range meta.Languages {
		if strings.EqualFold(m.GUID, guid) {
			zipFile = m.ZipFile
			matchedOfficialLang = lKey
			break
		}
	}
	if zipFile == "" {
		// Unqualified request (e.g. /master/master_zh_tw.zip): serve active overlay if enabled for current language.
		if lang != "ja" {
			if _, ovBytes, _, err := gs.GetOrBuildOverlayMasterZip(lang); err == nil && len(ovBytes) > 0 {
				gs.addLog(r.Method, r.URL.Path+" -> overlay("+lang+")", 200)
				w.Header().Set("Content-Type", "application/zip")
				http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(ovBytes))
				return
			}
		}
		if m, ok := meta.Languages[lang]; ok {
			zipFile = m.ZipFile
		} else {
			zipFile = "master_ja.zip"
		}
	}
	_ = matchedOfficialLang
	raw, err := gs.CoreFS.ReadFile("master", zipFile)
	if err != nil {
		gs.addLog(r.Method, r.URL.Path, 404)
		http.NotFound(w, r)
		return
	}
	gs.addLog(r.Method, r.URL.Path+" -> "+zipFile, 200)
	w.Header().Set("Content-Type", "application/zip")
	http.ServeContent(w, r, zipFile, time.Time{}, bytes.NewReader(raw))
}

func (gs *GameState) resolveAssetOnDisk(platform, lang, relSlash string) string {
	platKey := "winr"
	if platform == "dgs" || platform == "gps" || platform == "android" {
		platKey = "dgs"
	}
	relFS := filepath.FromSlash(relSlash)

	// 1. Localized overlay (zh-TW / en) — strictly gated by overlay_manifest so MD5s always match fileInfo
	if lang != "ja" {
		sub := "tw_overlay"
		langTag := "zh-TW"
		if lang == "en" {
			sub = "en_overlay"
			langTag = "en"
		}
		allowOverlay := true
		if platKey == "dgs" && len(gs.DgsOverlay[lang]) > 0 {
			allowOverlay = gs.DgsOverlay[lang][relSlash]
		} else if platKey == "winr" && len(gs.Overlay.Winr[lang]) > 0 {
			_, allowOverlay = gs.Overlay.Winr[lang][relSlash]
		}
		if allowOverlay {
			// 1a. Unified common localized scenarios (adv/scenario/*.evsc.bytes)
			if strings.HasPrefix(relSlash, "adv/scenario/") && gs.AssetsRoot != "" {
				cand := filepath.Join(gs.AssetsRoot, "common", "scenario_"+strings.ToLower(strings.ReplaceAll(langTag, "-", "_")), filepath.Base(relFS))
				if isFile(cand) {
					return cand
				}
			}
			// 1b. Unified platform GPU overlay (<AssetsRoot>/<plat>/{tw,en}_overlay)
			if gs.AssetsRoot != "" {
				cand := filepath.Join(gs.AssetsRoot, platKey, sub, relFS)
				if isFile(cand) {
					return cand
				}
			}
			// 1c. Dev / legacy overlays (transplanted generated/{winr,dgs}_overlay ALWAYS precedes raw archive!)
			if platKey == "winr" {
				if dir := gs.CoreFS.DirRoot(); dir != "" {
					cand := filepath.Join(dir, "generated", "winr_overlay", sub, relFS)
					if isFile(cand) {
						return cand
					}
				}
			} else {
				if dir := gs.CoreFS.DirRoot(); dir != "" {
					cand := filepath.Join(dir, "generated", "dgs_overlay", sub, relFS)
					if isFile(cand) {
						return cand
					}
				}
				if gs.ArchiveDir != "" {
					cand := filepath.Join(gs.ArchiveDir, sub, relFS)
					if isFile(cand) {
						return cand
					}
					ext := strings.ToLower(filepath.Ext(relSlash))
					if ext != ".spriteatlas" && ext != ".mat" && ext != ".prefab" {
						if lang == "en" {
							cand = filepath.Join(gs.ArchiveDir, "android_en", "data", relFS)
						} else {
							cand = filepath.Join(gs.ArchiveDir, "android_tw_union", "data", relFS)
						}
						if isFile(cand) {
							return cand
						}
					}
				}
			}
		}
	}

	// 2. Unified .lcpack asset tree: common/ then <plat>/
	if gs.AssetsRoot != "" {
		for _, tier := range []string{"common", platKey} {
			cand := filepath.Join(gs.AssetsRoot, tier, relFS)
			if isFile(cand) {
				return cand
			}
		}
	}

	// 3. Legacy archive / shared directory fallback
	if gs.ArchiveDir != "" {
		if platKey == "winr" {
			for _, cand := range []string{
				filepath.Join(gs.ArchiveDir, "pc_jp", "legeclox_cl", "legeclox_cl_Data", "resource", relFS),
				filepath.Join(gs.ArchiveDir, "legeclox_cl_Data", "resource", relFS),
			} {
				if isFile(cand) {
					return cand
				}
			}
		} else {
			for _, cand := range []string{
				filepath.Join(gs.ArchiveDir, "jp_dgs", relFS),
				filepath.Join(gs.ArchiveDir, "android_jp_dmm", "data", relFS),
				filepath.Join(gs.ArchiveDir, "data", relFS),
			} {
				if isFile(cand) {
					return cand
				}
			}
		}
	}

	// 4. Fallback for TW/EN-exclusive gacha banners when running in ja
	if strings.HasPrefix(relSlash, "ui/gacha/banner/") {
		if gs.AssetsRoot != "" {
			if cand := filepath.Join(gs.AssetsRoot, platKey, "tw_overlay", relFS); isFile(cand) {
				return cand
			}
		}
		if dir := gs.CoreFS.DirRoot(); dir != "" {
			ovDir := "winr_overlay"
			if platKey == "dgs" {
				ovDir = "dgs_overlay"
			}
			if cand := filepath.Join(dir, "generated", ovDir, "tw_overlay", relFS); isFile(cand) {
				return cand
			}
		}
		if platKey == "dgs" && gs.ArchiveDir != "" {
			for _, cand := range []string{
				filepath.Join(gs.ArchiveDir, "tw_overlay", relFS),
				filepath.Join(gs.ArchiveDir, "android_tw_union", "data", relFS),
			} {
				if isFile(cand) {
					return cand
				}
			}
		}
	}
	return ""
}

func (gs *GameState) serveAssets(w http.ResponseWriter, r *http.Request) {
	// URL format: /assets/{platform}/{relPath...}
	trimmed := strings.TrimPrefix(r.URL.Path, "/assets/")
	parts := strings.SplitN(trimmed, "/", 2)
	if len(parts) < 2 {
		http.NotFound(w, r)
		return
	}
	platform := strings.ToLower(parts[0]) // "winr" or "dgs"
	relSlash := strings.TrimPrefix(filepath.ToSlash(filepath.Clean("/"+parts[1])), "/")

	gs.mu.RLock()
	lang := gs.langKey(gs.Cfg.Language)
	suffix := gs.langFileSuffix(lang)
	gs.mu.RUnlock()

	// 1. Serve fused trilingual fileInfo manifest from CoreDataFS
	if relSlash == "fileInfo" || relSlash == "fileInfo.json" {
		platKey := "winr"
		if platform == "dgs" || platform == "gps" || platform == "android" {
			platKey = "dgs"
		}
		fn := "fileInfo_" + platKey + "_" + suffix + ".json"
		if raw, err := gs.CoreFS.ReadFile("asset_union", fn); err == nil {
			gs.addLog(r.Method, r.URL.Path+" -> "+fn, 200)
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			http.ServeContent(w, r, fn, time.Time{}, bytes.NewReader(raw))
			return
		}
	}

	// 2. Resolve from local unified/legacy asset directories
	if full := gs.resolveAssetOnDisk(platform, lang, relSlash); full != "" {
		http.ServeFile(w, r, full)
		return
	}

	// 3. On-demand .lcpack fetch (when enabled and mapped in manifest)
	if gs.Packs != nil && gs.Packs.EnsurePackForAsset(relSlash) {
		if full := gs.resolveAssetOnDisk(platform, lang, relSlash); full != "" {
			http.ServeFile(w, r, full)
			return
		}
	}

	gs.addLog(r.Method, r.URL.Path, 404)
	http.NotFound(w, r)
}

func rewriteOfflineMiscHTML(raw []byte) []byte {
	s := string(raw)
	if !strings.Contains(s, "googleapis.com") && !strings.Contains(s, "misc.legend-clover.net") && !strings.Contains(s, "cloudfront.net") {
		return raw
	}
	s = strings.ReplaceAll(s, "https://ajax.googleapis.com/ajax/libs/jquery/1.12.4/jquery.min.js", "/misc/contents/script/jquery.min.js")
	s = strings.ReplaceAll(s, "http://ajax.googleapis.com/ajax/libs/jquery/1.12.4/jquery.min.js", "/misc/contents/script/jquery.min.js")
	s = strings.ReplaceAll(s, "https://misc.legend-clover.net/", "/misc/")
	s = strings.ReplaceAll(s, "https://d2p2lum6foi5jf.cloudfront.net/", "/misc/")
	s = strings.ReplaceAll(s, "https://d25petdzepvsyd.cloudfront.net/", "/misc/")
	return []byte(s)
}

func miscContentType(rel string) string {
	low := strings.ToLower(rel)
	switch {
	case strings.HasSuffix(low, ".html") || strings.HasSuffix(low, ".htm"):
		return "text/html; charset=utf-8"
	case strings.HasSuffix(low, ".css"):
		return "text/css; charset=utf-8"
	case strings.HasSuffix(low, ".js"):
		return "application/javascript; charset=utf-8"
	case strings.HasSuffix(low, ".json"):
		return "application/json; charset=utf-8"
	case strings.HasSuffix(low, ".png"):
		return "image/png"
	case strings.HasSuffix(low, ".jpg") || strings.HasSuffix(low, ".jpeg"):
		return "image/jpeg"
	case strings.HasSuffix(low, ".gif"):
		return "image/gif"
	case strings.HasSuffix(low, ".svg"):
		return "image/svg+xml"
	case strings.HasSuffix(low, ".woff"):
		return "font/woff"
	case strings.HasSuffix(low, ".woff2"):
		return "font/woff2"
	case strings.HasSuffix(low, ".ttf"):
		return "font/ttf"
	case strings.HasSuffix(low, ".eot"):
		return "application/vnd.ms-fontobject"
	default:
		return "application/octet-stream"
	}
}

func (gs *GameState) serveMisc(w http.ResponseWriter, r *http.Request) {
	relSlash := strings.TrimPrefix(filepath.ToSlash(filepath.Clean("/"+strings.TrimPrefix(r.URL.Path, "/misc/"))), "/")
	relFS := filepath.FromSlash(relSlash)
	gs.mu.RLock()
	lang := gs.langKey(gs.Cfg.Language)
	gs.mu.RUnlock()

	// Priority: localized official misc (el_tw_misc / el_en_misc) -> verbatim rescued official jp_misc
	subs := []string{"jp_misc"}
	if lang == "zh-TW" {
		subs = []string{"el_tw_misc", "jp_misc"}
	} else if lang == "en" {
		subs = []string{"el_en_misc", "jp_misc"}
	}

	isHTML := strings.HasSuffix(strings.ToLower(relSlash), ".html") || strings.HasSuffix(strings.ToLower(relSlash), ".htm")

	serveBytes := func(raw []byte) {
		if isHTML {
			raw = rewriteOfflineMiscHTML(raw)
		}
		w.Header().Set("Content-Type", miscContentType(relSlash))
		gs.addLog(r.Method, r.URL.Path, 200)
		http.ServeContent(w, r, filepath.Base(relSlash), time.Time{}, bytes.NewReader(raw))
	}

	cands := []string{}
	for _, sub := range subs {
		if gs.AssetsRoot != "" {
			cands = append(cands,
				filepath.Join(gs.AssetsRoot, "common", "misc", sub, relFS),
				filepath.Join(gs.AssetsRoot, "misc", sub, relFS),
			)
		}
		if gs.ArchiveDir != "" {
			cands = append(cands,
				filepath.Join(gs.ArchiveDir, "server_data", "misc_static", sub, relFS),
				filepath.Join(gs.ArchiveDir, "misc", sub, relFS),
			)
		}
		if sub == "jp_misc" {
			if dir := gs.CoreFS.DirRoot(); dir != "" {
				cands = append(cands, filepath.Join(dir, "assets_rescued", "jp_misc", relFS))
			}
		}
	}
	for _, c := range cands {
		if isFile(c) {
			if raw, err := os.ReadFile(c); err == nil {
				serveBytes(raw)
				return
			}
		}
	}
	// CoreDataFS embedded fallback (trilingual el_tw_misc / el_en_misc -> jp_misc in core_data.zip & APK assets/offline_misc/)
	for _, sub := range subs {
		if raw, err := gs.CoreFS.ReadFile("misc", sub+"/"+relSlash); err == nil {
			serveBytes(raw)
			return
		}
	}

	low := strings.ToLower(relSlash)
	if strings.HasSuffix(low, ".png") || strings.HasSuffix(low, ".jpg") || strings.HasSuffix(low, ".jpeg") || strings.HasSuffix(low, ".webp") || strings.HasSuffix(low, ".ico") {
		gs.addLog(r.Method, r.URL.Path, 404)
		http.NotFound(w, r)
		return
	}
	gs.addLog(r.Method, r.URL.Path+" (fallback)", 200)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte("<!doctype html><html><body style='font-family:sans-serif;padding:24px'><h3>Legend Clover X v6.0.0 Offline</h3></body></html>"))
}

func (gs *GameState) serveNotification(w http.ResponseWriter, r *http.Request) {
	relSlash := strings.TrimPrefix(filepath.ToSlash(filepath.Clean("/"+strings.TrimPrefix(r.URL.Path, "/notification/"))), "/")
	gs.mu.RLock()
	reqLang := gs.langKey(gs.Cfg.Language)
	gs.mu.RUnlock()

	// Strip optional leading language segment (/notification/{ja|zh-TW|en}/{host}/...)
	if idx := strings.IndexByte(relSlash, '/'); idx > 0 {
		switch strings.ToLower(relSlash[:idx]) {
		case "ja":
			reqLang = "ja"
			relSlash = relSlash[idx+1:]
		case "zh-tw", "zh_tw", "tw":
			reqLang = "zh-TW"
			relSlash = relSlash[idx+1:]
		case "en":
			reqLang = "en"
			relSlash = relSlash[idx+1:]
		}
	}
	relFS := filepath.FromSlash(relSlash)
	isHTML := strings.HasSuffix(strings.ToLower(relSlash), ".html") || strings.HasSuffix(strings.ToLower(relSlash), ".htm")

	serveNotifBytes := func(raw []byte) {
		if isHTML {
			raw = rewriteOfflineMiscHTML(raw)
		}
		w.Header().Set("Content-Type", miscContentType(relSlash))
		gs.addLog(r.Method, r.URL.Path, 200)
		http.ServeContent(w, r, filepath.Base(relSlash), time.Time{}, bytes.NewReader(raw))
	}

	jaCands := []string{}
	twCands := []string{}
	enCands := []string{}
	if gs.AssetsRoot != "" {
		jaCands = append(jaCands, filepath.Join(gs.AssetsRoot, "common", "notification", "ja", relFS))
		twCands = append(twCands, filepath.Join(gs.AssetsRoot, "common", "notification", "tw", relFS))
		enCands = append(enCands, filepath.Join(gs.AssetsRoot, "common", "notification", "en", relFS))
	}
	if dir := gs.CoreFS.DirRoot(); dir != "" {
		jaCands = append(jaCands, filepath.Join(dir, "assets_rescued", "jp_notifications", relFS))
	}
	if gs.ArchiveDir != "" {
		twCands = append(twCands,
			filepath.Join(gs.ArchiveDir, "server_data", "live_api_captures", "notification_assets", relFS),
			filepath.Join(gs.ArchiveDir, "notification", relFS),
		)
		enCands = append(enCands,
			filepath.Join(gs.ArchiveDir, "server_data", "live_api_captures", "en", "notification_assets", relFS),
		)
	}

	var ordered []string
	switch reqLang {
	case "ja":
		ordered = append(append(jaCands, twCands...), enCands...)
	case "en":
		ordered = append(append(enCands, twCands...), jaCands...)
	default:
		ordered = append(append(twCands, enCands...), jaCands...)
	}

	for _, c := range ordered {
		if isFile(c) {
			if raw, err := os.ReadFile(c); err == nil {
				serveNotifBytes(raw)
				return
			}
		}
	}
	// CoreDataFS embedded JP notifications (bundled in core_data.zip & APK assets/offline_notification/jp_notifications/)
	if raw, err := gs.CoreFS.ReadFile("notification", "jp_notifications/"+relSlash); err == nil {
		serveNotifBytes(raw)
		return
	}
	gs.addLog(r.Method, r.URL.Path, 404)
	http.NotFound(w, r)
}

func isFile(p string) bool {
	if p == "" {
		return false
	}
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}
