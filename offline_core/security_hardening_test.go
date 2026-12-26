package offlinecore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestConsoleAPICORSCSRFDNSRebinding(t *testing.T) {
	gs := newTestGameState(t, t.TempDir())
	h := gs.NewHandler()

	tok := gs.CSRFToken()
	if len(tok) != 64 {
		t.Fatalf("expected 64-char hex CSRF token, got len=%d (%q)", len(tok), tok)
	}

	// 1. /console/api/* MUST NEVER emit Access-Control-Allow-Origin, while /v1/* retains it for Unity client.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18590/console/api/status", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on local /console/api/status, got %d", rec.Code)
	}
	if acao := rec.Header().Get("Access-Control-Allow-Origin"); acao != "" {
		t.Fatalf("/console/api/status leaked Access-Control-Allow-Origin=%q", acao)
	}
	var st map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if st["version"] != ReleaseVersion {
		t.Fatalf("expected /console/api/status version=%q, got %v", ReleaseVersion, st["version"])
	}

	recV1 := httptest.NewRecorder()
	h.ServeHTTP(recV1, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/v1/tell-me-domain", nil))
	if recV1.Code != http.StatusOK || recV1.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("/v1/* should keep ACAO:* for Unity client, got code=%d acao=%q", recV1.Code, recV1.Header().Get("Access-Control-Allow-Origin"))
	}

	// 2. Host header validation (DNS Rebinding defense) on /console/api/* and /ui
	for _, badHost := range []string{"evil.com", "evil.com:18590", "127.0.0.1.evil.com:18590", "localhost.evil.com", ""} {
		for _, path := range []string{"/console/api/status", "/ui", "/"} {
			req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18590"+path, nil)
			req.Host = badHost
			r := httptest.NewRecorder()
			h.ServeHTTP(r, req)
			if r.Code != http.StatusForbidden {
				t.Fatalf("expected 403 for Host=%q path=%q, got %d", badHost, path, r.Code)
			}
			if acao := r.Header().Get("Access-Control-Allow-Origin"); acao != "" {
				t.Fatalf("403 response leaked ACAO=%q", acao)
			}
		}
	}
	for _, goodHost := range []string{"127.0.0.1", "127.0.0.1:18590", "localhost", "localhost:18590", "[::1]", "[::1]:18590"} {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18590/console/api/ping", nil)
		req.Host = goodHost
		r := httptest.NewRecorder()
		h.ServeHTTP(r, req)
		if r.Code != http.StatusOK {
			t.Fatalf("expected 200 for allowed loopback Host=%q, got %d %s", goodHost, r.Code, r.Body.String())
		}
	}

	// 3. Cross-origin / cross-site Origin & Sec-Fetch-Site rejection (including exports & OPTIONS)
	for _, ep := range []string{"/console/api/status", "/console/api/save/export", "/console/api/slots/export?slot_id=slot_1"} {
		for _, badOrigin := range []string{"https://evil.com", "http://127.0.0.1:9999", "http://localhost:18590", "null"} {
			req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18590"+ep, nil)
			req.Header.Set("Origin", badOrigin)
			r := httptest.NewRecorder()
			h.ServeHTTP(r, req)
			if r.Code != http.StatusForbidden {
				t.Fatalf("expected 403 for %s with Origin=%q, got %d", ep, badOrigin, r.Code)
			}
		}
		for _, badSFS := range []string{"cross-site", "same-site"} {
			req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18590"+ep, nil)
			req.Header.Set("Sec-Fetch-Site", badSFS)
			r := httptest.NewRecorder()
			h.ServeHTTP(r, req)
			if r.Code != http.StatusForbidden {
				t.Fatalf("expected 403 for %s with Sec-Fetch-Site=%q, got %d", ep, badSFS, r.Code)
			}
		}
	}

	// Cross-origin preflight OPTIONS must be 403 with zero CORS headers
	optReq := httptest.NewRequest(http.MethodOptions, "http://127.0.0.1:18590/console/api/config", nil)
	optReq.Header.Set("Origin", "https://evil.com")
	optRec := httptest.NewRecorder()
	h.ServeHTTP(optRec, optReq)
	if optRec.Code != http.StatusForbidden || optRec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("cross-origin OPTIONS must return 403 without ACAO, got code=%d acao=%q", optRec.Code, optRec.Header().Get("Access-Control-Allow-Origin"))
	}

	// 4. CSRF token enforcement on browser-originated POST
	// 4a. Browser POST without CSRF token -> 403
	reqNoCSRF := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/config", strings.NewReader(`{"language":"en"}`))
	reqNoCSRF.Header.Set("Origin", "http://127.0.0.1:18590")
	reqNoCSRF.Header.Set("Sec-Fetch-Site", "same-origin")
	rNoCSRF := httptest.NewRecorder()
	h.ServeHTTP(rNoCSRF, reqNoCSRF)
	if rNoCSRF.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for browser POST without CSRF token, got %d %s", rNoCSRF.Code, rNoCSRF.Body.String())
	}

	// 4b. Browser POST with wrong CSRF token -> 403
	reqBadCSRF := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/config", strings.NewReader(`{"language":"en"}`))
	reqBadCSRF.Header.Set("Sec-Fetch-Site", "same-origin")
	reqBadCSRF.Header.Set("X-Legeclo-CSRF", "deadbeef")
	rBadCSRF := httptest.NewRecorder()
	h.ServeHTTP(rBadCSRF, reqBadCSRF)
	if rBadCSRF.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for browser POST with wrong CSRF token, got %d", rBadCSRF.Code)
	}

	// 4c. Browser POST with valid CSRF token -> 200
	reqOKCSRF := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/config", strings.NewReader(`{"language":"en"}`))
	reqOKCSRF.Header.Set("Origin", "http://127.0.0.1:18590")
	reqOKCSRF.Header.Set("Sec-Fetch-Site", "same-origin")
	reqOKCSRF.Header.Set("X-Legeclo-CSRF", tok)
	rOKCSRF := httptest.NewRecorder()
	h.ServeHTTP(rOKCSRF, reqOKCSRF)
	if rOKCSRF.Code != http.StatusOK {
		t.Fatalf("expected 200 for browser POST with valid CSRF token, got %d %s", rOKCSRF.Code, rOKCSRF.Body.String())
	}

	// 4d. Native client POST (no Origin, no Sec-Fetch-Site, valid loopback Host) -> 200
	reqNative := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/config", strings.NewReader(`{"language":"zh-TW"}`))
	rNative := httptest.NewRecorder()
	h.ServeHTTP(rNative, reqNative)
	if rNative.Code != http.StatusOK {
		t.Fatalf("expected 200 for native local POST, got %d %s", rNative.Code, rNative.Body.String())
	}

	// 5. /ui sets security headers and replaces __LEGECLO_CSRF_TOKEN__ placeholder
	uiReq := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18590/ui", nil)
	uiReq.Header.Set("Sec-Fetch-Site", "none")
	uiRec := httptest.NewRecorder()
	h.ServeHTTP(uiRec, uiReq)
	if uiRec.Code != http.StatusOK {
		t.Fatalf("GET /ui failed: %d", uiRec.Code)
	}
	if uiRec.Header().Get("X-Frame-Options") != "DENY" || uiRec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("missing /ui hardening headers: XFO=%q CC=%q", uiRec.Header().Get("X-Frame-Options"), uiRec.Header().Get("Cache-Control"))
	}
	if strings.Contains(uiRec.Body.String(), "__LEGECLO_CSRF_TOKEN__") {
		t.Fatalf("/ui HTML still contains raw __LEGECLO_CSRF_TOKEN__ placeholder")
	}
}

