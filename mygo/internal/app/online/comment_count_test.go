package online

import (
	"testing"
	"time"
)

func TestCommentCountScope(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	account := "a"
	c := &Content{Account: func(string) string { return account }}
	restart := func() { c.Data = &Data{Dir: dir, Now: func() time.Time { return now }} }
	restart()
	k := c.CommentScope("multi", "qq:1")
	c.Data.Delete("unrelated")
	if c.CommentScope("multi", "qq:1") != k {
		t.Fatal("unrelated deletion invalidated comments")
	}
	c.SaveCommentCount(k, 0)
	restart()
	if got := c.CommentCount(k); got != 0 {
		t.Fatal(got)
	}
	for _, other := range []CommentScope{c.CommentScope("multi", "netease:1"), c.CommentScope("multi", "qq:2"), c.CommentScope("qq", "qq:1")} {
		if c.CommentCount(other) != -1 {
			t.Fatal("scope collision")
		}
	}
	account = "b"
	if c.CommentCount(c.CommentScope("multi", "qq:1")) != -1 {
		t.Fatal("account collision")
	}
	account = "a"
	now = now.Add(11 * time.Minute)
	if c.CommentCount(k) != -1 {
		t.Fatal("expired")
	}
	if err := c.Data.Clear(); err != nil {
		t.Fatal(err)
	}
	c.SaveCommentCount(k, 99)
	if c.CommentCount(c.CommentScope("multi", "qq:1")) != -1 {
		t.Fatal("late write")
	}
}
