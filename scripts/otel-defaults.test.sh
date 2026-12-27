#!/bin/bash
# shellcheck shell=bash
#
# otel-defaults.test.sh — scripts/lib/otel_defaults.sh must default the OTEL exporters to
# "none" only when service.env does not ask for telemetry export (else an upgrade silently
# turns a working deployment's export off). Covers the systemd and plist emitters.
#
# Usage: bash scripts/otel-defaults.test.sh
set -eu

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

# shellcheck source=scripts/lib/otel_defaults.sh
. "$SCRIPT_DIR/lib/otel_defaults.sh"

fail=0
check() { # name expected-systemd-line-count content...
    name="$1"; want="$2"; shift 2
    SERVICE_ENV_FILE="$TMP_DIR/service.env"
    printf '%s' "$*" > "$SERVICE_ENV_FILE"
    got=$(otel_default_systemd_lines | grep -c 'none' || true)
    plist=$(otel_default_plist_xml | grep -c '<string>none</string>' || true)
    if [ "$got" != "$want" ] || [ "$plist" != "$want" ]; then
        echo "FAIL $name: want $want none-defaults, systemd=$got plist=$plist" >&2
        fail=1
    else
        echo "ok   $name"
    fi
}

check "empty service.env defaults both"          2 ""
check "unrelated vars default both"              2 "PORT=1"
check "commented opt-in is ignored"              2 "# OTEL_ENABLED=true"
check "OTEL_ENABLED opts in"                     0 "OTEL_ENABLED=true"
check "DD_TRACE_ENABLED opts in"                 0 "DD_TRACE_ENABLED=true"
check "OTLP endpoint opts in"                    0 "OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4317"
check "OTLP traces endpoint opts in"             0 "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT=http://x"
check "OTEL_*_EXPORTER opts in"                  0 "OTEL_LOGS_EXPORTER=otlp"
check "CRLF and indent still detected"           0 "  OTEL_ENABLED=true"$'\r\n'
check "traces=none only: metrics still defaults"  1 "OTEL_TRACES_EXPORTER=none"
check "both exporters none: nothing to default"   0 "OTEL_TRACES_EXPORTER=none"$'\n'"OTEL_METRICS_EXPORTER=none"
check "exporter=otlp opts in"                     0 "OTEL_TRACES_EXPORTER=otlp"
check "empty exporter is not opt-in"              1 "OTEL_TRACES_EXPORTER="
check "OTEL_ENABLED=false is not opt-in"          2 "OTEL_ENABLED=false"
check "DD_TRACE_ENABLED=false is not opt-in"      2 "DD_TRACE_ENABLED=false"
check "empty OTLP endpoint is not opt-in"         2 "OTEL_EXPORTER_OTLP_ENDPOINT="
check "quoted true opts in"                       0 "OTEL_ENABLED=\"true\""
check "spaces around = still detected"            0 "OTEL_ENABLED = true"

rm -f "$TMP_DIR/service.env"
SERVICE_ENV_FILE="$TMP_DIR/service.env"
[ "$(otel_default_systemd_lines | grep -c none)" = 2 ] || { echo "FAIL missing service.env" >&2; fail=1; }

exit "$fail"
