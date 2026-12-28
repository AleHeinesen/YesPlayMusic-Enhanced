package platform

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync"
	"time"
)

// An absent phase (e.g. DNS on a reused socket) differs from a fast phase.
// Include elapsed time for a phase interrupted by a timeout or cancellation.
type netPhase struct {
	start, end time.Time
}

func (p netPhase) elapsed(now time.Time) string {
	if p.start.IsZero() {
		return "-"
	}
	if p.end.IsZero() {
		p.end = now
	}
	return fmt.Sprintf("%.2fms", float64(p.end.Sub(p.start))/float64(time.Millisecond))
}

// Trace callbacks can run on dial goroutines even after RoundTrip returns.
type netTiming struct {
	mu                         sync.Mutex
	start                      time.Time
	phase                      string
	dns, tcp, tls, first, body netPhase
	reused                     bool
}

func (t *netTiming) begin(p *netPhase, name string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.phase = name
	*p = netPhase{start: time.Now()}
}

func (t *netTiming) end(p *netPhase) {
	t.mu.Lock()
	defer t.mu.Unlock()
	p.end = time.Now()
}

func (t *netTiming) attach(ctx context.Context) context.Context {
	t.start = time.Now()
	t.phase = "connection"
	return httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		DNSStart:          func(httptrace.DNSStartInfo) { t.begin(&t.dns, "dns") },
		DNSDone:           func(httptrace.DNSDoneInfo) { t.end(&t.dns) },
		ConnectStart:      func(string, string) { t.begin(&t.tcp, "tcp") },
		ConnectDone:       func(string, string, error) { t.end(&t.tcp) },
		TLSHandshakeStart: func() { t.begin(&t.tls, "tls") },
		TLSHandshakeDone:  func(tls.ConnectionState, error) { t.end(&t.tls) },
		GotConn: func(info httptrace.GotConnInfo) {
			t.mu.Lock()
			t.reused = info.Reused
			t.phase = "write"
			t.mu.Unlock()
		},
		WroteRequest: func(info httptrace.WroteRequestInfo) {
			if info.Err == nil {
				t.mu.Lock()
				t.phase = "first-byte"
				t.mu.Unlock()
			}
		},
		GotFirstResponseByte: func() {
			t.mu.Lock()
			t.first = netPhase{start: t.start, end: time.Now()}
			t.phase = "headers"
			t.mu.Unlock()
		},
	})
}

// Never log the request path, query, headers or untrusted error text.
func (t *netTiming) report(host, route string, status int, err error) {
	now := time.Now()
	if err == nil && status < 400 && now.Sub(t.start) < time.Second {
		return
	}
	result := "ok"
	switch {
	case errors.Is(err, context.Canceled):
		result = "canceled"
	case errors.Is(err, context.DeadlineExceeded):
		result = "timeout"
	case err != nil:
		result = "error"
	case status >= 400:
		result = "http"
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	total := netPhase{start: t.start, end: now}
	log.Printf("net: timing %s route=%s result=%s phase=%s status=%d reused=%t dns=%s tcp=%s tls=%s ttfb=%s body=%s total=%s",
		host, route, result, t.phase, status, t.reused, t.dns.elapsed(now), t.tcp.elapsed(now), t.tls.elapsed(now),
		t.first.elapsed(now), t.body.elapsed(now), total.elapsed(now))
}

type timedProbeBody struct {
	io.ReadCloser
	once sync.Once
	done func(error)
}

func (b *timedProbeBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err != nil {
		b.once.Do(func() {
			if err == io.EOF {
				b.done(nil)
			} else {
				b.done(err)
			}
		})
	}
	return n, err
}

func (b *timedProbeBody) Close() error {
	err := b.ReadCloser.Close()
	b.once.Do(func() { b.done(err) })
	return err
}

// Measure only bounded prefix reads. Playback consumes an open-ended stream
// at the user's pace, so its body lifetime is not a network latency signal.
func routeRoundTrip(rt http.RoundTripper, req *http.Request, route string) (*http.Response, error) {
	value := req.Header.Get("Range")
	if value == "" {
		// The JS fetch bridge preserves lower-case header names.
		if raw := req.Header["range"]; len(raw) != 0 {
			value = raw[0]
		}
	}
	if req.Method != http.MethodGet || !strings.HasPrefix(value, "bytes=0-") || value == "bytes=0-" {
		return rt.RoundTrip(req)
	}
	var timing netTiming
	hp := hostPortOf(req.URL)
	resp, err := rt.RoundTrip(req.WithContext(timing.attach(req.Context())))
	if err != nil {
		timing.report(hp, route, 0, err)
		return resp, err
	}
	timing.begin(&timing.body, "body")
	status := resp.StatusCode
	resp.Body = &timedProbeBody{ReadCloser: resp.Body, done: func(readErr error) {
		timing.report(hp, route, status, readErr)
	}}
	return resp, nil
}
