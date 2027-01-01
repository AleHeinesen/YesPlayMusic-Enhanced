package online

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

// Content is the pages of the music source in use, kept in Data.
type Content struct {
	requests matchRequests
	Data     *Data
	// Plugin is a running source by ID, nil if there is none.
	Plugin func(id string) *plugin.Source
	// Sources returns all currently running source plugins, used for on-demand
	// cross-source quality discovery; optional.
	Sources func() []*plugin.Source
	// TrackOverride returns a user-chosen alternate source and quality for a
	// track key ("<source>:<id>"); optional.
	TrackOverride func(trackKey string) (model.TrackSourceChoice, bool)
	// AutoBest reports whether automatic multi-platform highest-quality
	// selection is enabled; optional.
	AutoBest func() bool
	// Chosen is the ID of the source in use.
	Chosen func() string
	Post   func(func())
	// Account is who is signed in to a source, "" for no one: each
	// account's content is kept apart.
	Account  func(source string) string
	revOnce  sync.Once
	revision *ui.Signal[int]
	language atomic.Value // a string: see SetLanguage
	// libraries are those read, by source, account and language; main thread.
	libraries map[string]*Library

	// Busy, if set, reports whether the song playing is still fetched, which
	// comes before what is fetched ahead. IdleAfter and IdleEvery are other
	// times for that than idleAfter and idleEvery, for tests.
	Busy                 func() bool
	IdleAfter, IdleEvery time.Duration
	idle                 idle

	QualityStreams  *Streams
	measurements    audioMeasurements
	bestMu          sync.Mutex
	best            map[string]QualityCandidate
	runtimeFallback map[string]QualityCandidate

	// CoverProbe overrides the HTTP header probe used to measure cross-source
	// cover dimensions and byte sizes; nil uses defaultCoverProbe.
	CoverProbe    func(rawURL string) (width, height int, totalBytes int64, ok bool)
	coverRevOnce  sync.Once
	coverRev      *ui.Signal[int]
	coverSemOnce  sync.Once
	coverSem      chan struct{}
	coverMu       sync.RWMutex
	coverMem      map[string]CoverMeta
	coverInFlight map[string]bool

	addMu  sync.Mutex
	adding map[playlistTarget][]*model.Track

	// OnPlaylistChange is notified on playlist creation / track addition for
	// lightweight local backup history.
	OnPlaylistChange func(action, source, playlistID, playlistName, summary string, tracks []*model.Track)
}

// SetLanguage tells the language sources answer in from now on: what they
// said in another is kept apart.
func (c *Content) SetLanguage(tag string) { c.language.Store(tag) }

func (c *Content) rev() *ui.Signal[int] {
	c.revOnce.Do(func() { c.revision = ui.NewSignal(0) })
	return c.revision
}

// Revision changes when content was forgotten, for what shows it to be
// fetched again.
func (c *Content) Revision() ui.Reader[int] { return c.rev() }

// Forgot tells what shows content that some was forgotten; any goroutine.
func (c *Content) Forgot() {
	c.measurements.mu.Lock()
	clear(c.measurements.byKey)
	c.measurements.mu.Unlock()
	c.bestMu.Lock()
	clear(c.best)
	clear(c.runtimeFallback)
	c.bestMu.Unlock()
	c.coverMu.Lock()
	clear(c.coverMem)
	clear(c.coverInFlight)
	c.coverMu.Unlock()
	r := c.rev()
	c.Post(func() {
		c.forgetLibraries()
		r.Set(r.Peek() + 1)
	})
}

// Source is the ID of the source in use, "local" for music files.
func (c *Content) Source() string { return c.Chosen() }

// Can reports whether the source in use has op.
func (c *Content) Can(op string) bool {
	s := c.Plugin(c.Chosen())
	return s != nil && s.Can(plugin.Op(op))
}

// SourceCan reports whether a source has op.
func (c *Content) SourceCan(source, op string) bool {
	s := c.Plugin(source)
	return s != nil && s.Can(plugin.Op(op))
}

// SearchKinds are what a source searches.
func (c *Content) SearchKinds(source string) []model.SearchKind {
	if s := c.Plugin(source); s != nil {
		return s.SearchKinds()
	}
	return nil
}

// SourceQualities returns the localized audio quality tiers declared in the
// source's plugin.json, or nil when the source declares none.
func (c *Content) SourceQualities(source string) []model.QualityOption {
	s := c.Plugin(source)
	if s == nil {
		return nil
	}
	raw := s.Info().Qualities
	if len(raw) == 0 {
		return nil
	}
	lang, _ := c.language.Load().(string)
	out := make([]model.QualityOption, 0, len(raw))
	for _, q := range raw {
		if model.IsProcessedQuality(q.ID) {
			continue
		}
		q.Label = s.Translate(lang, q.Label)
		q.ShortLabel = s.Translate(lang, q.ShortLabel)
		q.Description = s.Translate(lang, q.Description)
		q.Group = s.Translate(lang, q.Group)
		out = append(out, q)
	}
	return out
}

// SourceName returns the localized display name of a running source plugin,
// falling back to source when unavailable.
func (c *Content) SourceName(source string) string {
	if s := c.Plugin(source); s != nil {
		lang, _ := c.language.Load().(string)
		if name := s.Translate(lang, s.Info().Name); name != "" {
			return name
		}
		if s.Info().Name != "" {
			return s.Info().Name
		}
	}
	return source
}

// BasePlaybackSource resolves t's intrinsic playback source and track ID
// (following Track.Fallback when its target plugin is running, ignoring any
// user per-track override).
func (c *Content) BasePlaybackSource(t *model.Track) (source, id string) {
	if t == nil {
		return "", ""
	}
	if fb := t.Fallback; fb != nil && fb.Source != "" && fb.ID != "" &&
		fb.Source != model.SourceLocal && fb.Source != t.Source && c.Plugin != nil {
		if s := c.Plugin(fb.Source); s != nil && s.Can(plugin.OpStream) {
			return fb.Source, fb.ID
		}
	}
	return t.Source, t.ID
}

// HasTrackOverride reports whether t has an active user-chosen per-track
// source/quality override whose target plugin is running and can stream.
func (c *Content) HasTrackOverride(t *model.Track) bool {
	if t == nil || c.TrackOverride == nil || c.Plugin == nil {
		return false
	}
	choice, ok := c.TrackOverride(t.Key())
	if !ok || choice.Source == "" || choice.ID == "" || choice.Source == model.SourceLocal ||
		!model.ValidQualityID(choice.Quality) || model.IsProcessedQuality(choice.Quality) {
		return false
	}
	s := c.Plugin(choice.Source)
	return s != nil && s.Can(plugin.OpStream)
}

// PlaybackTarget resolves which plugin source, track ID, and optional
// per-track quality override handle playback for t. Precedence:
//  1. User TrackOverride (when its target plugin is running and can stream)
//  2. Cached AutoBest winner (when AutoBest is enabled and resolved)
//  3. Track.Fallback or t's own Source/ID.
func (c *Content) PlaybackTarget(t *model.Track) (source, id, quality string) {
	if t == nil {
		return "", "", ""
	}
	if c.TrackOverride != nil && c.Plugin != nil {
		if choice, ok := c.TrackOverride(t.Key()); ok && choice.Source != "" && choice.ID != "" &&
			choice.Source != model.SourceLocal && model.ValidQualityID(choice.Quality) &&
			!model.IsProcessedQuality(choice.Quality) {
			if s := c.Plugin(choice.Source); s != nil && s.Can(plugin.OpStream) {
				return choice.Source, choice.ID, choice.Quality
			}
		}
	}
	if c.AutoBest != nil && c.AutoBest() {
		if src, tid, q, ok := c.PeekBestTarget(t); ok {
			return src, tid, q
		}
	}
	if src, tid, q, ok := c.PeekRuntimeFallback(t); ok {
		return src, tid, q
	}
	src, tid := c.BasePlaybackSource(t)
	return src, tid, ""
}

// PlaybackSource resolves which plugin source and track ID handle playback
// (stream, qualities, and fallback lyrics) for t.
func (c *Content) PlaybackSource(t *model.Track) (source, id string) {
	src, tid, _ := c.PlaybackTarget(t)
	return src, tid
}

