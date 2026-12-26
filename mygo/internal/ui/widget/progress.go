package widget

import (
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/qier222/YesPlayMusic/mygo/internal/app/playback"
	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/l10n"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/theme"
)

// ProgressLook is how the progress of a song looks where it is.
type ProgressLook struct {
	Box           s.Attr  // its size, background and shadow
	Radius        float32 // of its corners
	LineInset     float32 // above and below the line while it is dragged
	Played        s.Color // the part played
	Ahead         s.Color // from played to pointer when hovering forward
	Behind        s.Color // from pointer to played when hovering backward
	Pointer       s.Color // the line at the pointer over unplayed area
	PointerPlayed s.Color // the line at the pointer over played area
	Tip           s.Attr  // the background of the tip at the pointer
	// Chorus optionally supplies the current song's chorus/highlight ranges to
	// mark along the timeline.
	Chorus func() []model.ChorusSegment
	// ChorusUnplayed and ChorusPlayed tint the flush-bottom chorus waveform and
	// start/end anchor dots over unplayed and played portions of the bar (plus
	// their hover intensities).
	ChorusUnplayed      s.Color
	ChorusUnplayedHover s.Color
	ChorusPlayed        s.Color
	ChorusPlayedHover   s.Color
	// LyricAt optionally returns the single-line lyric text at a timestamp for
	// hover previews; returning "" falls back to showing the timestamp.
	LyricAt func(at time.Duration) string
	// Over paints over the parts, which meet at x.
	Over func(p *ui.Painter, r ui.Rect, x float32)
	// Moved is called as the pointer moves over the bar or drags it.
	Moved func()
}

// Progress shows how far the song is, and is dragged to go elsewhere.
type Progress struct {
	pb       *playback.Playback
	look     ProgressLook
	el       ui.Element
	size     ui.Reader[ui.Size]
	pointer  *ui.Signal[float32] // x of the pointer over it, below 0 for none
	hovering *ui.Signal[bool]
	dragging *ui.Signal[bool]
}

// NewProgress makes a progress for View to show.
func NewProgress(pb *playback.Playback, look ProgressLook) *Progress {
	return &Progress{
		pb:       pb,
		look:     look,
		pointer:  ui.NewSignal[float32](-1),
		hovering: ui.NewSignal(false),
		dragging: ui.NewSignal(false),
	}
}

// View shows it, with what inside makes on it.
func (b *Progress) View(inside func()) {
	scale := ui.Current().Scale()
	ui.Box().Ref(&b.el).Role(ui.RoleSlider).Label(l10n.Progress()).
		Range(0, 1, b.fraction).Value(b.Elapsed).
		Style(b.look.Box, s.Radius(b.look.Radius), s.Cursor(s.CursorPointer)).
		Draw(b.draw).
		OnPointerMove(func(x, _ float32) { b.pointer.Set(x); b.moved() }).
		OnHover(func(in bool) {
			b.hovering.Set(in)
			if !in && !b.dragging.Peek() {
				b.pointer.Set(-1)
			}
		}).
		OnPointer(b.drag).
		Children(func() {
			b.size = b.el.Size()
			inside()
			b.tip()
		})

	// The position comes many times a second. Only a change that shows paints.
	ui.Watch(func() int { return int(b.fraction()*float64(b.size.Get().Width*scale.Get()) + 0.5) }, func(int, int) { b.el.Repaint() })
	ui.Watch(b.pointer.Get, func(float32, float32) { b.el.Repaint() })
	ui.Watch(b.dragging.Get, func(bool, bool) { b.el.Repaint() })
	if b.look.Chorus != nil {
		ui.WatchFunc(b.look.Chorus, func(_, _ []model.ChorusSegment) { b.el.Repaint() }, nil)
	}
}

// Elapsed is the time of the song, which follows a drag.
func (b *Progress) Elapsed() string { return l10n.Clock(b.pb.Position().Get()) }

// Total is how long the song is.
func (b *Progress) Total() string { return l10n.Clock(b.pb.Duration().Get()) }

// Touched is whether the pointer is over it or drags it.
func (b *Progress) Touched() bool { return b.pointer.Get() >= 0 || b.dragging.Get() }

func (b *Progress) fraction() float64 {
	return fractionOf(b.pb.Position().Get(), b.pb.Duration().Get())
}

const chorusSnapPixels = 9

type chorusSnapKind uint8

