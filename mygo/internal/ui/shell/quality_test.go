package shell_test

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/app/navigation"
	"github.com/qier222/YesPlayMusic/mygo/internal/app/playback"
	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/player"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/shell"
)

type testQualityStreams struct {
	mu       sync.Mutex
	cur      map[string]string
	delegate func(*model.Track) string
	asked    []string
	streams  map[string]*model.AudioStream
}

func (s *testQualityStreams) PlaybackSource(t *model.Track) string {
	if s.delegate != nil {
		return s.delegate(t)
	}
	return t.Source
}

func newTestQualityStreams() *testQualityStreams {
	return &testQualityStreams{
		cur:     map[string]string{},
		streams: map[string]*model.AudioStream{},
	}
}

func (s *testQualityStreams) QualityOf(source string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if q := s.cur[source]; q != "" {
		return q
	}
	return "high"
}

func (s *testQualityStreams) Resolve(t *model.Track) (*model.AudioStream, error) {
	return s.ResolveQuality(t, s.QualityOf(t.Source))
}

func (s *testQualityStreams) Reopen(t *model.Track) (*model.AudioStream, error) {
	return s.Resolve(t)
}

func (s *testQualityStreams) Ready(t *model.Track) (*model.AudioStream, bool) {
	st, err := s.Resolve(t)
	return st, err == nil
}

func (s *testQualityStreams) ResolveQuality(t *model.Track, quality string) (*model.AudioStream, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked = append(s.asked, t.ID+":"+quality)
	if st, ok := s.streams[t.ID+":"+quality]; ok {
		return st, nil
	}
	return &model.AudioStream{
		URL:     "https://stream.test/" + t.ID + "/" + quality,
		Type:    "flac",
		Quality: quality,
		BitRate: 960000,
		Size:    30 << 20,
	}, nil
}

func writeQualityPlugin(t *testing.T, id, manifestExtra, js string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"id":"` + id + `","name":"Quality Source","version":"1.0.0","main":"index.js"` + manifestExtra + `}`
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.js"), []byte(js), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func openWithOnlineQuality(t *testing.T, pluginDir, sourceID string, qs *testQualityStreams) (*window, *engine) {
	t.Helper()
	eng := &engine{}
	var w *window
	w = openWith(t, nil, func(a *shell.App) {
		pb := playback.New(eng, playback.Options{
			Sound: playback.Sound{Volume: 0.5}, SaveSound: func(playback.Sound) {}, Session: noSession{},
			Post: a.System.Post, Streams: qs,
		})
		t.Cleanup(pb.Close)
		a.Playback = pb
	})
	w.playback = w.app.Playback
	w.engine = eng
	pkg, err := w.plugins.Installer.FromFolder(pluginDir)
	if err != nil {
		t.Fatalf("from folder: %v", err)
	}
	if err := w.plugins.Install(pkg); err != nil {
		t.Fatalf("install plugin: %v", err)
	}
	w.plugins.SetSource(sourceID)
	w.step(200 * time.Millisecond)
	return w, eng
}

func hasQualityButton(w *window) (string, bool) {
	for _, a := range w.AccessAll() {
		if !a.Offscreen && (a.Name == "音质" || strings.HasPrefix(a.Name, "音质 ·")) {
			return a.Name, true
		}
	}
	return "", false
}

func TestQualityButtonHiddenForLocalAndFallbackOnError(t *testing.T) {
	// Local song: no quality switcher button in player bar or Now Playing.
	w := playing(t)
	if name, ok := hasQualityButton(w); ok {
		t.Fatalf("quality button %q shown for local track in player bar", name)
	}
	w.app.Navigation.OpenNowPlaying(navigation.Lyrics)
	w.step(time.Second)
	if name, ok := hasQualityButton(w); ok {
		t.Fatalf("quality button %q shown for local track in Now Playing", name)
	}

	// Online song with failing qualities() op: button appears and menu falls back to manifest.
	dir := writeQualityPlugin(t, "qerr.src", `,"qualities":[
		{"id":"standard","label":"标准 128k","shortLabel":"标准"},
		{"id":"high","label":"极高 320k","shortLabel":"320k","default":true}
	]`, `
