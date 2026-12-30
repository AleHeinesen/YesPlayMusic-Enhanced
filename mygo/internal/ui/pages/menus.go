package pages

import (
	"errors"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/qier222/YesPlayMusic/mygo/internal/app/navigation"
	"github.com/qier222/YesPlayMusic/mygo/internal/app/online"
	"github.com/qier222/YesPlayMusic/mygo/internal/app/playback"
	"github.com/qier222/YesPlayMusic/mygo/internal/app/playlists"
	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/l10n"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/widget"
)

// menu is a menu of what can be done with a song, an album, an artist or a
// playlist: what it is about, then its items in groups.
type menu struct {
	title, subtitle, cover string
	round                  bool
	groups                 [][]menuEntry
	// more brings groups to add at moreAt once the menu shows, and the ids
	// of the items to hide.
	more   func(done func(groups [][]menuEntry, hide []string))
	moreAt int
}

type menuEntry struct {
	id                      string // of a built-in item, which a plugin may hide
	icon, label, sourceName string
	heading                 bool // non-interactive section heading
	danger                  bool
	checked                 bool // the one chosen of several
	disabled                bool
	disabledReason          func(ui.Element) func() string
	album                   *model.Track // only the album action changes when metadata arrives
	do                      func()
	sub                     []menuEntry
	// load builds groups as the sources answer, while the submenu is open.
	load func(*ui.MenuParts, func(float32), widget.MenuViewport)
}

// contextMenu opens a menu where target is clicked with the secondary button.
// held is whether it is open, while which target looks as under the pointer.
func (p *Pages) contextMenu(target ui.Element, build func() menu) (held func() bool) {
	open := ui.NewSignal(false)
	m := ui.ContextMenuBase(target, open)
	m.Popup(func(panel ui.Element) {
		p.fillMenu(m, panel, widget.AtPointerShift(panel), build())
	}, widget.AtPointer)
	return open.Get
}

// SongMenu opens the menu of the song that song gives where target is clicked
// with the secondary button, for what is outside the pages.
func (p *Pages) SongMenu(target ui.Element, song func() *model.Track) (held func() bool) {
	return p.contextMenu(target, func() menu {
		if t := ui.Untrack(song); t != nil {
			return p.trackMenu(t)
		}
		return menu{}
	})
}

// SongMenuItems adds the same song actions to an already open menu.
func (p *Pages) SongMenuItems(m *ui.MenuParts, t *model.Track) {
	p.menuItems(m, p.trackMenu(t))
}

// buttonMenu opens a menu below button as it is pressed.
func (p *Pages) buttonMenu(button ui.Element, build func() menu) {
	m := button.MenuBase(ui.NewSignal(false))
	m.Popup(func(panel ui.Element) {
		spec := build()
		p.fillMenu(m, panel, widget.BelowButtonShift(panel, button, spec.height()), spec)
	}, widget.BelowButton)
}

// height is how high the menu is before more comes.
func (spec menu) height() float32 {
	rows, sections, groups := 0, 0, 0
	for _, g := range spec.groups {
		if len(g) > 0 {
			for _, e := range g {
				if e.heading {
					sections++
				} else {
					rows++
				}
			}
			groups++
		}
	}
	if spec.title == "" {
		groups--
	}
	return widget.MenuHeight(rows, max(groups, 0), spec.title != "") + float32(sections)*widget.MenuSectionHeight
}

func (p *Pages) fillMenu(m *ui.MenuParts, panel ui.Element, shift s.Attr, spec menu) {
	widget.MenuPanel(panel, shift, func() { p.menuItems(m, spec) })
}

