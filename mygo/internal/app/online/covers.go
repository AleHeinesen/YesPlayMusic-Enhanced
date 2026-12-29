package online

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"encoding/json"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/platform"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

const (
	coverProbeSide      = 1536
	coverProbeTimeout   = 4 * time.Second
	coverProbeMaxBytes  = 64 << 10
	coverMissTTL        = 6 * time.Hour
	coverMaxConcurrency = 8
)

// CoverMeta is the persistently cached cross-platform cover resolution result
// for a track that lacked its own cover art (e.g. a force-added cross-source
// placeholder track opened on another device).
type CoverMeta struct {
	Cover    string `json:"cover,omitempty"`
	Album    string `json:"album,omitempty"`
	AlbumID  string `json:"albumId,omitempty"`
	Source   string `json:"source,omitempty"`
	Width    int    `json:"width,omitempty"`
	Height   int    `json:"height,omitempty"`
	Bytes    int64  `json:"bytes,omitempty"`
	MissedAt int64  `json:"missedAt,omitempty"`
}

// CoverCandidate represents one platform's matched cover option before
// selecting the highest-resolution cover.
type CoverCandidate struct {
	Source      string
	Cover       string
	Album       string
	AlbumID     string
	Approximate bool
	Width       int
	Height      int
	Bytes       int64
	Probed      bool
}

func (c *Content) coverRevSignal() *ui.Signal[int] {
	c.coverRevOnce.Do(func() { c.coverRev = ui.NewSignal(0) })
	return c.coverRev
}

func (c *Content) coverWorkers() chan struct{} {
	c.coverSemOnce.Do(func() { c.coverSem = make(chan struct{}, coverMaxConcurrency) })
	return c.coverSem
}

func (c *Content) coverCacheKey(trackKey string) string {
	return "cover/v2/" + url.PathEscape(trackKey)
}

// DisplayAlbumName exposes a verified album label as soon as the cover
// lookup completes, without treating foreign metadata as a native link.
func (c *Content) DisplayAlbumName(t *model.Track) string {
	if c == nil || t.Album.Name != "" || t.HasCover() || !t.FromPlugin() {
		return t.Album.Name
	}
	c.coverRevSignal().Get()
	c.coverMu.RLock()
	defer c.coverMu.RUnlock()
	return c.coverMem[t.Key()].Album
}

// CoverOf returns the cover URL for t. When t already has a cover it returns
// t.Cover immediately with no overhead. When t is a plugin track missing a
// cover, CoverOf subscribes the caller to cover updates, resolves the
// highest-resolution matching cover across all other enabled source plugins in
// the background and caches it on disk. A source avatar remains visible
// until a verified cover replaces it on screen.
func (c *Content) CoverOf(t *model.Track) string {
	if t == nil {
		return ""
	}
	if t.HasCover() {
		return t.Cover
	}
	if c == nil || !t.FromPlugin() || strings.TrimSpace(t.Title) == "" || (c.Sources == nil && c.Data == nil) {
		return t.Cover
	}
	// Subscribe reactive callers to future background cover updates.
	c.coverRevSignal().Get()
	if t.HasCover() {
		return t.Cover
	}

	key := t.Key()
	c.coverMu.RLock()
	meta, cached := c.coverMem[key]
	c.coverMu.RUnlock()
	if cached {
		if meta.Cover != "" {
			applyCoverToTrack(t, meta)
			return meta.Cover
		}
		if meta.MissedAt > 0 && time.Since(time.Unix(meta.MissedAt, 0)) < coverMissTTL {
			return t.Cover
		}
	}
	// Synchronous fast-path: hydrate from persistent disk cache immediately so
	// previously resolved covers appear on frame 1 with zero flash/delay.
	if c.Data != nil {
		if raw, _, ok := c.Data.Peek(c.coverCacheKey(key), PolicyCover); ok {
			var disk CoverMeta
			if json.Unmarshal(raw, &disk) == nil {
				c.storeCoverMem(key, disk)
				if disk.Cover != "" {
					applyCoverToTrack(t, disk)
					return disk.Cover
				}
				if disk.MissedAt > 0 && time.Since(time.Unix(disk.MissedAt, 0)) < coverMissTTL {
					return t.Cover
				}
			}
		}
	}
	// The completion callback can run before requestCoverAsync returns.
	fallback := t.Cover
	c.requestCoverAsync(t, key)
	return fallback
}

