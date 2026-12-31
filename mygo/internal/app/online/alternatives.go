package online

import (
	"cmp"
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	trackmatch "github.com/AleHeinesen/music-track-match/reference/go"
	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

// MatchMeta records a cross-source track match together with the matched
// candidate’s display metadata and evidence for the confidence decision.
type MatchMeta struct {
	PlaylistProof *playlistReleaseProof `json:",omitempty"`
	Evidence      trackmatch.Score
	TrackID       string
	Title         string
	Artist        string
	Album         string
	AlbumID       string
	Cover         string
	Approximate   bool
}

// VerificationIncomplete distinguishes an unavailable catalog page from
// a completed lookup whose best recording is still only a suggestion.
func VerificationIncomplete(score trackmatch.Score) bool {
	return !score.Confident && score.Path == "release-incomplete"
}

// Summary formats a concise single-line description of the matched candidate
// ("Artist · Title" or "Artist · Title · Album", deduplicating when album
// matches title).
func (m MatchMeta) Summary() string {
	var parts []string
	if s := strings.TrimSpace(m.Artist); s != "" {
		parts = append(parts, s)
	}
	title := strings.TrimSpace(m.Title)
	if title != "" {
		parts = append(parts, title)
	}
	if album := strings.TrimSpace(m.Album); album != "" && album != title {
		parts = append(parts, album)
	}
	return strings.Join(parts, " · ")
}

// AlternativeSource describes an equivalent track matched in another enabled
// source plugin together with its available audio quality tiers.
type AlternativeSource struct {
	Source       string
	SourceName   string
	TrackID      string
	Options      []model.QualityOption
	MatchSummary string
	Evidence     trackmatch.Score
	Approximate  bool
}

const (
	maxAltDurationDiff      = 4 * time.Second
	maxExactAllDurationDiff = 8 * time.Second
)

// AutoBestTimeout caps how long ResolveBestTarget waits for other enabled
// plugins to answer before falling back to the already-available results.
var AutoBestTimeout = 2500 * time.Millisecond

// QualityCandidate represents one playable audio quality option from a
// specific source plugin for a track.
type QualityCandidate struct {
	Source        string
	TrackID       string
	Option        model.QualityOption
	Approximate   bool
	checkedAt     time.Time
	deliveredRank int // A confirmed downgrade during this comparison, or zero.
	retries       *playbackPlan
}

func (c QualityCandidate) playable() bool {
	return c.Source != "" && c.TrackID != "" && model.ValidQualityID(c.Option.ID) &&
		!model.IsProcessedQuality(c.Option.ID) && !c.Option.Unavailable
}

func (c QualityCandidate) rank() int {
	if c.deliveredRank > 0 {
		return c.deliveredRank
	}
	return QualityRank(c.Option)
}

// QualityRank maps a quality option to a cross-platform comparable tier rank
// (higher means better quality, capped at original Hi-Res = 40).
func QualityRank(opt model.QualityOption) int {
	if model.IsProcessedQuality(opt.ID) {
		return 0
	}
	switch strings.ToLower(opt.ID) {
	case "standard":
		return 10
	case "high":
		return 20
	case "lossless":
		return 30
	case "hires":
		return 40
	}
	switch {
	case opt.BitDepth >= 24 || opt.SampleRate >= 88200 || opt.BitRate >= 1500000:
		return 40
	case opt.Format == "flac" || opt.Format == "alac" || opt.Format == "wav" || opt.BitRate >= 600000:
		return 30
	case opt.BitRate >= 256000:
		return 20
	case opt.BitRate > 0:
		return 10
	default:
		return 0
	}
}

// SelectBestQuality picks the highest available quality candidate across
// platforms:
//  1. Only verified matches are eligible. Suggestions require an explicit click.
//  2. Highest quality tier (QualityRank)
//  3. On equal tier, prefer verified sizes, then the largest file.
//     Use bit rate only when both sizes are unknown.
//  4. On equal tier and size, prefer currentSource (the active platform)
//  5. Deterministic tie-breaker by Source ID, then Option ID.
func SelectBestQuality(candidates []QualityCandidate, currentSource string) (QualityCandidate, bool) {
	var best QualityCandidate
	found := false
	for _, c := range candidates {
		if c.Approximate || !c.playable() {
			continue
		}
		if !found || betterQualityCandidate(c, best, currentSource) {
			best = c
			found = true
		}
	}
	return best, found
}

func betterQualityCandidate(a, b QualityCandidate, currentSource string) bool {
	if a.Approximate != b.Approximate {
		return !a.Approximate
	}
	if ra, rb := a.rank(), b.rank(); ra != rb {
		return ra > rb
	}
	if av, bv := a.Option.SizeVerified && a.Option.Size > 0, b.Option.SizeVerified && b.Option.Size > 0; av != bv {
		return av
	}
	if a.Option.Size != b.Option.Size {
		return a.Option.Size > b.Option.Size
	}
	if a.Option.Size == 0 && b.Option.Size == 0 && a.Option.BitRate != b.Option.BitRate {
		return a.Option.BitRate > b.Option.BitRate
	}
	aCur, bCur := a.Source == currentSource, b.Source == currentSource
	if aCur != bCur {
		return aCur
	}
	if a.Source != b.Source {
		return a.Source < b.Source
	}
	return a.Option.ID < b.Option.ID
}

// MatchKey changes when an existing track receives more complete metadata.
func MatchKey(t *model.Track) string { return t.Key() + "|" + inputKey(t) }

func (c *Content) bestCacheKey(t *model.Track) string {
	lang, _ := c.language.Load().(string)
	var parts []string
	if c.Sources != nil {
		for _, s := range c.Sources() {
			if s != nil {
				parts = append(parts, c.MatchScope(s))
			}
		}
		slices.Sort(parts)
	}
	chosen := ""
	if c.Chosen != nil {
		chosen = c.Chosen()
	}
	return lang + "|" + chosen + "|" + strings.Join(parts, ",") + "|" + MatchKey(t)
}

// PeekBestTarget returns the cached auto-best target for t without blocking.
func (c *Content) PeekBestTarget(t *model.Track) (source, id, quality string, ok bool) {
	if t == nil || !t.FromPlugin() {
		return "", "", "", false
	}
	key := c.bestCacheKey(t)
	c.bestMu.Lock()
	cand, hit := c.best[key]
	c.bestMu.Unlock()
	if !hit || cand.Approximate || cand.Source == "" || cand.TrackID == "" || !model.ValidQualityID(cand.Option.ID) || model.IsProcessedQuality(cand.Option.ID) {
		return "", "", "", false
	}
	if c.Plugin != nil {
		if s := c.Plugin(cand.Source); s == nil || !s.Can(plugin.OpStream) {
			return "", "", "", false
		}
	}
	return cand.Source, cand.TrackID, cand.Option.ID, true
}

// PeekRuntimeFallback returns a runtime playback fallback target chosen after
// t's own source failed to stream, without blocking.
func (c *Content) PeekRuntimeFallback(t *model.Track) (source, id, quality string, ok bool) {
	if t == nil || !t.FromPlugin() {
		return "", "", "", false
	}
	key := c.bestCacheKey(t)
	c.bestMu.Lock()
	cand, hit := c.runtimeFallback[key]
	c.bestMu.Unlock()
	if !hit || cand.Approximate || cand.Source == "" || cand.TrackID == "" || !model.ValidQualityID(cand.Option.ID) || model.IsProcessedQuality(cand.Option.ID) {
		return "", "", "", false
	}
	if c.Plugin != nil {
		if s := c.Plugin(cand.Source); s == nil || !s.Can(plugin.OpStream) {
			return "", "", "", false
		}
	}
	return cand.Source, cand.TrackID, cand.Option.ID, true
}

// ClearBestTarget drops any cached auto-best or runtime fallback decision for
// t (e.g. if its stream failed so playback falls back to the base source).
func (c *Content) ClearBestTarget(t *model.Track) {
	if t == nil {
		return
	}
	key := c.bestCacheKey(t)
	c.bestMu.Lock()
	delete(c.best, key)
	delete(c.runtimeFallback, key)
	c.bestMu.Unlock()
}

// HasAlternativeSource reports whether at least one enabled source plugin
// other than t.Source can search and stream, allowing tracks unavailable on
// their home platform to play via cross-source fallback.
func (c *Content) HasAlternativeSource(t *model.Track) bool {
	if c == nil || t == nil || !t.FromPlugin() || c.Sources == nil || strings.TrimSpace(t.Title) == "" {
		return false
	}
	for _, s := range c.Sources() {
		if s != nil && s.ID() != t.Source && s.Can(plugin.OpSearch) && s.Can(plugin.OpStream) {
			return true
		}
	}
	return false
}

// TrackPlayable reports whether t can be played either directly on its source
// or through another enabled source plugin.
func (c *Content) TrackPlayable(t *model.Track) bool {
	if t == nil {
		return false
	}
	return !t.Unavailable || c.HasAlternativeSource(t)
}

// ResolveBestTarget queries t's base source and all other enabled source
// plugins in parallel (bounded by AutoBestTimeout), selects the best playable
// quality via SelectBestQuality, caches it in memory, and returns the winner.
// Returns ok=false if t already has a user TrackOverride or no playable option
// is found. Off the main thread only.
func (c *Content) ResolveBestTarget(t *model.Track) (source, id, quality string, ok bool) {
	if t == nil || !t.FromPlugin() || c.HasTrackOverride(t) {
		return "", "", "", false
	}
	// Keep the current playback route stable. Recheck expiring rights on
	// the next resolution, including a previous timeout that selected the base.
	key := c.bestCacheKey(t)
	gen := matchGeneration(c.Data)
	c.bestMu.Lock()
	previous := c.best[key]
	age := time.Since(previous.checkedAt)
	c.bestMu.Unlock()
	if src, tid, q, hit := c.PeekBestTarget(t); hit && age < time.Minute {
		return src, tid, q, true
	}

	baseSrc, baseID := c.BasePlaybackSource(t)
	if baseSrc == "" || baseID == "" {
		return "", "", "", false
	}
	lang, _ := c.language.Load().(string)
	trackKey := t.Key()

	// Query base source qualities and other running plugins concurrently.
	type sourceResult struct {
		source      string
		trackID     string
		opts        []model.QualityOption
		approximate bool
	}
	var otherSources []*plugin.Source
	if c.Sources != nil && strings.TrimSpace(t.Title) != "" {
		skip := map[string]bool{baseSrc: true}
		if t.Source != "" {
			skip[t.Source] = true
		}
		for _, s := range c.Sources() {
			if s == nil || skip[s.ID()] {
				continue
			}
			if s.Can(plugin.OpSearch) && s.Can(plugin.OpStream) {
				otherSources = append(otherSources, s)
			}
		}
		slices.SortFunc(otherSources, func(a, b *plugin.Source) int {
			return cmp.Compare(a.ID(), b.ID())
		})
	}

	skipBase := t.Unavailable && baseSrc == t.Source
	n := len(otherSources)
	if !skipBase {
		n++
	}
	ch := make(chan sourceResult, n)
	deadline := time.Now().Add(AutoBestTimeout)
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	if !skipBase {
		go func() {
			opts, _ := c.qualitiesContext(ctx, baseSrc, baseID, lang, false)
			if len(opts) == 0 {
				opts = defaultStaticQualities()
			}
			ch <- sourceResult{source: baseSrc, trackID: baseID, opts: opts}
		}()
	}

	for _, s := range otherSources {
		src := s
		go func() {
			alt, matched, err := c.verifiedMatch(ctx, src, t, trackKey, lang)
			if err == nil && matched {
				opts := alt.Options
				if len(opts) == 0 {
					opts = defaultStaticQualities()
				}
				ch <- sourceResult{source: alt.Source, trackID: alt.TrackID, opts: opts, approximate: alt.Approximate}
				return
			}
			ch <- sourceResult{}
		}()
	}

	var results []sourceResult
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	for range n {
		select {
		case r := <-ch:
			if r.source != "" && r.trackID != "" {
				results = append(results, r)
			}
		case <-timer.C:
			goto pick
		}
	}

pick:
	var candidates []QualityCandidate
	for _, r := range results {
		for _, opt := range r.opts {
			candidates = append(candidates, QualityCandidate{
				Source:      r.source,
				TrackID:     r.trackID,
				Option:      opt,
				Approximate: r.approximate,
			})
		}
	}
	currentSource := baseSrc
	if c.Chosen != nil {
		if ch := c.Chosen(); ch != "" && ch != model.SourceLocal {
			currentSource = ch
		}
	}
	best, found := c.selectBest(candidates, currentSource, deadline)
	if !found {
		return "", "", "", false
	}
	if gen != matchGeneration(c.Data) || key != c.bestCacheKey(t) || c.HasTrackOverride(t) {
		return "", "", "", false
	}
	best.checkedAt = time.Now()
	best.retries = playbackRetries(best, candidates, currentSource)
	c.bestMu.Lock()
	// Playback and lookahead may finish discovery for the same track
	// concurrently. Keep a decision that has already started opening.
	if current, ok := c.best[key]; ok && current != previous {
		c.bestMu.Unlock()
		return current.Source, current.TrackID, current.Option.ID, true
	}
	if c.best == nil || len(c.best) >= 2048 {
		c.best = map[string]QualityCandidate{}
	}
	c.best[key] = best
	c.bestMu.Unlock()
	return best.Source, best.TrackID, best.Option.ID, true
}

// ResolveAlternativeTarget searches other enabled source plugins (excluding
// excludeSource) for a playable equivalent of t and picks the highest quality
// candidate. Used as a runtime playback fallback when t's own source fails to
// stream an uncopyrighted or restricted track. Off the main thread only.
func (c *Content) ResolveAlternativeTarget(t *model.Track, excludeSource string) (source, id, quality string, ok bool) {
	if t == nil || !t.FromPlugin() || strings.TrimSpace(t.Title) == "" || c.Sources == nil || c.HasTrackOverride(t) {
		return "", "", "", false
	}
	key, gen := c.bestCacheKey(t), matchGeneration(c.Data)
	lang, _ := c.language.Load().(string)
	trackKey := t.Key()

	var others []*plugin.Source
	for _, s := range c.Sources() {
		if s == nil || s.ID() == excludeSource {
			continue
		}
		if s.Can(plugin.OpSearch) && s.Can(plugin.OpStream) {
			others = append(others, s)
		}
	}
	if len(others) == 0 {
		return "", "", "", false
	}
	slices.SortFunc(others, func(a, b *plugin.Source) int {
		return cmp.Compare(a.ID(), b.ID())
	})

	type res struct {
		alt AlternativeSource
		ok  bool
	}
	ch := make(chan res, len(others))
	deadline := time.Now().Add(AutoBestTimeout)
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	for _, s := range others {
		src := s
		go func() {
			alt, matched, err := c.verifiedMatch(ctx, src, t, trackKey, lang)
			if err == nil && matched {
				ch <- res{alt: alt, ok: true}
				return
			}
			ch <- res{}
		}()
	}

	var candidates []QualityCandidate
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	for range len(others) {
		select {
		case r := <-ch:
			if !r.ok {
				continue
			}
			opts := r.alt.Options
			if len(opts) == 0 {
				opts = defaultStaticQualities()
			}
			for _, opt := range opts {
				candidates = append(candidates, QualityCandidate{
					Source:      r.alt.Source,
					TrackID:     r.alt.TrackID,
					Option:      opt,
					Approximate: r.alt.Approximate,
				})
			}
		case <-timer.C:
			goto pickAlt
		}
	}

pickAlt:
	best, found := c.selectBest(candidates, "", deadline)
	if !found || key != c.bestCacheKey(t) || gen != matchGeneration(c.Data) || c.HasTrackOverride(t) {
		return "", "", "", false
	}
	c.bestMu.Lock()
	if c.runtimeFallback == nil || len(c.runtimeFallback) >= 2048 {
		c.runtimeFallback = map[string]QualityCandidate{}
	}
	best.checkedAt = time.Now()
	best.retries = playbackRetries(best, candidates, "")
	c.runtimeFallback[key] = best
	c.bestMu.Unlock()
	return best.Source, best.TrackID, best.Option.ID, true
}

func defaultStaticQualities() []model.QualityOption {
	return []model.QualityOption{
		{ID: "standard"},
		{ID: "high", Default: true},
		{ID: "lossless"},
	}
}

// PeekMatchMeta reads the most recent verified identity without a network request.
func (c *Content) PeekMatchMeta(source string, t *model.Track) (MatchMeta, bool) {
	if source == "" || t == nil {
		return MatchMeta{}, false
	}
	return c.cachedIdentity(c.identityKey(source, t))
}

// Manual suggestions are display evidence only. Never consult this cache for
// automatic selection, recording identity, cover art or playlist writes.
var suggestionPolicy = Policy{Fresh: 10 * time.Minute, MaxAge: time.Hour, DiskOnly: true}

// A completed lookup can supply a short-lived display hint even when it
// cannot authorize automatic playback. The menu still checks availability
// before offering it. Keep this separate from checked manual suggestions.
var previewPolicy = Policy{Fresh: 30 * time.Second, MaxAge: 30 * time.Second, Memory: true}

func (c *Content) savePreview(key string, gen uint64, m MatchMeta, stats trackmatch.RecallStats) {
	if !m.Approximate || VerificationIncomplete(m.Evidence) || m.TrackID == "" || stats.Failures != 0 || stats.RateLimited || stats.BudgetExhausted || stats.Verified != 0 {
		return
	}
	matchStore(c.Data, key+"/preview", previewPolicy, m, gen)
}

func (c *Content) matchPreview(key string) (MatchMeta, bool) {
	if m, ok := peekMatch[MatchMeta](c.Data, key+"/preview", previewPolicy); ok && m.Approximate && m.TrackID != "" {
		return *m, true
	}
	return MatchMeta{}, false
}

func (c *Content) PlaybackMatch(source, id string, t *model.Track) (MatchMeta, bool) {
	if t == nil || source == "" || id == "" {
		return MatchMeta{}, false
	}
	key := c.identityKey(source, t)
	if m, ok := c.cachedIdentity(key); ok && m.TrackID == id {
		return m, true
	}
	if m, ok := peekMatch[MatchMeta](c.Data, key+"/suggestion", suggestionPolicy); ok && m.TrackID == id && m.Approximate {
		return *m, true
	}
	if c.TrackOverride != nil {
		if choice, ok := c.TrackOverride(t.Key()); ok && choice.Source == source && choice.ID == id && choice.Approximate {
			return MatchMeta{TrackID: id, Approximate: true}, true
		}
	}
	return MatchMeta{}, false
}

func (c *Content) cachedIdentity(key string) (MatchMeta, bool) {
	if cached, ok := peekMatch[matchBox](c.Data, key, identityPolicy); ok && len(cached.Candidates) > 0 {
		m := cached.Candidates[0]
		return m, m.TrackID != "" && m.Evidence.Confident && !m.Evidence.Ambiguous && !m.Approximate
	}
	return MatchMeta{}, false
}

func (c *Content) identityKey(source string, t *model.Track) string {
	space := c.matchSpace(source, t.Source, "")
	if original := catalogOriginal(t); original != t {
		space += matchDigest(c.matchSpace(source, original.Source, "")) + "/"
	}
	return space + "track/" + inputKey(t)
}

func (c *Content) saveIdentity(key string, gen uint64, metas []MatchMeta, stats trackmatch.RecallStats) {
	if stats.Failures != 0 || stats.RateLimited || stats.BudgetExhausted || len(metas) == 0 || !metas[0].Evidence.Confident {
		return
	}
	var box matchBox
	for _, m := range metas {
		if m.TrackID != "" && m.Evidence.Confident && !m.Evidence.Ambiguous && !m.Approximate {
			box.Candidates = append(box.Candidates, m)
		}
	}
	if len(box.Candidates) > 0 {
		matchStore(c.Data, key, identityPolicy, &box, gen)
	}
}

const maxMatchCandidates = 3

type matchBox struct {
	Candidates []MatchMeta
}

func (c *Content) matchTrackCandidatesInSource(src *plugin.Source, t *model.Track, trackKey string) ([]MatchMeta, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return c.matchTrackCandidatesContext(ctx, src, t)
}

func (c *Content) matchTrackCandidatesContext(ctx context.Context, src *plugin.Source, t *model.Track) ([]MatchMeta, error) {
	key := c.identityKey(src.ID(), t)
	gen := matchGeneration(c.Data)
	cached, ok := peekMatch[matchBox](c.Data, key, identityPolicy)
	if ok && len(cached.Candidates) > 0 {
		return cached.Candidates, nil
	}
	if _, hit := peekMatch[bool](c.Data, key+"/empty", emptyMatchPolicy); hit {
		return nil, nil
	}
	var stats trackmatch.RecallStats
	rows, err := c.recall(ctx, src, t, "", trackmatch.RecallOptions{Limit: maxMatchCandidates, Observe: func(v trackmatch.RecallStats) { stats = v }})
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		if stats.Calls > 0 && !stats.BudgetExhausted && !stats.RateLimited && stats.Failures == 0 && stats.Unsupported == 0 && ctx.Err() == nil {
			matchStore(c.Data, key+"/empty", emptyMatchPolicy, true, gen)
		}
		return nil, nil
	}
	out := make([]MatchMeta, 0, len(rows))
	for _, rc := range rows {
		out = append(out, candidateMeta(rc))
	}
	if ctx.Err() == nil && stats.Failures == 0 {
		c.saveIdentity(key, gen, out, stats)
		c.savePreview(key, gen, out[0], stats)
	}
	return out, nil
}

