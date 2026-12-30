package online

import (
	"testing"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

func TestManualQualityEvidenceSurvivesRestartButNeverDrivesPlayback(t *testing.T) {
	s := startStatsTestPlugin(t, "dest", `
 let seq=0
 export function search(){return {tracks:[{id:"take"+(++seq),name:"Long Title",artists:[{name:"Another Artist"}],duration:180000}]}}
 export function qualities(){return [{id:"hires",available:true}]}
 export function stream(){}
 export function comments(){}
 `)
	c := matchingContent(t, s)
	a := matchingTarget("Long Title")
	first, ok, err := c.findAlternative(s, a, a.Key(), "")
	if !ok || err != nil || !first.Approximate {
		t.Fatalf("missing manual suggestion: %+v %v", first, err)
	}
	c.Data = &Data{Dir: c.Data.Dir}
	second, ok, err := c.findAlternative(s, a, a.Key(), "")
	if !ok || err != nil || second.TrackID != first.TrackID || !second.Approximate || second.MatchSummary != first.MatchSummary {
		t.Errorf("did not reuse manual evidence: %+v => %+v %v", first, second, err)
	}
	if _, ok := c.PeekMatchMeta(s.ID(), a); ok {
		t.Error("manual suggestion became verified")
	}
	if src, _, _, _ := c.ResolveBestTarget(a); src != "base" {
		t.Error("automatic selection used a suggestion")
	}
	if _, _, _, ok := c.ResolveAlternativeTarget(a, "base"); ok {
		t.Error("fallback used a suggestion")
	}
	c.TrackOverride = func(string) (model.TrackSourceChoice, bool) {
		return model.TrackSourceChoice{Source: "dest", ID: first.TrackID, Quality: "hires"}, true
	}
	found := false
	for _, slot := range c.CommentSourceSlots(a) {
		if slot.Source == "dest" {
			found = slot.Approximate && slot.MatchSummary == first.MatchSummary
		}
	}
	if !found {
		t.Error("active comments lost match evidence")
	}
	if err := c.Data.Clear(); err != nil {
		t.Fatal(err)
	}
	next, _, _ := c.findAlternative(s, a, a.Key(), "")
	if next.TrackID == first.TrackID {
		t.Error("cleared suggestion reused")
	}
}

func TestVerifiedReleaseWithCollectiveAndIndividualCredits(t *testing.T) {
	for _, mode := range []string{"solo", "ensemble", "reverse", "unrelated", "duplicate", "wrong-id", "different-version", "one-off", "different-disc"} {
		t.Run(mode, func(t *testing.T) {
			const js = `
 const group=[{name:"Night Circle"}],solo=[{name:"Singer"}],team=[...solo,{name:"Guest"},{name:"Artist"}];
 const names=["Glass Rivers","Piano Sky","Snowfall","Snow Night","New City","Twilight","Sunrise"];
 const albumInfo={id:side,name:side==="dest"?"Moonlight - Winter -":"Moonlight",artists:group,released:"2015-10-25"}
 function song(name,i){
 let artists=group
 if(mode==="ensemble"&&side==="base"&&i<4)artists=i===0?team:solo
 if(mode==="reverse"&&side==="base"&&i<2)artists=solo
 if(!["ensemble","reverse"].includes(mode)&&side==="dest"&&(i===0||i===1&&mode!=="one-off"))artists=solo
 if(mode==="unrelated"&&side==="base"&&i<2)artists=[{name:"Other"}]
 return {id:side+i,name,artists,album:albumInfo,trackNo:i+1,disc:side==="dest"&&mode==="different-disc"?2:1,duration:180000+3000*i+(side==="dest"?45:0)}
 }
 export function album(){let tracks=names.map(song)
 if(mode==="duplicate"&&side==="dest")tracks.push({...tracks[0],id:"duplicate"})
 if(mode==="different-version"&&side==="dest")tracks[0].name+=" (Live)"
 return {album:albumInfo,tracks}}
 export function search(){return {tracks:album().tracks}}
 export function stream(){}
 export function qualities(){return [{id:side==="dest"?"lossless":"high",available:true}]}
 `
			makeSrc := func(id string) *plugin.Source {
				return startStatsTestPlugin(t, id, "const mode='"+mode+"',side='"+id+"';"+js)
			}
			b, s := makeSrc("base"), makeSrc("dest")
			c := matchingContent(t, s)
			c.Plugin = func(id string) *plugin.Source {
				if id == "base" {
					return b
				}
				return s
			}
			page, err := b.Album("base")
			if err != nil {
				t.Fatal(err)
			}
			a := page.Tracks[0]
			a.Year = 0
			a.Number = 0
			if mode == "wrong-id" {
				a.ID = "different"
			}
			good := mode == "solo" || mode == "ensemble" || mode == "reverse"
			alt, ok, err := c.findAlternativeVerified(s, a, a.Key(), "")
			if ok != good || good && (alt.TrackID != "dest0" || alt.Approximate || alt.Evidence.SafeForWrite()) {
				t.Fatalf("got %+v %v %v", alt, ok, err)
			}
			if !good {
				return
			}
			if src, id, _, ok := c.ResolveBestTarget(a); !ok || src != "dest" || id != "dest0" {
				t.Errorf("auto=%v %v %v", src, id, ok)
			}
			c.Data = &Data{Dir: c.Data.Dir}
			if m, ok := c.PeekMatchMeta("dest", a); !ok || m.Artist == a.ArtistNames() || m.Approximate || m.Evidence.ArtistRatio != 0 {
				t.Errorf("bad credit cache %+v", m)
			}
		})
	}
}

func TestCompactEditionCannotAutoPlayWhenAlbumLookupFails(t *testing.T) {
	s := startStatsTestPlugin(t, "dest", `
 export function search(){return {tracks:[{id:"later",name:"Glass Rivers",artists:[{name:"Nova"}],album:{id:"later",name:"Lights - Deluxe"},duration:181440}]}}
 export function album(){throw Error("timeout")}
 export function qualities(){return [{id:"hires",available:true}]}
 export function stream(){}
 `)
	c := matchingContent(t, s)
	a := matchingTarget("Glass Rivers")
	a.Album.ID = "earlier"
	a.Duration = 180 * time.Second
	if source, _, _, _ := c.ResolveBestTarget(a); source != "base" {
		t.Error("unchecked edition won auto best")
	}
	if _, _, _, ok := c.ResolveAlternativeTarget(a, "base"); ok {
		t.Error("unchecked edition won fallback")
	}
}

func TestCompactUnopposedReleaseChecksYearsBeforeAutoPlayback(t *testing.T) {
	c, s, a := releaseFixture(t)
	a.Year = 0
	a.Number = 0
	if err := s.SetSetting("missing", "yes"); err != nil {
		t.Fatal(err)
	}
	if alt, ok, _ := c.findAlternativeVerified(s, a, a.Key(), ""); ok {
		t.Errorf("compact same-name entry selected newer release: %s", alt.TrackID)
	}
}

func TestSuggestionIsolationAndExpiry(t *testing.T) {
	s := startStatsTestPlugin(t, "dest", `
 let count=0
 export function search(){return {tracks:[{id:String(++count),name:"Long Title",artists:[{name:"Other"}],duration:180000}]}}
 export function qualities(){return [{id:"high",available:true}]}
 `)
	c := matchingContent(t, s)
	a := matchingTarget("Long Title")
	now := time.Now()
	c.Data.Now = func() time.Time { return now }
	who := "one"
	c.Account = func(string) string { return who }
	m, ok, err := c.findAlternative(s, a, a.Key(), "")
	if !ok || !m.Approximate || err != nil {
		t.Fatal(m, err)
	}
	check := func(id string, want bool) {
		t.Helper()
		if v, ok := c.PlaybackMatch("dest", id, a); ok != want || ok && !v.Approximate {
			t.Errorf("suggestion %s: %+v %v", id, v, ok)
		}
	}
	check(m.TrackID, true)
	check("other-id", false)
	who = "two"
	check(m.TrackID, false)
	who = "one"
	a.Duration += time.Second
	check(m.TrackID, false)
	a.Duration -= time.Second
	now = now.Add(time.Hour)
	check(m.TrackID, false)
	c.TrackOverride = func(string) (model.TrackSourceChoice, bool) {
		return model.TrackSourceChoice{Source: "dest", ID: m.TrackID, Quality: "high", Approximate: true}, true
	}
	check(m.TrackID, true)
	check("different", false)
}

// Replay reduced catalog rows through both plugin boundaries. The input is a
// playlist entry without the date, album artist or track position.
func TestQualityReplayCompactCatalog(t *testing.T) {
	const provider = `
const group = ensemble ? "stellatram" : base ? "Rigel Theatre" : "Rigël Theatre"
const singers = ["ほいみん","奈雪ニーカ","urushi","月宮瑠璃華"]
const title = ensemble ? "METHOD_HYMME_STAUROLITE/.sync_with.YEqejyu" : "Lengsel"
const old = ensemble ? "35338410" : "3390058"
function credits(names) {return names.map(name=>({name}))}
export function album({id}) {
 const later = id==="79164588"
 const name = ensemble ? "Kaleido Sphere ～天淵の双つ星～" : base ? "LengseL" : "Lengsel -Ghosts of Memories-"
 const date = ensemble ? (base?"2016-10-30":"2016-10-29") : (base?"2015-10-25":"2015-10-24")
 const album = {id,name,artists:credits([group]),released:later?"2020-06-29":date}
 const rows = ensemble ? [
  [title,387000,387040,singers],
  ["EXEC_HYMME_SEAMLESSECHO=H:D/.",390000,390186,[singers[3]]],
  ["METHOD_HYMME_AMENOFLAME/.",294000,294026,[singers[2]]],
  ["つちかひの唄",266000,266893],
  ["EXEC_HYMME_TRUEBLUE/.",323000,323106,[singers[0]]]
 ] : [
  [later?"Lengsel (feat. ミーウェル)":title,302262,later?300822:302213,later?[group,"Miwele"]:["Saeko"]],
  ["SPÏKA",337711,337666],
  ["RiET-949",283324,283293],
  ["Riness - Ghosts of Memories -",349910,349866,["Saeko"]],
  ["Lengsel - Eternal Mind -",302000,302520]
 ]
 const useIndividualCredits = ensemble ? base : !base
 const tracks=rows.map(([name,left,right,artists],i)=>({
  id:base||i?id+"-"+i:later?"1365666511":ensemble?"471403216":"36103373",
  name,album,duration:base?left:right,artists:credits(useIndividualCredits && artists ? artists : [group])
 }))
 return {album,tracks}
}
export function search({kind}) {
 const pages=(ensemble||solo?[old]:["79164588",old]).map(id=>album({id}))
 if(kind==="albums")return {albums:pages.map(p=>p.album)}
 return {tracks:pages.map(p=>({...p.tracks[0],album:{id:p.album.id,name:p.album.name}}))}
}
export function stream(){}
export function qualities({id}) {return [{id:base?"high":id==="1365666511"?"hires":"lossless",available:true}]}
`
	for _, tc := range []struct{ name, flags, origin, want string }{
		{"newer-first", "ensemble=false,solo=false", "1030224", "36103373"},
		{"solo-credit-only", "ensemble=false,solo=true", "1030224", "36103373"},
		{"collective", "ensemble=true,solo=true", "15565155", "471403216"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := startStatsTestPlugin(t, "base", "const base=true,"+tc.flags+";"+provider)
			dest := startStatsTestPlugin(t, "dest", "const base=false,"+tc.flags+";"+provider)
			sources := map[string]*plugin.Source{"base": base, "dest": dest}
			c := &Content{
				Data:    &Data{Dir: t.TempDir()},
				Sources: func() []*plugin.Source { return []*plugin.Source{base, dest} },
				Plugin:  func(id string) *plugin.Source { return sources[id] },
			}
			page, err := base.Album(tc.origin)
			if err != nil {
				t.Fatal(err)
			}
			a := page.Tracks[0]
			a.Year, a.Number, a.AlbumArtist = 0, 0, ""
			if src, id, q, ok := c.ResolveBestTarget(a); !ok || src != "dest" || id != tc.want || q != "lossless" {
				t.Errorf("auto got %s %s %s", src, id, q)
			}
			c.Data = &Data{Dir: c.Data.Dir}
			alt, ok, err := c.findAlternative(dest, a, a.Key(), "")
			if !ok || err != nil || alt.TrackID != tc.want || alt.Approximate || alt.Evidence.SafeForWrite() {
				t.Fatalf("after restart: %+v %v", alt, err)
			}
		})
	}
}
