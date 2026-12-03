#!/bin/sh
# Nur der Desktop-Läufer darf in diesem Repo GitHub-Release „Latest“ werden
# (JanuaPort/januaport#1652 B). Der feste Download-Link im Kern lautet
# releases/latest/download/desktop-runner.exe; jede andere Release, die Latest
# wird, bricht ihn. Deshalb muss jeder andere Workflow, der eine GitHub-Release
# anlegt oder ändert, make_latest ausdrücklich auf false setzen, und der
# Läufer-Workflow setzt es ausdrücklich.
# Aufruf: sh scripts/check-release-latest.sh [workflow-ordner]
set -eu

dir=${1:-"$(CDPATH='' cd "$(dirname "$0")/.." && pwd)/.github/workflows"}
runner=desktop-runner-release.yml
failed=0

for f in "$dir"/*.yml "$dir"/*.yaml; do
    [ -f "$f" ] || continue
    name=$(basename "$f")
    if [ "$name" = "$runner" ]; then
        grep -Eq 'make_latest:[[:space:]]*["'"'"']?true' "$f" || {
            echo "$name: Läufer-Release setzt make_latest nicht ausdrücklich auf true"; failed=1; }
        continue
    fi
    grep -Eq 'createRelease|updateRelease|gh release (create|edit)|action-gh-release' "$f" || continue
    grep -Eq 'make_latest:[[:space:]]*["'"'"']?false|--latest=false' "$f" || {
        echo "$name: legt eine GitHub-Release an, ohne make_latest=false (bricht den Läufer-Download-Link, #1652)"; failed=1; }
    if grep -Eq 'make_latest:[[:space:]]*["'"'"']?(true|legacy)' "$f"; then
        echo "$name: make_latest true/legacy ist nur dem Läufer erlaubt"; failed=1
    fi
done

[ -f "$dir/$runner" ] || { echo "$runner fehlt"; failed=1; }
exit $failed
