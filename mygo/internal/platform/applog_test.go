package platform

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func readLog(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "app.log"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestPreviousDayLogIsArchivedAndOldLogsPruned(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 27, 15, 0, 0, 0, time.Local)
	yesterday := now.AddDate(0, 0, -1)
	oldFile := filepath.Join(dir, "app-2026-12-23.log")
	recentFile := filepath.Join(dir, "app-2026-12-25.log")
	if err := os.WriteFile(oldFile, []byte("ancient\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(recentFile, []byte("recent\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	active := filepath.Join(dir, "app.log")
	if err := os.WriteFile(active, []byte("yesterday line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(active, yesterday, yesterday); err != nil {
		t.Fatal(err)
	}

	l, err := openLogAt(dir, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	l.Line("I", "today")

	if _, err := os.Stat(oldFile); !os.IsNotExist(err) {
		t.Fatalf("expected 4-day-old archive to be pruned, stat err=%v", err)
	}
	if _, err := os.Stat(recentFile); err != nil {
		t.Fatalf("expected 2-day-old archive to remain: %v", err)
	}
	archived, err := os.ReadFile(filepath.Join(dir, "app-2026-12-26.log"))
	if err != nil || string(archived) != "yesterday line\n" {
		t.Fatalf("expected yesterday log archived, got %q err=%v", string(archived), err)
	}
	if got := readLog(t, dir); !strings.HasSuffix(got, " I today\n") || strings.Contains(got, "yesterday") {
		t.Fatalf("unexpected active log %q", got)
	}
}

func TestRunHasNoSessionCapAndRollsAcrossMidnight(t *testing.T) {
	dir := t.TempDir()
	cur := time.Date(2026, 12, 27, 23, 59, 0, 0, time.Local)
	l, err := openLogAt(dir, func() time.Time { return cur })
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	// Write >6 MB in one session; nothing is dropped.
	big := strings.Repeat("y", 1<<20)
	for range 6 {
		l.Line("I", big)
	}
	l.Line("I", "still-logged")
	text := readLog(t, dir)
	if len(text) < 6<<20 || !strings.Contains(text, "still-logged") {
		t.Fatalf("expected unbounded session log, got %d bytes", len(text))
	}

	// Cross midnight: previous day rolls to app-2026-12-27.log.
	cur = time.Date(2026, 12, 28, 0, 1, 0, 0, time.Local)
	l.Line("I", "after-midnight")
	if st, err := os.Stat(filepath.Join(dir, "app-2026-12-27.log")); err != nil || st.Size() < 6<<20 {
		t.Fatalf("expected rolled log for 2026-12-27, err=%v", err)
	}
	if got := readLog(t, dir); !strings.HasSuffix(got, " I after-midnight\n") {
		t.Fatalf("unexpected active log after midnight: %q", got)
	}

	// Clear wipes both archived and active logs cleanly and stays writable.
	if l.Size() < 6<<20 {
		t.Fatalf("expected Size >= 6MB, got %d", l.Size())
	}
	if err := l.Clear(); err != nil {
		t.Fatal(err)
	}
	if l.Size() != 0 {
		t.Fatalf("expected Size == 0 after Clear, got %d", l.Size())
	}
	l.Line("I", "fresh")
	if got := readLog(t, dir); !strings.HasSuffix(got, " I fresh\n") {
		t.Fatalf("expected writable after Clear, got %q", got)
	}
}

func TestCredentialsAreMasked(t *testing.T) {
	for in, want := range map[string]string{
		"Cookie: MUSIC_U=abc; os=pc\nnext line":                                                            "Cookie: ***\nnext line",
		"headers {authorization: Bearer xyz}":                                                              "headers {authorization: ***",
		"GET /a?access_token=t1&id=3&password=pw done":                                                     "GET /a?access_token=***&id=3&password=*** done",
		`{"token": "t2", "name": "晚风", "Password":"x"}`:                                                    `{"token": "***", "name": "晚风", "Password":"***"}`,
		"播放 晚风 失败：404":                                                                                     "播放 晚风 失败：404",
		`artwork: https://c.test/a/b.jpg?sig=s1&vkey=k: Get "https://c.test/a/b.jpg?sig=s1&vkey=k#f": EOF`: `artwork: https://c.test/a/b.jpg?*** Get "https://c.test/a/b.jpg?***": EOF`,
		"proxy http://me:pw@10.0.0.1:80/ off":                                                              "proxy http://***@10.0.0.1:80/ off",
		"open https://c.test/a.jpg: 404":                                                                   "open https://c.test/a.jpg: 404",
	} {
		if got := Redact(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
	dir := t.TempDir()
	l, _ := OpenLog(dir)
	defer l.Close()
	l.Write([]byte("set-cookie: sid=1\n"))
	if got := readLog(t, dir); !strings.HasSuffix(got, " I set-cookie: ***\n") {
		t.Errorf("log %q", got)
	}
	if l.Dir() != dir {
		t.Error(l.Dir())
	}
}

func TestCrashLogAgesAndClearPreservesWriter(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "crash.log")
	if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().AddDate(0, 0, -10)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	l, err := OpenLog(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if l.Size() != 0 {
		t.Error("expired crash log retained")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := l.Clear(); err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("after"); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "after" {
		t.Error("writer lost after clear")
	}
}

func TestRedactJSONHeaders(t *testing.T) {
	for _, msg := range []string{`{"Cookie":"SID=private"}`, `{"Authorization":"Bearer private"}`, "MUSIC_U=private", "token: private"} {
		if strings.Contains(Redact(msg), "private") {
			t.Errorf("unmasked %q", msg)
		}
	}
}
