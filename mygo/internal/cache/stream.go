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
	"sync/atomic"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
)

// forwardRangeThreshold is how far ahead of the sequential download a Range
// seek can be before serving it via a direct upstream Range pass-through
// instead of waiting for the sequential download to catch up.
const forwardRangeThreshold = 2 << 20

const (
	defaultMultiRangeMinBytes   int64 = 4 << 20 // enable parallel range chunks for >= 4 MiB files
	defaultMultiRangeChunkBytes int64 = 2 << 20 // 2 MiB per chunk
	defaultMultiRangeWorkers          = 4       // total concurrent chunk workers
	defaultChunkStallTimeout          = 10 * time.Second
	defaultChunkSlowAfter             = 5 * time.Second
	defaultChunkMinBytesPerSec  int64 = 256 << 10 // 256 KiB/s floor before retrying on a fresh connection
	maxChunkAttempts                  = 4
)

func (a *Audio) rangeMinBytes() int64 {
	if a.multiRangeMinBytes > 0 {
		return a.multiRangeMinBytes
	}
	return defaultMultiRangeMinBytes
}

func (a *Audio) rangeChunkBytes() int64 {
	if a.multiRangeChunkBytes > 0 {
		return a.multiRangeChunkBytes
	}
	return defaultMultiRangeChunkBytes
}

func (a *Audio) rangeWorkers() int {
	if a.multiRangeWorkers > 0 {
		return a.multiRangeWorkers
	}
	return defaultMultiRangeWorkers
}

func (a *Audio) stallTimeout() time.Duration {
	if a.chunkStallTimeout > 0 {
		return a.chunkStallTimeout
	}
	return defaultChunkStallTimeout
}

func (a *Audio) slowAfter() time.Duration {
	if a.chunkSlowAfter > 0 {
		return a.chunkSlowAfter
	}
	return defaultChunkSlowAfter
}

