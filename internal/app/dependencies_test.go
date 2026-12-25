package app

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/alcxyz/grove/internal/config"
	"github.com/alcxyz/grove/internal/forge"
	"github.com/alcxyz/grove/internal/model"
)

func withDependencyChecks(t *testing.T, lookPath func(string) (string, error), readFile func(string) ([]byte, error), getenv func(string) string) {
	withDependencyChecksAndAzure(t, lookPath, readFile, getenv, func() error { return nil })
}

func withDependencyChecksAndAzure(t *testing.T, lookPath func(string) (string, error), readFile func(string) ([]byte, error), getenv func(string) string, azDevOps func() error) {
	withDependencyChecksAll(t, lookPath, readFile, getenv, func() ([]dependencyTeaLogin, error) { return nil, nil }, azDevOps)
}

func withDependencyChecksAll(t *testing.T, lookPath func(string) (string, error), readFile func(string) ([]byte, error), getenv func(string) string, teaLogins func() ([]dependencyTeaLogin, error), azDevOps func() error) {
	t.Helper()
	oldLookPath := dependencyLookPath
	oldReadFile := dependencyReadFile
	oldGetenv := dependencyGetenv
	oldTeaLogins := dependencyTeaLogins
	oldAzureDevOps := dependencyAzureDevOps
	dependencyLookPath = lookPath
	dependencyReadFile = readFile
	dependencyGetenv = getenv
	dependencyTeaLogins = teaLogins
	dependencyAzureDevOps = azDevOps
	t.Cleanup(func() {
		dependencyLookPath = oldLookPath
		dependencyReadFile = oldReadFile
		dependencyGetenv = oldGetenv
		dependencyTeaLogins = oldTeaLogins
		dependencyAzureDevOps = oldAzureDevOps
	})
}

func TestDependencyWarningsForgejoDoesNotRequireCLI(t *testing.T) {
	withDependencyChecks(t,
		func(name string) (string, error) {
			if name == "git" {
				return "/usr/bin/git", nil
			}
			return "", exec.ErrNotFound
		},
		func(string) ([]byte, error) { return []byte("token\n"), nil },
		func(string) string { return "" },
	)

	cfg := config.Config{Profiles: []config.Profile{{
		Name:        "test",
		Owner:       "alcxyz",
		Forge:       "forgejo",
		InstanceURL: "https://git.example.test",
		TokenFile:   "/run/secrets/forgejo-token",
	}}}

	warnings := DependencyWarnings(cfg)
	if len(warnings) != 0 {
		t.Fatalf("expected no warnings, got %v", warnings)
	}
}

func TestDependencyWarningsForgejoTeaAuthModeUsesCLI(t *testing.T) {
	withDependencyChecksAll(t,
		func(name string) (string, error) {
			switch name {
			case "git":
				return "/usr/bin/git", nil
			case "tea":
				return "/usr/bin/tea", nil
			default:
				return "", exec.ErrNotFound
			}
		},
		func(string) ([]byte, error) { return nil, os.ErrNotExist },
		func(string) string { return "" },
		func() ([]dependencyTeaLogin, error) {
			return []dependencyTeaLogin{{Name: "git.example", URL: "https://git.example.test"}}, nil
		},
		func() error { return nil },
	)

	cfg := config.Config{Profiles: []config.Profile{{
		Name:        "test",
		Owner:       "alcxyz",
		Forge:       "forgejo",
		InstanceURL: "https://git.example.test",
		AuthMode:    "tea",
	}}}

	warnings := strings.Join(DependencyWarnings(cfg), "\n")
	if warnings != "" {
		t.Fatalf("expected no warnings, got %s", warnings)
	}
}

