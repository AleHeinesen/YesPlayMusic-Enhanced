package pages

import (
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/qier222/YesPlayMusic/mygo/internal/app/library"
	"github.com/qier222/YesPlayMusic/mygo/internal/app/playback"
	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/l10n"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/theme"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/widget"
)

const (
	artistSongsPageSize = 50
	artistSongRowHeight = 56
)

type artistSongRow struct {
	key    string
	track  *model.Track
	index  int
	footer bool
}

// localArtistSongs shows all library songs of a local artist in a dedicated page.
func (p *Pages) localArtistSongs(id string) {
	work, ok := p.Library.Work(id)
	if !ok {
		notFound(p, l10n.ArtistNotFound())
		return
	}
	p.artistSongsView(id, work.Artist, work.Songs, false)
}

// remoteArtistSongs shows all songs of an online artist, with server-side
// hot/latest sorting and infinite pagination when the plugin supports artistSongs.
func (p *Pages) remoteArtistSongs(source, id string) {
	loaded(p, p.Content.Artist(source, id), p.artistBones, func(v *model.ArtistPage) {
		a := *v.Artist
		if a.ID == "" {
			a.ID, a.Source = id, source
		}
		p.Likes.Check(v.Tracks...)
		canSort := p.Content.SourceCan(source, plugin.OpArtistSongs)
		p.artistSongsView(id, &a, v.Tracks, canSort)
	})
}

