package forge

import (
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

type ForgejoProvider struct {
	baseURL    string // e.g. "https://git.alc.xyz"
	tokenFile  string
	authMode   string
	cloneProto string // "https" or "ssh"
	sshHost    string

	tokenOnce sync.Once
	token     string
	tokenErr  error

	teaLoginMu  sync.Mutex
	teaLogin    string
	teaLoginURL string
	teaLoginErr error
	teaLoginAt  time.Time
}

// forgejoPageLimit is the page size grove requests; Forgejo's default
// MAX_RESPONSE_ITEMS is also 50.
const forgejoPageLimit = 50

// forgejoStatusError reports a non-2xx Forgejo API response.
type forgejoStatusError struct {
	baseURL string
	url     string
	code    int
}

func (e *forgejoStatusError) Error() string {
	if e.code == http.StatusUnauthorized || e.code == http.StatusForbidden {
		return fmt.Sprintf("%v: %s returned %d", ErrNotAuthenticated, e.baseURL, e.code)
	}
	return fmt.Sprintf("%s: %d", e.url, e.code)
}

func (e *forgejoStatusError) Unwrap() error {
	if e.code == http.StatusUnauthorized || e.code == http.StatusForbidden {
		return ErrNotAuthenticated
	}
	return nil
}

func NewForgejoProvider(cfg ProviderConfig) (*ForgejoProvider, error) {
	if cfg.InstanceURL == "" {
		return nil, fmt.Errorf("forgejo provider requires instance_url")
	}
	proto := cfg.CloneProto
	if proto == "" {
		proto = "https"
	}
	authMode := strings.ToLower(cfg.AuthMode)
	if authMode == "" {
		authMode = "token"
	}
	return &ForgejoProvider{
		baseURL:    strings.TrimRight(cfg.InstanceURL, "/"),
		tokenFile:  cfg.TokenFile,
		authMode:   authMode,
		cloneProto: proto,
		sshHost:    cfg.SSHHost,
	}, nil
}

func (f *ForgejoProvider) loadToken() (string, error) {
	f.tokenOnce.Do(func() {
		if f.tokenFile == "" {
			return
		}
		data, err := os.ReadFile(f.tokenFile)
		if err != nil {
			f.tokenErr = err
			return
		}
		f.token = strings.TrimSpace(string(data))
	})
	return f.token, f.tokenErr
}

func (f *ForgejoProvider) apiGet(path string) ([]byte, error) {
	body, _, err := f.apiGetPage(path)
	return body, err
}

// apiGetPage fetches one API response and returns the X-Total-Count header
// value, or -1 when the server does not send it.
func (f *ForgejoProvider) apiGetPage(path string) ([]byte, int, error) {
	if f.authMode == "tea" {
		return f.teaAPIGet(path)
	}
	url := f.baseURL + "/api/v1" + path
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, -1, err
	}
	tok, err := f.loadToken()
	if err != nil {
		return nil, -1, fmt.Errorf("%w: forgejo token_file %s: %v", ErrNotAuthenticated, f.tokenFile, err)
	}
	if tok != "" {
		req.Header.Set("Authorization", "token "+tok)
	}
	req.Header.Set("Accept", "application/json")

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, -1, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, -1, &forgejoStatusError{baseURL: f.baseURL, url: url, code: resp.StatusCode}
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, -1, err
	}
	total := -1
	if n, err := strconv.Atoi(resp.Header.Get("X-Total-Count")); err == nil {
		total = n
	}
	return body, total, nil
}

// teaLoginRetry is how long a failed tea login lookup is reused before tea
// is asked again, so one refresh's many requests do not each rerun it.
const teaLoginRetry = 30 * time.Second

// teaLoginFor returns the tea login whose URL is this provider's
// instance_url (ignoring case and a trailing slash, as the startup check
// does) and that URL as tea stores it. tea api otherwise uses the login of
// the working directory's repo or the default login, and refuses absolute
// URLs whose host differs from the login's, compared exactly. A successful
// lookup is kept; a failed one is retried after teaLoginRetry so a login
// added later is picked up.
func (f *ForgejoProvider) teaLoginFor() (string, string, error) {
	f.teaLoginMu.Lock()
	defer f.teaLoginMu.Unlock()
	if f.teaLogin != "" {
		return f.teaLogin, f.teaLoginURL, nil
	}
	if f.teaLoginErr != nil && time.Since(f.teaLoginAt) < teaLoginRetry {
		return "", "", f.teaLoginErr
	}
	name, loginURL, err := f.lookupTeaLogin()
	if err != nil {
		f.teaLoginErr, f.teaLoginAt = err, time.Now()
		return "", "", err
	}
	f.teaLogin, f.teaLoginURL, f.teaLoginErr = name, loginURL, nil
	return name, loginURL, nil
}

