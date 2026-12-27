#!/bin/sh
# Tabellentest für release-promote-check.sh (JanuaPort/januaport#1682): sh scripts/release-promote-check_test.sh
# Gegen JSON-Dateien im Format der GitHub-Release-API; kein Netz, kein gh.
set -eu
here="$(CDPATH='' cd "$(dirname "$0")" && pwd)"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fails=0
url=https://github.com/JanuaPort/januaport/issues/1682#issuecomment-1

# ALLE: Releases bis 1.2.0 (zwei EXE). MIT_SETUP: jedes spätere trägt zusätzlich das Setup (#2136).
ALLE='desktop-runner.exe jnpt-bedienfeld.exe SHA256SUMS provenance.jsonl'
MIT_SETUP='desktop-runner.exe jnpt-bedienfeld.exe JanuaPort-Setup.exe SHA256SUMS provenance.jsonl'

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

# Setup (#2136): bis 1.2.0 zwei EXE, danach Pflicht. Versionen werden als Zahlen verglichen.
rv() { rel "desktop-runner-v$1" false true "$2"; }
vorab setup_1_2_0_zwei_dateien    0 1.2.0 "$url" "$(rv 1.2.0 "$ALLE")"
vorab setup_0_10_0_zwei_dateien   0 0.10.0 "$url" "$(rv 0.10.0 "$ALLE")"
vorab setup_1_2_1_mit_setup       0 1.2.1 "$url" "$(rv 1.2.1 "$MIT_SETUP")"
vorab setup_2_0_0_mit_setup       0 2.0.0 "$url" "$(rv 2.0.0 "$MIT_SETUP")"
vorab setup_1_2_1_fehlt           1 1.2.1 "$url" "$(rv 1.2.1 "$ALLE")"
vorab setup_1_3_0_fehlt           1 1.3.0 "$url" "$(rv 1.3.0 "$ALLE")"
vorab setup_1_10_0_fehlt          1 1.10.0 "$url" "$(rv 1.10.0 "$ALLE")"
vorab setup_2_0_0_fehlt           1 2.0.0 "$url" "$(rv 2.0.0 "$ALLE")"
vorab setup_nur_statt_bedienfeld  1 1.3.0 "$url" "$(rv 1.3.0 'desktop-runner.exe JanuaPort-Setup.exe SHA256SUMS provenance.jsonl')"
# Ein Setup an einem alten Release stünde in keiner Summe und hätte keine geprüfte Herkunft.
vorab setup_an_altem_release      1 1.2.0 "$url" "$(rv 1.2.0 "$MIT_SETUP")"

# exe <version>: die EXE, deren Herkunft der Workflow prüft
exe() {
    name=$1 want=$2
    got=$(sh "$here/release-promote-check.sh" exe "$3" 2> "$tmp/err" | tr '\n' ' ') || got=fehler
    if [ "$got" = "$want" ]; then echo "ok   $name"; else echo "FAIL $name: '$got'"; cat "$tmp/err"; fails=1; fi
}
exe exe_bis_1_2_0 'desktop-runner.exe jnpt-bedienfeld.exe ' 1.2.0
exe exe_ab_1_2_1  'desktop-runner.exe jnpt-bedienfeld.exe JanuaPort-Setup.exe ' 1.2.1
if sh "$here/release-promote-check.sh" exe v1.3.0 > /dev/null 2>&1; then echo "FAIL exe_version_ungueltig"; fails=1; else echo "ok   exe_version_ungueltig"; fi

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

