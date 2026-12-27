package plugin

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// PluginLogRetentionDays is how many past days of archived daily plugin logs
// are kept before automatic pruning.
const PluginLogRetentionDays = 3

var pluginDailyArchivePattern = regexp.MustCompile(`^(.+)-(\d{4}-\d{2}-\d{2})\.log$`)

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
	dir := PluginCacheDir(dataDir)
	if dir == "" {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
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
	logsDir := PluginLogsDir(dataDir)
	if logsDir == "" {
		return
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
		if m := pluginDailyArchivePattern.FindStringSubmatch(e.Name()); m != nil {
			if day, err := time.ParseInLocation("2006-01-02", m[2], now.Location()); err == nil && day.Before(cutoffDay) {
				_ = os.Remove(filepath.Join(dir, e.Name()))
			}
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
	logsDir := PluginLogsDir(dataDir)
	if logsDir == "" {
		return hostError("cache: no data directory")
	}
	if err := os.MkdirAll(logsDir, 0o755); err != nil {
		return hostErrorf("cache: can't create logs dir: %v", err)
	}
	base := strings.TrimSuffix(name, ".log")
	path := filepath.Join(logsDir, base+".log")
	today := now.Format("2006-01-02")
	if st, err := os.Stat(path); err == nil && st.Size() > 0 {
		modDay := st.ModTime().Format("2006-01-02")
		if modDay != today {
			archive := filepath.Join(logsDir, base+"-"+modDay+".log")
			_ = archiveLogFile(path, archive)
			pruneDailyPluginLogs(logsDir, now, PluginLogRetentionDays)
		}
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return hostErrorf("cache: can't append log %s: %v", name, err)
	}
	_, werr := f.WriteString(text)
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
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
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

type cacheCandidate struct {
	path      string
	mod       time.Time
	size      int64
	activeLog bool
}

func collectCacheCandidates(cacheDir string) ([]cacheCandidate, int64) {
	if cacheDir == "" {
		return nil, 0
	}
	logsDir := filepath.Join(cacheDir, "logs")
	var out []cacheCandidate
	var total int64
	_ = filepath.WalkDir(cacheDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil || !info.Mode().IsRegular() {
			return nil
		}
		size := info.Size()
		total += size
		// Protect today's active un-dated log files (<name>.log directly under
		// cache/logs) until older archived logs and cache files are evicted first.
		activeLog := filepath.Dir(p) == logsDir && strings.HasSuffix(d.Name(), ".log") && !isDatedArchiveName(d.Name())
		out = append(out, cacheCandidate{
			path:      p,
			mod:       info.ModTime(),
			size:      size,
			activeLog: activeLog,
		})
		return nil
	})
	slices.SortFunc(out, func(a, b cacheCandidate) int {
		if a.activeLog != b.activeLog {
			if a.activeLog {
				return 1
			}
			return -1
		}
		return a.mod.Compare(b.mod)
	})
	return out, total
}

func isDatedArchiveName(name string) bool {
	if !strings.HasSuffix(name, ".log") {
		return false
	}
	stem := strings.TrimSuffix(name, ".log")
	if len(stem) < 11 {
		return false
	}
	tail := stem[len(stem)-11:]
	if tail[0] != '-' {
		return false
	}
	_, err := time.Parse("2006-01-02", tail[1:])
	return err == nil
}

// TrimPluginCache evicts oldest files in cacheDir down to 90% of maxBytes
// whenever total size exceeds maxBytes. No-op when maxBytes <= 0.
func TrimPluginCache(cacheDir string, maxBytes int64) int64 {
	if cacheDir == "" || maxBytes <= 0 {
		return 0
	}
	cands, total := collectCacheCandidates(cacheDir)
	if total <= maxBytes {
		return 0
	}
	target := maxBytes / 10 * 9
	return evictCandidates(cands, total-target)
}

// EvictPluginCacheBytes removes oldest files across cacheDirs until at least
// needBytes have been reclaimed.
func EvictPluginCacheBytes(cacheDirs []string, needBytes int64) int64 {
	if needBytes <= 0 || len(cacheDirs) == 0 {
		return 0
	}
	var all []cacheCandidate
	for _, dir := range cacheDirs {
		cands, _ := collectCacheCandidates(dir)
		all = append(all, cands...)
	}
	slices.SortFunc(all, func(a, b cacheCandidate) int {
		if a.activeLog != b.activeLog {
			if a.activeLog {
				return 1
			}
			return -1
		}
		return a.mod.Compare(b.mod)
	})
	return evictCandidates(all, needBytes)
}

func evictCandidates(cands []cacheCandidate, needBytes int64) int64 {
	var freed int64
	for _, c := range cands {
		if freed >= needBytes {
			return freed
		}
		if err := os.Remove(c.path); err == nil {
			freed += c.size
		}
	}
	return freed
}
