package online

import (
	"context"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/qier222/YesPlayMusic/mygo/internal/cache"
	"github.com/qier222/YesPlayMusic/mygo/internal/model"
)

// Size comparisons share the remaining discovery budget. A single top
// candidate needs no preview, even when its catalog size is missing.
const (
	comparisonTimeout = 1500 * time.Millisecond
	previewTTL        = 15 * time.Second
)

type measurement struct {
	facts cache.AudioFacts
	at    time.Time
}

type audioMeasurements struct {
	mu      sync.Mutex
	byKey   map[string]measurement
	revOnce sync.Once
	rev     *ui.Signal[int]
	slots   chan struct{}
}

func (m *audioMeasurements) revision() *ui.Signal[int] {
	m.revOnce.Do(func() { m.rev = ui.NewSignal(0) })
	return m.rev
}

// ObserveAudio accepts only measurements of the requested source/account,
// track and tier. Keep signed URLs and request headers out of this map.
func (c *Content) ObserveAudio(key string, facts cache.AudioFacts) {
	if facts == (cache.AudioFacts{}) {
		return
	}
	m := &c.measurements
	m.mu.Lock()
	if m.byKey == nil {
		m.byKey = make(map[string]measurement)
	}
	old := m.byKey[key]
	if len(m.byKey) >= 256 && old.at.IsZero() {
		var oldest string
		for k, v := range m.byKey {
			if oldest == "" || v.at.Before(m.byKey[oldest].at) {
				oldest = k
			}
		}
		delete(m.byKey, oldest)
	}
	m.byKey[key] = measurement{facts, time.Now()}
	m.mu.Unlock()
	if old.facts != facts && c.Post != nil {
		c.Post(func() { rev := m.revision(); rev.Set(rev.Peek() + 1) })
	}
}

// MeasuredAudio is a reactive, memory-only lookup for the quality menu.
func (c *Content) MeasuredAudio(source, id, quality string) cache.AudioFacts {
	m := &c.measurements
	m.revision().Get()
	key := c.Space(source) + "/" + quality + "/" + id
	m.mu.Lock()
	v := m.byKey[key]
	m.mu.Unlock()
	if time.Since(v.at) > preloadTTL {
		return cache.AudioFacts{}
	}
	return v.facts
}

func streamFacts(st *model.AudioStream) cache.AudioFacts {
	return cache.AudioFacts{Size: int64(st.Size), BitRate: st.BitRate, SampleRate: st.SampleRate, BitDepth: st.BitDepth}
}

// Read other completed tiers off the UI thread without promoting their
// eviction priority or making a request when the menu opens.
func (c *Content) observeCachedOptions(source, id string, opts []model.QualityOption) {
	s := c.QualityStreams
	if s == nil || s.Audio == nil {
		return
	}
	for _, opt := range opts {
		if opt.Unavailable || !model.ValidQualityID(opt.ID) {
			continue
		}
		key := s.keyForTarget(source, id, opt.ID)
		if st, ok := s.Audio.Peek(key); ok && !downgraded(st.Quality, opt) {
			c.ObserveAudio(key, streamFacts(st))
		}
	}
}

func downgraded(delivered string, requested model.QualityOption) bool {
	rank := QualityRank(model.QualityOption{ID: delivered})
	return rank > 0 && rank < QualityRank(requested)
}

type measuredTarget struct {
	candidate QualityCandidate
	key       string
	stream    *model.AudioStream
	facts     cache.AudioFacts
	usable    bool
}

// Inspect only tied, eligible options. Resolve URLs silently and reuse the
// winner once so the player opens the same file that was compared.
func (c *Content) selectBest(all []QualityCandidate, source string, deadline time.Time) (QualityCandidate, bool) {
	best, ok := SelectBestQuality(all, source)
	s := c.QualityStreams
	if !ok || s == nil || s.Audio == nil {
		return best, ok
	}
	var tied []QualityCandidate
	for _, v := range all {
		if v.playable() && v.Approximate == best.Approximate && QualityRank(v.Option) == QualityRank(best.Option) {
			tied = append(tied, v)
		}
	}
	if len(tied) < 2 || !time.Now().Before(deadline) {
		return best, true
	}
	if limit := time.Now().Add(comparisonTimeout); limit.Before(deadline) {
		deadline = limit
	}
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	m := &c.measurements
	m.mu.Lock()
	if m.slots == nil {
		m.slots = make(chan struct{}, 3)
	}
	slots := m.slots
	m.mu.Unlock()
	results := make(chan measuredTarget, len(tied))
	for _, v := range tied {
		key := s.keyForTarget(v.Source, v.TrackID, v.Option.ID)
		go func() {
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			case <-ctx.Done():
				return
			}
			res := measuredTarget{candidate: v, key: key}
			res.inspect(ctx, s)
			results <- res
		}()
	}
	var winner measuredTarget
	for range tied {
		select {
		case r := <-results:
			if !r.usable {
				continue
			}
			c.ObserveAudio(r.key, r.facts)
			if r.facts.Size > 0 {
				r.candidate.Option.Size = r.facts.Size
				r.candidate.Option.SizeVerified = true
			}
			if winner.key == "" || betterQualityCandidate(r.candidate, winner.candidate, source) {
				winner = r
			}
		case <-ctx.Done():
			goto done
		}
	}
done:
	if winner.key == "" {
		return best, true
	}
	if winner.stream != nil {
		s.keepPreview(winner.key, winner.stream)
	}
	return winner.candidate, true
}

func (r *measuredTarget) inspect(ctx context.Context, s *Streams) {
	v := r.candidate
	st, cached := s.Audio.Peek(r.key)
	if !cached {
		s.mu.Lock()
		p, ok := s.preloaded[r.key]
		s.mu.Unlock()
		if ok && p.valid(s.now()) {
			st = p.stream
		} else {
			if s.Preview == nil || ctx.Err() != nil {
				return
			}
			var err error
			st, err = s.Preview(v.Source, v.TrackID, v.Option.ID)
			if err != nil || st == nil || st.Expired(s.now()) || ctx.Err() != nil {
				return
			}
			cp := *st
			st = &cp
			r.stream = st
		}
	}
	// A downgrade cannot win a size comparison for the requested tier.
	if downgraded(st.Quality, v.Option) {
		return
	}
	r.usable = true
	if st.SizeVerified && st.Size > 0 {
		r.facts = streamFacts(st)
	} else {
		r.facts = s.Audio.Inspect(ctx, st)
		if r.stream != nil {
			r.facts.Apply(r.stream)
		}
	}
}

func (s *Streams) keepPreview(key string, st *model.AudioStream) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.previews == nil {
		s.previews = make(map[string]preloaded)
	}
	now := s.now()
	for k, p := range s.previews {
		if now.Sub(p.at) > previewTTL || !p.valid(now) {
			delete(s.previews, k)
		}
	}
	s.previews[key] = preloaded{st, now}
}

func (s *Streams) takePreview(key string) *model.AudioStream {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.previews[key]
	delete(s.previews, key)
	now := s.now()
	if ok && now.Sub(p.at) <= previewTTL && p.valid(now) {
		return p.stream
	}
	return nil
}
