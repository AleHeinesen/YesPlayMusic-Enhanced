// Package model holds the music types shared by every layer.
package model

import (
	"strings"
	"time"
)

// SourceLocal is the ID of the built-in source: music files on this computer.
const SourceLocal = "local"

// ContentRating is a source-reported rating. The zero value means unknown.
type ContentRating string

const (
	ContentClean    ContentRating = "clean"
	ContentExplicit ContentRating = "explicit"
)

func ParseContentRating(value string) ContentRating {
	switch ContentRating(value) {
	case ContentClean, ContentExplicit:
		return ContentRating(value)
	default:
		return ""
	}
}

// ArtistRef names an artist of a track or an album.
type ArtistRef struct {
	ID   string
	Name string
}

// NavigationID also supports name-only artist credits in restored Kugou
// queues. Numeric names cannot be sent as native catalog IDs.
func (a ArtistRef) NavigationID(source string) string {
	if a.ID != "" || source != "kugou-lite" {
		return a.ID
	}
	name := strings.TrimSpace(a.Name)
	if strings.Trim(name, "0123456789") == "" || strings.HasPrefix(name, "name:") {
		return ""
	}
	return name
}

// MetadataSource owns the native album and artist IDs, including those
// preserved by a cross-platform playlist placeholder.
func (t *Track) MetadataSource() string {
	if t == nil {
		return ""
	}
	if f := t.Fallback; f != nil && f.Source != "" && f.Source != SourceLocal {
		return f.Source
	}
	return t.Source
}

// HasCover excludes artist avatars used for albumless tracks in old queues.
func (t *Track) HasCover() bool {
	return t.Cover != "" && !(t.Source == "kugou-lite" && t.Album.ID == "" &&
		(strings.HasPrefix(t.Cover, "https://singerimg.kugou.com/uploadpic/softhead/") ||
			strings.HasPrefix(t.Cover, "http://singerimg.kugou.com/uploadpic/softhead/")))
}

// AlbumRef names the album of a track. It is zero for a track without one.
type AlbumRef struct {
	ID            string
	Name          string
	ContentRating ContentRating `json:",omitempty"`
}

// TrackRef points to an equivalent song in another source plugin.
type TrackRef struct {
	Source string `json:"source,omitempty"`
	ID     string `json:"id,omitempty"`
}

// TrackSourceChoice is a user-chosen alternate source plugin and quality tier
// for playing a specific track.
type TrackSourceChoice struct {
	Source      string `json:"source"`
	ID          string `json:"id"`
	Quality     string `json:"quality"`
	Approximate bool   `json:"approximate,omitempty"`
}

// Track is a song of some source. Tracks are shared between goroutines and
// views, so nothing changes one after it was made.
type Track struct {
	Source   string
	ID       string
	Title    string
	Artists  []ArtistRef
	Album    AlbumRef
	Duration time.Duration // zero when the source does not know it
	Cover    string        // path of an image file, empty without a cover
	Added    time.Time     // zero when unknown

	// Where the song is on its album, zero when unknown.
	Year, Disc, Number int
	ISRC               string   `json:",omitempty"`
	Aliases            []string `json:",omitempty"`
	AlbumArtist        string   // who the album is by, empty when unknown
	// Images are sizes of an online cover, whose canonical URL is Cover.
	Images        ImageSet
	ContentRating ContentRating `json:",omitempty"`
	Unavailable   bool          // the source can't play it
	URL           string        `json:",omitempty"` // its page on the service, empty when unknown
	// Fallback, when set, names an equivalent track in another source plugin.
	// When that plugin is running and can stream, playback (stream, qualities,
	// and lyrics) delegates to it while playlist identity stays on Source/ID.
	Fallback *TrackRef `json:",omitempty"`
}

// Album is the songs of a source that share an album.
type Album struct {
	Source   string // empty of the library
	ID, Name string
	Artist   string // empty when unknown
	ArtistID string
	Cover    string    // of the first song that has one
	Year     int       // zero when unknown
	Added    time.Time // when the newest song came
	Tracks   []*Track  // by disc and number

	// What online sources tell.
	Images        ImageSet
	Artists       []ArtistRef // all of them, when the source lists more than one
	Released      string      // as the source writes it, e.g. 2006-10-27
	Saved         bool        // in the user's library
	Kind          string      // album, single, EP…
	Count         int         // of songs, zero when unknown
	Copyright     string
	Description   string        `json:",omitempty"`
	ContentRating ContentRating `json:",omitempty"`
}

