package clone

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/alcxyz/grove/internal/config"
	"github.com/alcxyz/grove/internal/forge"
)

type providerFactory func(forge.ProviderConfig) (forge.Provider, error)

// Run enumerates the repos on each selected profile's code remotes and clones
// any that are missing locally. names selects profiles; none means all. The
// error reports every listing or clone that failed, after the others have run.
func Run(cfg config.Config, names []string) error {
	return run(cfg, names, forge.NewProvider)
}

func run(cfg config.Config, names []string, newProvider providerFactory) error {
	filter, err := parseProfileFilter(cfg, names)
	if err != nil {
		return err
	}

	ran := false
	failed := 0
	for _, profile := range cfg.Profiles {
		if filter != nil && !filter[profile.Name] {
			continue
		}
		sources := cloneSources(profile)
		if len(sources) == 0 || len(profile.BasePaths) == 0 {
			fmt.Fprintf(os.Stderr, "profile %q: missing owner or base_path, skipping\n", profile.Name)
			continue
		}
		ran = true
		fmt.Printf("Profile %q\n", profile.Name)
		for _, source := range sources {
			failed += cloneSource(profile, source, newProvider)
		}
	}

	if !ran {
		return errors.New("no matching profiles with owner and base_path configured")
	}
	if failed > 0 {
		return fmt.Errorf("clone incomplete: %d failed", failed)
	}
	return nil
}

// cloneSources returns the distinct places to list repos from: the profile's
// code remote and those its groups and repo overrides select.
func cloneSources(profile config.Profile) []config.Remote {
	if len(profile.BasePaths) == 0 {
		return nil
	}
	seen := map[string]bool{}
	var sources []config.Remote
	add := func(remote config.Remote) {
		source := listingSource(remote)
		if source.Owner == "" || seen[source.Key()] {
			return
		}
		seen[source.Key()] = true
		sources = append(sources, source)
	}
	add(profile.CodeRemote("", ""))
	for _, group := range profile.ResolveGroups() {
		// A match_path group applies only where a clone can end up under it.
		if group.Match != "" || cloneCanLandIn(profile, group.MatchPath) {
			add(profile.GroupCodeRemote(group))
		}
	}
	for _, override := range profile.Repos {
		add(codeRemoteFor(profile, override.Name))
	}
	return sources
}

// cloneCanLandIn reports whether a repo cloned to one of the profile's
// destinations can match a match_path, which is a plain path prefix.
func cloneCanLandIn(profile config.Profile, matchPath string) bool {
	if matchPath == "" {
		return false
	}
	dests := []string{profile.BasePaths[0]}
	for _, g := range profile.Groups {
		if receivesClones(g) {
			dests = append(dests, g.BasePath)
		}
	}
	for _, dest := range dests {
		dir := filepath.Clean(dest) + string(os.PathSeparator)
		if strings.HasPrefix(dir, matchPath) {
			return true
		}
		// The prefix can also reach into the repo's own directory name.
		if rest, ok := strings.CutPrefix(matchPath, dir); ok && !strings.ContainsRune(rest, os.PathSeparator) {
			return true
		}
	}
	return false
}

// listingSource reduces a remote to the fields that decide which repos it
// lists, leaving out the repo name and clone transport.
func listingSource(remote config.Remote) config.Remote {
	remote.Repo = ""
	remote.CloneProto = ""
	remote.SSHHost = ""
	return remote
}

// codeRemoteFor resolves the code remote of a local repo name at the path it
// is cloned to, so it matches what the TUI resolves for the finished checkout.
func codeRemoteFor(profile config.Profile, localName string) config.Remote {
	return profile.CodeRemote(localName, filepath.Join(cloneDestFor(profile, localName), localName))
}

// target is one repo to have locally, under its local name.
type target struct {
	name   string
	remote config.Remote
}

