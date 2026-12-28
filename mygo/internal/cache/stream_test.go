package cache

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
)

func TestOpenStreamSingleConnectionProgressiveAndCached(t *testing.T) {
	payload := bytes.Repeat([]byte("FLACDATA"), 32*1024) // 256 KiB
	half := len(payload) / 2
	releaseSecondHalf := make(chan struct{})
	var upstreamHits atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits.Add(1)
		if r.Header.Get("Referer") != "https://music.example/" {
			http.Error(w, "missing referer", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "audio/flac")
		w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload[:half])
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		select {
		case <-releaseSecondHalf:
		case <-r.Context().Done():
			return
		}
		_, _ = w.Write(payload[half:])
	}))
	defer srv.Close()

	a := NewAudio(t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	doneCh := make(chan struct{})
	st := &model.AudioStream{
		URL:     srv.URL + "/song.flac",
		Type:    "flac",
		Quality: "hires",
		BitRate: 2800000, SampleRate: 96000, BitDepth: 24,
		Headers: map[string]string{"Referer": "https://music.example/"},
	}
	proxied, ok := a.OpenStream(ctx, "src@u1/hires/t1", st, func() { close(doneCh) })
	if !ok {
		t.Fatal("OpenStream returned ok=false")
	}
	if proxied.URL == st.URL || len(proxied.Headers) != 0 {
		t.Fatalf("proxied = %+v", proxied)
	}

	// Stream concurrently from loopback while upstream is paused at 50%.
	resp, err := http.Get(proxied.URL)
	if err != nil {
		t.Fatalf("GET proxied: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.ContentLength != int64(len(payload)) {
		t.Fatalf("status=%d len=%d want 200/%d", resp.StatusCode, resp.ContentLength, len(payload))
	}
	gotFirst := make([]byte, half)
	if _, err := io.ReadFull(resp.Body, gotFirst); err != nil {
		t.Fatalf("read first half: %v", err)
	}
	if !bytes.Equal(gotFirst, payload[:half]) {
		t.Fatal("first half mismatch")
	}

	// Release second half and confirm full stream + cache commit with ONLY 1 upstream request!
	close(releaseSecondHalf)
	gotRest, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read second half: %v", err)
	}
	if !bytes.Equal(gotRest, payload[half:]) {
		t.Fatal("second half mismatch")
	}
	<-doneCh

	if hits := upstreamHits.Load(); hits != 1 {
		t.Fatalf("upstreamHits = %d, want 1", hits)
	}
	cached, ok := a.Get("src@u1/hires/t1")
	if !ok {
		t.Fatal("expected stream committed to audio cache")
	}
	if cached.SampleRate != st.SampleRate || cached.BitDepth != st.BitDepth {
		t.Errorf("cached resolution = %d Hz, %d bits", cached.SampleRate, cached.BitDepth)
	}
	diskBytes, err := os.ReadFile(cached.Path())
	if err != nil || !bytes.Equal(diskBytes, payload) {
		t.Fatalf("cached file mismatch: err=%v len=%d", err, len(diskBytes))
	}

	// Seeking backwards on the proxy URL after commit must still succeed with zero upstream hits.
	req, _ := http.NewRequest(http.MethodGet, proxied.URL, nil)
	req.Header.Set("Range", "bytes=1024-2047")
	rResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("range GET: %v", err)
	}
	defer rResp.Body.Close()
	rb, _ := io.ReadAll(rResp.Body)
	if rResp.StatusCode != http.StatusPartialContent || !bytes.Equal(rb, payload[1024:2048]) {
		t.Fatalf("range status=%d len=%d", rResp.StatusCode, len(rb))
	}
	if hits := upstreamHits.Load(); hits != 1 {
		t.Fatalf("upstreamHits after cached range = %d, want 1", hits)
	}
}