const (
	chorusSnapNone chorusSnapKind = iota
	chorusSnapStart
	chorusSnapEnd
)

type chorusSnap struct {
	kind   chorusSnapKind
	segIdx int
	at     time.Duration
	x      float32
}

func (b *Progress) chorusSegments() []model.ChorusSegment {
	if b.look.Chorus == nil {
		return nil
	}
	return ui.Untrack(b.look.Chorus)
}

func chorusEdgeNear(segs []model.ChorusSegment, x, w float32, dur time.Duration) chorusSnap {
	if dur <= 0 || w <= 0 || x < 0 {
		return chorusSnap{}
	}
	var (
		best     chorusSnap
		bestDist float32 = chorusSnapPixels + 1
	)
	for i, seg := range segs {
		if seg.Start > 0 && seg.Start < dur {
			sx := w * float32(fractionOf(seg.Start, dur))
			if d := float32(math.Abs(float64(x - sx))); d <= chorusSnapPixels && d < bestDist {
				best = chorusSnap{kind: chorusSnapStart, segIdx: i, at: seg.Start, x: sx}
				bestDist = d
			}
		}
		if seg.End > seg.Start && seg.End < dur {
			ex := w * float32(fractionOf(seg.End, dur))
			if d := float32(math.Abs(float64(x - ex))); d <= chorusSnapPixels && d < bestDist {
				best = chorusSnap{kind: chorusSnapEnd, segIdx: i, at: seg.End, x: ex}
				bestDist = d
			}
		}
	}
	return best
}

func (b *Progress) chorusEdgeNear(x float32) chorusSnap {
	return chorusEdgeNear(b.chorusSegments(), x, b.size.Peek().Width, b.pb.Duration().Peek())
}

func inChorusAt(segs []model.ChorusSegment, at time.Duration) bool {
	for _, seg := range segs {
		if seg.End > seg.Start && at >= seg.Start && at <= seg.End {
			return true
		}
	}
	return false
}

func (b *Progress) scrubAt(x float32) {
	if snap := b.chorusEdgeNear(x); snap.kind != chorusSnapNone {
		b.pb.Scrub(snap.at)
		return
	}
	b.pb.Scrub(b.timeAt(x))
}

func (b *Progress) drag(e ui.PointerEvent) {
	if e.Button != 0 {
		return
	}
	switch e.Kind {
	case ui.PointerPress:
		b.moved()
		w := b.size.Peek().Width
		x := min(max(e.X, 0), max(w, 0))
		b.pointer.Set(x)
		b.dragging.Set(true)
		b.scrubAt(x)
	case ui.PointerMove:
		b.moved()
		if b.dragging.Peek() {
			w := b.size.Peek().Width
			x := min(max(e.X, 0), max(w, 0))
			b.pointer.Set(x)
			b.scrubAt(x)
		}
	case ui.PointerRelease, ui.PointerCancel:
		if b.dragging.Peek() {
			b.dragging.Set(false)
			b.pb.Seek(b.pb.Position().Peek())
			if !b.hovering.Peek() {
				b.pointer.Set(-1)
			}
		}
	}
}

func (b *Progress) moved() {
	if b.look.Moved != nil {
		b.look.Moved()
	}
}

func timeAtWidth(x, w float32, dur time.Duration) time.Duration {
	at := min(max(float64(x)/float64(max(w, 1)), 0), 1)
	return time.Duration(at * float64(dur))
}

func (b *Progress) timeAt(x float32) time.Duration {
	return timeAtWidth(x, b.size.Peek().Width, b.pb.Duration().Peek())
}

