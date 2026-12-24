package widget

import (
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/l10n"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/theme"
)

const qualityMenuWidth = 300

// QualityLook styles the audio quality switcher pill button for a player bar.
type QualityLook struct {
	MinWidth, MaxWidth float32
	Height, Radius     float32
	PadX               float32
	Box                s.Attr
	Rest, Hover        s.Color
	Text, Accent       s.Color
}

// QualityMenuState is the live state shown by the quality button and its popup.
type QualityMenuState struct {
	ShortLabel    string
	Tooltip       string
	Preferred     string
	Actual        string
	Spec          string
	FallbackLabel string
	Loading       bool
	Switching     bool
	Options       []model.QualityOption
}

// QualityButton renders the player-bar quality pill button and attaches the
// upward quality selector popover menu to it.
func QualityButton(look QualityLook, state func() QualityMenuState, onOpen func(), onSelect func(id string)) ui.Element {
	tip := func() string {
		if t := state().Tooltip; t != "" {
			return t
		}
		return l10n.AudioQuality()
	}
	text := func() string {
		if l := state().ShortLabel; l != "" {
			return l
		}
		return l10n.AudioQuality()
	}
	switching := func() bool { return state().Switching }
	btn := BarTip(ui.ButtonBase(), tip).Style(
		look.Box,
		s.MinWidth(look.MinWidth), s.MaxWidth(look.MaxWidth),
		s.Height(look.Height), s.Radius(look.Radius), s.PaddingX(look.PadX),
		s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center),
		s.Background(look.Rest), s.Hover(s.Background(look.Hover)), theme.FadeColors,
	).Group().Children(func() {
		ui.Text(text).Style(
			s.MinWidth(0),
			theme.Text(12, 700, theme.Semi),
			s.TextColor(look.Text),
			s.When(switching, s.Opacity(0.55)),
			ui.Animate(&ui.Transition{Opacity: true, Animation: theme.Curve(160*time.Millisecond, ui.Linear)}),
			pressedIcon,
		)
	})

	open := ui.NewSignal(false)
	menu := btn.MenuBase(open)
	menu.Popup(func(panel ui.Element) {
		if onOpen != nil {
			onOpen()
		}
		qualityMenuPanel(panel, menu, state, onSelect)
	}, ui.Placement{Side: ui.SideTop, Align: s.End, Offset: 8, EdgeMargin: menuMargin})
	return btn
}

func qualityMenuPanel(panel ui.Element, menu *ui.MenuParts, state func() QualityMenuState, onSelect func(id string)) {
	place := ui.NewScrollState()
	size := ui.Current().Size()
	panel.Style(
		s.Width(qualityMenuWidth),
		s.MaxHeight(func() s.Length { return s.Length(min(size.Get().Height-2*menuMargin, 460)) }),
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
		qualityHeader(state)
		MenuLine(menu.Separator())
		view := ui.ScrollView().TrackScroll(place).Style(s.Width(s.Fill), s.Shrink(1), s.MinHeight(0)).Children(func() {
			ui.Column().Style(s.Width(s.Fill)).Children(func() {
				// Rebuild rows reactively when dynamic per-track options resolve
				// or when the selected/actual quality changes.
				key := func() string {
					st := state()
					var b strings.Builder
					b.WriteString(st.Preferred)
					b.WriteByte('|')
					b.WriteString(st.Actual)
					for _, o := range st.Options {
						b.WriteByte(';')
						b.WriteString(o.ID)
						b.WriteByte(':')
						b.WriteString(o.Label)
						b.WriteByte(':')
						b.WriteString(o.Description)
						b.WriteByte(':')
						b.WriteString(o.Group)
						b.WriteByte(':')
						b.WriteString(o.Format)
						b.WriteByte(':')
						b.WriteString(o.Reason)
						if o.Unavailable {
							b.WriteByte('!')
						}
						fmt.Fprintf(&b, ":%d:%d:%d:%d", o.BitRate, o.Size, o.SampleRate, o.BitDepth)
					}
					return b.String()
				}
				ui.DynamicOn(key, func(string) {
					st := state()
					lastGroup := ""
					for i, opt := range st.Options {
						if opt.Group != "" && opt.Group != lastGroup {
							if i > 0 {
								MenuLine(menu.Separator())
							}
							qualityGroupHeader(opt.Group)
							lastGroup = opt.Group
						}
						qualityOptionRow(menu, opt, st.Preferred, st.Actual, onSelect)
					}
				})
			})
		})
		FadeEdges(view, place, 16)
	})
}

