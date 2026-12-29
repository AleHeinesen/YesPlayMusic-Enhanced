package shell_test

import (
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/qier222/YesPlayMusic/mygo/internal/app/navigation"
	"github.com/qier222/YesPlayMusic/mygo/internal/model"
)

func TestPlaylistMenuScrolledDestinations(t *testing.T) {
	w := openSources(t)
	w.addSource("netease", `
 const song={id:"original", name:"Orbit", duration:300000, artists:[{name:"Nova"}]};
 export function album(){return {album:{id:"record",name:"Winter",artists:song.artists},tracks:Array.from({length:15},(_,i)=>({...song,name:"Orbit "+i}))}}
 export function playlists(){return Array.from({length:60},(_,i)=>({id:String(i),name:"Target "+i,mine:true}))}
 const added = new Set();
 export function playlist({id}){return {id,name:"Target "+id,mine:true,tracks:(added.has(id)||Number(id)%2===0)?[song]:[]}}
 export function createPlaylist(){}
 export function addToPlaylist({id}){if(added.has(id))throw Error("duplicate write");added.add(id)}
 export function like(){}
 export function stream(){return {url:"https://example.invalid/mock"}}
 `)
	w.use("netease")
	w.Resize(width, 814)
	w.app.Navigation.Go(navigation.Route{Page: navigation.Album, ID: "record", Source: "netease"})
	w.waitFor("Orbit 1")
	w.step(time.Second)
	w.rightClick("Orbit 1")
	w.choose("添加到歌单")
	w.waitFor("Target 0")
	// The menu shifts upward to the top of the window. Include partially
	// visible rows, which can also be reached by keyboard navigation.
	check := func(index int) ui.Point {
		t.Helper()
		var at ui.Point
		w.until(func() bool {
			found := false
			for _, item := range w.AccessAll() {
				if item.Role != ui.RoleMenuItem || item.Offscreen || !strings.HasPrefix(item.Name, "Target ") {
					continue
				}
				n, err := strconv.Atoi(strings.TrimPrefix(item.Name, "Target "))
				if err != nil {
					t.Fatal(err)
				}
				if n == index {
					at = item.Bounds.Center()
					found = true
				}
				if n%2 == 0 {
					if !item.Disabled || item.Description != "已存在歌曲" {
						return false
					}
				} else if item.Disabled || item.Description != "" {
					return false
				}
			}
			return found
		})
		return at
	}
	at := check(0)
	for _, scroll := range []struct {
		dy    float32
		index int
	}{{700, 22}, {5000, 59}, {-5000, 0}} {
		w.Scroll(at, 0, scroll.dy)
		w.step(time.Second)
		check(scroll.index)
	}
	// Another client adds the song between preview and click.
	if err := w.plugins.Plugin("netease").AddToPlaylist("1", []string{"original"}); err != nil {
		t.Fatal(err)
	}
	w.choose("Target 1")
	w.waitFor("已存在歌曲")
	w.rightClick("Orbit 1")
	w.choose("添加到歌单")
	w.requirePlaylistState("Target 1", true)
}

func TestPlaylistMenuDoesNotWaitForAnotherSource(t *testing.T) {
	slow := newService(t)
	hold := make(chan struct{})
	release := sync.OnceFunc(func() { close(hold) })
	defer release()
	slow.hold["playlists"] = hold
	slow.answer("playlists", []dict{{"id": "late", "name": "Late list", "mine": true}})
	slow.answer("playlist", dict{"id": "late", "name": "Late list", "tracks": []dict{}})
	w := openSources(t)
	w.addSource("netease", `
 export function playlists(){return [{id:"now",name:"Ready list",mine:true}]}
 export function playlist({id}){return {id,name:"Ready list",tracks:[{id:"song",name:"Orbit"}]}}
 export function album(){return {album:{id:"album",name:"Winter"},tracks:[{id:"song",name:"Orbit"}]}}
 export function addToPlaylist(){}
 export function stream(){return {url:"https://example.invalid/mock"}}
 `)
	w.addSource("kugou-lite", slow.plugin("playlists", "playlist", "addToPlaylist", "stream"), toItself+`,"acceptExternalTracks":true`)
	w.use("netease")
	w.app.Navigation.Go(navigation.Route{Page: navigation.Album, ID: "album", Source: "netease"})
	w.waitFor("Orbit")
	w.rightClick("Orbit")
	w.choose("添加到歌单")
	w.until(func() bool { return slow.times("playlists") > 0 })
	w.requirePlaylistState("Ready list", true)
	release()
	w.requirePlaylistState("Late list", false)
	w.requirePlaylistState("Ready list", true)
}

