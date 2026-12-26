package offlinecore

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

var (
	rootCAPoolOnce sync.Once
	rootCAPool     *x509.CertPool

	transportOnce         sync.Once
	transportNoCompress   *http.Transport
	transportWithCompress *http.Transport
)

func sharedRootCAPool() *x509.CertPool {
	rootCAPoolOnce.Do(func() {
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if runtime.GOOS == "android" || runtime.GOOS == "linux" {
			for _, dir := range []string{
				"/apex/com.android.conscrypt/cacerts",
				"/system/etc/security/cacerts",
			} {
				entries, derr := os.ReadDir(dir)
				if derr != nil {
					continue
				}
				for _, e := range entries {
					if e.IsDir() {
						continue
					}
					if pemData, rerr := os.ReadFile(filepath.Join(dir, e.Name())); rerr == nil {
						pool.AppendCertsFromPEM(pemData)
					}
				}
			}
		}
		rootCAPool = pool
	})
	return rootCAPool
}

func hasOutboundProxyEnv() bool {
	for _, k := range []string{"HTTP_PROXY", "HTTPS_PROXY", "http_proxy", "https_proxy", "ALL_PROXY", "all_proxy"} {
		if strings.TrimSpace(os.Getenv(k)) != "" {
			return true
		}
	}
	return false
}

func safeOutboundDialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	dialer := &net.Dialer{
		Timeout:   15 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	if hasOutboundProxyEnv() {
		return dialer.DialContext(ctx, network, addr)
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	allowLoopback := allowTestLoopbackURL()
	if ip := net.ParseIP(host); ip != nil {
		if !(allowLoopback && ip.IsLoopback()) && isBlockedSSRFIP(ip) {
			return nil, fmt.Errorf("refusing outbound connection to blocked IP %s", ip.String())
		}
		return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	var allowed []net.IP
	for _, ipAddr := range ips {
		if !(allowLoopback && ipAddr.IP.IsLoopback()) && isBlockedSSRFIP(ipAddr.IP) {
			return nil, fmt.Errorf("refusing outbound connection: %q resolved to blocked IP %s", host, ipAddr.IP.String())
		}
		allowed = append(allowed, ipAddr.IP)
	}
	if len(allowed) == 0 {
		return nil, fmt.Errorf("no IP addresses resolved for %q", host)
	}
	var lastErr error
	for _, ip := range allowed {
		conn, derr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if derr == nil {
			return conn, nil
		}
		lastErr = derr
	}
	return nil, lastErr
}

func newSharedTransport(disableCompression bool) *http.Transport {
	return &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           safeOutboundDialContext,
		TLSClientConfig:       &tls.Config{RootCAs: sharedRootCAPool()},
		MaxIdleConns:          32,
		MaxIdleConnsPerHost:   16,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
		DisableCompression:    disableCompression,
	}
}

func outboundCheckRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	if len(via) > 0 && strings.EqualFold(via[len(via)-1].URL.Scheme, "https") && !strings.EqualFold(req.URL.Scheme, "https") {
		return fmt.Errorf("refusing HTTPS downgrade redirect to %q", req.URL.Scheme)
	}
	if err := validateExternalURL(req.URL.String()); err != nil {
		return fmt.Errorf("blocked redirect target: %w", err)
	}
	return nil
}

// NewOutboundHTTPClient returns an HTTP client backed by a shared connection pool
// whose TLS root pool loads Android 14+ APEX Conscrypt CA bundles alongside OS roots.
// Pass disableCompression=true for pre-compressed binary artifacts (.lcpack, .lctrans.gz)
// and disableCompression=false for standard JSON/API requests.
func NewOutboundHTTPClient(timeout time.Duration, disableCompression bool) *http.Client {
	transportOnce.Do(func() {
		transportNoCompress = newSharedTransport(true)
		transportWithCompress = newSharedTransport(false)
	})
	tr := transportWithCompress
	if disableCompression {
		tr = transportNoCompress
	}
	return &http.Client{
		Transport:     tr,
		Timeout:       timeout,
		CheckRedirect: outboundCheckRedirect,
	}
}

// getDownloadHTTPClient returns a high-throughput HTTP client for large .lcpack downloads.
func getDownloadHTTPClient() *http.Client {
	return NewOutboundHTTPClient(0, true)
}
