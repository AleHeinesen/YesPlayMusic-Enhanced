package plugin

import (
	"github.com/qier222/YesPlayMusic/mygo/internal/model"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPluginCacheStoreReadWriteLogAndTrim(t *testing.T) {
	dir := t.TempDir()
	dataDir := filepath.Join(t.TempDir(), "plugin-data", "demo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	script := `
export function run() {
  host.cache.write("meta.json", JSON.stringify({ ok: true }));
  host.cache.appendLog("diagnostics", "hello log\n");
  return {
    cacheDir: host.cacheDir,
    meta: host.cache.readText("meta.json"),
  };
}
export function clearCache() {
  host.cache.clear();
  return { cleared: true };
}
`
	if err := os.WriteFile(filepath.Join(dir, "index.js"), []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	m := &Manifest{Info: model.SourceInfo{ID: "demo", Name: "Demo"}, Main: "index.js"}
	grew := 0
	limit := int64(2048)
	rt, err := Start(Options{
		Manifest:    m,
		Dir:         dir,
		DataDir:     dataDir,
		CacheLimit:  &limit,
		OnCacheGrow: func() { grew++ },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	if _, err := rt.Load(); err != nil {
		t.Fatal(err)
	}
	raw, err := rt.Call("run", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `\"ok\":true`) || !strings.Contains(string(raw), `plugin-data/demo/cache`) {
		t.Fatalf("unexpected run result: %s", string(raw))
	}
	if grew < 2 {
		t.Fatalf("expected OnCacheGrow >= 2, got %d", grew)
	}
	if PluginCacheSize(dataDir) == 0 {
		t.Fatal("expected non-zero plugin cache size")
	}
	// User data stays completely separate from cache/.
	if err := os.WriteFile(filepath.Join(dataDir, "settings.json"), []byte(`{"a":"1"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if PluginUserDataSize(dataDir) == 0 {
		t.Fatal("expected non-zero user data size")
	}

	// Clearing cache leaves user data intact.
	if _, err := rt.Call("clearCache", nil); err != nil {
		t.Fatal(err)
	}
	if PluginCacheSize(dataDir) != 0 {
		t.Fatalf("expected 0 cache size after clearCache, got %d", PluginCacheSize(dataDir))
	}
	if PluginUserDataSize(dataDir) == 0 {
		t.Fatal("expected user data preserved after clearCache")
	}
}

func TestPluginDailyLogRotationRetentionAndTrim(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "plugin-data", "demo")
	day1 := time.Date(2026, 12, 23, 10, 0, 0, 0, time.Local)
	day5 := time.Date(2026, 12, 27, 10, 0, 0, 0, time.Local)

	// Write a log on Dec 23 and backdate its mtime to Dec 23.
	if err := AppendPluginLog(dataDir, "diagnostics", "old-day\n", day1); err != nil {
		t.Fatal(err)
	}
	active := filepath.Join(PluginLogsDir(dataDir), "diagnostics.log")
	if err := os.Chtimes(active, day1, day1); err != nil {
		t.Fatal(err)
	}
	// Add a Dec 25 archive that should survive 3-day retention on Dec 27.
	recentArchive := filepath.Join(PluginLogsDir(dataDir), "diagnostics-2026-12-25.log")
	if err := os.WriteFile(recentArchive, []byte("recent\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Appending on Dec 27 archives Dec 23 -> diagnostics-2026-12-23.log and prunes it (>3 days old).
	if err := AppendPluginLog(dataDir, "diagnostics", "today\n", day5); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(PluginLogsDir(dataDir), "diagnostics-2026-12-23.log")); !os.IsNotExist(err) {
		t.Fatalf("expected 4-day-old plugin log archive pruned, err=%v", err)
	}
	if _, err := os.Stat(recentArchive); err != nil {
		t.Fatalf("expected 2-day-old archive kept: %v", err)
	}
	b, err := os.ReadFile(active)
	if err != nil || string(b) != "today\n" {
		t.Fatalf("unexpected active log: %q err=%v", string(b), err)
	}

	// TrimPluginCache evicts oldest non-active files first while keeping active log if possible.
	oldCache := filepath.Join(PluginCacheDir(dataDir), "old.json")
	if err := os.WriteFile(oldCache, []byte(strings.Repeat("a", 2000)), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(oldCache, day1, day1)
	if freed := TrimPluginCache(PluginCacheDir(dataDir), 500); freed < 2000 {
		t.Fatalf("expected old cache evicted, freed=%d", freed)
	}
	if _, err := os.Stat(oldCache); !os.IsNotExist(err) {
		t.Fatal("expected old.json removed by TrimPluginCache")
	}
	if _, err := os.Stat(active); err != nil {
		t.Fatalf("expected active log preserved when evicting old cache is sufficient: %v", err)
	}
}