func TestDependencyWarningsForgejoTeaAuthModeReportsMissingLogin(t *testing.T) {
	withDependencyChecksAll(t,
		func(name string) (string, error) {
			switch name {
			case "git":
				return "/usr/bin/git", nil
			case "tea":
				return "/usr/bin/tea", nil
			default:
				return "", exec.ErrNotFound
			}
		},
		func(string) ([]byte, error) { return nil, os.ErrNotExist },
		func(string) string { return "" },
		func() ([]dependencyTeaLogin, error) { return nil, nil },
		func() error { return nil },
	)

	cfg := config.Config{Profiles: []config.Profile{{
		Name:        "test",
		Owner:       "alcxyz",
		Forge:       "forgejo",
		InstanceURL: "https://git.example.test",
		AuthMode:    "tea",
	}}}

	warnings := strings.Join(DependencyWarnings(cfg), "\n")
	if !strings.Contains(warnings, "tea is not logged in") {
		t.Fatalf("warnings missing tea login dependency: %s", warnings)
	}
	if strings.Contains(warnings, "token_file") {
		t.Fatalf("auth_mode tea should not require token_file: %s", warnings)
	}
}

func TestDependencyWarningsForgejoReportsUnsupportedAuthMode(t *testing.T) {
	withDependencyChecks(t,
		func(name string) (string, error) {
			if name == "git" {
				return "/usr/bin/git", nil
			}
			return "", exec.ErrNotFound
		},
		func(string) ([]byte, error) { return nil, os.ErrNotExist },
		func(string) string { return "" },
	)

	cfg := config.Config{Profiles: []config.Profile{{
		Name:        "test",
		Owner:       "alcxyz",
		Forge:       "forgejo",
		InstanceURL: "https://git.example.test",
		AuthMode:    "fj",
	}}}

	warnings := strings.Join(DependencyWarnings(cfg), "\n")
	if !strings.Contains(warnings, "unsupported auth_mode") || !strings.Contains(warnings, "use token or tea") {
		t.Fatalf("warnings missing unsupported Forgejo auth_mode: %s", warnings)
	}
}

func TestDependencyWarningsGitHubTokenFileDoesNotRequireEnvToken(t *testing.T) {
	withDependencyChecks(t,
		func(name string) (string, error) {
			if name == "git" {
				return "/usr/bin/git", nil
			}
			return "", exec.ErrNotFound
		},
		func(string) ([]byte, error) { return []byte("token\n"), nil },
		func(string) string { return "" },
	)

	cfg := config.Config{Profiles: []config.Profile{{
		Name:      "test",
		Owner:     "alcxyz",
		Forge:     "github",
		TokenFile: "/run/secrets/github-token",
	}}}

	warnings := DependencyWarnings(cfg)
	if len(warnings) != 0 {
		t.Fatalf("expected no warnings, got %v", warnings)
	}
}

func TestDependencyWarningsReportsProviderProblems(t *testing.T) {
	withDependencyChecks(t,
		func(name string) (string, error) {
			if name == "git" {
				return "/usr/bin/git", nil
			}
			return "", exec.ErrNotFound
		},
		func(string) ([]byte, error) { return nil, os.ErrNotExist },
		func(string) string { return "" },
	)

	cfg := config.Config{Profiles: []config.Profile{{
		Name:        "test",
		Owner:       "alcxyz",
		Forge:       "forgejo",
		InstanceURL: "https://git.example.test",
		TokenFile:   "/missing-token",
		Social: config.Remote{
			Owner: "alcxyz",
			Forge: "github",
		},
	}}}

	warnings := strings.Join(DependencyWarnings(cfg), "\n")
	for _, want := range []string{
		"token_file /missing-token cannot be read",
		"GitHub token not configured",
	} {
		if !strings.Contains(warnings, want) {
			t.Fatalf("warnings missing %q: %s", want, warnings)
		}
	}
	if strings.Contains(warnings, "gh not found") {
		t.Fatalf("GitHub API provider should not require gh CLI: %s", warnings)
	}
}

func TestDependencyWarningsCoverPathDependentRemotes(t *testing.T) {
	withDependencyChecks(t,
		func(string) (string, error) { return "/usr/bin/tool", nil },
		func(string) ([]byte, error) { return nil, os.ErrNotExist },
		func(string) string { return "" },
	)

	cfg := config.Config{Profiles: []config.Profile{{
		Name:  "test",
		Owner: "alice",
		Groups: []config.Group{{
			Name:      "x",
			MatchPath: "/src/x",
			Code:      config.Remote{Forge: "forgejo", InstanceURL: "https://forge.example", TokenFile: "/group-token"},
		}},
		Repos: []config.RepoOverride{{Name: "r", Code: config.Remote{Owner: "bob"}}},
	}}}

	warnings := strings.Join(DependencyWarnings(cfg), "\n")
	if want := "forgejo bob https://forge.example token_file /group-token cannot be read"; !strings.Contains(warnings, want) {
		t.Fatalf("warnings missing %q: %s", want, warnings)
	}
}

