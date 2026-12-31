package online

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	trackmatch "github.com/AleHeinesen/music-track-match/reference/go"
	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

func previewFixture(t *testing.T) (*Content, *plugin.Source, *model.Track) {
	s := startStatsTestPlugin(t, "dest", `
    let n = 0
    export function search({query, kind}) {
        if (query==="counter") return {tracks:[{id:"counter",name:String(n)}]}
        n++
        if (kind!=="tracks") return {albums:[]}
        return {partial:!!host.setting("partial"),tracks:[{id:"n", name:"出航", artists:[{name:host.setting("exact")?"橋本慎":"橋本しん"}], album:{name:"銀河英雄伝説 Die Neue These オリジナルサウンドトラック 1"},duration:252773}]}
    }
    export function qualities(){return [{id:"lossless",available:!host.setting("locked")}]}
    export function comments(){}
    export function stream(){}
    `)
	a := matchingTarget("出航")
	a.Artists = []model.ArtistRef{{Name: "橋本慎"}}
	a.Album.Name = "銀河英雄伝説 Die Neue These オリジナルサウンドトラック 1"
	a.Duration = 252813 * time.Millisecond
	return matchingContent(t, s), s, a
}

func matchSearchCount(t *testing.T, s *plugin.Source) int {
	t.Helper()
	r, err := s.Search("counter", model.SearchTracks, 0)
	if err != nil || len(r.Tracks) != 1 {
		t.Fatal("counter", err)
	}
	n, err := strconv.Atoi(r.Tracks[0].Title)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func previewComment(t *testing.T, c *Content, a *model.Track) CommentTarget {
	t.Helper()
	ch := make(chan []CommentTarget, 1)
	c.CommentSources(a, func(slots []CommentTarget) { ch <- slots })
	slots := <-ch
	if len(slots) != 2 {
		t.Fatal(slots)
	}
	return slots[1]
}

func TestMatchPreviewSharedAcrossViews(t *testing.T) {
	// A = automatic quality, C = comments, Q = manual quality menu.
	for _, order := range []string{"ACQC", "AQCC", "CQC", "QCC"} {
		t.Run(order, func(t *testing.T) {
			c, s, a := previewFixture(t)
			var counts []int
			for _, step := range order {
				switch step {
				case 'A':
					if src, _, _, ok := c.ResolveBestTarget(a); !ok || src != "base" {
						t.Fatalf("automatic selection used suggestion: %s", src)
					}
				case 'C':
					if got := previewComment(t, c, a); got.TrackID != "n" || !got.Approximate || got.Issue.Failed {
						t.Fatalf("comments %+v", got)
					}
				case 'Q':
					if got, ok, err := c.findAlternative(s, a, a.Key(), ""); !ok || err != nil || !got.Approximate || got.TrackID != "n" {
						t.Fatalf("menu %+v %v", got, err)
					}
				}
				counts = append(counts, matchSearchCount(t, s))
			}
			t.Logf("cumulative search calls %s: %v", order, counts)
			if counts[0] == 0 || counts[len(counts)-1] != counts[0] {
				t.Errorf("repeated the same lookup")
			}
			if _, ok := c.PeekMatchMeta(s.ID(), a); ok {
				t.Fatal("preview became verified")
			}
		})
	}
}

func TestRepeatedLimitsIncreaseWaitAndRecover(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := &Content{}
		limited := func(wait time.Duration) {
			t.Helper()
			before := time.Now()
			_, err := sharedMatchRequest(t.Context(), c, "src", "lookup", func(context.Context) (*int, error) { return nil, trackmatch.ErrRateLimited })
			issue := MatchIssueFor(err)
			if !errors.Is(err, trackmatch.ErrRateLimited) || issue.RetryAt.Before(before.Add(wait)) || issue.RetryAt.After(time.Now().Add(wait)) {
				t.Errorf("want %v, got %v", wait, issue.RetryAt.Sub(before))
			}
			_, err = sharedMatchRequest(t.Context(), c, "src", "other", func(context.Context) (*int, error) { t.Error("called while blocked"); return nil, nil })
			if MatchIssueFor(err) != issue {
				t.Fatal("local fast failure changed cooldown")
			}
			time.Sleep(wait)
		}
		for _, secs := range []int{15, 30, 60, 120, 120} {
			limited(time.Duration(secs) * time.Second)
		}
		if _, err := sharedMatchRequest(t.Context(), c, "src", "lookup", func(context.Context) (*int, error) { return new(int), nil }); err != nil {
			t.Fatal(err)
		}
		limited(15 * time.Second)
		time.Sleep(5 * time.Minute)
		limited(15 * time.Second)
	})
}

