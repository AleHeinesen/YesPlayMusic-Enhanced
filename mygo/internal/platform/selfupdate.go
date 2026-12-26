package platform

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/model"
)

const maxReleaseAssetBytes = 256 << 20

// CleanupOldBinary removes any leftover .old executable left behind after a
// Windows self-update swap. Safe to call on every startup on all platforms.
func CleanupOldBinary() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	_ = os.Remove(exe + ".old")
}

// replaceExecutable replaces targetExe with stage, handling Windows' lock on
// running executables by renaming the running binary aside to .old first.
func replaceExecutable(stage, targetExe string) error {
	if runtime.GOOS != "windows" {
		return os.Rename(stage, targetExe)
	}
	oldPath := targetExe + ".old"
	_ = os.Remove(oldPath)
	if err := os.Rename(targetExe, oldPath); err != nil {
		return err
	}
	if err := os.Rename(stage, targetExe); err != nil {
		_ = os.Rename(oldPath, targetExe)
		return err
	}
	return nil
}

// dirWritable reports whether the current process can create files in dir.
func dirWritable(dir string) bool {
	f, err := os.CreateTemp(dir, ".ypm-write-test-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}

// windowsSetupAssetFor derives the matching Inno Setup installer name and URL
// from a Windows portable zip asset (e.g. -windows-x64-portable.zip ->
// -windows-x64-setup.exe) so installs under C:\Program Files can self-update
// via UAC elevation instead of failing with Access Denied.
func windowsSetupAssetFor(name, rawURL string) (setupName, setupURL string, ok bool) {
	lowerName := strings.ToLower(name)
	if strings.HasSuffix(lowerName, "-setup.exe") {
		return name, rawURL, true
	}
	const suffix = "-portable.zip"
	if !strings.HasSuffix(lowerName, suffix) {
		return "", "", false
	}
	setupName = name[:len(name)-len(suffix)] + "-setup.exe"
	idx := strings.LastIndex(strings.ToLower(rawURL), suffix)
	if idx < 0 {
		return "", "", false
	}
	setupURL = rawURL[:idx] + "-setup.exe" + rawURL[idx+len(suffix):]
	return setupName, setupURL, true
}

// DownloadAndInstallRelease downloads a GitHub release package for the current
// OS/architecture and installs it in place without requiring git or go.
func DownloadAndInstallRelease(ctx context.Context, info ReleaseInfo, appVersion string) error {
	return DownloadAndInstallReleaseWithProgress(ctx, info, appVersion, nil)
}

var startupExePath = captureStartupExe()

func captureStartupExe() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		return resolved
	}
	return exe
}

func cleanExecutablePath(exe string) string {
	exe = strings.TrimSuffix(exe, " (deleted)")
	exe = strings.TrimSuffix(exe, ".old")
	return exe
}

