package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// ── Profile.GroupFor ──────────────────────────────────────────────────────

func TestGroupFor_ExplicitGroups(t *testing.T) {
	p := Profile{
		Groups: []Group{
			{Name: "Services", Match: "service-"},
			{Name: "Platform", Match: "platform-"},
		},
	}
	cases := []struct {
		repo string
		want string
	}{
		{"service-api", "Services"},
		{"service-worker", "Services"},
		{"platform-core", "Platform"},
		{"infra-vpc", "other"},
		{"unrelated", "other"},
	}
	for _, c := range cases {
		if got := p.GroupFor(c.repo, ""); got != c.want {
			t.Errorf("GroupFor(%q) = %q, want %q", c.repo, got, c.want)
		}
	}
}

func TestGroupFor_DerivedFromPrefixes(t *testing.T) {
	p := Profile{
		Prefixes: []string{"service-", "platform-"},
	}
	// Derived groups use the prefix minus trailing "-" as the name.
	if got := p.GroupFor("service-api", ""); got != "service" {
		t.Errorf("GroupFor(service-api) = %q, want service", got)
	}
	if got := p.GroupFor("platform-core", ""); got != "platform" {
		t.Errorf("GroupFor(platform-core) = %q, want platform", got)
	}
	if got := p.GroupFor("unknown", ""); got != "other" {
		t.Errorf("GroupFor(unknown) = %q, want other", got)
	}
}

func TestGroupFor_EmptyPrefixes(t *testing.T) {
	p := Profile{Prefixes: []string{}}
	// Empty prefixes + no groups → everything is "other"
	if got := p.GroupFor("anything", ""); got != "other" {
		t.Errorf("GroupFor(anything) = %q, want other", got)
	}
}

func TestGroupFor_MatchPath(t *testing.T) {
	p := Profile{
		Groups: []Group{
			{Name: "nix", MatchPath: "/home/user/nix"},
			{Name: "gitops", MatchPath: "/home/user/gitops"},
			{Name: "pages", Match: "github.io"},
		},
	}
	cases := []struct {
		repo string
		path string
		want string
	}{
		{"nix-config", "/home/user/nix/nix-config", "nix"},
		{"nix-secrets", "/home/user/nix/nix-secrets", "nix"},
		{"hedgedoc", "/home/user/gitops/hedgedoc", "gitops"},
		{"alcxyz.github.io", "/home/user/dev/alcxyz.github.io", "pages"},
		{"grove", "/home/user/dev/grove", "other"},
	}
	for _, c := range cases {
		if got := p.GroupFor(c.repo, c.path); got != c.want {
			t.Errorf("GroupFor(%q, %q) = %q, want %q", c.repo, c.path, got, c.want)
		}
	}
}

func TestGroupFor_MatchPathAndMatchMixed(t *testing.T) {
	// A group with both match and match_path — either one can trigger.
	p := Profile{
		Groups: []Group{
			{Name: "infra", Match: "infra-", MatchPath: "/home/user/infra"},
		},
	}
	// Matches via path
	if got := p.GroupFor("terraform", "/home/user/infra/terraform"); got != "infra" {
		t.Errorf("expected infra via path, got %q", got)
	}
	// Matches via name
	if got := p.GroupFor("infra-vpc", "/home/user/other/infra-vpc"); got != "infra" {
		t.Errorf("expected infra via name, got %q", got)
	}
	// No match
	if got := p.GroupFor("app", "/home/user/other/app"); got != "other" {
		t.Errorf("expected other, got %q", got)
	}
}

func TestProfileExcludesRepo(t *testing.T) {
	p := Profile{
		ExcludePaths: []string{"/home/user/src/tools/dms-plugins"},
		ExcludeRepos: []string{"grove.bak"},
	}

	if !p.ExcludesRepo("DankAIUsage", "/home/user/src/tools/dms-plugins/DankAIUsage") {
		t.Fatal("expected nested excluded path to be excluded")
	}
	if !p.ExcludesRepo("dms-plugins", "/home/user/src/tools/dms-plugins") {
		t.Fatal("expected exact excluded path to be excluded")
	}
	if !p.ExcludesRepo("grove.bak", "/home/user/src/apps/grove.bak") {
		t.Fatal("expected excluded repo name to be excluded")
	}
	if p.ExcludesRepo("forge-tidy", "/home/user/src/tools/forge-tidy") {
		t.Fatal("unexpected exclusion for sibling path")
	}
}

