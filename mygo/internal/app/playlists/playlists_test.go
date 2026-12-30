package playlists

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
)

var errOffline = errors.New("offline")

type fake struct {
	ops                          map[Op]bool
	failRename, failDelete, fail bool
	gate                         chan struct{}
	renamed, deleted, removed    []string
	saved                        []string
	moves                        [][2]int
}

func (f *fake) Can(op Op) bool { return f.ops[op] }
func (f *fake) Playlists(context.Context) ([]model.Playlist, error) {
	return []model.Playlist{{ID: "p1", Name: "Mine", Mine: true}, {ID: "p2", Name: "Other"}}, nil
}
func (f *fake) Playlist(_ context.Context, id string) (model.PlaylistDetail, error) {
	d := model.PlaylistDetail{Playlist: model.Playlist{ID: id, Name: "Mine"}}
	songs := []string{"Alpha", "Beta", "Gamma"}
	if id == "list" {
		songs = []string{"id"}
	}
	if len(f.moves) > 0 && !f.fail && f.moves[0] == [2]int{0, 2} {
		songs = []string{"Beta", "Gamma", "Alpha"}
	}
	for _, title := range songs {
		if slices.Contains(f.removed, title) {
			continue
		}
		d.Rows = append(d.Rows, model.PlaylistRow{Track: &model.Track{Source: "fake", ID: title, Title: title}})
	}
	return d, nil
}
func (f *fake) Rename(_ context.Context, id, name string) error {
	if f.failRename {
		return errOffline
	}
	f.renamed = append(f.renamed, id+"="+name)
	return nil
}
func (f *fake) Delete(_ context.Context, id string) error {
	if f.failDelete {
		return errOffline
	}
	f.deleted = append(f.deleted, id)
	return nil
}
func (f *fake) Remove(_ context.Context, id string, ids []string) error {
	f.removed = append(f.removed, ids...)
	return nil
}
func (f *fake) Move(_ context.Context, id string, from, to int) error {
	if f.gate != nil {
		<-f.gate
	}
	f.moves = append(f.moves, [2]int{from, to})
	if f.fail {
		return errOffline
	}
	return nil
}

func (f *fake) Save(_ context.Context, id string, on bool) error {
	if f.fail {
		return errOffline
	}
	f.saved = append(f.saved, fmt.Sprint(id, on))
	return nil
}

// kept runs what the playlists post, as the main thread would.
type kept struct {
	*Playlists
	posted chan func()
}

func newKept(src Source) *kept {
	k := &kept{posted: make(chan func(), 16)}
	k.Playlists = New(src, func(fn func()) { k.posted <- fn })
	return k
}

func (k *kept) settle(t *testing.T) {
	t.Helper()
	select {
	case fn := <-k.posted:
		fn()
	case <-time.After(time.Second):
		t.Fatal("nothing came back")
	}
}

func allOps() map[Op]bool {
	return map[Op]bool{OpRename: true, OpDelete: true, OpRemove: true, OpMove: true, OpSave: true}
}

func titles(d *model.PlaylistDetail) (out []string) {
	for _, r := range d.Rows {
		out = append(out, r.Track.Title)
	}
	return out
}

func TestNoSourceHasNoPlaylists(t *testing.T) {
	p := New(nil, func(func()) { t.Fatal("posted") })
	p.Load()
	if p.Detail("", "p1").Value().Peek() != nil || len(p.List().Peek()) != 0 || p.Can("", OpRename) {
		t.Error("made up playlists")
	}
}

func TestRenameAndDeleteSayHowTheyWent(t *testing.T) {
	f := &fake{ops: allOps()}
	k := newKept(f)
	k.Load()
	k.settle(t)
	var got []error
	done := func(err error) { got = append(got, err) }

	k.Rename("", "p1", " New ", done)
	k.settle(t)
	f.failRename = true
	k.Rename("", "p1", "Newer", done)
	k.settle(t)
	if len(f.renamed) != 1 || f.renamed[0] != "p1=New" || got[0] != nil || got[1] == nil {
		t.Errorf("renamed %v, told %v", f.renamed, got)
	}
	if name := k.List().Peek()[0].Name; name != "New" {
		t.Errorf("the list says %q", name)
	}

	k.Delete("", "p1", done)
	k.settle(t)
	f.failDelete = true
	k.Delete("", "p2", done)
	k.settle(t)
	if len(f.deleted) != 1 || got[2] != nil || got[3] == nil || len(k.List().Peek()) != 1 {
		t.Errorf("deleted %v, told %v, left %v", f.deleted, got, k.List().Peek())
	}
}

