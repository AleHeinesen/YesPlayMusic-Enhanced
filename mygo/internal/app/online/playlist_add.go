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
	if variantConflict(a.Title, b.Title) || distinctScores(a.Album.Name, b.Album.Name) {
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

// Concurrent rows share one provider lookup. Keep definitive verdicts for
// this menu, but let a later preview recover after a transient failure.
// Only verified IDs survive menu closure in the managed disk cache.
func (c *Content) playlistPlan(target string, t *model.Track) func(string, *model.PlaylistDetail) (*model.Track, error) {
	var mu sync.Mutex
	type scope struct {
		space string
		gen   uint64
	}
	type lookup struct {
		run     func() (*model.Track, error)
		retryAt time.Time
	}
	lookups := map[scope]*lookup{}
	origin := playlistOriginal(t)
	resolve := func(src *plugin.Source, list string) (*model.Track, error) {
		provider := ""
		if src.ID() == "multisource" {
			provider, _, _ = strings.Cut(list, ":")
		}
		k := scope{c.matchSpace(src.ID(), origin.Source, provider), matchGeneration(c.Data)}
		mu.Lock()
		entry := lookups[k]
		if entry == nil || !entry.retryAt.IsZero() && time.Now().After(entry.retryAt) {
			entry = &lookup{}
			entry.run = sync.OnceValues(func() (*model.Track, error) {
				song, err := c.catalogSong(src, list, origin)
				if transientPlaylistRead(err) {
					mu.Lock()
					entry.retryAt = time.Now().Add(3 * time.Second)
					mu.Unlock()
				}
				return song, err
			})
			lookups[k] = entry
		}
		mu.Unlock()
		return entry.run()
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
			// Imported rows may carry different credits or a localized title.
			// Only a plausible album and timing warrant a native ID lookup.
			if row.Fallback != nil && !samePlaylistSong(r, origin) {
				if r.Album.ID == "" || origin.Album.ID == "" || !closeDuration(r.Duration, origin.Duration) {
					return false
				}
				if !sharedReleaseTitle(r.Album.Name, origin.Album.Name) && !translatedScoreCandidate(r, origin) {
					return false
				}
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

// Only the catalog key contains IDs confirmed for edits. A listening
// result can supply a candidate, but missing credits need a round trip.
func (c *Content) cachedCatalogCandidate(key, target, provider string, t *model.Track) (MatchMeta, bool) {
	if m, ok := c.cachedIdentity(key); ok && (provider == "" || strings.HasPrefix(m.TrackID, provider+":")) &&
		(provider == "" || m.AlbumID == "" || strings.HasPrefix(m.AlbumID, provider+":")) {
		if m.PlaylistProof != nil {
			if m.PlaylistProof.current(c, t, target, m.AlbumID) {
				return m, true
			}
			return MatchMeta{}, false
		}
		if m.Evidence.SafeForWrite() || needsCreditCheck(m.Evidence) && m.AlbumID != "" {
			return m, true
		}
	}
	m, ok := c.PeekMatchMeta(target, t)
	if !ok || provider != "" && !strings.HasPrefix(m.TrackID, provider+":") {
		return MatchMeta{}, false
	}
	if needsCreditCheck(m.Evidence) && t.Album.ID == "" && m.AlbumID != "" {
		return m, false
	}
	if !m.Evidence.SafeForWrite() {
		return MatchMeta{}, false
	}
	if t.Album.ID != "" {
		p := sourceRecallProvider{space: c.matchSpace(target, t.Source, ""), target: t}
		link, ok := peekMatch[releaseLink](c.Data, p.releaseKey(), identityPolicy)
		if !ok || link.AlbumID != m.AlbumID || !link.supports(t) {
			return MatchMeta{}, false
		}
	}
	return m, true
}

func needsCreditCheck(score trackmatch.Score) bool {
	return score.Confident && !score.Ambiguous && score.DurationKnown && score.Diff <= time.Second &&
		(score.Path == "partial-credits" || score.Path == "attribution")
}

// Compare every plausible row before accepting a native ID. Ranking alone
// may collapse different releases or hide a runner-up outside the margin.
func uniqueCreditMatch(input *model.Track, rows []*model.Track, want model.TrackRef, path string) *model.Track {
	fp := trackMatcher.BuildFingerprint(toMatchTrack(input))
	var match *model.Track
	for _, row := range rows {
		if row == nil || row.ID == "" || variantConflict(input.Title, row.Title) {
			continue
		}
		score, ok := trackMatcher.CompareFingerprints(fp, toMatchTrack(row), 0)
		if !ok || !score.Confident {
			continue
		}
		if model.PlaylistRef(row.Source, row.ID) != want || score.Path != path || !needsCreditCheck(score) {
			return nil
		}
		match = row
	}
	return match
}

func transientPlaylistRead(err error) bool {
	if err == nil || errors.Is(err, trackmatch.ErrRateLimited) || errors.Is(err, context.Canceled) {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var se *model.SourceError
	if !errors.As(err, &se) || se.Kind != model.SourceFailed {
		return false
	}
	reason := strings.ToLower(se.Reason)
	for _, hint := range []string{"timeout", "timed out", "temporarily offline", "connection reset", "unexpected eof", "http 408", "http 500", "http 502", "http 503", "http 504"} {
		if strings.Contains(reason, hint) {
			return true
		}
	}
	return false
}

// Reserve time inside the catalog deadline for one fresh read. Run this
// inside the shared lookup so a slow source cannot cause a retry per row.
// A completed response (including an empty or ambiguous one) is final.
func playlistEvidence[T any](ctx context.Context, source, op string, read func(context.Context) (*T, error)) (*T, error) {
	for attempt, limit := range []time.Duration{2 * time.Second, 4 * time.Second} {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		start := time.Now()
		request, cancel := context.WithTimeout(ctx, limit)
		result, err := read(request)
		if err == nil {
			err = request.Err()
		}
		cancel()
		if err == nil {
			if attempt > 0 {
				log.Printf("playlist: verify source=%s op=%s recovered elapsed=%s", source, op, time.Since(start).Round(time.Millisecond))
			}
			return result, nil
		}
		retry := attempt == 0 && ctx.Err() == nil && transientPlaylistRead(err)
		log.Printf("playlist: verify source=%s op=%s attempt=%d elapsed=%s timeout=%t limited=%t retry=%t", source, op, attempt+1, time.Since(start).Round(time.Millisecond), errors.Is(err, context.DeadlineExceeded), errors.Is(err, trackmatch.ErrRateLimited), retry)
		if !retry {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	return nil, ErrPlaylistUnconfirmed
}

func (c *Content) playlistAlbum(ctx context.Context, src *plugin.Source, id string, gen uint64) (*model.AlbumPage, error) {
	return playlistEvidence(ctx, src.ID(), "album", func(request context.Context) (*model.AlbumPage, error) {
		p := sourceRecallProvider{ctx: request, c: c, src: src, gen: gen, remaining: 1}
		if page := p.cachedPage(src.ID(), id); page != nil {
			return page, nil
		}
		return p.fetchPage(src, id)
	})
}

// Re-read the candidate from its own album, then use its credit and the
// shorter title to find the original catalog ID in the reverse direction.
// This evidence is scoped to one recording, never to the entire artist.
func (c *Content) confirmCredits(ctx context.Context, s *plugin.Source, provider string, t *model.Track, m MatchMeta, gen uint64) (*model.Track, error) {
	if c.Plugin == nil || t.ID == "" || m.AlbumID == "" || !needsCreditCheck(m.Evidence) {
		return nil, ErrPlaylistVersion
	}
	origin := c.Plugin(t.Source)
	if origin == nil || origin.ID() != t.Source || !origin.Can(plugin.OpSearch) {
		return nil, ErrPlaylistVersion
	}
	p := sourceRecallProvider{provider: provider}
	if !p.accepts(m.AlbumID) || !p.accepts(m.TrackID) {
		return nil, ErrPlaylistVersion
	}
	page, err := c.playlistAlbum(ctx, s, m.AlbumID, gen)
	if err != nil {
		return nil, err
	}
	if page == nil || yearsApart(t.Year, page.Album.Year) || m.Album != "" && page.Album.Name != "" && !strings.EqualFold(m.Album, page.Album.Name) {
		return nil, ErrPlaylistVersion
	}
	song := uniqueCreditMatch(t, page.Tracks, model.PlaylistRef(s.ID(), m.TrackID), m.Evidence.Path)
	if song == nil || song.ID != m.TrackID || song.Album.ID != m.AlbumID || song.Title != m.Title || song.ArtistNames() != m.Artist {
		return nil, ErrPlaylistVersion
	}
	ref := model.PlaylistRef(t.Source, t.ID)
	if t.Album.ID != "" {
		srcPage, err := c.playlistAlbum(ctx, origin, t.Album.ID, gen)
		if err != nil {
			return nil, err
		}
		if srcPage == nil || differentReleaseDates(srcPage.Album, page.Album) {
			return nil, ErrPlaylistVersion
		}
		if row := uniqueCreditMatch(song, srcPage.Tracks, ref, m.Evidence.Path); row == nil || row.Album.ID != t.Album.ID {
			return nil, ErrPlaylistVersion
		}
	}
	result, err := playlistEvidence(ctx, origin.ID(), "reverse", func(request context.Context) (*model.SearchResult, error) {
		back := sourceRecallProvider{ctx: request, c: c, src: origin, gen: gen, remaining: 1}
		if t.Source == "multisource" {
			back.provider = ref.Source
		}
		back.space = c.matchSpace(t.Source, s.ID(), back.provider)
		return back.search(t.Title+" "+song.ArtistNames(), model.SearchTracks, 0)
	})
	if err != nil {
		return nil, err
	}
	if result == nil || result.Partial || uniqueCreditMatch(song, result.Tracks, ref, m.Evidence.Path) == nil {
		return nil, ErrPlaylistVersion
	}
	return song, nil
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
	if t.Source == s.ID() && provider == "" {
		// Keep the full native ID. PlaylistRef is only a comparison key.
		tr := *t
		return &tr, nil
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
	space := c.matchSpace(s.ID(), t.Source, provider)
	key := space + "catalog/" + inputKey(t)
	gen := matchGeneration(c.Data)
	m, ready := c.cachedCatalogCandidate(key, s.ID(), provider, t)
	if ready {
		return &model.Track{Source: s.ID(), ID: m.TrackID, Album: model.AlbumRef{ID: m.AlbumID}}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var stats trackmatch.RecallStats
	var tr *model.Track
	if m.TrackID == "" {
		rows, err := c.recall(ctx, s, t, provider, trackmatch.RecallOptions{
			Catalog: true, Limit: maxMatchCandidates,
			Observe: func(v trackmatch.RecallStats) { stats = v },
			Verify: func(v trackmatch.Candidate) (bool, error) {
				return v.Score.SafeForWrite() || needsCreditCheck(v.Score) && v.Track.AlbumID != "", nil
			},
		})
		if err != nil {
			return nil, err
		}
		if len(rows) == 0 {
			return nil, ErrPlaylistVersion
		}
		tr, m = rows[0].track, candidateMeta(rows[0])
		m.PlaylistProof = rows[0].proof
	}
	if (m.PlaylistProof != nil || !m.Evidence.SafeForWrite()) && (stats.Failures != 0 || stats.BudgetExhausted || stats.RateLimited) {
		return nil, ErrPlaylistVersion
	}
	if m.PlaylistProof == nil && !m.Evidence.SafeForWrite() {
		var err error
		tr, err = c.confirmCredits(ctx, s, provider, t, m, gen)
		if err != nil {
			return nil, err
		}
	}
	if ctx.Err() != nil || space != c.matchSpace(s.ID(), t.Source, provider) || gen != matchGeneration(c.Data) {
		return nil, ErrPlaylistUnconfirmed
	}
	c.saveIdentity(key, gen, []MatchMeta{m}, stats)
	return tr, nil
}
