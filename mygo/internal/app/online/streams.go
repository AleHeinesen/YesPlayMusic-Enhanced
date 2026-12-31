// Package online is what the app gets from online sources: where songs play
// from, what is fetched ahead of them, and pages of content.
package online

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/cache"
	"github.com/qier222/YesPlayMusic/mygo/internal/model"
)

// Streamer finds the stream of a song of a source.
type Streamer func(source, id, quality string) (*model.AudioStream, error)

// Streams finds where online songs play from: the audio cache first, then
// streams found ahead of time, then the source. A song streamed is kept in
// the cache as it plays.
type Streams struct {
	Audio  *cache.Audio
	Stream Streamer
	// Preview resolves a candidate without playback notifications.
	Preview Streamer
	// Selected confirms a silent preview when its URL is used.
	Selected func(source, id, quality string)
	// Space is the cache namespace of a source, "source@account".
	Space func(source string) string
	// Quality returns the preferred quality ID for a source; empty or nil uses
	// defaultQuality.
	Quality func(source string) string
	// Delegate, if set, resolves which source plugin and track ID actually
	// handle playback for a track (e.g., cross-source fallback or user override).
	// When nil, t.Source and t.ID are used directly.
	Delegate func(t *model.Track) (source, id string)
	// OverrideQuality, if set, returns a per-track quality override (empty to
	// use the playback source's global preferred quality).
	OverrideQuality func(t *model.Track) string
	// AutoBestEnabled reports whether multi-source auto-best quality selection
	// is active.
	AutoBestEnabled func() bool
	// ResolveBest resolves the highest available quality target across enabled
	// plugins off the main thread when AutoBestEnabled is true.
	ResolveBest func(t *model.Track) (source, id, quality string, ok bool)
	// OpenPlayback uses the current selection and its verified retry list.
	OpenPlayback func(*model.Track, string, string, string, Streamer) (*model.AudioStream, error)
	// FallbackTarget finds a playable alternative in another enabled source
	// when t's own source fails to stream (e.g. uncopyrighted track in a
	// playlist).
	FallbackTarget func(t *model.Track, excludeSource string) (source, id, quality string, ok bool)
	Now            func() time.Time

	mu        sync.Mutex
	previews  map[string]preloaded
	preloaded map[string]preloaded // by cache key
	playing   string               // key whose download is still in flight
	streamKey string               // key whose progressive stream session is active
	stop      context.CancelFunc   // cancels active download and retires proxy token
}

type preloaded struct {
	stream *model.AudioStream
	at     time.Time
}

// preloadTTL is how long a stream found ahead of time is good: their
// addresses expire.
const preloadTTL = 10 * time.Minute

// defaultQuality is the quality asked of sources when no preference is set.
const defaultQuality = "high"

func (s *Streams) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// QualityOf returns the validated quality ID requested for source.
func (s *Streams) QualityOf(source string) string {
	if s.Quality != nil {
		if q := s.Quality(source); model.ValidQualityID(q) {
			return q
		}
	}
	return defaultQuality
}

func (s *Streams) target(t *model.Track) (source, id string) {
	if t == nil {
		return "", ""
	}
	if s.Delegate != nil {
		if src, tid := s.Delegate(t); src != "" && tid != "" {
			return src, tid
		}
	}
	return t.Source, t.ID
}

// PlaybackSource returns the plugin source ID that resolves streams for t.
func (s *Streams) PlaybackSource(t *model.Track) string {
	src, _ := s.target(t)
	return src
}

// PreferredQuality returns the effective quality ID requested for t, honoring
// any per-track OverrideQuality before falling back to its playback source's
// global QualityOf.
func (s *Streams) PreferredQuality(t *model.Track) string {
	if t != nil && s.OverrideQuality != nil {
		if q := s.OverrideQuality(t); model.ValidQualityID(q) {
			return q
		}
	}
	src, _ := s.target(t)
	return s.QualityOf(src)
}

func (s *Streams) keyForTarget(source, id, quality string) string {
	space := source + "@guest"
	if s.Space != nil {
		space = s.Space(source)
	}
	if !model.ValidQualityID(quality) {
		quality = defaultQuality
	}
	return space + "/" + quality + "/" + id
}

// KeyFor is the cache key of a song at a specific quality.
func (s *Streams) KeyFor(t *model.Track, quality string) string {
	src, id := s.target(t)
	return s.keyForTarget(src, id, quality)
}

// Key is the cache key of a song at its active quality.
func (s *Streams) Key(t *model.Track) string {
	return s.KeyFor(t, s.PreferredQuality(t))
}

// cached returns only completed local audio. It has neither a ticket deadline
// nor network headers, irrespective of the original stream.
func (s *Streams) cached(key string) (*model.AudioStream, bool) {
	st, ok := s.Audio.Get(key)
	if ok {
		st.Headers = nil
		st.ExpiresAt = time.Time{}
	}
	return st, ok
}

