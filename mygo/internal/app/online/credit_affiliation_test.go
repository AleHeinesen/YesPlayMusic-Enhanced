package online

import (
	"strings"
	"testing"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

// Each service returns the same release with its own IDs and credits.
// The artist and the collective are credited separately on both sides.
const affiliationFixture = `
function page(id) {
 const prefix=id.includes(":")?id.split(":")[0]+":":""
 const team={name:"FoldEcho"}, artist={name:"无限暖暖"}
 const tagged=prefix==="netease:" || native==="netease"
 const album={id,name:"海风与旋律",artists:tagged?[artist,team]:[artist],released:"2026-06-08",trackCount:6}
 const tracks=["逆行的信条","山之旅","夏夜","云层","夜风","星辰"].map((name,i)=>({
   id:prefix+"song"+i,name,album,trackNo:i+1,duration:88000+3000*i+(tagged?625:0),
   artists:i?[artist,team]:[artist,team,{name:tagged?"翟戈@FoldEcho":"翟 戈"}]
 }))
 return {album,tracks}
}
export function album({id}) {return page(id)}
export function search({kind,provider}) {
 const key=native==="multisource"?(provider||host.setting("searchMode"))+":":""
 const p=page(key+"release")
 return kind==="albums"?{albums:[p.album]}:{tracks:[p.tracks[0]]}
}
export function qualities(){return [{id:"lossless",available:true}]}
export function comments(){}
`

func TestAffiliationCatalogPairs(t *testing.T) {
	sources := map[string]*plugin.Source{}
	for _, id := range []string{"netease", "kugou-lite", "multisource"} {
		sources[id] = startStatsTestPlugin(t, id, "const native='"+id+"';"+affiliationFixture)
	}
	routes := []struct{ id, prefix string }{{"kugou-lite", ""}, {"netease", ""}, {"multisource", "qq:"}, {"multisource", "netease:"}}
	for _, from := range routes {
		page, err := sources[from.id].Album(from.prefix + "release")
		if err != nil {
			t.Fatal(err)
		}
		a := page.Tracks[0]
		for _, to := range routes {
			if from == to {
				continue
			}
			t.Run(from.id+from.prefix+"-to-"+to.id+to.prefix, func(t *testing.T) {
				dst := sources[to.id]
				setCatalogMode(t, dst, "searchMode", strings.TrimSuffix(to.prefix, ":"))
				c := &Content{Data: &Data{Dir: t.TempDir()}, Plugin: func(id string) *plugin.Source { return sources[id] }}
				v, ok, err := c.findAlternativeVerified(dst, a, a.Key(), "")
				if err != nil || !ok || v.Approximate || v.TrackID != to.prefix+"song0" {
					t.Fatalf("automatic choice %+v %v", v, err)
				}
				c.Data = &Data{Dir: c.Data.Dir}
				m, ok, err := c.matchTrackInSource(dst, a, a.Key())
				if err != nil || !ok || m.Approximate || m.TrackID != v.TrackID {
					t.Fatalf("comment choice %+v %v", m, err)
				}
				tagged := to.id == "netease" || to.prefix == "netease:"
				if strings.Contains(m.Artist, "@") != tagged {
					t.Fatalf("lost native credits: %s", m.Artist)
				}
				if tagged != strings.Contains(a.ArtistNames(), "@") && (m.Evidence.SafeForWrite() || m.Evidence.Path != "release-credits") {
					t.Fatalf("unexpected standalone evidence: %+v", m.Evidence)
				}
				tr, err := c.catalogSong(dst, to.prefix+"list", a)
				if err != nil || tr.ID != v.TrackID {
					t.Fatalf("catalog match %v %v", tr, err)
				}
			})
		}
	}
}

func TestFallbackReleaseOwner(t *testing.T) {
	base := startStatsTestPlugin(t, "kugou-lite", `
  let calls=0
  export function album(){calls++;throw Error("wrong album owner")}
  export function search(){return {tracks:[{name:String(calls),id:"n"}]}}
 `)
	owner := startStatsTestPlugin(t, "multisource", `
  export function album({id}) {
   if(id!=="qq:release"||host.setting("offline"))throw Error("unknown album")
   const artists=[{name:"闪耀暖暖"}],album={id,name:"一叶逢我",artists,released:"2026-01-20"}
   return {album,tracks:["小序","春风","天光","何谓我"].map((name,i)=>({name,id:"qq:s"+i,artists,album,duration:198000+i*1000}))}
  }
 `)
	dst := startStatsTestPlugin(t, "netease", `
  export function album({id}) {
   const artists=[{name:"闪耀暖暖"}],album={id,name:"一叶逢我",artists,released:"2026-01-20"}
   return {album,tracks:["小序","春风","天光","何谓我"].map((name,i)=>({name,id:id+i,artists,album,duration:198409+i*1000}))}
  }
  export function search({kind}){
   return kind==="albums"?{albums:[]}:{tracks:(host.setting("two")?["x","y"]:["x"]).map(id=>album({id}).tracks[3])}
  }
  export function qualities(){return [{id:"lossless",available:true}]}
 `)
	sources := map[string]*plugin.Source{"kugou-lite": base, "multisource": owner, "netease": dst}
	a := &model.Track{Source: base.ID(), ID: "placeholder", Fallback: &model.TrackRef{Source: owner.ID(), ID: "qq:s3"}, Title: "何谓我", Artists: []model.ArtistRef{{Name: "闪耀暖暖"}}, Album: model.AlbumRef{ID: "qq:release", Name: "一叶逢我"}, Duration: 201 * time.Second}
	c := &Content{Data: &Data{Dir: t.TempDir()}, Plugin: func(id string) *plugin.Source { return sources[id] }}
	v, ok, err := c.findAlternativeVerified(dst, a, a.Key(), "")
	if err != nil || !ok || v.TrackID != "x3" || v.Approximate {
		t.Errorf("wrong source: %+v %v", v, err)
	}
	r, err := base.Search("calls", model.SearchTracks, 0)
	if err != nil || r.Tracks[0].Title != "0" || a.Source != base.ID() || a.ID != "placeholder" || a.Fallback == nil {
		t.Fatal("lookup used or mutated the placeholder")
	}
	other := *a
	other.Fallback = &model.TrackRef{Source: owner.ID(), ID: "qq:new"}
	if c.identityKey(dst.ID(), a) == c.identityKey(dst.ID(), &other) || MatchKey(a) == MatchKey(&other) {
		t.Error("stale fallback identity")
	}
	setCatalogMode(t, owner, "offline", "1")
	for _, two := range []bool{false, true} {
		c.Data = &Data{Dir: t.TempDir()}
		if two {
			setCatalogMode(t, dst, "two", "1")
		}
		got, ok, err := c.findAlternative(dst, a, a.Key(), "")
		if err != nil || !ok || !got.Approximate || got.Evidence.Ambiguous != two {
			t.Errorf("two=%t %+v %v", two, got, err)
		}
		if _, ok, _ := c.findAlternativeVerified(dst, a, a.Key(), ""); ok {
			t.Error("incomplete proof used automatically")
		}
	}
}

func TestAffiliationIgnoresOnlyRedundantTeam(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{"FoldEcho,翟 戈", "翟戈 ＠ foldecho,FoldEcho", true},
		{"Team,A,B", "Team,A@Team,B@Team", true},
		{"Team,A", "Team,B@Team", false},
		{"Team,A", "Team,A@Other", false},
		{"Team,Other,A@Other", "Team,Other,A@Team", false},
		{"Team,A", "Team,A@Team@Team", false},
		{"Team,A", "Team,A@Team,B", false},
		{"A", "A@Team", false},
		{"Team,A,A", "Team,A,A@Team", false},
		{"Team,A", "Team,A@", false},
		{"Team,A", "Team,A@A", false},
		{"群星,A", "群星,A@群星", false},
		{"Team,A", "Team,A (Live)@Team", false},
	} {
		refs := func(s string) []model.ArtistRef {
			var out []model.ArtistRef
			for _, name := range strings.Split(s, ",") {
				out = append(out, model.ArtistRef{Name: name})
			}
			return out
		}
		a, b := refs(tc.a), refs(tc.b)
		if affiliatedCredits(a, b) != tc.want || affiliatedCredits(b, a) != tc.want {
			t.Errorf("%s vs %s: want %t", tc.a, tc.b, tc.want)
		}
	}
}

