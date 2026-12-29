package shell_test

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/qier222/YesPlayMusic/mygo/internal/app/navigation"
)

// Every opening shows four lists, each initially holding one edition.
// A folded title comparison would disable all four. An ID-only comparison
// across different providers would enable all four.
func TestPlaylistEditionMenu(t *testing.T) {
	fixture, err := os.ReadFile("../pages/testdata/playlist_source.js")
	if err != nil {
		t.Fatal(err)
	}
	routes := []struct{ source, prefix string }{{"netease", ""}, {"multisource", "netease:"}, {"multisource", "qq:"}, {"kugou-lite", ""}}
	editions := []string{"2015", "2019", "2020", "2024"}
	for _, from := range routes {
		for _, to := range routes {
			for i, year := range editions {
				t.Run(fmt.Sprintf("%s%s-to-%s%s/%s", from.source, from.prefix, to.source, to.prefix, year), func(t *testing.T) {
					w := openSources(t)
					install := func(id string, target bool) {
						js := fmt.Sprintf("const source=%q,synthetic=true,catalog={};\n%s\n", id, fixture)
						js += fmt.Sprintf(`
 export function playlists(){
   return %t ? years.map(y=>({id:%q+y+"-ui",name:y+"歌单",mine:true})) : [];
 }
 export function stream(){return {url:"https://example.invalid/mock"}}
 `, target, to.prefix)
						w.addSource(id, js, `,"acceptExternalTracks":true`)
					}
					install(from.source, from.source == to.source)
					if to.source != from.source {
						install(to.source, true)
					}
					w.app.Playlists.Cache = w.content.PlaylistCache()
					visit := func(source, id string) {
						w.use(source)
						w.app.Navigation.Go(navigation.Route{Page: navigation.Playlist, ID: id, Source: source})
						w.waitFor("Orbit")
						w.step(time.Second)
					}
					origin := from.prefix + year + "-origin"
					visit(from.source, origin)
					present := map[string]bool{year: true}
					checkMenu := func() {
						w.rightClick("Orbit")
						w.choose("添加到歌单")
						for _, existing := range editions {
							w.requirePlaylistState(existing+"歌单", present[existing])
						}
					}
					checkMenu()
					for _, existing := range editions {
						if existing == year {
							continue
						}
						w.choose(existing + "歌单")
						w.waitFor("已添加到「" + existing + "歌单」")
						present[existing] = true
						w.step(300 * time.Millisecond)
						checkMenu()
					}
					// Exercise actual page rows and delete/re-add on every directed route.
					for range 2 {
						w.Key(0, ui.KeyEscape)
						w.step(300 * time.Millisecond)
					}
					existing := editions[(i+1)%len(editions)]
					dest := to.prefix + existing + "-ui"
					visit(to.source, dest)
					w.until(func() bool { return len(w.playlistRowsNamed("Orbit")) == 2 })
					w.RightClickAt(w.playlistRowsNamed("Orbit")[1].Center())
					w.step(300 * time.Millisecond)
					w.choose("从歌单中删除")
					w.until(func() bool { return len(w.playlistRowsNamed("Orbit")) == 1 })
					present[existing] = false
					visit(from.source, origin)
					checkMenu()
					w.choose(existing + "歌单")
					w.waitFor("已添加到「" + existing + "歌单」")
					present[existing] = true
					visit(to.source, dest)
					w.until(func() bool { return len(w.playlistRowsNamed("Orbit")) == 2 })
					d, err := w.plugins.Plugin(to.source).Playlist(dest)
					if err != nil || len(d.Rows) != 2 || d.Subtitle != "3" {
						t.Fatalf("unexpected destination after add/remove/add: %+v, %v", d, err)
					}

				})
			}
		}
	}
}

