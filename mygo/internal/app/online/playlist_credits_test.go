package online

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	trackmatch "github.com/AleHeinesen/music-track-match/reference/go"
	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

func creditCatalog(t *testing.T) (*Content, *plugin.Source, *model.Track) {
	t.Helper()
	kg := startStatsTestPlugin(t, "kugou-lite", `
 let calls=0, attempts=0
 export async function search({query,signal}){
   if(query==="counter")return {tracks:[{id:"count",name:String(attempts)}]}
   attempts++
   if (query!=="Lullaby of the Moon David Vitas") throw Error("wrong reverse query")
   const fault=host.setting("fault")
   if(fault==="stall" && attempts===1) return new Promise(resolve=>signal.addEventListener("abort",()=>resolve({tracks:[]})))
   if(fault==="busy" && attempts===1)throw Error("search HTTP 503")
   if(fault==="limit")throw Error("search HTTP 429")
   if(fault==="auth")throw Object.assign(Error("sign in"),{code:"signIn"})
   if(fault==="offline")throw Error("temporarily offline")
   if(!fault && ++calls>1)throw Error("repeated reverse query")
   const original={id:"0123456789abcdef0123456789abcdef|0|99|235",name:"Lullaby of the Moon",artists:[{name:"Elsie Lovelock"},{name:"David Vitas"}],duration:235000}
   const other={...original,id:"another"}
   return {partial:fault==="partial",tracks:fault==="wrong"?[other]:fault==="tie"?[original,other]:[original]}
 }`)
	ne := startStatsTestPlugin(t, "netease", `
 const name="Lullaby of the Moon - Orchestral Diana Theme"
 const artists=[{name:"David Vitas"}]
 const long={id:"411349433",name,artists,album:{id:"34678226",name:"Celestial Legends - Single"},duration:235546}
 const short={id:"1439808848",name,artists,album:{id:"87900938",name:"Celestial Legends"},duration:228884}
 let searches=0, albums=0, added=false, writes=0
 export function search({query}) {
   if(++searches>2)throw Error("repeated search")
   return {tracks:[query===name?long:short],more:true,nextOffset:50}
 }
 export function album({id}){
   const fault=host.setting("fault")
   albums++
   if(fault==="busyAlbum" && albums===1)throw Error("album HTTP 503")
   if(albums>(fault==="busyAlbum"?2:1)||id!==long.album.id)throw Error("unexpected album request")
   const song=fault==="wrongAlbum"?{...long,album:short.album}:fault==="live"?{...long,name:name+" (Live)"}:long
   return {album:long.album,tracks:[song,{...long,id:"unrelated",name:fault==="ambiguous"?name:"Unrelated"}]}
 }
 export function playlists(){return []}
 export function playlist({id}){
   return {id,name:[searches,albums,writes].join("/"),tracks:added?[short,long]:[short]}
 }
 export function addToPlaylist({id,trackIds}){
   if(trackIds.join()!==long.id)throw Error("wrong release")
   writes++
   if(id!=="ignored")added=true
 }
 export function removeFromPlaylist(){added=false}
 export function qualities(){return [{id:"standard",available:true}]}
 `)
	plugins := map[string]*plugin.Source{kg.ID(): kg, ne.ID(): ne}
	c := &Content{Data: &Data{Dir: t.TempDir()}, Plugin: func(id string) *plugin.Source { return plugins[id] }}
	tr := &model.Track{Source: kg.ID(), ID: "0123456789abcdef0123456789abcdef|0|88|235", Title: "Lullaby of the Moon", Artists: []model.ArtistRef{{Name: "Elsie Lovelock"}, {Name: "David Vitas"}}, Duration: 235 * time.Second}
	return c, ne, tr
}

