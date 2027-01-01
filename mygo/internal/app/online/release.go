package online

import (
	"context"
	"maps"
	"net/url"
	"regexp"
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
	Bilingual                              map[string]bool `json:",omitempty"`
	AlbumCredit                            bool
	ListeningOnly                          bool   `json:",omitempty"`
	listeningID                            string // A single native recording, never persisted as an album link.
	Required                               int
	OriginYear                             int
	OriginName, OriginDigest, TargetDigest string
	Aliases                                []creditLink
	Affiliations                           map[string]string `json:",omitempty"`
	Positions                              map[string]bool   `json:",omitempty"`
	Context                                map[string]string `json:",omitempty"`
}
type trackSupport struct {
	Credit, Code bool
	CreditPair   string `json:",omitempty"`
	ConcertPair  string `json:",omitempty"`
}

type creditLink struct {
	From, To model.ArtistRef
	Guest    string
	Support  []string
}

// Some catalogs use the Japanese long-vowel mark as a separator just
// before a version label. Preserve the mark inside words and the entire
// edition label. Bilingual annotations are only hints for album alignment.
var (
	versionSeparator = regexp.MustCompile(`(?i)ー([\p{Han}]{1,8}\s*ver(?:sion)?\.?)$`)
	kanaBody         = regexp.MustCompile(`[\p{Hiragana}\p{Katakana}]`)
	translatedLabel  = regexp.MustCompile(`[（(]([\p{Han}]{2,40})( [IVX]+)?[）)]`)
	editionLabel     = regexp.MustCompile(`版|翻唱|混音|重制|重製|伴奏|演奏|现场|現場|独唱|獨唱|合唱|剧中|劇中|剪辑|剪輯|原唱|录音|錄音|弾唱|纯音|純音`)
)

func releaseTitle(name string) string {
	name = versionSeparator.ReplaceAllString(name, " $1")
	if !kanaBody.MatchString(name) {
		return name
	}
	return translatedLabel.ReplaceAllStringFunc(name, func(part string) string {
		if editionLabel.MatchString(part) {
			return part
		}
		return " "
	})
}

func titleKey(t *model.Track) string {
	v := toMatchTrack(t)
	v.Title = scoreCueKey(releaseTitle(v.Title), v.Album)
	f := trackMatcher.BuildFingerprint(v)
	return strings.Join(f.TitleTokens, " ")
}

