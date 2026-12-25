package forge

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/alcxyz/grove/internal/model"
)

var githubAPISem = make(chan struct{}, 5)

// errGitHubNotFound marks a 404 response so callers can fall back between
// endpoints without masking auth or rate-limit failures.
var errGitHubNotFound = errors.New("not found")

type GitHubProvider struct {
	apiURL     string
	tokenFile  string
	authMode   string
	cloneProto string
	sshHost    string

	tokenOnce sync.Once
	token     string
	tokenErr  error
}

func NewGitHubProvider(cfg ProviderConfig) *GitHubProvider {
	proto := cfg.CloneProto
	if proto == "" {
		proto = "https"
	}
	authMode := strings.ToLower(cfg.AuthMode)
	if authMode == "" {
		authMode = "token"
	}
	return &GitHubProvider{
		apiURL:     "https://api.github.com",
		tokenFile:  cfg.TokenFile,
		authMode:   authMode,
		cloneProto: proto,
		sshHost:    cfg.SSHHost,
	}
}

// ghHostLookup finds the default host of the gh CLI, which can be an enterprise
// server. Requests, clones and links must all use it: another host would get the
// names of private repos. All providers share one lookup, so the host stays the same
// for as long as grove runs, even if the logins of gh change.
type ghHostLookup struct {
	mu   sync.Mutex
	host string
	err  error
	at   time.Time // of err
}

var ghHost = &ghHostLookup{}

// ghHostRetry is how long a failed lookup is reused, so that the many requests of
// one refresh do not each repeat it.
const ghHostRetry = 30 * time.Second

func (l *ghHostLookup) get() (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.host != "" {
		return l.host, nil
	}
	if l.err != nil && time.Since(l.at) < ghHostRetry {
		return "", l.err
	}
	l.host, l.err = lookupGHHost()
	l.at = time.Now()
	return l.host, l.err
}

func lookupGHHost() (string, error) {
	githubAPISem <- struct{}{}
	// The API root names no repo and links to the host that answers.
	out, stderr, err := runCLI("gh", "api", "/")
	<-githubAPISem
	if err != nil {
		return "", githubCLIFailure("/", stderr, err)
	}
	var root struct {
		CurrentUserURL string `json:"current_user_url"`
	}
	if err := json.Unmarshal(out, &root); err != nil {
		return "", fmt.Errorf("parse gh api /: %w", err)
	}
	u, err := url.Parse(root.CurrentUserURL)
	if err != nil || u.Host == "" {
		return "", errors.New("gh api / does not name its host")
	}
	// An enterprise server has its API under /api/v3, the others under api.HOST.
	if strings.HasPrefix(u.Path, "/api/v3/") {
		return u.Host, nil
	}
	return strings.TrimPrefix(u.Host, "api."), nil
}

// CheckGitHubCLI reports why the gh CLI cannot be used on its default host. The
// error is ErrNotAuthenticated if it has no valid login there.
func CheckGitHubCLI() error {
	host, err := ghHost.get()
	if err != nil {
		return err
	}
	// Finding the host proves no login: a host may answer its API root to anyone.
	_, _, err = runCLI("gh", "auth", "status", "--hostname", host)
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return fmt.Errorf("%w: gh has no valid login for %s", ErrNotAuthenticated, host)
	}
	return err
}

// host returns the GitHub host that requests go to.
func (g *GitHubProvider) host() (string, error) {
	if g.authMode != "gh" {
		return "github.com", nil
	}
	return ghHost.get()
}

// webURL returns the address of path on the host that requests go to, or "" if
// that host is not known.
func (g *GitHubProvider) webURL(path string) string {
	host, err := g.host()
	if err != nil {
		return ""
	}
	return "https://" + host + path
}

