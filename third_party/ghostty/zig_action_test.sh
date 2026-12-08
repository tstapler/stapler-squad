#!/usr/bin/env bash
# Runs zig_action.sh against a fake zig to check which build failures are retried.
set -eu
action="$PWD/third_party/ghostty/zig_action.sh"
work="$(mktemp -d "${TEST_TMPDIR:-/tmp}/zig-action.XXXXXX")"
cd "$work"
mkdir src
cat > zig <<'FAKE'
#!/usr/bin/env bash
# Fails FAKE_FAILURES times with FAKE_ERROR, then writes the wasm.
n=$(($(cat "$FAKE_COUNT" 2>/dev/null || echo 0) + 1))
echo "$n" > "$FAKE_COUNT"
if [ "$n" -le "$FAKE_FAILURES" ]; then echo "build.zig.zon:1:1: error: $FAKE_ERROR" >&2; exit 1; fi
while [ "$1" != --prefix ]; do shift; done
mkdir -p "$2/bin" && echo wasm > "$2/bin/ghostty-vt.wasm"
FAKE
chmod +x zig
export FAKE_COUNT="$work/count" ZIG_RETRY_DELAY_SECONDS=0

check() { # <failures> <error text> <want exit> <want zig runs>
  rm -f count out.wasm
  got=0
  FAKE_FAILURES="$1" FAKE_ERROR="$2" bash "$action" zig src wasm out.wasm > log 2>&1 || got=1
  runs="$(cat count)"
  if [ "$got" != "$3" ] || [ "$runs" != "$4" ]; then
    echo "FAIL ($1 x '$2'): exit=$got want $3, runs=$runs want $4" >&2; cat log >&2; exit 1
  fi
}

check 0 "unused" 0 1
check 2 "HTTP request failed: WriteFailed" 0 3
check 1 "invalid HTTP response: HttpConnectionClosing" 0 2
check 9 "HTTP request failed: WriteFailed" 1 4
check 1 "expected ';' after statement" 1 1
echo PASS
