package app

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/alcxyz/grove/internal/config"
	"github.com/alcxyz/grove/internal/model"
	"github.com/alcxyz/grove/internal/ui"
)

// newTestModel returns a Model with sensible defaults for testing.
func newTestModel() Model {
	return New(Options{
		Cfg: config.Config{
			Profiles:    []config.Profile{{Name: "test", Owner: "org", BasePaths: []string{"/tmp"}}},
			RefreshSecs: 300,
		},
		Version:   "0.1.0",
		StatusMsg: "testing",
		LogPath:   "/tmp/grove.log",
		CacheDir:  "/tmp/grove-cache",
		CacheKey:  "test-key",
	})
}

// sendKey feeds a key press through Update and returns the resulting model.
func sendKey(m Model, key string) Model {
	result, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)})
	return result.(Model)
}

// sendSpecialKey feeds a special key (esc, enter, ctrl+c, etc.) through Update.
func sendSpecialKey(m Model, kt tea.KeyType) (Model, tea.Cmd) {
	result, cmd := m.Update(tea.KeyMsg{Type: kt})
	return result.(Model), cmd
}

// ── New constructor ──────────────────────────────────────────────────────

func TestNewDefaults(t *testing.T) {
	m := newTestModel()

	if !m.loading {
		t.Error("new model should be loading")
	}
	if !m.grouped {
		t.Error("new model should default to grouped view")
	}
	if !m.autoRefresh {
		t.Error("new model should default to auto-refresh on")
	}
	if m.cycleIdx != -1 {
		t.Errorf("cycleIdx should be -1, got %d", m.cycleIdx)
	}
	if m.version != "0.1.0" {
		t.Errorf("version should be 0.1.0, got %q", m.version)
	}
	if m.activeTab != tabDashboard {
		t.Error("new model should start on dashboard tab")
	}
}

// ── Tab switching ────────────────────────────────────────────────────────

func TestUpdateTabSwitchByNumber(t *testing.T) {
	m := newTestModel()
	m.loading = false

	tests := []struct {
		key  string
		want tab
	}{
		{"2", tabPRs},
		{"3", tabCI},
		{"4", tabBranches},
		{"5", tabActivity},
		{"6", tabIssues},
		{"7", tabMilestones},
		{"1", tabDashboard},
	}
	for _, tt := range tests {
		m = sendKey(m, tt.key)
		if m.activeTab != tt.want {
			t.Errorf("key %q: activeTab = %d, want %d", tt.key, m.activeTab, tt.want)
		}
		if m.cursor != 0 {
			t.Errorf("key %q: cursor should reset to 0, got %d", tt.key, m.cursor)
		}
	}
}

func TestUpdateTabSwitchHL(t *testing.T) {
	m := newTestModel()
	m.loading = false

	// l moves forward
	m = sendKey(m, "l")
	if m.activeTab != tabPRs {
		t.Errorf("l from dashboard: activeTab = %d, want %d", m.activeTab, tabPRs)
	}

	// h moves backward
	m = sendKey(m, "h")
	if m.activeTab != tabDashboard {
		t.Errorf("h from PRs: activeTab = %d, want %d", m.activeTab, tabDashboard)
	}

	// h wraps around
	m = sendKey(m, "h")
	if m.activeTab != tabMilestones {
		t.Errorf("h from dashboard: activeTab = %d, want %d (should wrap)", m.activeTab, tabMilestones)
	}
}

// ── Cursor movement ─────────────────────────────────────────────────────

func TestUpdateCursorMovement(t *testing.T) {
	m := newTestModel()
	m.loading = false
	m.height = 40
	m.repos = make([]model.Repo, 10)
	for i := range m.repos {
		m.repos[i] = model.Repo{Name: "repo", Path: "/tmp/repo", Profile: "test"}
	}

	// j moves down
	m = sendKey(m, "j")
	if m.cursor != 1 {
		t.Errorf("j: cursor = %d, want 1", m.cursor)
	}

	// k moves up
	m = sendKey(m, "k")
	if m.cursor != 0 {
		t.Errorf("k: cursor = %d, want 0", m.cursor)
	}

	// k at top stays at 0
	m = sendKey(m, "k")
	if m.cursor != 0 {
		t.Errorf("k at top: cursor = %d, want 0", m.cursor)
	}

	// G goes to last item
	m = sendKey(m, "G")
	if m.cursor != 9 {
		t.Errorf("G: cursor = %d, want 9", m.cursor)
	}

	// j at bottom clamps to last item
	m = sendKey(m, "j")
	if m.cursor != 9 {
		t.Errorf("j at bottom: cursor = %d, want 9", m.cursor)
	}
}

// ── Filter mode ─────────────────────────────────────────────────────────

func TestUpdateFilterMode(t *testing.T) {
	m := newTestModel()
	m.loading = false

	// / enters filter mode
	m = sendKey(m, "/")
	if !m.filtering {
		t.Error("/ should enter filter mode")
	}
	if m.filterQuery != "" {
		t.Error("filter query should start empty")
	}

	// typing in filter mode appends to query
	m = sendKey(m, "f")
	m = sendKey(m, "o")
	m = sendKey(m, "o")
	if m.filterQuery != "foo" {
		t.Errorf("filter query = %q, want %q", m.filterQuery, "foo")
	}
	if !m.filtering {
		t.Error("should still be in filter mode")
	}

	// enter confirms filter
	m, _ = sendSpecialKey(m, tea.KeyEnter)
	if m.filtering {
		t.Error("enter should exit filter mode")
	}
	if m.filterQuery != "foo" {
		t.Errorf("filter query should be preserved after enter, got %q", m.filterQuery)
	}

	// esc clears filter
	m, _ = sendSpecialKey(m, tea.KeyEscape)
	if m.filterQuery != "" {
		t.Errorf("esc should clear filter query, got %q", m.filterQuery)
	}
}

