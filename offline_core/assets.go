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

	zipFile := ""
	guid := strings.TrimSuffix(name, ".zip")
	for _, m := range meta.Languages {
		if strings.EqualFold(m.GUID, guid) {
			zipFile = m.ZipFile
			break
		}
	}
	if zipFile == "" {
		if m, ok := meta.Languages[lang]; ok {
			zipFile = m.ZipFile
		} else {
			zipFile = "master_ja.zip"
		}
	}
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
	relPath := strings.TrimPrefix(filepath.Clean("/"+parts[1]), "/")
	relSlash := filepath.ToSlash(relPath)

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

func (gs *GameState) serveMisc(w http.ResponseWriter, r *http.Request) {
	rel := strings.TrimPrefix(filepath.Clean("/"+strings.TrimPrefix(r.URL.Path, "/misc/")), "/")
	relFS := filepath.FromSlash(rel)
	gs.mu.RLock()
	lang := gs.langKey(gs.Cfg.Language)
	gs.mu.RUnlock()

	sub := "el_tw_misc"
	if lang == "en" {
		sub = "el_en_misc"
	}
	cands := []string{}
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
	for _, c := range cands {
		if isFile(c) {
			gs.addLog(r.Method, r.URL.Path, 200)
			http.ServeFile(w, r, c)
			return
		}
	}
	low := strings.ToLower(rel)
	if strings.HasSuffix(low, ".png") || strings.HasSuffix(low, ".jpg") || strings.HasSuffix(low, ".jpeg") || strings.HasSuffix(low, ".webp") {
		gs.addLog(r.Method, r.URL.Path, 404)
		http.NotFound(w, r)
		return
	}
	gs.addLog(r.Method, r.URL.Path+" (fallback)", 200)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte("<!doctype html><html><body style='font-family:sans-serif;padding:24px'><h3>Legend Clover X v6.0.0 Offline</h3></body></html>"))
}

func (gs *GameState) serveNotification(w http.ResponseWriter, r *http.Request) {
	rel := strings.TrimPrefix(filepath.Clean("/"+strings.TrimPrefix(r.URL.Path, "/notification/")), "/")
	relFS := filepath.FromSlash(rel)
	gs.mu.RLock()
	lang := gs.langKey(gs.Cfg.Language)
	gs.mu.RUnlock()

	twCands := []string{}
	enCands := []string{}
	if gs.AssetsRoot != "" {
		twCands = append(twCands, filepath.Join(gs.AssetsRoot, "common", "notification", "tw", relFS))
		enCands = append(enCands, filepath.Join(gs.AssetsRoot, "common", "notification", "en", relFS))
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
	ordered := append(twCands, enCands...)
	if lang == "en" {
		ordered = append(enCands, twCands...)
	}
	for _, c := range ordered {
		if isFile(c) {
			gs.addLog(r.Method, r.URL.Path, 200)
			http.ServeFile(w, r, c)
			return
		}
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
