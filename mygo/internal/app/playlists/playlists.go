// Package playlists keeps the playlists of a source, and changes them there.
//
// As in the Flutter version, playlists come from an online source: the app has
// none of its own, so without a source there are none.
package playlists

import (
	"context"
	"log"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
)

// Cache persists playlist lists and details on disk across restarts (optional).
type Cache interface {
	ReadList(source string) (list []model.Playlist, fresh bool, ok bool)
	WriteList(source string, list []model.Playlist)
	DeleteList(source string)

	ReadDetail(source, id string) (detail *model.PlaylistDetail, fresh bool, ok bool)
	WriteDetail(source, id string, detail *model.PlaylistDetail)
	DeleteDetail(source, id string)
}

const (
	defaultDetailFresh = 10 * time.Minute
	previewReuse       = 30 * time.Second
	previewLimit       = 4
	previewBudget      = 12 * time.Second // Includes time waiting in the queue.
	previewTimeout     = 8 * time.Second  // Leave room for another request if a slot stalls.
)

// Op is something a source can do with its playlists.
type Op string

const (
	OpRename      Op = "renamePlaylist"
	OpUpdate      Op = "updatePlaylist"
	OpUpdateCover Op = "updatePlaylistCover"
	OpDelete      Op = "deletePlaylist"
	OpRemove      Op = "removeFromPlaylist"
	OpMove        Op = "movePlaylistTrack"
	OpReorder     Op = "reorderPlaylists"
	OpSave        Op = "savePlaylist"
)

// PlaylistReorderer is an optional extension of Source for updating the cloud
// order of the user's playlists within a group (created vs collected).
type PlaylistReorderer interface {
	ReorderPlaylists(ctx context.Context, ids []string, mine bool) error
}

// Updater is an optional extension of Source for editing playlist metadata
// (name, description, tags) in one call.
type Updater interface {
	Update(ctx context.Context, id, name, description string, tags []string) error
}

// CoverUpdater is an optional extension of Source for updating a playlist's
// cover image. It returns the new cover URL (or empty string if unchanged /
// should be refetched).
type CoverUpdater interface {
	UpdateCover(ctx context.Context, id string, data []byte, mimeType, fileName string) (string, error)
}

// ChangeEvent describes a playlist mutation, used for lightweight local backup
// history.
type ChangeEvent struct {
	Action       string // "rename", "update", "updateCover", "delete", "remove", "move"
	Source       string
	PlaylistID   string
	PlaylistName string
	Summary      string
	Tracks       []*model.Track
}

// Source keeps playlists. Its methods run off the main thread.
type Source interface {
	Can(op Op) bool
	Playlists(ctx context.Context) ([]model.Playlist, error)
	Playlist(ctx context.Context, id string) (model.PlaylistDetail, error)
	Rename(ctx context.Context, id, name string) error
	Delete(ctx context.Context, id string) error
	Remove(ctx context.Context, id string, trackIDs []string) error
	Move(ctx context.Context, id string, from, to int) error
	// Save puts someone's playlist in the user's library, or takes it out.
	Save(ctx context.Context, id string, on bool) error
}

// Sources are the sources there are. One is in use: its playlists are the
// user's library, but a playlist of any may be open.
type Sources interface {
	// Chosen is the ID of the source in use.
	Chosen() string
	// At is a source by its ID, nil when it isn't there.
	At(id string) Source
}

// Playlists are those of the source in use, as last read, with the changes
// made since, and the songs of any playlist opened. A source is told by its
// ID, "" for the one in use.
type Playlists struct {
	of          Sources
	post        func(func())
	list        *ui.Signal[[]model.Playlist]
	loading     *ui.Signal[bool]
	err         *ui.Signal[error]
	shown       string                      // the source list is of
	others      map[string][]model.Playlist // the lists of the sources used before
	turn        int                         // of the reading whose answer counts
	details     map[key]*Detail
	directories map[string]*directoryRead
	previews    []preview
	previewing  int
	moving      map[key]bool
	changes     map[key][]func()
	// Space identifies the active account of a source, including during writes.
	Space  func(source string) string
	open   key // the last page opened by Detail, not a background Fetch
	access uint64
	// saved are the playlists of others in the user's library.
	saved  *ui.Signal[map[key]bool]
	saving map[key]bool
	// SavedChanged is told which playlist the user saved or took out.
	SavedChanged func(source, id string)
	// OnChange is told whenever a playlist is modified (for lightweight backup).
	OnChange func(ChangeEvent)
	// Cache, if set, persists playlist lists and details on disk.
	Cache Cache
	// Enrich, if set, runs off the main thread on each fetched playlist detail
	// (e.g. backfilling missing artist IDs on cross-source fallback tracks).
	Enrich func(*model.PlaylistDetail)
	// NeedsEnrich, if set, reports whether a cached playlist detail should be
	// refreshed in the background so Enrich can backfill missing metadata.
	NeedsEnrich func(*model.PlaylistDetail) bool
	// DetailFresh is how long an in-memory detail stays fresh before a
	// background refresh on re-open; 0 uses defaultDetailFresh (10 minutes).
	DetailFresh time.Duration
}

