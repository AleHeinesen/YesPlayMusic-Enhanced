package online

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

const originalTestLRC = "[00:01]テスト一！\n[00:03]テスト二\n[00:05]テスト三\n[00:07]テスト四\n[00:09]テスト一！"
const otherTestLRC = "[00:01.8]テスト 一\n[00:03.9]テスト二\n[00:05.8]テスト三\n[00:07.8]テスト四\n[00:09.8]テスト一"
const translatedTestLRC = "[00:01.8]一\n[00:03.9]二\n[00:05.8]三\n[00:07.8]四\n[00:09.8]末"

func TestFillTimedTranslations(t *testing.T) {
	for _, mode := range []string{"offset", "only-one", "ambiguous", "ambiguous-base", "too-late", "unrelated", "untimed", "empty", "repeated", "different-line", "different-time", "partial", "out-of-order", "conflicting"} {
		t.Run(mode, func(t *testing.T) {
			base := model.ParseLyrics(originalTestLRC, "")
			base.Lines[0].Words = []model.LyricWord{{Start: time.Second, Text: "テスト一！"}}
			base.Lines[1].Translation = "自带"
			alt := model.ParseLyrics(otherTestLRC, translatedTestLRC)
			want := []string{"一", "自带", "三", "四", "末"}
			switch mode {
			case "ambiguous":
				alt.Lines = slices.Insert(alt.Lines, 1, model.LyricLine{Text: "テスト一", Start: 2 * time.Second, Translation: "错"})
				want[0] = ""
			case "ambiguous-base":
				base.Lines = slices.Insert(base.Lines, 1, model.LyricLine{Text: "テスト一", Start: 1200 * time.Millisecond})
				want = slices.Insert(want, 1, "")
				want[0] = ""
			case "only-one":
				alt.Lines = alt.Lines[:1]
				want = nil
			case "too-late":
				for i := range alt.Lines {
					alt.Lines[i].Start += 3 * time.Second
				}
				want = nil
			case "unrelated":
				for i := range alt.Lines {
					alt.Lines[i].Text = fmt.Sprintf("Other %d", i)
				}
				want = nil
			case "untimed":
				alt.Untimed = true
				want = nil
			case "empty":
				alt = nil
				want = nil
			case "repeated":
				for i := range alt.Lines {
					base.Lines[i].Text = "テスト一"
					alt.Lines[i].Text = "テスト一"
				}
				want = nil
			case "different-line":
				alt.Lines[4].Text = "テスト五"
				want[4] = ""
			case "different-time":
				alt.Lines[4].Start += time.Second
				want[4] = ""
			case "partial":
				alt.Lines[3].Translation = ""
				want[3] = ""
			case "out-of-order":
				alt.Lines[2], alt.Lines[3] = alt.Lines[3], alt.Lines[2]
				want = nil
			case "conflicting":
				alt.Lines[2].Text = "ほかの曲"
				alt.Lines[3].Text = "ほかの詞"
				want = nil
			}
			before := slices.Clone(base.Lines)
			got := fillTranslations(base, alt)
			if !reflect.DeepEqual(base.Lines, before) {
				t.Fatal("mutated cached lyrics")
			}
			if want == nil {
				if got != base {
					t.Fatal("accepted weak or mismatched lyrics")
				}
				return
			}
			for i, s := range want {
				before[i].Translation = s
			}
			if got == nil || got.LRC != base.LRC || !reflect.DeepEqual(got.Lines, before) {
				t.Fatalf("wrong alignment: %+v", got)
			}
		})
	}
}

