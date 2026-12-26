package platform

import (
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

const scutilSays = `
<dictionary> {
  ExceptionsList : <array> {
    0 : 192.168.0.0/16
    1 : 10.0.0.0/8
    2 : *.corp.example
    3 : nas
  }
  HTTPEnable : 1
  HTTPPort : 8888
  HTTPProxy : 127.0.0.1
  HTTPSEnable : 1
  HTTPSPort : 7890
  HTTPSProxy : 10.0.0.2
  SOCKSEnable : 1
  SOCKSPort : 8889
  SOCKSProxy : 127.0.0.1
}
`

func TestParseScutil(t *testing.T) {
	for _, c := range []struct{ out, proxy, direct string }{
		{scutilSays, "http://10.0.0.2:7890", "192.168.0.0/16,10.0.0.0/8,.corp.example,nas"},
		{strings.Replace(scutilSays, "HTTPSEnable : 1", "HTTPSEnable : 0", 1), "http://127.0.0.1:8888", "192.168.0.0/16,10.0.0.0/8,.corp.example,nas"},
		{"<dictionary> {\n  HTTPEnable : 0\n}", "", ""},
		{"", "", ""},
	} {
		if proxy, direct := parseScutil(c.out); proxy != c.proxy || direct != c.direct {
			t.Errorf("got %q and %q, want %q and %q", proxy, direct, c.proxy, c.direct)
		}
	}
}

func TestTheEnvironmentNamesTheProxyFirst(t *testing.T) {
	for _, c := range []struct {
		env   map[string]string
		proxy string
	}{
		{nil, "http://10.0.0.2:7890"},
		{map[string]string{"https_proxy": "http://mine:1"}, ""},
		{map[string]string{"HTTP_PROXY": "http://mine:1"}, ""},
		{map[string]string{"ALL_PROXY": "http://mine:1"}, "http://mine:1"},
		{map[string]string{"ALL_PROXY": "socks5://mine:1"}, ""},
	} {
		add := proxyEnv(func(k string) string { return c.env[k] }, func() string { return scutilSays })
		if add["HTTPS_PROXY"] != c.proxy || add["http_proxy"] != c.proxy {
			t.Errorf("with %v adds %v", c.env, add)
		}
	}
	add := proxyEnv(func(k string) string { return map[string]string{"NO_PROXY": "a"}[k] }, func() string { return scutilSays })
	if _, changed := add["NO_PROXY"]; changed {
		t.Error("replaces the user's NO_PROXY")
	}
}

// Go reads the environment once, so this asks from a process of its own.
func TestRequestsHeedTheProxy(t *testing.T) {
	hosts := []string{"https://music.example.org/", "http://193.168.1.1/", "https://corp.example.com/", "http://nas2/",
		"http://localhost/", "http://127.0.0.1/", "http://printer.local/", "http://192.168.1.5/", "http://10.9.9.9/", "http://a.corp.example/", "http://nas/"}
	if os.Getenv("YPM_TEST_PROXY") != "" {
		for i, h := range hosts {
			req, _ := http.NewRequest(http.MethodGet, h, nil)
			u, err := http.ProxyFromEnvironment(req)
			if through := u != nil && u.Host == "10.0.0.2:7890"; err != nil || through != (i < 4) {
				t.Errorf("%s goes through %v: %v", h, u, err)
			}
		}
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestRequestsHeedTheProxy$")
	cmd.Env = []string{"YPM_TEST_PROXY=1"}
	for k, v := range proxyEnv(func(string) string { return "" }, func() string { return scutilSays }) {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}

func TestParseWindowsProxy(t *testing.T) {
	cases := []struct {
		name           string
		enable         uint64
		server         string
		override       string
		wantProxy      string
		wantBypassPart string
	}{
		{
			name:           "clash simple host:port",
			enable:         1,
			server:         "127.0.0.1:7897",
			override:       "localhost;127.*;10.*;192.168.*;*.local;<local>",
			wantProxy:      "http://127.0.0.1:7897",
			wantBypassPart: "localhost,.local",
		},
		{
			name:           "scheme-mapped prefers https",
			enable:         1,
			server:         "http=127.0.0.1:10809;https=127.0.0.1:10810;socks=127.0.0.1:10808",
			override:       "<local>;*.corp.example",
			wantProxy:      "http://127.0.0.1:10810",
			wantBypassPart: ".corp.example",
		},
		{
			name:      "socks-only fallback",
			enable:    1,
			server:    "socks=127.0.0.1:10808",
			wantProxy: "socks5://127.0.0.1:10808",
		},
		{
			name:      "disabled proxy",
			enable:    0,
			server:    "127.0.0.1:7897",
			wantProxy: "",
		},
	}
	for _, tc := range cases {
		p, d := parseWindowsProxy(tc.enable, tc.server, tc.override)
		if p != tc.wantProxy || d != tc.wantBypassPart {
			t.Errorf("%s: got (%q, %q), want (%q, %q)", tc.name, p, d, tc.wantProxy, tc.wantBypassPart)
		}
	}
}

func TestDynamicSystemProxyReflectsLiveToggle(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	curProxy := ""
	pf := newDynamicProxyFunc(
		func(string) string { return "" },
		func() (string, string) { return curProxy, "" },
		func() bool { return false },
		func() time.Time { return now },
		5*time.Second,
	)

	req, _ := http.NewRequest(http.MethodGet, "https://github.com/AleHeinesen/YesPlayMusic-Enhanced", nil)
	if u, err := pf(req); err != nil || u != nil {
		t.Fatalf("proxy off: got (%v, %v), want (nil, nil)", u, err)
	}

	// User turns on Clash/v2rayN after launching the app.
	curProxy = "http://127.0.0.1:7897"
	now = now.Add(6 * time.Second)
	u, err := pf(req)
	if err != nil || u == nil || u.String() != "http://127.0.0.1:7897" {
		t.Fatalf("proxy turned on: got (%v, %v), want http://127.0.0.1:7897", u, err)
	}

	// Localhost still bypasses the system proxy.
	localReq, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1:47800/", nil)
	if lu, err := pf(localReq); err != nil || lu != nil {
		t.Fatalf("localhost must bypass proxy: got (%v, %v)", lu, err)
	}

	// User turns off proxy later.
	curProxy = ""
	now = now.Add(6 * time.Second)
	if u, err := pf(req); err != nil || u != nil {
		t.Fatalf("proxy turned off: got (%v, %v), want (nil, nil)", u, err)
	}
}
