package playback

import (
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/player"
)

type qualityStreams struct {
	mu       sync.Mutex
	curQ     string
	delegate func(*model.Track) string
	gates    map[string]chan struct{}
	failQ    map[string]error
	streams  map[string]*model.AudioStream // key: id + ":" + q
	ready    map[string]*model.AudioStream // key: id
}

func (q *qualityStreams) PlaybackSource(t *model.Track) string {
	if q.delegate != nil {
		return q.delegate(t)
	}
	return t.Source
}

func (q *qualityStreams) PreferredQuality(t *model.Track) string {
	return q.QualityOf(q.PlaybackSource(t))
}

func (q *qualityStreams) ResolveTarget(source, id, quality string) (*model.AudioStream, error) {
	q.mu.Lock()
	gate := q.gates[source+":"+quality]
	if gate == nil {
		gate = q.gates[quality]
	}
	err := q.failQ[source+":"+quality]
	if err == nil {
		err = q.failQ[quality]
	}
	st := q.streams[source+":"+id+":"+quality]
	if st == nil {
		st = q.streams[id+":"+quality]
	}
	q.mu.Unlock()
	if gate != nil {
		<-gate
	}
	if err != nil {
		return nil, err
	}
	if st != nil {
		return st, nil
	}
	return &model.AudioStream{URL: "stream://" + source + "/" + id + "/" + quality, Type: "flac", Quality: quality, BitRate: 960000}, nil
}

func newQualityStreams() *qualityStreams {
	return &qualityStreams{
		curQ:    "high",
		gates:   map[string]chan struct{}{},
		failQ:   map[string]error{},
		streams: map[string]*model.AudioStream{},
		ready:   map[string]*model.AudioStream{},
	}
}

func (q *qualityStreams) QualityOf(string) string {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.curQ
}

func (q *qualityStreams) Resolve(t *model.Track) (*model.AudioStream, error) {
	return q.ResolveQuality(t, q.QualityOf(t.Source))
}

func (q *qualityStreams) Reopen(t *model.Track) (*model.AudioStream, error) {
	return q.ResolveQuality(t, q.QualityOf(t.Source))
}

func (q *qualityStreams) Ready(t *model.Track) (*model.AudioStream, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	st, ok := q.ready[t.ID]
	return st, ok
}

func (q *qualityStreams) ResolveQuality(t *model.Track, quality string) (*model.AudioStream, error) {
	q.mu.Lock()
	gate := q.gates[quality]
	err := q.failQ[quality]
	st := q.streams[t.ID+":"+quality]
	q.mu.Unlock()
	if gate != nil {
		<-gate
	}
	if err != nil {
		return nil, err
	}
	if st != nil {
		return st, nil
	}
	return &model.AudioStream{
		URL:     "stream://" + t.ID + "/" + quality,
		Type:    "flac",
		Quality: quality,
		BitRate: 960000,
		Size:    30000000,
	}, nil
}

type qualityBench struct {
	*Playback
	t      *testing.T
	engine *recorder
	qs     *qualityStreams
	mu     sync.Mutex
	posted []func()
}

func startQuality(t *testing.T) *qualityBench {
	qb := &qualityBench{
		t:      t,
		engine: &recorder{},
		qs:     newQualityStreams(),
	}
	qb.Playback = New(qb.engine, Options{
		Sound:     Sound{Volume: 0.5},
		SaveSound: func(Sound) {},
		Session:   &memory{},
		Post: func(fn func()) {
			qb.mu.Lock()
			qb.posted = append(qb.posted, fn)
			qb.mu.Unlock()
		},
		Streams: qb.qs,
	})
	t.Cleanup(qb.Close)
	return qb
}

func (qb *qualityBench) drain() {
	qb.t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		qb.mu.Lock()
		fns := qb.posted
		qb.posted = nil
		qb.mu.Unlock()
		for _, fn := range fns {
			fn()
		}
		if len(fns) > 0 {
			return
		}
		time.Sleep(time.Millisecond)
	}
	qb.t.Fatal("nothing was posted")
}

