package online

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

func matchingContent(t *testing.T, src *plugin.Source) *Content {
	base := startStatsTestPlugin(t, "base", `
 export function qualities(){return [{id:"high",available:true}]}
 export function stream(){return {url:"https://base.invalid/example",quality:"high"}}
 `)
	return &Content{Data: &Data{Dir: t.TempDir()}, Plugin: func(id string) *plugin.Source {
		if id == "base" {
			return base
		}
		if id == src.ID() {
			return src
		}
		return nil
	}, Sources: func() []*plugin.Source { return []*plugin.Source{base, src} }, Chosen: func() string { return "base" }, AutoBest: func() bool { return true }, Post: func(f func()) { f() }}
}

func matchingTarget(title string) *model.Track {
	return &model.Track{Source: "base", ID: "original", Title: title, Artists: []model.ArtistRef{{Name: "Nova"}}, Album: model.AlbumRef{Name: "Lights"}, Duration: 180 * time.Second}
}

func TestVerifiedSourceRejectsDifferentLiveTitle(t *testing.T) {
	s := startStatsTestPlugin(t, "dest", `
 export function search({query,kind}){
 if(kind!=="tracks")return {albums:[]}
 const name = query.startsWith("Rain") ? "Snow (Live)" : "Tea Funk (Live)"
 return {tracks:[{id:"different",name,artists:[{name:"Nova"}],album:{name:"Lights"},duration:180000,number:5,trackNo:5,disc:2}]}
 }
 export function qualities(){return [{id:"lossless",available:true}]}
 export function stream(){return {url:"https://dest.invalid/example",quality:"lossless"}}
 `)
	c := matchingContent(t, s)
	a := matchingTarget("Rain (Live)")
	src, id, q, ok := c.ResolveBestTarget(a)
	meta, hit := c.PeekMatchMeta("dest", a)
	if !ok || src != "base" || id != "original" || q != "high" || hit && !meta.Approximate {
		t.Fatalf("substituted different live song %s %s %s %+v", src, id, q, meta)
	}
	r, err := s.Search("Rain", model.SearchTracks, 0)
	if err != nil || len(r.Tracks) == 0 {
		t.Fatalf("no tracks: %v", err)
	}
	if tr := r.Tracks[0]; tr.Number != 5 || tr.Disc != 2 {
		t.Errorf("missing track no/disc %+v", tr)
	}
	a = matchingTarget("Tea Funk")
	b := matchingTarget("Tea Funk (Live)")
	b.Source = "dest"
	b.ID = "different"
	if samePlaylistSong(a, b) {
		t.Error("live duplicate")
	}
	b.Title = "Tea Funk XXX"
	a.Title = "XXX Tea Funk"
	if !samePlaylistSong(a, b) {
		t.Error("missed moved phrase")
	}
}
func TestRankRetainsWinningMetadata(t *testing.T) {
	s := startStatsTestPlugin(t, "dest", `
 export function search({query,kind}){
 if(kind!=="tracks")return {albums:[]}
 return {tracks:[{id:"same",name:query.endsWith("Nova")?"Tea Funk (Live)":"Tea Funk",artists:[{name:"Nova"}],album:{name:"Lights"},duration:180000}]}
 }
 `)
	c := matchingContent(t, s)
	a := matchingTarget("Tea Funk")
	res, err := c.searchTrackMatches(s, a, 3)
	if err != nil || len(res) == 0 {
		t.Fatalf("no matches: %v", err)
	}
	if res[0].track.Title != a.Title {
		t.Errorf("score attached to %s", res[0].track.Title)
	}
}
func TestAlbumTimeoutIsNotNegativeCached(t *testing.T) {
	s := startStatsTestPlugin(t, "dest", `
 let count=0
 export function search({kind}){
 if(kind==="albums")return {albums:[{id:"al",name:"Lights",artists:[{name:"Nova"}]}]}
 return {tracks:[]}
 }
 export function album(){
 if (++count===1) throw new Error("temporary timeout")
 return {album:{id:"al",name:"Lights",artists:[{name:"Nova"}]},tracks:[{id:"found",name:"Tea Funk",artists:[{name:"Nova"}],album:{name:"Lights"},duration:180000}]}
 }
 `)
	c := matchingContent(t, s)
	now := time.Now()
	c.Data.Now = func() time.Time { return now }
	a := matchingTarget("Tea Funk")
	for _, d := range []int{0, 1, 29, 31} {
		now = time.Now().Add(time.Duration(d) * 24 * time.Hour)
		res, err := c.searchTrackMatches(s, a, 3)
		if d == 0 && err == nil || d > 0 && (err != nil || len(res) != 1) {
			t.Errorf("day %d: %v %v", d, res, err)
		}
	}
}
func TestRecallStopsAtDeadline(t *testing.T) {
	s := startStatsTestPlugin(t, "dest", `
 let n=0
 export function search({query,kind}){
 if(query==="auditCounter")return {tracks:[{id:"log",name:String(n)}]}
 n++
 if(n===1){const start=Date.now();while(Date.now()-start<70){}}
 return {tracks:[]}
 }
 export function qualities(){return [{id:"lossless",available:true}]}
 export function stream(){return {url:"https://dest.invalid/example",quality:"lossless"}}
 `)
	c := matchingContent(t, s)
	original := AutoBestTimeout
	AutoBestTimeout = 20 * time.Millisecond
	defer func() { AutoBestTimeout = original }()
	a := matchingTarget("Tea Funk")
	start := time.Now()
	src, id, q, ok := c.ResolveBestTarget(a)
	elapsed := time.Since(start)
	time.Sleep(160 * time.Millisecond)
	r, err := s.Search("auditCounter", model.SearchTracks, 0)
	if err != nil || len(r.Tracks) == 0 {
		t.Fatalf("counter: %v", err)
	}
	if elapsed > 100*time.Millisecond || !ok || src != "base" || id != "original" || q != "high" || r.Tracks[0].Title != "1" {
		t.Errorf("elapsed %s calls %s", elapsed, r.Tracks[0].Title)
	}
}

