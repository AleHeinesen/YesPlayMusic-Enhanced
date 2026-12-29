package online

import (
	"strconv"
	"testing"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

func TestPlaylistAddChecksWhatChanged(t *testing.T) {
	s := startStatsTestPlugin(t, "target", `
 let writes = 0, reads = 0, lastWrite = "";
 const song = {id: "placeholder", name: "X", fallback: {source: "multisource", id:"qq:abc"}};
 export function playlist({id}) {
   if(id==="stats") return {id, name: String(writes)};
   if(id==="broken") throw new Error("unavailable");
   const exists = id === "present" || (id === "slow" && lastWrite === id && ++reads >= 2);
   return {id, tracks: exists ? [song] : []};
 }
 export function addToPlaylist({id}) { lastWrite = id; writes++; }
 `)
	backups := 0
	c := &Content{Plugin: func(string) *plugin.Source { return s }, Post: func(f func()) { f() },
		OnPlaylistChange: func(_, _, _, _, _ string, _ []*model.Track) { backups++ }}
	track := &model.Track{Source: "multisource", ID: "qq:abc", Title: "X"}
	for _, tt := range []struct {
		list           string
		success        bool
		writes, events int
	}{
		{"present", false, 0, 0},
		{"broken", false, 0, 0},
		{"ignored", false, 1, 0},
		{"slow", true, 2, 1},
	} {
		done := make(chan error, 1)
		c.AddTrackToSourcePlaylist("target", tt.list, track, func(err error) { done <- err })
		err := <-done
		stats, readErr := s.Playlist("stats")
		if readErr != nil {
			t.Fatal(readErr)
		}
		if tt.list == "ignored" && err != ErrPlaylistUnconfirmed {
			t.Errorf("no-op returned %v", err)
		}
		if (err == nil) != tt.success || stats.Name != strconv.Itoa(tt.writes) || backups != tt.events {
			t.Errorf("%s: err=%v, writes=%s, backups=%d", tt.list, err, stats.Name, backups)
		}
	}
}

func TestPlaylistAddNativeDuplicateDoesNotWrite(t *testing.T) {
	s := startStatsTestPlugin(t, "native", `
 let writes=0;
 export function playlist({id}) {return {id, name:String(writes),tracks:[{id:"t",name:"One"}]};}
 export function addToPlaylist(){writes++;}
 `)
	c := &Content{Plugin: func(string) *plugin.Source { return s }, Post: func(f func()) { f() }}
	done := make(chan error, 1)
	c.AddToPlaylist(&model.Track{Source: "native", ID: "t"}, "mine", func(err error) { done <- err })
	err := <-done
	d, readErr := s.Playlist("mine")
	if readErr != nil {
		t.Fatal(readErr)
	}
	if err != ErrPlaylistDuplicate || d.Name != "0" {
		t.Errorf("duplicate: err=%v writes=%s", err, d.Name)
	}
}

func TestPlaylistSongIdentity(t *testing.T) {
	song := &model.Track{Source: "multisource", ID: "qq:abc", Title: "One", Artists: []model.ArtistRef{{Name: "A"}}, Duration: 200 * time.Second}
	fb := &model.TrackRef{Source: song.Source, ID: song.ID}
	wrapped := &model.Track{Source: "kugou-lite", ID: "x", Fallback: fb}
	for _, tt := range []struct {
		what string
		a, b *model.Track
		want bool
	}{
		{"direct", song, &model.Track{Source: "qq", ID: "abc"}, true},
		{"fallback", song, wrapped, true},
		{"shared fallback", wrapped, &model.Track{Source: "other", ID: "other", Fallback: fb}, true},
		{"unmapped placeholder", song, &model.Track{Source: "kugou-lite", ID: externalMetaHash(song.Source, song.ID) + "|0|0|200", Title: "X"}, true},
		{"different compound id", &model.Track{Source: "kugou-lite", ID: "0123456789ABCDEF0123456789ABCDEF|1|2|100"}, &model.Track{Source: "kugou-lite", ID: "0123456789abcdef0123456789abcdef|9|3|101"}, true},
		{"same recording", song, &model.Track{Source: "ne", ID: "1", Title: "one", Artists: song.Artists, Duration: 199 * time.Second}, true},
		{"different singer", song, &model.Track{Source: "ne", ID: "1", Title: "One", Artists: []model.ArtistRef{{Name: "B"}}, Duration: song.Duration}, false},
		{"live", song, &model.Track{Source: "ne", ID: "1", Title: "One (Live)", Artists: song.Artists, Duration: song.Duration}, false},
		{"long version", song, &model.Track{Source: "ne", ID: "1", Title: "One", Artists: song.Artists, Duration: 240 * time.Second}, false},
		{"same id other source", song, &model.Track{Source: "other", ID: song.ID}, false},
	} {
		if samePlaylistSong(tt.a, tt.b) != tt.want || samePlaylistSong(tt.b, tt.a) != tt.want {
			t.Error(tt.what)
		}
	}
}

func TestPlaylistAddBackToOriginalAndRapidRepeat(t *testing.T) {
	s := startStatsTestPlugin(t, "multisource", `
 let writes = 0;
 export function playlist({id}) {return {id,name:String(writes),tracks:writes?[{id:"qq:abc",name:"Original"}]:[]};}
 export function addToPlaylist({trackIds}) {
  if(trackIds.join()!=="qq:abc")throw new Error("sent placeholder instead of original");
  writes++;
 }
 `)
	posts := make(chan func(), 2)
	c := &Content{Plugin: func(string) *plugin.Source { return s }, Post: func(f func()) { posts <- f }}
	cloud := &model.Track{Source: "kugou-lite", ID: "placeholder", Fallback: &model.TrackRef{Source: "multisource", ID: "qq:abc"}}
	original := &model.Track{Source: "multisource", ID: "qq:abc"}
	var first, second error
	c.AddTrackToSourcePlaylist(s.ID(), "qq:list", cloud, func(err error) { first = err })
	c.AddToPlaylist(original, "qq:list", func(err error) { second = err })
	for range 2 {
		(<-posts)()
	}
	d, err := s.Playlist("qq:list")
	if err != nil || d.Name != "1" || first != nil || second != ErrPlaylistPending {
		t.Fatalf("repeat writes: %v, %v, %v, %v", first, second, d, err)
	}
}

func TestPlaylistSongDoesNotDropVersionDuringNormalization(t *testing.T) {
	song := &model.Track{Source: "qq", ID: "abc", Title: "愛（钢琴版）", Artists: []model.ArtistRef{{Name: "A"}, {Name: "B"}}, Duration: 3 * time.Minute}
	target := &model.Track{Source: "other", ID: "def", Title: "爱(钢琴版)", Artists: []model.ArtistRef{{Name: "B"}, {Name: "A"}}, Duration: 3 * time.Minute}
	if !samePlaylistSong(song, target) {
		t.Error("width, script and credit order obscured the same recording")
	}
	target.Title = "爱(Live)"
	if samePlaylistSong(song, target) {
		t.Error("different versions collapsed")
	}
}

func TestPlaylistSingleSearchHitMayBeAnotherRelease(t *testing.T) {
	const fixture = `
 const artists=[{name:"Nova"}]
 function page(id){
  const album={id,name:"Winter",artists,released:id==="original"?"2019-04-28":"2020-06-30"}
  return {album,tracks:["Orbit","Rain","Snow","Sun","Cloud"].map((name,i)=>({id:id+i,name,album,artists,duration:180000}))}
 }
 export function album({id}){return page(id)}
 export function search({kind}){
  if(kind==="albums")return {albums:[page("other").album]}
  return {tracks:[{...page("other").tracks[0],album:{id:"other",name:"Winter"}}]}
 }`
	s := startStatsTestPlugin(t, "netease", fixture)
	src := startStatsTestPlugin(t, "base", fixture)
	c := &Content{Plugin: func(id string) *plugin.Source {
		if id == "base" {
			return src
		}
		return s
	}, Data: &Data{Dir: t.TempDir()}}
	page, err := src.Album("original")
	if err != nil {
		t.Fatal(err)
	}
	input := page.Tracks[0]
	input.Year = 0
	if got, err := c.catalogSong(s, "list", input); got != nil || err == nil {
		t.Errorf("substituted the only available edition: %v", got)
	}
	c.Data = &Data{Dir: t.TempDir()}
	_, _, _ = c.matchTrackInSource(s, input, input.Key())
	if got, err := c.catalogSong(s, "list", input); got != nil || err == nil {
		t.Errorf("listening cache substituted edition: %v", got)
	}
}

func TestPlaylistClickRechecksAfterExternalAdd(t *testing.T) {
	s := startStatsTestPlugin(t, "netease", `
 let writes=0
 export function playlist({id}){return {id,name:String(writes),tracks:host.setting("added")?[{id:"2020",name:"Orbit"}]:[]}}
 export function addToPlaylist(){writes++}
 `)
	c := matchingContent(t, s)
	track := &model.Track{Source: s.ID(), ID: "2020", Title: "Orbit"}
	d, err := s.Playlist("list")
	if err != nil || c.PlaylistCheck(s.ID(), track)(d) != nil {
		t.Fatal("empty list was disabled")
	}
	if err := s.SetSetting("added", "1"); err != nil {
		t.Fatal(err)
	}
	fresh, err := c.writePlaylistTrack(s.ID(), playlistTarget{c.Space(s.ID()), "list"}, track, false)
	if err != ErrPlaylistDuplicate || fresh == nil || fresh.Name != "0" || !containsPlaylistRef(fresh, track) {
		t.Fatal("lost concurrent edit", fresh, err)
	}
}

func TestPlaylistNativeIdentityOverridesSameISRC(t *testing.T) {
	a := matchingTarget("Orbit")
	a.ISRC = "USABC2200001"
	a.Source = "netease"
	a.Album.ID = "old"
	b := *a
	b.ID, b.Album.ID = "new", "new"
	if samePlaylistSong(a, &b) {
		t.Error("recording shared by two distinct native editions")
	}
	b.Source, b.ID, b.Album.ID = "multisource", "netease:"+a.ID, "netease:old"
	if !samePlaylistSong(a, &b) {
		t.Error("lost original ID through wrapper")
	}
}

func TestPlaylistRejectsWrongDestination(t *testing.T) {
	for _, stage := range []string{"before", "after", "partial", "missing"} {
		t.Run(stage, func(t *testing.T) {
			s := startStatsTestPlugin(t, "netease", `
 let writes=0
 export function playlist({id}){
 if(id==="stats")return {id,name:String(writes)};
 const stage="`+stage+`"
 if(stage==="partial")return {id,trackCount:42,tracks:[]}
 if(stage==="missing")return {id}
 return {id:stage==="before"||writes?"other":id,name:"Shared",tracks:writes?[{id:"2020",name:"Orbit"}]:[]}
 }
 export function addToPlaylist(){writes++}
 `)
			c := matchingContent(t, s)
			d, err := c.writePlaylistTrack(s.ID(), playlistTarget{c.Space(s.ID()), "target"}, &model.Track{Source: s.ID(), ID: "2020", Title: "Orbit"}, false)
			count, readErr := s.Playlist("stats")
			want := "0"
			if stage == "after" {
				want = "1"
			}
			if readErr != nil || err != ErrPlaylistUnconfirmed || d != nil || count.Name != want {
				t.Fatalf("err=%v detail=%v writes=%s want %s", err, d != nil, count.Name, want)
			}
		})
	}
}