// ── Profile.GroupOrder ────────────────────────────────────────────────────

func TestGroupOrder(t *testing.T) {
	p := Profile{
		Groups: []Group{
			{Name: "A", Match: "a-"},
			{Name: "B", Match: "b-"},
			{Name: "C", Match: "c-"},
		},
	}
	if p.GroupOrder("A") != 0 {
		t.Errorf("expected 0, got %d", p.GroupOrder("A"))
	}
	if p.GroupOrder("B") != 1 {
		t.Errorf("expected 1, got %d", p.GroupOrder("B"))
	}
	if p.GroupOrder("C") != 2 {
		t.Errorf("expected 2, got %d", p.GroupOrder("C"))
	}
	if p.GroupOrder("unknown") != 9999 {
		t.Errorf("expected 9999 for unknown, got %d", p.GroupOrder("unknown"))
	}
}

// ── CacheKey ──────────────────────────────────────────────────────────────

func TestCacheKey_ChangesOnOwnerChange(t *testing.T) {
	c1 := Config{Profiles: []Profile{{Owner: "org-a", Prefixes: []string{"svc-"}}}}
	c2 := Config{Profiles: []Profile{{Owner: "org-b", Prefixes: []string{"svc-"}}}}
	if c1.CacheKey() == c2.CacheKey() {
		t.Error("cache keys should differ when owner changes")
	}
}

func TestCacheKey_ChangesOnPrefixChange(t *testing.T) {
	c1 := Config{Profiles: []Profile{{Owner: "org", Prefixes: []string{"a-"}}}}
	c2 := Config{Profiles: []Profile{{Owner: "org", Prefixes: []string{"b-"}}}}
	if c1.CacheKey() == c2.CacheKey() {
		t.Error("cache keys should differ when prefixes change")
	}
}

func TestCacheKey_StableAcrossCallsAndPrefixOrder(t *testing.T) {
	c := Config{Profiles: []Profile{{Owner: "org", Prefixes: []string{"b-", "a-"}}}}
	// Sorted prefixes → same key regardless of input order
	c2 := Config{Profiles: []Profile{{Owner: "org", Prefixes: []string{"a-", "b-"}}}}
	if c.CacheKey() != c2.CacheKey() {
		t.Error("cache keys should be stable regardless of prefix order")
	}
	// Called twice → same result
	if k1, k2 := c.CacheKey(), c.CacheKey(); k1 != k2 {
		t.Errorf("cache key is not deterministic: %q vs %q", k1, k2)
	}
}

func TestCacheKey_MultipleProfiles(t *testing.T) {
	c := Config{Profiles: []Profile{
		{Owner: "org-a", Prefixes: []string{"svc-"}},
		{Owner: "org-b", Prefixes: []string{"app-"}},
	}}
	// Adding a profile changes the key
	c2 := Config{Profiles: []Profile{
		{Owner: "org-a", Prefixes: []string{"svc-"}},
	}}
	if c.CacheKey() == c2.CacheKey() {
		t.Error("cache keys should differ with different profile counts")
	}
}

func TestCacheKey_ChangesOnRemoteConcernChange(t *testing.T) {
	c1 := Config{Profiles: []Profile{{
		Name:  "test",
		Owner: "alcxyz",
		Social: Remote{
			Owner: "alcxyz",
			Forge: "github",
		},
	}}}
	c2 := Config{Profiles: []Profile{{
		Name:  "test",
		Owner: "alcxyz",
		Social: Remote{
			Owner: "alcxyz-alt",
			Forge: "github",
		},
	}}}
	if c1.CacheKey() == c2.CacheKey() {
		t.Error("cache keys should differ when social remote changes")
	}
}

func TestCacheKey_ChangesOnRemoteRepoNameChange(t *testing.T) {
	c1 := Config{Profiles: []Profile{{
		Name:  "test",
		Owner: "alcxyz",
		Repos: []RepoOverride{{
			Name: "annaetattoo",
			Code: Remote{
				Repo: "annaetattoo.github.io",
			},
		}},
	}}}
	c2 := Config{Profiles: []Profile{{
		Name:  "test",
		Owner: "alcxyz",
		Repos: []RepoOverride{{
			Name: "annaetattoo",
			Code: Remote{
				Repo: "annaetattoo-pages",
			},
		}},
	}}}
	if c1.CacheKey() == c2.CacheKey() {
		t.Error("cache keys should differ when a remote repo name override changes")
	}
}

