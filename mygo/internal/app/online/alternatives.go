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

const maxAltDurationDiff = 3 * time.Second

// AutoBestTimeout caps how long ResolveBestTarget waits for other enabled
// plugins to answer before falling back to the already-available results.
var AutoBestTimeout = 2500 * time.Millisecond

// QualityCandidate represents one playable audio quality option from a
// specific source plugin for a track.
type QualityCandidate struct {
	Source  string
	TrackID string
	Option  model.QualityOption
}

// QualityRank maps a quality option to a cross-platform comparable tier rank
// (higher means better quality).
func QualityRank(opt model.QualityOption) int {
	switch strings.ToLower(opt.ID) {
	case "standard":
		return 10
	case "high":
		return 20
	case "lossless":
		return 30
	case "hires":
		return 40
	case "jyeffect":
		return 50
	case "sky":
		return 60
	case "jymaster":
		return 70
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
//  1. Highest quality tier (QualityRank)
//  2. On equal tier, largest file size (Option.Size; falls back to BitRate
//     only when both sizes are unknown)
//  3. On equal tier and size, prefer currentSource (the active platform)
//  4. Deterministic tie-breaker by Source ID, then Option ID.
func SelectBestQuality(candidates []QualityCandidate, currentSource string) (QualityCandidate, bool) {
	var best QualityCandidate
	found := false
	for _, c := range candidates {
		if c.Source == "" || c.TrackID == "" || !model.ValidQualityID(c.Option.ID) || c.Option.Unavailable {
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
	if !hit || cand.Source == "" || cand.TrackID == "" || !model.ValidQualityID(cand.Option.ID) {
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
	if !hit || cand.Source == "" || cand.TrackID == "" || !model.ValidQualityID(cand.Option.ID) {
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
		source  string
		trackID string
		opts    []model.QualityOption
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

	baseCh := make(chan sourceResult, 1)
	go func() {
		opts, _ := c.qualitiesSync(baseSrc, baseID, lang)
		if len(opts) == 0 {
			opts = defaultStaticQualities()
		}
		baseCh <- sourceResult{source: baseSrc, trackID: baseID, opts: opts}
	}()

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
				altCh <- sourceResult{source: alt.Source, trackID: alt.TrackID, opts: opts}
				return
			}
			altCh <- sourceResult{}
		}()
	}

	var results []sourceResult
	results = append(results, <-baseCh)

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
				Source:  r.source,
				TrackID: r.trackID,
				Option:  opt,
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
	if c.runtimeFallback == nil {
		c.runtimeFallback = map[string]QualityCandidate{}
	}
	c.runtimeFallback[key] = best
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
					Source:  r.alt.Source,
					TrackID: r.alt.TrackID,
					Option:  opt,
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

func (c *Content) matchTrackInSource(src *plugin.Source, t *model.Track, trackKey string) (MatchMeta, bool, error) {
	path := "alt2/" + url.PathEscape(trackKey)
	box, err := Get(c.Data, c.key(src.ID(), path), PolicyQualities, func() (*MatchMeta, error) {
		best, sc, err := searchBestMatch(src, t)
		if err != nil {
			return nil, err
		}
		if best == nil {
			return &MatchMeta{}, nil
		}
		return &MatchMeta{
			TrackID:     best.ID,
			Title:       best.Title,
			Artist:      best.ArtistNames(),
			Album:       best.Album.Name,
			Approximate: sc.tier == 1,
		}, nil
	})
	if err != nil || box == nil || box.TrackID == "" {
		return MatchMeta{}, false, err
	}
	c.rememberMatchMeta(src.ID(), trackKey, *box)
	return *box, true, nil
}

func (c *Content) findAlternativeVerified(src *plugin.Source, t *model.Track, trackKey, lang string) (AlternativeSource, bool, error) {
	m, ok, err := c.matchTrackInSource(src, t, trackKey)
	if err != nil || !ok {
		return AlternativeSource{}, false, err
	}
	opts, qErr := c.qualitiesSync(src.ID(), m.TrackID, lang)
	if qErr != nil && c.SourceCan(src.ID(), plugin.OpQualities) {
		// Do not auto-pick unverified VIP/availability options from another source.
		return AlternativeSource{}, false, qErr
	}
	if len(opts) > 0 && !hasPlayableQuality(opts) {
		return AlternativeSource{}, false, nil
	}
	return AlternativeSource{
		Source:       src.ID(),
		SourceName:   c.SourceName(src.ID()),
		TrackID:      m.TrackID,
		Options:      opts,
		MatchSummary: m.Summary(),
		Approximate:  m.Approximate,
	}, true, nil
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
	m, ok, err := c.matchTrackInSource(src, t, trackKey)
	if err != nil || !ok {
		return AlternativeSource{}, false, err
	}
	opts, _ := c.qualitiesSync(src.ID(), m.TrackID, lang)
	if len(opts) > 0 && !hasPlayableQuality(opts) {
		return AlternativeSource{}, false, nil
	}
	return AlternativeSource{
		Source:       src.ID(),
		SourceName:   c.SourceName(src.ID()),
		TrackID:      m.TrackID,
		Options:      opts,
		MatchSummary: m.Summary(),
		Approximate:  m.Approximate,
	}, true, nil
}

func hasPlayableQuality(opts []model.QualityOption) bool {
	for _, o := range opts {
		if !o.Unavailable {
			return true
		}
	}
	return false
}

func searchBestMatch(src *plugin.Source, t *model.Track) (*model.Track, matchScore, error) {
	title := strings.TrimSpace(t.Title)
	if title == "" {
		return nil, matchScore{}, nil
	}
	var artistNames []string
	for _, a := range t.Artists {
		if n := strings.TrimSpace(a.Name); n != "" {
			artistNames = append(artistNames, n)
		}
	}
	album := strings.TrimSpace(t.Album.Name)

	var queries []string
	addQuery := func(q string) {
		q = strings.TrimSpace(q)
		if q != "" && !slices.Contains(queries, q) {
			queries = append(queries, q)
		}
	}
	if len(artistNames) > 0 {
		addQuery(title + " " + strings.Join(artistNames, " "))
	}
	if album != "" {
		addQuery(title + " " + album)
	}
	addQuery(title)

	var lastErr error
	succeeded := false
	var best *model.Track
	bestScore := matchScore{}
	for _, q := range queries {
		res, err := src.Search(q, model.SearchTracks, 0)
		if err != nil {
			lastErr = err
			continue
		}
		succeeded = true
		if res != nil {
			if cand, sc := matchTrackScored(t, res.Tracks); cand != nil {
				if best == nil || sc.betterThan(bestScore) {
					best, bestScore = cand, sc
				}
				// Stop early on a playable Tier-3 (artist) or Tier-2 (album) match.
				if bestScore.tier >= 2 && bestScore.playable {
					return best, bestScore, nil
				}
			}
		}
	}
	if best != nil {
		return best, bestScore, nil
	}
	if !succeeded && lastErr != nil {
		return nil, matchScore{}, lastErr
	}
	return nil, matchScore{}, nil
}

type matchScore struct {
	tier     int // 3: artist overlap, 2: exact album match, 1: exact title + tight duration (<=2s)
	albumHit bool
	playable bool
	diff     time.Duration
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
	return a.diff < b.diff
}

// matchTrack finds the highest-confidence equivalent of target among candidates
// by requiring exact normalized title match and duration alignment, preferring:
//   - Tier 3: overlapping artist (within 3s)
//   - Tier 2: matching normalized album name when artists differ (e.g. doujin/ACG
//     tracks crediting vocalist vs circle, within 3s)
//   - Tier 1: exact normalized title (>=4 runes) with tight duration match (<=2s)
//
// Playable candidates always outrank stale search-unavailable candidates within
// the same tier; final playability is verified via qualities().
func matchTrack(target *model.Track, candidates []*model.Track) *model.Track {
	best, _ := matchTrackScored(target, candidates)
	return best
}

func matchTrackScored(target *model.Track, candidates []*model.Track) (*model.Track, matchScore) {
	wantTitle := normMatchText(target.Title)
	if wantTitle == "" {
		return nil, matchScore{}
	}
	wantArtists := normalizedArtists(target.Artists)
	wantAlbum := normMatchText(target.Album.Name)
	titleRunes := len([]rune(wantTitle))

	var best *model.Track
	var bestScore matchScore
	for _, c := range candidates {
		if c == nil || c.ID == "" {
			continue
		}
		if normMatchText(c.Title) != wantTitle {
			continue
		}
		var diff time.Duration
		bothDur := target.Duration > 0 && c.Duration > 0
		if bothDur {
			diff = target.Duration - c.Duration
			if diff < 0 {
				diff = -diff
			}
			if diff > maxAltDurationDiff {
				continue
			}
		}

		candArtists := normalizedArtists(c.Artists)
		candAlbum := normMatchText(c.Album.Name)
		artistHit := len(wantArtists) == 0 || (len(candArtists) > 0 && artistsOverlap(wantArtists, candArtists))
		albumHit := wantAlbum != "" && candAlbum != "" && wantAlbum == candAlbum

		tier := 0
		switch {
		case artistHit:
			tier = 3
		case albumHit:
			tier = 2
		case bothDur && diff <= 2*time.Second && titleRunes >= 4:
			tier = 1
		default:
			continue
		}
		sc := matchScore{
			tier:     tier,
			albumHit: albumHit,
			playable: !c.Unavailable,
			diff:     diff,
		}
		if best == nil || sc.betterThan(bestScore) {
			best = c
			bestScore = sc
		}
	}
	return best, bestScore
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
		case '/', '、', ',', '，', '&', ';', '；':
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
// matching by folding case/fullwidth characters, dropping parenthesized
// suffixes, and stripping whitespace and punctuation.
func normMatchText(s string) string {
	s = stripBracketed(s)
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		// Fold ASCII fullwidth variants (！..～ -> !..~).
		if r >= 0xFF01 && r <= 0xFF5E {
			r -= 0xFEE0
		} else if r == 0x3000 {
			continue
		}
		r = unicode.ToLower(r)
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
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
	path := "alalt/" + url.PathEscape(albumKey)
	box, err := Get(c.Data, c.key(src.ID(), path), PolicyAlbum, func() (*MatchMeta, error) {
		best, tier, err := searchBestAlbumMatch(src, a)
		if err != nil {
			return nil, err
		}
		if best == nil {
			return &MatchMeta{}, nil
		}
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
			Approximate: tier == 1,
		}, nil
	})
	if err != nil || box == nil || box.TrackID == "" {
		return MatchMeta{}, false, err
	}
	return *box, true, nil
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
		addQuery(name + " " + strings.Join(artistNames, " "))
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

func albumNormalizedArtists(a *model.Album) []string {
	if len(a.Artists) > 0 {
		return normalizedArtists(a.Artists)
	}
	if strings.TrimSpace(a.Artist) != "" {
		return normalizedArtists([]model.ArtistRef{{Name: a.Artist}})
	}
	return nil
}

// matchAlbumScored picks the highest-confidence album equivalent across
// platforms:
//   - Tier 3: exact normalized album name + overlapping artist
//   - Tier 2: exact normalized album name + matching release year
//   - Tier 1: exact normalized album name (>= 4 runes) only (marked approximate)
func matchAlbumScored(target *model.Album, candidates []*model.Album) (*model.Album, int) {
	wantName := normMatchText(target.Name)
	if wantName == "" {
		return nil, 0
	}
	wantArtists := albumNormalizedArtists(target)
	nameRunes := len([]rune(wantName))

	var best *model.Album
	bestTier := 0
	bestCountDiff := 1 << 30
	for _, c := range candidates {
		if c == nil || c.ID == "" {
			continue
		}
		if normMatchText(c.Name) != wantName {
			continue
		}
		candArtists := albumNormalizedArtists(c)
		artistHit := len(wantArtists) == 0 || (len(candArtists) > 0 && artistsOverlap(wantArtists, candArtists))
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
		if best == nil || tier > bestTier || (tier == bestTier && countDiff < bestCountDiff) {
			best = c
			bestTier = tier
			bestCountDiff = countDiff
		}
	}
	return best, bestTier
}

func (c *Content) matchArtistInSource(src *plugin.Source, a *model.Artist, artistKey string) (MatchMeta, bool, error) {
	path := "aralt/" + url.PathEscape(artistKey)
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
	name := strings.TrimSpace(a.Name)
	want := normMatchText(name)
	if want == "" {
		return nil, nil
	}
	res, err := src.Search(name, model.SearchArtists, 0)
	if err != nil || res == nil {
		return nil, err
	}
	for _, cand := range res.Artists {
		if cand == nil || cand.ID == "" {
			continue
		}
		if normMatchText(cand.Name) == want {
			return cand, nil
		}
	}
	return nil, nil
}