type key struct{ source, id string }

// Detail is a playlist with its songs, as it is read.
type Detail struct {
	used           uint64
	visible        []func() bool
	previewPending *ui.Signal[bool]
	previewFailed  *ui.Signal[bool]
	value          *ui.Signal[*model.PlaylistDetail]
	err            *ui.Signal[error]
	at             time.Time
	verifiedAt     time.Time // Last live read, never inferred from disk freshness.
	cancelPreview  context.CancelFunc
	refreshing     bool
	needsEnrich    bool
}

func (p *Playlists) detailFresh() time.Duration {
	if p.DetailFresh > 0 {
		return p.DetailFresh
	}
	return defaultDetailFresh
}

// Value is the playlist, nil until read.
func (d *Detail) Value() ui.Reader[*model.PlaylistDetail] { return d.value }

// Err is why it could not be read, nil when it could.
func (d *Detail) Err() ui.Reader[error] { return d.err }

// PreviewPending means there is no usable snapshot to check yet. A cached
// result is provisional: every write still reads the provider independently.
func (d *Detail) PreviewPending() bool {
	return (d.value.Get() == nil || d.previewFailed.Get()) && d.previewPending.Get()
}

// PreviewRefreshing also covers a live check with cached rows already visible.
func (d *Detail) PreviewRefreshing() bool { return d.previewPending.Get() }

// RecentlyVerified only trusts live reads from this instance. A disk
// snapshot may predate a removal made by another client.
func (d *Detail) RecentlyVerified() bool { return time.Since(d.verifiedAt) < previewReuse }

// PreviewFailed distinguishes a failed refresh from an empty playlist.
func (d *Detail) PreviewFailed() bool { return d.previewFailed.Get() }

func newDetail() *Detail {
	return &Detail{previewPending: ui.NewSignal(false), previewFailed: ui.NewSignal(false), value: ui.NewSignalFunc[*model.PlaylistDetail](nil, nil), err: ui.NewSignalFunc[error](nil, nil)}
}

// only is the one source there is.
type only struct{ src Source }

func (only) Chosen() string     { return "" }
func (o only) At(string) Source { return o.src }

// New keeps the playlists of src alone, which may be nil. post runs a
// function on the main thread.
func New(src Source, post func(func())) *Playlists { return NewOf(only{src}, post) }

// NewOf keeps the playlists of sources.
func NewOf(sources Sources, post func(func())) *Playlists {
	p := &Playlists{of: sources, post: post, list: ui.NewSignalFunc[[]model.Playlist](nil, nil),
		loading: ui.NewSignal(sources.At(sources.Chosen()) != nil), err: ui.NewSignalFunc[error](nil, nil), shown: sources.Chosen(), others: map[string][]model.Playlist{},
		saved: ui.NewSignalFunc[map[key]bool](nil, nil), saving: map[key]bool{}}
	p.forget()
	return p
}

// A menu can still hold a detail after an account or cache change. Settle
// those subscriptions before dropping the queued work or its late reply.
func (p *Playlists) discard(k key) {
	if d := p.details[k]; d != nil {
		delete(p.details, k)
		if d.cancelPreview != nil {
			d.cancelPreview()
		}
		d.previewFailed.Set(true)
		d.previewPending.Set(false)
	}
}

func (p *Playlists) forget() {
	for source := range p.directories {
		p.cancelDirectory(source)
	}
	p.directories = map[string]*directoryRead{}
	for k := range p.details {
		p.discard(k)
	}
	p.details = map[key]*Detail{}
	p.open, p.access = key{}, 0
	p.previews = nil
	p.moving = map[key]bool{}
}

func (p *Playlists) key(source, id string) key {
	if source == "" {
		source = p.of.Chosen()
	}
	return key{source, id}
}

func (p *Playlists) at(source string) Source { return p.of.At(p.key(source, "").source) }

// Can reports whether a source can do op.
func (p *Playlists) Can(source string, op Op) bool {
	s := p.at(source)
	return s != nil && s.Can(op)
}

// List is the playlists, none until Load reads them.
func (p *Playlists) List() ui.Reader[[]model.Playlist] { return p.list }

// Loading reports whether the first are still read.
func (p *Playlists) Loading() ui.Reader[bool] { return p.loading }

// Err is why there are none to show, nil when reading did not fail.
func (p *Playlists) Err() ui.Reader[error] { return p.err }

// Switch shows the playlists of the source in use, as it became another: those
// last read of it, until it answers.
func (p *Playlists) Switch() {
	if now := p.of.Chosen(); now != p.shown {
		p.others[p.shown] = p.list.Peek()
		p.list.Set(p.others[now])
		delete(p.others, now)
		p.shown = now
	}
	p.forget()
	p.Load()
}

type directoryRead struct {
	cancel  context.CancelFunc
	waiters []func([]model.Playlist, error)
}

func (p *Playlists) cancelDirectory(source string) {
	if read := p.directories[source]; read != nil {
		delete(p.directories, source)
		read.cancel()
	}
}

