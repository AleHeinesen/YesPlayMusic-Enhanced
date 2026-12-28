package pages

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/qier222/YesPlayMusic/mygo/internal/app/navigation"
	"github.com/qier222/YesPlayMusic/mygo/internal/app/playback"
	"github.com/qier222/YesPlayMusic/mygo/internal/app/playlists"
	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/assets"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/l10n"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/theme"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/widget"
)

const playlistCardHeight = 314

// playPlaylist plays a playlist from its first song, once its songs are read.
func (p *Pages) playPlaylist(source, id string, shuffled bool) {
	if source == "" {
		source = p.Content.Source()
	}
	stays := p.Playback.Staying()
	p.Playlists.Fetch(source, id, func(d *model.PlaylistDetail, err error) {
		if !stays() {
			return
		}
		if err != nil {
			p.Notify(l10n.Why(err, l10n.ToastPlayPlaylistFailed()))
			return
		}
		tracks := make([]*model.Track, len(d.Rows))
		for i, r := range d.Rows {
			tracks[i] = r.Track
		}
		songs := playback.Songs{Tracks: tracks, Origin: model.Origin{Kind: model.FromPlaylist, Name: d.Name, Source: source, ID: id}}
		if shuffled {
			p.Playback.PlayShuffled(songs)
		} else {
			p.Playback.PlayInOrder(songs)
		}
	})
}

// playlistMeta is what a card says under a playlist's name.
func playlistMeta(pl model.Playlist) string {
	switch {
	case pl.Mine && pl.Count > 0:
		return l10n.TrackCountShort(pl.Count)
	case pl.Mine:
		return l10n.LibraryCreatedByMe()
	case pl.Owner == "":
		return l10n.LibraryCollected()
	}
	return pl.Owner
}

// onlineMeta is what a card of an online page says under a playlist's name:
// its subtitle, else its owner or its songs, which first as Flutter has it
// in that place.
func onlineMeta(pl *model.Playlist, ownerFirst bool) string {
	count := ""
	if pl.Count > 0 {
		count = l10n.TrackCountShort(pl.Count)
	}
	switch {
	case pl.Subtitle != "":
		return pl.Subtitle
	case ownerFirst && pl.Owner != "":
		return pl.Owner
	case count != "":
		return count
	}
	return pl.Owner
}

// playlistGrid is the user's playlists, four in a row.
func (l *Library) playlistGrid(source string) {
	shown := ui.NewMemoFunc(func() []model.Playlist {
		tab := l.playlistTab.Get()
		var out []model.Playlist
		for _, pl := range l.Playlists.List().Get() {
			if tab == 0 || (tab == 1) == pl.Mine {
				out = append(out, pl)
			}
		}
		return out
	}, nil)
	ui.DynamicOn(l.playlistTab.Get, func(tab int) {
		scroll := l.scrolls.at("library/" + source + "/playlists/" + string(rune('0'+tab)))
		grid := ui.ScrollView().TrackScroll(scroll).Scrollbars(false)
		width := grid.Size()
		card := func() float32 { return float32(math.Floor(float64((laidWidth(width) - 80 - 3*16) / 4))) }
		grid.Style(s.Size(s.Fill)).Children(func() {
			ui.Row().Style(s.Wrap(true), s.Gap(16), s.Padding(8, 40, 120)).Children(func() {
				// A playlist renamed or with a refreshed cover is made again.
				ui.For(shown.Get, func(pl model.Playlist) string { return pl.ID + "\x00" + pl.Name + "\x00" + pl.Cover }, func(pl model.Playlist) {
					l.playlistCard(pl, card)
				})
			})
		})
		edgeFade(scroll)
	})
}

// noPicture fills what it is in, for a playlist or an artist without a picture.
func noPicture(icon int) {
	ui.Row().Style(s.Size(s.Fill), s.Background(s.RGBA(255, 255, 255, 0.08)), s.Align(s.Center), s.Justify(s.Center)).
		Children(func() { ui.Icon(assets.Icon("music", 24)).Style(s.Size(float32(icon)), s.TextColor(theme.Faint)) })
}

func (l *Library) playlistCard(pl model.Playlist, width func() float32) {
	l.collectionCard(pl.Name, pl.Cover, func() string { return playlistMeta(pl) }, false, width,
		func() { l.open(navigation.Route{Page: navigation.Playlist, ID: pl.ID, Source: pl.Source}) },
		func() { l.playPlaylist(pl.Source, pl.ID, false) },
		func() menu { return l.remotePlaylistMenu(pl, playlistMeta(pl)) })
}