func TestStreamInfoUpdatedOnLoadAndGaplessAdvance(t *testing.T) {
	qb := startQuality(t)
	qb.qs.ready["a"] = &model.AudioStream{URL: "stream://a/high", Type: "mp3", Quality: "high", BitRate: 320000, Size: 8000000}
	qb.qs.ready["b"] = &model.AudioStream{URL: "stream://b/high", Type: "flac", Quality: "lossless", BitRate: 960000, Size: 28000000}

	qb.Play(onlineSongs("a", "b"), 0)
	info := qb.Stream().Peek()
	if info.Quality != "high" || info.Requested != "high" || info.Type != "mp3" || info.BitRate != 320000 || info.Size != 8000000 || info.Switching {
		t.Fatalf("initial StreamInfo = %+v", info)
	}

	// Arm follower and advance gaplessly.
	qb.Handle(player.Event{Kind: player.EventDuration, ID: qb.engine.loaded, Time: time.Minute})
	qb.Handle(player.Event{Kind: player.EventPosition, ID: qb.engine.loaded, Time: 40 * time.Second})
	if qb.engine.queued == 0 {
		t.Fatal("follower was not armed")
	}
	qb.Handle(player.Event{Kind: player.EventAdvanced, ID: qb.engine.queued})
	info = qb.Stream().Peek()
	if info.Quality != "lossless" || info.Type != "flac" || info.BitRate != 960000 {
		t.Fatalf("advanced StreamInfo = %+v", info)
	}

	// Switching to a local song clears StreamInfo.
	qb.Play(songs("x"), 0)
	if got := qb.Stream().Peek(); got != (StreamInfo{}) {
		t.Fatalf("local track StreamInfo = %+v, want zero", got)
	}

	// Clearing an online queue clears StreamInfo.
	qb.Play(onlineSongs("a"), 0)
	qb.Clear()
	if got := qb.Stream().Peek(); got != (StreamInfo{}) {
		t.Fatalf("cleared StreamInfo = %+v, want zero", got)
	}
}

func TestSwitchQualityPlayingSeamless(t *testing.T) {
	qb := startQuality(t)
	qb.qs.ready["a"] = &model.AudioStream{URL: "stream://a/high", Type: "mp3", Quality: "high", BitRate: 320000}
	gate := make(chan struct{})
	qb.qs.gates["lossless"] = gate

	started, ended := 0, 0
	qb.Report(Reports{
		Started: func(*model.Track) { started++ },
		Ended:   func(*model.Track, time.Time, time.Duration) { ended++ },
	})

	qb.Play(onlineSongs("a"), 0)
	qb.Handle(player.Event{Kind: player.EventDuration, ID: qb.engine.loaded, Time: 2 * time.Minute})
	qb.Handle(player.Event{Kind: player.EventPosition, ID: qb.engine.loaded, Time: 42 * time.Second})
	qb.engine.calls = nil

	committed := 0
	var gotInfo StreamInfo
	var gotErr error
	done := false
	qb.SwitchQuality("test.src", "lossless", func() {
		committed++
		qb.qs.mu.Lock()
		qb.qs.curQ = "lossless"
		qb.qs.mu.Unlock()
	}, func(info StreamInfo, err error) {
		gotInfo, gotErr, done = info, err, true
	})

	if !qb.Stream().Peek().Switching {
		t.Fatal("expected Switching=true while resolving")
	}
	if slices.Contains(qb.engine.calls, "stop") {
		t.Fatalf("engine.Stop must not be called while resolving: %v", qb.engine.calls)
	}
	if committed != 0 || done {
		t.Fatalf("must not commit before EventOpened: committed=%d done=%v", committed, done)
	}

	// Simulate 3s playing while resolve runs.
	qb.Handle(player.Event{Kind: player.EventPosition, ID: qb.engine.loaded, Time: 45 * time.Second})
	close(gate)
	qb.drain()

	if !slices.Contains(qb.engine.calls, "load stream://a/lossless") ||
		!slices.Contains(qb.engine.calls, "from 45s, paused false") {
		t.Fatalf("engine calls = %v", qb.engine.calls)
	}
	if committed != 0 || done {
		t.Fatalf("must wait for EventOpened before committing: committed=%d done=%v", committed, done)
	}

	qb.Handle(player.Event{Kind: player.EventOpened, ID: qb.engine.loaded})
	if committed != 1 || !done || gotErr != nil || gotInfo.Quality != "lossless" {
		t.Fatalf("after EventOpened: committed=%d done=%v err=%v info=%+v", committed, done, gotErr, gotInfo)
	}
	if cur := qb.Stream().Peek(); cur.Quality != "lossless" || cur.Switching {
		t.Fatalf("Stream() = %+v", cur)
	}
	if started != 1 || ended != 0 {
		t.Fatalf("listening restarted on quality switch: started=%d ended=%d", started, ended)
	}
}