func TestUpdateFilterBackspace(t *testing.T) {
	m := newTestModel()
	m.loading = false

	m = sendKey(m, "/")
	m = sendKey(m, "a")
	m = sendKey(m, "b")

	// backspace removes last character
	result, _ := m.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	m = result.(Model)

	if m.filterQuery != "a" {
		t.Errorf("backspace: query = %q, want %q", m.filterQuery, "a")
	}
}

func TestUpdateFilterEscInFilterMode(t *testing.T) {
	m := newTestModel()
	m.loading = false

	m = sendKey(m, "/")
	m = sendKey(m, "x")

	// esc in filter mode clears and exits
	m, _ = sendSpecialKey(m, tea.KeyEscape)
	if m.filtering {
		t.Error("esc should exit filter mode")
	}
	if m.filterQuery != "" {
		t.Errorf("esc in filter mode should clear query, got %q", m.filterQuery)
	}
}

// ── Quit ─────────────────────────────────────────────────────────────────

func TestUpdateQuit(t *testing.T) {
	m := newTestModel()
	m.loading = false

	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if cmd == nil {
		t.Fatal("ctrl+c should return a command")
	}
	// tea.Quit returns a special message; verify the command is non-nil.
	msg := cmd()
	if _, ok := msg.(tea.QuitMsg); !ok {
		t.Errorf("ctrl+c should produce QuitMsg, got %T", msg)
	}
}

func TestUpdateQuitQ(t *testing.T) {
	m := newTestModel()
	m.loading = false

	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	if cmd == nil {
		t.Fatal("q should return a command")
	}
	msg := cmd()
	if _, ok := msg.(tea.QuitMsg); !ok {
		t.Errorf("q should produce QuitMsg, got %T", msg)
	}
}

// ── Message handling ────────────────────────────────────────────────────

func TestUpdateReposLoaded(t *testing.T) {
	m := newTestModel()

	repos := []model.Repo{
		{Name: "alpha", Path: "/tmp/alpha"},
		{Name: "bravo", Path: "/tmp/bravo"},
	}
	result, _ := m.Update(reposLoadedMsg{repos: repos})
	m = result.(Model)

	if len(m.repos) != 2 {
		t.Errorf("repos count = %d, want 2", len(m.repos))
	}
	if m.loading {
		t.Error("loading should be false after repos loaded")
	}
}

func TestDashboardLoadsApplyInOrder(t *testing.T) {
	m := newTestModel()
	m.activeTab = tabDashboard

	// The Init load is still pending, so a tick does not start another.
	result, _ := m.Update(tickMsg{})
	m = result.(Model)
	if m.reposSeq != 0 {
		t.Fatalf("tick started a load while one was pending (seq %d)", m.reposSeq)
	}
	result, _ = m.Update(reposLoadedMsg{repos: []model.Repo{{Name: "init", Path: "/tmp/init"}}, seq: 0})
	m = result.(Model)

	// Two overlapping refreshes: the older one finishes last and is dropped.
	result, _ = m.Update(tickMsg{})
	m = result.(Model)
	m = sendKey(m, "r")
	if m.reposSeq != 2 {
		t.Fatalf("reposSeq = %d, want 2", m.reposSeq)
	}
	result, _ = m.Update(reposLoadedMsg{repos: []model.Repo{{Name: "new", Path: "/tmp/new"}}, seq: 2})
	m = result.(Model)
	result, _ = m.Update(reposLoadedMsg{repos: []model.Repo{{Name: "old", Path: "/tmp/old"}}, seq: 1})
	m = result.(Model)
	if len(m.repos) != 1 || m.repos[0].Name != "new" {
		t.Errorf("repos = %+v, want the newest load", m.repos)
	}
}

func TestUpdatePRsLoaded(t *testing.T) {
	m := newTestModel()

	prs := []model.PR{
		{Repo: "org/alpha", Title: "Fix bug", Author: "dev"},
		{Repo: "org/bravo", Title: "Add feature", Author: "dev"},
		{Repo: "org/bravo", Title: "Update docs", Author: "dev"},
	}
	result, _ := m.Update(prsLoadedMsg{prs: prs})
	m = result.(Model)

	if len(m.prs) != 3 {
		t.Errorf("prs count = %d, want 3", len(m.prs))
	}
	if m.loading {
		t.Error("loading should be false after PRs loaded")
	}
	if m.prsLoadedAt.IsZero() {
		t.Error("prsLoadedAt should be set")
	}
}

func TestUpdateBranchesLoadedWithErrors(t *testing.T) {
	m := newTestModel()

	branches := []model.BranchInfo{{Repo: "org/repo", Name: "main"}}
	errs := []string{"repo-x: connection refused"}
	result, _ := m.Update(branchesLoadedMsg{branches: branches, errors: errs})
	m = result.(Model)

	if len(m.branches) != 1 {
		t.Errorf("branches count = %d, want 1", len(m.branches))
	}
	if len(m.errLog[tabBranches]) != 1 {
		t.Errorf("errLog count = %d, want 1", len(m.errLog[tabBranches]))
	}
}

func TestAuthErrorKind(t *testing.T) {
	tests := []struct {
		name string
		errs []string
		want string
	}{
		{
			name: "github",
			errs: []string{"repo [github]: not authenticated: github API returned 401"},
			want: "github",
		},
		{
			name: "forgejo",
			errs: []string{"repo [forgejo https://git.alc.xyz]: not authenticated: https://git.alc.xyz returned 401"},
			want: "forgejo",
		},
		{
			name: "mixed",
			errs: []string{
				"repo-a [github]: not authenticated: github API returned 401",
				"repo-b [forgejo https://git.alc.xyz]: not authenticated: https://git.alc.xyz returned 401",
			},
			want: "mixed",
		},
		{
			name: "none",
			errs: []string{"repo: connection refused"},
			want: "",
		},
	}

	for _, tt := range tests {
		if got := authErrorKind(tt.errs); got != tt.want {
			t.Errorf("%s: authErrorKind() = %q, want %q", tt.name, got, tt.want)
		}
	}
}

