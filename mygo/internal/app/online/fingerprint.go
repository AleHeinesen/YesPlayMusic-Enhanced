package online

import (
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
)

// trackFingerprint is a platform-agnostic, normalized identity snapshot of a
// track used for cross-platform entity resolution.
//
// Design rationale:
//   - Domestic streaming platforms (Kugou, NetEase, QQ) do not expose universal
//     ISRC codes, and their track titles vary wildly across platforms (appended
//     or prepended subtitles in any language, swapped bilingual order, arbitrary
//     or absent delimiters, or fully translated titles).
//   - Computing a normalized fingerprint once per target track ensures that
//     every recall path (Stage 1 direct search, Stage 2 album tracklist lookup,
//     Stage 3 script-block / edge-phrase fallback) goes through the exact same
//     hard rejection gates and multi-field scoring rules.
type trackFingerprint struct {
	cleanTitle  string          // title with leading "<Artist> - " removed
	titleTokens []string        // normalized substantive tokens (NFKC + fold + canonical tags)
	titleCore   []string        // substantive tokens after stripping parenthesized/bracketed parts
	titleNums   []string        // sorted standalone numeric tokens (e.g. "01", "2")
	qualifiers  map[string]bool // strict version tags: inst, cover, live, remix, piano, lang_*, ...
	artists     []model.ArtistRef
	albumName   string
	duration    time.Duration
	trackNo     int // 1-based track number within album when known, 0 otherwise
}

// buildTrackFingerprint extracts the normalized identity fingerprint of t.
func buildTrackFingerprint(t *model.Track) trackFingerprint {
	if t == nil {
		return trackFingerprint{}
	}
	clean := stripArtistPrefix(t.Title, t.Artists)
	full := substantiveTokens(clean)
	core := substantiveTokens(stripBracketed(clean))
	return trackFingerprint{
		cleanTitle:  clean,
		titleTokens: full,
		titleCore:   core,
		titleNums:   numericTokens(full),
		qualifiers:  extractQualifiers(full),
		artists:     t.Artists,
		albumName:   strings.TrimSpace(t.Album.Name),
		duration:    t.Duration,
		trackNo:     t.Number,
	}
}

// tokensEquivalent reports whether two normalized substantive tokens refer to
// the same word, including Japanese kana <-> romaji equivalents.
func tokensEquivalent(a, b string) bool {
	return a == b || kanaMatchesRomaji(a, b)
}

func tokenOverlapWeight(a, b string) int {
	if a == b {
		return len([]rune(a))
	}
	return (len([]rune(a)) + len([]rune(b))) / 2
}

// longestCommonTokenBlock computes the longest contiguous shared token span
// between two normalized token lists (plagiarism-style core-block overlap).
//
// This handles cross-platform titles where BOTH sides add different prefixes
// or suffixes without either side being a strict subset of the other — for
// example:
//   - "Tea Funk ~上海紅茶館~" vs "Tea Funk (Jazz Edit)" -> shared block "tea funk" (7 runes)
//   - "Tea Funk XXX" vs "YYY Tea Funk" -> shared block "tea funk" (7 runes)
//   - "Tea Funk happy afternoon" vs "Tea Funk" -> shared block "tea funk" (7 runes)
//
// Returns (blockTokens, blockRunes, minSideRunes).
func longestCommonTokenBlock(a, b []string) (blockTokens, blockRunes, minSideRunes int) {
	if len(a) == 0 || len(b) == 0 {
		return 0, 0, 0
	}
	weightA, weightB := 0, 0
	for _, tok := range a {
		weightA += len([]rune(tok))
	}
	for _, tok := range b {
		weightB += len([]rune(tok))
	}
	minSideRunes = min(weightA, weightB)

	// DP over token positions; titles rarely exceed ~15 tokens so this is tiny.
	prevTok := make([]int, len(b)+1)
	prevRunes := make([]int, len(b)+1)
	curTok := make([]int, len(b)+1)
	curRunes := make([]int, len(b)+1)

	for i := 0; i < len(a); i++ {
		for j := 0; j < len(b); j++ {
			if tokensEquivalent(a[i], b[j]) {
				tLen := prevTok[j] + 1
				rLen := prevRunes[j] + tokenOverlapWeight(a[i], b[j])
				curTok[j+1] = tLen
				curRunes[j+1] = rLen
				if rLen > blockRunes || (rLen == blockRunes && tLen > blockTokens) {
					blockRunes = rLen
					blockTokens = tLen
				}
			} else {
				curTok[j+1] = 0
				curRunes[j+1] = 0
			}
		}
		prevTok, curTok = curTok, prevTok
		prevRunes, curRunes = curRunes, prevRunes
		clear(curTok)
		clear(curRunes)
	}
	return blockTokens, blockRunes, minSideRunes
}

