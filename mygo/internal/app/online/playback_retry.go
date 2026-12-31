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

const playbackAttemptLimit = 4

// When the remaining budget cannot cover a tied tier, give sources that
// have not yet been tried a chance before revisiting a downgraded source.
// The decision can be shared with lookahead, so never reorder it in place.
func nextPlaybackOption(options []QualityCandidate, tried map[string]bool, budget int) (QualityCandidate, []QualityCandidate) {
	first := options[0]
	if tried[first.Source] && len(options) > budget && options[budget].rank() == first.rank() {
		for i, v := range options {
			if v.rank() != first.rank() {
				break
			}
			if !tried[v.Source] {
				return v, slices.Delete(slices.Clone(options), i, i+1)
			}
		}
	}
	return first, options[1:]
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
	var winner QualityCandidate
	var best *model.AudioStream
	var bestRank int
	var resultErr error
	blocked := map[string]bool{}
	tried := map[string]bool{}
	var deadline time.Time
	attempts := 0
	for {
		st, err := open(next.Source, next.TrackID, next.Option.ID)
		attempts++
		tried[next.Source] = true
		if errors.Is(err, context.Canceled) || !current() {
			return nil, context.Canceled
		}
		if attempts == 1 {
			deadline = time.Now().Add(12 * time.Second)
		}
		if err == nil && st == nil {
			err = errors.New("stream: source returned no usable playback URL")
		}
		if err == nil {
			// Keep the best playable ticket while probing only candidates that
			// could improve it. The request ID remains the route and cache key.
			rank := QualityRank(model.QualityOption{ID: deliveredQuality(st)})
			if rank == 0 {
				rank = QualityRank(next.Option)
			}
			if best == nil || rank > bestRank {
				best, winner, bestRank = st, next, rank
			}
			if rank >= QualityRank(next.Option) {
				break
			}
			log.Printf("playback: downgraded source=%q requested=%q delivered=%q attempt=%d", next.Source, next.Option.ID, deliveredQuality(st), attempts)
		} else {
			if resultErr == nil {
				resultErr = err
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
		}
		for len(remaining) > 0 && blocked[remaining[0].Source] {
			remaining = remaining[1:]
		}
		if attempts >= playbackAttemptLimit || len(remaining) == 0 || time.Now().After(deadline) ||
			best != nil && remaining[0].rank() <= bestRank {
			break
		}
		if best != nil {
			next, remaining = nextPlaybackOption(remaining, tried, playbackAttemptLimit-attempts)
		} else {
			next, remaining = remaining[0], remaining[1:]
		}
	}
	if best != nil && attempts == 1 {
		return best, nil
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
	if best == nil {
		delete(winners, key)
		return nil, resultErr
	}
	winner.checkedAt = time.Now()
	winner.retries = nil
	if len(remaining) > 0 {
		winner.retries = &playbackPlan{options: remaining}
	}
	winners[key] = winner
	log.Printf("playback: recovered source=%q id=%q quality=%q attempt=%d", winner.Source, winner.TrackID, winner.Option.ID, attempts)
	return best, nil
}
