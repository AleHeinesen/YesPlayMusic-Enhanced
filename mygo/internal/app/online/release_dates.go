package online

import (
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
)

// Catalogs sometimes date the same track list months apart. Keep the
// ordinary release and write rules intact. For listening, require two
// complete, ordered lists of distinct recordings and a native source row.
func shiftedRelease(origin, other *model.AlbumPage, target *model.Track) releaseEvidence {
	a, b := origin.Album, other.Album
	n := len(origin.Tracks)
	if n < 8 || n != len(other.Tracks) || a.Count != n || b.Count != n ||
		a.Name == "" || normMatchText(a.Name) != normMatchText(b.Name) ||
		scoreVariant.MatchString(a.Name) || scoreVariant.MatchString(b.Name) ||
		concertName.MatchString(a.Name) || concertName.MatchString(b.Name) ||
		a.ContentRating != b.ContentRating || releaseRow(origin, target) == nil {
		return releaseEvidence{}
	}
	x, errA := time.Parse(time.DateOnly, a.Released)
	y, errB := time.Parse(time.DateOnly, b.Released)
	if errA != nil || errB != nil || x.Year() != a.Year || y.Year() != b.Year ||
		yearsApart(a.Year, b.Year) || x.Sub(y).Abs() > 366*24*time.Hour {
		return releaseEvidence{}
	}
	if ok, ratio := matchArtistSets(albumArtistRefs(a), albumArtistRefs(b)); !ok || ratio != 1 {
		return releaseEvidence{}
	}

	support := make(map[string]trackSupport, n)
	left, right := make(map[model.TrackRef]bool, n), make(map[model.TrackRef]bool, n)
	unique := func(seen map[model.TrackRef]bool, album *model.Album, t *model.Track) bool {
		if t == nil || t.Source != album.Source || t.ID == "" || t.Album.ID != album.ID || t.Year != 0 && t.Year != album.Year {
			return false
		}
		ref := model.PlaylistRef(t.Source, t.ID)
		if seen[ref] {
			return false
		}
		seen[ref] = true
		return true
	}
	for i, u := range origin.Tracks {
		v := other.Tracks[i]
		if !unique(left, a, u) || !unique(right, b, v) || !compatibleCredits(u, v) || !closeDuration(u.Duration, v.Duration) ||
			normMatchText(u.Title) != normMatchText(v.Title) || !closeRecording(u, v) {
			return releaseEvidence{}
		}
		key := titleKey(u)
		if key == "" || support[key].Credit || key != titleKey(v) {
			return releaseEvidence{}
		}
		if ok, ratio := matchArtistSets(u.Artists, v.Artists); !ok || ratio != 1 {
			return releaseEvidence{}
		}
		support[key] = trackSupport{Credit: true}
	}
	link := releaseLink{AlbumID: b.ID, Year: b.Year, Support: support, AlbumCredit: true, ListeningOnly: true, Required: n - 1,
		OriginName: normMatchText(a.Name), OriginYear: a.Year, OriginDigest: releaseDigest(origin), TargetDigest: releaseDigest(other)}
	return releaseEvidence{other, link, n - 1}
}