func (f *ForgejoProvider) lookupTeaLogin() (string, string, error) {
	out, stderr, err := runCLI("tea", "logins", "list", "--output", "json")
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return "", "", newForgejoTeaError("logins list", stderr)
		}
		return "", "", err
	}
	var logins []struct {
		Name    string `json:"name"`
		URL     string `json:"url"`
		Default string `json:"default"`
	}
	if err := json.Unmarshal(out, &logins); err != nil {
		return "", "", fmt.Errorf("parse tea logins: %w", err)
	}
	want := normaliseTeaURL(f.baseURL)
	name, loginURL := "", ""
	for _, login := range logins {
		if login.Name == "" || normaliseTeaURL(login.URL) != want {
			continue
		}
		if name == "" || login.Default == "true" {
			name, loginURL = login.Name, strings.TrimRight(strings.TrimSpace(login.URL), "/")
		}
	}
	if name == "" {
		return "", "", fmt.Errorf("%w: no tea login for %s; add one with tea logins add", ErrNotAuthenticated, f.baseURL)
	}
	return name, loginURL, nil
}

func normaliseTeaURL(u string) string {
	return strings.TrimRight(strings.ToLower(strings.TrimSpace(u)), "/")
}

// teaAPIGet runs tea api with -i, which writes the HTTP status line and
// response headers to stderr. tea exits 0 on HTTP error statuses, so the
// status is read from there.
func (f *ForgejoProvider) teaAPIGet(path string) ([]byte, int, error) {
	login, loginURL, err := f.teaLoginFor()
	if err != nil {
		return nil, -1, err
	}
	// Build the URL from the login's own spelling so tea's host check
	// passes.
	url := loginURL + "/api/v1" + path
	out, stderr, err := runCLI("tea", "api", "--login", login, "-i", url)
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return nil, -1, newForgejoTeaError("api "+path, stderr)
		}
		return nil, -1, err
	}
	code, total := parseTeaHeaders(stderr)
	if code != 0 && code != http.StatusOK {
		return nil, -1, &forgejoStatusError{baseURL: f.baseURL, url: url, code: code}
	}
	return out, total, nil
}

// parseTeaHeaders returns the HTTP status code (0 if absent) and the
// X-Total-Count value (-1 if absent) from tea api -i output.
func parseTeaHeaders(stderr []byte) (int, int) {
	code, total := 0, -1
	for _, line := range strings.Split(string(stderr), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "HTTP/") {
			if fields := strings.Fields(line); len(fields) >= 2 {
				if n, err := strconv.Atoi(fields[1]); err == nil {
					code = n
				}
			}
			continue
		}
		name, value, ok := strings.Cut(line, ":")
		if ok && strings.EqualFold(strings.TrimSpace(name), "X-Total-Count") {
			if n, err := strconv.Atoi(strings.TrimSpace(value)); err == nil {
				total = n
			}
		}
	}
	return code, total
}

// forgejoTeaError reports a failed tea command. tea does not expose the
// HTTP status, so the kind of failure is inferred from its message.
type forgejoTeaError struct {
	cmd  string // tea subcommand and arguments, such as "api /user"
	msg  string
	auth bool
}

func (e *forgejoTeaError) Error() string {
	if e.auth {
		return fmt.Sprintf("%v: tea %s: %s", ErrNotAuthenticated, e.cmd, e.msg)
	}
	return fmt.Sprintf("tea %s: %s", e.cmd, e.msg)
}

func (e *forgejoTeaError) Unwrap() error {
	if e.auth {
		return ErrNotAuthenticated
	}
	return nil
}

func newForgejoTeaError(cmd string, stderr []byte) error {
	msg := strings.TrimSpace(string(stderr))
	if msg == "" {
		msg = "tea " + cmd + " failed"
	}
	lower := strings.ToLower(msg)
	auth := strings.Contains(lower, "no available login") ||
		strings.Contains(lower, "login name") ||
		strings.Contains(lower, "not logged") ||
		strings.Contains(lower, "authentication") ||
		strings.Contains(lower, "unauthorized") ||
		strings.Contains(lower, "forbidden")
	return &forgejoTeaError{cmd: cmd, msg: msg, auth: auth}
}

