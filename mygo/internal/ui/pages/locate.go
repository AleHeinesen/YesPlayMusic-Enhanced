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

// inlineLocateButton renders a compact circular crosshair button inline inside
// a fixed list toolbar or header row whenever the currently playing song is
// present in that list, avoiding any overlap with track durations or handles.
func inlineLocateButton(show func() bool, size float32, click func()) {
	ui.Show(show, func() {
		ui.ButtonBase().Label(l10n.ActionLocateCurrent()).OnClick(click).Group().Style(
			s.NoShrink(true),
			widget.Press(0.92),
		).Children(func() {
			ui.Row().Style(
				s.Size(size), s.Radius(size/2), s.Align(s.Center), s.Justify(s.Center),
				s.Background(theme.White.Alpha(0.06)),
				s.GroupHover(s.Background(theme.White.Alpha(0.14))),
				s.BorderWidth(1), s.BorderColor(theme.White.Alpha(0.08)),
				s.GroupHover(s.BorderColor(theme.White.Alpha(0.16))),
				theme.FadeColors,
			).Children(func() {
				ui.Icon(assets.Icon("locate", 16)).Style(
					s.Size(16), s.TextColor(theme.Muted),
					s.GroupHover(s.TextColor(theme.Ink)), theme.FadeColors,
				)
			})
		})
	})
}