func (p *Pages) menuItems(m *ui.MenuParts, spec menu) {
	if spec.title != "" {
		radius := float32(6)
		if spec.round {
			radius = 18
		}
		widget.MenuHeader(func(side, _ float32) { widget.Cover(p.Artwork, spec.cover, side, radius) }, spec.title, spec.subtitle)
	}
	if spec.more == nil {
		p.menuGroups(m, spec.groups, spec.title != "")
		return
	}
	type extra struct {
		groups [][]menuEntry
		hide   []string
	}
	more := ui.NewSignalFunc[*extra](nil, nil)
	spec.more(func(groups [][]menuEntry, hide []string) { more.Set(&extra{groups, hide}) })
	ui.Dynamic(func() {
		x := more.Get()
		if x == nil {
			p.menuGroups(m, spec.groups, spec.title != "")
			return
		}
		var base [][]menuEntry
		for _, g := range spec.groups {
			base = append(base, slices.DeleteFunc(slices.Clone(g), func(e menuEntry) bool { return e.id != "" && slices.Contains(x.hide, e.id) }))
		}
		at := min(max(spec.moreAt, 0), len(base))
		groups := append(append(slices.Clone(base[:at]), x.groups...), base[at:]...)
		p.menuGroups(m, groups, spec.title != "")
	})
}

func (p *Pages) menuGroups(m *ui.MenuParts, groups [][]menuEntry, header bool) {
	first := true
	for _, group := range groups {
		if len(group) == 0 {
			continue
		}
		if !first || header {
			widget.MenuLine(m.Separator())
		}
		first = false
		for _, e := range group {
			p.menuEntry(m, e)
		}
	}
}

func (p *Pages) menuEntry(m *ui.MenuParts, e menuEntry) {
	if e.album != nil {
		p.links.WatchAlbum(e.album, func(part widget.LinkPart) {
			if part.Open != nil {
				p.menuEntry(m, menuEntry{icon: e.icon, label: e.label, do: part.Open})
			}
		})
		return
	}
	if e.heading {
		widget.MenuSection(e.label)
		return
	}
	row := widget.MenuRow{Icon: e.icon, Label: e.label, SourceName: e.sourceName, Danger: e.danger, Checked: e.checked, Disabled: e.disabled}
	if len(e.sub) == 0 && e.load == nil {
		item := m.Item()
		if e.disabledReason != nil {
			row.DisabledReason = e.disabledReason(item)
		}
		widget.MenuItem(item, row).OnClick(func() {
			if row.DisabledReason == nil || row.DisabledReason() == "" {
				e.do()
			}
		})
		return
	}
	if e.load == nil {
		widget.Submenu(m, row, widget.MenuHeight(len(e.sub), 0, false), func(sub *ui.MenuParts, _ func(float32)) {
			p.menuGroups(sub, [][]menuEntry{e.sub}, false)
		})
		return
	}
	widget.ScrollSubmenu(m, row, 0, e.load)
}

// trackMenu is the menu of a song. The songs of the computer cannot be liked
// or put in a playlist: only a source can.
func (p *Pages) trackMenu(t *model.Track) menu { return p.trackMenuIn(t, "") }

// trackMenuIn keeps the original playlist visible as a disabled destination.
func (p *Pages) trackMenuIn(t *model.Track, in string) menu {
	if p.Content != nil {
		t = p.Content.EnrichTrackFromCache(t)
	}
	go_ := func(r navigation.Route) func() { return func() { p.open(r) } }
	src := p.links.TrackSource(t)
	var places []menuEntry
	if t.Album.ID != "" || t.FromPlugin() {
		places = append(places, menuEntry{id: "album", icon: "music", label: l10n.ViewAlbum(), album: t})
	}
	var artists []menuEntry
	for _, a := range t.Artists {
		if id := a.NavigationID(src); id != "" && p.links.Can(src, "artist") {
			artists = append(artists, menuEntry{icon: "user", label: a.Name, do: go_(navigation.Route{Page: navigation.Artist, ID: id, Source: src})})
		}
	}
	switch len(artists) {
	case 0:
	case 1:
		places = append(places, menuEntry{id: "artist", icon: "user", label: l10n.ViewArtist(), do: artists[0].do})
	default:
		places = append(places, menuEntry{id: "artist", icon: "user", label: l10n.ViewArtist(), sub: artists})
	}
	if remoteSource(t.Source) && p.Content != nil {
		if p.Content.SourceCan(t.Source, "similar") {
			places = append(places, p.similarEntry(t))
		}
		if p.canDislike(t) {
			places = append(places, p.dislikeEntry(t))
		}
	}
	if sh := p.shareEntry(t); sh.label != "" {
		places = append(places, sh)
	}
	return menu{
		title: t.Title, subtitle: t.ArtistNames(), cover: p.Content.CoverOf(t),
		more: p.pluginEntries(t, in), moreAt: 3,
		groups: [][]menuEntry{
			{
				{id: "play", icon: "play", label: l10n.ActionPlay(), do: func() { p.Playback.PlayTrack(t) }},
				{id: "next", icon: "next", label: l10n.MenuPlayNext(), do: func() {
					p.Playback.PlayNext(t)
					p.Notify(l10n.MenuAddedNext())
				}},
				{id: "queue", icon: "queue", label: l10n.MenuAddToQueue(), do: func() {
					p.Playback.Enqueue(t)
					p.Notify(l10n.MenuAddedToQueue())
				}},
			},
			p.sourceEntries(t, in),
			places,
		},
	}
}

