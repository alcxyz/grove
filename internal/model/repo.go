package model

import "time"

type Repo struct {
	Name       string
	Path       string
	Branch     string
	Ahead      int
	Behind     int
	Dirty      bool
	LastCommit time.Time
	LastAuthor string
	Owner      string
	Profile    string
	StatusErr  string // why git status could not be read; Dirty, Ahead and Behind are then unknown
}

// Key identifies the checkout of r; see CheckoutKey.
func (r Repo) Key() string {
	return CheckoutKey(r.Profile, r.Name, r.Path)
}

// CheckoutKey identifies the checkout a row belongs to within its profile. Two
// checkouts can share a name, so the path identifies it. Rows of repos without a
// checkout have no path and use the repo name.
func CheckoutKey(profile, repo, path string) string {
	if path != "" {
		return profile + "\x00" + path
	}
	return profile + "\x00" + repo
}

type PR struct {
	Repo           string
	RepoPath       string
	Number         int
	Title          string
	Author         string
	Branch         string
	State          string
	Checks         string // "pass", "fail", "pending", "unknown" (could not be read), ""
	ReviewDecision string // "APPROVED", "CHANGES_REQUESTED", "REVIEW_REQUIRED", ""
	UpdatedAt      time.Time
	URL            string
	Profile        string
}

type BranchInfo struct {
	Repo       string
	RepoPath   string
	Name       string
	IsDefault  bool
	IsMerged   bool
	LastCommit time.Time
	Author     string
	Ahead      int
	Behind     int
	Profile    string
	URL        string // its page on the forge it was loaded from
}

type Commit struct {
	Repo     string
	RepoPath string // absolute local path — required for diff loading
	Hash     string
	Subject  string
	Author   string
	Date     time.Time
	Profile  string
}

type RepoStats struct {
	CommitCount  int
	Contributors int
}

// DetailErrors holds the reason each part of a repo's detail is unavailable.
// A nil error means the part was loaded, so empty data means there is none.
type DetailErrors struct {
	Commits      error
	PRs          error
	Issues       error
	Branches     error
	CommitCount  error
	Contributors error
}

// ShowStats reports whether the detail header has a stats line.
func ShowStats(stats RepoStats, errs DetailErrors) bool {
	return stats.CommitCount > 0 || stats.Contributors > 0 || errs.CommitCount != nil || errs.Contributors != nil
}

type WorkflowRun struct {
	Repo         string // "owner/name"
	RepoPath     string
	WorkflowName string
	WorkflowFile string // relative path, e.g. ".github/workflows/ci.yml"
	Branch       string
	Event        string // "push", "pull_request", "schedule", "workflow_dispatch", etc.
	Status       string // "queued", "in_progress", "completed"
	Conclusion   string // "success", "failure", "cancelled", "skipped", "" when not completed
	RunID        int64
	Number       int
	StartedAt    time.Time
	UpdatedAt    time.Time
	URL          string
	Profile      string
}

type Issue struct {
	Repo      string
	RepoPath  string
	Number    int
	Title     string
	Author    string
	State     string // "open", "closed"
	Labels    []string
	Assignees []string
	Milestone string
	CreatedAt time.Time
	UpdatedAt time.Time
	URL       string
	Profile   string
}

type Milestone struct {
	Repo         string
	RepoPath     string
	Number       int
	Title        string
	Description  string
	State        string
	OpenIssues   int
	ClosedIssues int
	DueOn        *time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
	ClosedAt     *time.Time
	URL          string
	Profile      string
}