// ── Window resize ───────────────────────────────────────────────────────

func TestUpdateWindowResize(t *testing.T) {
	m := newTestModel()

	result, _ := m.Update(tea.WindowSizeMsg{Width: 200, Height: 50})
	m = result.(Model)

	if m.width != 200 {
		t.Errorf("width = %d, want 200", m.width)
	}
	if m.height != 50 {
		t.Errorf("height = %d, want 50", m.height)
	}
}

// ── Grouped toggle ──────────────────────────────────────────────────────

func TestUpdateGroupedToggle(t *testing.T) {
	m := newTestModel()
	m.loading = false

	if !m.grouped {
		t.Fatal("should start grouped")
	}

	// Simulate the gTimeoutMsg that fires after a single 'g' press
	result, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("g")})
	m = result.(Model)
	// Simulate timeout firing
	result, _ = m.Update(gTimeoutMsg{})
	m = result.(Model)

	if m.grouped {
		t.Error("single g + timeout should toggle grouped off")
	}
}

// ── Auto-refresh toggle ─────────────────────────────────────────────────

func TestUpdateAutoRefreshToggle(t *testing.T) {
	m := newTestModel()
	m.loading = false

	if !m.autoRefresh {
		t.Fatal("should start with auto-refresh on")
	}

	m = sendKey(m, "R")
	if m.autoRefresh {
		t.Error("R should toggle auto-refresh off")
	}

	m = sendKey(m, "R")
	if !m.autoRefresh {
		t.Error("R should toggle auto-refresh back on")
	}
}

// ── Sort cycling ─────────────────────────────────────────────────────────

func TestUpdateSortCycle(t *testing.T) {
	m := newTestModel()
	m.loading = false

	// F cycles date sort: off → asc → desc → off
	m = sendKey(m, "F")
	ts := m.tabSort[m.activeTab]
	if ts.Field != "date" || ts.Order != sortAsc {
		t.Errorf("first F: field=%q order=%d, want date/asc", ts.Field, ts.Order)
	}

	m = sendKey(m, "F")
	ts = m.tabSort[m.activeTab]
	if ts.Field != "date" || ts.Order != sortDesc {
		t.Errorf("second F: field=%q order=%d, want date/desc", ts.Field, ts.Order)
	}

	m = sendKey(m, "F")
	ts = m.tabSort[m.activeTab]
	if ts.Field != "" {
		t.Errorf("third F: field=%q, want empty (cleared)", ts.Field)
	}
}

// ── Help overlay ─────────────────────────────────────────────────────────

func TestUpdateHelpOverlay(t *testing.T) {
	m := newTestModel()
	m.loading = false

	m = sendKey(m, "?")
	if !m.showHelp {
		t.Error("? should open help")
	}

	m = sendKey(m, "?")
	if m.showHelp {
		t.Error("? again should close help")
	}
}

func TestUpdateConfigPreviewOverlay(t *testing.T) {
	m := newTestModel()
	m.loading = false

	m = sendKey(m, ",")
	if !m.showConfigPreview {
		t.Error(", should open config preview")
	}
	if !strings.Contains(m.configPreview, "Profile: test") {
		t.Errorf("config preview should include active profile, got %q", m.configPreview)
	}

	m = sendKey(m, ",")
	if m.showConfigPreview {
		t.Error(", should close config preview")
	}
}

func TestConfigPreviewShowsAzureDevOpsProject(t *testing.T) {
	var b strings.Builder
	writeProfilePreview(&b, config.Profile{
		Name:        "work",
		Owner:       "acme",
		Forge:       "azuredevops",
		InstanceURL: "https://dev.azure.com/acme",
		Project:     "Platform",
		Groups:      []config.Group{{Name: "data", Match: "data-", Code: config.Remote{Project: "Data"}}},
	})
	out := b.String()
	for _, want := range []string{"    project: Platform\n", "    code override: project=Data\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("config preview missing %q:\n%s", want, out)
		}
	}
}

func TestUpdateDetailConfigPreviewUsesRepo(t *testing.T) {
	m := newTestModel()
	m.loading = false
	m.showDetail = true
	m.detailRepo = model.Repo{Name: "repo", Path: "/tmp/repo", Profile: "test"}

	m = sendKey(m, ",")
	if !m.showConfigPreview {
		t.Error(", should open config preview from detail")
	}
	if !strings.Contains(m.configPreview, "Config preview: repo") {
		t.Errorf("detail config preview should include repo name, got %q", m.configPreview)
	}
	if !strings.Contains(m.configPreview, "Resolved remotes") {
		t.Errorf("detail config preview should include resolved remotes, got %q", m.configPreview)
	}
}

func TestRepoByRowUsesPathAndProfileBeforeBareName(t *testing.T) {
	m := newTestModel()
	m.repos = []model.Repo{
		{Name: "shared", Path: "/tmp/forgejo/shared", Profile: "forgejo"},
		{Name: "shared", Path: "/tmp/github/shared", Profile: "github"},
	}

	if got, ok := m.repoByRow("alcxyz/shared", "github", "/tmp/github/shared"); !ok || got.Profile != "github" {
		t.Fatalf("repoByRow with path = (%+v, %v), want github repo", got, ok)
	}
	if got, ok := m.repoByRow("alcxyz/shared", "github", ""); !ok || got.Profile != "github" {
		t.Fatalf("repoByRow with profile = (%+v, %v), want github repo", got, ok)
	}
	if got, ok := m.repoByRow("alcxyz/shared", "missing", ""); !ok || got.Profile != "forgejo" {
		t.Fatalf("repoByRow fallback = (%+v, %v), want first bare-name match", got, ok)
	}
	if got, ok := m.repoByRow("alcxyz/shared", "github", "/tmp/moved/shared"); ok {
		t.Fatalf("repoByRow with an unknown path = %+v, want no match", got)
	}
}

