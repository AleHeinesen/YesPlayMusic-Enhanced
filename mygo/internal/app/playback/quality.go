package playback

import (
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/player"
)

// StreamInfo describes the active audio stream for the current online track.
// It is zero for local tracks or when the queue is empty.
type StreamInfo struct {
	TrackKey     string
	Source       string // plugin source ID that supplied this stream
	Requested    string
	Quality      string
	Type         string
	BitRate      int
	SampleRate   int
	BitDepth     int
	Size         int64
	SizeVerified bool
	Switching    bool
}

// QualityStreams is an optional extension of Streams for resolving a specific
// quality tier without changing global state first.
type QualityStreams interface {
	ResolveQuality(t *model.Track, quality string) (*model.AudioStream, error)
	QualityOf(source string) string
}

// DelegatingStreams is an optional extension of Streams that reports which
// source plugin actually resolves playback for a track (e.g., cross-source
// fallback or per-track override).
type DelegatingStreams interface {
	PlaybackSource(t *model.Track) string
}

// TargetStreams is an optional extension of Streams for resolving an explicit
// plugin source, track ID, and quality without mutating saved preferences
// before playback opens.
type TargetStreams interface {
	ResolveTarget(source, id, quality string) (*model.AudioStream, error)
	PreferredQuality(t *model.Track) string
}

func (p *Playback) playbackSource(t *model.Track) string {
	if t == nil {
		return ""
	}
	if ds, ok := p.streams.(DelegatingStreams); ok {
		if src := ds.PlaybackSource(t); src != "" {
			return src
		}
	}
	return t.Source
}

func (p *Playback) requestedQualityFor(t *model.Track) string {
	if t != nil {
		if ts, ok := p.streams.(TargetStreams); ok {
			if q := ts.PreferredQuality(t); q != "" {
				return q
			}
		}
	}
	return p.requestedQuality(p.playbackSource(t))
}

type pendingSwitch struct {
	gen        uint64
	fileID     uint64
	prevFile   player.File
	prevStream StreamInfo
	resumeAt   time.Duration
	paused     bool
	nextFile   player.File
	nextStream StreamInfo
	commit     func()
	onResult   func(StreamInfo, error)
}

// Stream is the resolved stream metadata for the current online song.
func (p *Playback) Stream() ui.Reader[StreamInfo] { return p.stream }

func (p *Playback) requestedQuality(source string) string {
	if qs, ok := p.streams.(QualityStreams); ok {
		return qs.QualityOf(source)
	}
	return "high"
}

func streamInfoOf(t *model.Track, source, requested string, st *model.AudioStream) StreamInfo {
	if t == nil || !online(t) || st == nil {
		return StreamInfo{}
	}
	if source == "" {
		source = t.Source
	}
	return StreamInfo{
		TrackKey:     t.Key(),
		Source:       source,
		Requested:    requested,
		Quality:      st.Quality,
		Type:         st.Type,
		BitRate:      st.BitRate,
		SampleRate:   st.SampleRate,
		BitDepth:     st.BitDepth,
		Size:         int64(st.Size),
		SizeVerified: st.SizeVerified,
	}
}

func (p *Playback) cancelSwitch() {
	p.switchGen++
	p.switching = nil
}

// SwitchQuality switches source to quality. When an online track whose active
// playback source is source is currently loaded, the existing audio keeps
// playing while the new stream resolves and only swaps once ready, committing
// on player.EventOpened and rolling back to the previous working stream if
// opening fails.
func (p *Playback) SwitchQuality(source, quality string, commit func(), onResult func(StreamInfo, error)) {
	finish := func(info StreamInfo, err error) {
		if onResult != nil {
			onResult(info, err)
		}
	}
	doCommit := func() {
		if commit != nil {
			commit()
		}
	}
	t := p.current.Peek()
	if t == nil || !online(t) || p.playbackSource(t) != source || !p.loaded || p.streams == nil {
		doCommit()
		if t != nil && online(t) && p.playbackSource(t) == source && !p.loaded {
			p.stream.Set(StreamInfo{})
		}
		finish(StreamInfo{}, nil)
		return
	}
	p.switchStream(t, &qualityTarget{source: source, quality: quality}, commit, onResult)
}

// SwitchTrackQuality switches the currently playing track matching trackKey to
// play (source, trackID, quality) seamlessly, committing on player.EventOpened
// and rolling back if resolution or opening fails. When trackKey is not
// currently loaded, commit runs immediately.
func (p *Playback) SwitchTrackQuality(trackKey, source, trackID, quality string, commit func(), onResult func(StreamInfo, error)) {
	p.switchTrackQuality(trackKey, &qualityTarget{source, trackID, quality}, commit, onResult)
}

// SwitchAutoQuality runs normal playback resolution, including verification
// of the delivered tier. A manual switch always uses its explicit target.
func (p *Playback) SwitchAutoQuality(trackKey string, commit func(), onResult func(StreamInfo, error)) {
	p.switchTrackQuality(trackKey, nil, commit, onResult)
}

