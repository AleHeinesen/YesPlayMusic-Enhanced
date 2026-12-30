package online

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	trackmatch "github.com/AleHeinesen/music-track-match/reference/go"
	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

// Remove each expected native recording from both search and album pages.
// Leave other editions, neighboring cues and the misleading preview in place.
func TestMissingEditionRecall(t *testing.T) {
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join("..", "..", "testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	data, js := read("editions.json"), read("edition_source.js")
	routes := []struct{ id, provider string }{{"kugou-lite", ""}, {"netease", ""}, {"multisource", "qq"}, {"multisource", "netease"}}
	var sources [4]*plugin.Source
	var tracks [4][9]*model.Track
	for i, r := range routes {
		s := startStatsTestPlugin(t, r.id, fmt.Sprintf("const source=%q, data=%s;\n%s", r.id, data, js))
		sources[i] = s
		if r.provider != "" {
			if err := s.SetSetting("searchMode", r.provider); err != nil {
				t.Fatal(err)
			}
		}
		for n := range 9 {
			id := fmt.Sprintf("fixture-%d", n)
			if r.provider != "" {
				id = r.provider + ":" + id
			}
			d, err := s.Playlist(id)
			if err != nil || d == nil || len(d.Rows) != 1 || d.Rows[0].Track == nil {
				t.Fatalf("fixture %d/%d: %v", i, n, err)
			}
			tracks[i][n] = d.Rows[0].Track
		}
	}
	for i, from := range routes {
		for j, to := range routes {
			if i == j {
				continue
			}
			for n, x := range tracks[i] {
				t.Run(fmt.Sprintf("%s/%s/%d", from.id+from.provider, to.id+to.provider, n+55), func(t *testing.T) {
					dst := sources[j]
					y := tracks[j][n]
					if err := dst.SetSetting("omit", strings.Split(y.ID, "|")[0]); err != nil {
						t.Fatal(err)
					}
					defer func() {
						if err := dst.SetSetting("omit", ""); err != nil {
							t.Error(err)
						}
					}()
					c := &Content{Data: &Data{Dir: t.TempDir()}, Plugin: func(id string) *plugin.Source {
						if id == from.id {
							return sources[i]
						}
						return dst
					}}
					rows, err := c.recall(t.Context(), dst, x, to.provider, trackmatch.RecallOptions{
						ReturnAlternatives: true, Verify: func(trackmatch.Candidate) (bool, error) { return true, nil },
					})
					if err != nil {
						t.Fatal(err)
					}
					for _, row := range rows {
						if row.score.evidence.Confident || referencesSong(y, row.track) {
							t.Errorf("substituted %q (%s)", row.track.Title, row.score.evidence.Path)
						}
					}
					// Two wrappers around the same catalog may forward the exact ID.
					list := "list"
					if to.provider != "" {
						list = to.provider + ":" + list
					}
					tr, err := c.catalogSong(dst, list, x)
					if referencesSong(x, y) {
						if err != nil || tr == nil || tr.ID != y.ID {
							t.Fatalf("native ID changed: %v", err)
						}
					} else if tr != nil || !errors.Is(err, ErrPlaylistVersion) {
						t.Fatalf("unsafe catalog resolution: %v, %v", tr, err)
					}
				})
			}
		}
	}
}
