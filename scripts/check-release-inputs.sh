#!/bin/sh
# L1-Wächter (JanuaPort/januaport#1682): In den Release-/Promote-Workflows steht kein
# ${{ inputs.* }} und kein ${{ github.event.inputs.* }} in einem run:- oder script:-Block.
# Eingaben gehen nur über env: an Skripte, weil der Tag-Job contents: write trägt und ein
# Eingabewert in der Shell-Zeile sonst Code wäre.
# Aufruf: sh scripts/check-release-inputs.sh [workflow-ordner]
set -eu

dir=${1:-"$(CDPATH='' cd "$(dirname "$0")/.." && pwd)/.github/workflows"}
failed=0

for f in "$dir"/*release*.yml "$dir"/*release*.yaml "$dir"/*promote*.yml "$dir"/*promote*.yaml; do
    [ -f "$f" ] || continue
    awk -v name="$(basename "$f")" '
        function indent(s) { match(s, /^ */); return RLENGTH }
        function bad(s) { return s ~ /\$\{\{[[:space:]]*(github\.event\.)?inputs[.[]/ }
        {
            line = $0
            if (block && line !~ /^[[:space:]]*$/ && indent(line) <= keyindent) block = 0
            if (block) {
                if (bad(line)) { printf "%s:%d: Eingabe im Skriptblock, nur über env: (L1)\n", name, NR; found = 1 }
                next
            }
            if (match(line, /^[[:space:]]*(- )?(run|script):/)) {
                key = substr(line, 1, RLENGTH)
                rest = substr(line, RLENGTH + 1)
                keyindent = indent(key) + (key ~ /^[[:space:]]*- / ? 2 : 0)
                if (rest ~ /^[[:space:]]*[|>][-+0-9]*[[:space:]]*$/) { block = 1; next }
                if (bad(rest)) { printf "%s:%d: Eingabe im Skriptblock, nur über env: (L1)\n", name, NR; found = 1 }
            }
        }
        END { exit found ? 1 : 0 }
    ' "$f" || failed=1
done

exit $failed
