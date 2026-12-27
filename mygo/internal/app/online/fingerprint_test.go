package online

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

func TestTrackFingerprintUniversalTitleOverlapAndGuards(t *testing.T) {
	base := &model.Track{
		Source:   "netease",
		ID:       "26461582",
		Title:    "Tea Funk",
		Artists:  []model.ArtistRef{{Name: "Thj.Quartet"}},
		Album:    model.AlbumRef{Name: "Jazz Funk Vol.2"},
		Duration: 221 * time.Second,
	}
	wrongSameAlbum := &model.Track{
		Source:   "netease",
		ID:       "26461583",
		Title:    "funk",
		Artists:  []model.ArtistRef{{Name: "Thj.Quartet"}},
		Album:    model.AlbumRef{Name: "Jazz Funk Vol.2"},
		Duration: 267 * time.Second,
	}

	// 1. All delimiter/order/language subtitle variations match "Tea Funk" and never "funk".
	variants := []string{
		"Tea Funk ~上海紅茶館~",
		"Tea Funk 悠闲的下午",
		"悠闲的下午 Tea Funk",
		"Tea Funk happy afternoon",
		"happy afternoon Tea Funk",
		"Tea Funk 悠闲的下午茶时光长副标题",
	}
	for _, title := range variants {
		target := &model.Track{
			Source:   "kugou-lite",
			ID:       "kg_" + title,
			Title:    title,
			Artists:  []model.ArtistRef{{Name: "thj.quartet"}},
			Album:    model.AlbumRef{Name: "Jazz Funk Vol.2"},
			Duration: 221 * time.Second,
		}
		got, sc := matchTrackScored(target, []*model.Track{wrongSameAlbum, base})
		if got == nil || got.ID != "26461582" || sc.tier != 3 || !sc.albumHit {
			t.Fatalf("variant %q matched (%+v, %+v), want 26461582 Tier-3 albumHit", title, got, sc)
		}
	}

	// 2. Bilateral different prefixes/suffixes ("Tea Funk XXX" vs "YYY Tea Funk"):
	// neither title is a subset of the other, yet plagiarism core block ("tea funk") matches.
	left := &model.Track{
		Source:   "kugou-lite",
		ID:       "kg_bilat",
		Title:    "Tea Funk ~上海紅茶館~",
		Artists:  []model.ArtistRef{{Name: "thj.quartet"}},
		Album:    model.AlbumRef{Name: "Jazz Funk Vol.2"},
		Duration: 221 * time.Second,
	}
	right := &model.Track{
		Source:   "netease",
		ID:       "ne_bilat",
		Title:    "东方爵士 Tea Funk",
		Artists:  []model.ArtistRef{{Name: "Thj.Quartet"}},
		Album:    model.AlbumRef{Name: "Jazz Funk Vol.2"},
		Duration: 222 * time.Second,
	}
	if got, sc := matchTrackScored(left, []*model.Track{right}); got == nil || got.ID != "ne_bilat" || sc.tier != 3 {
		t.Fatalf("bilateral prefix/suffix matched (%+v, %+v), want ne_bilat Tier-3", got, sc)
	}

	// 3. Original beats a Cover even when the Cover has 100% identical title.
	coverHijack := &model.Track{
		Source:   "netease",
		ID:       "ne_cover_hijack",
		Title:    "Tea Funk ~上海紅茶館~",
		Artists:  []model.ArtistRef{{Name: "Random Cover Band"}},
		Album:    model.AlbumRef{Name: "Touhou Covers"},
		Duration: 221 * time.Second,
	}
	if got, _ := matchTrackScored(left, []*model.Track{coverHijack, base}); got == nil || got.ID != "26461582" {
		t.Fatalf("cover hijack test got %+v, want original 26461582", got)
	}

	// 4. Sequence number conflict is strictly rejected even with huge shared prefix,
	// identical artist, identical album, and identical duration.
	ost1 := &model.Track{
		Source:   "kugou-lite",
		ID:       "ost_01",
		Title:    "火影忍者 疾风传 OST 01",
		Artists:  []model.ArtistRef{{Name: "高梨康治"}},
		Album:    model.AlbumRef{Name: "Naruto OST"},
		Duration: 180 * time.Second,
	}
	ost8 := &model.Track{
		Source:   "netease",
		ID:       "ost_08",
		Title:    "火影忍者 疾风传 OST 08",
		Artists:  []model.ArtistRef{{Name: "高梨康治"}},
		Album:    model.AlbumRef{Name: "Naruto OST"},
		Duration: 180 * time.Second,
	}
	if bad := matchTrack(ost1, []*model.Track{ost8}); bad != nil {
		t.Fatalf("expected OST 01 vs OST 08 sequence conflict to be rejected, got %+v", bad)
	}
}

