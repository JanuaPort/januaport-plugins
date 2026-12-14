# Wächter-Vertrag (Fassung 1, JanuaPort/januaport#1922)

Der Wächter (`script-runner guard`) ist ein austauschbares Bauteil: PID 1 der Sandbox,
ein Lauf je Instanz. Dieses Dokument friert fest, was ein zweiter Wächter (Rust, #1923)
erfüllen muss. Es beschreibt den **heutigen Go-Wächter**; wo etwas nur gemessen ist,
steht das dabei. Quelle der Wahrheit bleibt der Code (`internal/guard/`) und die Tests, die
hier genannt sind. Der Draht zum vermittler steht zusätzlich im [Vertrag](README.md) (Weg C).

Prüfsteine, sprachneutral von außen, gegen jeden Wächter lauffähig:

- Protokolltest ohne Docker: `internal/guard/conformance_linux_test.go`
  (`JNPT_GUARD_BIN` = Binary, `JNPT_GUARD_ARGS` = Argumente davor, beim Go-Wächter `guard`;
  braucht root oder `sudo -n` für `unshare --pid --fork --mount-proc`; bei `CI=true` nie Skip, SEC R1).
- Docker-Sonden `probe/waechter_test.go` (`TestWaechterW1…W8`, Tag `docker`, laufen in der CI über
  `probe/run.sh`, SEC R2).

## A.1 Draht zum vermittler

| Punkt | Festlegung |
|---|---|
| Socket | `/run/script-runner/sandbox.sock` (Unix, der Wächter verbindet sich); bei Dial-Fehler alle 200 ms neu |
| Rahmen | 4 Byte Länge big-endian, dann UTF-8-JSON mit Feld `type`; Länge 0 ist ungültig |
| `hello` | genau ein Rahmen je Verbindung, genau die Felder `type`, `instance` (32 Hex, je Instanz neu), `isolation` (`standard` oder `gvisor`, aus `uname -r`), `seccomp` (Zahl aus `/proc/self/status`, -1 wenn unlesbar), `profile` (`jnpt` nur bei `EPERM` auf `process_vm_readv(0,…)`, sonst `other`) |
| `job` | genau ein Rahmen danach: `{type:"job", files:[{path,data_b64}], entry, input, libs?}`; `libs` leer oder 64 kleine Hexzeichen, sonst startet nichts (`exited` Code 1) |
| Größe | `MaxJobFrame` = 8 MiB (8 388 608 Byte) für jeden Rahmen, den der Wächter liest (job, `tool_result`, ETL-Rahmen, Rahmen des Skripts). Geprüft **am Längenpräfix, vor jeder Allokation und ohne den Körper zu lesen**; genau 8 MiB werden gelesen, 8 MiB + 1 nicht |
| ungültiger oder abgeschnittener `job` | Länge 0, Überlänge, kein JSON, falscher `type`, EOF im Rahmen: Verbindung schließen, 200 ms warten, neu verbinden und **dieselbe** `instance` noch einmal melden; es läuft nichts |
| `output` | stdout des Skripts in Stücken bis 64 KiB; ein angebrochenes UTF-8-Zeichen wandert ins nächste Stück; keine Summenkappe (die setzt der vermittler) |
| `log` | `januaport.log` des Skripts, im Wächter auf 64 KiB samt Marke `[gekürzt]` gedeckelt, UTF-8 repariert, weitere Rahmen verworfen (`internal/runlog`) |
| Durchreichen | Skript → vermittler: `tool_call`, `etl_open`, `etl_next` unverändert; vermittler → Skript: `tool_result`, `etl_chunk`, `etl_end` unverändert; jeder andere Typ in beiden Richtungen wird verworfen. `error` gibt es nur zwischen Skript und Wächter (er behält `error_type`/`error_at` für `exited`) |
| zweiter `job` | wird gelesen und verworfen; es startet nie ein zweites Skript (`conformance … zweiter_job_und_zweite_verbindung`). Der Wächter öffnet während des Laufs keine zweite Verbindung |
| `exited` | `{type, code, signal?, error_type?, error_at?}`, siehe A.3 |
| EOF des vermittlers im Lauf | Lauf gilt als abgebrochen: **kein** `exited`, sofort `finish` (A.3), Exit-Code 0, Instanz lebt trotzdem mindestens 10,5 s ab Start |

## A.2 Prozessvertrag

1. **Als PID 1 oder Abbruch.** Läuft der Wächter nicht als PID 1, meldet er „guard: nicht PID 1“ und endet mit Exit 1, ohne zu verbinden.
   `kill(-1)` trifft nur als Init des eigenen PID-Namensraums das Richtige.
2. **`PR_SET_DUMPABLE 0`** vor allem, was Fremdcode berührt (Fehlschlag: Exit 1). Im Go-Code steht davor nur das Einrichten des
   Signal-Handlers (`ignoreTermination`); das ist ohne Wirkung, weil bis dahin kein Skript läuft.
3. **SIGTERM, SIGINT, SIGHUP werden abgefangen** (Handler, Kanal wird geleert), **nie `SIG_IGN`** (#1785, Ilka A1): `SIG_IGN` erbte das Skript über exec.
   Folge: `docker stop` wartet die Docker-Frist ab und tötet dann mit SIGKILL.
4. **argv aus fester Tabelle.** Heute nur Python: `/usr/local/bin/python3 -I /usr/local/lib/script-runner/bootstrap.py /work/pin <entry> [<libs>]`;
   `libs` nur als 64 Hex. Der Einstiegspfad ist als Pin-Pfad geprüft (`gitref.ValidPinPath`), Dateien liegen unter `/work/pin` (Dateien 0600, Ordner 0700, nie ausführbar).
5. **Umgebung genau diese Tabelle** (`childEnv()`; nichts vom Container, nichts vom Wächter):

   | Schlüssel | Wert |
   |---|---|
   | `PATH` | `/usr/local/bin:/usr/bin:/bin` |
   | `HOME` | `/work` |
   | `TMPDIR` | `/tmp` |
   | `LANG` | `C.UTF-8` |
   | `OPENBLAS_NUM_THREADS` | `1` |
   | `OMP_NUM_THREADS` | `1` |

6. **cwd** = `/work/pin`. **stdin** = `input` des jobs, `{}` wenn leer. **stdout** zum Wächter (eigene Pipe, damit die Ausgabe vor dem Schließen gelesen wird). **stderr** = `/dev/null` (M6).
7. **Offene Dateideskriptoren im Kind genau 0, 1, 2, 3**; fd 3 ist das Ende eines `AF_UNIX`-Socketpaars zum Wächter (Bootstrap-Kanal, gleiche Rahmung). Weitere Deskriptoren des Wächters erbt das Kind nicht (Go setzt `CLOEXEC` auf alle eigenen).
8. **Signal-Disposition und Maske im Kind wie heute:** Der Wächter vererbt keine ignorierten oder blockierten Signale (gemessen, siehe B).

## A.3 Ende

**Reihenfolge `finish`:** `exited` senden (nicht bei Abbruch) → `kill(-1, SIGKILL)` → Ernte (`Wait4(-1, WNOHANG)` bis `ECHILD`, höchstens 2 s) →
Restprozesse? (außer PID 1 und dem Wächter selbst in `/proc`) → Verbindung schließen → warten bis **10,5 s ab Start** (`MinLifetime`, B1).
Lebt nach der Ernte noch etwas, endet der Wächter sofort mit Exit 2 (V3, ohne die Mindestlebenszeit abzuwarten).
Der vermittler nimmt die nächste Verbindung erst nach dem EOF (V1).

**Exit-Codes des Containers:** 0 = Lauf sauber beendet oder abgebrochen und Prozessbaum leer; 1 = nicht PID 1 oder `PR_SET_DUMPABLE` gescheitert; 2 = Restprozesse nach der Ernte.

**Ernten (SEC F1, annehmbar):** Verwaiste Prozesse erntet der Wächter nur in `finish`, nicht während des Laufs. Ein Rust-Wächter ernte genauso und darf
dabei nie den Status des direkten Kindes verschlucken (kein `wait4(-1)` neben dem Warten aufs Kind).

**Klassifizierung Ende des Skripts → `exited` → Klasse beim vermittler** (gemessen am Go-Wächter über `waechter_ende`, lokal im Protokolltest; die Spalte „Klasse“ ist `internal/mediator/run.go`):

| Skript beendet sich durch | `exited` | Klasse |
|---|---|---|
| Exit 0 | `{code:0}` | `ok` |
| Exit 1 (`sys.exit(1)`) | `{code:1}` | `error/exit` |
| Exit 3 | `{code:3}` | `error/exit` |
| nicht gefangene Ausnahme | `{code:1, error_type, error_at?}` | `error/exception` |
| SIGKILL (selbst gesendet) | `{code:-1, signal:9}` | `limit/memory` (jedes SIGKILL, das nicht vom Wächter kam, gilt als OOM) |
| SIGSEGV (selbst gesendet) | `{code:-1, signal:11}` | `error/exit` |
| Start scheitert (ungültiges `libs`, Datei nicht schreibbar, Socketpaar, exec) | `{code:1}` | `error/exit` |

Jedes andere Signal ergibt `{code:-1, signal:n}` und `error/exit`.

## B Gemessene Ergebnisse der Sonden W1–W8

„Lokal“ heißt: Go-Wächter als PID 1 per `unshare` (Linux 6.18, Python 3.13), über `TestConformanceProbeScripts` mit denselben Skripten wie die Docker-Sonden.
„nur übersetzt“ heißt: Docker stand dem Implementer nicht zur Verfügung, die Messung steht im CI-Lauf der Docker-Sonden aus (#1922).

| Sonde | Ergebnis am Go-Wächter | Stand |
|---|---|---|
| W1 fds | offen genau `[0,1,2,3]`; 0 und 1 sind Pipes (`fifo`), 2 ist `/dev/null` (Zeichengerät), 3 ist ein Socket | lokal |
| W2 Signale | Skript selbst: `SigBlk` leer, `SigIgn` = SIGPIPE und SIGXFSZ, `SigCgt` = SIGINT. Das setzt **Python** beim Start, nicht der Wächter. Ein Kindprozess des Skripts (`restore_signals`, `cat`) sieht `SigBlk`, `SigIgn` und `SigCgt` **alle leer**. Ein vom Wächter vererbtes `SIG_IGN` (#1785) stünde in beiden Ansichten | lokal |
| W3 Umgebung | Schlüssel und Werte genau die Tabelle in A.2 | lokal |
| W4 Zombies | 50 verwaiste Enkel: während des Laufs **50 Zombies** (nur Messwert, F1); danach Wächter-Exit 0, also kein Rest; die nächste Instanz sieht keinen Zombie | lokal; Docker: nur übersetzt |
| W5 Ende-Klassen | Tabelle in A.3 | lokal (`exited`), Docker (Klasse beim vermittler): nur übersetzt |
| W6 abgeschnittener Rahmen auf fd 3 | 2 von 4 Längen-Bytes bzw. 10 von 100 Körper-Byte, dann Ende des Skripts: Wächter liest bis EOF, meldet `exited {code:0}` (also `ok`), Exit 0, keine Hänger. | lokal; Docker: nur übersetzt |
| W7 `docker stop` im Lauf | Erwartung aus #1785: Frist abwarten, dann SIGKILL; der vermittler sieht `limit/sandbox_lost`; der Test begrenzt nur nach oben (Frist + 5 s) | nur übersetzt |
| W8 pids erschöpft | Docker (CI-Lauf 49252340536, `pids_limit: 128`): lebende Kinder (120) und Zombies (119) füllen die Grenze, `fork` liefert `EAGAIN`; das Skript endet regulär, der vermittler sieht in beiden Fällen `ok` (nach 0,4 s bzw. 10,7 s, der Wächter hält die Instanz 10,5 s), die nächste Instanz meldet sich sofort, der Folgelauf ist grün. Lokal mit `pids.max=128` (cgroup v1, nur Wächter samt Kindern) gleich: 119 Kinder, `exited {code:0}`, Wächter-Exit 0. Der Rust-Wächter verhält sich hier vermutlich anders (SEC R3); sein Ergebnis wird hier in S1 nachgetragen | Docker und lokal |

Der Wortlaut der Planung „SigIgn/SigCgt leer“ gilt damit für Kindprozesse des Skripts, nicht für das Python-Skript selbst; die Sonde prüft beides.

## A.4 Erweiterung

Neue Sprachen im Wächter oder ein Bau-Job sind eine **neue Fassung dieses Dokuments mit SEC-Abnahme** (S2/S3). Den Bau-Job spezifiziert S2, nicht diese Fassung;
hier steht nichts auf Vorrat. Jede Änderung an dieser Datei steht im Gate-Bericht mit Verweis auf SEC R4 (Lieferkette des Rust-Gerüsts, `waechter-rs/deny.toml`) und R5
(das Gerüst bleibt wirkungslos: `internal/hygiene/waechter_test.go`, `.dockerignore`).

## Auflagen der SEC-Planprüfung (JanuaPort/januaport#1922)

| | Beleg |
|---|---|
| R1 kein stilles Überspringen in CI | `TestConformanceSkipPolicy`, `TestR1ProtocolTestHasBinaryInEveryGoTestJob` |
| R2 Sonden laufen irgendwo | `TestR2WaechterProbesRunInCI`, Job `probes` |
| R3 pids erschöpft | Sonde W8, Tabelle B |
| R4 Lieferkette Rust | `TestR4RustSupplyChainPinned`, `waechter-rs/rust-toolchain.toml`, `deny.toml`, Job `rust` |
| R5 Gerüst wirkungslos | `TestR5RustScaffoldNeverReachesImage` |
