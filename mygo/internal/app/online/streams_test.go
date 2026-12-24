package online

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/cache"
	"github.com/qier222/YesPlayMusic/mygo/internal/model"
)

func TestLocalKeepsTheDrive(t *testing.T) {
	for link, want := range map[string]string{
		"file:///C:/cache/a%20b.mp3": "C:/cache/a b.mp3",
		"file:///home/a.mp3":         "/home/a.mp3",
		"https://e.test/a.mp3?b=c":   "https://e.test/a.mp3?b=c",
	} {
		if got := filepath.ToSlash((&model.AudioStream{URL: link}).Path()); got != want {
			t.Errorf("%s plays from %s", link, got)
		}
	}
}

func TestReopenBypassesOldLinkAndLeavesNewTracksCacheAlone(t *testing.T) {
	s := &Streams{Audio: cache.NewAudio(t.TempDir()), playing: "new", stop: func() { t.Fatal("interrupted the new track's download") }}
	tr := &model.Track{Source: "demo", ID: "a"}
	calls := 0
	s.Stream = func(source, id, q string) (*model.AudioStream, error) {
		calls++
		return &model.AudioStream{URL: "https://media.test/renewed", Headers: map[string]string{"Referer": "example"}}, nil
	}
	s.preload(s.Key(tr), &model.AudioStream{URL: "https://media.test/old"})
	st, err := s.Reopen(tr)
	if err != nil || st.Path() != "https://media.test/renewed" || st.Headers["Referer"] != "example" || calls != 1 || s.playing != "new" {
		t.Fatal(st, err, calls, s.playing)
	}
}

func TestStreamExpiryCutsShortPreloadLifetime(t *testing.T) {
	now := time.Unix(2500000000, 0)
	deadline := now.Add(time.Second)
	s := &Streams{Audio: cache.NewAudio(t.TempDir()), Now: func() time.Time { return now }}
	tr := &model.Track{Source: "fixture", ID: "a"}
	st := &model.AudioStream{URL: "https://old.test/item", Type: "hls", ExpiresAt: deadline}
	s.preload(s.Key(tr), st)
	if got, ok := s.Ready(tr); !ok || got != st {
		t.Fatal("lost unexpired preload")
	}
	now = deadline
	if _, ok := s.Ready(tr); ok {
		t.Fatal("ready returned expired ticket")
	}
	calls := 0
	s.Stream = func(source, id, q string) (*model.AudioStream, error) {
		calls++
		return &model.AudioStream{URL: "https://new.test/item", Type: "hls", ExpiresAt: now.Add(time.Minute)}, nil
	}
	got, err := s.Resolve(tr)
	if err != nil || got.URL != "https://new.test/item" || calls != 1 {
		t.Fatal(got, err, calls)
	}
	s.Stream = func(source, id, q string) (*model.AudioStream, error) { calls++; return st, nil }
	if _, err = s.Reopen(tr); err == nil || calls != 2 {
		t.Fatal("accepted expired replacement or requested it again", err, calls)
	}
}

func TestStreamsCacheIsolatedByQuality(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		_, _ = w.Write([]byte("audio:" + r.URL.Path))
	}))
	defer srv.Close()

	quality := "high"
	var asked []string
	audio := cache.NewAudio(t.TempDir())
	s := &Streams{
		Audio:   audio,
		Quality: func(string) string { return quality },
		Stream: func(source, id, q string) (*model.AudioStream, error) {
			asked = append(asked, q)
			return &model.AudioStream{URL: srv.URL + "/" + id + "/" + q + ".mp3", Type: "mp3", Quality: q}, nil
		},
	}
	tr := &model.Track{Source: "demo", ID: "t1"}
	if got := s.Key(tr); got != "demo@guest/high/t1" {
		t.Fatalf("Key = %q, want demo@guest/high/t1", got)
	}

	waitCached := func(key string) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for !audio.Has(key) {
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for cache key %q", key)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}

	stHigh, err := s.Resolve(tr)
	if err != nil || stHigh.Quality != "high" {
		t.Fatalf("resolve high: %+v, %v", stHigh, err)
	}
	waitCached(s.Key(tr))

	quality = "lossless"
	if got := s.Key(tr); got != "demo@guest/lossless/t1" {
		t.Fatalf("Key lossless = %q", got)
	}
	stLossless, err := s.Resolve(tr)
	if err != nil || stLossless.Quality != "lossless" {
		t.Fatalf("resolve lossless: %+v, %v", stLossless, err)
	}
	waitCached(s.Key(tr))

	// Switching back to high must hit the high cache without calling Stream again.
	quality = "high"
	stAgain, err := s.Resolve(tr)
	if err != nil || stAgain.Quality != "high" {
		t.Fatalf("resolve high again: %+v, %v", stAgain, err)
	}
	if len(asked) != 2 || asked[0] != "high" || asked[1] != "lossless" {
		t.Fatalf("asked = %v, want [high lossless]", asked)
	}

	// Explicit ResolveQuality resolves and caches under the requested quality key.
	stHires, err := s.ResolveQuality(tr, "hires")
	if err != nil || stHires.Quality != "hires" {
		t.Fatalf("ResolveQuality hires: %+v, %v", stHires, err)
	}
	waitCached(s.KeyFor(tr, "hires"))
}
