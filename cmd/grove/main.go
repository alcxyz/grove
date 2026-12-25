package main

import (
	_ "embed"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/alcxyz/grove/internal/app"
	"github.com/alcxyz/grove/internal/buildinfo"
	"github.com/alcxyz/grove/internal/cache"
	"github.com/alcxyz/grove/internal/clone"
	"github.com/alcxyz/grove/internal/config"
	"github.com/alcxyz/grove/internal/forge"
	"github.com/alcxyz/grove/internal/model"
)

// version is injected at build time via -ldflags "-X main.version=<tag>".
// Falls back to "dev" for local builds.
var version = "dev"

//go:embed config.example.yaml
var exampleConfig []byte

func setupLog() (string, func()) {
	logPath := config.LogPath()
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		return "", func() {}
	}
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return "", func() {}
	}
	log.SetOutput(f)
	log.SetFlags(log.Ldate | log.Ltime | log.Lshortfile)
	return logPath, func() { _ = f.Close() }
}

func newProvider(remote config.Remote) (forge.Provider, error) {
	return forge.NewProvider(forge.ProviderConfig{
		Forge:       remote.Forge,
		InstanceURL: remote.InstanceURL,
		Project:     remote.Project,
		TokenFile:   remote.TokenFile,
		AuthMode:    remote.AuthMode,
		CloneProto:  remote.CloneProto,
		SSHHost:     remote.SSHHost,
	})
}

// fatalf reports a startup error on stderr as well as in the log file, which
// is otherwise the only destination for log output.
func fatalf(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	log.Print(msg)
	fmt.Fprintf(os.Stderr, "grove: %s\n", msg)
	os.Exit(1)
}