func (a *Audio) minBytesPerSec() int64 {
	if a.chunkMinBytesPerSec > 0 {
		return a.chunkMinBytesPerSec
	}
	return defaultChunkMinBytesPerSec
}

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

	initCtx, initCancel := context.WithCancel(ctx)
	defer initCancel()

	req, err := http.NewRequestWithContext(initCtx, http.MethodGet, ls.sourceURL, nil)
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

	acceptsRanges := strings.EqualFold(strings.TrimSpace(resp.Header.Get("Accept-Ranges")), "bytes")
	var written int64
	if acceptsRanges && resp.ContentLength >= a.rangeMinBytes() && resp.ContentLength > a.rangeChunkBytes() {
		written, err = a.downloadLiveMultiRange(ctx, initCancel, ls, f, resp.Body, resp.ContentLength, timer, idle)
	} else {
		written, err = downloadLiveSingle(ls, f, resp.Body, limit, tooBig, timer, idle)
	}
	if err != nil {
		_ = f.Close()
		return fail(err)
	}
	// A large leading ID3 tag can put the first audio frame beyond the
	// initial read. Retry once with the completed file in that case.
	if resp.ContentLength <= 0 || written < 42 || ls.streamMeta.SampleRate == 0 {
		ls.observe(f, written)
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

func downloadLiveSingle(ls *liveStream, f *os.File, body io.Reader, limit int64, tooBig error, timer *time.Timer, idle time.Duration) (int64, error) {
	buf := make([]byte, 64<<10)
	var written int64
	for {
		n, rerr := body.Read(buf)
		if n > 0 {
			timer.Reset(idle)
			if limit > 0 && written+int64(n) > limit {
				return written, tooBig
			}
			if _, werr := f.Write(buf[:n]); werr != nil {
				return written, werr
			}
			if written < 42 && written+int64(n) >= 42 {
				ls.observe(f, ls.total)
			}
			written += int64(n)
			ls.mu.Lock()
			ls.written = written
			ls.cond.Broadcast()
			ls.mu.Unlock()
		}
		if rerr != nil {
			if errors.Is(rerr, io.EOF) {
				return written, nil
			}
			return written, rerr
		}
	}
}

var errChunkSlowOrStalled = errors.New("audio cache: chunk stalled or too slow")

func cloneClient(base *http.Client) (*http.Client, func()) {
	tr := base.Transport
	if tr == nil {
		tr = http.DefaultTransport
	}
	if ht, ok := tr.(*http.Transport); ok {
		cloned := ht.Clone()
		cp := *base
		cp.Transport = cloned
		return &cp, cloned.CloseIdleConnections
	}
	type cloner interface {
		Clone() http.RoundTripper
	}
	if c, ok := tr.(cloner); ok {
		cloned := c.Clone()
		cp := *base
		cp.Transport = cloned
		cleanup := func() {
			if ic, ok := cloned.(interface{ CloseIdleConnections() }); ok {
				ic.CloseIdleConnections()
			}
		}
		return &cp, cleanup
	}
	return base, func() {}
}

// downloadLiveMultiRange downloads a large Range-capable stream in parallel
// fixed-size chunks while streaming chunk 0 immediately from the already-open
// initial response. If any chunk stalls or falls below minBytesPerSec on a
// throttled CDN connection, that chunk is canceled and retried on a fresh
// TCP/TLS connection from its current byte offset.
func (a *Audio) downloadLiveMultiRange(
	parent context.Context,
	initCancel context.CancelFunc,
	ls *liveStream,
	f *os.File,
	initBody io.ReadCloser,
	total int64,
	idleTimer *time.Timer,
	idle time.Duration,
) (int64, error) {
	chunkSize := a.rangeChunkBytes()
	numChunks := int((total + chunkSize - 1) / chunkSize)
	workers := a.rangeWorkers()
	if workers > numChunks {
		workers = numChunks
	}
	if workers < 1 {
		workers = 1
	}

	ctx, cancel := context.WithCancel(parent)
	defer cancel()

	chunkBounds := func(idx int) (start, end, length int64) {
		start = int64(idx) * chunkSize
		end = start + chunkSize - 1
		if end >= total {
			end = total - 1
		}
		return start, end, end - start + 1
	}

	progress := make([]int64, numChunks)
	frontier := 0
	var header sync.Once
	reportProgress := func(idx int, got int64) {
		if idx == 0 && got >= 42 {
			header.Do(func() { ls.observe(f, total) })
		}
		ls.mu.Lock()
		idleTimer.Reset(idle)
		if got > progress[idx] {
			progress[idx] = got
		}
		for frontier < numChunks {
			_, _, clen := chunkBounds(frontier)
			if progress[frontier] < clen {
				break
			}
			frontier++
		}
		var avail int64
		if frontier == numChunks {
			avail = total
		} else {
			avail = int64(frontier)*chunkSize + progress[frontier]
		}
		if avail > ls.written {
			ls.written = avail
			ls.cond.Broadcast()
		}
		ls.mu.Unlock()
	}

	var errOnce sync.Once
	var firstErr error
	recordErr := func(err error) {
		if err == nil {
			return
		}
		errOnce.Do(func() {
			firstErr = err
			cancel()
		})
	}

	// Queue chunks 1..numChunks-1 for Range workers; worker 0 handles chunk 0
	// first using initBody and then joins the queue for any remaining chunks.
	jobs := make(chan int, max(0, numChunks-1))
	for i := 1; i < numChunks; i++ {
		jobs <- i
	}
	close(jobs)

	var wg sync.WaitGroup
	runWorker := func(handleChunk0 bool) {
		defer wg.Done()
		if handleChunk0 {
			if err := a.downloadChunk0(ctx, initCancel, ls, f, initBody, chunkBounds, reportProgress); err != nil {
				recordErr(err)
				return
			}
		}
		for idx := range jobs {
			if ctx.Err() != nil {
				return
			}
			start, end, _ := chunkBounds(idx)
			if err := a.downloadRangeChunk(ctx, ls, f, idx, start, end, 0, false, reportProgress); err != nil {
				recordErr(err)
				return
			}
		}
	}

	wg.Add(workers)
	go runWorker(true)
	for i := 1; i < workers; i++ {
		go runWorker(false)
	}
	wg.Wait()

	if firstErr != nil {
		return ls.written, firstErr
	}
	if ctx.Err() != nil {
		return ls.written, ctx.Err()
	}
	ls.mu.Lock()
	written := ls.written
	ls.mu.Unlock()
	return written, nil
}

func (a *Audio) downloadChunk0(
	ctx context.Context,
	initCancel context.CancelFunc,
	ls *liveStream,
	f *os.File,
	initBody io.ReadCloser,
	chunkBounds func(int) (int64, int64, int64),
	report func(int, int64),
) error {
	start, end, length := chunkBounds(0)
	got, err := a.copyWithWatchdog(ctx, initCancel, initBody, f, start, length, true, func(n int64) {
		report(0, n)
	})
	// Always stop the initial 200 GET stream once chunk 0 completes or fails so
	// we do not keep downloading bytes that Range workers are already fetching.
	initCancel()
	_ = initBody.Close()
	if err == nil && got == length {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	// Chunk 0 stalled, slowed down, or dropped early — resume the remaining
	// bytes of chunk 0 via a fresh Range connection.
	return a.downloadRangeChunk(ctx, ls, f, 0, start, end, got, true, report)
}

func (a *Audio) downloadRangeChunk(
	ctx context.Context,
	ls *liveStream,
	f *os.File,
	idx int,
	chunkStart, chunkEnd, already int64,
	forceFresh bool,
	report func(int, int64),
) error {
	length := chunkEnd - chunkStart + 1
	got := already
	var lastErr error
	for attempt := 0; attempt < maxChunkAttempts && got < length; attempt++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		client := ls.client
		cleanup := func() {}
		if forceFresh || attempt > 0 {
			client, cleanup = cloneClient(ls.client)
		}
		// Never cancel the final attempt for low throughput so genuinely slow
		// networks still finish playback reliably.
		enforceSpeed := attempt < maxChunkAttempts-1
		n, err := a.fetchRangeSegment(ctx, client, ls, f, chunkStart+got, chunkEnd, enforceSpeed, func(segBytes int64) {
			report(idx, got+segBytes)
		})
		cleanup()
		got += n
		if err == nil && got == length {
			return nil
		}
		lastErr = err
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// Non-retryable range mismatch (e.g., server returned 200 instead of 206).
		if errors.Is(err, errRangeUnsupported) {
			return err
		}
		forceFresh = true
	}
	if got == length {
		return nil
	}
	if lastErr != nil {
		return lastErr
	}
	return fmt.Errorf("audio cache: chunk %d incomplete (%d of %d bytes)", idx, got, length)
}

var errRangeUnsupported = errors.New("audio cache: upstream ignored range request")

func (a *Audio) fetchRangeSegment(
	ctx context.Context,
	client *http.Client,
	ls *liveStream,
	f *os.File,
	segStart, segEnd int64,
	enforceSpeed bool,
	onBytes func(int64),
) (int64, error) {
	reqCtx, reqCancel := context.WithCancel(ctx)
	defer reqCancel()

	// Guard response headers with stallTimeout as well when retries remain.
	var hdrTimer *time.Timer
	if enforceSpeed {
		hdrTimer = time.AfterFunc(a.stallTimeout(), reqCancel)
	}

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, ls.sourceURL, nil)
	if err != nil {
		if hdrTimer != nil {
			hdrTimer.Stop()
		}
		return 0, err
	}
	for k, v := range ls.headers {
		req.Header.Set(k, v)
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", segStart, segEnd))

	resp, err := client.Do(req)
	if hdrTimer != nil {
		hdrTimer.Stop()
	}
	if err != nil {
		if reqCtx.Err() != nil && ctx.Err() == nil {
			return 0, errChunkSlowOrStalled
		}
		return 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusOK {
		return 0, errRangeUnsupported
	}
	if resp.StatusCode != http.StatusPartialContent {
		return 0, fmt.Errorf("audio cache: range HTTP %d", resp.StatusCode)
	}
	if !contentRangeStartsAt(resp.Header.Get("Content-Range"), segStart) {
		return 0, errRangeUnsupported
	}

	want := segEnd - segStart + 1
	return a.copyWithWatchdog(ctx, reqCancel, resp.Body, f, segStart, want, enforceSpeed, onBytes)
}

func contentRangeStartsAt(hdr string, wantStart int64) bool {
	if hdr == "" {
		return true
	}
	rest, ok := strings.CutPrefix(strings.TrimSpace(hdr), "bytes ")
	if !ok {
		return false
	}
	rng, _, ok := strings.Cut(rest, "/")
	if !ok {
		return false
	}
	lo, _, ok := strings.Cut(strings.TrimSpace(rng), "-")
	if !ok {
		return false
	}
	gotStart, err := strconv.ParseInt(strings.TrimSpace(lo), 10, 64)
	return err == nil && gotStart == wantStart
}

// copyWithWatchdog reads up to want bytes from body and writes them into f
// starting at fileOffset via WriteAt. When enforceSpeed is true, it cancels
// reqCancel if the stream stalls for stallTimeout or sustains less than
// minBytesPerSec past slowAfter.
func (a *Audio) copyWithWatchdog(
	parent context.Context,
	reqCancel context.CancelFunc,
	body io.Reader,
	f *os.File,
	fileOffset, want int64,
	enforceSpeed bool,
	onBytes func(int64),
) (int64, error) {
	var totalBytes atomic.Int64
	var lastReadNano atomic.Int64
	startTime := time.Now()
	lastReadNano.Store(startTime.UnixNano())
	var triggered atomic.Bool

	var stopWatch chan struct{}
	var watchWG sync.WaitGroup
	if enforceSpeed {
		stopWatch = make(chan struct{})
		stall := a.stallTimeout()
		slowAfter := a.slowAfter()
		minRate := a.minBytesPerSec()
		tick := min(stall, slowAfter) / 4
		if tick < 20*time.Millisecond {
			tick = 20 * time.Millisecond
		}
		if tick > 500*time.Millisecond {
			tick = 500 * time.Millisecond
		}
		watchWG.Add(1)
		go func() {
			defer watchWG.Done()
			t := time.NewTicker(tick)
			defer t.Stop()
			for {
				select {
				case <-stopWatch:
					return
				case <-parent.Done():
					return
				case now := <-t.C:
					last := time.Unix(0, lastReadNano.Load())
					if now.Sub(last) >= stall {
						triggered.Store(true)
						reqCancel()
						return
					}
					elapsed := now.Sub(startTime)
					if elapsed >= slowAfter {
						got := totalBytes.Load()
						if got < want && float64(got)/elapsed.Seconds() < float64(minRate) {
							triggered.Store(true)
							reqCancel()
							return
						}
					}
				}
			}
		}()
	}
	defer func() {
		if stopWatch != nil {
			close(stopWatch)
			watchWG.Wait()
		}
	}()

	buf := make([]byte, 64<<10)
	var written int64
	for written < want {
		toRead := len(buf)
		if rem := want - written; rem < int64(toRead) {
			toRead = int(rem)
		}
		n, rerr := body.Read(buf[:toRead])
		if n > 0 {
			lastReadNano.Store(time.Now().UnixNano())
			if _, werr := f.WriteAt(buf[:n], fileOffset+written); werr != nil {
				return written, werr
			}
			written += int64(n)
			totalBytes.Store(written)
			if onBytes != nil {
				onBytes(written)
			}
		}
		if rerr != nil {
			if errors.Is(rerr, io.EOF) {
				if written == want {
					return written, nil
				}
				return written, io.ErrUnexpectedEOF
			}
			if triggered.Load() && parent.Err() == nil {
				return written, errChunkSlowOrStalled
			}
			return written, rerr
		}
	}
	return written, nil
}

func (a *Audio) commitLive(ls *liveStream) error {
	if err := os.Rename(ls.tmpPath, ls.finalPath); err != nil {
		return err
	}
	m := newAudioMeta(ls.key, ls.metaName, a.now(), &ls.streamMeta)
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
