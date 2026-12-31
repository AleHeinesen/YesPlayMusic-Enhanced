package online

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

// Two different recordings intentionally have identical timings and credits.
// A flat list omits a track. The other catalog numbers each disc separately.
func contextPages(change int) (*model.AlbumPage, *model.AlbumPage) {
	owner := model.ArtistRef{Name: "森下弘生"}
	composer := model.ArtistRef{Name: "金﨑猛"}
	makePage := func(id string, detailed bool) *model.AlbumPage {
		al := &model.Album{Source: id, ID: id, Name: "風花雪月 オリジナル・サウンドトラック", Year: 2021, Released: "2021-02-27", Artists: []model.ArtistRef{owner, composer}}
		if detailed && change&2 != 0 {
			al.Name += " (火焰之纹章 游戏原声带)"
		}
		if !detailed && change&4 != 0 {
			al.Artists = []model.ArtistRef{owner}
		}
		page := &model.AlbumPage{Album: al}
		for i := 0; i < 18; i++ {
			if !detailed && i == 0 {
				continue
			}
			v := &model.Track{ID: fmt.Sprintf("%s%d", id, i), Source: id, Album: model.AlbumRef{ID: id, Name: al.Name}, Artists: []model.ArtistRef{owner}, Title: fmt.Sprintf("風の物語 %d", i), Duration: time.Duration(100+i) * time.Second, Number: i + 1}
			if detailed {
				v.Disc = i/9 + 1
				v.Number = i%9 + 1
			}
			if (detailed || change&4 == 0) && i%2 == 0 {
				v.Artists = []model.ArtistRef{composer}
			}
			if i == 4 || i == 14 {
				v.Duration = 365505 * time.Millisecond
				if detailed {
					v.Duration = 365453 * time.Millisecond
				}
			}
			if i == 4 {
				v.Title = "鷺獅子たちの蒼穹"
				if detailed && change&1 != 0 {
					v.Title = "鷲獅子たちの蒼穹"
				}
			}
			if i == 14 {
				v.Title = "天と地の境界"
			}
			page.Tracks = append(page.Tracks, v)
		}
		return page
	}
	return makePage("flat", false), makePage("discs", true)
}

func checkContextPair(t *testing.T, a, b *model.AlbumPage, x, y *model.Track, want bool) {
	t.Helper()
	ev := compareRelease(a, b, titleKey(x))
	p := &sourceRecallProvider{target: x, link: &ev.link}
	got := trackMatcher.RankCandidates(toMatchTrack(x), p.matchingRows(b.Tracks), 1)
	if len(got) == 0 {
		if want {
			t.Fatalf("no candidate for %s", x.Title)
		}
		return
	}
	v := p.review(got[0])
	if v.Score.Confident != want || want && (v.Track.ID != y.ID || p.original(v.Track) != y) {
		t.Fatalf("expected %s confident=%t, got %s %+v", y.ID, want, v.Track.ID, v.Score)
	}
	if want && (x.Title != y.Title || x.ArtistNames() != y.ArtistNames() || x.Number != y.Number) {
		if v.Score.SafeForWrite() {
			t.Error("playback adjustment authorized a playlist write")
		}
		p.catalog = true
		// Catalog ranking must preserve every field of the standalone matcher input.
		if !reflect.DeepEqual(p.rankingTrack(y), toMatchTrack(y)) {
			t.Error("catalog ranking used playback adjustment")
		}
	}
}

func TestReleaseContextCombinations(t *testing.T) {
	for change := 0; change < 8; change++ {
		for _, reverse := range []bool{false, true} {
			for _, n := range []int{4, 14} {
				t.Run(fmt.Sprintf("title-album-credit-%03b/reverse-%t/track-%d", change, reverse, n), func(t *testing.T) {
					a, b := contextPages(change)
					x, y := a.Tracks[n-1], b.Tracks[n]
					if reverse {
						a, b, x, y = b, a, y, x
					}
					checkContextPair(t, a, b, x, y, true)
				})
			}
		}
	}
}

