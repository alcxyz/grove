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

	if err := Push(local, nil); err != nil {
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
	stderr = "error: The following files would be overwritten by merge:\n\tlocal.yml\nPlease move them.\n"
	if got, want := stderrSummary(stderr), "local.yml: error: The following files would be overwritten by merge"; got != want {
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
	spaced := "v1\u00a0"
	gitCmd(t, dir, "checkout", "-q", "-b", spaced)
	if got, err := CurrentBranch(dir); err != nil || got != spaced {
		t.Errorf("CurrentBranch = %q, %v; want the trailing space kept", got, err)
	}
	gitCmd(t, dir, "checkout", "-q", "--detach")
	if got, err := CurrentBranch(dir); err != nil || got != "HEAD" {
		t.Fatalf("detached CurrentBranch = %q, %v; want HEAD", got, err)
	}
}

// A branch listed by the forge may not be fetched yet. When a directory has
// the same name, git would otherwise restore that directory from the index.
func TestCheckoutNeverTreatsABranchAsAPath(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	remote := filepath.Join(root, "remote")
	local := filepath.Join(root, "local")
	gitCmd(t, root, "init", "-b", "main", remote)
	gitCmd(t, remote, "config", "user.email", "grove@example.test")
	gitCmd(t, remote, "config", "user.name", "Grove Test")
	if err := os.Mkdir(filepath.Join(remote, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(remote, "docs", "guide.md"), []byte("committed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitCmd(t, remote, "add", ".")
	gitCmd(t, remote, "commit", "-m", "initial")
	gitCmd(t, remote, "branch", "feature")
	gitCmd(t, root, "clone", remote, local)
	gitCmd(t, remote, "branch", "docs")

	guide := filepath.Join(local, "docs", "guide.md")
	if err := os.WriteFile(guide, []byte("uncommitted\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Checkout(local, "docs", nil); err == nil {
		t.Error("Checkout of an unfetched branch succeeded, want an error")
	}
	if got, err := os.ReadFile(guide); err != nil || string(got) != "uncommitted\n" {
		t.Fatalf("guide.md = %q, %v; the uncommitted edit is gone", got, err)
	}

	if err := Checkout(local, "feature", nil); err != nil {
		t.Fatalf("Checkout of a branch that is only on the remote: %v", err)
	}
	if got := gitCmd(t, local, "rev-parse", "--abbrev-ref", "feature@{upstream}"); got != "origin/feature" {
		t.Errorf("upstream = %q, want origin/feature", got)
	}
	commit := gitCmd(t, local, "rev-parse", "HEAD")
	if err := Checkout(local, commit, nil); err != nil {
		t.Fatalf("Checkout of a commit: %v", err)
	}
	if got := gitCmd(t, local, "rev-parse", "--abbrev-ref", "HEAD"); got != "HEAD" {
		t.Errorf("HEAD = %q, want a detached HEAD", got)
	}
}

func TestCheckoutKeepsLocalFiles(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	remote := filepath.Join(root, "remote")
	local := filepath.Join(root, "local")
	write := func(dir, name, content string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitCmd(t, root, "init", "-b", "main", remote)
	gitCmd(t, remote, "config", "user.email", "grove@example.test")
	gitCmd(t, remote, "config", "user.name", "Grove Test")
	write(remote, "README.md", "committed\n")
	write(remote, ".gitignore", "config/\n")
	gitCmd(t, remote, "add", ".")
	gitCmd(t, remote, "commit", "-m", "initial")
	gitCmd(t, remote, "update-ref", "refs/heads/-f", "HEAD")
	gitCmd(t, remote, "checkout", "-b", "config")
	write(remote, "config/local.yml", "tracked\n")
	gitCmd(t, remote, "add", "-f", ".")
	gitCmd(t, remote, "commit", "-m", "track the config")
	gitCmd(t, remote, "checkout", "main")
	gitCmd(t, root, "clone", remote, local)

	write(local, "README.md", "uncommitted\n")
	write(local, "config/local.yml", "mine\n")
	for _, branch := range []string{"-f", "config"} {
		if err := Checkout(local, branch, nil); err == nil {
			t.Errorf("Checkout(%q) succeeded, want an error", branch)
		}
		for name, want := range map[string]string{"README.md": "uncommitted\n", "config/local.yml": "mine\n"} {
			if got, err := os.ReadFile(filepath.Join(local, name)); err != nil || string(got) != want {
				t.Errorf("after Checkout(%q): %s = %q, %v; want the local content", branch, name, got, err)
			}
		}
	}
}

func TestPullKeepsIgnoredLocalFiles(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	remote := filepath.Join(root, "remote")
	write := func(dir, name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitCmd(t, root, "init", "-b", "main", remote)
	gitCmd(t, remote, "config", "user.email", "grove@example.test")
	gitCmd(t, remote, "config", "user.name", "Grove Test")
	write(remote, ".gitignore", "local.yml\n")
	gitCmd(t, remote, "add", ".")
	gitCmd(t, remote, "commit", "-m", "initial")

	// Each setup is a checkout that is behind once the remote tracks the file.
	// Those that grove refuses stay behind even without a file in the way.
	mergeOptions := func(options string) func(string) {
		return func(dir string) { gitCmd(t, dir, "config", "branch.main.mergeOptions", options) }
	}
	setups := []struct {
		name    string
		setup   func(dir string)
		refused bool
	}{
		{"plain", func(string) {}, false},
		{"option that hides later ones", mergeOptions("--no-stat --"), true},
		{"option that allows overwriting", mergeOptions("--overwrite-ignore"), true},
		{"equals sign in branch name", func(dir string) {
			gitCmd(t, dir, "checkout", "-b", "a=b", "--track", "origin/main")
		}, true},
		{"space in branch name", func(dir string) {
			gitCmd(t, dir, "checkout", "-b", "main\u00a0", "--track", "origin/main")
		}, false},
		{"detached", func(dir string) { gitCmd(t, dir, "checkout", "--detach") }, true},
		{"detached with a tag named HEAD", func(dir string) {
			gitCmd(t, dir, "checkout", "--detach")
			gitCmd(t, dir, "update-ref", "refs/tags/HEAD", "HEAD")
		}, true},
		{"no commits", func(dir string) {
			gitCmd(t, dir, "update-ref", "-d", "HEAD")
			for _, name := range []string{".git/index", ".gitignore"} {
				if err := os.Remove(filepath.Join(dir, name)); err != nil {
					t.Fatal(err)
				}
			}
			write(dir, ".git/info/exclude", "local.yml\n")
		}, false},
	}
	for _, s := range setups {
		dir := filepath.Join(root, s.name)
		gitCmd(t, root, "clone", "--single-branch", remote, dir)
		s.setup(dir)
		write(dir, "local.yml", "mine\n")
	}
	write(remote, "local.yml", "tracked\n")
	gitCmd(t, remote, "add", "-f", ".")
	gitCmd(t, remote, "commit", "-m", "track the config")
	want := gitCmd(t, remote, "rev-parse", "HEAD")

	for _, s := range setups {
		t.Run(s.name, func(t *testing.T) {
			t.Parallel()
			dir := filepath.Join(root, s.name)
			file := filepath.Join(dir, "local.yml")
			if err := Pull(dir, nil); err == nil {
				t.Error("Pull succeeded, want an error")
			} else if strings.HasPrefix(s.name, "detached") && !strings.HasPrefix(err.Error(), "no branch is checked out") {
				t.Errorf("Pull error = %v, want it refused before git pull runs", err)
			} else if s.name == "plain" && !strings.HasPrefix(err.Error(), "git pull: local.yml: ") {
				t.Errorf("Pull error = %v, want it to start with the file in the way", err)
			}
			if got, err := os.ReadFile(file); err != nil || string(got) != "mine\n" {
				t.Fatalf("local.yml = %q, %v; want the local content", got, err)
			}
			if err := os.Remove(file); err != nil {
				t.Fatal(err)
			}
			if s.refused {
				if err := Pull(dir, nil); err == nil {
					t.Error("Pull without a file in the way succeeded, want it refused")
				}
				return
			}
			if err := Pull(dir, nil); err != nil {
				t.Fatalf("Pull without a file in the way: %v", err)
			}
			if got := gitCmd(t, dir, "rev-parse", "HEAD"); got != want {
				t.Errorf("HEAD = %s, want %s", got, want)
			}
		})
	}
}

func TestPullOfDeletedUpstreamChangesNothing(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	remote, local := filepath.Join(root, "remote"), filepath.Join(root, "local")
	gitCmd(t, root, "init", "-b", "main", remote)
	gitCmd(t, remote, "config", "user.email", "grove@example.test")
	gitCmd(t, remote, "config", "user.name", "Grove Test")
	gitCmd(t, remote, "commit", "--allow-empty", "-m", "initial")
	gitCmd(t, remote, "branch", "feature")
	gitCmd(t, root, "clone", "-b", "feature", remote, local)
	want := gitCmd(t, local, "rev-parse", "HEAD")

	// The local tracking branch is ahead when the remote deletes the branch.
	gitCmd(t, remote, "checkout", "feature")
	gitCmd(t, remote, "commit", "--allow-empty", "-m", "second")
	gitCmd(t, local, "fetch")
	gitCmd(t, remote, "checkout", "main")
	gitCmd(t, remote, "branch", "-D", "feature")

	if err := Pull(local, nil); err == nil {
		t.Error("Pull of a deleted upstream succeeded, want an error")
	}
	if got := gitCmd(t, local, "rev-parse", "HEAD"); got != want {
		t.Errorf("HEAD = %s, want it to stay at %s", got, want)
	}
}

func TestCheckoutKeepsUntrackedFilesInSubmodules(t *testing.T) {
	// Git refuses to clone submodules from local paths unless allowed.
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	root := t.TempDir()
	sub, repo := filepath.Join(root, "sub"), filepath.Join(root, "repo")
	for _, dir := range []string{sub, repo} {
		gitCmd(t, root, "init", "-b", "main", dir)
		gitCmd(t, dir, "config", "user.email", "grove@example.test")
		gitCmd(t, dir, "config", "user.name", "Grove Test")
		gitCmd(t, dir, "commit", "--allow-empty", "-m", "initial")
	}
	gitCmd(t, repo, "submodule", "add", sub, "lib")
	gitCmd(t, repo, "commit", "-m", "add lib")

	// The branch feature moves lib to a commit that tracks notes.txt.
	lib := filepath.Join(repo, "lib")
	notes := filepath.Join(lib, "notes.txt")
	if err := os.WriteFile(filepath.Join(sub, "notes.txt"), []byte("tracked\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitCmd(t, sub, "add", ".")
	gitCmd(t, sub, "commit", "-m", "add notes")
	before := gitCmd(t, lib, "rev-parse", "HEAD")
	gitCmd(t, repo, "checkout", "-b", "feature")
	gitCmd(t, lib, "pull", "origin", "main")
	gitCmd(t, repo, "commit", "-am", "update lib")
	gitCmd(t, repo, "checkout", "main")
	gitCmd(t, lib, "checkout", before)
	gitCmd(t, repo, "config", "submodule.recurse", "true")

	if err := os.WriteFile(notes, []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, branch := range []string{"feature", "main"} {
		if err := Checkout(repo, branch, nil); err != nil {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(notes); err != nil || string(got) != "mine\n" {
			t.Errorf("on %s: notes.txt = %q, %v; want the local content", branch, got, err)
		}
	}
}

func TestClearRepoEnv(t *testing.T) {
	root := t.TempDir()
	repo, other := filepath.Join(root, "repo"), filepath.Join(root, "other")
	gitCmd(t, root, "init", "-b", "main", repo)
	gitCmd(t, root, "init", "-b", "wrong", other)
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	t.Setenv("GIT_WORK_TREE", other)
	t.Setenv("GIT_INDEX_FILE", filepath.Join(other, ".git", "index"))
	ClearRepoEnv()
	if got := gitCmd(t, repo, "symbolic-ref", "--short", "HEAD"); got != "main" {
		t.Errorf("branch = %q, want the one of the directory git runs in", got)
	}
}

// With automatic stashes git would first stash and reset the checkout, which
// deletes an ignored directory in the place of a tracked file.
func TestPullDoesNotStash(t *testing.T) {
	for _, setting := range []string{"merge.autoStash", "pull.autoStash"} {
		t.Run(setting, func(t *testing.T) { testPullDoesNotStash(t, setting) })
	}
}

func testPullDoesNotStash(t *testing.T, setting string) {
	t.Helper()
	root := t.TempDir()
	remote, local := filepath.Join(root, "remote"), filepath.Join(root, "local")
	write := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitCmd(t, root, "init", "-b", "main", remote)
	gitCmd(t, remote, "config", "user.email", "grove@example.test")
	gitCmd(t, remote, "config", "user.name", "Grove Test")
	write(filepath.Join(remote, "config"), "tracked\n")
	write(filepath.Join(remote, "notes.txt"), "tracked\n")
	gitCmd(t, remote, "add", ".")
	gitCmd(t, remote, "commit", "-m", "initial")
	gitCmd(t, root, "clone", remote, local)
	write(filepath.Join(remote, "other.txt"), "new\n")
	gitCmd(t, remote, "add", ".")
	gitCmd(t, remote, "commit", "-m", "add other")

	gitCmd(t, local, "config", setting, "true")
	gitCmd(t, local, "config", "user.email", "grove@example.test")
	gitCmd(t, local, "config", "user.name", "Grove Test")
	gitCmd(t, local, "rm", "-q", "config")
	write(filepath.Join(local, ".git", "info", "exclude"), "config/\n")
	kept := map[string]string{
		filepath.Join(local, "config", "local.yml"): "ignored\n",
		filepath.Join(local, "notes.txt"):           "local change\n",
	}
	for path, content := range kept {
		write(path, content)
	}
	pullErr := Pull(local, nil)
	for path, content := range kept {
		if got, err := os.ReadFile(path); err != nil || string(got) != content {
			t.Errorf("%s = %q, %v; want the local content", path, got, err)
		}
	}
	if pullErr != nil {
		t.Errorf("Pull of an unrelated file: %v", pullErr)
	}
	if _, err := os.Stat(filepath.Join(local, "other.txt")); err != nil {
		t.Error(err)
	}
}

// A checkout inside another repo that loses its .git must not hand its commands to
// the repo around it, whatever the path looks like.
func TestCommandsStayInTheirCheckout(t *testing.T) {
	dirs := []string{"outer", "team" + string(os.PathListSeparator) + "archive"}
	if runtime.GOOS != "windows" {
		dirs = append(dirs, "line\nbreak")
	}
	for _, dir := range dirs {
		t.Run(dir, func(t *testing.T) {
			root := t.TempDir()
			remote := filepath.Join(root, "remote.git")
			outer := filepath.Join(root, dir)
			inner := filepath.Join(outer, "inner")
			link := filepath.Join(root, "link")
			gitCmd(t, root, "init", "-q", "--bare", remote)
			gitCmd(t, root, "init", "-q", "-b", "main", outer)
			gitCmd(t, outer, "config", "user.email", "grove@example.test")
			gitCmd(t, outer, "config", "user.name", "Grove Test")
			gitCmd(t, outer, "remote", "add", "origin", remote)
			gitCmd(t, outer, "commit", "-q", "--allow-empty", "-m", "initial")
			gitCmd(t, outer, "branch", "feature")
			gitCmd(t, outer, "branch", "other")
			gitCmd(t, outer, "push", "-q", "-u", "origin", "main")
			gitCmd(t, outer, "commit", "-q", "--allow-empty", "-m", "not pushed")
			pushed := gitCmd(t, remote, "rev-parse", "main")
			gitCmd(t, outer, "worktree", "add", "-q", inner, "feature")
			if err := os.Symlink(inner, link); err != nil {
				t.Fatal(err)
			}
			for path, branch := range map[string]string{outer: "main", inner: "feature", link: "feature"} {
				if r, err := GetRepoStatus(path); err != nil || r.Branch != branch {
					t.Errorf("status of %q = branch %q, %v, want %s", path, r.Branch, err, branch)
				}
			}
			if err := Checkout(link, "other", nil); err != nil {
				t.Errorf("checkout in a usable checkout: %v", err)
			}

			dotGit := filepath.Join(inner, ".git")
			for _, state := range []string{"missing", "empty"} {
				if err := os.RemoveAll(dotGit); err != nil {
					t.Fatal(err)
				}
				if state == "empty" {
					if err := os.Mkdir(dotGit, 0o755); err != nil {
						t.Fatal(err)
					}
				}
				for _, path := range []string{inner, link} {
					_, statusErr := GetRepoStatus(path)
					_, commitsErr := RecentCommits(path, 1)
					for name, err := range map[string]error{
						"check":    CheckRepo(path),
						"status":   statusErr,
						"commits":  commitsErr,
						"push":     Push(path, nil),
						"pull":     Pull(path, nil),
						"checkout": Checkout(path, "feature", nil),
						"fetch":    Fetch(path),
					} {
						if err == nil || !strings.Contains(err.Error(), "not a usable checkout") {
							t.Errorf("%s in %q with %s .git: error = %v, want a refusal", name, path, state, err)
						}
					}
				}
			}
			if got := gitCmd(t, remote, "rev-parse", "main"); got != pushed {
				t.Error("the push sent the commits of the outer repo")
			}
			if got := gitCmd(t, outer, "branch", "--show-current"); got != "main" {
				t.Errorf("outer repo is on %s, want main", got)
			}
		})
	}
}

// The .git can disappear after the check. The command must not search for another
// repo then.
func TestCommandIsBoundToItsRepo(t *testing.T) {
	for _, dir := range []string{"outer", "team" + string(os.PathListSeparator) + "archive"} {
		for _, worktree := range []bool{false, true} {
			outer := filepath.Join(t.TempDir(), dir)
			inner := filepath.Join(outer, "inner")
			gitCmd(t, "", "init", "-q", outer)
			if worktree {
				gitCmd(t, outer, "-c", "user.name=Grove Test", "-c", "user.email=grove@example.test", "commit", "-q", "--allow-empty", "-m", "initial")
				gitCmd(t, outer, "worktree", "add", "-q", inner)
			} else {
				gitCmd(t, "", "init", "-q", inner)
			}
			cmd := newCommand(t.Context(), inner, "git", "rev-parse", "--absolute-git-dir")
			if err := os.RemoveAll(filepath.Join(inner, ".git")); err != nil {
				t.Fatal(err)
			}
			out, err := cmd.Output()
			if err == nil && sameFile(strings.TrimSpace(string(out)), filepath.Join(outer, ".git")) {
				t.Errorf("%s, worktree %v: git used the outer repo", dir, worktree)
			}
		}
	}
}

// A symlink in the path can be switched after the check, as deployments do.
func TestCommandStaysInTheCheckedDirectory(t *testing.T) {
	root := t.TempDir()
	app := filepath.Join(root, "v1", "app")
	gitCmd(t, "", "init", "-q", app)
	gitCmd(t, "", "init", "-q", filepath.Join(root, "v2"))
	if err := os.Mkdir(filepath.Join(root, "v2", "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	current := filepath.Join(root, "current")
	if err := os.Symlink("v1", current); err != nil {
		t.Fatal(err)
	}
	cmd := newCommand(t.Context(), filepath.Join(current, "app"), "git", "rev-parse", "--absolute-git-dir")
	if err := os.Remove(current); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("v2", current); err != nil {
		t.Fatal(err)
	}
	out, err := cmd.Output()
	if err != nil || !sameFile(strings.TrimSpace(string(out)), filepath.Join(app, ".git")) {
		t.Errorf("git used %q, %v, want the repo of v1", out, err)
	}
}

// A hook that works in another repo would use the wrong one if it inherited GIT_DIR.
func TestHooksOfAnOrdinaryCheckoutGetNoGitDir(t *testing.T) {
	path := t.TempDir()
	gitCmd(t, path, "init", "-q")
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{path, link} {
		cmd := newCommand(t.Context(), dir, "git", "status")
		if cmd.Err != nil {
			t.Fatal(cmd.Err)
		}
		for _, v := range cmd.Env {
			if strings.HasPrefix(v, "GIT_DIR=") {
				t.Errorf("%s: the command has %s", dir, v)
			}
		}
	}
}
