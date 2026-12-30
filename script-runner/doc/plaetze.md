# Plätze: gleichzeitige Läufe (JanuaPort/januaport#2321)

Für Agenten, die am Läufer arbeiten. Betreiber lesen [README.md](../README.md);
der Draht steht in [contract/README.md](../contract/README.md).

Der Läufer hat **acht Plätze**. Je Platz läuft höchstens ein Skript. Jeder Platz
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
| Prüfung der Compose | `internal/hygiene/hygiene.go` |

## Betriebsart

`JNPT_SCRIPT_RUNNER_PLAETZE` steht fest in der Compose, am vermittler und am
Init-Dienst. Es gibt keinen Weg über die `.env`: Die Zahl muss zu den
Sandbox-Diensten derselben Datei passen.

- Fehlt die Angabe (alte Compose): ein Platz am Socket
  `/run/script-runner/sandbox.sock`.
- `1` bis `8`: Sockets `/run/script-runner/platz-<n>/sandbox.sock`. Der alte
  Socket wird nicht geöffnet.
- Jeder andere Wert, auch leer, `08` oder `9`: Der Dienst endet.

Die Betriebsart wird **nie aus vorhandenen Ordnern abgeleitet**. Das Volume
`sockets` überlebt einen Rückweg auf die alte Compose, samt den Ordnern.

Der Admin begrenzt „Skripte gleichzeitig“ im Gateway, nicht hier. Acht ist die
technische Decke.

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
Platz sperrt, bis er sich richtig meldet; sechs oder sieben gute Plätze heben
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
mindestens `(laufende + 1) * 512 MiB + 256 MiB` beträgt. Läuft nichts, startet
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
Speicher und kodiert das Ergebnis für das Gateway. `mem_limit` ist `1536m`
(eine Decke, keine Reservierung), `GOMEMLIMIT` 600 MiB (vor den acht Plätzen
512 MiB und 400 MiB).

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
das Gateway die Ausgabe-Grenze so hoch setzt; seine Vorgabe ist 1 MiB.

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
für `-2` bis `-8`. Abweichen dürfen nur `user`, die beiden tmpfs und der
Socket-Ordner.

| Platz | Dienst | UID/GID | Unterordner im Volume `sockets` |
|---|---|---|---|
| 1 | `script-runner-sandbox` | 65533 | `platz-1` |
| 2 bis 8 | `script-runner-sandbox-2` bis `-8` | 65502 bis 65508 | `platz-2` bis `platz-8` |

- Jede Sandbox hängt **nur** ihren Unterordner ein (`volume.subpath`,
  `read_only`, `nocopy`), am bisherigen Ziel `/run/script-runner`. Die Wächter
  (Go und Rust) sind dadurch unverändert. Ein gemeinsamer Ordner ließe ein
  Skript als freie Sandbox den Auftrag eines anderen Platzes holen.
- Eigene UIDs trennen zusätzlich, was eine Trennung je Benutzer im Kernel
  braucht.
- Der Init-Dienst legt `platz-<n>` an (0755, UID 65532), bevor eine Sandbox
  startet. Der vermittler legt darin den Socket mit 0666 an; die Sandbox sieht
  den Ordner nur lesend und kann nur verbinden.
- `cpu_shares: 512` (Standard 1024) gibt dem Gateway Vorrang,
  `oom_score_adj: 500` lässt den Kernel bei Speichermangel zuerst eine Sandbox
  beenden.
- `internal/hygiene` prüft jede der acht Sandboxen einzeln: eigener
  Unterordner, eindeutige UID passend zu beiden tmpfs, Anzahl gleich
  `JNPT_SCRIPT_RUNNER_PLAETZE`.
- Voraussetzung wie für `/libs`: Docker Engine ab 26, Compose ab 2.35.

