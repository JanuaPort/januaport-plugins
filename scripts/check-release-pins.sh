#!/bin/sh
# Wächter (JanuaPort/januaport#1779): Jede Action in jedem Workflow ist auf eine volle
# Commit-SHA gepinnt (lokale ./-Workflows und docker:// mit sha256-Digest ausgenommen),
# und in jedem release-erreichbaren Workflow steht an setup-go ausdrücklich cache: false.
# Warum: Ein beweglicher Tag läuft im Release vor dem Bau und könnte einen Actions-Cache
# unter dem Schlüssel des Bau-Jobs ablegen; setup-go stellte ihn ungeprüft wieder her und
# die Signatur bezeugte Fremdbytes.
# Release-erreichbar: *release*/*promote*, jeder Workflow mit Tag-Auslöser unter on: oder mit
# Schreibrecht (contents/packages/attestations/id-token: write) — auch wenn der Release-Job
# in einer CI-Datei steckt (ebics-abholer.yml) — und jeder Workflow, den einer davon per
# uses: ./… aufruft.
# Aufruf: sh scripts/check-release-pins.sh [workflow-ordner]
set -eu

dir=${1:-"$(CDPATH='' cd "$(dirname "$0")/.." && pwd)/.github/workflows"}
failed=0

pins() {
    awk -v name="$(basename "$1")" '
        match($0, /^[[:space:]]*(- )?uses:[[:space:]]*/) {
            ref = substr($0, RLENGTH + 1)
            sub(/[[:space:]]+#.*$/, "", ref); sub(/[[:space:]]+$/, "", ref)
            gsub(/^["\x27]|["\x27]$/, "", ref)
            if (ref ~ /^\.\//) next
            if (ref ~ /^docker:\/\/[^@]+@sha256:[0-9a-f]{64}$/) next
            if (ref ~ /^[^@ ]+@[0-9a-f]{40}$/) next
            printf "%s:%d: Action nicht auf Commit-SHA gepinnt: %s\n", name, NR, ref; found = 1
        }
        END { exit found ? 1 : 0 }
    ' "$1"
}

cache_aus() {
    awk -v name="$(basename "$1")" '
        function indent(s) { match(s, /^ */); return RLENGTH }
        function schluss() {
            if (offen && !aus) { printf "%s:%d: setup-go ohne cache: false im release-erreichbaren Workflow\n", name, start; found = 1 }
            offen = 0
        }
        {
            line = $0
            if (offen && line ~ /^[[:space:]]*- / && indent(line) <= stepindent) schluss()
            if (offen && line !~ /^[[:space:]]*$/ && line !~ /^[[:space:]]*- / && indent(line) < stepindent) schluss()
            if (line ~ /^[[:space:]]*- /) curstep = indent(line)
            if (line ~ /^[[:space:]]*(- )?uses:[[:space:]]*["\x27]?actions\/setup-go@/) {
                schluss()
                offen = 1; aus = 0; start = NR; stepindent = curstep
                next
            }
            if (offen && line ~ /^[[:space:]]*cache:[[:space:]]*false[[:space:]]*(#.*)?$/) aus = 1
        }
        END { schluss(); exit found ? 1 : 0 }
    ' "$1"
}

release_inhalt() {
    awk '
        /^on:/ { o = 1; next }
        /^[^[:space:]#]/ { o = 0 }
        o && /^[[:space:]]+tags:/ { found = 1 }
        /^[[:space:]]*(contents|packages|attestations|id-token):[[:space:]]*write/ { found = 1 }
        END { exit found ? 0 : 1 }
    ' "$1"
}

erreichbar=""
for f in "$dir"/*.yml "$dir"/*.yaml; do
    [ -f "$f" ] || continue
    case "$(basename "$f")" in
        *release*|*promote*) ;;
        *) release_inhalt "$f" || continue ;;
    esac
    erreichbar="$erreichbar $f"
    for ziel in $(sed -n 's/^[[:space:]]*\(- \)\{0,1\}uses:[[:space:]]*\.\/\.github\/workflows\/\([^[:space:]#]*\).*/\2/p' "$f"); do
        [ -f "$dir/$ziel" ] && erreichbar="$erreichbar $dir/$ziel"
    done
done

for f in "$dir"/*.yml "$dir"/*.yaml; do
    [ -f "$f" ] || continue
    pins "$f" || failed=1
done
for f in $(printf '%s\n' $erreichbar | sort -u); do
    cache_aus "$f" || failed=1
done

exit $failed
