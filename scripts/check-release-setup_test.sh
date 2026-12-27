#!/bin/sh
# Tabellentest für check-release-setup.sh (JanuaPort/januaport#2136): sh scripts/check-release-setup_test.sh
# Der echte Stand muss bestehen, jede Verfälschung einer Kopie muss rot werden. Zuletzt läuft die Gegenprobe
# des Jobs publish selbst gegen Testdateien.
set -eu
here="$(CDPATH='' cd "$(dirname "$0")" && pwd)"
repo="$here/.."
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fails=0
wf=.github/workflows/desktop-runner-release.yml
pruefen=desktop-runner/tools/signatur-pruefen.ps1
bauen=desktop-runner/tools/setup-bauen.ps1
durchlauf=desktop-runner/probe/setup-durchlauf.ps1

# kopie -> neue Kopie der geprüften Dateien
kopie() {
    d=$(mktemp -d "$tmp/repo.XXXXXX")
    for f in $wf $pruefen $bauen $durchlauf; do
        mkdir -p "$d/$(dirname "$f")"
        cp "$repo/$f" "$d/$f" 2> /dev/null || :
    done
    echo "$d"
}
# pruefe <name> <want exit> <wurzel>
pruefe() {
    if sh "$here/check-release-setup.sh" "$3" > "$tmp/out" 2>&1; then got=0; else got=1; fi
    if [ "$got" != "$2" ]; then echo "FAIL $1: want exit $2, got $got"; cat "$tmp/out"; fails=1; else echo "ok   $1"; fi
}
# verfaelscht <name> <datei> <awk-Programm>: das Programm muss die Datei wirklich ändern
verfaelscht() {
    d=$(kopie)
    awk "$3" "$d/$2" > "$tmp/neu" 2> /dev/null || :
    if cmp -s "$tmp/neu" "$d/$2"; then echo "FAIL $1: Verfälschung trifft nichts"; fails=1; return; fi
    cp "$tmp/neu" "$d/$2"
    pruefe "$1" 1 "$d"
}
# im <job> <regex> <aktion>: awk-Programm, das nur in diesem Job wirkt
im() {
    printf '/^  [A-Za-z0-9_-]+:[[:space:]]*$/ { job = $1 } job == "%s:" && /%s/ { %s } { print }' "$1" "$2" "$3"
}

pruefe echter_stand 0 "$repo"
pruefe unveraenderte_kopie 0 "$(kopie)"

# Signaturprüfung vor dem Bau
verfaelscht pruefung_fehlt "$wf" '/signatur-pruefen/ { next } { print }'
verfaelscht pruefung_nur_eine_exe "$wf" '/signatur-pruefen/ { sub(/, [^ ]*jnpt-bedienfeld\.exe/, "") } { print }'
verfaelscht pruefung_nach_dem_bau "$wf" '/signatur-pruefen/ { merke = $0; next } /setup-bauen/ { print; print merke; next } { print }'
verfaelscht pruefung_andere_dateien "$wf" '/signatur-pruefen/ { gsub(/signiert\//, "anderswo/") } { print }'
verfaelscht pruefung_bedingt "$wf" '/run: .*signatur-pruefen/ { print "        if: false" } { print }'
verfaelscht pruefung_ohne_folgen "$wf" '/run: .*signatur-pruefen/ { print "        continue-on-error: true" } { print }'
verfaelscht schalter_in_der_pruefung "$pruefen" '{ print } /^param/ { print "    [switch]$Ueberspringen," }'
verfaelscht schalter_im_bau "$bauen" '{ print } /^param/ { print "    [switch]$OhnePruefung," }'
verfaelscht pruefung_im_bau_skript "$bauen" '{ print } END { print "Get-AuthenticodeSignature $Laeufer" }'
verfaelscht probe_baut_selbst "$durchlauf" '{ sub(/tools\\setup-bauen\.ps1/, "tools\\anderes.ps1") } { print }'

# Reihenfolge, Rechte, Environment
verfaelscht setup_sign_ohne_setup_build "$wf" "$(im setup-sign '^    needs:' 'sub(/setup-build/, "sign")')"
verfaelscht publish_ohne_setup_sign "$wf" "$(im publish '^    needs:' 'sub(/setup-sign/, "sign")')"
verfaelscht setup_build_vor_signatur "$wf" "$(im setup-build '^    needs:' 'sub(/sign$/, "build")')"
verfaelscht setup_build_mit_environment "$wf" "$(im setup-build '^    runs-on:' 'print "    environment: release-signing"')"
verfaelscht setup_build_mit_id_token "$wf" "$(im setup-build '^      contents: read' 'print "      id-token: write"')"
verfaelscht setup_build_schreibt "$wf" "$(im setup-build '^      contents: read' 'sub(/read/, "write")')"
verfaelscht setup_sign_ohne_environment "$wf" "$(im setup-sign '^    environment:' 'next')"
verfaelscht setup_sign_mehr_rechte "$wf" "$(im setup-sign '^      contents: read' 'sub(/read/, "write")')"
verfaelscht publish_mit_environment "$wf" "$(im publish '^    runs-on:' 'print "    environment: release-signing"')"
verfaelscht grundrechte_schreiben "$wf" '/^permissions:/ { oben = 1 } oben && /contents: read/ { sub(/read/, "write"); oben = 0 } { print }'

# Kein Repo-Code in Signierjobs und publish
for job in sign setup-sign publish; do
    verfaelscht "checkout_in_$job" "$wf" "$(im $job '^    steps:' 'print; print "      - uses: actions/checkout@11d5960a326750d5838078e36cf38b85af677262"; next')"