func (g *GitHubProvider) loadToken() (string, error) {
	g.tokenOnce.Do(func() {
		if g.tokenFile != "" {
			data, err := os.ReadFile(g.tokenFile)
			if err != nil {
				g.tokenErr = err
				return
			}
			g.token = strings.TrimSpace(string(data))
			return
		}
		if token := strings.TrimSpace(os.Getenv("GH_TOKEN")); token != "" {
			g.token = token
			return
		}
		g.token = strings.TrimSpace(os.Getenv("GITHUB_TOKEN"))
	})
	return g.token, g.tokenErr
}

func (g *GitHubProvider) apiGet(path string) ([]byte, error) {
	if g.authMode == "gh" {
		return g.ghAPIGet(path)
	}
	req, err := http.NewRequest(http.MethodGet, g.apiURL+path, nil)
	if err != nil {
		return nil, err
	}
	return g.apiDo(req)
}

func (g *GitHubProvider) apiDo(req *http.Request) ([]byte, error) {
	if token, err := g.loadToken(); err != nil {
		return nil, fmt.Errorf("%w: github token_file %s: %v", ErrNotAuthenticated, g.tokenFile, err)
	} else if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "grove")

	githubAPISem <- struct{}{}
	defer func() { <-githubAPISem }()
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if githubRateLimited(resp, body) {
		return nil, fmt.Errorf("%w: github API returned %d%s%s", ErrRateLimited, resp.StatusCode, githubAPIMessage(body), githubRateLimitReset(resp))
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, fmt.Errorf("%w: github API returned %d%s", ErrNotAuthenticated, resp.StatusCode, githubAPIMessage(body))
	}
	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("%w: github API %s: %d%s", errGitHubNotFound, req.URL.Path, resp.StatusCode, githubAPIMessage(body))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("github API %s: %d%s", req.URL.Path, resp.StatusCode, githubAPIMessage(body))
	}
	return body, nil
}

func (g *GitHubProvider) ghAPIGet(path string) ([]byte, error) {
	host, err := g.host()
	if err != nil {
		return nil, err
	}
	githubAPISem <- struct{}{}
	defer func() { <-githubAPISem }()
	out, stderr, err := runCLI("gh", "api", path, "--hostname", host)
	if err != nil {
		return nil, githubCLIFailure(path, stderr, err)
	}
	return out, nil
}

// githubCLIFailure describes a failed gh api call: by gh's own message if it ran.
func githubCLIFailure(path string, stderr []byte, err error) error {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return githubCLIError(path, stderr)
	}
	return err
}

// githubRateLimited reports whether a response was rejected by GitHub's
// primary or secondary rate limits rather than for lack of access.
func githubRateLimited(resp *http.Response, body []byte) bool {
	if resp.StatusCode == http.StatusTooManyRequests {
		return true
	}
	if resp.StatusCode != http.StatusForbidden {
		return false
	}
	if resp.Header.Get("X-RateLimit-Remaining") == "0" {
		return true
	}
	return strings.Contains(strings.ToLower(githubAPIMessage(body)), "rate limit")
}

func githubRateLimitReset(resp *http.Response) string {
	reset, err := strconv.ParseInt(resp.Header.Get("X-RateLimit-Reset"), 10, 64)
	if err != nil || reset <= 0 {
		return ""
	}
	return " (resets " + time.Unix(reset, 0).Format("15:04") + ")"
}

func githubCLIError(path string, stderr []byte) error {
	msg := strings.TrimSpace(string(stderr))
	if msg == "" {
		msg = "gh api failed"
	}
	lower := strings.ToLower(msg)
	if strings.Contains(lower, "rate limit") {
		return fmt.Errorf("%w: gh api %s: %s", ErrRateLimited, path, msg)
	}
	if strings.Contains(lower, "http 404") {
		return fmt.Errorf("%w: gh api %s: %s", errGitHubNotFound, path, msg)
	}
	if strings.Contains(lower, "http 401") ||
		strings.Contains(lower, "not logged") ||
		strings.Contains(lower, "auth login") ||
		strings.Contains(lower, "authentication") ||
		strings.Contains(lower, "requires auth") ||
		strings.Contains(lower, "saml") {
		return fmt.Errorf("%w: gh api %s: %s", ErrNotAuthenticated, path, msg)
	}
	return fmt.Errorf("gh api %s: %s", path, msg)
}