func TestSwitchQualityPausedStaysPaused(t *testing.T) {
	qb := startQuality(t)
	qb.qs.ready["a"] = &model.AudioStream{URL: "stream://a/high", Type: "mp3", Quality: "high", BitRate: 320000}
	qb.Play(onlineSongs("a"), 0)
	qb.Handle(player.Event{Kind: player.EventDuration, ID: qb.engine.loaded, Time: 2 * time.Minute})
	qb.Handle(player.Event{Kind: player.EventPosition, ID: qb.engine.loaded, Time: 30 * time.Second})
	qb.Toggle() // pause
	qb.engine.calls = nil

	committed := 0
	qb.SwitchQuality("test.src", "lossless", func() { committed++ }, func(StreamInfo, error) {})
	qb.drain()
	if !slices.Contains(qb.engine.calls, "from 30s, paused true") {
		t.Fatalf("expected paused reload at 30s, got %v", qb.engine.calls)
	}
	qb.Handle(player.Event{Kind: player.EventOpened, ID: qb.engine.loaded})
	if committed != 1 || qb.Playing().Peek() {
		t.Fatalf("committed=%d playing=%v", committed, qb.Playing().Peek())
	}
}

func TestSwitchQualityResolveFailureKeepsPlaying(t *testing.T) {
	qb := startQuality(t)
	qb.qs.ready["a"] = &model.AudioStream{URL: "stream://a/high", Type: "mp3", Quality: "high", BitRate: 320000}
	qb.qs.failQ["hires"] = errors.New("vip required")
	qb.Play(onlineSongs("a"), 0)
	qb.engine.calls = nil

	committed := 0
	var gotErr error
	qb.SwitchQuality("test.src", "hires", func() { committed++ }, func(_ StreamInfo, err error) { gotErr = err })
	qb.drain()

	if gotErr == nil || committed != 0 || len(qb.engine.calls) != 0 {
		t.Fatalf("err=%v committed=%d calls=%v", gotErr, committed, qb.engine.calls)
	}
	if cur := qb.Stream().Peek(); cur.Quality != "high" || cur.Switching {
		t.Fatalf("Stream() = %+v", cur)
	}
}

