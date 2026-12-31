package online

import (
	"cmp"
	"regexp"
	"strings"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"golang.org/x/text/unicode/norm"
)

var (
	hanTitle        = regexp.MustCompile(`^[\p{Han}]{2,40}$`)
	kanaSubtitle    = regexp.MustCompile(`^([\p{Han}]{2,40})\s*\(([\p{Han}\p{Hiragana}\p{Katakana}ー・ 　]{2,48})\)$`)
	versionSubtitle = regexp.MustCompile(`日本語|中国語|カバー|アレンジ|アコースティック|カラオケ|インスト|バージョン|ピアノ|ショート|ソロ|デュエット|オルゴール|リプライズ`)
	backingTrack    = regexp.MustCompile(`(?i)\s*\((伴奏|instrumental|inst\.?)\)$`)
)

func bilingualTitle(s string) (name, gloss string) {
	s = strings.TrimSpace(norm.NFKC.String(s))
	m := kanaSubtitle.FindStringSubmatch(s)
	if m == nil || !kanaBody.MatchString(m[2]) || editionLabel.MatchString(m[2]) || scoreVariant.MatchString(m[2]) || versionSubtitle.MatchString(m[2]) {
		return s, ""
	}
	return m[1], m[2]
}

// A catalog may append backing tracks with the same running time and
// translated title. Keep them out of the vocal index, including its votes.
func vocalRows(p *model.AlbumPage) []*model.Track {
	if p.Album.Count != len(p.Tracks) {
		return nil
	}
	var out []*model.Track
	ids := map[model.TrackRef]bool{}
	for _, v := range p.Tracks {
		if v == nil || v.ID == "" || v.Source != p.Album.Source || v.Album.ID != p.Album.ID || v.Year != 0 && v.Year != p.Album.Year {
			return nil
		}
		ref := model.PlaylistRef(v.Source, v.ID)
		if ids[ref] {
			return nil
		}
		ids[ref] = true
		if !backingTrack.MatchString(norm.NFKC.String(v.Title)) {
			out = append(out, v)
		}
	}
	return out
}

// Only reconcile bilingual subtitles inside full, ordered vocal lists.
// Each native title remains visible. This cannot authorize a playlist edit.
func bilingualRelease(a, b *model.AlbumPage, t *model.Track) releaseEvidence {
	if t == nil || !sameScoreDate(a.Album, b.Album) || a.Album.Name == "" || normMatchText(a.Album.Name) != normMatchText(b.Album.Name) ||
		a.Album.ContentRating != b.Album.ContentRating || scoreVariant.MatchString(a.Album.Name) || scoreVariant.MatchString(b.Album.Name) ||
		concertName.MatchString(a.Album.Name) || concertName.MatchString(b.Album.Name) ||
		!kanaBody.MatchString(t.Title) && !hanTitle.MatchString(t.Title) {
		return releaseEvidence{}
	}
	x := releaseRow(a, t)
	if x == nil {
		return releaseEvidence{}
	}
	left, right := vocalRows(a), vocalRows(b)
	if len(left) < 4 || len(left) != len(right) {
		return releaseEvidence{}
	}
	link := releaseLink{
		AlbumID: b.Album.ID, Year: b.Album.Year, OriginYear: a.Album.Year, OriginName: normMatchText(a.Album.Name),
		ListeningOnly: true, Required: len(left) - 1, Support: map[string]trackSupport{}, Context: map[string]string{},
	}
	seen := map[string]bool{}
	glosses := map[string]bool{}
	for i, u := range left {
		v := right[i]
		m, g := bilingualTitle(u.Title)
		n, h := bilingualTitle(v.Title)
		if m == "" || m != n || seen[m] || g != "" && h != "" && g != h || !closeDuration(u.Duration, v.Duration) || !compatibleCredits(u, v) || variantConflict(u.Title, v.Title) {
			return releaseEvidence{}
		}
		seen[m] = true
		if ok, r := matchArtistSets(u.Artists, v.Artists); !ok || r != 1 {
			return releaseEvidence{}
		}
		copyU, copyV := *u, *v
		copyU.Title, copyV.Title = m, n
		if !closeRecording(&copyU, &copyV) {
			return releaseEvidence{}
		}
		k := titleKey(u)
		if k == "" || link.Support[k].Credit {
			return releaseEvidence{}
		}
		link.Support[k] = trackSupport{Credit: true}
		if label := cmp.Or(g, h); label != "" {
			if glosses[label] {
				return releaseEvidence{}
			}
			glosses[label] = true
		}
		if g != h && u == x {
			if !plainTitle(u) || !plainTitle(v) {
				return releaseEvidence{}
			}
			link.Context[k] = contextPairKey(t, v)
		}
	}
	// Three other titles must independently demonstrate bilingual naming.
	if len(glosses) < 4 || len(link.Context) == 0 {
		return releaseEvidence{}
	}
	link.OriginDigest, link.TargetDigest = releaseDigest(a), releaseDigest(b)
	return releaseEvidence{b, link, link.Required}
}