// PlaybackQualityOverride returns the saved per-track quality override for t
// when an alternate source override is active, or "" otherwise.
func (c *Content) PlaybackQualityOverride(t *model.Track) string {
	_, _, q := c.PlaybackTarget(t)
	return q
}

// QualitiesFor returns the available audio quality tiers for a specific plugin
// source and track ID, querying its optional qualities op (cached in memory)
// and merging missing labels/groups from the source's manifest declarations.
func (c *Content) QualitiesFor(source, id string, done func([]model.QualityOption, error)) {
	if source == "" || source == model.SourceLocal || id == "" {
		c.Post(func() { done(nil, nil) })
		return
	}
	static := c.SourceQualities(source)
	if !c.SourceCan(source, plugin.OpQualities) {
		c.Post(func() { done(static, nil) })
		return
	}
	lang, _ := c.language.Load().(string)
	go func() {
		opts, err := c.qualitiesSync(source, id, lang)
		c.observeCachedOptions(source, id, opts)
		c.Post(func() { done(opts, err) })
	}()
}

func (c *Content) qualitiesSync(source, id, lang string) ([]model.QualityOption, error) {
	return c.qualitiesContext(context.Background(), source, id, lang, false)
}

func (c *Content) qualitiesContext(ctx context.Context, source, id, lang string, matching bool) ([]model.QualityOption, error) {
	static := c.SourceQualities(source)
	if !c.SourceCan(source, plugin.OpQualities) {
		return static, nil
	}
	path := "qualities/" + url.PathEscape(id)
	policy := PolicyQualities
	if matching {
		path = "checked3/" + path
		policy.Fresh = time.Minute
	}
	type box struct {
		Options []model.QualityOption
	}
	key := c.key(source, path)
	got, hit := peekMatch[box](c.Data, key, policy)
	var err error
	if !hit {
		gen := matchGeneration(c.Data)
		got, err = sharedProviderRequest(ctx, c, source, model.PlaylistRef(source, id).Source, key, func(work context.Context) (*box, error) {
			src := c.Plugin(source)
			if src == nil {
				return nil, &model.SourceMissing{ID: source}
			}
			opts, err := src.QualitiesContext(work, id, matching)
			if err != nil {
				return nil, err
			}
			box := &box{Options: opts}
			if work.Err() == nil && len(opts) > 0 {
				matchStore(c.Data, key, policy, box, gen)
			}
			return box, nil
		})
	}
	if err != nil || got == nil || len(got.Options) == 0 {
		if matching && err == nil {
			return nil, fmt.Errorf("no quality data from %s", source)
		}
		return static, err
	}
	byID := make(map[string]model.QualityOption, len(static))
	for _, q := range static {
		byID[q.ID] = q
	}
	src := c.Plugin(source)
	tr := func(text string) string {
		if src == nil || text == "" {
			return text
		}
		return src.Translate(lang, text)
	}
	merged := make([]model.QualityOption, 0, len(got.Options))
	for _, q := range got.Options {
		if model.IsProcessedQuality(q.ID) {
			continue
		}
		q.Label = tr(q.Label)
		q.ShortLabel = tr(q.ShortLabel)
		q.Description = tr(q.Description)
		q.Group = tr(q.Group)
		q.Reason = tr(q.Reason)
		if base, ok := byID[q.ID]; ok {
			if q.Label == "" {
				q.Label = base.Label
			}
			if q.ShortLabel == "" {
				q.ShortLabel = base.ShortLabel
			}
			if q.Description == "" {
				q.Description = base.Description
			}
			if q.Group == "" {
				q.Group = base.Group
			}
			q.Default = base.Default
		}
		if q.Label == "" {
			q.Label = q.ID
		}
		if q.ShortLabel == "" {
			q.ShortLabel = q.Label
		}
		merged = append(merged, q)
	}
	// Processed tiers alone cannot confirm a playable fallback. An empty
	// list otherwise lets the caller assume the default quality is available.
	if matching && len(merged) == 0 {
		return nil, fmt.Errorf("no supported quality from %s", source)
	}
	return merged, nil
}

// TrackQualities returns the available audio quality tiers for a track,
// querying the playback plugin's optional qualities op (cached in memory) and
// merging missing labels/groups from its manifest declarations. On error, done
// receives the static manifest qualities alongside the error.
func (c *Content) TrackQualities(t *model.Track, done func([]model.QualityOption, error)) {
	if t == nil || !t.FromPlugin() {
		c.Post(func() { done(nil, nil) })
		return
	}
	source, id := c.PlaybackSource(t)
	c.QualitiesFor(source, id, done)
}

// Space is the cache namespace of a source, "source@account".
func (c *Content) Space(source string) string {
	a := ""
	if c.Account != nil {
		a = c.Account(source)
	}
	if a == "" {
		a = "guest"
	}
	return source + "@" + a
}

func (c *Content) key(source, path string) string {
	lang, _ := c.language.Load().(string)
	if lang == "" {
		lang = "zh-CN"
	}
	// Older Kugou pages lost nested artist credits and split titles at
	// dashes. Keep those pages separate across plugin upgrades.
	if source == "kugou-lite" && strings.HasPrefix(path, "album/") && c.Plugin != nil {
		if src := c.Plugin(source); src != nil {
			path = "album-v2/" + url.PathEscape(src.Info().Version) + "/" + strings.TrimPrefix(path, "album/")
		}
	}
	return c.Space(source) + "/" + lang + "/" + path
}

// on runs fn with the source of id, or fails.
func on[T any](c *Content, source string, fn func(s *plugin.Source) (*T, error)) func() (*T, error) {
	return func() (*T, error) {
		s := c.Plugin(source)
		if s == nil {
			return nil, &model.SourceMissing{ID: source}
		}
		return fn(s)
	}
}

// Home is the source's home page.
func (c *Content) Home() *Result[model.Browse] {
	src := c.Source()
	return Load(c.Data, c.Post, c.key(src, "home"), PolicyHome, c.home(src))
}

func (c *Content) home(source string) func() (*model.Browse, error) {
	return on(c, source, func(s *plugin.Source) (*model.Browse, error) { return s.Home() })
}

// Browse is a page of the source's Discover, "" for its first.
func (c *Content) Browse(page string) *Result[model.Browse] {
	src := c.Source()
	return Load(c.Data, c.Post, c.key(src, "browse/"+url.PathEscape(page)), PolicyBrowse, c.browse(src, page))
}

func (c *Content) browse(source, page string) func() (*model.Browse, error) {
	return on(c, source, func(s *plugin.Source) (*model.Browse, error) { return s.Browse(page) })
}

// Search finds a page of results of a kind in a source, and gives it to
// done on the main thread.
func (c *Content) Search(source, query string, kind model.SearchKind, offset int, done func(*model.SearchResult, error)) {
	path := fmt.Sprintf("search/%s/%s/%d", kind, url.PathEscape(query), offset)
	go func() {
		r, err := Get(c.Data, c.key(source, path), PolicySearch,
			on(c, source, func(s *plugin.Source) (*model.SearchResult, error) { return s.Search(query, kind, offset) }))
		c.Post(func() { done(r, err) })
	}()
}

// Suggest are searches that start as query does. It goes to the source
// each time: what it suggests changes with each letter.
func (c *Content) Suggest(src, query string, done func([]string)) {
	go func() {
		s := c.Plugin(src)
		var out []string
		if s != nil && s.Can(plugin.OpSuggest) {
			out, _ = s.Suggest(query)
		}
		c.Post(func() { done(out) })
	}()
}

// HotSearches are what many search now.
func (c *Content) HotSearches() *Result[[]model.HotSearch] {
	src := c.Source()
	return Load(c.Data, c.Post, c.key(src, "hotSearches"), PolicyHot,
		on(c, src, func(s *plugin.Source) (*[]model.HotSearch, error) {
			h, err := s.HotSearches()
			return &h, err
		}))
}

// Album is an album of a source with its songs.
func (c *Content) Album(source, id string) *Result[model.AlbumPage] {
	return Load(c.Data, c.Post, c.key(source, "album/"+url.PathEscape(id)), PolicyAlbum,
		on(c, source, func(s *plugin.Source) (*model.AlbumPage, error) { return s.Album(id) }))
}