func TestTrackFingerprintStrictlyIsolatesInstAndCoverOnSameSingle(t *testing.T) {
	// Same artist, same album, same title, IDENTICAL duration (4:36).
	orig := &model.Track{
		Source:   "kugou-lite",
		ID:       "orig",
		Title:    "花の塔",
		Artists:  []model.ArtistRef{{Name: "さユり"}},
		Album:    model.AlbumRef{Name: "花の塔"},
		Duration: 276 * time.Second,
	}
	nonOrigVariants := []*model.Track{
		{Source: "netease", ID: "inst1", Title: "花の塔 (Instrumental)", Artists: orig.Artists, Album: orig.Album, Duration: orig.Duration},
		{Source: "netease", ID: "inst2", Title: "花の塔 -Off Vocal-", Artists: orig.Artists, Album: orig.Album, Duration: orig.Duration},
		{Source: "netease", ID: "inst3", Title: "花の塔 (Less Vocal)", Artists: orig.Artists, Album: orig.Album, Duration: orig.Duration},
		{Source: "netease", ID: "inst4", Title: "花の塔 (Backing Track)", Artists: orig.Artists, Album: orig.Album, Duration: orig.Duration},
		{Source: "netease", ID: "inst5", Title: "花の塔 (オフボーカル)", Artists: orig.Artists, Album: orig.Album, Duration: orig.Duration},
		{Source: "netease", ID: "inst6", Title: "花の塔 (カラオケ)", Artists: orig.Artists, Album: orig.Album, Duration: orig.Duration},
		{Source: "netease", ID: "inst7", Title: "花の塔 (伴奏)", Artists: orig.Artists, Album: orig.Album, Duration: orig.Duration},
		{Source: "netease", ID: "inst8", Title: "花の塔 (消音版)", Artists: orig.Artists, Album: orig.Album, Duration: orig.Duration},
		{Source: "netease", ID: "cov1", Title: "花の塔 (Cover)", Artists: orig.Artists, Album: orig.Album, Duration: orig.Duration},
		{Source: "netease", ID: "cov2", Title: "花の塔 (翻唱)", Artists: orig.Artists, Album: orig.Album, Duration: orig.Duration},
		{Source: "netease", ID: "cov3", Title: "花の塔 歌ってみた", Artists: orig.Artists, Album: orig.Album, Duration: orig.Duration},
	}
	if bad := matchTrack(orig, nonOrigVariants); bad != nil {
		t.Fatalf("original track must never match Inst/Cover on same single, got %+v", bad)
	}

	// Conversely, two different Inst spellings ("Off Vocal" vs "伴奏") MUST match each other,
	// and must NEVER match the original vocal track.
	offVocal := &model.Track{
		Source:   "kugou-lite",
		ID:       "kg_inst",
		Title:    "花の塔 (Off Vocal)",
		Artists:  orig.Artists,
		Album:    orig.Album,
		Duration: orig.Duration,
	}
	origCand := &model.Track{
		Source:   "netease",
		ID:       "ne_orig",
		Title:    "花の塔",
		Artists:  orig.Artists,
		Album:    orig.Album,
		Duration: orig.Duration,
	}
	banzouCand := &model.Track{
		Source:   "netease",
		ID:       "ne_banzou",
		Title:    "花の塔 (伴奏)",
		Artists:  orig.Artists,
		Album:    orig.Album,
		Duration: orig.Duration,
	}
	if got := matchTrack(offVocal, []*model.Track{origCand, banzouCand}); got == nil || got.ID != "ne_banzou" {
		t.Fatalf("Off Vocal matched %+v, want ne_banzou", got)
	}
}

