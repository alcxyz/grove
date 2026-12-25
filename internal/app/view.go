package app

import (
	"fmt"
	"strings"
	"time"

	"github.com/alcxyz/grove/internal/config"
	"github.com/alcxyz/grove/internal/model"
	"github.com/alcxyz/grove/internal/ui"
)

// infoBarParts returns the context-aware pieces for the bottom info bar.
func (m Model) infoBarParts() []string {
	if m.showHelp {
		return []string{"? close help"}
	}
	if m.showConfigPreview {
		return []string{", close config", "j/k scroll", "gg/G top/bottom"}
	}
	if m.showDiff {
		return []string{
			fmt.Sprintf("%s  %s", m.diffCommit.Repo, m.diffCommit.Hash),
			"j/k scroll",
			"[/] next/prev commit",
			"{/} files",
			"o open in browser",
			"esc back",
		}
	}
	if m.showDetail {
		return []string{"j/k select", "[/] next/prev repo", "{/} sections", "space/o/e act", "esc back"}
	}
	if m.filtering {
		return []string{"type to filter", "enter confirm", "esc clear"}
	}

	var parts []string
	switch m.activeTab {
	case tabDashboard:
		repos := m.filteredRepos()
		dirty, behind, ahead := 0, 0, 0
		for _, r := range repos {
			if r.Dirty {
				dirty++
			}
			if r.Behind > 0 {
				behind++
			}
			if r.Ahead > 0 {
				ahead++
			}
		}
		parts = append(parts, fmt.Sprintf("%d repos", len(repos)))
		if dirty > 0 {
			parts = append(parts, ui.DirtyStyle.Render(fmt.Sprintf("%d dirty", dirty)))
		}
		if behind > 0 {
			parts = append(parts, ui.BehindStyle.Render(fmt.Sprintf("%d behind", behind)))
		}
		if ahead > 0 {
			parts = append(parts, ui.AheadStyle.Render(fmt.Sprintf("%d ahead", ahead)))
		}
	case tabPRs:
		prs := m.filteredPRs()
		approved, changes, review := 0, 0, 0
		for _, pr := range prs {
			switch pr.ReviewDecision {
			case "APPROVED":
				approved++
			case "CHANGES_REQUESTED":
				changes++
			case "REVIEW_REQUIRED":
				review++
			}
		}
		parts = append(parts, fmt.Sprintf("%d open PRs", len(prs)))
		if approved > 0 {
			parts = append(parts, ui.ApprovedStyle.Render(fmt.Sprintf("%d ✓ approved", approved)))
		}
		if changes > 0 {
			parts = append(parts, ui.ChangesStyle.Render(fmt.Sprintf("%d ✗ changes", changes)))
		}
		if review > 0 {
			parts = append(parts, ui.ReviewStyle.Render(fmt.Sprintf("%d ● review", review)))
		}
	case tabBranches:
		branches := m.filteredBranches()
		repos := map[string]struct{}{}
		for _, br := range branches {
			repos[repoDataKey(br.Profile, localRepoName(br.Repo, br.RepoPath))] = struct{}{}
		}
		parts = append(parts,
			fmt.Sprintf("%d branches", len(branches)),
			fmt.Sprintf("%d repos", len(repos)),
		)
	case tabActivity:
		commits := m.filteredActivity()
		repos := map[string]struct{}{}
		for _, c := range commits {
			repos[c.Repo] = struct{}{}
		}
		parts = append(parts,
			fmt.Sprintf("%d commits", len(commits)),
			fmt.Sprintf("%d repos", len(repos)),
		)
	case tabCI:
		runs := m.filteredRuns()
		repos := map[string]struct{}{}
		failed := 0
		for _, r := range runs {
			repos[repoDataKey(r.Profile, localRepoName(r.Repo, r.RepoPath))] = struct{}{}
			if r.Conclusion == "failure" || r.Conclusion == "timed_out" || r.Conclusion == "startup_failure" {
				failed++
			}
		}
		parts = append(parts,
			fmt.Sprintf("%d runs", len(runs)),
			fmt.Sprintf("%d repos", len(repos)),
		)
		if failed > 0 {
			parts = append(parts, ui.FailStyle.Render(fmt.Sprintf("%d failed", failed)))
		}
	case tabIssues:
		issues := m.filteredIssues()
		repos := map[string]struct{}{}
		for _, iss := range issues {
			repos[repoDataKey(iss.Profile, localRepoName(iss.Repo, iss.RepoPath))] = struct{}{}
		}
		parts = append(parts,
			fmt.Sprintf("%d issues", len(issues)),
			fmt.Sprintf("%d repos", len(repos)),
		)
	case tabMilestones:
		milestones := m.filteredMilestones()
		repos := map[string]struct{}{}
		overdue := 0
		now := time.Now()
		for _, ms := range milestones {
			repos[repoDataKey(ms.Profile, localRepoName(ms.Repo, ms.RepoPath))] = struct{}{}
			if ms.DueOn != nil && ms.DueOn.Before(now) && ms.State != "closed" {
				overdue++
			}
		}
		parts = append(parts,
			fmt.Sprintf("%d milestones", len(milestones)),
			fmt.Sprintf("%d repos", len(repos)),
		)
		if overdue > 0 {
			parts = append(parts, ui.FailStyle.Render(fmt.Sprintf("%d overdue", overdue)))
		}
	}
	if !m.grouped {
		parts = append(parts, ui.CycleStyle.Render("flat"))
	}
	if !m.autoRefresh {
		parts = append(parts, ui.DimStyle.Render("auto-refresh off"))
	}
	if len(m.depWarnings) > 0 {
		label := "startup warnings"
		if len(m.depWarnings) == 1 {
			label = "startup warning"
		}
		parts = append(parts, ui.PendingStyle.Render(fmt.Sprintf("%d %s", len(m.depWarnings), label)))
	}
	parts = append(parts, ui.DimStyle.Render("? help"))
	parts = append(parts, ui.DimStyle.Render(", config"))
	parts = append(parts, ui.DimStyle.Render("v"+m.version))
	if m.latestVersion != "" {
		parts = append(parts, ui.PendingStyle.Render("↑ "+m.latestVersion+" available"))
	}
	return parts
}

