#!/usr/bin/env bash
# Self-test for check-command-remote-content.sh: clean tree passes, a planted name fails.
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
tmp="$(mktemp -d)"; trap 'command rm -rf "$tmp"' EXIT
mkdir -p "$tmp/server/services/remoteregistry"
echo 'package x // <wrapper> only' >"$tmp/server/services/remoteregistry/a.go"
bash "$here/check-command-remote-content.sh" "$tmp" >/dev/null
echo "package x // $(printf '%s' 'net''flix')" >"$tmp/server/services/remoteregistry/b.go"
if bash "$here/check-command-remote-content.sh" "$tmp" >/dev/null 2>&1; then
  echo "FAIL: planted name was not detected" >&2; exit 1
fi
echo "ok"
