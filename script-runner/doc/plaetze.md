# Plätze: gleichzeitige Läufe (JanuaPort/januaport#2321, #2346)

Für Agenten, die am Läufer arbeiten. Betreiber lesen [README.md](../README.md);
der Draht steht in [contract/README.md](../contract/README.md).

Die Compose setzt die Zahl der **Plätze**: ausgeliefert acht, technisch 1 bis
1000 (`contract.MaxPlaetze`); die wirkliche Grenze setzt der Arbeitsspeicher. Je
Platz läuft höchstens ein Skript. Jeder Platz
ist ein **getrennter Container** mit eigener UID, eigenem tmpfs und eigenem
Socket-Ordner. Der vermittler ist der gemeinsame Teil: Er hält je Platz eine
eigene Verbindung und vergibt die Läufe.

| Stelle | Datei |
|---|---|
| Vergabe, Zustand je Platz, Speicherschutz | `internal/mediator/plaetze.go` |
| Halter je Platz (V1) | `internal/mediator/sandbox.go` |
| Sockets, Gesamtsicht, `_meta.plaetze` | `internal/mediator/mediator.go` |
| Kopfzeile, Name eines Laufs | `internal/contract/contract.go`, `internal/mediator/run.go`, `internal/mediator/probe.go` |
| Betriebsart, Socket-Ordner | `main.go` (`plaetzeFromEnv`, `runInit`) |
| Sandbox-Dienste | `docker-compose.yml`, gleich `box/docker-compose.script-runner.yml` |
| Compose für n Plätze | `internal/compose/compose.go`, Unterbefehl `compose.go` |
| Konstanten `MaxPlaetze`, `VermittlerJePlatz` | `internal/contract/plaetze.go` |
| Prüfung der Compose | `internal/hygiene/hygiene.go` |

## Betriebsart

`JNPT_SCRIPT_RUNNER_PLAETZE` steht fest in der Compose, am vermittler und am
Init-Dienst. Es gibt keinen Weg über die `.env`: Die Zahl muss zu den
Sandbox-Diensten derselben Datei passen.

- Fehlt die Angabe (alte Compose): ein Platz am Socket
  `/run/script-runner/sandbox.sock`.
- `1` bis `1000`: Sockets `/run/script-runner/platz-<n>/sandbox.sock`. Der alte
  Socket wird nicht geöffnet.
- Jeder andere Wert, auch leer, `08` oder `1001`: Der Dienst endet.

Die Betriebsart wird **nie aus vorhandenen Ordnern abgeleitet**. Das Volume
`sockets` überlebt einen Rückweg auf die alte Compose, samt den Ordnern.

Der Admin begrenzt „Skripte gleichzeitig“ im Gateway, nicht hier. 1000 ist eine
rein technische Decke, eine Konstante für vermittler, `main` und Hygiene.

## V1 je Platz

Jeder Platz hat einen eigenen Halter `sandboxes` mit eigenem Listener. V1 gilt
darin unverändert: höchstens eine Verbindung, eine neue erst nach dem EOF der
vorigen, keine Zeitgrenze ohne EOF. Eine zweite Verbindung an einem Socket
beendet nur den Lauf auf diesem Platz (`limit/sandbox_lost`).

Nach dem Lauf tötet der Wächter alle Prozesse, schließt dann die Verbindung und
hält die Instanz bis 10,5 s nach ihrem Start. Erst mit dem EOF fällt der Eintrag
des Laufs (Name und Speicherbedarf). Erst mit der Anmeldung der neu gestarteten
Instanz ist der Platz wieder belegbar.

## Zustand der Isolation

Je Platz wird die letzte Meldung gemerkt. `/healthz`, `tools/list` und der
Zustand der Pins zeigen die **Gesamtsicht**:

- `invalid`, sobald ein gemeldeter Platz schlecht ist (Seccomp, Profil,
  Isolation) oder von den anderen abweicht (`gvisor` neben `standard`).
- Sonst die gemeinsame Isolation.
- Hat kein Platz gemeldet: `invalid`.

Die Meldung bleibt über das Ende der Verbindung hinaus stehen. Ein schlechter
Platz sperrt, bis er sich richtig meldet; noch so viele gute Plätze heben
das nicht auf. Solange gesperrt ist, beginnt auch auf einem guten Platz kein
neuer Lauf (`refused/state`). Ein Platz, der sich nie meldet, fehlt nur; er
sperrt nicht.