func githubAPIMessage(body []byte) string {
	var msg struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(body, &msg); err != nil || msg.Message == "" {
		return ""
	}
	return ": " + msg.Message
}

func (g *GitHubProvider) apiGetPaginated(path string, perPage int) ([]json.RawMessage, error) {
	var all []json.RawMessage
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	for page := 1; ; page++ {
		data, err := g.apiGet(fmt.Sprintf("%s%sper_page=%d&page=%d", path, sep, perPage, page))
		if err != nil {
			return nil, err
		}
		var batch []json.RawMessage
		if err := json.Unmarshal(data, &batch); err != nil {
			return nil, fmt.Errorf("parse page %d: %w", page, err)
		}
		all = append(all, batch...)
		if len(batch) < perPage {
			break
		}
	}
	return all, nil
}

func (g *GitHubProvider) ListPRs(repoFullName string) ([]model.PR, error) {
	items, err := g.apiGetPaginated(fmt.Sprintf("/repos/%s/pulls?state=open", repoFullName), 50)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return []model.PR{}, nil
	}

	// The GraphQL decision honours required reviews; without it (GraphQL
	// needs credentials) fall back to deriving one from each PR's reviews.
	decisions, err := g.reviewDecisions(repoFullName)
	if err != nil {
		decisions = nil
	}

	prs := make([]model.PR, 0, len(items))
	for _, item := range items {
		var raw struct {
			Number int                    `json:"number"`
			Title  string                 `json:"title"`
			User   struct{ Login string } `json:"user"`
			Head   struct {
				Ref string `json:"ref"`
				SHA string `json:"sha"`
			} `json:"head"`
			State     string    `json:"state"`
			UpdatedAt time.Time `json:"updated_at"`
			HTMLURL   string    `json:"html_url"`
		}
		if err := json.Unmarshal(item, &raw); err != nil {
			return nil, fmt.Errorf("parse PRs for %s: %w", repoFullName, err)
		}
		review, ok := decisions[raw.Number]
		if !ok {
			review = g.reviewDecision(repoFullName, raw.Number)
		}
		prs = append(prs, model.PR{
			Repo:           repoFullName,
			Number:         raw.Number,
			Title:          raw.Title,
			Author:         raw.User.Login,
			Branch:         raw.Head.Ref,
			State:          raw.State,
			Checks:         g.checkSummary(repoFullName, raw.Head.SHA),
			ReviewDecision: review,
			UpdatedAt:      raw.UpdatedAt,
			URL:            raw.HTMLURL,
		})
	}
	return prs, nil
}

// githubReviewQuery fetches each open PR's effective review decision, which
// GitHub derives from the base branch's review requirements (required
// approvals, code owners). It is null when the branch requires no reviews, so
// the latest approving or change-requesting review per reviewer is fetched too.
const githubReviewQuery = `query($owner: String!, $name: String!, $after: String) {
  repository(owner: $owner, name: $name) {
    pullRequests(states: OPEN, first: 50, after: $after) {
      pageInfo { hasNextPage endCursor }
      nodes {
        number
        reviewDecision
        latestOpinionatedReviews(first: 50) { pageInfo { hasNextPage } nodes { state } }
      }
    }
  }
}`