// fresh resolves the lookahead target. Its cache key can change when
// auto-best picks a different source or quality.
func (s *Streams) fresh(t *model.Track) (*model.AudioStream, error) {
	if s.AutoBestEnabled != nil && s.AutoBestEnabled() && s.ResolveBest != nil {
		if src, id, q, ok := s.ResolveBest(t); ok {
			return s.automatic(t, src, id, q, lookahead)
		}
	}
	src, id := s.target(t)
	return s.automatic(t, src, id, s.PreferredQuality(t), lookahead)
}

type streamUse int

const (
	playNow streamUse = iota
	lookahead
	reopen
)

// Resolve tickets first. Starting a proxy for every attempted tier would
// retire a working stream when a later candidate fails or is even worse.
func (s *Streams) automatic(t *model.Track, src, id, q string, use streamUse) (*model.AudioStream, error) {
	type ticket struct {
		key                 string
		notify              bool
		source, id, quality string
	}
	tickets := make(map[*model.AudioStream]ticket)
	open := func(source, id, quality string) (*model.AudioStream, error) {
		key := s.keyForTarget(source, id, quality)
		var st *model.AudioStream
		if use == lookahead {
			st, _ = s.Audio.Peek(key)
		} else {
			st, _ = s.cached(key)
		}
		if st == nil && use == playNow {
			st = s.take(key)
		}
		silent := false
		if st == nil && use != reopen {
			st = s.takePreview(key)
			silent = st != nil
		}
		if st == nil {
			lookup := s.Stream
			if s.OpenPlayback != nil && s.Preview != nil {
				lookup, silent = s.Preview, true
			}
			var err error
			st, err = s.newTicket(lookup, source, id, quality)
			if err != nil {
				return nil, err
			}
		}
		// Keep each result distinct even if a source reuses the same
		// stream object across tiers. Never relabel a shared preview.
		result := *st
		if downgraded(st, model.QualityOption{ID: quality}) {
			result.Quality = deliveredQuality(st)
		}
		tickets[&result] = ticket{key, silent, source, id, quality}
		return &result, nil
	}
	var st *model.AudioStream
	var err error
	if s.OpenPlayback == nil {
		st, err = open(src, id, q)
	} else {
		st, err = s.OpenPlayback(t, src, id, q, open)
	}
	if err != nil {
		return nil, err
	}
	chosen := tickets[st]
	if chosen.notify && s.Selected != nil {
		s.Selected(chosen.source, chosen.id, chosen.quality)
	}
	if use == playNow {
		return s.startStream(chosen.key, st), nil
	}
	return st, nil
}

func (s *Streams) freshTarget(source, id, quality string) (*model.AudioStream, error) {
	if !model.ValidQualityID(quality) {
		quality = defaultQuality
	}
	if st := s.takePreview(s.keyForTarget(source, id, quality)); st != nil {
		if s.Selected != nil {
			s.Selected(source, id, quality)
		}
		return st, nil
	}
	return s.newTicket(s.Stream, source, id, quality)
}

func (s *Streams) newTicket(lookup Streamer, source, id, quality string) (*model.AudioStream, error) {
	st, err := lookup(source, id, quality)
	if err != nil {
		return nil, err
	}
	if st != nil && st.Expired(s.now()) {
		return nil, model.ErrStreamExpired
	}
	if st == nil {
		return nil, errors.New("stream: source returned no usable playback URL")
	}
	return st, nil
}

func (p preloaded) valid(now time.Time) bool {
	return now.Sub(p.at) < preloadTTL && !p.stream.Expired(now)
}

// Ready is where a song plays from, when that is known without asking its
// source.
func (s *Streams) Ready(t *model.Track) (*model.AudioStream, bool) {
	// A cached base tier or a silent downgrade must not bypass comparison.
	auto := s.AutoBestEnabled != nil && s.AutoBestEnabled() && s.ResolveBest != nil
	if auto && s.OverrideQuality != nil && s.OverrideQuality(t) == "" {
		return nil, false
	}
	q := s.PreferredQuality(t)
	key := s.KeyFor(t, q)
	st, ok := s.cached(key)
	if !ok {
		s.mu.Lock()
		p, hit := s.preloaded[key]
		s.mu.Unlock()
		if !hit || !p.valid(s.now()) {
			return nil, false
		}
		st = p.stream
	}
	if auto && downgraded(st, model.QualityOption{ID: q}) {
		return nil, false
	}
	return st, true
}

// Reopen deliberately bypasses the preloaded link: the playback that
// used it broke. A late response after the listener switches tracks must
// not stop, replace or start a background download.
func (s *Streams) Reopen(t *model.Track) (*model.AudioStream, error) {
	src, id := s.target(t)
	return s.automatic(t, src, id, s.PreferredQuality(t), reopen)
}

