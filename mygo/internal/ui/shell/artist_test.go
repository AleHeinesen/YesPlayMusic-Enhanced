package shell_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/app/navigation"
)

// artistPlugin writes a source with an artist page that has albums, a
// single, similar artists, and lets the user follow.
func artistPlugin(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "artist")
	_ = os.MkdirAll(dir, 0o755)
	manifest := `{"id":"test.artist","name":"Artist Source","version":"1.0.0","main":"index.js"}`
	body := `
let following = false;
export function artist({ id }) {
  return {
    artist: { id, name: "主角", following },
    albums: [
      { id: "al1", name: "长专辑", kind: "album", released: "2020-05-01" },
      { id: "s1", name: "单曲一", kind: "single", released: "2021-01-01" },
    ],
    related: [{ id: "r1", name: "相似的人" }],
  };
}
export function search() { return { tracks: [] }; }
export function followedArtists() { return []; }
export function followArtist({ id, on }) { following = on; return null; }
`
	for name, text := range map[string]string{"plugin.json": manifest, "index.js": body} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func count(texts []string, text string) int {
	n := 0
	for _, x := range texts {
		if x == text {
			n++
		}
	}
	return n
}

func TestAnArtistOfASourceHasTabsSimilarAndFollow(t *testing.T) {
	w := openPlugins(t)
	w.pick = artistPlugin(t)
	w.click("安装插件")
	w.click("从本地文件夹安装…")
	w.until(func() bool { return w.HasText("需要这些权限") })
	w.click("安装")
	w.until(func() bool { return w.plugins.Plugin("test.artist") != nil })
	w.app.Navigation.Go(navigation.Route{Page: navigation.Artist, ID: "a1", Source: "test.artist"})
	w.until(func() bool { return w.HasText("主角") && w.HasText("相似的人") })
	// The newest release, the single, has a card of its own above.
	if count(w.Texts(), "长专辑") != 2 || count(w.Texts(), "单曲一") != 2 {
		t.Errorf("the albums tab doesn't show the album alone: %q", w.Texts())
	}
	w.click("单曲与 EP")
	w.until(func() bool { return count(w.Texts(), "单曲一") == 4 && !w.HasText("长专辑") })
	w.click("关注")
	w.until(func() bool { return w.HasText("已关注 主角") })
	w.step(time.Second) // the page is read again after the change
	if !w.HasText("已关注") {
		t.Errorf("the button doesn't say following: %q", w.Texts())
	}
}

func TestArtistAllSongsPageSortsAndAlbumsExpandToGrid(t *testing.T) {
	testArtistSongPages(t, false)
}

func TestArtistSearchContinuesPastFirstPage(t *testing.T) {
	testArtistSongPages(t, true)
}

