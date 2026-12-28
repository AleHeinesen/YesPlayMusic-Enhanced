package plugins

import (
	"archive/zip"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/qier222/YesPlayMusic/mygo/internal/platform"
)

// Serve release metadata and actual archives so installation, reloading and
// permission checks exercise the same path as a real plugin update.
func updateEnv(t *testing.T, ids ...string) *env {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/repos/demo/") {
			id := strings.Split(r.URL.Path, "/")[3]
			if id == "offline" {
				http.Error(w, "offline", 500)
				return
			}
			version := "2.0.0"
			if id == "current" {
				version = "1.0.0"
			}
			fmt.Fprintf(w, `{"tag_name":"v%s","zipball_url":"http://%s/%s.zip"}`, version, r.Host, id)
			return
		}
		id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/"), ".zip")
		version, extra := "2.0.0", ""
		switch id {
		case "bad":
			fmt.Fprint(w, "broken zip")
			return
		case "wrong":
			id = "other"
		case "older":
			version = "0.1.0"
		case "perms":
			extra = `,"permissions":{"network":["example.org"]}`
		case "future":
			extra = `,"minAppVersion":"9.0.0"`
		}
		z := zip.NewWriter(w)
		f, _ := z.Create("plugin.json")
		fmt.Fprintf(f, `{"id":%q,"name":%q,"main":"index.js","version":%q%s}`, id, id, version, extra)
		f, _ = z.Create("index.js")
		fmt.Fprint(f, "export async function search() { return { tracks: [] }; }")
		z.Close()
	}))
	t.Cleanup(srv.Close)
	e := newEnv(t, func(o *Options) { o.GitHubAPI = srv.URL })
	e.prefs.EditPlugins(func(p *platform.PluginPrefs) { p.DisabledPlugins = []string{"disabled"} })
	for _, id := range ids {
		repo := "https://github.com/demo/" + id
		if id == "local" {
			repo = ""
		}
		writePlugin(t, filepath.Join(e.m.Installer.Root, id), pluginSpec{id: id, name: id, repository: repo})
	}
	e.m.Load()
	return e
}

func TestUpdateAllIncludesDisabledAndContinuesAfterFailures(t *testing.T) {
	e := updateEnv(t, "bad", "current", "disabled", "local", "offline", "working")
	r := e.m.UpdateAll()
	if r == nil || !slices.Equal(r.Updated, []string{"working", "disabled"}) || !slices.Equal(r.Failed, []string{"bad", "offline"}) || r.Current != 1 || !slices.Equal(r.Unsupported, []string{"local"}) {
		t.Fatalf("unexpected update results: %+v", r)
	}
	if e.version("working") != "2.0.0" || e.version("current") != "1.0.0" || e.version("bad") != "1.0.0" || e.version("disabled") != "" || e.m.ManifestOf("disabled").Info.Version != "2.0.0" || len(e.m.AutoUpdates()) != 0 {
		t.Fatalf("incorrect installation or preferences: %+v", e.m.Cards())
	}
	if e.m.update("working") != "" || e.m.update("bad") != "2.0.0" {
		t.Fatal(e.m.State().Updates)
	}
}

func TestUpdateAllRetainsUnsafeAndPlayingPlugins(t *testing.T) {
	e := updateEnv(t, "future", "older", "perms", "playing", "wrong")
	e.m.SetPlaying("playing")
	r := e.m.UpdateAll()
	if r == nil || !slices.Equal(r.Review, []string{"future", "perms"}) || !slices.Equal(r.Playing, []string{"playing"}) || !slices.Equal(r.Failed, []string{"older", "wrong"}) {
		t.Fatalf("unexpected update results: %+v", r)
	}
	for _, id := range []string{"future", "older", "perms", "playing", "wrong"} {
		if e.version(id) != "1.0.0" || e.m.update(id) != "2.0.0" {
			t.Errorf("%s changed or update lost", id)
		}
	}
	if e.m.ManifestOf("other") != nil {
		t.Fatal("installed mismatched plugin")
	}
	e.m.SetPlaying("")
	if next := e.m.UpdateAll(); !slices.Equal(next.Updated, []string{"playing"}) {
		t.Fatal(next)
	}
}

func TestScheduledUpdateStillRequiresOptIn(t *testing.T) {
	e := updateEnv(t, "manual", "allowed", "perms")
	e.prefs.EditPlugins(func(p *platform.PluginPrefs) { p.AutoUpdatePlugins = []string{"allowed", "perms"} })
	e.m.CheckUpdates()
	if e.version("allowed") != "2.0.0" || e.version("manual") != "1.0.0" || e.version("perms") != "1.0.0" || e.m.update("manual") != "2.0.0" {
		t.Fatal(e.m.Cards())
	}
}