# summen <ordner>: die geladenen Dateien des Release, SHA256SUMS streng
# dateien -> Pfad eines Ordners mit den vier Dateien und passender SHA256SUMS
dateien() {
    d=$(mktemp -d "$tmp/dat.XXXXXX")
    echo runner > "$d/desktop-runner.exe"
    echo panel > "$d/jnpt-bedienfeld.exe"
    echo '{}' > "$d/provenance.jsonl"
    (cd "$d" && sha256sum --binary desktop-runner.exe jnpt-bedienfeld.exe > SHA256SUMS)
    echo "$d"
}
# summen <name> <want exit> <ordner> [version]
summen() {
    name=$1 want=$2
    if sh "$here/release-promote-check.sh" summen "${4-0.6.2}" "$3" > /dev/null 2> "$tmp/err"; then got=0; else got=1; fi
    if [ "$got" != "$want" ]; then echo "FAIL $name: want exit $want, got $got"; cat "$tmp/err"; fails=1; else echo "ok   $name"; fi
}
summen summen_passen 0 "$(dateien)"
d=$(dateien); sed 's/ \*/  /' "$d/SHA256SUMS" > "$d/s" && mv "$d/s" "$d/SHA256SUMS"
summen summen_textmodus 0 "$d"
d=$(dateien); echo anders > "$d/desktop-runner.exe"
summen summen_runner_getauscht 1 "$d"
d=$(dateien); echo anders > "$d/jnpt-bedienfeld.exe"
summen summen_bedienfeld_getauscht 1 "$d"
d=$(dateien); sed -i '/bedienfeld/d' "$d/SHA256SUMS"
summen summen_zeile_fehlt 1 "$d"
d=$(dateien); (cd "$d" && sha256sum --binary provenance.jsonl >> SHA256SUMS)
summen summen_zeile_zuviel 1 "$d"
d=$(dateien); (cd "$d" && sha256sum --binary desktop-runner.exe desktop-runner.exe > SHA256SUMS)
summen summen_name_doppelt 1 "$d"
d=$(dateien); sed -i 's| \*desktop-runner| *./desktop-runner|' "$d/SHA256SUMS"
summen summen_name_mit_pfad 1 "$d"
d=$(dateien); echo 'kein Eintrag' >> "$d/SHA256SUMS"
summen summen_formfehler 1 "$d"
d=$(dateien); : > "$d/SHA256SUMS"
summen summen_leer 1 "$d"
for datei in desktop-runner.exe jnpt-bedienfeld.exe SHA256SUMS provenance.jsonl; do
    d=$(dateien); rm "$d/$datei"
    summen "summen_ohne_$datei" 1 "$d"
done

# Mit Setup: drei EXE, drei Zeilen. setup_dateien -> Ordner
setup_dateien() {
    d=$(dateien)
    echo setup > "$d/JanuaPort-Setup.exe"
    (cd "$d" && sha256sum --binary desktop-runner.exe jnpt-bedienfeld.exe JanuaPort-Setup.exe > SHA256SUMS)
    echo "$d"
}
summen summen_drei_passen 0 "$(setup_dateien)" 1.2.1
d=$(setup_dateien); echo anders > "$d/JanuaPort-Setup.exe"
summen summen_setup_getauscht 1 "$d" 1.2.1
d=$(setup_dateien); sed -i '/Setup/d' "$d/SHA256SUMS"
summen summen_setup_zeile_fehlt 1 "$d" 1.2.1
d=$(setup_dateien); rm "$d/JanuaPort-Setup.exe"
summen summen_ohne_JanuaPort-Setup.exe 1 "$d" 1.2.1
summen summen_zwei_nach_1_2_0 1 "$(dateien)" 1.2.1
summen summen_drei_bei_1_2_0 1 "$(setup_dateien)" 1.2.0
d=$(setup_dateien); (cd "$d" && sha256sum --binary desktop-runner.exe jnpt-bedienfeld.exe jnpt-bedienfeld.exe > SHA256SUMS)
summen summen_drei_name_doppelt 1 "$d" 1.2.1
d=$(setup_dateien); sed -i 's|JanuaPort-Setup|januaport-setup|' "$d/SHA256SUMS"; cp "$d/JanuaPort-Setup.exe" "$d/januaport-setup.exe"
summen summen_setup_name_klein 1 "$d" 1.2.1
if sh "$here/release-promote-check.sh" summen v1.2.1 "$(setup_dateien)" > /dev/null 2>&1; then echo "FAIL summen_version_ungueltig"; fails=1; else echo "ok   summen_version_ungueltig"; fi

