package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/app/online"
	"github.com/qier222/YesPlayMusic/mygo/internal/app/plugins"
	"github.com/qier222/YesPlayMusic/mygo/internal/app/settings"
	"github.com/qier222/YesPlayMusic/mygo/internal/cache"
	"github.com/qier222/YesPlayMusic/mygo/internal/platform"
)

func TestBudgetEvictsArchivesBeforeTodaysPluginLog(t *testing.T) {
	root := t.TempDir()
	logs := filepath.Join(root, "logs")
	pluginDir := filepath.Join(root, "plugin-data")
	m := plugins.New(plugins.Options{DataRoot: pluginDir})
	app, err := platform.OpenLog(logs)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	space := cache.NewSpace(cache.NewAudio(root), cache.NewThumbs(root), 1000)
	data := &online.Data{Dir: filepath.Join(root, "requests")}
	prefs := settings.New(platform.NewPrefsFile(root))
	caches(func(f func()) { f() }, space, cache.NewColors(root), data, app, m, nil, nil, prefs, root)
	old := time.Now().AddDate(0, 0, -2)
	oldFile := filepath.Join(logs, "app-"+old.Format("2006-01-02")+".log")
	if err := os.WriteFile(oldFile, make([]byte, 500), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(oldFile, old, old); err != nil {
		t.Fatal(err)
	}
	active := filepath.Join(pluginDir, "demo", "cache", "logs", "diagnostics.log")
	if err := os.MkdirAll(filepath.Dir(active), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(active, make([]byte, 501), 0600); err != nil {
		t.Fatal(err)
	}
	space.Trim()
	if cache.Size(active) != 501 || cache.Size(oldFile) != 0 {
		t.Fatal("older archive must go first")
	}
}

func TestBudgetProtectsRecentLogWithFreshImage(t *testing.T) {
	root := t.TempDir()
	app, err := platform.OpenLog(filepath.Join(root, "logs"))
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	space := cache.NewSpace(cache.NewAudio(root), cache.NewThumbs(root), 1000)
	data := &online.Data{Dir: filepath.Join(root, "requests")}
	prefs := settings.New(platform.NewPrefsFile(root))
	caches(func(f func()) { f() }, space, cache.NewColors(root), data, app, nil, nil, nil, prefs, root)
	image := filepath.Join(root, "images", "00000000000000000000000000000000")
	if err := os.MkdirAll(filepath.Dir(image), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(image, make([]byte, 950), 0600); err != nil {
		t.Fatal(err)
	}
	data.Put("fixture/request", online.PolicyHome, "discard")
	app.Line("I", "new")
	before := app.Size()
	space.Trim()
	if data.Size() != 0 || app.Size() != before || space.Thumbs.Size()+space.Others() > 1000 {
		t.Fatalf("requests=%d log=%d (was %d)", data.Size(), app.Size(), before)
	}
	app.Line("I", "latest")
	space.Trim()
	if app.Size() == 0 || space.Thumbs.Size()+space.Others() > 1000 {
		t.Fatalf("log tail should fill remaining space, got %d", app.Size())
	}
}
