package online

import (
	"context"
	"errors"
	"log"
	"slices"
	"strings"
	"time"

	trackmatch "github.com/AleHeinesen/music-track-match/reference/go"
	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

var (
	ErrPlaylistPending     = errors.New("track addition already in progress")
	ErrPlaylistDuplicate   = errors.New("track already in playlist")
	ErrPlaylistUnconfirmed = errors.New("playlist addition not confirmed")
)

func playlistRef(source, id string) model.TrackRef {
	// Provider-prefixed IDs can also be exposed by the standalone plugin.
	if source == "multisource" {
		if provider, raw, ok := strings.Cut(id, ":"); ok && (provider == "qq" || provider == "netease") {
			source, id = provider, raw
		}
	}
	// The album, audio ID and duration of a cloud file can change on import.
	if hash, _, ok := strings.Cut(id, "|"); ok && len(hash) == 32 && source == "kugou-lite" {
		id = strings.ToLower(hash)
	}
	return model.TrackRef{Source: source, ID: id}
}

func referencesSong(a, b *model.Track) bool {
	if b.Source == "" || b.ID == "" {
		return false
	}
	ref := playlistRef(b.Source, b.ID)
	if playlistRef(a.Source, a.ID) == ref || a.Source != b.Source && a.ID == b.Key() {
		return true
	}
	if fb := a.Fallback; fb != nil && fb.Source != "" && fb.ID != "" {
		orig := playlistRef(fb.Source, fb.ID)
		if orig == ref || b.Fallback != nil && orig == playlistRef(b.Fallback.Source, b.Fallback.ID) {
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
	// Apply the same version, timing and credit gates as a native catalog write.
	if a.Duration > 0 && b.Duration > 0 && (a.Duration-b.Duration).Abs() > 2*time.Second && (a.ISRC == "" || b.ISRC == "") {
		return false
	}
	candidate := toMatchTrack(b)
	if candidate.ID == "" {
		candidate.ID = "candidate"
	}
	score, ok := trackMatcher.CompareFingerprints(trackMatcher.BuildFingerprint(toMatchTrack(a)), candidate, 0)
	return ok && score.SafeForWrite()
}

// PlaylistContains uses the editable rows when present. A playlist's summary
// may only contain a preview or still describe the rows before a removal.
func PlaylistContains(d *model.PlaylistDetail, t *model.Track) bool {
	if d == nil {
		return false
	}
	if d.Rows != nil {
		return slices.ContainsFunc(d.Rows, func(r model.PlaylistRow) bool { return samePlaylistSong(r.Track, t) })
	}
	return slices.ContainsFunc(d.Tracks, func(song *model.Track) bool { return samePlaylistSong(song, t) })
}

// Use the original reference when sending a cloud placeholder back to its
// source, or when copying it between playlists supporting external tracks.
func playlistInput(s *plugin.Source, id string, t *model.Track) *model.Track {
	song := *t
	if fb := t.Fallback; fb != nil && fb.Source != "" && fb.ID != "" && (fb.Source == s.ID() || s.Info().AcceptExternalTracks) {
		song.Source, song.ID, song.Fallback = fb.Source, fb.ID, nil
	}
	if s.ID() == "multisource" && song.Source == s.ID() {
		provider, _, _ := strings.Cut(id, ":")
		ref := playlistRef(song.Source, song.ID)
		if ref.Source != song.Source && ref.Source != provider && s.Info().AcceptExternalTracks {
			// Ask the destination catalog to match the other provider's song.
			song.Source, song.ID = ref.Source, ref.ID
		}
	}
	return &song
}

type playlistTarget struct{ space, id string }

// AddTrackChecked returns the target's own rows for an immediate UI update.
// Verify with the plugin directly, bypassing the host's playlist cache.
func (c *Content) AddTrackChecked(target, id string, t *model.Track, done func(*model.PlaylistDetail, error)) {
	key := playlistTarget{c.Space(target), id}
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
	defer func() {
		log.Printf("playlist: add from=%s to=%s playlist=%s track=%s result=%s", t.Source, target, externalMetaHash(target, key.id)[:12], externalMetaHash(t.Source, t.ID)[:12], result)
	}()
	s := c.Plugin(target)
	if s == nil {
		return nil, &model.SourceMissing{ID: target}
	}
	song := playlistInput(s, key.id, t)
	readable := s.Can(plugin.OpPlaylist)
	var prior *model.PlaylistDetail
	if readable && !created {
		before, err := s.Playlist(key.id)
		if err != nil {
			return nil, err
		}
		if before == nil {
			return nil, errors.New("missing playlist")
		}
		prior = before
		if PlaylistContains(before, t) {
			result = "already_present"
			return before, ErrPlaylistDuplicate
		}
	}
	// Resolve a native ID only in catalogs that store native references.
	// Other providers (including cloud placeholders) own their import format.
	if song.Source != target && (target == "netease" || target == "multisource") && s.Can(plugin.OpSearch) {
		native, err := c.catalogSong(s, key.id, song)
		if err != nil {
			return nil, err
		}
		song = native
		if prior != nil && PlaylistContains(prior, song) {
			result = "already_present"
			return prior, ErrPlaylistDuplicate
		}
	}
	if key.space != c.Space(target) {
		return nil, ErrPlaylistUnconfirmed
	}
	result = "write_failed"
	var err error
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
			result = "missing_after_write"
			if PlaylistContains(d, song) || song.Source != target && PlaylistContains(d, t) {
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
	ref := playlistRef(t.Source, t.ID)
	if provider != "" && ref.Source == provider || provider == "" && ref.Source == s.ID() {
		tr := *t
		tr.Source = s.ID()
		tr.ID = ref.ID
		if provider != "" {
			tr.ID = provider + ":" + tr.ID
		}
		return &tr, nil
	}
	key := c.key(s.ID(), "catalog3/"+provider+"/"+inputKey(t))
	if v, ok := peekMatch[model.Track](c.Data, key, PolicyAlbum); ok {
		return v, nil
	}
	gen := matchGeneration(c.Data)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	rows, err := c.recall(ctx, s, t, provider, trackmatch.RecallOptions{Catalog: true, Limit: 3, Verify: func(v trackmatch.Candidate) (bool, error) { return v.Score.SafeForWrite(), nil }})
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, &model.SourceError{Kind: model.SourceUnavailable, Source: s.Info().Name, Op: plugin.OpAddToPlaylist}
	}
	tr := rows[0].track
	matchStore(c.Data, key, PolicyAlbum, tr, gen)
	return tr, nil
}
