package widget

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/qier222/YesPlayMusic/mygo/internal/ui/l10n"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/theme"
)

// CommentOrders remembers the selected order for each source in one pane.
// A new source starts with hot so it can advertise its own supported orders.
type CommentOrders map[string]*ui.Signal[string]

func (orders CommentOrders) For(source string) *ui.Signal[string] {
	if orders[source] == nil {
		orders[source] = ui.NewSignal("hot")
	}
	return orders[source]
}

// CommentReplyError leaves already visible replies in place while offering
// a manual retry of the failed page.
func CommentReplyError(failure *ui.Signal[error], color s.Color, retry func()) {
	ui.Dynamic(func() {
		if err := failure.Get(); err != nil {
			ui.Text(l10n.Why(err, l10n.CommentLoadFailed())).Style(s.Width(s.Fill), theme.Text(12, 500, theme.Body), s.TextColor(color))
			Btn(l10n.ActionRetry(), "", BtnS, Secondary, nil, false, retry)
		}
	})
}
