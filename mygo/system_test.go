package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestTheCachesAreWhereTheUserChose(t *testing.T) {
	if got := cacheRoot("  ", "/def"); got != "/def" {
		t.Errorf("no choice: %q", got)
	}
	if got := cacheRoot("/mine/./caches/", "/def"); got != "/mine/caches" {
		t.Errorf("chosen: %q", got)
	}
	if !sameDir(`/A/b/`, `/a/B`, true) || sameDir(`/A/b`, `/a/B`, false) || !sameDir("/a/b/", "/a/b", false) {
		t.Error("folders compared wrong")
	}
}

// scripts/package.sh reads the version from system.go with sed; this keeps
// the line it looks for, so the packages and the app agree.
func TestThePackagesTakeTheAppsVersion(t *testing.T) {
	src, err := os.ReadFile("system.go")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^const appVersion = "(.*)"$`).FindSubmatch(src)
	if m == nil || string(m[1]) != appVersion {
		t.Fatalf("package.sh would read %q, the app says %q", m, appVersion)
	}
	if !regexp.MustCompile(`^\d+\.\d+\.\d+$`).MatchString(appVersion) {
		t.Errorf("version %q is not major.minor.patch", appVersion)
	}
	script, err := os.ReadFile("scripts/package.sh")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(script), `s/^const appVersion = "\(.*\)"$/\1/p`) {
		t.Error("package.sh no longer reads appVersion from system.go")
	}
}

func TestAcquireSingleInstanceLockRetriesOnRelaunch(t *testing.T) {
	// Normal launch does not retry when another instance holds the lock.
	calls := 0
	if acquireSingleInstanceLock(nil, 200*time.Millisecond, 5*time.Millisecond, func() bool {
		calls++
		return false
	}) {
		t.Fatal("normal launch should fail immediately")
	}
	if calls != 1 {
		t.Fatalf("normal launch called tryLock %d times, want 1", calls)
	}

	// Relaunch waits until the exiting instance releases the lock.
	calls = 0
	if !acquireSingleInstanceLock([]string{"--relaunch"}, 500*time.Millisecond, 5*time.Millisecond, func() bool {
		calls++
		return calls >= 4
	}) {
		t.Fatal("relaunch should succeed once lock is released")
	}
	if calls != 4 {
		t.Fatalf("relaunch called tryLock %d times, want 4", calls)
	}
}
