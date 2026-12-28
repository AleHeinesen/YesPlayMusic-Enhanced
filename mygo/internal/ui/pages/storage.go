package pages

import (
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/l10n"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/theme"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/widget"
)

// Caches measure and clear what the app keeps. Their functions call done on
// the main thread.
type Caches struct {
	Sizes func(done func(model.CacheSizes))
	Clear func(kinds []model.CacheKind, done func(int64, error))
	// Limit is the cap of the caches in bytes, 0 for none.
	Limit    func() int64
	SetLimit func(int64)
	// Root is the folder of the caches, and Custom whether the user chose
	// it. Move moves them there, "" for the default place, done telling
	// whether they moved; the old folder's caches are cleared. Only Windows
	// lets them move, as Flutter, so elsewhere Move is nil.
	Root   func() string
	Custom func() bool
	Move   func(dir string, done func(moved bool))
}

// DataRoot exposes the single consolidated app data directory (settings,
// plugins, plugin-data, backups, cache, logs) on both macOS and Windows.
type DataRoot struct {
	Path   func() string
	Custom func() bool
	Move   func(dir string, done func(newPath string, err error))
}

// Backups exposes lightweight playlist backup status, settings, and manual
// snapshot triggers.
type Backups struct {
	Status           func(done func(dir string, totalBytes int64, fileCount int, lastAt time.Time))
	IntervalHours    func() int
	SetIntervalHours func(int)
	MaxBytes         func() int64
	SetMaxBytes      func(int64)
	BackupNow        func(done func(error))
}

var (
	backupIntervals = []int{0, 6, 12, 24, 72, 168}
	backupMaxSizes  = []int64{2 << 20, 5 << 20, 10 << 20, 20 << 20, 50 << 20, 100 << 20}
)

func backupIntervalLabel(hours int) string {
	if hours <= 0 {
		return l10n.StorageBackupOff()
	}
	if hours%24 == 0 && hours >= 48 {
		return l10n.StorageBackupDays(hours / 24)
	}
	return l10n.StorageBackupHours(hours)
}

func backupMaxSizeLabel(n int64) string {
	if n%(1<<20) == 0 {
		return strconv.FormatInt(n>>20, 10) + " MB"
	}
	return l10n.Bytes(n)
}

// cacheLimits are the caps to choose from, as Flutter's.
var cacheLimits = []int64{1 << 30, 2 << 30, 5 << 30, 10 << 30, 20 << 30, 0}

func cacheLimitLabel(n int64) string {
	if n <= 0 {
		return l10n.StorageUnlimited()
	}
	if n%(1<<30) == 0 {
		return strconv.FormatInt(n>>30, 10) + " GB"
	}
	return l10n.Bytes(n)
}

var (
	cacheAPI    = s.Hex("#2F7DE1")
	cacheImg    = s.Hex("#6E56CF")
	cacheAudio  = s.Hex("#E0892B")
	cachePlugin = s.Hex("#2FA87E")
	cacheLogs   = s.Hex("#8E96A4")
)