export async function stream({ id, quality }) { return { url: "https://example.com/" + id + ".mp3", type: "mp3", quality }; }
export async function qualities() { throw new Error("network down"); }
`)
	qs := newTestQualityStreams()
	qs.streams["t1:high"] = &model.AudioStream{URL: "https://stream.test/t1/high", Type: "mp3", Quality: "high", BitRate: 320000}

	w2, _ := openWithOnlineQuality(t, dir, "qerr.src", qs)
	w2.playback.Play(playback.Songs{Tracks: []*model.Track{{
		Source: "qerr.src", ID: "t1", Title: "Online One", Duration: 3 * time.Minute,
	}}}, 0)
	w2.step(200 * time.Millisecond)

	name, ok := hasQualityButton(w2)
	if !ok {
		t.Fatalf("expected quality button in player bar; window texts=%q", w2.Texts())
	}
	if err := w2.Click(name); err != nil {
		t.Fatalf("click quality button: %v", err)
	}
	w2.until(func() bool { return w2.HasText("标准 128k") && w2.HasText("极高 320k") })
}

func TestQualityMenuShowsDynamicOptionsGroupsAndSwitchesSeamlessly(t *testing.T) {
	dir := writeQualityPlugin(t, "qdyn.src", `,"qualities":[
		{"id":"high","label":"极高 320k","shortLabel":"320k","group":"音质","default":true},
		{"id":"lossless","label":"无损 FLAC","shortLabel":"无损","group":"音质"},
		{"id":"hires","label":"Hi-Res 无损","shortLabel":"Hi-Res","group":"音质"},
		{"id":"piano","label":"钢琴","shortLabel":"钢琴","group":"魔法音乐"}
	]`, `
export async function stream({ id, quality }) { return { url: "https://example.com/" + id + ".flac", type: "flac", quality }; }
export async function qualities({ id }) {
  return [
    { id: "high", bitRate: 320000, size: 8000000, format: "mp3" },
    { id: "lossless", bitRate: 960000, size: 31457280, format: "flac" },
    { id: "hires", bitRate: 1920000, size: 62914560, sampleRate: 96000, bitDepth: 24, format: "flac", available: false, reason: "VIP" },
    { id: "piano" }
  ];
}
`)
	qs := newTestQualityStreams()
	qs.streams["t1:high"] = &model.AudioStream{URL: "https://stream.test/t1/high", Type: "mp3", Quality: "high", BitRate: 320000, Size: 8000000}
	qs.streams["t1:lossless"] = &model.AudioStream{URL: "https://stream.test/t1/lossless", Type: "flac", Quality: "lossless", BitRate: 960000, Size: 31457280}

	w, eng := openWithOnlineQuality(t, dir, "qdyn.src", qs)
	w.playback.Play(playback.Songs{Tracks: []*model.Track{{
		Source: "qdyn.src", ID: "t1", Title: "Dynamic Track", Duration: 3 * time.Minute,
	}}}, 0)
	w.step(200 * time.Millisecond)

	// Open Now Playing and click quality button there.
	w.app.Navigation.OpenNowPlaying(navigation.Lyrics)
	w.step(time.Second)
	name, ok := hasQualityButton(w)
	if !ok {
		t.Fatalf("expected quality button in Now Playing; texts=%q", w.Texts())
	}
	if err := w.Click(name); err != nil {
		t.Fatalf("click quality button in Now Playing: %v", err)
	}
	w.until(func() bool {
		return w.HasText("无损 FLAC") && w.HasText("魔法音乐") && w.HasText("VIP") && w.HasText("320 kbps")
	})

	// Clicking lossless switches stream and commits preference upon EventOpened.
	if err := w.Click("无损 FLAC"); err != nil {
		t.Fatalf("click lossless option: %v", err)
	}
	w.until(func() bool { return eng.loaded == "https://stream.test/t1/lossless" })
	w.playback.Handle(player.Event{Kind: player.EventOpened, ID: eng.load})
	w.step(200 * time.Millisecond)

	if got := w.settings.StreamQuality("qdyn.src"); got != "lossless" {
		t.Fatalf("saved StreamQuality = %q, want lossless", got)
	}
	if !w.HasText("无损") {
		t.Fatalf("expected button short label to update to 无损; texts=%q", w.Texts())
	}
}

func TestGeneralSettingsShowsActiveOnlineSourceQuality(t *testing.T) {
	dir := writeQualityPlugin(t, "qset.src", `,"qualities":[
		{"id":"high","label":"极高 320k","shortLabel":"320k","default":true},
		{"id":"lossless","label":"无损 FLAC","shortLabel":"无损"}
	]`, `