func (b *Progress) draw(p *ui.Painter, r ui.Rect) {
	dur := b.pb.Duration().Peek()
	played := r.W * float32(fractionOf(b.pb.Position().Peek(), dur))
	pointer, dragging := b.pointer.Peek(), b.dragging.Peek()
	segs := b.chorusSegments()
	var snap chorusSnap
	if dur > 0 && pointer >= 0 {
		snap = chorusEdgeNear(segs, pointer, r.W, dur)
	}
	hoverX := pointer
	if !dragging && snap.kind != chorusSnapNone {
		hoverX = snap.x
	}
	p.Clip(r, b.look.Radius, func() {
		p.Fill(ui.Rect{X: r.X, Y: r.Y, W: played, H: r.H}, b.look.Played, 0)
		switch {
		case dragging:
			// Adaptive highlight handle at the scrubbed edge (no accent tint).
			hiCol := b.look.Pointer
			if hiCol == (s.Color{}) {
				hiCol = theme.White
			}
			hiPlayed := b.look.PointerPlayed
			if hiPlayed == (s.Color{}) {
				hiPlayed = hiCol
			}
			glowY, glowH := r.Y+b.look.LineInset, r.H-2*b.look.LineInset
			// Soft outer halo split across played / unplayed halves for contrast.
			if played > 0 {
				p.Clip(ui.Rect{X: r.X, Y: r.Y, W: played, H: r.H}, 0, func() {
					p.Fill(ui.Rect{X: r.X + played - 4, Y: glowY, W: 8, H: glowH}, hiPlayed.Alpha(0.22), 4)
					p.Fill(ui.Rect{X: r.X + played - 1.5, Y: glowY, W: 3, H: glowH}, hiPlayed, 1.5)
				})
			}
			if played < r.W {
				p.Clip(ui.Rect{X: r.X + played, Y: r.Y, W: r.W - played, H: r.H}, 0, func() {
					p.Fill(ui.Rect{X: r.X + played - 4, Y: glowY, W: 8, H: glowH}, hiCol.Alpha(0.32), 4)
					p.Fill(ui.Rect{X: r.X + played - 1.5, Y: glowY, W: 3, H: glowH}, hiCol, 1.5)
				})
			}
		case hoverX >= 0:
			behindCol := b.look.Behind
			if behindCol == (s.Color{}) {
				behindCol = s.RGBA(0, 0, 0, 0.16)
			}
			ptrPlayed := b.look.PointerPlayed
			if ptrPlayed == (s.Color{}) {
				ptrPlayed = b.look.Pointer
			}
			if hoverX > played {
				p.Fill(ui.Rect{X: r.X + played, Y: r.Y, W: hoverX - played, H: r.H}, b.look.Ahead, 0)
				p.Fill(ui.Rect{X: r.X + hoverX - 1, Y: r.Y, W: 2, H: r.H}, b.look.Pointer, 0)
			} else if hoverX < played {
				p.Fill(ui.Rect{X: r.X + hoverX, Y: r.Y, W: played - hoverX, H: r.H}, behindCol, 0)
				p.Fill(ui.Rect{X: r.X + hoverX - 1, Y: r.Y, W: 2, H: r.H}, ptrPlayed, 0)
			} else {
				p.Fill(ui.Rect{X: r.X + hoverX - 1, Y: r.Y, W: 2, H: r.H}, b.look.Pointer, 0)
			}
		}
		if dur > 0 && len(segs) > 0 {
			b.drawChorusMarkers(p, r, segs, dur, played, pointer, snap)
		}
		if b.look.Over != nil {
			b.look.Over(p, r, r.X+played)
		}
	})
}

func (b *Progress) chorusColors(hovered bool) (unplayed, played s.Color) {
	unplayed = b.look.ChorusUnplayed
	if unplayed == (s.Color{}) {
		unplayed = s.RGBA(255, 255, 255, 0.44)
	}
	played = b.look.ChorusPlayed
	if played == (s.Color{}) {
		played = s.RGBA(255, 255, 255, 0.56)
	}
	if hovered {
		if b.look.ChorusUnplayedHover != (s.Color{}) {
			unplayed = b.look.ChorusUnplayedHover
		} else {
			unplayed = s.RGBA(255, 255, 255, 0.90)
		}
		if b.look.ChorusPlayedHover != (s.Color{}) {
			played = b.look.ChorusPlayedHover
		} else {
			played = s.RGBA(255, 255, 255, 0.95)
		}
	}
	return unplayed, played
}

func chorusSegHovered(pointer, sx, ex float32) bool {
	if pointer < 0 {
		return false
	}
	if ex > sx {
		return pointer >= sx-chorusSnapPixels && pointer <= ex+chorusSnapPixels
	}
	return float32(math.Abs(float64(pointer-sx))) <= chorusSnapPixels
}