// collectionCard is a playlist's card, or one like it. oneLine keeps a
// long subtitle, such as a folder's path, on one line.
func (l *Library) collectionCard(name, cover string, subtitle func() string, oneLine bool, width func() float32, open, play func(), menu func() menu) {
	colors := func() paletteColors { return colorsOf(l.Palettes.Of(cover)) }
	card := ui.ButtonBase().Label(name).OnClick(open).Group()
	widget.ComeIn(card, 0)
	held := l.contextMenu(card, menu)
	lifted := s.Of(s.Y(-6), s.Shadow(s.BoxShadow{Y: 18, Blur: 40, Spread: -10, Color: s.RGBA(0, 0, 0, 0.6)}))
	card.Style(
		s.Direction(s.Vertical), s.Align(s.Stretch), s.Justify(s.Start), s.Width(width), s.Height(playlistCardHeight), s.Padding(8), s.Radius(24),
		s.Background(func() s.Color { return colors().card }),
		ui.Animate(&ui.Transition{Pose: true, Shadow: true, Animation: theme.Curve(240*time.Millisecond, theme.EaseOutCubic)}),
		s.Hover(lifted), s.When(held, lifted),
	).Children(func() {
		ui.Box().Style(s.Width(s.Fill), s.Height(206), s.Radius(18), s.Overflow(s.Clip)).Children(func() {
			ui.Box().Style(
				s.Size(s.Fill), s.Scale(1), s.GroupHover(s.Scale(1.04)), s.When(held, s.Scale(1.04)),
				ui.Animate(&ui.Transition{Pose: true, Animation: theme.Curve(400*time.Millisecond, theme.EaseOutCubic)}),
			).Children(func() {
				if cover == "" {
					noPicture(48)
					return
				}
				widget.Card(l.Artwork, cover, func() float32 { return max(width(), 206) }, func() float32 { return 0 })
			})
		})
		ui.Row().Style(s.Grow(1), s.PaddingX(12), s.Align(s.Center), s.Gap(8)).Children(func() {
			fg := func() s.Color { return colors().onCard }
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(6)).Children(func() {
				ui.Text(name).Style(theme.Text(20, 800, theme.Semi), s.TextColor(fg))
				ui.Text(subtitle).Style(s.SingleLine(oneLine), theme.Text(12, 600, theme.Body), s.TextColor(func() s.Color { return fg().Alpha(0.7) }))
			})
			ui.DynamicOn(func() bool { return colors().dark }, func(dark bool) {
				back, ink := theme.White, theme.Ground
				if dark {
					back, ink = theme.Ground, theme.White
				}
				ui.ButtonBase().Label(l10n.ActionPlay()).OnClick(play).
					Group().Style(widget.Press(0.94), s.GroupHover(s.Scale(1.1))).Children(func() {
					ui.Row().Style(s.Size(44), s.Radius(22), s.Align(s.Center), s.Justify(s.Center), s.Background(back)).
						Children(func() { widget.Icon("play", 20, ink) })
				})
			})
		})
	})

}

// playlistAsks ask for a playlist's edits, new name, deletion, or cloud order.
type playlistAsks struct {
	editing, renaming, removal, reordering *ui.Signal[bool]
	of                                     *ui.Signal[model.Playlist]
	reorderSource                          *ui.Signal[string]
	reorderMine                            *ui.Signal[bool]
	// reorderWidth and reorderListHeight keep the size the user dragged the
	// reorder dialog to, for the next time it opens.
	reorderWidth, reorderListHeight *ui.Signal[float32]
}

func (a *playlistAsks) edit(pl model.Playlist)   { a.of.Set(pl); a.editing.Set(true) }
func (a *playlistAsks) rename(pl model.Playlist) { a.of.Set(pl); a.renaming.Set(true) }
func (a *playlistAsks) remove(pl model.Playlist) { a.of.Set(pl); a.removal.Set(true) }
func (a *playlistAsks) reorder(source string, mine bool) {
	a.reorderSource.Set(source)
	a.reorderMine.Set(mine)
	a.reordering.Set(true)
}

func newPlaylistAsks() *playlistAsks {
	return &playlistAsks{
		editing:           ui.NewSignal(false),
		renaming:          ui.NewSignal(false),
		removal:           ui.NewSignal(false),
		reordering:        ui.NewSignal(false),
		of:                ui.NewSignalFunc(model.Playlist{}, nil),
		reorderSource:     ui.NewSignal(""),
		reorderMine:       ui.NewSignal(true),
		reorderWidth:      ui.NewSignal[float32](reorderDialogWidth),
		reorderListHeight: ui.NewSignal[float32](reorderDialogListHeight),
	}
}

// The reorder dialog opens at this size. Its edges and corners drag to
// change it, within the room the window has around it.
const (
	reorderDialogWidth      float32 = 480
	reorderDialogListHeight float32 = 360
	reorderDialogMinWidth   float32 = 360
	reorderDialogMinList    float32 = 120
	reorderDialogMargin     float32 = 24
	reorderResizeEdge       float32 = 8
	reorderResizeCorner     float32 = 18
	reorderResizeStep       float32 = 24
)

