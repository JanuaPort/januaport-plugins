#!/bin/sh
# Prüflogik des Promote-Workflows desktop-runner-promote.yml (JanuaPort/januaport#1682).
# Die Eingaben kommen im Workflow nur über env: (L1); gh liefert die Release-JSON, dieses
# Skript entscheidet nur. Ohne Netz testbar (scripts/release-promote-check_test.sh).
#   tag     <version> <po_freigabe>                  Eingaben prüfen, Tag-Namen auf stdout (vor jedem API-Pfad)
#   vorab   <version> <po_freigabe> <release.json>   Release prüfen, bei Erfolg Release-ID auf stdout
#   notiz   <po_freigabe> <release.json>             neuer Release-Text: alte Notizen + Freigabe-Zeile
#   exe     <version>                                EXE dieses Release, eine je Zeile (für die Herkunftsprüfung)
#   summen  <version> <ordner>                       geladene Dateien vollständig, SHA256SUMS passt zu jeder EXE
#   nachher <version> <latest.json> <ordner>         releases/latest ist der gehobene Tag mit denselben Dateien
# Bis 1.2.0 hat ein Release zwei EXE; jedes spätere trägt zusätzlich JanuaPort-Setup.exe (#2136).
# Die Herkunft der EXE prüft der Workflow selbst (gh attestation verify, braucht Netz).
set -eu

tag_prefix=desktop-runner-v
setup=JanuaPort-Setup.exe
letzte_ohne_setup=1.2.0

fail() {
    echo "release-promote-check: $1" >&2
    exit 1
}

# Zeilenweise prüfen: grep -x auf einem Wert mit Zeilenumbruch träfe sonst eine Zeile davon.
is_match() { [ "$(printf '%s\n' "$2" | wc -l)" -eq 1 ] && printf '%s\n' "$2" | grep -Eq "$1"; }

check_version() { is_match '^[0-9]+\.[0-9]+\.[0-9]+$' "$1" || fail "version_invalid"; }

# Alle drei Funktionen erwarten eine geprüfte Version.
mit_setup() { [ "$(printf '%s\n' "$letzte_ohne_setup" "$1" | sort -V | tail -n 1)" != "$letzte_ohne_setup" ]; }
programme() {
    printf '%s\n' desktop-runner.exe jnpt-bedienfeld.exe
    if mit_setup "$1"; then printf '%s\n' "$setup"; fi
}
dateien() {
    programme "$1"
    printf '%s\n' SHA256SUMS provenance.jsonl
}
hat_asset() { jq -e --arg a "$1" 'any(.assets[]?; .name == $a)' "$2" > /dev/null; }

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
    for asset in $(dateien "$1"); do
        hat_asset "$asset" "$3" || fail "asset_missing:$asset"
    done
    # Ein Setup an einem älteren Release stünde in keiner Summe und hätte keine geprüfte Herkunft.
    if ! mit_setup "$1" && hat_asset "$setup" "$3"; then fail "asset_unexpected:$setup"; fi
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

exe() {
    [ $# -eq 1 ] || fail "usage: exe <version>"
    check_version "$1"
    programme "$1"
}

summen() {
    [ $# -eq 2 ] || fail "usage: summen <version> <ordner>"
    check_version "$1"
    for asset in $(dateien "$1"); do
        [ -f "$2/$asset" ] || fail "file_missing:$asset"
    done
    # Genau die EXE dieses Release, je einmal und ohne Pfad: sha256sum --check prüft nur, was in der Liste steht.
    names=$(sed -nE 's/^[0-9a-f]{64} [ *](desktop-runner\.exe|jnpt-bedienfeld\.exe|JanuaPort-Setup\.exe)$/\1/p' "$2/SHA256SUMS" | LC_ALL=C sort)
    [ "$(wc -l < "$2/SHA256SUMS")" -eq "$(programme "$1" | wc -l)" ] && [ "$names" = "$(programme "$1" | LC_ALL=C sort)" ] ||
        fail "sums_invalid"
    (cd "$2" && sha256sum --check --strict SHA256SUMS > /dev/null) || fail "sums_mismatch"
}

nachher() {
    [ $# -eq 3 ] || fail "usage: nachher <version> <latest.json> <ordner>"
    check_version "$1"
    release_json "$2"
    [ "$(jq -r '.tag_name' "$2")" = "$tag_prefix$1" ] || fail "latest_is_other_tag"
    [ "$(jq -r '.prerelease' "$2")" = false ] || fail "latest_is_prerelease"
    # GitHub nennt je Datei einen Digest; fehlt er oder steht die Datei nicht genau einmal da, ist das ein Fehler.
    for asset in $(dateien "$1"); do
        [ -f "$3/$asset" ] || fail "file_missing:$asset"
        local_sum=$(sha256sum < "$3/$asset" | cut -d' ' -f1)
        remote=$(jq -r --arg a "$asset" '[.assets[]? | select(.name == $a) | .digest] | if length == 1 then .[0] // "" else "" end' "$2")
        [ "$remote" = "sha256:$local_sum" ] || fail "asset_changed:$asset"
    done
}

[ $# -ge 1 ] || fail "usage: tag|vorab|notiz|exe|summen|nachher ..."
mode=$1
shift
case $mode in
    tag | vorab | notiz | exe | summen | nachher) "$mode" "$@" ;;
    *) fail "unknown mode" ;;
esac