func TestCacheKey_ChangesOnProfileExcludesChange(t *testing.T) {
	c1 := Config{Profiles: []Profile{{
		Owner:        "org",
		ExcludePaths: []string{"/tmp/github-only"},
		ExcludeRepos: []string{"archived"},
	}}}
	c2 := Config{Profiles: []Profile{{
		Owner:        "org",
		ExcludePaths: []string{"/tmp/other"},
		ExcludeRepos: []string{"archived"},
	}}}
	if c1.CacheKey() == c2.CacheKey() {
		t.Error("cache keys should differ when profile excludes change")
	}
}

func TestCacheKey_ChangesOnProfileRepoPathsChange(t *testing.T) {
	c1 := Config{Profiles: []Profile{{
		Owner:     "org",
		RepoPaths: []string{"/tmp/grove"},
	}}}
	c2 := Config{Profiles: []Profile{{
		Owner:     "org",
		RepoPaths: []string{"/tmp/canopy"},
	}}}
	if c1.CacheKey() == c2.CacheKey() {
		t.Error("cache keys should differ when profile repo paths change")
	}
}

func TestCacheKey_ChangesOnBasePathsChange(t *testing.T) {
	c1 := Config{Profiles: []Profile{{Owner: "acme", BasePaths: []string{"/src/a", "/src/b"}}}}
	c2 := Config{Profiles: []Profile{{Owner: "acme", BasePaths: []string{"/src/a"}}}}
	if c1.CacheKey() == c2.CacheKey() {
		t.Error("CacheKey should differ when the scanned base paths differ")
	}
	c2.Profiles[0].BasePaths = []string{"/src/b", "/src/a"}
	if c1.CacheKey() != c2.CacheKey() {
		t.Error("CacheKey should not depend on base path order")
	}
}

func TestCacheKey_ChangesOnGroupOrder(t *testing.T) {
	svc := Group{Name: "svc", Match: "svc-", Code: Remote{Owner: "one"}}
	api := Group{Name: "api", Match: "api", Code: Remote{Owner: "two"}}
	c1 := Config{Profiles: []Profile{{Owner: "acme", Groups: []Group{svc, api}}}}
	c2 := Config{Profiles: []Profile{{Owner: "acme", Groups: []Group{api, svc}}}}
	if c1.CacheKey() == c2.CacheKey() {
		t.Error("CacheKey should differ when the first matching group for svc-api differs")
	}
}

// An override that names github replaces an inherited forge; one that names
// none keeps it.
func TestCacheKey_ChangesOnExplicitGitHub(t *testing.T) {
	key := func(social Remote) string {
		return Config{Profiles: []Profile{{Name: "p", Forge: "forgejo", Groups: []Group{{Name: "g", Match: "a", Social: social}}}}}.CacheKey()
	}
	if key(Remote{}) == key(Remote{Forge: "github"}) {
		t.Error("an explicit github override should change the key")
	}
}

func TestCacheKey_ChangesOnRemoteProjectChange(t *testing.T) {
	c1 := Config{Profiles: []Profile{{
		Name:    "ado",
		Owner:   "acme",
		Forge:   "azuredevops",
		Project: "Core",
	}}}
	c2 := Config{Profiles: []Profile{{
		Name:    "ado",
		Owner:   "acme",
		Forge:   "azuredevops",
		Project: "Platform",
	}}}
	if c1.CacheKey() == c2.CacheKey() {
		t.Error("cache keys should differ when an Azure DevOps project changes")
	}
}

func TestProfileRemoteResolution(t *testing.T) {
	p := Profile{
		Name:        "alcxyz",
		Owner:       "alcxyz",
		Forge:       "forgejo",
		InstanceURL: "https://git.alc.xyz",
		TokenFile:   "/tmp/forgejo-token",
		CloneProto:  "ssh",
		SSHHost:     "ssh-git.alc.xyz",
		Social: Remote{
			Owner: "alcxyz",
			Forge: "github",
		},
		CI: Remote{
			Owner: "alcxyz-ci",
			Forge: "github",
		},
		Repos: []RepoOverride{{
			Name: "hedgedoc",
			Social: Remote{
				Owner: "alcxyz-legacy",
			},
			CI: Remote{
				Owner: "alcxyz-legacy",
			},
		}},
	}

	code := p.CodeRemote("hedgedoc", "")
	if code.Owner != "alcxyz" || code.EffectiveForge() != "forgejo" || code.InstanceURL != "https://git.alc.xyz" || code.SSHHost != "ssh-git.alc.xyz" {
		t.Fatalf("unexpected code remote: %+v", code)
	}

	social := p.SocialRemote("grove", "")
	if social.Owner != "alcxyz" || social.EffectiveForge() != "github" {
		t.Fatalf("unexpected default social remote: %+v", social)
	}

	ci := p.CIRemote("grove", "")
	if ci.Owner != "alcxyz-ci" || ci.EffectiveForge() != "github" {
		t.Fatalf("unexpected default ci remote: %+v", ci)
	}

	overrideSocial := p.SocialRemote("hedgedoc", "")
	if overrideSocial.Owner != "alcxyz-legacy" || overrideSocial.EffectiveForge() != "github" {
		t.Fatalf("unexpected override social remote: %+v", overrideSocial)
	}

	overrideCI := p.CIRemote("hedgedoc", "")
	if overrideCI.Owner != "alcxyz-legacy" || overrideCI.EffectiveForge() != "github" {
		t.Fatalf("unexpected override ci remote: %+v", overrideCI)
	}
}