// canReorderGroup reports whether the user's playlists in group (mine=true for
// created, mine=false for collected) on source support cloud reordering and
// have at least 2 movable playlists.
func (p *Pages) canReorderGroup(source string, mine bool) bool {
	if !remoteSource(source) || !p.Playlists.Can(source, playlists.OpReorder) {
		return false
	}
	movable := 0
	for _, pl := range p.Playlists.List().Get() {
		if pl.Source == source && pl.Mine == mine && !pl.Fixed && !pl.NoReorder {
			movable++
			if movable >= 2 {
				return true
			}
		}
	}
	return false
}

// canReorderSourcePlaylists reports whether either the created or collected
// playlist group on source supports cloud reordering.
func (p *Pages) canReorderSourcePlaylists(source string) bool {
	return p.canReorderGroup(source, true) || p.canReorderGroup(source, false)
}

func (p *Pages) movableGroupPlaylists(source string, mine bool) []model.Playlist {
	var out []model.Playlist
	for _, pl := range p.Playlists.List().Peek() {
		if pl.Source == source && pl.Mine == mine && !pl.Fixed && !pl.NoReorder {
			out = append(out, pl)
		}
	}
	return out
}

func (p *Pages) isFirstMovablePlaylist(pl model.Playlist) bool {
	movable := p.movableGroupPlaylists(pl.Source, pl.Mine)
	return len(movable) > 0 && movable[0].ID == pl.ID
}

// pinPlaylistTop moves pl to the first movable slot in its group on the cloud.
func (p *Pages) pinPlaylistTop(pl model.Playlist) {
	movable := p.movableGroupPlaylists(pl.Source, pl.Mine)
	if len(movable) < 2 || movable[0].ID == pl.ID {
		return
	}
	ids := make([]string, 0, len(movable))
	ids = append(ids, pl.ID)
	for _, item := range movable {
		if item.ID != pl.ID {
			ids = append(ids, item.ID)
		}
	}
	p.Playlists.ReorderPlaylists(pl.Source, ids, pl.Mine, func(err error) {
		if err != nil {
			p.Notify(l10n.Why(err, l10n.PlaylistReorderFail()))
			return
		}
		p.Notify(l10n.PlaylistReordered())
	})
}

func joinPlaylistTags(tags []model.Tag) string {
	if len(tags) == 0 {
		return ""
	}
	names := make([]string, 0, len(tags))
	for _, t := range tags {
		if n := strings.TrimSpace(t.Name); n != "" {
			names = append(names, n)
		}
	}
	return strings.Join(names, ", ")
}

func parsePlaylistTags(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '，' || r == ';' || r == '；' || r == '、'
	})
	var out []string
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" && !slices.Contains(out, part) {
			out = append(out, part)
		}
	}
	return out
}

