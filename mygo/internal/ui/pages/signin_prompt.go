package pages

import (
	"fmt"
	"maps"
	"math"
	"time"

	"github.com/skip2/go-qrcode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/qier222/YesPlayMusic/mygo/internal/app/plugins"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/l10n"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/theme"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/widget"
)

// SigningIn tells whether signInPrompt or webSignIn shows something.
func (p *Pages) SigningIn() bool {
	m := p.Plugins
	if m == nil {
		return false
	}
	m.Watch()
	return m.ActiveSignInPrompt() != nil || m.ActiveWebSignIn() != nil
}

// signInPrompt shows the code, method tabs, form fields, and words a plugin
// gives while it signs in, until it is done or the user closes it.
func (p *Pages) signInPrompt() {
	m := p.Plugins
	var (
		lastCtx string
		values  = map[string]string{}
		shown   = map[string]bool{}
	)
	ui.DynamicOn(func() *plugins.SignInPrompt {
		m.Watch()
		if m.ActiveWebSignIn() != nil {
			return nil
		}
		return m.ActiveSignInPrompt()
	}, func(r *plugins.SignInPrompt) {
		if r == nil {
			if m.ActiveWebSignIn() == nil {
				clear(values)
				clear(shown)
				lastCtx = ""
			}
			return
		}
		ctxKey := r.PluginID + "\x00" + r.ActiveGroup + "\x00" + r.ActiveTab
		if ctxKey != lastCtx {
			clear(values)
			clear(shown)
			lastCtx = ctxKey
		}
		for _, f := range r.Fields {
			if _, ok := values[f.Key]; !ok && f.Value != "" {
				values[f.Key] = f.Value
			}
		}

		interactive := len(r.Groups) > 0 || len(r.Tabs) > 0 || len(r.Fields) > 0 || len(r.Actions) > 0 || r.SubmitText != ""
		cardWidth := float32(380)
		if interactive {
			cardWidth = 468
		}
		closeIt := m.CancelSignIn
		send := func(ev plugins.SignInEvent) {
			ev.Values = maps.Clone(values)
			m.SendSignInEvent(r.PluginID, ev)
		}
		submit := func() {
			if r.Busy || r.SubmitText == "" {
				return
			}
			send(plugins.SignInEvent{Type: "submit"})
		}

		// A click beside the card does nothing: the sign-in goes on until
		// it is closed.
		ui.Box().Focusable().FocusRing(false).AutoFocus().OnShortcut(0, ui.KeyEscape, closeIt).OnClick(func() {}).Style(
			s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Bottom(0),
			s.Background(s.RGBA(0, 0, 0, 0.65)), s.Align(s.Center), s.Justify(s.Center),
		).Children(func() {
			ui.Column().OnClick(func() {}).Style(
				s.Width(cardWidth), s.Padding(28), s.Radius(24), s.Align(s.Center),
				s.Background(s.Hex("#1C1C1F")),
				s.Shadow(s.BoxShadow{Spread: 1, Inset: true, Color: s.RGBA(255, 255, 255, 0.08)}, s.BoxShadow{Y: 20, Blur: 56, Color: s.RGBA(0, 0, 0, 0.6)}),
				ui.Animate(&ui.Transition{Opacity: true, Pose: true, Animation: theme.Curve(180*time.Millisecond, theme.EaseOutCubic)}),
				s.Enter(s.Opacity(0), s.Scale(0.96)),
			).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
					ui.Text(l10n.SignInDialogTitle(r.PluginName)).Style(s.Grow(1), s.MinWidth(0), theme.Text(20, 700, theme.Semi), s.TextColor(theme.Ink))
					widget.IconButton("close", l10n.ActionCancel(), 32, closeIt)
				})

				// Platform switcher (for multi-platform plugins such as Lingaiyue).
				if len(r.Groups) > 1 {
					ui.Row().Style(
						s.Width(s.Fill), s.MarginTop(16), s.Padding(3), s.Radius(12), s.Gap(4),
						s.Background(s.RGBA(255, 255, 255, 0.06)),
					).Children(func() {
						for _, g := range r.Groups {
							opt := g
							active := opt.ID == r.ActiveGroup
							ui.ButtonBase().Label(opt.Label).AccessSelected(func() bool { return active }).OnClick(func() {
								if !active {
									send(plugins.SignInEvent{Type: "group", ID: opt.ID})
								}
							}).Group().Style(
								s.Grow(1), s.Height(32), s.Radius(9), s.Align(s.Center), s.Justify(s.Center),
								s.Background(s.RGBA(255, 255, 255, 0)),
								s.Hover(s.Background(s.RGBA(255, 255, 255, 0.08))),
								s.When(func() bool { return active }, s.Background(theme.White)),
								theme.FadeColors,
							).Children(func() {
								textColor := s.TextColor(theme.Muted)
								if active {
									textColor = s.TextColor(theme.Ground)
								}
								ui.Text(opt.Label).Style(theme.Text(13, 700, theme.Semi), textColor)
							})
						}
					})
				}

				// Login method tabs.
				if len(r.Tabs) > 1 {
					ui.Row().Style(s.Width(s.Fill), s.MarginTop(14), s.Gap(6), s.Wrap(true), s.Justify(s.Center)).Children(func() {
						for _, tb := range r.Tabs {
							opt := tb
							active := opt.ID == r.ActiveTab
							ui.ButtonBase().Label(opt.Label).AccessSelected(func() bool { return active }).OnClick(func() {
								if !active {
									send(plugins.SignInEvent{Type: "tab", ID: opt.ID})
								}
							}).Group().Style(
								s.Height(30), s.PaddingX(11), s.Radius(15), s.Align(s.Center), s.Justify(s.Center),
								s.Background(s.RGBA(255, 255, 255, 0.08)),
								s.Hover(s.Background(s.RGBA(255, 255, 255, 0.14))),
								s.When(func() bool { return active }, s.Background(theme.White)),
								theme.FadeColors,
							).Children(func() {
								textColor := s.TextColor(theme.White.Alpha(0.8))
								if active {
									textColor = s.TextColor(theme.Ground)
								}
								ui.Text(opt.Label).Style(theme.Text(12, 700, theme.Semi), textColor)
							})
						}
					})
				}

				// QR code area.
				if r.QR != "" {
					ui.Box().Style(s.MarginTop(22), s.Padding(12), s.Radius(16), s.Background(s.Hex("#FFFFFF"))).Children(func() {
						qrCode(r.QR)
					})
				}

				// Form fields.
				if len(r.Fields) > 0 {
					shownSig := ui.NewSignalFunc(maps.Clone(shown), nil)
					ui.Column().Style(s.Width(s.Fill), s.MarginTop(18), s.Gap(12)).Children(func() {
						for _, f := range r.Fields {
							fieldSpec := f
							signInFormField(fieldSpec, values, shown, shownSig, r.Busy, submit, func(actionID string) {
								send(plugins.SignInEvent{Type: "action", ID: actionID})
							})
						}
					})
				}

				// Status / helper text.
				text := r.Text
				if text == "" && !interactive {
					text = l10n.StateSigningIn()
				}
				if text != "" {
					align := s.Center
					if len(r.Fields) > 0 {
						align = s.Start
					}
					ui.Text(text).Style(
						s.Width(s.Fill), s.MarginTop(16),
						theme.Text(13, 500, theme.Body), s.TextColor(theme.Faint),
						s.SingleLine(false), s.MaxLines(4), s.TextAlign(align),
					)
				}

				// Inline error message.
				if r.Error != "" {
					ui.Box().Style(
						s.Width(s.Fill), s.MarginTop(12), s.Padding(10, 12), s.Radius(10),
						s.Background(s.RGBA(255, 86, 86, 0.14)),
					).Children(func() {
						ui.Text(r.Error).Style(
							s.Width(s.Fill), theme.Text(12, 600, theme.Body), s.TextColor(s.Hex("#FF7B7B")),
							s.SingleLine(false), s.MaxLines(4),
						)
					})
				}

				// Primary submit button & optional extra actions.
				if r.SubmitText != "" || len(r.Actions) > 0 {
					ui.Column().Style(s.Width(s.Fill), s.MarginTop(18), s.Gap(8)).Children(func() {
						if r.SubmitText != "" {
							label := r.SubmitText
							if r.Busy {
								label = l10n.StateSigningInShort()
							}
							ui.ButtonBase().Label(label).Disabled(func() bool { return r.Busy }).OnClick(submit).Style(
								s.Width(s.Fill), s.Height(42), s.Radius(21), s.Align(s.Center), s.Justify(s.Center),
								s.Background(theme.White), s.Hover(s.Background(theme.White.Alpha(0.9))),
								s.Disabled(s.Opacity(0.55)), widget.Press(0.98), theme.FadeColors,
							).Children(func() {
								ui.Text(label).Style(theme.Text(14, 700, theme.Semi), s.TextColor(theme.Ground))
							})
						}
						for _, act := range r.Actions {
							a := act
							signInActionButton(a, r.Busy, true, func() {
								send(plugins.SignInEvent{Type: "action", ID: a.ID})
							})
						}
					})
				}
			})
		})
	})
}

