package main

import (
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