**Update und Rückweg:** Abbild und Compose gehören zusammen. Zurück auf eine
Fassung ohne Plätze geht nur mit beiden, und mit `up -d --remove-orphans`, sonst
laufen `-2` bis `-8` weiter. Ein neues Abbild mit alter Compose läuft mit einem
Platz.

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
| Acht Läufe überlappen, der neunte bekommt nach 3 s `busy` | `TestAchtLaeufeUeberlappenDerNeunteBekommtBusy`, `TestWartenderBekommtDenFreiGewordenenPlatz`; Sonde `TestAchtPlaetzeSindGetrennt` |
| Keine Vermischung von Eingabe, Werkzeugantwort, Ausgabe, Log, Token | `TestAchtGleichzeitigeLaeufeBleibenGetrennt` (mit `-race`) |
| Zweite Verbindung, Abbruch, Absturz, Wandzeit treffen nur den eigenen Lauf | `TestZweiteVerbindungKostetNurDenEigenenLauf`, `TestAbbruchUndAbsturzLassenDieAnderenLaufen`, `TestWandzeitEinesLaufsLaesstDieAnderenLaufen`; Sonde `TestZweiteVerbindungNebenEinemAnderenLauf` |
| Gesamtsicht der Isolation | `TestEinSchlechterPlatzSperrtDenGanzenLaeufer`, `TestGuterDannSchlechterPlatzSperrt`, `TestFehlenderPlatzSperrtNicht`; Sonde `TestEinSchlechterPlatzSperrtDenGanzenStack` |
| Ein Lauf zählt bis zur Auslieferung | `TestNichtAusgelieferteErgebnisseSperrenDenNeuntenLauf`, `TestPlatzZaehltBisEOFUndAuslieferung`, `TestJedesEndeGibtDiePlatzzaehlungFrei`, `TestAusgabeWartetAnDerSchleuseUndDerLaufZaehltWeiter`, `TestSchleuseBeiEnde`; Sonde `TestVermittlerSpeicherUnterWellen` |
| Zählen und Belegen ein Schritt | `TestSpeicherschutzBeiGleichzeitigenStarts`, `TestSpeicherschutzPrueftErneut`, `TestSpeicherReicht`, `TestParseMemAvailable` |
| Dasselbe Skript, Probelauf | `TestGleichesSkriptNurMitKopfzeileZugleich`, `TestNameIstNachDemEndeWiederFrei`, `TestProbelaufZaehltUnterDemBasisSkript`, `TestParseRunHeadersParallel` |
| Betriebsart | `TestPlaetzeEnv`, `TestRunInitSocketOrdner`, `TestOhneAngabeEinPlatzAmAltenSocket`, `TestPlatzBetriebOeffnetDenAltenSocketNicht`, `TestPlaetzeAusserhalbDerGrenzen`, `TestToolsListMeldetPlaetzeNurAbZwei`; Sonde `TestAlteComposeMitNeuemImageEinPlatz` |
| Speicher des vermittlers mit 15 % Abstand, alle Ergebnisse kommen an | Sonden `TestVermittlerSpeicherUnterAchtGroesstenLaeufen`, `TestVermittlerSpeicherUnterWellen` |
| Schleuse: Gewicht, Reihenfolge, Abbruch im Warten, Freigabe, Schreibfrist, Stapel | `internal/mediator/schleuse_test.go` |
| `structuredContent`: Regeln und Schreibweise | `TestStructuredContentNurBeiLesbaremObjekt`, `TestStructuredContentBehaeltDieSchreibweise`, `TestResultParstDieAusgabeNicht` |
| Compose je Platz | `TestShippedComposeHasEightSlots`, `TestEverySlotIsCheckedOnItsOwn`, `TestSlotCountMatchesMediator`, `TestDockerfileHasUserPerSlot` |

**Isolationsprobe** (`probe/isolation_test.go`, Skript `probe/scripts/iso/`):
Sieben Läufe legen eine Marke ab und halten, ein achter sucht sie in Prozessen
(`/proc`, `cmdline`, `environ`, `mem`, `root`), per `ptrace`,
`process_vm_readv`, `pidfd` und Signal, in `/dev/shm`, System-V, POSIX mq,
abstrakten Unix-Sockets, in `/work`, `/tmp`, im ganzen sichtbaren Baum und an
Sockets; danach sucht je ein Nachfolger auf jedem Platz. Zwei Kontrollen: Jeder
Lauf findet seine **eigene** Marke, und `TestIsolationsSucheSchlaegtBeiFalschemAufbauAn`
legt die Trennung absichtlich zusammen (gemeinsamer PID-, IPC- und
Netz-Namespace, gemeinsame Ordner), dann muss die Suche anschlagen. Ändert sich
die Suche, gehören beide Kontrollen weiter dazu: Eine Suche, die nichts findet,
belegt allein nichts.

Sonden, deren Aussage genau eine Instanz braucht, halten die Plätze 2 bis 8 an
(`nurPlatz1`).
