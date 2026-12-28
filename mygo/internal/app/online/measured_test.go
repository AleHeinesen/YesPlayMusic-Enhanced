package online

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/cache"
	"github.com/qier222/YesPlayMusic/mygo/internal/model"
)

func measurementCandidates() []QualityCandidate {
	return []QualityCandidate{
		{Source: "a", TrackID: "1", Option: model.QualityOption{ID: "lossless", Size: 90 << 20}},
		{Source: "b", TrackID: "2", Option: model.QualityOption{ID: "lossless", Size: 30 << 20}},
		{Source: "unavailable", TrackID: "3", Option: model.QualityOption{ID: "hires", Unavailable: true}},
		{Source: "processed", TrackID: "4", Option: model.QualityOption{ID: "master"}},
		{Source: "lower", TrackID: "5", Option: model.QualityOption{ID: "high"}},
		{Source: "approx", TrackID: "6", Approximate: true, Option: model.QualityOption{ID: "hires"}},
	}
}

func TestSelectBestUsesActualSizeAndReusesWinner(t *testing.T) {
	var hits, calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Range", "bytes 0-2047/51905883")
		w.Header().Set("Content-Type", "audio/flac")
		w.WriteHeader(206)
		header := make([]byte, 2048)
		copy(header, "fLaC")
		w.Write(header)
	}))
	defer srv.Close()
	s := &Streams{Audio: cache.NewAudio(t.TempDir()), Preview: func(src, id, q string) (*model.AudioStream, error) {
		calls.Add(1)
		switch src {
		case "a":
			return &model.AudioStream{URL: srv.URL, Quality: q, Size: 40000000, SizeVerified: true}, nil
		case "b":
			return &model.AudioStream{URL: srv.URL, Quality: q, Size: 1000}, nil
		}
		t.Errorf("probed ineligible source %s", src)
		return nil, fmt.Errorf("bad source")
	}, Stream: func(src, id, q string) (*model.AudioStream, error) { return nil, fmt.Errorf("duplicate lookup") }}
	c := &Content{QualityStreams: s}
	in := measurementCandidates()
	best, ok := c.selectBest(in, "a", time.Now().Add(time.Second))
	if !ok || best.Source != "b" || best.Option.Size != 51905883 || !best.Option.SizeVerified || calls.Load() != 2 || hits.Load() != 1 {
		t.Fatalf("best=%+v calls=%d probes=%d", best, calls.Load(), hits.Load())
	}
	if in[1].Option.Size != 30<<20 {
		t.Fatal("mutated catalog")
	}
	var announced []string
	s.Selected = func(src, id, q string) { announced = append(announced, src+"/"+id+"/"+q) }
	got, err := s.freshTarget("b", "2", "lossless")
	if err != nil || got.Size != 51905883 || !got.SizeVerified {
		t.Fatalf("lost selected ticket: %+v %v", got, err)
	}
	if m := c.MeasuredAudio("b", "2", "lossless"); m.Size != 51905883 {
		t.Fatalf("menu measurement: %+v", m)
	}
	if m := c.MeasuredAudio("b", "2", "hires"); m.Size != 0 {
		t.Fatal("quality leak")
	}
	c.Account = func(string) string { return "another" }
	if m := c.MeasuredAudio("b", "2", "lossless"); m.Size != 0 {
		t.Fatal("account leak")
	}
	if _, err = s.freshTarget("b", "2", "lossless"); err == nil {
		t.Fatal("reused a consumed ticket")
	}
	if len(announced) != 1 || announced[0] != "b/2/lossless" {
		t.Fatal("unexpected selected streams", announced)
	}
}

func TestSizeInspectionSkipsSingleWinnerAndBoundsSlowSources(t *testing.T) {
	var calls atomic.Int32
	gate := make(chan struct{})
	defer close(gate)
	s := &Streams{Audio: cache.NewAudio(t.TempDir()), Preview: func(src, id, q string) (*model.AudioStream, error) {
		calls.Add(1)
		if src == "a" {
			<-gate
		}
		return &model.AudioStream{URL: "https://example.invalid", Size: 3000, SizeVerified: true}, nil
	}}
	c := &Content{QualityStreams: s}
	in := measurementCandidates()
	best, _ := c.selectBest(in[1:], "b", time.Now().Add(time.Second))
	if best.Source != "b" || calls.Load() != 0 {
		t.Fatal("probed single highest tier")
	}
	start := time.Now()
	best, _ = c.selectBest(in, "a", start.Add(120*time.Millisecond))
	if best.Source != "b" || time.Since(start) > time.Second {
		t.Fatal("waited for a stalled source or picked an unverified estimate")
	}
}

