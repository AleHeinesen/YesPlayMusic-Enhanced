package online

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/cache"
	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

func TestMatchTrackConfidence(t *testing.T) {
	target := &model.Track{
		Title:    "晴天 (Live)",
		Artists:  []model.ArtistRef{{Name: "周杰伦"}},
		Duration: 269 * time.Second,
	}
	candidates := []*model.Track{
		{ID: "unavail", Title: "晴天", Artists: []model.ArtistRef{{Name: "周杰伦"}}, Duration: 269 * time.Second, Unavailable: true},
		{ID: "wrong-dur", Title: "晴天", Artists: []model.ArtistRef{{Name: "周杰伦"}}, Duration: 280 * time.Second},
		{ID: "wrong-artist", Title: "晴天", Artists: []model.ArtistRef{{Name: "翻唱歌手"}}, Duration: 269 * time.Second},
		{ID: "farther", Title: "晴天（正式版）", Artists: []model.ArtistRef{{Name: "周杰伦"}}, Duration: 271 * time.Second},
		{ID: "closest", Title: "晴天", Artists: []model.ArtistRef{{Name: "周杰伦 / 合唱"}}, Duration: 270 * time.Second},
	}
	got := matchTrack(target, candidates)
	if got == nil || got.ID != "closest" {
		t.Fatalf("matchTrack = %+v, want closest", got)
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
	ne := makePlugin("netease", "网易云音乐", `,"qualities":[{"id":"high","label":"极高"},{"id":"jymaster","label":"超清母带"}]`, `
let calls = 0;
export function search({ query }) {
  calls++;
  if (calls > 1) throw new Error("expected cached search result");
  return { tracks: [{ id: "186016", name: "晴天", artists: [{ name: "周杰伦" }], duration: 269000 }] };
}
export function qualities({ id }) {
  return [{ id: "high", bitRate: 320000 }, { id: "jymaster", bitRate: 2800000 }];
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
