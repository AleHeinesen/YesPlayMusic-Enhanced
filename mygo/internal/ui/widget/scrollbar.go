package widget

import (
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/qier222/YesPlayMusic/mygo/internal/ui/theme"
)

type scrollbarStyle struct {
	width           float32
	rightInset      float32
	arrowH          float32
	arrowHalfW      float32
	arrowHalfH      float32
	arrowAlpha      float32
	arrowHoverAlpha float32
	arrowPressAlpha float32
	arrowHoverBg    float32
	arrowPressBg    float32
	minThumbH       float32
	stepPx          float32
	gap             float32
	thumbW          float32
	thumbHoverW     float32
	thumbDragW      float32
	thumbAlpha      float32
	thumbHoverAlpha float32
	thumbDragAlpha  float32
	trackHoverAlpha float32
}

var (
	defaultScrollbarStyle = scrollbarStyle{
		width:           14,
		rightInset:      4,
		arrowH:          18,
		arrowHalfW:      4,
		arrowHalfH:      2.6,
		arrowAlpha:      0.36,
		arrowHoverAlpha: 0.68,
		arrowPressAlpha: 0.88,
		arrowHoverBg:    0.08,
		arrowPressBg:    0.14,
		minThumbH:       32,
		stepPx:          200,
		gap:             2,
		thumbW:          6,
		thumbHoverW:     8,
		thumbDragW:      8,
		thumbAlpha:      0.24,
		thumbHoverAlpha: 0.44,
		thumbDragAlpha:  0.62,
		trackHoverAlpha: 0.06,
	}
	slimScrollbarStyle = scrollbarStyle{
		width:           10,
		rightInset:      0,
		arrowH:          13,
		arrowHalfW:      2.8,
		arrowHalfH:      1.9,
		arrowAlpha:      0.20,
		arrowHoverAlpha: 0.62,
		arrowPressAlpha: 0.86,
		arrowHoverBg:    0.08,
		arrowPressBg:    0.14,
		minThumbH:       26,
		stepPx:          195,
		gap:             1,
		thumbW:          3.5,
		thumbHoverW:     5,
		thumbDragW:      5.5,
		thumbAlpha:      0.18,
		thumbHoverAlpha: 0.42,
		thumbDragAlpha:  0.64,
		trackHoverAlpha: 0.05,
	}
)

// VerticalScrollbar draws an interactive web-style vertical scrollbar with
// clickable/holdable up and down arrow buttons, a clickable track, and a
// draggable thumb bound to scroll. It hides automatically when the content
// does not overflow vertically.
func VerticalScrollbar(scroll *ui.ScrollState, topInset, bottomInset float32) {
	verticalScrollbar(scroll, topInset, bottomInset, defaultScrollbarStyle)
}

// SlimVerticalScrollbar draws a more restrained, narrower variant of
// VerticalScrollbar suited for compact panels such as the Now Playing queue:
// quieter at rest while keeping the same clickable/holdable arrows, track
// jumping, and thumb dragging.
func SlimVerticalScrollbar(scroll *ui.ScrollState, topInset, bottomInset float32) {
	verticalScrollbar(scroll, topInset, bottomInset, slimScrollbarStyle)
}

func verticalScrollbar(scroll *ui.ScrollState, topInset, bottomInset float32, st scrollbarStyle) {
	if scroll == nil {
		return
	}
	ui.Show(func() bool { return scroll.MaxY() > 1 }, func() {
		ui.Column().Style(
			s.Position(s.Absolute),
			s.Right(st.rightInset),
			s.Top(topInset),
			s.Bottom(bottomInset),
			s.Width(st.width),
			s.Align(s.Center),
			s.Gap(st.gap),
		).Children(func() {
			scrollbarArrow(scroll, -st.stepPx, true, st)
			scrollbarTrack(scroll, st)
			scrollbarArrow(scroll, st.stepPx, false, st)
		})
	})
}