// storage is what the caches take, and a button to clear them.
func (p *Pages) storage() {
	if p.Caches.Sizes == nil {
		return
	}
	// A size known at once is where the signal starts, as no signal may be
	// set while the view is made.
	var sizes *ui.Signal[model.CacheSizes]
	var early model.CacheSizes
	p.Caches.Sizes(func(c model.CacheSizes) {
		if sizes == nil {
			early = c
			return
		}
		sizes.Set(c)
	})
	sizes = ui.NewSignalFunc(early, nil)
	clearing, switching := ui.NewSignal(false), ui.NewSignal(false)
	asking := ui.NewSignal(false)
	measure := func() { p.Caches.Sizes(func(c model.CacheSizes) { sizes.Set(c) }) }
	start := int64(5 << 30)
	if p.Caches.Limit != nil {
		start = p.Caches.Limit()
	}
	limit := ui.NewSignal(start)
	ui.Column().Style(s.Width(s.Fill), s.Padding(24, 0, 20, 0)).Children(func() {
		ui.Dynamic(func() {
			c := sizes.Get()
			total := "—"
			if c != nil {
				total = l10n.Bytes(c.Total())
			}
			capBytes := limit.Get()
			capLabel := "/ " + l10n.StorageUnlimited()
			if capBytes > 0 {
				capLabel = l10n.StorageLimit(cacheLimitLabel(capBytes))
			}
			ui.Row().Style(s.Align(s.Baseline), s.Gap(10)).Children(func() {
				ui.Text(total).Style(theme.Text(32, 900, theme.Wide), theme.Digits, s.TextColor(theme.Ink))
				ui.Text(capLabel).Style(theme.Text(13, 600, theme.Body), s.TextColor(theme.Faint))
			})
			// Segments end to end over the whole: the cap, or with none the
			// biggest of the total and 5 GB.
			bar := capBytes
			if bar <= 0 {
				bar = max(c.Total(), 5<<30)
			}
			ui.Row().Style(s.MarginTop(20), s.Height(10), s.Width(s.Fill), s.Radius(5), s.Overflow(s.Clip), s.Background(theme.Raised)).
				Children(func() {
					for _, seg := range []struct {
						kind  model.CacheKind
						color s.Color
					}{
						{model.CacheAPI, cacheAPI},
						{model.CacheAudio, cacheAudio},
						{model.CacheImages, cacheImg},
						{model.CachePlugin, cachePlugin},
						{model.CacheLogs, cacheLogs},
					} {
						if f := float32(c[seg.kind]) / float32(bar); f > 0.002 {
							ui.Box().Style(s.Width(s.Percent(f*100)), s.Height(s.Fill), s.Background(seg.color))
						}
					}
				})
			ui.Row().Style(s.MarginTop(15), s.GapX(16), s.GapY(8), s.Wrap(true)).Children(func() {
				legend := func(color s.Color, label string) {
					ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
						ui.Box().Style(s.Size(10), s.Radius(5), s.Background(color))
						ui.Text(label).Style(theme.Text(12, 600, theme.Body), s.TextColor(theme.Muted))
					})
				}
				legend(cacheAPI, l10n.StorageAPI(l10n.Bytes(c[model.CacheAPI])))
				legend(cacheAudio, l10n.StorageAudio(l10n.Bytes(c[model.CacheAudio])))
				legend(cacheImg, l10n.StorageImage(l10n.Bytes(c[model.CacheImages])))
				legend(cachePlugin, l10n.StoragePlugin(l10n.Bytes(c[model.CachePlugin])))
				legend(cacheLogs, l10n.StorageLogs(l10n.Bytes(c[model.CacheLogs])))
			})
		})
		ui.Row().Style(s.MarginTop(16)).Children(func() {
			ui.Dynamic(func() {
				label := l10n.StorageClearCache()
				if clearing.Get() {
					label = l10n.StorageClearing()
				}
				ready := func() bool { return !clearing.Get() && !switching.Get() && sizes.Get().Total() > 0 }
				widget.Btn(label, "", widget.BtnM, widget.Secondary, ready, false, func() { asking.Set(true) })
			})
		})
	})
	if p.Caches.SetLimit != nil {
		settingsRule()
		settingsRow(64, l10n.StorageCacheLimit(), "", nil, func() {
			limitPick(limit, func(n int64) {
				limit.Set(n)
				p.Caches.SetLimit(n)
				measure()
			})
		})
	}
	if p.DataRoot.Path != nil {
		root := ui.NewSignal(p.DataRoot.Path())
		custom := ui.NewSignal(p.DataRoot.Custom != nil && p.DataRoot.Custom())
		movingRoot := ui.NewSignal(false)
		moveRoot := func(dir string) {
			if p.DataRoot.Move == nil {
				return
			}
			movingRoot.Set(true)
			p.DataRoot.Move(dir, func(newPath string, err error) {
				movingRoot.Set(false)
				if err != nil {
					p.Notify(l10n.StorageDataFolderError(err.Error()))
					return
				}
				if newPath != "" {
					root.Set(newPath)
				}
				if p.DataRoot.Custom != nil {
					custom.Set(p.DataRoot.Custom())
				}
				p.Notify(l10n.StorageDataFolderChanged())
			})
		}
		ready := func() bool { return !movingRoot.Get() && !clearing.Get() }
		settingsRule()
		ui.Dynamic(func() {
			desc := root.Get() + "\n" + l10n.StorageDataFolderHint()
			settingsRow(84, l10n.StorageDataFolder(), desc, nil, func() {
				ui.Row().Style(s.NoShrink(true), s.MarginLeft(12), s.Gap(8), s.Align(s.Center)).Children(func() {
					if p.OpenPath != nil {
						widget.Btn(l10n.AboutOpenFolder(), "", widget.BtnS, widget.Secondary, ready, false, func() {
							p.OpenPath(ui.Untrack(root.Get))
						})
					}
					if custom.Get() && p.DataRoot.Move != nil {
						widget.Btn(l10n.ActionReset(), "", widget.BtnS, widget.Secondary, ready, false, func() { moveRoot("") })
					}
					if p.DataRoot.Move != nil && p.PickFolder != nil {
						widget.Btn(l10n.StorageChangeFolder(), "", widget.BtnS, widget.Secondary, ready, false, func() {
							p.PickFolder(func(dir string) {
								if strings.TrimSpace(dir) != "" {
									moveRoot(dir)
								}
							})
						})
					}
				})
			})
		})
	} else if c := p.Caches; c.Move != nil {
		root := ui.NewSignal(c.Root())
		custom := ui.NewSignal(c.Custom())
		move := func(dir string) {
			switching.Set(true)
			c.Move(dir, func(moved bool) {
				switching.Set(false)
				root.Set(c.Root())
				custom.Set(c.Custom())
				if moved {
					p.Notify(l10n.StorageFolderChanged())
				}
				measure()
			})
		}
		ready := func() bool { return !switching.Get() && !clearing.Get() }
		settingsRule()
		ui.Dynamic(func() {
			settingsRow(72, l10n.StorageCacheFolder(), root.Get(), nil, func() {
				ui.Row().Style(s.NoShrink(true), s.MarginLeft(12), s.Gap(8), s.Align(s.Center)).Children(func() {
					if custom.Get() {
						widget.Btn(l10n.ActionReset(), "", widget.BtnS, widget.Secondary, ready, false, func() { move("") })
					}
					widget.Btn(l10n.StorageChangeFolder(), "", widget.BtnS, widget.Secondary, ready, false, func() {
						if p.PickFolder == nil {
							return
						}
						p.PickFolder(func(dir string) {
							if strings.TrimSpace(dir) != "" {
								move(dir)
							}
						})
					})
				})
			})
		})
	}
	if p.Backups.Status != nil {
		p.backupSettings()
	}
	p.clearCacheDialog(asking, sizes, func(kinds []model.CacheKind) {
		clearing.Set(true)
		p.Caches.Clear(kinds, func(freed int64, err error) {
			clearing.Set(false)
			if err != nil {
				p.Notify(l10n.ToastActionFailed(l10n.StorageClearCache()))
			} else {
				p.Notify(l10n.StorageCleared(l10n.Bytes(freed)))
			}
			measure()
		})
	})
}

