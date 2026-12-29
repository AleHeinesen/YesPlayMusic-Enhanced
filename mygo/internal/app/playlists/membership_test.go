package playlists

import (
	"context"
	"testing"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
)

type removalSource struct {
	fake
	mode  string
	reads int
}

func (s *removalSource) Playlist(_ context.Context, id string) (model.PlaylistDetail, error) {
	s.reads++
	v := model.PlaylistDetail{Playlist: model.Playlist{ID: id, Source: "netease", Name: "Shared"}, Rows: []model.PlaylistRow{}}
	add := func(id string) {
		tr := &model.Track{Source: "netease", ID: id, Title: "Orbit"}
		v.Rows = append(v.Rows, model.PlaylistRow{Track: tr})
		v.Tracks = append(v.Tracks, tr)
		v.Count++
	}
	add("2015")
	if len(s.removed) == 0 && s.mode != "absent" || s.mode == "ignored" || (s.mode == "delay" && s.reads == 3) {
		add("2020")
	}
	if s.mode == "wrong" && len(s.removed) > 0 {
		v.ID = "sibling"
	}
	if s.mode == "partial" && len(s.removed) > 0 {
		v.Count = 2
	}
	if s.mode == "offline" && len(s.removed) > 0 {
		return model.PlaylistDetail{}, errOffline
	}
	return v, nil
}
func TestPlaylistRemovalReadback(t *testing.T) {
	for _, mode := range []string{"ok", "absent", "ignored", "delay", "wrong", "offline", "partial", "latePreview"} {
		t.Run(mode, func(t *testing.T) {
			src := &removalSource{fake: fake{ops: map[Op]bool{OpRemove: true, "playlist": true}}, mode: mode}
			p := newKept(src)
			cache := newMemCache()
			p.Cache = cache
			var events int
			p.OnChange = func(ChangeEvent) { events++ }
			d := p.Detail("netease", "target")
			p.settle(t)
			var earlier func()
			if mode == "latePreview" {
				d.verifiedAt = time.Time{}
				p.Preview("netease", "target", func() bool { return true })
				earlier = <-p.posted
			}
			var result error
			p.Remove("netease", "target", &model.Track{Source: "netease", ID: "2020", Title: "Orbit"}, func(err error) { result = err })
			p.settle(t)
			if earlier != nil {
				earlier()
			}
			ok := mode == "ok" || mode == "delay" || mode == "latePreview"
			if ok != (result == nil) || ok != (events == 1) {
				t.Errorf("err=%v events=%d", result, events)
			}
			want := 2
			if ok || mode == "absent" {
				want = 1
			}
			if mode == "absent" && len(src.removed) != 0 || mode != "absent" && len(src.removed) != 1 {
				t.Errorf("writes=%d", len(src.removed))
			}
			if mode == "delay" && src.reads < 4 {
				t.Error("did not wait for readback")
			}
			for _, v := range []*model.PlaylistDetail{d.Value().Peek(), cache.details["netease:target"]} {
				if v == nil || v.ID != "target" || len(v.Rows) != want || v.Count != want || len(v.Tracks) != want || v.Rows[0].Track.ID != "2015" {
					t.Errorf("bad detail %+v", v)
				}
			}
		})
	}
}

func TestPlaylistMutationOrderAndAccountChange(t *testing.T) {
	p := newKept(&fake{})
	account := "first"
	p.Space = func(src string) string { return src + account }
	var order string
	var finish func()
	p.ChangeTracks("netease", "target", func(done func()) { order += "A"; finish = done })
	change := func(src, id, what string) { p.ChangeTracks(src, id, func(done func()) { order += what; done() }) }
	change("netease", "target", "B")
	change("multisource", "netease:target", "C")
	change("multisource", "qq:target", "D")
	change("netease", "sibling", "E")
	if order != "ADE" {
		t.Fatal(order)
	}
	finish()
	if order != "ADEBC" || len(p.changes) != 0 {
		t.Fatal(order)
	}
	p.ChangeTracks("netease", "target", func(done func()) { finish = done })
	change("netease", "target", "X")
	account = "second"
	change("netease", "target", "F")
	finish()
	if order != "ADEBCF" || len(p.changes) != 0 {
		t.Fatal(order)
	}
}