// sourceEntries are what a song's source can do with it: like it, put it in
// a playlist.
func (p *Pages) sourceEntries(t *model.Track, in string) []menuEntry {
	if !remoteSource(t.Source) || p.Content == nil {
		return nil
	}
	can := func(op string) bool { return p.Content.SourceCan(t.Source, op) }
	var out []menuEntry
	if can("like") {
		liked := p.Likes.Has(t.Key())
		icon, label := "heart", l10n.ActionLike()
		if liked {
			icon, label = "heart-filled", l10n.ActionUnlike()
		}
		out = append(out, menuEntry{id: "like", icon: icon, label: label, do: func() { p.Likes.Toggle(t.Key()) }})
	}
	extSources := p.Content.ExternalPlaylistSources(t.Source)
	canOwnAdd := can("addToPlaylist") && (can("createPlaylist") || !p.noPlaylistFor(t))
	if canOwnAdd || len(extSources) > 0 {
		sources := extSources
		if canOwnAdd {
			sources = append([]string{t.Source}, extSources...)
		}
		out = append(out, menuEntry{id: "addToPlaylist", icon: "plus", label: l10n.MenuAddToPlaylist(), load: func(sub *ui.MenuParts, height func(float32), view widget.MenuViewport) {
			p.addToPlaylistMenu(sub, height, view, sources, t, in, canOwnAdd && can("createPlaylist"))
		}})
	}
	return out
}

// Append late sections without remounting ready rows or restarting their
// membership checks. A slow second provider must not block the first.
func (p *Pages) addToPlaylistMenu(sub *ui.MenuParts, height func(float32), view widget.MenuViewport, sources []string, t *model.Track, in string, canCreate bool) {
	type section struct {
		entries []menuEntry
		line    bool
	}
	var ready []*section
	remaining := len(sources)
	open, failed := true, false
	ui.OnCleanup(func() { open = false })
	snapshot := func() []*section {
		if remaining > 0 {
			return append(slices.Clone(ready), &section{[]menuEntry{{label: l10n.StateLoading(), disabled: true}}, len(ready) > 0})
		}
		if failed && len(ready) == 0 {
			return []*section{{entries: []menuEntry{{label: l10n.StateCouldNotLoad(), disabled: true}}}}
		}
		return ready
	}
	var groups *ui.Signal[[]*section]
	for _, target := range sources {
		p.Playlists.Of(target, func(list []model.Playlist, err error) {
			if !open {
				return
			}
			remaining--
			if err != nil {
				failed = true
			} else {
				check := p.Content.PlaylistCheck(target, t)
				sourceName := p.Content.SourceName(target)
				var entries []menuEntry
				for _, pl := range list {
					if !p.ownPlaylist(pl) {
						continue
					}
					entries = append(entries, menuEntry{
						icon: "music", label: pl.Name, sourceName: sourceName,
						disabledReason: func(item ui.Element) func() string {
							return p.playlistReason(view.Visible(item), target, pl, t, in, check)
						},
						do: func() { p.addToSource(target, pl, t) },
					})
				}
				if canCreate && len(ready) == 0 && (target == t.Source || len(entries) > 0) {
					ready = append(ready, &section{entries: []menuEntry{{icon: "plus", label: l10n.MenuCreatePlaylist(), do: func() { p.newList.ask(t) }}}})
				}
				if len(entries) > 0 {
					if sourceName != "" {
						entries = append([]menuEntry{{heading: true, label: sourceName}}, entries...)
					}
					ready = append(ready, &section{entries, len(ready) > 0})
				}
			}
			if groups != nil {
				groups.Set(snapshot())
			}
		})
	}
	// Cache hits above are synchronous. Build the first frame with those rows.
	groups = ui.NewSignalFunc(snapshot(), nil)
	ui.Watch(func() float32 {
		var spec menu
		for _, group := range groups.Get() {
			spec.groups = append(spec.groups, group.entries)
		}
		return spec.height()
	}, func(h, _ float32) { height(h) })
	ui.For(groups.Get, func(g *section) *section { return g }, func(g *section) {
		p.menuGroups(sub, [][]menuEntry{g.entries}, g.line)
	})
}