func TestWhatTheSourceCannotDoIsNotDone(t *testing.T) {
	f := &fake{ops: map[Op]bool{}}
	k := newKept(f)
	k.Rename("", "p1", "New", func(error) { t.Error("renamed") })
	k.Delete("", "p1", func(error) { t.Error("deleted") })
	if len(k.posted) != 0 || len(f.renamed)+len(f.deleted) != 0 {
		t.Error("asked the source")
	}
}

func TestFailedMoveGoesBack(t *testing.T) {
	f := &fake{ops: allOps(), gate: make(chan struct{}), fail: true}
	k := newKept(f)
	d := k.Detail("", "p1").Value()
	k.settle(t)
	var told error
	k.Move("", "p1", 0, 1, func(err error) { told = err })
	if got := titles(d.Peek()); got[0] != "Beta" || got[1] != "Alpha" {
		t.Errorf("did not move at once: %v", got)
	}
	if k.CanMove("", "p1") {
		t.Error("can move again before the source answered")
	}
	for i := range 10 {
		k.Detail("", fmt.Sprint(i))
		k.settle(t)
	}
	if k.Detail("", "p1").Value() != d {
		t.Error("pending move evicted")
	}
	close(f.gate)
	k.settle(t)
	if got := titles(d.Peek()); got[0] != "Alpha" || got[1] != "Beta" || told == nil {
		t.Errorf("after the failure: %v, told %v", got, told)
	}
}

func TestMoveAndRemove(t *testing.T) {
	f := &fake{ops: allOps()}
	k := newKept(f)
	d := k.Detail("", "p1").Value()
	k.settle(t)
	k.Move("", "p1", 0, 2, func(error) {})
	k.settle(t)
	if got := titles(d.Peek()); got[0] != "Beta" || got[2] != "Alpha" || f.moves[0] != [2]int{0, 2} {
		t.Errorf("moved to %v by %v", got, f.moves)
	}
	k.Remove("", "p1", d.Peek().Rows[0].Track, func(error) {})
	k.settle(t)
	if got := titles(d.Peek()); len(got) != 2 || got[0] != "Gamma" || f.removed[0] != "Beta" {
		t.Errorf("removed %v, left %v", f.removed, got)
	}
}

// The heart of a playlist turns at once, the library follows once the source
// agrees, and all goes back when it does not.
func TestSavePlaylist(t *testing.T) {
	f := &fake{ops: allOps()}
	k := newKept(f)
	k.Load()
	k.settle(t)
	changed := ""
	k.SavedChanged = func(source, id string) { changed = id }
	pl := model.Playlist{ID: "p9", Name: "Found"}
	d := k.Detail("", "p9").Value()
	k.settle(t)

	var on bool
	var err error
	done := func(v bool, e error) { on, err = v, e }
	k.ToggleSave(pl, done)
	if !k.Saved("", "p9") {
		t.Error("the heart waits for the source")
	}
	k.ToggleSave(pl, done) // while it is on its way
	k.settle(t)
	if !on || err != nil || len(f.saved) != 1 || f.saved[0] != "p9true" || changed != "p9" {
		t.Errorf("told %v %v, asked %v, changed %q", on, err, f.saved, changed)
	}
	if l := k.List().Peek(); len(l) != 3 || l[0].ID != "p9" || !l[0].Saved || !d.Peek().Saved {
		t.Errorf("the library has %+v", l)
	}

	f.fail = true
	k.ToggleSave(pl, done)
	k.settle(t)
	if on || err == nil || !k.Saved("", "p9") || len(k.List().Peek()) != 3 {
		t.Errorf("after the failure: told %v %v, saved %v", on, err, k.Saved("", "p9"))
	}
	f.fail = false
	k.ToggleSave(pl, done)
	k.settle(t)
	if k.Saved("", "p9") || len(k.List().Peek()) != 2 || d.Peek().Saved {
		t.Error("still in the library")
	}
}

