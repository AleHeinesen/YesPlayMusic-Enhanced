package nowplaying

import (
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/qier222/YesPlayMusic/mygo/internal/app/online"
	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/l10n"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/theme"
	"github.com/qier222/YesPlayMusic/mygo/internal/ui/widget"
)

const commentsWidth = 570

// similar are songs like the one playing; a click plays one.
func (n *Page) similar() {
	t := ui.Untrack(n.Playback.Current().Get)
	r := n.Content.Similar(t)
	ui.Column().PassThrough(true).Style(
		s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(queueTop), s.Bottom(0),
	).Children(func() {
		ui.Text(l10n.NpSimilarTo(t.Title)).Style(s.MarginBottom(14), theme.Text(13, 700, theme.Semi), s.TextColor(white(0.6)))
		ui.Dynamic(func() {
			var list []*model.Track
			if v := r.Value().Get(); v != nil {
				for _, x := range *v {
					if n.Playback.CanPlay(x) {
						list = append(list, x)
					}
				}
			}
			if len(list) == 0 {
				text := l10n.NpNoSimilar()
				if r.Loading().Get() {
					text = l10n.StateLoading()
				}
				ui.Text(text).Style(s.MarginTop(12), theme.Text(15, 600, theme.Body), s.TextColor(white(0.5)))
				return
			}
			place := ui.NewScrollState()
			winSize := ui.Current().Size()
			list2 := ui.ScrollView().TrackScroll(place).Scrollbars(false)
			list2.Style(s.Grow(1), s.MinHeight(0), s.Width(func() float32 { return n.colWidth(winSize.Get().Width) }), s.MarginLeft(-queueInset), s.PaddingBottom(margin)).Children(func() {
				for i, song := range list {
					row := ui.Box()
					row.Children(func() { n.songRow(song, func() { n.Playback.PlayTrack(song) }) })
					widget.ComeIn(row, time.Duration(min(i, 8))*30*time.Millisecond)
				}
			})
			widget.FadeEdges(list2, place, 24)
		})
	})
}

