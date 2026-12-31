package widget

import (
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/qier222/YesPlayMusic/mygo/internal/app/online"
	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/l10n"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/theme"
)

const qualityMenuWidth = 316

// QualityLook styles the audio quality switcher pill button for a player bar.
type QualityLook struct {
	MinWidth, MaxWidth float32
	Height, Radius     float32
	PadX               float32
	Box                s.Attr
	Rest, Hover        s.Color
	Text, Accent       s.Color
}

// QualitySection groups the audio quality tiers available from one plugin
// source for the currently playing track.
type QualitySection struct {
	Source       string
	SourceName   string
	TrackID      string
	Primary      bool
	Approximate  bool
	Incomplete   bool
	MatchSummary string
	MatchReason  string
	Options      []model.QualityOption
}

// QualityMenuState is the live state shown by the quality button and its popup.
type QualityMenuState struct {
	ShortLabel        string
	AlternateSource   bool
	AutoBestAvailable bool
	AutoBestActive    bool
	ActiveSource      string
	Tooltip           string
	Preferred         string
	PlayingSource     string
	PlayingOption     string
	PlayingSpec       string
	Spec              string
	FallbackLabel     string
	Loading           bool
	LoadingOthers     bool
	MatchIssue        online.MatchIssue
	Switching         bool
	Sections          []QualitySection
}

// QualityButton renders the player-bar quality pill button and attaches the
// upward quality selector popover menu to it.
func QualityButton(look QualityLook, state func() QualityMenuState, onOpen func(), onSelect func(source, trackID, qualityID string)) ui.Element {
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
	altSource := func() bool { return state().AlternateSource }
	btn := BarTip(ui.ButtonBase(), tip).Style(
		look.Box,
		s.MinWidth(look.MinWidth), s.MaxWidth(look.MaxWidth),
		s.Height(look.Height), s.Radius(look.Radius), s.PaddingX(look.PadX),
		s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center),
		s.Background(look.Rest), s.Hover(s.Background(look.Hover)), theme.FadeColors,
	).Group().Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(5), s.MinWidth(0)).Children(func() {
			ui.Show(altSource, func() {
				ui.Box().Style(s.Size(5), s.Radius(2.5), s.NoShrink(true), s.Background(look.Accent))
			})
			ui.Text(text).Style(
				s.MinWidth(0),
				theme.Text(12, 700, theme.Semi),
				s.TextColor(look.Text),
				s.When(switching, s.Opacity(0.55)),
				ui.Animate(&ui.Transition{Opacity: true, Animation: theme.Curve(160*time.Millisecond, ui.Linear)}),
				pressedIcon,
			)
		})
	})

	open := ui.NewSignal(false)
	menu := btn.MenuBase(open)
	menu.Popup(func(panel ui.Element) {
		if onOpen != nil {
			onOpen()
		}
		qualityMenuPanel(panel, menu, state, onOpen, onSelect)
	}, ui.Placement{Side: ui.SideTop, Align: s.End, Offset: 8, EdgeMargin: menuMargin})
	return btn
}

