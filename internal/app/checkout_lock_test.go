package app

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	gitpkg "github.com/alcxyz/grove/internal/git"
	"github.com/alcxyz/grove/internal/model"
)

// lockTestModel lists one checkout twice, by its own path and through a symlink.
// The checkout has the branches main, which is checked out, and feature.
func lockTestModel(t *testing.T) Model {
	t.Helper()
	root := t.TempDir()
	path, link := filepath.Join(root, "app"), filepath.Join(root, "link")
	for _, args := range [][]string{
		{"init", "-q", "-b", "main", path},
		{"-C", path, "-c", "user.name=Grove Test", "-c", "user.email=grove@example.test", "commit", "-q", "--allow-empty", "-m", "initial"},
		{"-C", path, "branch", "feature"},
	} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	// Only looked up here: the tests never run the command that starts it.
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "lazygit"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	m := newTestModel()
	m.loading = false
	m.showSplash = false
	for _, p := range []string{path, link} {
		m.repos = append(m.repos, model.Repo{Name: filepath.Base(p), Path: p, Profile: "test"})
		m.branches = append(m.branches, model.BranchInfo{Repo: "org/" + filepath.Base(p), RepoPath: p, Profile: "test", Name: "feature"})
	}
	return m
}

// headOf reads HEAD without starting git, which is slow in a loop.
func headOf(t *testing.T, path string) string {
	t.Helper()
	head, err := os.ReadFile(filepath.Join(path, ".git", "HEAD"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(head))
}

// pressOn presses key on the row of the checkout at path, on the given tab or in
// the detail pane with an item of the given section selected.
func pressOn(m Model, t tab, path string, key tea.KeyMsg) (Model, tea.Cmd) {
	m.activeTab = t
	for i, id := range m.selectionKeys() {
		if strings.Contains(id, "\x00"+path) {
			m.cursor = i
		}
	}
	result, cmd := m.Update(key)
	return result.(Model), cmd
}

func pressInDetail(m Model, section detailSect, repo model.Repo, key tea.KeyMsg) (Model, tea.Cmd) {
	m.showDetail = true
	m.detailRepo = repo
	m.detailBranches = []string{"main"}
	m.buildDetailItems()
	for i, item := range m.detailItems {
		if item.Section == section {
			m.detailCursor = i
		}
	}
	result, cmd := m.Update(key)
	return result.(Model), cmd
}

// A pull, a push and a lazygit session on one checkout never overlap, whichever
// starts first and whichever path leads to the checkout.
func TestCheckoutCommandsNeverOverlap(t *testing.T) {
	base := lockTestModel(t)
	path := base.repos[0].Path
	space := tea.KeyMsg{Type: tea.KeySpace, Runes: []rune(" ")}
	pull := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("p")}
	push := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("P")}
	actions := []struct {
		name  string
		start func(m Model, repo model.Repo) (Model, tea.Cmd)
	}{
		{"pull", func(m Model, r model.Repo) (Model, tea.Cmd) { return pressOn(m, tabDashboard, r.Path, pull) }},
		{"push", func(m Model, r model.Repo) (Model, tea.Cmd) { return pressOn(m, tabDashboard, r.Path, push) }},
		{"lazygit", func(m Model, r model.Repo) (Model, tea.Cmd) { return pressOn(m, tabDashboard, r.Path, space) }},
		{"branch", func(m Model, r model.Repo) (Model, tea.Cmd) { return pressOn(m, tabBranches, r.Path, space) }},
		{"lazygit in details", func(m Model, r model.Repo) (Model, tea.Cmd) { return pressInDetail(m, detailLocalBranch, r, space) }},
		{"branch in details", func(m Model, r model.Repo) (Model, tea.Cmd) { return pressInDetail(m, detailRemoteBranch, r, space) }},
	}
	for _, first := range actions {
		m, cmd := first.start(base, base.repos[0])
		if cmd == nil || len(m.locks) != 1 {
			t.Fatalf("%s did not start: %q", first.name, m.statusMsg)
		}
		before := headOf(t, path)
		m.loading = false // another load can end meanwhile
		m.showDetail = false
		for _, second := range actions {
			for _, repo := range base.repos {
				blocked, cmd := second.start(m, repo)
				if cmd != nil || !strings.Contains(blocked.statusMsg, "is busy") {
					t.Errorf("%s during %s through %s: started = %t, status = %q", second.name, first.name, repo.Path, cmd != nil, blocked.statusMsg)
				}
			}
			if got := headOf(t, path); got != before {
				t.Fatalf("%s during %s moved HEAD from %q to %q", second.name, first.name, before, got)
			}
		}

		result, _ := m.Update(checkoutDoneMsg{lock: m.locks[0], result: statusMsg("done")})
		m = result.(Model)
		if len(m.locks) != 0 || m.statusMsg != "done" {
			t.Errorf("after %s: locks = %d, status = %q; want none, done", first.name, len(m.locks), m.statusMsg)
		}
		if out, err := exec.Command("git", "-C", path, "checkout", "-q", "main").CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}
}

