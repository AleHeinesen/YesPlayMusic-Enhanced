package plugin

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSourceChorusParsesSortsAndDeduplicates(t *testing.T) {
	dir := t.TempDir()
	manifest := `{"id":"test.chorus","name":"Chorus Test","version":"1.0.0","main":"index.js","api":1}`
	js := `
export function chorus({ id }) {
  if (id === 'arr') {
    return [
      { startTime: 180000, endTime: 220000 },
      { startTime: 84500, endTime: 142300 },
      { startTime: 85000, endTime: 143000 },
    ];
  }
  return { chorus: [{ start_time: 60000, end_time: 95000 }] };
}
`
	if err := os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.js"), []byte(js), 0o644); err != nil {
		t.Fatal(err)
	}
	src, err := StartSource(dir, SourceOptions{DataRoot: t.TempDir(), Language: "zh-CN"})
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	if !src.Can(OpChorus) {
		t.Fatal("expected src.Can(OpChorus) == true")
	}
	segs, err := src.Chorus("arr")
	if err != nil {
		t.Fatal(err)
	}
	if len(segs) != 2 {
		t.Fatalf("len(segs) = %d, want 2: %+v", len(segs), segs)
	}
	if segs[0].Start != 84500*time.Millisecond || segs[0].End != 143000*time.Millisecond {
		t.Fatalf("segs[0] = %+v, want 84.5s..143s", segs[0])
	}
	if segs[1].Start != 180*time.Second || segs[1].End != 220*time.Second {
		t.Fatalf("segs[1] = %+v, want 180s..220s", segs[1])
	}
	segs2, err := src.Chorus("obj")
	if err != nil {
		t.Fatal(err)
	}
	if len(segs2) != 1 || segs2[0].Start != 60*time.Second || segs2[0].End != 95*time.Second {
		t.Fatalf("segs2 = %+v, want 60s..95s", segs2)
	}
}
