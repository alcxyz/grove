package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/alcxyz/grove/internal/config"
	"github.com/alcxyz/grove/internal/model"
	"github.com/alcxyz/grove/internal/ui"
)

// TestJumpGroupKeepsCursorVisible verifies that after jumping between groups
// the cursor's visual line stays within the scroll viewport.
func TestJumpGroupKeepsCursorVisible(t *testing.T) {
	// Build 5 groups of 8 PRs each (40 total), with profile-based grouping.
	profiles := []string{"alpha", "beta", "gamma", "delta", "epsilon"}
	var prs []model.PR
	for _, p := range profiles {
		for i := 0; i < 8; i++ {
			prs = append(prs, model.PR{
				Repo:    p + "/repo",
				Title:   "pr",
				Profile: p,
			})
		}
	}

	m := Model{
		activeTab:     tabPRs,
		prs:           prs,
		grouped:       true,
		height:        30,
		width:         120,
		scrollOffset:  map[tab]int{tabPRs: 0},
		activeProfile: -1, // "All" mode to get profile grouping
		tabSort:       map[tab]tabSortState{},
	}
	m.cfg.Profiles = []config.Profile{
		{Name: "alpha"}, {Name: "beta"}, {Name: "gamma"},
		{Name: "delta"}, {Name: "epsilon"},
	}

	sh := m.scrollHeight()
	groups := m.groupedPRs()

	// Jump forward through all groups repeatedly, verify cursor stays visible.
	for i := 0; i < 20; i++ {
		m.jumpGroup(+1)
		cvl := ui.PRCursorLine(groups, m.cursor)
		so := m.scrollOffset[tabPRs]
		if cvl < so || cvl >= so+sh {
			t.Fatalf("forward jump %d: cursor vl=%d outside viewport [%d, %d) (cursor=%d)",
				i, cvl, so, so+sh, m.cursor)
		}
	}

	// Jump backward through all groups, verify cursor stays visible.
	for i := 0; i < 20; i++ {
		m.jumpGroup(-1)
		cvl := ui.PRCursorLine(groups, m.cursor)
		so := m.scrollOffset[tabPRs]
		if cvl < so || cvl >= so+sh {
			t.Fatalf("backward jump %d: cursor vl=%d outside viewport [%d, %d) (cursor=%d)",
				i, cvl, so, so+sh, m.cursor)
		}
	}
}

// TestDependencyWarningsKeepDashboardGeometry verifies that the startup-warning
// block above the dashboard leaves keyboard scrolling and mouse hit testing in
// step with what is drawn, whether the tabs fit on one row or wrap.
func TestDependencyWarningsKeepDashboardGeometry(t *testing.T) {
	for _, width := range []int{120, 200} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			testDependencyWarningGeometry(t, width)
		})
	}
}

func testDependencyWarningGeometry(t *testing.T, width int) {
	m := newTestModel()
	m.width = width
	m.height = 20
	m.loading = false
	m.depWarnings = []string{"gh not found on PATH"}
	for i := 0; i < 30; i++ {
		m.repos = append(m.repos, model.Repo{
			Name: fmt.Sprintf("repo%02d", i), Path: fmt.Sprintf("/tmp/repo%02d", i), Branch: "main", Profile: "test",
		})
	}
	repos := m.filteredRepos()

	// Moving to the last repo must scroll it into view.
	m.cursor = len(repos) - 1
	m.adjustScroll()
	last := repos[len(repos)-1].Name
	if !strings.Contains(m.View(), last) {
		t.Fatalf("cursor on %s, but it is not drawn", last)
	}
	if so, mso := m.scrollOffset[tabDashboard], m.maxScrollOffset(); so > mso {
		t.Fatalf("scroll offset %d beyond max %d", so, mso)
	}

	// Clicking a drawn repo row selects that repo.
	clicked := 0
	for row, line := range strings.Split(m.View(), "\n") {
		for idx, repo := range repos {
			if !strings.Contains(line, repo.Name+" ") {
				continue
			}
			clicked++
			if got := m.termRowToCursor(row); got != idx {
				t.Errorf("click on row %d showing %s selects index %d, want %d", row, repo.Name, got, idx)
			}
		}
	}
	if clicked == 0 {
		t.Fatal("no repo rows found in the view")
	}
}

