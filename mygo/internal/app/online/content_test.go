package online

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

func TestSavingAnAlbumReadsItAgain(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "s")
	files := map[string]string{
		"plugin.json": `{"id":"s","name":"S","version":"1.0.0","main":"index.js"}`,
		"index.js": `export function saveAlbum({ id, on }) {
  if (id === "bad") throw Object.assign(new Error("no"), { code: "unavailable" });
  return null;
}`,
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s, err := plugin.StartSource(dir, plugin.SourceOptions{DataRoot: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	d := &Data{Dir: t.TempDir()}
	keep(t, d, "s@guest/zh-CN/album/1", "s@guest/zh-CN/album/bad")
	done := make(chan error, 1)
	c := &Content{Data: d, Plugin: func(string) *plugin.Source { return s }, Post: func(f func()) { f() }}

	c.SaveAlbum("s", "bad", true, func(err error) { done <- err })
	if err := <-done; err == nil {
		t.Error("a failed save was told as done")
	}
	if !kept(d, "s@guest/zh-CN/album/bad") {
		t.Error("a failed save dropped the album")
	}
	c.SaveAlbum("s", "1", true, func(err error) { done <- err })
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if kept(d, "s@guest/zh-CN/album/1") {
		t.Error("the album saved is still kept as it was")
	}
}

func TestTrackQualitiesMergesManifestDefaults(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "q")
	files := map[string]string{
		"plugin.json": `{
			"id": "q", "name": "Q", "version": "1.0.0", "main": "index.js",
			"qualities": [
				{"id": "high", "label": "极高 320k", "shortLabel": "320k", "description": "320 kbps", "group": "音质", "default": true},
				{"id": "lossless", "label": "无损 FLAC", "shortLabel": "无损", "description": "FLAC", "group": "音质"},
				{"id": "hires", "label": "Hi-Res", "shortLabel": "Hi-Res", "group": "音质"}
			]
		}`,
		"index.js": `
let calls = 0;
export function qualities({ id }) {
  calls++;
  if (calls > 1) throw new Error("expected cache hit");
  return [
    { id: "lossless", size: 30000000, bitRate: 960000 },
    { id: "hires", available: false, reason: "VIP" },
    { id: "custom" }
  ];
}
`,
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s, err := plugin.StartSource(dir, plugin.SourceOptions{DataRoot: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)

	c := &Content{Data: &Data{Dir: t.TempDir()}, Plugin: func(string) *plugin.Source { return s }, Post: func(f func()) { f() }}
	if srcQ := c.SourceQualities("q"); len(srcQ) != 3 || srcQ[0].ID != "high" || !srcQ[0].Default {
		t.Fatalf("SourceQualities = %+v", srcQ)
	}
	tr := &model.Track{Source: "q", ID: "t1"}
	run := func() ([]model.QualityOption, error) {
		ch := make(chan struct {
			opts []model.QualityOption
			err  error
		}, 1)
		c.TrackQualities(tr, func(opts []model.QualityOption, err error) {
			ch <- struct {
				opts []model.QualityOption
				err  error
			}{opts, err}
		})
		res := <-ch
		return res.opts, res.err
	}
	opts, err := run()
	if err != nil {
		t.Fatal(err)
	}
	if len(opts) != 3 {
		t.Fatalf("len = %d: %+v", len(opts), opts)
	}
	if opts[0].ID != "lossless" || opts[0].Label != "无损 FLAC" || opts[0].ShortLabel != "无损" ||
		opts[0].Description != "FLAC" || opts[0].Group != "音质" || opts[0].Size != 30000000 || opts[0].BitRate != 960000 {
		t.Errorf("opts[0] = %+v", opts[0])
	}
	if opts[1].ID != "hires" || opts[1].Label != "Hi-Res" || opts[1].Group != "音质" || !opts[1].Unavailable || opts[1].Reason != "VIP" {
		t.Errorf("opts[1] = %+v", opts[1])
	}
	if opts[2].ID != "custom" || opts[2].Label != "custom" || opts[2].ShortLabel != "custom" {
		t.Errorf("opts[2] = %+v", opts[2])
	}
	// Second call must hit memory cache (JS throws if called twice).
	if opts2, err := run(); err != nil || len(opts2) != 3 {
		t.Fatalf("cached call failed: %+v, %v", opts2, err)
	}
}

func TestTrackQualitiesFallsBackOnError(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "qerr")
	files := map[string]string{
		"plugin.json": `{"id":"qerr","name":"QErr","version":"1.0.0","main":"index.js","qualities":[{"id":"high","label":"极高"}]}`,
		"index.js":    `export function qualities() { throw new Error("boom"); }`,
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s, err := plugin.StartSource(dir, plugin.SourceOptions{DataRoot: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)

	c := &Content{Data: &Data{Dir: t.TempDir()}, Plugin: func(string) *plugin.Source { return s }, Post: func(f func()) { f() }}
	ch := make(chan error, 1)
	var got []model.QualityOption
	c.TrackQualities(&model.Track{Source: "qerr", ID: "t1"}, func(opts []model.QualityOption, err error) {
		got = opts
		ch <- err
	})
	if err := <-ch; err == nil {
		t.Fatal("expected error from failing qualities op")
	}
	if len(got) != 1 || got[0].ID != "high" {
		t.Fatalf("expected static manifest fallback on error, got %+v", got)
	}
}
