package about

import (
	"errors"
	"sync"
	"testing"
)

func TestUpdaterAutoInstallsReleaseWhenAutoCheckOn(t *testing.T) {
	var wg sync.WaitGroup
	wg.Add(1)
	installed := ""
	var postMu sync.Mutex
	u := NewUpdater("3.2.0", true)
	u.Post = func(fn func()) {
		postMu.Lock()
		defer postMu.Unlock()
		fn()
	}
	u.LatestRelease = func() (string, string, string, string, bool, error) {
		return "3.2.1", "https://example.invalid/v3.2.1", "YesPlayMusic-3.2.1-macos.zip", "https://example.invalid/pkg.zip", true, nil
	}
	u.InstallRelease = func(version, assetName, assetURL string) error {
		installed = version + ":" + assetName
		return nil
	}
	u.OnResult = func(st Status, res RebaseResult, manual bool) {
		defer wg.Done()
		if st != AutoUpdated || res.Version != "3.2.1" {
			t.Errorf("OnResult = (%v, %+v), want AutoUpdated 3.2.1", st, res)
		}
	}
	u.Check(false)
	wg.Wait()
	if installed != "3.2.1:YesPlayMusic-3.2.1-macos.zip" {
		t.Fatalf("installed = %q", installed)
	}
	if st, v := u.Status(); st != AutoUpdated || v != "3.2.1" {
		t.Fatalf("Status() = (%v, %q), want AutoUpdated 3.2.1", st, v)
	}
}

func TestUpdaterFallsBackToNewVersionWhenInstallFails(t *testing.T) {
	var postMu sync.Mutex
	done := make(chan struct{})
	u := NewUpdater("3.2.0", true)
	u.Post = func(fn func()) {
		postMu.Lock()
		defer postMu.Unlock()
		fn()
		if st, _ := u.Status(); st == NewVersion {
			select {
			case <-done:
			default:
				close(done)
			}
		}
	}
	u.LatestRelease = func() (string, string, string, string, bool, error) {
		return "3.2.1", "https://example.invalid/v3.2.1", "YesPlayMusic-3.2.1-windows-x64-portable.zip", "https://example.invalid/win.zip", true, nil
	}
	u.InstallRelease = func(version, assetName, assetURL string) error {
		return errors.New("permission denied")
	}
	u.Check(true)
	<-done
	if st, v := u.Status(); st != NewVersion || v != "3.2.1" {
		t.Fatalf("Status() = (%v, %q), want NewVersion 3.2.1", st, v)
	}
}