func (f *ForgejoProvider) apiGetPaginated(pathFmt string) ([]json.RawMessage, error) {
	var all []json.RawMessage
	sep := "?"
	if strings.Contains(pathFmt, "?") {
		sep = "&"
	}
	for page := 1; ; page++ {
		path := fmt.Sprintf("%s%spage=%d&limit=%d", pathFmt, sep, page, forgejoPageLimit)
		data, total, err := f.apiGetPage(path)
		if err != nil {
			return nil, err
		}
		var batch []json.RawMessage
		if err := json.Unmarshal(data, &batch); err != nil {
			return nil, fmt.Errorf("parse page %d: %w", page, err)
		}
		all = append(all, batch...)
		if len(batch) == 0 {
			break
		}
		// Prefer the server's total: it also covers instances whose
		// MAX_RESPONSE_ITEMS is below the requested limit.
		if total >= 0 {
			if len(all) >= total {
				break
			}
			continue
		}
		if len(batch) < forgejoPageLimit {
			break
		}
	}
	return all, nil
}

func (f *ForgejoProvider) ListPRs(repoFullName string) ([]model.PR, error) {
	items, err := f.apiGetPaginated(fmt.Sprintf("/repos/%s/pulls?state=open", repoFullName))
	if err != nil {
		return nil, err
	}

	prs := make([]model.PR, len(items))
	for i, item := range items {
		var r struct {
			Number    int                    `json:"number"`
			Title     string                 `json:"title"`
			User      struct{ Login string } `json:"user"`
			Head      struct{ Ref string }   `json:"head"`
			State     string                 `json:"state"`
			UpdatedAt time.Time              `json:"updated_at"`
			HTMLURL   string                 `json:"html_url"`
		}
		if err := json.Unmarshal(item, &r); err != nil {
			return nil, fmt.Errorf("parse PRs for %s: %w", repoFullName, err)
		}
		prs[i] = model.PR{
			Repo:      repoFullName,
			Number:    r.Number,
			Title:     r.Title,
			Author:    r.User.Login,
			Branch:    r.Head.Ref,
			State:     r.State,
			UpdatedAt: r.UpdatedAt,
			URL:       r.HTMLURL,
		}
	}
	return prs, nil
}

func (f *ForgejoProvider) ListIssues(repoFullName string) ([]model.Issue, error) {
	items, err := f.apiGetPaginated(fmt.Sprintf("/repos/%s/issues?state=open&type=issues", repoFullName))
	if err != nil {
		return nil, err
	}

	issues := make([]model.Issue, len(items))
	for i, item := range items {
		var r struct {
			Number    int                      `json:"number"`
			Title     string                   `json:"title"`
			User      struct{ Login string }   `json:"user"`
			State     string                   `json:"state"`
			Labels    []struct{ Name string }  `json:"labels"`
			Assignees []struct{ Login string } `json:"assignees"`
			Milestone *struct{ Title string }  `json:"milestone"`
			CreatedAt time.Time                `json:"created_at"`
			UpdatedAt time.Time                `json:"updated_at"`
			HTMLURL   string                   `json:"html_url"`
		}
		if err := json.Unmarshal(item, &r); err != nil {
			return nil, fmt.Errorf("parse issues for %s: %w", repoFullName, err)
		}
		labels := make([]string, len(r.Labels))
		for j, l := range r.Labels {
			labels[j] = l.Name
		}
		assignees := make([]string, len(r.Assignees))
		for j, a := range r.Assignees {
			assignees[j] = a.Login
		}
		milestone := ""
		if r.Milestone != nil {
			milestone = r.Milestone.Title
		}
		issues[i] = model.Issue{
			Repo:      repoFullName,
			Number:    r.Number,
			Title:     r.Title,
			Author:    r.User.Login,
			State:     r.State,
			Labels:    labels,
			Assignees: assignees,
			Milestone: milestone,
			CreatedAt: r.CreatedAt,
			UpdatedAt: r.UpdatedAt,
			URL:       r.HTMLURL,
		}
	}
	return issues, nil
}

func (f *ForgejoProvider) ListMilestones(repoFullName string) ([]model.Milestone, error) {
	items, err := f.apiGetPaginated(fmt.Sprintf("/repos/%s/milestones?state=open", repoFullName))
	if err != nil {
		return nil, err
	}

	milestones := make([]model.Milestone, 0, len(items))
	for _, item := range items {
		var raw struct {
			ID           int64      `json:"id"`
			Title        string     `json:"title"`
			Description  string     `json:"description"`
			State        string     `json:"state"`
			OpenIssues   int        `json:"open_issues"`
			ClosedIssues int        `json:"closed_issues"`
			DueOn        *time.Time `json:"due_on"`
			CreatedAt    time.Time  `json:"created_at"`
			UpdatedAt    time.Time  `json:"updated_at"`
			ClosedAt     *time.Time `json:"closed_at"`
		}
		if err := json.Unmarshal(item, &raw); err != nil {
			return nil, fmt.Errorf("parse milestones for %s: %w", repoFullName, err)
		}
		milestones = append(milestones, model.Milestone{
			Repo:         repoFullName,
			Number:       int(raw.ID),
			Title:        raw.Title,
			Description:  raw.Description,
			State:        raw.State,
			OpenIssues:   raw.OpenIssues,
			ClosedIssues: raw.ClosedIssues,
			DueOn:        raw.DueOn,
			CreatedAt:    raw.CreatedAt,
			UpdatedAt:    raw.UpdatedAt,
			ClosedAt:     raw.ClosedAt,
			URL:          fmt.Sprintf("%s/milestone/%d", f.repoWebURL(repoFullName), raw.ID),
		})
	}
	return milestones, nil
}

