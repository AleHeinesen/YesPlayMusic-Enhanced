package online

import (
	"errors"
	"testing"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

// Different rights windows, order and scripts. Only a song search can
// discover the translated album. The first result is a shorter cut.
const translatedScoreJS = `
const artists=[{name:"やまだ豊"}]
function page(provider){
 const kg=provider==="kugou-lite", qq=provider==="qq"
 const prefix=source==="multisource"?provider+":":""
 const album={id:prefix+"album", artists,
   name:kg?"東京喰種 オリジナルサウンドトラック":qq?"电视动画 东京食尸鬼 第一季 原声带":"TV ANIMATION Tokyo Ghoul Original Soundtrack",
   released:kg?"2015-03-25":"2015-03-24"}
 const tracks=["Licht und Schatten","Moon","Cloud","Rain","Sun","Fog","Night","Dawn","Wind"].map((name,i)=>
   ({id:prefix+(i?"a"+i:"cue"),name,artists,album,trackNo:kg?0:i+1,duration:i?70000+i*3000:kg?266684:266640}))
 if(qq){
   for(const [i,label] of [[1,"月亮"],[2,"云朵"],[4,"太阳"],[5,"浓雾"]])tracks[i].name+=" ("+label+")"
 }
 if(!kg){
   tracks.splice(3,1)
   tracks.reverse()
   tracks.unshift({...tracks[0],name:"Extra",id:prefix+"bonus"})
   tracks.push({...tracks[1],name:"Overture",id:prefix+"intro"})
 }
 return {album,tracks}
}
export function album({id}){return page(id.includes(":")?id.split(":")[0]:source)}
export function search({provider,kind}){
 if(host.setting("offline"))throw Error("unexpected search")
 if(kind==="albums")return {albums:[]}
 const p=page(provider||host.setting("searchMode")||source)
 const cue=p.tracks.find(t=>t.name==="Licht und Schatten")
 return {tracks:[{...cue,id:cue.id+"-edit",duration:261068},cue]}
}
export function qualities(){return [{id:"lossless",available:true}]}
export function stream(){}
const lists={}
export function playlist({id}){return {id,name:"Test",tracks:lists[id]||[],mine:true}}
export function addToPlaylist({id,trackIds,externalTracks}){
 const e=externalTracks?.[0]
 const track=e&&source==="kugou-lite"?{id:"cloud",name:e.name,artists:e.artistItems,album:{name:e.album,id:e.albumId},
 duration:e.duration,fallback:{source:e.source,id:e.id}}:album({id}).tracks.find(t=>t.id===trackIds[0])
 if(!track)throw Error("unknown song")
 ;(lists[id]||=[]).push(track)
}
export function removeFromPlaylist({id,trackIds}){lists[id]=lists[id].filter(t=>!trackIds.includes(t.id))}
`

func TestTranslatedScoreAcrossCatalogs(t *testing.T) {
	sources := map[string]*plugin.Source{}
	for _, id := range []string{"kugou-lite", "netease", "multisource"} {
		sources[id] = startStatsTestPlugin(t, id, "const source='"+id+"';"+translatedScoreJS)
	}
	routes := []struct{ source, mode, prefix string }{{"kugou-lite", "", ""}, {"netease", "", ""}, {"multisource", "qq", "qq:"}, {"multisource", "netease", "netease:"}}
	for _, from := range routes {
		page, err := sources[from.source].Album(from.prefix + "album")
		if err != nil {
			t.Fatal(err)
		}
		var x *model.Track
		for _, tr := range page.Tracks {
			if tr.ID == from.prefix+"cue" {
				x = tr
			}
		}
		if x == nil {
			t.Fatal("missing source track")
		}
		for _, to := range routes {
			if from == to {
				continue
			}
			t.Run(from.source+from.mode+"-to-"+to.source+to.mode, func(t *testing.T) {
				dst := sources[to.source]
				if err := dst.SetSetting("searchMode", to.mode); err != nil {
					t.Fatal(err)
				}
				c := &Content{Data: &Data{Dir: t.TempDir()}, Plugin: func(id string) *plugin.Source { return sources[id] }}
				want := to.prefix + "cue"
				for _, manual := range []bool{false, true} {
					if manual {
						t.Cleanup(func() { _ = dst.SetSetting("offline", "") })
						if err := dst.SetSetting("offline", "yes"); err != nil {
							t.Fatal(err)
						}
					}
					alt, ok, err := c.resolveAlternative(t.Context(), dst, x, "zh-CN", manual)
					if err != nil || !ok || alt.Approximate || alt.TrackID != want {
						t.Fatalf("manual=%t: got %q approximate=%v ok=%v err=%v", manual, alt.TrackID, alt.Approximate, ok, err)
					}
					c.Data = &Data{Dir: c.Data.Dir}
				}
				if err := dst.SetSetting("offline", ""); err != nil {
					t.Fatal(err)
				}
				if meta, ok := c.PeekMatchMeta(dst.ID(), x); !ok || meta.TrackID != want {
					t.Fatal("missing disk match")
				}
				list := to.prefix + "list-" + from.source + from.mode
				tr, err := c.catalogSong(dst, list, x)
				if err != nil || tr == nil || tr.ID != want {
					t.Fatalf("catalog: %v %v", tr, err)
				}
				check := c.PlaylistCheck(dst.ID(), x)
				read := func(wantErr error) *model.PlaylistDetail {
					t.Helper()
					d, err := dst.Playlist(list)
					if err != nil {
						t.Fatal(err)
					}
					if err := check(d); !errors.Is(err, wantErr) {
						t.Fatalf("menu: got %v want %v", err, wantErr)
					}
					return d
				}
				read(nil)
				key := playlistTarget{c.Space(dst.ID()), list}
				for range 2 {
					if _, err := c.writePlaylistTrack(dst.ID(), key, x, false); err != nil {
						t.Fatal(err)
					}
					d := read(ErrPlaylistDuplicate)
					if len(d.Rows) != 1 || d.Rows[0].Track == nil {
						t.Fatal("bad readback")
					}
					if to.source == "kugou-lite" {
						native, err := dst.Album("album")
						if err != nil {
							t.Fatal(err)
						}
						if e := c.PlaylistCheck(dst.ID(), native.Tracks[0])(d); !errors.Is(e, ErrPlaylistDuplicate) {
							t.Fatalf("imported row not recognized from native album: %v", e)
						}
					}
					if _, err := c.writePlaylistTrack(dst.ID(), key, x, false); !errors.Is(err, ErrPlaylistDuplicate) {
						t.Fatalf("second add: %v", err)
					}
					if err := dst.RemoveFromPlaylist(list, []string{d.Rows[0].Track.ID}); err != nil {
						t.Fatal(err)
					}
					read(nil)
				}
			})
		}
	}
}

// An album link alone must not admit a sampler, a different performance,
// or a search result that was never present in the linked track list.
func TestTranslatedScoreEvidence(t *testing.T) {
	for _, tc := range []struct {
		name string
		want bool
	}{
		{"original", true}, {"accent", true}, {"localized", true}, {"isolated", false}, {"labeledLive", false}, {"twoLabels", false}, {"bracket", false}, {"discs", false}, {"selectionJP", false}, {"selection", false}, {"sampler", false}, {"remaster", false}, {"concert", false},
		{"duplicate", false}, {"wrongID", false}, {"short", false}, {"code", false}, {"live", false},
		{"artist", false}, {"weak", false}, {"date", false}, {"missingDate", false}, {"noOrigin", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, b := contextPages(0)
			a.Album.Name = "星と月 オリジナルサウンドトラック"
			b.Album.Name = "Stars and Moon Original Soundtrack"
			x, y := a.Tracks[3], b.Tracks[4]
			for _, p := range []*model.AlbumPage{a, b} {
				for _, v := range p.Tracks {
					v.Number = 0
					v.Disc = 0
				}
			}
			input := *x
			switch tc.name {
			case "twoLabels":
				x.Title = "Theme (序曲)"
				input.Title = x.Title
				y.Title = "Theme (尾声)"
			case "isolated", "localized", "labeledLive":
				x.Title = "Schmetterling"
				input.Title = x.Title
				y.Title = "Schmetterling (蝴蝶)"
				if tc.name != "isolated" {
					for i, title := range []string{"Moon", "Rain", "Night"} {
						a.Tracks[i].Title = title
						b.Tracks[i+1].Title = title + []string{" (月光)", " (雨天)", " (夜幕)"}[i]
					}
				}
				if tc.name == "labeledLive" {
					y.Title = "Schmetterling (现场版)"
				}
			case "accent":
				x.Title = "Küken"
				input.Title = x.Title
				y.Title = "Kuken"
			case "bracket":
				y.Title += " (Acoustic)"
			case "discs":
				x.Disc = 1
				input.Disc = 1
				y.Disc = 2
			case "selectionJP":
				b.Album.Name = "Stars and Moon サウンドセレクション"
			case "selection":
				b.Album.Name = "Stars and Moon Sound Selection"
			case "sampler":
				b.Album.Name = "星和月 动画音乐精选 音乐选集"
			case "remaster":
				b.Album.Name = "Stars and Moon Remastered Soundtrack"
			case "concert":
				b.Album.Name = "Stars and Moon Live Soundtrack"
			case "duplicate":
				dup := *y
				dup.ID = "another"
				b.Tracks = append(b.Tracks, &dup)
			case "wrongID":
				input.ID = "different"
			case "short":
				y.Duration -= 5600 * time.Millisecond
			case "code":
				x.ISRC = "USABC1200001"
				input.ISRC = x.ISRC
				y.ISRC = "USABC1200002"
			case "live":
				y.Title += " (Live)"
			case "artist":
				y.Artists = []model.ArtistRef{{Name: "Other"}}
			case "weak":
				for _, v := range b.Tracks[:10] {
					if v != y {
						v.Duration += 10 * time.Second
					}
				}
			case "date":
				b.Album.Released = "2021-03-05"
			case "missingDate":
				b.Album.Released = ""
			}
			for _, p := range []*model.AlbumPage{a, b} {
				for _, v := range p.Tracks {
					v.Album.Name = p.Album.Name
				}
			}
			input.Album.Name = a.Album.Name
			ev := compareRelease(a, b, titleKey(&input))
			p := &sourceRecallProvider{ctx: t.Context(), target: &input, origin: a}
			if tc.name == "noOrigin" {
				p.origin = nil
			}
			if ev.page != nil {
				p.link = &ev.link
			}
			got := p.releaseRows(b)
			if tc.want {
				if len(got) != 1 || got[0].ID != y.ID {
					t.Fatalf("missing unique recording %s: %v", y.ID, got)
				}
				extra := *y
				extra.ID = "unverified"
				if len(p.matchingRows([]*model.Track{&extra})) != 0 {
					t.Fatal("unverified search row inherited the edition proof")
				}
			} else if len(got) != 0 {
				t.Fatalf("wrong version accepted: %v", got)
			}
		})
	}
}