// Of gives done the playlists of any source, once read: those kept at once.
func (p *Playlists) Of(source string, done func([]model.Playlist, error)) {
	source = p.key(source, "").source
	if list := p.list.Peek(); source == p.shown && len(list) > 0 {
		done(list, nil)
		return
	}
	if list := p.others[source]; len(list) > 0 && source != p.shown {
		done(list, nil)
		return
	}
	if p.Cache != nil {
		if list, fresh, ok := p.Cache.ReadList(source); ok && fresh && len(list) > 0 {
			if source != p.shown {
				p.others[source] = list
			}
			done(list, nil)
			return
		}
	}
	src := p.at(source)
	if src == nil {
		done(nil, &model.SourceMissing{ID: source})
		return
	}
	if read := p.directories[source]; read != nil {
		read.waiters = append(read.waiters, done)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), previewBudget)
	read := &directoryRead{cancel, []func([]model.Playlist, error){done}}
	p.directories[source] = read
	go func() {
		defer cancel()
		list, err := src.Playlists(ctx)
		p.post(func() {
			if p.directories[source] != read {
				list, err = nil, context.Canceled
			} else {
				delete(p.directories, source)
				if err == nil {
					if p.Cache != nil {
						p.Cache.WriteList(source, list)
					}
					if source != p.shown {
						p.others[source] = list
					}
				}
			}
			for _, f := range read.waiters {
				f(list, err)
			}
		})
	}()
}

// Changed has what was kept of a playlist, whose songs changed elsewhere than
// here, read again, and the playlists of its source. id is "" for a new one.
func (p *Playlists) Changed(source, id string) {
	k := p.key(source, id)
	p.discard(k)
	if p.Cache != nil && k.id != "" {
		p.Cache.DeleteDetail(k.source, k.id)
	}
	p.reloadDirectory(k.source)
}

func (p *Playlists) reloadDirectory(source string) {
	p.cancelDirectory(source)
	delete(p.others, source)
	if p.Cache != nil {
		p.Cache.DeleteList(source)
	}
	if source == p.shown {
		p.Load()
	}
}

// ClearCache drops in-memory cached playlists and details, e.g. after the user
// clears the app's API cache.
func (p *Playlists) ClearCache() {
	clear(p.others)
	p.forget()
}

// Forget forgets the playlists of a source not in use, whose account changed.
func (p *Playlists) Forget(source string) {
	p.cancelDirectory(source)
	delete(p.others, source)
	for k := range p.details {
		if k.source == source {
			p.discard(k)
		}
	}
}

// Reset forgets all that was read, as another account came, and reads the
// playlists again.
func (p *Playlists) Reset() {
	clear(p.others)
	p.list.Set(nil)
	p.shown = p.of.Chosen()
	p.forget()
	p.Load()
}

// Load reads the playlists of the source in use again.
func (p *Playlists) Load() {
	p.turn++ // an answer on its way is of another source, account or time
	turn, source := p.turn, p.of.Chosen()
	src := p.at(source)
	if p.err.Peek() != nil {
		p.err.Set(nil)
	}
	if src != nil && len(p.list.Peek()) == 0 && p.Cache != nil {
		if cached, _, ok := p.Cache.ReadList(source); ok && len(cached) > 0 {
			p.applyList(source, cached)
		}
	}
	if first := src != nil && len(p.list.Peek()) == 0; first != p.loading.Peek() {
		p.loading.Set(first)
	}
	if src == nil {
		return
	}
	p.run(func(ctx context.Context) func() {
		list, err := src.Playlists(ctx)
		return func() {
			if p.turn != turn {
				return
			}
			p.loading.Set(false)
			if err != nil {
				if len(p.list.Peek()) == 0 {
					p.err.Set(err)
				}
				return
			}
			if p.Cache != nil {
				p.Cache.WriteList(source, list)
			}
			p.applyList(source, list)
		}
	})
}

func (p *Playlists) applyList(source string, list []model.Playlist) {
	list = p.inheritCovers(source, list)
	if !reflect.DeepEqual(list, p.list.Peek()) {
		p.list.Set(list)
	}
	saved := maps.Clone(p.saved.Peek())
	maps.DeleteFunc(saved, func(k key, _ bool) bool { return k.source == source && !p.saving[k] })
	p.keep(saved, func(set map[key]bool) {
		for _, pl := range list {
			if k := (key{source, pl.ID}); pl.Saved && !pl.Mine && !p.saving[k] {
				set[k] = true
			}
		}
	})
}

func fillMissingCover(d *model.PlaylistDetail) {
	if d == nil || strings.TrimSpace(d.Cover) != "" {
		return
	}
	for _, r := range d.Rows {
		if r.Track != nil && strings.TrimSpace(r.Track.Cover) != "" {
			d.Cover = strings.TrimSpace(r.Track.Cover)
			return
		}
	}
}