func currentExecutablePath() (string, error) {
	if startupExePath != "" {
		return cleanExecutablePath(startupExePath), nil
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return cleanExecutablePath(exe), nil
}

// DownloadAndInstallReleaseWithProgress downloads a GitHub release package,
// reporting live download progress and throughput to onProgress, then installs
// it in place.
func DownloadAndInstallReleaseWithProgress(ctx context.Context, info ReleaseInfo, appVersion string, onProgress func(model.DownloadProgress)) error {
	if info.AssetURL == "" {
		return errors.New("no release package for this platform")
	}
	exe, err := currentExecutablePath()
	if err != nil {
		return err
	}

	// On Windows, installs under Program Files are not writable without UAC.
	// Switch to the Inno Setup installer and launch it with ShellExecute "runas"
	// instead of downloading portable.zip and failing on permission denied.
	if runtime.GOOS == "windows" {
		lower := strings.ToLower(info.AssetName)
		writable := dirWritable(filepath.Dir(exe))
		if strings.HasSuffix(lower, ".exe") || !writable {
			setupName, setupURL, ok := windowsSetupAssetFor(info.AssetName, info.AssetURL)
			if !ok {
				return fmt.Errorf("install directory %s is not writable and no setup.exe asset is available", filepath.Dir(exe))
			}
			log.Printf("updater: windows UAC installer path (dirWritable=%v, asset=%s)", writable, setupName)
			setupPath := filepath.Join(os.TempDir(), filepath.Base(setupName))
			if err := downloadFile(ctx, setupURL, appVersion, setupPath, onProgress); err != nil {
				_ = os.Remove(setupPath)
				return err
			}
			if onProgress != nil {
				onProgress(model.DownloadProgress{Done: true})
			}
			if err := launchWindowsInstaller(setupPath); err != nil {
				log.Printf("updater: launch Windows installer %s failed: %v", setupPath, err)
				return err
			}
			log.Printf("updater: launched Windows installer %s", setupPath)
			return nil
		}
	}

	work, err := os.MkdirTemp("", "ypm-selfupdate-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)

	archivePath := filepath.Join(work, filepath.Base(info.AssetName))
	if archivePath == work || archivePath == filepath.Join(work, ".") {
		archivePath = filepath.Join(work, "release.pkg")
	}
	if err := downloadFile(ctx, info.AssetURL, appVersion, archivePath, onProgress); err != nil {
		return err
	}
	if onProgress != nil {
		onProgress(model.DownloadProgress{Done: true})
	}

	lower := strings.ToLower(info.AssetName)
	switch runtime.GOOS {
	case "darwin":
		if !strings.HasSuffix(lower, ".zip") {
			return fmt.Errorf("unsupported macOS release asset %q", info.AssetName)
		}
		extractDir := filepath.Join(work, "extracted")
		if err := extractZip(archivePath, extractDir); err != nil {
			log.Printf("updater: extract macOS zip failed: %v", err)
			return err
		}
		err = installMacBundleOrBinary(extractDir, exe)
		if err != nil {
			log.Printf("updater: install macOS bundle failed: %v", err)
		} else {
			log.Printf("updater: installed macOS release %s into %s", info.Version, exe)
		}
		return err
	case "windows":
		if strings.HasSuffix(lower, ".zip") {
			extractDir := filepath.Join(work, "extracted")
			if err := extractZip(archivePath, extractDir); err != nil {
				log.Printf("updater: extract Windows zip failed: %v", err)
				return err
			}
			err = installWindowsPortable(extractDir, exe)
			if err != nil {
				log.Printf("updater: install Windows portable failed: %v", err)
			} else {
				log.Printf("updater: installed Windows portable release %s into %s", info.Version, exe)
			}
			return err
		}
		return fmt.Errorf("unsupported Windows release asset %q", info.AssetName)
	default:
		if !strings.HasSuffix(lower, ".tar.gz") && !strings.HasSuffix(lower, ".tgz") {
			return fmt.Errorf("unsupported Linux release asset %q", info.AssetName)
		}
		extractDir := filepath.Join(work, "extracted")
		if err := extractTarGz(archivePath, extractDir); err != nil {
			log.Printf("updater: extract Linux tar.gz failed: %v", err)
			return err
		}
		err = installLinuxBinary(extractDir, exe)
		if err != nil {
			log.Printf("updater: install Linux binary failed: %v", err)
		} else {
			log.Printf("updater: installed Linux release %s into %s", info.Version, exe)
		}
		return err
	}
}

func downloadFile(ctx context.Context, rawURL, appVersion, dst string, onProgress func(model.DownloadProgress)) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	start := time.Now()
	log.Printf("updater: download start url=%s", rawURL)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "YesPlayMusic/"+appVersion)
	client := &http.Client{Transport: SharedSmartTransport()}
	res, err := client.Do(req)
	if err != nil {
		log.Printf("updater: download request failed after %s: %v", time.Since(start).Round(time.Millisecond), err)
		return err
	}
	defer res.Body.Close()
	finalHost := ""
	if res.Request != nil && res.Request.URL != nil {
		finalHost = res.Request.URL.Host
	}
	if res.StatusCode != http.StatusOK {
		log.Printf("updater: download HTTP %d (host=%s)", res.StatusCode, finalHost)
		return fmt.Errorf("download HTTP %d", res.StatusCode)
	}
	total := res.ContentLength
	log.Printf("updater: download connected host=%s contentLength=%d (in %s)", finalHost, total, time.Since(start).Round(time.Millisecond))
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	var downloaded int64
	buf := make([]byte, 32<<10)
	reader := io.LimitReader(res.Body, maxReleaseAssetBytes)
	lastTick := start
	var lastBytes int64
	var smoothedSpeed float64
	if onProgress != nil {
		onProgress(model.DownloadProgress{Downloaded: 0, Total: total})
	}
	for {
		n, rerr := reader.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				_ = f.Close()
				return werr
			}
			downloaded += int64(n)
			now := time.Now()
			if dt := now.Sub(lastTick); dt >= 150*time.Millisecond {
				inst := float64(downloaded-lastBytes) / dt.Seconds()
				if smoothedSpeed == 0 {
					smoothedSpeed = inst
				} else {
					smoothedSpeed = smoothedSpeed*0.65 + inst*0.35
				}
				lastTick = now
				lastBytes = downloaded
				if onProgress != nil {
					onProgress(model.DownloadProgress{
						Downloaded:  downloaded,
						Total:       total,
						BytesPerSec: smoothedSpeed,
					})
				}
			}
		}
		if rerr != nil {
			if errors.Is(rerr, io.EOF) {
				break
			}
			_ = f.Close()
			log.Printf("updater: download interrupted at %d/%d bytes after %s: %v", downloaded, total, time.Since(start).Round(time.Millisecond), rerr)
			return rerr
		}
	}
	if cerr := f.Close(); cerr != nil {
		return cerr
	}
	elapsed := time.Since(start)
	avgSpeed := float64(downloaded) / max(elapsed.Seconds(), 0.001)
	log.Printf("updater: download complete host=%s bytes=%d elapsed=%s avg=%s", finalHost, downloaded, elapsed.Round(time.Millisecond), model.FormatSpeed(avgSpeed))
	if onProgress != nil {
		onProgress(model.DownloadProgress{
			Downloaded:  downloaded,
			Total:       total,
			BytesPerSec: avgSpeed,
		})
	}
	return nil
}

