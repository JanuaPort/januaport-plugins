#!/bin/sh
# Tabellentest für release-promote-check.sh (JanuaPort/januaport#1682): sh scripts/release-promote-check_test.sh
# Gegen JSON-Dateien im Format der GitHub-Release-API; kein Netz, kein gh.
set -eu
here="$(CDPATH='' cd "$(dirname "$0")" && pwd)"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fails=0
url=https://github.com/JanuaPort/januaport/issues/1682#issuecomment-1

ALLE='desktop-runner.exe jnpt-bedienfeld.exe SHA256SUMS provenance.jsonl'

# rel <tag> <draft> <prerelease> <assets> [body] -> Pfad der JSON-Datei
rel() {
    f=$(mktemp "$tmp/rel.XXXXXX")
    jq -n --arg tag "$1" --argjson draft "$2" --argjson pre "$3" --arg assets "$4" --arg body "${5-Notiz}" \
        '{id: 4711, tag_name: $tag, draft: $draft, prerelease: $pre, body: $body,
          assets: ($assets | split(" ") | map(select(. != "")) | map({name: .}))}' > "$f"
    echo "$f"
}

# vorab <name> <want exit> <version> <po_freigabe> <json>
vorab() {
    name=$1 want=$2
    if out=$(sh "$here/release-promote-check.sh" vorab "$3" "$4" "$5" 2> "$tmp/err"); then got=0; else got=1; fi
    if [ "$got" != "$want" ]; then
        echo "FAIL $name: want exit $want, got $got"; cat "$tmp/err"; fails=1; return
    fi
    if [ "$want" = 0 ] && [ "$out" != 4711 ]; then echo "FAIL $name: Release-ID $out"; fails=1; return; fi
    if [ "$want" = 1 ] && [ ! -s "$tmp/err" ]; then echo "FAIL $name: Abbruch ohne Meldung"; fails=1; return; fi
    echo "ok   $name"
}

vorab pre_release_komplett      0 0.6.2 "$url" "$(rel desktop-runner-v0.6.2 false true "$ALLE")"
vorab schon_latest              1 0.6.2 "$url" "$(rel desktop-runner-v0.6.2 false false "$ALLE")"
vorab noch_draft                1 0.6.2 "$url" "$(rel desktop-runner-v0.6.2 true true "$ALLE")"
vorab anderer_tag               1 0.6.2 "$url" "$(rel desktop-runner-v0.6.3 false true "$ALLE")"
vorab fremdes_modul             1 0.6.2 "$url" "$(rel script-runner-v0.6.2 false true "$ALLE")"
vorab asset_exe_fehlt           1 0.6.2 "$url" "$(rel desktop-runner-v0.6.2 false true 'jnpt-bedienfeld.exe SHA256SUMS provenance.jsonl')"
vorab asset_bedienfeld_fehlt    1 0.6.2 "$url" "$(rel desktop-runner-v0.6.2 false true 'desktop-runner.exe SHA256SUMS provenance.jsonl')"
vorab asset_summen_fehlen       1 0.6.2 "$url" "$(rel desktop-runner-v0.6.2 false true 'desktop-runner.exe jnpt-bedienfeld.exe provenance.jsonl')"
vorab asset_provenance_fehlt    1 0.6.2 "$url" "$(rel desktop-runner-v0.6.2 false true 'desktop-runner.exe jnpt-bedienfeld.exe SHA256SUMS')"
vorab keine_assets              1 0.6.2 "$url" "$(rel desktop-runner-v0.6.2 false true '')"
vorab zusatz_assets_ok          0 0.6.2 "$url" "$(rel desktop-runner-v0.6.2 false true "$ALLE extra.txt")"

good=$(rel desktop-runner-v0.6.2 false true "$ALLE")
vorab version_mit_v             1 v0.6.2 "$url" "$good"
vorab version_zweiteilig        1 0.6 "$url" "$good"
vorab version_suffix            1 0.6.2-rc1 "$url" "$good"
vorab version_leer              1 '' "$url" "$good"
vorab version_injection         1 '0.6.2; id' "$url" "$good"

