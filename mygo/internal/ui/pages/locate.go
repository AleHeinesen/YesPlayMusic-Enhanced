package pages

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/assets"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/l10n"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/theme"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/widget"
)

var locateScrollAnim = theme.Curve(360*time.Millisecond, theme.EaseOutCubic)

// shouldAutoLocate reports whether a track list should jump straight to
// trackKey upon opening. It fires once per (listKey, trackKey) so manual
// browsing positions survive switching sidebar tabs back and forth while
// opening a playing list or advancing to a new track jumps directly to it.
func (p *Pages) shouldAutoLocate(listKey, trackKey string) bool {
	if p == nil || listKey == "" || trackKey == "" {
		return false
	}
	if p.autoLocated == nil {
		p.autoLocated = map[string]string{}
	}
	if p.autoLocated[listKey] == trackKey {
		return false
	}
	p.autoLocated[listKey] = trackKey
	return true
}

// markAutoLocated records that the user started playing trackKey directly
// inside listKey, so scrolling away and returning later keeps their browse
// offset until the active track changes.
func (p *Pages) markAutoLocated(listKey, trackKey string) {
	if p == nil || listKey == "" || trackKey == "" {
		return
	}
	if p.autoLocated == nil {
		p.autoLocated = map[string]string{}
	}
	p.autoLocated[listKey] = trackKey
}

func findTrackIndex(tracks []*model.Track, key string) int {
	if key == "" {
		return -1
	}
	for i, t := range tracks {
		if t != nil && t.Key() == key {
			return i
		}
	}
	return -1
}

// locateCurrentButton renders the floating circular crosshair button in the
// bottom-right corner of a track list whenever the currently playing song is
// present in that list.
func locateCurrentButton(show func() bool, rightInset, bottomInset float32, click func()) {
	ui.Show(show, func() {
		ui.ButtonBase().Label(l10n.ActionLocateCurrent()).OnClick(click).Group().Style(
			s.Position(s.Absolute), s.Right(rightInset), s.Bottom(bottomInset),
			widget.Press(0.93),
		).Children(func() {
			ui.Row().Style(
				s.Size(42), s.Radius(21), s.Align(s.Center), s.Justify(s.Center),
				s.Background(s.RGBA(38, 38, 44, 0.90)),
				s.GroupHover(s.Background(s.RGBA(56, 56, 64, 0.96))),
				s.BorderWidth(1), s.BorderColor(theme.White.Alpha(0.14)),
				s.Shadow(s.BoxShadow{Y: 6, Blur: 20, Spread: -2, Color: s.RGBA(0, 0, 0, 0.5)}),
				theme.FadeColors,
			).Children(func() {
				ui.Icon(assets.Icon("locate", 20)).Style(
					s.Size(20), s.TextColor(theme.White.Alpha(0.82)),
					s.GroupHover(s.TextColor(theme.Ink)), theme.FadeColors,
				)
			})
		})
	})
}