// noPlaylistFor reports whether it is known already that no playlist can take
// t.
func (p *Pages) noPlaylistFor(t *model.Track) bool {
	return t.Source == p.Content.Source() && !p.Playlists.Loading().Peek() && p.Playlists.Err().Peek() == nil &&
		!slices.ContainsFunc(p.Playlists.List().Peek(), p.ownPlaylist)
}

// playlistReason binds the disabled state to the target list, independent
// of which source the user is currently browsing.
func (p *Pages) playlistReason(visible ui.Reader[bool], target string, pl model.Playlist, t *model.Track, in string, check func(*model.PlaylistDetail) error) func() string {
	if target == t.Source && in != "" && pl.ID == in {
		return l10n.MenuSongExists
	}
	if !p.Content.SourceCan(target, "playlist") {
		if online.PlaylistContains(&model.PlaylistDetail{Playlist: pl}, t) {
			return l10n.MenuSongExists
		}
		return nil
	}
	detail := ui.NewSignal[*playlists.Detail](nil)
	open := true
	ui.OnCleanup(func() { open = false })
	showing := func() bool { return open && visible.Peek() }
	var shownAt time.Time
	ui.Watch(visible.Get, func(shown, _ bool) {
		if shown {
			shownAt = time.Now()
			detail.Set(p.Playlists.Preview(target, pl.ID, showing))
		}
	})
	type membership struct {
		list      *model.PlaylistDetail
		reason    string
		duplicate bool
	}
	checked := ui.NewSignal(membership{})
	ui.Effect(func() {
		d := detail.Get()
		if !visible.Get() || d == nil || d.PreviewPending() || d.PreviewFailed() {
			return
		}
		v := d.Value().Get()
		if v == nil {
			return
		}
		go func() {
			result := membership{list: v, reason: l10n.StateLoadFailed()}
			if v.CompleteFor(target, pl.ID) {
				err := check(v)
				result.reason = playlistCheckReason(err)
				result.duplicate = errors.Is(err, online.ErrPlaylistDuplicate)
			}
			p.Post(func() {
				if !showing() || detail.Peek() != d || d.Value().Peek() != v {
					return
				}
				if result.duplicate {
					p.Playlists.VerifyDuplicate(target, pl.ID, d, shownAt, showing)
				}
				checked.Set(result)
			})
		}()
	})
	reason := ui.NewMemo(func() string {
		d := detail.Get()
		if d == nil || d.PreviewPending() {
			return l10n.StateLoadingShort()
		}
		if d.PreviewFailed() || d.Err().Get() != nil {
			return l10n.StateLoadFailed()
		}
		v := d.Value().Get()
		result := checked.Get()
		if v == nil || result.list != v || result.duplicate && d.PreviewRefreshing() && !d.RecentlyVerified() {
			return l10n.StateLoadingShort()
		}
		return result.reason
	})
	// Disabled rows cannot generate a select event. Record only the duplicate
	// actually presented after verification, never an interim cache match.
	ui.Watch(func() bool {
		d := detail.Get()
		return d != nil && !d.PreviewRefreshing() && reason.Get() == l10n.MenuSongExists()
	}, func(verified, _ bool) {
		if showing() && verified {
			playlists.LogDuplicatePreview(t, checked.Peek().list)
		}
	})
	return reason.Get
}