type failing struct{ fake }

func (*failing) Playlist(context.Context, string) (model.PlaylistDetail, error) {
	return model.PlaylistDetail{}, errOffline
}

func TestUnreadPlaylistSaysWhy(t *testing.T) {
	k := newKept(&failing{})
	d := k.Detail("", "p1")
	k.settle(t)
	if d.Value().Peek() != nil || !errors.Is(d.Err().Peek(), errOffline) {
		t.Errorf("read %v, err %v", d.Value().Peek(), d.Err().Peek())
	}
	var told error
	k.Fetch("", "p1", func(_ *model.PlaylistDetail, err error) { told = err })
	k.settle(t)
	if told == nil {
		t.Error("a play of it fails in silence")
	}
}

// accounts answers each reading in turn, with what its test gives.
type accounts struct {
	fake
	asked chan chan string
}

func (a *accounts) Playlists(context.Context) ([]model.Playlist, error) {
	answer := make(chan string)
	a.asked <- answer
	who := <-answer
	return []model.Playlist{{ID: who, Name: who}}, nil
}

// What is answered for an account left is not put in the list of the next.
func TestALateAnswerOfAnotherAccountIsDropped(t *testing.T) {
	posted := make(chan func(), 4)
	src := &accounts{asked: make(chan chan string)}
	p := New(src, func(fn func()) { posted <- fn })
	p.Load()
	first := <-src.asked
	p.Reset()
	second := <-src.asked
	second <- "second"
	(<-posted)()
	first <- "first"
	(<-posted)()
	if list := p.List().Peek(); len(list) != 1 || list[0].ID != "second" {
		t.Errorf("the playlists are %v, want those of the second", list)
	}
	if p.Loading().Peek() {
		t.Error("it still loads")
	}
}

func TestDetailCacheKeepsOpenPlaylist(t *testing.T) {
	k := newKept(&fake{ops: allOps()})
	for i := range 16 {
		k.Detail("", fmt.Sprint(i))
		k.settle(t)
	}
	active := k.Detail("", "open")
	k.settle(t)
	answers := 0
	for i := range 16 {
		id := fmt.Sprintf("other%d", i)
		k.Fetch("", id, func(d *model.PlaylistDetail, err error) {
			if err != nil || d == nil || d.ID != id {
				t.Errorf("fetch %s: %v, %v", id, d, err)
			}
			answers++
		})
	}
	for range 16 {
		k.settle(t)
	}
	if answers != 16 {
		t.Errorf("got %d answers", answers)
	}
	if len(k.details) > 8 {
		t.Errorf("kept %d details, want at most 8", len(k.details))
	}
	if k.Detail("", "open") != active {
		t.Fatal("background fetch evicted open playlist")
	}
	if _, ok := k.details[key{"", "0"}]; ok {
		t.Fatal("old detail retained")
	}
	if _, ok := k.details[key{"", "other15"}]; !ok {
		t.Fatal("last fetch missing")
	}
}

type detailSources struct {
	chosen string
	src    Source
}

func (s *detailSources) Chosen() string   { return s.chosen }
func (s *detailSources) At(string) Source { return s.src }

func TestDetailCacheReclaimsClosedMenuPreviews(t *testing.T) {
	p := newKept(&fake{})
	open := true
	var first *Detail
	for i := range maxDetails + 2 {
		d := p.Preview("", fmt.Sprint(i), func() bool { return open })
		p.settle(t)
		if i == 0 {
			first = d
		}
	}
	if p.details[p.key("", "0")] != first {
		t.Fatal("evicted a visible preview")
	}
	open = false
	p.Detail("", "new")
	p.settle(t)
	if len(p.details) > maxDetails || p.details[p.key("", "0")] != nil {
		t.Fatal("retained closed previews beyond the cache limit")
	}
}

