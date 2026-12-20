#!/bin/sh
set -eu
[ "$#" = 3 ] || { echo "Aufruf: sh probe/s2-wheels.sh docker|podman sha256:… Paketordner" >&2; exit 2; }
JNPT_S2_LIBS=$(cd "$3" && pwd -P)
export JNPT_S2_LIBS
test -f "$JNPT_S2_LIBS/requirements.lock"
test -d "$JNPT_S2_LIBS/wheels"
exec sh "$(dirname "$0")/s2.sh" "$1" "$2"
