package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// SyncOutcome describes what happened during a git upstream rebase sync.
type SyncOutcome int

const (
	SyncNotGitRepo SyncOutcome = iota
	SyncNoUpstream
	SyncDirty
	SyncUpToDate
	SyncUpdated
	SyncConflict
)

// SyncResult is the outcome of syncing a local git fork against its upstream
// remote via non-interactive rebase.
type SyncResult struct {
	Outcome       SyncOutcome
	UpstreamRef   string
	BehindCount   int
	BeforeHead    string
	AfterHead     string
	ConflictFiles []string
	Summary       string
}

// HasUpstreamRepo reports quickly (without network I/O) whether dir is a git
// working tree that has an "upstream" remote configured.
func HasUpstreamRepo(dir string) bool {
	if strings.TrimSpace(dir) == "" {
		return false
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := gitRun(ctx, dir, "remote", "get-url", "upstream")
	return err == nil && strings.TrimSpace(out) != ""
}

// SyncUpstream fetches "upstream" and rebases HEAD onto the upstream default
// branch. If any conflict occurs, the rebase is aborted immediately and the
// working tree is guaranteed to be restored to its prior clean state.
func SyncUpstream(ctx context.Context, dir string) (SyncResult, error) {
	if strings.TrimSpace(dir) == "" {
		return SyncResult{Outcome: SyncNotGitRepo}, nil
	}
	if _, err := gitRun(ctx, dir, "rev-parse", "--is-inside-work-tree"); err != nil {
		return SyncResult{Outcome: SyncNotGitRepo}, nil
	}
	if u, err := gitRun(ctx, dir, "remote", "get-url", "upstream"); err != nil || strings.TrimSpace(u) == "" {
		return SyncResult{Outcome: SyncNoUpstream}, nil
	}
	if rebaseInProgress(ctx, dir) {
		return SyncResult{Outcome: SyncDirty}, nil
	}
	if st, err := gitRun(ctx, dir, "status", "--porcelain"); err != nil {
		return SyncResult{}, err
	} else if strings.TrimSpace(st) != "" {
		return SyncResult{Outcome: SyncDirty}, nil
	}

	if _, err := gitRun(ctx, dir, "fetch", "--prune", "upstream"); err != nil {
		return SyncResult{}, fmt.Errorf("git fetch upstream: %w", err)
	}
	upstreamRef, err := resolveUpstreamRef(ctx, dir)
	if err != nil {
		return SyncResult{}, err
	}

	beforeHead, err := gitRun(ctx, dir, "rev-parse", "HEAD")
	if err != nil {
		return SyncResult{}, err
	}
	beforeHead = strings.TrimSpace(beforeHead)

	behindStr, err := gitRun(ctx, dir, "rev-list", "--count", "HEAD.."+upstreamRef)
	if err != nil {
		return SyncResult{}, err
	}
	behind, _ := strconv.Atoi(strings.TrimSpace(behindStr))
	if behind <= 0 {
		return SyncResult{
			Outcome:     SyncUpToDate,
			UpstreamRef: upstreamRef,
			BeforeHead:  beforeHead,
			AfterHead:   beforeHead,
		}, nil
	}

	_, rebaseErr := gitRun(ctx, dir, "rebase", upstreamRef)
	if rebaseErr != nil {
		conflicts := conflictedFiles(ctx, dir)
		_, _ = gitRun(ctx, dir, "rebase", "--abort")
		if cur, err := gitRun(ctx, dir, "rev-parse", "HEAD"); err != nil || strings.TrimSpace(cur) != beforeHead {
			_, _ = gitRun(ctx, dir, "reset", "--hard", beforeHead)
		}
		return SyncResult{
			Outcome:       SyncConflict,
			UpstreamRef:   upstreamRef,
			BehindCount:   behind,
			BeforeHead:    beforeHead,
			AfterHead:     beforeHead,
			ConflictFiles: conflicts,
		}, nil
	}

	afterHead, _ := gitRun(ctx, dir, "rev-parse", "HEAD")
	summary, _ := gitRun(ctx, dir, "log", "-1", "--format=%s", upstreamRef)
	return SyncResult{
		Outcome:     SyncUpdated,
		UpstreamRef: upstreamRef,
		BehindCount: behind,
		BeforeHead:  beforeHead,
		AfterHead:   strings.TrimSpace(afterHead),
		Summary:     strings.TrimSpace(summary),
	}, nil
}

// RollbackRepo hard-resets dir back to headSHA (used if post-rebase build or
// reload verification fails).
func RollbackRepo(ctx context.Context, dir, headSHA string) error {
	if strings.TrimSpace(dir) == "" || strings.TrimSpace(headSHA) == "" {
		return nil
	}
	_, _ = gitRun(ctx, dir, "rebase", "--abort")
	_, err := gitRun(ctx, dir, "reset", "--hard", strings.TrimSpace(headSHA))
	return err
}

func resolveUpstreamRef(ctx context.Context, dir string) (string, error) {
	if ref, err := gitRun(ctx, dir, "symbolic-ref", "-q", "--short", "refs/remotes/upstream/HEAD"); err == nil {
		if r := strings.TrimSpace(ref); r != "" {
			return r, nil
		}
	}
	for _, cand := range []string{"upstream/main", "upstream/master"} {
		if _, err := gitRun(ctx, dir, "rev-parse", "--verify", "--quiet", "refs/remotes/"+cand); err == nil {
			return cand, nil
		}
	}
	return "", errors.New("upstream default branch not found")
}

func rebaseInProgress(ctx context.Context, dir string) bool {
	for _, sub := range []string{"rebase-merge", "rebase-apply"} {
		p, err := gitRun(ctx, dir, "rev-parse", "--git-path", sub)
		if err != nil {
			continue
		}
		p = strings.TrimSpace(p)
		if !filepath.IsAbs(p) {
			p = filepath.Join(dir, p)
		}
		if _, err := os.Stat(p); err == nil {
			return true
		}
	}
	return false
}

func conflictedFiles(ctx context.Context, dir string) []string {
	out, err := gitRun(ctx, dir, "diff", "--name-only", "--diff-filter=U")
	if err != nil {
		return nil
	}
	var files []string
	for _, line := range strings.Split(out, "\n") {
		if f := strings.TrimSpace(line); f != "" {
			files = append(files, f)
		}
	}
	return files
}

func gitRun(ctx context.Context, dir string, args ...string) (string, error) {
	gitBin := findGitBinary()
	cmd := exec.CommandContext(ctx, gitBin, append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_TERMINAL_PROMPT=0",
		"GIT_EDITOR=true",
		"LC_ALL=C",
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		if msg != "" {
			return stdout.String(), fmt.Errorf("%w: %s", err, msg)
		}
		return stdout.String(), err
	}
	return stdout.String(), nil
}

func findGitBinary() string {
	if p, err := exec.LookPath("git"); err == nil {
		return p
	}
	for _, cand := range []string{"/usr/bin/git", "/opt/homebrew/bin/git", "/usr/local/bin/git"} {
		if _, err := os.Stat(cand); err == nil {
			return cand
		}
	}
	return "git"
}

func findGoBinary(configured string) (string, error) {
	if configured != "" {
		if _, err := os.Stat(configured); err == nil {
			return configured, nil
		}
	}
	if p, err := exec.LookPath("go"); err == nil {
		return p, nil
	}
	home, _ := os.UserHomeDir()
	cands := []string{
		filepath.Join(home, ".local", "bin", "go"),
		"/opt/homebrew/bin/go",
		"/usr/local/go/bin/go",
		"/usr/local/bin/go",
	}
	for _, c := range cands {
		if c != "" {
			if _, err := os.Stat(c); err == nil {
				return c, nil
			}
		}
	}
	return "", errors.New("go compiler not found")
}

// UpstreamSyncConfig is the optional <AppDataDir>/upstream-sync.json file that
// tells a compiled app binary where its local git fork and Go toolchain live.
type UpstreamSyncConfig struct {
	AppRepo string `json:"appRepo,omitempty"`
	GoBin   string `json:"goBin,omitempty"`
}

// LoadUpstreamSyncConfig reads <dataDir>/upstream-sync.json if present.
func LoadUpstreamSyncConfig(dataDir string) UpstreamSyncConfig {
	var cfg UpstreamSyncConfig
	if dataDir == "" {
		return cfg
	}
	b, err := os.ReadFile(filepath.Join(dataDir, "upstream-sync.json"))
	if err != nil {
		return cfg
	}
	_ = json.Unmarshal(b, &cfg)
	return cfg
}

// FindAppRepo locates the local YesPlayMusic git repository with an "upstream"
// remote, checking YPM_REPO_DIR, <dataDir>/upstream-sync.json, and finally the
// compile-time source path (when built without -trimpath).
func FindAppRepo(dataDir string) (repoDir, goBin string) {
	cfg := LoadUpstreamSyncConfig(dataDir)
	goBin = strings.TrimSpace(cfg.GoBin)
	var candidates []string
	if env := strings.TrimSpace(os.Getenv("YPM_REPO_DIR")); env != "" {
		candidates = append(candidates, env)
	}
	if r := strings.TrimSpace(cfg.AppRepo); r != "" {
		candidates = append(candidates, r)
	}
	if _, file, _, ok := runtime.Caller(0); ok && filepath.IsAbs(file) {
		// .../YesPlayMusic/mygo/internal/platform/gitsync.go -> .../YesPlayMusic
		root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", "..", ".."))
		candidates = append(candidates, root)
	}
	for _, dir := range candidates {
		if _, err := os.Stat(filepath.Join(dir, "mygo", "system.go")); err != nil {
			continue
		}
		if HasUpstreamRepo(dir) {
			return dir, goBin
		}
	}
	return "", goBin
}

var appVersionRE = regexp.MustCompile(`const\s+appVersion\s*=\s*"([^"]+)"`)

// ReadAppVersion reads appVersion from <repoDir>/mygo/system.go.
func ReadAppVersion(repoDir string) string {
	b, err := os.ReadFile(filepath.Join(repoDir, "mygo", "system.go"))
	if err != nil {
		return ""
	}
	if m := appVersionRE.FindSubmatch(b); len(m) == 2 {
		return string(m[1])
	}
	return ""
}

// RebuildAppBinary compiles <repoDir>/mygo into a staging binary next to
// targetExe and atomically replaces targetExe on success.
func RebuildAppBinary(ctx context.Context, repoDir, goBin, targetExe string) (string, error) {
	goPath, err := findGoBinary(goBin)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(targetExe) == "" {
		exe, err := os.Executable()
		if err != nil {
			return "", err
		}
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		}
		targetExe = exe
	}
	stage := targetExe + ".new"
	_ = os.Remove(stage)

	buildDir := filepath.Join(repoDir, "mygo")
	cmd := exec.CommandContext(ctx, goPath, "build", "-trimpath", "-ldflags", "-s -w -X main.release=1", "-o", stage, ".")
	cmd.Dir = buildDir
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		_ = os.Remove(stage)
		msg := strings.TrimSpace(out.String())
		if msg != "" {
			return "", fmt.Errorf("go build failed: %s", msg)
		}
		return "", fmt.Errorf("go build failed: %w", err)
	}
	if err := os.Chmod(stage, 0o755); err != nil {
		_ = os.Remove(stage)
		return "", err
	}
	if err := replaceExecutable(stage, targetExe); err != nil {
		_ = os.Remove(stage)
		return "", err
	}
	ver := ReadAppVersion(repoDir)
	if runtime.GOOS == "darwin" {
		updateMacBundleAfterRebuild(targetExe, ver)
	}
	return ver, nil
}

func updateMacBundleAfterRebuild(targetExe, version string) {
	// If targetExe is <Name>.app/Contents/MacOS/<bin>, keep Info.plist version
	// in sync and refresh ad-hoc code signature on the binary (best-effort).
	macDir := filepath.Dir(targetExe)
	contentsDir := filepath.Dir(macDir)
	bundleDir := filepath.Dir(contentsDir)
	if filepath.Base(macDir) == "MacOS" && filepath.Base(contentsDir) == "Contents" && strings.HasSuffix(bundleDir, ".app") {
		plist := filepath.Join(contentsDir, "Info.plist")
		if version != "" {
			_ = exec.Command("/usr/libexec/PlistBuddy", "-c", "Set :CFBundleShortVersionString "+version, plist).Run()
		}
	}
	_ = exec.Command("codesign", "--force", "--sign", "-", targetExe).Run()
}

// RelaunchApp spawns a fresh instance of the currently installed app so a
// rebuilt binary takes effect immediately.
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
	cmd := exec.Command(exe)
	return cmd.Start()
}
