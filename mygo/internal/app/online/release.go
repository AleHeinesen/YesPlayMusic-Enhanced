package online

import (
	"context"
	"errors"
	"maps"
	"net/url"
	"slices"
	"strings"
	"time"

	trackmatch "github.com/AleHeinesen/music-track-match/reference/go"
	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

// A release is a search constraint, never proof of a recording. Keep the
// supporting titles so the next song cannot vote for its own release.
type releaseLink struct {
	AlbumID                                string
	Year                                   int
	Support                                map[string]trackSupport
	AlbumCredit                            bool
	Required                               int
	OriginYear                             int
	OriginName, OriginDigest, TargetDigest string
	Aliases                                []creditLink
}
type trackSupport struct{ Credit, Code bool }

type creditLink struct {
	From, To model.ArtistRef
	Guest    string
	Support  []string
}

func titleKey(t *model.Track) string {
	f := trackMatcher.BuildFingerprint(toMatchTrack(t))
	return strings.Join(f.TitleTokens, " ")
}

func (r *releaseLink) supports(t *model.Track) bool {
	if r == nil || r.AlbumID == "" || r.Required < 3 || yearsApart(t.Year, r.Year) || yearsApart(t.Year, r.OriginYear) {
		return false
	}
	if r.OriginName != "" && t.Album.Name != "" && r.OriginName != normMatchText(t.Album.Name) {
		return false
	}
	return r.hitsExcept(titleKey(t)) >= r.Required
}

func (r *releaseLink) hitsExcept(exclude string) int {
	var hits, credits, codes int
	for k, v := range r.Support {
		if k == exclude {
			continue
		}
		hits++
		if v.Credit {
			credits++
		}
		if v.Code {
			codes++
		}
	}
	if !r.AlbumCredit && credits < 3 && codes < 2 {
		return 0
	}
	return hits
}

// Only identity-bearing fields invalidate a verified page. Artwork, play
// rights and localized descriptions may change independently of the release.
func releaseDigest(page *model.AlbumPage) string {
	keys := []any{page.Album.ID, page.Album.Year, page.Album.Name, albumArtistRefs(page.Album)}
	for _, v := range page.Tracks {
		if v != nil {
			keys = append(keys, []any{v.ID, v.Title, v.Artists, v.ISRC, v.Duration, v.Number, v.Disc, v.ContentRating})
		}
	}
	return matchDigest(keys)
}

func yearsApart(a, b int) bool { return a > 0 && b > 0 && (a-b > 1 || b-a > 1) }

func (p *sourceRecallProvider) releaseKey() string {
	return p.space + "release/" + matchDigest(p.target.Album.ID)
}

func (p *sourceRecallProvider) cachedRelease() *model.AlbumPage {
	if p.c == nil || p.c.Data == nil || p.target.Album.ID == "" {
		return nil
	}
	link, ok := peekMatch[releaseLink](p.c.Data, p.releaseKey(), identityPolicy)
	if !ok || !link.supports(p.target) || !p.accepts(link.AlbumID) {
		return nil
	}
	if origin := p.cachedPage(p.target.Source, p.target.Album.ID); origin != nil && releaseDigest(origin) != link.OriginDigest {
		return nil
	}
	page := p.cachedPage(p.src.ID(), link.AlbumID)
	if page == nil || releaseDigest(page) != link.TargetDigest {
		return nil
	}
	p.link = link
	return page
}

func (p *sourceRecallProvider) accepts(id string) bool {
	return id != "" && (p.provider == "" || strings.HasPrefix(id, p.provider+":"))
}

func (p *sourceRecallProvider) cachedPage(source, id string) *model.AlbumPage {
	if p.c == nil || p.c.Data == nil {
		return nil
	}
	key := p.c.key(source, "album/"+url.PathEscape(id))
	if v, ok := peekMatch[model.AlbumPage](p.c.Data, key, identityPolicy); ok && validPage(v, source, id) {
		return v
	}
	return nil
}

func validPage(v *model.AlbumPage, source, id string) bool {
	return v != nil && v.Album != nil && v.Album.ID == id && v.Album.Source == source && len(v.Tracks) > 0
}

func (p *sourceRecallProvider) permitCall() bool {
	if p.ctx.Err() != nil || p.limited {
		return false
	}
	if p.remaining <= 0 {
		p.exhausted = true
		return false
	}
	p.remaining--
	return true
}

func (p *sourceRecallProvider) releasePage(src *plugin.Source, id string) *model.AlbumPage {
	if src == nil || id == "" {
		return nil
	}
	if page := p.cachedPage(src.ID(), id); page != nil {
		return page
	}
	page, err := p.fetchPage(src, id)
	if err != nil || page == nil {
		p.partial = true
	}
	return page
}

func (p *sourceRecallProvider) fetchPage(src *plugin.Source, id string) (*model.AlbumPage, error) {
	if !src.Can(plugin.OpAlbum) || !p.permitCall() {
		return nil, nil
	}
	key := p.space + "page/" + url.PathEscape(id)
	if p.c != nil {
		key = p.c.key(src.ID(), "album/"+url.PathEscape(id))
	}
	page, err := sharedMatchRequest(p.ctx, p.c, src.ID(), key, func(ctx context.Context) (*model.AlbumPage, error) { return src.AlbumContext(ctx, id) })
	if err != nil {
		if errors.Is(err, trackmatch.ErrRateLimited) {
			p.limited = true
		}
		return nil, err
	}
	if !validPage(page, src.ID(), id) {
		return nil, nil
	}
	if p.c != nil && p.ctx.Err() == nil {
		matchStore(p.c.Data, key, identityPolicy, page, p.gen)
	}
	return page, nil
}

// Use unique titles, one-to-one, regardless of track order and rights.
// Integer-second catalogs may truncate the end of every duration.
func uniqueTracks(page *model.AlbumPage) map[string]*model.Track {
	rows := make(map[string]*model.Track)
	for _, t := range page.Tracks {
		if t == nil || t.Duration <= 0 || t.ID == "" || t.Album.ID != "" && t.Album.ID != page.Album.ID {
			continue
		}
		k := titleKey(t)
		if k == "" {
			continue
		}
		if _, ok := rows[k]; ok {
			rows[k] = nil
		} else {
			rows[k] = t
		}
	}
	return rows
}

func closeRecording(a, b *model.Track) bool {
	x, y := trackMatcher.BuildFingerprint(toMatchTrack(a)), trackMatcher.BuildFingerprint(toMatchTrack(b))
	if x.Edition != y.Edition || x.Rating != y.Rating || !maps.Equal(x.Qualifiers, y.Qualifiers) || !slices.Equal(x.TitleTokens, y.TitleTokens) {
		return false
	}
	if x.ISRC != "" && y.ISRC != "" {
		return x.ISRC == y.ISRC
	}
	tolerance := 450 * time.Millisecond
	if a.Duration%time.Second == 0 || b.Duration%time.Second == 0 {
		tolerance = 1100 * time.Millisecond
	}
	return (a.Duration - b.Duration).Abs() <= tolerance
}

// A repeated explicit guest credit can disambiguate a localized structured
// name. Never infer that a soloist and the album artist are the same person.
func guestCredit(a, b *model.Track) (creditLink, bool) {
	if len(a.Artists) != 2 || len(b.Artists) != 2 || !matchSingleArtistName(a.Artists[0].Name, b.Artists[0].Name) {
		return creditLink{}, false
	}
	x, y := a.Artists[1], b.Artists[1]
	if x.ID == "" || y.ID == "" || x.Name == "" || y.Name == "" || matchSingleArtistName(x.Name, y.Name) {
		return creditLink{}, false
	}
	ga, gb := trackMatcher.BuildFingerprint(toMatchTrack(a)).Guests, trackMatcher.BuildFingerprint(toMatchTrack(b)).Guests
	if len(ga) != 1 || len(gb) != 1 || !matchSingleArtistName(ga[0], gb[0]) {
		return creditLink{}, false
	}
	for _, guest := range []string{x.Name, y.Name} {
		if matchSingleArtistName(guest, ga[0]) {
			return creditLink{From: x, To: y, Guest: guest}, true
		}
	}
	return creditLink{}, false
}

func (r *releaseLink) aligned(a, b *model.Track) (trackmatch.Track, trackmatch.Track) {
	x, y := toMatchTrack(a), toMatchTrack(b)
	if r == nil || r.AlbumID != b.Album.ID {
		return x, y
	}
	if pair, ok := guestCredit(a, b); ok {
		for _, alias := range r.Aliases {
			if alias.From != pair.From || alias.To != pair.To || alias.Guest != pair.Guest {
				continue
			}
			for _, k := range alias.Support {
				if k != titleKey(a) {
					x.Artists[1], y.Artists[1] = pair.Guest, pair.Guest
					break
				}
			}
		}
	}
	return x, y
}

type releaseEvidence struct {
	page *model.AlbumPage
	link releaseLink
	hits int
}

// A year boundary can be a time-zone difference. When both full dates
// exist, releases months apart are not the same catalog edition.
func differentReleaseDates(a, b *model.Album) bool {
	if yearsApart(a.Year, b.Year) {
		return true
	}
	x, e := time.Parse(time.DateOnly, a.Released)
	y, f := time.Parse(time.DateOnly, b.Released)
	return e == nil && f == nil && x.Sub(y).Abs() > 90*24*time.Hour
}

func compareRelease(origin, other *model.AlbumPage, exclude string) releaseEvidence {
	a, b := origin.Album, other.Album
	if differentReleaseDates(a, b) {
		return releaseEvidence{}
	}
	left, right := uniqueTracks(origin), uniqueTracks(other)
	aligned, ratio := matchArtistSets(albumArtistRefs(a), albumArtistRefs(b))
	link := releaseLink{AlbumID: b.ID, Year: b.Year, OriginYear: a.Year, OriginName: normMatchText(a.Name), AlbumCredit: aligned && ratio >= .8, Support: map[string]trackSupport{}}
	for k, x := range left {
		y := right[k]
		if x == nil || y == nil || !closeRecording(x, y) {
			continue
		}
		ok, r := matchArtistSets(x.Artists, y.Artists)
		code := trackMatcher.BuildFingerprint(toMatchTrack(x)).ISRC
		link.Support[k] = trackSupport{Credit: ok && r >= .8, Code: code != "" && code == trackMatcher.BuildFingerprint(toMatchTrack(y)).ISRC}
		if pair, ok := guestCredit(x, y); ok {
			i := slices.IndexFunc(link.Aliases, func(v creditLink) bool { return v.From == pair.From && v.To == pair.To && v.Guest == pair.Guest })
			if i < 0 {
				i = len(link.Aliases)
				link.Aliases = append(link.Aliases, pair)
			}
			link.Aliases[i].Support = append(link.Aliases[i].Support, k)
		}
	}
	// Compare the smaller catalog after removing the song being classified.
	// A missing track on either platform must not lower the threshold twice.
	nleft, nright := len(left), len(right)
	if _, ok := left[exclude]; ok {
		nleft--
	}
	if _, ok := right[exclude]; ok {
		nright--
	}
	n := min(nleft, nright)
	link.Required = max(3, (3*n+3)/4)
	if a.Year == 0 || b.Year == 0 {
		link.Required = max(4, (4*n+4)/5)
	}
	hits := link.hitsExcept(exclude)
	if hits < link.Required {
		return releaseEvidence{}
	}
	link.OriginDigest = releaseDigest(origin)
	link.TargetDigest = releaseDigest(other)
	return releaseEvidence{other, link, hits}
}

func (p *sourceRecallProvider) comparePages(origin *model.AlbumPage, ids []string, exclude string) *model.AlbumPage {
	if len(ids) > 4 {
		p.uncertain = true
		return nil
	}
	var best releaseEvidence
	runner := 0
	for _, id := range ids {
		if !p.accepts(id) {
			continue
		}
		page := p.releasePage(p.src, id)
		if page == nil {
			continue
		}
		if differentReleaseDates(origin.Album, page.Album) {
			p.uncertain = true
		}
		ev := compareRelease(origin, page, exclude)
		if ev.hits > best.hits {
			runner, best = best.hits, ev
		} else {
			runner = max(runner, ev.hits)
		}
	}
	if best.page == nil || runner > 0 && best.hits-runner < 2 || p.partial || p.exhausted || p.limited || p.ctx.Err() != nil {
		return nil
	}
	if runner > 0 {
		best.link.Required = max(best.link.Required, runner+2)
	}
	p.link = &best.link
	if p.target.Album.ID != "" && p.c != nil && !p.failed && p.space == p.c.matchSpace(p.src.ID(), p.target.Source, p.provider) {
		matchStore(p.c.Data, p.releaseKey(), identityPolicy, p.link, p.gen)
	}
	return best.page
}

// Check the release before the library's first confident result can stop
// retrieval. This runs only for plausible competing editions or weak credits.
func (p *sourceRecallProvider) resolveRelease(rows []*model.Track) *model.AlbumPage {
	if p.target == nil || p.checked || p.observe != nil {
		return nil
	}
	a := p.target
	fp := trackMatcher.BuildFingerprint(toMatchTrack(a))
	var ids []string
	var inspect bool
	for _, v := range rows {
		if v == nil || !p.accepts(v.Album.ID) || v.ID == "" {
			continue
		}
		score, ok := trackMatcher.CompareFingerprints(fp, toMatchTrack(v), 0)
		if !ok || score.TitleSim < .9 || !score.DurationKnown || score.Diff > 3*time.Second {
			continue
		}
		if score.RecordingCode {
			return nil
		}
		if trackMatcher.BuildFingerprint(toMatchTrack(v)).Edition != fp.Edition {
			continue
		}
		if score.ArtistKnown && score.ArtistRatio == 0 && !score.AlbumHit && !matchSingleArtistName(a.AlbumArtist, v.ArtistNames()) && !matchSingleArtistName(a.ArtistNames(), v.AlbumArtist) {
			continue
		}
		if !slices.Contains(ids, v.Album.ID) {
			ids = append(ids, v.Album.ID)
		}
		if yearsApart(a.Year, v.Year) {
			inspect = true
		}
		inspect = inspect || !score.AlbumHit || score.ArtistRatio < 1 || !score.Confident || v.Year == 0 && a.Year > 0 && (a.Number > 0 || score.Diff >= 200*time.Millisecond)
	}
	// A lone search result can be a different edition when the target
	// catalog lacks the original. Compact rows often have no year.
	if p.catalog && a.Album.ID != "" && len(ids) == 1 {
		inspect = true
	}
	if len(ids) == 0 || len(ids) == 1 && !inspect && !p.uncertain {
		return nil
	}
	p.checked = true
	p.uncertain = p.uncertain || len(ids) > 1
	if a.Album.ID == "" || p.c == nil || p.c.Plugin == nil || !p.src.Can(plugin.OpAlbum) || p.partial {
		return nil
	}
	origin := p.releasePage(p.c.Plugin(a.Source), a.Album.ID)
	if origin == nil || yearsApart(a.Year, origin.Album.Year) {
		return nil
	}
	page := p.comparePages(origin, ids, titleKey(a))
	if page != nil {
		return page
	}
	page, _ = p.searchReleasePages(origin, ids, titleKey(a))
	return page
}

// A subtitle may be present on just one platform. Use the shorter form
// only for recall, never as evidence that two releases are identical.
func releaseQueries(name string) []string {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil
	}
	core := strings.TrimSpace(trackmatch.StripBracketed(name))
	for _, sep := range []string{" -", " –", " —", "：", ": "} {
		if prefix, _, found := strings.Cut(core, sep); found {
			core = strings.TrimSpace(prefix)
		}
	}
	if core != name && len([]rune(normMatchText(core))) >= 3 {
		return []string{name, core}
	}
	return []string{name}
}