// Artist is an artist of a source.
func (c *Content) Artist(source, id string) *Result[model.ArtistPage] {
	return Load(c.Data, c.Post, c.key(source, "artist/"+url.PathEscape(id)), PolicyArtist,
		on(c, source, func(s *plugin.Source) (*model.ArtistPage, error) { return s.Artist(id) }))
}

// ArtistSongs returns a sorted, paginated slice of an artist's tracks from a
// source ("hot" or "time") and gives it to done on the main thread.
func (c *Content) ArtistSongs(source, id, sort string, offset, limit int, done func(*model.TrackPage, error)) {
	if sort != "time" {
		sort = "hot"
	}
	if limit <= 0 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	path := fmt.Sprintf("artist-songs/%s/%s/%d/%d", url.PathEscape(id), sort, offset, limit)
	go func() {
		page, err := Get(c.Data, c.key(source, path), PolicyArtist,
			on(c, source, func(s *plugin.Source) (*model.TrackPage, error) {
				return s.ArtistSongs(id, sort, offset, limit)
			}))
		c.Post(func() { done(page, err) })
	}()
}

// Playlist is a playlist of a source with its songs.
func (c *Content) Playlist(source, id string) *Result[model.PlaylistDetail] {
	return Load(c.Data, c.Post, c.key(source, "playlist/"+url.PathEscape(id)), PolicyPlaylist,
		on(c, source, func(s *plugin.Source) (*model.PlaylistDetail, error) {
			d, err := s.Playlist(id)
			if err == nil && d != nil {
				c.EnrichPlaylistDetail(d)
			}
			return d, err
		}))
}

func trackNeedsFallbackArtistIDs(t *model.Track) bool {
	if t == nil || t.Fallback == nil || t.Fallback.Source == "" || t.Fallback.Source == model.SourceLocal || t.Album.ID == "" {
		return false
	}
	if len(t.Artists) == 0 {
		return true
	}
	for _, a := range t.Artists {
		if a.ID != "" {
			return false
		}
	}
	return true
}

// NeedsFallbackEnrich reports whether any track in d carries a Fallback
// reference with an Album.ID but missing Artist IDs (e.g. legacy cross-source
// playlist entries saved before artist IDs were persisted).
func NeedsFallbackEnrich(d *model.PlaylistDetail) bool {
	if d == nil {
		return false
	}
	for _, t := range d.Tracks {
		if trackNeedsFallbackArtistIDs(t) {
			return true
		}
		if _, ok := syntheticPlaceholderHash(t); ok {
			return true
		}
	}
	for _, r := range d.Rows {
		if trackNeedsFallbackArtistIDs(r.Track) {
			return true
		}
		if _, ok := syntheticPlaceholderHash(r.Track); ok {
			return true
		}
	}
	return false
}

// EnrichTrackFromCache returns a shallow copy of t with cross-device placeholder
// metadata or missing Fallback Artist IDs filled from the local disk cache
// (no network I/O). Returns t unchanged if no enrichment is cached.
func (c *Content) EnrichTrackFromCache(t *model.Track) *model.Track {
	if c == nil || c.Data == nil || t == nil {
		return t
	}
	t = c.recoverPlaceholderFromCache(t)
	if !trackNeedsFallbackArtistIDs(t) {
		return t
	}
	raw, _, ok := c.Data.Peek(c.key(t.Fallback.Source, "album/"+url.PathEscape(t.Album.ID)), PolicyAlbum)
	if !ok {
		return t
	}
	var page model.AlbumPage
	if json.Unmarshal(raw, &page) != nil {
		return t
	}
	artists := fallbackArtistsFromAlbum(&page, t.Fallback.ID)
	if len(artists) == 0 {
		return t
	}
	cp := *t
	cp.Artists = slices.Clone(artists)
	return &cp
}

func (c *Content) enrichDetailFromCache(d *model.PlaylistDetail) {
	if c == nil || c.Data == nil || d == nil {
		return
	}
	for i, t := range d.Tracks {
		if enriched := c.EnrichTrackFromCache(t); enriched != t {
			d.Tracks[i] = enriched
		}
	}
	for i, r := range d.Rows {
		if enriched := c.EnrichTrackFromCache(r.Track); enriched != r.Track {
			d.Rows[i].Track = enriched
		}
	}
}

func fallbackArtistsFromAlbum(page *model.AlbumPage, trackID string) []model.ArtistRef {
	if page == nil {
		return nil
	}
	for _, tr := range page.Tracks {
		if tr != nil && tr.ID == trackID && len(tr.Artists) > 0 {
			return tr.Artists
		}
	}
	if len(page.Album.Artists) > 0 {
		return page.Album.Artists
	}
	if page.Album.ArtistID != "" && page.Album.Artist != "" {
		return []model.ArtistRef{{ID: page.Album.ArtistID, Name: page.Album.Artist}}
	}
	return nil
}

// EnrichPlaylistDetail backfills missing Artist IDs on fallback/external tracks
// in d by looking up each fallback track's album on its owning source plugin
// (cached via PolicyAlbum). Must be called off the main thread.
func (c *Content) EnrichPlaylistDetail(d *model.PlaylistDetail) {
	if c == nil || d == nil {
		return
	}
	var allTracks []*model.Track
	seenAll := map[*model.Track]bool{}
	collect := func(t *model.Track) {
		if t == nil || seenAll[t] {
			return
		}
		seenAll[t] = true
		allTracks = append(allTracks, t)
	}
	for _, t := range d.Tracks {
		collect(t)
	}
	for _, r := range d.Rows {
		collect(r.Track)
	}
	c.recoverCrossDevicePlaceholders(allTracks)

	type albumKey struct{ source, id string }
	var targets []*model.Track
	for _, t := range allTracks {
		if trackNeedsFallbackArtistIDs(t) {
			targets = append(targets, t)
		}
	}
	if len(targets) == 0 {
		return
	}
	albums := map[albumKey]*model.AlbumPage{}
	const maxLookups = 16
	for _, t := range targets {
		k := albumKey{source: t.Fallback.Source, id: t.Album.ID}
		if _, ok := albums[k]; ok {
			continue
		}
		if len(albums) >= maxLookups {
			break
		}
		if !c.SourceCan(k.source, plugin.OpAlbum) {
			albums[k] = nil
			continue
		}
		page, err := Get(c.Data, c.key(k.source, "album/"+url.PathEscape(k.id)), PolicyAlbum,
			on(c, k.source, func(s *plugin.Source) (*model.AlbumPage, error) { return s.Album(k.id) }))
		if err != nil {
			albums[k] = nil
			continue
		}
		albums[k] = page
	}
	for _, t := range targets {
		page := albums[albumKey{source: t.Fallback.Source, id: t.Album.ID}]
		if artists := fallbackArtistsFromAlbum(page, t.Fallback.ID); len(artists) > 0 {
			t.Artists = slices.Clone(artists)
		}
	}
}

// Profile is the page of who is signed in to a source, read again each time
// it is shown.
func (c *Content) Profile(source string) *Result[model.Profile] {
	return Load(c.Data, c.Post, c.key(source, "profile"), PolicyMine,
		on(c, source, func(s *plugin.Source) (*model.Profile, error) { return s.Profile() }))
}

// AlbumNow finds an album of a source with its songs, and gives it to done
// on the main thread.
func (c *Content) AlbumNow(source, id string, done func(*model.AlbumPage, error)) {
	go func() {
		v, err := Get(c.Data, c.key(source, "album/"+url.PathEscape(id)), PolicyAlbum,
			on(c, source, func(s *plugin.Source) (*model.AlbumPage, error) { return s.Album(id) }))
		c.Post(func() { done(v, err) })
	}()
}

// ArtistNow finds an artist of a source with their songs, and gives it to
// done on the main thread.
func (c *Content) ArtistNow(source, id string, done func(*model.ArtistPage, error)) {
	go func() {
		v, err := Get(c.Data, c.key(source, "artist/"+url.PathEscape(id)), PolicyArtist,
			on(c, source, func(s *plugin.Source) (*model.ArtistPage, error) { return s.Artist(id) }))
		c.Post(func() { done(v, err) })
	}()
}

// PlaylistChanged has a playlist read again when next shown.
func (c *Content) PlaylistChanged(source, id string) {
	key := c.key(source, "playlist/"+url.PathEscape(id))
	go c.Data.Delete(key)
}