func TestSwitchQualityRollsBackOnEngineFailure(t *testing.T) {
	qb := startQuality(t)
	qb.qs.ready["a"] = &model.AudioStream{URL: "stream://a/high", Type: "mp3", Quality: "high", BitRate: 320000}
	qb.Play(onlineSongs("a", "b"), 0)
	qb.Handle(player.Event{Kind: player.EventDuration, ID: qb.engine.loaded, Time: 2 * time.Minute})
	qb.Handle(player.Event{Kind: player.EventPosition, ID: qb.engine.loaded, Time: 50 * time.Second})
	qb.engine.calls = nil

	committed := 0
	var gotErr error
	qb.SwitchQuality("test.src", "dolby", func() { committed++ }, func(_ StreamInfo, err error) { gotErr = err })
	qb.drain()

	failedID := qb.engine.loaded
	qb.engine.calls = nil
	qb.Handle(player.Event{Kind: player.EventFailed, ID: failedID, Err: errors.New("codec unsupported")})

	if gotErr == nil || committed != 0 {
		t.Fatalf("expected error without commit: err=%v committed=%d", gotErr, committed)
	}
	if qb.Current().Peek().ID != "a" {
		t.Fatalf("skipped to %q on switch failure", qb.Current().Peek().ID)
	}
	if !slices.Contains(qb.engine.calls, "load stream://a/high") ||
		!slices.Contains(qb.engine.calls, "from 50s, paused false") {
		t.Fatalf("expected rollback reload of previous stream at 50s, got %v", qb.engine.calls)
	}
	if cur := qb.Stream().Peek(); cur.Quality != "high" || cur.Switching {
		t.Fatalf("Stream() after rollback = %+v", cur)
	}

	// Rollback preserves a Seek/Toggle performed while the switched file was opening and re-arms gapless.
	qb.qs.ready["b"] = &model.AudioStream{URL: "stream://b/high", Type: "mp3", Quality: "high"}
	qb.Handle(player.Event{Kind: player.EventDuration, ID: qb.engine.loaded, Time: 2 * time.Minute})
	qb.Handle(player.Event{Kind: player.EventPosition, ID: qb.engine.loaded, Time: 50 * time.Second})
	qb.SwitchQuality("test.src", "dolby", func() {}, func(StreamInfo, error) {})
	qb.drain()
	openingID := qb.engine.loaded
	qb.Seek(100 * time.Second) // within armBefore (30s left)
	qb.Toggle()                // user paused while opening
	qb.engine.calls = nil
	qb.engine.queued = 0
	qb.Handle(player.Event{Kind: player.EventFailed, ID: openingID, Err: errors.New("codec unsupported")})
	if !slices.Contains(qb.engine.calls, "from 1m40s, paused true") {
		t.Fatalf("rollback lost live seek/pause state: calls=%v", qb.engine.calls)
	}
	// Repeat while playing within armBefore -> rollback re-arms follower.
	qb.Toggle() // resume playing
	qb.SwitchQuality("test.src", "dolby", func() {}, func(StreamInfo, error) {})
	qb.drain()
	openingID = qb.engine.loaded
	qb.engine.calls = nil
	qb.engine.queued = 0
	qb.Handle(player.Event{Kind: player.EventFailed, ID: openingID, Err: errors.New("codec unsupported")})
	if qb.engine.queued == 0 {
		t.Fatalf("rollback did not re-arm gapless follower: calls=%v", qb.engine.calls)
	}
}