func TestDependencyWarningsGitHubGHAuthModeUsesCLI(t *testing.T) {
	withDependencyChecks(t,
		func(name string) (string, error) {
			switch name {
			case "git":
				return "/usr/bin/git", nil
			case "gh":
				return "/usr/bin/gh", nil
			default:
				return "", exec.ErrNotFound
			}
		},
		func(string) ([]byte, error) { return nil, os.ErrNotExist },
		func(string) string { return "" },
	)

	cfg := config.Config{Profiles: []config.Profile{{
		Name:     "test",
		Owner:    "example-org",
		Forge:    "github",
		AuthMode: "gh",
	}}}

	warnings := strings.Join(DependencyWarnings(cfg), "\n")
	if warnings != "" {
		t.Fatalf("expected no warnings, got %s", warnings)
	}
}

// A failed login of gh is found in the background, and stays visible if another
// profile has data.
func TestGitHubLoginIsCheckedAfterTheStart(t *testing.T) {
	gh := config.Profile{Name: "work", Owner: "example-org", Forge: "github", AuthMode: "gh"}
	noOwner := gh
	noOwner.Owner = ""
	token := gh
	token.AuthMode = "token"
	missing := errors.New("exec: gh not found")
	for name, tt := range map[string]struct {
		profile config.Profile
		lookErr error
		authErr error
		want    string
	}{
		"rejected login":   {profile: gh, authErr: forge.ErrNotAuthenticated, want: "gh is not authenticated for its default host; run gh auth login"},
		"host unreachable": {profile: gh, authErr: errors.New("no such host"), want: "gh cannot use its default host: no such host"},
		"valid login":      {profile: gh},
		"gh missing":       {profile: gh, lookErr: missing, authErr: missing},
		"no owner":         {profile: noOwner, authErr: missing},
		"token":            {profile: token, authErr: missing},
	} {
		t.Run(name, func(t *testing.T) {
			withDependencyChecks(t,
				func(string) (string, error) { return "/usr/bin/tool", tt.lookErr },
				func(string) ([]byte, error) { return nil, os.ErrNotExist },
				func(string) string { return "" },
			)
			calls := 0
			oldGHAuth := dependencyGHAuth
			dependencyGHAuth = func() error { calls++; return tt.authErr }
			t.Cleanup(func() { dependencyGHAuth = oldGHAuth })

			cfg := config.Config{Profiles: []config.Profile{tt.profile, {Name: "home"}}}
			DependencyWarnings(cfg)
			if calls != 0 {
				t.Fatal("the start waited for the login check")
			}

			var msg tea.Msg
			if cmd := checkGitHubLogin(cfg); cmd != nil {
				msg = cmd()
			}
			if tt.want == "" {
				if msg != nil {
					t.Fatalf("message = %v, want none", msg)
				}
				return
			}
			var m tea.Model = New(Options{Cfg: cfg, DepWarnings: []string{"a", "b", "c"}})
			for _, msg := range []tea.Msg{
				tea.WindowSizeMsg{Width: 160, Height: 40},
				msg,
				prsLoadedMsg{prs: []model.PR{{Profile: "home", Repo: "me/app", Title: "open"}}, errors: []string{"failed"}},
				branchesLoadedMsg{},
			} {
				m, _ = m.Update(msg)
			}
			view := m.(Model).View()
			for _, want := range []string{tt.want, "4 startup warnings"} {
				if !strings.Contains(view, want) {
					t.Errorf("view does not show %q:\n%s", want, view)
				}
			}
		})
	}
}

