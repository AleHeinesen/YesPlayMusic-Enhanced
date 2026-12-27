package platform

import (
	"bytes"
	"context"
	"crypto/x509"
	"errors"
	"io"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type rtFunc func(*http.Request) (*http.Response, error)

func (f rtFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func okResp(label string) *http.Response {
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"X-Route": []string{label}},
		Body:       io.NopCloser(strings.NewReader(label)),
	}
}

func alwaysProxy(*http.Request) (*url.URL, error) {
	return url.Parse("http://127.0.0.1:7897")
}

func TestSmartTransportBypassesProxyWhenDirectReachable(t *testing.T) {
	var directCalls, proxyCalls, probeCalls atomic.Int32
	tr := NewSmartTransport(SmartTransportOptions{
		ProxyFunc: alwaysProxy,
		ProbeDirect: func(_ context.Context, _, _ string) bool {
			probeCalls.Add(1)
			return true
		},
		Direct: rtFunc(func(*http.Request) (*http.Response, error) {
			directCalls.Add(1)
			return okResp("direct"), nil
		}),
		Proxied: rtFunc(func(*http.Request) (*http.Response, error) {
			proxyCalls.Add(1)
			return okResp("proxy"), nil
		}),
	})

	for range 3 {
		req, _ := http.NewRequest(http.MethodGet, "https://gateway.kugou.com/v3/get_list_info", nil)
		resp, err := tr.RoundTrip(req)
		if err != nil {
			t.Fatalf("RoundTrip failed: %v", err)
		}
		resp.Body.Close()
		if got := resp.Header.Get("X-Route"); got != "direct" {
			t.Fatalf("got route %q, want direct", got)
		}
	}
	if probeCalls.Load() != 1 {
		t.Errorf("probeCalls = %d, want 1 (cached)", probeCalls.Load())
	}
	if directCalls.Load() != 3 || proxyCalls.Load() != 0 {
		t.Errorf("direct=%d proxy=%d, want 3 and 0", directCalls.Load(), proxyCalls.Load())
	}
}

func TestSmartTransportFallsBackToProxyWhenDirectBlocked(t *testing.T) {
	var directCalls, proxyCalls, probeCalls atomic.Int32
	tr := NewSmartTransport(SmartTransportOptions{
		ProxyFunc: alwaysProxy,
		ProbeDirect: func(_ context.Context, _, _ string) bool {
			probeCalls.Add(1)
			return false
		},
		Direct: rtFunc(func(*http.Request) (*http.Response, error) {
			directCalls.Add(1)
			return nil, errors.New("dial timeout")
		}),
		Proxied: rtFunc(func(*http.Request) (*http.Response, error) {
			proxyCalls.Add(1)
			return okResp("proxy"), nil
		}),
	})

	for range 3 {
		req, _ := http.NewRequest(http.MethodGet, "https://blocked.example.com/repos/foo/bar", nil)
		resp, err := tr.RoundTrip(req)
		if err != nil {
			t.Fatalf("RoundTrip failed: %v", err)
		}
		resp.Body.Close()
		if got := resp.Header.Get("X-Route"); got != "proxy" {
			t.Fatalf("got route %q, want proxy", got)
		}
	}
	if probeCalls.Load() != 1 {
		t.Errorf("probeCalls = %d, want 1", probeCalls.Load())
	}
	if directCalls.Load() != 0 || proxyCalls.Load() != 3 {
		t.Errorf("direct=%d proxy=%d, want 0 and 3", directCalls.Load(), proxyCalls.Load())
	}
}