// songRow is a song in a list over the cover's color.
func (n *Page) songRow(t *model.Track, play func()) {
	row := ui.Row().Group().Label(widget.RatingLabel(t.Title, t.ContentRating))
	held := n.SongMenu(row, func() *model.Track { return t })
	row.OnPointer(func(e ui.PointerEvent) {
		if e.Kind == ui.PointerPress && e.Button == 0 && e.Clicks == 2 {
			play()
		}
	}).Style(
		s.Width(s.Fill), s.Height(queueRow), s.PaddingX(queueInset), s.Gap(16), s.Align(s.Center), s.Radius(14),
		s.Background(black(0)), s.Hover(s.Background(black(0.16))), s.When(held, s.Background(black(0.16))), theme.FadeColors,
	).Children(func() {
		ui.Box().Style(s.Size(queueCover), s.NoShrink(true)).Children(func() {
			widget.Cover(n.Artwork, t.Cover, queueCover, 8)
			ui.ButtonBase().Label(l10n.ActionPlay()).OnClick(play).Style(
				s.Position(s.Absolute), s.Left(0), s.Top(0), s.Size(queueCover), s.Radius(8), s.Background(black(0.4)),
				s.Opacity(0), s.GroupHover(s.Opacity(1)), s.When(held, s.Opacity(1)), theme.FadeOpacity,
			).Children(func() { widget.Icon("play", 20, theme.White) })
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(5)).Children(func() {
			widget.RatedTitle(t.Title, t.ContentRating, theme.Text(15, 700, theme.Body), s.TextColor(theme.White))
			widget.Links(n.links().Artists(t), white(0.6), theme.White, theme.Text(12, 600, theme.Body))
		})
		ui.Text(l10n.Clock(t.Duration)).Style(theme.Text(13, 600, theme.Body), theme.Digits, s.TextColor(white(0.55)))
	})
}

// feed is the comments on a song in an order, a page at a time.
type feed struct {
	items   *ui.Signal[[]*shownComment]
	count   *commentCount
	more    *ui.Signal[bool]
	loading *ui.Signal[bool]
	err     *ui.Signal[error]
	sorts   *ui.Signal[[]string]
	cursor  string
}

// shownComment is a comment with live like state and expandable floor replies.
type shownComment struct {
	*model.Comment
	liked          *ui.Signal[bool]
	likes          *ui.Signal[int]
	expanded       *ui.Signal[bool]
	replies        *ui.Signal[[]*shownComment]
	repliesTotal   *ui.Signal[int]
	repliesMore    *ui.Signal[bool]
	repliesLoading *ui.Signal[bool]
	repliesErr     *ui.Signal[error]
	repliesCursor  string
	repliesLoaded  bool
}

func shown(c *model.Comment) *shownComment {
	previews := make([]*shownComment, 0, len(c.Replies))
	for _, r := range c.Replies {
		previews = append(previews, shown(r))
	}
	total := max(c.ReplyCount, len(previews))
	return &shownComment{
		Comment:        c,
		liked:          ui.NewSignal(c.Liked),
		likes:          ui.NewSignal(c.Likes),
		expanded:       ui.NewSignal(false),
		replies:        ui.NewSignalFunc(previews, nil),
		repliesTotal:   ui.NewSignal(total),
		repliesMore:    ui.NewSignal(total > len(previews)),
		repliesLoading: ui.NewSignal(false),
		repliesErr:     ui.NewSignal[error](nil),
	}
}

// keptFeeds is how many feeds are remembered, the ones shown last.
const keptFeeds = 18

// feedOf is the comments on (source, trackID) in an order: those read before,
// if it was shown lately, or the first page, which it asks for.
func (n *Page) feedOf(source, trackID, sort string) *feed {
	key := feedKey{n.Content.CommentScope(source, trackID), sort}
	count := n.countFor(key.scope)
	i := slices.Index(n.feedKeys, key)
	if i >= 0 {
		n.feedKeys = append(slices.Delete(n.feedKeys, i, i+1), key)
		if f := n.feeds[key]; f.count == count && f.err.Peek() == nil {
			return f
		}
		n.feedKeys = n.feedKeys[:len(n.feedKeys)-1]
	}
	if len(n.feedKeys) >= keptFeeds {
		delete(n.feeds, n.feedKeys[0])
		n.feedKeys = slices.Delete(n.feedKeys, 0, 1)
	}
	f := &feed{
		items:   ui.NewSignalFunc[[]*shownComment](nil, nil),
		count:   count,
		more:    ui.NewSignal(true),
		loading: ui.NewSignal(true),
		err:     ui.NewSignal[error](nil),
		sorts:   ui.NewSignalFunc([]string{"hot", "new"}, slices.Equal),
	}
	if n.feeds == nil {
		n.feeds = map[feedKey]*feed{}
	}
	n.feeds[key], n.feedKeys = f, append(n.feedKeys, key)
	n.askComments(source, trackID, sort, f)
	return f
}

func (n *Page) loadComments(source, trackID, sort string, f *feed) {
	if f.loading.Peek() || !f.more.Peek() {
		return
	}
	f.loading.Set(true)
	n.askComments(source, trackID, sort, f)
}

// askComments asks for the next page of f, which tells already that it loads.
func (n *Page) askComments(source, trackID, sort string, f *feed) {
	f.count.issued++
	seq := f.count.issued
	n.Content.CommentsOf(source, trackID, sort, len(f.items.Peek()), f.cursor, func(page *model.CommentPage, err error) {
		f.loading.Set(false)
		if n.feeds[feedKey{f.count.scope, sort}] != f || f.count.scope != n.Content.CommentScope(source, trackID) {
			f.more.Set(false)
			return
		}
		if err != nil || page == nil {
			f.more.Set(false)
			f.err.Set(err)
			return
		}
		if len(page.Sorts) > 0 {
			f.sorts.Set(page.Sorts)
		}
		items := mergeComments(f.items.Peek(), page.Comments)
		added := len(items) - len(f.items.Peek())
		f.cursor = page.Cursor
		f.more.Set(page.More && added > 0)
		f.count.accept(n.Content, seq, page, len(items))
		f.items.Set(items)
	})
}

func (n *Page) loadFloorReplies(source, trackID string, parent *shownComment, more bool) {
	if parent.repliesLoading.Peek() {
		return
	}
	if !n.Content.SourceCan(source, "commentReplies") {
		parent.repliesLoaded = true
		parent.repliesMore.Set(false)
		return
	}
	offset := 0
	cursor := ""
	if more {
		offset = len(parent.replies.Peek())
		cursor = parent.repliesCursor
	}
	parent.repliesLoading.Set(true)
	parent.repliesErr.Set(nil)
	n.Content.CommentRepliesOf(source, trackID, parent.ID, cursor, offset, parent.Context, func(page *model.CommentPage, err error) {
		parent.repliesLoading.Set(false)
		if err != nil || page == nil {
			parent.repliesErr.Set(err)
			parent.repliesMore.Set(false)
			return
		}
		parent.repliesLoaded = true
		var items []*shownComment
		if more {
			items = slices.Clone(parent.replies.Peek())
		}
		seen := map[string]bool{}
		for _, r := range items {
			seen[r.ID] = true
		}
		added := 0
		for _, r := range page.Comments {
			if !seen[r.ID] {
				seen[r.ID] = true
				items = append(items, shown(r))
				added++
			}
		}
		// Keep inline previews if the endpoint returned empty on first expand.
		if !more && len(items) == 0 && len(parent.Replies) > 0 {
			for _, r := range parent.Replies {
				items = append(items, shown(r))
			}
		}
		parent.repliesCursor = page.Cursor
		if page.Total > 0 {
			parent.repliesTotal.Set(max(page.Total, len(items)))
		}
		parent.repliesMore.Set(page.More && added > 0)
		parent.replies.Set(items)
	})
}

func sortOrderLabel(key string) string {
	switch key {
	case "recommend":
		return l10n.CommentSortRecommend()
	case "new":
		return l10n.CommentSortLatest()
	default:
		return l10n.CommentSortHot()
	}
}

// comments are what listeners wrote of the song playing, with optional
// multi-platform switching, NetEase-style sort tabs (推荐/热门/最新), and
// expandable floor replies.
func (n *Page) comments() {
	t := ui.Untrack(n.Playback.Current().Get)
	initialList := n.Content.CommentSourceSlots(t)
	if len(initialList) == 0 {
		primSrc, primID := n.Content.CommentsSource(t)
		if primSrc == "" {
			primSrc, primID = t.Source, t.ID
		}
		initialList = []online.CommentTarget{{
			Source:     primSrc,
			SourceName: n.Content.SourceName(primSrc),
			TrackID:    primID,
		}}
	}
	targets := ui.NewSignalFunc(initialList, nil)
	activeSrc := ui.NewSignal("")
	selectedSort := widget.CommentOrders{}

	livePage := true
	ui.OnCleanup(func() { livePage = false })
	attempted := widget.MatchRetries{}
	retry := func(source string) {
		list := slices.Clone(targets.Peek())
		for i, ct := range list {
			if ct.Source != source || !ct.Issue.Failed || ct.Loading {
				continue
			}
			ct.Issue = online.MatchIssue{}
			ct.Loading = true
			list[i] = ct
			targets.Set(list)
			n.Content.ResolveCommentSources(t, []online.CommentTarget{ct}, func(result []online.CommentTarget) {
				if livePage {
					next := slices.Clone(targets.Peek())
					next[i] = result[0]
					targets.Set(next)
				}
			})
			return
		}
	}

	n.Content.CommentSources(t, func(list []online.CommentTarget) {
		if livePage && len(list) > 0 {
			targets.Set(list)
		}
	})

	currentTarget := func() online.CommentTarget {
		list := targets.Get()
		if len(list) == 0 {
			return online.CommentTarget{}
		}
		if want := activeSrc.Get(); want != "" {
			for _, ct := range list {
				if ct.Source == want {
					return ct
				}
			}
		}
		for _, ct := range list {
			if ct.TrackID != "" && !ct.Unsupported {
				return ct
			}
		}
		return list[0]
	}
	targetOf := func(srcID string) online.CommentTarget {
		for _, ct := range targets.Get() {
			if ct.Source == srcID {
				return ct
			}
		}
		return online.CommentTarget{Source: srcID}
	}

	ui.Column().PassThrough(true).Style(
		s.Position(s.Absolute), s.Left(0), s.Top(queueTop), s.Bottom(0), s.Width(commentsWidth),
	).Children(func() {
		// Always show all enabled platforms so users can see every source's status.
		ui.Show(func() bool { return len(targets.Get()) > 0 }, func() {
			ui.Row().Style(s.MarginBottom(12), s.Gap(8), s.Wrap(true), s.NoShrink(true)).Children(func() {
				ui.For(targets.Get, func(ct online.CommentTarget) string { return ct.Source }, func(ct online.CommentTarget) {
					srcID := ct.Source
					on := func() bool { return currentTarget().Source == srcID }
					missing := func() bool {
						cur := targetOf(srcID)
						return !cur.Loading && (cur.Unsupported || cur.TrackID == "")
					}
					ui.ButtonBase().Label(ct.SourceName).AccessSelected(on).OnClick(func() {
						activeSrc.Set(srcID)
					}).Group().Style(widget.Press(0.95)).Children(func() {
						ui.Row().Style(
							s.Height(28), s.PaddingX(12), s.Radius(14), s.Align(s.Center), s.Gap(6),
							s.Background(white(0.08)), s.GroupHover(s.Background(white(0.14))),
							s.When(on, s.Background(theme.White)), theme.FadeColors,
						).Children(func() {
							ui.Text(ct.SourceName).Style(
								theme.Text(12, 700, theme.Semi),
								s.TextColor(white(0.8)),
								s.When(missing, s.TextColor(white(0.48))),
								s.When(on, s.TextColor(theme.Ground)),
							)
							ui.Show(func() bool { return targetOf(srcID).Approximate }, func() {
								ui.Box().Style(
									s.Size(5), s.Radius(2.5), s.NoShrink(true),
									s.Background(s.RGB(245, 180, 70)),
								)
							})
						})
					})
				})
			})
		})

		// A completed lookup may still have tied recordings.
		ui.DynamicOn(currentTarget, func(ct online.CommentTarget) {
			if !ct.Approximate {
				return
			}
			ui.Row().Style(s.MarginBottom(8), s.Align(s.Center), s.Gap(6), s.Width(s.Fill), s.NoShrink(true)).Children(func() {
				ui.Box().Style(
					s.NoShrink(true), s.Padding(1, 6), s.Radius(4),
					s.Background(s.RGBA(245, 166, 35, 0.18)),
				).Children(func() {
					label := l10n.MatchApproximate()
					if ct.Ambiguous {
						label = l10n.MatchAmbiguous()
					}
					ui.Text(label).Style(s.MinWidth(0), theme.Text(11, 600, theme.Semi), s.TextColor(s.RGB(245, 180, 70)))
				})
				if ct.MatchSummary != "" {
					ui.Text(l10n.MatchMatchedFrom(ct.MatchSummary)).Style(
						s.Grow(1), s.MinWidth(0),
						theme.Text(12, 500, theme.Body), s.TextColor(white(0.55)),
					)
				}
			})
		})

		type feedState struct {
			source      string
			trackID     string
			order       string
			loading     bool
			unsupported bool
			issue       online.MatchIssue
		}
		ui.DynamicOn(func() feedState {
			ct := currentTarget()
			return feedState{
				source:      ct.Source,
				trackID:     ct.TrackID,
				order:       selectedSort.For(ct.Source).Get(),
				loading:     ct.Loading,
				unsupported: ct.Unsupported,
				issue:       ct.Issue,
			}
		}, func(state feedState) {
			var selected *commentCount
			live := true
			signal := n.selectedCount
			ui.Current().Post(func() {
				if live {
					signal.Set(selected)
					if primary := n.primaryCount.Peek(); primary != nil && selected.scope == primary.scope {
						n.primaryCount.Set(selected)
					}
				}
			})
			ui.OnCleanup(func() {
				live = false
				if signal.Peek() == selected {
					signal.Set(nil)
				}
			})
			if state.loading || state.unsupported || state.trackID == "" {
				selected = newCommentCount(online.CommentScope{}, -1)
			}
			if state.issue.Failed {
				attempted.Notice(state.source, state.issue, func() { retry(state.source) })
				return
			}
			if state.loading {
				ui.Text(l10n.MatchChecking()).Style(s.MarginTop(24), theme.Text(15, 600, theme.Body), s.TextColor(white(0.5)))
				return
			}
			if state.unsupported {
				ui.Text(l10n.CommentPluginUnsupported()).Style(s.MarginTop(24), theme.Text(15, 600, theme.Body), s.TextColor(white(0.5)))
				return
			}
			if state.trackID == "" {
				ui.Text(l10n.MatchNotFound()).Style(s.MarginTop(24), theme.Text(15, 600, theme.Body), s.TextColor(white(0.5)))
				return
			}
			source, trackID, order := state.source, state.trackID, state.order
			canLike := n.Content.SourceCan(source, "likeComment")
			canPost := n.Content.SourceCan(source, "postComment")
			f := n.feedOf(source, trackID, order)
			selected = f.count
			// Remember known sorts across sort tabs of the same (source, trackID).
			hotFeed := n.feeds[feedKey{f.count.scope, "hot"}]
			sortsList := func() []string {
				if v := f.sorts.Get(); len(v) > 2 {
					return v
				}
				if hotFeed != nil {
					if v := hotFeed.sorts.Get(); len(v) > 0 {
						return v
					}
				}
				return f.sorts.Get()
			}
			ui.Row().Style(s.Height(32), s.Align(s.Center), s.Gap(16), s.NoShrink(true)).Children(func() {
				ui.Dynamic(func() {
					orders := sortsList()
					if len(orders) == 0 {
						orders = []string{"hot", "new"}
					}
					for _, key := range orders {
						k := key
						label := sortOrderLabel(k)
						on := k == order
						ui.ButtonBase().Label(label).AccessSelected(func() bool { return on }).OnClick(func() { selectedSort.For(source).Set(k) }).Group().Children(func() {
							look := s.Of(s.TextColor(white(0.5)), s.GroupHover(s.TextColor(white(0.75))))
							if on {
								look = s.TextColor(theme.White)
							}
							ui.Text(label).Style(theme.Text(14, 700, theme.Body), look, theme.FadeColors)
						})
					}
				})
				ui.Dynamic(func() {
					if total := f.count.value(n.trackStats()); total > 0 {
						ui.Text(l10n.CountCommentsShort(total)).Style(s.Grow(1), s.TextAlign(s.End), theme.Text(13, 500, theme.Body), s.TextColor(white(0.5)))
					} else {
						ui.Box().Style(s.Grow(1))
					}
				})
				if canPost {
					widget.Btn(l10n.CommentWrite(), "edit", widget.BtnS, widget.Secondary, nil, false, func() { n.compose(t, source, trackID, f, nil) })
				}
			})
			ui.Show(func() bool { return len(f.items.Get()) == 0 }, func() {
				ui.Text(func() string {
					switch {
					case f.loading.Get() || f.more.Get():
						return l10n.StateLoading()
					case f.err.Get() != nil:
						return l10n.Why(f.err.Get(), l10n.CommentLoadFailed())
					}
					return l10n.CommentEmpty()
				}).Style(s.MarginTop(36), theme.Text(15, 600, theme.Body), s.TextColor(white(0.5)))
			}, func() {
				place := ui.NewScrollState()
				list := ui.ScrollView().TrackScroll(place).Scrollbars(false)
				laid := list.Size()
				ui.Watch(func() int {
					if laid.Get().Height > 0 && !f.loading.Get() && f.more.Get() && place.MaxY()-place.Y() < 400 {
						return len(f.items.Get())
					}
					return 0
				}, func(near, _ int) {
					if near > 0 {
						n.loadComments(source, trackID, order, f)
					}
				})
				list.Style(s.MarginTop(20), s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
					ui.Column().Style(s.PaddingBottom(80)).Children(func() {
						opening, i := true, 0
						ui.Current().Post(func() { opening = false })
						ui.For(f.items.Get, func(c *shownComment) string { return c.ID }, func(c *shownComment) {
							row := ui.Box().Style(s.Width(s.Fill))
							if opening {
								widget.ComeIn(row, time.Duration(min(i, 8))*30*time.Millisecond)
								i++
							}
							row.Children(func() {
								n.comment(source, trackID, c, canLike, func() { n.compose(t, source, trackID, f, c.Comment) }, canPost)
							})
						})
						ui.Show(f.more.Get, func() {
							ui.Show(f.loading.Get, func() {
								ui.Text(l10n.StateLoading()).Style(s.MarginLeft(44), s.MarginTop(4), theme.Text(13, 500, theme.Body), s.TextColor(white(0.45)))
							}, func() {
								ui.ButtonBase().Label(l10n.ActionLoadMore()).OnClick(func() {
									n.loadComments(source, trackID, order, f)
								}).Group().Style(s.MarginLeft(44), s.MarginTop(4), s.Height(28), s.Align(s.Center)).Children(func() {
									ui.Text(l10n.ActionLoadMore()).Style(
										theme.Text(13, 600, theme.Body), s.TextColor(theme.Accent),
										s.GroupHover(s.TextColor(theme.White)), theme.FadeColors,
									)
								})
							})
						})
					})
				})
				widget.FadeEdges(list, place, 24)
			})
		})
	})
}

