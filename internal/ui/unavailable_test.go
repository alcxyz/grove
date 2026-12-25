package ui

import (
	"errors"
	"strings"
	"testing"

	"github.com/alcxyz/grove/internal/model"
	"github.com/charmbracelet/x/ansi"
)

func TestDetailShowsUnavailableParts(t *testing.T) {
	repo := model.Repo{Name: "repo", Path: "/tmp/repo", StatusErr: "fatal: index file corrupt"}
	failed := errors.New("rate\nlimited")
	errs := model.DetailErrors{Commits: failed, PRs: failed, Issues: failed, Branches: failed, CommitCount: failed}
	render := func(errs model.DetailErrors) string {
		return ansi.Strip(RenderRepoDetail(repo, nil, nil, nil, nil, nil, nil, model.RepoStats{Contributors: 2}, errs, 100, -1))
	}

	out := render(errs)
	for _, want := range []string{
		"Status:  unavailable: fatal: index file corrupt", "Sync:    unknown",
		"Commits: unavailable   Contributors: 2",
		"Local branches (?)", "Open PRs (?)", "Open issues (?)", "Recent commits (?)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("detail is missing %q:\n%s", want, out)
		}
	}
	if got := strings.Count(out, "  unavailable: rate limited\n"); got != 4 {
		t.Errorf("unavailable sections = %d, want 4:\n%s", got, out)
	}
	// Selection relies on the line count being the same as for empty sections.
	if a, b := strings.Count(out, "\n"), strings.Count(render(model.DetailErrors{}), "\n"); a != b {
		t.Errorf("detail has %d lines with errors, %d without", a, b)
	}
}

func TestDashboardRowShowsUnreadableStatus(t *testing.T) {
	row := ansi.Strip(renderRepoRow(model.Repo{Name: "repo", StatusErr: "boom"}, false, 0, 0, 0, "", "", "", 20, 10, 10, 10))
	if strings.Contains(row, "clean") || !strings.Contains(row, "error") {
		t.Errorf("row = %q, want an error status", row)
	}
	if got := ansi.Strip(formatChecks("unknown")); got != "? unknown" {
		t.Errorf("formatChecks(unknown) = %q", got)
	}
}