// Artist is one who sings songs of a source.
type Artist struct {
	Source   string // empty of the library
	ID, Name string
	Cover    string // of a song of theirs
	Songs    int
	// Pictured is whether Cover is their own picture rather than the cover
	// of a song or album of theirs.
	Pictured bool

	Images      ImageSet
	Following   bool
	Description string `json:",omitempty"`
}

// Key identifies the track across sources.
func (t *Track) Key() string { return t.Source + ":" + t.ID }

// FromPlugin distinguishes plugin tracks from local files (including legacy empty source IDs).
func (t *Track) FromPlugin() bool { return t != nil && t.Source != "" && t.Source != SourceLocal }

// ArtistNames joins the names of the artists for display.
func (t *Track) ArtistNames() string {
	names := make([]string, len(t.Artists))
	for i, a := range t.Artists {
		names[i] = a.Name
	}
	return strings.Join(names, ", ")
}

// OriginKind says where songs were played from.
type OriginKind string

const (
	FromLibrary  OriginKind = "library"
	FromAlbum    OriginKind = "album"
	FromPlaylist OriginKind = "playlist"
	FromFolder   OriginKind = "folder"
	FromSearch   OriginKind = "search"
	FromStation  OriginKind = "station"
)

// Origin is the list that songs were played from. Its zero value is none, as
// of a single song.
type Origin struct {
	Kind OriginKind `json:"kind,omitempty"`
	Name string     `json:"name,omitempty"` // empty of the library
	// ID and Source are of the album, playlist or station, empty when unknown.
	ID     string `json:"id,omitempty"`
	Source string `json:"source,omitempty"`
}

// Playlist is a list of songs kept by a source.
type Playlist struct {
	ID, Name    string
	Owner       string // empty when unknown
	Description string
	Cover       string
	Count       int  // of songs, zero when unknown
	Mine        bool // the user made it
	Fixed       bool // the source keeps it as it is, as the songs liked
	NoReorder   bool // true when the source/provider does not support cloud playlist-list reordering
	Source      string
	Images      ImageSet
	Subtitle    string
	Saved       bool // in the user's library
	Plays       int
	Tracks      []*Track // a few of its songs, as charts show them
	Tags        []Tag
}

// Tag is a kind of song in a playlist, and how many songs are of it.
type Tag struct {
	Name  string
	Count int
}

// PlaylistRow is a song of a playlist, and when it was put there.
type PlaylistRow struct {
	Track *Track
	Added time.Time // zero when unknown
}

// PlaylistDetail is a playlist with its songs.
type PlaylistDetail struct {
	Playlist
	Rows []PlaylistRow
	// Incomplete distinguishes an omitted or malformed track list from [].
	Incomplete bool `json:",omitempty"`
}

// CompleteFor guards mutations. Only a complete snapshot of the requested
// playlist can establish absence, including after removing its last song.
func (d *PlaylistDetail) CompleteFor(source, id string) bool {
	if d == nil || id == "" || d.ID != id || d.Source != source || d.Incomplete || d.Count > len(d.Rows) {
		return false
	}
	for _, row := range d.Rows {
		if row.Track == nil || row.Track.ID == "" {
			return false
		}
	}
	return true
}

// PlaylistRef normalizes the native identity used to edit a playlist row.
func PlaylistRef(source, id string) TrackRef {
	// Provider-prefixed IDs can also be exposed by the standalone plugin.
	if source == "multisource" {
		if provider, raw, ok := strings.Cut(id, ":"); ok && (provider == "qq" || provider == "netease") {
			source, id = provider, raw
		}
	}
	// The album, audio ID and duration of a cloud file can change on import.
	if hash, _, ok := strings.Cut(id, "|"); ok && len(hash) == 32 && source == "kugou-lite" {
		id = strings.ToLower(hash)
	}
	return TrackRef{Source: source, ID: id}
}