func TestSmartTransportPrefersProxyForGitHubHostsAndFallsBackToDirect(t *testing.T) {
	var directCalls, proxyCalls, probeCalls atomic.Int32
	var proxyDown atomic.Bool
	tr := NewSmartTransport(SmartTransportOptions{
		ProxyFunc: alwaysProxy,
		ProbeDirect: func(_ context.Context, _, _ string) bool {
			probeCalls.Add(1)
			return true
		},
		Direct: rtFunc(func(*http.Request) (*http.Response, error) {
			directCalls.Add(1)
			return okResp("direct"), nil
		}),
		Proxied: rtFunc(func(*http.Request) (*http.Response, error) {
			proxyCalls.Add(1)
			if proxyDown.Load() {
				return nil, errors.New("proxy refused")
			}
			return okResp("proxy"), nil
		}),
	})

	for _, raw := range []string{
		"https://github.com/AleHeinesen/YesPlayMusic-Enhanced/releases/latest",
		"https://release-assets.githubusercontent.com/github-production-release-asset/foo.exe",
		"https://codeload.github.com/AleHeinesen/ypm-plugin-netease-enhanced/zip/refs/tags/v1.5.2",
	} {
		req, _ := http.NewRequest(http.MethodGet, raw, nil)
		resp, err := tr.RoundTrip(req)
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		resp.Body.Close()
		if got := resp.Header.Get("X-Route"); got != "proxy" {
			t.Fatalf("%s routed via %q, want proxy", raw, got)
		}
	}
	if probeCalls.Load() != 0 {
		t.Errorf("GitHub hosts should skip direct probe when proxy is configured, got probeCalls=%d", probeCalls.Load())
	}

	// If the proxy goes down, GitHub requests must still fall back to direct cleanly.
	proxyDown.Store(true)
	req, _ := http.NewRequest(http.MethodGet, "https://release-assets.githubusercontent.com/retry.exe", nil)
	resp, err := tr.RoundTrip(req)
	if err != nil {
		t.Fatalf("fallback to direct failed: %v", err)
	}
	resp.Body.Close()
	if got := resp.Header.Get("X-Route"); got != "direct" {
		t.Fatalf("after proxy died got route %q, want direct", got)
	}
}

func TestSmartTransportRecoversWhenDirectFailsOrProxyDies(t *testing.T) {
	var directFails atomic.Bool
	var proxyFails atomic.Bool

	tr := NewSmartTransport(SmartTransportOptions{
		ProxyFunc:   alwaysProxy,
		ProbeDirect: func(_ context.Context, _, _ string) bool { return true },
		Direct: rtFunc(func(*http.Request) (*http.Response, error) {
			if directFails.Load() {
				return nil, errors.New("connection reset by peer")
			}
			return okResp("direct"), nil
		}),
		Proxied: rtFunc(func(*http.Request) (*http.Response, error) {
			if proxyFails.Load() {
				return nil, errors.New("proxyconnect tcp: connection refused")
			}
			return okResp("proxy"), nil
		}),
	})

	// 1. Starts on direct, then direct fails mid-flight -> falls back to proxy and caches routeProxy.
	directFails.Store(true)
	req, _ := http.NewRequest(http.MethodGet, "https://music.163.com/api/test", nil)
	resp, err := tr.RoundTrip(req)
	if err != nil || resp.Header.Get("X-Route") != "proxy" {
		t.Fatalf("expected proxy fallback, got resp=%v err=%v", resp, err)
	}
	resp.Body.Close()

	// 2. Now user closes VPN (proxy dies), while direct works again -> recovers to direct.
	directFails.Store(false)
	proxyFails.Store(true)
	req2, _ := http.NewRequest(http.MethodGet, "https://music.163.com/api/test", nil)
	resp2, err := tr.RoundTrip(req2)
	if err != nil || resp2.Header.Get("X-Route") != "direct" {
		t.Fatalf("expected direct recovery after proxy died, got resp=%v err=%v", resp2, err)
	}
	resp2.Body.Close()
}

func TestSmartTransportPostSafety(t *testing.T) {
	t.Run("does not duplicate POST after request bytes were written", func(t *testing.T) {
		var proxyCalls atomic.Int32
		tr := NewSmartTransport(SmartTransportOptions{
			ProxyFunc:   alwaysProxy,
			ProbeDirect: func(_ context.Context, _, _ string) bool { return true },
			Direct: rtFunc(func(req *http.Request) (*http.Response, error) {
				if ct := httptrace.ContextClientTrace(req.Context()); ct != nil && ct.WroteRequest != nil {
					ct.WroteRequest(httptrace.WroteRequestInfo{})
				}
				return nil, errors.New("unexpected EOF after write")
			}),
			Proxied: rtFunc(func(*http.Request) (*http.Response, error) {
				proxyCalls.Add(1)
				return okResp("proxy"), nil
			}),
		})

		req, _ := http.NewRequest(http.MethodPost, "https://gateway.kugou.com/v6/add_song", bytes.NewReader([]byte(`{"a":1}`)))
		if _, err := tr.RoundTrip(req); err == nil {
			t.Fatal("expected error without retrying already-sent POST")
		}
		if proxyCalls.Load() != 0 {
			t.Fatalf("POST was retried on proxy %d times after being written", proxyCalls.Load())
		}
	})

	t.Run("safely retries POST when direct fails before writing request", func(t *testing.T) {
		var gotBody string
		tr := NewSmartTransport(SmartTransportOptions{
			ProxyFunc:   alwaysProxy,
			ProbeDirect: func(_ context.Context, _, _ string) bool { return true },
			Direct: rtFunc(func(*http.Request) (*http.Response, error) {
				return nil, errors.New("dial tcp: i/o timeout")
			}),
			Proxied: rtFunc(func(req *http.Request) (*http.Response, error) {
				b, _ := io.ReadAll(req.Body)
				gotBody = string(b)
				return okResp("proxy"), nil
			}),
		})

		req, _ := http.NewRequest(http.MethodPost, "https://gateway.kugou.com/v6/add_song", bytes.NewReader([]byte(`{"a":1}`)))
		resp, err := tr.RoundTrip(req)
		if err != nil || resp.Header.Get("X-Route") != "proxy" {
			t.Fatalf("expected POST fallback before write, got resp=%v err=%v", resp, err)
		}
		resp.Body.Close()
		if gotBody != `{"a":1}` {
			t.Errorf("retried POST body = %q, want %q", gotBody, `{"a":1}`)
		}
	})
}

