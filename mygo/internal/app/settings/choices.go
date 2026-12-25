package settings

import (
	"encoding/json"
	"maps"
	"slices"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/platform"
)

// Swatches are the accent colors to choose from, by name, as Flutter's.
var Swatches = []string{"lilac", "sky", "mint", "sun", "rose", "flame"}

// LibraryTabs are the tabs the library may open on.
var LibraryTabs = []string{"songs", "albums", "playlists"}

func (s *Settings) read(get func(p *platform.Prefs) any) any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return get(&s.prefs)
}

// Lang is the language code chosen, "system" to follow the system's.
func (s *Settings) Lang() string {
	if l := s.read(func(p *platform.Prefs) any { return p.Lang }).(string); l != "" {
		return l
	}
	return "system"
}

// SetLang remembers the language chosen.
func (s *Settings) SetLang(code string) { s.change(func(p *platform.Prefs) { p.Lang = code }) }

// Swatch is the index of the accent color in Swatches.
func (s *Settings) Swatch() int {
	name := s.read(func(p *platform.Prefs) any { return p.Swatch }).(string)
	return max(slices.Index(Swatches, name), 0)
}

// SetSwatch remembers the accent color, by its index in Swatches.
func (s *Settings) SetSwatch(i int) {
	if i < 0 || i >= len(Swatches) {
		return
	}
	s.change(func(p *platform.Prefs) { p.Swatch = Swatches[i] })
}

// LibraryDefaultTab is the tab the library opens on.
func (s *Settings) LibraryDefaultTab() string {
	tab := s.read(func(p *platform.Prefs) any { return p.LibraryDefaultTab }).(string)
	if !slices.Contains(LibraryTabs, tab) {
		return "albums"
	}
	return tab
}

// LyricFont names a style of the main lyrics. Empty and unknown saved
// values use the original wide style.
type LyricFont string

const (
	LyricFontWide     LyricFont = ""
	LyricFontStandard LyricFont = "standard"
)

func (s *Settings) LyricFont() LyricFont {
	if s.read(func(p *platform.Prefs) any { return p.LyricFont }).(string) == string(LyricFontStandard) {
		return LyricFontStandard
	}
	return LyricFontWide
}

func (s *Settings) SetLyricFont(font LyricFont) {
	if font == LyricFontWide || font == LyricFontStandard {
		s.change(func(p *platform.Prefs) { p.LyricFont = string(font) })
	}
}

// CoverStyle names how the album cover is laid out on the Now Playing page.
// Empty and unknown saved values use the classic tilted style.
type CoverStyle string

const (
	CoverStyleTilt CoverStyle = ""
	CoverStyleFull CoverStyle = "full"
)

func (s *Settings) CoverStyle() CoverStyle {
	if s.read(func(p *platform.Prefs) any { return p.CoverStyle }).(string) == string(CoverStyleFull) {
		return CoverStyleFull
	}
	return CoverStyleTilt
}

func (s *Settings) SetCoverStyle(style CoverStyle) {
	if style == CoverStyleTilt || style == CoverStyleFull {
		s.change(func(p *platform.Prefs) { p.CoverStyle = string(style) })
	}
}

// Start is the page the app began at last, "" when that is not known.
func (s *Settings) Start() string {
	return s.read(func(p *platform.Prefs) any { return p.Start }).(string)
}

// SetStart remembers the page the app begins at.
func (s *Settings) SetStart(page string) {
	if s.Start() != page {
		s.change(func(p *platform.Prefs) { p.Start = page })
	}
}

// HomeLayout is how a home or Discover page looked last.
func (s *Settings) HomeLayout(key string) ([]string, bool) {
	at := s.read(func(p *platform.Prefs) any { return p.HomeLayout[key] }).([]string)
	return at, at != nil
}

// SetHomeLayout remembers how a home or Discover page looks.
func (s *Settings) SetHomeLayout(key string, layout []string) {
	if was, ok := s.HomeLayout(key); ok && slices.Equal(was, layout) {
		return
	}
	s.change(func(p *platform.Prefs) {
		all := maps.Clone(p.HomeLayout) // the old one may be on its way to the disk
		if all == nil {
			all = map[string][]string{}
		}
		all[key] = layout
		p.HomeLayout = all
	})
}

// SetLibraryDefaultTab remembers the tab the library opens on.
func (s *Settings) SetLibraryDefaultTab(tab string) {
	if slices.Contains(LibraryTabs, tab) {
		s.change(func(p *platform.Prefs) { p.LibraryDefaultTab = tab })
	}
}

// IslandPrimaryDisplay follows the system primary display instead of preferring a notch.
func (s *Settings) IslandPrimaryDisplay() bool {
	return s.read(func(p *platform.Prefs) any { return p.IslandPrimaryDisplay }).(bool)
}

func (s *Settings) SetIslandPrimaryDisplay(on bool) {
	s.change(func(p *platform.Prefs) { p.IslandPrimaryDisplay = on })
}

// Toggle names a choice that is on or off.
type Toggle int

const (
	MiniLyric Toggle = iota
	KeepRunning
	TrackChangeNotification
	DynamicIsland
	DockArt
	ShowLibraryFolders
	DynamicBackdrop
	AutoBestQuality
)

func (t Toggle) field(p *platform.Prefs) **bool {
	switch t {
	case KeepRunning:
		return &p.KeepRunning
	case TrackChangeNotification:
		return &p.TrackChangeNotification
	case DynamicIsland:
		return &p.DynamicIsland
	case DockArt:
		return &p.DockArt
	case AutoBestQuality:
		return &p.AutoBestQuality
	}
	return nil
}

