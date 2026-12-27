package online

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/cache"
	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

func TestMatchTrackConfidence(t *testing.T) {
	target := &model.Track{
		Title:    "晴天（正式版）",
		Artists:  []model.ArtistRef{{Name: "周杰伦"}},
		Duration: 269 * time.Second,
	}
	candidates := []*model.Track{
		{ID: "unavail", Title: "晴天", Artists: []model.ArtistRef{{Name: "周杰伦"}}, Duration: 269 * time.Second, Unavailable: true},
		{ID: "wrong-dur", Title: "晴天", Artists: []model.ArtistRef{{Name: "周杰伦"}}, Duration: 280 * time.Second},
		{ID: "wrong-artist", Title: "晴天", Artists: []model.ArtistRef{{Name: "翻唱歌手"}}, Duration: 269 * time.Second},
		{ID: "inst-version", Title: "晴天 (伴奏)", Artists: []model.ArtistRef{{Name: "周杰伦"}}, Duration: 269 * time.Second},
		{ID: "live-version", Title: "晴天 (Live)", Artists: []model.ArtistRef{{Name: "周杰伦"}}, Duration: 269 * time.Second},
		{ID: "farther", Title: "晴天（正式版）", Artists: []model.ArtistRef{{Name: "周杰伦"}}, Duration: 271 * time.Second},
		{ID: "closest", Title: "晴天", Artists: []model.ArtistRef{{Name: "周杰伦 / 合唱"}}, Duration: 270 * time.Second},
	}
	got := matchTrack(target, candidates)
	if got == nil || got.ID != "farther" {
		t.Fatalf("matchTrack = %+v, want farther (exact full-token + single-artist match)", got)
	}
	// Instrumental and Live versions must NOT match a normal studio track.
	if bad := matchTrack(target, []*model.Track{candidates[3], candidates[4]}); bad != nil {
		t.Fatalf("studio track unexpectedly matched inst/live: %+v", bad)
	}

	// Doujin/ACG track: vocalist ("玖閖アカネ") vs circle ("surreacheese"),
	// same title + album ("NATURAL") + duration within 1s, even with stale search Unavailable.
	acg := &model.Track{
		Title:    "Flower rain",
		Artists:  []model.ArtistRef{{Name: "玖閖アカネ"}},
		Album:    model.AlbumRef{Name: "NATURAL"},
		Duration: 193 * time.Second,
	}
	acgCands := []*model.Track{
		{ID: "wrong-dur", Title: "Flower Rain", Artists: []model.ArtistRef{{Name: "YOUHA"}}, Album: model.AlbumRef{Name: "love you more"}, Duration: 228 * time.Second},
		{ID: "837937", Title: "Flower rain", Artists: []model.ArtistRef{{Name: "surreacheese"}}, Album: model.AlbumRef{Name: "NATURAL"}, Duration: 194 * time.Second, Unavailable: true},
	}
	if got := matchTrack(acg, acgCands); got == nil || got.ID != "837937" {
		t.Fatalf("ACG album+duration match = %+v, want 837937", got)
	}

	// Missing album on one side: exact title (>=4 runes) + tight duration (<=2s) still matches.
	acgNoAlbum := &model.Track{
		Title:    "Flower rain",
		Artists:  []model.ArtistRef{{Name: "玖閖アカネ"}},
		Duration: 193 * time.Second,
	}
	if got := matchTrack(acgNoAlbum, acgCands); got == nil || got.ID != "837937" {
		t.Fatalf("ACG tight-duration match = %+v, want 837937", got)
	}
}

