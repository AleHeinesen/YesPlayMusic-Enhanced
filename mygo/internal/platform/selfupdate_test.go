package platform

import (
	"archive/zip"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestSelectReleaseAssetMatchesEveryPlatform(t *testing.T) {
	assets := []releaseAsset{
		{Name: "YesPlayMusic-3.2.1-macos.zip", DownloadURL: "https://dl/mac-arm64.zip"},
		{Name: "YesPlayMusic-3.2.1-macos-x64.zip", DownloadURL: "https://dl/mac-x64.zip"},
		{Name: "YesPlayMusic-3.2.1-windows-x64-portable.zip", DownloadURL: "https://dl/win-x64.zip"},
		{Name: "YesPlayMusic-3.2.1-windows-x64-setup.exe", DownloadURL: "https://dl/win-x64.exe"},
		{Name: "YesPlayMusic-3.2.1-windows-arm64-portable.zip", DownloadURL: "https://dl/win-arm64.zip"},
		{Name: "YesPlayMusic-3.2.1-linux-x64.tar.gz", DownloadURL: "https://dl/linux-x64.tar.gz"},
		{Name: "YesPlayMusic-3.2.1-linux-arm64.tar.gz", DownloadURL: "https://dl/linux-arm64.tar.gz"},
	}
	cases := []struct {
		goos, goarch, wantURL string
	}{
		{"darwin", "arm64", "https://dl/mac-arm64.zip"},
		{"darwin", "amd64", "https://dl/mac-x64.zip"},
		{"windows", "amd64", "https://dl/win-x64.zip"},
		{"windows", "arm64", "https://dl/win-arm64.zip"},
		{"linux", "amd64", "https://dl/linux-x64.tar.gz"},
		{"linux", "arm64", "https://dl/linux-arm64.tar.gz"},
	}
	for _, tc := range cases {
		_, got := selectReleaseAsset(tc.goos, tc.goarch, assets)
		if got != tc.wantURL {
			t.Errorf("selectReleaseAsset(%s/%s) = %q, want %q", tc.goos, tc.goarch, got, tc.wantURL)
		}
	}
}

func TestFetchLatestReleaseFromAndExtractZip(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"tag_name": "v3.2.1",
			"html_url": "https://github.com/AleHeinesen/YesPlayMusic-Enhanced/releases/tag/v3.2.1",
			"assets": [
				{"name": "YesPlayMusic-3.2.1-windows-x64-portable.zip", "browser_download_url": "https://dl/win.zip"}
			]
		}`))
	}))
	defer srv.Close()

	info, found, err := fetchLatestReleaseFrom(context.Background(), srv.URL, "", "3.2.0", "windows", "amd64")
	if err != nil || !found {
		t.Fatalf("fetchLatestReleaseFrom: found=%v err=%v", found, err)
	}
	if info.Version != "3.2.1" || info.AssetURL != "https://dl/win.zip" {
		t.Fatalf("unexpected info: %+v", info)
	}

	// When api.github.com returns 403 rate limit, fall back to github.com 302 redirect.
	rateLimited := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer rateLimited.Close()
	var webSrv *httptest.Server
	webSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/AleHeinesen/YesPlayMusic-Enhanced/releases/latest":
			w.Header().Set("Location", webSrv.URL+"/AleHeinesen/YesPlayMusic-Enhanced/releases/tag/v3.2.5")
			w.WriteHeader(http.StatusFound)
		case "/AleHeinesen/Empty/releases/latest":
			w.Header().Set("Location", webSrv.URL+"/AleHeinesen/Empty/releases")
			w.WriteHeader(http.StatusFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer webSrv.Close()

	fb, found, err := fetchLatestReleaseFrom(context.Background(), rateLimited.URL, webSrv.URL+"/AleHeinesen/YesPlayMusic-Enhanced/releases/latest", "3.2.0", "darwin", "arm64")
	if err != nil || !found {
		t.Fatalf("302 fallback: found=%v err=%v", found, err)
	}
	wantDL := webSrv.URL + "/AleHeinesen/YesPlayMusic-Enhanced/releases/download/v3.2.5/YesPlayMusic-3.2.5-macos.zip"
	if fb.Version != "3.2.5" || fb.AssetURL != wantDL {
		t.Fatalf("302 fallback got %+v, want version=3.2.5 asset=%q", fb, wantDL)
	}
	_, foundEmpty, err := fetchLatestReleaseFrom(context.Background(), rateLimited.URL, webSrv.URL+"/AleHeinesen/Empty/releases/latest", "3.2.0", "darwin", "arm64")
	if err != nil || foundEmpty {
		t.Fatalf("empty repo 302 fallback: found=%v err=%v, want false/nil", foundEmpty, err)
	}

	// Verify zip extraction and Windows portable swap logic.
	tmp := t.TempDir()
	zipPath := filepath.Join(tmp, "win.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("YesPlayMusic-3.2.1-windows-x64/YesPlayMusic.exe")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte("new-exe-bytes"))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	extractDir := filepath.Join(tmp, "out")
	if err := extractZip(zipPath, extractDir); err != nil {
		t.Fatal(err)
	}
	targetExe := filepath.Join(tmp, "YesPlayMusic.exe")
	if err := os.WriteFile(targetExe, []byte("old-exe"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := installWindowsPortable(extractDir, targetExe); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(targetExe)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "new-exe-bytes" {
		t.Fatalf("installed exe = %q, want new-exe-bytes", got)
	}

	// Verify Windows portable.zip -> setup.exe derivation for Program Files UAC upgrades.
	sName, sURL, ok := windowsSetupAssetFor(
		"YesPlayMusic-3.2.2-windows-x64-portable.zip",
		"https://github.com/AleHeinesen/YesPlayMusic-Enhanced/releases/download/v3.2.2/YesPlayMusic-3.2.2-windows-x64-portable.zip",
	)
	if !ok || sName != "YesPlayMusic-3.2.2-windows-x64-setup.exe" ||
		sURL != "https://github.com/AleHeinesen/YesPlayMusic-Enhanced/releases/download/v3.2.2/YesPlayMusic-3.2.2-windows-x64-setup.exe" {
		t.Fatalf("windowsSetupAssetFor = (%q, %q, %v)", sName, sURL, ok)
	}
}

func TestCleanExecutablePathAndMacBundleDir(t *testing.T) {
	if got := cleanExecutablePath("/usr/local/bin/YesPlayMusic (deleted)"); got != "/usr/local/bin/YesPlayMusic" {
		t.Fatalf("clean deleted = %q", got)
	}
	if got := cleanExecutablePath(`C:\Apps\YesPlayMusic.exe.old`); got != `C:\Apps\YesPlayMusic.exe` {
		t.Fatalf("clean .old = %q", got)
	}
	if got := macAppBundleDir("/Applications/YesPlayMusic.app/Contents/MacOS/YesPlayMusic"); got != "/Applications/YesPlayMusic.app" {
		t.Fatalf("macAppBundleDir = %q", got)
	}
	if got := macAppBundleDir("/usr/local/bin/YesPlayMusic"); got != "" {
		t.Fatalf("non-bundle macAppBundleDir = %q, want empty", got)
	}
}