var emptyMatchPolicy = Policy{Fresh: 30 * time.Second, MaxAge: 30 * time.Second, DiskOnly: true}

func (c *Content) matchTrackInSource(src *plugin.Source, t *model.Track, trackKey string) (MatchMeta, bool, error) {
	cands, err := c.matchTrackCandidatesInSource(src, t, trackKey)
	if err != nil || len(cands) == 0 || cands[0].TrackID == "" {
		return MatchMeta{}, false, err
	}
	return cands[0], true, nil
}

func candidateMeta(rc rankedCandidate) MatchMeta {
	return MatchMeta{TrackID: rc.track.ID, Title: rc.track.Title, Artist: rc.track.ArtistNames(), Album: rc.track.Album.Name, AlbumID: rc.track.Album.ID, Cover: rc.track.Cover, Approximate: !rc.score.evidence.Confident, Evidence: rc.score.evidence}
}

func (c *Content) findAlternativeVerified(src *plugin.Source, t *model.Track, trackKey, lang string) (AlternativeSource, bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return c.verifiedMatch(ctx, src, t, trackKey, lang)
}

func (c *Content) verifiedMatch(ctx context.Context, src *plugin.Source, t *model.Track, trackKey, lang string) (AlternativeSource, bool, error) {
	return c.resolveAlternative(ctx, src, t, lang, false)
}

