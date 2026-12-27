package online

import (
	"encoding/json"
	"net/url"
	"time"

	trackmatch "github.com/AleHeinesen/music-track-match/reference/go"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

// trackMatcher is the shared cross-platform track matching engine imported from
// github.com/AleHeinesen/music-track-match/reference/go. All normalization,
// CJK/kana folding, version qualifier rules, plagiarism-style core-block
// scoring, and 3-stage recall logic live solely in that package.
var trackMatcher = trackmatch.Default()

type rankedCandidate struct {
	track *model.Track
	score matchScore
}

type matchScore struct {
	tier        int // 3: artist set overlap, 2: album token-set match, 1: title match + tight duration (<=2s)
	albumHit    bool
	playable    bool
	artistRatio float64
	albumSim    float64
	titleSim    float64
	diff        time.Duration
}

func fromMatchScore(sc trackmatch.Score) matchScore {
	return matchScore{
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
		ID:          t.ID,
		Title:       t.Title,
		Artists:     toMatchArtists(t.Artists),
		Album:       t.Album.Name,
		DurationMs:  int(t.Duration / time.Millisecond),
		TrackNo:     t.Number,
		Year:        t.Year,
		Unavailable: t.Unavailable,
	}
}

// sourceRecallProvider adapts a plugin.Source to trackmatch.Provider while
// retaining full *model.Track objects (including Cover and Album.ID) so
// MatchMeta preserves rich display metadata after trackmatch finishes ranking.
type sourceRecallProvider struct {
	src  *plugin.Source
	byID map[string]*model.Track
}

func (p *sourceRecallProvider) remember(t *model.Track) {
	if t == nil || t.ID == "" {
		return
	}
	if p.byID == nil {
		p.byID = map[string]*model.Track{}
	}
	if prev := p.byID[t.ID]; prev == nil || (prev.Cover == "" && t.Cover != "") {
		p.byID[t.ID] = t
	}
}

func (p *sourceRecallProvider) SearchTracks(query string) ([]trackmatch.Track, error) {
	res, err := p.src.Search(query, model.SearchTracks, 0)
	if err != nil || res == nil {
		return nil, err
	}
	out := make([]trackmatch.Track, 0, len(res.Tracks))
	for _, tr := range res.Tracks {
		if tr == nil || tr.ID == "" {
			continue
		}
		p.remember(tr)
		out = append(out, toMatchTrack(tr))
	}
	return out, nil
}

func (p *sourceRecallProvider) SearchAlbums(query string) ([]trackmatch.Album, error) {
	if !p.src.Can(plugin.OpAlbum) {
		return nil, nil
	}
	res, err := p.src.Search(query, model.SearchAlbums, 0)
	if err != nil || res == nil {
		return nil, err
	}
	out := make([]trackmatch.Album, 0, len(res.Albums))
	for _, al := range res.Albums {
		if al == nil || al.ID == "" {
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
	page, err := p.src.Album(albumID)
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
	AlbumID  string
	AlbumSim float64
	Tier     int
	Tracks   []*model.Track
}

// diskAlbumCache plugs Content.Data (PolicyAlbum) into trackmatch's Stage-2
// album tracklist cache so tracks from the same album share one lookup.
type diskAlbumCache struct {
	c     *Content
	srcID string
	prov  *sourceRecallProvider
}

func (d *diskAlbumCache) GetAlbum(key string) (trackmatch.CachedAlbum, bool) {
	if d == nil || d.c == nil || d.c.Data == nil {
		return trackmatch.CachedAlbum{}, false
	}
	raw, _, ok := d.c.Data.Peek(d.c.key(d.srcID, "altracks2/"+url.PathEscape(key)), PolicyAlbum)
	if !ok {
		return trackmatch.CachedAlbum{}, false
	}
	var box cachedAlbumTracksBox
	if err := json.Unmarshal(raw, &box); err != nil {
		return trackmatch.CachedAlbum{}, false
	}
	tracks := make([]trackmatch.Track, 0, len(box.Tracks))
	for _, tr := range box.Tracks {
		if tr == nil || tr.ID == "" {
			continue
		}
		d.prov.remember(tr)
		tracks = append(tracks, toMatchTrack(tr))
	}
	return trackmatch.CachedAlbum{
		AlbumID:  box.AlbumID,
		AlbumSim: box.AlbumSim,
		Tier:     box.Tier,
		Tracks:   tracks,
	}, true
}

func (d *diskAlbumCache) PutAlbum(key string, val trackmatch.CachedAlbum) {
	if d == nil || d.c == nil || d.c.Data == nil {
		return
	}
	tracks := make([]*model.Track, 0, len(val.Tracks))
	for _, tr := range val.Tracks {
		if orig := d.prov.byID[tr.ID]; orig != nil {
			tracks = append(tracks, orig)
		}
	}
	d.c.Data.Put(d.c.key(d.srcID, "altracks2/"+url.PathEscape(key)), PolicyAlbum, &cachedAlbumTracksBox{
		AlbumID:  val.AlbumID,
		AlbumSim: val.AlbumSim,
		Tier:     val.Tier,
		Tracks:   tracks,
	})
}

func (c *Content) searchTrackMatches(src *plugin.Source, t *model.Track, limit int) ([]rankedCandidate, error) {
	prov := &sourceRecallProvider{src: src}
	var cache trackmatch.AlbumCache
	if c != nil && c.Data != nil {
		cache = &diskAlbumCache{c: c, srcID: src.ID(), prov: prov}
	}
	cands, err := trackMatcher.RecallWithOptions(prov, toMatchTrack(t), trackmatch.RecallOptions{
		Limit:      limit,
		AlbumCache: cache,
	})
	if err != nil {
		return nil, err
	}
	out := make([]rankedCandidate, 0, len(cands))
	for _, rc := range cands {
		orig := prov.byID[rc.Track.ID]
		if orig == nil {
			continue
		}
		out = append(out, rankedCandidate{
			track: orig,
			score: fromMatchScore(rc.Score),
		})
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
	byID := make(map[string]*model.Track, len(candidates))
	tmCands := make([]trackmatch.Track, 0, len(candidates))
	for _, c := range candidates {
		if c == nil || c.ID == "" {
			continue
		}
		byID[c.ID] = c
		tmCands = append(tmCands, toMatchTrack(c))
	}
	ranked := trackMatcher.RankCandidates(toMatchTrack(target), tmCands, limit)
	out := make([]rankedCandidate, 0, len(ranked))
	for _, rc := range ranked {
		if orig := byID[rc.Track.ID]; orig != nil {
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
	byID := make(map[string]*model.Album, len(candidates))
	tmCands := make([]trackmatch.Album, 0, len(candidates))
	for _, c := range candidates {
		if c == nil || c.ID == "" {
			continue
		}
		byID[c.ID] = c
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
	return byID[best.ID], tier
}

func matchArtistSets(a, b []model.ArtistRef) (bool, float64) {
	return trackMatcher.MatchArtistSets(toMatchArtists(a), toMatchArtists(b))
}

func matchSingleArtistName(targetName, candName string) bool {
	return trackMatcher.MatchSingleArtistName(targetName, candName)
}

func stripArtistPrefix(title string, artists []model.ArtistRef) string {
	if cleaned := model.CleanTrackTitle(title, artists); cleaned != title {
		return cleaned
	}
	return trackMatcher.StripArtistPrefix(title, toMatchArtists(artists))
}

func normMatchText(s string) string {
	return trackMatcher.NormMatchText(s)
}
