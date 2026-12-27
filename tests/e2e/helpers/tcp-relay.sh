#!/usr/bin/env bash
# Fake SSH wrapper for remote-command.spec.ts: relays stdin/stdout to host:port ($1 $2) over bash
# /dev/tcp, because the Playwright image has no nc.
exec 3<>"/dev/tcp/$1/$2" || exit 1
cat <&3 &
trap 'kill $! 2>/dev/null' EXIT
cat >&3