func TestProfileRemoteRepoNameOverride(t *testing.T) {
	p := Profile{
		Name:  "alcxyz",
		Owner: "alcxyz",
		Repos: []RepoOverride{{
			Name: "annaetattoo",
			Code: Remote{
				Repo: "annaetattoo.github.io",
			},
			Social: Remote{
				Owner: "alcxyz",
				Forge: "github",
				Repo:  "annaetattoo.github.io",
			},
		}},
	}

	code := p.CodeRemote("annaetattoo", "")
	if code.RepoName("annaetattoo") != "annaetattoo.github.io" {
		t.Fatalf("unexpected code repo name: %q", code.RepoName("annaetattoo"))
	}
	if code.FullName("annaetattoo") != "alcxyz/annaetattoo.github.io" {
		t.Fatalf("unexpected code full name: %q", code.FullName("annaetattoo"))
	}

	social := p.SocialRemote("annaetattoo", "")
	if social.FullName("annaetattoo") != "alcxyz/annaetattoo.github.io" {
		t.Fatalf("unexpected social full name: %q", social.FullName("annaetattoo"))
	}

	defaultRemote := p.CodeRemote("grove", "")
	if defaultRemote.RepoName("grove") != "grove" {
		t.Fatalf("unexpected default repo name: %q", defaultRemote.RepoName("grove"))
	}
}

func TestProfileGroupRemoteResolution(t *testing.T) {
	p := Profile{
		Name:        "alcxyz",
		Owner:       "alcxyz",
		Forge:       "forgejo",
		InstanceURL: "https://git.alc.xyz",
		Groups: []Group{
			{
				Name:      "forks",
				MatchPath: "/home/user/src/forks",
				Social: Remote{
					Owner: "alcxyz",
					Forge: "github",
				},
				CI: Remote{
					Owner: "alcxyz",
					Forge: "github",
				},
			},
		},
	}

	social := p.SocialRemote("frappe_docker", "/home/user/src/forks/frappe_docker")
	if social.Owner != "alcxyz" || social.EffectiveForge() != "github" {
		t.Fatalf("unexpected group social remote: %+v", social)
	}

	ci := p.CIRemote("frappe_docker", "/home/user/src/forks/frappe_docker")
	if ci.Owner != "alcxyz" || ci.EffectiveForge() != "github" {
		t.Fatalf("unexpected group ci remote: %+v", ci)
	}

	code := p.CodeRemote("frappe_docker", "/home/user/src/forks/frappe_docker")
	if code.Owner != "alcxyz" || code.EffectiveForge() != "forgejo" {
		t.Fatalf("unexpected group code remote: %+v", code)
	}
}

func TestAllRemotesIncludesGroupOverrides(t *testing.T) {
	c := Config{Profiles: []Profile{{
		Name:        "alcxyz",
		Owner:       "alcxyz",
		Forge:       "forgejo",
		InstanceURL: "https://git.alc.xyz",
		TokenFile:   "/tmp/forgejo-token",
		Groups: []Group{{
			Name:      "forks",
			MatchPath: "/home/user/src/forks",
			Social: Remote{
				Owner: "alcxyz",
				Forge: "github",
			},
			CI: Remote{
				Owner: "alcxyz",
				Forge: "github",
			},
		}},
	}}}

	seen := map[string]Remote{}
	for _, r := range c.AllRemotes() {
		seen[r.Key()] = r
	}

	groupSocial := mergeRemote(mergeRemote(c.Profiles[0].codeDefaults(), c.Profiles[0].Social), c.Profiles[0].Groups[0].Social)
	if _, ok := seen[groupSocial.Key()]; !ok {
		t.Fatalf("group social remote was not included in AllRemotes: %+v", groupSocial)
	}

	groupCI := mergeRemote(mergeRemote(c.Profiles[0].codeDefaults(), c.Profiles[0].CI), c.Profiles[0].Groups[0].CI)
	if _, ok := seen[groupCI.Key()]; !ok {
		t.Fatalf("group ci remote was not included in AllRemotes: %+v", groupCI)
	}
}