// A cached row whose checkout is gone must not act on a same-named repo.
func TestUnknownCheckoutPathSelectsNoRepo(t *testing.T) {
	m := newTestModel()
	m.loading = false
	m.grouped = false
	m.activeTab = tabPRs
	m.repos = []model.Repo{{Name: "shared", Path: "/tmp/a/shared", Profile: "test"}}
	m.prs = []model.PR{{Repo: "org/shared", RepoPath: "/tmp/b/shared", Number: 1, Profile: "test"}}

	if path := m.repoPathAtCursor(); path != "" {
		t.Errorf("repoPathAtCursor = %q, want none", path)
	}
	m, cmd := sendSpecialKey(m, tea.KeyEnter)
	if m.showDetail || cmd != nil {
		t.Error("enter opened a detail pane for another checkout")
	}
	if m.statusMsg != checkoutNotLoaded {
		t.Errorf("statusMsg = %q", m.statusMsg)
	}

	m.branches = []model.BranchInfo{{Repo: "org/shared", RepoPath: "/tmp/b/shared", Name: "dev", Profile: "test"}}
	m.activity = []model.Commit{{Repo: "shared", RepoPath: "/tmp/b/shared", Hash: "aaa", Profile: "test"}}
	for _, tc := range []struct {
		tab tab
		key string
	}{{tabBranches, " "}, {tabActivity, "o"}, {tabActivity, " "}, {tabActivity, "e"}, {tabActivity, "p"}, {tabActivity, "P"}} {
		m.activeTab = tc.tab
		m.statusMsg = ""
		if m = sendKey(m, tc.key); m.statusMsg != checkoutNotLoaded {
			t.Errorf("tab %d key %q: statusMsg = %q", tc.tab, tc.key, m.statusMsg)
		}
	}
}

func TestDetailIgnoresObsoleteResponse(t *testing.T) {
	m := newTestModel()
	m.loading = false
	m.grouped = false
	m.repos = []model.Repo{
		{Name: "one", Path: "/tmp/one", Profile: "test"},
		{Name: "two", Path: "/tmp/two", Profile: "test"},
	}

	m, _ = sendSpecialKey(m, tea.KeyEnter)
	first := m.viewSeq
	m, _ = sendSpecialKey(m, tea.KeyEsc)
	m = sendKey(m, "j")
	m, _ = sendSpecialKey(m, tea.KeyEnter)
	if m.detailRepo.Name != "two" {
		t.Fatalf("detailRepo = %q, want two", m.detailRepo.Name)
	}

	result, _ := m.Update(detailLoadedMsg{seq: first, commits: []model.Commit{{Hash: "aaa", Repo: "one"}}})
	m = result.(Model)
	if len(m.detailCommits) != 0 || !m.loading || !m.viewPending {
		t.Fatalf("obsolete response applied: commits=%v loading=%v pending=%v", m.detailCommits, m.loading, m.viewPending)
	}

	result, _ = m.Update(detailLoadedMsg{seq: m.viewSeq, commits: []model.Commit{{Hash: "bbb", Repo: "two"}}})
	m = result.(Model)
	if len(m.detailCommits) != 1 || m.detailCommits[0].Hash != "bbb" || m.loading || m.viewPending {
		t.Fatalf("current response not applied: commits=%v loading=%v pending=%v", m.detailCommits, m.loading, m.viewPending)
	}

	// Moving to the other repo drops this one's data at once.
	m = sendKey(m, "[")
	if m.detailRepo.Name != "one" || len(m.detailCommits) != 0 || len(m.detailItems) != 0 {
		t.Fatalf("previous repo's data kept for %q: commits=%v items=%v", m.detailRepo.Name, m.detailCommits, m.detailItems)
	}
}

func TestDetailNavigationSeparatesSameNamedCheckouts(t *testing.T) {
	m := newTestModel()
	m.loading = false
	m.grouped = false
	m.repos = []model.Repo{
		{Name: "shared", Path: "/tmp/a/shared", Profile: "test"},
		{Name: "shared", Path: "/tmp/b/shared", Profile: "test"},
	}
	m, _ = sendSpecialKey(m, tea.KeyEnter)
	result, _ := m.Update(detailLoadedMsg{seq: m.viewSeq})
	m = sendKey(result.(Model), "]")
	if m.detailRepo.Path != "/tmp/b/shared" {
		t.Errorf("detail path = %q, want /tmp/b/shared", m.detailRepo.Path)
	}
}

func TestDiffIgnoresObsoleteResponse(t *testing.T) {
	m := newTestModel()
	m.loading = false
	m.grouped = false
	m.activeTab = tabActivity
	m.activity = []model.Commit{
		{Repo: "one", RepoPath: "/tmp/one", Hash: "aaa", Profile: "test"},
		{Repo: "two", RepoPath: "/tmp/two", Hash: "bbb", Profile: "test"},
	}

	m, _ = sendSpecialKey(m, tea.KeyEnter)
	first := m.viewSeq
	m, _ = sendSpecialKey(m, tea.KeyEsc)
	m = sendKey(m, "j")
	m, _ = sendSpecialKey(m, tea.KeyEnter)

	result, _ := m.Update(diffLoadedMsg{seq: first, content: "old"})
	m = result.(Model)
	if m.diffContent != "" || m.diffCommit.Repo != "two" || m.diffCommit.Hash != "bbb" {
		t.Fatalf("obsolete diff applied: %q for %s/%s", m.diffContent, m.diffCommit.Repo, m.diffCommit.Hash)
	}
	// Another load finishing does not end the wait for the diff.
	result, _ = m.Update(prsLoadedMsg{})
	m = sendKey(result.(Model), "[")
	if m.diffCommit.Hash != "bbb" {
		t.Fatalf("diff keys were accepted while the diff was loading")
	}

	result, _ = m.Update(diffLoadedMsg{seq: m.viewSeq, content: "new"})
	m = result.(Model)
	if m.diffContent != "new" || m.viewPending {
		t.Fatalf("current diff not applied: %q pending=%v", m.diffContent, m.viewPending)
	}
}

