package plugin

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
)

func TestImagesThePluginWroteBecomeFiles(t *testing.T) {
	file := filepath.Join(t.TempDir(), "Application Support", "封面 1.png")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	uri := model.FileURL(file)
	image, set := imageOf(obj{"imageUrl": uri, "images": obj{"small": uri, "large": "https://example.com/a%20b.jpg"}})
	for _, p := range []string{image, set.Small} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%q: %v", p, err)
		}
	}
	if set.Large != "https://example.com/a%20b.jpg" {
		t.Errorf("a web address changed: %q", set.Large)
	}
	if c := choices([]any{obj{"title": "x", "images": []any{uri, 3, ""}}}); len(c[0].Images) != 1 || c[0].Images[0] != file {
		t.Errorf("choices: %+v", c)
	}
}

func TestTrackFallbackParsing(t *testing.T) {
	s := &Source{man: &Manifest{Info: model.SourceInfo{ID: "kugou-lite"}}}
	tr := s.track(obj{
		"id":       "hash1|0|0|200",
		"name":     "Song",
		"fallback": obj{"source": "netease", "id": "186016"},
	})
	if tr.Fallback == nil || tr.Fallback.Source != "netease" || tr.Fallback.ID != "186016" {
		t.Fatalf("Fallback = %+v, want {netease 186016}", tr.Fallback)
	}
	for _, bad := range []obj{
		{"source": "local", "id": "1"},
		{"source": "kugou-lite", "id": "1"},
		{"source": "", "id": "1"},
		{"source": "netease", "id": ""},
	} {
		got := s.track(obj{"id": "x", "name": "Song", "fallback": bad})
		if got.Fallback != nil {
			t.Errorf("bad fallback %v produced %+v", bad, got.Fallback)
		}
	}
}

func TestCommentImagesParsing(t *testing.T) {
	s := &Source{man: &Manifest{Info: model.SourceInfo{ID: "netease"}}}
	c := s.comment(obj{
		"id":   "c1",
		"text": "",
		"images": []any{
			"https://example.com/1.jpg",
			"https://example.com/1.jpg",
			"",
			obj{"url": "https://example.com/2.png"},
		},
		"replyTo": obj{
			"id":     "c0",
			"user":   obj{"name": "Alice"},
			"text":   "",
			"images": []any{"https://example.com/quoted.gif"},
		},
		"replies": []any{
			obj{
				"id":     "r1",
				"text":   "nice",
				"images": []any{"https://example.com/reply.webp"},
			},
		},
	})
	if len(c.Images) != 2 || c.Images[0] != "https://example.com/1.jpg" || c.Images[1] != "https://example.com/2.png" {
		t.Fatalf("Images = %v, want 2 deduplicated URLs", c.Images)
	}
	if c.ReplyTo == nil || len(c.ReplyTo.Images) != 1 || c.ReplyTo.Images[0] != "https://example.com/quoted.gif" {
		t.Fatalf("ReplyTo.Images = %+v, want [quoted.gif]", c.ReplyTo)
	}
	if len(c.Replies) != 1 || len(c.Replies[0].Images) != 1 || c.Replies[0].Images[0] != "https://example.com/reply.webp" {
		t.Fatalf("Replies[0].Images = %+v, want [reply.webp]", c.Replies)
	}
}
