package platform

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"log"
	"maps"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type routeMode uint8

const (
	routeUnknown routeMode = iota
	routeDirect
	routeProxy
)

type routeEntry struct {
	mode  routeMode
	until time.Time
}

type probeCall struct {
	done chan struct{}
	mode routeMode
}

const (
	defaultProbeTimeout = 800 * time.Millisecond
	defaultRouteTTL     = 10 * time.Minute
)

// SmartTransportOptions configures a SmartTransport. Zero fields use defaults.
type SmartTransportOptions struct {
	// Direct handles direct (non-proxied) requests.
	Direct http.RoundTripper
	// Proxied handles requests routed through the configured proxy.
	Proxied http.RoundTripper
	// ProxyFunc determines whether a proxy applies to a request; defaults to
	// http.ProxyFromEnvironment.
	ProxyFunc func(*http.Request) (*url.URL, error)
	// ProbeDirect tests whether hostPort is directly reachable over TCP (and
	// TLS for https) within ProbeTimeout; optional override for tests.
	ProbeDirect func(ctx context.Context, scheme, hostPort string) bool
	// PreferProxyHost reports whether host should prefer the configured proxy
	// directly without probing direct first (e.g. GitHub release CDNs that may
	// pass a direct TLS handshake from China while being heavily throttled).
	// Defaults to GitHub hosts when nil.
	PreferProxyHost func(host string) bool
	// ProbeTimeout bounds the direct reachability probe.
	ProbeTimeout time.Duration
	// RouteTTL is how long a learned per-host route is cached.
	RouteTTL time.Duration
	// Now returns the current time; defaults to time.Now.
	Now func() time.Time
}

// SmartTransport tries direct connections first when a proxy is configured,
// and falls back to the proxy automatically when a host cannot be reached
// directly. Learned per-host routes are cached for RouteTTL and invalidated on
// transport failure so VPN toggles and network changes recover without manual
// split-tunnel rules or restarting the app.
type SmartTransport struct {
	direct          http.RoundTripper
	proxied         http.RoundTripper
	proxyFunc       func(*http.Request) (*url.URL, error)
	probeDirect     func(ctx context.Context, scheme, hostPort string) bool
	preferProxyHost func(host string) bool
	probeTimeout    time.Duration
	routeTTL        time.Duration
	nowFn           func() time.Time

	mu      sync.Mutex
	routes  map[string]routeEntry
	probing map[string]*probeCall
}

func isGitHubHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	return h == "github.com" ||
		strings.HasSuffix(h, ".github.com") ||
		h == "githubusercontent.com" ||
		strings.HasSuffix(h, ".githubusercontent.com")
}

