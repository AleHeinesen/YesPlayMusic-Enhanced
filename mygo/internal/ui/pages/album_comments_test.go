package pages

import (
	"testing"

	"github.com/qier222/YesPlayMusic/mygo/internal/app/online"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

func TestAlbumCommentsIsolateAccountsAndCacheClears(t *testing.T) {
	account := "first"
	posted := make(chan func(), 4)
	p := Pages{App: App{Content: &online.Content{
		Account: func(string) string { return account },
		Data:    &online.Data{Dir: t.TempDir()},
		Plugin:  func(string) *plugin.Source { return nil },
		Post:    func(done func()) { posted <- done },
	}}}
	get := func() *albumCommentFeed { return p.albumFeedOf("multi", "qq:42", "hot") }
	first := get()
	if get() != first {
		t.Fatal("same request lost its pending feed")
	}
	account = "second"
	second := get()
	if second == first {
		t.Fatal("album feed reused across accounts")
	}
	if err := p.Content.Data.Clear(); err != nil {
		t.Fatal(err)
	}
	third := get()
	if third == second || third == first {
		t.Fatal("album feed reused after a cache clear")
	}
	for range 3 {
		(<-posted)()
	}
	if first.err.Peek() != nil || second.err.Peek() != nil || third.err.Peek() == nil {
		t.Fatal("outdated callbacks changed the cached feeds")
	}
}
