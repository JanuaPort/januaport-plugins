#!/bin/sh
# Nur der Desktop-Läufer darf in diesem Repo GitHub-Release „Latest“ werden
# (JanuaPort/januaport#1652 B). Der feste Download-Link im Kern lautet
# releases/latest/download/desktop-runner.exe; jede andere Release, die Latest
# wird, bricht ihn. Deshalb muss jeder andere Workflow, der eine GitHub-Release
# anlegt oder ändert, make_latest ausdrücklich auf false setzen.
#
# Seit JanuaPort/januaport#1682 gilt für den Läufer eine Zweiteilung:
# - desktop-runner-release.yml (Tag-Push und Dispatch) legt immer ein Pre-Release an
#   (prerelease: true, make_latest: "false"); nichts wird dort automatisch Latest.
# - desktop-runner-promote.yml hebt ein geprüftes Pre-Release ausdrücklich auf Latest
#   (prerelease=false, make_latest=true); nur dort ist make_latest true erlaubt.
# Aufruf: sh scripts/check-release-latest.sh [workflow-ordner]
set -eu

dir=${1:-"$(CDPATH='' cd "$(dirname "$0")/.." && pwd)/.github/workflows"}
release=desktop-runner-release.yml
promote=desktop-runner-promote.yml
failed=0

has() { grep -Eq "$1" "$2"; }
true_pattern='make_latest(:[[:space:]]*|=)["'"'"']?(true|legacy)'
false_pattern='make_latest(:[[:space:]]*|=)["'"'"']?false|--latest=false'

for f in "$dir"/*.yml "$dir"/*.yaml; do
    [ -f "$f" ] || continue
    name=$(basename "$f")
    case $name in
        "$release")
            has 'make_latest:[[:space:]]*["'"'"']?false' "$f" || {
                echo "$name: Läufer-Release setzt make_latest nicht ausdrücklich auf false (Pre-Release ist Standard, #1682)"; failed=1; }
            has 'prerelease:[[:space:]]*true' "$f" || {
                echo "$name: Läufer-Release legt kein Pre-Release an (prerelease: true fehlt, #1682)"; failed=1; }
            has 'prerelease:[[:space:]]*false' "$f" && {
                echo "$name: Läufer-Release darf nie prerelease: false setzen; Latest hebt nur $promote"; failed=1; }
            has "$true_pattern" "$f" && {
                echo "$name: make_latest true/legacy gehört in $promote"; failed=1; }
            continue ;;
        "$promote")
            has 'make_latest=true' "$f" || {
                echo "$name: Promote setzt make_latest nicht ausdrücklich auf true"; failed=1; }
            has 'prerelease=false' "$f" || {
                echo "$name: Promote setzt prerelease nicht ausdrücklich auf false"; failed=1; }
            has 'make_latest=(false|legacy)' "$f" && {
                echo "$name: Promote darf make_latest nicht auf false/legacy setzen"; failed=1; }
            continue ;;
    esac
    has 'createRelease|updateRelease|gh release (create|edit)|action-gh-release|make_latest' "$f" || continue
    has "$false_pattern" "$f" || {
        echo "$name: legt eine GitHub-Release an, ohne make_latest=false (bricht den Läufer-Download-Link, #1652)"; failed=1; }
    if has "$true_pattern" "$f"; then
        echo "$name: make_latest true/legacy ist nur dem Promote-Workflow des Läufers erlaubt"; failed=1
    fi
done

[ -f "$dir/$release" ] || { echo "$release fehlt"; failed=1; }
[ -f "$dir/$promote" ] || { echo "$promote fehlt"; failed=1; }
exit $failed
