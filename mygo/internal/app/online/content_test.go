package online

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

func TestSavingAnAlbumReadsItAgain(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "s")
	files := map[string]string{
		"plugin.json": `{"id":"s","name":"S","version":"1.0.0","main":"index.js"}`,
		"index.js": `export function saveAlbum({ id, on }) {
  if (id === "bad") throw Object.assign(new Error("no"), { code: "unavailable" });
  return null;
}`,
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s, err := plugin.StartSource(dir, plugin.SourceOptions{DataRoot: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	d := &Data{Dir: t.TempDir()}
	keep(t, d, "s@guest/zh-CN/album/1", "s@guest/zh-CN/album/bad")
	done := make(chan error, 1)
	c := &Content{Data: d, Plugin: func(string) *plugin.Source { return s }, Post: func(f func()) { f() }}

	c.SaveAlbum("s", "bad", true, func(err error) { done <- err })
	if err := <-done; err == nil {
		t.Error("a failed save was told as done")
	}
	if !kept(d, "s@guest/zh-CN/album/bad") {
		t.Error("a failed save dropped the album")
	}
	c.SaveAlbum("s", "1", true, func(err error) { done <- err })
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if kept(d, "s@guest/zh-CN/album/1") {
		t.Error("the album saved is still kept as it was")
	}
}

func TestTrackQualitiesMergesManifestDefaults(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "q")
	files := map[string]string{
		"plugin.json": `{
			"id": "q", "name": "Q", "version": "1.0.0", "main": "index.js",
			"qualities": [
				{"id": "high", "label": "极高 320k", "shortLabel": "320k", "description": "320 kbps", "group": "音质", "default": true},
				{"id": "lossless", "label": "无损 FLAC", "shortLabel": "无损", "description": "FLAC", "group": "音质"},
				{"id": "hires", "label": "Hi-Res", "shortLabel": "Hi-Res", "group": "音质"}
			]
		}`,
		"index.js": `
let calls = 0;
export function qualities({ id }) {
  calls++;
  if (calls > 1) throw new Error("expected cache hit");
  return [
    { id: "lossless", size: 30000000, bitRate: 960000 },
    { id: "hires", available: false, reason: "VIP" },
    { id: "custom" }
  ];
}
`,
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s, err := plugin.StartSource(dir, plugin.SourceOptions{DataRoot: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)

	c := &Content{Data: &Data{Dir: t.TempDir()}, Plugin: func(string) *plugin.Source { return s }, Post: func(f func()) { f() }}
	if srcQ := c.SourceQualities("q"); len(srcQ) != 3 || srcQ[0].ID != "high" || !srcQ[0].Default {
		t.Fatalf("SourceQualities = %+v", srcQ)
	}
	tr := &model.Track{Source: "q", ID: "t1"}
	run := func() ([]model.QualityOption, error) {
		ch := make(chan struct {
			opts []model.QualityOption
			err  error
		}, 1)
		c.TrackQualities(tr, func(opts []model.QualityOption, err error) {
			ch <- struct {
				opts []model.QualityOption
				err  error
			}{opts, err}
		})
		res := <-ch
		return res.opts, res.err
	}
	opts, err := run()
	if err != nil {
		t.Fatal(err)
	}
	if len(opts) != 3 {
		t.Fatalf("len = %d: %+v", len(opts), opts)
	}
	if opts[0].ID != "lossless" || opts[0].Label != "无损 FLAC" || opts[0].ShortLabel != "无损" ||
		opts[0].Description != "FLAC" || opts[0].Group != "音质" || opts[0].Size != 30000000 || opts[0].BitRate != 960000 {
		t.Errorf("opts[0] = %+v", opts[0])
	}
	if opts[1].ID != "hires" || opts[1].Label != "Hi-Res" || opts[1].Group != "音质" || !opts[1].Unavailable || opts[1].Reason != "VIP" {
		t.Errorf("opts[1] = %+v", opts[1])
	}
	if opts[2].ID != "custom" || opts[2].Label != "custom" || opts[2].ShortLabel != "custom" {
		t.Errorf("opts[2] = %+v", opts[2])
	}
	// Reopening the menu after another tier has been cached uses that
	// file's size, without modifying the cached plugin response.
	g := newRig(t)
	c.QualityStreams = g.streams
	st, _ := g.r.stream("q", "t1", "lossless")
	if err := g.streams.Audio.Cache("q@guest/lossless/t1", st); err != nil {
		t.Fatal(err)
	}
	// Second call must hit memory cache (JS throws if called twice).
	if opts2, err := run(); err != nil || len(opts2) != 3 {
		t.Fatalf("cached call failed: %+v, %v", opts2, err)
	}
	if got := c.MeasuredAudio("q", "t1", "lossless"); got.Size != 1024 || opts[0].Size != 30000000 {
		t.Fatalf("cached facts=%+v, original=%+v", got, opts[0])
	}
}

func TestTrackQualitiesFallsBackOnError(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "qerr")
	files := map[string]string{
		"plugin.json": `{"id":"qerr","name":"QErr","version":"1.0.0","main":"index.js","qualities":[{"id":"high","label":"极高"}]}`,
		"index.js":    `export function qualities() { throw new Error("boom"); }`,
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s, err := plugin.StartSource(dir, plugin.SourceOptions{DataRoot: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)

	c := &Content{Data: &Data{Dir: t.TempDir()}, Plugin: func(string) *plugin.Source { return s }, Post: func(f func()) { f() }}
	ch := make(chan error, 1)
	var got []model.QualityOption
	c.TrackQualities(&model.Track{Source: "qerr", ID: "t1"}, func(opts []model.QualityOption, err error) {
		got = opts
		ch <- err
	})
	if err := <-ch; err == nil {
		t.Fatal("expected error from failing qualities op")
	}
	if len(got) != 1 || got[0].ID != "high" {
		t.Fatalf("expected static manifest fallback on error, got %+v", got)
	}
}

func TestContentFallbackDelegatesQualitiesAndLyrics(t *testing.T) {
	makePlugin := func(id, manifest, js string) *plugin.Source {
		t.Helper()
		dir := filepath.Join(t.TempDir(), id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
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

	kg := makePlugin("kugou-lite",
		`{"id":"kugou-lite","name":"KG","version":"1.0.0","main":"index.js","qualities":[{"id":"standard","label":"标准"},{"id":"high","label":"极高"}]}`,
		`export function stream() { return { url: "https://kg.test/1.mp3", type: "mp3", quality: "high" }; }
		 export function qualities() { return [{ id: "standard" }, { id: "high" }]; }
		 export function lyrics() { return { lrc: "[00:01.00]KG lyric" }; }`,
	)
	ne := makePlugin("netease",
		`{"id":"netease","name":"NE","version":"1.0.0","main":"index.js","qualities":[{"id":"standard","label":"标准"},{"id":"high","label":"极高"},{"id":"hires","label":"Hi-Res"},{"id":"jymaster","label":"超清母带"}]}`,
		`export function stream({ id, quality }) { return { url: "https://ne.test/" + id + ".flac", type: "flac", quality }; }
		 export function qualities({ id }) { return [{ id: "standard" }, { id: "high" }, { id: "hires", bitRate: 1999000, description: "id=" + id }, { id: "jymaster", bitRate: 2800000 }]; }
		 export function lyrics({ id }) { return { lrc: "[00:01.00]NE lyric " + id }; }`,
	)

	pluginsMap := map[string]*plugin.Source{"kugou-lite": kg, "netease": ne}
	c := &Content{
		Data:   &Data{Dir: t.TempDir()},
		Plugin: func(id string) *plugin.Source { return pluginsMap[id] },
		Post:   func(f func()) { f() },
	}
	tr := &model.Track{Source: "kugou-lite", ID: "hash1|0|0|200", Fallback: &model.TrackRef{Source: "netease", ID: "186016"}}

	src, id := c.PlaybackSource(tr)
	if src != "netease" || id != "186016" {
		t.Fatalf("PlaybackSource = (%q, %q), want (netease, 186016)", src, id)
	}
	ch := make(chan []model.QualityOption, 1)
	c.TrackQualities(tr, func(opts []model.QualityOption, err error) {
		if err != nil {
			t.Errorf("TrackQualities err: %v", err)
		}
		ch <- opts
	})
	opts := <-ch
	if len(opts) != 3 || opts[2].ID != "hires" || opts[2].Label != "Hi-Res" || opts[2].Description != "id=186016" {
		t.Fatalf("delegated TrackQualities = %+v", opts)
	}
	if lyr := c.Lyrics(tr); lyr == nil || len(lyr.Lines) == 0 || lyr.Lines[0].Text != "NE lyric 186016" {
		t.Fatalf("delegated Lyrics = %+v", lyr)
	}

	// When netease plugin is absent, PlaybackSource falls back to kugou-lite.
	delete(pluginsMap, "netease")
	src, id = c.PlaybackSource(tr)
	if src != "kugou-lite" || id != "hash1|0|0|200" {
		t.Fatalf("without netease: PlaybackSource = (%q, %q)", src, id)
	}
	c.TrackQualities(tr, func(opts []model.QualityOption, err error) {
		if err != nil {
			t.Errorf("fallback TrackQualities err: %v", err)
		}
		ch <- opts
	})
	if fbOpts := <-ch; len(fbOpts) != 2 {
		t.Fatalf("fallback TrackQualities = %+v, want 2 kugou tiers", fbOpts)
	}
}

func TestEnrichPlaylistDetailBackfillsFallbackArtistIDs(t *testing.T) {
	neDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(neDir, "plugin.json"), []byte(`{"id":"netease","name":"NetEase","version":"1.0.0","main":"index.js"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(neDir, "index.js"), []byte(`
export function album({ id }) {
  if (id === "156739918") {
    return {
      album: { id: "156739918", name: "精卫", artists: [{ id: "32977699", name: "Jakub狗子哥" }] },
      tracks: [
        { id: "2007733647", name: "精卫琵琶版", artists: [{ id: "32977699", name: "Jakub狗子哥" }], album: { id: "156739918", name: "精卫" } },
      ],
    };
  }
  return null;
}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	ne, err := plugin.StartSource(neDir, plugin.SourceOptions{DataRoot: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer ne.Close()

	c := &Content{
		Data: &Data{Dir: t.TempDir()},
		Plugin: func(id string) *plugin.Source {
			if id == "netease" {
				return ne
			}
			return nil
		},
		Post: func(fn func()) { fn() },
	}
	tr := &model.Track{
		Source:   "kugou-lite",
		ID:       "hash|0|0|144",
		Title:    "精卫琵琶版",
		Artists:  []model.ArtistRef{{ID: "", Name: "Jakub狗子哥"}},
		Album:    model.AlbumRef{ID: "156739918", Name: "精卫"},
		Fallback: &model.TrackRef{Source: "netease", ID: "2007733647"},
	}
	detail := &model.PlaylistDetail{
		Playlist: model.Playlist{ID: "pl1", Tracks: []*model.Track{tr}},
		Rows:     []model.PlaylistRow{{Track: tr}},
	}
	if !NeedsFallbackEnrich(detail) {
		t.Fatal("expected NeedsFallbackEnrich = true before backfill")
	}
	c.EnrichPlaylistDetail(detail)
	if NeedsFallbackEnrich(detail) {
		t.Fatal("expected NeedsFallbackEnrich = false after backfill")
	}
	if len(tr.Artists) != 1 || tr.Artists[0].ID != "32977699" || tr.Artists[0].Name != "Jakub狗子哥" {
		t.Fatalf("unexpected enriched artists: %+v", tr.Artists)
	}
	// A stale restored queue track (empty artist ID) is enriched directly from disk cache.
	stale := &model.Track{
		Source:   "kugou-lite",
		ID:       "hash|0|0|144",
		Title:    "精卫琵琶版",
		Artists:  []model.ArtistRef{{ID: "", Name: "Jakub狗子哥"}},
		Album:    model.AlbumRef{ID: "156739918", Name: "精卫"},
		Fallback: &model.TrackRef{Source: "netease", ID: "2007733647"},
	}
	enriched := c.EnrichTrackFromCache(stale)
	if len(enriched.Artists) != 1 || enriched.Artists[0].ID != "32977699" {
		t.Fatalf("EnrichTrackFromCache = %+v, want artist ID 32977699", enriched.Artists)
	}
}

func TestEnrichPlaylistDetailRecoversCrossDevicePlaceholderByMD5(t *testing.T) {
	neDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(neDir, "plugin.json"), []byte(`{"id":"netease","name":"NetEase","version":"1.0.0","main":"index.js"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(neDir, "index.js"), []byte(`
export function search({ query }) {
  return {
    tracks: [
      {
        id: "1951069525",
        name: "精卫",
        artists: [{ id: "32099752", name: "30年前，50年后" }],
        album: { id: "137950781", name: "丧失年轻，勿失年华", imageUrl: "https://p2.music.126.net/cover.jpg" },
        duration: 176181,
      },
    ],
  };
}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	ne, err := plugin.StartSource(neDir, plugin.SourceOptions{DataRoot: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer ne.Close()

	c := &Content{
		Data: &Data{Dir: t.TempDir()},
		Plugin: func(id string) *plugin.Source {
			if id == "netease" {
				return ne
			}
			return nil
		},
		Sources: func() []*plugin.Source { return []*plugin.Source{ne} },
		Post:    func(fn func()) { fn() },
	}
	// Simulates Windows opening a Kugou playlist containing a track force-added
	// on macOS: no local storage.json externalTracks, Fallback == nil, ID has
	// md5("netease:1951069525") = c929bc1b72e5fb974f2ffe149b1b0f29 with |0|0|.
	placeholder := &model.Track{
		Source:      "kugou-lite",
		ID:          "c929bc1b72e5fb974f2ffe149b1b0f29|0|0|176",
		Title:       "精卫",
		Artists:     []model.ArtistRef{{ID: "", Name: "30年前，50年后"}},
		Album:       model.AlbumRef{ID: "", Name: ""},
		Duration:    176 * time.Second,
		Unavailable: true,
	}
	detail := &model.PlaylistDetail{
		Playlist: model.Playlist{ID: "pl-huayu", Tracks: []*model.Track{placeholder}},
		Rows:     []model.PlaylistRow{{Track: placeholder}},
	}
	if !NeedsFallbackEnrich(detail) {
		t.Fatal("expected NeedsFallbackEnrich = true for cross-device placeholder")
	}
	c.EnrichPlaylistDetail(detail)
	if placeholder.Unavailable {
		t.Fatal("expected recovered placeholder to become playable")
	}
	if placeholder.Fallback == nil || placeholder.Fallback.Source != "netease" || placeholder.Fallback.ID != "1951069525" {
		t.Fatalf("unexpected recovered fallback: %+v", placeholder.Fallback)
	}
	if len(placeholder.Artists) != 1 || placeholder.Artists[0].ID != "32099752" {
		t.Fatalf("unexpected recovered artists: %+v", placeholder.Artists)
	}
	if placeholder.Album.ID != "137950781" || placeholder.Album.Name != "丧失年轻，勿失年华" {
		t.Fatalf("unexpected recovered album: %+v", placeholder.Album)
	}

	// Subsequent cache-only enrichment recovers a restored queue track instantly.
	restored := &model.Track{
		Source:      "kugou-lite",
		ID:          "c929bc1b72e5fb974f2ffe149b1b0f29|0|0|176",
		Title:       "精卫",
		Artists:     []model.ArtistRef{{ID: "", Name: "30年前，50年后"}},
		Unavailable: true,
	}
	fromCache := c.EnrichTrackFromCache(restored)
	if fromCache.Fallback == nil || fromCache.Fallback.Source != "netease" || len(fromCache.Artists) != 1 || fromCache.Artists[0].ID != "32099752" {
		t.Fatalf("EnrichTrackFromCache failed for cross-device placeholder: %+v", fromCache)
	}
}
