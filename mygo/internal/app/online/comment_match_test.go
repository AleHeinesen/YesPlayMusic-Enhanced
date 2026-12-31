package online

import (
	"errors"
	"testing"
	"time"

	trackmatch "github.com/AleHeinesen/music-track-match/reference/go"
	"github.com/qier222/YesPlayMusic/mygo/internal/model"
)

func TestCommentMatchRecoversAfterSharedQualityCooldown(t *testing.T) {
	dst := startStatsTestPlugin(t, "dest", `
 let calls=0
 export function search({query}){
  if(query==="counter")return {tracks:[{id:"counter",name:String(calls)}]}
  if(++calls===1)throw Error("HTTP 429")
  return {tracks:[{id:"song",name:"Rain",artists:[{name:"Nova"}],duration:180000}]}
 }
 export function comments(){}
 export function stream(){}
 `)
	c := matchingContent(t, dst)
	song := matchingTarget("Rain")
	result := make(chan MatchIssue, 1)
	c.AlternativeQualities(song, []string{"base"}, func(_ []AlternativeSource, err error) { result <- MatchIssueFor(err) })
	issue := <-result
	if !issue.Failed || issue.Verification || !issue.RetryAt.After(time.Now()) {
		t.Fatalf("cooldown lost: %+v", issue)
	}
	ch := make(chan []CommentTarget, 1)
	c.CommentSources(song, func(v []CommentTarget) { ch <- v })
	slots := <-ch
	if len(slots) != 2 || slots[1].Issue != issue || slots[1].TrackID != "" {
		t.Fatalf("failed search disguised as a miss: %+v", slots)
	}
	counter, err := dst.Search("counter", model.SearchTracks, 0)
	if err != nil || counter.Tracks[0].Title != "1" {
		t.Fatal("comment lookup bypassed cooldown")
	}
	c.requests.mu.Lock()
	for key, block := range c.requests.cooldown {
		block.until = time.Now().Add(-time.Second)
		c.requests.cooldown[key] = block
	}
	c.requests.mu.Unlock()
	c.CommentSources(song, func(v []CommentTarget) { ch <- v })
	if got := <-ch; got[1].TrackID != "song" || got[1].Issue.Failed {
		t.Fatalf("failed to recover: %+v", got)
	}
}

func TestMatchIssueWaitsForAllLimitedProviders(t *testing.T) {
	first := time.Now().Add(time.Second)
	last := first.Add(time.Second)
	a, b := matchCooldown{until: first, reason: trackmatch.ErrRateLimited}, matchCooldown{until: last, reason: trackmatch.ErrRateLimited}
	for _, err := range []error{errors.Join(a, b), errors.Join(b, a)} {
		if issue := MatchIssueFor(err); issue.RetryAt != last {
			t.Errorf("retried before slower provider was ready: %+v", issue)
		}
		legacy := errors.Join(err, model.ErrSourceSecurityCheck)
		if issue := MatchIssueFor(legacy); !issue.Verification || !issue.CheckOnly || issue.RetryAt != last {
			t.Errorf("lost legacy security check: %+v", issue)
		}
		for _, both := range []error{errors.Join(legacy, model.ErrSourceVerification), errors.Join(model.ErrSourceVerification, legacy)} {
			if issue := MatchIssueFor(both); !issue.Verification || issue.CheckOnly || issue.RetryAt != last {
				t.Errorf("lost explicit verification: %+v", issue)
			}
		}
	}
}

func TestAlbumCommentsRespectTrackLookupCooldown(t *testing.T) {
	dst := startStatsTestPlugin(t, "dest", `
 export function search(){throw Error("HTTP 429")}
 export function comments(){}
 export function albumComments(){}
 `)
	c := matchingContent(t, dst)
	ch := make(chan []CommentTarget, 1)
	c.CommentSources(matchingTarget("Rain"), func(v []CommentTarget) { ch <- v })
	song := <-ch
	ach := make(chan []AlbumCommentTarget, 1)
	c.AlbumCommentSources(&model.Album{Source: "base", ID: "a", Name: "Lights"}, func(v []AlbumCommentTarget) { ach <- v })
	album := <-ach
	if len(album) != 2 || !album[1].Issue.Failed || album[1].Issue.RetryAt.IsZero() || album[1].Issue != song[1].Issue {
		t.Fatalf("album bypassed cooldown: %+v", album)
	}
}