func TestTranslatedScorePageEviction(t *testing.T) {
	sources := map[string]*plugin.Source{}
	for _, id := range []string{"kugou-lite", "netease"} {
		sources[id] = startStatsTestPlugin(t, id, "const source='"+id+"';"+translatedScoreJS)
	}
	c := &Content{Data: &Data{Dir: t.TempDir()}, Plugin: func(id string) *plugin.Source { return sources[id] }}
	origin, dst := sources["kugou-lite"], sources["netease"]
	page, err := origin.Album("album")
	if err != nil {
		t.Fatal(err)
	}
	x := page.Tracks[0]
	song, err := c.catalogSong(dst, "list", x)
	if err != nil || song == nil || song.ID != "cue" {
		t.Fatalf("cold catalog lookup: %v %v", song, err)
	}
	key := c.matchSpace(dst.ID(), origin.ID(), "") + "catalog/" + inputKey(x)
	c.Data = &Data{Dir: c.Data.Dir}
	if m, ok := c.cachedCatalogCandidate(key, dst.ID(), "", x); !ok || m.PlaylistProof == nil {
		t.Fatal("missing proof for cached write")
	}
	if err := dst.SetSetting("offline", "yes"); err != nil {
		t.Fatal(err)
	}
	sibling := page.Tracks[1]
	if m, ok, e := c.matchTrackInSource(dst, sibling, sibling.Key()); !ok || m.TrackID != "a1" || m.Approximate || e != nil {
		t.Fatalf("offline sibling: %v %v", m, e)
	}
	for _, tc := range []struct {
		source string
		track  *model.Track
		want   string
	}{
		{origin.ID(), x, "cue"}, {dst.ID(), page.Tracks[2], "a2"},
	} {
		c.Data.Delete(c.key(tc.source, "album/album"))
		if _, ok := c.cachedCatalogCandidate(key, dst.ID(), "", x); ok {
			t.Fatal("write proof survived page eviction")
		}
		alt, ok, e := c.findAlternativeVerified(dst, tc.track, tc.track.Key(), "")
		if !ok || e != nil || alt.Approximate || alt.TrackID != tc.want {
			t.Errorf("missing %s page prevented recovery: %v %v", tc.source, alt, e)
		}
	}
}
