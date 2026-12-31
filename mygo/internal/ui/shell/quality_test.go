package shell_test

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/qier222/YesPlayMusic/mygo/internal/app/navigation"
	"github.com/qier222/YesPlayMusic/mygo/internal/app/playback"
	"github.com/qier222/YesPlayMusic/mygo/internal/app/settings"
	"github.com/qier222/YesPlayMusic/mygo/internal/cache"
	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/player"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/shell"
)

type testQualityStreams struct {
	resolveAuto func(*model.Track) (*model.AudioStream, error)
	mu          sync.Mutex
	cur         map[string]string
	delegate    func(*model.Track) string
	asked       []string
	streams     map[string]*model.AudioStream
}

func (s *testQualityStreams) PlaybackSource(t *model.Track) string {
	if s.delegate != nil {
		return s.delegate(t)
	}
	return t.Source
}

func (s *testQualityStreams) PreferredQuality(t *model.Track) string {
	return s.QualityOf(s.PlaybackSource(t))
}

func (s *testQualityStreams) ResolveTarget(source, id, quality string) (*model.AudioStream, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked = append(s.asked, source+":"+id+":"+quality)
	if st, ok := s.streams[source+":"+id+":"+quality]; ok {
		return st, nil
	}
	if st, ok := s.streams[id+":"+quality]; ok {
		return st, nil
	}
	return &model.AudioStream{
		URL:     "https://stream.test/" + source + "/" + id + "/" + quality,
		Type:    "flac",
		Quality: quality,
		BitRate: 960000,
		Size:    30 << 20,
	}, nil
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
	if s.resolveAuto != nil {
		return s.resolveAuto(t)
	}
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
	w.settings.Set(settings.AutoBestQuality, false)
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
		{"id":"hires","label":"Hi-Res","shortLabel":"Hi-Res"},
		{"id":"jymaster","label":"超清母带","shortLabel":"母带"}
	]`, `
export async function stream({ id, quality }) { return { url: "https://ne.test/" + id + ".flac", type: "flac", quality }; }
export async function qualities() {
  return [
    { id: "standard", bitRate: 128000, format: "mp3" },
    { id: "high", bitRate: 320000, format: "mp3" },
    { id: "lossless", bitRate: 960000, format: "flac" },
    { id: "hires", bitRate: 1999000, format: "flac" },
    { id: "jymaster", bitRate: 2800000, format: "flac" }
  ];
}
`)
	qs := newTestQualityStreams()
	qs.streams["kg1:high"] = &model.AudioStream{URL: "https://ne.test/186016/high", Type: "mp3", Quality: "high", BitRate: 320000}
	qs.streams["kg1:hires"] = &model.AudioStream{URL: "https://ne.test/186016/hires", Type: "flac", Quality: "hires", BitRate: 1999000}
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
	w.settings.Set(settings.AutoBestQuality, false)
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
	// Must show NetEase's original quality tiers (up to Hi-Res) and hide processed tiers like 超清母带.
	w.until(func() bool { return w.HasText("Hi-Res") && w.HasText("无损") })
	if w.HasText("超清母带") {
		t.Fatal("processed tier 超清母带 must be filtered out of quality menu")
	}

	if err := w.Click("Hi-Res"); err != nil {
		t.Fatalf("click Hi-Res: %v", err)
	}
	w.until(func() bool { return strings.Contains(eng.loaded, "hires") })
	w.playback.Handle(player.Event{Kind: player.EventOpened, ID: eng.load})
	w.step(200 * time.Millisecond)

	if got := w.settings.StreamQuality("netease"); got != "hires" {
		t.Fatalf("netease quality = %q, want hires", got)
	}
	if got := w.settings.StreamQuality("kugou-lite"); got != "standard" {
		t.Fatalf("kugou-lite quality changed to %q, want standard", got)
	}
}

func TestQualityMenuMultiSourceBidirectionalSwitchAndRemember(t *testing.T) {
	writeNamedPlugin := func(id, name, manifestExtra, js string) string {
		t.Helper()
		dir := filepath.Join(t.TempDir(), id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		manifest := `{"id":"` + id + `","name":"` + name + `","version":"1.0.0","main":"index.js"` + manifestExtra + `}`
		if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(manifest), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "index.js"), []byte(js), 0o644); err != nil {
			t.Fatal(err)
		}
		return dir
	}

	kgDir := writeNamedPlugin("kugou-lite", "酷狗音乐 Lite", `,"qualities":[
		{"id":"standard","label":"标准 128k","shortLabel":"标准","default":true},
		{"id":"hires","label":"Hi-Res 无损","shortLabel":"Hi-Res"}
	]`, `
export async function search({ query }) {
  return { tracks: [{ id: "kg1", name: "晴天", artists: [{ name: "周杰伦" }], duration: 269000 }] };
}
export async function stream({ id, quality }) { return { url: "https://kg.test/" + id + "/" + quality, type: "flac", quality }; }
export async function qualities() {
  return [
    { id: "standard", bitRate: 128000, format: "mp3" },
    { id: "hires", bitRate: 2100000, format: "flac" }
  ];
}
`)
	neDir := writeNamedPlugin("netease", "网易云音乐", `,"qualities":[
		{"id":"high","label":"极高","shortLabel":"极高","default":true},
		{"id":"hires","label":"Hi-Res","shortLabel":"Hi-Res"}
	]`, `
