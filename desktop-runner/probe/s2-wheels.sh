#!/bin/sh
# S2-Probe mit Wheels (#2066 N1). Je einmal mit docker und podman auf der Linux-VM.
# Baut das Testprogramm mit GOTMPDIR und führt es ohne GOTMPDIR aus: Go 1.26 legt
# t.TempDir() unter GOTMPDIR an, der Test-Cache muss aber unter TMPDIR (Ziel der Unit) liegen.
set -eu
[ "$#" = 3 ] || { echo "Aufruf: sh probe/s2-wheels.sh docker|podman sha256:… Paketordner" >&2; exit 2; }
case "$1" in docker|podman) ;; *) exit 2 ;; esac
printf '%s\n' "$2" | grep -Eq '^sha256:[0-9a-f]{64}$' || exit 2
JNPT_S2_LIBS=$(cd "$3" && pwd -P)
cd "$(dirname "$0")/.."
test -f "$JNPT_S2_LIBS/requirements.lock"
test -d "$JNPT_S2_LIBS/wheels"
: "${TMPDIR:?TMPDIR muss auf das Ziel der Mount-Unit zeigen}"
GOTMPDIR=${GOTMPDIR:-$HOME/.cache/jnpt-s2-go}
mkdir -m 0700 -p "$GOTMPDIR"
GOTMPDIR=$GOTMPDIR go test -c -o "$GOTMPDIR/client.test" ./internal/client
JNPT_S2_CLI=$(command -v "$1")
cd internal/client
exec env -u GOTMPDIR -u JNPT_S2_SMOKE \
  JNPT_S2_LIBS="$JNPT_S2_LIBS" JNPT_S2_CLI="$JNPT_S2_CLI" JNPT_S2_DIGEST="$2" \
  "$GOTMPDIR/client.test" -test.count=1 -test.v -test.run '^TestSandboxS2$'