func qualityMenuPanel(panel ui.Element, menu *ui.MenuParts, state func() QualityMenuState, retry func(), onSelect func(source, trackID, qualityID string)) {
	place := ui.NewScrollState()
	size := ui.Current().Size()
	panel.Style(
		s.Width(qualityMenuWidth),
		s.MaxHeight(func() s.Length { return s.Length(min(size.Get().Height-2*menuMargin, 480)) }),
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
		attempted := MatchRetries{}
		ui.DynamicOn(func() online.MatchIssue { return state().MatchIssue }, func(issue online.MatchIssue) {
			if issue.Failed && retry != nil {
				ui.Column().Style(s.Padding(6, 14), s.Width(s.Fill)).Children(func() {
					attempted.Notice("", issue, retry)
				})
			}
		})
		MenuLine(menu.Separator())
		view := ui.ScrollView().TrackScroll(place).Style(s.Width(s.Fill), s.Shrink(1), s.MinHeight(0)).Children(func() {
			ui.Column().Style(s.Width(s.Fill)).Children(func() {
				// Rebuild rows reactively when dynamic per-track options or
				// alternate sources resolve, or when the selected quality changes.
				key := func() string {
					st := state()
					var b strings.Builder
					if st.AutoBestAvailable {
						b.WriteByte('A')
					}
					if st.AutoBestActive {
						b.WriteByte('1')
					}
					b.WriteByte('|')
					b.WriteString(st.ActiveSource)
					b.WriteByte('|')
					b.WriteString(st.Preferred)
					b.WriteByte('|')
					b.WriteString(st.PlayingSource)
					b.WriteByte('|')
					b.WriteString(st.PlayingOption)
					b.WriteByte('|')
					b.WriteString(st.PlayingSpec)
					for _, sec := range st.Sections {
						b.WriteString("||")
						b.WriteString(sec.Source)
						b.WriteByte(':')
						b.WriteString(sec.SourceName)
						b.WriteByte(':')
						b.WriteString(sec.TrackID)
						if sec.Primary {
							b.WriteByte('*')
						}
						if sec.Approximate {
							b.WriteByte('~')
							b.WriteString(sec.MatchReason)
						}
						b.WriteString(sec.MatchSummary)
						for _, o := range sec.Options {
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
							fmt.Fprintf(&b, ":%d:%d:%t:%d:%d", o.BitRate, o.Size, o.SizeVerified, o.SampleRate, o.BitDepth)
						}
					}
					return b.String()
				}
				ui.DynamicOn(key, func(string) {
					st := state()
					if st.AutoBestAvailable {
						qualityAutoBestRow(menu, st.AutoBestActive, onSelect)
						if len(st.Sections) > 0 {
							MenuLine(menu.Separator())
						}
					}
					multiSource := len(st.Sections) > 1
					for si, sec := range st.Sections {
						if si > 0 {
							MenuLine(menu.Separator())
						}
						if sec.SourceName != "" {
							qualitySourceHeader(sec, sec.Primary && multiSource)
						}
						lastGroup := ""
						for i, opt := range sec.Options {
							if opt.Group != "" && opt.Group != lastGroup {
								if i > 0 {
									MenuLine(menu.Separator())
								}
								qualityGroupHeader(opt.Group)
								lastGroup = opt.Group
							}
							qualityOptionRow(menu, sec, opt, st, multiSource, onSelect)
						}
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
			status := func() string {
				st := state()
				if st.Loading {
					return l10n.AudioQualityLoading()
				}
				if st.LoadingOthers {
					return l10n.AudioQualitySearchingSources()
				}
				return ""
			}
			ui.Show(func() bool { return status() != "" }, func() {
				ui.Text(status).Style(theme.Text(11, 500, theme.Body), s.TextColor(theme.Faint))
			})
		})
		ui.Show(func() bool { return state().Spec != "" }, func() {
			ui.Text(func() string { return l10n.AudioQualityCurrent(state().Spec) }).
				Style(s.Width(s.Fill), theme.Text(12, 500, theme.Body), s.SingleLine(false), s.MaxLines(2), s.TextColor(theme.Muted))
		})
		ui.Show(func() bool { return state().FallbackLabel != "" }, func() {
			ui.Text(func() string { return l10n.AudioQualityFallback(state().FallbackLabel) }).
				Style(theme.Text(11, 500, theme.Body), s.TextColor(theme.Accent))
		})
	})
}

func qualitySourceHeader(sec QualitySection, primary bool) {
	padBottom := float32(4)
	if sec.MatchSummary != "" {
		padBottom = 6
	}
	ui.Column().Style(s.Padding(8, 14, padBottom), s.Gap(3), s.NoShrink(true), s.Width(s.Fill)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(6), s.MinWidth(0)).Children(func() {
			ui.Text(sec.SourceName).Style(s.MinWidth(0), theme.Text(12, 700, theme.Semi), s.TextColor(theme.Muted))
			if primary {
				ui.Box().Style(
					s.NoShrink(true), s.Padding(1, 6), s.Radius(4),
					s.Background(s.RGBA(255, 255, 255, 0.08)),
				).Children(func() {
					ui.Text(l10n.AudioQualityCurrentSource()).Style(theme.Text(10, 600, theme.Semi), s.TextColor(theme.Faint))
				})
			}
			if sec.Approximate && !sec.Incomplete {
				ui.Box().Style(
					s.NoShrink(true), s.Padding(1, 6), s.Radius(4),
					s.Background(s.RGBA(245, 166, 35, 0.16)),
				).Children(func() {
					ui.Text(l10n.MatchApproximate()).Style(theme.Text(10, 600, theme.Semi), s.TextColor(s.RGB(245, 180, 70)))
				})
			}
		})
		if sec.MatchSummary != "" {
			ui.Text(sec.MatchSummary).Style(
				s.MinWidth(0), s.Width(s.Fill), s.SingleLine(false), s.MaxLines(3),
				theme.Text(11, 500, theme.Body), s.TextColor(theme.Faint),
			)
		}
		if sec.Approximate && sec.MatchReason != "" {
			color := theme.Muted
			if sec.Incomplete {
				color = s.RGB(245, 180, 70)
			}
			ui.Text(sec.MatchReason).Style(s.Width(s.Fill), s.SingleLine(false), s.MaxLines(2), theme.Text(11, 500, theme.Body), s.TextColor(color))
		}
	})
}

func qualityGroupHeader(title string) {
	ui.Box().Style(s.Padding(4, 16, 4), s.NoShrink(true)).Children(func() {
		ui.Text(title).Style(theme.Text(11, 700, theme.Semi), s.TextColor(theme.Faint))
	})
}

func qualityAutoBestRow(menu *ui.MenuParts, active bool, onSelect func(source, trackID, qualityID string)) {
	lit := s.Background(s.Hex("#232327"))
	item := menu.Item()
	item.OnClick(func() {
		if onSelect != nil {
			onSelect("", "", "auto")
		}
	})
	item.Label(l10n.AudioQualityAutoBest()).Style(
		s.Direction(s.Horizontal), s.Height(48), s.NoShrink(true),
		s.Margin(1, rowMargin), s.PaddingX(10), s.Radius(8), s.Align(s.Center), s.Gap(8),
		s.Background(theme.Clear(theme.Raised)), s.Focused(lit),
		ui.Animate(&ui.Transition{Colors: true, Animation: theme.Curve(80*time.Millisecond, ui.Linear)}),
	).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(l10n.AudioQualityAutoBest()).Style(s.MinWidth(0), theme.Text(14, 600, theme.Body), s.TextColor(theme.Ink))
			ui.Text(l10n.AudioQualityAutoBestDesc()).Style(theme.Text(11, 500, theme.Body), s.TextColor(theme.Muted))
		})
		if active {
			Icon("check", 16, theme.Accent).Style(s.NoShrink(true))
		}
	})
}

