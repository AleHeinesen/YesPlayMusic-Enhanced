// Package platform holds what the app keeps on disk besides music, and where.
package platform

import (
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// dirName is the app's folder in the system's data folder when not running
// in portable mode.
var dirName = "YesPlayMusic-go-dev"

// UseReleaseDirs makes UserDirs the released app's, apart from a build's.
func UseReleaseDirs() { dirName = "YesPlayMusic-go" }

// Dirs are the folders of the app. All data, plugins, plugin-data, backups,
// logs and caches live under a single Data root so nothing is scattered across
// hidden OS directories.
type Dirs struct {
	Home    string
	Data    string // single root for settings, library, plugins, backups, logs, cache
	Cache   string // filepath.Join(Data, "cache")
	Default string // the default root if the user resets a custom choice
	Custom  bool   // whether Data was explicitly chosen by the user
}

func pointerFilePath() (string, error) {
	config, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(config, dirName, "data_root.txt"), nil
}

// CheckDirWritable verifies that dir exists (or can be created) and accepts
// creating and removing a file, surfacing OS permission errors cleanly.
func CheckDirWritable(dir string) error {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return errors.New("empty directory")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".ypm-write-check-*")
	if err != nil {
		return err
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return nil
}

// IsPortableCandidate reports whether exeDir is a user-owned install folder
// suitable for keeping a self-contained "data" directory alongside the binary.
func IsPortableCandidate(exeDir string) bool {
	exeDir = filepath.Clean(strings.TrimSpace(exeDir))
	if exeDir == "" || exeDir == "." {
		return false
	}
	low := strings.ToLower(filepath.ToSlash(exeDir))
	// Reject temporary build/test directories (go run / go test).
	if tmp := strings.ToLower(filepath.ToSlash(filepath.Clean(os.TempDir()))); tmp != "" && strings.HasPrefix(low, tmp) {
		return false
	}
	if strings.Contains(low, "/go-build") || strings.Contains(low, "/var/folders/") || strings.Contains(low, "/t/go-build") {
		return false
	}
	switch runtime.GOOS {
	case "darwin":
		// macOS .app bundles and /Applications are signed/TCC-protected.
		if strings.Contains(low, ".app/contents/") || strings.HasPrefix(low, "/applications") ||
			strings.HasPrefix(low, "/system/") || strings.HasPrefix(low, "/usr/") {
			return false
		}
		return false // on macOS default to ~/Library/Application Support unless user picks a folder
	case "windows":
		if strings.Contains(low, "/program files/") || strings.HasSuffix(low, "/program files") ||
			strings.Contains(low, "/program files (x86)/") || strings.Contains(low, "/windows/") {
			return false
		}
		return true
	default:
		if strings.HasPrefix(low, "/usr/") || strings.HasPrefix(low, "/opt/") || strings.HasPrefix(low, "/bin") || strings.HasPrefix(low, "/sbin") {
			return false
		}
		return true
	}
}

func sameCleanPath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// DefaultDataRoot returns the default single data root (portable <exeDir>/data
// when installed in a user-writable folder, otherwise <UserConfigDir>/<dirName>).
func DefaultDataRoot() (string, error) {
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		if IsPortableCandidate(exeDir) {
			cand := filepath.Join(exeDir, "data")
			if CheckDirWritable(cand) == nil {
				return cand, nil
			}
		}
	}
	config, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(config, dirName), nil
}

// UserDirs returns the consolidated folders of the app for the user running it.
func UserDirs() (Dirs, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Dirs{}, err
	}
	defRoot, err := DefaultDataRoot()
	if err != nil {
		return Dirs{}, err
	}
	dataRoot := defRoot
	custom := false
	if ptr, err := pointerFilePath(); err == nil {
		if raw, err := os.ReadFile(ptr); err == nil {
			if chosen := strings.TrimSpace(string(raw)); chosen != "" {
				chosen = filepath.Clean(chosen)
				if CheckDirWritable(chosen) == nil {
					dataRoot = chosen
					custom = !sameCleanPath(chosen, defRoot)
				}
			}
		}
	}
	return Dirs{
		Home:    home,
		Data:    dataRoot,
		Cache:   filepath.Join(dataRoot, "cache"),
		Default: defRoot,
		Custom:  custom,
	}, nil
}

// SetCustomDataRoot validates write permissions on toDir, migrates persistent
// app data from fromDir to toDir, and records toDir as the active data root
// for subsequent launches. Passing toDir == "" resets to the default root.
func SetCustomDataRoot(fromDir, toDir string) (string, error) {
	defRoot, err := DefaultDataRoot()
	if err != nil {
		return "", err
	}
	ptr, err := pointerFilePath()
	if err != nil {
		return "", err
	}
	target := strings.TrimSpace(toDir)
	reset := target == "" || sameCleanPath(target, defRoot)
	if reset {
		target = defRoot
	} else {
		target = filepath.Clean(target)
	}
	if err := CheckDirWritable(target); err != nil {
		log.Printf("dirs: target %s not writable: %v", target, err)
		return "", err
	}
	if fromDir != "" && !sameCleanPath(fromDir, target) {
		log.Printf("dirs: migrating data %s -> %s", fromDir, target)
		if err := copyPersistentData(fromDir, target); err != nil {
			log.Printf("dirs: migration %s -> %s failed: %v", fromDir, target, err)
			return "", err
		}
	}
	if reset {
		if err := os.Remove(ptr); err != nil && !os.IsNotExist(err) {
			return "", err
		}
		log.Printf("dirs: reset data root to default %s", defRoot)
		return defRoot, nil
	}
	if err := os.MkdirAll(filepath.Dir(ptr), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(ptr, []byte(target+"\n"), 0o644); err != nil {
		return "", err
	}
	log.Printf("dirs: set custom data root -> %s", target)
	return target, nil
}

var persistentNames = []string{
	"prefs.json",
	"library.json",
	"searches.json",
	"session.json",
	"plugins",
	"plugin-data",
	"backups",
}

func copyPersistentData(fromDir, toDir string) error {
	for _, name := range persistentNames {
		src := filepath.Join(fromDir, name)
		info, err := os.Stat(src)
		if err != nil {
			continue
		}
		dst := filepath.Join(toDir, name)
		if info.IsDir() {
			if err := copyDirRecursive(src, dst); err != nil {
				return err
			}
		} else {
			if err := copyFileContents(src, dst, info.Mode()); err != nil {
				return err
			}
		}
	}
	return nil
}

func copyDirRecursive(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		return copyFileContents(path, target, info.Mode())
	})
}

func copyFileContents(src, dst string, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode.Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