export async function stream({ id, quality }) { return { url: "https://example.com/" + id + ".mp3", type: "mp3", quality }; }
`)
	qs := newTestQualityStreams()
	w, _ := openWithOnlineQuality(t, dir, "qset.src", qs)

	w.app.Navigation.Go(navigation.Route{Page: navigation.Settings})
	w.step(500 * time.Millisecond)
	if !w.HasText("音质") || !w.HasText("极高 320k") {
		t.Fatalf("expected quality picker in General Settings; texts=%q", w.Texts())
	}
	w.settings.SetStreamQuality("qset.src", "lossless")
	w.step(200 * time.Millisecond)
	if !w.HasText("无损 FLAC") {
		t.Fatalf("expected General Settings quality picker to sync to 无损 FLAC; texts=%q", w.Texts())
	}
}

func TestQualityMenuRetriesAfterTransientError(t *testing.T) {
	dir := writeQualityPlugin(t, "qretry.src", `,"qualities":[
		{"id":"high","label":"极高 320k","shortLabel":"320k","default":true},
		{"id":"lossless","label":"无损 FLAC","shortLabel":"无损"}
	]`, `
let calls = 0;
export async function stream({ id, quality }) { return { url: "https://example.com/" + id + ".mp3", type: "mp3", quality }; }
export async function qualities() {
  calls++;
  if (calls === 1) throw new Error("transient glitch");
  return [
    { id: "high", bitRate: 320000 },
    { id: "lossless", bitRate: 960000, available: false, reason: "VIP" }
  ];
}
`)
	qs := newTestQualityStreams()
	qs.streams["t1:high"] = &model.AudioStream{URL: "https://stream.test/t1/high", Type: "mp3", Quality: "high", BitRate: 320000}
	w, _ := openWithOnlineQuality(t, dir, "qretry.src", qs)
	w.playback.Play(playback.Songs{Tracks: []*model.Track{{
		Source: "qretry.src", ID: "t1", Title: "Retry Song", Duration: 3 * time.Minute,
	}}}, 0)
	// Let the initial automatic EnsureLoaded fail once.
	w.step(300 * time.Millisecond)

	// Opening the quality menu must retry TrackQualities and show dynamic VIP badge.
	name, ok := hasQualityButton(w)
	if !ok {
		t.Fatalf("expected quality button; texts=%q", w.Texts())
	}
	if err := w.Click(name); err != nil {
		t.Fatalf("click quality button: %v", err)
	}
	w.until(func() bool { return w.HasText("VIP") })
}

func TestQualityMenuLanguageSwitchAndDynamicBitrate(t *testing.T) {
	dir := writeQualityPlugin(t, "qlang.src", `,"qualities":[
		{"id":"standard","label":"标准 128k","shortLabel":"标准","description":"128 kbps MP3"},
		{"id":"high","label":"极高 320k","shortLabel":"320k","description":"320 kbps","default":true}
	]`, `
export async function stream({ id, quality }) { return { url: "https://example.com/" + id + ".mp3", type: "mp3", quality }; }
export async function qualities() {
  const lang = typeof host.language === "function" ? host.language() : "zh-CN";
  const reason = lang.startsWith("en") ? "Members Only" : "仅限会员";
  return [
    { id: "standard", bitRate: 96000 },
    { id: "high", bitRate: 320000, available: false, reason }
  ];
}
`)
	qs := newTestQualityStreams()
	qs.streams["t1:high"] = &model.AudioStream{URL: "https://stream.test/t1/high", Type: "mp3", Quality: "high", BitRate: 320000}
	w, _ := openWithOnlineQuality(t, dir, "qlang.src", qs)
	w.settings.OnLang = append(w.settings.OnLang, func(code string) {
		w.plugins.SetLanguage(code)
		w.content.SetLanguage(code)
	})
	w.playback.Play(playback.Songs{Tracks: []*model.Track{{
		Source: "qlang.src", ID: "t1", Title: "Lang Song", Duration: 3 * time.Minute,
	}}}, 0)
	w.step(300 * time.Millisecond)

	name, ok := hasQualityButton(w)
	if !ok {
		t.Fatalf("expected quality button; texts=%q", w.Texts())
	}
	if err := w.Click(name); err != nil {
		t.Fatalf("click quality button: %v", err)
	}
	// Dynamic 96 kbps must be shown even though manifest description says "128 kbps MP3".
	w.until(func() bool { return w.HasText("仅限会员") && w.HasText("96 kbps") })

	// Switching app language to English must refresh dynamic reason to "Members Only".
	w.settings.SetLang("en")
	w.step(400 * time.Millisecond)
	var enName string
	for _, a := range w.AccessAll() {
		if !a.Offscreen && strings.HasPrefix(a.Name, "Audio Quality") {
			enName = a.Name
			break
		}
	}
	if enName == "" {
		t.Fatalf("expected English quality button; texts=%q", w.Texts())
	}
	if err := w.Click(enName); err != nil {
		t.Fatalf("click English quality button: %v", err)
	}
	w.until(func() bool { return w.HasText("Members Only") })
}

func TestQualityMenuDelegatesFallbackTrackToInstalledSource(t *testing.T) {
	kgDir := writeQualityPlugin(t, "kugou-lite", `,"qualities":[
		{"id":"standard","label":"标准 128k","shortLabel":"标准"},
		{"id":"high","label":"极高 320k","shortLabel":"320k","default":true}
	]`, `
