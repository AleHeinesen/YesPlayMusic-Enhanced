package online

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	trackmatch "github.com/AleHeinesen/music-track-match/reference/go"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

// trackMatcher is the shared cross-platform track matching engine imported from
// github.com/AleHeinesen/music-track-match/reference/go. All normalization,
// CJK/kana folding, version qualifier rules, plagiarism-style core-block
// scoring, and bounded retrieval logic live solely in that package.
var trackMatcher = trackmatch.Default()

type rankedCandidate struct {
	track *model.Track
	score matchScore
	proof *playlistReleaseProof
}

type matchScore struct {
	evidence    trackmatch.Score
	tier        int // 3: artist set overlap, 2: album token-set match, 1: title match + tight duration (<=2s)
	albumHit    bool
	playable    bool
	artistRatio float64
	albumSim    float64
	titleSim    float64
	diff        time.Duration
}

func fromMatchScore(sc trackmatch.Score) matchScore {
	return matchScore{evidence: sc,
		tier:        sc.Tier,
		albumHit:    sc.AlbumHit,
		playable:    sc.Playable,
		artistRatio: sc.ArtistRatio,
		albumSim:    sc.AlbumSim,
		titleSim:    sc.TitleSim,
		diff:        sc.Diff,
	}
}

func toMatchArtists(artists []model.ArtistRef) []string {
	if len(artists) == 0 {
		return nil
	}
	out := make([]string, 0, len(artists))
	for _, a := range artists {
		if a.Name != "" {
			out = append(out, a.Name)
		}
	}
	return out
}

// A cloud placeholder stores the original catalog's album and artist IDs.
func catalogOriginal(t *model.Track) *model.Track {
	if fb := t.Fallback; fb != nil && fb.Source != "" && fb.ID != "" {
		v := *t
		v.Source, v.ID, v.Fallback = fb.Source, fb.ID, nil
		return &v
	}
	return t
}

func toMatchTrack(t *model.Track) trackmatch.Track {
	if t == nil {
		return trackmatch.Track{}
	}
	return trackmatch.Track{
		ID:            t.ID,
		Title:         expandLanguageVersion(t.Title),
		Artists:       toMatchArtists(t.Artists),
		Album:         t.Album.Name,
		DurationMs:    int(t.Duration / time.Millisecond),
		TrackNo:       t.Number,
		AlbumID:       t.Album.ID,
		AlbumArtist:   t.AlbumArtist,
		Disc:          t.Disc,
		ISRC:          t.ISRC,
		ContentRating: string(t.ContentRating),
		Aliases:       t.Aliases,
		Year:          t.Year,
		Unavailable:   t.Unavailable,
	}
}

// sourceRecallProvider adapts a plugin.Source to trackmatch.Provider while
// retaining full *model.Track objects (including Cover and Album.ID) so
// MatchMeta preserves rich display metadata after trackmatch finishes ranking.
type sourceRecallProvider struct {
	c                        *Content
	src                      *plugin.Source
	ctx                      context.Context
	provider, space          string
	gen                      uint64
	sample                   []*model.Track
	pages                    map[string]*model.SearchResult
	reused                   int
	byID                     map[string][]*model.Track
	observe                  func(*model.Track)
	partial, failed          bool
	missingPages, weakAlbums map[string]bool
	target                   *model.Track
	link                     *releaseLink
	warm, origin             *model.AlbumPage
	verified                 *model.Track
	edition                  *editionMatch
	checked, uncertain       bool
	competing                bool
	catalog                  bool
	remaining                int
	exhausted, limited       bool
	limitErr                 error
	triedTitle, triedEdition bool
}

func (p *sourceRecallProvider) remember(t *model.Track) {
	if t == nil || t.ID == "" {
		return
	}
	if p.byID == nil {
		p.byID = map[string][]*model.Track{}
	}
	p.byID[t.ID] = append(p.byID[t.ID], t)
	if p.observe != nil {
		p.observe(t)
	}
}

