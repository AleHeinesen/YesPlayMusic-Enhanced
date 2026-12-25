package widget

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/qier222/YesPlayMusic/mygo/internal/app/playback"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/assets"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/l10n"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/theme"
)

type playModeOption struct {
	icon    string
	label   func() string
	shuffle bool
	repeat  playback.Repeat
}

var playModeOptions = []playModeOption{
	{icon: "repeat", label: l10n.RepeatAll, shuffle: false, repeat: playback.RepeatAll},
	{icon: "repeat-one", label: l10n.RepeatOne, shuffle: false, repeat: playback.RepeatOne},
	{icon: "shuffle", label: l10n.ActionShuffle, shuffle: true, repeat: playback.RepeatAll},
	{icon: "arrow-right", label: l10n.RepeatOff, shuffle: false, repeat: playback.RepeatOff},
}

// PlayModeState returns the icon, label, and tint for the unified play-mode
// button using the existing shuffle/repeat icon language.
func PlayModeState(pb *playback.Playback, on, off s.Color) SegmentState {
	if pb.Shuffle().Get() {
		return SegmentState{Icon: "shuffle", Label: l10n.ShuffleOn(), Color: on, On: true}
	}
	switch pb.Repeat().Get() {
	case playback.RepeatAll:
		return SegmentState{Icon: "repeat", Label: l10n.RepeatAll(), Color: on, On: true}
	case playback.RepeatOne:
		return SegmentState{Icon: "repeat-one", Label: l10n.RepeatOne(), Color: on, On: true}
	default:
		return SegmentState{Icon: "repeat", Label: l10n.RepeatOff(), Color: off}
	}
}

func playModeActive(pb *playback.Playback, opt playModeOption) bool {
	if opt.shuffle {
		return pb.Shuffle().Get()
	}
	return !pb.Shuffle().Get() && pb.Repeat().Get() == opt.repeat
}

// PlayModeButton renders a single player-bar button combining shuffle and
// repeat modes. Clicking it opens a compact upward menu to choose a mode
// directly instead of cycling blindly.
func PlayModeButton(pb *playback.Playback, look SegmentLook, on, off s.Color) ui.Element {
	state := func() SegmentState { return PlayModeState(pb, on, off) }
	btn := Segment(look, 24, nil, state)

	open := ui.NewSignal(false)
	menu := btn.MenuBase(open)
	menu.Popup(func(panel ui.Element) {
		panel.Style(
			s.MinWidth(176),
			s.PaddingY(menuPad), s.PaddingX(1), s.Radius(14), s.Background(s.Hex("#17171A")),
			s.Shadow(
				s.BoxShadow{Y: 12, Blur: 38, Color: s.RGBA(0, 0, 0, 0.5)},
				s.BoxShadow{Spread: 1, Inset: true, Color: s.RGBA(255, 255, 255, 0.08)},
			),
			ui.Animate(&ui.Transition{
				Opacity: true, Pose: true, Animation: theme.Curve(160*time.Millisecond, theme.EaseOutCubic),
			}),
			s.Enter(s.Opacity(0), s.Scale(0.96)), s.Exit(),
		)
		panel.Children(func() {
			for _, opt := range playModeOptions {
				opt := opt
				active := func() bool { return playModeActive(pb, opt) }
				label := opt.label()
				item := menu.Item()
				item.Label(label).OnClick(func() {
					pb.SetPlayMode(opt.shuffle, opt.repeat)
				})
				lit := s.Background(s.Hex("#232327"))
				item.Style(
					s.Width(s.Fill), s.Height(36), s.PaddingX(12), s.Gap(10), s.Align(s.Center),
					s.Background(theme.Clear(theme.Hover)), s.Hover(lit),
					s.Focused(lit), theme.FadeColors,
				).Children(func() {
					ui.Icon(assets.Icon(opt.icon, 16)).Style(
						s.Size(16), s.NoShrink(true),
						s.TextColor(theme.Muted), s.When(active, s.TextColor(theme.Accent)),
					)
					ui.Text(label).Style(
						s.Grow(1), s.MinWidth(0),
						theme.Text(13, 600, theme.Semi),
						s.TextColor(theme.Ink), s.When(active, s.TextColor(theme.Accent)),
					)
					ui.Box().Style(s.Size(16), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						ui.Show(active, func() {
							ui.Icon(assets.Icon("check", 16)).Style(s.Size(14), s.TextColor(theme.Accent))
						})
					})
				})
			}
		})
	}, ui.Placement{Side: ui.SideTop, Align: s.Center, Offset: 8, EdgeMargin: menuMargin})
	return btn
}
