#!/usr/bin/env bash
# R9 content gate: the command-remote artifacts and code must stay vendor-neutral (placeholders
# <wrapper>/<workspace> only). The pattern is assembled from fragments so this file does not match.
# Usage: check-command-remote-content.sh [root]   (default: repo root)
set -euo pipefail

root="${1:-$(git rev-parse --show-toplevel)}"
pattern="$(printf '%s|%s' 'net''flix' 'nf''lx-')"

paths=(
  "$root/project_plans/remote-command-transport"
  "$root/server/services/remoteregistry"
  "$root/session/cmdtransport"
  "$root/docs/how-to/add-a-command-remote.md"
  "$root/web-app/src/components/settings/ArgvEditor.tsx"
  "$root/web-app/src/components/settings/CommandPreview.tsx"
  "$root/web-app/src/components/settings/RemoteKindFields.tsx"
)
existing=()
for p in "${paths[@]}"; do [[ -e "$p" ]] && existing+=("$p"); done

if ((${#existing[@]})) && hits="$(grep -rEin "$pattern" "${existing[@]}" 2>/dev/null)"; then
  echo "R9 content gate failed: vendor-specific names found (use <wrapper>/<workspace>):" >&2
  echo "$hits" >&2
  exit 1
fi
echo "R9 content gate: clean"