func (p *sourceRecallProvider) original(x trackmatch.Track) *model.Track {
	var selected *model.Track
	for _, v := range p.byID[x.ID] {
		if !reflect.DeepEqual(p.rankingTrack(v), x) {
			continue
		}
		if selected == nil || selected.Cover == "" && v.Cover != "" {
			selected = v
		}
	}
	return selected
}

func (p *sourceRecallProvider) noteLimit(err error) {
	if errors.Is(err, trackmatch.ErrRateLimited) {
		p.limited = true
		p.limitErr = err
	}
}

// A budget stop cannot establish an empty match. Briefly retain just the
// completed search pages so another view can rerank them or ask for more.
// Playback rights, playlist checks and failed requests never use this cache.
var matchPagePolicy = Policy{Fresh: 15 * time.Second, MaxAge: 15 * time.Second, Memory: true}

func (p *sourceRecallProvider) search(query string, kind model.SearchKind, offset int) (*model.SearchResult, error) {
	if !p.permitCall() {
		return nil, nil
	}
	page := string(kind) + "/" + strconv.Itoa(offset) + "/" + matchDigest(query)
	if cached := p.pages[page]; cached != nil {
		p.reused++
		return cached, nil
	}
	res, err := sharedProviderRequest(p.ctx, p.c, p.src.ID(), p.provider, p.space+"query/"+page, func(ctx context.Context) (*model.SearchResult, error) {
		return p.src.SearchContext(ctx, query, kind, offset, p.provider, true)
	})
	if err == nil && res != nil && !res.Partial && p.c != nil {
		if p.pages != nil {
			p.pages[page] = res
		}
		p.sample = append(p.sample, res.Tracks[:min(len(res.Tracks), 2048-len(p.sample))]...)
	}
	if err != nil {
		p.failed = true
	}
	p.noteLimit(err)
	if res != nil && res.Partial {
		p.partial = true
	}
	return res, err
}

func (p *sourceRecallProvider) SearchTracks(query string) ([]trackmatch.Track, error) {
	rows, _, err := p.SearchTrackPage(query, 0)
	return rows, err
}

// A sibling release can reveal an expanded title even when its duration
// rules it out. Use that title only as a query, never as identity evidence.
func (p *sourceRecallProvider) extendedTitle(rows []*model.Track) string {
	t := p.target
	if p.triedTitle || p.observe != nil || p.partial || p.remaining < 1 || t == nil || len(t.Artists) == 0 || t.Duration <= 0 {
		return ""
	}
	// Older queues may have retained a display album name without a native
	// ID. Permit a title lookup for edits and verify the release separately.
	if t.Album.ID != "" || t.Album.Name != "" && !p.catalog {
		return ""
	}
	p.triedTitle = true
	core := normMatchText(t.Title)
	if len([]rune(core)) < 6 {
		return ""
	}
	var hint string
	for _, row := range rows {
		if row == nil || !p.accepts(row.ID) || row.Duration <= 0 || len(row.Title) > 250 {
			continue
		}
		delta := row.Duration - t.Duration
		if delta < 0 {
			delta = -delta
		}
		if delta > 15*time.Second || delta <= 2*time.Second {
			continue
		}
		parts := releaseQueries(row.Title)
		if len(parts) != 2 || normMatchText(parts[1]) != core {
			continue
		}
		for _, a := range t.Artists {
			for _, b := range row.Artists {
				if a.Name != "" && strings.EqualFold(strings.TrimSpace(a.Name), strings.TrimSpace(b.Name)) {
					hint = parts[0]
				}
			}
		}
		if hint != "" {
			break
		}
	}
	return hint
}

func (p *sourceRecallProvider) editionRows(hit *editionMatch) []trackmatch.Track {
	p.edition = hit
	if p.catalog && hit.proof != nil {
		p.verified = hit.track
	}
	return p.matchingRows([]*model.Track{hit.track})
}

