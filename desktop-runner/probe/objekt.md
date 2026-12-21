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
  enthalten. Die vier Beispiele in `contract/golden-v7/objekt_url_*.json`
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
* A2 verlangt für Inhalte eine exakte Übereinstimmung mit der HEAD-Länge.
  Leere Objekte brauchen keinen GET. Ein widersprüchlicher Content-Range
  ergibt `abgebrochen`. Der Kern meldet ausgeschöpftes Budget mit HTTP 413.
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
| 486548c | Fassung 2 fehlte im Golden, die Leerantwort fehlte ganz. `TestObjektLeerSDK` scheiterte mit falschem Beleg und SDK-Exit 1. `TestBucketGET` akzeptierte führende Nullen. | e5c1470 |
| b24e9b5 | `TestObjektStdio/kurzFest` erhielt bei nur vier von fünf Bytes `abgebrochen` statt `vertrag`. | 38dd888 |

Der erste Gesamtlauf beanstandete in `internal/client/hygiene_test.go:128`
einen zweiten HTTP-Adapter. 3408fcc verlegte den eigenen Transport nach
`http.go`. Die Hygieneprüfung blieb unverändert. 0208d6d ergänzt die
Mutationsprobe und beendet die Weiterleitung beim Fake nach einem Sprung,
damit der Mutant nicht endlos umleitet. Schon der zweite GET ist ein Fehler.

## Nachtrag zu Fassung 2

Ausgangspunkt `eae2538`. Der Nachtrag ändert folgende Erwartungen.

1. `TestObjektVertrag7` pinnt die Antwort mit sechs Feldern einschließlich
   `laenge` und dem zusätzlichen Kopf `If-Match`. Die neue Leerantwort
   enthält genau zwei Felder. Anfrage und Ergebnis bleiben bytegleich.
2. Der Testkern in `objekt_adapter_linux_test.go:21,123` liefert für fünf
   Bytes `bytes=0-4` statt `bytes=0-1073741823`. Der Speicher muss genau
   diesen Range und den ETag mit Anführungszeichen sehen.
3. `TestBucketGET` erwartet für `bytes 0-4/6` bei Länge fünf
   `abgebrochen` statt `zu_gross`. Der Speicher widerspricht HEAD.
4. `TestObjektStdio/gross` erwartet aus demselben Grund bei
   `bytes 0-1073741823/1073741825` einen Abbruch. Die bestehende
   Abbildung von 413 auf `zu_gross` bleibt erhalten.
5. Für Länge null ersetzt die lokale Quelle die frühere Annahme eines
   S3-Abrufs mit 416. Ein tatsächliches HTTP 416 beim GET für ein
   nicht leeres Objekt wird weiterhin abgewiesen.
6. Die Geheimnisprüfung umfasst den ETag. Ausschließlich beim Prüfen der
   Speicheranfrage nimmt der Test den zuvor exakt geprüften If-Match-Kopf
   aus der Kopie heraus. Keiner der übrigen Köpfe darf den Wert enthalten.

### SHA-256 der Vertragsdateien

Einzeiliges UTF-8 ohne abschließenden Zeilenumbruch. Die Dateien unter
`desktop-runner/contract/golden-v7` sind gegen die Vorgaben geprüft.
Der Abgleich mit einem zweiten Repository steht aus.

| Datei | SHA-256 |
|---|---|
| objekt_url_anfrage.json | `97550f7a24526c1ba55cbe78445ccde7e5970156d5d8d320e97cfc25cbdef578` |
| objekt_url_antwort.json | `ff42c20120e0eae208c1eb796c3c2d55ea88287cb05caa82816cf8ab878fe8ee` |
| objekt_url_antwort_leer.json | `cb5f0d80963300cd719023c9d60444c4cb7996db0b9e1b357ced6cb33536349d` |
| objekt_url_ergebnis.json | `39f971d342373350a7d206f0c5f4abe9a9cfeee328401c95e692eb4efdaf0e70` |

