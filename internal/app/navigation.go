package app

import (
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/alcxyz/grove/internal/config"
	"github.com/alcxyz/grove/internal/model"
	"github.com/alcxyz/grove/internal/ui"
	"github.com/charmbracelet/lipgloss"
)

func (m Model) listLen() int {
	switch m.activeTab {
	case tabDashboard:
		return len(m.filteredRepos())
	case tabPRs:
		return len(m.filteredPRs())
	case tabBranches:
		return len(m.filteredBranches())
	case tabActivity:
		return len(m.filteredActivity())
	case tabCI:
		return len(m.filteredRuns())
	case tabIssues:
		return len(m.filteredIssues())
	case tabMilestones:
		return len(m.filteredMilestones())
	}
	return 0
}

func (m *Model) clampCursor() {
	top := m.listLen() - 1
	if top < 0 {
		top = 0
	}
	if m.cursor > top {
		m.cursor = top
	}
	m.adjustScroll()
}

// showProfileBar returns true when the profile tab bar should be rendered.
// Only shown when there are multiple profiles (single profile = no bar needed).
func (m Model) showProfileBar() bool {
	return len(m.cfg.Profiles) > 1
}

// activeProfileObj returns the currently active profile, or the first profile
// as a fallback. Used for single-profile grouping.
func (m Model) activeProfileObj() config.Profile {
	if m.activeProfile >= 0 && m.activeProfile < len(m.cfg.Profiles) {
		return m.cfg.Profiles[m.activeProfile]
	}
	if len(m.cfg.Profiles) > 0 {
		return m.cfg.Profiles[0]
	}
	return config.Profile{}
}

// profileOrder returns a func(string) int for ordering groups by profile index.
func (m Model) profileOrder() func(string) int {
	idx := make(map[string]int, len(m.cfg.Profiles))
	for i, p := range m.cfg.Profiles {
		idx[p.Name] = i
	}
	return func(name string) int {
		if i, ok := idx[name]; ok {
			return i
		}
		return 9999
	}
}

// profileRepoGroups groups repos by their own profile. Repos in different
// profiles can share a name, so a lookup by name could show one under the
// wrong profile.
func profileRepoGroups(repos []model.Repo, order func(string) int) []ui.RepoGroup {
	var groups []ui.RepoGroup
	idx := map[string]int{}
	for _, r := range repos {
		gi, ok := idx[r.Profile]
		if !ok {
			gi = len(groups)
			idx[r.Profile] = gi
			groups = append(groups, ui.RepoGroup{Name: r.Profile})
		}
		groups[gi].Repos = append(groups[gi].Repos, r)
	}
	sort.SliceStable(groups, func(i, j int) bool {
		return order(groups[i].Name) < order(groups[j].Name)
	})
	start := 0
	for i := range groups {
		groups[i].StartIdx = start
		start += len(groups[i].Repos)
	}
	return groups
}

func setPRGroupStarts(groups []ui.PRGroup) []ui.PRGroup {
	start := 0
	for i := range groups {
		groups[i].StartIdx = start
		start += len(groups[i].PRs)
	}
	return groups
}

func profilePRGroups(prs []model.PR, order func(string) int) []ui.PRGroup {
	var groups []ui.PRGroup
	idx := map[string]int{}
	for _, pr := range prs {
		name := pr.Profile
		gi, ok := idx[name]
		if !ok {
			gi = len(groups)
			idx[name] = gi
			groups = append(groups, ui.PRGroup{Name: name})
		}
		groups[gi].PRs = append(groups[gi].PRs, pr)
	}
	sort.SliceStable(groups, func(i, j int) bool {
		return order(groups[i].Name) < order(groups[j].Name)
	})
	return setPRGroupStarts(groups)
}

func setBranchGroupStarts(groups []ui.BranchGroup) []ui.BranchGroup {
	start := 0
	for i := range groups {
		groups[i].StartIdx = start
		start += len(groups[i].Branches)
	}
	return groups
}

func profileBranchGroups(branches []model.BranchInfo, order func(string) int) []ui.BranchGroup {
	var groups []ui.BranchGroup
	idx := map[string]int{}
	for _, br := range branches {
		name := br.Profile
		gi, ok := idx[name]
		if !ok {
			gi = len(groups)
			idx[name] = gi
			groups = append(groups, ui.BranchGroup{Name: name})
		}
		groups[gi].Branches = append(groups[gi].Branches, br)
	}
	sort.SliceStable(groups, func(i, j int) bool {
		return order(groups[i].Name) < order(groups[j].Name)
	})
	return setBranchGroupStarts(groups)
}

func setCIGroupStarts(groups []ui.CIGroup) []ui.CIGroup {
	start := 0
	for i := range groups {
		groups[i].StartIdx = start
		start += len(groups[i].Runs)
	}
	return groups
}

func profileCIGroups(runs []model.WorkflowRun, order func(string) int) []ui.CIGroup {
	var groups []ui.CIGroup
	idx := map[string]int{}
	for _, run := range runs {
		name := run.Profile
		gi, ok := idx[name]
		if !ok {
			gi = len(groups)
			idx[name] = gi
			groups = append(groups, ui.CIGroup{Name: name})
		}
		groups[gi].Runs = append(groups[gi].Runs, run)
	}
	sort.SliceStable(groups, func(i, j int) bool {
		return order(groups[i].Name) < order(groups[j].Name)
	})
	return setCIGroupStarts(groups)
}

func setIssueGroupStarts(groups []ui.IssueGroup) []ui.IssueGroup {
	start := 0
	for i := range groups {
		groups[i].StartIdx = start
		start += len(groups[i].Issues)
	}
	return groups
}

func profileIssueGroups(issues []model.Issue, order func(string) int) []ui.IssueGroup {
	var groups []ui.IssueGroup
	idx := map[string]int{}
	for _, issue := range issues {
		name := issue.Profile
		gi, ok := idx[name]
		if !ok {
			gi = len(groups)
			idx[name] = gi
			groups = append(groups, ui.IssueGroup{Name: name})
		}
		groups[gi].Issues = append(groups[gi].Issues, issue)
	}
	sort.SliceStable(groups, func(i, j int) bool {
		return order(groups[i].Name) < order(groups[j].Name)
	})
	return setIssueGroupStarts(groups)
}

func setMilestoneGroupStarts(groups []ui.MilestoneGroup) []ui.MilestoneGroup {
	start := 0
	for i := range groups {
		groups[i].StartIdx = start
		start += len(groups[i].Milestones)
	}
	return groups
}

