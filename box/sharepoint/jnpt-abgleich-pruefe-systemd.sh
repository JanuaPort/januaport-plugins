#!/bin/sh
# jnpt-abgleich-pruefe-systemd.sh — ExecStartPre von jnpt-ablage-abgleich.service.
#
# PrivatePIDs=yes (systemd >= 257) versteckt dem rclone-Lauf die Prozesse des Hosts. Ohne die
# Option kaeme rclone (uid 65532, wie die Gateway-Container) ueber /proc/<pid>/root an
# InaccessiblePaths vorbei an den Master-Key (JanuaPort/januaport#1784). Aeltere systemd
# ignorieren eine unbekannte Option mit einer Warnung — die Unit liefe dann still ungeschuetzt.
# Darum bricht diese Pruefung dort ab. Sie steht in der Unit und nicht im Abgleich-Skript:
# Die Option ist eine Eigenschaft der Unit, und der einmalige Handlauf `resync` laeuft ohne Unit.
set -eu
GRENZE=257

# "systemd 257 (257.9-1~deb13u1)" und "systemd 257~rc1 (…)" -> 257
VERSION=$(systemctl --version 2>/dev/null | sed -n '1s/^systemd \([0-9][0-9]*\).*/\1/p')
case "$VERSION" in
  ''|*[!0-9]*)
    echo "systemd < $GRENZE: PrivatePIDs fehlt, Abgleich gesperrt – eigene UID nötig, siehe RUNBOOK (Version nicht lesbar)" >&2
    exit 1 ;;
esac
if [ "$VERSION" -lt "$GRENZE" ]; then
  echo "systemd < $GRENZE: PrivatePIDs fehlt, Abgleich gesperrt – eigene UID nötig, siehe RUNBOOK (gefunden: $VERSION)" >&2
  exit 1
fi
