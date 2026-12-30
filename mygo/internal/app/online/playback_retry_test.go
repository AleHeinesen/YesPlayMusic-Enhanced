package online

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/cache"
	"github.com/qier222/YesPlayMusic/mygo/internal/model"
)

func TestPlaybackRetry(t *testing.T) {
	for _, mode := range []string{"auto", "fallback", "prefetch", "reopen"} {
		t.Run(mode, func(t *testing.T) {
			tr := &model.Track{Source: "kg", ID: "1", Unavailable: true}
			c := &Content{AutoBest: func() bool { return mode != "fallback" }}
			k := c.bestCacheKey(tr)
			option := func(id string) QualityCandidate {
				return QualityCandidate{Source: "multi", TrackID: "qq:1", Option: model.QualityOption{ID: id}}
			}
			top := option("lossless")
			approx := option("hires")
			approx.TrackID = "ne:2"
			approx.Approximate = true
			blocked := option("hires")
			blocked.Option.Unavailable = true
			top.checkedAt = time.Now()
			top.retries = playbackRetries(top, []QualityCandidate{top, blocked, approx, option("standard"), option("high"), option("high")}, "")
			winners := map[string]QualityCandidate{k: top}
			chosen := func(*model.Track) (string, string, string, bool) { return top.Source, top.TrackID, top.Option.ID, true }
			var calls []string
			s := &Streams{
				Audio:    cache.NewAudio(t.TempDir()),
				Delegate: c.PlaybackSource, OverrideQuality: c.PlaybackQualityOverride,
				AutoBestEnabled: c.AutoBest,
				ResolveBest:     chosen, OpenPlayback: c.OpenPlayback,
				Stream: func(src, id, q string) (*model.AudioStream, error) {
					calls = append(calls, id+"/"+q)
					if q != "standard" {
						return nil, errors.New("tier failed")
					}
					return &model.AudioStream{URL: "file:///ok", Quality: q}, nil
				}}
			if mode == "fallback" {
				c.runtimeFallback = winners
				s.FallbackTarget = func(*model.Track, string) (string, string, string, bool) { return chosen(tr) }
				s.Delegate = nil
				s.OverrideQuality = nil
			} else {
				c.best = winners
			}
			var st *model.AudioStream
			var err error
			if mode == "reopen" {
				st, err = s.Reopen(tr)
			} else if mode == "prefetch" {
				st, err = s.fresh(tr)
			} else {
				st, err = s.Resolve(tr)
			}
			if err != nil || st == nil || st.Quality != "standard" || !slices.Equal(calls, []string{"qq:1/lossless", "qq:1/high", "qq:1/standard"}) {
				t.Fatalf("stream=%v err=%v calls=%v", st, err, calls)
			}
			if src, id, q := c.PlaybackTarget(tr); src != "multi" || id != "qq:1" || q != "standard" {
				t.Fatalf("route %s %s %s", src, id, q)
			}
			calls = nil
			if _, err := s.ResolveTarget("multi", "qq:1", "lossless"); err == nil || len(calls) != 1 {
				t.Fatalf("manual selection changed: %v", calls)
			}
		})
	}
}

func TestPlaybackRetryStops(t *testing.T) {
	for _, mode := range []string{"cancel", "superseded", "exhausted", "signin"} {
		t.Run(mode, func(t *testing.T) {
			tr := matchingTarget("Lights")
			tr.Unavailable = true
			c := &Content{AutoBest: func() bool { return true }}
			key := c.bestCacheKey(tr)
			top := QualityCandidate{Source: "dest", TrackID: "same", Option: model.QualityOption{ID: "lossless"}, checkedAt: time.Now()}
			next := top
			next.Option.ID = "high"
			other := next
			other.Source = "third"
			top.retries = playbackRetries(top, []QualityCandidate{top, next, other}, "dest")
			c.best = map[string]QualityCandidate{key: top}
			var calls []string
			s := &Streams{
				Audio:    cache.NewAudio(t.TempDir()),
				Delegate: c.PlaybackSource, OverrideQuality: c.PlaybackQualityOverride,
				AutoBestEnabled: c.AutoBest,
				ResolveBest:     c.ResolveBestTarget, OpenPlayback: c.OpenPlayback,
				FallbackTarget: func(*model.Track, string) (string, string, string, bool) {
					t.Fatal("repeated discovery")
					return "", "", "", false
				},
				Stream: func(src, id, q string) (*model.AudioStream, error) {
					calls = append(calls, src+"/"+q)
					switch mode {
					case "cancel":
						return nil, context.Canceled
					case "superseded":
						c.best[key] = other
					case "signin":
						if src == "dest" {
							return nil, &model.SourceError{Kind: model.SourceSignIn}
						}
					}
					return nil, errors.New("offline")
				}}
			_, err := s.Resolve(tr)
			if err == nil {
				t.Fatal("accepted failed stream")
			}
			want := []string{"dest/lossless"}
			switch mode {
			case "superseded":
				if c.best[key] != other || !errors.Is(err, context.Canceled) {
					t.Fatalf("lost newer choice %v", err)
				}
			case "cancel":
				if !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
			case "exhausted":
				want = append(want, "dest/high", "third/high")
			case "signin":
				want = append(want, "third/high")
			}
			if !slices.Equal(calls, want) {
				t.Fatalf("got %v, want %v", calls, want)
			}
		})
	}
}

