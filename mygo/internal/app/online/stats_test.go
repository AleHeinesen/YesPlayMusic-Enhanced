package online

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

func TestPickBestTrackStatsRanking(t *testing.T) {
	// 1. Highest comments wins even if another platform has more likes.
	got := pickBestTrackStats([]model.TrackStats{
		{Likes: 9000, Comments: 100},
		{Likes: 500, Comments: 350},
		{Likes: 8000, Comments: 200},
	})
	if got.Comments != 350 || got.Likes != 500 {
		t.Fatalf("highest comments: got %+v, want {Likes:500 Comments:350}", got)
	}

	// 2. Tied comments -> highest likes wins.
	got = pickBestTrackStats([]model.TrackStats{
		{Likes: 200, Comments: 500},
		{Likes: 1200, Comments: 500},
		{Likes: 800, Comments: 500},
	})
	if got.Comments != 500 || got.Likes != 1200 {
		t.Fatalf("tied comments: got %+v, want {Likes:1200 Comments:500}", got)
	}

	// 3. Tied comments & tied likes -> earlier platform (default order) wins.
	// Verify by checking that zero entries are skipped and first tie is kept.
	got = pickBestTrackStats([]model.TrackStats{
		{Likes: 0, Comments: 0},
		{Likes: 100, Comments: 50},
		{Likes: 100, Comments: 50},
	})
	if got.Comments != 50 || got.Likes != 100 {
		t.Fatalf("tied both: got %+v, want {Likes:100 Comments:50}", got)
	}

	// 4. All zero -> returns zero so UI hides both counts.
	got = pickBestTrackStats([]model.TrackStats{
		{Likes: 0, Comments: 0},
		{Likes: 0, Comments: 0},
	})
	if got.Comments != 0 || got.Likes != 0 {
		t.Fatalf("all zero: got %+v, want zero", got)
	}
}

func startStatsTestPlugin(t *testing.T, id, js string) *plugin.Source {
	t.Helper()
	dir := filepath.Join(t.TempDir(), id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(`{"id":"`+id+`","name":"`+id+`","version":"1.0.0","main":"index.js"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.js"), []byte(js), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := plugin.StartSource(dir, plugin.SourceOptions{DataRoot: t.TempDir()})
	if err != nil {
		t.Fatalf("start %s: %v", id, err)
	}
	t.Cleanup(s.Close)
	return s
}

func TestTrackStatsCrossPlatformFallbackRanking(t *testing.T) {
	kugou := startStatsTestPlugin(t, "kugou", `
export function comments(){return {total:5,comments:[]}}
export function stream() { return { url: "https://kg.test/1.mp3", type: "mp3" }; }
export function trackStats({ id }) { return { likes: 12, comments: 5 }; }
`)
	qq := startStatsTestPlugin(t, "qq", `
export function stream() { return { url: "https://qq.test/1.mp3", type: "mp3" }; }
export function search({ query }) {
  return { tracks: [{ id: "qq_1", name: "晴天", artists: [{ name: "周杰伦" }], duration: 269000 }] };
}
export function trackStats({ id }) { return { likes: 99999, comments: 2000 }; }
`)
	netease := startStatsTestPlugin(t, "netease", `
export function stream() { return { url: "https://ne.test/1.mp3", type: "mp3" }; }
export function search({ query }) {
  return { tracks: [{ id: "ne_1", name: "晴天", artists: [{ name: "周杰伦" }], duration: 269000 }] };
}
export function trackStats({ id }) { return { likes: 50000, comments: 8000 }; }
`)

	posts := make(chan func(), 32)
	byID := map[string]*plugin.Source{"kugou": kugou, "qq": qq, "netease": netease}
	c := &Content{
		Data:    &Data{Dir: t.TempDir()},
		Plugin:  func(id string) *plugin.Source { return byID[id] },
		Sources: func() []*plugin.Source { return []*plugin.Source{kugou, qq, netease} },
		Post:    func(fn func()) { posts <- fn },
	}

	waitStats := func(r *Result[model.TrackStats]) model.TrackStats {
		t.Helper()
		if r == nil {
			t.Fatal("TrackStats returned nil")
		}
		timeout := time.After(5 * time.Second)
		for {
			if !r.Loading().Peek() {
				if v := r.Value().Peek(); v != nil {
					return *v
				}
				return model.TrackStats{}
			}
			select {
			case fn := <-posts:
				fn()
			case <-timeout:
				t.Fatal("TrackStats timed out")
			}
		}
	}

	// Playable on current platform -> uses current platform stats directly,
	// even when AutoBest selected a higher-quality stream from another platform!
	playable := &model.Track{
		Source:   "kugou",
		ID:       "kg_ok",
		Title:    "晴天",
		Artists:  []model.ArtistRef{{Name: "周杰伦"}},
		Duration: 269 * time.Second,
	}
	c.AutoBest = func() bool { return true }
	c.best = map[string]QualityCandidate{
		c.bestCacheKey(playable): {Source: "netease", TrackID: "ne_1", Option: model.QualityOption{ID: "hires"}},
	}
	if got := waitStats(c.TrackStats(playable)); got.Comments != 5 || got.Likes != 12 || got.CommentKey != c.CommentScope("kugou", "kg_ok").Key {
		t.Fatalf("playable track stats with AutoBest = %+v, want kugou {12 5}", got)
	}

	if src, id := c.CommentsSource(playable); src != "kugou" || id != "kg_ok" {
		t.Fatalf("AutoBest changed comment target to %s %s", src, id)
	}

	// Unavailable on current platform -> queries other platforms and picks NetEase (8000 comments > QQ 2000).
	unavailable := &model.Track{
		Source:      "kugou",
		ID:          "kg_missing",
		Title:       "晴天",
		Artists:     []model.ArtistRef{{Name: "周杰伦"}},
		Duration:    269 * time.Second,
		Unavailable: true,
	}
	if got := waitStats(c.TrackStats(unavailable)); got.Comments != 8000 || got.Likes != 50000 {
		t.Fatalf("unavailable track stats = %+v, want netease {50000 8000}", got)
	}

	// Runtime fallback (current platform failed to play at runtime) -> also ranks other platforms.
	rtFallback := &model.Track{
		Source:   "kugou",
		ID:       "kg_rtfail",
		Title:    "晴天",
		Artists:  []model.ArtistRef{{Name: "周杰伦"}},
		Duration: 269 * time.Second,
	}
	c.runtimeFallback = map[string]QualityCandidate{
		c.bestCacheKey(rtFallback): {Source: "qq", TrackID: "qq_1", Option: model.QualityOption{ID: "high"}},
	}
	if got := waitStats(c.TrackStats(rtFallback)); got.Comments != 8000 || got.Likes != 50000 {
		t.Fatalf("runtime-fallback track stats = %+v, want netease {50000 8000}", got)
	}
}