func TestSwitchQualityIgnoresStaleSwitchAndTrackChange(t *testing.T) {
	t.Run("rapid double switch", func(t *testing.T) {
		qb := startQuality(t)
		qb.qs.ready["a"] = &model.AudioStream{URL: "stream://a/high", Type: "mp3", Quality: "high"}
		gate1 := make(chan struct{})
		gate2 := make(chan struct{})
		qb.qs.gates["lossless"] = gate1
		qb.qs.gates["hires"] = gate2
		qb.Play(onlineSongs("a"), 0)
		qb.engine.calls = nil

		var commits []string
		qb.SwitchQuality("test.src", "lossless", func() { commits = append(commits, "lossless") }, func(StreamInfo, error) {})
		qb.SwitchQuality("test.src", "hires", func() { commits = append(commits, "hires") }, func(StreamInfo, error) {})

		close(gate2)
		qb.drain()
		qb.Handle(player.Event{Kind: player.EventOpened, ID: qb.engine.loaded})

		// Late completion of first switch must be ignored.
		qb.engine.calls = nil
		close(gate1)
		qb.drain()

		if len(qb.engine.calls) != 0 {
			t.Fatalf("stale switch reloaded engine: %v", qb.engine.calls)
		}
		if !slices.Equal(commits, []string{"hires"}) || qb.Stream().Peek().Quality != "hires" {
			t.Fatalf("commits=%v stream=%+v", commits, qb.Stream().Peek())
		}
	})

	t.Run("track skip mid-switch", func(t *testing.T) {
		qb := startQuality(t)
		qb.qs.ready["a"] = &model.AudioStream{URL: "stream://a/high", Type: "mp3", Quality: "high"}
		qb.qs.ready["b"] = &model.AudioStream{URL: "stream://b/high", Type: "mp3", Quality: "high"}
		gate := make(chan struct{})
		qb.qs.gates["lossless"] = gate
		qb.Play(onlineSongs("a", "b"), 0)

		committed := 0
		qb.SwitchQuality("test.src", "lossless", func() { committed++ }, func(StreamInfo, error) {})
		qb.Next()
		qb.engine.calls = nil
		close(gate)
		qb.drain()

		if committed != 0 || len(qb.engine.calls) != 0 || qb.Current().Peek().ID != "b" {
			t.Fatalf("stale switch hijacked next track: committed=%d calls=%v cur=%s", committed, qb.engine.calls, qb.Current().Peek().ID)
		}
	})

	t.Run("switch 2 arrives after switch 1 loaded", func(t *testing.T) {
		qb := startQuality(t)
		qb.qs.ready["a"] = &model.AudioStream{URL: "stream://a/high", Type: "mp3", Quality: "high"}
		gate2 := make(chan struct{})
		qb.qs.gates["hires"] = gate2
		qb.Play(onlineSongs("a"), 0)

		var commits []string
		err1Called := false
		qb.SwitchQuality("test.src", "lossless", func() { commits = append(commits, "lossless") }, func(_ StreamInfo, err error) {
			if err != nil {
				err1Called = true
			}
		})
		qb.drain() // switch 1 called engine.Load(file2), waiting for EventOpened
		file1Switch := qb.engine.loaded

		// User starts switch 2 before file1Switch opens/fails.
		qb.SwitchQuality("test.src", "hires", func() { commits = append(commits, "hires") }, func(StreamInfo, error) {})

		// Switch 1's file opens late while switch 2 is resolving: must NOT commit switch 1 or clear Switching.
		qb.Handle(player.Event{Kind: player.EventOpened, ID: file1Switch})
		if len(commits) != 0 || !qb.Stream().Peek().Switching {
			t.Fatalf("superseded switch 1 committed or cleared Switching: commits=%v stream=%+v", commits, qb.Stream().Peek())
		}

		// Now switch 2 resolves and opens.
		close(gate2)
		qb.drain()
		qb.Handle(player.Event{Kind: player.EventOpened, ID: qb.engine.loaded})
		if !slices.Equal(commits, []string{"hires"}) || qb.Stream().Peek().Quality != "hires" || qb.Stream().Peek().Switching || err1Called {
			t.Fatalf("after switch 2: commits=%v stream=%+v err1=%v", commits, qb.Stream().Peek(), err1Called)
		}
	})

	t.Run("superseded switch 1 fails while switch 2 resolving", func(t *testing.T) {
		qb := startQuality(t)
		qb.qs.ready["a"] = &model.AudioStream{URL: "stream://a/high", Type: "mp3", Quality: "high"}
		gate2 := make(chan struct{})
		qb.qs.gates["hires"] = gate2
		qb.Play(onlineSongs("a"), 0)

		err1Called := false
		qb.SwitchQuality("test.src", "lossless", func() {}, func(_ StreamInfo, err error) {
			if err != nil {
				err1Called = true
			}
		})
		qb.drain()
		file1Switch := qb.engine.loaded

		qb.SwitchQuality("test.src", "hires", func() {}, func(StreamInfo, error) {})
		qb.Handle(player.Event{Kind: player.EventFailed, ID: file1Switch, Err: errors.New("decode error")})
		if err1Called || !qb.Stream().Peek().Switching {
			t.Fatalf("superseded failure fired toast or cleared Switching: err1=%v stream=%+v", err1Called, qb.Stream().Peek())
		}
		close(gate2)
		qb.drain()
	})
}

