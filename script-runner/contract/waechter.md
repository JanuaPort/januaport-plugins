# Wächter-Vertrag (Fassung 1, JanuaPort/januaport#1922)

Der Wächter ist ein austauschbares Bauteil: PID 1 der Sandbox, ein Lauf je Instanz. Es gibt
zwei Bauarten mit demselben Socket-Vertrag: den Go-Wächter (`script-runner guard`, Referenz und
Standard) und seit S1 (#1923) den Rust-Wächter (`jnpt-waechter`, `waechter-rs/`, Abschnitt C).
Dieses Dokument friert fest, was jeder Wächter erfüllen muss. A bis B beschreiben den
**Go-Wächter** als Referenz; wo etwas nur gemessen ist, steht das dabei. Quelle der Wahrheit bleibt der Code (`internal/guard/`) und die Tests, die
hier genannt sind. Der Draht zum vermittler steht zusätzlich im [Vertrag](README.md) (Weg C).

Prüfsteine, sprachneutral von außen, gegen jeden Wächter lauffähig:

- Protokolltest ohne Docker: `internal/guard/conformance_linux_test.go`
  (`JNPT_GUARD_BIN` = Binary, `JNPT_GUARD_ARGS` = Argumente davor, beim Go-Wächter `guard`, beim Rust-Wächter leer;
  braucht root oder `sudo -n` für `unshare --pid --fork --mount-proc`; bei `CI=true` nie Skip, SEC R1).
- Docker-Sonden `probe/waechter_test.go` (`TestWaechterW1…W8`, Tag `docker`, laufen in der CI über
  `probe/run.sh`, SEC R2).

## Kanal stdio (#2065)

Die Abschnitte A bis C beschreiben den Socket-Betrieb. Für den Go-Wächter
mit `script-runner guard --kanal stdio` oder `script-runner sandbox go --kanal stdio`
gelten folgende Abweichungen. Die Compose-Dienste benutzen weiter den Socket.
`sandbox rs --kanal stdio` endet vor dem exec mit Klartext auf stderr und Exit 1.

1. PID 1 schreibt zuerst `hello` auf fd 1. Im JNPT-Profil melden die Selbsttests
   `seccomp: 2` und `profile: "jnpt"`. Die Werte kommen wie in A.1 aus dem System.
   Auf fd 0 folgt ein einzelner `job` mit dem Paket in `files`. Vier Byte Länge
   in Netzwerkreihenfolge gehen jedem JSON-Rahmen voraus. `frame.Read` prüft
   höchstens 8 MiB vor der Reservierung. `frame.DecodeToGuard` prüft die
   Feldnamen einschließlich der Dateieinträge (A2). Es gelten 1000 Dateien
   und insgesamt 4 MiB nach Base64-Dekodierung. Pfade und Lock-Hash wie in A.2.
2. Das Kind liest ausschließlich `input` über eine eigene Pipe. Die M6-Ausnahme
   gilt nur für stdout (fd 1). Es teilt sich auch bei Fehlern mit `januaport.log`
   die 64 KiB für `log` einschließlich Kürzungsmarke. Es gibt kein `output`.
   stderr (fd 2) geht nach `/dev/null`. Bei Ausnahmen meldet der Bootstrap
   nur `error_type` und gegebenenfalls `error_at`.
   Das Socketpaar hat `SOCK_CLOEXEC`. Nur sein Kindende steht in `ExtraFiles`
   und wird fd 3. Keine der beiden Protokoll-Pipes gelangt ins Kind.
3. Im Lauf sind auf fd 0 nur `tool_result`, `etl_chunk`, `etl_end`,
   `objekt_bereit`, `objekt_chunk` und `objekt_end` zulässig.
   Das Lesen läuft auch bei blockierter Weitergabe weiter. Eine weitere Antwort
   kann warten. Überlauf, zweiter Job, falsche Richtung, unbekannte Arten,
   unbekannte oder doppelte Felder und EOF führen zum Abbruch (A7).
   Der Wächter tötet das laufende Kind sofort mit SIGKILL, räumt den Prozessbaum
   ab und endet ohne `exited` mit Exit 1 und `guard: sandbox_lost` auf stderr.
   Der Läufer erkennt den Verlust am EOF vor `exited`.
4. Vor `exited` gilt „Ausgabe zuerst vollständig“ (A.3) auch hier für das Log.
   Regulär schließt `exited` den Rahmenstrom ab. Der Wächter räumt wie in A.3
   den Prozessbaum ab. Der Prozess endet ohne Wartefrist und ohne
   Wiederverbindung.

Nachweise in `internal/guard/stdio_linux_test.go` und `sandbox_stdio_test.go`.
Für `TestStdioProfil` die Tests mit `-run Stdio` im JNPT-Profil starten.

## A.1 Draht zum vermittler

| Punkt | Festlegung |
|---|---|
| Socket | `/run/script-runner/sandbox.sock` (Unix, der Wächter verbindet sich); bei Dial-Fehler alle 200 ms neu. Mit Plätzen (#2321) ist dort je Container nur der Socket-Ordner des eigenen Platzes eingehängt |
| Rahmen | 4 Byte Länge big-endian, dann UTF-8-JSON mit Feld `type`; Länge 0 ist ungültig |
| `hello` | genau ein Rahmen je Verbindung, genau die Felder `type`, `instance` (32 Hex, je Instanz neu), `isolation` (`standard` oder `gvisor`, aus `uname -r`), `seccomp` (Zahl aus `/proc/self/status`, -1 wenn unlesbar), `profile` (`jnpt` nur bei `EPERM` auf `process_vm_readv(0,…)`, sonst `other`) |
| `job` | genau ein Rahmen danach: `{type:"job", files:[{path,data_b64}], entry, input, libs?}`; `libs` leer oder 64 kleine Hexzeichen, sonst startet nichts (`exited` Code 1) |
| Größe | `MaxJobFrame` = 8 MiB (8 388 608 Byte) für jeden Rahmen, den der Wächter liest (job, `tool_result`, ETL- und Objektrahmen, Rahmen des Skripts). Geprüft **am Längenpräfix, vor jeder Allokation und ohne den Körper zu lesen**; genau 8 MiB werden gelesen, 8 MiB + 1 nicht |
| ungültiger oder abgeschnittener `job` | Länge 0, Überlänge, kein JSON, falscher `type`, EOF im Rahmen: Verbindung schließen, 200 ms warten, neu verbinden und **dieselbe** `instance` noch einmal melden; es läuft nichts |
| `output` | stdout des Skripts in Stücken bis 64 KiB; ein angebrochenes UTF-8-Zeichen wandert ins nächste Stück; keine Summenkappe (die setzt der vermittler) |
| `log` | `januaport.log` des Skripts, im Wächter auf 64 KiB samt Marke `[gekürzt]` gedeckelt, UTF-8 repariert, weitere Rahmen verworfen (`laufkern/runlog`) |
| Durchreichen | Skript → vermittler: `tool_call`, `etl_open`, `etl_next` unverändert; vermittler → Skript: `tool_result`, `etl_chunk`, `etl_end` unverändert; zusätzlich nur in Go die geprüften [Objektrahmen](README.md#objekt-lesen-2067-p4a) in ihrer jeweiligen Richtung. Für Rust gilt die lokale Abweisung nach A.1 (siehe unten). `error` gibt es nur zwischen Skript und Wächter (er behält `error_type`/`error_at` für `exited`) |
| zweiter `job` | wird gelesen und verworfen; es startet nie ein zweites Skript (`conformance … zweiter_job_und_zweite_verbindung`). Der Wächter öffnet während des Laufs keine zweite Verbindung |
| `exited` | `{type, code, signal?, error_type?, error_at?}`, siehe A.3 |
| EOF des vermittlers im Lauf | Lauf gilt als abgebrochen: **kein** `exited`, sofort `finish` (A.3), Exit-Code 0, Instanz lebt trotzdem mindestens 10,5 s ab Start |

Der Go-Wächter reicht auch `objekt_close{id}` ausschließlich vom Skript
zum Läufer durch. Nur eine passende aktive Übertragung erhält ein Ende.

**Lokale Abweisung in Rust (#2067).** Auf ein gültiges `objekt_open` vom
Skript antwortet der Rust-Wächter unmittelbar auf fd 3 mit `objekt_end`
derselben ID, `nicht_verfuegbar`, null Bytes und leerem Hash. Er reicht
keinen Objektrahmen durch. Alle anderen `objekt_*` vom Skript und alle
`objekt_*` vom Vermittler beenden den Lauf. Ein Leerrahmen an den Vermittler
löst dessen bestehenden Fehler `limit/frame` aus.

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

**Ausgabe zuerst vollständig (#2334).** Endet das Skript von selbst, geht vor `finish`:
`kill(-1, SIGKILL)` (alle übrigen Prozesse des Laufs; damit ist jedes Schreibende zu) → stdout und fd 3
bis EOF lesen und alles senden, zusammen höchstens **10 s** (`AusgabeFrist`, Rust `AUSGABE_FRIST`).
Offen ist dann höchstens eine Pipe voll (das Skript kann sie bis 1 MiB vergrößern); wie schnell sie
abfließt, bestimmt allein der vermittler. Die Frist liegt weit über jedem Stau unter Last und endet
von selbst, wenn der vermittler gar nicht mehr liest. Geerntet wird weiter erst in `finish`.

**Nicht vollständig** (Frist, Sendefehler, im Kanal stdio EOF der Gegenstelle): wie ein Abbruch, also
**kein** `exited`. Der vermittler meldet `limit/sandbox_lost`, nie `ok`; Exit-Code 0 (stdio: Exit 1,
`guard: sandbox_lost`). Ein Enkel, der stdout offen hält, verlängert nichts: Er ist vorher tot. Was
ein Kindprozess erst nach dem Ende des Skripts geschrieben hätte, entfällt. Die Wandzeit misst der
vermittler weiter selbst: Läuft sie während des Lesens ab, endet der Lauf als `timeout`. Die
Mindestlebenszeit zählt ab Start und wird durch das Lesen nicht länger.

**Reihenfolge `finish`:** `exited` senden (nicht bei Abbruch) → `kill(-1, SIGKILL)` → Ernte (`Wait4(-1, WNOHANG)` bis `ECHILD`, höchstens 2 s) →
Restprozesse? (außer PID 1 und dem Wächter selbst in `/proc`) → Verbindung schließen → warten bis **10,5 s ab Start** (`MinLifetime`, B1).
Lebt nach der Ernte noch etwas, endet der Wächter sofort mit Exit 2 (V3, ohne die Mindestlebenszeit abzuwarten).
Der vermittler nimmt die nächste Verbindung desselben Platzes erst nach dem EOF (V1).

**Exit-Codes des Containers:** 0 = Lauf sauber beendet oder abgebrochen und Prozessbaum leer; 1 = nicht PID 1 oder `PR_SET_DUMPABLE` gescheitert; 2 = Restprozesse nach der Ernte.

**Ernten (SEC F1, annehmbar):** Verwaiste Prozesse erntet der Wächter nur in `finish`, nicht während des Laufs. Ein Rust-Wächter ernte genauso und darf
dabei nie den Status des direkten Kindes verschlucken (kein `wait4(-1)` neben dem Warten aufs Kind).

**Klassifizierung Ende des Skripts → `exited` → Klasse beim vermittler** (gemessen am Go-Wächter über `waechter_ende`, lokal im Protokolltest; die Spalte „Klasse“ ist `laufkern/run.go`):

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
| W8 pids erschöpft | Docker (CI-Lauf 49252340536, `pids_limit: 128`): lebende Kinder (120) und Zombies (119) füllen die Grenze, `fork` liefert `EAGAIN`; das Skript endet regulär, der vermittler sieht in beiden Fällen `ok` (nach 0,4 s bzw. 10,7 s, der Wächter hält die Instanz 10,5 s), die nächste Instanz meldet sich sofort, der Folgelauf ist grün. Lokal mit `pids.max=128` (cgroup v1, nur Wächter samt Kindern) gleich: 119 Kinder, `exited {code:0}`, Wächter-Exit 0. Der Rust-Wächter verhält sich hier vermutlich anders (SEC R3); sein Ergebnis steht in Abschnitt C | Docker und lokal |

Der Wortlaut der Planung „SigIgn/SigCgt leer“ gilt damit für Kindprozesse des Skripts, nicht für das Python-Skript selbst; die Sonde prüft beides.

## C Der Rust-Wächter und der Schalter (S1, JanuaPort/januaport#1923)

**Schalter (SEC T1).** Der Sandbox-Dienst startet `["sandbox", "${JNPT_SANDBOX_WAECHTER:-go}"]` (beide Compose-Dateien, die Box-Kopie
ist byte-gleich). `script-runner sandbox` nimmt im Socket-Betrieb genau ein Argument, `go` oder `rs`; alles andere (leer, `mediator`, `apphost`, `go rs`,
Groß-/Kleinschreibung) beendet mit Exit 1, ohne etwas zu starten. `go` ruft den Go-Wächter, `rs` ersetzt den Prozess per
`exec("/usr/local/bin/jnpt-waechter", ["jnpt-waechter"], leere Umgebung)` als erste Handlung; scheitert das, Exit 1.
`.env` kann damit nie eine fremde Rolle (Unterbefehl) in die Sandbox bringen (`internal/hygiene`: `TestT1…`). Der Standard bleibt `go`;
`rs` ist eine **Vorschau bis zur SEC-Abnahme**.

**Bauart.** Binary `jnpt-waechter` aus `waechter-rs/`: statisch gegen musl, Edition 2024, Toolchain 1.97.0 (`rust-toolchain.toml`),
nur `serde`, `serde_json`, `libc` (zwölf Pakete in `Cargo.lock`), Standard-Fäden, kein async. Alles `unsafe` steht in `src/system.rs`,
jeder Block mit `// SAFETY:`; `clippy::undocumented_unsafe_blocks` ist in CI und Release ein Fehler (T6). Der Körper von `pre_exec`
(`kind_vorbereiten`) setzt nur Syscalls ab: Dispositionen 1..64 auf `SIG_DFL`, Maske leer, `dup2` auf fd 3, `F_SETFD` 0.

**Verhaltensgleich, mit diesen Auflagen:**

| | Belege |
|---|---|
| T1 Schalter nimmt nur `go`/`rs` | `sandbox.go`, `sandbox_test.go`, `TestT1SandboxCommandIsTheSwitchFormInBothComposeFiles`, `TestT1CheckComposeRestrictsSandboxCommand`, Sonde `TestWaechterS1SchalterNimmtNurGoUndRs` |
| T2 `hello` wahrheitsgemäß, vermittler weist Fremdprofile ab | Sonde `TestWaechterT2HelloUndAbweisungBeiderWaechter` (eigenes Profil, Docker-Standard, unconfined gegen beide Wächter, `hello`-Werte gleich) |
| T3 Box-Compose byte-gleich | `internal/hygiene` (bestehender Vergleich), gleiche Änderung in beiden Dateien |
| T4 Lieferkette | Stage `rust:1.97.0@sha256:…`, `--locked --release`, `strip`, `--remap-path-prefix`, genau eine Datei ins Image (`TestR5…`, `TestT4RustStageBuildIsPinnedAndLocked`); Release: `cargo fmt/clippy/test/deny` vor dem Build (`TestT4ReleaseRunsRustChecksBeforeBuild`) |
| T5 Fenster zwischen exec und Handler | `main`: DUMPABLE, dann Handler, dann alles andere; Sonde `TestWaechterT5DockerStopDirektNachDemStart` (`docker stop` 0 bis 400 ms nach dem Start) |
| T6 `unsafe` dokumentiert, `pre_exec` nur Syscalls | `TestT6UnsafeIsDocumentedAndPreExecIsSyscallsOnly`, clippy-Flag |
| H1 Status des direkten Kindes nie verlieren | Der Wartefaden liest ihn per `waitpid(pid)` (`Child::wait`) **vor** `kill(-1)`; Ernten erst in `finish`. Test `W5_exit3_waisen` (Exit 3 trotz fünf verwaister Enkel) |
| Rahmen des Bootstraps lesen wie Go | `utf8::json_wie_go`: einzelnes Surrogat-Escape und ungültige Bytes werden U+FFFD, bevor Typ, `log` und `error` gelesen werden; `tool_call`/ETL gehen roh durch. Test `json_wie_go_surrogate_und_bytes`, Sonde `log_canary/invalid` (rs) |

**Bewusste Unterschiede zum Go-Wächter** (Rust meldet dort, wo es abweicht, fail-closed oder gleichwertig):

- `input: null` im job wird zu `{}` (Go reicht `null` durch); der vermittler schickt immer ein Objekt.
- Ein `log`-Rahmen mit einem einzelnen Surrogat-Escape (`\ud800`) lässt sich nicht lesen und wird verworfen (Go setzt U+FFFD ein).
- Schlüsselnamen der Rahmen werden ohne Groß-/Kleinschreibung-Faltung gelesen (Go faltet).
- Zusätzliches Exit 1, wenn `/dev/urandom` oder der Signal-Handler nicht einrichtbar ist.
- Reißt `fork` oder ein Hilfsfaden unter `pids_limit` ab, meldet der Wächter `exited {code:1}`; das Ergebnis der Sonde W8 für Rust ist
  **nicht lokal gemessen** und steht im CI-Lauf der Docker-Sonden aus.

**Messwerte** (lokal, Linux 6.18, PID-Namensraum per `unshare`, `runc` nicht beteiligt; Docker stand dem Implementer nicht zur Verfügung):

| | Go-Wächter | Rust-Wächter |
|---|---|---|
| Binary im Image | 11 182 240 Byte (ganzes Mehrrollen-Binary, `-s -w`) | 733 856 Byte (nur der Wächter, `strip`, static-pie) |
| Start bis `hello` am Socket | 6,9–9,8 ms (3 Läufe) | 2,0–3,3 ms (3 Läufe) |
| Ruhe-Speicher (VmRSS, wartet auf den job) | 11,4 MiB, 7 Fäden | 0,65 MiB, 1 Faden |
| Protokolltest (`internal/guard`, ganzes Paket) | grün, 43,7 s | grün, 44,0 s (Zeit bestimmt die Mindestlebenszeit von 10,5 s je Zelle) |
| als Nicht-root mit `sudo -n` | grün | grün (`TestConformance`, `TestConformanceProbeScripts`) |

**Nicht verifiziert (Stand S1):** die Docker-Sonden gegen beide Wächter (kein Docker-Daemon beim Implementer; CI per `workflow_dispatch`),
W8 für Rust, die Verträglichkeit der Rust-Syscalls mit dem Seccomp-Profil unter Docker, die Abdeckung des Rust-Binaries durch SBOM und
Provenance der Release-Strecke (BuildKit katalogisiert ein gestripptes musl-Binary ohne `cargo-auditable` vermutlich nicht; ein Nachweis
für #187 fehlt in der Strecke, nichts erfunden) und der Bau für `aarch64` (nur geprüft: `cargo clippy --target aarch64-unknown-linux-musl`).

## A.4 Erweiterung

Neue Sprachen im Wächter oder ein Bau-Job sind eine **neue Fassung dieses Dokuments mit SEC-Abnahme** (S2/S3). Den Bau-Job spezifiziert S2, nicht diese Fassung;
hier steht nichts auf Vorrat. Jede Änderung an dieser Datei steht im Gate-Bericht mit Verweis auf SEC R4 (Lieferkette des Rust-Wächters, `waechter-rs/deny.toml`) und R5
(genau eine Datei aus dem Rust-Stage im Image: `internal/hygiene/waechter_test.go`, `.dockerignore`).

## Auflagen der SEC-Planprüfung (JanuaPort/januaport#1922)

| | Beleg |
|---|---|
| R1 kein stilles Überspringen in CI | `TestConformanceSkipPolicy`, `TestR1ProtocolTestHasBinaryInEveryGoTestJob` |
| R2 Sonden laufen irgendwo | `TestR2WaechterProbesRunInCI`, Job `probes` |
| R3 pids erschöpft | Sonde W8, Tabelle B |
| R4 Lieferkette Rust | `TestR4RustSupplyChainPinned`, `waechter-rs/rust-toolchain.toml`, `deny.toml`, Job `rust` |
| R5 genau eine Datei aus dem Rust-Stage im Image (seit S1; in S0: Gerüst wirkungslos) | `TestR5RustWaechterReachesImageAsExactlyOneFile` |
