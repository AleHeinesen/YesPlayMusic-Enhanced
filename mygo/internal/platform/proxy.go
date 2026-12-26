package platform

import (
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/http/httpproxy"
)

var (
	// startupEnvProxy records whether the user explicitly supplied proxy env
	// vars before UseSystemProxy() ran, so DynamicSystemProxyFunc can respect
	// explicit env overrides while still tracking live OS proxy toggles.
	startupEnvOnce  sync.Once
	startupHasEnv   bool
	dynamicProxyTTL = 5 * time.Second
)

func hasExplicitEnvProxy(getenv func(string) string) bool {
	for _, k := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy"} {
		if strings.TrimSpace(getenv(k)) != "" {
			return true
		}
	}
	return false
}

// UseSystemProxy has the app's requests go through the OS system proxy
// (macOS scutil and Windows Internet Settings registry), which neither Go nor
// libmpv reads on its own. It puts it in the environment, where child processes
// and libmpv inherit it. A proxy the environment already names stays.
func UseSystemProxy() {
	startupEnvOnce.Do(func() {
		startupHasEnv = hasExplicitEnvProxy(os.Getenv)
	})
	for name, value := range proxyEnvFrom(os.Getenv, readOSSystemProxy) {
		_ = os.Setenv(name, value)
	}
}

// proxyEnv is kept for existing macOS scutil unit tests.
func proxyEnv(getenv func(string) string, scutil func() string) map[string]string {
	return proxyEnvFrom(getenv, func() (string, string) {
		return parseScutil(scutil())
	})
}

func proxyEnvFrom(getenv func(string) string, readOS func() (proxy, direct string)) map[string]string {
	named := func(name string) string {
		if v := getenv(name); v != "" {
			return v
		}
		return getenv(strings.ToLower(name))
	}
	if named("HTTPS_PROXY") != "" || named("HTTP_PROXY") != "" {
		return nil
	}
	proxy, direct := named("ALL_PROXY"), ""
	if proxy == "" {
		proxy, direct = readOS()
	} else if !strings.HasPrefix(proxy, "http://") && !strings.HasPrefix(proxy, "https://") {
		return nil // Go's clients read the two others alone, and a SOCKS proxy is none of theirs
	}
	if proxy == "" {
		return nil
	}
	add := map[string]string{}
	set := func(name, value string) {
		add[name], add[strings.ToLower(name)] = value, value
	}
	set("HTTPS_PROXY", proxy)
	set("HTTP_PROXY", proxy)
	if named("NO_PROXY") == "" {
		set("NO_PROXY", strings.Trim("localhost,127.0.0.1,::1,.local,"+direct, ","))
	}
	return add
}

// DynamicSystemProxyFunc returns a ProxyFunc that respects explicit user
// environment variables first and otherwise tracks the live OS system proxy
// (Windows registry / macOS scutil), refreshing every few seconds so toggling
// a VPN or system proxy after app launch works without restarting.
func DynamicSystemProxyFunc() func(*http.Request) (*url.URL, error) {
	return newDynamicProxyFunc(os.Getenv, readOSSystemProxy, func() bool {
		startupEnvOnce.Do(func() {
			startupHasEnv = hasExplicitEnvProxy(os.Getenv)
		})
		return startupHasEnv
	}, time.Now, dynamicProxyTTL)
}

func newDynamicProxyFunc(
	getenv func(string) string,
	readOS func() (proxy, direct string),
	userSetEnv func() bool,
	now func() time.Time,
	ttl time.Duration,
) func(*http.Request) (*url.URL, error) {
	var (
		mu          sync.Mutex
		cached      func(*url.URL) (*url.URL, error)
		expires     time.Time
		lastLogged  string
		loggedReady bool
	)
	redactProxy := func(raw string) string {
		if raw == "" {
			return "direct"
		}
		if u, err := url.Parse(raw); err == nil && u.Host != "" {
			return u.Scheme + "://" + u.Host
		}
		return "configured"
	}
	named := func(name string) string {
		if v := getenv(name); v != "" {
			return v
		}
		return getenv(strings.ToLower(name))
	}
	return func(req *http.Request) (*url.URL, error) {
		if req == nil || req.URL == nil {
			return nil, nil
		}
		mu.Lock()
		fn := cached
		fresh := fn != nil && now().Before(expires)
		mu.Unlock()
		if fresh {
			return fn(req.URL)
		}

		var cfg httpproxy.Config
		if userSetEnv() {
			cfg = httpproxy.Config{
				HTTPProxy:  named("HTTP_PROXY"),
				HTTPSProxy: named("HTTPS_PROXY"),
				NoProxy:    named("NO_PROXY"),
			}
			if cfg.HTTPProxy == "" && cfg.HTTPSProxy == "" {
				if all := named("ALL_PROXY"); all != "" {
					cfg.HTTPProxy, cfg.HTTPSProxy = all, all
				}
			}
		} else {
			proxy, direct := readOS()
			if proxy != "" {
				cfg = httpproxy.Config{
					HTTPProxy:  proxy,
					HTTPSProxy: proxy,
					NoProxy:    strings.Trim("localhost,127.0.0.1,::1,.local,"+direct, ","),
				}
			}
		}
		fn = cfg.ProxyFunc()
		summary := redactProxy(cfg.HTTPSProxy)
		if summary == "direct" && cfg.HTTPProxy != "" {
			summary = redactProxy(cfg.HTTPProxy)
		}
		mu.Lock()
		cached = fn
		expires = now().Add(ttl)
		changed := !loggedReady || summary != lastLogged
		lastLogged = summary
		loggedReady = true
		mu.Unlock()
		if changed {
			log.Printf("proxy: active route -> %s", summary)
		}
		return fn(req.URL)
	}
}

