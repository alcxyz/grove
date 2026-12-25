# ADR-001: Path-based group matching

**Status:** Accepted
**Date:** 2026-04-22 (revised 2026-12-25)
**Applies to:** `internal/config/config.go`, `internal/app/navigation.go`, `internal/ui/groups.go`, `internal/clone/`
**History:** [replaced text](archive/ADR-001-path-based-group-matching-history.md)

## Context

Groups in grove config control how repos are visually grouped in the dashboard, and how clone routes repos to directories. The only matching strategy was name-based: `match` checked whether a repo name started with or contained a given substring.

This worked well for orgs with naming conventions (e.g. `service-api`, `platform-web`), but not for personal profiles where repos with unrelated names are organised by filesystem directory (e.g. `~/nix/`, `~/gitops/`, `~/dev/git/user/`). Users had to either accept most repos landing in "other" or adopt artificial naming conventions.

## Decision

Add a `match_path` field to the `Group` config struct. When set, it matches if the repo's absolute filesystem path starts with the configured path. This runs alongside the existing `match` field -- either one matching is sufficient to assign the repo to that group. First matching group wins (existing behaviour preserved).

`GroupFor` accepts both `repoName` and `repoPath`. Every row carries the path of its own checkout, and the `Build*Groups` callbacks (`func(name, path string) string`) pass it on. Rows are never looked up by name: two checkouts can share one, and a lookup would put a row, and the actions on it, under the wrong heading.

`match_path` does not choose where a repo is cloned: `cloneDestFor` uses `match` and `base_path`, since a repo being cloned has no local path yet. Once the destination is known, `match_path` applies to it, so clone resolves the same group and code remote as the TUI does for the finished checkout.

## Alternatives Considered

**Make `match` a general pattern language (globs, regex, `path:` prefix).** Rejected because it overloads one field with multiple semantics and makes the config harder to read. A dedicated `match_path` field is explicit and self-documenting.

**Look the path up by repo name in the navigation layer.** Used at first, because it left the `Build*Groups` signatures unchanged. Replaced because repos that share a name got each other's group.

## Consequences

- Users can group repos by directory without relying on naming conventions.
- `match` and `match_path` can coexist on the same group (OR semantics).
- `match_path` also selects a group's remotes, for clone as well as in the TUI. It does not select a clone destination.