type mirroredSource struct {
	fake
	present bool
}

func (s *mirroredSource) Playlist(_ context.Context, id string) (model.PlaylistDetail, error) {
	src, track := "netease", "2020"
	if id == "netease:target" {
		src, track = "multisource", "netease:2020"
	}
	d := model.PlaylistDetail{Playlist: model.Playlist{Source: src, ID: id}}
	if s.present {
		d.Rows = []model.PlaylistRow{{Track: &model.Track{Source: src, ID: track}}}
	}
	return d, nil
}

func TestPlaylistMirrorRefreshesThroughOwnSource(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		src := &mirroredSource{}
		p := newKept(src)
		p.Cache = newMemCache()
		a, b := key{"netease", "target"}, key{"multisource", "netease:target"}
		if reverse {
			a, b = b, a
		}
		open := p.Detail(b.source, b.id).Value()
		p.settle(t)
		for _, present := range []bool{true, false} {
			src.present = present
			d, _ := src.Playlist(context.Background(), a.id)
			p.Confirmed(a.source, a.id, &d)
			p.settle(t)
			disk, _, ok := p.Cache.ReadDetail(b.source, b.id)
			if !ok {
				t.Fatal("missing mirror")
			}
			for _, v := range []*model.PlaylistDetail{disk, open.Peek()} {
				if v.Source != b.source || v.ID != b.id || (len(v.Rows) == 1) != present || present && v.Rows[0].Track.Source != b.source {
					t.Fatalf("mirror stale or copied the wrong ID namespace: %+v", v)
				}
			}
		}
	}
}

// Opening an editable playlist in a second instance must reconcile its
// independent disk cache even if that snapshot is only a few seconds old.
func TestEditablePlaylistOpenChecksAnotherClientsChange(t *testing.T) {
	src := &countingSource{}
	p := newKept(src)
	cache := newMemCache()
	cache.detailFresh = true
	cache.details[":mine"] = &model.PlaylistDetail{Playlist: model.Playlist{ID: "mine", Mine: true, Name: "Cached"}}
	p.Cache = cache
	d := p.Detail("", "mine")
	if d.Value().Peek().Name != "Cached" {
		t.Fatal("disk rows should be visible immediately")
	}
	p.settle(t)
	if len(d.Value().Peek().Rows) != 1 || src.detailCalls != 1 {
		t.Fatal("did not update the page from the provider")
	}
}

func TestDuplicateRecheckSharesReadsAndRecovers(t *testing.T) {
	src := &countingSource{}
	p := newKept(src)
	visible := func() bool { return true }
	d := p.Preview("", "mine", visible)
	p.settle(t)
	again := time.Now()
	p.VerifyDuplicate("", "mine", d, again, func() bool { return false })
	if d.PreviewRefreshing() {
		t.Fatal("hidden destination triggered a read")
	}
	for range 2 {
		p.VerifyDuplicate("", "mine", d, again, visible)
	}
	if !d.PreviewRefreshing() {
		t.Fatal("recent duplicate was not rechecked")
	}
	p.settle(t)
	p.VerifyDuplicate("", "mine", d, again, visible)
	if d.PreviewRefreshing() || src.detailCalls != 2 {
		t.Fatal("duplicate recheck loop")
	}
	src.failDetail = true
	p.VerifyDuplicate("", "mine", d, time.Now(), visible)
	p.settle(t)
	if d.PreviewRefreshing() || !d.PreviewFailed() {
		t.Fatal("failed recheck reported a duplicate")
	}
	src.failDetail = false
	p.Preview("", "mine", visible)
	p.settle(t)
	if d.PreviewFailed() || d.PreviewRefreshing() || src.detailCalls != 4 {
		t.Fatal("reopen did not recover")
	}
}