func TestPlaylistIncompleteCredits(t *testing.T) {
	for _, mode := range []string{"cold", "afterPlayback", "restoredAlbumName"} {
		t.Run(mode, func(t *testing.T) {
			c, s, tr := creditCatalog(t)
			if mode == "restoredAlbumName" {
				tr.Album.Name = "Celestial Legends - Single"
			}
			if mode == "afterPlayback" {
				m, ok, e := c.findAlternative(s, tr, tr.Key(), "zh-CN")
				if e != nil || !ok || m.TrackID != "411349433" || m.Evidence.SafeForWrite() {
					t.Fatalf("listening match %+v, %v", m, e)
				}
			}
			check := func(want error) {
				t.Helper()
				d, e := s.Playlist("list")
				if e != nil {
					t.Fatal(e)
				}
				if got := c.PlaylistCheck(s.ID(), tr)(d); got != want {
					t.Fatalf("menu = %v, want %v", got, want)
				}
			}
			check(nil)
			c = &Content{Data: &Data{Dir: c.Data.Dir}, Plugin: c.Plugin}
			check(nil)
			write := func(id string, want error) {
				t.Helper()
				d, e := c.writePlaylistTrack(s.ID(), playlistTarget{c.Space(s.ID()), id}, tr, false)
				if e != want || e == nil && (len(d.Rows) != 2 || d.Rows[1].Track.ID != "411349433") {
					t.Fatalf("write = %v, %v", d, e)
				}
			}
			write("list", nil)
			check(ErrPlaylistDuplicate)
			write("list", ErrPlaylistDuplicate)
			if e := s.RemoveFromPlaylist("list", []string{"411349433"}); e != nil {
				t.Fatal(e)
			}
			check(nil)
			write("ignored", ErrPlaylistUnconfirmed)
			check(nil)
			write("list", nil)
			check(ErrPlaylistDuplicate)
			d, e := s.Playlist("list")
			if e != nil || d.Name != "2/1/3" {
				t.Fatalf("searches/albums/writes: %+v %v", d, e)
			}
			if err := c.Data.Clear(); err != nil {
				t.Fatal(err)
			}
			if v, _ := c.catalogSong(s, "list", tr); v != nil {
				t.Fatal("confirmed identity survived clearing the cache")
			}
		})
	}
}

func TestPlaylistIncompleteCreditsRequireCorroboration(t *testing.T) {
	for _, fault := range []string{"wrong", "tie", "partial", "offline", "ambiguous", "wrongAlbum", "live"} {
		t.Run(fault, func(t *testing.T) {
			c, s, tr := creditCatalog(t)
			if _, ok, e := c.findAlternative(s, tr, tr.Key(), "zh-CN"); !ok || e != nil {
				t.Fatal("no playback match", e)
			}
			for _, src := range []*plugin.Source{s, c.Plugin(tr.Source)} {
				if e := src.SetSetting("fault", fault); e != nil {
					t.Fatal(e)
				}
			}
			if got, e := c.writePlaylistTrack(s.ID(), playlistTarget{c.Space(s.ID()), "list"}, tr, false); e == nil || got != nil {
				t.Fatal("unconfirmed edit", got, e)
			}
			d, e := s.Playlist("list")
			if e != nil || d.Name != "2/1/0" {
				t.Fatalf("searches/albums/writes: %+v %v", d, e)
			}
			if fault == "offline" || fault == "partial" {
				if e := c.Plugin(tr.Source).SetSetting("fault", ""); e != nil {
					t.Fatal(e)
				}
				if v, e := c.catalogSong(s, "list", tr); v == nil || v.ID != "411349433" || e != nil {
					t.Fatal("failed request blocked retry", v, e)
				}
			}
		})
	}
}

func TestPlaylistAttributionChecksBothReleases(t *testing.T) {
	const code = `
 const label="【手风琴】八方旅人"
 const title="【手风琴】Octopath Traveler - Primrose, the Dancer"
 const artists=[{name:"风流先森"}]
 const record={id:original?"src":"dst",name:title+(original?"":"（翻自 西木康智）"),artists,album:{id:original?"original":"target",name:label},duration:original?184398:184362}
 export function album({id}){
   const mode=host.setting("mode")
   const released=mode==="differentYear"&&original?"2015-08-10":"2019-08-10"
   return {album:{id,name:label,released,artists},tracks:original&&mode==="wrongId"?[{...record,id:"other"}]:[record]}
 }
 export function search({kind}){return kind==="albums"?{albums:[]}:{tracks:[record]}}
 `
	for _, mode := range []string{"same", "differentYear", "wrongId"} {
		t.Run(mode, func(t *testing.T) {
			k := startStatsTestPlugin(t, "kugou-lite", "const original=true;"+code)
			n := startStatsTestPlugin(t, "netease", "const original=false;"+code)
			mods := map[string]*plugin.Source{k.ID(): k, n.ID(): n}
			c := &Content{Data: &Data{Dir: t.TempDir()}, Plugin: func(id string) *plugin.Source { return mods[id] }}
			r, e := k.Search("Primrose", model.SearchTracks, 0)
			if e != nil {
				t.Fatal(e)
			}
			if e = k.SetSetting("mode", mode); e != nil {
				t.Fatal(e)
			}
			v, e := c.catalogSong(n, "list", r.Tracks[0])
			if mode == "same" {
				if e != nil || v == nil || v.ID != "dst" {
					t.Fatal("verified attribution rejected", v, e)
				}
			} else if v != nil || e == nil {
				t.Fatal("conflicting releases accepted", v, e)
			}
		})
	}
}