## Vergabe

`platzPool.versuche` prüft und belegt unter **einer** Sperre, in dieser
Reihenfolge:

1. Gesamtsicht der Isolation,
2. weniger belegte Läufe als Plätze (unten),
3. dasselbe Skript läuft nicht schon (außer mit Kopfzeile),
4. Speicherschutz,
5. freie, angemeldete Instanz.

**Ein Lauf zählt, bis sein Ergebnis ausgeliefert ist** (R1). Belegt ist, was
arbeitet (noch kein EOF) oder dessen Antwort noch nicht hinaus ist, jeder Lauf
einmal. So liegen nie mehr Ergebnisse im vermittler, als es Plätze gibt. Frei
gibt die HTTP-Hülle der Ausgabe-Schleuse: genau einmal, wenn die Antwort
geschrieben ist, bei Abbruch, an der Schreibfrist und per Panik, auch für jedes
Ende ohne Ausgabe. Kleine Ergebnisse sind praktisch sofort hinaus. Nur diese
Zählung bleibt stehen: Name des Skripts und Speicherschutz werden mit dem EOF
frei, ein fertiges Ergebnis braucht keine 512 MiB.

Ein Aufruf wartet insgesamt höchstens `BusyWait` (3 s), danach `busy`. An den
Skriptcode ging dann nichts. **`BusyWait` nicht erhöhen:** Das Lauf-Token endet
5 s nach der Wandzeit; wer länger wartet, lässt am Ende des Laufs ein
abgelaufenes Token zurück. Eine Warteschlange gehört ins Gateway.

Wartende werden geweckt, wenn ein Platz frei oder neu angemeldet ist; den
Speicher prüfen sie zusätzlich alle 100 ms. Eine Reihenfolge unter Wartenden
gibt es nicht.

## Speicherschutz