func TestSmartTransportDeduplicatesConcurrentProbes(t *testing.T) {
	var probeCalls atomic.Int32
	gate := make(chan struct{})
	tr := NewSmartTransport(SmartTransportOptions{
		ProxyFunc: alwaysProxy,
		ProbeDirect: func(_ context.Context, _, _ string) bool {
			probeCalls.Add(1)
			<-gate
			return true
		},
		Direct: rtFunc(func(*http.Request) (*http.Response, error) { return okResp("direct"), nil }),
		Proxied: rtFunc(func(*http.Request) (*http.Response, error) {
			return okResp("proxy"), nil
		}),
	})

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req, _ := http.NewRequest(http.MethodGet, "https://gateway.kugou.com/test", nil)
			resp, err := tr.RoundTrip(req)
			if err != nil {
				t.Errorf("RoundTrip error: %v", err)
				return
			}
			resp.Body.Close()
		}()
	}
	time.Sleep(20 * time.Millisecond)
	close(gate)
	wg.Wait()

	if probeCalls.Load() != 1 {
		t.Errorf("concurrent cold requests triggered %d probes, want 1", probeCalls.Load())
	}
}

func TestSmartTransportSkipsProbeWithoutProxy(t *testing.T) {
	var probeCalls atomic.Int32
	tr := NewSmartTransport(SmartTransportOptions{
		ProxyFunc: func(*http.Request) (*url.URL, error) { return nil, nil },
		ProbeDirect: func(_ context.Context, _, _ string) bool {
			probeCalls.Add(1)
			return true
		},
		Direct:  rtFunc(func(*http.Request) (*http.Response, error) { return okResp("direct"), nil }),
		Proxied: rtFunc(func(*http.Request) (*http.Response, error) { return okResp("proxy"), nil }),
	})

	req, _ := http.NewRequest(http.MethodGet, "https://gateway.kugou.com/test", nil)
	resp, err := tr.RoundTrip(req)
	if err != nil || resp.Header.Get("X-Route") != "direct" {
		t.Fatalf("got resp=%v err=%v", resp, err)
	}
	resp.Body.Close()
	if probeCalls.Load() != 0 {
		t.Errorf("probeCalls = %d, want 0 when no proxy configured", probeCalls.Load())
	}
}

func TestSmartTransportDoesNotRetryOnTLSCertificateError(t *testing.T) {
	var directCalls, proxyCalls atomic.Int32
	certErr := x509.CertificateInvalidError{Reason: x509.Expired}
	tr := NewSmartTransport(SmartTransportOptions{
		ProxyFunc:   alwaysProxy,
		ProbeDirect: func(_ context.Context, _, _ string) bool { return false },
		Direct: rtFunc(func(*http.Request) (*http.Response, error) {
			directCalls.Add(1)
			return nil, certErr
		}),
		Proxied: rtFunc(func(*http.Request) (*http.Response, error) {
			proxyCalls.Add(1)
			return nil, certErr
		}),
	})

	req, _ := http.NewRequest(http.MethodGet, "https://103.79.184.97/api", nil)
	_, err := tr.RoundTrip(req)
	if !errors.Is(err, certErr) {
		t.Fatalf("got err=%v, want certErr", err)
	}
	if proxyCalls.Load() != 1 || directCalls.Load() != 0 {
		t.Errorf("proxyCalls=%d directCalls=%d, want 1 and 0 (no retry on TLS cert error)", proxyCalls.Load(), directCalls.Load())
	}
}