func (c *Content) resolveAlternative(ctx context.Context, src *plugin.Source, t *model.Track, lang string, manual bool) (AlternativeSource, bool, error) {
	key := c.identityKey(src.ID(), t)
	gen := matchGeneration(c.Data)
	// A slow quality probe in one catalog must leave time to return a
	// successful sibling. Only synchronize bookkeeping, never plugin I/O.
	probeCtx := ctx
	if deadline, ok := ctx.Deadline(); ok && interleavedSearch(src) {
		var cancel context.CancelFunc
		probeCtx, cancel = context.WithDeadline(ctx, deadline.Add(-min(100*time.Millisecond, max(0, time.Until(deadline)/8))))
		defer cancel()
	}
	var mu sync.Mutex
	options := map[string][]model.QualityOption{}
	failed := map[string]bool{}
	check := func(id string, playable bool) (bool, error) {
		mu.Lock()
		rejected := failed[id]
		mu.Unlock()
		if rejected {
			return false, nil
		}
		if err := ctx.Err(); err != nil {
			return false, err
		}
		opts, err := c.qualitiesContext(probeCtx, src.ID(), id, lang, true)
		mu.Lock()
		defer mu.Unlock()
		if err != nil || len(opts) > 0 && !hasPlayableQuality(opts) || len(opts) == 0 && !playable {
			failed[id] = true
			return false, err
		}
		options[id] = opts
		return true, nil
	}
	accept := func(meta MatchMeta) (AlternativeSource, bool, error) {
		if ctx.Err() != nil {
			return AlternativeSource{}, false, ctx.Err()
		}
		c.publishMatchCover(t, src.ID(), meta, gen)
		return AlternativeSource{Source: src.ID(), SourceName: c.SourceName(src.ID()), TrackID: meta.TrackID, Options: options[meta.TrackID], MatchSummary: meta.Summary(), Evidence: meta.Evidence, Approximate: meta.Approximate}, true, nil
	}
	if cached, ok := peekMatch[matchBox](c.Data, key, identityPolicy); ok {
		for _, meta := range cached.Candidates {
			if meta.TrackID == "" || !meta.Evidence.Confident || meta.Approximate || meta.Evidence.Ambiguous {
				continue
			}
			if valid, err := check(meta.TrackID, meta.Evidence.Playable); valid {
				return accept(meta)
			} else if errors.Is(err, trackmatch.ErrRateLimited) {
				return AlternativeSource{}, false, err
			}
		}
	} else if _, ok := peekMatch[bool](c.Data, key+"/empty", emptyMatchPolicy); ok {
		return AlternativeSource{}, false, nil
	}
	if manual {
		if m, ok := peekMatch[MatchMeta](c.Data, key+"/suggestion", suggestionPolicy); ok && m.Approximate && m.TrackID != "" {
			if valid, err := check(m.TrackID, m.Evidence.Playable); valid {
				return accept(*m)
			} else if errors.Is(err, trackmatch.ErrRateLimited) {
				return AlternativeSource{}, false, err
			}
		}
		if m, ok := c.matchPreview(key); ok {
			if valid, err := check(m.TrackID, m.Evidence.Playable); valid {
				if ctx.Err() == nil && key == c.identityKey(src.ID(), t) {
					matchStore(c.Data, key+"/suggestion", suggestionPolicy, m, gen)
				}
				return accept(m)
			} else if err != nil {
				return AlternativeSource{}, false, err
			}
		}
	}
	verified := func(v trackmatch.Candidate) (bool, error) { return check(v.Track.ID, v.Score.Playable) }
	var stats trackmatch.RecallStats
	rows, err := c.recallPlayback(ctx, src, t, trackmatch.RecallOptions{Verify: verified, Limit: maxMatchCandidates, ReturnAlternatives: true, Observe: func(v trackmatch.RecallStats) { stats = v }}, options)
	if err != nil {
		return AlternativeSource{}, false, err
	}
	if len(rows) == 0 {
		if stats.Candidates == 0 && stats.Calls > 0 && stats.Failures == 0 && !stats.RateLimited && !stats.BudgetExhausted && stats.Unsupported == 0 && ctx.Err() == nil {
			matchStore(c.Data, key+"/empty", emptyMatchPolicy, true, gen)
		}
		return AlternativeSource{}, false, nil
	}
	// Requesting alternatives only exposes candidates already ranked by
	// recall. An automatic lookup may supply a preview but never select it.
	if ctx.Err() == nil && key == c.identityKey(src.ID(), t) {
		c.savePreview(key, gen, candidateMeta(rows[0]), stats)
	}
	for _, row := range rows {
		meta := candidateMeta(row)
		if meta.Approximate {
			if !manual {
				continue
			}
			ok, err := check(meta.TrackID, meta.Evidence.Playable)
			if err != nil {
				return AlternativeSource{}, false, err
			}
			if !ok {
				continue
			}
			if ctx.Err() == nil && !stats.RateLimited && stats.Failures == 0 && !stats.BudgetExhausted && !VerificationIncomplete(meta.Evidence) && key == c.identityKey(src.ID(), t) {
				matchStore(c.Data, key+"/suggestion", suggestionPolicy, meta, gen)
			}
		} else if ctx.Err() == nil {
			c.saveIdentity(key, gen, []MatchMeta{meta}, stats)
		}
		return accept(meta)
	}
	return AlternativeSource{}, false, nil
}