func installMacBundleOrBinary(extractDir, runningExe string) error {
	var appSrc string
	_ = filepath.WalkDir(extractDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && strings.HasSuffix(d.Name(), ".app") {
			appSrc = path
			return fs.SkipAll
		}
		return nil
	})
	if appSrc == "" {
		return errors.New("no .app bundle found in release archive")
	}
	macDir := filepath.Dir(runningExe)
	contentsDir := filepath.Dir(macDir)
	bundleDir := filepath.Dir(contentsDir)
	if filepath.Base(macDir) == "MacOS" && filepath.Base(contentsDir) == "Contents" && strings.HasSuffix(bundleDir, ".app") {
		parent := filepath.Dir(bundleDir)
		staged := filepath.Join(parent, "."+filepath.Base(bundleDir)+".new")
		backup := filepath.Join(parent, "."+filepath.Base(bundleDir)+".old")
		_ = os.RemoveAll(staged)
		_ = os.RemoveAll(backup)
		if err := copyTree(appSrc, staged); err != nil {
			_ = os.RemoveAll(staged)
			return err
		}
		_ = exec.Command("xattr", "-dr", "com.apple.quarantine", staged).Run()
		if err := os.Rename(bundleDir, backup); err != nil {
			_ = os.RemoveAll(staged)
			return err
		}
		if err := os.Rename(staged, bundleDir); err != nil {
			_ = os.Rename(backup, bundleDir)
			_ = os.RemoveAll(staged)
			return err
		}
		_ = os.RemoveAll(backup)
		return nil
	}
	// Standalone binary outside a .app bundle: swap the binary directly.
	binSrc := filepath.Join(appSrc, "Contents", "MacOS", "YesPlayMusic")
	return copyAndSwapExe(binSrc, runningExe)
}

func installWindowsPortable(extractDir, runningExe string) error {
	var exeSrc string
	_ = filepath.WalkDir(extractDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() && strings.EqualFold(d.Name(), "YesPlayMusic.exe") {
			exeSrc = path
			return fs.SkipAll
		}
		return nil
	})
	if exeSrc == "" {
		return errors.New("YesPlayMusic.exe not found in release archive")
	}
	if err := copyAndSwapExe(exeSrc, runningExe); err != nil {
		return err
	}
	// Best-effort copy of any companion DLLs beside the executable (e.g. libmpv-2.dll).
	srcDir := filepath.Dir(exeSrc)
	dstDir := filepath.Dir(runningExe)
	entries, _ := os.ReadDir(srcDir)
	for _, e := range entries {
		if e.IsDir() || strings.EqualFold(e.Name(), "YesPlayMusic.exe") {
			continue
		}
		if strings.HasSuffix(strings.ToLower(e.Name()), ".dll") {
			dst := filepath.Join(dstDir, e.Name())
			if _, err := os.Stat(dst); errors.Is(err, os.ErrNotExist) {
				_ = copyFileMode(filepath.Join(srcDir, e.Name()), dst, 0o644)
			}
		}
	}
	return nil
}