// PlaylistCache returns a disk-backed cache adapter for the Playlists service,
// storing playlist lists and details inside Content.Data so they obey TTL,
// LRU size caps, account/language scoping, plugin invalidation, and Clear Cache.
func (c *Content) PlaylistCache() *PlaylistCache { return &PlaylistCache{c: c} }

// PlaylistCache persists playlist lists and details in Content.Data.
type PlaylistCache struct{ c *Content }

func (pc *PlaylistCache) ReadList(source string) ([]model.Playlist, bool, bool) {
	if pc == nil || pc.c == nil || pc.c.Data == nil {
		return nil, false, false
	}
	raw, age, ok := pc.c.Data.Peek(pc.c.key(source, "library/playlists"), PolicyMine)
	if !ok {
		return nil, false, false
	}
	var list []model.Playlist
	if json.Unmarshal(raw, &list) != nil {
		return nil, false, false
	}
	model.KnowImages(list)
	return list, age < PolicyPlaylist.Fresh, true
}

func (pc *PlaylistCache) WriteList(source string, list []model.Playlist) {
	if pc == nil || pc.c == nil || pc.c.Data == nil {
		return
	}
	pc.c.Data.Put(pc.c.key(source, "library/playlists"), PolicyMine, list)
}

func (pc *PlaylistCache) DeleteList(source string) {
	if pc == nil || pc.c == nil || pc.c.Data == nil {
		return
	}
	pc.c.Data.Delete(pc.c.key(source, "library/playlists"))
}

func (pc *PlaylistCache) ReadDetail(source, id string) (*model.PlaylistDetail, bool, bool) {
	if pc == nil || pc.c == nil || pc.c.Data == nil {
		return nil, false, false
	}
	raw, age, ok := pc.c.Data.Peek(pc.c.key(source, "playlist/"+url.PathEscape(id)), PolicyPlaylist)
	if !ok {
		return nil, false, false
	}
	var detail model.PlaylistDetail
	if json.Unmarshal(raw, &detail) != nil {
		return nil, false, false
	}
	model.KnowImages(&detail)
	pc.c.enrichDetailFromCache(&detail)
	return &detail, age < PolicyPlaylist.Fresh, true
}

func (pc *PlaylistCache) WriteDetail(source, id string, detail *model.PlaylistDetail) {
	if pc == nil || pc.c == nil || pc.c.Data == nil || detail == nil {
		return
	}
	pc.c.Data.Put(pc.c.key(source, "playlist/"+url.PathEscape(id)), PolicyPlaylist, detail)
}

func (pc *PlaylistCache) DeleteDetail(source, id string) {
	if pc == nil || pc.c == nil || pc.c.Data == nil {
		return
	}
	pc.c.Data.Delete(pc.c.key(source, "playlist/"+url.PathEscape(id)))
}

// Similar are songs like one.
func (c *Content) Similar(t *model.Track) *Result[[]*model.Track] {
	return Load(c.Data, c.Post, c.key(t.Source, "similar/"+url.PathEscape(t.ID)), PolicySimilar,
		on(c, t.Source, func(s *plugin.Source) (*[]*model.Track, error) {
			out, err := s.Similar(t.ID)
			return &out, err
		}))
}

// featureSource resolves which plugin source and track ID handle an optional
// track feature op (such as comments or trackStats). Tracks with an explicit
// Fallback prefer their delegated playback source when it supports op;
// otherwise t's own source is preferred, falling back to its playback source.
func (c *Content) featureSource(t *model.Track, op string) (source, id string) {
	if t == nil || !t.FromPlugin() {
		return "", ""
	}
	pbSrc, pbID := c.PlaybackSource(t)
	if t.Fallback != nil && pbSrc != "" && pbID != "" && pbSrc != t.Source && c.SourceCan(pbSrc, op) {
		return pbSrc, pbID
	}
	if c.SourceCan(t.Source, op) {
		return t.Source, t.ID
	}
	if pbSrc != "" && pbID != "" && c.SourceCan(pbSrc, op) {
		return pbSrc, pbID
	}
	return "", ""
}

// CanTrackOp reports whether t can perform an optional track feature op via
// either its own source or its active playback source.
func (c *Content) CanTrackOp(t *model.Track, op string) bool {
	src, id := c.featureSource(t, op)
	return src != "" && id != ""
}

// CommentsSource returns the plugin source ID and track ID that serve
// comments for t.
func (c *Content) CommentsSource(t *model.Track) (source, id string) {
	return c.featureSource(t, plugin.OpComments)
}

// pickBestTrackStats chooses the winning platform's stats when the current
// platform has no playable source for a track:
//  1. Highest Comments count
//  2. Highest Likes count on tie
//  3. Earlier entry in default plugin order on tie
//  4. Zero TrackStats if every platform reports 0 likes and 0 comments
func pickBestTrackStats(candidates []model.TrackStats) model.TrackStats {
	var best model.TrackStats
	hasBest := false
	for _, st := range candidates {
		if st.Comments <= 0 && st.Likes <= 0 {
			continue
		}
		if !hasBest ||
			st.Comments > best.Comments ||
			(st.Comments == best.Comments && st.Likes > best.Likes) {
			best = st
			hasBest = true
		}
	}
	return best
}

// TrackStats loads optional social counts (likes/favorites and comments) for
// t, cached in memory. When the track's own platform has an audio source and
// reports non-zero counts, those are returned directly; otherwise all enabled
// platforms supporting trackStats are queried in parallel and ranked by
// Comments desc, then Likes desc, then default plugin order (returning zero
// when every platform is 0).
func (c *Content) TrackStats(t *model.Track) *Result[model.TrackStats] {
	if c == nil || t == nil {
		return nil
	}
	pbSrc, pbID := c.PlaybackSource(t)
	_, _, _, runtimeFallback := c.PeekRuntimeFallback(t)
	hasCurrentAudio := t.FromPlugin() && !t.Unavailable && t.Fallback == nil &&
		!runtimeFallback && c.SourceCan(t.Source, plugin.OpTrackStats)

	// Collect candidate sources in default plugin order.
	var candidates []*plugin.Source
	if c.Sources != nil {
		for _, s := range c.Sources() {
			if s == nil || !s.Can(plugin.OpTrackStats) {
				continue
			}
			if s.ID() == t.Source {
				continue
			}
			candidates = append(candidates, s)
		}
	} else if !hasCurrentAudio {
		// Fallback when Sources() is not wired (e.g. unit tests with only Plugin).
		if src, _ := c.featureSource(t, plugin.OpTrackStats); src != "" && src != t.Source {
			if s := c.Plugin(src); s != nil && s.Can(plugin.OpTrackStats) {
				candidates = append(candidates, s)
			}
		}
	}

	if !hasCurrentAudio && len(candidates) == 0 {
		return nil
	}

	cacheSrc, cacheID := t.Source, t.ID
	if cacheSrc == "" {
		cacheSrc = model.SourceLocal
	}
	keyPath := "stats/" + url.PathEscape(cacheID)
	if !hasCurrentAudio {
		keyPath = "stats-x/" + url.PathEscape(cacheID)
	}
	primary := c.CommentScope(cacheSrc, cacheID)
	prefixes := make([]string, len(candidates))
	for i, s := range candidates {
		prefixes[i] = c.commentPrefix(s.ID())
	}
	keyPath += "/" + matchDigest([]any{primary.Key, prefixes, pbSrc, pbID})
	trackCopy := *t
	return Load(c.Data, c.Post, c.key(cacheSrc, keyPath), PolicyQualities,
		func() (*model.TrackStats, error) {
			if hasCurrentAudio {
				if s := c.Plugin(trackCopy.Source); s != nil {
					if st, err := s.TrackStats(trackCopy.ID); err == nil && st != nil {
						st.CommentKey = primary.Key
						return st, nil
					}
				}
			}
			if len(candidates) == 0 {
				zero := model.TrackStats{}
				return &zero, nil
			}
			lang, _ := c.language.Load().(string)
			trackKey := trackCopy.Key()
			results := make([]model.TrackStats, len(candidates))
			var wg sync.WaitGroup
			for i, src := range candidates {
				wg.Add(1)
				go func(idx int, s *plugin.Source) {
					defer wg.Done()
					id := ""
					switch {
					case trackCopy.Fallback != nil && trackCopy.Fallback.Source == s.ID() && trackCopy.Fallback.ID != "":
						id = trackCopy.Fallback.ID
					case pbSrc == s.ID() && pbID != "":
						id = pbID
					default:
						if m, ok := c.PeekMatchMeta(s.ID(), &trackCopy); ok && m.TrackID != "" {
							id = m.TrackID
						} else if s.Can(plugin.OpSearch) && strings.TrimSpace(trackCopy.Title) != "" {
							if alt, ok, err := c.findAlternativeVerified(s, &trackCopy, trackKey, lang); err == nil && ok && alt.TrackID != "" {
								id = alt.TrackID
							}
						}
					}
					if id == "" {
						return
					}
					if st, err := s.TrackStats(id); err == nil && st != nil {
						st.CommentKey = prefixes[idx] + matchDigest(id)
						results[idx] = *st
					}
				}(i, src)
			}
			wg.Wait()
			best := pickBestTrackStats(results)
			return &best, nil
		})
}

