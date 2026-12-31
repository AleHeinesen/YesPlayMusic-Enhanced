package online

import (
	"slices"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
)

// A catalog edit may reuse both pages, never the listening verdict. Bind
// the proof to the account-scoped input key and the two inspected snapshots.
type playlistReleaseProof struct {
	Origin, Destination string
	OriginID            string `json:",omitempty"`
}

func (proof playlistReleaseProof) current(c *Content, t *model.Track, target, album string) bool {
	p := sourceRecallProvider{c: c}
	id := t.Album.ID
	if id == "" {
		id = proof.OriginID
	}
	a, b := p.cachedPage(t.Source, id), p.cachedPage(target, album)
	return a != nil && b != nil && releaseDigest(a) == proof.Origin && releaseDigest(b) == proof.Destination
}

// A compact queue entry may omit positions. If present, they must agree
// with the original native row before any cross-catalog adjustments.
func releaseRow(page *model.AlbumPage, t *model.Track) *model.Track {
	if !validPage(page, t.Source, t.Album.ID) || t.ID == "" || (t.Year != 0 && t.Year != page.Album.Year) ||
		(t.Album.Name != "" && normMatchText(t.Album.Name) != normMatchText(page.Album.Name)) {
		return nil
	}
	ref := model.PlaylistRef(t.Source, t.ID)
	var found *model.Track
	for _, row := range page.Tracks {
		if row == nil || model.PlaylistRef(row.Source, row.ID) != ref {
			continue
		}
		if found != nil || row.Source != t.Source || row.Album.ID != t.Album.ID || row.Title != t.Title ||
			!slices.Equal(toMatchArtists(row.Artists), toMatchArtists(t.Artists)) ||
			!closeDuration(row.Duration, t.Duration) || !closeRecording(row, t) ||
			(t.Number > 0 && t.Number != row.Number) || (t.Disc > 0 && t.Disc != row.Disc) ||
			(t.ISRC != "" && t.ISRC != row.ISRC) || (row.Year != 0 && row.Year != page.Album.Year) {
			return nil
		}
		found = row
	}
	return found
}

// At least one neighbor must be an independent release anchor. A vocal
// and an instrumental can share a title key. In that case require the full,
// unmodified title of the other neighbor to be unique on both pages.
func (r *releaseLink) localizedNeighbors(a, b *model.AlbumPage, x, y *model.Track) bool {
	i, j := slices.Index(a.Tracks, x), slices.Index(b.Tracks, y)
	if i <= 0 || j <= 0 || i+1 >= len(a.Tracks) || j+1 >= len(b.Tracks) {
		return false
	}
	anchored := false
	for _, offset := range []int{-1, 1} {
		left, right := a.Tracks[i+offset], b.Tracks[j+offset]
		if left == nil || right == nil || left.Title == "" || left.ID == "" || right.ID == "" || left.Album.ID != a.Album.ID || right.Album.ID != b.Album.ID || titleKey(left) != titleKey(right) {
			return false
		}
		if _, ok := r.Support[titleKey(left)]; ok {
			anchored = true
			continue
		}
		if left.Title != right.Title || !closeRecording(left, right) || (left.Duration-right.Duration).Abs() > 100*time.Millisecond {
			return false
		}
		for _, page := range []*model.AlbumPage{a, b} {
			count := 0
			for _, v := range page.Tracks {
				if v != nil && v.Title == left.Title {
					count++
				}
			}
			if count != 1 {
				return false
			}
		}
	}
	return anchored
}

// A one-off soloist cannot establish an artist alias. For already
// confident localized titles require a uniform owner on one side, a
// matching release date (allow one day for time zones) and both neighbors.
func (r *releaseLink) localizedSolo(a, b *model.AlbumPage, x, y *model.Track) bool {
	if len(r.Support) < 9 || (len(r.Support)-1)*5 < 4*(min(len(a.Tracks), len(b.Tracks))-1) ||
		x.Title != y.Title || a.Album.Name != b.Album.Name || len(x.Artists) != 1 || len(y.Artists) != 1 ||
		!compatibleCredits(x, y) || !closeRecording(x, y) || (x.Duration-y.Duration).Abs() > 100*time.Millisecond {
		return false
	}
	start, e := time.Parse(time.DateOnly, a.Album.Released)
	end, f := time.Parse(time.DateOnly, b.Album.Released)
	if e != nil || f != nil || start.Sub(end).Abs() > 24*time.Hour {
		return false
	}
	if !r.localizedNeighbors(a, b, x, y) {
		return false
	}
	return r.individualCredits(a, b, uniqueTracks(b)) != nil || r.individualCredits(b, a, uniqueTracks(a)) != nil
}