func TestDetailCacheReturnsAndSwitches(t *testing.T) {
	k := &kept{posted: make(chan func(), 16)}
	s := &detailSources{"a", &fake{}}
	k.Playlists = NewOf(s, func(f func()) { k.posted <- f })
	open := func() *Detail {
		d := k.Detail("", "same")
		if d.Value().Peek() != nil {
			t.Fatal("reused stale detail")
		}
		k.settle(t)
		if d.Value().Peek() == nil || d.Value().Peek().ID != "same" {
			t.Fatal("did not reload detail")
		}
		return d
	}
	first := open()
	for i := range 8 {
		k.Detail("", fmt.Sprint(i))
		k.settle(t)
	}
	if open() == first {
		t.Fatal("evicted playlist retained")
	}
	s.chosen = "b"
	k.Switch()
	k.settle(t)
	open()
	k.Reset()
	k.settle(t)
	open()
}

func TestOlderFetchCannotUndoSavedAfterEviction(t *testing.T) {
	k := newKept(&fake{ops: allOps()})
	answered := false
	k.Fetch("", "old", func(v *model.PlaylistDetail, err error) { answered = v != nil && err == nil })
	late := <-k.posted
	for i := range 8 {
		k.Detail("", fmt.Sprint(i))
		k.settle(t)
	}
	k.Detail("", "old")
	k.settle(t)
	k.ToggleSave(model.Playlist{ID: "old"}, func(bool, error) {})
	k.settle(t)
	late()
	if !answered || !k.Saved("", "old") {
		t.Fatal("late fetch lost its callback or overwrote the newer saved state")
	}
}

type memCache struct {
	lists        map[string][]model.Playlist
	details      map[string]*model.PlaylistDetail
	listFresh    bool
	detailFresh  bool
	deletedLists int
	deletedDets  int
}

func newMemCache() *memCache {
	return &memCache{
		lists:   map[string][]model.Playlist{},
		details: map[string]*model.PlaylistDetail{},
	}
}

func (m *memCache) ReadList(source string) ([]model.Playlist, bool, bool) {
	l, ok := m.lists[source]
	return l, m.listFresh, ok
}
func (m *memCache) WriteList(source string, list []model.Playlist) { m.lists[source] = list }
func (m *memCache) DeleteList(source string) {
	delete(m.lists, source)
	m.deletedLists++
}
func (m *memCache) ReadDetail(source, id string) (*model.PlaylistDetail, bool, bool) {
	d, ok := m.details[source+":"+id]
	return d, m.detailFresh, ok
}
func (m *memCache) WriteDetail(source, id string, detail *model.PlaylistDetail) {
	cp := *detail
	m.details[source+":"+id] = &cp
}
func (m *memCache) DeleteDetail(source, id string) {
	delete(m.details, source+":"+id)
	m.deletedDets++
}

type countingSource struct {
	fake
	detailCalls int
	detailName  string
	failDetail  bool
}

func (c *countingSource) Playlist(_ context.Context, id string) (model.PlaylistDetail, error) {
	c.detailCalls++
	if c.failDetail {
		return model.PlaylistDetail{}, errOffline
	}
	name := c.detailName
	if name == "" {
		name = "Fresh"
	}
	return model.PlaylistDetail{
		Playlist: model.Playlist{ID: id, Name: name},
		Rows:     []model.PlaylistRow{{Track: &model.Track{Source: "fake", ID: "t1", Title: name}}},
	}, nil
}