// playlistDialogs are the dialogs of playlistAsks.
func (p *Pages) playlistDialogs() {
	a := p.asks
	ui.DialogBase(a.editing, func(backdrop, panel ui.Element) {
		pl := ui.Untrack(a.of.Get)
		canUpdate := p.Playlists.Can(pl.Source, playlists.OpUpdate)
		canRename := p.Playlists.Can(pl.Source, playlists.OpRename)
		canCover := p.Playlists.Can(pl.Source, playlists.OpUpdateCover) && p.PickImage != nil

		name := ui.NewSignal(pl.Name)
		desc := ui.NewSignal(pl.Description)
		tags := ui.NewSignal(joinPlaylistTags(pl.Tags))
		picked := ui.NewSignalFunc[*PickedImage](nil, nil)

		// Refresh description & tags from full detail if the card didn't have them.
		if canUpdate && pl.Description == "" && len(pl.Tags) == 0 {
			p.Playlists.Fetch(pl.Source, pl.ID, func(d *model.PlaylistDetail, err error) {
				if err != nil || d == nil {
					return
				}
				if ui.Untrack(desc.Get) == "" && d.Description != "" {
					desc.Set(d.Description)
				}
				if ui.Untrack(tags.Get) == "" && len(d.Tags) > 0 {
					tags.Set(joinPlaylistTags(d.Tags))
				}
			})
		}

		submit := func() {
			nextName := strings.TrimSpace(ui.Untrack(name.Get))
			if nextName == "" {
				return
			}
			nextDesc := strings.TrimSpace(ui.Untrack(desc.Get))
			nextTags := parsePlaylistTags(ui.Untrack(tags.Get))
			img := ui.Untrack(picked.Get)

			a.editing.Set(false)

			origTags := parsePlaylistTags(joinPlaylistTags(pl.Tags))
			metaChanged := nextName != pl.Name || nextDesc != pl.Description || !slices.Equal(nextTags, origTags)
			if metaChanged {
				if canUpdate {
					p.Playlists.Update(pl.Source, pl.ID, nextName, nextDesc, nextTags, func(err error) {
						if err != nil {
							p.Notify(l10n.Why(err, l10n.UpdatePlaylistFail()))
							return
						}
						p.Notify(l10n.PlaylistUpdated(nextName))
					})
				} else if canRename && nextName != pl.Name {
					p.Playlists.Rename(pl.Source, pl.ID, nextName, func(err error) {
						if err != nil {
							p.Notify(l10n.Why(err, l10n.RenamePlaylistFail()))
							return
						}
						p.Notify(l10n.PlaylistRenamed(nextName))
					})
				}
			}

			if img != nil && len(img.Data) > 0 && canCover {
				p.Playlists.UpdateCover(pl.Source, pl.ID, img.Data, img.MimeType, img.FileName, func(_ string, err error) {
					if err != nil {
						p.Notify(l10n.Why(err, l10n.UpdatePlaylistCoverFail()))
						return
					}
					p.Notify(l10n.PlaylistCoverUpdated())
				})
			}
		}

		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.6)))
		panel.Label(l10n.MenuEditPlaylist()).Focusable().FocusRing(false).AutoFocus().Style(
			s.Width(480), s.Padding(30), s.Radius(28), s.Align(s.Stretch),
			s.Background(s.Hex("#1C1C1F")),
			s.Shadow(
				s.BoxShadow{Spread: 1, Inset: true, Color: s.RGBA(255, 255, 255, 0.08)},
				s.BoxShadow{Y: 24, Blur: 75, Spread: -8, Color: s.RGBA(0, 0, 0, 0.6)},
			),
			ui.Animate(&ui.Transition{Opacity: true, Pose: true, Animation: theme.Curve(200*time.Millisecond, theme.EaseOutCubic)}),
			s.Enter(s.Opacity(0), s.Scale(0.96)), s.Exit(),
		)

		ui.Row().Style(s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Text(l10n.MenuEditPlaylist()).Style(theme.Text(20, 700, theme.Body), s.TextColor(theme.Ink))
			widget.IconButton("close", l10n.ActionCancel(), 32, func() { a.editing.Set(false) })
		})

		// Cover preview + Change Cover button
		ui.Row().Style(s.MarginTop(20), s.Gap(16), s.Align(s.Center)).Children(func() {
			ui.DynamicOn(func() string {
				if img := picked.Get(); img != nil && img.PreviewPath != "" {
					return img.PreviewPath
				}
				return pl.Cover
			}, func(src string) {
				ui.Box().Style(s.Size(84), s.Radius(14), s.Overflow(s.Clip)).Children(func() {
					widget.Cover(p.Artwork, src, 84, 14)
				})
			})
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(8), s.Align(s.Start)).Children(func() {
				if canCover {
					widget.SoftPill("edit", l10n.PlaylistChangeCover(), func() {
						p.PickImage(func(img PickedImage) {
							if img.TooLarge {
								p.Notify(l10n.PlaylistCoverTooLarge())
								return
							}
							if img.Err != nil {
								p.Notify(l10n.Why(img.Err, l10n.UpdatePlaylistCoverFail()))
								return
							}
							if len(img.Data) > 0 {
								copyImg := img
								picked.Set(&copyImg)
							}
						})
					})
					ui.Show(func() bool { return picked.Get() != nil }, func() {
						ui.Text(func() string {
							if img := picked.Get(); img != nil {
								return l10n.PlaylistCoverPicked(img.FileName)
							}
							return ""
						}).Style(theme.Text(12, 500, theme.Body), s.TextColor(theme.Muted))
					})
				} else {
					ui.Text(pl.Name).Style(theme.Text(15, 700, theme.Body), s.TextColor(theme.Ink))
				}
			})
		})

		// Name field
		if canUpdate || canRename {
			editFieldRow(l10n.PlaylistNameHint(), name, widget.NameLimit, submit)
		}
		// Description & Tags fields
		if canUpdate {
			editFieldRow(l10n.PlaylistDescriptionHint(), desc, 300, submit)
			editFieldRow(l10n.PlaylistTagsHint(), tags, 60, submit)
		}

		ready := func() bool { return strings.TrimSpace(name.Get()) != "" }
		ui.Row().Style(s.MarginTop(24), s.Width(s.Fill), s.Gap(8)).Children(func() {
			editDialogBtn(l10n.ActionCancel(), func() { a.editing.Set(false) }, false, nil)
			editDialogBtn(l10n.ActionConfirm(), submit, true, ready)
		})
	})

	widget.Dialog(a.renaming, "edit", l10n.MenuRenamePlaylist(), func() widget.DialogAction {
		pl := ui.Untrack(a.of.Get)
		name := ui.NewSignal(pl.Name)
		done := func() {
			next := strings.TrimSpace(ui.Untrack(name.Get))
			if next == "" {
				return
			}
			a.renaming.Set(false)
			if next == pl.Name {
				return
			}
			p.Playlists.Rename(pl.Source, pl.ID, next, func(err error) {
				if err != nil {
					p.Notify(l10n.Why(err, l10n.RenamePlaylistFail()))
					return
				}
				p.Notify(l10n.PlaylistRenamed(next))
			})
		}
		widget.DialogField(name, l10n.PlaylistNameHint(), widget.NameLimit, done)
		return widget.DialogAction{Label: l10n.ActionConfirm(), Do: done, Ready: func() bool { return strings.TrimSpace(name.Get()) != "" }}
	})
	ui.DynamicOn(func() string { return l10n.PlaylistDeleteTitle(a.of.Get().Name) }, func(title string) {
		widget.DangerDialog(a.removal, "trash", title, func() widget.DialogAction {
			widget.DialogMessage(l10n.PlaylistDeleteNote())
			return widget.DialogAction{Label: l10n.MenuDeletePlaylist(), Do: func() {
				a.removal.Set(false)
				pl := ui.Untrack(a.of.Get)
				p.Playlists.Delete(pl.Source, pl.ID, func(err error) {
					if err != nil {
						p.Notify(l10n.Why(err, l10n.DeletePlaylistFail()))
						return
					}
					p.Notify(l10n.PlaylistDeleted(pl.Name))
					if r := p.Navigation.Route().Peek(); r.Page == navigation.Playlist && r.ID == pl.ID && (r.Source == "" || r.Source == pl.Source) {
						p.Navigation.Leave()
					}
				})
			}}
		})
	})

	p.playlistReorderDialog()
}