// targetsFrom maps the repo names listed by source to local repos. A repo is
// left out when the profile resolves its local name to another remote.
func targetsFrom(profile config.Profile, source config.Remote, remoteNames []string) []target {
	resolvesHere := func(localName, remoteName string) (config.Remote, bool) {
		remote := codeRemoteFor(profile, localName)
		ok := listingSource(remote).Key() == source.Key() && remote.RepoName(localName) == remoteName
		return remote, ok
	}
	var targets []target
	taken := map[string]bool{}
	for _, remoteName := range remoteNames {
		mapped := false
		for _, override := range profile.Repos {
			remote, ok := resolvesHere(override.Name, remoteName)
			if !ok {
				continue
			}
			mapped = true
			// Two entries can share a name; the first one decides its remote.
			if !taken[override.Name] {
				taken[override.Name] = true
				targets = append(targets, target{name: override.Name, remote: remote})
			}
		}
		if mapped {
			continue
		}
		if remote, ok := resolvesHere(remoteName, remoteName); ok {
			targets = append(targets, target{name: remoteName, remote: remote})
		}
	}
	return targets
}

// unlistedOverrides returns the repos entries that name their own code remote
// on source but are absent from its listing, for example because the
// credentials cannot see them or the name is misspelled.
func unlistedOverrides(profile config.Profile, source config.Remote, remoteNames []string) []target {
	listed := map[string]bool{}
	for _, name := range remoteNames {
		listed[name] = true
	}
	taken := map[string]bool{}
	var missing []target
	for _, override := range profile.Repos {
		if override.Code == (config.Remote{}) || taken[override.Name] {
			continue
		}
		taken[override.Name] = true
		remote := codeRemoteFor(profile, override.Name)
		if listingSource(remote).Key() == source.Key() && !listed[remote.RepoName(override.Name)] {
			missing = append(missing, target{name: override.Name, remote: remote})
		}
	}
	return missing
}

// selected reports whether the profile's prefixes and exclusions keep a repo.
func selected(profile config.Profile, name string) bool {
	path := filepath.Join(cloneDestFor(profile, name), name)
	return hasPrefix(profile.Prefixes, name) && !profile.ExcludesRepo(name, path)
}

