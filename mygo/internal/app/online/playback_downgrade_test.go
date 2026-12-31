package online

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/cache"
	"github.com/qier222/YesPlayMusic/mygo/internal/model"
)

func downgradePlan(t *testing.T, base, other string) (*Content, *Streams, *model.Track) {
	t.Helper()
	tr := &model.Track{Source: base, ID: "original", Title: "To Victory", Duration: 164310 * time.Millisecond}
	c := &Content{AutoBest: func() bool { return true }}
	first := QualityCandidate{Source: base, TrackID: tr.ID, Option: model.QualityOption{ID: "hires"}, checkedAt: time.Now()}
	first.retries = playbackRetries(first, []QualityCandidate{
		{Source: "approx", TrackID: "other", Option: model.QualityOption{ID: "hires"}, Approximate: true},
		{Source: "locked", TrackID: "other", Option: model.QualityOption{ID: "hires", Unavailable: true}},
		{Source: base, TrackID: tr.ID, Option: model.QualityOption{ID: "lossless"}},
		{Source: other, TrackID: "matched", Option: model.QualityOption{ID: "lossless"}},
		{Source: base, TrackID: tr.ID, Option: model.QualityOption{ID: "high"}},
		{Source: other, TrackID: "matched", Option: model.QualityOption{ID: "standard"}},
	}, base)
	c.best = map[string]QualityCandidate{c.bestCacheKey(tr): first}
	s := &Streams{Audio: cache.NewAudio(t.TempDir()), Delegate: c.PlaybackSource, OverrideQuality: c.PlaybackQualityOverride,
		AutoBestEnabled: c.AutoBest, ResolveBest: c.ResolveBestTarget, OpenPlayback: c.OpenPlayback}
	c.QualityStreams = s
	return c, s, tr
}

func highMP3() *model.AudioStream {
	return &model.AudioStream{URL: "file:///original.mp3", Type: "mp3", Quality: "high", BitRate: 336000, SampleRate: 44100, Size: 6903287}
}

func TestAutoBestDowngradeAcrossSources(t *testing.T) {
	sources := []string{"kugou-lite", "netease", "multisource"}
	for _, base := range sources {
		for _, other := range sources {
			if base == other {
				continue
			}
			t.Run(base+"-"+other, func(t *testing.T) {
				_, s, tr := downgradePlan(t, base, other)
				var calls []string
				s.Stream = func(src, id, q string) (*model.AudioStream, error) {
					calls = append(calls, src+"/"+q)
					if src == base {
						return highMP3(), nil
					}
					return &model.AudioStream{URL: "file:///matched.flac", Quality: q, Type: "flac"}, nil
				}
				for range 2 {
					st, err := s.Resolve(tr)
					if err != nil || st.Quality != "lossless" || s.Key(tr) != other+"@guest/lossless/matched" {
						t.Fatalf("stream=%+v err=%v route=%s calls=%v", st, err, s.Key(tr), calls)
					}
				}
				if !slices.Equal(calls, []string{base + "/hires", base + "/lossless", other + "/lossless", other + "/lossless"}) {
					t.Fatal(calls)
				}
			})
		}
	}
}

func TestAutoBestDowngradeKeepsBestPlayable(t *testing.T) {
	for _, mode := range []string{"worse", "improve", "cancel", "superseded", "no-quality", "echoed", "same-source", "met", "manual"} {
		t.Run(mode, func(t *testing.T) {
			c, s, tr := downgradePlan(t, "a", "b")
			var calls []string
			s.Stream = func(src, id, q string) (*model.AudioStream, error) {
				calls = append(calls, src+"/"+q)
				if q == "hires" {
					st := highMP3()
					switch mode {
					case "echoed":
						st.Quality = q
					case "no-quality":
						st.Quality = ""
					case "improve":
						st.Quality = "standard"
						st.BitRate = 128000
					case "met":
						st.Quality = "hires"
						st.Type = "flac"
					}
					return st, nil
				}
				if src == "a" {
					switch mode {
					case "cancel":
						return nil, context.Canceled
					case "superseded":
						c.ClearBestTarget(tr)
					case "improve":
						return &model.AudioStream{URL: "file:///second.mp3", Quality: "high"}, nil
					case "same-source":
						return &model.AudioStream{URL: "file:///second.flac", Quality: "lossless"}, nil
					}
					return nil, errors.New("unavailable")
				}
				return &model.AudioStream{URL: "file:///worse.mp3", Quality: "standard"}, nil
			}
			resolve := s.Resolve
			if mode == "manual" {
				resolve = func(*model.Track) (*model.AudioStream, error) { return s.ResolveTarget("a", tr.ID, "hires") }
			}
			st, err := resolve(tr)
			wantURL, wantQ, n := "file:///original.mp3", "hires", 3
			switch mode {
			case "cancel", "superseded":
				if !errors.Is(err, context.Canceled) || st != nil || len(calls) != 2 {
					t.Fatal(st, err, calls)
				}
				return
			case "improve":
				wantURL, wantQ = "file:///second.mp3", "lossless"
			case "same-source":
				wantURL, wantQ, n = "file:///second.flac", "lossless", 2
			case "manual", "met":
				n = 1
			}
			if err != nil || st.URL != wantURL || s.Key(tr) != "a@guest/"+wantQ+"/original" || len(calls) != n {
				t.Fatal(st, err, s.Key(tr), calls)
			}
			if (mode == "no-quality" || mode == "echoed") && st.Quality != "high" {
				t.Fatalf("reported %q for MP3", st.Quality)
			}
			if mode == "worse" {
				if _, err := s.Resolve(tr); err != nil || len(calls) != 4 {
					t.Fatalf("repeated exhausted plan: %v %v", calls, err)
				}
			}
		})
	}
}

