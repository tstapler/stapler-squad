#!/usr/bin/env bash
# Task 6.1b: on this host //... must analyse with zero errors, and at least one target must be
# reported incompatible by the platform provider (the windows-only canary, ADR-005).
# Needs bazel: tools/bazel when BAZEL_REAL is set (bazelisk sets it), else plain `bazel` as CI invokes it
# (tools/bazel exits 2 without BAZEL_REAL, which this script's grep-based checks would read as "0 incompatible"). Exits 1 on failure.
set -u
cd "$(git rev-parse --show-toplevel)" || exit 2
if [ -n "${BAZEL_REAL:-}" ]; then bz=tools/bazel; else bz=bazel; fi

# This is the PR's blocking full-graph analysis (pr-guards skips its own when the `bazel` job runs this).
rc=0
# In CI use the flags of the preceding `bazel test` step: a different configuration discards its analysis of //...
# and analyses everything again (~25 s).
lock=()
# shellcheck disable=SC2206  # REMOTE_CACHE_FLAGS is a space-separated flag list
[ -n "${CI:-}" ] && lock=(--lockfile_mode=error --config=ci --run_under=//tools/bzl:test_wrapper ${REMOTE_CACHE_FLAGS:-})
out=$($bz build --nobuild --keep_going ${lock[@]+"${lock[@]}"} //... 2>&1) || rc=$?
errs=$(grep -c '^ERROR' <<<"$out")
if [ "$rc" -ne 0 ] || [ "$errs" -ne 0 ]; then
  printf '%s\n' "$out" | grep -A3 '^ERROR\|^FATAL' >&2 || printf '%s\n' "$out" | tail -n 30 >&2
  echo "check-platform-targets: exit $rc, $errs ERROR lines from 'bazel build --nobuild --keep_going //...'" >&2
  exit 1
fi

incompat=$($bz cquery --keep_going --output=starlark \
  --starlark:expr='"incompatible" if "IncompatiblePlatformProvider" in providers(target) else "ok"' \
  '//...' 2>/dev/null | grep -c incompatible)
if [ "$incompat" -lt 1 ]; then
  echo "check-platform-targets: no target is reported incompatible; windows-only target_compatible_with is not taking effect" >&2
  exit 1
fi
echo "check-platform-targets: ok ($incompat incompatible targets)"
