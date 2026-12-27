# Linux-Server-Läufer

## 0.3.1 — 2026-12-27

**Kompatibilität:** wie 0.3.0. Ein Kern-Update ist nicht nötig.
Der Quellstand enthält die neue Anmeldung mit dem Firmenkonto für Windows
(JanuaPort/januaport#2136). Am Linux-Server ist sie nicht aktiv.

Beide Korrekturen liefen am 27.12. auf Ubuntu 24.04 unter rootless Podman 4.9.3
und rootless Docker 29.10.2.

- JanuaPort/januaport#2251 **Fehler aus 0.3.0:** Sandbox-Pins mit einem Digest,
  den der Kern nicht als Basis kennt, endeten unter Podman mit
  `refused/runtime`. Sie starten wieder, wenn der freigegebene Digest in den
  RepoDigests des lokalen Images steht. Bei Pins mit signierter Config bleibt
  die Prüfung unverändert. Passt das Image nicht, nennt das Lauf-Log den Grund.

- JanuaPort/januaport#2249 Ein Skriptordner mit der Windows-Python-ZIP läuft
  jetzt auch als Sandbox-Pin: Die ZIP aus dem Feld `python` geht nicht in den
  Job und zählt nicht zur Grenze. Ist der Skriptordner trotzdem zu groß
  (1000 Dateien, 4 MiB ohne Bibliotheken), nennt das Lauf-Log den Grund statt
  nur `refused/state`.

## 0.3.0 — 2026-12-27

**Kompatibilität:** Vertrag 7 gilt an einem Kern ab 1.18.0; an einem Kern mit
Vertrag 6 läuft der Läufer ohne `etl_stream` und `etl_objekt_url` weiter.
Geteilte Bibliothekspakete brauchen einen Kern ab 1.22.0; ihn zuerst
aktualisieren. Sandbox-Pins kommen aus dem Skript-Speicher, ein Skript-Läufer
ist dafür nicht nötig.
Das Basis-Image dieses Release ist script-runner 1.6.0.

- #2066 Vertrag 7 für Kopplung, Heartbeat, Manifest, Claims und Berichte. Sandbox-Pins mit signiertem `etl_stream` lesen eine freigegebene Abfrage stückweise. Der Bericht enthält Status, Bytes und Zeilenzahl. Bei Rückfall auf Vertrag 6 entfällt der Strom. Container-Pins behalten ihren Startweg.

- JanuaPort/januaport#2224 Sandbox-Pins können mit
  `requirements: pakete/<name>/<nummer>/requirements.lock` ein Bibliothekspaket
  desselben Commits teilen. Skripte mit demselben Lock nutzen denselben
  Bibliotheksbaum unter `libs_dir`. Dafür braucht es ein Gateway mit
  Paketunterstützung für Geräte.

- JanuaPort/januaport#2179 Pakete von der Anlage: Die Ordnerlisten dürfen
  zusammen höchstens 4 MiB groß sein. Ein aktueller Kern liefert solche Pakete
  gar nicht erst aus.

- JanuaPort/januaport#1785 Die Rechteprüfung für `runner.json` und `docker_path`
  folgt Symlinks bis zum Ziel und prüft jeden Ordner bis `/`, nicht mehr nur
  die Datei und den Ordner des genannten Pfads. **Vor dem Update prüfen:** Ist
  irgendein Ordner auf dem Weg für Gruppe oder andere schreibbar (etwa
  `/usr/local` mit Modus 2775 auf älteren Debian-Anlagen) oder gehört er weder
  root noch dem Läufer, startet der Läufer nicht. Die Meldung nennt den
  abgewiesenen Pfad und den Grund (Eigentümer oder Schreibrecht) statt nur „E1“;
  `namei -l <Pfad>` zeigt die Kette.

- JanuaPort/januaport#2067 Sandbox-Jobs können mit Vertrag 7 und
  `etl_objekt_url` einzelne Objekte lesen. Der Läufer holt die Freigabe
  beim Kern und überträgt den Inhalt per HTTPS in die netzlose Sandbox.
  Die Größe aus HEAD und `If-Match` binden den GET an das geprüfte Objekt.
  Leere Dateien übernimmt das SDK ohne Speicherabruf durch den Läufer.
  Siehe [Betrieb](RUNBOOK-linux.md#objekte-lesen).

- JanuaPort/januaport#2076 Bei Drosselung, Netzfehlern oder HTTP 5xx beim
  Nachholen oder erneuten Abruf des Manifests unmittelbar vor dem Start
  endet der Lauf mit `refused/offline`. Das Dienstjournal unterscheidet
  Abruffehler, Signatur- und Inhaltsprüfung, Sequenz, Pin, Paket und Wheels.
  Es enthält dafür nur feste Ursachenklassen.
- JanuaPort/januaport#2076 Der Offline-Import
  überspringt eine bereits passende Basis und stellt bei Abweisung den
  vorherigen Tag nach Möglichkeit wieder her. Die CLI unterscheidet
  eine bereits vorhandene Basis vom erfolgreichen Import. Pair und Heartbeat melden
  dieselbe Release-Version wie `--version`.

- JanuaPort/januaport#2068 Nach Bestätigung durch den Kern meldet der
  Server-Heartbeat den [Plattenstand](contract/README.md#plattenstand-im-server-heartbeat)
  für Images, Zustand und Bibliotheken sowie die Startsperre. Ältere Kerne
  erhalten den bisherigen Heartbeat.

- JanuaPort/januaport#2068 Der [Image-Besen](RUNBOOK-linux.md#image-besen-2068)
  entfernt ungenutzte Referenzen einschließlich eigener Tags in
  `ghcr.io/januaport/script-runner` nach 24 Stunden, bei Plattennot früher.
  Manifest-Pins und markierte Container schützen das gesamte Image.
- JanuaPort/januaport#2068 — Für Sandbox-Starts und den Image-Besen gilt
  neben dem Index ab Vertrag 7 die signierte `sandbox.config` desselben Pins.
  Unter 6 und ohne Feld gilt nur der Index. Nach dem Offline-Laden den Pin
  mit `"basis"` anlegen, damit der Besen die Basis behält.
- JanuaPort/januaport#2075 Der Läufer nennt im Lauf-Log den Grund für abgewiesene Sandbox-Werkzeuge, fehlende Lauf-Token und abweichende Werkzeuglisten in Paket und Pin. Bei JSON-RPC-Fehlern und Werkzeugergebnissen mit `isError: true` meldet er „Fehler vom Gateway“. Die Diagnose enthält nur festen Text und gegebenenfalls den geprüften Werkzeugnamen. Fehlertexte, Argumente und Skripttexte bleiben außen vor.
- JanuaPort/januaport#2068 — Das Release enthält die geprüfte `basis.json`.
  [Offline-Import mit Docker und Podman](RUNBOOK-linux.md#basis-image-offline-installieren-2068)
  über `image laden` mit Prüfung von Archiv, Tag und lokaler Image-ID.

## 0.2.0 — 2026-12-20

- #2066 Sandbox-Pins können gesperrte Python-Wheels mitbringen. Der Läufer prüft Lock und SHA-256, hält den Baum in `libs_dir` und prüft vor jedem Bibliothekslauf `nosuid,nodev` auf dem Host sowie `ro,nosuid,nodev` im Job. Das Paket bleibt auf 128 MiB begrenzt. [Betrieb und Prune](RUNBOOK-linux.md).

- Vertrag 6 für Kopplung, Heartbeat, Manifest, Claims und Berichte. Container-Pins behalten ihren Startweg.
- Sandbox-Pins aus dem Skript-Speicher laufen mit dem Go-Wächter als PID 1 und gerahmtem stdio. Werkzeuge vermittelt der Läufer. Die Sandbox erhält weder Netz noch Token.
- Rootless Docker oder Podman ist für jeden Sandbox-Lauf Pflicht.
- Sandbox-Container bleiben bis zur Prüfung von `OOMKilled` und `ExitCode` erhalten. Danach entfernt der Läufer sie mit `rm -f`, auch bei einem Fehler von `inspect`.
- Das Sandbox-tmpfs unter `/work` verwendet bei Podman `U` für den Containerbenutzer. Docker behält `uid=65532,gid=65532`.
- Betreiber setzen CPU, RAM, Wandzeit, Platte und Ausgabe in `runner.json`. Der Heartbeat meldet die lokalen Grenzen. Das Speicherlimit umfasst RAM und tmpfs.
- Die systemd-Unit begrenzt den Läufer mit 1 GiB und 256 Tasks.
- Ein gesperrter Läufer (Aufräumen verwaister Container gescheitert) meldet nicht mehr „bereit“; der Alarm „nicht bereit“ greift damit (JanuaPort/januaport#2074).

Siehe [Server-Modus](README.md#linux-server-modus) und JanuaPort/januaport#2065.

## 0.1.1 — 2026-12-20 (nicht einzeln veröffentlicht, in 0.2.0 enthalten)

- B1 Bei abgewiesenem Kopplungscode über HTTP erklärt ein Hinweis die Loopback-Grenze. Unbekannte und abgelaufene Codes ergeben dieselbe Meldung.
- B2 Podman 4 erhält für das Token-tmpfs `U`. Die Docker-Argumente bleiben gleich.
- B3 Das Rezept für podman-remote verwendet einen privaten Laufzeitordner bei unveränderter Unit-Härtung. Startdiagnosen helfen bei Ordner- und Socket-Problemen.
- B4 `status`, `pair` und `run` melden eine belegte Zustandssperre im Klartext.
- B5 Die Installationsanleitung erklärt das AppArmor-Profil für rootlesskit unter Ubuntu 24.04.

## 0.1.0 — 2026-12-20

Erste Vorschau des Linux-Server-Modus mit Vertrag 2, nur für linux/amd64.
Rootless-Betrieb empfohlen. Der Einsatzbeleg folgt in JanuaPort/januaport#2064.
