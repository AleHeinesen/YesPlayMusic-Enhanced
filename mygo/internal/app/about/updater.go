// Package about is what the About settings tell: the version and its
// updates, and the anonymous stats.
package about

import (
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
)

// Status is what the last check found.
type Status int

const (
	Unchecked Status = iota
	Checking
	Installing
	NewVersion
	UpToDate
	Failed
	AutoUpdated
)

// ReleasesPage lists the releases, where an update downloads.
const ReleasesPage = "https://github.com/AleHeinesen/YesPlayMusic-Enhanced/releases"

// Updater checks for a newer release, by hand and once a day; on the main
// thread.
type Updater struct {
	// Current is the version running.
	Current string
	// Latest asks for the latest release off the main thread.
	Latest func() (version, page string, found bool, err error)
	// LatestRelease optionally returns the latest release together with the
	// matching downloadable package asset for this OS/architecture.
	LatestRelease func() (version, page, assetName, assetURL string, found bool, err error)
	// InstallRelease downloads and installs a release asset in place without
	// requiring git or go.
	InstallRelease func(version, assetName, assetURL string) error
	// InstallReleaseWithProgress optionally replaces InstallRelease to report
	// real-time download progress and throughput while installing.
	InstallReleaseWithProgress func(version, assetName, assetURL string, onProgress func(model.DownloadProgress)) error
	// Post runs a function on the main thread.
	Post func(func())
	// Save keeps the automatic check's choice.
	Save func(bool)
	// Native is the system's updater, Sparkle or WinSparkle, which checks,
	// downloads and installs in its own windows; nil checks GitHub's latest
	// release and links to it.
	Native Native
	// OnInstalled is called on the main thread after an in-app release update
	// finishes installing so the shell can show a toast.
	OnInstalled func(version string)
	// OnInstallFailed is called on the main thread when an in-app install fails
	// so the shell can inform the user instead of silently resetting the button.
	OnInstallFailed func(err error)
	// Restart relaunches the updated binary when the user clicks Restart Now.
	Restart func()

	version    *ui.Signal[int]
	progress   *ui.Signal[model.DownloadProgress]
	autoCheck  bool
	checking   bool
	status     Status
	latest     string
	installErr string
	page       string
	assetName  string
	assetURL   string
	timer      *time.Timer
	// FirstCheck and Every are when the automatic checks run.
	FirstCheck, Every time.Duration
}

// Native is an updater of the system's.
type Native interface {
	// Check checks now; by hand, it tells even that there is nothing new.
	Check(manual bool)
	// SetAutoCheck turns the daily checks on or off.
	SetAutoCheck(on bool)
}

// NewUpdater checks automatically unless autoCheck is false; Start starts it.
func NewUpdater(current string, autoCheck bool) *Updater {
	return &Updater{
		Current:    current,
		autoCheck:  autoCheck,
		version:    ui.NewSignal(0),
		progress:   ui.NewSignal(model.DownloadProgress{}),
		FirstCheck: 30 * time.Second,
		Every:      24 * time.Hour,
	}
}

// Progress returns the live download progress while Status() == Installing.
func (u *Updater) Progress() model.DownloadProgress {
	if u.progress == nil {
		return model.DownloadProgress{}
	}
	return u.progress.Get()
}

func (u *Updater) setProgress(p model.DownloadProgress) {
	if u.progress != nil {
		u.progress.Set(p)
	}
}

func (u *Updater) canInstall() bool {
	return u.InstallReleaseWithProgress != nil || u.InstallRelease != nil
}

func (u *Updater) runInstall(version, assetName, assetURL string) error {
	if u.InstallReleaseWithProgress != nil {
		return u.InstallReleaseWithProgress(version, assetName, assetURL, func(pr model.DownloadProgress) {
			if u.Post != nil {
				u.Post(func() { u.setProgress(pr) })
			}
		})
	}
	return u.InstallRelease(version, assetName, assetURL)
}

func (u *Updater) changed() { u.version.Set(u.version.Peek() + 1) }

// AutoCheck tells whether it checks once a day.
func (u *Updater) AutoCheck() bool { u.version.Get(); return u.autoCheck }

// Checking tells whether a check runs.
func (u *Updater) Checking() bool { u.version.Get(); return u.checking }

// Status is what the last check found, and the version it found.
func (u *Updater) Status() (Status, string) { u.version.Get(); return u.status, u.latest }

// LatestVersion is the newer version found, "" for none.
func (u *Updater) LatestVersion() string {
	u.version.Get()
	if u.status == NewVersion || u.latest != "" && Compare(u.latest, u.Current) > 0 {
		return u.latest
	}
	return ""
}

// DownloadPage is the page of the newer version, or of the releases.
func (u *Updater) DownloadPage() string {
	if u.page != "" {
		return u.page
	}
	return ReleasesPage
}

// Start starts the automatic checks.
func (u *Updater) Start() { u.schedule() }

// Stop stops them.
func (u *Updater) Stop() {
	if u.timer != nil {
		u.timer.Stop()
		u.timer = nil
	}
}

