package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/alcxyz/grove/internal/model"
)

// Timeouts for git invocations. Network operations get longer because large
// fetches and pushes are legitimately slow. Variables so tests can shorten them.
var (
	localTimeout   = time.Minute
	networkTimeout = 5 * time.Minute
)

func run(dir string, args ...string) (string, error) {
	return runWithTimeout(localTimeout, dir, args...)
}

// runWithTimeout runs git without access to the terminal: grove owns it while
// the TUI is active, so prompts would hang the command or corrupt the screen.
// Errors include git's own explanation from stderr.
func runWithTimeout(timeout time.Duration, dir string, args ...string) (string, error) {
	out, err := runCommand(timeout, dir, "", "git", args...)
	return strings.TrimSpace(out), err
}

// errTimedOut marks a command that was killed at its time limit.
var errTimedOut = errors.New("timed out")

// ClearRepoEnv removes inherited variables that point git at one repo. Grove works
// in many, so they would send every command to the wrong one.
func ClearRepoEnv() {
	for _, name := range []string{
		"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE", "GIT_NAMESPACE",
		"GIT_PREFIX", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES",
	} {
		_ = os.Unsetenv(name) // fails only for an invalid name
	}
}

// runCommand runs name with input on stdin and returns its raw output. At the
// timeout the command and every process it started are killed.
func runCommand(timeout time.Duration, dir, input, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := newCommand(ctx, dir, name, args...)
	if input != "" {
		cmd.Stdin = strings.NewReader(input)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", commandError(ctx, timeout, err, stderr.String(), name, args)
	}
	return string(out), nil
}

// runChange runs a git command that changes the checkout at path or depends on its
// branch. Such a command must finish even if grove ends before it, so it has no pipe
// to grove: git would die writing to it after grove ended. dir is the open directory
// of the checkout, or nil. The command fails if path leads to another directory by
// now. It also inherits dir, so that a lock on it lasts until the command ends.
func runChange(dir *os.File, path string, args ...string) error {
	stderr, err := os.CreateTemp("", "grove-git-")
	if err != nil {
		return err
	}
	// Removed right away so that nothing stays behind if grove ends. Windows can
	// only remove it after it is closed.
	_ = os.Remove(stderr.Name())
	defer func() {
		_ = stderr.Close()
		_ = os.Remove(stderr.Name())
	}()
	ctx, cancel := context.WithTimeout(context.Background(), networkTimeout)
	defer cancel()
	cmd := newCommand(ctx, path, "git", args...)
	cmd.Stderr = stderr
	if dir != nil {
		if runtime.GOOS != "windows" { // which cannot pass on open files, nor lock them
			cmd.ExtraFiles = []*os.File{dir}
		}
		// This is the last step before git starts, which then goes by the path itself.
		if cmd.Err == nil && !isDir(dir, cmd.Dir) {
			return fmt.Errorf("%s was replaced by another directory", path)
		}
	}
	if err := cmd.Run(); err != nil {
		text, _ := io.ReadAll(io.NewSectionReader(stderr, 0, 1<<20))
		return commandError(ctx, networkTimeout, err, string(text), "git", args)
	}
	return nil
}

// newCommand prepares a command without access to the terminal. If dir is given, it
// is the root of a checkout, and the command runs there on the repo of that checkout.
func newCommand(ctx context.Context, dir, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	// stderrSummary reads untranslated messages. LANGUAGE changes only those, not
	// the character encoding.
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LANGUAGE=C")
	detachFromTerminal(cmd)
	// Stop waiting on output pipes shortly after cancellation even if a
	// helper process survived the kill.
	cmd.WaitDelay = 5 * time.Second
	if dir != "" {
		if err := UseRepo(cmd, dir); err != nil {
			cmd.Err = err // returned instead of starting the command
		}
	}
	return cmd
}

// UseRepo makes cmd run in dir, the root of a checkout, on the repo of that checkout.
// Left to search, git would use the repo around dir if the .git there is gone, even if
// that happens after this check.
func UseRepo(cmd *exec.Cmd, dir string) error {
	root, gitDir, err := findRepo(dir)
	if err != nil {
		return err
	}
	cmd.Dir = root
	env := cmd.Environ()
	// The usual .git directory: keep git from searching above the checkout. The limit
	// is compared as text, so it is taken from the answer of git. It is a list, so it
	// cannot name a path that holds a list separator.
	checkout := filepath.Dir(gitDir)
	parent := filepath.Dir(checkout)
	if filepath.Base(gitDir) == ".git" && sameFile(checkout, root) && !strings.ContainsRune(parent, os.PathListSeparator) {
		limits := parent
		if inherited := os.Getenv("GIT_CEILING_DIRECTORIES"); inherited != "" {
			limits += string(os.PathListSeparator) + inherited
		}
		cmd.Env = append(env, "GIT_CEILING_DIRECTORIES="+limits)
		return nil
	}
	// Otherwise name the repo. Hooks inherit this and would use it in other repos too,
	// but in a linked worktree or a submodule git sets it for them anyway.
	cmd.Env = append(env, "GIT_DIR="+gitDir)
	return nil
}