func TestSlotsExportPathTraversalAndHeaderInjection(t *testing.T) {
	gs := newTestGameState(t, t.TempDir())
	h := gs.NewHandler()

	// Create a secret file outside slots dir to ensure traversal cannot read it
	_ = os.WriteFile(filepath.Join(gs.SaveDir, "secret.json"), []byte(`{"secret":true}`), 0o644)

	for _, badID := range []string{
		"../../config",
		"../secret",
		"..\\..\\config",
		"nonexistent_slot",
		"slot_1\r\nX-Injected: evil",
		"slot_1;filename=evil.exe",
	} {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18590/console/api/slots/export?slot_id="+url.QueryEscape(badID), nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected 404 for malicious slot_id=%q, got %d body=%s", badID, rec.Code, rec.Body.String())
		}
	}

	// Valid slot_1 succeeds with validated filename and no ACAO header
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18590/console/api/slots/export?slot_id=slot_1", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid slot_1 export, got %d", rec.Code)
	}
	if cd := rec.Header().Get("Content-Disposition"); cd != "attachment; filename=legeclo_slot_1.json" {
		t.Fatalf("unexpected Content-Disposition: %q", cd)
	}
	if acao := rec.Header().Get("Access-Control-Allow-Origin"); acao != "" {
		t.Fatalf("slots/export leaked ACAO=%q", acao)
	}
}

