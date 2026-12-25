package model

import (
	"strings"
	"unicode"
)

// CleanTrackTitle strips a redundant leading "<Artist(s)> - " prefix from
// plugin-supplied track titles (e.g. "无限暖暖、FoldEcho - 亿万如此的星")
// only when every artist token on the left side matches one of the track's
// credited artists, leaving legitimate hyphenated titles untouched.
func CleanTrackTitle(title string, artists []ArtistRef) string {
	trimmed := strings.TrimSpace(title)
	if trimmed == "" || len(artists) == 0 {
		return trimmed
	}
	credited := map[string]bool{}
	for _, a := range artists {
		for _, part := range splitArtistTokens(a.Name) {
			credited[part] = true
		}
	}
	if len(credited) == 0 {
		return trimmed
	}
	for _, sep := range []string{" - ", " — ", " – "} {
		left, right, ok := strings.Cut(trimmed, sep)
		if !ok {
			continue
		}
		right = strings.TrimSpace(right)
		if right == "" {
			continue
		}
		leftParts := splitArtistTokens(left)
		if len(leftParts) == 0 {
			continue
		}
		allMatch := true
		for _, p := range leftParts {
			if !credited[p] {
				allMatch = false
				break
			}
		}
		if allMatch {
			return right
		}
	}
	return trimmed
}

func splitArtistTokens(s string) []string {
	parts := strings.FieldsFunc(s, func(r rune) bool {
		switch r {
		case '/', '、', ',', '，', '&', ';', '；', '+', '×':
			return true
		}
		return false
	})
	var out []string
	for _, p := range parts {
		if n := normCleanToken(p); n != "" {
			out = append(out, n)
		}
	}
	return out
}

func normCleanToken(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r >= 0xFF01 && r <= 0xFF5E {
			r -= 0xFEE0
		}
		r = unicode.ToLower(r)
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}
