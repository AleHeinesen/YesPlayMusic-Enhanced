package model

import "strings"

// Playback says how a source's songs are played.
type Playback string

const (
	PlayStream Playback = "stream" // the app plays a URL the source gives
	PlayRemote Playback = "remote" // the source plays them itself
)

// SearchKind is a category of search results.
type SearchKind string

const (
	SearchTracks    SearchKind = "tracks"
	SearchAlbums    SearchKind = "albums"
	SearchArtists   SearchKind = "artists"
	SearchPlaylists SearchKind = "playlists"
	SearchShows     SearchKind = "shows"
)

// SearchKinds are all the categories, in the order the search page shows them.
var SearchKinds = []SearchKind{SearchTracks, SearchAlbums, SearchArtists, SearchPlaylists, SearchShows}

// QualityOption describes an audio quality tier declared by a source or
// returned for a specific track.
type QualityOption struct {
	ID          string
	Label       string
	ShortLabel  string
	Description string
	Group       string
	Default     bool

	BitRate      int
	Size         int64
	SizeVerified bool
	SampleRate   int
	BitDepth     int
	Format       string
	Unavailable  bool
	Reason       string
}

// ValidQualityID reports whether id can be used as a quality identifier and
// cache-key segment: non-empty, at most 64 bytes, no '/', whitespace or ASCII
// control characters.
func ValidQualityID(id string) bool {
	if id == "" || id == "." || id == ".." || len(id) > 64 || strings.Contains(id, "/") {
		return false
	}
	for i := range len(id) {
		b := id[i]
		if b <= 0x20 || b == 0x7f {
			return false
		}
	}
	return true
}

// IsProcessedQuality reports whether id refers to a platform-processed,
// AI-upscaled, spatial/surround, or remastered audio tier above original
// Hi-Res (such as NetEase jyeffect/sky/jymaster, QQ master/atmos, or Kugou
// viper/magic/dsd).
func IsProcessedQuality(id string) bool {
	low := strings.ToLower(strings.TrimSpace(id))
	switch low {
	case "jyeffect", "sky", "jymaster", "master", "srmaster", "super_master",
		"atmos", "atmos2", "atmos_plus", "dolby", "spatial", "dsd", "magic":
		return true
	}
	return strings.HasPrefix(low, "viper") ||
		strings.HasPrefix(low, "dolby") ||
		strings.HasPrefix(low, "spatial") ||
		strings.HasPrefix(low, "magic") ||
		strings.HasPrefix(low, "dsd")
}

// SettingOption is one choice of a select setting.
type SettingOption struct {
	Value, Label string
}

// Setting is a field the user fills in for a source.
type Setting struct {
	Key, Label, Help, Link string
	// Type is text, password, boolean or select; unknown ones are treated as
	// text. The value is always a string.
	Type    string
	Default string // the value when never saved
	// Op is a capability tied to a boolean switch; when off, the capability
	// counts as unsupported.
	Op      string
	Options []SettingOption
}

// SourceInfo describes a music source.
type SourceInfo struct {
	ID, Name, Version string
	Playback          Playback
	Settings          []Setting
	// Qualities lists the audio quality tiers declared by the source in
	// plugin.json; empty for sources that use the built-in standard tiers.
	Qualities []QualityOption
	// SearchKinds the source supports; when empty they follow from its ops.
	SearchKinds []SearchKind
	// AcceptExternalTracks reports whether addToPlaylist accepts tracks from
	// other source plugins via the optional externalTracks argument.
	AcceptExternalTracks bool
}