func signInFormField(
	f plugins.SignInField,
	values map[string]string,
	shown map[string]bool,
	shownSig *ui.Signal[map[string]bool],
	busy bool,
	submit func(),
	onAction func(string),
) {
	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		if f.Label != "" {
			ui.Text(f.Label).Style(theme.Text(12, 600, theme.Body), s.TextColor(theme.Muted))
		}
		text := ui.NewSignal(values[f.Key])
		ui.Watch(text.Get, func(v, _ string) { values[f.Key] = v })
		secret := f.Type == "password"
		height := float32(42)
		if f.Type == "multiline" {
			height = 64
		}
		ui.Row().Style(s.Width(s.Fill), s.MarginTop(6), s.Gap(8), s.Align(s.Center)).Children(func() {
			var field ui.Element
			widget.FieldShell(height, func() { field.Focus() }, func() {
				in := ui.TextInputBase(text).Placeholder(f.Placeholder).OnSubmit(submit)
				if secret {
					in = in.Password(func() bool { return !shownSig.Get()[f.Key] })
				}
				lbl := f.Label
				if lbl == "" {
					lbl = f.Placeholder
				}
				field = in.Label(lbl).Style(
					s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Align(s.Center),
					theme.Text(14, 500, theme.Body), theme.Field, s.TextColor(theme.Ink),
				)
				if secret {
					eye(func() bool { return shownSig.Get()[f.Key] }, func(on bool) {
						shown[f.Key] = on
						shownSig.Set(maps.Clone(shown))
					})
				}
			}).Style(s.Grow(1), s.MinWidth(0))

			if f.Action != nil {
				act := *f.Action
				signInActionButton(act, busy, false, func() { onAction(act.ID) })
			}
		})
	})
}