func TestResumeAfterUnplayableFirstPage(t *testing.T) {
	s := startStatsTestPlugin(t, "dest", `
 export function search({query,offset,kind}){
 if (kind!=="tracks")return {albums:[]}
 const id=offset>0?"nextPage":query==="Tea Funk Nova"?"blocked":"correct"
 return {tracks:[{id,name:"Tea Funk",artists:[{name:"Nova"}],album:{name:"Lights"},duration:180000}],more:true}
 }
 export function qualities({id}){return [{id:"lossless",available:id!=="blocked"}]}
 export function stream(){return {url:"https://dest.invalid/example",quality:"lossless"}}
 `)
	c := matchingContent(t, s)
	a := matchingTarget("Tea Funk")
	alt, ok, err := c.findAlternative(s, a, a.Key(), "")
	if !ok || err != nil || alt.TrackID != "nextPage" && alt.TrackID != "correct" {
		t.Errorf("did not resume: %v %v", alt, err)
	}
}
func TestCatalogRankingBridge(t *testing.T) {
	s := startStatsTestPlugin(t, "dest", `
 export function search(){
 const a={name:'XXX Tea Funk',artists:['Nova'],duration:180000}
 const tracks=[{id:'live',name:'XXX Tea Funk (Live)',artists:[{name:'Nova'}],duration:180000},{id:'exact',name:'Tea Funk XXX',artists:[{name:'Nova'}],duration:180000}]
 const r=host.matchTracks(a,tracks)
 return {tracks:r.filter(x=>x.write).map(x=>({id:x.id,name:'song'}))}
 }`)
	res, err := s.Search("x", model.SearchTracks, 0)
	if err != nil || len(res.Tracks) != 1 || res.Tracks[0].ID != "exact" {
		t.Fatalf("bridge: %v %v", res, err)
	}
}

func TestResolveNativePlaylistIDBeforeWrite(t *testing.T) {
	s := startStatsTestPlugin(t, "netease", `
 let chosen=""
 export function search(){return {tracks:[{id:"live",name:"XXX Tea Funk (Live)",artists:[{name:"Nova"}],duration:180000},{id:"right",name:"Tea Funk XXX",artists:[{name:"Nova"}],duration:180000}]}}
 export function playlist({id}){return {id,tracks:chosen?[{id:chosen,name:"localized"}]:[]}}
 export function addToPlaylist({trackIds}){if(trackIds.join()!=="right")throw Error("missing native id");chosen=trackIds[0]}
 `)
	c := matchingContent(t, s)
	a := matchingTarget("XXX Tea Funk")
	if _, err := c.writePlaylistTrack("netease", playlistTarget{c.Space("netease"), "list"}, a, false); err != nil {
		t.Fatal(err)
	}
	if _, err := c.writePlaylistTrack("netease", playlistTarget{c.Space("netease"), "list"}, a, false); err != ErrPlaylistDuplicate {
		t.Fatalf("second add: %v", err)
	}
}