// Resolve finds where a song plays from at its active quality, asking its
// source when need be, and keeps it in the cache as it plays. Off the main
// thread only.
func (s *Streams) Resolve(t *model.Track) (*model.AudioStream, error) {
	if s.AutoBestEnabled != nil && s.AutoBestEnabled() && s.ResolveBest != nil {
		if src, id, q, ok := s.ResolveBest(t); ok {
			return s.automatic(t, src, id, q, playNow)
		}
	}
	baseSrc, baseID := s.target(t)
	// A saved manual choice or a previous runtime fallback already has a
	// target. Do not rediscover it or silently replace a manual choice.
	if s.OverrideQuality != nil {
		if q := s.OverrideQuality(t); model.ValidQualityID(q) {
			return s.automatic(t, baseSrc, baseID, q, playNow)
		}
	}
	skipBase := t.Unavailable && baseSrc == t.Source
	if skipBase && s.FallbackTarget != nil {
		if src, id, q, ok := s.FallbackTarget(t, baseSrc); ok {
			return s.automatic(t, src, id, q, playNow)
		}
	}
	st, err := s.ResolveTarget(baseSrc, baseID, s.QualityOf(baseSrc))
	if err != nil && !errors.Is(err, context.Canceled) && !skipBase && s.FallbackTarget != nil {
		if src, id, q, ok := s.FallbackTarget(t, baseSrc); ok {
			return s.automatic(t, src, id, q, playNow)
		}
	}
	return st, err
}

// ResolveQuality finds where a song plays from at a specific quality and keeps
// it in the cache under that quality's key as it plays. Off the main thread
// only.
func (s *Streams) ResolveQuality(t *model.Track, quality string) (*model.AudioStream, error) {
	src, id := s.target(t)
	return s.ResolveTarget(src, id, quality)
}

// ResolveTarget resolves and caches a stream for an explicit plugin source,
// track ID, and quality without mutating saved preferences first. Off the main
// thread only.
func (s *Streams) ResolveTarget(source, id, quality string) (*model.AudioStream, error) {
	if !model.ValidQualityID(quality) {
		quality = defaultQuality
	}
	key := s.keyForTarget(source, id, quality)
	if st, ok := s.cached(key); ok {
		s.stopPlaying(key)
		return st, nil
	}
	st := s.take(key)
	if st == nil {
		var err error
		if st, err = s.freshTarget(source, id, quality); err != nil {
			return nil, err
		}
	}
	return s.startStream(key, st), nil
}

func (s *Streams) startStream(key string, st *model.AudioStream) *model.AudioStream {
	s.stopPlaying(key)
	if s.Audio != nil && cache.Cacheable(st) {
		s.mu.Lock()
		var ctx context.Context
		if s.streamKey != key {
			var stop context.CancelFunc
			ctx, stop = context.WithCancel(context.Background())
			s.playing, s.streamKey, s.stop = key, key, stop
		}
		s.mu.Unlock()
		if ctx != nil {
			done := func() {
				s.mu.Lock()
				if s.playing == key {
					s.playing = ""
				}
				s.mu.Unlock()
			}
			if proxied, ok := s.Audio.OpenStream(ctx, key, st, done); ok {
				return proxied
			}
			go func() {
				_ = s.Audio.CacheWith(ctx, key, st)
				done()
			}()
		} else {
			if proxied, ok := s.Audio.OpenStream(context.Background(), key, st, nil); ok {
				return proxied
			}
		}
	}
	return st
}

// stopPlaying stops downloading and retires the proxy session of the song that
// played before key: no one listens to it any more.
func (s *Streams) stopPlaying(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stop != nil && s.streamKey != key {
		s.stop()
		s.playing, s.streamKey, s.stop = "", "", nil
	}
}

func (s *Streams) take(key string) *model.AudioStream {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.preloaded[key]
	delete(s.preloaded, key)
	if !ok || !p.valid(s.now()) {
		return nil
	}
	return p.stream
}

func (s *Streams) preload(key string, st *model.AudioStream) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.preloaded == nil {
		s.preloaded = map[string]preloaded{}
	}
	s.preloaded[key] = preloaded{st, s.now()}
}

// forget drops streams found ahead for songs no longer coming.
func (s *Streams) forget(keep []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, p := range s.preloaded {
		if !slices.Contains(keep, k) || !p.valid(s.now()) {
			delete(s.preloaded, k)
		}
	}
}

// Busy reports whether the song playing is still downloaded.
func (s *Streams) Busy() bool { return s.playingKey() != "" }

func (s *Streams) playingKey() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.playing
}

// forgetWhere drops the streams found ahead whose keys match picks.
func (s *Streams) forgetWhere(match func(key string) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k := range s.previews {
		if match(k) {
			delete(s.previews, k)
		}
	}
	for k := range s.preloaded {
		if match(k) {
			delete(s.preloaded, k)
		}
	}
}