func TestMatchFromAlbumTracksPureTranslationAndInstIsolation(t *testing.T) {
	// Completely translated title (0 shared characters!) on the exact same single
	// that also contains an Instrumental track of identical duration:
	// the qualifier gate eliminates the Instrumental track, leaving the unique
	// vocal track at exact duration.
	tf := buildTrackFingerprint(&model.Track{
		Source:   "kugou-lite",
		ID:       "kg_trans",
		Title:    "星际穿越主题曲",
		Artists:  []model.ArtistRef{{Name: "Hans Zimmer"}},
		Album:    model.AlbumRef{Name: "Interstellar OST"},
		Duration: 126 * time.Second,
	})
	albumTracks := []*model.Track{
		{Source: "netease", ID: "t1", Title: "Dreaming of the Crash", Artists: []model.ArtistRef{{Name: "Hans Zimmer"}}, Duration: 235 * time.Second},
		{Source: "netease", ID: "t2", Title: "Cornfield Chase", Artists: []model.ArtistRef{{Name: "Hans Zimmer"}}, Duration: 126 * time.Second},
		{Source: "netease", ID: "t3", Title: "Cornfield Chase (Instrumental)", Artists: []model.ArtistRef{{Name: "Hans Zimmer"}}, Duration: 126 * time.Second},
	}
	got := matchFromAlbumTracks(tf, albumTracks, 0.95, 3)
	if len(got) != 1 || got[0].track.ID != "t2" {
		t.Fatalf("pure-translation album match = %+v, want unique vocal t2", got)
	}

	// Ambiguous album (two non-instrumental tracks within +/-5s) must return nil.
	ambiguous := []*model.Track{
		{Source: "netease", ID: "a1", Title: "Cornfield Chase", Artists: []model.ArtistRef{{Name: "Hans Zimmer"}}, Duration: 126 * time.Second},
		{Source: "netease", ID: "a2", Title: "Dust", Artists: []model.ArtistRef{{Name: "Hans Zimmer"}}, Duration: 129 * time.Second},
	}
	if bad := matchFromAlbumTracks(tf, ambiguous, 0.95, 3); len(bad) != 0 {
		t.Fatalf("expected ambiguous pure-translation duration to return nil, got %+v", bad)
	}
}

func TestExtractFallbackPhrasesFormatAgnostic(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"Tea Funk ~上海紅茶館~", "Tea Funk"},
		{"Tea Funk 悠闲的下午", "Tea Funk"},
		{"悠闲的下午 Tea Funk", "Tea Funk"},
		{"Tea Funk happy afternoon", "Tea Funk"},
		{"happy afternoon Tea Funk", "Tea Funk"},
	}
	for _, tc := range cases {
		got := extractFallbackPhrases(tc.in)
		if !slices.Contains(got, tc.want) {
			t.Errorf("extractFallbackPhrases(%q) = %v, want %q in result", tc.in, got, tc.want)
		}
	}
}

