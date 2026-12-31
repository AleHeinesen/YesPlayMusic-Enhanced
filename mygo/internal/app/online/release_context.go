package online

import (
	"slices"
	"strings"
	"unicode"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
)

// Bind an exception to two catalog rows, not to an artist name or to a
// spelling shared by other albums. Check timing again on playback because
// compact rows can round the duration to whole seconds.
func contextPairKey(x, y *model.Track) string {
	return matchDigest([]any{releaseCreditKey(x, y), x.Title, y.Title, x.Disc, y.Disc, x.Number, y.Number, x.ISRC, y.ISRC, x.ContentRating, y.ContentRating})
}

func (r *releaseLink) contextualPair(x, y *model.Track) bool {
	if len(r.Context) == 0 || x.ID == "" || y.ID == "" || !closeDuration(x.Duration, y.Duration) ||
		x.Year != 0 && x.Year != r.OriginYear || y.Year != 0 && y.Year != r.Year {
		return false
	}
	pair := r.Context[titleKey(x)]
	return pair != "" && pair == contextPairKey(x, y)
}

// A typo can nominate a row only between the same two independently
// verified neighbors. Do not change digits, version labels or short titles.
func spellingVariant(a, b string) bool {
	x, y := []rune(strings.ToLower(a)), []rune(strings.ToLower(b))
	if len(x) < 7 || len(x) != len(y) || len(x) > 160 {
		return false
	}
	changed := false
	for i, r := range x {
		if r == y[i] {
			continue
		}
		if changed || i == len(x)-1 || !unicode.IsLetter(r) || !unicode.IsLetter(y[i]) || unicode.Is(unicode.Han, r) != unicode.Is(unicode.Han, y[i]) {
			return false
		}
		// Preserve standalone part labels, such as "Part A" and "Part B".
		if (i == 0 || !unicode.IsLetter(x[i-1])) && !unicode.IsLetter(x[i+1]) {
			return false
		}
		changed = true
	}
	return changed
}

func onlySpellingVariant(x *model.Track, page *model.AlbumPage) *model.Track {
	var found *model.Track
	for _, v := range page.Tracks {
		if v == nil || !spellingVariant(x.Title, v.Title) {
			continue
		}
		if found != nil {
			return nil
		}
		found = v
	}
	return found
}

func (r *releaseLink) neighbors(page *model.AlbumPage, row *model.Track) [2]string {
	i := slices.Index(page.Tracks, row)
	if i <= 0 || i+1 >= len(page.Tracks) || page.Tracks[i-1] == nil || page.Tracks[i+1] == nil {
		return [2]string{}
	}
	pair := [2]string{titleKey(page.Tracks[i-1]), titleKey(page.Tracks[i+1])}
	for _, k := range pair {
		if _, ok := r.Support[k]; !ok {
			return [2]string{}
		}
	}
	return pair
}

// Some platforms assign one album owner to every track. Require that
// owner in both album credits, several matching solo credits and repeated
// independent examples of the other platform's per-track attribution.
func (r *releaseLink) individualCredits(flat, detail *model.AlbumPage, rows map[string]*model.Track) map[string]int {
	a, b := albumArtistRefs(flat.Album), albumArtistRefs(detail.Album)
	if len(a) != 1 || len(b) < 2 || !knownCredit(a[0].Name) || !slices.ContainsFunc(b, func(v model.ArtistRef) bool { return matchSingleArtistName(v.Name, a[0].Name) }) {
		return nil
	}
	for _, v := range flat.Tracks {
		if v == nil || len(v.Artists) != 1 || !matchSingleArtistName(v.Artists[0].Name, a[0].Name) {
			return nil
		}
	}
	credits := map[string]int{}
	common := 0
	for key, support := range r.Support {
		row := rows[key]
		if len(row.Artists) != 1 {
			continue
		}
		if support.Credit {
			common++
		}
		if knownCredit(row.Artists[0].Name) {
			credits[normMatchText(row.Artists[0].Name)]++
		}
	}
	if common < 3 {
		return nil
	}
	return credits
}