func (p *sourceRecallProvider) searchReleasePages(origin *model.AlbumPage, ids []string, exclude string) (*model.AlbumPage, bool) {
	a := origin.Album
	seen := false
	for _, q := range releaseQueries(a.Name) {
		if p.partial || p.limited || len(ids) >= 3 || p.remaining < 2 || p.ctx.Err() != nil {
			break
		}
		albums, err := p.SearchAlbums(q)
		if err != nil {
			break
		}
		n := len(ids)
		for _, al := range albums {
			if yearsApart(al.Year, a.Year) || slices.Contains(ids, al.ID) {
				continue
			}
			artist, _ := trackMatcher.MatchArtistSets(al.Artists, toMatchArtists(albumArtistRefs(a)))
			same, _, _ := matchAlbumNameSimilarity(a.Name, al.Name)
			if artist || same && q == a.Name && exclude == "" {
				ids = append(ids, al.ID)
			}
		}
		if len(ids) == n {
			continue
		}
		seen = true
		if page := p.comparePages(origin, ids, exclude); page != nil {
			return page, true
		}
	}
	return nil, seen
}

func (p *sourceRecallProvider) allows(c trackmatch.Candidate) bool {
	if c.Score.RecordingCode {
		return true
	}
	if p.link != nil {
		return c.Track.AlbumID == p.link.AlbumID
	}
	return !p.uncertain && !yearsApart(p.target.Year, c.Track.Year)
}

