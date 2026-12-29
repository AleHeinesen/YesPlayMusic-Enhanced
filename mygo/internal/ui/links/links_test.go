package links

import (
	"net/url"
	"testing"

	"github.com/qier222/YesPlayMusic/mygo/internal/app/navigation"
	"github.com/qier222/YesPlayMusic/mygo/internal/app/online"
	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

func TestNamesOpenTheirPages(t *testing.T) {
	nav := navigation.New()
	l := Links{Navigation: nav}
	song := &model.Track{Source: model.SourceLocal, Title: "Song", Album: model.AlbumRef{ID: "al", Name: "Album"},
		Artists: []model.ArtistRef{{ID: "a1", Name: "One"}, {Name: "Two"}}}
	artists := l.Artists(song)
	if len(artists) != 3 || artists[1].Text != ", " || artists[1].Open != nil || artists[2].Open != nil {
		t.Fatalf("artists %+v", artists)
	}
	nav.OpenNowPlaying(navigation.Lyrics)
	artists[0].Open()
	if r := nav.Route().Peek(); r.Page != navigation.Artist || r.ID != "a1" || nav.NowPlaying().Peek() {
		t.Errorf("at %+v", r)
	}
	l.Title(song)[0].Open()
	if r := nav.Route().Peek(); r.Page != navigation.Album || r.ID != "al" {
		t.Errorf("at %+v", r)
	}
	// No plugin is there to show its pages.
	song.Source = "gone"
	if l.Album(song)[0].Open != nil {
		t.Error("links to a source that is gone")
	}
}

func TestFallbackTrackRoutesAlbumAndArtistToFallbackSourceOnly(t *testing.T) {
	nav := navigation.New()
	l := Links{Navigation: nav}
	// When Fallback.Source is set, TrackSource always returns it (never falling
	// back to t.Source so cross-platform album/artist IDs never collide).
	tr := &model.Track{
		Source:   "kugou-lite",
		ID:       "hash|0|0|144",
		Title:    "精卫琵琶版",
		Artists:  []model.ArtistRef{{ID: "32977699", Name: "Jakub狗子哥"}},
		Album:    model.AlbumRef{ID: "156739918", Name: "精卫"},
		Fallback: &model.TrackRef{Source: "netease", ID: "2007733647"},
	}
	if got := l.TrackSource(tr); got != "netease" {
		t.Fatalf("TrackSource = %q, want netease", got)
	}
	// With Content nil (netease unavailable), neither Album nor Artist falls back to kugou-lite.
	if l.Album(tr)[0].Open != nil {
		t.Fatal("Album link must not fall back to t.Source when Fallback.Source is unavailable")
	}
	if l.Artists(tr)[0].Open != nil {
		t.Fatal("Artist link must not fall back to t.Source when Fallback.Source is unavailable")
	}
}

func TestFrom(t *testing.T) {
	l := Links{Navigation: navigation.New()}
	for _, x := range []struct {
		o     model.Origin
		parts int
		opens bool
	}{
		{model.Origin{Kind: model.FromAlbum, ID: "al", Name: "Album"}, 2, true},
		{model.Origin{Kind: model.FromPlaylist, Name: "Songs like these"}, 2, false},
		{model.Origin{Kind: model.FromStation, ID: "fm", Name: "FM"}, 2, false},
		{model.Origin{Kind: model.FromLibrary}, 2, false},
		{model.Origin{}, 0, false},
	} {
		got := l.From(x.o)
		if len(got) != x.parts || x.parts > 0 && (got[1].Open != nil) != x.opens {
			t.Errorf("%+v gives %+v", x.o, got)
		}
	}
}

func TestCachedKugouAlbumWithoutDestinationPlugin(t *testing.T) {
	c := &online.Content{Data: &online.Data{Dir: t.TempDir()}, Plugin: func(string) *plugin.Source { return nil }}
	l := Links{Navigation: navigation.New(), Content: c}
	song := &model.Track{Source: "kugou-lite", ID: "cloud", Title: "Orbit"}
	c.Data.Put("cover/v2/"+url.PathEscape(song.Key()), online.PolicyCover, online.CoverMeta{Album: "Lunar", Source: "netease", AlbumID: "123", DisplayOnly: true})
	part := l.Album(song)[0]
	if part.Text != "Lunar" || part.Open != nil || l.Title(song)[0].Open != nil {
		t.Fatalf("disabled provider: %+v", part)
	}
}