func hasPrefix(prefixes []string, name string) bool {
	if len(prefixes) == 0 {
		return true
	}
	for _, prefix := range prefixes {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

func providerConfig(remote config.Remote) forge.ProviderConfig {
	return forge.ProviderConfig{
		Forge:       remote.Forge,
		InstanceURL: remote.InstanceURL,
		Project:     remote.Project,
		TokenFile:   remote.TokenFile,
		AuthMode:    remote.AuthMode,
		CloneProto:  remote.CloneProto,
		SSHHost:     remote.SSHHost,
	}
}

// cloneSource clones the missing repos listed by one source and returns the
// number of failures. A failed listing counts as one, as does each missing repo
// that is configured for this source but not listed.
func cloneSource(profile config.Profile, source config.Remote, newProvider providerFactory) int {
	fmt.Printf("  owner=%s [%s]\n", source.Owner, source.EffectiveForge())

	provider, err := newProvider(providerConfig(source))
	if err != nil {
		fmt.Fprintf(os.Stderr, "  error: %v\n", err)
		return 1
	}
	// Prefixes select local names, which a repo override can map to another
	// remote name, so they are applied after the listing.
	remoteNames, err := provider.ListRepos(source.Owner, nil)
	if err != nil {
		fmt.Fprintf(os.Stderr, "  error: %v\n", err)
		return 1
	}

	matching := 0
	var toClone []target
	for _, t := range targetsFrom(profile, source, remoteNames) {
		if !selected(profile, t.name) {
			continue
		}
		matching++
		if !repoExistsInProfile(profile, t.name) {
			toClone = append(toClone, t)
		}
	}
	fmt.Printf("  %d matching repos\n", matching)

	unlisted := 0
	for _, t := range unlistedOverrides(profile, source, remoteNames) {
		if selected(profile, t.name) && !repoExistsInProfile(profile, t.name) {
			fmt.Fprintf(os.Stderr, "  ✗ %s: %s is not listed by this remote\n", t.name, t.remote.FullName(t.name))
			unlisted++
		}
	}

	alreadyPresent := matching - len(toClone)
	if len(toClone) == 0 {
		fmt.Printf("  all %d repos already present\n", alreadyPresent)
		return unlisted
	}
	fmt.Printf("  %d already present, cloning %d\n", alreadyPresent, len(toClone))

	type cloneResult struct {
		name string
		dest string
		err  error
	}
	results := make(chan cloneResult, len(toClone))
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup

	for _, t := range toClone {
		wg.Add(1)
		go func(t target) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			dest := cloneDestFor(profile, t.name)
			// The clone transport can differ per repo within one source.
			provider, err := newProvider(providerConfig(t.remote))
			if err == nil {
				err = provider.CloneRepo(t.remote.Owner, t.remote.RepoName(t.name), filepath.Join(dest, t.name))
			}
			results <- cloneResult{name: t.name, dest: dest, err: err}
		}(t)
	}
	go func() {
		wg.Wait()
		close(results)
	}()

	var cloned, failed int
	for r := range results {
		if r.err != nil {
			fmt.Printf("  ✗ %s: %v\n", r.name, r.err)
			failed++
		} else {
			fmt.Printf("  ✓ %s  →  %s\n", r.name, r.dest)
			cloned++
		}
	}
	fmt.Printf("  done — cloned: %d, failed: %d\n", cloned, failed)
	return failed + unlisted
}

// parseProfileFilter validates the requested profile names and returns a set,
// or nil when no filter is requested (meaning all profiles).
func parseProfileFilter(cfg config.Config, names []string) (map[string]bool, error) {
	if len(names) == 0 {
		return nil, nil
	}
	known := make(map[string]bool, len(cfg.Profiles))
	for _, p := range cfg.Profiles {
		known[p.Name] = true
	}
	var unknown []string
	for _, n := range names {
		if !known[n] {
			unknown = append(unknown, n)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		var avail []string
		for _, p := range cfg.Profiles {
			avail = append(avail, fmt.Sprintf("%q", p.Name))
		}
		return nil, fmt.Errorf("unknown profile(s): %s\navailable: %s",
			strings.Join(unknown, ", "), strings.Join(avail, ", "))
	}
	filter := make(map[string]bool, len(names))
	for _, n := range names {
		filter[n] = true
	}
	return filter, nil
}

// cloneDestFor returns the destination base directory for a repo. It checks
// groups in order and uses the first one whose match prefix fits the repo name
// and has a base_path set. A group with a base_path but neither match nor
// match_path catches every repo. Groups selected only by match_path are
// skipped: a repo being cloned has no local path to match yet. Falls back to
// profile.BasePaths[0].
func cloneDestFor(profile config.Profile, repoName string) string {
	for _, g := range profile.Groups {
		if !receivesClones(g) {
			continue
		}
		if g.Match == "" || strings.HasPrefix(repoName, g.Match) {
			return g.BasePath
		}
	}
	return profile.BasePaths[0]
}

// receivesClones reports whether clones can be routed to a group's base_path.
func receivesClones(g config.Group) bool {
	return g.BasePath != "" && (g.Match != "" || g.MatchPath == "")
}

// allSearchPaths returns all unique paths to check when deciding whether a
// repo already exists: the profile's base_paths plus any group base_paths.
func allSearchPaths(profile config.Profile) []string {
	seen := make(map[string]bool)
	var paths []string
	for _, p := range profile.BasePaths {
		if profile.ExcludesRepo("", p) {
			continue
		}
		if !seen[p] {
			seen[p] = true
			paths = append(paths, p)
		}
	}
	for _, g := range profile.Groups {
		if g.BasePath != "" && !profile.ExcludesRepo("", g.BasePath) && !seen[g.BasePath] {
			seen[g.BasePath] = true
			paths = append(paths, g.BasePath)
		}
	}
	return paths
}

// repoExistsInAny returns true if a .git directory exists at name/ under any
// of the given base paths.
func repoExistsInAny(basePaths []string, name string) bool {
	for _, base := range basePaths {
		if _, err := os.Stat(filepath.Join(base, name, ".git")); err == nil {
			return true
		}
	}
	return false
}

func repoExistsInProfile(profile config.Profile, name string) bool {
	if repoExistsInAny(allSearchPaths(profile), name) {
		return true
	}
	for _, path := range profile.RepoPaths {
		if filepath.Base(path) == name {
			if _, err := os.Stat(filepath.Join(path, ".git")); err == nil {
				return true
			}
		}
	}
	return false
}