// CheckRepo returns an error if dir is not the root of a usable checkout.
func CheckRepo(dir string) error {
	_, _, err := findRepo(dir)
	return err
}

// findRepo returns the path of dir and of the repo that its .git is or names. Both are
// absolute, and the first has no symlinks that could later lead elsewhere.
func findRepo(dir string) (root, gitDir string, err error) {
	if root, err = filepath.Abs(dir); err != nil {
		return "", "", err
	}
	if root, err = filepath.EvalSymlinks(root); err != nil {
		return "", "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), localTimeout)
	defer cancel()
	// The first answer is the repo that git finds from dir, which includes its check
	// of the owner. The second is the one of .git, and an error if that is unusable.
	// Its path is absolute because git first moves to the root of the repo it found.
	args := []string{"rev-parse", "--absolute-git-dir", "--resolve-git-dir", filepath.Join(root, ".git")}
	cmd := newCommand(ctx, "", "git", args...)
	cmd.Dir = root
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", "", fmt.Errorf("not a usable checkout: %w", commandError(ctx, localTimeout, err, stderr.String(), "git", args))
	}
	// The answers are on a line each, but a path can hold line breaks too.
	answers := strings.TrimSuffix(string(out), "\n")
	for i, c := range answers {
		if c == '\n' && sameFile(answers[:i], answers[i+1:]) {
			return root, answers[:i], nil
		}
	}
	return "", "", fmt.Errorf("not a usable checkout: git uses the repo around %s", root)
}

// isDir reports whether path still leads to the open directory dir.
func isDir(dir *os.File, path string) bool {
	info, err := dir.Stat()
	if err != nil {
		return false
	}
	pathInfo, err := os.Stat(path)
	return err == nil && os.SameFile(info, pathInfo)
}

func sameFile(a, b string) bool {
	infoA, err := os.Stat(a)
	if err != nil {
		return false
	}
	infoB, err := os.Stat(b)
	return err == nil && os.SameFile(infoA, infoB)
}

// commandError describes the failure of a command in one short line, because the
// status line has no room for more. It names only the subcommand.
func commandError(ctx context.Context, timeout time.Duration, err error, stderr, name string, args []string) error {
	for len(args) > 2 && args[0] == "-c" {
		args = args[2:]
	}
	cmdLine := name
	if len(args) > 0 {
		cmdLine += " " + args[0]
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("%s: %w after %s", cmdLine, errTimedOut, timeout)
	}
	if msg := stderrSummary(stderr); msg != "" {
		return fmt.Errorf("%s: %s", cmdLine, msg)
	}
	return fmt.Errorf("%s: %w", cmdLine, err)
}

// stderrSummary picks the most useful line of git's stderr: the first
// "fatal:" or "error:" line, otherwise the first line that is not a hint. When it
// introduces a list, such as the files in the way of a merge, the first entry
// comes first, because the status line cuts off long messages.
func stderrSummary(stderr string) string {
	first := ""
	lines := strings.Split(stderr, "\n")
	for i, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "hint:") {
			continue
		}
		if strings.HasPrefix(line, "fatal:") || strings.HasPrefix(line, "error:") {
			if strings.HasSuffix(line, ":") && i+1 < len(lines) {
				if entry := strings.TrimSpace(lines[i+1]); entry != "" {
					return entry + ": " + strings.TrimSuffix(line, ":")
				}
			}
			return line
		}
		if first == "" {
			first = line
		}
	}
	return first
}

// hasNoCommits reports whether HEAD names a branch without commits, as in a
// new repository. History commands fail there although nothing is wrong.
func hasNoCommits(path string) bool {
	if _, err := run(path, "symbolic-ref", "-q", "HEAD"); err != nil {
		return false
	}
	_, err := run(path, "rev-parse", "-q", "--verify", "HEAD")
	return err != nil && !errors.Is(err, errTimedOut)
}

