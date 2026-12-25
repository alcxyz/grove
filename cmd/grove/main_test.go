package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/alcxyz/grove/internal/config"
)

func TestResolveBasePathsNeverReplacesMissingPaths(t *testing.T) {
	cwd := t.TempDir()
	t.Chdir(cwd)
	existing := t.TempDir()
	missing := filepath.Join(cwd, "missing")

	profiles := []config.Profile{
		{Name: "missing", BasePaths: []string{missing, ""}},
		{Name: "partly", BasePaths: []string{missing, existing}},
		{Name: "repos-only", RepoPaths: []string{existing}},
		{Name: "unset"},
	}
	warnings := resolveBasePaths(profiles)

	for i, want := range [][]string{nil, {existing}, nil, {cwd}} {
		if got := profiles[i].BasePaths; !slices.Equal(got, want) {
			t.Errorf("profile %s scans %q, want %q", profiles[i].Name, got, want)
		}
	}
	if len(warnings) != 2 || !strings.Contains(warnings[0], "profile missing: ") || !strings.HasSuffix(warnings[0], missing+`, ""`) {
		t.Errorf("warnings = %q, want one for each profile that names its skipped paths", warnings)
	}
}

// The first start writes the example config and uses it right away. It must not
// scan directories that may exist. Repos can still be found there, for example in
// directories given as arguments, so it must not ask a forge about them either.
func TestExampleConfigScansOnlyPlaceholders(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // the home directory on Windows
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	if _, err := config.BootstrapXDG(exampleConfig); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(config.ConfigPath()); err != nil {
		t.Fatal(err)
	}
	cfg, warnings, err := config.Load()
	if err != nil || len(warnings) != 0 || len(cfg.Profiles) == 0 {
		t.Fatalf("Load = %d profiles, warnings %q, error %v", len(cfg.Profiles), warnings, err)
	}
	for _, remote := range append(cfg.AllRemotes(), cfg.PathDependentRemotes()...) {
		if remote.Owner != "" {
			t.Errorf("the example config looks up repos of %q on %s", remote.Owner, remote.EffectiveForge())
		}
	}
	placeholder := filepath.Join(home, "path", "to") + string(filepath.Separator)
	for _, p := range cfg.Profiles {
		if len(p.BasePaths) == 0 {
			t.Errorf("profile %s has no base paths, so it scans the working directory", p.Name)
		}
		for _, path := range append(append([]string{}, p.BasePaths...), p.RepoPaths...) {
			if !strings.HasPrefix(path, placeholder) {
				t.Errorf("profile %s scans %s, want a path under %s", p.Name, path, placeholder)
			}
		}
	}
}