// Every visible row waits for the same edition lookup. A stalled reverse
// search must recover while the menu is still open, without a retry per row.
func TestPlaylistSharedCreditVerification(t *testing.T) {
	for _, mode := range []string{"stall", "busy", "busyAlbum", "offline", "limit", "auth", "tie", "partial"} {
		t.Run(mode, func(t *testing.T) {
			c, s, tr := creditCatalog(t)
			origin := c.Plugin(tr.Source)
			if _, ok, e := c.findAlternative(s, tr, tr.Key(), "zh-CN"); !ok || e != nil {
				t.Fatal("no playback match", e)
			}
			for _, src := range []*plugin.Source{s, origin} {
				if e := src.SetSetting("fault", mode); e != nil {
					t.Fatal(e)
				}
			}
			check := c.PlaylistCheck(s.ID(), tr)
			var wg sync.WaitGroup
			for i := range 23 {
				wg.Go(func() {
					d := &model.PlaylistDetail{Playlist: model.Playlist{ID: fmt.Sprint(i), Source: s.ID()}}
					if i == 0 {
						d.Tracks = []*model.Track{{Source: s.ID(), ID: "411349433"}}
					}
					err := check(d)
					var se *model.SourceError
					switch mode {
					case "stall", "busy", "busyAlbum":
						if i == 0 && err != ErrPlaylistDuplicate || i != 0 && err != nil {
							t.Errorf("row %d: %v", i, err)
						}
					case "offline":
						if err == nil || err == ErrPlaylistDuplicate {
							t.Errorf("unsafe offline verdict %v", err)
						}
					case "limit":
						if !errors.Is(err, trackmatch.ErrRateLimited) {
							t.Errorf("expected rate limit, got %v", err)
						}
					case "auth":
						if !errors.As(err, &se) || se.Kind != model.SourceSignIn {
							t.Errorf("expected sign-in error, got %v", err)
						}
					default:
						if err != ErrPlaylistVersion {
							t.Errorf("expected uncertainty, got %v", err)
						}
					}
				})
			}
			wg.Wait()
			want := "1"
			if mode == "stall" || mode == "busy" || mode == "offline" {
				want = "2"
			}
			if mode == "offline" {
				if err := origin.SetSetting("fault", ""); err != nil {
					t.Fatal(err)
				}
				d := &model.PlaylistDetail{Playlist: model.Playlist{ID: "after", Source: s.ID()}}
				if err := check(d); err == nil {
					t.Fatal("retry storm during backoff")
				}
				time.Sleep(3100 * time.Millisecond)
				if err := check(d); err != nil {
					t.Fatal("menu kept a transient failure", err)
				}
				want = "3"
			}
			if mode == "stall" || mode == "busy" || mode == "busyAlbum" {
				restarted := &Content{Plugin: c.Plugin, Data: &Data{Dir: c.Data.Dir}}
				d, err := s.Playlist("fresh")
				if err != nil || restarted.PlaylistCheck(s.ID(), tr)(d) != nil {
					t.Error("recovered verification did not survive reopening")
				}
			}
			r, e := origin.Search("counter", model.SearchTracks, 0)
			if e != nil || len(r.Tracks) != 1 {
				t.Fatalf("could not read reverse count: %v", e)
			}
			if r.Tracks[0].Title != want {
				t.Fatalf("reverse attempts=%v, want %s", r.Tracks[0].Title, want)
			}
		})
	}
}