func (r *releaseLink) supports(t *model.Track) bool {
	if r == nil || r.AlbumID == "" || r.Required < 3 || yearsApart(t.Year, r.Year) || yearsApart(t.Year, r.OriginYear) {
		return false
	}
	if r.OriginName != "" && t.Album.Name != "" && r.OriginName != normMatchText(t.Album.Name) {
		return false
	}
	key := titleKey(t)
	if _, ok := r.Support[key]; !ok && key != "" && concertName.MatchString(t.Album.Name) {
		return false
	}
	return r.hitsExcept(key) >= r.Required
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
	// These votes have full credits, but their native title keys differ.
	// Never pass them to credit inference or contextual spelling repair.
	for k := range r.Bilingual {
		if k != exclude {
			hits++
			credits++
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
	keys := []any{page.Album.ID, page.Album.Year, page.Album.Released, page.Album.Name, page.Album.Count, page.Album.ContentRating, albumArtistRefs(page.Album)}
	for _, v := range page.Tracks {
		if v != nil {
			keys = append(keys, []any{v.Source, v.ID, v.Title, v.Artists, v.ISRC, v.Duration, v.Number, v.Disc, v.ContentRating, v.Album.ID, v.Album.Name, v.Year, v.AlbumArtist, v.Aliases})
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
	if !ok || !link.supports(p.target) || !p.acceptsAlbum(link.AlbumID) || link.ListeningOnly && p.catalog {
		return nil
	}
	// A translated score needs both snapshots. If the cache evicted one,
	// recover it by ID and recheck its digest before reusing the link.
	page := p.cachedPage(p.src.ID(), link.AlbumID)
	if page == nil && p.target.ID != "" && scoreName(p.target.Album.Name) != "" {
		page = p.releasePage(p.src, link.AlbumID)
	}
	if page == nil || releaseDigest(page) != link.TargetDigest {
		return nil
	}
	origin := p.cachedPage(p.target.Source, p.target.Album.ID)
	if origin == nil && p.target.ID != "" && distinctScores(p.target.Album.Name, page.Album.Name) {
		if p.c.Plugin == nil {
			return nil
		}
		origin = p.releasePage(p.c.Plugin(p.target.Source), p.target.Album.ID)
		if origin == nil {
			return nil
		}
	}
	if origin == nil && p.catalog || origin != nil && releaseDigest(origin) != link.OriginDigest {
		return nil
	}
	if link.ListeningOnly && releaseRow(origin, p.target) == nil {
		return nil
	}
	p.link = link
	p.origin = origin
	return page
}

func (p *sourceRecallProvider) accepts(id string) bool {
	return id != "" && (p.provider == "" || strings.HasPrefix(id, p.provider+":"))
}

// Some catalog search rows use a zero album ID as a placeholder. A
// recording ID is still usable for display, but there is no page to fetch.
func usableAlbumID(id string) bool {
	return id != "" && id != "0" && id != "netease:0" && id != "qq:0"
}

func (p *sourceRecallProvider) acceptsAlbum(id string) bool {
	return usableAlbumID(id) && p.accepts(id)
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
	if src == nil || !usableAlbumID(id) {
		return nil
	}
	page, err := p.fetchPage(src, id)
	if err != nil || page == nil {
		p.partial = true
	}
	return page
}

func (p *sourceRecallProvider) fetchPage(src *plugin.Source, id string) (*model.AlbumPage, error) {
	page, err := p.lookupPage(src, id)
	if page == nil || len(page.Tracks) == 0 {
		return nil, err
	}
	return page, err
}

// Keep an explicitly empty catalog distinct from failed and malformed
// responses. Never cache an empty result as a release.
func (p *sourceRecallProvider) lookupPage(src *plugin.Source, id string) (*model.AlbumPage, error) {
	if page := p.cachedPage(src.ID(), id); page != nil {
		return page, nil
	}
	if !src.Can(plugin.OpAlbum) || !p.permitCall() {
		return nil, nil
	}
	key := p.space + "page/" + url.PathEscape(id)
	if p.c != nil {
		key = p.c.key(src.ID(), "album/"+url.PathEscape(id))
	}
	page, err := sharedProviderRequest(p.ctx, p.c, src.ID(), model.PlaylistRef(src.ID(), id).Source, key, func(ctx context.Context) (*model.AlbumPage, error) { return src.AlbumContext(ctx, id) })
	if err != nil {
		p.noteLimit(err)
		return nil, err
	}
	if !validPage(page, src.ID(), id) {
		if page != nil && page.Album != nil && page.Album.Source == src.ID() && page.Album.ID == id && page.Album.Count == 0 {
			return page, nil
		}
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
	if variantConflict(a.Title, b.Title) || conflictingScoreGloss(a.Title, b.Title) {
		return false
	}
	x, y := trackMatcher.BuildFingerprint(toMatchTrack(a)), trackMatcher.BuildFingerprint(toMatchTrack(b))
	if x.Edition != y.Edition || x.Rating != y.Rating || !maps.Equal(x.Qualifiers, y.Qualifiers) || !slices.Equal(x.TitleNums, y.TitleNums) || (!slices.Equal(x.TitleTokens, y.TitleTokens) && titleKey(a) != titleKey(b)) {
		return false
	}
	if x.ISRC != "" && y.ISRC != "" {
		return x.ISRC == y.ISRC
	}
	return closeDuration(a.Duration, b.Duration)
}

const wholeSecondTolerance = 1100 * time.Millisecond

func closeDuration(a, b time.Duration) bool {
	if a <= 0 || b <= 0 {
		return false
	}
	tolerance := 450 * time.Millisecond
	if a%time.Second == 0 || b%time.Second == 0 {
		tolerance = wholeSecondTolerance
	}
	return (a - b).Abs() <= tolerance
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

// A collective may be credited for the album on both services, but for
// individual songs on only one. Bind that observation to the two actual
// rows. It is not an alias for the artists or permission to edit playlists.
func releaseCreditKey(x, y *model.Track) string {
	return matchDigest([]any{model.PlaylistRef(x.Source, x.ID), toMatchArtists(x.Artists), model.PlaylistRef(y.Source, y.ID), toMatchArtists(y.Artists)})
}

func (r *releaseLink) recordCredits(left, right map[string]*model.Track, a, b *model.Album) {
	if a.Year == 0 || a.Year != b.Year || len(albumArtistRefs(a)) != 1 || len(albumArtistRefs(b)) != 1 {
		return
	}
	group := albumArtistRefs(a)[0].Name
	if !r.AlbumCredit {
		// If the album owners disagree, require the same release title and a
		// uniquely corroborated credit on at least three other recordings.
		if !sharedReleaseTitle(a.Name, b.Name) {
			return
		}
		confirmed := ""
		for _, artist := range []string{group, albumArtistRefs(b)[0].Name} {
			count := 0
			for k, row := range r.Support {
				if row.Credit && matchSingleArtistName(artist, left[k].ArtistNames()) && matchSingleArtistName(artist, right[k].ArtistNames()) {
					count++
				}
			}
			if count >= 3 {
				if confirmed != "" {
					return
				}
				confirmed = artist
			}
		}
		group = confirmed
	}
	if !knownCredit(group) {
		return
	}
	type credit struct {
		title, side string
		names       []string
	}
	var rows []credit
	counts := map[string]int{}
	for k, e := range r.Support {
		if e.Credit {
			continue
		}
		x, y := left[k], right[k]
		if !compatibleCredits(x, y) {
			continue
		}
		gx := len(x.Artists) == 1 && matchSingleArtistName(x.Artists[0].Name, group)
		gy := len(y.Artists) == 1 && matchSingleArtistName(y.Artists[0].Name, group)
		if gx == gy {
			// A track may list both composer and vocalist, while its counterpart
			// lists just that vocalist. No arbitrary guest may be dropped.
			joint, solo := x, y
			if len(y.Artists) > len(x.Artists) {
				joint, solo = y, x
			}
			if len(joint.Artists) == 2 && len(solo.Artists) == 1 && knownCredit(solo.ArtistNames()) &&
				!matchSingleArtistName(solo.ArtistNames(), group) {
				for i, ar := range joint.Artists {
					if matchSingleArtistName(ar.Name, group) && matchSingleArtistName(joint.Artists[1-i].Name, solo.ArtistNames()) {
						e.CreditPair = releaseCreditKey(x, y)
						r.Support[k] = e
					}
				}
			}
			continue
		}
		side, artists := "left/", x.Artists
		if gx {
			side, artists = "right/", y.Artists
		}
		var names []string
		for _, ar := range artists {
			name := normMatchText(ar.Name)
			if knownCredit(ar.Name) && !slices.Contains(names, name) && !matchSingleArtistName(ar.Name, group) {
				names = append(names, name)
				counts[side+name]++
			}
		}
		rows = append(rows, credit{k, side, names})
	}
	for _, row := range rows {
		for _, name := range row.names {
			if counts[row.side+name] < 2 {
				continue
			}
			e := r.Support[row.title]
			e.CreditPair = releaseCreditKey(left[row.title], right[row.title])
			r.Support[row.title] = e
			break
		}
	}
}

func knownCredit(name string) bool {
	known, _ := trackMatcher.MatchArtistSets([]string{name}, []string{name})
	return known
}

func compatibleCredits(x, y *model.Track) bool {
	if len(x.Artists) == 0 || len(y.Artists) == 0 || x.Disc > 0 && y.Disc > 0 && x.Disc != y.Disc || x.Number > 0 && y.Number > 0 && x.Number != y.Number {
		return false
	}
	a, b := trackMatcher.BuildFingerprint(toMatchTrack(x)), trackMatcher.BuildFingerprint(toMatchTrack(y))
	return len(a.Guests) == 0 && len(b.Guests) == 0 && a.Edition == b.Edition
}

// Use release evidence only for the ranking copy. Preserve both real artist
// lists for presentation and for the stricter playlist write check.
func (p *sourceRecallProvider) rankingTrack(t *model.Track) trackmatch.Track {
	v := toMatchTrack(t)
	if p.edition != nil && p.edition.track == t {
		v.Title = expandLanguageVersion(p.target.Title)
		if p.edition.proof != nil {
			v.Artists = toMatchArtists(p.target.Artists)
		}
		v.TrackNo = p.target.Number
		return v
	}
	if p.link == nil || p.target == nil || p.catalog && t != p.verified || p.link.AlbumID != t.Album.ID {
		return v
	}
	if !p.catalog && p.link.numberedPair(p.target, t) {
		v.TrackNo, v.Disc = 0, 0
		return v
	}
	if p.link.contextualPair(p.target, t) {
		v.Title = expandLanguageVersion(p.target.Title)
		v.Artists = toMatchArtists(p.target.Artists)
		if p.target.Number > 0 && v.TrackNo > 0 && p.target.Number != v.TrackNo {
			v.TrackNo = 0
		}
		return v
	}
	k := titleKey(p.target)
	if pair := p.link.Support[k].ConcertPair; pair != "" && pair == releaseCreditKey(p.target, t) && titleKey(t) == k && concertPair(p.target, t) {
		v.Title = expandLanguageVersion(p.target.Title)
		return v
	}
	pair := p.link.Support[k].CreditPair
	aligned := pair != "" && t.ID != "" && titleKey(t) == k && pair == releaseCreditKey(p.target, t)
	if (aligned || p.link.affiliatedPair(p.target, t)) && compatibleCredits(p.target, t) && closeRecording(p.target, t) {
		v.Artists = toMatchArtists(p.target.Artists)
		v.Title = expandLanguageVersion(p.target.Title)
	}
	return v
}

// Compare only unmatched titles near the same duration. Keep the original
// keys for exclusion and reject one-to-many matches in either direction.
// The shared scorer checks the complete title, alias and recording evidence.
func bilingualSupport(left, right map[string]*model.Track) map[string]bool {
	buckets := map[time.Duration][]*model.Track{}
	for k, y := range right {
		if _, exists := left[k]; !exists && y != nil {
			slot := y.Duration / wholeSecondTolerance
			buckets[slot] = append(buckets[slot], y)
		}
	}
	if len(buckets) == 0 {
		return nil
	}
	pairs := map[string]string{}
	origins, destinations := map[string]int{}, map[string]int{}
	for k, x := range left {
		if _, exists := right[k]; exists || x == nil {
			continue
		}
		fp := trackMatcher.BuildFingerprint(toMatchTrack(x))
		slot := x.Duration / wholeSecondTolerance
		for i := slot - 1; i <= slot+1; i++ {
			for _, y := range buckets[i] {
				if len(x.Aliases)+len(y.Aliases) == 0 || !closeDuration(x.Duration, y.Duration) ||
					variantConflict(x.Title, y.Title) || conflictingScoreGloss(x.Title, y.Title) {
					continue
				}
				sc, ok := trackMatcher.CompareFingerprints(fp, toMatchTrack(y), 0)
				if ok && sc.Path == "title-alias" && sc.SafeForWrite() {
					pairs[k] = y.ID
					origins[x.ID]++
					destinations[y.ID]++
				}
			}
		}
	}
	votes := map[string]bool{}
	for k, id := range pairs {
		if origins[left[k].ID] == 1 && destinations[id] == 1 {
			votes[k] = true
		}
	}
	return votes
}

func compareRelease(origin, other *model.AlbumPage, exclude string) releaseEvidence {
	a, b := origin.Album, other.Album
	if differentReleaseDates(a, b) {
		return releaseEvidence{}
	}
	left, right := uniqueTracks(origin), uniqueTracks(other)
	aligned, ratio := matchArtistSets(albumArtistRefs(a), albumArtistRefs(b))
	link := releaseLink{AlbumID: b.ID, Year: b.Year, OriginYear: a.Year, OriginName: normMatchText(a.Name), AlbumCredit: aligned && ratio >= .8, Support: map[string]trackSupport{}}
	concert := link.AlbumCredit && concertPages(origin, other)
	// Require a repeated localization pattern before treating bracketed
	// translations as annotations. Single labels can be alternate versions.
	localized := 0
	for k, x := range left {
		if y := right[k]; x != nil && y != nil && translatedLabel.MatchString(x.Title) != translatedLabel.MatchString(y.Title) && closeRecording(x, y) {
			localized++
		}
	}
	for k, x := range left {
		if y := right[k]; localized < 3 && x != nil && y != nil && translatedLabel.MatchString(x.Title) != translatedLabel.MatchString(y.Title) {
			continue
		}
		y := right[k]
		if x == nil || y == nil {
			continue
		}
		if concert {
			if concertPair(x, y) {
				link.Support[k] = trackSupport{Credit: true, ConcertPair: releaseCreditKey(x, y)}
			}
			continue
		}
		if !closeRecording(x, y) {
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
	if !concert && link.AlbumCredit {
		link.Bilingual = bilingualSupport(left, right)
	}
	// Compare the smaller catalog after removing the song being classified.
	// A missing track on either platform must not lower the threshold twice.
	nleft, nright := len(left), len(right)
	if _, ok := left[exclude]; ok {
		nleft--
	}
	if _, ok := right[exclude]; ok || link.Bilingual[exclude] {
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
	link.recordCredits(left, right, a, b)
	if !concert {
		link.recordAffiliations(origin, other)
		link.recordContext(origin, other, left, right)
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
	concert := exclude != "" && concertName.MatchString(origin.Album.Name)
	foundTrack := false
	runner := 0
	for _, id := range ids {
		if !p.acceptsAlbum(id) || p.missingPages[id] {
			continue
		}
		page, _ := p.fetchPage(p.src, id)
		if page == nil {
			if p.missingPages == nil {
				p.missingPages = map[string]bool{}
			}
			p.missingPages[id] = true
			// A missing page for a competing, similarly titled
			// release leaves a real ambiguity. Only an unrelated
			// album hint may be set aside for a proved match.
			if !p.weakAlbums[id] {
				p.partial = true
			}
			p.uncertain = true
			continue
		}
		if differentReleaseDates(origin.Album, page.Album) {
			p.uncertain = true
		}
		if concert {
			if uniqueTracks(page)[exclude] == nil {
				continue
			}
			if normMatchText(origin.Album.Name) == normMatchText(page.Album.Name) && !differentReleaseDates(origin.Album, page.Album) {
				if foundTrack {
					p.uncertain, p.competing = true, true
					return nil
				}
				foundTrack = true
			}
		}
		ev := compareRelease(origin, page, exclude)
		if !p.catalog && exclude != "" && len(ids) == 1 && !p.competing {
			if differentReleaseDates(origin.Album, page.Album) {
				ev = shiftedRelease(origin, page, p.target)
			} else if !ev.link.Support[exclude].Credit {
				if bilingual := bilingualRelease(origin, page, p.target); bilingual.page != nil {
					ev = bilingual
				}
			}
		}
		if ev.hits > best.hits {
			runner, best = best.hits, ev
		} else {
			runner = max(runner, ev.hits)
		}
	}
	// A failed sibling page cannot disqualify a recording proved by
	// both full catalogs. Never promote a guess, authorize a write or
	// override a provider-wide error on the strength of a partial result.
	if len(p.missingPages) > 0 && (p.catalog || !p.corroboratedRow(origin, best)) {
		return nil
	}
	if best.page == nil || runner > 0 && best.hits-runner < 2 || p.partial || p.exhausted || p.limited || p.ctx.Err() != nil {
		return nil
	}
	if len(p.missingPages) > 0 {
		best.link.ListeningOnly = true
	}
	if runner > 0 {
		best.link.Required = max(best.link.Required, runner+2)
	}
	p.link = &best.link
	p.origin = origin
	// Only the current recording was corroborated if a sibling page failed.
	// A subtitle exception is bound to the current vocal pair only.
	single := len(p.missingPages) > 0 || p.link.ListeningOnly && len(p.link.Context) > 0
	if !single && p.target.Album.ID != "" && p.c != nil && !p.failed && p.space == p.c.matchSpace(p.src.ID(), p.target.Source, p.provider) {
		matchStore(p.c.Data, p.releaseKey(), identityPolicy, p.link, p.gen)
	}
	return best.page
}

func (p *sourceRecallProvider) corroboratedRow(origin *model.AlbumPage, ev releaseEvidence) bool {
	if ev.page == nil || !ev.link.AlbumCredit || releaseRow(origin, p.target) == nil ||
		normMatchText(origin.Album.Name) != normMatchText(ev.page.Album.Name) {
		return false
	}
	key := titleKey(p.target)
	y := uniqueTracks(ev.page)[key]
	return ev.link.Support[key].Credit && y != nil && compatibleCredits(p.target, y) && closeRecording(p.target, y)
}

// An unavailable recording may outlive its source album. Require one
// exact search hit and the same unique native row on a complete destination
// album. A self-titled single's name is not a second independent signal.
func (p *sourceRecallProvider) listeningRow(origin *model.Album, rows []*model.Track, id string) *model.AlbumPage {
	a := p.target
	if p.catalog || !a.Unavailable || a.ID == "" || p.uncertain || p.partial || p.failed || p.limited || p.exhausted ||
		p.ctx.Err() != nil || !p.src.Can(plugin.OpQualities) || normMatchText(a.Album.Name) == "" ||
		origin.Source != a.Source || origin.Name != "" && normMatchText(origin.Name) != normMatchText(a.Album.Name) {
		return nil
	}
	if artists := albumArtistRefs(origin); len(artists) > 0 {
		if ok, ratio := matchArtistSets(a.Artists, artists); !ok || ratio != 1 {
			return nil
		}
	}
	fp := trackMatcher.BuildFingerprint(toMatchTrack(a))
	var hit *model.Track
	for _, v := range rows {
		if v == nil || !p.accepts(v.ID) || v.Album.ID != id {
			continue
		}
		score, ok := trackMatcher.CompareFingerprints(fp, toMatchTrack(v), 0)
		if !ok || !score.Confident {
			continue
		}
		if hit != nil || v.Unavailable || !score.PrimaryHit || score.ArtistRatio != 1 || score.TitleSim != 1 || score.AlbumSim != 1 ||
			!compatibleCredits(a, v) || !closeRecording(a, v) || !closeDuration(a.Duration, v.Duration) ||
			!strings.EqualFold(fullCreditTitle(a.Title), fullCreditTitle(v.Title)) || normMatchText(a.Album.Name) != normMatchText(v.Album.Name) {
			return nil
		}
		hit = v
	}
	if hit == nil {
		return nil
	}
	page := p.releasePage(p.src, id)
	if page == nil || p.ctx.Err() != nil || page.Album.Count != len(page.Tracks) || page.Album.Year == 0 ||
		a.Year != 0 && a.Year != page.Album.Year || differentReleaseDates(origin, page.Album) {
		return nil
	}
	owner, ratio := matchArtistSets(a.Artists, albumArtistRefs(page.Album))
	row := releaseRow(page, hit)
	if !owner || ratio != 1 || row == nil || row.Unavailable || normMatchText(row.Album.Name) != normMatchText(a.Album.Name) ||
		!compatibleCredits(a, row) || !closeRecording(a, row) || !closeDuration(a.Duration, row.Duration) {
		return nil
	}
	for _, other := range page.Tracks {
		if other == nil || other.Source != p.src.ID() || other.Album.ID != id || !p.accepts(other.ID) || other.Title == "" {
			return nil
		}
		if other != row {
			if sc, ok := trackMatcher.CompareFingerprints(fp, toMatchTrack(other), 0); ok && sc.Confident {
				return nil
			}
		}
	}
	p.link = &releaseLink{AlbumID: id, ListeningOnly: true, listeningID: row.ID}
	return page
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
	var inspect, risk, missingAlbum, strongAlbum bool
	unavailableOnly := true
	for _, v := range rows {
		if v == nil || !p.accepts(v.ID) {
			continue
		}
		score, ok := trackMatcher.CompareFingerprints(fp, toMatchTrack(v), 0)
		if !p.acceptsAlbum(v.Album.ID) {
			if !usableAlbumID(v.Album.ID) && ok && score.PrimaryHit && score.TitleSim >= .9 && score.DurationKnown && score.Diff <= 3*time.Second && !score.RecordingCode {
				missingAlbum = true
				unavailableOnly = unavailableOnly && v.Unavailable
				if v.Album.ID != "" && !v.Unavailable {
					p.uncertain = true
				}
			}
			continue
		}
		if !ok || score.TitleSim < .9 || !score.DurationKnown || score.Diff > 3*time.Second {
			// The regular scorer can reject a localized title before comparing
			// credits. This only nominates an album for independent inspection.
			if a.Album.ID != "" && sharedReleaseTitle(a.Album.Name, v.Album.Name) && closeRecording(a, v) && compatibleCredits(a, v) && !slices.Contains(ids, v.Album.ID) {
				ids = append(ids, v.Album.ID)
				inspect = true
			}
			continue
		}
		if distinctScores(a.Album.Name, v.Album.Name) {
			inspect = true
		} else if score.RecordingCode {
			return nil
		}
		other := trackMatcher.BuildFingerprint(toMatchTrack(v))
		if other.Edition != fp.Edition {
			continue
		}
		if score.ArtistKnown && score.ArtistRatio == 0 && !score.AlbumHit && !matchSingleArtistName(a.AlbumArtist, v.ArtistNames()) && !matchSingleArtistName(a.ArtistNames(), v.AlbumArtist) {
			// Compact listings can omit both album artists. A shared album
			// title without its subtitle only authorizes a page lookup.
			if a.Album.ID == "" || !closeRecording(a, v) || !sharedReleaseTitle(a.Album.Name, v.Album.Name) {
				continue
			}
		}
		if score.Confident && score.AlbumHit && score.AlbumSim == 1 && score.ArtistRatio == 1 && score.TitleSim == 1 && !v.Unavailable && closeDuration(a.Duration, v.Duration) {
			strongAlbum = true
		}
		if !slices.Contains(ids, v.Album.ID) {
			ids = append(ids, v.Album.ID)
			if !score.AlbumHit && !sharedReleaseTitle(a.Album.Name, v.Album.Name) {
				if p.weakAlbums == nil {
					p.weakAlbums = map[string]bool{}
				}
				p.weakAlbums[v.Album.ID] = true
			}
		} else if score.AlbumHit || sharedReleaseTitle(a.Album.Name, v.Album.Name) {
			delete(p.weakAlbums, v.Album.ID)
		}
		// Compact results can omit the year and guest credit. A different
		// album, guest list or material duration shift needs edition evidence.
		if a.Album.ID != "" && p.src.Can(plugin.OpAlbum) && (a.Year == 0 || v.Year == 0) {
			if p.c != nil && p.c.Plugin != nil {
				if origin := p.c.Plugin(a.Source); origin != nil && origin.Can(plugin.OpAlbum) {
					inspect = true
				}
			}
			changed := a.Album.Name != "" && v.Album.Name != "" && normMatchText(a.Album.Name) != normMatchText(v.Album.Name)
			if !slices.Equal(fp.Guests, other.Guests) || score.Diff >= time.Second || changed && !score.AlbumHit {
				risk = true
			}
		}
		inspect = inspect || risk || yearsApart(a.Year, v.Year)
		inspect = inspect || !score.AlbumHit || score.ArtistRatio < 1 || !score.Confident || v.Year == 0 && a.Year > 0 && (a.Number > 0 || score.Diff >= 200*time.Millisecond)
	}
	// A lone search result can be a different edition when the target
	// catalog lacks the original. Compact rows often have no year.
	if p.catalog && a.Album.ID != "" && len(ids) == 1 {
		inspect = true
	}
	// A title-only search may list only a short edit or miss a spelling
	// variant. Reserve enough calls to check both full album pages.
	// An unavailable placeholder cannot veto an independently strong
	// native result. Other competing releases still require inspection.
	if unavailableOnly && missingAlbum {
		missingAlbum = !strongAlbum || len(ids) != 1 || p.catalog
		p.uncertain = p.uncertain || missingAlbum
	}
	recoverAlbum := missingAlbum && usableAlbumID(a.Album.ID) && a.Album.Name != "" &&
		p.c != nil && p.c.Plugin != nil && p.src.Can(plugin.OpAlbum)
	if recoverAlbum {
		origin := p.c.Plugin(a.Source)
		recoverAlbum = origin != nil && origin.Can(plugin.OpAlbum)
	}
	byName := len(ids) == 0 && !p.partial && p.remaining >= 3 && usableAlbumID(a.Album.ID) && (recoverAlbum || concertName.MatchString(a.Album.Name) ||
		p.triedTitle && a.Duration > 0 && len([]rune(normMatchText(a.Title))) >= 4 && len([]rune(normMatchText(a.Album.Name))) >= 6)
	if recoverAlbum {
		p.uncertain = true
		inspect = true
	}
	if len(ids) == 0 && !byName || len(ids) == 1 && !inspect && !p.uncertain {
		return nil
	}
	p.checked = true
	p.competing = p.competing || len(ids) > 1
	p.uncertain = p.uncertain || p.competing || risk || a.Unavailable && p.partial
	if !usableAlbumID(a.Album.ID) || p.c == nil || p.c.Plugin == nil || !p.src.Can(plugin.OpAlbum) || p.partial {
		return nil
	}
	src := p.c.Plugin(a.Source)
	if src == nil {
		p.uncertain = true
		return nil
	}
	origin, _ := p.lookupPage(src, a.Album.ID)
	if origin == nil || len(origin.Tracks) == 0 {
		if origin != nil && len(ids) == 1 && !missingAlbum {
			if page := p.listeningRow(origin.Album, rows, ids[0]); page != nil {
				return page
			}
		}
		p.partial, p.uncertain = true, true
		return nil
	}
	if yearsApart(a.Year, origin.Album.Year) {
		p.uncertain = true
		return nil
	}
	page := p.comparePages(origin, ids, titleKey(a))
	if page != nil {
		return page
	}
	page, _ = p.searchReleasePages(origin, ids, titleKey(a))
	if page == nil && (p.partial || p.exhausted || p.limited || p.ctx.Err() != nil) {
		p.uncertain = true
	}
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

func sharedReleaseTitle(a, b string) bool {
	left, right := releaseQueries(a), releaseQueries(b)
	if len(left) == 0 || len(right) == 0 {
		return false
	}
	core := normMatchText(left[len(left)-1])
	return len([]rune(core)) >= 3 && core == normMatchText(right[len(right)-1])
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
			if yearsApart(al.Year, a.Year) || slices.Contains(ids, al.ID) || p.missingPages[al.ID] {
				continue
			}
			artist, _ := trackMatcher.MatchArtistSets(al.Artists, toMatchArtists(albumArtistRefs(a)))
			same, _, _ := matchAlbumNameSimilarity(a.Name, al.Name)
			if artist || same && q == a.Name && (exclude == "" || sharedReleaseTitle(a.Name, al.Name)) {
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
		if page := p.splitConcert(origin, ids, exclude); page != nil {
			return page, true
		}
	}
	return nil, seen
}

func (p *sourceRecallProvider) allows(c trackmatch.Candidate) bool {
	if p.link != nil && p.link.listeningID != "" {
		return c.Track.ID == p.link.listeningID && c.Track.AlbumID == p.link.AlbumID
	}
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
	if p.edition != nil {
		if p.edition.proof == nil || v.Track.ID != p.edition.track.ID {
			v.Score.Confident = false
			v.Score.Ambiguous = v.Score.Ambiguous || p.competing
		}
		// Never let the adjusted score alone authorize a write.
		v.Score.TitleSim = 0
		v.Score.Path = "release-edition"
		return v
	}
	// An unavailable page or conflicting year can block verification
	// even when the search returned only one recording.
	if !p.allows(v) {
		v.Score.Confident = false
		if p.partial || p.failed || len(p.missingPages) > 0 {
			v.Score.Path = "release-incomplete"
		}
		v.Score.Ambiguous = v.Score.Ambiguous || p.competing
		return v
	}
	if p.link != nil && v.Track.AlbumID == p.link.AlbumID {
		if p.link.ListeningOnly && !v.Score.RecordingCode {
			// Require a separate catalog check before any playlist write.
			v.Score.Path, v.Score.TitleSim = "release-listening", 0
			return v
		}
		if original := p.original(v.Track); original != nil {
			if !p.catalog && p.link.numberedPair(p.target, original) {
				v.Score.Path, v.Score.TitleSim = "release-position", 0
				return v
			}
			if (!p.catalog || original == p.verified) && p.link.contextualPair(p.target, original) {
				// The match relies on release context. Withhold standalone title
				// evidence from consumers that require a safe playlist write.
				v.Score.Path = "release-context"
				v.Score.TitleSim = 0
				if !slices.Equal(v.Track.Artists, toMatchArtists(original.Artists)) {
					v.Score.ArtistRatio = 0
					v.Score.PrimaryHit = false
				}
				return v
			}
			if v.Track.Title != original.Title && p.link.Support[titleKey(p.target)].ConcertPair != "" {
				// Keep the raw title comparison for consumers that require an
				// independent title match, including playlist writes.
				v.Score.Path = "release-live"
				_, v.Score.TitleSim, _ = trackMatcher.MatchTitleSimilarity(p.target.Title, toMatchArtists(p.target.Artists), original.Title, toMatchArtists(original.Artists))
				return v
			}
			if !slices.Equal(v.Track.Artists, toMatchArtists(original.Artists)) {
				v.Score.Path = "release-credits"
				v.Score.ArtistRatio = 0
				v.Score.PrimaryHit = false
				return v
			}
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
		if t == nil || !p.accepts(t.ID) || p.target != nil && variantConflict(p.target.Title, t.Title) {
			continue
		}
		if p.link != nil && p.link.listeningID != "" && t.ID != p.link.listeningID {
			continue
		}
		if p.edition != nil && t != p.edition.track {
			continue
		}
		if p.target != nil && p.edition == nil && distinctScores(p.target.Album.Name, t.Album.Name) {
			continue
		}
		if p.link != nil && t.Album.ID != p.link.AlbumID {
			score, ok := trackMatcher.CompareFingerprints(trackMatcher.BuildFingerprint(toMatchTrack(p.target)), toMatchTrack(t), 0)
			if !ok || !score.RecordingCode {
				continue
			}
		}
		p.remember(t)
		out = append(out, p.rankingTrack(t))
	}
	return out
}