// drawChorusMarkers paints the flush-bottom micro-waveform across each chorus
// segment together with flush-bottom start/end anchor dots. Hovering lifts and
// brightens the waveform; snapping enlarges and highlights the boundary dot
// with a subtle adaptive glow.
func (b *Progress) drawChorusMarkers(p *ui.Painter, r ui.Rect, segs []model.ChorusSegment, dur time.Duration, played, pointer float32, snap chorusSnap) {
	const (
		barW   = float32(2)
		step   = float32(4.5)
		dotGap = float32(5)
	)
	baseY := r.Y + r.H
	splitX := r.X + played
	paintSplit := func(rect ui.Rect, radius float32, unplayedCol, playedCol s.Color) {
		if splitX > r.X {
			p.Clip(ui.Rect{X: r.X, Y: r.Y, W: splitX - r.X, H: r.H}, 0, func() {
				p.Fill(rect, playedCol, radius)
			})
		}
		if splitX < r.X+r.W {
			p.Clip(ui.Rect{X: splitX, Y: r.Y, W: r.X + r.W - splitX, H: r.H}, 0, func() {
				p.Fill(rect, unplayedCol, radius)
			})
		}
	}

	paintDot := func(tx float32, hovered, snapped bool, unplayedCol, playedCol s.Color) {
		d := float32(5)
		if snapped {
			d = 8
		} else if hovered {
			d = 6
		}
		cx := r.X + tx
		cy := baseY - d/2
		if snapped {
			unplayedHi, playedHi := b.chorusColors(true)
			unplayedHi, playedHi = unplayedHi.Alpha(1), playedHi.Alpha(1)
			haloD := d + 4
			haloRect := ui.Rect{X: cx - haloD/2, Y: cy - haloD/2, W: haloD, H: haloD}
			paintSplit(haloRect, haloD/2, unplayedHi.Alpha(0.30), playedHi.Alpha(0.24))
			dotRect := ui.Rect{X: cx - d/2, Y: cy - d/2, W: d, H: d}
			paintSplit(dotRect, d/2, unplayedHi, playedHi)
			return
		}
		dotRect := ui.Rect{X: cx - d/2, Y: cy - d/2, W: d, H: d}
		paintSplit(dotRect, d/2, unplayedCol, playedCol)
	}

	for i, seg := range segs {
		if seg.Start <= 0 || seg.Start >= dur {
			continue
		}
		sx := r.W * float32(fractionOf(seg.Start, dur))
		ex := sx
		hasEnd := seg.End > seg.Start && seg.End < dur
		if hasEnd {
			ex = r.W * float32(fractionOf(seg.End, dur))
		}
		hovered := chorusSegHovered(pointer, sx, ex)
		unplayedCol, playedCol := b.chorusColors(hovered)

		minH, maxH := float32(3.0), float32(8.5)
		if hovered {
			minH, maxH = 4.0, 11.0
		}

		// Draw flush-bottom waveform bars between the start and end dots.
		type bar struct{ x, h float32 }
		var bars []bar
		if hasEnd {
			wsx, wex := sx+dotGap, ex-dotGap
			span := wex - wsx
			if span >= step {
				count := int(span/step) + 1
				if count < 2 {
					count = 2
				}
				actualStep := span / float32(count-1)
				for j := range count {
					u := float32(j) / float32(count-1)
					env := math.Pow(math.Sin(float64(u)*math.Pi), 0.6)
					ripple := 0.66 + 0.34*math.Abs(math.Sin(float64(j)*1.18+0.65))
					bh := minH + (maxH-minH)*float32(env*ripple)
					bx := r.X + wsx + float32(j)*actualStep - barW/2
					bars = append(bars, bar{x: bx, h: bh})
				}
			}
		}

		if len(bars) > 0 {
			paintBars := func(col s.Color) {
				for _, br := range bars {
					p.Fill(ui.Rect{X: br.x, Y: baseY - br.h, W: barW, H: br.h}, col, barW/2)
				}
			}
			if splitX > r.X {
				p.Clip(ui.Rect{X: r.X, Y: r.Y, W: splitX - r.X, H: r.H}, 0, func() { paintBars(playedCol) })
			}
			if splitX < r.X+r.W {
				p.Clip(ui.Rect{X: splitX, Y: r.Y, W: r.X + r.W - splitX, H: r.H}, 0, func() { paintBars(unplayedCol) })
			}
		}

		paintDot(sx, hovered, snap.kind == chorusSnapStart && snap.segIdx == i, unplayedCol, playedCol)
		if hasEnd {
			paintDot(ex, hovered, snap.kind == chorusSnapEnd && snap.segIdx == i, unplayedCol, playedCol)
		}
	}
}