// AlternativeQualities searches all other enabled source plugins (skipping any
// IDs in exclude) in parallel for a high-confidence match to t, loads each
// match's quality options, and delivers the matched sources on the main thread.
func (c *Content) AlternativeQualities(t *model.Track, exclude []string, done func([]AlternativeSource, error)) {
	c.AlternativeQualityUpdates(t, exclude, nil, done)
}

// AlternativeQualityUpdates delivers immutable, source-sorted snapshots while
// slower providers are still resolving. The final callback runs exactly once.
func (c *Content) AlternativeQualityUpdates(t *model.Track, exclude []string, progress func([]AlternativeSource), done func([]AlternativeSource, error)) {
	if t == nil || !t.FromPlugin() || strings.TrimSpace(t.Title) == "" || c.Sources == nil {
		c.Post(func() { done(nil, nil) })
		return
	}
	skip := make(map[string]bool, len(exclude))
	for _, id := range exclude {
		if id != "" {
			skip[id] = true
		}
	}
	var candidates []*plugin.Source
	for _, s := range c.Sources() {
		if s == nil || skip[s.ID()] {
			continue
		}
		if s.Can(plugin.OpSearch) && s.Can(plugin.OpStream) {
			candidates = append(candidates, s)
		}
	}
	if len(candidates) == 0 {
		c.Post(func() { done(nil, nil) })
		return
	}
	slices.SortFunc(candidates, func(a, b *plugin.Source) int {
		return cmp.Compare(a.ID(), b.ID())
	})
	lang, _ := c.language.Load().(string)
	trackKey := t.Key()

	go func() {
		type slot struct {
			alt AlternativeSource
			ok  bool
			err error
		}
		results := make(chan slot, len(candidates))
		for _, src := range candidates {
			go func() {
				alt, ok, err := c.findAlternative(src, t, trackKey, lang)
				if ok {
					c.observeCachedOptions(alt.Source, alt.TrackID, alt.Options)
				}
				results <- slot{alt, ok, err}
			}()
		}
		var out []AlternativeSource
		var failures []error
		for i := range candidates {
			sl := <-results
			if sl.ok {
				out = append(out, sl.alt)
				slices.SortFunc(out, func(a, b AlternativeSource) int { return cmp.Compare(a.Source, b.Source) })
				if progress != nil && i+1 < len(candidates) {
					snapshot := slices.Clone(out)
					c.Post(func() { progress(snapshot) })
				}
			} else if sl.err != nil {
				failures = append(failures, sl.err)
			}
		}
		c.Post(func() { done(out, errors.Join(failures...)) })
	}()
}

