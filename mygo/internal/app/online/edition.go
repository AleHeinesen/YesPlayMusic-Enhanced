package online

import (
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
	"golang.org/x/text/unicode/norm"
)

// Search the edition before the individual cue. Soundtrack samplers often
// reuse titles and credits from the full score, sometimes with different cuts.
var (
	cuePunctuation     = strings.NewReplacer(" ", "", "“", "", "”", "", "\"", "")
	scoreSeries        = regexp.MustCompile(`(?i)(?:sound\s*(?:selection|track)|サウンド(?:セレクション|[・ ]?トラック)|原[声聲](?:带|帶|集)|音[乐樂][选選]集)\s*$`)
	scoreGloss         = regexp.MustCompile(`^([\p{Latin}][\p{Latin}\p{M} 0-9.'’&-]+?)\s*[（(]([\p{Han}]{2,40})[）)]$`)
	scoreVariant       = regexp.MustCompile(`(?i)sound\s*selection|\b(?:sampler|live|concert|remix|remaster(?:ed)?|deluxe|highlights|best\s+of)\b|音[乐樂][选選]集|精[选選]|[现現][场場]|重[制製]|混音|演唱[会會]|音[乐樂][会會]|ライブ|コンサート|リマスター|リミックス`)
	scoreTranslation   = regexp.MustCompile(`\s*\([^()]{1,80}(?:原声集|原声带|音乐选集|原聲集|原聲帶|音樂選集)\)$`)
	repeatedTime       = regexp.MustCompile(`\s*\([\p{Latin}\p{Han} ]{2,36}\((昼|夜|朝|夕)\)\)`)
	instrumentalTag    = regexp.MustCompile(`(?i)\s*\(inst\.?\)$`)
	concertTranslation = regexp.MustCompile(`\s*\(《[^()]+》[^()]{0,12}现场版\)$`)
)

func scoreName(name string) string {
	s := scoreTranslation.ReplaceAllString(strings.TrimSpace(norm.NFKC.String(name)), "")
	if !scoreSeries.MatchString(s) || len([]rune(s)) < 12 {
		return ""
	}
	return strings.ReplaceAll(s, "サウンドセレクション", "SOUND SELECTION")
}

func distinctScores(a, b string) bool {
	if a == b || a == "" || b == "" {
		return false
	}
	x := scoreName(a)
	if x == "" {
		return false
	}
	y := scoreName(b)
	return y != "" && !strings.EqualFold(x, y)
}

// Only use a gloss for release alignment. compareRelease requires
// one-sided annotations to recur on multiple unique tracks.
func scoreCueKey(title, album string) string {
	if !strings.ContainsAny(title, "(（") {
		return title
	}
	m := scoreGloss.FindStringSubmatch(title)
	if m == nil || editionLabel.MatchString(m[2]) || scoreVariant.MatchString(m[2]) ||
		variantConflict(title, m[1]) || scoreName(album) == "" {
		return title
	}
	return m[1]
}

// Two different labels may be distinct movements, not translations.
func conflictingScoreGloss(a, b string) bool {
	if a == b || !strings.ContainsAny(a, "(（") || !strings.ContainsAny(b, "(（") {
		return false
	}
	x, y := scoreGloss.FindStringSubmatch(a), scoreGloss.FindStringSubmatch(b)
	return x != nil && y != nil && trackMatcher.NormalizeInput(x[2]) != trackMatcher.NormalizeInput(y[2])
}

// A different soundtrack title can be a translation. A sampler or a
// performance label still identifies a separate edition.
func translatedScoreCandidate(x, y *model.Track) bool {
	if !cueCompatible(x, y) || !closeDuration(x.Duration, y.Duration) {
		return false
	}
	left := scoreCueKey(strings.TrimSpace(x.Title), x.Album.Name)
	right := scoreCueKey(strings.TrimSpace(y.Title), y.Album.Name)
	if trackMatcher.NormalizeInput(left) != trackMatcher.NormalizeInput(right) {
		return false
	}
	a, b := scoreName(x.Album.Name), scoreName(y.Album.Name)
	if a == "" || b == "" || strings.EqualFold(a, b) || scoreVariant.MatchString(a) || scoreVariant.MatchString(b) {
		return false
	}
	ok, ratio := matchArtistSets(x.Artists, y.Artists)
	return ok && ratio == 1 && closeRecording(x, y)
}

