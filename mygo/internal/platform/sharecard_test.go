package platform

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
)

func TestTrackShareURLAndText(t *testing.T) {
	ne := &model.Track{
		Source:  "netease",
		ID:      "186016",
		Title:   "晴天",
		Artists: []model.ArtistRef{{Name: "周杰伦"}},
		Album:   model.AlbumRef{Name: "叶惠美"},
	}
	if got := model.TrackShareURL(ne); got != "https://music.163.com/#/song?id=186016" {
		t.Fatalf("netease url = %q", got)
	}
	if txt := model.TrackShareText(ne); !strings.Contains(txt, "周杰伦") || !strings.Contains(txt, "晴天") || !strings.Contains(txt, "music.163.com") {
		t.Fatalf("netease text = %q", txt)
	}

	kg := &model.Track{
		Source:  "kugou-lite",
		ID:      "abcdef123456:240:9988:7766",
		Title:   "夜曲",
		Artists: []model.ArtistRef{{Name: "周杰伦"}},
	}
	if got := model.TrackShareURL(kg); got != "https://www.kugou.com/song/#hash=ABCDEF123456&album_id=9988" {
		t.Fatalf("kugou url = %q", got)
	}

	qq := &model.Track{
		Source:  "multisource",
		ID:      "qq:0039MnYb0qxYhV",
		Title:   "晴天",
		Artists: []model.ArtistRef{{Name: "周杰伦"}},
	}
	if got := model.TrackShareURL(qq); got != "https://y.qq.com/n/ryqq/songDetail/0039MnYb0qxYhV" {
		t.Fatalf("qq url = %q", got)
	}

	local := &model.Track{Source: model.SourceLocal, ID: "/a/b.flac", Title: "Demo", Artists: []model.ArtistRef{{Name: "Me"}}}
	if got := model.TrackShareURL(local); got != "" {
		t.Fatalf("local url = %q, want empty", got)
	}
}

func TestBuildShareCardPNG(t *testing.T) {
	// Synthesize a small cover PNG.
	src := image.NewRGBA(image.Rect(0, 0, 120, 120))
	for y := 0; y < 120; y++ {
		for x := 0; x < 120; x++ {
			src.SetRGBA(x, y, color.RGBA{R: 120, G: 80, B: 180, A: 255})
		}
	}
	var coverBuf bytes.Buffer
	if err := png.Encode(&coverBuf, src); err != nil {
		t.Fatal(err)
	}
	track := &model.Track{
		Source:  "netease",
		ID:      "186016",
		Title:   "晴天",
		Artists: []model.ArtistRef{{Name: "周杰伦"}},
		Album:   model.AlbumRef{Name: "叶惠美"},
	}
	out, err := BuildShareCardPNG(track, coverBuf.Bytes())
	if err != nil {
		t.Fatalf("BuildShareCardPNG: %v", err)
	}
	decoded, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("decode png: %v", err)
	}
	if decoded.Bounds().Dx() != 900 || decoded.Bounds().Dy() != 1240 {
		t.Fatalf("card size = %v, want 900x1240", decoded.Bounds())
	}
}