func playlistCheckReason(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, online.ErrPlaylistDuplicate) {
		return l10n.MenuSongExists()
	}
	if errors.Is(err, model.ErrSourceVerification) {
		return l10n.MatchSecurityVerification()
	}
	if errors.Is(err, online.ErrPlaylistVersion) {
		return l10n.MatchVersionUncertain()
	}
	return l10n.MatchVerificationFailed()
}

// addToSource puts t in a playlist on targetSource.
func (p *Pages) addToSource(targetSource string, pl model.Playlist, t *model.Track) {
	p.Playlists.ChangeTracks(targetSource, pl.ID, func(finish func()) {
		p.Content.AddTrackChecked(targetSource, pl.ID, t, func(d *model.PlaylistDetail, err error) {
			defer finish()
			if d != nil {
				p.Playlists.Confirmed(targetSource, pl.ID, d)
			}
			switch {
			case errors.Is(err, online.ErrPlaylistPending):
				return
			case errors.Is(err, online.ErrPlaylistDuplicate) || errors.Is(err, online.ErrPlaylistVersion) || errors.Is(err, model.ErrSourceVerification):
				p.Notify(playlistCheckReason(err))
			case errors.Is(err, online.ErrPlaylistUnconfirmed):
				p.Playlists.Changed(targetSource, pl.ID)
				p.Notify(l10n.ToastPlaylistUnconfirmed(pl.Name))
			case err != nil:
				p.Notify(l10n.Why(err, l10n.ToastAddToPlaylistFailed(pl.Name)))
			default:
				p.Notify(l10n.ToastAddedToPlaylist(pl.Name))
			}
		})
	})
}

// similarEntry plays songs like t.
func (p *Pages) similarEntry(t *model.Track) menuEntry {
	return menuEntry{id: "similar", icon: "broadcast", label: l10n.MenuPlaySimilar(), do: func() {
		stays := p.Playback.Staying()
		p.Content.SimilarNow(t, func(list []*model.Track, err error) {
			switch {
			case !stays():
			case err != nil:
				p.Notify(l10n.Why(err, l10n.ToastSimilarFailed()))
			case len(list) == 0:
				p.Notify(l10n.ToastNoSimilar())
			default:
				p.Playback.PlayInOrder(playback.Songs{Tracks: append([]*model.Track{t}, list...),
					Origin: model.Origin{Kind: model.FromPlaylist, Name: l10n.SimilarQueueName(t.Title)}})
			}
		})
	}}
}

// dislikeEntry tells a station to play t less: only a song from one can be
// disliked.
func (p *Pages) dislikeEntry(t *model.Track) menuEntry {
	return menuEntry{id: "dislike", icon: "thumbs-down", label: l10n.MenuDislike(), do: func() { p.dislike(t) }}
}

func (p *Pages) canDislike(t *model.Track) bool {
	st, ok := p.Playback.Station()
	return ok && st.Source == t.Source && p.Content.SourceCan(t.Source, "dislike") && p.Playback.Queued(t)
}

func (p *Pages) dislike(t *model.Track) {
	station := ""
	if st, ok := p.Playback.Station(); ok && st.Source == t.Source {
		station = st.ID
	}
	p.Playback.Skip(t)
	p.Content.Dislike(t, station, func(err error) {
		if err != nil {
			p.Notify(l10n.Why(err, l10n.ToastDislikeFailed(p.Plugins.Plugin(t.Source).Info().Name)))
			return
		}
		p.Notify(l10n.ToastDisliked())
	})
}