export async function stream({ id, quality }) { return { url: "https://kg.test/" + id + ".mp3", type: "mp3", quality }; }
export async function qualities() {
  return [
    { id: "standard", description: "网易云补源 · 128 kbps" },
    { id: "high", description: "网易云补源 · 320 kbps" }
  ];
}
`)
	neDir := writeQualityPlugin(t, "netease", `,"qualities":[
		{"id":"standard","label":"标准","shortLabel":"标准"},
		{"id":"high","label":"极高","shortLabel":"极高","default":true},
		{"id":"lossless","label":"无损","shortLabel":"无损"},
		{"id":"jymaster","label":"超清母带","shortLabel":"母带"}
	]`, `
export async function stream({ id, quality }) { return { url: "https://ne.test/" + id + ".flac", type: "flac", quality }; }
export async function qualities() {
  return [
    { id: "standard", bitRate: 128000, format: "mp3" },
    { id: "high", bitRate: 320000, format: "mp3" },
    { id: "lossless", bitRate: 960000, format: "flac" },
    { id: "jymaster", bitRate: 2800000, format: "flac" }
  ];
}
`)
	qs := newTestQualityStreams()
	qs.streams["kg1:high"] = &model.AudioStream{URL: "https://ne.test/186016/high", Type: "mp3", Quality: "high", BitRate: 320000}
	qs.streams["kg1:jymaster"] = &model.AudioStream{URL: "https://ne.test/186016/jymaster", Type: "flac", Quality: "jymaster", BitRate: 2800000}
	w, eng := openWithOnlineQuality(t, kgDir, "kugou-lite", qs)
	qs.delegate = func(tr *model.Track) string {
		src, _ := w.content.PlaybackSource(tr)
		return src
	}
	pkg, err := w.plugins.Installer.FromFolder(neDir)
	if err != nil {
		t.Fatalf("from folder netease: %v", err)
	}
	if err := w.plugins.Install(pkg); err != nil {
		t.Fatalf("install netease: %v", err)
	}
	w.settings.SetStreamQuality("kugou-lite", "standard")
	w.step(200 * time.Millisecond)

	w.playback.Play(playback.Songs{Tracks: []*model.Track{{
		Source:   "kugou-lite",
		ID:       "kg1",
		Title:    "Fallback Song",
		Duration: 3 * time.Minute,
		Fallback: &model.TrackRef{Source: "netease", ID: "186016"},
	}}}, 0)
	w.step(300 * time.Millisecond)

	name, ok := hasQualityButton(w)
	if !ok {
		t.Fatalf("expected quality button; texts=%q", w.Texts())
	}
	if err := w.Click(name); err != nil {
		t.Fatalf("click quality button: %v", err)
	}
	// Must show NetEase's full quality tiers (including 超清母带) instead of only 2 anonymous tiers.
	w.until(func() bool { return w.HasText("超清母带") && w.HasText("无损") })

	if err := w.Click("超清母带"); err != nil {
		t.Fatalf("click 超清母带: %v", err)
	}
	w.until(func() bool { return strings.Contains(eng.loaded, "jymaster") })
	w.playback.Handle(player.Event{Kind: player.EventOpened, ID: eng.load})
	w.step(200 * time.Millisecond)

	if got := w.settings.StreamQuality("netease"); got != "jymaster" {
		t.Fatalf("netease quality = %q, want jymaster", got)
	}
	if got := w.settings.StreamQuality("kugou-lite"); got != "standard" {
		t.Fatalf("kugou-lite quality changed to %q, want standard", got)
	}
}
