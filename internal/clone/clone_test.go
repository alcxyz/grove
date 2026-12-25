package clone

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"github.com/alcxyz/grove/internal/config"
	"github.com/alcxyz/grove/internal/forge"
)

func TestCloneDestFor(t *testing.T) {
	profile := config.Profile{
		BasePaths: []string{"/src"},
		Groups: []config.Group{
			{Name: "nix", MatchPath: "/src/nix", BasePath: "/src/nix"},
			{Name: "svc", Match: "svc-", BasePath: "/src/services"},
			{Name: "rest", BasePath: "/src/misc"},
		},
	}
	for _, tc := range []struct {
		repo string
		want string
	}{
		{"svc-api", "/src/services"},
		{"dotfiles", "/src/misc"},
	} {
		if got := cloneDestFor(profile, tc.repo); got != tc.want {
			t.Errorf("cloneDestFor(%q) = %q, want %q", tc.repo, got, tc.want)
		}
	}

	profile.Groups = profile.Groups[:2]
	if got := cloneDestFor(profile, "dotfiles"); got != "/src" {
		t.Errorf("match_path-only group must not catch unmatched repos: got %q, want /src", got)
	}
}

type fakeProvider struct {
	forge.Provider
	repos    map[string][]string // owner to listed names
	listErr  error
	cloneErr map[string]error // "owner/name"
	proto    string

	mu     *sync.Mutex
	cloned map[string]string // target directory to "proto owner/name"
}

func (f fakeProvider) ListRepos(owner string, _ []string) ([]string, error) {
	return f.repos[owner], f.listErr
}

func (f fakeProvider) CloneRepo(owner, name, targetDir string) error {
	if err := f.cloneErr[owner+"/"+name]; err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cloned[targetDir] = f.proto + " " + owner + "/" + name
	return nil
}

func (f fakeProvider) factory() providerFactory {
	return func(cfg forge.ProviderConfig) (forge.Provider, error) {
		provider := f // clones run concurrently, each with its own provider
		provider.proto = cfg.CloneProto
		return provider, nil
	}
}

func newFakeProvider(repos map[string][]string) fakeProvider {
	return fakeProvider{repos: repos, mu: &sync.Mutex{}, cloned: map[string]string{}}
}

func TestCloneFollowsResolvedCodeRemotes(t *testing.T) {
	base := t.TempDir()
	forks := filepath.Join(base, "forks")
	present := filepath.Join(base, "svc-present", ".git")
	if err := os.MkdirAll(present, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{Profiles: []config.Profile{{
		Name:         "work",
		Owner:        "org",
		CloneProto:   "https",
		BasePaths:    []string{base},
		Prefixes:     []string{"svc-", "fork-", "site"},
		ExcludeRepos: []string{"svc-excluded"},
		Groups: []config.Group{
			{Name: "forks", Match: "fork-", BasePath: forks, Code: config.Remote{Owner: "upstream"}},
			// Display grouping only: no clone lands here, so it is not listed.
			{Name: "elsewhere", MatchPath: "/elsewhere/repos", Code: config.Remote{Owner: "unlisted"}},
		},
		Repos: []config.RepoOverride{
			{Name: "site", Code: config.Remote{Repo: "org.github.io"}},
			{Name: "svc-moved", Code: config.Remote{Owner: "newhome", CloneProto: "ssh"}},
		},
	}}}
	fake := newFakeProvider(map[string][]string{
		"org":      {"svc-a", "svc-present", "svc-excluded", "svc-moved", "fork-x", "org.github.io", "other"},
		"upstream": {"fork-x", "svc-a", "unrelated"},
		"newhome":  {"svc-moved", "svc-other"},
	})
	if err := run(cfg, nil, fake.factory()); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		filepath.Join(base, "svc-a"):     "https org/svc-a",
		filepath.Join(base, "site"):      "https org/org.github.io",
		filepath.Join(base, "svc-moved"): "ssh newhome/svc-moved",
		filepath.Join(forks, "fork-x"):   "https upstream/fork-x",
	}
	if !reflect.DeepEqual(fake.cloned, want) {
		t.Errorf("cloned = %v, want %v", fake.cloned, want)
	}
	for _, source := range cloneSources(cfg.Profiles[0]) {
		if source.Owner == "unlisted" {
			t.Error("a match_path group that receives no clones should not be listed")
		}
	}
}