# PO-Freigabe: Pflicht, https-URL (Ilka, #1682)
vorab freigabe_leer             1 0.6.2 '' "$good"
vorab freigabe_http             1 0.6.2 'http://github.com/x' "$good"
vorab freigabe_kein_url         1 0.6.2 'PO hat zugestimmt' "$good"
vorab freigabe_nur_schema       1 0.6.2 'https://' "$good"
vorab freigabe_mit_leerzeichen  1 0.6.2 'https://github.com/x y' "$good"
vorab freigabe_zeilenumbruch    1 0.6.2 'https://github.com/x
Zusatz' "$good"
vorab freigabe_html             1 0.6.2 'https://x.example/"><script>' "$good"
vorab freigabe_markdown_link    1 0.6.2 'https://x.example/[a](b)' "$good"
vorab freigabe_zu_lang          1 0.6.2 "https://x.example/$(printf 'a%.0s' $(seq 1 600))" "$good"
vorab freigabe_ok_mit_anker     0 0.6.2 'https://claude.ai/code/session_01ABC?x=1&y=2#c-7416915700' "$good"

# kaputte JSON-Antwort
printf 'nicht json' > "$tmp/kaputt.json"
vorab json_kaputt               1 0.6.2 "$url" "$tmp/kaputt.json"
vorab json_fehlt                1 0.6.2 "$url" "$tmp/gibt-es-nicht.json"

# notiz: bestehende Release-Notes plus Zeile mit PO-Freigabe
want="Notiz

Auf Latest gehoben, PO-Freigabe: $url"
got=$(sh "$here/release-promote-check.sh" notiz "$url" "$good")
if [ "$got" = "$want" ]; then echo "ok   notiz_haengt_freigabe_an"; else echo "FAIL notiz_haengt_freigabe_an: $got"; fails=1; fi
leer=$(rel desktop-runner-v0.6.2 false true "$ALLE" '')
got=$(sh "$here/release-promote-check.sh" notiz "$url" "$leer")
if [ "$got" = "Auf Latest gehoben, PO-Freigabe: $url" ]; then echo "ok   notiz_ohne_alte_notizen"; else echo "FAIL notiz_ohne_alte_notizen: $got"; fails=1; fi
if sh "$here/release-promote-check.sh" notiz 'ftp://x' "$good" > /dev/null 2>&1; then echo "FAIL notiz_ungueltige_freigabe"; fails=1; else echo "ok   notiz_ungueltige_freigabe"; fi

# nachher: Latest muss der gehobene Tag sein (releases/latest)
latest() { f=$(mktemp "$tmp/latest.XXXXXX"); jq -n --arg tag "$1" --argjson pre "$2" '{tag_name: $tag, prerelease: $pre, draft: false}' > "$f"; echo "$f"; }
nachher() {
    name=$1 want=$2
    if sh "$here/release-promote-check.sh" nachher "$3" "$4" > /dev/null 2> "$tmp/err"; then got=0; else got=1; fi
    if [ "$got" != "$want" ]; then echo "FAIL $name: want exit $want, got $got"; cat "$tmp/err"; fails=1; else echo "ok   $name"; fi
}
nachher latest_ist_gehobener_tag 0 0.6.2 "$(latest desktop-runner-v0.6.2 false)"
nachher latest_ist_anderer_tag   1 0.6.2 "$(latest desktop-runner-v0.6.1 false)"
nachher latest_ist_anderes_modul 1 0.6.2 "$(latest script-runner-v0.6.2 false)"
nachher latest_noch_pre_release  1 0.6.2 "$(latest desktop-runner-v0.6.2 true)"
nachher latest_json_kaputt       1 0.6.2 "$tmp/kaputt.json"

# tag: prüft beide Eingaben, bevor der Tag-Name in einen API-Pfad geht
tagmode() {
    name=$1 want=$2 wanttag=$3
    if out=$(sh "$here/release-promote-check.sh" tag "$4" "$5" 2> "$tmp/err"); then got=0; else got=1; fi
    if [ "$got" != "$want" ]; then echo "FAIL $name: want exit $want, got $got"; fails=1
    elif [ "$want" = 0 ] && [ "$out" != "$wanttag" ]; then echo "FAIL $name: Tag $out"; fails=1
    else echo "ok   $name"; fi
}
tagmode tag_name_aus_version   0 desktop-runner-v0.6.2 0.6.2 "$url"
tagmode tag_version_ungueltig  1 - '0.6.2/../x' "$url"
tagmode tag_version_leer       1 - '' "$url"
tagmode tag_freigabe_leer      1 - 0.6.2 ''
tagmode tag_freigabe_http      1 - 0.6.2 'http://x.example/a'

# unbekannter Modus
if sh "$here/release-promote-check.sh" quatsch > /dev/null 2>&1; then echo "FAIL modus_unbekannt"; fails=1; else echo "ok   modus_unbekannt"; fi

exit $fails
