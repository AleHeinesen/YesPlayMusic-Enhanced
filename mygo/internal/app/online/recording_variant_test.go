package online

import (
	"fmt"
	"testing"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
)

func TestRecordingVariantConflict(t *testing.T) {
	for _, pair := range [][2]string{
		{"カッシーワ 英傑リーバルの詩", "カッシーワ 英傑リーバルの詩 (片段版)"},
		{"Moon River", "Moon River (Preview)"}, {"Moon River", "Moon River (试听版)"}, {"Moon River", "Moon River (Short Ver.)"},
		{"リトの村 (昼)", "リトの村 (夜)"}, {"英傑たちの詩 (第一段階)", "英傑たちの詩 (第二段階)"},
		{"メインテーマ", "メインテーマ コンサートバージョン"},
		{"争执的歌剧本", "争执的歌剧本 (EN Ver.)"},
		{"Rain (JP Ver.)", "Rain (KR Ver.)"},
		{"Rain (CN Ver.)", "Rain"},
		{"Rain", "Rain（ENG Version）"},
	} {
		for range 2 {
			a := &model.Track{Source: "kugou-lite", ID: "x", Title: pair[0], Duration: 44 * time.Second, Artists: []model.ArtistRef{{Name: "Artist Name"}}}
			b := *a
			b.Source = "multisource"
			b.ID = "qq:y"
			b.Title = pair[1]
			p := sourceRecallProvider{target: a}
			if rows := trackMatcher.RankCandidates(toMatchTrack(a), p.matchingRows([]*model.Track{&b}), 1); len(rows) > 0 && p.review(rows[0]).Score.Confident {
				t.Errorf("automatic %q -> %q", pair[0], pair[1])
			}
			if samePlaylistSong(a, &b) {
				t.Errorf("duplicate %q -> %q", pair[0], pair[1])
			}
			pair[0], pair[1] = pair[1], pair[0]
		}
	}
}

