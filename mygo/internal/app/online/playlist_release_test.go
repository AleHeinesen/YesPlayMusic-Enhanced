package online

import (
	"errors"
	"fmt"
	"testing"
	"time"

	trackmatch "github.com/AleHeinesen/music-track-match/reference/go"
	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

func TestPlaylistChallenge(t *testing.T) {
	for _, mode := range []string{"legacy", "coded", "album", "rate"} {
		t.Run(mode, func(t *testing.T) {
			dst := startStatsTestPlugin(t, "netease", "const mode='"+mode+"';"+`
      let requests=0,writes=0
      const release={id:"ost",name:"Summer Festival",artists:[{name:"Nova"}]}
      function block(){
        ++requests
        if(mode==="rate")throw Error("HTTP 429")
        if(mode==="legacy")throw Object.assign(Error("网易云要求安全验证，请先在网易云官方客户端完成验证，再稍后扫码重试"),{code:"failed"})
        throw Object.assign(Error("Verification required"),{code:"verification_required"})
      }
      export function search(){
        if(mode!=="album")block()
        return {tracks:[{id:"original",name:"Silent Sky",album:release,artists:release.artists,duration:180000}]}
      }
      export function album(){block()}
      export function playlist({id}){return {id,name:requests+"/"+writes,tracks:[]}}
      export function addToPlaylist(){writes++}
    `)
			src := startStatsTestPlugin(t, "kugou-lite", `
      export function album({id}){
       const album={id,name:"Summer Festival",artists:[{name:"Nova"}]}
       return {album,tracks:[{id:"origin",name:"Silent Sky",album,artists:album.artists,duration:180000}]}
      }
    `)
			account := "first"
			c := &Content{Data: &Data{Dir: t.TempDir()}, Account: func(string) string { return account }, Plugin: func(id string) *plugin.Source {
				if id == src.ID() {
					return src
				}
				return dst
			}}
			page, e := src.Album("origin")
			if e != nil {
				t.Fatal(e)
			}
			song := page.Tracks[0]
			for _, who := range []string{"first", "second"} {
				account = who
				for i := range 2 {
					check := c.PlaylistCheck(dst.ID(), song)
					for j := range 8 {
						got := check(&model.PlaylistDetail{Playlist: model.Playlist{ID: fmt.Sprint(j)}})
						if !errors.Is(got, trackmatch.ErrRateLimited) || errors.Is(got, model.ErrSourceVerification) != (mode != "rate") {
							t.Fatalf("menu %d: %v", i, got)
						}
					}
				}
				if _, err := c.writePlaylistTrack(dst.ID(), playlistTarget{c.Space(dst.ID()), "list"}, song, false); !errors.Is(err, trackmatch.ErrRateLimited) {
					t.Errorf("click: %v", err)
				}
				want := "1/0"
				if who == "second" {
					want = "2/0"
				}
				if d, e := dst.Playlist("list"); e != nil || d.Name != want {
					t.Fatalf("requests/writes = %v, %v, want %s", d, e, want)
				}
			}
		})
	}
}

func TestPlaylistReleaseRejectsConflicts(t *testing.T) {
	for _, mode := range []string{"length", "artist", "missing", "copied-id", "duplicate", "wrong-page", "date", "slot", "edition", "code", "ambiguous", "different-track", "missing-source", "missing-target", "short", "no-credit", "year", "old-cache"} {
		t.Run(mode, func(t *testing.T) {
			a, b := contextPages(7)
			x, y := a.Tracks[3], b.Tracks[4]
			input := *x
			ev := compareRelease(a, b, titleKey(x))
			switch mode {
			case "length":
				input.Duration += 3 * time.Second
			case "artist":
				input.Artists = []model.ArtistRef{{Name: "Different"}}
			case "missing":
				input.ID = ""
			case "copied-id":
				input.ID = a.Tracks[13].ID
			case "duplicate":
				b.Tracks = append(b.Tracks, y)
			case "wrong-page":
				y.Album.ID = "other"
			case "date":
				b.Album.Released = "2021-11-01"
			case "slot":
				input.Number++
			case "edition":
				input.Title += " (Live)"
			case "code":
				input.ISRC = "USAAA2100001"
			case "ambiguous":
				clone := *y
				clone.ID = "another"
				b.Tracks = append(b.Tracks, &clone)
			case "different-track":
				input.Title = a.Tracks[13].Title
			case "missing-source":
				a.Tracks = append(a.Tracks[:3], a.Tracks[4:]...)
			case "missing-target":
				b.Tracks = append(b.Tracks[:4], b.Tracks[5:]...)
			case "short":
				y.Duration = 184840 * time.Millisecond
			case "no-credit":
				y.Artists = nil
			case "year":
				input.Year = 2022
			case "old-cache":
				b.Tracks[1].ID = "replacement"
			}
			if mode != "old-cache" {
				ev = compareRelease(a, b, titleKey(&input))
			}
			if ev.page == nil {
				return
			}
			dst := startStatsTestPlugin(t, b.Album.Source, "export function album(){}")
			p := sourceRecallProvider{catalog: true, target: &input, src: dst, origin: a, link: &ev.link}
			if verified := p.verifyPlaylistRelease(b); verified != nil {
				t.Fatalf("unsafe edit %s", verified.ID)
			}
		})
	}
}

func TestPlaylistKeepsNativeKugouID(t *testing.T) {
	c, s := soundtrackSources(t, "")
	song := &model.Track{Source: "kugou-lite", ID: "0123456789abcdef0123456789abcdef|22|33|123"}
	if got, err := c.catalogSong(s[song.Source], "list", song); err != nil || got.ID != song.ID {
		t.Fatalf("lost native ID: %v, %v", got, err)
	}
}

func TestPlaylistReleaseProofCache(t *testing.T) {
	c, s := soundtrackSources(t, "")
	page, err := s["kugou-lite"].Album("ost")
	if err != nil {
		t.Fatal(err)
	}
	input := page.Tracks[0]
	dst := s["netease"]
	key := c.matchSpace(dst.ID(), input.Source, "") + "catalog/" + inputKey(input)
	song, err := c.catalogSong(dst, "list", input)
	if err != nil || song.ID != "song0" {
		t.Fatalf("cold: %v, %v", song, err)
	}
	c = &Content{Plugin: c.Plugin, Data: &Data{Dir: c.Data.Dir}}
	hit := func(want bool) {
		t.Helper()
		m, ok := c.cachedCatalogCandidate(key, dst.ID(), "", input)
		if ok != want || ok && (m.TrackID != song.ID || m.PlaylistProof == nil || m.Evidence.SafeForWrite()) {
			t.Fatalf("disk proof=%+v, got %t want %t", m, ok, want)
		}
	}
	hit(true)
	for _, source := range []string{input.Source, dst.ID()} {
		k := c.key(source, "album/ost")
		original, ok := peekMatch[model.AlbumPage](c.Data, k, identityPolicy)
		if !ok {
			t.Fatal("page missing")
		}
		row := original.Tracks[0]
		old := row.Album.ID
		row.Album.ID = "moved"
		c.Data.Put(k, identityPolicy, original)
		hit(false)
		row.Album.ID = old
		c.Data.Put(k, identityPolicy, original)
		hit(true)
	}
	if err := c.Data.Clear(); err != nil {
		t.Fatal(err)
	}
	hit(false)
}

// A single localized vocalist on a uniformly credited album needs exact
// neighbors and date evidence in addition to the listening match.
func TestPlaylistLocalizedSolo(t *testing.T) {
	for _, mode := range []string{"localized", "reordered", "date", "longer", "different-album", "different-artist", "guest", "partial", "other-id", "missing-date", "no-owner", "wrong-release", "same-timing", "instrumental-neighbor", "same-neighbor", "wrong-neighbor-edition", "wrong-neighbor-duration"} {
		t.Run(mode, func(t *testing.T) {
			a, b := contextPages(4)
			x, y := a.Tracks[3], b.Tracks[4]
			x.Number = 0
			x.Title = "The Morning Sky"
			y.Title = x.Title
			y.Artists = []model.ArtistRef{{Name: "Meadow"}}
			b.Album.Released = "2021-02-26"
			switch mode {
			case "instrumental-neighbor", "same-neighbor", "wrong-neighbor-edition", "wrong-neighbor-duration":
				a.Tracks[4].Title = "Sky in Blue (Instrumental)"
				b.Tracks[5].Title = a.Tracks[4].Title
				b.Tracks[10].Title = "Sky in Blue"
				switch mode {
				case "same-neighbor":
					b.Tracks[10].Title = b.Tracks[5].Title
				case "wrong-neighbor-edition":
					b.Tracks[5].Title = "Sky in Blue (Live)"
				case "wrong-neighbor-duration":
					b.Tracks[5].Duration += time.Second
				}
			case "reordered":
				b.Tracks[1], b.Tracks[5] = b.Tracks[5], b.Tracks[1]
			case "date":
				b.Album.Released = "2021-02-24"
			case "longer":
				y.Duration += 300 * time.Millisecond
			case "different-album":
				b.Album.Name += " (Bonus)"
			case "different-artist":
				a.Tracks[2].Artists = y.Artists
			case "guest":
				y.Title += " (feat. Melody)"
			case "partial":
				b.Tracks = b.Tracks[:6]
			case "other-id":
				v := *y
				v.ID = "other"
				b.Tracks = append(b.Tracks, &v)
			case "missing-date":
				a.Album.Released = ""
			case "no-owner":
				b.Album.Artists = b.Album.Artists[1:]
			case "wrong-release":
				b.Album.Year = 2015
			case "same-timing":
				y.Title = "The Evening Sky"
			}
			for _, reverse := range []bool{false, true} {
				ev := compareRelease(a, b, titleKey(x))
				dst := startStatsTestPlugin(t, b.Album.Source, "export function album(){}")
				p := sourceRecallProvider{catalog: true, src: dst, target: x, origin: a, link: &ev.link}
				verified := p.verifyPlaylistRelease(b)
				if (verified != nil) != (mode == "localized" || mode == "instrumental-neighbor") || verified != nil && verified != y {
					t.Errorf("reverse=%t got %v", reverse, verified)
				}
				x, y, a, b = y, x, b, a
			}
		})
	}
}

func TestPlaylistChallengeProviderIsolation(t *testing.T) {
	src := startStatsTestPlugin(t, "multisource", `
        let calls=0
        export function search({provider}){
            if(provider==="netease" && ++calls===1)throw Object.assign(Error("Challenge"),{code:"verification_required"})
            return {tracks:[{id:provider+":record",name:"Silent Sky",artists:[{name:"Nova"}],duration:180000}]}
        }`)
	c := matchingContent(t, src)
	x := matchingTarget("Silent Sky")
	if _, err := c.catalogSong(src, "netease:list", x); !errors.Is(err, model.ErrSourceVerification) {
		t.Fatalf("challenge missing: %v", err)
	}
	if v, err := c.catalogSong(src, "qq:list", x); err != nil || v.ID != "qq:record" {
		t.Fatalf("unrelated provider affected: %v %v", v, err)
	}
	if _, err := c.catalogSong(src, "netease:list", x); !errors.Is(err, model.ErrSourceVerification) {
		t.Fatalf("premature retry: %v", err)
	}
	c.requests.mu.Lock()
	for key, state := range c.requests.cooldown {
		state.until = time.Now().Add(-time.Second)
		c.requests.cooldown[key] = state
	}
	c.requests.mu.Unlock()
	if v, err := c.catalogSong(src, "netease:list", x); err != nil || v.ID != "netease:record" {
		t.Fatalf("recovery: %v %v", v, err)
	}
}
