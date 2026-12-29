package online

import (
	"context"
	"errors"
	"log"
	"slices"
	"strings"
	"sync"
	"time"

	trackmatch "github.com/AleHeinesen/music-track-match/reference/go"
	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

var (
	ErrPlaylistVersion     = errors.New("cannot confirm the target release")
	ErrPlaylistPending     = errors.New("track addition already in progress")
	ErrPlaylistDuplicate   = errors.New("track already in playlist")
	ErrPlaylistUnconfirmed = errors.New("playlist addition not confirmed")
)

func referencesSong(a, b *model.Track) bool {
	if b.Source == "" || b.ID == "" {
		return false
	}
	ref := model.PlaylistRef(b.Source, b.ID)
	if model.PlaylistRef(a.Source, a.ID) == ref || a.Source != b.Source && a.ID == b.Key() {
		return true
	}
	if fb := a.Fallback; fb != nil && fb.Source != "" && fb.ID != "" {
		orig := model.PlaylistRef(fb.Source, fb.ID)
		if orig == ref || b.Fallback != nil && orig == model.PlaylistRef(b.Fallback.Source, b.Fallback.ID) {
			return true
		}
	}
	if a.Source != b.Source && strings.Contains(a.ID, "|0|0") {
		hash, ok := syntheticPlaceholderHash(a)
		if !ok {
			return false
		}
		return hash == externalMetaHash(b.Source, b.ID)
	}
	return false
}

func samePlaylistSong(a, b *model.Track) bool {
	if a == nil || b == nil {
		return false
	}
	if referencesSong(a, b) || referencesSong(b, a) {
		return true
	}
	// Compact native rows may have no album or year. A distinct catalog ID
	// must not become equal just because the provider omitted metadata.
	x, y := model.PlaylistRef(a.Source, a.ID), model.PlaylistRef(b.Source, b.ID)
	if a.Fallback == nil && b.Fallback == nil && x.Source == y.Source && x.ID != "" && y.ID != "" && (x.Source == "netease" || x.Source == "qq" || x.Source == "kugou-lite") {
		return false
	}
	// Apply the same version, timing and credit gates as a native catalog write.
	if a.Duration > 0 && b.Duration > 0 && (a.Duration-b.Duration).Abs() > 2*time.Second && (a.ISRC == "" || b.ISRC == "") {
		return false
	}
	candidate := toMatchTrack(b)
	if candidate.ID == "" {
		candidate.ID = "candidate"
	}
	score, ok := trackMatcher.CompareFingerprints(trackMatcher.BuildFingerprint(toMatchTrack(a)), candidate, 0)
	if !ok || !score.SafeForWrite() {
		return false
	}
	if score.RecordingCode {
		return true
	}
	if yearsApart(a.Year, b.Year) {
		return false
	}
	if a.Album.ID != "" && b.Album.ID != "" {
		left, right := model.PlaylistRef(a.Source, a.Album.ID), model.PlaylistRef(b.Source, b.Album.ID)
		if left.Source == right.Source && left.ID != right.ID {
			return false
		}
	}
	return true
}

// PlaylistContains uses the editable rows when present. A playlist's summary
// may only contain a preview or still describe the rows before a removal.
func PlaylistContains(d *model.PlaylistDetail, t *model.Track) bool {
	return playlistHas(d, func(row *model.Track) bool { return samePlaylistSong(row, t) })
}

// PlaylistCheck resolves one destination per provider for the visible menu.
// A click repeats the same check against newly read rows.
func (c *Content) PlaylistCheck(target string, t *model.Track) func(*model.PlaylistDetail) error {
	if t == nil {
		return func(*model.PlaylistDetail) error { return ErrPlaylistUnconfirmed }
	}
	plan := c.playlistPlan(target, t)
	return func(d *model.PlaylistDetail) error {
		if d == nil {
			return ErrPlaylistUnconfirmed
		}
		_, err := plan(d.ID, d)
		return err
	}
}

func (c *Content) PlaylistMatcher(target string, t *model.Track) func(*model.PlaylistDetail) bool {
	check := c.PlaylistCheck(target, t)
	return func(d *model.PlaylistDetail) bool { return errors.Is(check(d), ErrPlaylistDuplicate) }
}

// A cloud placeholder stores the original catalog's album and artist IDs.
func playlistOriginal(t *model.Track) *model.Track {
	if fb := t.Fallback; fb != nil && fb.Source != "" && fb.ID != "" {
		v := *t
		v.Source, v.ID, v.Fallback = fb.Source, fb.ID, nil
		return &v
	}
	return t
}

// A menu may show many lists from the same catalog. Resolve at most once
// per provider, including concurrent previews. Only verified IDs survive
// menu closure in the managed disk cache.
func (c *Content) playlistPlan(target string, t *model.Track) func(string, *model.PlaylistDetail) (*model.Track, error) {
	var mu sync.Mutex
	type scope struct {
		space string
		gen   uint64
	}
	lookups := map[scope]func() (*model.Track, error){}
	origin := playlistOriginal(t)
	resolve := func(src *plugin.Source, list string) (*model.Track, error) {
		provider := ""
		if src.ID() == "multisource" {
			provider, _, _ = strings.Cut(list, ":")
		}
		k := scope{c.matchSpace(src.ID(), origin.Source, provider), matchGeneration(c.Data)}
		mu.Lock()
		lookup := lookups[k]
		if lookup == nil {
			lookup = sync.OnceValues(func() (*model.Track, error) { return c.catalogSong(src, list, origin) })
			lookups[k] = lookup
		}
		mu.Unlock()
		return lookup()
	}
	return func(id string, d *model.PlaylistDetail) (*model.Track, error) {
		if containsPlaylistRef(d, t) {
			return nil, ErrPlaylistDuplicate
		}
		s := c.Plugin(target)
		if s == nil {
			return nil, &model.SourceMissing{ID: target}
		}
		song := t
		if origin.Source == target || s.Info().AcceptExternalTracks {
			song = origin
		}
		provider, _, _ := strings.Cut(id, ":")
		external := song.Source != target || target == "multisource" && model.PlaylistRef(song.Source, song.ID).Source != provider
		if external && (target == "netease" || target == "multisource") {
			// Never compare the unconverted metadata first. The resolved reference
			// is exactly what the destination will receive, even across wrappers.
			native, err := resolve(s, id)
			if err != nil {
				return nil, err
			}
			if containsPlaylistRef(d, native) {
				return nil, ErrPlaylistDuplicate
			}
			return native, nil
		}
		// Kugou can mix its own catalog and external references in one list.
		// Match each row in its original namespace but preserve the import format.
		// Avoid cache lookups and plugin calls per row on long playlists.
		type catalog struct{ source, provider string }
		resolved := map[catalog]*model.Track{}
		originalProvider := model.PlaylistRef(origin.Source, origin.ID).Source
		if playlistHas(d, func(row *model.Track) bool {
			if row == nil {
				return false
			}
			r := playlistOriginal(row)
			rowProvider := model.PlaylistRef(r.Source, r.ID).Source
			if rowProvider == originalProvider {
				return samePlaylistSong(r, origin)
			}
			if row.Fallback != nil && !samePlaylistSong(r, origin) {
				return false
			}
			k := catalog{r.Source, rowProvider}
			native, seen := resolved[k]
			if !seen {
				if src := c.Plugin(r.Source); src != nil && src.Can(plugin.OpSearch) {
					native, _ = resolve(src, r.ID)
				}
				resolved[k] = native
			}
			if native != nil {
				return referencesSong(r, native)
			}
			return samePlaylistSong(r, origin)
		}) {
			return nil, ErrPlaylistDuplicate
		}
		return song, nil
	}
}

// A successful listening match may have stopped at the first search hit.
// Require independent release evidence before reusing it for a catalog write.
func (c *Content) cachedCatalogSong(target, provider string, t *model.Track) *model.Track {
	if c.Data == nil {
		return nil
	}
	space := c.matchSpace(target, t.Source, provider)
	input := inputKey(t)
	for _, key := range []string{space + "catalog/" + input, c.identityKey(target, t)} {
		m, ok := c.cachedIdentity(key)
		if !ok || !m.Evidence.SafeForWrite() || provider != "" && !strings.HasPrefix(m.TrackID, provider+":") {
			continue
		}
		if key != space+"catalog/"+input && t.Album.ID != "" {
			p := sourceRecallProvider{space: c.matchSpace(target, t.Source, ""), target: t}
			link, ok := peekMatch[releaseLink](c.Data, p.releaseKey(), identityPolicy)
			if !ok || link.AlbumID != m.AlbumID || !link.supports(t) {
				continue
			}
		}
		return &model.Track{Source: target, ID: m.TrackID, Album: model.AlbumRef{ID: m.AlbumID}}
	}
	return nil
}

// A similar title in a refreshed list cannot confirm the write.
func containsPlaylistRef(d *model.PlaylistDetail, t *model.Track) bool {
	return playlistHas(d, func(row *model.Track) bool { return row != nil && (referencesSong(row, t) || referencesSong(t, row)) })
}

func playlistHas(d *model.PlaylistDetail, matches func(*model.Track) bool) bool {
	if d == nil {
		return false
	}
	if d.Rows != nil {
		return slices.ContainsFunc(d.Rows, func(r model.PlaylistRow) bool { return matches(r.Track) })
	}
	return slices.ContainsFunc(d.Tracks, matches)
}

type playlistTarget struct{ space, id string }

// AddTrackChecked returns the target's own rows for an immediate UI update.
// Verify with the plugin directly, bypassing the host's playlist cache.
func (c *Content) AddTrackChecked(target, id string, t *model.Track, done func(*model.PlaylistDetail, error)) {
	key := playlistTarget{c.Space(target), id}
	log.Printf("playlist: select from=%s to=%s playlist=%s track=%s", t.Source, target, externalMetaHash(target, id)[:12], externalMetaHash(t.Source, t.ID)[:12])
	c.addMu.Lock()
	if c.adding == nil {
		c.adding = make(map[playlistTarget][]*model.Track)
	}
	if slices.ContainsFunc(c.adding[key], func(song *model.Track) bool { return samePlaylistSong(song, t) }) {
		c.addMu.Unlock()
		c.Post(func() { done(nil, ErrPlaylistPending) })
		return
	}
	c.adding[key] = append(c.adding[key], t)
	c.addMu.Unlock()
	go func() {
		detail, err := c.writePlaylistTrack(target, key, t, false)
		c.Post(func() {
			c.addMu.Lock()
			pending := slices.DeleteFunc(c.adding[key], func(song *model.Track) bool { return song == t })
			if len(pending) == 0 {
				delete(c.adding, key)
			} else {
				c.adding[key] = pending
			}
			c.addMu.Unlock()
			if key.space != c.Space(target) {
				detail, err = nil, ErrPlaylistUnconfirmed
			}
			if err == nil && c.OnPlaylistChange != nil {
				c.OnPlaylistChange("add", target, id, detail.Name, t.Title, []*model.Track{t})
			}
			done(detail, err)
		})
	}()
}

func (c *Content) writePlaylistTrack(target string, key playlistTarget, t *model.Track, created bool) (*model.PlaylistDetail, error) {
	result := "precheck_failed"
	readback, resolved := "-", "-"
	beforeCount, afterCount := -1, -1
	defer func() {
		log.Printf("playlist: add from=%s to=%s playlist=%s track=%s result=%s resolved=%s readback=%s rows=%d->%d", t.Source, target, externalMetaHash(target, key.id)[:12], externalMetaHash(t.Source, t.ID)[:12], result, resolved, readback, beforeCount, afterCount)
	}()
	s := c.Plugin(target)
	if s == nil {
		return nil, &model.SourceMissing{ID: target}
	}
	readable := s.Can(plugin.OpPlaylist)
	var prior *model.PlaylistDetail
	if readable && !created {
		before, err := s.Playlist(key.id)
		if err != nil {
			return nil, err
		}
		if !before.CompleteFor(target, key.id) {
			result = "invalid_precheck"
			return nil, ErrPlaylistUnconfirmed
		}
		beforeCount = len(before.Rows)
		prior = before
	}
	song, err := c.playlistPlan(target, t)(key.id, prior)
	if errors.Is(err, ErrPlaylistDuplicate) {
		result = "already_present"
		return prior, err
	}
	if err != nil {
		result = "resolution_failed"
		return nil, err
	}
	if key.space != c.Space(target) {
		return nil, ErrPlaylistUnconfirmed
	}
	resolved = externalMetaHash(song.Source, song.ID)[:12]
	result = "write_failed"
	if song.Source == target {
		err = s.AddToPlaylist(key.id, []string{song.ID})
	} else {
		err = s.AddExternalToPlaylist(key.id, []*model.Track{song})
	}
	if err != nil {
		return nil, err
	}
	result = "no_read_support"
	if readable {
		// Some services update the list after acknowledging the write. Only retry
		// the read, never the mutation.
		for _, delay := range []time.Duration{0, 600 * time.Millisecond} {
			time.Sleep(delay)
			if key.space != c.Space(target) {
				break
			}
			d, err := s.Playlist(key.id)
			if err != nil || d == nil {
				result = "readback_failed"
				continue
			}
			readback = externalMetaHash(d.Source, d.ID)[:12]
			afterCount = len(d.Rows)
			if !d.CompleteFor(target, key.id) {
				result = "invalid_readback"
				continue
			}
			result = "missing_after_write"
			if containsPlaylistRef(d, song) || song.Source != target && containsPlaylistRef(d, t) {
				result = "confirmed"
				return d, nil
			}
		}
	}
	return nil, ErrPlaylistUnconfirmed
}

// Restrict a multisource write to the playlist's own provider and keep
// that exact catalog ID for the post-write check.
func (c *Content) catalogSong(s *plugin.Source, list string, t *model.Track) (*model.Track, error) {
	provider := ""
	if s.ID() == "multisource" {
		provider, _, _ = strings.Cut(list, ":")
		if provider != "netease" && provider != "qq" {
			return nil, ErrPlaylistUnconfirmed
		}
	}
	ref := model.PlaylistRef(t.Source, t.ID)
	if provider != "" && ref.Source == provider || provider == "" && ref.Source == s.ID() {
		tr := *t
		tr.Source = s.ID()
		tr.ID = ref.ID
		if tr.Album.ID != "" {
			tr.Album.ID = model.PlaylistRef(t.Source, tr.Album.ID).ID
		}
		if provider != "" {
			if tr.Album.ID != "" {
				tr.Album.ID = provider + ":" + tr.Album.ID
			}
			tr.ID = provider + ":" + tr.ID
		}
		return &tr, nil
	}
	key := c.matchSpace(s.ID(), t.Source, provider) + "catalog/" + inputKey(t)
	if v := c.cachedCatalogSong(s.ID(), provider, t); v != nil {
		return v, nil
	}
	gen := matchGeneration(c.Data)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var stats trackmatch.RecallStats
	rows, err := c.recall(ctx, s, t, provider, trackmatch.RecallOptions{Catalog: true, Observe: func(v trackmatch.RecallStats) { stats = v }, Limit: 3, Verify: func(v trackmatch.Candidate) (bool, error) { return v.Score.SafeForWrite(), nil }})
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 || !rows[0].score.evidence.SafeForWrite() {
		return nil, ErrPlaylistVersion
	}
	tr := rows[0].track
	if ctx.Err() == nil {
		c.saveIdentity(key, gen, []MatchMeta{candidateMeta(rows[0])}, stats)
	}
	return tr, nil
}
