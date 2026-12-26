package widget

import (
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/l10n"
)

func TestOnLongPressFiresAfterHoldAndCancelsOnReleaseOrDrag(t *testing.T) {
	prev := LongPressDelay
	LongPressDelay = 40 * time.Millisecond
	t.Cleanup(func() { LongPressDelay = prev })

	fired := 0
	tt := ui.NewTester(func() {
		box := ui.Box().Style(s.Size(120))
		OnLongPress(box, func() { fired++ })
	}, 200, 200)
	defer tt.Close()

	// Short click (press + immediate release) must NOT trigger long press.
	tt.Press(ui.Point{X: 60, Y: 60}, 0)
	tt.Release(ui.Point{X: 60, Y: 60})
	time.Sleep(70 * time.Millisecond)
	tt.Frame()
	if fired != 0 {
		t.Fatalf("short click triggered long press: fired=%d", fired)
	}

	// Dragging past move threshold must cancel long press.
	tt.Press(ui.Point{X: 60, Y: 60}, 0)
	tt.MoveTo(ui.Point{X: 85, Y: 60})
	time.Sleep(70 * time.Millisecond)
	tt.Frame()
	tt.Release(ui.Point{X: 85, Y: 60})
	if fired != 0 {
		t.Fatalf("drag triggered long press: fired=%d", fired)
	}

	// Press and hold without moving must fire once.
	tt.Press(ui.Point{X: 60, Y: 60}, 0)
	time.Sleep(80 * time.Millisecond)
	tt.Frame()
	tt.Release(ui.Point{X: 60, Y: 60})
	if fired != 1 {
		t.Fatalf("long press fired=%d, want 1", fired)
	}
}

func TestChorusSnapAndRangeDetection(t *testing.T) {
	dur := 200 * time.Second
	w := float32(400) // 2px per second
	segs := []model.ChorusSegment{{Start: 50 * time.Second, End: 100 * time.Second}}
	if !inChorusAt(segs, 75*time.Second) {
		t.Fatal("expected 75s inside chorus")
	}
	if inChorusAt(segs, 30*time.Second) {
		t.Fatal("expected 30s outside chorus")
	}

	// Start tick is at x=100; end tick is at x=200.
	if snap := chorusEdgeNear(segs, 105, w, dur); snap.kind != chorusSnapStart || snap.at != 50*time.Second || snap.x != 100 {
		t.Fatalf("near start: got %+v, want start snap at 50s/100px", snap)
	}
	if snap := chorusEdgeNear(segs, 194, w, dur); snap.kind != chorusSnapEnd || snap.at != 100*time.Second || snap.x != 200 {
		t.Fatalf("near end: got %+v, want end snap at 100s/200px", snap)
	}
	if snap := chorusEdgeNear(segs, 150, w, dur); snap.kind != chorusSnapNone {
		t.Fatalf("mid-chorus: got %+v, want no snap", snap)
	}
	if snap := chorusEdgeNear(segs, 100+chorusSnapPixels+1, w, dur); snap.kind != chorusSnapNone {
		t.Fatalf("just outside snap radius: got %+v, want no snap", snap)
	}
}

func TestFormatTipHoverLyricAndPressTime(t *testing.T) {
	at := 84 * time.Second
	// Hovering over a lyric shows the lyric without time.
	if got := formatTip(at, "原来你是我最想留住的幸运", chorusSnapNone, false, false); got != "原来你是我最想留住的幸运" {
		t.Fatalf("hover lyric = %q", got)
	}
	// Hovering snapped to chorus start prefixes the chorus start label.
	if got := formatTip(at, "副歌第一句", chorusSnapStart, true, false); got != l10n.ChorusStart()+" · 副歌第一句" {
		t.Fatalf("hover chorus start lyric = %q", got)
	}
	// Hovering snapped to chorus end prefixes the chorus end label.
	if got := formatTip(at, "副歌最后一句", chorusSnapEnd, true, false); got != l10n.ChorusEnd()+" · 副歌最后一句" {
		t.Fatalf("hover chorus end lyric = %q", got)
	}
	// Hovering without lyrics falls back to timestamp.
	if got := formatTip(at, "", chorusSnapNone, false, false); got != l10n.Clock(at) {
		t.Fatalf("hover fallback = %q, want %q", got, l10n.Clock(at))
	}
	// Pressing/dragging always switches to timestamp (even if lyric exists).
	if got := formatTip(at, "should not show", chorusSnapStart, true, true); !strings.HasPrefix(got, l10n.Clock(at)) || !strings.Contains(got, l10n.ChorusStart()) {
		t.Fatalf("press chorus start = %q", got)
	}
	if got := formatTip(at, "should not show", chorusSnapEnd, true, true); !strings.HasPrefix(got, l10n.Clock(at)) || !strings.Contains(got, l10n.ChorusEnd()) {
		t.Fatalf("press chorus end = %q", got)
	}
	if got := formatTip(at, "should not show", chorusSnapNone, false, true); got != l10n.Clock(at) {
		t.Fatalf("press plain = %q, want %q", got, l10n.Clock(at))
	}
}