func scrollbarArrow(scroll *ui.ScrollState, delta float32, up bool, st scrollbarStyle) {
	hovered := ui.NewSignal(false)
	pressed := ui.NewSignal(false)

	var mu sync.Mutex
	var stopCh chan struct{}
	stopRepeat := func() {
		mu.Lock()
		if stopCh != nil {
			close(stopCh)
			stopCh = nil
		}
		mu.Unlock()
	}

	stepOnce := func() {
		maxY := ui.Untrack(scroll.MaxY)
		if maxY <= 0 {
			return
		}
		cur := ui.Untrack(scroll.Y)
		next := min(max(cur+delta, 0), maxY)
		scroll.ScrollTo(0, next, ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut})
	}

	var el ui.Element
	el = ui.Box().AccessHidden(true).Style(
		s.Width(st.width),
		s.Height(st.arrowH),
		s.Radius(3),
		s.Cursor(s.CursorPointer),
		s.NoShrink(true),
	).OnHover(func(in bool) {
		hovered.Set(in)
		el.Repaint()
	}).OnPointer(func(e ui.PointerEvent) {
		if e.Button != 0 {
			return
		}
		switch e.Kind {
		case ui.PointerPress:
			pressed.Set(true)
			el.Repaint()
			stepOnce()
			stopRepeat()
			ch := make(chan struct{})
			mu.Lock()
			stopCh = ch
			mu.Unlock()
			win := ui.Current()
			go func() {
				select {
				case <-time.After(280 * time.Millisecond):
				case <-ch:
					return
				}
				tick := time.NewTicker(70 * time.Millisecond)
				defer tick.Stop()
				for {
					select {
					case <-tick.C:
						win.Post(stepOnce)
					case <-ch:
						return
					}
				}
			}()
		case ui.PointerRelease, ui.PointerCancel:
			pressed.Set(false)
			stopRepeat()
			el.Repaint()
		}
	}).Draw(func(p *ui.Painter, b ui.Rect) {
		alpha := st.arrowAlpha
		if ui.Untrack(pressed.Get) {
			alpha = st.arrowPressAlpha
			p.Fill(b, theme.White.Alpha(st.arrowPressBg), 3)
		} else if ui.Untrack(hovered.Get) {
			alpha = st.arrowHoverAlpha
			p.Fill(b, theme.White.Alpha(st.arrowHoverBg), 3)
		}
		cx := b.X + b.W/2
		cy := b.Y + b.H/2
		col := theme.White.Alpha(alpha)
		var arrow ui.Path
		if up {
			arrow.MoveTo(cx, cy-st.arrowHalfH)
			arrow.LineTo(cx+st.arrowHalfW, cy+st.arrowHalfH)
			arrow.LineTo(cx-st.arrowHalfW, cy+st.arrowHalfH)
		} else {
			arrow.MoveTo(cx, cy+st.arrowHalfH)
			arrow.LineTo(cx+st.arrowHalfW, cy-st.arrowHalfH)
			arrow.LineTo(cx-st.arrowHalfW, cy-st.arrowHalfH)
		}
		arrow.Close()
		p.FillPath(&arrow, col)
	})
}

func scrollbarTrack(scroll *ui.ScrollState, st scrollbarStyle) {
	hovered := false
	dragging := false
	grabOffset := float32(0)
	trackH := float32(0)

	thumbMetrics := func(h float32) (top, th float32) {
		maxY := ui.Untrack(scroll.MaxY)
		if maxY <= 0 || h <= 0 {
			return 0, h
		}
		// Approximate viewport height from the track height + arrow buttons.
		viewH := h + 2*st.arrowH + 2*st.gap
		ratio := viewH / (viewH + maxY)
		th = max(st.minThumbH, min(h, h*ratio))
		frac := min(max(ui.Untrack(scroll.Y)/maxY, 0), 1)
		top = frac * (h - th)
		return top, th
	}

	var el ui.Element
	el = ui.Box().AccessHidden(true).Style(
		s.Grow(1),
		s.MinHeight(40),
		s.Width(st.width),
		s.Radius(st.width/2),
		s.Cursor(s.CursorPointer),
	).OnHover(func(in bool) {
		hovered = in
		el.Repaint()
	}).OnPointer(func(e ui.PointerEvent) {
		if e.Button != 0 {
			return
		}
		h := trackH
		if h <= 0 {
			return
		}
		maxY := ui.Untrack(scroll.MaxY)
		if maxY <= 0 {
			return
		}
		switch e.Kind {
		case ui.PointerPress:
			top, th := thumbMetrics(h)
			if e.Y >= top && e.Y <= top+th {
				// Grabbed the thumb directly: preserve cursor offset on thumb.
				dragging = true
				grabOffset = e.Y - top
			} else {
				// Clicked on empty track: jump thumb center to click point and allow immediate drag.
				dragging = true
				grabOffset = th / 2
				avail := h - th
				if avail > 0 {
					frac := min(max((e.Y-grabOffset)/avail, 0), 1)
					scroll.ScrollTo(0, frac*maxY, ui.Animation{Duration: 150 * time.Millisecond, Ease: ui.EaseOut})
				}
			}
			el.Repaint()
		case ui.PointerMove:
			if !dragging {
				return
			}
			_, th := thumbMetrics(h)
			avail := h - th
			if avail > 0 {
				frac := min(max((e.Y-grabOffset)/avail, 0), 1)
				scroll.ScrollTo(0, frac*maxY)
			}
			el.Repaint()
		case ui.PointerRelease, ui.PointerCancel:
			if dragging {
				dragging = false
				el.Repaint()
			}
		}
	}).Draw(func(p *ui.Painter, b ui.Rect) {
		trackH = b.H
		if b.H <= 0 || ui.Untrack(scroll.MaxY) <= 0 {
			return
		}
		if hovered || dragging {
			inset := max((b.W-st.thumbDragW)/2-1, 1)
			p.Fill(ui.Rect{X: b.X + inset, Y: b.Y, W: b.W - 2*inset, H: b.H}, theme.White.Alpha(st.trackHoverAlpha), (b.W-2*inset)/2)
		}
		top, th := thumbMetrics(b.H)
		alpha := st.thumbAlpha
		thumbW := st.thumbW
		if dragging {
			alpha = st.thumbDragAlpha
			thumbW = st.thumbDragW
		} else if hovered {
			alpha = st.thumbHoverAlpha
			thumbW = st.thumbHoverW
		}
		x := b.X + (b.W-thumbW)/2
		p.Fill(ui.Rect{X: x, Y: b.Y + top, W: thumbW, H: th}, theme.White.Alpha(alpha), thumbW/2)
	})

	ui.Watch(func() [2]float32 { return [2]float32{scroll.Y(), scroll.MaxY()} }, func([2]float32, [2]float32) {
		el.Repaint()
	})
}