func TestCloneUsesMatchPathRemoteAtDestination(t *testing.T) {
	base := t.TempDir()
	for _, matchPath := range []string{base, filepath.Join(base, "plug")} {
		cfg := config.Config{Profiles: []config.Profile{{
			Name: "p", Owner: "org", BasePaths: []string{base},
			Groups: []config.Group{{Name: "g", MatchPath: matchPath, Code: config.Remote{Owner: "other"}}},
		}}}
		fake := newFakeProvider(map[string][]string{"org": {"plugin"}, "other": {"plugin"}})
		if err := run(cfg, nil, fake.factory()); err != nil {
			t.Fatal(err)
		}
		if got := fake.cloned[filepath.Join(base, "plugin")]; got != " other/plugin" {
			t.Errorf("match_path %q: cloned %q, want other/plugin", matchPath, got)
		}
	}
}

// The TUI resolves checkouts by absolute path, so clone has to as well.
func TestCloneResolvesRelativePaths(t *testing.T) {
	for _, matchPath := range []string{"repos", "repos/", "./repos/a", "/repos"} {
		testCloneRelative(t, matchPath)
	}
}

func testCloneRelative(t *testing.T, matchPath string) {
	t.Helper()
	root := t.TempDir()
	t.Chdir(root)
	if filepath.IsAbs(matchPath) {
		matchPath = root + matchPath
	}
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "cfg"))
	if err := os.MkdirAll(filepath.Join(root, "cfg", "grove"), 0o755); err != nil {
		t.Fatal(err)
	}
	yaml := `profiles:
  - name: p
    owner: org
    base_paths: [repos]
    exclude_paths: [` + filepath.Join(root, "repos", "skip") + `, repos/also]
    groups:
      - name: g
        match_path: ` + matchPath + `
        code: {owner: other}
`
	if err := os.WriteFile(filepath.Join(root, "cfg", "grove", "config.yaml"), []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	fake := newFakeProvider(map[string][]string{"org": {"app"}, "other": {"app", "skip", "also"}})
	if err := run(cfg, nil, fake.factory()); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{filepath.Join(root, "repos", "app"): " other/app"}
	if !reflect.DeepEqual(fake.cloned, want) {
		t.Errorf("match_path %q: cloned = %v, want %v", matchPath, fake.cloned, want)
	}
}

func TestCloneReportsFailures(t *testing.T) {
	cfg := config.Config{Profiles: []config.Profile{{Name: "p", Owner: "org", BasePaths: []string{t.TempDir()}}}}

	partial := newFakeProvider(map[string][]string{"org": {"good", "bad"}})
	partial.cloneErr = map[string]error{"org/bad": errors.New("denied")}
	if err := run(cfg, nil, partial.factory()); err == nil {
		t.Error("a failed clone should be reported")
	}
	if len(partial.cloned) != 1 {
		t.Errorf("the other clone should still run, got %v", partial.cloned)
	}

	unlisted := newFakeProvider(nil)
	unlisted.listErr = errors.New("rate limited")
	if err := run(cfg, nil, unlisted.factory()); err == nil {
		t.Error("a failed listing should be reported")
	}

	unavailable := func(forge.ProviderConfig) (forge.Provider, error) { return nil, errors.New("bad remote") }
	if err := run(cfg, nil, unavailable); err == nil {
		t.Error("an unusable provider should be reported")
	}
	if err := run(cfg, []string{"missing"}, partial.factory()); err == nil {
		t.Error("an unknown profile should be reported")
	}
}

func TestCloneReportsUnlistedOverride(t *testing.T) {
	base := t.TempDir()
	profile := config.Profile{
		Name: "p", Owner: "org", BasePaths: []string{base},
		Repos: []config.RepoOverride{
			{Name: "site", Code: config.Remote{Repo: "hidden"}},
			{Name: "api", Social: config.Remote{Owner: "elsewhere"}},
		},
	}
	fake := newFakeProvider(map[string][]string{"org": {"other"}})
	if err := run(config.Config{Profiles: []config.Profile{profile}}, nil, fake.factory()); err == nil {
		t.Error("a configured repo missing from its remote should be reported")
	}
	if len(fake.cloned) != 1 {
		t.Errorf("the listed repo should still be cloned, got %v", fake.cloned)
	}

	// Already present, or excluded: nothing to report.
	if err := os.MkdirAll(filepath.Join(base, "site", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := run(config.Config{Profiles: []config.Profile{profile}}, nil, fake.factory()); err != nil {
		t.Errorf("a present repo needs no listing: %v", err)
	}
}

func TestDuplicateOverridesCloneOnce(t *testing.T) {
	profile := config.Profile{
		Name: "p", Owner: "org", BasePaths: []string{t.TempDir()},
		Repos: []config.RepoOverride{
			{Name: "api", Social: config.Remote{Owner: "one"}},
			{Name: "api", CI: config.Remote{Owner: "two"}},
		},
	}
	targets := targetsFrom(profile, cloneSources(profile)[0], []string{"api"})
	if len(targets) != 1 {
		t.Errorf("targets = %v, want one", targets)
	}
}
