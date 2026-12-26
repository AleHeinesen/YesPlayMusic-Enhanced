package platform

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"time"
)

// Repo is where this customized build is developed and released.
const Repo = "AleHeinesen/YesPlayMusic-Enhanced"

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
// and selects the package asset matching the running OS/architecture. When
// api.github.com returns HTTP 403/429 (anonymous 60/hour IP rate limit), it
// falls back to github.com's /releases/latest 302 redirect, which is not
// subject to the REST API quota.
func FetchLatestRelease(ctx context.Context, appVersion string) (ReleaseInfo, bool, error) {
	return fetchLatestReleaseFrom(
		ctx,
		"https://api.github.com/repos/"+Repo+"/releases/latest",
		"https://github.com/"+Repo+"/releases/latest",
		appVersion,
		runtime.GOOS,
		runtime.GOARCH,
	)
}

func fetchLatestReleaseFrom(ctx context.Context, endpoint, webEndpoint, appVersion, goos, goarch string) (ReleaseInfo, bool, error) {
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
		log.Printf("updater: release check %s failed: %v", endpoint, err)
		return ReleaseInfo{}, false, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return ReleaseInfo{}, false, nil
	}
	if (res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusTooManyRequests) && webEndpoint != "" {
		log.Printf("updater: GitHub API returned HTTP %d, falling back to web redirect %s", res.StatusCode, webEndpoint)
		return fetchLatestReleaseViaWeb(ctx, webEndpoint, appVersion, goos, goarch)
	}
	if res.StatusCode != http.StatusOK {
		log.Printf("updater: release check %s HTTP %d", endpoint, res.StatusCode)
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
	ver := strings.TrimPrefix(body.Tag, "v")
	log.Printf("updater: latest release %s (asset=%q)", ver, name)
	return ReleaseInfo{
		Version:   ver,
		Page:      body.Page,
		AssetName: name,
		AssetURL:  dl,
	}, true, nil
}

// fetchLatestReleaseViaWeb resolves the latest release tag from GitHub's
// /releases/latest 302 Location header without consuming api.github.com quota.
func fetchLatestReleaseViaWeb(ctx context.Context, webEndpoint, appVersion, goos, goarch string) (ReleaseInfo, bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, webEndpoint, nil)
	if err != nil {
		return ReleaseInfo{}, false, err
	}
	req.Header.Set("User-Agent", "YesPlayMusic/"+appVersion)
	client := &http.Client{
		Transport: SharedSmartTransport(),
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	res, err := client.Do(req)
	if err != nil {
		return ReleaseInfo{}, false, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return ReleaseInfo{}, false, nil
	}
	if res.StatusCode < 300 || res.StatusCode >= 400 {
		return ReleaseInfo{}, false, fmt.Errorf("HTTP %d", res.StatusCode)
	}
	loc := strings.TrimSpace(res.Header.Get("Location"))
	if loc == "" {
		return ReleaseInfo{}, false, nil
	}
	base, err := url.Parse(webEndpoint)
	if err != nil {
		return ReleaseInfo{}, false, err
	}
	target, err := base.Parse(loc)
	if err != nil {
		return ReleaseInfo{}, false, err
	}
	const marker = "/releases/tag/"
	idx := strings.Index(target.Path, marker)
	if idx < 0 {
		// Redirected to /releases when no release has been published yet.
		return ReleaseInfo{}, false, nil
	}
	tag := strings.Trim(target.Path[idx+len(marker):], "/")
	if tag == "" {
		return ReleaseInfo{}, false, nil
	}
	version := strings.TrimPrefix(tag, "v")
	assetName := expectedReleaseAssetName(version, goos, goarch)
	assetURL := ""
	if assetName != "" {
		dlPath := target.Path[:idx] + "/releases/download/" + url.PathEscape(tag) + "/" + url.PathEscape(assetName)
		dlURL := *target
		dlURL.Path = dlPath
		dlURL.RawQuery = ""
		dlURL.Fragment = ""
		assetURL = dlURL.String()
	}
	log.Printf("updater: web redirect resolved release %s (asset=%q)", version, assetName)
	return ReleaseInfo{
		Version:   version,
		Page:      target.String(),
		AssetName: assetName,
		AssetURL:  assetURL,
	}, true, nil
}

func expectedReleaseAssetName(version, goos, goarch string) string {
	switch goos {
	case "darwin":
		if goarch == "amd64" {
			return "YesPlayMusic-" + version + "-macos-x64.zip"
		}
		return "YesPlayMusic-" + version + "-macos.zip"
	case "windows":
		if goarch == "arm64" {
			return "YesPlayMusic-" + version + "-windows-arm64-portable.zip"
		}
		return "YesPlayMusic-" + version + "-windows-x64-portable.zip"
	case "linux":
		if goarch == "arm64" {
			return "YesPlayMusic-" + version + "-linux-arm64.tar.gz"
		}
		return "YesPlayMusic-" + version + "-linux-x64.tar.gz"
	default:
		return ""
	}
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