func (p *sourceRecallProvider) releaseRows(page *model.AlbumPage) []trackmatch.Track {
	if hit := p.translatedScore(page); hit != nil {
		return p.editionRows(hit)
	}
	p.verified = p.verifyPlaylistRelease(page)
	return p.matchingRows(page.Tracks)
}

func (p *sourceRecallProvider) SearchTrackPage(query string, offset int) ([]trackmatch.Track, int, error) {
	if p.edition != nil {
		return nil, 0, nil
	}
	if offset == 0 && !p.triedEdition {
		p.triedEdition = true
		if hit := p.resolveEdition(); hit != nil {
			return p.editionRows(hit), 0, nil
		}
	}
	if page := p.warm; page != nil {
		p.warm = nil
		if rows := p.releaseRows(page); len(trackMatcher.RankCandidates(toMatchTrack(p.target), rows, 1)) > 0 {
			return rows, 0, nil
		}
	}
	// Keep the catalog spelling for retrieval. Only the scorer needs
	// expanded language tags to distinguish different recordings.
	if p.target != nil {
		title := strings.TrimSpace(p.target.Title)
		if expanded := expandLanguageVersion(title); expanded != title && strings.HasPrefix(query, expanded) {
			query = title + strings.TrimPrefix(query, expanded)
		}
	}
	res, err := p.search(query, model.SearchTracks, offset)
	if err != nil || res == nil {
		return nil, 0, err
	}
	if page := p.resolveRelease(res.Tracks); page != nil {
		return p.releaseRows(page), 0, nil
	}
	out := p.matchingRows(res.Tracks)
	// If the credited performer narrows the search too far, try just the
	// title while there is still room to inspect both album pages. Only a
	// corroborated release can promote a recording with conflicting credits.
	if offset == 0 && !p.checked && !p.triedTitle && p.observe == nil && !p.partial && p.remaining >= 3 && p.target.Album.ID != "" && p.src.Can(plugin.OpAlbum) {
		p.triedTitle = true
		title := strings.TrimSpace(releaseTitle(p.target.Title))
		if len([]rune(normMatchText(title))) >= 4 && !strings.EqualFold(title, query) && len(trackMatcher.RankCandidates(toMatchTrack(p.target), out, 1)) == 0 {
			extra, err := p.search(title, model.SearchTracks, 0)
			if errors.Is(err, trackmatch.ErrRateLimited) {
				return nil, 0, err
			}
			if err == nil && extra != nil {
				if page := p.resolveRelease(extra.Tracks); page != nil {
					return p.releaseRows(page), 0, nil
				}
				out = append(out, p.matchingRows(extra.Tracks)...)
			}
		}
	}
	if offset == 0 {
		if hint := p.extendedTitle(res.Tracks); hint != "" && !strings.EqualFold(hint, query) {
			best := trackMatcher.RankCandidates(toMatchTrack(p.target), out, 1)
			if len(best) == 0 || !best[0].Score.Confident {
				extra, err := p.search(hint, model.SearchTracks, 0)
				if errors.Is(err, trackmatch.ErrRateLimited) {
					return nil, 0, err
				}
				if err == nil && extra != nil {
					out = append(out, p.matchingRows(extra.Tracks)...)
				}
			}
		}
	}
	next := 0
	if res.More && len(res.Tracks) > 0 {
		next = res.NextOffset
		if next <= offset {
			next = offset + len(res.Tracks)
		}
	}
	return out, next, nil
}

func (p *sourceRecallProvider) SearchAlbums(query string) ([]trackmatch.Album, error) {
	if p.edition != nil || p.link != nil || !p.src.Can(plugin.OpAlbum) {
		return nil, trackmatch.ErrUnsupported
	}
	res, err := p.search(query, model.SearchAlbums, 0)
	if err != nil || res == nil {
		return nil, err
	}
	out := make([]trackmatch.Album, 0, len(res.Albums))
	for _, al := range res.Albums {
		if al == nil || !p.acceptsAlbum(al.ID) {
			continue
		}
		out = append(out, trackmatch.Album{
			ID:      al.ID,
			Name:    al.Name,
			Artists: toMatchArtists(albumArtistRefs(al)),
			Year:    al.Year,
			Count:   al.Count,
		})
	}
	return out, nil
}

