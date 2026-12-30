package nowplaying

import (
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/qier222/YesPlayMusic/mygo/internal/app/online"
	"github.com/qier222/YesPlayMusic/mygo/internal/model"
)

type feedKey struct {
	scope online.CommentScope
	order string
}

// Sorts share the same count but keep independent cursors and rows.
type commentCount struct {
	scope            online.CommentScope
	total, lower     *ui.Signal[int]
	issued, accepted int
	created          time.Time
}

func newCommentCount(k online.CommentScope, total int) *commentCount {
	return &commentCount{scope: k, total: ui.NewSignal(total), lower: ui.NewSignal(0), created: time.Now()}
}

func (n *Page) countFor(k online.CommentScope) *commentCount {
	fresh := func(c *commentCount) bool {
		return c != nil && c.scope == k && time.Since(c.created) < online.CommentFresh
	}
	if n.primaryCount != nil {
		if c := n.primaryCount.Peek(); fresh(c) {
			return c
		}
	}
	for _, f := range n.feeds {
		if fresh(f.count) {
			return f.count
		}
	}
	return newCommentCount(k, n.Content.CommentCount(k))
}

func (c *commentCount) value(st model.TrackStats) int {
	if c == nil {
		return 0
	}
	if v := c.total.Get(); v >= 0 {
		return max(v, c.lower.Get())
	}
	if st.CommentKey == c.scope.Key {
		return max(st.Comments, c.lower.Get())
	}
	return c.lower.Get()
}

func (c *commentCount) accept(content *online.Content, seq int, page *model.CommentPage, rows int) {
	if seq < c.accepted {
		return
	}
	if !page.TotalKnown && page.Total <= 0 {
		c.lower.Set(max(c.lower.Peek(), rows))
		if rows > c.total.Peek() && rows > 0 {
			c.accepted = seq
		}
		return
	}
	c.accepted = seq
	c.lower.Set(rows)
	v := max(page.Total, rows)
	c.total.Set(v)
	content.SaveCommentCount(c.scope, v)
}

func (n *Page) recordPost(f *feed, parent, posted *model.Comment) {
	items := f.items
	total := f.count.total
	if parent != nil {
		found := false
		for _, row := range items.Peek() {
			if row.ID == parent.ID {
				items, total = row.replies, row.repliesTotal
				found = true
				break
			}
		}
		if !found {
			return
		}
	}
	if posted != nil && posted.ID != "" {
		for _, row := range items.Peek() {
			if row.ID == posted.ID {
				return
			}
		}
		items.Set(append([]*shownComment{shown(posted)}, items.Peek()...))
	}
	if parent != nil {
		total.Set(total.Peek() + 1)
		return
	}
	c := f.count
	c.issued++
	c.accepted = c.issued
	if total.Peek() >= 0 {
		total.Set(total.Peek() + 1)
		n.Content.SaveCommentCount(c.scope, total.Peek())
	} else {
		c.lower.Set(max(c.lower.Peek()+1, len(items.Peek())))
	}
}

func mergeComments(current []*shownComment, incoming []*model.Comment) []*shownComment {
	items := slices.Clone(current)
	seen := make(map[string]bool, len(current))
	for _, c := range current {
		seen[c.ID] = true
	}
	for _, c := range incoming {
		if c != nil && c.ID != "" && !seen[c.ID] {
			seen[c.ID] = true
			items = append(items, shown(c))
		}
	}
	return items
}
