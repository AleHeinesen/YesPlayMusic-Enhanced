package online

import (
	"context"
	"testing"
	"time"

	trackmatch "github.com/AleHeinesen/music-track-match/reference/go"
	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

func releaseFixture(t *testing.T) (*Content, *plugin.Source, *model.Track) {
	t.Helper()
	s := startStatsTestPlugin(t, "dest", `
 const artists=[{name:"Nova",id:"n"}]
 function albumRow(id){
 return {id, name:id==="old"?"Winter":"Winter - Memories",artists,released:id==="old"?"2015-10-25":"2020-06-30",trackCount:9}
 }
 function song(id,name,j){
 return {id:id+j,name,artists,duration:180000+2000*j,album:albumRow(id),trackNo:j+1}
 }
 export function search({kind}){
 if(host.setting("offline"))throw Error("search offline")
 const ids=host.setting("missing")?["new"]:["new","old"]
 if(kind==="albums")return {albums:ids.map(albumRow)}
 return {tracks:[...ids.map(id=>({...song(id,"Rain",0),album:{id,name:albumRow(id).name}})),song("remaster","Rain (2024 Remaster)",0),{...song("other","Rain",0),artists:[{name:"Other"}],album:{id:"other",name:"Someone Else"}}]}
 }
 export function album({id}){
 if(host.setting("offline"))throw Error("album offline")
 if(id==="other"||id==="remaster")throw Error("unrelated album")
 const names=id==="old"?["Rain","Snow","Stars","Jupiter","Moonlight"]:["Rain","Snow","Planet","Comet","Mars"]
 return {album:albumRow(id),tracks:names.map((name,i)=>({...song(id,name,i),unavailable:i===2}))}
 }
 export function qualities({id}){return [{id:"high",available:!host.setting("blocked")||id!=="old0"}]}
 `)
	base := startStatsTestPlugin(t, "base", `
 export function album({id}){
 const artists=[{id:"b",name:"Nova"}]
 const album={id,name:"Winter - Memories",artists,trackCount:9,released:"2015-10-24"}
 return {album,tracks:["Rain","Snow","Stars","Jupiter","Moonlight","North","South","East","West"].map((name,i)=>({id:"orig"+i,name,artists,duration:180000+2000*i,trackNo:i+1,album}))}
 }`)
	c := &Content{Data: &Data{Dir: t.TempDir()}, Plugin: func(id string) *plugin.Source {
		if id == "dest" {
			return s
		}
		return base
	}}
	p, err := base.Album("release")
	if err != nil {
		t.Fatal(err)
	}
	return c, s, p.Tracks[0]
}

func TestReleaseIndependentEvidencePersistsAcrossSongs(t *testing.T) {
	c, s, a := releaseFixture(t)
	// Both versions have the same name, credits, position and duration for the target.
	// Hide the search year to make the older edition identifiable only by other tracks.
	a.Year = 0
	m, ok, err := c.matchTrackInSource(s, a, a.Key())
	if err != nil || !ok || m.TrackID != "old0" || m.Approximate {
		t.Errorf("picked wrong edition: %+v %v", m, err)
	}
	if err = s.SetSetting("offline", "1"); err != nil {
		t.Fatal(err)
	}
	c = &Content{Data: &Data{Dir: c.Data.Dir}, Plugin: c.Plugin}
	b := *a
	b.ID = "orig1"
	b.Number = 2
	b.Title = "Snow"
	b.Duration = 182 * time.Second
	m, ok, err = c.matchTrackInSource(s, &b, b.Key())
	if err != nil || !ok || m.TrackID != "old1" || m.Approximate {
		t.Errorf("failed offline sibling: %+v %v", m, err)
	}
	if c.Data.memBytes != 0 {
		t.Error("album evidence retained in memory")
	}
	if err := c.Data.Clear(); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := c.matchTrackInSource(s, &b, b.Key()); ok {
		t.Error("cached sibling survived clearing")
	}
}

func TestReleaseMissingEditionAndRejectedProbe(t *testing.T) {
	for _, mode := range []string{"missing", "blocked"} {
		t.Run(mode, func(t *testing.T) {
			c, s, a := releaseFixture(t)
			if err := s.SetSetting(mode, "1"); err != nil {
				t.Fatal(err)
			}
			alt, ok, err := c.verifiedMatch(context.Background(), s, a, a.Key(), "")
			if ok {
				t.Errorf("crossed edition: %+v %v", alt, err)
			}
			if m, ok := c.PeekMatchMeta(s.ID(), a); ok {
				t.Errorf("unsafe result cached: %+v", m)
			}
		})
	}
}

func TestReleasePlaylistAcrossEditions(t *testing.T) {
	a := matchingTarget("Rain")
	a.Year = 2015
	a.Album = model.AlbumRef{ID: "a", Name: "Winter"}
	b := *a
	b.ID = "second"
	b.Year = 2020
	b.Album = model.AlbumRef{ID: "b", Name: "Winter - Memories"}
	for _, src := range []string{"base", "dest"} {
		b.Source = src
		if samePlaylistSong(a, &b) || samePlaylistSong(&b, a) {
			t.Errorf("different editions collapsed on %s", src)
		}
	}
	b.Source = a.Source
	b.Year = 0
	a.Year = 0
	if samePlaylistSong(a, &b) {
		t.Error("unknown years must not collapse two native releases")
	}
	a.ISRC = "USABC2200001"
	b.ISRC = a.ISRC
	if !samePlaylistSong(a, &b) {
		t.Error("lost same recording in reissue")
	}
}

func TestReleaseWeakEvidenceCannotPromoteTargetItself(t *testing.T) {
	s := startStatsTestPlugin(t, "dest", `
 export function search(){return {tracks:["one","two"].map(id=>({id,name:"Rain",artists:[{name:"Nova"}],album:{id,name:"Winter"},duration:180000}))}}
 export function album({id}){return {album:{id,name:"Winter"},tracks:[{id,name:"Rain",artists:[{name:"Nova"}],album:{id,name:"Winter"},duration:180000}]}}
 `)
	c := matchingContent(t, s)
	a := matchingTarget("Rain")
	a.Album = model.AlbumRef{ID: "origin", Name: "Winter"}
	seen := false
	rows, _ := c.recall(context.Background(), s, a, "", trackmatch.RecallOptions{Verify: func(x trackmatch.Candidate) (bool, error) { seen = true; return true, nil }})
	if seen || len(rows) > 0 {
		t.Errorf("ambiguous candidate bypassed gates: %v", rows)
	}
}

func TestArtistParentheticalRecall(t *testing.T) {
	s := startStatsTestPlugin(t, "dest", `
 export function search({query}){if(query==="Nova")return {artists:[{id:"nova",name:"Nova"}]};return {artists:[]}}
 `)
	a, err := searchBestArtistMatch(s, &model.Artist{Name: "Nova (ノヴァ)"})
	if err != nil || a == nil || a.ID != "nova" {
		t.Errorf("missing primary alias: %v %v", a, err)
	}
}

func TestReleaseArtistAliasNeedsAnotherCredit(t *testing.T) {
	for _, support := range []bool{true, false} {
		s := startStatsTestPlugin(t, "dest", `
 const albumRow={id:"a",name:"Lights",released:"2020-04-09",artists:[{name:"Nova"}]}
 const guest={id:"g",name:"歌手甲"}
 function row(i,name,feat){return {id:"t"+i,name:feat?name+" (feat. 歌手甲)":name,artists:feat?[{name:"Nova"},guest]:[{name:"Nova"}],duration:180000+i*10000,album:albumRow,trackNo:i+1}}
 export function search({kind}){if(kind==="albums")return {albums:[albumRow]};return {tracks:[row(0,"Rain",true)]}}
 export function album(){return {album:albumRow,tracks:[row(0,"Rain",true),row(1,"Snow",true),row(2,"Hail"),row(3,"Winter"),row(4,"Sky")]}}
 `)
		c := matchingContent(t, s)
		a := matchingTarget("Rain (feat. 歌手甲)")
		a.Album.ID = "source"
		a.Artists = append(a.Artists, model.ArtistRef{ID: "guest", Name: "Vocalist"})
		a.Year = 2020
		a.Number = 1
		p := &model.AlbumPage{Album: &model.Album{ID: "source", Source: "base", Name: "Lights", Artist: "Nova", Year: 2020}}
		for i, title := range []string{a.Title, "Snow (feat. 歌手甲)", "Hail", "Winter", "Sky"} {
			v := *a
			v.Title = title
			v.Number = i + 1
			v.Duration += time.Duration(i) * 10 * time.Second
			v.ID = title
			if i > 1 || i == 1 && !support {
				v.Artists = v.Artists[:1]
			}
			p.Tracks = append(p.Tracks, &v)
		}
		c.Data.Put(c.key("base", "album/source"), PolicyAlbum, p)
		tr, err := c.catalogSong(s, "list", a)
		if support && (err != nil || tr == nil || tr.ID != "t0") {
			t.Errorf("independently supported alias missed: %v %v", tr, err)
		}
		if !support && tr != nil {
			t.Errorf("self-certified credit: %v", tr)
		}
	}
}

func TestReleaseAlbumLookupUsesIndependentTracks(t *testing.T) {
	c, s, _ := releaseFixture(t)
	p, err := c.Plugin("base").Album("release")
	if err != nil {
		t.Fatal(err)
	}
	p.Album.Tracks = p.Tracks
	m, ok, err := c.matchAlbumInSource(s, p.Album, "base:release")
	if err != nil || !ok || m.TrackID != "old" || m.Approximate {
		t.Fatalf("got %+v %v", m, err)
	}
}

func TestReleaseLaterSearchCannotReplaceVerifiedEdition(t *testing.T) {
	c, s, a := releaseFixture(t)
	a.Artists = []model.ArtistRef{{Name: "Soloist"}}
	a.AlbumArtist = "Nova"
	// The other release has the exact album name and would outscore the
	// correct release if the later album query could put it back in the pool.
	m, ok, err := c.matchTrackInSource(s, a, a.Key())
	if err != nil || !ok || m.TrackID != "old0" || !m.Approximate {
		t.Fatalf("wrong edition or unsupported artist equivalence: %+v %v", m, err)
	}
}

func TestReleaseSupportExcludesCurrentCreditsAndVersions(t *testing.T) {
	a := &model.AlbumPage{Album: &model.Album{ID: "base", Year: 2020, Artist: "First"}}
	b := &model.AlbumPage{Album: &model.Album{ID: "other", Year: 2020, Artist: "Second"}}
	for i, name := range []string{"Rain", "Snow", "Stars", "Cloud", "Moon"} {
		x := matchingTarget(name)
		x.ID = name
		y := *x
		if i >= 3 {
			y.Artists = []model.ArtistRef{{Name: "Other"}}
		}
		a.Tracks = append(a.Tracks, x)
		b.Tracks = append(b.Tracks, &y)
	}
	ev := compareRelease(a, b, "moon")
	if ev.page == nil || !ev.link.supports(a.Tracks[4]) {
		t.Fatal("missed independent credits")
	}
	if ev.link.supports(a.Tracks[0]) {
		t.Error("the song under test supplied its own third credit")
	}
	b.Tracks[0].Title += " (Live)"
	if closeRecording(a.Tracks[0], b.Tracks[0]) {
		t.Error("accepted live as studio evidence")
	}
	b.Tracks[0].Title = "Rain"
	for i, x := range a.Tracks {
		x.ISRC = "bad"
		b.Tracks[i].ISRC = "bad"
		b.Tracks[i].Artists = []model.ArtistRef{{Name: "Other"}}
	}
	if compareRelease(a, b, "moon").page != nil {
		t.Error("invalid codes counted as release evidence")
	}
}

func TestReleaseAlbumDoesNotCacheWrongYear(t *testing.T) {
	c, s, _ := releaseFixture(t)
	p, err := c.Plugin("base").Album("release")
	if err != nil {
		t.Fatal(err)
	}
	p.Album.Tracks = p.Tracks
	if err = s.SetSetting("missing", "1"); err != nil {
		t.Fatal(err)
	}
	m, ok, _ := c.matchAlbumInSource(s, p.Album, "base:release")
	if ok && !m.Approximate {
		t.Errorf("wrong year was trusted: %+v", m)
	}
	if err = s.SetSetting("missing", ""); err != nil {
		t.Fatal(err)
	}
	m, ok, err = c.matchAlbumInSource(s, p.Album, "base:release")
	if err != nil || !ok || m.TrackID != "old" || m.Approximate {
		t.Errorf("failed to recover: %+v %v", m, err)
	}
}

func TestReleaseAmbiguityKeepsManualChoice(t *testing.T) {
	s := startStatsTestPlugin(t, "dest", `
 export function search(){return {tracks:["one","two"].map(id=>({id,name:"Rain",artists:[{name:"Nova"}],album:{id,name:"Winter"},duration:180000}))}}
 export function qualities(){return [{id:"high",available:true}]}
 `)
	c := matchingContent(t, s)
	a := matchingTarget("Rain")
	a.Album = model.AlbumRef{ID: "origin", Name: "Winter"}
	m, ok, err := c.findAlternative(s, a, a.Key(), "")
	if err != nil || !ok || !m.Approximate {
		t.Fatalf("ambiguous manual choice lost: %+v %v", m, err)
	}
	if _, ok := c.PeekMatchMeta(s.ID(), a); ok {
		t.Error("ambiguous choice persisted")
	}
}

func TestReleaseHostBridgeDoesNotCertifyAmbiguousEditions(t *testing.T) {
	s := startStatsTestPlugin(t, "dest", `
 export function search({query}){
 const t={name:"Winter",artists:["Nova"],duration:180000,album:{id:"base",name:"Snow"},year:2015}
 const rows=["one","two"].map((id,i)=>({...t,id,album:{id,name:"Snow"},year:query==="years"?2015+i*5:0}))
 if(query==="code"){rows[1].isrc=t.isrc="USABC2200001";rows[0].isrc="USABC2200002"}
 return {tracks:host.matchTracks(t,rows).filter(x=>x.write||x.confident).map(x=>({id:x.id,name:"Winter"}))}
 }`)
	for q, want := range map[string]string{"unclear": "", "years": "one", "code": "two"} {
		res, err := s.Search(q, model.SearchTracks, 0)
		if err != nil || want == "" && len(res.Tracks) > 0 || want != "" && (len(res.Tracks) != 1 || res.Tracks[0].ID != want) {
			t.Errorf("bridge %s: %+v %v", q, res, err)
		}
	}
}

func TestReleasePlaylistColdMissingYear(t *testing.T) {
	c, s, a := releaseFixture(t)
	b := *a
	b.Source, b.ID, b.Album.ID, b.Year = s.ID(), "new0", "new", 0
	d := &model.PlaylistDetail{Tracks: []*model.Track{&b}}
	if c.PlaylistMatcher(s.ID(), a)(d) {
		t.Error("missing row year collapsed later release")
	}
	if err := s.SetSetting("offline", "yes"); err != nil {
		t.Fatal(err)
	}
	c = &Content{Data: &Data{Dir: c.Data.Dir}, Plugin: c.Plugin}
	if c.PlaylistMatcher(s.ID(), a)(d) {
		t.Error("cached year lost on restart")
	}
	b.Album.ID, b.ID = "old", "old0"
	if !c.PlaylistMatcher(s.ID(), a)(d) {
		t.Error("missed same edition")
	}
}

func TestReleaseUnknownOriginIDCannotPickBetweenIdenticalReleases(t *testing.T) {
	c, s, a := releaseFixture(t)
	a.Album.ID = ""
	a.Year = 0
	if m, ok, err := c.verifiedMatch(context.Background(), s, a, a.Key(), ""); ok {
		t.Fatalf("unresolved editions accepted: %+v %v", m, err)
	}
}

func TestReleaseRechecksUpdatedSourceAlbum(t *testing.T) {
	c, s, _ := releaseFixture(t)
	p, err := c.Plugin("base").Album("release")
	if err != nil {
		t.Fatal(err)
	}
	p.Album.Tracks = p.Tracks
	for i := range 2 {
		if i == 1 {
			p.Tracks[2].Title = "Localized"
		}
		m, ok, err := c.matchAlbumInSource(s, p.Album, "base:release")
		if err != nil || !ok || m.TrackID != "old" || m.Approximate {
			t.Errorf("lookup %d: %+v %v", i, m, err)
		}
	}
}

func TestReleaseRecallShorterAlbumTitleWhenFirstSearchOmitsEdition(t *testing.T) {
	c, _, a := releaseFixture(t)
	s := startStatsTestPlugin(t, "dest", `
 const artists=[{id:"band",name:"Nova"}]
 function albumRow(id){return {id,artists,name:id==="old"?"Winter":"Winter - Memories",released:id==="old"?"2015-10-24":"2020-06-29"}}
 function row(id,name,i){return {id:id+i,name,album:albumRow(id),duration:180000+2000*i,artists}}
 export function search({kind,query}){
 if(kind==="albums")return {albums:query==="Winter"?[albumRow("old")]:[]}
 return {tracks:[{...row("new","Rain",0),album:{id:"new",name:"Winter - Memories"}}]}
 }
 export function album({id}){
  return {album:albumRow(id),tracks:["Rain","Snow","Stars","Jupiter","Moonlight"].map((name,i)=>row(id,name,i))}
 }`)
	base := c.Plugin("base")
	c.Plugin = func(id string) *plugin.Source {
		if id == "base" {
			return base
		}
		return s
	}
	m, ok, err := c.matchTrackInSource(s, a, a.Key())
	if err != nil || !ok || m.TrackID != "old0" || m.Approximate {
		t.Errorf("missed localized release: %+v %v", m, err)
	}
	if err = c.Data.Clear(); err != nil {
		t.Fatal(err)
	}
	page, err := base.Album("release")
	if err != nil {
		t.Fatal(err)
	}
	page.Album.Tracks = page.Tracks
	al, ok, err := c.matchAlbumInSource(s, page.Album, "base:release")
	if err != nil || !ok || al.TrackID != "old" || al.Approximate {
		t.Errorf("missed album: %+v %v", al, err)
	}
}