func TestDetailOpensImmediatelyFromCacheAndRefreshesWhenStale(t *testing.T) {
	mc := newMemCache()
	mc.details[":p1"] = &model.PlaylistDetail{
		Playlist: model.Playlist{ID: "p1", Name: "Cached"},
		Rows:     []model.PlaylistRow{{Track: &model.Track{Source: "fake", ID: "old", Title: "Old"}}},
	}

	// Fresh cache hit: shows immediately with zero network calls.
	mc.detailFresh = true
	src := &countingSource{detailName: "Fresh"}
	k := newKept(src)
	k.Cache = mc
	d := k.Detail("", "p1")
	if v := d.Value().Peek(); v == nil || v.Name != "Cached" {
		t.Fatalf("fresh cache did not show immediately: %v", v)
	}
	if src.detailCalls != 0 {
		t.Fatalf("fresh cache still called source (%d times)", src.detailCalls)
	}

	// ClearCache wipes in-memory cache; stale disk cache opens immediately and refreshes in background.
	k.ClearCache()
	mc.detailFresh = false
	d2 := k.Detail("", "p1")
	if v := d2.Value().Peek(); v == nil || v.Name != "Cached" {
		t.Fatalf("stale cache did not show immediately: %v", v)
	}
	k.settle(t)
	if v := d2.Value().Peek(); v == nil || v.Name != "Fresh" {
		t.Fatalf("background refresh did not update detail: %v", v)
	}
	if mc.details[":p1"].Name != "Fresh" {
		t.Errorf("disk cache was not updated after refresh: %v", mc.details[":p1"].Name)
	}
}

func TestBackgroundRefreshErrorKeepsCachedPlaylist(t *testing.T) {
	mc := newMemCache()
	mc.details[":p1"] = &model.PlaylistDetail{
		Playlist: model.Playlist{ID: "p1", Name: "Cached"},
	}
	src := &countingSource{failDetail: true}
	k := newKept(src)
	k.Cache = mc

	d := k.Detail("", "p1")
	k.settle(t)
	if v := d.Value().Peek(); v == nil || v.Name != "Cached" {
		t.Fatalf("cached playlist lost on refresh error: %v", v)
	}
	if d.Err().Peek() != nil {
		t.Errorf("unexpected error surfaced over valid cached playlist: %v", d.Err().Peek())
	}
}

func TestDeleteAndChangedInvalidateDiskCache(t *testing.T) {
	mc := newMemCache()
	mc.lists[""] = []model.Playlist{{ID: "p1", Name: "Mine", Mine: true}}
	mc.details[":p1"] = &model.PlaylistDetail{Playlist: model.Playlist{ID: "p1", Name: "Mine"}}

	f := &fake{ops: allOps()}
	k := newKept(f)
	k.Cache = mc
	k.Load()
	// Cached list populates immediately before network finishes.
	if len(k.List().Peek()) != 1 || k.Loading().Peek() {
		t.Fatalf("cached list did not populate immediately: len=%d loading=%v", len(k.List().Peek()), k.Loading().Peek())
	}
	k.settle(t)

	k.Delete("", "p1", func(err error) {
		if err != nil {
			t.Errorf("delete failed: %v", err)
		}
	})
	k.settle(t)
	if _, exists := mc.details[":p1"]; exists {
		t.Error("deleted playlist detail still in disk cache")
	}

	mc.details[":p2"] = &model.PlaylistDetail{Playlist: model.Playlist{ID: "p2", Name: "Other"}}
	k.Changed("", "p2")
	if _, exists := mc.details[":p2"]; exists {
		t.Error("changed playlist detail was not invalidated")
	}
}

type reorderFake struct {
	*fake
	list        []model.Playlist
	failReorder bool
	calls       []struct {
		ids  []string
		mine bool
	}
}

func (r *reorderFake) Playlists(context.Context) ([]model.Playlist, error) { return r.list, nil }
func (r *reorderFake) ReorderPlaylists(_ context.Context, ids []string, mine bool) error {
	r.calls = append(r.calls, struct {
		ids  []string
		mine bool
	}{ids: append([]string(nil), ids...), mine: mine})
	if r.failReorder {
		return errOffline
	}
	return nil
}