func TestTranslationRequiresVerifiedRecording(t *testing.T) {
	for _, mode := range []string{"confirmed", "cached", "approximate", "ambiguous", "hidden", "manual-approximate", "cancel", "complete", "local", "credits", "chinese", "partial", "failed"} {
		t.Run(mode, func(t *testing.T) {
			name := "Night Signal"
			if mode == "approximate" {
				name += " (Live)"
			}
			js := fmt.Sprintf(`
 let calls=0, searches=0
 export function search({kind}) {
  searches++
  if (%q==="failed")throw Error("timeout")
  const row={id:"dest1",name:%q,artists:[{name:"Nova"}],album:{id:"1",name:"Lights"},duration:180000}
  return {partial:%q==="partial",tracks:%q==="ambiguous"?[row,{...row,id:"dest2",album:{id:"2",name:"Lights"}}]:[row]}
 }
 export function lyrics({id}) {calls++;return id==="dest1"?{lrc:%q,translation:%q}:{}}
 export function stream(){}
 export function counts(){return [searches,calls]}
 `, mode, name, mode, mode, otherTestLRC, translatedTestLRC)
			src := startStatsTestPlugin(t, "dest", js)
			c := matchingContent(t, src)
			x := matchingTarget("Night Signal")
			base := model.ParseLyrics(originalTestLRC, "")
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			switch mode {
			case "cached":
				var m MatchMeta
				m.TrackID = "dest1"
				m.Evidence.Confident = true
				c.Data.Put(c.identityKey(src.ID(), x), identityPolicy, matchBox{Candidates: []MatchMeta{m}})
			case "manual-approximate":
				c.TrackOverride = func(string) (model.TrackSourceChoice, bool) {
					return model.TrackSourceChoice{Source: "dest", ID: "dest1", Quality: "high", Approximate: true}, true
				}
			case "hidden":
				if err := src.SetSetting("hideLyricTranslation", "true"); err != nil {
					t.Fatal(err)
				}
			case "cancel":
				cancel()
			case "complete":
				base = model.ParseLyrics(otherTestLRC, translatedTestLRC)
			case "local":
				x.Source = model.SourceLocal
			case "credits":
				base = model.ParseLyrics("[00:01]Producer: Example\n[00:03]Mix: Example\n[00:05]Lyrics: Example\n[00:07]中文测试", "")
			case "chinese":
				base = model.ParseLyrics("[00:01]测试一\n[00:03]测试二\n[00:05]测试三", "")
			}
			got := c.TranslateLyrics(ctx, x, base)
			if mode == "confirmed" || mode == "cached" {
				if got == base || got.Lines[4].Translation != "末" {
					t.Fatalf("expected verified donor, got %+v", got)
				}
				if again := c.TranslateLyrics(ctx, x, base); again.Lines[4].Translation != "末" {
					t.Fatal("cache lost translation")
				}
			} else if got != base {
				t.Fatal("enriched wrong lyrics")
			}
			raw, err := src.Invoke("counts", map[string]any{})
			if err != nil {
				t.Fatal(err)
			}
			calls := raw.([]any)
			switch mode {
			case "cached", "confirmed":
				if calls[1] != float64(1) || mode == "cached" && calls[0] != float64(0) {
					t.Fatalf("missed cache %v", calls)
				}
			case "failed", "approximate", "ambiguous", "partial":
				if calls[1] != float64(0) {
					t.Fatalf("read unverified lyrics %v", calls)
				}
			default:
				if calls[0] != float64(0) || calls[1] != float64(0) {
					t.Fatalf("unnecessary request %v", calls)
				}
			}
		})
	}
}

func TestLyricsCacheRespectsTranslationSetting(t *testing.T) {
	s := startStatsTestPlugin(t, "base", `export function lyrics(){return {lrc:"[00:01]テスト一",translation:host.setting("hideLyricTranslation")==="true"?"":"[00:01]测试一"}}`)
	c := &Content{Data: &Data{Dir: t.TempDir()}, Plugin: func(string) *plugin.Source { return s }}
	song := matchingTarget("Night Signal")
	if got := c.Lyrics(song); got == nil || got.Lines[0].Translation == "" {
		t.Fatal(got)
	}
	if err := s.SetSetting("hideLyricTranslation", "true"); err != nil {
		t.Fatal(err)
	}
	if got := c.Lyrics(song); got == nil || got.Lines[0].Translation != "" {
		t.Fatal(got)
	}
}