func writeCraftedLcpack(t *testing.T, outPath string, idx LcpackIndex, payload []byte) {
	t.Helper()
	var buf bytes.Buffer
	buf.Write(payload)
	idxOff := uint64(buf.Len())
	idxBytes, err := json.Marshal(idx)
	if err != nil {
		t.Fatal(err)
	}
	buf.Write(idxBytes)
	var footer [lcpackFooter]byte
	binary.LittleEndian.PutUint64(footer[0:8], idxOff)
	binary.LittleEndian.PutUint32(footer[8:12], uint32(len(idxBytes)))
	copy(footer[12:16], lcpackMagic)
	buf.Write(footer[:])
	if err := os.WriteFile(outPath, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestUnpackLcpackZipSlipProtection(t *testing.T) {
	tmp := t.TempDir()
	assetsRoot := filepath.Join(tmp, "assets")
	_ = os.MkdirAll(assetsRoot, 0o755)
	payload := []byte("PWNED")

	cases := []struct {
		name string
		idx  LcpackIndex
	}{
		{
			name: "TargetDir traversal",
			idx: LcpackIndex{
				Version: 1, PackID: "bad1", Tier: "common",
				Entries: []LcpackEntry{{Path: "escape.txt", TargetDir: "../..", Offset: 0, Size: int64(len(payload)), PlatOff: -1}},
			},
		},
		{
			name: "Tier traversal",
			idx: LcpackIndex{
				Version: 1, PackID: "bad2", Tier: "../outside",
				Entries: []LcpackEntry{{Path: "escape.txt", Offset: 0, Size: int64(len(payload)), PlatOff: -1}},
			},
		},
		{
			name: "Non-whitelisted TargetDir",
			idx: LcpackIndex{
				Version: 1, PackID: "bad3", Tier: "common",
				Entries: []LcpackEntry{{Path: "ok.bin", TargetDir: "arbitrary_dir", Offset: 0, Size: int64(len(payload)), PlatOff: -1}},
			},
		},
		{
			name: "Path dotdot segment",
			idx: LcpackIndex{
				Version: 1, PackID: "bad4", Tier: "common",
				Entries: []LcpackEntry{{Path: "a/../../escape.txt", TargetDir: "common", Offset: 0, Size: int64(len(payload)), PlatOff: -1}},
			},
		},
	}

	for _, tc := range cases {
		packPath := filepath.Join(tmp, tc.name+".lcpack")
		writeCraftedLcpack(t, packPath, tc.idx, payload)
		if _, err := UnpackLcpack(packPath, assetsRoot, "winr", nil); err == nil {
			t.Fatalf("UnpackLcpack must reject %s", tc.name)
		}
		if _, err := os.Stat(filepath.Join(tmp, "escape.txt")); err == nil {
			t.Fatalf("ZIP Slip escaped assetsRoot for case %s", tc.name)
		}
	}

	// Valid pack under whitelisted tier/target_dir succeeds
	goodPath := filepath.Join(tmp, "good.lcpack")
	writeCraftedLcpack(t, goodPath, LcpackIndex{
		Version: 1, PackID: "good", Tier: "common",
		Entries: []LcpackEntry{{Path: "sub/ok.bin", TargetDir: "winr", Offset: 0, Size: int64(len(payload)), PlatOff: -1}},
	}, payload)
	cnt, err := UnpackLcpack(goodPath, assetsRoot, "winr", nil)
	if err != nil || cnt != 1 {
		t.Fatalf("valid UnpackLcpack failed: cnt=%d err=%v", cnt, err)
	}
	got, err := os.ReadFile(filepath.Join(assetsRoot, "winr", "sub", "ok.bin"))
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("unpacked content mismatch: got=%q err=%v", got, err)
	}
}

func TestDownload416AutoRecoveryAndParallelCleanup(t *testing.T) {
	if !strings.HasSuffix(defaultAssetsReleaseURL, "/v6.0-assets") {
		t.Fatalf("defaultAssetsReleaseURL must target v6.0-assets, got %q", defaultAssetsReleaseURL)
	}

	tmp := t.TempDir()
	pm := &PackManager{}
	client := getDownloadHTTPClient()

	// 1. Parallel range download failure must immediately delete the pre-truncated .part file
	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.Header().Set("Accept-Ranges", "bytes")
			w.Header().Set("Content-Length", "5242880")
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer failSrv.Close()

	partFail := filepath.Join(tmp, "parallel_fail.part")
	err := pm.downloadParallelRange(context.Background(), client, failSrv.URL+"/pack.lcpack", partFail, 5<<20, false)
	if err == nil {
		t.Fatalf("expected downloadParallelRange to fail on 500 responses")
	}
	if _, statErr := os.Stat(partFail); !os.IsNotExist(statErr) {
		t.Fatalf("failed downloadParallelRange left pre-truncated .part file behind: %v", statErr)
	}

	// 2. Single-stream download recovers automatically from HTTP 416 Range Not Satisfiable
	bodyData := bytes.Repeat([]byte("LEGECLO416RECOVERY"), 1024)
	var rangeAttempts atomic.Int32
	var noRangeAttempts atomic.Int32
	srv416 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "" {
			rangeAttempts.Add(1)
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return
		}
		noRangeAttempts.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(bodyData)
	}))
	defer srv416.Close()

	part416 := filepath.Join(tmp, "recover416.part")
	// Pre-create a smaller stale .part so Range header is sent and triggers 416 from server
	_ = os.WriteFile(part416, make([]byte, 512), 0o644)
	if err := pm.downloadSingleStream(context.Background(), client, srv416.URL+"/a.lcpack", part416, int64(len(bodyData)), false); err != nil {
		t.Fatalf("downloadSingleStream failed to recover from 416: %v", err)
	}
	if rangeAttempts.Load() != 1 || noRangeAttempts.Load() != 1 {
		t.Fatalf("expected 1 Range attempt (416) + 1 clean retry, got range=%d full=%d", rangeAttempts.Load(), noRangeAttempts.Load())
	}
	got, err := os.ReadFile(part416)
	if err != nil || !bytes.Equal(got, bodyData) {
		t.Fatalf("recovered file mismatch: len=%d want=%d err=%v", len(got), len(bodyData), err)
	}

	// 3. Stale .part with size >= expectedSize is removed before sending any Range header
	rangeAttempts.Store(0)
	noRangeAttempts.Store(0)
	partFull := filepath.Join(tmp, "stale_full.part")
	_ = os.WriteFile(partFull, make([]byte, len(bodyData)), 0o644)
	if err := pm.downloadSingleStream(context.Background(), client, srv416.URL+"/a.lcpack", partFull, int64(len(bodyData)), false); err != nil {
		t.Fatalf("downloadSingleStream failed with existing>=expectedSize: %v", err)
	}
	if rangeAttempts.Load() != 0 || noRangeAttempts.Load() != 1 {
		t.Fatalf("expected stale full .part to bypass Range completely, got range=%d full=%d", rangeAttempts.Load(), noRangeAttempts.Load())
	}

	// 4. HEAD Content-Length mismatch with p.Size falls back to single stream (never truncates to wrong size)
	var sawRangeGet atomic.Bool
	mismatchSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.Header().Set("Accept-Ranges", "bytes")
			w.Header().Set("Content-Length", "999999999")
			w.WriteHeader(http.StatusOK)
			return
		}
		if r.Header.Get("Range") != "" {
			sawRangeGet.Store(true)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(bodyData)
	}))
	defer mismatchSrv.Close()

	partMismatch := filepath.Join(tmp, "head_mismatch.part")
	if err := pm.downloadFileHighSpeed(context.Background(), mismatchSrv.URL+"/m.lcpack", partMismatch, int64(len(bodyData)), false); err != nil {
		t.Fatalf("downloadFileHighSpeed mismatch fallback failed: %v", err)
	}
	if sawRangeGet.Load() {
		t.Fatalf("expected HEAD Content-Length mismatch to fall back to single stream without Range GET")
	}
}

