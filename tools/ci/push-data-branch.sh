#!/usr/bin/env bash
# push-data-branch.sh [--dry-run] <branch> <commit message> -- <command...>
#
# Records generated data on its own branch. main has required checks, so a commit that no pull request tested
# cannot be pushed there. Runs <command> with DATA_DIR set to a checkout of <branch>'s newest commit, then commits
# whatever it changed and pushes, never forced. When another writer pushed first, it starts over from the new tip,
# so <command> may run more than once and must be safe to repeat. Any other refusal fails at once.
#
# The branch must exist: creating it here would turn a deleted history into an empty one without anyone noticing.
# --dry-run prints the change instead of committing it. Run from the repository; needs contents: write to push.
set -euo pipefail

die() { echo "::error::push-data-branch: $*" >&2; exit 1; }

dry_run=false
if [ "${1:-}" = --dry-run ]; then dry_run=true; shift; fi
[ "$#" -ge 4 ] && [ "$3" = -- ] || die "usage: push-data-branch.sh [--dry-run] <branch> <commit message> -- <command...>"
branch=$1 message=$2
shift 3
[ "$branch" != main ] || die "main takes changes through pull requests only"

tracking="refs/remotes/origin/$branch"
work=$(mktemp -d)
export DATA_DIR="$work/data"
trap 'git worktree remove --force "$DATA_DIR" 2>/dev/null || true; rm -rf "$work"' EXIT

fetch_tip() { git fetch --quiet --no-tags origin "+refs/heads/$branch:$tracking" && git rev-parse "$tracking"; }

rc=0
git ls-remote --exit-code --heads origin "refs/heads/$branch" >/dev/null || rc=$?
[ "$rc" -ne 2 ] || die "branch $branch does not exist on origin; restore it from its last commit, do not start it empty"
[ "$rc" -eq 0 ] || die "cannot read origin (git ls-remote exit $rc)"

tip=$(fetch_tip) || die "cannot fetch $branch"
git worktree add --quiet --detach "$DATA_DIR" "$tip"

for _ in 1 2 3 4 5; do
  "$@"
  git -C "$DATA_DIR" add --all
  if git -C "$DATA_DIR" diff --cached --quiet; then
    echo "nothing new for $branch"
    exit 0
  fi
  if [ "$dry_run" = true ]; then
    git -C "$DATA_DIR" --no-pager diff --cached
    echo "dry run: not pushed to $branch"
    exit 0
  fi
  git -C "$DATA_DIR" commit --quiet -m "$message"
  if git -C "$DATA_DIR" push origin "HEAD:refs/heads/$branch"; then exit 0; fi
  new_tip=$(fetch_tip) || die "push failed, and $branch cannot be fetched"
  [ "$new_tip" != "$tip" ] || die "origin refused the push to $branch, and nobody else pushed; see the message above"
  tip=$new_tip
  git -C "$DATA_DIR" reset --quiet --hard "$tip"
done
die "$branch kept moving; gave up after 5 attempts"
