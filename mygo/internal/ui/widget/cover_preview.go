package widget

import (
	"fmt"
	"math"
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/qier222/YesPlayMusic/mygo/internal/app/artwork"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/l10n"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/theme"
)

// LongPressDelay is how long the primary pointer button must stay held on a
// cover before opening its full-size preview lightbox.
var LongPressDelay = 400 * time.Millisecond

const longPressMoveLimit = 8

// OnLongPress attaches a left-button press-and-hold recognizer to el. Moving
// more than a few pixels or releasing early cancels the gesture so clicks and
// right-click menus are unaffected.
func OnLongPress(el ui.Element, fn func()) {
	if fn == nil {
		return
	}
	win := ui.Current()
	var (
		mu      sync.Mutex
		timer   *time.Timer
		pressed bool
		startX  float32
		startY  float32
		seq     uint64
	)
	cancel := func() {
		mu.Lock()
		pressed = false
		seq++
		if timer != nil {
			timer.Stop()
			timer = nil
		}
		mu.Unlock()
	}
	ui.OnCleanup(cancel)
	el.OnPointer(func(e ui.PointerEvent) {
		if e.Button != 0 {
			return
		}
		switch e.Kind {
		case ui.PointerPress:
			mu.Lock()
			if timer != nil {
				timer.Stop()
			}
			pressed = true
			startX, startY = e.X, e.Y
			seq++
			gen := seq
			timer = time.AfterFunc(LongPressDelay, func() {
				mu.Lock()
				fire := pressed && seq == gen
				if fire {
					pressed = false
					timer = nil
				}
				mu.Unlock()
				if !fire || win == nil {
					return
				}
				win.Post(fn)
			})
			mu.Unlock()
		case ui.PointerMove:
			mu.Lock()
			moved := pressed && float32(math.Hypot(float64(e.X-startX), float64(e.Y-startY))) > longPressMoveLimit
			mu.Unlock()
			if moved {
				cancel()
			}
		case ui.PointerRelease, ui.PointerCancel:
			cancel()
		}
	})
}

// CoverPreview manages the full-size cover artwork lightbox dialog.
type CoverPreview struct {
	open   *ui.Signal[bool]
	cover  *ui.Signal[string]
	title  *ui.Signal[string]
	saving *ui.Signal[bool]
}

// NewCoverPreview returns a closed cover preview controller.
func NewCoverPreview() *CoverPreview {
	return &CoverPreview{
		open:   ui.NewSignal(false),
		cover:  ui.NewSignal(""),
		title:  ui.NewSignal(""),
		saving: ui.NewSignal(false),
	}
}

// Open shows cover at full resolution with title as its display caption and
// default save filename.
func (cp *CoverPreview) Open(cover, title string) {
	if cp == nil || cover == "" {
		return
	}
	cp.cover.Set(cover)
	cp.title.Set(title)
	cp.saving.Set(false)
	cp.open.Set(true)
}

// Close dismisses the cover preview lightbox.
func (cp *CoverPreview) Close() {
	if cp != nil {
		cp.open.Set(false)
	}
}

// OpenReader reports whether the lightbox is currently visible.
func (cp *CoverPreview) OpenReader() ui.Reader[bool] { return cp.open }

// View mounts the cover preview lightbox over the window.
func (cp *CoverPreview) View(art *artwork.Artwork, save func(cover, title string, done func(savedPath string, err error)), notify func(string)) {
	ui.DialogBase(cp.open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.82)))
		winSize := ui.Current().Size()
		side := func() float32 {
			sz := winSize.Get()
			return min(max(min(sz.Width-96, sz.Height-176), 240), 720)
		}
		panel.Label(l10n.CoverPreview()).Focusable().FocusRing(false).AutoFocus().Style(
			s.Align(s.Center), s.Padding(0),
			ui.Animate(&ui.Transition{Opacity: true, Pose: true, Animation: theme.Curve(180*time.Millisecond, theme.EaseOutCubic)}),
			s.Enter(s.Opacity(0), s.Scale(0.94)), s.Exit(),
		)

		ui.DynamicOn(cp.cover.Get, func(path string) {
			var (
				bitmap  ui.Reader[*ui.Bitmap]
				release func()
			)
			if art != nil && path != "" {
				bitmap, release = art.Use(path, pictureSide)
				ui.OnCleanup(release)
			}

			ui.Box().Style(
				s.Size(side), s.Radius(20), s.Background(theme.Raised), s.Overflow(s.Clip),
				s.Shadow(deepShadow, nearShadow),
			).Children(func() {
				ui.Image(func() ui.ImageSource {
					if bitmap != nil {
						if b := bitmap.Get(); b != nil {
							return b
						}
					}
					return nil
				}).Fit(ui.Contain).Style(s.Size(s.Fill), s.Radius(20))
			})

			ui.Row().Style(
				s.MarginTop(20), s.MaxWidth(side), s.Gap(12), s.Align(s.Center), s.Justify(s.Center),
			).Children(func() {
				ui.Dynamic(func() {
					var info string
					if bitmap != nil {
						if b := bitmap.Get(); b != nil {
							if w, h := b.Size(); w > 0 && h > 0 {
								info = fmt.Sprintf("%d × %d", w, h)
							}
						}
					}
					title := cp.title.Get()
					if title == "" && info == "" {
						return
					}
					label := title
					if info != "" {
						if label != "" {
							label += " · " + info
						} else {
							label = info
						}
					}
					ui.Text(label).Style(
						s.Shrink(1), s.MinWidth(0),
						theme.Text(13, 600, theme.Body), theme.Digits, s.TextColor(s.RGBA(255, 255, 255, 0.72)),
					)
				})

				if save != nil {
					ui.ButtonBase().Label(func() string {
						if cp.saving.Get() {
							return l10n.CoverSaving()
						}
						return l10n.CoverSaveImage()
					}).Disabled(cp.saving.Get).OnClick(func() {
						if cp.saving.Peek() {
							return
						}
						cp.saving.Set(true)
						save(path, cp.title.Peek(), func(savedPath string, err error) {
							cp.saving.Set(false)
							if err != nil {
								if notify != nil {
									notify(l10n.CoverSaveFailed())
								}
								return
							}
							if savedPath != "" && notify != nil {
								notify(l10n.CoverSaved())
							}
						})
					}).Style(
						s.Height(40), s.PaddingX(18), s.Radius(20), s.Gap(8), s.Align(s.Center), s.NoShrink(true),
						s.Background(theme.White), s.Hover(s.Background(s.RGBA(255, 255, 255, 0.9))),
						s.Disabled(s.Opacity(0.5)), theme.FadeColors,
					).Children(func() {
						Icon("download", 16, theme.Ground)
						ui.Text(func() string {
							if cp.saving.Get() {
								return l10n.CoverSaving()
							}
							return l10n.CoverSaveImage()
						}).Style(theme.Text(13, 700, theme.Semi), s.TextColor(theme.Ground))
					})
				}

				ui.ButtonBase().Label(l10n.ActionClose()).OnClick(cp.Close).Style(
					s.Size(40), s.Radius(20), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
					s.Background(s.RGBA(255, 255, 255, 0.14)), s.Hover(s.Background(s.RGBA(255, 255, 255, 0.24))),
					theme.FadeColors,
				).Children(func() {
					Icon("close", 16, theme.White)
				})
			})
		})
	})
}