func (p *Playlists) inheritCovers(source string, list []model.Playlist) []model.Playlist {
	var out []model.Playlist
	for i, pl := range list {
		if strings.TrimSpace(pl.Cover) != "" {
			continue
		}
		var cover string
		k := key{source, pl.ID}
		if d, ok := p.details[k]; ok && d.value.Peek() != nil {
			v := *d.value.Peek()
			fillMissingCover(&v)
			cover = v.Cover
		}
		if cover == "" && p.Cache != nil {
			if cached, _, ok := p.Cache.ReadDetail(source, pl.ID); ok && cached != nil {
				v := *cached
				fillMissingCover(&v)
				cover = v.Cover
			}
		}
		if cover == "" {
			continue
		}
		if out == nil {
			out = slices.Clone(list)
		}
		out[i].Cover = cover
	}
	if out != nil {
		return out
	}
	return list
}

func (p *Playlists) propagateCover(k key, cover string) {
	cover = strings.TrimSpace(cover)
	if cover == "" {
		return
	}
	if k.source == p.shown {
		list := p.list.Peek()
		for i := range list {
			if list[i].ID == k.id && strings.TrimSpace(list[i].Cover) == "" {
				next := slices.Clone(list)
				next[i].Cover = cover
				p.list.Set(next)
				if p.Cache != nil {
					p.Cache.WriteList(k.source, next)
				}
				return
			}
		}
	} else if list := p.others[k.source]; len(list) > 0 {
		for i := range list {
			if list[i].ID == k.id && strings.TrimSpace(list[i].Cover) == "" {
				next := slices.Clone(list)
				next[i].Cover = cover
				p.others[k.source] = next
				if p.Cache != nil {
					p.Cache.WriteList(k.source, next)
				}
				return
			}
		}
	}
}

// keep is the playlists saved from now on: saved with a change.
func (p *Playlists) keep(saved map[key]bool, change func(map[key]bool)) {
	if saved == nil {
		saved = map[key]bool{}
	}
	change(saved)
	p.saved.Set(saved)
}

const maxDetails = 8

// detail keeps the most recently used playlists. The open page needs its
// signal for edits, and a pending move may yet have to be undone.
func (p *Playlists) detail(k key) (*Detail, bool) {
	d, ok := p.details[k]
	if !ok {
		d = newDetail()
		p.details[k] = d
	}
	p.access++
	d.used = p.access
	p.trimDetails()
	return d, ok
}

func (p *Playlists) trimDetails() {
	for len(p.details) > maxDetails {
		var oldest key
		var used uint64
		for k, d := range p.details {
			// A visible menu row must keep receiving its preview and any edits.
			if k == p.open || p.moving[k] || d.used == p.access || d.previewPending.Peek() || slices.ContainsFunc(d.visible, func(show func() bool) bool { return show() }) {
				continue
			}
			if used == 0 || d.used < used {
				oldest, used = k, d.used
			}
		}
		if used == 0 {
			return
		}
		p.discard(oldest)
	}
}

// Confirmed installs a fresh read-back, keeping any open page subscribed
// while detaching older requests that could otherwise restore stale rows.
func (p *Playlists) Confirmed(source, id string, v *model.PlaylistDetail) {
	k := p.key(source, id)
	if v == nil {
		p.Changed(source, id)
		return
	}
	d := p.replaceDetail(k)
	p.reloadDirectory(k.source)
	p.refreshMirror(k)
	fillMissingCover(v)
	d.at = time.Now()
	d.verifiedAt = d.at
	d.needsEnrich = p.NeedsEnrich != nil && p.NeedsEnrich(v)
	d.err.Set(nil)
	d.value.Set(v)
	d.previewFailed.Set(false)
	d.previewPending.Set(false)
	if p.Cache != nil {
		p.Cache.WriteDetail(k.source, k.id, v)
	}
}

// cachedDetail binds a menu or page to the same in-memory value.
func (p *Playlists) cachedDetail(k key) *Detail {
	d, ok := p.detail(k)
	if ok {
		return d
	}
	if p.Cache != nil {
		if cached, fresh, hit := p.Cache.ReadDetail(k.source, k.id); hit && cached != nil {
			v := *cached
			fillMissingCover(&v)
			d.value.Set(&v)
			p.propagateCover(k, v.Cover)
			d.needsEnrich = p.NeedsEnrich != nil && p.NeedsEnrich(&v)
			if fresh {
				d.at = time.Now()
			}
			if !p.saving[k] {
				p.mark(k, v.Saved)
			}
		}
	}
	return d
}

func (p *Playlists) stale(d *Detail) bool {
	return d.at.IsZero() || time.Since(d.at) >= p.detailFresh()
}

type preview struct {
	k        key
	d        *Detail
	visible  []func() bool
	deadline time.Time
}

// Preview returns the cached snapshot immediately and refreshes visible
// destinations. Reopening a menu or scrolling back shares a recent live read.
func (p *Playlists) Preview(source, id string, visible func() bool) *Detail {
	k := p.key(source, id)
	d := p.cachedDetail(k)
	if !visible() {
		return d
	}
	d.visible = slices.DeleteFunc(d.visible, func(show func() bool) bool { return !show() })
	d.visible = append(d.visible, visible)
	if !d.previewPending.Peek() && !d.previewFailed.Peek() && !p.stale(d) && d.RecentlyVerified() {
		return d
	}
	p.queuePreview(k, d, visible)
	return d
}

