package online

import (
	"testing"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
)

func TestIncompleteMetadataSources(t *testing.T) {
	s := startStatsTestPlugin(t, "netease", `
export function search({kind}){
 if(kind==="albums") return {albums:[]}
 return {tracks:[
 {id:"1376159751",name:"【手风琴】Octopath Traveler - Primrose, the Dancer（翻自 西木康智）",artists:[{name:"风流先森"}],album:{id:"80189046",name:"【手风琴】八方旅人"},duration:184362},
 ...[["1439808848","87900938","Celestial Legends",228884],["411349433","34678226","Celestial Legends - Single",235546]].map(([id,album,name,duration])=>({id, name:"Lullaby of the Moon - Orchestral Diana Theme",artists:[{name:"David Vitas"}],album:{id:album,name,imageUrl:"https://example.invalid/"+album},duration})),
 ]}
}
export function qualities(){return [{id:"standard",available:true}]}
`)
	c := matchingContent(t, s)
	a := &model.Track{Source: "kugou-lite", ID: "a", Title: "【手风琴】Octopath Traveler - Primrose, the Dancer", Artists: []model.ArtistRef{{Name: "风流先森"}}, Album: model.AlbumRef{ID: "12", Name: "【手风琴】八方旅人"}, Duration: 184398 * time.Millisecond}
	b := &model.Track{Source: "kugou-lite", ID: "b", Title: "Lullaby of the Moon", Artists: []model.ArtistRef{{Name: "Elsie Lovelock"}, {Name: "David Vitas"}}, Duration: 235 * time.Second}
	for _, test := range []struct {
		song *model.Track
		id   string
	}{{a, "1376159751"}, {b, "411349433"}} {
		v, ok, err := c.findAlternative(s, test.song, test.song.Key(), "zh-CN")
		if err != nil || !ok || v.Approximate || v.TrackID != test.id || !hasPlayableQuality(v.Options) || v.Evidence.SafeForWrite() {
			t.Fatalf("source %s: %+v, %v", test.id, v, err)
		}
		if m, ok := c.PeekMatchMeta(s.ID(), test.song); !ok || m.TrackID != v.TrackID {
			t.Errorf("lost disk metadata: %+v", m)
		}
	}
	meta, ok := c.ResolveBestCover(b)
	if !ok || meta.AlbumID != "34678226" || meta.Album != "Celestial Legends - Single" {
		t.Fatalf("single cover: %+v", meta)
	}
	b.Cover = "https://singerimg.kugou.com/uploadpic/softhead/20260128/placeholder.jpg"
	b.Images.Large = b.Cover
	c.Data.Put(c.coverCacheKey(b.Key()), PolicyCover, meta)
	original := b.Cover
	if got := c.CoverOf(b); got != meta.Cover || c.DisplayAlbumName(b) != meta.Album || b.Album.ID != "" || b.Album.Name != "" || b.Cover != original || b.Images.Largest() != original {
		t.Errorf("stale avatar or foreign album ID: %+v", b)
	}
	b.Cover = "https://imge.kugou.com/stdmusic/original.jpg"
	if got := c.CoverOf(b); got != b.Cover || got == meta.Cover {
		t.Error("replaced a native cover")
	}
}

func TestCoverMetadataRespectsAlbumOwner(t *testing.T) {
	meta := CoverMeta{Source: "netease", AlbumID: "123", Album: "Moon", Cover: "https://example.invalid/moon"}
	for _, v := range []struct{ origin, fallback, want string }{{"kugou-lite", "", ""}, {"kugou-lite", "netease", "123"}, {"netease", "kugou-lite", ""}, {"netease", "", "123"}} {
		tr := &model.Track{Source: v.origin}
		if v.fallback != "" {
			tr.Fallback = &model.TrackRef{Source: v.fallback, ID: "song"}
		}
		applyCoverToTrack(tr, meta)
		if tr.Album.ID != v.want {
			t.Errorf("%+v: %v", v, tr.Album)
		}
	}
}

func TestExtendedTitleRecallRepairsMissAndSurvivesRestart(t *testing.T) {
	src := startStatsTestPlugin(t, "netease", `
 let calls=0
 export function search({query}){
   const name="Lullaby of the Moon - Orchestral Diana Theme"
   if (++calls>2) throw Error("unexpected repeated search")
   const correct=query===name
   return {tracks:[
     {id:correct?"411349433":"1439808848", name, artists:[{name:"David Vitas"}],duration:correct?235546:228884,
       album:{id:correct?"34678226":"87900938",name:correct?"Celestial Legends - Single":"Celestial Legends",imageUrl:"https://example.invalid/"+(correct?"long":"short")}},
     {id:"similar",name:"Lullaby of the Moon",artists:[{name:"Other"}],duration:235575}
   ],more:true,nextOffset:50}
 }
 export function qualities(){return [{id:"standard",available:true}]}
 `)
	c := matchingContent(t, src)
	tr := &model.Track{Source: "kugou-lite", ID: "incomplete", Title: "Lullaby of the Moon", Artists: []model.ArtistRef{{Name: "Elsie Lovelock"}, {Name: "David Vitas"}}, Duration: 235 * time.Second, Cover: "https://singerimg.kugou.com/uploadpic/softhead/blank.jpg"}
	miss := CoverMeta{MissedAt: time.Now().Unix()}
	c.Data.Put(c.coverCacheKey(tr.Key()), PolicyCover, miss)
	c.storeCoverMem(tr.Key(), miss)
	for i := range 2 {
		if i == 1 {
			c = &Content{Data: &Data{Dir: c.Data.Dir}, Plugin: c.Plugin, Post: c.Post}
		}
		alt, ok, err := c.findAlternative(src, tr, tr.Key(), "zh-CN")
		if err != nil || !ok || alt.TrackID != "411349433" || alt.Approximate {
			t.Fatalf("lookup %d: %+v %v", i, alt, err)
		}
		if _, ok := c.PeekMatchMeta(src.ID(), tr); !ok {
			t.Fatal("missing disk identity")
		}
		if got := c.CoverOf(tr); got != "https://example.invalid/long" || c.DisplayAlbumName(tr) != "Celestial Legends - Single" || tr.Album.ID != "" {
			t.Fatalf("cover=%q album=%q", got, c.DisplayAlbumName(tr))
		}
	}
}