// GetRepoStatus returns what could be read even when it also returns an error.
func GetRepoStatus(path string) (model.Repo, error) {
	name := filepath.Base(path)
	r := model.Repo{Name: name, Path: path}

	branch, err := CurrentBranch(path)
	if err != nil {
		return r, err
	}
	r.Branch = branch

	status, err := run(path, "status", "--porcelain")
	if err != nil {
		return r, err
	}
	r.Dirty = status != ""

	// ahead/behind
	revList, _ := run(path, "rev-list", "--left-right", "--count", "HEAD...@{upstream}")
	if revList != "" {
		parts := strings.Fields(revList)
		if len(parts) == 2 {
			r.Ahead, _ = strconv.Atoi(parts[0])
			r.Behind, _ = strconv.Atoi(parts[1])
		}
	}

	// last commit
	logLine, _ := run(path, "log", "-1", "--format=%aI\t%an")
	if logLine != "" {
		parts := strings.SplitN(logLine, "\t", 2)
		if len(parts) == 2 {
			r.LastCommit, _ = time.Parse(time.RFC3339, parts[0])
			r.LastAuthor = parts[1]
		}
	}

	return r, nil
}

func RecentCommits(path string, n int) ([]model.Commit, error) {
	out, err := run(path, "log", fmt.Sprintf("-%d", n), "--format=%h\t%s\t%an\t%aI")
	if err != nil {
		if hasNoCommits(path) {
			return nil, nil
		}
		return nil, err
	}
	if out == "" {
		return nil, nil
	}
	lines := strings.Split(out, "\n")
	commits := make([]model.Commit, 0, len(lines))
	for _, line := range lines {
		parts := strings.SplitN(line, "\t", 4)
		if len(parts) < 4 {
			continue
		}
		t, _ := time.Parse(time.RFC3339, parts[3])
		commits = append(commits, model.Commit{
			Hash:    parts[0],
			Subject: parts[1],
			Author:  parts[2],
			Date:    t,
		})
	}
	return commits, nil
}

func LocalBranches(path string) ([]string, error) {
	out, err := run(path, "branch", "--format=%(refname:short)")
	if err != nil {
		return nil, err
	}
	if out == "" {
		return nil, nil
	}
	return strings.Split(out, "\n"), nil
}

// CommitDiff returns the full patch for a single commit (git show), no color.
func CommitDiff(repoPath, hash string) (string, error) {
	return run(repoPath, "show", "--stat", "--patch", "--no-color", hash)
}

// diffPager returns the user's configured diff pager.
// Priority: GIT_PAGER env → git config core.pager → PAGER env → ""
func diffPager(repoPath string) string {
	if p := os.Getenv("GIT_PAGER"); p != "" {
		return p
	}
	if out, err := run(repoPath, "config", "core.pager"); err == nil && out != "" {
		return out
	}
	if p := os.Getenv("PAGER"); p != "" {
		return p
	}
	return ""
}

// runThroughDelta pipes git output through delta (or bat) with no paging.
// Unknown pagers fall through and the original input is returned.
func runThroughDelta(pagerCmd, input string, width int) (string, error) {
	base := filepath.Base(strings.Fields(pagerCmd)[0])
	var args []string
	switch base {
	case "delta":
		args = []string{"--paging=never", fmt.Sprintf("--width=%d", width)}
	case "bat":
		args = []string{"--paging=never", "--color=always", "--plain"}
	default:
		return input, nil
	}
	out, err := runCommand(localTimeout, "", input, base, args...)
	if err != nil {
		return input, nil // pager failed or timed out; fall back to original
	}
	return out, nil
}

// CommitDiffFormatted returns the patch for a commit, optionally processed
// through the user's configured diff pager.
// Returns (content, preColored, error). preColored=true means the content
// already contains ANSI escape sequences and should not be re-colored.
func CommitDiffFormatted(repoPath, hash string, width int) (string, bool, error) {
	pager := diffPager(repoPath)
	if pager == "" {
		content, err := CommitDiff(repoPath, hash)
		return content, false, err
	}
	// Produce colored git output for the pager
	out, err := runCommand(localTimeout, repoPath, "", "git", "show", "--stat", "--patch", "--color=always", hash)
	if errors.Is(err, errTimedOut) {
		return "", false, err
	}
	if err != nil {
		// Fallback to plain diff
		content, err2 := CommitDiff(repoPath, hash)
		return content, false, err2
	}
	result, _ := runThroughDelta(pager, out, width)
	return result, true, nil
}

// CommitCount returns the total number of commits reachable from HEAD.
func CommitCount(path string) (int, error) {
	out, err := run(path, "rev-list", "--count", "HEAD")
	if err != nil {
		if hasNoCommits(path) {
			return 0, nil
		}
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(out))
}