func profileMilestoneGroups(milestones []model.Milestone, order func(string) int) []ui.MilestoneGroup {
	var groups []ui.MilestoneGroup
	idx := map[string]int{}
	for _, ms := range milestones {
		name := ms.Profile
		gi, ok := idx[name]
		if !ok {
			gi = len(groups)
			idx[name] = gi
			groups = append(groups, ui.MilestoneGroup{Name: name})
		}
		groups[gi].Milestones = append(groups[gi].Milestones, ms)
	}
	sort.SliceStable(groups, func(i, j int) bool {
		return order(groups[i].Name) < order(groups[j].Name)
	})
	return setMilestoneGroupStarts(groups)
}

func setCommitGroupStarts(groups []ui.CommitGroup) []ui.CommitGroup {
	start := 0
	for i := range groups {
		groups[i].StartIdx = start
		start += len(groups[i].Commits)
	}
	return groups
}

func profileCommitGroups(commits []model.Commit, order func(string) int) []ui.CommitGroup {
	var groups []ui.CommitGroup
	idx := map[string]int{}
	for _, commit := range commits {
		name := commit.Profile
		gi, ok := idx[name]
		if !ok {
			gi = len(groups)
			idx[name] = gi
			groups = append(groups, ui.CommitGroup{Name: name})
		}
		groups[gi].Commits = append(groups[gi].Commits, commit)
	}
	sort.SliceStable(groups, func(i, j int) bool {
		return order(groups[i].Name) < order(groups[j].Name)
	})
	return setCommitGroupStarts(groups)
}

// profileAtX returns the profile index (0..N-1 for profiles, N for "All") for a
// mouse click at column x in the profile tab bar, or -2 if outside all tabs.
// "All" maps to index len(cfg.Profiles) in the rendered bar, but is returned as -1.
func (m Model) profileAtX(x int) int {
	names := m.profileTabNames()
	cur := 0
	for i, name := range names {
		w := lipgloss.Width(ui.OneLine(name)) + 2 // padding(0,1) = 1 each side
		if x >= cur && x < cur+w {
			if i == len(names)-1 {
				return -1 // "All"
			}
			return i
		}
		cur += w
	}
	return -2
}

// profileTabNames returns the display names for the profile tab bar.
func (m Model) profileTabNames() []string {
	names := make([]string, len(m.cfg.Profiles)+1)
	for i, p := range m.cfg.Profiles {
		names[i] = p.Name
	}
	names[len(m.cfg.Profiles)] = "All"
	return names
}

// activeProfileTabIdx returns the render index for the active profile
// (0..N-1 for profiles, N for "All").
func (m Model) activeProfileTabIdx() int {
	if m.activeProfile == -1 {
		return len(m.cfg.Profiles)
	}
	return m.activeProfile
}

// contentHeight returns the number of scrollable lines available in the
// terminal after accounting for fixed chrome (title, tabs, owl bottom area).
func (m Model) contentHeight() int {
	extra := 0
	if m.showProfileBar() {
		extra = 1
	}
	// 6 top (title + blank + 2 tab rows + indicator + blank) + ui.BottomChromeHeight bottom + extra for profile bar
	h := m.height - 6 - ui.BottomChromeHeight - extra
	if h < 1 {
		return 1
	}
	return h
}

// tabJumpDistances maps streak level (0-3) to jump distance.
var tabJumpDistances = [4]int{5, 10, 20, 25}

// tabJump moves the cursor by an exponential amount based on how rapidly tab
// is pressed.  dir is +1 (tab) or -1 (shift+tab).
func (m *Model) tabJump(dir int) {
	now := time.Now()
	if now.Sub(m.lastTabAt) < 300*time.Millisecond && m.tabStreak < 3 {
		m.tabStreak++
	} else {
		m.tabStreak = 0
	}
	m.lastTabAt = now

	dist := tabJumpDistances[m.tabStreak] * dir

	if m.showDiff {
		m.diffScroll += dist
		m.clampDiffScroll()
		if m.diffScroll < 0 {
			m.diffScroll = 0
		}
		return
	}
	if m.showConfigPreview {
		m.configScroll += dist
		m.clampConfigScroll()
		return
	}
	if m.showDetail {
		target := m.detailCursor + dist
		if target < 0 {
			target = 0
		}
		if target >= len(m.detailItems) {
			target = len(m.detailItems) - 1
		}
		if target >= 0 {
			m.detailCursor = target
			m.adjustDetailScroll()
		}
		return
	}
	// Main list
	m.cursor += dist
	if m.cursor < 0 {
		m.cursor = 0
	}
	m.clampCursor()
}

// depWarningLimit is how many startup warnings the dashboard lists before
// summarising the rest.
const depWarningLimit = 3

// listPrefixLines returns the number of lines drawn above the active tab's
// column header: the dashboard's startup-warning block.
func (m Model) listPrefixLines() int {
	if m.activeTab != tabDashboard {
		return 0
	}
	return ui.DependencyWarningLines(m.depWarnings, depWarningLimit)
}

// scrollHeight returns the number of lines available for scrollable list items
// after subtracting the fixed column header that each Render* function emits
// and any block drawn above it. Detail and diff views don't have a column
// header — use contentHeight() there.
func (m Model) scrollHeight() int {
	h := m.contentHeight() - 1 - m.listPrefixLines() // -1 for the column header line
	if h < 1 {
		return 1
	}
	return h
}

// adjustScroll keeps the cursor's visual line inside the visible viewport.
func (m *Model) adjustScroll() {
	if m.height == 0 {
		return
	}
	sh := m.scrollHeight()

	var cvl int
	switch m.activeTab {
	case tabDashboard:
		cvl = ui.RepoCursorLine(m.groupedRepos(), m.cursor)
	case tabPRs:
		cvl = ui.PRCursorLine(m.groupedPRs(), m.cursor)
	case tabBranches:
		cvl = ui.BranchCursorLine(m.groupedBranches(), m.cursor)
	case tabActivity:
		cvl = ui.CommitCursorLine(m.groupedActivity(), m.cursor)
	case tabCI:
		cvl = ui.CICursorLine(m.groupedRuns(), m.cursor)
	case tabIssues:
		cvl = ui.IssueCursorLine(m.groupedIssues(), m.cursor)
	case tabMilestones:
		cvl = ui.MilestoneCursorLine(m.groupedMilestones(), m.cursor)
	}

	so := m.scrollOffset[m.activeTab]
	if cvl < so {
		so = cvl
	}
	if cvl >= so+sh {
		so = cvl - sh + 1
	}
	if so < 0 {
		so = 0
	}
	m.scrollOffset[m.activeTab] = so
}