// Locate destinations by both their displayed source and their on-screen
// position, not by the first match of a playlist name in the menu.
func TestPlaylistScrolledCrossSourceLifecycle(t *testing.T) {
	w := openSources(t)
	fixture, err := os.ReadFile("../pages/testdata/playlist_source.js")
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := os.ReadFile("../pages/testdata/playlist_releases.json")
	if err != nil {
		t.Fatal(err)
	}
	const source = "kugou-lite"
	const dest = "netease"
	const target = "2015-ui-4"
	const other = "2015-ui-1"
	const original = "36102364"
	const addition = "1365672286"
	platforms := []string{source, "multisource", dest}
	for _, id := range platforms {
		js := fmt.Sprintf(`const source=%q, synthetic=false, catalog=%s;
 %s
 export function playlists(){
  const prefix=source==="multisource"?"qq:":"";
  return Array.from({length:source==="kugou-lite"?42:23},(_,i)=>({id:prefix+"2015-ui-"+i,name:i===1?"Stars":i===4?"Orbits":source+" list "+i,mine:true}))
 }
 export function stream(){return {url:"https://example.invalid/mock"}}
 `, id, catalog, fixture)
		w.addSource(id, js, `,"acceptExternalTracks":true`)
	}
	w.app.Playlists.Cache = w.content.PlaylistCache()
	w.use(source)
	w.Resize(width, 814)
	origin := func() {
		w.app.Navigation.Go(navigation.Route{Page: navigation.Album, ID: "45445674", Source: source})
		w.waitFor("SPÏKA")
		w.step(time.Second)
	}
	menu := func(exists bool) ui.Point {
		t.Helper()
		w.rightClick("SPÏKA")
		count := func() int {
			n := 0
			for _, text := range w.Texts() {
				if text == dest {
					n++
				}
			}
			return n
		}
		before := count()
		w.choose("添加到歌单")
		w.waitFor("netease list 22")
		if n := count() - before; n != 1 {
			t.Fatalf("destination platform rendered %d times, want one heading", n)
		}
		w.step(time.Second)
		panel := w.panels()[1]
		var pt ui.Point
		find := func() bool {
			for _, a := range w.AccessAll() {
				if a.Role == ui.RoleMenuItem && a.Name == "Orbits" && a.Value == dest {
					pt = a.Bounds.Center()
					return true
				}
			}
			return false
		}
		if !find() {
			t.Fatal("no destination identified by source")
		}
		w.Scroll(panel.Center(), 0, pt.Y-panel.Center().Y)
		w.step(time.Second)
		w.until(func() bool {
			for _, a := range w.AccessAll() {
				if a.Role == ui.RoleMenuItem && a.Name == "Orbits" && a.Value == dest && !a.Offscreen && a.Disabled == exists {
					pt = a.Bounds.Center()
					return !exists && a.Description == "" || exists && a.Description == "已存在歌曲"
				}
			}
			return false
		})
		w.MoveTo(pt)
		w.step(250 * time.Millisecond)
		return pt
	}
	verify := func(present bool) {
		t.Helper()
		for _, id := range platforms {
			for _, list := range []string{other, target} {
				raw := list
				if id == "multisource" {
					raw = "qq:" + list
				}
				d, err := w.plugins.Plugin(id).Playlist(raw)
				if err != nil {
					t.Fatal(err)
				}
				if id != dest || list != target {
					if d.Subtitle != "0" || len(d.Rows) != 1 {
						t.Fatalf("unintended write to %s/%s", id, list)
					}
					continue
				}
				n := 1
				if present {
					n++
				}
				if len(d.Rows) != n || d.Rows[0].Track.ID != original || present && d.Rows[1].Track.ID != addition {
					t.Fatalf("wrong destination rows %+v", d.Rows)
				}
			}
		}
	}
	origin()
	for i := range 2 {
		pt := menu(false)
		w.Press(pt, 0)
		w.step(40 * time.Millisecond)
		w.Release(pt)
		w.waitFor("已添加到「Orbits」")
		verify(true)
		pt = menu(true)
		w.ClickAt(pt)
		w.step(300 * time.Millisecond)
		verify(true)
		for range 2 {
			w.Key(0, ui.KeyEscape)
			w.step(300 * time.Millisecond)
		}
		w.use(dest)
		w.app.Navigation.Go(navigation.Route{Page: navigation.Playlist, ID: target, Source: dest})
		w.waitFor("SPÏKA")
		w.step(time.Second)
		rows := func() []ui.Rect { return w.playlistRowsNamed("SPÏKA") }
		w.until(func() bool { return len(rows()) == 2 })
		w.step(time.Second)
		if i == 1 {
			break
		}
		w.RightClickAt(rows()[1].Center())
		w.step(300 * time.Millisecond)
		w.choose("从歌单中删除")
		w.until(func() bool { return len(rows()) == 1 })
		verify(false)
		w.use(source)
		origin()
	}
}

func (w *window) playlistRowsNamed(name string) []ui.Rect {
	var out []ui.Rect
	for _, a := range w.AccessAll() {
		if !a.Offscreen && a.Name == name && a.Role == ui.RoleListItem {
			out = append(out, a.Bounds)
		}
	}
	return out
}

// A remote client can delete one edition just after the menu was closed.
// Reopening must not reuse the old veto for the rest of the preview TTL.
func TestPlaylistReopenAfterExternalEditionRemoval(t *testing.T) {
	w := openSources(t)
	fixture, err := os.ReadFile("../pages/testdata/playlist_source.js")
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := os.ReadFile("../pages/testdata/playlist_releases.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"kugou-lite", "netease"} {
		w.addSource(id, fmt.Sprintf(`const source=%q, synthetic=false, catalog=%s;
%s
export function playlists() {
 return source === "netease" ? [{id:"2015-ui",name:"Destination",mine:true}] : []
}
export function stream(){return {url:"https://example.invalid/mock"}}
`, id, catalog, fixture), `,"acceptExternalTracks":true`)
	}
	w.app.Playlists.Cache = w.content.PlaylistCache()
	w.use("kugou-lite")
	w.app.Navigation.Go(navigation.Route{Page: navigation.Album, ID: "45445674", Source: "kugou-lite"})
	w.waitFor("SPÏKA")
	w.step(time.Second)
	dst := w.plugins.Plugin("netease")
	const id = "2015-ui"
	const newer = "1365672286"
	if _, err := dst.Playlist(id); err != nil {
		t.Fatal(err)
	}
	if err := dst.AddToPlaylist(id, []string{newer}); err != nil {
		t.Fatal(err)
	}
	show := func() {
		w.rightClick("SPÏKA")
		w.choose("添加到歌单")
	}
	show()
	w.requirePlaylistState("Destination", true)
	for range 2 {
		w.Key(0, ui.KeyEscape)
		w.step(300 * time.Millisecond)
	}
	if err := dst.RemoveFromPlaylist(id, []string{newer}); err != nil {
		t.Fatal(err)
	}
	show()
	w.requirePlaylistState("Destination", false)
	w.choose("Destination")
	w.waitFor("已添加到「Destination」")
	d, err := dst.Playlist(id)
	if err != nil || len(d.Rows) != 2 || d.Rows[0].Track.ID != "36102364" || d.Rows[1].Track.ID != newer || d.Subtitle != "3" {
		t.Fatalf("unexpected rows after external deletion and re-add: %+v %v", d, err)
	}
	show()
	w.requirePlaylistState("Destination", true)
}
