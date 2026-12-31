package pages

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

const keptAlbumFeeds = 12

type albumFeedKey struct {
	scope online.CommentScope
	order string
}

type albumCommentFeed struct {
	key     albumFeedKey
	created time.Time
	items   *ui.Signal[[]*albumShownComment]
	total   *ui.Signal[int]
	more    *ui.Signal[bool]
	loading *ui.Signal[bool]
	err     *ui.Signal[error]
	sorts   *ui.Signal[[]string]
	cursor  string
}

type albumShownComment struct {
	*model.Comment
	expanded       *ui.Signal[bool]
	replies        *ui.Signal[[]*albumShownComment]
	repliesTotal   *ui.Signal[int]
	repliesMore    *ui.Signal[bool]
	repliesLoading *ui.Signal[bool]
	repliesErr     *ui.Signal[error]
	repliesCursor  string
	repliesLoaded  bool
}

func albumShown(c *model.Comment) *albumShownComment {
	previews := make([]*albumShownComment, 0, len(c.Replies))
	for _, r := range c.Replies {
		previews = append(previews, albumShown(r))
	}
	total := max(c.ReplyCount, len(previews))
	return &albumShownComment{
		Comment:        c,
		expanded:       ui.NewSignal(false),
		replies:        ui.NewSignalFunc(previews, nil),
		repliesTotal:   ui.NewSignal(total),
		repliesMore:    ui.NewSignal(total > len(previews)),
		repliesLoading: ui.NewSignal(false),
		repliesErr:     ui.NewSignal[error](nil),
	}
}

func (p *Pages) albumFeedOf(source, albumID, sort string) *albumCommentFeed {
	key := albumFeedKey{p.Content.CommentScope(source, albumID), sort}
	i := slices.Index(p.albumFeedKeys, key)
	if i >= 0 {
		p.albumFeedKeys = slices.Delete(p.albumFeedKeys, i, i+1)
		if f := p.albumFeeds[key]; f.err.Peek() == nil && time.Since(f.created) < online.CommentFresh {
			p.albumFeedKeys = append(p.albumFeedKeys, key)
			return f
		}
	}
	if len(p.albumFeedKeys) >= keptAlbumFeeds {
		delete(p.albumFeeds, p.albumFeedKeys[0])
		p.albumFeedKeys = slices.Delete(p.albumFeedKeys, 0, 1)
	}
	f := &albumCommentFeed{
		key:     key,
		created: time.Now(),
		items:   ui.NewSignalFunc[[]*albumShownComment](nil, nil),
		total:   ui.NewSignal(0),
		more:    ui.NewSignal(true),
		loading: ui.NewSignal(true),
		err:     ui.NewSignal[error](nil),
		sorts:   ui.NewSignalFunc([]string{"hot", "new"}, slices.Equal),
	}
	if p.albumFeeds == nil {
		p.albumFeeds = map[albumFeedKey]*albumCommentFeed{}
	}
	p.albumFeeds[key], p.albumFeedKeys = f, append(p.albumFeedKeys, key)
	p.askAlbumComments(source, albumID, f)
	return f
}

func (p *Pages) loadAlbumComments(source, albumID string, f *albumCommentFeed) {
	if f.loading.Peek() || !f.more.Peek() {
		return
	}
	f.loading.Set(true)
	p.askAlbumComments(source, albumID, f)
}

