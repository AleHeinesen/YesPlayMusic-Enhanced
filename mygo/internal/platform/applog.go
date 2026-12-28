package platform

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/qier222/YesPlayMusic/mygo/internal/logstore"
)

// LogRetentionDays is how many past days of archived daily logs are kept
// before automatic pruning. Today's active log lives in app.log; prior days
// are archived as app-YYYY-MM-DD.log. There is no per-session write cap;
// overall disk usage is counted against the app's unified cache limit.
const LogRetentionDays = logstore.RetentionDays

const logGrowNotifyBytes = 256 << 10

// Redact masks sensitive data in application and plugin diagnostics.
func Redact(s string) string { return logstore.Redact(s) }

// AppLog is the app's log file, as the log package's output: a line each
// write, with its time, its level and its credentials masked.
type AppLog struct {
	mu          sync.Mutex
	f           *os.File
	path        string
	day         string
	closed      bool
	sinceNotify int
	now         func() time.Time
	onGrow      func()
}

// OpenLog opens app.log in dir, archiving any previous day's app.log into
// app-YYYY-MM-DD.log and pruning archived logs older than LogRetentionDays.
func OpenLog(dir string) (*AppLog, error) {
	return openLogAt(dir, time.Now)
}

func openLogAt(dir string, nowFn func() time.Time) (*AppLog, error) {
	if nowFn == nil {
		nowFn = time.Now
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	now := nowFn()
	today := now.Format("2006-01-02")
	// Archive crash output before MyGo opens it for this process. Its
	// built-in startup truncation must never discard the previous report.
	crash := filepath.Join(dir, "crash.log")
	if st, err := os.Stat(crash); err == nil && st.Size() > 0 {
		if err := archiveDailyLog(crash, filepath.Join(dir, "crash-"+st.ModTime().Format("2006-01-02")+".log")); err != nil {
			return nil, err
		}
	}
	path := filepath.Join(dir, "app.log")
	if st, err := os.Stat(path); err == nil && st.Size() > 0 {
		modDay := st.ModTime().Format("2006-01-02")
		if modDay != today {
			_ = archiveDailyLog(path, filepath.Join(dir, "app-"+modDay+".log"))
		}
	}
	PruneDailyLogs(dir, now, LogRetentionDays)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	return &AppLog{f: f, path: path, day: today, now: nowFn}, nil
}

// SetOnGrow registers a callback invoked periodically as the log grows so the
// unified cache space can trim if needed.
func (l *AppLog) SetOnGrow(fn func()) {
	l.mu.Lock()
	l.onGrow = fn
	l.mu.Unlock()
}

// Dir is the folder of the log.
func (l *AppLog) Dir() string { return filepath.Dir(l.path) }

// Write writes p as a line of level I.
func (l *AppLog) Write(p []byte) (int, error) {
	msg := string(p)
	if n := len(msg); n > 0 && msg[n-1] == '\n' {
		msg = msg[:n-1]
	}
	l.Line("I", msg)
	return len(p), nil
}

// Line writes a line of a level, I, W or E.
func (l *AppLog) Line(level, msg string) {
	var notify func()
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return
	}
	if l.f == nil {
		l.f, _ = os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if l.f == nil {
			l.mu.Unlock()
			return
		}
	}
	now := l.now()
	today := now.Format("2006-01-02")
	if l.day != "" && l.day != today {
		l.rollDayLocked(l.day, today, now)
		if l.f == nil {
			l.mu.Unlock()
			return
		}
	}
	stamp := now.Format("2006-01-02T15:04:05.000000")
	line := stamp + " " + level + " " + Redact(msg) + "\n"
	if _, err := l.f.WriteString(line); err == nil {
		l.sinceNotify += len(line)
		if l.sinceNotify >= logGrowNotifyBytes && l.onGrow != nil {
			l.sinceNotify = 0
			notify = l.onGrow
		}
	}
	l.mu.Unlock()
	if notify != nil {
		notify()
	}
}

