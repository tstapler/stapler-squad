#!/usr/bin/env bash
# The woven binary's remote-cache key must not depend on the host: an unstamped build must not read
# bazel-out/stable-status.txt (BUILD_USER/BUILD_HOST differ per runner, so the weave action missed every run).
# A --stamp build must still read it (release versioning). Analysis only. Exits 1 on failure.
set -u
cd "$(git rev-parse --show-toplevel)" || exit 2
if [ -n "${BAZEL_REAL:-}" ]; then bz=tools/bazel; else bz=bazel; fi
q='mnemonic("OtelWeaveHermetic", //:stapler-squad)'
plain=$($bz aquery "$q" --output=text 2>&1)
stamped=$($bz aquery "$q" --output=text --stamp 2>&1)
if ! grep -q 'Mnemonic: OtelWeaveHermetic' <<<"$plain"; then echo "check-weave-cache-key: aquery found no weave action" >&2; exit 1; fi
if grep -q 'stable-status.txt' <<<"$plain"; then
  echo "check-weave-cache-key: unstamped weave action reads stable-status.txt; its cache key changes per host" >&2; exit 1
fi
if ! grep -q 'stable-status.txt' <<<"$stamped"; then
  echo "check-weave-cache-key: --stamp weave action no longer reads stable-status.txt; release versioning would be lost" >&2; exit 1
fi
echo "check-weave-cache-key: ok"