// Chorus loads optional chorus/highlight time ranges for t, falling back to
// another enabled source plugin when the primary source does not provide any.
func (c *Content) Chorus(t *model.Track) *Result[[]model.ChorusSegment] {
	if c == nil || t == nil || !t.FromPlugin() {
		return nil
	}
	primarySrc, primaryID := c.featureSource(t, plugin.OpChorus)
	hasAny := primarySrc != ""
	if !hasAny && c.Sources != nil {
		for _, s := range c.Sources() {
			if s != nil && s.Can(plugin.OpChorus) && s.Can(plugin.OpSearch) {
				hasAny = true
				break
			}
		}
	}
	if !hasAny {
		return nil
	}
	cacheSrc := primarySrc
	cacheID := primaryID
	if cacheSrc == "" {
		cacheSrc, cacheID = t.Source, t.ID
	}
	trackCopy := *t
	return Load(c.Data, c.Post, c.key(cacheSrc, "chorus/"+url.PathEscape(cacheID)), PolicyLyrics,
		func() (*[]model.ChorusSegment, error) {
			if primarySrc != "" && primaryID != "" {
				if s := c.Plugin(primarySrc); s != nil {
					if segs, err := s.Chorus(primaryID); err == nil && len(segs) > 0 {
						return &segs, nil
					}
				}
			}
			// Cross-source fallback when the primary source returned no chorus points.
			if c.Sources != nil && strings.TrimSpace(trackCopy.Title) != "" {
				lang, _ := c.language.Load().(string)
				trackKey := trackCopy.Key()
				for _, s := range c.Sources() {
					if s == nil || s.ID() == primarySrc || !s.Can(plugin.OpChorus) || !s.Can(plugin.OpSearch) {
						continue
					}
					alt, ok, err := c.findAlternativeVerified(s, &trackCopy, trackKey, lang)
					if err != nil || !ok || alt.TrackID == "" {
						continue
					}
					if segs, err := s.Chorus(alt.TrackID); err == nil && len(segs) > 0 {
						return &segs, nil
					}
				}
			}
			empty := []model.ChorusSegment{}
			return &empty, nil
		})
}

// CommentTarget identifies a source plugin and matching track ID whose
// comment section can be viewed for the current track.
type CommentTarget struct {
	Ambiguous    bool
	Source       string
	SourceName   string
	TrackID      string
	MatchSummary string
	Approximate  bool
	Loading      bool
	Issue        MatchIssue
	Unsupported  bool
}

// CommentSourceSlots returns the initial ordered list of all enabled online
// source plugins for t's track comments (primary/known sources first, followed
// by other enabled sources marked Loading or Unsupported).
func (c *Content) CommentSourceSlots(t *model.Track) []CommentTarget {
	if t == nil || !t.FromPlugin() {
		return nil
	}
	var out []CommentTarget
	seen := map[string]bool{}
	addKnown := func(src, id string) {
		if src == "" || id == "" || seen[src] {
			return
		}
		seen[src] = true
		ct := CommentTarget{Source: src, SourceName: c.SourceName(src)}
		if c.SourceCan(src, plugin.OpComments) {
			ct.TrackID = id
			if src != t.Source {
				if m, ok := c.PlaybackMatch(src, id, t); ok {
					ct.Approximate = m.Approximate
					ct.Ambiguous = m.Evidence.Ambiguous
					ct.MatchSummary = m.Summary()
				}
			}
		} else {
			ct.Unsupported = true
		}
		out = append(out, ct)
	}
	primSrc, primID := c.CommentsSource(t)
	addKnown(primSrc, primID)
	addKnown(t.Source, t.ID)
	if pbSrc, pbID := c.PlaybackSource(t); pbSrc != "" && pbID != "" {
		addKnown(pbSrc, pbID)
	}
	if c.Sources != nil {
		var others []*plugin.Source
		for _, s := range c.Sources() {
			if s == nil || seen[s.ID()] {
				continue
			}
			seen[s.ID()] = true
			others = append(others, s)
		}
		slices.SortFunc(others, func(a, b *plugin.Source) int {
			return cmp.Compare(a.ID(), b.ID())
		})
		for _, s := range others {
			ct := CommentTarget{Source: s.ID(), SourceName: c.SourceName(s.ID())}
			if !s.Can(plugin.OpComments) {
				ct.Unsupported = true
			} else if s.Can(plugin.OpSearch) && strings.TrimSpace(t.Title) != "" {
				ct.Loading = true
			}
			out = append(out, ct)
		}
	}
	return out
}

// CommentSources resolves comment targets across ALL enabled online source
// plugins for t: known sources first, followed by every other enabled source
// (matched TrackID when found, empty TrackID when unmatched, or Unsupported
// when the plugin does not implement comments).
func (c *Content) CommentSources(t *model.Track, done func([]CommentTarget)) {
	if t == nil || !t.FromPlugin() {
		c.Post(func() { done(nil) })
		return
	}
	c.ResolveCommentSources(t, c.CommentSourceSlots(t), done)
}

// ResolveCommentSources resolves just the pending slots. Retrying a single source
// leaves successful lookups and the selected comment feed intact.
func (c *Content) ResolveCommentSources(t *model.Track, slots []CommentTarget, done func([]CommentTarget)) {
	out := slices.Clone(slots)
	var wg sync.WaitGroup
	for i, slot := range out {
		if !slot.Loading {
			continue
		}
		src := c.Plugin(slot.Source)
		out[i].Loading = false
		if src == nil {
			continue
		}
		wg.Go(func() {
			key := c.identityKey(src.ID(), t)
			m, ok := c.matchPreview(key)
			var err error
			if !ok {
				m, ok, err = c.matchTrackInSource(src, t, t.Key())
			}
			// Quality resolution may have completed while comments were
			// searching. Do not replace a verified ID with a stale preview.
			if ok && m.Approximate && key == c.identityKey(src.ID(), t) {
				if verified, found := c.cachedIdentity(key); found {
					m = verified
				}
			}
			if VerificationIncomplete(m.Evidence) {
				out[i].Issue = MatchIssue{Failed: true, Incomplete: true}
				return
			}
			out[i].Issue = MatchIssueFor(err)
			if ok && m.TrackID != "" {
				out[i].TrackID = m.TrackID
				out[i].MatchSummary = m.Summary()
				out[i].Approximate = m.Approximate
				out[i].Ambiguous = m.Evidence.Ambiguous
			}
		})
	}
	go func() {
		wg.Wait()
		c.Post(func() { done(out) })
	}()
}

// Comments finds a page of comments on a song, and gives it to done on the
// main thread. They are never kept: they change as people write.
func (c *Content) Comments(t *model.Track, sort string, offset int, done func(*model.CommentPage, error)) {
	src, id := c.CommentsSource(t)
	if src == "" {
		src, id = t.Source, t.ID
	}
	c.CommentsOf(src, id, sort, offset, "", done)
}

