package navigation

import "testing"

func TestBackAndForward(t *testing.T) {
	n := New()
	album := Route{Page: Album, ID: "a"}
	songs := Route{Page: Library, Tab: Songs}
	n.Replace(songs)
	n.Go(album)
	n.Go(album)
	n.Back()
	if r := n.Route().Peek(); r != songs || !n.WentBack().Peek() || n.CanBack() {
		t.Fatalf("back at %+v", r)
	}
	n.Forward()
	if r := n.Route().Peek(); r != album || n.WentBack().Peek() {
		t.Fatalf("forward at %+v", r)
	}
	n.Back()
	n.Go(Route{Page: Settings})
	n.Forward()
	if n.Route().Peek().Page != Settings {
		t.Error("went forward after going elsewhere")
	}
}

func TestSwitchSectionRemembersPerTabRoute(t *testing.T) {
	n := New()
	libPlaylists := Route{Page: Library, Tab: Playlists}
	pl := Route{Page: Playlist, Source: "kugou-lite", ID: "acg"}
	homePl := Route{Page: Playlist, Source: "kugou-lite", ID: "rec"}
	al := Route{Page: Album, Source: "kugou-lite", ID: "alb1"}
	ar := Route{Page: Artist, Source: "kugou-lite", ID: "ar1"}
	home := Route{Page: Home}
	search := Route{Page: Search}

	// Switch to Library -> Playlists and open a playlist: remembered under Library.
	n.Replace(libPlaylists)
	n.Go(pl)
	if sec := n.Section().Peek(); sec != Library {
		t.Fatalf("section after opening library playlist = %v, want Library", sec)
	}

	// Opening an Artist or Album from Library leaves the sidebar unhighlighted
	// (NoSection) and does NOT overwrite Library's remembered playlist.
	n.Go(ar)
	if sec := n.Section().Peek(); sec != NoSection {
		t.Fatalf("section on artist page = %v, want NoSection", sec)
	}
	n.Go(al)
	if sec := n.Section().Peek(); sec != NoSection {
		t.Fatalf("section on album page = %v, want NoSection", sec)
	}

	// Clicking Library immediately returns to the remembered Library playlist.
	n.SwitchSection(n.Library())
	if r := n.Route().Peek(); r != pl || n.Section().Peek() != Library {
		t.Fatalf("return from album to Library: route=%+v section=%v, want %+v", r, n.Section().Peek(), pl)
	}

	// Home / Discover / Search only remember their own page, never detail pages opened from them.
	n.SwitchSection(home)
	n.Go(homePl)
	if sec := n.Section().Peek(); sec != NoSection {
		t.Fatalf("playlist opened from Home: section=%v, want NoSection", sec)
	}
	n.SwitchSection(home)
	if r := n.Route().Peek(); r != home || n.Section().Peek() != Home {
		t.Fatalf("return to Home: route=%+v section=%v, want Home", r, n.Section().Peek())
	}

	n.SwitchSection(search)
	n.Go(al)
	if sec := n.Section().Peek(); sec != NoSection {
		t.Fatalf("album opened from Search: section=%v, want NoSection", sec)
	}
	n.SwitchSection(search)
	if r := n.Route().Peek(); r != search || n.Section().Peek() != Search {
		t.Fatalf("return to Search: route=%+v section=%v, want Search", r, n.Section().Peek())
	}

	// Returning to Library from Search restores the Library playlist;
	// clicking Library a second time while inside it returns to the last Library tab.
	n.SwitchSection(n.Library())
	if r := n.Route().Peek(); r != pl {
		t.Fatalf("return from Search to Library: route=%+v, want %+v", r, pl)
	}
	n.SwitchSection(n.Library())
	if r := n.Route().Peek(); r != libPlaylists || n.Section().Peek() != Library {
		t.Fatalf("re-click Library while in playlist: route=%+v section=%v, want %+v", r, n.Section().Peek(), libPlaylists)
	}

	// Visiting Settings does not clobber Library's remembered route.
	n.Go(pl)
	n.Go(Route{Page: Settings})
	n.SwitchSection(n.Library())
	if r := n.Route().Peek(); r != pl {
		t.Fatalf("returning from Settings to Library: got %+v, want %+v", r, pl)
	}

	// Restart (e.g. changing music source) clears stale remembered routes.
	n.Restart(home)
	n.SwitchSection(n.Library())
	if r := n.Route().Peek(); r != n.Library() {
		t.Fatalf("after Restart, Library should open at root: got %+v, want %+v", r, n.Library())
	}
}
