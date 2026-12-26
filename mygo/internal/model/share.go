package model

import (
	"fmt"
	"net/url"
	"strings"
)

// TrackShareURL returns a canonical web share link for a track when its source
// maps to a known online music platform, or "" for local tracks.
func TrackShareURL(t *Track) string {
	if t == nil || !t.FromPlugin() || strings.TrimSpace(t.ID) == "" {
		return ""
	}
	src := strings.TrimSpace(t.Source)
	rawID := strings.TrimSpace(t.ID)

	// Unwrap multisource "<provider>:<id>" prefix when present.
	if src == "multisource" {
		if prov, rest, ok := strings.Cut(rawID, ":"); ok && rest != "" {
			src, rawID = prov, rest
		}
	}

	switch src {
	case "netease":
		return "https://music.163.com/#/song?id=" + url.QueryEscape(rawID)
	case "qq":
		return "https://y.qq.com/n/ryqq/songDetail/" + url.PathEscape(rawID)
	case "kugou-lite", "kugou":
		// Kugou track IDs use "<hash>:<seconds>:<albumId>:<audioId>" or bare "<hash>".
		parts := strings.Split(rawID, ":")
		hash := strings.TrimSpace(parts[0])
		if hash == "" {
			return ""
		}
		u := "https://www.kugou.com/song/#hash=" + url.QueryEscape(strings.ToUpper(hash))
		if len(parts) >= 3 && strings.TrimSpace(parts[2]) != "" && parts[2] != "0" {
			u += "&album_id=" + url.QueryEscape(strings.TrimSpace(parts[2]))
		}
		return u
	default:
		// Generic fallback search URL when an unknown third-party plugin has no
		// canonical web pattern.
		q := strings.TrimSpace(t.Title + " " + t.ArtistNames())
		if q == "" {
			return ""
		}
		return "https://music.163.com/#/search/m/?s=" + url.QueryEscape(q)
	}
}

// TrackShareText returns a human-readable share snippet suitable for pasting
// into chat apps.
func TrackShareText(t *Track) string {
	if t == nil {
		return ""
	}
	title := strings.TrimSpace(t.Title)
	artist := strings.TrimSpace(t.ArtistNames())
	link := TrackShareURL(t)
	if link != "" {
		if artist != "" {
			return fmt.Sprintf("分享 %s 的单曲《%s》%s", artist, title, link)
		}
		return fmt.Sprintf("分享单曲《%s》%s", title, link)
	}
	if artist != "" && t.Album.Name != "" {
		return fmt.Sprintf("%s - %s (%s)", title, artist, t.Album.Name)
	}
	if artist != "" {
		return fmt.Sprintf("%s - %s", title, artist)
	}
	return title
}