func TestAlternativeQualitiesSearchesOtherPluginsAndCaches(t *testing.T) {
	makePlugin := func(id, name, manifestExtra, js string) *plugin.Source {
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
		s, err := plugin.StartSource(dir, plugin.SourceOptions{DataRoot: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Close)
		return s
	}

	kg := makePlugin("kugou-lite", "酷狗音乐 Lite", `,"qualities":[{"id":"high","label":"极高 320k"}]`, `
export function search() { throw new Error("excluded source must not be searched"); }
export function stream() { return { url: "https://kg.test/1.mp3", type: "mp3", quality: "high" }; }
`)
	ne := makePlugin("netease", "网易云音乐", `,"qualities":[{"id":"high","label":"极高"},{"id":"hires","label":"Hi-Res"},{"id":"jymaster","label":"超清母带"}]`, `
let calls = 0;
export function search({ query }) {
  calls++;
  if (calls > 1) throw new Error("expected cached search result");
  return { tracks: [{ id: "186016", name: "晴天", artists: [{ name: "周杰伦" }], duration: 269000 }] };
}
export function qualities({ id }) {
  return [
    { id: "high", bitRate: 320000 },
    { id: "hires", bitRate: 1999000 },
    { id: "jyeffect", bitRate: 2200000 },
    { id: "jymaster", bitRate: 2800000 }
  ];
}
export function stream({ id, quality }) { return { url: "https://ne.test/" + id + ".flac", type: "flac", quality }; }
`)
	flaky := makePlugin("flaky", "Flaky Source", ``, `
let tries = 0;
export function search() {
  tries++;
  if (tries <= 2) throw new Error("temporary network error");
  return { tracks: [{ id: "f1", name: "晴天", artists: [{ name: "周杰伦" }], duration: 269000 }] };
}
export function stream({ id, quality }) { return { url: "https://flaky.test/" + id + ".mp3", type: "mp3", quality }; }
`)

	pluginsMap := map[string]*plugin.Source{"kugou-lite": kg, "netease": ne, "flaky": flaky}
	c := &Content{
		Data:    &Data{Dir: t.TempDir()},
		Plugin:  func(id string) *plugin.Source { return pluginsMap[id] },
		Sources: func() []*plugin.Source { return []*plugin.Source{kg, ne, flaky} },
		Post:    func(f func()) { f() },
	}
	tr := &model.Track{
		Source:   "kugou-lite",
		ID:       "kg1",
		Title:    "晴天",
		Artists:  []model.ArtistRef{{Name: "周杰伦"}},
		Duration: 269 * time.Second,
	}

	run := func() ([]AlternativeSource, error) {
		ch := make(chan struct {
			alts []AlternativeSource
			err  error
		}, 1)
		c.AlternativeQualities(tr, []string{"kugou-lite"}, func(alts []AlternativeSource, err error) {
			ch <- struct {
				alts []AlternativeSource
				err  error
			}{alts, err}
		})
		res := <-ch
		return res.alts, res.err
	}

	// First pass: netease succeeds, flaky errors (still returns netease + err).
	alts, err := run()
	if err == nil {
		t.Fatal("expected error from flaky source")
	}
	if len(alts) != 1 || alts[0].Source != "netease" || alts[0].SourceName != "网易云音乐" || alts[0].TrackID != "186016" || len(alts[0].Options) != 2 {
		t.Fatalf("first pass alts = %+v", alts)
	}

	// Second pass: netease hits cache (JS throws if searched again), flaky retries and succeeds.
	alts2, err2 := run()
	if err2 != nil {
		t.Fatalf("second pass err = %v", err2)
	}
	if len(alts2) != 2 || alts2[0].Source != "flaky" || alts2[1].Source != "netease" {
		t.Fatalf("second pass alts = %+v", alts2)
	}
}

func TestStreamsResolveTargetAndOverrideQuality(t *testing.T) {
	var calls []string
	var overrideQ string
	s := &Streams{
		Audio:   cache.NewAudio(t.TempDir()),
		Space:   func(src string) string { return src + "@u1" },
		Quality: func(string) string { return "high" },
		Delegate: func(tr *model.Track) (string, string) {
			if overrideQ != "" {
				return "netease", "186016"
			}
			return tr.Source, tr.ID
		},
		OverrideQuality: func(*model.Track) string { return overrideQ },
		Stream: func(src, id, q string) (*model.AudioStream, error) {
			calls = append(calls, src+"/"+id+"/"+q)
			return &model.AudioStream{URL: "https://media.test/" + src + "/" + id + "/" + q, Type: "flac", Quality: q}, nil
		},
	}
	tr := &model.Track{Source: "kugou-lite", ID: "kg1"}

	// ResolveTarget resolves explicit target without changing override yet.
	st, err := s.ResolveTarget("netease", "186016", "jymaster")
	if err != nil || st.Quality != "jymaster" {
		t.Fatalf("ResolveTarget = %+v, %v", st, err)
	}
	if len(calls) != 1 || calls[0] != "netease/186016/jymaster" {
		t.Fatalf("calls = %v", calls)
	}

	// Once override is active, PreferredQuality and Key reflect the override.
	overrideQ = "jymaster"
	if got := s.PreferredQuality(tr); got != "jymaster" {
		t.Fatalf("PreferredQuality = %q, want jymaster", got)
	}
	if got := s.Key(tr); got != "netease@u1/jymaster/186016" {
		t.Fatalf("Key = %q, want netease@u1/jymaster/186016", got)
	}
}

func TestSelectBestQualityRankingRules(t *testing.T) {
	// 1. Higher quality tier wins across platforms, ignoring unavailable and processed tiers.
	best, ok := SelectBestQuality([]QualityCandidate{
		{Source: "kugou-lite", TrackID: "kg1", Option: model.QualityOption{ID: "lossless", Size: 40 << 20}},
		{Source: "kugou-lite", TrackID: "kg1", Option: model.QualityOption{ID: "hires", Size: 80 << 20, Unavailable: true}},
		{Source: "netease", TrackID: "ne1", Option: model.QualityOption{ID: "jyeffect", Size: 90 << 20, BitRate: 2800000}},
		{Source: "netease", TrackID: "ne1", Option: model.QualityOption{ID: "jymaster", Size: 110 << 20, BitRate: 3200000}},
		{Source: "multisource", TrackID: "ms1", Option: model.QualityOption{ID: "master", Size: 120 << 20, BitRate: 9216000}},
		{Source: "netease", TrackID: "ne1", Option: model.QualityOption{ID: "hires", Size: 55 << 20}},
	}, "kugou-lite")
	if !ok || best.Source != "netease" || best.Option.ID != "hires" {
		t.Fatalf("tier rank: got (%+v, %v), want netease/hires", best, ok)
	}

	// 2. Equal quality tier: largest file size wins even when on the other platform.
	best, ok = SelectBestQuality([]QualityCandidate{
		{Source: "kugou-lite", TrackID: "kg1", Option: model.QualityOption{ID: "lossless", Size: 31 << 20}},
		{Source: "netease", TrackID: "ne1", Option: model.QualityOption{ID: "lossless", Size: 38 << 20}},
	}, "kugou-lite")
	if !ok || best.Source != "netease" || best.Option.ID != "lossless" {
		t.Fatalf("larger size: got (%+v, %v), want netease/lossless", best, ok)
	}

	// 3. Equal quality tier and equal size: current platform wins.
	tieCandidates := []QualityCandidate{
		{Source: "netease", TrackID: "ne1", Option: model.QualityOption{ID: "hires", Size: 64 << 20}},
		{Source: "kugou-lite", TrackID: "kg1", Option: model.QualityOption{ID: "hires", Size: 64 << 20}},
	}
	bestKG, ok := SelectBestQuality(tieCandidates, "kugou-lite")
	if !ok || bestKG.Source != "kugou-lite" {
		t.Fatalf("tie with current kugou-lite: got (%+v, %v), want kugou-lite", bestKG, ok)
	}
	bestNE, ok := SelectBestQuality(tieCandidates, "netease")
	if !ok || bestNE.Source != "netease" {
		t.Fatalf("tie with current netease: got (%+v, %v), want netease", bestNE, ok)
	}
}

func TestResolveBestTargetAndStreamsAutoBest(t *testing.T) {
	makePlugin := func(id, name, manifestExtra, js string) *plugin.Source {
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
		s, err := plugin.StartSource(dir, plugin.SourceOptions{DataRoot: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Close)
		return s
	}

	kg := makePlugin("kugou-lite", "酷狗音乐 Lite", `,"qualities":[{"id":"lossless","label":"无损"},{"id":"hires","label":"Hi-Res"}]`, `
export function search() { return { tracks: [{ id: "kg1", name: "晴天", artists: [{ name: "周杰伦" }], duration: 269000 }] }; }
export function qualities({ id }) {
  if (id === "kg_tie") return [{ id: "hires", bitRate: 1920000, size: 60000000 }];
  return [{ id: "lossless", bitRate: 960000, size: 30000000 }, { id: "hires", bitRate: 1920000, size: 55000000 }];
}
export function stream({ id, quality }) { return { url: "https://kg.test/" + id + "/" + quality, type: "flac", quality }; }
`)
	ne := makePlugin("netease", "网易云音乐", `,"qualities":[{"id":"lossless","label":"无损"},{"id":"hires","label":"Hi-Res"}]`, `
export function search() { return { tracks: [{ id: "ne1", name: "晴天", artists: [{ name: "周杰伦" }], duration: 269000 }] }; }
export function qualities() { return [{ id: "hires", bitRate: 1920000, size: 60000000 }]; }
export function stream({ id, quality }) { return { url: "https://ne.test/" + id + "/" + quality, type: "flac", quality }; }
`)

	pluginsMap := map[string]*plugin.Source{"kugou-lite": kg, "netease": ne}
	chosen := "kugou-lite"
	c := &Content{
		Data:     &Data{Dir: t.TempDir()},
		Plugin:   func(id string) *plugin.Source { return pluginsMap[id] },
		Sources:  func() []*plugin.Source { return []*plugin.Source{kg, ne} },
		Chosen:   func() string { return chosen },
		AutoBest: func() bool { return true },
		Post:     func(f func()) { f() },
	}
	var streamed []string
	st := &Streams{
		Audio:           cache.NewAudio(t.TempDir()),
		Space:           c.Space,
		Quality:         func(string) string { return "lossless" },
		Delegate:        c.PlaybackSource,
		OverrideQuality: c.PlaybackQualityOverride,
		AutoBestEnabled: c.AutoBest,
		ResolveBest:     c.ResolveBestTarget,
		ClearBest:       c.ClearBestTarget,
		Stream: func(src, id, q string) (*model.AudioStream, error) {
			streamed = append(streamed, src+"/"+id+"/"+q)
			return &model.AudioStream{URL: "https://media.test/" + src + "/" + id + "/" + q, Type: "flac", Quality: q}, nil
		},
	}

	// Same tier (hires), NetEase has larger file (60MB > 55MB) -> picks NetEase.
	trLarger := &model.Track{Source: "kugou-lite", ID: "kg1", Title: "晴天", Artists: []model.ArtistRef{{Name: "周杰伦"}}, Duration: 269 * time.Second}
	got, err := st.Resolve(trLarger)
	if err != nil || got.Quality != "hires" || len(streamed) != 1 || streamed[0] != "netease/ne1/hires" {
		t.Fatalf("larger file auto-best: got=%+v err=%v streamed=%v", got, err, streamed)
	}

	// Same tier (hires) AND same size (60MB == 60MB) -> picks current platform (kugou-lite).
	trTie := &model.Track{Source: "kugou-lite", ID: "kg_tie", Title: "晴天", Artists: []model.ArtistRef{{Name: "周杰伦"}}, Duration: 269 * time.Second}
	gotTie, err := st.Resolve(trTie)
	if err != nil || gotTie.Quality != "hires" || len(streamed) != 2 || streamed[1] != "kugou-lite/kg_tie/hires" {
		t.Fatalf("tie auto-best: got=%+v err=%v streamed=%v", gotTie, err, streamed)
	}
}

func TestAlternativeStaleSearchUnavailableVerifiedByQualities(t *testing.T) {
	makePlugin := func(id, name, manifestExtra, js string) *plugin.Source {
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
		s, err := plugin.StartSource(dir, plugin.SourceOptions{DataRoot: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Close)
		return s
	}

	kg := makePlugin("kugou-lite", "酷狗音乐 Lite", `,"qualities":[{"id":"standard","label":"标准"},{"id":"high","label":"极高"}]`, `
export function qualities() { return [{ id: "standard", size: 3000000 }, { id: "high", size: 7400000 }]; }
export function stream({ id, quality }) { return { url: "https://kg.test/" + id + "/" + quality, type: "mp3", quality }; }
`)
	// NetEase search returns stale unavailable:true (cloudsearch st=-1) and different circle artist,
	// while qualities() proves lossless (18MB FLAC) is playable; track "999" is truly unplayable.
	ne := makePlugin("netease", "网易云音乐", `,"qualities":[{"id":"high","label":"极高"},{"id":"lossless","label":"无损"}]`, `
export function search({ query }) {
  if (query.includes("NoRights")) {
    return { tracks: [{ id: "999", name: "NoRights Song", artists: [{ name: "Artist" }], duration: 200000, unavailable: true }] };
  }
  return { tracks: [{ id: "837937", name: "Flower rain", artists: [{ name: "surreacheese" }], album: { name: "NATURAL" }, duration: 194000, unavailable: true }] };
}
export function qualities({ id }) {
  if (id === "999") {
    return [{ id: "high", available: false }, { id: "lossless", available: false }];
  }
  return [{ id: "high", bitRate: 320000, size: 7760000, available: true }, { id: "lossless", bitRate: 938000, size: 18034414, available: true }];
}
export function stream({ id, quality }) { return { url: "https://ne.test/" + id + "/" + quality, type: "flac", quality }; }
`)

	pluginsMap := map[string]*plugin.Source{"kugou-lite": kg, "netease": ne}
	c := &Content{
		Data:     &Data{Dir: t.TempDir()},
		Plugin:   func(id string) *plugin.Source { return pluginsMap[id] },
		Sources:  func() []*plugin.Source { return []*plugin.Source{kg, ne} },
		Chosen:   func() string { return "kugou-lite" },
		AutoBest: func() bool { return true },
		Post:     func(f func()) { f() },
	}

	// Stale unavailable search result with playable lossless in qualities() wins AutoBest!
	tr := &model.Track{
		Source:   "kugou-lite",
		ID:       "kg_flower",
		Title:    "Flower rain",
		Artists:  []model.ArtistRef{{Name: "玖閖アカネ"}},
		Album:    model.AlbumRef{Name: "NATURAL"},
		Duration: 193 * time.Second,
	}
	src, id, q, ok := c.ResolveBestTarget(tr)
	if !ok || src != "netease" || id != "837937" || q != "lossless" {
		t.Fatalf("Flower rain ResolveBestTarget = (%q, %q, %q, %v), want (netease, 837937, lossless, true)", src, id, q, ok)
	}

	// Truly uncopyrighted track on NetEase (all qualities unavailable) must NOT be picked or returned.
	trNoRights := &model.Track{
		Source:   "kugou-lite",
		ID:       "kg_norights",
		Title:    "NoRights Song",
		Artists:  []model.ArtistRef{{Name: "Artist"}},
		Duration: 200 * time.Second,
	}
	src, id, q, ok = c.ResolveBestTarget(trNoRights)
	if !ok || src != "kugou-lite" || q != "high" {
		t.Fatalf("NoRights ResolveBestTarget = (%q, %q, %q, %v), want (kugou-lite, kg_norights, high, true)", src, id, q, ok)
	}
}

func TestRuntimeFallbackWhenPrimarySourceStreamFails(t *testing.T) {
	makePlugin := func(id, name, manifestExtra, js string) *plugin.Source {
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
		s, err := plugin.StartSource(dir, plugin.SourceOptions{DataRoot: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Close)
		return s
	}

	kg := makePlugin("kugou-lite", "酷狗音乐 Lite", `,"qualities":[{"id":"high","label":"极高 320k"}]`, `
export function qualities() { return [{ id: "high", available: false, reason: "无版权" }]; }
export function stream() { throw new Error("该曲目暂无版权"); }
`)
	ne := makePlugin("netease", "网易云音乐", `,"qualities":[{"id":"high","label":"极高"},{"id":"lossless","label":"无损"}]`, `
export function search() {
  return { tracks: [{ id: "186016", name: "晴天", artists: [{ name: "周杰伦" }], duration: 269000 }] };
}
export function qualities() {
  return [{ id: "high", bitRate: 320000, size: 7000000 }, { id: "lossless", bitRate: 960000, size: 30000000 }];
}
export function stream({ id, quality }) {
  return { url: "https://ne.test/" + id + "/" + quality, type: "flac", quality };
}
`)

	pluginsMap := map[string]*plugin.Source{"kugou-lite": kg, "netease": ne}
	autoBest := false
	c := &Content{
		Data:     &Data{Dir: t.TempDir()},
		Plugin:   func(id string) *plugin.Source { return pluginsMap[id] },
		Sources:  func() []*plugin.Source { return []*plugin.Source{kg, ne} },
		Chosen:   func() string { return "kugou-lite" },
		AutoBest: func() bool { return autoBest },
		Post:     func(f func()) { f() },
	}
	var streamed []string
	st := &Streams{
		Audio:           cache.NewAudio(t.TempDir()),
		Space:           c.Space,
		Quality:         func(string) string { return "high" },
		Delegate:        c.PlaybackSource,
		OverrideQuality: c.PlaybackQualityOverride,
		AutoBestEnabled: c.AutoBest,
		ResolveBest:     c.ResolveBestTarget,
		ClearBest:       c.ClearBestTarget,
		FallbackTarget:  c.ResolveAlternativeTarget,
		Stream: func(src, id, q string) (*model.AudioStream, error) {
			streamed = append(streamed, src+"/"+id+"/"+q)
			if src == "kugou-lite" {
				return nil, os.ErrPermission
			}
			return &model.AudioStream{URL: "https://media.test/" + src + "/" + id + "/" + q, Type: "flac", Quality: q}, nil
		},
	}

	tr := &model.Track{
		Source:   "kugou-lite",
		ID:       "kg_norights",
		Title:    "晴天",
		Artists:  []model.ArtistRef{{Name: "周杰伦"}},
		Duration: 269 * time.Second,
	}

	// AutoBest OFF: Kugou stream fails -> FallbackTarget transparently plays from NetEase lossless,
	// and PlaybackTarget reports NetEase as the active playback source.
	got, err := st.Resolve(tr)
	if err != nil || got.Quality != "lossless" || len(streamed) != 2 || streamed[1] != "netease/186016/lossless" {
		t.Fatalf("fallback with AutoBest OFF: got=%+v err=%v streamed=%v", got, err, streamed)
	}
	if pSrc, pID, pQ := c.PlaybackTarget(tr); pSrc != "netease" || pID != "186016" || pQ != "lossless" {
		t.Fatalf("PlaybackTarget after fallback = (%q, %q, %q), want (netease, 186016, lossless)", pSrc, pID, pQ)
	}

	// Unavailable track with another streamable plugin enabled: TrackPlayable
	// is true, and Streams.Resolve skips the unavailable base source directly.
	unavail := &model.Track{
		Source:      "kugou-lite",
		ID:          "kg_unavail",
		Title:       "晴天",
		Artists:     []model.ArtistRef{{Name: "周杰伦"}},
		Duration:    269 * time.Second,
		Unavailable: true,
	}
	if !c.TrackPlayable(unavail) {
		t.Fatalf("TrackPlayable(unavail) = false, want true when another streamable plugin is enabled")
	}
	streamed = nil
	got, err = st.Resolve(unavail)
	if err != nil || got.Quality != "lossless" || len(streamed) != 1 || streamed[0] != "netease/186016/lossless" {
		t.Fatalf("unavailable direct fallback: got=%+v err=%v streamed=%v", got, err, streamed)
	}
}

func TestMatchMetaSummaryAndApproximateFlag(t *testing.T) {
	// Deduplicates album when album == title.
	m1 := MatchMeta{
		TrackID:     "2725203198",
		Title:       "未锈的夏天（《龙族》楚子航&夏弥角色主题曲）",
		Artist:      "玉淩",
		Album:       "未锈的夏天（《龙族》楚子航&夏弥角色主题曲）",
		Approximate: true,
	}
	if got, want := m1.Summary(), "玉淩 · 未锈的夏天（《龙族》楚子航&夏弥角色主题曲）"; got != want {
		t.Fatalf("Summary() = %q, want %q", got, want)
	}
	// Keeps distinct album when album != title.
	m2 := MatchMeta{Title: "夜曲", Artist: "某翻唱", Album: "翻唱合集", Approximate: true}
	if got, want := m2.Summary(), "某翻唱 · 夜曲 · 翻唱合集"; got != want {
		t.Fatalf("Summary() = %q, want %q", got, want)
	}

	target := &model.Track{
		Title:    "未锈的夏天",
		Artists:  []model.ArtistRef{{Name: "SaKy"}},
		Album:    model.AlbumRef{Name: "龙族：卡塞尔之门 OST"},
		Duration: 171 * time.Second,
	}
	candTier1 := &model.Track{
		ID:       "2725203198",
		Title:    "未锈的夏天（《龙族》楚子航&夏弥角色主题曲）",
		Artists:  []model.ArtistRef{{Name: "玉淩"}},
		Album:    model.AlbumRef{Name: "未锈的夏天（《龙族》楚子航&夏弥角色主题曲）"},
		Duration: 172 * time.Second,
	}
	if got, sc := matchTrackScored(target, []*model.Track{candTier1}); got == nil || sc.tier != 1 {
		t.Fatalf("tier1 match = (%v, %+v), want tier=1", got, sc)
	}
	candTier3 := &model.Track{
		ID:       "999",
		Title:    "未锈的夏天",
		Artists:  []model.ArtistRef{{Name: "SaKy"}},
		Album:    model.AlbumRef{Name: "单曲"},
		Duration: 171 * time.Second,
	}
	if got, sc := matchTrackScored(target, []*model.Track{candTier3}); got == nil || sc.tier != 3 {
		t.Fatalf("tier3 match = (%v, %+v), want tier=3", got, sc)
	}
}

func TestAlbumCrossPlatformFallbackDiscographyAndTracks(t *testing.T) {
	makePlugin := func(id, name, js string) *plugin.Source {
		t.Helper()
		dir := filepath.Join(t.TempDir(), id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		manifest := `{"id":"` + id + `","name":"` + name + `","version":"1.0.0","main":"index.js"}`
		if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(manifest), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "index.js"), []byte(js), 0o644); err != nil {
			t.Fatal(err)
		}
		s, err := plugin.StartSource(dir, plugin.SourceOptions{DataRoot: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Close)
		return s
	}

	kg := makePlugin("kugou-lite", "酷狗音乐 Lite", `
export function albumComments() { return { comments: [], total: 4, more: false }; }
`)
	// NetEase does not index "Anohi Anotoki" under romaji, only "あの日 あの時" (2016-04-19, 50 tracks).
	ne := makePlugin("netease", "网易云音乐", `
export function search({ query, kind }) {
  if (kind === "albums") return { albums: [] };
  if (kind === "artists" && query.includes("小田和正")) {
    return { artists: [{ id: "15085", name: "小田和正" }] };
  }
  if (kind === "tracks") {
    if (query.includes("Track A")) {
      return { tracks: [{ id: "t1", name: "Track A", artists: [{ name: "OST Band" }], album: { id: "ost99", name: "Localized OST" }, duration: 200000 }] };
    }
    if (query.includes("Track B")) {
      return { tracks: [{ id: "t2", name: "Track B", artists: [{ name: "OST Band" }], album: { id: "ost99", name: "Localized OST" }, duration: 210000 }] };
    }
  }
  return { [kind]: [] };
}
export function artist({ id }) {
  if (id === "15085") {
    return {
      artist: { id: "15085", name: "小田和正" },
      albums: [
        { id: "34609709", name: "あの日 あの時", artists: [{ id: "15085", name: "小田和正" }], released: "2016-04-19", trackCount: 50 },
        { id: "9999", name: "Other Album", artists: [{ id: "15085", name: "小田和正" }], released: "2012-05-01", trackCount: 12 },
      ],
    };
  }
  return { artist: { id, name: "" }, albums: [] };
}
export function album({ id }) {
  if (id === "34609709") {
    return { album: { id: "34609709", name: "あの日 あの時", description: "网易云精选专辑介绍" }, tracks: [] };
  }
  if (id === "ost99") {
    return { album: { id: "ost99", name: "Localized OST", description: "OST 专辑介绍" }, tracks: [] };
  }
  return { album: { id, name: "" }, tracks: [] };
}
export function albumComments() { return { comments: [], total: 184, more: false }; }
`)

	pluginsMap := map[string]*plugin.Source{"kugou-lite": kg, "netease": ne}
	c := &Content{
		Data:    &Data{Dir: t.TempDir()},
		Plugin:  func(id string) *plugin.Source { return pluginsMap[id] },
		Sources: func() []*plugin.Source { return []*plugin.Source{kg, ne} },
		Post:    func(f func()) { f() },
	}

	// Case 1: Romaji album name matched via artist discography (date ±1d + track count 50==50).
	anohi := &model.Album{
		Source:      "kugou-lite",
		ID:          "1590241",
		Name:        "Anohi Anotoki",
		Artist:      "小田和正",
		Artists:     []model.ArtistRef{{ID: "ar1", Name: "小田和正"}},
		Released:    "2016-04-20",
		Year:        2016,
		Count:       50,
		Description: "2016年4月小田和正精选专辑。",
	}
	cmtCh := make(chan []AlbumCommentTarget, 1)
	c.AlbumCommentSources(anohi, func(list []AlbumCommentTarget) { cmtCh <- list })
	cmts := <-cmtCh
	if len(cmts) != 2 || cmts[1].Source != "netease" || cmts[1].AlbumID != "34609709" || cmts[1].Approximate {
		t.Fatalf("AlbumCommentSources(Anohi Anotoki) = %+v, want netease/34609709 (non-approx)", cmts)
	}

	descCh := make(chan []IntroEntry, 1)
	c.AlbumDescriptions(anohi, func(list []IntroEntry) { descCh <- list })
	descs := <-descCh
	if len(descs) != 2 || descs[0].Source != "kugou-lite" || descs[1].Source != "netease" || descs[1].Text != "网易云精选专辑介绍" {
		t.Fatalf("AlbumDescriptions(Anohi Anotoki) = %+v, want both kugou-lite and netease", descs)
	}

	// Case 2: OST album where artist lookup misses -> matched via 2-track album consensus.
	ost := &model.Album{
		Source: "kugou-lite",
		ID:     "ost1",
		Name:   "Original Soundtrack Romaji",
		Artist: "Various Artists",
		Tracks: []*model.Track{
			{Title: "Track A", Artists: []model.ArtistRef{{Name: "OST Band"}}, Duration: 200 * time.Second},
			{Title: "Track B", Artists: []model.ArtistRef{{Name: "OST Band"}}, Duration: 210 * time.Second},
		},
	}
	ostCh := make(chan []AlbumCommentTarget, 1)
	c.AlbumCommentSources(ost, func(list []AlbumCommentTarget) { ostCh <- list })
	ostCmts := <-ostCh
	if len(ostCmts) != 2 || ostCmts[1].Source != "netease" || ostCmts[1].AlbumID != "ost99" {
		t.Fatalf("AlbumCommentSources(OST tracks consensus) = %+v, want netease/ost99", ostCmts)
	}
}

func TestArtistDescriptionsRecoversDuplicateStubOnOwnSource(t *testing.T) {
	makePlugin := func(id, name, js string) *plugin.Source {
		t.Helper()
		dir := filepath.Join(t.TempDir(), id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		manifest := `{"id":"` + id + `","name":"` + name + `","version":"1.0.0","main":"index.js"}`
		if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(manifest), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "index.js"), []byte(js), 0o644); err != nil {
			t.Fatal(err)
		}
		s, err := plugin.StartSource(dir, plugin.SourceOptions{DataRoot: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Close)
		return s
	}

	// Kugou has an empty stub artist "14707028" ("星乃 一歌") and a populated entry "6763110" ("星乃一歌").
	kg := makePlugin("kugou-lite", "酷狗音乐 Lite", `
export function search({ kind }) {
  if (kind === "artists") {
    return { artists: [{ id: "6763110", name: "星乃一歌" }, { id: "14707028", name: "星乃 一歌" }] };
  }
  return { [kind]: [] };
}
export function artist({ id }) {
  if (id === "6763110") return { artist: { id: "6763110", name: "星乃一歌", description: "酷狗歌手简介" } };
  return { artist: { id, name: "星乃 一歌", description: "" } };
}
`)
	ne := makePlugin("netease", "网易云音乐", `
export function search({ kind }) {
  if (kind === "artists") {
    return { artists: [{ id: "49076193", name: "星乃一歌" }] };
  }
  return { [kind]: [] };
}
export function artist({ id }) {
  return { artist: { id, name: "星乃一歌", description: "网易云歌手简介" } };
}
`)

	pluginsMap := map[string]*plugin.Source{"kugou-lite": kg, "netease": ne}
	c := &Content{
		Data:    &Data{Dir: t.TempDir()},
		Plugin:  func(id string) *plugin.Source { return pluginsMap[id] },
		Sources: func() []*plugin.Source { return []*plugin.Source{kg, ne} },
		Post:    func(f func()) { f() },
	}

	stub := &model.Artist{Source: "kugou-lite", ID: "14707028", Name: "星乃 一歌", Description: ""}
	ch := make(chan []IntroEntry, 1)
	c.ArtistDescriptions(stub, func(list []IntroEntry) { ch <- list })
	got := <-ch
	if len(got) != 2 || got[0].Source != "kugou-lite" || got[0].Text != "酷狗歌手简介" || got[1].Source != "netease" || got[1].Text != "网易云歌手简介" {
		t.Fatalf("ArtistDescriptions(stub) = %+v, want both kugou-lite and netease", got)
	}

	// Unmatched artist still returns every enabled platform with empty Text so
	// UI buttons stay visible and display an unavailable placeholder.
	unknown := &model.Artist{Source: "kugou-lite", ID: "u1", Name: "Unknown Artist", Description: ""}
	ch2 := make(chan []IntroEntry, 1)
	c.ArtistDescriptions(unknown, func(list []IntroEntry) { ch2 <- list })
	got2 := <-ch2
	if len(got2) != 2 || got2[0].Source != "kugou-lite" || got2[0].Text != "" || got2[1].Source != "netease" || got2[1].Text != "" {
		t.Fatalf("ArtistDescriptions(unknown) = %+v, want both platforms with empty text", got2)
	}

	// IntroSources returns ownSource first followed by other enabled searchable sources (Loading: true).
	srcs := c.IntroSources("kugou-lite", "artist")
	if len(srcs) != 2 || srcs[0].Source != "kugou-lite" || srcs[0].Loading || srcs[1].Source != "netease" || !srcs[1].Loading {
		t.Fatalf("IntroSources = %+v, want [kugou-lite(loaded), netease(loading)]", srcs)
	}
}

func TestStripArtistPrefixAndMatchArtistPrefixedTitle(t *testing.T) {
	// Kugou-style "Artist - Title" matches NetEase's clean "Title".
	target := &model.Track{
		Title:    "无限暖暖、FoldEcho - 亿万如此的星",
		Artists:  []model.ArtistRef{{Name: "无限暖暖"}, {Name: "FoldEcho"}},
		Album:    model.AlbumRef{Name: "无限暖暖——给曾是孩子的你"},
		Duration: 157 * time.Second,
	}
	cand := &model.Track{
		ID:       "3446341491",
		Title:    "亿万如此的星",
		Artists:  []model.ArtistRef{{Name: "无限暖暖"}, {Name: "FoldEcho"}},
		Album:    model.AlbumRef{Name: "无限暖暖——给曾是孩子的你"},
		Duration: 156834 * time.Millisecond,
	}
	if got, sc := matchTrackScored(target, []*model.Track{cand}); got == nil || got.ID != "3446341491" || sc.tier != 3 {
		t.Fatalf("artist-prefixed match = (%+v, %+v), want 3446341491 tier=3", got, sc)
	}
	// Non-artist " - " suffix must NOT be stripped.
	nonArtist := stripArtistPrefix("River - Acoustic Version", []model.ArtistRef{{Name: "John"}})
	if nonArtist != "River - Acoustic Version" {
		t.Fatalf("stripArtistPrefix unexpectedly altered non-artist title: %q", nonArtist)
	}
}

func TestCommentAndAlbumCommentSourcesAlwaysIncludeAllEnabledPlugins(t *testing.T) {
	makePlugin := func(id, name, js string) *plugin.Source {
		t.Helper()
		dir := filepath.Join(t.TempDir(), id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		manifest := `{"id":"` + id + `","name":"` + name + `","version":"1.0.0","main":"index.js"}`
		if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(manifest), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "index.js"), []byte(js), 0o644); err != nil {
			t.Fatal(err)
		}
		s, err := plugin.StartSource(dir, plugin.SourceOptions{DataRoot: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Close)
		return s
	}

	kg := makePlugin("kugou-lite", "酷狗音乐 Lite", `
export function comments() { return { comments: [], total: 3, more: false }; }
export function albumComments() { return { comments: [], total: 1, more: false }; }
`)
	ne := makePlugin("netease", "网易云音乐", `
export function search({ kind }) { return { [kind]: [] }; }
export function comments() { return { comments: [], total: 0, more: false }; }
export function albumComments() { return { comments: [], total: 0, more: false }; }
`)
	// Third plugin supports track comments & search, but NOT albumComments (like multisource).
	ms := makePlugin("multisource", "小林的音源扩展", `
export function search({ kind }) { return { [kind]: [] }; }
export function comments() { return { comments: [], total: 0, more: false }; }
`)

	pluginsMap := map[string]*plugin.Source{"kugou-lite": kg, "netease": ne, "multisource": ms}
	c := &Content{
		Data:    &Data{Dir: t.TempDir()},
		Plugin:  func(id string) *plugin.Source { return pluginsMap[id] },
		Sources: func() []*plugin.Source { return []*plugin.Source{kg, ne, ms} },
		Post:    func(f func()) { f() },
	}

	tr := &model.Track{Source: "kugou-lite", ID: "k1", Title: "Unmatched Song", Artists: []model.ArtistRef{{Name: "X"}}}
	tCh := make(chan []CommentTarget, 1)
	c.CommentSources(tr, func(list []CommentTarget) { tCh <- list })
	tGot := <-tCh
	if len(tGot) != 3 || tGot[0].Source != "kugou-lite" || tGot[1].Source != "multisource" || tGot[1].TrackID != "" || tGot[2].Source != "netease" || tGot[2].TrackID != "" {
		t.Fatalf("CommentSources = %+v, want all 3 enabled sources", tGot)
	}

	al := &model.Album{Source: "kugou-lite", ID: "a1", Name: "Unmatched Album"}
	aCh := make(chan []AlbumCommentTarget, 1)
	c.AlbumCommentSources(al, func(list []AlbumCommentTarget) { aCh <- list })
	aGot := <-aCh
	if len(aGot) != 3 || aGot[0].Source != "kugou-lite" || aGot[1].Source != "multisource" || !aGot[1].Unsupported || aGot[2].Source != "netease" || aGot[2].AlbumID != "" {
		t.Fatalf("AlbumCommentSources = %+v, want kugou-lite, multisource(unsupported), netease(unmatched)", aGot)
	}
}

func TestTokenSetMatchingTracksAlbumsAndArtists(t *testing.T) {
	// 1. Order-independent substantive tokens with feat + Inst in different orders/formats.
	tA := &model.Track{
		Title:    "Starlight (feat. Bob) [Inst.]",
		Artists:  []model.ArtistRef{{Name: "Alice"}, {Name: "Bob"}},
		Duration: 200 * time.Second,
	}
	tB := &model.Track{
		ID:       "ne_inst",
		Title:    "Starlight - Instrumental ft. Bob",
		Artists:  []model.ArtistRef{{Name: "Bob"}, {Name: "Alice"}},
		Duration: 201 * time.Second,
	}
	tVocal := &model.Track{
		ID:       "ne_vocal",
		Title:    "Starlight (feat. Bob)",
		Artists:  []model.ArtistRef{{Name: "Alice"}, {Name: "Bob"}},
		Duration: 200 * time.Second,
	}
	if got := matchTrack(tA, []*model.Track{tVocal, tB}); got == nil || got.ID != "ne_inst" {
		t.Fatalf("reordered inst+feat match = %+v, want ne_inst (and never vocal)", got)
	}

	// 2. Traditional/Simplified folding + 6s duration tolerance when title+artist+album all match.
	trad := &model.Track{
		Title:    "無限の夢",
		Artists:  []model.ArtistRef{{Name: "張學友"}},
		Album:    model.AlbumRef{Name: "愛與夢"},
		Duration: 240 * time.Second,
	}
	simp := &model.Track{
		ID:       "ne_simp",
		Title:    "无限の梦",
		Artists:  []model.ArtistRef{{Name: "张学友"}},
		Album:    model.AlbumRef{Name: "爱与梦"},
		Duration: 246 * time.Second,
	}
	if got := matchTrack(trad, []*model.Track{simp}); got == nil || got.ID != "ne_simp" {
		t.Fatalf("trad/simp + 6s 3-way match = %+v, want ne_simp", got)
	}

	// 3. Album token-set matching handles reordered/symbol differences while rejecting Vol.1 vs Vol.2.
	albTarget := &model.Album{Name: "龙族：卡塞尔之门 OST Vol.1", Artists: []model.ArtistRef{{Name: "SaKy"}}}
	albVol2 := &model.Album{ID: "v2", Name: "龙族：卡塞尔之门 OST Vol.2", Artists: []model.ArtistRef{{Name: "SaKy"}}}
	albVol1 := &model.Album{ID: "v1", Name: "《龙族: 卡塞尔之门》Vol.1 OST", Artists: []model.ArtistRef{{Name: "SaKy"}}}
	if got, tier := matchAlbumScored(albTarget, []*model.Album{albVol2, albVol1}); got == nil || got.ID != "v1" || tier != 3 {
		t.Fatalf("album token-set match = (%+v, tier=%d), want v1 tier=3", got, tier)
	}

	// 4. Standalone artist matching allows reversed name order ("Oda Kazumasa" <-> "Kazumasa Oda")
	// and rejects multi-artist collab groups ("初音ミク、星乃一歌、...").
	if !matchSingleArtistName("Oda Kazumasa", "Kazumasa Oda") {
		t.Fatal("expected reversed artist name order to match")
	}
	if matchSingleArtistName("星乃 一歌", "初音ミク、星乃一歌、花里みのり") {
		t.Fatal("single artist must not match multi-artist collaboration group")
	}
}

func TestMatchingUpgradesKanaQualifiersNFKCDurationAndTop3Fallback(t *testing.T) {
	// 1. Kana <-> Romaji matching for artists and titles (Hepburn & Kunrei).
	if !matchSingleArtistName("ヨルシカ", "Yorushika") {
		t.Fatal("expected ヨルシカ <-> Yorushika artist match")
	}
	if !matchSingleArtistName("あいみょん", "Aimyon") {
		t.Fatal("expected あいみょん <-> Aimyon artist match")
	}
	kanaTrack := &model.Track{
		Title:    "キラキラ",
		Artists:  []model.ArtistRef{{Name: "ヨルシカ"}},
		Duration: 210 * time.Second,
	}
	romajiTrack := &model.Track{
		ID:       "rom1",
		Title:    "kirakira",
		Artists:  []model.ArtistRef{{Name: "Yorushika"}},
		Duration: 211 * time.Second,
	}
	if got := matchTrack(kanaTrack, []*model.Track{romajiTrack}); got == nil || got.ID != "rom1" {
		t.Fatalf("kana <-> romaji track match = %+v, want rom1", got)
	}

	// 2. Fine-grained qualifiers reject mismatches while harmless Remastered noise matches.
	orig := &model.Track{Title: "晴天", Artists: []model.ArtistRef{{Name: "周杰伦"}}, Duration: 269 * time.Second}
	remastered := &model.Track{ID: "rem", Title: "晴天 (Remastered)", Artists: []model.ArtistRef{{Name: "周杰伦"}}, Duration: 269 * time.Second}
	yue := &model.Track{ID: "yue", Title: "晴天 (粤语版)", Artists: []model.ArtistRef{{Name: "周杰伦"}}, Duration: 269 * time.Second}
	piano := &model.Track{ID: "pno", Title: "晴天 (钢琴版)", Artists: []model.ArtistRef{{Name: "周杰伦"}}, Duration: 269 * time.Second}
	slowed := &model.Track{ID: "slw", Title: "晴天 (降调版)", Artists: []model.ArtistRef{{Name: "周杰伦"}}, Duration: 269 * time.Second}
	acoustic := &model.Track{ID: "aco", Title: "晴天 (不插电)", Artists: []model.ArtistRef{{Name: "周杰伦"}}, Duration: 269 * time.Second}
	if bad := matchTrack(orig, []*model.Track{yue, piano, slowed, acoustic}); bad != nil {
		t.Fatalf("studio track unexpectedly matched qualifier variant: %+v", bad)
	}
	if got := matchTrack(orig, []*model.Track{remastered}); got == nil || got.ID != "rem" {
		t.Fatalf("Remastered track should match original: got %+v", got)
	}
	pianoEn := &model.Track{ID: "pno_en", Title: "晴天 - Piano Ver.", Artists: []model.ArtistRef{{Name: "周杰伦"}}, Duration: 269 * time.Second}
	if got := matchTrack(piano, []*model.Track{orig, pianoEn}); got == nil || got.ID != "pno_en" {
		t.Fatalf("piano variant should match Piano Ver.: got %+v", got)
	}

	// 3. Unicode NFKC + Latin accent stripping + 3% relative duration tolerance for long tracks.
	longA := &model.Track{
		Title:    "Symphony Ⅱ · ｷﾗｷﾗ",
		Artists:  []model.ArtistRef{{Name: "Édith Piaf"}},
		Duration: 600 * time.Second,
	}
	longB := &model.Track{
		ID:       "long_ok",
		Title:    "Symphony II - キラキラ",
		Artists:  []model.ArtistRef{{Name: "Edith Piaf"}},
		Duration: 615 * time.Second, // 15s diff <= 3% of 600s (18s)
	}
	if got := matchTrack(longA, []*model.Track{longB}); got == nil || got.ID != "long_ok" {
		t.Fatalf("NFKC + accent + 3%% long-track match = %+v, want long_ok", got)
	}
	// Ensure Japanese dakuten is NOT stripped (が != か).
	if normMatchText("が") == normMatchText("か") {
		t.Fatal("Japanese dakuten must be preserved (が must not collapse to か)")
	}

	// 4. Top-3 candidate fallback: when #1 has all qualities unavailable, #2 playable candidate wins.
	makePlugin := func(id, name, js string) *plugin.Source {
		t.Helper()
		dir := filepath.Join(t.TempDir(), id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		manifest := `{"id":"` + id + `","name":"` + name + `","version":"1.0.0","main":"index.js"}`
		if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(manifest), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "index.js"), []byte(js), 0o644); err != nil {
			t.Fatal(err)
		}
		s, err := plugin.StartSource(dir, plugin.SourceOptions{DataRoot: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Close)
		return s
	}
	kg := makePlugin("kugou-lite", "酷狗音乐 Lite", `
export function qualities() { return [{ id: "standard", size: 3000000 }]; }
export function stream({ id, quality }) { return { url: "https://kg.test/" + id, type: "mp3", quality }; }
`)
	ne := makePlugin("netease", "网易云音乐", `
export function search() {
  return {
    tracks: [
      { id: "dead_comp", name: "晴天", artists: [{ name: "周杰伦" }], album: { name: "合辑" }, duration: 269000 },
      { id: "good_alb", name: "晴天", artists: [{ name: "周杰伦" }], album: { name: "叶惠美" }, duration: 270000 },
    ],
  };
}
export function qualities({ id }) {
  if (id === "dead_comp") return [{ id: "hires", available: false }, { id: "lossless", available: false }];
  return [{ id: "hires", size: 50000000, available: true }];
}
export function stream({ id, quality }) { return { url: "https://ne.test/" + id, type: "flac", quality }; }
`)
	pluginsMap := map[string]*plugin.Source{"kugou-lite": kg, "netease": ne}
	c := &Content{
		Data:     &Data{Dir: t.TempDir()},
		Plugin:   func(id string) *plugin.Source { return pluginsMap[id] },
		Sources:  func() []*plugin.Source { return []*plugin.Source{kg, ne} },
		Chosen:   func() string { return "kugou-lite" },
		AutoBest: func() bool { return true },
		Post:     func(f func()) { f() },
	}
	tr := &model.Track{Source: "kugou-lite", ID: "kg1", Title: "晴天", Artists: []model.ArtistRef{{Name: "周杰伦"}}, Duration: 269 * time.Second}
	src, id, q, ok := c.ResolveBestTarget(tr)
	if !ok || src != "netease" || id != "good_alb" || q != "hires" {
		t.Fatalf("Top-3 playable fallback = (%q, %q, %q, %v), want (netease, good_alb, hires, true)", src, id, q, ok)
	}
}

func TestSelectBestQualityPrefersNonApproximateOverHigherApproximate(t *testing.T) {
	// Non-approximate lossless must beat approximate hires.
	best, ok := SelectBestQuality([]QualityCandidate{
		{Source: "kugou-lite", TrackID: "kg1", Option: model.QualityOption{ID: "lossless", Size: 20_000_000}, Approximate: false},
		{Source: "netease", TrackID: "ne_approx", Option: model.QualityOption{ID: "hires", Size: 60_000_000}, Approximate: true},
	}, "kugou-lite")
	if !ok || best.Source != "kugou-lite" || best.Option.ID != "lossless" {
		t.Fatalf("SelectBestQuality = %+v (ok=%v), want non-approximate kugou-lite lossless", best, ok)
	}

	// Only when no non-approximate source has a playable option should an approximate match win.
	best, ok = SelectBestQuality([]QualityCandidate{
		{Source: "kugou-lite", TrackID: "kg1", Option: model.QualityOption{ID: "lossless", Unavailable: true}, Approximate: false},
		{Source: "netease", TrackID: "ne_approx", Option: model.QualityOption{ID: "hires", Size: 60_000_000}, Approximate: true},
	}, "kugou-lite")
	if !ok || best.Source != "netease" || best.Option.ID != "hires" {
		t.Fatalf("SelectBestQuality fallback = %+v (ok=%v), want approximate netease hires", best, ok)
	}
}

func TestResolveBestTargetPrefersExactSourceOverApproximateHigherTier(t *testing.T) {
	makePlugin := func(id, name, js string) *plugin.Source {
		t.Helper()
		dir := filepath.Join(t.TempDir(), id)
		_ = os.MkdirAll(dir, 0o755)
		manifest := `{"id":"` + id + `","name":"` + name + `","version":"1.0.0","main":"index.js"}`
		if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(manifest), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "index.js"), []byte(js), 0o644); err != nil {
			t.Fatal(err)
		}
		s, err := plugin.StartSource(dir, plugin.SourceOptions{DataRoot: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Close)
		return s
	}
	kg := makePlugin("kugou-lite", "酷狗音乐 Lite", `
export function qualities({ id }) {
  return [{ id: "lossless", size: 20000000, available: true }];
}
export function stream({ id, quality }) { return { url: "https://kg.test/" + id, type: "flac", quality }; }
`)
	// NetEase returns only a Tier 1 approximate match (same title + duration, different artist & album) with Hi-Res.
	ne := makePlugin("netease", "网易云音乐", `
export function search({ query, kind }) {
  return {
    tracks: [
      { id: "approx_hi", name: "红茶", artists: [{ name: "完全不同的歌手" }], album: { name: "其他翻唱辑" }, duration: 195000 },
    ],
  };
}
export function qualities({ id }) {
  return [{ id: "hires", size: 55000000, available: true }];
}
export function stream({ id, quality }) { return { url: "https://ne.test/" + id, type: "flac", quality }; }
`)
	pluginsMap := map[string]*plugin.Source{"kugou-lite": kg, "netease": ne}
	c := &Content{
		Data:     &Data{Dir: t.TempDir()},
		Plugin:   func(id string) *plugin.Source { return pluginsMap[id] },
		Sources:  func() []*plugin.Source { return []*plugin.Source{kg, ne} },
		Chosen:   func() string { return "kugou-lite" },
		AutoBest: func() bool { return true },
		Post:     func(f func()) { f() },
	}
	tr := &model.Track{Source: "kugou-lite", ID: "kg1", Title: "红茶", Artists: []model.ArtistRef{{Name: "葛雨晴"}}, Album: model.AlbumRef{Name: "红茶"}, Duration: 195 * time.Second}
	src, id, q, ok := c.ResolveBestTarget(tr)
	if !ok || src != "kugou-lite" || id != "kg1" || q != "lossless" {
		t.Fatalf("ResolveBestTarget = (%q, %q, %q, %v), want exact (kugou-lite, kg1, lossless, true)", src, id, q, ok)
	}
	// Verify PeekBestTarget is populated by ResolveBestTarget.
	if pSrc, pID, pQ, pOK := c.PeekBestTarget(tr); !pOK || pSrc != "kugou-lite" || pID != "kg1" || pQ != "lossless" {
		t.Fatalf("PeekBestTarget = (%q, %q, %q, %v), want cached (kugou-lite, kg1, lossless, true)", pSrc, pID, pQ, pOK)
	}
}

func TestMatchTildeSubtitleAndCoreTitleSearchFallback(t *testing.T) {
	// 1. stripBracketed strips paired tilde/wave-dash subtitles while preserving unpaired tildes.
	if got := strings.TrimSpace(stripBracketed("Tea Funk ~上海紅茶館~")); got != "Tea Funk" {
		t.Fatalf("stripBracketed tilde = %q, want %q", got, "Tea Funk")
	}
	if got := strings.TrimSpace(stripBracketed("Lost Princess ～亡き王女の為のセプテット～")); got != "Lost Princess" {
		t.Fatalf("stripBracketed fullwidth tilde = %q, want %q", got, "Lost Princess")
	}
	if got := stripBracketed("上海紅茶館 ～ Chinese Tea"); got != "上海紅茶館 ～ Chinese Tea" {
		t.Fatalf("stripBracketed unpaired tilde altered string: %q", got)
	}

	// 2. Long tilde subtitle matches base title on another platform, while
	// version qualifiers inside tildes (~Instrumental~) still never cross-match.
	longSub := &model.Track{
		Source: "kugou-lite", ID: "kg_lp", Title: "Lost Princess ~亡き王女の為のセプテット~",
		Artists: []model.ArtistRef{{Name: "thj.quartet"}}, Album: model.AlbumRef{Name: "Jazz Funk"}, Duration: 312 * time.Second,
	}
	baseLP := &model.Track{
		Source: "netease", ID: "41667922", Title: "Lost Princess",
		Artists: []model.ArtistRef{{Name: "Thj.Quartet"}}, Album: model.AlbumRef{Name: "Jazz Funk"}, Duration: 312 * time.Second,
	}
	if got, sc := matchTrackScored(longSub, []*model.Track{baseLP}); got == nil || got.ID != "41667922" || sc.tier != 3 {
		t.Fatalf("matchTrackScored(long tilde subtitle) = (%+v, %+v), want Tier-3 match 41667922", got, sc)
	}
	instSub := &model.Track{
		Source: "kugou-lite", ID: "kg_inst", Title: "Tea Funk ~Instrumental~",
		Artists: []model.ArtistRef{{Name: "thj.quartet"}}, Album: model.AlbumRef{Name: "Jazz Funk Vol.2"}, Duration: 221 * time.Second,
	}
	vocalCand := &model.Track{
		Source: "netease", ID: "26461582", Title: "Tea Funk",
		Artists: []model.ArtistRef{{Name: "Thj.Quartet"}}, Album: model.AlbumRef{Name: "Jazz Funk Vol.2"}, Duration: 221 * time.Second,
	}
	if bad := matchTrack(instSub, []*model.Track{vocalCand}); bad != nil {
		t.Fatalf("expected ~Instrumental~ not to match non-instrumental track, got %+v", bad)
	}

	// 3. End-to-end searchBestMatches falls back to subtitle-stripped coreTitle + artist
	// when the full query returns unrelated tracks ranked by the CJK subtitle.
	makePlugin := func(id, name, js string) *plugin.Source {
		t.Helper()
		dir := filepath.Join(t.TempDir(), id)
		_ = os.MkdirAll(dir, 0o755)
		manifest := `{"id":"` + id + `","name":"` + name + `","version":"1.0.0","main":"index.js"}`
		if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(manifest), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "index.js"), []byte(js), 0o644); err != nil {
			t.Fatal(err)
		}
		s, err := plugin.StartSource(dir, plugin.SourceOptions{DataRoot: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Close)
		return s
	}
	ne := makePlugin("netease", "网易云音乐", `
export function search({ query }) {
  if (query.includes("上海紅茶館")) {
    return {
      tracks: [
        { id: "22636730", name: "上海紅茶館 ～ Chinese Tea", artists: [{ name: "上海アリス幻樂団" }], album: { name: "東方紅魔郷" }, duration: 255000 },
      ],
    };
  }
  if (query === "Tea Funk thj.quartet") {
    return {
      tracks: [
        { id: "26461582", name: "Tea Funk", artists: [{ name: "Thj.Quartet" }], album: { name: "Jazz Funk Vol.2" }, duration: 221000 },
      ],
    };
  }
  return { tracks: [] };
}
export function qualities({ id }) {
  return [{ id: "lossless", size: 28000000, available: true }];
}
export function stream({ id, quality }) { return { url: "https://ne.test/" + id, type: "flac", quality }; }
`)
	kg := makePlugin("kugou-lite", "酷狗音乐 Lite", `
export function qualities({ id }) {
  return [{ id: "high", size: 8400000, available: true }];
}
export function stream({ id, quality }) { return { url: "https://kg.test/" + id, type: "mp3", quality }; }
`)
	pluginsMap := map[string]*plugin.Source{"kugou-lite": kg, "netease": ne}
	c := &Content{
		Data:     &Data{Dir: t.TempDir()},
		Plugin:   func(id string) *plugin.Source { return pluginsMap[id] },
		Sources:  func() []*plugin.Source { return []*plugin.Source{kg, ne} },
		Chosen:   func() string { return "kugou-lite" },
		AutoBest: func() bool { return true },
		Post:     func(f func()) { f() },
	}
	tr := &model.Track{
		Source:   "kugou-lite",
		ID:       "kg_teafunk",
		Title:    "Tea Funk ~上海紅茶館~",
		Artists:  []model.ArtistRef{{Name: "thj.quartet"}},
		Album:    model.AlbumRef{Name: "Jazz Funk Vol.2"},
		Duration: 221 * time.Second,
	}
	src, id, q, ok := c.ResolveBestTarget(tr)
	if !ok || src != "netease" || id != "26461582" || q != "lossless" {
		t.Fatalf("ResolveBestTarget(Tea Funk ~上海紅茶館~) = (%q, %q, %q, %v), want (netease, 26461582, lossless, true)", src, id, q, ok)
	}
}