func TestMergeRemoteClearsForgeSpecificFieldsWhenForgeChanges(t *testing.T) {
	base := Remote{
		Owner:       "alcxyz",
		Forge:       "forgejo",
		InstanceURL: "https://git.alc.xyz",
		Project:     "Core",
		TokenFile:   "/tmp/forgejo-token",
		AuthMode:    "gh",
		CloneProto:  "ssh",
		SSHHost:     "ssh-git.alc.xyz",
	}

	got := mergeRemote(base, Remote{Forge: "github"})
	if got.EffectiveForge() != "github" {
		t.Fatalf("expected github remote, got %+v", got)
	}
	if got.InstanceURL != "" || got.Project != "" || got.TokenFile != "" || got.AuthMode != "" || got.CloneProto != "" || got.SSHHost != "" {
		t.Fatalf("forge-specific fields should be cleared when forge changes: %+v", got)
	}
}

func TestMatchPathKeepsTrailingSeparator(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	t.Setenv("HOME", root)
	for matchPath, want := range map[string]string{
		"~/repos/":  root + "/repos/",
		"~/repos":   root + "/repos",
		"~/":        root + "/",
		"repos/":    root + "/repos/",
		"./repos/a": root + "/repos/a",
		"/srv/":     "/srv/",
		"":          "",
	} {
		cfg := Config{Profiles: []Profile{{Name: "p", Groups: []Group{{Name: "g", MatchPath: matchPath}}}}}
		normaliseProfiles(&cfg, false)
		p := cfg.Profiles[0]
		if got := p.Groups[0].MatchPath; got != want {
			t.Errorf("match_path %q = %q, want %q", matchPath, got, want)
		}
		if matchPath == "~/repos/" && p.GroupFor("app", root+"/repos-private/app") == "g" {
			t.Errorf("match_path %q matches a sibling directory", matchPath)
		}
	}
}

func TestMergeRemoteClearsSSHHostWhenInstanceChanges(t *testing.T) {
	base := Remote{Forge: "forgejo", InstanceURL: "https://one.example", CloneProto: "ssh", SSHHost: "ssh.one.example"}
	if got := mergeRemote(base, Remote{InstanceURL: "https://two.example"}); got.SSHHost != "" || got.CloneProto != "ssh" {
		t.Errorf("other instance: %+v", got)
	}
	if got := mergeRemote(base, Remote{InstanceURL: "https://two.example", SSHHost: "ssh.two.example"}); got.SSHHost != "ssh.two.example" {
		t.Errorf("other instance with its own ssh_host: %+v", got)
	}
	if got := mergeRemote(base, Remote{InstanceURL: "https://one.example/"}); got.SSHHost != "ssh.one.example" {
		t.Errorf("same instance: %+v", got)
	}
}

func TestProfileAzureDevOpsProjectResolution(t *testing.T) {
	p := Profile{
		Name:    "work",
		Owner:   "acme",
		Forge:   "azuredevops",
		Project: "Core",
		Repos: []RepoOverride{{
			Name: "service-api",
			Social: Remote{
				Project: "Platform",
			},
		}},
	}

	code := p.CodeRemote("service-api", "")
	if code.Project != "Core" {
		t.Fatalf("unexpected code project: %+v", code)
	}
	social := p.SocialRemote("service-api", "")
	if social.Project != "Platform" {
		t.Fatalf("unexpected social project override: %+v", social)
	}
}

