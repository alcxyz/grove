#!/usr/bin/env bash
# Decide whether the publish job should run GoReleaser for the checked-out
# commit, creating the release tag when needed. Writes publish=true or
# publish=false to $GITHUB_OUTPUT.
#
# GoReleaser uploads to a draft release and publishes it once every file is
# there. A tag on this commit without a published release therefore belongs to
# an interrupted run, and nothing public is replaced by starting it again.
set -euo pipefail

version=$(cat VERSION)
tag="v$version"

plan() {
  echo "$2"
  echo "publish=$1" >> "$GITHUB_OUTPUT"
}

git fetch --quiet --tags origin

# Reruns use their original commit. Publishing an older version now would mark
# it as the latest release and downgrade the Homebrew and AUR packages.
newest=$(git tag --list 'v*' | { grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' || true; } | sort -V | tail -n 1)
if [ -n "$newest" ] && [ "$(printf '%s\n' "$tag" "$newest" | sort -V | tail -n 1)" != "$tag" ]; then
  plan false "$tag is superseded by $newest; not publishing it."
  exit
fi

if ! git rev-parse --quiet --verify "refs/tags/$tag" > /dev/null; then
  git tag "$tag"
  git push origin "refs/tags/$tag"
  plan true "Created tag $tag."
  exit
fi

if [ "$(git rev-parse "refs/tags/$tag^{commit}")" != "$(git rev-parse HEAD)" ]; then
  plan false "$tag was released from another commit; nothing to publish until VERSION changes."
  exit
fi

releases=$(gh api --paginate "repos/$GITHUB_REPOSITORY/releases" \
  --jq ".[] | select(.tag_name == \"$tag\") | \"\(.draft) \(.author.login) \(.id)\"")

if ! grep -q '^false ' <<< "$releases"; then
  # Remove the interrupted run's draft; GoReleaser would leave it behind.
  while read -r _ author id; do
    if [ "$author" = "github-actions[bot]" ]; then
      echo "Deleting unpublished draft $id."
      gh api --method DELETE "repos/$GITHUB_REPOSITORY/releases/$id"
    fi
  done <<< "$releases"
  plan true "$tag has no published release; resuming it."
  exit
fi

# The release is public, so its files must stay as they are. Rebuilt archives
# would not match its checksums, so a missing package update needs a new version.
cask=$(gh api -H "Accept: application/vnd.github.raw" repos/alcxyz/homebrew-tap/contents/Casks/grove.rb |
  sed -n 's/^ *version "\(.*\)"$/\1/p') || cask=unreadable
aur=$(curl -gfsS --retry 3 --max-time 30 "https://aur.archlinux.org/rpc/v5/info?arg[]=grove-tui-bin" |
  jq -r '.results[0].Version // "none"') || aur=unreadable
incomplete=0
if [ "$cask" != "$version" ]; then
  echo "::error::$tag is published, but the Homebrew cask version is ${cask:-none}."
  incomplete=1
fi
if [ "${aur%-*}" != "$version" ]; then
  echo "::error::$tag is published, but the AUR package version is $aur."
  incomplete=1
fi
if [ "$incomplete" = 1 ]; then
  echo "See Incomplete releases in CONTRIBUTING.md."
  exit 1
fi
plan false "$tag is already published everywhere."