// CommentsOf loads a page of comments for an explicit plugin source and track
// ID, passing an optional opaque cursor for cursor-based pagination.
func (c *Content) CommentsOf(source, trackID, sort string, offset int, cursor string, done func(*model.CommentPage, error)) {
	go func() {
		var page *model.CommentPage
		s := c.Plugin(source)
		err := error(&model.SourceMissing{ID: source})
		if s != nil {
			page, err = s.Comments(trackID, sort, offset, cursor)
		}
		c.Post(func() { done(page, err) })
	}()
}

// CommentRepliesOf loads floor replies under a parent comment on an explicit
// plugin source and track ID.
func (c *Content) CommentRepliesOf(source, trackID, commentID, cursor string, offset int, ctx string, done func(*model.CommentPage, error)) {
	go func() {
		var page *model.CommentPage
		s := c.Plugin(source)
		err := error(&model.SourceMissing{ID: source})
		if s != nil {
			page, err = s.CommentReplies(trackID, commentID, cursor, offset, ctx)
		}
		c.Post(func() { done(page, err) })
	}()
}

// IntroEntry holds an album or artist description for one plugin source.
// Text is empty when the platform returned no description or no match.
type IntroEntry struct {
	Source       string
	SourceName   string
	Text         string
	MatchSummary string
	Approximate  bool
	Loading      bool
}

// IntroSources returns the ordered list of enabled online sources that can
// serve descriptions for ownSource (ownSource first, followed by other enabled
// sources supporting requiredOp and search, marked Loading: true).
func (c *Content) IntroSources(ownSource, requiredOp string) []IntroEntry {
	if ownSource == "" || ownSource == model.SourceLocal {
		return nil
	}
	out := []IntroEntry{{
		Source:     ownSource,
		SourceName: c.SourceName(ownSource),
	}}
	if c.Sources == nil {
		return out
	}
	var others []*plugin.Source
	for _, s := range c.Sources() {
		if s == nil || s.ID() == ownSource {
			continue
		}
		if s.Can(plugin.Op(requiredOp)) && s.Can(plugin.OpSearch) {
			others = append(others, s)
		}
	}
	slices.SortFunc(others, func(x, y *plugin.Source) int { return cmp.Compare(x.ID(), y.ID()) })
	for _, s := range others {
		out = append(out, IntroEntry{
			Source:     s.ID(),
			SourceName: c.SourceName(s.ID()),
			Loading:    true,
		})
	}
	return out
}

// AlbumDescriptions collects album descriptions across all enabled online
// sources: the album's own source first, followed by every other enabled
// searchable source (with empty Text when unavailable on that platform).
func (c *Content) AlbumDescriptions(a *model.Album, done func([]IntroEntry)) {
	if a == nil || a.Source == "" || a.Source == model.SourceLocal || a.ID == "" {
		c.Post(func() { done(nil) })
		return
	}
	ownEntry := IntroEntry{
		Source:     a.Source,
		SourceName: c.SourceName(a.Source),
		Text:       strings.TrimSpace(a.Description),
	}
	var others []*plugin.Source
	if c.Sources != nil {
		for _, s := range c.Sources() {
			if s == nil || s.ID() == a.Source {
				continue
			}
			if s.Can(plugin.OpAlbum) && s.Can(plugin.OpSearch) {
				others = append(others, s)
			}
		}
		slices.SortFunc(others, func(x, y *plugin.Source) int { return cmp.Compare(x.ID(), y.ID()) })
	}
	if len(others) == 0 {
		c.Post(func() { done([]IntroEntry{ownEntry}) })
		return
	}
	albumKey := a.Source + ":" + a.ID
	go func() {
		type found struct {
			idx   int
			entry IntroEntry
		}
		ch := make(chan found, len(others))
		for i, s := range others {
			idx, src := i, s
			go func() {
				empty := IntroEntry{
					Source:     src.ID(),
					SourceName: c.SourceName(src.ID()),
				}
				if strings.TrimSpace(a.Name) == "" {
					ch <- found{idx: idx, entry: empty}
					return
				}
				m, ok, _ := c.matchAlbumInSource(src, a, albumKey)
				if !ok || m.TrackID == "" {
					ch <- found{idx: idx, entry: empty}
					return
				}
				page, err := Get(c.Data, c.key(src.ID(), "album/"+url.PathEscape(m.TrackID)), PolicyAlbum,
					on(c, src.ID(), func(p *plugin.Source) (*model.AlbumPage, error) { return p.Album(m.TrackID) }))
				if err != nil || page == nil || page.Album == nil {
					ch <- found{idx: idx, entry: empty}
					return
				}
				text := strings.TrimSpace(page.Album.Description)
				if text == "" {
					ch <- found{idx: idx, entry: empty}
					return
				}
				ch <- found{
					idx: idx,
					entry: IntroEntry{
						Source:       src.ID(),
						SourceName:   c.SourceName(src.ID()),
						Text:         text,
						MatchSummary: m.Summary(),
						Approximate:  m.Approximate,
					},
				}
			}()
		}
		extras := make([]IntroEntry, len(others))
		for range len(others) {
			f := <-ch
			extras[f.idx] = f.entry
		}
		out := make([]IntroEntry, 0, 1+len(extras))
		out = append(out, ownEntry)
		out = append(out, extras...)
		c.Post(func() { done(out) })
	}()
}

// ArtistDescriptions collects artist biographies across all enabled online
// sources: the artist's own source first (falling back to another exact-name
// entry on the same source when the current artist ID is an empty stub),
// followed by every other enabled searchable source (with empty Text when
// unavailable on that platform).
func (c *Content) ArtistDescriptions(a *model.Artist, done func([]IntroEntry)) {
	if a == nil || a.Source == "" || a.Source == model.SourceLocal || strings.TrimSpace(a.Name) == "" {
		c.Post(func() { done(nil) })
		return
	}
	ownEntry := IntroEntry{
		Source:     a.Source,
		SourceName: c.SourceName(a.Source),
		Text:       strings.TrimSpace(a.Description),
	}
	type task struct {
		src       *plugin.Source
		excludeID string
		isOwn     bool
	}
	var tasks []task
	if ownEntry.Text == "" && c.Plugin != nil {
		if own := c.Plugin(a.Source); own != nil && own.Can(plugin.OpArtist) && own.Can(plugin.OpSearch) {
			tasks = append(tasks, task{src: own, excludeID: a.ID, isOwn: true})
		}
	}
	if c.Sources != nil {
		var others []*plugin.Source
		for _, s := range c.Sources() {
			if s == nil || s.ID() == a.Source {
				continue
			}
			if s.Can(plugin.OpArtist) && s.Can(plugin.OpSearch) {
				others = append(others, s)
			}
		}
		slices.SortFunc(others, func(x, y *plugin.Source) int { return cmp.Compare(x.ID(), y.ID()) })
		for _, s := range others {
			tasks = append(tasks, task{src: s})
		}
	}
	if len(tasks) == 0 {
		c.Post(func() { done([]IntroEntry{ownEntry}) })
		return
	}
	artistKey := a.Source + ":" + a.ID
	if a.ID == "" {
		artistKey = a.Source + ":" + a.Name
	}
	go func() {
		type found struct {
			idx   int
			entry IntroEntry
			ok    bool
		}
		ch := make(chan found, len(tasks))
		for i, tk := range tasks {
			idx, job := i, tk
			go func() {
				entry, ok := c.findArtistDescriptionInSource(job.src, a, artistKey, job.excludeID)
				if !ok {
					entry = IntroEntry{
						Source:     job.src.ID(),
						SourceName: c.SourceName(job.src.ID()),
					}
				}
				ch <- found{idx: idx, entry: entry, ok: ok}
			}()
		}
		results := make([]found, len(tasks))
		for range len(tasks) {
			f := <-ch
			results[f.idx] = f
		}
		out := make([]IntroEntry, 0, 1+len(tasks))
		out = append(out, ownEntry)
		for i, tk := range tasks {
			if tk.isOwn {
				if results[i].ok {
					out[0] = results[i].entry
				}
				continue
			}
			out = append(out, results[i].entry)
		}
		c.Post(func() { done(out) })
	}()
}

// AlbumCommentTarget identifies a source plugin and matching album ID whose
// album comment section can be viewed for the current album.
type AlbumCommentTarget struct {
	Source       string
	SourceName   string
	AlbumID      string
	MatchSummary string
	Approximate  bool
	Loading      bool
	Issue        MatchIssue
	Unsupported  bool
}

