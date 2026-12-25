package platform

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"runtime"
	"strings"
	"time"
)

// Repo is where this customized build is developed and released.
const Repo = "AleHeinesen/YesPlayMusic"

// ReleaseInfo describes the latest published GitHub release and the matching
// package asset for the current OS and CPU architecture.
type ReleaseInfo struct {
	Version   string
	Page      string
	AssetName string
	AssetURL  string
}

type releaseAsset struct {
	Name        string `json:"name"`
	DownloadURL string `json:"browser_download_url"`
}

// FetchLatestRelease queries GitHub for the latest published release of Repo
// and selects the package asset matching the running OS/architecture.
func FetchLatestRelease(ctx context.Context, appVersion string) (ReleaseInfo, bool, error) {
	return fetchLatestReleaseFrom(ctx, "https://api.github.com/repos/"+Repo+"/releases/latest", appVersion, runtime.GOOS, runtime.GOARCH)
}

func fetchLatestReleaseFrom(ctx context.Context, endpoint, appVersion, goos, goarch string) (ReleaseInfo, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return ReleaseInfo{}, false, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "YesPlayMusic/"+appVersion)
	client := &http.Client{Transport: SharedSmartTransport()}
	res, err := client.Do(req)
	if err != nil {
		return ReleaseInfo{}, false, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return ReleaseInfo{}, false, nil
	}
	if res.StatusCode != http.StatusOK {
		return ReleaseInfo{}, false, fmt.Errorf("HTTP %d", res.StatusCode)
	}
	var body struct {
		Tag    string         `json:"tag_name"`
		Page   string         `json:"html_url"`
		Assets []releaseAsset `json:"assets"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(nil, res.Body, 2<<20)).Decode(&body); err != nil {
		return ReleaseInfo{}, false, err
	}
	if body.Tag == "" {
		return ReleaseInfo{}, false, nil
	}
	if body.Page == "" {
		body.Page = "https://github.com/" + Repo + "/releases"
	}
	name, dl := selectReleaseAsset(goos, goarch, body.Assets)
	return ReleaseInfo{
		Version:   strings.TrimPrefix(body.Tag, "v"),
		Page:      body.Page,
		AssetName: name,
		AssetURL:  dl,
	}, true, nil
}

// selectReleaseAsset picks the best self-updatable package asset for goos/goarch.
func selectReleaseAsset(goos, goarch string, assets []releaseAsset) (name, url string) {
	find := func(match func(lower string) bool) (string, string, bool) {
		for _, a := range assets {
			if a.DownloadURL == "" {
				continue
			}
			if match(strings.ToLower(a.Name)) {
				return a.Name, a.DownloadURL, true
			}
		}
		return "", "", false
	}
	switch goos {
	case "darwin":
		if goarch == "amd64" {
			if n, u, ok := find(func(s string) bool { return strings.HasSuffix(s, "-macos-x64.zip") }); ok {
				return n, u
			}
		} else {
			if n, u, ok := find(func(s string) bool { return strings.HasSuffix(s, "-macos.zip") && !strings.Contains(s, "-x64") }); ok {
				return n, u
			}
		}
	case "windows":
		archTag := "x64"
		if goarch == "arm64" {
			archTag = "arm64"
		}
		if n, u, ok := find(func(s string) bool { return strings.HasSuffix(s, "-windows-"+archTag+"-portable.zip") }); ok {
			return n, u
		}
		if n, u, ok := find(func(s string) bool { return strings.HasSuffix(s, "-windows-"+archTag+"-setup.exe") }); ok {
			return n, u
		}
	case "linux":
		archTag := "x64"
		if goarch == "arm64" {
			archTag = "arm64"
		}
		if n, u, ok := find(func(s string) bool { return strings.HasSuffix(s, "-linux-"+archTag+".tar.gz") }); ok {
			return n, u
		}
	}
	return "", ""
}

// LatestRelease asks GitHub for the latest release: its version without the
// v, and its page; found is false where there is none yet.
func LatestRelease(ctx context.Context, appVersion string) (version, page string, found bool, err error) {
	info, ok, err := FetchLatestRelease(ctx, appVersion)
	if err != nil || !ok {
		return "", "", ok, err
	}
	return info.Version, info.Page, true, nil
}
