// Package navigation knows which page the window shows.
package navigation

import (
	"github.com/egoist/mygo/ui"
)

// Page is a kind of page.
type Page int

const (
	Library Page = iota
	Search
	Settings
	Album
	Artist
	Playlist
	Coverflow
	Home
	Discover
	Profile
	Folder
	ArtistSongs
)

// The tabs of the library, which Coverflow shows too.
const (
	Songs     = "songs"
	Albums    = "albums"
	Playlists = "playlists"
	Artists   = "artists"
	Folders   = "folders"
)

// Route is a place in the app: a page, and what it shows.
type Route struct {
	Page Page
	Tab  string // of the library and Coverflow
	ID   string // of the album, artist or playlist
	// Source is the online source of the album, artist or playlist; empty
	// of the library.
	Source string
}

// Tab is a part of the Now Playing page.
type Tab int

const (
	Lyrics Tab = iota
	Queue
	Comments
	Similar
)

// NoSection marks routes that do not belong to any of the four main sidebar
// sections (such as standalone artist/album pages, settings, profile, or
// playlists opened outside the Library).
const NoSection Page = -1

// historyEntry records a route together with the sidebar section it belongs to.
type historyEntry struct {
	route   Route
	section Page
}

func isSection(p Page) bool {
	switch p {
	case Home, Discover, Library, Search:
		return true
	}
	return false
}

func sectionFor(r Route, prevSection Page) Page {
	switch r.Page {
	case Home, Discover, Library, Search:
		return r.Page
	case Folder, Coverflow:
		return Library
	case Playlist:
		if prevSection == Library {
			return Library
		}
		return NoSection
	default:
		return NoSection
	}
}

// Navigation is the way through the app's pages, with the pages gone back
// from to go forward to again. Now Playing opens over the page that shows,
// which stays as it is.
type Navigation struct {
	route         *ui.Signal[Route]
	section       *ui.Signal[Page]
	back          *ui.Signal[bool]
	stack         []historyEntry
	forward       []historyEntry
	sectionRoutes map[Page]Route
	lastLibrary   Route
	nowPlaying    *ui.Signal[bool]
	tab           *ui.Signal[Tab]
	libraryTab    string
	search        *ui.Signal[int]
}

// DefaultLibrary is where the library opens.
var DefaultLibrary = Route{Page: Library, Tab: Albums}

// New starts at the library.
func New() *Navigation {
	return &Navigation{
		route:         ui.NewSignal(DefaultLibrary),
		section:       ui.NewSignal(Library),
		back:          ui.NewSignal(false),
		stack:         []historyEntry{{route: DefaultLibrary, section: Library}},
		sectionRoutes: map[Page]Route{Library: DefaultLibrary},
		lastLibrary:   DefaultLibrary,
		nowPlaying:    ui.NewSignal(false),
		tab:           ui.NewSignal(Lyrics),
		libraryTab:    Albums,
		search:        ui.NewSignal(0),
	}
}

// Library is where the library opens: on the tab the user chose.
func (n *Navigation) Library() Route { return Route{Page: Library, Tab: n.libraryTab} }

// SetLibraryTab opens the library on another tab from now on, and shows it
// there if the app is still where it started.
func (n *Navigation) SetLibraryTab(tab string) {
	before := n.Library()
	n.libraryTab = tab
	if n.lastLibrary == before {
		n.lastLibrary = n.Library()
	}
	if saved, ok := n.sectionRoutes[Library]; ok && saved == before {
		n.sectionRoutes[Library] = n.Library()
	}
	if len(n.stack) == 1 && n.stack[0].route == before {
		n.Replace(n.Library())
	}
}

// Route is the place that shows.
func (n *Navigation) Route() ui.Reader[Route] { return n.route }

// Section is the active top-level sidebar section (Home, Discover, Library, or
// Search), or NoSection for standalone detail pages such as Artist or Album.
func (n *Navigation) Section() ui.Reader[Page] { return n.section }

// WentBack tells whether the last move went back.
func (n *Navigation) WentBack() ui.Reader[bool] { return n.back }

func (n *Navigation) remember(e historyEntry) {
	if isSection(e.section) {
		n.sectionRoutes[e.section] = e.route
	}
	if e.route.Page == Library {
		n.lastLibrary = e.route
	}
}

func (n *Navigation) goInSection(r Route, sec Page) {
	cur := n.stack[len(n.stack)-1]
	if r == cur.route && sec == cur.section {
		return
	}
	n.forward = nil
	e := historyEntry{route: r, section: sec}
	n.stack = append(n.stack, e)
	n.remember(e)
	n.show(false)
}

// Go shows a place, after which Back returns to the one that shows now.
func (n *Navigation) Go(r Route) {
	cur := n.stack[len(n.stack)-1]
	n.goInSection(r, sectionFor(r, cur.section))
}

