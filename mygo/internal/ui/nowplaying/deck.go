package nowplaying

import (
	"math"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/qier222/YesPlayMusic/mygo/internal/app/settings"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/theme"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/widget"
)

const (
	tilt     = 6  // degrees that the cover leans
	awayTurn = 14 // and more of one pulled off the deck
	bleed    = 40. / 580
	// coverLeft is how far to the left the cover may reach: past the column,
	// and a little more for its corner.
	coverLeft = margin + leftWidth + 36

	fullRightMargin = 32  // right window inset in Full Cover mode
	fullCoverGap    = 32  // space between the left column and the upright cover
	minFullLeftCol  = 570 // never narrower than the comments column
)

// fullColumnWidth returns the left column width in Full Cover mode so the
// upright cover gets generous room on standard displays without crowding
// lyrics, queue, or comments.
func fullColumnWidth(winWidth float32) float32 {
	return max(minFullLeftCol, min(leftWidth, float32(math.Floor(float64(winWidth*0.48)))))
}

func (n *Page) isFullCover() bool {
	return n.Settings != nil && n.Settings.CoverStyle() == settings.CoverStyleFull
}

func (n *Page) colWidth(winWidth float32) float32 {
	if n.isFullCover() {
		return fullColumnWidth(winWidth)
	}
	return leftWidth
}

// place is a square in the window.
type place struct{ left, top, side float32 }

// coverPlace is where the cover lies in a window in the classic tilted layout:
// in the middle of the room at the right of the lyrics, a little past the edge.
func coverPlace(width, height float32) place {
	sin, cos := math.Sincos(tilt * math.Pi / 180)
	w, h := max(160, width-coverLeft), max(200, height-titleRoom-barRoom)
	side := min(w/float32(0.5-bleed+0.5*(cos+sin)), h*0.83)
	side = min(max(side, 200), 1200)
	return place{left: width - side + side*bleed, top: titleRoom + h/2 - side/2, side: side}
}

// coverPlaceFull is where the cover lies in the straight, uncropped Full Cover
// layout: upright, generously sized and centered in the right region without
// clipping or overlapping the left column.
func coverPlaceFull(width, height float32) place {
	leftEdge := margin + fullColumnWidth(width) + fullCoverGap
	w := max(160, width-leftEdge-fullRightMargin)
	h := max(200, height-titleRoom-barRoom)
	side := min(w, h*0.90)
	side = min(max(side, 200), 1200)
	left := leftEdge + (w-side)/2
	if right := width - fullRightMargin; left+side > right {
		left = max(fullRightMargin, right-side)
	}
	return place{left: left, top: titleRoom + h/2 - side/2, side: side}
}

func lerpPlace(a, b place, t float32) place {
	return place{
		left: a.left + (b.left-a.left)*t,
		top:  a.top + (b.top-a.top)*t,
		side: a.side + (b.side-a.side)*t,
	}
}

// card is a cover on the deck, or on its way to it or off it.
type card struct {
	cover string
	back  bool // it came by going back
	first bool // it was there from the start, and does not come
	left  *ui.Signal[leaving]
	// in goes from 0 to 1 as it comes, and out as it leaves, at a constant
	// speed. Its row makes them, which lasts as long as the card: made where
	// the song changes, they would stop at the next change, as what a Watch
	// makes goes when it runs again, and the card pulled off would stay.
	in, out *ui.Animated
}

func newCard(cover string, back, first bool) *card {
	return &card{cover: cover, back: back, first: first, left: ui.NewSignal(stays)}
}

// times are how long a card takes to come, and to go once another comes,
// after it came back or not.
func times(back bool) (in, out time.Duration, how leaving) {
	if back {
		return 600 * time.Millisecond, 600 * time.Millisecond, sinks
	}
	return 760 * time.Millisecond, 400 * time.Millisecond, pulled
}

// animate makes the motions of c, and starts them as it comes and goes.
func (c *card) animate() {
	var from float32
	if c.first {
		from = 1
	}
	c.in, c.out = ui.NewAnimated(from, ui.Animation{}), ui.NewAnimated(0, ui.Animation{})
	// It leaves in the time of the way it came, whichever way it goes, as
	// a card of Flutter's AnimatedSwitcher keeps the durations it was made
	// with.
	inTime, outTime, _ := times(c.back)
	if !c.first {
		c.in.Animate(1, theme.Curve(inTime, ui.Linear))
	}
	ui.Watch(c.left.Get, func(how, _ leaving) {
		if how != stays {
			c.out.Animate(1, theme.Curve(outTime, ui.Linear))
		}
	})
}

// leaving is how a card leaves the deck.
type leaving int

const (
	stays  leaving = iota
	pulled         // off the top, for the next song
	sinks          // under the cover that comes back
)

// look is how a card shows.
type look struct {
	x, y    float32 // in sides of the cover
	turn    float32
	scale   float32
	opacity float32
}

// away is a card pulled off the deck by p, to the bottom right.
func away(p float32) look {
	return look{x: 0.35 * p, y: 0.7 * p, turn: awayTurn * p, scale: 1, opacity: 1}
}

// coming is how a card comes to the deck. Going on, it rises once the cover
// over it is nearly gone, so that the two are never seen side by side. Going
// back, it flies onto the deck from where it was pulled to.
func coming(v float32, back bool) look {
	if back {
		f := part01(v, 0, 520./600)
		l := away(1 - theme.EaseOutCubic(f))
		l.opacity = easeOut(part01(f, 0, 0.25))
		return l
	}
	w := part01(v, 0.4, 1)
	return look{scale: 0.88 + 0.12*risen(w), opacity: easeOut(part01(w, 0, 0.35))}
}