func (p *Pages) playlistReorderDialog() {
	a := p.asks
	ui.DialogBase(a.reordering, func(backdrop, panel ui.Element) {
		src := ui.Untrack(a.reorderSource.Get)
		initialMine := ui.Untrack(a.reorderMine.Get)
		all := p.Playlists.List().Peek()

		var createdFixed, createdMovable, collectedFixed, collectedMovable []model.Playlist
		for _, pl := range all {
			if pl.Source != src || pl.NoReorder {
				continue
			}
			if pl.Mine {
				if pl.Fixed {
					createdFixed = append(createdFixed, pl)
				} else {
					createdMovable = append(createdMovable, pl)
				}
			} else {
				if pl.Fixed {
					collectedFixed = append(collectedFixed, pl)
				} else {
					collectedMovable = append(collectedMovable, pl)
				}
			}
		}

		groupTab := ui.NewSignal(0) // 0 = created, 1 = collected
		if !initialMine && len(collectedMovable) >= 2 {
			groupTab.Set(1)
		} else if len(createdMovable) < 2 && len(collectedMovable) >= 2 {
			groupTab.Set(1)
		}
		createdOrder := ui.NewSignalFunc(slices.Clone(createdMovable), nil)
		collectedOrder := ui.NewSignalFunc(slices.Clone(collectedMovable), nil)
		saving := ui.NewSignal(false)

		idsOf := func(list []model.Playlist) []string {
			out := make([]string, len(list))
			for i, pl := range list {
				out[i] = pl.ID
			}
			return out
		}
		origCreatedIDs := idsOf(createdMovable)
		origCollectedIDs := idsOf(collectedMovable)

		createdDirty := func() bool { return !slices.Equal(idsOf(createdOrder.Get()), origCreatedIDs) }
		collectedDirty := func() bool { return !slices.Equal(idsOf(collectedOrder.Get()), origCollectedIDs) }
		anyDirty := func() bool { return createdDirty() || collectedDirty() }

		submit := func() {
			if ui.Untrack(saving.Get) {
				return
			}
			saveCreated := !slices.Equal(idsOf(ui.Untrack(createdOrder.Get)), origCreatedIDs)
			saveCollected := !slices.Equal(idsOf(ui.Untrack(collectedOrder.Get)), origCollectedIDs)
			if !saveCreated && !saveCollected {
				a.reordering.Set(false)
				return
			}
			saving.Set(true)
			pending := 0
			if saveCreated {
				pending++
			}
			if saveCollected {
				pending++
			}
			var firstErr error
			finishOne := func(err error) {
				if err != nil && firstErr == nil {
					firstErr = err
				}
				pending--
				if pending > 0 {
					return
				}
				saving.Set(false)
				if firstErr != nil {
					p.Notify(l10n.Why(firstErr, l10n.PlaylistReorderFail()))
					return
				}
				a.reordering.Set(false)
				p.Notify(l10n.PlaylistReordered())
			}
			if saveCreated {
				p.Playlists.ReorderPlaylists(src, idsOf(ui.Untrack(createdOrder.Get)), true, finishOne)
			}
			if saveCollected {
				p.Playlists.ReorderPlaylists(src, idsOf(ui.Untrack(collectedOrder.Get)), false, finishOne)
			}
		}

		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.6)))
		panel.Label(l10n.PlaylistReorderTitle()).Focusable().FocusRing(false).AutoFocus().Style(
			s.Width(a.reorderWidth.Get), s.Padding(28), s.Radius(28), s.Align(s.Stretch),
			s.Background(s.Hex("#1C1C1F")),
			s.Shadow(
				s.BoxShadow{Spread: 1, Inset: true, Color: s.RGBA(255, 255, 255, 0.08)},
				s.BoxShadow{Y: 24, Blur: 75, Spread: -8, Color: s.RGBA(0, 0, 0, 0.6)},
			),
			ui.Animate(&ui.Transition{Opacity: true, Pose: true, Animation: theme.Curve(200*time.Millisecond, theme.EaseOutCubic)}),
			s.Enter(s.Opacity(0), s.Scale(0.96)), s.Exit(),
		)

		ui.Row().Style(s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Text(l10n.PlaylistReorderTitle()).Style(theme.Text(20, 700, theme.Body), s.TextColor(theme.Ink))
			widget.IconButton("close", l10n.ActionCancel(), 32, func() { a.reordering.Set(false) })
		})
		ui.Text(l10n.PlaylistReorderHint()).Style(
			s.MarginTop(6), s.SingleLine(false), theme.Text(12, 500, theme.Body), s.TextColor(theme.Muted),
		)

		if len(createdMovable) >= 2 && len(collectedMovable) >= 2 {
			ui.Row().Style(s.MarginTop(14), s.Align(s.Center)).Children(func() {
				widget.TextTabs(func() []widget.TextTab {
					return []widget.TextTab{{Label: l10n.LibraryCreatedByMe()}, {Label: l10n.LibraryCollected()}}
				}, groupTab.Get, groupTab.Set)
			})
		}

		listBox := ui.Box().Style(s.MarginTop(14), s.Width(s.Fill), s.Height(a.reorderListHeight.Get)).Children(func() {
			ui.DynamicOn(groupTab.Get, func(tab int) {
				fixedList := createdFixed
				orderSig := createdOrder
				if tab == 1 {
					fixedList = collectedFixed
					orderSig = collectedOrder
				}
				scroll := ui.NewScrollState()
				ui.Column().Style(s.Size(s.Fill), s.Gap(4)).Children(func() {
					for _, pl := range fixedList {
						ui.Row().Style(
							s.Width(s.Fill), s.Height(52), s.PaddingX(12), s.Gap(10), s.Radius(12),
							s.Align(s.Center), s.Background(s.RGBA(255, 255, 255, 0.04)), s.NoShrink(true),
						).Children(func() {
							widget.Cover(p.Artwork, pl.Cover, 34, 6)
							ui.Text(pl.Name).Style(s.Grow(1), s.MinWidth(0), theme.Text(14, 600, theme.Body), s.TextColor(theme.Muted))
							ui.Text(l10n.PlaylistReorderFixed()).Style(
								s.Padding(3, 8), s.Radius(8), s.Background(s.RGBA(255, 255, 255, 0.08)),
								theme.Text(11, 600, theme.Body), s.TextColor(theme.Faint), s.NoShrink(true),
							)
						})
					}
					ui.Box().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
						list := ui.List(orderSig.Get, func(pl model.Playlist) string { return pl.ID }, func(pl model.Playlist, at ui.ListRow) {
							ui.Box().Style(s.PaddingBottom(4)).Children(func() {
								ui.Row().Group().Label(pl.Name).Style(
									s.Width(s.Fill), s.Height(52), s.PaddingX(12), s.Gap(10), s.Radius(12),
									s.Align(s.Center), s.Background(s.RGBA(255, 255, 255, 0.05)),
									s.Hover(s.Background(s.RGBA(255, 255, 255, 0.10))), theme.FadeColors,
								).Children(func() {
									widget.Cover(p.Artwork, pl.Cover, 34, 6)
									ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
										ui.Text(pl.Name).Style(theme.Text(14, 600, theme.Body), s.TextColor(theme.Ink))
										ui.Text(playlistMeta(pl)).Style(theme.Text(11, 500, theme.Body), s.TextColor(theme.Faint))
									})
									ui.Show(func() bool { return at.Index() > 0 }, func() {
										ui.ButtonBase().Label(l10n.MenuPinPlaylistTop()).OnClick(func() {
											cur := slices.Clone(ui.Untrack(orderSig.Get))
											idx := slices.IndexFunc(cur, func(x model.Playlist) bool { return x.ID == pl.ID })
											if idx > 0 {
												item := cur[idx]
												cur = slices.Delete(cur, idx, idx+1)
												cur = slices.Insert(cur, 0, item)
												orderSig.Set(cur)
											}
										}).Group().Style(s.NoShrink(true), widget.Press(0.92)).Children(func() {
											ui.Row().Style(
												s.Size(28), s.Radius(14), s.Align(s.Center), s.Justify(s.Center),
												s.Background(s.RGBA(255, 255, 255, 0)),
												s.GroupHover(s.Background(s.RGBA(255, 255, 255, 0.12))),
												theme.FadeColors,
											).Children(func() {
												ui.Icon(assets.Icon("chevron-up", 16)).Style(
													s.Size(16), s.TextColor(theme.Faint),
													s.GroupHover(s.TextColor(theme.Ink)), theme.FadeColors,
												)
											})
										})
									})
									dragGrip(func() bool { return false })
								})
							})
						})
						list.RowHeight(56).
							MoveAnimation(theme.Curve(220*time.Millisecond, theme.EaseOutCubic)).
							Reorder(func(rows []int, to int) {
								if len(rows) != 1 {
									return
								}
								cur := slices.Clone(ui.Untrack(orderSig.Get))
								from := rows[0]
								if from < 0 || from >= len(cur) {
									return
								}
								to = min(max(to, 0), len(cur))
								if to > from {
									to--
								}
								if from == to {
									return
								}
								moved := cur[from]
								cur = slices.Delete(cur, from, from+1)
								cur = slices.Insert(cur, to, moved)
								orderSig.Set(cur)
							}).
							Label(l10n.PlaylistReorderTitle()).
							Style(s.Size(s.Fill), s.PaddingRight(14))
						list.TrackScroll(scroll).Scrollbars(false)
						widget.SlimVerticalScrollbar(scroll, 4, 4)
					})
				})
			})
		})

		ready := func() bool { return anyDirty() && !saving.Get() }
		ui.Row().Style(s.MarginTop(20), s.Width(s.Fill), s.Gap(8)).Children(func() {
			editDialogBtn(l10n.ActionCancel(), func() { a.reordering.Set(false) }, false, nil)
			editDialogBtn(l10n.PlaylistReorderSave(), submit, true, ready)
		})

		// The dialog is centered, so dragging an edge by d moves both sides
		// by d, away from the middle: the size changes by 2d and the edge
		// stays under the pointer.
		windowSize := ui.Current().Size()
		maxWidth := func() float32 {
			return max(reorderDialogMinWidth, ui.Untrack(windowSize.Get).Width-2*reorderDialogMargin)
		}
		maxListHeight := func() float32 {
			win := ui.Untrack(windowSize.Get)
			chrome := ui.Untrack(panel.Size().Get).Height - ui.Untrack(listBox.Size().Get).Height
			return max(reorderDialogMinList, win.Height-2*reorderDialogMargin-max(chrome, 0))
		}
		fit := func(w, h float32) (float32, float32) {
			return min(max(w, reorderDialogMinWidth), maxWidth()), min(max(h, reorderDialogMinList), maxListHeight())
		}
		ui.Watch(func() [3]float32 {
			win := windowSize.Get()
			chrome := panel.Size().Get().Height - listBox.Size().Get().Height
			return [3]float32{win.Width, win.Height, chrome}
		}, func(_, _ [3]float32) {
			w, h := fit(ui.Untrack(a.reorderWidth.Get), ui.Untrack(a.reorderListHeight.Get))
			if w != ui.Untrack(a.reorderWidth.Get) {
				a.reorderWidth.Set(w)
			}
			if h != ui.Untrack(a.reorderListHeight.Get) {
				a.reorderListHeight.Set(h)
			}
		})
		type resizeSide struct {
			west, north bool
			grip        bool
			cursor      s.CursorShape
			style       s.Attr
		}
		edge := func(attrs ...s.Attr) s.Attr {
			return s.Of(append([]s.Attr{s.Position(s.Absolute)}, attrs...)...)
		}
		sides := []resizeSide{
			{north: true, cursor: s.CursorResizeNS, style: edge(s.Left(0), s.Right(0), s.Top(0), s.Height(reorderResizeEdge))},
			{cursor: s.CursorResizeNS, style: edge(s.Left(0), s.Right(0), s.Bottom(0), s.Height(reorderResizeEdge))},
			{west: true, cursor: s.CursorResizeEW, style: edge(s.Top(0), s.Bottom(0), s.Left(0), s.Width(reorderResizeEdge))},
			{cursor: s.CursorResizeEW, style: edge(s.Top(0), s.Bottom(0), s.Right(0), s.Width(reorderResizeEdge))},
			{west: true, north: true, cursor: s.CursorResizeNWSE, style: edge(s.Left(0), s.Top(0), s.Size(reorderResizeCorner))},
			{north: true, cursor: s.CursorResizeNESW, style: edge(s.Right(0), s.Top(0), s.Size(reorderResizeCorner))},
			{west: true, cursor: s.CursorResizeNESW, style: edge(s.Left(0), s.Bottom(0), s.Size(reorderResizeCorner))},
			{grip: true, cursor: s.CursorResizeNWSE, style: edge(s.Right(0), s.Bottom(0), s.Size(reorderResizeCorner))},
		}
		for _, side := range sides {
			side := side
			var fromW, fromH float32
			var at ui.Point
			var held bool
			h := ui.Box().OnPointer(func(ev ui.PointerEvent) {
				if ev.Button != 0 && (ev.Kind == ui.PointerPress || ev.Kind == ui.PointerMove) {
					return
				}
				switch ev.Kind {
				case ui.PointerPress:
					held = true
					fromW, fromH = ui.Untrack(a.reorderWidth.Get), ui.Untrack(a.reorderListHeight.Get)
					at = ev.Window
				case ui.PointerMove:
					if !held {
						return
					}
					dx, dy := ev.Window.X-at.X, ev.Window.Y-at.Y
					if side.west {
						dx = -dx
					}
					if side.north {
						dy = -dy
					}
					w, h := fit(fromW+2*dx, fromH+2*dy)
					a.reorderWidth.Set(w)
					a.reorderListHeight.Set(h)
				case ui.PointerRelease, ui.PointerCancel:
					held = false
				}
			}).Style(side.style, s.Cursor(side.cursor)).AccessHidden(!side.grip)
			if side.grip {
				h.Focusable().Role(ui.RoleSplitter).Label(l10n.PlaylistReorderResize()).
					Range(float64(reorderDialogMinWidth), float64(maxWidth()), func() float64 {
						return float64(a.reorderWidth.Get())
					}).
					Step(float64(reorderResizeStep)).
					Tooltip(l10n.PlaylistReorderResize()).
					OnKey(func(k ui.KeyEvent) bool {
						switch k.Key {
						case ui.KeyLeft:
							w, _ := fit(ui.Untrack(a.reorderWidth.Get)-reorderResizeStep, ui.Untrack(a.reorderListHeight.Get))
							a.reorderWidth.Set(w)
						case ui.KeyRight:
							w, _ := fit(ui.Untrack(a.reorderWidth.Get)+reorderResizeStep, ui.Untrack(a.reorderListHeight.Get))
							a.reorderWidth.Set(w)
						case ui.KeyUp:
							_, h := fit(ui.Untrack(a.reorderWidth.Get), ui.Untrack(a.reorderListHeight.Get)+reorderResizeStep)
							a.reorderListHeight.Set(h)
						case ui.KeyDown:
							_, h := fit(ui.Untrack(a.reorderWidth.Get), ui.Untrack(a.reorderListHeight.Get)-reorderResizeStep)
							a.reorderListHeight.Set(h)
						default:
							return false
						}
						return true
					}).
					Draw(func(p *ui.Painter, r ui.Rect) {
						for i := float32(0); i < 3; i++ {
							p.Fill(ui.Rect{
								X: r.X + r.W - 11 - i*3,
								Y: r.Y + r.H - 11 - i*3,
								W: 2, H: 2,
							}, theme.Faint.Alpha(0.75), 1)
						}
					})
			}
		}
	})
}

