package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func gitCmd(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s failed: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestPushPushesCurrentBranchToUpstream(t *testing.T) {
	root := t.TempDir()
	remote := filepath.Join(root, "remote.git")
	local := filepath.Join(root, "local")

	gitCmd(t, root, "init", "--bare", remote)
	gitCmd(t, root, "init", local)
	gitCmd(t, local, "config", "user.email", "grove@example.test")
	gitCmd(t, local, "config", "user.name", "Grove Test")
	if err := os.WriteFile(filepath.Join(local, "README.md"), []byte("initial\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitCmd(t, local, "add", "README.md")
	gitCmd(t, local, "commit", "-m", "initial")
	gitCmd(t, local, "branch", "-M", "main")
	gitCmd(t, local, "remote", "add", "origin", remote)
	gitCmd(t, local, "push", "-u", "origin", "main")

	if err := os.WriteFile(filepath.Join(local, "README.md"), []byte("updated\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitCmd(t, local, "commit", "-am", "update")
	localHead := gitCmd(t, local, "rev-parse", "HEAD")

	if _, err := Push(local); err != nil {
		t.Fatal(err)
	}
	remoteHead := gitCmd(t, root, "--git-dir", remote, "rev-parse", "main")
	if remoteHead != localHead {
		t.Fatalf("remote head = %s, want %s", remoteHead, localHead)
	}
}

func TestRunErrorsIncludeGitStderr(t *testing.T) {
	dir := t.TempDir()
	gitCmd(t, dir, "init")
	_, err := run(dir, "rev-parse", "--verify", "does-not-exist^{commit}")
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "fatal:") {
		t.Fatalf("error should carry git's explanation, got %q", err)
	}
}

func TestRepoWithoutCommitsIsReadable(t *testing.T) {
	dir := t.TempDir()
	gitCmd(t, dir, "init", "-b", "main")
	r, err := GetRepoStatus(dir)
	if err != nil || r.Branch != "main" {
		t.Errorf("GetRepoStatus = %+v, %v; want branch main", r, err)
	}
	if commits, err := RecentCommits(dir, 5); err != nil || len(commits) != 0 {
		t.Errorf("RecentCommits = %v, %v", commits, err)
	}
	if n, err := CommitCount(dir); err != nil || n != 0 {
		t.Errorf("CommitCount = %d, %v", n, err)
	}
	if n, err := Contributors(dir); err != nil || n != 0 {
		t.Errorf("Contributors = %d, %v", n, err)
	}
}

func TestUnreadableRepoReportsErrors(t *testing.T) {
	dir := t.TempDir()
	gitCmd(t, dir, "init", "-b", "main")
	gitCmd(t, dir, "-c", "user.email=grove@example.test", "-c", "user.name=Grove Test", "commit", "--allow-empty", "-m", "initial")
	// An unreadable index breaks git status but not the branch lookup.
	if err := os.WriteFile(filepath.Join(dir, ".git", "index"), []byte("broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r, err := GetRepoStatus(dir); err == nil || r.Branch != "main" {
		t.Errorf("GetRepoStatus = %+v, %v; want branch main and an error", r, err)
	}
	// So does a branch whose commit is missing.
	if err := os.RemoveAll(filepath.Join(dir, ".git", "objects")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, ".git", "objects"), 0o755); err != nil {
		t.Fatal(err)
	}
	if commits, err := RecentCommits(dir, 5); err == nil {
		t.Errorf("RecentCommits = %v, want an error", commits)
	}
}

func TestStderrSummary(t *testing.T) {
	stderr := `To example.test:repo.git
 ! [rejected]        main -> main (fetch first)
error: failed to push some refs to 'example.test:repo.git'
hint: Updates were rejected because the remote contains work that you do
hint: not have locally.
`
	if got, want := stderrSummary(stderr), "error: failed to push some refs to 'example.test:repo.git'"; got != want {
		t.Errorf("stderrSummary = %q, want %q", got, want)
	}
	if got := stderrSummary("hint: only hints\n"); got != "" {
		t.Errorf("stderrSummary of hints only = %q, want empty", got)
	}
}

func TestRunTimeoutKillsHelperProcesses(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("process groups are unix-only")
	}
	dir := t.TempDir()
	gitCmd(t, dir, "init")
	// A git alias that starts a long-lived helper holding git's output pipes,
	// like ssh during a stalled fetch.
	gitCmd(t, dir, "config", "alias.stall", "!sleep 30 & sleep 30")

	saved := localTimeout
	localTimeout = 200 * time.Millisecond
	defer func() { localTimeout = saved }()

	start := time.Now()
	_, err := run(dir, "stall")
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("err = %v, want timeout", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("run returned after %s; helper processes kept it waiting", elapsed)
	}
}

// Both stages of a formatted diff are bounded, including processes they start.
func TestCommitDiffFormattedIsBounded(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("process groups are unix-only")
	}
	saved := localTimeout
	localTimeout = 500 * time.Millisecond
	defer func() { localTimeout = saved }()

	const stall = "#!/bin/sh\nsleep 30 &\nsleep 30\n"
	script := func(t *testing.T, name, body string) {
		t.Helper()
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
		t.Setenv("GIT_PAGER", "delta")
	}
	bounded := func(t *testing.T, start time.Time) {
		t.Helper()
		if elapsed := time.Since(start); elapsed > 5*time.Second {
			t.Errorf("returned after %s", elapsed)
		}
	}

	t.Run("git", func(t *testing.T) {
		script(t, "git", stall)
		start := time.Now()
		_, _, err := CommitDiffFormatted(t.TempDir(), "HEAD", 80)
		if err == nil || !strings.Contains(err.Error(), "timed out") {
			t.Errorf("err = %v, want timeout", err)
		}
		bounded(t, start)
	})
	t.Run("pager", func(t *testing.T) {
		script(t, "delta", stall)
		start := time.Now()
		out, err := runThroughDelta("delta", "the diff", 80)
		if err != nil || out != "the diff" {
			t.Errorf("runThroughDelta = %q, %v; want the original diff", out, err)
		}
		bounded(t, start)
	})
}

func TestCurrentBranchWithSameNamedTag(t *testing.T) {
	dir := t.TempDir()
	gitCmd(t, dir, "init")
	gitCmd(t, dir, "config", "user.email", "grove@example.test")
	gitCmd(t, dir, "config", "user.name", "Grove Test")
	gitCmd(t, dir, "commit", "--allow-empty", "-m", "initial")
	gitCmd(t, dir, "branch", "v1")
	gitCmd(t, dir, "update-ref", "refs/tags/v1", "HEAD")
	gitCmd(t, dir, "checkout", "-q", "refs/heads/v1")
	gitCmd(t, dir, "symbolic-ref", "HEAD", "refs/heads/v1")

	if got, err := CurrentBranch(dir); err != nil || got != "v1" {
		t.Fatalf("CurrentBranch = %q, %v; want v1", got, err)
	}
	gitCmd(t, dir, "checkout", "-q", "--detach")
	if got, err := CurrentBranch(dir); err != nil || got != "HEAD" {
		t.Fatalf("detached CurrentBranch = %q, %v; want HEAD", got, err)
	}
}
