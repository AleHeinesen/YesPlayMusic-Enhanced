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
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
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
	if info.AssetURL == "" {
		return errors.New("no release package for this platform")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}

	// On Windows, installs under Program Files are not writable without UAC.
	// Switch to the Inno Setup installer and launch it with ShellExecute "runas"
	// instead of downloading portable.zip and failing on permission denied.
	if runtime.GOOS == "windows" {
		lower := strings.ToLower(info.AssetName)
		if strings.HasSuffix(lower, ".exe") || !dirWritable(filepath.Dir(exe)) {
			setupName, setupURL, ok := windowsSetupAssetFor(info.AssetName, info.AssetURL)
			if !ok {
				return fmt.Errorf("install directory %s is not writable and no setup.exe asset is available", filepath.Dir(exe))
			}
			setupPath := filepath.Join(os.TempDir(), filepath.Base(setupName))
			if err := downloadFile(ctx, setupURL, appVersion, setupPath); err != nil {
				_ = os.Remove(setupPath)
				return err
			}
			return launchWindowsInstaller(setupPath)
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
	if err := downloadFile(ctx, info.AssetURL, appVersion, archivePath); err != nil {
		return err
	}

	lower := strings.ToLower(info.AssetName)
	switch runtime.GOOS {
	case "darwin":
		if !strings.HasSuffix(lower, ".zip") {
			return fmt.Errorf("unsupported macOS release asset %q", info.AssetName)
		}
		extractDir := filepath.Join(work, "extracted")
		if err := extractZip(archivePath, extractDir); err != nil {
			return err
		}
		return installMacBundleOrBinary(extractDir, exe)
	case "windows":
		if strings.HasSuffix(lower, ".zip") {
			extractDir := filepath.Join(work, "extracted")
			if err := extractZip(archivePath, extractDir); err != nil {
				return err
			}
			return installWindowsPortable(extractDir, exe)
		}
		return fmt.Errorf("unsupported Windows release asset %q", info.AssetName)
	default:
		if !strings.HasSuffix(lower, ".tar.gz") && !strings.HasSuffix(lower, ".tgz") {
			return fmt.Errorf("unsupported Linux release asset %q", info.AssetName)
		}
		extractDir := filepath.Join(work, "extracted")
		if err := extractTarGz(archivePath, extractDir); err != nil {
			return err
		}
		return installLinuxBinary(extractDir, exe)
	}
}

func downloadFile(ctx context.Context, rawURL, appVersion, dst string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "YesPlayMusic/"+appVersion)
	client := &http.Client{Transport: SharedSmartTransport()}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("download HTTP %d", res.StatusCode)
	}
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, io.LimitReader(res.Body, maxReleaseAssetBytes))
	cerr := f.Close()
	if err != nil {
		return err
	}
	return cerr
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

// RelaunchApp spawns a fresh instance of the currently installed app so an
// updated binary takes effect immediately.
func RelaunchApp() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	if runtime.GOOS == "darwin" {
		macDir := filepath.Dir(exe)
		contentsDir := filepath.Dir(macDir)
		bundleDir := filepath.Dir(contentsDir)
		if filepath.Base(macDir) == "MacOS" && filepath.Base(contentsDir) == "Contents" && strings.HasSuffix(bundleDir, ".app") {
			cmd := exec.Command("/bin/sh", "-c", `sleep 0.4; open -n "$1"`, "ypm-relaunch", bundleDir)
			return cmd.Start()
		}
	}
	return exec.Command(exe).Start()
}