func TestSwitchQualityDuringInitialLoadRollsBackOrFailsCleanly(t *testing.T) {
	t.Run("initial load completes before switch swaps", func(t *testing.T) {
		qb := startQuality(t)
		gateHigh := make(chan struct{})
		gateDolby := make(chan struct{})
		qb.qs.gates["high"] = gateHigh
		qb.qs.gates["dolby"] = gateDolby
		qb.qs.streams["a:high"] = &model.AudioStream{URL: "stream://a/high", Type: "mp3", Quality: "high"}
		qb.Play(onlineSongs("a"), 0) // initial load resolving

		qb.SwitchQuality("test.src", "dolby", func() {}, func(StreamInfo, error) {})
		// Initial load finishes first and starts playing file1.
		close(gateHigh)
		qb.drain()
		qb.engine.calls = nil

		// Now dolby resolves and swaps, then fails in libmpv -> must roll back to stream://a/high.
		close(gateDolby)
		qb.drain()
		failedID := qb.engine.loaded
		qb.engine.calls = nil
		qb.Handle(player.Event{Kind: player.EventFailed, ID: failedID, Err: errors.New("bad codec")})

		if !slices.Contains(qb.engine.calls, "load stream://a/high") {
			t.Fatalf("expected rollback to initial loaded stream://a/high, got %v", qb.engine.calls)
		}
	})

	t.Run("no prior file ever loaded fails cleanly instead of silent playing", func(t *testing.T) {
		qb := startQuality(t)
		gateHigh := make(chan struct{})
		qb.qs.gates["high"] = gateHigh
		qb.Play(onlineSongs("a"), 0)

		var gotErr error
		qb.SwitchQuality("test.src", "dolby", func() {}, func(_ StreamInfo, err error) { gotErr = err })
		qb.drain()
		qb.Handle(player.Event{Kind: player.EventFailed, ID: qb.engine.loaded, Err: errors.New("bad codec")})
		close(gateHigh)

		if gotErr == nil || qb.Playing().Peek() {
			t.Fatalf("expected error and halted playback when no prior file exists: err=%v playing=%v", gotErr, qb.Playing().Peek())
		}
	})
}

func TestSwitchQualityWhenUnloadedOrOtherSourceCommitsImmediately(t *testing.T) {
	qb := startQuality(t)
	committed := 0
	var gotErr error
	qb.SwitchQuality("test.src", "lossless", func() { committed++ }, func(_ StreamInfo, err error) { gotErr = err })
	if committed != 1 || gotErr != nil || len(qb.engine.calls) != 0 {
		t.Fatalf("empty queue: committed=%d err=%v calls=%v", committed, gotErr, qb.engine.calls)
	}

	qb.Play(songs("x"), 0) // local track
	qb.engine.calls = nil
	qb.SwitchQuality("test.src", "hires", func() { committed++ }, func(_ StreamInfo, err error) { gotErr = err })
	if committed != 2 || gotErr != nil || len(qb.engine.calls) != 0 {
		t.Fatalf("local track: committed=%d err=%v calls=%v", committed, gotErr, qb.engine.calls)
	}
}

