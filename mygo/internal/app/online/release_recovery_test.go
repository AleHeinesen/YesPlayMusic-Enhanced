package online

import (
	"fmt"
	"testing"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

// Exercise the actual plugin conversion, search, album, quality and comment
// paths. The first result has a closer duration than most catalog duplicates.
func recoveryFixture(t *testing.T, mode string) (*Content, *plugin.Source, *model.Track) {
	t.Helper()
	const fixture = `
 const artists=[{name:"横山克"}]
 const names=["Crescent Moon-Mobile Suit Gundam : Iron-Blooded Orphans 2","A Letter","Clouds","Overture","Finish","Rainfall","Signal","Daybreak"]
 const title="Iron-Blooded Orphans Original Sound Tracks II"
 let invalid=0
 function page(id) {
  const album={id,name:title,artists,trackCount:8,released:"2017-03-29"}
  return {album,tracks:names.map((name,i)=>({id:id+i,name,artists,album,duration:i?120013+i*9000:(side==="base"?229851:229877)}))}
 }
 export function album({id}){
  if(id==="0"){invalid++; throw Error("404")}
  if(id==="broken")throw Error("timeout")
  if(id==="missing")throw Error("HTTP 404")
  if(id==="blocked")throw Error("HTTP 429")
  return page(id)
 }
 export function search({query,kind}){
  if(query==="counter")return {tracks:[{id:"count",name:String(invalid)}]}
  if(host.setting("offline"))throw Error("offline")
  const p=page("ost")
  if(kind==="albums")return {albums:["unresolved","pending"].includes(mode)?[]:[p.album]}
  if(host.setting("back"))return {tracks:[p.tracks[0]]}
  const album={id:mode==="empty"?"":mode==="failed"?"broken":mode==="blocked"?"blocked":mode==="missing"?"missing":"0",name:"未知专辑"}
  const ghost={...p.tracks[0],id:"ghost",album,name:"Crescent MoonMobile Suit Gundam: Iron-Blooded Orphans 2",duration:229795}
  const real={...p.tracks[0],album:{id:"ost",name:title}}
  if(mode==="competing")return {tracks:[real,page("other").tracks[0]]}
  if(mode==="pending")return {tracks:[{...real,album:{id:"broken",name:title}}]}
  if(mode==="strong-failure")return {tracks:[{...real,id:"unknown",album:{id:"broken",name:title}},real]}
  if(mode==="failed"||mode==="blocked")return {tracks:[ghost,real]}
  if(mode==="reverse")return {tracks:[real,ghost]}
  return {tracks:[ghost]}
 }
 export function qualities(){return [{id:"lossless",available:true}]}
 export function lyrics({id}){return {lrc:id}}
 export function comments(){}
 export function stream(){}
 `
	makeSrc := func(id string) *plugin.Source {
		return startStatsTestPlugin(t, id, fmt.Sprintf("const side=%q,mode=%q;", id, mode)+fixture)
	}
	base, dst := makeSrc("base"), makeSrc("netease")
	c := &Content{Data: &Data{Dir: t.TempDir()}, Plugin: func(id string) *plugin.Source {
		if id == "base" {
			return base
		}
		if id == "netease" {
			return dst
		}
		return nil
	}, Sources: func() []*plugin.Source { return []*plugin.Source{base, dst} }, Post: func(fn func()) { fn() }}
	page, err := base.Album("original")
	if err != nil {
		t.Fatal(err)
	}
	x := page.Tracks[0]
	x.Year = 0
	return c, dst, x
}

func TestRecoverCatalogAlbumAcrossViews(t *testing.T) {
	for _, mode := range []string{"zero", "empty", "reverse", "missing", "failed"} {
		for _, order := range []string{"CQ", "QC", "ACQ"} {
			t.Run(mode+"/"+order, func(t *testing.T) {
				c, s, x := recoveryFixture(t, mode)
				for _, step := range order {
					switch step {
					case 'C':
						if ct := previewComment(t, c, x); ct.Issue.Failed || ct.Approximate || ct.TrackID != "ost0" {
							t.Fatalf("comments %+v", ct)
						}
					case 'A', 'Q':
						alt, ok, err := c.resolveAlternative(t.Context(), s, x, "", step == 'Q')
						if !ok || err != nil || alt.Approximate || alt.TrackID != "ost0" {
							t.Fatalf("quality %c %+v %v", step, alt, err)
						}
					}
				}
				if n := matchSearchCount(t, s); n != 0 {
					t.Errorf("queried placeholder album %d times", n)
				}
				if mode == "failed" || mode == "missing" {
					p := sourceRecallProvider{target: x, space: c.matchSpace(s.ID(), x.Source, "")}
					if _, ok := peekMatch[releaseLink](c.Data, p.releaseKey(), identityPolicy); ok {
						t.Error("partial evidence escaped to other songs on the album")
					}
				}
				if mode == "zero" {
					if err := s.SetSetting("offline", "yes"); err != nil {
						t.Fatal(err)
					}
					c.Data = &Data{Dir: c.Data.Dir}
					if ct := previewComment(t, c, x); ct.Approximate || ct.TrackID != "ost0" {
						t.Errorf("lost verified identity %+v", ct)
					}
					c.TrackOverride = func(string) (model.TrackSourceChoice, bool) {
						return model.TrackSourceChoice{Source: s.ID(), ID: "ost0", Quality: "lossless"}, true
					}
					if lyrics := c.Lyrics(x); lyrics == nil || lyrics.LRC != "ost0" {
						t.Errorf("lyrics used a different target %+v", lyrics)
					}
				}
			})
		}
	}
}

func TestUnverifiedAlbumCannotAuthorizePlayback(t *testing.T) {
	for _, mode := range []string{"unresolved", "blocked", "competing", "strong-failure"} {
		t.Run(mode, func(t *testing.T) {
			c, s, x := recoveryFixture(t, mode)
			if v, ok, err := c.findAlternativeVerified(s, x, x.Key(), ""); ok || mode == "blocked" && MatchIssueFor(err).RetryAt.IsZero() {
				t.Fatalf("automatic choice %+v %v", v, err)
			}
			if m, hit := c.PeekMatchMeta(s.ID(), x); hit {
				t.Fatalf("cached as verified %+v", m)
			}
		})
	}
}

func TestReleaseDatesNeedIndependentTracklistEvidence(t *testing.T) {
	page := func(side, date string, year int) *model.AlbumPage {
		artist := "幻刃网络"
		if side == "netease" {
			artist += "（FantaBlade）"
		}
		ar := []model.ArtistRef{{Name: artist}}
		al := &model.Album{Source: side, ID: side, Name: "ICEY OST", Artists: ar, Count: 12, Year: year, Released: date}
		p := &model.AlbumPage{Album: al}
		for i, title := range []string{"ICEY", "Lost Woods", "Darkest Dungeon", "Marionette Theater", "Laboratory of Metro", "Moonlight Solitary Bridge", "Tower Bridge", "Ultimopolis Metro Stop", "Reunited with you", "Clock Tower", "Dance with Jack", "The Death of Judas"} {
			d := time.Duration(121+i)*time.Second + 157*time.Millisecond
			if i == 9 {
				d = 103157 * time.Millisecond
			}
			if side == "netease" {
				d -= 32 * time.Millisecond
				if i == 9 {
					title = "Clock\u00a0Tower"
				}
			}
			p.Tracks = append(p.Tracks, &model.Track{Source: side, ID: fmt.Sprint(side, i), Album: model.AlbumRef{ID: side, Name: al.Name}, Title: title, Artists: ar, Duration: d, Number: i + 1})
		}
		return p
	}
	plugins := map[string]*plugin.Source{}
	for _, side := range []string{"base", "netease"} {
		plugins[side] = startStatsTestPlugin(t, side, "export function search(){throw Error('unexpected search')} export function album(){throw Error('unexpected miss')}")
	}
	for _, mode := range []string{"same", "too-late", "live", "remaster", "edition", "order", "missing", "short", "duration", "code", "artist", "disc", "duplicate", "number", "wrong-id", "other-name", "missing-owner", "catalog"} {
		t.Run(mode, func(t *testing.T) {
			left, right := page("base", "2017-07-10", 2017), page("netease", "2016-12-06", 2016)
			switch mode {
			case "too-late":
				right.Album.Released = "2016-01-02"
			case "live":
				right.Tracks[0].Title += " (Live)"
			case "remaster":
				right.Tracks[9].Title += " (Remastered)"
			case "edition":
				right.Album.Name += " (Deluxe)"
			case "order":
				right.Tracks[1], right.Tracks[2] = right.Tracks[2], right.Tracks[1]
			case "missing":
				right.Album.Count++
			case "short":
				for _, v := range []*model.AlbumPage{left, right} {
					v.Tracks = v.Tracks[7:]
					v.Album.Count = 5
				}
			case "duration":
				right.Tracks[4].Duration += time.Second
			case "code":
				left.Tracks[1].ISRC = "USAAA2000001"
				right.Tracks[1].ISRC = "USAAA2000002"
			case "artist":
				right.Tracks[1].Artists = []model.ArtistRef{{Name: "Other"}}
			case "disc":
				left.Tracks[1].Disc = 1
				right.Tracks[1].Disc = 2
			case "duplicate":
				right.Tracks[4].ID = right.Tracks[3].ID
			case "number":
				right.Tracks[4].Number = 6
			case "wrong-id":
				right.Tracks[0].Album.ID = "unrelated"
			case "other-name":
				right.Tracks[1].Title = "Other"
			case "missing-owner":
				left.Album.Artists = nil
			}
			for range 2 {
				c := &Content{Data: &Data{Dir: t.TempDir()}, Plugin: func(id string) *plugin.Source { return plugins[id] }}
				a, b := left, right
				s := c.Plugin(b.Album.Source)
				for _, v := range []*model.AlbumPage{a, b} {
					matchStore(c.Data, c.key(v.Album.Source, "album/"+v.Album.ID), identityPolicy, v, matchGeneration(c.Data))
				}
				x := a.Tracks[len(a.Tracks)-3]
				p := sourceRecallProvider{c: c, src: s, ctx: t.Context(), target: x, space: c.matchSpace(s.ID(), x.Source, ""), remaining: 8, catalog: mode == "catalog"}
				got := p.comparePages(a, []string{b.Album.ID}, titleKey(x))
				if (got != nil) != (mode == "same") {
					t.Fatalf("matched %s -> %s = %t", a.Album.Source, b.Album.Source, got != nil)
				}
				if got != nil {
					for i, r := range a.Tracks {
						m, ok, err := c.matchTrackInSource(s, r, r.Key())
						if !ok || err != nil || m.Approximate || m.TrackID != b.Tracks[i].ID {
							t.Fatalf("track %d %+v %v", i, m, err)
						}
					}
					if _, ok := c.cachedCatalogCandidate("cold", s.ID(), "", x); ok {
						t.Fatal("playback-only date evidence authorized a playlist edit")
					}
				}
				left, right = right, left
			}
		})
	}
}

func TestIncompleteReleaseCanRetryAcrossViews(t *testing.T) {
	c, s, x := recoveryFixture(t, "pending")
	if m, ok, err := c.findAlternative(s, x, x.Key(), ""); err != nil || !ok || !m.Approximate {
		t.Fatalf("lost manual suggestion %+v %v", m, err)
	}
	if ct := previewComment(t, c, x); !ct.Issue.Failed || ct.TrackID != "" {
		t.Errorf("unverified comment feed %+v", ct)
	}
	if err := s.SetSetting("back", "yes"); err != nil {
		t.Fatal(err)
	}
	if m, ok, err := c.findAlternative(s, x, x.Key(), ""); err != nil || !ok || m.Approximate || m.TrackID != "ost0" {
		t.Errorf("blocked retry %+v %v", m, err)
	}
	if ct := previewComment(t, c, x); ct.Issue.Failed || ct.TrackID != "ost0" || ct.Approximate {
		t.Errorf("failed to recover %+v", ct)
	}
}

func TestMissingAlbumDoesNotBypassBudget(t *testing.T) {
	c, s, x := recoveryFixture(t, "unresolved")
	p := &sourceRecallProvider{ctx: t.Context(), target: x, c: c, src: s, remaining: 1}
	y := *x
	y.Source, y.ID, y.Album = "netease", "unknown", model.AlbumRef{ID: "0"}
	p.resolveRelease([]*model.Track{&y})
	ranked := trackMatcher.RankCandidates(toMatchTrack(x), p.matchingRows([]*model.Track{&y}), 1)
	if len(ranked) != 1 || p.review(ranked[0]).Score.Confident {
		t.Fatal("unverified placeholder accepted on a short budget")
	}
}

func TestMissingAlbumDoesNotRequireUnsupportedOperation(t *testing.T) {
	c, s, x := recoveryFixture(t, "empty")
	base := startStatsTestPlugin(t, "base", "export function search(){return {tracks:[]}}")
	c.Plugin = func(id string) *plugin.Source {
		if id == "base" {
			return base
		}
		return s
	}
	p := sourceRecallProvider{ctx: t.Context(), target: x, c: c, src: s, remaining: 8}
	y := *x
	y.Source, y.ID, y.Album.ID = "netease", "real", ""
	p.resolveRelease([]*model.Track{&y})
	if p.partial || p.uncertain || p.remaining != 8 {
		t.Fatal("a source without album support should retain ordinary matching")
	}
}
