# CLAUDE.md — desktop-runner

## Verantwortung

Desktop-Läufer für JanuaPort #1167 / #1163 D4, Windows/amd64 und Linux-Server ohne CGO.
Kopplung, signiertes Manifest, lokaler Takt, Paket-/Runtimeprüfung,
COM-Autostart und DPAPI-Journal sind implementiert. Fake-Kern, Linux-Race-Tests
und native Windows-Sonden; signiertes Windows-Release `desktop-runner-v0.1.0`
vorhanden, Live-Anlage steht aus. Manueller Installationstest: README „Installationstest“.
Windows spricht Vertrag 5 (K6b-1: Vertrag 4 plus `apps`), Linux-Server Vertrag 7 mit Rückfall auf 6.
Maßgeblich: [L1-Ergänzungen](README.md#vertrag-4-und-testaufträge);
[contract/](contract/README.md) bleibt der eingefrorene historische D0-Vertrag 1.

## Aufbau: Datei → Verantwortung

| Pfad | Inhalt |
|---|---|
| main.go | CLI und feste Fehlerausgaben |
| console.go, console_windows.go, console_other.go | GUI-Läufer (`-H=windowsgui`): reine Entscheidung `planConsole`, Windows-Anschluss an die Konsole des Aufrufers, No-op sonst (Invariante 19) |
| internal/client/http.go | Einziger HTTP-Client-Adapter, getrennte Geräte- und Bucket-Clients, E3, Tokenrollen, Widerruf, Fristen je Aufruf (Invariante 26; Server-Ausnahme K6c: fensterio/loopback_windows.go) |
| internal/client/objekt_url.go, objekt_session.go | Linux-Sandbox, Vertrag 7, Ausstellung, Quelle, Abbruch und Ergebnis je Transfer |
| internal/client/sse.go | Liest die SSE-Antwort des Lauf-Zweigs von `mcp` bis zur ersten Nicht-Benachrichtigung (Invariante 1, #1340) |
| `internal/client/manifest.go` | Manifestprüfung mit Ed25519, Cron/IANA und `OfflineAllowed` (Werkzeugdeklarationen, Pinfrist vor Gerätefrist und Zeitpunkt des letzten Syncs). |
| `internal/client/environment.go`, `internal/client/copied_lock.go`, `internal/client/copied_zip.go` | Prüfen Python-Allowlist, Lock-Hashes und Wheel-Tags einschließlich reiner `py3`-/`py2.py3`-Wheels mit `none-any`, entpacken Pakete und versiegeln Umgebungen. |
| `internal/client/engine.go`, `internal/client/halt.go`, `internal/client/bootstrap.py` | Gemeinsamer Laufplatz, Takt, Claim/Start, lokaler Halt und Rahmenkanal/MCP; `Sync`/`pinEnvironment` bereiten jeden Pin einzeln vor und trennen Pinfehler von Manifestfehlern (Invariante 25: unfertige Umgebung ohne Siegel wird ersetzt); `abschluss` schließt nach gesetztem Marker immer ab (Invariante 27). |
| `internal/client/state.go`, `internal/client/replace_windows.go`, `internal/client/replace_other.go` | Atomare OS-geschützte Dateien, Journal/Marker/Slot-Transaktion, Löschung; `loadLocked`/`saveLocked` für Leser/Schreiber unter `State.Use` |
| `internal/client/runtemp.go` | Lauf-TEMP: RunID/RunTemps, Anlegen nur neu, Aufräumen/Besen ohne Reparse-Punkte, Kind-Umgebung |
| `internal/client/log.go` | Geschlossene numerische Codes (1–12; 11 = Folgelauf, n=1 Kern lehnt die Freigabe ab; 12 = Sofortstart, n=1 Kern lehnt den Modus ab; 9, n=3: `beenden` kann den Läufer nicht erreichen), 5 × 1 MiB; Code 2: n = Klasse 1 hash, 2 runtime, 3 manifest, 4 sonst (Invariante 23); Code 10: n=1 Ablage, n=2 Aufräumen (Invariante 20) |
| `cmd/bedienfeld/main_windows.go`, `internal/panel/model.go`, `internal/panelio/link.go` | Nativer Tray-Prozess, reines Modell und getrennter Pipe-I/O-Adapter |
| `internal/pipe/schema.go`, `internal/pipe/security.go`, `internal/pipe/signature_windows.go`, `internal/pipe/transport.go`, `internal/pipe/transport_windows.go`, `internal/pipe/transport_other.go`, `internal/client/pipe.go` | Lokales Schema, Windows-Pipe, Serverprüfung, Setup-Zulassung und interne Rückfragen; seit #1726 auch das Zustandsfeld `fernstart` und die Nachricht `hinweis` (`Questions.Notify`) |
| `internal/client/folgelauf.go`, `internal/client/appfolgelauf.go`, `internal/fenster/geste.go`, `internal/fensterio/geste.go`, `internal/fensterio/geste_windows.go`, `internal/platform/inputage*.go`, `internal/platform/sessionflags.go` | Folgelauf am Gerät (#1649 A, Invariante 31): Freigabe im RAM, Scharfschalten, Claim-Runde, App-Feld `folgelauf`, Geste (Vordergrund, Eingabe nach Aktivierung, höchstens 3 s alt), Eingabealter und Sperrflag der Sitzung |
| `internal/client/sofortstart.go` | Sofortstart am Gerät (#1726, Invariante 32): Schalter `sofortstart` aus der Config, Modus im Claim (`sofortModus`, `claimSofortRound`), Sperre nach 400 `sofort_ungueltig`, Rückfrage bei `bestaetigen` (`sofortBestaetigen`, `sofortFrist`), Hinweis bei `fern` (`sofortFernHinweis`), Merkmal `sofortRunKey` |
| `probe/sofort_mutations.py` | Mutanten des Sofortstarts (lokal mit Go, ohne Docker; Windows-Kompilierung für Mutanten am Bedienfeld) |
| `internal/client/lastrun.go`, `internal/panel/lastrun.go` | Zuletzt gelaufen je Setup (#1398): Speicherstand des Läufers (seit Start) und Menüzeile, nur Zeitpunkt und Status |
| `internal/platform/security_windows.go`, `internal/platform/session_windows.go`, `internal/platform/process_windows.go`, `internal/platform/install_windows.go` | DPAPI/ACL (SecureRoot, MkdirPrivate), Instanzsperre (`Lock`, Invariante 29), WTS/LastInput, suspendierter Prozess mit gefiltertem Token (Invariante 34)/Job Object, COM/HKCU |
| `internal/platform/install.go`, `internal/platform/other.go` | Windows-Nähte und Fail-closed-Stubs für andere Systeme |
| `internal/platform/startmenu.go`, `internal/platform/startmenu_windows.go` | Startmenü-Eintrag „JanuaPort“ (#1653, Invariante 17): Naht `StartMenu`, Dateiteil `startMenuEntry` (Anlegen, Überschreiben, Aufräumen, Rücknahme; Linux-testbar), nativ nur `IShellLink`/`IPersistFile` (`writeShellLink`) und der Ordner `FOLDERID_Programs` |
| `internal/panel/instance.go`, `cmd/bedienfeld/instance_windows.go` | Einzelinstanz des Bedienfelds (#1653, Invariante 16): reines Urteil `InstanceName`/`Duplicate`, nativ das benannte Mutex (`CreateMutexW`) und die SID aus dem Token |
| `rsrc_windows_amd64.syso`, `cmd/bedienfeld/rsrc_windows_amd64.syso`, `tools/icon/` | Windows-Icon-Ressource beider Exe (#1654, Invariante 30): eingecheckte `.syso` (nur im Windows/amd64-Bau), Erzeuger als eigenes Modul, siehe [tools/icon/CLAUDE.md](tools/icon/CLAUDE.md) |
| `probe/startmenue_icon_mutations.py` | Mutanten für Startmenü, Einzelinstanz und Icon (lokal mit Go, ohne Docker) |
| `internal/platform/security_linux.go`, `server_linux.go`, `kopplung_linux.go` | Linux-HMAC/Dateirechte, Sperre, Server-Konfiguration und sichere Kopplungsmeldungen |
| `internal/client/bereitstellung.go`, `internal/client/container.go`, `internal/client/container_engine.go`, `internal/client/secrets_linux.go`, `internal/client/secrets_other.go` | Docker/Podman, Bereitstellung, T4, Startwege und Geheimnisgrenze |
| `internal/fenster/csp.go`, `internal/fenster/navigation.go`, `internal/fenster/resource.go`, `internal/fenster/umschlag.go`, `internal/fenster/bruecke.go`, `internal/fenster/settings.go`, `internal/fenster/extern.go`, `internal/fenster/linkschutz.go`, `internal/fenster/fehler.go`, `internal/fenster/diag.go` | Reines Go ohne Netz/Prozess/Datei/Windows (K6b-1): CSP-Literal, Navigation, Nachrichten, Einstellungen, Umschlag, Brücke, Wartezeit und Pause der Linkfrage |
| `internal/fensterio/gateway.go`, `internal/fensterio/lokal.go`, `internal/fensterio/host.go`, `internal/fensterio/exchange.go`, `internal/fensterio/runtime.go`, `internal/fensterio/events.go`, `internal/fensterio/webview_windows.go` | Hinter der Tür des Bedienfelds (K6b-2): Gateway (App-Token im RAM, Modus a: 401 → einmal neu; Modus b: nativer Login), Pipe-Wrapper mit drei Operationen (`status`, `anhalten`, `folgelauf`), `Host` (UI-Thread-sicher), `PanelExchange` über die vorhandene Verbindung, `Runtime` (Apps lesen, öffnen), Urteile für native Ereignisse, `Surface` (nur Windows) |
| `internal/wv2com/com_windows.go` | Nur Windows: dünner COM-Adapter für NavigationStarting, NewWindowRequested, DownloadStarting, Quelle der Webnachricht, ClearBrowsingData |
| `zeiger_test.go` | Wächter für alle `*_windows.go` (läuft auch unter Linux, #2157): Zeiger bleiben während des Aufrufs am Ort. `uintptr(unsafe.Pointer(&x))` steht nur direkt als Argument von `syscall.SyscallN`, `.Call` eines `NewProc` oder einer eigenen Hülle mit `//go:uintptrescapes`; nie über eine Variable, Closure oder Funktion ohne die Direktive. Das gilt auch für eigene `Call`-Methoden (`nativeProc`, `sysProc`) und für `x/sys`-Funktionen mit `uintptr`-Parameter (`setzeJobGrenzen`) |
| `internal/edge/chromium.go`, `internal/edge/doc.go`, `internal/edge/upstream-diff.sh` | Nur Windows: geprüfte, angepasste Kopie von go-webview2 v1.0.19 `pkg/edge` (MIT, NOTICE): kein `os.Exit`, kein `log.Fatal`, Start mit `Begin`/`Ready`/`Cancel`/`Close` statt `Embed` |
| internal/client/reader.go | `Reader`: nur lesender Zugriff des Bedienfelds auf Zugangsdaten, geprüftes Manifest und App-Siegel; `Reader.Hotkeys` liefert Tastenkürzel nur bei gültigem Siegel |
| internal/client/apphotkeys.go, internal/panel/hotkey.go, cmd/bedienfeld/hotkey_windows.go | Tastenkürzel für Setups (#1240 F-T, Invariante 22): strenges Parsen von `tasten`, Modell (Taste gleich Klick, Warten, Abweisung), Windows-Anmeldung als einzige Stelle für `RegisterHotKey` |
| `internal/client/apptoken.go`, `internal/client/applogin.go`, `internal/client/appstore.go`, `internal/client/appload.go`, `internal/client/copied_apphost.go`, `internal/client/appbilder.go` | Vertrag 5 im Client: App-Token, privates Ablegen mit Siegel, Ladeprüfung, markierte apphost-Kopie, Bilder PNG/JPEG mit Inhaltsprüfung (#1726) |
| `internal/client/envprune.go` | Abräumen (#1537): räumt am Ende jedes erfolgreichen `Sync` `envs\<key>`, `packages\<key>` und `env-<key>` ab, deren Schlüssel nicht im geprüften Manifest steht; der Schlüssel des laufenden Jobs bleibt (Invariante 28) |
| `internal/client/envschutz.go`, `internal/platform/envschutz_windows.go`, `internal/platform/envschutz_other.go`, `internal/platform/token_windows.go` | #1780 Teil 1 (Invariante 34): Naht `EnvSchutz` und ihre Aufrufstellen; Rechte an `envs\<key>` (Stub außerhalb Windows); gefiltertes Token der Skript-Kinder |
| `internal/client/appprune.go` | Entzug (#1342): räumt nach jedem Sync und im Heartbeat-Takt Ablage, WebView-Profil und Siegel nicht mehr zugewiesener Apps gegen das gespeicherte, geprüfte Manifest ab (Invariante 20); liest es von der Platte unter der Zustandssperre (Sperr-Reihenfolge, Invariante 24) |
| `contract/golden-v5/SHA256SUMS` | Prüfsummen des bytegleichen Kernspiegels von Vertrag 5 (Manifest und Routen). |
| `contract/golden-v5/antworten/` | Decoder-Goldens Vertrag 5 (#1735): bytegleicher Spiegel der Kern-Goldens für Config, Manifest (auch Bild-App und PC-App mit/ohne App-Bilder-Header), Heartbeat, Claim (normal, Folgelauf, Sofort, 204, 400) und Start, mit und ohne Opt-in-Header; der Läufer liest sie strikt über seinen API-Weg (`vertrag5_antworten_test.go`). Herkunft und Normalisierung im README dort. |
| `contract/golden-v2/antworten/` | Decoder-Goldens Server-Vertrag 2 (#1735): bytegleicher Spiegel der Kern-Goldens für Config, Heartbeat, Claim und Start eines Server-Geräts, mit und ohne Desktop-Opt-in-Header; der Läufer prüft gemeinsame Antworten und verweigert die alte Config (`vertrag2_antworten_test.go`). Herkunft und Normalisierung im README dort. |
| probe/k6b_mutations.py | Mutationen K6b-1 im Container mit Go und Python |
| `internal/testfixture/package.go` | Synthetische Gitpakete nur für Tests |
| probe/mutations.py | Negativtests unter entfernten Sperren, exakte Wiederherstellung |
| `probe/installtest.ps1`, `probe/installtest-tests.ps1`, `probe/installtest-fixture.ps1`, `probe/installtest-mutations.ps1` | Manueller Release-Installationstest, Offline-Adaptertests und isolierte Mutationen |
| `contract/README.md`, `contract/contract_test.go`, `contract/go.mod` | Vertrag/Goldens, eigenständiges D0-Testmodul |
| `../.github/workflows/desktop-runner.yml`, `../.github/workflows/desktop-runner-release.yml`, `../.github/workflows/desktop-runner-promote.yml`, `../.github/workflows/desktop-runner-installtest.yml` | Linux-/Windows-CI, signiertes Release (Tag-Push oder Dispatch, immer Pre-Release; EXE und Setup, Invariante 17), Heben auf Latest |
| `../scripts/release-tag-check.sh`, `../scripts/release-promote-check.sh`, `../scripts/check-release-inputs.sh`, `../scripts/check-release-latest.sh`, `../scripts/check-release-pins.sh` (je mit `_test.sh`) | Prüflogik von Tag-Job und Promote, L1-Wächter, Latest-Regel (#1682), Pin-Wächter: jede Action auf Commit-SHA, `setup-go` in release-erreichbaren Workflows (Name, Tag-Auslöser, Ereignis `release`, Schreibrecht auch als `write-all` oder gar kein `permissions`-Block, samt aufgerufener Workflows) mit `cache: false`, weil ein vergifteter Actions-Cache sonst signierte Fremdbytes ergäbe (#1779); laufen im Workflow `release-latest` |
| `tools/signatur-pruefen.ps1`, `tools/setup-bauen.ps1`, `tools/setup-gegenprobe.ps1`, `probe/setup-release-tests.ps1`, `probe/setup-durchlauf.ps1` | Release-Setup (#2136): Signaturprüfung vor dem Einbetten, ein Bau-Skript für Release und CI-Probe, Byte-Probe; Tests der Werkzeuge und Standardkonto-Durchlauf (nur CI) |
| `../scripts/check-release-setup.sh` (mit `_test.sh`) | Wächter über den Release-Ablauf mit Setup (Reihenfolge, Rechte je Job, Environment nur an den Signierjobs, kein Repo-Code bei `id-token`, Prüfung vor dem Bau); läuft in `desktop-runner.yml` |
| `internal/client/copied_contract.go`, `internal/client/canon_export.go`, `internal/client/package.go` | Stellen Kanonisierung, Gitobjektprüfung mit SHA-1DC und die geprüften Paketdateien bereit. Ordnerlisten höchstens 4 MiB (#2179). |
| `internal/client/paket.go` | Öffnet die Lieferung eines Skript-Pins, mit oder ohne Bibliothekspaket (`openDelivery`, Invariante 35) |
| `internal/client/types.go` | Definiert Drahttypen, striktes JSON und die Startregeln für Sitzung, Konto und Leerlauf. |
| `internal/client/helpers.go`, `internal/client/questions.go`, `internal/pipe/questions.go` | Verbinden Skript-Rahmen mit Test-Ergebnissen, Bildschirmaufnahme und lokalen Rückfragen. |
| `internal/client/element.go` | `jnpt.element` (#1919, Invariante 33): Rahmen `element`, Suche bis zur Frist, RAM-Platz für den Fensteraufbau und sein Versand |
| `internal/oberflaeche/`, `internal/platform/uia_windows.go`, `internal/platform/uia_other.go` | Reine Regeln für `oberflaeche.json`, Suche und Filter ([CLAUDE.md](internal/oberflaeche/CLAUDE.md)); UIA-Leser eines Fensters (COM ohne CGO) und Stub |
| `internal/client/python-allowlist.json`, `contract/python-allowlist.json` | Halten Laufzeit-Allowlist und Vertragsreferenz der Python-ZIP-Prüfsummen. |
| `internal/anmeldung/anmeldung.go`, `internal/fensterio/login.go`, `internal/fensterio/login_windows.go`, `internal/fensterio/loopback_windows.go`, `internal/fensterio/login_surface_windows.go` | Definieren Anmeldefluss und Rückrufprüfung und verbinden sie mit Systembrowser und nativer Anmeldeleiste. |
| `cmd/bedienfeld/apps_windows.go`, `cmd/bedienfeld/native_windows.go`, `internal/panel/tray.go` | Verbinden App-Fenster (Nähte `appSurface`, `openAsync`, `newSurface` für Tests ohne WebView; kein Fenster für eine während des Öffnens entzogene App, #1342), native Aufrufhüllen und Tray-Aktualisierung mit dem Bedienfeld. |
| `internal/platform/screenshot.go`, `internal/platform/screenshot_windows.go`, `internal/platform/screenshot_other.go` | Stellen begrenzte PNG-Ausgabe, GDI-Aufnahme und den Plattform-Stub bereit. |
| `internal/platform/install_stop_windows.go`, `internal/platform/error_windows.go` | Beenden das eigene Bedienfeld beim Deinstallieren und klassifizieren Windows-Operationsfehler. |
| `internal/dpi/dpi.go`, `internal/dpi/dpi_windows.go` | DPI-Awareness des Bedienfelds (#1628): `Declare` (Rückfallkette über injizierbare Procs), `Scale`/`Rescale`/`Box` (px·dpi/96, Rückfall 96), nur Windows `DeclareAwareness`, `ForWindow`, `ForSystem`, `Font` |
| `internal/envsnap/envsnap.go` | Hält die Prozessumgebung beim Paketstart als Vergleichsstand fest. |
| `server_other.go` | Stellt den Server-Unterbefehl auf anderen Plattformen als Linux als Fehler-Stub bereit. |
| `internal/statefixture/statefixture.go` | Schreibt synthetische Zugangsdaten, signierte Manifeste und versiegelte App-Ablagen für paketübergreifende Tests. |
| `internal/fensterio/CLAUDE.md` | Ordnet die weiteren Fensteradapter-Dateien ihren Aufgaben zu und beschreibt die persönliche PC-Anmeldung. |
| `internal/hauptfenster/` | Hauptfenster der Anmeldung mit dem Firmenkonto (#2136): Zustandsmaschine, Texte, Seite ([CLAUDE.md](internal/hauptfenster/CLAUDE.md)) |
| `internal/client/persoenlich*.go`, `anlage.go`, `pcsitzung.go` | Läufer ohne Kopplung: Warten, Abholung des Gerätetokens, Sitzungsende, Adressprüfung; HTTP-Seite der PC-Anmeldung im Fensterprozess (Invariante 36) |
| `internal/client/stilllegen.go`, `internal/platform/beenden_windows.go`, `cmd/bedienfeld/beenden_windows.go` | `beenden` für das Setup: Läufer und Bedienfeld schließen, nur ohne laufendes Skript |
| `internal/platform/vorgabe*.go` | Vorgabe der IT für die Adresse der Anlage (Registry) |
| `internal/fenster/speicher.go`, `internal/fensterio/inhalt_windows.go`, `haupt.go`, `haupt_windows.go` | Seite nur aus dem Arbeitsspeicher, Hauptfenster unter Windows, Verbindung zur Anlage und zur Pipe |
| `cmd/bedienfeld/haupt_windows.go`, `zeigen_windows.go`, `internal/panel/start.go` | Hauptfenster im Bedienfeld und Signal „zeigen“ (Invariante 16) |
| `internal/setup/` | Setup (#2136 Paket B): Ablauf von Installieren, Aktualisieren und Entfernen mit Nähten ([CLAUDE.md](internal/setup/CLAUDE.md)); Windows-Adapter in `internal/setupwin`, Programm in `cmd/setup` ([CLAUDE.md](cmd/setup/CLAUDE.md)) |

## Invarianten

1. Nur Pins am Ausführungsort `geraet:<id>`, keine `lokal`-Pins. Weg B:
   Gerät holt alles ab, keine Verbindung von der Anlage zum Gerät.
   `/api/device/v1/`, Contract-Header je Anfrage, no-store je Antwort.
   Einzige Ausnahme (#1340): Auf dem Lauf-Token-Zweig von `mcp` schickt der Läufer
   `Accept: application/json, text/event-stream` und nimmt zusätzlich genau
   `text/event-stream` mit `Cache-Control: no-cache, no-transform` an (so schreibt
   go-sdk v1.7.0 stateless); `application/json` mit no-store bleibt gültig. Der Läufer
   liest den Strom (`sse.go`), überspringt Benachrichtigungen (`method` ohne `id`) und
   verlangt als erstes anderes Ereignis die Antwort auf die eigene `id`; fremde `id`,
   Strom ohne Antwort, `Mcp-Session-Id` und mehr als 8 MiB insgesamt sind
   `ErrProtocol`. Auf jedem anderen Endpunkt und auf dem App-Zweig (`requestApp` mit
   App-Token, nur `application/json`, no-store, kein Strom-Accept) ist
   `text/event-stream` ein Protokollfehler. Schutz: `lauf_accept_test.go` gegen die
   Aufnahme `testdata/gosdk_v1.7.0_lauf_mcp.json` des echten SDK.
   Läufer-Token überall **außer `pair`**, dort kein Authorization-Header.
   Standard LAN/Tunnel, öffentlich nur Opt-in mit Allowlist und Bremse (C2).
2. Kopplung ersetzt die manuelle Tokenübergabe: Code 15 min/einmalig/60 Bit,
   Windows `pair --code` nur per argv; Linux-Server liest den Code per stdin.
   Format `<device_id>.XXXX-XXXX-XXXX` (16 kleine Hex-Zeichen,
   Crockford-Gruppen), nach 5 Fehlversuchen verbrannt, globale 429-Bremse.
   E3: nur gültiges HTTPS oder echter Loopback; selbstsigniert nur mit
   `--ca`/`--fingerprint`, kein Abschalten der Prüfung. Ed25519-Key per TOFU
   speichern; leeren Key und RFC-8032-Testvektor 1 vor jeder Speicherung
   abweisen, bestehende Kopplung erhalten. Rotation v1 nur neue Kopplung (E2).
   Widerruf: 401 `revoked`
   ohne message; Credential, Pakete/Umgebungen, Manifest und Journal löschen
   (die Gesamtlöschung der Wurzel steigt wie das Lauf-TEMP-Aufräumen nie in
   Junctions/Symlinks ein, Invariante 12; kein `os.RemoveAll`).
   `Engine.Run` endet erst, wenn begonnene Widerrufe fertig sind (`warteAufWiderrufe`), sonst bricht das Prozessende
   das Löschen ab (JanuaPort/januaport#2130 P6).
3. E1: Geräte-Manifest mit Ed25519 über exakt kanonische Bytes prüfen:
   rekursiv sortierte UTF-8-Schlüssel, kein äußerer Leerraum/BOM/LF,
   Zahlentoken verlustfrei; genaue Escape-Regeln im Vertrag. Fremde Geräte-ID,
   alte/gleiche seq oder falsche Signatur → Klasse `manifest`; alter Stand
   und letzter erfolgreicher Sync bleiben erhalten. seq uint64, dauerhaft,
   ab 1, je erfolgreichem Sync erhöht, auch bei gleichen Pins. **Einzige Ausnahme (#1391, SEC E2):** Ist die
   abgerufene signierte Hülle dieselbe wie die gespeicherte (gleiche Signatur und gleiche kanonische Bytes,
   `sameEnvelope`), gilt das nicht als Fehler: `VerifyManifest` läuft vollständig, nur mit `minSeq = gespeichert − 1`
   (Signatur, Gerät, Vertrag, Uhrmarke und Speichern wie im normalen Weg). Der Kern behält die seq bei gleichem Inhalt;
   ohne die Ausnahme endete jeder Presync und jeder Neustart-Sync mit `ErrManifest` und `scheduled` lehnte den Lauf ab.
   Jede andere Hülle mit gleicher oder kleinerer seq bleibt `ErrManifest`. Verglichen wird, was die Signatur deckt,
   nicht die rohe Serialisierung, denn der Speicher serialisiert die Hülle mit HTML-Escapes neu.
4. JSON streng mit `DisallowUnknownFields`. Windows-Heartbeat (Vertrag 4/5) ausschließlich
   `contract`, `ready`, `runner_version`, `manifest_seq`; kein Sitzungsstatus,
   keine Leerlaufzeit, kein Konto. Antwort ergänzt `manifest_seq_current`;
   bei höherem Wert Manifest holen. Nur Testaufträge dürfen `result` (JSON bis 64 KiB) senden;
   der normale Report-Weg weist es ab. `apps` wird unter v1–v4 abgewiesen und ist unter v5 Pflicht (Invariante 18),
   Setup-Beschriftungen über 40 Unicode-Zeichen ebenfalls.
5. Takt auf dem Gerät: 1 min vor jedem geplanten Lauf Manifest und bei
   neuem Commit unter Windows das Paket voll prüfen; Server prüfen vor Start
   Image-ID, Digest und Freigabe erneut online (T4). Windows offline nur ohne declared_tools und
   `max(Uhr, persistente Uhrmarke) − letzter erfolgreicher Sync < grace_hours`
   (1–72 h), sonst
   `refused/offline`. **Für die Zeitplan-Kulanz zählt ein Netzfehler oder HTTP 5xx des Kerns** (`IsOffline`, #1537): Ein 5xx beim Sync
   ist eine Störung der Gegenseite, sie greift die Kulanz und bucht nie `refused/hash`; er ist nie ein Widerruf
   (das ist allein 401 `revoked`). Werkzeuge brauchen Box/Lauf-Token. Deterministischer
   `run_key = pin/schedule/UTC-Slot`; Online-Start mit Werkzeugen über
   `runs/start`, Standbindung per `X-Jnpt-Manifest-Seq`, veraltet 409 manifest.
   Ad-hoc bleibt claim → jobs/start; Job liefert seine Freigabe-manifest_seq und holt ein älteres lokales Manifest einmal nach (Invariante 21).
   HTTP 429 ergibt dabei `refused/offline`, eröffnet aber keine Zeitplan-Kulanz.
   Windows K8: Pinfrist vor Gerätefrist, auch längere Pinfristen. Atomare
   DPAPI-Datei `clock`, fortgeschrieben bei Sync, Takt und Offline-Start. Während
   des Prozesses läuft die Marke monoton weiter; nach Neustart gilt mindestens
   die gespeicherte Marke. Defekte Uhrmarke sperrt. Ablauf verweigert mit
   Logcode `7 1`. Auch offline verweigerte Windows-Versuche tragen
   `ran_offline:true`. Das Kernarchiv hält die längste wirksame Pinfrist + 24 h
   Puffer (`Manifest.RetainUntil` als Abgleich); das Journal verfällt nicht.
6. Ein Platz je Gerät für beide Laufarten. Zweiter Claim sofort 204,
   geplanter Start bei anderem Lauf 409 busy; zweiter Start desselben Laufs
   409 already_started ohne Token. MCP ist zustandslos und verlangt beide Token. Dasselbe Tokenpaar verlangt unter Server-Vertrag 7 die ETL-Geräteroute.
7. Windows-Pakete nur für `(commit,path)` eines offenen eigenen Auftrags **oder**
   eines aktuellen eigenen Manifest-Pins, damit Sync ohne Claim funktioniert.
   Pinentzug beendet im Kern alle offenen Aufträge des Pins mit `denied` und
   bricht einen laufenden Lauf ab; script-runner liefert nur aktuelle Pins.
   Unbekannt/fremd byte-gleiche 404. Git-IDs/exakte Objektmenge vor jeder
   Ablage prüfen; fehlend/überzählig, 120000/160000, unsichere Namen oder
   Grenzen → refused/hash, kein Prozess. SHA-1DC statt crypto/sha1 (C3).
8. Windows hat drei Hash-Stufen: Git, Wheel-SHA-256 gegen Lock, Umgebungs-Manifest
   (Pfad/Größe/SHA-256) nach Entpacken und vor jedem Start. Python-ZIP
   zusätzlich gegen ausgelieferte python.org-Allowlist (C1), nicht aus Pin;
   fehlend/falsch → refused/runtime. Paket-tools = signierte declared_tools.
   **Windows-Wheel-Regel (#1392):** Native Wheels brauchen `win_amd64` und das Python-Tag `cp312` auf Python 3.12 bzw. `cp313` auf Python 3.13;
   dazu passt ABI `none`, `abi3` oder das jeweilige Interpreter-Tag. Python 3.13 akzeptiert zusätzlich `cp312` mit ABI `abi3`.
   Zusätzlich gilt ein **reines** Wheel: Das Python-Tag (an `.` zerlegt) besteht nur aus `py2` und `py3` und enthält `py3`,
   das ABI ist genau `none`, die Plattform genau `any` (keine zusammengesetzte Plattform wie `any.win32`), Groß-/Kleinschreibung
   zählt, der Dateiname hat fünf oder sechs `-`-Teile. Ob ein Wheel wirklich rein ist, prüft der Läufer nicht; die Grenze bleibt
   der SHA-256 im Lock. Entpackt wird wie bei jedem Wheel (kein neuer Weg, `..`/absolute Pfade → `refused/hash`), `.data/scripts`
   liegt unter `libs` und nirgends sonst. **`.pth` in Wheels bleibt wirkungslos, weil `site` aus ist:** Das trägt allein die `._pth`
   (`pthFile` in `environment.go`: `python3NN.zip`, `.`, `../libs`, keine `import`-Zeile). `TestPthDateiIstFestgepinnt` hält den
   Inhalt fest, `TestWindowsPthImWheelBleibtWirkungslos` belegt es mit echtem Embed-Python und einem Kanarien-Wheel (mit
   Gegenprobe: mit `import site` entstünde der Marker). Wer die `._pth` ändert, braucht eine neue SEC-Prüfung.
   Tests: `TestReineWheelsTagTabelle`, `TestReinesWheelBrauchtHashImLock`, `TestUiaProbeWheelNamen`, `TestReinesWheelEntpacktNurUnterLibs`.
9. E4: Journal zuerst für alle Ergebnisse (Windows: DPAPI CurrentUser;
   Linux: HMAC-SHA256, Dateien 0600/Verzeichnis 0700), höchstens
   200 Ergebniseinträge/16 MiB gespeicherter Bestand inkl. OS-Schutz-/Rahmen-Overhead,
   Laufmarker und Zähler; ältester Ergebniseintrag fällt mit dauerhaftem Zähler raus.
   Geschützte Laufmarker überleben Neustart; offen → interrupted,
   nie erneut starten. Keine Klartext-state.json. runs/result trägt genau
   run_key oder job_id, Freigabe-manifest_seq, Commit, Offline-Flag und
   Abschlusszeit. Box prüft historische Freigabe und führt vetLog aus.
   Erstes gewinnt dauerhaft, gleich 204/abweichend 409; erst nach 204 löschen
   (Ausnahmen gezählte Verdrängung, ein zehnmal in Folge mit HTTP 400 abgewiesenes
   ältestes Ergebnis und Widerruf). Das abgewiesene Ergebnis erhöht den
   Verlustzähler und hinterlässt die Logzeile 5; es staut den Rückstau nie.
   Alle anderen Fehler (409, 429, 503, Netz) verwerfen nie. Kein Tokenablauf-Cutoff.
10. Box hält Ad-hoc-Aufträge persistent, löscht Eingabe bei Ende; Claim nach
    Box-Neustart funktioniert. Auch Start-/Ergebnis-/Manifesthistorie bleibt;
    kein pauschales Neustart-404 mit Verwerfen. Windows: Contract 5 und unverändert Paketversion 1; Linux-Server: Contract 7 mit Rückfall auf 6,
    Updates zuerst Kern, dann Läufer; geschlossene Klassen inkl. offline und idle.
11. `refused/idle` (#1245 L): Die Startregel ist nicht erfüllt, weil nur der
    Leerlauf fehlt (Sitzung aktiv, Konto passt, Modus `idle`, Leerlauf kürzer als
    `idle_minutes`). Entsteht an derselben Stelle wie `account`, also vor Lauf-TEMP,
    Laufmarker und Spawn. Falsches Konto oder inaktive Sitzung bleibt `account`.
    Nie `idle` → `account` umdeuten (auch nicht für alte Kerne). Release-Hinweis:
    setzt einen Kern mit #1245 K voraus (er nimmt `idle` an); ein alter Kern
    antwortet 400, das Ergebnis staut nicht (Invariante 9).
    **Ausnahme Bedienfeld (#1354):** Ein Setup, das der Mensch im Bedienfeld startet, ist von der
    Leerlaufbedingung ausgenommen (der Klick setzt den Leerlauf auf 0). `localStartRefusal` ist
    `startRefusal` mit erzwungenem Modus `always`: aktive Sitzung und Konto bleiben Pflicht, fehlen sie,
    lautet die Antwort `account`, nie `idle`; Halt, Pause, Netz, Umgebung und Serverprüfung der Pipe
    gelten unverändert. Sie greift an drei Stellen: `Startbar` im Zustand (`panelStatus`), die
    Zulassung in `startPanelSetup` und in `executeReserved`, dort nur wenn der Kontext das
    Bedienfeld-Merkmal trägt (`isPanelRun`, unexportierter Kontextschlüssel `panelPermitKey`, den allein
    `startPanelSetup` setzt). Zeitplan, Ad hoc und jeder Lauf ohne diesen Kontext bleiben unter
    `startRefusal`. Das Merkmal ist kein JSON-Feld, steht in keinem Zustands-, Journal- oder Drahttyp und
    überlebt keinen Neustart (SEC A1: nach einem Neustart gilt für einen reservierten oder geclaimten Lauf
    wieder `refused/idle`). Wächter: `TestWaechterNurPipeWegSetztBedienfeldMerkmal`,
    `TestWaechterBedienfeldMerkmalNieSerialisierbar`, `TestNeustartNachSetupGiltWiederIdle`. Neue
    Aufrufer von `localStartRefusal` oder neue Setzer des Merkmals sind ein Gate-Befund.
    **Zweite Ausnahme (#1649 A, Invariante 31):** Ein vom Menschen am Gerät freigegebener Folgelauf ist ebenfalls von der
    Leerlaufbedingung ausgenommen, mit eigenem Merkmal `folgelaufRunKey` (nur `adhocWith`), zusätzlich ohne gesperrte Sitzung und nur für
    den freigegebenen Pin; sonst `refused/folgelauf`.
    **Dritte Ausnahme (#1726, Invariante 32):** Ein über den Sofort-Claim geholter Auftrag ist ebenfalls von der Leerlaufbedingung
    ausgenommen, mit eigenem Merkmal `sofortRunKey` (nur `adhocWith`), zusätzlich ohne gesperrte Sitzung; sonst `refused/account`.
12. Lauf-TEMP (#1245 L, Befund 6): Je Lauf ein neues, leeres Verzeichnis
    `%LOCALAPPDATA%\JanuaPort\desktop-runner\tmp\<RunID>\` (RunID = SHA-256 des
    Lauf-Schlüssels, genau 64 kleine Hex-Zeichen, vor jedem Pfad geprüft). Es ist
    `TEMP`, `TMP` und Arbeitsverzeichnis des Kinds, nie mehr `envs\…\runtime`
    (der Bootstrap wird per absolutem Pfad gestartet). Anlegen exklusiv (existiert
    es, `internal`, nichts übernommen), DACL wie der Läufer-Ordner, danach geprüft.
    Gelöscht wird nach dem Job-Teardown (`p.Close()`), nie währenddessen; der
    Besen beim Start räumt alles unter `tmp\` ab. Aufräumen und Besen steigen
    nie in Symlinks/Junctions/Reparse-Punkte ein (eigene Rekursion mit Lstat,
    kein `os.RemoveAll`, auch nicht in `State.Revoke`) und löschen sie nur als Verweis. Nichts überlebt einen
    Lauf, keine Größenbremse (Wanduhr-Grenze, eigene Platte). Journal, Ergebnis und
    Geheimnisse liegen nie unter `tmp\`. Die Kind-Umgebung enthält kein
    `LOCALAPPDATA`/`USERPROFILE`/`APPDATA`/`HOME*`/`TMPDIR`; ein Wert aus diesen
    Variablen wird gefiltert, `TEMP`/`TMP` zeigen nur auf das Laufverzeichnis.

13. Testauftrag: signiertes `test_device:true` UND Pinname
    `test_<erste 8 Zeichen der Geräte-ID>`, zusätzlich geprüfte Geräte-,
    Signatur- und Jobbindung (Pin, Commit, Pfad, Algo, Freigabe-seq).
    Claims enthalten kein Testmerkmal. `test_device` wird in v1 bis v5
    angenommen (#1298). `Screenshot` und `ReportTest` prüfen vor HTTP;
    `Report` weist `result` ab. Historische Freigaben liegen separat in
    DPAPI-Dateien `test-<job_id>`, nur Bindungsfelder und signiertes Manifest,
    keine Claim-Eingabe; Journaländerung nur Feld `result`. Replay
    prüft erneut. Das Siegel fällt nach bestätigtem `ReportTest` und gespeichertem Journal weg (Invariante 28). Testresultate weder offline noch über Setup-run_key.
    `StartSetup` prüft das signierte Manifest, erzeugt 128 Zufallsbits über
    `crypto/rand` (22 Zeichen base64url) und bindet `X-Jnpt-Manifest-Seq`.
    `API.Halt` meldet nur; `Engine.Halt` steuert seit L2 lokal (Invariante 14).
    L3 ergänzt Pipe und Setup-Zulassung, L4 das native Bedienfeld. L5 ergänzt
    `jnpt.frage/ergebnis/screenshot` ausschließlich über den Rahmenkanal, seit #1919 auch `jnpt.element` (Invariante 33).
    L3-2: Go prüft rohe Skript-Rahmen strikt, nie auf Python-Prüfung vertrauen.
    `ergebnis`: höchstens 64 KiB JSON einschließlich Report-Escapes, letzter
    Aufruf gilt; `None` entfernt das Feld, normale Aufträge verwerfen still.
    `screenshot`: vor GDI signierte Testfreigabe und Job-/Umgebungsbindung
    prüfen, sonst `fehler`/Python `None` und null Aufnahmen. Go-GDI ohne CGO,
    ganzer primärer Bildschirm, PNG bis 4 MiB, höchstens fünf Versuche pro Lauf
    einschließlich Fehlern; ein Versuch ist für die automatische Endaufnahme
    reserviert, somit höchstens vier explizite Aufnahmen.
    SEC-R4 F1: Endaufnahme nur ohne aktiven L2-Halt; `haltedLocked()` direkt
    davor unter `e.mu` prüfen, GDI/Upload außerhalb der Sperre. Der äußere
    Kontext erhält die Endaufnahme nach Wandzeitablauf. H2: `verified` prüft
    die Freigabe; der Pin der Laufumgebung muss zusätzlich `order.Pin` gleichen.
    Upload über `API.Screenshot`, keine Bildnachlieferung. Linux-Stub mit Fehler.
    Bei gesperrter Sitzung zeigt die Aufnahme den Sperrbildschirm; je nach
    Sitzung kann GDI nicht verfügbar sein. Das ist eine dokumentierte Grenze.

14. Lokaler Halt (#1240 L2, nur Windows): atomare DPAPI-Datei `halt`
    (`{state, until}`), vor jedem ersten Takt gelesen. B6: offline und über
    Neustart wirksam. L2-2: fehlt → `arbeitet`; unlesbar/ungültig →
    `angehalten` + dauerhaftes lokales Störungsflag, fester Logcode `8 1`.
    Speicherfehler sperren ebenfalls; erst erfolgreicher expliziter Wechsel
    löscht die Störung. Ohne Schreibzugriff ist ein neuer Zustand nicht dauerhaft.
    L2-1: Halt-Prüfung direkt vor `Spawn` innerhalb desselben `e.mu`-Abschnitts;
    Anhalten setzt den Zustand und ruft activeCancel/Kill unter genau dieser
    Sperre auf. Ergebnis `cancelled`, kein Start nach Halt zwischen Claim und Spawn.
    Pause (15/60/0 Minuten, `until` UTC) lässt den laufenden Lauf regulär enden,
    sperrt neue Slots/Claims/Testaufträge und endet automatisch. Offene Claims
    werden abgebrochen, Übergangsantworten verworfen; Heartbeat `ready` bleibt.
    Slotprüfung und atomare Slot-/Markerreservierung teilen ebenfalls `e.mu`.
    B3: Halt schränkt nur ein, Befehle starten nie. Fortsetzen umgeht keine
    bestehenden Startprüfungen. Kein Nachholen, auch nicht innerhalb der
    Fortsetzungsminute; übersprungene Slots ohne Marker/Ergebnis. Pause schwächt
    Anhalten nicht ab. `Engine.Halt`, `Pause`, `HaltStatus` bleiben die maßgeblichen
    Go-Schnittstellen; L3 leitet die geschlossenen Pipe-Befehle darauf weiter.
    Letzten Wechsel via L1-Adapter `POST /halt` nachliefern und koaleszieren,
    maximal ein Versuch je zehn Sekunden (auch Fehler). DPAPI-Datei `halt-attempt`
    erhält die Bremse bei Neustart; defekte/nicht schreibbare Bremse sperrt Meldungen.
    HTTP außerhalb von `e.mu`, damit Widerruf zurückrufen kann; alte Bestätigung
    löscht keinen neueren Wechsel. Eigener Sender läuft auch während Execute.

15. Lokale Pipe (#1240 L3, nur Windows), B1/B2: genau ein benannter Listener
    `\\.\pipe\JanuaPort.Bedienfeld.<erste 16 Hex-Zeichen SHA-256 der Benutzer-SID>`.
    Geschützte DACL nur Benutzer- und Logon-SID, keine AppContainer-/Capability-ACE.
    H1: `FILE_GENERIC_READ | FILE_WRITE_DATA` (`0x12008b`), kein `GENERIC_WRITE`
    und kein `FILE_CREATE_PIPE_INSTANCE`. Native H1-Probe: echte zweite
    Serverinstanz mit freiem Instanzplatz und installierter DACL, auch mit
    Benutzer als Besitzer; geprüftes nicht erhöhtes Medium-Token ohne aktive
    Admin-SID/Privilegien, Gegenprobe mit zusätzlichem Instanzrecht.
    Die Gegenprobe setzt eine direkte Benutzer-ACE und Medium-NWNR ausdrücklich;
    beide Instanzanlagen bekommen einen vollständigen Deskriptor statt Token-
    Standardwerten. Besitzer, Label und Kontroll-ACE werden am Handle nachgeprüft.
    Die gesamte Gegenprobe läuft in einem per `CreateProcessAsUserW` gestarteten
    nicht erhöhten Hilfsprozess, einschließlich erster Instanz; reine Thread-
    Impersonation im erhöhten CI-Prozess genügt nicht. Das primäre Kind-Token
    wird vor jeder Pipe-Anlage geprüft. Quelle, gefiltertes Token und Kind haben
    null Restricting-SIDs, damit keine zweite Zugriffsprüfung die Abweisung
    verursacht. Im Kind laufen schmale und breite DACL; die Negativprobe gegen
    die Produktions-DACL des Elternprozesses bleibt ohne Opt-in verpflichtend.
    Nur die Hilfsprozess-Proben (`standard_process` und
    `TestWindowsPipeRestrictingSIDsVerweigert`) sind Opt-in über
    `JNPT_NATIVE_TOKEN_PROBES=1`: `workflow_dispatch` mit gesetzter Variable
    in einer interaktiven Sitzung oder GATE auf dem Testgerät. Ohne Variable
    fester Skip-Text; mit Variable ist jeder Startfehler ein Testfehler.
    Die Dienst-Sitzung gehosteter Runner kann den gefilterten Helfer mit
    `STATUS_DLL_INIT_FAILED` abweisen. Keine Änderung von Window-Station-/Desktop-ACLs.
    Low-IL READ/WRITE, Fremdkonto, Remote, Squatting und Linux-DACL-Strukturtests
    bleiben vom Opt-in unabhängig.
    `CreateFile(FILE_APPEND_DATA)` allein belegt keine Instanzanlage. L3-1: ausdrücklich
    `S:(ML;;NWNR;;;ME)`; Low-IL READ und WRITE werden abgewiesen.
    `PIPE_REJECT_REMOTE_CLIENTS` und `FILE_FLAG_FIRST_PIPE_INSTANCE`; die erste
    Instanz bleibt bis zum Ende offen, auch zwischen Clients. Name besetzt oder
    Anlagefehler: genau ein Versuch, fester Logcode `9 1`, Läufer ohne Pipe,
    kein Ausweichname. Server prüft den Client-Bildpfad auf `jnpt-bedienfeld.exe`
    im eigenen Ordner. Clientbibliothek prüft `GetNamedPipeServerProcessId`,
    `desktop-runner.exe` im eigenen Ordner, vertrauenswürdiges Authenticode mit
    gleichem Herausgeber (vollständiger Subject-DER des geprüften Unterzeichners)
    und H2: gleiche Benutzer-SID aus dem Token des Server-Prozesses. Fehler →
    `Störung`, vor jeder gesendeten Nachricht. Signaturprüfung ohne UI und ohne
    Netzabruf; unzureichender lokaler Vertrauens-/Sperrlistenstand sperrt ebenfalls.
    **Zuletzt gelaufen (#1398):** Unter jedem Setup steht eine graue Zeile „zuletzt gelaufen (seit Start): <TT.MM.JJJJ HH:MM> · <ok |
    Fehler <Code> | nicht bereit | nie>“ (`panel.LastRunText`, Menü-ID `lauf:<pin>/<setup>`, nie eine Aktion). Quelle ist allein der
    Speicher des Läufers: `client.lastRuns` (lastrun.go) hält je Pin/Setup nur den letzten Lauf, den **dieser Prozess** aus dem
    Bedienfeld beendet hat (`reportPanel` in `startPanelSetup`). Zeitplan- und Ad-hoc-Läufe tragen keinen Setup-Namen und fehlen
    hier. **Kein Neustart-Überleben, absichtlich:** Das Journal löscht ein Ergebnis mit der Zustellung und kennt keinen Pin-Namen,
    `Slots` hält nur den Schlüssel des Plans. Ein neues Persistenzformat gibt es dafür nicht; deshalb sagt die Zeile „seit Start“
    (`TestLetzterLaufUeberlebtKeinenNeustart` belegt, dass nichts im State landet). Abbildung `describeLastRun`: Pin ohne Umgebung
    (#1391) ist `nicht_bereit` und schlägt einen älteren Lauf; sonst `nie`, `ok` oder `fehler` mit festem Code aus geschlossenen
    Listen (`error`, `timeout`, `limit`, `cancelled`, `internal`, `interrupted`, `refused/<Grund>`); jeder andere Text, Log, Ergebnis,
    Eingabe und Detail verlässt den Läufer nicht. Pipe: drei optionale Felder je Setup-Zeile `zuletzt` (UTC), `ergebnis`
    (`ok|fehler|nicht_bereit|nie`), `code`, nur lesend, streng kombiniert (`lastRunValid`); ein Läufer ohne die Felder zeigt keine
    Zeile. Die Härtung (Befehlsschema, Serverprüfung, Rahmengrenze 4 KiB) ist unverändert. **Stolperfalle:** Jede Zeile wird um
    17 bis 80 Byte länger; passt die Liste nicht in 4 KiB, folgt wie bisher `fehler{stoerung}`.
    Vier Byte Big-Endian-Länge plus 1–4096 Byte UTF-8-JSON; geschlossenes Schema,
    `DisallowUnknownFields`, keine Zusatz-/Doppelfelder, Nulls oder Folgedokumente.
    Golden: `internal/pipe/testdata/messages.json`. Keine Token-, Eingabe-, Pfad-
    oder Modusfelder; Status wird ausdrücklich projiziert, kein Bundle serialisiert. Die Zusatzfelder und Befehle
    der PC-Anmeldung und die eine Ausnahme von „tokenfrei“ stehen in Invariante 36.
    L3-2: jeder rohe Rahmen wird am Läufer in Go geprüft. Setup nur aus erneut
    verifiziertem Windows-Manifest (v5; v4 nur als Upgrade-Cache), ohne `frei`, bei passendem Konto/Sitzung, online,
    ohne Halt/Pause und ohne belegten/reservierten Platz. Reservierung umfasst
    HTTP und Prozessvorbereitung; Zeitplan, Ad-hoc und direktes Execute bleiben
    ausgeschlossen. Offene Claims werden abgebrochen und ihre Übergangsantworten
    verworfen; während des Setup-Laufs wird kein neuer Claim geholt.
    L1-Adapter bindet Sequenz und erzeugt die Nonce; keine
    Offline-Warteschlange für Setup-Befehle. Halt/Freigabewechsel während HTTP
    sperrt den Spawn. Unmittelbar vor Spawn wird die Setup-Freigabe unter derselben
    Engine-Sperre erneut gebunden; die L2-Haltprüfung bleibt unverändert.
    Rückfragen lokal: `frage{id,titel,text,optionen,frist_s}`, Titel höchstens
    40 Zeichen, Text 500 Zeichen, 2–4 Optionen zu je 40 Zeichen, 5–3600 Sekunden.
    H4: Titel aus dem Manifest-Pin, nie Skripttext. Vertrag 4 und 5 haben kein Pin-Label;
    Rückfall Pin-Name, auf 40 Zeichen begrenzt. Höchstens eine offene Frage je
    Lauf, in Go am echten stdout-Adapter geprüft. L4 ergänzt diesen H4-Rahmenweg
    samt Laufkontext; skriptseitiger Titel, ungültiger Rahmen oder zweite offene
    Frage → `abgewiesen`, Lauf `internal`. Ohne Panel/bei Frist `wahl:null`;
    Abbruch/Anhalten schließt ohne Wahl. `antwort.wahl` ist nullbasiert.
    L5 ergänzt den Python-Helfer in `bootstrap.py`. Rohe `ergebnis`/`screenshot`
    sind ausschließlich Skript-Rahmen mit Go-Prüfung gemäß Invariante 13;
    im Bedienfeld-Pipe-Schema bleiben sie abgewiesen.
    Setup-Projektion: Pflicht-Bool `braucht_eingabe` ausschließlich aus
    `len(frei)>0` des verifizierten Manifests; `startbar` fasst alle Sperren
    zusammen. Die zweite Schemaänderung ermöglicht den genauen Eingabehinweis.
    Ergebnis und Screenshot bleiben zusätzlich durch die L1-Testauftragsprüfung
    geschützt (Invariante 13). H3: Pipe-Serverhandles sind nicht vererbbar und
    stehen nie in der expliziten Python-Handleliste (nur stdin/stdout/NUL).
    Native Kind- und echte Python-Sonde prüfen Handle-Tabelle, Env und Kommandozeile:
    kein Pipe-Name und kein `jnpt*`. Kein Linux-Listener. K6c erlaubt genau einen kurzlebigen
    Windows-Loopback-Listener in `internal/fensterio/loopback_windows.go` (Invariante 18).
    Unbenannte/unlesbare Pipe-Endpunkte werden bei der Namensabfrage übersprungen;
    Erkennung der Eltern-Pipe, absichtlich vererbtes Handle und eine eigene
    Python-Kontrollpipe sichern die Sonden gegen falsch grüne Ergebnisse.
    Setup-Start über die Pipe (`setup_start`): Die Startregel ohne Leerlauf (`localStartRefusal`,
    #1354, Invariante 11) gilt nur für diesen Weg; das Merkmal bleibt im Kontext, nie im Draht.

16. Bedienfeld (#1240 L4; Plan-Invarianten 14/15/18): `jnpt-bedienfeld.exe`,
    separater Windows-Prozess ohne CGO, gebaut mit `-H=windowsgui`.
    `internal/panel`: reines Linux-testbares Modell. `internal/panelio`: I/O.
    `cmd/bedienfeld`: UI-Thread mit LockOSThread und Message-Loop; Pipe-Lesen
    in Goroutinen, Übergabe per PostMessage. **Neu gefasst in K6b-2 (SEC-B1–B4):** Das Bedienfeld
    als Prozess hält seit den App-Fenstern das Gerätetoken (nur lesend, Reader) und einen Netzweg
    zum Gateway, aber **nur hinter einer Tür**: `cmd/bedienfeld -> internal/fensterio` ist die einzige
    benannte Kante. `internal/panel`, `internal/panelio` und `internal/pipe` bleiben strikt ohne
    `net/http`, `internal/client`, `internal/fensterio` und freies `net`; `importExceptions` in
    `TestPanelImportWaechter` bleibt leer, der Wächter ist je Wurzel geschnitten (keine Kantenliste),
    `TestFensterioNurUeberDieTuer` prüft, dass nur `cmd/bedienfeld` die Tür nutzt. Das Bedienfeld selbst
    importiert weder `internal/client` noch `internal/platform` noch `net/http`
    (`TestBedienfeldImportiertClientNicht`, `TestPlatformNurHinterDerTuer`). Hinter der Tür gilt B3: aus
    `internal/client` nur Leser und AppAPI (`TestFensterioRuftNurLeserUndAppAPI`, AST), kein Engine-,
    Spawn-, Claim-, Schreib- oder Widerrufsaufruf; bei „revoked“ ein fester Fehler, gelöscht wird nichts
    (`TestRuntimeWiderrufLoeschtNichts`). B1: Die UI-Thread-Dateien rufen weder Gateway noch Brücke noch
    Zugangsdaten-Lesen noch Pipe-Gespräch (`TestBedienfeldUIThreadOhneNetzUndBruecke`); `Host.Receive`
    blockiert nie, Gateway und lokaler Pfad haben getrennte Plätze (`TestHostAnhaltenBleibtBeiHaengendemGatewayBedienbar`),
    ein WebView2-Absturz (`ProcessFailed`) schließt nur das Fenster (`TestHostFailBrichtAbUndNimmtNichtsMehrAn`,
    nativ `TestWindowsWebViewProzessabsturz`). B4: Über die Pipe gehen keine Zugangstoken (einzige Ausnahme: der Einmalschlüssel eines Klicks, Invariante 36); das Token wird erst beim
    Öffnen einer App gelesen (`TestReaderAppsDekodiertKeinToken`) und steht nie in Env, Kommandozeile,
    AdditionalBrowserArguments oder Benutzerdatenverzeichnis (`TestWindowsWebViewProzessbaumOhneTraeger`).
    Win32 via syscall/System32; x/sys/windows nur hinter Pipe und hinter der Tür.
    Ausschließlich `pipe.Dial()` prüft Bildpfad, Authenticode und Benutzer-SID.
    Nichts vor erfolgreicher Prüfung schreiben; kein Ausweichname, Wiederholung
    mit 5–60 Sekunden Abstand. Fünf Sekunden ohne Status oder bei blockiertem
    Schreiben beenden die Verbindung.
    §6.6: Störung aus Zustand, Fehler, Nichterreichbarkeit oder Serverprüfung
    bleibt dauerhaft violett mit exakt
    „Störung. Anhalten: abmelden oder über den Admin halten lassen.“
    Erst gültiger `zustand` nach erneuter erfolgreicher Prüfung löscht sie.
    Fehlende Win32-DLLs/Procs lösen keinen Panic aus: geprüfte Auflösung,
    Modell bleibt in Störung, keine Pipe-Verbindung. Fehlen grundlegende
    Tray-APIs, endet der Prozess ohne Anzeige; sonst fester Störungstext.
    Wächter: `TestBedienfeldProcAufloesung`, native Negativprobe
    `TestWindowsBedienfeldFehlenderProc`. Prozesssonde löst
    `kernelbase.dll!CompareObjectHandles` mit `Find()` auf, sonst Skip mit Grund.
    Menü: Zustand, Pause 15/60/bis Weiter, Weiter, Anhalten/Fortsetzen, Setups,
    „Test“ nur auf Testgeräten, „Bedienfeld schließen (Läufer arbeitet weiter)“ (ID `exit`, beendet nur das Bedienfeld, #1653). `bis` lokal;
    offline + Fristablauf → „offline, Frist abgelaufen“. Graue Setups nur bei
    `braucht_eingabe:true` mit „braucht Eingabe“ ergänzen.
    Fenster erst nach Klick, kein Toast/Autostart-Code, ein Hotkey nur für Setups und nur über Invariante 22
    (#1240 F-T); die einzige Sprechblase ist der feste Hinweis bei neuer Rückfrage (Invariante 19, #1240 A2).
    **Tray-Menü im Vordergrund (#1653, genau eine Ausnahme vom Fokusverbot):** `menu()` ruft vor `TrackPopupMenu` einmal
    `setForegroundWindow.Call(a.window)` und danach `postMessage.Call(a.window, 0, 0, 0)` (WM_NULL), wie es die Microsoft-Doku
    zu `TrackPopupMenu` verlangt; ohne Vordergrund schließt ein Tray-Menü nicht beim Klick daneben, nur nach einer Auswahl, und der
    Nutzer klickt aus Not auf „Beenden“. Der Wächter `TestFokusWaechterVordergrundNurImTrayMenue` (`foreground_guard_test.go`, läuft
    auch in `TestFokusWaechter`) verengt statt zu streichen: der Proc-String genau einmal (Deklaration `setForegroundWindow`), der
    Aufruf genau einmal, als unbedingte Anweisung in `menu` (kein Rückgabewert, keine Schleife) mit dem einzigen Argument
    `a.window`, vor `trackPopupMenu.Call`, danach WM_NULL; `menu()` hat genau einen Aufrufer, den Zweig `case wmTray` in `windowProc` unter
    `lp == 0x202 || lp == 0x205` (Mausklick, nie Hotkey, Zeitgeber, Statusereignis oder Folgelauf); `AllowSetForegroundWindow`, `AttachThreadInput`,
    `BringWindowToTop`, `SwitchToThisWindow`, `keybd_event` und `SendInput` bleiben verboten. `openDialog` und `dialogExStyle` bleiben
    unverändert (`WS_EX_NOACTIVATE`). Mutantenprobe: `TestFokusWaechterVordergrundMutanten`. Nicht am Bildschirm belegt: dass das Menü
    trotz `WS_EX_NOACTIVATE` des Besitzerfensters beim Klick daneben und mit Esc schließt (Sichtprüfung auf dem Testgerät, SEC).
    **Einzelinstanz (#1653, geändert mit #2136):** Pro Benutzer läuft ein Bedienfeld. `main` ruft nach `dpi.DeclareAwareness()` und vor `LockOSThread`,
    COM und dem ersten Fenster `if anotherInstance() { zweiterStart(zeigen); return }` (`instance_windows.go`): ein benanntes Mutex `Local\JanuaPort-Bedienfeld-<SID>`
    (`panel.InstanceName`, `CreateMutexW`, Handle bis Prozessende). Der zweite Start zeigt nie eine Sprechblase und öffnet selbst nichts. Nur mit dem Argument `zeigen`
    (Startmenü, `panel.ZeigenArgument`; unbekannte oder weitere Argumente beenden still) sendet er das Ereignis `panel.ZeigenName` ohne Daten an das erste und gibt
    ihm einmal `AllowSetForegroundWindow` für genau dessen Prozess (Ilka F1 bis F4). Der Autostart ruft ohne Argument und bleibt still. Die Wächter sind um genau
    diese Stelle verengt, nicht gestrichen: `TestZeigenNurVomStartmenueUndSymbol` samt Mutanten (`zeigen_guard_test.go`), `TestEinzelinstanzBeendetStill`,
    `TestFokusWaechter` (`AllowSetForegroundWindow` nur in `zeigen_windows.go`); `AttachThreadInput`, `keybd_event`, `SendInput`, `BringWindowToTop` und
    `SwitchToThisWindow` bleiben verboten, Dialoge und Rückfragen öffnen ohne Aktivierung. **Hauptfenster (nur am persönlichen Rechner und nach `zeigen`):** nach vorn
    geholt wird es allein vom Startmenü (`zeigen`), von der Menüzeile „Zeitplan prüfen …“ (`gewaehlt`, nur nach einer Wahl im Menü) oder vom Linksklick auf das Infobereich-Symbol (`wmTray` 0x202; dort am persönlichen Rechner statt des Menüs, Rechtsklick
    bleibt Menü), nie von Lauf, Rückfrage, Zeitplan, Statusereignis oder Hotkey. Ein geänderter Zeitplan (#2202) steht deshalb nur im Tooltip
    (`· Zeitplan prüfen`) und als Menüzeile „Zeitplan prüfen …“ (`Model.SetZeitplanPruefen`, gesetzt in `render` aus
    `ZeitplanPruefen`); ihr Klick zeigt nur das Fenster und entscheidet nichts. Vorher verliert jeder Knopf den Fokus (`vorn`, F3).
    Ein `zeigen`, auf das der Läufer noch nicht antworten konnte, verfällt nach 10 Sekunden (`zeigenFrist`); dann öffnet erst ein neuer Klick. Auf einem gekoppelten Gerät zeigt
    `zeigen` nur den Hinweis „Dieser Rechner ist als Roboter-Rechner eingerichtet“; Autostart und Menü bleiben dort unverändert. Ob Windows das Fenster wirklich in den
    Vordergrund lässt, ist nur auf dem Testgerät belegbar. **Fail-open:** Nur ein eindeutiges „gibt es schon“
    (`panel.Duplicate`: Handle erhalten und Fehler 183) beendet den Prozess; fehlende API (`nativeLoadError`), Anlagefehler oder ein verweigerter Zugriff (Name von einem
    fremden Konto belegt) lassen das Bedienfeld laufen, denn es ist die Bedienfläche für Pause und Anhalten und ein doppeltes Symbol besser als keines. Wer den Namen
    vorab belegt, kann also kein Bedienfeld aussperren, nur ein doppeltes Symbol erzwingen. Der Name enthält die SID (zweites Konto in derselben Sitzung behält sein
    Bedienfeld) und liegt in `Local\` (eine Sitzung); ist die SID nicht lesbar, gilt eine Sperre je Sitzung. Wächter: `TestEinzelinstanzBeendetStill`
    (`einzelinstanz_guard_test.go`: `CreateMutexW` genau einmal und nur in `instance_windows.go`; die Datei nennt weder Fenster-, Nachrichten-, Hinweis- noch
    Fokus-API; in `main` steht die Prüfung als `if anotherInstance() { return }` ohne Else, vor `LockOSThread`/COM/Fenster; genau ein Aufrufer), Tabellentests
    `TestInstanzNameJeBenutzer` und `TestInstanzDuplikatNurBeiEindeutigemBefund`, nativ `TestWindowsEinzelinstanzZweiteBeendet`. Der Autostart hängt am
    Mutex nicht (Aufgabe `IgnoreNew`, Invariante 17). **Infobereich-Symbol (#1654):** bleibt ein Pixel-Symbol (`makeIcon`, `CreateIcon`) in den fünf Zustandsfarben; es kommt
    nie aus der Ressource der Exe (kein `LoadIcon`/`LoadImage`/`ExtractIcon`), die Fensterklasse trägt kein Symbol
    (`TestInfobereichSymbolBleibtZustandsfarbe`, `icon_guard_test.go`). Die Marken-Ressource (Invariante 30) gilt Explorer, Taskleiste und Startmenü-Eintrag.
    Dialog „JanuaPort – <titel>“, statischer Text, 2–4 gewöhnliche Knöpfe,
    `WS_EX_NOACTIVATE`, `SW_SHOWNOACTIVATE`, kein `BS_DEFPUSHBUTTON`, kein
    Anfangsfokus/SetForegroundWindow/SetFocus/SetActiveWindow (für Dialoge ohne Ausnahme; die einzige
    SetForegroundWindow-Stelle des Bedienfelds ist das Tray-Menü, Invariante 16, Abschnitt „Tray-Menü im Vordergrund“). Höchstens einer
    offen; zweite Frage nicht anzeigen. `frage_weg`, Anhalten, Trennung und
    Frist schließen ohne Antwort; Antwort nur `antwort{id,wahl}`.
    Native Prozesssonde: echte Exe ohne Argumente, PEB/Umgebung ohne `jnpt*`
    (Exe-Name ausgenommen), Handle-Vererbung samt Gegenprobe. Läuft über den
    bestehenden Windows-Job. Kein Tray-Rauchtest/lokaler GUI-Start.
    L6 bindet Installation/zweite Aufgabe/Release gemeinsam (Invariante 17); App-Fenster: Invariante 18 (K6b-2).

17. Installation und Release (#1240 L6; Plan-Invariante 19):
    `desktop-runner.exe` und `jnpt-bedienfeld.exe` aus demselben Release im selben
    Ordner. `install` prüft die reguläre Bedienfeld-Datei vor jeder Registrierung;
    fehlt sie, fester CLI-Code E1 ohne Änderung der Einträge. Zwei Anmelde-Aufgaben:
    `JanuaPort-Desktop-<SID>` und `JanuaPort-Bedienfeld-<SID>`, beide LogonTrigger,
    InteractiveToken, LeastPrivilege, gleiche Wiederanlauf-/Akku-Eigenschaften.
    Läufer mit `run`, Bedienfeld ohne Argumente, Credential oder gesetzte Umgebung.
    Rückfall je Exe nur bei Zugriffsschutz/Richtlinie auf HKCU Run:
    `JanuaPortDesktopLaeufer` bzw. `JanuaPortBedienfeld`. Bei Installationsfehlern
    werden vorherige Aufgaben/Run-Werte wiederhergestellt; Rücknahmefehler werden
    ebenfalls gemeldet. `status` zählt beide Exe. `uninstall` versucht beide
    Autostartwege beider Exe auch bei Teilfehlern und beendet das Bedienfeld mit
    passendem Bildpfad und Benutzer-SID. Der Läufer läuft gegebenenfalls weiter.
    Install/Update/Uninstall öffnen keinen DPAPI-Zustand: Halt, Credential und
    unbestätigte Ergebnisse bleiben erhalten. Kein Start der Exe bei Installation.
    **Startmenü-Eintrag (#1653):** `install` legt nach beiden Autostartwegen für den Benutzer
    `<Programs>\JanuaPort\JanuaPort.lnk` an (der frühere Name `JanuaPort Bedienfeld.lnk` wird entfernt; `<Programs>` = `FOLDERID_Programs`, also
    `%APPDATA%\Microsoft\Windows\Start Menu\Programs`, auch umgeleitet; kein Admin). Ziel ist `jnpt-bedienfeld.exe` aus dem Ordner der Installation, Arbeitsordner
    `%SystemRoot%\System32` wie bei beiden Aufgaben (#2136, `platform.Systemordner`), **Argument `zeigen`** (#2136, Invariante 16); ein vorhandener Eintrag wird überschrieben. Der Eintrag hängt nicht am Autostartweg (auch beim HKCU-Run-Rückfall).
    Reihenfolge in `installPair`: Bedienfeld-Datei prüfen (E1, vor jeder Änderung) → Snapshots von Läufer, Bedienfeld **und Startmenü** (ein Fehler ändert nichts) →
    Läufer → Bedienfeld → Eintrag; jeder Fehler stellt Startmenü, Bedienfeld und Läufer in dieser Reihenfolge wieder her und meldet Rücknahmefehler mit
    (`errors.Join`). Die Rücknahme stellt die vorherige Verknüpfung byte-genau wieder her oder entfernt eine halb geschriebene und den dafür angelegten Ordner;
    ein schon vorhandener Ordner bleibt stehen. `uninstall` (`uninstallPair`) versucht Läufer, Bedienfeld **und Startmenü** unabhängig voneinander und
    meldet alle Fehler; das Entfernen löscht nur die eigene Verknüpfung und danach den Ordner `JanuaPort` nur, wenn er leer ist (`os.Remove`, nie `RemoveAll`;
    fremde Dateien darin bleiben). Ein Installationsfehler wegen des Startmenüs lässt `install` scheitern (alles oder nichts, wie die Autostartwege); lässt Windows den
    Ordner nicht ermitteln, ändert `install` nichts und `uninstall` meldet den Fehler und räumt den Autostart trotzdem ab. `status`/`Installed` zählen den Eintrag nicht
    (eine Verknüpfung ist kein Autostart). Nativ: nur `IShellLink` und `IPersistFile` über go-ole (`startmenu_windows.go`), COM im STA, Methoden über die Vtable, HRESULT
    als fester Fehler ohne Pfad. **Ordnername (#1653 Ziel 4):** Nur die README-Anleitung ändert sich (versionsfreier Ordner, z. B. `…\Programs\JanuaPort\Laeufer`); der Code
    kennt keinen Ordnernamen, vorhandene Bestände werden nicht umgezogen. Tests: `startmenu_test.go` (`TestInstallLegtStartmenuEintragFuerDasBedienfeldAn`,
    `TestInstallFehlerStelltAutostartUndStartmenuWieder`, `TestUninstallRaeumtStartmenuAuchBeiAutostartFehler`, `TestStartmenu*`), nativ
    `TestWindowsStartmenuVerknuepfungZielMitZeigen` und der Installtest (`probe/installtest.ps1`, `Assert-InstalltestStartMenu`); Mutanten
    `probe/startmenue_icon_mutations.py` (`menu-*`, `eintrag-*`). Nur nativ prüfbar: der Eintrag im Startmenü des Benutzers.
    Release baut beide ohne CGO und mit `-H=windowsgui` (Invariante 19); vorhandene Azure-
    Signatur für beide, je Exe Existenz und `signtool verify /pa` als Pflicht.
    **Setup im Release (#2136):** `build` → `sign` → `setup-build` (kein Environment, kein `id-token`, nur `contents: read`;
    erst `tools/signatur-pruefen.ps1` mit Unterzeichner genau `JanuaPort GmbH`, dann `tools/setup-bauen.ps1`) →
    `setup-sign` (signiert nur das Setup, kein Checkout, prüft Signatur und Herausgeber aller drei Dateien, schreibt `SHA256SUMS`) → `publish` (prüft Summen und noch einmal
    die Byte-Gleichheit beider EXE im Setup, ohne Checkout). SHA256SUMS und Provenance binden alle drei finalen Dateien.
    Die EXE werden nie neu signiert. Wächter: `scripts/check-release-setup.sh`. Heben (`release-promote-check.sh`): Releases
    bis 1.2.0 haben kein Setup und dürfen keins haben, spätere brauchen es; der Installationstest liest zwei oder drei
    Summenzeilen.
    `TestReleaseUndWindowsCI`, Install-Paartests und `probe/l6_mutations.py`;
    echte COM/HKCU-Proben über die bestehende Standardkonto-Sonde, PS-Adaptertests
    mit Argument-/Summen-Negativfällen. Fristen des Installtests unverändert.

    Release auslösen (#1682; Aufrufe in `README.md`, „Release auslösen“): Tag-Push und
    `workflow_dispatch` (Eingaben `version`, `ref`) laufen durch **einen** Bau-Pfad. Der Dispatch-Job `tag`
    (`contents` und `actions` write, nur dort; nur auf `main`) prüft per `scripts/release-tag-check.sh`
    (Version, ref einmal zur SHA, SHA auf origin/main, kein release/* (SEC B1), Tag fehlt, CHANGELOG-
    Abschnitt `## <version>` am ref = Tag-Nachricht), legt den annotierten Tag auf diese SHA und startet den
    Workflow **auf dem Tag** (`gh workflow run --ref <tag>`; ein mit GITHUB_TOKEN gepushter Tag startet
    selbst nichts, ein Dispatch schon). Bewusst nicht im selben Lauf gebaut: Environment `release-signing`
    ist an Tags gebunden, und `installtest.ps1` verifiziert die Provenance mit `--source-ref
    refs/tags/desktop-runner-v<version>`; ein Bau am main-Lauf hätte beides gebrochen. Jedes Release ist
    Pre-Release (`prerelease: true`, `make_latest: "false"`); Latest hebt nur `desktop-runner-promote.yml`
    (Pflicht-Eingabe `po_freigabe`, keine Environment; PO-Ja im Thread). Vor dem Heben lädt er die Dateien des Releases,
    prüft `SHA256SUMS` streng und den Herkunftsnachweis jeder EXE (`attestations: read`), danach vergleicht er die
    Digests der Dateien von latest damit; scheitert erst das, ist das Release schon Latest und nichts wird
    zurückgenommen (#2163). L1: Eingaben nur über `env:`
    (`check-release-inputs.sh`, `TestReleaseDispatchWeg`, `TestPromoteWorkflow`). Stolperfalle: Das Ruleset
    `desktop-runner-tags-nur-admins` lässt nur Admins Tags anlegen; ohne Bypass für GitHub Actions scheitert der
    Tag-Job (Admin-Einstellung des PO, nicht umgehen). Ein Tag bleibt nach einem Fehlschlag stehen und wird nie
    überschrieben; der Bau wird dann auf dem Tag nachgestartet.

18. PC-Fenster, fensterloser Teil (#1048 K6b-1; Plan 5, SEC K6b (a)–(c)). Kein Fenster, kein
    WebView2-Adapter, keine Änderung am Bedienfeld (das ist K6b-2).
    **Vertrag 5:** `client.WindowsContract = 5`; `apps:[{name,commit,path,mode?}]` ist unter v5 Pflicht
    (auch `[]`), sonst verboten. Name `^[a-z0-9_]{1,48}$`, `commit` 64 kleine Hex-Zeichen,
    `path == apps/<name>`, streng aufsteigend nach Name. Ein Cache v1/v3/v4 liefert beim Upgrade nur
    die Sequenz (Invariante 5/10). `mode` optional, nur a/b/leer, sonst Manifestfehler.
    Nur Bedienhilfe: b zeigt die native Anmeldeleiste, a weder Leiste noch Knöpfe/Meldungen;
    fehlend/leer zeigt sie wie bisher. **Ausnahme Wechsel b → a (#1537):** Wechselt eine offene App im Fenster von b
    (oder leer) nach a, vergisst `Surface.UpdateApps` die persönliche Sitzung wie beim Personenwechsel
    (`Login.ToDeviceMode`: `Gateway.Forget`, Host-Epoche, `about:blank`, Browserdaten löschen, neu laden) und
    gibt danach den Gerätezweig frei (`Gateway.useDevice`, `personal=false`); a → a und a → b tun das nicht. Neue geprüfte Manifeste aktualisieren auch offene Fenster
    beim Abgleich (`Reader` → `Runtime.Apps/Watch` → `Surface.UpdateApps`); asynchrones Öffnen
    übernimmt keinen älteren Anzeigestand. Rechte, `/token`, Login-Fluss und K6b-2/K6c-Sperren
    bleiben unverändert. Goldens: `contract/golden-v5/` (Kernbytes), Manifest seit #1321 mit mode,
    SHA-256 `7cfb70018cb3265f39245b43de2e0c64f2859b8be366c4b34509454058656ae6`;
    ältere Vertragsgoldens bleiben bytegleich (`TestGoldenV5AusKern`).
    Startmeldung der Leiste: „Bitte mit dem eigenen Konto anmelden.“ bleibt beim ersten
    `Login.Pump` erhalten; `NewLogin` und Control-Anlage nutzen `anmeldung.Message("start")`.
    Nach Abmelden weiterhin „Abgemeldet.“. Beleg: `TestLoginStartmeldungBleibtNachPumpUndAbmelden`,
    Mutant `leistentext-start` (lokal ohne GUI/Container).
    **App-Paket:** `AppStore.Ensure/Prepare/Open`. Erst `decodePackage` (Git-IDs, SHA-1DC/SHA-256,
    exakte Objektmenge, Namen), dann die kopierten apphost-Regeln (Modus nur 100644, ≤ 1000 Dateien,
    ≤ 4 MiB, MIME-Liste, Geheimnisregeln, kein aktives Markup). Die sieben Regeln aus `script-runner/internal/apphost/secretrules.go`
    (#1942 SEC R1) prüft `TestAppPaketGeheimnisregeln` mit den Golden-Vektoren am Paket. **Bilder (#1726, `appbilder.go`):** `.png`/`.jpg`/`.jpeg` (genau so
    geschrieben) nur mit passender Inhaltssignatur und ≤ 512 KiB je Bild, sonst `refused/hash` für das ganze Paket; Geheimnismuster und
    4-MiB-Grenze gelten auch für Bilder. Die MIME-Liste bleibt wortgleich mit der apphost (`TestCopiedApphostFunctions`); die Ergänzung steht
    nur in `loadAppPackage`. Header `X-Jnpt-Desktop-App-Bilder: 1` (Vertrag 5, `request()`) meldet die Fähigkeit dem Kern. Tests:
    `appbilder_test.go`, Mutanten `bild-*`. **Das CSP-Literal setzt der Läufer selbst
    ein** (LEAD c-6637272308): nach der Paketprüfung als erstes Element hinter dem `<head>`-Starttag jeder
    HTML-Datei (`injectCSP`), danach erst versiegeln. HTML mit eigener CSP-Meta oder ohne sauberes `<head>`
    (genau ein Starttag, davor nur Doctype/Kommentar/Leerraum/`<html>`) wird abgewiesen; `Open` prüft zusätzlich
    pro HTML-Datei, dass genau dieses Literal an erster Stelle steht (`leadingCSP`). Der Tokenizer ist nur der Vorfilter (davor weder Text noch End-Tags); die eigentliche Prüfung ist `html.Parse` auf dem fertigen Dokument: erstes Element-Kind von `head` ist die Meta mit genau `fenster.CSP`, genau eine CSP-Meta (SEC-R4 F1: Text oder `</br>` vor `<head>` schiebt die Meta für den Parser in den Body). SEC-R4 F4: Eingesetzt wird `<meta charset="utf-8">` und danach das Literal (`fenster.HeadPrefix()`, die ersten zwei Elemente von `head`); HTML mit ESC-Byte (ISO-2022-Umschaltung), NUL oder ungültigem UTF-8 wird abgewiesen, `Open` prüft beides erneut. Grund: `connect-src
    'none'` im Paket bräche `fetch` im Browser bei `fenster=beide`. Abgelegt wird privat im Staging und mit einem Umbenennen unter
    `<Zustand>\apps\<name>\<commit>\`; das Siegel (Pfad, Größe, SHA-256, auch gegen zusätzliche Dateien
    und Verweise) liegt im verschlüsselten Zustand und wird vor **jedem** `Open` geprüft. Nie
    stilles Reparieren: Eine vorhandene, nicht zum Siegel passende Ablage ergibt `refused/hash`
    ohne erneuten Abruf. Widerruf löscht über `State.Revoke` auch `apps\`; den Entzug einzelner Apps räumt der
    Läufer nach geprüftem Abgleich ab (Invariante 20).
    **App-Token:** `API.AppToken` (`POST apps/{name}/token`, leerer Körper) und `API.AppRPC` (nur
    `tools/list`, `tools/call`) senden `Authorization` (Gerätetoken) plus genau einen
    `X-Jnpt-App-Token`, nie `X-Jnpt-Run-Token`. `AppSession` hat keinen Getter und druckt sich nie.
    `fensterio.Gateway` hält sie nur im RAM, holt sie in Modus a bei 401 `unauthorized` genau einmal neu
    (kein Wiederholen bei der zweiten 401) und bildet jeden Fehler auf einen festen Code ab.
    **Fenster-Policy (`internal/fenster`):** Import-Allowlist (keine Netz-, Prozess-, Datei-,
    Windows-Pakete). `NavigationAllowed` erlaubt nur `https://app-<name mit - statt _>-pc.jnpt.invalid`
    ohne Port, Userinfo, Großschreibung, Steuer- und Nicht-ASCII-Zeichen und **nur für Pfade mit der Endung `.html`** (SEC-R4 F2: SVG, JS, JSON, MAP, TXT tragen keine CSP und laufen sonst auf der App-Origin ohne Richtlinie; kodierte Trenner `%2f %5c %00 %3f %23` abgewiesen; Einstieg `StartURL` = `/index.html`). `MessageAllowed` verlangt
    obersten Rahmen, eigene Origin und einen der fünf Befehle; andere Quellen bekommen keine Antwort.
    `Settings()` ist die Sollliste (nur `IsScriptEnabled` und `IsWebMessageEnabled` an).
    Umschlag `{id,befehl,args}`: ≤ 256 KiB, `DisallowUnknownFields`, keine doppelten Schlüssel;
    `status`/`anhalten`/`werkzeuge` verlangen `args:{}`, `werkzeug` `{name,arguments}`, `folgelauf` `{pin}` (Namensmuster, Antwort `{bis}`).
    **Plan 4c / Träger nie an die Seite:** Antworten tragen ausschließlich feste Codes
    (`fenster.Codes()`); Adapterfehler sind `*fenster.Fehler`-Sentinels, jeder andere Fehler wird
    `fehler`, nie sein Text. Ein Ergebnis mit Token-Muster (`jnpt…_<20+ Zeichen>`, `jnptpc_`,
    `jnptapp_`, auch nach JSON-Unescaping) wird zu `antwort_ungueltig` verworfen.
    **Lokal genau drei Operationen:** `fenster.Lokal` = `Status`, `Anhalten`, `Folgelauf`; `fensterio.NewLokal`
    sendet nur `status`, `anhalten` und `folgelauf` (#1649 A, Invariante 31; die Geste prüft der Host davor) über eine übergebene `Exchange` (K6b-2 bindet sie an die
    vorhandene Bedienfeld-Verbindung, es gibt keine zweite Pipe-Verbindung). `Status` projiziert nur
    `zustand`, `bis`, `netz`; `Anhalten` gilt erst, wenn der Läufer `angehalten` bestätigt. `Folgelauf` gilt erst, wenn der Zustand genau diese Freigabe zeigt (bis zu drei Nachfragen mit `status`).
    Grenze (SEC K6b (c), Invariante 15): Die Pipe-ACL schützt nicht gegen den WebView2-Hauptprozess.

    **K6b-2 (App-Fenster im Bedienfeld, SEC-B1–B4 und natives Ereignismodell):** Menüeintrag je App
    (`panel.Model.SetApps`, nur Namen), Öffnen in einer fensterio-Goroutine (`Runtime.OpenAsync`: Manifest
    prüfen, Siegel prüfen, erst dann Zugangsdaten lesen, `client.NewAPI` mit onRevoke ohne Löschen).
    `Surface` (nur Windows, UI-Thread): natives Fenster, WebView2 über `internal/edge` (Kopie von go-webview2
    v1.0.19, siehe unten) plus dünner eigener COM-Adapter `internal/wv2com` für alles, was die Bibliothek nicht durchreicht
    (Vtable-Positionen und IIDs aus WebView2.h, SDK 1.0.2535.41). **Nativ gebunden, Pflicht, sonst öffnet das
    Fenster nicht** (`RunSteps`, fester Fehler `webview_nicht_nutzbar`): `NavigationStarting` und
    `FrameNavigationStarting` (Abbruch der Navigation, auch Redirect und meta refresh; nur `.html`-Seiten der
    eigenen App laufen; die Anfrage verhindert erst Schicht 1 und 2), `NewWindowRequested` (immer `Handled`, nie ein Fenster; externe https-Links nur über
    den nativen Ja-Dialog mit Host sowie den Längen von Pfad und Abfrage (nie deren Inhalt; Hinweis ab 128 Zeichen, `LinkPromptText`, #1785), dann `ShellExecuteW`; „Öffnen“ wirkt erst 700 ms nach dem Anzeigen, ein früherer Klick wird
    verworfen und der Dialog bleibt offen, „Abbrechen“ und Schließen wirken sofort, danach 2 s lang keine neue Linkfrage,
    `fenster.Linkschutz`, #2163; Hinweisdialoge sind unberührt), `DownloadStarting` (Cancel und Handled),
    `WebMessageReceived` mit Quelle (`MessageSource` → `MessageAllowed`), `PermissionRequested` (global
    Deny), `ProcessFailed` (Fenster schließen, Host abbrechen). Dazu `Settings()` vollständig,
    `ClearBrowsingData` (A5, ICoreWebView2_13/Profile2), virtueller Host je App mit Zugriff `DENY`,
    `Layout`: Die WebView bekommt einen Bereich, auf Testgeräten darüber die native Leiste „Test – Testgerät“.
    Das Benutzerdatenverzeichnis `<Zustand>\webview\<app>` entsteht mit `platform.MkdirPrivate`
    (private DACL) und wird vom Widerruf des Läufers ohne Verweisen zu folgen gelöscht
    (`TestRevokeLoeschtWebviewOhneVerweiseZuFolgen`). `WebResourceRequested` ist Schicht 1 (siehe unten). Ein offenes Fenster
    sperrt die Dateien: Das Bedienfeld schließt das Fenster einer App, sobald sie aus der Liste verschwindet (`CloseMissing`),
    und baut gar keins, wenn sie bei Eintreffen des Öffnungsergebnisses schon fehlt (`handleOpened` prüft die zuletzt empfangene
    Liste mit `fensterio.StillAssigned` und ruft sonst nur `Opened.Close`, kein Hinweis; `TestOeffnenNachEntzugBautKeinFenster1342`,
    #1342). Das Öffnen läuft in einer Goroutine: Kam die Liste ohne die App währenddessen an, fand `CloseMissing` noch kein Fenster,
    und die Liste meldet nur Änderungen. Kommt sie dagegen während `NewSurface` (`embedding`, Nachrichtenpumpe), kehrt `drainApps`
    sofort zurück, die Liste bleibt im Kanal und schließt das neue Fenster danach in derselben Schleife
    (`TestListeWaehrendNewSurfaceSchliesstDasNeueFenster`). Die Liste leert sich sofort, wenn die Zustandsdatei fehlt. **Restgrenze:** Löschte der Läufer vor dem Schließen,
    können Reste von `webview\<app>` bleiben; das Bedienfeld löscht nichts (B3), der Läufer räumt sie beim nächsten
    geprüften Abgleich ab (Invariante 20).

    **Start des WebView ist begrenzt (VM-Befund, B1):** Die Bibliothek beendete den Prozess bei jedem Fehler
    (`os.Exit` im Fehlerrückruf) und wartete in `Embed` ohne Grenze (`GetMessage`); ein Fehlstart hing den
    UI-Thread ein. `internal/edge` ist deshalb eine Kopie mit festen Abweichungen: Fehler werden gemeldet und
    gemerkt, der Prozess endet nie; `Embed` ist durch `Begin` (stößt die Umgebung an), `Ready` (fertig oder
    erster Fehler), `Cancel` (spätere Rückrufe wirkungslos) und `Close` ersetzt; der Controller-Rückruf kehrt bei
    jedem Fehler zurück und registriert nur Berechtigungen und Prozessabsturz (das Echo der Seitennachrichten,
    `WebResourceRequested` mit `log.Fatal` und ungenutzte Rückrufe entfallen); ungenutzte Antwort-Erzeugung ist
    entfernt. `NewSurface` wartet über `WaitFor` höchstens `startFrist` (20 s) und verteilt dabei Nachrichten
    (`pumpOnce`, WM_QUIT wird für die Hauptschleife erneut eingestellt); bei Fehler oder Frist `Cancel`, fester
    Fehler, kein Fenster. Vorher prüft der Schritt "com apartment", dass der Thread ein STA ist
    (`checkThread`); `fensterio.EnterUI` initialisiert COM und das Bedienfeld ruft es direkt nach
    `LockOSThread` auf (`TestBedienfeldInitialisiertCOMAufDemUIThread`). Tests: `TestWaitForBegrenzt`,
    `TestStartFristBegrenzt`, `TestEdgeKopieOhneProzessendeUndOhneUnbegrenzteWartezeit`,
    `TestAdapterPruefteThreadUndWartetBegrenzt`; native Sonden `TestWindowsWebViewOhneCOMOeffnetNicht` und
    `TestWindowsWebViewFehlstartHaengtNicht` (erzwungener Fehlstart ohne COM). Jede native Sonde läuft auf einem
    festen Thread mit COM-STA und hat eine eigene Frist (`probeFrist`, 90 s je Sonde und Unterfall): Ein Hänger
    kostet eine Sonde, nicht den Lauf.

    **Die Kopie `internal/edge` ist Sicherheitskern (SEC-Bedingungen):** (1) Herkunft: `doc.go` nennt Repository,
    Tag `v1.0.19`, Commit `11c6e567b916645d5fe6df006681f988ac52c13d` und die `go.sum`-Prüfsumme;
    `internal/edge/upstream-diff.sh` holt das Original, prüft den Commit gegen den Go-Modulproxy und zeigt den
    Diff (`docker run --rm -v "$PWD:/w" -w /w golang:1.26.12 sh internal/edge/upstream-diff.sh`);
    `TestEdgeKopieNenntUpstream` hält doc.go, go.mod und go.sum zusammen. (2) Wächter: kein `os.Exit`, kein
    `log.Fatal`, kein `panic`, keine Endlosschleife, kein `Sleep`/`Wait`, kein `GetMessage`, kein `Embed`, keine
    Rückkanäle, die das Fenster nicht braucht (`TestEdgeKopieOhneProzessendeUndOhneUnbegrenzteWartezeit`,
    `TestEdgeKopieOhnePanicEndlosschleifeUndWarten`; Mutanten `edge-exit`, `edge-fatal`, `edge-panic`,
    `edge-endlosschleife`, `edge-sleep`, `edge-getmessage`, `edge-echo`). (3) Fehlerpfade: Auf jeden
    `errorCallback` in den Rückrufen der Umgebung und des Controllers folgt ein `return`
    (`TestEdgeRueckrufeKehrenNachFehlerZurueck`); `Ready` liefert den ersten Fehler, `NewSurface` macht daraus
    den festen Fehler `webview_nicht_nutzbar` (`RunSteps` verwirft die Ursache), das Fenster bleibt zu, Tray und
    Pipe stehen; nativ belegt `TestWindowsEdgeControllerFehlerBleibtFehler` (Controller-Start mit Elternfenster 0)
    und `TestWindowsWebViewFehlstartHaengtNicht` (Umgebung scheitert). (4) Import-Tür: `internal/edge`,
    `internal/edge/w32` und `internal/wv2com` sind für `panel`, `panelio`, `pipe` und `cmd/bedienfeld` verboten
    (`TestPanelImportWaechter`), und im ganzen Modul importiert nur `internal/fensterio` die Kopie
    (`TestEdgeNurVonFensterio`; Mutant `edge-wird-importiert`). (5) **Prüfpunkt je Läufer-Release: Upstream-
    Sicherheitsfixes.** Vor jedem Release des Läufers prüft der Releasende, ob `wailsapp/go-webview2` oder das
    WebView2-SDK nach `v1.0.19` Sicherheitsfixes veröffentlicht hat (`upstream-diff.sh` und das Changelog des
    Originals ansehen, relevant sind besonders `pkg/edge`, `internal/w32` und die COM-Aufrufe); das Ergebnis
    („nichts relevant“ oder „übernommen in Commit …“) steht im Release-Eintrag. Eine Übernahme ändert Tag,
    Commit und Prüfsumme in doc.go, go.mod und go.sum zugleich und läuft durch dieselbe SEC-Prüfung wie die
    Kopie selbst.

    **Lehre aus Sondenlauf 3:** Die CSP (`script-src 'self'`) blockiert Inline-Skripte; Probeseiten liefern ihre
    Auslöser deshalb als Dateien (`TestWindowsWebViewInlineSkriptBlockiert` belegt es). Der Gateway-Speicher der
    Sonde wird je Fall geleert, sonst beenden Ereignisse früherer Fälle spätere Warteschleifen sofort und
    machen Kontrollen blind. Diagnose je Runde (nur Sonden, nie im Betrieb): Spur je Fenster mit Quelle
    (`fenster.DiagText`: gequotet, begrenzt, Träger maskiert), Urteil `fenster.SourceVerdict` mit festem Grund,
    `NavigationCompleted` mit Erfolg und Status, Antworten als `fenster.ReplySummary` (ok oder fester Code),
    verworfene Webnachrichten mit Grund; im Fehlerfall und bei Frist wird alles ausgegeben.

    **Fremdserver-Befund (Sondenlauf 4) und drei Schichten gegen Ausleitung (SEC):** `NavigationStarting`
    brach `metaRefresh`, `location.href` und fremde Links ab (`NavigationCompleted` status 14), trotzdem kam
    `GET /ziel.html` am Testserver an. Bis die Ursache bewiesen ist, gilt das als echter Ausleitungsweg. Daher
    (1) **WebResourceRequested für alles** (`fenster.ResourceAllowed`, Filter `*` über alle Kontexte): nur der
    eigene virtuelle Host kommt durch (Dokumente zusätzlich mit der `.html`-Regel von `NavigationAllowed`,
    Unterressourcen nur mit dem Host), alles andere bekommt eine lokale 403-Antwort ohne Netz; scheitert die
    Antwort, schließt das Fenster. (2) **Netz im Browserprozess aus** (`fenster.BrowserArguments`): totes
    Proxy-Ziel `0.0.0.0:0` (kein Port, den ein anderes Konto binden kann), `<-loopback>` (auch Loopback geht
    nicht am Proxy vorbei), `--host-resolver-rules="MAP * ~NOTFOUND"` (DNS aus), kein Träger darin. Der
    Kommandozeilenwert ist keine harte Grenze: `WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS` und Richtlinien der
    Maschine oder des Benutzers können ihn übersteuern (siehe Betriebsarten der Sonde unten;
    eine Proxy-Richtlinie ist eine Restgrenze von Schicht 2). Deshalb ist Schicht 1 Pflicht. (3)
    `NavigationStarting` bleibt dritte Schicht. Belegt wird nur nativ: `TestWindowsWebViewFremdserverNull`
    (17 Wege, Loopback und eigene IPv4-Adresse des Gasts, 0 Anfragen und 0 Verbindungen, sehende Kontrolle) und
    `TestWindowsWebViewFremdserverUrsache` (ohne Schichten, nur Schicht 1, nur Schicht 2; Sec-Fetch-*,
    Sec-Purpose, Purpose und Zeitpunkt je Treffer). Auflage SEC (a): Der Schritt `umgebung` entfernt JNPT*-
    Variablen aus der Umgebung des Bedienfelds, bevor der Browser erbt (`jnptNames`); der Produktpfad des
    Datenordners (`<Cache>\JanuaPort\desktop-runner\webview\<app>`) trägt kein jnpt, der öffentliche
    Hostname `*.jnpt.invalid` ist kein Geheimnis und wird in der Sonde nur als solcher ausgenommen und gezählt.
    **Fail-closed nach Wirkung (SEC-Urteil Lauf 5):** Schicht 2 ist die tragende Sperre, Schicht 1 die Pflicht
    daneben. (a) Der Schritt `browser pruefen` liest nach dem Start die Kommandozeile des Browserprozesses
    (`get_BrowserProcessId`, PEB des eigenen Kontos) und verlangt unsere Argumente exakt
    (`fenster.BrowserCommandLineProblems`: Proxy, Umgehungsliste und Resolver genau einmal mit unserem Wert,
    `--proxy-pac-url`, `--no-proxy-server` und `--proxy-auto-detect` verboten); sonst bleibt das Fenster zu (fester
    Fehler, Tray und Halt stehen). Die Meldungen nennen nur Argumentnamen. (b) Jede gesetzte `WEBVIEW2_*`-Variable ist ein Eingriff: Der Schritt `umgebung` lehnt vor allem
    anderen ab, auch vor dem Entfernen der `JNPT*`-Variablen. Der Go-Lader setzt aber selbst im Paket-Init
    (`webviewloader/env_create.go:16-19`, `preventEnvAndRegistryOverrides` `:165-176`, nochmals vor jedem
    Aufruf `:109`) `WEBVIEW2_PIPE_FOR_SCRIPT_DEBUGGER`, `..._ADDITIONAL_BROWSER_ARGUMENTS`,
    `..._BROWSER_EXECUTABLE_FOLDER`, `..._USER_DATA_FOLDER` auf leer und `..._RELEASE_CHANNEL_PREFERENCE` auf `0`,
    damit weder Umgebung noch Registry etwas überschreiben (WebView2 prüft auf Vorhandensein, nicht auf den Wert).
    Darum vergleicht `webview2Findings` die Momentaufnahme vor dem Lader-Init (`internal/envsnap`: nur `os`,
    Importpfad sortiert vor `github.com/wailsapp`, Go initialisiert seit 1.21 in dieser Reihenfolge; hier darf
    nichts stehen) mit der Umgebung jetzt (nur diese fünf Namen mit genau diesen Werten sind der erwartete
    Zustand, jeder andere Name oder Wert ist ein Eingriff). Meldungen tragen Name und Wertlänge, nie den Wert.
    Dass ein überschriebener Wert dabei unsichtbar bliebe, fängt die Prüfung nach Wirkung ab (a). (c) Spekulatives Laden: **Schicht 1 allein ist nicht
    dicht**: Mit nur dem Ressourcenfilter lässt `<link rel=prerender>` ein echtes GET durch (Sondenlauf 7). Die
    Feature-Schalter `Prerender2` und `NoStatePrefetch` wirkten in Runtime 156 nicht und sind entfernt, ebenso
    `--disable-background-networking` und `--dns-prefetch-disable`, für die keine Messung trägt. Was hält, ist
    **Schicht 2**: Das Netz im Browserprozess ist aus, und fällt sie aus (die Kommandozeile trägt sie nicht), öffnet
    das Fenster nicht. Die Ladeprüfung der Läufer-Ablage (`client.spekulativesLaden`) lehnt zusätzlich
    `<link rel=prerender|prefetch|preconnect|dns-prefetch>` und `<script type=speculationrules>` ab; das ist eine
    kleine Zusatzschicht gegen statische Seiten, keine Sperre: dynamisch per Skript erzeugte Elemente deckt sie
    nicht ab. Grenzen von Schicht 2: Sie schützt gegen IT-Richtlinien und Versehen, nicht gegen Prozesse im selben
    Konto (die bleiben A1). Zwei Richtlinien (`ProxyMode`, `AdditionalBrowserArguments`) wurden gemessen und öffneten
    sie nicht; ob WebView2 sie überhaupt liest, ist unbelegt. Eine Übersteuerung, die nicht in der Kommandozeile
    sichtbar wird, erkennt die Prüfung nicht. `JNPT_NATIVE_WEBVIEW_PROBE_MODUS` (`beide`, `nurSchicht1`,
    `nurSchicht2`) fährt `FremdserverNull` mit genau den gewählten Schichten (etwa unter einer vom Admin gesetzten
    Richtlinie). Kontrollen je Schicht: `TestWindowsWebViewSchichtenKontrollen`
    (Seite ohne CSP: ohne Schichten sieht der Server den Abruf; mit nur Schicht 1 meldet die Spur die Anfrage als
    blockiert und es gibt 0 Treffer, `ok` der Seite zählt dort nicht, weil die lokale 403 einen no-cors-Abruf als
    geglückt erscheinen lässt; mit nur Schicht 2 scheitert der Abruf im Netz); `TestWindowsWebViewBrowserpruefungFailClosed`
    (widersprechendes Argument und `WEBVIEW2_*` lassen das Fenster nicht öffnen).
    **Berechtigungen, Maßstab ist die Wirkung:** `TestWindowsWebViewBerechtigungenAbgelehnt` prüft je Berechtigung, ob die
    Seite etwas bekommt. Zwischenablage: ein synthetischer Wert liegt vorher in der Zwischenablage des Gasts, die Kontrolle
    (`zwischenablageKontrolle`, Berechtigungen erlaubt) muss ihn lesen, sonst sagt „erhält nichts“ nichts. Geolocation:
    Ein Rückruf der Seite (Fehlercode, nie Position) ist der Beleg, Zeitablauf nie; bleibt die Abfrage hängen, ist der
    Fall rot und nennt die Windows-Standort-Einwilligung. „Ereignis lehnt ab“ (PermissionRequested mit Deny) und „Browser
    verweigert selbst“ (die Seite erhält nichts, ohne Ereignis) werden getrennt gemeldet; nur das erste belegt die
    Ereignis-Sperre. Lehren aus Lauf 8: Eine Seite im Hintergrund drosselt Zeitgeber auf 1 s, deshalb wartet die Seite
    auf den Fokus nach Zeit (5 s), nicht nach Zählern; die Sonde bringt ihr Fenster vorher in den Vordergrund
    (`forceForeground`, Alt-Trick, nur Sonde, das Ergebnis steht im Protokoll). Steht die Windows-Standort-Einwilligung
    der Maschine (`HKLM\...\ConsentStore\location`) auf `Deny`, bleibt die Standortabfrage der Seite bei `prompt` hängen, ohne
    PermissionRequested und ohne Rückruf (Lauf 8); steht sie auf `Allow`, verlangt die Sonde `PermissionRequested art=3`
    mit Deny und den Rückruf `PERMISSION_DENIED`. Ohne Rückruf bleibt der Fall rot und sagt „unbelegt“.
    Lauf 10: Zwischenablage und Standort laufen in der Sonde im `click`-Handler der Seite (Nutzeraktivierung und Fokus);
    die Seite meldet `document.hasFocus()` im Handler (`klick`), und der Host liefert den Klick auf die Fläche des
    Fensters (im Sekundentakt). Kam nie ein Klick, ist der Fall rot („kein Klick, unbelegt“), nie grün. Ein Fenster im
    Vordergrund hat noch nicht den Fokus der Seite: Das Fenster gibt ihn der WebView beim Anzeigen und bei `WM_SETFOCUS`
    (`s.chromium.Focus`, MoveFocus programmatisch; `TestSurfaceGibtDerSeiteDenFokus`), sonst landet Tastatureingabe nicht
    in der Seite, bis jemand hineinklickt (auch für Nutzer ein Mangel, nicht nur für die Sonde). Die Geolocation-Sonde
    nennt zusätzlich den Zustand des Dienstes `lfsvc` und die Standort-Einwilligung.
    **Lauf 12, echter Produktfehler:** Die WebView wurde nie sichtbar geschaltet (`seite_zustand` meldete `hidden` in allen Fällen,
    Klicks erreichten die Seite nicht, das Fenster blieb weiß). Der Schritt `show` ruft jetzt `Chromium.SetVisible(true)`
    (`PutIsVisible`) vor dem Fokus auf, bei Fehler öffnet das Fenster nicht; `WM_SIZE` schaltet beim Minimieren unsichtbar und
    beim Wiederherstellen sichtbar (`TestSurfaceSchaltetDieWebViewSichtbar`). Für alle Sonden gilt: Jede Seite meldet
    `visibilityState` über `probe.js`, sonst ist die Sonde rot; `TestWindowsWebViewSichtbarMitFarbe` liest dazu im
    Bildschirmbild die Mitte der Fläche (zwei Farben als Kontrolle). Gefährdet durch `hidden` waren: Berechtigungen
    (Chromium vertagt Abfragen für unsichtbare Seiten, passt zur hängenden Geolocation), die Vektoren des spekulativen
    Ladens (Prerender, Prefetch und Preconnect hängen am Zustand der Seite), Zeitgeber (auf 1 s gedrosselt),
    Eingabe und `hasFocus`, der Prozessbaum (andere Renderer-Prozesse). Das sind die Fälle, die nach dem Fix neu zu fahren sind.
    **SEC-R4-Auflagen (Fundstelle, Test, Mutant):** F1 Die Netzsperre trägt als Pflichtargument auch die Richtlinie für WebRTC
    (`NetworkLockArgs`, `BrowserCommandLineProblems`; `TestBrowserArguments`, `TestBrowserCommandLineWebrtcPflicht`;
    nativ `TestWindowsWebViewWebRTCNull` und die Kontrolle `TestWindowsWebViewWebRTCKontrolle`; Wirkt das Argument in
    WebView2 nicht, geht es an SEC zurück, es gibt keine Umgehung). F2 Die Kommandozeilenprüfung normalisiert Schalter
    (`--x`, `-x`, `/x`, Groß- und Kleinschreibung; `TestBrowserCommandLineAndereSchreibweisen`, `TestSplitCommandLine`).
    F3 Die zwei Aufrufe aus v1.0.19 sind ersetzt (`TestEdgeOhneDieZweiUpstreamFehler`), Ergebnis des Prüfpunkts für
    v1.0.19 bis v1.0.23 in `internal/edge/doc.go`. F4 `TestWindowsWebViewEinstellungenZurueckgelesen` liest alle 14
    Einstellungen der Sollliste zurück. F5 Aussagen korrigiert (`TestKeineFalschenAussagen`), der Klartext-Puffer von
    `credential` wird genullt (`TestStrictUndLoeschenNullt`, `TestReaderIdentityLoeschtDenKlartext`). F6 Das Fenster einer
    App schließt, wenn sie aus der Liste verschwindet (`CloseMissing`, `TestCloseMissingSchliesstNurVerschwundene`; seit #1342 öffnet auch keine mehr, die während des Öffnens verschwand, `StillAssigned`); fehlt
    die Zustandsdatei, wird die Liste sofort leer. Die Mutanten stehen in `probe/k6b_mutations.py`.
    Lauf 11: `WM_SETFOCUS` kam während `Close` und traf den geleerten Controller (`Chromium.Focus`); im Bedienfeld hätte das den
    Prozess samt Halt beendet. Jetzt prüft jede Methode der Kopie, die `e.controller` oder `e.webview` aufruft, das Feld
    vorher auf nil (`TestEdgeMethodenPruefenControllerUndWebviewAufNil`); ungenutzte Methoden ohne Prüfung sind entfernt.
    Alle Fensternachrichten in `surfaceProc` (`WM_SIZE` über `SetSize`, `WM_SETFOCUS`, `WM_CLOSE`, `WM_DESTROY`) sind damit
    gegen das Zeitfenster nach `Close` gesichert; `Pump` und die Ereignishandler prüfen `closed` bzw. den Host. Der
    Schritt `show` holt das neue Fenster in den Vordergrund (SetForegroundWindow, das Bedienfeld hat gerade die Eingabe
    des Menüklicks) und gibt der WebView den Fokus. Die Sonde meldet je Fenster die Lage (`Fenster rect=… flaeche_mitte_bildschirm`)
    und die Eingabenachrichten (`WM_PARENTNOTIFY maustaste`, `WM_LBUTTONDOWN`, `WM_ACTIVATE`, `WM_SETFOCUS`), die Seite die
    erste Aktivierung (Klick, Maus- oder Zeigertaste, Taste) mit `hasFocus` und ihren Zustand (`seite_zustand`, `fenster_fokus`).
    Eine verworfene Webnachricht (Quelle nicht lesbar) nennt in der Spur das HRESULT, ob der Zeiger leer war und die
    Seite, auf der die WebView steht (`wv2com.ReadString`); verworfen wird weiterhin fail-closed, nie zugelassen.
    Service Worker: `ClearBrowsingData` (Profile2.ClearBrowsingDataAll) wird für Service Worker nativ geprüft
    (`TestWindowsWebViewServiceWorkerWirdGeloescht`). Läufe der nativen Sonden brauchen `-test.timeout 20m`.
    Grenzen: alte Fassungen
    unter `apps\` werden nicht aufgeräumt; die Ereignisse sind unter Linux nur als Urteile geprüft, ihre
    Bindung belegt allein die native Sonde (`webview_native_windows_test.go`, Opt-in).

    **K6c P3 (persönliche Anmeldung, Vertrag 5/P2):** `internal/anmeldung` hält PKCE/State
    und prüft den Rückruf. Der native Anmelden-Knopf (b oder fehlendes/leeres mode;
    in a keine Leiste/Knöpfe/Meldungen) startet `login_windows.go` in einer
    Goroutine: `/login` mit Challenge/Port/State, geprüfte HTTPS-URL ohne Userinfo über
    ShellExecuteW, passender Loopback-Rückruf, `/session` mit Code/Verifier. Kein JWT,
    kein Refresh, keine Logout-Route; Abmelden vergisst das Token lokal.
    Genau ein `net.Listen("tcp4", "127.0.0.1:0")` in `internal/fensterio/loopback_windows.go`;
    dort allein die neue net/http-Server-Ausnahme mit ReadHeaderTimeout/MaxHeaderBytes,
    kein Client. Ab Klick höchstens fünf Minuten oder erster passender Rückruf;
    falscher State/Host: 400, Listener bleibt offen. `TestKeineListenerDownloaderOderPip`
    zählt auch null als Fehler. Fehlerrücksprung nur feste Liste ohne Code (A3).
    Anzeigename max. 128 Unicode-Zeichen ohne Steuer-/Formatzeichen, ausschließlich
    native Leiste. `person_gewechselt` entscheidet, fehlend/null bedeutet true (A4).
    Bei Wechsel/Abmelden: Gateway sperren, Host-Epoche wechseln, alte Antworten verwerfen,
    altes Dokument durch about:blank beenden, ClearBrowsingDataAll erfolgreich abwarten,
    erst dann Sitzung freigeben und neu laden (A5). Nur dieselbe weiterhin angemeldete
    Person behält Seite/Eingaben; ohne lokale Anmeldung neu laden, auch wenn
    `person_gewechselt=false`. `ErrNichtAngemeldet` der persönlichen Sitzung entfernt
    Konto und „Angemeldet“ aus der Leiste. Nur `/session`-403 `kein_zugriff` wird zu
    Zeitablauf (A8); Callback-Zugriffsfehler bleiben unverändert. A9: laufende und
    bereits wartende Antworten über Login-Wechsel geprüft (`login_r4_test.go`,
    Mutanten `login-suspend`/`host-suspend-out`).
    Auch beim Öffnen alte Profildaten löschen, ausdrücklich auch in Modus a. Keine Lockerung der Browser-Netzsperre;
    Service Worker umgehen Schicht 1, dort trägt Schicht 2 allein. B1–B4 gelten unverändert.
    Details/Tests: [fensterio/CLAUDE.md](internal/fensterio/CLAUDE.md).
    `TestWindowsWebViewAnmeldeleisteNachModus`, `TestWindowsWebViewPersonenwechselUndAbmelden` und `TestWindowsWebViewAnmeldeknopf` sind opt-in-Sonden für BOX,
    hier nur kompiliert. Lokales Adapter-Golden `internal/client/testdata/contract5_login_adapter.json`;
    bytegleicher P2-Kernspiegel aus ea50aa7a in `contract/golden-v5/contract5_login_routes.json`,
    SHA-geprüft durch `TestGoldenV5AusKern` und `SHA256SUMS`, mit `-text` gegen autocrlf geschützt.

19. GUI-Läufer und Hinweis bei neuer Rückfrage (#1240 A2, nur Windows):
    **Warum GUI.** Die Exe 0.4.0 war ein Konsolenprogramm (PE-Subsystem 3): Die Benutzeraufgabe öffnete
    bei jeder Anmeldung ein leeres Terminalfenster, dessen Schließen `run` bis zur nächsten Anmeldung
    beendete. Beide Exe werden deshalb mit `-H=windowsgui` gebaut (`TestReleaseUndWindowsCI` prüft jede
    `go build`-Zeile, Mutanten `runner-build-console`/`panel-build-console`); `-X main.version` bleibt.
    **Konsolenanschluss** (`console.go`, `console_windows.go`, `console_other.go`): `attachConsole()` ist die
    erste Anweisung von `main()`. Die reine Funktion `planConsole(args, stdoutValid, stderrValid)` entscheidet:
    `run` (jedes `args[0] == "run"`) hängt sich nie an; gültige Standard-Handles (Pipe oder Datei, z. B. `| Out-Host`,
    Installtest, Umleitung) bleiben unangetastet; je fehlendem Handle (NULL, ungültig, `FILE_TYPE_UNKNOWN`)
    wird `AttachConsole(ATTACH_PARENT_PROCESS)` aufgerufen und nur dieser Kanal auf `CONOUT$` gesetzt. Jeder
    Fehler läuft still weiter, der Exit-Code ändert sich nie. Nicht-Windows-Builds (Linux-Server) sind ein No-op.
    **Folgen für den Betrieb:** Eine GUI-Exe in einer Shell wird nicht abgewartet (PowerShell: `| Out-Host`);
    `run` im Vordergrund hat keine Konsole, Strg+C erreicht ihn nicht mehr (Ende: Abmelden oder
    Prozess beenden; `uninstall` beendet nur das Bedienfeld, Invariante 17). `GenerateConsoleCtrlEvent` und eine Konsole als Voraussetzung gibt es im Code nicht;
    Kindprozesse laufen weiter mit `CREATE_NO_WINDOW` und expliziten Pipe-Handles (`process_windows.go`).
    **Hinweis.** Neue Rückfrage (`jnpt.frage`) öffnet kein Fenster. Damit der Mensch sie nicht verpasst, meldet
    `Model.TakeNotice()` genau einmal je angezeigter neuer Rückfrage einen fälligen Hinweis; `render()` setzt ihn
    unter `a.tray && TakeNotice()` als eigenen `NIM_MODIFY` mit `NIF_INFO` (`notify`, `NIIF_INFO|NIIF_NOSOUND`).
    **Seit #1726 gibt es genau zwei feste Hinweistexte** (Invariante 32): `panel.NoticeText` je neuer Rückfrage und
    `panel.FernstartNoticeText` „JanuaPort startet einen Fernlauf“ je Fernstart (`Model.TakeFernNotice`); beide gehen nur über
    `notify(text)`, das nur `render` aufruft, je unter dem eigenen `Take…`.
    Text fest im Code (`panel.NoticeTitle` „JanuaPort“, `panel.NoticeText` „JanuaPort braucht eine Antwort“),
    **nie** Titel, Text oder Pin der Rückfrage, weil der Hinweis sichtbar auf dem Bildschirm steht; der Inhalt
    bleibt in Menü und Dialog. Der Zeiger auf den Dialog, nicht die Frage-ID, trägt die Einmaligkeit (IDs
    zählt jedes Skript ab „1“). Entfällt die Frage vor dem Abholen (Entfernung, Frist, Anhalten, Trennung),
    gibt es keinen Hinweis; eine zweite, nicht angezeigte Frage meldet nichts. `trayFlags` bleibt
    `1 | 2 | 4`; NIF_INFO steht nur in `notify`. Weiterhin keine Aktivierung, kein `SetForegroundWindow`,
    `WS_EX_NOACTIVATE` bleibt, der Dialog öffnet nur per Klick. Wächter: `TestFokusWaechter`
    (Flags nur `trayFlags` in `render`, `nifInfo` nur in `notify`), `TestHinweisNurAnEinerStelle` (zwei feste Texte,
    ein `NIM_MODIFY`, `notify` genau zweimal in `render`, je unter `TakeNotice` bzw. `TakeFernNotice`, Titel immer `NoticeTitle`), Modelltests `TestHinweis*`; Mutanten
    `balloon-flag`, `balloon-in-render`, `notice-*` in `probe/l4_mutations.py`. Ob Windows den Hinweis zeigt
    (Fokus-Assistent, Benachrichtigungseinstellungen), ist nur nativ prüfbar.
    **Symbol nach Autostart:** `render()` setzt `a.tray` aus `panel.TrayUpdate(a.tray, …)`: Scheitert die erste
    Operation (ADD/MODIFY), folgt die andere, weil das Symbol beim ersten Neustart nach `install` schon da sein
    kann; sonst bliebe `tray` falsch und `TakeNotice` würde nie geprüft (Test `TestTrayUpdateVersuche`).

20. Entzug von Apps (#1342, Windows): `pruneStored` (`appprune.go`) räumt ab, was nicht mehr als App im
    **zuletzt erfolgreich geprüften, gespeicherten** Manifest steht (seit #1421 der gespeicherte Stand auf der Platte, `State.loadLocked("manifest")`, nicht `e.view()`,
    erneut mit `VerifyManifest` geprüft). Es läuft (1) nach jedem erfolgreichen `Engine.Sync` (nach Signatur-,
    Geräte-, Sequenz- und Vertragsprüfung, Pin-Schritt und Speichern des Manifests; ein kaputter Pin hält den Sync nicht auf, Invariante 23) vor `ensureApps` und
    (2) **im Takt des Heartbeats** in `Run` (alle 60 s, rein lokal, auch offline und ohne neue Sequenz). Grund für
    (2), der Hauptfall: Der Entzug kommt mit einem neuen Manifest, der Sync räumt sofort ab, das Bedienfeld erfährt
    es erst danach und schließt das Fenster (`CloseMissing`; ein noch öffnendes Fenster wird gar nicht gebaut, `handleOpened`); zum Zeitpunkt des Sync ist `webview\<app>` also
    typischerweise noch gesperrt, und der Takt löscht es beim nächsten Durchlauf. Keine Netzanfrage. Ist das
    gespeicherte Manifest leer oder nicht prüfbar (Signatur, Gerät, Format), wird nichts gelöscht; nie nach
    Offline-, Parse-, Signatur-, Lese- oder Sequenzfehlern eines Sync (der speichert dann nichts Neues; auch nicht nach offline gescheitertem Paketabruf, Invariante 23); Server
    (Verträge 6 und 7, `apps` fehlt) räumen nichts ab. Das Manifest wird unter `State.Use` gelesen (Sperr-Reihenfolge: Invariante 24), damit der Takt keine
    App löscht, die ein gleichzeitiges `Prepare` gerade gegen ein neueres Manifest ablegt. **Pfade nur aus lokaler Aufzählung:** Der Läufer zählt die direkten
    Einträge von `<Zustand>\apps` und `<Zustand>\webview` selbst auf (`os.ReadDir`), nie aus Servernamen. Gelöscht
    wird nur ein Eintrag mit gültigem App-Namen (`fenster.ValidAppName`, wie im Manifest), der nicht im geprüften
    Manifest steht. Ungültige Namen (`.prepare-*`, Großbuchstaben, Punkte, Trenner), fremde Dateien und alle
    anderen Bereiche (`tmp`, Journal und Zustandsdateien; `envs`, `packages` und `env-*` räumt dagegen der Sync ab, Invariante 28) bleiben unberührt. Entfernt werden `apps\<name>` (alle Commits),
    `webview\<name>` und die Siegel `app-<name>-<commit>` (`sealOwner`, aus dem lokalen Wurzelverzeichnis). Mit dem
    Siegel entfallen die Kürzel der App (Invariante 22): `Reader.Hotkeys` liefert sie nur bei gültigem Siegel, und das Bedienfeld
    meldet beim nächsten Abgleich alle ab und neu an, ohne eigenen Entzugspfad.
    **Kein Verweis wird verfolgt:** Gelöscht wird mit `removeTree` (Lstat-Rekursion, kein `os.RemoveAll`); ist ein
    Eintrag selbst Symlink oder Junction, verliert nur der Verweis, nie sein Ziel. Ist `apps\` oder `webview\`
    selbst kein echtes Verzeichnis, wird darin nichts gelöscht (Logcode `10 2`).
    **Sperre statt Verlust:** Alle Löschschritte laufen unter `State.Use` (wie `AppStore.Prepare`), also
    serialisiert gegen Prepare und Widerruf. Ist ein Ordner gesperrt (Fenster, WebView2-Prozess), bleibt er liegen,
    der Abgleich geht weiter und scheitert nicht, Läufe laufen weiter; im Log steht nur der feste Code `10 2`
    (Code 10 `LogAppFault`, n=1 Ablage, n=2 Aufräumen), **nur beim ersten Fehlschlag in Folge** (`pruneFault`,
    kein Spam im Takt; nach einem Erfolg wieder scharf). Der nächste Takt versucht es erneut. Reihenfolge: erst Ablage, dann Siegel (nur wenn `apps\<name>` weg ist), dann Profil. So trifft eine
    zurückkehrende App nie auf eine Ablage ohne Siegel (`refused/hash`, Invariante „nie stilles Reparieren“).
    **Rückkehr:** Kommt die App ins Manifest zurück, lädt `ensureApps` sie wie beim ersten Mal; das WebView-Profil
    beginnt leer, eine Anmeldung muss neu erfolgen. **Das Manifest entscheidet:** Auch eine gestoppte App, die
    kurz fehlt, wird abgeräumt (das Profil ist nur ein Zwischenspeicher, die Daten liegen im Kern). **Nicht im
    Umfang:** alte Commits einer weiter zugewiesenen App (`apps\<name>\<commit>`), der Widerruf des Geräts
    (`State.Revoke` löscht weiter alles), das Bedienfeld (löscht nichts, schließt nur Fenster per `CloseMissing` und baut für eine entzogene App keins, `StillAssigned`).
    **Grenzen:** Der Takt ist der Heartbeat (60 s); ein gesperrter Ordner bleibt höchstens bis zum Durchlauf nach
    der Entsperrung liegen, auch ohne neue Sequenz. Ein zum
    Teil gelöschter `apps\<name>\<commit>` (Sperre mittendrin) lässt eine zurückkehrende App mit `refused/hash`
    stehen, bis er weg ist. Die Tests simulieren die Sperre unter Windows mit einem offenen Dateigriff ohne
    `FILE_SHARE_DELETE`, sonst mit Rechteentzug; ein laufendes `msedgewebview2.exe` ist nicht belegt (Beleg auf
    dem Testgerät). Tests: `TestEntzugRaeumtAppProfilUndSiegelAb`, `TestRueckkehrLaedtDieAppNeuMitLeeremProfil`,
    `TestAufraeumenLoeschtNurGueltigeNamen`, `TestVerweisUnterAppsUndWebviewWirdNichtVerfolgt`,
    `TestVerweisAlsAppsOderWebviewWurzelBleibtUnberuehrt`, `TestKeinLoeschenBeiGescheitertemOderUngeprueftemAbgleich`,
    `TestGesperrterOrdnerBleibtUndWirdBeimNaechstenAbgleichGeloescht`, `TestAufraeumenLaeuftUnterZustandssperreOhneRemoveAll`, `TestTaktRaeumtGesperrtenOrdnerOhneNeueSequenzAb`,
    `TestTaktLoeschtNurGegenPruefbaresGespeichertesManifest`, `TestTaktOhneEntzugLaesstAllesUndLogtNichts`,
    `TestRunRuftDenAufraeumtaktAuf`, `TestTaktNimmtDasGespeicherteManifestVonDerPlatte`, `TestTaktUnterZustandssperreNimmtNieDieEngineSperre`,
    `TestTaktGegenPauseFortsetzenBleibtLebendig` (Invariante 24).
21. Ad-hoc holt das Manifest nach (#1343): Ist die lokale Manifest-Sequenz kleiner als `manifest_seq` des Auftrags,
    ruft `adhoc` genau **einmal** `Sync` auf, liest den Stand neu und prüft Pin (Name, Commit, Pfad, Algorithmus)
    und Sequenz mit denselben Regeln wie zuvor; erst danach gilt `refused/manifest`. Vorbild ist der
    Zeitplan-Pfad bei `409 manifest`. Beim Nachholen ergeben Netzfehler, HTTP 5xx und 429 `refused/offline`
    ohne Start, Signatur- und Sequenzfehler weiter `refused/manifest` (#2076). Das Dienstjournal erhält nur feste Klassen. Läuft `StartBy` beim Nachholen ab, endet der Auftrag wie bisher (`internal`). Passt die
    Sequenz und fehlt nur der Pin, gibt es kein Nachholen; es gibt keine Schleife und kein Kernfeld.
    Tests: `TestAdhocHoltVeraltetesManifestEinmalNach`, `TestNachholenDrossel`.
22. Tastenkürzel für Setups (#1240 F-T, nur Windows): Ein Kürzel tut genau das, was der Klick auf den Setup-Eintrag im
    Infobereich-Menü tut. **Einziger Weg:** `Model.PollHotkey` ruft `Choose("setup:"+pin+"/"+setup)`, also dieselbe Prüfung
    (online, nicht beschäftigt, nicht pausiert, nicht angehalten, Setup im geprüften Manifest, keine freien Felder); eine
    zweite Freigabeprüfung oder ein direkter Befehl wäre ein Gate-Befund (`TestTasteGleichKlick`: `Effects(Taste) ==
    Effects(Klick)` für online, offline, beschäftigt, pausiert, angehalten, braucht Eingabe, Setup nicht im Manifest, Störung;
    Mutant `taste-ohne-freigabepruefung`). **Quelle:** Feld `tasten` der `jnpt.app.json` (Liste `{taste, pin, setup}`), im
    Kern zugelassen als Strg+Alt+F1 bis F12, jede Taste einmal, Namen `^[a-z0-9_]{1,48}$`. `loadAppPackage` hält die
    Wurzel-`jnpt.app.json` zurück, `AppStore.Prepare` parst `tasten` mit `parseHotkeys` (kanonisches JSON ohne doppelte
    Schlüssel, geschlossene Einträge, dieselbe Grammatik) und legt es im `appSeal` im verschlüsselten Zustand ab, **nie im
    Ordner der WebView** (`TestTastenVersiegeltUndNichtImWebViewOrdner`, `appstore_test.go` „jnpt.app.json wurde abgelegt“).
    Ein ungültiges Feld sperrt nur die Kürzel, nicht die App. `Reader.Hotkeys` liefert die Kürzel nur bei gültigem Siegel
    (Name, Commit, Ordner gleich Siegel wie bei `OpenApp`, Grammatik erneut) und nie eine Teilmenge; `Runtime.Apps` füllt
    `AppList.Hotkeys` daraus, `Watch` meldet auch eine Änderung allein der Kürzel (`client.Hotkey` steht in der B3-Liste
    `clientErlaubt`: reiner Datentyp). Ein Siegel aus einem älteren Läufer kennt `tasten` nicht; es gibt kein Nachholen. **Kennung (#1537):** Die Anmeldung beim System läuft unter der
    Nummer der F-Taste (`hotkeyID`, 1 bis 12), nie unter der Listenposition; `PressHotkey(id)` sucht den angemeldeten Eintrag zu dieser Nummer. Ein `WM_HOTKEY` aus
    der Warteschlange trifft nach einer Neuanmeldung mit verschobener Liste so nie einen anderen Eintrag. Gewählt statt `HIWORD(lParam)`: keine Änderung an
    `cmd/bedienfeld`, rein im Modell testbar (`TestAlterTastendruckNachNeuanmeldungMitVerschobenerListeTrifftKeinenFremdenEintrag`, `TestKennungIstDieNummerDerFTaste`;
    Mutant: Kennung wieder `i+1`). Grenze: Ein Druck, der vor der Neuanmeldung ankam, löst die neue Belegung derselben Taste aus. **S2:**
    `Model.SetHotkeys` prüft Taste (`HotkeyNumber`) und beide Namen noch einmal und verwirft Einträge außerhalb; so entsteht nie ein
    anderer Befehl als `setup_start` (kein `exit`, `app:`, Pause, Anhalten). **Anmeldung:** nur `cmd/bedienfeld/hotkey_windows.go`
    (`registerHotKey`/`unregisterHotKey` je genau eine Aufrufstelle), am Fenster des UI-Threads, immer mit
    `hotkeyModifiers = MOD_ALT|MOD_CONTROL|MOD_NOREPEAT` (0x4003); kein Shift, kein Win, keine frei wählbaren Modifier.
    `Model.SyncHotkeys` meldet bei **jedem** Abgleich alle ab und neu an (Entzug und Änderung laufen denselben Weg,
    Invariante 20), `ReleaseHotkeys` beim Beenden. Schlägt eine Anmeldung fehl (zum Beispiel 1409), steht im Menü der
    deaktivierte Hinweis „Kürzel belegt: <Taste>“, nie still (`HotkeyRegistered`; Mutant `anmeldefehler-verschluckt`).
    **D1 (SEC):** Steht dieselbe Taste in mehr als einer App desselben Geräts (der Kern weist Doppel nur innerhalb eines
    Manifests ab), meldet `SyncHotkeys` sie für **keine** App an; beide sind gesperrt und das Menü zeigt „Kürzel gesperrt
    (doppelt): <Taste>“, nie still. Es gewinnt also nicht die zuerst angemeldete App. Wird eine der Apps entzogen, meldet sich
    die verbliebene beim nächsten Abgleich an (`TestDoppeltesKuerzelAnZweiAppsWirdWieFremdesBehandelt`,
    `TestDoppeltesKuerzelNachEntzugEinerAppWirdAngemeldet`; Mutant `doppelpruefung-entfernt`). **Ablauf eines Drucks (S3):** `WM_HOTKEY` ruft nur `Model.PressHotkey` und kehrt zurück; das Warten auf
    das Loslassen von Strg, Alt, Shift und Win (`GetAsyncKeyState`, in `hotkey_windows.go`) läuft über den 200-ms-Zeitgeber
    (`PollHotkey`), höchstens `HotkeyWait` = 2 s, **nie mit `Sleep`**. Ein zweiter Druck während des Wartens wird
    verworfen, es gibt keine Warteschlange; nach 2 s mit gedrückten Tasten wird abgewiesen und nie nachträglich gestartet. Fehlt die
    Tastenabfrage, gilt sie als gedrückt (fail-closed). **Abweisung** (leere `Commands` aus `Choose`): `MessageBeep` und fünf
    Sekunden (`RejectShow`) das orangefarbene Symbol mit Tooltip „Kürzel abgewiesen (K<n>): <Grund>“ (feste Codes K1
    Störung, K2 angehalten, K3 pausiert, K4 offline, K5 beschäftigt, K6 braucht Eingabe, K7 Setup nicht verfügbar, K8
    Umschalttasten noch gedrückt); **keine Sprechblase** (`TakeNotice` bleibt falsch), kein Fenster, kein Fokus, kein
    Menüeintrag; eine Störung bleibt violett. **Wächter:** `TestHotkeyWaechter*` (`hotkey_guard_test.go`): `RegisterHotKey` und
    `UnregisterHotKey` je genau einmal und nur in `hotkey_windows.go`, `MOD_NOREPEAT` (0x4000) gesetzt und sonst nur Strg+Alt,
    der `WM_HOTKEY`-Zweig ruft nur das Modell, kein `Sleep` in `hotkey_windows.go`, keine Fokus- oder Fenster-API dort;
    `TestFokusWaechter` behält alle übrigen Verbote (`SetFocus`, `SetActiveWindow`, `MessageBoxW`, `BS_DEFPUSHBUTTON`; `SetForegroundWindow` nur als die eine Ausnahme aus #1653, siehe Invariante 16,
    NIF_INFO nur in `notify`). Native Proben: `hotkey_windows_test.go` (anmelden, zweite Anmeldung 1409, abmelden, neu
    anmelden, an einem Fenster nur für Nachrichten; ohne Desktop mit Begründung übersprungen). **Grenzen:** „belegt“
    findet nur systemweit angemeldete Kürzel, nicht die, die ein Programm in seinem eigenen Fenster auswertet; der gesperrte
    Bildschirm löst nichts aus; RDP und Citrix im Vollbild fangen Strg+Alt-Kürzel ab; Terminalserver sind nicht unterstützt;
    `SendInput` löst Kürzel aus wie UI-Automation. Der echte Tastendruck und „kein Fokusraub“ sind nur auf dem Testgerät belegbar.
23. Das Manifest trotz kaputtem Pin (#1391, SEC E1/E2): `Engine.Sync` trennt zwei Ebenen. **Fehler auf Manifest-Ebene**
    verwerfen alles, der alte Stand und `LastSync` bleiben: Konfiguration/Manifest abrufen, Gerät, Signatur, Seq
    (Ausnahme: byte-gleiche Hülle, Invariante 3), Vertrag, `ObserveTime`, `Save("manifest")`, `ErrRevoked` von überall,
    abgebrochener Kontext und **offline auch beim Paketabruf** (`manifestLevel`; nur ein Netzfehler, nicht `IsOffline`: Ein 5xx beim Paketabruf trifft
    wie bisher nur diesen Pin, #1537). Warum offline dazugehört: Bei kurzem
    Netzausfall laufen die alten, versiegelten Umgebungen weiter; ein Entzug wartet nur bis zum nächsten Abgleich mit Netz,
    und der nächste Heartbeat mit höherer Seq löst ihn erneut aus, weil die gespeicherte Seq nicht fortschreitet.
    **Jeder andere Fehler im Pin-Schritt** (`pinEnvironment`: Paketabruf mit Antwort, `Prepare`, `VerifyEnvironment`,
    Origin- oder Werkzeug-Abweichung im Cache, Speichern der Umgebung, Laden aus dem Cache) trifft **nur diesen Pin**: Er
    bekommt keine Umgebung im neuen Stand, das Manifest wird gespeichert und angewendet (Swap, `pruneStored`,
    `ensureApps`, also jeder Entzug und jede neue App), `Sync` gibt nil zurück und `syncErr` sperrt die guten Pins nicht.
    Ein Pin ohne in diesem Sync versiegelte Umgebung startet nie (`refused/runtime`, `Startbar=false`); eine abweichende
    Cache-Umgebung wird nie wiederverwendet, die Umgebung einer älteren Version springt nie für die neue Pin-Identität
    ein (der Schlüssel enthält den Commit). Es gibt keine gespeicherte Fehlerklasse und keinen neuen Auslöser: Versucht wird
    es wieder an den Sync-Punkten (Start, Presync eine Minute vor jedem Slot, Ad-hoc, Heartbeat mit höherer Seq); bei
    unverändertem Manifest bereitet `Sync` nur die Pins ohne Umgebung neu vor. **Log:** der vorhandene Code 2
    (`LogSyncFailed`) mit Klasse 1 hash, 2 runtime, 3 manifest, 4 sonst/IO, je Fehler auf Manifest-Ebene und je nicht
    bereitem Pin, ohne Namen und ohne Text, ohne Dedup (die Rotation 5 × 1 MiB begrenzt). Nach Widerruf und beim Abbruch
    des Prozesses wird nichts geschrieben (der Widerruf löscht den Zustand). Nicht im Umfang: Bereitschaft je Pin im
    Heartbeat (Kern-Vertrag), laufende Prozesse beim Entzug (unverändert). Die frühere Dauerfalle „Zielordner existiert“ nach
    gescheitertem `Save(env)` ist mit Invariante 25 (#1425) behoben.
    Tests: `TestPresyncUnveraendertesManifestLehntDenLaufNichtAb`, `TestKaputterPinTrifftNurDiesenPin` (Tabelle je
    Fehlerklasse), `TestKaputterPinImGespeichertenStandBleibtOhneUmgebung`,
    `TestByteGleichesManifestMitJetztGutemPaketMachtDenPinBereit`, `TestByteGleichesManifestNachNeustartIstKeinFehler`,
    `TestGleicheSeqAndereHuelleBleibtErrManifest` (E2), `TestFehlerAufManifestEbeneVerwirftAlles`,
    `TestOfflinePaketabrufVerzoegertNurDenEntzug` (E1), `TestWiderrufUndAbbruchSchreibenKeinenSyncFehlerCode`,
    `TestSyncFehlerAufManifestEbeneSchreibtCodeMitKlasse`. Mutanten `sync-*` in `probe/mutations.py`.
24. Sperr-Reihenfolge (#1421): **`e.mu` vor `State.mu`, unter `State.mu` nie `e.mu`.** `sync.Mutex` ist nicht reentrant;
    zwei Wege in entgegengesetzter Reihenfolge hängen den Läufer dauerhaft (AB/BA-Deadlock). Erlaubt ist nur
    `e.mu` → `State.mu`: `setHaltLocked` (`State.Save("halt")`), `loadHaltLocked` (`State.Load`) und `reserveScheduled`
    (`State.ReserveRun`) laufen unter `e.mu`, ihre Atomarität gegen Halt und Reservierung ist gewollt und bleibt. Alle
    Callbacks von `State.Use` (`pruneStored`, `pruneEnvironments`, `holdEnv`, `dropTestSeal`, `AppStore.Prepare`, der `Prepare`-Schritt in `pinEnvironment`) und alle
    anderen Stellen unter `s.mu` (`Revoke`, Journal, `Load`/`Save`, Cipher) nehmen `e.mu` nicht, auch nicht über
    `e.view()`. Deshalb liest der Takt das Manifest nicht aus `e.bundle` (`e.view()`), sondern unter der schon gehaltenen
    Zustandssperre den gespeicherten Stand (`State.loadLocked("manifest")`, Gegenstück zu `saveLocked`; `Load` darf dort
    nicht gerufen werden). Das ist gleichwertig: `Sync` speichert das Bundle vor dem Setzen von `e.bundle`, die Platte ist
    gleich neu oder neuer. `notePruneResult`/`noteFault` (nehmen `e.mu`) laufen **nach** `State.Use`, nie darin; `useMu` (`useEnv`) ist eine Blattsperre, unter der nichts anderes genommen wird. Wer in einen
    `State.Use`-Callback Engine-Zustand holen will, liest ihn vorher oder holt ihn über die Platte. Der Hook `pruneHook`
    (nur Tests) macht das Fenster deterministisch. Tests: `TestTaktUnterZustandssperreNimmtNieDieEngineSperre`
    (Hook, deterministisch), `TestTaktGegenPauseFortsetzenBleibtLebendig` (Belastung, Frist 10 s; Zusatz, das Fenster ist winzig, den Deadlock belegt der Hook-Test),
    `TestTaktNimmtDasGespeicherteManifestVonDerPlatte` (Tabelle: Platte neuer, Platte entzieht).
25. Unfertige Umgebung ohne Siegel wird ersetzt (#1425): `pinEnvironment` benennt über `Prepare` die Umgebung nach `envs/<key>`
    um, schreibt das Paket und speichert erst dann das Siegel `env-<key>`. Bricht der Läufer dazwischen ab (Abmelden,
    Herunterfahren, volle Platte), steht ein Verzeichnis ohne Siegel. Das ist **kein Manipulationsfall, sondern ein
    unfertiger eigener Stand**: Unter der Zustandssperre (`loadLocked("env-"+key)`, im `State.Use`-Callback, Invariante 24)
    wird festgestellt, dass kein Siegel gespeichert ist (nur `os.IsNotExist`; ein unlesbares Siegel zählt nicht als fehlend);
    dann ersetzt `prepare(…, ersetzeUnfertiges=true)` das Verzeichnis, aber **erst nach der vollständigen Prüfung des frisch
    geholten Pakets** (Git, Python-Allowlist, Wheels, Entpacken in die Stage). Dem alten Inhalt wird nie vertraut, er wird
    nur ersetzt: `removeTree` (Lstat, kein `os.RemoveAll`, folgt keinem Symlink und keiner Junction, entfernt einen Verweis nur
    als Verweis), Pfad aus dem Schlüssel (`<commit>-<sha256 des Pfads>`, Commit vorher mit `validID` geprüft), nur unter
    `envs/`. **Ist ein Siegel gespeichert, bleibt alles beim Alten:** ein abweichendes Verzeichnis ist Manipulation
    (`ErrHash`, Logklasse 1), keine stille Reparatur; auch der öffentliche `Prepare` ersetzt nie ein vorhandenes
    Verzeichnis. Kein neues Format, kein neuer Fehlercode. Tests: `TestAbbruchVorSiegelDerNaechsteAbgleichMachtDenPinBereit`,
    `TestAbbruchVorSiegelKaputtesPaketMachtKeineUmgebung`, `TestAbbruchVorSiegelEntferntVerweisNichtDessenZiel`,
    `TestManipulationMitSiegelBleibtErrHashUndWirdNichtRepariert`; Mutanten `env-*` in `probe/mutations.py`.
26. Fristen im Geräteclient (#1426, `internal/client/http.go`, `API.fristen`, `grenzen`): Der `http.Client` hat **weder
    `Timeout` noch `ResponseHeaderTimeout`**; `exchange` setzt Fristen je Aufruf. Für `streamOpener.Open` gilt der Laufkontext einschließlich Tokenfrist.
    (a) **Paketabruf** (`packages/…`): keine Gesamtfrist, sondern eine **Stillstandsfrist** von 30 s ohne ein einziges
    empfangenes Byte, vor dem Antwortkopf wie im Körper (`regungsLeser` setzt die Uhr bei jedem Byte zurück). Ein großes
    Paket (Grenze unverändert 128 MiB) an einer langsamen, aber stetigen Leitung kommt an. Stillstand und Lesefehler im Körper
    sind ein `netzFehler` (`IsOffline`, nie `ErrProtocol`, Text ohne URL); Größe, Inhaltstyp und Format bleiben `ErrProtocol`,
    Hash und Paketform prüft weiter `Prepare`. Ein abgebrochener Kontext (Halt, Stop, Beenden) beendet den Abruf sofort und
    liefert `ctx.Err()`. (b) **App-Gateway** (`AppRPC`, App-Token): Kopf-Frist 60 s, **keine Gesamtfrist im Client**; die
    dokumentierte Zeitgrenze „60 s je Befehl“ setzt der Kontext der Brücke durch (`fenster.Bruecke.Frist`, README). Die
    Kopf-Frist darf sie nie unterschreiten. (c) **Werkzeugaufrufe des Laufs** (`API.MCP`, Lauf-Token): wie (b) keine
    Client-Gesamtfrist und keine kurze Kopf-Frist; die Zeitgrenze trägt der Kontext des Laufs (`runCtx` in `Execute` ist
    `WithTimeout(min(wall, env.Timeout))`, `timeout_s` höchstens 86400 s). Die Kopf-Frist ist `fristen.laufGrenze` (86400 s) und
    unterschreitet die Laufgrenze nie; trägt ein Kontext keine Deadline, gilt `laufGrenze` als Obergrenze der Gesamtzeit,
    damit nichts unbegrenzt hängt. (d) **Alle übrigen Aufrufe** (Heartbeat, Claim, Report, Start, Manifest, Config,
    Pair u. a.) behalten 30 s bis zum Kopf und 40 s insgesamt; ein Lesefehler im Körper bleibt dort
    `ErrProtocol`. Die Fristen sind in Tests auf Millisekunden verkürzbar (`API.fristen`), echte 40 s laufen nie.
    Tests: `TestStandardfristen`, `TestPaketAbrufStetigUeberDieGesamtfristHinausGelingt`,
    `TestPaketAbrufStillstandImKoerperIstNetzfehlerNieProtokollfehler`, `TestPaketAbrufStillstandVorDemKopfIstOffline`,
    `TestPaketAbrufVerbindungsabbruchImKoerperIstOffline`, `TestPaketAbrufProtokollfehlerBleibenProtokollfehler`,
    `TestPaketAbrufKontextAbbruchBeendetSofort`, `TestAppWerkzeugaufrufUeberDieKurzenFristenHinausGelingt`,
    `TestAppWerkzeugaufrufEndetSpaetestensMitDemKontext`, `TestLaufWerkzeugaufrufUeberDieKurzenFristenHinausGelingt`,
    `TestLaufWerkzeugaufrufEndetMitDemKontextDesLaufs`, `TestLaufWerkzeugaufrufOhneDeadlineHatEineObergrenze`,
    `TestKurzeAufrufeBehaltenKopfUndGesamtfrist`; Mutanten `paket-*`, `werkzeug-*`, `lauf-*`, `kurz-*`.
27. Nach gesetztem Laufmarker gibt es keinen Rückweg ohne Abschluss (#1434): Sobald `Mark` oder `ReserveRun` den Marker gesetzt hat,
    endet jeder Fehlerpfad im Ad-hoc- und im Zeitplan-Weg über `Engine.abschluss` (`report(finish(r, "internal", ""))`), damit der
    Marker ins Journal wandert. Betroffen waren das Speichern der Testfreigabe `test-<job>` im Ad-hoc-Weg (`adhoc`), `ObserveTime` im
    Offline-Zweig und das erneute `Mark` im Wiederholungszweig nach `409 manifest` (`scheduled`); alle drei ließen den Marker bis zum
    Neustart stehen, und jeder Folgeauftrag endete mit `ErrBusy`. `ErrRevoked` und ein Fehler des Journals selbst gehen als Rückgabe
    des Abschlusses an den Aufrufer (kann das Journal nicht schreiben, bleibt der Marker; das ist nicht behebbar). Wer nach `Mark`
    oder `ReserveRun` eine neue Rückgabe einbaut, schließt mit `report` ab. `Execute`/`executeContainer` liefern dagegen immer ein
    `Result` und gehören nicht zu diesem Weg. Tests: `TestAdHocSpeichernDerFreigabeScheitertSchliesstDenLaufUndGibtDenMarkerFrei`,
    `TestZeitplanObserveTimeScheitertSchliesstDenLaufUndGibtDenMarkerFrei`,
    `TestZeitplanMarkImWiederholungszweigScheitertSchliesstDenLaufUndGibtDenMarkerFrei`; Mutanten `marker-*`.

28. Abräumen von Umgebungen und Testsiegeln (#1537, Windows): `pruneEnvironments` (`envprune.go`) läuft am Ende jedes erfolgreichen
    `Engine.Sync` (nach Speichern des Manifests und `pruneStored`), unter `State.Use`, gegen das **geprüfte Manifest dieses
    Syncs**, nicht gegen die Platte. Es löscht `envs\<key>`, `packages\<key>` und das Siegel `env-<key>` jedes Schlüssels
    (`envKey`: `<Commit>-<SHA-256 des Pfads>`), der zu keinem Nicht-Container-Pin des Manifests gehört; ohne das wüchse die Platte
    mit jeder Pin-Version, denn nur `State.Revoke` räumte ab. Ein Pin im Manifest zählt auch ohne Umgebung (Pin-Fehler,
    Invariante 23) als zugewiesen. **Muster wie Invariante 20:** nur lokal aufgezählte Einträge mit gültigem Schlüssel
    (`validEnvKey`: Commit 40 oder 64, Pfad-Hash 64 kleine Hex-Zeichen; `.prepare-*` und Fremdes bleiben), `removeTree` ohne
    `os.RemoveAll`, ein Verweis verliert nur sich selbst, ist `envs\` oder `packages\` selbst ein Verweis, geschieht darin nichts;
    ein Fehler (Sperre) lässt den Rest liegen und lässt `Sync` nicht scheitern, im Log steht beim ersten Fehlschlag in Folge nur
    der feste Code `10 2` (eigenes Flag `envPruneFault`, damit der Erfolg des App-Aufräumens es nicht zurücksetzt). **Reihenfolge
    Siegel, Paket, Umgebung:** Jeder Zwischenstand heilt sich selbst, denn ohne Siegel baut der nächste Pin-Schritt neu und ersetzt
    das Verzeichnis (Invariante 25); ein Siegel ohne Verzeichnis, das den Pin dauerhaft sperrte, entsteht nie.
    **Kein Heartbeat-Takt, anders als Invariante 20:** `pinEnvironment` legt Ablage und Siegel des neuen Schlüssels in getrennten
    Schritten vor dem Speichern des Manifests an; ein Takt gegen das noch gespeicherte, ältere Manifest löschte den frisch
    vorbereiteten Schlüssel. `Sync` läuft nur in der Run-Schleife (seriell mit `pinEnvironment`), deshalb ist das Abräumen am
    Ende von `Sync` sicher; eine gesperrte Umgebung bleibt bis zum nächsten Sync (Manifestwechsel, Presync, Start) liegen.
    **Der laufende Job bleibt:** `executeReserved` trägt den Umgebungsschlüssel (`env.Dir`) über `holdEnv` unter der Zustandssperre
    ein, bevor es Paket und Umgebung prüft, und beim Ende wieder aus; `pruneEnvironments` liest ihn (`heldEnv`, Blattsperre
    `useMu`) und nimmt ihn aus. Die Eintragung liegt damit ganz vor oder ganz nach dem Abräumen. Rest-Fenster: Ein Job, dessen
    Umgebung aus einem älteren Bundle stammt und im neuen Manifest fehlt, kann vor `holdEnv` abgeräumt werden und endet dann mit
    `refused/hash`, nie als halber Lauf. **Testsiegel:** `deliverOne` löscht `test-<job_id>` (`dropTestSeal`), sobald `ReportTest`
    bestätigt **und** das Journal gespeichert hat; scheitert dessen Speichern, bleibt das Siegel, denn der Replay braucht es
    (Invariante 13). Ein Löschfehler ist still, das Siegel bleibt bis zum Widerruf. **Nicht im Umfang:** Siegel von Ergebnissen, die
    das Journal verwirft (gezählte Verdrängung, zehnmal HTTP 400), das Widerrufsverhalten und `apps\`. Tests: `TestSyncRaeumtUmgebungenAusserhalbDesManifestsAb`
    (Mutant: Manifest-Filter weg), `TestSyncAbraeumenLoeschtNurGueltigeSchluessel`, `TestKeinAbraeumenBeiGescheitertemSync`,
    `TestSyncLaesstUmgebungDesLaufendenJobsStehen` (Mutant: `holdEnv` ohne Wirkung), `TestGesperrteUmgebungBleibtUndWirdBeimNaechstenSyncGeloescht`,
    `TestVerweisUnterEnvsWirdNichtVerfolgt`, `TestVerweisAlsEnvsOderPackagesWurzelBleibtUnberuehrt`,
    `TestUmgebungAufraeumenLaeuftUnterZustandssperreOhneRemoveAll`, `TestAbraeumenZaehltAuchPinsOhneUmgebungAlsZugewiesen`,
    `TestTestSiegelWirdNachBestaetigtemReportTestGeloescht`, `TestTestSiegelBleibtSolangeDasErgebnisNichtBestaetigtIst`,
    `TestTestSiegelBleibtWennDasJournalNachDerBestaetigungNichtSpeichert`.
29. Instanzsperre (#1537, Windows): `platform.Lock` sichert den Wurzelordner ab (`SecureRoot`, wiederholbar) und sperrt darin die Datei
    `instance.lock` exklusiv mit `LockFileEx` (`LOCKFILE_FAIL_IMMEDIATELY`). Die frühere Sperre war ein benanntes Mutex
    `Global\JanuaPort-Desktop-<SID>`; diesen Namen konnte ein anderes lokales Konto vorab belegen und den Läufer aussperren, in den
    privaten Ordner (ein Zugriffseintrag, nur der Benutzer; die Datei erbt ihn) kommt es nicht. Die zweite Instanz desselben Benutzers
    scheitert wie bisher mit einem festen Operationsfehler (`LockFileEx`), `main.go` prüft nur auf einen Fehler und bleibt unverändert.
    Die Datei wird mit `FILE_SHARE_DELETE` geöffnet, damit `State.Revoke` die Wurzel samt Sperrdatei auch löscht, während der Prozess sie
    hält (POSIX-Löschung, auf dem Entwicklungsrechner belegt, `TestInstanzsperreBehindertDenWiderrufNicht`); eine Reparse-Marke oder ein
    Verzeichnis anstelle der Datei wird abgewiesen. Die Sperre hängt am Handle und endet mit dem Prozess; das Freigeben ist idempotent. Die Sperrdatei bleibt nach dem Ende im Wurzelordner liegen und ist kein Zustand: `TestPairLeererPubkeySpeichertNichts` und `TestPairRFC8032PubkeySpeichertNichts` nehmen sie aus der Prüfung „nichts gespeichert“ aus.
    Grenze: Nach einem Widerruf kann eine neu gestartete Instanz eine neue Sperrdatei anlegen, solange der alte Prozess noch ausläuft; der
    Zustand ist dann schon gelöscht. Tests (`lock_windows_test.go`): `TestInstanzsperreZweiteInstanzScheitertBisZurFreigabe`,
    `TestInstanzsperreFreigabeIstIdempotent`, `TestInstanzsperreIstUnabhaengigVomGlobalenMutexNamen`,
    `TestInstanzsperreDateiImPrivatenWurzelordner`, `TestInstanzsperreBehindertDenWiderrufNicht`, `TestInstanzsperreVerweigertJunctionAlsWurzel`.

30. DPI-Awareness des Bedienfelds (#1628, nur Windows): `jnpt-bedienfeld.exe` hat kein Manifest (seit #1654 trägt sie ein `.syso`, aber nur mit dem Symbol, Invariante 30a); ohne Erklärung
    zog Windows bei Skalierung über 100 % jedes Fenster, auch die WebView der App-Fenster, als Bitmap hoch (unscharf). `main` ruft
    deshalb als erste Zeile `dpi.DeclareAwareness()`, also vor dem ersten Fenster (später ändert Windows die Awareness nicht mehr). Kette
    in fester Reihenfolge, bis ein Weg gelingt: `SetProcessDpiAwarenessContext(-4)` (PER_MONITOR_AWARE_V2, user32), `SetProcessDpiAwareness(2)`
    (shcore, Urteil ist das HRESULT S_OK), `SetProcessDPIAware`. Eine fehlende Funktion oder ein Fehlschlag (auch E_ACCESSDENIED bei schon
    gesetzter Awareness) führt still zum nächsten Weg; ein Fehler bricht nie den Start ab, dann bleibt das Bedienfeld unscharf wie vorher.
    Die Procs laden fehlertolerant in `internal/dpi` und setzen **nicht** `nativeLoadError` (sonst stünde das Symbol bei Windows 10 vor
    1607 ohne Grund auf Störung). Die Awareness gilt für den ganzen Prozess; `desktop-runner.exe` ist ein anderes Programm und bleibt
    unberührt. **Stolperfalle feste Pixel:** Mit Awareness skaliert Windows keine Maße mehr nach; jedes feste Pixelmaß im Code gilt bei
    96 DPI und muss über `dpi.Scale(px, dpi)` laufen, sonst ist es bei 150 % winzig. Das gilt für die Rückfrage und den Linkdialog
    (`dialogLayout` in `cmd/bedienfeld/dpi_windows.go`: Maße als `dpi.Box` bei 96, Schrift je DPI aus `dpi.Font`, ein Monitorwechsel
    `WM_DPICHANGED` ordnet Fenster und Kinder neu), für die Leisten des App-Fensters (`Surface.bounds`, `layoutLogin`, Testleiste) und für
    die Startgröße des App-Fensters (1000×700 bei 96). `dpi.Font` skaliert `DEFAULT_GUI_FONT` (Höhe·dpi/96) und legt je DPI nur eine Schrift
    an; sie lebt bis zum Prozessende. Die WebView läuft in rohen Pixeln und folgt dem Monitor nicht selbst (`internal/edge`,
    `ShouldDetectMonitorScaleChanges(false)`): `Surface.syncRasterization` setzt `RasterizationScale = dpi/96` bei jedem Layout und bei
    `WM_DPICHANGED` (`Surface.dpiChanged`). **Stolperfalle:** `PutRasterizationScale` muss den double als Wert übergeben
    (`math.Float64bits`), nie als Zeiger; 0.5.8 tat das und der Inhalt blieb bei 150/200 % winzig (`TestWindowsWebViewRasterungFolgtDPI`
    nativ, `TestEdgeOhneDieZweiUpstreamFehler` statisch). Neue Fenster, Steuerelemente oder feste Maße bekommen immer die DPI des eigenen Fensters
    (`dpi.ForWindow`, Rückfall System, dann 96), nie ein Literal. Mit `dpi` 0 rechnen alle Maße wie bei 96, die bestehenden Layouttests
    bleiben damit gültig. Nicht am Bildschirm geprüft bei 125/150/200 % und beim Monitorwechsel: Das ist eine Sichtprüfung auf einem
    Gerät mit Skalierung (Dialog, Anmeldeleiste, WebView scharf und richtig groß). Tests: `internal/dpi/dpi_test.go`
    (`TestDeclareRueckfallkette`, `TestDeclareArgumente`, `TestScale`, `TestRescale`, `TestBoxScaled`, `TestNormalize`),
    `dpi_windows_test.go` (`TestWindowsDeclareAwareness`, `TestWindowsFontSkaliertUndGecacht`), `internal/fenster` `TestLayoutBar`,
    `internal/fensterio` `TestSurfaceBoundsSkaliertMitDPI`.

    **30a. Symbol der Exe (#1654, nur Windows):** `desktop-runner.exe` und `jnpt-bedienfeld.exe` tragen das JanuaPort-Zeichen als Windows-Ressource
    (Symbolgruppe `APP`, 16, 24, 32, 48, 64, 128, 256 px) für Explorer, Taskleiste und den Startmenü-Eintrag. Sie kommt als eingecheckte
    `rsrc_windows_amd64.syso` im Läuferordner und in `cmd/bedienfeld` (zwei Dateien, gleiche Bytes, denn eine `.syso` gilt je Paketordner). Erzeugt von `tools/icon`
    (eigenes Modul, `tc-hib/winres v0.3.1` gepinnt, CGO-frei, kein Werkzeug im Release; Herkunft, Befehl und Quell-SHA-256 in [tools/icon/CLAUDE.md](tools/icon/CLAUDE.md)); nichts
    wird neu gezeichnet, nur zugeschnitten und verkleinert. **Nur im Windows/amd64-Bau:** Der Dateiname `*_windows_amd64.syso` ist die Bedingung (Go-Befehl, `go/build`); Linux-Server-Bau,
    macOS und Windows/arm64 sehen die Datei nicht, ein Linux-Bau ist bytegleich mit und ohne `.syso` (gleiche SHA-256, belegt), `TestIconRessourceNurImWindowsBau`. **Der Release-Bau bleibt
    unverändert:** `go build` je Paket nimmt die `.syso` selbst auf; Signatur (Azure, nach dem Bau) und Provenance binden die endgültigen Bytes wie bisher. Keine zweite Ressource
    (weder Manifest noch Versionsinfo; die Version kommt aus `-X`). **Entscheidung (PO-Auftrag): Das Infobereich-Symbol behält seine Zustandsfarben**, denn grün, gelb, rot, violett und orange tragen
    Bedeutung (Invariante 16). Tests im Hauptmodul: `icon_syso_test.go` (`TestIconRessourceHatAlleGroessen` liest den Ressourcenbaum der `.syso`, `TestIconRessourcenSindBytegleich`,
    `TestIconRessourceEnthaeltNurSymbole`), im Erzeuger `tools/icon` (`go test`, Determinismus, Zuschnitt, Quellprüfung; mit `JNPT_ICON_QUELLE`/`JNPT_ICON_SYSO` auch der Vergleich der
    eingecheckten Datei). **Neu erzeugen** nur bei bewusst geändertem Zeichen (MARKETING), dann beide Dateien. Nur nativ prüfbar: wie das Symbol im Explorer, in der Taskleiste und im
    Startmenü aussieht (dunkles Zeichen auf transparentem Grund auf dunkler Taskleiste).

31. Folgelauf am Gerät freigeben (#1649 A, nur Windows, Läuferteil): Ein Mensch klickt in einer PC-App; das gibt genau EINEN nächsten
    Lauf eines Pins frei, den der Läufer ohne Leerlaufbedingung abholt, längstens zehn Minuten. **Kette:** Brücke `folgelauf {pin}` →
    `{bis}` (die App der Brücke setzt `fensterio.lokal` dazu, nie die Seite) → Pipe `folgelauf{app,pin}` → `Engine.armFolgelauf` → RAM-Freigabe
    `e.folge` unter `e.mu` → Claim-Körper `{"folgelauf":{"app","pin","seit"}}` → Auftrag über `adhocWith`.
    **Geste (nur im Host, `fenster.Geste.Scharf`, nie im Läufer ersetzbar):** Fenster der App im Vordergrund (`GetForegroundWindow`), die
    letzte echte Eingabe liegt nach der letzten Aktivierung des Fensters (`WM_ACTIVATE`, `Host.MarkAktiviert`) und ist höchstens 3 s
    alt (`GetLastInputInfo`, `platform.InputAge`). Fehlt eine Naht oder ein Wert, ist sie nie scharf (deny by default). Das schützt vor der
    Seite, die den Befehl selbst sendet; die Eingabe eines eigenen Skripts (RPA) schließt der Läufer mit A2 aus, siehe unten.
    **Scharfschalten (Läufer, jede Bedingung selbst):** Fähigkeit des Kerns (`config.folgelauf`, nur auf Anfrage mit Header `X-Jnpt-Desktop-Folgelauf: 1`, den `request()` bei Vertrag 5 auf jeden Geräte-Request setzt; ohne Gate brach Kern 0.113.0 alle 0.5.x, deren strikter Decoder das Feld verwarf), Vertrag 5, kein Halt/keine Pause/kein
    `panelPending`, **kein eigener Auftrag claimed oder running und 3 s nach dessen Ende nicht** (`releaseAdmission`/`releaseRun` halten
    `eigenEnde`; sonst gäbe die RPA-Eingabe des eigenen Laufs sich selbst frei), aktive und **ungesperrte** Sitzung mit dem erwarteten Konto
    (`folgelaufSitzungOK` = `localStartRefusal` plus `!Locked`), Eingabe höchstens 3 s alt (Läufer liest sie selbst), App im verifizierten
    Manifest und der Pin im Feld **`folgelauf` des App-Manifests** (`jnpt.app.json`, Teilmenge von `skripte`, wie `tasten`; fehlt es, ist
    kein Pin erlaubt; Lesen streng in `appfolgelauf.go`, versiegelt im Zustand, `AppStore.FolgelaufPins`). Jede Ablehnung ist `fehler{abgewiesen}`
    und lässt eine bestehende Freigabe unberührt; eine neue ersetzt die alte. **Lebensdauer:** nur im Arbeitsspeicher (kein Journal, keine
    Datei, kein Neustart), `Bis` = Scharfschalten + 10 min nach Läuferuhr (`Engine.uhr` nur für Tests). Gelöscht wird sie bei Ablauf,
    `folgelauf_weg`, Halt, Pause (`setHaltLocked`), Entkoppeln/Widerruf (`Revoke`), App-Entzug oder anderem Manifest (`Sync` →
    `withdrawnFolge`), Sitzungssperre, Benutzer-/Kontowechsel oder unlesbarer Sitzung (`folgelaufGueltig`, lazy bei Zustand, Claim-Runde und
    Schleife) und bei der einmaligen Abholung (`consumeFolge`). **Claim:** nur wenn das Gerät allein wegen des Leerlaufs nicht bereit wäre
    (`readyWith(…, ohneLeerlauf)`, sonst Halt/Pause/belegt/Umgebung unverändert) geht `claimWith` mit Körper (`seit` = Scharfschaltzeit,
    RFC 3339 UTC; der Kern prüft ihn gegen seine eigene Uhr); ohne Freigabe oder bei Gerät bereit ist der Claim bytegleich zu früher (kein
    Körper). 400 `folgelauf_ungueltig` heißt: kein Neuversuch, Freigabe verfällt, Logcode `11 1`. Der geholte Auftrag läuft über
    `adhocWith` mit dem unexportierten Kontextmerkmal `folgelaufRunKey` (nur dort gesetzt, nie im Draht/Journal; der Spawn prüft wie beim
    Bedienfeld-Merkmal, dass kein Halt dazwischenkam) durch `localStartRefusal` (Sperre der Sitzung ist `account`); **nur der freigegebene
    Pin startet**, jeder andere Pin endet `refused/folgelauf` ohne Start (H4/A5; der Kern muss `folgelauf` als neues Detail kennen). Die
    Laufart `geraet_freigegeben` setzt der Kern; der Läufer meldet und prüft keine. **Wächter:** `TestWaechterNurAdhocWithSetztFolgelaufMerkmal`,
    `TestWaechterFreigabeNieSerialisierbar`; neue Aufrufer von `readyWith(…, true)`, `claimWith` mit Körper oder neue Setzer des Merkmals
    sind ein Gate-Befund. **Restgrenzen:** Sperren und Entsperren zwischen zwei Blicken sieht der Läufer nicht (der Kern prüft zusätzlich
    `seit`); `WTSSessionInfoEx` (Sperrflag) ist nur kompiliert, nicht nativ geprüft, und liefert bei Windows 7/2008 R2 vertauschte Werte;
    ein Programm desselben Benutzers kann Eingaben einspeisen, die `GetLastInputInfo` mitzählt (Vertrauensdomäne, Invariante zu SEC D4 A1).
    Tests: `internal/client/folgelauf_test.go`, `internal/fenster/folgelauf_test.go`, `internal/fensterio/folgelauf_test.go`,
    `internal/pipe/folgelauf_test.go`, `internal/panel/folgelauf_test.go`, `internal/platform/*_test.go` (Eingabealter, Sitzungsflags).

32. Sofortstart am Gerät (#1726, nur Windows, Läuferteil; Gegenstück im Kern: `ClaimSofort`): Ein Sofort-Auftrag ist ein gewöhnlicher
    Auftrag mit einem Merkmal des Kerns (`Job.Sofort`, nie am Draht); neu ist nur, dass ein Arbeitsplatz ihn abholt, obwohl jemand am
    Rechner arbeitet. Welche Wirkung gilt, sagt der Schalter des Geräts in der Config. **Draht (mit dem Kern vereinbart, nicht ändern):**
    (1) Header `X-Jnpt-Desktop-Sofortstart: 1` auf jedem Geräte-Request bei Vertrag 5, wie der Folgelauf-Header (`request()`, nie am
    Server-Läufer); (2) `GET /config` trägt mit ihm optional `sofortstart` = `aus` | `bestaetigen` | `fern` (strikt: `sofortstartValid`, jeder
    andere Wert, auch leer und `null`, ist ein Config-Fehler; fehlt das Feld, gilt `aus`; am Server-Läufer ist es ein Protokollfehler);
    (3) Claim-Körper `{"sofort":"fern"}` oder `{"sofort":"bestaetigen"}` (S1: der Läufer nennt den Modus, den er anwenden wird, aus der
    zuletzt geladenen Config, `API.ClaimSofort`); (4) 400 `sofort_ungueltig`; (5) Ergebnis `refused` mit Detail `nicht_bestaetigt`
    (`ErrNichtBestaetigt`, S6: ein Detail für alle Ursachen); (6) kein Feld des Auftrags oder Ergebnisses ändert sich. Laufart und Mail setzt der Kern.
    **Wann der Läufer abholt (`sofortModus`, nur aus `claimSofortRound`, die `claimRound` aufruft, wenn das Gerät nicht bereit ist und
    keine Freigabe des Folgelaufs gilt):** nur wenn dem Gerät **allein der Leerlauf** fehlt (`readyWith(…, true)` wahr und `readyWith(…, false)`
    falsch auf demselben Blick), der Schalter `bestaetigen` oder `fern` ist, kein Halt, keine Pause, kein `panelPending`, kein eigener
    Auftrag (`busy`), die Sitzung aktiv und **ungesperrt** mit dem erwarteten Konto (`folgelaufSitzungOK`), keine Freigabe des Folgelaufs
    scharf (sie hat Vorrang; nie beide Körper, `claimWith` lehnt es ab) und die Sperre nach einem 400 abgelaufen. In beiden Modi
    muss zusätzlich ein Bedienfeld angeschlossen sein (`Questions.Attached`): bei `bestaetigen` könnte sonst niemand bestätigen, bei `fern`
    sähe der Mensch weder Blase noch „Fernstart an“ noch den Halt-Knopf (SEC R4 B1, S3); der Auftrag bleibt in der Schlange (Entscheidung
    des Läufers, nicht am Draht). Ist das Gerät bereit, bleibt der Claim bytegleich zu früher (kein Körper).
    **400 `sofort_ungueltig`:** kein Neuversuch in dieser Runde; `sofortBis` sperrt Sofort-Claims 60 s (`sofortSperre`), die Schleife lädt die
    Config neu (`Sync`), Logcode `12 1`. Andere Fehler sperren nichts. **Start:** Der Auftrag läuft über `adhocWith(ctx, j, f, s)` mit dem
    unexportierten Kontextmerkmal `sofortRunKey` (Wert `sofortPermit{modus, haltVersion}`, nur dort gesetzt, nie im Draht, Journal oder
    Zustand; die Halt-Version stammt von vor dem Claim). `sofortFreigeben` prüft zuerst die Startregel (aktive, ungesperrte Sitzung, Konto,
    sonst `refused/account`, vor jeder Rückfrage und jedem Hinweis), `executeReserved` prüft sie beim Spawn erneut
    (`localStartRefusal`, Sperre der Sitzung ist `account`) und `sofortPermitValidLocked` im Spawn-Abschnitt, dass kein Halt dazwischenkam
    (sonst `cancelled`). **`bestaetigen`:** Rückfrage über den vorhandenen L3/L4-Fragenweg (`Questions.Ask`): Titel = Pinname aus dem
    geprüften Manifest (`questionTitle`, höchstens 40 Zeichen, nie Eingabe), Text fest `<Titel> soll jetzt auf diesem PC laufen.`,
    Optionen `Starten`/`Ablehnen`, Frist = min(Rest der Startfrist des Auftrags, 600 s) abgerundet, mindestens 5 s, sonst sofort
    `nicht_bestaetigt` (`sofortFrist`). Nur Wahl 0 startet. Wahl 1, Frist, keine Antwort (`wahl` leer), Halt, Pause (`stopForHaltLocked`
    ruft `sofortCancel`), Trennung des Bedienfelds, Entkoppeln und ein Halt zwischen Abholung und Antwort enden alle `refused/nicht_bestaetigt`
    ohne Start und ohne `runs/start`; die bestehende Sprechblase bei neuer Rückfrage (Invariante 19) greift von selbst. **`fern`:** Start ohne
    Rückfrage und ohne Geste; je Start genau ein Hinweis (`Questions.Notify` mit `hinweis{code:fernstart}`, kein Pin, kein Titel; kommt er
    nicht durch, weil das Bedienfeld zwischen Abholung und Start getrennt wurde oder der Puffer voll ist, endet der Auftrag
    `refused/nicht_bestaetigt` ohne Start, SEC R4 B1) und das Bedienfeld zeigt dauerhaft die graue Zeile „Fernstart an“, solange die geladene Config `fern` sagt (Zustandsfeld
    `fernstart`, nur `true`, Golden `internal/pipe/testdata/messages.json`); die Blase „JanuaPort startet einen Fernlauf“ ist fest im Code
    (`panel.FernstartNoticeText`), Invariante 19. Halt und Anhalten bleiben erreichbar. **Wächter:** `TestWaechterNurAdhocWithSetztSofortMerkmal`
    (ein Setzer, kein persistierter Typ trägt es), `TestWaechterSofortNurAnZweiStellenAmDraht` (json-Tags mit „sofort“: nur Claim-Body und
    Config-Feld), `TestWaechterSofortAufrufer` (Aufrufer von `ClaimSofort`, `claimWith`, `Notify`, `isSofortRun`, `readyWith(…, true)`); neue
    Aufrufer oder Setzer sind ein Gate-Befund. Mutanten: `probe/sofort_mutations.py`. **Restgrenzen:** Eingespritzte Eingabe desselben
    Benutzers kann „Starten“ drücken (Vertrauensdomäne, Invariante zu SEC D4 A1); ein kompromittierter Kern kann den Schalter auf `fern`
    stellen (die Config ist nicht signiert, das Manifest schon: Entscheid Plan §4, SEC); `fern` stört die Eingaben des Menschen am PC
    (gewollt, PO 08.12.); Läufer bis 0.6.x senden den Header nie und merken nichts, ihre Sofort-Aufträge warten wie heute auf den Leerlauf;
    die Rückfrage hält die Schleife bis zu 10 min (kein Takt, kein Abgleich in dieser Zeit, wie bei jedem laufenden Auftrag); ob Windows die
    Blase zeigt (Fokus-Assistent), ist nur nativ prüfbar, und eine Sperre zwischen zwei Blicken des Läufers sieht er nicht (der Kern prüft
    die Laufart beim Claim). Tests: `internal/client/sofortstart_test.go`, `internal/pipe/sofort_test.go`, `internal/pipe/sofort_questions_test.go`,
    `internal/panel/sofort_test.go`, `internal/panel/hinweis_guard_test.go`.

33. Fensteraufbau und `jnpt.element` (#1919 D1, nur Windows; SEC L1–L3, L10): **Go sucht, Python fragt nur.** Die
    Tabelle `oberflaeche.json` kommt allein aus den geprüften Paketdateien (`executeReserved`, nie Arbeitsordner);
    ungültig → `refused/manifest`, fehlend → Bestand unverändert. Gelesen wird nur das übergebene Fenster, nie das
    Vordergrundfenster, nie ein Bildschirmfoto: sichtbares Hauptfenster derselben Sitzung, nicht Läufer oder
    Bedienfeld. Nur genau ein exakter Treffer in einem vollständig gelesenen Baum ohne Hinweisfenster zählt. Nach dem
    ersten Fehlgriff wird nicht mehr gelesen und der Lauf endet `error` (außer `cancelled`). Fensterlesen läuft mit der
    Lesefrist in eigener Goroutine; Halt, Widerruf und Laufende kommen sofort durch. **Aufbau (Schalter je
    Skript am Kern, ab Werk aus):** nur wenn `Engine.AufbauErlaubt(ctx, pin)` zustimmt, nie offline, nie mit abgelegter
    Testfreigabe (auch unlesbarer). `main` setzt dafür im Windows-Läufer `Engine.OberflaecheErlaubt`, der Server-Läufer
    setzt nichts (`oberflaeche_schalter.go`). Das ist eine eigene Frage `GET config` mit genau einem Header
    `X-Jnpt-Desktop-Oberflaeche: 1` (höchstens 2 s); die Antwort trägt `oberflaeche`, die aufsteigende Liste der
    Skriptnamen, und wird streng gelesen (Gerät, Namen, Reihenfolge). **Jedes Mal frisch, nichts gemerkt:** Ein
    umgelegter Schalter hebt die Nummer des Manifests nicht, eine Liste aus dem Abgleich wäre also alt. Die normale
    Konfiguration trägt weder Header noch Feld, damit eine kaputte Liste nie einen Abgleich aufhält.
    Er steht nur im RAM (ein Platz, an den Lauf-Schlüssel gebunden, höchstens 10 min, der nächste Lauf und der Widerruf räumen ihn), nie in `Result`, Journal, Log, Zustand
    oder Bedienfeld. Er geht nur bei `end=error` als Feld `oberflaeche` hinaus; gefragt wird nach dem
    Fehlgriff, bevor er entsteht, und unmittelbar vor dem Senden; ein Fehler der Frage heißt nie ja, das Ergebnis geht
    dann ohne ihn. Sind Frage oder Bericht am Netz gescheitert und das Ergebnis noch nicht angekommen, trägt ihn der
    nächste Versuch (wieder mit frischer Frage); nach jeder Antwort auf den Bericht ist er weg.
    **Kennungen** werden in der Ausgabe wie Beschriftungen gefiltert (#2163); die Suche bleibt davon unberührt
    (Regel: [internal/oberflaeche/CLAUDE.md](internal/oberflaeche/CLAUDE.md)).
    **Signal `element_fehlt` (SEC N3):** Jeder Fehlgriff steht als `Result.ElementFehlt` am Ergebnis, sofort am Marker (so
    trägt ihn auch `interrupted`) und dann im Journal: nur der Eintragsname aus der Tabelle, sonst leer, nie Text des
    Skripts oder Fensters. `Engine.mitSignal` lässt es bei jedem Versuch nur hinaus, wenn der Kern im letzten Abgleich
    `element_fehlt: true` meldete (Header `X-Jnpt-Desktop-Element: 1`, nur an `config`), unabhängig von Schalter,
    Laufende, Testauftrag und offline. Ein 400 auf Aufbau und Signal
    nimmt zuerst nur den Aufbau weg; erst ein 400 ohne Aufbau (zurückgesetzter Kern) nimmt das Signal weg, mit Logcode `13 1`,
    denn der Kern hält die Zeitpläne dann nicht an (SEC V1).
    Der gemerkte Stand genügt hier, anders als beim Schalter: Es ist eine Fähigkeit des Kerns, kein Wille eines Menschen.
    **Rückweg auf einen älteren Läufer:** Dessen strenger Decoder liest den gespeicherten Abgleich mit `element_fehlt` nicht und
    bricht beim Start ab, ebenso ein Journal mit offenem Fehlgriff. Das galt schon bei `folgelauf` und `sofortstart`.
    Logs tragen nur feste Codes, nie Fenster- oder Skripttext. Nicht am Gerät belegt; Beleg sind die
    nativen Proben der Windows-CI (`JNPT_UIA_REQUIRED=1`, ohne Skip) und `probe/oberflaeche_mutations.py`.
    **Alte Umgebungen:** Eine vor diesem Läufer versiegelte Umgebung behält ihr altes `bootstrap.py` ohne
    `jnpt.element` (`prepare` schreibt es nur beim Bauen); erst ein neuer Commit des Pins bringt den Helfer.

34. Kind-Token und nicht beschreibbare Umgebung (JanuaPort/januaport#1780 Teil 1, nur Windows-Läufer). **Token:** `spawn` leitet
    je Start mit `CreateRestrictedToken` (LazyProc, fehlt in x/sys/windows) aus dem eigenen Token ab: `LOCAL` (S-1-2-0)
    nur verweigern, `DISABLE_MAX_PRIVILEGE`, **keine einschränkenden SIDs**, keine Integritätsänderung; Start mit
    `CreateProcessAsUser`, `lpDesktop` leer. Ein fehlendes `LOCAL` ist kein Fehler; scheitert das Filtern, startet
    kein Kind (fail-closed). `newChildToken` ist nur die Testnaht. Job Object, Handle-Liste, Umgebung und
    Suspend/Resume bleiben. **Umgebung:** `State.Envs` (`EnvSchutz`, nur `main.openState`; nil auf Linux-Server und in
    Tests) setzt auf `envs\<key>` eine geschützte, vererbte Eintragung der Person mit `FRFXWDSD` (Maske `0x1700a9`: Lesen,
    Ausführen, `DELETE`, `WRITE_DAC`; kein Schreiben, Anhängen, Anlegen, kein `FILE_DELETE_CHILD`) und löst sie mit `FA`.
    **`DELETE` ist der Rückweg:** Eine ältere Fassung kennt den Schutz nicht und räumt, widerruft und koppelt neu mit
    `removeTree`; ohne `DELETE` auf jedem Objekt bräuchte das eine Neukopplung. Kein `uninstall` vorher nötig. Löschen
    ohne Anlegen tauscht nichts aus; das Siegel (Pfad, Größe, SHA-256 je Datei) lässt eine Umgebung mit fehlenden Dateien
    als `ErrHash` scheitern, repariert wird sie nie (Invariante 25).
    `WRITE_DAC` steht bewusst dabei: Aus erhöhter Konsole angelegte Dateien gehören der Administratorgruppe, ohne das
    Recht ließen sie sich später nicht mehr lösen. Reihenfolge in `pinEnvironment`: bei fehlendem Siegel lösen, `prepare`,
    setzen (erst am fertigen Ordner, Verschieben nimmt die alten Rechte mit), Paket, Siegel; scheitert das Setzen, gibt es
    kein Siegel. `Setzen` weist jeden Verweis im Baum ab, `envOrdner` zählt Verweise nie. `Run` holt beim Start nach
    (nur gültige Schlüssel, Fehler `10 2`, eigenes Flag `envSchutzFault`). Gelöst wird vor `pruneEnvStore` (nur
    abzuräumende Ordner), in `State.Revoke` (alle Ordner) und bei `uninstall` (`client.SchutzAufheben`, ohne
    DPAPI-Zustand). **Wer eine neue Stelle baut, die unter `envs\` schreibt, löst zuerst.** Zum Löschen reichen die
    gesetzten Rechte; das Lösen davor fängt nur ab, was ein Skript an ihnen verschärft hat. `tmp\<RunID>` bleibt unberührt.
    **Nicht hier:** bedingte Eintragungen mit `LOCAL`, Zustandsordner, `CheckPrivateACL` mit Bedingung,
    Prozessobjekte, Pipe und Status-Anzeige (Teil 2, nach Messung von `LOCAL` auf einem echten Rechner).
    Tests: `internal/client/envschutz_test.go` (`TestEnvSchutz*`), nativ `internal/platform/kind_windows_test.go`
    (`TestWindowsKindLocalBedingung` wird rot, wenn `LOCAL` im Token des Läufers fehlt oder `childToken` es nicht mehr
    übergibt) und `envschutz_windows_test.go` (`TestWindowsEnvSchutz*`, `TestWindowsPythonInGeschuetzterUmgebung`),
    dazu `TestOpenStateVerdrahtetEnvSchutz`.

35. Geteilte Bibliothekspakete (JanuaPort/januaport#2224, Windows und Linux-Server). **Eine Stelle öffnet:**
    `openDelivery` (`paket.go`), für `prepare`, `sandboxJob` und `executeReserved`. Erst die Skripthälfte gegen den Pin
    (`packageFiles`), dann das Manifest; den Paketordner nennt **allein dessen Verweis** (feste Form, `packageRef`), nie
    die Antwort; danach die zweite Hälfte gegen denselben Commit und diesen Ordner. Verweis ohne Hülle, Hülle ohne
    Verweis, eigenes Lock oder `wheels` neben dem Verweis sind `ErrManifest`; falscher Ordner, anderer Commit,
    Restbytes, fremde Dateien im Paketordner oder fehlendes Lock sind `ErrHash`. 128 MiB gelten vor dem Lesen,
    entpackte Größe, Dateizahl und Baumbesuche zählen über beide Hälften (`packageBudget`). **Trennung:** Lock und
    Wheels stehen nur in `delivery.libs` und gehen nur in `CheckWheels`/`libs` (Windows) bzw. `prepareWheels` (Linux),
    nie in den Ordner `pin` oder den Job. **Fähigkeit:** `API.Package` sendet `X-Jnpt-Bibliothekspaket: 1` und verlangt,
    dass Inhaltstyp und Inhalt passen; `API.AppPackage` sendet ihn nie und nimmt nur das Bündel. Ein PC-App-Bündel geht
    nie durch `openDelivery`. Die Zerlegung der Hülle ist hier klein nachgebaut (eigenes Modul) und an
    [contract/golden-paket](contract/golden-paket/README.md) festgenagelt. Tests: `paket_test.go`, `paket_linux_test.go`.

36. Persönlicher Rechner: Anmeldung mit dem Firmenkonto (#2136, Windows). Ein Windows-Konto ist entweder gekoppelt oder persönlich (A12c).
    **Läufer** (`run` ohne `credential`, `client.Persoenlich`): wartet; die Anmeldung läuft im Fensterprozess. Er prüft die Adresse selbst (`PruefeAnlage`/`WaehleAnlage`:
    nur HTTPS ohne Zusätze; die Vorgabe der IT `SOFTWARE\Policies\JanuaPort\Desktop`, Wert `Anlage` (REG_SZ), HKLM vor HKCU, geht vor; unlesbar oder kaputt öffnet
    nichts) und nimmt sie nie während einer Sitzung an (A12b). Er erzeugt das Geheimnis im Arbeitsspeicher, gibt dem Fenster nur den Prüfwert (S256), holt das
    Gerätetoken selbst beim Kern (E10) und legt es wie bei der Kopplung geschützt ab (`Credential.Personal`). Während der Sitzung gibt es **keinen Zeitplan, keinen
    eigenen Claim, keinen Offline-Start, keinen Folgelauf, kein Setup, keine Halt-Meldung an den Kern**: ein Lauf kommt nur mit dem Einmalschlüssel eines Klicks
    (`lauf_abholen`, `ClaimKlick`, ohne Speicherung); der Halt am Gerät gilt lokal. 401 oder der Ablauf beenden die Sitzung sofort, 429 wartet `Retry-After`
    (höchstens 10 min), nach dem Ablauf geht nichts mehr mit dem alten Token hinaus. Am Ende (Abmelden, 401, Ablauf, Prozessende, Fund beim nächsten Start) fällt alles
    Personenbezogene im Zustand weg; bleiben dürfen nur Sperrdatei, `halt`, `clock`, die zuletzt genutzte Adresse und das Log. Scheitert das Löschen, beginnt keine neue
    Anmeldung, bis es gelungen ist (E8). Die Anmeldung endet mit dem Prozess.
    **Fensterprozess** (`hauptfenster`, `fensterio`): Loopback-Fluss wie bisher (Abbruch nach 5 Minuten), Vergleichszahl (A4), „Person wechseln“ mit Merkmal (A13),
    Startgeheimnis und App-Sitzung nur im Arbeitsspeicher; Apps öffnen über den vorhandenen Weg mit der App-Sitzung (`Runtime.OpenMit`, ohne Anmeldeleiste), Skripte
    starten mit den Eingaben aus der Eingabeansicht (#2202, sonst `{}`; die Anlage prüft, der Client bekommt Felder, nie das Schema). Die Oberfläche kommt nur aus dem Arbeitsspeicher (eigener Host `fenster.SpeicherHost`, CSP, Filter und Netzsperre wie bei Apps, eigene
    Befehlsliste, eigener Profilordner `%LOCALAPPDATA%\JanuaPort\fenster`). Fehlt WebView2, sagt ein nativer Dialog das; es gibt keinen Ersatzweg.
    Entwurfsgröße 760×640; `createWindow` rechnet mit der DPI des Bildschirms, auf dem ein Fenster (Haupt- und App-Fenster) entsteht, und hält es in dessen
    Arbeitsbereich (`dpi.Box.Fit`).
    **Pipe** (Invariante 15): `zustand` nennt `modus` (`persoenlich`, `wartet`), `adresse`, `adresse_fest`, `frueher` und am persönlichen Rechner keine Setups;
    neue Befehle `anmeldung_vorbereiten`, `anmeldung_fertig`, `lauf_abholen`, `neu_laden`, `abmelden`. B4 (Wortlaut SEC): „Über die Pipe gehen keine Zugangstoken.
    Einzige Ausnahme ist der Einmalschlüssel eines Klicks: an Gerät und Auftrag gebunden, einmal gültig, höchstens 60 Sekunden, nur vom Bedienfeld zum Läufer, nur im
    Arbeitsspeicher.“ Die Fenster-Seite hat die Liste `b3_test.go` `clientErlaubt` um `NewPCAnlage`, `PCAnlage`, `PCAnfrage`, `PCSitzung`, `PCKlasse` erweitert.
    **Beenden für das Setup:** `desktop-runner beenden` bittet den Läufer desselben Windows-Kontos über ein benanntes Ereignis. Läuft ein Skript (`Engine.Stilllegen`
    belegt Zulassung und Lauf nicht), geschieht nichts und der Exit-Code ist 3; sonst endet er, danach das Bedienfeld auf dem Weg seines Menüs (notfalls hart).
    Exit 0 beendet oder nichts lief, 1 Fehler (auch: ein Läufer ohne das Signal hält die Sperre). Ein gleiches Konto kann die Ereignisse selbst setzen; das gibt ihm nicht
    mehr als ein Beenden per Task-Manager.
    **Zeitpläne und Fernstart (#2136 A2, Kern #2191):** Das Fensterprogramm fragt im Takt (3 s) `angebote`, auch bei geschlossenem Fenster, und startet nach
    Annahme wie beim Klick (`lauf_abholen`). Der Kern führt Termine, Regler und Prüfwert; ein Kern ohne Route oder Felder blendet die Funktion still aus. Die
    Zustimmung „Automatisch ausführen“ liegt je Zeitplan beim Läufer (Zustandsdatei `zustimmung`, DPAPI wie die übrigen; Person nur als Prüfwert), geht über die
    geschlossenen Nachrichten `zustimmung_lesen`/`zustimmung_setzen`/`zustimmung`, überlebt Ablauf, 401, Neustart und Abmelden und fällt bei „Person wechseln“
    und anderer Person weg. Kein Skript bekommt sie als Eingabe. Die Pipe prüft Konto und Programm am anderen Ende (oben); gegen Schadcode im selben Windows-Konto ist das keine Grenze (E3). `zustand` nennt zusätzlich `frei` (Leerlaufregel
    der Konfiguration). Einzelheiten und Regeln: [hauptfenster/CLAUDE.md](internal/hauptfenster/CLAUDE.md).
    Tests: `persoenlich_test.go`, `pcsitzung_test.go`, `anlage_test.go`, `stilllegen_test.go`, `internal/hauptfenster`, `internal/pipe/anmeldung_test.go`,
    `pipe/zustimmung_test.go`, `client/zustimmung_test.go`, `client/pcsitzung_angebot_test.go`, nativ `cmd/bedienfeld/frage_windows_test.go`,
    nativ `beenden_windows_test.go`, `webview_speicher_windows_test.go`, `zeigen_windows_test.go`.

## Benannte Grenzen

Widerruf wird offline erst beim Kontakt sichtbar, bis zur Gnadenfrist kann
das Gerät weiterlaufen.

Not-Aus des Kerns (#1563 P2, #1792 Variante M, Noa 09.12.): Der Kern hält Pin oder Gerät über das signierte Manifest an
(Pin fehlt, Gerät bekommt ein Manifest ohne Pins und Apps); ein laufender Lauf endet über `cancel` im Heartbeat. Der
Läufer braucht dafür keinen neuen Draht: Ein Pin, der im geprüften Manifest fehlt, startet nie, auch offline und nach
einem Neustart nicht (der gespeicherte Stand ist der neue); eine alte, gültig signierte Hülle hebt den Halt nicht auf
(Seq-Regel, Invariante 3). Vor jedem geplanten Start prüft `scheduled` den Pin (Name, Commit, Pfad) noch einmal gegen das
aktuelle, geprüfte Manifest (`pinCurrent`, Ilka c-7556483242 Bedingung 3), sonst `refused/manifest`; Ad-hoc, Folgelauf,
Sofortstart und Bedienfeld prüfen den Pin schon im Manifest (Invarianten 15, 21). Quittung ist `manifest_seq` im Heartbeat. **Grenze wie beim Widerruf:** Ein Gerät, das den
Halt-Abgleich nie erreicht hat, startet Pins ohne `declared_tools` offline weiter bis zum Ablauf der Kulanz
(`grace_hours`); Pins mit Werkzeugen brauchen ohnehin den Kern. Tests: `halt_manifest_test.go` (`TestNotAus*`). Ed25519-Rotation v1 nur neue Kopplung. Workstation-
Skripte handeln mit den Rechten der Person. DPAPI CurrentUser schützt nicht
gegen jemanden mit Zugriff auf diese Sitzung (C4).

A1 / SEC K6b (c): **ACL schützt nicht gegen den WebView2-Hauptprozess**.
Er läuft mit den Rechten derselben Person auf Medium-IL. Client-Bildprüfung
ist Tiefenverteidigung, keine Grenze gegen gleichberechtigte Prozesse,
UI-Automation oder Austausch von Dateien im eigenen Ordner. Die Medium-
Integritätsmarke schützt gegen lesende und schreibende Low-IL-Clients.
Störung wird in L nur lokal angezeigt und nicht an den Kern gemeldet (§6.6); eine Pipe kann durch einen gleichberechtigten Prozess
belegt oder blockiert werden. L4 zeigt dauerhaft eigene Farbe und exakt
„Störung. Anhalten: abmelden oder über den Admin halten lassen.“
UIA-Skripte desselben Benutzers können das Bedienfeld bedienen; eine Pause kann
das laufende Skript selbst aufheben, endgültig für den Baum ist nur Anhalten.

#1780 Teil 1 ist eine Hürde, keine Grenze: Kein Objekt des Läufers verlangt bisher `LOCAL`. Ein Skript derselben Person
kann Dateien unter `envs\<key>` löschen oder hinausschieben (der Pin scheitert dann bis zu neuem Commit oder neuer
Kopplung), die DACL dort zurücksetzen (keine OWNER-RIGHTS-Bedingung vor Teil 2; ohne die `LOCAL`-Bedingung wäre sie
wirkungslos oder auch für den Läufer nicht umkehrbar), den Ordner über das beschreibbare `envs\` umbenennen und
ersetzen und sich mit dem Explorer als Elternprozess das volle Token holen (SEC B4). Ein erhöht laufender Läufer gibt
ein erhöhtes Kind.

Anhalten beendet den Job-Baum. Prozesse, die ein Skript außerhalb über WMI,
Aufgabenplanung oder COM gestartet hat, überleben. Bei gesperrter Sitzung zeigt
auch ein Screenshot den Sperrbildschirm.

Prüfpunkt je Läufer-Release: `TestWindowsWebViewWebRTCNull` samt Kontrolle läuft auf dem Testgerät gegen die aktuelle
WebView2-Runtime. Die Kommandozeilenprüfung sieht nur das Argument, nicht seine Wirkung, und die Runtime aktualisiert
sich selbst; ein Bestehen gilt deshalb nur für die gemessene Fassung.

Prüfpunkt je Läufer-Release: Python-Allowlist (#1785). Vor jedem Release prüft der Releasende, ob python.org für 3.12
und 3.13 ein neueres Embeddable-ZIP (`python-<version>-embed-amd64.zip`) mit Sicherheitsfixes bereitstellt; das Ergebnis
(„unverändert“ oder „angehoben auf …“) steht im Release-Eintrag. Ein neuer Eintrag ändert `internal/client/python-allowlist.json`,
`contract/python-allowlist.json`, die `known`-Tabelle in `contract/contract_test.go` und die Stand-Zeile unten gemeinsam.
Ein Alterstest ist bewusst nicht gebaut: 3.12.10 ist nach unserem Kenntnisstand die letzte 3.12 mit Windows-Binärpaket
(spätere 3.12.x nur als Quelle), er wäre dauerhaft rot. `TestPythonAllowlistPruefpunktDokumentiert` bindet diese Zeile an die Liste.
Stand der Allowlist: 3.12.10, 3.13.9

G-L3: Vor dem ersten Geräte-Rollout müssen die nativen Opt-in-Proben mit
`JNPT_NATIVE_TOKEN_PROBES=1` und die Bedienfeld-Prozesssonde auf dem Testgerät
mit PASS ohne SKIP laufen. CI/Kompilierung ersetzen diesen Gate-Beleg nicht.

## Tragende Adaptertests

| Invariante | Tests |
|---|---|
| Fensteraufbau und `jnpt.element`, Invariante 33 (#1919) | oberflaeche: TestTabelleStreng, TestSuche, TestAufbau*, TestGolden*, FuzzTabelleLesen; client: TestElement*, TestAufbau*; `internal/client/test_bootstrap.py`; platform (Windows nativ): TestWindowsUIA*; Mutanten: probe/oberflaeche_mutations.py |
| Anmeldeleiste #1321, mode nur a/b/leer, alte Kerne und Manifestwechsel | client: TestManifestAppModeAmHTTPAdapter, TestManifestV5GoldenRoundtrip; fensterio: TestRuntimeAppModeAusAktuellemManifest, TestRuntimeAppModeUmgehtPersonRequiredNicht, TestRuntimeWatchMeldetModuswechsel, TestAppModeNativVerdrahtet; Windows ohne GUI: TestSurfaceAnmeldeleisteNachModus, TestSurfaceModusAErzeugtKeineControls, TestSurfaceAnzeigemodusVerwirftAltenStand; BOX: TestWindowsWebViewAnmeldeleisteNachModus; Mutanten: leiste-immer, app-mode-ungueltig, anzeige-alter-stand |
| B1: Git vor Spawn, Objektmenge/Modi/Namen | TestFalscherHashBrichtVorDemStartAb, TestPaketObjektmengeModiUndNamen, TestSHA1Collision, TestPaketMedientypAmHTTPAdapter, TestGoldenPaketeBytegenauUndManipulation |
| Bibliothekspakete, eine Öffnungsstelle, Trennung, Fähigkeitskopf (#2224, Invariante 35) | TestPaketAblehnung, TestPaketManifestVerweisform, TestPaketPrepareAusGolden, TestPaketSandboxJobAusGolden, TestPaketKopfNurBeiSkriptPins, TestPaketContentType, TestPaketOhneVerweisUnveraendert, TestPaketAbgleichUndLaufOhneNetz, TestPaketGemeinsamerBibliothekseintrag |
| Runtime/Lock/Umgebung | TestPythonAllowlistUndWheel, TestUmgebungVorJedemStart, TestUmgebungFehlendeZusaetzlicheDateien, TestWheelTagsLockUndManifestVerbote, TestWindowsPythonEchterStartUndManipulation |
| Reine Wheels, `._pth` festgepinnt (#1392, W1–W3) | TestReineWheelsTagTabelle, TestReinesWheelBrauchtHashImLock, TestUiaProbeWheelNamen, TestReinesWheelEntpacktNurUnterLibs, TestPthDateiIstFestgepinnt; nativ: TestWindowsPthImWheelBleibtWirkungslos |
| Unfertige Umgebung ohne Siegel wird ersetzt, Manipulation mit Siegel bleibt ErrHash (#1425) | TestAbbruchVorSiegelDerNaechsteAbgleichMachtDenPinBereit, TestAbbruchVorSiegelKaputtesPaketMachtKeineUmgebung, TestAbbruchVorSiegelEntferntVerweisNichtDessenZiel, TestManipulationMitSiegelBleibtErrHashUndWirdNichtRepariert |
| Stillstands- statt Gesamtfrist beim Paketabruf, Werkzeugaufrufe bis zur Zeitgrenze (#1426) | TestStandardfristen, TestPaketAbrufStetigUeberDieGesamtfristHinausGelingt, TestPaketAbrufStillstandImKoerperIstNetzfehlerNieProtokollfehler, TestPaketAbrufKontextAbbruchBeendetSofort, TestAppWerkzeugaufrufUeberDieKurzenFristenHinausGelingt, TestLaufWerkzeugaufrufUeberDieKurzenFristenHinausGelingt, TestLaufWerkzeugaufrufOhneDeadlineHatEineObergrenze, TestKurzeAufrufeBehaltenKopfUndGesamtfrist |
| Kein Rückweg ohne Abschluss nach gesetztem Laufmarker (#1434) | TestAdHocSpeichernDerFreigabeScheitertSchliesstDenLaufUndGibtDenMarkerFrei, TestZeitplanObserveTimeScheitertSchliesstDenLaufUndGibtDenMarkerFrei, TestZeitplanMarkImWiederholungszweigScheitertSchliesstDenLaufUndGibtDenMarkerFrei |
| Kaputter Pin sperrt das Manifest nicht (#1391, E1/E2) | TestPresyncUnveraendertesManifestLehntDenLaufNichtAb, TestKaputterPinTrifftNurDiesenPin, TestFehlerAufManifestEbeneVerwirftAlles, TestOfflinePaketabrufVerzoegertNurDenEntzug, TestGleicheSeqAndereHuelleBleibtErrManifest, TestByteGleichesManifestNachNeustartIstKeinFehler, TestSyncFehlerAufManifestEbeneSchreibtCodeMitKlasse, TestWiderrufUndAbbruchSchreibenKeinenSyncFehlerCode |
| ZIP-Namen/Typen/Kollisionen/Bomben | TestZIPAbweisungAmEntpacker; Kopien: TestCopiedLibraryFunctions |
| E3: TLS vor Code, CA/Pin, keine Redirects/Proxys, Pubkey nötig | TestPairTLSUndLeererPubkey, TestCAFingerprintProxyUndURL, TestRedirectUndRemoteHTTPAbgewiesen, TestPairCodeFormat, TestPairLeererPubkey, TestPairRFC8032Pubkey, TestPairLeererPubkeySpeichertNichts, TestPairRFC8032PubkeySpeichertNichts |
| E1: Gerät/seq/Signatur, alter Sync unverändert | TestManifestAblehnung, TestManifestSyncAtomarUndOfflineAmAdapter, TestVeralteterStartSynchronisiertErneut, TestGleicheSeqAndereHuelleBleibtErrManifest; Kopien: TestCopiedContractFunctions |
| Sofortstart: Modus im Claim, nur wenn allein der Leerlauf fehlt, Rückfrage, Fernlauf, Halt vor Spawn (#1726, Invariante 32) | client: TestClaimSofortBodyJeZustand, TestClaimBereitesGeraetBleibtBytegleich, TestClaimFolgelaufHatVorrangVorSofort, TestClaim400SofortUngueltigKeinNeuversuch, TestBestaetigenKeinStartOhneBestaetigung, TestBestaetigenFristAblaufEndetOhneStart, TestSofortHaltWaehrendDerStartAnfrageVerhindertDenSpawn, TestFernStartetOhneFrageMitGenauEinemHinweis, TestFernOhneBedienfeldStartetNicht, TestWaechterNurAdhocWithSetztSofortMerkmal, TestWaechterSofortAufrufer; pipe: TestPipeFernstartStreng, TestPipeHinweisStreng; panel: TestFernstartMenuezeile, TestHinweisNurAnEinerStelle; Mutanten: probe/sofort_mutations.py |
| Konto/Sitzung/idle vor Spawn | TestKontoUndManipulationVorSpawn, TestReadyVerboteneZustaende, TestIdleVorSpawnUndMount, TestIdleWirdNieAlsAccountGemeldet |
| Rückstau-Grenze abgelehnter Ergebnisse (L2) | TestAbgelehntesErgebnisStautDenRueckstauNicht, TestAltKernLehntIdleAbJournalStautNicht, TestVerwurfWirdLokalGeloggt |
| Lauf-TEMP (L3–L6) | TestRunIDFormat, TestRunTempsCreateVerlaesstDieBasisNie, TestRunTempsAnlegenNeuUndExklusiv, TestRunTempsRemoveFolgtKeinemVerweis, TestRunTempsSweepRaeumtRestePlusVerweiseOhneEinzusteigen, TestLaufBekommtPrivatesTempAlsArbeitsverzeichnis, TestLaufTempWirdBeiJedemEndeAufgeraeumt, TestKindUmgebungOhneProfil; Windows: TestMkdirPrivateExklusivUndGeprueft, TestRunTempJunctionKanarienvogel, TestWindowsEnvOhneProfilUndTemp, TestWindowsPythonTempProLauf |
| B2/B3 Windows: genau ein lokaler Pipe-Listener, genau ein kurzlebiger Windows-Loopback-Listener (K6c), keine Downloads/privaten Bodys/Kind-Token | TestKeineListenerDownloaderOderPip, TestNurAnlageUndKeinePrivatenBodys, TestWindowsPythonEchterStartUndManipulation, TestWindowsJobObjectEnkelUndToken |
| Cron/DST, Offline-Grenze und Journal | TestCronZeitzoneUndSlots, TestOfflineRegel, TestOfflineVerweigertWirdJournalisiert |
| E4: Ciphertext-Deckel, Bestätigung, Neustart | TestJournalDeckelBestaetigungNeustart, TestJournalMisstVerschluesselteBytes, TestWindowsNeustartInterrupted, TestErgebnisrueckstauUndAtomarerSlot |
| Widerruf an allen Wegen, keine Wiederbelebung | TestWiderrufAnAllenHTTPWegen, TestWiderrufAllesWeg, TestRevokeFolgtKeinemVerweisInTmp, TestRevokeFolgtKeinerJunctionInTmp (Windows) |
| Native DPAPI/ACL/Entropie/Prozessbaum | TestWindowsFehlerBehaltenUrsache, TestPrivateACLAliasUndVerbote, TestPrivateACLAmDateisystem, TestSecureRootVerweigertJunction, TestDPAPIUndACL, TestWindowsDPAPIBrauchtEntropie, TestWindowsSuspendBisJobZuordnung, TestWindowsJobCloseBeendetEnkel |
| Kind-Token ohne `LOCAL` und nicht beschreibbare Umgebung, Invariante 34 (#1780) | client: TestEnvSchutz*; Windows nativ: TestWindowsKindLocalBedingung, TestWindowsKindToken, TestWindowsKindTokenOhneGruppeKeinFehler, TestWindowsKindStartetNichtOhneToken, TestWindowsEnvSchutz*, TestWindowsPythonInGeschuetzterUmgebung; Hauptmodul: TestOpenStateVerdrahtetEnvSchutz |
| Task ohne Admin und begrenzter Rückfall | TestWindowsAufgabeOhneAdmin, TestAutostartRueckfallNurBeiRichtlinie |
| Vertrag 4 / Testweg / K8 (#1240 L1) | TestVertragJeGeraeteart, TestGoldenV3AusKern, TestManifestV4StriktAmAdapter, TestTestgeraeteSynchronisieren1298, TestScreenshotNurTestgeraet, TestErgebnisNurTestauftrag, TestTestadapterVerweigernFalscheBindung, TestSetupUndHaltAmHTTPAdapter, TestSetupSchemaAmAdapter, TestSetupStartVerweigertFremdeFreigaben, TestL1WiderrufAmHTTPAdapter, TestOfflineFristJePinUndUhrMarke, TestOfflineNachmeldungAmAdapter, TestK8ArchivLaengsteWirksameFrist, TestErgebnisNachNeustartMitSignierterFreigabe, TestVertrag4ClaimUndErgebnisOhneServerfelder; Windows-CI: TestWindowsK8UhrmarkeDPAPINeustart |
| Lokaler Halt B3/B6, L2-1/L2-2 (#1240 L2) | TestHaltUeberstehtNeustart, TestHaltDateiFehltOderDefekt, TestHaltZwischenClaimUndSpawn, TestHaltBeiWriteFrameFehler, TestAnhaltenBeendetLaufOhneNetz, TestPauseLaesstLaufendenZuEnde, TestFortsetzenHoltNichtsNach, TestHaltBefehleStartenNie, TestPauseEndetAutomatisch, TestHaltMeldungKoalesziert, TestHaltRunSperrtClaimsUndHaeltHeartbeat, TestHaltSpeicherfehlerSperrt, TestHaltMeldungNeustartUndBestaetigung, TestHaltMeldungOhneDauerhafteBremseGesperrt, TestHaltBrichtOffenenClaimAb, TestHaltDirekteStartwegeGesperrt, TestPauseNeustartUndAblaufOhneNachholen, TestHaltMeldungWiederholtFehler, TestHaltLaesstServerUnveraendert, TestHaltSperrtSlotreservierung; Windows-CI: TestWindowsAnhaltenBeendetEnkel |
| Startmenü-Eintrag und Einzelinstanz (#1653), Symbol (#1654) | platform: TestInstallLegtStartmenuEintragFuerDasBedienfeldAn, TestInstallMitRichtlinienRueckfallLegtStartmenuEintragAn, TestInstallFehlerStelltAutostartUndStartmenuWieder, TestInstallOhneBedienfeldFasstDasStartmenuNichtAn, TestInstallStartmenuSnapshotFehlerAendertNichts, TestUninstallRaeumtStartmenuAuchBeiAutostartFehler, TestUninstallRaeumtAutostartAuchBeiStartmenuFehler, TestStartmenu*; panel: TestInstanzNameJeBenutzer, TestInstanzDuplikatNurBeiEindeutigemBefund, TestEinzelinstanzBeendetStill, TestInfobereichSymbolBleibtZustandsfarbe; Hauptmodul: TestIconRessourceLiegtInBeidenHauptpaketen, TestIconRessourceNurImWindowsBau, TestIconRessourcenSindBytegleich, TestIconRessourceHatAlleGroessen, TestIconRessourceEnthaeltNurSymbole; tools/icon: TestObjektIstDeterministisch, TestZuschneiden*, TestQuelleMitFalscherSummeWirdAbgewiesen; Windows nativ: TestWindowsStartmenuVerknuepfungZielMitZeigen, TestWindowsEinzelinstanzZweiteBeendet; Mutanten: probe/startmenue_icon_mutations.py |
| Installation/Release, Plan 19 | TestInstallBeideOderVorherigerStand, TestInstallOhneBedienfeldAendertNichts, TestInstallBeideMitRichtlinienRueckfall, TestUninstallBeideAuchBeiFehler, TestBedienfeldAufgabeOhneArgumente, TestReleaseUndWindowsCI; Windows: TestWindowsAufgabeOhneAdmin/L6, TestWindowsUninstallBeendetNurEigenesBedienfeld |
| Hygiene | TestLoggerDeckelUndFesteCodes, TestStriktesJSONAmAdapter, TestFrameGrenzen, TestReleaseUndWindowsCI |
| Pipe B1/B2, L3-1/L3-2, H1–H3 (#1240 L3) | TestPipeDACLStruktur, TestPipeBesetztStartetOhnePipe, TestClientPrueftServerbild, TestPipeBefehleGeschlossen, TestPipeGolden, TestPipeRoheRahmenAmLaeufer, TestPipeOhneTraeger, TestSetupStartNurAusManifest, TestSetupStartAmPipeHTTPAdapter, TestSetupHaltWaerendHTTP, TestSetupVeralteteFreigabeStartetNicht, TestSetupFreigabeDirektVorSpawn, TestSetupSperrtUndBrichtClaimAb, TestSetupSperrtAndereStartwege, TestSetupDirektesExecuteBleibtGesperrt, TestSetupFehlerNieOfflineNachmelden, TestPipeHaltBefehle, TestSkriptRoheTestfunktionenBleibenGesperrt, TestPipeKindHandleListe; native Windows-Sonden siehe README „Lokale Pipe“ |
| Bedienfeld, Plan 14/15/18, §6.6, H4 | TestPanelZustaende, TestPanelMenueBefehleUndSetupEingabe, TestPanelFrageNurLokal, TestPanelStoerungBleibtBisNeuGeprueftemZustand, TestPanelServerpruefungSperrtBefehle, TestServerpruefungSendetNichtsAmAdapter, TestVerbindungVerwirftAlteBefehleUndBrichtSchreibenAb, TestBlockiertesSchreibenTrotzHeartbeatWirdGetrennt, TestFokusWaechter, TestBedienfeldNurGepruefterDial, TestPanelImportWaechter, TestL4SchemaPflichtfelder, TestH4RoheFragenAmLaeufer, TestH4SkriptTitelAbgewiesen, TestH4RoheFrageGrenzen, TestPanelEingabeAusVerifiziertemManifest, TestLetzterLaufZeileTabelle, TestLetzterLaufImMenue, TestLetzterLaufZeileOhneFremdeFelder (panel); TestLetzterLaufSchemaTabelle, TestLetzterLaufRundreise, TestLetzterLaufNurZeitpunktUndStatus (pipe); TestLetzterLaufAusLokalemStand, TestLetzterLaufMerkenNimmtNurDenLetztenAuf, TestLetzterLaufUeberDiePipe, TestLetzterLaufFehlerUeberDiePipe, TestLetzterLaufFremdeFelderGelangenNichtInDiePipe, TestLetzterLaufUeberlebtKeinenNeustart (client); Windows: TestWindowsBedienfeldProzesssonde |
| GUI-Läufer und Hinweis, Invariante 19 (#1240 A2) | TestKonsolenplan, TestMainHaengtKonsoleZuerstAn, TestReleaseUndWindowsCI, TestHinweisFesterText, TestHinweisEinmalJeNeuerFrage, TestHinweisNurFuerAngezeigteFrage, TestHinweisNurAnEinerStelle, TestFokusWaechter; Windows: TestHandleBenutzbar (nativ) |
| Tastenkürzel, Invariante 22 (#1240 F-T) | panel: TestTasteGleichKlick, TestAbweisungOhneSprechblaseOderFenster, TestAbweisungSymbolFuenfSekundenUndEinTon, TestAbweisungUeberdecktStoerungNicht, TestZweiterDruckWaehrendDesWartensIstVerworfen, TestDruckNachAbschlussWirdWiederAngenommen, TestStartErstNachLoslassenDerUmschalttasten, TestUmschalttastenNachZweiSekundenWeisenAb, TestOhneTastenzustandWirdAbgewiesen, TestAppWegfallGibtKuerzelFrei, TestWartenderDruckUeberlebtEntzugNicht, TestAnmeldefehlerZeigtBelegtImMenue, TestHotkeyNamenAusserhalbDesMustersErzeugenKeinenBefehl, TestAbgleichMeldetAllesAbUndNeuAn, TestAbgleichMeldetAnmeldefehlerAnsModell, TestFreigebenBeimBeenden, TestHotkeyWaechterAnmeldungNurAnEinerStelle, TestHotkeyWaechterNoRepeatUndFesteModifier, TestHotkeyWaechterZweigRuftNurDasModellAuf, TestHotkeyWaechterKeinSleep, TestHotkeyWaechterDateiOeffnetNichts; client: TestParseHotkeysStreng, TestTastenVersiegeltUndNichtImWebViewOrdner, TestManipuliertesTastenImPaketScheitertAmHash, TestTastenOhneGueltigesSiegelGebenKeinKuerzel, TestAppOhneTastenOderOhneManifestHatKeineKuerzel; fensterio: TestAppListeTraegtKuerzelNurBeiGueltigemSiegel, TestAppListeKuerzelFallenMitDerAppWeg, TestWatchMeldetAenderungDerKuerzel; Windows-CI nativ: TestWindowsHotkeyAnmeldenDoppeltAbmeldenNeu, TestWindowsHotkeyNurErlaubteTasten |
| Rückfragen intern, L3-Anteil | TestFrageNurLokal, TestFrageFristUndDisconnect, TestPipeFrageAntwortWeiterleitung, TestPipeHaltSchliesstFrage |
| L5 SEC-R4 F1/H2 | TestL5EndaufnahmeNachHaltUndWandzeit (Anhalten: 0 Aufnahmen/Uploads; Wandzeit: 1, ohne Engine-Sperre), TestL5LaufpinSeparatGebunden (verified gültig, nur Laufpin abweichend); Mutationen completion-halt, completion-wall-context, run-pin-binding |
| PC-Fenster K6b-2 (SEC B1–B4, native Ereignisse) | fensterio: TestHostReceiveBlockiertNie, TestHostAnhaltenBleibtBeiHaengendemGatewayBedienbar, TestHostFailBrichtAbUndNimmtNichtsMehrAn, TestRuntimeOpenAsyncKehrtSofortZurueck, TestRuntimeSchreibtNichtsInDenZustand, TestRuntimeWiderrufLoeschtNichts, TestRuntimeAppsOhneTraeger, TestPanelExchange*, TestNavigationVerdict, TestNewWindowVerdictIstImmerAbgebrochen, TestDownloadVerdictBrichtImmerAb, TestMessageSource, TestRunStepsHaeltBeimErstenFehlerAn, TestAdapterBindetAlleEreignisse, TestAdapterWendetAlleSettingsAn, TestFensterioRuftNurLeserUndAppAPI, TestBedienfeldImportiertClientNicht, TestPlatformNurHinterDerTuer, TestBedienfeldUIThreadOhneNetzUndBruecke, TestFensterioKeinAbbruchUndKeinPanel; panel: TestPanelImportWaechter, TestFensterioNurUeberDieTuer, TestPanelApp*; client: TestReader*, TestSyncLegtAppsAb, TestRevokeLoeschtWebviewOhneVerweiseZuFolgen, TestAppPrepareNachWiderrufLegtNichtsAb; fenster: TestExternalLink, TestDecide, TestLayout; Windows nativ (Opt-in): TestWindowsWebView* |
| PC-Fenster K6b-1 (Plan 4c/5, SEC K6b) | fenster: TestCSPExakt, TestNavigationAllowed, TestMessageAllowed, TestSettingsSollliste, TestUmschlagStrikt, TestUmschlagGrenzeGenau256KiB, TestBrueckeAntwortOhneTraeger, TestBrueckeUnerlaubteQuelleBleibtStumm, TestFensterImportWaechter; fensterio: TestLokalGenauZweiOperationen, TestLokalAnhalten, TestGatewayHolTokenEinmalUndSendetNurZweiTraeger, TestGatewayHoltBei401NeuUndWiederholtEinmal, TestGatewayZweite401IstNichtAngemeldet, TestGatewayFehlerOhneTraeger; client: TestGoldenV5AusKern, TestManifestV5StriktAmAdapter, TestAppTokenAmHTTPAdapter, TestAppTokenAntwortStrikt, TestAppRPCAmHTTPAdapter, TestAppPaketGuterFallLegtPrivatAbUndVersiegelt, TestAppSiegelVorJedemOeffnen, TestAppPaketAblehnungenLegenNichtsAb, TestAppCSPWirdEingesetzt, TestAppCSPAbweisungen, TestLeadingCSP, TestAppCSPJedeHTMLDatei, TestAppSiegelDecktEingesetztesLiteral, TestAppOpenPrueftFuehrendesLiteralTrotzNeuemSiegel, TestEnsureHoltPaketUeberHTTPNurEinmal, TestCopiedApphostFunctions |
| Helfer L5, Plan 3/15/16/18, L3-2/H3 | TestScreenshotNurTestgeraet/roheRahmen, TestErgebnisNurTestauftrag/roheRahmen, client.TestFrageNurLokal (echter Python-Bootstrap), TestL5ErgebnisNullUndGrenzen, TestL5ScreenshotGrenzen, TestL5RahmenStrikt, TestL5BootstrapModule, TestL5TestauftragAmHTTPAdapter, TestKeineListenerDownloaderOderPip, TestScreenshotPNGBufferGrenze, TestScreenshotLinuxStub; Windows nur kompiliert: TestWindowsScreenshotGDI, TestWindowsScreenshotGDIChild, TestWindowsPythonKindOhneBedienfeldPipe |

Übernommene Funktionen sind im Dateikopf markiert. Wächter vergleichen die
vollständige Funktionsmenge und formatierten Funktionszeilen mit D0 bzw.
laufkern/libs. Der Rohstrom nutzt das versionierte Paket `laufkern/etl`. Dokumentierter Delta im Git-Prüfer: 30.000
Baum-Besuche gegen wiederholte DAG-Expansion. Die eingebettete Allowlist wird
byte-genau mit dem Vertrag verglichen. Der Windows-Bootstrap ist eigenständig
für Pipes implementiert.

Engine.Execute (Windows) prüft Konto/Leerlauf, Paket, Paketmanifest und Umgebungsseal,
legt das Lauf-TEMP an und schreibt den Laufmarker vor Spawn. Lauf-Token sind kein Feld des Windows-Launch.
Der Windows-MCP-Weg erhält sie ausschließlich im HTTP-Header. runMu und Benutzermutex
verhindern parallele Starts; beide Startwege verwenden dasselbe Journal.
Slot und claimed-Marker werden atomar reserviert. Ergebnisnachlieferung ist
auf einen Eintrag je Schleife begrenzt, damit der lokale Takt weiterläuft.
409 manifest beim geplanten Start synchronisiert und bindet denselben Slot
einmalig neu, bevor ein zweiter Startversuch erfolgt. Scheitert dieser Abgleich
an HTTP 429, 5xx oder einem Netzfehler, endet der Slot mit `refused/offline`.
Ungültige Syncs ändern
weder Manifest noch LastSync. Verifizierte Umgebungen erhalten eigene
DPAPI-Metadaten für Wiederaufnahme eines abgebrochenen Mehr-Pin-Syncs.
State.Use serialisiert Cache-Schreiber gegen Widerruf. Prozessanlage und
Widerrufsabbruch verwenden dieselbe Engine-Sperre. Der lokale Halt prüft und
beendet unter dieser Sperre (L2-1), bevor ein weiterer Prozess entstehen kann.

Die Journalgrenze gilt für die veröffentlichte Ciphertext-Datei einschließlich
Marker, Slot-Merker und Verlustzähler. Atomare Ersatzdateien sind unter Windows verschlüsselt, unter Linux authentisiert;
verwaiste Ersatzdateien werden beim exklusiven Start entfernt. Unter Windows liegen Credential,
Config/Manifest und Umgebungsseals in DPAPI-Dateien. Nur Paket- und
Laufzeitcode liegt im Klartext. Status prüft Dateiexistenz und Autostart,
ohne den Journalbestand zu öffnen oder zu bereinigen.
`TestWindowsStatusBleibtVorStateLockUndNetz` schützt diesen frühen Lesepfad
auch unter Linux; `TestWindowsStatusLiestKeineDPAPIDateien` führt ihn unter
Windows mit absichtlich ungültigem Credential, Journal, Manifest und Uhrmarke
aus und prüft, dass alle Dateien unverändert bleiben.

DACLs der Zustandsdateien werden strukturell geprüft: geschützt, genau eine explizite Allow-ACE,
eigene binäre SID, volle Dateirechte und ausschließlich OI/CI-Vererbung.
SDDL-Aliase (etwa SY/BA) sind keine andere Identität; ein Textvergleich
von SID-Darstellungen ist unzulässig. Reparse-Punkte bleiben
auf allen bestehenden Pfadkomponenten gesperrt. Windows-Diagnosen enthalten
nur feste Operationsnamen und OS-Fehlernummer/-text, keine Pfade oder Konten.
Die Pipe hat stattdessen genau zwei explizite ACEs und das Medium-Label
(Invariante 15). Die CLI-Dienstausgabe bleibt unverändert beim festen Fehlercode.
TestWindowsCIContext protokolliert nur erhöhte Rechte und Volumen-Gleichheit;
kein Test benötigt einen interaktiven Desktop. Die Standardkonto-Taskprobe
bleibt separat und verweigert weiterhin erhöhte Ausführung.

Windows verwirft stdout/stderr und januaport.log. Das Drahtfeld log bleibt
dort leer. Linux-Sandbox-Pins teilen das 64-KiB-Log zwischen stdout und
`januaport.log`. stderr geht nach `/dev/null`. Das Job Object ist keine Benutzer-/Netzwerksandbox (C4).
Zusätzliche Entpackdeckel und Pfadlängengrenzen stehen in README.md.

## Prüfen

Im Modul: go build ./..., go vet ./..., go test ./...; zusätzlich
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./... und unter Linux
go test -race -count=1 ./.... D0 bleibt ein eigenes Modul: dort
go test -count=1 ./..., go vet ./..., go mod verify. Normale Tests ändern
keine Goldens. Den Generator ausschließlich bei bewusster Vertragsänderung
verwenden und den SHA256SUMS-Pin überprüfen.

Native Taskprobe ausdrücklich per -run TestWindowsAufgabeOhneAdmin aktivieren,
ohne erhöhte Rechte. Python-Probe braucht die kuratierte ZIP in .probe/;
fehlende ZIP ergibt einen sichtbaren Skip. Windows-CI beschafft sie und
führt die Taskprobe in einem temporären Standardkonto aus, dazu `TestWindowsKind*` und `TestWindowsEnvSchutz*` (#1780).
Reale Kernintegration braucht externe Abnahme. Der Installationstest prüft das
signierte Release, ohne die Windows-CLI zu erweitern: Code nicht ausgeben,
argv-Sichtbarkeit ausdrücklich benennen. Status zeigt nur zwei Bools;
Journal entfernt bestätigte Ergebnisse sofort. Lokaler Lebensnachweis daher
über erfolgreichen Manifest-Sync, Auftrags-/Heartbeatbelege separat durch GATE.
Beide Autostartwege (COM und HKCU Run) in finally prüfen. Standardkonto ist Pflicht;
vorhandene Kopplung/Autostart erhalten. Aktive WTS-Sitzung/Kontobindung werden
nicht umgangen. Admin-Abbruch liefert aktuell cancelled; interrupted ist Wiederanlauf.
Offline: probe/installtest-tests.ps1, probe/installtest-mutations.ps1. Der Admin-
Negativtest samt Mutation braucht Admin-/UAC-Mitgliedschaft, sonst sichtbarer Skip;
Windows-CI führt die Offline-Adaptertests mit Mutationen aus.
Die echte Provenance-Negativprobe samt Mutation braucht explizit -ReleaseDirectory
mit Release-EXE/Bundle und gh-Zugang; sie führt die Release-EXE nicht aus.

Startmenü, Einzelinstanz, Icon (#1653, #1654): `python3 probe/startmenue_icon_mutations.py [label …]` (lokal mit Go, 32 Mutanten, Bedienfeld-Mutanten zusätzlich für Windows kompiliert, Datei-Mutanten benennen die `.syso` um und stellen sie wieder her).
Fensteraufbau und `jnpt.element` (#1919): `python3 probe/oberflaeche_mutations.py [label …]` (lokal mit Go, 123 Mutanten;
der Windows-Leser ist nicht mutiert, ihn belegen die nativen Proben der Windows-CI mit `JNPT_UIA_REQUIRED=1`).
Der Icon-Erzeuger ist ein eigenes Modul: `cd tools/icon && go vet ./... && go test ./...` (der Vergleich mit der eingecheckten `.syso` braucht `JNPT_ICON_QUELLE` und `JNPT_ICON_SYSO`).
Der Installtest ist nur syntaktisch zu prüfen (PowerShell), nie lokal auszuführen.
Mutationen nur bei exklusivem Worktree-Zugriff: python probe/mutations.py. Sofortstart (#1726): `python3 probe/sofort_mutations.py [label …]` (lokal mit Go, 49 Mutanten, davon 7 `bild-*` für Bilder im App-Paket, Bedienfeld-Mutanten zusätzlich für Windows kompiliert).
#1391/#1392: neue Mutanten `sync-*` (Pin-/Manifest-Ebene, offline, E1 `LastSync`, E2 Seq-Ausnahme, Log) und `wheel-rein-*`/`pth-site`;
unter Windows zusätzlich `no-site-kanarienvogel` in probe/mutations-windows.ps1. Das Skript bricht bei einem überlebenden oder
nicht kompilierenden Mutanten ab: Labels einzeln laufen lassen.
Ein Mutant muss kompilieren und sein Zieltest tatsächlich fehlschlagen;
Compilerfehler zählen nicht. finally stellt Quelldateien byte-genau wieder her.
Nach externer Zwangsbeendigung den betroffenen Guard ausdrücklich prüfen.
Abschlussbericht ausschließlich im Chat, keine Berichtsdatei im Repository.

SEC-R4 F3 ergänzt Mutanten für Träger in JSON-Escapes und Schlüsseln (`traeger-unescape`, `traeger-schluessel`), `rpc-methode`, `rpc-id`, `rpc-version`, `rpc-ergebnis-und-fehler`, `http-beide-traeger`, `http-app-endpoint`, `http-app-praefix`, `gw-revoked-code`.
K6b-2 ergänzt Mutanten für Host (`host-*`), Exchange (`exchange-*`), Leser (`reader-*`), Laufzeit (`runtime-*`), Wächter (`ui-thread-liest`, `bedienfeld-importiert-*`, `panel-importiert-fensterio`), die Ereignisurteile und Pflichtschritte (`nav-*`, `neues-fenster-*`, `download-*`, `quelle-ignoriert`, `schritte-*`, `adapter-*`), Links, Layout und App-Menü.
Native Sonden (nur Test-VM, Opt-in `JNPT_NATIVE_WEBVIEW_PROBE=1`): `go test -c -o fensterio.test.exe ./internal/fensterio` auf dem Build-Rechner, auf der VM `fensterio.test.exe -test.run TestWindowsWebView -test.v`; das Binary braucht dort kein Go, nur die WebView2-Runtime und eine interaktive Sitzung; `PATH` darf kein `jnpt` tragen.
K6b-1-Mutationen: `python3 probe/k6b_mutations.py [name…]`, im Container `golang:1.26.12` mit
nachinstalliertem Python (Worktree als Mount, exklusiv). Jeder Mutant muss kompilieren und den
benannten Test rot machen; Compilerfehler zählen nicht; `finally` stellt die Bytes her. Reine
Linux-Proben, kein Fenster, kein Prozess. Die Mutationen für `WindowsContract` stehen zusätzlich
in `probe/l1_mutations.py` und `probe/l3_mutations.py` (Anker auf die Konstante umgestellt).

L6-Mutationen: `python probe/l6_mutations.py`, exklusiv in `l6-test`, Go 1.26.12.
Git-Archiv statt Windows-Bind-Mount; ausschließlich Container-Kopien mutieren,
kompilierende rote Zieltests und geprüfte Wiederherstellung. Installtest lokal
nicht ausführen, nur PowerShell-Syntax prüfen. Windows-Tests nur cross-kompilieren;
CI startet der LEAD. Kein Tag, Push oder Signieren durch den Implementierer.

L5-Mutationen: `python probe/l5_mutations.py`, exklusiv in `l5-test` mit
Go 1.26.12. Jede Mutation kompiliert und muss den benannten Test rot machen;
Quelldateien werden bytegenau wiederhergestellt. Python: `python3 -B -m unittest
discover -s internal/client -p test_bootstrap.py`. Native GDI-Proben nur durch
LEAD CI/GATE mit `JNPT_GDI_PROBE=1`; separater Hilfsprozess mit 15 Sekunden
Frist, sichtbarer Skip ohne Opt-in/interaktive Sitzung. Lokal nur cross-kompilieren,
niemals GUI oder Bildschirmaufnahme. H3-Handleliste/Env/argv bleiben unverändert.

L4-Mutationen: `python probe/l4_mutations.py`, exklusiv in `l4-test`, Go 1.26.12.
Kompilierende rote Mutanten, bytegenaue Wiederherstellung. Native Mutanten
lokal nur cross-kompilieren; Ausführung durch LEAD in CI, Fokus/Tray am GATE.

L3-Mutationen: `python probe/l3_mutations.py`, exklusiv im Container `l3-test`
mit `golang:1.26.12` und Repo-Mount `/workspace`. Jeder Linux-Mutant muss
kompilieren und seinen Zieltest tatsächlich rot machen; alle Bytes werden in
`finally` wiederhergestellt. Native Mutanten werden standardmäßig ausschließlich
cross-kompiliert; `--native` ist für die durch LEAD gestartete Windows-CI.
Native Kompilierung ist kein Laufzeitbeweis für ACL, IL, Authenticode oder H3.
Keine lokalen GUI-/Desktop-Proben, kein automatischer CI-Dispatch.

L2-Mutationen: `python probe/l2_mutations.py`, Container `l2-test` mit Go 1.26.12
und Repo-Mount `/workspace`, keine parallelen Tests/Mutationen. Der Test für
L2-1 erzwingt tabellarisch `angehalten` und `pausiert` während der Vorbereitung
nach einem echten HTTP-Claim und bewacht zusätzlich die gemeinsame Spawn-Sperre.
Die Mutation „Spawn-Gate nur für angehalten“ muss im Fall `pausiert` rot werden.
`TestHaltBeiWriteFrameFehler` prüft einen echten WriteFrame-Schreibfehler:
nach Anhalten `cancelled`, ohne Anhalten weiterhin `internal`; beide Zuordnungen
sind durch Mutationen abgesichert. Native Sonde
`TestWindowsAnhaltenBeendetEnkel` lokal nur kompilieren; LEAD startet Windows-CI.
Störung bleibt lokal; L2 liefert Logcode/Statusflag, L4 zeigt dauerhaft Farbe
und festen Ausweichtext (Invariante 16). Außerhalb des Job-Baums gestartete Prozesse bleiben
eine Grenze; Bedienung durch Prozesse derselben Person ebenfalls (README).

Native Windows-Mutationen zusätzlich: probe/mutations-windows.ps1 (ohne Admin).
Mutationsfälle für #1245 L: idle-before-spawn, idle-remap-account, result-reject-jam,
runid-format, runtemp-reuse, runtemp-follow-link, revoke-follow-link, child-env-profile,
windows-exclusive. Zu revoke: gegen `os.RemoveAll` bleibt der Test auf Go 1.26.10 und 1.27
grün (dort link-sicher); der Wächter schützt vor einem Rückbau auf einen folgenden Löscher.
Die Symlink-Tests von RunTemps überspringen unter Windows ohne Symlink-Recht sichtbar;
dort belegt TestRunTempJunctionKanarienvogel das Aufräumen an einer echten Junction.

## Release-Weg Linux-Vorschau (#2064)

Den Tag `linux-runner-v0.Y.Z` setzt ein Admin (Regel `desktop-runner-tags-nur-admins`; eine Ausnahme nur für
GitHub Actions lässt GitHub auf Repo-Ebene nicht zu, 422). `linux-runner-release.yml` baut am Tag-Push nur linux/amd64; kein Dispatch-Weg.
Immer Pre-Release, nie Latest, kein Promote. `SHA256SUMS` umfasst `jnpt-runner-linux-amd64`,
`jnpt-runner.service`, `runner.example.json`, `buildinfo.txt` und `basis.json`. `provenance.jsonl` bezeugt alle sechs.
B3 wählt am Linux-Tag die erste nummerierte Fassung in `script-runner/CHANGELOG.md`.
Der Bau prüft beide Basis-Dateien und den Index mit festem Signer-Workflow
und exaktem Release-Ref sowie Version und Archiv-Hash (`scripts/check-release-linux_test.sh`).
Je Datei `gh attestation verify "$file" --repo JanuaPort/januaport-plugins --signer-workflow JanuaPort/januaport-plugins/.github/workflows/linux-runner-release.yml --source-ref "refs/tags/linux-runner-v$VERSION"`
([Download und Installtest](README.md#linux-vorschau-herunterladen-und-prüfen)).

## Linux-Server: zusätzliche Invarianten (JanuaPort/januaport#1195)

- #2068 S3c `server_linux.go` verbindet `ServerHeartbeat` mit dem Executor.
  `http.go` fragt die Fähigkeit beim Server-Config-GET an. Nur eine gültige
  Bestätigung im RAM erlaubt die Messung. Erster Heartbeat vor Sync,
  Takt und Nachprüfung der Bereitstellung nutzen denselben Adapter.
  `platte_linux.go` teilt `diskSpace` und `imageFilesystem` mit dem Besen.
  Nur feste Bereichsnamen und Zahlen sowie `Blocked()` als ja/nein,
  keine Pfade, Zeitstempel oder Logeinträge. Maximal 1024 Byte insgesamt.
  [Vertrag](contract/README.md#plattenstand-im-server-heartbeat).
  Tests `TestPlatteOhneOptIn`, `TestPlatteWindows`, `TestPlatteHeartbeat`,
  `TestPlatteGrenzen`, `TestPlatteStatfs`, `TestPlatteZuGross`.
- #2068 S3a `image_besen_linux.go` im seriellen Takt nach erfolgreichem Sync.
  `runMu` umfasst Inventar und Entfernen sowie auf beiden Laufwegen Bereitstellung
  bis Laufende. Nur `image rm` per vollständiger Referenz im exakten
  `ghcr.io/januaport/script-runner`, nie per ID, Force oder Prune.
  Der Besen gleicht lokale IDs und RepoDigests mit den Image-Digests aller
  Manifest-Pins ab, ab Vertrag 7 auch mit der signierten `sandbox.config`.
  Ein Treffer schützt das gesamte Image, ebenso ein mit `ai.januaport.run`
  markierter Container, auch wenn er gestoppt ist. Nach dem Offline-Laden
  den Pin mit `"basis"` anlegen. Der Import allein schützt die Basis nicht.
  Letzte Nutzung je ID im RAM, bei Erstsichtung 24 h ab jetzt. Nur bei
  weniger als 5 % oder 1 GiB frei am Image-Speicher entfällt die Frist.
  Adaptertest `TestImageBesen`, Betriebsdetails im [Runbook](RUNBOOK-linux.md#image-besen-2068).
- `server_linux.go` führt `image laden <Datei> --basis <basis.json>` unter
  `runner.lock` aus. `internal/client/basis_linux.go` prüft und lädt dieselbe
  private Kopie (0600, sofort entlinkt). Ein Release-Tag im exakten Repository
  `ghcr.io/januaport/script-runner`, vollständige ID gleich Index oder Config.
  Zeigt der Tag schon auf Index oder Config, entfällt `load` (#2076).
  `LoadBasis` meldet, ob importiert wurde. Die CLI unterscheidet Bestand und
  Import bei gleichem Exitcode 0 (`TestBasisMeldung`).
  Bei Abweisung nur eine vollständige, abweichende ID entfernen und den
  vorherigen Tag wiederherstellen. Herkunft vor der Übergabe
  prüfen ([Runbook](RUNBOOK-linux.md#basis-image-offline-installieren-2068)).
  Adaptertest `TestBasisLaden`. Die Pinprüfung beim Start bleibt bestehen.
- **Kern vor Läufer aktualisieren.** #2068 gilt für Sandbox und Container,
  Ad-hoc und Zeitpläne. `bereitstellung.go` begrenzt Inspektion, möglichen
  Digest-Pull und erneute Inspektion zusammen auf feste 900 Sekunden vor
  `API.Start` und Wandzeit. Lokal kein Pull. Bei Fristablauf `refused/runtime`
  mit fester Meldung und ohne Tokenabruf. Docker und Podman liefern `.Id` und
  `.RepoDigests` in einem Aufruf für dieselbe Referenz. Nur die vollständige
  lokale ID `sha256:<64 kleine Hex-Zeichen>` geht an `run --pull never`.
  Podmans 64-stellige Hex-ID erhält bei Bedarf das Präfix `sha256:`.
  Für die Sandbox muss die ID dem Index `sandbox.image` oder ab Vertrag 7
  der signierten `sandbox.config` desselben Pins entsprechen. Unter 6 und
  ohne Feld genügt der Index in den RepoDigests, weil Podman nie den Index als
  ID nennt (#2251). Der Kern liefert die attestierte Zuordnung.
  Die lokale `basis.json` dient ausschließlich dem Import. Adaptertests
  `TestSandboxConfigDigest` und `TestImageBesen`, Spiegeltest `TestSandboxConfigGolden`.
- T4 (`recheckStart`) prüft danach die Stornoliste des Kerns, das neu
  gelesene Manifest mit derselben Signatur- und Sequenzprüfung wie `Sync`,
  den vollständigen Pin samt Zeitplänen und bei Aufträgen `start_by`.
  Fehlende Kernprüfung, Storno, Entzug oder Änderung sperren den Start.
  #2076: Beim Manifestabruf in T4 ergeben HTTP 429, 5xx und Netzfehler
  `refused/offline`. Die Prüfung des signierten Inhalts, der Sequenz und
  des Pins bleibt verbindlich. Keine zusätzliche Startfreigabe oder Kulanz.
  Jeder Abbruch mit Manifestfehler schreibt genau eine feste Ursachenklasse
  ins Dienstjournal (`logManifest`, `manifestFetchError`). Die Laufwege
  protokollieren am Abbruch, damit wiederholtes Parsen oder ein reparierbarer
  Cache-Fehler keine Mehrfachmeldung auslöst. Sandbox-Paket- und Wheel-Fehler
  behalten `refused/state` im Bericht. Die Journalzeile enthält weder Fehlertext
  noch Paketinhalt, URL oder Token. Tests `TestManifestJournal*`.
  Tests `TestBereitstellungImageID`, `TestBereitstellungVorStart`,
  `TestBereitstellungSandboxEntzug` und `probe/container_mutations.py`.
- Server Vertrag 7 mit Rückfall auf 6, Windows ausschließlich Vertrag 5 (bis K6b-1: 4). Header,
  Config-Geräteart und signiertes Manifest müssen zusammenpassen. Container-Pins:
  SHA256-Commit = Image-Digest, leerer Pfad, keine declared_tools, kein Paketweg.
  Kanonisierung unverändert; neues K1-Golden in contract/golden-v2 neben den
  unveränderten D0-Goldens und deren SHA256SUMS.
- Sandbox (#2065, `internal/client/sandbox.go`, `sandbox_docker.go`) teilt
  Laufplatz, Abbruch, Marker und Besen mit der Altform. D1, D2 und D4 unten
  beschreiben nur die Altform. Gemischte Goldens unter `contract/golden-v6` und `contract/golden-v7`.
- A1(c) prüft vor jedem Sandbox-Job erneut Docker SecurityOptions oder
  Podman host.security.rootless. Ohne rootless endet der Job vor dem Start
  mit `refused/runtime`. UID/GID 65532, Netz none, ohne init, Wächter PID 1.
- A3 hält CLI, Pfade, URL und Gerätetoken außerhalb von laufkern.
  Die Laufinstanz bindet das Lauf-Token an MCP und für den Strom nur an
  `streamOpener` in `internal/client/http.go`. Für Objektlesen trägt
  `objektDienst` das Token nur zu den beiden Geräterouten. `sandboxTools.denial`
  sperrt `etl_objekt_url` auch mit Bindestrichen über `laufkern.ValidToolName`
  (`TestObjektScopeAmAdapter`). Keine Rahmenwerte in CLI,
  Pfaden oder URL. Werkzeugargumente bleiben freie JSON-Daten im MCP-Aufruf.
  Auf stdin gehen Job, Werkzeugantworten, `etl_chunk`, `etl_end`,
  `objekt_bereit`, `objekt_chunk` und `objekt_end`.
  Das eingebettete Profil landet atomar mit 0600 im Zustand.
- #2067 P5a: `sandboxSession` ergänzt `etl.Session` um `ObjektErweiterung`.
  Beide Startwege binden unter Vertrag 7 nur bei signiertem
  `etl_objekt_url` eine Quelle. Ohne Freigabe lokal `abgewiesen`.
  `etl_stream` ist unabhängig. Ohne diesen Scope bleibt ein ETL-Rahmen
  `limit/frame`. Der Rahmenleser kann einen blockierenden Abruf bei
  passendem Close oder Laufende abbrechen. Die Laufwandzeit bindet alle
  Datenzugriffe. Der Laufkern hält höchstens eine aktive Quelle.
  Pro gültiger Transfer-ID ein begrenzter Meldeversuch nach dem Endrahmen
  oder beim Abbau. Widerruf bricht sofort ab, die Bereinigung folgt nach
  Freigabe des Containers, um Warten auf den eigenen Lauf zu vermeiden.
- O3: Je GET eigener HTTPS-Transport ohne Geräte- oder Laufköpfe, Cookies,
  Proxy, automatische Kompression, Redirect und Wiederholung. Ziel nur
  aus der Kernantwort, nie der Gateway-Host. `bucketControl` prüft nach
  DNS je Adresse und Aufbau die Sperrliste im [Runbook](RUNBOOK-linux.md#objekte-lesen).
  Die [HEAD-Länge](../docs/objekt-urls.md) bestimmt Range und Content-Range.
  Signierte Köpfe Range und If-Match unverändert senden. Nur 206 mit
  exakt dem Bereich und der Bytezahl akzeptieren. 412 ergibt `abgebrochen`,
  413 vom Kern `zu_gross`. Bei Länge null nur Transfer-ID und Länge
  akzeptieren und ohne GET eine leere Quelle liefern. Das erste Next
  liefert das Ende mit Leerhash. Keine URLs oder ETags in Rahmen, Log oder
  Ergebnis. Tests `TestObjektForm`, `TestObjektLeerSDK`, `TestBucket*`,
  `TestObjektProduktiv`, `TestObjektStdio`,
  `TestObjektRouten`, `TestObjektVollePipe` und `probe/objekt_mutations.py`.
- #2075: Der Läufer stellt dem Lauf-Log den ersten festen Abweisungsgrund
  voran. `sandboxTools.run` liest nur Rahmentyp und Namen mit, weil der
  Laufkern fremde Namen schon vor `sandboxTools.Call` abweist. Nur vom
  Laufkern gezählte Aufrufe zählen für die Diagnose. Beide Wege verwenden
  `sandboxTools.denial`. Ohne Lauf-Token bleibt der Satz namenlos, sonst
  darf nur ein nach `laufkern.ValidToolName` gültiger Name erscheinen.
  Zusätzlich meldet der Läufer den ersten Gateway-Fehler je Lauf mit
  `Werkzeug <name>: Fehler vom Gateway`, bei ungültigem Namen mit
  `Werkzeug: Fehler vom Gateway`. Für JSON und SSE gilt dieselbe Prüfung.
  Nur ein JSON-RPC-Fehlerobjekt zur eigenen ID ohne Ergebnis oder ein
  Werkzeugergebnis mit `isError: true` auf oberster Ebene löst den Hinweis aus.
  Die Antwort an das Skript bleibt unverändert. Nie Fehlertexte, Argumente,
  Skripttext, Paketinhalt oder Token in die Diagnose übernehmen.
  Die Grenzen von 64 KiB Log und 80 KiB Bericht gelten einschließlich Grund.
  Tests: `TestSandboxWerkzeuggrund`, `TestSandboxGatewayName`,
  `TestSandboxGatewayProtokoll`, `TestSandboxAdapter`, `TestSandboxZweitePruefung`.
- P4 (#2066) handelt die Fassung bei Pair und beim ersten Heartbeat vor
  Sync aus. Ausschließlich 400 `contract` erlaubt den Rückfall auf 6.
  Ad-hoc und Zeitplan binden `etl_stream` an die signierten `declared_tools`.
  `sandboxTools.Call` sperrt den Namen auch bei Deklaration. `stdioRun`
  lässt ETL-Rahmen nur mit Deklaration zu, unter 6 mit deaktiviertem
  Zugriff (`vertrag`). Ein Pull liefert höchstens 256 KiB roh.
- Der Opener setzt Geräte-Bearer, genau einen Lauf-Token-Header und
  Vertrag 7 am festen POST-Pfad `/api/device/v1/etl/stream`. Geräteclient
  ohne Proxy und Umleitung, Dial nur zum gekoppelten Host und Port.
  Nur Status, Content-Type, Retry-After und Body gehen an die Sitzung.
  Weder Token noch Fehlertexte des Transports gelangen in Rahmen, Log
  oder Ergebnis. stderr des CLI-Kinds bleibt auch bei Stromfehlern
  `/dev/null`, ebenso stderr des Python-Kinds im Wächter.
- `Session.Shutdown` beendet auch beim Kanalverlust den HTTP-Abruf.
  Nur unter 7 geht `Session.Report` als `stream` ins Ergebnis. Der Kern
  wertet den Endsatz und den Bericht aus. Goldens in `contract/golden-v7`,
  Live-Probe in `probe/strom.md`, Mutationen in `probe/sandbox_mutations.py`.
- A6 bindet `PackageFiles` an den signierten Commit, Algorithmus und Pfad,
  prüft den vollständigen Baum und die Werkzeugliste vor dem Start.
  Abweichende Werkzeuglisten in Paket und Sandbox-Pin führen vor dem Start
  zu `refused/state` mit festem Grund im Lauf-Log (#2075).
  Zeitpläne binden auch Bild und Eingabe an das aktuelle Manifest.
- V3 (#2066) gilt auf beiden Wegen durch `executeSandbox`. `sandboxJob` trennt
  `requirements.lock`, `wheels/` und die ZIP aus dem Feld `python` vor dem
  Rahmenlimit (1000 Dateien, 4 MiB; darüber `errSandboxSize` im Lauf-Log, #2249).
  Paketdeckel 128 MiB. `wheels_linux.go` verwendet `laufkern/libs.NewPlan`
  und prüft die SHA-256 jedes Wheels auch beim Treffer. Nur `plan.Lock.Hash`
  (64 kleine Hexzeichen) bestimmt `job.Libs` und das Segment in `/libs/HASH`.
  Der Pfad stammt aus der lokalen Konfiguration und diesem Hash.
  `libsMountOK` prüft vor jeder Startfreigabe mit Bibliotheken per `statfs`
  auf `libs_dir` beide Flags ST_NOSUID und ST_NODEV für Docker und Podman.
  Auch bei Cache-Treffern führen fehlende Flags und Lesefehler zu
  `refused/runtime` (`TestWheelsHostMount`). Der feste
  Einstieg `mount_check.py` prüft im Job-Namespace ro,nosuid,nodev ohne noexec
  vor exec des Wächters. Docker bindet readonly, Podman mit :ro,nosuid,nodev.
  Kein pip, keine Verarbeitung von .pth. Siehe `probe/S2-Wheels.md`.
- `wheel_cache_linux.go` hält `libs_dir` außerhalb des von D6 geprüften
  Elternbaums (Standard Elternpfad plus `-libs`). Wurzel 0700, fertiger Baum
  0755/0644, Läufer-UID. Privates Staging auf demselben Dateisystem, Prüfung,
  atomare Veröffentlichung per rename, HMAC-Siegel über Lock, Wheel-Auswahl
  und Baum. Acquire prüft alle Inhalte und Modi erneut. Die gemeinsame
  flock-Sperre bleibt bis nach dem Containerabbau, Ensure und Prune brauchen
  die exklusive Sperre. Widerruf und Neukopplung räumen den Cache mit auf.
  Tests `TestWheels*`, `FuzzWheelsArgumente` und `probe/mount_check_test.py`.
- A7 nutzt `Recover` vor dem Journal. Sandbox ohne `--rm`, nach dem CLI-Ende
  `inspect` auf OOMKilled und ExitCode, dann `removeContainer` mit `rm -f`
  per Name auch bei Fehlern. Exit 137 allein ist kein OOM-Nachweis. A9 wird
  je Laufzeit durch `probe/s2.sh` belegt. `TestSandboxAdapter`,
  `TestSandboxZeitplan` und `probe/sandbox_mutations.py` prüfen die Grenzen.
- D1: Container.Validate und dockerArguments bilden eine geschlossene Menge.
  Pin liefert ausschließlich Werte. CLI-Hostprozess über exec.CommandContext,
  nie Shell. Der feste Shell-Startcode IM Container entpackt ausschließlich den
  selbst erzeugten Tar-Stream; der signierte Befehl bleibt argv hinter `exec "$@"`.
  Kein freier Mount, Env, Socket, entrypoint oder Host-Namespace aus dem Pin.
  Der Läufer setzt fest --entrypoint /bin/sh; Image-ENTRYPOINTs werden überschrieben.
  Read-only, UID/GID 65532, ALL-Cap-Drop, no-new-privileges, init, rm, pids=128,
  memory-swap=memory, Pin-Grenzen und noexec/nosuid/nodev-tmpfs sind fest. Bereitstellung wie oben.
  Das Argument-Golden bleibt bytegleich. Die Probe ersetzt nur die Referenz durch die erwartete ID.
  Nur am Token-tmpfs setzt Podman `mode=0700,U` für den festen Benutzer,
  weil 4.9.3 `uid=` ablehnt. Docker behält `uid=65532,gid=65532`.
  `TestLaufzeitArgumenteGolden` prüft die argv am Prozessadapter.
- D2/Frage 3: Kein Gerätetoken-/Läuferverzeichnis im Job. Lauf-Token kommt über
  stdin-Tar in /run/jnpt/token, 0400, UID/GID 65532, nur tmpfs; kein Token in
  docker inspect. Image benötigt /bin/sh und tar; der ENTRYPOINT ist fest /bin/sh. docker cp ist
  wegen read-only/tmpfs-Semantik ungeeignet. Production führt kein docker exec aus;
  die Docker-Tests lesen damit die tatsächlichen Dateirechte im laufenden Job.
- D3: Bei der Altform `container` vermeidet der angehängte Lauf die --rm/docker-wait-Race. kill und rm bei Ende,
  Abbruch und Wandzeit mit eigenem begrenzten Cleanup-Kontext. Neustart zuerst
  gelabelte Container entfernen, danach Journal Recover → interrupted; nie neu
  starten. Widerruf wartet auf Containerbereinigung, bevor State gelöscht wird.
  Fehlgeschlagener Cleanup sperrt weitere Containerstarts bis zum Neustart.
  Dedizierter Daemon je Läufer; das Label wird daemonweit aufgeräumt.
- D4: Nur Claim-Namen ∩ signierte Deklaration; Zeitplanfreigabe aus signiertem
  Manifest. Namen nach K1 (1–63, erster Buchstabe/Ziffer, kein .., max.16,
  eindeutig), lstat, reguläre Datei und symlinkfreier Betreiberpfad 0700/eigene UID.
  Nur read-only Bind nach /run/secrets/<name>, nie Werte in Env.
  Die Datei muss für Container-UID 65532 lesbar sein; rootless gelten die
  tatsächlichen Sub-UID/Sub-GID-Abbildungen (Beispiel und Rechte im README).
  Ergebnis sendet mounted_secret_names, auch []. Marker meldet für interrupted nur die leere, unbekannte Teilmenge;
  nachgewiesene Starts melden die tatsächlichen Mount-Namen.
- D6 (#2064): `SecureRoot` prüft den Elternordner von `state_dir` rekursiv einschließlich
  der dort liegenden Konfiguration (eigene UID, Ordner 0700, Dateien 0600).
  Nur im Fehlerfall nennt die CLI beide Pfade. Linux-`pair` liest stdin und meldet
  401 unauthorized einheitlich. Nur bei HTTP folgt der feste Loopback-Hinweis
  auf die Code-Meldung (#2072). Nur feste Klassen, geprüfter Host und gemessene
  Zeitdifferenz gelangen in Kopplungsdiagnosen, keine Antworttexte oder Geheimnisse.
  Tests: TestLinuxElternordner, TestLinuxKopplungsfehler, TestFehlerCLI (Windows E1).
- D6 (#1785): `loadServerConfig` prüft `runner.json` und `docker_path` mit `trustedFile`: Jeder Eintrag
  von `/` bis zum Ziel gehört root oder dem Läufer (euid), Ordner und Datei sind für Gruppe und andere
  nicht schreibbar (`mode & 022 == 0`). Symlinks werden Glied für Glied aufgelöst: Geprüft werden der
  Ordner jedes Links, der Eigentümer des Links und die ganze Kette zu seinem Ziel. Nicht
  `filepath.EvalSymlinks` (Zwischenglieder einer Kette blieben ungeprüft) und kein `filepath.Join`/`Abs`
  vor der Auflösung (`link/..` meint den Ordner über dem Ziel). Ausnahme: Ein Sticky-Ordner von root (wie
  `/tmp`) darf als Durchgang schreibbar sein. Ein fehlendes `docker_path` ist ein Fehler. Sonst ließe sich
  das Programm austauschen, das der Läufer mit seinen Rechten startet. Grenze: Die Prüfung läuft beim
  Start, nicht vor jedem Aufruf des Programms. Die CLI nennt den abgewiesenen Eintrag und den Grund
  (Eigentümer oder Schreibrecht; `pfadFehler`, `errors.Is(err, client.ErrProtocol)` gilt weiter).
  Tests: `TestLinuxStartmeldungNenntPfad` (nicht als root), `TestTrustedFile*`, `TestLinuxKonfigurationRechtepruefung`, `…FremderEigentuemer`,
  `…OrdnerFuerAndereSchreibbar`, `…SymlinkZiel`; fremder Eigentümer und root-Sticky nur als root, sonst Skip.
- D5: Runtime beim Start aus Docker SecurityOptions bzw. Podman host.security
  erkennen, unbekannt/zu alt → refused/runtime. Pair/Heartbeat melden das Merkmal
  in Vertrag 6 und 7. Nur Container-Pins erlauben rootful.
- D6: Linux-CLI verweigert UID 0 und Job-UID. Einzige Ausnahme ist `--version` ohne weitere
  Argumente. Vor jeder UID-, Konfigurations-, Zustands- oder Netzprüfung gibt der Läufer
  `main.version` auf stdout aus und endet mit 0 (`TestLinuxVersion`). Dieselbe Variable versorgt
  Pair und jeden Heartbeat. `linux-runner-release.yml` prüft alle drei Wege
  am gebauten Programm gegen die Tag-Version (`TestLinuxReleaseVersion`, #2076). systemd: eigener Nutzer,
  ProtectSystem=strict, NoNewPrivileges, keine Fähigkeiten. State/Journal 0700/0600,
  HMAC-SHA256 mit eigener 0600-Schlüsseldatei. Legacy-Windows-Adapter sind unter
  Linux gesperrt. Dieselben Bestandsdeckel einschließlich HMAC, Marker und Zähler.
  Persistente Sperre außerhalb des widerrufbaren Zustands, auch für `status`.
  Bei Belegung feste Diagnose. Laufzeitfehler nennen höchstens Variablennamen.
  Für podman-remote privates RuntimeDirectory per Drop-in bei ProtectHome=read-only
  (`TestLinuxDienstSperre`, `TestLinuxStartdiagnose`).
- K1: Werkzeuglose Zeitpläne starten ohne runs/start und ohne Lauf-Token;
  Ad-hoc folgt Claim → Bereitstellung → T4 → Start. T4 erfordert auch bei Zeitplänen Kernkontakt.
  Seit P3 (`eddb15110`) akzeptiert der Kern bei Sandbox-Pins
  `refused/state` und `limit/wall` ohne `mounted_secret_names`.
  Keine stille Klassenumdeutung; abgelehnte Ergebnisse verwirft der Läufer nach
  zehn 400-Antworten gezählt (Invariante 9) statt den Rückstau zu blockieren.

| Tragende Server-Invariante | Tests |
|---|---|
| Geschlossene Optionen, Limits, Digest | TestDockerArgumenteGolden, TestDockerVerboteneOptionen, TestContainerGrenzenAmExecutor, TestDigestVergleichNachPull, TestDockerCLIArgumenteOhneShell, TestDockerEigenenEntrypointUeberschreiben (echter Docker) |
| Token-tmpfs, kein Hostcredential/Socket | TestTokenNichtInInspect, TestJobLiestGeraetetokenNicht (echter Docker) |
| Cleanup, kein Wiederstart | TestVerwaisteContainerNachNeustart, TestAbbruchUndWandzeitKillRm, TestContainerFehlgeschlageneBereinigungSperrtNeustart, TestContainerCleanupWartetAufEntfernung, TestContainerHeartbeatAbbruchAmHTTPAdapter, TestContainerWiderrufStopptVorLoeschen, TestDockerAbbruchWandzeitUndNeustart (auch echter Docker) |
| Geheimnis-Schnittmenge, Symlink, kein Env | TestGeheimnisseNurDeklariertUndOhneSymlink, TestGeheimnisseNieAlsEnv, TestKeinGeheimnisMountBeiFehlgeschlagenemStart, TestDockerGeheimnisMountReadOnlyUndInspect (echter Docker) |
| Rootless und Mindestversion | TestRootlessErkennung, TestRuntimeFehltOderZuAlt |
| P4 Rohstrom und Vertragswechsel | TestStromAdapter, TestStromOpener, TestStromKeinFremddial, TestStromKeinRueckfallBeiAnderemFehler, TestStromStartMitAltemCache, TestStromBerichtNurSandboxV7, TestStromGolden, TestSandboxZweitePruefung |
| E1/Vertrag, beide Startwege, alte Bytes | TestVertrag2ManifestGolden, TestVertrag1GoldensUnveraendert, TestVertragJeGeraeteart, TestVertrag6AmHTTPAdapterUndBeideStartwege, TestVertrag6VerweigertFremdeArtUndGeheimnisfelder |
| Linux-Speicher, Rechte und Dienst | TestLinuxDateirechteJournalUndIntegritaet, TestLinuxPrivatePfadeVerweigernSymlinkUndFremdeRechte, TestLinuxDateiUndSperreAmAdapter, TestLinuxKonfigurationUndDienst |

Linux-CI setzt JNPT_DOCKER_REQUIRED=1: kein Skip ohne Docker. Lokale Prüfung
auch im Linux-Prüfcontainer mit Docker-Socket möglich, /tmp für Bind-Proben am
gleichen Hostpfad einbinden und Go-TMPDIR auf ein ausführbares Verzeichnis setzen.
probe/container_mutations.py mutiert neue Sperren mit kompilierenden roten Tests
und stellt jede Datei bytegenau wieder her. Nur exklusiv, keine parallelen Tests.

L1-Mutationen: `python probe/l1_mutations.py` nutzt den laufenden Container
`l1-test` mit Go 1.26.12, ohne parallele Tests. Jeder Mutant muss kompilieren
und am benannten Adaptertest rot werden; `finally` stellt die Bytes wieder her.
Windows-CI ergänzt `TestWindowsK8UhrmarkeDPAPINeustart` (DPAPI, ACL,
Neustart, Manipulation). Keine GUI-Probe für L1.
Upgrade-Regression: `TestTestgeraetUpgradeSynchronisiertVertrag4` und
`TestAlterCacheSperrtClaims` prüfen alten Cache, neuen Sync und die Claim-Sperre.
Kern-Restgrenzen: unbekannte abgelaufene Offline-Slots/Werkzeugläufe werden
vor dem Zählen abgewiesen, `result:null` ebenfalls (README). L5 lässt bei
`jnpt.ergebnis(None)` das Feld weg; Kern-Fix #1300 bleibt separat. Nicht durch
Klassenumdeutung umgehen; Kern bleibt außerhalb von L1/L5.