func (p *sourceRecallProvider) GetAlbum(albumID string) (*trackmatch.AlbumPage, error) {
	if p.edition != nil || !p.src.Can(plugin.OpAlbum) || !p.acceptsAlbum(albumID) || p.missingPages[albumID] || p.link != nil && p.link.AlbumID != albumID {
		return nil, nil
	}
	page := p.cachedPage(p.src.ID(), albumID)
	if page == nil {
		var err error
		page, err = p.fetchPage(p.src, albumID)
		if err != nil || page == nil {
			return nil, err
		}
	}
	return &trackmatch.AlbumPage{Album: matchAlbumFields(page.Album), Tracks: p.matchingRows(page.Tracks)}, nil
}

func matchAlbumFields(a *model.Album) trackmatch.Album {
	return trackmatch.Album{ID: a.ID, Name: a.Name, Artists: toMatchArtists(albumArtistRefs(a)), Year: a.Year, Count: a.Count}
}

// The library's name-based album index is only a hint for inputs without
// an origin album ID. It must never override an independently verified link.
type diskAlbumCache struct{ p *sourceRecallProvider }

func (d diskAlbumCache) GetAlbum(key string) (trackmatch.CachedAlbum, bool) {
	p := d.p
	id, ok := peekMatch[string](p.c.Data, p.space+"index/"+matchDigest(key), identityPolicy)
	if !ok || !p.accepts(*id) {
		return trackmatch.CachedAlbum{}, false
	}
	page := p.cachedPage(p.src.ID(), *id)
	if page == nil || yearsApart(p.target.Year, page.Album.Year) {
		return trackmatch.CachedAlbum{}, false
	}
	return trackmatch.CachedAlbum{Album: matchAlbumFields(page.Album), AlbumID: *id, Tracks: p.matchingRows(page.Tracks)}, true
}
func (d diskAlbumCache) PutAlbum(key string, val trackmatch.CachedAlbum) {
	p := d.p
	if p.partial || p.failed || p.exhausted || p.limited || p.uncertain || p.ctx.Err() != nil || !p.accepts(val.AlbumID) || yearsApart(p.target.Year, val.Album.Year) {
		return
	}
	matchStore(p.c.Data, p.space+"index/"+matchDigest(key), identityPolicy, val.AlbumID, p.gen)
}

func (c *Content) searchTrackMatches(src *plugin.Source, t *model.Track, limit int) ([]rankedCandidate, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return c.recall(ctx, src, t, "", trackmatch.RecallOptions{Limit: limit})
}

func (c *Content) recall(ctx context.Context, src *plugin.Source, t *model.Track, provider string, opts trackmatch.RecallOptions) ([]rankedCandidate, error) {
	if provider != "" || opts.Catalog {
		return c.recallObserved(ctx, src, t, provider, opts, nil)
	}
	return c.recallPlayback(ctx, src, t, opts, nil)
}

func interleavedSearch(src *plugin.Source) bool {
	return src.ID() == "multisource" && src.Setting("searchMode") == "alternate"
}

