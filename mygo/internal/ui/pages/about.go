package pages

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/qier222/YesPlayMusic/mygo/internal/app/about"
	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/assets"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/l10n"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/theme"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/widget"
)

// RepoPage is where the app's source is, and its feedback.
const RepoPage = "https://github.com/AleHeinesen/YesPlayMusic-Enhanced"

func formatDownloadProgress(pr model.DownloadProgress) string {
	if pr.Done || pr.Downloaded <= 0 {
		return ""
	}
	speed := model.FormatSpeed(pr.BytesPerSec)
	if pr.Total > 0 {
		return l10n.DownloadProgress(l10n.Bytes(pr.Downloaded), l10n.Bytes(pr.Total), speed)
	}
	return l10n.DownloadProgressUnknown(l10n.Bytes(pr.Downloaded), speed)
}

func updaterText(u *about.Updater) string {
	switch st, v := u.Status(); st {
	case about.Checking:
		return l10n.AboutChecking()
	case about.Installing:
		if line := formatDownloadProgress(u.Progress()); line != "" {
			return line
		}
		return l10n.UpdaterInstalling()
	case about.NewVersion:
		if errText := u.InstallError(); errText != "" {
			return l10n.UpdaterCheckFailed() + ": " + errText
		}
		return l10n.UpdaterNewVersion(v)
	case about.AutoUpdated:
		return l10n.UpdaterReleaseInstalled(v)
	case about.UpToDate:
		return l10n.UpdaterUpToDate()
	case about.Failed:
		return l10n.UpdaterCheckFailed()
	}
	return ""
}

// aboutTab is the version and its updates, the stats, the project and the
// logs, under the app's icon and name.
func (p *Pages) aboutTab() {
	col := ui.Column().Style(s.Width(s.Fill), s.Align(s.Center))
	widget.ComeIn(col, 0)
	col.Children(func() {
		ui.Image(func() ui.ImageSource { return assets.AppIcon() }).Fit(ui.Contain).Style(s.Size(96))
		ui.Text(l10n.AppName).Style(s.MarginTop(12), theme.Text(24, 800, theme.Wide), s.TextColor(theme.Ink))
		ui.Column().Style(s.Width(512), s.MarginTop(40), s.Padding(24), s.Radius(24), s.Background(theme.Surface), s.Gap(18)).Children(func() {
			line := func(label string, hint func() string, right func()) {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
						ui.Text(label).Style(theme.Text(15, 700, theme.Body), s.TextColor(theme.Ink))
						if hint != nil {
							ui.Show(func() bool { return hint() != "" }, func() {
								ui.Text(hint).Style(theme.Text(12, 500, theme.Body), s.TextColor(theme.Faint))
							})
						}
					})
					right()
				})
			}
			u := p.Updater
			version := l10n.AboutVersion(p.AppVersion)
			if u != nil {
				line(version, func() string { return updaterText(u) }, func() {
					ui.Dynamic(func() {
						st, _ := u.Status()
						if st == about.AutoUpdated && u.Restart != nil {
							widget.Btn(l10n.UpdaterRestartNow(), "", widget.BtnM, widget.Primary, nil, false, u.Restart)
							return
						}
						if st == about.Installing {
							widget.Btn(l10n.UpdaterInstalling(), "", widget.BtnM, widget.Secondary, func() bool { return false }, false, nil)
							return
						}
						if latest := u.LatestVersion(); latest != "" {
							if u.CanInstallRelease() {
								widget.Btn(l10n.AboutDownloadVersion(latest), "", widget.BtnM, widget.Primary, nil, false, u.InstallNow)
								return
							}
							widget.Btn(l10n.AboutDownloadVersion(latest), "", widget.BtnM, widget.Primary, nil, false, func() {
								p.System.OpenURL(u.DownloadPage())
							})
							return
						}
						checking := u.Checking()
						label := l10n.AboutCheckUpdate()
						if checking {
							label = l10n.AboutChecking()
						}
						widget.Btn(label, "", widget.BtnM, widget.Secondary, func() bool { return !u.Checking() }, false, func() { u.Check(true) })
					})
				})
				settingsRule()
				line(l10n.AboutAutoCheck(), nil, func() { widget.Toggle(l10n.AboutAutoCheck(), u.AutoCheck, u.SetAutoCheck) })
			} else {
				line(version, nil, func() {})
			}
			if a := p.Analytics; a != nil {
				settingsRule()
				line(l10n.AboutAnalytics(), nil, func() { widget.Toggle(l10n.AboutAnalytics(), a.Enabled, a.SetEnabled) })
			}
			settingsRule()
			line("GitHub", l10n.AboutSourceAndFeedback, func() {
				widget.Btn(l10n.AboutOpen(), "", widget.BtnM, widget.Secondary, nil, false, func() { p.System.OpenURL(RepoPage) })
			})
			settingsRule()
			line(l10n.AboutLogs(), l10n.AboutLogsHint, func() {
				widget.Btn(l10n.AboutOpenFolder(), "", widget.BtnM, widget.Secondary, func() bool { return p.LogDir != "" }, false, func() {
					p.System.OpenPath(p.LogDir)
				})
			})
		})
	})
}