func (c *Content) findAlternative(src *plugin.Source, t *model.Track, trackKey, lang string) (AlternativeSource, bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return c.resolveAlternative(ctx, src, t, lang, true)
}

func hasPlayableQuality(opts []model.QualityOption) bool {
	for _, o := range opts {
		if !o.Unavailable {
			return true
		}
	}
	return false
}

func (c *Content) matchAlbumInSource(src *plugin.Source, a *model.Album, albumKey string) (MatchMeta, bool, error) {
	space := c.matchSpace(src.ID(), a.Source, "")
	origin := &model.AlbumPage{Album: a, Tracks: a.Tracks}
	digest := releaseDigest(origin)
	path := space + "album/" + matchDigest([]any{albumKey, a.Released, a.Count, digest})
	if box, ok := peekMatch[MatchMeta](c.Data, path, identityPolicy); ok && box.TrackID != "" && !box.Approximate {
		return *box, true, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	p := &sourceRecallProvider{target: &model.Track{Source: a.Source, Album: model.AlbumRef{ID: a.ID, Name: a.Name}, Year: a.Year}, c: c, src: src, ctx: ctx, remaining: 5, gen: matchGeneration(c.Data), space: space}
	if cached := p.cachedRelease(); cached != nil {
		if len(a.Tracks) == 0 || p.link.OriginDigest == digest {
			return *albumMatchMeta(cached.Album, false), true, nil
		}
		p.link = nil
	}
	// A title or artist match can supply a display hint. Only a track-list
	// comparison can constrain future recording searches.
	var unverified bool
	if len(a.Tracks) >= 3 && src.Can(plugin.OpAlbum) {
		page, seen := p.searchReleasePages(origin, nil, "")
		if page != nil {
			return *albumMatchMeta(page.Album, false), true, nil
		}
		unverified = seen
	}
	if p.limitErr != nil {
		return MatchMeta{}, false, p.limitErr
	}
	if ctx.Err() != nil {
		return MatchMeta{}, false, ctx.Err()
	}
	finish := func(v *model.Album, approx bool) (MatchMeta, bool, error) {
		if v == nil || v.ID == "" || yearsApart(a.Year, v.Year) {
			return MatchMeta{}, false, nil
		}
		m := albumMatchMeta(v, approx || unverified || p.partial || p.failed)
		if !m.Approximate && ctx.Err() == nil && !p.exhausted {
			matchStore(c.Data, path, identityPolicy, m, p.gen)
		}
		return *m, true, nil
	}
	best, tier, err := c.searchBestAlbumMatch(ctx, src, a)
	if err != nil {
		return MatchMeta{}, false, err
	}
	if best != nil && tier == 3 {
		return finish(best, false)
	}
	if cand, approx, ok := c.matchAlbumViaArtistDiscography(src, a); ok {
		return finish(cand, approx)
	}
	if cand, approx, ok := searchAlbumViaTracks(src, a); ok {
		return finish(cand, approx)
	}
	return finish(best, tier < 3)
}

func albumMatchMeta(best *model.Album, approximate bool) *MatchMeta {
	artist := best.Artist
	if len(best.Artists) > 0 {
		names := make([]string, 0, len(best.Artists))
		for _, ar := range best.Artists {
			if n := strings.TrimSpace(ar.Name); n != "" {
				names = append(names, n)
			}
		}
		if len(names) > 0 {
			artist = strings.Join(names, ", ")
		}
	}
	return &MatchMeta{
		TrackID:     best.ID,
		Title:       best.Name,
		Artist:      artist,
		Approximate: approximate,
	}
}

func albumPrimaryArtistName(a *model.Album) string {
	for _, ar := range a.Artists {
		if n := strings.TrimSpace(ar.Name); n != "" {
			return n
		}
	}
	return strings.TrimSpace(a.Artist)
}

func (c *Content) matchAlbumViaArtistDiscography(src *plugin.Source, a *model.Album) (*model.Album, bool, bool) {
	if !src.Can(plugin.OpArtist) || !src.Can(plugin.OpSearch) {
		return nil, false, false
	}
	artistName := albumPrimaryArtistName(a)
	if artistName == "" {
		return nil, false, false
	}
	cands, err := c.artistCandidates(src, a.Source, artistName)
	if err != nil || len(cands) == 0 {
		return nil, false, false
	}
	limit := min(2, len(cands))
	for _, ar := range cands[:limit] {
		page, err := Get(c.Data, c.key(src.ID(), "artist/"+url.PathEscape(ar.ID)), PolicyArtist,
			func() (*model.ArtistPage, error) { return src.Artist(ar.ID) })
		if err != nil || page == nil || len(page.Albums) == 0 {
			continue
		}
		if matched, approx, ok := matchAlbumFromDiscography(a, page.Albums); ok {
			return matched, approx, true
		}
	}
	return nil, false, false
}

// matchAlbumFromDiscography finds a matching album inside the same artist's
// discography on another platform, first by normalized title and then by
// release date (±7 days) + compatible track count (handling romaji/localized
// album names).
func matchAlbumFromDiscography(target *model.Album, albums []*model.Album) (*model.Album, bool, bool) {
	if len(albums) == 0 {
		return nil, false, false
	}
	// First, exact normalized album name within the same artist's discography.
	wantName := normMatchText(target.Name)
	if wantName != "" {
		var nameHit *model.Album
		bestDiff := 1 << 30
		targetCount := target.Count
		if targetCount == 0 {
			targetCount = len(target.Tracks)
		}
		for _, cand := range albums {
			if cand == nil || cand.ID == "" {
				continue
			}
			if yearsApart(target.Year, cand.Year) || normMatchText(cand.Name) != wantName {
				continue
			}
			diff := 0
			if targetCount > 0 && cand.Count > 0 {
				diff = targetCount - cand.Count
				if diff < 0 {
					diff = -diff
				}
			}
			if nameHit == nil || diff < bestDiff {
				nameHit = cand
				bestDiff = diff
			}
		}
		if nameHit != nil {
			return nameHit, false, true
		}
	}

	// Second, match by release date (±7 days) + compatible track count.
	targetDate, err := time.Parse("2006-01-02", strings.TrimSpace(target.Released))
	if err != nil {
		return nil, false, false
	}
	targetCount := target.Count
	if targetCount == 0 {
		targetCount = len(target.Tracks)
	}
	type scored struct {
		album     *model.Album
		dayDiff   int
		countDiff int
		exactCnt  bool
	}
	var hits []scored
	for _, cand := range albums {
		if cand == nil || cand.ID == "" {
			continue
		}
		candDate, err := time.Parse("2006-01-02", strings.TrimSpace(cand.Released))
		if err != nil {
			continue
		}
		days := int(targetDate.Sub(candDate).Hours() / 24)
		if days < 0 {
			days = -days
		}
		if days > 7 {
			continue
		}
		countDiff := 0
		exactCnt := false
		if targetCount > 0 && cand.Count > 0 {
			countDiff = targetCount - cand.Count
			if countDiff < 0 {
				countDiff = -countDiff
			}
			tol := max(1, targetCount/10)
			if targetCount == 1 {
				tol = 1
			}
			if countDiff > tol {
				continue
			}
			exactCnt = countDiff == 0
		}
		hits = append(hits, scored{album: cand, dayDiff: days, countDiff: countDiff, exactCnt: exactCnt})
	}
	if len(hits) == 0 {
		return nil, false, false
	}
	slices.SortFunc(hits, func(x, y scored) int {
		if x.exactCnt != y.exactCnt {
			if x.exactCnt {
				return -1
			}
			return 1
		}
		if x.countDiff != y.countDiff {
			return cmp.Compare(x.countDiff, y.countDiff)
		}
		return cmp.Compare(x.dayDiff, y.dayDiff)
	})
	best := hits[0]
	if targetCount <= 1 {
		// For singles, require a unique hit in the ±7-day window so two
		// same-day singles aren't confused.
		if len(hits) > 1 {
			return nil, false, false
		}
		sameTrackName := len(target.Tracks) > 0 && normMatchText(best.album.Name) == normMatchText(target.Tracks[0].Title)
		return best.album, !sameTrackName, true
	}
	// Multi-track album: if multiple albums released in the same week tie on
	// exact track count and date proximity, treat as ambiguous.
	if len(hits) > 1 && hits[1].exactCnt == best.exactCnt && hits[1].countDiff == best.countDiff && hits[1].dayDiff == best.dayDiff {
		return nil, false, false
	}
	confident := best.exactCnt && best.dayDiff <= 3
	return best.album, !confident, true
}

// searchAlbumViaTracks matches an album on src by searching up to two
// representative tracks from a.Tracks and finding an album ID confirmed by
// both tracks (or a year-confirmed single track).
func searchAlbumViaTracks(src *plugin.Source, a *model.Album) (*model.Album, bool, bool) {
	if !src.Can(plugin.OpSearch) || len(a.Tracks) == 0 {
		return nil, false, false
	}
	var sampled []*model.Track
	seenTitles := map[string]bool{}
	addSample := func(tr *model.Track) {
		if tr == nil {
			return
		}
		nt := normMatchText(tr.Title)
		if nt == "" || seenTitles[nt] {
			return
		}
		seenTitles[nt] = true
		sampled = append(sampled, tr)
	}
	addSample(a.Tracks[0])
	if len(a.Tracks) >= 2 {
		addSample(a.Tracks[len(a.Tracks)/2])
		if len(sampled) < 2 {
			for _, tr := range a.Tracks[1:] {
				addSample(tr)
				if len(sampled) >= 2 {
					break
				}
			}
		}
	}
	if len(sampled) == 0 {
		return nil, false, false
	}

	type albumVote struct {
		album   *model.Album
		votes   int
		rankSum int
	}
	votes := map[string]*albumVote{}
	fallbackArtist := albumPrimaryArtistName(a)

	for _, tr := range sampled {
		title := stripArtistPrefix(strings.TrimSpace(tr.Title), tr.Artists)
		if title == "" {
			continue
		}
		trArtists := tr.Artists
		if len(trArtists) == 0 {
			trArtists = albumArtistRefs(a)
		}
		query := title
		if len(tr.Artists) > 0 && strings.TrimSpace(tr.Artists[0].Name) != "" {
			query = title + " " + strings.TrimSpace(tr.Artists[0].Name)
		} else if fallbackArtist != "" {
			query = title + " " + fallbackArtist
		}
		res, err := src.Search(query, model.SearchTracks, 0)
		if err != nil || res == nil {
			continue
		}
		hitAlbums := map[string]bool{}
		for rank, cand := range res.Tracks {
			if cand == nil || cand.Album.ID == "" || yearsApart(a.Year, cand.Year) || hitAlbums[cand.Album.ID] {
				continue
			}
			if ok, _, _ := matchTitleSimilarity(tr.Title, tr.Artists, cand.Title, cand.Artists); !ok {
				continue
			}
			if tr.Duration > 0 && cand.Duration > 0 {
				diff := tr.Duration - cand.Duration
				if diff < 0 {
					diff = -diff
				}
				if diff > maxAltDurationDiff {
					continue
				}
			}
			if len(trArtists) > 0 {
				if hit, ratio := matchArtistSets(trArtists, cand.Artists); !hit || ratio < .8 {
					continue
				}
			}
			hitAlbums[cand.Album.ID] = true
			v := votes[cand.Album.ID]
			if v == nil {
				al := &model.Album{
					Source: src.ID(),
					ID:     cand.Album.ID,
					Name:   cand.Album.Name,
					Artist: cand.ArtistNames(),
					Year:   cand.Year,
				}
				if len(cand.Artists) > 0 {
					al.Artists = cand.Artists
				}
				v = &albumVote{album: al}
				votes[cand.Album.ID] = v
			}
			v.votes++
			v.rankSum += rank
		}
	}

	if len(votes) == 0 {
		return nil, false, false
	}
	var list []*albumVote
	for _, v := range votes {
		list = append(list, v)
	}
	slices.SortFunc(list, func(x, y *albumVote) int {
		if x.votes != y.votes {
			return cmp.Compare(y.votes, x.votes)
		}
		return cmp.Compare(x.rankSum, y.rankSum)
	})
	top := list[0]
	if len(sampled) >= 2 {
		if top.votes < 2 {
			return nil, false, false
		}
		// Unique 2/2 track consensus is high confidence; multiple 2/2 albums
		// (e.g. original + compilation) are marked approximate.
		ambiguous := len(list) > 1 && list[1].votes >= 2
		return top.album, ambiguous, true
	}
	// Single-track album: only accept when the single track's album is clearly
	// matching (same title as the track) and mark approximate if album titles differ.
	sameTitle := normMatchText(top.album.Name) == normMatchText(a.Name)
	return top.album, !sameTitle, true
}

func (c *Content) searchBestAlbumMatch(ctx context.Context, src *plugin.Source, a *model.Album) (*model.Album, int, error) {
	name := strings.TrimSpace(a.Name)
	if name == "" {
		return nil, 0, nil
	}
	var artistNames []string
	for _, ar := range a.Artists {
		if n := strings.TrimSpace(ar.Name); n != "" {
			artistNames = append(artistNames, n)
		}
	}
	if len(artistNames) == 0 && strings.TrimSpace(a.Artist) != "" {
		artistNames = append(artistNames, strings.TrimSpace(a.Artist))
	}

	var queries []string
	addQuery := func(q string) {
		q = strings.TrimSpace(q)
		if q != "" && !slices.Contains(queries, q) {
			queries = append(queries, q)
		}
	}
	if len(artistNames) > 0 {
		addQuery(name + " " + artistNames[0])
		if len(artistNames) > 1 {
			addQuery(name + " " + strings.Join(artistNames[:min(3, len(artistNames))], " "))
		}
	}
	addQuery(name)

	var best *model.Album
	bestTier := 0
	var lastErr error
	succeeded := false
	for _, q := range queries {
		key := c.matchSpace(src.ID(), a.Source, "") + "album-query/" + matchDigest(q)
		res, err := sharedMatchRequest(ctx, c, src.ID(), key, func(work context.Context) (*model.SearchResult, error) {
			return src.SearchContext(work, q, model.SearchAlbums, 0, "", true)
		})
		if errors.Is(err, trackmatch.ErrRateLimited) {
			return nil, 0, err
		}
		if err != nil {
			lastErr = err
			continue
		}
		succeeded = true
		if res != nil {
			eligible := slices.DeleteFunc(slices.Clone(res.Albums), func(v *model.Album) bool { return v == nil || yearsApart(a.Year, v.Year) })
			if cand, tier := matchAlbumScored(a, eligible); cand != nil && tier > bestTier {
				if res.Partial {
					tier = min(tier, 2)
				}
				best, bestTier = cand, tier
				if bestTier >= 3 {
					return best, bestTier, nil
				}
			}
		}
	}
	if best != nil {
		return best, bestTier, nil
	}
	if !succeeded && lastErr != nil {
		return nil, 0, lastErr
	}
	return nil, 0, nil
}

func albumArtistRefs(a *model.Album) []model.ArtistRef {
	if len(a.Artists) > 0 {
		return a.Artists
	}
	if strings.TrimSpace(a.Artist) != "" {
		return []model.ArtistRef{{Name: a.Artist}}
	}
	return nil
}

func (c *Content) matchArtistInSource(src *plugin.Source, a *model.Artist, artistKey string) (MatchMeta, bool, error) {
	rows, err := c.artistCandidates(src, a.Source, a.Name)
	if err != nil || len(rows) == 0 {
		return MatchMeta{}, false, err
	}
	return MatchMeta{TrackID: rows[0].ID, Title: rows[0].Name, Approximate: len(rows) > 1}, true, nil
}

// Cache search candidates, not an equivalence between people with the same
// name. A biography lookup may need to skip an empty duplicate profile.
func (c *Content) artistCandidates(src *plugin.Source, origin, name string) ([]*model.Artist, error) {
	key := c.matchSpace(src.ID(), origin, "") + "artists/" + matchDigest(name)
	if rows, ok := peekMatch[[]*model.Artist](c.Data, key, artistMatchPolicy); ok && len(*rows) > 0 {
		return *rows, nil
	}
	gen := matchGeneration(c.Data)
	rows, err := searchExactArtists(src, name)
	if err == nil && len(rows) > 0 {
		matchStore(c.Data, key, artistMatchPolicy, rows, gen)
	}
	return rows, err
}

func searchBestArtistMatch(src *plugin.Source, a *model.Artist) (*model.Artist, error) {
	cands, err := searchExactArtists(src, a.Name)
	if err != nil || len(cands) == 0 {
		return nil, err
	}
	return cands[0], nil
}

// searchExactArtists returns up to 3 distinct artist candidates on src whose
// normalized name exactly matches name. When name contains whitespace (e.g.
// "星乃 一歌") and yields no exact matches, it retries with spaces removed.
func searchExactArtists(src *plugin.Source, name string) ([]*model.Artist, error) {
	trimmed := strings.TrimSpace(name)
	want := normMatchText(trimmed)
	if want == "" {
		return nil, nil
	}
	var queries []string
	queries = append(queries, trimmed)
	compact := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, trimmed)
	if primary := strings.TrimSpace(trackmatch.StripBracketed(trimmed)); primary != "" && primary != trimmed {
		queries = append(queries, primary)
	}
	if compact != "" && compact != trimmed {
		queries = append(queries, compact)
	}

	var out []*model.Artist
	seen := map[string]bool{}
	var lastErr error
	succeeded := false
	for _, q := range queries {
		res, err := src.Search(q, model.SearchArtists, 0)
		if err != nil {
			lastErr = err
			continue
		}
		succeeded = true
		if res == nil || res.Partial {
			continue
		}
		for _, cand := range res.Artists {
			if cand == nil || cand.ID == "" || seen[cand.ID] {
				continue
			}
			if matchSingleArtistName(trimmed, cand.Name) {
				seen[cand.ID] = true
				out = append(out, cand)
				if len(out) >= 3 {
					return out, nil
				}
			}
		}
		if len(out) > 0 {
			return out, nil
		}
	}
	if !succeeded && lastErr != nil {
		return nil, lastErr
	}
	return out, nil
}

