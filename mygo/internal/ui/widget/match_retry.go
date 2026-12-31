package widget

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/qier222/YesPlayMusic/mygo/internal/app/online"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/l10n"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/theme"
)

// MatchRetries limits automatic retries to one per visible source and view.
// Disposing the notice cancels the timer, including on a track or tab change.
type MatchRetries map[string]bool

func (attempted MatchRetries) Notice(source string, issue online.MatchIssue, retry func()) {
	message := l10n.StateLoadFailed()
	if issue.Incomplete {
		message = l10n.MatchUnavailable()
	} else if issue.CheckOnly {
		message = l10n.MatchSecurityCheck()
	} else if issue.Verification {
		message = l10n.MatchSecurityVerification()
	} else if !issue.RetryAt.IsZero() {
		message = l10n.MatchRateLimited()
	}
	wait := time.Until(issue.RetryAt)
	auto := !issue.Verification && !issue.RetryAt.IsZero() && !attempted[source]
	remaining := ui.NewSignal(wait)
	if auto || wait > 0 {
		window := ui.Current()
		until := window.Now().Add(wait)
		var stop func()
		var tick func()
		tick = func() {
			left := until.Sub(window.Now())
			remaining.Set(left)
			if left > 0 {
				stop = window.After(min(time.Second, left), tick)
			} else if auto {
				attempted[source] = true
				retry()
			}
		}
		stop = window.After(min(time.Second, max(0, wait)), tick)
		ui.OnCleanup(func() { stop() })
	}
	ready := func() bool { return remaining.Get() <= 0 }
	ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
		ui.Text(message).Style(theme.Text(13, 600, theme.Body), s.TextColor(theme.Muted), s.SingleLine(false), s.MinWidth(0))
		ui.Show(func() bool { return !ready() }, func() {
			ui.Text(func() string {
				seconds := (remaining.Get() + time.Second - 1) / time.Second
				return l10n.Clock(seconds * time.Second)
			}).Style(theme.Text(12, 500, theme.Body), theme.Digits, s.TextColor(theme.Muted))
		})
		if auto {
			ui.Text(l10n.MatchRetryPending()).Style(theme.Text(12, 500, theme.Body), s.TextColor(theme.Muted))
		} else {
			Btn(l10n.ActionRetry(), "", BtnS, Secondary, ready, false, retry)
		}
	})
}
