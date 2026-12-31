package online

import (
	"fmt"
	"testing"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

// A second, unavailable copy without a release must not displace the
// original with an unrelated performance in the manual quality menu.
func TestAlternativeWithUnavailableDuplicate(t *testing.T) {
	for _, mode := range []string{"normal", "reverse", "no-original", "pending", "conflicting"} {
		t.Run(mode, func(t *testing.T) {
			const js = `
 const artists=[{name:"TOMO"}]
 function page(id){const album={id,name:"Anniversary",artists,released:"2020-09-28",trackCount:2}
 return {album, tracks:["化作青烟 (さくらひらり)","Finale"].map((name,i)=>({id:id+i,artists,name,album,duration:214430+i*10000}))}}
 export function album({id}) {if(id==="broken")throw Error("timeout");return page(id)}
 export function search({kind}){
 if(kind==="albums")return {albums:[]}
 const good=page(mode==="pending"?"broken":"official").tracks[0]
 const ghost={...good,id:"ghost",album:{id:"0",name:"未知专辑"},unavailable:true}
 const cover={...good,id:"cover",artists:[{name:"Other"}],album:{id:"other",name:"Elsewhere"},duration:215170}
 const tracks=[ghost,cover]
 if(mode!=="no-original")tracks.push(good)
 if(mode==="conflicting")tracks.push(page("otherEdition").tracks[0])
 return {tracks: mode==="reverse"?tracks.reverse():tracks}}
 export function qualities({id}){return [{id:"high",available:id!=="ghost"}]}
 export function stream(){}
 `
			plugins := map[string]*plugin.Source{}
			for _, side := range []string{"base", "netease"} {
				plugins[side] = startStatsTestPlugin(t, side, fmt.Sprintf("const mode=%q;", mode)+js)
			}
			c := &Content{Data: &Data{Dir: t.TempDir()}, Plugin: func(id string) *plugin.Source { return plugins[id] }}
			a, err := plugins["base"].Album("origin")
			if err != nil {
				t.Fatal(err)
			}
			x := a.Tracks[0]
			x.Year = 0
			x.Duration += 35 * time.Millisecond
			alt, ok, err := c.resolveAlternative(t.Context(), plugins["netease"], x, "", true)
			switch mode {
			case "normal", "reverse":
				if err != nil || !ok || alt.Approximate || alt.TrackID != "official0" {
					t.Fatalf("wrong choice %+v %v", alt, err)
				}
			case "pending":
				if !ok || alt.TrackID != "broken0" || !VerificationIncomplete(alt.Evidence) {
					t.Fatalf("discarded strongest manual result %+v %v", alt, err)
				}
			default:
				if ok && !alt.Approximate {
					t.Fatalf("promoted ambiguous or unrelated choice %+v", alt)
				}
			}
		})
	}
}

func TestAlbumCreditSuffixNeedsFullIndependentEvidence(t *testing.T) {
	for _, mode := range []string{"studio", "other", "no-shared", "sibling", "different-label", "duplicate", "edition"} {
		t.Run(mode, func(t *testing.T) {
			a, b := contextPages(0)
			b.Tracks = b.Tracks[1:]
			a.Album.Count, b.Album.Count = len(a.Tracks), len(b.Tracks)
			a.Album.Released = "2021-10-10"
			a.Album.Artists = []model.ArtistRef{{Name: "Collective"}, {Name: "Example Audio"}}
			b.Album.Artists = []model.ArtistRef{{Name: "Example Audio Studio"}, {Name: "Collective"}}
			for i, x := range a.Tracks {
				x.Number, x.Disc = b.Tracks[i].Number, b.Tracks[i].Disc
			}
			switch mode {
			case "other":
				b.Album.Artists[0].Name = "Different Audio Studio"
			case "no-shared":
				a.Album.Artists = a.Album.Artists[1:]
				b.Album.Artists = b.Album.Artists[:1]
			case "sibling":
				b.Tracks[6].Duration += 3 * time.Second
			case "different-label":
				b.Album.Artists[0].Name = "Example Audio Live"
			case "duplicate":
				b.Album.Artists[1].Name = "Example Audio"
			case "edition":
				b.Tracks[5].Title += " (Live)"
			}
			for range 2 {
				ev := shiftedRelease(a, b, a.Tracks[1])
				if (ev.page != nil) != (mode == "studio") || ev.page != nil && !ev.link.ListeningOnly {
					t.Errorf("unexpected release match: %t", ev.page != nil)
				}
				a, b = b, a
			}
		})
	}
}

func TestBilingualVocalAndInstrumental(t *testing.T) {
	for _, mode := range []string{"aligned", "one-missing", "same-label", "backing", "solo", "edition", "moved", "wrong-id", "collision", "different-title", "other-artist", "credits", "duration", "different-code", "different-language", "translated-live"} {
		t.Run(mode, func(t *testing.T) {
			a, b := contextPages(0)
			for _, p := range []*model.AlbumPage{a, b} {
				p.Tracks = p.Tracks[:6]
				p.Album.Count = 6
				p.Album.Name = "Anniversary"
			}
			for i, name := range []string{"月光下", "云影", "晨歌", "化作青烟", "雨夜", "星光"} {
				x, y := a.Tracks[i], b.Tracks[i]
				x.Album.Name, y.Album.Name = "Anniversary", "Anniversary"
				gloss := []string{"ひかり", "くも", "あさ", "さくらひらり", "あめ", "ほし"}[i]
				x.Title, y.Title = name, name+" ("+gloss+")"
				if i == 3 {
					x.Title, y.Title = y.Title, x.Title
				}
				y.Duration = x.Duration + 31*time.Millisecond
				y.Number = x.Number
				y.Disc = x.Disc
				y.Artists = x.Artists
				for _, p := range []*model.AlbumPage{a, b} {
					v := *p.Tracks[i]
					v.Title += " (伴奏)"
					v.ID += "-inst"
					v.Number += 6
					p.Tracks = append(p.Tracks, &v)
					p.Album.Count++
				}
			}
			x, y := a.Tracks[3], b.Tracks[3]
			switch mode {
			case "one-missing":
				for i := range 6 {
					if i != 3 {
						a.Tracks[i].Title = b.Tracks[i].Title
					}
				}
			case "same-label":
				for i := range 6 {
					if i != 3 {
						b.Tracks[i].Title = a.Tracks[i].Title + " (さくらひらり)"
					}
				}
			case "backing":
				x, y = a.Tracks[9], b.Tracks[9]
			case "solo":
				for i := range 6 {
					if i != 3 {
						b.Tracks[i].Title = a.Tracks[i].Title
					}
				}
			case "edition":
				y.Title += " (Live)"
			case "moved":
				y.Number++
			case "wrong-id":
				y.Album.ID = "unrelated"
			case "collision":
				v := *y
				v.ID = "copy"
				b.Tracks = append(b.Tracks, &v)
				b.Album.Count++
			case "different-title":
				y.Title = "另一首"
			case "other-artist":
				y.Artists = []model.ArtistRef{{Name: "Other"}}
			case "credits":
				y.Title += " (feat. Other)"
			case "duration":
				y.Duration += 3 * time.Second
			case "different-code":
				x.ISRC, y.ISRC = "USABC2200001", "USABC2200002"
			case "different-language":
				x.Title = "化作青烟 (日本語版)"
			case "translated-live":
				x.Title = "化作青烟 (ライブ)"
			}
			plugins := map[string]*plugin.Source{}
			for _, side := range []string{"flat", "discs"} {
				plugins[side] = startStatsTestPlugin(t, side, "export function album(){throw Error('uncached')} export function search(){return {tracks:[],albums:[]}}")
			}
			c := &Content{Data: &Data{Dir: t.TempDir()}, Plugin: func(id string) *plugin.Source { return plugins[id] }}
			for _, page := range []*model.AlbumPage{a, b} {
				matchStore(c.Data, c.key(page.Album.Source, "album/"+page.Album.ID), identityPolicy, page, matchGeneration(c.Data))
			}
			for range 2 {
				p := sourceRecallProvider{c: c, src: plugins[y.Source], ctx: t.Context(), target: x, remaining: 8, space: c.matchSpace(y.Source, x.Source, "")}
				page := p.resolveRelease([]*model.Track{y})
				if mode == "aligned" || mode == "one-missing" {
					if page == nil {
						t.Fatal("missed repeated bilingual pattern")
					}
					r := trackMatcher.RankCandidates(toMatchTrack(x), p.releaseRows(page), 1)
					if len(r) == 0 || r[0].Track.ID != y.ID || !p.review(r[0]).Score.Confident || p.review(r[0]).Score.SafeForWrite() {
						t.Fatalf("wrong match %+v", r)
					}
					p.catalog = true
					if p.cachedRelease() != nil {
						t.Fatal("reused for writing")
					}
				} else if bilingualRelease(a, b, x).page != nil {
					t.Fatal("unsafe title exception")
				}
				a, b, x, y = b, a, y, x
			}
		})
	}
}
