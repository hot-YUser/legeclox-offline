package offlinecore

import (
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

// forceStrictURLValidationForTest allows security tests to disable the testing-only
// 127.0.0.1 httptest allowance and exercise full production SSRF enforcement.
var forceStrictURLValidationForTest atomic.Bool

func allowTestLoopbackURL() bool {
	return testing.Testing() && !forceStrictURLValidationForTest.Load()
}

func generateCSRFToken() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("generate csrf token: %w", err)
	}
	return hex.EncodeToString(raw[:]), nil
}

// CSRFToken returns the per-startup random CSRF token required for browser-originated
// state-changing /console/api/* requests.
func (gs *GameState) CSRFToken() string {
	return gs.csrfToken
}

// isAllowedConsoleHost permits only loopback Host headers (127.0.0.1, localhost, [::1]
// with optional numeric port) to block DNS rebinding attacks against the local console.
func isAllowedConsoleHost(rawHost string) bool {
	h := strings.TrimSpace(rawHost)
	if h == "" {
		return false
	}
	if strings.HasPrefix(h, "[") {
		if h == "[::1]" {
			return true
		}
		host, port, err := net.SplitHostPort(h)
		if err != nil || host != "::1" {
			return false
		}
		return isValidPortStr(port)
	}
	if strings.Contains(h, ":") {
		host, port, err := net.SplitHostPort(h)
		if err != nil {
			return false
		}
		if host != "127.0.0.1" && !strings.EqualFold(host, "localhost") {
			return false
		}
		return isValidPortStr(port)
	}
	return h == "127.0.0.1" || strings.EqualFold(h, "localhost")
}

func isValidPortStr(port string) bool {
	if port == "" {
		return false
	}
	n, err := strconv.Atoi(port)
	return err == nil && n >= 1 && n <= 65535
}

func hostPortPair(rawHost string) (host, port string) {
	h := strings.TrimSpace(rawHost)
	if strings.HasPrefix(h, "[") {
		if h == "[::1]" {
			return "::1", ""
		}
		if parsedHost, parsedPort, err := net.SplitHostPort(h); err == nil {
			return strings.ToLower(parsedHost), parsedPort
		}
		return strings.ToLower(h), ""
	}
	if strings.Contains(h, ":") {
		if parsedHost, parsedPort, err := net.SplitHostPort(h); err == nil {
			return strings.ToLower(parsedHost), parsedPort
		}
	}
	return strings.ToLower(h), ""
}

// isAllowedConsoleOrigin verifies that a browser Origin header is strictly same-origin
// http://127.0.0.1[:port], http://localhost[:port], or http://[::1][:port] matching r.Host.
func isAllowedConsoleOrigin(origin, reqHost string) bool {
	o := strings.TrimSpace(origin)
	if o == "" {
		return true
	}
	u, err := url.Parse(o)
	if err != nil || u.Scheme != "http" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	if !isAllowedConsoleHost(u.Host) {
		return false
	}
	oHost, oPort := hostPortPair(u.Host)
	rHost, rPort := hostPortPair(reqHost)
	if oPort != rPort {
		return false
	}
	return oHost == rHost
}

func isAllowedSecFetchSite(sfs string) bool {
	v := strings.ToLower(strings.TrimSpace(sfs))
	if v == "" {
		return true
	}
	return v == "same-origin" || v == "none"
}

// consoleResponseWriter wraps http.ResponseWriter for /console/api/* so that CORS
// wildcard headers (Access-Control-Allow-*) can never leak onto console endpoints.
type consoleResponseWriter struct {
	http.ResponseWriter
	wroteHeader bool
}

func (cw *consoleResponseWriter) stripCORS() {
	h := cw.Header()
	h.Del("Access-Control-Allow-Origin")
	h.Del("Access-Control-Allow-Headers")
	h.Del("Access-Control-Allow-Methods")
	h.Del("Access-Control-Allow-Credentials")
	if h.Get("Cache-Control") == "" {
		h.Set("Cache-Control", "no-store")
	}
	if h.Get("X-Content-Type-Options") == "" {
		h.Set("X-Content-Type-Options", "nosniff")
	}
}

func (cw *consoleResponseWriter) WriteHeader(statusCode int) {
	if !cw.wroteHeader {
		cw.stripCORS()
		cw.wroteHeader = true
	}
	cw.ResponseWriter.WriteHeader(statusCode)
}

func (cw *consoleResponseWriter) Write(p []byte) (int, error) {
	if !cw.wroteHeader {
		cw.stripCORS()
		cw.wroteHeader = true
	}
	return cw.ResponseWriter.Write(p)
}

func (cw *consoleResponseWriter) Flush() {
	if fl, ok := cw.ResponseWriter.(http.Flusher); ok {
		fl.Flush()
	}
}

func writeConsoleForbidden(w http.ResponseWriter, code, msg string) {
	h := w.Header()
	h.Del("Access-Control-Allow-Origin")
	h.Del("Access-Control-Allow-Headers")
	h.Del("Access-Control-Allow-Methods")
	h.Del("Access-Control-Allow-Credentials")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusForbidden)
	_, _ = fmt.Fprintf(w, `{"error":%q,"detail":%q}`, code, msg)
}

