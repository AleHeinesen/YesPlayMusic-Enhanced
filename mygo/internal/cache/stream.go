package cache

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
)

// forwardRangeThreshold is how far ahead of the sequential download a Range
// seek can be before serving it via a direct upstream Range pass-through
// instead of waiting for the sequential download to catch up.
const forwardRangeThreshold = 2 << 20

type streamProxy struct {
	baseURL string
	srv     *http.Server

	mu      sync.Mutex
	streams map[string]*liveStream
}

type liveStream struct {
	audio     *Audio
	proxy     *streamProxy
	token     string
	key       string
	sourceURL string
	headers   map[string]string
	client    *http.Client

	mu          sync.Mutex
	cond        *sync.Cond
	filePath    string // starts as tmpPath, updated to finalPath once committed
	tmpPath     string
	finalPath   string
	metaPath    string
	metaName    string
	streamMeta  model.AudioStream
	gen         uint64
	contentType string
	total       int64
	written     int64
	ready       bool
	done        bool
	err         error
	committed   bool
	commitPend  bool // Windows fallback when rename must wait for readers to exit
	readers     int
	retired     bool
}

func (a *Audio) startProxy() *streamProxy {
	a.proxyOnce.Do(func() {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return
		}
		p := &streamProxy{
			baseURL: "http://" + ln.Addr().String(),
			streams: map[string]*liveStream{},
		}
		p.srv = &http.Server{
			Handler:           http.HandlerFunc(p.serveHTTP),
			ReadHeaderTimeout: 10 * time.Second,
		}
		a.proxy = p
		go func() { _ = p.srv.Serve(ln) }()
	})
	return a.proxy
}

func randomToken() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// OpenStream starts (or attaches to) a single upstream download for key and
// returns a loopback stream URL that serves libmpv progressively from the
// growing cache file. This avoids opening two competing connections to the
// same signed CDN URL (which throttles high-bitrate FLAC/Hi-Res streams) and
// commits the downloaded file directly into the audio cache when complete.
//
// When the stream is already cached on disk, OpenStream returns the local file
// stream immediately. Returns ok=false if the stream is not cacheable or the
// loopback proxy cannot start.
func (a *Audio) OpenStream(parent context.Context, key string, s *model.AudioStream, onDone func()) (*model.AudioStream, bool) {
	if !Cacheable(s) {
		return nil, false
	}
	if cached, ok := a.Get(key); ok {
		cached.Headers = nil
		cached.ExpiresAt = time.Time{}
		if onDone != nil {
			onDone()
		}
		return cached, true
	}
	proxy := a.startProxy()
	if proxy == nil {
		return nil, false
	}

	ext := extension(s)
	a.mu.Lock()
	if a.inflight == nil {
		a.inflight = map[string]*download{}
	}
	if d, ok := a.inflight[key]; ok && d.live != nil {
		ls := d.live
		a.mu.Unlock()
		if onDone != nil {
			go func() {
				<-d.done
				onDone()
			}()
		}
		return proxiedStream(proxy.baseURL, ls.token, ext, s), true
	}
	if _, ok := a.inflight[key]; ok {
		// A non-proxy CacheWith download is already running for this key.
		a.mu.Unlock()
		return nil, false
	}

	ctx, cancel := context.WithCancel(parent)
	mp := a.metaPath(key)
	name := hashed(key) + "." + ext
	finalPath := filepath.Join(filepath.Dir(mp), name)
	tmpPath := finalPath + ".tmp"
	token := randomToken()

	ls := &liveStream{
		audio:      a,
		proxy:      proxy,
		token:      token,
		key:        key,
		sourceURL:  s.URL,
		headers:    maps.Clone(s.Headers),
		client:     a.client(),
		filePath:   tmpPath,
		tmpPath:    tmpPath,
		finalPath:  finalPath,
		metaPath:   mp,
		metaName:   name,
		streamMeta: *s,
		gen:        a.gen,
		total:      -1,
	}
	ls.cond = sync.NewCond(&ls.mu)

	d := &download{done: make(chan struct{}), cancel: cancel, live: ls}
	a.inflight[key] = d
	limit := a.MaxBytes
	a.mu.Unlock()

	proxy.mu.Lock()
	proxy.streams[token] = ls
	proxy.mu.Unlock()

	go func() {
		err := a.downloadLive(ctx, ls, limit)
		a.mu.Lock()
		if a.inflight[key] == d {
			delete(a.inflight, key)
		}
		a.mu.Unlock()
		cancel()
		d.err = err
		close(d.done)
		if err == nil {
			a.TrimSoon()
		}
		if onDone != nil {
			onDone()
		}
		// Keep the proxy token registered while ctx is alive (and until any
		// active HTTP reader finishes) so libmpv can still seek backwards even
		// after the download finishes, then retire cleanly once playback moves on.
		<-parent.Done()
		ls.retire(a)
	}()

	return proxiedStream(proxy.baseURL, token, ext, s), true
}

