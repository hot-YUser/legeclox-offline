package offlinecore

import (
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func createMinimalCoreDir(t *testing.T) string {
	t.Helper()
	coreDir := filepath.Join(t.TempDir(), "core")
	for _, sub := range []string{
		filepath.Join("generated", "master"),
		filepath.Join("generated", "seed"),
		filepath.Join("generated", "asset_union"),
		filepath.Join("locales", "zh-TW"),
	} {
		if err := os.MkdirAll(filepath.Join(coreDir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(filepath.Join(coreDir, "generated", "master", "master_meta.json"), []byte(`{"version":"6.0.0","languages":{}}`), 0o644)
	_ = os.WriteFile(filepath.Join(coreDir, "generated", "seed", "full_max_user_data.json"), []byte(`{"result":{"UserData":{"id":1,"name":"Test"}}}`), 0o644)
	_ = os.WriteFile(filepath.Join(coreDir, "generated", "seed", "game_catalog.json"), []byte(`{}`), 0o644)
	_ = os.WriteFile(filepath.Join(coreDir, "generated", "asset_union", "fileInfo_winr_ja.json"), []byte(`{"lang":"ja"}`), 0o644)
	_ = os.WriteFile(filepath.Join(coreDir, "generated", "asset_union", "fileInfo_winr_zh_tw.json"), []byte(`{"lang":"zh-TW"}`), 0o644)
	_ = os.WriteFile(filepath.Join(coreDir, "generated", "asset_union", "fileInfo_winr_en.json"), []byte(`{"lang":"en"}`), 0o644)
	_ = os.WriteFile(filepath.Join(coreDir, "generated", "asset_union", "overlay_manifest.json"), []byte(`{"manifests":{},"dgs":{},"winr":{"zh-TW":{"ui/test_banner.png":"abc"},"en":{"ui/test_banner.png":"def"}}}`), 0o644)
	_ = os.WriteFile(filepath.Join(coreDir, "locales", "zh-TW", "console.json"), []byte(`{}`), 0o644)
	return coreDir
}

func createMinimalCoreZip(t *testing.T, dir string) string {
	t.Helper()
	zp := filepath.Join(dir, "core_data.zip")
	f, err := os.Create(zp)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	add := func(name, content string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	add("offline_master/master_meta.json", `{"version":"6.0.0","languages":{}}`)
	add("offline_seed/full_max_user_data.json", `{"result":{"UserData":{"id":1,"name":"Test"}}}`)
	add("offline_seed/game_catalog.json", `{}`)
	add("offline_asset_union/fileInfo_winr_ja.json", `{"lang":"ja"}`)
	add("offline_asset_union/fileInfo_winr_zh_tw.json", `{"lang":"zh-TW"}`)
	add("offline_locales/zh-TW/console.json", `{}`)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return zp
}

func TestRootAndMasterZipRouting(t *testing.T) {
	if !isRootMasterZipPath("/9f0ff3da-7043-4e68-bf14-ba3b48bb0f4a.zip") {
		t.Fatal("expected single-segment root .zip to match")
	}
	if isRootMasterZipPath("/nested/9f0ff3da-7043-4e68-bf14-ba3b48bb0f4a.zip") {
		t.Fatal("expected nested .zip to be rejected")
	}
	if isRootMasterZipPath("/.zip") {
		t.Fatal("expected empty basename .zip to be rejected")
	}
}

func TestGraphQLWebSocketHandshakePingAndClose(t *testing.T) {
	coreDir := createMinimalCoreDir(t)
	gs, err := NewGameState(Options{
		Platform:       "winr",
		Port:           18590,
		CoreDataSource: coreDir,
		SaveDir:        t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer gs.Close()

	srv := httptest.NewServer(gs.NewHandler())
	defer srv.Close()

	// 1. Non-WebSocket POST /graphql still returns JSON 200
	resp, err := http.Post(srv.URL+"/graphql/", "application/json", strings.NewReader(`{"query":"{__typename}"}`))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(body), `"data"`) {
		t.Fatalf("non-WS /graphql/ expected 200 JSON, got %d %s", resp.StatusCode, string(body))
	}

	// 2. WebSocket upgrade on /graphql/ returns RFC 6455 101 + handles Ping -> Pong & Close -> Close
	addr := strings.TrimPrefix(srv.URL, "http://")
	conn, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))

	wsKey := "dGhlIHNhbXBsZSBub25jZQ=="
	reqRaw := "GET /graphql/ HTTP/1.1\r\n" +
		"Host: " + addr + "\r\n" +
		"Upgrade: WebSocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Key: " + wsKey + "\r\n" +
		"Sec-WebSocket-Version: 13\r\n" +
		"Sec-WebSocket-Protocol: graphql-ws\r\n\r\n"
	if _, err := conn.Write([]byte(reqRaw)); err != nil {
		t.Fatal(err)
	}

	br := bufio.NewReader(conn)
	statusLine, err := br.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(statusLine, "101 Switching Protocols") {
		t.Fatalf("expected 101 Switching Protocols, got %q", statusLine)
	}
	hdrs := map[string]string{}
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		line = strings.TrimSpace(line)
		if line == "" {
			break
		}
		if k, v, ok := strings.Cut(line, ":"); ok {
			hdrs[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
		}
	}
	sum := sha1.Sum([]byte(wsKey + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	wantAccept := base64.StdEncoding.EncodeToString(sum[:])
	if hdrs["sec-websocket-accept"] != wantAccept {
		t.Fatalf("Sec-WebSocket-Accept mismatch: got %q want %q", hdrs["sec-websocket-accept"], wantAccept)
	}
	if hdrs["sec-websocket-protocol"] != "graphql-ws" {
		t.Fatalf("expected echoed Sec-WebSocket-Protocol graphql-ws, got %q", hdrs["sec-websocket-protocol"])
	}

	writeMaskedFrame := func(opcode byte, payload []byte) {
		mask := [4]byte{0x12, 0x34, 0x56, 0x78}
		var out bytes.Buffer
		out.WriteByte(0x80 | opcode)
		out.WriteByte(0x80 | byte(len(payload)))
		out.Write(mask[:])
		for i, b := range payload {
			out.WriteByte(b ^ mask[i%4])
		}
		if _, err := conn.Write(out.Bytes()); err != nil {
			t.Fatal(err)
		}
	}

	// Send masked Text frame (ignored), then Ping(0x9) -> expect Pong(0xA) with same payload
	writeMaskedFrame(0x1, []byte(`{"type":"connection_init"}`))
	writeMaskedFrame(0x9, []byte("ping!"))

	var pongHdr [2]byte
	if _, err := io.ReadFull(br, pongHdr[:]); err != nil {
		t.Fatalf("read Pong header failed: %v", err)
	}
	if pongHdr[0] != 0x8A || pongHdr[1] != 5 {
		t.Fatalf("expected Pong(0x8A, len=5), got 0x%02x len=%d", pongHdr[0], pongHdr[1])
	}
	pongPayload := make([]byte, 5)
	if _, err := io.ReadFull(br, pongPayload); err != nil {
		t.Fatal(err)
	}
	if string(pongPayload) != "ping!" {
		t.Fatalf("expected Pong payload 'ping!', got %q", string(pongPayload))
	}

	// Send Close(0x8) with normal closure code 1000 -> expect Close(0x8) back
	var codeBuf [2]byte
	binary.BigEndian.PutUint16(codeBuf[:], 1000)
	writeMaskedFrame(0x8, codeBuf[:])

	var closeHdr [2]byte
	if _, err := io.ReadFull(br, closeHdr[:]); err != nil {
		t.Fatalf("read Close header failed: %v", err)
	}
	if closeHdr[0] != 0x88 || closeHdr[1] != 2 {
		t.Fatalf("expected Close(0x88, len=2), got 0x%02x len=%d", closeHdr[0], closeHdr[1])
	}
	var closeResp [2]byte
	if _, err := io.ReadFull(br, closeResp[:]); err != nil {
		t.Fatal(err)
	}
	if binary.BigEndian.Uint16(closeResp[:]) != 1000 {
		t.Fatalf("expected Close code 1000, got %d", binary.BigEndian.Uint16(closeResp[:]))
	}
}

func TestPortablePathDecouplingAndHonestAssetReadiness(t *testing.T) {
	tmp := t.TempDir()
	appDir := filepath.Join(tmp, "portable_app")
	_ = os.MkdirAll(appDir, 0o755)
	zp := createMinimalCoreZip(t, appDir)
	fakeExe := filepath.Join(appDir, "legeclox_cl.exe")
	_ = os.WriteFile(fakeExe, []byte("exe"), 0o644)

	// Raw JP-only archive lacking overlays and 73 exclusive gacha banners
	rawArchive := filepath.Join(tmp, "raw_archive")
	_ = os.MkdirAll(filepath.Join(rawArchive, "pc_jp", "legeclox_cl", "legeclox_cl_Data", "resource", "characters"), 0o755)

	assetsRoot := filepath.Join(appDir, "assets")
	gs, err := NewGameState(Options{
		Platform:       "winr",
		Port:           18590,
		CoreDataSource: zp,
		AssetsRoot:     assetsRoot,
		ArchiveDir:     rawArchive,
		SaveDir:        filepath.Join(appDir, "save_data"),
		GameExe:        fakeExe,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer gs.Close()

	// 1. writeHookIniLocked must leave data_dir= empty (no generated/core_lang in appDir) and omit ui_i18n
	iniBytes, err := os.ReadFile(filepath.Join(appDir, "legeclo_offline.ini"))
	if err != nil {
		t.Fatalf("legeclo_offline.ini missing: %v", err)
	}
	iniText := string(iniBytes)
	if !strings.Contains(iniText, "data_dir=\n") {
		t.Fatalf("expected empty data_dir= in portable ini, got:\n%s", iniText)
	}
	if strings.Contains(iniText, "ui_i18n=") {
		t.Fatalf("deprecated ui_i18n should not be written to ini:\n%s", iniText)
	}

	// 2. Raw JP-only archive without overlays / gch_sp99999.png MUST NOT report ready
	if gs.IsBaseAssetsReady() {
		t.Fatalf("IsBaseAssetsReady() should be false when archive only has raw pc_jp without overlays/73 banners")
	}
	if gs.hasOverlayDir("zh-TW") || gs.hasOverlayDir("en") {
		t.Fatalf("overlay dirs should be false")
	}

	// 3. Unpacking winr root manifest + exclusive banner WITHOUT verified packs/common/ MUST remain false
	_ = os.MkdirAll(filepath.Join(assetsRoot, "winr", "ui", "gacha", "banner"), 0o755)
	_ = os.WriteFile(filepath.Join(assetsRoot, "winr", "winr"), []byte("root-manifest"), 0o644)
	_ = os.WriteFile(filepath.Join(assetsRoot, "winr", "ui", "gacha", "banner", "gch_sp99999.png"), []byte("png-from-assets"), 0o644)

	if gs.IsFullAssetsReady() || gs.IsBaseAssetsReady() {
		t.Fatalf("IsFullAssetsReady() must be false when manifest packs are not installed")
	}

	// Install all manifest packs and populate non-empty AssetsRoot/common -> ready!
	const sha = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	gs.Packs.SetManifest(LcpackManifest{
		Version: 1,
		Packs: []LcpackMeta{
			{ID: "common-core", File: "common-core.lcpack", Platform: "common", Tier: "common", Size: 10, SHA256: sha},
		},
	})
	gs.Packs.mu.Lock()
	gs.Packs.installed["common-core"] = LcpackInstalledRecord{SHA256: sha, Size: 10, FileCount: 1}
	gs.Packs.mu.Unlock()
	if gs.IsFullAssetsReady() {
		t.Fatalf("IsFullAssetsReady() must be false when AssetsRoot/common is missing/empty")
	}
	_ = os.MkdirAll(filepath.Join(assetsRoot, "common"), 0o755)
	_ = os.WriteFile(filepath.Join(assetsRoot, "common", "marker.bin"), []byte("ok"), 0o644)

	if !gs.IsFullAssetsReady() || !gs.IsBaseAssetsReady() {
		t.Fatalf("IsFullAssetsReady() should be true once all packs verified + common non-empty + winr root + gch_sp99999.png")
	}
	got := gs.resolveAssetOnDisk("winr", "ja", "ui/gacha/banner/gch_sp99999.png")
	if !strings.HasPrefix(got, assetsRoot) {
		t.Fatalf("expected assets_root priority for gch_sp99999.png, got %q", got)
	}

	// 4. Verify precedence: assets_root -> data_dir/generated/winr_overlay -> archive_dir
	_ = os.Remove(filepath.Join(assetsRoot, "winr", "ui", "gacha", "banner", "gch_sp99999.png"))
	devData := filepath.Join(tmp, "dev_data")
	_ = os.MkdirAll(filepath.Join(devData, "generated", "winr_overlay", "tw_overlay", "ui", "gacha", "banner"), 0o755)
	_ = os.WriteFile(filepath.Join(devData, "generated", "winr_overlay", "tw_overlay", "ui", "gacha", "banner", "gch_sp99999.png"), []byte("png-from-data"), 0o644)
	_ = os.MkdirAll(filepath.Join(rawArchive, "tw_overlay", "ui", "gacha", "banner"), 0o755)
	_ = os.WriteFile(filepath.Join(rawArchive, "tw_overlay", "ui", "gacha", "banner", "gch_sp99999.png"), []byte("png-from-archive"), 0o644)

	gs.DataDir = devData
	got = gs.resolveAssetOnDisk("winr", "ja", "ui/gacha/banner/gch_sp99999.png")
	if !strings.HasPrefix(got, devData) {
		t.Fatalf("expected data_dir/generated/winr_overlay second priority, got %q", got)
	}
	gs.DataDir = ""
	got = gs.resolveAssetOnDisk("winr", "ja", "ui/gacha/banner/gch_sp99999.png")
	if !strings.HasPrefix(got, rawArchive) {
		t.Fatalf("expected archive_dir third priority, got %q", got)
	}
}

func TestPurgeStaleCachedOverlayFilesAndSeedRootManifestSHA256(t *testing.T) {
	coreDir := createMinimalCoreDir(t)
	tmp := t.TempDir()
	assetsRoot := filepath.Join(tmp, "assets")
	resDir := filepath.Join(tmp, "game", "legeclox_cl_Data", "resource")
	_ = os.MkdirAll(filepath.Join(assetsRoot, "winr", "tw_overlay", "ui"), 0o755)
	_ = os.MkdirAll(filepath.Join(resDir, "ui"), 0o755)

	// Write root manifest v1 (size 10) and seed
	_ = os.WriteFile(filepath.Join(assetsRoot, "winr", "winr"), []byte("MANIFEST_1"), 0o644)
	_ = os.WriteFile(filepath.Join(assetsRoot, "winr", "tw_overlay", "ui", "test_banner.png"), []byte("TW_OVERLAY_V1"), 0o644)
	_ = os.WriteFile(filepath.Join(assetsRoot, "winr", ".invalidate_cache.txt"), []byte("ui/from_marker.png\n"), 0o644)

	// Pre-populate stale files in client resource dir
	_ = os.WriteFile(filepath.Join(resDir, "fileInfo"), []byte(`{"lang":"ja"}`), 0o644)
	_ = os.WriteFile(filepath.Join(resDir, "ui", "test_banner.png"), []byte("OLD_STALE_BYTES"), 0o644)
	_ = os.WriteFile(filepath.Join(resDir, "ui", "from_marker.png"), []byte("STALE_MARKER"), 0o644)

	gs, err := NewGameState(Options{
		Platform:          "winr",
		Port:              18590,
		CoreDataSource:    coreDir,
		AssetsRoot:        assetsRoot,
		SaveDir:           filepath.Join(tmp, "save"),
		LocalResDir:       resDir,
		ClientResourceDir: resDir,
		SysGameLang:       "zh-TW",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer gs.Close()

	// Startup purge should have removed mismatched fileInfo (was ja, now zh-TW) and stale test_banner.png
	if _, err := os.Stat(filepath.Join(resDir, "fileInfo")); !os.IsNotExist(err) {
		t.Fatalf("expected stale ja fileInfo to be purged on zh-TW startup")
	}
	if _, err := os.Stat(filepath.Join(resDir, "ui", "test_banner.png")); !os.IsNotExist(err) {
		t.Fatalf("expected stale ui/test_banner.png to be purged")
	}
	// Root manifest must be seeded and preserved
	seeded, err := os.ReadFile(filepath.Join(resDir, "winr"))
	if err != nil || string(seeded) != "MANIFEST_1" {
		t.Fatalf("expected seeded MANIFEST_1, got %q err=%v", string(seeded), err)
	}

	// Same-size different-content root manifest MUST overwrite (SHA-256 check)
	_ = os.WriteFile(filepath.Join(assetsRoot, "winr", "winr"), []byte("MANIFEST_2"), 0o644)
	gs.SeedLocalRootManifest()
	seeded2, err := os.ReadFile(filepath.Join(resDir, "winr"))
	if err != nil || string(seeded2) != "MANIFEST_2" {
		t.Fatalf("SeedLocalRootManifest should overwrite same-size different-content file, got %q err=%v", string(seeded2), err)
	}

	// Switching to ja purges marker file from .invalidate_cache.txt
	gs.mu.Lock()
	gs.Cfg.Language = "ja"
	gs.mu.Unlock()
	purged := gs.PurgeStaleCachedOverlayFiles(resDir)
	if purged == 0 {
		t.Fatalf("expected PurgeStaleCachedOverlayFiles to purge marker file in ja mode")
	}
	if _, err := os.Stat(filepath.Join(resDir, "ui", "from_marker.png")); !os.IsNotExist(err) {
		t.Fatalf("expected ui/from_marker.png to be purged in ja mode")
	}
}

func TestCommunityURLAutoFillAndExplicitClearAndTranslationAPIs(t *testing.T) {
	coreDir := createMinimalCoreDir(t)
	saveDir := t.TempDir()

	gs, err := NewGameState(Options{
		Platform:       "winr",
		Port:           18590,
		CoreDataSource: coreDir,
		SaveDir:        saveDir,
		SysGameLang:    "ja",
	})
	if err != nil {
		t.Fatal(err)
	}
	h := gs.NewHandler()

	// 1. Initial ja -> CommunityTransURL empty; switching to zh-TW via /console/api/config immediately fills default URL
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/config", strings.NewReader(`{"language":"zh-TW"}`)))
	if rec.Code != 200 {
		t.Fatalf("config switch status=%d body=%s", rec.Code, rec.Body.String())
	}
	if gs.Cfg.CommunityTransURL != DefaultCommunityTransURL {
		t.Fatalf("expected auto-filled DefaultCommunityTransURL, got %q", gs.Cfg.CommunityTransURL)
	}

	// 2. Explicit clear via POST /console/api/translations/config sets cleared flag and persists across restart
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/translations/config", strings.NewReader(`{"community_trans_url":""}`)))
	if rec.Code != 200 {
		t.Fatalf("translations/config clear failed: %d %s", rec.Code, rec.Body.String())
	}
	if gs.Cfg.CommunityTransURL != "" || !gs.Cfg.CommunityTransURLCleared {
		t.Fatalf("expected cleared community_trans_url, got url=%q cleared=%v", gs.Cfg.CommunityTransURL, gs.Cfg.CommunityTransURLCleared)
	}
	_ = gs.Close()

	// Reload from disk -> must STAY empty (not refilled!)
	gs2, err := NewGameState(Options{
		Platform:       "winr",
		Port:           18590,
		CoreDataSource: coreDir,
		SaveDir:        saveDir,
		SysGameLang:    "zh-TW",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer gs2.Close()
	if gs2.Cfg.CommunityTransURL != "" || !gs2.Cfg.CommunityTransURLCleared {
		t.Fatalf("explicitly cleared community_trans_url was overwritten on restart: url=%q cleared=%v", gs2.Cfg.CommunityTransURL, gs2.Cfg.CommunityTransURLCleared)
	}

	h2 := gs2.NewHandler()
	// Set custom URL -> clears CommunityTransURLCleared
	customURL := "https://example.com/custom_zh_tw.lctrans.gz"
	rec = httptest.NewRecorder()
	h2.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/translations/config", strings.NewReader(`{"community_trans_url":"`+customURL+`"}`)))
	if rec.Code != 200 || gs2.Cfg.CommunityTransURL != customURL || gs2.Cfg.CommunityTransURLCleared {
		t.Fatalf("translations/config custom set failed: code=%d url=%q cleared=%v", rec.Code, gs2.Cfg.CommunityTransURL, gs2.Cfg.CommunityTransURLCleared)
	}

	// 3. POST /console/api/translations/import_ai with gzipped AI pack
	aiPack := map[string]any{
		"schema": "legeclo_pack_v1",
		"layer":  "ai",
		"lang":   "zh-TW",
		"scenarios": map[string]any{
			"10010101": map[string]any{"0": map[string]any{"t": "測試 AI 翻譯"}},
		},
		"master": map[string]any{},
		"gacha":  map[string]any{},
	}
	rawPack, _ := json.Marshal(aiPack)
	var gzBuf bytes.Buffer
	gw := gzip.NewWriter(&gzBuf)
	_, _ = gw.Write(rawPack)
	_ = gw.Close()

	rec = httptest.NewRecorder()
	h2.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/translations/import_ai", bytes.NewReader(gzBuf.Bytes())))
	if rec.Code != 200 {
		t.Fatalf("translations/import_ai failed: %d %s", rec.Code, rec.Body.String())
	}
	var impResp map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &impResp)
	if impResp["ok"] != true {
		t.Fatalf("expected ok=true in import_ai response, got %s", rec.Body.String())
	}
	aiFile := filepath.Join(saveDir, "translations", "ai_zh_tw.lctrans.gz")
	if _, err := os.Stat(aiFile); err != nil {
		t.Fatalf("expected ai_zh_tw.lctrans.gz to exist after import_ai: %v", err)
	}

	// 4. POST /console/api/translations/clear removes ai layer cleanly
	rec = httptest.NewRecorder()
	h2.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/translations/clear", strings.NewReader(`{"layer":"ai"}`)))
	if rec.Code != 200 {
		t.Fatalf("translations/clear failed: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(aiFile); !os.IsNotExist(err) {
		t.Fatalf("expected ai_zh_tw.lctrans.gz to be deleted after clear")
	}
}

func TestVerifyFileSHA256RejectsEmptyExpectedHash(t *testing.T) {
	f := filepath.Join(t.TempDir(), "sample.bin")
	_ = os.WriteFile(f, []byte("hello"), 0o644)
	if err := VerifyFileSHA256(f, ""); err == nil {
		t.Fatalf("VerifyFileSHA256 must reject empty expectedHex")
	}
	if err := VerifyFileSHA256(f, "   "); err == nil {
		t.Fatalf("VerifyFileSHA256 must reject whitespace-only expectedHex")
	}
}

func TestServeNotificationOfflineFallbackAndStaticCORS(t *testing.T) {
	coreDir := createMinimalCoreDir(t)
	gs, err := NewGameState(Options{
		Platform:       "winr",
		Port:           18590,
		CoreDataSource: coreDir,
		SaveDir:        t.TempDir(),
		SysGameLang:    "zh-TW",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer gs.Close()
	h := gs.NewHandler()

	// Missing .html announcement returns 200 friendly localized HTML + CORS
	for _, tc := range []struct {
		path string
		want string
	}{
		{"/notification/zh-TW/d1n3s8u3y6wuqx.cloudfront.net/abc/index.html", "離線公告尚未下載"},
		{"/notification/en/d853p42fix63g.cloudfront.net/abc/index.html", "Offline Announcement Not Downloaded"},
		{"/notification/ja/notification.legend-clover.net/abc/index.html", "オフラインお知らせ未ダウンロード"},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), tc.want) {
			t.Fatalf("GET %s expected 200 containing %q, got %d %s", tc.path, tc.want, rec.Code, rec.Body.String())
		}
		if rec.Header().Get("Access-Control-Allow-Origin") != "*" {
			t.Fatalf("GET %s missing CORS header", tc.path)
		}
	}

	// Missing .png still returns 404 (with CORS)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/notification/zh-TW/host/missing.png", nil))
	if rec.Code != 404 || rec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("missing png expected 404 + CORS, got %d cors=%q", rec.Code, rec.Header().Get("Access-Control-Allow-Origin"))
	}

	// OPTIONS preflight on /assets/, /misc/, /master/, /notification/ returns 204 + CORS
	for _, p := range []string{"/assets/winr/fileInfo", "/misc/index.html", "/master/test.zip", "/notification/a.html"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodOptions, p, nil))
		if rec.Code != http.StatusNoContent || rec.Header().Get("Access-Control-Allow-Origin") != "*" {
			t.Fatalf("OPTIONS %s expected 204 + CORS, got %d", p, rec.Code)
		}
	}

	// Tightened .zip routing: non-/master/ .zip must NOT be hijacked by serveMasterZip
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/unexpected/foo.zip", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for non-/master/ .zip, got %d", rec.Code)
	}
}

func TestLaunchLifecycleDuplicateGuardNeedsRestartAndDesktopEndpoints(t *testing.T) {
	coreDir := createMinimalCoreDir(t)
	tmp := t.TempDir()
	fakeExe := filepath.Join(tmp, "legeclox_cl.exe")
	_ = os.WriteFile(fakeExe, []byte("exe"), 0o644)

	wv2 := false
	var nextPID atomic.Int32
	nextPID.Store(4000)
	var openedDir string
	var shutdownCalled atomic.Bool

	assetsRoot := filepath.Join(tmp, "assets")
	gs, err := NewGameState(Options{
		Platform:       "winr",
		Port:           18590,
		CoreDataSource: coreDir,
		AssetsRoot:     assetsRoot,
		SaveDir:        filepath.Join(tmp, "save"),
		GameExe:        fakeExe,
		SysGameLang:    "ja",
		WebView2Ready:  &wv2,
		OnOpenDir: func(dir string) error {
			openedDir = dir
			return nil
		},
		OnShutdown: func() {
			shutdownCalled.Store(true)
		},
		LaunchGameFn: func(exe string) (int, func(), func() error, error) {
			pid := int(nextPID.Add(1))
			stopCh := make(chan struct{})
			return pid,
				func() { <-stopCh },
				func() error {
					select {
					case <-stopCh:
					default:
						close(stopCh)
					}
					return nil
				},
				nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer gs.Close()
	h := gs.NewHandler()

	// 1. Status exposes webview2_ready=false, game_running=false, needs_game_restart=false, assets_ready=false
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18590/console/api/status", nil))
	var st map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &st)
	if st["webview2_ready"] != false || st["game_running"] != false || st["needs_game_restart"] != false {
		t.Fatalf("unexpected initial status flags: wv2=%v running=%v restart=%v", st["webview2_ready"], st["game_running"], st["needs_game_restart"])
	}
	if st["assets_ready"] != false || st["assets_base"] != false {
		t.Fatalf("expected assets_ready/assets_base false before assets installed, got %v/%v", st["assets_ready"], st["assets_base"])
	}

	// 1b. Launch before assets ready must return 409 ASSETS_NOT_READY without launching game
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/launch", strings.NewReader(`{}`)))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "ASSETS_NOT_READY") {
		t.Fatalf("launch before ready expected 409 ASSETS_NOT_READY, got %d %s", rec.Code, rec.Body.String())
	}
	if nextPID.Load() != 4000 {
		t.Fatalf("LaunchGameFn must not be invoked when assets are not ready")
	}

	// Seed complete unified assets so launch proceeds
	seedCompleteWinrAssetsForTest(t, gs)

	// 2. First launch succeeds
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/launch", strings.NewReader(`{}`)))
	if rec.Code != 200 {
		t.Fatalf("first launch failed: %d %s", rec.Code, rec.Body.String())
	}

	// 3. Duplicate launch without restart=true returns 409 GAME_ALREADY_RUNNING
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/launch", strings.NewReader(`{}`)))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "GAME_ALREADY_RUNNING") {
		t.Fatalf("duplicate launch expected 409 GAME_ALREADY_RUNNING, got %d %s", rec.Code, rec.Body.String())
	}

	// 4. Switching language while game running sets needs_game_restart=true
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/config", strings.NewReader(`{"language":"zh-TW"}`)))
	if rec.Code != 200 {
		t.Fatalf("config update failed: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18590/console/api/status", nil))
	_ = json.Unmarshal(rec.Body.Bytes(), &st)
	if st["game_running"] != true || st["needs_game_restart"] != true {
		t.Fatalf("expected game_running=true and needs_game_restart=true, got %v %v", st["game_running"], st["needs_game_restart"])
	}

	// 5. Launch with restart=true stops old process, launches new PID, clears needs_game_restart
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/launch", strings.NewReader(`{"restart":true}`)))
	if rec.Code != 200 {
		t.Fatalf("restart launch failed: %d %s", rec.Code, rec.Body.String())
	}
	var lResp map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &lResp)
	if lResp["restarted"] != true || toInt(lResp["pid"], 0) != 4002 {
		t.Fatalf("expected restarted=true pid=4002, got %v", lResp)
	}
	_, _, needsRestart := gs.GameProcessStatus()
	if needsRestart {
		t.Fatalf("needs_game_restart should be cleared after restart")
	}

	// 6. Desktop open_dir + shutdown endpoints
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/open_dir", strings.NewReader(`{"target":"save"}`)))
	if rec.Code != 200 || openedDir != gs.SaveDir {
		t.Fatalf("open_dir(save) failed: code=%d openedDir=%q", rec.Code, openedDir)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/shutdown", strings.NewReader(`{}`)))
	if rec.Code != 200 {
		t.Fatalf("shutdown failed: %d", rec.Code)
	}
	time.Sleep(450 * time.Millisecond)
	if !shutdownCalled.Load() {
		t.Fatalf("expected OnShutdown callback to fire after ~300ms")
	}

	// Stop fake game process cleanly
	gs.StopGameProcess(2 * time.Second)

	// 7. On Android (dgs), open_dir and shutdown return 400 and webview2_ready is always true
	gsAnd, err := NewGameState(Options{
		Platform:       "dgs",
		Port:           18593,
		CoreDataSource: coreDir,
		SaveDir:        t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer gsAnd.Close()
	hAnd := gsAnd.NewHandler()

	rec = httptest.NewRecorder()
	hAnd.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18593/console/api/status", nil))
	var stAnd map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &stAnd)
	if stAnd["webview2_ready"] != true {
		t.Fatalf("Android status must always report webview2_ready=true, got %v", stAnd["webview2_ready"])
	}
	for _, ep := range []string{"/console/api/open_dir", "/console/api/shutdown"} {
		rec = httptest.NewRecorder()
		hAnd.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18593"+ep, strings.NewReader(`{"target":"save"}`)))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("Android %s expected 400, got %d", ep, rec.Code)
		}
	}
}