export async function search({ query }) {
  return { tracks: [{ id: "186016", name: "晴天", artists: [{ name: "周杰伦" }], duration: 269000 }] };
}
export async function stream({ id, quality }) { return { url: "https://ne.test/" + id + "/" + quality, type: "flac", quality }; }
export async function qualities() {
  return [
    { id: "high", bitRate: 320000, format: "mp3" },
    { id: "hires", bitRate: 2800000, format: "flac" }
  ];
}
`)

	qs := newTestQualityStreams()
	qs.streams["kg1:standard"] = &model.AudioStream{URL: "https://kg.test/kg1/standard", Type: "mp3", Quality: "standard", BitRate: 128000}
	qs.streams["netease:186016:hires"] = &model.AudioStream{URL: "https://ne.test/186016/hires", Type: "flac", Quality: "hires", BitRate: 2800000}
	qs.streams["kugou-lite:kg1:hires"] = &model.AudioStream{URL: "https://kg.test/kg1/hires", Type: "flac", Quality: "hires", BitRate: 2100000}
	qs.streams["186016:high"] = &model.AudioStream{URL: "https://ne.test/186016/high", Type: "mp3", Quality: "high", BitRate: 320000}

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
	w.settings.Set(settings.AutoBestQuality, false)
	w.settings.SetStreamQuality("kugou-lite", "standard")
	w.settings.SetStreamQuality("netease", "high")
	w.step(200 * time.Millisecond)

	// 1. Play a Kugou track and open the quality menu -> discovers NetEase on demand.
	w.playback.Play(playback.Songs{Tracks: []*model.Track{{
		Source:   "kugou-lite",
		ID:       "kg1",
		Title:    "晴天",
		Artists:  []model.ArtistRef{{Name: "周杰伦"}},
		Duration: 269 * time.Second,
	}}}, 0)
	w.step(300 * time.Millisecond)

	name, ok := hasQualityButton(w)
	if !ok {
		t.Fatalf("expected quality button; texts=%q", w.Texts())
	}
	if err := w.Click(name); err != nil {
		t.Fatalf("click quality button: %v", err)
	}
	// Both source headers and NetEase's Hi-Res must appear.
	w.until(func() bool {
		return w.HasText("酷狗音乐 Lite") && w.HasText("网易云音乐") && w.HasText("Hi-Res")
	})

	// 2. Switch to NetEase Hi-Res -> swaps stream, persists per-track override, leaves global preferences intact.
	if err := w.Click("Hi-Res · 网易云音乐"); err != nil {
		t.Fatalf("click NetEase Hi-Res: %v", err)
	}
	w.until(func() bool { return eng.loaded == "https://ne.test/186016/hires" })
	w.playback.Handle(player.Event{Kind: player.EventOpened, ID: eng.load})
	w.step(200 * time.Millisecond)

	choice, ok := w.settings.TrackSource("kugou-lite:kg1")
	if !ok || choice.Source != "netease" || choice.ID != "186016" || choice.Quality != "hires" {
		t.Fatalf("TrackSource = (%+v, %v), want netease/186016/hires", choice, ok)
	}
	if got := w.settings.StreamQuality("kugou-lite"); got != "standard" {
		t.Fatalf("kugou-lite global quality changed to %q", got)
	}
	if got := w.settings.StreamQuality("netease"); got != "high" {
		t.Fatalf("netease global quality changed to %q", got)
	}
	if btnName, ok := hasQualityButton(w); !ok || !strings.Contains(btnName, "网易云音乐") {
		t.Fatalf("expected button tooltip to label 网易云音乐, got %q", btnName)
	}

	// 3. Switch back to Kugou's Hi-Res 无损 -> clears per-track override and updates Kugou preference.
	btnName, _ := hasQualityButton(w)
	if err := w.Click(btnName); err != nil {
		t.Fatalf("reopen quality menu: %v", err)
	}
	w.until(func() bool { return w.HasText("Hi-Res 无损") })
	if err := w.Click("Hi-Res 无损"); err != nil {
		t.Fatalf("click Hi-Res 无损: %v", err)
	}
	w.until(func() bool { return eng.loaded == "https://kg.test/kg1/hires" })
	w.playback.Handle(player.Event{Kind: player.EventOpened, ID: eng.load})
	w.step(200 * time.Millisecond)

	if _, ok := w.settings.TrackSource("kugou-lite:kg1"); ok {
		t.Fatal("expected per-track override cleared when switching back to primary source")
	}
	if got := w.settings.StreamQuality("kugou-lite"); got != "hires" {
		t.Fatalf("kugou-lite quality = %q, want hires", got)
	}

	// 4. Reverse direction: NetEase track discovers Kugou on demand and switches to Kugou Hi-Res 无损.
	w.playback.Play(playback.Songs{Tracks: []*model.Track{{
		Source:   "netease",
		ID:       "186016",
		Title:    "晴天",
		Artists:  []model.ArtistRef{{Name: "周杰伦"}},
		Duration: 269 * time.Second,
	}}}, 0)
	w.step(300 * time.Millisecond)

	btnName, ok = hasQualityButton(w)
	if !ok {
		t.Fatalf("expected quality button for netease track; texts=%q", w.Texts())
	}
	if err := w.Click(btnName); err != nil {
		t.Fatalf("open quality menu for netease track: %v", err)
	}
	w.until(func() bool { return w.HasText("酷狗音乐 Lite") && w.HasText("Hi-Res 无损") })
	if err := w.Click("Hi-Res 无损 · 酷狗音乐 Lite"); err != nil {
		t.Fatalf("click Kugou Hi-Res 无损: %v", err)
	}
	w.until(func() bool { return eng.loaded == "https://kg.test/kg1/hires" })
	w.playback.Handle(player.Event{Kind: player.EventOpened, ID: eng.load})
	w.step(200 * time.Millisecond)

	revChoice, ok := w.settings.TrackSource("netease:186016")
	if !ok || revChoice.Source != "kugou-lite" || revChoice.ID != "kg1" || revChoice.Quality != "hires" {
		t.Fatalf("reverse TrackSource = (%+v, %v), want kugou-lite/kg1/hires", revChoice, ok)
	}
}

func TestQualityMenuAutoBestDefaultsToHighestAcrossPlatformsAndAllowsPinAndReset(t *testing.T) {
	for _, delivered := range []string{"hires", "lossless"} {
		t.Run(delivered, func(t *testing.T) { testQualityMenuAutoReset(t, delivered) })
	}
}

func testQualityMenuAutoReset(t *testing.T, delivered string) {
	writeNamedPlugin := func(id, name, manifestExtra, js string) string {
		t.Helper()
		dir := filepath.Join(t.TempDir(), id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		manifest := `{"id":"` + id + `","name":"` + name + `","version":"1.0.0","main":"index.js"` + manifestExtra + `}`
		if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(manifest), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "index.js"), []byte(js), 0o644); err != nil {
			t.Fatal(err)
		}
		return dir
	}

	kgDir := writeNamedPlugin("kugou-lite", "酷狗音乐 Lite", `,"qualities":[
		{"id":"standard","label":"标准 128k","shortLabel":"标准"},
		{"id":"lossless","label":"无损 FLAC","shortLabel":"无损","default":true}
	]`, `
export async function search() {
  return { tracks: [{ id: "kg1", name: "晴天", artists: [{ name: "周杰伦" }], duration: 269000 }] };
}
export async function stream({ id, quality }) { return { url: "https://kg.test/" + id + "/" + quality, type: "flac", quality }; }
export async function qualities() {
  return [
    { id: "standard", bitRate: 128000, size: 3200000, format: "mp3" },
    { id: "lossless", bitRate: 960000, size: 31000000, format: "flac" }
  ];
}
`)
	neDir := writeNamedPlugin("netease", "网易云音乐", `,"qualities":[
		{"id":"lossless","label":"无损","shortLabel":"无损"},
		{"id":"hires","label":"Hi-Res","shortLabel":"Hi-Res"},
		{"id":"jymaster","label":"超清母带","shortLabel":"母带"}
	]`, `
