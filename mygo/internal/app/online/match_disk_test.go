package online

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

func TestIdentityDiskRestartIsolationAndEviction(t *testing.T) {
	s := startStatsTestPlugin(t, "dest", `
 let calls=0
 export function search(){return {tracks:[{id:String(++calls),name:"Rain",artists:[{name:"Nova"}],duration:180000}]}}
 export function qualities(){return [{id:"high",available:true}]}
 `)
	c := matchingContent(t, s)
	a := matchingTarget("Rain")
	who := "one"
	c.Account = func(id string) string {
		if id == "base" {
			return who
		}
		return "dest-account"
	}
	now := time.Now()
	dir := c.Data.Dir
	restart := func() {
		c = &Content{Data: &Data{Dir: dir, Now: func() time.Time { return now }}, Plugin: c.Plugin, Account: c.Account}
	}
	check := func(want string) {
		t.Helper()
		m, ok, err := c.matchTrackInSource(s, a, a.Key())
		if err != nil || !ok || m.TrackID != want {
			t.Fatalf("wanted %s, got %s %v", want, m.TrackID, err)
		}
	}
	restart()
	check("1")
	if c.Data.Size() == 0 {
		t.Error("result did not reach managed cache")
	}
	if c.Data.memBytes != 0 {
		t.Error("identity retained in RAM")
	}
	restart()
	if m, ok := c.PeekMatchMeta(s.ID(), a); !ok || m.TrackID != "1" {
		t.Error("missing after restart")
	}
	check("1")
	if c.Data.memBytes != 0 {
		t.Error("read populated memory cache")
	}
	who = "two"
	check("2")
	who = "one"
	check("1")
	c.SetLanguage("de")
	check("3")
	c.SetLanguage("zh-CN")
	check("1")
	if err := s.SetSetting("searchMode", "qq"); err != nil {
		t.Fatal(err)
	}
	check("4")
	now = now.Add(31 * 24 * time.Hour)
	check("5")
	if c.Data.Evict(c.Data.Size()) == 0 {
		t.Fatal("shared quota could not evict match")
	}
	if _, ok := c.PeekMatchMeta(s.ID(), a); ok {
		t.Error("evicted match survived")
	}
	check("6")
	if err := c.Data.Clear(); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.PeekMatchMeta(s.ID(), a); ok {
		t.Error("cleared match survived")
	}
	check("7")
}

func TestIdentityPartialAndApproximateDoNotBecomePersistent(t *testing.T) {
	for _, flag := range []string{"partial", "approx"} {
		t.Run(flag, func(t *testing.T) {
			s := startStatsTestPlugin(t, "dest", `
 let ready=false
 export function search({query}){
 if(query==="enable"){ready=true;return {tracks:[]}}
 const mode="`+flag+`"
 return {partial:!ready&&mode==="partial",tracks:[{id:ready?"final":"temp",name:"Long Title",artists:[{name:!ready&&mode==="approx"?"Unknown Band":"Nova"}],duration:180000}]}
 }`)
			c := matchingContent(t, s)
			a := matchingTarget("Long Title")
			_, _, _ = c.matchTrackInSource(s, a, a.Key())
			if _, err := s.Search("enable", model.SearchTracks, 0); err != nil {
				t.Fatal(err)
			}
			m, ok, err := c.matchTrackInSource(s, a, a.Key())
			if !ok || m.TrackID != "final" || err != nil {
				t.Errorf("unverified result reused: %+v %v", m, err)
			}
		})
	}
}