func TestKugouDisplayAlbumFromCache(t *testing.T) {
	meta := CoverMeta{Source: "netease", AlbumID: "34678226", Album: "Celestial Legends - Single", Cover: "https://example.invalid/foreign", DisplayOnly: true}
	for _, v := range []struct{ name, nativeID, nativeName, source, id, label string }{
		{"missing", "", "", meta.Source, meta.AlbumID, meta.Album},
		{"placeholder", "", "未知专辑", meta.Source, meta.AlbumID, meta.Album},
		{"sameName", "", meta.Album, meta.Source, meta.AlbumID, meta.Album},
		{"differentName", "", "Celestial Legends", "kugou-lite", "", "Celestial Legends"},
		{"native", "123", "Original", "kugou-lite", "123", "Original"},
		{"nativeId", "123", "", "kugou-lite", "123", ""},
	} {
		t.Run(v.name, func(t *testing.T) {
			tr := &model.Track{Source: "kugou-lite", ID: "song", Title: "Moon", Cover: "https://example.invalid/native", Album: model.AlbumRef{ID: v.nativeID, Name: v.nativeName}}
			c := &Content{Data: &Data{Dir: t.TempDir()}}
			c.Data.Put(c.coverCacheKey(tr.Key()), PolicyCover, meta)
			a := c.DisplayAlbum(tr)
			if a.Source != v.source || a.ID != v.id || a.Name != v.label {
				t.Errorf("album %+v", a)
			}
			if tr.Album.ID != v.nativeID || tr.Album.Name != v.nativeName || c.CoverOf(tr) != "https://example.invalid/native" {
				t.Fatalf("changed original %+v", tr)
			}
		})
	}
}

func TestKugouDisplayAlbumWithoutNewCover(t *testing.T) {
	s := startStatsTestPlugin(t, "netease", `
 let calls=0
 export function search(){
  if(++calls>1)throw Error("repeated lookup")
  return {tracks:[{id:"remote",name:"Orbit",artists:[{name:"Nova"}],album:{id:"r1",name:"The Record"},duration:183000}]}
 }`)
	c := matchingContent(t, s)
	posts := make(chan func(), 4)
	c.Post = func(f func()) { posts <- f }
	tr := &model.Track{Source: "kugou-lite", ID: "local", Title: "Orbit", Cover: "https://example.invalid/native", Artists: []model.ArtistRef{{Name: "Nova"}}, Duration: 183 * time.Second}
	for i := range 2 {
		if i > 0 {
			c = &Content{Data: &Data{Dir: c.Data.Dir}}
		}
		a := c.DisplayAlbum(tr)
		if i == 0 && a.Name == "" {
			select {
			case f := <-posts:
				f()
			case <-time.After(3 * time.Second):
				t.Fatal("no album update")
			}
			a = c.DisplayAlbum(tr)
		}
		if a.Source != "netease" || a.ID != "r1" || a.Name != "The Record" || tr.Cover != "https://example.invalid/native" || tr.Album.Name != "" {
			t.Fatalf("pass %d album=%+v, original=%+v", i, a, tr)
		}
	}
}

func TestKugouAlbumRecoversWhenCachedCoverHasNoAlbum(t *testing.T) {
	src := startStatsTestPlugin(t, "netease", `
 export function search(){return {tracks:[{id:"remote",name:"Orbit",artists:[{name:"Nova"}],album:{id:"r1",name:"The Record"},duration:183000}]}}
 `)
	c := matchingContent(t, src)
	posts := make(chan func(), 4)
	c.Post = func(f func()) { posts <- f }
	tr := &model.Track{Source: "kugou-lite", ID: "legacy", Title: "Orbit", Artists: []model.ArtistRef{{Name: "Nova"}}, Duration: 183 * time.Second}
	const cover = "https://example.invalid/old"
	c.Data.Put(c.coverCacheKey(tr.Key()), PolicyCover, CoverMeta{Source: "multisource", Cover: cover, Album: "未知专辑", DisplayOnly: true})
	if c.CoverOf(tr) != cover {
		t.Fatal("lost existing art")
	}
	c.DisplayAlbum(tr)
	select {
	case f := <-posts:
		f()
	case <-time.After(2 * time.Second):
		t.Fatal("cached image blocked album recovery")
	}
	c = &Content{Data: &Data{Dir: c.Data.Dir}}
	if a := c.DisplayAlbum(tr); a.Source != "netease" || a.ID != "r1" || a.Name != "The Record" || c.CoverOf(tr) != cover {
		t.Fatalf("lost album or cover: %+v", a)
	}
}
