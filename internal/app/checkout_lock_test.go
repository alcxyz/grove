package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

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
