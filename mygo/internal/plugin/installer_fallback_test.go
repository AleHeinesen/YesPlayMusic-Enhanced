package plugin

import (
	"archive/zip"
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestInstallerFallsBackToGitHubWebRedirectOnRateLimit(t *testing.T) {
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer apiSrv.Close()

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w1, _ := zw.Create("demo-1.4.2/plugin.json")
	_, _ = w1.Write([]byte(`{"id":"demo","name":"Demo","version":"1.4.2","main":"index.js"}`))
	w2, _ := zw.Create("demo-1.4.2/index.js")
	_, _ = w2.Write([]byte(`export function home() { return { title: "ok" }; }`))
	_ = zw.Close()

	var webSrv *httptest.Server
	webSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/AleHeinesen/demo/releases/latest":
			w.Header().Set("Location", webSrv.URL+"/AleHeinesen/demo/releases/tag/v1.4.2")
			w.WriteHeader(http.StatusFound)
		case "/AleHeinesen/empty/releases/latest":
			w.Header().Set("Location", webSrv.URL+"/AleHeinesen/empty/releases")
			w.WriteHeader(http.StatusFound)
		case "/AleHeinesen/demo/archive/refs/tags/v1.4.2.zip":
			w.Header().Set("Content-Type", "application/zip")
			_, _ = w.Write(buf.Bytes())
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer webSrv.Close()

	in := &Installer{
		Root:       t.TempDir(),
		AppVersion: "3.2.0",
		Client:     webSrv.Client(),
		GitHubAPI:  apiSrv.URL,
		GitHubWeb:  webSrv.URL,
	}

	ver, err := in.LatestGitHubVersion(&GitHubRef{Owner: "AleHeinesen", Repo: "demo"})
	if err != nil || ver != "1.4.2" {
		t.Fatalf("LatestGitHubVersion = (%q, %v), want (1.4.2, nil)", ver, err)
	}
	emptyVer, err := in.LatestGitHubVersion(&GitHubRef{Owner: "AleHeinesen", Repo: "empty"})
	if err != nil || emptyVer != "" {
		t.Fatalf("empty LatestGitHubVersion = (%q, %v), want (\"\", nil)", emptyVer, err)
	}

	pkg, err := in.Fetch("https://github.com/AleHeinesen/demo")
	if err != nil {
		t.Fatalf("Fetch fallback: %v", err)
	}
	defer pkg.Discard()
	if pkg.Manifest.ID() != "demo" || pkg.Manifest.Info.Version != "1.4.2" || pkg.Release != "v1.4.2" {
		t.Fatalf("unexpected pkg: id=%q ver=%q release=%q", pkg.Manifest.ID(), pkg.Manifest.Info.Version, pkg.Release)
	}
}