func qualityOptionRow(menu *ui.MenuParts, sec QualitySection, opt model.QualityOption, st QualityMenuState, multiSource bool, onSelect func(source, trackID, qualityID string)) {
	selected := !opt.Unavailable && !st.AutoBestActive && sec.Source == st.ActiveSource && opt.ID == st.Preferred
	playing := !opt.Unavailable && sec.Source == st.PlayingSource && opt.ID == st.PlayingOption
	sub := qualityOptionSubtitle(opt)
	if playing && st.PlayingSpec != "" {
		sub = st.PlayingSpec
	}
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
		src, tid, qid := sec.Source, sec.TrackID, opt.ID
		item.OnClick(func() {
			if onSelect != nil {
				onSelect(src, tid, qid)
			}
		})
	}
	accessLabel := opt.Label
	if multiSource && !sec.Primary && sec.SourceName != "" {
		accessLabel = opt.Label + " · " + sec.SourceName
	}
	item.Label(accessLabel).Style(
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
		case playing:
			ui.Box().Style(s.Size(6), s.Radius(3), s.NoShrink(true), s.Background(theme.Accent))
		}
	})
}

func qualityOptionSubtitle(opt model.QualityOption) string {
	var parts []string
	if opt.Description != "" {
		parts = append(parts, opt.Description)
	}
	if resolution := l10n.AudioResolution(opt.BitDepth, opt.SampleRate); resolution != "" {
		parts = append(parts, resolution)
	}
	if br := l10n.BitRate(opt.BitRate); br != "" && !strings.Contains(strings.ToLower(opt.Description), strings.ToLower(br)) {
		parts = append(parts, br)
	}
	if opt.Size > 0 {
		parts = append(parts, l10n.AudioSize(opt.Size, opt.SizeVerified))
	}
	return strings.Join(parts, " · ")
}
