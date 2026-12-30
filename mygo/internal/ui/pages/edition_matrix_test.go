package pages

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/qier222/YesPlayMusic/mygo/internal/app/online"
	"github.com/qier222/YesPlayMusic/mygo/internal/app/playlists"
	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/l10n"
)

// Use native rows as the independent oracle. The first Kugou file cannot
// be confidently identified with the 166-second cut in the other catalogs.
func TestEditionPlaylistMatrix(t *testing.T) {
	routes := []playlistRoute{{source: "kugou-lite"}, {source: "netease"}, {source: "multisource", prefix: "qq:"}, {source: "multisource", prefix: "netease:"}}
	sources := map[string]*plugin.Source{}
	var tracks [4][9]*model.Track
	for i, r := range routes {
		if sources[r.source] == nil {
			sources[r.source] = playlistFixture(t, r.source, false, true)
		}
		for n := range 9 {
			d, err := sources[r.source].Playlist(fmt.Sprintf("%sfixture-%d", r.prefix, n))
			if err != nil || len(d.Rows) != 1 {
				t.Fatalf("fixture %d/%d: %v", i, n, err)
			}
			tracks[i][n] = d.Rows[0].Track
		}
	}
	for i, from := range routes {
		for j, to := range routes {
			dst := sources[to.source]
			for n, track := range tracks[i] {
				t.Run(fmt.Sprintf("%s/%s/%d", from.name(), to.name(), 55+n), func(t *testing.T) {
					posts := make(chan func(), 128)
					post := func(f func()) { posts <- f }
					var toast string
					dir := t.TempDir()
					newPage := func() *Pages {
						c := &online.Content{Plugin: func(id string) *plugin.Source { return sources[id] }, Data: &online.Data{Dir: dir}, Post: post}
						lists := playlists.NewOf(playlists.FromPlugins(func() string { return "local" }, c.Plugin), post)
						lists.Cache = c.PlaylistCache()
						return &Pages{App: App{Content: c, Playlists: lists, Post: post, Notify: func(msg string) { toast = msg }}}
					}
					p := newPage()
					id := fmt.Sprintf("%slist-%d-%d-%d-%d", to.prefix, i, j, n, (n+1)%9)
					present := fmt.Sprintf("%sexisting-%d-%d-%d", to.prefix, i, j, n)
					read := func(id string) *model.PlaylistDetail {
						t.Helper()
						d, e := dst.Playlist(id)
						if e != nil || !d.CompleteFor(to.source, id) {
							t.Fatalf("readback %v", e)
						}
						return d
					}
					wait := func() {
						t.Helper()
						select {
						case f := <-posts:
							f()
						case <-time.After(5 * time.Second):
							t.Fatal("no UI callback")
						}
					}
					before := read(id)
					initial := before.Rows[0].Track.ID
					click := func(want string) {
						t.Helper()
						toast = ""
						p.addToSource(to.source, before.Playlist, track)
						for toast == "" {
							wait()
						}
						if toast != want {
							t.Fatalf("notification %q expected %q", toast, want)
						}
					}
					// Check actual disabled reasons, including two identically named
					// playlists, before clicking and as the detail signal changes.
					visible := ui.NewSignal(false)
					check := p.Content.PlaylistCheck(to.source, track)
					row := p.playlistReason(visible, to.source, before.Playlist, track, "", check)
					existing := p.playlistReason(visible, to.source, read(present).Playlist, track, "", check)
					visible.Set(true)
					defer func() { visible.Set(false); ui.Flush() }()
					expect := func(wantRow, wantExisting string) {
						t.Helper()
						until := time.Now().Add(5 * time.Second)
						for {
							ui.Flush()
							a, b := row(), existing()
							if a == wantRow && b == wantExisting {
								return
							}
							if a != l10n.StateLoadingShort() && b != l10n.StateLoadingShort() || time.Now().After(until) {
								t.Fatalf("menu %q/%q, expected %q/%q", a, b, wantRow, wantExisting)
							}
							wait()
						}
					}
					exists := l10n.MenuSongExists()
					if n == 0 && i == 0 && j != 0 {
						expect(l10n.MatchVersionUncertain(), l10n.MatchVersionUncertain())
						click(l10n.MatchVersionUncertain())
						if read(id).Subtitle != "0" {
							t.Fatal("wrote uncertain recording")
						}
						return
					}
					same := exists
					if n == 0 && j == 0 && i != 0 {
						same = ""
					}
					expect("", same)
					verify := func(count int, reason string) *model.Track {
						t.Helper()
						d := read(id)
						disk, _, ok := newPage().Playlists.Cache.ReadDetail(to.source, id)
						if !ok {
							t.Fatal("missing persisted playlist")
						}
						for _, detail := range []*model.PlaylistDetail{d, disk, p.Playlists.Detail(to.source, id).Value().Peek()} {
							if detail == nil || len(detail.Rows) != count || detail.Rows[0].Track.ID != initial || playlistCheckReason(check(detail)) != reason {
								t.Fatalf("stale rows, expected %d, %q", count, reason)
							}
						}
						if len(read(present).Rows) != 1 || read(present).Subtitle != "0" {
							t.Fatal("changed sibling")
						}
						added := d.Rows[count-1].Track
						if count == 2 {
							if j == 0 && i != 0 {
								if added.Fallback == nil || added.Fallback.ID != track.ID || added.Fallback.Source != track.Source {
									t.Fatal("wrong cloud reference")
								}
							} else if added.ID != tracks[j][n].ID {
								t.Fatalf("wrong ID %q", added.ID)
							}
						}
						return added
					}
					click(l10n.ToastAddedToPlaylist(before.Name))
					expect(exists, same)
					added := verify(2, exists)
					click(exists)
					verify(2, exists)
					done := false
					p.Playlists.Remove(to.source, id, added, func(e error) {
						done = true
						if e != nil {
							t.Error(e)
						}
					})
					for !done {
						wait()
					}
					expect("", same)
					verify(1, "")
					visible.Set(false)
					ui.Flush()
					p = newPage()
					click(l10n.ToastAddedToPlaylist(before.Name))
					verify(2, exists)
					click(exists)
					verify(2, exists)
				})
			}
		}
	}
}

