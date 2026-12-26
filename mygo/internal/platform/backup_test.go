package platform

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
)

func TestBackupFormatAndChangeRecord(t *testing.T) {
	dir := t.TempDir()
	mgr := NewBackupManager(dir)
	tracks := []*model.Track{
		{Title: "晴天", Artists: []model.ArtistRef{{Name: "周杰伦"}}, Album: model.AlbumRef{Name: "叶惠美"}},
		{Title: "夜曲", Artists: []model.ArtistRef{{Name: "周杰伦"}}},
	}
	path, err := mgr.RecordChange("delete", "kugou-lite", "123", "ACG", "deleted playlist", tracks, DefaultBackupMaxBytes)
	if err != nil {
		t.Fatalf("RecordChange: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if !strings.Contains(text, "晴天 - 周杰伦 - 叶惠美") {
		t.Fatalf("missing formatted track line in %q", text)
	}
	if !strings.Contains(text, "夜曲 - 周杰伦\n") {
		t.Fatalf("missing albumless track line in %q", text)
	}
}

func TestBackupPeriodicAndCombinedByteSizeCap(t *testing.T) {
	dir := t.TempDir()
	mgr := NewBackupManager(dir)
	now := time.Now()
	if !mgr.ShouldRunPeriodic(24, now) {
		t.Fatal("expected first periodic backup to be due")
	}
	if mgr.ShouldRunPeriodic(0, now) {
		t.Fatal("interval 0 must disable periodic backup")
	}

	// Write several files totaling > 1000 bytes, with a 600-byte cap.
	var tracks []*model.Track
	for i := 0; i < 15; i++ {
		tracks = append(tracks, &model.Track{
			Title:   "Long Song Title For Size Testing",
			Artists: []model.ArtistRef{{Name: "Artist Name"}},
			Album:   model.AlbumRef{Name: "Album Name"},
		})
	}
	for i := 0; i < 4; i++ {
		_, err := mgr.RecordChange("remove", "netease", "1", "List", "removed", tracks, 10<<20)
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Millisecond)
	}
	_, err := mgr.WriteSnapshot([]BackupPlaylist{{Source: "netease", ID: "1", Name: "List", Tracks: tracks}}, 10<<20)
	if err != nil {
		t.Fatal(err)
	}
	if mgr.ShouldRunPeriodic(24, time.Now()) {
		t.Fatal("expected periodic backup NOT due immediately after snapshot")
	}
	if !mgr.ShouldRunPeriodic(24, time.Now().Add(25*time.Hour)) {
		t.Fatal("expected periodic backup due after 25 hours")
	}

	before := mgr.Status()
	if before.FileCount != 5 {
		t.Fatalf("expected 5 backup files before cap, got %d", before.FileCount)
	}
	// Cap at 1500 bytes (smaller than 5 files, larger than 1 file).
	mgr.EnforceSizeCap(1500)
	after := mgr.Status()
	if after.TotalBytes > 1500 {
		t.Fatalf("expected total bytes <= 1500, got %d", after.TotalBytes)
	}
	if after.FileCount >= before.FileCount || after.FileCount < 1 {
		t.Fatalf("expected oldest files pruned while keeping >=1, before=%d after=%d", before.FileCount, after.FileCount)
	}
}