// Every contributor must have independent solo credits on the release.
// An uncorroborated guest cannot inherit the other artist's evidence.
func supportedArtists(credits map[string]int, artists []model.ArtistRef) bool {
	if len(artists) == 0 {
		return false
	}
	for _, ar := range artists {
		if credits[normMatchText(ar.Name)] < 4 {
			return false
		}
	}
	return true
}

type discOffset struct {
	index, delta int
}

// Continuous numbering can accompany either an omitted disc or a
// zero-based disc index. For the latter, require agreement on disc one
// and the exact boundary established by the preceding disc lengths.
func (r *releaseLink) discOffsets(flat, discs map[string]*model.Track) map[int]discOffset {
	offsets := map[int]discOffset{}
	count, lengths := map[int]int{}, map[int]int{}
	for _, v := range discs {
		if v != nil && v.Disc > 0 {
			lengths[v.Disc] = max(lengths[v.Disc], v.Number)
		}
	}
	for k := range r.Support {
		x, y := flat[k], discs[k]
		if y.Disc < 1 || x.Number <= 0 || y.Number <= 0 {
			continue
		}
		offset := discOffset{x.Disc, x.Number - y.Number}
		if prev, ok := offsets[y.Disc]; ok && prev != offset {
			offset.delta = -1
		}
		offsets[y.Disc] = offset
		count[y.Disc]++
	}
	first := count[1] >= 4 && offsets[1] == (discOffset{})
	for disc, d := range offsets {
		if disc < 2 || count[disc] < 4 || d.delta <= 0 {
			delete(offsets, disc)
			continue
		}
		if d.index == 0 {
			continue
		}
		if !first || d.index != disc-1 {
			delete(offsets, disc)
			continue
		}
		total := 0
		for prev := 1; prev < disc; prev++ {
			if lengths[prev] <= 0 {
				total = -1
				break
			}
			total += lengths[prev]
		}
		if total != d.delta {
			delete(offsets, disc)
		}
	}
	return offsets
}

func flatPosition(flat, disc *model.Track, offsets map[int]discOffset) bool {
	d, ok := offsets[disc.Disc]
	return ok && d.index == 0 && flat.Disc == 0 && disc.Number > 0 && flat.Number-disc.Number == d.delta
}

// Index actual native rows by their disc-local position. Two tracks in
// one slot are not evidence for either recording. Keep title comparisons
// independent, including for subtitles and repeated cues.
func localSlots(page *model.AlbumPage, offsets map[int]discOffset) map[[2]int]*model.Track {
	slots := make(map[[2]int]*model.Track)
	for _, t := range page.Tracks {
		if t == nil || t.Disc <= 0 || t.Number <= 0 || t.ID == "" || t.Source != page.Album.Source || t.Album.ID != page.Album.ID {
			continue
		}
		slot := [2]int{t.Disc, t.Number}
		if offsets != nil {
			proof, ok := offsets[t.Disc+1]
			if !ok || proof.index != t.Disc || proof.delta >= t.Number {
				continue
			}
			slot = [2]int{t.Disc + 1, t.Number - proof.delta}
		}
		if _, exists := slots[slot]; exists {
			slots[slot] = nil
		} else {
			slots[slot] = t
		}
	}
	return slots
}

func (r *releaseLink) recordDiscPositions(flat, discs *model.AlbumPage, offsets map[int]discOffset, reverse bool) {
	if len(offsets) == 0 || !r.AlbumCredit || !sameScoreDate(flat.Album, discs.Album) {
		return
	}
	bySlot := localSlots(discs, nil)
	for slot, x := range localSlots(flat, offsets) {
		y := bySlot[slot]
		if x == nil || y == nil || !closeDuration(x.Duration, y.Duration) ||
			editionLabel.MatchString(x.Title) != editionLabel.MatchString(y.Title) ||
			conflictingScoreGloss(x.Title, y.Title) || variantConflict(x.Title, y.Title) {
			continue
		}
		if reverse {
			x, y = y, x
		}
		if r.Positions == nil {
			r.Positions = map[string]bool{}
		}
		r.Positions[contextPairKey(x, y)] = true
	}
}