# nachher: Latest muss der gehobene Tag mit denselben Dateien sein (releases/latest)
geladen=$(dateien)
# latest <tag> <prerelease> [jq-Änderung] -> Pfad der JSON-Datei
latest() {
    f=$(mktemp "$tmp/latest.XXXXXX")
    for datei in $ALLE; do
        printf '{"name":"%s","digest":"sha256:%s"}\n' "$datei" "$(sha256sum "$geladen/$datei" | cut -d' ' -f1)"
    done | jq -s --arg tag "$1" --argjson pre "$2" '{tag_name: $tag, prerelease: $pre, draft: false, assets: .}' |
        jq "${3-.}" > "$f"
    echo "$f"
}
nachher() {
    name=$1 want=$2
    if sh "$here/release-promote-check.sh" nachher "$3" "$4" "$geladen" > /dev/null 2> "$tmp/err"; then got=0; else got=1; fi
    if [ "$got" != "$want" ]; then echo "FAIL $name: want exit $want, got $got"; cat "$tmp/err"; fails=1; else echo "ok   $name"; fi
}
nachher latest_ist_gehobener_tag 0 0.6.2 "$(latest desktop-runner-v0.6.2 false)"
nachher latest_zusatz_asset_ok   0 0.6.2 "$(latest desktop-runner-v0.6.2 false '.assets += [{name: "extra.txt"}]')"
nachher latest_ist_anderer_tag   1 0.6.2 "$(latest desktop-runner-v0.6.1 false)"
nachher latest_ist_anderes_modul 1 0.6.2 "$(latest script-runner-v0.6.2 false)"
nachher latest_noch_pre_release  1 0.6.2 "$(latest desktop-runner-v0.6.2 true)"
nachher latest_json_kaputt       1 0.6.2 "$tmp/kaputt.json"
# Ab 1.2.1 gehört das Setup zum Vergleich; ein Release bis 1.2.0 taugt weiter mit vier Dateien.
geladen_alt=$geladen
geladen=$(setup_dateien)
# mit_setup <tag> [jq-Änderung]
mit_setup() {
    f=$(mktemp "$tmp/latest.XXXXXX")
    for datei in $MIT_SETUP; do
        printf '{"name":"%s","digest":"sha256:%s"}\n' "$datei" "$(sha256sum "$geladen/$datei" | cut -d' ' -f1)"
    done | jq -s --arg tag "$1" '{tag_name: $tag, prerelease: false, draft: false, assets: .}' | jq "${2-.}" > "$f"
    echo "$f"
}
nachher latest_mit_setup        0 1.2.1 "$(mit_setup desktop-runner-v1.2.1)"
nachher latest_setup_anders     1 1.2.1 "$(mit_setup desktop-runner-v1.2.1 '(.assets[] | select(.name == "JanuaPort-Setup.exe") | .digest) = "sha256:00"')"
nachher latest_setup_fehlt      1 1.2.1 "$(mit_setup desktop-runner-v1.2.1 'del(.assets[] | select(.name == "JanuaPort-Setup.exe"))')"
nachher latest_setup_doppelt    1 1.2.1 "$(mit_setup desktop-runner-v1.2.1 '.assets += [.assets[2]]')"
geladen=$geladen_alt
i=0
for datei in $ALLE; do
    nachher "latest_${datei}_anders" 1 0.6.2 "$(latest desktop-runner-v0.6.2 false ".assets[$i].digest = \"sha256:00\"")"
    i=$((i + 1))
done
nachher latest_ohne_digest       1 0.6.2 "$(latest desktop-runner-v0.6.2 false 'del(.assets[0].digest)')"
nachher latest_digest_null       1 0.6.2 "$(latest desktop-runner-v0.6.2 false '.assets[0].digest = null')"
nachher latest_asset_fehlt       1 0.6.2 "$(latest desktop-runner-v0.6.2 false 'del(.assets[1])')"
nachher latest_asset_doppelt     1 0.6.2 "$(latest desktop-runner-v0.6.2 false '.assets += [.assets[0]]')"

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

# Der Workflow gibt die Version weiter, lädt das Setup und prüft die Herkunft jeder EXE aus "exe".
workflow="$here/../.github/workflows/desktop-runner-promote.yml"
enthaelt() {
    if grep -qF -- "$2" "$workflow"; then echo "ok   $1"; else echo "FAIL $1: '$2' fehlt im Promote-Workflow"; fails=1; fi
}
enthaelt workflow_laedt_setup '-p JanuaPort-Setup.exe'
enthaelt workflow_summen_mit_version 'release-promote-check.sh summen "$INPUT_VERSION" "$files"'
enthaelt workflow_exe_liste 'exe=$(sh scripts/release-promote-check.sh exe "$INPUT_VERSION")'
enthaelt workflow_herkunft_je_exe 'for name in $exe; do'

exit $fails