export async function search() {
  return { tracks: [{ id: "186016", name: "晴天", artists: [{ name: "周杰伦" }], duration: 269000 }] };
}
export async function stream({ id, quality }) { return { url: "https://ne.test/" + id + "/" + quality, type: "flac", quality }; }
export async function qualities() {
  return [
    { id: "lossless", bitRate: 960000, size: 36000000, format: "flac" },
    { id: "hires", bitRate: 1999000, size: 68000000, format: "flac" },
    { id: "jymaster", bitRate: 2800000, size: 95000000, format: "flac" }
  ];
}
`)

	qs := newTestQualityStreams()
	qs.streams["kugou-lite:kg1:lossless"] = &model.AudioStream{URL: "https://kg.test/kg1/lossless", Type: "flac", Quality: "lossless", BitRate: 960000, Size: 31000000}
	qs.streams["netease:186016:lossless"] = &model.AudioStream{URL: "https://ne.test/186016/lossless", Type: "flac", Quality: "lossless", BitRate: 960000, Size: 36000000}
	qs.streams["netease:186016:hires"] = &model.AudioStream{URL: "https://ne.test/186016/hires", Type: "flac", Quality: "hires", BitRate: 1999000, Size: 68000000}

	w, eng := openWithOnlineQuality(t, kgDir, "kugou-lite", qs)
	// AutoBestQuality must default to ON.
	if !w.settings.On(settings.AutoBestQuality) {
		t.Fatal("expected AutoBestQuality default ON")
	}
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
	w.step(200 * time.Millisecond)

	// Play a Kugou track; open menu -> shows 自动最高音质, pin Kugou 无损 FLAC, then reset to 自动最高音质 -> switches to NetEase Hi-Res (excluding 超清母带)!
	w.playback.Play(playback.Songs{Tracks: []*model.Track{{
		Source:   "kugou-lite",
		ID:       "kg1",
		Title:    "晴天",
		Artists:  []model.ArtistRef{{Name: "周杰伦"}},
		Duration: 269 * time.Second,
	}}}, 0)
	w.step(300 * time.Millisecond)

	name, ok := hasQualityButton(w)
	if !ok {
		t.Fatalf("expected quality button; texts=%q", w.Texts())
	}
	if err := w.Click(name); err != nil {
		t.Fatalf("open quality menu: %v", err)
	}
	w.until(func() bool {
		return w.HasText("自动最高音质") && w.HasText("无损 FLAC") && w.HasText("Hi-Res")
	})
	if w.HasText("超清母带") {
		t.Fatal("processed tier 超清母带 must not appear in AutoBest quality menu")
	}

	// Pinning Kugou 无损 FLAC while AutoBestQuality is ON stores a per-track override without turning AutoBestQuality off.
	if err := w.Click("无损 FLAC"); err != nil {
		t.Fatalf("click 无损 FLAC: %v", err)
	}
	w.until(func() bool { return eng.loaded == "https://kg.test/kg1/lossless" })
	w.playback.Handle(player.Event{Kind: player.EventOpened, ID: eng.load})
	w.step(200 * time.Millisecond)

	if !w.settings.On(settings.AutoBestQuality) {
		t.Fatal("pinning one track must keep AutoBestQuality enabled")
	}
	pin, ok := w.settings.TrackSource("kugou-lite:kg1")
	if !ok || pin.Source != "kugou-lite" || pin.Quality != "lossless" {
		t.Fatalf("pin = (%+v, %v), want kugou-lite/lossless", pin, ok)
	}

	// The automatic resolver can choose a different tier after discovery.
	// A direct manual open of the first catalog choice would skip that step.
	qs.resolveAuto = func(tr *model.Track) (*model.AudioStream, error) {
		src, id, q, ok := w.content.ResolveBestTarget(tr)
		if !ok || src != "netease" || id != "186016" || q != "hires" {
			t.Errorf("unexpected first choice %s %s %s", src, id, q)
		}
		return qs.ResolveTarget(src, id, delivered)
	}
	name, _ = hasQualityButton(w)
	if err := w.Click(name); err != nil {
		t.Fatalf("reopen quality menu: %v", err)
	}
	w.until(func() bool { return w.HasText("自动最高音质") })
	if err := w.Click("自动最高音质"); err != nil {
		t.Fatalf("click 自动最高音质: %v", err)
	}
	w.until(func() bool { return eng.loaded == "https://ne.test/186016/"+delivered })
	w.playback.Handle(player.Event{Kind: player.EventOpened, ID: eng.load})
	w.step(200 * time.Millisecond)

	if got := w.playback.Stream().Peek(); got.Source != "netease" || got.Quality != delivered {
		t.Fatalf("wrong stream after auto switch: %+v", got)
	}
	if _, ok := w.settings.TrackSource("kugou-lite:kg1"); ok {
		t.Fatal("expected per-track pin cleared after clicking 自动最高音质")
	}
}

func TestAddToPlaylistMenuOffersExternalAcceptingSources(t *testing.T) {
	kgDir := filepath.Join(t.TempDir(), "kugou-lite")
	if err := os.MkdirAll(kgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(kgDir, "plugin.json"), []byte(`{
		"id":"kugou-lite","name":"酷狗音乐 Lite","version":"1.0.0","main":"index.js",
		"acceptExternalTracks":true
	}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(kgDir, "index.js"), []byte(`
let added = [];
export function playlists() {
  return [{ id: "kg_pl_1", name: "ACG", mine: true, fixed: false }];
}
export function playlist({ id }) {
  return { id, name: "ACG", tracks: added };
}
export function addToPlaylist({ id, trackIds, externalTracks }) {
  for (const e of externalTracks || []) {
    added.push({
      id: e.source + ":" + e.id,
      name: e.name,
      artists: (e.artists || []).map((n) => ({ name: n })),
      album: { name: e.album || "", imageUrl: e.imageUrl || "" },
      duration: e.duration || 0,
    });
  }
}
export function search() { return { tracks: [] }; }
export function stream() { return { url: "https://kg.test/1.mp3", type: "mp3" }; }
`), 0o644); err != nil {
		t.Fatal(err)
	}

	neDir := filepath.Join(t.TempDir(), "netease")
	if err := os.MkdirAll(neDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(neDir, "plugin.json"), []byte(`{
		"id":"netease","name":"网易云音乐","version":"1.0.0","main":"index.js"
	}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(neDir, "index.js"), []byte(`
export function playlists() {
  return [{ id: "other_pl", name: "我的云歌单", mine: true, fixed: false }];
}
export function playlist({ id }) {
  return {
    id,
    name: "别的歌单",
    tracks: [{
      id: "186016",
      name: "晴天",
      artists: [{ id: "6452", name: "周杰伦" }],
      album: { id: "18905", name: "叶惠美", imageUrl: "https://p1.music.126.net/qingtian.jpg" },
      duration: 269000
    }]
  };
}
export function addToPlaylist() {}
export function search() { return { tracks: [] }; }
export function stream({ id }) { return { url: "https://ne.test/" + id + ".mp3", type: "mp3" }; }
`), 0o644); err != nil {
		t.Fatal(err)
	}

	w := openSources(t)
	pkgKG, err := w.plugins.Installer.FromFolder(kgDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.plugins.Install(pkgKG); err != nil {
		t.Fatal(err)
	}
	pkgNE, err := w.plugins.Installer.FromFolder(neDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.plugins.Install(pkgNE); err != nil {
		t.Fatal(err)
	}
	w.use("netease")
	w.step(200 * time.Millisecond)

	// Open a NetEase playlist containing "晴天", right-click it, open "添加到歌单",
	// verify both source section headers and plain playlist names appear, then click "ACG".
	w.app.Navigation.Go(navigation.Route{Page: navigation.Playlist, ID: "other_pl", Source: "netease"})
	w.waitFor("晴天")
	w.rightClick("晴天")
	w.choose("添加到歌单")
	w.until(func() bool {
		return w.HasText("网易云音乐") && w.HasText("我的云歌单") &&
			w.HasText("酷狗音乐 Lite") && w.HasText("ACG") && !w.HasText("ACG · 酷狗音乐 Lite")
	})
	w.requirePlaylistState("我的云歌单", true)
	w.requirePlaylistState("ACG", false)
	w.choose("ACG")
	w.until(func() bool { return w.HasText("ACG") && strings.Contains(strings.Join(w.Texts(), " "), "已添加到") })
	detail, err := w.plugins.Plugin("kugou-lite").Playlist("kg_pl_1")
	if err != nil {
		t.Fatalf("read kugou playlist: %v", err)
	}
	if len(detail.Tracks) != 1 {
		t.Fatalf("kugou playlist tracks = %+v, want 1 track", detail.Tracks)
	}
	got := detail.Tracks[0]
	if got.ID != "netease:186016" || got.Title != "晴天" || got.ArtistNames() != "周杰伦" ||
		got.Album.Name != "叶惠美" || got.Cover != "https://p1.music.126.net/qingtian.jpg" || got.Duration != 269*time.Second {
		t.Fatalf("received external track = %+v", got)
	}
	w.rightClick("晴天")
	w.choose("添加到歌单")
	w.requirePlaylistState("ACG", true)
}

func (w *window) requirePlaylistState(name string, existing bool) {
	w.t.Helper()
	w.until(func() bool {
		for _, item := range w.AccessAll() {
			if item.Role == ui.RoleMenuItem && item.Name == name && item.Disabled == existing && (!existing || item.Description == "已存在歌曲" && w.HasText("已存在歌曲")) {
				return true
			}
		}
		return false
	})
}

func TestMultiSourceSearchShowsAllSourcesWithBadgesAndCrossSourceAdd(t *testing.T) {
	kgDir := filepath.Join(t.TempDir(), "kugou-lite")
	if err := os.MkdirAll(kgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(kgDir, "plugin.json"), []byte(`{
		"id":"kugou-lite","name":"酷狗音乐 Lite","version":"1.0.0","main":"index.js",
		"acceptExternalTracks":true
	}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(kgDir, "index.js"), []byte(`
let added = [];
export function playlists() {
  return [{ id: "kg_pl_1", name: "ACG", mine: true, fixed: false }];
}
export function playlist({ id }) {
  return { id, name: "ACG", tracks: added };
}
export function addToPlaylist({ id, trackIds, externalTracks }) {
  for (const tid of trackIds || []) {
    added.push({ id: tid, name: "kg:" + tid });
  }
  for (const e of externalTracks || []) {
    added.push({ id: e.source + ":" + e.id, name: e.name });
  }
}
export function search({ query }) {
  return { tracks: [{
    id: "kg_unavail_1",
    name: "酷狗无版权歌",
    artists: [{ name: "歌手甲" }],
    duration: 210000,
    unavailable: true
  }] };
}
export function stream() { return { url: "https://kg.test/1.mp3", type: "mp3" }; }
`), 0o644); err != nil {
		t.Fatal(err)
	}

	neDir := filepath.Join(t.TempDir(), "netease")
	if err := os.MkdirAll(neDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(neDir, "plugin.json"), []byte(`{
		"id":"netease","name":"网易云音乐","version":"1.0.0","main":"index.js"
	}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(neDir, "index.js"), []byte(`
export function playlists() {
  return [{ id: "ne_pl_1", name: "我的云歌单", mine: true, fixed: false }];
}
export function addToPlaylist() {}
export function search({ query }) {
  return { tracks: [{
    id: "837937",
    name: "仅网易云有的歌",
    artists: [{ name: "歌手乙" }],
    album: { name: "专辑乙", imageUrl: "https://p1.music.126.net/b.jpg" },
    duration: 194000
  }] };
}
export function stream({ id }) { return { url: "https://ne.test/" + id + ".mp3", type: "mp3" }; }
`), 0o644); err != nil {
		t.Fatal(err)
	}

	w := openSources(t)
	for _, dir := range []string{kgDir, neDir} {
		pkg, err := w.plugins.Installer.FromFolder(dir)
		if err != nil {
			t.Fatal(err)
		}
		if err := w.plugins.Install(pkg); err != nil {
			t.Fatal(err)
		}
	}
	// Active source is Kugou.
	w.use("kugou-lite")
	w.step(200 * time.Millisecond)

	// Open Search and type a query: results from BOTH Kugou (even unavailable!) and NetEase appear with source badges.
	w.app.Navigation.Go(navigation.Route{Page: navigation.Search})
	w.step(200 * time.Millisecond)
	w.Type("歌")
	w.until(func() bool {
		return w.HasText("酷狗无版权歌") && w.HasText("仅网易云有的歌") &&
			w.HasText("酷狗音乐 Lite") && w.HasText("网易云音乐")
	})

	// Right-click the NetEase-only song right inside Kugou mode's search results and add it into Kugou's "ACG" playlist!
	w.rightClick("仅网易云有的歌")
	w.choose("添加到歌单")
	w.until(func() bool { return w.HasText("我的云歌单") && w.HasText("ACG") })
	w.requirePlaylistState("ACG", false)
	w.choose("ACG")
	w.until(func() bool { return strings.Contains(strings.Join(w.Texts(), " "), "已添加到") })

	// Right-click the uncopyrighted Kugou song and add it into Kugou's "ACG" playlist as well!
	w.rightClick("酷狗无版权歌")
	w.choose("添加到歌单")
	w.until(func() bool { return w.HasText("ACG") })
	w.requirePlaylistState("ACG", false)
	w.choose("ACG")
	w.until(func() bool {
		detail, err := w.plugins.Plugin("kugou-lite").Playlist("kg_pl_1")
		return err == nil && len(detail.Tracks) == 2
	})
	detail, err := w.plugins.Plugin("kugou-lite").Playlist("kg_pl_1")
	if err != nil {
		t.Fatal(err)
	}
	if detail.Tracks[0].ID != "netease:837937" || detail.Tracks[1].ID != "kg_unavail_1" {
		t.Fatalf("kugou playlist tracks = %+v", detail.Tracks)
	}
}

func TestNowPlayingShowsAlbumLinkTrackStatsAndDelegatedComments(t *testing.T) {
	kgDir := filepath.Join(t.TempDir(), "kugou-lite")
	if err := os.MkdirAll(kgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(kgDir, "plugin.json"), []byte(`{
		"id":"kugou-lite","name":"酷狗音乐 Lite","version":"1.0.0","main":"index.js"
	}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(kgDir, "index.js"), []byte(`
export function stream() { return { url: "https://kg.test/1.mp3", type: "mp3" }; }
export function album({ id }) { return { album: { id, name: "叶惠美", artists: [{ id: "kg_jay", name: "周杰伦" }], description: "酷狗专辑简介" }, tracks: [] }; }
export function search({ query, kind }) {
  if (kind === "albums") {
    return { albums: [{ id: "kg_al_18905", name: "叶惠美", artists: [{ name: "周杰伦" }], released: "2003-07-31" }] };
  }
  if (kind === "artists") {
    return { artists: [{ id: "kg_jay", name: "周杰伦" }] };
  }
  return { tracks: [] };
}
export function artist({ id }) {
  return {
    artist: { id, name: "周杰伦", description: "酷狗歌手简介：周杰伦创作才子。" },
    tracks: [],
    albums: []
  };
}
export function albumComments({ id, sort }) {
  if (sort !== "hot") return { comments: [{ id: "ac1", text: "wrong album sort" }] };
  return {
    more: false,
    comments: [{ id: "ac1", user: { name: "酷狗专辑乐迷" }, text: "这是酷狗平台的专辑评论", likes: 66, time: 1700000000000 }]
  };
}
export function comments({ id, sort }) {
  if (sort !== "hot") return { comments: [{ id: "c1", text: "wrong track sort" }] };
  return {
    total: 520,
    more: false,
    comments: [{ id: "c_rec", user: { name: "酷狗热评" }, text: "这是酷狗平台的评论", likes: 88, time: 1700000000000 }]
  };
}
`), 0o644); err != nil {
		t.Fatal(err)
	}

	neDir := filepath.Join(t.TempDir(), "netease")
	if err := os.MkdirAll(neDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(neDir, "plugin.json"), []byte(`{
		"id":"netease","name":"网易云音乐","version":"1.0.0","main":"index.js"
	}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(neDir, "index.js"), []byte(`
export function stream() { return { url: "https://ne.test/186016.mp3", type: "mp3" }; }
export function album({ id }) {
  return {
    album: {
      id,
      name: "叶惠美",
      artists: [{ id: "6452", name: "周杰伦" }],
      released: "2003-07-31",
      description: "2003年发行的经典专辑介绍"
    },
    tracks: []
  };
}
export function artist({ id }) {
  return {
    artist: { id, name: "周杰伦", description: "周杰伦，华语流行乐男歌手与音乐人。" },
    tracks: [],
    albums: []
  };
}
export function comments({ id, sort }) {
  if (sort === "recommend") {
    return {
      total: 714706,
      more: false,
      sorts: ["recommend", "hot", "new"],
      comments: [{ id: "c_rec", user: { name: "推荐用户" }, text: "这是网易云推荐评论", likes: 999, time: 1700000000000 }]
    };
  }
  return {
    total: 714706,
    more: false,
    sorts: ["recommend", "hot", "new"],
    comments: [{
      id: "c1",
      user: { name: "热评用户" },
      text: "这是一条热评",
      images: ["https://p1.music.126.net/comment-test.jpg"],
      likes: 122576,
      replyCount: 352,
      time: 1700000000000
    }]
  };
}
export function commentReplies({ id, commentId }) {
  return {
    total: 352,
    more: false,
    comments: [
      { id: "r1", user: { name: "回复者A" }, text: "一级楼层回复", likes: 478, time: 1700000001000 },
      { id: "r2", user: { name: "回复者B" }, text: "回复的回复内容", likes: 12, time: 1700000002000, replyTo: { id: "r1", user: { name: "回复者A" }, text: "一级楼层回复" } }
    ]
  };
}
export function albumComments({ id, sort, cursor }) {
  if (sort === "recommend") return {
    total: 5110, sorts: ["recommend", "hot", "new"],
    comments: [{ id: "ac1", text: "网易云专辑推荐评论" }]
  };
  if (cursor === "p2|alHot#20") {
    return {
      total: 5110,
      more: false,
      sorts: ["recommend", "hot", "new"],
      comments: [{ id: "ac2", user: { name: "专辑二页" }, text: "专辑第二页热评", likes: 42, time: 1700000000000 }]
    };
  }
  return {
    total: 5110,
    more: true,
    cursor: "p2|alHot#20",
    sorts: ["recommend", "hot", "new"],
    comments: [{ id: "ac1", user: { name: "专辑乐迷" }, text: "经典专辑评论", likes: 888, replyCount: 15, time: 1700000000000 }]
  };
}
export function albumCommentReplies({ id, commentId }) {
  return {
    total: 15,
    more: false,
    comments: [
      { id: "ar1", user: { name: "专辑回复甲" }, text: "专辑一级回复", likes: 11, time: 1700000001000 },
      { id: "ar2", user: { name: "专辑回复乙" }, text: "专辑二级回复", likes: 3, time: 1700000002000, replyTo: { id: "ar1", user: { name: "专辑回复甲" }, text: "专辑一级回复" } }
    ]
  };
}
export function trackStats({ id }) {
  return { likes: 6843436, comments: 714706 };
}
`), 0o644); err != nil {
		t.Fatal(err)
	}

	qs := newTestQualityStreams()
	w, _ := openWithOnlineQuality(t, kgDir, "kugou-lite", qs)
	pkgNE, err := w.plugins.Installer.FromFolder(neDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.plugins.Install(pkgNE); err != nil {
		t.Fatal(err)
	}
	w.step(200 * time.Millisecond)

	// Play a Kugou track with Album info and Fallback to NetEase:
	// Now Playing must show the clickable album name ("叶惠美"), track likes count ("684 万"),
	// comments tab with count ("71 万"), NetEase comments + floor replies + platform switcher!
	w.playback.Play(playback.Songs{Tracks: []*model.Track{{
		Source:   "kugou-lite",
		ID:       "kg_ext_1",
		Title:    "晴天",
		Artists:  []model.ArtistRef{{ID: "6452", Name: "周杰伦"}},
		Album:    model.AlbumRef{ID: "18905", Name: "叶惠美"},
		Duration: 269 * time.Second,
		Fallback: &model.TrackRef{Source: "netease", ID: "186016"},
	}}}, 0)
	w.step(200 * time.Millisecond)

	w.app.Navigation.OpenNowPlaying(navigation.Lyrics)
	w.until(func() bool {
		_, hasCommentsBtn := w.shown("评论")
		return w.HasText("叶惠美") && hasCommentsBtn && w.HasText("71 万") && w.HasText("684 万")
	})

	// Open Comments tab -> NetEase hot comment, 推荐 sort tab, and 展开 352 条回复 appear.
	if err := w.Click("评论"); err != nil {
		t.Fatalf("click comments tab: %v", err)
	}
	w.step(500 * time.Millisecond)
	w.until(func() bool {
		_, hasImg := w.shown("评论图片")
		return w.HasText("这是一条热评") && hasImg && w.HasText("12 万") && w.HasText("推荐") &&
			w.HasText("展开 352 条回复") && w.HasText("网易云音乐") && w.HasText("酷狗音乐 Lite")
	})
	w.step(400 * time.Millisecond)

	// Clicking a comment image thumbnail opens the full-size preview lightbox.
	if err := w.Click("评论图片"); err != nil {
		t.Fatalf("click comment image: %v", err)
	}
	w.until(func() bool {
		_, open := w.shown("封面预览")
		return open
	})
	if err := w.Click("关闭"); err != nil {
		t.Fatalf("close comment image preview: %v", err)
	}
	w.until(func() bool {
		_, open := w.shown("封面预览")
		return !open
	})

	// Expand floor replies -> both level-1 reply and nested reply-to-reply ("▸ @回复者A") appear.
	if err := w.Click("展开 352 条回复"); err != nil {
		t.Fatalf("click expand replies: %v", err)
	}
	w.until(func() bool {
		return w.HasText("一级楼层回复") && w.HasText("回复的回复内容") && w.HasText("▸ @回复者A")
	})

	// Switch to 推荐 sort tab -> NetEase recommended comments appear.
	if err := w.Click("推荐"); err != nil {
		t.Fatalf("click 推荐 tab: %v", err)
	}
	w.until(func() bool { return w.HasText("这是网易云推荐评论") })

	// Switch comment platform to 酷狗音乐 Lite -> Kugou comments appear!
	if err := w.Click("酷狗音乐 Lite"); err != nil {
		t.Fatalf("click 酷狗音乐 Lite comment pill: %v", err)
	}
	w.until(func() bool { return w.HasText("这是酷狗平台的评论") || w.HasText("wrong track sort") })
	if w.HasText("wrong track sort") || w.HasText("这是网易云推荐评论") {
		t.Error("track comments leaked the previous platform's order or rows")
	}
	if err := w.Click("网易云音乐"); err != nil {
		t.Fatal(err)
	}
	w.until(func() bool { return w.HasText("这是网易云推荐评论") })

	// Clicking the view-album button beside the selectable album name closes Now Playing and navigates to the fallback NetEase Album page.
	if err := w.Click("查看专辑"); err != nil {
		t.Fatalf("click view-album button: %v", err)
	}
	w.until(func() bool {
		r := w.app.Navigation.Route().Peek()
		return !w.app.Navigation.NowPlaying().Peek() && r.Page == navigation.Album && r.ID == "18905" && r.Source == "netease"
	})

	// On the Album page, verify album intro appears AND can switch between NetEase and Kugou!
	w.until(func() bool {
		return w.HasText("曲目") && w.HasText("评论") && w.HasText("专辑介绍") &&
			w.HasText("2003年发行的经典专辑介绍") && w.HasText("酷狗音乐 Lite")
	})
	if err := w.Click("酷狗音乐 Lite"); err != nil {
		t.Fatalf("switch album intro to Kugou: %v", err)
	}
	w.until(func() bool { return w.HasText("酷狗专辑简介") })
	if err := w.Click("评论"); err != nil {
		t.Fatalf("click album comments tab: %v", err)
	}
	w.step(400 * time.Millisecond)
	w.until(func() bool {
		return w.HasText("经典专辑评论") && w.HasText("专辑第二页热评") && w.HasText("展开 15 条回复") &&
			w.HasText("网易云音乐") && w.HasText("酷狗音乐 Lite")
	})
	if err := w.Click("展开 15 条回复"); err != nil {
		t.Fatalf("click expand album replies: %v", err)
	}
	w.until(func() bool {
		return w.HasText("专辑一级回复") && w.HasText("专辑二级回复") && w.HasText("▸ @专辑回复甲")
	})
	if err := w.Click("推荐"); err != nil {
		t.Fatal(err)
	}
	w.until(func() bool { return w.HasText("网易云专辑推荐评论") })
	if err := w.Click("酷狗音乐 Lite"); err != nil {
		t.Fatalf("switch album comments to Kugou: %v", err)
	}
	w.until(func() bool { return w.HasText("这是酷狗平台的专辑评论") || w.HasText("wrong album sort") })
	if w.HasText("wrong album sort") || w.HasText("网易云专辑推荐评论") {
		t.Error("album comments leaked the previous platform's order or rows")
	}
	if w.HasText("5110 条评论") {
		t.Error("an album source without a count inherited the previous source's total")
	}
	if err := w.Click("网易云音乐"); err != nil {
		t.Fatal(err)
	}
	w.until(func() bool { return w.HasText("网易云专辑推荐评论") })

	// Navigate to Artist page and verify Artist bio can also switch between NetEase and Kugou!
	w.app.Navigation.Go(navigation.Route{Page: navigation.Artist, ID: "6452", Source: "netease"})
	w.step(500 * time.Millisecond)
	w.until(func() bool {
		return w.HasText("歌手介绍") && w.HasText("周杰伦，华语流行乐男歌手与音乐人。") && w.HasText("酷狗音乐 Lite")
	})
	if err := w.Click("酷狗音乐 Lite"); err != nil {
		t.Fatalf("switch artist bio to Kugou: %v", err)
	}
	w.until(func() bool { return w.HasText("酷狗歌手简介：周杰伦创作才子。") })
}

func TestApproximateMatchNoticeInQualityAndComments(t *testing.T) {
	type route struct{ source, name, prefix string }
	routes := []route{{"kugou-lite", "酷狗音乐 Lite", ""}, {"netease", "网易云音乐", ""}, {"multisource", "小林 QQ", "qq:"}, {"multisource", "小林网易云", "netease:"}}
	for _, from := range routes {
		for _, to := range routes {
			// The quality menu shows one section per plugin.
			if from.source == to.source {
				continue
			}
			t.Run(from.name+"-to-"+to.name, func(t *testing.T) {
				checkApproximateNotice(t, from.source, from.name, from.prefix, to.source, to.name, to.prefix)
			})
		}
	}
}

func checkApproximateNotice(t *testing.T, origin, originName, originPrefix, dest, destName, destPrefix string) {
	t.Helper()
	baseDir := filepath.Join(t.TempDir(), origin)
	if err := os.MkdirAll(baseDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(baseDir, "plugin.json"), []byte(`{
		"id":"`+origin+`","name":"`+originName+`","version":"1.0.0","main":"index.js",
		"qualities":[{"id":"standard","label":"标准 128k","shortLabel":"标准"},{"id":"lossless","label":"无损 FLAC","shortLabel":"无损"}]
	}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(baseDir, "index.js"), []byte(`
export function qualities() { return [{ id: "lossless", bitRate: 960000, size: 22000000 }]; }
export function stream() { return { url: "https://kg.test/rust.flac", type: "flac", quality: "lossless" }; }
export function comments() {
  return { total: 377, more: false, comments: [{ id: "kg1", user: { name: "酷狗听众" }, text: "原始音源评论", likes: 10, time: 1700000000000 }] };
}
`), 0o644); err != nil {
		t.Fatal(err)
	}

	altDir := filepath.Join(t.TempDir(), dest)
	if err := os.MkdirAll(altDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(altDir, "plugin.json"), []byte(`{
		"id":"`+dest+`","name":"`+destName+`","version":"1.0.0","main":"index.js",
		"qualities":[{"id":"standard","label":"标准 128k","shortLabel":"标准"},{"id":"lossless","label":"无损 FLAC","shortLabel":"无损"}]
	}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(altDir, "index.js"), []byte(`
export function search() {
  return { tracks: [{
    id: "`+destPrefix+`2725203198",
    name: "未锈的夏天（《龙族》楚子航&夏弥角色主题曲）",
    artists: [{ name: "玉淩" }],
    album: { name: "未锈的夏天（《龙族》楚子航&夏弥角色主题曲）" },
    duration: 172000
  }] };
}
export function qualities() { return [{ id: "lossless", bitRate: 960000, size: 20000000 }]; }
export function stream() { return { url: "https://ne.test/2725203198.flac", type: "flac", quality: "lossless" }; }
export function comments() {
  return { total: 12, more: false, sorts: ["recommend", "hot", "new"], comments: [{ id: "ne1", user: { name: "网易云听众" }, text: "候选音源评论", likes: 5, time: 1700000000000 }] };
}
`), 0o644); err != nil {
		t.Fatal(err)
	}

	qs := newTestQualityStreams()
	w, eng := openWithOnlineQuality(t, baseDir, origin, qs)
	altPlugin, err := w.plugins.Installer.FromFolder(altDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.plugins.Install(altPlugin); err != nil {
		t.Fatal(err)
	}
	if dest == "multisource" {
		if err := w.plugins.Plugin(dest).SetSetting("searchMode", strings.TrimSuffix(destPrefix, ":")); err != nil {
			t.Fatal(err)
		}
	}
	// An unrelated source failing should only retry that source.
	bad := writeQualityPlugin(t, "offline", "", `export function search(){throw Error("offline")} export function stream(){}`)
	pkg, err := w.plugins.Installer.FromFolder(bad)
	if err != nil {
		t.Fatal(err)
	}
	if err = w.plugins.Install(pkg); err != nil {
		t.Fatal(err)
	}
	w.step(200 * time.Millisecond)

	w.playback.Play(playback.Songs{Tracks: []*model.Track{{
		Source:   origin,
		ID:       originPrefix + "kg_rust",
		Title:    "未锈的夏天",
		Artists:  []model.ArtistRef{{Name: "SaKy"}},
		Album:    model.AlbumRef{ID: "al_kg", Name: "龙族：卡塞尔之门 OST"},
		Duration: 171 * time.Second,
	}}}, 0)
	w.step(200 * time.Millisecond)

	// Open the quality popover: The alternative matched only by Tier 1 (title + duration),
	// so the popover must show the "近似匹配" badge and candidate summary.
	qBtn, ok := hasQualityButton(w)
	if !ok {
		t.Fatalf("expected quality button; texts=%q", w.Texts())
	}
	if err := w.Click(qBtn); err != nil {
		t.Fatalf("open quality popover: %v", err)
	}
	w.until(func() bool {
		return w.HasText(destName) && w.HasText("近似匹配") && w.HasText("歌手署名不同") &&
			w.HasText("玉淩 · 未锈的夏天（《龙族》楚子航&夏弥角色主题曲）")
	})

	w.until(func() bool { return !w.HasText("正在查找其他音源…") })
	// A provider change must not drop the warning or flash a new search.
	for _, step := range []struct{ label, source string }{{"无损 FLAC · " + destName, dest}, {"无损 FLAC", origin}} {
		if err := w.Click(step.label); err != nil {
			t.Fatal(err)
		}
		w.until(func() bool { return strings.Contains(eng.loaded, "/"+step.source+"/") })
		w.playback.Handle(player.Event{Kind: player.EventOpened, ID: eng.load})
		w.step(200 * time.Millisecond)
		qBtn, _ = hasQualityButton(w)
		if err := w.Click(qBtn); err != nil {
			t.Fatal(err)
		}
		w.step(60 * time.Millisecond)
		if !w.HasText("近似匹配") || !w.HasText("歌手署名不同") || !w.HasText(destName) {
			t.Errorf("lost warning after selecting %s: %q", step.source, w.Texts())
		}
		w.until(func() bool { return !w.HasText("正在查找其他音源…") })
	}
	// Close popover, then open Now Playing -> Comments -> switch to the alternative: must
	// show the compact "近似匹配" + "匹配自：..." notice above the comments.
	_ = w.Click(qBtn)
	w.step(200 * time.Millisecond)
	w.app.Navigation.OpenNowPlaying(navigation.Comments)
	w.step(500 * time.Millisecond)
	w.until(func() bool { return w.HasText("原始音源评论") && w.HasText(destName) })
	if err := w.Click(destName); err != nil {
		t.Fatalf("switch to alternative comments: %v", err)
	}
	w.until(func() bool {
		return w.HasText("候选音源评论") && w.HasText("近似匹配") &&
			w.HasText("匹配自：玉淩 · 未锈的夏天（《龙族》楚子航&夏弥角色主题曲）")
	})
}

func TestAutoBestKeepsPlayableOptionWhenStreamExceedsCatalog(t *testing.T) {
	dir := writeQualityPlugin(t, "qbest.src", `,"qualities":[
		{"id":"lossless","label":"无损 FLAC","shortLabel":"无损","description":"16-bit FLAC","default":true},
		{"id":"hires","label":"Hi-Res 无损","shortLabel":"Hi-Res"}
	]`, `
export function stream({ id, quality }) {
  if (quality !== "lossless") throw new Error("unexpected quality");
  return { url: "https://stream.test/" + id, type: "flac", quality: "hires", bitRate: 1702000, sampleRate: 48000, bitDepth: 24 };
}
export function qualities() {
  return [
    { id: "lossless", bitRate: 1709000, size: 52428800, format: "flac" },
    { id: "hires", available: false, reason: "此歌曲暂无" }
  ];
}`)
	qs := newTestQualityStreams()
	w, _ := openWithOnlineQuality(t, dir, "qbest.src", qs)
	track := &model.Track{Source: "qbest.src", ID: "t1", Title: "Higher Resolution", Duration: 244 * time.Second}
	src, id, q, ok := w.content.ResolveBestTarget(track)
	if !ok || q != "lossless" {
		t.Fatalf("auto-best chose %q, want lossless", q)
	}
	st, err := w.content.Stream(src, id, q)
	if err != nil {
		t.Fatal(err)
	}
	qs.cur[src] = q
	qs.streams[id+":"+q] = st
	w.playback.Play(playback.Songs{Tracks: []*model.Track{track}}, 0)
	w.step(300 * time.Millisecond)
	name, _ := hasQualityButton(w)
	if err := w.Click(name); err != nil {
		t.Fatal(err)
	}
	w.until(func() bool { return w.HasText("此歌曲暂无") && w.HasText("1702 kbps") })
	w.step(300 * time.Millisecond)
	if name, _ := hasQualityButton(w); !strings.Contains(name, "无损 FLAC") {
		t.Errorf("button = %q, want the available lossless option", name)
	}
	if !w.HasText("24-bit / 48 kHz · 1702 kbps") || w.HasText("16-bit FLAC") || w.HasText("1709 kbps") {
		t.Errorf("expected only measured specs on the playing option: %q", w.Texts())
	}
	if w.HasText("已回落至") || !w.HasText("自动最高音质") {
		t.Errorf("unexpected quality status: %q", w.Texts())
	}
	if info := w.playback.Stream().Peek(); info.Requested != "lossless" || info.Quality != "hires" {
		t.Errorf("stream metadata changed: %+v", info)
	}
	if !w.HasText("≈50 MiB") {
		t.Errorf("catalog size must be marked as estimated: %q", w.Texts())
	}
	w.content.ObserveAudio(w.content.Space(src)+"/"+q+"/"+id, cache.AudioFacts{
		Size: 51905883, SampleRate: 48000, BitDepth: 24, BitRate: 1702000,
	})
	w.until(func() bool { return w.HasText("24-bit / 48 kHz · 1702 kbps · 49.5 MiB") })
	if w.HasText("≈50 MiB") || w.HasText("已回落至") || !w.HasText("此歌曲暂无") {
		t.Errorf("stale size or incorrect tier: %q", w.Texts())
	}
}

func TestAddToPlaylistMenuKeepsTheOnlyPlaylistAndRejectsNoOp(t *testing.T) {
	w := openSources(t)
	w.addSource("mine", `
 let calls=0;
 export function playlists(){return [{id:"only",name:"唯一的歌单",mine:true}];}
 export function playlist({id}){return {id,name:"唯一的歌单",mine:true,tracks:[{id:"one",name:"已有的歌"}]};}
 export function addToPlaylist(){ calls++; }
 export function search(){return {tracks:[{id:"two",name:"新歌"}]};}
 export function stream(){return {url:"https://test.invalid/mock"};}
 `)
	w.use("mine")
	w.app.Navigation.Go(navigation.Route{Page: navigation.Playlist, ID: "only", Source: "mine"})
	w.waitFor("已有的歌")
	w.rightClick("已有的歌")
	w.choose("添加到歌单")
	w.requirePlaylistState("唯一的歌单", true)
	w.Key(0, ui.KeyEscape)
	w.step(300 * time.Millisecond)
	w.Key(0, ui.KeyEscape)
	w.step(300 * time.Millisecond)
	w.app.Navigation.Go(navigation.Route{Page: navigation.Search})
	w.step(200 * time.Millisecond)
	w.Type("新")
	w.waitFor("新歌")
	w.rightClick("新歌")
	w.choose("添加到歌单")
	w.requirePlaylistState("唯一的歌单", false)
	w.choose("唯一的歌单")
	w.waitFor("暂未确认歌曲已加入「唯一的歌单」，请稍后刷新歌单查看")
	if w.HasText("已添加到「唯一的歌单」") {
		t.Error("no-op reported as success")
	}
}

func TestQualityMenuShowsRecoveredCatalogTitle(t *testing.T) {
	const opts = `,"qualities":[{"id":"standard","label":"标准 128k","shortLabel":"标准","default":true}]`
	const js = `
export function qualities(){return [{id:"standard",bitRate:128000}]}
export function stream(){return {url:"https://example.invalid/test",quality:"standard"}}
`
	kg := writeQualityPlugin(t, "kugou-lite", opts, js)
	ne := writeQualityPlugin(t, "netease", opts, js+`
export async function search(){await new Promise(r=>setTimeout(r,80));return {tracks:[
  {id:"short",name:"Lullaby of the Moon - Orchestral Diana Theme",album:{name:"Celestial Legends"},artists:[{name:"David Vitas"}],duration:228884},
  {id:"long",name:"Lullaby of the Moon - Orchestral Diana Theme",album:{name:"Celestial Legends - Single",imageUrl:"https://example.invalid/single.jpg"},artists:[{name:"David Vitas"}],duration:235546}
]}}
`)
	w, _ := openWithOnlineQuality(t, kg, "kugou-lite", newTestQualityStreams())
	pkg, err := w.plugins.Installer.FromFolder(ne)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.plugins.Install(pkg); err != nil {
		t.Fatal(err)
	}
	w.step(200 * time.Millisecond)
	song := &model.Track{Source: "kugou-lite", ID: "incomplete", Cover: "https://singerimg.kugou.com/uploadpic/softhead/blank.jpg", Title: "Lullaby of the Moon", Artists: []model.ArtistRef{{Name: "Elsie Lovelock"}, {Name: "David Vitas"}}, Duration: 235 * time.Second}
	w.playback.PlayTrack(song)
	w.app.Navigation.OpenNowPlaying(navigation.Lyrics)
	w.step(time.Second)
	w.waitFor("Celestial Legends - Single")
	checkRecoveredArt(t, w, song, "https://example.invalid/single.jpg")
	if !strings.Contains(song.Cover, "/softhead/") {
		t.Fatal("source avatar was overwritten")
	}
	w.app.Navigation.CloseNowPlaying()
	w.step(time.Second)
	btn, ok := hasQualityButton(w)
	if !ok {
		t.Fatal("missing quality button")
	}
	w.click(btn)
	w.waitFor("David Vitas · Lullaby of the Moon - Orchestral Diana Theme · Celestial Legends - Single")
	if w.HasText("近似匹配") || song.Title != "Lullaby of the Moon" || len(song.Artists) != 2 {
		t.Fatalf("damaged primary listing: %+v", song)
	}
}

func checkRecoveredArt(t *testing.T, w *window, song *model.Track, cover string) {
	t.Helper()
	w.step(100 * time.Millisecond)
	want := "art of " + cover
	if len(w.dock) == 0 || w.dock[len(w.dock)-1] != want {
		t.Errorf("Dock = %q, want %q", w.dock, want)
	}
	for _, art := range w.dock {
		if strings.Contains(art, "/softhead/") {
			t.Errorf("Dock displayed a singer avatar")
		}
	}
	if m := w.media.last(); m.Key != song.Key() || string(m.Art) != want || m.Album != "Celestial Legends - Single" {
		t.Errorf("system media album=%q art=%q", m.Album, m.Art)
	}
}

func TestNowPlayingAddWithRecoveredCatalogTitle(t *testing.T) {
	const opts = `,"qualities":[{"id":"standard","label":"标准","default":true}]`
	const js = `
 export function qualities(){return [{id:"standard",available:true}]}
 export function stream(){return {url:"https://example.invalid/test",quality:"standard"}}
 `
	kg := writeQualityPlugin(t, "kugou-lite", opts, js+`
 let reverseCalls=0
 export function search(){
  if(++reverseCalls===1)throw Error("search HTTP 503")
  if(reverseCalls>2)throw Error("repeated reverse query")
  return {tracks:[{id:"original",name:"Lullaby of the Moon",artists:[{name:"Elsie Lovelock"},{name:"David Vitas"}],duration:235000}]}}
 `)
	ne := writeQualityPlugin(t, "netease", opts+`,"acceptExternalTracks":true`, js+`
 const name="Lullaby of the Moon - Orchestral Diana Theme", artists=[{name:"David Vitas"}]
 const correct={id:"411349433",name,artists,album:{id:"34678226",name:"Celestial Legends - Single", imageUrl:"https://example.invalid/cover.jpg"},duration:235546}
 const short={id:"1439808848",name,artists,album:{id:"87900938",name:"Celestial Legends"},duration:228884}
 export function search({query}){return {tracks:[query===name?correct:short]}}
 export function album(){return {album:correct.album,tracks:[correct]}}
 export function playlists(){return [{id:"other",name:"另一个版本",mine:true},{id:"present",name:"已收录长版",mine:true}]}
 let added=false
 export function playlist({id}){return {id,tracks:id==="present"?[correct]:added?[short,correct]:[short]}}
 export function addToPlaylist({id,trackIds}){
  if(id!=="other"||trackIds.join()!==correct.id||added)throw Error("wrong write")
  added=true
 }
 `)
	w, _ := openWithOnlineQuality(t, kg, "kugou-lite", newTestQualityStreams())
	pkg, err := w.plugins.Installer.FromFolder(ne)
	if err != nil {
		t.Fatal(err)
	}
	if err = w.plugins.Install(pkg); err != nil {
		t.Fatal(err)
	}
	w.step(200 * time.Millisecond)
	song := &model.Track{Source: "kugou-lite", ID: "original", Title: "Lullaby of the Moon", Artists: []model.ArtistRef{{Name: "Elsie Lovelock"}, {Name: "David Vitas"}}, Duration: 235 * time.Second}
	w.playback.PlayTrack(song)
	w.app.Navigation.OpenNowPlaying(navigation.Lyrics)
	w.step(time.Second)
	w.waitFor("Celestial Legends - Single")
	checkRecoveredArt(t, w, song, "https://example.invalid/cover.jpg")
	if song.Album.Name != "" || song.Album.ID != "" {
		t.Fatalf("display metadata changed the original search input: %+v", song.Album)
	}
	openMenu := func() {
		w.click("更多")
		w.choose("添加到歌单")
		w.requirePlaylistState("已收录长版", true)
	}
	openMenu()
	w.requirePlaylistState("另一个版本", false)
	w.choose("另一个版本")
	w.waitFor("已添加到「另一个版本」")
	w.step(400 * time.Millisecond)
	openMenu()
	w.requirePlaylistState("另一个版本", true)
}

func TestMatchFailureDoesNotLookLikeMissingComments(t *testing.T) {
	for _, tc := range []struct{ name, failure, want string }{
		{"offline", "throw Error('offline')", "加载失败"},
		{"challenge", "throw Object.assign(Error('challenge'),{code:'verification_required'})", "请在官方客户端完成安全验证"},
		{"legacy", "throw Object.assign(Error('网易云要求安全验证，请先在网易云官方客户端完成验证，再稍后扫码重试'),{code:'failed'})", "平台触发了安全检查。若持续受限，请在官方客户端查看是否需要验证。"},
		{"limited", "throw Error('HTTP 429')", "请求过于频繁"},
		{"absent", "return {tracks:[],albums:[]}", "未找到匹配的歌曲"},
		{"ambiguous", `return {tracks:["first","second"].map(id=>({id,name:"出航",artists:[{name:"橋本慎"}],album:{id,name:"銀河英雄伝説 Die Neue These オリジナルサウンドトラック 1"},duration:252813}))}`, "多个版本难以区分"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := writeQualityPlugin(t, "base", "", "export function stream(){} export function comments(){return {total:0,comments:[]}}")
			w, _ := openWithOnlineQuality(t, dir, "base", newTestQualityStreams())
			w.playback.Play(playback.Songs{Tracks: []*model.Track{{Source: "base", ID: "t", Title: "出航", Artists: []model.ArtistRef{{Name: "橋本慎"}}, Album: model.AlbumRef{Name: "銀河英雄伝説 Die Neue These オリジナルサウンドトラック 1"}, Duration: 252813 * time.Millisecond}}}, 0)
			w.step(200 * time.Millisecond)
			other := writeQualityPlugin(t, "netease", "", `
    export function search(){
      if(!host.setting("online")){`+tc.failure+`}
      return {tracks:[{id:"n",name:"出航",artists:[{name:"橋本しん"}],album:{name:"銀河英雄伝説 Die Neue These オリジナルサウンドトラック 1"},duration:252773}]}
    }
    export function comments(){return {total:1,comments:[{id:"c",text:"Recovered comment",user:{name:"N"}}]}}
    export function qualities(){return [{id:"high",available:true}]}
    export function stream(){}
    `)
			if err := os.WriteFile(filepath.Join(other, "plugin.json"), []byte(`{"id":"netease","name":"Other","version":"1.0.0","main":"index.js"}`), 0644); err != nil {
				t.Fatal(err)
			}
			pkg, err := w.plugins.Installer.FromFolder(other)
			if err != nil {
				t.Fatal(err)
			}
			if err = w.plugins.Install(pkg); err != nil {
				t.Fatal(err)
			}
			w.step(200 * time.Millisecond)
			if tc.name == "limited" || tc.name == "challenge" || tc.name == "legacy" {
				btn, _ := hasQualityButton(w)
				if err := w.Click(btn); err != nil {
					t.Fatal(err)
				}
				w.until(func() bool { return w.HasText(tc.want) })
				if err := w.Click(btn); err != nil {
					t.Fatal(err)
				}
				w.step(200 * time.Millisecond)
			}
			w.app.Navigation.OpenNowPlaying(navigation.Comments)
			w.until(func() bool { return w.HasText("Other") })
			w.step(500 * time.Millisecond)
			if err := w.Click("Other"); err != nil {
				t.Fatal(err)
			}
			w.until(func() bool { return w.HasText(tc.want) })
			if tc.name == "offline" {
				if err := w.plugins.Plugin("netease").SetSetting("online", "yes"); err != nil {
					t.Fatal(err)
				}
				if err := w.Click("重试"); err != nil {
					t.Fatal(err)
				}
				w.until(func() bool { return w.HasText("Recovered comment") && w.HasText("近似匹配") })
			}
		})
	}
}

func TestOpenCommentsFollowTrackAndProviderWithReusedIDs(t *testing.T) {
	dir := writeQualityPlugin(t, "multisource", "", `
export function stream() {}
export function comments({ id, sort }) {
  return {
    sorts: ["recommend", "hot", "new"],
    comments: [{ id: "same", text: id + " " + sort, user: { name: "Listener" } }]
  };
}`)
	w, _ := openWithOnlineQuality(t, dir, "multisource", newTestQualityStreams())
	var previous string
	for _, id := range []string{"netease:42", "qq:42", "qq:43", "netease:42"} {
		track := &model.Track{Source: "multisource", ID: id, Title: "Same title", Duration: 180 * time.Second}
		w.playback.Play(playback.Songs{Tracks: []*model.Track{track}}, 0)
		if previous == "" {
			w.app.Navigation.OpenNowPlaying(navigation.Comments)
		}
		w.until(func() bool { return w.HasText(id + " hot") })
		w.step(500 * time.Millisecond)
		if previous != "" && w.HasText(previous) {
			t.Fatalf("still showing %q on %s", previous, id)
		}
		for _, order := range []struct{ label, key string }{{"最新", "new"}, {"推荐", "recommend"}} {
			if err := w.Click(order.label); err != nil {
				t.Fatal(err)
			}
			previous = id + " " + order.key
			w.until(func() bool { return w.HasText(previous) })
		}
	}
}

func TestCommentReplyFailureRetainsPreviewsAndRetriesInPlace(t *testing.T) {
	dir := writeQualityPlugin(t, "base", "", `
export function stream() {}
export function comments() {
  return {comments: [{id:"top",text:"Top",replyCount:3,replies:[{id:"preview",text:"Preview"}]}]}
}
let attempts = 0
export function commentReplies({id,commentId,offset}) {
  if (++attempts === 1) throw Error("Replies unavailable")
  return {comments: [{id:"real",text:id+"/"+commentId+"/"+offset}]}
}`)
	w, _ := openWithOnlineQuality(t, dir, "base", newTestQualityStreams())
	w.playback.Play(playback.Songs{Tracks: []*model.Track{{Source: "base", ID: "42", Title: "Song"}}}, 0)
	w.app.Navigation.OpenNowPlaying(navigation.Comments)
	w.until(func() bool { return w.HasText("展开 3 条回复") })
	w.step(500 * time.Millisecond)
	if err := w.Click("展开 3 条回复"); err != nil {
		t.Fatal(err)
	}
	w.until(func() bool { return w.HasText("Preview") && w.HasText("重试") })
	if err := w.Click("重试"); err != nil {
		t.Fatal(err)
	}
	w.until(func() bool { return w.HasText("42/top/0") && !w.HasText("重试") })
}

// A timeout during album inspection is recoverable in the same song.
// Do not expose the unverified feed or label the failed lookup as a match.
func TestRetryAlbumCheckWithoutChangingTracks(t *testing.T) {
	const data = `
 const artists=[{name:"Composer"}]
 function page(id) {
   const album={id,name:"Album One",artists,trackCount:6,released:"2017-03-29"}
   return {album,tracks:["Prelude","Rain","Stars","Clouds","Blue","Night"].map((name,i)=>({id:id+i,name,artists,album,duration:120013+i*9000}))}
 }
 export function qualities(){return [{id:"high",available:true}]}
 export function stream(){}
 `
	dir := writeQualityPlugin(t, "base", "", data+`
 export function album({id}){return page(id)}
 export function comments(){return {total:0,comments:[]}}
 `)
	w, _ := openWithOnlineQuality(t, dir, "base", newTestQualityStreams())
	song := &model.Track{Source: "base", ID: "base0", Title: "Prelude", Artists: []model.ArtistRef{{Name: "Composer"}}, Album: model.AlbumRef{ID: "base", Name: "Album One"}, Duration: 120013 * time.Millisecond}
	w.playback.Play(playback.Songs{Tracks: []*model.Track{song}}, 0)
	w.step(200 * time.Millisecond)
	other := writeQualityPlugin(t, "netease", "", data+`
 export function album({id}){if(!host.setting("online"))throw Error("timeout");return page(id)}
 export function search({kind}){
   if(kind==="albums")return {albums:[]}
   return {tracks:[page(host.setting("online")?"good":"pending").tracks[0]]}
 }
 export function comments({id}){return {total:1,comments:[{id:"c",text:"Comments "+id,user:{name:"N"}}]}}
 `)
	if err := os.WriteFile(filepath.Join(other, "plugin.json"), []byte(`{"id":"netease","name":"Other","version":"1.0.0","main":"index.js","qualities":[{"id":"high","label":"High","shortLabel":"High"}]}`), 0644); err != nil {
		t.Fatal(err)
	}
	pkg, err := w.plugins.Installer.FromFolder(other)
	if err != nil {
		t.Fatal(err)
	}
	if err = w.plugins.Install(pkg); err != nil {
		t.Fatal(err)
	}
	w.step(200 * time.Millisecond)
	click := func(label string) {
		t.Helper()
		if err := w.Click(label); err != nil {
			t.Fatal(err)
		}
		w.step(200 * time.Millisecond)
	}
	btn, _ := hasQualityButton(w)
	click(btn)
	w.until(func() bool { return w.HasText("暂时无法核验歌曲") })
	if w.HasText("近似匹配") {
		t.Error("an incomplete lookup looked like a completed match")
	}
	click(btn)
	w.app.Navigation.OpenNowPlaying(navigation.Comments)
	w.until(func() bool { return w.HasText("Other") })
	w.step(500 * time.Millisecond)
	click("Other")
	w.until(func() bool { return w.HasText("暂时无法核验歌曲") && w.HasText("重试") })
	if w.HasText("Comments pending0") || w.HasText("未找到匹配的歌曲") {
		t.Error("showed an unverified or absent feed")
	}
	if err := w.plugins.Plugin("netease").SetSetting("online", "yes"); err != nil {
		t.Fatal(err)
	}
	click("重试")
	w.until(func() bool { return w.HasText("Comments good0") })
	if w.HasText("近似匹配") || w.HasText("暂时无法核验歌曲") {
		t.Error("stale warning after confirmation")
	}
	btn, _ = hasQualityButton(w)
	click(btn)
	w.until(func() bool { return w.HasText("High") && !w.HasText("正在查找其他音源…") })
	if w.HasText("近似匹配") || w.HasText("暂时无法核验歌曲") {
		t.Error("stale quality warning after comment recovery")
	}
}