func TestThreeStageRecallFunnelAlbumLookupAndPhraseFallback(t *testing.T) {
	makePlugin := func(id, name, js string) *plugin.Source {
		t.Helper()
		dir := filepath.Join(t.TempDir(), id)
		_ = os.MkdirAll(dir, 0o755)
		manifest := `{"id":"` + id + `","name":"` + name + `","version":"1.0.0","main":"index.js"}`
		if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(manifest), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "index.js"), []byte(js), 0o644); err != nil {
			t.Fatal(err)
		}
		s, err := plugin.StartSource(dir, plugin.SourceOptions{DataRoot: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Close)
		return s
	}

	// NetEase plugin:
	// - Track search for full "Tea Funk ~上海紅茶館~" returns unrelated Touhou tracks.
	// - Album search for "Jazz Funk Vol.2 thj.quartet" returns album al_jf2 with track 26461582 ("Tea Funk").
	// - Track search for Stage-3 fallback "Tea Funk thj.quartet" also returns 26461582 (for album-less singles).
	ne := makePlugin("netease", "网易云音乐", `
export function search({ query, kind }) {
  if (kind === "albums") {
    if (query.toLowerCase().includes("jazz funk vol.2")) {
      return {
        albums: [
          { id: "al_jf2", name: "Jazz Funk Vol.2", artists: [{ name: "Thj.Quartet" }] },
        ],
      };
    }
    return { albums: [] };
  }
  if (query.includes("上海紅茶館")) {
    return {
      tracks: [
        { id: "22636730", name: "上海紅茶館 ～ Chinese Tea", artists: [{ name: "上海アリス幻樂団" }], album: { name: "東方紅魔郷" }, duration: 255000 },
      ],
    };
  }
  if (query === "Tea Funk thj.quartet") {
    return {
      tracks: [
        { id: "26461582", name: "Tea Funk", artists: [{ name: "Thj.Quartet" }], album: { name: "Jazz Funk Vol.2" }, duration: 221000 },
        { id: "26461583", name: "funk", artists: [{ name: "Thj.Quartet" }], album: { name: "Jazz Funk Vol.2" }, duration: 267000 },
      ],
    };
  }
  return { tracks: [] };
}
export function album({ id }) {
  if (id === "al_jf2") {
    return {
      album: { id: "al_jf2", name: "Jazz Funk Vol.2", artists: [{ name: "Thj.Quartet" }] },
      tracks: [
        { id: "26461582", name: "Tea Funk", artists: [{ name: "Thj.Quartet" }], album: { name: "Jazz Funk Vol.2" }, duration: 221000 },
        { id: "26461583", name: "funk", artists: [{ name: "Thj.Quartet" }], album: { name: "Jazz Funk Vol.2" }, duration: 267000 },
      ],
    };
  }
  return { album: { id }, tracks: [] };
}
export function qualities({ id }) {
  return [{ id: "lossless", size: 28000000, available: true }];
}
export function stream({ id, quality }) { return { url: "https://ne.test/" + id, type: "flac", quality }; }
`)
	kg := makePlugin("kugou-lite", "酷狗音乐 Lite", `
export function qualities({ id }) {
  return [{ id: "high", size: 8400000, available: true }];
}
export function stream({ id, quality }) { return { url: "https://kg.test/" + id, type: "mp3", quality }; }
`)
	pluginsMap := map[string]*plugin.Source{"kugou-lite": kg, "netease": ne}
	c := &Content{
		Data:     &Data{Dir: t.TempDir()},
		Plugin:   func(id string) *plugin.Source { return pluginsMap[id] },
		Sources:  func() []*plugin.Source { return []*plugin.Source{kg, ne} },
		Chosen:   func() string { return "kugou-lite" },
		AutoBest: func() bool { return true },
		Post:     func(f func()) { f() },
	}

	// Case A: Stage-2 album tracklist lookup resolves "Tea Funk ~上海紅茶館~" -> NetEase lossless FLAC.
	trAlbum := &model.Track{
		Source:   "kugou-lite",
		ID:       "kg_teafunk",
		Title:    "Tea Funk ~上海紅茶館~",
		Artists:  []model.ArtistRef{{Name: "thj.quartet"}},
		Album:    model.AlbumRef{Name: "Jazz Funk Vol.2"},
		Duration: 221 * time.Second,
	}
	if src, id, q, ok := c.ResolveBestTarget(trAlbum); !ok || src != "netease" || id != "26461582" || q != "lossless" {
		t.Fatalf("Stage-2 album recall = (%q, %q, %q, %v), want (netease, 26461582, lossless, true)", src, id, q, ok)
	}

	// Case B: Album-less single with same-script English suffix ("happy afternoon Tea Funk")
	// misses Stage 1 & skips Stage 2, then resolves via Stage-3 edge-phrase fallback!
	trNoAlbum := &model.Track{
		Source:   "kugou-lite",
		ID:       "kg_noalbum",
		Title:    "happy afternoon Tea Funk",
		Artists:  []model.ArtistRef{{Name: "thj.quartet"}},
		Duration: 221 * time.Second,
	}
	if src, id, q, ok := c.ResolveBestTarget(trNoAlbum); !ok || src != "netease" || id != "26461582" || q != "lossless" {
		t.Fatalf("Stage-3 edge-phrase recall = (%q, %q, %q, %v), want (netease, 26461582, lossless, true)", src, id, q, ok)
	}
}