func signInActionButton(a plugins.SignInAction, busy, fullWidth bool, onClick func()) {
	remainSec := func() int {
		if a.CooldownEnds.IsZero() {
			return 0
		}
		d := time.Until(a.CooldownEnds)
		if d <= 0 {
			return 0
		}
		return int(math.Ceil(d.Seconds()))
	}
	left := ui.NewSignal(remainSec())
	if left.Peek() > 0 {
		stop := make(chan struct{})
		win := ui.Current()
		go func() {
			tick := time.NewTicker(time.Second)
			defer tick.Stop()
			for {
				select {
				case <-stop:
					return
				case <-tick.C:
					sec := remainSec()
					if win != nil {
						win.Post(func() { left.Set(sec) })
					}
					if sec <= 0 {
						return
					}
				}
			}
		}()
		ui.OnCleanup(func() { close(stop) })
	}
	disabled := func() bool { return busy || a.Disabled || left.Get() > 0 }
	label := func() string {
		if sec := left.Get(); sec > 0 {
			return fmt.Sprintf("%s (%ds)", a.Label, sec)
		}
		return a.Label
	}
	style := s.Of(
		s.Height(42), s.PaddingX(14), s.Radius(12), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		s.Background(s.RGBA(255, 255, 255, 0.12)), s.Hover(s.Background(s.RGBA(255, 255, 255, 0.18))),
		s.Disabled(s.Opacity(0.5)), widget.Press(0.97), theme.FadeColors,
	)
	if fullWidth {
		style = s.Of(
			s.Width(s.Fill), s.Height(38), s.PaddingX(14), s.Radius(19), s.Align(s.Center), s.Justify(s.Center),
			s.Background(s.RGBA(255, 255, 255, 0.1)), s.Hover(s.Background(s.RGBA(255, 255, 255, 0.16))),
			s.Disabled(s.Opacity(0.5)), widget.Press(0.98), theme.FadeColors,
		)
	}
	ui.ButtonBase().Label(label).Disabled(disabled).OnClick(func() {
		if !disabled() {
			onClick()
		}
	}).Style(style).Children(func() {
		ui.Text(label).Style(theme.Text(13, 600, theme.Semi), s.TextColor(theme.Ink))
	})
}

// qrCode draws data as a QR code 200 across, or says it can't.
func qrCode(data string) {
	q, err := qrcode.New(data, qrcode.Low)
	if err != nil {
		ui.Box().Style(s.Size(200), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Text(l10n.SignInQrFailed()).Style(theme.Text(13, 500, theme.Body), s.TextColor(theme.Faint))
		})
		return
	}
	q.DisableBorder = true
	ui.Image(ui.NewBitmap(q.Image(400))).Style(s.Size(200))
}