// Use the provider's original metadata for display and playlist writes.
func (p *sourceRecallProvider) review(v trackmatch.Candidate) trackmatch.Candidate {
	if !p.allows(v) {
		v.Score.Confident = false
		v.Score.Ambiguous = true
		return v
	}
	if p.link != nil && v.Track.AlbumID == p.link.AlbumID {
		if original := p.original(v.Track); original != nil {
			x, y := p.link.aligned(p.target, original)
			if !slices.Equal(x.Artists, toMatchTrack(p.target).Artists) || !slices.Equal(y.Artists, v.Track.Artists) {
				if sc, ok := trackMatcher.CompareFingerprints(trackMatcher.BuildFingerprint(x), y, 0); ok && !v.Score.Ambiguous && v.Score.Confident {
					v.Score = sc
				}
			}
		}
	}
	return v
}

func (p *sourceRecallProvider) matchingRows(rows []*model.Track) []trackmatch.Track {
	var out []trackmatch.Track
	for _, t := range rows {
		if t == nil || !p.accepts(t.ID) {
			continue
		}
		if p.link != nil && t.Album.ID != p.link.AlbumID {
			score, ok := trackMatcher.CompareFingerprints(trackMatcher.BuildFingerprint(toMatchTrack(p.target)), toMatchTrack(t), 0)
			if !ok || !score.RecordingCode {
				continue
			}
		}
		p.remember(t)
		out = append(out, toMatchTrack(t))
	}
	return out
}