// Only the unique native rows on the two inspected pages can override
// the name conflict. A later search hit cannot inherit this permission.
func (p *sourceRecallProvider) translatedScore(page *model.AlbumPage) *editionMatch {
	a, link, t := p.origin, p.link, p.target
	if a == nil || link == nil || t == nil || p.partial || p.failed || p.limited || p.exhausted || p.observe != nil {
		return nil
	}
	if page.Album.ID != link.AlbumID || !distinctScores(t.Album.Name, page.Album.Name) ||
		!sameScoreDate(a.Album, page.Album) || !link.supports(t) {
		return nil
	}
	key := titleKey(t)
	if !link.Support[key].Credit {
		return nil
	}
	x, y := releaseRow(a, t), uniqueTracks(page)[key]
	if x == nil || y == nil || !p.accepts(y.ID) || releaseRow(page, y) != y ||
		!translatedScoreCandidate(t, y) || !cueCompatible(x, y) || !closeDuration(x.Duration, y.Duration) {
		return nil
	}
	return &editionMatch{track: y, proof: &playlistReleaseProof{Origin: link.OriginDigest, Destination: link.TargetDigest}}
}

// Keep the original performance and time labels. Only remove a repeated
// translated time label when the very same label survives outside it.
func cueTitle(name string) string {
	s := norm.NFKC.String(name)
	s = instrumentalTag.ReplaceAllString(s, "")
	if concertLabel.MatchString(s) {
		s = concertTranslation.ReplaceAllString(s, "")
	}
	if kanaBody.MatchString(s) {
		if m := repeatedTime.FindStringSubmatch(s); len(m) > 0 {
			rest := strings.Replace(s, m[0], "", 1)
			if strings.Contains(rest, "("+m[1]+")") && !editionLabel.MatchString(m[0]) {
				s = rest
			}
		}
		s = translatedLabel.ReplaceAllStringFunc(s, func(label string) string {
			if editionLabel.MatchString(label) || sectionLabel.MatchString(label) || excerptLabel.MatchString(label) {
				return label
			}
			return ""
		})
	}
	return strings.ToLower(cuePunctuation.Replace(s))
}

func cueIndex(page *model.AlbumPage) map[string]*model.Track {
	rows := map[string]*model.Track{}
	for _, r := range page.Tracks {
		if r == nil || r.Source != page.Album.Source || r.ID == "" || r.Album.ID != page.Album.ID || r.Duration <= 0 || r.Year != 0 && r.Year != page.Album.Year {
			continue
		}
		k := cueTitle(r.Title)
		if k == "" {
			continue
		}
		if old, seen := rows[k]; seen {
			// Two catalog rows can represent the same cloud file, with different credits.
			if old == nil || model.PlaylistRef(old.Source, old.ID) != model.PlaylistRef(r.Source, r.ID) || old.Duration != r.Duration || old.Title != r.Title {
				rows[k] = nil
				continue
			}
			if len(old.Artists) >= len(r.Artists) {
				continue
			}
		}
		rows[k] = r
	}
	return rows
}

func sameScoreDate(a, b *model.Album) bool {
	if a.Year <= 0 || a.Year != b.Year {
		return false
	}
	x, e := time.Parse(time.DateOnly, a.Released)
	y, f := time.Parse(time.DateOnly, b.Released)
	return e == nil && f == nil && x.Sub(y).Abs() <= 24*time.Hour
}

func cueCompatible(x, y *model.Track) bool {
	return x != nil && y != nil && len(x.Artists) > 0 && len(y.Artists) > 0 &&
		!variantConflict(x.Title, y.Title) && x.ContentRating == y.ContentRating &&
		(x.ISRC == "" || y.ISRC == "" || strings.EqualFold(x.ISRC, y.ISRC)) &&
		(x.Disc == 0 || y.Disc == 0 || x.Disc == y.Disc)
}