func proxiedStream(baseURL, token, ext string, s *model.AudioStream) *model.AudioStream {
	cp := *s
	cp.URL = baseURL + "/s/" + token + "." + ext
	cp.Headers = nil
	return &cp
}

func (a *Audio) downloadLive(ctx context.Context, ls *liveStream, limit int64) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	idle := a.IdleTimeout
	if idle <= 0 {
		idle = time.Minute
	}
	timer := time.AfterFunc(idle, cancel)
	defer timer.Stop()

	fail := func(err error) error {
		ls.mu.Lock()
		ls.done = true
		ls.err = err
		ls.cond.Broadcast()
		ls.mu.Unlock()
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ls.sourceURL, nil)
	if err != nil {
		return fail(err)
	}
	for k, v := range ls.headers {
		req.Header.Set(k, v)
	}
	resp, err := ls.client.Do(req)
	if err != nil {
		return fail(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fail(fmt.Errorf("audio cache: HTTP %d", resp.StatusCode))
	}
	ct := resp.Header.Get("Content-Type")
	if strings.HasPrefix(strings.ToLower(ct), "text/html") {
		return fail(errors.New("audio cache: got a web page"))
	}
	tooBig := errors.New("audio cache: larger than the cache")
	if limit > 0 && resp.ContentLength > limit {
		return fail(tooBig)
	}
	if err := os.MkdirAll(filepath.Dir(ls.metaPath), 0o755); err != nil {
		return fail(err)
	}
	f, err := os.Create(ls.tmpPath)
	if err != nil {
		return fail(err)
	}

	ls.mu.Lock()
	ls.contentType = ct
	ls.total = resp.ContentLength
	ls.ready = true
	ls.cond.Broadcast()
	ls.mu.Unlock()

	buf := make([]byte, 64<<10)
	var written int64
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			timer.Reset(idle)
			if limit > 0 && written+int64(n) > limit {
				_ = f.Close()
				return fail(tooBig)
			}
			if _, werr := f.Write(buf[:n]); werr != nil {
				_ = f.Close()
				return fail(werr)
			}
			written += int64(n)
			ls.mu.Lock()
			ls.written = written
			ls.cond.Broadcast()
			ls.mu.Unlock()
		}
		if rerr != nil {
			if errors.Is(rerr, io.EOF) {
				break
			}
			_ = f.Close()
			return fail(rerr)
		}
	}
	if cerr := f.Close(); cerr != nil {
		return fail(cerr)
	}
	if resp.ContentLength > 0 && written != resp.ContentLength {
		return fail(fmt.Errorf("audio cache: truncated download (%d of %d bytes)", written, resp.ContentLength))
	}

	// Commit into cache. On Windows, os.Rename can fail while an active reader
	// still holds tmpPath open; in that case defer commit until readers finish.
	commitErr := a.commitLive(ls)
	ls.mu.Lock()
	ls.done = true
	if commitErr != nil {
		if ls.readers > 0 {
			// Readers still hold tmpPath (e.g. Windows); keep serving tmpPath
			// and finish committing once readers exit.
			ls.commitPend = true
			commitErr = nil
		} else {
			ls.err = commitErr
		}
	}
	ls.cond.Broadcast()
	ls.mu.Unlock()
	return commitErr
}