// Diff keys act on the commit on screen, not on the row the cursor moved to.
func TestDiffKeysUseDisplayedCommit(t *testing.T) {
	shown := model.Commit{Repo: "one", RepoPath: "/tmp/one", Hash: "aaa", Profile: "work"}
	other := model.Commit{Repo: "two", RepoPath: "/tmp/two", Hash: "bbb", Profile: "home"}
	for name, change := range map[string]func(Model) Model{
		"profile click": func(m Model) Model {
			for x := 0; x < m.width; x++ {
				if m.profileAtX(x) == 1 {
					result, _ := m.Update(tea.MouseMsg{X: x, Y: 2, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
					return result.(Model)
				}
			}
			t.Fatal("no profile tab to click")
			return m
		},
		"refresh without the commit": func(m Model) Model {
			result, _ := m.Update(activityLoadedMsg{commits: []model.Commit{other}})
			return result.(Model)
		},
	} {
		m := newTestModel()
		m.loading = false
		m.grouped = false
		m.width, m.height = 120, 40
		m.cfg.Profiles = []config.Profile{{Name: "work"}, {Name: "home"}}
		m.activeProfile = -1
		m.activeTab = tabActivity
		// Only the other commit's checkout is loaded, so acting on it would not
		// report a missing checkout.
		m.repos = []model.Repo{{Name: "two", Path: "/tmp/two", Profile: "home"}}
		m.activity = []model.Commit{shown, other}

		m, _ = sendSpecialKey(m, tea.KeyEnter)
		result, _ := m.Update(diffLoadedMsg{seq: m.viewSeq, content: "patch"})
		m = change(result.(Model))
		if c, ok := m.commitAtCursor(); !ok || c.Hash != "bbb" {
			t.Fatalf("%s: cursor is on %q, want the other commit", name, c.Hash)
		}
		for _, key := range []string{"o", "e", " "} {
			m.statusMsg = ""
			if m = sendKey(m, key); !m.showDiff || m.diffCommit.Hash != "aaa" || m.statusMsg != checkoutNotLoaded {
				t.Errorf("%s, key %q: diff shown=%v of %q, status %q", name, key, m.showDiff, m.diffCommit.Hash, m.statusMsg)
			}
		}
	}
}

// ── Splash overlay ───────────────────────────────────────────────────────

func TestUpdateSplashOverlay(t *testing.T) {
	m := newTestModel()
	m.loading = false

	m = sendKey(m, "!")
	if !m.showSplash {
		t.Error("! should open splash")
	}

	// Any key dismisses splash
	m = sendKey(m, "x")
	if m.showSplash {
		t.Error("key should dismiss splash")
	}
}

// ── Screensaver dismissal ────────────────────────────────────────────────

func TestUpdateScreensaverDismiss(t *testing.T) {
	m := newTestModel()
	m.ssActive = true

	m = sendKey(m, "j")
	if m.ssActive {
		t.Error("any key should dismiss screensaver")
	}
}

// ── Idle check triggers screensaver ──────────────────────────────────────

func TestUpdateIdleCheckTriggersScreensaver(t *testing.T) {
	m := newTestModel()
	m.cfg.ScreensaverSecs = 60
	m.width = 120
	m.height = 40
	m.lastActivity = time.Now().Add(-2 * time.Minute) // idle for 2 min

	result, _ := m.Update(idleCheckMsg{})
	m = result.(Model)

	if !m.ssActive {
		t.Error("idle check should activate screensaver when idle > threshold")
	}
}

// ── Version check ────────────────────────────────────────────────────────

func TestUpdateVersionCheck(t *testing.T) {
	m := newTestModel()

	result, _ := m.Update(versionCheckMsg{latest: "v0.2.0"})
	m = result.(Model)

	if m.latestVersion != "v0.2.0" {
		t.Errorf("latestVersion = %q, want %q", m.latestVersion, "v0.2.0")
	}
}

func TestIsNewerRelease(t *testing.T) {
	tests := []struct {
		latest  string
		current string
		want    bool
	}{
		{"v0.9.1", "0.9.0", true},
		{"v0.10.0", "0.9.9", true},
		{"v1.0.0", "0.9.9", true},
		{"v0.9.0", "0.9.0", false},
		{"v0.7.0", "0.9.0", false},
		{"0.9.1", "v0.9.0", true},
		{"latest", "0.9.0", false},
		{"v0.9.1", "dev", false},
	}
	for _, tt := range tests {
		if got := isNewerRelease(tt.latest, tt.current); got != tt.want {
			t.Errorf("isNewerRelease(%q, %q) = %v, want %v", tt.latest, tt.current, got, tt.want)
		}
	}
}

func TestIsReleaseVersion(t *testing.T) {
	if !IsReleaseVersion("0.9.0") || !IsReleaseVersion("v0.9.0") {
		t.Error("semver releases should be recognized")
	}
	if IsReleaseVersion("dev") || IsReleaseVersion("0.9") || IsReleaseVersion("0.9.0-beta") {
		t.Error("non-release versions should not be recognized")
	}
}

func TestLoadErrorsStayWithTheirTab(t *testing.T) {
	m := newTestModel()
	result, _ := m.Update(prsLoadedMsg{errors: []string{"repo [github]: not authenticated: github API returned 401"}})
	m = result.(Model)
	result, _ = m.Update(milestonesLoadedMsg{})
	m = result.(Model)

	if got := len(m.errLog[tabPRs]); got != 1 {
		t.Errorf("PR errors = %d, want 1 after milestones finished cleanly", got)
	}
	if m.authKind[tabPRs] != "github" {
		t.Errorf("PR authKind = %q, want github", m.authKind[tabPRs])
	}
	if len(m.errLog[tabMilestones]) != 0 || m.authKind[tabMilestones] != "" {
		t.Errorf("milestones should have no errors, got %v / %q", m.errLog[tabMilestones], m.authKind[tabMilestones])
	}
}

func TestTabLoadsDoNotOverlap(t *testing.T) {
	m := newTestModel()
	if cmd := m.startTabLoad(tabCI); cmd == nil {
		t.Fatal("first CI load should start")
	}
	if cmd := m.startTabLoad(tabCI); cmd != nil {
		t.Fatal("second CI load should be skipped while the first is in flight")
	}
	result, _ := m.Update(runsLoadedMsg{})
	m = result.(Model)
	if cmd := m.startTabLoad(tabCI); cmd == nil {
		t.Fatal("CI load should start again after the previous one finished")
	}
}

func TestRefreshKeyReportsLoadInProgress(t *testing.T) {
	m := newTestModel()
	m.activeTab = tabIssues
	m.startTabLoad(tabIssues)
	m = sendKey(m, "r")
	if m.statusMsg != "Refresh already in progress" {
		t.Errorf("statusMsg = %q", m.statusMsg)
	}
}

func TestAutoRefreshReloadsActiveTabData(t *testing.T) {
	m := newTestModel()
	m.activeTab = tabCI
	m.runs = []model.WorkflowRun{{Repo: "org/repo"}}
	m.runsLoadedAt = time.Now()

	result, _ := m.Update(tickMsg(time.Now()))
	m = result.(Model)
	if !m.inFlight[tabCI] {
		t.Error("auto-refresh tick should reload CI runs on the CI tab even when fresh")
	}
	if m.inFlight[tabMilestones] {
		t.Error("auto-refresh tick should not reload tabs that are not visible")
	}
}

func TestAutoRefreshOnDashboardReloadsSummaryData(t *testing.T) {
	m := newTestModel()
	result, _ := m.Update(tickMsg(time.Now()))
	m = result.(Model)
	for _, tb := range []tab{tabPRs, tabCI, tabIssues} {
		if !m.inFlight[tb] {
			t.Errorf("dashboard tick should reload tab %d", tb)
		}
	}
}

func TestNumberKeysResetScroll(t *testing.T) {
	m := newTestModel()
	m.scrollOffset[tabActivity] = 7
	m.activity = []model.Commit{{Hash: "abc"}}
	m.activityLoadedAt = time.Now()
	m = sendKey(m, "5")
	if m.activeTab != tabActivity {
		t.Fatalf("activeTab = %d, want activity", m.activeTab)
	}
	if m.scrollOffset[tabActivity] != 0 {
		t.Errorf("scrollOffset = %d, want 0", m.scrollOffset[tabActivity])
	}
}

func TestPRBranchSetIsPerRepo(t *testing.T) {
	m := newTestModel()
	m.prs = []model.PR{{Repo: "org/a", RepoPath: "/src/a", Profile: "test", Branch: "dev"}}
	set := m.prBranchSet()
	if !set[prBranchKey("test", "/src/a", "dev")] {
		t.Error("repo a's dev branch should have a PR")
	}
	if set[prBranchKey("test", "/src/b", "dev")] {
		t.Error("repo b's dev branch must not inherit repo a's PR")
	}
}

func TestReloadKeepsSelectionOnSameItem(t *testing.T) {
	m := newTestModel()
	m.activeTab = tabPRs
	m.grouped = false
	old := []model.PR{
		{Repo: "org/a", RepoPath: "/tmp/a", Profile: "test", Number: 1, UpdatedAt: time.Unix(300, 0)},
		{Repo: "org/b", RepoPath: "/tmp/b", Profile: "test", Number: 2, UpdatedAt: time.Unix(200, 0)},
	}
	result, _ := m.Update(prsLoadedMsg{prs: old})
	m = result.(Model)
	m.cursor = 1
	if pr, _ := m.prAtCursor(); pr.Number != 2 {
		t.Fatalf("setup: cursor on PR %d, want 2", pr.Number)
	}

	// A new PR sorts first and shifts the selected one down.
	fresh := append([]model.PR{{Repo: "org/c", RepoPath: "/tmp/c", Profile: "test", Number: 3, UpdatedAt: time.Unix(400, 0)}}, old...)
	result, _ = m.Update(prsLoadedMsg{prs: fresh})
	m = result.(Model)
	if pr, _ := m.prAtCursor(); pr.Number != 2 {
		t.Errorf("after reload cursor is on PR %d, want 2", pr.Number)
	}

	// When the selected PR disappears, the cursor stays in range.
	result, _ = m.Update(prsLoadedMsg{prs: fresh[:1]})
	m = result.(Model)
	if m.cursor != 0 {
		t.Errorf("cursor = %d, want clamped to 0", m.cursor)
	}
}

func TestBranchSortByHasPR(t *testing.T) {
	m := newTestModel()
	m.activeProfile = -1
	m.branches = []model.BranchInfo{
		{Name: "a", Repo: "org/r", RepoPath: "/src/r", Profile: "test"},
		{Name: "b", Repo: "org/r", RepoPath: "/src/r", Profile: "test"},
	}
	m.prs = []model.PR{{Repo: "org/r", RepoPath: "/src/r", Profile: "test", Branch: "b"}}
	m.tabSort[tabBranches] = tabSortState{Field: "prcount", Order: sortDesc}
	got := m.filteredBranches()
	if len(got) != 2 || got[0].Name != "b" {
		t.Fatalf("branches with a PR should sort first, got %+v", got)
	}
}

func TestWarningSurvivesLoadsThatFollowIt(t *testing.T) {
	m := newTestModel()
	result, _ := m.Update(warningMsg("restore main failed"))
	m = result.(Model)
	for _, msg := range []tea.Msg{
		reposLoadedMsg{seq: m.reposSeq},
		branchesLoadedMsg{branches: []model.BranchInfo{{Name: "dev"}}},
	} {
		result, _ = m.Update(msg)
		m = result.(Model)
		if m.statusMsg != "restore main failed" {
			t.Fatalf("after %T statusMsg = %q, want the warning kept", msg, m.statusMsg)
		}
	}
	// A user action that replaces the warning ends the hold.
	m = sendKey(m, "r")
	result, _ = m.Update(reposLoadedMsg{seq: m.reposSeq})
	m = result.(Model)
	if m.statusMsg == "Refreshing..." {
		t.Fatal("a refresh started after the warning should report its result")
	}

	// Once the hold expires, load results show again.
	result, _ = m.Update(warningMsg("restore main failed"))
	m = result.(Model)
	m.statusHoldUntil = time.Time{}
	result, _ = m.Update(reposLoadedMsg{seq: m.reposSeq})
	m = result.(Model)
	if m.statusMsg == "restore main failed" {
		t.Fatal("a load after the hold should update the status line")
	}
}

func TestBrowserFailureIsNotOverwrittenByReload(t *testing.T) {
	m := newTestModel()
	result, cmd := m.Update(browserResultMsg("open in browser failed: no URL available"))
	m = result.(Model)
	if cmd != nil {
		t.Error("a browser failure should not start a reload")
	}
	if m.statusMsg != "open in browser failed: no URL available" {
		t.Errorf("statusMsg = %q", m.statusMsg)
	}
}

func TestReloadKeepsSelectionAcrossSameNamedRepos(t *testing.T) {
	m := newTestModel()
	m.activeTab = tabPRs
	m.grouped = false
	prs := []model.PR{
		{Repo: "work/api", RepoPath: "/work/api", Profile: "test", Number: 1, UpdatedAt: time.Unix(300, 0)},
		{Repo: "personal/api", RepoPath: "/personal/api", Profile: "test", Number: 1, UpdatedAt: time.Unix(200, 0)},
	}
	result, _ := m.Update(prsLoadedMsg{prs: prs})
	m = result.(Model)
	m.cursor = 1
	result, _ = m.Update(prsLoadedMsg{prs: prs})
	m = result.(Model)
	if pr, _ := m.prAtCursor(); pr.RepoPath != "/personal/api" {
		t.Errorf("after reload cursor is on %s, want /personal/api", pr.RepoPath)
	}
}

func TestBlinkLoopRunsWithSplashClosed(t *testing.T) {
	m := newTestModel()
	// The status-bar owl blinks too, so the loop must not stop when the
	// splash is closed, and opening the splash must not start a second one.
	result, cmd := m.Update(splashBlinkMsg{next: 0})
	m = result.(Model)
	if cmd == nil {
		t.Error("the blink loop should continue while the splash is closed")
	}
	if _, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("!")}); cmd != nil {
		t.Error("opening the splash should not start another blink loop")
	}
}