func TestMatchPreviewNeverAuthorizesPlayback(t *testing.T) {
	c, s, a := previewFixture(t)
	got := previewComment(t, c, a)
	if got.TrackID != "n" || !got.Approximate {
		t.Fatal(got)
	}
	if _, ok := c.PlaybackMatch(s.ID(), "n", a); ok {
		t.Fatal("unchecked suggestion became a playback choice")
	}
	if err := s.SetSetting("locked", "yes"); err != nil {
		t.Fatal(err)
	}
	if alt, ok, err := c.findAlternative(s, a, a.Key(), ""); ok || err != nil {
		t.Fatalf("unplayable option shown: %+v %v", alt, err)
	}
	if _, _, _, ok := c.ResolveAlternativeTarget(a, "base"); ok {
		t.Fatal("fallback used preview")
	}
	if _, ok := c.PeekMatchMeta(s.ID(), a); ok {
		t.Fatal("promoted preview")
	}
}

func TestMatchPreviewIsolation(t *testing.T) {
	for _, change := range []string{"time", "clear", "account", "origin", "language", "mode", "metadata", "partial", "automatic"} {
		t.Run(change, func(t *testing.T) {
			c, s, a := previewFixture(t)
			now := time.Now()
			c.Data.Now = func() time.Time { return now }
			if change == "partial" {
				if err := s.SetSetting("partial", "yes"); err != nil {
					t.Fatal(err)
				}
			}
			if got := previewComment(t, c, a); !got.Approximate {
				t.Fatal(got)
			}
			before := matchSearchCount(t, s)
			switch change {
			case "time":
				now = now.Add(time.Minute)
			case "clear":
				if err := c.Data.Clear(); err != nil {
					t.Fatal(err)
				}
			case "origin", "account":
				c.Account = func(id string) string {
					if change == "origin" && id == "base" || change == "account" && id == "dest" {
						return "other"
					}
					return ""
				}
			case "language":
				c.SetLanguage("en")
			case "mode":
				if err := s.SetSetting("searchMode", "new"); err != nil {
					t.Fatal(err)
				}
			case "metadata":
				a.Duration += time.Second
			case "partial":
				if err := s.SetSetting("partial", ""); err != nil {
					t.Fatal(err)
				}
			}
			if err := s.SetSetting("exact", "yes"); err != nil {
				t.Fatal(err)
			}
			got, ok, err := c.resolveAlternative(t.Context(), s, a, "", change != "automatic")
			if !ok || err != nil || got.Approximate || matchSearchCount(t, s) == before {
				t.Errorf("stale preview %+v %v", got, err)
			}
		})
	}
}

func TestAlternateQualityLimitIsScopedToProvider(t *testing.T) {
	s := startStatsTestPlugin(t, "multisource", `
        export function qualities({id}){
          if(id.startsWith("netease:"))throw Error("HTTP 429")
          return [{id:"high",available:true}]
        }
    `)
	if err := s.SetSetting("searchMode", "alternate"); err != nil {
		t.Fatal(err)
	}
	c := matchingContent(t, s)
	if _, err := c.qualitiesContext(t.Context(), s.ID(), "netease:n", "", true); !errors.Is(err, trackmatch.ErrRateLimited) {
		t.Fatal(err)
	}
	if _, err := c.qualitiesContext(t.Context(), s.ID(), "qq:q", "", true); err != nil {
		t.Errorf("restricted sibling: %v", err)
	}
	if _, err := sharedProviderRequest(t.Context(), c, s.ID(), "netease", "search", func(context.Context) (*int, error) { return new(int), nil }); !errors.Is(err, trackmatch.ErrRateLimited) {
		t.Error("search ignored the provider limit")
	}
}

func TestConcurrentLimitKeepsOneDeadlineAndStrongestReason(t *testing.T) {
	c := &Content{}
	started, release := make(chan struct{}, 2), make(chan error)
	results := make(chan error, 2)
	for _, key := range []string{"first", "second"} {
		go func() {
			_, err := sharedMatchRequest(t.Context(), c, "src", key, func(context.Context) (*int, error) { started <- struct{}{}; return nil, <-release })
			results <- err
		}()
	}
	<-started
	<-started
	release <- trackmatch.ErrRateLimited
	first := MatchIssueFor(<-results)
	release <- model.ErrSourceVerification
	second := MatchIssueFor(<-results)
	if first.RetryAt.IsZero() || first.RetryAt != second.RetryAt || !second.Verification || first.Verification {
		t.Errorf("first %+v second %+v", first, second)
	}
}