// maxScrollOffset returns the maximum scroll offset for the current tab so the
// last item is visible at the bottom of the viewport.
func (m Model) maxScrollOffset() int {
	var totalVL int
	switch m.activeTab {
	case tabDashboard:
		groups := m.groupedRepos()
		if len(groups) > 0 {
			g := groups[len(groups)-1]
			if len(g.Repos) > 0 {
				totalVL = ui.RepoCursorLine(groups, g.StartIdx+len(g.Repos)-1) + 1
			}
		}
	case tabPRs:
		groups := m.groupedPRs()
		if len(groups) > 0 {
			g := groups[len(groups)-1]
			if len(g.PRs) > 0 {
				totalVL = ui.PRCursorLine(groups, g.StartIdx+len(g.PRs)-1) + 1
			}
		}
	case tabBranches:
		groups := m.groupedBranches()
		if len(groups) > 0 {
			g := groups[len(groups)-1]
			if len(g.Branches) > 0 {
				totalVL = ui.BranchCursorLine(groups, g.StartIdx+len(g.Branches)-1) + 1
			}
		}
	case tabActivity:
		groups := m.groupedActivity()
		if len(groups) > 0 {
			g := groups[len(groups)-1]
			if len(g.Commits) > 0 {
				totalVL = ui.CommitCursorLine(groups, g.StartIdx+len(g.Commits)-1) + 1
			}
		}
	case tabCI:
		groups := m.groupedRuns()
		if len(groups) > 0 {
			g := groups[len(groups)-1]
			if len(g.Runs) > 0 {
				totalVL = ui.CICursorLine(groups, g.StartIdx+len(g.Runs)-1) + 1
			}
		}
	case tabIssues:
		groups := m.groupedIssues()
		if len(groups) > 0 {
			g := groups[len(groups)-1]
			if len(g.Issues) > 0 {
				totalVL = ui.IssueCursorLine(groups, g.StartIdx+len(g.Issues)-1) + 1
			}
		}
	case tabMilestones:
		groups := m.groupedMilestones()
		if len(groups) > 0 {
			g := groups[len(groups)-1]
			if len(g.Milestones) > 0 {
				totalVL = ui.MilestoneCursorLine(groups, g.StartIdx+len(g.Milestones)-1) + 1
			}
		}
	}
	mso := totalVL - m.scrollHeight()
	if mso < 0 {
		return 0
	}
	return mso
}

// termRowToCursor maps a terminal row (0-indexed) from a mouse click to a flat
// item index, or -1 if the row is part of the chrome (title, tabs, col header)
// or a non-selectable visual line (group header / blank separator).
//
// Chrome layout without profile bar, with the tabs on one row (rows 0-4):
//
//	0  title "grove"
//	1  blank
//	2  tabs + inline filter/sort indicator
//	3  blank
//	4  column header
//	5+ scrollable content
//
// With profile bar, rows shift down by 1 (profile bar is row 2, content tabs row 3).
// Tabs wrapped onto more rows (ui.TabRows) and a block drawn above the column
// header (listPrefixLines) shift them further.
func (m Model) termRowToCursor(termRow int) int {
	headerRows := 4 + ui.TabRows(tabNames, m.width)
	if m.showProfileBar() {
		headerRows++
	}
	headerRows += m.listPrefixLines()
	if termRow < headerRows {
		return -1
	}
	vl := (termRow - headerRows) + m.scrollOffset[m.activeTab]
	switch m.activeTab {
	case tabDashboard:
		return ui.RepoIndexAtVL(m.groupedRepos(), vl)
	case tabPRs:
		return ui.PRIndexAtVL(m.groupedPRs(), vl)
	case tabBranches:
		return ui.BranchIndexAtVL(m.groupedBranches(), vl)
	case tabActivity:
		return ui.CommitIndexAtVL(m.groupedActivity(), vl)
	case tabCI:
		return ui.CIIndexAtVL(m.groupedRuns(), vl)
	case tabIssues:
		return ui.IssueIndexAtVL(m.groupedIssues(), vl)
	case tabMilestones:
		return ui.MilestoneIndexAtVL(m.groupedMilestones(), vl)
	}
	return -1
}

// tabAtXY returns the tab index for a click at column x on the given tab row
// (0-based relative to the first tab row), or -1 if outside all tabs.
func tabAtXY(x, row, width int) int {
	return ui.TabHitTest(tabNames, x, row, width)
}

func (m Model) groupedRepos() []ui.RepoGroup {
	repos := m.filteredRepos()
	if !m.grouped {
		return []ui.RepoGroup{{Name: "", Repos: repos, StartIdx: 0}}
	}
	if m.activeProfile == -1 && len(m.cfg.Profiles) > 1 {
		return profileRepoGroups(repos, m.profileOrder())
	}
	p := m.activeProfileObj()
	return ui.BuildGroups(repos, p.GroupFor, p.GroupOrder)
}

func (m Model) groupedPRs() []ui.PRGroup {
	prs := m.filteredPRs()
	if !m.grouped {
		return []ui.PRGroup{{Name: "", PRs: prs, StartIdx: 0}}
	}
	if m.activeProfile == -1 && len(m.cfg.Profiles) > 1 {
		return profilePRGroups(prs, m.profileOrder())
	}
	p := m.activeProfileObj()
	return ui.BuildPRGroups(prs, p.GroupFor, p.GroupOrder)
}

func (m Model) groupedBranches() []ui.BranchGroup {
	branches := m.filteredBranches()
	if !m.grouped {
		return []ui.BranchGroup{{Name: "", Branches: branches, StartIdx: 0}}
	}
	if m.activeProfile == -1 && len(m.cfg.Profiles) > 1 {
		return profileBranchGroups(branches, m.profileOrder())
	}
	p := m.activeProfileObj()
	return ui.BuildBranchGroups(branches, p.GroupFor, p.GroupOrder)
}

func (m Model) groupedRuns() []ui.CIGroup {
	runs := m.filteredRuns()
	if !m.grouped {
		return []ui.CIGroup{{Name: "", Runs: runs, StartIdx: 0}}
	}
	if m.activeProfile == -1 && len(m.cfg.Profiles) > 1 {
		return profileCIGroups(runs, m.profileOrder())
	}
	p := m.activeProfileObj()
	return ui.BuildCIGroups(runs, p.GroupFor, p.GroupOrder)
}

