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
	pl := Route{Page: Playlist, Source: "kugou-lite", ID: "acg"}
	al := Route{Page: Album, Source: "kugou-lite", ID: "alb1"}
	home := Route{Page: Home}
	search := Route{Page: Search}

	// Open a playlist under Library, then switch to Search and open an album.
	n.Go(pl)
	if sec := n.Section().Peek(); sec != Library {
		t.Fatalf("section after opening playlist = %v, want Library", sec)
	}
	n.SwitchSection(search)
	if r := n.Route().Peek(); r != search || n.Section().Peek() != Search {
		t.Fatalf("switched to search: route=%+v section=%v", r, n.Section().Peek())
	}
	n.Go(al)
	if sec := n.Section().Peek(); sec != Search {
		t.Fatalf("section after opening album from Search = %v, want Search", sec)
	}

	// Switching back to Library restores the exact playlist we left off on.
	n.SwitchSection(n.Library())
	if r := n.Route().Peek(); r != pl || n.Section().Peek() != Library {
		t.Fatalf("return to Library: route=%+v section=%v, want %+v", r, n.Section().Peek(), pl)
	}

	// Switching back to Search restores the album opened under Search.
	n.SwitchSection(search)
	if r := n.Route().Peek(); r != al || n.Section().Peek() != Search {
		t.Fatalf("return to Search: route=%+v section=%v, want %+v", r, n.Section().Peek(), al)
	}

	// Clicking the already-active Search sidebar button again returns to Search root.
	n.SwitchSection(search)
	if r := n.Route().Peek(); r != search || n.Section().Peek() != Search {
		t.Fatalf("re-click active Search: route=%+v section=%v, want Search root", r, n.Section().Peek())
	}

	// Visiting Settings does not clobber the active section's remembered route.
	n.SwitchSection(n.Library())
	if r := n.Route().Peek(); r != pl {
		t.Fatalf("Library should still be at playlist: got %+v", r)
	}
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