func TestSwitchQualityFollowsDelegatedPlaybackSource(t *testing.T) {
	qb := startQuality(t)
	qb.qs.delegate = func(tr *model.Track) string {
		if tr.Fallback != nil {
			return tr.Fallback.Source
		}
		return tr.Source
	}
	qb.qs.ready["kg1"] = &model.AudioStream{URL: "stream://ne/high", Type: "mp3", Quality: "high", BitRate: 320000}
	qb.qs.streams["kg1:jymaster"] = &model.AudioStream{URL: "stream://ne/jymaster", Type: "flac", Quality: "jymaster", BitRate: 2800000}
	tr := &model.Track{Source: "kugou-lite", ID: "kg1", Title: "Song", Fallback: &model.TrackRef{Source: "netease", ID: "186016"}}
	qb.Play(Songs{Tracks: []*model.Track{tr}}, 0)
	qb.Handle(player.Event{Kind: player.EventDuration, ID: qb.engine.loaded, Time: 3 * time.Minute})
	qb.Handle(player.Event{Kind: player.EventPosition, ID: qb.engine.loaded, Time: 40 * time.Second})
	qb.engine.calls = nil

	committed := 0
	var got StreamInfo
	var gotErr error
	qb.SwitchQuality("netease", "jymaster", func() { committed++ }, func(info StreamInfo, err error) {
		got, gotErr = info, err
	})
	qb.drain()
	if !slices.Contains(qb.engine.calls, "load stream://ne/jymaster") {
		t.Fatalf("expected delegated switch reload, got %v", qb.engine.calls)
	}
	qb.Handle(player.Event{Kind: player.EventOpened, ID: qb.engine.loaded})
	if gotErr != nil || committed != 1 || got.TrackKey != "kugou-lite:kg1" || got.Quality != "jymaster" {
		t.Fatalf("got=%+v err=%v committed=%d", got, gotErr, committed)
	}
}

func TestSwitchTrackQualityCrossSourceAndRollback(t *testing.T) {
	qb := startQuality(t)
	qb.qs.ready["kg1"] = &model.AudioStream{URL: "stream://kugou-lite/kg1/high", Type: "mp3", Quality: "high", BitRate: 320000}
	qb.qs.streams["netease:186016:jymaster"] = &model.AudioStream{URL: "stream://netease/186016/jymaster", Type: "flac", Quality: "jymaster", BitRate: 2800000}
	tr := &model.Track{Source: "kugou-lite", ID: "kg1", Title: "晴天"}
	qb.Play(Songs{Tracks: []*model.Track{tr}}, 0)
	qb.Handle(player.Event{Kind: player.EventDuration, ID: qb.engine.loaded, Time: 4 * time.Minute})
	qb.Handle(player.Event{Kind: player.EventPosition, ID: qb.engine.loaded, Time: 35 * time.Second})
	qb.engine.calls = nil

	// Cross-source switch succeeds and reports StreamInfo.Source == "netease".
	committed := 0
	var got StreamInfo
	var gotErr error
	qb.SwitchTrackQuality(tr.Key(), "netease", "186016", "jymaster", func() { committed++ }, func(info StreamInfo, err error) {
		got, gotErr = info, err
	})
	qb.drain()
	if !slices.Contains(qb.engine.calls, "load stream://netease/186016/jymaster") ||
		!slices.Contains(qb.engine.calls, "from 35s, paused false") {
		t.Fatalf("expected cross-source reload at 35s, got %v", qb.engine.calls)
	}
	qb.Handle(player.Event{Kind: player.EventOpened, ID: qb.engine.loaded})
	if gotErr != nil || committed != 1 || got.Source != "netease" || got.Quality != "jymaster" {
		t.Fatalf("got=%+v err=%v committed=%d", got, gotErr, committed)
	}

	// Failed cross-source switch back rolls back to netease without committing.
	qb.engine.calls = nil
	qb.SwitchTrackQuality(tr.Key(), "kugou-lite", "kg1", "dolby", func() { committed++ }, func(info StreamInfo, err error) {
		got, gotErr = info, err
	})
	qb.drain()
	qb.Handle(player.Event{Kind: player.EventFailed, ID: qb.engine.loaded, Err: errors.New("codec failed")})
	if gotErr == nil || committed != 1 {
		t.Fatalf("expected rollback without commit: err=%v committed=%d", gotErr, committed)
	}
	if cur := qb.Stream().Peek(); cur.Source != "netease" || cur.Quality != "jymaster" {
		t.Fatalf("stream after rollback = %+v", cur)
	}
}
