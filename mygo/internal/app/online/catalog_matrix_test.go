package online

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

type albumRoute struct {
	source   *plugin.Source
	provider string
	page     *model.AlbumPage
}

func (r albumRoute) name() string {
	if r.provider != "" {
		return r.source.ID() + "-" + r.provider
	}
	return r.source.ID()
}

// The three catalogs use different native IDs, title fields and duration
// precision. The independently aligned rows supply the expected IDs. Keep
// the original order on album pages but reverse search and ranking results.
func catalogRoutes(t *testing.T) ([]albumRoute, func() *Content) {
	t.Helper()
	read := func(path string) []byte {
		b, err := os.ReadFile("testdata/" + path)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	raw, js := read("catalog_album.json"), read("catalog_album.js")
	var pages []struct {
		Source string
		Album  struct{ ID string }
	}
	if err := json.Unmarshal(raw, &pages); err != nil || len(pages) != 3 {
		t.Fatalf("album fixtures: %v", err)
	}
	sources := map[string]*plugin.Source{}
	var all []*plugin.Source
	var routes []albumRoute
	add := func(src *plugin.Source, provider, id string) {
		page, err := src.Album(id)
		if err != nil || page == nil || len(page.Tracks) != 15 {
			t.Fatalf("%s album %s: %v", src.ID(), id, err)
		}
		routes = append(routes, albumRoute{src, provider, page})
	}
	for _, p := range pages {
		s := startStatsTestPlugin(t, p.Source, fmt.Sprintf("const source=%q, data=%s;\n%s", p.Source, raw, js))
		sources[p.Source] = s
		all = append(all, s)
		provider := ""
		if p.Source == "multisource" {
			provider = "qq"
		}
		add(s, provider, p.Album.ID)
	}
	add(sources["multisource"], "netease", "netease:"+routes[2].page.Album.ID)
	return routes, func() *Content {
		return &Content{
			Data:    &Data{Dir: t.TempDir()},
			Plugin:  func(id string) *plugin.Source { return sources[id] },
			Sources: func() []*plugin.Source { return all },
			Post:    func(f func()) { f() },
		}
	}
}

func setCatalogMode(t *testing.T, s *plugin.Source, key, value string) {
	t.Helper()
	if err := s.SetSetting(key, value); err != nil {
		t.Fatal(err)
	}
}

func TestCatalogAlbumMatrix(t *testing.T) {
	routes, fresh := catalogRoutes(t)
	for _, from := range routes[:3] {
		for _, to := range routes[:3] {
			if from.source == to.source {
				continue
			}
			t.Run(from.name()+"-to-"+to.name(), func(t *testing.T) {
				rows := slices.Clone(to.page.Tracks)
				slices.Reverse(rows)
				for i, target := range from.page.Tracks {
					want := to.page.Tracks[i]
					hits := rankTrackCandidates(target, rows, 3)
					if len(hits) == 0 || !hits[0].score.evidence.Confident || hits[0].track.ID != want.ID {
						t.Errorf("%s: expected %s in first place", target.Title, want.ID)
					}
					for _, other := range rows {
						if other.ID == want.ID {
							continue
						}
						h := rankTrackCandidates(target, []*model.Track{other}, 1)
						if (len(h) > 0 && h[0].score.evidence.Confident) || samePlaylistSong(target, other) {
							t.Errorf("%s substituted %s", target.Title, other.Title)
						}
					}
					c := fresh()
					for _, manual := range []bool{false, true} {
						alt, ok, err := c.resolveAlternative(t.Context(), to.source, target, "zh-CN", manual)
						if err != nil || !ok || alt.TrackID != want.ID || alt.Approximate || !hasPlayableQuality(alt.Options) {
							t.Errorf("%s manual=%t: want %s, got %s approximate=%t err=%v", target.Title, manual, want.ID, alt.TrackID, alt.Approximate, err)
						}
					}
					setCatalogMode(t, to.source, "omit", want.ID)
					alt, ok, err := fresh().resolveAlternative(t.Context(), to.source, target, "zh-CN", false)
					setCatalogMode(t, to.source, "omit", "")
					if err != nil || ok {
						t.Errorf("missing %s: substituted %s, err=%v", target.Title, alt.TrackID, err)
					}
				}
			})
		}
	}
}

func TestCatalogPlaylistMatrix(t *testing.T) {
	routes, fresh := catalogRoutes(t)
	for _, from := range routes {
		for _, to := range routes {
			if from.name() == to.name() {
				continue
			}
			t.Run(from.name()+"-to-"+to.name(), func(t *testing.T) {
				list := "list"
				if to.provider != "" {
					list = to.provider + ":" + list
				}
				c := fresh()
				for i, target := range from.page.Tracks {
					want := to.page.Tracks[i]
					got, err := c.catalogSong(to.source, list, target)
					if err != nil || got == nil || got.Source != want.Source || got.ID != want.ID || !samePlaylistSong(target, want) {
						t.Errorf("%s: want %s, got %v err=%v", target.Title, want.ID, got, err)
					}
					// Two wrappers of the same catalog forward its native ID.
					if referencesSong(target, want) {
						continue
					}
					setCatalogMode(t, to.source, "omit", want.ID)
					got, err = fresh().catalogSong(to.source, list, target)
					setCatalogMode(t, to.source, "omit", "")
					if got != nil || !errors.Is(err, ErrPlaylistVersion) {
						t.Errorf("missing %s: unsafe result %v, err=%v", target.Title, got, err)
					}
				}
			})
		}
	}
}

func TestBilingualAlbumEvidence(t *testing.T) {
	routes, _ := catalogRoutes(t)
	for _, from := range routes[:3] {
		for _, to := range routes[:3] {
			if from.source == to.source {
				continue
			}
			x := from.page.Tracks[7]
			ev := compareRelease(from.page, to.page, titleKey(x))
			if ev.hits != 14 || !ev.link.supports(x) {
				t.Errorf("%s -> %s: got %d independent votes, want 14", from.name(), to.name(), ev.hits)
			}
		}
	}
}

func TestBilingualQualityMenu(t *testing.T) {
	routes, fresh := catalogRoutes(t)
	target := routes[0].page.Tracks[7]
	for _, locked := range []string{"", "2605226147"} {
		setCatalogMode(t, routes[2].source, "locked", locked)
		c := fresh()
		done := make(chan []AlternativeSource, 1)
		c.AlternativeQualityUpdates(target, []string{target.Source}, nil, func(rows []AlternativeSource, err error) {
			if err != nil {
				t.Errorf("quality search: %v", err)
			}
			done <- rows
		})
		select {
		case rows := <-done:
			want := map[string]string{"multisource": "qq:003RTbeB2DMHQK"}
			if locked == "" {
				want["netease"] = "2605226147"
			}
			for _, v := range rows {
				if v.Approximate || v.TrackID != want[v.Source] || !hasPlayableQuality(v.Options) {
					t.Errorf("unexpected match %+v", v)
				}
				delete(want, v.Source)
			}
			if len(want) > 0 {
				t.Errorf("missing %v", want)
			}
		case <-time.After(12 * time.Second):
			t.Fatal("quality menu did not complete")
		}
	}
}

func TestBilingualReleaseCache(t *testing.T) {
	routes, fresh := catalogRoutes(t)
	from, to := routes[0], routes[2]
	c := fresh()
	check := func(idx int) {
		t.Helper()
		alt, ok, err := c.resolveAlternative(t.Context(), to.source, from.page.Tracks[idx], "zh-CN", false)
		if err != nil || !ok || alt.TrackID != to.page.Tracks[idx].ID || alt.Approximate {
			t.Fatalf("track %d: got %s err=%v", idx+1, alt.TrackID, err)
		}
	}
	check(7)
	// Reopen the on-disk cache. The first track can use its identity, but
	// the second needs the verified pages and a fresh quality check.
	dir := c.Data.Dir
	c = fresh()
	c.Data.Dir = dir
	setCatalogMode(t, to.source, "offline", "true")
	check(7)
	check(8)
}

func TestBilingualAlbumRejectsAmbiguousVotes(t *testing.T) {
	routes, _ := catalogRoutes(t)
	a, b := routes[0].page, routes[2].page
	extra := *a.Tracks[7]
	extra.ID = "second-row"
	extra.Title = "Debate Battle 卵石论战"
	dup := *a
	dup.Tracks = append(slices.Clone(a.Tracks), &extra)
	for _, pair := range [][2]*model.AlbumPage{{&dup, b}, {b, &dup}} {
		if ev := compareRelease(pair[0], pair[1], ""); ev.hits != 14 {
			t.Errorf("ambiguous recording contributed votes: got %d, want 14", ev.hits)
		}
	}
}