func TestReleaseContextRejectsConflicts(t *testing.T) {
	for _, mode := range []string{"short", "other-song", "variant", "numbers", "guest", "rating", "code", "date", "slot", "disc", "reorder", "one-off", "wrong-id", "duplicate", "ambiguous", "other-owner", "missing-year", "unrelated-album", "too-few", "wrong-offset", "wrong-artist", "exact-competitor", "different-pattern", "album-version", "battle", "near-year", "isolated-letter"} {
		t.Run(mode, func(t *testing.T) {
			a, b := contextPages(7)
			x, y := a.Tracks[3], b.Tracks[4]
			switch mode {
			case "short":
				y.Duration = 184840 * time.Millisecond
			case "other-song":
				y.Title = "星空と地の境界"
			case "variant":
				y.Title += " (Live)"
			case "numbers":
				x.Title = "Long Theme 1"
				y.Title = "Long Theme 2"
			case "guest":
				y.Title += " (feat. Snow)"
			case "rating":
				y.ContentRating = "explicit"
			case "code":
				x.ISRC = "USABC2200001"
				y.ISRC = "USABC2200002"
			case "date":
				b.Album.Released = "2021-09-01"
			case "slot":
				y.Number++
			case "disc":
				x.Disc = 2
			case "reorder":
				b.Tracks[3], b.Tracks[6] = b.Tracks[6], b.Tracks[3]
			case "one-off":
				y.Artists = []model.ArtistRef{{Name: "Other"}}
			case "wrong-id":
				clone := *x
				clone.ID = "unknown"
				x = &clone
			case "wrong-artist":
				clone := *x
				clone.Artists = []model.ArtistRef{{Name: "Someone"}}
				x = &clone
			case "duplicate", "ambiguous", "exact-competitor":
				clone := *y
				clone.ID = "other"
				if mode == "ambiguous" {
					clone.Title = "鳥獅子たちの蒼穹"
				}
				if mode == "exact-competitor" {
					clone.Title = x.Title
					clone.Duration = 180 * time.Second
				}
				b.Tracks = append(b.Tracks, &clone)
			case "other-owner":
				b.Album.Artists[0].Name = "Someone"
			case "missing-year":
				b.Album.Year = 0
			case "unrelated-album":
				b.Album.Name = "Unrelated compilation"
			case "too-few":
				a.Tracks = a.Tracks[:6]
				b.Tracks = b.Tracks[:7]
			case "different-pattern":
				a.Tracks[0].Artists = []model.ArtistRef{{Name: "Other"}}
			case "album-version":
				b.Album.Name = a.Album.Name + " (Live)"
			case "battle":
				y.Title = "Battle On (" + y.Title + ")"
			case "near-year":
				clone := *x
				clone.Year = 2020
				x = &clone
			case "isolated-letter":
				x.Title = "The A Story"
				y.Title = "The B Story"
			case "wrong-offset":
				x, y = a.Tracks[13], b.Tracks[14]
				y.Number++
			}
			checkContextPair(t, a, b, x, y, false)
		})
	}
}

func TestReleaseContextJointCredits(t *testing.T) {
	for _, mode := range []string{"both", "collapsed", "guest", "inconsistent", "different-ensemble", "wrong-disc"} {
		t.Run(mode, func(t *testing.T) {
			change := 2
			if mode == "collapsed" || mode == "guest" {
				change |= 4
			}
			a, b := contextPages(change)
			x, y := a.Tracks[13], b.Tracks[14]
			owner := model.ArtistRef{Name: "森下弘生"}
			stranger := model.ArtistRef{Name: "Guest"}
			y.Artists = append(y.Artists, owner)
			if change&4 == 0 {
				x.Artists = append(x.Artists, owner)
			}
			switch mode {
			case "guest":
				y.Artists[1] = stranger
			case "different-ensemble":
				x.Artists[1] = stranger
			case "inconsistent":
				b.Tracks[11].Number++
			case "wrong-disc":
				x.Disc = 3
			}
			want := mode == "both" || mode == "collapsed"
			checkContextPair(t, a, b, x, y, want)
			checkContextPair(t, b, a, y, x, want)
		})
	}
}