func TestIdentityLateResultCannotRestoreCache(t *testing.T) {
	s := startStatsTestPlugin(t, "dest", `
 let started=false
 export async function search({query}){
 if(query==="poll")return {tracks:started?[{id:"x",name:"started"}]:[]}
 started=true; await new Promise(r=>setTimeout(r,100))
 return {tracks:[{id:"x",name:"Rain",artists:[{name:"Nova"}],duration:180000}]}
 }`)
	c := matchingContent(t, s)
	a := matchingTarget("Rain")
	done := make(chan error, 1)
	go func() { _, _, err := c.matchTrackInSource(s, a, a.Key()); done <- err }()
	for until := time.Now().Add(time.Second); ; {
		r, err := s.Search("poll", model.SearchTracks, 0)
		if err != nil || time.Now().After(until) {
			t.Fatal("did not start", err)
		}
		if len(r.Tracks) > 0 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if err := c.Data.Clear(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if _, ok := c.PeekMatchMeta(s.ID(), a); ok || c.Data.Size() != 0 {
		t.Fatal("pending response repopulated cache")
	}
}

func TestIdentityReuseChecksAvailabilityAgain(t *testing.T) {
	s := startStatsTestPlugin(t, "dest", `
 let n=0
 export function search(){return {tracks:[{id:"id"+(++n),name:"Rain",artists:[{name:"Nova"}],duration:180000}]}}
 export function qualities({id}){return [{id:"high",available:id!=="id1"||!host.setting("blocked")}]}
 `)
	c := matchingContent(t, s)
	a := matchingTarget("Rain")
	for i, want := range []string{"id1", "id1", "id2"} {
		if i == 2 {
			if err := s.SetSetting("blocked", "yes"); err != nil {
				t.Fatal(err)
			}
		}
		c = &Content{Data: &Data{Dir: c.Data.Dir}, Plugin: c.Plugin}
		alt, ok, err := c.verifiedMatch(context.Background(), s, a, a.Key(), "")
		if err != nil || !ok || alt.TrackID != want {
			t.Fatalf("got %+v %v want %q", alt, err, want)
		}

	}
}

func TestIdentityReadbackMustConfirmActualReference(t *testing.T) {
	s := startStatsTestPlugin(t, "base", `
 let sent=false
 export function playlist({id}){return {id,tracks:sent?[{id:"unrelated",name:"Rain",artists:[{name:"Nova"}],duration:180000}]:[]}}
 export function addToPlaylist(){sent=true}
 `)
	c := &Content{Plugin: func(id string) *plugin.Source { return s }}
	_, err := c.writePlaylistTrack("base", playlistTarget{c.Space("base"), "list"}, matchingTarget("Rain"), false)
	if !errors.Is(err, ErrPlaylistUnconfirmed) {
		t.Fatal("confirmed a different row", err)
	}
	if d, err := s.Playlist("list"); err != nil || len(d.Rows) != 1 || d.Rows[0].Track.ID != "unrelated" {
		t.Fatal("the test must reach readback", err)
	}
}

func TestIdentityDiskOnlyBypassesMemory(t *testing.T) {
	d := &Data{Dir: t.TempDir()}
	d.Put("match", PolicyQualities, "memory")
	if _, ok := peekMatch[string](d, "match", identityPolicy); ok {
		t.Fatal("disk policy read a memory-only entry")
	}
}

func TestIdentityArtistCandidatesSurviveRestartAndClear(t *testing.T) {
	s := startStatsTestPlugin(t, "dest", `
 export function search(){
 if(host.setting("offline"))throw Error("offline")
 return {artists:[{id:"ar",name:"Nova"}]}
 }
 export function artist(){return {artist:{id:"ar",name:"Nova",description:"Bio"}}}
 `)
	c := matchingContent(t, s)
	a := &model.Artist{Source: "base", ID: "orig", Name: "Nova"}
	m, ok, err := c.matchArtistInSource(s, a, "base:orig")
	if err != nil || !ok || m.TrackID != "ar" {
		t.Fatal(m, err)
	}
	if c.Data.memBytes != 0 {
		t.Error("artist match held in memory")
	}
	if err = s.SetSetting("offline", "yes"); err != nil {
		t.Fatal(err)
	}
	c = &Content{Data: &Data{Dir: c.Data.Dir}, Plugin: c.Plugin}
	if entry, found := c.findArtistDescriptionInSource(s, a, "base:orig", ""); !found || entry.Text != "Bio" {
		t.Errorf("artist candidate not shared: %+v", entry)
	}
	if err = c.Data.Clear(); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ = c.matchArtistInSource(s, a, "base:orig"); ok {
		t.Fatal("artist identity survived clear")
	}
}

func TestIdentityCrossPlatformPlaylistSharesVerifiedSong(t *testing.T) {
	c, s, a := releaseFixture(t)
	a.Year = 0
	m, ok, err := c.matchTrackInSource(s, a, a.Key())
	if err != nil || !ok || m.TrackID != "old0" {
		t.Fatal(m, err)
	}
	if err = s.SetSetting("offline", "1"); err != nil {
		t.Fatal(err)
	}
	c = &Content{Data: &Data{Dir: c.Data.Dir}, Plugin: c.Plugin}
	b := *a
	b.Source = s.ID()
	b.ID = "new0"
	b.Album.ID = "new"
	d := &model.PlaylistDetail{Tracks: []*model.Track{&b}}
	has := c.PlaylistMatcher(s.ID(), a)
	if has(d) {
		t.Error("wrong edition disabled the playlist")
	}
	b.ID, b.Album.ID, b.Title = "old0", "old", "A localized title"
	if !has(d) {
		t.Error("trusted native id was ignored")
	}
	if tr, err := c.catalogSong(s, "list", a); err != nil || tr == nil || tr.ID != "old0" || tr.Source != s.ID() {
		t.Fatalf("native id not reused: %+v %v", tr, err)
	}
	if err := c.Data.Clear(); err != nil {
		t.Fatal(err)
	}
	if has(d) || c.PlaylistMatcher(s.ID(), a)(d) {
		t.Error("cleared identity still used for membership")
	}
}

func TestIdentityCatalogReusesOnlyWritableProvider(t *testing.T) {
	s := startStatsTestPlugin(t, "multisource", `
 export function search(){throw Error("offline")}
 `)
	c := matchingContent(t, s)
	a := matchingTarget("Rain")
	b := *a
	b.ID = "qq:123"
	b.Source = s.ID()
	meta := candidateMeta(rankTrackCandidates(a, []*model.Track{&b}, 1)[0])
	c.Data.Put(c.identityKey(s.ID(), a), identityPolicy, matchBox{Candidates: []MatchMeta{meta}})
	if tr, err := c.catalogSong(s, "qq:tracks", a); err != nil || tr == nil || tr.ID != b.ID {
		t.Errorf("verified match not reused: %+v %v", tr, err)
	}
	if tr, _ := c.catalogSong(s, "netease:tracks", a); tr != nil {
		t.Errorf("provider leakage: %+v", tr)
	}
	meta.Evidence.ArtistRatio = .8
	c.Data.Put(c.identityKey(s.ID(), a), identityPolicy, matchBox{Candidates: []MatchMeta{meta}})
	if tr, _ := c.catalogSong(s, "qq:tracks", a); tr != nil {
		t.Errorf("used listening-only evidence for write: %+v", tr)
	}
}

func TestIdentitySearchStatisticsPersistWithoutResidentMaps(t *testing.T) {
	s := startStatsTestPlugin(t, "dest", `
 export function search(){return {tracks:Array.from({length:70},(_,i)=>({id:String(i),name:"Rain",artists:[{name:"Nova"}],duration:180000}))}}
 `)
	c := matchingContent(t, s)
	a := matchingTarget("Rain")
	if _, ok, err := c.matchTrackInSource(s, a, a.Key()); err != nil || !ok {
		t.Fatal(err)
	}
	dir := c.Data.Dir
	c = &Content{Data: &Data{Dir: dir}, Plugin: c.Plugin}
	space := c.matchSpace("dest", "base", "")
	if got := c.frequency(space)("rain"); got != 1 {
		t.Fatalf("token frequency after restart = %v", got)
	}
	if c.Data.memBytes != 0 {
		t.Error("search stats held in memory")
	}
	if err := c.Data.Clear(); err != nil {
		t.Fatal(err)
	}
	if got := c.frequency(space)("rain"); got != 0 {
		t.Fatalf("token frequency after clear = %v", got)
	}
}