func editFieldRow(label string, sig *ui.Signal[string], limit int, submit func()) {
	ui.Column().Style(s.MarginTop(14), s.Gap(6), s.Align(s.Stretch)).Children(func() {
		ui.Row().Style(s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			ui.Text(label).Style(theme.Text(12, 600, theme.Body), s.TextColor(theme.Muted))
			ui.Text(func() string { return fmt.Sprintf("%d / %d", utf8.RuneCountInString(sig.Get()), limit) }).Style(
				theme.Text(11, 600, theme.Body), theme.Digits, s.TextColor(theme.Faint),
			)
		})
		var field ui.Element
		ui.Row().OnClick(func() { field.Focus() }).Style(
			s.Width(s.Fill), s.Height(42), s.PaddingX(16), s.Radius(14),
			s.Background(s.RGBA(255, 255, 255, 0.08)), s.Align(s.Center),
		).Children(func() {
			field = ui.TextInputBase(sig).Placeholder(label).MaxLength(limit).OnSubmit(submit).Label(label).Style(
				s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Align(s.Center), theme.Text(14, 500, theme.Body), theme.Field, s.TextColor(theme.Ink),
			)
		})
	})
}

func editDialogBtn(label string, click func(), primary bool, ready func() bool) {
	idle := func() bool { return ready != nil && !ready() }
	bg, hover, fg := s.RGBA(255, 255, 255, 0.08), s.RGBA(255, 255, 255, 0.14), theme.Ink
	if primary {
		bg, hover, fg = theme.White, theme.White.Alpha(0.9), theme.Ground
	}
	ui.ButtonBase().Label(label).Disabled(idle).OnClick(click).Group().
		Style(s.Grow(1), s.Basis(0), widget.Press(0.95), s.When(idle, s.Opacity(0.4))).Children(func() {
		ui.Row().Style(
			s.Width(s.Fill), s.Height(44), s.Radius(22), s.Align(s.Center), s.Justify(s.Center), s.Background(bg),
			s.GroupHover(s.Background(hover)), theme.FadeColors,
		).Children(func() {
			ui.Text(label).Style(theme.Text(14, 700, theme.Semi), s.TextColor(fg))
		})
	})
}
