package shell_test

import (
	"testing"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/app/navigation"
	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/l10n"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/links"
)

const albumFallbackSource = `
 const single={id:"34678226",name:"Celestial Legends - Single",imageUrl:"https://example.invalid/single.jpg"}
 const long={id:"411349433",name:"Lullaby of the Moon - Orchestral Diana Theme",artists:[{name:"David Vitas"}],album:single,duration:235546}
 const short={...long,id:"1439808848",duration:228884,album:{id:"87900938",name:"Celestial Legends"}}
 export async function search({query}){
  await new Promise(r=>setTimeout(r,100))
  return {tracks:[query===long.name?long:short]}
 }
 export function album(){return {album:single,tracks:[long]}}
 export function stream(){return {url:"https://example.invalid/test"}}
`

func TestKugouPlaylistAlbumFallback(t *testing.T) {
	for _, via := range []string{"column", "menuWhileLoading"} {
		t.Run(via, func(t *testing.T) {
			w := openSources(t)
			w.addSource("kugou-lite", `
 const song={id:"kg",name:"Lullaby of the Moon",artists:[{name:"Elsie Lovelock"},{name:"David Vitas"}],duration:235000}
 export function playlists(){return [{id:"list",name:"Fantasy",mine:true}]}
 export function playlist(){return {id:"list",name:"Fantasy",mine:true,tracks:[song]}}
 export function album(){throw Error("foreign album ID sent to Kugou")}
 export function stream(){return {url:"https://example.invalid/test"}}
 `)
			w.addSource("netease", albumFallbackSource)
			w.use("kugou-lite")
			w.app.Navigation.Go(navigation.Route{Page: navigation.Playlist, ID: "list", Source: "kugou-lite"})
			w.waitFor("Lullaby of the Moon")
			if via == "column" {
				w.waitFor("Celestial Legends - Single")
				w.click("Celestial Legends - Single")
			} else {
				w.rightClick("Lullaby of the Moon")
				w.waitFor(l10n.ViewAlbum())
				w.choose(l10n.ViewAlbum())
			}
			w.waitFor("Lullaby of the Moon - Orchestral Diana Theme")
			if route := w.app.Navigation.Route().Peek(); route.Page != navigation.Album || route.Source != "netease" || route.ID != "34678226" {
				t.Fatalf("wrong album route: %+v", route)
			}
			if w.app.Content.Source() != "kugou-lite" {
				t.Error("opening an album changed the active source")
			}
		})
	}
}

func TestKugouNowPlayingAlbumFallback(t *testing.T) {
	opts := `,"qualities":[{"id":"standard","label":"standard","default":true}]`
	kg := writeQualityPlugin(t, "kugou-lite", opts, `export function album(){throw Error("foreign album ID sent to Kugou")}
 export function stream(){return {url:"https://example.invalid/test",quality:"standard"}}
 export function qualities(){return [{id:"standard",available:true}]}`)
	ne := writeQualityPlugin(t, "netease", opts, albumFallbackSource)
	w, _ := openWithOnlineQuality(t, kg, "kugou-lite", newTestQualityStreams())
	pkg, err := w.plugins.Installer.FromFolder(ne)
	if err != nil {
		t.Fatal(err)
	}
	if err = w.plugins.Install(pkg); err != nil {
		t.Fatal(err)
	}
	w.step(200 * time.Millisecond)
	song := &model.Track{Source: "kugou-lite", ID: "kg", Title: "Lullaby of the Moon", Artists: []model.ArtistRef{{Name: "Elsie Lovelock"}, {Name: "David Vitas"}}, Duration: 235 * time.Second, Cover: "https://singerimg.kugou.com/uploadpic/softhead/blank.jpg"}
	w.playback.PlayTrack(song)
	w.app.Navigation.OpenNowPlaying(navigation.Lyrics)
	w.waitFor("Celestial Legends - Single")
	l := links.Links{Content: w.app.Content, Navigation: w.app.Navigation}
	part := l.Album(song)[0]
	if part.Text != "Celestial Legends - Single" || part.Open == nil || l.Title(song)[0].Open == nil {
		t.Fatalf("missing album link: %q, opens=%t", part.Text, part.Open != nil)
	}
	if song.Album.ID != "" || song.Album.Name != "" || l.TrackSource(song) != "kugou-lite" || song.Fallback != nil {
		t.Fatalf("corrupted track: %+v", song)
	}
	w.click("更多")
	w.choose(l10n.ViewAlbum())
	w.waitFor("Lullaby of the Moon - Orchestral Diana Theme")
	if route := w.app.Navigation.Route().Peek(); route.Page != navigation.Album || route.Source != "netease" || route.ID != "34678226" || w.app.Navigation.NowPlaying().Peek() {
		t.Fatalf("wrong album route: %+v", route)
	}
}

// A native album ID is enough to recover the name without guessing a
// different release from another provider.
func TestKugouAlbumIDWithoutName(t *testing.T) {
	w := openSources(t)
	w.addSource("kugou-lite", `
 const song={id:"kg",name:"A Celtic Lore",artists:[{name:"Adrian von Ziegler"}],album:{id:"6589950",imageUrl:"https://example.invalid/album.jpg"},duration:199967}
 export function playlists(){return [{id:"list",name:"Fantasy",mine:true}]}
 export function playlist(){return {id:"list",name:"Fantasy",mine:true,tracks:[song]}}
 export function album({id}){if(id!=="6589950")throw Error("wrong native ID");return {album:{id,name:"The Celtic Collection"},tracks:[song]}}
 export function stream(){return {url:"https://example.invalid/test"}}
 `)
	w.use("kugou-lite")
	w.app.Navigation.Go(navigation.Route{Page: navigation.Playlist, ID: "list", Source: "kugou-lite"})
	w.waitFor("A Celtic Lore")
	w.waitFor("The Celtic Collection")
	w.click("The Celtic Collection")
	w.until(func() bool {
		r := w.app.Navigation.Route().Peek()
		return r.Page == navigation.Album && r.Source == "kugou-lite" && r.ID == "6589950"
	})
}
