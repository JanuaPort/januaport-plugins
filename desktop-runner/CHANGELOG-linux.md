# Linux-Server-Läufer

## 0.2.0 – unveröffentlicht

- Vertrag 6 für Kopplung, Heartbeat, Manifest, Claims und Berichte. Container-Pins behalten ihren Startweg.
- Sandbox-Pins aus dem Skript-Speicher laufen mit dem Go-Wächter als PID 1 und gerahmtem stdio. Werkzeuge vermittelt der Läufer. Die Sandbox erhält weder Netz noch Token.
- Rootless Docker oder Podman ist für jeden Sandbox-Lauf Pflicht.
- Sandbox-Container bleiben bis zur Prüfung von `OOMKilled` und `ExitCode` erhalten. Danach entfernt der Läufer sie mit `rm -f`, auch bei einem Fehler von `inspect`.
- Das Sandbox-tmpfs unter `/work` verwendet bei Podman `U` für den Containerbenutzer. Docker behält `uid=65532,gid=65532`.
- Betreiber setzen CPU, RAM, Wandzeit, Platte und Ausgabe in `runner.json`. Der Heartbeat meldet die lokalen Grenzen. Das Speicherlimit umfasst RAM und tmpfs.
- Die systemd-Unit begrenzt den Läufer mit 1 GiB und 256 Tasks.

Siehe [Server-Modus](README.md#linux-server-modus) und JanuaPort/januaport#2065.

## 0.1.0 — 2026-12-20

Erste Vorschau des Linux-Server-Modus mit Vertrag 2, nur für linux/amd64.
Rootless-Betrieb empfohlen. Der Einsatzbeleg folgt in JanuaPort/januaport#2064.