// PrefetchMissingCovers synchronously hydrates disk-cached covers for all
// coverless tracks in a list (e.g. when opening a playlist) and eagerly kicks
// off background cross-platform cover resolution for the first batch of
// remaining coverless tracks so covers are ready even before scrolling.
func (c *Content) PrefetchMissingCovers(tracks []*model.Track) {
	if c == nil || (c.Sources == nil && c.Data == nil) {
		return
	}
	const eagerLimit = 24
	queued := 0
	for _, t := range tracks {
		if t == nil || t.HasCover() || !t.FromPlugin() || strings.TrimSpace(t.Title) == "" {
			continue
		}
		key := t.Key()
		c.coverMu.RLock()
		meta, cached := c.coverMem[key]
		c.coverMu.RUnlock()
		if cached {
			if meta.Cover != "" {
				applyCoverToTrack(t, meta)
			}
			continue
		}
		if c.Data != nil {
			if raw, _, ok := c.Data.Peek(c.coverCacheKey(key), PolicyCover); ok {
				var disk CoverMeta
				if json.Unmarshal(raw, &disk) == nil {
					c.storeCoverMem(key, disk)
					if disk.Cover != "" {
						applyCoverToTrack(t, disk)
						continue
					}
					if disk.MissedAt > 0 && time.Since(time.Unix(disk.MissedAt, 0)) < coverMissTTL {
						continue
					}
				}
			}
		}
		if queued < eagerLimit {
			c.requestCoverAsync(t, key)
			queued++
		}
	}
}

func applyCoverToTrack(t *model.Track, meta CoverMeta) {
	// A nonempty avatar is still source metadata. Keep it intact in the
	// queue and use the matched artwork only for display.
	if t == nil || meta.Cover == "" || t.Cover != "" && !t.HasCover() {
		return
	}
	t.Cover = meta.Cover
	if t.Album.Name == "" && meta.Album != "" {
		t.Album.Name = meta.Album
	}
	// Artwork can cross catalogs, but a page ID must belong to the track's
	// metadata owner (the original source for a playlist placeholder).
	if t.Album.ID == "" && meta.AlbumID != "" && meta.Source != "" && meta.Source == playlistOriginal(t).Source {
		t.Album.ID = meta.AlbumID
	}
}

func (c *Content) requestCoverAsync(t *model.Track, trackKey string) {
	c.coverMu.Lock()
	if c.coverInFlight == nil {
		c.coverInFlight = map[string]bool{}
	}
	if c.coverInFlight[trackKey] {
		c.coverMu.Unlock()
		return
	}
	c.coverInFlight[trackKey] = true
	c.coverMu.Unlock()

	// Copy the fields needed off the main thread so we never race with UI reads.
	snapshot := *t
	snapshot.Artists = slices.Clone(t.Artists)

	go func() {
		defer func() {
			c.coverMu.Lock()
			delete(c.coverInFlight, trackKey)
			c.coverMu.Unlock()
		}()

		// 1. Check persistent disk cache first without consuming a worker slot.
		cacheKey := c.coverCacheKey(trackKey)
		if c.Data != nil {
			if raw, _, ok := c.Data.Peek(cacheKey, PolicyCover); ok {
				var meta CoverMeta
				if json.Unmarshal(raw, &meta) == nil {
					if meta.Cover != "" {
						c.finishCover(t, trackKey, meta)
						return
					}
					if meta.MissedAt > 0 && time.Since(time.Unix(meta.MissedAt, 0)) < coverMissTTL {
						c.storeCoverMem(trackKey, meta)
						return
					}
				}
			}
		}

		// 2. Acquire a worker slot and resolve across all other enabled plugins.
		// If resolution takes longer than 250ms (e.g. a slow secondary platform
		// or slow image-header probe), show the first exact-match cover right
		// away and seamlessly upgrade if a higher-resolution cover wins.
		sem := c.coverWorkers()
		sem <- struct{}{}
		defer func() { <-sem }()

		var earlyMu sync.Mutex
		var earlyCover string
		var earlyTimer *time.Timer
		doneResolving := false
		meta, found := c.resolveBestCover(&snapshot, func(first CoverMeta) {
			if first.Cover == "" {
				return
			}
			earlyMu.Lock()
			if doneResolving || earlyTimer != nil {
				earlyMu.Unlock()
				return
			}
			earlyTimer = time.AfterFunc(250*time.Millisecond, func() {
				earlyMu.Lock()
				if doneResolving {
					earlyMu.Unlock()
					return
				}
				earlyCover = first.Cover
				earlyMu.Unlock()
				c.finishCover(t, trackKey, first)
			})
			earlyMu.Unlock()
		})
		earlyMu.Lock()
		doneResolving = true
		if earlyTimer != nil {
			earlyTimer.Stop()
		}
		shown := earlyCover
		earlyMu.Unlock()

		if !found {
			meta = CoverMeta{MissedAt: time.Now().Unix()}
		}
		if c.Data != nil {
			c.Data.Put(cacheKey, PolicyCover, meta)
		}
		if meta.Cover != "" {
			if meta.Cover != shown {
				c.finishCover(t, trackKey, meta)
			} else {
				c.storeCoverMem(trackKey, meta)
			}
		} else {
			c.storeCoverMem(trackKey, meta)
		}
	}()
}