func TestAutoBestDowngradeWarmPaths(t *testing.T) {
	for _, mode := range []string{"cached", "preloaded", "prefetch", "reopen"} {
		t.Run(mode, func(t *testing.T) {
			_, s, tr := downgradePlan(t, "a", "b")
			key := s.Key(tr)
			if mode == "preloaded" {
				s.preload(key, highMP3())
			} else {
				st := highMP3()
				st.URL = newRemote(t).srv.URL + "/fixture"
				st.Size = 0
				if err := s.Audio.Cache(key, st); err != nil {
					t.Fatal(err)
				}
			}
			if _, ok := s.Ready(tr); ok {
				t.Error("lower tier bypassed selection")
			}
			var calls []string
			s.Stream = func(src, id, q string) (*model.AudioStream, error) {
				calls = append(calls, src+"/"+q)
				if src == "a" {
					return highMP3(), nil
				}
				return &model.AudioStream{URL: "file:///winner.flac", Type: "flac", Quality: q}, nil
			}
			resolve := s.Resolve
			if mode == "prefetch" {
				resolve = s.fresh
			}
			if mode == "reopen" {
				resolve = s.Reopen
			}
			st, err := resolve(tr)
			if err != nil || st.Quality != "lossless" || s.Key(tr) != "b@guest/lossless/matched" || !slices.Equal(calls, []string{"a/lossless", "b/lossless"}) {
				t.Fatal(st, err, s.Key(tr), calls)
			}
		})
	}
}

func TestAutoBestDowngradeOnlyOpensWinner(t *testing.T) {
	for _, better := range []bool{false, true} {
		_, s, tr := downgradePlan(t, "a", "b")
		r := newRemote(t)
		var selected []string
		s.Stream = func(string, string, string) (*model.AudioStream, error) {
			t.Fatal("announced a speculative stream")
			return nil, nil
		}
		s.Preview = func(src, id, q string) (*model.AudioStream, error) {
			st := highMP3()
			st.URL = r.srv.URL + "/" + src + q
			st.Size = 0
			if src == "b" && better {
				st.Type = "flac"
				st.Quality = "lossless"
			}
			return st, nil
		}
		s.Selected = func(src, id, q string) { selected = append(selected, src+q) }
		st, err := s.Resolve(tr)
		if err != nil {
			t.Fatal(err)
		}
		want := "ahires"
		if better {
			want = "blossless"
		}
		if !slices.Equal(selected, []string{want}) {
			t.Fatalf("announced %v, want %s", selected, want)
		}
		until(t, "winner cached", func() bool { return s.Audio.Has(s.Key(tr)) })
		r.mu.Lock()
		order := slices.Clone(r.order)
		r.mu.Unlock()
		if !slices.Equal(order, []string{want}) {
			t.Fatalf("cached %v, want %s, stream=%+v", order, want, st)
		}
	}
}

func TestAutoBestDowngradeReusesComparedTickets(t *testing.T) {
	c, s, tr := downgradePlan(t, "a", "b")
	var mu sync.Mutex
	calls := map[string]int{}
	s.Preview = func(src, id, q string) (*model.AudioStream, error) {
		mu.Lock()
		defer mu.Unlock()
		calls[src+q]++
		if q == "hires" || src == "a" {
			return highMP3(), nil
		}
		return &model.AudioStream{URL: "file:///best.flac", Type: "flac", Quality: q}, nil
	}
	all := []QualityCandidate{
		{Source: "a", TrackID: tr.ID, Option: model.QualityOption{ID: "hires"}},
		{Source: "b", TrackID: "matched", Option: model.QualityOption{ID: "hires"}},
		{Source: "c", TrackID: "third", Option: model.QualityOption{ID: "hires"}},
		{Source: "a", TrackID: tr.ID, Option: model.QualityOption{ID: "lossless"}},
		{Source: "b", TrackID: "matched", Option: model.QualityOption{ID: "lossless"}},
	}
	best, ok := c.selectBest(all, "a", time.Now().Add(time.Second))
	if !ok {
		t.Fatal("missing selection")
	}
	best.checkedAt = time.Now()
	best.retries = playbackRetries(best, all, "a")
	c.best[c.bestCacheKey(tr)] = best
	st, err := s.Resolve(tr)
	mu.Lock()
	defer mu.Unlock()
	if err != nil || st.Quality != "lossless" || calls["ahires"] != 1 || calls["bhires"] != 1 || calls["chires"] != 1 || calls["alossless"] != 1 || calls["blossless"] != 1 {
		t.Fatal(st, err, calls)
	}
}

