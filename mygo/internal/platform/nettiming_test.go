package platform

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

func captureTimingLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prev) })
	return &buf
}

func TestRangeTraceMeasuresPhasesWithoutLoggingSecrets(t *testing.T) {
	buf := captureTimingLogs(t)
	tr := NewSmartTransport(SmartTransportOptions{
		ProxyFunc:   alwaysProxy,
		ProbeDirect: func(context.Context, string, string) bool { return false },
		Proxied: rtFunc(func(r *http.Request) (*http.Response, error) {
			ct := httptrace.ContextClientTrace(r.Context())
			if ct != nil && ct.DNSStart != nil {
				ct.DNSStart(httptrace.DNSStartInfo{})
				ct.DNSDone(httptrace.DNSDoneInfo{})
				ct.ConnectStart("tcp", "127.0.0.1:7897")
				ct.ConnectDone("tcp", "127.0.0.1:7897", nil)
				ct.TLSHandshakeStart()
				ct.TLSHandshakeDone(tls.ConnectionState{}, nil)
				ct.GotFirstResponseByte()
			}
			return &http.Response{StatusCode: 206, Body: io.NopCloser(io.MultiReader(strings.NewReader("partial"), timingReadError{}))}, nil
		}),
	})
	req, _ := http.NewRequest("GET", "https://cdn.example/private-song?vkey=private-token", nil)
	// QuickJS stores headers in lowercase.
	req.Header["range"] = []string{"bytes=0-2047"}
	resp, err := tr.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(b) != "partial" || err == nil {
		t.Fatalf("changed body or error: %q %v", b, err)
	}
	got := buf.String()
	for _, pattern := range []string{"cdn.example:443", "route=proxy", "status=206", "dns=[0-9.]+ms", "tcp=[0-9.]+ms", "tls=[0-9.]+ms", "ttfb=[0-9.]+ms", "body=[0-9.]+ms", "total=[0-9.]+ms", "result=error"} {
		if !regexp.MustCompile(pattern).MatchString(got) {
			t.Errorf("missing %q in %s", pattern, got)
		}
	}
	if strings.Contains(got, "private-") || strings.Contains(got, "vkey") {
		t.Errorf("sensitive data in logs: %s", got)
	}
}

type timingReadError struct{}

func (timingReadError) Read([]byte) (int, error) { return 0, errors.New("private-read-error") }

func TestRangeTraceReportsCanceledHandshakeButNotOtherFetches(t *testing.T) {
	buf := captureTimingLogs(t)
	tr := NewSmartTransport(SmartTransportOptions{
		ProxyFunc: func(*http.Request) (*url.URL, error) { return nil, nil },
		Direct: rtFunc(func(req *http.Request) (*http.Response, error) {
			if ct := httptrace.ContextClientTrace(req.Context()); ct != nil && ct.TLSHandshakeStart != nil {
				ct.TLSHandshakeStart()
			}
			return nil, context.Canceled
		}),
	})
	req, _ := http.NewRequest("GET", "https://cdn.example/private-token", nil)
	for _, header := range []string{"", "bytes=0-", "bytes=20-80", "bytes=0-2047"} {
		req.Header.Set("Range", header)
		if _, err := tr.RoundTrip(req); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	}
	got := buf.String()
	if strings.Count(got, "route=direct") != 1 || !strings.Contains(got, "result=canceled") || !strings.Contains(got, "phase=tls") || !strings.Contains(got, "ttfb=-") || strings.Contains(got, "private-token") {
		t.Fatalf("expected one canceled TLS trace: %q", got)
	}
}

func TestDirectProbeReportsTLSFailure(t *testing.T) {
	buf := captureTimingLogs(t)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.StartTLS()
	defer srv.Close()
	hp := srv.Listener.Addr().String()
	if probeDirectTCPTLS(context.Background(), "https", hp, 2*time.Second) {
		t.Fatal("unexpected trusted self-signed certificate")
	}
	if got := buf.String(); !strings.Contains(got, "route=probe") || !strings.Contains(got, "phase=tls") || !strings.Contains(got, "tcp=") {
		t.Errorf("missing TLS probe failure: %q", got)
	}
}