func (u *Updater) schedule() {
	u.Stop()
	if u.Native != nil {
		u.Native.SetAutoCheck(u.autoCheck)
		return
	}
	if !u.autoCheck {
		return
	}
	var tick func(time.Duration)
	tick = func(after time.Duration) {
		u.timer = time.AfterFunc(after, func() {
			u.Post(func() {
				u.Check(false)
				if u.autoCheck {
					tick(u.Every)
				}
			})
		})
	}
	tick(u.FirstCheck)
}

// SetAutoCheck turns the automatic checks on or off.
func (u *Updater) SetAutoCheck(on bool) {
	u.autoCheck = on
	if u.Save != nil {
		u.Save(on)
	}
	u.changed()
	u.schedule()
}

// CanInstallRelease reports whether a newly found release can be installed in
// place without leaving the app.
func (u *Updater) CanInstallRelease() bool {
	u.version.Get()
	return u.canInstall() && u.assetURL != "" && u.latest != ""
}

// InstallError returns the last in-app update install error, if any.
func (u *Updater) InstallError() string {
	u.version.Get()
	return u.installErr
}

// InstallNow downloads and installs the pending release asset in place.
func (u *Updater) InstallNow() {
	if u.checking || !u.canInstall() || u.assetURL == "" || u.latest == "" {
		return
	}
	v, name, dl := u.latest, u.assetName, u.assetURL
	u.checking = true
	u.installErr = ""
	u.setProgress(model.DownloadProgress{})
	u.status = Installing
	u.changed()
	go func() {
		err := u.runInstall(v, name, dl)
		u.Post(func() {
			u.checking = false
			u.setProgress(model.DownloadProgress{})
			if err != nil {
				log.Printf("updater: install %s failed: %v", v, err)
				u.installErr = err.Error()
				u.status = NewVersion
				u.changed()
				if u.OnInstallFailed != nil {
					u.OnInstallFailed(err)
				}
				return
			}
			u.installErr = ""
			u.status = AutoUpdated
			u.changed()
			if u.OnInstalled != nil {
				u.OnInstalled(v)
			}
		})
	}()
}

// Check asks for the latest release; by hand, it tells that it checks.
func (u *Updater) Check(manual bool) {
	if u.Native != nil {
		u.Native.Check(manual)
		return
	}
	if u.checking || (u.Latest == nil && u.LatestRelease == nil) {
		return
	}
	u.checking = true
	if manual {
		u.status = Checking
	}
	u.changed()
	go func() {
		var (
			v, page, assetName, assetURL string
			found                        bool
			err                          error
		)
		if u.LatestRelease != nil {
			v, page, assetName, assetURL, found, err = u.LatestRelease()
		} else {
			v, page, found, err = u.Latest()
		}
		u.Post(func() {
			if err != nil {
				u.checking = false
				u.status = Failed
				u.changed()
				return
			}
			if !found || Compare(v, u.Current) <= 0 {
				u.checking = false
				u.status, u.latest, u.page, u.assetName, u.assetURL = UpToDate, "", "", "", ""
				u.changed()
				return
			}
			u.latest, u.page, u.assetName, u.assetURL = v, page, assetName, assetURL
			if u.canInstall() && assetURL != "" && u.autoCheck {
				u.setProgress(model.DownloadProgress{})
				u.status = Installing
				u.changed()
				go func() {
					ierr := u.runInstall(v, assetName, assetURL)
					u.Post(func() {
						u.checking = false
						u.setProgress(model.DownloadProgress{})
						if ierr != nil {
							log.Printf("updater: auto-install %s failed: %v", v, ierr)
							u.installErr = ierr.Error()
							u.status = NewVersion
							u.changed()
							return
						}
						u.installErr = ""
						u.status = AutoUpdated
						u.changed()
						if u.OnInstalled != nil {
							u.OnInstalled(v)
						}
					})
				}()
				return
			}
			u.checking = false
			u.status = NewVersion
			u.changed()
		})
	}()
}

// Compare compares two versions by their numbers, as 3.1.10 after 3.1.9,
// leaving out a v before them and what follows a - or a +.
func Compare(a, b string) int {
	parts := func(v string) []int {
		v = strings.TrimPrefix(strings.TrimSpace(v), "v")
		if i := strings.IndexAny(v, "-+"); i >= 0 {
			v = v[:i]
		}
		var out []int
		for _, s := range strings.Split(v, ".") {
			n, _ := strconv.Atoi(s)
			out = append(out, n)
		}
		return out
	}
	x, y := parts(a), parts(b)
	at := func(p []int, i int) int {
		if i < len(p) {
			return p[i]
		}
		return 0
	}
	for i := range 3 {
		if d := at(x, i) - at(y, i); d != 0 {
			return d
		}
	}
	return 0
}

// Analytics is the choice of sending anonymous stats.
type Analytics struct {
	version *ui.Signal[int]
	enabled bool
	save    func(bool)
}

// NewAnalytics starts with the choice kept.
func NewAnalytics(enabled bool, save func(bool)) *Analytics {
	return &Analytics{version: ui.NewSignal(0), enabled: enabled, save: save}
}

// Enabled tells whether stats are sent.
func (a *Analytics) Enabled() bool { a.version.Get(); return a.enabled }

// SetEnabled turns them on or off.
func (a *Analytics) SetEnabled(on bool) {
	a.enabled = on
	if a.save != nil {
		a.save(on)
	}
	a.version.Set(a.version.Peek() + 1)
}