func TestPlaybackRetryFromPluginQualities(t *testing.T) {
	src := startStatsTestPlugin(t, "dest", `
 export function search(){return {tracks:[{id:"recording",name:"Long Title",artists:[{name:"Nova"}],album:{name:"Lights"},duration:180000}]}}
 export function qualities(){return [{id:"lossless",available:true},{id:"high",available:true},{id:"standard",available:false}]}
 export function stream({quality}){if(quality!=="high")throw new Error("tier unavailable");return {url:"https://dest.invalid/audio",quality,type:"mp3"}}
 `)
	c := matchingContent(t, src)
	tr := matchingTarget("Long Title")
	tr.Unavailable = true
	var calls []string
	s := &Streams{
		Audio:    cache.NewAudio(t.TempDir()),
		Delegate: c.PlaybackSource, OverrideQuality: c.PlaybackQualityOverride,
		AutoBestEnabled: c.AutoBest,
		ResolveBest:     c.ResolveBestTarget, OpenPlayback: c.OpenPlayback, FallbackTarget: c.ResolveAlternativeTarget,
		Stream: func(source, id, q string) (*model.AudioStream, error) {
			calls = append(calls, source+"/"+id+"/"+q)
			st, err := src.Stream(id, q)
			if st != nil {
				st.URL = "file:///fixture.mp3"
			}
			return st, err
		}}
	for i := 0; i < 2; i++ {
		st, err := s.Resolve(tr)
		if err != nil || st.Quality != "high" || s.Key(tr) != "dest@guest/high/recording" {
			t.Fatalf("stream=%v err=%v key=%s", st, err, s.Key(tr))
		}
	}
	if !slices.Equal(calls, []string{"dest/recording/lossless", "dest/recording/high", "dest/recording/high"}) {
		t.Fatal(calls)
	}
	c.TrackOverride = func(string) (model.TrackSourceChoice, bool) {
		return model.TrackSourceChoice{Source: "dest", ID: "recording", Quality: "lossless"}, true
	}
	calls = nil
	if _, err := s.Resolve(tr); err == nil || !slices.Equal(calls, []string{"dest/recording/lossless"}) {
		t.Fatalf("manual override changed: %v", calls)
	}
}

func TestPlaybackRetryBoundAndSourcePairs(t *testing.T) {
	sources := []string{"kugou-lite", "netease", "multisource"}
	for _, origin := range sources {
		for _, dest := range sources {
			t.Run(origin+"-"+dest, func(t *testing.T) {
				tr := &model.Track{Source: origin, ID: "song"}
				c := &Content{AutoBest: func() bool { return true }}
				k := c.bestCacheKey(tr)
				first := QualityCandidate{Source: dest, TrackID: "song", Option: model.QualityOption{ID: "hires"}, checkedAt: time.Now()}
				var candidates []QualityCandidate
				for _, tier := range []string{"hires", "lossless", "high", "standard"} {
					for _, src := range sources {
						item := first
						item.Source = src
						item.Option.ID = tier
						candidates = append(candidates, item)
					}
				}
				first.retries = playbackRetries(first, candidates, origin)
				c.best = map[string]QualityCandidate{k: first}
				calls := map[string]bool{}
				_, err := c.OpenPlayback(tr, dest, "song", "hires", func(src, id, q string) (*model.AudioStream, error) {
					if calls[src+q] {
						t.Fatal("duplicate attempt")
					}
					calls[src+q] = true
					return nil, errors.New("failed")
				})
				if err == nil || len(calls) != 4 || len(c.best) != 0 {
					t.Fatalf("err=%v calls=%v stale=%d", err, calls, len(c.best))
				}
			})
		}
	}
}