func formatTip(at time.Duration, lyric string, snapKind chorusSnapKind, inChorus, showTime bool) string {
	var badge string
	switch snapKind {
	case chorusSnapStart:
		badge = l10n.ChorusStart()
	case chorusSnapEnd:
		badge = l10n.ChorusEnd()
	default:
		if inChorus {
			badge = l10n.Chorus()
		}
	}
	if !showTime && lyric != "" {
		if badge != "" {
			return badge + " · " + lyric
		}
		return lyric
	}
	clock := l10n.Clock(at)
	if badge != "" {
		return clock + " · " + badge
	}
	return clock
}

// tip shows the lyric under the pointer while hovering, and switches to the
// scrubbed timestamp while pressed/dragging.
func (b *Progress) tip() {
	const (
		height   = 30
		gap      = 10
		room     = float32(280)
		overhang = float32(48)
	)
	shown := func() bool { return b.dragging.Get() || b.pointer.Get() >= 0 }
	last := ui.NewSignal[float32](0)
	lastDragging := ui.NewSignal(false)
	ui.Watch(func() [2]float32 {
		p := b.pointer.Get()
		d := float32(0)
		if b.dragging.Get() {
			d = 1
		}
		return [2]float32{p, d}
	}, func(cur, _ [2]float32) {
		dragging := cur[1] > 0
		if dragging || cur[0] >= 0 {
			lastDragging.Set(dragging)
		}
		if cur[0] >= 0 {
			last.Set(cur[0])
		}
	})

	var pillEl ui.Element
	pillW := ui.NewSignal[float32](0)

	tipText := func() string {
		dragging := lastDragging.Get()
		x := last.Get()
		w := b.size.Get().Width
		dur := b.pb.Duration().Get()
		var segs []model.ChorusSegment
		if b.look.Chorus != nil {
			segs = b.look.Chorus()
		}
		snap := chorusEdgeNear(segs, x, w, dur)
		if dragging {
			at := b.pb.Position().Get()
			return formatTip(at, "", snap.kind, inChorusAt(segs, at), true)
		}
		at := timeAtWidth(x, w, dur)
		if snap.kind != chorusSnapNone {
			at = snap.at
		}
		lyric := ""
		if b.look.LyricAt != nil {
			lyric = b.look.LyricAt(at)
		}
		return formatTip(at, lyric, snap.kind, inChorusAt(segs, at), false)
	}

	tipPose := func() s.Transform {
		dragging := lastDragging.Get()
		x := last.Get()
		w := b.size.Get().Width
		dur := b.pb.Duration().Get()
		cx := x
		if dragging {
			cx = w * float32(fractionOf(b.pb.Position().Get(), dur))
		} else {
			var segs []model.ChorusSegment
			if b.look.Chorus != nil {
				segs = b.look.Chorus()
			}
			if snap := chorusEdgeNear(segs, x, w, dur); snap.kind != chorusSnapNone {
				cx = snap.x
			}
		}
		pw := min(pillW.Get(), room)
		if pw > 0 && w > 0 {
			minCenter := pw/2 - overhang
			maxCenter := w - pw/2 + overhang
			if minCenter <= maxCenter {
				cx = min(max(cx, minCenter), maxCenter)
			} else {
				cx = w / 2
			}
		}
		return s.Transform{X: cx - room/2}
	}

	ui.Row().IgnoreInput(true).AccessHidden(true).Style(
		s.Position(s.Absolute), s.Top(-height-gap), s.Left(0), s.Width(room), s.Justify(s.Center),
		ui.LivePose(tipPose),
		s.Opacity(0), s.When(shown, s.Opacity(1)),
		ui.Animate(&ui.Transition{Opacity: true, Animation: theme.Curve(140*time.Millisecond, theme.EaseOut)}),
	).Children(func() {
		ui.Row().Ref(&pillEl).Style(
			s.Height(height), s.PaddingX(14), s.Radius(15), s.MaxWidth(room), s.Align(s.Center), b.look.Tip,
		).Children(func() {
			ps := pillEl.Size()
			ui.Watch(func() float32 { return ps.Get().Width }, func(w, _ float32) { pillW.Set(w) })
			ui.Text(tipText).Style(s.MinWidth(0), theme.Text(12, 700, theme.Body), theme.Digits, s.TextColor(theme.Ink))
		})
	})
}

func fractionOf(position, duration time.Duration) float64 {
	if duration <= 0 {
		return 0
	}
	return min(float64(position)/float64(duration), 1)
}

// Repaint paints it anew, for what Over draws.
func (b *Progress) Repaint() { b.el.Repaint() }
