package online

import (
	"errors"
	"log"
	"slices"
	"strings"
	"time"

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
	// A target can replace an external song with its own catalog ID. Require
	// the full version title and artist credits, never just a fuzzy title hit.
	if len(a.Artists) == 0 || len(b.Artists) == 0 {
		return false
	}
	if a.Duration > 0 && b.Duration > 0 {
		if (a.Duration - b.Duration).Abs() > 2*time.Second {
			return false
		}
	} else if !samePlaylistText(a.Album.Name, b.Album.Name) {
		return false
	}
	if !samePlaylistText(a.Title, b.Title) {
		return false
	}
	_, ratio := matchArtistSets(a.Artists, b.Artists)
	return ratio == 1
}

// Keep brackets and their contents, including live, remix and edition names.
func samePlaylistText(a, b string) bool {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	return a != "" && b != "" && trackMatcher.NormalizeInput(a) == trackMatcher.NormalizeInput(b)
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
	if readable && !created {
		before, err := s.Playlist(key.id)
		if err != nil {
			return nil, err
		}
		if before == nil {
			return nil, errors.New("missing playlist")
		}
		if PlaylistContains(before, t) {
			result = "already_present"
			return before, ErrPlaylistDuplicate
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
			if PlaylistContains(d, t) {
				result = "confirmed"
				return d, nil
			}
		}
	}
	return nil, ErrPlaylistUnconfirmed
}
