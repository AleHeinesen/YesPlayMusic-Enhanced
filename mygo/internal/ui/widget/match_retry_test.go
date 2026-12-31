package widget

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/qier222/YesPlayMusic/mygo/internal/app/online"
)

func TestMatchRetryFollowsVisibleSourceAndStopsAfterOneAttempt(t *testing.T) {
	current := ui.NewSignal("dismissed")
	var calls []string
	w := ui.NewTester(func() {
		attempts := MatchRetries{}
		ui.DynamicOn(current.Get, func(source string) {
			attempts.Notice(source, online.MatchIssue{Failed: true, Verification: source == "verification", RetryAt: time.Now().Add(15 * time.Second)}, func() { calls = append(calls, source) })
		})
	}, 420, 180)
	defer w.Close()
	w.Advance(time.Second)
	current.Set("active")
	w.Advance(time.Second)
	w.Advance(13 * time.Second)
	if len(calls) != 0 {
		t.Fatalf("early or stale retry %v", calls)
	}
	w.Advance(3 * time.Second)
	if len(calls) != 1 || calls[0] != "active" {
		t.Fatalf("missing retry %v", calls)
	}
	for _, source := range []string{"verification", "active"} {
		current.Set(source)
		w.Advance(time.Millisecond)
		w.Advance(30 * time.Second)
		if len(calls) != 1 {
			t.Fatalf("unexpected retry %v", calls)
		}
	}
}

func TestSecurityCheckShowsRemainingTimeWithoutRetrying(t *testing.T) {
	called := false
	w := ui.NewTester(func() {
		MatchRetries{}.Notice("service", online.MatchIssue{Failed: true, Verification: true, CheckOnly: true, RetryAt: time.Now().Add(2 * time.Minute)}, func() { called = true })
	}, 420, 180)
	defer w.Close()
	if !w.HasExactText("2:00") {
		t.Errorf("missing initial wait %v", w.Texts())
	}
	w.Advance(65 * time.Second)
	if !w.HasExactText("0:55") {
		t.Errorf("clock did not advance %v", w.Texts())
	}
	w.Advance(time.Minute)
	if called || w.HasExactText("0:55") || w.HasExactText("0:00") {
		t.Errorf("incorrect recovery %v %v", called, w.Texts())
	}
}