// Interleaved providers have independent release IDs and native pagination.
// Competing editions must be resolved within each catalog before comparing
// playable qualities. The caller's deadline bounds both searches.
func (c *Content) recallPlayback(ctx context.Context, src *plugin.Source, t *model.Track, opts trackmatch.RecallOptions, options map[string][]model.QualityOption) ([]rankedCandidate, error) {
	if !interleavedSearch(src) {
		return c.recallObserved(ctx, src, t, "", opts, nil)
	}
	type result struct {
		rows  []rankedCandidate
		stats trackmatch.RecallStats
		err   error
	}
	var results [2]result
	var wg sync.WaitGroup
	for i, provider := range []string{"netease", "qq"} {
		wg.Go(func() {
			r := &results[i]
			sub := opts
			sub.Observe = func(s trackmatch.RecallStats) { r.stats = s }
			r.rows, r.err = c.recallObserved(ctx, src, t, provider, sub, nil)
		})
	}
	wg.Wait()
	best, other := results[0], results[1]
	if len(best.rows) == 0 && len(other.rows) == 0 {
		if opts.Observe != nil {
			// An incomplete catalog cannot establish an empty result for both.
			opts.Observe(trackmatch.RecallStats{})
		}
		return nil, errors.Join(best.err, other.err)
	}
	if len(best.rows) == 0 {
		best = other
	} else if len(other.rows) > 0 {
		a, b := best.rows[0], other.rows[0]
		prefer := b.score.evidence.BetterThan(a.score.evidence)
		if options != nil && a.score.evidence.Confident && b.score.evidence.Confident {
			var all []QualityCandidate
			for _, tr := range []*model.Track{a.track, b.track} {
				for _, opt := range options[tr.ID] {
					all = append(all, QualityCandidate{Source: src.ID(), TrackID: tr.ID, Option: opt})
				}
			}
			if pick, ok := SelectBestQuality(all, src.ID()); ok {
				prefer = pick.TrackID == b.track.ID
			}
		}
		if prefer {
			best = other
		}
	}
	if opts.Observe != nil {
		opts.Observe(best.stats)
	}
	return best.rows, best.err
}