### Grenze zur Kernprüfung

Der Plugin-Worktree enthält weder `awssig.PresignS3` noch `SignS3`
oder den Aussteller. [Ablauf und Abnahme](../../docs/objekt-urls.md)
beschreiben den gemeinsamen Vertrag. Die Tests hier belegen die Seite
des Läufers. Die Kernseite muss HEAD und Signaturvektor, die erneute
Rechteprüfung, gleichzeitige Buchungen, 1000/1001 Objekte und die
Unabhängigkeit des Budgets vom Beleg separat prüfen. Auch die Einschaltprobe
mit signiertem falschem If-Match und erwarteter 412 bleibt im Kern offen.

### Doku und Testaufbau

Commit `7dfc58e` aktualisiert CHANGELOG-linux, die Modulinvarianten,
Runbook, SDK-Anleitung und beide Vertragsbeschreibungen. Die gemeinsame
Beschreibung steht in [docs/objekt-urls.md](../../docs/objekt-urls.md).
Für `TestObjektLeerSDK` muss der gesamte Plugin-Checkout mit Python 3
im Prüfcontainer verfügbar sein. Der Test lädt `script-runner/sandbox/bootstrap.py`,
verbindet die Rahmen über stdin/stdout und legt die Zieldatei in einem
temporären Verzeichnis an. Er prüft die Datei nach dem Python-Prozess
sowie die Anzahlen der Ausstellungen, Bucket-Clients und Ergebnisse.

## Fundstellen der Invarianten

Repo-weite Suche nach `P5a`, `ObjektErweiterung`, `objekt_*`,
`etl_objekt_url`, `etl_stream`, `ETLScope`, `ValidToolName`,
`DeclaredTools`, `executeSandbox`, `stdioRun`, `activeContainer` und
`Revoke`. Der Nachtrag ergänzt die Suche nach Leerobjekten, 416,
Range, Content-Range, ETag, If-Match, `objekt-url/ergebnis`, `PresignS3`
und `SignS3`. Die folgenden Pfade sind relativ zur Repository-Wurzel.
Bei mehreren Zeilen derselben Datei sind die Einstiege zusammengefasst.

| Weg | Fundstellen |
|---|---|
| Vertrag, Paket und Start | desktop-runner/internal/client/sandbox.go:23,159,197,288,296 · desktop-runner/internal/client/manifest.go:54 · desktop-runner/internal/client/environment.go:189 · desktop-runner/internal/client/container.go:91 · desktop-runner/internal/client/engine.go:817,992 |
| Werkzeugweg und Aliasse | desktop-runner/internal/client/sandbox.go:117,130 · laufkern/run.go:169,173,188 · script-runner/internal/manifest/manifest.go:57,59,115 |
| Geräte- und Bucket-Transport | desktop-runner/internal/client/http.go:247,318,383,886,920,936,947,962,975,995,1020,1041 · desktop-runner/internal/client/objekt_url.go:28,47,50,58,115 |
| Sitzung, Abbruch, Entzug | desktop-runner/internal/client/sandbox_docker.go:97,142,184,207,223 · desktop-runner/internal/client/objekt_session.go:33,54,83,90,119 · desktop-runner/server_linux.go:256 · desktop-runner/internal/client/container_engine.go:25 · desktop-runner/internal/client/engine.go:78 · desktop-runner/internal/client/state.go:389 |
| Fassung 2 und Doku | docs/objekt-urls.md:8,33,48,58 · desktop-runner/contract/objekt_test.go:8 · desktop-runner/contract/README.md:104,110,112 · desktop-runner/CLAUDE.md:1509 · desktop-runner/RUNBOOK-linux.md:160,176,185 · script-runner/README.md:164 · script-runner/contract/README.md:464 |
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