// NewSmartTransport creates a direct-first, proxy-fallback RoundTripper.
func NewSmartTransport(opts SmartTransportOptions) *SmartTransport {
	proxyFunc := opts.ProxyFunc
	if proxyFunc == nil {
		proxyFunc = DynamicSystemProxyFunc()
	}
	probeTimeout := opts.ProbeTimeout
	if probeTimeout <= 0 {
		probeTimeout = defaultProbeTimeout
	}
	routeTTL := opts.RouteTTL
	if routeTTL <= 0 {
		routeTTL = defaultRouteTTL
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	direct := opts.Direct
	if direct == nil {
		dt := baseTransport()
		dt.Proxy = nil
		direct = dt
	}
	proxied := opts.Proxied
	if proxied == nil {
		pt := baseTransport()
		pt.Proxy = proxyFunc
		proxied = pt
	}
	probeFn := opts.ProbeDirect
	if probeFn == nil {
		probeFn = func(ctx context.Context, scheme, hp string) bool {
			return probeDirectTCPTLS(ctx, scheme, hp, probeTimeout)
		}
	}
	preferProxy := opts.PreferProxyHost
	if preferProxy == nil {
		preferProxy = isGitHubHost
	}
	return &SmartTransport{
		direct:          direct,
		proxied:         proxied,
		proxyFunc:       proxyFunc,
		probeDirect:     probeFn,
		preferProxyHost: preferProxy,
		probeTimeout:    probeTimeout,
		routeTTL:        routeTTL,
		nowFn:           nowFn,
		routes:          map[string]routeEntry{},
		probing:         map[string]*probeCall{},
	}
}

func baseTransport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.DialContext = (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	t.ResponseHeaderTimeout = 60 * time.Second
	return t
}

var (
	sharedSmartOnce sync.Once
	sharedSmart     *SmartTransport
)

// SharedSmartTransport returns a process-wide SmartTransport so plugins,
// artwork, audio downloads, and update checks share learned direct/proxy
// routing decisions.
func SharedSmartTransport() *SmartTransport {
	sharedSmartOnce.Do(func() {
		sharedSmart = NewSmartTransport(SmartTransportOptions{})
	})
	return sharedSmart
}

// CloseIdleConnections closes idle connections on both underlying transports.
func (t *SmartTransport) CloseIdleConnections() {
	type idleCloser interface{ CloseIdleConnections() }
	if c, ok := t.direct.(idleCloser); ok {
		c.CloseIdleConnections()
	}
	if c, ok := t.proxied.(idleCloser); ok {
		c.CloseIdleConnections()
	}
}

// Clone returns a SmartTransport with independent connection pools (fresh
// TCP/TLS sockets) while inheriting the currently learned direct/proxy routes.
func (t *SmartTransport) Clone() http.RoundTripper {
	direct := t.direct
	if ht, ok := direct.(*http.Transport); ok {
		direct = ht.Clone()
	}
	proxied := t.proxied
	if ht, ok := proxied.(*http.Transport); ok {
		proxied = ht.Clone()
	}
	t.mu.Lock()
	routes := maps.Clone(t.routes)
	t.mu.Unlock()
	return &SmartTransport{
		direct:          direct,
		proxied:         proxied,
		proxyFunc:       t.proxyFunc,
		probeDirect:     t.probeDirect,
		preferProxyHost: t.preferProxyHost,
		probeTimeout:    t.probeTimeout,
		routeTTL:        t.routeTTL,
		nowFn:           t.nowFn,
		routes:          routes,
		probing:         map[string]*probeCall{},
	}
}

// RoundTrip executes req using direct-first routing with automatic proxy fallback.
func (t *SmartTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req == nil || req.URL == nil {
		return t.direct.RoundTrip(req)
	}
	proxyURL, err := t.proxyFunc(req)
	if err != nil || proxyURL == nil {
		return routeRoundTrip(t.direct, req, "direct")
	}

	hp := hostPortOf(req.URL)
	mode := t.resolve(req.Context(), req.URL.Scheme, hp)

	if mode == routeDirect {
		resp, wrote, err := tracedRoundTrip(t.direct, req, "direct")
		if err == nil {
			return resp, nil
		}
		if req.Context().Err() != nil || isTLSValidationError(err) || !canRetry(req, wrote) {
			return nil, err
		}
		retryReq, ok := rewindRequest(req)
		if !ok {
			return nil, err
		}
		resp2, err2 := routeRoundTrip(t.proxied, retryReq, "proxy")
		if err2 == nil {
			log.Printf("net: %s direct failed (%v) -> switched to proxy", hp, err)
			t.setRoute(hp, routeProxy)
			return resp2, nil
		}
		log.Printf("net: %s failed on both direct (%v) and proxy (%v)", hp, err, err2)
		return nil, err
	}

	resp, wrote, err := tracedRoundTrip(t.proxied, req, "proxy")
	if err == nil {
		return resp, nil
	}
	if req.Context().Err() != nil || isTLSValidationError(err) || !canRetry(req, wrote) {
		return nil, err
	}
	retryReq, ok := rewindRequest(req)
	if !ok {
		return nil, err
	}
	// If the proxy went down (e.g. user closed VPN), recover via direct.
	resp2, err2 := routeRoundTrip(t.direct, retryReq, "direct")
	if err2 == nil {
		log.Printf("net: %s proxy failed (%v) -> recovered via direct", hp, err)
		t.setRoute(hp, routeDirect)
		return resp2, nil
	}
	log.Printf("net: %s failed on both proxy (%v) and direct (%v)", hp, err, err2)
	return nil, err
}

func (t *SmartTransport) resolve(ctx context.Context, scheme, hp string) routeMode {
	now := t.nowFn()
	t.mu.Lock()
	if e, ok := t.routes[hp]; ok && now.Before(e.until) {
		t.mu.Unlock()
		return e.mode
	}
	host, _, _ := net.SplitHostPort(hp)
	if t.preferProxyHost != nil && t.preferProxyHost(host) {
		t.routes[hp] = routeEntry{mode: routeProxy, until: now.Add(t.routeTTL)}
		t.mu.Unlock()
		log.Printf("net: route %s -> proxy (prefer-proxy)", hp)
		return routeProxy
	}
	if call, ok := t.probing[hp]; ok {
		t.mu.Unlock()
		select {
		case <-call.done:
			return call.mode
		case <-ctx.Done():
			return routeDirect
		}
	}
	call := &probeCall{done: make(chan struct{})}
	t.probing[hp] = call
	t.mu.Unlock()

	// Decouple the probe from a single caller's cancellation so sibling
	// requests sharing this probe still receive a valid result.
	probeCtx, cancel := context.WithTimeout(context.Background(), t.probeTimeout)
	ok := t.probeDirect(probeCtx, scheme, hp)
	cancel()

	mode := routeProxy
	reason := "probe-failed"
	if ok {
		mode = routeDirect
		reason = "probe-ok"
	}
	call.mode = mode

	t.mu.Lock()
	t.routes[hp] = routeEntry{mode: mode, until: t.nowFn().Add(t.routeTTL)}
	delete(t.probing, hp)
	t.mu.Unlock()
	if mode == routeProxy {
		log.Printf("net: route %s -> proxy (%s)", hp, reason)
	}
	close(call.done)
	return mode
}

func (t *SmartTransport) setRoute(hp string, mode routeMode) {
	t.mu.Lock()
	t.routes[hp] = routeEntry{mode: mode, until: t.nowFn().Add(t.routeTTL)}
	t.mu.Unlock()
}

func hostPortOf(u *url.URL) string {
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if port == "" {
		if strings.EqualFold(u.Scheme, "https") {
			port = "443"
		} else {
			port = "80"
		}
	}
	return net.JoinHostPort(host, port)
}

func probeDirectTCPTLS(ctx context.Context, scheme, hp string, timeout time.Duration) bool {
	pctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var timing netTiming
	conn, err := (&net.Dialer{Timeout: timeout}).DialContext(timing.attach(pctx), "tcp", hp)
	if err != nil {
		timing.report(hp, "probe", 0, err)
		return false
	}
	defer conn.Close()
	if strings.EqualFold(scheme, "https") {
		host, _, err := net.SplitHostPort(hp)
		if err != nil {
			return false
		}
		tlsConn := tls.Client(conn, &tls.Config{ServerName: host})
		timing.begin(&timing.tls, "tls")
		if err := tlsConn.HandshakeContext(pctx); err != nil {
			timing.report(hp, "probe", 0, err)
			return false
		}
	}
	return true
}

func tracedRoundTrip(rt http.RoundTripper, req *http.Request, route string) (*http.Response, bool, error) {
	var wrote atomic.Bool
	trace := &httptrace.ClientTrace{
		WroteRequest: func(httptrace.WroteRequestInfo) { wrote.Store(true) },
	}
	traced := req.WithContext(httptrace.WithClientTrace(req.Context(), trace))
	resp, err := routeRoundTrip(rt, traced, route)
	return resp, wrote.Load(), err
}

func isTLSValidationError(err error) bool {
	if err == nil {
		return false
	}
	var certVerify *tls.CertificateVerificationError
	var certInvalid x509.CertificateInvalidError
	var hostErr x509.HostnameError
	var unknownAuth x509.UnknownAuthorityError
	var sysRoots x509.SystemRootsError
	return errors.As(err, &certVerify) ||
		errors.As(err, &certInvalid) ||
		errors.As(err, &hostErr) ||
		errors.As(err, &unknownAuth) ||
		errors.As(err, &sysRoots)
}

func canRetry(req *http.Request, wrote bool) bool {
	if req.Body != nil && req.Body != http.NoBody && req.GetBody == nil {
		return false
	}
	if !wrote {
		return true
	}
	switch req.Method {
	case "", http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	default:
		return false
	}
}

func rewindRequest(orig *http.Request) (*http.Request, bool) {
	clone := orig.Clone(orig.Context())
	if orig.Body == nil || orig.Body == http.NoBody {
		return clone, true
	}
	if orig.GetBody == nil {
		return nil, false
	}
	body, err := orig.GetBody()
	if err != nil {
		return nil, false
	}
	clone.Body = body
	return clone, true
}