func (p *Pages) artistSongsView(id string, a *model.Artist, fallback []*model.Track, canPaginate bool) {
	sortTab := ui.NewSignal(0) // 0 = hot, 1 = time
	tracks := ui.NewSignalFunc(slices.Clone(fallback), nil)
	total := ui.NewSignal(len(fallback))
	more := ui.NewSignal(false)
	loading := ui.NewSignal(false)
	loadErr := ui.NewSignal[error](nil)

	var gen uint64
	var nextOffset int
	var seen map[string]struct{}

	sortValue := func(idx int) string {
		if idx == 1 {
			return "time"
		}
		return "hot"
	}

	var fetchNext func(reset bool)
	fetchNext = func(reset bool) {
		if !canPaginate {
			return
		}
		if !reset && (loading.Peek() || !more.Peek()) {
			return
		}
		if reset {
			gen++
			nextOffset = 0
			seen = map[string]struct{}{}
			tracks.Set(nil)
			total.Set(0)
			more.Set(false)
			loadErr.Set(nil)
		}
		myGen := gen
		reqSort := sortValue(sortTab.Peek())
		reqOffset := nextOffset
		loading.Set(true)
		loadErr.Set(nil)
		p.Content.ArtistSongs(a.Source, id, reqSort, reqOffset, artistSongsPageSize, func(page *model.TrackPage, err error) {
			if myGen != gen {
				return
			}
			loading.Set(false)
			if err != nil {
				loadErr.Set(err)
				if reqOffset == 0 && reqSort == "hot" && len(fallback) > 0 {
					tracks.Set(slices.Clone(fallback))
					total.Set(len(fallback))
				}
				return
			}
			if page == nil {
				more.Set(false)
				return
			}
			if len(page.Tracks) > 0 {
				p.Likes.Check(page.Tracks...)
			}
			cur := slices.Clone(tracks.Peek())
			added := 0
			for _, t := range page.Tracks {
				if t == nil {
					continue
				}
				k := t.Key()
				if _, dup := seen[k]; dup {
					continue
				}
				seen[k] = struct{}{}
				cur = append(cur, t)
				added++
			}
			tracks.Set(cur)
			nextOffset = reqOffset + len(page.Tracks)
			if page.Total > 0 {
				total.Set(max(page.Total, len(cur)))
			} else {
				total.Set(len(cur))
			}
			more.Set(page.More && len(page.Tracks) > 0 && added > 0)
		})
	}

	if canPaginate {
		fetchNext(true)
	}

	originFor := func() model.Origin {
		return model.Origin{Kind: model.FromLibrary, Name: l10n.HotTracksOf(a.Name), Source: a.Source, ID: id}
	}
	playableList := func() playback.Songs {
		list := slices.DeleteFunc(slices.Clone(tracks.Peek()), func(t *model.Track) bool { return !p.canPlay(t) })
		return playback.Songs{Tracks: list, Origin: originFor()}
	}
	playAll := func() {
		if songs := playableList(); len(songs.Tracks) > 0 {
			p.Playback.PlayInOrder(songs)
		}
	}
	shuffleAll := func() {
		if songs := playableList(); len(songs.Tracks) > 0 {
			p.Playback.PlayShuffled(songs)
		}
	}

	query := ui.NewSignal("")
	matchedRows := ui.NewMemoFunc(func() []artistSongRow {
		list := tracks.Get()
		q := strings.TrimSpace(query.Get())
		out := make([]artistSongRow, 0, len(list))
		for i, t := range list {
			if model.TrackMatchesQuery(t, q) {
				out = append(out, artistSongRow{
					key:   t.Key() + "#" + strconv.Itoa(i),
					track: t,
					index: i,
				})
			}
		}
		return out
	}, nil)

	// Filtering may hide the footer that normally requests another page.
	// Bound automatic requests for artists with very large catalogs.
	if canPaginate {
		owner := ui.Current()
		ui.OnCleanup(func() { gen++ })
		ui.Watch(func() bool {
			return strings.TrimSpace(query.Get()) != "" && !loading.Get() && more.Get() && loadErr.Get() == nil && len(matchedRows.Get()) == 0 && len(tracks.Get()) < 4*artistSongsPageSize
		}, func(needed, _ bool) {
			if needed {
				ticket := gen
				owner.Post(func() {
					if gen == ticket && strings.TrimSpace(query.Peek()) != "" && len(ui.Untrack(matchedRows.Get)) == 0 && loadErr.Peek() == nil {
						fetchNext(false)
					}
				})
			}
		})
	}

	var jumpToCurrent func()
	ui.Column().Style(s.Size(s.Fill), s.MinHeight(0), s.Align(s.Stretch)).Children(func() {
		// Fixed top header keeps Back button, artist info, play actions, search, and Hot/Latest sort tabs always accessible.
		ui.Column().Style(s.Padding(20, 40, 16), s.Align(s.Stretch), s.NoShrink(true)).Children(func() {
			widget.BackButton(p.Navigation.Back).Style(s.AlignSelf(s.Start))
			ui.Row().Style(s.MarginTop(20), s.Align(s.Center), s.Gap(20)).Children(func() {
				avatar(p, artistPicture(a), 64)
				ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(4)).Children(func() {
					ui.Text(a.Name).Style(theme.Text(13, 700, theme.Semi), s.TextColor(theme.Muted))
					ui.Row().Style(s.Align(s.Baseline), s.Gap(10)).Children(func() {
						ui.Text(l10n.ArtistAllSongs()).Style(theme.Text(28, 900, theme.Wide), s.TextColor(theme.Ink))
						ui.Text(func() string {
							n := total.Get()
							if n <= 0 {
								n = len(tracks.Get())
							}
							if n <= 0 {
								return ""
							}
							return l10n.CountTracks(n)
						}).Style(theme.Text(14, 600, theme.Body), theme.Digits, s.TextColor(theme.Faint))
					})
				})
				ui.Row().Style(s.Gap(8), s.NoShrink(true)).Children(func() {
					widget.PlayPill(playAll)
					widget.SoftPill("shuffle", l10n.ActionShuffle(), shuffleAll)
				})
			})
			ui.Row().Style(s.MarginTop(18), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(12)).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
					widget.ListSearchInput(
						query,
						l10n.ListSearchHint(),
						func() int { return len(matchedRows.Get()) },
						func() int { return len(tracks.Get()) },
						s.Width(260), s.Height(36), s.Radius(18),
					)
					inlineLocateButton(func() bool {
						cur := p.Playback.Current().Get()
						if cur == nil {
							return false
						}
						for _, r := range matchedRows.Get() {
							if r.track != nil && r.track.Key() == cur.Key() {
								return true
							}
						}
						return false
					}, 36, func() {
						if jumpToCurrent != nil {
							jumpToCurrent()
						}
					})
				})
				if canPaginate {
					widget.TextTabs(func() []widget.TextTab {
						return []widget.TextTab{
							{Label: l10n.CommentSortHot()},
							{Label: l10n.CommentSortLatest()},
						}
					}, sortTab.Get, func(i int) {
						if i == sortTab.Peek() {
							return
						}
						sortTab.Set(i)
						fetchNext(true)
					})
				}
			})
		})

		ui.DynamicOn(sortTab.Get, func(curSort int) {
			scrollKey := "detail/artist/" + a.Source + "/" + id + "/songs/" + strconv.Itoa(curSort)
			scroll := p.scrolls.at(scrollKey)
			current := ui.NewSelector(ui.Reader[string](ui.NewMemo(func() string {
				if t := p.Playback.Current().Get(); t != nil {
					return t.Key()
				}
				return ""
			})))

			rows := ui.NewMemoFunc(func() []artistSongRow {
				matched := matchedRows.Get()
				out := make([]artistSongRow, 0, len(matched)+1)
				out = append(out, matched...)
				out = append(out, artistSongRow{key: "__footer__", footer: true})
				return out
			}, nil)

			// Trigger next page load automatically when scrolled near the bottom.
			if canPaginate {
				ui.Watch(scroll.Y, func(y, _ float32) {
					maxY := scroll.MaxY()
					if maxY > 0 && maxY-y < 420 && more.Peek() && !loading.Peek() {
						fetchNext(false)
					}
				})
			}

			ui.Box().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
				showInitialFailure := func() bool {
					return len(tracks.Get()) == 0 && !loading.Get() && loadErr.Get() != nil
				}
				showInitialLoading := func() bool {
					return len(tracks.Get()) == 0 && loading.Get()
				}
				ui.Show(showInitialFailure, func() {
					ui.Column().Style(s.Padding(24, 40), s.Align(s.Start)).Children(func() {
						failure(loadErr.Get(), func() { fetchNext(true) })
					})
				}, func() {
					ui.Show(showInitialLoading, func() {
						ui.Column().Style(s.Padding(24, 40), s.Align(s.Start)).Children(func() {
							notice(l10n.StateLoading())
						})
					}, func() {
						ui.Show(func() bool { return strings.TrimSpace(query.Get()) != "" && len(matchedRows.Get()) == 0 }, func() {
							ui.Column().Style(s.Padding(24, 40, 0), s.Align(s.Start), s.Gap(12)).Children(func() {
								ui.Dynamic(func() {
									switch {
									case loading.Get():
										ui.Text(l10n.StateLoading()).Style(s.TextColor(theme.Faint))
									case loadErr.Get() != nil:
										widget.Button(l10n.ActionRetry(), func() { fetchNext(false) })
									case more.Get():
										widget.Button(l10n.ActionLoadMore(), func() { fetchNext(false) })
									default:
										ui.Text(func() string { return l10n.PlaylistNoMatch(strings.TrimSpace(query.Get())) }).Style(theme.Text(14, 600, theme.Body), s.TextColor(theme.Faint))
									}
								})
								if a.Source != "" && a.Source != model.SourceLocal && p.search != nil && p.Plugins != nil {
									widget.Button(l10n.ActionGoSearch(), func() {
										q := strings.TrimSpace(query.Peek() + " " + a.Name)
										sp := p.search
										sp.edits++
										sp.suggests++
										sp.suggestions.Set(nil)
										sp.active.Set(-1)
										sp.typed, sp.suppressed = q, q
										sp.text.Set(q)
										sp.shown.Set(q)
										p.startSearch(p.inUse(), q)
										p.Navigation.FocusSearch()
									})
								}
							})
						}, func() {
							list := ui.List(rows.Get, func(r artistSongRow) string { return r.key }, func(r artistSongRow, _ ui.ListRow) {
								if r.footer {
									ui.Column().Style(s.Height(barInset+48), s.PaddingTop(16), s.Align(s.Center)).Children(func() {
										ui.Dynamic(func() {
											switch {
											case loading.Get():
												ui.Text(l10n.StateLoading()).Style(theme.Text(13, 600, theme.Body), s.TextColor(theme.Faint))
											case loadErr.Get() != nil:
												ui.ButtonBase().Label(l10n.ActionRetry()).OnClick(func() { fetchNext(false) }).Group().Children(func() {
													ui.Text(l10n.ActionRetry()).Style(theme.Text(13, 700, theme.Semi), s.TextColor(theme.Muted), s.GroupHover(s.TextColor(theme.Ink)))
												})
											case more.Get():
												ui.ButtonBase().Label(l10n.ActionLoadMore()).OnClick(func() { fetchNext(false) }).Group().Children(func() {
													ui.Text(l10n.ActionLoadMore()).Style(theme.Text(13, 700, theme.Semi), s.TextColor(theme.Muted), s.GroupHover(s.TextColor(theme.Ink)))
												})
											}
										})
									})
									return
								}
								p.artistSongListRow(r.track, r.index, scrollKey, func() bool { return current.Is(r.track.Key()) }, func() {
									all := tracks.Peek()
									p.markAutoLocated(scrollKey, r.track.Key())
									p.Playback.Play(playback.Songs{Tracks: all, Origin: originFor()}, r.index)
								})
							}).EstimatedRowHeight(artistSongRowHeight).Label(l10n.ArtistAllSongs())
							list.TrackScroll(scroll).Scrollbars(false)
							list.Style(s.Size(s.Fill), s.Padding(4, 32, 0))
							edgeFade(scroll)

							jumpToCurrent = func() {
								cur := p.Playback.Current().Peek()
								if cur == nil {
									return
								}
								for idx, r := range ui.Untrack(matchedRows.Get) {
									if r.track != nil && r.track.Key() == cur.Key() {
										list.ScrollTo(idx, s.Center, locateScrollAnim)
										return
									}
								}
							}
						})
					})
				})
			})
		})
	})
}