type qualityTarget struct{ source, id, quality string }

func (p *Playback) switchTrackQuality(trackKey string, target *qualityTarget, commit func(), onResult func(StreamInfo, error)) {
	finish := func(info StreamInfo, err error) {
		if onResult != nil {
			onResult(info, err)
		}
	}
	doCommit := func() {
		if commit != nil {
			commit()
		}
	}
	t := p.current.Peek()
	if t == nil || !online(t) || t.Key() != trackKey || !p.loaded || p.streams == nil {
		doCommit()
		if t != nil && online(t) && t.Key() == trackKey && !p.loaded {
			p.stream.Set(StreamInfo{})
		}
		finish(StreamInfo{}, nil)
		return
	}
	p.switchStream(t, target, commit, onResult)
}

func (p *Playback) switchStream(t *model.Track, target *qualityTarget, commit func(), onResult func(StreamInfo, error)) {
	finish := func(info StreamInfo, err error) {
		if onResult != nil {
			onResult(info, err)
		}
	}
	p.switchGen++
	gen := p.switchGen
	entryID := p.queue.current().ID

	marked := p.stream.Peek()
	marked.Switching = true
	p.stream.Set(marked)

	resolve := func() (*model.AudioStream, error) {
		if target == nil {
			return p.streams.Resolve(t)
		}
		if target.id != "" {
			if ts, ok := p.streams.(TargetStreams); ok {
				return ts.ResolveTarget(target.source, target.id, target.quality)
			}
		}
		if qs, ok := p.streams.(QualityStreams); ok {
			return qs.ResolveQuality(t, target.quality)
		}
		return p.streams.Resolve(t)
	}
	go func() {
		st, err := resolve()
		p.post(func() {
			if p.switchGen != gen || !p.loaded || p.queue.empty() || p.queue.current().ID != entryID {
				return
			}
			// Snapshot the working stream at swap time so an initial load that
			// finished while resolving is preserved as the rollback target.
			prevStream := p.stream.Peek()
			prevFile := p.activeFile
			if p.switching != nil {
				prevStream = p.switching.prevStream
				prevFile = p.switching.prevFile
			}
			prevStream.Switching = false

			if err != nil {
				p.stream.Set(prevStream)
				finish(StreamInfo{}, err)
				return
			}
			resumeAt := p.position.Peek()
			paused := !p.playing.Peek()
			p.disarm()
			p.lastFile++
			f := player.File{
				ID:        p.lastFile,
				Path:      st.Path(),
				Headers:   st.Headers,
				ExpiresAt: st.ExpiresAt,
				Gain:      p.gainOf(),
				Resume:    false,
			}
			var source, quality string
			if target == nil {
				source, quality = p.playbackSource(t), p.requestedQualityFor(t)
			} else {
				source, quality = target.source, target.quality
			}
			nextInfo := streamInfoOf(t, source, quality, st)
			p.switching = &pendingSwitch{
				gen:        gen,
				fileID:     f.ID,
				prevFile:   prevFile,
				prevStream: prevStream,
				resumeAt:   resumeAt,
				paused:     paused,
				nextFile:   f,
				nextStream: nextInfo,
				commit:     commit,
				onResult:   onResult,
			}
			p.file = f.ID
			p.retried = false
			p.reopening = false
			p.engine.Load(f, resumeAt, paused)
		})
	}()
}

func (p *Playback) handleOpened(fileID uint64) {
	sw := p.switching
	if sw == nil || sw.fileID != fileID {
		return
	}
	p.switching = nil
	p.activeFile = sw.nextFile
	if sw.gen != p.switchGen {
		// Superseded by a newer in-flight switch: adopt the opened file as
		// active for rollback, but keep Switching=true and do not commit.
		next := sw.nextStream
		next.Switching = true
		p.stream.Set(next)
		return
	}
	if sw.commit != nil {
		sw.commit()
	}
	p.stream.Set(sw.nextStream)
	p.arm()
	if sw.onResult != nil {
		sw.onResult(sw.nextStream, nil)
	}
}

func (p *Playback) handleSwitchFailed(fileID uint64, err error) bool {
	sw := p.switching
	if sw == nil || sw.fileID != fileID {
		return false
	}
	p.switching = nil
	superseded := sw.gen != p.switchGen
	if sw.prevFile.Path != "" {
		restored := sw.prevStream
		restored.Switching = superseded
		p.stream.Set(restored)
		p.lastFile++
		rollback := sw.prevFile
		rollback.ID = p.lastFile
		rollback.Gain = p.gainOf()
		rollback.Resume = false
		p.file = rollback.ID
		p.activeFile = rollback
		p.retried = false
		p.reopening = false
		p.engine.Load(rollback, p.position.Peek(), !p.playing.Peek())
		p.arm()
	} else {
		p.stream.Set(StreamInfo{Switching: superseded})
		if !superseded {
			p.halt()
			p.setPlaying(false)
			p.savePlace()
		}
	}
	if !superseded && sw.onResult != nil {
		sw.onResult(StreamInfo{}, err)
	}
	return true
}
