package online

import (
	"testing"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

// Catalogs sometimes mark every song on a concert recording as live on just
// one service. The search endpoint may only return a shorter studio version.
const concertFixtureJS = `
const labeled = side==="marked"
const singers=[{name:"Nova"}]
const release={id:side,name:mode==="generic"?"Night Sky":"Nova 2016 Concert Lights",artists:singers,released:"2017-01-23"}
if(labeled && mode==="year")release.released="2020-01-23"
if(labeled && mode==="different")release.name+=" Evening Show"
if(labeled && mode==="artist")release.artists=[{name:"Other"}]
export function album(){
 const names=["Glow","Silent Dawn","Silver River","Winter Sky","Promise","Far Away","Wind"]
 let tracks=names.map((name,i)=>{
   if(labeled && mode==="weak"&&i>2)name+=" other"
   if(labeled && (mode!=="single"||i===0) && !(mode==="mixed"&&i===1))name+=" (Live)"
   if(labeled && !i && mode==="remix")name+=" (Remix)"
   if(!labeled && !i && mode==="studio")name+=" (Studio)"
   let duration=354000+10000*i+(labeled?0:168)
   if(labeled&&!i&&mode==="length")duration+=3000
   const artists=labeled&&!i&&mode==="singer"?[{name:"Other"}]:singers
   return {id:side+i,name,artists,isrc:mode==="bad-code"?"USAAA0000002":"",album:release,duration,trackNo:labeled&&mode==="position"&&!i?9:mode==="position"?i+1:0}
 })
 if(labeled&&mode==="duplicate")tracks.push({...tracks[0],id:"again"})
 if(!labeled)tracks=tracks.slice(0,5)
 return {album:release,tracks:labeled?tracks.reverse():tracks}
}
export function search({kind}){
 if(host.setting("offline")==="yes")throw Error("offline")
 if(kind==="albums")return {albums:[release]}
 if(mode==="album-only")return {tracks:[{id:"studio",name:"Glow",artists:singers,album:{id:"other",name:"Studio"},duration:217000}]}
 return {tracks:album().tracks}
}
export function qualities(){return [{id:"lossless",available:true}]}
export function stream(){}
`

func TestConcertPlaybackAcrossCatalogs(t *testing.T) {
	for _, mode := range []string{"album-only", "direct", "generic", "single", "mixed", "different", "year", "artist", "singer", "weak", "duplicate", "remix", "studio", "length", "position", "wrong-id", "bad-code"} {
		t.Run(mode, func(t *testing.T) {
			sources := map[string]*plugin.Source{}
			for _, side := range []string{"plain", "marked"} {
				sources[side] = startStatsTestPlugin(t, side, "const side='"+side+"',mode='"+mode+"';"+concertFixtureJS)
			}
			for _, src := range []string{"plain", "marked"} {
				dst := "marked"
				if src == "marked" {
					dst = "plain"
				}
				from, to := sources[src], sources[dst]
				page, err := from.Album(src)
				if err != nil {
					t.Fatal(err)
				}
				locate := func(n string) *model.Track {
					for _, v := range page.Tracks {
						if v.ID == src+n {
							return v
						}
					}
					t.Fatal("missing fixture")
					return nil
				}
				a := locate("0")
				if mode == "bad-code" {
					a.ISRC = "USAAA0000001"
				}
				if mode == "wrong-id" {
					a.ID = "other"
				}
				c := &Content{Data: &Data{Dir: t.TempDir()}, Plugin: func(id string) *plugin.Source { return sources[id] }}
				alt, ok, err := c.findAlternativeVerified(to, a, a.Key(), "")
				pass := mode == "direct" || mode == "album-only"
				if ok != pass || pass && (err != nil || alt.TrackID != dst+"0" || alt.Approximate || alt.Evidence.Path != "release-live" || alt.Evidence.SafeForWrite()) {
					t.Errorf("%s to %s: %v %+v %v", src, dst, ok, alt, err)
				}
				if !pass || !ok {
					continue
				}
				if m, ok := c.cachedCatalogCandidate("uncached", dst, "", a); ok || m.TrackID != "" {
					t.Fatal("playback-only concert evidence entered playlist writes")
				}
				if err = to.SetSetting("offline", "yes"); err != nil {
					t.Fatal(err)
				}
				c.Data = &Data{Dir: c.Data.Dir}
				m, hit := c.PlaybackMatch(dst, alt.TrackID, a)
				if !hit || m.Title != map[string]string{"plain": "Glow", "marked": "Glow (Live)"}[dst] {
					t.Errorf("lost original listing %+v", m)
				}
				if song, err := c.catalogSong(to, "list", a); err != nil || song.ID != alt.TrackID {
					t.Fatalf("independent concert check: %v %v", song, err)
				}
				b := locate("1")
				second, ok, err := c.findAlternativeVerified(to, b, b.Key(), "")
				if !ok || second.TrackID != dst+"1" || second.Approximate || err != nil {
					t.Errorf("offline sibling %s: %+v, %v", src, second, err)
				}
				if err = to.SetSetting("offline", ""); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

// A provider may put two disjoint parts of a concert under different album
// IDs. An already cached match for the first part must not hide the second.
func TestConcertFragments(t *testing.T) {
	for _, mode := range []string{"parts", "overlap", "date", "credits", "wrong-song", "no-companion"} {
		t.Run(mode, func(t *testing.T) {
			const js = `
 const artists=[{name:"Nova"}]
 function info(id){
 return {id,name:"Nova 2016 Concert Lights",artists:id==="sideA"&&mode==="credits"?[{name:"Other"}]:artists,released:id==="sideA"&&mode==="date"?"2017-01-25":"2017-01-23"}
 }
 export function album({id}){
 const album=info(id)
 const tracks=["Glow","Silent Dawn","Silver River","Winter Sky","Promise","Far Away","Wind"].map((name,i)=>({
 name:(mode==="wrong-song"&&id==="sideB"&&i===6?"Different":name)+(id==="full"?" (Live)":""),artists,album,id:id+i,duration:354000+i*2000}))
 return {album,tracks:id==="full"?tracks:id==="sideA"?tracks.slice(0,mode==="overlap"?6:5):tracks.slice(5)}
 }
 export function search({kind}){
 return kind==="albums"?{albums:(full?["full"]:mode==="no-companion"?["sideB"]:["sideA","sideB"]).map(info)}:{tracks:[]}
 }
 export function qualities(){return [{id:"lossless",available:true}]}
 export function stream(){}
 `
			s := map[string]*plugin.Source{}
			for _, name := range []string{"full", "parts"} {
				s[name] = startStatsTestPlugin(t, name, "const mode='"+mode+"',full='"+name+"'==='full';"+js)
			}
			c := &Content{Data: &Data{Dir: t.TempDir()}, Plugin: func(id string) *plugin.Source { return s[id] }}
			full, err := s["full"].Album("full")
			if err != nil {
				t.Fatal(err)
			}
			part, err := s["parts"].Album("sideB")
			if err != nil {
				t.Fatal(err)
			}
			if mode == "parts" {
				first := full.Tracks[0]
				a, ok, e := c.findAlternativeVerified(s["parts"], first, first.Key(), "")
				if !ok || e != nil || a.TrackID != "sideA0" {
					t.Fatalf("first: %+v %v", a, e)
				}
				c.Data = &Data{Dir: c.Data.Dir}
			}
			for _, tc := range []struct {
				to, id string
				from   *model.Track
			}{{"parts", "sideB5", full.Tracks[5]}, {"full", "full5", part.Tracks[0]}} {
				a, ok, e := c.findAlternativeVerified(s[tc.to], tc.from, tc.from.Key(), "")
				if ok != (mode == "parts") || ok && (a.TrackID != tc.id || a.Approximate || e != nil) {
					t.Errorf("to %s: %t %s %v", tc.to, ok, a.TrackID, e)
				}
			}
		})
	}
}