func TestCheckoutIsReleasedWhenTheCommandFails(t *testing.T) {
	m := lockTestModel(t)
	path := m.repos[0].Path
	m.branches = []model.BranchInfo{{Repo: "org/app", RepoPath: path, Profile: "test", Name: "not-fetched"}}
	space := tea.KeyMsg{Type: tea.KeySpace, Runes: []rune(" ")}
	for name, start := range map[string]func() (Model, tea.Cmd){
		"pull": func() (Model, tea.Cmd) {
			return pressOn(m, tabDashboard, path, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("p")})
		},
		"push": func() (Model, tea.Cmd) {
			return pressOn(m, tabDashboard, path, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("P")})
		},
		"branch": func() (Model, tea.Cmd) { return pressOn(m, tabBranches, path, space) },
	} {
		started, cmd := start()
		if cmd == nil {
			t.Fatalf("%s started nothing: %q", name, started.statusMsg)
		}
		result, _ := started.Update(cmd())
		if got := result.(Model); len(got.locks) != 0 || !strings.Contains(got.statusMsg, "failed: ") {
			t.Errorf("after a failed %s: locks = %d, status = %q", name, len(got.locks), got.statusMsg)
		}
	}
}

func TestCheckoutIsLockedForOtherProcesses(t *testing.T) {
	first := lockTestModel(t)
	path, link := first.repos[0].Path, first.repos[1].Path
	skipWithoutDirLocks(t, path)
	second := first // shares no lock with first, like another grove
	pull := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("p")}
	space := tea.KeyMsg{Type: tea.KeySpace, Runes: []rune(" ")}

	first, _ = pressOn(first, tabDashboard, path, pull)
	blocked, cmd := pressOn(second, tabBranches, link, space)
	if cmd != nil || !strings.Contains(blocked.statusMsg, "another grove") || headOf(t, path) != "ref: refs/heads/main" {
		t.Errorf("branch switch during a pull elsewhere: started = %t, status = %q, HEAD = %q", cmd != nil, blocked.statusMsg, headOf(t, path))
	}

	first.unlockCheckout(first.locks[0])
	if after, cmd := pressOn(second, tabBranches, link, space); cmd == nil {
		t.Errorf("branch switch after the pull ended was refused: %q", after.statusMsg)
	}
}