func (c *Content) recallObserved(ctx context.Context, src *plugin.Source, t *model.Track, provider string, opts trackmatch.RecallOptions, observe func(*model.Track)) ([]rankedCandidate, error) {
	// Match against the owner of the album and artist IDs. Keep the queue
	// identity intact for playback preferences and playlist operations.
	t = catalogOriginal(t)
	queryCtx := ctx
	if deadline, ok := ctx.Deadline(); ok && opts.Verify != nil && !opts.Catalog {
		opts.Reserve = min(300*time.Millisecond, max(0, time.Until(deadline)/8))
		var cancel context.CancelFunc
		queryCtx, cancel = context.WithDeadline(ctx, deadline.Add(-opts.Reserve))
		defer cancel()
	}
	limit := opts.MaxCalls
	if limit <= 0 {
		limit = trackMatcher.Tables.Config.Recall.MaxProviderCalls
	}
	prov := &sourceRecallProvider{catalog: opts.Catalog, target: t, remaining: limit, c: c, src: src, ctx: queryCtx, provider: provider, observe: observe}
	var savePages string
	if c != nil {
		prov.space = c.matchSpace(src.ID(), t.Source, provider)
		prov.gen = matchGeneration(c.Data)
		opts.Frequency = c.frequency(prov.space)
		if c.Data != nil {
			if !opts.Catalog && observe == nil {
				key := prov.space + "pages/" + inputKey(t)
				if pages, ok := peekMatch[map[string]*model.SearchResult](c.Data, key, matchPagePolicy); ok {
					prov.pages = *pages
				} else {
					savePages = key
					prov.pages = make(map[string]*model.SearchResult)
				}
			}
			if observe == nil {
				prov.warm = prov.cachedRelease()
				if prov.warm == nil && prov.catalog && provider != "" {
					// A single-provider playback uses the default space.
					// Keep the explicit provider filter on both page and row.
					scope := prov.space
					prov.space = c.matchSpace(src.ID(), t.Source, "")
					prov.warm = prov.cachedRelease()
					prov.space = scope
				}
			}
			prov.checked = prov.warm != nil
			if t.Album.ID == "" {
				opts.AlbumCache = diskAlbumCache{prov}
			}
		}
	}
	var manual []trackmatch.Candidate
	if verify := opts.Verify; verify != nil {
		opts.Verify = func(v trackmatch.Candidate) (bool, error) {
			v = prov.review(v)
			if !v.Score.Confident {
				if opts.ReturnAlternatives {
					manual = append(manual, v)
				}
				return false, nil
			}
			if prov.verified != nil && prov.original(v.Track) == prov.verified {
				return true, nil
			}
			ok, err := verify(v)
			prov.noteLimit(err)
			return ok, err
		}
	}
	opts.Context = ctx
	prior := opts.Observe
	opts.Observe = func(stats trackmatch.RecallStats) {
		if len(prov.missingPages) > 0 && prov.link == nil {
			prov.failed = true
		}
		stats.Calls = limit - prov.remaining
		stats.Cached = stats.Cached || prov.link != nil && stats.Calls == 0
		stats.BudgetExhausted = stats.BudgetExhausted || prov.exhausted
		stats.RateLimited = stats.RateLimited || prov.limited
		if savePages != "" && len(prov.pages) > 0 && stats.BudgetExhausted && stats.Failures == 0 && !prov.partial && !prov.failed && !stats.RateLimited && queryCtx.Err() == nil {
			if raw, err := json.Marshal(prov.pages); err == nil && len(raw) <= 512<<10 {
				c.Data.store(savePages, matchPagePolicy, raw, prov.gen)
			}
		}
		if prior != nil {
			report := stats
			// RecallStats has no separate incomplete-result flag.
			if prov.partial || prov.failed && report.Failures == 0 {
				report.Failures++
			}
			prior(report)
		}
		if stats.Elapsed >= time.Second || stats.BudgetExhausted || ctx.Err() != nil || stats.Failures > 0 || prov.partial {
			log.Printf("match: source=%s calls=%d reused=%d candidates=%d checked=%d cached=%t exhausted=%t path=%s elapsed=%s canceled=%t failures=%d unsupported=%d limited=%t partial=%t", src.ID(), stats.Calls, prov.reused, stats.Candidates, stats.Verified, stats.Cached, stats.BudgetExhausted, stats.Path, stats.Elapsed.Round(time.Millisecond), ctx.Err() != nil, stats.Failures, stats.Unsupported, stats.RateLimited, prov.partial)
		}
	}
	cands, err := trackMatcher.RecallWithOptions(prov, toMatchTrack(t), opts)
	// Release inspection may be nested inside a successful song search.
	// Preserve the actual cause even if recall reports an empty result.
	if prov.limitErr != nil && (opts.Catalog || len(cands) == 0 || !cands[0].Score.Confident) {
		return nil, prov.limitErr
	}
	if err != nil {
		return nil, err
	}
	if c != nil && !prov.partial && !prov.limited && queryCtx.Err() == nil {
		c.learn(prov.space, prov.sample, prov.gen)
	}
	if len(manual) > 0 && (len(cands) == 0 || !cands[0].Score.Confident) {
		// The library omits reviewed candidates from its fallback list.
		// Keep them in contention with the unverified search suggestions.
		manual = append(manual, cands...)
		// Verification visits candidates in discovery order. A later
		// album search may have supplied a much stronger suggestion.
		slices.SortStableFunc(manual, func(a, b trackmatch.Candidate) int {
			if a.Score.BetterThan(b.Score) {
				return -1
			}
			if b.Score.BetterThan(a.Score) {
				return 1
			}
			return 0
		})
		cands = manual[:0]
		seen := map[string]bool{}
		for _, v := range manual {
			if !seen[v.Track.ID] {
				seen[v.Track.ID] = true
				cands = append(cands, v)
				if opts.Limit > 0 && len(cands) == opts.Limit {
					break
				}
			}
		}
	}
	if prov.partial && len(cands) == 0 {
		return nil, errors.New("incomplete provider search")
	}
	var out []rankedCandidate
	for _, rc := range cands {
		if prov.link != nil && !prov.allows(rc) {
			continue
		}
		rc = prov.review(rc)
		if tr := prov.original(rc.Track); tr != nil {
			row := rankedCandidate{track: tr, score: fromMatchScore(rc.Score)}
			if tr == prov.verified && rc.Score.Confident && !rc.Score.Ambiguous {
				if prov.edition != nil {
					row.proof = prov.edition.proof
				} else {
					row.proof = &playlistReleaseProof{Origin: prov.link.OriginDigest, Destination: prov.link.TargetDigest}
				}
			}
			out = append(out, row)
		}
	}
	return out, nil
}

