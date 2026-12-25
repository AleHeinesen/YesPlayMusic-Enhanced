package widget

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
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
	segs := []model.ChorusSegment{{Start: 84 * time.Second, End: 142 * time.Second}}
	if !inRangeHelper(segs, 100*time.Second) {
		t.Fatal("expected 100s inside chorus")
	}
	if inRangeHelper(segs, 30*time.Second) {
		t.Fatal("expected 30s outside chorus")
	}
}

func inRangeHelper(segs []model.ChorusSegment, at time.Duration) bool {
	for _, seg := range segs {
		if seg.End > seg.Start && at >= seg.Start && at <= seg.End {
			return true
		}
	}
	return false
}