// reviewDecisions returns the review decision of every open PR in a repo,
// keyed by PR number.
func (g *GitHubProvider) reviewDecisions(repoFullName string) (map[int]string, error) {
	owner, name := splitRepoFullName(repoFullName)
	decisions := map[int]string{}
	after := ""
	for {
		vars := map[string]string{"owner": owner, "name": name}
		if after != "" {
			vars["after"] = after
		}
		data, err := g.graphQL(githubReviewQuery, vars)
		if err != nil {
			return nil, err
		}
		var resp struct {
			Repository *struct {
				PullRequests struct {
					PageInfo struct {
						HasNextPage bool   `json:"hasNextPage"`
						EndCursor   string `json:"endCursor"`
					} `json:"pageInfo"`
					Nodes []struct {
						Number                   int    `json:"number"`
						ReviewDecision           string `json:"reviewDecision"`
						LatestOpinionatedReviews struct {
							PageInfo struct {
								HasNextPage bool `json:"hasNextPage"`
							} `json:"pageInfo"`
							Nodes []struct {
								State string `json:"state"`
							} `json:"nodes"`
						} `json:"latestOpinionatedReviews"`
					} `json:"nodes"`
				} `json:"pullRequests"`
			} `json:"repository"`
		}
		if err := json.Unmarshal(data, &resp); err != nil {
			return nil, fmt.Errorf("parse review decisions for %s: %w", repoFullName, err)
		}
		if resp.Repository == nil {
			return nil, fmt.Errorf("%w: github graphql repository %s", errGitHubNotFound, repoFullName)
		}
		for _, pr := range resp.Repository.PullRequests.Nodes {
			decision := strings.ToUpper(pr.ReviewDecision)
			if decision == "" {
				// More reviewers than one page: leave the PR out so the
				// caller reads all of its reviews over REST.
				if pr.LatestOpinionatedReviews.PageInfo.HasNextPage {
					continue
				}
				states := make([]string, 0, len(pr.LatestOpinionatedReviews.Nodes))
				for _, review := range pr.LatestOpinionatedReviews.Nodes {
					states = append(states, review.State)
				}
				decision = summarizeReviews(states)
			}
			decisions[pr.Number] = decision
		}
		page := resp.Repository.PullRequests.PageInfo
		if !page.HasNextPage || page.EndCursor == "" {
			return decisions, nil
		}
		after = page.EndCursor
	}
}

