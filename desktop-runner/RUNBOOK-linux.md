# Linux-Betrieb der Sandbox-Bibliotheken (#2066)

## Bibliotheken

In [runner.json](systemd/runner.example.json) zeigt `libs_dir` auf einen eigenen
lokalen Ordner für genau einen Läufer. Ohne Angabe verwendet der Läufer bei
`state_dir=/var/lib/jnpt-runner/state` den Ordner `/var/lib/jnpt-runner-libs`.
Der private Elternordner des Zustands unterliegt rekursiv 0700/0600. Die Unit
legt den getrennten Cache mit Eigentümer `jnpt-runner` und 0700 an. Nur der
fertige Baum unter dem Lock-Hash erhält 0755 für Ordner und 0644 für Dateien.
Der Container sieht nur diesen Baum. Für eigene Pfade den Ordner mit 0700
vorbereiten. Elternordner müssen root oder dem Läufer gehören. Schreibrechte für Gruppe oder andere erfordern das Sticky-Bit. Den Pfad in der Unit unter `ReadWritePaths` ergänzen.

Der Läufer prüft bei Docker und Podman vor jedem Lauf mit Bibliotheken per
`statfs` auf `libs_dir` die Flags `ST_NOSUID` und `ST_NODEV`. Das gilt auch
für den Standardort und bei Cache-Treffern. Fehlt ein Flag oder scheitert
die Abfrage, endet der Lauf vor Startfreigabe und Image-Pull mit
`refused/runtime` und der Meldung

> libs_dir muss mit nosuid,nodev eingehängt sein (Runbook Abschnitt Bibliotheken)

Die Quelle muss auf dem Host der Laufzeit liegen. Verwenden Sie für beide
Laufzeiten ein eigenes Dateisystem mit `nosuid,nodev,exec`. Ein Host-Bind-Mount
mit diesen Flags ist ebenfalls möglich. Vor dem Start des rootless Daemons
einrichten und dauerhaft in der Host-Konfiguration hinterlegen. Prüfen Sie
im Mount-Namespace des Läufers und des Laufzeitdienstes mit `findmnt -T /var/lib/jnpt-runner-libs -o TARGET,OPTIONS`.
Ein nur im Läuferdienst gesetztes Flag reicht dem separaten Daemon nicht.

| Laufzeit | Argument und Grenzen |
|---|---|
| Docker | [Bind-Mount](https://docs.docker.com/engine/storage/bind-mounts/#options-for---mount) mit `--mount type=bind,src=QUELLE,dst=/libs/HASH,readonly`. Die CLI kennt hier kein nosuid oder nodev. [runc v1.2.6](https://github.com/opencontainers/runc/blob/v1.2.6/libcontainer/rootfs_linux.go) übernimmt beim erneuten Bind-Remount mit gesperrten Flags die Quellflags (siehe `mntLockFlags`). Die konkrete Laufzeit entscheidet über die Vererbung. |
| Podman | [Volume-Optionen 4.9.3](https://github.com/containers/podman/blob/v4.9.3/docs/source/markdown/options/volume.md) erlauben `-v QUELLE:/libs/HASH:ro,nosuid,nodev`. |

Bei beiden Laufzeiten prüft der feste Einstieg mit Python `-I -S -B` die
wirksamen Optionen in `/proc/self/mountinfo`, bevor er sich per exec durch den
Wächter ersetzt. Fehlt der eindeutige Mount, fehlt ein Flag, ist ein Unterbaum
überdeckt oder gilt `noexec`, endet er mit 78 vor dem ersten Jobrahmen
(`refused/runtime`). Native Python-Module benötigen ausführbare Mappings.
Bei einem Fehler Quellmount und Laufzeit prüfen, danach die
[BOX-Probe](probe/S2-Wheels.md) wiederholen. Keine Flags abschalten.

## Platz und Bereinigung

- Größe mit `du -sh /var/lib/jnpt-runner-libs` und freien Platz mit
  `df -h /var/lib/jnpt-runner-libs` prüfen. Platz je unterschiedlichem
  Lock zusätzlich zu `/work` einplanen. Die Messung nennt bis ca. 490 MiB
  entpackt. Es gelten 512 MiB Nutzdaten und 30 000 Dateien je Lock,
  300 MiB je Wheel und 256 MiB je entpackter Datei. Das Paket bleibt bei
  128 MiB. Staging braucht zusätzlich Platz für einen Neubau und ein Wheel.
- Es gibt keine automatische Verdrängung nach Alter oder Gesamtgröße.
  Bei knappem Platz den Dienst stoppen, als Läufer-Nutzer
  `jnpt-runner prune-libs --config /etc/jnpt-runner/runner.json`
  ausführen und den Dienst wieder starten. Der Befehl entfernt alle
  Hash-Bäume, Siegel und privaten Bauverzeichnisse einschließlich
  Absturzresten. Er braucht die Läufersperre und die exklusive Cache-Sperre.
- Beim nächsten Lauf baut der Läufer fehlende oder manipulierte Bäume
  aus geprüften Paketbytes neu auf. Bei Prüffehlern oder Platzmangel
  endet der Lauf mit `refused/state`. Widerruf und Neukopplung räumen
  den Cache ebenfalls auf.