func avatarOf(n *Page, c *model.Comment) { avatarSized(n, c, 32) }

func avatarSized(n *Page, c *model.Comment, side float32) {
	if c.UserIcon != "" {
		widget.Cover(n.Artwork, c.UserIcon, side, side/2)
		return
	}
	first := "?"
	for _, r := range c.UserName {
		first = strings.ToUpper(string(r))
		break
	}
	ui.Row().Style(s.Size(side), s.Radius(side/2), s.NoShrink(true), s.Background(white(0.14)), s.Align(s.Center), s.Justify(s.Center)).
		Children(func() { ui.Text(first).Style(theme.Text(side*0.42, 700, theme.Body), s.TextColor(white(0.85))) })
}

func commentMetaTime(c *model.Comment) string {
	tm := l10n.CommentTime(c.Time, time.Now())
	if c.Location != "" {
		if tm != "" {
			return tm + " · " + c.Location
		}
		return c.Location
	}
	return tm
}

func (n *Page) comment(source, trackID string, c *shownComment, canLike bool, reply func(), canReply bool) {
	liked, likes := c.liked, c.likes
	ui.Row().Style(s.PaddingBottom(26), s.Align(s.Start), s.Width(s.Fill)).Children(func() {
		avatarOf(n, c.Comment)
		ui.Column().Style(s.MarginLeft(12), s.Grow(1), s.MinWidth(0)).Children(func() {
			name := c.UserName
			if name == "" {
				name = l10n.CommentAnonymous()
			}
			ui.Text(name).Style(theme.Text(13, 700, theme.Body), s.TextColor(theme.White))
			if strings.TrimSpace(c.Text) != "" {
				ui.Text(c.Text).Selectable().Style(s.MarginTop(4), theme.Text(14, 500, theme.Body), s.SingleLine(false), s.LineHeight(1.57), s.TextColor(white(0.85)), s.SelectionColor(white(0.25)))
			}
			widget.CommentImages(n.Artwork, c.Images, 120, 92, 10, n.PreviewCover, name)
			if q := c.ReplyTo; q != nil {
				if qt := widget.CommentQuoteDisplay(q.Text, q.Images); qt != "" || q.UserName != "" {
					ui.Row().Style(s.MarginTop(8), s.Align(s.Stretch)).Children(func() {
						ui.Box().Style(s.Width(2), s.Radius(1), s.Background(white(0.2)), s.NoShrink(true))
						quoteText(q.UserName, qt, 13)
					})
				}
			}
			ui.Row().Style(s.MarginTop(8), s.Align(s.Center)).Children(func() {
				ui.Text(commentMetaTime(c.Comment)).Style(s.Grow(1), theme.Text(12, 500, theme.Body), s.TextColor(white(0.45)))
				n.commentLikeButton(source, trackID, c.ID, liked, likes, canLike)
				if canReply {
					ui.ButtonBase().Label(l10n.CommentReply()).OnClick(reply).Style(s.MarginLeft(20)).Group().Children(func() {
						ui.Text(l10n.CommentReply()).Style(theme.Text(12, 600, theme.Body), s.TextColor(white(0.55)), s.GroupHover(s.TextColor(white(0.85))), theme.FadeColors)
					})
				}
			})
			n.commentRepliesSection(source, trackID, c, canLike)
		})
	})
}

