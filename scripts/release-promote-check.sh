#!/bin/sh
# Prüflogik des Promote-Workflows desktop-runner-promote.yml (JanuaPort/januaport#1682).
# Die Eingaben kommen im Workflow nur über env: (L1); gh liefert die Release-JSON, dieses
# Skript entscheidet nur. Ohne Netz testbar (scripts/release-promote-check_test.sh).
#   tag     <version> <po_freigabe>                  Eingaben prüfen, Tag-Namen auf stdout (vor jedem API-Pfad)
#   vorab   <version> <po_freigabe> <release.json>   Release prüfen, bei Erfolg Release-ID auf stdout
#   notiz   <po_freigabe> <release.json>             neuer Release-Text: alte Notizen + Freigabe-Zeile
#   summen  <ordner>                                 geladene Dateien vollständig, SHA256SUMS passt zu beiden EXE
#   nachher <version> <latest.json> <ordner>         releases/latest ist der gehobene Tag mit denselben Dateien
# Die Herkunft der EXE prüft der Workflow selbst (gh attestation verify, braucht Netz).
set -eu

tag_prefix=desktop-runner-v
assets='desktop-runner.exe jnpt-bedienfeld.exe SHA256SUMS provenance.jsonl'

fail() {
    echo "release-promote-check: $1" >&2
    exit 1
}

# Zeilenweise prüfen: grep -x auf einem Wert mit Zeilenumbruch träfe sonst eine Zeile davon.
is_match() { [ "$(printf '%s\n' "$2" | wc -l)" -eq 1 ] && printf '%s\n' "$2" | grep -Eq "$1"; }

check_version() { is_match '^[0-9]+\.[0-9]+\.[0-9]+$' "$1" || fail "version_invalid"; }

# Die URL landet in Job-Summary und Release-Text: nur https, keine Zeichen, die dort Markup oder
# Zeilen öffnen (Leerzeichen, Anführungszeichen, <>, [], Backticks, Backslash).
check_freigabe() {
    [ "${#1}" -le 500 ] || fail "po_freigabe_invalid"
    is_match '^https://[A-Za-z0-9._~:/?#@!$&()*+,;=%-]+$' "$1" || fail "po_freigabe_invalid"
}

release_json() { jq -e . "$1" > /dev/null 2>&1 || fail "json_invalid"; }

tag() {
    [ $# -eq 2 ] || fail "usage: tag <version> <po_freigabe>"
    check_version "$1"
    check_freigabe "$2"
    printf '%s\n' "$tag_prefix$1"
}

vorab() {
    [ $# -eq 3 ] || fail "usage: vorab <version> <po_freigabe> <release.json>"
    check_version "$1"
    check_freigabe "$2"
    release_json "$3"
    [ "$(jq -r '.tag_name' "$3")" = "$tag_prefix$1" ] || fail "tag_mismatch"
    [ "$(jq -r '.draft' "$3")" = false ] || fail "release_is_draft"
    [ "$(jq -r '.prerelease' "$3")" = true ] || fail "release_not_prerelease"
    for asset in $assets; do
        jq -e --arg a "$asset" 'any(.assets[]?; .name == $a)' "$3" > /dev/null || fail "asset_missing:$asset"
    done
    jq -r '.id' "$3"
}

notiz() {
    [ $# -eq 2 ] || fail "usage: notiz <po_freigabe> <release.json>"
    check_freigabe "$1"
    release_json "$2"
    old=$(jq -r '.body // ""' "$2")
    line="Auf Latest gehoben, PO-Freigabe: $1"
    if [ -n "$old" ]; then printf '%s\n\n%s\n' "$old" "$line"; else printf '%s\n' "$line"; fi
}

summen() {
    [ $# -eq 1 ] || fail "usage: summen <ordner>"
    for asset in $assets; do
        [ -f "$1/$asset" ] || fail "file_missing:$asset"
    done
    # Genau die beiden EXE, je einmal und ohne Pfad: sha256sum --check prüft nur, was in der Liste steht.
    names=$(sed -nE 's/^[0-9a-f]{64} [ *](desktop-runner\.exe|jnpt-bedienfeld\.exe)$/\1/p' "$1/SHA256SUMS" | sort)
    [ "$(wc -l < "$1/SHA256SUMS")" -eq 2 ] && [ "$names" = "desktop-runner.exe
jnpt-bedienfeld.exe" ] || fail "sums_invalid"
    (cd "$1" && sha256sum --check --strict SHA256SUMS > /dev/null) || fail "sums_mismatch"
}

nachher() {
    [ $# -eq 3 ] || fail "usage: nachher <version> <latest.json> <ordner>"
    check_version "$1"
    release_json "$2"
    [ "$(jq -r '.tag_name' "$2")" = "$tag_prefix$1" ] || fail "latest_is_other_tag"
    [ "$(jq -r '.prerelease' "$2")" = false ] || fail "latest_is_prerelease"
    # GitHub nennt je Datei einen Digest; fehlt er oder steht die Datei nicht genau einmal da, ist das ein Fehler.
    for asset in $assets; do
        [ -f "$3/$asset" ] || fail "file_missing:$asset"
        local_sum=$(sha256sum < "$3/$asset" | cut -d' ' -f1)
        remote=$(jq -r --arg a "$asset" '[.assets[]? | select(.name == $a) | .digest] | if length == 1 then .[0] // "" else "" end' "$2")
        [ "$remote" = "sha256:$local_sum" ] || fail "asset_changed:$asset"
    done
}

[ $# -ge 1 ] || fail "usage: tag|vorab|notiz|summen|nachher ..."
mode=$1
shift
case $mode in
    tag | vorab | notiz | summen | nachher) "$mode" "$@" ;;
    *) fail "unknown mode" ;;
esac