func matchTrack(target *model.Track, candidates []*model.Track) *model.Track {
	best, _ := matchTrackScored(target, candidates)
	return best
}

func matchTrackScored(target *model.Track, candidates []*model.Track) (*model.Track, matchScore) {
	ranked := rankTrackCandidates(target, candidates, 1)
	if len(ranked) == 0 {
		return nil, matchScore{}
	}
	return ranked[0].track, ranked[0].score
}

func rankTrackCandidates(target *model.Track, candidates []*model.Track, limit int) []rankedCandidate {
	if target == nil {
		return nil
	}
	prov := &sourceRecallProvider{}
	tmCands := make([]trackmatch.Track, 0, len(candidates))
	for _, c := range candidates {
		if c == nil || c.ID == "" || variantConflict(target.Title, c.Title) {
			continue
		}
		prov.remember(c)
		tmCands = append(tmCands, toMatchTrack(c))
	}
	ranked := trackMatcher.RankCandidates(toMatchTrack(target), tmCands, limit)
	out := make([]rankedCandidate, 0, len(ranked))
	for _, rc := range ranked {
		if orig := prov.original(rc.Track); orig != nil {
			out = append(out, rankedCandidate{
				track: orig,
				score: fromMatchScore(rc.Score),
			})
		}
	}
	return out
}

func matchTitleSimilarity(targetTitle string, targetArtists []model.ArtistRef, candTitle string, candArtists []model.ArtistRef) (bool, float64, int) {
	return trackMatcher.MatchTitleSimilarity(targetTitle, toMatchArtists(targetArtists), candTitle, toMatchArtists(candArtists))
}

func matchAlbumNameSimilarity(targetName, candName string) (bool, float64, int) {
	return trackMatcher.MatchAlbumNameSimilarity(targetName, candName)
}

func matchAlbumScored(target *model.Album, candidates []*model.Album) (*model.Album, int) {
	if target == nil {
		return nil, 0
	}
	var originals []*model.Album
	tmCands := make([]trackmatch.Album, 0, len(candidates))
	for _, c := range candidates {
		if c == nil || c.ID == "" {
			continue
		}
		originals = append(originals, c)
		tmCands = append(tmCands, trackmatch.Album{
			ID:      c.ID,
			Name:    c.Name,
			Artists: toMatchArtists(albumArtistRefs(c)),
			Year:    c.Year,
			Count:   c.Count,
		})
	}
	best, tier, _ := trackMatcher.MatchAlbumScored(trackmatch.Album{
		ID:      target.ID,
		Name:    target.Name,
		Artists: toMatchArtists(albumArtistRefs(target)),
		Year:    target.Year,
		Count:   target.Count,
	}, tmCands)
	if best == nil {
		return nil, 0
	}
	for i, v := range tmCands {
		if reflect.DeepEqual(*best, v) {
			return originals[i], tier
		}
	}
	return nil, 0
}

func matchArtistSets(a, b []model.ArtistRef) (bool, float64) {
	return trackMatcher.MatchArtistSets(toMatchArtists(a), toMatchArtists(b))
}

func matchSingleArtistName(targetName, candName string) bool {
	return trackMatcher.MatchSingleArtistName(targetName, candName)
}

func stripArtistPrefix(title string, artists []model.ArtistRef) string {
	return model.CleanTrackTitle(title, artists)
}

func normMatchText(s string) string {
	return trackMatcher.NormMatchText(s)
}
