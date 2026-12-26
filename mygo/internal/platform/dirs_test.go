package platform

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCheckDirWritableAndCopyPersistentData(t *testing.T) {
	from := t.TempDir()
	to := filepath.Join(t.TempDir(), "custom-root")

	if err := CheckDirWritable(to); err != nil {
		t.Fatalf("CheckDirWritable(%q): %v", to, err)
	}
	if err := os.WriteFile(filepath.Join(from, "prefs.json"), []byte(`{"volume":0.5}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(from, "plugin-data", "netease"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(from, "plugin-data", "netease", "storage.json"), []byte(`{"ok":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(from, "cache"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(from, "cache", "tmp.bin"), []byte("transient"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := copyPersistentData(from, to); err != nil {
		t.Fatalf("copyPersistentData: %v", err)
	}
	if _, err := os.Stat(filepath.Join(to, "prefs.json")); err != nil {
		t.Fatalf("prefs.json not migrated: %v", err)
	}
	if _, err := os.Stat(filepath.Join(to, "plugin-data", "netease", "storage.json")); err != nil {
		t.Fatalf("plugin-data not migrated: %v", err)
	}
	if _, err := os.Stat(filepath.Join(to, "cache", "tmp.bin")); !os.IsNotExist(err) {
		t.Fatalf("transient cache should not be copied during data migration")
	}
}

func TestUserDirsConsolidatesCacheUnderData(t *testing.T) {
	dirs, err := UserDirs()
	if err != nil {
		t.Fatalf("UserDirs: %v", err)
	}
	if dirs.Cache != filepath.Join(dirs.Data, "cache") {
		t.Fatalf("Cache = %q, want %q", dirs.Cache, filepath.Join(dirs.Data, "cache"))
	}
}
