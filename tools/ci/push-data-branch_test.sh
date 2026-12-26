#!/usr/bin/env bash
# Tests tools/ci/push-data-branch.sh against a local bare repository (no network).
# Usage: tools/ci/push-data-branch_test.sh
set -uo pipefail

script="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/push-data-branch.sh"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
export GIT_CONFIG_GLOBAL="$work/gitconfig" GIT_CONFIG_SYSTEM=/dev/null
git config --global user.name t
git config --global user.email t@example.com
git config --global init.defaultBranch main
failures=0

fail() { failures=$((failures + 1)); echo "FAIL: $*"; }

# setup: a bare remote whose main refuses pushes, with a `data` branch holding rows.txt, and a shallow clone (as in CI).
setup() {
  rm -rf "$work/remote.git" "$work/seed" "$work/ci" "$work/other"
  git init -q "$work/seed"
  (cd "$work/seed" && echo code >code.txt && git add . && git commit -qm code &&
    git switch -q --orphan data && echo row0 >rows.txt && git add . && git commit -qm rows)
  git clone -q --bare "$work/seed" "$work/remote.git"
  git -C "$work/remote.git" symbolic-ref HEAD refs/heads/main
  hook 'refs/heads/main'
  git clone -q --depth 1 "file://$work/remote.git" "$work/ci"
}
# hook <ref>: the remote refuses pushes to <ref>, and counts them.
hook() {
  # shellcheck disable=SC2016  # expanded by the hook
  printf '#!/bin/sh\nwhile read -r _ _ ref; do if [ "$ref" = %s ]; then echo x >>%s; echo GH006 >&2; exit 1; fi; done\n' \
    "$1" "$work/refused" >"$work/remote.git/hooks/pre-receive"
  chmod +x "$work/remote.git/hooks/pre-receive"
  : >"$work/refused"
}
rows() { git -C "$work/remote.git" show data:rows.txt | tr '\n' ' '; }
main_sha() { git -C "$work/remote.git" rev-parse main; }
# run <args...>: runs the script in the CI clone; sets out and rc.
run() { out="$(cd "$work/ci" && "$script" "$@" 2>&1)"; rc=$?; }
expect() { # <description> <want rc> <want rows> <want output substring>
  [ "$rc" -eq "$2" ] || fail "$1: exit $rc, want $2: $out"
  [ "$(rows)" = "$3" ] || fail "$1: rows are '$(rows)', want '$3'"
  [[ "$out" == *"$4"* ]] || fail "$1: output lacks '$4': $out"
  [ "$(main_sha)" = "$main_before" ] || fail "$1: main moved"
  [ "$(git -C "$work/ci" worktree list | wc -l)" -eq 1 ] || fail "$1: worktree left behind"
}
# shellcheck disable=SC2016  # expanded by the inner shell
append='grep -qx row1 "$DATA_DIR/rows.txt" || echo row1 >>"$DATA_DIR/rows.txt"'

setup; main_before=$(main_sha)
run data "add row1" -- bash -c "$append"
expect "a row is appended" 0 "row0 row1 " ""
run data "add row1" -- bash -c "$append"
expect "an unchanged file makes no commit" 0 "row0 row1 " "nothing new"

setup; main_before=$(main_sha)
# The command's first run also pushes a row from another clone, so this push loses the race.
cat >"$work/racing.sh" <<EOF
if [ ! -d "$work/other" ]; then
  git clone -q -b data "file://$work/remote.git" "$work/other"
  (cd "$work/other" && echo other >>rows.txt && git commit -qam other && git push -q origin data)
fi
$append
EOF
run data "add row1" -- bash "$work/racing.sh"
expect "another writer's row is kept" 0 "row0 other row1 " ""

setup; main_before=$(main_sha); hook refs/heads/data
run data "add row1" -- bash -c "$append"
expect "a refused push fails" 1 "row0 " "origin refused the push"
[ "$(wc -l <"$work/refused")" -eq 1 ] || fail "a refused push was retried"

setup; main_before=$(main_sha)
run --dry-run data "add row1" -- bash -c "$append"
expect "a dry run pushes nothing" 0 "row0 " "+row1"
run gone "add row1" -- bash -c "$append"
expect "a missing branch fails" 1 "row0 " "does not exist"
run main "add row1" -- bash -c "$append"
expect "main is rejected" 1 "row0 " "pull requests only"
run data "add row1" -- false
expect "a failing command pushes nothing" 1 "row0 " ""

if [ "$failures" -gt 0 ]; then echo "$failures failure(s)"; exit 1; fi
echo "push-data-branch: all cases passed"
