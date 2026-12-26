package widget

import (
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/qier222/YesPlayMusic/mygo/internal/ui/assets"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/l10n"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/theme"
)

// ListSearchInput renders a compact rounded search pill for filtering song
// lists in place, with a live matched/total counter and a clear button.
func ListSearchInput(query *ui.Signal[string], placeholder string, matched, total func() int, attrs ...s.Attr) {
	field := ui.Row().Group()
	base := []s.Attr{
		s.Width(240), s.Height(36), s.PaddingX(14), s.Gap(8), s.Radius(18), s.Align(s.Center), s.NoShrink(true),
		s.Background(theme.White.Alpha(0.08)), s.GroupFocusWithin(s.Background(theme.White.Alpha(0.12))), theme.FadeColors,
	}
	field.Style(append(base, attrs...)...).Children(func() {
		Icon("search", 16, theme.Faint)
		ui.TextInputBase(query).Placeholder(placeholder).Label(placeholder).Style(
			s.Grow(1), s.MinWidth(0), theme.Text(14, 600, theme.Body), theme.Field, s.TextColor(theme.Ink),
		)
		if matched != nil && total != nil {
			ui.Show(func() bool { return strings.TrimSpace(query.Get()) != "" }, func() {
				ui.Text(func() string {
					return strconv.Itoa(matched()) + "/" + strconv.Itoa(total())
				}).Style(theme.Text(11, 600, theme.Body), theme.Digits, s.TextColor(theme.Faint), s.NoShrink(true))
			})
		}
		ui.Show(func() bool { return query.Get() != "" }, func() {
			ui.ButtonBase().Label(l10n.ActionClear()).OnClick(func() { query.Set("") }).Group().Children(func() {
				ui.Icon(assets.Icon("close", 16)).Style(
					s.Size(16), s.TextColor(theme.Faint), s.GroupHover(s.TextColor(theme.Ink)), theme.FadeColors,
				)
			})
		})
	})
}
