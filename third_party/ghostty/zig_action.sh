#!/usr/bin/env bash
# Body of the ghostty_zig Bazel action: zig_action.sh <zig> <src dir> <wasm|test> <out> [test filter]
set -eu
zig="$PWD/$1"; src="$2"; mode="$3"; out="$PWD/$4"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
# Zig resolves sources by real path; copy out of the sandbox's symlink farm.
cp -RL "$src" "$tmp/src"
cd "$tmp/src"
common="--cache-dir $tmp/cache --global-cache-dir $tmp/global"

# Zig downloads build.zig.zon dependencies without retrying. The global cache keeps what arrived,
# so rerunning after a network error only fetches the rest. Output is left in $tmp/out.txt.
net_error='HTTP request failed|invalid HTTP response|unable to connect|HttpConnectionClosing|ConnectionResetByPeer|ConnectionTimedOut|TemporaryNameServerFailure'
zig_retry() {
  attempt=1
  while ! "$zig" "$@" > "$tmp/out.txt" 2>&1; do
    if [ "$attempt" -ge 4 ] || ! grep -qE "$net_error" "$tmp/out.txt"; then return 1; fi
    echo "zig dependency download failed (attempt $attempt of 4), retrying" >&2
    sleep $((attempt * ${ZIG_RETRY_DELAY_SECONDS:-5}))
    attempt=$((attempt + 1))
  done
}

case "$mode" in
  wasm)
    zig_retry build lib-vt -Dtarget=wasm32-freestanding -Doptimize=ReleaseSmall $common --prefix "$tmp/prefix" || { cat "$tmp/out.txt" >&2; exit 1; }
    cp "$tmp/prefix/bin/ghostty-vt.wasm" "$out"
    ;;
  test)
    # A filter that matches nothing still "passes", so require the filter to add tests over a
    # baseline run that matches nothing (the second run reuses the compile cache).
    count() {
      zig_retry build test-lib-vt "-Dtest-filter=$1" $common --summary all || true
      sed -n 's/.*steps succeeded; [0-9]*\/\([0-9]*\) tests passed.*/\1/p' "$tmp/out.txt" | head -n1
      grep -B1 -A4 -E "error:" "$tmp/out.txt" | head -n 40 >&2 || true
      tail -n 3 "$tmp/out.txt" >&2
    }
    base="$(count NO_SUCH_TEST_NAME_EVER)"
    with="$(count "$5")"
    echo "baseline=$base with_filter=$with" >&2
    [ -n "$base" ] && [ -n "$with" ] && [ "$with" -gt "$base" ] || { echo "filter '$5' ran no tests" >&2; exit 1; }
    echo "zig test-lib-vt -Dtest-filter=$5 ran $((with - base)) tests, all passed" > "$out"
    ;;
  *) echo "unknown mode $mode" >&2; exit 1 ;;
esac