func TestAffiliationProtectsVersions(t *testing.T) {
	page := func(id string) *model.AlbumPage {
		src := startStatsTestPlugin(t, id, "const native='"+id+"';"+affiliationFixture)
		p, err := src.Album("release")
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	a, b := page("kugou-lite"), page("netease")
	x, y := a.Tracks[0], b.Tracks[0]
	// A native and translated edition can have the same title root and duration.
	for _, p := range []*model.AlbumPage{a, b} {
		alternate := *p.Tracks[0]
		alternate.ID = "alternate"
		alternate.Number = 7
		p.Tracks = append(p.Tracks, &alternate)
	}
	for _, label := range []string{"伴奏", "EN Ver."} {
		l, r := a.Tracks[6], b.Tracks[6]
		l.Title = x.Title + " (" + label + ")"
		r.Title = y.Title + "（" + label + "）"
		checkContextPair(t, a, b, l, r, true)
		checkContextPair(t, b, a, r, l, true)
		checkContextPair(t, a, b, x, y, true)
	}
	a.Tracks, b.Tracks = a.Tracks[:6], b.Tracks[:6]
	for _, tag := range []string{"Live", "翻唱", "伴奏", "Remix", "EN Ver.", "片段"} {
		other := *y
		other.Title += " (" + tag + ")"
		b.Tracks[0] = &other
		checkContextPair(t, a, b, x, &other, false)
	}
	b.Tracks[0] = y
	y.Duration += 4 * time.Second
	checkContextPair(t, a, b, x, y, false)
	y.Duration -= 4 * time.Second
	y.Number++
	checkContextPair(t, a, b, x, y, false)
	y.Number--
	x.ISRC, y.ISRC = "USAAA2600001", "USAAA2600002"
	checkContextPair(t, a, b, x, y, false)
	x.ISRC, y.ISRC = "", ""
	dup := *y
	dup.ID = "other"
	b.Tracks = append(b.Tracks, &dup)
	checkContextPair(t, a, b, x, y, false)
}
