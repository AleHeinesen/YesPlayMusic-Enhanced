package online

import (
	"context"
	"errors"
	"log"
	"slices"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
)

// Keep the short list with the decision that produced it. Do not search again
// or use an approximate match just because the best stream failed.
type playbackPlan struct{ options []QualityCandidate }

func playbackRetries(first QualityCandidate, all []QualityCandidate, current string) *playbackPlan {
	key := func(c QualityCandidate) [3]string { return [3]string{c.Source, c.TrackID, c.Option.ID} }
	seen := map[[3]string]bool{key(first): true}
	var options []QualityCandidate
	for _, v := range all {
		if !v.playable() || v.Approximate || seen[key(v)] {
			continue
		}
		seen[key(v)] = true
		options = append(options, v)
	}
	if len(options) == 0 {
		return nil
	}
	slices.SortStableFunc(options, func(a, b QualityCandidate) int {
		if betterQualityCandidate(a, b, current) {
			return -1
		}
		if betterQualityCandidate(b, a, current) {
			return 1
		}
		return 0
	})
	return &playbackPlan{options: options}
}

func (s *Streams) automatic(t *model.Track, src, id, q string, open Streamer) (*model.AudioStream, error) {
	if s.OpenPlayback == nil {
		return open(src, id, q)
	}
	return s.OpenPlayback(t, src, id, q, open)
}

// OpenPlayback captures the decision before starting I/O. A manual choice,
// account change or newer decision supersedes the whole retry list.
func (c *Content) OpenPlayback(t *model.Track, src, id, q string, open Streamer) (*model.AudioStream, error) {
	if t == nil || c.HasTrackOverride(t) {
		return open(src, id, q)
	}
	key := c.bestCacheKey(t)
	auto := c.AutoBest != nil && c.AutoBest()
	c.bestMu.Lock()
	chosen, hit := c.best[key]
	if !auto || !hit {
		auto = false
		chosen, hit = c.runtimeFallback[key]
	}
	c.bestMu.Unlock()
	if !hit {
		return open(src, id, q)
	}
	if chosen.Source != src || chosen.TrackID != id || chosen.Option.ID != q {
		return nil, context.Canceled
	}
	current := func() bool {
		if c.HasTrackOverride(t) || c.bestCacheKey(t) != key || auto && !c.AutoBest() {
			return false
		}
		c.bestMu.Lock()
		defer c.bestMu.Unlock()
		if auto {
			return c.best[key] == chosen
		}
		return c.runtimeFallback[key] == chosen
	}
	var remaining []QualityCandidate
	if chosen.retries != nil {
		remaining = chosen.retries.options
	}
	next := chosen
	var resultErr error
	blocked := map[string]bool{}
	var deadline time.Time
	for attempts := 0; ; {
		st, err := open(next.Source, next.TrackID, next.Option.ID)
		attempts++
		if errors.Is(err, context.Canceled) || !current() {
			return nil, context.Canceled
		}
		if err == nil {
			if attempts == 1 {
				return st, nil
			}
			next.checkedAt = time.Now()
			if len(remaining) > 0 {
				next.retries = &playbackPlan{options: remaining}
			}
			c.bestMu.Lock()
			defer c.bestMu.Unlock()
			winners := c.runtimeFallback
			if auto {
				winners = c.best
			}
			if winners[key] != chosen {
				return nil, context.Canceled
			}
			winners[key] = next
			log.Printf("playback: recovered source=%q id=%q quality=%q attempt=%d", next.Source, next.TrackID, next.Option.ID, attempts)
			return st, nil
		}
		if attempts == 1 {
			resultErr = err
			deadline = time.Now().Add(12 * time.Second)
		}
		var se *model.SourceError
		if errors.As(err, &se) {
			switch se.Kind {
			case model.SourceSignIn, model.SourceStopped, model.SourceSetup:
				blocked[next.Source] = true
			case model.SourceFailed:
				resultErr = err
			}
		}
		log.Printf("playback: failed source=%q id=%q quality=%q attempt=%d error=%T", next.Source, next.TrackID, next.Option.ID, attempts, err)
		for len(remaining) > 0 && blocked[remaining[0].Source] {
			remaining = remaining[1:]
		}
		if attempts >= 4 || len(remaining) == 0 || time.Now().After(deadline) {
			break
		}
		next, remaining = remaining[0], remaining[1:]
	}
	c.bestMu.Lock()
	defer c.bestMu.Unlock()
	winners := c.runtimeFallback
	if auto {
		winners = c.best
	}
	if winners[key] == chosen {
		delete(winners, key)
	}
	return nil, resultErr
}