// playStation plays a station of a source from the song seed, or from first,
// the songs found before.
func (p *Pages) playStation(source, id, name, seed string, first []*model.Track) {
	play := func(tracks []*model.Track) {
		p.Playback.PlayStation(model.Origin{Source: source, ID: id, Name: name}, tracks)
	}
	if len(first) > 0 {
		play(first)
		return
	}
	if t := p.Playback.Current().Peek(); seed == "" && t != nil && t.Source == source {
		seed = t.ID
	}
	stays := p.Playback.Staying()
	p.Content.Station(source, id, seed, func(tracks []*model.Track, err error) {
		switch {
		case !stays():
		case err != nil:
			p.Notify(l10n.Why(err, l10n.ToastStationOpenFailed(name)))
		case len(tracks) == 0:
			p.Notify(l10n.ToastStationEmpty(name))
		default:
			play(tracks)
		}
	})
}

// albumMenu is the menu of an album. The albums of the computer cannot be
// saved: only a source's can.
func (p *Pages) albumMenu(a *model.Album) menu {
	var more []menuEntry
	if p.canSaveAlbum(a) {
		icon, label := "heart", l10n.ActionSaveAlbum()
		if p.marks.at(albumKey(a), a.Saved).Peek() {
			icon, label = "heart-filled", l10n.ActionUnsave()
		}
		more = append(more, menuEntry{icon: icon, label: label, do: func() { p.toggleSaveAlbum(a) }})
	}
	if a.ArtistID != "" {
		more = append(more, menuEntry{icon: "user", label: l10n.ViewArtist(), do: func() {
			p.open(navigation.Route{Page: navigation.Artist, ID: a.ArtistID, Source: a.Source})
		}})
	}
	return menu{
		title: a.Name, subtitle: a.Artist, cover: a.Cover,
		groups: [][]menuEntry{
			{
				{id: "play", icon: "play", label: l10n.ActionPlay(), do: func() { p.playAlbum(a, false) }},
				{icon: "shuffle", label: l10n.ActionShuffle(), do: func() { p.playAlbum(a, true) }},
			},
			more,
		},
	}
}

// artistMenu is the menu of an artist of the library.
func (p *Pages) artistMenu(a *model.Artist, subtitle string) menu {
	songs := func() playback.Songs {
		work, _ := p.Library.Work(a.ID)
		return playback.Songs{Tracks: work.Songs, Origin: model.Origin{Kind: model.FromLibrary}}
	}
	return menu{
		title: a.Name, subtitle: subtitle, cover: a.Cover, round: true,
		groups: [][]menuEntry{
			{
				{id: "play", icon: "play", label: l10n.ActionPlay(), do: func() { p.Playback.PlayInOrder(songs()) }},
				{icon: "shuffle", label: l10n.ActionShuffle(), do: func() { p.Playback.PlayShuffled(songs()) }},
			},
			{{icon: "user", label: l10n.ViewArtist(), do: func() { p.open(navigation.Route{Page: navigation.Artist, ID: a.ID, Source: a.Source}) }}},
		},
	}
}

