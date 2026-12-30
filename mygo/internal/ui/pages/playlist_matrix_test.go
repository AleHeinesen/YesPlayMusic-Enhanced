package pages

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/qier222/YesPlayMusic/mygo/internal/app/online"
	"github.com/qier222/YesPlayMusic/mygo/internal/app/playlists"
	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/l10n"
)

func playlistTestSource(t *testing.T, id string, synthetic bool) *plugin.Source {
	return playlistFixture(t, id, synthetic, false)
}
func playlistFixture(t *testing.T, id string, synthetic, editions bool) *plugin.Source {
	t.Helper()
	fixtures := "testdata"
	if editions {
		fixtures = filepath.Join("..", "..", "testdata")
	}
	read := func(file string) string {
		b, err := os.ReadFile(filepath.Join(fixtures, file))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	root := t.TempDir()
	var js string
	if editions {
		js = fmt.Sprintf("const source=%q, data=%s;\n%s", id, read("editions.json"), read("edition_source.js"))
	} else {
		js = fmt.Sprintf("const source=%q, synthetic=%t, catalog=%s;\n%s", id, synthetic, read("playlist_releases.json"), read("playlist_source.js"))
	}
	for file, data := range map[string]string{"plugin.json": fmt.Sprintf(`{"id":%q,"name":%q,"version":"1.0.0","main":"index.js","acceptExternalTracks":true}`, id, id), "index.js": js} {
		if err := os.WriteFile(filepath.Join(root, file), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	s, err := plugin.StartSource(root, plugin.SourceOptions{DataRoot: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

type playlistRoute struct {
	source, prefix string
	albums         []string
}

func (r playlistRoute) name() string { return r.source + strings.TrimSuffix(r.prefix, ":") }

func TestPlaylistReleaseMatrix(t *testing.T) {
	for _, mode := range []string{"catalog", "identical", "sparse", "soundtrack"} {
		t.Run(mode, func(t *testing.T) {
			synthetic := mode == "identical" || mode == "sparse"
			sources := map[string]*plugin.Source{}
			for _, id := range []string{"netease", "multisource", "kugou-lite"} {
				sources[id] = playlistTestSource(t, id, synthetic)
			}
			routes := []playlistRoute{
				{"netease", "", []string{"3390058", "", "79164588", "253558403"}},
				{"kugou-lite", "", []string{"1030224", "21106853", "45445674", "109035664"}},
				{"multisource", "qq:", []string{"001oXjzU2aBq7v", "", "004Ea3fS0LS4Eq", "001TpDe7226A9A"}},
				{"multisource", "netease:", []string{"3390058", "", "79164588", "253558403"}},
			}
			years := []int{2015, 2019, 2020, 2024}
			if mode == "soundtrack" {
				// The matrix slots now identify two equal-length album tracks.
				years = []int{4, 14}
				for i := range routes {
					routes[i].albums = []string{"ost", "ost"}
				}
			}
			songs := map[string][]*model.Track{}
			for _, r := range routes {
				for i, id := range r.albums {
					if synthetic {
						provider := strings.TrimSuffix(r.prefix, ":")
						if provider == "" {
							provider = r.source
						}
						id = fmt.Sprintf("%s%dal", provider, years[i])
					}
					var song *model.Track
					if id != "" {
						page, err := sources[r.source].Album(r.prefix + id)
						if err != nil {
							t.Fatal(err)
						}
						for _, v := range page.Tracks {
							if strings.HasPrefix(v.Title, "SPÏKA") || v.Title == "Orbit" || mode == "soundtrack" && v.ID == fmt.Sprintf("%sost%d", r.prefix, years[i]) {
								song = v
								break
							}
						}
						if song == nil {
							t.Fatalf("missing fixture %s/%s", r.name(), id)
						}
						if mode == "sparse" || r.source == "kugou-lite" {
							song.Year = 0
							song.Number = 0
						}
					}
					songs[r.name()] = append(songs[r.name()], song)
				}
			}
			for _, from := range routes {
				for _, to := range routes {
					for i, track := range songs[from.name()] {
						if track == nil {
							continue
						}
						for j, initial := range songs[to.name()] {
							if initial == nil {
								continue
							}
							t.Run(fmt.Sprintf("%s/%s/%d/%d", from.name(), to.name(), years[i], years[j]), func(t *testing.T) {
								dst := sources[to.source]
								id := fmt.Sprintf("%s%d-%s-%s-%d", to.prefix, years[j], mode, from.name(), i)
								posts := make(chan func(), 8)
								post := func(f func()) { posts <- f }
								var toast string
								dir := t.TempDir()
								makePage := func() *Pages {
									c := &online.Content{Data: &online.Data{Dir: dir}, Plugin: func(id string) *plugin.Source { return sources[id] }, Post: post}
									lists := playlists.NewOf(playlists.FromPlugins(func() string { return "local" }, c.Plugin), post)
									lists.Cache = c.PlaylistCache()
									return &Pages{App: App{Content: c, Playlists: lists, Post: post, Notify: func(msg string) { toast = msg }}}
								}
								p := makePage()
								read := func(list string) *model.PlaylistDetail {
									t.Helper()
									d, err := dst.Playlist(list)
									if err != nil || d.ID != list || d.Source != to.source {
										t.Fatalf("reading destination %s: %v", list, err)
									}
									return d
								}
								before := read(id)
								other := id + "-sibling"
								sibling := read(other)
								if len(before.Rows) != 1 || before.Rows[0].Track.ID != initial.ID {
									t.Fatal("bad initial playlist")
								}
								p.Playlists.Confirmed(to.source, id, before)
								p.Playlists.Confirmed(to.source, other, sibling)
								defer func() {
									v := read(other)
									disk, _, ok := p.Playlists.Cache.ReadDetail(to.source, other)
									if !ok || v.Subtitle != "0" || len(v.Rows) != 1 || v.Rows[0].Track.ID != initial.ID || len(disk.Rows) != 1 || disk.Rows[0].Track.ID != initial.ID {
										t.Error("same-name sibling changed")
									}
								}()
								wait := func() {
									t.Helper()
									select {
									case f := <-posts:
										f()
									case <-time.After(5 * time.Second):
										t.Fatal("no response")
									}
								}
								// Execute disabled actions too, as if another client edited the playlist mid-click.
								click := func(expected string) {
									t.Helper()
									toast = ""
									p.addToSource(to.source, before.Playlist, track)
									wait()
									if toast != expected {
										t.Fatalf("toast %q want %q", toast, expected)
									}
								}
								check := func(v *model.PlaylistDetail, song *model.Track, expected string) {
									t.Helper()
									if got := playlistCheckReason(p.Content.PlaylistCheck(to.source, song)(v)); got != expected {
										t.Fatalf("reason=%q want=%q id=%s", got, expected, song.ID)
									}
								}
								want := songs[to.name()][i]
								if want == nil {
									check(before, track, l10n.MatchVersionUncertain())
									click(l10n.MatchVersionUncertain())
									if v := read(id); v.Subtitle != "0" || len(v.Rows) != 1 {
										t.Fatal("unavailable edition changed the playlist")
									}
									return
								}
								duplicate := i == j
								writes := 0
								open := p.Playlists.Detail(to.source, id).Value()
								verify := func(present bool) *model.Track {
									t.Helper()
									server := read(id)
									disk, _, ok := makePage().Playlists.Cache.ReadDetail(to.source, id)
									if !ok {
										t.Fatal("no persisted detail")
									}
									reason := ""
									n := 0
									if !duplicate {
										n++
									}
									if present {
										n++
										reason = l10n.MenuSongExists()
									}
									for _, v := range []*model.PlaylistDetail{server, open.Peek(), disk} {
										if v == nil || v.ID != id || v.Subtitle != fmt.Sprint(writes) || v.Count != n || len(v.Rows) != n || len(v.Tracks) != n || len(playlistEntries(v.Rows)) != n {
											t.Fatalf("destination out of sync after %d writes, want %d rows", writes, n)
										}
										if !duplicate && v.Rows[0].Track.ID != initial.ID {
											t.Fatal("other release changed")
										}
										if present {
											added := v.Rows[n-1].Track
											if writes > 0 && to.source == "kugou-lite" && from.source != to.source {
												if added.Fallback == nil || added.Fallback.Source != track.Source || added.Fallback.ID != track.ID {
													t.Fatalf("bad original reference %v", added.Fallback)
												}
											} else if added.ID != want.ID {
												t.Fatalf("added %s instead of %s", added.ID, want.ID)
											}
										}
										check(v, track, reason)
									}
									for _, route := range routes {
										if song := songs[route.name()][i]; song != nil {
											check(disk, song, reason)
										}
									}
									if present {
										return server.Rows[n-1].Track
									}
									return nil
								}
								if !duplicate {
									check(before, track, "")
									click(l10n.ToastAddedToPlaylist(before.Name))
									writes++
								}
								added := verify(true)
								click(l10n.MenuSongExists())
								verify(true)
								remove := func(row *model.Track, success bool) {
									t.Helper()
									var called bool
									p.Playlists.Remove(to.source, id, row, func(err error) {
										called = true
										if success != (err == nil) {
											t.Fatalf("remove: %v want success=%v", err, success)
										}
									})
									wait()
									if !called {
										t.Fatal("no removal callback")
									}
									if success {
										writes++
									}
								}
								remove(added, true)
								verify(false)
								remove(added, false)
								verify(false)
								// Rebuild the services from disk before adding to the same playlist again.
								p = makePage()
								open = p.Playlists.Detail(to.source, id).Value()
								// Check both the immediate disk view and the reopened
								// editable page after its independent live refresh.
								verify(false)
								wait()
								verify(false)
								click(l10n.ToastAddedToPlaylist(before.Name))
								writes++
								verify(true)
								click(l10n.MenuSongExists())
								verify(true)
							})
						}
					}
				}
			}
		})
	}
}

// A cloud playlist can contain rows imported from several original catalogs.
// Album IDs on those rows belong to the original catalog, not the cloud.
func TestPlaylistImportedRows(t *testing.T) {
	sources := map[string]*plugin.Source{}
	for _, id := range []string{"netease", "multisource", "kugou-lite"} {
		sources[id] = playlistTestSource(t, id, true)
	}
	c := &online.Content{Plugin: func(id string) *plugin.Source { return sources[id] }, Data: &online.Data{Dir: t.TempDir()}}
	for _, from := range []string{"netease", "multisource", "kugou-lite"} {
		prefix := ""
		if from == "multisource" {
			prefix = "qq:"
		}
		for _, year := range []int{2015, 2019, 2020, 2024} {
			origin, err := sources[from].Playlist(fmt.Sprintf("%s%d-source", prefix, year))
			if err != nil {
				t.Fatal(err)
			}
			check := c.PlaylistCheck("kugou-lite", origin.Rows[0].Track)
			for _, existing := range []int{2015, 2019, 2020, 2024} {
				t.Run(fmt.Sprintf("%s/%d/%d", from, year, existing), func(t *testing.T) {
					imported, err := sources["netease"].Playlist(fmt.Sprintf("%d-original", existing))
					if err != nil {
						t.Fatal(err)
					}
					row := imported.Rows[0].Track
					row.Fallback = &model.TrackRef{Source: row.Source, ID: row.ID}
					row.Source, row.ID = "kugou-lite", "cloud"
					d := &model.PlaylistDetail{Rows: []model.PlaylistRow{{Track: row}}}
					if got := playlistCheckReason(check(d)); (year == existing && got != l10n.MenuSongExists()) || (year != existing && got != "") {
						t.Errorf("reason=%q", got)
					}
				})
			}
		}
	}
}

// Readable playlists can still be blocked by a failed catalog request.
func TestPlaylistCheckFailureIsDistinctFromPlaylistLoad(t *testing.T) {
	got := playlistCheckReason(&model.SourceError{Kind: model.SourceFailed, Op: "search"})
	if got != l10n.MatchVerificationFailed() || got == l10n.StateLoadFailed() {
		t.Fatalf("catalog error shown as %q", got)
	}
}

func TestPlaylistChallengeReason(t *testing.T) {
	err := &model.SourceError{Kind: model.SourceFailed, Cause: model.ErrSourceVerification, Op: "search"}
	if reason := playlistCheckReason(fmt.Errorf("lookup: %w", err)); reason != l10n.MatchSecurityVerification() || reason == l10n.MatchVerificationFailed() || reason == l10n.MatchVersionUncertain() {
		t.Fatalf("security challenge shown as %q", reason)
	}
}

// Exercise the reactive disabled state, including the transition from a
// pending preview and the shared check across two catalogs in one plugin.
func TestPlaylistSoundtrackMenu(t *testing.T) {
	sources := map[string]*plugin.Source{}
	for _, id := range []string{"netease", "multisource", "kugou-lite"} {
		sources[id] = playlistTestSource(t, id, false)
	}
	page, err := sources["kugou-lite"].Album("ost")
	if err != nil {
		t.Fatal(err)
	}
	posts := make(chan func(), 128)
	post := func(f func()) { posts <- f }
	c := &online.Content{Plugin: func(id string) *plugin.Source { return sources[id] }, Post: post, Data: &online.Data{Dir: t.TempDir()}}
	lists := playlists.NewOf(playlists.FromPlugins(func() string { return "local" }, c.Plugin), post)
	lists.Cache = c.PlaylistCache()
	p := &Pages{App: App{Content: c, Playlists: lists, Post: post}}
	type row struct {
		id     string
		reason func() string
		want   string
	}
	for _, n := range []int{14, 4, 14} {
		song := page.Tracks[n]
		visible := ui.NewSignal(false)
		var rows []row
		for _, target := range []string{"kugou-lite", "netease", "multisource"} {
			check := c.PlaylistCheck(target, song)
			prefixes := []string{""}
			if target == "multisource" {
				prefixes = []string{"qq:", "netease:"}
			}
			for _, prefix := range prefixes {
				for _, existing := range []int{4, 14} {
					id := fmt.Sprintf("%s%d-soundtrack-menu", prefix, existing)
					pl := model.Playlist{ID: id, Name: "Shared", Source: target}
					want := ""
					if n == existing {
						want = l10n.MenuSongExists()
					}
					rows = append(rows, row{target + id, p.playlistReason(visible, target, pl, song, "", check), want})
				}
			}
		}
		visible.Set(true)
		deadline := time.After(5 * time.Second)
		for {
			ui.Flush()
			done := true
			for _, r := range rows {
				got := r.reason()
				if got == l10n.StateLoadingShort() {
					done = false
					continue
				}
				if got != r.want {
					t.Fatalf("song %d %s: got %q, want %q", n, r.id, got, r.want)
				}
			}
			if done {
				break
			}
			select {
			case f := <-posts:
				f()
			case <-deadline:
				t.Fatalf("song %d still loading", n)
			}
		}
		visible.Set(false)
		ui.Flush()
	}
}
