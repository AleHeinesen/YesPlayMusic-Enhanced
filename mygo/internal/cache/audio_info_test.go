package cache

import (
	"bytes"
	"context"
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
)

func flacPrefix() []byte {
	h := make([]byte, 2048)
	copy(h, "fLaC\x00\x00\x00\x22")
	binary.BigEndian.PutUint64(h[18:], uint64(48000)<<44|1<<41|23<<36|11710800)
	return h
}

func TestInspectAudioSizeAndResolution(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Range"), "bytes=0-") || r.Header.Get("Referer") != "test" {
			t.Error("missing range or stream headers")
		}
		switch r.URL.Path {
		case "/partial":
			w.Header().Set("Content-Range", "bytes 0-2047/51905883")
		case "/bad":
			w.Header().Set("Content-Range", "bytes 0-2047/20")
		case "/garbage":
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Write(make([]byte, 2048))
			return
		case "/page":
			w.Header().Set("Content-Type", "text/html")
		case "/ignore":
			w.Write(flacPrefix())
			return
		}
		w.WriteHeader(http.StatusPartialContent)
		w.Write(flacPrefix())
	}))
	defer srv.Close()
	a := NewAudio(t.TempDir())
	for path, want := range map[string]int64{"/partial": 51905883, "/missing": 0, "/bad": 0, "/page": 0, "/garbage": 0, "/ignore": 2048} {
		st := &model.AudioStream{URL: srv.URL + path, Type: "flac", Size: 9999999, Headers: map[string]string{"Referer": "test"}}
		got := a.Inspect(context.Background(), st)
		if got.Size != want || st.Size != 9999999 {
			t.Errorf("%s facts=%+v, want size %d", path, got, want)
		}
		if path == "/partial" && (got.SampleRate != 48000 || got.BitDepth != 24 || got.BitRate != 1702000) {
			t.Errorf("incorrect FLAC header: %+v", got)
		}
	}
}

func TestMeasuredAudioFromLiveAndOldCache(t *testing.T) {
	for _, chunked := range []bool{false, true} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "audio/flac")
			if chunked {
				w.(http.Flusher).Flush()
			}
			w.Write(flacPrefix())
		}))
		a := NewAudio(t.TempDir())
		observed := make(chan AudioFacts, 4)
		a.Observed = func(key string, facts AudioFacts) {
			if key == "live" {
				observed <- facts
			}
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		st := &model.AudioStream{URL: srv.URL, Type: "flac", Size: 67890000, SampleRate: 44100, BitDepth: 16}
		if _, ok := a.OpenStream(ctx, "live", st, func() { close(done) }); !ok {
			t.Fatal("no proxy")
		}
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Fatal("no commit")
		}
		cancel()
		if err := a.Cache("old", st); err != nil {
			t.Fatal(err)
		}
		srv.Close()
		close(observed)
		var last AudioFacts
		for fact := range observed {
			last = fact
		}
		if last.Size != 2048 || last.SampleRate != 48000 || last.BitDepth != 24 {
			t.Fatalf("live: %+v", last)
		}
		for _, key := range []string{"old", "live"} {
			got, ok := a.Peek(key)
			if !ok || !got.SizeVerified || got.Size != 2048 || got.BitDepth != 24 || got.SampleRate != 48000 {
				t.Fatalf("%s: %+v", key, got)
			}
		}
		if st.Size != 67890000 || st.SampleRate != 44100 {
			t.Fatal("mutated input")
		}
	}
}

func TestNonFLACPrefixDoesNotInventResolution(t *testing.T) {
	got := audioFacts(bytes.NewReader(make([]byte, 64)), 51905883)
	if got.SampleRate != 0 || got.BitDepth != 0 || got.BitRate != 0 {
		t.Fatal(got)
	}
}

func TestMP3HeaderProvidesSampleRateWithoutBitDepth(t *testing.T) {
	for _, tc := range []struct {
		second, third byte
		want          int
	}{
		{0xfb, 0x90, 44100}, {0xfb, 0x94, 48000}, {0xf3, 0x90, 22050},
		{0xe3, 0x90, 11025}, {0xeb, 0x90, 0}, {0xfb, 0x9c, 0},
	} {
		h := make([]byte, 200)
		copy(h, "ID3")
		h[9] = 90
		copy(h[100:], []byte{0xff, tc.second, tc.third, 0})
		facts := audioFacts(bytes.NewReader(h), 4000000)
		if facts.SampleRate != tc.want || facts.BitDepth != 0 {
			t.Errorf("%02x %02x: %+v, want %d Hz", tc.second, tc.third, facts, tc.want)
		}
	}
}
