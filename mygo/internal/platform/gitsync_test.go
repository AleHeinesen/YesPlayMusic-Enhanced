package platform

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func runGitTest(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s failed: %v\n%s", args, dir, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func makeForkAndUpstream(t *testing.T) (upstreamDir, forkDir string) {
	t.Helper()
	upstreamDir = filepath.Join(t.TempDir(), "upstream")
	forkDir = filepath.Join(t.TempDir(), "fork")
	if err := os.MkdirAll(upstreamDir, 0o755); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, upstreamDir, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(upstreamDir, "base.txt"), []byte("line1\nline2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, upstreamDir, "add", ".")
	runGitTest(t, upstreamDir, "commit", "-m", "initial")

	runGitTest(t, filepath.Dir(forkDir), "clone", upstreamDir, forkDir)
	runGitTest(t, forkDir, "remote", "rename", "origin", "upstream")

	// Add a custom local commit on the fork.
	if err := os.WriteFile(filepath.Join(forkDir, "custom.txt"), []byte("my custom feature\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, forkDir, "add", ".")
	runGitTest(t, forkDir, "commit", "-m", "feat: custom local change")
	return upstreamDir, forkDir
}

func TestSyncUpstreamCleanRebaseAndUpToDate(t *testing.T) {
	upstreamDir, forkDir := makeForkAndUpstream(t)
	ctx := context.Background()

	if !HasUpstreamRepo(forkDir) {
		t.Fatal("HasUpstreamRepo = false, want true")
	}

	// Already up to date with upstream.
	res, err := SyncUpstream(ctx, forkDir)
	if err != nil {
		t.Fatalf("SyncUpstream up-to-date: %v", err)
	}
	if res.Outcome != SyncUpToDate {
		t.Fatalf("Outcome = %v, want SyncUpToDate", res.Outcome)
	}

	// Add a non-conflicting commit on upstream.
	if err := os.WriteFile(filepath.Join(upstreamDir, "upstream.txt"), []byte("from upstream\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, upstreamDir, "add", ".")
	runGitTest(t, upstreamDir, "commit", "-m", "feat: upstream improvement")

	res, err = SyncUpstream(ctx, forkDir)
	if err != nil {
		t.Fatalf("SyncUpstream rebase: %v", err)
	}
	if res.Outcome != SyncUpdated || res.BehindCount != 1 || res.BeforeHead == res.AfterHead {
		t.Fatalf("SyncUpstream = %+v, want SyncUpdated with BehindCount=1", res)
	}
	if res.Summary != "feat: upstream improvement" {
		t.Fatalf("Summary = %q, want upstream commit subject", res.Summary)
	}
	// Both custom and upstream files exist, and history is linear.
	if _, err := os.Stat(filepath.Join(forkDir, "upstream.txt")); err != nil {
		t.Fatalf("upstream.txt missing after rebase: %v", err)
	}
	if _, err := os.Stat(filepath.Join(forkDir, "custom.txt")); err != nil {
		t.Fatalf("custom.txt missing after rebase: %v", err)
	}

	// Rollback restores BeforeHead cleanly.
	if err := RollbackRepo(ctx, forkDir, res.BeforeHead); err != nil {
		t.Fatalf("RollbackRepo: %v", err)
	}
	if got := runGitTest(t, forkDir, "rev-parse", "HEAD"); got != res.BeforeHead {
		t.Fatalf("HEAD after rollback = %s, want %s", got, res.BeforeHead)
	}
}

func TestSyncUpstreamAbortsCleanlyOnConflict(t *testing.T) {
	upstreamDir, forkDir := makeForkAndUpstream(t)
	ctx := context.Background()

	// Modify base.txt on fork.
	if err := os.WriteFile(filepath.Join(forkDir, "base.txt"), []byte("fork change\nline2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, forkDir, "add", "base.txt")
	runGitTest(t, forkDir, "commit", "-m", "fork edits base.txt")
	headBefore := runGitTest(t, forkDir, "rev-parse", "HEAD")

	// Modify the same line on upstream -> guaranteed conflict.
	if err := os.WriteFile(filepath.Join(upstreamDir, "base.txt"), []byte("upstream change\nline2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGitTest(t, upstreamDir, "add", "base.txt")
	runGitTest(t, upstreamDir, "commit", "-m", "upstream edits base.txt")

	res, err := SyncUpstream(ctx, forkDir)
	if err != nil {
		t.Fatalf("SyncUpstream conflict returned err: %v", err)
	}
	if res.Outcome != SyncConflict {
		t.Fatalf("Outcome = %v, want SyncConflict", res.Outcome)
	}
	if !slices.Contains(res.ConflictFiles, "base.txt") {
		t.Fatalf("ConflictFiles = %v, want base.txt", res.ConflictFiles)
	}
	// Repository must be completely aborted and clean at headBefore.
	if got := runGitTest(t, forkDir, "rev-parse", "HEAD"); got != headBefore {
		t.Fatalf("HEAD = %s, want %s", got, headBefore)
	}
	if st := runGitTest(t, forkDir, "status", "--porcelain"); st != "" {
		t.Fatalf("working tree dirty after aborted rebase: %q", st)
	}
}

func TestSyncUpstreamRefusesDirtyWorktree(t *testing.T) {
	_, forkDir := makeForkAndUpstream(t)
	if err := os.WriteFile(filepath.Join(forkDir, "custom.txt"), []byte("uncommitted\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := SyncUpstream(context.Background(), forkDir)
	if err != nil {
		t.Fatalf("SyncUpstream dirty err: %v", err)
	}
	if res.Outcome != SyncDirty {
		t.Fatalf("Outcome = %v, want SyncDirty", res.Outcome)
	}
}
