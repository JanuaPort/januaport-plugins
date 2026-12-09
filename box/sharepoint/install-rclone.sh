#!/bin/sh
# install-rclone.sh — rclone als statisches Binary aus dem offiziellen GitHub-Release.
# Debian-apt liefert 1.60 — zu alt: der Client-Credentials-Fluss kam mit 1.69.0
# (Changelog 2025-01-12).
#
# Die SHA-256 steht je gepinnter Version HIER im Skript, nicht in der SHA256SUMS derselben
# Release-URL: Wer das Zip austauscht, tauscht dort auch die Summen aus (JanuaPort/januaport#1784).
# Verändertes Archiv oder unbekannte Version = Abbruch, bevor etwas entpackt oder installiert wird.
#
# Neue Version aufnehmen: Zip laden, `sha256sum` selbst rechnen, mit der signierten SHA256SUMS
# des Releases UND mit downloads.rclone.org/<version>/SHA256SUMS vergleichen; erst dann eine Zeile
# in die Tabelle, mit Quelle und Datum.
#
# Für Boxen ohne Direktzugang zu GitHub: JNPT_RCLONE_ZIP=<lokale Datei> nimmt das Archiv von dort
# (die Prüfsumme gilt unverändert). JNPT_RCLONE_ZIEL ändert den Installationsort (Tests).
set -eu
V=${1:-v1.75.1}
ZIEL=${JNPT_RCLONE_ZIEL:-/usr/local/bin/rclone}

# Gepinnte SHA-256 von rclone-<version>-linux-amd64.zip.
# v1.75.1: 09.12.2026. Selbst berechnet aus dem Zip von github.com/rclone/rclone/releases und
# gleich dem Eintrag in der SHA256SUMS desselben Releases. NICHT verglichen: downloads.rclone.org
# (aus der Entwicklungsumgebung nicht erreichbar) und die PGP-Signatur der SHA256SUMS.
case "$V" in
  v1.75.1) SOLL=982b5aa772841168f8e380f139e9e787b2a105403e32b94da8676a0e1c0a13ab ;;
  *) echo "Fuer rclone $V gibt es keine gepinnte Pruefsumme im Skript — nicht installiert" >&2; exit 1 ;;
esac

ZIP=rclone-$V-linux-amd64.zip
T=$(mktemp -d)
trap 'rm -rf "$T"' EXIT
cd "$T"
if [ -n "${JNPT_RCLONE_ZIP:-}" ]; then
  cp "$JNPT_RCLONE_ZIP" "$ZIP"
else
  curl -fsSLo "$ZIP" "https://github.com/rclone/rclone/releases/download/$V/$ZIP"
fi
IST=$(sha256sum "$ZIP" | cut -d' ' -f1)
[ "$IST" = "$SOLL" ] || { echo "PRUEFSUMME FALSCH — nicht installiert (soll $SOLL, ist $IST)" >&2; exit 1; }
python3 -c "import sys, zipfile; zipfile.ZipFile(sys.argv[1]).extract(sys.argv[2], '.')" "$ZIP" "rclone-$V-linux-amd64/rclone"
install -m 0755 "rclone-$V-linux-amd64/rclone" "$ZIEL"
"$ZIEL" version | head -1
echo "Pruefsumme des Archivs: $IST  (Quelle: github.com/rclone/rclone $V)"