// VerifyDuplicate gives an otherwise unclickable destination the same chance
// to observe changes from another client as the pre-write check. A read made
// since this row appeared already counts, including one shared by two menus.
func (p *Playlists) VerifyDuplicate(source, id string, d *Detail, shownAt time.Time, visible func() bool) {
	k := p.key(source, id)
	if d == nil || p.details[k] != d || !d.verifiedAt.Before(shownAt) || d.previewPending.Peek() || d.previewFailed.Peek() || !visible() {
		return
	}
	p.queuePreview(k, d, visible)
}

func (p *Playlists) queuePreview(k key, d *Detail, visible func() bool) {
	d.previewPending.Set(true)
	if d.refreshing {
		return
	}
	for i := range p.previews {
		q := &p.previews[i]
		if q.d == d {
			q.visible = append(q.visible, visible)
			return
		}
	}
	p.previews = append(p.previews, preview{k, d, []func() bool{visible}, time.Now().Add(previewBudget)})
	p.startPreviews()
}

func (p *Playlists) startPreviews() {
	for p.previewing < previewLimit && len(p.previews) > 0 {
		// Cold rows need a network slot before background refreshes do.
		i := slices.IndexFunc(p.previews, func(q preview) bool { return q.d.value.Peek() == nil || q.d.previewFailed.Peek() })
		i = max(i, 0)
		q := p.previews[i]
		p.previews = slices.Delete(p.previews, i, i+1)
		d := q.d
		if p.details[q.k] != d || d.refreshing || !d.previewPending.Peek() {
			continue
		}
		if !slices.ContainsFunc(q.visible, func(visible func() bool) bool { return visible() }) {
			d.previewPending.Set(false)
			continue
		}
		if p.of.At(q.k.source) == nil || time.Until(q.deadline) <= 0 {
			d.previewFailed.Set(true)
			d.previewPending.Set(false)
			continue
		}
		deadline := time.Now().Add(previewTimeout)
		if q.deadline.Before(deadline) {
			deadline = q.deadline
		}
		p.previewing++
		p.readDetail(q.k, d, deadline, func(*model.PlaylistDetail, error) {
			p.previewing--
			p.startPreviews()
		})
	}
}

// Detail shows cached songs immediately. Other instances can change an
// editable list without invalidating this instance's disk snapshot.
func (p *Playlists) Detail(source, id string) *Detail {
	k := p.key(source, id)
	p.open = k
	d := p.cachedDetail(k)
	v := d.value.Peek()
	editable := v != nil && v.Mine && !v.Fixed
	if !p.moving[k] && !d.refreshing && (d.needsEnrich || p.stale(d) || editable && !d.RecentlyVerified()) {
		if d.err.Peek() != nil {
			d.err.Set(nil)
		}
		p.read(k, d, nil)
	}
	return d
}

// read reads a playlist into d, and gives it to done.
func (p *Playlists) read(k key, d *Detail, done func(*model.PlaylistDetail, error)) {
	p.readDetail(k, d, time.Time{}, done)
}

func (p *Playlists) readDetail(k key, d *Detail, deadline time.Time, done func(*model.PlaylistDetail, error)) {
	src := p.of.At(k.source)
	if src == nil {
		return
	}
	if d.refreshing && done == nil {
		return
	}
	d.refreshing = true
	preview := !deadline.IsZero()
	var previewCtx context.Context
	var cancel context.CancelFunc
	if preview {
		previewCtx, cancel = context.WithDeadline(context.Background(), deadline)
		d.cancelPreview = cancel
	}
	p.run(func(ctx context.Context) func() {
		if preview {
			defer cancel()
			ctx = previewCtx
		}
		v, err := src.Playlist(ctx, k.id)
		if err == nil && preview && (v.ID != k.id || v.Source != "" && v.Source != k.source) {
			err = errUnconfirmed
		}
		if err == nil && !preview && p.Enrich != nil {
			p.Enrich(&v)
		}
		return func() {
			d.refreshing = false
			if preview {
				d.cancelPreview = nil
			}
			if p.details[k] != d {
				if done != nil {
					if err == nil {
						done(&v, nil)
					} else {
						done(nil, err)
					}
				}
				return
			}
			if err == nil {
				if d.err.Peek() != nil {
					d.err.Set(nil)
				}
				fillMissingCover(&v)
				d.needsEnrich = preview && p.NeedsEnrich != nil && p.NeedsEnrich(&v)
				d.at = time.Now()
				d.verifiedAt = d.at
				if p.Cache != nil {
					p.Cache.WriteDetail(k.source, k.id, &v)
				}
				if !p.moving[k] {
					cur := d.value.Peek()
					if cur == nil || !reflect.DeepEqual(cur, &v) {
						d.value.Set(&v)
					}
				}
				p.propagateCover(k, v.Cover)
				if !p.saving[k] {
					p.mark(k, v.Saved)
				}
			} else if d.value.Peek() == nil {
				d.err.Set(err)
			}
			if err == nil || d.previewPending.Peek() {
				d.previewFailed.Set(err != nil)
				d.previewPending.Set(false)
			}
			if done != nil {
				done(d.value.Peek(), err)
			}
		}
	})
}