// Exercise actual retrieval, including the case where searching by title
// yields only a short version and the long one exists only on an album page.
func TestReleaseContextSearchAndCache(t *testing.T) {
	const js = `
 const owner={name:"森下弘生"}, composer={name:"金﨑猛"}
 function listing(id){
   const flat=id==="flat", qq=id.startsWith("qq:")
   const album={id,name:"風花雪月 オリジナル・サウンドトラック"+(qq?" (火焰之纹章 游戏原声带)":""),artists:flat?[owner]:[owner,composer],released:"2021-02-27"}
   const tracks=Array.from({length:18},(_,i)=>({
    id:id+i,album,name:i===4?(flat||qq?"鷺獅子たちの蒼穹":"鷲獅子たちの蒼穹"):i===14?"天と地の境界":"風の物語 "+i,
    artists:flat||i%2?[owner]:[composer],
    duration:i===4||i===14?(flat?365505:365453):100000+i*1000,
    trackNo:flat?0:qq?i+1:i%9+1,disc:flat||qq?0:Math.floor(i/9)+1
   }))
   return {album,tracks}
 }
 export function album({id}){return listing(id)}
 export function search({kind,provider}){
   if(host.setting("offline"))throw Error("unexpected search")
   if(kind==="albums")return {albums:[listing(native||(provider||host.setting("searchMode"))+":other").album]}
   return {tracks:[{id:"short",name:"鷺獅子たちの蒼穹",album:{id:"old",name:"Selection"},artists:[composer],duration:184840}]}
 }
 export function qualities(){return [{id:"lossless",available:true}]}
 export function stream(){}
 `
	sources := map[string]*plugin.Source{}
	for id, name := range map[string]string{"kugou-lite": "flat", "netease": "other", "multisource": ""} {
		sources[id] = startStatsTestPlugin(t, id, "const native='"+name+"';"+js)
	}
	c := &Content{Plugin: func(id string) *plugin.Source { return sources[id] }}
	routes := []struct{ source, album, mode string }{{"kugou-lite", "flat", ""}, {"netease", "other", ""}, {"multisource", "qq:other", "qq"}, {"multisource", "netease:other", "netease"}}
	for _, from := range routes {
		page, err := sources[from.source].Album(from.album)
		if err != nil {
			t.Fatal(err)
		}
		for _, to := range routes {
			if to == from {
				continue
			}
			dst := sources[to.source]
			if err := dst.SetSetting("searchMode", to.mode); err != nil {
				t.Fatal(err)
			}
			expected, err := dst.Album(to.album)
			if err != nil {
				t.Fatal(err)
			}
			for _, first := range []int{4, 14} {
				t.Run(fmt.Sprintf("%s-to-%s/first-%d", from.album, to.album, first), func(t *testing.T) {
					if err := dst.SetSetting("offline", ""); err != nil {
						t.Fatal(err)
					}
					c.Data = &Data{Dir: t.TempDir()}
					for _, n := range []int{first, 18 - first, first} {
						v, want := page.Tracks[n], expected.Tracks[n]
						c.Data = &Data{Dir: c.Data.Dir}
						alt, ok, e := c.findAlternativeVerified(dst, v, v.Key(), "")
						if !ok || e != nil || alt.Approximate || alt.TrackID != want.ID || alt.Evidence.Path == "release-context" && alt.Evidence.SafeForWrite() {
							t.Fatalf("track %d got %+v %v", n, alt, e)
						}
						if err := dst.SetSetting("offline", "yes"); err != nil {
							t.Fatal(err)
						}
						c.Data = &Data{Dir: c.Data.Dir}
						m, ok := c.PlaybackMatch(dst.ID(), alt.TrackID, v)
						if !ok || m.Artist != want.ArtistNames() || m.Title != want.Title || m.AlbumID != want.Album.ID {
							t.Fatalf("wrong cached metadata %+v", m)
						}
						list := "list"
						if to.mode != "" {
							list = to.mode + ":" + list
						}
						found, err := c.catalogSong(dst, list, v)
						if err != nil || found.ID != want.ID {
							t.Fatalf("offline catalog lookup after playback of %d = %v, %v", n, found, err)
						}
					}
				})
			}
		}
	}
}

