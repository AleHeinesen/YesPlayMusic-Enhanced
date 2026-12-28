package plugin

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/logstore"
)

// PluginLogRetentionDays is how many past days of archived daily plugin logs
// are kept before automatic pruning.
const PluginLogRetentionDays = logstore.RetentionDays

// Coordinate file replacement, log rotation, clearing and reclamation.
var cacheMu sync.Mutex

// DefaultPluginCacheLimit is the default per-plugin cache cap (200 MB).
// Setting a plugin's limit to 0 disables the per-plugin cap so it is bounded
// only by the app's unified cache limit.
const DefaultPluginCacheLimit int64 = 200 << 20

// PluginCacheDir is the unified cache directory inside a plugin's data folder
// (plugin-data/<id>/cache). All plugin caches and logs live here so they stay
// strictly separate from user config/credentials/scripts and can be measured,
// capped, and cleared uniformly.
func PluginCacheDir(dataDir string) string {
	if dataDir == "" {
		return ""
	}
	return filepath.Join(dataDir, "cache")
}

// PluginLogsDir is where a plugin's daily logs live (plugin-data/<id>/cache/logs).
func PluginLogsDir(dataDir string) string {
	if dataDir == "" {
		return ""
	}
	return filepath.Join(dataDir, "cache", "logs")
}

// PluginCacheSize returns total regular-file bytes under plugin-data/<id>/cache.
func PluginCacheSize(dataDir string) int64 {
	return dirBytes(PluginCacheDir(dataDir), "")
}

// PluginUserDataSize returns total regular-file bytes under plugin-data/<id>
// excluding the cache/ subdirectory (i.e. settings.json, storage.json, files/).
func PluginUserDataSize(dataDir string) int64 {
	if dataDir == "" {
		return 0
	}
	return dirBytes(dataDir, PluginCacheDir(dataDir))
}

func dirBytes(root, skipDir string) int64 {
	if root == "" {
		return 0
	}
	var total int64
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if skipDir != "" && d.IsDir() && p == skipDir {
			return filepath.SkipDir
		}
		if d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil && info.Mode().IsRegular() {
			total += info.Size()
		}
		return nil
	})
	return total
}

// ClearPluginCacheDir removes everything inside plugin-data/<id>/cache.
func ClearPluginCacheDir(dataDir string) error {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	dir := PluginCacheDir(dataDir)
	if dir == "" {
		return nil
	}
	st, err := os.Lstat(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !st.IsDir() {
		return hostError("cache: expected a directory")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var firstErr error
	for _, e := range entries {
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// PrunePluginLogs deletes archived daily plugin logs older than PluginLogRetentionDays.
func PrunePluginLogs(dataDir string, now time.Time) {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	logsDir := PluginLogsDir(dataDir)
	if logsDir == "" {
		return
	}
	for _, path := range []string{PluginCacheDir(dataDir), logsDir} {
		if st, err := os.Lstat(path); err != nil || !st.IsDir() {
			return
		}
	}
	pruneDailyPluginLogs(logsDir, now, PluginLogRetentionDays)
}

func pruneDailyPluginLogs(dir string, now time.Time, retentionDays int) {
	if retentionDays <= 0 {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	cutoffDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).AddDate(0, 0, -retentionDays)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		day, dated := logstore.ArchiveDate(e.Name(), now.Location())
		if !dated {
			if !strings.HasSuffix(e.Name(), ".log") {
				continue
			}
			st, err := e.Info()
			if err != nil || !st.Mode().IsRegular() {
				continue
			}
			day = st.ModTime()
		}
		if day.Before(cutoffDay) {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// AppendPluginLog appends text to plugin-data/<id>/cache/logs/<name>.log with
// daily archiving (<name>-YYYY-MM-DD.log) and 3-day retention. There is no
// per-session write cap; disk usage is bounded by cache caps.
func AppendPluginLog(dataDir, name, text string, now time.Time) error {
	if text == "" {
		return nil
	}
	cacheMu.Lock()
	defer cacheMu.Unlock()
	logsDir := PluginLogsDir(dataDir)
	if logsDir == "" {
		return hostError("cache: no data directory")
	}
	if err := os.MkdirAll(logsDir, 0o700); err != nil {
		return hostErrorf("cache: can't create logs dir: %v", err)
	}
	base := strings.TrimSuffix(name, ".log")
	path := filepath.Join(logsDir, base+".log")
	today := now.Format("2006-01-02")
	if st, err := os.Stat(path); err == nil && st.Size() > 0 {
		modDay := st.ModTime().Format("2006-01-02")
		if modDay != today {
			archive := filepath.Join(logsDir, base+"-"+modDay+".log")
			if err := archiveLogFile(path, archive); err != nil {
				return err
			}
			pruneDailyPluginLogs(logsDir, now, PluginLogRetentionDays)
		}
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return hostErrorf("cache: can't append log %s: %v", name, err)
	}
	_, werr := f.WriteString(logstore.Redact(text))
	cerr := f.Close()
	if werr != nil {
		return hostErrorf("cache: can't write log %s: %v", name, werr)
	}
	if cerr != nil {
		return hostErrorf("cache: can't close log %s: %v", name, cerr)
	}
	return nil
}

func archiveLogFile(src, dst string) error {
	if _, err := os.Stat(dst); os.IsNotExist(err) {
		return os.Rename(src, dst)
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		_ = in.Close()
		return err
	}
	_, copyErr := io.Copy(out, in)
	_ = in.Close()
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Remove(src)
}

// CacheCandidates returns one snapshot for a plugin and the shared budget.
func CacheCandidates(cacheDir string) ([]logstore.Candidate, int64) {
	if cacheDir == "" {
		return nil, 0
	}
	var files []logstore.Candidate
	var total int64
	logs := filepath.Join(cacheDir, "logs")
	_ = filepath.WalkDir(cacheDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		st, err := d.Info()
		if err != nil || !st.Mode().IsRegular() {
			return nil
		}
		total += st.Size()
		if strings.HasSuffix(d.Name(), ".tmp") && time.Since(st.ModTime()) < time.Minute {
			return nil
		}
		isLog := filepath.Dir(path) == logs && strings.HasSuffix(d.Name(), ".log")
		files = append(files, logstore.File(path, st, &cacheMu, isLog))
		return nil
	})
	return files, total
}

func TrimPluginCache(cacheDir string, maxBytes int64) int64 {
	if maxBytes <= 0 {
		return 0
	}
	files, total := CacheCandidates(cacheDir)
	if total <= maxBytes {
		return 0
	}
	return logstore.Evict(files, total-maxBytes+maxBytes/10, maxBytes/10)
}

func EvictPluginCacheBytes(cacheDirs []string, needBytes int64) int64 {
	var files []logstore.Candidate
	for _, dir := range cacheDirs {
		c, _ := CacheCandidates(dir)
		files = append(files, c...)
	}
	return logstore.Evict(files, needBytes, 0)
}