// Fetch gives done the playlist with its songs, immediately from cache when
// available, refreshing in the background if stale.
func (p *Playlists) Fetch(source, id string, done func(*model.PlaylistDetail, error)) {
	k := p.key(source, id)
	d := p.cachedDetail(k)
	if v := d.value.Peek(); v != nil {
		if !p.moving[k] && !d.refreshing && (d.needsEnrich || p.stale(d)) {
			p.read(k, d, nil)
		}
		done(v, nil)
		return
	}
	p.read(k, d, done)
}

// Saved reports whether a playlist of someone else is in the user's library.
func (p *Playlists) Saved(source, id string) bool { return p.saved.Get()[p.key(source, id)] }

func (p *Playlists) mark(k key, on bool) {
	if p.saved.Peek()[k] == on {
		return
	}
	p.keep(maps.Clone(p.saved.Peek()), func(set map[key]bool) {
		if on {
			set[k] = true
		} else {
			delete(set, k)
		}
	})
}

// ToggleSave saves someone's playlist to the user's library, or takes it
// out: at once, and back when the source fails to. It tells done how it went.
func (p *Playlists) ToggleSave(pl model.Playlist, done func(on bool, err error)) {
	k := p.key(pl.Source, pl.ID)
	src := p.of.At(k.source)
	if src == nil || !src.Can(OpSave) || p.saving[k] {
		return
	}
	on := !p.saved.Peek()[k]
	p.saving[k] = true
	p.mark(k, on)
	p.run(func(ctx context.Context) func() {
		err := src.Save(ctx, k.id, on)
		return func() {
			delete(p.saving, k)
			if err != nil {
				p.mark(k, !on)
				done(on, err)
				return
			}
			if k.source == p.of.Chosen() {
				list := slices.DeleteFunc(slices.Clone(p.list.Peek()), func(x model.Playlist) bool { return x.ID == k.id })
				if on {
					pl.Saved, pl.Tracks = true, nil
					list = slices.Insert(list, 0, pl)
				}
				p.list.Set(list)
				if p.Cache != nil {
					p.Cache.WriteList(k.source, list)
				}
			}
			if d, ok := p.details[k]; ok && d.value.Peek() != nil {
				v := *d.value.Peek()
				v.Saved = on
				d.value.Set(&v)
				if p.Cache != nil {
					p.Cache.WriteDetail(k.source, k.id, &v)
				}
			}
			if p.SavedChanged != nil {
				p.SavedChanged(k.source, k.id)
			}
			done(on, nil)
		}
	})
}

func (p *Playlists) playlistName(k key) string {
	if at, ok := p.details[k]; ok && at.value.Peek() != nil && at.value.Peek().Name != "" {
		return at.value.Peek().Name
	}
	if k.source == p.shown {
		for _, pl := range p.list.Peek() {
			if pl.ID == k.id {
				return pl.Name
			}
		}
	}
	for _, pl := range p.others[k.source] {
		if pl.ID == k.id {
			return pl.Name
		}
	}
	return k.id
}

func (p *Playlists) notifyChange(ev ChangeEvent) {
	if p.OnChange != nil {
		p.OnChange(ev)
	}
}

// Rename renames a playlist, and tells done whether it did.
func (p *Playlists) Rename(source, id, name string, done func(error)) {
	name = strings.TrimSpace(name)
	if !p.Can(source, OpRename) || name == "" {
		return
	}
	k, src := p.key(source, id), p.at(source)
	oldName := p.playlistName(k)
	p.run(func(ctx context.Context) func() {
		err := src.Rename(ctx, id, name)
		return func() {
			if err == nil {
				p.edit(k, func(pl *model.Playlist) { pl.Name = name }, nil)
				p.notifyChange(ChangeEvent{
					Action:       "rename",
					Source:       k.source,
					PlaylistID:   k.id,
					PlaylistName: name,
					Summary:      oldName + " -> " + name,
				})
			}
			done(err)
		}
	})
}

