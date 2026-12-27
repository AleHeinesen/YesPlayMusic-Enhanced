package online

import (
	"cmp"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

var policyExternalMeta = Policy{
	Fresh:  30 * 24 * time.Hour,
	MaxAge: 90 * 24 * time.Hour,
}

type recoveredExternalMeta struct {
	Source  string            `json:"source"`
	TrackID string            `json:"trackId"`
	Title   string            `json:"title"`
	Artists []model.ArtistRef `json:"artists"`
	Album   model.AlbumRef    `json:"album"`
	Cover   string            `json:"cover"`
	Images  model.ImageSet    `json:"images,omitempty"`
}

// syntheticPlaceholderHash detects a force-added cross-source placeholder track
// whose local storage.json mapping is absent (e.g. added on macOS and later
// opened on Windows). Kugou cloud placeholders always encode
// "<32-hex-md5>|0|0|<seconds>" (album_id=0, mixsongid=0) where the hash is
// md5("<source>:<trackId>").
func syntheticPlaceholderHash(t *model.Track) (string, bool) {
	if t == nil || !t.FromPlugin() || t.Fallback != nil || strings.TrimSpace(t.Title) == "" {
		return "", false
	}
	parts := strings.Split(t.ID, "|")
	if len(parts) < 3 || parts[1] != "0" || parts[2] != "0" {
		return "", false
	}
	hash := strings.ToLower(strings.TrimSpace(parts[0]))
	if len(hash) != 32 {
		return "", false
	}
	for i := 0; i < len(hash); i++ {
		c := hash[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return "", false
		}
	}
	return hash, true
}

func externalMetaHash(source, trackID string) string {
	sum := md5.Sum([]byte(source + ":" + trackID))
	return hex.EncodeToString(sum[:])
}

func applyRecoveredExternalMeta(t *model.Track, m *recoveredExternalMeta) {
	if t == nil || m == nil || m.Source == "" || m.TrackID == "" {
		return
	}
	t.Unavailable = false
	t.Fallback = &model.TrackRef{Source: m.Source, ID: m.TrackID}
	if strings.TrimSpace(m.Title) != "" {
		t.Title = m.Title
	}
	if len(m.Artists) > 0 {
		t.Artists = slices.Clone(m.Artists)
	}
	if m.Album.ID != "" || m.Album.Name != "" {
		t.Album = m.Album
	}
	if strings.TrimSpace(m.Cover) != "" {
		t.Cover = m.Cover
		t.Images = m.Images
	}
}

func (c *Content) externalMetaCacheKey(source, hash string) string {
	return "extmeta/" + source + "/" + hash
}

func (c *Content) peekRecoveredExternalMeta(source, hash string) (*recoveredExternalMeta, bool) {
	if c == nil || c.Data == nil || source == "" || hash == "" {
		return nil, false
	}
	raw, _, ok := c.Data.Peek(c.externalMetaCacheKey(source, hash), policyExternalMeta)
	if !ok {
		return nil, false
	}
	var m recoveredExternalMeta
	if json.Unmarshal(raw, &m) != nil || m.Source == "" || m.TrackID == "" {
		return nil, false
	}
	return &m, true
}

func (c *Content) recoverPlaceholderFromCache(t *model.Track) *model.Track {
	hash, ok := syntheticPlaceholderHash(t)
	if !ok {
		return t
	}
	m, hit := c.peekRecoveredExternalMeta(t.Source, hash)
	if !hit {
		return t
	}
	cp := *t
	applyRecoveredExternalMeta(&cp, m)
	return &cp
}

func (c *Content) recoverCrossDevicePlaceholders(tracks []*model.Track) {
	if c == nil || len(tracks) == 0 {
		return
	}
	type item struct {
		track *model.Track
		hash  string
	}
	var missing []item
	byHash := map[string][]*model.Track{}
	for _, t := range tracks {
		hash, ok := syntheticPlaceholderHash(t)
		if !ok {
			continue
		}
		if m, hit := c.peekRecoveredExternalMeta(t.Source, hash); hit {
			applyRecoveredExternalMeta(t, m)
			continue
		}
		key := t.Source + "\x00" + hash
		if _, seen := byHash[key]; !seen {
			missing = append(missing, item{track: t, hash: hash})
		}
		byHash[key] = append(byHash[key], t)
	}
	if len(missing) == 0 || c.Sources == nil {
		return
	}
	const maxRecover = 16
	if len(missing) > maxRecover {
		missing = missing[:maxRecover]
	}

	var wg sync.WaitGroup
	for _, it := range missing {
		wg.Add(1)
		go func(target *model.Track, hash string) {
			defer wg.Done()
			m := c.resolveCrossDevicePlaceholder(target, hash)
			if m == nil {
				return
			}
			if c.Data != nil {
				c.Data.Put(c.externalMetaCacheKey(target.Source, hash), policyExternalMeta, m)
			}
			key := target.Source + "\x00" + hash
			for _, tr := range byHash[key] {
				applyRecoveredExternalMeta(tr, m)
			}
		}(it.track, it.hash)
	}
	wg.Wait()
}

func (c *Content) resolveCrossDevicePlaceholder(t *model.Track, hash string) *recoveredExternalMeta {
	if c == nil || c.Sources == nil || t == nil {
		return nil
	}
	var others []*plugin.Source
	for _, s := range c.Sources() {
		if s == nil || s.ID() == t.Source || !s.Can(plugin.OpSearch) {
			continue
		}
		others = append(others, s)
	}
	if len(others) == 0 {
		return nil
	}
	slices.SortFunc(others, func(a, b *plugin.Source) int {
		return cmp.Compare(a.ID(), b.ID())
	})

	type result struct {
		exact     bool
		score     int
		source    string
		candidate *model.Track
	}
	ch := make(chan result, len(others))
	query := strings.TrimSpace(t.Title + " " + t.ArtistNames())
	if query == "" {
		query = strings.TrimSpace(t.Title)
	}

	for _, s := range others {
		src := s
		go func() {
			// Priority 1: cryptographic MD5 match against direct search results.
			if res, err := src.Search(query, "tracks", 0); err == nil && res != nil {
				for _, cand := range res.Tracks {
					if cand != nil && externalMetaHash(src.ID(), cand.ID) == hash {
						ch <- result{exact: true, score: 1 << 30, source: src.ID(), candidate: cand}
						return
					}
				}
			}
			// Priority 1b + Priority 2: universal fingerprint recall (also checks MD5).
			ranked, err := c.searchTrackMatches(src, t, 8)
			if err != nil || len(ranked) == 0 {
				ch <- result{}
				return
			}
			for _, r := range ranked {
				if r.track != nil && externalMetaHash(src.ID(), r.track.ID) == hash {
					ch <- result{exact: true, score: 1 << 30, source: src.ID(), candidate: r.track}
					return
				}
			}
			// High-confidence non-approximate fingerprint match when the original
			// source plugin is not installed on this device.
			best := ranked[0]
			if best.track != nil && best.score.tier >= 2 {
				sc := best.score.tier*1000 + int(best.score.artistRatio*100) + int(best.score.titleSim*100)
				ch <- result{exact: false, score: sc, source: src.ID(), candidate: best.track}
				return
			}
			ch <- result{}
		}()
	}

	var winner result
	for range len(others) {
		r := <-ch
		if r.candidate == nil {
			continue
		}
		if r.exact && !winner.exact {
			winner = r
			continue
		}
		if r.exact == winner.exact && r.score > winner.score {
			winner = r
		}
	}
	if winner.candidate == nil {
		return nil
	}
	cand := winner.candidate
	return &recoveredExternalMeta{
		Source:  winner.source,
		TrackID: cand.ID,
		Title:   cand.Title,
		Artists: slices.Clone(cand.Artists),
		Album:   cand.Album,
		Cover:   cand.Cover,
		Images:  cand.Images,
	}
}