// findArtistDescriptionInSource resolves a non-empty artist biography on src
// for artist a, skipping excludeID (used when the artist's own source has a
// duplicate empty stub ID alongside a populated artist entry).
func (c *Content) findArtistDescriptionInSource(src *plugin.Source, a *model.Artist, artistKey, excludeID string) (IntroEntry, bool) {
	path := c.matchSpace(src.ID(), a.Source, "") + "ardesc/" + matchDigest([]string{artistKey, a.Name})
	if excludeID != "" {
		path += "/ex/" + url.PathEscape(excludeID)
	}
	if text, ok := peekMatch[string](c.Data, path, artistMatchPolicy); ok && *text != "" {
		return IntroEntry{Source: src.ID(), SourceName: c.SourceName(src.ID()), Text: *text}, true
	}
	gen := matchGeneration(c.Data)
	cands, err := c.artistCandidates(src, a.Source, a.Name)
	if err != nil {
		return IntroEntry{}, false
	}
	for _, cand := range cands {
		if cand == nil || cand.ID == "" || cand.ID == excludeID {
			continue
		}
		page, err := Get(c.Data, c.key(src.ID(), "artist/"+url.PathEscape(cand.ID)), PolicyArtist,
			func() (*model.ArtistPage, error) { return src.Artist(cand.ID) })
		if err != nil || page == nil || page.Artist == nil {
			continue
		}
		if text := strings.TrimSpace(page.Artist.Description); text != "" {
			matchStore(c.Data, path, artistMatchPolicy, text, gen)
			return IntroEntry{Source: src.ID(), SourceName: c.SourceName(src.ID()), Text: text}, true
		}
	}
	return IntroEntry{}, false
}