// Update changes a playlist's name, description and tags.
func (p *Playlists) Update(source, id, name, description string, tags []string, done func(error)) {
	name = strings.TrimSpace(name)
	description = strings.TrimSpace(description)
	if !p.Can(source, OpUpdate) || name == "" {
		return
	}
	k, src := p.key(source, id), p.at(source)
	updater, ok := src.(Updater)
	if !ok {
		return
	}
	cleanTags := make([]string, 0, len(tags))
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		if tag != "" && !slices.Contains(cleanTags, tag) {
			cleanTags = append(cleanTags, tag)
		}
	}
	oldName := p.playlistName(k)
	p.run(func(ctx context.Context) func() {
		err := updater.Update(ctx, id, name, description, cleanTags)
		if err != nil {
			log.Printf("playlists: update %s/%s failed: %v", k.source, k.id, err)
		}
		return func() {
			if err == nil {
				p.edit(k, func(pl *model.Playlist) {
					pl.Name = name
					pl.Description = description
					if len(cleanTags) == 0 {
						pl.Tags = nil
					} else {
						prev := map[string]int{}
						for _, t := range pl.Tags {
							prev[t.Name] = t.Count
						}
						nextTags := make([]model.Tag, len(cleanTags))
						for i, t := range cleanTags {
							nextTags[i] = model.Tag{Name: t, Count: prev[t]}
						}
						pl.Tags = nextTags
					}
				}, nil)
				summary := "updated metadata"
				if oldName != "" && oldName != name {
					summary = oldName + " -> " + name
				}
				p.notifyChange(ChangeEvent{
					Action:       "update",
					Source:       k.source,
					PlaylistID:   k.id,
					PlaylistName: name,
					Summary:      summary,
				})
			}
			done(err)
		}
	})
}

// UpdateCover uploads a new cover image for a playlist.
func (p *Playlists) UpdateCover(source, id string, data []byte, mimeType, fileName string, done func(cover string, err error)) {
	if !p.Can(source, OpUpdateCover) || len(data) == 0 {
		return
	}
	k, src := p.key(source, id), p.at(source)
	updater, ok := src.(CoverUpdater)
	if !ok {
		return
	}
	name := p.playlistName(k)
	p.run(func(ctx context.Context) func() {
		cover, err := updater.UpdateCover(ctx, id, data, mimeType, fileName)
		if err != nil {
			log.Printf("playlists: updateCover %s/%s (%s, %d bytes) failed: %v", k.source, k.id, mimeType, len(data), err)
		}
		return func() {
			if err == nil {
				cover = strings.TrimSpace(cover)
				if cover != "" {
					p.edit(k, func(pl *model.Playlist) { pl.Cover = cover }, nil)
				} else {
					p.Changed(k.source, k.id)
				}
				p.notifyChange(ChangeEvent{
					Action:       "updateCover",
					Source:       k.source,
					PlaylistID:   k.id,
					PlaylistName: name,
					Summary:      fileName,
				})
			}
			done(cover, err)
		}
	})
}

// Delete deletes a playlist, and tells done whether it did.
func (p *Playlists) Delete(source, id string, done func(error)) {
	if !p.Can(source, OpDelete) {
		return
	}
	k, src := p.key(source, id), p.at(source)
	name := p.playlistName(k)
	var cachedTracks []*model.Track
	if at, ok := p.details[k]; ok && at.value.Peek() != nil {
		for _, r := range at.value.Peek().Rows {
			if r.Track != nil {
				cachedTracks = append(cachedTracks, r.Track)
			}
		}
	} else if p.Cache != nil {
		if cached, _, hit := p.Cache.ReadDetail(k.source, k.id); hit && cached != nil {
			if cached.Name != "" {
				name = cached.Name
			}
			for _, r := range cached.Rows {
				if r.Track != nil {
					cachedTracks = append(cachedTracks, r.Track)
				}
			}
		}
	}
	p.run(func(ctx context.Context) func() {
		tracks := cachedTracks
		if len(tracks) == 0 && p.OnChange != nil {
			if detail, err := src.Playlist(ctx, id); err == nil {
				if detail.Name != "" {
					name = detail.Name
				}
				for _, r := range detail.Rows {
					if r.Track != nil {
						tracks = append(tracks, r.Track)
					}
				}
			}
		}
		err := src.Delete(ctx, id)
		return func() {
			if err == nil {
				p.notifyChange(ChangeEvent{
					Action:       "delete",
					Source:       k.source,
					PlaylistID:   k.id,
					PlaylistName: name,
					Summary:      "deleted playlist",
					Tracks:       tracks,
				})
				if k.source == p.of.Chosen() {
					list := slices.DeleteFunc(slices.Clone(p.list.Peek()), func(pl model.Playlist) bool { return pl.ID == id })
					p.list.Set(list)
					if p.Cache != nil {
						p.Cache.WriteList(k.source, list)
					}
				} else if p.Cache != nil {
					p.Cache.DeleteList(k.source)
				}
				p.discard(k)
				if p.Cache != nil {
					p.Cache.DeleteDetail(k.source, k.id)
				}
			}
			done(err)
		}
	})
}

// CanMove reports whether a song of a playlist can be moved now: not while
// another move of it is on its way.
func (p *Playlists) CanMove(source, id string) bool {
	return p.Can(source, OpMove) && !p.moving[p.key(source, id)]
}

