package settings

import (
	"os"
	"strings"
	"testing"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/platform"
)

func TestVolumeSurvivesRestart(t *testing.T) {
	file := platform.NewPrefsFile(t.TempDir())
	s := New(file)
	if got := s.Prefs().Volume; got != 0.72 {
		t.Errorf("default volume %v", got)
	}
	s.SetVolume(0.3, true)
	s.SetVolume(0.4, true)
	s.Flush()
	if got := New(file).Prefs(); got.Volume != 0.4 || !got.Muted {
		t.Errorf("read back %+v", got)
	}
}

func TestChoicesSurviveRestartWithFlutterDefaults(t *testing.T) {
	file := platform.NewPrefsFile(t.TempDir())
	s := New(file)
	if s.Lang() != "system" || s.Swatch() != 0 || s.LibraryDefaultTab() != "albums" || s.On(MiniLyric) || s.On(DynamicBackdrop) {
		t.Fatalf("defaults: %q %d %q %v %v", s.Lang(), s.Swatch(), s.LibraryDefaultTab(), s.On(MiniLyric), s.On(DynamicBackdrop))
	}
	for _, tg := range []Toggle{KeepRunning, TrackChangeNotification, DynamicIsland, DockArt} {
		if !s.On(tg) {
			t.Errorf("toggle %d is off by default", tg)
		}
	}
	s.SetLang("ja")
	s.SetSwatch(4)
	s.SetLibraryDefaultTab("playlists")
	s.Set(MiniLyric, true)
	s.Set(DynamicBackdrop, true)
	s.Set(KeepRunning, false)
	s.Set(DockArt, false)
	s.SetRaw("shortcuts", map[string]any{"globalEnabled": true})
	s.Flush()
	b, _ := os.ReadFile(file.Path())
	for _, want := range []string{`"lang":"ja"`, `"swatch":"rose"`, `"libraryDefaultTab":"playlists"`, `"keepRunning":false`, `"miniLyric":true`, `"dynamicBackdrop":true`, `"shortcuts":{"globalEnabled":true}`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("prefs.json lacks %s: %s", want, b)
		}
	}
	r := New(file)
	if r.Lang() != "ja" || r.Swatch() != 4 || r.LibraryDefaultTab() != "playlists" || !r.On(MiniLyric) || !r.On(DynamicBackdrop) || r.On(KeepRunning) || r.On(DockArt) || !r.On(DynamicIsland) {
		t.Errorf("read back %+v", r.Prefs())
	}
}

func TestPlaybackGrantsAreSavedPerPlugin(t *testing.T) {
	f := platform.NewPrefsFile(t.TempDir())
	s := New(f)
	if len(s.Plugins().AllowPlayback) != 0 {
		t.Fatal("unexpected default grant")
	}
	s.EditPlugins(func(p *platform.PluginPrefs) { p.AllowPlayback = []string{"bridge"} })
	p := s.Plugins()
	p.AllowPlayback[0] = "other"
	if s.Plugins().AllowPlayback[0] != "bridge" || New(f).Plugins().AllowPlayback[0] != "bridge" {
		t.Fatal("alias or lost grant")
	}
	s.EditPlugins(func(p *platform.PluginPrefs) { p.AllowPlayback = nil })
	if len(New(f).Plugins().AllowPlayback) != 0 {
		t.Fatal("revoke did not persist")
	}
}

func TestIslandDisplaySurvivesRestart(t *testing.T) {
	file := platform.NewPrefsFile(t.TempDir())
	if err := os.WriteFile(file.Path(), []byte(`{"dynamicIsland":false}`), 0600); err != nil {
		t.Fatal(err)
	}
	s := New(file)
	if s.IslandPrimaryDisplay() || s.On(DynamicIsland) {
		t.Fatal("old preferences changed")
	}
	for _, primary := range []bool{true, false} {
		s.SetIslandPrimaryDisplay(primary)
		s.Flush()
		s = New(file)
		if s.IslandPrimaryDisplay() != primary || s.On(DynamicIsland) {
			t.Fatalf("after choosing primary=%t: %+v", primary, s.Prefs())
		}
	}
}