func TestReorderPlaylistsOptimisticAndRollback(t *testing.T) {
	rf := &reorderFake{
		fake: &fake{ops: map[Op]bool{OpReorder: true}},
		list: []model.Playlist{
			{ID: "liked", Name: "Liked", Mine: true, Fixed: true},
			{ID: "c1", Name: "Created 1", Mine: true},
			{ID: "c2", Name: "Created 2", Mine: true},
			{ID: "s1", Name: "Saved 1", Mine: false},
			{ID: "s2", Name: "Saved 2", Mine: false},
		},
	}
	k := newKept(rf)
	k.Load()
	k.settle(t)

	// Reorder created group: liked stays fixed at index 0, c2 moves ahead of c1, saved group untouched.
	var gotErr error
	k.ReorderPlaylists("", []string{"c2", "c1"}, true, func(err error) { gotErr = err })
	k.settle(t)
	if gotErr != nil {
		t.Fatalf("reorder created failed: %v", gotErr)
	}
	got := k.List().Peek()
	wantIDs := []string{"liked", "c2", "c1", "s1", "s2"}
	for i, want := range wantIDs {
		if got[i].ID != want {
			t.Fatalf("after created reorder, list[%d]=%q, want %q (full=%+v)", i, got[i].ID, want, got)
		}
	}

	// Reorder collected group: s2 moves ahead of s1, created group untouched.
	k.ReorderPlaylists("", []string{"s2", "s1"}, false, func(err error) { gotErr = err })
	k.settle(t)
	if gotErr != nil {
		t.Fatalf("reorder collected failed: %v", gotErr)
	}
	got = k.List().Peek()
	wantIDs = []string{"liked", "c2", "c1", "s2", "s1"}
	for i, want := range wantIDs {
		if got[i].ID != want {
			t.Fatalf("after collected reorder, list[%d]=%q, want %q", i, got[i].ID, want)
		}
	}

	// Failure reverts optimistic order back to previous state.
	rf.failReorder = true
	k.ReorderPlaylists("", []string{"c1", "c2"}, true, func(err error) { gotErr = err })
	k.settle(t)
	if !errors.Is(gotErr, errOffline) {
		t.Fatalf("expected errOffline on failure, got %v", gotErr)
	}
	got = k.List().Peek()
	if got[1].ID != "c2" || got[2].ID != "c1" {
		t.Fatalf("expected rollback to [c2, c1], got [%s, %s]", got[1].ID, got[2].ID)
	}
}

type singleSource struct{ s Source }

func (s singleSource) Chosen() string   { return "" }
func (s singleSource) At(string) Source { return s.s }

func TestPlaylistPreviewDoesNotReplaceAConfirmedChange(t *testing.T) {
	src := &countingSource{}
	p := newKept(src)
	p.Cache = newMemCache()
	visible := func() bool { return true }
	before := p.Preview("", "mine", visible)
	p.Preview("", "mine", visible)
	d := &model.PlaylistDetail{Playlist: model.Playlist{ID: "mine", Name: "Confirmed"}, Rows: []model.PlaylistRow{{Track: &model.Track{ID: "new"}}}}
	p.Confirmed("", "mine", d)
	p.settle(t)
	p.settle(t)
	if before.Value().Peek() != d || p.Detail("", "mine").Value().Peek() != d || src.detailCalls != 1 {
		t.Errorf("stale preview replaced the confirmed detail, reads=%d", src.detailCalls)
	}
}

func TestPlaylistPreviewSkipsHiddenRowsAndDefersEnrichment(t *testing.T) {
	src := &countingSource{}
	p := newKept(src)
	p.Enrich = func(d *model.PlaylistDetail) { d.Name = "Enriched" }
	p.NeedsEnrich = func(d *model.PlaylistDetail) bool { return d.Name != "Enriched" }
	p.Preview("", "hidden", func() bool { return false })
	d := p.Preview("", "mine", func() bool { return true })
	p.settle(t)
	if d.Value().Peek() == nil || d.Value().Peek().Name != "Fresh" || src.detailCalls != 1 {
		t.Fatal("preview fetched hidden rows or extra metadata")
	}
	p.Detail("", "mine")
	p.settle(t)
	if d.Value().Peek().Name != "Enriched" {
		t.Fatal("opening the playlist did not refresh missing metadata")
	}
}

func TestRemovingSongUpdatesPlaylistPreview(t *testing.T) {
	p := newKept(&fake{ops: allOps()})
	song := &model.Track{Source: "fake", ID: "id"}
	d := &model.PlaylistDetail{Playlist: model.Playlist{ID: "list", Tracks: []*model.Track{song}}, Rows: []model.PlaylistRow{{Track: song}}}
	p.Confirmed("", "list", d)
	p.settle(t)
	p.Remove("", "list", song, func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	})
	p.settle(t)
	v := p.Preview("", "list", func() bool { return true }).Value().Peek()
	if v == nil || len(v.Rows) != 0 || len(v.Tracks) != 0 {
		t.Fatal("removed song still in the preview")
	}
}