// Move moves the song at from to to, in the playlist at once, and back when
// the source fails to.
func (p *Playlists) Move(source, id string, from, to int, done func(error)) {
	if !p.CanMove(source, id) || from == to || from < 0 || to < 0 {
		return
	}
	move := func(a, b int) func([]model.PlaylistRow) []model.PlaylistRow {
		return func(rows []model.PlaylistRow) []model.PlaylistRow {
			if a >= len(rows) || b >= len(rows) {
				return rows
			}
			r := rows[a]
			rows = slices.Delete(rows, a, a+1)
			return slices.Insert(rows, b, r)
		}
	}
	k, src := p.key(source, id), p.at(source)
	p.moving[k] = true
	p.edit(k, nil, move(from, to))
	p.run(func(ctx context.Context) func() {
		err := src.Move(ctx, id, from, to)
		return func() {
			delete(p.moving, k)
			if err != nil {
				p.edit(k, nil, move(to, from))
			} else if p.Cache != nil {
				if at, ok := p.details[k]; ok && at.value.Peek() != nil {
					p.Cache.WriteDetail(k.source, k.id, at.value.Peek())
				}
			}
			p.trimDetails()
			done(err)
		}
	})
}

// ReorderPlaylists updates the cloud order of movable playlists in the given
// group (mine=true for created playlists, mine=false for collected playlists)
// and updates the in-memory list optimistically, reverting if the source fails.
func (p *Playlists) ReorderPlaylists(source string, ids []string, mine bool, done func(error)) {
	if source == "" {
		source = p.of.Chosen()
	}
	if !p.Can(source, OpReorder) || len(ids) == 0 {
		if done != nil {
			done(nil)
		}
		return
	}
	src := p.at(source)
	reorderer, ok := src.(PlaylistReorderer)
	if !ok {
		if done != nil {
			done(nil)
		}
		return
	}
	orderedIDs := slices.Clone(ids)
	var prev []model.Playlist
	isChosen := source == p.of.Chosen()
	if isChosen {
		prev = slices.Clone(p.list.Peek())
		next := applyPlaylistGroupOrder(prev, orderedIDs, mine)
		p.list.Set(next)
	}
	p.run(func(ctx context.Context) func() {
		err := reorderer.ReorderPlaylists(ctx, orderedIDs, mine)
		if err != nil {
			log.Printf("playlists: reorder %s (mine=%v, count=%d) failed: %v", source, mine, len(orderedIDs), err)
		} else {
			log.Printf("playlists: reorder %s (mine=%v, count=%d) ok", source, mine, len(orderedIDs))
		}
		return func() {
			if err != nil {
				if isChosen && source == p.of.Chosen() && prev != nil {
					p.list.Set(prev)
				}
			} else if isChosen && source == p.of.Chosen() && p.Cache != nil {
				p.Cache.WriteList(source, p.list.Peek())
			}
			if done != nil {
				done(err)
			}
		}
	})
}

// applyPlaylistGroupOrder reorders the movable (!Fixed && !NoReorder)
// playlists in the target group (Mine == mine) according to orderedIDs while
// leaving fixed playlists and the other group in their original slots.
func applyPlaylistGroupOrder(list []model.Playlist, orderedIDs []string, mine bool) []model.Playlist {
	out := slices.Clone(list)
	var slots []int
	byID := map[string]model.Playlist{}
	for i, pl := range out {
		if pl.Mine == mine && !pl.Fixed && !pl.NoReorder {
			slots = append(slots, i)
			byID[pl.ID] = pl
		}
	}
	if len(slots) <= 1 {
		return out
	}
	reordered := make([]model.Playlist, 0, len(slots))
	used := make(map[string]bool, len(slots))
	for _, id := range orderedIDs {
		if pl, ok := byID[id]; ok && !used[id] {
			reordered = append(reordered, pl)
			used[id] = true
		}
	}
	for _, idx := range slots {
		pl := out[idx]
		if !used[pl.ID] {
			reordered = append(reordered, pl)
		}
	}
	for i, slot := range slots {
		out[slot] = reordered[i]
	}
	return out
}

// edit changes what is kept of a playlist.
func (p *Playlists) edit(k key, info func(*model.Playlist), rows func([]model.PlaylistRow) []model.PlaylistRow) {
	if info != nil && k.source == p.of.Chosen() {
		list := slices.Clone(p.list.Peek())
		for i := range list {
			if list[i].ID == k.id {
				info(&list[i])
			}
		}
		p.list.Set(list)
		if p.Cache != nil {
			p.Cache.WriteList(k.source, list)
		}
	}
	if at, ok := p.details[k]; ok && at.value.Peek() != nil {
		d := *at.value.Peek()
		if info != nil {
			info(&d.Playlist)
		}
		if rows != nil {
			d.Rows = rows(slices.Clone(d.Rows))
			d.Tracks = make([]*model.Track, 0, len(d.Rows))
			for _, row := range d.Rows {
				d.Tracks = append(d.Tracks, row.Track)
			}
		}
		at.value.Set(&d)
		if p.Cache != nil && !p.moving[k] {
			p.Cache.WriteDetail(k.source, k.id, &d)
		}
	}
}

// run does work off the main thread, and what it returns on it.
func (p *Playlists) run(work func(context.Context) func()) {
	go func() {
		then := work(context.Background())
		p.post(then)
	}()
}