// CanShowAlbumComments reports whether at least one enabled online plugin can
// serve album comments for a (either its own source or another searchable one).
func (c *Content) CanShowAlbumComments(a *model.Album) bool {
	if a == nil || a.Source == "" || a.Source == model.SourceLocal || a.ID == "" {
		return false
	}
	if c.SourceCan(a.Source, plugin.OpAlbumComments) {
		return true
	}
	if c.Sources != nil && a.Name != "" {
		for _, s := range c.Sources() {
			if s != nil && s.Can(plugin.OpAlbumComments) && s.Can(plugin.OpSearch) {
				return true
			}
		}
	}
	return false
}

// AlbumCommentSourceSlots returns the initial ordered list of all enabled
// online source plugins for a's album comments (own source first, followed by
// other enabled sources marked Loading or Unsupported).
func (c *Content) AlbumCommentSourceSlots(a *model.Album) []AlbumCommentTarget {
	if a == nil || a.Source == "" || a.Source == model.SourceLocal || a.ID == "" {
		return nil
	}
	own := AlbumCommentTarget{
		Source:     a.Source,
		SourceName: c.SourceName(a.Source),
	}
	if c.SourceCan(a.Source, plugin.OpAlbumComments) {
		own.AlbumID = a.ID
	} else {
		own.Unsupported = true
	}
	out := []AlbumCommentTarget{own}
	if c.Sources != nil {
		var others []*plugin.Source
		for _, s := range c.Sources() {
			if s == nil || s.ID() == a.Source {
				continue
			}
			others = append(others, s)
		}
		slices.SortFunc(others, func(x, y *plugin.Source) int {
			return cmp.Compare(x.ID(), y.ID())
		})
		for _, s := range others {
			ct := AlbumCommentTarget{Source: s.ID(), SourceName: c.SourceName(s.ID())}
			if !s.Can(plugin.OpAlbumComments) {
				ct.Unsupported = true
			} else if s.Can(plugin.OpSearch) && strings.TrimSpace(a.Name) != "" {
				ct.Loading = true
			}
			out = append(out, ct)
		}
	}
	return out
}

// AlbumCommentSources resolves album comment targets across ALL enabled online
// source plugins for a: the album's own source first, followed by every other
// enabled source (matched AlbumID when found, empty AlbumID when unmatched, or
// Unsupported when the plugin does not implement albumComments).
func (c *Content) AlbumCommentSources(a *model.Album, done func([]AlbumCommentTarget)) {
	if a == nil || a.Source == "" || a.Source == model.SourceLocal || a.ID == "" {
		c.Post(func() { done(nil) })
		return
	}
	c.ResolveAlbumCommentSources(a, c.AlbumCommentSourceSlots(a), done)
}

// ResolveAlbumCommentSources resolves just the pending slots. Retrying a single source
// leaves successful lookups and the selected comment feed intact.
func (c *Content) ResolveAlbumCommentSources(a *model.Album, slots []AlbumCommentTarget, done func([]AlbumCommentTarget)) {
	out := slices.Clone(slots)
	var wg sync.WaitGroup
	for i, slot := range out {
		if !slot.Loading {
			continue
		}
		src := c.Plugin(slot.Source)
		out[i].Loading = false
		if src == nil {
			continue
		}
		wg.Go(func() {
			m, ok, err := c.matchAlbumInSource(src, a, a.Source+":"+a.ID)
			out[i].Issue = MatchIssueFor(err)
			if ok && m.TrackID != "" {
				out[i].AlbumID = m.TrackID
				out[i].MatchSummary = m.Summary()
				out[i].Approximate = m.Approximate
			}
		})
	}
	go func() {
		wg.Wait()
		c.Post(func() { done(out) })
	}()
}

// AlbumCommentsOf loads a page of comments for an album on an explicit plugin
// source, passing an optional opaque cursor for cursor-based pagination.
func (c *Content) AlbumCommentsOf(source, albumID, sort string, offset int, cursor string, done func(*model.CommentPage, error)) {
	go func() {
		var page *model.CommentPage
		s := c.Plugin(source)
		err := error(&model.SourceMissing{ID: source})
		if s != nil {
			page, err = s.AlbumComments(albumID, sort, offset, cursor)
		}
		c.Post(func() { done(page, err) })
	}()
}

// AlbumCommentRepliesOf loads floor replies under a parent album comment on
// an explicit plugin source.
func (c *Content) AlbumCommentRepliesOf(source, albumID, commentID, cursor string, offset int, ctx string, done func(*model.CommentPage, error)) {
	go func() {
		var page *model.CommentPage
		s := c.Plugin(source)
		err := error(&model.SourceMissing{ID: source})
		if s != nil {
			page, err = s.AlbumCommentReplies(albumID, commentID, cursor, offset, ctx)
		}
		c.Post(func() { done(page, err) })
	}()
}

// PostComment comments on a song, replying to replyTo when it isn't "", and
// gives done what the source made of it on the main thread: nil when the
// source doesn't tell.
func (c *Content) PostComment(t *model.Track, text, replyTo string, done func(*model.Comment, error)) {
	src, id := c.CommentsSource(t)
	if src == "" {
		src, id = t.Source, t.ID
	}
	c.PostCommentOf(src, id, text, replyTo, done)
}

// PostCommentOf posts a comment to an explicit plugin source and track ID.
func (c *Content) PostCommentOf(source, trackID, text, replyTo string, done func(*model.Comment, error)) {
	go func() {
		var made *model.Comment
		err := error(&model.SourceMissing{ID: source})
		if s := c.Plugin(source); s != nil {
			made, err = s.PostComment(trackID, text, replyTo)
		}
		c.Post(func() { done(made, err) })
	}()
}

// LikeComment likes a comment on a song, or stops, and tells done how it
// went on the main thread.
func (c *Content) LikeComment(t *model.Track, id string, on bool, done func(error)) {
	src, tid := c.CommentsSource(t)
	if src == "" {
		src, tid = t.Source, t.ID
	}
	c.LikeCommentOf(src, tid, id, on, done)
}

// LikeCommentOf likes or unlikes a comment on an explicit plugin source and
// track ID.
func (c *Content) LikeCommentOf(source, trackID, commentID string, on bool, done func(error)) {
	go func() {
		err := error(&model.SourceMissing{ID: source})
		if s := c.Plugin(source); s != nil {
			err = s.LikeComment(trackID, commentID, on)
		}
		c.Post(func() { done(err) })
	}()
}

// Lyrics are a song's lyrics, from its playback source (falling back to its
// original source when empty), off the main thread; nil without any.
func (c *Content) Lyrics(t *model.Track) *model.Lyrics {
	src, id := c.PlaybackSource(t)
	read := func(source, id string) *model.Lyrics {
		s := c.Plugin(source)
		if s == nil || !s.Can(plugin.OpLyrics) {
			return nil
		}
		v, err := Get(c.Data, c.lyricsKey(s, id), PolicyLyrics, func() (*model.Lyrics, error) { return s.Lyrics(id) })
		if err != nil {
			return nil
		}
		return v
	}
	if src != t.Source {
		if v := read(src, id); v != nil && (len(v.Lines) > 0 || v.LRC != "") {
			return v
		}
	}
	return read(t.Source, t.ID)
}

// Stream is a song's stream from its source.
func (c *Content) Stream(source, id, quality string) (*model.AudioStream, error) {
	s := c.Plugin(source)
	if s == nil {
		return nil, &model.SourceMissing{ID: source}
	}
	return s.Stream(id, quality)
}

// Like likes a song at its source, or stops, and tells done how it went on
// the main thread.
func (c *Content) Like(t *model.Track, on bool, done func(error)) {
	go func() {
		err := error(&model.SourceMissing{ID: t.Source})
		if s := c.Plugin(t.Source); s != nil {
			err = s.Like(t.ID, on)
		}
		c.Post(func() {
			if err == nil {
				c.liked(t, on)
			}
			done(err)
		})
	}()
}