func TestBackdropReadsExistingPreferences(t *testing.T) {
	for _, tc := range []struct {
		name, json string
		want       bool
	}{
		{"before the toggle", `{"lang":"ja"}`, false},
		{"explicit solid", `{"lang":"ja","dynamicBackdrop":false}`, false},
		{"explicit blur", `{"lang":"ja","dynamicBackdrop":true}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := platform.NewPrefsFile(t.TempDir())
			if err := os.WriteFile(file.Path(), []byte(tc.json), 0600); err != nil {
				t.Fatal(err)
			}
			s := New(file)
			if s.Lang() != "ja" || s.On(DynamicBackdrop) != tc.want {
				t.Fatalf("loaded %+v", s.Prefs())
			}
			// An unrelated save must keep the existing choice.
			s.Set(MiniLyric, true)
			s.Flush()
			if got := New(file).On(DynamicBackdrop); got != tc.want {
				t.Fatalf("after restart: blur=%v, want %v", got, tc.want)
			}
		})
	}
}

func TestStreamQualityIsolatedPerSource(t *testing.T) {
	file := platform.NewPrefsFile(t.TempDir())
	s := New(file)
	if got := s.StreamQuality("kugou-lite"); got != "" {
		t.Fatalf("default = %q, want empty", got)
	}
	s.SetStreamQuality("kugou-lite", "viper_tape")
	s.SetStreamQuality("netease", "jymaster")
	s.Flush()

	r := New(file)
	if got := r.StreamQuality("kugou-lite"); got != "viper_tape" {
		t.Errorf("kugou-lite = %q, want viper_tape", got)
	}
	if got := r.StreamQuality("netease"); got != "jymaster" {
		t.Errorf("netease = %q, want jymaster", got)
	}
	if got := r.StreamQuality("other"); got != "" {
		t.Errorf("other = %q, want empty", got)
	}

	r.SetStreamQuality("kugou-lite", "")
	r.Flush()
	r2 := New(file)
	if got := r2.StreamQuality("kugou-lite"); got != "" {
		t.Errorf("cleared kugou-lite = %q, want empty", got)
	}
	if got := r2.StreamQuality("netease"); got != "jymaster" {
		t.Errorf("netease changed to %q", got)
	}
}

func TestResolveQuality(t *testing.T) {
	// Legacy source (no manifest qualities): only standard/high/lossless accepted,
	// while saved processed tiers downgrade cleanly to lossless.
	if got := ResolveQuality("", nil); got != "high" {
		t.Errorf("legacy empty = %q, want high", got)
	}
	if got := ResolveQuality("lossless", nil); got != "lossless" {
		t.Errorf("legacy lossless = %q, want lossless", got)
	}
	if got := ResolveQuality("custom_unknown", nil); got != "high" {
		t.Errorf("legacy unknown = %q, want high", got)
	}
	if got := ResolveQuality("viper_tape", nil); got != "lossless" {
		t.Errorf("legacy processed = %q, want lossless", got)
	}

	// Declared qualities with explicit default; saved processed tiers downgrade to hires/lossless.
	declared := []model.QualityOption{
		{ID: "standard", Label: "Standard"},
		{ID: "lossless", Label: "Lossless", Default: true},
		{ID: "hires", Label: "Hi-Res"},
	}
	if got := ResolveQuality("", declared); got != "lossless" {
		t.Errorf("declared default = %q, want lossless", got)
	}
	if got := ResolveQuality("hires", declared); got != "hires" {
		t.Errorf("declared saved = %q, want hires", got)
	}
	for _, proc := range []string{"jyeffect", "sky", "jymaster", "master", "atmos2", "viper_tape"} {
		if got := ResolveQuality(proc, declared); got != "hires" {
			t.Errorf("processed %q = %q, want hires", proc, got)
		}
	}

	// Declared without explicit default: prefer "high" if present, else first entry.
	noDefWithHigh := []model.QualityOption{{ID: "standard"}, {ID: "high"}, {ID: "hires"}}
	if got := ResolveQuality("", noDefWithHigh); got != "high" {
		t.Errorf("noDefWithHigh = %q, want high", got)
	}
	noDefNoHigh := []model.QualityOption{{ID: "flac"}, {ID: "hires"}}
	if got := ResolveQuality("", noDefNoHigh); got != "flac" {
		t.Errorf("noDefNoHigh = %q, want flac", got)
	}
}

func TestTrackSourcePersistenceAndClearing(t *testing.T) {
	file := platform.NewPrefsFile(t.TempDir())
	s := New(file)
	if _, ok := s.TrackSource("kugou-lite:kg1"); ok {
		t.Fatal("expected no initial TrackSource")
	}
	want := model.TrackSourceChoice{Source: "netease", ID: "186016", Quality: "jymaster"}
	s.SetTrackSource("kugou-lite:kg1", want)
	// Invalid entries must be ignored.
	s.SetTrackSource("kugou-lite:kg2", model.TrackSourceChoice{Source: "local", ID: "x", Quality: "high"})
	s.SetTrackSource("kugou-lite:kg3", model.TrackSourceChoice{Source: "netease", ID: "1", Quality: "../bad"})
	s.Flush()

	r := New(file)
	got, ok := r.TrackSource("kugou-lite:kg1")
	if !ok || got != want {
		t.Fatalf("TrackSource = (%+v, %v), want (%+v, true)", got, ok, want)
	}
	if _, ok := r.TrackSource("kugou-lite:kg2"); ok {
		t.Error("local TrackSource should be rejected")
	}
	if _, ok := r.TrackSource("kugou-lite:kg3"); ok {
		t.Error("invalid quality TrackSource should be rejected")
	}

	r.ClearTrackSource("kugou-lite:kg1")
	r.Flush()
	r2 := New(file)
	if _, ok := r2.TrackSource("kugou-lite:kg1"); ok {
		t.Fatal("expected TrackSource to be cleared")
	}
}
