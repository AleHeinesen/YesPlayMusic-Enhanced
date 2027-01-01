package online

import (
	"fmt"
	"testing"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/cache"
	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

func unavailableRelease(t *testing.T, from, to, mode string) (*Content, *model.Track) {
	t.Helper()
	prefix := func(source string) string {
		if source == "multisource" {
			return "qq:"
		}
		return ""
	}
	config := fmt.Sprintf("const mode=%q, prefix=%q;", mode, prefix(to))
	base := startStatsTestPlugin(t, from, config+`
export function album({id}){
  if(mode==="limited")throw Error("HTTP 429")
  if(mode==="error")throw Error("timeout")
  if(mode==="origin-year")return {album:{id,released:"2023-01-01"},tracks:[]}
  if(mode==="origin-artist")return {album:{id,artists:[{name:"Someone else"}]},tracks:[]}
  return {album:{id:mode==="wrong-page"?"wrong":id,trackCount:mode==="truncated"?1:0},tracks:[]}
}
`)
	destJS := config + `
const artists=[{name:"王欣宇"}]
const release={id:prefix+"74268284",name:"告白",artists,trackCount:2,released:"2018-11-26"}
const song={id:prefix+"1325897842",name:"告白",artists,album:release,duration:249208}
const inst={...song,id:prefix+"1325896841",name:"告白 (伴奏)"}
const other={...song,id:prefix+"1336856449",album:{id:prefix+"75019881",name:"告白"},duration:250798,artists:[{name:"沈以诚"}]}
export function search({kind}){
  if(kind==="albums")return {albums:[]}
  const tracks=[other,inst,song]
  if(mode==="reverse")tracks.reverse()
  if(mode==="rival")tracks.push({...song,id:"other",album:{...release,id:"another"}})
  if(mode==="duplicate-search")tracks.push({...song,id:"other"})
  return {tracks,partial:mode==="partial"}
}
export function album({id}){
  const row={...song}
  if(mode==="id")row.id="other"
  if(mode==="row-album")row.album={...release,name:"Other"}
  if(mode==="unavailable")row.unavailable=true
  if(mode==="wrong-owner")return {album:{...release,artists:other.artists},tracks:[row,inst]}
  if(mode==="artist")row.artists=other.artists
  if(mode==="live")row.name+=" (Live)"
  if(mode==="missing")return {album:release,tracks:[]}
  if(mode==="short")return {album:release,tracks:[row]}
  const second=mode==="duplicate"?{...row,id:"second"}:inst
  return {album:release,tracks:[row,second]}
}
export function stream(){}
`
	if mode != "no-check" {
		destJS += `export function qualities({id}){
  if(mode==="unknown")return []
  if(mode==="unsupported-quality")return [{id:"master",available:true}]
  return [{id:"high",available:mode!=="denied"}]
}
`
	}
	dst := startStatsTestPlugin(t, to, destJS)
	if to == "multisource" {
		if err := dst.SetSetting("searchMode", "qq"); err != nil {
			t.Fatal(err)
		}
	}
	sources := map[string]*plugin.Source{from: base, to: dst}
	c := &Content{
		Data:     &Data{Dir: t.TempDir()},
		Plugin:   func(id string) *plugin.Source { return sources[id] },
		Sources:  func() []*plugin.Source { return []*plugin.Source{base, dst} },
		AutoBest: func() bool { return mode != "reverse" },
	}
	x := &model.Track{
		Source: from, ID: prefix(from) + "origin", Title: "告白",
		Artists:  []model.ArtistRef{{Name: "王欣宇"}},
		Album:    model.AlbumRef{ID: prefix(from) + "15233274", Name: "告白"},
		Duration: 249240 * time.Millisecond, Unavailable: true,
	}
	return c, x
}

func TestUnavailableReleasePlayback(t *testing.T) {
	for _, mode := range []string{"normal", "reverse"} {
		t.Run(mode, func(t *testing.T) {
			c, x := unavailableRelease(t, "kugou-lite", "netease", mode)
			s := &Streams{Audio: cache.NewAudio(t.TempDir()), Delegate: c.PlaybackSource, OverrideQuality: c.PlaybackQualityOverride,
				AutoBestEnabled: c.AutoBest, ResolveBest: c.ResolveBestTarget, FallbackTarget: c.ResolveAlternativeTarget, OpenPlayback: c.OpenPlayback,
				Stream: func(source, id, q string) (*model.AudioStream, error) {
					if source != "netease" || id != "1325897842" || q != "high" {
						return nil, fmt.Errorf("wrong playback target %s/%s/%s", source, id, q)
					}
					return &model.AudioStream{URL: "file:///matched.flac", Quality: q, Type: "flac"}, nil
				}}
			if _, err := s.Resolve(x); err != nil {
				t.Fatal(err)
			}
			alt, ok, err := c.resolveAlternative(t.Context(), c.Plugin("netease"), x, "", true)
			if err != nil || !ok || alt.TrackID != "1325897842" || alt.Approximate || alt.Evidence.SafeForWrite() {
				t.Fatalf("unexpected cached match %+v %v", alt, err)
			}
		})
	}
}

func TestUnavailableReleaseGuards(t *testing.T) {
	for _, mode := range []string{
		"error", "limited", "wrong-page", "truncated", "partial", "origin-year", "origin-artist",
		"rival", "duplicate-search", "duplicate", "id", "artist", "live", "missing", "short", "wrong-owner", "row-album",
		"denied", "unknown", "unavailable", "no-check", "unsupported-quality",
		"playable", "duration", "credits", "edition", "year", "album",
	} {
		t.Run(mode, func(t *testing.T) {
			c, x := unavailableRelease(t, "kugou-lite", "netease", mode)
			switch mode {
			case "playable":
				x.Unavailable = false
			case "duration":
				x.Duration += time.Second
			case "credits":
				x.Artists = append(x.Artists, model.ArtistRef{Name: "Guest"})
			case "edition":
				x.Title += " (Live)"
			case "year":
				x.Year = 2022
			case "album":
				x.Album.Name = "其他专辑"
			}
			alt, ok, err := c.resolveAlternative(t.Context(), c.Plugin("netease"), x, "", false)
			if ok {
				t.Fatalf("unsafe playback target %+v (%v)", alt, err)
			}
			if mode == "limited" && MatchIssueFor(err).RetryAt.IsZero() {
				t.Fatal("lost rate limit")
			}
			if m, hit := c.PeekMatchMeta("netease", x); hit {
				t.Fatalf("cached unsafe match %+v", m)
			}
		})
	}
}

func TestUnavailableReleaseAcrossSources(t *testing.T) {
	sources := []string{"kugou-lite", "netease", "multisource"}
	for _, from := range sources {
		for _, to := range sources {
			if from == to {
				continue
			}
			t.Run(from+"-to-"+to, func(t *testing.T) {
				c, x := unavailableRelease(t, from, to, "normal")
				want, list := "1325897842", "list"
				if to == "multisource" {
					want, list = "qq:"+want, "qq:"+list
				}
				src, id, q, ok := c.ResolveBestTarget(x)
				if !ok || src != to || id != want || q != "high" {
					t.Fatalf("wrong best %s/%s/%s", src, id, q)
				}
				if m, hit := c.PeekMatchMeta(to, x); !hit || m.TrackID != want || m.Approximate || m.Evidence.SafeForWrite() {
					t.Fatalf("bad identity %+v", m)
				}
				if song, err := c.catalogSong(c.Plugin(to), list, x); err == nil || song != nil {
					t.Fatalf("playback authorized a playlist write: %+v", song)
				}
				other := *x
				other.ID += "-other"
				if _, ok := c.PeekMatchMeta(to, &other); ok {
					t.Fatal("different track reused cached playback")
				}
			})
		}
	}
}