// Rebuild support excluding the current title. Reject any competing
// confident row, including identical titles with distinct native IDs.
func uniqueReleaseRow(a, b *model.AlbumPage, x *model.Track) *model.Track {
	ev := compareRelease(a, b, titleKey(x))
	if ev.page == nil || !ev.link.supports(x) {
		return nil
	}
	p := sourceRecallProvider{target: x, link: &ev.link}
	input := toMatchTrack(x)
	candidates := p.matchingRows(b.Tracks)
	rows := trackMatcher.RankCandidates(input, candidates, 1)
	if len(rows) == 0 {
		return nil
	}
	best := p.review(rows[0])
	if !best.Score.Confident || best.Score.Ambiguous {
		return nil
	}
	// Ranking can suppress other confident rows outside the winning margin.
	fp := trackMatcher.BuildFingerprint(input)
	for _, candidate := range candidates {
		if candidate.ID != best.Track.ID {
			if sc, ok := trackMatcher.CompareFingerprints(fp, candidate, 0); ok && sc.Confident {
				return nil
			}
		}
	}
	y := p.original(best.Track)
	if y == nil || y.Source != b.Album.Source || y.Album.ID != b.Album.ID || !closeDuration(x.Duration, y.Duration) || releaseRow(b, y) != y {
		return nil
	}
	// A numbering convention inferred from sibling tracks can help
	// playback, but a conflicting explicit disc cannot authorize a write.
	if x.Disc > 0 && y.Disc > 0 && x.Disc != y.Disc {
		return nil
	}
	switch best.Score.Path {
	case "release-context", "release-credits", "release-live":
	case "localized":
		if !ev.link.localizedSolo(a, b, x, y) {
			return nil
		}
	default:
		// A translated annotation alone can push an otherwise exact pair
		// below the standalone threshold. compareRelease requires at least
		// three examples of the same convention before counting this row.
		if !ev.link.Support[titleKey(x)].Credit || best.Score.ArtistRatio != 1 ||
			translatedLabel.MatchString(x.Title) == translatedLabel.MatchString(y.Title) ||
			normMatchText(releaseTitle(x.Title)) != normMatchText(releaseTitle(y.Title)) ||
			!compatibleCredits(x, y) || !closeRecording(x, y) {
			return nil
		}
	}
	return y
}

func (p *sourceRecallProvider) verifyPlaylistRelease(page *model.AlbumPage) *model.Track {
	if !p.catalog || p.observe != nil || p.link == nil || p.partial || p.failed || p.limited || p.exhausted || p.origin == nil ||
		!validPage(page, p.src.ID(), p.link.AlbumID) || !p.accepts(page.Album.ID) || !p.link.supports(p.target) {
		return nil
	}
	a := p.origin
	k := titleKey(p.target)
	support, ok := p.link.Support[k]
	if p.link.Context[k] == "" && support.CreditPair == "" && support.ConcertPair == "" && p.link.Affiliations[fullCreditTitle(p.target.Title)] == "" {
		if !ok {
			return nil
		}
		// Leave ordinary matches on the direct, inexpensive path.
		y := uniqueTracks(page)[k]
		if y == nil {
			return nil
		}
		if support.Credit {
			if translatedLabel.MatchString(p.target.Title) == translatedLabel.MatchString(y.Title) {
				return nil
			}
		} else if p.target.Title != y.Title || len(p.target.Artists) != 1 || len(y.Artists) != 1 {
			return nil
		}
	}
	if a.Album.Year == 0 || a.Album.Year != page.Album.Year || releaseDigest(a) != p.link.OriginDigest || releaseDigest(page) != p.link.TargetDigest {
		return nil
	}
	x := releaseRow(a, p.target)
	if x == nil {
		return nil
	}
	y := uniqueReleaseRow(a, page, x)
	if y == nil || !p.accepts(y.ID) || uniqueReleaseRow(page, a, y) != x {
		return nil
	}
	return y
}
