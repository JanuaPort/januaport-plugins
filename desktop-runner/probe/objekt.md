# Prüfbericht #2067 P5a

Basis `8a8b4e6`, Linux-Sandbox mit Go-Wächter. Der Testkern bildet die
beiden Geräterouten nach. Der lokale TLS-Server prüft den tatsächlichen
GET. Nur `internal/client/bucket_test.go:117` ersetzt Dial und Test-CA.
Für den Betrieb gilt die [Abnahme je Ablage](../RUNBOOK-linux.md#objekte-lesen).
Ein Live-Test mit Kern, AWS oder MinIO steht aus.

## Vertrag und Grenzen

* Serververtrag 7 bleibt additiv. `git tag --list 'linux-runner-*'` liefert
  v0.1.0 und v0.2.0. In `linux-runner-v0.2.0:desktop-runner/internal/client/sandbox.go:19`
  steht Vertrag 6. Die Auskunft zum unveröffentlichten Kernvertrag und zu
  Migration 155 stammt vom Auftraggeber. Das Kern-Repo ist hier nicht
  enthalten. Die drei Beispiele in `contract/golden-v7/objekt_url_*.json`
  sind bytegenau gepinnt. Keine Änderung an ETL-Goldens oder Modul-Pins.
* Ein Versuch pro gültiger Transfer-ID innerhalb des Laufs. Eine erneut
  ausgestellte ID ergibt `vertrag` ohne weiteren GET oder Bericht.
  Bei abgebrochenem Lauf erhält der Meldeversuch eine eigene Sekunde.
  Die Gerätesperre bei bereits widerrufenem Bearer gilt auch hier.
  Kein Nachsenden nach Prozessverlust. Der Kern entscheidet über die
  Annahme. Der Job erhält keine Transfer-ID.
* Ein aktiver Objektabruf je Lauf. Bei Backpressure zählt die Pause bis
  zum nächsten Pull als Stillstand. Blockiert die Pipe, bleibt der
  Abbruchbericht möglich, auch wenn der Endrahmen den Job nicht erreicht.
  Schließt der Job nach einem Stück, zählt dessen unkodierte Länge.
* A2 schließt S3-416 für leere Objekte aus. Status `abgebrochen` bis
  zur Entscheidung von Kim. Übergröße im Content-Range ergibt `zu_gross`.
  Der Hostvergleich bezieht sich auf den Hostnamen unabhängig vom Port.
  Private Firmenadressen bleiben außerhalb der Sperrliste erreichbar.

## Testfolge

| Rot | Befund | Bau |
|---|---|---|
| aff1b6e | `bucketControl`, `bucketClient` und `bucketFactory` fehlen | 8b45076 |
| 261dd5e | `TestObjektVertrag7` findet keine der drei Dateien, `objektDienst` fehlt | f2c064f |
| a6ea9c4 | `tools.objekt` und die Stillstandsfrist fehlen | c9b5540 |
| d59836f | `TestObjektStdio/ok` meldete vor dem Commit „transfer_id erneut verwendet“, anschließend fehlte außerdem `bucketDo` | 04087b1 |
| f4bc78e | `TestBucketAbbruchBeimAufbau` meldet „Aufbau lebt nach Abbruch weiter“ | d84d1d7 |
| 137dd0f | `TestObjektRouten/200-3` nahm zusätzliches `URL` neben `url` als `ok` an | e850614 |

Der erste Gesamtlauf beanstandete in `internal/client/hygiene_test.go:128`
einen zweiten HTTP-Adapter. 3408fcc verlegte den eigenen Transport nach
`http.go`. Keine bestehende Erwartung geändert. 0208d6d ergänzt die
Mutationsprobe und beendet die Weiterleitung beim Fake nach einem Sprung,
damit der Mutant nicht endlos umleitet. Schon der zweite GET ist ein Fehler.

## Fundstellen der Invarianten

Repo-weite Suche nach `P5a`, `ObjektErweiterung`, `objekt_*`,
`etl_objekt_url`, `etl_stream`, `ETLScope`, `ValidToolName`,
`DeclaredTools`, `executeSandbox`, `stdioRun`, `activeContainer` und
`Revoke`. Die folgenden Pfade sind relativ zur Repository-Wurzel.
Bei mehreren Zeilen derselben Datei sind die Einstiege zusammengefasst.

| Weg | Fundstellen |
|---|---|
| Vertrag, Paket und Start | desktop-runner/internal/client/sandbox.go:23,159,197,288,296 · desktop-runner/internal/client/manifest.go:54 · desktop-runner/internal/client/environment.go:189 · desktop-runner/internal/client/container.go:91 · desktop-runner/internal/client/engine.go:817,992 |
| Werkzeugweg und Aliasse | desktop-runner/internal/client/sandbox.go:117,130 · laufkern/run.go:169,173,188 · script-runner/internal/manifest/manifest.go:57,59,115 |
| Geräte- und Bucket-Transport | desktop-runner/internal/client/http.go:247,318,383,886,920,936,947,965,994,1039,1053 · desktop-runner/internal/client/objekt_url.go:45,53,94 |
| Sitzung, Abbruch, Entzug | desktop-runner/internal/client/sandbox_docker.go:97,142,184,207,223 · desktop-runner/internal/client/objekt_session.go:33,54,87,116 · desktop-runner/server_linux.go:256 · desktop-runner/internal/client/container_engine.go:25 · desktop-runner/internal/client/engine.go:78 · desktop-runner/internal/client/state.go:389 |
| Rahmen und Abschluss | laufkern/frame/decode.go:44,46 · laufkern/frame/objekt.go:31,97,119 · laufkern/objekt.go:17,39,65,91 · laufkern/run.go:63,138 · laufkern/kanal/stdio.go:18 · laufkern/etl/etl.go:49,537 |
| Go-Wächter, SDK, zentrale und Rust-Abweisung | script-runner/internal/guard/guard_linux.go:353,392 · script-runner/internal/guard/stdio_linux.go:71 · script-runner/sandbox/bootstrap.py:276,300,326,336 · script-runner/internal/mediator/run.go:31,33,36 · script-runner/waechter-rs/src/lauf.rs:190,199,246 |
| Doku | ARCHITEKTUR.md:16 · desktop-runner/CLAUDE.md:20,1485,1495,1505 · desktop-runner/CHANGELOG-linux.md:5 · desktop-runner/README.md:1360 · desktop-runner/RUNBOOK-linux.md:143 · desktop-runner/contract/README.md:97 · laufkern/CLAUDE.md:63 · script-runner/README.md:161 · script-runner/CLAUDE.md:498 · script-runner/contract/README.md:441,462 · script-runner/contract/waechter.md:74 |

## Wiederholen

Im Container `golang:1.26.12`, UID 1000, umask 022. Das externe
Go-Workspace enthält `desktop-runner` und `laufkern` mit einem lokalen
Ersatz für den gepinnten Laufkern. Im Verzeichnis `desktop-runner` ausführen.

```sh
go vet ./...
GOOS=windows go vet ./...
go test -race -count=1 ./...
(cd contract && export GOWORK=off && go vet ./... && GOOS=windows go vet ./... && go test -race -count=1 ./...)
python3 probe/objekt_mutations.py
```

Die Mutationen laufen einzeln per Go-Overlay. Ein Buildfehler zählt
nicht als Treffer. Jede Probe verlangt das Scheitern des zugehörigen
Adaptertests. Das temporäre Overlay entfällt nach jeder Probe. Die
Originaldateien bleiben unverändert.

## Prüfergebnisse

In `desktop-runner` und `desktop-runner/contract` bestanden jeweils
`go vet` für Linux und Windows sowie `go test -race -count=1 ./...`
für Linux. Für die Prozessprobe lief die Test-CLI ohne Docker-Socket.

Alle 49 Mutanten aus `probe/objekt_mutations.py:15` kompilierten und
wurden erkannt. Die Tests verwerfen insbesondere folgende Änderungen.

| Probe | Nachweis in desktop-runner/internal/client |
|---|---|
| Control weglassen, nach erstem Versuch ausschalten, IPv4-Mapping oder einzelne Adresssperre entfernen, Host wechseln | bucket_test.go:70,86,190 |
| HTTPS, Proxyfreiheit, Redirect-Sperre oder Kompressionsschutz aufheben, Cookie, Bearer oder Laufkopf einfügen, GET wiederholen | bucket_test.go:86,139,190 · objekt_adapter_linux_test.go:79 |
| HTTP 200 zulassen, Einheit, Start, Ende, Länge, Mehrfachkopf oder Deckel ignorieren, Range entfernen | bucket_test.go:139 |
| Ausstellungsprüfung umgehen, zweite URL akzeptieren, ohne Scope anfordern | objekt_url_test.go:42,92 · objekt_adapter_linux_test.go:33,79 |
| Abbruch beim Aufbau, Close, Stillstand oder Abschluss unterdrücken, doppelt melden, Frist verlängern | bucket_test.go:29 · objekt_adapter_linux_test.go:52,79 |
| Rohfehler ausgeben oder Signatur in Endrahmen, Log oder Laufergebnis einschleusen | bucket_test.go:18 · objekt_adapter_linux_test.go:33,79 |

Der Laufkern bestand `go test -race ./...` ohne Quelländerung.
Auch beim Skript-Läufer sind ausschließlich Dokumente geändert.
Sein Modul verlangt Go 1.27.5. Im selben Container lief dafür diese
Toolchain mit eigenem externen Workspace. Im zusätzlichen Race-Lauf
scheiterten zwei bestehende Tests auch isoliert und bei serieller
Ausführung. `script-runner/internal/mediator/ergebnisgrenze_test.go:88,103`
erwarten ein Werkzeugergebnis nahe 8 MiB. Stattdessen kam nach rund
1,1 s EOF bei einer Frist von einer Sekunde
(`script-runner/internal/mediator/helpers_test.go:185`). Ohne
Race-Instrumentierung bestanden dieselben Tests in 0,20 und 0,13 s.
Kein Eingriff in Fristen oder Testannahmen.
