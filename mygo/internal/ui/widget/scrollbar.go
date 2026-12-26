package widget

import (
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/qier222/YesPlayMusic/mygo/internal/ui/theme"
)

const (
	scrollbarWidth     = 14
	scrollbarArrowH    = 18
	scrollbarMinThumbH = 32
	scrollbarStepPx    = 200
)

// VerticalScrollbar draws an interactive web-style vertical scrollbar with
// clickable/holdable up and down arrow buttons, a clickable track, and a
// draggable thumb bound to scroll. It hides automatically when the content
// does not overflow vertically.
func VerticalScrollbar(scroll *ui.ScrollState, topInset, bottomInset float32) {
	if scroll == nil {
		return
	}
	ui.Show(func() bool { return scroll.MaxY() > 1 }, func() {
		ui.Column().Style(
			s.Position(s.Absolute),
			s.Right(4),
			s.Top(topInset),
			s.Bottom(bottomInset),
			s.Width(scrollbarWidth),
			s.Align(s.Center),
			s.Gap(2),
		).Children(func() {
			scrollbarArrow(scroll, -scrollbarStepPx, true)
			scrollbarTrack(scroll)
			scrollbarArrow(scroll, scrollbarStepPx, false)
		})
	})
}

func scrollbarArrow(scroll *ui.ScrollState, delta float32, up bool) {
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
		s.Width(scrollbarWidth),
		s.Height(scrollbarArrowH),
		s.Radius(4),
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
		alpha := float32(0.36)
		if ui.Untrack(pressed.Get) {
			alpha = 0.88
			p.Fill(b, theme.White.Alpha(0.14), 4)
		} else if ui.Untrack(hovered.Get) {
			alpha = 0.68
			p.Fill(b, theme.White.Alpha(0.08), 4)
		}
		cx := b.X + b.W/2
		cy := b.Y + b.H/2
		col := theme.White.Alpha(alpha)
		var arrow ui.Path
		if up {
			arrow.MoveTo(cx, cy-2.8)
			arrow.LineTo(cx+4, cy+2.4)
			arrow.LineTo(cx-4, cy+2.4)
		} else {
			arrow.MoveTo(cx, cy+2.8)
			arrow.LineTo(cx+4, cy-2.4)
			arrow.LineTo(cx-4, cy-2.4)
		}
		arrow.Close()
		p.FillPath(&arrow, col)
	})
}

func scrollbarTrack(scroll *ui.ScrollState) {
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
		viewH := h + 2*scrollbarArrowH + 4
		ratio := viewH / (viewH + maxY)
		th = max(scrollbarMinThumbH, min(h, h*ratio))
		frac := min(max(ui.Untrack(scroll.Y)/maxY, 0), 1)
		top = frac * (h - th)
		return top, th
	}

	var el ui.Element
	el = ui.Box().AccessHidden(true).Style(
		s.Grow(1),
		s.MinHeight(40),
		s.Width(scrollbarWidth),
		s.Radius(7),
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
			p.Fill(ui.Rect{X: b.X + 3, Y: b.Y, W: b.W - 6, H: b.H}, theme.White.Alpha(0.06), 4)
		}
		top, th := thumbMetrics(b.H)
		alpha := float32(0.24)
		thumbW := float32(6)
		if dragging {
			alpha = 0.62
			thumbW = 8
		} else if hovered {
			alpha = 0.44
			thumbW = 8
		}
		x := b.X + (b.W-thumbW)/2
		p.Fill(ui.Rect{X: x, Y: b.Y + top, W: thumbW, H: th}, theme.White.Alpha(alpha), thumbW/2)
	})

	ui.Watch(func() [2]float32 { return [2]float32{scroll.Y(), scroll.MaxY()} }, func([2]float32, [2]float32) {
		el.Repaint()
	})
}