// graphQL runs a GitHub GraphQL query and returns its data object.
func (g *GitHubProvider) graphQL(query string, vars map[string]string) ([]byte, error) {
	var body []byte
	if g.authMode == "gh" {
		host, err := g.host()
		if err != nil {
			return nil, err
		}
		args := []string{"api", "graphql", "--hostname", host, "-f", "query=" + query}
		keys := make([]string, 0, len(vars))
		for key := range vars {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			args = append(args, "-f", key+"="+vars[key])
		}
		githubAPISem <- struct{}{}
		out, stderr, err := runCLI("gh", args...)
		<-githubAPISem
		if err != nil {
			return nil, githubCLIFailure("graphql", stderr, err)
		}
		body = out
	} else {
		// GitHub's GraphQL API rejects anonymous requests.
		if token, err := g.loadToken(); err != nil || token == "" {
			return nil, fmt.Errorf("%w: github graphql needs a token", ErrNotAuthenticated)
		}
		payload, err := json.Marshal(map[string]any{"query": query, "variables": vars})
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequest(http.MethodPost, g.apiURL+"/graphql", bytes.NewReader(payload))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		if body, err = g.apiDo(req); err != nil {
			return nil, err
		}
	}

	var resp struct {
		Data   json.RawMessage `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("parse github graphql response: %w", err)
	}
	if len(resp.Errors) > 0 {
		return nil, fmt.Errorf("github graphql: %s", resp.Errors[0].Message)
	}
	return resp.Data, nil
}

// reviewDecision derives a PR's review decision from its REST reviews, the
// fallback when GraphQL is unavailable. It cannot see the base branch's
// review requirements, so it never reports REVIEW_REQUIRED.
func (g *GitHubProvider) reviewDecision(repoFullName string, number int) string {
	items, err := g.apiGetPaginated(fmt.Sprintf("/repos/%s/pulls/%d/reviews", repoFullName, number), 100)
	if err != nil {
		return ""
	}
	// Reviews arrive oldest first. Comment-only and pending reviews leave a
	// reviewer's earlier approval or change request in force; a dismissal
	// withdraws it.
	latestByUser := map[string]string{}
	for _, item := range items {
		var review struct {
			State string `json:"state"`
			User  struct {
				Login string `json:"login"`
			} `json:"user"`
		}
		if json.Unmarshal(item, &review) != nil || review.User.Login == "" {
			continue
		}
		switch state := strings.ToUpper(review.State); state {
		case "APPROVED", "CHANGES_REQUESTED":
			latestByUser[review.User.Login] = state
		case "DISMISSED":
			delete(latestByUser, review.User.Login)
		}
	}
	states := make([]string, 0, len(latestByUser))
	for _, state := range latestByUser {
		states = append(states, state)
	}
	return summarizeReviews(states)
}

// summarizeReviews combines reviewers' latest decisions: any change request
// outweighs approvals.
func summarizeReviews(states []string) string {
	hasApproval := false
	for _, state := range states {
		switch strings.ToUpper(state) {
		case "CHANGES_REQUESTED":
			return "CHANGES_REQUESTED"
		case "APPROVED":
			hasApproval = true
		}
	}
	if hasApproval {
		return "APPROVED"
	}
	return ""
}

// checkSummary combines a commit's legacy statuses and Actions runs. A failure
// seen in either is definite. Otherwise, if one of them cannot be read, the
// result is "unknown", since the missing source may hold a failure.
func (g *GitHubProvider) checkSummary(repoFullName, sha string) string {
	if sha == "" {
		return ""
	}
	hasSignal := false
	hasPending := false
	incomplete := false

	if data, err := g.apiGet(fmt.Sprintf("/repos/%s/commits/%s/status", repoFullName, sha)); err != nil {
		incomplete = true
	} else {
		var status struct {
			State      string `json:"state"`
			TotalCount int    `json:"total_count"`
		}
		// The combined status is "pending" when a commit has no legacy
		// statuses at all, so only count it when statuses exist.
		if json.Unmarshal(data, &status) != nil {
			incomplete = true
		} else if status.State != "" && status.TotalCount > 0 {
			hasSignal = true
			switch strings.ToLower(status.State) {
			case "failure", "error":
				return "fail"
			case "pending":
				hasPending = true
			}
		}
	}

	if data, err := g.apiGet(fmt.Sprintf("/repos/%s/actions/runs?head_sha=%s&per_page=100", repoFullName, sha)); err != nil {
		incomplete = true
	} else {
		var resp struct {
			TotalCount   int `json:"total_count"`
			WorkflowRuns []struct {
				Status     string `json:"status"`
				Conclusion string `json:"conclusion"`
			} `json:"workflow_runs"`
		}
		if json.Unmarshal(data, &resp) != nil {
			incomplete = true
		} else if resp.TotalCount > 0 {
			hasSignal = true
			// One of the runs that are not on this page can have failed.
			incomplete = incomplete || resp.TotalCount > len(resp.WorkflowRuns)
			for _, run := range resp.WorkflowRuns {
				if strings.ToLower(run.Status) != "completed" {
					hasPending = true
					continue
				}
				switch strings.ToLower(run.Conclusion) {
				case "failure", "timed_out", "cancelled", "action_required", "startup_failure":
					return "fail"
				case "", "neutral", "success", "skipped":
				default:
					hasPending = true
				}
			}
		}
	}

	if incomplete {
		return "unknown"
	}
	if hasPending {
		return "pending"
	}
	if hasSignal {
		return "pass"
	}
	return ""
}

func (g *GitHubProvider) ListIssues(repoFullName string) ([]model.Issue, error) {
	items, err := g.apiGetPaginated(fmt.Sprintf("/repos/%s/issues?state=open", repoFullName), 50)
	if err != nil {
		return nil, err
	}

	issues := make([]model.Issue, 0, len(items))
	for _, item := range items {
		var raw struct {
			Number int                    `json:"number"`
			Title  string                 `json:"title"`
			User   struct{ Login string } `json:"user"`
			State  string                 `json:"state"`
			Labels []struct {
				Name string `json:"name"`
			} `json:"labels"`
			Assignees []struct {
				Login string `json:"login"`
			} `json:"assignees"`
			Milestone *struct {
				Title string `json:"title"`
			} `json:"milestone"`
			PullRequest *struct{} `json:"pull_request"`
			CreatedAt   time.Time `json:"created_at"`
			UpdatedAt   time.Time `json:"updated_at"`
			HTMLURL     string    `json:"html_url"`
		}
		if err := json.Unmarshal(item, &raw); err != nil {
			return nil, fmt.Errorf("parse issues for %s: %w", repoFullName, err)
		}
		if raw.PullRequest != nil {
			continue
		}
		labels := make([]string, len(raw.Labels))
		for i, label := range raw.Labels {
			labels[i] = label.Name
		}
		assignees := make([]string, len(raw.Assignees))
		for i, assignee := range raw.Assignees {
			assignees[i] = assignee.Login
		}
		milestone := ""
		if raw.Milestone != nil {
			milestone = raw.Milestone.Title
		}
		issues = append(issues, model.Issue{
			Repo:      repoFullName,
			Number:    raw.Number,
			Title:     raw.Title,
			Author:    raw.User.Login,
			State:     raw.State,
			Labels:    labels,
			Assignees: assignees,
			Milestone: milestone,
			CreatedAt: raw.CreatedAt,
			UpdatedAt: raw.UpdatedAt,
			URL:       raw.HTMLURL,
		})
	}
	return issues, nil
}

func (g *GitHubProvider) ListMilestones(repoFullName string) ([]model.Milestone, error) {
	items, err := g.apiGetPaginated(fmt.Sprintf("/repos/%s/milestones?state=open", repoFullName), 100)
	if err != nil {
		return nil, err
	}

	milestones := make([]model.Milestone, 0, len(items))
	for _, item := range items {
		var raw struct {
			Number       int        `json:"number"`
			Title        string     `json:"title"`
			Description  string     `json:"description"`
			State        string     `json:"state"`
			OpenIssues   int        `json:"open_issues"`
			ClosedIssues int        `json:"closed_issues"`
			DueOn        *time.Time `json:"due_on"`
			CreatedAt    time.Time  `json:"created_at"`
			UpdatedAt    time.Time  `json:"updated_at"`
			ClosedAt     *time.Time `json:"closed_at"`
			HTMLURL      string     `json:"html_url"`
		}
		if err := json.Unmarshal(item, &raw); err != nil {
			return nil, fmt.Errorf("parse milestones for %s: %w", repoFullName, err)
		}
		milestones = append(milestones, model.Milestone{
			Repo:         repoFullName,
			Number:       raw.Number,
			Title:        raw.Title,
			Description:  raw.Description,
			State:        raw.State,
			OpenIssues:   raw.OpenIssues,
			ClosedIssues: raw.ClosedIssues,
			DueOn:        raw.DueOn,
			CreatedAt:    raw.CreatedAt,
			UpdatedAt:    raw.UpdatedAt,
			ClosedAt:     raw.ClosedAt,
			URL:          raw.HTMLURL,
		})
	}
	return milestones, nil
}

func (g *GitHubProvider) ListBranches(repoFullName string) ([]model.BranchInfo, error) {
	data, err := g.apiGet(fmt.Sprintf("/repos/%s", repoFullName))
	if err != nil {
		return nil, err
	}
	var repoMeta struct {
		DefaultBranch string `json:"default_branch"`
	}
	if err := json.Unmarshal(data, &repoMeta); err != nil {
		return nil, fmt.Errorf("parse repo metadata for %s: %w", repoFullName, err)
	}

	items, err := g.apiGetPaginated(fmt.Sprintf("/repos/%s/branches", repoFullName), 100)
	if err != nil {
		return nil, err
	}

	branches := make([]model.BranchInfo, 0, len(items))
	for _, item := range items {
		var raw struct {
			Name   string `json:"name"`
			Commit struct {
				SHA string `json:"sha"`
			} `json:"commit"`
		}
		if err := json.Unmarshal(item, &raw); err != nil {
			return nil, fmt.Errorf("parse branches for %s: %w", repoFullName, err)
		}
		branch := model.BranchInfo{
			Repo:      repoFullName,
			Name:      raw.Name,
			IsDefault: raw.Name == repoMeta.DefaultBranch,
		}
		if raw.Commit.SHA != "" {
			if commit := g.commitInfo(repoFullName, raw.Commit.SHA); commit != nil {
				branch.LastCommit = commit.date
				branch.Author = commit.author
			}
		}
		branches = append(branches, branch)
	}
	return branches, nil
}

type githubCommitInfo struct {
	date   time.Time
	author string
}

func (g *GitHubProvider) commitInfo(repoFullName, sha string) *githubCommitInfo {
	data, err := g.apiGet(fmt.Sprintf("/repos/%s/commits/%s", repoFullName, sha))
	if err != nil {
		return nil
	}
	var raw struct {
		Commit struct {
			Author struct {
				Name string    `json:"name"`
				Date time.Time `json:"date"`
			} `json:"author"`
			Committer struct {
				Name string    `json:"name"`
				Date time.Time `json:"date"`
			} `json:"committer"`
		} `json:"commit"`
	}
	if json.Unmarshal(data, &raw) != nil {
		return nil
	}
	info := githubCommitInfo{date: raw.Commit.Author.Date, author: raw.Commit.Author.Name}
	if info.date.IsZero() {
		info.date = raw.Commit.Committer.Date
	}
	if info.author == "" {
		info.author = raw.Commit.Committer.Name
	}
	return &info
}

func (g *GitHubProvider) ListWorkflowRuns(repoFullName string) ([]model.WorkflowRun, error) {
	workflowPaths := g.workflowPaths(repoFullName)
	data, err := g.apiGet(fmt.Sprintf("/repos/%s/actions/runs?per_page=20", repoFullName))
	if err != nil {
		return nil, err
	}

	var resp struct {
		WorkflowRuns []struct {
			ID           int64     `json:"id"`
			RunNumber    int       `json:"run_number"`
			Status       string    `json:"status"`
			Conclusion   string    `json:"conclusion"`
			Name         string    `json:"name"`
			WorkflowID   int64     `json:"workflow_id"`
			HeadBranch   string    `json:"head_branch"`
			Event        string    `json:"event"`
			CreatedAt    time.Time `json:"created_at"`
			UpdatedAt    time.Time `json:"updated_at"`
			HTMLURL      string    `json:"html_url"`
			Path         string    `json:"path"`
			DisplayTitle string    `json:"display_title"`
		} `json:"workflow_runs"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("parse workflow runs for %s: %w", repoFullName, err)
	}

	runs := make([]model.WorkflowRun, len(resp.WorkflowRuns))
	for i, raw := range resp.WorkflowRuns {
		name := raw.Name
		if name == "" {
			name = raw.DisplayTitle
		}
		path := raw.Path
		if path == "" {
			path = workflowPaths[raw.WorkflowID]
		}
		runs[i] = model.WorkflowRun{
			Repo:         repoFullName,
			WorkflowName: name,
			WorkflowFile: path,
			Branch:       raw.HeadBranch,
			Event:        raw.Event,
			Status:       raw.Status,
			Conclusion:   raw.Conclusion,
			RunID:        raw.ID,
			Number:       raw.RunNumber,
			StartedAt:    raw.CreatedAt,
			UpdatedAt:    raw.UpdatedAt,
			URL:          raw.HTMLURL,
		}
	}
	return runs, nil
}