func (n *Page) commentLikeButton(source, trackID, commentID string, liked *ui.Signal[bool], likes *ui.Signal[int], canLike bool) {
	like := func() {
		if !canLike {
			return
		}
		on, before := !liked.Peek(), likes.Peek()
		liked.Set(on)
		likes.Set(max(likes.Peek()+map[bool]int{true: 1, false: -1}[on], 0))
		n.Content.LikeCommentOf(source, trackID, commentID, on, func(err error) {
			if err != nil {
				liked.Set(!on)
				likes.Set(before)
				if n.Notify != nil {
					n.Notify(l10n.Why(err, l10n.CommentLikeFailed()))
				}
			}
		})
	}
	b := ui.ButtonBase().Label(l10n.ActionLike()).OnClick(like).Style(s.Opacity(0.9))
	if canLike {
		b.Style(s.Hover(s.Opacity(1)))
	} else {
		b.TabStop(false).Style(s.Cursor(s.CursorDefault))
	}
	b.Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
			color := func() s.Color {
				if liked.Get() {
					return theme.Accent
				}
				return white(0.55)
			}
			ui.Dynamic(func() { widget.Icon("thumbs-up", 16, color()) })
			ui.Show(func() bool { return likes.Get() > 0 }, func() {
				ui.Dynamic(func() {
					ui.Text(l10n.ShortCount(likes.Get())).Style(theme.Text(12, 600, theme.Body), s.TextColor(color()))
				})
			})
		})
	})
}