func TestIssueLabelCycle(t *testing.T) {
	m := newTestModel()
	m.loading = false
	m.grouped = false
	m.activeTab = tabIssues
	m.issues = []model.Issue{
		{Repo: "org/a", Number: 1, Labels: []string{"bug", "ui"}, Profile: "test"},
		{Repo: "org/a", Number: 2, Labels: []string{"docs"}, Profile: "test"},
		{Repo: "org/b", Number: 3, Labels: []string{"ui"}, Profile: "test"},
		{Repo: "org/b", Number: 4, Profile: "test"},
	}
	shown := func() string {
		var numbers []string
		for _, iss := range m.filteredIssues() {
			numbers = append(numbers, strconv.Itoa(iss.Number))
		}
		return strings.Join(numbers, " ")
	}

	// Each label once, then back to all issues.
	for _, want := range []struct{ label, numbers string }{
		{"bug", "1"}, {"docs", "2"}, {"ui", "1 3"}, {"", "1 2 3 4"},
	} {
		m = sendKey(m, "x")
		label := ""
		if m.cycleIdx >= 0 && m.cycleIdx < len(m.cycleValues) {
			label = m.cycleValues[m.cycleIdx]
		}
		if label != want.label || shown() != want.numbers {
			t.Errorf("label %q shows issues %q, want %q showing %q", label, shown(), want.label, want.numbers)
		}
	}

	// The text filter limits which labels are offered.
	m.filterQuery = "org/b"
	m = sendKey(m, "x")
	if len(m.cycleValues) != 1 || m.cycleValues[0] != "ui" || shown() != "3" {
		t.Errorf("filtered labels = %v showing %q, want ui showing 3", m.cycleValues, shown())
	}
}