Ein weiterer Lauf beginnt nur, wenn `MemAvailable` aus `/proc/meminfo`
mindestens `(laufende + 1) * Speicher je Platz + 256 MiB` beträgt (Speicher je Platz ohne andere Angabe
512 MiB, #2378), ab dem neunten Lauf
zusätzlich je 128 MiB für den Anteil des vermittlers
(`max(laufende + 1 - 8, 0) * 128 MiB`; bis acht wie vor #2346, weil der Sockel
des vermittlers im gemessenen Wert steckt). Läuft nichts, startet
der Lauf immer (sonst stünde der Läufer auf einem kleinen Rechner still). Ist
der Wert unlesbar, läuft eines nach dem anderen.

Grenzen der Regel:

- Sie schaut nur beim Start. Sie reserviert nichts und beendet nichts.
- Sie rechnet laufende Skripte doppelt, soweit ihr Speicher schon belegt ist.
  Das ist gewollt vorsichtig.
- Ruhende Sandboxen und der vermittler stecken im gemessenen Wert.
- Im Container zeigt `/proc/meminfo` den Speicher des Rechners (unter Docker
  Desktop den der VM), keine cgroup-Grenze.

## Speicher des vermittlers

Der vermittler hält je Lauf Auftrag, Werkzeugantworten und Ausgabe im
Speicher und kodiert das Ergebnis für das Gateway. Seine Decke wächst mit der
Zahl der Plätze n: `mem_limit` = max(1536, 512 + 128·n) MiB, `GOMEMLIMIT` =
max(600, 75·n) MiB. Bis acht Plätze sind das wie bisher `1536m` und 600 MiB. Darunter sinkt die
Decke **nicht**: Schon ein einziges großes `escape`-Ergebnis braucht mehr als
768m. Gemessen mit einer linearen Formel: bei einem Platz 632 von 640 MiB, bei
zweien 764 von 768 MiB, in den Wellen wurde der vermittler beendet. Die Decke
ist keine Reservierung.

**Ausgabe-Schleuse** (`internal/mediator/schleuse.go`): Ein Lauf darf die
anderen nicht mitreißen. Große Ergebnisse werden deshalb nacheinander kodiert
und ausgeliefert.

- Gewicht ist die Länge der Ausgabe, zusammen höchstens 16 MiB (die größte
  Ausgabe eines Laufs), in der Reihenfolge des Eintreffens. Kleine Ergebnisse
  laufen nebeneinander durch; hinter einem großen warten auch sie.
- Belegt wird vor `contract.Result`, frei gibt die HTTP-Hülle um den
  MCP-Handler, wenn die Antwort geschrieben oder die Anfrage beendet ist, auch
  per Panik. Das SDK kodiert erst nach der Rückkehr des Handlers.
- Die Instanz ist beim Warten schon beendet; der Lauf zählt weiter (oben,
  Vergabe). Das Warten endet mit dem Abbruch der Anfrage.
- Je Antwort gilt ab ihrem ersten Byte eine Schreibfrist von 30 s. Ein
  Gateway, das nicht abholt, hält die Schleuse nicht länger.
- Fehlerergebnisse tragen keine Ausgabe und warten nicht.
- Stapel-Anfragen (mehrere Aufrufe in einer Anfrage) weist der vermittler mit
  400 ab: Der zweite wartete auf den ersten derselben Antwort. Das Gateway
  stapelt nie; MCP kennt Stapel seit 2025-06-18 nicht mehr.

`structuredContent` ist die Ausgabe selbst, kein geparstes Abbild. Wann es
erscheint, ist unverändert: nur bei einem JSON-Objekt, dessen Zahlen in
float64 passen. Folge: Schreibweise der Zahlen, Reihenfolge der Schlüssel und
doppelte Schlüssel stehen auf dem Draht wie vom Skript geschrieben. Wer das
Ergebnis liest, erhält dieselben Werte wie vorher.

Gemessen mit `probe/speicher_test.go` (runc, cgroup v1, 4 CPUs; acht Läufe
zugleich, je Lauf größter Pin-Ordner 4 MiB, 250 kB Eingabe, zwei
Werkzeugantworten knapp unter 8 MiB, 16 MiB Ausgabe). Werte: Höchstwert der
cgroup des vermittlers **ohne Dateicache**, alle 10 ms abgetastet (eine kürzere
Spitze kann durchrutschen; der Abtaster zählt sich mit). Die Sonde wird rot,
wenn weniger als 15 % bis `mem_limit` frei bleiben. „Wellen“: fünf Wellen zu
acht mit `escape`, `busy` wird wiederholt.

| `mem_limit` | `text` | `escape` | `zahlen` | Wellen |
|---|---|---|---|---|
| 1536m (ausgeliefert, zwei Läufe) | 575 bis 603 MiB | 885 bis 938 MiB | 603 bis 604 MiB | 1038 bis 1063 MiB (höchstens 69 %) |
| 1536m ohne die Zählung bis zur Auslieferung (R1) | — | — | — | 1380 MiB (89 %), Läufe mit `limit/sandbox_lost` |
| 1g | 569 MiB | 995 MiB (97 %) | 603 MiB | **beendet** |

Frühere Stände bei `mem_limit` 1g (Höchstwert der cgroup):

| Stand | `text` | `escape` | `zahlen` |
|---|---|---|---|
| Schleuse, geparstes Abbild, `GOMEMLIMIT` 800 MiB | 589 MiB | **beendet** | 801 MiB |
| dazu Ausgabe selbst als `structuredContent` | 575 MiB | **beendet** | 610 MiB |
| dazu `GOMEMLIMIT` 600 MiB | 536 MiB | 903 MiB | 599 MiB |

**Mehr Plätze** (#2346, derselbe Aufbau mit erzeugter Compose, so viele Läufe
zugleich wie Plätze; Höchstwert ohne Dateicache, in Klammern der Anteil an
`mem_limit`). Rechner: 15,7 GiB, 4 CPUs.

| Plätze | `mem_limit` | `text` | `escape` | `zahlen` | Wellen | Prozesse und Threads |
|---|---|---|---|---|---|---|
| 1 | 1536m | 131 (8 %) | 808 (52 %) | 338 (22 %) | 815 (53 %) | höchstens 18 |
| 2 | 1536m | 224 (14 %) | 820 (53 %) | 380 (24 %) | 997 (64 %) | höchstens 18 |
| 8 | 1536m | 602 (39 %) | 1006 (65 %) | 604 (39 %) | 1134 (73 %) | höchstens 27 |
| 16 | 2560m | 1030 (40 %) | 1406 (55 %) | 1029 (40 %) | 1428 (55 %) | höchstens 34 |
| 20 | 3072m | 1254 (40 %) | 1683 (54 %) | 1158 (37 %) | 1699 (55 %) | höchstens 38 |
| 24 (22 zugleich) | 3584m | 1223 (34 %) | 1933 (53 %) | nicht gemessen | 2039 (56 %) | höchstens 40 |

20 Plätze sind der höchste Stand, bei dem hier alle Läufe zugleich kamen. Bei
22 (nur `zahlen`) und 24 (alle drei) antwortete der Speicherschutz den letzten
`busy`: Die Gateway-Ersatz-Probe läuft auf demselben Rechner und hält die
Ergebnisse, es blieben 9,7 bis 11,8 GiB verfügbar. In den Wellen wird `busy`
wiederholt, dort laufen nie alle zugleich. Für n über 24 ist die Formel
**hochgerechnet, nicht gemessen**: Die Decke wächst mit 128 MiB je Platz,
gemessen wuchs der Höchstwert mit rund 40 bis 85 MiB je Platz. `pids_limit: 256`
bleibt (höchstens 40).

**Gateway-Ersatz neben rechnenden Läufen** (SEC N3, rund 20 ms Rechenzeit je
Anfrage, p95 ohne Last 22 bis 38 ms): 8 Läufe 81 bis 90 ms, 16 auf 16 Plätzen
46 ms, 22 auf 24 Plätzen 46 ms, höchstens je 110 ms.

Ohne Schleuse beendete der Kernel den vermittler schon bei zwei `escape`- oder
drei `zahlen`-Ergebnissen dieser Größe. `escape` ist ein JSON-Objekt voller
`<`: Es steht im Ergebnis zweimal (Text und `structuredContent`), und jedes
Zeichen wird sechs Byte lang, zusammen 192 MiB je Antwort. `zahlen` ist ein
JSON-Objekt mit Millionen kleiner Werte.

**Lieferzeit** eines 16-MiB-Ergebnisses vom Skriptende bis zum letzten Byte
(Test auf demselben Rechner, ohne Nebenlast): `text` 0,2 s, `zahlen` 0,9 s,
`escape` 3,3 s. In der Sonde kam von acht gleichzeitigen das letzte nach 2 s,
8 s und 32 s. Die 40 `escape`-Läufe der Wellen dauerten 173 bis
231 s, weil neue Läufe auf die Auslieferung der vorigen warten.

**Benannte Grenze.** Lauf-Token und Relay des Gateways enden 5 s nach der
Wandzeit. Enden mehrere Läufe mit Ausgaben nahe 16 MiB kurz davor, passen die
hinteren nicht mehr in diese Frist; bei acht `escape`-Ergebnissen dauert es ein
Mehrfaches davon. Der vermittler bleibt dabei oben. 16 MiB gibt es nur, wenn
das Gateway die Ausgabe-Grenze so hoch setzt; seine Vorgabe ist 1 MiB. Mit
1 MiB kam das letzte von 8, 16 und 16 gleichzeitigen Ergebnissen (8, 16 und
20 Plätze) als `text` nach 0,1 s, als `escape` nach 2,5 bis 2,9 s; bei 16 auf
24 Plätzen nach 0,3 s und 6,1 s. Hochgerechnet dauern sehr viele `escape`-Läufe
von 1 MiB, die zugleich enden, je 0,2 bis 0,4 s je Ergebnis, das letzte von
200 also rund eine Minute.

## Dasselbe Skript zweimal

Zwei verschiedene Skripte laufen sofort nebeneinander. Dasselbe Skript (gleicher
Pin-Name) läuft nur dann neben sich selbst, wenn der Aufruf die Kopfzeile
`X-Jnpt-Run-Parallel: 1` trägt. Fehlt sie, trägt sie einen anderen Wert oder
steht sie doppelt da: `busy`. Ob ein Skript das darf, entscheidet ein Admin im
Gateway. Ein Probelauf zählt unter dem Namen seines Basis-Pins; zusätzlich
bleibt es bei einer Probe zugleich.

`tools/list` nennt die Zahl der Plätze als
`_meta["januaport.ai/runner"].plaetze`, nur bei mehr als einem Platz. Die
Vertragsnummer bleibt.

## Compose, UIDs, Ordner

Platz 1 heißt weiter `script-runner-sandbox` und ist die Vorlage (YAML-Anker)
für `-2` bis `-n`. Abweichen dürfen nur `user`, die beiden tmpfs und der
Socket-Ordner.

| Platz | Dienst | UID/GID | Unterordner im Volume `sockets` |
|---|---|---|---|
| 1 | `script-runner-sandbox` | 64001 | `platz-1` |
| n (2 bis 1000) | `script-runner-sandbox-<n>` | 64000+n | `platz-<n>` |

- Der Bereich 64001 bis 65000 liegt unter `nobody` und den Nummern der übrigen
  Dienste (65532, 65533). Das Image trägt alle 1000 Einträge in `passwd` und
  `group` (mit `awk` erzeugt; 1000-mal `useradd` dauerte 16 s). Der Nutzer
  `sandbox` (65533) bleibt, damit die Compose vor #2321 mit neuem Abbild
  weiter mit einem Platz läuft. systemd vergibt aus 61184 bis 65519 Nutzer für
  `DynamicUser`; wegen der getrennten Namensräume ist keine Wirkung zu erwarten.
- Jede Sandbox hängt **nur** ihren Unterordner ein (`volume.subpath`,
  `read_only`, `nocopy`), am bisherigen Ziel `/run/script-runner`. Die Wächter
  (Go und Rust) sind dadurch unverändert. Ein gemeinsamer Ordner ließe ein
  Skript als freie Sandbox den Auftrag eines anderen Platzes holen.
- Eigene UIDs trennen zusätzlich, was eine Trennung je Benutzer im Kernel
  braucht.
- Der Init-Dienst legt `platz-<n>` an (0755, UID 65532), bevor eine Sandbox
  startet. Der vermittler legt darin den Socket mit 0666 an; die Sandbox sieht
  den Ordner nur lesend und kann nur verbinden.
- `cpu_shares` = min(512, max(2, 4096/n)) (Standard 1024): Unter
  **cgroup v1** haben alle Plätze zusammen höchstens das Vierfache des
  Gateway-Anteils, einer höchstens die Hälfte. Unter **cgroup v2** rechnet runc
  in `cpu.weight` um, und kleine Werte werden dabei zu hoch (gerechnet von
  SECURITY, JanuaPort/januaport#2346, alle Plätze zusammen gegen ein Gateway ohne
  eigene Angabe):

  | Plätze | v1 | v2, runc bis 1.3.1 | v2, runc ab 1.3.2 |
  |---|---|---|---|
  | 8 | 4,0-fach | 1,6 | 4,7 |
  | 21 | 4,0 | 1,7 | 5,9 |
  | 100 | 3,9 | 2,0 | 9,0 |
  | 1000 | 3,9 | 10,0 | 20,0 |

  Reicht das dem Gateway nicht, bekommt es ein höheres `cpu_shares`; die Formel
  hier bleibt.
  Grenze: Ab n = 2048 trüge der Mindestwert 2 nicht mehr, 1000 liegt darunter.
  `oom_score_adj: 500` lässt den Kernel bei Speichermangel zuerst eine Sandbox
  beenden.
- `internal/hygiene` prüft jede Sandbox einzeln: eigener Unterordner, UID
  64000+n passend zu beiden tmpfs, `cpu_shares`, `mem_limit` und `GOMEMLIMIT`
  des vermittlers, Anzahl gleich `JNPT_SCRIPT_RUNNER_PLAETZE`.
- Voraussetzung wie für `/libs`: Docker Engine ab 26, Compose ab 2.35.

**Update und Rückweg:** Abbild und Compose gehören zusammen. Zurück auf eine
Fassung ohne Plätze oder auf weniger Plätze nur mit `up -d --remove-orphans`,
sonst laufen die überzähligen Sandboxen weiter. Ein neues Abbild mit alter
Compose läuft mit einem Platz. Eine erzeugte Datei gehört nach jedem Update
neu erzeugt.

## Erzeugte Compose (`script-runner compose`)

`compose [--plaetze auto|<n>] [--speicher-je-platz 512|1024|2048]` schreibt die vollständige Datei nach stdout,
Hinweise nach stderr; bei jedem Fehler Exit 1 und nichts auf stdout. Vorlage ist
die per `go:embed` eingebettete `docker-compose.yml`. Ersetzt werden nur die
Dienste `-2` bis `-n`, `depends_on`, `JNPT_SCRIPT_RUNNER_PLAETZE` (vermittler
und Init), `mem_limit` und `GOMEMLIMIT` des vermittlers, `cpu_shares` und die
Zeile „Plätze in dieser Datei“. Mit 1024 oder 2048 MiB je Platz (#2378) zusätzlich je Sandbox
`mem_limit`, `memswap_limit`, `cpus` und die Größe von `/work` sowie beim vermittler
`JNPT_SCRIPT_RUNNER_SPEICHER_JE_PLATZ`; ohne Angabe und mit 512 bleibt die Datei byte-gleich. Die
Stufen sind fest (`contract.Speicherstufe`: 512 MiB/1 CPU/64 MiB, 1024/2/128, 2048/2/256), die Hygiene
liest die Stufe beim vermittler und prüft jede Sandbox exakt dagegen. Davor steht die Rechnung als Kommentar. Jede
Stelle muss genau so oft da sein, und das Ergebnis muss `internal/hygiene`
bestehen, sonst gibt es keine Ausgabe (SEC N6). Außer der Zahl und den Werten
aus `/proc` geht nichts ein, keine Umgebung, keine Pins. `--plaetze 8` ist bis
auf den Kopfkommentar bytegleich zur ausgelieferten Datei. Die Box nutzt
dieselbe Datei plus ihre eigene Überlagerung, ein Schalter dafür ist nicht
nötig.

**`auto`** = (MemTotal − 2 GiB) / (Speicher je Platz + 154 MiB), abgerundet, 1 bis 1000; mit der Vorgabe
also / 666 MiB, mit 1024 / 1178 MiB, mit 2048 / 2202 MiB. 2 GiB für
Gateway, Abholer, Sockel des vermittlers und Reserve; je Platz 512 MiB Skript,
128 MiB vermittler, 16 MiB ruhende Sandbox und 10 MiB Gateway je
gleichzeitigem Lauf. Der Speicherschutz beim Start rechnet den Gateway-Anteil
nicht mit: Er steckt im gemessenen `MemAvailable`, sobald die Läufe arbeiten.

Mit 1024 oder 2048 MiB weist der Befehl eine ausdrückliche Zahl ab, die über
`max((MemTotal − 2 GiB) / Bedarf je Platz, 1)` liegt, ohne lesbaren MemTotal jede über 1. Mit der
Vorgabe bleibt eine ausdrückliche Zahl wie bisher die Entscheidung des Betreibers.

**Gateway je Lauf, gemessen** (Koordinator-Messung zu #2346): Grundlast 72 MiB
RSS; 100 gleichzeitige Läufe mit Werkzeugantworten um 1 MiB brachten 746 bis
1079 MiB, also rund 10 MiB je Lauf; ruhende Läufe rund 1 MiB. MemTotal unlesbar: 1 Platz mit
Hinweis. Beispiele (Rechner mit 4, 8, 16 und 32 GiB, deren MemTotal etwas
darunter liegt): 2, 8, 21 und 45 Plätze.

**Ruhende Sandbox, gemessen** (32 Stück, runc, cgroup v1, gegen einen
Ersatz-Socket): Abnahme von `MemAvailable` 8,2 MiB je Container; davon PSS des
`containerd-shim` 4,4 MiB, cgroup des Containers 4,3 MiB (dockerd und
containerd zusammen 172 MiB PSS, nicht je Platz aufgeteilt). Gerechnet wird mit
16 MiB.

**Prozesse (SEC N4).** Je Platz `pids_limit: 128`, dazu 4096 für Rechner und
übrige Dienste; n Plätze brauchen `kernel.pid_max` und `kernel.threads-max` ab
128·n + 4096. Eine ausdrückliche Zahl darüber wird mit diesem Satz abgelehnt,
`auto` senkt auf das Erlaubte und sagt es im Kommentar. Die nötige Grenze steht
immer im Kopf und auf stderr.

**Lücke ab Linux 6.14.** `kernel.pid_max` gilt dort je PID-Namensraum. Ein
Container liest nicht den Wert des Rechners (gemessen mit 6.18: Rechner 32768,
eingesperrter Container 4194304); `threads-max` ist global (beide 128533). Der
Generator kann die Grenze des Rechners dann nicht prüfen:

- `auto` rechnet ab 6.14 oder bei unlesbarer Fassung höchstens mit 32768, also
  höchstens 224 Plätze, und sagt das im Kommentar.
- Eine ausdrückliche Zahl prüft er gegen die sichtbaren Werte; der nötige
  `pid_max` steht im Kopf und auf stderr, die Anleitung prüft ihn mit
  `sysctl -n kernel.pid_max` auf dem Rechner, **bevor** die Datei ersetzt wird.
- Wer den Schritt auslässt, bekommt bei Volllast Skripte, die keine Prozesse
  oder Threads mehr starten (`EAGAIN`). Die Trennung der Plätze berührt das
  nicht.

## Was mit n wächst

Je Platz im vermittler: ein Listener, eine Goroutine am `accept`, eine
Verbindung mit ihrer Lese-Goroutine und ihren Deskriptoren. Go hebt das weiche
Limit offener Dateien beim Start auf das harte an, und wartende Verbindungen
belegen keinen Thread (Netzwerk-Poller). `pids_limit: 256` bleibt unverändert;
die Speichersonden schreiben den gemessenen Höchstwert von `pids.current` mit.

Vergabe und Gesamtsicht sind linear in n. Ein frei werdender Platz weckt alle
Wartenden; jeder prüft einmal (linear), die Wartenden sind durch die
gleichzeitigen Anfragen und `BusyWait` (3 s) begrenzt. `/proc/meminfo` wird nur
gelesen, solange noch ein Platz frei ist. Unit-Messung
(`TestTausendPlaetze`): 1000 Plätze angemeldet in 139 ms, eine Vergabe 5 ms.
Die erzeugte Datei für 1000 Plätze hat 461 kB; `docker compose config -q`
braucht dafür 3,3 s.

## Was die Trennung nicht leistet

Nach außen heißt es „getrennte Container“, nie „vollständig getrennt“.

- Unter runc teilen sich alle Plätze den Kernel und die CPUs des Rechners.
  Laufzeitverhalten anderer Läufe ist messbar. gVisor verkleinert die
  Angriffsfläche des Kernels, hebt die gemeinsame Hardware aber nicht auf.
- `/libs` ist für alle Plätze derselbe, nur lesbare Ordner. Unter runc kann ein
  Skript beobachten, dass ein anderes gerade eine Bibliothek öffnet (nur den
  Zugriff, keine Daten). Sichtbar sind ohnehin alle Locks der Anlage (SEC B3).
- Der vermittler verarbeitet Eingaben, Werkzeugantworten und Ausgaben aller
  Läufe in einem Prozess. Seine Trennung je Lauf (Token, Sitzung, Puffer) ist
  Code, keine Container-Grenze.

## Belege

| Zusage | Test |
|---|---|
| n Läufe überlappen, der nächste bekommt nach 3 s `busy` | `TestAchtLaeufeUeberlappenDerNeunteBekommtBusy`, `TestWartenderBekommtDenFreiGewordenenPlatz`, `TestTausendPlaetze`; Sonde `TestPlaetzeSindGetrennt` |
| Keine Vermischung von Eingabe, Werkzeugantwort, Ausgabe, Log, Token | `TestAchtGleichzeitigeLaeufeBleibenGetrennt` (mit `-race`) |
| Zweite Verbindung, Abbruch, Absturz, Wandzeit treffen nur den eigenen Lauf | `TestZweiteVerbindungKostetNurDenEigenenLauf`, `TestAbbruchUndAbsturzLassenDieAnderenLaufen`, `TestWandzeitEinesLaufsLaesstDieAnderenLaufen`; Sonde `TestZweiteVerbindungNebenEinemAnderenLauf` |
| Gesamtsicht der Isolation | `TestEinSchlechterPlatzSperrtDenGanzenLaeufer`, `TestGuterDannSchlechterPlatzSperrt`, `TestFehlenderPlatzSperrtNicht`; Sonde `TestEinSchlechterPlatzSperrtDenGanzenStack` |
| Ein Lauf zählt bis zur Auslieferung | `TestNichtAusgelieferteErgebnisseSperrenDenNeuntenLauf`, `TestPlatzZaehltBisEOFUndAuslieferung`, `TestJedesEndeGibtDiePlatzzaehlungFrei`, `TestAusgabeWartetAnDerSchleuseUndDerLaufZaehltWeiter`, `TestSchleuseBeiEnde`; Sonde `TestVermittlerSpeicherUnterWellen` |
| Zählen und Belegen ein Schritt | `TestSpeicherschutzBeiGleichzeitigenStarts`, `TestSpeicherschutzPrueftErneut`, `TestSpeicherReicht`, `TestParseMemAvailable` |
| Dasselbe Skript, Probelauf | `TestGleichesSkriptNurMitKopfzeileZugleich`, `TestNameIstNachDemEndeWiederFrei`, `TestProbelaufZaehltUnterDemBasisSkript`, `TestParseRunHeadersParallel` |
| Betriebsart | `TestPlaetzeEnv`, `TestRunInitSocketOrdner`, `TestOhneAngabeEinPlatzAmAltenSocket`, `TestPlatzBetriebOeffnetDenAltenSocketNicht`, `TestPlaetzeAusserhalbDerGrenzen`, `TestToolsListMeldetPlaetzeNurAbZwei`; Sonde `TestAlteComposeMitNeuemImageEinPlatz` |
| Speicher des vermittlers mit 15 % Abstand, alle Ergebnisse kommen an | Sonden `TestVermittlerSpeicherUnterGroesstenLaeufen`, `TestVermittlerSpeicherUnterWellen` |
| Schleuse: Gewicht, Reihenfolge, Abbruch im Warten, Freigabe, Schreibfrist, Stapel | `internal/mediator/schleuse_test.go` |
| `structuredContent`: Regeln und Schreibweise | `TestStructuredContentNurBeiLesbaremObjekt`, `TestStructuredContentBehaeltDieSchreibweise`, `TestResultParstDieAusgabeNicht` |
| Compose je Platz | `TestShippedComposeHasEightSlots`, `TestEverySlotIsCheckedOnItsOwn`, `TestSlotCountMatchesMediator`, `TestDockerfileHasUserPerSlot` |
| Erzeugte Compose für n = 1, 3, 8, 9, 16, 100, 1000 | `TestComposeJeZahlDerPlaetze`, `TestComposeAchtIstDieAusgelieferteDatei`, `TestErzeugePrueftSichSelbst`, `TestErzeugeVerlangtJedeStelle` |
| Eingabe, `auto`, Prozessgrenze | `TestComposeUngueltigeEingabe`, `TestComposeOhneUmgebung`, `TestComposeAuto`, `TestComposeAutoOhneMemTotal`, `TestComposeProzessgrenze`, `TestComposePidMaxUnsichtbar`, `TestComposeOhneProzessgrenze` |
| Vorrang des Gateways, Lieferzeit, Rückweg | Sonden `TestGatewayAntwortetUnterVollast`, `TestLieferzeitVieleErgebnisse`, `TestZurueckAufWenigerPlaetze` |

**Isolationsprobe** (`probe/isolation_test.go`, Skript `probe/scripts/iso/`):
Alle aktiven Plätze bis auf einen legen eine Marke ab und halten, der letzte
sucht sie in Prozessen
(`/proc`, `cmdline`, `environ`, `mem`, `root`), per `ptrace`,
`process_vm_readv`, `pidfd` und Signal, in `/dev/shm`, System-V, POSIX mq,
abstrakten Unix-Sockets, in `/work`, `/tmp`, im ganzen sichtbaren Baum und an
Sockets; danach sucht je ein Nachfolger auf jedem Platz. Zwei Kontrollen: Jeder
Lauf findet seine **eigene** Marke, und `TestIsolationsSucheSchlaegtBeiFalschemAufbauAn`
legt die Trennung absichtlich zusammen (gemeinsamer PID-, IPC- und
Netz-Namespace, gemeinsame Ordner), dann muss die Suche anschlagen. Ändert sich
die Suche, gehören beide Kontrollen weiter dazu: Eine Suche, die nichts findet,
belegt allein nichts.

Sonden, deren Aussage genau eine Instanz braucht, halten alle Plätze außer
dem ersten an (`nurPlatz1`). `P2_PLAETZE` fährt die Sonden mit einer erzeugten
Compose, `P2_AKTIV` (etwa `1-12,31-34`) lässt nur diese Plätze laufen,
`P2_LAEUFE` begrenzt die gleichzeitigen großen Läufe.