func (p *Pages) askAlbumComments(source, albumID string, f *albumCommentFeed) {
	p.Content.AlbumCommentsOf(source, albumID, f.key.order, len(f.items.Peek()), f.cursor, func(page *model.CommentPage, err error) {
		f.loading.Set(false)
		if p.albumFeeds[f.key] != f || p.Content.CommentScope(source, albumID) != f.key.scope {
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
		items := slices.Clone(f.items.Peek())
		seen := map[string]bool{}
		for _, c := range items {
			seen[c.ID] = true
		}
		added := 0
		for _, c := range page.Comments {
			if !seen[c.ID] {
				seen[c.ID] = true
				items = append(items, albumShown(c))
				added++
			}
		}
		f.cursor = page.Cursor
		f.more.Set(page.More && added > 0)
		if page.TotalKnown || page.Total > 0 {
			f.total.Set(page.Total)
		}
		f.items.Set(items)
	})
}

func (p *Pages) loadAlbumFloorReplies(source, albumID string, parent *albumShownComment, more bool) {
	if parent.repliesLoading.Peek() {
		return
	}
	if !p.Content.SourceCan(source, "albumCommentReplies") {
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
	p.Content.AlbumCommentRepliesOf(source, albumID, parent.ID, cursor, offset, parent.Context, func(page *model.CommentPage, err error) {
		parent.repliesLoading.Set(false)
		if err != nil || page == nil {
			parent.repliesErr.Set(err)
			parent.repliesMore.Set(false)
			return
		}
		parent.repliesLoaded = true
		var items []*albumShownComment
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
				items = append(items, albumShown(r))
				added++
			}
		}
		if !more && len(items) == 0 && len(parent.Replies) > 0 {
			for _, r := range parent.Replies {
				items = append(items, albumShown(r))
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

func albumSortOrderLabel(key string) string {
	switch key {
	case "recommend":
		return l10n.CommentSortRecommend()
	case "new":
		return l10n.CommentSortLatest()
	default:
		return l10n.CommentSortHot()
	}
}

func (p *Pages) albumCommentsPane(a *model.Album, cmtTotal *ui.Signal[int]) {
	initialList := p.Content.AlbumCommentSourceSlots(a)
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
			p.Content.ResolveAlbumCommentSources(a, []online.AlbumCommentTarget{ct}, func(result []online.AlbumCommentTarget) {
				if livePage {
					next := slices.Clone(targets.Peek())
					next[i] = result[0]
					targets.Set(next)
				}
			})
			return
		}
	}

	p.Content.AlbumCommentSources(a, func(list []online.AlbumCommentTarget) {
		if livePage && len(list) > 0 {
			targets.Set(list)
		}
	})

	currentTarget := func() online.AlbumCommentTarget {
		list := targets.Get()
		if len(list) == 0 {
			return online.AlbumCommentTarget{}
		}
		if want := activeSrc.Get(); want != "" {
			for _, ct := range list {
				if ct.Source == want {
					return ct
				}
			}
		}
		for _, ct := range list {
			if ct.AlbumID != "" && !ct.Unsupported {
				return ct
			}
		}
		return list[0]
	}
	targetOf := func(srcID string) online.AlbumCommentTarget {
		for _, ct := range targets.Get() {
			if ct.Source == srcID {
				return ct
			}
		}
		return online.AlbumCommentTarget{Source: srcID}
	}

	ui.Column().Style(s.Size(s.Fill), s.MinHeight(0)).Children(func() {
		// Always show all enabled platforms so users can see every source's status.
		ui.Show(func() bool { return len(targets.Get()) > 0 }, func() {
			ui.Row().Style(s.MarginTop(12), s.Gap(8), s.Wrap(true), s.NoShrink(true)).Children(func() {
				ui.For(targets.Get, func(ct online.AlbumCommentTarget) string { return ct.Source }, func(ct online.AlbumCommentTarget) {
					srcID := ct.Source
					on := func() bool { return currentTarget().Source == srcID }
					missing := func() bool {
						cur := targetOf(srcID)
						return !cur.Loading && (cur.Unsupported || cur.AlbumID == "")
					}
					ui.ButtonBase().Label(ct.SourceName).AccessSelected(on).OnClick(func() {
						activeSrc.Set(srcID)
					}).Group().Style(widget.Press(0.95)).Children(func() {
						ui.Row().Style(
							s.Height(28), s.PaddingX(12), s.Radius(14), s.Align(s.Center), s.Gap(6),
							s.Background(theme.White.Alpha(0.08)), s.GroupHover(s.Background(theme.White.Alpha(0.14))),
							s.When(on, s.Background(theme.White)), theme.FadeColors,
						).Children(func() {
							ui.Text(ct.SourceName).Style(
								theme.Text(12, 700, theme.Semi),
								s.TextColor(theme.White.Alpha(0.8)),
								s.When(missing, s.TextColor(theme.White.Alpha(0.48))),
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

		// Compact notice only for low-confidence (Tier 1) approximate album matches.
		ui.DynamicOn(currentTarget, func(ct online.AlbumCommentTarget) {
			if !ct.Approximate {
				return
			}
			ui.Row().Style(s.MarginTop(10), s.Align(s.Center), s.Gap(6), s.Width(s.Fill), s.NoShrink(true)).Children(func() {
				ui.Box().Style(
					s.NoShrink(true), s.Padding(1, 6), s.Radius(4),
					s.Background(s.RGBA(245, 166, 35, 0.18)),
				).Children(func() {
					ui.Text(l10n.MatchApproximate()).Style(theme.Text(11, 600, theme.Semi), s.TextColor(s.RGB(245, 180, 70)))
				})
				if ct.MatchSummary != "" {
					ui.Text(l10n.MatchMatchedFrom(ct.MatchSummary)).Style(
						s.Grow(1), s.MinWidth(0),
						theme.Text(12, 500, theme.Body), s.TextColor(detailFaint),
					)
				}
			})
		})

		type albumFeedState struct {
			source      string
			albumID     string
			order       string
			loading     bool
			unsupported bool
			issue       online.MatchIssue
		}
		ui.DynamicOn(func() albumFeedState {
			ct := currentTarget()
			return albumFeedState{
				source:      ct.Source,
				albumID:     ct.AlbumID,
				order:       selectedSort.For(ct.Source).Get(),
				loading:     ct.Loading,
				unsupported: ct.Unsupported,
				issue:       ct.Issue,
			}
		}, func(state albumFeedState) {
			if state.issue.Failed || state.loading || state.unsupported || state.albumID == "" {
				cmtTotal.Set(0)
			}
			if state.issue.Failed {
				attempted.Notice(state.source, state.issue, func() { retry(state.source) })
				return
			}
			if state.loading {
				ui.Text(l10n.StateLoading()).Style(s.MarginTop(32), theme.Text(15, 600, theme.Body), s.TextColor(detailFaint))
				return
			}
			if state.unsupported {
				ui.Text(l10n.CommentPluginUnsupported()).Style(s.MarginTop(32), theme.Text(15, 600, theme.Body), s.TextColor(detailFaint))
				return
			}
			if state.albumID == "" {
				ui.Text(l10n.CommentUnavailable()).Style(s.MarginTop(32), theme.Text(15, 600, theme.Body), s.TextColor(detailFaint))
				return
			}
			source, albumID, order := state.source, state.albumID, state.order
			f := p.albumFeedOf(source, albumID, order)
			// Only the selected feed may update the album header. A request for a
			// previous tab can still finish and populate its own cache.
			ui.Watch(f.total.Get, func(total, _ int) { cmtTotal.Set(total) })
			hotFeed := p.albumFeeds[albumFeedKey{f.key.scope, "hot"}]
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
			ui.Row().Style(s.Height(36), s.MarginTop(6), s.Align(s.Center), s.Gap(16), s.NoShrink(true)).Children(func() {
				ui.Dynamic(func() {
					orders := sortsList()
					if len(orders) == 0 {
						orders = []string{"hot", "new"}
					}
					for _, key := range orders {
						k := key
						label := albumSortOrderLabel(k)
						on := k == order
						ui.ButtonBase().Label(label).AccessSelected(func() bool { return on }).OnClick(func() { selectedSort.For(source).Set(k) }).Group().Children(func() {
							look := s.Of(s.TextColor(detailFaint), s.GroupHover(s.TextColor(detailMuted)))
							if on {
								look = s.TextColor(theme.Ink)
							}
							ui.Text(label).Style(theme.Text(14, 700, theme.Body), look, theme.FadeColors)
						})
					}
				})
				ui.Dynamic(func() {
					if total := f.total.Get(); total > 0 {
						ui.Text(l10n.CountCommentsShort(total)).Style(s.Grow(1), s.TextAlign(s.End), theme.Text(13, 500, theme.Body), s.TextColor(detailFaint))
					} else {
						ui.Box().Style(s.Grow(1))
					}
				})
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
				}).Style(s.MarginTop(32), theme.Text(15, 600, theme.Body), s.TextColor(detailFaint))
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
						p.loadAlbumComments(source, albumID, f)
					}
				})
				list.Style(s.MarginTop(12), s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
					ui.Column().Style(s.PaddingBottom(barInset + 40)).Children(func() {
						ui.For(f.items.Get, func(c *albumShownComment) string { return c.ID }, func(c *albumShownComment) {
							p.albumCommentRow(source, albumID, c)
						})
						ui.Show(f.more.Get, func() {
							ui.Show(f.loading.Get, func() {
								ui.Text(l10n.StateLoading()).Style(s.MarginLeft(44), s.MarginTop(4), theme.Text(13, 500, theme.Body), s.TextColor(detailFaint))
							}, func() {
								ui.ButtonBase().Label(l10n.ActionLoadMore()).OnClick(func() {
									p.loadAlbumComments(source, albumID, f)
								}).Group().Style(s.MarginLeft(44), s.MarginTop(4), s.Height(28), s.Align(s.Center)).Children(func() {
									ui.Text(l10n.ActionLoadMore()).Style(
										theme.Text(13, 600, theme.Body), s.TextColor(theme.Accent),
										s.GroupHover(s.TextColor(theme.Ink)), theme.FadeColors,
									)
								})
							})
						})
					})
				})
				trackFade(place)
			})
		})
	})
}

func (p *Pages) albumCommentAvatar(c *model.Comment, side float32) {
	if c.UserIcon != "" {
		widget.Cover(p.Artwork, c.UserIcon, side, side/2)
		return
	}
	first := "?"
	for _, r := range c.UserName {
		first = strings.ToUpper(string(r))
		break
	}
	ui.Row().Style(s.Size(side), s.Radius(side/2), s.NoShrink(true), s.Background(theme.White.Alpha(0.14)), s.Align(s.Center), s.Justify(s.Center)).
		Children(func() { ui.Text(first).Style(theme.Text(side*0.42, 700, theme.Body), s.TextColor(theme.Ink)) })
}

func albumCommentMetaTime(c *model.Comment) string {
	tm := l10n.CommentTime(c.Time, time.Now())
	if c.Location != "" {
		if tm != "" {
			return tm + " · " + c.Location
		}
		return c.Location
	}
	return tm
}

func (p *Pages) albumCommentRow(source, albumID string, c *albumShownComment) {
	ui.Row().Style(s.PaddingBottom(24), s.Align(s.Start), s.Width(s.Fill)).Children(func() {
		p.albumCommentAvatar(c.Comment, 32)
		ui.Column().Style(s.MarginLeft(12), s.Grow(1), s.MinWidth(0)).Children(func() {
			name := c.UserName
			if name == "" {
				name = l10n.CommentAnonymous()
			}
			ui.Text(name).Style(theme.Text(13, 700, theme.Body), s.TextColor(theme.Ink))
			if strings.TrimSpace(c.Text) != "" {
				ui.Text(c.Text).Selectable().Style(
					s.MarginTop(4), theme.Text(14, 500, theme.Body), s.SingleLine(false), s.LineHeight(1.57),
					s.TextColor(theme.White.Alpha(0.86)), s.SelectionColor(theme.Accent.Alpha(0.35)),
				)
			}
			widget.CommentImages(p.Artwork, c.Images, 120, 92, 10, p.PreviewCover, name)
			if q := c.ReplyTo; q != nil {
				if qt := widget.CommentQuoteDisplay(q.Text, q.Images); qt != "" || q.UserName != "" {
					ui.Row().Style(s.MarginTop(8), s.Align(s.Stretch)).Children(func() {
						ui.Box().Style(s.Width(2), s.Radius(1), s.Background(theme.White.Alpha(0.2)), s.NoShrink(true))
						albumQuoteText(q.UserName, qt, 13)
					})
				}
			}
			ui.Row().Style(s.MarginTop(8), s.Align(s.Center)).Children(func() {
				ui.Text(albumCommentMetaTime(c.Comment)).Style(s.Grow(1), theme.Text(12, 500, theme.Body), s.TextColor(detailFaint))
				if c.Likes > 0 {
					ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
						widget.Icon("thumbs-up", 16, detailFaint)
						ui.Text(l10n.ShortCount(c.Likes)).Style(theme.Text(12, 600, theme.Body), s.TextColor(detailFaint))
					})
				}
			})
			p.albumCommentRepliesSection(source, albumID, c)
		})
	})
}

func (p *Pages) albumCommentRepliesSection(source, albumID string, parent *albumShownComment) {
	hasReplies := func() bool {
		return parent.repliesTotal.Get() > 0 || len(parent.replies.Get()) > 0
	}
	ui.Show(hasReplies, func() {
		ui.Column().Style(
			s.MarginTop(10), s.Padding(10, 12), s.Radius(12), s.Width(s.Fill),
			s.Align(s.Start), s.Background(theme.White.Alpha(0.05)), s.Gap(10),
		).Children(func() {
			ui.Show(parent.expanded.Get, func() {
				ui.For(parent.replies.Get, func(r *albumShownComment) string { return r.ID }, func(r *albumShownComment) {
					p.albumFloorReplyRow(parent.Comment, r)
				})
				ui.Show(parent.repliesLoading.Get, func() {
					ui.Text(l10n.StateLoading()).Style(theme.Text(12, 500, theme.Body), s.TextColor(detailFaint))
				})
				widget.CommentReplyError(parent.repliesErr, detailMuted, func() {
					p.loadAlbumFloorReplies(source, albumID, parent, parent.repliesLoaded)
				})
				ui.Row().Style(s.Align(s.Center), s.Gap(16)).Children(func() {
					ui.Show(func() bool { return parent.repliesMore.Get() && !parent.repliesLoading.Get() }, func() {
						ui.ButtonBase().Label(l10n.CommentMoreReplies()).OnClick(func() {
							p.loadAlbumFloorReplies(source, albumID, parent, true)
						}).Group().Style(s.Height(24), s.Align(s.Center)).Children(func() {
							ui.Text(l10n.CommentMoreReplies()).Style(
								theme.Text(12, 600, theme.Body), s.TextColor(theme.Accent),
								s.GroupHover(s.TextColor(theme.Ink)), theme.FadeColors,
							)
						})
					})
					ui.ButtonBase().Label(l10n.CommentHideReplies()).OnClick(func() {
						parent.expanded.Set(false)
					}).Group().Style(s.Height(24), s.Align(s.Center)).Children(func() {
						ui.Text(l10n.CommentHideReplies()).Style(
							theme.Text(12, 600, theme.Body), s.TextColor(detailFaint),
							s.GroupHover(s.TextColor(detailMuted)), theme.FadeColors,
						)
					})
				})
			}, func() {
				if len(parent.Replies) > 0 {
					for _, preview := range parent.Replies[:min(2, len(parent.Replies))] {
						albumQuoteText(preview.UserName, widget.CommentQuoteDisplay(preview.Text, preview.Images), 12)
					}
				}
				label := func() string { return l10n.CommentViewReplies(max(parent.repliesTotal.Get(), len(parent.Replies))) }
				ui.ButtonBase().Label(label).OnClick(func() {
					parent.expanded.Set(true)
					if !parent.repliesLoaded {
						p.loadAlbumFloorReplies(source, albumID, parent, false)
					}
				}).Group().Style(s.Height(24), s.Align(s.Center)).Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(4)).Children(func() {
						ui.Text(label).Style(
							theme.Text(12, 600, theme.Semi), s.TextColor(theme.Accent),
							s.GroupHover(s.TextColor(theme.Ink)), theme.FadeColors,
						)
						widget.Icon("chevron-right", 16, theme.Accent).Style(s.Size(12))
					})
				})
			})
		})
	})
}

func (p *Pages) albumFloorReplyRow(parent *model.Comment, r *albumShownComment) {
	ui.Row().Style(s.Align(s.Start), s.Width(s.Fill)).Children(func() {
		p.albumCommentAvatar(r.Comment, 24)
		ui.Column().Style(s.MarginLeft(10), s.Grow(1), s.MinWidth(0)).Children(func() {
			name := r.UserName
			if name == "" {
				name = l10n.CommentAnonymous()
			}
			nestedReply := r.ReplyTo != nil && r.ReplyTo.UserName != "" &&
				r.ReplyTo.ID != parent.ID && r.ReplyTo.UserName != parent.UserName
			ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Wrap(true)).Children(func() {
				ui.Text(name).Style(theme.Text(12, 700, theme.Body), s.TextColor(theme.Ink))
				if nestedReply {
					ui.Text("▸ @"+r.ReplyTo.UserName).Style(theme.Text(12, 600, theme.Body), s.TextColor(detailFaint))
				}
			})
			if strings.TrimSpace(r.Text) != "" {
				ui.Text(r.Text).Selectable().Style(
					s.MarginTop(3), theme.Text(13, 500, theme.Body), s.SingleLine(false), s.LineHeight(1.5),
					s.TextColor(theme.White.Alpha(0.86)), s.SelectionColor(theme.Accent.Alpha(0.35)),
				)
			}
			widget.CommentImages(p.Artwork, r.Images, 92, 76, 8, p.PreviewCover, name)
			if nestedReply {
				if qt := widget.CommentQuoteDisplay(r.ReplyTo.Text, r.ReplyTo.Images); qt != "" {
					ui.Row().Style(s.MarginTop(5), s.Align(s.Stretch)).Children(func() {
						ui.Box().Style(s.Width(2), s.Radius(1), s.Background(theme.White.Alpha(0.18)), s.NoShrink(true))
						albumQuoteText(r.ReplyTo.UserName, qt, 12)
					})
				}
			}
			ui.Row().Style(s.MarginTop(5), s.Align(s.Center)).Children(func() {
				ui.Text(albumCommentMetaTime(r.Comment)).Style(s.Grow(1), theme.Text(11, 500, theme.Body), s.TextColor(detailFaint))
				if r.Likes > 0 {
					ui.Row().Style(s.Align(s.Center), s.Gap(5)).Children(func() {
						widget.Icon("thumbs-up", 16, detailFaint).Style(s.Size(14))
						ui.Text(l10n.ShortCount(r.Likes)).Style(theme.Text(11, 600, theme.Body), s.TextColor(detailFaint))
					})
				}
			})
		})
	})
}

func albumQuoteText(name, text string, size float32) {
	ui.RichText(func() {
		if name != "" {
			ui.Text("@" + name + "：").Style(theme.Text(size, 700, theme.Body))
		}
		ui.Text(text)
	}).Style(s.MarginLeft(10), s.Padding(2, 0), theme.Text(size, 500, theme.Body), s.SingleLine(false), s.MaxLines(2), s.LineHeight(1.5), s.TextColor(detailMuted))
}