// A disk-only duplicate must wait for the current read. A recent live
// confirmation can stay disabled while that read checks for an external
// removal. In either case the open submenu must reflect the new rows.
func TestPlaylistMenuUsesCacheBeforeRefresh(t *testing.T) {
	for _, mode := range []string{"absent", "diskDuplicate", "liveDuplicate"} {
		t.Run(mode, func(t *testing.T) {
			existing := mode != "absent"
			v := newService(t)
			hold := make(chan struct{})
			release := sync.OnceFunc(func() { close(hold) })
			defer release()
			v.hold["playlist"] = hold
			live := []dict{}
			if !existing {
				live = append(live, dict{"id": "song", "name": "Orbit"})
			}
			v.answer("playlist", dict{"id": "target", "name": "Destination", "tracks": live})
			w := openSources(t)
			w.addSource("netease", v.plugin("playlist")+`
 export function playlists(){return [{id:"target",name:"Destination",mine:true}]}
 export function album(){return {album:{id:"album",name:"Winter"},tracks:[{id:"song",name:"Orbit"}]}}
 export function addToPlaylist(){}
 export function stream(){return {url:"https://example.invalid/mock"}}
 `, toItself)
			w.use("netease")
			w.app.Navigation.Go(navigation.Route{Page: navigation.Album, ID: "album", Source: "netease"})
			w.waitFor("Orbit")
			d := &model.PlaylistDetail{Playlist: model.Playlist{ID: "target", Source: "netease", Name: "Destination"}}
			if existing {
				d.Rows = []model.PlaylistRow{{Track: &model.Track{ID: "song", Source: "netease", Title: "Orbit"}}}
			}
			cache := w.content.PlaylistCache()
			cache.WriteDetail("netease", "target", d)
			w.app.Playlists.Cache = cache
			if mode == "liveDuplicate" {
				w.app.Playlists.Confirmed("netease", "target", d)
			}
			w.rightClick("Orbit")
			w.choose("添加到歌单")
			w.until(func() bool { return v.times("playlist") == 1 })
			if mode == "liveDuplicate" {
				w.requirePlaylistState("Destination", true)
			} else if existing {
				w.step(300 * time.Millisecond)
				w.until(func() bool {
					for _, item := range w.AccessAll() {
						if item.Role == ui.RoleMenuItem && item.Name == "Destination" {
							return item.Disabled && item.Description == "加载中…"
						}
					}
					return false
				})
			} else {
				w.requirePlaylistState("Destination", false)
			}
			release()
			w.requirePlaylistState("Destination", !existing)
			if v.times("playlist") != 1 {
				t.Fatal("duplicate refresh")
			}
		})
	}
}

func TestPlaylistMenuLateSectionPreservesHitTarget(t *testing.T) {
	slow := newService(t)
	hold := make(chan struct{})
	release := sync.OnceFunc(func() { close(hold) })
	defer release()
	slow.hold["playlists"] = hold
	var late []dict
	for i := range 25 {
		late = append(late, dict{"id": strconv.Itoa(i), "name": "Late " + strconv.Itoa(i), "mine": true})
	}
	slow.answer("playlists", late)
	w := openSources(t)
	w.addSource("netease", `
 export function playlists(){return ["Stars","Two","Three","ACG"].map(id=>({id,name:id,mine:true}))}
 const ids=new Set()
 export function playlist({id}){return {id,name:id,tracks:ids.has(id)?[{id:"song",name:"Orbit"}]:[]}}
 export function album(){return {album:{id:"record",name:"Winter"},tracks:Array.from({length:15},(_,i)=>({id:"song",name:"Orbit "+i}))}}
 export function addToPlaylist({id}){ids.add(id)}
 export function stream(){return {url:"https://example.invalid/mock"}}
 `)
	w.addSource("kugou-lite", slow.plugin("playlists", "playlist", "addToPlaylist", "stream"), toItself+`,"acceptExternalTracks":true`)
	w.use("netease")
	w.Resize(width, 814)
	w.app.Navigation.Go(navigation.Route{Page: navigation.Album, ID: "record", Source: "netease"})
	w.waitFor("Orbit 1")
	w.step(time.Second)
	w.rightClick("Orbit 1")
	w.choose("添加到歌单")
	w.requirePlaylistState("ACG", false)
	w.step(time.Second)
	pt := w.middle("ACG")
	w.MoveTo(pt)
	w.step(time.Second)
	release()
	w.waitFor("Late 0")
	w.step(time.Second)
	if r, visible := w.shown("ACG"); !visible || r.Center() != pt {
		t.Fatalf("target moved while hovering: %v to %v", pt, r.Center())
	}
	w.ClickAt(pt)
	w.waitFor("已添加到「ACG」")
}
