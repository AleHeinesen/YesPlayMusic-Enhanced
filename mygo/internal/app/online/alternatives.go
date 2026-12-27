package online

import (
	"cmp"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

// MatchMeta records a cross-source track match together with the matched
// candidate's display metadata and whether it was a low-confidence (Tier 1)
// approximate match (title + duration only, artist and album differed).
type MatchMeta struct {
	TrackID     string
	Title       string
	Artist      string
	Album       string
	AlbumID     string
	Cover       string
	Approximate bool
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
	Source      string
	TrackID     string
	Option      model.QualityOption
	Approximate bool // true when matched only approximately (title+duration, artist/album differed)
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
//  1. Prefer non-approximate (exact/verified) matches over approximate matches;
//     approximate matches are only selected when no non-approximate source has
//     a playable quality.
//  2. Highest quality tier (QualityRank)
//  3. On equal tier, largest file size (Option.Size; falls back to BitRate
//     only when both sizes are unknown)
//  4. On equal tier and size, prefer currentSource (the active platform)
//  5. Deterministic tie-breaker by Source ID, then Option ID.
func SelectBestQuality(candidates []QualityCandidate, currentSource string) (QualityCandidate, bool) {
	var best QualityCandidate
	found := false
	for _, c := range candidates {
		if c.Source == "" || c.TrackID == "" || !model.ValidQualityID(c.Option.ID) ||
			model.IsProcessedQuality(c.Option.ID) || c.Option.Unavailable {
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
	if ra, rb := QualityRank(a.Option), QualityRank(b.Option); ra != rb {
		return ra > rb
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

func (c *Content) bestCacheKey(t *model.Track) string {
	lang, _ := c.language.Load().(string)
	var parts []string
	if c.Sources != nil {
		for _, s := range c.Sources() {
			if s != nil {
				parts = append(parts, c.Space(s.ID()))
			}
		}
		slices.Sort(parts)
	}
	chosen := ""
	if c.Chosen != nil {
		chosen = c.Chosen()
	}
	return lang + "|" + chosen + "|" + strings.Join(parts, ",") + "|" + t.Key()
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
	if !hit || cand.Source == "" || cand.TrackID == "" || !model.ValidQualityID(cand.Option.ID) || model.IsProcessedQuality(cand.Option.ID) {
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
	if !hit || cand.Source == "" || cand.TrackID == "" || !model.ValidQualityID(cand.Option.ID) || model.IsProcessedQuality(cand.Option.ID) {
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
	if src, tid, q, hit := c.PeekBestTarget(t); hit {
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
	var baseCh chan sourceResult
	if !skipBase {
		baseCh = make(chan sourceResult, 1)
		go func() {
			opts, _ := c.qualitiesSync(baseSrc, baseID, lang)
			if len(opts) == 0 {
				opts = defaultStaticQualities()
			}
			baseCh <- sourceResult{source: baseSrc, trackID: baseID, opts: opts}
		}()
	}

	altCh := make(chan sourceResult, len(otherSources))
	for _, s := range otherSources {
		src := s
		go func() {
			alt, matched, err := c.findAlternativeVerified(src, t, trackKey, lang)
			if err == nil && matched {
				opts := alt.Options
				if len(opts) == 0 {
					opts = defaultStaticQualities()
				}
				altCh <- sourceResult{source: alt.Source, trackID: alt.TrackID, opts: opts, approximate: alt.Approximate}
				return
			}
			altCh <- sourceResult{}
		}()
	}

	var results []sourceResult
	if baseCh != nil {
		results = append(results, <-baseCh)
	}

	if len(otherSources) > 0 {
		timer := time.NewTimer(AutoBestTimeout)
		defer timer.Stop()
		for range len(otherSources) {
			select {
			case r := <-altCh:
				if r.source != "" && r.trackID != "" {
					results = append(results, r)
				}
			case <-timer.C:
				goto pick
			}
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
	best, found := SelectBestQuality(candidates, currentSource)
	if !found {
		return "", "", "", false
	}
	key := c.bestCacheKey(t)
	c.bestMu.Lock()
	if c.best == nil {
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
	if t == nil || !t.FromPlugin() || strings.TrimSpace(t.Title) == "" || c.Sources == nil {
		return "", "", "", false
	}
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
	for _, s := range others {
		src := s
		go func() {
			alt, matched, err := c.findAlternativeVerified(src, t, trackKey, lang)
			if err == nil && matched {
				ch <- res{alt: alt, ok: true}
				return
			}
			ch <- res{}
		}()
	}

	var candidates []QualityCandidate
	timer := time.NewTimer(AutoBestTimeout)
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
	best, found := SelectBestQuality(candidates, "")
	if !found {
		return "", "", "", false
	}
	key := c.bestCacheKey(t)
	c.bestMu.Lock()
	if c.runtimeFallback == nil {
		c.runtimeFallback = map[string]QualityCandidate{}
	}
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

// PeekMatchMeta returns cached cross-source match metadata for (source, t)
// without blocking, if a match has already been resolved.
func (c *Content) PeekMatchMeta(source string, t *model.Track) (MatchMeta, bool) {
	if source == "" || t == nil {
		return MatchMeta{}, false
	}
	c.bestMu.Lock()
	m, ok := c.matchMeta[source+"|"+t.Key()]
	c.bestMu.Unlock()
	return m, ok && m.TrackID != ""
}

func (c *Content) rememberMatchMeta(source, trackKey string, m MatchMeta) {
	if source == "" || trackKey == "" || m.TrackID == "" {
		return
	}
	c.bestMu.Lock()
	if c.matchMeta == nil {
		c.matchMeta = map[string]MatchMeta{}
	}
	c.matchMeta[source+"|"+trackKey] = m
	c.bestMu.Unlock()
}

const maxMatchCandidates = 3

type matchBox struct {
	Candidates []MatchMeta
}

func (c *Content) matchTrackCandidatesInSource(src *plugin.Source, t *model.Track, trackKey string) ([]MatchMeta, error) {
	path := "alt7/" + url.PathEscape(trackKey)
	box, err := Get(c.Data, c.key(src.ID(), path), PolicyQualities, func() (*matchBox, error) {
		ranked, err := c.searchTrackMatches(src, t, maxMatchCandidates)
		if err != nil {
			return nil, err
		}
		if len(ranked) == 0 {
			return &matchBox{}, nil
		}
		out := make([]MatchMeta, 0, len(ranked))
		for _, rc := range ranked {
			out = append(out, MatchMeta{
				TrackID:     rc.track.ID,
				Title:       rc.track.Title,
				Artist:      rc.track.ArtistNames(),
				Album:       rc.track.Album.Name,
				AlbumID:     rc.track.Album.ID,
				Cover:       rc.track.Cover,
				Approximate: rc.score.tier == 1,
			})
		}
		return &matchBox{Candidates: out}, nil
	})
	if err != nil || box == nil || len(box.Candidates) == 0 {
		return nil, err
	}
	c.rememberMatchMeta(src.ID(), trackKey, box.Candidates[0])
	return box.Candidates, nil
}

func (c *Content) matchTrackInSource(src *plugin.Source, t *model.Track, trackKey string) (MatchMeta, bool, error) {
	cands, err := c.matchTrackCandidatesInSource(src, t, trackKey)
	if err != nil || len(cands) == 0 || cands[0].TrackID == "" {
		return MatchMeta{}, false, err
	}
	return cands[0], true, nil
}

func (c *Content) findAlternativeVerified(src *plugin.Source, t *model.Track, trackKey, lang string) (AlternativeSource, bool, error) {
	cands, err := c.matchTrackCandidatesInSource(src, t, trackKey)
	if err != nil || len(cands) == 0 {
		return AlternativeSource{}, false, err
	}
	var lastErr error
	for _, m := range cands {
		if m.TrackID == "" {
			continue
		}
		opts, qErr := c.qualitiesSync(src.ID(), m.TrackID, lang)
		if qErr != nil && c.SourceCan(src.ID(), plugin.OpQualities) {
			lastErr = qErr
			continue
		}
		if len(opts) > 0 && !hasPlayableQuality(opts) {
			// Candidate #1 is unavailable (e.g. deleted compilation); try next ranked candidate.
			continue
		}
		c.rememberMatchMeta(src.ID(), trackKey, m)
		return AlternativeSource{
			Source:       src.ID(),
			SourceName:   c.SourceName(src.ID()),
			TrackID:      m.TrackID,
			Options:      opts,
			MatchSummary: m.Summary(),
			Approximate:  m.Approximate,
		}, true, nil
	}
	return AlternativeSource{}, false, lastErr
}

// AlternativeQualities searches all other enabled source plugins (skipping any
// IDs in exclude) in parallel for a high-confidence match to t, loads each
// match's quality options, and delivers the matched sources on the main thread.
func (c *Content) AlternativeQualities(t *model.Track, exclude []string, done func([]AlternativeSource, error)) {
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
		slots := make([]slot, len(candidates))
		var wg sync.WaitGroup
		for i, s := range candidates {
			wg.Add(1)
			go func(idx int, src *plugin.Source) {
				defer wg.Done()
				alt, ok, err := c.findAlternative(src, t, trackKey, lang)
				slots[idx] = slot{alt: alt, ok: ok, err: err}
			}(i, s)
		}
		wg.Wait()

		var out []AlternativeSource
		var firstErr error
		for _, sl := range slots {
			if sl.ok {
				out = append(out, sl.alt)
			} else if sl.err != nil && firstErr == nil {
				firstErr = sl.err
			}
		}
		c.Post(func() { done(out, firstErr) })
	}()
}

func (c *Content) findAlternative(src *plugin.Source, t *model.Track, trackKey, lang string) (AlternativeSource, bool, error) {
	cands, err := c.matchTrackCandidatesInSource(src, t, trackKey)
	if err != nil || len(cands) == 0 {
		return AlternativeSource{}, false, err
	}
	for _, m := range cands {
		if m.TrackID == "" {
			continue
		}
		opts, _ := c.qualitiesSync(src.ID(), m.TrackID, lang)
		if len(opts) > 0 && !hasPlayableQuality(opts) {
			continue
		}
		c.rememberMatchMeta(src.ID(), trackKey, m)
		return AlternativeSource{
			Source:       src.ID(),
			SourceName:   c.SourceName(src.ID()),
			TrackID:      m.TrackID,
			Options:      opts,
			MatchSummary: m.Summary(),
			Approximate:  m.Approximate,
		}, true, nil
	}
	return AlternativeSource{}, false, nil
}

func hasPlayableQuality(opts []model.QualityOption) bool {
	for _, o := range opts {
		if !o.Unavailable {
			return true
		}
	}
	return false
}

type rankedCandidate struct {
	track *model.Track
	score matchScore
}

type albumTracksBox struct {
	AlbumID  string
	AlbumSim float64
	Tier     int
	Tracks   []*model.Track
}

// lookupAlbumTracksInSource finds the matching album for t in src and loads
// its tracklist, caching the result under PolicyAlbum so subsequent tracks
// from the same album require zero extra network requests.
func (c *Content) lookupAlbumTracksInSource(src *plugin.Source, t *model.Track) (tracks []*model.Track, albumSim float64, albumTier int) {
	if c == nil || src == nil || t == nil || !src.Can(plugin.OpAlbum) {
		return nil, 0, 0
	}
	albumName := strings.TrimSpace(t.Album.Name)
	if albumName == "" {
		return nil, 0, 0
	}
	artistKey := ""
	if len(t.Artists) > 0 {
		artistKey = normMatchText(t.Artists[0].Name)
	}
	cacheKey := "altracks1/" + url.PathEscape(normMatchText(albumName)+"|"+artistKey)
	box, err := Get(c.Data, c.key(src.ID(), cacheKey), PolicyAlbum, func() (*albumTracksBox, error) {
		targetAlbum := &model.Album{
			Source:  t.Source,
			ID:      t.Album.ID,
			Name:    albumName,
			Artists: t.Artists,
			Year:    t.Year,
		}
		best, tier, err := searchBestAlbumMatch(src, targetAlbum)
		if err != nil {
			return nil, err
		}
		if best == nil || best.ID == "" || tier < 1 {
			return &albumTracksBox{}, nil
		}
		page, err := src.Album(best.ID)
		if err != nil || page == nil || len(page.Tracks) == 0 {
			return &albumTracksBox{}, nil
		}
		sim := 0.90
		if ok, s, _ := matchAlbumNameSimilarity(albumName, page.Album.Name); ok {
			sim = s
		} else if ok, s, _ := matchAlbumNameSimilarity(albumName, best.Name); ok {
			sim = s
		}
		return &albumTracksBox{
			AlbumID:  best.ID,
			AlbumSim: sim,
			Tier:     tier,
			Tracks:   page.Tracks,
		}, nil
	})
	if err != nil || box == nil || len(box.Tracks) == 0 {
		return nil, 0, 0
	}
	return box.Tracks, box.AlbumSim, box.Tier
}

// hasStrongPlayableMatch reports whether byID already contains a playable
// high-confidence match (Tier 2 or 3) so the recall funnel can stop early.
func hasStrongPlayableMatch(byID map[string]rankedCandidate) bool {
	for _, rc := range byID {
		if rc.score.tier >= 2 && rc.score.playable {
			return true
		}
	}
	return false
}

// searchTrackMatches runs the three-stage, probability-ordered, early-stopping
// recall funnel for t against src. Every candidate from every stage is gated
// and scored by the unified trackFingerprint comparator so no stage can bypass
// version/duration/number safety checks:
//
//   - Stage 1 (Fast path, ~90% of songs): full clean title + artist search.
//     Stops immediately on a playable Tier-2/3 hit (1 network request).
//   - Stage 2 (Album tracklist lookup, cached per album): searches for the
//     matching album on src, loads its tracklist, and matches via fingerprint
//     (handles arbitrary prefixes/suffixes, bilingual swaps, and even pure
//     translations via unique duration inside a verified album).
//   - Stage 3 (Format-agnostic fallback phrases): extracts script blocks and
//     multi-word edge phrases (e.g. "Tea Funk happy afternoon" -> "Tea Funk"
//   - artist) plus album/bare-title fallbacks for singles or mismatched
//     album names.
func (c *Content) searchTrackMatches(src *plugin.Source, t *model.Track, limit int) ([]rankedCandidate, error) {
	return searchBestMatchesWithAlbum(src, t, limit, func() ([]*model.Track, float64, int) {
		return c.lookupAlbumTracksInSource(src, t)
	})
}

func searchBestMatches(src *plugin.Source, t *model.Track, limit int) ([]rankedCandidate, error) {
	return searchBestMatchesWithAlbum(src, t, limit, nil)
}

func searchBestMatchesWithAlbum(src *plugin.Source, t *model.Track, limit int, lookupAlbum func() ([]*model.Track, float64, int)) ([]rankedCandidate, error) {
	rawTitle := strings.TrimSpace(t.Title)
	if rawTitle == "" {
		return nil, nil
	}
	tf := buildTrackFingerprint(t)
	title := tf.cleanTitle
	var artistNames []string
	for _, a := range t.Artists {
		if n := strings.TrimSpace(a.Name); n != "" {
			artistNames = append(artistNames, n)
		}
	}
	album := tf.albumName

	seenQuery := map[string]bool{}
	makeQueryList := func(raw []string) []string {
		var out []string
		for _, q := range raw {
			q = strings.TrimSpace(q)
			if q != "" && !seenQuery[q] {
				seenQuery[q] = true
				out = append(out, q)
			}
		}
		return out
	}

	var lastErr error
	succeeded := false
	byID := map[string]rankedCandidate{}
	mergeCandidates := func(cands []rankedCandidate) {
		for _, rc := range cands {
			prev, exists := byID[rc.track.ID]
			if !exists || rc.score.betterThan(prev.score) {
				byID[rc.track.ID] = rc
			}
		}
	}
	runQueries := func(queries []string) bool {
		for _, q := range queries {
			res, err := src.Search(q, model.SearchTracks, 0)
			if err != nil {
				lastErr = err
				continue
			}
			succeeded = true
			if res != nil {
				mergeCandidates(rankTrackCandidatesWithFP(tf, res.Tracks, limit))
				if hasStrongPlayableMatch(byID) {
					return true
				}
			}
		}
		return false
	}

	// Stage 1: Highest-probability fast path (full clean title + artist).
	var stage1 []string
	if len(artistNames) > 0 {
		stage1 = append(stage1, title+" "+artistNames[0])
		if len(artistNames) > 1 {
			stage1 = append(stage1, title+" "+strings.Join(artistNames[:min(3, len(artistNames))], " "))
		}
	} else if album != "" {
		stage1 = append(stage1, title+" "+album)
	} else {
		stage1 = append(stage1, title)
	}
	if runQueries(makeQueryList(stage1)) {
		return sortAndCapCandidates(byID, limit), nil
	}

	// Stage 2: Album tracklist recall (cached per album). Ideal when titles
	// carry platform-specific subtitles, translations, or swapped word order.
	if lookupAlbum != nil && album != "" {
		if albumTracks, albumSim, albumTier := lookupAlbum(); len(albumTracks) > 0 {
			succeeded = true
			if albumTier >= 2 {
				// Artist or release year confirmed the album: allow both title-overlap
				// scoring and the pure-translation unique-duration fallback.
				mergeCandidates(matchFromAlbumTracks(tf, albumTracks, albumSim, limit))
			} else {
				// Album name matched without artist/year confirmation: only accept
				// tracks that pass full fingerprint title+duration scoring (never
				// guess a 0-overlap translation).
				for _, cand := range albumTracks {
					if sc, ok := compareFingerprints(tf, cand, albumSim); ok {
						mergeCandidates([]rankedCandidate{{track: cand, score: sc}})
					}
				}
			}
			if hasStrongPlayableMatch(byID) {
				return sortAndCapCandidates(byID, limit), nil
			}
		}
	}

	// Stage 3: Format-agnostic fallback queries for singles, compilations, or
	// albums named differently across platforms.
	var stage3 []string
	if album != "" {
		stage3 = append(stage3, title+" "+album)
	}
	if len(artistNames) > 0 {
		for _, phrase := range extractFallbackPhrases(title) {
			stage3 = append(stage3, phrase+" "+artistNames[0])
		}
	}
	stage3 = append(stage3, title)
	if rawTitle != title {
		stage3 = append(stage3, rawTitle)
	}
	if runQueries(makeQueryList(stage3)) {
		return sortAndCapCandidates(byID, limit), nil
	}

	if len(byID) > 0 {
		return sortAndCapCandidates(byID, limit), nil
	}
	if !succeeded && lastErr != nil {
		return nil, lastErr
	}
	return nil, nil
}

func sortAndCapCandidates(byID map[string]rankedCandidate, limit int) []rankedCandidate {
	out := make([]rankedCandidate, 0, len(byID))
	for _, rc := range byID {
		out = append(out, rc)
	}
	slices.SortFunc(out, func(a, b rankedCandidate) int {
		if a.score.betterThan(b.score) {
			return -1
		}
		if b.score.betterThan(a.score) {
			return 1
		}
		return cmp.Compare(a.track.ID, b.track.ID)
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

type matchScore struct {
	tier        int // 3: artist set overlap, 2: album token-set match, 1: title match + tight duration (<=2s)
	albumHit    bool
	playable    bool
	artistRatio float64 // symmetric artist-set overlap ratio
	albumSim    float64 // album similarity score (0..1)
	titleSim    float64 // substantive token-set / plagiarism core-block similarity
	diff        time.Duration
}

func (a matchScore) betterThan(b matchScore) bool {
	if a.tier != b.tier {
		return a.tier > b.tier
	}
	if a.playable != b.playable {
		return a.playable
	}
	if a.albumHit != b.albumHit {
		return a.albumHit
	}
	if a.artistRatio != b.artistRatio {
		return a.artistRatio > b.artistRatio
	}
	if a.albumSim != b.albumSim {
		return a.albumSim > b.albumSim
	}
	if a.titleSim != b.titleSim {
		return a.titleSim > b.titleSim
	}
	return a.diff < b.diff
}

// matchTrack finds the highest-confidence equivalent of target among candidates
// using order-independent substantive token-set similarity, version-attribute
// compatibility (inst/live/remix/cover), multi-artist set overlap, and tiered
// duration alignment.
func matchTrack(target *model.Track, candidates []*model.Track) *model.Track {
	best, _ := matchTrackScored(target, candidates)
	return best
}

// stripArtistPrefix strips a leading "<Artist(s)> - " prefix that sources like
// Kugou sometimes bake into track titles, delegating to model.CleanTrackTitle
// with fallback overlap for partial artist lists.
func stripArtistPrefix(title string, artists []model.ArtistRef) string {
	if cleaned := model.CleanTrackTitle(title, artists); cleaned != strings.TrimSpace(title) {
		return cleaned
	}
	trimmed := strings.TrimSpace(title)
	if trimmed == "" || len(artists) == 0 {
		return trimmed
	}
	wantArtists := normalizedArtists(artists)
	if len(wantArtists) == 0 {
		return trimmed
	}
	for _, sep := range []string{" - ", " — ", " – "} {
		left, right, ok := strings.Cut(trimmed, sep)
		if !ok {
			continue
		}
		right = strings.TrimSpace(right)
		if normMatchText(right) == "" {
			continue
		}
		leftArtists := normalizedArtists([]model.ArtistRef{{Name: left}})
		if len(leftArtists) > 0 && artistsOverlap(leftArtists, wantArtists) {
			return right
		}
	}
	return trimmed
}

func matchTrackScored(target *model.Track, candidates []*model.Track) (*model.Track, matchScore) {
	ranked := rankTrackCandidates(target, candidates, 1)
	if len(ranked) == 0 {
		return nil, matchScore{}
	}
	return ranked[0].track, ranked[0].score
}

func rankTrackCandidates(target *model.Track, candidates []*model.Track, limit int) []rankedCandidate {
	if target == nil || strings.TrimSpace(target.Title) == "" {
		return nil
	}
	return rankTrackCandidatesWithFP(buildTrackFingerprint(target), candidates, limit)
}

func rankTrackCandidatesWithFP(tf trackFingerprint, candidates []*model.Track, limit int) []rankedCandidate {
	if len(tf.titleTokens) == 0 {
		return nil
	}
	byID := map[string]rankedCandidate{}
	for _, c := range candidates {
		if sc, ok := compareFingerprints(tf, c, 0); ok {
			if prev, exists := byID[c.ID]; !exists || sc.betterThan(prev.score) {
				byID[c.ID] = rankedCandidate{track: c, score: sc}
			}
		}
	}
	return sortAndCapCandidates(byID, limit)
}

func normalizedArtists(artists []model.ArtistRef) []string {
	var out []string
	for _, a := range artists {
		for _, part := range splitArtistText(a.Name) {
			if n := normMatchText(part); n != "" && !slices.Contains(out, n) {
				out = append(out, n)
			}
		}
	}
	return out
}

func splitArtistText(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		switch r {
		case '/', '、', ',', '，', '&', ';', '；', '+', '×':
			return true
		}
		return false
	})
}

func artistsOverlap(a, b []string) bool {
	for _, x := range a {
		if slices.Contains(b, x) {
			return true
		}
	}
	return false
}

// normMatchText normalizes track titles and artist names for cross-platform
// matching by applying NFKC, Latin accent stripping, Trad/Simp CJK folding,
// dropping parenthesized suffixes, and stripping whitespace and punctuation.
func normMatchText(s string) string {
	s = normalizeInput(stripBracketed(s))
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r == 0x3000 {
			continue
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == 'ー' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func stripBracketed(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	depth := 0
	for _, r := range s {
		switch r {
		case '(', '[', '（', '【':
			depth++
			continue
		case ')', ']', '）', '】':
			if depth > 0 {
				depth--
			}
			continue
		}
		if depth == 0 {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (c *Content) matchAlbumInSource(src *plugin.Source, a *model.Album, albumKey string) (MatchMeta, bool, error) {
	path := "alalt3/" + url.PathEscape(albumKey)
	box, err := Get(c.Data, c.key(src.ID(), path), PolicyAlbum, func() (*MatchMeta, error) {
		best, tier, err := searchBestAlbumMatch(src, a)
		if err != nil {
			return nil, err
		}
		if best != nil && tier >= 2 {
			return albumMatchMeta(best, false), nil
		}
		// Fallback 1: match via the artist's discography (handles romaji vs
		// Japanese/translated album titles such as "Anohi Anotoki" vs "あの日 あの時").
		if cand, approx, ok := c.matchAlbumViaArtistDiscography(src, a); ok {
			return albumMatchMeta(cand, approx), nil
		}
		// Fallback 2: match via 2-track album consensus (handles compilations,
		// OSTs, different artist spellings, or artists with >100 albums).
		if cand, approx, ok := searchAlbumViaTracks(src, a); ok {
			return albumMatchMeta(cand, approx), nil
		}
		if best != nil {
			return albumMatchMeta(best, tier == 1), nil
		}
		return &MatchMeta{}, nil
	})
	if err != nil || box == nil || box.TrackID == "" {
		return MatchMeta{}, false, err
	}
	return *box, true, nil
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
	cands, err := searchExactArtists(src, artistName)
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
			if normMatchText(cand.Name) != wantName {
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
			if cand == nil || cand.Album.ID == "" || hitAlbums[cand.Album.ID] {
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
				if hit, _ := matchArtistSets(trArtists, cand.Artists); !hit {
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

func searchBestAlbumMatch(src *plugin.Source, a *model.Album) (*model.Album, int, error) {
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
		res, err := src.Search(q, model.SearchAlbums, 0)
		if err != nil {
			lastErr = err
			continue
		}
		succeeded = true
		if res != nil {
			if cand, tier := matchAlbumScored(a, res.Albums); cand != nil && tier > bestTier {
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

// matchAlbumScored picks the highest-confidence album equivalent across
// platforms using substantive token-set similarity and multi-artist set overlap:
//   - Tier 3: matching album token-set + overlapping artist set
//   - Tier 2: matching album token-set + matching release year
//   - Tier 1: matching album token-set (>= 4 runes) only (marked approximate)
func matchAlbumScored(target *model.Album, candidates []*model.Album) (*model.Album, int) {
	if strings.TrimSpace(target.Name) == "" {
		return nil, 0
	}
	wantArtists := albumArtistRefs(target)

	var best *model.Album
	bestTier := 0
	bestArtistRatio := 0.0
	bestNameSim := 0.0
	bestCountDiff := 1 << 30
	for _, c := range candidates {
		if c == nil || c.ID == "" {
			continue
		}
		nameOK, nameSim, nameRunes := matchAlbumNameSimilarity(target.Name, c.Name)
		if !nameOK {
			continue
		}
		artistHit := len(wantArtists) == 0
		artistRatio := 0.0
		if !artistHit {
			artistHit, artistRatio = matchArtistSets(wantArtists, albumArtistRefs(c))
		}
		yearHit := target.Year > 0 && c.Year > 0 && target.Year == c.Year

		tier := 0
		switch {
		case artistHit:
			tier = 3
		case yearHit:
			tier = 2
		case nameRunes >= 4:
			tier = 1
		default:
			continue
		}
		countDiff := 0
		if target.Count > 0 && c.Count > 0 {
			countDiff = target.Count - c.Count
			if countDiff < 0 {
				countDiff = -countDiff
			}
		}
		better := best == nil ||
			tier > bestTier ||
			(tier == bestTier && artistRatio > bestArtistRatio) ||
			(tier == bestTier && artistRatio == bestArtistRatio && nameSim > bestNameSim) ||
			(tier == bestTier && artistRatio == bestArtistRatio && nameSim == bestNameSim && countDiff < bestCountDiff)
		if better {
			best = c
			bestTier = tier
			bestArtistRatio = artistRatio
			bestNameSim = nameSim
			bestCountDiff = countDiff
		}
	}
	return best, bestTier
}

func (c *Content) matchArtistInSource(src *plugin.Source, a *model.Artist, artistKey string) (MatchMeta, bool, error) {
	path := "aralt2/" + url.PathEscape(artistKey)
	box, err := Get(c.Data, c.key(src.ID(), path), PolicyArtist, func() (*MatchMeta, error) {
		best, err := searchBestArtistMatch(src, a)
		if err != nil {
			return nil, err
		}
		if best == nil {
			return &MatchMeta{}, nil
		}
		return &MatchMeta{
			TrackID: best.ID,
			Title:   best.Name,
		}, nil
	})
	if err != nil || box == nil || box.TrackID == "" {
		return MatchMeta{}, false, err
	}
	return *box, true, nil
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
		if res == nil {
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
	path := "ardesc/" + url.PathEscape(artistKey)
	if excludeID != "" {
		path += "/ex/" + url.PathEscape(excludeID)
	}
	type descBox struct {
		Text string
	}
	box, err := Get(c.Data, c.key(src.ID(), path), PolicyArtist, func() (*descBox, error) {
		cands, err := searchExactArtists(src, a.Name)
		if err != nil {
			return nil, err
		}
		for _, cand := range cands {
			if cand.ID == "" || cand.ID == excludeID {
				continue
			}
			page, err := Get(c.Data, c.key(src.ID(), "artist/"+url.PathEscape(cand.ID)), PolicyArtist,
				func() (*model.ArtistPage, error) { return src.Artist(cand.ID) })
			if err != nil || page == nil || page.Artist == nil {
				continue
			}
			if text := strings.TrimSpace(page.Artist.Description); text != "" {
				return &descBox{Text: text}, nil
			}
		}
		return &descBox{}, nil
	})
	if err != nil || box == nil || box.Text == "" {
		return IntroEntry{}, false
	}
	return IntroEntry{
		Source:     src.ID(),
		SourceName: c.SourceName(src.ID()),
		Text:       box.Text,
	}, true
}