func TestExternalURLSSRFAndHTTPSRedirectBlocking(t *testing.T) {
	// 1. Strict production URL validator blocks HTTP, localhost, loopback, private, and link-local IPs
	blocked := []string{
		"http://github.com/hot-YUser/legeclox-offline",
		"ftp://github.com/file",
		"file:///etc/passwd",
		"https://127.0.0.1/test.gz",
		"https://127.0.0.1:18590/console/api/status",
		"https://localhost/test.gz",
		"https://ip6-localhost/test.gz",
		"https://ip6-loopback/test.gz",
		"https://sub.localhost/test.gz",
		"https://[::1]/test.gz",
		"https://10.0.0.1/internal",
		"https://172.16.5.4/internal",
		"https://192.168.1.10/internal",
		"https://169.254.169.254/latest/meta-data/",
		"https://[fe80::1]/meta",
		"https://[fc00::1]/ula",
		"https://user:pass@github.com/file",
	}
	for _, raw := range blocked {
		if err := validateExternalURLStrict(raw, false); err == nil {
			t.Fatalf("validateExternalURLStrict must reject %q", raw)
		}
	}
	// Public HTTPS URLs are accepted
	for _, okURL := range []string{
		defaultAssetsReleaseURL,
		DefaultCommunityTransURL,
		"https://1.1.1.1/pack.gz",
	} {
		if err := validateExternalURLStrict(okURL, false); err != nil {
			t.Fatalf("validateExternalURLStrict rejected valid URL %q: %v", okURL, err)
		}
	}

	// 2. HTTP endpoints reject SSRF / non-HTTPS URLs under strict validation
	gs := newTestGameState(t, t.TempDir())
	h := gs.NewHandler()

	forceStrictURLValidationForTest.Store(true)
	defer forceStrictURLValidationForTest.Store(false)

	for _, body := range []string{
		`{"assets_base_url":"http://127.0.0.1:8080/assets"}`,
		`{"assets_base_url":"http://example.com/assets"}`,
		`{"assets_base_url":"https://127.0.0.1/assets"}`,
		`{"community_trans_url":"https://169.254.169.254/latest/meta-data"}`,
		`{"remote_server_url":"https://192.168.1.1/api"}`,
		`{"social_server_url":"https://localhost:9000"}`,
		`{"social_server_url":"https://ip6-localhost/api"}`,
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/config", strings.NewReader(body)))
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "INVALID_EXTERNAL_URL") {
			t.Fatalf("expected 400 INVALID_EXTERNAL_URL for config %s, got %d %s", body, rec.Code, rec.Body.String())
		}
	}

	// Offline-safe pure-static config validation: unresolvable HTTPS domain saves in <100ms without DNS lookup
	startOffline := time.Now()
	recOffline := httptest.NewRecorder()
	h.ServeHTTP(recOffline, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/config",
		strings.NewReader(`{"community_trans_url":"https://offline-nonexistent.example.invalid/pack.gz"}`)))
	elapsedOffline := time.Since(startOffline)
	if recOffline.Code != http.StatusOK {
		t.Fatalf("offline unresolvable HTTPS config save failed: %d %s", recOffline.Code, recOffline.Body.String())
	}
	if elapsedOffline >= 100*time.Millisecond {
		t.Fatalf("offline config save blocked on DNS/IO: took %v (want <100ms)", elapsedOffline)
	}

	recSync := httptest.NewRecorder()
	h.ServeHTTP(recSync, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/translations/sync",
		strings.NewReader(`{"url":"https://127.0.0.1:18590/console/api/status"}`)))
	if recSync.Code != http.StatusBadRequest || !strings.Contains(recSync.Body.String(), "INVALID_EXTERNAL_URL") {
		t.Fatalf("expected 400 INVALID_EXTERNAL_URL for SSRF sync, got %d %s", recSync.Code, recSync.Body.String())
	}

	// 3. outboundCheckRedirect blocks HTTPS -> HTTP downgrade and >10 redirects
	httpsReq, _ := http.NewRequest(http.MethodGet, "https://github.com/a", nil)
	httpReq, _ := http.NewRequest(http.MethodGet, "http://github.com/a", nil)
	if err := outboundCheckRedirect(httpReq, []*http.Request{httpsReq}); err == nil {
		t.Fatalf("outboundCheckRedirect must block HTTPS -> HTTP downgrade")
	}
	tenVia := make([]*http.Request, 10)
	for i := range tenVia {
		tenVia[i] = httpsReq
	}
	if err := outboundCheckRedirect(httpsReq, tenVia); err == nil {
		t.Fatalf("outboundCheckRedirect must stop after 10 redirects")
	}
}