// Branches and CI runs reload while the detail pane is open. The highlighted
// line and the item that o and Space act on have to stay the same.
func TestDetailSelectionFollowsItemAcrossReloads(t *testing.T) {
	repo := model.Repo{Name: "app", Path: "/tmp/app", Profile: "test"}
	branch := func(name string) model.BranchInfo {
		return model.BranchInfo{Repo: "org/app", RepoPath: repo.Path, Profile: "test", Name: name}
	}
	run := func(id int64, name string) model.WorkflowRun {
		return model.WorkflowRun{Repo: "org/app", RepoPath: repo.Path, Profile: "test", RunID: id, WorkflowName: name, Status: "completed"}
	}
	m := newTestModel()
	m.width, m.height = 160, 80
	m.showSplash = false
	m.repos = []model.Repo{repo}
	m.branches = []model.BranchInfo{branch("feat-b")}
	m.runs = []model.WorkflowRun{run(1, "lint-run")}
	m.startDetail(repo)
	result, _ := m.Update(detailLoadedMsg{seq: m.viewSeq, commits: []model.Commit{{Hash: "aaa", Subject: "the-commit"}}})
	m = result.(Model)

	// check asserts that the selected item is id and is on a line showing text.
	check := func(section detailSect, id, text string) {
		t.Helper()
		item := m.detailItems[m.detailCursor]
		if key := m.detailItemKey(item); item.Section != section || !strings.HasSuffix(key, "\x00"+id) {
			t.Fatalf("selected item = %+v (%q), want section %d id %s", item, key, section, id)
		}
		content := ui.RenderRepoDetail(repo, m.detailCommits, nil, nil, nil, m.detailRemoteBranches(), m.detailCIRuns(), m.detailStats, m.detailErrs, 150, -1)
		if line := strings.Split(content, "\n")[item.Line]; !strings.Contains(line, text) {
			t.Fatalf("selected line = %q, want it to show %s", line, text)
		}
	}
	check(detailRemoteBranch, "feat-b", "feat-b")

	result, _ = m.Update(branchesLoadedMsg{branches: []model.BranchInfo{branch("feat-a"), branch("feat-b")}})
	m = result.(Model)
	check(detailRemoteBranch, "feat-b", "feat-b")

	m.detailCursor = 2
	check(detailCIRun, "1", "lint-run")
	result, _ = m.Update(runsLoadedMsg{runs: []model.WorkflowRun{run(2, "test-run"), run(1, "lint-run")}})
	m = result.(Model)
	check(detailCIRun, "1", "lint-run")

	// The user scrolled away from the cursor: a reload must not scroll back.
	m.height = 12
	m.detailCursor, m.detailScroll = 0, 0
	for range 5 {
		result, _ = m.Update(tea.MouseMsg{Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress})
		m = result.(Model)
	}
	scrolled := m.detailScroll
	if line := m.detailCursorLine(); scrolled <= line {
		t.Fatalf("scroll = %d, want the cursor on line %d out of view", scrolled, line)
	}
	result, _ = m.Update(runsLoadedMsg{runs: m.runs})
	m = result.(Model)
	if m.detailScroll != scrolled {
		t.Errorf("scroll after reload = %d, want %d", m.detailScroll, scrolled)
	}
	m.height = 80

	// The selected run is gone: the cursor stays within the list.
	m.detailCursor = len(m.detailItems) - 1
	check(detailCommit, "0", "the-commit")
	result, _ = m.Update(runsLoadedMsg{})
	m = result.(Model)
	check(detailCommit, "0", "the-commit")
	m.detailCommits, m.branches = nil, nil
	result, _ = m.Update(runsLoadedMsg{})
	m = result.(Model)
	if len(m.detailItems) != 0 || m.detailCursor != 0 {
		t.Errorf("items = %d, cursor = %d; want none", len(m.detailItems), m.detailCursor)
	}
}