func (a *Audio) commitLive(ls *liveStream) error {
	if err := os.Rename(ls.tmpPath, ls.finalPath); err != nil {
		return err
	}
	s := ls.streamMeta
	m := audioMeta{
		Version: audioVersion, Key: ls.key, File: ls.metaName, Saved: a.now(),
		Type: s.Type, Quality: s.Quality, BitRate: s.BitRate, Size: s.Size,
		Peak: s.Peak, Gain: s.Gain, AlbumPeak: s.AlbumPeak, AlbumGain: s.AlbumGain,
	}
	b, _ := json.Marshal(m)
	if err := os.WriteFile(ls.metaPath+".tmp", b, 0o644); err != nil {
		_ = os.Remove(ls.finalPath)
		return err
	}
	a.mu.Lock()
	genOK := a.gen == ls.gen
	if genOK {
		if err := os.Rename(ls.metaPath+".tmp", ls.metaPath); err != nil {
			a.mu.Unlock()
			_ = os.Remove(ls.metaPath + ".tmp")
			_ = os.Remove(ls.finalPath)
			return err
		}
	} else {
		_ = os.Remove(ls.metaPath + ".tmp")
		_ = os.Remove(ls.finalPath)
	}
	a.mu.Unlock()
	if !genOK {
		return errInvalidated
	}
	ls.mu.Lock()
	ls.filePath = ls.finalPath
	ls.committed = true
	ls.commitPend = false
	ls.mu.Unlock()
	return nil
}

func (ls *liveStream) retire(a *Audio) {
	ls.mu.Lock()
	ls.retired = true
	noReaders := ls.readers == 0
	pending := ls.commitPend
	committed := ls.committed
	ls.mu.Unlock()

	ls.proxy.mu.Lock()
	delete(ls.proxy.streams, ls.token)
	ls.proxy.mu.Unlock()

	if noReaders {
		ls.finishCleanup(a, pending, committed)
	}
}

func (ls *liveStream) finishCleanup(a *Audio, pending, committed bool) {
	if pending {
		if err := a.commitLive(ls); err == nil {
			a.TrimSoon()
			return
		}
	}
	if !committed {
		_ = os.Remove(ls.tmpPath)
	}
}