func TestPlaylistPreviewRechecksFreshCacheForExternalChanges(t *testing.T) {
	src := &countingSource{}
	p := newKept(src)
	cache := newMemCache()
	cache.detailFresh = true
	cache.details[":mine"] = &model.PlaylistDetail{Playlist: model.Playlist{ID: "mine", Name: "Previously empty"}}
	p.Cache = cache
	visible := func() bool { return true }
	d := p.Preview("", "mine", visible)
	p.Preview("", "mine", visible)
	p.settle(t)
	if len(d.Value().Peek().Rows) != 1 || src.detailCalls != 1 {
		t.Fatal("missed remote change or duplicated read")
	}
	d.verifiedAt = time.Now().Add(-previewReuse)
	src.detailName = "Changed again"
	p.Preview("", "mine", visible)
	p.settle(t)
	if d.Value().Peek().Name != "Changed again" {
		t.Error("reopened menu used old membership")
	}
}

func TestPlaylistPreviewDoesNotTrustCachedRowsAfterFailure(t *testing.T) {
	src := &countingSource{failDetail: true}
	p := newKept(src)
	cache := newMemCache()
	cache.detailFresh = true
	cache.details[":mine"] = &model.PlaylistDetail{Playlist: model.Playlist{ID: "mine", Name: "Cached"}}
	p.Cache = cache
	show := func() bool { return true }
	d := p.Preview("", "mine", show)
	if d.PreviewPending() || d.Value().Peek().Name != "Cached" {
		t.Fatal("cached membership was hidden during refresh")
	}
	p.settle(t)
	if d.PreviewPending() || !d.PreviewFailed() || d.Value().Peek() == nil {
		t.Fatal("refresh error was treated as fresh data")
	}
	src.failDetail = false
	p.Preview("", "mine", show)
	p.settle(t)
	if d.PreviewPending() || d.PreviewFailed() || d.Value().Peek().Name != "Fresh" {
		t.Fatal("reopen failed to recover")
	}
}

// The host's page cache can outlive a menu by hours. It must be available
// for display while the provider is checked, even for rows still queued.
func TestPlaylistPreviewShowsCachedRowsAndCoalescesReopens(t *testing.T) {
	for _, fresh := range []bool{false, true} {
		t.Run(fmt.Sprint("fresh=", fresh), func(t *testing.T) {
			p := newKept(&fake{})
			cache := newMemCache()
			p.Cache = cache
			cache.detailFresh = fresh
			show := func() bool { return true }
			const rows = 16
			for i := range rows {
				id := fmt.Sprint(i)
				cache.details[":"+id] = &model.PlaylistDetail{Playlist: model.Playlist{ID: id, Name: "Cached"}}
				d := p.Preview("", id, show)
				if d.PreviewPending() || d.Value().Peek().Name != "Cached" {
					t.Fatal("cached destination waits for a network slot", id)
				}
			}
			for range rows {
				p.settle(t)
			}
			for i := range rows {
				d := p.Preview("", fmt.Sprint(i), show)
				if d.PreviewPending() || d.Value().Peek().Name != "Mine" {
					t.Fatal("reopen hid refreshed rows", i)
				}
			}
			if p.previewing != 0 || len(p.previews) != 0 {
				t.Fatal("reopening the same menu repeated network reads")
			}
		})
	}
}

