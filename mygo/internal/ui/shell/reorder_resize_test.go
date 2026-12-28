package shell_test

import (
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/qier222/YesPlayMusic/mygo/internal/ui/l10n"
)

// reorderTestSource answers with playlists that can be reordered.
const reorderTestSource = `
export function playlists() {
  return [
    { id: "a", name: "Alpha", mine: true, count: 2 },
    { id: "b", name: "Beta", mine: true, count: 2 },
    { id: "c", name: "Gamma", mine: true, count: 2 },
  ];
}
export function playlist({ id }) { return { id, name: id, mine: true, tracks: [] }; }
export function reorderPlaylists() {}
export function search() { return { tracks: [] }; }
`

// openReorderDialog opens the cloud playlist order dialog over the test
// source.
func openReorderDialog(t *testing.T) *window {
	t.Helper()
	w := withSource(t, reorderTestSource)
	w.library("playlists")
	w.until(func() bool { return w.HasText("Alpha") })
	if err := w.Click(l10n.MenuReorderPlaylists()); err != nil {
		t.Fatal(err)
	}
	w.step(300 * time.Millisecond)
	w.role(ui.RoleDialog, l10n.PlaylistReorderTitle())
	return w
}

func resizeGrip(t *testing.T, w *window) ui.Rect {
	t.Helper()
	a, ok := w.AccessByRole(ui.RoleSplitter, l10n.PlaylistReorderResize())
	if !ok {
		t.Fatal("no resize handle in the reorder dialog")
	}
	return a.Bounds
}

func roughly(a, b float32) bool { return math.Abs(float64(a-b)) <= 1 }

func TestReorderDialogIsDraggedBiggerFromItsCorner(t *testing.T) {
	w := openReorderDialog(t)
	before := w.role(ui.RoleDialog, l10n.PlaylistReorderTitle())
	grip := resizeGrip(t, w)
	from := ui.Point{X: grip.X + grip.W/2, Y: grip.Y + grip.H/2}
	w.Drag(from, ui.Point{X: from.X + 60, Y: from.Y + 70})
	w.step(300 * time.Millisecond)

	after := w.role(ui.RoleDialog, l10n.PlaylistReorderTitle())
	// The centered dialog grows on both sides, so the pointer's 60 and 70
	// change each side and the width and height by 120 and 140.
	if !roughly(after.W-before.W, 120) || !roughly(after.H-before.H, 140) {
		t.Errorf("the dialog changed from %v to %v", before, after)
	}
	if !roughly(after.X+after.W/2, before.X+before.W/2) || !roughly(after.Y+after.H/2, before.Y+before.H/2) {
		t.Errorf("the dialog is no longer centered: %v, was %v", after, before)
	}
	if a, _ := w.AccessByRole(ui.RoleSplitter, l10n.PlaylistReorderResize()); !roughly(float32(a.Now), after.W) {
		t.Errorf("the handle reports %v while the dialog is %v wide", a.Now, after.W)
	}
}

func TestReorderDialogIsDraggedByItsEdges(t *testing.T) {
	w := openReorderDialog(t)
	before := w.role(ui.RoleDialog, l10n.PlaylistReorderTitle())
	right := ui.Point{X: before.X + before.W - 3, Y: before.Y + before.H/2}
	w.Drag(right, ui.Point{X: right.X - 60, Y: right.Y})
	w.step(300 * time.Millisecond)
	after := w.role(ui.RoleDialog, l10n.PlaylistReorderTitle())
	if !roughly(after.W-before.W, -120) || !roughly(after.H, before.H) {
		t.Errorf("dragging the right edge changed %v to %v", before, after)
	}
	bottom := ui.Point{X: after.X + after.W/2, Y: after.Y + after.H - 3}
	w.Drag(bottom, ui.Point{X: bottom.X, Y: bottom.Y - 40})
	w.step(300 * time.Millisecond)
	after = w.role(ui.RoleDialog, l10n.PlaylistReorderTitle())
	if !roughly(after.H, before.H-80) || !roughly(after.W, before.W-120) {
		t.Errorf("dragging the bottom edge gave %v", after)
	}
}

func TestReorderDialogSizeStaysWithinTheWindow(t *testing.T) {
	w := openReorderDialog(t)
	grip := resizeGrip(t, w)
	from := ui.Point{X: grip.X + grip.W/2, Y: grip.Y + grip.H/2}
	w.Drag(from, ui.Point{X: from.X + 800, Y: from.Y + 800})
	w.step(300 * time.Millisecond)
	full := w.role(ui.RoleDialog, l10n.PlaylistReorderTitle())
	if !roughly(full.W, width-2*24) || !roughly(full.Y, 24) || !roughly(full.X, 24) {
		t.Errorf("dragging to the window's edge gave %v", full)
	}
	if full.Y+full.H > height-24+1 {
		t.Errorf("the dialog reaches %v high in a window of %v", full.Y+full.H, height)
	}
	w.Resize(1000, 700)
	w.step(300 * time.Millisecond)
	small := w.role(ui.RoleDialog, l10n.PlaylistReorderTitle())
	if !roughly(small.W, 1000-2*24) || small.X < 0 || small.Y < 0 ||
		small.X+small.W > 1000 || small.Y+small.H > 700 {
		t.Errorf("the dialog does not fit the smaller window: %v", small)
	}

	grip = resizeGrip(t, w)
	w.Drag(ui.Point{X: grip.X + grip.W/2, Y: grip.Y + grip.H/2}, ui.Point{X: -200, Y: -200})
	w.step(300 * time.Millisecond)
	least := w.role(ui.RoleDialog, l10n.PlaylistReorderTitle())
	if !roughly(least.W, 360) || !(least.H < small.H) {
		t.Errorf("dragging inwards gave %v", least)
	}
	if !w.HasText(l10n.PlaylistReorderSave()) || !w.HasText("Alpha") {
		t.Errorf("the dialog lost its content at its least size: %q", w.Texts())
	}
}

func TestReorderDialogRemembersItsSizeAndResizesByKeys(t *testing.T) {
	w := openReorderDialog(t)
	before := w.role(ui.RoleDialog, l10n.PlaylistReorderTitle())
	if err := w.Focus(l10n.PlaylistReorderResize()); err != nil {
		t.Fatal(err)
	}
	w.Key(0, ui.KeyLeft)
	w.Key(0, ui.KeyDown)
	w.step(100 * time.Millisecond)
	after := w.role(ui.RoleDialog, l10n.PlaylistReorderTitle())
	if !roughly(after.W, before.W-24) || !roughly(after.H, before.H-24) {
		t.Errorf("the arrow keys changed %v to %v", before, after)
	}
	w.Key(0, ui.KeyEscape)
	w.step(300 * time.Millisecond)
	if err := w.Click(l10n.MenuReorderPlaylists()); err != nil {
		t.Fatal(err)
	}
	w.step(300 * time.Millisecond)
	again := w.role(ui.RoleDialog, l10n.PlaylistReorderTitle())
	if !roughly(again.W, after.W) || !roughly(again.H, after.H) {
		t.Errorf("the dialog opened again at %v, was %v", again, after)
	}
}
