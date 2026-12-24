package online

import (
	"cmp"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

// AlternativeSource describes an equivalent track matched in another enabled
// source plugin together with its available audio quality tiers.
type AlternativeSource struct {
	Source     string
	SourceName string
	TrackID    string
	Options    []model.QualityOption
}

const maxAltDurationDiff = 3 * time.Second

// AlternativeQualities searches all other enabled source plugins (skipping any
// IDs in exclude) in parallel for a high-confidence match to t, loads each
// match's quality options, and delivers the matched sources on the main thread.
func (c *Content) AlternativeQualities(t *model.Track, exclude []string, done func([]AlternativeSource, error)) {
	if t == nil || !t.FromPlugin() || strings.TrimSpace(t.Title) == "" || c.Sources == nil {
		c.Post(func() { done(nil, nil) })
		return
	}
	skip := make(map[string]bool, len(exclude))
	for _, id := range exclude {
		if id != "" {
			skip[id] = true
		}
	}
	var candidates []*plugin.Source
	for _, s := range c.Sources() {
		if s == nil || skip[s.ID()] {
			continue
		}
		if s.Can(plugin.OpSearch) && s.Can(plugin.OpStream) {
			candidates = append(candidates, s)
		}
	}
	if len(candidates) == 0 {
		c.Post(func() { done(nil, nil) })
		return
	}
	slices.SortFunc(candidates, func(a, b *plugin.Source) int {
		return cmp.Compare(a.ID(), b.ID())
	})
	lang, _ := c.language.Load().(string)
	trackKey := t.Key()

	go func() {
		type slot struct {
			alt AlternativeSource
			ok  bool
			err error
		}
		slots := make([]slot, len(candidates))
		var wg sync.WaitGroup
		for i, s := range candidates {
			wg.Add(1)
			go func(idx int, src *plugin.Source) {
				defer wg.Done()
				alt, ok, err := c.findAlternative(src, t, trackKey, lang)
				slots[idx] = slot{alt: alt, ok: ok, err: err}
			}(i, s)
		}
		wg.Wait()

		var out []AlternativeSource
		var firstErr error
		for _, sl := range slots {
			if sl.ok {
				out = append(out, sl.alt)
			} else if sl.err != nil && firstErr == nil {
				firstErr = sl.err
			}
		}
		c.Post(func() { done(out, firstErr) })
	}()
}

func (c *Content) findAlternative(src *plugin.Source, t *model.Track, trackKey, lang string) (AlternativeSource, bool, error) {
	type matchBox struct {
		TrackID string
	}
	path := "alt/" + url.PathEscape(trackKey)
	box, err := Get(c.Data, c.key(src.ID(), path), PolicyQualities, func() (*matchBox, error) {
		best, err := searchBestMatch(src, t)
		if err != nil {
			return nil, err
		}
		if best == nil {
			return &matchBox{}, nil
		}
		return &matchBox{TrackID: best.ID}, nil
	})
	if err != nil || box == nil || box.TrackID == "" {
		return AlternativeSource{}, false, err
	}
	opts, _ := c.qualitiesSync(src.ID(), box.TrackID, lang)
	return AlternativeSource{
		Source:     src.ID(),
		SourceName: c.SourceName(src.ID()),
		TrackID:    box.TrackID,
		Options:    opts,
	}, true, nil
}

func searchBestMatch(src *plugin.Source, t *model.Track) (*model.Track, error) {
	title := strings.TrimSpace(t.Title)
	if title == "" {
		return nil, nil
	}
	var artistNames []string
	for _, a := range t.Artists {
		if n := strings.TrimSpace(a.Name); n != "" {
			artistNames = append(artistNames, n)
		}
	}
	queries := []string{title}
	if len(artistNames) > 0 {
		queries = []string{title + " " + strings.Join(artistNames, " "), title}
	}
	var lastErr error
	succeeded := false
	for _, q := range queries {
		res, err := src.Search(q, model.SearchTracks, 0)
		if err != nil {
			lastErr = err
			continue
		}
		succeeded = true
		if res != nil {
			if best := matchTrack(t, res.Tracks); best != nil {
				return best, nil
			}
		}
	}
	if !succeeded && lastErr != nil {
		return nil, lastErr
	}
	return nil, nil
}

// matchTrack finds the highest-confidence equivalent of target among candidates
// by requiring exact normalized title match, overlapping artist (when known),
// playable status, and duration within maxAltDurationDiff.
func matchTrack(target *model.Track, candidates []*model.Track) *model.Track {
	wantTitle := normMatchText(target.Title)
	if wantTitle == "" {
		return nil
	}
	wantArtists := normalizedArtists(target.Artists)

	var best *model.Track
	bestDiff := time.Duration(1<<63 - 1)
	for _, c := range candidates {
		if c == nil || c.ID == "" || c.Unavailable {
			continue
		}
		if normMatchText(c.Title) != wantTitle {
			continue
		}
		if len(wantArtists) > 0 {
			candArtists := normalizedArtists(c.Artists)
			if len(candArtists) == 0 || !artistsOverlap(wantArtists, candArtists) {
				continue
			}
		}
		var diff time.Duration
		if target.Duration > 0 && c.Duration > 0 {
			diff = target.Duration - c.Duration
			if diff < 0 {
				diff = -diff
			}
			if diff > maxAltDurationDiff {
				continue
			}
		}
		if best == nil || diff < bestDiff {
			best = c
			bestDiff = diff
		}
	}
	return best
}

func normalizedArtists(artists []model.ArtistRef) []string {
	var out []string
	for _, a := range artists {
		for _, part := range splitArtistText(a.Name) {
			if n := normMatchText(part); n != "" && !slices.Contains(out, n) {
				out = append(out, n)
			}
		}
	}
	return out
}

func splitArtistText(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		switch r {
		case '/', '、', ',', '，', '&', ';', '；':
			return true
		}
		return false
	})
}

func artistsOverlap(a, b []string) bool {
	for _, x := range a {
		if slices.Contains(b, x) {
			return true
		}
	}
	return false
}

// normMatchText normalizes track titles and artist names for cross-platform
// matching by folding case/fullwidth characters, dropping parenthesized
// suffixes, and stripping whitespace and punctuation.
func normMatchText(s string) string {
	s = stripBracketed(s)
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		// Fold ASCII fullwidth variants (！..～ -> !..~).
		if r >= 0xFF01 && r <= 0xFF5E {
			r -= 0xFEE0
		} else if r == 0x3000 {
			continue
		}
		r = unicode.ToLower(r)
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func stripBracketed(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	depth := 0
	for _, r := range s {
		switch r {
		case '(', '[', '（', '【':
			depth++
			continue
		case ')', ']', '）', '】':
			if depth > 0 {
				depth--
			}
			continue
		}
		if depth == 0 {
			b.WriteRune(r)
		}
	}
	return b.String()
}
