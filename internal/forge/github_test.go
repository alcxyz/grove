package forge

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestGitHubListPRsUsesRESTAPI(t *testing.T) {
	tokenPath := filepath.Join(t.TempDir(), "github-token")
	if err := os.WriteFile(tokenPath, []byte("test-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer test-token" {
			t.Errorf("Authorization header = %q, want bearer token", got)
		}
		switch r.URL.Path {
		case "/repos/alcxyz/grove/pulls":
			if got := r.URL.Query().Get("state"); got != "open" {
				t.Errorf("state query = %q, want open", got)
			}
			writeJSON(t, w, []map[string]any{{
				"number":     26,
				"title":      "Use GitHub API",
				"user":       map[string]any{"login": "alc"},
				"head":       map[string]any{"ref": "dev", "sha": "abc123"},
				"state":      "open",
				"updated_at": "2026-05-05T12:00:00Z",
				"html_url":   "https://github.com/alcxyz/grove/pull/26",
			}})
		case "/repos/alcxyz/grove/commits/abc123/status":
			writeJSON(t, w, map[string]any{"state": "success", "total_count": 1})
		case "/repos/alcxyz/grove/actions/runs":
			if got := r.URL.Query().Get("head_sha"); got != "abc123" {
				t.Errorf("head_sha query = %q, want abc123", got)
			}
			writeJSON(t, w, map[string]any{
				"total_count": 1,
				"workflow_runs": []map[string]any{{
					"status":     "completed",
					"conclusion": "success",
				}},
			})
		case "/repos/alcxyz/grove/pulls/26/reviews":
			writeJSON(t, w, []map[string]any{{
				"state": "APPROVED",
				"user":  map[string]any{"login": "reviewer"},
			}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	provider := NewGitHubProvider(ProviderConfig{TokenFile: tokenPath})
	provider.apiURL = server.URL

	prs, err := provider.ListPRs("alcxyz/grove")
	if err != nil {
		t.Fatal(err)
	}
	if len(prs) != 1 {
		t.Fatalf("len(prs) = %d, want 1", len(prs))
	}
	pr := prs[0]
	if pr.Number != 26 || pr.Title != "Use GitHub API" || pr.Author != "alc" || pr.Branch != "dev" {
		t.Fatalf("unexpected PR: %+v", pr)
	}
	if pr.Checks != "pass" {
		t.Fatalf("Checks = %q, want pass", pr.Checks)
	}
	if pr.ReviewDecision != "APPROVED" {
		t.Fatalf("ReviewDecision = %q, want APPROVED", pr.ReviewDecision)
	}
	if want := time.Date(2026, 5, 5, 12, 0, 0, 0, time.UTC); !pr.UpdatedAt.Equal(want) {
		t.Fatalf("UpdatedAt = %s, want %s", pr.UpdatedAt, want)
	}
}

func TestGitHubListIssuesFiltersPullRequests(t *testing.T) {
	t.Setenv("GH_TOKEN", "env-token")
	t.Setenv("GITHUB_TOKEN", "")

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer env-token" {
			t.Errorf("Authorization header = %q, want env token", got)
		}
		if r.URL.Path != "/repos/alcxyz/grove/issues" {
			http.NotFound(w, r)
			return
		}
		writeJSON(t, w, []map[string]any{
			{
				"number":     8,
				"title":      "Add Azure DevOps provider",
				"user":       map[string]any{"login": "alc"},
				"state":      "open",
				"labels":     []map[string]any{{"name": "enhancement"}},
				"assignees":  []map[string]any{{"login": "alc"}},
				"milestone":  map[string]any{"title": "v1"},
				"created_at": "2026-05-01T12:00:00Z",
				"updated_at": "2026-05-05T12:00:00Z",
				"html_url":   "https://github.com/alcxyz/grove/issues/8",
			},
			{
				"number":       9,
				"title":        "PR-shaped issue",
				"user":         map[string]any{"login": "alc"},
				"pull_request": map[string]any{"url": "https://api.github.com/repos/alcxyz/grove/pulls/9"},
			},
		})
	}))
	defer server.Close()

	provider := NewGitHubProvider(ProviderConfig{})
	provider.apiURL = server.URL

	issues, err := provider.ListIssues("alcxyz/grove")
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 1 {
		t.Fatalf("len(issues) = %d, want 1", len(issues))
	}
	issue := issues[0]
	if issue.Number != 8 || issue.Title != "Add Azure DevOps provider" || issue.Author != "alc" {
		t.Fatalf("unexpected issue: %+v", issue)
	}
	if !reflect.DeepEqual(issue.Labels, []string{"enhancement"}) {
		t.Fatalf("Labels = %#v, want enhancement", issue.Labels)
	}
	if !reflect.DeepEqual(issue.Assignees, []string{"alc"}) {
		t.Fatalf("Assignees = %#v, want alc", issue.Assignees)
	}
	if issue.Milestone != "v1" {
		t.Fatalf("Milestone = %q, want v1", issue.Milestone)
	}
}

func TestGitHubListMilestonesUsesRESTAPI(t *testing.T) {
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "")

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/alcxyz/grove/milestones" {
			http.NotFound(w, r)
			return
		}
		if got := r.URL.Query().Get("state"); got != "open" {
			t.Errorf("state query = %q, want open", got)
		}
		if got := r.URL.Query().Get("per_page"); got != "100" {
			t.Errorf("per_page query = %q, want 100", got)
		}
		if got := r.URL.Query().Get("page"); got != "1" {
			t.Errorf("page query = %q, want 1", got)
		}
		writeJSON(t, w, []map[string]any{{
			"number":        4,
			"title":         "v1.0",
			"description":   "Release train",
			"state":         "open",
			"open_issues":   2,
			"closed_issues": 3,
			"due_on":        "2026-06-30T00:00:00Z",
			"created_at":    "2026-06-01T12:00:00Z",
			"updated_at":    "2026-06-05T12:00:00Z",
			"closed_at":     nil,
			"html_url":      "https://github.com/alcxyz/grove/milestone/4",
		}})
	}))
	defer server.Close()

	provider := NewGitHubProvider(ProviderConfig{})
	provider.apiURL = server.URL

	milestones, err := provider.ListMilestones("alcxyz/grove")
	if err != nil {
		t.Fatal(err)
	}
	if len(milestones) != 1 {
		t.Fatalf("len(milestones) = %d, want 1", len(milestones))
	}
	ms := milestones[0]
	if ms.Repo != "alcxyz/grove" || ms.Number != 4 || ms.Title != "v1.0" || ms.State != "open" {
		t.Fatalf("unexpected milestone: %+v", ms)
	}
	if ms.OpenIssues != 2 || ms.ClosedIssues != 3 {
		t.Fatalf("issue counts = (%d, %d), want (2, 3)", ms.OpenIssues, ms.ClosedIssues)
	}
	if ms.DueOn == nil || !ms.DueOn.Equal(time.Date(2026, 6, 30, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("DueOn = %v, want 2026-06-30", ms.DueOn)
	}
	if ms.URL != "https://github.com/alcxyz/grove/milestone/4" {
		t.Fatalf("URL = %q", ms.URL)
	}
}

