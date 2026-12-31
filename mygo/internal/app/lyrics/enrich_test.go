package lyrics

import (
	"context"
	"testing"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
)

func TestShowOriginalBeforeTranslationAndCancelStaleReads(t *testing.T) {
	for _, mode := range []string{"finish", "switch", "reload", "clear", "queued"} {
		t.Run(mode, func(t *testing.T) {
			posted := make(chan func(), 4)
			run := func() {
				select {
				case f := <-posted:
					f()
				case <-time.After(2 * time.Second):
					t.Fatal("missing UI callback")
				}
			}
			l := New(func(s *model.Track) *model.Lyrics { return &model.Lyrics{Lines: []model.LyricLine{{Text: s.ID}}} }, func(f func()) { posted <- f })
			started := make(chan context.Context, 2)
			finish := make(chan struct{})
			l.Enrich = func(ctx context.Context, s *model.Track, base *model.Lyrics) *model.Lyrics {
				if s.ID != "a" {
					return base
				}
				started <- ctx
				select {
				case <-ctx.Done():
					return base
				case <-finish:
				}
				return &model.Lyrics{Lines: []model.LyricLine{{Text: s.ID, Translation: "补充"}}}
			}
			l.Show(&model.Track{ID: "a", Source: "one"})
			run()
			if l.Loading().Get() || l.Lines().Get()[0].Text != "a" || l.Lines().Get()[0].Translation != "" {
				t.Fatal("delayed original")
			}
			var ctx context.Context
			select {
			case ctx = <-started:
			case <-time.After(time.Second):
				t.Fatal("translation not started")
			}
			switch mode {
			case "finish":
				close(finish)
				run()
				if l.Lines().Get()[0].Translation != "补充" {
					t.Fatal("not updated")
				}
				return
			case "switch":
				l.Show(&model.Track{ID: "b", Source: "one"})
			case "reload":
				l.Reload()
			case "clear":
				l.Show(nil)
			case "queued":
				close(finish)
				var stale func()
				select {
				case stale = <-posted:
				case <-time.After(time.Second):
					t.Fatal("no enrichment callback")
				}
				l.Show(nil)
				stale()
				if l.Words() != nil {
					t.Fatal("stale translation resurrected song")
				}
			}
			select {
			case <-ctx.Done():
			case <-time.After(time.Second):
				t.Fatal("stale work still running")
			}
			if mode == "switch" {
				run()
				if l.Words().Lines[0].Text != "b" {
					t.Fatal("stale result")
				}
			}
		})
	}
}

func TestRefreshTranslationWithoutReloadingTheOriginal(t *testing.T) {
	posted := make(chan func(), 3)
	read := make(chan struct{}, 3)
	l := New(func(s *model.Track) *model.Lyrics {
		read <- struct{}{}
		return &model.Lyrics{Lines: []model.LyricLine{{Text: s.ID}}}
	}, func(f func()) { posted <- f })
	run := func() {
		select {
		case f := <-posted:
			f()
		case <-time.After(2 * time.Second):
			t.Fatal("missing update")
		}
	}
	l.Show(&model.Track{ID: "current", Source: "one"})
	run()
	l.Enrich = func(ctx context.Context, s *model.Track, base *model.Lyrics) *model.Lyrics {
		return &model.Lyrics{Lines: []model.LyricLine{{Text: s.ID, Translation: "补充"}}}
	}
	l.RefreshTranslation()
	run()
	if len(read) != 1 || l.Lines().Get()[0].Translation != "补充" {
		t.Fatal("reread the original")
	}
}