func (r *releaseLink) numberedPair(x, y *model.Track) bool {
	return len(r.Positions) > 0 && x.Disc > 0 && y.Disc > 0 && x.Disc != y.Disc &&
		(x.Year == 0 || x.Year == r.OriginYear) && (y.Year == 0 || y.Year == r.Year) &&
		closeDuration(x.Duration, y.Duration) && r.Positions[contextPairKey(x, y)]
}

func plainTitle(t *model.Track) bool {
	f := trackMatcher.BuildFingerprint(toMatchTrack(t))
	return len(f.Qualifiers) == 0 && f.Edition == "" && f.Rating == "" && len(f.Guests) == 0 && len(f.TitleNums) == 0
}

func (r *releaseLink) spellingNeighbor(a, b *model.AlbumPage, left, right map[string]*model.Track, x *model.Track) *model.Track {
	neighbors := r.neighbors(a, x)
	if neighbors[0] == "" || !plainTitle(x) {
		return nil
	}
	y := onlySpellingVariant(x, b)
	if y == nil || right[titleKey(y)] != y || onlySpellingVariant(y, a) != x || neighbors != r.neighbors(b, y) || !plainTitle(y) {
		return nil
	}
	if _, exists := left[titleKey(y)]; exists {
		return nil
	}
	fixed := *y
	fixed.Title = x.Title
	if !closeRecording(x, &fixed) {
		return nil
	}
	return y
}

// Only strict, unmodified tracks vote for the release. Inferred pairs
// remain separate, including after reuse of the disk cache on another song.
func (r *releaseLink) recordContext(a, b *model.AlbumPage, left, right map[string]*model.Track) {
	// Even if the current row was a strict title match, the remaining
	// tracks must cover at least 80 percent of the smaller catalog.
	others := min(len(a.Tracks), len(b.Tracks)) - 1
	if len(r.Support) < 9 || (len(r.Support)-1)*5 < 4*others {
		return
	}
	if a.Album.Year == 0 || a.Album.Year != b.Album.Year || !sharedReleaseTitle(a.Album.Name, b.Album.Name) {
		return
	}
	// A short translated annotation can score lower than a longer one.
	// Require the same complete title after removing only a known annotation.
	if ok, sim, _ := matchAlbumNameSimilarity(a.Album.Name, b.Album.Name); !ok || sim < .9 &&
		(sim < .8 || normMatchText(releaseTitle(a.Album.Name)) != normMatchText(releaseTitle(b.Album.Name))) {
		return
	}
	forward, reverse := r.individualCredits(a, b, right), r.individualCredits(b, a, left)
	flatA, flatB := r.discOffsets(left, right), r.discOffsets(right, left)
	r.recordDiscPositions(a, b, flatA, false)
	r.recordDiscPositions(b, a, flatB, true)
	for k, x := range left {
		if x == nil {
			continue
		}
		y, exists := right[k]
		evidence, exact := r.Support[k]
		if !exact {
			// An existing exact title, even on a different version, rules out
			// spelling repair. Bound speculative work on large, sparse lists.
			if exists || len(left)-len(r.Support) > 32 || len(right)-len(r.Support) > 32 {
				continue
			}
			y = r.spellingNeighbor(a, b, left, right, x)
			if y == nil {
				continue
			}
			ok, ratio := matchArtistSets(x.Artists, y.Artists)
			evidence.Credit = ok && ratio == 1
		}
		if !closeDuration(x.Duration, y.Duration) {
			continue
		}
		if evidence.Credit && (len(x.Artists) > 1 || len(y.Artists) > 1) {
			ok, ratio := matchArtistSets(x.Artists, y.Artists)
			evidence.Credit = ok && ratio == 1
		}
		if !evidence.Credit && !supportedArtists(forward, y.Artists) && !supportedArtists(reverse, x.Artists) {
			continue
		}
		copyY := *y
		if x.Number > 0 && y.Number > 0 && x.Number != y.Number {
			if !flatPosition(x, y, flatA) && !flatPosition(y, x, flatB) {
				continue
			}
			copyY.Number = x.Number
		} else if exact && evidence.Credit {
			continue
		}
		if !compatibleCredits(x, &copyY) {
			continue
		}
		if r.Context == nil {
			r.Context = map[string]string{}
		}
		r.Context[k] = contextPairKey(x, y)
	}
}