// titleNumbersConflict reports whether both tracks carry standalone numeric
// identifiers (e.g. "01" vs "08", "Part 1" vs "Part 2") that disagree.
// When only one side has a number (e.g. "Vol 2" subtitle vs bare title), it
// does not reject so other signals can decide.
func titleNumbersConflict(a, b []string) bool {
	return len(a) > 0 && len(b) > 0 && !slices.Equal(a, b)
}

// compareFingerprints evaluates candidate c against target fingerprint tf using
// hard rejection gates followed by multi-field similarity scoring across
// Title + Multi-Artist + Album + Duration.
//
// When verifiedAlbumSim > 0, c came directly from an already-verified matching
// album's tracklist (Stage 2), so albumHit is guaranteed true with at least
// verifiedAlbumSim even if the track object omits its own album name.
//
// Hard rejection gates (NEVER bypassed by any recall path):
//  1. Version qualifiers MUST match strictly (original {} never matches
//     {inst}/{cover}/{live}/{remix}/{piano}/{lang_*}; conversely two different
//     spellings of the same qualifier such as "Off Vocal" and "伴奏" both map
//     to {inst} and ARE allowed to match).
//  2. Standalone numeric identifiers in titles must not conflict ("01" != "08").
//  3. Duration must stay within the evidence-adaptive tolerance:
//     - Strict title match: max(8s, 3%) when artist+album both hit;
//     max(4s, 3%) when either hits; 2s when neither hits (Tier 1).
//     - Relaxed subset / plagiarism-block title match: ONLY allowed when backed
//     by strong corroborating signals (artist+album + diff<=3s, OR album-only
//     for Kanji-vs-Romaji artists + diff<=3s, OR artist-only + diff<=2s).
func compareFingerprints(tf trackFingerprint, c *model.Track, verifiedAlbumSim float64) (matchScore, bool) {
	if c == nil || c.ID == "" || len(tf.titleTokens) == 0 {
		return matchScore{}, false
	}
	cf := buildTrackFingerprint(c)
	if len(cf.titleTokens) == 0 {
		return matchScore{}, false
	}

	// Gate 1: strict version qualifier isolation (Original vs Inst / Cover / Live / Remix / ...).
	if !qualifiersCompatible(tf.qualifiers, cf.qualifiers) {
		return matchScore{}, false
	}
	// Gate 2: reject conflicting standalone sequence numbers (e.g. "OST 01" vs "OST 08").
	if titleNumbersConflict(tf.titleNums, cf.titleNums) {
		return matchScore{}, false
	}

	// Multi-artist set overlap (order-independent, kana <-> romaji, reversed name order).
	artistHit := len(tf.artists) == 0
	artistRatio := 0.0
	if !artistHit {
		artistHit, artistRatio = matchArtistSets(tf.artists, cf.artists)
	}

	// Album similarity (either from Stage-2 verified album context or candidate's album field).
	albumHit := verifiedAlbumSim > 0
	albumSim := verifiedAlbumSim
	if tf.albumName != "" && cf.albumName != "" {
		if ok, sim, _ := matchAlbumNameSimilarity(tf.albumName, cf.albumName); ok {
			albumHit = true
			albumSim = max(albumSim, sim)
		}
	}

	// Duration difference calculation (used both as a hard gate and as tie-breaker).
	var diff time.Duration
	bothDur := tf.duration > 0 && cf.duration > 0
	if bothDur {
		diff = tf.duration - cf.duration
		if diff < 0 {
			diff = -diff
		}
	}

	// Title scoring:
	//   Path A (strict): existing high-precision token-set / bracket-core similarity.
	//   Path B (relaxed): plagiarism-style shared contiguous block or complete
	//     subset containment, strictly gated by strong artist/album + tight duration
	//     so arbitrary subtitles ("Tea Funk ~上海紅茶館~", "Tea Funk happy afternoon",
	//     "YYY Tea Funk" vs "Tea Funk XXX") match without risking false positives.
	titleOK, titleSim, titleRunes := scoreTitlePair(tf, cf)
	relaxedTitle := false
	if !titleOK {
		titleOK, titleSim, titleRunes = scoreRelaxedTitleOverlap(tf, cf, artistHit, albumHit, bothDur, diff)
		relaxedTitle = titleOK
	}
	if !titleOK {
		return matchScore{}, false
	}

	// Gate 3: duration alignment.
	if bothDur {
		if !relaxedTitle && diff > allowedDurationDiff(tf.duration, artistHit, albumHit) {
			return matchScore{}, false
		}
	}

	// Assign confidence tier (preserving existing Tier 3/2/1 semantics):
	//   Tier 3: artist matched (combined with albumHit=true gives top priority).
	//   Tier 2: album matched (covers Kanji-vs-Romaji artist spelling differences).
	//   Tier 1: title-only strict match with tight <=2s duration (never via relaxed title).
	tier := 0
	switch {
	case artistHit:
		tier = 3
	case albumHit:
		tier = 2
	case !relaxedTitle && bothDur && diff <= 2*time.Second && titleRunes >= 4:
		tier = 1
	default:
		return matchScore{}, false
	}

	// Small bonus within the same tier when album track numbers explicitly agree.
	if albumHit && tf.trackNo > 0 && cf.trackNo > 0 && tf.trackNo == cf.trackNo {
		albumSim = min(1.0, albumSim+0.05)
	}

	return matchScore{
		tier:        tier,
		albumHit:    albumHit,
		playable:    !c.Unavailable,
		artistRatio: artistRatio,
		albumSim:    albumSim,
		titleSim:    titleSim,
		diff:        diff,
	}, true
}