var risen = theme.Springy(0.12)

// easeOut is Flutter's Curves.easeOut, which is not CSS's ease-out
// (theme.EaseOut).
var easeOut = ui.CubicBezier(0.25, 0.1, 0.25, 1)

// going is how a card leaves.
func going(v float32, how leaving) look {
	switch how {
	case pulled:
		p := theme.EaseInOutCubic(v)
		l := away(p)
		l.opacity = 1 - part01(p, 0.3, 0.9)
		return l
	case sinks:
		w := theme.EaseIn(part01(v, 0.1, 0.6))
		return look{scale: 1 - 0.12*w, opacity: 1 - w}
	}
	return look{scale: 1, opacity: 1}
}

// part01 is how far v is on its way from one value to another.
func part01(v, from, to float32) float32 { return min(max((v-from)/(to-from), 0), 1) }

// with joins two looks: a card may leave before it has come.
func (l look) with(o look) look {
	return look{l.x + o.x, l.y + o.y, l.turn + o.turn, l.scale * o.scale, l.opacity * o.opacity}
}

func (c *card) look() look { return coming(c.in.Get(), c.back).with(going(c.out.Get(), c.left.Get())) }

// deck is the cover of the current song. Another one takes its place as on a
// deck of cards.
func (n *Page) deck() {
	cards := ui.NewSignalFunc[[]*card](nil, nil)
	cover := func() string {
		if t := n.Playback.Current().Get(); t != nil {
			if n.Content != nil {
				return n.Content.CoverOf(t)
			}
			return t.Cover
		}
		return ""
	}
	ui.Watch(cover, func(path, _ string) {
		if len(cards.Peek()) == 0 {
			cards.Set([]*card{newCard(path, false, true)}) // there from the start
			return
		}
		back := n.Playback.WentBack()
		_, _, how := times(back)
		c := newCard(path, back, false)
		deck := slices.Clone(cards.Peek())
		for _, old := range deck {
			if old.left.Peek() == stays {
				old.left.Set(how)
			}
		}
		// The cover that moves is the one on top.
		if back {
			deck = append(deck, c)
		} else {
			deck = slices.Insert(deck, 0, c)
		}
		cards.Set(deck)
	})
	fullCover := n.isFullCover
	initStraight := float32(0)
	if ui.Untrack(fullCover) {
		initStraight = 1
	}
	straight := ui.NewAnimated(initStraight, ui.Animation{})
	ui.Watch(fullCover, func(on, _ bool) {
		to := float32(0)
		if on {
			to = 1
		}
		straight.Animate(to, theme.Curve(360*time.Millisecond, theme.EaseOutCubic))
	})
	size := ui.Current().Size()
	at := ui.NewMemo(func() place {
		sz := size.Get()
		t := straight.Get()
		tilted := coverPlace(sz.Width, sz.Height)
		if t <= 0 {
			return tilted
		}
		full := coverPlaceFull(sz.Width, sz.Height)
		if t >= 1 {
			return full
		}
		return lerpPlace(tilted, full, t)
	})
	ui.Box().PassThrough(true).Style(
		s.Position(s.Absolute),
		s.Dynamic(func() s.Attr {
			p := at.Get()
			return s.Of(s.Left(p.left), s.Top(p.top), s.Size(p.side))
		}),
		// It steps back while the music rests.
		s.Scale(0.94), s.When(n.Playback.Playing().Get, s.Scale(1)),
		ui.Animate(&ui.Transition{Pose: true, Animation: theme.Curve(700*time.Millisecond, theme.Springy(0.15))}),
	).Children(func() {
		ui.For(cards, func(c *card) *card { return c }, func(c *card) {
			c.animate()
			n.card(c, at, straight)
			ui.Watch(func() bool { return c.out.Get() >= 1 }, func(gone, _ bool) {
				if !gone {
					return
				}
				cards.Set(slices.DeleteFunc(slices.Clone(cards.Peek()), func(o *card) bool { return o == c }))
			})
		})
	})
}

func (n *Page) card(c *card, at ui.Reader[place], straight *ui.Animated) {
	radius := func() float32 { return min(max(at.Get().side*28/580, 20), 44) }
	cover := ui.Box()
	n.SongMenu(cover, n.Playback.Current().Get)
	if n.PreviewCover != nil && c.cover != "" {
		widget.OnLongPress(cover, func() {
			title := ""
			if t := n.Playback.Current().Peek(); t != nil {
				title = t.Title
			}
			n.PreviewCover(c.cover, title)
		})
	}
	cover.Style(
		s.Position(s.Absolute), s.Left(0), s.Top(0), s.Size(s.Fill), s.Radius(radius),
		s.Shadow(s.BoxShadow{Y: 30, Blur: 70.3, Spread: -10, Color: black(0.5)}),
		ui.LiveOpacity(func() float32 { return c.look().opacity }),
		ui.LivePose(func() s.Transform {
			l, side := c.look(), at.Get().side
			baseTilt := tilt * (1 - straight.Get())
			return s.Transform{X: l.x * side, Y: l.y * side, Rotate: baseTilt + l.turn, Scale: l.scale}
		}),
	).Children(func() { widget.Picture(n.Artwork, c.cover, radius) })
}