Der erste Durchlauf für Fassung 2 erkannte 65 von 66 Mutanten.
Nach dem Wechsel zur HEAD-Länge scheiterte die Probe mit abweichender
Content-Length bereits am falschen Content-Range. Ein weiterer Test
variiert nur Content-Length. Die zusätzliche Mutation für vorzeitiges
Ende bei fester Länge prüft die Korrektur aus `38dd888`.
Beim vollständigen Wiederholungslauf mit `aed0e87` kompilierten alle
67 Mutanten und alle 67 lösten den jeweils erwarteten Testfehler aus.
Nach der Erweiterung der Wählsperre (Ilka C2, `db91a02`) sind es 72,
ebenfalls alle rot. `TestBucketSperrtabelle` prüft die Ränder je Bereich.

| Probe | Nachweis in desktop-runner/internal/client |
|---|---|
| Control weglassen, nach erstem Versuch ausschalten, IPv4-Mapping oder einzelne Adresssperre entfernen, Host wechseln | bucket_test.go:70,86,206 |
| HTTPS, Proxyfreiheit, Redirect-Sperre oder Kompressionsschutz aufheben, Cookie, Bearer oder Laufkopf einfügen, GET wiederholen | bucket_test.go:86,143,206 · objekt_adapter_linux_test.go:79 |
| HTTP 200 oder 412 zulassen, Einheit, Start, Ende, Gesamtlänge, Mehrfachkopf oder Content-Length ignorieren | bucket_test.go:143 |
| Range entfernen oder vom HEAD-Ergebnis abweichen, If-Match entfernen oder durch Wildcard ersetzen | bucket_test.go:143,206 · objekt_adapter_linux_test.go:123 |
| Ungültige Länge, Kurzform mit positiver Länge, ungültige Leer-ID, zusätzliche Felder oder schwachen ETag zulassen | objekt_v2_linux_test.go:19 · objekt_url_test.go:42 |
| Überlänge durchreichen, fehlende Bytes vortäuschen, vorzeitiges Ende bei fester Länge anders einstufen | objekt_adapter_linux_test.go:154,163,234,236 |
| Leerpfad umgehen, Bucket-Client erzeugen, falsche Leerquelle oder fehlender Beleg | objekt_v2_linux_test.go:81 |
| Ausstellungsprüfung umgehen, zweite URL akzeptieren, ohne Scope anfordern | objekt_url_test.go:42,92 · objekt_adapter_linux_test.go:33,79 |
| Abbruch beim Aufbau, Close, Stillstand oder Abschluss unterdrücken, doppelt melden, Frist verlängern | bucket_test.go:29 · objekt_adapter_linux_test.go:52,79 |
| Rohfehler ausgeben oder Signatur in Endrahmen, Log oder Laufergebnis einschleusen, ETag in Log oder Ergebnis schreiben | bucket_test.go:18 · objekt_adapter_linux_test.go:26,33,79 |

Der Laufkern bestand `go test -race ./...` ohne Quelländerung.
Auch beim Skript-Läufer sind ausschließlich Dokumente geändert.
Sein Modul verlangt Go 1.27.5. Im selben Container lief dafür diese
Toolchain mit eigenem externen Workspace. Für Fassung 2 bestand
`go test -race -p 2 -run Objekt ./...` im Skript-Läufer. Im zusätzlichen
vollständigen Race-Lauf vor dem Nachtrag
scheiterten zwei bestehende Tests auch isoliert und bei serieller
Ausführung. `script-runner/internal/mediator/ergebnisgrenze_test.go:88,103`
erwarten ein Werkzeugergebnis nahe 8 MiB. Stattdessen kam nach rund
1,1 s EOF bei einer Frist von einer Sekunde
(`script-runner/internal/mediator/helpers_test.go:185`). Ohne
Race-Instrumentierung bestanden dieselben Tests in 0,20 und 0,13 s.
Kein Eingriff in Fristen oder Testannahmen.