func TestPlaylistPreviewDiscardNeverLeavesRowsWaiting(t *testing.T) {
	for _, action := range []string{"hide", "forget", "clear", "changed"} {
		t.Run(action, func(t *testing.T) {
			p := newKept(&fake{})
			show := true
			visible := func() bool { return show }
			var rows []*Detail
			for i := range 12 {
				rows = append(rows, p.Preview("remote", fmt.Sprint(i), visible))
			}
			switch action {
			case "hide":
				show = false
			case "forget":
				p.Forget("remote")
			case "clear":
				p.ClearCache()
			case "changed":
				for i := range rows {
					p.Changed("remote", fmt.Sprint(i))
				}
			}
			for p.previewing > 0 {
				p.settle(t)
			}
			for i, d := range rows {
				if d.PreviewPending() || action != "hide" && !d.PreviewFailed() {
					t.Fatalf("detached destination %d still loading or usable", i)
				}
			}
			show = true
			d := p.Preview("remote", "11", visible)
			p.settle(t)
			if d.PreviewPending() || d.PreviewFailed() || d.Value().Peek() == nil {
				t.Fatal("scroll back did not retry")
			}
		})
	}
}

type timedSource struct{ fake }

func (s *timedSource) Playlist(ctx context.Context, id string) (model.PlaylistDetail, error) {
	if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > previewTimeout {
		return s.fake.Playlist(ctx, id)
	}
	return model.PlaylistDetail{}, context.DeadlineExceeded
}

func TestPlaylistPreviewBoundsRequestsAndReleasesSlots(t *testing.T) {
	p := newKept(&timedSource{})
	var rows []*Detail
	for i := range 16 {
		rows = append(rows, p.Preview("", fmt.Sprint(i), func() bool { return true }))
	}
	for range rows {
		p.settle(t)
	}
	for _, d := range rows {
		if d.PreviewPending() || !d.PreviewFailed() || !errors.Is(d.Err().Peek(), context.DeadlineExceeded) {
			t.Fatal("preview was unbounded or a timeout looked like an empty playlist")
		}
	}
	p.Detail("", "0")
	p.settle(t)
	if rows[0].Value().Peek() == nil || rows[0].PreviewFailed() {
		t.Fatal("full page inherited preview failure or deadline")
	}
}

func TestMenuListsShareReadsAndDiscardPreviousAccount(t *testing.T) {
	src := &accounts{asked: make(chan chan string, 2)}
	p := newKept(src)
	p.Cache = newMemCache()
	var canceled int
	done := func(l []model.Playlist, err error) {
		if l != nil || !errors.Is(err, context.Canceled) {
			t.Error("accepted a list from an old account")
		}
		canceled++
	}
	p.Of("other", done)
	old := <-src.asked
	p.Of("other", done)
	p.Forget("other")
	old <- "old"
	p.settle(t)
	if canceled != 2 || len(p.others["other"]) != 0 {
		t.Fatal("did not settle both menus on sign-out")
	}
	p.Of("other", func(l []model.Playlist, err error) {
		if err != nil || len(l) != 1 || l[0].ID != "new" {
			t.Fatal("new account did not retry")
		}
	})
	next := <-src.asked
	next <- "new"
	p.settle(t)
}

// A second menu can rejoin queued work while the first one closes.
// Prioritize an uncached row and settle expired refreshes without a read.
func TestPlaylistPreviewQueueSharesBudgetAndPrioritizesMissingRows(t *testing.T) {
	p := newKept(&fake{})
	cache := newMemCache()
	p.Cache = cache
	visible := func() bool { return true }
	for i := range previewLimit {
		p.Preview("", fmt.Sprint(i), visible)
	}
	cache.details[":cached"] = &model.PlaylistDetail{Playlist: model.Playlist{ID: "cached"}}
	p.Preview("", "cached", visible)
	open := true
	p.Preview("", "cold", func() bool { return open })
	d := p.Preview("", "cold", visible)
	open = false
	if p.previewing != previewLimit || len(p.previews) != 2 {
		t.Fatal("unbounded or duplicate reads")
	}
	p.settle(t)
	if !d.refreshing || len(p.previews) != 1 || p.previews[0].k.id != "cached" {
		t.Fatal("missing rows blocked by background refresh or abandoned menu")
	}
	p.previews[0].deadline = time.Now().Add(-time.Second)
	for p.previewing > 0 {
		p.settle(t)
	}
	if v := p.details[key{"", "cached"}]; v.PreviewPending() || !v.PreviewFailed() {
		t.Fatal("expired queue entry left pending")
	}
	if d.PreviewPending() || d.Value().Peek() == nil {
		t.Fatal("reopened row never completed")
	}
}
