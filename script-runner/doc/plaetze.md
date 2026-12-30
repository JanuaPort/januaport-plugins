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
2. dasselbe Skript läuft nicht schon (außer mit Kopfzeile),
3. Speicherschutz,
4. freie, angemeldete Instanz.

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
Speicher und kodiert das Ergebnis für das Gateway. `mem_limit` ist `1g`,
`GOMEMLIMIT` 800 MiB (vorher 512 MiB und 400 MiB).

Gemessen mit `probe/speicher_test.go` (runc, cgroup v1, 4 CPUs; je Lauf
größter Pin-Ordner 4 MiB, 250 kB Eingabe, zwei Werkzeugantworten knapp unter
8 MiB). „Höchstwert“ ist der der cgroup des vermittlers:

| Läufe, Ausgabe | 512m / 400 MiB | 1g / 800 MiB | ohne Grenze |
|---|---|---|---|
| 8 × 16 MiB Text | 428 MiB | 801 MiB | 910 MiB |
| 8 × 1 MiB `escape` | 409 MiB | 566 MiB | nicht gemessen |
| 8 × 1 MiB `zahlen` | 399 MiB | 524 MiB | nicht gemessen |
| 1 × 16 MiB `escape` | **beendet** | 951 MiB | 1083 MiB |
| 1 × 16 MiB `zahlen` | 480 MiB | 681 MiB | 756 MiB |
| 2 × 16 MiB `escape` | nicht gemessen | **beendet** | nicht gemessen |
| 2 × 16 MiB `zahlen` | nicht gemessen | 856 MiB | nicht gemessen |
| 3 × 16 MiB `escape` / `zahlen` | nicht gemessen | **beendet** | nicht gemessen |
| 8 × 16 MiB `zahlen` | nicht gemessen | nicht gemessen | 5868 MiB |
| 8 × 16 MiB `escape` | nicht gemessen | nicht gemessen | über 6 GiB (beendet) |

`escape` ist ein JSON-Objekt voller `<`: Es steht im Ergebnis zweimal (Text und
`structuredContent`), und jedes Zeichen wird sechs Byte lang. `zahlen` ist ein
JSON-Objekt mit Millionen kleiner Werte, das als Go-Wert ein Vielfaches seiner
Textlänge braucht.

**Offene Grenze.** Mehrere Läufe, die zugleich 16 MiB in einer dieser Formen
ausgeben, beenden den vermittler und damit **alle** laufenden Skripte. Kein
vertretbarer `mem_limit` deckt das. 16 MiB gibt es nur, wenn das Gateway die
Ausgabe-Grenze so hoch setzt; seine Vorgabe ist 1 MiB. Abhilfe braucht eine
Änderung am Weg des Ergebnisses (kein geparstes `structuredContent`, große
Ergebnisse nacheinander kodieren) oder eine kleinere Decke der Ausgabe.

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
| Zählen und Belegen ein Schritt | `TestSpeicherschutzBeiGleichzeitigenStarts`, `TestSpeicherschutzPrueftErneut`, `TestSpeicherReicht`, `TestParseMemAvailable` |
| Dasselbe Skript, Probelauf | `TestGleichesSkriptNurMitKopfzeileZugleich`, `TestNameIstNachDemEndeWiederFrei`, `TestProbelaufZaehltUnterDemBasisSkript`, `TestParseRunHeadersParallel` |
| Betriebsart | `TestPlaetzeEnv`, `TestRunInitSocketOrdner`, `TestOhneAngabeEinPlatzAmAltenSocket`, `TestPlatzBetriebOeffnetDenAltenSocketNicht`, `TestPlaetzeAusserhalbDerGrenzen`, `TestToolsListMeldetPlaetzeNurAbZwei`; Sonde `TestAlteComposeMitNeuemImageEinPlatz` |
| Speicher des vermittlers | Sonde `TestVermittlerSpeicherUnterAchtGroesstenLaeufen` |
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