done
verfaelscht repo_skript_in_setup_sign "$wf" "$(im setup-sign '^    steps:' 'print; print "      - run: ./desktop-runner/tools/x.ps1"; next')"
verfaelscht bau_in_setup_sign "$wf" "$(im setup-sign '^    steps:' 'print; print "      - run: go build ./..."; next')"

# Signierordner
verfaelscht signierordner_mit_exe "$wf" "$(im setup-sign 'files-folder:' 'sub(/setup$/, "release")')"
verfaelscht setup_neben_den_exe "$wf" "$(im setup-sign '^          path: setup$' 'sub(/setup$/, "release")')"

# Signatur und Herausgeber aller drei Dateien vor den Summen
verfaelscht summen_ohne_signatur "$wf" "$(im setup-sign 'signatur[.]Status' 'next')"
verfaelscht summen_ohne_herausgeber "$wf" "$(im setup-sign 'publisher_invalid' 'next')"
verfaelscht summen_anderer_herausgeber "$wf" "$(im setup-sign 'publisher_invalid' 'sub(/JanuaPort GmbH/, "JanuaPort")')"
for exe in desktop-runner jnpt-bedienfeld JanuaPort-Setup; do
    verfaelscht "pruefung_laesst_${exe}_aus" "$wf" "$(im setup-sign 'foreach .[$]name in [$]namen. [{]$' "if (!n++) sub(/namen/, \"namen -ne '$exe.exe'\")")"
done
verfaelscht pruefung_nach_den_summen "$wf" "$(im setup-sign '^          [$]namen = ' 'print "          $sums = foreach ($name in $namen) { (Get-FileHash release/$name).Hash }"')"
verfaelscht setup_sign_bedingt "$wf" "$(im setup-sign '^      - name: Signatursonde' 'print; print "        if: false"; next')"

# publish
verfaelscht summenprobe_ohne_folgen "$wf" "$(im publish 'run: sha256sum' 'sub(/$/, " || true")')"
verfaelscht gegenprobe_bedingt "$wf" "$(im publish '^      - name: Gegenprobe' 'print; print "        if: false"; next')"
verfaelscht setup_build_environment_mehrzeilig "$wf" "$(im setup-build '^    runs-on:' 'print "    environment:"; print "      name: release-signing"')"
verfaelscht gegenprobe_fehlt "$wf" "$(im publish '^      - name: Gegenprobe' 'sub(/Gegenprobe/, "Sonstiges")')"
verfaelscht provenance_ohne_setup "$wf" "$(im publish '^            release.JanuaPort-Setup.exe$' 'next')"
verfaelscht release_ohne_setup "$wf" "$(im publish 'for \(const name of' 'sub(/.JanuaPort-Setup\.exe., /, "")')"

# Die Gegenprobe des Jobs publish, wie sie dort steht.
awk '
    /^      - name:/ { active = index($0, "Gegenprobe") > 0 }
    /^        run: [|]/ && active { body = 1; next }
    body && /^          / { print substr($0, 11); next }
    body && /^[[:space:]]*$/ { print ""; next }
    body { exit }
' "$repo/$wf" > "$tmp/gegenprobe.sh"
[ -s "$tmp/gegenprobe.sh" ] || { echo "FAIL gegenprobe_block: nicht gefunden"; exit 1; }

# dateien -> Ordner mit zwei EXE und einem Setup, das beide enthält
dateien() {
    d=$(mktemp -d "$tmp/dat.XXXXXX")
    head -c 70000 /dev/urandom > "$d/desktop-runner.exe"
    head -c 50000 /dev/urandom > "$d/jnpt-bedienfeld.exe"
    { head -c 1000 /dev/urandom; cat "$d/desktop-runner.exe"; head -c 17 /dev/urandom; cat "$d/jnpt-bedienfeld.exe"
        head -c 999 /dev/urandom; } > "$d/JanuaPort-Setup.exe"
    echo "$d"
}
# gegenprobe <name> <want exit> <ordner>
gegenprobe() {
    if (cd "$3" && bash -e "$tmp/gegenprobe.sh") > "$tmp/out" 2>&1; then got=0; else got=1; fi
    if [ "$got" != "$2" ]; then echo "FAIL $1: want exit $2, got $got"; cat "$tmp/out"; fails=1; else echo "ok   $1"; fi
}
# kippe <datei> <position>: genau ein Byte ändern
kippe() {
    alt=$(od -An -tu1 -j "$2" -N 1 "$1" | tr -d ' ')
    printf "\\$(printf '%03o' $(((alt + 1) % 256)))" | dd of="$1" bs=1 seek="$2" conv=notrunc 2> /dev/null
}

gegenprobe gegenprobe_passt 0 "$(dateien)"
d=$(dateien); kippe "$d/JanuaPort-Setup.exe" 1500
gegenprobe gegenprobe_ein_byte_im_laeufer 1 "$d"
d=$(dateien); kippe "$d/JanuaPort-Setup.exe" 100000
gegenprobe gegenprobe_ein_byte_im_bedienfeld 1 "$d"
d=$(dateien); kippe "$d/jnpt-bedienfeld.exe" 0
gegenprobe gegenprobe_andere_exe 1 "$d"
d=$(dateien); : > "$d/desktop-runner.exe"
gegenprobe gegenprobe_leere_exe 1 "$d"
d=$(dateien); rm "$d/jnpt-bedienfeld.exe"
gegenprobe gegenprobe_exe_fehlt 1 "$d"

exit $fails