// commentRepliesSection displays inline preview replies and an expandable
// nested floor reply list (supporting replies and replies-to-replies).
func (n *Page) commentRepliesSection(source, trackID string, parent *shownComment, canLike bool) {
	hasReplies := func() bool {
		return parent.repliesTotal.Get() > 0 || len(parent.replies.Get()) > 0
	}
	ui.Show(hasReplies, func() {
		ui.Column().Style(
			s.MarginTop(10), s.Padding(10, 12), s.Radius(12), s.Width(s.Fill),
			s.Align(s.Start), s.Background(white(0.05)), s.Gap(10),
		).Children(func() {
			ui.Show(parent.expanded.Get, func() {
				ui.For(parent.replies.Get, func(r *shownComment) string { return r.ID }, func(r *shownComment) {
					n.floorReplyRow(source, trackID, parent.Comment, r, canLike)
				})
				ui.Show(parent.repliesLoading.Get, func() {
					ui.Text(l10n.StateLoading()).Style(theme.Text(12, 500, theme.Body), s.TextColor(white(0.45)))
				})
				widget.CommentReplyError(parent.repliesErr, white(0.65), func() {
					n.loadFloorReplies(source, trackID, parent, parent.repliesLoaded)
				})
				ui.Row().Style(s.Align(s.Center), s.Gap(16)).Children(func() {
					ui.Show(func() bool { return parent.repliesMore.Get() && !parent.repliesLoading.Get() }, func() {
						ui.ButtonBase().Label(l10n.CommentMoreReplies()).OnClick(func() {
							n.loadFloorReplies(source, trackID, parent, true)
						}).Group().Style(s.Height(24), s.Align(s.Center)).Children(func() {
							ui.Text(l10n.CommentMoreReplies()).Style(
								theme.Text(12, 600, theme.Body), s.TextColor(theme.Accent),
								s.GroupHover(s.TextColor(theme.White)), theme.FadeColors,
							)
						})
					})
					ui.ButtonBase().Label(l10n.CommentHideReplies()).OnClick(func() {
						parent.expanded.Set(false)
					}).Group().Style(s.Height(24), s.Align(s.Center)).Children(func() {
						ui.Text(l10n.CommentHideReplies()).Style(
							theme.Text(12, 600, theme.Body), s.TextColor(white(0.5)),
							s.GroupHover(s.TextColor(white(0.85))), theme.FadeColors,
						)
					})
				})
			}, func() {
				// Collapsed view: show inline preview replies (if any) + expand trigger.
				if len(parent.Replies) > 0 {
					for _, preview := range parent.Replies[:min(2, len(parent.Replies))] {
						quoteText(preview.UserName, widget.CommentQuoteDisplay(preview.Text, preview.Images), 12)
					}
				}
				label := func() string { return l10n.CommentViewReplies(max(parent.repliesTotal.Get(), len(parent.Replies))) }
				ui.ButtonBase().Label(label).OnClick(func() {
					parent.expanded.Set(true)
					if !parent.repliesLoaded {
						n.loadFloorReplies(source, trackID, parent, false)
					}
				}).Group().Style(s.Height(24), s.Align(s.Center)).Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(4)).Children(func() {
						ui.Text(label).Style(
							theme.Text(12, 600, theme.Semi), s.TextColor(theme.Accent),
							s.GroupHover(s.TextColor(theme.White)), theme.FadeColors,
						)
						widget.Icon("chevron-right", 16, theme.Accent).Style(s.Size(12))
					})
				})
			})
		})
	})
}

