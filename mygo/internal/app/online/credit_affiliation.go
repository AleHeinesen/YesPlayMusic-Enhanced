package online

import (
	"slices"
	"strings"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
)

func taggedCredits(artists []model.ArtistRef) bool {
	return slices.ContainsFunc(artists, func(ar model.ArtistRef) bool { return strings.ContainsAny(ar.Name, "@＠") })
}

// Only reconcile "artist@team" inside a verified release, with the same
// team credited separately on both tracks. Preserve punctuation in actual
// names and require a one-to-one match, even if the credit order differs.
func affiliatedCredits(a, b []model.ArtistRef) bool {
	if len(a) < 2 || len(a) != len(b) || len(a) > 32 {
		return false
	}
	if !taggedCredits(a) && !taggedCredits(b) {
		return false
	}
	parse := func(artists []model.ArtistRef) map[string]string {
		names := make(map[string]string, len(artists))
		for _, ar := range artists {
			raw := strings.ToLower(strings.Join(strings.Fields(ar.Name), ""))
			person, team, hasTeam := strings.Cut(strings.ReplaceAll(raw, "＠", "@"), "@")
			if !knownCredit(person) || hasTeam && (!knownCredit(team) || strings.Contains(team, "@")) {
				return nil
			}
			if _, dup := names[person]; dup {
				return nil
			}
			names[person] = team
		}
		return names
	}
	left, right := parse(a), parse(b)
	if left == nil || right == nil {
		return false
	}
	changed := false
	for person, team := range left {
		other, ok := right[person]
		if !ok || team != "" && other != "" && team != other {
			return false
		}
		if team == "" {
			team = other
		}
		if team != "" {
			if owner, exists := left[team]; !exists || owner != "" || right[team] != "" {
				return false
			}
			changed = changed || left[person] != other
		}
	}
	return changed
}

// The ordinary title key omits edition labels. Keep them here so an
// instrumental and a vocal at the same duration cannot share a credit.
func fullCreditTitle(title string) string {
	title = strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(title), "（", "("), "）", ")")
	return expandLanguageVersion(strings.ReplaceAll(title, " (", "("))
}

func creditRows(page *model.AlbumPage) map[string]*model.Track {
	rows := make(map[string]*model.Track, len(page.Tracks))
	for _, t := range page.Tracks {
		if t == nil || t.ID == "" || t.Source != page.Album.Source || t.Album.ID != page.Album.ID {
			continue
		}
		key := fullCreditTitle(t.Title)
		if _, seen := rows[key]; seen {
			rows[key] = nil
		} else {
			rows[key] = t
		}
	}
	return rows
}

// Record only after other tracks have established the release. These
// inferred credit pairs must never vote to establish it.
func (r *releaseLink) recordAffiliations(a, b *model.AlbumPage) {
	hasTag := func(t *model.Track) bool { return t != nil && taggedCredits(t.Artists) }
	if !slices.ContainsFunc(a.Tracks, hasTag) && !slices.ContainsFunc(b.Tracks, hasTag) {
		return
	}
	left, right := creditRows(a), creditRows(b)
	for title, x := range left {
		y := right[title]
		if title == "" || x == nil || y == nil || !affiliatedCredits(x.Artists, y.Artists) || !compatibleCredits(x, y) || !closeRecording(x, y) {
			continue
		}
		if r.Affiliations == nil {
			r.Affiliations = map[string]string{}
		}
		r.Affiliations[title] = releaseCreditKey(x, y)
	}
}

func (r *releaseLink) affiliatedPair(x, y *model.Track) bool {
	if len(r.Affiliations) == 0 {
		return false
	}
	key := fullCreditTitle(x.Title)
	pair := r.Affiliations[key]
	return pair != "" && key == fullCreditTitle(y.Title) && pair == releaseCreditKey(x, y)
}