func TestTranslationSyncIgnoresResponseSHAHeaderAndConfigDeepCopy(t *testing.T) {
	gs, _, _ := makeMinimalOverlayWorkspace(t, "zh-TW")
	h := gs.NewHandler()

	commPack := &TranslationPack{
		Schema: "legeclo_pack_v1", Layer: "human", Lang: "zh-TW", Version: "hdr-test",
		Gacha: map[string]GachaGroupOverlay{"NPick00297": {Name: "測試"}},
	}
	commPack.recomputeStats()
	commGz, _ := encodePackGzip(commPack)
	realSum := sha256.Sum256(commGz)
	realSHA := hex.EncodeToString(realSum[:])

	// Server lies with bogus X-Content-SHA256 header; client must ignore server header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-SHA256", "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff")
		_, _ = w.Write(commGz)
	}))
	defer srv.Close()

	// Omitting req.SHA256 succeeds (does NOT blindly trust/use server's X-Content-SHA256)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/translations/sync",
		strings.NewReader(`{"url":"`+srv.URL+`/comm.gz"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("sync without req.sha256 should ignore bogus response header, got %d %s", rec.Code, rec.Body.String())
	}

	// Providing matching req.SHA256 still works
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/translations/sync",
		strings.NewReader(`{"url":"`+srv.URL+`/comm.gz","sha256":"`+realSHA+`"}`)))
	if rec2.Code != http.StatusOK {
		t.Fatalf("sync with matching req.sha256 failed: %d %s", rec2.Code, rec2.Body.String())
	}

	// Concurrent /console/api/translations/config + GachaPinnedIDs mutation must be race-free (-race)
	gs.mu.Lock()
	gs.Cfg.GachaPinnedIDs = []string{"NPick00297", "Sp00034"}
	gs.mu.Unlock()
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			r := httptest.NewRecorder()
			h.ServeHTTP(r, httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18590/console/api/translations/config",
				strings.NewReader(`{"community_trans_url":"https://1.1.1.1/community.lctrans.gz"}`)))
		}()
		go func() {
			defer wg.Done()
			gs.mu.Lock()
			gs.Cfg.GachaPinnedIDs = append([]string{"NPick00297"}, gs.Cfg.GachaPinnedIDs...)
			if len(gs.Cfg.GachaPinnedIDs) > 4 {
				gs.Cfg.GachaPinnedIDs = gs.Cfg.GachaPinnedIDs[:2]
			}
			gs.mu.Unlock()
		}()
	}
	wg.Wait()
}