// On tells whether a choice is on.
func (s *Settings) On(t Toggle) bool {
	return s.read(func(p *platform.Prefs) any {
		switch t {
		case MiniLyric:
			return p.MiniLyric
		case ShowLibraryFolders:
			return p.ShowLibraryFolders
		case DynamicBackdrop:
			return p.DynamicBackdrop
		}
		v := *t.field(p)
		return v == nil || *v
	}).(bool)
}

// Set turns a choice on or off.
func (s *Settings) Set(t Toggle, on bool) {
	s.change(func(p *platform.Prefs) {
		switch t {
		case MiniLyric:
			p.MiniLyric = on
		case ShowLibraryFolders:
			p.ShowLibraryFolders = on
		case DynamicBackdrop:
			p.DynamicBackdrop = on
		default:
			*t.field(p) = &on
		}
	})
}

// Raw reads a setting that is kept as Flutter keeps it: "shortcuts" or
// "mcp".
func (s *Settings) Raw(name string) json.RawMessage {
	return s.read(func(p *platform.Prefs) any {
		if name == "mcp" {
			return slices.Clone(p.MCP)
		}
		return slices.Clone(p.Shortcuts)
	}).(json.RawMessage)
}

// SetRaw remembers such a setting.
func (s *Settings) SetRaw(name string, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	s.change(func(p *platform.Prefs) {
		if name == "mcp" {
			p.MCP = b
		} else {
			p.Shortcuts = b
		}
	})
}

// LyricsProvider is empty for original lyrics; never select a provider implicitly.
func (s *Settings) LyricsProvider() string {
	return s.read(func(p *platform.Prefs) any { return p.LyricsProvider }).(string)
}
func (s *Settings) SetLyricsProvider(id string) {
	s.change(func(p *platform.Prefs) { p.LyricsProvider = id })
}

// CacheDir is where the user moved the caches, "" for the default place.
func (s *Settings) CacheDir() string {
	return s.read(func(p *platform.Prefs) any { return p.CacheDir }).(string)
}

// SetCacheDir remembers where the caches are, "" for the default place.
func (s *Settings) SetCacheDir(dir string) { s.change(func(p *platform.Prefs) { p.CacheDir = dir }) }

// SetMusicFolders remembers the folders scanned for music.
func (s *Settings) SetMusicFolders(folders []string) {
	s.change(func(p *platform.Prefs) { p.MusicFolders = slices.Clone(folders) })
}

// StreamQuality is the user's saved preferred quality ID for a plugin source,
// or "" when never chosen.
func (s *Settings) StreamQuality(source string) string {
	return s.read(func(p *platform.Prefs) any { return p.StreamQualities[source] }).(string)
}

// SetStreamQuality remembers the preferred quality ID for a plugin source, or
// clears it when quality is empty.
func (s *Settings) SetStreamQuality(source, quality string) {
	if s.StreamQuality(source) == quality {
		return
	}
	s.change(func(p *platform.Prefs) {
		all := maps.Clone(p.StreamQualities)
		if all == nil {
			all = map[string]string{}
		}
		if quality == "" {
			delete(all, source)
		} else {
			all[source] = quality
		}
		p.StreamQualities = all
	})
}

// TrackSource returns a saved per-track alternate source and quality choice.
func (s *Settings) TrackSource(trackKey string) (model.TrackSourceChoice, bool) {
	if trackKey == "" {
		return model.TrackSourceChoice{}, false
	}
	c := s.read(func(p *platform.Prefs) any { return p.TrackSources[trackKey] }).(model.TrackSourceChoice)
	if c.Source == "" || c.Source == model.SourceLocal || c.ID == "" || !model.ValidQualityID(c.Quality) {
		return model.TrackSourceChoice{}, false
	}
	return c, true
}

// SetTrackSource persists a per-track alternate source and quality choice, or
// clears it when invalid/empty.
func (s *Settings) SetTrackSource(trackKey string, choice model.TrackSourceChoice) {
	if trackKey == "" {
		return
	}
	valid := choice.Source != "" && choice.Source != model.SourceLocal && choice.ID != "" && model.ValidQualityID(choice.Quality)
	if cur, ok := s.TrackSource(trackKey); (!valid && !ok) || (valid && ok && cur == choice) {
		return
	}
	s.change(func(p *platform.Prefs) {
		all := maps.Clone(p.TrackSources)
		if !valid {
			delete(all, trackKey)
			if len(all) == 0 {
				all = nil
			}
		} else {
			if all == nil {
				all = map[string]model.TrackSourceChoice{}
			}
			all[trackKey] = choice
		}
		p.TrackSources = all
	})
}

// ClearTrackSource removes any saved per-track alternate source choice.
func (s *Settings) ClearTrackSource(trackKey string) {
	s.SetTrackSource(trackKey, model.TrackSourceChoice{})
}

// ResolveQuality returns the effective quality ID for a source given a saved
// preference and the source's declared manifest qualities (if any). Saved
// platform-processed tiers above original Hi-Res are downgraded to the highest
// original tier available (hires, then lossless).
func ResolveQuality(saved string, declared []model.QualityOption) string {
	if saved != "" && model.ValidQualityID(saved) {
		if model.IsProcessedQuality(saved) {
			if len(declared) == 0 {
				return "lossless"
			}
			for _, want := range []string{"hires", "lossless"} {
				for _, q := range declared {
					if q.ID == want {
						return want
					}
				}
			}
		} else if len(declared) > 0 {
			return saved
		} else if saved == "standard" || saved == "high" || saved == "lossless" {
			return saved
		}
	}
	for _, q := range declared {
		if q.Default {
			return q.ID
		}
	}
	if len(declared) == 0 {
		return "high"
	}
	for _, q := range declared {
		if q.ID == "high" {
			return "high"
		}
	}
	return declared[0].ID
}