// The reload that follows a pull or push must not replace the reason it failed.
func TestFailedPullAndPushKeepTheirMessage(t *testing.T) {
	for _, key := range []string{"p", "P"} {
		// A repo of its own without a remote: in a plain directory, git would use
		// a repo around it and could push that one.
		m := lockTestModel(t)
		result, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)})
		if cmd == nil {
			t.Fatalf("%s started nothing", key)
		}
		result, _ = result.Update(cmd())
		m = result.(Model)
		result, _ = m.Update(reposLoadedMsg{repos: m.repos, seq: m.reposSeq})
		if got := result.(Model).statusMsg; !strings.Contains(got, "failed: ") {
			t.Errorf("status after a failed %s and a reload = %q, want the failure", key, got)
		}
	}
}

// One checkout can be in two profiles, for example for a repo and its mirror. What
// one forge returned must never be sent to the other.
func TestDetailOfSharedCheckoutStaysWithTheProfileOfTheRow(t *testing.T) {
	const path = "/tmp/app"
	m := newTestModel()
	m.loading = false
	m.grouped = false
	m.activeProfile = -1
	m.cfg.Profiles = []config.Profile{
		{Name: "public", Owner: "pub"},
		{Name: "private", Owner: "priv", Forge: "forgejo", InstanceURL: "https://git.example.test"},
	}
	// Stands in for the program that opens links.
	bin := t.TempDir()
	opened := filepath.Join(bin, "opened")
	for _, name := range []string{"xdg-open", "open"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\nprintf '%s' \"$1\" > '"+opened+"'\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, p := range m.cfg.Profiles {
		m.branches = append(m.branches, model.BranchInfo{Repo: p.Owner + "/app", RepoPath: path, Profile: p.Name, Name: p.Name + "-branch", URL: "https://" + p.Name + ".example.test/branch"})
		m.runs = append(m.runs, model.WorkflowRun{Repo: p.Owner + "/app", RepoPath: path, Profile: p.Name})
	}
	// A checkout is loaded once, for the first profile that has it.
	m.repos = []model.Repo{{Name: "app", Path: path, Owner: "pub", Profile: "public"}}

	for _, row := range m.branches {
		detail := m
		detail.activeTab = tabBranches
		for i := range m.branches {
			detail.cursor = i
			if br, _ := detail.branchAtCursor(); br.Profile == row.Profile {
				break
			}
		}
		detail, _ = sendSpecialKey(detail, tea.KeyEnter)
		if !detail.showDetail || detail.detailRepo.Profile != row.Profile {
			t.Fatalf("%s: details opened = %t for profile %q", row.Profile, detail.showDetail, detail.detailRepo.Profile)
		}
		detail.loading, detail.viewPending = false, false
		if got := detail.detailRemoteBranches(); len(got) != 1 || got[0].Name != row.Name {
			t.Errorf("%s: remote branches = %+v, want only its own", row.Profile, got)
		}
		if got := detail.detailCIRuns(); len(got) != 1 || got[0].Profile != row.Profile {
			t.Errorf("%s: CI runs = %+v, want only its own", row.Profile, got)
		}
		key := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("o")}
		_, inDetail := pressInDetail(detail, detailRemoteBranch, detail.detailRepo, key)
		detail.showDetail = false
		_, inList := detail.Update(key)
		for place, cmd := range map[string]tea.Cmd{"details": inDetail, "list": inList} {
			if cmd == nil {
				t.Fatalf("%s: o in the %s opened nothing", row.Profile, place)
			}
			if msg := cmd(); msg != nil {
				t.Fatalf("%s: o in the %s: %v", row.Profile, place, msg)
			}
			if got, err := os.ReadFile(opened); err != nil || string(got) != row.URL {
				t.Errorf("%s: o in the %s opened %q, %v; want the link the branch was loaded with, %q", row.Profile, place, got, err, row.URL)
			}
		}
	}
}