func (g *GitHubProvider) workflowPaths(repoFullName string) map[int64]string {
	data, err := g.apiGet(fmt.Sprintf("/repos/%s/actions/workflows?per_page=100", repoFullName))
	if err != nil {
		return nil
	}
	var resp struct {
		Workflows []struct {
			ID   int64  `json:"id"`
			Path string `json:"path"`
		} `json:"workflows"`
	}
	if json.Unmarshal(data, &resp) != nil {
		return nil
	}
	paths := make(map[int64]string, len(resp.Workflows))
	for _, workflow := range resp.Workflows {
		paths[workflow.ID] = workflow.Path
	}
	return paths
}

func (g *GitHubProvider) ListRepos(owner string, prefixes []string) ([]string, error) {
	names, err := g.listReposEndpoint("/orgs/" + owner + "/repos?type=all")
	if errors.Is(err, errGitHubNotFound) {
		// Not an org. The public user endpoint omits private repos, so use
		// the authenticated endpoint when owner is the signed-in user.
		// Without credentials /user answers 401, and only public repos are
		// listable anyway; any other lookup failure must not quietly drop
		// private repos from the result.
		login, loginErr := g.authenticatedLogin()
		switch {
		case loginErr != nil && !errors.Is(loginErr, ErrNotAuthenticated):
			err = fmt.Errorf("identify authenticated user: %w", loginErr)
		case loginErr == nil && strings.EqualFold(login, owner):
			names, err = g.listReposEndpoint("/user/repos?affiliation=owner")
		default:
			names, err = g.listReposEndpoint("/users/" + owner + "/repos?type=owner")
		}
	}
	if err != nil {
		return nil, fmt.Errorf("listing repos for %s: %w", owner, err)
	}

	if len(prefixes) == 0 {
		sort.Strings(names)
		return names, nil
	}

	var filtered []string
	for _, name := range names {
		for _, prefix := range prefixes {
			if strings.HasPrefix(name, prefix) {
				filtered = append(filtered, name)
				break
			}
		}
	}
	sort.Strings(filtered)
	return filtered, nil
}