func (m Model) groupedIssues() []ui.IssueGroup {
	issues := m.filteredIssues()
	if !m.grouped {
		return []ui.IssueGroup{{Name: "", Issues: issues, StartIdx: 0}}
	}
	if m.activeProfile == -1 && len(m.cfg.Profiles) > 1 {
		return profileIssueGroups(issues, m.profileOrder())
	}
	p := m.activeProfileObj()
	return ui.BuildIssueGroups(issues, p.GroupFor, p.GroupOrder)
}

func (m Model) groupedMilestones() []ui.MilestoneGroup {
	milestones := m.filteredMilestones()
	if !m.grouped {
		return []ui.MilestoneGroup{{Name: "", Milestones: milestones, StartIdx: 0}}
	}
	if m.activeProfile == -1 && len(m.cfg.Profiles) > 1 {
		return profileMilestoneGroups(milestones, m.profileOrder())
	}
	p := m.activeProfileObj()
	return ui.BuildMilestoneGroups(milestones, p.GroupFor, p.GroupOrder)
}

func (m Model) groupedActivity() []ui.CommitGroup {
	commits := m.filteredActivity()
	if !m.grouped {
		return []ui.CommitGroup{{Name: "", Commits: commits, StartIdx: 0}}
	}
	if m.activeProfile == -1 && len(m.cfg.Profiles) > 1 {
		return profileCommitGroups(commits, m.profileOrder())
	}
	p := m.activeProfileObj()
	return ui.BuildCommitGroups(commits, p.GroupFor, p.GroupOrder)
}

// blockHighlightValue returns the match string for the current highlight field
// by inspecting the item at the cursor in grouped order.
func (m Model) blockHighlightValue() string {
	if m.highlightField == "" {
		return ""
	}
	flat := 0
	switch m.activeTab {
	case tabDashboard:
		if m.highlightField != "subject" {
			return ""
		}
		ciConclusion := map[string]string{}
		for _, r := range m.runs {
			key := model.CheckoutKey(r.Profile, r.Repo, r.RepoPath)
			if _, seen := ciConclusion[key]; !seen {
				if r.Status != "completed" {
					ciConclusion[key] = "running"
				} else {
					ciConclusion[key] = r.Conclusion
				}
			}
		}
		for _, g := range m.groupedRepos() {
			for _, r := range g.Repos {
				if flat == m.cursor {
					s := ciConclusion[r.Key()]
					if s == "" {
						s = "—"
					}
					return s
				}
				flat++
			}
		}
	case tabPRs:
		for _, g := range m.groupedPRs() {
			for _, pr := range g.PRs {
				if flat == m.cursor {
					if m.highlightField == "repo" {
						return localRepoName(pr.Repo, pr.RepoPath)
					}
					return cyclePrefix(pr.Title)
				}
				flat++
			}
		}
	case tabBranches:
		for _, g := range m.groupedBranches() {
			for _, br := range g.Branches {
				if flat == m.cursor {
					if m.highlightField == "repo" {
						return localRepoName(br.Repo, br.RepoPath)
					}
					return cyclePrefix(br.Name)
				}
				flat++
			}
		}
	case tabActivity:
		for _, g := range m.groupedActivity() {
			for _, c := range g.Commits {
				if flat == m.cursor {
					if m.highlightField == "repo" {
						return c.Repo
					}
					return cyclePrefix(c.Subject)
				}
				flat++
			}
		}
	case tabCI:
		for _, g := range m.groupedRuns() {
			for _, r := range g.Runs {
				if flat == m.cursor {
					if m.highlightField == "repo" {
						return localRepoName(r.Repo, r.RepoPath)
					}
					return cyclePrefix(r.WorkflowName)
				}
				flat++
			}
		}
	case tabIssues:
		for _, g := range m.groupedIssues() {
			for _, iss := range g.Issues {
				if flat == m.cursor {
					if m.highlightField == "repo" {
						return localRepoName(iss.Repo, iss.RepoPath)
					}
					return cyclePrefix(iss.Title)
				}
				flat++
			}
		}
	case tabMilestones:
		for _, g := range m.groupedMilestones() {
			for _, ms := range g.Milestones {
				if flat == m.cursor {
					if m.highlightField == "repo" {
						return localRepoName(ms.Repo, ms.RepoPath)
					}
					return cyclePrefix(ms.Title)
				}
				flat++
			}
		}
	}
	return ""
}

// jumpRepo moves the cursor to the start of the next/previous repo block.
// In tabs 2–4 a "block" is a run of items sharing the same repo name in the
// current display order.  In tab 1 it jumps between repos that need attention
// (dirty or behind origin).
// Uses grouped order so cursor indices match the rendered view.
func (m *Model) jumpRepo(dir int) {
	var starts []int
	switch m.activeTab {
	case tabDashboard:
		for _, g := range m.groupedRepos() {
			for j, r := range g.Repos {
				if r.Dirty || r.Behind > 0 {
					starts = append(starts, g.StartIdx+j)
				}
			}
		}
	case tabPRs:
		last := ""
		for _, g := range m.groupedPRs() {
			for j, pr := range g.PRs {
				if name := localRepoName(pr.Repo, pr.RepoPath); name != last {
					starts = append(starts, g.StartIdx+j)
					last = name
				}
			}
		}
	case tabBranches:
		last := ""
		for _, g := range m.groupedBranches() {
			for j, br := range g.Branches {
				if name := localRepoName(br.Repo, br.RepoPath); name != last {
					starts = append(starts, g.StartIdx+j)
					last = name
				}
			}
		}
	case tabActivity:
		last := ""
		for _, g := range m.groupedActivity() {
			for j, c := range g.Commits {
				if c.Repo != last {
					starts = append(starts, g.StartIdx+j)
					last = c.Repo
				}
			}
		}
	case tabCI:
		last := ""
		for _, g := range m.groupedRuns() {
			for j, r := range g.Runs {
				if name := localRepoName(r.Repo, r.RepoPath); name != last {
					starts = append(starts, g.StartIdx+j)
					last = name
				}
			}
		}
	case tabIssues:
		last := ""
		for _, g := range m.groupedIssues() {
			for j, iss := range g.Issues {
				if name := localRepoName(iss.Repo, iss.RepoPath); name != last {
					starts = append(starts, g.StartIdx+j)
					last = name
				}
			}
		}
	case tabMilestones:
		last := ""
		for _, g := range m.groupedMilestones() {
			for j, ms := range g.Milestones {
				if name := localRepoName(ms.Repo, ms.RepoPath); name != last {
					starts = append(starts, g.StartIdx+j)
					last = name
				}
			}
		}
	}
	m.jumpTo(starts, dir)
}