// playlistMenu is the menu of a playlist, with meta under its name: save only
// for one of someone else, rename and delete only for one of the user's own,
// as far as the source lets them.
func (p *Pages) playlistMenu(pl model.Playlist, meta string, play, shuffle func()) menu {
	m := menu{
		title: pl.Name, subtitle: meta, cover: pl.Cover,
		groups: [][]menuEntry{{
			{id: "play", icon: "play", label: l10n.ActionPlay(), do: play},
			{icon: "shuffle", label: l10n.ActionShuffle(), do: shuffle},
		}},
	}
	if p.canSavePlaylist(pl) {
		icon, label := "heart", l10n.ActionSavePlaylist()
		if p.Playlists.Saved(pl.Source, pl.ID) {
			icon, label = "heart-filled", l10n.ActionUnsave()
		}
		m.groups = append(m.groups, []menuEntry{{icon: icon, label: label, do: func() { p.toggleSavePlaylist(pl) }}})
	}
	var own []menuEntry
	if !pl.Fixed && !pl.NoReorder && p.canReorderGroup(pl.Source, pl.Mine) {
		if !p.isFirstMovablePlaylist(pl) {
			own = append(own, menuEntry{icon: "chevron-up", label: l10n.MenuPinPlaylistTop(), do: func() { p.pinPlaylistTop(pl) }})
		}
		own = append(own, menuEntry{icon: "queue", label: l10n.MenuReorderPlaylists(), do: func() { p.asks.reorder(pl.Source, pl.Mine) }})
	}
	if p.ownPlaylist(pl) && (p.Playlists.Can(pl.Source, playlists.OpUpdate) || p.Playlists.Can(pl.Source, playlists.OpUpdateCover)) {
		own = append(own, menuEntry{icon: "edit", label: l10n.MenuEditPlaylist(), do: func() { p.asks.edit(pl) }})
	} else if p.ownPlaylist(pl) && p.Playlists.Can(pl.Source, playlists.OpRename) {
		own = append(own, menuEntry{icon: "edit", label: l10n.MenuRenamePlaylist(), do: func() { p.asks.rename(pl) }})
	}
	if p.ownPlaylist(pl) && p.Playlists.Can(pl.Source, playlists.OpDelete) {
		own = append(own, menuEntry{icon: "trash", label: l10n.MenuDeletePlaylist(), danger: true, do: func() { p.asks.remove(pl) }})
	}
	if len(own) > 0 {
		m.groups = append(m.groups, own)
	}
	return m
}

// ownPlaylist reports whether a playlist is one the user may change.
func (p *Pages) ownPlaylist(pl model.Playlist) bool { return pl.Mine && !pl.Fixed }

// playlistTrackMenu is the menu of a song of a playlist, which takes it out
// of one of the user's own.
func (p *Pages) playlistTrackMenu(pl model.Playlist, t *model.Track) menu {
	m := p.trackMenuIn(t, pl.ID)
	if p.ownPlaylist(pl) && p.Playlists.Can(pl.Source, playlists.OpRemove) {
		m.groups = append(m.groups, []menuEntry{{id: "remove", icon: "close", label: l10n.MenuRemoveFromList(), danger: true, do: func() {
			p.Playlists.Remove(pl.Source, pl.ID, t, func(err error) {
				if err != nil {
					p.Notify(l10n.Why(err, l10n.RemoveFromListFail()))
					return
				}
				p.Notify(l10n.RemovedFromList())
			})
		}}})
	}
	return m
}

// newList asks for the name of a playlist to make, optionally with a song in it.
type newList struct {
	open   *ui.Signal[bool]
	with   *ui.Signal[*model.Track]
	source *ui.Signal[string]
}

func (n *newList) ask(t *model.Track) {
	n.with.Set(t)
	if t != nil {
		n.source.Set(t.Source)
	}
	n.open.Set(true)
}

func (n *newList) askEmpty(source string) {
	n.with.Set(nil)
	n.source.Set(source)
	n.open.Set(true)
}

// newListDialog is the dialog of newList.
func (p *Pages) newListDialog() {
	n := p.newList
	widget.Dialog(n.open, "music", l10n.MenuCreatePlaylist(), func() widget.DialogAction {
		t := ui.Untrack(n.with.Get)
		src := ui.Untrack(n.source.Get)
		name := ui.NewSignal("")
		done := func() {
			v := strings.TrimSpace(ui.Untrack(name.Get))
			if v == "" {
				return
			}
			n.open.Set(false)
			if t != nil {
				p.Content.CreatePlaylistWith(t, v, func(err error) {
					if errors.Is(err, online.ErrPlaylistUnconfirmed) {
						p.Playlists.Changed(t.Source, "")
						p.Notify(l10n.ToastPlaylistUnconfirmed(v))
						return
					}
					if err != nil {
						p.Notify(l10n.Why(err, l10n.ToastCreatePlaylistFailed()))
						return
					}
					p.Playlists.Changed(t.Source, "")
					p.Notify(l10n.ToastPlaylistCreated(v))
				})
				return
			}
			if src == "" {
				src = p.Content.Source()
			}
			p.Content.CreatePlaylist(src, v, func(_ *model.Playlist, err error) {
				if err != nil {
					p.Notify(l10n.Why(err, l10n.ToastCreatePlaylistFailed()))
					return
				}
				p.Playlists.Changed(src, "")
				p.Notify(l10n.ToastPlaylistCreated(v))
			})
		}
		widget.DialogField(name, l10n.MenuPlaylistNamePlaceholder(), widget.NameLimit, done)
		btnLabel := l10n.MenuCreateAndAdd()
		if t == nil {
			btnLabel = l10n.ActionCreate()
		}
		return widget.DialogAction{Label: btnLabel, Do: done, Ready: func() bool { return strings.TrimSpace(name.Get()) != "" }}
	})
}

