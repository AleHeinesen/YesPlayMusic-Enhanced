package pages

import (
	"testing"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
)

func TestAutoLocateGuardsManualBrowseAndReactsToTrackChange(t *testing.T) {
	p := &Pages{autoLocated: map[string]string{}}

	// First visit while track1 is playing -> auto-locate fires.
	if !p.shouldAutoLocate("detail/playlist/kg/1", "kg:t1") {
		t.Fatal("expected initial auto-locate for track 1")
	}
	// Returning while still on track1 (e.g. after manual scroll + tab switch) -> keep scroll.
	if p.shouldAutoLocate("detail/playlist/kg/1", "kg:t1") {
		t.Fatal("should not re-auto-locate for the same track")
	}
	// After track advances to track2 -> auto-locate fires again.
	if !p.shouldAutoLocate("detail/playlist/kg/1", "kg:t2") {
		t.Fatal("expected auto-locate after track changed to track 2")
	}
	// Clicking play directly on track3 marks it so leaving & returning keeps browse offset.
	p.markAutoLocated("detail/playlist/kg/1", "kg:t3")
	if p.shouldAutoLocate("detail/playlist/kg/1", "kg:t3") {
		t.Fatal("markAutoLocated should suppress redundant jump for track 3")
	}
}

func TestFindTrackAndSongRowIndices(t *testing.T) {
	t1 := &model.Track{Source: "kg", ID: "1", Title: "A"}
	t2 := &model.Track{Source: "kg", ID: "2", Title: "B"}
	if got := findTrackIndex([]*model.Track{t1, t2}, t2.Key()); got != 1 {
		t.Fatalf("findTrackIndex = %d, want 1", got)
	}
	if got := findTrackIndex([]*model.Track{t1, t2}, "kg:missing"); got != -1 {
		t.Fatalf("findTrackIndex(missing) = %d, want -1", got)
	}

	rows := []songRow{
		{section: section{title: "2026"}},
		{track: t1, index: 0},
		{section: section{title: "2025"}},
		{track: t2, index: 1},
	}
	if got := findSongRowIndex(rows, t2.Key()); got != 3 {
		t.Fatalf("findSongRowIndex = %d, want 3 (accounting for section headers)", got)
	}
}
