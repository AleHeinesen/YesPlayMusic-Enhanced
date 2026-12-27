package platform

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// LogRetentionDays is how many past days of archived daily logs are kept
// before automatic pruning. Today's active log lives in app.log; prior days
// are archived as app-YYYY-MM-DD.log. There is no per-session write cap;
// overall disk usage is counted against the app's unified cache limit.
const LogRetentionDays = 3

const logGrowNotifyBytes = 256 << 10

var (
	// A link is often signed, or has a name and password before its host.
	linkUser    = regexp.MustCompile(`(?i)\b([a-z][a-z0-9+.-]*://)[^/?#\s"'<>]*@`)
	linkQuery   = regexp.MustCompile(`(?i)\b([a-z][a-z0-9+.-]*://[^?#\s"'<>]*)[?#][^\s"'<>]+`)
	secretLine  = regexp.MustCompile(`(?i)\b((?:set-)?cookie|(?:proxy-)?authorization)(\s*[:=]\s*)[^\n]*`)
	secretParam = regexp.MustCompile(`(?i)\b(\w*(?:token|password|passwd|secret))=[^&\s"']+`)
	secretJSON  = regexp.MustCompile(`(?i)("\w*(?:token|password|passwd|secret)"\s*:\s*)"[^"]*"`)

	dailyArchivePattern = regexp.MustCompile(`^(.+)-(\d{4}-\d{2}-\d{2})\.log$`)
)

// Redact masks the credentials in a line: cookies, authorizations, tokens
// and passwords, and of a link all but its host and path.
func Redact(s string) string {
	s = linkUser.ReplaceAllString(s, "${1}***@")
	s = linkQuery.ReplaceAllString(s, "${1}?***")
	s = secretLine.ReplaceAllString(s, "${1}${2}***")
	s = secretParam.ReplaceAllString(s, "${1}=***")
	return secretJSON.ReplaceAllString(s, `${1}"***"`)
}

// AppLog is the app's log file, as the log package's output: a line each
// write, with its time, its level and its credentials masked.
type AppLog struct {
	mu          sync.Mutex
	f           *os.File
	path        string
	day         string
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
	if l.f == nil {
		l.mu.Unlock()
		return
	}
	now := l.now()
	today := now.Format("2006-01-02")
	if l.day != "" && l.day != today {
		l.rollDayLocked(l.day, today, now)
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
	dir := filepath.Dir(l.path)
	if l.f != nil {
		_ = l.f.Close()
		l.f = nil
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".log") {
			continue
		}
		p := filepath.Join(dir, e.Name())
		if p == l.path {
			continue
		}
		_ = os.Remove(p)
	}
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_TRUNC|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	l.f = f
	l.day = l.now().Format("2006-01-02")
	l.sinceNotify = 0
	return nil
}

// EvictOldest removes oldest archived log files (and truncates the active log
// only if still over target) until at least needBytes have been reclaimed.
func (l *AppLog) EvictOldest(needBytes int64) int64 {
	if l == nil || needBytes <= 0 {
		return 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	dir := filepath.Dir(l.path)
	type cand struct {
		path string
		mod  time.Time
		size int64
	}
	var archives []cand
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".log") {
			continue
		}
		p := filepath.Join(dir, e.Name())
		if p == l.path {
			continue
		}
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() {
			archives = append(archives, cand{path: p, mod: info.ModTime(), size: info.Size()})
		}
	}
	slices.SortFunc(archives, func(a, b cand) int { return a.mod.Compare(b.mod) })
	var freed int64
	for _, c := range archives {
		if freed >= needBytes {
			return freed
		}
		if err := os.Remove(c.path); err == nil {
			freed += c.size
		}
	}
	if freed < needBytes && l.f != nil {
		if st, err := os.Stat(l.path); err == nil && st.Size() > 0 {
			_ = l.f.Close()
			l.f = nil
			if f, err := os.OpenFile(l.path, os.O_CREATE|os.O_TRUNC|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
				l.f = f
				l.sinceNotify = 0
				freed += st.Size()
			}
		}
	}
	return freed
}

// Close closes the file.
func (l *AppLog) Close() error {
	l.mu.Lock()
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
		if m := dailyArchivePattern.FindStringSubmatch(name); m != nil {
			if day, err := time.ParseInLocation("2006-01-02", m[2], now.Location()); err == nil && day.Before(cutoffDay) {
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