func TestSharedMatchCancellation(t *testing.T) {
	c := &Content{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	entered, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	work := func(ctx context.Context) (*int, error) {
		calls.Add(1)
		select {
		case <-entered:
		default:
			close(entered)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-release:
			x := 42
			return &x, nil
		}
	}
	first, second := make(chan error, 1), make(chan error, 1)
	go func() { _, err := sharedMatchRequest(ctx, c, "s", "k", work); first <- err }()
	<-entered
	go func() { _, err := sharedMatchRequest(context.Background(), c, "s", "k", work); second <- err }()
	for until := time.Now().Add(time.Second); ; {
		c.requests.mu.Lock()
		users := 0
		for _, call := range c.requests.running {
			users += call.users
		}
		c.requests.mu.Unlock()
		if users == 2 {
			break
		}
		if time.Now().After(until) {
			t.Fatal("not coalesced")
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	if err := <-first; !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel %v", err)
	}
	close(release)
	if err := <-second; err != nil || calls.Load() != 1 {
		t.Fatalf("other user lost request: %v, %d", err, calls.Load())
	}
}

func TestPluginReceivesCancellation(t *testing.T) {
	s := startStatsTestPlugin(t, "dest", `
 let aborted=false
 export async function search({signal,query}){
  if(query==="counter")return {tracks:[{id:"1",name:String(aborted)}]}
  if(!signal)throw Error("missing signal")
  return await new Promise(resolve=>signal.addEventListener("abort",()=>{aborted=true;resolve({tracks:[]})}))
 }`)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	_, err := s.SearchContext(ctx, "x", model.SearchTracks, 0, "", true)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	res, err := s.Search("counter", model.SearchTracks, 0)
	if err != nil || len(res.Tracks) != 1 || res.Tracks[0].Title != "true" {
		t.Fatalf("not aborted: %+v %v", res, err)
	}
}

func TestIncompleteMatchDoesNotPoisonCache(t *testing.T) {
	s := startStatsTestPlugin(t, "dest", `
 let pass=0
 export function search({query}){
 if(query==="counter")return {tracks:[{id:"c",name:String(pass)}]}
 pass++
 if(pass<=2)return {tracks:[],partial:true}
 return {tracks:[{id:"found",name:"Rain",artists:[{name:"Nova"}],duration:180000}]}
 }`)
	c := matchingContent(t, s)
	a := matchingTarget("Rain")
	a.Album.Name = ""
	_, _, err := c.matchTrackInSource(s, a, a.Key())
	if err == nil {
		t.Error("partial result reported as complete")
	}
	if _, ok, err := c.matchTrackInSource(s, a, a.Key()); !ok || err != nil {
		t.Fatalf("retry: %v", err)
	}
	a.Title = "Edited"
	if _, ok := c.PeekMatchMeta(s.ID(), a); ok {
		t.Error("wrong metadata from cache")
	}
}
func TestConfirmedEmptyExpiresQuickly(t *testing.T) {
	s := startStatsTestPlugin(t, "dest", `
 let pass=0
 export function search({query}){
 if(query==="counter")return {tracks:[{id:"c",name:String(pass)}]}
 pass++
 return {tracks:[]}
 }`)
	c := matchingContent(t, s)
	a := matchingTarget("Rain")
	a.Album.Name = ""
	now := time.Now()
	c.Data.Now = func() time.Time { return now }
	for _, delay := range []time.Duration{0, time.Second, time.Minute} {
		now = now.Add(delay)
		if _, _, err := c.matchTrackInSource(s, a, a.Key()); err != nil {
			t.Fatal(err)
		}
	}
	res, _ := s.Search("counter", model.SearchTracks, 0)
	if res.Tracks[0].Title != "4" {
		t.Errorf("requests %s", res.Tracks[0].Title)
	}
}
func TestRateLimitedSourceBacksOff(t *testing.T) {
	s := startStatsTestPlugin(t, "dest", `
 let n=0
 export function search({query}){
 if(query==="counter")return {tracks:[{id:"log",name:String(n)}]}
 n++;throw Error("HTTP 429")
 }`)
	c := matchingContent(t, s)
	a := matchingTarget("Rain")
	for range 2 {
		_, err := c.searchTrackMatches(s, a, 3)
		if err == nil {
			t.Fatal("limit swallowed")
		}
	}
	res, _ := s.Search("counter", model.SearchTracks, 0)
	if res.Tracks[0].Title != "1" {
		t.Errorf("rate limit retried %s", res.Tracks[0].Title)
	}
}
func TestPlaceholderReusesFirstSearch(t *testing.T) {
	s := startStatsTestPlugin(t, "dest", `
 let n=0
 export function search({query}){
 if(query==="counter")return {tracks:[{id:"log",name:String(n)}]}
 n++;return {tracks:[{id:"id",name:"Rain",artists:[{name:"Nova"}],duration:180000}]}
 }`)
	c := matchingContent(t, s)
	if x := c.resolveCrossDevicePlaceholder(matchingTarget("Rain"), "nomatch"); x == nil || x.TrackID != "id" {
		t.Fatalf("recovery: %+v", x)
	}
	res, _ := s.Search("counter", model.SearchTracks, 0)
	if res.Tracks[0].Title != "1" {
		t.Errorf("repeated query %s", res.Tracks[0].Title)
	}
}

func TestManualProgressAndStrictQualityProbe(t *testing.T) {
	makeSource := func(id, wait string) *plugin.Source {
		return startStatsTestPlugin(t, id, `
 export async function search(){`+wait+`;return {tracks:[{id:"x",name:"Rain",artists:[{name:"Nova"}],duration:180000}]}}
 export function qualities({matching,signal}){if(!matching||!signal)throw Error("missing match context");return [{id:"high",available:true}]}
 export function stream(){return {}}
 `)
	}
	fast := makeSource("fast", "")
	slow := makeSource("slow", "await new Promise(r=>setTimeout(r,100))")
	c := matchingContent(t, fast)
	c.Sources = func() []*plugin.Source { return []*plugin.Source{slow, fast} }
	c.Plugin = func(s string) *plugin.Source {
		if s == "fast" {
			return fast
		}
		return slow
	}
	events := make(chan int, 3)
	c.AlternativeQualityUpdates(matchingTarget("Rain"), nil, func(v []AlternativeSource) { events <- len(v) }, func(v []AlternativeSource, err error) {
		if err != nil {
			t.Error(err)
		}
		events <- len(v)
		close(events)
	})
	var got []int
	for n := range events {
		got = append(got, n)
	}
	if len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Errorf("progress %v", got)
	}
}

func TestBridgeRetainsDiscNumber(t *testing.T) {
	s := startStatsTestPlugin(t, "dest", `
 export function search(){
 const a={name:'Tea Funk',artists:['Nova'],album:{name:'Lights'},duration:180000,disc:1}
 const r=host.matchTracks(a,[{...a,id:'wrong',disc:undefined,discNo:2}])
 return {tracks:r.filter(x=>x.write).map(x=>({id:x.id,name:'song'}))}
 }`)
	res, err := s.Search("x", model.SearchTracks, 0)
	if err != nil || len(res.Tracks) != 0 {
		t.Fatalf("disc conflict ignored: %v %v", res, err)
	}
}

func TestCachedReleaseSkipsOtherRecording(t *testing.T) {
	s := startStatsTestPlugin(t, "dest", `
 export function search(){return {tracks:[]}}
 export function qualities({id}){return [{id:"lossless",available:id!=="blocked"}]}
 export function stream(){return {url:"https://dest.invalid/example",quality:"lossless"}}
 `)
	c := matchingContent(t, s)
	a := matchingTarget("Tea Funk")
	x, y, z := *a, *a, *a
	x.ID, x.ISRC = "blocked", "USABC2200001"
	y.ID, y.ISRC, y.Duration = "other", "USABC2200002", 182*time.Second
	z.ID, z.ISRC, z.Album = "playable", x.ISRC, model.AlbumRef{Name: "Another Album"}
	box := matchBox{}
	for _, r := range rankTrackCandidates(a, []*model.Track{&x, &y, &z}, 3) {
		box.Candidates = append(box.Candidates, candidateMeta(r))
	}
	matchStore(c.Data, c.identityKey(s.ID(), a), identityPolicy, &box, matchGeneration(c.Data))
	alt, ok, err := c.findAlternative(s, a, a.Key(), "")
	if err != nil || !ok || alt.TrackID != "playable" {
		t.Fatalf("missed playable release in cache: %+v %v", alt, err)
	}
}