func TestSizeInspectionFallsBackToCatalogAndHonorsTiers(t *testing.T) {
	c := &Content{QualityStreams: &Streams{Audio: cache.NewAudio(t.TempDir()), Preview: func(src, id, q string) (*model.AudioStream, error) {
		return nil, fmt.Errorf("no ticket")
	}}}
	in := measurementCandidates()
	best, _ := c.selectBest(in, "b", time.Now().Add(time.Second))
	if best.Source != "a" || best.Option.SizeVerified {
		t.Fatal(best)
	}
	in[2].Option.Unavailable = false
	in[0].Option.SizeVerified = true
	best, _ = c.selectBest(in, "a", time.Now().Add(time.Second))
	if best.Source != "unavailable" {
		t.Fatal("size overrode tier")
	}
}

func TestReadyWaitsForAutoBestEvenWithBaseCache(t *testing.T) {
	s := &Streams{Audio: cache.NewAudio(t.TempDir()), AutoBestEnabled: func() bool { return true },
		ResolveBest:     func(*model.Track) (string, string, string, bool) { return "b", "2", "lossless", true },
		OverrideQuality: func(*model.Track) string { return "" }}
	tr := &model.Track{Source: "a", ID: "1"}
	s.preload(s.Key(tr), &model.AudioStream{URL: "https://example.invalid"})
	if _, ok := s.Ready(tr); ok {
		t.Fatal("cached base bypassed unresolved comparison")
	}
}

func TestPrefetchHandlesChangedAutoBestTargetOnce(t *testing.T) {
	g := newRig(t)
	var resolved atomic.Bool
	g.streams.AutoBestEnabled = func() bool { return true }
	g.streams.ResolveBest = func(*model.Track) (string, string, string, bool) {
		resolved.Store(true)
		return "alt", "matched", "lossless", true
	}
	g.streams.Delegate = func(tr *model.Track) (string, string) {
		if resolved.Load() && tr.ID == "b" {
			return "alt", "matched"
		}
		return tr.Source, tr.ID
	}
	g.streams.OverrideQuality = func(tr *model.Track) string {
		if resolved.Load() && tr.ID == "b" {
			return "lossless"
		}
		return ""
	}
	g.streams.Stream = func(src, id, q string) (*model.AudioStream, error) {
		if g.r.count(id) > 0 {
			t.Error("repeated auto-best prefetch")
			return nil, fmt.Errorf("duplicate")
		}
		return g.r.stream(src, id, q)
	}
	q := songs("a", "b")
	g.pf.Follow(q[0], q[1:], true)
	until(t, "prefetch stopped", func() bool {
		g.pf.mu.Lock()
		defer g.pf.mu.Unlock()
		return resolved.Load() && !g.pf.pumping
	})
	if !g.streams.Audio.Has("alt@guest/lossless/matched") {
		t.Fatal("missing alternate")
	}
}

func TestSizeInspectionKeepsUnmeasurableTicketAndIgnoresDowngrade(t *testing.T) {
	s := &Streams{Audio: cache.NewAudio(t.TempDir()), Preview: func(src, id, q string) (*model.AudioStream, error) {
		if src == "a" {
			return &model.AudioStream{URL: "https://a.test/t", SizeVerified: true, Size: 10000000, Quality: "high"}, nil
		}
		return &model.AudioStream{URL: "https://b.test/t.m3u8", Quality: q}, nil
	}, Stream: func(src, id, q string) (*model.AudioStream, error) { return nil, fmt.Errorf("duplicate") }}
	c := &Content{QualityStreams: s}
	best, _ := c.selectBest(measurementCandidates(), "a", time.Now().Add(time.Second))
	if best.Source != "b" || best.Option.SizeVerified {
		t.Fatalf("downgrade counted: %+v", best)
	}
	if st, err := s.freshTarget("b", "2", "lossless"); err != nil || st.URL != "https://b.test/t.m3u8" {
		t.Fatal(st, err)
	}
}

func TestAutoBestComparisonFromCacheDoesNotResolveTwice(t *testing.T) {
	g := newRig(t)
	st, _ := g.r.stream("a", "1", "lossless")
	st.Quality = "lossless"
	if err := g.streams.Audio.Cache("a@guest/lossless/1", st); err != nil {
		t.Fatal(err)
	}
	g.streams.Preview = func(src, id, q string) (*model.AudioStream, error) {
		if src == "a" {
			t.Error("resolved already cached file")
		}
		return &model.AudioStream{URL: "https://b.test/song", SizeVerified: true, Size: 512}, nil
	}
	c := &Content{QualityStreams: g.streams}
	selected, _ := c.selectBest(measurementCandidates(), "b", time.Now().Add(time.Second))
	if selected.Source != "a" || selected.Option.Size != 1024 || !selected.Option.SizeVerified {
		t.Fatal(selected)
	}
}