// Contributors returns the number of unique commit authors (excluding merges).
func Contributors(path string) (int, error) {
	out, err := run(path, "shortlog", "-sn", "--no-merges", "HEAD")
	if err != nil {
		if hasNoCommits(path) {
			return 0, nil
		}
		return 0, err
	}
	if out == "" {
		return 0, nil
	}
	return len(strings.Split(strings.TrimSpace(out), "\n")), nil
}

// MergedRemoteBranches returns a set of remote branch names that have been
// merged into origin/<defaultBranch>.  Uses local git objects so it is fast
// and works offline after a fetch.
func MergedRemoteBranches(path, defaultBranch string) (map[string]bool, error) {
	out, err := run(path, "branch", "-r", "--merged", "origin/"+defaultBranch)
	if err != nil {
		return nil, err
	}
	merged := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		name := strings.TrimSpace(line)
		// strip "origin/" prefix; skip HEAD pseudo-ref
		if after, ok := strings.CutPrefix(name, "origin/"); ok && after != "HEAD" {
			merged[after] = true
		}
	}
	return merged, nil
}

// CurrentBranch returns the current branch name (or "HEAD" if detached).
func CurrentBranch(path string) (string, error) {
	if branch, err := checkedOutBranch(path); err == nil {
		return branch, nil
	}
	return run(path, "rev-parse", "--abbrev-ref", "HEAD")
}

// checkedOutBranch returns the current branch name, or an error if detached. It
// reads the full ref, because rev-parse --abbrev-ref prints "heads/<name>" when a
// tag has the same name as the branch, and without run, which trims spaces that
// can be part of a name.
func checkedOutBranch(path string) (string, error) {
	ref, err := runCommand(localTimeout, path, "", "git", "symbolic-ref", "-q", "HEAD")
	if err != nil {
		return "", fmt.Errorf("no branch is checked out: %w", err)
	}
	branch, ok := strings.CutPrefix(strings.TrimSuffix(ref, "\n"), "refs/heads/")
	if !ok || branch == "" {
		return "", errors.New("no branch is checked out")
	}
	return branch, nil
}

// HeadCommit returns the full hash of the commit HEAD points to.
func HeadCommit(path string) (string, error) {
	return run(path, "rev-parse", "HEAD")
}

// Checkout switches to the named branch or commit without losing local files.
// The "--" keeps git from reading a branch it does not know as a path, which
// would discard the uncommitted changes there. Git also overwrites ignored
// files by default, and would take a name such as "-f" for an option. Submodules
// stay as they are, because updating them discards untracked files in them. It gets
// the network timeout because hooks and LFS smudge filters may download content.
func Checkout(path, branch string, lock *os.File) error {
	if strings.HasPrefix(branch, "-") {
		return fmt.Errorf("invalid branch name %q", branch)
	}
	return runChange(lock, path, "checkout", "--no-recurse-submodules", "--no-overwrite-ignore", branch, "--")
}

func Fetch(path string) error {
	_, err := runWithTimeout(networkTimeout, path, "fetch", "--quiet")
	return err
}

// Pull runs git pull without letting it overwrite ignored files that the new
// commits track, which it does by default. Git pull has no option for this, but
// the merge it runs reads the merge options of the checked-out branch, which are
// set for this one command. Before Git 2.33.1 a configured rebase could still run
// instead of the merge. The branch must not change while it runs, so git gets lock,
// see runChange.
func Pull(path string, lock *os.File) error {
	branch, err := checkedOutBranch(path)
	if err != nil {
		return err
	}
	key := "branch." + branch + ".mergeOptions"
	configured, err := run(path, "config", "--default", "", "--get", key)
	if err != nil {
		return err
	}
	// Configured options could undo or hide the protection, and git ends the key
	// of a -c setting at the first "=".
	if configured != "" {
		return fmt.Errorf("it could overwrite ignored files, because branch %s has its own mergeOptions", branch)
	}
	if strings.Contains(branch, "=") {
		return fmt.Errorf("it could overwrite ignored files, because branch %s has = in its name", branch)
	}
	// A stash made before the pull would delete an ignored directory that is in the
	// place of a tracked file. Before Git 2.27 the option --no-autostash was only
	// valid for a rebase, so this uses the settings.
	return runChange(lock, path, "-c", key+"=--no-overwrite-ignore", "-c", "merge.autoStash=false", "-c", "pull.autoStash=false", "pull", "--ff-only", "--no-rebase")
}

// Push runs git push, which gets lock, see runChange.
func Push(path string, lock *os.File) error {
	return runChange(lock, path, "push")
}