func main() {
	logPath, closeLog := setupLog()
	defer closeLog()
	currentVersion := buildinfo.Resolve(version)

	// Help flag — print usage and exit.
	if len(os.Args) > 1 && (os.Args[1] == "-h" || os.Args[1] == "--help" || os.Args[1] == "-help" || os.Args[1] == "help" || os.Args[1] == "h") {
		fmt.Print(`grove — terminal UI for monitoring git forge repositories

Usage:
  grove                     launch the TUI
  grove clone [profile]     clone missing org repos into base_paths
  grove -v, --version       print version, paths, and update status
  grove -h, --help          show this help

Navigation:
  1-7         switch tabs (Dashboard, PRs, CI, Branches, Activity, Issues, Milestones)
  h/l         previous/next tab
  j/k         move cursor down/up
  enter       open detail view
  o           open in browser
  /           text filter
  ?           keybinding reference
  q           quit

Config: ` + config.ConfigPath() + "\n")
		return
	}

	// Version flag — print and exit before any TUI setup.
	if len(os.Args) > 1 && (os.Args[1] == "-v" || os.Args[1] == "--version" || os.Args[1] == "-version" || os.Args[1] == "version" || os.Args[1] == "v") {
		fmt.Printf("grove %s\nconfig: %s\ncache:  %s\nlog:    %s\n",
			currentVersion, config.ConfigPath(), config.CacheDir(), config.LogPath())
		if !app.IsReleaseVersion(currentVersion) {
			fmt.Println("update: skipped (non-release build)")
		} else if latest := app.LatestVersion(currentVersion); latest != "" {
			fmt.Printf("update: %s available\n", latest)
		} else {
			fmt.Println("update: current")
		}
		return
	}

	// First-run bootstrap: write the example config to the XDG path so the
	// user has a real file to edit rather than relying on compiled defaults.
	var bootstrapMsg string
	if config.NeedsBootstrap() {
		if p, err := config.BootstrapXDG(exampleConfig); err != nil {
			log.Printf("bootstrap config: %v", err)
		} else {
			bootstrapMsg = fmt.Sprintf("Created config at %s — edit it to customise.", p)
			log.Printf("bootstrapped config at %s", p)
		}
	}

	cfg, cfgWarnings, err := config.Load()
	if err != nil {
		fatalf("%v", err)
	}

	// clone subcommand: enumerate org repos and clone any that are missing.
	if len(os.Args) > 1 && os.Args[1] == "clone" {
		for _, warning := range cfgWarnings {
			fmt.Fprintf(os.Stderr, "warning: %s\n", warning)
		}
		if err := clone.Run(cfg, os.Args[2:]); err != nil {
			fatalf("%v", err)
		}
		return
	}

	// CLI path args override the first profile's base paths.
	if len(os.Args) > 1 {
		paths := os.Args[1:]
		home, _ := os.UserHomeDir()
		for i, p := range paths {
			if len(p) > 0 && p[0] == '~' {
				paths[i] = filepath.Join(home, p[1:])
			}
		}
		if len(cfg.Profiles) > 0 {
			cfg.Profiles[0].BasePaths = paths
			cfg.Profiles = cfg.Profiles[:1]
		}
	}

	// Resolve all profile paths to absolute and validate.
	// Invalid paths are warned about and skipped rather than being fatal,
	// so that a config used across machines (with different path layouts)
	// doesn't prevent the app from starting.
	for pi := range cfg.Profiles {
		p := &cfg.Profiles[pi]
		if len(p.BasePaths) == 0 {
			abs, _ := filepath.Abs(".")
			p.BasePaths = []string{abs}
		}
		valid := p.BasePaths[:0]
		for _, path := range p.BasePaths {
			abs, err := filepath.Abs(path)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Warning: skipping path %q: %v\n", path, err)
				continue
			}
			info, err := os.Stat(abs)
			if err != nil || !info.IsDir() {
				fmt.Fprintf(os.Stderr, "Warning: skipping %q (not a valid directory)\n", abs)
				continue
			}
			valid = append(valid, abs)
		}
		if len(valid) == 0 {
			abs, _ := filepath.Abs(".")
			fmt.Fprintf(os.Stderr, "Warning: profile %q has no valid paths, falling back to %s\n", p.Name, abs)
			valid = []string{abs}
		}
		p.BasePaths = valid
	}

	var initStatus string
	if len(cfg.Profiles) == 1 {
		if len(cfg.Profiles[0].BasePaths) > 0 {
			initStatus = fmt.Sprintf("Scanning %s...", cfg.Profiles[0].BasePaths[0])
		} else {
			initStatus = "Scanning..."
		}
	} else {
		initStatus = fmt.Sprintf("Scanning %d profiles...", len(cfg.Profiles))
	}
	if bootstrapMsg != "" {
		initStatus = bootstrapMsg
	}

	cacheDir := config.CacheDir()
	cacheKey := cfg.CacheKey()
	depWarnings := append(cfgWarnings, app.DependencyWarnings(cfg)...)
	if len(depWarnings) > 0 && bootstrapMsg == "" {
		initStatus = fmt.Sprintf("%d startup warning(s)", len(depWarnings))
	}

	// Pre-load cached data so the app opens instantly with last-known state.
	var initPRs []model.PR
	var initPRsAt time.Time
	var initBranches []model.BranchInfo
	var initBranchesAt time.Time
	var initActivity []model.Commit
	var initActivityAt time.Time
	var initRuns []model.WorkflowRun
	var initRunsAt time.Time
	var initIssues []model.Issue
	var initIssuesAt time.Time
	var initMilestones []model.Milestone
	var initMilestonesAt time.Time

	if prs, at, err := cache.LoadPRs(cacheDir, cacheKey); err == nil {
		initPRs, initPRsAt = prs, at
	}
	if branches, at, err := cache.LoadBranches(cacheDir, cacheKey); err == nil {
		initBranches, initBranchesAt = branches, at
	}
	if activity, at, err := cache.LoadActivity(cacheDir, cacheKey); err == nil {
		initActivity, initActivityAt = activity, at
	}
	if runs, at, err := cache.LoadRuns(cacheDir, cacheKey); err == nil {
		initRuns, initRunsAt = runs, at
	}
	if issues, at, err := cache.LoadIssues(cacheDir, cacheKey); err == nil {
		initIssues, initIssuesAt = issues, at
	}
	if milestones, at, err := cache.LoadMilestones(cacheDir, cacheKey); err == nil {
		initMilestones, initMilestonesAt = milestones, at
	}

	// Restore last active profile from persisted state.
	initProfile := 0
	if st, err := cache.LoadState(cacheDir); err == nil {
		if st.ActiveProfile >= -1 && st.ActiveProfile < len(cfg.Profiles) {
			initProfile = st.ActiveProfile
		}
	}

	providers := make(map[string]forge.Provider)
	for _, remote := range cfg.AllRemotes() {
		prov, err := newProvider(remote)
		if err != nil {
			fatalf("remote %q/%q: %v", remote.Owner, remote.EffectiveForge(), err)
		}
		providers[remote.Key()] = prov
	}
	// Remotes that only arise for repos under a match_path may never be used,
	// so a misconfiguration there is reported per repo instead of at startup.
	for _, remote := range cfg.PathDependentRemotes() {
		if _, ok := providers[remote.Key()]; ok {
			continue
		}
		prov, err := newProvider(remote)
		if err != nil {
			prov = forge.Unavailable(err)
		}
		providers[remote.Key()] = prov
	}

	m := app.New(app.Options{
		Cfg:                cfg,
		Version:            currentVersion,
		StatusMsg:          initStatus,
		LogPath:            logPath,
		CacheDir:           cacheDir,
		CacheKey:           cacheKey,
		PRs:                initPRs,
		PRsLoadedAt:        initPRsAt,
		Branches:           initBranches,
		BranchesLoadedAt:   initBranchesAt,
		Activity:           initActivity,
		ActivityLoadedAt:   initActivityAt,
		Runs:               initRuns,
		RunsLoadedAt:       initRunsAt,
		Issues:             initIssues,
		IssuesLoadedAt:     initIssuesAt,
		Milestones:         initMilestones,
		MilestonesLoadedAt: initMilestonesAt,
		ActiveProfile:      initProfile,
		Providers:          providers,
		DepWarnings:        depWarnings,
	})

	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion())
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}
