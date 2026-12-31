#!/usr/bin/env bash
# Fails when a BUILD/.bzl/.bazelrc line carries a test tag that hides or loosens a test
# (no-sandbox, local, requires-network, external, no-cache, no-remote-cache) without
# `# tag-reason: <text> (#<issue>)` on the same or the preceding line (Task 4.2c).
# tools/bzl/test-tags-baseline.txt lists "<path> <tag>" pairs that predate the check; it may only shrink.
# BZL_TAGS_ROOT overrides the tree to check (tests). Prints PASS, or FAIL lines and exit 1.
set -u
root="${BZL_TAGS_ROOT:-$(git rev-parse --show-toplevel)}"
cd "$root" || exit 2
tags='no-sandbox|local|requires-network|external|no-cache|no-remote-cache'
baseline=tools/bzl/test-tags-baseline.txt

if [ -d .git ] || git rev-parse --git-dir >/dev/null 2>&1; then
  files=$(git ls-files -co --exclude-standard -- 'BUILD' '*/BUILD' 'BUILD.bazel' '*/BUILD.bazel' '*.bzl' '.bazelrc' '*.bazelrc')
else
  files=$(find . -type f \( -name BUILD -o -name BUILD.bazel -o -name '*.bzl' -o -name '*.bazelrc' -o -name .bazelrc \) | sed 's|^\./||')
fi

# One awk pass over every file: the per-line bash loop forked grep and tr per line and took ~100 s on the PR runner.
list=()
while IFS= read -r f; do
  case "$f" in tools/bzl/check-test-tags*|tools/bzl/go_test_test.bzl|*/testdata/*) continue ;; esac
  [ -f "$f" ] && list+=("$f")
done <<<"$files"
[ "${#list[@]}" -gt 0 ] || { echo PASS; exit 0; }

out=$(awk -v baseline="$baseline" -v tags="$tags" '
BEGIN {
  if (baseline != "") while ((getline l < baseline) > 0) base[l] = 1
  nontag = "^[ \t]*(name|actual|importpath)[ \t]*=[ \t]*\"[^\"]*\",?[ \t]*$"
  reason = "#[ \t]*tag-reason:[ \t]*.+\\(#[0-9]+\\)"
  rcre = "(^|[=, +-])(" tags ")([, ]|$)"
  qre = "\"(" tags ")\""
}
FNR == 1 { prev = "" }
{
  line = $0; code = line
  i = index(code, "#"); if (i) code = substr(code, 1, i - 1)
  hit = ""
  if (FILENAME ~ /bazelrc$/) {
    if (code ~ /tag/ && match(code, rcre)) { hit = substr(code, RSTART, RLENGTH); gsub(/[=, +-]/, "", hit) }
  } else if (code !~ nontag && match(code, qre)) {
    hit = substr(code, RSTART + 1, RLENGTH - 2)
  }
  if (hit != "" && prev !~ reason && line !~ reason && !((FILENAME " " hit) in base))
    printf "FAIL %s:%d: tag \"%s\" needs a '"'"'# tag-reason: <text> (#<issue>)'"'"' comment on this or the preceding line\n", FILENAME, FNR, hit
  prev = line
}' "${list[@]}") || { echo "FAIL: awk scan errored; the tag check did not run" >&2; exit 2; }
if [ -z "$out" ]; then echo PASS; exit 0; fi
printf '%s\n' "$out"
exit 1
