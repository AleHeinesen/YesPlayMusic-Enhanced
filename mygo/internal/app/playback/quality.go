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
	TrackKey  string
	Requested string
	Quality   string
	Type      string
	BitRate   int
	Size      int64
	Switching bool
}

// QualityStreams is an optional extension of Streams for resolving a specific
// quality tier without changing global state first.
type QualityStreams interface {
	ResolveQuality(t *model.Track, quality string) (*model.AudioStream, error)
	QualityOf(source string) string
}

// DelegatingStreams is an optional extension of Streams that reports which
// source plugin actually resolves playback for a track (e.g., cross-source
// fallback).
type DelegatingStreams interface {
	PlaybackSource(t *model.Track) string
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

func streamInfoOf(t *model.Track, requested string, st *model.AudioStream) StreamInfo {
	if t == nil || !online(t) || st == nil {
		return StreamInfo{}
	}
	return StreamInfo{
		TrackKey:  t.Key(),
		Requested: requested,
		Quality:   st.Quality,
		Type:      st.Type,
		BitRate:   st.BitRate,
		Size:      int64(st.Size),
	}
}

func (p *Playback) cancelSwitch() {
	p.switchGen++
	p.switching = nil
}

// SwitchQuality switches source to quality. When an online track from source
// is currently loaded, the existing audio keeps playing while the new stream
// resolves and only swaps once ready, committing on player.EventOpened and
// rolling back to the previous working stream if opening fails.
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
	p.switchGen++
	gen := p.switchGen
	entryID := p.queue.current().ID

	marked := p.stream.Peek()
	marked.Switching = true
	p.stream.Set(marked)

	resolve := func() (*model.AudioStream, error) {
		if qs, ok := p.streams.(QualityStreams); ok {
			return qs.ResolveQuality(t, quality)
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
			nextInfo := streamInfoOf(t, quality, st)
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