// parseWindowsProxy parses Windows Internet Settings registry values
// (ProxyEnable, ProxyServer, ProxyOverride) into a proxy URL and NO_PROXY list.
func parseWindowsProxy(enable uint64, server, override string) (proxy, direct string) {
	if enable == 0 {
		return "", ""
	}
	server = strings.TrimSpace(server)
	if server == "" {
		return "", ""
	}

	if strings.Contains(server, "=") {
		byScheme := map[string]string{}
		for _, part := range strings.Split(server, ";") {
			k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
			if !ok {
				continue
			}
			k = strings.ToLower(strings.TrimSpace(k))
			v = strings.TrimSpace(v)
			if k != "" && v != "" {
				byScheme[k] = v
			}
		}
		switch {
		case byScheme["https"] != "":
			proxy = ensureProxyScheme(byScheme["https"], "http")
		case byScheme["http"] != "":
			proxy = ensureProxyScheme(byScheme["http"], "http")
		case byScheme["socks"] != "":
			proxy = ensureProxyScheme(byScheme["socks"], "socks5")
		}
	} else {
		proxy = ensureProxyScheme(server, "http")
	}
	if proxy == "" {
		return "", ""
	}

	var hosts []string
	for _, raw := range strings.Split(override, ";") {
		h := strings.TrimSpace(raw)
		if h == "" || strings.EqualFold(h, "<local>") {
			continue
		}
		// Windows ProxyOverride uses patterns like "127.*" or "*.local";
		// httpproxy.Config accepts ".local" and CIDR or exact/suffix hosts.
		if strings.HasPrefix(h, "*.") {
			h = h[1:]
		} else if strings.HasSuffix(h, ".*") {
			continue
		} else {
			h = strings.TrimPrefix(h, "*")
		}
		if h != "" {
			hosts = append(hosts, h)
		}
	}
	return proxy, strings.Join(hosts, ",")
}

func ensureProxyScheme(addr, defaultScheme string) string {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return ""
	}
	if strings.Contains(addr, "://") {
		return addr
	}
	return defaultScheme + "://" + addr
}

var (
	scutilLine = regexp.MustCompile(`(?m)^\s*(\w+) : (.+)$`)
	scutilList = regexp.MustCompile(`ExceptionsList : <array> \{([^}]*)\}`)
)

// parseScutil reads what "scutil --proxy" prints: the HTTPS proxy, else the
// HTTP one, else SOCKS5, and the hosts reached without it as NO_PROXY lists them.
func parseScutil(out string) (proxy, direct string) {
	values := map[string]string{}
	for _, m := range scutilLine.FindAllStringSubmatch(scutilList.ReplaceAllString(out, ""), -1) {
		values[m[1]] = strings.TrimSpace(m[2])
	}
	for _, entry := range []struct{ kind, scheme string }{
		{"HTTPS", "http"},
		{"HTTP", "http"},
		{"SOCKS", "socks5"},
	} {
		host, port := values[entry.kind+"Proxy"], values[entry.kind+"Port"]
		if values[entry.kind+"Enable"] == "1" && host != "" && port != "" {
			proxy = entry.scheme + "://" + net.JoinHostPort(host, port)
			break
		}
	}
	if proxy == "" {
		return "", ""
	}
	var hosts []string
	if list := scutilList.FindStringSubmatch(out); list != nil {
		for _, m := range scutilLine.FindAllStringSubmatch(list[1], -1) {
			hosts = append(hosts, strings.TrimPrefix(strings.TrimSpace(m[2]), "*"))
		}
	}
	return proxy, strings.Join(hosts, ",")
}