func (g *GitHubProvider) authenticatedLogin() (string, error) {
	data, err := g.apiGet("/user")
	if err != nil {
		return "", err
	}
	var user struct {
		Login string `json:"login"`
	}
	if err := json.Unmarshal(data, &user); err != nil {
		return "", err
	}
	return user.Login, nil
}

func (g *GitHubProvider) listReposEndpoint(path string) ([]string, error) {
	items, err := g.apiGetPaginated(path, 100)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(items))
	for _, item := range items {
		var raw struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(item, &raw) == nil && raw.Name != "" {
			names = append(names, raw.Name)
		}
	}
	return names, nil
}

func (g *GitHubProvider) CloneRepo(owner, name, targetDir string) error {
	cmd := exec.Command("git", "clone", "--quiet", g.cloneURL(owner, name), targetDir)
	if g.authMode == "gh" {
		host, err := g.host()
		if err != nil {
			return err
		}
		cmd = exec.Command("gh", "repo", "clone", host+"/"+owner+"/"+name, targetDir, "--", "--quiet")
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return fmt.Errorf("%s", msg)
		}
		return err
	}
	return nil
}

func (g *GitHubProvider) cloneURL(owner, name string) string {
	switch g.cloneProto {
	case "ssh":
		host := g.sshHost
		if host == "" {
			host = "github.com"
		}
		return fmt.Sprintf("git@%s:%s/%s.git", host, owner, name)
	default:
		return fmt.Sprintf("https://github.com/%s/%s.git", owner, name)
	}
}

func (g *GitHubProvider) RepoURL(owner, repo string) string {
	return g.webURL(fmt.Sprintf("/%s/%s", owner, repo))
}

func (g *GitHubProvider) CommitURL(owner, repo, hash string) string {
	return g.webURL(fmt.Sprintf("/%s/%s/commit/%s", owner, repo, hash))
}

func (g *GitHubProvider) BranchURL(owner, repo, branch string) string {
	return g.webURL(fmt.Sprintf("/%s/%s/tree/%s", owner, repo, branch))
}
