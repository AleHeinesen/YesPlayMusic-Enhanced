package pages

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/l10n"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/theme"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/widget"
)

type shareState struct {
	open  *ui.Signal[bool]
	track *ui.Signal[*model.Track]
}

func newShareState() *shareState {
	return &shareState{
		open:  ui.NewSignal(false),
		track: ui.NewSignalFunc[*model.Track](nil, nil),
	}
}

func (st *shareState) showQR(t *model.Track) {
	st.track.Set(t)
	st.open.Set(true)
}

func (p *Pages) shareCoverFor(t *model.Track) string {
	if t == nil {
		return ""
	}
	if t.Cover != "" {
		return t.Cover
	}
	if p.Content != nil {
		return ui.Untrack(func() string { return p.Content.CoverOf(t) })
	}
	return ""
}

func (p *Pages) saveShareCard(t *model.Track) {
	if t == nil || p.SaveShareCard == nil {
		return
	}
	p.SaveShareCard(t, p.shareCoverFor(t), func(savedPath string, err error) {
		if err != nil {
			p.Notify(l10n.Why(err, l10n.ShareCardFailed()))
			return
		}
		if savedPath != "" {
			p.Notify(l10n.ShareCardSaved(savedPath))
		}
	})
}

func (p *Pages) shareEntry(t *model.Track) menuEntry {
	link := model.TrackShareURL(t)
	text := model.TrackShareText(t)
	var sub []menuEntry
	if link != "" && p.Copy != nil {
		sub = append(sub, menuEntry{
			icon:  "compass",
			label: l10n.ShareCopyLink(),
			do: func() {
				p.Copy(link)
				p.Notify(l10n.ShareLinkCopied())
			},
		})
	}
	if text != "" && p.Copy != nil {
		sub = append(sub, menuEntry{
			icon:  "edit",
			label: l10n.ShareCopyText(),
			do: func() {
				p.Copy(text)
				p.Notify(l10n.ShareTextCopied())
			},
		})
	}
	if link != "" {
		sub = append(sub, menuEntry{
			icon:  "grid",
			label: l10n.ShareQRCode(),
			do:    func() { p.share.showQR(t) },
		})
	}
	if p.SaveShareCard != nil {
		sub = append(sub, menuEntry{
			icon:  "music",
			label: l10n.ShareSaveCard(),
			do:    func() { p.saveShareCard(t) },
		})
	}
	if len(sub) == 0 {
		return menuEntry{}
	}
	return menuEntry{
		id:    "share",
		icon:  "broadcast",
		label: l10n.MenuShare(),
		sub:   sub,
	}
}

func (p *Pages) shareDialog() {
	st := p.share
	ui.DialogBase(st.open, func(backdrop, panel ui.Element) {
		t := ui.Untrack(st.track.Get)
		if t == nil {
			return
		}
		link := model.TrackShareURL(t)
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.6)))
		panel.Label(l10n.ShareQRDialogTitle()).Focusable().FocusRing(false).AutoFocus().Style(
			s.Width(380), s.Padding(30), s.Radius(28), s.Align(s.Center),
			s.Background(s.Hex("#1C1C1F")),
			s.Shadow(
				s.BoxShadow{Spread: 1, Inset: true, Color: s.RGBA(255, 255, 255, 0.08)},
				s.BoxShadow{Y: 20, Blur: 56, Color: s.RGBA(0, 0, 0, 0.6)},
			),
			ui.Animate(&ui.Transition{Opacity: true, Pose: true, Animation: theme.Curve(180*time.Millisecond, theme.EaseOutCubic)}),
			s.Enter(s.Opacity(0), s.Scale(0.96)), s.Exit(),
		)
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Text(l10n.ShareQRDialogTitle()).Style(theme.Text(18, 700, theme.Semi), s.TextColor(theme.Ink))
			widget.IconButton("close", l10n.ActionCancel(), 32, func() { st.open.Set(false) })
		})
		ui.Row().Style(s.MarginTop(16), s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
			widget.Cover(p.Artwork, p.shareCoverFor(t), 48, 8)
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
				ui.Text(t.Title).Style(theme.Text(15, 700, theme.Body), s.TextColor(theme.Ink))
				ui.Text(t.ArtistNames()).Style(theme.Text(12, 500, theme.Body), s.TextColor(theme.Muted))
			})
		})
		if link != "" {
			ui.Box().Style(s.MarginTop(20), s.Padding(14), s.Radius(16), s.Background(s.Hex("#FFFFFF"))).Children(func() {
				qrCode(link)
			})
		}
		ui.Text(l10n.ShareQRHint()).Style(
			s.MarginTop(14), theme.Text(12, 500, theme.Body), s.TextColor(theme.Faint),
			s.SingleLine(false), s.TextAlign(s.Center),
		)
		ui.Row().Style(s.MarginTop(20), s.Width(s.Fill), s.Gap(8)).Children(func() {
			if link != "" && p.Copy != nil {
				editDialogBtn(l10n.ShareCopyLink(), func() {
					p.Copy(link)
					p.Notify(l10n.ShareLinkCopied())
				}, false, nil)
			}
			if p.SaveShareCard != nil {
				editDialogBtn(l10n.ShareSaveCard(), func() {
					st.open.Set(false)
					p.saveShareCard(t)
				}, true, nil)
			}
		})
	})
}