func (f *ForgejoProvider) ListBranches(repoFullName string) ([]model.BranchInfo, error) {
	// Get default branch from repo metadata.
	repoData, err := f.apiGet(fmt.Sprintf("/repos/%s", repoFullName))
	if err != nil {
		return nil, err
	}
	var repoMeta struct {
		DefaultBranch string `json:"default_branch"`
	}
	if err := json.Unmarshal(repoData, &repoMeta); err != nil {
		return nil, fmt.Errorf("parse repo metadata for %s: %w", repoFullName, err)
	}

	// Get branches.
	items, err := f.apiGetPaginated(fmt.Sprintf("/repos/%s/branches", repoFullName))
	if err != nil {
		return nil, err
	}

	branches := make([]model.BranchInfo, len(items))
	for i, item := range items {
		var b struct {
			Name   string `json:"name"`
			Commit struct {
				Timestamp time.Time `json:"timestamp"`
				Author    *struct {
					Name string `json:"name"`
				} `json:"author"`
				Message string `json:"message"`
			} `json:"commit"`
		}
		if err := json.Unmarshal(item, &b); err != nil {
			continue
		}
		author := ""
		if b.Commit.Author != nil {
			author = b.Commit.Author.Name
		}
		branches[i] = model.BranchInfo{
			Repo:       repoFullName,
			Name:       b.Name,
			IsDefault:  b.Name == repoMeta.DefaultBranch,
			LastCommit: b.Commit.Timestamp,
			Author:     author,
		}
	}
	return branches, nil
}