func (m Model) View() string {
	// Screensaver takes over the full frame
	if m.ssActive {
		return ui.RenderScreensaver(m.ssX, m.ssY, m.ssColor, m.width, m.height)
	}

	var b strings.Builder

	// Title
	b.WriteString(ui.TitleStyle.Render("grove"))
	b.WriteString("\n\n")

	// Profile bar — only when multiple profiles are configured
	if m.showProfileBar() {
		b.WriteString(ui.RenderProfileTabs(m.profileTabNames(), m.activeProfileTabIdx()))
		b.WriteString("\n")
	}

	// Tabs
	b.WriteString(ui.RenderTabs(tabNames, int(m.activeTab), m.width))

	// Indicator line: text filter + cycle filter + sort
	if m.filtering {
		fmt.Fprintf(&b, "  %s%s▏",
			ui.DimStyle.Render("filter: "), ui.HeaderStyle.Render(ui.LineText(m.filterQuery)))
	} else if m.filterQuery != "" {
		b.WriteString(ui.RenderFilter(m.filterQuery))
	}
	if m.cycleField != "" && m.cycleIdx >= 0 && m.cycleIdx < len(m.cycleValues) {
		b.WriteString(ui.RenderCycleFilter(m.cycleField, m.cycleValues[m.cycleIdx],
			m.cycleIdx+1, len(m.cycleValues)))
	}
	if ts := m.tabSort[m.activeTab]; ts.Field != "" {
		// Label the sort field per-tab
		label := ts.Field
		switch ts.Field {
		case "date":
			label = map[tab]string{
				tabDashboard:  "date",
				tabPRs:        "updated",
				tabBranches:   "date",
				tabActivity:   "date",
				tabCI:         "updated",
				tabIssues:     "updated",
				tabMilestones: "updated",
			}[m.activeTab]
		case "subject":
			label = map[tab]string{
				tabDashboard:  "name",
				tabPRs:        "title",
				tabBranches:   "branch",
				tabActivity:   "subject",
				tabCI:         "workflow",
				tabIssues:     "title",
				tabMilestones: "title",
			}[m.activeTab]
		case "repo":
			label = "repo"
		case "prcount":
			if m.activeTab == tabBranches {
				label = "has PR"
			} else {
				label = "PR count"
			}
		case "brcount":
			label = "branch count"
		case "ci":
			label = "CI status"
		case "review":
			label = "review"
		case "checks":
			label = "checks"
		case "merged":
			label = "merged"
		case "branch":
			label = "branch"
		case "state":
			label = "state"
		case "due":
			label = "due"
		}
		b.WriteString(ui.RenderSortIndicator(label, ts.Order == sortAsc))
	}
	b.WriteString("\n\n")

	width := m.width
	if width == 0 {
		width = 120
	}
	cw := width

	// Splash overlay replaces main content
	if m.showSplash {
		b.WriteString(ui.RenderSplash(config.ConfigPath(), m.cacheDir, m.logPath, m.version, width, m.splashBlink))
	} else if m.showHelp {
		b.WriteString(ui.RenderHelp(width, m.helpPage, m.version))
	} else if m.showConfigPreview {
		lines := strings.Split(ui.RenderConfigPreview(m.configPreview, width), "\n")
		start := m.configScroll
		if start > len(lines) {
			start = len(lines)
		}
		end := start + m.contentHeight()
		if end > len(lines) {
			end = len(lines)
		}
		b.WriteString(strings.Join(lines[start:end], "\n"))
	} else if m.showDiff {
		// Diff pane — render full content, slice to viewport using diffScroll.
		content := ui.RenderDiff(m.diffCommit.Repo, m.diffCommit.Hash, m.diffContent, m.diffPreColored)
		lines := strings.Split(content, "\n")
		start := m.diffScroll
		if start > len(lines) {
			start = len(lines)
		}
		end := start + m.contentHeight()
		if end > len(lines) {
			end = len(lines)
		}
		b.WriteString(strings.Join(lines[start:end], "\n"))
	} else if m.showDetail {
		// Detail pane — use extracted helpers for remote branches and CI runs.
		if repo := m.detailRepo; repo.Path != "" {
			remoteBranches := m.detailRemoteBranches()
			ciRuns := m.detailCIRuns()
			hlLine := -1
			if m.detailCursor >= 0 && m.detailCursor < len(m.detailItems) {
				hlLine = m.detailItems[m.detailCursor].Line
			}
			content := ui.RenderRepoDetail(repo, m.detailCommits, m.detailPRs, m.detailIssues, m.detailBranches, remoteBranches, ciRuns, m.detailStats, m.detailErrs, cw, hlLine)
			lines := strings.Split(content, "\n")
			start := m.detailScroll
			if start > len(lines) {
				start = len(lines)
			}
			end := start + m.contentHeight()
			if end > len(lines) {
				end = len(lines)
			}
			b.WriteString(strings.Join(lines[start:end], "\n"))
		}
	} else {
		so := m.scrollOffset[m.activeTab]
		sh := m.scrollHeight()
		hlField, hlValue := m.highlightField, m.blockHighlightValue()
		errLog, authKind := m.errLog[m.activeTab], m.authKind[m.activeTab]
		switch m.activeTab {
		case tabDashboard:
			// scrollHeight already leaves room for this block.
			b.WriteString(ui.RenderDependencyWarnings(m.depWarnings, depWarningLimit))
			prCounts := map[string]int{}
			for _, pr := range m.prs {
				prCounts[repoDataKey(pr.Profile, localRepoName(pr.Repo, pr.RepoPath))]++
			}
			branchCounts := map[string]int{}
			for _, br := range m.branches {
				branchCounts[repoDataKey(br.Profile, localRepoName(br.Repo, br.RepoPath))]++
			}
			issueCounts := map[string]int{}
			for _, iss := range m.issues {
				issueCounts[repoDataKey(iss.Profile, localRepoName(iss.Repo, iss.RepoPath))]++
			}
			// Latest CI run per repo (runs are sorted newest-first)
			ciStatus := map[string]string{}
			for _, r := range m.runs {
				key := repoDataKey(r.Profile, localRepoName(r.Repo, r.RepoPath))
				if _, seen := ciStatus[key]; !seen {
					ciStatus[key] = ui.CIStatusIcon(r.Status, r.Conclusion)
				}
			}
			b.WriteString(ui.RenderDashboard(m.groupedRepos(), m.cursor, cw, so, sh, prCounts, branchCounts, issueCounts, ciStatus, hlField, hlValue))
		case tabPRs:
			if authKind != "" && len(m.prs) == 0 {
				b.WriteString(ui.RenderAuthError(authKind, errLog))
			} else {
				b.WriteString(ui.RenderPRs(m.groupedPRs(), m.cursor, cw, so, sh, hlField, hlValue))
				if len(m.prs) == 0 && len(errLog) > 0 {
					b.WriteString(ui.RenderErrors(errLog))
				}
			}
		case tabBranches:
			if authKind != "" && len(m.branches) == 0 {
				b.WriteString(ui.RenderAuthError(authKind, errLog))
			} else {
				prBranches := m.prBranchSet()
				hasPR := func(br model.BranchInfo) bool {
					return prBranches[prBranchKey(br.Profile, br.RepoPath, br.Name)]
				}
				b.WriteString(ui.RenderBranches(m.groupedBranches(), m.cursor, cw, so, sh, hasPR, hlField, hlValue))
				if len(m.branches) == 0 && len(errLog) > 0 {
					b.WriteString(ui.RenderErrors(errLog))
				}
			}
		case tabActivity:
			b.WriteString(ui.RenderActivity(m.groupedActivity(), m.cursor, cw, so, sh, hlField, hlValue))
			if len(m.activity) == 0 && len(errLog) > 0 {
				b.WriteString(ui.RenderErrors(errLog))
			}
		case tabCI:
			if authKind != "" && len(m.runs) == 0 {
				b.WriteString(ui.RenderAuthError(authKind, errLog))
			} else {
				b.WriteString(ui.RenderCI(m.groupedRuns(), m.cursor, cw, so, sh, hlField, hlValue))
				if len(m.runs) == 0 && len(errLog) > 0 {
					b.WriteString(ui.RenderErrors(errLog))
				}
			}
		case tabIssues:
			if authKind != "" && len(m.issues) == 0 {
				b.WriteString(ui.RenderAuthError(authKind, errLog))
			} else {
				b.WriteString(ui.RenderIssues(m.groupedIssues(), m.cursor, cw, so, sh, hlField, hlValue))
				if len(m.issues) == 0 && len(errLog) > 0 {
					b.WriteString(ui.RenderErrors(errLog))
				}
			}
		case tabMilestones:
			if authKind != "" && len(m.milestones) == 0 {
				b.WriteString(ui.RenderAuthError(authKind, errLog))
			} else {
				b.WriteString(ui.RenderMilestones(m.groupedMilestones(), m.cursor, cw, so, sh, hlField, hlValue))
				if len(m.milestones) == 0 && len(errLog) > 0 {
					b.WriteString(ui.RenderErrors(errLog))
				}
			}
		}
	}

	// Bottom chrome — owl mascot + status/info.  No leading or trailing newline:
	// the content area above ends with its own "\n" per item, and a trailing "\n"
	// here would create an extra line that shifts the title off-screen.
	b.WriteString(ui.RenderBottomArea(m.statusMsg, m.loading, m.infoBarParts(), m.splashBlink, width))

	return b.String()
}