// clearCacheDialog asks which caches to clear: the pictures and the songs at
// first, as Flutter's.
func (p *Pages) clearCacheDialog(open *ui.Signal[bool], sizes ui.Reader[model.CacheSizes], clear func([]model.CacheKind)) {
	kinds := []struct {
		kind  model.CacheKind
		label string
	}{
		{model.CacheImages, l10n.StorageCategoryImages()},
		{model.CacheAudio, l10n.StorageCategoryAudio()},
		{model.CacheAPI, l10n.StorageCategoryAPI()},
		{model.CacheColors, l10n.StorageCategoryCoverColors()},
		{model.CachePlugin, l10n.StorageCategoryPlugin()},
		{model.CacheLogs, l10n.StorageCategoryLogs()},
	}
	chosen := ui.NewSignalFunc(map[model.CacheKind]bool{model.CacheImages: true, model.CacheAudio: true}, nil)
	widget.DialogCard(open, l10n.StorageClearCache(), 420, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			for _, k := range kinds {
				on := func() bool { return chosen.Get()[k.kind] }
				ui.ButtonBase().Label(k.label).AccessSelected(on).Group().OnClick(func() {
					next := map[model.CacheKind]bool{}
					for x, v := range chosen.Peek() {
						next[x] = v
					}
					next[k.kind] = !next[k.kind]
					chosen.Set(next)
				}).Children(func() {
					ui.Row().Style(
						s.Width(s.Fill), s.Height(44), s.PaddingX(12), s.Radius(12), s.Gap(12), s.Align(s.Center),
						s.Background(s.RGBA(255, 255, 255, 0.04)), s.GroupHover(s.Background(s.RGBA(255, 255, 255, 0.08))),
						ui.Animate(&ui.Transition{Colors: true, Animation: theme.Curve(120*time.Millisecond, ui.Linear)}),
					).Children(func() {
						ui.Dynamic(func() {
							if on() {
								ui.Row().Style(s.Size(18), s.Radius(5), s.Background(theme.Accent), s.Align(s.Center), s.Justify(s.Center)).
									Children(func() { widget.Icon("check", 16, theme.White).Style(s.Size(12)) })
								return
							}
							ui.Box().Style(s.Size(18), s.Radius(5), s.BorderWidth(1.5), s.BorderColor(s.RGBA(255, 255, 255, 0.24)))
						})
						ui.Text(k.label).Style(s.Grow(1), theme.Text(14, 600, theme.Body), s.TextColor(theme.Ink))
						ui.Dynamic(func() {
							ui.Text(l10n.Bytes(sizes.Get()[k.kind])).Style(theme.Text(13, 600, theme.Body), theme.Digits, s.TextColor(theme.Muted))
						})
					})
				})
			}
		})
		ui.Row().Style(s.MarginTop(20), s.Width(s.Fill), s.Gap(10)).Children(func() {
			widget.Btn(l10n.ActionCancel(), "", widget.BtnM, widget.Secondary, nil, true, func() { open.Set(false) })
			ready := func() bool {
				for _, v := range chosen.Get() {
					if v {
						return true
					}
				}
				return false
			}
			widget.Btn(l10n.ActionClear(), "", widget.BtnM, widget.Danger, ready, true, func() {
				var picked []model.CacheKind
				for _, k := range kinds {
					if chosen.Peek()[k.kind] {
						picked = append(picked, k.kind)
					}
				}
				open.Set(false)
				clear(picked)
			})
		})
	})
}