// SwitchSection switches to one of the four main sidebar sections, restoring
// the last route remembered for that section. Clicking the already-active
// section while inside one of its sub-pages (e.g. a Library playlist or
// folder) returns to that section's top-level page.
func (n *Navigation) SwitchSection(root Route) {
	if !isSection(root.Page) {
		n.Go(root)
		return
	}
	cur := n.stack[len(n.stack)-1]
	if cur.section == root.Page {
		if cur.route.Page != root.Page {
			dest := root
			if root.Page == Library && n.lastLibrary.Page == Library {
				dest = n.lastLibrary
			}
			n.goInSection(dest, root.Page)
		}
		return
	}
	target := root
	if saved, ok := n.sectionRoutes[root.Page]; ok && saved != (Route{}) {
		target = saved
	}
	n.goInSection(target, root.Page)
}

// Replace shows a place instead of the one that shows.
func (n *Navigation) Replace(r Route) {
	cur := n.stack[len(n.stack)-1]
	e := historyEntry{route: r, section: sectionFor(r, cur.section)}
	n.stack[len(n.stack)-1] = e
	n.remember(e)
	n.show(false)
}

// Back returns to the place before.
func (n *Navigation) Back() {
	if len(n.stack) < 2 {
		return
	}
	n.forward = append(n.forward, n.stack[len(n.stack)-1])
	n.stack = n.stack[:len(n.stack)-1]
	n.remember(n.stack[len(n.stack)-1])
	n.show(true)
}

// Leave returns to the place before, or goes to the library from the only
// one, as when what it shows is gone.
func (n *Navigation) Leave() {
	if !n.CanBack() {
		n.Replace(n.Library())
		return
	}
	n.Back()
}

// Restart begins at another page, with nowhere to go back or forward to. The
// settings stay open over it.
func (n *Navigation) Restart(at Route) {
	now := n.stack[len(n.stack)-1]
	sec := sectionFor(at, NoSection)
	base := historyEntry{route: at, section: sec}
	n.stack, n.forward = []historyEntry{base}, nil
	n.sectionRoutes = map[Page]Route{}
	n.lastLibrary = n.Library()
	n.remember(base)
	if now.route.Page == Settings {
		n.stack = append(n.stack, historyEntry{route: now.route, section: NoSection})
	}
	n.show(false)
}

// StartAt changes where the app begins, which shows it unless the user went
// on from there already.
func (n *Navigation) StartAt(r Route) {
	if len(n.stack) == 1 && n.stack[0].route != r {
		n.sectionRoutes = map[Page]Route{}
		n.lastLibrary = n.Library()
		n.Replace(r)
	}
}

// Forward goes again to the place that Back left.
func (n *Navigation) Forward() {
	if len(n.forward) == 0 {
		return
	}
	e := n.forward[len(n.forward)-1]
	n.stack = append(n.stack, e)
	n.forward = n.forward[:len(n.forward)-1]
	n.remember(e)
	n.show(false)
}

// CanBack tells whether there is a place to go back to.
func (n *Navigation) CanBack() bool { return len(n.stack) > 1 }

func (n *Navigation) show(back bool) {
	top := n.stack[len(n.stack)-1]
	n.back.Set(back)
	n.section.Set(top.section)
	n.route.Set(top.route)
}

// NowPlaying is whether Now Playing is open.
func (n *Navigation) NowPlaying() ui.Reader[bool] { return n.nowPlaying }

// Tab is the part of Now Playing that shows.
func (n *Navigation) Tab() ui.Reader[Tab] { return n.tab }

// OpenNowPlaying opens Now Playing at a tab, or goes to the tab when it is
// open.
func (n *Navigation) OpenNowPlaying(t Tab) {
	n.tab.Set(t)
	n.nowPlaying.Set(true)
}

// CloseNowPlaying goes back to the page.
func (n *Navigation) CloseNowPlaying() { n.nowPlaying.Set(false) }

// FocusSearch goes to the search page with its field taking the keys.
func (n *Navigation) FocusSearch() {
	n.CloseNowPlaying()
	if n.route.Peek().Page != Search {
		n.Go(Route{Page: Search})
	}
	n.search.Set(n.search.Peek() + 1)
}

// SearchFocused changes as the search field is asked to take the keys.
func (n *Navigation) SearchFocused() ui.Reader[int] { return n.search }

// Start is the place whose Kind was kept, of those the app begins at; false
// for the library.
func Start(kind string) (Route, bool) {
	switch kind {
	case "/home":
		return Route{Page: Home}, true
	case "/discover":
		return Route{Page: Discover}, true
	}
	return Route{}, false
}

// Kind is the page as the anonymous stats name it, as Flutter's paths: the
// library's tab, never an ID.
func (r Route) Kind() string {
	switch r.Page {
	case Library:
		if r.Tab == "" {
			return "/library"
		}
		return "/library/" + r.Tab
	case Search:
		return "/search"
	case Settings:
		return "/settings"
	case Album:
		return "/album"
	case Artist:
		return "/artist"
	case ArtistSongs:
		return "/artist/songs"
	case Playlist:
		return "/playlist"
	case Coverflow:
		return "/coverflow"
	case Home:
		return "/home"
	case Discover:
		return "/discover"
	case Profile:
		return "/profile"
	}
	return "/"
}

// Name is the tab as the stats name it.
func (t Tab) Name() string {
	switch t {
	case Queue:
		return "queue"
	case Comments:
		return "comments"
	case Similar:
		return "similar"
	}
	return "lyrics"
}
