#!/bin/sh
# Je einmal mit docker und podman auf der Linux-VM ausführen.
set -eu
cd "$(dirname "$0")/.."
case "$#" in 2) ;; *) echo "Aufruf: sh probe/s2.sh docker|podman sha256:…" >&2; exit 2 ;; esac
case "$1" in docker|podman) ;; *) exit 2 ;; esac
printf '%s\n' "$2" | grep -Eq '^sha256:[0-9a-f]{64}$' || exit 2
unset JNPT_S2_SMOKE
JNPT_S2_CLI=$(command -v "$1")
export JNPT_S2_CLI JNPT_S2_DIGEST="$2"
go test -count=1 -v -run '^TestSandboxS2$' ./internal/client