// A recurring composer credit alone is insufficient on an unnumbered
// release. Require an adjacent, independently aligned title as well.
func cueNeighbors(a, b *model.AlbumPage, x, y *model.Track) bool {
	i, j := slices.Index(a.Tracks, x), slices.Index(b.Tracks, y)
	for _, d := range []int{-1, 1} {
		if i+d < 0 || j+d < 0 || i+d >= len(a.Tracks) || j+d >= len(b.Tracks) {
			continue
		}
		u, v := a.Tracks[i+d], b.Tracks[j+d]
		if cueCompatible(u, v) && cueTitle(u.Title) == cueTitle(v.Title) && cueTitle(u.Title) != cueTitle(x.Title) && closeDuration(u.Duration, v.Duration) {
			return true
		}
	}
	return false
}

// Require independent overlap on the same dated edition in both directions.
// A title that occurs under two distinct IDs in either listing cannot win.
// Integer-second catalogs lose subsecond precision. Do not relax timing
// for unrelated titles or let the cue under test count as an anchor.
func editionPair(a, b *model.AlbumPage, input *model.Track) (*model.Track, bool) {
	name := scoreName(a.Album.Name)
	if name == "" || !strings.EqualFold(name, scoreName(b.Album.Name)) || !sameScoreDate(a.Album, b.Album) {
		return nil, false
	}
	l, r := cueIndex(a), cueIndex(b)
	key := cueTitle(input.Title)
	x, y := l[key], r[key]
	if !cueCompatible(x, y) || model.PlaylistRef(input.Source, input.ID) != model.PlaylistRef(x.Source, x.ID) ||
		input.Album.ID != "" && input.Album.ID != a.Album.ID || input.Album.Name != "" && !strings.EqualFold(scoreName(input.Album.Name), name) ||
		input.Year != 0 && input.Year != a.Album.Year || input.Number > 0 && input.Number != x.Number || input.Disc > 0 && input.Disc != x.Disc ||
		!closeDuration(input.Duration, x.Duration) || !cueCompatible(input, x) || input.ISRC != "" && x.ISRC != input.ISRC {
		return nil, false
	}
	if instrumentalTag.MatchString(input.Title) != instrumentalTag.MatchString(x.Title) || !slices.Equal(toMatchArtists(input.Artists), toMatchArtists(x.Artists)) && input.Album.ID != "" {
		return nil, false
	}
	anchors, overlap, tagged, offsets, uniform := 0, 0, 0, 0, 0
	outliers := 0
	delta := x.Number - y.Number
	first := slices.Index(a.Tracks, x) == 0 && slices.Index(b.Tracks, y) == 0
	var recurringX, recurringY int
	for k, u := range l {
		v := r[k]
		if k == key || !cueCompatible(u, v) || !closeDuration(u.Duration, v.Duration) {
			continue
		}
		anchors++
		if ok, _ := matchArtistSets(u.Artists, v.Artists); ok {
			overlap++
		}
		if instrumentalTag.MatchString(u.Title) == instrumentalTag.MatchString(x.Title) && instrumentalTag.MatchString(v.Title) == instrumentalTag.MatchString(y.Title) {
			tagged++
		}
		if slices.Equal(toMatchArtists(u.Artists), toMatchArtists(x.Artists)) {
			recurringX++
		}
		if slices.Equal(toMatchArtists(v.Artists), toMatchArtists(y.Artists)) {
			recurringY++
		}
		if len(x.Artists) == 2 && slices.Equal(toMatchArtists(u.Artists), toMatchArtists(x.Artists)) || len(y.Artists) == 2 && slices.Equal(toMatchArtists(v.Artists), toMatchArtists(y.Artists)) {
			uniform++
		}
		if x.Number > 0 && y.Number > 0 && u.Number > 0 && v.Number > 0 && u.Disc == x.Disc && v.Disc == y.Disc {
			if u.Number-v.Number != delta {
				outliers++
				continue
			}
			offsets++
		}
	}
	if anchors < 6 || anchors*2 < min(len(l), len(r))-1 || overlap < 4 || overlap*3 < anchors ||
		x.Number > 0 && y.Number > 0 && delta != 0 && (offsets < 3 || x.Disc == y.Disc || outliers*9 > offsets) {
		return nil, false
	}
	// An isolated instrumental tag may indicate an entirely different version.
	if instrumentalTag.MatchString(x.Title) != instrumentalTag.MatchString(y.Title) && tagged < 2 {
		return nil, false
	}
	ok, ratio := matchArtistSets(x.Artists, y.Artists)
	diff := (x.Duration - y.Duration).Abs()
	if !ok {
		if !knownCredit(x.ArtistNames()) || !knownCredit(y.ArtistNames()) {
			return nil, false
		}
		// A different composer credit is admissible only if both credits recur
		// throughout the album, or a uniform joint credit masks a concert soloist.
		recurring := recurringX >= 3 && recurringY >= 3 && len(x.Artists) == 1 && len(y.Artists) == 1 && ((x.Number > 0 && y.Number > 0 && offsets >= 3) || cueNeighbors(a, b, x, y))
		solo := uniform >= 6 && concertLabel.MatchString(x.Title) && concertLabel.MatchString(y.Title) && len(x.Artists)+len(y.Artists) == 3
		if !(recurring || solo) || !closeDuration(x.Duration, y.Duration) {
			return nil, false
		}
	} else if ratio < 1 && (uniform < 6 || len(x.Artists)+len(y.Artists) != 3) {
		return nil, false
	}
	if diff > time.Second {
		// A catalog may truncate to whole seconds on top of a small
		// encoding offset. Require an exact cue and an aligned neighbor.
		shorter := min(x.Duration, y.Duration)
		truncated := shorter%time.Second == 0 && closeDuration(x.Duration, y.Duration) &&
			x.Title == y.Title && ok && ratio == 1 && cueNeighbors(a, b, x, y)
		opening := first && ok && diff <= 1500*time.Millisecond && shorter > time.Minute
		if !truncated && !opening {
			return y, false
		}
	}
	return y, true
}

