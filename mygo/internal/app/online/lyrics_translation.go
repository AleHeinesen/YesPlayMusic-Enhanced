package online

import (
	"context"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
	"golang.org/x/text/unicode/norm"
)

func hidesTranslation(s *plugin.Source) bool {
	if s == nil {
		return false
	}
	v := s.Setting("hideLyricTranslation")
	return v == "1" || v == "true"
}

func (c *Content) lyricsKey(s *plugin.Source, id string) string {
	return c.key(s.ID(), "lyrics/"+url.PathEscape(id)+"/"+matchDigest([]any{s.Info().Version, hidesTranslation(s)}))
}

// TranslateLyrics only runs for the current song, after its original is
// visible. A display suggestion or an incomplete search is never a donor.
func (c *Content) TranslateLyrics(ctx context.Context, t *model.Track, base *model.Lyrics) *model.Lyrics {
	if !t.FromPlugin() || t.ID == "" || c.Sources == nil || c.Plugin == nil || ctx.Err() != nil || !needsTranslation(base) {
		return base
	}
	playing, id := c.PlaybackSource(t)
	if hidesTranslation(c.Plugin(playing)) || hidesTranslation(c.Plugin(t.Source)) {
		return base
	}
	if playing != t.Source || id != t.ID {
		if c.TrackOverride != nil {
			if choice, ok := c.TrackOverride(t.Key()); ok && choice.Source == playing && choice.ID == id && choice.Approximate {
				return base
			}
		}
		m, ok := c.PeekMatchMeta(playing, t)
		if !ok || m.TrackID != id {
			return base
		}
	}
	type candidate struct {
		s  *plugin.Source
		id string
	}
	var known, unknown []candidate
	for _, s := range c.Sources() {
		if s == nil || s.ID() == playing || !s.Can(plugin.OpLyrics) || hidesTranslation(s) {
			continue
		}
		if s.ID() == t.Source {
			known = append([]candidate{{s, t.ID}}, known...)
		} else if m, ok := c.PeekMatchMeta(s.ID(), t); ok {
			known = append(known, candidate{s, m.TrackID})
		} else if s.Can(plugin.OpSearch) {
			unknown = append(unknown, candidate{s, ""})
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	best, count := base, 0
	var donor *plugin.Source
	for i, option := range append(known, unknown...) {
		if i >= 3 || ctx.Err() != nil {
			break
		}
		src := option.s
		otherID := option.id
		attempt, stop := context.WithTimeout(ctx, 2500*time.Millisecond)
		if otherID == "" {
			// Only a complete, unambiguous search populates the identity cache.
			_, err := c.matchTrackCandidatesContext(attempt, src, t)
			match, ok := c.PeekMatchMeta(src.ID(), t)
			if err != nil || !ok {
				stop()
				continue
			}
			otherID = match.TrackID
		}
		other := c.translationSource(attempt, src, otherID)
		stop()
		if other == nil || hidesTranslation(src) || c.Plugin(src.ID()) != src {
			continue
		}
		next := fillTranslations(base, other)
		if next == base {
			continue
		}
		n := 0
		for j, line := range next.Lines {
			if line.Translation != base.Lines[j].Translation {
				n++
			}
		}
		if n > count {
			best, count, donor = next, n, src
		}
		if !needsTranslation(best) {
			break
		}
	}
	if donor == nil || hidesTranslation(donor) || c.Plugin(donor.ID()) != donor {
		return base
	}
	if src, track := c.PlaybackSource(t); src != playing || track != id || hidesTranslation(c.Plugin(playing)) || hidesTranslation(c.Plugin(t.Source)) {
		return base
	}
	return best
}

func (c *Content) translationSource(ctx context.Context, s *plugin.Source, id string) *model.Lyrics {
	key := c.lyricsKey(s, id)
	if v, ok := peekMatch[model.Lyrics](c.Data, key, PolicyLyrics); ok {
		return v
	}
	gen := matchGeneration(c.Data)
	v, err := sharedProviderRequest(ctx, c, s.ID(), model.PlaylistRef(s.ID(), id).Source, key, func(ctx context.Context) (*model.Lyrics, error) {
		return s.LyricsContext(ctx, id)
	})
	if err != nil || ctx.Err() != nil || v == nil || len(v.Lines) == 0 || key != c.lyricsKey(s, id) {
		return nil
	}
	matchStore(c.Data, key, PolicyLyrics, v, gen)
	return v
}

// Ignore production credits, very short interjections and Chinese-only
// lines when deciding whether another catalog is worth querying.
func lyricText(text string) string {
	if len(text) > 8192 || strings.ContainsAny(text, ":：") {
		return ""
	}
	var key strings.Builder
	letters, foreign := 0, 0
	for _, r := range norm.NFKC.String(text) {
		if unicode.IsLetter(r) {
			letters++
			if !unicode.Is(unicode.Han, r) {
				foreign++
			}
		} else if !unicode.IsDigit(r) {
			continue
		}
		key.WriteRune(unicode.ToLower(r))
	}
	if letters < 3 || foreign == 0 || foreign*2 < letters && !kanaBody.MatchString(text) {
		return ""
	}
	return key.String()
}

func needsTranslation(l *model.Lyrics) bool {
	index := indexLyrics(l)
	anchors := 0
	for _, rows := range index.positions {
		if len(rows) == 1 {
			anchors++
		}
	}
	return index.missing && anchors >= 3
}

type lyricIndex struct {
	lines     []model.LyricLine
	keys      []string
	positions map[string][]int
	count     int
	missing   bool
}

func indexLyrics(l *model.Lyrics) lyricIndex {
	if l == nil || l.Untimed || len(l.Lines) < 3 || len(l.Lines) > model.MaxLyricsLines {
		return lyricIndex{}
	}
	index := lyricIndex{lines: l.Lines, keys: make([]string, len(l.Lines)), positions: map[string][]int{}}
	for i, line := range l.Lines {
		if i > 0 && line.Start < l.Lines[i-1].Start {
			return lyricIndex{}
		}
		if key := lyricText(line.Text); key != "" {
			index.keys[i] = key
			index.positions[key] = append(index.positions[key], i)
			index.count++
			index.missing = index.missing || strings.TrimSpace(line.Translation) == ""
		}
	}
	return index
}

// Require exactly one occurrence in the window, in both directions.
func (x lyricIndex) only(key string, at time.Duration) int {
	const slack = 350 * time.Millisecond
	rows := x.positions[key]
	i := sort.Search(len(rows), func(i int) bool { return x.lines[rows[i]].Start >= at-slack })
	if i == len(rows) || x.lines[rows[i]].Start > at+slack || i+1 < len(rows) && x.lines[rows[i+1]].Start <= at+slack {
		return -1
	}
	return rows[i]
}

// Estimate a single clock offset from unique original lines. Repeated
// phrases can then receive translations, but cannot vote for the offset.
func fillTranslations(base, other *model.Lyrics) *model.Lyrics {
	a, b := indexLyrics(base), indexLyrics(other)
	var offsets []time.Duration
	for key, rows := range a.positions {
		if to := b.positions[key]; len(rows) == 1 && len(to) == 1 {
			offsets = append(offsets, b.lines[to[0]].Start-a.lines[rows[0]].Start)
		}
	}
	if len(offsets) < 3 {
		return base
	}
	slices.Sort(offsets)
	delta := offsets[len(offsets)/2]
	if delta.Abs() > 2*time.Second {
		return base
	}
	var lines []model.LyricLine
	hits, anchors, last := 0, 0, -1
	for i, key := range a.keys {
		if key == "" {
			continue
		}
		j := b.only(key, a.lines[i].Start+delta)
		if j <= last || a.only(key, b.lines[j].Start-delta) != i {
			continue
		}
		last = j
		hits++
		if len(a.positions[key]) == 1 && len(b.positions[key]) == 1 {
			anchors++
		}
		value := strings.TrimSpace(b.lines[j].Translation)
		if value == "" || strings.TrimSpace(a.lines[i].Translation) != "" || value == a.lines[i].Text {
			continue
		}
		if lines == nil {
			lines = slices.Clone(a.lines)
		}
		lines[i].Translation = value
	}
	// A handful of shared lines cannot establish a whole song.
	if lines == nil || anchors < 3 || hits*5 < 3*max(a.count, b.count) {
		return base
	}
	out := *base
	out.Lines = lines
	return &out
}