// scoreTitlePair runs the standard strict title similarity check using
// pre-tokenized fingerprints (qualifiers have already been verified).
func scoreTitlePair(tf, cf trackFingerprint) (bool, float64, int) {
	dice, containment, overlap := tokenSetSimilarity(tf.titleTokens, cf.titleTokens)
	if dice >= 0.85 {
		return true, dice, overlap
	}
	if len(tf.titleCore) > 0 && len(cf.titleCore) > 0 {
		coreDice, _, coreOverlap := tokenSetSimilarity(tf.titleCore, cf.titleCore)
		if coreDice >= 0.90 {
			return true, max(dice, coreDice*0.95), coreOverlap
		}
	}
	if containment >= 1.0 && dice >= 0.72 && overlap >= 4 {
		return true, dice, overlap
	}
	return false, 0, 0
}

// scoreRelaxedTitleOverlap implements plagiarism-style shared core-block and
// unconstrained-length subset matching for cross-platform titles with arbitrary
// prefixes, suffixes, bilingual additions, or missing/different delimiters.
//
// Because relaxed matching accepts lower overall Dice ratios (e.g. a 7-rune
// core title inside a 25-rune subtitled title), it is strictly gated on strong
// corroborating metadata:
//   - Requires both sides to report duration (so two different songs with a
//     shared word never collide blindly when duration is missing).
//   - Artist + Album + tight duration (<= 3s): accepts either complete subset
//     containment (>= 4 overlapping runes) OR a contiguous shared core block
//     (>= 4 runes and covering >= 45% of the shorter title, e.g. "Tea Funk XXX"
//     vs "YYY Tea Funk").
//   - Album only (handles Kanji vs Romaji artist names) + tight duration (<= 3s):
//     same rule with >= 5 block runes for non-subset bilateral overlaps.
//   - Artist only (singles / differing album names) + ultra-tight duration (<= 2s):
//     accepts complete subset containment (>= 4 runes, e.g. "Tea Funk happy
//     afternoon" vs "Tea Funk") OR a substantial contiguous block (>= 6 runes
//     and >= 50% of the shorter title).
func scoreRelaxedTitleOverlap(tf, cf trackFingerprint, artistHit, albumHit, bothDur bool, diff time.Duration) (bool, float64, int) {
	if (!artistHit && !albumHit) || !bothDur {
		return false, 0, 0
	}
	maxDiff := 3 * time.Second
	if !albumHit {
		maxDiff = 2 * time.Second
	}
	if diff > maxDiff {
		return false, 0, 0
	}

	dice, containment, overlap := tokenSetSimilarity(tf.titleTokens, cf.titleTokens)
	if containment >= 1.0 && overlap >= 4 {
		// One side's substantive tokens are completely contained in the other
		// (regardless of prefix/suffix order, length, or delimiters).
		score := max(dice, 0.78)
		return true, score, overlap
	}

	// Bilateral different prefixes/suffixes (e.g. "Tea Funk XXX" vs "YYY Tea Funk"):
	// require a contiguous shared key block (plagiarism-style overlap).
	_, blockRunes, minSideRunes := longestCommonTokenBlock(tf.titleTokens, cf.titleTokens)
	if blockRunes == 0 || minSideRunes == 0 {
		return false, 0, 0
	}
	blockRatio := float64(blockRunes) / float64(minSideRunes)
	switch {
	case artistHit && albumHit:
		if blockRunes >= 4 && blockRatio >= 0.45 {
			return true, max(dice, min(0.84, 0.55+0.30*blockRatio)), blockRunes
		}
	case albumHit:
		if blockRunes >= 5 && blockRatio >= 0.45 {
			return true, max(dice, min(0.82, 0.50+0.30*blockRatio)), blockRunes
		}
	case artistHit:
		if blockRunes >= 6 && blockRatio >= 0.50 {
			return true, max(dice, min(0.80, 0.50+0.28*blockRatio)), blockRunes
		}
	}
	return false, 0, 0
}