func (p *streamProxy) serveHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/s/")
	token, _, _ := strings.Cut(name, ".")
	p.mu.Lock()
	ls := p.streams[token]
	p.mu.Unlock()
	if ls == nil {
		http.NotFound(w, r)
		return
	}

	ls.mu.Lock()
	ls.readers++
	ls.mu.Unlock()
	defer func() {
		ls.mu.Lock()
		ls.readers--
		cleanup := ls.retired && ls.readers == 0
		pending := ls.commitPend
		committed := ls.committed
		ls.mu.Unlock()
		if cleanup {
			ls.finishCleanup(ls.audio, pending, committed)
		}
	}()

	stopWake := context.AfterFunc(r.Context(), func() {
		ls.mu.Lock()
		ls.cond.Broadcast()
		ls.mu.Unlock()
	})
	defer stopWake()

	ls.mu.Lock()
	for !ls.ready && !ls.done && r.Context().Err() == nil {
		ls.cond.Wait()
	}
	ready, total, ct, written, done := ls.ready, ls.total, ls.contentType, ls.written, ls.done
	ls.mu.Unlock()

	if r.Context().Err() != nil {
		return
	}
	if !ready {
		http.Error(w, "upstream stream unavailable", http.StatusBadGateway)
		return
	}

	// Parse optional single Range header.
	var start, end int64
	hasRange := false
	if hdr := r.Header.Get("Range"); hdr != "" && total > 0 {
		if s, e, ok := parseSingleRange(hdr, total); ok {
			start, end, hasRange = s, e, true
		} else {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", total))
			http.Error(w, "range not satisfiable", http.StatusRequestedRangeNotSatisfiable)
			return
		}
	} else if total > 0 {
		start, end = 0, total-1
	} else {
		start, end = 0, -1
	}

	// If the player seeks far past the already-downloaded prefix, serve that
	// Range directly from upstream so forward seeking stays instant.
	if hasRange && !done && start > written+forwardRangeThreshold {
		proxyRangeUpstream(w, r, ls)
		return
	}

	if ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	if total > 0 {
		w.Header().Set("Accept-Ranges", "bytes")
		if hasRange {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, total))
			w.Header().Set("Content-Length", strconv.FormatInt(end-start+1, 10))
			w.WriteHeader(http.StatusPartialContent)
		} else {
			w.Header().Set("Content-Length", strconv.FormatInt(total, 10))
			w.WriteHeader(http.StatusOK)
		}
	} else {
		w.WriteHeader(http.StatusOK)
	}
	if r.Method == http.MethodHead {
		return
	}

	var f *os.File
	var openedPath string
	defer func() {
		if f != nil {
			_ = f.Close()
		}
	}()

	buf := make([]byte, 64<<10)
	offset := start
	for {
		if end >= 0 && offset > end {
			return
		}
		ls.mu.Lock()
		for offset >= ls.written && !ls.done && r.Context().Err() == nil {
			ls.cond.Wait()
		}
		avail := ls.written
		isDone := ls.done
		path := ls.filePath
		ls.mu.Unlock()

		if r.Context().Err() != nil {
			return
		}
		if offset >= avail && isDone {
			return
		}
		if f == nil || openedPath != path {
			if f != nil {
				_ = f.Close()
				f = nil
			}
			nf, err := os.Open(path)
			if err != nil {
				// File may have been renamed between unlock and open; retry once with current path.
				ls.mu.Lock()
				path = ls.filePath
				ls.mu.Unlock()
				nf, err = os.Open(path)
				if err != nil {
					return
				}
			}
			f, openedPath = nf, path
		}

		want := avail - offset
		if end >= 0 && end-offset+1 < want {
			want = end - offset + 1
		}
		if want > int64(len(buf)) {
			want = int64(len(buf))
		}
		n, err := f.ReadAt(buf[:want], offset)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return
			}
			offset += int64(n)
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return
		}
	}
}

func proxyRangeUpstream(w http.ResponseWriter, r *http.Request, ls *liveStream) {
	req, err := http.NewRequestWithContext(r.Context(), r.Method, ls.sourceURL, nil)
	if err != nil {
		http.Error(w, "bad upstream url", http.StatusBadGateway)
		return
	}
	for k, v := range ls.headers {
		req.Header.Set(k, v)
	}
	if rng := r.Header.Get("Range"); rng != "" {
		req.Header.Set("Range", rng)
	}
	resp, err := ls.client.Do(req)
	if err != nil {
		http.Error(w, "upstream range failed", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	for _, h := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges"} {
		if v := resp.Header.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	if r.Method != http.MethodHead {
		_, _ = io.Copy(w, resp.Body)
	}
}

func parseSingleRange(hdr string, total int64) (start, end int64, ok bool) {
	rest, found := strings.CutPrefix(strings.TrimSpace(hdr), "bytes=")
	if !found || strings.Contains(rest, ",") {
		return 0, 0, false
	}
	lo, hi, found := strings.Cut(rest, "-")
	if !found {
		return 0, 0, false
	}
	lo, hi = strings.TrimSpace(lo), strings.TrimSpace(hi)
	if lo == "" {
		// Suffix range: bytes=-N
		n, err := strconv.ParseInt(hi, 10, 64)
		if err != nil || n <= 0 {
			return 0, 0, false
		}
		if n > total {
			n = total
		}
		return total - n, total - 1, true
	}
	s, err := strconv.ParseInt(lo, 10, 64)
	if err != nil || s < 0 || s >= total {
		return 0, 0, false
	}
	if hi == "" {
		return s, total - 1, true
	}
	e, err := strconv.ParseInt(hi, 10, 64)
	if err != nil || e < s {
		return 0, 0, false
	}
	if e >= total {
		e = total - 1
	}
	return s, e, true
}