// The source can lose its album ID on import. Only a lookup of the same
// native file can restore that information. Never infer it from the title.
func (p *sourceRecallProvider) cueOrigin() string {
	t := p.target
	if t.Album.ID != "" {
		return t.Album.ID
	}
	if t.Source != "kugou-lite" || !strings.Contains(t.ID, "|0|") || len(model.PlaylistRef(t.Source, t.ID).ID) != 32 {
		return ""
	}
	key := p.c.matchSpace(t.Source, t.Source, "") + "file-album/" + inputKey(t)
	if id, ok := peekMatch[string](p.c.Data, key, identityPolicy); ok {
		return *id
	}
	back := sourceRecallProvider{src: p.c.Plugin(t.Source), c: p.c, space: key + "/", ctx: p.ctx, remaining: 1}
	if back.src == nil || !back.src.Can(plugin.OpSearch) || !p.permitCall() {
		return ""
	}
	q := strings.NewReplacer("\"", "", "“", "", "”", "").Replace(t.Title)
	res, err := back.search(q, model.SearchTracks, 0)
	if err != nil || res == nil || res.Partial {
		return ""
	}
	found := ""
	for _, x := range res.Tracks {
		if x == nil || x.Album.ID == "" || scoreName(x.Album.Name) == "" || cueTitle(t.Title) != cueTitle(x.Title) || !closeDuration(t.Duration, x.Duration) || model.PlaylistRef(t.Source, t.ID) != model.PlaylistRef(x.Source, x.ID) {
			continue
		}
		if found != "" && found != x.Album.ID {
			return ""
		}
		found = x.Album.ID
	}
	if found != "" {
		matchStore(p.c.Data, key, identityPolicy, found, p.gen)
	}
	return found
}

type editionMatch struct {
	track *model.Track
	proof *playlistReleaseProof
}

