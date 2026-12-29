// Package links makes the names of a song's album and artists, and of where
// the queue came from, open their pages.
package links

import (
	"github.com/egoist/mygo/ui"

	"github.com/qier222/YesPlayMusic/mygo/internal/app/navigation"
	"github.com/qier222/YesPlayMusic/mygo/internal/app/online"
	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/l10n"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/widget"
)

// Links opens pages, closing Now Playing over them. Content may be nil
// without online sources.
type Links struct {
	Navigation *navigation.Navigation
	Content    *online.Content
}

// Can is whether source has pages of a kind: the library has all.
func (l Links) Can(source, op string) bool {
	return source == "" || source == model.SourceLocal || l.Content != nil && l.Content.Plugin != nil && l.Content.SourceCan(source, op)
}

func (l Links) part(text string, page navigation.Page, op, source, id string) widget.LinkPart {
	p := widget.LinkPart{Text: text}
	if id != "" && l.Can(source, op) {
		p.Open = func() {
			l.Navigation.CloseNowPlaying()
			l.Navigation.Go(navigation.Route{Page: page, ID: id, Source: source})
		}
	}
	return p
}

// TrackSource is the source plugin that owns a track's album and artist IDs.
// When t carries an explicit Fallback (e.g. a cross-source track added to
// another platform's playlist), its Album.ID and Artists[].ID belong to
// Fallback.Source — never fall back to t.Source or we would send another
// platform's numeric ID to the wrong service.
func (l Links) TrackSource(t *model.Track) string {
	return t.MetadataSource()
}

// Title is a song's title, which opens its album.
func (l Links) Title(t *model.Track) []widget.LinkPart {
	a := l.Content.DisplayAlbum(t)
	return []widget.LinkPart{l.part(t.Title, navigation.Album, "album", a.Source, a.ID)}
}

func (l Links) albumPart(a online.AlbumDisplay) widget.LinkPart {
	return l.part(a.Name, navigation.Album, "album", a.Source, a.ID)
}

// Album returns the name and link together, even for a restored queue.
func (l Links) Album(t *model.Track) []widget.LinkPart {
	return []widget.LinkPart{l.albumPart(l.Content.DisplayAlbum(t))}
}

// WatchAlbum refreshes just the label or action when a lookup finishes.
// A change of owner or ID matters even if the new name is identical.
func (l Links) WatchAlbum(t *model.Track, show func(widget.LinkPart)) {
	ui.DynamicOn(func() online.AlbumDisplay { return l.Content.DisplayAlbum(t) }, func(a online.AlbumDisplay) {
		// Compact Kugou rows may already identify a release but omit its
		// name. The normal album cache coalesces rows from the same release.
		if a.Source == "kugou-lite" && a.ID != "" && a.Name == "" && l.Can(a.Source, "album") && l.Content.Data != nil && l.Content.Post != nil {
			result := l.Content.Album(a.Source, a.ID)
			ui.DynamicOn(result.Value().Get, func(page *model.AlbumPage) {
				label := a
				if page != nil && page.Album != nil && page.Album.Source == a.Source && page.Album.ID == a.ID {
					label.Name = page.Album.Name
				}
				show(l.albumPart(label))
			})
			return
		}
		show(l.albumPart(a))
	})
}

// Artists are a song's artists, each opening their own page.
func (l Links) Artists(t *model.Track) []widget.LinkPart {
	src := l.TrackSource(t)
	var out []widget.LinkPart
	for i, a := range t.Artists {
		if i > 0 {
			out = append(out, widget.LinkPart{Text: ", "})
		}
		out = append(out, l.part(a.Name, navigation.Artist, "artist", src, a.NavigationID(src)))
	}
	return out
}

// From says where the queue came from, and opens it when it is an album or a
// playlist. It is nil when that is not known.
func (l Links) From(o model.Origin) []widget.LinkPart {
	name := o.Name
	if o.Kind == model.FromLibrary {
		name = l10n.NavLibrary()
	}
	if name == "" {
		return nil
	}
	part := widget.LinkPart{Text: name}
	switch o.Kind {
	case model.FromAlbum:
		part = l.part(name, navigation.Album, "album", o.Source, o.ID)
	case model.FromFolder:
		if o.ID != "" {
			part.Open = func() {
				l.Navigation.CloseNowPlaying()
				l.Navigation.Go(navigation.Route{Page: navigation.Folder, ID: o.ID, Source: model.SourceLocal})
			}
		}
	case model.FromPlaylist:
		part = l.part(name, navigation.Playlist, "playlist", o.Source, o.ID)
	}
	return []widget.LinkPart{{Text: l10n.FromPrefix()}, part}
}
