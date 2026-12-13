#!/bin/bash
# shellcheck shell=bash
#
# otel_defaults.sh — default OTEL exporter suppression for generated service units.
#
# The otelc Injected Bootstrap exports to a collector even when telemetry was never
# requested, so a fresh unit defaults OTEL_TRACES_EXPORTER/OTEL_METRICS_EXPORTER to
# "none". A deployment whose service.env already asks for export must keep exporting
# across a reinstall, so the defaults are skipped for it. A key service.env sets itself
# is never defaulted (no duplicate key in the unit).
#
# "Asks for export" must agree exactly with telemetry.telemetryUnrequested
# (telemetry/error_handler.go): OTEL_ENABLED or DD_TRACE_ENABLED equal to "true", a
# non-empty OTEL_EXPORTER_OTLP*ENDPOINT, or an OTEL_{TRACES,METRICS,LOGS}_EXPORTER that
# is neither empty nor "none".
#
# Expects SERVICE_ENV_FILE to be set; sourced by install-service.sh.

_otel_is_opt_in() { # KEY VALUE
    case "$1" in
        OTEL_ENABLED | DD_TRACE_ENABLED) [ "$2" = "true" ] ;;
        OTEL_EXPORTER_OTLP*ENDPOINT) [ -n "$2" ] ;;
        OTEL_TRACES_EXPORTER | OTEL_METRICS_EXPORTER | OTEL_LOGS_EXPORTER) [ -n "$2" ] && [ "$2" != "none" ] ;;
        *) return 1 ;;
    esac
}

# Succeeds when service.env asks for telemetry export.
otel_service_env_requests_export() {
    [ -f "${SERVICE_ENV_FILE:-}" ] || return 1
    while IFS='=' read -r key value || [ -n "$key" ]; do
        key=$(printf '%s' "$key" | tr -d '\r' | sed -e 's/^[[:space:]]*//' -e 's/[[:space:]]*$//')
        case "$key" in '' | \#*) continue ;; esac
        value=$(printf '%s' "$value" | tr -d '\r' | sed -e 's/^[[:space:]]*//' -e 's/[[:space:]]*$//' -e 's/^"\(.*\)"$/\1/' -e "s/^'\\(.*\\)'\$/\\1/")
        if _otel_is_opt_in "$key" "$value"; then
            return 0
        fi
    done < "$SERVICE_ENV_FILE"
    return 1
}

# Succeeds when service.env sets KEY (any value).
_otel_service_env_sets() {
    [ -f "${SERVICE_ENV_FILE:-}" ] || return 1
    sed -e 's/\r$//' -e 's/^[[:space:]]*//' "$SERVICE_ENV_FILE" | grep -Eq "^$1[[:space:]]*="
}

# Prints the exporter keys that should default to "none": none when service.env opts in;
# otherwise each key service.env does not set itself.
otel_default_keys() {
    if otel_service_env_requests_export; then
        return 0
    fi
    for k in OTEL_TRACES_EXPORTER OTEL_METRICS_EXPORTER; do
        _otel_service_env_sets "$k" || printf '%s\n' "$k"
    done
}

# One-line, install-time description of the choice made (for stderr).
otel_default_message() {
    if otel_service_env_requests_export; then
        echo "service.env requests OTEL export: not defaulting OTEL_TRACES_EXPORTER/OTEL_METRICS_EXPORTER to none"
    else
        echo "no OTEL export requested in service.env: defaulting unset OTEL_TRACES_EXPORTER/OTEL_METRICS_EXPORTER to none (set OTEL_ENABLED=true or an OTLP endpoint in service.env to export)"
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