// Cache only the candidates for a particular release, never a decision for
// every song on it. Split listings can contain different subsets of cues.
func (p *sourceRecallProvider) editionAlbums(name string, origin *model.Album) []string {
	suffix := "editions/" + matchDigest([]string{origin.ID, name, origin.Released})
	key := p.space + suffix
	if p.provider != "" {
		// Reuse single-provider playback pages only in their own catalog.
		if ids, ok := peekMatch[[]string](p.c.Data, p.c.matchSpace(p.src.ID(), p.target.Source, "")+suffix, identityPolicy); ok && len(*ids) > 0 && !slices.ContainsFunc(*ids, func(id string) bool { return !p.accepts(id) }) {
			return *ids
		}
	}
	if ids, ok := peekMatch[[]string](p.c.Data, key, identityPolicy); ok {
		return *ids
	}
	albums, err := p.SearchAlbums(name)
	if err != nil || p.partial {
		return nil
	}
	var ids []string
	for _, a := range albums {
		if strings.EqualFold(name, scoreName(a.Name)) && (a.Year == 0 || origin.Year == a.Year) && !slices.Contains(ids, a.ID) {
			ids = append(ids, a.ID)
		}
	}
	if len(ids) > 0 && len(ids) <= 3 {
		matchStore(p.c.Data, key, identityPolicy, ids, p.gen)
	}
	return ids
}

func (p *sourceRecallProvider) resolveEdition() *editionMatch {
	t := p.target
	if p.c == nil || p.c.Plugin == nil || p.observe != nil || p.checked || p.partial || p.remaining < 3 || t == nil || t.Duration <= 0 || !p.src.Can(plugin.OpAlbum) {
		return nil
	}
	if scoreName(t.Album.Name) == "" && (t.Album.Name != "" || t.Album.ID != "" || !kanaBody.MatchString(t.Title)) {
		return nil
	}
	src := p.c.Plugin(t.Source)
	if src == nil || !src.Can(plugin.OpAlbum) {
		return nil
	}
	id := p.cueOrigin()
	if id == "" {
		return nil
	}
	a := p.releasePage(src, id)
	if a == nil || len(a.Tracks) < 8 || a.Album.Released == "" {
		return nil
	}
	name := scoreName(a.Album.Name)
	if name == "" {
		return nil
	}
	ids := p.editionAlbums(name, a.Album)
	if len(ids) == 0 {
		return nil
	}
	// A title search may expose just one of several same-date editions.
	// Keep that ambiguity through fallback unless an independent release
	// check or a recording code establishes the correct row.
	if len(ids) > 1 {
		p.uncertain, p.competing = true, true
	}
	if len(ids) > 3 {
		return nil
	}
	var best *editionMatch
	var hint *model.Track
	for _, id := range ids {
		if !p.accepts(id) {
			continue
		}
		b := p.releasePage(p.src, id)
		if b == nil {
			return nil
		}
		y, ok := editionPair(a, b, t)
		if y == nil && len(ids) == 1 && sameScoreDate(a.Album, b.Album) && strings.EqualFold(name, scoreName(b.Album.Name)) {
			// A sibling with a different duration can be shown for manual review.
			// Do not fall back to a different album just because it scores higher.
			if other := cueIndex(b)[cueTitle(t.Title)]; cueCompatible(t, other) && p.accepts(other.ID) && (other.Duration-t.Duration).Abs() <= 4*time.Second {
				hint = other
			}
			// Retain the independently established link for spelling variants and
			// other tracks that can be resolved without another search.
			if ev := compareRelease(a, b, titleKey(t)); ev.page != nil && ev.link.supports(t) {
				p.origin = a
				p.link = &ev.link
				p.warm = b
				p.checked = true
				matchStore(p.c.Data, p.releaseKey(), identityPolicy, p.link, p.gen)
				return nil
			}
		}
		if y == nil || !p.accepts(y.ID) {
			continue
		}
		var proof *playlistReleaseProof
		if ok {
			back, confirmed := editionPair(b, a, y)
			if !confirmed || model.PlaylistRef(back.Source, back.ID) != model.PlaylistRef(t.Source, t.ID) {
				continue
			}
			proof = &playlistReleaseProof{OriginID: a.Album.ID, Origin: releaseDigest(a), Destination: releaseDigest(b)}
		}
		if best != nil {
			if model.PlaylistRef(best.track.Source, best.track.ID) != model.PlaylistRef(y.Source, y.ID) {
				p.uncertain, p.competing = true, true
				return nil
			}
			continue
		}
		best = &editionMatch{y, proof}
	}
	if p.partial || p.failed || p.limited || p.exhausted || p.ctx.Err() != nil || p.space != p.c.matchSpace(p.src.ID(), t.Source, p.provider) {
		return nil
	}
	if best == nil && hint != nil {
		return &editionMatch{track: hint}
	}
	return best
}