func (n *Page) floorReplyRow(source, trackID string, parent *model.Comment, r *shownComment, canLike bool) {
	ui.Row().Style(s.Align(s.Start), s.Width(s.Fill)).Children(func() {
		avatarSized(n, r.Comment, 24)
		ui.Column().Style(s.MarginLeft(10), s.Grow(1), s.MinWidth(0)).Children(func() {
			name := r.UserName
			if name == "" {
				name = l10n.CommentAnonymous()
			}
			// Show "@被回复人" explicitly when this is a reply to another reply in the floor.
			nestedReply := r.ReplyTo != nil && r.ReplyTo.UserName != "" &&
				r.ReplyTo.ID != parent.ID && r.ReplyTo.UserName != parent.UserName
			ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Wrap(true)).Children(func() {
				ui.Text(name).Style(theme.Text(12, 700, theme.Body), s.TextColor(theme.White))
				if nestedReply {
					ui.Text("▸ @"+r.ReplyTo.UserName).Style(theme.Text(12, 600, theme.Body), s.TextColor(white(0.55)))
				}
			})
			if strings.TrimSpace(r.Text) != "" {
				ui.Text(r.Text).Selectable().Style(s.MarginTop(3), theme.Text(13, 500, theme.Body), s.SingleLine(false), s.LineHeight(1.5), s.TextColor(white(0.85)), s.SelectionColor(white(0.25)))
			}
			widget.CommentImages(n.Artwork, r.Images, 92, 76, 8, n.PreviewCover, name)
			if nestedReply {
				if qt := widget.CommentQuoteDisplay(r.ReplyTo.Text, r.ReplyTo.Images); qt != "" {
					ui.Row().Style(s.MarginTop(5), s.Align(s.Stretch)).Children(func() {
						ui.Box().Style(s.Width(2), s.Radius(1), s.Background(white(0.18)), s.NoShrink(true))
						quoteText(r.ReplyTo.UserName, qt, 12)
					})
				}
			}
			ui.Row().Style(s.MarginTop(5), s.Align(s.Center)).Children(func() {
				ui.Text(commentMetaTime(r.Comment)).Style(s.Grow(1), theme.Text(11, 500, theme.Body), s.TextColor(white(0.42)))
				n.commentLikeButton(source, trackID, r.ID, r.liked, r.likes, canLike)
			})
		})
	})
}

// quoteText is what a comment replies to: who wrote it, in bold, and what.
func quoteText(name, text string, size float32) {
	ui.RichText(func() {
		if name != "" {
			ui.Text("@" + name + "：").Style(theme.Text(size, 700, theme.Body))
		}
		ui.Text(text)
	}).Style(s.MarginLeft(10), s.Padding(2, 0), theme.Text(size, 500, theme.Body), s.SingleLine(false), s.MaxLines(2), s.LineHeight(1.5), s.TextColor(white(0.6)))
}