// limitPick picks the cap of the caches.
func limitPick(limit ui.Reader[int64], set func(int64)) {
	pick(l10n.StorageCacheLimit(), func() string { return cacheLimitLabel(limit.Get()) }, func() []widget.Option {
		var items []widget.Option
		for _, n := range cacheLimits {
			items = append(items, widget.Option{Label: cacheLimitLabel(n), Chosen: n == limit.Peek(), Choose: func() { set(n) }})
		}
		return items
	})
}

func (p *Pages) backupSettings() {
	b := p.Backups
	type st struct {
		dir    string
		bytes  int64
		count  int
		lastAt time.Time
	}
	var early st
	var status *ui.Signal[st]
	b.Status(func(dir string, totalBytes int64, fileCount int, lastAt time.Time) {
		v := st{dir, totalBytes, fileCount, lastAt}
		if status == nil {
			early = v
			return
		}
		status.Set(v)
	})
	status = ui.NewSignalFunc(early, nil)
	refresh := func() {
		b.Status(func(dir string, totalBytes int64, fileCount int, lastAt time.Time) {
			status.Set(st{dir, totalBytes, fileCount, lastAt})
		})
	}

	initHours := 24
	if b.IntervalHours != nil {
		initHours = b.IntervalHours()
	}
	hours := ui.NewSignal(initHours)

	initMax := int64(10 << 20)
	if b.MaxBytes != nil {
		initMax = b.MaxBytes()
	}
	maxBytes := ui.NewSignal(initMax)
	running := ui.NewSignal(false)

	settingsRule()
	ui.Dynamic(func() {
		cur := status.Get()
		lastText := l10n.StorageBackupNever()
		if !cur.lastAt.IsZero() {
			lastText = l10n.Date(cur.lastAt, time.Now())
		}
		desc := l10n.StorageBackupSummary(l10n.Bytes(cur.bytes), cur.count) + " · " + l10n.StorageBackupLast(lastText)
		settingsRow(76, l10n.StorageBackupSection(), desc, nil, func() {
			ui.Row().Style(s.NoShrink(true), s.MarginLeft(12), s.Gap(8), s.Align(s.Center)).Children(func() {
				if p.OpenPath != nil && cur.dir != "" {
					widget.Btn(l10n.AboutOpenFolder(), "", widget.BtnS, widget.Secondary, nil, false, func() {
						p.OpenPath(cur.dir)
					})
				}
				if b.BackupNow != nil {
					label := l10n.StorageBackupNow()
					if running.Get() {
						label = l10n.StorageBackingUp()
					}
					ready := func() bool { return !running.Get() }
					widget.Btn(label, "", widget.BtnS, widget.Secondary, ready, false, func() {
						running.Set(true)
						b.BackupNow(func(err error) {
							running.Set(false)
							if err != nil {
								p.Notify(l10n.Why(err, l10n.StorageBackupFailed()))
							} else {
								p.Notify(l10n.StorageBackupDone())
							}
							refresh()
						})
					})
				}
			})
		})
	})

	if b.SetIntervalHours != nil {
		settingsRule()
		settingsRow(64, l10n.StorageBackupInterval(), "", nil, func() {
			pick(l10n.StorageBackupInterval(), func() string { return backupIntervalLabel(hours.Get()) }, func() []widget.Option {
				var items []widget.Option
				for _, h := range backupIntervals {
					val := h
					items = append(items, widget.Option{
						Label:  backupIntervalLabel(val),
						Chosen: val == hours.Peek(),
						Choose: func() {
							hours.Set(val)
							b.SetIntervalHours(val)
						},
					})
				}
				return items
			})
		})
	}

	if b.SetMaxBytes != nil {
		settingsRule()
		settingsRow(72, l10n.StorageBackupMaxSize(), l10n.StorageBackupMaxSizeHint(), nil, func() {
			pick(l10n.StorageBackupMaxSize(), func() string { return backupMaxSizeLabel(maxBytes.Get()) }, func() []widget.Option {
				var items []widget.Option
				for _, sz := range backupMaxSizes {
					val := sz
					items = append(items, widget.Option{
						Label:  backupMaxSizeLabel(val),
						Chosen: val == maxBytes.Peek(),
						Choose: func() {
							maxBytes.Set(val)
							b.SetMaxBytes(val)
							refresh()
						},
					})
				}
				return items
			})
		})
	}
}
