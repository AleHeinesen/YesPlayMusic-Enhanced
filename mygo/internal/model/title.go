package model

import (
	"strings"

	trackmatch "github.com/AleHeinesen/music-track-match/reference/go"
)

// CleanTrackTitle uses the same credit boundaries for display and matching.
func CleanTrackTitle(title string, artists []ArtistRef) string {
	if len(artists) == 0 || !strings.ContainsAny(title, "-–—") {
		return strings.TrimSpace(title)
	}
	names := make([]string, len(artists))
	for i, a := range artists {
		names[i] = a.Name
	}
	return trackmatch.Default().StripArtistPrefix(title, names)
}