// jumpSubject moves the cursor to the next/previous block of items sharing
// the same subject prefix (commit message / PR title / branch name).
// On the dashboard it jumps by branch name.
func (m *Model) jumpSubject(dir int) {
	var starts []int
	switch m.activeTab {
	case tabDashboard:
		// Build a CI-conclusion lookup (runs are sorted newest-first).
		ciConclusion := map[string]string{}
		for _, r := range m.runs {
			key := model.CheckoutKey(r.Profile, r.Repo, r.RepoPath)
			if _, seen := ciConclusion[key]; !seen {
				if r.Status != "completed" {
					ciConclusion[key] = "running"
				} else {
					ciConclusion[key] = r.Conclusion
				}
			}
		}
		last := ""
		for _, g := range m.groupedRepos() {
			for j, r := range g.Repos {
				status := ciConclusion[r.Key()]
				if status == "" {
					status = "—"
				}
				if status != last {
					starts = append(starts, g.StartIdx+j)
					last = status
				}
			}
		}
	case tabPRs:
		last := ""
		for _, g := range m.groupedPRs() {
			for j, pr := range g.PRs {
				if p := cyclePrefix(pr.Title); p != last {
					starts = append(starts, g.StartIdx+j)
					last = p
				}
			}
		}
	case tabBranches:
		last := ""
		for _, g := range m.groupedBranches() {
			for j, br := range g.Branches {
				if p := cyclePrefix(br.Name); p != last {
					starts = append(starts, g.StartIdx+j)
					last = p
				}
			}
		}
	case tabActivity:
		last := ""
		for _, g := range m.groupedActivity() {
			for j, c := range g.Commits {
				if p := cyclePrefix(c.Subject); p != last {
					starts = append(starts, g.StartIdx+j)
					last = p
				}
			}
		}
	case tabCI:
		last := ""
		for _, g := range m.groupedRuns() {
			for j, r := range g.Runs {
				if p := cyclePrefix(r.WorkflowName); p != last {
					starts = append(starts, g.StartIdx+j)
					last = p
				}
			}
		}
	case tabIssues:
		last := ""
		for _, g := range m.groupedIssues() {
			for j, iss := range g.Issues {
				if p := cyclePrefix(iss.Title); p != last {
					starts = append(starts, g.StartIdx+j)
					last = p
				}
			}
		}
	case tabMilestones:
		last := ""
		for _, g := range m.groupedMilestones() {
			for j, ms := range g.Milestones {
				if p := cyclePrefix(ms.Title); p != last {
					starts = append(starts, g.StartIdx+j)
					last = p
				}
			}
		}
	}
	m.jumpTo(starts, dir)
}

// jumpTo is the shared navigation kernel for jumpRepo/jumpSubject/jumpGroup.
func (m *Model) jumpTo(starts []int, dir int) {
	if len(starts) == 0 {
		return
	}
	cur := len(starts) - 1
	for i, si := range starts {
		if m.cursor < si {
			cur = i - 1
			break
		}
	}
	next := cur + dir
	if next < 0 {
		next = 0
	}
	if next >= len(starts) {
		next = len(starts) - 1
	}
	m.cursor = starts[next]
	m.adjustScroll()
	// Try to show context (group header / blank separator) above the cursor
	// by pulling the viewport up by 2 lines.  Re-call adjustScroll afterward
	// so the cursor is never pushed below the visible area.
	t := m.activeTab
	if so := m.scrollOffset[t]; so >= 2 {
		m.scrollOffset[t] = so - 2
	} else {
		m.scrollOffset[t] = 0
	}
	m.adjustScroll()
}

// repoForDetailNav resolves a cursor index (in the current tab's grouped order)
// to the associated Repo for loading into the detail pane.  Used by [/] navigation
// so the detail pane cycles through the source tab's items, not always Dashboard repos.
func (m Model) repoForDetailNav(idx int) (model.Repo, bool) {
	flat := 0
	switch m.activeTab {
	case tabDashboard:
		for _, g := range m.groupedRepos() {
			for _, r := range g.Repos {
				if flat == idx {
					return r, true
				}
				flat++
			}
		}
	case tabPRs:
		for _, g := range m.groupedPRs() {
			for _, pr := range g.PRs {
				if flat == idx {
					return m.repoByRow(pr.Repo, pr.Profile, pr.RepoPath)
				}
				flat++
			}
		}
	case tabBranches:
		for _, g := range m.groupedBranches() {
			for _, br := range g.Branches {
				if flat == idx {
					return m.repoByRow(br.Repo, br.Profile, br.RepoPath)
				}
				flat++
			}
		}
	case tabActivity:
		for _, g := range m.groupedActivity() {
			for _, c := range g.Commits {
				if flat == idx {
					return m.repoByRow(c.Repo, c.Profile, c.RepoPath)
				}
				flat++
			}
		}
	case tabCI:
		for _, g := range m.groupedRuns() {
			for _, r := range g.Runs {
				if flat == idx {
					return m.repoByRow(r.Repo, r.Profile, r.RepoPath)
				}
				flat++
			}
		}
	case tabIssues:
		for _, g := range m.groupedIssues() {
			for _, iss := range g.Issues {
				if flat == idx {
					return m.repoByRow(iss.Repo, iss.Profile, iss.RepoPath)
				}
				flat++
			}
		}
	case tabMilestones:
		for _, g := range m.groupedMilestones() {
			for _, ms := range g.Milestones {
				if flat == idx {
					return m.repoByRow(ms.Repo, ms.Profile, ms.RepoPath)
				}
				flat++
			}
		}
	}
	return model.Repo{}, false
}

// repoByName returns the full Repo struct matched by base name.
func (m Model) repoByName(baseName string) (model.Repo, bool) {
	for _, r := range m.repos {
		if r.Name == baseName {
			return r, true
		}
	}
	return model.Repo{}, false
}

// repoByRow returns the repo a row belongs to. A row that names its checkout
// matches only that checkout, never another repo with the same name. Rows
// without a path match by profile and name, then by name alone.
//
// A checkout that is in several profiles is loaded once, for the first of them. The
// repo returned here has the profile and owner of the row, so that links and lookups
// go to the forge the row came from.
func (m Model) repoByRow(repo, profile, repoPath string) (model.Repo, bool) {
	if repoPath != "" {
		for _, r := range m.repos {
			if r.Path != repoPath {
				continue
			}
			if p, ok := profileByName(m.cfg.Profiles, profile); ok && p.Name != r.Profile {
				r.Profile = p.Name
				r.Owner = p.CodeRemote(r.Name, r.Path).Owner
			}
			return r, true
		}
		return model.Repo{}, false
	}
	name := localRepoName(repo, repoPath)
	for _, r := range m.repos {
		if r.Name == name && (profile == "" || r.Profile == profile) {
			return r, true
		}
	}
	return m.repoByName(name)
}