func TestNormaliseProfilesExpandsRemoteTokenFiles(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	cfg := Config{Profiles: []Profile{{
		Name:         "test",
		Owner:        "alcxyz",
		TokenFile:    "~/.tokens/code",
		RepoPaths:    []string{"~/src/apps/grove"},
		ExcludePaths: []string{"~/src/tools/dms-plugins"},
		Social: Remote{
			TokenFile: "~/.tokens/social",
		},
		CI: Remote{
			TokenFile: "~/.tokens/ci",
		},
		Groups: []Group{{
			Name: "forks",
			Code: Remote{
				TokenFile: "~/.tokens/group-code",
			},
			Social: Remote{
				TokenFile: "~/.tokens/group-social",
			},
			CI: Remote{
				TokenFile: "~/.tokens/group-ci",
			},
		}},
		Repos: []RepoOverride{{
			Name: "grove",
			Code: Remote{
				TokenFile: "~/.tokens/repo-code",
			},
			Social: Remote{
				TokenFile: "~/.tokens/repo-social",
			},
			CI: Remote{
				TokenFile: "~/.tokens/repo-ci",
			},
		}},
	}}}

	normaliseProfiles(&cfg, false)

	profile := cfg.Profiles[0]
	checks := map[string]string{
		"profile":      profile.TokenFile,
		"social":       profile.Social.TokenFile,
		"ci":           profile.CI.TokenFile,
		"group-code":   profile.Groups[0].Code.TokenFile,
		"group-social": profile.Groups[0].Social.TokenFile,
		"group-ci":     profile.Groups[0].CI.TokenFile,
		"repo-code":    profile.Repos[0].Code.TokenFile,
		"repo-social":  profile.Repos[0].Social.TokenFile,
		"repo-ci":      profile.Repos[0].CI.TokenFile,
		"repo-path":    profile.RepoPaths[0],
		"exclude-path": profile.ExcludePaths[0],
	}
	for name, got := range checks {
		if !strings.HasPrefix(got, home) {
			t.Fatalf("%s token_file was not expanded: %q", name, got)
		}
	}
}

// ── Load — legacy migration ───────────────────────────────────────────────

