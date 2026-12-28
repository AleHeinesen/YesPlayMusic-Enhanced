package online

import (
	"context"
	"errors"
	"log"
	"net/url"
	"reflect"
	"strconv"
	"strings"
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

func toMatchTrack(t *model.Track) trackmatch.Track {
	if t == nil {
		return trackmatch.Track{}
	}
	return trackmatch.Track{
		ID:            t.ID,
		Title:         t.Title,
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
	c               *Content
	src             *plugin.Source
	ctx             context.Context
	provider, space string
	gen             uint64
	byID            map[string][]*model.Track
	observe         func(*model.Track)
	partial         bool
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
		if !reflect.DeepEqual(toMatchTrack(v), x) {
			continue
		}
		if selected == nil || selected.Cover == "" && v.Cover != "" {
			selected = v
		}
	}
	return selected
}

func (p *sourceRecallProvider) search(query string, kind model.SearchKind, offset int) (*model.SearchResult, error) {
	key := p.space + "query/" + string(kind) + "/" + strconv.Itoa(offset) + "/" + matchDigest(query)
	res, err := sharedMatchRequest(p.ctx, p.c, p.src.ID(), key, func(ctx context.Context) (*model.SearchResult, error) {
		result, err := p.src.SearchContext(ctx, query, kind, offset, p.provider, true)
		if err == nil && result != nil && p.c != nil && ctx.Err() == nil {
			p.c.requests.learn(p.space, result.Tracks)
		}
		return result, err
	})
	if res != nil && res.Partial {
		p.partial = true
	}
	return res, err
}

func (p *sourceRecallProvider) SearchTracks(query string) ([]trackmatch.Track, error) {
	rows, _, err := p.SearchTrackPage(query, 0)
	return rows, err
}
func (p *sourceRecallProvider) SearchTrackPage(query string, offset int) ([]trackmatch.Track, int, error) {
	res, err := p.search(query, model.SearchTracks, offset)
	if err != nil || res == nil {
		return nil, 0, err
	}
	var out []trackmatch.Track
	for _, tr := range res.Tracks {
		if tr == nil || tr.ID == "" || p.provider != "" && !strings.HasPrefix(tr.ID, p.provider+":") {
			continue
		}
		p.remember(tr)
		out = append(out, toMatchTrack(tr))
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
	if !p.src.Can(plugin.OpAlbum) {
		return nil, trackmatch.ErrUnsupported
	}
	res, err := p.search(query, model.SearchAlbums, 0)
	if err != nil || res == nil {
		return nil, err
	}
	out := make([]trackmatch.Album, 0, len(res.Albums))
	for _, al := range res.Albums {
		if al == nil || al.ID == "" || p.provider != "" && !strings.HasPrefix(al.ID, p.provider+":") {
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
	if !p.src.Can(plugin.OpAlbum) {
		return nil, nil
	}
	key := p.space + "body/" + url.PathEscape(albumID)
	if p.c != nil {
		if box, ok := peekMatch[cachedAlbumTracksBox](p.c.Data, key, PolicyAlbum); ok && box.Album.ID == albumID {
			v := &trackmatch.AlbumPage{Album: box.Album}
			for _, tr := range box.Tracks {
				if tr != nil && tr.ID != "" {
					p.remember(tr)
					v.Tracks = append(v.Tracks, toMatchTrack(tr))
				}
			}
			if len(v.Tracks) > 0 {
				return v, nil
			}
		}
	}
	page, err := sharedMatchRequest(p.ctx, p.c, p.src.ID(), key, func(ctx context.Context) (*model.AlbumPage, error) {
		return p.src.AlbumContext(ctx, albumID)
	})
	if err != nil || page == nil {
		return nil, err
	}
	tracks := make([]trackmatch.Track, 0, len(page.Tracks))
	for _, tr := range page.Tracks {
		if tr == nil || tr.ID == "" {
			continue
		}
		p.remember(tr)
		tracks = append(tracks, toMatchTrack(tr))
	}
	var al trackmatch.Album
	if page.Album != nil {
		al = trackmatch.Album{
			ID:      page.Album.ID,
			Name:    page.Album.Name,
			Artists: toMatchArtists(albumArtistRefs(page.Album)),
			Year:    page.Album.Year,
			Count:   page.Album.Count,
		}
	}
	return &trackmatch.AlbumPage{
		Album:  al,
		Tracks: tracks,
	}, nil
}

type cachedAlbumTracksBox struct {
	Album  trackmatch.Album
	Tracks []*model.Track
}

type diskAlbumCache struct{ p *sourceRecallProvider }

func (d diskAlbumCache) GetAlbum(key string) (trackmatch.CachedAlbum, bool) {
	p := d.p
	id, ok := peekMatch[string](p.c.Data, p.space+"index/"+matchDigest(key), PolicyAlbum)
	if !ok || *id == "" {
		return trackmatch.CachedAlbum{}, false
	}
	box, ok := peekMatch[cachedAlbumTracksBox](p.c.Data, p.space+"body/"+url.PathEscape(*id), PolicyAlbum)
	if !ok || box.Album.ID != *id {
		return trackmatch.CachedAlbum{}, false
	}
	v := trackmatch.CachedAlbum{Album: box.Album, AlbumID: *id}
	for _, tr := range box.Tracks {
		if tr != nil && tr.ID != "" {
			p.remember(tr)
			v.Tracks = append(v.Tracks, toMatchTrack(tr))
		}
	}
	return v, len(v.Tracks) > 0
}
func (d diskAlbumCache) PutAlbum(key string, val trackmatch.CachedAlbum) {
	p := d.p
	if p.partial || p.ctx.Err() != nil || val.AlbumID == "" || len(val.Tracks) == 0 {
		return
	}
	box := cachedAlbumTracksBox{Album: val.Album}
	for _, x := range val.Tracks {
		if tr := p.original(x); tr != nil {
			box.Tracks = append(box.Tracks, tr)
		}
	}
	if len(box.Tracks) != len(val.Tracks) {
		return
	}
	matchStore(p.c.Data, p.space+"body/"+url.PathEscape(val.AlbumID), PolicyAlbum, &box, p.gen)
	matchStore(p.c.Data, p.space+"index/"+matchDigest(key), PolicyAlbum, val.AlbumID, p.gen)
}

func (c *Content) searchTrackMatches(src *plugin.Source, t *model.Track, limit int) ([]rankedCandidate, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return c.recall(ctx, src, t, "", trackmatch.RecallOptions{Limit: limit})
}

func (c *Content) recall(ctx context.Context, src *plugin.Source, t *model.Track, provider string, opts trackmatch.RecallOptions) ([]rankedCandidate, error) {
	return c.recallObserved(ctx, src, t, provider, opts, nil)
}

func (c *Content) recallObserved(ctx context.Context, src *plugin.Source, t *model.Track, provider string, opts trackmatch.RecallOptions, observe func(*model.Track)) ([]rankedCandidate, error) {
	queryCtx := ctx
	if deadline, ok := ctx.Deadline(); ok && opts.Verify != nil && !opts.Catalog {
		opts.Reserve = min(300*time.Millisecond, max(0, time.Until(deadline)/8))
		var cancel context.CancelFunc
		queryCtx, cancel = context.WithDeadline(ctx, deadline.Add(-opts.Reserve))
		defer cancel()
	}
	prov := &sourceRecallProvider{c: c, src: src, ctx: queryCtx, provider: provider, observe: observe}
	if c != nil {
		prov.space = c.key(src.ID(), "match3/"+url.PathEscape(provider)+"/")
		prov.gen = matchGeneration(c.Data)
		opts.Frequency = c.requests.frequency(prov.space)
		if c.Data != nil {
			opts.AlbumCache = diskAlbumCache{prov}
		}
	}
	opts.Context = ctx
	prior := opts.Observe
	opts.Observe = func(stats trackmatch.RecallStats) {
		if prior != nil {
			prior(stats)
		}
		if stats.Elapsed >= time.Second || stats.BudgetExhausted || ctx.Err() != nil || stats.Failures > 0 || prov.partial {
			log.Printf("match: source=%s calls=%d candidates=%d checked=%d cached=%t exhausted=%t path=%s elapsed=%s canceled=%t failures=%d unsupported=%d limited=%t partial=%t", src.ID(), stats.Calls, stats.Candidates, stats.Verified, stats.Cached, stats.BudgetExhausted, stats.Path, stats.Elapsed.Round(time.Millisecond), ctx.Err() != nil, stats.Failures, stats.Unsupported, stats.RateLimited, prov.partial)
		}
	}
	cands, err := trackMatcher.RecallWithOptions(prov, toMatchTrack(t), opts)
	if err != nil {
		return nil, err
	}
	if prov.partial && len(cands) == 0 {
		return nil, errors.New("incomplete provider search")
	}
	var out []rankedCandidate
	for _, rc := range cands {
		if tr := prov.original(rc.Track); tr != nil {
			out = append(out, rankedCandidate{track: tr, score: fromMatchScore(rc.Score)})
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
		if c == nil || c.ID == "" {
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