func (m Model) repoPathForRow(repo, profile, repoPath string) string {
	if r, ok := m.repoByRow(repo, profile, repoPath); ok {
		return r.Path
	}
	return ""
}

func rowMatchesRepo(repo, profile, repoPath string, r model.Repo) bool {
	if profile != "" && profile != r.Profile {
		return false
	}
	if repoPath != "" {
		return repoPath == r.Path
	}
	return localRepoName(repo, repoPath) == r.Name
}

// repoPathAtCursor returns the local path for the currently selected item by
// walking the grouped structure. This is necessary because BuildGroups sorts
// groups and reassigns StartIdx in group order, so m.cursor is an index into
// the grouped flat sequence — not the original filteredRepos() order.
func (m Model) repoPathAtCursor() string {
	flat := 0
	switch m.activeTab {
	case tabDashboard:
		for _, g := range m.groupedRepos() {
			for _, r := range g.Repos {
				if flat == m.cursor {
					return r.Path
				}
				flat++
			}
		}
	case tabPRs:
		for _, g := range m.groupedPRs() {
			for _, pr := range g.PRs {
				if flat == m.cursor {
					return m.repoPathForRow(pr.Repo, pr.Profile, pr.RepoPath)
				}
				flat++
			}
		}
	case tabBranches:
		for _, g := range m.groupedBranches() {
			for _, br := range g.Branches {
				if flat == m.cursor {
					return m.repoPathForRow(br.Repo, br.Profile, br.RepoPath)
				}
				flat++
			}
		}
	case tabActivity:
		for _, g := range m.groupedActivity() {
			for _, c := range g.Commits {
				if flat == m.cursor {
					return m.repoPathForRow(c.Repo, c.Profile, c.RepoPath)
				}
				flat++
			}
		}
	case tabCI:
		for _, g := range m.groupedRuns() {
			for _, r := range g.Runs {
				if flat == m.cursor {
					return m.repoPathForRow(r.Repo, r.Profile, r.RepoPath)
				}
				flat++
			}
		}
	case tabIssues:
		for _, g := range m.groupedIssues() {
			for _, iss := range g.Issues {
				if flat == m.cursor {
					return m.repoPathForRow(iss.Repo, iss.Profile, iss.RepoPath)
				}
				flat++
			}
		}
	case tabMilestones:
		for _, g := range m.groupedMilestones() {
			for _, ms := range g.Milestones {
				if flat == m.cursor {
					return m.repoPathForRow(ms.Repo, ms.Profile, ms.RepoPath)
				}
				flat++
			}
		}
	}
	return ""
}

// selectionKeys returns an identity key for each row of the active tab, in
// display order, so the selection can follow its item when data reloads.
func (m Model) selectionKeys() []string {
	var keys []string
	switch m.activeTab {
	case tabDashboard:
		for _, g := range m.groupedRepos() {
			for _, r := range g.Repos {
				keys = append(keys, r.Key())
			}
		}
	case tabPRs:
		for _, g := range m.groupedPRs() {
			for _, pr := range g.PRs {
				keys = append(keys, repoItemKey(pr.Profile, pr.RepoPath, strconv.Itoa(pr.Number)))
			}
		}
	case tabBranches:
		for _, g := range m.groupedBranches() {
			for _, br := range g.Branches {
				keys = append(keys, prBranchKey(br.Profile, br.RepoPath, br.Name))
			}
		}
	case tabActivity:
		for _, g := range m.groupedActivity() {
			for _, c := range g.Commits {
				keys = append(keys, c.RepoPath+"@"+c.Hash)
			}
		}
	case tabCI:
		for _, g := range m.groupedRuns() {
			for _, r := range g.Runs {
				keys = append(keys, repoItemKey(r.Profile, r.RepoPath, strconv.FormatInt(r.RunID, 10)))
			}
		}
	case tabIssues:
		for _, g := range m.groupedIssues() {
			for _, iss := range g.Issues {
				keys = append(keys, repoItemKey(iss.Profile, iss.RepoPath, strconv.Itoa(iss.Number)))
			}
		}
	case tabMilestones:
		for _, g := range m.groupedMilestones() {
			for _, ms := range g.Milestones {
				keys = append(keys, repoItemKey(ms.Profile, ms.RepoPath, strconv.Itoa(ms.Number)))
			}
		}
	}
	return keys
}

// selectionKey returns the identity key of the row under the cursor, or ""
// when the cursor is on no row.
func (m Model) selectionKey() string {
	keys := m.selectionKeys()
	if m.cursor < 0 || m.cursor >= len(keys) {
		return ""
	}
	return keys[m.cursor]
}

// restoreSelection moves the cursor back onto the row identified by key after
// a reload re-sorted or changed the list. If that row is gone, the cursor
// stays at its position, clamped to the new list.
func (m *Model) restoreSelection(key string) {
	if key != "" {
		for i, k := range m.selectionKeys() {
			if k == key {
				m.cursor = i
				m.adjustScroll()
				return
			}
		}
	}
	m.clampCursor()
}

// repoItemKey identifies one item of a repo by its local checkout, so repos
// that share a name in different directories are kept apart. NUL cannot occur
// in paths or branch names, so the parts cannot run together.
func repoItemKey(profile, repoPath, id string) string {
	return profile + "\x00" + repoPath + "\x00" + id
}

// repoAtCursor returns the repo at the cursor by walking grouped order.
// Returns (repo, true) or (zero, false) if cursor is out of range.
func (m Model) repoAtCursor() (model.Repo, bool) {
	flat := 0
	for _, g := range m.groupedRepos() {
		for _, r := range g.Repos {
			if flat == m.cursor {
				return r, true
			}
			flat++
		}
	}
	return model.Repo{}, false
}

// prAtCursor returns the PR at the cursor by walking grouped order.
func (m Model) prAtCursor() (model.PR, bool) {
	flat := 0
	for _, g := range m.groupedPRs() {
		for _, pr := range g.PRs {
			if flat == m.cursor {
				return pr, true
			}
			flat++
		}
	}
	return model.PR{}, false
}

// branchAtCursor returns the branch at the cursor by walking grouped order.
func (m Model) branchAtCursor() (model.BranchInfo, bool) {
	flat := 0
	for _, g := range m.groupedBranches() {
		for _, br := range g.Branches {
			if flat == m.cursor {
				return br, true
			}
			flat++
		}
	}
	return model.BranchInfo{}, false
}