func TestOnlyOneProbeAfterCooldown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := &Content{}
		limited := func(context.Context) (*int, error) { return nil, trackmatch.ErrRateLimited }
		_, err := sharedMatchRequest(t.Context(), c, "src", "first", limited)
		time.Sleep(time.Until(MatchIssueFor(err).RetryAt))
		var calls int
		release := make(chan struct{})
		results := make(chan error, 2)
		for _, key := range []string{"song", "album"} {
			go func() {
				_, err := sharedMatchRequest(t.Context(), c, "src", key, func(context.Context) (*int, error) {
					calls++
					<-release
					return nil, model.ErrSourceVerification
				})
				results <- err
			}()
			synctest.Wait()
		}
		close(release)
		for range 2 {
			if issue := MatchIssueFor(<-results); !issue.Verification || time.Until(issue.RetryAt) != 30*time.Second {
				t.Error(issue)
			}
		}
		if calls != 1 {
			t.Errorf("recovery burst sent %d calls", calls)
		}
	})
}

func TestWeakResultCannotHideLaterRestriction(t *testing.T) {
	dst := startStatsTestPlugin(t, "dest", `
        let calls=0
        export function search(){
          if(++calls>1)throw Object.assign(Error("challenge"),{code:"verification_required"})
          return {tracks:[{id:"other",name:"Long Title",artists:[{name:"Someone"}],duration:180000}]}
        }
        export function comments(){}
    `)
	c := matchingContent(t, dst)
	a := matchingTarget("Long Title")
	if got := previewComment(t, c, a); !got.Issue.Verification || got.TrackID != "" {
		t.Errorf("restriction hidden by partial result: %+v", got)
	}
}

// Exhausting a search budget does not establish a miss. A second lookup
// can reuse successful pages and still rank additional queries.
func TestBudgetExhaustionReusesOnlyCompleteSearchPages(t *testing.T) {
	for _, change := range []string{"more-budget", "catalog", "other-track", "expired", "clear", "partial", "failed"} {
		t.Run(change, func(t *testing.T) {
			dst := startStatsTestPlugin(t, "dest", `
                let n=0
                export function search({query}){
                    if(query==="counter")return {tracks:[{id:"counter",name:String(n)}]}
                    n++
                    if(n===1 && host.setting("failed"))throw Error("offline")
                    if(query==="Rain")return {tracks:[{id:"x",name:"Rain",artists:[{name:"Nova"}],duration:180000}]}
                    return {tracks:[],partial:n===1&&!!host.setting("partial")}
                }
            `)
			if err := dst.SetSetting(change, "yes"); err != nil {
				t.Fatal(err)
			}
			c := matchingContent(t, dst)
			now := time.Now()
			c.Data.Now = func() time.Time { return now }
			a := matchingTarget("Rain")
			a.Album = model.AlbumRef{}
			var stats trackmatch.RecallStats
			opts := trackmatch.RecallOptions{MaxCalls: 1, Observe: func(s trackmatch.RecallStats) { stats = s }}
			_, _ = c.recall(t.Context(), dst, a, "", opts)
			if !stats.BudgetExhausted || matchSearchCount(t, dst) != 1 {
				t.Fatalf("first pass %+v", stats)
			}
			switch change {
			case "other-track":
				a.ID = "other"
			case "catalog":
				opts.Catalog = true
			case "expired":
				now = now.Add(time.Minute)
			case "clear":
				if err := c.Data.Clear(); err != nil {
					t.Fatal(err)
				}
			}
			opts.MaxCalls = 3
			rows, err := c.recall(t.Context(), dst, a, "", opts)
			if err != nil || len(rows) != 1 || rows[0].track.ID != "x" {
				t.Fatalf("failed to extend search: %+v %v", rows, err)
			}
			want := 3
			if change == "more-budget" {
				want = 2
			}
			if count := matchSearchCount(t, dst); count != want {
				t.Errorf("got %d searches, want %d", count, want)
			}
		})
	}
}