func TestOpenStreamForwardRangePassThroughAndCancelCleanup(t *testing.T) {
	total := forwardRangeThreshold + (512 << 10) // > 2 MiB so tail seek triggers pass-through
	payload := make([]byte, total)
	for i := range payload {
		payload[i] = byte(i % 251)
	}
	hold := make(chan struct{})
	defer close(hold)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rng := r.Header.Get("Range"); rng != "" {
			http.ServeContent(w, r, "big.flac", time.Time{}, bytes.NewReader(payload))
			return
		}
		w.Header().Set("Content-Type", "audio/flac")
		w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload[:4096])
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		select {
		case <-hold:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	a := NewAudio(dir)
	ctx, cancel := context.WithCancel(context.Background())
	doneCh := make(chan struct{})
	proxied, ok := a.OpenStream(ctx, "src@u1/hires/big", &model.AudioStream{
		URL: srv.URL + "/big.flac", Type: "flac", Quality: "hires",
	}, func() { close(doneCh) })
	if !ok {
		t.Fatal("OpenStream failed")
	}

	// Forward range seek near the end must complete immediately via upstream pass-through.
	tailStart := total - 1024
	req, _ := http.NewRequest(http.MethodGet, proxied.URL, nil)
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", tailStart, total-1))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("forward range GET: %v", err)
	}
	got, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent || !bytes.Equal(got, payload[tailStart:]) {
		t.Fatalf("forward range status=%d len=%d", resp.StatusCode, len(got))
	}

	// Canceling context stops download cleanly and leaves no cached entry or stray .tmp file.
	cancel()
	<-doneCh
	if a.Has("src@u1/hires/big") {
		t.Fatal("canceled stream must not be committed to cache")
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		tmps, _ := filepath.Glob(filepath.Join(a.Dir, "*", "*.tmp"))
		if len(tmps) == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("stray temp files remained: %v", tmps)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestOpenStreamMultiRangeParallelAndCached(t *testing.T) {
	total := 1 << 20 // 1 MiB across 4 x 256 KiB chunks
	payload := make([]byte, total)
	for i := range payload {
		payload[i] = byte((i*31 + 17) % 251)
	}

	copy(payload, flacPrefix())
	var rangeHits atomic.Int32
	var inFlight atomic.Int32
	var maxInFlight atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cur := inFlight.Add(1)
		for {
			prev := maxInFlight.Load()
			if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
				break
			}
		}
		defer inFlight.Add(-1)

		if r.Header.Get("Range") != "" {
			rangeHits.Add(1)
			time.Sleep(25 * time.Millisecond)
			http.ServeContent(w, r, "hires.flac", time.Time{}, bytes.NewReader(payload))
			return
		}
		w.Header().Set("Content-Type", "audio/flac")
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
		w.WriteHeader(http.StatusOK)
		time.Sleep(25 * time.Millisecond)
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	a := NewAudio(t.TempDir())
	a.multiRangeMinBytes = 256 << 10
	a.multiRangeChunkBytes = 256 << 10
	a.multiRangeWorkers = 4
	var observed AudioFacts
	a.Observed = func(_ string, facts AudioFacts) { observed = facts }

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	doneCh := make(chan struct{})
	st := &model.AudioStream{URL: srv.URL + "/hires.flac", Type: "flac", Quality: "hires", BitRate: 2800000}
	proxied, ok := a.OpenStream(ctx, "src@u1/hires/multi", st, func() { close(doneCh) })
	if !ok {
		t.Fatal("OpenStream returned ok=false")
	}

	resp, err := http.Get(proxied.URL)
	if err != nil {
		t.Fatalf("GET proxied: %v", err)
	}
	got, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatalf("read proxied body: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("proxied payload mismatch: got %d bytes, want %d", len(got), len(payload))
	}
	<-doneCh

	if observed.Size != int64(total) || observed.BitDepth != 24 || observed.SampleRate != 48000 {
		t.Fatalf("multi-range measurements: %+v", observed)
	}
	if hits := rangeHits.Load(); hits < 3 {
		t.Fatalf("rangeHits = %d, want >= 3", hits)
	}
	if maxC := maxInFlight.Load(); maxC < 2 {
		t.Fatalf("maxInFlight = %d, want >= 2 concurrent connections", maxC)
	}
	cached, ok := a.Get("src@u1/hires/multi")
	if !ok {
		t.Fatal("expected multi-range stream committed to audio cache")
	}
	diskBytes, err := os.ReadFile(cached.Path())
	if err != nil || !bytes.Equal(diskBytes, payload) {
		t.Fatalf("cached file mismatch: err=%v len=%d", err, len(diskBytes))
	}
}

