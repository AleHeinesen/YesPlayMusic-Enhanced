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