func TestEditionPairBoundaries(t *testing.T) {
	for _, change := range []string{"aligned", "later-date", "wrong-id", "wrong-hour", "wrong-name", "wrong-slot", "wrong-disc", "wrong-code", "unknown-year", "missing", "duplicate", "different-edit", "rating", "solo-credit", "isolated-inst", "unrelated", "insufficient", "changed-input", "duration", "truncated", "unconfirmed-truncation", "beyond-truncation", "both-precise", "rounded-up", "stage", "guest", "wrong-album", "wrong-provider", "sparse", "duplicate-same-file"} {
		t.Run(change, func(t *testing.T) {
			page := func(id string) *model.AlbumPage {
				name := "世界の音楽 SOUND SELECTION"
				a := &model.AlbumPage{Album: &model.Album{ID: id, Name: name, Source: id, Year: 2017, Released: "2017-03-03"}}
				for i := range 12 {
					r := &model.Track{Source: id, ID: fmt.Sprint(id, i), Title: fmt.Sprintf("草原の歌 %d (昼)", i), Album: model.AlbumRef{ID: id, Name: name}, Artists: []model.ArtistRef{{Name: "Nova"}, {Name: "Mira"}}, Duration: time.Duration(121+i) * time.Second, Number: i + 1}
					a.Tracks = append(a.Tracks, r)
				}
				return a
			}
			a, b := page("left"), page("right")
			x, y := a.Tracks[5], b.Tracks[5]
			input := *x
			switch change {
			case "later-date":
				b.Album.Released = "2017-03-12"
			case "wrong-id":
				input.ID = "changed"
			case "wrong-hour":
				y.Title = "草原の歌 5 (夜)"
			case "wrong-name":
				y.Title = "草原の歌 6 (昼)"
			case "wrong-slot":
				y.Number++
			case "wrong-disc":
				x.Disc = 1
				y.Disc = 2
			case "wrong-code":
				x.ISRC = "USAAA1700001"
				y.ISRC = "USAAA1700002"
			case "unknown-year":
				b.Album.Year = 0
			case "missing":
				b.Tracks[5] = nil
			case "duplicate":
				z := *y
				z.ID = "dupe"
				b.Tracks = append(b.Tracks, &z)
			case "duplicate-same-file":
				b.Tracks = append(b.Tracks, y)
			case "different-edit":
				y.Title += " (Preview)"
			case "rating":
				y.ContentRating = "explicit"
			case "solo-credit":
				y.Artists = []model.ArtistRef{{Name: "Other"}}
			case "isolated-inst":
				y.Title += " (Inst.)"
			case "unrelated":
				b.Album.Name = "世界の音楽 Original Soundtrack"
			case "insufficient":
				b.Tracks = b.Tracks[:6]
			case "changed-input":
				input.Artists = nil
			case "duration":
				y.Duration += 2 * time.Second
			case "truncated":
				x.Duration += 1021 * time.Millisecond
				input.Duration = x.Duration
			case "unconfirmed-truncation":
				x.Duration += 1021 * time.Millisecond
				input.Duration = x.Duration
				b.Tracks[4], b.Tracks[6] = nil, nil
			case "beyond-truncation":
				x.Duration += 1101 * time.Millisecond
				input.Duration = x.Duration
			case "both-precise":
				x.Duration += 1022 * time.Millisecond
				input.Duration = x.Duration
				y.Duration += time.Millisecond
			case "rounded-up":
				x.Duration -= 1021 * time.Millisecond
				input.Duration = x.Duration
			case "stage":
				y.Title += " (第二段階)"
			case "guest":
				y.Title += " (feat. Someone)"
			case "wrong-album":
				y.Album.ID = "alt"
			case "wrong-provider":
				y.Source = "alt"
			case "sparse":
				b.Tracks = b.Tracks[4:]
			}
			got, ok := editionPair(a, b, &input)
			want := change == "aligned" || change == "truncated" || change == "sparse" || change == "duplicate-same-file"
			if ok != want || ok && got != y {
				t.Fatalf("matched=%t want=%t", ok, want)
			}
			if change == "truncated" {
				if back, confirmed := editionPair(b, a, y); !confirmed || back != x {
					t.Fatal("missing reverse confirmation")
				}
			}
		})
	}
}

func TestLanguageVersionAliases(t *testing.T) {
	for _, p := range [][2]string{
		{"Rain (EN Ver.)", "Rain (English Version)"},
		{"Rain（JP ver）", "Rain (Japanese Ver.)"},
		{"Rain (KR Ver.)", "Rain (Korean Version)"},
		{"Rain (CN Ver.)", "Rain (Mandarin Ver.)"},
	} {
		a := &model.Track{ID: "a", Title: p[0], Artists: []model.ArtistRef{{Name: "Nova"}}, Duration: time.Minute}
		b := *a
		b.ID, b.Title = "b", p[1]
		if !closeRecording(a, &b) || !closeRecording(&b, a) {
			t.Errorf("same language treated as different: %v", p)
		}
	}
	for _, title := range []string{"EN", "Open Version", "雨 (EN)", "When Verses End"} {
		if toMatchTrack(&model.Track{Title: title}).Title != title {
			t.Errorf("ordinary title changed: %s", title)
		}
	}
}

func TestLanguageVersionPreservesCatalogQuery(t *testing.T) {
	s := startStatsTestPlugin(t, "dest", `
 export function search({query,kind}){
   if(kind!=="tracks"||!query.startsWith("Rain (EN Ver.)"))return {tracks:[]}
   return {tracks:[{id:"english",name:"Rain (English Version)",duration:180000,album:{name:"Lights"},artists:[{name:"Nova"}]}]}
 }
 `)
	c := matchingContent(t, s)
	a := matchingTarget("Rain (EN Ver.)")
	got, ok, err := c.matchTrackInSource(s, a, a.Key())
	if err != nil || !ok || got.Approximate || got.TrackID != "english" || got.Title != "Rain (English Version)" || a.Title != "Rain (EN Ver.)" {
		t.Fatalf("%+v %v", got, err)
	}
}