func TestAllModeGroupsRowsByRowProfileWhenRepoNamesCollide(t *testing.T) {
	m := Model{
		activeTab:     tabPRs,
		grouped:       true,
		activeProfile: -1,
		tabSort:       map[tab]tabSortState{},
		prs: []model.PR{
			{Repo: "alcxyz/shared", Profile: "forgejo"},
			{Repo: "alcxyz/shared", Profile: "github"},
		},
	}
	m.cfg.Profiles = []config.Profile{{Name: "forgejo"}, {Name: "github"}}

	groups := m.groupedPRs()
	if len(groups) != 2 {
		t.Fatalf("group count = %d, want 2", len(groups))
	}
	if groups[0].Name != "forgejo" || groups[1].Name != "github" {
		t.Fatalf("groups = %q, %q; want forgejo, github", groups[0].Name, groups[1].Name)
	}
}

func TestAllModeDashboardKeepsSameNamedReposUnderTheirProfiles(t *testing.T) {
	m := Model{
		activeTab:     tabDashboard,
		grouped:       true,
		activeProfile: -1,
		tabSort:       map[tab]tabSortState{},
		repos: []model.Repo{
			{Name: "shared", Path: "/src/personal/shared", Profile: "personal"},
			{Name: "shared", Path: "/src/oss/shared", Profile: "oss"},
		},
	}
	m.cfg.Profiles = []config.Profile{{Name: "personal"}, {Name: "oss"}}

	groups := m.groupedRepos()
	if len(groups) != 2 {
		t.Fatalf("group count = %d, want 2", len(groups))
	}
	for i, want := range []string{"personal", "oss"} {
		g := groups[i]
		if g.Name != want || g.StartIdx != i || len(g.Repos) != 1 || g.Repos[0].Profile != want {
			t.Errorf("group %d = %+v, want only the %s repo", i, g, want)
		}
	}

	// The cursor is what push and pull act on.
	m.cursor = 1
	if r, ok := m.repoAtCursor(); !ok || r.Path != "/src/oss/shared" {
		t.Errorf("repo at cursor = %+v, want the oss checkout", r)
	}
}

func TestPathGroupsKeepSameNamedReposApart(t *testing.T) {
	m := Model{
		grouped: true,
		tabSort: map[tab]tabSortState{},
		repos: []model.Repo{
			{Name: "shared", Path: "/src/one/shared", Profile: "dev"},
			{Name: "shared", Path: "/src/two/shared", Profile: "dev"},
		},
		branches: []model.BranchInfo{
			{Repo: "org/shared", RepoPath: "/src/one/shared", Name: "a", Profile: "dev"},
			{Repo: "org/shared", RepoPath: "/src/two/shared", Name: "b", Profile: "dev"},
		},
	}
	m.cfg.Profiles = []config.Profile{{Name: "dev", Groups: []config.Group{
		{Name: "one", MatchPath: "/src/one"},
		{Name: "two", MatchPath: "/src/two"},
	}}}

	repos := m.groupedRepos()
	if len(repos) != 2 || repos[0].Name != "one" || repos[0].Repos[0].Path != "/src/one/shared" ||
		repos[1].Name != "two" || repos[1].Repos[0].Path != "/src/two/shared" {
		t.Errorf("repo groups = %+v, want one checkout in each", repos)
	}
	branches := m.groupedBranches()
	if len(branches) != 2 || branches[0].Name != "one" || branches[0].Branches[0].Name != "a" ||
		branches[1].Name != "two" || branches[1].Branches[0].Name != "b" {
		t.Errorf("branch groups = %+v, want one branch in each", branches)
	}
}