// commitAtCursor returns the Activity commit at the cursor by walking grouped order.
func (m Model) commitAtCursor() (model.Commit, bool) {
	flat := 0
	for _, g := range m.groupedActivity() {
		for _, c := range g.Commits {
			if flat == m.cursor {
				return c, true
			}
			flat++
		}
	}
	return model.Commit{}, false
}

// runAtCursor returns the CI run at the cursor by walking grouped order.
func (m Model) runAtCursor() (model.WorkflowRun, bool) {
	flat := 0
	for _, g := range m.groupedRuns() {
		for _, r := range g.Runs {
			if flat == m.cursor {
				return r, true
			}
			flat++
		}
	}
	return model.WorkflowRun{}, false
}

func (m Model) issueAtCursor() (model.Issue, bool) {
	flat := 0
	for _, g := range m.groupedIssues() {
		for _, iss := range g.Issues {
			if flat == m.cursor {
				return iss, true
			}
			flat++
		}
	}
	return model.Issue{}, false
}

func (m Model) milestoneAtCursor() (model.Milestone, bool) {
	flat := 0
	for _, g := range m.groupedMilestones() {
		for _, ms := range g.Milestones {
			if flat == m.cursor {
				return ms, true
			}
			flat++
		}
	}
	return model.Milestone{}, false
}

// detailSectionStarts returns the line indices where each section of the detail pane
// starts, plus a sentinel total-line-count as the last element.
// Indices: [0]header, [1]local branches, [2]remote branches,
//
//	[3]open PRs, [4]CI runs, [5]recent commits, [6]sentinel.
func (m Model) detailSectionStarts() []int {
	// itemLines is the number of data rows a section with n items renders.
	itemLines := func(n, cap int) int {
		if n == 0 {
			return 1 // "(none)" line
		}
		if n <= cap {
			return n
		}
		return cap + 1 // cap rows + "… N more"
	}
	// sh is total line height of one section: title + items + optional blank separator.
	sh := func(n, cap int, blank bool) int {
		h := 1 + itemLines(n, cap)
		if blank {
			h++ // trailing blank line between sections
		}
		return h
	}

	// Header block: name + divider + blank + (branch, status, sync, path) + optional stats + blank
	headerLines := 8
	if model.ShowStats(m.detailStats, m.detailErrs) {
		headerLines++
	}

	// Count remote branches and CI runs for the repo currently shown in detail.
	var remoteCount, ciCount int
	for _, br := range m.branches {
		if rowMatchesRepo(br.Repo, br.Profile, br.RepoPath, m.detailRepo) {
			remoteCount++
		}
	}
	for _, r := range m.runs {
		if rowMatchesRepo(r.Repo, r.Profile, r.RepoPath, m.detailRepo) {
			ciCount++
		}
	}

	pos := headerLines
	starts := []int{0, pos} // header=0, local_branches=headerLines

	pos += sh(len(m.detailBranches), 12, true)
	starts = append(starts, pos) // remote_branches

	pos += sh(remoteCount, 12, true)
	starts = append(starts, pos) // prs

	pos += sh(len(m.detailPRs), 10, true)
	starts = append(starts, pos) // issues

	pos += sh(len(m.detailIssues), 10, true)
	starts = append(starts, pos) // ci_runs

	pos += sh(ciCount, 8, true)
	starts = append(starts, pos) // commits

	pos += sh(len(m.detailCommits), 10, false) // last section: no trailing blank
	starts = append(starts, pos)               // sentinel = total line count

	return starts
}

// detailRemoteBranches returns the remote branches for the repo currently shown
// in the detail pane, filtered from the global branch list.
func (m Model) detailRemoteBranches() []model.BranchInfo {
	name := m.detailRepo.Name
	if name == "" {
		return nil
	}
	var out []model.BranchInfo
	for _, br := range m.branches {
		if rowMatchesRepo(br.Repo, br.Profile, br.RepoPath, m.detailRepo) {
			out = append(out, br)
		}
	}
	return out
}

// detailCIRuns returns the CI runs for the repo currently shown in the detail
// pane, filtered from the global runs list.
func (m Model) detailCIRuns() []model.WorkflowRun {
	name := m.detailRepo.Name
	if name == "" {
		return nil
	}
	var out []model.WorkflowRun
	for _, r := range m.runs {
		if rowMatchesRepo(r.Repo, r.Profile, r.RepoPath, m.detailRepo) {
			out = append(out, r)
		}
	}
	return out
}

// buildDetailItems constructs the flat list of selectable items in the detail
// pane, recording each item's section type, data index, and rendered line.
// The line counting must exactly match RenderRepoDetail's output.
func (m *Model) buildDetailItems() {
	m.detailItems = m.detailItems[:0]

	// Header block: name, divider, blank, branch, status, sync, path = 7 lines
	line := 7
	if model.ShowStats(m.detailStats, m.detailErrs) {
		line++ // stats line
	}
	line++ // trailing blank after header

	// Helper: process one section. Returns next line after the section.
	// For each rendered item (up to cap), appends a detailItem.
	type sectionDef struct {
		sect  detailSect
		count int
		cap   int
	}
	sections := []sectionDef{
		{detailLocalBranch, len(m.detailBranches), 12},
		{detailRemoteBranch, len(m.detailRemoteBranches()), 12},
		{detailPR, len(m.detailPRs), 10},
		{detailIssue, len(m.detailIssues), 10},
		{detailCIRun, len(m.detailCIRuns()), 8},
		{detailCommit, len(m.detailCommits), 10},
	}

	for si, s := range sections {
		line++ // section header line
		if s.count == 0 {
			line++ // "(none)" line
		} else {
			rendered := s.count
			if rendered > s.cap {
				rendered = s.cap
			}
			for i := 0; i < rendered; i++ {
				m.detailItems = append(m.detailItems, detailItem{
					Section: s.sect,
					Index:   i,
					Line:    line,
				})
				line++
			}
			if s.count > s.cap {
				line++ // "… N more" line
			}
		}
		// Trailing blank after every section except the last
		if si < len(sections)-1 {
			line++
		}
	}
}

// detailItemKey identifies a detail item. Branches and CI runs reload while the
// pane is open, so their position does not identify them.
func (m Model) detailItemKey(item detailItem) string {
	id := strconv.Itoa(item.Index)
	switch item.Section {
	case detailRemoteBranch:
		br := m.detailRemoteBranches()[item.Index]
		id = repoItemKey(br.Profile, br.RepoPath, br.Name)
	case detailCIRun:
		r := m.detailCIRuns()[item.Index]
		id = repoItemKey(r.Profile, r.RepoPath, strconv.FormatInt(r.RunID, 10))
	}
	return strconv.Itoa(int(item.Section)) + "\x00" + id
}