func makeNewList() *newList {
	return &newList{
		open:   ui.NewSignal(false),
		with:   ui.NewSignalFunc[*model.Track](nil, nil),
		source: ui.NewSignal(""),
	}
}

// menuIcons are the built-in icons a plugin's menu items may show.
var menuIcons = []string{"arrow-left", "arrow-right", "broadcast", "check-circle", "check", "clock", "close", "compass", "edit",
	"grid", "heart-filled", "heart", "home", "info", "library", "mcp", "more", "music", "mute", "next", "pause", "play", "plugin",
	"plus-circle", "plus", "previous", "queue", "repeat", "repeat-one", "search", "settings", "shuffle", "thumbs-down", "trending",
	"user", "volume"}

// pluginEntries brings what t's source adds to its menu, shown in playlist.
func (p *Pages) pluginEntries(t *model.Track, playlist string) func(func([][]menuEntry, []string)) {
	if !remoteSource(t.Source) || p.Content == nil || !p.Content.SourceCan(t.Source, "trackMenu") {
		return nil
	}
	return func(done func([][]menuEntry, []string)) {
		p.Content.TrackMenu(t, playlist, func(m *model.TrackMenu) {
			var items []menuEntry
			for _, e := range m.Items {
				if e.ID == "" || e.Title == "" {
					continue
				}
				icon := e.Icon
				if !slices.Contains(menuIcons, icon) {
					icon = "plugin"
				}
				items = append(items, menuEntry{icon: icon, label: e.Title, danger: e.Danger, do: func() { p.runMenuAction(t, e, playlist) }})
			}
			done([][]menuEntry{items}, m.Hide)
		})
	}
}

// runMenuAction runs an item a plugin added to the menu of t, and does what
// it says.
func (p *Pages) runMenuAction(t *model.Track, e model.MenuEntry, playlist string) {
	stays := p.Playback.Staying()
	p.Content.MenuAction(t, e.ID, playlist, func(r *model.MenuResult, err error) {
		if err != nil {
			p.Notify(l10n.Why(err, l10n.ToastActionFailed(e.Title)))
			return
		}
		if r.Copy != "" && p.Copy != nil {
			p.Copy(r.Copy)
		}
		switch {
		case r.Toast != "":
			p.Notify(r.Toast)
		case r.Copy != "":
			p.Notify(l10n.StateCopied())
		}
		if r.OpenKind != "" && r.OpenID != "" {
			pages := map[string]navigation.Page{"album": navigation.Album, "artist": navigation.Artist, "playlist": navigation.Playlist}
			if page, ok := pages[r.OpenKind]; ok {
				p.open(navigation.Route{Page: page, ID: r.OpenID, Source: t.Source})
			}
		}
		if !stays() {
			return
		}
		var playable []*model.Track
		for _, x := range r.Tracks {
			if p.canPlay(x) {
				playable = append(playable, x)
			}
		}
		name := r.Name
		if name == "" {
			name = e.Title
		}
		if r.Station != "" {
			p.playStation(t.Source, r.Station, name, r.Seed, nil)
			return
		}
		if len(playable) > 0 {
			p.Playback.PlayInOrder(playback.Songs{Tracks: playable, Origin: model.Origin{Kind: model.FromPlaylist, Name: name}})
		}
	})
}