func TestGitHubListWorkflowRunsUsesWorkflowPathFallback(t *testing.T) {
	t.Setenv("GH_TOKEN", "env-token")
	t.Setenv("GITHUB_TOKEN", "")

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/alcxyz/grove/actions/workflows":
			writeJSON(t, w, map[string]any{
				"workflows": []map[string]any{{
					"id":   42,
					"path": ".github/workflows/ci.yml",
				}},
			})
		case "/repos/alcxyz/grove/actions/runs":
			writeJSON(t, w, map[string]any{
				"workflow_runs": []map[string]any{{
					"id":            123,
					"run_number":    5,
					"status":        "completed",
					"conclusion":    "success",
					"name":          "CI",
					"workflow_id":   42,
					"head_branch":   "dev",
					"event":         "push",
					"created_at":    "2026-05-05T12:00:00Z",
					"updated_at":    "2026-05-05T12:05:00Z",
					"html_url":      "https://github.com/alcxyz/grove/actions/runs/123",
					"display_title": "dev",
				}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	provider := NewGitHubProvider(ProviderConfig{})
	provider.apiURL = server.URL

	runs, err := provider.ListWorkflowRuns("alcxyz/grove")
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 {
		t.Fatalf("len(runs) = %d, want 1", len(runs))
	}
	run := runs[0]
	if run.WorkflowFile != ".github/workflows/ci.yml" || run.Branch != "dev" || run.Conclusion != "success" {
		t.Fatalf("unexpected workflow run: %+v", run)
	}
}

func TestGitHubCloneURLUsesConfiguredSSHHost(t *testing.T) {
	provider := NewGitHubProvider(ProviderConfig{
		CloneProto: "ssh",
		SSHHost:    "ssh.github.example",
	})

	got := provider.cloneURL("alcxyz", "grove")
	want := "git@ssh.github.example:alcxyz/grove.git"
	if got != want {
		t.Fatalf("cloneURL() = %q, want %q", got, want)
	}
}

func TestGitHubGHAuthModeUsesGHAPI(t *testing.T) {
	dir := t.TempDir()
	ghPath := filepath.Join(dir, "gh")
	script := `#!/bin/sh
if [ "$1" != "api" ]; then
  echo "unexpected command: $*" >&2
  exit 1
fi
case "$2" in
  /repos/alcxyz/grove/issues*)
    printf '[{"number":8,"title":"API via gh","user":{"login":"alc"},"state":"open","created_at":"2026-05-01T12:00:00Z","updated_at":"2026-05-05T12:00:00Z","html_url":"https://github.com/alcxyz/grove/issues/8"}]'
    ;;
  *)
    echo "unexpected path: $2" >&2
    exit 1
    ;;
esac
`
	if err := os.WriteFile(ghPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "")

	provider := NewGitHubProvider(ProviderConfig{AuthMode: "gh"})
	useGHHost(t, "github.com")
	issues, err := provider.ListIssues("alcxyz/grove")
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 1 || issues[0].Title != "API via gh" {
		t.Fatalf("unexpected issues: %+v", issues)
	}
}

func TestGitHubGHAuthModeWrapsAuthFailures(t *testing.T) {
	dir := t.TempDir()
	ghPath := filepath.Join(dir, "gh")
	script := `#!/bin/sh
echo "gh: To get started with GitHub CLI, run: gh auth login" >&2
exit 1
`
	if err := os.WriteFile(ghPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	useGHHost(t, "")
	provider := NewGitHubProvider(ProviderConfig{AuthMode: "gh"})
	_, err := provider.ListIssues("alcxyz/grove")
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), ErrNotAuthenticated.Error()) {
		t.Fatalf("expected auth error, got %v", err)
	}
}

func TestGitHubGHAuthModeClonesWithGHRepoClone(t *testing.T) {
	dir := t.TempDir()
	ghPath := filepath.Join(dir, "gh")
	recordPath := filepath.Join(dir, "args")
	script := `#!/bin/sh
printf '%s\n' "$*" > "` + recordPath + `"
exit 0
`
	if err := os.WriteFile(ghPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	provider := NewGitHubProvider(ProviderConfig{AuthMode: "gh"})
	useGHHost(t, "github.com")
	if err := provider.CloneRepo("alcxyz", "grove", filepath.Join(dir, "grove")); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(recordPath)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.TrimSpace(string(data))
	if !strings.HasPrefix(got, "repo clone github.com/alcxyz/grove ") || !strings.HasSuffix(got, " -- --quiet") {
		t.Fatalf("unexpected gh args: %q", got)
	}
}

func TestGitHubCheckSummaryIgnoresEmptyCombinedStatus(t *testing.T) {
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/alcxyz/grove/commits/abc123/status":
			// GitHub reports "pending" when a commit has no statuses at all.
			writeJSON(t, w, map[string]any{"state": "pending", "total_count": 0, "statuses": []any{}})
		case "/repos/alcxyz/grove/actions/runs":
			writeJSON(t, w, map[string]any{
				"total_count":   1,
				"workflow_runs": []map[string]any{{"status": "completed", "conclusion": "success"}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	provider := NewGitHubProvider(ProviderConfig{})
	provider.apiURL = server.URL
	if got := provider.checkSummary("alcxyz/grove", "abc123"); got != "pass" {
		t.Fatalf("checkSummary = %q, want pass", got)
	}
}

func TestGitHubCheckSummaryWithUnreadableSource(t *testing.T) {
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "")
	runs := func(status, conclusion string) map[string]any {
		return map[string]any{
			"total_count":   1,
			"workflow_runs": []map[string]any{{"status": status, "conclusion": conclusion}},
		}
	}
	// More runs exist than the answer lists.
	partial := func(status, conclusion string) map[string]any {
		body := runs(status, conclusion)
		body["total_count"] = 101
		return body
	}
	status := func(state string) map[string]any { return map[string]any{"state": state, "total_count": 1} }
	for _, tc := range []struct {
		name         string
		status, runs map[string]any // nil answers with an error
		want         string
	}{
		{"both readable", status("success"), runs("completed", "success"), "pass"},
		{"statuses missing", nil, runs("completed", "success"), "unknown"},
		{"runs missing", status("success"), nil, "unknown"},
		{"runs missing while pending", status("pending"), nil, "unknown"},
		{"both missing", nil, nil, "unknown"},
		{"failure with statuses missing", nil, runs("completed", "failure"), "fail"},
		{"failure with runs missing", status("failure"), nil, "fail"},
		{"some runs not listed", status("success"), partial("completed", "success"), "unknown"},
		{"failure with some runs not listed", status("success"), partial("completed", "failure"), "fail"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body := tc.runs
				if strings.HasSuffix(r.URL.Path, "/status") {
					body = tc.status
				}
				if body == nil {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				writeJSON(t, w, body)
			}))
			defer server.Close()
			provider := NewGitHubProvider(ProviderConfig{})
			provider.apiURL = server.URL
			if got := provider.checkSummary("alcxyz/grove", "abc123"); got != tc.want {
				t.Errorf("checkSummary = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestGitHubRateLimitIsNotAuthFailure(t *testing.T) {
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.Header().Set("X-RateLimit-Reset", "1800000000")
		w.WriteHeader(http.StatusForbidden)
		writeJSON(t, w, map[string]any{"message": "API rate limit exceeded"})
	}))
	defer server.Close()

	provider := NewGitHubProvider(ProviderConfig{})
	provider.apiURL = server.URL
	_, err := provider.ListIssues("alcxyz/grove")
	if !errors.Is(err, ErrRateLimited) {
		t.Fatalf("err = %v, want ErrRateLimited", err)
	}
	if errors.Is(err, ErrNotAuthenticated) {
		t.Fatalf("rate limit reported as auth failure: %v", err)
	}
}

func TestGitHubListReposIncludesPrivateReposForAuthenticatedUser(t *testing.T) {
	t.Setenv("GH_TOKEN", "token")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/orgs/alice/repos":
			http.NotFound(w, r)
		case "/user":
			writeJSON(t, w, map[string]any{"login": "Alice"})
		case "/user/repos":
			if got := r.URL.Query().Get("affiliation"); got != "owner" {
				t.Errorf("affiliation = %q, want owner", got)
			}
			writeJSON(t, w, []map[string]any{{"name": "public"}, {"name": "private"}})
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	provider := NewGitHubProvider(ProviderConfig{})
	provider.apiURL = server.URL
	names, err := provider.ListRepos("alice", nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"private", "public"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("names = %v, want %v", names, want)
	}
}

func TestGitHubListReposSurfacesUserLookupFailures(t *testing.T) {
	t.Setenv("GH_TOKEN", "token")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/orgs/alice/repos":
			http.NotFound(w, r)
		case "/user":
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			t.Errorf("unexpected fallback request %s", r.URL.Path)
			writeJSON(t, w, []map[string]any{{"name": "public"}})
		}
	}))
	defer server.Close()

	provider := NewGitHubProvider(ProviderConfig{})
	provider.apiURL = server.URL
	if _, err := provider.ListRepos("alice", nil); err == nil {
		t.Fatal("expected error when the signed-in user cannot be identified")
	}
}