func testArtistSongPages(t *testing.T, search bool) {
	dir := filepath.Join(t.TempDir(), "artistfull")
	_ = os.MkdirAll(dir, 0o755)
	manifest := `{"id":"test.artistfull","name":"Full Artist Source","version":"1.0.0","main":"index.js"}`
	body := `
export function artist({ id }) {
  return {
    artist: { id, name: "完整歌手" },
    tracks: [
      { id: "h1", name: "热门歌1", artists: [{ id, name: "完整歌手" }], album: { id: "al1", name: "首专" }, duration: 180000 },
      { id: "h2", name: "热门歌2", artists: [{ id, name: "完整歌手" }], album: { id: "al1", name: "首专" }, duration: 180000 },
    ],
    albums: [
      { id: "al1", name: "首专", kind: "album", released: "2024-02-14", trackCount: 14 },
      { id: "al2", name: "二专", kind: "album", released: "2023-11-22", trackCount: 10 },
    ],
    related: [],
  };
}
export function artistSongs({ id, sort, offset }) {
  if (sort === "time") {
    return {
      tracks: [
        { id: "n1", name: "最新单曲A", artists: [{ id, name: "完整歌手" }], album: { id: "al1", name: "首专" }, duration: 200000 },
      ],
      total: 1,
      more: false,
    };
  }
  if (offset > 0) {
    return {
      tracks: [
        { id: "h3", name: "热门翻页歌3", artists: [{ id, name: "完整歌手" }], album: { id: "al2", name: "二专" }, duration: 190000 },
      ],
      total: 3,
      more: false,
    };
  }
  return {
    tracks: [
      { id: "h1", name: "热门歌1", artists: [{ id, name: "完整歌手" }], album: { id: "al1", name: "首专" }, duration: 180000 },
      { id: "h2", name: "热门歌2", artists: [{ id, name: "完整歌手" }], album: { id: "al1", name: "首专" }, duration: 180000 },
    ],
    total: 3,
    more: true,
  };
}
export function search() { return { tracks: [] }; }
`
	for name, text := range map[string]string{"plugin.json": manifest, "index.js": body} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	w := openPlugins(t)
	w.pick = dir
	w.click("安装插件")
	w.click("从本地文件夹安装…")
	w.until(func() bool { return w.HasText("需要这些权限") })
	w.click("安装")
	w.until(func() bool { return w.plugins.Plugin("test.artistfull") != nil })

	w.app.Navigation.Go(navigation.Route{Page: navigation.Artist, ID: "a9", Source: "test.artistfull"})
	w.until(func() bool { return w.HasText("完整歌手") && w.HasText("热门歌1") })

	// Expand albums into grid and verify detailed "N 首 · YYYY-MM-DD" metadata appears, then collapse back.
	w.click("展开")
	w.until(func() bool { return w.HasText("收起") && w.HasText("14 首 · 2024-02-14") })
	w.click("收起")
	w.until(func() bool { return w.HasText("展开") && !w.HasText("14 首 · 2024-02-14") })

	// Clicking "全部" opens the dedicated ArtistSongs page instead of expanding inline.
	w.click("全部")
	w.until(func() bool {
		r := w.app.Navigation.Route().Peek()
		return r.Page == navigation.ArtistSongs && w.HasText("全部歌曲") && w.HasText("热门歌1")
	})
	if search {
		w.click("搜索歌曲")
		w.Type("翻页")
		w.until(func() bool { return w.HasText("热门翻页歌3") })
		w.Type("缺失")
		w.until(func() bool { return w.HasText("去搜索") })
		w.click("去搜索")
		w.until(func() bool {
			return w.app.Navigation.Route().Peek().Page == navigation.Search && w.HasText("翻页缺失 完整歌手")
		})
		return
	}
	// Load second page in hot sort.
	w.click("加载更多")
	w.until(func() bool { return w.HasText("热门翻页歌3") })
	// Switch to latest sort ("最新").
	w.click("最新")
	w.until(func() bool { return w.HasText("最新单曲A") && !w.HasText("热门歌1") })
}

func TestHomeDailyModeCardOpensPlaylist(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "dailycard")
	_ = os.MkdirAll(dir, 0o755)
	manifest := `{"id":"test.daily","name":"Daily Source","version":"1.0.0","main":"index.js"}`
	body := `
export function home() {
  return {
    sections: [{
      title: "每日推荐",
      style: "modes",
      modes: [{
        title: "每日推荐",
        subtitle: "按你的口味挑的",
        note: "每天更新",
        playlist: "daily-recommendations-2026-12-25",
        tracks: [
          { id: "d1", name: "日推第一首", artists: [{ id: "a1", name: "歌手甲" }], album: { id: "al1", name: "专辑甲" }, duration: 200000 }
        ]
      }]
    }]
  };
}
export function playlist({ id }) {
  return {
    id,
    name: "每日推荐",
    subtitle: "按你的口味挑的",
    fixed: true,
    tracks: [
      { id: "d1", name: "日推第一首", artists: [{ id: "a1", name: "歌手甲" }], album: { id: "al1", name: "专辑甲" }, duration: 200000 },
      { id: "d2", name: "日推第二首", artists: [{ id: "a2", name: "歌手乙" }], album: { id: "al2", name: "专辑乙" }, duration: 210000 }
    ]
  };
}
export function search() { return { tracks: [] }; }
`
	for name, text := range map[string]string{"plugin.json": manifest, "index.js": body} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	w := openPlugins(t)
	w.pick = dir
	w.click("安装插件")
	w.click("从本地文件夹安装…")
	w.until(func() bool { return w.HasText("需要这些权限") })
	w.click("安装")
	w.until(func() bool { return w.plugins.Plugin("test.daily") != nil })
	w.plugins.SetSource("test.daily")
	w.app.Navigation.Go(navigation.Route{Page: navigation.Home})
	w.until(func() bool { return w.HasText("按你的口味挑的") })
	w.click("按你的口味挑的")
	w.until(func() bool {
		r := w.app.Navigation.Route().Peek()
		return r.Page == navigation.Playlist && r.ID == "daily-recommendations-2026-12-25" && w.HasText("日推第二首")
	})
}
