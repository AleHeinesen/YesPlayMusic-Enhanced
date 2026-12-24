package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/qier222/YesPlayMusic/mygo/internal/app/settings"
	"github.com/qier222/YesPlayMusic/mygo/internal/platform"
	"github.com/qier222/YesPlayMusic/mygo/internal/plugin"
)

func TestMigrateLegacyPluginQualityNotifiesLiveSettings(t *testing.T) {
	tmp := t.TempDir()
	pluginDir := filepath.Join(tmp, "plugins", "kugou")
	dataRoot := filepath.Join(tmp, "plugin-data")
	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"id":"kugou","name":"Kugou","main":"index.js","qualities":[{"id":"high","label":"320k"},{"id":"viper_tape","label":"Master"}]}`
	if err := os.WriteFile(filepath.Join(pluginDir, "plugin.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "index.js"), []byte(`export function stream() { return { url: "https://example.com/a.mp3" }; }`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := plugin.SaveSettings(dataRoot, "kugou", map[string]string{"quality": "viper_tape"}); err != nil {
		t.Fatal(err)
	}
	src, err := plugin.StartSource(pluginDir, plugin.SourceOptions{DataRoot: dataRoot})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(src.Close)

	prefs := settings.New(platform.NewPrefsFile(tmp))
	t.Cleanup(prefs.Flush)
	live := settings.NewLive(prefs)

	got := migrateLegacyQuality(live, src)
	if got != "viper_tape" || live.StreamQuality("kugou") != "viper_tape" {
		t.Fatalf("migrated = %q, live = %q, want viper_tape", got, live.StreamQuality("kugou"))
	}

	// Must not overwrite an already-chosen StreamQuality.
	live.SetStreamQuality("kugou", "high")
	if again := migrateLegacyQuality(live, src); again != "high" || live.StreamQuality("kugou") != "high" {
		t.Fatalf("overwrote user preference: again=%q live=%q", again, live.StreamQuality("kugou"))
	}
}