func (f *ForgejoProvider) ListWorkflowRuns(repoFullName string) ([]model.WorkflowRun, error) {
	path := fmt.Sprintf("/repos/%s/actions/tasks?page=1&limit=20", repoFullName)
	data, err := f.apiGet(path)
	if err != nil {
		if f.actionsUnavailable(err) {
			return nil, nil
		}
		return nil, err
	}

	var resp struct {
		WorkflowRuns []struct {
			ID         int64     `json:"id"`
			Status     string    `json:"status"`
			HeadBranch string    `json:"head_branch"`
			Event      string    `json:"event"`
			Name       string    `json:"name"`
			RunNumber  int       `json:"run_number"`
			CreatedAt  time.Time `json:"created_at"`
			UpdatedAt  time.Time `json:"updated_at"`
			StartedAt  time.Time `json:"run_started_at"`
			URL        string    `json:"url"`
			HTMLURL    string    `json:"html_url"`
			Path       string    `json:"path"`
			WorkflowID string    `json:"workflow_id"`
			Title      string    `json:"display_title"`
		} `json:"workflow_runs"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("parse workflow tasks for %s: %w", repoFullName, err)
	}

	runs := make([]model.WorkflowRun, len(resp.WorkflowRuns))
	for i, r := range resp.WorkflowRuns {
		status, conclusion := forgejoWorkflowStatus(r.Status)
		name := r.Name
		if name == "" {
			name = r.Title
		}
		path := r.Path
		if path == "" {
			path = r.WorkflowID
		}
		startedAt := r.StartedAt
		if startedAt.IsZero() {
			startedAt = r.CreatedAt
		}
		url := r.URL
		if url == "" {
			url = r.HTMLURL
		}
		runs[i] = model.WorkflowRun{
			Repo:         repoFullName,
			WorkflowName: name,
			WorkflowFile: path,
			Branch:       r.HeadBranch,
			Event:        r.Event,
			Status:       status,
			Conclusion:   conclusion,
			RunID:        r.ID,
			Number:       r.RunNumber,
			StartedAt:    startedAt,
			UpdatedAt:    r.UpdatedAt,
			URL:          url,
		}
	}
	return runs, nil
}

// actionsUnavailable reports whether a workflow-runs error just means the
// repo has no visible Actions: Forgejo answers 403 or 404 when Actions is
// disabled, and 401 to anonymous callers. Timeouts, network failures, failed
// tea calls, and an unreadable token_file are real errors.
func (f *ForgejoProvider) actionsUnavailable(err error) bool {
	var statusErr *forgejoStatusError
	if !errors.As(err, &statusErr) {
		return false
	}
	switch statusErr.code {
	case http.StatusForbidden, http.StatusNotFound:
		return true
	case http.StatusUnauthorized:
		return f.authMode != "tea" && f.tokenFile == ""
	}
	return false
}

func forgejoWorkflowStatus(status string) (string, string) {
	normalized := strings.ToLower(status)
	switch normalized {
	case "success", "failure", "cancelled", "skipped", "timed_out", "startup_failure":
		return "completed", normalized
	case "running":
		return "in_progress", ""
	case "waiting", "pending", "blocked", "queued":
		return "queued", ""
	default:
		return normalized, ""
	}
}

// isAuthenticatedUser reports whether owner is the account grove is signed in
// as. Any lookup failure counts as no.
func (f *ForgejoProvider) isAuthenticatedUser(owner string) bool {
	data, err := f.apiGet("/user")
	if err != nil {
		return false
	}
	var u struct {
		Login string `json:"login"`
	}
	return json.Unmarshal(data, &u) == nil && u.Login != "" && strings.EqualFold(u.Login, owner)
}

func (f *ForgejoProvider) ListRepos(owner string, prefixes []string) ([]string, error) {
	// Try org endpoint first, fall back to user. A 404 means "not an org".
	// A token without the read:organization scope gets 403 even for a user
	// account; fall back then only for the token's own account, so a real
	// permission error on an org is not hidden behind a partial user listing.
	items, err := f.apiGetPaginated(fmt.Sprintf("/orgs/%s/repos", owner))
	var statusErr *forgejoStatusError
	if errors.As(err, &statusErr) && (statusErr.code == http.StatusNotFound ||
		(statusErr.code == http.StatusForbidden && f.isAuthenticatedUser(owner))) {
		items, err = f.apiGetPaginated(fmt.Sprintf("/users/%s/repos", owner))
	}
	if err != nil {
		return nil, fmt.Errorf("listing repos for %s: %w", owner, err)
	}

	var names []string
	for _, item := range items {
		var r struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(item, &r) == nil {
			names = append(names, r.Name)
		}
	}

	if len(prefixes) == 0 {
		sort.Strings(names)
		return names, nil
	}

	var filtered []string
	for _, name := range names {
		for _, p := range prefixes {
			if strings.HasPrefix(name, p) {
				filtered = append(filtered, name)
				break
			}
		}
	}
	sort.Strings(filtered)
	return filtered, nil
}

func (f *ForgejoProvider) CloneRepo(owner, name, targetDir string) error {
	cmd := exec.Command("git", "clone", "--quiet", f.cloneURL(owner, name), targetDir)
	if f.authMode == "tea" {
		cmd = exec.Command("tea", "clone", f.cloneURL(owner, name), targetDir)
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

func (f *ForgejoProvider) cloneURL(owner, name string) string {
	switch f.cloneProto {
	case "ssh":
		host := f.sshHost
		if host == "" {
			host = instanceHost(f.baseURL)
		}
		return fmt.Sprintf("git@%s:%s/%s.git", host, owner, name)
	default:
		return fmt.Sprintf("%s/%s/%s.git", f.baseURL, owner, name)
	}
}

// instanceHost returns the host of an instance URL without its port or path,
// which belong to the web server, not to SSH.
func instanceHost(baseURL string) string {
	u, err := url.Parse(baseURL)
	if err != nil || u.Host == "" {
		return baseURL
	}
	if port := u.Port(); port != "" {
		return strings.TrimSuffix(u.Host, ":"+port)
	}
	return u.Host
}

func (f *ForgejoProvider) RepoURL(owner, repo string) string {
	return fmt.Sprintf("%s/%s/%s", f.baseURL, owner, repo)
}

func (f *ForgejoProvider) repoWebURL(repoFullName string) string {
	owner, repo := splitRepoFullName(repoFullName)
	return f.RepoURL(owner, repo)
}

func (f *ForgejoProvider) CommitURL(owner, repo, hash string) string {
	return fmt.Sprintf("%s/%s/%s/commit/%s", f.baseURL, owner, repo, hash)
}

func (f *ForgejoProvider) BranchURL(owner, repo, branch string) string {
	return fmt.Sprintf("%s/%s/%s/src/branch/%s", f.baseURL, owner, repo, branch)
}