func TestOpenStreamMultiRangeSlowAndStalledChunkRecovery(t *testing.T) {
	total := 512 << 10 // 512 KiB across 4 x 128 KiB chunks
	payload := make([]byte, total)
	for i := range payload {
		payload[i] = byte((i*13 + 7) % 241)
	}

	var chunk0Stalled atomic.Bool
	var chunk2Slowed atomic.Bool
	var chunk0Retries atomic.Int32
	var chunk2Retries atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rng := r.Header.Get("Range")
		if rng == "" {
			// Initial GET (chunk 0): send 16 KiB and then stall until canceled!
			chunk0Stalled.Store(true)
			w.Header().Set("Content-Type", "audio/flac")
			w.Header().Set("Accept-Ranges", "bytes")
			w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(payload[:16<<10])
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			<-r.Context().Done()
			return
		}
		start, end, ok := parseSingleRange(rng, int64(len(payload)))
		if !ok {
			http.Error(w, "bad range", http.StatusRequestedRangeNotSatisfiable)
			return
		}
		if start < 128<<10 {
			chunk0Retries.Add(1)
		}
		// Chunk 2 (256 KiB .. 384 KiB - 1): throttle first attempt severely, succeed on retry.
		if start == 256<<10 && chunk2Slowed.CompareAndSwap(false, true) {
			w.Header().Set("Content-Type", "audio/flac")
			w.Header().Set("Accept-Ranges", "bytes")
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(payload)))
			w.Header().Set("Content-Length", strconv.FormatInt(end-start+1, 10))
			w.WriteHeader(http.StatusPartialContent)
			// Trickle 1 KiB every 40ms (~25 KiB/s, well below 512 KiB/s floor).
			for pos := start; pos <= end; pos += 1024 {
				hi := min(pos+1024, end+1)
				if _, err := w.Write(payload[pos:hi]); err != nil {
					return
				}
				if f, ok := w.(http.Flusher); ok {
					f.Flush()
				}
				select {
				case <-time.After(40 * time.Millisecond):
				case <-r.Context().Done():
					return
				}
			}
			return
		}
		if start >= 256<<10 && start < 384<<10 {
			chunk2Retries.Add(1)
		}
		http.ServeContent(w, r, "hires.flac", time.Time{}, bytes.NewReader(payload))
	}))
	defer srv.Close()

	a := NewAudio(t.TempDir())
	a.multiRangeMinBytes = 256 << 10
	a.multiRangeChunkBytes = 128 << 10
	a.multiRangeWorkers = 4
	a.chunkStallTimeout = 150 * time.Millisecond
	a.chunkSlowAfter = 120 * time.Millisecond
	a.chunkMinBytesPerSec = 512 << 10

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	doneCh := make(chan struct{})
	st := &model.AudioStream{URL: srv.URL + "/hires.flac", Type: "flac", Quality: "hires"}
	proxied, ok := a.OpenStream(ctx, "src@u1/hires/recover", st, func() { close(doneCh) })
	if !ok {
		t.Fatal("OpenStream returned ok=false")
	}

	resp, err := http.Get(proxied.URL)
	if err != nil {
		t.Fatalf("GET proxied: %v", err)
	}
	got, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatalf("read proxied body: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("recovered payload mismatch: got %d bytes, want %d", len(got), len(payload))
	}
	<-doneCh

	if !chunk0Stalled.Load() || chunk0Retries.Load() < 1 {
		t.Fatalf("expected stalled chunk 0 to recover via range retry (stalled=%v retries=%d)", chunk0Stalled.Load(), chunk0Retries.Load())
	}
	if !chunk2Slowed.Load() || chunk2Retries.Load() < 1 {
		t.Fatalf("expected throttled chunk 2 to recover via fresh retry (slowed=%v retries=%d)", chunk2Slowed.Load(), chunk2Retries.Load())
	}
	cached, ok := a.Get("src@u1/hires/recover")
	if !ok {
		t.Fatal("expected recovered stream committed to audio cache")
	}
	diskBytes, err := os.ReadFile(cached.Path())
	if err != nil || !bytes.Equal(diskBytes, payload) {
		t.Fatalf("cached file mismatch after recovery: err=%v len=%d", err, len(diskBytes))
	}
}