func TestLoad_LegacyFlatConfig(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "config.yaml")
	err := os.WriteFile(p, []byte(`
base_path: /tmp/repos
org: my-org
prefixes:
  - svc-
  - infra-
`), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", dir)
	// Write to the right path
	xdgPath := filepath.Join(dir, "grove", "config.yaml")
	if err := os.MkdirAll(filepath.Dir(xdgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(xdgPath, []byte(`
base_path: /tmp/repos
org: my-org
prefixes:
  - svc-
  - infra-
`), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, warnings, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 0 {
		t.Errorf("unexpected warnings: %v", warnings)
	}
	if len(cfg.Profiles) != 1 {
		t.Fatalf("expected 1 synthesised profile, got %d", len(cfg.Profiles))
	}
	if cfg.Profiles[0].Owner != "my-org" {
		t.Errorf("expected owner my-org, got %q", cfg.Profiles[0].Owner)
	}
	if len(cfg.Profiles[0].Prefixes) != 2 {
		t.Errorf("expected 2 prefixes, got %d", len(cfg.Profiles[0].Prefixes))
	}
}

func TestLoad_MultiProfileConfig(t *testing.T) {
	dir := t.TempDir()
	xdgPath := filepath.Join(dir, "grove", "config.yaml")
	if err := os.MkdirAll(filepath.Dir(xdgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(xdgPath, []byte(`
profiles:
  - name: Personal
    owner: alice
    base_paths:
      - /home/alice/repos
    prefixes: []
  - name: Work
    owner: acme-corp
    base_paths:
      - /home/alice/work
    prefixes:
      - svc-
`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", dir)

	cfg, warnings, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 0 {
		t.Errorf("unexpected warnings: %v", warnings)
	}
	if len(cfg.Profiles) != 2 {
		t.Fatalf("expected 2 profiles, got %d", len(cfg.Profiles))
	}
	if cfg.Profiles[0].Name != "Personal" {
		t.Errorf("expected first profile named Personal, got %q", cfg.Profiles[0].Name)
	}
	if cfg.Profiles[1].Owner != "acme-corp" {
		t.Errorf("expected second profile owner acme-corp, got %q", cfg.Profiles[1].Owner)
	}
}

// ── ResolveGroups ─────────────────────────────────────────────────────────

func TestResolveGroups_ExplicitGroups(t *testing.T) {
	p := Profile{
		Groups: []Group{
			{Name: "A", Match: "a-"},
			{Name: "B", Match: "b-"},
		},
	}
	groups := p.ResolveGroups()
	if len(groups) != 2 {
		t.Fatalf("expected 2 groups, got %d", len(groups))
	}
	if groups[0].Name != "A" || groups[1].Name != "B" {
		t.Errorf("unexpected group names: %v", groups)
	}
}

func TestResolveGroups_DerivedFromPrefixes(t *testing.T) {
	p := Profile{Prefixes: []string{"svc-", "infra-"}}
	groups := p.ResolveGroups()
	if len(groups) != 2 {
		t.Fatalf("expected 2 groups, got %d", len(groups))
	}
	if groups[0].Name != "svc" {
		t.Errorf("expected svc, got %q", groups[0].Name)
	}
	if groups[1].Name != "infra" {
		t.Errorf("expected infra, got %q", groups[1].Name)
	}
}

func TestResolveGroups_EmptyProfile(t *testing.T) {
	p := Profile{}
	groups := p.ResolveGroups()
	if len(groups) != 0 {
		t.Errorf("expected 0 groups for empty profile, got %d", len(groups))
	}
}

func writeXDGConfig(t *testing.T, content string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "grove", "config.yaml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HOME", dir) // can hold a legacy config
	t.Setenv("USERPROFILE", dir)
}

func TestLoad_InvalidYAMLReturnsError(t *testing.T) {
	writeXDGConfig(t, "profiles:\n  - name: x\n   owner: bad-indent\n")
	if _, _, err := Load(); err == nil {
		t.Fatal("expected parse error for malformed YAML")
	}
}

func TestLoad_UnknownKeysWarn(t *testing.T) {
	writeXDGConfig(t, `
profiles:
  - name: Work
    owner: acme
    token-file: ~/token
`)
	cfg, warnings, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Profiles[0].Owner != "acme" {
		t.Errorf("owner = %q, want acme", cfg.Profiles[0].Owner)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "token-file") {
		t.Errorf("warnings = %v, want one mentioning token-file", warnings)
	}
}

// Without an owner grove contacts no forge. It must not guess one: the names of the
// repos it finds would go there.
func TestLoadWithoutOwnerContactsNoForge(t *testing.T) {
	for _, content := range []string{"", "refresh_secs: 60\n", "base_paths: [/src]\n"} {
		writeXDGConfig(t, content)
		if cfg, _, err := Load(); err != nil || len(cfg.Profiles) != 1 || cfg.Profiles[0].Owner != "" {
			t.Errorf("config %q: profiles = %+v, %v; want one without an owner", content, cfg.Profiles, err)
		}
	}
	if err := os.Remove(ConfigPath()); err != nil {
		t.Fatal(err)
	}
	if cfg, _, err := Load(); err != nil || len(cfg.Profiles) != 1 || cfg.Profiles[0].Owner != "" {
		t.Errorf("no config: profiles = %+v, %v; want one without an owner", cfg.Profiles, err)
	}
}

// Repos are matched to their profile by name. With one name for two profiles, the
// repos of one would be looked up with the owner of the other.
func TestLoadMakesProfileNamesUnique(t *testing.T) {
	writeXDGConfig(t, `profiles:
  - {name: Work, owner: acme}
  - {name: Work}
  - {name: Work (2)}
  - {name: profile 5}
  - {}
`)
	cfg, warnings, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, p := range cfg.Profiles {
		names = append(names, p.Name)
	}
	if want := []string{"Work", "Work (3)", "Work (2)", "profile 5", "profile 5 (2)"}; !slices.Equal(names, want) {
		t.Errorf("names = %q, want %q", names, want)
	}
	if len(warnings) != 2 || !strings.Contains(warnings[0], "Work (3)") {
		t.Errorf("warnings = %q, want one for each renamed profile", warnings)
	}
}

func TestLoad_EmptyFileUsesDefaults(t *testing.T) {
	writeXDGConfig(t, "")
	cfg, warnings, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 0 {
		t.Errorf("unexpected warnings: %v", warnings)
	}
	if len(cfg.Profiles) != 1 || !slices.Equal(cfg.Profiles[0].Prefixes, Default.Prefixes) {
		t.Errorf("expected synthesised default profile, got %+v", cfg.Profiles)
	}
}

func remoteKeys(remotes []Remote) map[string]bool {
	keys := map[string]bool{}
	for _, r := range remotes {
		keys[r.Key()] = true
	}
	return keys
}

func TestPathDependentRemotesCoverMatchPathGroupWithRepoOverride(t *testing.T) {
	p := Profile{
		Name:  "p",
		Owner: "alice",
		Groups: []Group{{
			Name:      "x",
			MatchPath: "/src/x",
			Code:      Remote{Forge: "forgejo", InstanceURL: "https://forge.example"},
			CI:        Remote{Owner: "ci-org"},
		}},
		Repos: []RepoOverride{{Name: "r", Code: Remote{Owner: "bob"}, CI: Remote{Repo: "r-ci"}}},
	}
	c := Config{Profiles: []Profile{p}}
	keys := remoteKeys(append(c.AllRemotes(), c.PathDependentRemotes()...))
	for _, path := range []string{"/src/x/r", "/elsewhere/r"} {
		for _, want := range []Remote{
			p.CodeRemote("r", path),
			p.SocialRemote("r", path),
			p.CIRemote("r", path),
		} {
			if !keys[want.Key()] {
				t.Errorf("runtime remote %+v for %s has no provider", want, path)
			}
		}
	}
	definite := remoteKeys(c.AllRemotes())
	if definite[p.CodeRemote("r", "/src/x/r").Key()] {
		t.Error("match_path combination should be path-dependent, not definite")
	}
}

func TestAllRemotesSkipsImpossibleOverrideCombinations(t *testing.T) {
	// The tools override never matches the gh- group, so combining them would
	// switch to GitHub and drop the Forgejo instance_url.
	p := Profile{
		Name:        "p",
		Owner:       "alice",
		Forge:       "forgejo",
		InstanceURL: "https://forge.example",
		Groups:      []Group{{Name: "gh", Match: "gh-", Code: Remote{Forge: "github"}}},
		Repos:       []RepoOverride{{Name: "tools", Social: Remote{Forge: "forgejo", Owner: "other"}}},
	}
	c := Config{Profiles: []Profile{p}}
	for _, r := range append(c.AllRemotes(), c.PathDependentRemotes()...) {
		if r.EffectiveForge() == "forgejo" && r.InstanceURL == "" {
			t.Errorf("enumerated impossible remote without instance_url: %+v", r)
		}
	}
	if !remoteKeys(c.AllRemotes())[p.SocialRemote("tools", "/src/tools").Key()] {
		t.Error("runtime social remote for tools missing from AllRemotes")
	}
}

func TestAllRemotesAppliesNameMatchedGroupToOverride(t *testing.T) {
	// svc-api always lands in the svc- group, which supplies the instance URL.
	p := Profile{
		Name:   "p",
		Owner:  "alice",
		Groups: []Group{{Name: "svc", Match: "svc-", Code: Remote{Forge: "forgejo", InstanceURL: "https://forge.example"}}},
		Repos:  []RepoOverride{{Name: "svc-api", Code: Remote{Forge: "forgejo", Owner: "bob"}}},
	}
	c := Config{Profiles: []Profile{p}}
	for _, r := range append(c.AllRemotes(), c.PathDependentRemotes()...) {
		if r.EffectiveForge() == "forgejo" && r.InstanceURL == "" {
			t.Errorf("enumerated impossible remote without instance_url: %+v", r)
		}
	}
	if !remoteKeys(c.AllRemotes())[p.CodeRemote("svc-api", "/src/svc-api").Key()] {
		t.Error("runtime code remote for svc-api missing from AllRemotes")
	}
}

func TestConfigPathKeepsInaccessibleXDGConfig(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	xdg := filepath.Join(home, "xdg")
	t.Setenv("XDG_CONFIG_HOME", xdg)
	groveDir := filepath.Join(xdg, "grove")
	if err := os.MkdirAll(groveDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(groveDir, "config.yaml"), []byte("profiles: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".grove.yaml"), []byte("profiles: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(groveDir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(groveDir, 0o755) })

	want := filepath.Join(groveDir, "config.yaml")
	if got := ConfigPath(); got != want {
		t.Fatalf("ConfigPath() = %q, want %q instead of the legacy file", got, want)
	}
	if _, _, err := Load(); err == nil {
		t.Fatal("Load() should report the inaccessible XDG config")
	}
}

func TestConfigPathKeepsInaccessibleLegacyConfig(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	root := t.TempDir()
	home := filepath.Join(root, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "xdg"))
	if err := os.WriteFile(filepath.Join(home, ".grove.yaml"), []byte("profiles: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(home, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(home, 0o755) })

	want := filepath.Join(home, ".grove.yaml")
	if got := ConfigPath(); got != want {
		t.Fatalf("ConfigPath() = %q, want the inaccessible legacy file %q", got, want)
	}
	if NeedsBootstrap() {
		t.Error("NeedsBootstrap() should not overwrite an inaccessible legacy config")
	}
	if _, _, err := Load(); err == nil {
		t.Fatal("Load() should report the inaccessible legacy config")
	}
}
