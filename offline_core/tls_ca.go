package offlinecore

import (
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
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

func newSharedTransport(disableCompression bool) *http.Transport {
	return &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   15 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSClientConfig:       &tls.Config{RootCAs: sharedRootCAPool()},
		MaxIdleConns:          32,
		MaxIdleConnsPerHost:   16,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
		DisableCompression:    disableCompression,
	}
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
		Transport: tr,
		Timeout:   timeout,
	}
}

// getDownloadHTTPClient returns a high-throughput HTTP client for large .lcpack downloads.
func getDownloadHTTPClient() *http.Client {
	return NewOutboundHTTPClient(0, true)
}