// matchFromAlbumTracks matches target fingerprint tf against the full tracklist
// of an already-verified matching album on the target platform (Stage 2 recall).
//
// Pass 1: score every album track with compareFingerprints (with verifiedAlbumSim).
// Pass 2 (pure-translation fallback): if no track shares title tokens (e.g.
// completely translated Chinese title vs English original on the exact same
// album), accept ONLY when:
//   - tf.duration > 0,
//   - exactly ONE qualifier-compatible, number-compatible track in the entire
//     album falls within +/-5s of tf.duration (no ambiguity),
//   - that unique track's duration is within <=2s of tf.duration, and
//   - if both sides report track numbers, they agree.
func matchFromAlbumTracks(tf trackFingerprint, albumTracks []*model.Track, albumSim float64, limit int) []rankedCandidate {
	if len(albumTracks) == 0 {
		return nil
	}
	if albumSim <= 0 {
		albumSim = 0.90
	}
	byID := map[string]rankedCandidate{}
	for _, c := range albumTracks {
		if sc, ok := compareFingerprints(tf, c, albumSim); ok {
			if prev, exists := byID[c.ID]; !exists || sc.betterThan(prev.score) {
				byID[c.ID] = rankedCandidate{track: c, score: sc}
			}
		}
	}
	if len(byID) > 0 {
		return sortAndCapCandidates(byID, limit)
	}

	// Pass 2: pure-translation unique-duration fallback within a verified album.
	if tf.duration <= 0 {
		return nil
	}
	var closeHits []*model.Track
	var bestTrack *model.Track
	bestDiff := 10 * time.Second
	for _, c := range albumTracks {
		if c == nil || c.ID == "" || c.Duration <= 0 {
			continue
		}
		cf := buildTrackFingerprint(c)
		// Strict version qualifier and numeric gates STILL apply so an Original
		// never falls back to an Instrumental or Cover of identical duration.
		if !qualifiersCompatible(tf.qualifiers, cf.qualifiers) {
			continue
		}
		if titleNumbersConflict(tf.titleNums, cf.titleNums) {
			continue
		}
		diff := tf.duration - c.Duration
		if diff < 0 {
			diff = -diff
		}
		if diff <= 5*time.Second {
			closeHits = append(closeHits, c)
			if diff < bestDiff {
				bestDiff = diff
				bestTrack = c
			}
		}
	}
	// Accept only when the duration uniquely identifies a single track in the album.
	if len(closeHits) != 1 || bestTrack == nil || bestDiff > 2*time.Second {
		return nil
	}
	if tf.trackNo > 0 && bestTrack.Number > 0 && tf.trackNo != bestTrack.Number {
		return nil
	}
	artistHit := len(tf.artists) == 0
	artistRatio := 0.0
	if !artistHit {
		artistHit, artistRatio = matchArtistSets(tf.artists, bestTrack.Artists)
	}
	tier := 2
	if artistHit {
		tier = 3
	}
	return []rankedCandidate{{
		track: bestTrack,
		score: matchScore{
			tier:        tier,
			albumHit:    true,
			playable:    !bestTrack.Unavailable,
			artistRatio: artistRatio,
			albumSim:    albumSim,
			titleSim:    0.40, // lower than any title-matched candidate
			diff:        bestDiff,
		},
	}}
}