func installLinuxBinary(extractDir, runningExe string) error {
	var binSrc string
	_ = filepath.WalkDir(extractDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() && (d.Name() == "YesPlayMusic" || d.Name() == "yesplaymusic") {
			binSrc = path
			return fs.SkipAll
		}
		return nil
	})
	if binSrc == "" {
		return errors.New("YesPlayMusic binary not found in release archive")
	}
	return copyAndSwapExe(binSrc, runningExe)
}

func copyAndSwapExe(src, dst string) error {
	stage := dst + ".new"
	_ = os.Remove(stage)
	if err := copyFileMode(src, stage, 0o755); err != nil {
		_ = os.Remove(stage)
		return err
	}
	if err := replaceExecutable(stage, dst); err != nil {
		_ = os.Remove(stage)
		return err
	}
	return nil
}

func extractZip(src, dst string) error {
	r, err := zip.OpenReader(src)
	if err != nil {
		return err
	}
	defer r.Close()
	cleanDst := filepath.Clean(dst) + string(os.PathSeparator)
	for _, f := range r.File {
		target := filepath.Join(dst, f.Name)
		if !strings.HasPrefix(filepath.Clean(target)+string(os.PathSeparator), cleanDst) && filepath.Clean(target) != filepath.Clean(dst) {
			return fmt.Errorf("unsafe zip entry %q", f.Name)
		}
		mode := f.Mode()
		if mode&os.ModeSymlink != 0 {
			rc, err := f.Open()
			if err != nil {
				return err
			}
			linkBytes, err := io.ReadAll(io.LimitReader(rc, 4096))
			rc.Close()
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			_ = os.Remove(target)
			if err := os.Symlink(string(linkBytes), target); err != nil {
				return err
			}
			continue
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		perm := mode.Perm()
		if perm == 0 {
			perm = 0o644
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
		if err != nil {
			rc.Close()
			return err
		}
		_, err = io.Copy(out, io.LimitReader(rc, maxReleaseAssetBytes))
		cerr := out.Close()
		rc.Close()
		if err != nil {
			return err
		}
		if cerr != nil {
			return cerr
		}
	}
	return nil
}

func extractTarGz(src, dst string) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	cleanDst := filepath.Clean(dst) + string(os.PathSeparator)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		target := filepath.Join(dst, hdr.Name)
		if !strings.HasPrefix(filepath.Clean(target)+string(os.PathSeparator), cleanDst) && filepath.Clean(target) != filepath.Clean(dst) {
			return fmt.Errorf("unsafe tar entry %q", hdr.Name)
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeSymlink:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			_ = os.Remove(target)
			if err := os.Symlink(hdr.Linkname, target); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			perm := fs.FileMode(hdr.Mode).Perm()
			if perm == 0 {
				perm = 0o644
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
			if err != nil {
				return err
			}
			_, err = io.Copy(out, io.LimitReader(tr, maxReleaseAssetBytes))
			cerr := out.Close()
			if err != nil {
				return err
			}
			if cerr != nil {
				return cerr
			}
		}
	}
}

func copyTree(src, dst string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.Mode()&os.ModeSymlink != 0 {
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			return os.Symlink(link, target)
		}
		if info.IsDir() {
			return os.MkdirAll(target, info.Mode().Perm()|0o755)
		}
		return copyFileMode(path, target, info.Mode().Perm())
	})
}

func copyFileMode(src, dst string, perm fs.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if perm == 0 {
		perm = 0o644
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	cerr := out.Close()
	if err != nil {
		return err
	}
	return cerr
}

// macAppBundleDir returns the enclosing *.app directory if exe lives at
// <bundle>.app/Contents/MacOS/<bin>, or "" otherwise.
func macAppBundleDir(exe string) string {
	macDir := filepath.Dir(exe)
	contentsDir := filepath.Dir(macDir)
	bundleDir := filepath.Dir(contentsDir)
	if filepath.Base(macDir) == "MacOS" && filepath.Base(contentsDir) == "Contents" && strings.HasSuffix(bundleDir, ".app") {
		return bundleDir
	}
	return ""
}

// RelaunchApp schedules a detached fresh instance of the currently installed
// app to start once this process exits, avoiding single-instance lock races on
// Windows, macOS, and Linux.
func RelaunchApp() error {
	exe, err := currentExecutablePath()
	if err != nil {
		return err
	}
	pid := os.Getpid()
	log.Printf("updater: scheduling relaunch exe=%s after pid=%d exits", exe, pid)
	return relaunchAfterExit(exe, pid)
}
