#!/bin/sh
# Wächter über den Release-Ablauf des Desktop-Läufers mit Setup (JanuaPort/januaport#2136).
# Reihenfolge build → sign → setup-build → setup-sign → publish, Rechte je Job, das Environment nur an den
# beiden Signierjobs, kein Repo-Code in Jobs mit id-token, Signaturprüfung vor dem Bau und ohne Schalter.
# Liest die Workflows in der Schreibweise dieses Repos (Jobs auf zwei, Schlüssel auf vier Leerzeichen).
# Aufruf: sh scripts/check-release-setup.sh [repo-wurzel]
set -eu

root=${1:-"$(CDPATH='' cd "$(dirname "$0")/.." && pwd)"}
workflow=$root/.github/workflows/desktop-runner-release.yml
pruefen=$root/desktop-runner/tools/signatur-pruefen.ps1
bauen=$root/desktop-runner/tools/setup-bauen.ps1
durchlauf=$root/desktop-runner/probe/setup-durchlauf.ps1
failed=0

fehler() {
    echo "check-release-setup: $1"
    failed=1
}

for datei in "$workflow" "$pruefen" "$bauen" "$durchlauf"; do
    [ -f "$datei" ] || { fehler "fehlt: ${datei#"$root"/}"; exit 1; }
done

# job <name>: die Zeilen des Jobs ohne Kommentarzeilen
job() {
    awk -v job="$1" '
        /^jobs:[[:space:]]*$/ { jobs = 1; next }
        jobs && /^  [A-Za-z0-9_-]+:[[:space:]]*$/ { name = $1; sub(/:$/, "", name); next }
        jobs && name == job && !/^[[:space:]]*#/ { print }
    ' "$workflow"
}
# wert <job> <schlüssel>: Wert eines Job-Schlüssels in derselben Zeile
wert() { job "$1" | sed -n "s/^    $2:[[:space:]]*//p"; }
# rechte <job>: der permissions-Block als sortierte Liste "recht=stufe"
rechte() {
    job "$1" | awk '
        /^    permissions:/ { block = 1; rest = $0; sub(/^    permissions:[[:space:]]*/, "", rest); if (rest != "") print rest; next }
        block && /^      [a-z-]+:/ { key = $1; sub(/:$/, "", key); print key "=" $2; next }
        { block = 0 }
    ' | LC_ALL=C sort | tr '\n' ' ' | sed 's/ $//'
}
# zeile <job> <regex>: erste Zeilennummer im Job, leer ohne Treffer
zeile() { job "$1" | grep -nE -- "$2" | head -n 1 | cut -d: -f1; }
hat() { job "$1" | grep -qE -- "$2"; }

[ "$(sed -n '/^permissions:/,/^jobs:/p' "$workflow" | grep -vE '^(permissions:|jobs:)?$')" = '  contents: read' ] ||
    fehler "Grundrechte des Workflows sind nicht nur contents: read"
! grep -q 'continue-on-error' "$workflow" || fehler "continue-on-error im Release"

for name in build sign setup-build setup-sign publish; do
    [ -n "$(job $name)" ] || fehler "Job $name fehlt"
done

for paar in sign:build setup-build:sign setup-sign:setup-build publish:setup-sign; do
    [ "$(wert "${paar%:*}" needs)" = "${paar#*:}" ] || fehler "${paar%:*} muss genau ${paar#*:} brauchen"
done

erwarte_rechte() { [ "$(rechte "$1")" = "$2" ] || fehler "Rechte von $1: '$(rechte "$1")' statt '$2'"; }
erwarte_rechte build ''
erwarte_rechte sign 'contents=read id-token=write'
erwarte_rechte setup-build 'contents=read'
erwarte_rechte setup-sign 'contents=read id-token=write'
erwarte_rechte publish 'attestations=write contents=write id-token=write'

erwarte_environment() {
    [ "$(wert "$1" environment)" = "$2" ] || fehler "Environment von $1 ist nicht '$2'"
    # Die mehrzeilige Form hat in der Schlüsselzeile keinen Wert.
    [ -n "$2" ] || ! hat "$1" '^    environment:' || fehler "$1 hat ein Environment"
}
erwarte_environment build ''
erwarte_environment sign release-signing
erwarte_environment setup-build ''
erwarte_environment setup-sign release-signing
erwarte_environment publish ''

# Wer signieren oder veröffentlichen darf, führt nichts aus dem Repo aus.
for name in sign setup-sign publish; do
    ! hat $name 'actions/checkout@|actions/setup-go@' || fehler "$name holt Repo oder Werkzeugkette"
    ! hat $name 'go (build|run|install|test)|\.ps1|desktop-runner/|scripts/' || fehler "$name führt Code aus dem Repo aus"
done

# Kein Schritt, der signiert, prüft oder veröffentlicht, ist bedingt.
for name in sign setup-sign publish; do
    ! hat $name '^[[:space:]]*(- )?if:' || fehler "$name hat bedingte Schritte"
done