func TestGitHubListReposWithoutTokenListsPublicUserRepos(t *testing.T) {
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/orgs/alice/repos":
			http.NotFound(w, r)
		case "/user":
			w.WriteHeader(http.StatusUnauthorized)
		case "/users/alice/repos":
			writeJSON(t, w, []map[string]any{{"name": "public"}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	provider := NewGitHubProvider(ProviderConfig{})
	provider.apiURL = server.URL
	names, err := provider.ListRepos("alice", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 1 || names[0] != "public" {
		t.Fatalf("names = %v, want [public]", names)
	}
}

func TestGitHubListReposDoesNotMaskOrgErrors(t *testing.T) {
	t.Setenv("GH_TOKEN", "token")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/orgs/acme/repos" {
			t.Errorf("unexpected fallback request %s", r.URL.Path)
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()

	provider := NewGitHubProvider(ProviderConfig{})
	provider.apiURL = server.URL
	if _, err := provider.ListRepos("acme", nil); !errors.Is(err, ErrNotAuthenticated) {
		t.Fatalf("err = %v, want ErrNotAuthenticated", err)
	}
}

func TestGitHubListPRsUsesGraphQLReviewDecision(t *testing.T) {
	t.Setenv("GH_TOKEN", "env-token")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/alcxyz/grove/pulls":
			writeJSON(t, w, []map[string]any{{"number": 1}, {"number": 2}, {"number": 3}, {"number": 4}})
		case "/graphql":
			if r.Method != http.MethodPost {
				t.Errorf("graphql method = %s, want POST", r.Method)
			}
			var req struct {
				Variables map[string]string `json:"variables"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatal(err)
			}
			if req.Variables["owner"] != "alcxyz" || req.Variables["name"] != "grove" {
				t.Errorf("variables = %v", req.Variables)
			}
			page := map[string]any{
				"pageInfo": map[string]any{"hasNextPage": true, "endCursor": "c1"},
				"nodes": []map[string]any{
					// One approval of two required.
					{"number": 1, "reviewDecision": "REVIEW_REQUIRED", "latestOpinionatedReviews": map[string]any{
						"nodes": []map[string]any{{"state": "APPROVED"}},
					}},
					// No required reviews: fall back to the reviews themselves.
					{"number": 2, "reviewDecision": nil, "latestOpinionatedReviews": map[string]any{
						"nodes": []map[string]any{{"state": "APPROVED"}, {"state": "CHANGES_REQUESTED"}},
					}},
					// More reviewers than one page: read them over REST.
					{"number": 4, "reviewDecision": nil, "latestOpinionatedReviews": map[string]any{
						"pageInfo": map[string]any{"hasNextPage": true},
						"nodes":    []map[string]any{{"state": "APPROVED"}},
					}},
				},
			}
			if req.Variables["after"] == "c1" {
				page = map[string]any{
					"pageInfo": map[string]any{"hasNextPage": false, "endCursor": "c2"},
					"nodes": []map[string]any{
						{"number": 3, "reviewDecision": "APPROVED", "latestOpinionatedReviews": map[string]any{"nodes": []any{}}},
					},
				}
			}
			writeJSON(t, w, map[string]any{"data": map[string]any{"repository": map[string]any{"pullRequests": page}}})
		case "/repos/alcxyz/grove/pulls/1/reviews", "/repos/alcxyz/grove/pulls/2/reviews", "/repos/alcxyz/grove/pulls/3/reviews":
			t.Errorf("unexpected REST review lookup %s", r.URL.Path)
			writeJSON(t, w, []any{})
		case "/repos/alcxyz/grove/pulls/4/reviews":
			writeJSON(t, w, []map[string]any{
				{"state": "APPROVED", "user": map[string]any{"login": "bob"}},
				{"state": "CHANGES_REQUESTED", "user": map[string]any{"login": "carol"}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	provider := NewGitHubProvider(ProviderConfig{})
	provider.apiURL = server.URL
	prs, err := provider.ListPRs("alcxyz/grove")
	if err != nil {
		t.Fatal(err)
	}
	got := map[int]string{}
	for _, pr := range prs {
		got[pr.Number] = pr.ReviewDecision
	}
	want := map[int]string{1: "REVIEW_REQUIRED", 2: "CHANGES_REQUESTED", 3: "APPROVED", 4: "CHANGES_REQUESTED"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("review decisions = %v, want %v", got, want)
	}
}

func TestGitHubGHAuthModeQueriesReviewDecisionsWithGHGraphQL(t *testing.T) {
	dir := t.TempDir()
	ghPath := filepath.Join(dir, "gh")
	recordPath := filepath.Join(dir, "args")
	script := `#!/bin/sh
printf '%s\n' "$@" > "` + recordPath + `"
printf '{"data":{"repository":{"pullRequests":{"pageInfo":{"hasNextPage":false},"nodes":[{"number":7,"reviewDecision":"REVIEW_REQUIRED","latestOpinionatedReviews":{"nodes":[]}}]}}}}'
`
	if err := os.WriteFile(ghPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	provider := NewGitHubProvider(ProviderConfig{AuthMode: "gh"})
	useGHHost(t, "github.com")
	decisions, err := provider.reviewDecisions("alcxyz/grove")
	if err != nil {
		t.Fatal(err)
	}
	if decisions[7] != "REVIEW_REQUIRED" {
		t.Fatalf("decisions = %v, want PR 7 REVIEW_REQUIRED", decisions)
	}
	data, err := os.ReadFile(recordPath)
	if err != nil {
		t.Fatal(err)
	}
	args := string(data)
	for _, want := range []string{"api\ngraphql\n", "-f\nname=grove\n", "-f\nowner=alcxyz\n"} {
		if !strings.Contains(args, want) {
			t.Fatalf("gh args missing %q:\n%s", want, args)
		}
	}
}

func TestGitHubReviewDecisionKeepsDecisionAcrossCommentReviews(t *testing.T) {
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "")
	reviews := map[string][]map[string]any{
		// Alice's comment does not withdraw her change request.
		"/repos/alcxyz/grove/pulls/1/reviews": {
			{"state": "CHANGES_REQUESTED", "user": map[string]any{"login": "alice"}},
			{"state": "APPROVED", "user": map[string]any{"login": "bob"}},
			{"state": "COMMENTED", "user": map[string]any{"login": "alice"}},
		},
		// A dismissed change request no longer blocks Bob's approval. GitHub
		// marks the dismissed review itself as DISMISSED.
		"/repos/alcxyz/grove/pulls/2/reviews": {
			{"state": "DISMISSED", "user": map[string]any{"login": "alice"}},
			{"state": "APPROVED", "user": map[string]any{"login": "bob"}},
		},
		"/repos/alcxyz/grove/pulls/3/reviews": {
			{"state": "COMMENTED", "user": map[string]any{"login": "alice"}},
		},
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if list, ok := reviews[r.URL.Path]; ok {
			writeJSON(t, w, list)
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()

	provider := NewGitHubProvider(ProviderConfig{})
	provider.apiURL = server.URL
	for number, want := range map[int]string{1: "CHANGES_REQUESTED", 2: "APPROVED", 3: ""} {
		if got := provider.reviewDecision("alcxyz/grove", number); got != want {
			t.Errorf("PR %d review decision = %q, want %q", number, got, want)
		}
	}
}

func writeJSON(t *testing.T, w http.ResponseWriter, value any) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(value); err != nil {
		t.Fatal(err)
	}
}

// Requests, clones and links must go to one host. The gh CLI can use an enterprise
// server, and a link to github.com would send it the names of private repos.
func TestGitHubGHAuthModeUsesOneHost(t *testing.T) {
	for _, tt := range []struct{ api, host string }{
		{"https://api.github.com/user", "github.com"},
		{"https://ghe.example.test/api/v3/user", "ghe.example.test"},
		{"https://api.octo.ghe.com/user", "octo.ghe.com"},
	} {
		t.Run(tt.host, func(t *testing.T) {
			dir := t.TempDir()
			record := filepath.Join(dir, "args")
			script := `#!/bin/sh
printf '%s\n' "$*" >> "` + record + `"
case "$*" in
  "api /") printf '{"current_user_url":"` + tt.api + `"}' ;;
  *) printf '[]' ;;
esac
`
			if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

			useGHHost(t, "")
			provider := NewGitHubProvider(ProviderConfig{AuthMode: "gh"})
			web := "https://" + tt.host + "/org/app"
			for got, want := range map[string]string{
				provider.RepoURL("org", "app"):             web,
				provider.CommitURL("org", "app", "abc"):    web + "/commit/abc",
				provider.BranchURL("org", "app", "secret"): web + "/tree/secret",
			} {
				if got != want {
					t.Errorf("link = %q, want %q", got, want)
				}
			}
			if _, err := provider.ListMilestones("org/app"); err != nil {
				t.Fatal(err)
			}
			if _, err := provider.graphQL("{}", nil); err == nil {
				t.Error("graphQL accepted an answer that is no object")
			}
			// Grove clone uses a new provider for every repo.
			if err := NewGitHubProvider(ProviderConfig{AuthMode: "gh"}).CloneRepo("org", "app", filepath.Join(dir, "app")); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(record)
			if err != nil {
				t.Fatal(err)
			}
			calls := strings.Split(strings.TrimSpace(string(data)), "\n")
			if len(calls) != 4 || calls[0] != "api /" {
				t.Fatalf("gh calls = %q, want one for the host and three others", calls)
			}
			for _, call := range calls[1:] {
				if !strings.Contains(call, "--hostname "+tt.host) && !strings.HasPrefix(call, "repo clone "+tt.host+"/org/app ") {
					t.Errorf("gh %s does not name the host %s", call, tt.host)
				}
			}
		})
	}
}

// A refresh makes many requests at once. They must not each wait for the same
// failure, and none may go to a host that is not known.
func TestGitHubGHAuthModeSharesFailedHostLookup(t *testing.T) {
	dir := t.TempDir()
	record := filepath.Join(dir, "args")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> '" + record + "'\nexit 1\n"
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	useGHHost(t, "")
	calls := func() string {
		data, err := os.ReadFile(record)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}

	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			provider := NewGitHubProvider(ProviderConfig{AuthMode: "gh"})
			if _, err := provider.ListIssues("org/app"); err == nil {
				t.Error("ListIssues succeeded, want the error of the lookup")
			}
			if got := provider.BranchURL("org", "app", "secret"); got != "" {
				t.Errorf("link = %q, want none", got)
			}
		}()
	}
	wg.Wait()
	if got := calls(); got != "api /\n" {
		t.Errorf("gh calls = %q, want one lookup", got)
	}

	ghHost.at = time.Now().Add(-ghHostRetry)
	if err := CheckGitHubCLI(); err == nil {
		t.Error("CheckGitHubCLI succeeded, want an error")
	}
	if got := calls(); got != "api /\napi /\n" {
		t.Errorf("gh calls = %q, want another lookup after a while", got)
	}
}

// useGHHost sets the host of the gh CLI for the test. With "" it is looked up.
func useGHHost(t *testing.T, host string) {
	t.Helper()
	saved := ghHost
	ghHost = &ghHostLookup{host: host}
	t.Cleanup(func() { ghHost = saved })
}

func TestGitHubCLIErrorReportsRejectedLogin(t *testing.T) {
	err := githubCLIError("/", []byte("gh: Bad credentials (HTTP 401)\n"))
	if !errors.Is(err, ErrNotAuthenticated) {
		t.Errorf("error = %v, want ErrNotAuthenticated", err)
	}
}

func TestCheckGitHubCLINeedsLoginOnItsHost(t *testing.T) {
	for exit, want := range map[string]error{"0": nil, "1": ErrNotAuthenticated} {
		dir := t.TempDir()
		record := filepath.Join(dir, "args")
		// The host answers its API root without a login.
		script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> '" + record + "'\n" +
			"[ \"$1\" = api ] || exit " + exit + "\n" +
			"echo '{\"current_user_url\":\"https://ghe.example/api/v3/user\"}'\n"
		if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
		useGHHost(t, "")
		if err := CheckGitHubCLI(); !errors.Is(err, want) {
			t.Errorf("exit %s: error = %v, want %v", exit, err, want)
		}
		calls, err := os.ReadFile(record)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := string(calls), "api /\nauth status --hostname ghe.example\n"; got != want {
			t.Errorf("exit %s: gh calls = %q, want %q", exit, got, want)
		}
	}
}