func TestInitChecksGitHubLogin(t *testing.T) {
	commands := func(authMode string) int {
		m := New(Options{Cfg: config.Config{Profiles: []config.Profile{{Name: "p", Owner: "o", Forge: "github", AuthMode: authMode}}}})
		return len(m.Init()().(tea.BatchMsg))
	}
	if gh, token := commands("gh"), commands("token"); gh != token+1 {
		t.Errorf("Init runs %d commands with gh and %d with a token, want one more", gh, token)
	}
}

func TestDependencyWarningsGitHubGHAuthModeReportsMissingAuth(t *testing.T) {
	withDependencyChecks(t,
		func(name string) (string, error) {
			if name == "git" {
				return "/usr/bin/git", nil
			}
			return "", exec.ErrNotFound
		},
		func(string) ([]byte, error) { return nil, os.ErrNotExist },
		func(string) string { return "" },
	)

	cfg := config.Config{Profiles: []config.Profile{{
		Name:     "test",
		Owner:    "example-org",
		Forge:    "github",
		AuthMode: "gh",
	}}}

	warnings := strings.Join(DependencyWarnings(cfg), "\n")
	if !strings.Contains(warnings, "gh not found on PATH") {
		t.Fatalf("warnings missing gh dependency: %s", warnings)
	}
	if strings.Contains(warnings, "GitHub token not configured") {
		t.Fatalf("auth_mode gh should not require token auth: %s", warnings)
	}
}

func TestDependencyWarningsAzureDevOpsRequiresAZAndProject(t *testing.T) {
	withDependencyChecksAndAzure(t,
		func(name string) (string, error) {
			if name == "git" {
				return "/usr/bin/git", nil
			}
			return "", exec.ErrNotFound
		},
		func(string) ([]byte, error) { return nil, os.ErrNotExist },
		func(string) string { return "" },
		func() error { return nil },
	)

	cfg := config.Config{Profiles: []config.Profile{{
		Name:  "ado",
		Owner: "acme",
		Forge: "azuredevops",
	}}}

	warnings := strings.Join(DependencyWarnings(cfg), "\n")
	for _, want := range []string{
		"missing project",
		"az not found on PATH",
	} {
		if !strings.Contains(warnings, want) {
			t.Fatalf("warnings missing %q: %s", want, warnings)
		}
	}
	if strings.Contains(warnings, "GitHub token not configured") {
		t.Fatalf("Azure DevOps should not require GitHub token auth: %s", warnings)
	}
}

func TestDependencyWarningsAzureDevOpsWithAZDoesNotRequireTokenFile(t *testing.T) {
	withDependencyChecksAndAzure(t,
		func(name string) (string, error) {
			switch name {
			case "git":
				return "/usr/bin/git", nil
			case "az":
				return "/usr/bin/az", nil
			default:
				return "", exec.ErrNotFound
			}
		},
		func(string) ([]byte, error) { return nil, os.ErrNotExist },
		func(string) string { return "" },
		func() error { return nil },
	)

	cfg := config.Config{Profiles: []config.Profile{{
		Name:    "ado",
		Owner:   "acme",
		Forge:   "azuredevops",
		Project: "Core",
	}}}

	warnings := strings.Join(DependencyWarnings(cfg), "\n")
	if warnings != "" {
		t.Fatalf("expected no warnings, got %s", warnings)
	}
}

func TestDependencyWarningsAzureDevOpsReportsMissingExtension(t *testing.T) {
	withDependencyChecksAndAzure(t,
		func(name string) (string, error) {
			switch name {
			case "git":
				return "/usr/bin/git", nil
			case "az":
				return "/usr/bin/az", nil
			default:
				return "", exec.ErrNotFound
			}
		},
		func(string) ([]byte, error) { return nil, os.ErrNotExist },
		func(string) string { return "" },
		func() error { return exec.ErrNotFound },
	)

	cfg := config.Config{Profiles: []config.Profile{{
		Name:    "ado",
		Owner:   "acme",
		Forge:   "azuredevops",
		Project: "Core",
	}}}

	warnings := strings.Join(DependencyWarnings(cfg), "\n")
	if !strings.Contains(warnings, "az repos unavailable") {
		t.Fatalf("warnings missing Azure DevOps extension dependency: %s", warnings)
	}
}
