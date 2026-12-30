package playlists

import (
	"context"
	"crypto/md5"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
)

var errUnconfirmed = errors.New("cannot confirm playlist membership")

func (p *Playlists) space(source string) string {
	if p.Space != nil {
		return p.Space(source)
	}
	return source
}

// The standalone and wrapped NetEase sources can point at one playlist.
// Do not copy rows between them: track IDs and permissions are source-specific.
func (k key) mirror() (key, bool) {
	if k.source == "netease" {
		return key{"multisource", "netease:" + k.id}, true
	}
	if raw, ok := strings.CutPrefix(k.id, "netease:"); k.source == "multisource" && ok {
		return key{"netease", raw}, true
	}
	return key{}, false
}

// ChangeTracks serializes the whole read/write/verify cycle, including
// publishing the snapshot on the UI thread. Different playlists stay independent.
func (p *Playlists) ChangeTracks(source, id string, start func(finish func())) {
	k := p.key(source, id)
	source = k.source
	space := p.space(source)
	if other, ok := k.mirror(); ok && other.source == "netease" {
		k = other
	}
	if p.changes == nil {
		p.changes = map[key][]func(){}
	}
	finish := func() {
		q := slices.Delete(p.changes[k], 0, 1)
		if len(q) == 0 {
			delete(p.changes, k)
			return
		}
		p.changes[k] = q
		q[0]()
	}
	run := func() {
		if space != p.space(source) {
			finish()
			return
		}
		start(finish)
	}
	p.changes[k] = append(p.changes[k], run)
	if len(p.changes[k]) == 1 {
		run()
	}
}

// Invalidate a potentially shared playlist, retaining any subscribed page.
// If it was open, resolve it via its own account and provider.
func (p *Playlists) refreshMirror(k key) {
	m, ok := k.mirror()
	if !ok {
		return
	}
	old := p.details[m]
	if p.Cache != nil {
		p.Cache.DeleteDetail(m.source, m.id)
	}
	directory := p.others[m.source]
	if m.source == p.shown {
		directory = p.list.Peek()
	}
	if slices.ContainsFunc(directory, func(pl model.Playlist) bool { return pl.ID == m.id }) {
		p.reloadDirectory(m.source)
	}
	if old == nil {
		return
	}
	d := p.replaceDetail(m)
	d.previewPending.Set(true)
	if p.of.At(m.source) == nil {
		d.previewFailed.Set(true)
		d.previewPending.Set(false)
		return
	}
	p.read(m, d, nil)
}

func (p *Playlists) replaceDetail(k key) *Detail {
	old := p.details[k]
	p.discard(k)
	d, _ := p.detail(k)
	if old != nil {
		d.value, d.err = old.value, old.err
		d.visible = old.visible
		d.previewPending, d.previewFailed = old.previewPending, old.previewFailed
	}
	return d
}

func logID(source, id string) string { return fmt.Sprintf("%.6x", md5.Sum([]byte(source+":"+id))) }

// LogDuplicatePreview uses the same opaque identifiers as select and add.
func LogDuplicatePreview(t *model.Track, d *model.PlaylistDetail) {
	log.Printf("playlist: preview from=%s to=%s playlist=%s track=%s result=already_present rows=%d",
		t.Source, d.Source, logID(d.Source, d.ID), logID(t.Source, t.ID), len(d.Rows))
}

// Remove verifies the source's own row ID before and after the write. Retry
// only reads, since an acknowledgement can precede the updated track list.
func (p *Playlists) Remove(source, id string, t *model.Track, done func(error)) {
	k := p.key(source, id)
	if t == nil || t.ID == "" || !p.Can(k.source, OpRemove) {
		done(errUnconfirmed)
		return
	}
	p.ChangeTracks(k.source, id, func(finish func()) {
		src, space, name := p.at(k.source), p.space(k.source), p.playlistName(k)
		current := func() bool { return p.space(k.source) == space }
		p.run(func(ctx context.Context) func() {
			d, err := removeChecked(ctx, src, k, t, current)
			return func() {
				defer finish()
				if !current() {
					done(errUnconfirmed)
					return
				}
				if d != nil {
					p.Confirmed(k.source, k.id, d)
				} else if at := p.details[k]; at != nil {
					at.at, at.verifiedAt = time.Time{}, time.Time{}
					at.previewFailed.Set(true)
				}
				if err == nil {
					p.notifyChange(ChangeEvent{Action: "remove", Source: k.source, PlaylistID: k.id, PlaylistName: name, Summary: t.Title, Tracks: []*model.Track{t}})
				}
				done(err)
			}
		})
	})
}

func removeChecked(ctx context.Context, src Source, k key, t *model.Track, current func() bool) (*model.PlaylistDetail, error) {
	result, readback := "precheck_failed", "-"
	before, after := -1, -1
	defer func() {
		log.Printf("playlist: remove from=%s playlist=%s track=%s result=%s readback=%s rows=%d->%d", k.source, logID(k.source, k.id), logID(t.Source, t.ID), result, readback, before, after)
	}()
	if src == nil || !current() || k.source != "" && t.Source != k.source {
		return nil, errUnconfirmed
	}
	ref := model.PlaylistRef(t.Source, t.ID)
	has := func(d *model.PlaylistDetail) bool {
		return slices.ContainsFunc(d.Rows, func(r model.PlaylistRow) bool { return model.PlaylistRef(r.Track.Source, r.Track.ID) == ref })
	}
	d, err := src.Playlist(ctx, k.id)
	if err != nil {
		return nil, err
	}
	if !d.CompleteFor(k.source, k.id) || !current() {
		return nil, errUnconfirmed
	}
	before = len(d.Rows)
	if !has(&d) {
		result = "already_absent"
		return &d, errUnconfirmed
	}
	if err := src.Remove(ctx, k.id, []string{t.ID}); err != nil {
		result = "write_failed"
		return nil, err
	}
	var last *model.PlaylistDetail
	for _, delay := range []time.Duration{0, 600 * time.Millisecond} {
		time.Sleep(delay)
		if !current() {
			break
		}
		v, err := src.Playlist(ctx, k.id)
		if err != nil {
			result = "readback_failed"
			continue
		}
		readback = logID(v.Source, v.ID)
		after = len(v.Rows)
		if !v.CompleteFor(k.source, k.id) {
			result = "invalid_readback"
			continue
		}
		if !has(&v) {
			result = "confirmed"
			return &v, nil
		}
		last = &v
		result = "still_present"
	}
	return last, errUnconfirmed
}