// extractFallbackPhrases derives format-agnostic core search phrases from a
// track title for Stage 3 fallback recall (only called when Stage 1 direct
// search and Stage 2 album lookup both missed).
//
// It deliberately avoids hardcoding any platform-specific subtitle delimiter
// (such as "~", "-", or "/"). Instead it extracts:
//  1. Bracket-stripped core text (if shorter than cleanTitle).
//  2. Contiguous script runs (Latin vs CJK), which naturally isolate each half
//     of mixed-script titles in either order ("Tea Funk ~上海紅茶館~",
//     "Tea Funk 悠闲的下午", "悠闲的下午 Tea Funk") regardless of separators.
//  3. First-2-word and last-2-word edge phrases for multi-word same-script
//     titles with >= 3 words (e.g. "Tea Funk happy afternoon" -> "Tea Funk"
//     and "happy afternoon"; "happy afternoon Tea Funk" -> "happy afternoon"
//     and "Tea Funk").
//
// Returned phrases are deduplicated, exclude cleanTitle itself, and are capped
// to keep fallback search latency bounded.
func extractFallbackPhrases(cleanTitle string) []string {
	cleanTitle = strings.Join(strings.Fields(strings.TrimSpace(cleanTitle)), " ")
	if cleanTitle == "" {
		return nil
	}
	var out []string
	seen := map[string]bool{strings.ToLower(cleanTitle): true}
	add := func(p string) {
		p = strings.Join(strings.Fields(strings.TrimSpace(p)), " ")
		if p == "" {
			return
		}
		// Require a meaningful phrase (>= 3 alphanumeric/CJK runes) so generic
		// 1-2 character fragments don't pollute search queries.
		substantiveRunes := 0
		for _, r := range p {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				substantiveRunes++
			}
		}
		if substantiveRunes < 3 {
			return
		}
		key := strings.ToLower(p)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, p)
	}

	// 1. Bracket-stripped core.
	if core := stripBracketed(cleanTitle); core != cleanTitle {
		add(core)
	}

	// 2. Contiguous script blocks (Latin/digit runs vs CJK runs).
	// Spaces inside a Latin phrase ("Tea Funk") are preserved while non-letter
	// punctuation (~, -, /, |, brackets) ends the current phrase cleanly.
	type scriptKind int
	const (
		skNone scriptKind = iota
		skLatin
		skCJK
	)
	classify := func(r rune) scriptKind {
		switch {
		case unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) || r == 'ー':
			return skCJK
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			return skLatin
		default:
			return skNone
		}
	}
	var cur strings.Builder
	curKind := skNone
	flush := func() {
		if cur.Len() > 0 {
			add(cur.String())
			cur.Reset()
		}
		curKind = skNone
	}
	for _, r := range cleanTitle {
		if unicode.IsSpace(r) {
			if curKind == skLatin {
				cur.WriteRune(' ')
			} else if curKind == skCJK {
				// Space inside CJK often separates distinct titles/subtitles.
				flush()
			}
			continue
		}
		if (r == '\'' || r == '’' || r == '.') && curKind == skLatin {
			cur.WriteRune(r)
			continue
		}
		k := classify(r)
		if k == skNone {
			flush()
			continue
		}
		if curKind != skNone && k != curKind {
			flush()
		}
		cur.WriteRune(r)
		curKind = k
	}
	flush()

	// 3. Multi-word same-script prefix & suffix phrases (>= 3 words).
	// Strip edge punctuation from whitespace-separated words before pairing.
	rawWords := strings.Fields(cleanTitle)
	words := make([]string, 0, len(rawWords))
	for _, w := range rawWords {
		w = strings.TrimFunc(w, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r)
		})
		if w != "" {
			words = append(words, w)
		}
	}
	if len(words) >= 3 {
		add(words[0] + " " + words[1])
		add(words[len(words)-2] + " " + words[len(words)-1])
	}

	const maxFallbackPhrases = 4
	if len(out) > maxFallbackPhrases {
		out = out[:maxFallbackPhrases]
	}
	return out
}