func qualityHeader(state func() QualityMenuState) {
	ui.Column().Style(s.Padding(8, 14, 10), s.Gap(4), s.NoShrink(true)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8)).Children(func() {
			ui.Text(l10n.AudioQuality()).Style(theme.Text(13, 700, theme.Semi), s.TextColor(theme.Ink))
			ui.Show(func() bool { return state().Loading }, func() {
				ui.Text(l10n.AudioQualityLoading()).Style(theme.Text(11, 500, theme.Body), s.TextColor(theme.Faint))
			})
		})
		ui.Show(func() bool { return state().Spec != "" }, func() {
			ui.Text(func() string { return l10n.AudioQualityCurrent(state().Spec) }).
				Style(theme.Text(12, 500, theme.Body), s.TextColor(theme.Muted))
		})
		ui.Show(func() bool { return state().FallbackLabel != "" }, func() {
			ui.Text(func() string { return l10n.AudioQualityFallback(state().FallbackLabel) }).
				Style(theme.Text(11, 500, theme.Body), s.TextColor(theme.Accent))
		})
	})
}

func qualityGroupHeader(title string) {
	ui.Box().Style(s.Padding(6, 16, 4), s.NoShrink(true)).Children(func() {
		ui.Text(title).Style(theme.Text(11, 700, theme.Semi), s.TextColor(theme.Faint))
	})
}

func qualityOptionRow(menu *ui.MenuParts, opt model.QualityOption, preferred, actual string, onSelect func(id string)) {
	selected := opt.ID == preferred
	activeFallback := !selected && actual != "" && opt.ID == actual
	sub := qualityOptionSubtitle(opt)
	rowHeight := float32(36)
	if sub != "" {
		rowHeight = 48
	}
	labelColor := theme.Ink
	subColor := theme.Muted
	if opt.Unavailable {
		labelColor = theme.Faint
		subColor = theme.Faint
	}
	lit := s.Background(s.Hex("#232327"))
	item := menu.Item()
	if opt.Unavailable {
		item.Disabled(true)
	} else {
		id := opt.ID
		item.OnClick(func() {
			if onSelect != nil {
				onSelect(id)
			}
		})
	}
	item.Label(opt.Label).Style(
		s.Direction(s.Horizontal), s.Height(rowHeight), s.NoShrink(true),
		s.Margin(1, rowMargin), s.PaddingX(10), s.Radius(8), s.Align(s.Center), s.Gap(8),
		s.Background(theme.Clear(theme.Raised)), s.Focused(lit),
		ui.Animate(&ui.Transition{Colors: true, Animation: theme.Curve(80*time.Millisecond, ui.Linear)}),
	).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(6), s.MinWidth(0)).Children(func() {
				ui.Text(opt.Label).Style(s.MinWidth(0), theme.Text(14, 600, theme.Body), s.TextColor(labelColor))
				if opt.Reason != "" {
					ui.Box().Style(
						s.NoShrink(true), s.Padding(1, 5), s.Radius(4),
						s.Background(s.RGBA(255, 255, 255, 0.08)),
					).Children(func() {
						ui.Text(opt.Reason).Style(theme.Text(10, 700, theme.Semi), s.TextColor(theme.Muted))
					})
				}
			})
			if sub != "" {
				ui.Text(sub).Style(theme.Text(11, 500, theme.Body), s.TextColor(subColor))
			}
		})
		switch {
		case selected:
			Icon("check", 16, theme.Accent).Style(s.NoShrink(true))
		case activeFallback:
			ui.Box().Style(s.Size(6), s.Radius(3), s.NoShrink(true), s.Background(theme.Accent))
		}
	})
}

func qualityOptionSubtitle(opt model.QualityOption) string {
	var parts []string
	if opt.Description != "" {
		parts = append(parts, opt.Description)
	}
	if opt.BitDepth > 0 && opt.SampleRate > 0 {
		parts = append(parts, fmt.Sprintf("%d-bit / %s", opt.BitDepth, l10n.SampleRate(opt.SampleRate)))
	} else if opt.SampleRate > 0 {
		parts = append(parts, l10n.SampleRate(opt.SampleRate))
	}
	if br := l10n.BitRate(opt.BitRate); br != "" && !strings.Contains(strings.ToLower(opt.Description), strings.ToLower(br)) {
		parts = append(parts, br)
	}
	if opt.Size > 0 {
		parts = append(parts, l10n.Bytes(opt.Size))
	}
	return strings.Join(parts, " · ")
}
