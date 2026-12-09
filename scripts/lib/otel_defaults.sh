#!/bin/bash
# shellcheck shell=bash
#
# otel_defaults.sh — default OTEL exporter suppression for generated service units.
#
# The otelc Injected Bootstrap exports to a collector even when telemetry was never
# requested, so a fresh unit defaults OTEL_TRACES_EXPORTER/OTEL_METRICS_EXPORTER to
# "none". A deployment whose service.env already asks for export (OTEL_ENABLED,
# DD_TRACE_ENABLED, an OTLP endpoint, or any OTEL_*_EXPORTER) must keep exporting
# across a reinstall, so the defaults are skipped for it.
#
# Expects SERVICE_ENV_FILE to be set; sourced by install-service.sh.

# Prints the keys set (non-comment lines) in SERVICE_ENV_FILE, one per line.
_otel_service_env_keys() {
    [ -f "${SERVICE_ENV_FILE:-}" ] || return 0
    sed -e 's/\r$//' -e 's/^[[:space:]]*//' "$SERVICE_ENV_FILE" |
        grep -Ev '^(#|$)' | sed -e 's/[[:space:]]*=.*//' || true
}

# Succeeds when service.env asks for telemetry export.
otel_service_env_requests_export() {
    _otel_service_env_keys | grep -Eq '^(OTEL_ENABLED|DD_TRACE_ENABLED|OTEL_EXPORTER_OTLP[A-Z_]*ENDPOINT|OTEL_[A-Z]+_EXPORTER)$'
}

# Prints the exporter keys that should default to "none" (empty when service.env opts in
# or already sets that key itself, so the unit never holds a duplicate key).
otel_default_keys() {
    if otel_service_env_requests_export; then
        return 0
    fi
    for k in OTEL_TRACES_EXPORTER OTEL_METRICS_EXPORTER; do
        _otel_service_env_keys | grep -qx "$k" || printf '%s\n' "$k"
    done
}

# One-line, install-time description of the choice made (for stderr).
otel_default_message() {
    if otel_service_env_requests_export; then
        echo "service.env requests OTEL export: leaving OTEL_TRACES_EXPORTER/OTEL_METRICS_EXPORTER unset by default"
    else
        echo "no OTEL export requested in service.env: defaulting OTEL_TRACES_EXPORTER=none OTEL_METRICS_EXPORTER=none (set OTEL_ENABLED or OTEL_EXPORTER_OTLP_ENDPOINT in service.env to export)"
    fi
}

otel_default_plist_xml() {
    for k in $(otel_default_keys); do
        printf '\n        <key>%s</key>\n        <string>none</string>' "$k"
    done
}

otel_default_systemd_lines() {
    for k in $(otel_default_keys); do
        printf 'Environment="%s=none"\n' "$k"
    done
}