func (c *Content) storeCoverMem(trackKey string, meta CoverMeta) {
	c.coverMu.Lock()
	if c.coverMem == nil {
		c.coverMem = map[string]CoverMeta{}
	}
	c.coverMem[trackKey] = meta
	c.coverMu.Unlock()
}

func (c *Content) finishCover(t *model.Track, trackKey string, meta CoverMeta) {
	c.storeCoverMem(trackKey, meta)
	if c.Post == nil {
		applyCoverToTrack(t, meta)
		return
	}
	rev := c.coverRevSignal()
	c.Post(func() {
		applyCoverToTrack(t, meta)
		rev.Set(rev.Peek() + 1)
	})
}

// ResolveBestCover searches all other enabled source plugins for a match to t,
// probes each matched platform's high-resolution cover when multiple platforms
// have cover art, and returns the highest-quality cover. Off the main thread.
func (c *Content) ResolveBestCover(t *model.Track) (CoverMeta, bool) {
	return c.resolveBestCover(t, nil)
}

func (c *Content) resolveBestCover(t *model.Track, onFirst func(CoverMeta)) (CoverMeta, bool) {
	if c == nil || t == nil || !t.FromPlugin() || strings.TrimSpace(t.Title) == "" || c.Sources == nil {
		return CoverMeta{}, false
	}
	var others []*plugin.Source
	for _, s := range c.Sources() {
		if s == nil || s.ID() == t.Source {
			continue
		}
		if s.Can(plugin.OpSearch) {
			others = append(others, s)
		}
	}
	if len(others) == 0 {
		return CoverMeta{}, false
	}
	slices.SortFunc(others, func(a, b *plugin.Source) int {
		return cmp.Compare(a.ID(), b.ID())
	})

	trackKey := t.Key()
	slots := make([]CoverCandidate, len(others))
	var wg sync.WaitGroup
	for i, s := range others {
		wg.Add(1)
		go func(idx int, src *plugin.Source) {
			defer wg.Done()
			cands, err := c.matchTrackCandidatesInSource(src, t, trackKey)
			if err != nil {
				return
			}
			for _, m := range cands {
				// Never infer an album or artwork from a review-only candidate.
				if m.Approximate || m.Evidence.Ambiguous {
					continue
				}
				if cover := strings.TrimSpace(m.Cover); cover != "" {
					slots[idx] = CoverCandidate{
						Source:  src.ID(),
						Cover:   cover,
						Album:   m.Album,
						AlbumID: m.AlbumID,
					}
					if onFirst != nil {
						onFirst(CoverMeta{
							Cover:   cover,
							Album:   m.Album,
							AlbumID: m.AlbumID,
							Source:  src.ID(),
						})
					}
					return
				}
			}
		}(i, s)
	}
	wg.Wait()

	var pool []CoverCandidate
	for _, slot := range slots {
		if slot.Cover != "" {
			pool = append(pool, slot)
		}
	}
	// Probe actual high-res image dimensions and byte size when multiple
	// platforms offer covers for the same track.
	if len(pool) > 1 {
		probe := c.CoverProbe
		if probe == nil {
			probe = defaultCoverProbe
		}
		var pwg sync.WaitGroup
		for i := range pool {
			pwg.Add(1)
			go func(idx int) {
				defer pwg.Done()
				w, h, n, ok := probe(pool[idx].Cover)
				pool[idx].Width = w
				pool[idx].Height = h
				pool[idx].Bytes = n
				pool[idx].Probed = ok
			}(i)
		}
		pwg.Wait()
	}

	best, ok := SelectBestCover(pool)
	if !ok {
		return CoverMeta{}, false
	}
	return CoverMeta{
		Cover:   best.Cover,
		Album:   best.Album,
		AlbumID: best.AlbumID,
		Source:  best.Source,
		Width:   best.Width,
		Height:  best.Height,
		Bytes:   best.Bytes,
	}, true
}

// SelectBestCover chooses the highest-quality cover candidate among cands:
// exact matches always beat approximate matches; among comparable matches,
// reachable images with larger pixel area (width * height) win, breaking near
// ties (within 1% pixel area) by larger byte size (less compression).
func SelectBestCover(cands []CoverCandidate) (CoverCandidate, bool) {
	var valid []CoverCandidate
	for _, c := range cands {
		if strings.TrimSpace(c.Cover) != "" {
			valid = append(valid, c)
		}
	}
	if len(valid) == 0 {
		return CoverCandidate{}, false
	}
	var exact []CoverCandidate
	for _, c := range valid {
		if !c.Approximate {
			exact = append(exact, c)
		}
	}
	if len(exact) > 0 {
		valid = exact
	}

	best := valid[0]
	for _, cand := range valid[1:] {
		if coverCandidateBetter(cand, best) {
			best = cand
		}
	}
	return best, true
}