# setup-build: erst beide Signaturen prüfen, dann genau diese Dateien einbetten, nichts davon bedingt.
pruefung=$(zeile setup-build '^        run: \./desktop-runner/tools/signatur-pruefen\.ps1 -Datei [^ ,]*desktop-runner\.exe, [^ ,]*jnpt-bedienfeld\.exe$')
bau=$(zeile setup-build '\./desktop-runner/tools/setup-bauen\.ps1 ')
if [ -z "$pruefung" ] || [ -z "$bau" ] || [ "$pruefung" -ge "$bau" ]; then
    fehler "setup-build prüft die Signaturen beider EXE nicht vor dem Bau"
else
    laeufer=$(job setup-build | sed -n 's/.*signatur-pruefen\.ps1 -Datei \([^ ,]*\), .*/\1/p')
    bedienfeld=$(job setup-build | sed -n 's/.*signatur-pruefen\.ps1 -Datei [^ ,]*, \([^ ,]*\)$/\1/p')
    hat setup-build "setup-bauen\.ps1 .*-Laeufer $laeufer -Bedienfeld $bedienfeld " ||
        fehler "setup-build bettet andere Dateien ein als die geprüften"
fi
! hat setup-build '^[[:space:]]*(- )?(if|shell: bash):' || fehler "setup-build hat bedingte Schritte"

# Die Prüfung lässt sich nicht abschalten, der Bau kennt keine Signatur, die CI-Probe nutzt dasselbe Bau-Skript.
! grep -qi '\[switch\]' "$pruefen" "$bauen" || fehler "Schalter in Signaturprüfung oder Bau-Skript"
! sed '/^[[:space:]]*#/d' "$bauen" | grep -qi 'signatur-pruefen\|AuthenticodeSignature' || fehler "die Signaturprüfung gehört vor das Bau-Skript, nicht hinein"
grep -q 'tools\\setup-bauen\.ps1' "$durchlauf" && ! grep -q -- "'-tags'\|-tags nutzlast" "$durchlauf" ||
    fehler "die CI-Probe baut das Setup nicht mit demselben Skript"

# setup-sign: nur das Setup liegt im Signierordner; die EXE kommen aus sign und werden nie neu signiert.
download() { job "$1" | awk -v name="$2" '$1 == "name:" && $2 == name { found = 1; next } found && $1 == "path:" { print $2; exit }'; }
[ "$(download setup-sign signed-windows-amd64)" = release ] || fehler "setup-sign lädt die signierten EXE nicht nach release"
[ "$(download setup-sign unsigned-setup-windows-amd64)" = setup ] || fehler "setup-sign lädt das Setup nicht nach setup"
[ "$(job setup-sign | sed -n 's/^ *files-folder: //p')" = '${{ github.workspace }}\setup' ] ||
    fehler "setup-sign signiert nicht nur den Ordner des Setups"

# setup-sign: Signatur und Herausgeber aller drei Dateien, unmittelbar danach die Summen über dieselbe Liste. Der Block
# steht wörtlich fest; eine Änderung daran gehört auch hierher.
block=$(cat <<'BLOCK'
          $namen = 'desktop-runner.exe', 'jnpt-bedienfeld.exe', 'JanuaPort-Setup.exe'
          foreach ($name in $namen) {
            $signatur = Get-AuthenticodeSignature -LiteralPath "release/$name"
            if ("$($signatur.Status)" -cne 'Valid') { throw "signature_invalid: $name" }
            $herausgeber = $signatur.SignerCertificate.GetNameInfo([Security.Cryptography.X509Certificates.X509NameType]::SimpleName, $false)
            if ($herausgeber -cne 'JanuaPort GmbH') { throw "publisher_invalid: $name" }
          }
          $sums = foreach ($name in $namen) {
BLOCK
)
case "$(job setup-sign)" in
    *"$block"*) ;;
    *) fehler "setup-sign prüft nicht Signatur und Herausgeber aller drei Dateien vor den Summen" ;;
esac
[ "$(job setup-sign | grep -c 'Get-FileHash')" -eq 1 ] || fehler "setup-sign bildet Summen an mehr als einer Stelle"

# publish: Gegenprobe vor der Provenance, drei Dateien in Provenance und Release.
hat publish '^        run: sha256sum --check --strict SHA256SUMS$' || fehler "publish prüft die Summen nicht streng"
gegen=$(zeile publish '^      - name: Gegenprobe')
herkunft=$(zeile publish 'actions/attest-build-provenance@')
if [ -z "$gegen" ] || [ -z "$herkunft" ] || [ "$gegen" -ge "$herkunft" ]; then
    fehler "publish ohne Gegenprobe vor der Provenance"
fi
for datei in desktop-runner.exe jnpt-bedienfeld.exe JanuaPort-Setup.exe; do
    hat publish "^            release/$datei\$" || fehler "Provenance ohne $datei"
    hat publish "for \(const name of \[.*'$datei'" || fehler "Release ohne $datei"
done

exit $failed
