#!/usr/bin/env bash
# Tests plan-release.sh against a local repository with gh and curl stubbed.
set -euo pipefail

script=$(cd "$(dirname "$0")" && pwd)/plan-release.sh
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
failed=0

mkdir "$tmp/bin"
cat > "$tmp/bin/gh" <<'STUB'
#!/usr/bin/env bash
case "$*" in
  *"--method DELETE"*) echo "${*: -1}" >> "$CALLS" ;;
  *homebrew-tap*) [ "$CASK" != error ] || exit 1; printf 'cask "grove" do\n  version "%s"\nend\n' "$CASK" ;;
  *--paginate*) [ "$RELEASES" != error ] || exit 1; printf '%s' "$RELEASES" ;;
  *) echo "unexpected gh $*" >&2; exit 1 ;;
esac
STUB
cat > "$tmp/bin/curl" <<'STUB'
#!/usr/bin/env bash
[ "$AUR" != error ] || exit 22
printf '{"results":[{"Version":"%s"}]}' "$AUR"
STUB
chmod +x "$tmp/bin/gh" "$tmp/bin/curl"

# Ignore the caller's Git configuration, such as tag signing.
export GIT_CONFIG_GLOBAL="$tmp/gitconfig" GIT_CONFIG_SYSTEM=/dev/null
git config --global user.name test
git config --global user.email test@example.invalid

# check NAME TAG RELEASES CASK AUR WANT_STATUS WANT_OUTPUT WANT_DELETED
# TAG says where v1.2.3 points beforehand: none, head or older. NEWER, when set
# in the environment, is another tag that already exists.
check() {
  local name=$1 where=$2 status=0 dir="$tmp/case"
  rm -rf "$dir"
  git init -q --bare "$dir/origin.git"
  git clone -q "$dir/origin.git" "$dir/work" 2> /dev/null
  (
    cd "$dir/work"
    echo 1.2.3 > VERSION
    git add VERSION
    git commit -q -m one
    [ "$where" != older ] || git push -q origin HEAD:refs/tags/v1.2.3
    git commit -q --allow-empty -m two
    [ "$where" != head ] || git push -q origin HEAD:refs/tags/v1.2.3
    [ -z "${NEWER:-}" ] || git push -q origin "HEAD:refs/tags/$NEWER"
    env PATH="$tmp/bin:$PATH" CALLS="$dir/calls" GITHUB_OUTPUT="$dir/output" GITHUB_REPOSITORY=o/r \
      RELEASES="$3" CASK="$4" AUR="$5" bash "$script" > "$dir/log" 2>&1
  ) || status=$?
  touch "$dir/output" "$dir/calls"
  local got want="$6|$7|$8"
  got="$status|$(cat "$dir/output")|$(cat "$dir/calls")"
  if [ "$got" != "$want" ]; then
    printf 'FAIL: %s\n  got  %s\n  want %s\n' "$name" "$got" "$want"
    cat "$dir/log"
    failed=1
  elif [ "$where" = none ] && [ "$7" = publish=true ] && [ "$(git -C "$dir/origin.git" rev-parse v1.2.3)" != "$(git -C "$dir/work" rev-parse HEAD)" ]; then
    echo "FAIL: $name: tag was not pushed for the current commit"
    failed=1
  else
    echo "ok: $name"
  fi
}

bot='github-actions[bot]'
check "new version" none "" - - 0 publish=true ""
check "version already released from an older commit" older "false $bot 1" 1.2.3 1.2.3-1 0 publish=false ""
check "tag pushed, no release" head "" - - 0 publish=true ""
check "interrupted upload" head "true $bot 7" - - 0 publish=true repos/o/r/releases/7
check "someone's own draft is kept" head "true someone 8" - - 0 publish=true ""
check "published everywhere" head "false $bot 1" 1.2.3 1.2.3-1 0 publish=false ""
check "published, with a leftover draft" head "$(printf 'true %s 7\nfalse %s 1' "$bot" "$bot")" 1.2.3 1.2.3-2 0 publish=false ""
check "published, cask stale" head "false $bot 1" 1.2.2 1.2.3-1 1 "" ""
check "published, AUR stale" head "false $bot 1" 1.2.3 1.2.2-1 1 "" ""
check "published, AUR unreadable" head "false $bot 1" 1.2.3 error 1 "" ""
check "published, cask unreadable" head "false $bot 1" error 1.2.3-1 1 "" ""
check "release lookup fails" head error - - 1 "" ""
NEWER=v1.2.2 check "older tags do not matter" none "" - - 0 publish=true ""
NEWER=v1.10.0 check "interrupted, then superseded" head "true $bot 7" 1.10.0 1.10.0-1 0 publish=false ""
NEWER=v1.10.0 check "published, then superseded" head "false $bot 1" 1.10.0 1.10.0-1 0 publish=false ""
NEWER=v1.10.0 check "never tagged, then superseded" none "" 1.10.0 1.10.0-1 0 publish=false ""
exit "$failed"