// ExternalPlaylistSources returns the sorted IDs of other running source
// plugins (excluding excludeSource) whose playlists can accept external tracks.
func (c *Content) ExternalPlaylistSources(excludeSource string) []string {
	if c.Sources == nil {
		return nil
	}
	var out []string
	for _, s := range c.Sources() {
		if s == nil || s.ID() == excludeSource {
			continue
		}
		if s.Info().AcceptExternalTracks && s.Can(plugin.OpAddToPlaylist) && s.Can(plugin.OpPlaylists) {
			out = append(out, s.ID())
		}
	}
	slices.SortFunc(out, cmp.Compare)
	return out
}

// SearchSources returns the ordered list of running online source plugin IDs
// that support search, placing primary first when searchable. Returns nil for
// local mode.
func (c *Content) SearchSources(primary string) []string {
	if primary == "" || primary == model.SourceLocal {
		return nil
	}
	var out []string
	if c.SourceCan(primary, "search") {
		out = append(out, primary)
	}
	if c.Sources != nil {
		var others []string
		for _, s := range c.Sources() {
			if s == nil || s.ID() == primary {
				continue
			}
			if s.Can(plugin.OpSearch) {
				others = append(others, s.ID())
			}
		}
		slices.SortFunc(others, cmp.Compare)
		out = append(out, others...)
	}
	return out
}

// AddToPlaylist puts a song in a playlist of its source, and tells done how
// it went on the main thread.
func (c *Content) AddToPlaylist(t *model.Track, playlist string, done func(error)) {
	c.AddTrackToSourcePlaylist(t.Source, playlist, t, done)
}

// AddTrackToSourcePlaylist puts t into playlist on targetSource. When
// targetSource differs from t.Source, it passes t as an external track so the
// target plugin can store a cross-source playlist entry (and delegate playback
// back to t.Source).
func (c *Content) AddTrackToSourcePlaylist(targetSource, playlist string, t *model.Track, done func(error)) {
	c.AddTrackChecked(targetSource, playlist, t, func(_ *model.PlaylistDetail, err error) { done(err) })
}

// CreatePlaylist makes an empty playlist in source, and tells done on the main
// thread.
func (c *Content) CreatePlaylist(source, name string, done func(*model.Playlist, error)) {
	go func() {
		var pl *model.Playlist
		err := error(&model.SourceMissing{ID: source})
		if s := c.Plugin(source); s != nil {
			pl, err = s.CreatePlaylist(name)
		}
		c.Post(func() {
			if err == nil && c.OnPlaylistChange != nil {
				pid := ""
				if pl != nil {
					pid = pl.ID
				}
				c.OnPlaylistChange("create", source, pid, name, "created playlist", nil)
			}
			done(pl, err)
		})
	}()
}

// CreatePlaylistWith makes a playlist in t's source with t in it, and tells
// done how it went on the main thread.
func (c *Content) CreatePlaylistWith(t *model.Track, name string, done func(error)) {
	go func() {
		var pl *model.Playlist
		err := error(&model.SourceMissing{ID: t.Source})
		if s := c.Plugin(t.Source); s != nil {
			if pl, err = s.CreatePlaylist(name); err == nil && pl != nil && s.Can(plugin.OpAddToPlaylist) {
				_, err = c.writePlaylistTrack(t.Source, playlistTarget{c.Space(t.Source), pl.ID}, t, true)
			}
		}
		c.Post(func() {
			if err == nil && c.OnPlaylistChange != nil {
				pid := ""
				if pl != nil {
					pid = pl.ID
				}
				c.OnPlaylistChange("create", t.Source, pid, name, "created with "+t.Title, []*model.Track{t})
			}
			done(err)
		})
	}()
}

// Station finds the next songs of a source's station that can play, after the
// song seed, and gives them to done on the main thread. They are never kept:
// a station plays others each time.
func (c *Content) Station(source, id, seed string, done func([]*model.Track, error)) {
	go func() {
		var out []*model.Track
		err := error(&model.SourceMissing{ID: source})
		if s := c.Plugin(source); s != nil {
			var page *model.TrackPage
			if page, err = s.Station(id, seed); err == nil {
				for _, t := range page.Tracks {
					if !t.Unavailable {
						out = append(out, t)
					}
				}
			}
		}
		c.Post(func() { done(out, err) })
	}()
}

// MoreOfStation is Station for a queue that plays one.
func (c *Content) MoreOfStation(st model.Origin, seed string, done func([]*model.Track, error)) {
	c.Station(st.Source, st.ID, seed, done)
}

// Dislike tells t's source to play it less, in the station that played it or
// "", and tells done how it went on the main thread.
func (c *Content) Dislike(t *model.Track, station string, done func(error)) {
	go func() {
		err := error(&model.SourceMissing{ID: t.Source})
		if s := c.Plugin(t.Source); s != nil {
			err = s.Dislike(t.ID, station)
		}
		c.Post(func() { done(err) })
	}()
}

// IsLiked asks a source which songs the user likes there, and gives the
// answer to done on the main thread, nil when there is none.
func (c *Content) IsLiked(source string, ids []string, done func(map[string]bool)) {
	go func() {
		var out map[string]bool
		if s := c.Plugin(source); s != nil && s.Can(plugin.OpIsLiked) {
			if liked, err := s.IsLiked(ids); err == nil {
				out = liked
			}
		}
		c.Post(func() { done(out) })
	}()
}

// TrackMenu asks t's source what it adds to the menu of t, shown in
// playlist, and gives it to done on the main thread; a source that is slow
// to answer adds nothing.
func (c *Content) TrackMenu(t *model.Track, playlist string, done func(*model.TrackMenu)) {
	s := c.Plugin(t.Source)
	if s == nil || !s.Can(plugin.OpTrackMenu) {
		return
	}
	answer := make(chan *model.TrackMenu, 1)
	go func() {
		m, err := s.TrackMenu(t, playlist)
		if err != nil {
			m = nil
		}
		answer <- m
	}()
	go func() {
		select {
		case m := <-answer:
			if m != nil {
				c.Post(func() { done(m) })
			}
		case <-time.After(2 * time.Second):
		}
	}()
}

// MenuAction runs the item id t's source added to its menu, and tells done
// what it did on the main thread.
func (c *Content) MenuAction(t *model.Track, id, playlist string, done func(*model.MenuResult, error)) {
	go func() {
		var r *model.MenuResult
		err := error(&model.SourceMissing{ID: t.Source})
		if s := c.Plugin(t.Source); s != nil {
			r, err = s.MenuAction(id, t, playlist)
		}
		c.Post(func() { done(r, err) })
	}()
}

// SimilarNow finds the songs like t, and gives them to done on the main
// thread.
func (c *Content) SimilarNow(t *model.Track, done func([]*model.Track, error)) {
	go func() {
		v, err := Get(c.Data, c.key(t.Source, "similar/"+url.PathEscape(t.ID)), PolicySimilar,
			on(c, t.Source, func(s *plugin.Source) (*[]*model.Track, error) {
				out, err := s.Similar(t.ID)
				return &out, err
			}))
		var out []*model.Track
		if v != nil {
			out = *v
		}
		c.Post(func() { done(out, err) })
	}()
}

// SaveAlbum saves an album of a source in the user's library there, or takes
// it out, and tells done how it went on the main thread.
func (c *Content) SaveAlbum(source, id string, on bool, done func(error)) {
	c.change(source, "album/"+url.PathEscape(id), func(s *plugin.Source) error { return s.SaveAlbum(id, on) }, done)
}

// FollowArtist follows an artist of a source, or stops, and tells done how
// it went on the main thread.
func (c *Content) FollowArtist(source, id string, on bool, done func(error)) {
	key := c.key(source, "library")
	c.change(source, "artist/"+url.PathEscape(id), func(s *plugin.Source) error { return s.FollowArtist(id, on) }, func(err error) {
		if l := c.libraries[key]; err == nil && key == c.key(source, "library") && l != nil {
			c.Data.Invalidate(c.key(source, "library/followedArtists"))
			c.readLibrary(l)
		}
		done(err)
	})
}

// change does op in a source off the main thread; once it worked, the page
// of what changed is read again when next shown.
func (c *Content) change(source, page string, op func(*plugin.Source) error, done func(error)) {
	go func() {
		err := error(&model.SourceMissing{ID: source})
		if s := c.Plugin(source); s != nil {
			err = op(s)
		}
		if err == nil {
			c.Data.Invalidate(c.key(source, page))
		}
		c.Post(func() { done(err) })
	}()
}