func (l *AppLog) rollDayLocked(prevDay, today string, now time.Time) {
	_ = l.f.Close()
	l.f = nil
	archive := filepath.Join(filepath.Dir(l.path), "app-"+prevDay+".log")
	_ = archiveDailyLog(l.path, archive)
	PruneDailyLogs(filepath.Dir(l.path), now, LogRetentionDays)
	if f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
		l.f = f
		l.day = today
	}
}

// Size returns the total bytes occupied by log files in the log directory.
func (l *AppLog) Size() int64 {
	if l == nil {
		return 0
	}
	var total int64
	entries, err := os.ReadDir(l.Dir())
	if err != nil {
		return 0
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".log") {
			continue
		}
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() {
			total += info.Size()
		}
	}
	return total
}

// Clear truncates today's active log and deletes archived and crash logs.
func (l *AppLog) Clear() error {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	entries, err := os.ReadDir(l.Dir())
	if err != nil {
		return err
	}
	var result error
	for _, e := range entries {
		if !e.Type().IsRegular() || !strings.HasSuffix(strings.ToLower(e.Name()), ".log") {
			continue
		}
		path := filepath.Join(l.Dir(), e.Name())
		if path == l.path || e.Name() == "crash.log" {
			err = os.Truncate(path, 0)
		} else {
			err = os.Remove(path)
		}
		if err != nil && !os.IsNotExist(err) {
			result = errors.Join(result, err)
		}
	}
	l.sinceNotify = 0
	return result
}

// Candidates lets the global budget order these files alongside plugin logs.
func (l *AppLog) Candidates() []logstore.Candidate {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	var files []logstore.Candidate
	entries, _ := os.ReadDir(l.Dir())
	for _, e := range entries {
		if !strings.HasSuffix(strings.ToLower(e.Name()), ".log") {
			continue
		}
		if st, err := e.Info(); err == nil && st.Mode().IsRegular() {
			files = append(files, logstore.File(filepath.Join(l.Dir(), e.Name()), st, &l.mu, true))
		}
	}
	return files
}

func (l *AppLog) EvictOldest(need int64) int64 {
	return logstore.Evict(l.Candidates(), need, 0)
}

// Maintain also rolls an idle session across midnight.
func (l *AppLog) Maintain() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	today := now.Format("2006-01-02")
	if l.f != nil && l.day != today {
		l.rollDayLocked(l.day, today, now)
	}
	PruneDailyLogs(l.Dir(), now, LogRetentionDays)
}

// Close closes the file.
func (l *AppLog) Close() error {
	l.mu.Lock()
	l.closed = true
	defer l.mu.Unlock()
	if l.f == nil {
		return nil
	}
	err := l.f.Close()
	l.f = nil
	return err
}

// archiveDailyLog moves src into dst; if dst already exists, src is appended
// to dst so logs from multiple restarts on the same day are preserved.
func archiveDailyLog(src, dst string) error {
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
	if copyErr != nil || closeErr != nil {
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	}
	return os.Remove(src)
}

// PruneDailyLogs deletes archived daily log files (<name>-YYYY-MM-DD.log) and
// legacy rotated files (*.1.log) in dir that are older than retentionDays.
func PruneDailyLogs(dir string, now time.Time, retentionDays int) {
	if retentionDays <= 0 {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	cutoffDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).AddDate(0, 0, -retentionDays)
	cutoffTime := now.AddDate(0, 0, -retentionDays)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if day, ok := logstore.ArchiveDate(name, now.Location()); ok {
			if day.Before(cutoffDay) {
				_ = os.Remove(filepath.Join(dir, name))
			}
			continue
		}
		if strings.HasSuffix(name, ".1.log") {
			if info, err := e.Info(); err == nil && info.ModTime().Before(cutoffTime) {
				_ = os.Remove(filepath.Join(dir, name))
			}
		}
	}
}