// detailSelectionKey returns the key of the selected detail item, or "" when
// there is none.
func (m Model) detailSelectionKey() string {
	if !m.showDetail || m.detailCursor < 0 || m.detailCursor >= len(m.detailItems) {
		return ""
	}
	return m.detailItemKey(m.detailItems[m.detailCursor])
}

// restoreDetailSelection rebuilds the detail items after a reload changed the
// sections, and moves the cursor back onto the item identified by key. If that
// item is gone, the cursor stays at its position, clamped to the new list. The view follows the
// cursor unless the user had scrolled away from it.
func (m *Model) restoreDetailSelection(key string) {
	if !m.showDetail {
		return
	}
	line := m.detailCursorLine()
	cursorVisible := line >= m.detailScroll && line < m.detailScroll+m.contentHeight()
	m.buildDetailItems()
	m.detailCursor = max(0, min(m.detailCursor, len(m.detailItems)-1))
	for i, item := range m.detailItems {
		if key != "" && m.detailItemKey(item) == key {
			m.detailCursor = i
			break
		}
	}
	if cursorVisible {
		m.adjustDetailScroll()
	} else {
		m.clampDetailScroll()
	}
}

// diffTotalLines returns the total number of rendered lines in the diff pane,
// matching what RenderDiff emits (2 header lines + content lines + trailing blank).
func (m Model) diffTotalLines() int {
	content := ui.RenderDiff(m.diffCommit.Repo, m.diffCommit.Hash, m.diffContent, m.diffPreColored)
	return len(strings.Split(content, "\n"))
}

// diffFileStarts returns the rendered-line indices where each file change begins
// ("diff --git ..." lines), offset by the 2-line RenderDiff header.
func (m Model) diffFileStarts() []int {
	var starts []int
	for i, line := range strings.Split(m.diffContent, "\n") {
		if strings.HasPrefix(line, "diff --git") {
			starts = append(starts, i+2) // +2 for title + divider added by RenderDiff
		}
	}
	return starts
}

// detailCursorLine returns the rendered line number of the current detail cursor.
func (m Model) detailCursorLine() int {
	if m.detailCursor >= 0 && m.detailCursor < len(m.detailItems) {
		return m.detailItems[m.detailCursor].Line
	}
	return 0
}

// adjustDetailScroll keeps the detail cursor's line inside the visible viewport.
func (m *Model) adjustDetailScroll() {
	if m.height == 0 || len(m.detailItems) == 0 {
		return
	}
	ch := m.contentHeight()
	line := m.detailCursorLine()
	if line < m.detailScroll {
		m.detailScroll = line
	}
	if line >= m.detailScroll+ch {
		m.detailScroll = line - ch + 1
	}
	if m.detailScroll < 0 {
		m.detailScroll = 0
	}
}

// detailJumpSection moves the detail cursor to the first item of the
// next (+1) or previous (-1) section.
func (m *Model) detailJumpSection(dir int) {
	if len(m.detailItems) == 0 {
		return
	}
	cur := m.detailItems[m.detailCursor].Section
	if dir > 0 {
		for i := m.detailCursor + 1; i < len(m.detailItems); i++ {
			if m.detailItems[i].Section != cur {
				m.detailCursor = i
				m.adjustDetailScroll()
				return
			}
		}
		// Already in last section — go to last item.
		m.detailCursor = len(m.detailItems) - 1
		m.adjustDetailScroll()
	} else {
		// Find start of current section, then go to start of previous.
		secStart := m.detailCursor
		for secStart > 0 && m.detailItems[secStart-1].Section == cur {
			secStart--
		}
		if secStart == 0 {
			// Already at first section — stay at first item.
			m.detailCursor = 0
			m.adjustDetailScroll()
			return
		}
		// secStart-1 is last item of previous section; find its start.
		prev := m.detailItems[secStart-1].Section
		target := secStart - 1
		for target > 0 && m.detailItems[target-1].Section == prev {
			target--
		}
		m.detailCursor = target
		m.adjustDetailScroll()
	}
}

// clampDiffScroll clamps m.diffScroll to [0, totalLines-contentHeight].
func (m *Model) clampDiffScroll() {
	maxScroll := max(0, m.diffTotalLines()-m.contentHeight())
	if m.diffScroll > maxScroll {
		m.diffScroll = maxScroll
	}
	if m.diffScroll < 0 {
		m.diffScroll = 0
	}
}

func (m Model) configPreviewTotalLines() int {
	if m.configPreview == "" {
		return 0
	}
	width := m.width
	if width == 0 {
		width = 120
	}
	return len(strings.Split(ui.RenderConfigPreview(m.configPreview, width), "\n"))
}

// clampConfigScroll clamps m.configScroll to [0, totalLines-contentHeight].
func (m *Model) clampConfigScroll() {
	maxScroll := max(0, m.configPreviewTotalLines()-m.contentHeight())
	if m.configScroll > maxScroll {
		m.configScroll = maxScroll
	}
	if m.configScroll < 0 {
		m.configScroll = 0
	}
}

// clampDetailScroll clamps m.detailScroll to [0, totalLines-contentHeight].
func (m *Model) clampDetailScroll() {
	sects := m.detailSectionStarts()
	total := sects[len(sects)-1]
	maxScroll := max(0, total-m.contentHeight())
	if m.detailScroll > maxScroll {
		m.detailScroll = maxScroll
	}
	if m.detailScroll < 0 {
		m.detailScroll = 0
	}
}

// jumpGroup moves the cursor to the start of the next (+1) or previous (-1) group.
func (m *Model) jumpGroup(dir int) {
	var starts []int
	switch m.activeTab {
	case tabDashboard:
		for _, g := range m.groupedRepos() {
			starts = append(starts, g.StartIdx)
		}
	case tabPRs:
		starts = ui.PRGroupStarts(m.groupedPRs())
	case tabBranches:
		starts = ui.BranchGroupStarts(m.groupedBranches())
	case tabActivity:
		starts = ui.CommitGroupStarts(m.groupedActivity())
	case tabCI:
		starts = ui.CIGroupStarts(m.groupedRuns())
	case tabIssues:
		starts = ui.IssueGroupStarts(m.groupedIssues())
	case tabMilestones:
		starts = ui.MilestoneGroupStarts(m.groupedMilestones())
	}
	m.jumpTo(starts, dir)
}
