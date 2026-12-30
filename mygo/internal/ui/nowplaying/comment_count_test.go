package nowplaying

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/qier222/YesPlayMusic/mygo/internal/app/online"
	"github.com/qier222/YesPlayMusic/mygo/internal/model"
)

func TestCommentCounts(t *testing.T) {
	n := &Page{Content: &online.Content{Data: &online.Data{}}}
	for _, src := range []string{"kugou-lite", "netease", "multisource-qq", "multisource-netease"} {
		k := n.Content.CommentScope(src, "song")
		for _, v := range [][3]int{{1, 2, 2}, {0, 6, 6}, {100, 80, 20}, {100, 0, 0}, {0, 365, 20}, {0, 9, 1}} {
			c := newCommentCount(k, -1)
			st := model.TrackStats{CommentKey: k.Key, Comments: v[0]}
			if c.value(st) != v[0] {
				t.Fatal("preview")
			}
			c.accept(n.Content, 2, &model.CommentPage{Total: v[1], TotalKnown: true}, v[2])
			c.accept(n.Content, 1, &model.CommentPage{Total: 999}, 1)
			c.accept(n.Content, 3, &model.CommentPage{}, 0)
			if c.value(st) != v[1] || n.Content.CommentCount(k) != v[1] {
				t.Fatalf("%s %v got %d", src, v, c.value(st))
			}
		}
	}
}

func TestCommentPosts(t *testing.T) {
	n := &Page{Content: &online.Content{Data: &online.Data{}}}
	c := newCommentCount(n.Content.CommentScope("a", "1"), 9)
	parent := shown(&model.Comment{ID: "p"})
	f := &feed{count: c, items: ui.NewSignalFunc([]*shownComment{parent}, nil)}
	for range 2 {
		n.recordPost(f, parent.Comment, &model.Comment{ID: "r"})
	}
	if parent.repliesTotal.Peek() != 1 || len(f.items.Peek()) != 1 || c.total.Peek() != 9 {
		t.Fatal("reply counted as root")
	}
	for range 2 {
		n.recordPost(f, nil, &model.Comment{ID: "q"})
	}
	if c.total.Peek() != 10 || len(f.items.Peek()) != 2 {
		t.Fatal("duplicate root")
	}
}

func TestCommentSelectionAndCachedSort(t *testing.T) {
	n := &Page{Content: &online.Content{Data: &online.Data{}}, feeds: map[feedKey]*feed{}, selectedCount: ui.NewSignal[*commentCount](nil)}
	a := n.Content.CommentScope("multisource", "qq:1")
	b := n.Content.CommentScope("multisource", "netease:1")
	primary := newCommentCount(a, 9)
	n.primaryCount = ui.NewSignal(primary)
	other := n.countFor(b)
	if other.value(model.TrackStats{CommentKey: a.Key, Comments: 9}) != 0 {
		t.Fatal("foreign preview")
	}
	for _, order := range []string{"hot", "new"} {
		key := feedKey{b, order}
		n.feeds[key] = &feed{count: other, err: ui.NewSignal[error](nil)}
		n.feedKeys = append(n.feedKeys, key)
	}
	for _, order := range []string{"hot", "new", "hot"} {
		f := n.feedOf("multisource", "netease:1", order)
		n.selectedCount.Set(f.count)
		other.accept(n.Content, 2, &model.CommentPage{Total: 365}, 20)
		primary.accept(n.Content, 1, &model.CommentPage{Total: 23}, 1)
		if n.commentCount() != 365 {
			t.Fatal("selection overwritten")
		}
		n.selectedCount.Set(nil)
		if n.commentCount() != 23 {
			t.Fatal("primary not restored")
		}
	}
	rows := mergeComments(nil, []*model.Comment{{ID: "1", ReplyCount: 10}, {ID: "1"}, {ID: "2"}})
	rows = mergeComments(rows, []*model.Comment{{ID: "2"}})
	unknown := newCommentCount(a, -1)
	unknown.accept(n.Content, 1, &model.CommentPage{}, len(rows))
	if unknown.value(model.TrackStats{}) != 2 || unknown.value(model.TrackStats{CommentKey: a.Key, Comments: 10}) != 10 {
		t.Fatal("lower bound")
	}
}