func coverCandidateBetter(a, b CoverCandidate) bool {
	if a.Probed != b.Probed {
		return a.Probed
	}
	if a.Probed && b.Probed {
		areaA := int64(a.Width) * int64(a.Height)
		areaB := int64(b.Width) * int64(b.Height)
		// Treat pixel areas within 1% as equivalent resolution and prefer the
		// less-compressed (larger byte size) cover file.
		hi, lo := max(areaA, areaB), min(areaA, areaB)
		if hi > 0 && (hi-lo)*100 > hi {
			return areaA > areaB
		}
		if a.Bytes != b.Bytes {
			return a.Bytes > b.Bytes
		}
		if areaA != areaB {
			return areaA > areaB
		}
	}
	return a.Source < b.Source
}

func defaultCoverProbe(rawURL string) (width, height int, totalBytes int64, ok bool) {
	highURL := model.ImageAt(rawURL, coverProbeSide)
	if w, h, n, hit := probeImageHeader(highURL); hit {
		return w, h, n, true
	}
	if highURL != rawURL {
		return probeImageHeader(rawURL)
	}
	return 0, 0, 0, false
}

func probeImageHeader(targetURL string) (width, height int, totalBytes int64, ok bool) {
	if !strings.HasPrefix(targetURL, "https://") && !strings.HasPrefix(targetURL, "http://") {
		return 0, 0, 0, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), coverProbeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return 0, 0, 0, false
	}
	req.Header.Set("Range", "bytes=0-"+strconv.Itoa(coverProbeMaxBytes-1))
	client := &http.Client{Transport: platform.SharedSmartTransport()}
	res, err := client.Do(req)
	if err != nil {
		return 0, 0, 0, false
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return 0, 0, 0, false
	}
	buf, _ := io.ReadAll(io.LimitReader(res.Body, coverProbeMaxBytes))
	if len(buf) < 12 {
		return 0, 0, 0, false
	}
	w, h, ok := decodeImageDimensions(buf)
	if !ok {
		return 0, 0, 0, false
	}
	total := parseContentRangeTotal(res.Header.Get("Content-Range"))
	if total <= 0 {
		if res.ContentLength > 0 {
			total = res.ContentLength
		} else {
			total = int64(len(buf))
		}
	}
	return w, h, total, true
}

func parseContentRangeTotal(hdr string) int64 {
	_, after, ok := strings.Cut(hdr, "/")
	if !ok {
		return 0
	}
	after = strings.TrimSpace(after)
	if after == "" || after == "*" {
		return 0
	}
	n, err := strconv.ParseInt(after, 10, 64)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

func decodeImageDimensions(buf []byte) (int, int, bool) {
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(buf)); err == nil && cfg.Width > 0 && cfg.Height > 0 {
		return cfg.Width, cfg.Height, true
	}
	return decodeWebPDimensions(buf)
}

// decodeWebPDimensions parses VP8, VP8L, and VP8X WebP RIFF headers without
// external dependencies.
func decodeWebPDimensions(buf []byte) (int, int, bool) {
	if len(buf) < 30 || string(buf[0:4]) != "RIFF" || string(buf[8:12]) != "WEBP" {
		return 0, 0, false
	}
	chunk := string(buf[12:16])
	switch chunk {
	case "VP8 ":
		// Lossy keyframe: 3-byte frame tag + 3-byte start code 0x9d 0x01 0x2a + LE16 w/h.
		if len(buf) < 30 || buf[23] != 0x9d || buf[24] != 0x01 || buf[25] != 0x2a {
			return 0, 0, false
		}
		w := int(binary.LittleEndian.Uint16(buf[26:28]) & 0x3fff)
		h := int(binary.LittleEndian.Uint16(buf[28:30]) & 0x3fff)
		return w, h, w > 0 && h > 0
	case "VP8L":
		// Lossless: signature byte 0x2f at offset 20, followed by 14-bit (w-1) and 14-bit (h-1).
		if len(buf) < 25 || buf[20] != 0x2f {
			return 0, 0, false
		}
		bits := binary.LittleEndian.Uint32(buf[21:25])
		w := int(bits&0x3fff) + 1
		h := int((bits>>14)&0x3fff) + 1
		return w, h, w > 0 && h > 0
	case "VP8X":
		// Extended: 24-bit (w-1) at 24..26 and 24-bit (h-1) at 27..29.
		if len(buf) < 30 {
			return 0, 0, false
		}
		w := int(uint32(buf[24])|uint32(buf[25])<<8|uint32(buf[26])<<16) + 1
		h := int(uint32(buf[27])|uint32(buf[28])<<8|uint32(buf[29])<<16) + 1
		return w, h, w > 0 && h > 0
	}
	return 0, 0, false
}
