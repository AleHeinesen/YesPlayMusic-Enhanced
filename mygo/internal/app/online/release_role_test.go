package online

import (
	"context"
	"testing"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

// Small, offline stand-ins for three plugins and four independently named
// catalogs. The album order varies. A 114-second edit must never pick the
// 213-second track, even when a translation masks the version in search.
const soundtrackJS = `
const composer = {name:"高梨康治"}, singer = {name:"松井恵理子"}
function page(key) {
 const kg=key==="kg", qq=key==="qq", ne=!kg&&!qq
 const prefix=key==="qq"||key==="lx"?(qq?"qq:":"netease:"):""
 const artist=kg && mode==="different-owner"?singer:composer
 const album={id:prefix+"ost",name:"サウンドトラック 2"+(qq?" (原声带2)":""),artists:[artist],released:"2015-03-04"}
 const main="バースデイ・ソング"+(qq?" (生日歌)":"")
 const edit=main+(ne?"ー劇中version":" (劇中 version)")
 const tracks=[edit,main,"挑戦者たち","月の周辺","空の旅","雪の夜","あした"].map((name,i)=>{
   let artists=[composer]
   if(i<2&&!ne) artists=i===1&&kg?[composer,singer]:[singer]
   if(qq&&i>=2) name+=" ("+["挑战者","月的周边","空中之旅","雪夜","明天"][i-2]+")"
   if(i===0&&ne&&mode==="live") name+=" (Live)"
   if(i===0&&ne&&mode==="studio") name=main+"ー録音version"
   if(i===0&&ne&&mode==="identical-duration") name=main
   const slot=i===0&&ne&&mode==="wrong-slot"?8:i+1
   return {name,album,artists,id:prefix+"song"+i,trackNo:kg&&mode!=="wrong-slot"?0:slot,duration:i===0?(kg?114364:qq?114000:114333):i===1?(ne?213760:213000):60000+i*1000}
 })
 if(ne&&mode==="duplicate")tracks.push({...tracks[0],id:prefix+"copy"})
 return {album,tracks:ne?tracks.reverse():tracks}
}
export function album({id}) {return page(id.startsWith("qq:")?"qq":id.startsWith("netease:")?"lx":native)}
export function search({provider,query}) {
 if(query.includes("松井恵理子")||query.includes("高梨康治"))return {tracks:[]}
 const key=provider==="netease"||native==="qq"&&host.setting("searchMode")==="netease"?"lx":provider||native
 const tracks=page(key).tracks
 return {tracks:tracks.filter(v=>v.id.endsWith("song0")||v.id.endsWith("song1"))}
}
export function qualities(){return [{id:"lossless",available:true}]}
export function stream(){}
`

func soundtrackSources(t *testing.T, mode string) (*Content, map[string]*plugin.Source) {
	t.Helper()
	m := map[string]*plugin.Source{}
	for id, key := range map[string]string{"kugou-lite": "kg", "netease": "ne", "multisource": "qq"} {
		m[id] = startStatsTestPlugin(t, id, "const native='"+key+"',mode='"+mode+"';"+soundtrackJS)
	}
	return &Content{Data: &Data{Dir: t.TempDir()}, Plugin: func(id string) *plugin.Source { return m[id] }}, m
}

func TestSoundtrackCreditsAcrossProviders(t *testing.T) {
	routes := []struct{ source, prefix, mode string }{{"kugou-lite", "", ""}, {"netease", "", ""}, {"multisource", "qq:", "qq"}, {"multisource", "netease:", "netease"}}
	c, s := soundtrackSources(t, "")
	for _, from := range routes {
		page, err := s[from.source].Album(from.prefix + "ost")
		if err != nil {
			t.Fatal(err)
		}
		for _, to := range routes {
			if from == to {
				continue
			}
			dst := s[to.source]
			if err := dst.SetSetting("searchMode", to.mode); err != nil {
				t.Fatal(err)
			}
			for _, suffix := range []string{"song0", "song1"} {
				t.Run(from.source+from.prefix+"-to-"+to.source+to.prefix+"/"+suffix, func(t *testing.T) {
					var a *model.Track
					for _, tr := range page.Tracks {
						if tr.ID == from.prefix+suffix {
							a = tr
						}
					}
					if a == nil {
						t.Fatal("missing fixture")
					}
					c.Data = &Data{Dir: t.TempDir()}
					alt, ok, e := c.findAlternativeVerified(dst, a, a.Key(), "")
					if !ok || e != nil || alt.TrackID != to.prefix+suffix || alt.Approximate {
						t.Fatalf("verified %+v %v", alt, e)
					}
					c.Data = &Data{Dir: c.Data.Dir}
					m, ok := c.PeekMatchMeta(to.source, a)
					if !ok || m.TrackID != alt.TrackID || m.Approximate || m.Evidence.Path == "release-credits" && m.Evidence.SafeForWrite() {
						t.Fatalf("bad disk evidence %+v", m)
					}
					if tr, err := c.catalogSong(dst, to.prefix+"list", a); err != nil || tr.ID != alt.TrackID {
						t.Fatalf("independent credit check: %v %v", tr, err)
					}
				})
			}
		}
	}
}

func TestSoundtrackConflictsAndOwnership(t *testing.T) {
	for _, mode := range []string{"different-owner", "live", "studio", "duplicate", "wrong-slot", "identical-duration"} {
		t.Run(mode, func(t *testing.T) {
			c, s := soundtrackSources(t, mode)
			p, e := s["kugou-lite"].Album("ost")
			if e != nil {
				t.Fatal(e)
			}
			a := p.Tracks[0]
			got, ok, e := c.findAlternativeVerified(s["netease"], a, a.Key(), "")
			if ok != (mode == "different-owner") || ok && (got.TrackID != "song0" || got.Approximate || got.Evidence.SafeForWrite()) {
				t.Fatalf("got %+v %v", got, e)
			}
		})
	}
}

func TestSeparateProviderEditionsAndModeChanges(t *testing.T) {
	s := startStatsTestPlugin(t, "multisource", `
 const artists=[{name:"Nova"}]
 export function search({provider}) {
  const all=provider?[provider]:host.setting("searchMode")==="alternate"?["qq","netease"]:[host.setting("searchMode")]
  return {tracks:all.flatMap(p=>["old","new","remake"].map(id=>album({id:p+":"+id}).tracks[0]))}
 }
 export function album({id}) {
  const album={id,name:"Winter",artists,released:id.endsWith("old")?"2015-10-24":"2020-06-30"}
  return {album,tracks:["Rain","Snow","Stars","Jupiter","Moonlight"].map((name,i)=>({id:id+i,name,artists,album,duration:180000+2000*i}))}
 }
 export function qualities({id}){return [{id:id.startsWith("qq:")?"hires":"lossless",size:40000000,available:true}]}
 export function stream(){}
 `)
	c, _, a := releaseFixture(t)
	a.Year = 0
	base := c.Plugin("base")
	c.Plugin = func(id string) *plugin.Source {
		if id == "base" {
			return base
		}
		return s
	}
	c.Sources = func() []*plugin.Source { return []*plugin.Source{s, base} }
	for _, tc := range []struct{ mode, id string }{{"alternate", "qq:old0"}, {"netease", "netease:old0"}, {"qq", "qq:old0"}} {
		if err := s.SetSetting("searchMode", tc.mode); err != nil {
			t.Fatal(err)
		}
		source, id, _, ok := c.ResolveBestTarget(a)
		if !ok || source != "multisource" || id != tc.id {
			t.Errorf("%s used %s %s", tc.mode, source, id)
		}
	}
}

func TestAlternateProviderFailureDoesNotHideOrPromoteSibling(t *testing.T) {
	for _, mode := range []string{"offline", "timeout", "slow-quality", "near", "only-near"} {
		t.Run(mode, func(t *testing.T) {
			src := startStatsTestPlugin(t, "multisource", "const mode='"+mode+"';"+`
  export async function search({provider}){
   if(!provider)throw Error("mixed catalog")
   if(provider==="qq"){
    if(mode==="offline")throw Error("offline")
    if(mode==="timeout")await new Promise(resolve=>setTimeout(resolve,500))
   }
   const different=mode==="only-near" || provider==="qq"&&mode==="near"
   return {tracks:[{id:provider+":hit",name:"Long Title",artists:[{name:different?"Someone Else":"Nova"}],duration:180000}]}
  }
  export async function qualities({id}){
    if(mode==="slow-quality"&&id.startsWith("qq:"))await new Promise(resolve=>setTimeout(resolve,500))
    return [{id:id.startsWith("qq:")?"hires":"lossless",available:true}]
   }
  export function stream(){}
  `)
			if e := src.SetSetting("searchMode", "alternate"); e != nil {
				t.Fatal(e)
			}
			c := matchingContent(t, src)
			a := matchingTarget("Long Title")
			ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
			defer cancel()
			alt, ok, err := c.verifiedMatch(ctx, src, a, a.Key(), "")
			if mode == "only-near" {
				if ok {
					t.Fatal("automatic playback accepted a suggestion")
				}
				hint, ok, e := c.findAlternative(src, a, a.Key(), "")
				if !ok || e != nil || !hint.Approximate {
					t.Fatalf("no manual warning: %+v %v", hint, e)
				}
				c.Data = &Data{Dir: c.Data.Dir}
				if m, ok := c.PlaybackMatch(src.ID(), hint.TrackID, a); !ok || !m.Approximate {
					t.Fatal("lost warning after restart")
				}
				return
			}
			if !ok || err != nil || alt.Approximate || alt.TrackID != "netease:hit" || len(alt.Options) != 1 || alt.Options[0].ID != "lossless" {
				t.Fatalf("selected %+v %v", alt, err)
			}
			c.Data = &Data{Dir: c.Data.Dir}
			if m, ok := c.PeekMatchMeta(src.ID(), a); !ok || m.TrackID != alt.TrackID {
				t.Fatal("lost successful catalog")
			}
		})
	}
}
