package online

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

func TestSelectBestCoverPrefersExactAndHighestResolutionThenBytes(t *testing.T) {
	// 1. Exact match beats higher-resolution approximate match.
	best, ok := SelectBestCover([]CoverCandidate{
		{Source: "netease", Cover: "https://ne/1000.jpg", Width: 1000, Height: 1000, Bytes: 200_000, Probed: true, Approximate: false},
		{Source: "multisource", Cover: "https://qq/1500.jpg", Width: 1500, Height: 1500, Bytes: 600_000, Probed: true, Approximate: true},
	})
	if !ok || best.Source != "netease" {
		t.Fatalf("exact vs approximate = (%+v, %v), want netease", best, ok)
	}

	// 2. Higher pixel area wins across platforms.
	best, ok = SelectBestCover([]CoverCandidate{
		{Source: "netease", Cover: "https://ne/1000.jpg", Width: 1000, Height: 1000, Bytes: 500_000, Probed: true},
		{Source: "multisource", Cover: "https://qq/1500.jpg", Width: 1500, Height: 1500, Bytes: 400_000, Probed: true},
	})
	if !ok || best.Source != "multisource" {
		t.Fatalf("resolution comparison = (%+v, %v), want multisource (1500x1500)", best, ok)
	}

	// 3. Equal resolution: larger byte size (less compression) wins.
	best, ok = SelectBestCover([]CoverCandidate{
		{Source: "multisource", Cover: "https://qq/1500-small.jpg", Width: 1500, Height: 1500, Bytes: 210_000, Probed: true},
		{Source: "netease", Cover: "https://ne/1500-sharp.jpg", Width: 1500, Height: 1500, Bytes: 680_000, Probed: true},
	})
	if !ok || best.Source != "netease" {
		t.Fatalf("byte-size tiebreak = (%+v, %v), want netease (680KB)", best, ok)
	}

	// 4. Probed reachable cover beats failed probe.
	best, ok = SelectBestCover([]CoverCandidate{
		{Source: "a", Cover: "https://dead/cover.jpg", Probed: false},
		{Source: "b", Cover: "https://live/cover.jpg", Width: 500, Height: 500, Bytes: 90_000, Probed: true},
	})
	if !ok || best.Source != "b" {
		t.Fatalf("probed vs unprobed = (%+v, %v), want b", best, ok)
	}
}

func TestProbeImageHeaderDecodesPNGAndWebPWithRange(t *testing.T) {
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, image.NewRGBA(image.Rect(0, 0, 1200, 1200))); err != nil {
		t.Fatal(err)
	}
	pngBytes := pngBuf.Bytes()

	// Build a minimal VP8X WebP header for 1500x1500.
	webpBuf := make([]byte, 30)
	copy(webpBuf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(webpBuf[4:8], 22)
	copy(webpBuf[8:12], "WEBP")
	copy(webpBuf[12:16], "VP8X")
	binary.LittleEndian.PutUint32(webpBuf[16:20], 10)
	wMinus1 := uint32(1500 - 1)
	hMinus1 := uint32(1500 - 1)
	webpBuf[24], webpBuf[25], webpBuf[26] = byte(wMinus1), byte(wMinus1>>8), byte(wMinus1>>16)
	webpBuf[27], webpBuf[28], webpBuf[29] = byte(hMinus1), byte(hMinus1>>8), byte(hMinus1>>16)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/png":
			w.Header().Set("Content-Range", "bytes 0-"+strconv.Itoa(len(pngBytes)-1)+"/987654")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(pngBytes)
		case "/webp":
			w.Header().Set("Content-Length", "456789")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(webpBuf)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	w, h, n, ok := probeImageHeader(srv.URL + "/png")
	if !ok || w != 1200 || h != 1200 || n != 987654 {
		t.Fatalf("png probe = (%d,%d,%d,%v), want (1200,1200,987654,true)", w, h, n, ok)
	}
	w, h, n, ok = probeImageHeader(srv.URL + "/webp")
	if !ok || w != 1500 || h != 1500 || n != 456789 {
		t.Fatalf("webp probe = (%d,%d,%d,%v), want (1500,1500,456789,true)", w, h, n, ok)
	}
}

