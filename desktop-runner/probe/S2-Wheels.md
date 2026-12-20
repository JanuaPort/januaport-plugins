# BOX-Abnahme der Linux-Sandbox mit Wheels

Auf der Linux-VM im Ordner `desktop-runner` je einmal mit rootless Docker
und Podman ausführen. Die [Quellflags](../RUNBOOK-linux.md) vor dem Start
der Dienste setzen. Für die Probe erzeugt Go den Cache neben dem temporären
Testzustand. Daher muss auch `TMPDIR` auf diesem für beide Dienste sichtbaren
Dateisystem liegen und für den Testnutzer beschreibbar sein. Für beide
Laufzeiten müssen dort `nosuid,nodev` aktiv sein und `noexec` fehlen.
Die Live-Probe verwendet die echte `statfs`-Abfrage des Läufers.

Den veröffentlichten, geprüften Digest des script-runner-Images in `DIGEST`
setzen (einschließlich `sha256:`). Einen freigegebenen Paketordner in `PAKET`
bereitstellen. Er enthält `requirements.lock` und unter `wheels/` genau
die darin mit Versionsnummer und SHA-256 gebundenen Wheels für numpy, polars
und polars_runtime_32 samt Abhängigkeiten für CPython 3.12 manylinux x86_64.
Die Probe ergänzt ein eigenes Kanarien-Wheel im synthetisch signierten Paket.
Sie verändert den Paketordner nicht.

```sh
export TMPDIR=/pfad/zur/ausfuehrbaren-probeflaeche
findmnt -T "$TMPDIR" -o TARGET,OPTIONS
sh probe/s2-wheels.sh docker "$DIGEST" "$PAKET"
sh probe/s2-wheels.sh podman "$DIGEST" "$PAKET"
```

Je Lauf Laufzeitversion, Digest, Quellflags und beide Meldungen sichern.
`S2 LIBS OK` enthält die importierten Versionen, EROFS und die Zeile aus
`/proc/mounts` mit `ro,nosuid,nodev` für `/libs/<64 Hex>`. Die Probe rechnet
mit beiden Bibliotheken, prüft die Importpfade, versucht eine Datei anzulegen
und prüft, dass die .pth-Kanarie inaktiv und pip sowie ensurepip abwesend sind.
`S2 OK` belegt zusätzlich die unveränderten S2-Prüfungen. Auch die ursprüngliche
Probe `sh probe/s2.sh docker "$DIGEST"` ohne Bibliotheken bleibt für beide Laufzeiten verfügbar.
Bei einer Ablehnung den Befund samt Laufzeit und Quellflags zurückmelden.