// Force the alternative to win the quality tie. Rebuild the services and
// disable search to prove that switching back uses disk-backed identity.
func TestEditionAutomaticPlayback(t *testing.T) {
	sources := map[string]*plugin.Source{}
	for _, id := range []string{"netease", "multisource", "kugou-lite"} {
		sources[id] = playlistFixture(t, id, false, true)
	}
	for _, mode := range []string{"qq", "netease", "alternate", "auto"} {
		t.Run(mode, func(t *testing.T) {
			dst := sources["multisource"]
			if e := dst.SetSetting("searchMode", mode); e != nil {
				t.Fatal(e)
			}
			dir := t.TempDir()
			content := func() *online.Content {
				return &online.Content{Plugin: func(id string) *plugin.Source { return sources[id] }, Sources: func() []*plugin.Source { return []*plugin.Source{sources["kugou-lite"], dst} }, Chosen: func() string { return "multisource" }, Data: &online.Data{Dir: dir}}
			}
			for _, n := range []int{6, 1, 3, 0, 5, 2, 4, 7, 8} {
				input, _ := sources["kugou-lite"].Playlist(fmt.Sprintf("play-%d", n))
				track := input.Rows[0].Track
				for _, offline := range []string{"", "yes"} {
					for _, s := range sources {
						if e := s.SetSetting("offline", offline); e != nil {
							t.Fatal(e)
						}
					}
					c := content()
					src, id, _, ok := c.ResolveBestTarget(track)
					if !ok {
						t.Fatalf("missing best target %d", n+55)
					}
					if n == 0 {
						if src != track.Source || id != track.ID {
							t.Fatalf("alternate cut reached auto: %s", id)
						}
						continue
					}
					valid := false
					for _, provider := range []string{"qq", "netease"} {
						if mode != "alternate" && mode != "auto" && mode != provider {
							continue
						}
						page, _ := dst.Playlist(fmt.Sprintf("%s:play-%d", provider, n))
						if src == dst.ID() && page.Rows[0].Track.ID == id {
							valid = true
						}
					}
					m, hit := content().PlaybackMatch(src, id, track)
					if !valid || !hit || m.Approximate || m.Evidence.SafeForWrite() {
						t.Fatalf("row %d offline=%q got %s %s hit=%v path=%s", n+55, offline, src, id, hit, m.Evidence.Path)
					}
				}
			}
		})
	}
}