// A zero-based disc index may accompany an album-wide track number.
// The first disc establishes the origin. Other tracks on the next disc
// must independently agree on the numbering convention.
func TestZeroBasedDiscWithContinuousNumbers(t *testing.T) {
	for _, mode := range []string{"aligned", "wrong-disc", "outlier", "no-first-disc", "wrong-boundary", "wrong-edition", "weak-support", "wrong-start", "conflicting-owners", "different-date"} {
		t.Run(mode, func(t *testing.T) {
			a, b := contextPages(0)
			for _, x := range a.Tracks {
				x.Disc = (x.Number - 1) / 9
			}
			x, y := a.Tracks[13], b.Tracks[14]
			switch mode {
			case "wrong-disc":
				x.Disc = 3
			case "outlier":
				a.Tracks[10].Number++
			case "no-first-disc":
				for _, v := range a.Tracks {
					if v.Disc == 0 {
						v.Disc = 1
					}
				}
			case "wrong-boundary":
				for _, v := range a.Tracks {
					if v.Disc == 1 {
						v.Number++
					}
				}
			case "wrong-edition":
				x.Title += " (Live)"
			case "weak-support":
				for _, v := range a.Tracks[8:14] {
					v.Number = 0
				}
			case "conflicting-owners":
				a.Album.Artists = []model.ArtistRef{{Name: "Someone Else"}}
			case "different-date":
				b.Album.Released = "2021-03-25"
			case "wrong-start":
				a.Tracks[1].Number++
			}
			for range 2 {
				checkContextPair(t, a, b, x, y, mode == "aligned")
				if mode == "aligned" && uniqueReleaseRow(a, b, x) != nil {
					t.Error("disc convention authorized a catalog write")
				}
				x, y, a, b = y, x, b, a
			}
		})
	}
}

func TestDiscPositionPreservesTitlesAndVersions(t *testing.T) {
	for _, mode := range []string{"alias", "repeated", "missing-anchor", "wrong-version", "same-place", "same-time", "changed-title", "different-code"} {
		t.Run(mode, func(t *testing.T) {
			a, b := contextPages(0)
			for _, v := range a.Tracks {
				v.Disc = (v.Number - 1) / 9
			}
			x, y := a.Tracks[13], b.Tracks[14]
			x.Title, y.Title = "Move Forward (前进)", "Move Forward"
			switch mode {
			case "repeated":
				a.Tracks[1].Title, b.Tracks[2].Title = "Keep Going", "Keep Going"
				x.Title, y.Title = "Keep Going (Piano Solo.)", "Keep Going (Piano Solo.)"
			case "missing-anchor":
				b.Tracks[12].Number++
			case "wrong-version":
				y.Title += " (Live)"
			case "same-place":
				b.Tracks[15].Number = y.Number
			case "same-time":
				y.Title = "Someone Else"
			case "changed-title":
				x.Title = "Move Forward (重制版)"
			case "different-code":
				x.ISRC, y.ISRC = "USABC2200001", "USABC2200002"
			}
			for range 2 {
				ev := compareRelease(a, b, titleKey(x))
				p := sourceRecallProvider{target: x, link: &ev.link}
				if adjusted := p.rankingTrack(y); adjusted.Title != y.Title {
					t.Error("numbering changed the title")
				}
				checkContextPair(t, a, b, x, y, mode == "alias" || mode == "repeated")
				x, y, a, b = y, x, b, a
			}
		})
	}
}
