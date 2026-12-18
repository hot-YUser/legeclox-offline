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
	httpClientOnce sync.Once
	sharedClient   *http.Client
)

// newDownloadHTTPClient returns a high-throughput HTTP client whose TLS root pool
// also loads Android 14+ APEX Conscrypt CA bundles (/apex/com.android.conscrypt/cacerts)
// alongside standard OS roots so HTTPS downloads from GitHub Releases work reliably
// on every Android 10-16 and Windows host.
func getDownloadHTTPClient() *http.Client {
	httpClientOnce.Do(func() {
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
		tr := &http.Transport{
			Proxy: http.ProxyFromEnvironment,
			DialContext: (&net.Dialer{
				Timeout:   15 * time.Second,
				KeepAlive: 30 * time.Second,
			}).DialContext,
			TLSClientConfig:       &tls.Config{RootCAs: pool},
			MaxIdleConns:          32,
			MaxIdleConnsPerHost:   16,
			IdleConnTimeout:       60 * time.Second,
			TLSHandshakeTimeout:   15 * time.Second,
			ResponseHeaderTimeout: 30 * time.Second,
			DisableCompression:    true, // .lcpack payloads are pre-compressed media/LZ4
		}
		sharedClient = &http.Client{
			Transport: tr,
		}
	})
	return sharedClient
}