func coverTestPlugin(t *testing.T, id, name, js string) *plugin.Source {
	t.Helper()
	dir := filepath.Join(t.TempDir(), id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"id":"` + id + `","name":"` + name + `","version":"1.0.0","main":"index.js"}`
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.js"), []byte(js), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := plugin.StartSource(dir, plugin.SourceOptions{DataRoot: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func TestResolveBestCoverPicksHighestResAcrossPluginsAndCachesOnDisk(t *testing.T) {
	neSrc := coverTestPlugin(t, "netease", "网易云音乐", `
		export function search({ query }) {
			return {
				tracks: [{
					id: "186016",
					name: "晴天",
					artists: [{ name: "周杰伦" }],
					album: { id: "18905", name: "叶惠美", imageUrl: "https://p1.music.126.net/qingtian.jpg" },
					duration: 269000,
				}],
			};
		}
	`)
	qqSrc := coverTestPlugin(t, "multisource", "小林的音源扩展", `
		export function search({ query }) {
			return {
				tracks: [{
					id: "qq:001",
					name: "晴天",
					artists: [{ name: "周杰伦" }],
					album: { id: "qq-alb", name: "叶惠美", imageUrl: "https://y.gtimg.cn/music/photo_new/T002R500x500M000001.jpg" },
					duration: 269000,
				}],
			};
		}
	`)

	cacheDir := t.TempDir()
	var probedMu sync.Mutex
	probed := map[string]int{}
	c := &Content{
		Data:    &Data{Dir: cacheDir},
		Plugin:  func(id string) *plugin.Source { return nil },
		Sources: func() []*plugin.Source { return []*plugin.Source{neSrc, qqSrc} },
		Chosen:  func() string { return "kugou-lite" },
		Post:    func(fn func()) { fn() },
		CoverProbe: func(rawURL string) (int, int, int64, bool) {
			probedMu.Lock()
			probed[rawURL]++
			probedMu.Unlock()
			if rawURL == "https://y.gtimg.cn/music/photo_new/T002R500x500M000001.jpg" {
				return 1500, 1500, 520_000, true
			}
			return 1000, 1000, 310_000, true
		},
	}

	tr := &model.Track{
		Source:      "kugou-lite",
		ID:          "synthetic-hash|0|0|269",
		Title:       "晴天",
		Artists:     []model.ArtistRef{{Name: "周杰伦"}},
		Duration:    269 * time.Second,
		Unavailable: true,
	}

	meta, ok := c.ResolveBestCover(tr)
	if !ok {
		t.Fatal("ResolveBestCover returned ok=false")
	}
	if meta.Source != "multisource" || meta.Width != 1500 || meta.Height != 1500 {
		t.Fatalf("ResolveBestCover = %+v, want multisource 1500x1500", meta)
	}
	if len(probed) != 2 {
		t.Fatalf("expected both matched platform covers to be probed, probed=%v", probed)
	}

	// Verify CoverOf populates track and persists across a fresh Content restart.
	done := make(chan struct{}, 1)
	c2 := &Content{
		Data:    &Data{Dir: cacheDir},
		Plugin:  func(id string) *plugin.Source { return nil },
		Sources: func() []*plugin.Source { return []*plugin.Source{neSrc, qqSrc} },
		Chosen:  func() string { return "kugou-lite" },
		Post: func(fn func()) {
			fn()
			select {
			case done <- struct{}{}:
			default:
			}
		},
		CoverProbe: c.CoverProbe,
	}
	tr2 := &model.Track{
		Source:      "kugou-lite",
		ID:          "synthetic-hash|0|0|269",
		Title:       "晴天",
		Artists:     []model.ArtistRef{{Name: "周杰伦"}},
		Duration:    269 * time.Second,
		Unavailable: true,
	}
	_ = c2.CoverOf(tr2)
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for CoverOf resolution")
	}
	if tr2.Cover != "https://y.gtimg.cn/music/photo_new/T002R500x500M000001.jpg" || tr2.Album.Name != "叶惠美" {
		t.Fatalf("tr2 after CoverOf = cover:%q album:%q", tr2.Cover, tr2.Album.Name)
	}

	// Restart simulation: new Content with empty Sources must still serve from disk cache!
	done3 := make(chan struct{}, 1)
	c3 := &Content{
		Data:    &Data{Dir: cacheDir},
		Plugin:  func(id string) *plugin.Source { return nil },
		Sources: func() []*plugin.Source { return nil },
		Chosen:  func() string { return "kugou-lite" },
		Post: func(fn func()) {
			fn()
			select {
			case done3 <- struct{}{}:
			default:
			}
		},
	}
	tr3 := &model.Track{
		Source:   "kugou-lite",
		ID:       "synthetic-hash|0|0|269",
		Title:    "晴天",
		Artists:  []model.ArtistRef{{Name: "周杰伦"}},
		Duration: 269 * time.Second,
	}
	got3 := c3.CoverOf(tr3)
	if got3 == "" {
		select {
		case <-done3:
		case <-time.After(2 * time.Second):
			t.Fatal("timed out reading cover from disk cache")
		}
	}
	if tr3.Cover != "https://y.gtimg.cn/music/photo_new/T002R500x500M000001.jpg" {
		t.Fatalf("disk-cached cover = %q, want QQ 1500x1500 URL", tr3.Cover)
	}
}