func TestAutoBestDowngradePluginReturnsLowerTier(t *testing.T) {
	src := startStatsTestPlugin(t, "dest", `
 export function search(){return {tracks:[{id:"recording",name:"To Victory",artists:[{name:"Nova"}],album:{name:"Lights"},duration:180000}]}}
 export function qualities(){return [{id:"hires",available:true},{id:"lossless",available:true}]}
 export function stream({quality,silent}){
  if(!silent)throw new Error("unexpected playback announcement")
  return quality==="hires"?{url:"https://dest.invalid/low",quality:"high",type:"mp3",bitRate:336000}:{url:"https://dest.invalid/higher",quality:"lossless",type:"flac"}
 }
 `)
	c := matchingContent(t, src)
	tr := matchingTarget("To Victory")
	s := &Streams{Audio: cache.NewAudio(t.TempDir()), Delegate: c.PlaybackSource, OverrideQuality: c.PlaybackQualityOverride, AutoBestEnabled: c.AutoBest, ResolveBest: c.ResolveBestTarget, OpenPlayback: c.OpenPlayback}
	c.QualityStreams = s
	var calls []string
	s.Preview = func(source, id, q string) (*model.AudioStream, error) {
		calls = append(calls, source+"/"+q)
		st, err := c.Plugin(source).PreviewStream(id, q)
		if st != nil {
			st.URL = "file:///fixture"
		}
		return st, err
	}
	st, err := s.Resolve(tr)
	if err != nil || st.Quality != "lossless" || s.Key(tr) != "dest@guest/lossless/recording" || !slices.Equal(calls, []string{"dest/hires", "dest/lossless"}) {
		t.Fatal(st, err, s.Key(tr), calls)
	}
}

func TestAutoBestKeepsPlayablePreviewWhenHigherTiersFail(t *testing.T) {
	c, s, tr := downgradePlan(t, "a", "b")
	var all []QualityCandidate
	for _, src := range []string{"a", "b", "c"} {
		for _, q := range []string{"hires", "lossless", "high"} {
			all = append(all, QualityCandidate{Source: src, TrackID: tr.ID, Option: model.QualityOption{ID: q}})
		}
	}
	s.Preview = func(src, id, q string) (*model.AudioStream, error) {
		if q == "hires" {
			return highMP3(), nil
		}
		return nil, errors.New("tier unavailable")
	}
	best, ok := c.selectBest(all, "a", time.Now().Add(time.Second))
	if !ok {
		t.Fatal("missing selection")
	}
	best.checkedAt = time.Now()
	best.retries = playbackRetries(best, all, "a")
	c.best[c.bestCacheKey(tr)] = best
	st, err := s.Resolve(tr)
	if err != nil || st.Quality != "high" || s.Key(tr) != "a@guest/hires/original" {
		t.Fatal(st, err, s.Key(tr))
	}
}

func TestAutoBestSharesRemainingAttemptsAcrossSources(t *testing.T) {
	c, s, tr := downgradePlan(t, "a", "c")
	key := c.bestCacheKey(tr)
	first := c.best[key]
	first.retries = playbackRetries(first, []QualityCandidate{
		{Source: "a", TrackID: tr.ID, Option: model.QualityOption{ID: "lossless"}},
		{Source: "a", TrackID: tr.ID, Option: model.QualityOption{ID: "high"}},
		{Source: "b", TrackID: "second", Option: model.QualityOption{ID: "high"}},
		{Source: "c", TrackID: "third", Option: model.QualityOption{ID: "high"}},
	}, "a")
	c.best[key] = first
	var calls []string
	s.Stream = func(src, id, q string) (*model.AudioStream, error) {
		calls = append(calls, src+"/"+q)
		switch src {
		case "b":
			return nil, &model.SourceError{Kind: model.SourceSignIn}
		case "c":
			return highMP3(), nil
		}
		return &model.AudioStream{URL: "file:///low", Quality: "standard"}, nil
	}
	st, err := s.Resolve(tr)
	if err != nil || st.Quality != "high" || s.PlaybackSource(tr) != "c" || !slices.Equal(calls, []string{"a/hires", "a/lossless", "b/high", "c/high"}) {
		t.Fatal(st, err, calls)
	}
}
