package nowplaying

import (
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/qier222/YesPlayMusic/mygo/internal/app/playback"
	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/assets"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/l10n"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/theme"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/widget"
)

const (
	queueRow   = 65
	queueInset = 10 // from the edge of a row to its leading number, lined up with the label
	queueCover = 45
)

// queue is the complete playback queue (including songs before, at, and after
// the current one), with 1-based numbering. A double click plays any song of
// it, and a drag reorders upcoming songs.
func (n *Page) queue() {
	entries := n.Playback.Entries()
	curIdx := n.Playback.CurrentIndex()
	place := ui.NewScrollState()
	var jumpToCurrent func()
	winSize := ui.Current().Size()
	colW := func() float32 { return n.colWidth(winSize.Get().Width) }
	ui.Column().PassThrough(true).Style(
		s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(queueTop), s.Bottom(0),
	).Children(func() {
		ui.Row().Style(s.Width(colW), s.MarginBottom(14), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Text(l10n.Queue()).Style(theme.Text(13, 700, theme.Semi), s.TextColor(white(0.6)))
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				queueLocateButton(
					func() bool { return len(entries.Get()) > 0 && curIdx.Get() >= 0 && place.MaxY() > 1 },
					func() {
						if jumpToCurrent != nil {
							jumpToCurrent()
						}
					},
				)
				ui.Text(func() string {
					if total := len(entries.Get()); total > 0 {
						return l10n.TrackCount(total)
					}
					return ""
				}).Style(theme.Text(12, 600, theme.Body), theme.Digits, s.TextColor(white(0.45)))
			})
		})
		ui.Show(func() bool { return len(entries.Get()) == 0 }, func() {
			ui.Text(l10n.QueueEmpty()).Style(s.MarginTop(12), theme.Text(15, 600, theme.Body), s.TextColor(white(0.5)))
		}, func() { n.queueList(entries, curIdx, place, &jumpToCurrent) })
	})
}

func (n *Page) queueList(entries ui.Reader[[]playback.Entry], curIdx ui.Reader[int], place *ui.ScrollState, onLocate *func()) {
	opening := true
	ui.Current().Post(func() {
		opening = false
		if idx := curIdx.Peek(); idx > 2 {
			place.ScrollTo(0, float32(idx-2)*queueRow)
		}
	})
	winSize := ui.Current().Size()
	boxW := func() float32 { return n.colWidth(winSize.Get().Width) + queueInset }
	ui.Box().Style(s.Grow(1), s.MinHeight(0), s.Width(boxW), s.MarginLeft(-queueInset)).Children(func() {
		list := ui.List(entries.Get, func(e playback.Entry) uint64 { return e.ID }, func(e playback.Entry, at ui.ListRow) {
			if opening {
				widget.ComeIn(at.Element(), time.Duration(min(ui.Untrack(at.Index), 8))*30*time.Millisecond)
			}
			n.queued(e, at, curIdx)
		})
		list.RowHeight(queueRow).OnActivate(func(e playback.Entry) {
			if idx := curIdx.Peek(); idx >= 0 {
				all := entries.Peek()
				if idx < len(all) && all[idx].ID == e.ID {
					n.Playback.Toggle()
					return
				}
			}
			n.Playback.PlayEntry(e.ID)
		}).
			MoveAnimation(theme.Curve(220*time.Millisecond, theme.EaseOutCubic)).
			Reorder(func(rows []int, to int) {
				all := entries.Peek()
				var before uint64 // the end
				if to < len(all) {
					before = all[to].ID
				}
				for _, i := range rows {
					n.Playback.Move(all[i].ID, before)
				}
			}).
			Label(l10n.Queue()).
			Style(s.Size(s.Fill), s.PaddingRight(14), s.PaddingBottom(margin))
		list.TrackScroll(place).Scrollbars(false)
		widget.FadeEdges(list.Element, place, 24)
		widget.SlimVerticalScrollbar(place, 6, 16)
		*onLocate = func() {
			if idx := ui.Untrack(curIdx.Get); idx >= 0 {
				list.ScrollTo(idx, s.Center, theme.Curve(360*time.Millisecond, theme.EaseOutCubic))
			}
		}
	})
}