func (p *Pages) artistSongListRow(t *model.Track, i int, scrollKey string, current func() bool, playAt func()) {
	canPlay := p.canPlay(t)
	play := func() {
		if !canPlay {
			return
		}
		if cur := p.Playback.Current().Peek(); cur != nil && cur.Key() == t.Key() {
			p.Playback.Toggle()
			return
		}
		playAt()
	}
	var playClick func()
	if canPlay {
		playClick = play
	}
	detail := theme.Text(13, 500, theme.Body)
	row := ui.Row().Group().Label(widget.RatingLabel(t.Title, t.ContentRating)).OnPointer(func(e ui.PointerEvent) {
		if e.Kind == ui.PointerPress && e.Button == 0 && e.Clicks == 2 {
			play()
		}
	})
	held := p.contextMenu(row, func() menu { return p.trackMenu(t) })
	row.Style(
		s.Height(artistSongRowHeight), s.Radius(14), s.PaddingRight(12), s.Align(s.Center), theme.FadeColors, dimUnavailable(t),
		s.Background(theme.Clear(theme.Surface)), s.Hover(s.Background(theme.Surface)), s.When(held, s.Background(theme.Surface)),
		s.When(current, s.Background(theme.Surface)),
	).Children(func() {
		rowIndex(p.Playback, i+1, 48, s.Center, theme.Faint, current, held, playClick)
		ui.Box().Style(s.NoShrink(true)).Children(func() { widget.Cover(p.Artwork, t.Cover, 40, 8) })
		ui.Column().Style(s.MarginLeft(12), s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(3)).Children(func() {
			widget.RatedTitle(t.Title, t.ContentRating,
				theme.Text(15, 700, theme.Semi), s.TextColor(theme.Ink),
				s.When(t.Unavailable, s.TextColor(theme.Faint)),
				s.When(current, s.TextColor(theme.Accent)),
			)
			widget.Links(p.links.Artists(t), theme.Muted, theme.Ink, detail)
		})
		ui.Box().Style(s.Width(280), s.MarginLeft(16), s.NoShrink(true)).Children(func() {
			albumLabel(p.links, t, detail)
		})
		liked := func() bool { return p.Likes.Has(t.Key()) }
		if t.FromPlugin() {
			ui.Box().Style(theme.FadeOpacity, s.MarginLeft(12), s.NoShrink(true), s.Opacity(0), s.GroupHover(s.Opacity(1)), s.When(func() bool { return held() || liked() }, s.Opacity(1))).Children(func() {
				widget.HeartButton(liked, func() { p.Likes.Toggle(t.Key()) }, 16, 28, theme.Muted, theme.Ink)
			})
		}
		ui.Text(songLength(t)).Style(
			theme.Text(13, 600, theme.Body), theme.Digits, s.TextColor(theme.Faint),
			s.Width(44), s.NoShrink(true), s.TextAlign(s.End), s.MarginLeft(12),
		)
	})
	_ = scrollKey
}

// albumCardMeta formats the subtitle under an artist album card.
// In expanded grid mode it shows "N首 · YYYY-MM-DD" (matching official clients)
// when available, gracefully omitting missing track count or release date.
func albumCardMeta(a *model.Album, detailed bool) string {
	if a == nil {
		return ""
	}
	if !detailed {
		if a.Year > 0 {
			return strconv.Itoa(a.Year)
		}
		return strings.TrimSpace(a.Released)
	}
	var parts []string
	if a.Count > 0 {
		parts = append(parts, l10n.CountTracks(a.Count))
	}
	if rel := strings.TrimSpace(a.Released); rel != "" {
		parts = append(parts, rel)
	} else if a.Year > 0 {
		parts = append(parts, strconv.Itoa(a.Year))
	}
	return strings.Join(parts, " · ")
}

// Ensure library import stays referenced cleanly.
var _ = library.ArtistWork{}
var _ = time.Second