// Git keeps running when grove is killed. The checkout must stay locked, and git
// must be able to finish. The test runs itself again as the grove to kill, with the
// action and the checkout as extra arguments.
func TestGitFinishesWithoutGrove(t *testing.T) {
	if args := flag.Args(); len(args) == 2 {
		t.Setenv("GIT_ALLOW_PROTOCOL", "file")
		path := args[1]
		dir, _ := lockDir(path)
		var err error
		switch args[0] {
		case "pull":
			err = gitpkg.Pull(path, dir)
		case "push":
			err = gitpkg.Push(path, dir)
		case "branch switch":
			err = gitpkg.Checkout(path, "feature", dir)
		}
		t.Fatalf("%s ended before this process was killed: %v", args[0], err)
	}

	path := lockTestModel(t).repos[0].Path
	skipWithoutDirLocks(t, path)
	files := t.TempDir()
	started, finish := filepath.Join(files, "started"), filepath.Join(files, "finish")
	pulled := filepath.Join(files, "pulled")
	remote, hooks := filepath.Join(files, "remote.git"), filepath.Join(files, "hooks")
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	git := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", path}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	localHead := func() string {
		t.Helper()
		out, err := exec.Command("git", "-C", path, "rev-parse", "HEAD").Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(name, content string, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(name, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
	}
	notes := filepath.Join(path, "notes.txt")
	git("config", "user.name", "Grove Test")
	git("config", "user.email", "grove@example.test")
	git("init", "-q", "--bare", remote)
	git("remote", "add", "origin", remote)
	write(notes, "committed\n", 0o644)
	git("add", ".")
	git("commit", "-q", "-m", "add notes")
	git("branch", "-f", "feature")
	write(filepath.Join(path, "new.txt"), "new\n", 0o644)
	git("add", ".")
	git("commit", "-q", "-m", "add new")
	git("push", "-q", "-u", "origin", "main")
	git("reset", "-q", "--hard", "HEAD~1")

	// Git runs this script in the middle of each command: a pull runs it while it
	// writes new.txt.
	script := "#!/bin/sh\n: > '" + started + "'\ni=0\nwhile ! [ -e '" + finish + "' ] && [ $i -lt 500 ]; do sleep 0.02; i=$((i+1)); done\n"
	if err := os.Mkdir(hooks, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"post-checkout", "pre-push", "smudge"} {
		write(filepath.Join(hooks, name), script, 0o755)
	}
	git("config", "core.hooksPath", hooks)
	git("config", "filter.slow.smudge", "'"+filepath.Join(hooks, "smudge")+"' && cat")
	write(filepath.Join(path, ".git", "info", "attributes"), "new.txt filter=slow\n", 0o644)
	write(filepath.Join(hooks, "post-merge"), "#!/bin/sh\n: > '"+pulled+"'\n", 0o755)
	write(notes, "local change\n", 0o644)

	for _, action := range []string{"pull", "push", "branch switch"} {
		if action == "push" {
			git("commit", "-q", "--allow-empty", "-m", "third")
		}
		grove := exec.Command(os.Args[0], "-test.run=^TestGitFinishesWithoutGrove$", action, path)
		if err := grove.Start(); err != nil {
			t.Fatal(err)
		}
		waitFor(t, action+" to start", func() bool { _, err := os.Stat(started); return err == nil })
		if err := grove.Process.Kill(); err != nil {
			t.Fatal(err)
		}
		_ = grove.Wait() // reports the kill
		if again, err := lockDir(path); !errors.Is(err, errDirLocked) {
			unlockDir(again)
			t.Errorf("%s: the checkout is free while git still runs", action)
		}
		write(finish, "", 0o644)
		waitFor(t, "the checkout to be free after a "+action, func() bool {
			again, _ := lockDir(path)
			if again != nil {
				unlockDir(again)
			}
			return again != nil
		})
		if got, err := os.ReadFile(notes); err != nil || string(got) != "local change\n" {
			t.Errorf("after a %s: notes.txt = %q, %v; want the local change", action, got, err)
		}
		if _, err := os.Stat(filepath.Join(path, "new.txt")); (err == nil) != (action != "branch switch") {
			t.Errorf("git did not finish the %s: new.txt: %v", action, err)
		}
		if _, err := os.Stat(pulled); err != nil {
			t.Errorf("git did not finish the pull: %v", err)
		}
		if action == "push" {
			git("--git-dir", remote, "merge-base", "--is-ancestor", localHead(), "main")
		}
		for _, file := range []string{started, finish} {
			if err := os.Remove(file); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestCheckoutThatCannotBeLockedIsRefused(t *testing.T) {
	m := lockTestModel(t)
	path := m.repos[0].Path
	skipWithoutDirLocks(t, path)
	if err := os.Chmod(path, 0o300); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o755) })
	if dir, err := os.Open(path); err == nil {
		_ = dir.Close()
		t.Skip("this user can read every directory")
	}
	for _, key := range []string{"p", "P"} {
		got, cmd := pressOn(m, tabDashboard, path, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)})
		if cmd != nil || len(got.locks) != 0 || !strings.Contains(got.statusMsg, "cannot be locked") {
			t.Errorf("%s: started = %t, status = %q", key, cmd != nil, got.statusMsg)
		}
	}
}

// Git can leave a daemon behind that still has the directory open.
func TestUnlockDirFreesInheritedLock(t *testing.T) {
	path := t.TempDir()
	skipWithoutDirLocks(t, path)
	dir, _ := lockDir(path)
	daemon := exec.Command("sleep", "60")
	daemon.ExtraFiles = []*os.File{dir}
	if err := daemon.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = daemon.Process.Kill(); _ = daemon.Wait() }()
	unlockDir(dir)
	again, err := lockDir(path)
	if err != nil {
		t.Fatalf("the directory is still locked: %v", err)
	}
	unlockDir(again)
}

func skipWithoutDirLocks(t *testing.T, path string) {
	t.Helper()
	dir, _ := lockDir(path)
	if dir == nil {
		t.Skip("this file system has no directory locks")
	}
	unlockDir(dir)
}

func waitFor(t *testing.T, what string, done func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); !done(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

// Lazygit would open the repo around a checkout that has lost its own.
func TestLazygitNeedsAUsableCheckout(t *testing.T) {
	m := lockTestModel(t)
	path := m.repos[0].Path
	if out, err := exec.Command("git", "init", "-q", filepath.Dir(path)).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	if err := os.RemoveAll(filepath.Join(path, ".git")); err != nil {
		t.Fatal(err)
	}
	cmd := m.openLazygit(path)
	if cmd == nil {
		t.Fatalf("no command, status %q", m.statusMsg)
	}
	msg, ok := cmd().(checkoutDoneMsg)
	if !ok {
		t.Fatal("lazygit was started")
	}
	if text := fmt.Sprint(msg.result); !strings.Contains(text, "not a git repository") {
		t.Errorf("result = %q, want the error of git", text)
	}
}
