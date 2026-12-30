package online

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

var (
	concertName = regexp.MustCompile(`(?i)\b(?:concerts?|live (?:at|in|from|tour))\b|演唱[会會]|音[乐樂][会會]|音楽会|コンサート|ライブツアー|콘서트`)
	liveSuffix  = regexp.MustCompile(`(?i)\s*[(（\[]\s*(?:live(?:\s+ver(?:sion)?\.?)?|[现現][场場]版?|ライブ版?)\s*[)）\]]\s*$`)
)

// A missing live marker is meaningful by default. Only reconcile a uniform
// catalog convention on two independently corroborated concert releases.
func concertPages(a, b *model.AlbumPage) bool {
	x, y := a.Album, b.Album
	if x.Year == 0 || x.Year != y.Year || !concertName.MatchString(x.Name) || normMatchText(x.Name) != normMatchText(y.Name) {
		return false
	}
	uniform := func(page *model.AlbumPage, marked bool) bool {
		if len(page.Tracks) < 4 {
			return false
		}
		for _, v := range page.Tracks {
			if v == nil || v.Title == "" || liveSuffix.MatchString(v.Title) != marked {
				return false
			}
		}
		return true
	}
	return uniform(a, true) && uniform(b, false) || uniform(a, false) && uniform(b, true)
}

// Strip only a standalone live suffix on a copy. Never drop venue names,
// other editions or guest credits. Keep the original rows for display.
func concertPair(a, b *model.Track) bool {
	if liveSuffix.MatchString(a.Title) == liveSuffix.MatchString(b.Title) || !closeDuration(a.Duration, b.Duration) || !compatibleCredits(a, b) {
		return false
	}
	if ok, ratio := matchArtistSets(a.Artists, b.Artists); !ok || ratio != 1 {
		return false
	}
	x, y := *a, *b
	x.Title = strings.TrimSpace(liveSuffix.ReplaceAllString(x.Title, ""))
	y.Title = strings.TrimSpace(liveSuffix.ReplaceAllString(y.Title, ""))
	return x.Title != "" && normMatchText(x.Title) == normMatchText(y.Title) && closeRecording(&x, &y)
}

// Use a disjoint companion page only as additional evidence for an otherwise
// too small fragment. Both must have the same exact date, title and artist,
// and every row from both pages must align with the other catalog. Never
// publish the combined track list or store it as a native album.
func concertUnion(fragment, companion *model.AlbumPage) *model.AlbumPage {
	if fragment == nil || companion == nil || len(fragment.Tracks) < 2 || len(fragment.Tracks) >= 4 || len(companion.Tracks) < 3 {
		return nil
	}
	a, b := fragment.Album, companion.Album
	if a.Source != b.Source || a.ID == b.ID || a.Released == "" || a.Released != b.Released || normMatchText(a.Name) != normMatchText(b.Name) {
		return nil
	}
	if ok, ratio := matchArtistSets(albumArtistRefs(a), albumArtistRefs(b)); !ok || ratio != 1 {
		return nil
	}
	rows := uniqueTracks(fragment)
	if len(rows) != len(fragment.Tracks) {
		return nil
	}
	joined := &model.AlbumPage{Album: a, Tracks: slices.Clone(fragment.Tracks)}
	for _, v := range companion.Tracks {
		if v == nil || v.Album.ID != b.ID {
			return nil
		}
		if _, dup := rows[titleKey(v)]; dup {
			return nil
		}
		extra := *v
		extra.Album.ID = a.ID
		joined.Tracks = append(joined.Tracks, &extra)
	}
	return joined
}

func (p *sourceRecallProvider) concertCompanion(a *model.Album) *model.AlbumPage {
	s := p.c.Plugin(a.Source)
	if s == nil || !s.Can(plugin.OpSearch) || p.remaining < 2 || !p.permitCall() {
		return nil
	}
	provider := ""
	if a.Source == "multisource" {
		provider, _, _ = strings.Cut(a.ID, ":")
	}
	key := p.space + "parts/" + matchDigest([]string{a.ID, a.Name})
	res, err := sharedProviderRequest(p.ctx, p.c, s.ID(), provider, key, func(ctx context.Context) (*model.SearchResult, error) {
		return s.SearchContext(ctx, a.Name, model.SearchAlbums, 0, provider, true)
	})
	p.noteLimit(err)
	if err != nil || res == nil || res.Partial || res.More {
		p.partial = true
		return nil
	}
	id := ""
	for _, v := range res.Albums {
		if v == nil || v.ID == "" || v.ID == a.ID || normMatchText(v.Name) != normMatchText(a.Name) {
			continue
		}
		if id != "" && id != v.ID {
			return nil
		}
		id = v.ID
	}
	if id == "" {
		return nil
	}
	return p.releasePage(s, id)
}

func (p *sourceRecallProvider) splitConcert(origin *model.AlbumPage, ids []string, key string) *model.AlbumPage {
	if p.catalog || key == "" || p.partial || p.limited || p.failed || p.exhausted || !concertName.MatchString(origin.Album.Name) {
		return nil
	}
	var count int
	left := origin
	var right, page *model.AlbumPage
	switch {
	case len(ids) == 1 && len(origin.Tracks) >= 2 && len(origin.Tracks) < 4:
		page = p.cachedPage(p.src.ID(), ids[0])
		right = page
		if page == nil || uniqueTracks(page)[key] == nil {
			return nil
		}
		left = concertUnion(origin, p.concertCompanion(origin.Album))
		if left != nil {
			count = len(left.Tracks)
		}
	case len(ids) == 2 && len(origin.Tracks) >= 4:
		a, b := p.cachedPage(p.src.ID(), ids[0]), p.cachedPage(p.src.ID(), ids[1])
		if a == nil || b == nil {
			return nil
		}
		if len(a.Tracks) > len(b.Tracks) {
			a, b = b, a
		}
		if uniqueTracks(a)[key] == nil {
			return nil
		}
		page = a
		right = concertUnion(a, b)
		if right != nil {
			count = len(right.Tracks)
		}
	default:
		return nil
	}
	if left == nil || right == nil || p.ctx.Err() != nil {
		return nil
	}
	ev := compareRelease(left, right, key)
	if ev.page == nil || ev.link.Support[key].ConcertPair == "" || len(ev.link.Support) != count {
		return nil
	}
	p.link = &ev.link
	return page
}