// queueLocateButton renders a compact inline crosshair button in the queue
// header beside the track count so it never overlaps any track row or duration.
func queueLocateButton(show func() bool, click func()) {
	ui.Show(show, func() {
		ui.ButtonBase().Label(l10n.ActionLocateCurrent()).OnClick(click).Group().Style(
			s.NoShrink(true),
			widget.Press(0.92),
		).Children(func() {
			ui.Row().Style(
				s.Size(26), s.Radius(13), s.Align(s.Center), s.Justify(s.Center),
				s.Background(white(0)),
				s.GroupHover(s.Background(white(0.12))),
				theme.FadeColors,
			).Children(func() {
				ui.Icon(assets.Icon("locate", 16)).Style(
					s.Size(16), s.TextColor(white(0.52)),
					s.GroupHover(s.TextColor(theme.White)), theme.FadeColors,
				)
			})
		})
	})
}

func (n *Page) queued(e playback.Entry, at ui.ListRow, curIdx ui.Reader[int]) {
	t := e.Track
	isCurrent := func() bool { return at.Index() == curIdx.Get() }
	isPlayed := func() bool {
		ci := curIdx.Get()
		return ci >= 0 && at.Index() < ci
	}
	playingCurrent := func() bool { return isCurrent() && n.Playback.Playing().Get() }
	play := func() {
		if isCurrent() {
			n.Playback.Toggle()
			return
		}
		n.Playback.PlayEntry(e.ID)
	}
	row := ui.Row().Group()
	held := n.SongMenu(row, func() *model.Track { return t })
	row.Style(
		s.Width(s.Fill), s.Height(queueRow), s.PaddingX(queueInset), s.Gap(12), s.Align(s.Center), s.Radius(14),
		s.Background(black(0)), s.When(isCurrent, s.Background(white(0.08))),
		s.Hover(s.Background(black(0.16))), s.When(held, s.Background(black(0.16))), theme.FadeColors,
	).Children(func() {
		ui.Text(func() string { return strconv.Itoa(at.Index() + 1) }).Style(
			s.Width(28), s.NoShrink(true), s.TextAlign(s.End),
			theme.Text(13, 600, theme.Body), theme.Digits,
			s.TextColor(white(0.55)),
			s.When(isPlayed, s.TextColor(white(0.32))),
			s.When(isCurrent, s.Of(theme.Text(13, 700, theme.Body), s.TextColor(theme.Accent))),
		)
		ui.Box().Style(s.Size(queueCover), s.NoShrink(true)).Children(func() {
			ui.Box().Style(s.Size(queueCover), s.When(isPlayed, s.Opacity(0.6))).Children(func() {
				if !t.HasCover() && n.Content != nil {
					ui.DynamicOn(func() string { return n.Content.CoverOf(t) }, func(path string) {
						widget.Cover(n.Artwork, path, queueCover, 8)
					})
				} else {
					widget.Cover(n.Artwork, t.Cover, queueCover, 8)
				}
			})
			ui.Show(playingCurrent, func() {
				ui.Box().IgnoreInput(true).Style(
					s.Position(s.Absolute), s.Left(0), s.Top(0), s.Size(queueCover), s.Radius(8),
					s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center),
					s.Background(black(0.45)), s.GroupHover(s.Opacity(0)), s.When(held, s.Opacity(0)), theme.FadeOpacity,
				).Children(func() { widget.PlayingBars(n.Playback.Playing(), n.Playback.Levels) })
			})
			ui.ButtonBase().Label(func() string {
				if playingCurrent() {
					return l10n.ActionPause()
				}
				return l10n.ActionPlay()
			}).OnClick(play).Style(
				s.Position(s.Absolute), s.Left(0), s.Top(0), s.Size(queueCover), s.Radius(8), s.Background(black(0.4)),
				s.Opacity(0), s.GroupHover(s.Opacity(1)), s.When(held, s.Opacity(1)), theme.FadeOpacity,
			).Children(func() {
				ui.Icon(func() *ui.SVG {
					if playingCurrent() {
						return assets.Icon("pause", 20)
					}
					return assets.Icon("play", 20)
				}).Style(s.Size(20), s.TextColor(theme.White))
			})
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(5)).Children(func() {
			widget.RatedTitle(t.Title, t.ContentRating,
				theme.Text(15, 700, theme.Body),
				s.TextColor(theme.White),
				s.When(isPlayed, s.TextColor(white(0.58))),
				s.When(isCurrent, s.TextColor(theme.Accent)),
			)
			widget.Links(n.links().Artists(t), white(0.6), theme.White,
				theme.Text(12, 600, theme.Body),
				s.When(isPlayed, s.Opacity(0.65)),
			)
		})
		ui.Text(l10n.Clock(t.Duration)).Style(
			theme.Text(13, 600, theme.Body), theme.Digits,
			s.TextColor(white(0.55)), s.When(isPlayed, s.TextColor(white(0.32))),
		)
	})
}
