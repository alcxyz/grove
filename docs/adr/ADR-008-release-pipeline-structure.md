# ADR-008: Release pipeline structure

**Status:** Accepted
**Date:** 2026-04-29 (revised 2026-09-23, 2026-10-21, 2026-12-25)
**Applies to:** `.github/workflows/ci.yml`, `.goreleaser.yaml`, `flake.nix`

## Context

All Go TUI projects (grove, canopy, paperflow) share the same release toolchain: GoReleaser for binaries + Homebrew + AUR, and a Nix flake for NixOS/home-manager consumers. The Nix flake uses `buildGoModule` which requires a `vendorHash` — a SHA256 of the Go module dependencies. This hash changes whenever `go.mod`/`go.sum` change and must be updated manually, which broke the Nix build after the v0.8.0 release.

A monolithic release job also meant that a Nix build failure could block or complicate the binary release, and vice versa.

## Decision

The CI pipeline is structured as four jobs:

1. **Promotion policy** — allows pull requests to `main` only from this
   repository's `dev` branch, with a new plain-semver `VERSION` that does not
   already have a tag. Development pull requests are unaffected.
2. **Check** — runs on pushes to `dev` and `main`, and on pull requests to
   either branch. It builds, vets, checks formatting, lints, and runs tests with
   the race detector.
3. **Release** — runs after Promotion policy and Check pass, on pull requests
   (snapshot only) and on `main` pushes (auto-tag + GoReleaser). It produces
   binaries, a GitHub Release, a Homebrew tap update, and an AUR package.
4. **Nix** — runs after Release succeeds on pull requests and `main` pushes. It
   verifies the Nix package without changing protected branches. A stale
   `vendorHash` must be corrected on `dev` before promotion.

Grove, canopy, and paperflow share the Check, Release, and Nix structure.
Grove also requires its promotion policy because `dev` is its explicit
development branch and `main` is release-only. The `release.yml` fallback
workflow (triggered by manual tag push) is removed; `ci.yml` handles everything.

The release publishes Homebrew as a cask (`homebrew_casks`) in
`alcxyz/homebrew-tap`, with macOS and Linux builds and a post-install
hook that clears the macOS quarantine flag because the binaries are unsigned.
The release job mints a short-lived tap token from the `alcxyz-release-tap`
GitHub App, which can only write that repository's contents, instead of reading
a long-lived personal access token. The AUR package uses the shared `AUR_KEY`
secret. The other released Go applications follow the same channel setup.

`scripts/plan-release.sh` decides whether a `main` run publishes. A new version
is tagged and published. When the version's tag is already on the same commit
but its GitHub Release is not public, a rerun deletes the workflow's own
leftover draft and publishes that version. GoReleaser publishes the release only
after every upload has finished, so this replaces nothing public. A rerun uses
the original commit, so a fix that needs a new commit also needs the next patch
version. Once the release is public its files never change: if the Homebrew cask
or AUR package lacks the version, the run fails and the next patch version is
released instead. A version older than the newest release tag is never
published. The tag is never moved. Release jobs on `main` run one at a time, so
a rerun cannot overtake a newer version.

ADR-011 identifies GitHub as Grove's integration authority. The `main` push
auto-tag flow therefore runs against the same protected history that passed the
promotion checks.

## Alternatives Considered

**Monolithic release job with inline Nix step**: simpler YAML, but Nix
installation adds about a minute to the release job even when the hash has not
changed. Rejected so Nix validation remains independently visible while branch
protection can still require it before promotion.

**Completing a public release under the same tag**: rerunning GoReleaser
rebuilds the archives with different checksums, so it fails on the files already
uploaded unless it is allowed to replace them. Publishing only the missing
packages from the original archives would need custom steps that only a real
release can fully test. Rejected for a new patch version.

**Homebrew formulas (`brews`)**: GoReleaser deprecated its generated binary
formulas in favour of casks, and `goreleaser check` rejects them. Rejected for
the supported cask path, at the cost of the quarantine hook and a one-time
`tap_migrations.json` move for existing formula users.

**Per-repository tap tokens**: each app held a personal access token with write
access beyond the tap. Rejected for one App scoped to the tap's contents.

**Committed vendor/ directory with `vendorHash = null`**: eliminates the hash problem entirely, but adds significant repo bloat for projects with many transitive dependencies. Rejected for cleanliness.

**gomod2nix**: generates a `gomod2nix.toml` mapping file instead of a single hash. More precise but adds a flake input dependency and changes the build mechanism from `buildGoModule` to `buildGoApplication`. Rejected as overkill for single-binary projects.

**Pre-commit hook to update vendorHash**: requires Nix installed on developer machines and runs on every commit. Rejected as too invasive for contributors without Nix.

## Consequences

- Nix consumers receive releases whose `vendorHash` was validated before the
  promotion merged.
- The shared Check, Release, and Nix job names reduce maintenance across the Go
  projects while Grove's promotion policy enforces its branch contract.
- CI requires the `DeterminateSystems/nix-installer-action` in the Nix job, adding ~30s of setup time.
- A Nix failure blocks a promotion before release. The post-merge run verifies
  the exact released commit without trying to push through branch protection.
- A failed release stays visible until a rerun completes it or a later version
  replaces it. It costs a version number once its GitHub Release is public or when
  the fix needs a new commit.
- `main` cannot accept a feature branch or an unchanged/reused release version
  when its required protection checks are enabled.