// checkConsoleSecurity enforces three-layer protection on /ui and /console/api/*:
//  1. Host header loopback check (anti-DNS-rebinding)
//  2. Origin & Sec-Fetch-Site same-origin check (anti-cross-site read/write)
//  3. Per-startup CSRF token check for browser-originated non-safe /console/api/* methods
func (gs *GameState) checkConsoleSecurity(w http.ResponseWriter, r *http.Request, isConsoleAPI bool) bool {
	if !isAllowedConsoleHost(r.Host) {
		writeConsoleForbidden(w, "FORBIDDEN_HOST", "host must be loopback")
		return false
	}
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin != "" && !isAllowedConsoleOrigin(origin, r.Host) {
		writeConsoleForbidden(w, "FORBIDDEN_ORIGIN", "cross-origin request rejected")
		return false
	}
	sfs := strings.TrimSpace(r.Header.Get("Sec-Fetch-Site"))
	if sfs != "" && !isAllowedSecFetchSite(sfs) {
		writeConsoleForbidden(w, "FORBIDDEN_FETCH_SITE", "cross-site fetch rejected")
		return false
	}
	if isConsoleAPI {
		isSafeMethod := r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions
		isBrowserReq := origin != "" || sfs != ""
		if isBrowserReq && !isSafeMethod {
			tok := strings.TrimSpace(r.Header.Get("X-Legeclo-CSRF"))
			if gs.csrfToken == "" || len(tok) != len(gs.csrfToken) ||
				subtle.ConstantTimeCompare([]byte(tok), []byte(gs.csrfToken)) != 1 {
				writeConsoleForbidden(w, "INVALID_CSRF_TOKEN", "missing or invalid X-Legeclo-CSRF header")
				return false
			}
		}
	}
	return true
}

type consoleUICaptureWriter struct {
	header http.Header
	buf    bytes.Buffer
	status int
}

func (w *consoleUICaptureWriter) Header() http.Header {
	return w.header
}

func (w *consoleUICaptureWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
}

func (w *consoleUICaptureWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.buf.Write(p)
}

// handleConsoleUI protects / and /ui with console security middleware and injects the
// per-startup CSRF token into the HTML placeholder before sending it to the client.
func (gs *GameState) handleConsoleUI(w http.ResponseWriter, r *http.Request) {
	if !gs.checkConsoleSecurity(w, r, false) {
		return
	}
	capW := &consoleUICaptureWriter{header: make(http.Header)}
	gs.serveConsoleUI(capW, r)
	html := strings.Replace(capW.buf.String(), "__LEGECLO_CSRF_TOKEN__", gs.csrfToken, 1)
	for k, vals := range capW.header {
		if strings.EqualFold(k, "Content-Length") || strings.HasPrefix(strings.ToLower(k), "access-control-allow-") {
			continue
		}
		for _, v := range vals {
			w.Header().Add(k, v)
		}
	}
	if w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	status := capW.status
	if status == 0 {
		status = http.StatusOK
	}
	w.WriteHeader(status)
	_, _ = w.Write([]byte(html))
}

// isBlockedSSRFIP returns true if ip belongs to loopback, private, link-local,
// CGNAT, multicast, unspecified, or reserved non-public address ranges.
func isBlockedSSRFIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if v4 := ip.To4(); v4 != nil {
		if v4.IsLoopback() || v4.IsPrivate() || v4.IsLinkLocalUnicast() ||
			v4.IsLinkLocalMulticast() || v4.IsMulticast() || v4.IsUnspecified() {
			return true
		}
		// 0.0.0.0/8, 100.64.0.0/10 (CGNAT), 192.0.0.0/24, 198.18.0.0/15, 224.0.0.0/4+
		if v4[0] == 0 || (v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127) ||
			(v4[0] == 192 && v4[1] == 0 && v4[2] == 0) ||
			(v4[0] == 198 && (v4[1] == 18 || v4[1] == 19)) ||
			v4[0] >= 224 {
			return true
		}
		return false
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	return false
}

// validateExternalURL performs fast, pure-static URL validation with zero network/DNS calls
// so players can save configuration and switch languages while completely offline.
// It enforces HTTPS-only external URLs and blocks loopback/local hostnames and literal
// private/loopback/link-local/CGNAT/reserved IPs. Actual outbound TCP dials additionally
// enforce runtime IP verification in safeOutboundDialContext (and outboundCheckRedirect)
// to prevent DNS-rebinding SSRF.
// Under `go test`, 127.0.0.1 is permitted for local httptest.NewServer fixtures unless
// forceStrictURLValidationForTest is enabled.
func validateExternalURL(raw string) error {
	return validateExternalURLStrict(raw, allowTestLoopbackURL())
}

func validateExternalURLStrict(raw string, allowTestLoopback bool) error {
	s := strings.TrimSpace(raw)
	if s == "" {
		return errors.New("empty URL")
	}
	u, err := url.Parse(s)
	if err != nil {
		return fmt.Errorf("invalid URL: %w", err)
	}
	if u.Host == "" {
		return errors.New("URL missing host")
	}
	if u.User != nil {
		return errors.New("URL must not contain credentials")
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "" {
		return errors.New("URL missing hostname")
	}
	if allowTestLoopback && (u.Scheme == "http" || u.Scheme == "https") && host == "127.0.0.1" {
		return nil
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return fmt.Errorf("only https:// URLs are allowed (got %q)", u.Scheme)
	}
	if host == "localhost" || host == "ip6-localhost" || host == "ip6-loopback" ||
		strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") ||
		strings.HasSuffix(host, ".internal") {
		return fmt.Errorf("local hostname %q is not allowed", host)
	}
	if ip := net.ParseIP(host); ip != nil {
		if isBlockedSSRFIP(ip) {
			return fmt.Errorf("non-public IP address %q is not allowed", host)
		}
		return nil
	}
	return nil
}

// sanitizeSlotExportFilename strips anything outside [A-Za-z0-9_-] so Content-Disposition
// can never suffer header or filename injection even if metadata were hand-edited.
func sanitizeSlotExportFilename(id string) string {
	var b strings.Builder
	for i := 0; i < len(id); i++ {
		c := id[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-' {
			b.WriteByte(c)
		}
	}
	if b.Len() == 0 {
		return "slot"
	}
	return b.String()
}
