# CLAUDE.md — `script-runner` (Beisteller: Skript-Läufer)

Für Agenten, die an diesem Ordner arbeiten. Die Anleitung für Betreiber steht
in `README.md` — hier steht, warum das Ding so aussieht, wie es aussieht.

## Verantwortung

Der Skript-Läufer führt **gepinnte Python-Skripte** aus einem Git-Repository
des Kunden oder freigegebenen Speicherpaketen aus, ausgelöst von einer KI
über JanuaPort. Er läuft als Beisteller
neben dem Gateway; das Gateway selbst führt nie Code aus (R1). Entstanden in
JanuaPort/januaport#928 (Paket P2). Verbindlich sind der **Draht-Vertrag**
(Fassung 6, `contract: 2` oder `3` mit Rückfall, ETL-Strom in JanuaPort/januaport#1215; Fassung 5 und Laufgrenzen in JanuaPort/januaport#1040; Grundlage Fassung 1 + 2
sowie Nachtrag 2a in JanuaPort/januaport#928; lokal `contract/README.md`) und das
Bedrohungsmodell von SEC (T1–T12, R1–R13, M1–M7, V1–V3); die Nummern in
Kommentaren und Tests verweisen darauf.

**Ein statisches Go-Binary, ein Image; Vermittler, Abholer, je Platz eine Sandbox, optional der Apphost und ein Init-Dienst** (Unterbefehle).
Die Plätze für gleichzeitige Läufe (ausgeliefert 8, 1 bis 1000, #2346) samt Invarianten: [doc/plaetze.md](doc/plaetze.md).

| Unterbefehl | Dienst | Verantwortung |
|---|---|---|
| `mediator` | `script-runner` | vermittler: MCP-Server für das Gateway (Weg A, `:8090` im internen Netz `jnpt_plugins`), reicht ab Vertragsfassung 3 den ETL-Rohstrom des Kerns stückweise an die Sandbox (#1215), prüft `runtime-key` (R13), liest `pins.json` und `desktop-pins.json`, Speicherbote und Leser von `speicher/state.json` (#1277 S4b), einzige Senke für Code (R6, M5), vergibt die Plätze, misst Wandzeit und Größen selbst (M2, M4), ruft innere Werkzeuge mit dem Lauf-Token (Weg B), `/healthz` auf `:8091`; Taktgeber für Zeitpläne (#1039 S1, liest `schedules.json`, löst über das Gateway aus) |
| `guard` | `script-runner-sandbox`, `-2` bis `-n` | Wächter: PID 1 der Sandbox, `PR_SET_DUMPABLE 0`, meldet `hello`, nimmt **genau einen** job, startet `python -I`, räumt den Prozessbaum ab (V1/V3), hält die Socket-Instanz 10,5 s (B1) |
| `fetcher` | `script-runner-fetcher` | abholer: prüft Git-Pins gegen den Standard-Zweig und holt Objekte per ssh in den Bare-Store, prüft `wanted/` und `repo_url` selbst (V2, M7); unabhängige Speicherprüfung alle 5 s (#1277 S4b) |
| `apphost` | `script-runner-apphost` | optionales Profil `apps`, Browser `:8080`, internes tls-ask-Relay `:8081`, ausschließlich `jnpt_apps`, nur RAM und eigener Schlüsselordner |
| `compose` | keiner (einmaliger Aufruf) | schreibt die vollständige Compose für n Plätze nach stdout ([doc/plaetze.md](doc/plaetze.md#erzeugte-compose-script-runner-compose)) |
| `init-libs` | `script-runner-init` | kurzlebiger Volume-Init als 65532, ohne Netz; legt `ready` (0755), `staging` (0700) und je Platz den Socket-Ordner an und beendet sich vor dem Sandbox-Start |

**Nicht hier, mit Absicht:** Katalogeintrag und Signatur (die liegt auf dem
Katalog), Host-Units/tmpfiles (P4b, Gateway-Repo — hier nur Beispiele unter
`deploy/`),
Pin-Speicher, Lauf-Token, Relay, Audit, `scan` (P1/P3, Gateway), Rezept (P5).
Zeitplan-Verwaltung, Fälligkeit, Eingabe und Identity eines Zeitplans
(#1039, Kern); hier nur der Taktgeber.
Kein pip und kein Paketindex-Download (Bibliotheken liegen als Wheels im Paket des Betreibers,
siehe „Python-Bibliotheken“), Skripte nur Python bis JanuaPort/januaport#1926; Rust nur im Wächter (#1923: `waechter-rs/`, Binary `jnpt-waechter`, im Image hinter dem Schalter `sandbox go|rs` mit Standard go; Wächter-Vertrag samt Schalter und Messwerten: [contract/waechter.md](contract/waechter.md)), keine Netzfreigabe je Skript, kein
Webhook, keine GUI. Der Git-Anbieter wird ausschließlich mit `ls-remote`
und `fetch` gelesen.

## Gemeinsamer Laufkern (#2065)

Pin und Probe münden nach der Freigabe in `Mediator.run`. Der Vermittler
setzt die Laufgrenzen und übergibt nach dem Job den Unix-Kanal an
[`laufkern.Run`](../laufkern/CLAUDE.md). Der Gateway-Client hält das Lauf-Token.
Der Vermittler prüft `hello` mit demselben Decoder wie die Laufschleife.
Die Aufteilung, die Rahmenprüfung und die Abbruchregeln stehen im Modulvertrag
des Laufkerns. `TestProfilJNPT` vergleicht das eingebettete Profil mit der
lokalen Datei per SHA-256.

Der Vermittler pinnt das Modul in `go.mod` per Pseudo-Version (A8).
Der Build-Kontext enthält nur `script-runner`. Ein lokales `replace` bleibt
außerhalb der Versionsverwaltung.

## Kanal stdio (#2065)

`guard --kanal stdio` und `sandbox go --kanal stdio` wählen den einmaligen
Go-Lauf ohne Pool. fd 0 und 1 gehören dem Wächter. Nach `hello` nimmt er
einen Inline-Job an. Das Kind bekommt eigene Pipes und fd 3. stderr geht nach
`/dev/null`. stdout teilt das begrenzte Log mit `januaport.log`. EOF bricht mit SIGKILL und
`sandbox_lost` ab. Regulär endet der Prozess nach `exited` und Bereinigung.
[Vertrag und Tests](contract/waechter.md#kanal-stdio-2065) beschreiben die
Abweichungen vom Socket-Betrieb. Die Angaben zu Weg C und Mindestlebenszeit
des Pools beziehen sich auf den Socket-Betrieb.

## Aufbau: Datei → Verantwortung

| Pfad | Inhalt |
|---|---|
| `main.go` | Unterbefehle, feste Orte im Container |
| `internal/contract/contract.go`, `internal/contract/limits.go`, `internal/contract/core.go` | Draht-Vertrag: Namen, Ende-Klassen, feste Sätze, `tools/list`, Header-Prüfung; `core.go`: Rückfall auf Fassung 2 nach Kern-Version (`ForCoreVersion`, `MinCoreVersion`) |
| [laufkern](../laufkern/CLAUDE.md) | Gemeinsame Laufschleife, Weg C, Werkzeugprüfung, Logpuffer und ETL-Sitzung. Hier bleiben Unix-Socket, Jobübergabe, Weg B und ETL-Adapter. |
| `internal/gitref/gitref.go`, `internal/gitref/desktop.go` | Allowlist-Prüfer: Commit (40/64 Hex), ssh-URL (M7), Pin-Pfad, Pin-Name |
| `internal/pins/pins.go`, `internal/pins/desktop.go` | Leser für `pins.json` (Nachtrag 2a) und separate `desktop-pins.json` (#1165 D2b) |
| `internal/schedules/schedules.go` | Leser für `schedules.json` (#1039): streng, fail-closed, höchstens 1000 (#2371), Cron wie der Kern (`robfig/cron/v3`), `time/tzdata`, Sommerzeit-Lücken |
| `internal/ticker/ticker.go` | Taktgeber (#1039 S1): reine Logik — fällige Termine, Merker, `missed`/`skipped_busy`, gespiegelte Pausen, `_meta.schedules` |
| `internal/manifest/manifest.go`, `internal/manifest/desktop.go` | Leser für `jnpt-script.yaml` und `jnpt-desktop.yaml` |
| `internal/store/store.go`, `internal/store/wheels.go`, `internal/store/desktop.go` | Senke: Tree-Walk mit Hash-Nachrechnung jedes Objekts (M5); `LoadSkippingWheels`, `ListWheels`, `CopyBlob` für lokale Wheels (#1041), `DesktopPackage` für Desktop-Pakete (#1165) |
| [laufkern/libs](../laufkern/CLAUDE.md#python-bibliotheken-2066-p1a) | Bibliothekskern. `internal/mediator/libs.go` verbindet ihn mit Pins und Git-Store. |
| `internal/mediator/mediator.go`, `internal/mediator/run.go`, `internal/mediator/sandbox.go` | vermittler: MCP, Auth, Pins, Halter je Platz (V1), Lauf, Weg B |
| `internal/mediator/plaetze.go` | Platzvergabe, Zählung bis zur Auslieferung, Zustand je Platz, Speicherschutz, ein Skript nicht neben sich ([doc/plaetze.md](doc/plaetze.md)) |
| `internal/mediator/schleuse.go` | Ausgabe-Schleuse: große Ergebnisse nacheinander, Schreibfrist je Antwort, keine Stapel-Anfragen (#2321) |
| `internal/mediator/etl.go` | ETL-Rohstrom (#1215): Opener je Lauf, einziger HTTP-Client für `/api/etl/stream` und `/healthz` des Kerns, Versionsabfrage mit Rückfall |
| `internal/guard/guard.go`, `internal/guard/guard_linux.go`, `internal/guard/guard_other.go`, `internal/guard/stdio_linux.go`, `sandbox.go` | Wächter (`guard_linux.go`; anderswo nur ein Platzhalter); `sandbox.go` wählt per Schalter `sandbox go|rs` den Go- oder den Rust-Wächter (`waechter-rs/`) |
| `internal/fetcher/fetcher.go`, `internal/fetcher/storage.go` | abholer |
| `internal/apphost/apphost.go`, `internal/apphost/package.go`, `internal/apphost/network.go` | Browser-Listener, tls-ask-Relay, verifizierte statische Apps und Browser-Anmeldung; eigener Gatewayadapter ohne Proxy-Umgebung oder Redirects |
| `internal/apphost/secretrules.go`, `contract/golden/app_geheimnisregeln.json` | Benannte Geheimnisregeln des Apphost mit Wortgrenze und Mindestlängen, `RejectedError{Datei, Regel}`; Golden-Vektoren, die der Kern bytegleich übernimmt (#1942) |
| `internal/gitobjects/copied_contract.go`, `internal/gitobjects/package.go`, `internal/gitobjects/objects.go` | geprüfte Kopie des Paketvertrags: SHA-256, sortierte Objekte, vollständiger Baum ohne Git-Aufruf, Ordnerlisten höchstens 4 MiB (#2179) |
| `internal/storagepins/pins.go`, `internal/storagepins/state.go`, `internal/storagepins/reader.go`, `internal/storagepins/io_linux.go`, `internal/storagepins/io_other.go` | signierte Speicherliste, gehärteter Dateiadapter, atomarer Höchststand und Speicherfreigaben |
| `internal/hygiene/hygiene.go` | Prüft Compose-Dienste, Netze, Mounts und Schlüsselgrenzen; zur Laufzeit Selbstprüfung des Generators. |
| `compose.go`, `internal/compose/compose.go`, `internal/contract/plaetze.go` | Unterbefehl `compose`: Vorlage ist die eingebettete `docker-compose.yml`, `auto` aus `/proc`; `MaxPlaetze`, `Speicherstufe` (#2378: feste Liste 512/1024/2048 MiB; `--speicher-je-platz`, `JNPT_SCRIPT_RUNNER_SPEICHER_JE_PLATZ` nur bei Abweichung, Hygiene prüft exakt, ohne Angabe byte-gleich) |
| `sandbox/bootstrap.py` | Python-Seite: Modul `januaport` (`call`, `log`, `objekt_lesen`, `ObjektFehler`, `etl_stream`, `StreamEnded`, `StreamRefused`), Fehlermeldung ohne Text, `sys.path.append` der Bibliotheken (#1041) |
| `sandbox/test_etl_sdk.py`, `sandbox/sdk_test.go` | Tests des Python-SDK (Standardbibliothek, Fake-Kanal); `sdk_test.go` startet sie, ohne Python übersprungen |
| `seccomp/jnpt-sandbox-seccomp.json`, `seccomp/moby-default.json`, `seccomp/derive.py` | Profil, Quelle (moby) und Herleitung `derive.py` |
| `contract/golden/tools_list_schedules.json`, `contract/golden/script-runner-schedules.golden.json` | Referenzieren Werkzeuglisten-Metadaten und den Zeitplanvertrag mit dem Gateway. |
| `probe/etl_test.go` | Docker-Sonde ETL-Strom (#1215): echter Wächter und Python-SDK gegen einen Stub-Kern |
| `probe/probe_test.go`, `probe/libs_test.go`, `probe/measure-libs.sh`, `probe/run.sh`, `probe/runner.Dockerfile` | Docker-Sonden (Build-Tag `docker`), Test-Überlagerung, SSH-Git-Anbieter; `measure-libs.sh` (Messung P0), Sonden `numpy_ok`, `libs_readonly`, `libs_tampered`, `no_pip` (#1041) |
| `deploy/jnpt-plugins-script-runner.conf.example`, `deploy/script-runner.conf.example`, `deploy/.env.example`, `deploy/daemon.json.example` | Beispiele: tmpfiles-Zeilen, Host-Deskriptor (echtes `IMAGE_REPO`, runtime-key in `REQUIRE`), `.env.example`, `daemon.json.example` |
| `internal/mediator/pins.go` | Gleicht Pin-Dateien, Abholfreigaben, Manifestprüfung und Zustands-Caches ab. |
| `internal/mediator/desktop.go` | Liefert Desktop-Metadaten und prüft Paketabrufe über `authorizedDesktop` gegen Commit und Pfad aktueller Desktop-Pins. |
| `internal/mediator/libs.go` | Verbindet Pin-Prüfung und Lauf mit Bibliotheksvorbereitung und Cache-Pflege. |
| `internal/huelle/huelle.go`, `internal/store/paket.go`, `contract/golden/paket-huelle/` | Geteilte Bibliothekspakete (#2224): Hülle `JNPTPKG2` streng öffnen, Paketordner lesen, Golden. Details und Invarianten: [doc/bibliothekspakete.md](doc/bibliothekspakete.md). |
| `internal/mediator/storage.go`, `internal/store/storage.go` | Binden Speicherpins an Freigabeprüfung und Paket-Senke an. |
| `internal/mediator/storage_fetch.go` | Holt Speicherlisten und Pakete vom Gateway in die Inbox; `fetchProbePackage` holt das Probe-Paket mit dem Lauf-Token nur in den Speicher (#1839). |
| `internal/mediator/probe.go`, `internal/probegrant/probegrant.go` | Probelauf (#1839): Zweig vor `findPin` für `probe_`, Prüfung und Bindungen der Probe-Freigabe, Einmal-Liste im RAM (Abschnitt „Probelauf“). |
| `contract/golden/probe_grant*.json`, `probe/probe_grant_test.go` | Golden-Vektoren der Probe-Freigabe (gelten für Kern und Plugin gleich, öffentlicher Testschlüssel) und Docker-Sonde des Schlüsselorts. |
| `internal/mediator/schedules.go` | Verbindet Zeitplandatei, bereite Pins und Gateway-Auslösung mit dem Taktgeber. |

## Draht-Vertrag (Kurzfassung, maßgeblich ist das Ticket)

- **Weg A** Gateway → vermittler: `POST http://script-runner:8090/mcp`,
  `Authorization: Bearer <runtime-key>`. MCP stateless, JSON-Antworten.
  `tools/list` und `tools/call` beantwortet eine Receiving-Middleware selbst
  (die Werkzeuge hängen an den Pins, nicht an einer festen Registrierung).
- **`tools/list`:** je lokalem `ready`-Skript-Pin ein Werkzeug (Name = Pin-Name,
  `_meta["januaport.ai/script"]`), auf dem Ergebnis
  `_meta["januaport.ai/runner"]` mit `contract: 2` (oder `3`, siehe „ETL-Rohstrom und Vertragsfassung 3“), `max_wall_s`, `isolation` und **allen**
  lokalen Pins samt Zustand. Ist `isolation` `invalid`, erscheint kein Werkzeug und
  jeder sonst bereite lokale Pin als `pending` (§5). Desktop-Pins stehen
  separat in `desktop_pins`, unabhängig von dieser Sandbox-Isolation.
  Mit Zeitplänen trägt `_meta["januaport.ai/runner"]` zusätzlich `schedules`
  (#1039, siehe „Taktgeber“); ohne Zeitpläne fehlt der Schlüssel.
- **`tools/call`:** Header `X-Jnpt-Run-Token` (`jnptrun_` + 43 base64url),
  `X-Jnpt-Run-Id` (UUIDv4), `X-Jnpt-Pin-Commit`, zusätzlich optional
  `X-Jnpt-Run-Limits: wall_s=<s>;output_bytes=<n>;tool_calls=<n>`.
  Genau diese Reihenfolge, drei positive ASCII-Dezimalzahlen, keine Leerzeichen
  oder mehrfachen Kopfzeilen; Überlauf wird abgewiesen. Fehlen Token oder ID
  oder sind vorhandene Lauf-Header falsch geformt → JSON-RPC-Fehler
  (Protokollverstoß), vor Lauf und Platzvergabe, fester Satz ohne Headerwert.
  Alles Fachliche als
  `CallToolResult` mit `_meta["januaport.ai/run"]` und festem Satz. Reihenfolge
  der Ablehnungen: `refused/pin` → `refused/commit` → `refused/state` →
  `refused/input` → `busy`.
  Bei einem normalen Skript-Lauf vergleicht `internal/mediator/run.go` (`callTool`)
  den übermittelten `X-Jnpt-Pin-Commit` mit dem Commit des über den Werkzeugnamen
  gefundenen Pins; ein Aufrufer-Pfad ist nicht Teil dieses Lauf-Headers.
  Der auszuführende Pfad stammt aus der lokalen Pin-Liste (`pins.go`, `loadTree`
  in `libs.go`); das gilt auch für den Speicherpin-Weg über `pinSource`.
  Commit **und** angefragter Pfad werden bei Desktop-Paketabrufen in
  `internal/mediator/desktop.go` (`authorizedDesktop`) gegen aktuelle Desktop-Pins
  geprüft, vor und nach dem Tree-Walk. Die Paketprüfung des Apphosts ist ein
  eigener Weg: `internal/apphost/package.go` bindet an Commit und `apps/<app>`.
- **Weg B:** eine MCP-Sitzung je Lauf an `JNPT_GATEWAY_URL/mcp` mit
  `Authorization: Bearer <Lauf-Token>`. Das Token verlässt den vermittler nie
  Richtung Sandbox. Der Client (`newGatewayHTTPClient`, #1538) nutzt einen
  eigenen Transport mit `Proxy: nil` und lehnt jede Umleitung ab
  (`CheckRedirect` gibt `errGatewayRedirect` zurück): Das Token geht an genau
  die eine Gateway-Adresse. Dasselbe `Proxy: nil` (`directTransport`) gilt für
  Taktgeber und Speicherboten.
- **Weg C** (plugin-intern): Unix-Socket `/run/script-runner/sandbox.sock`, je Platz ein eigener Ordner.
  Wächter → vermittler: `hello{instance,isolation,seccomp}`,
  `tool_call{id,name,arguments}`, `output{data}`, `log{data}`,
  `exited{code,signal?,error_type?,error_at?}`. `hello` trägt seit Fassung 3
  `profile` (`jnpt`|`other`, Golden `contract/golden/frame_hello.json`). vermittler → Wächter:
  `job{files:[{path,data_b64}],entry,input,libs?}`, `tool_result{id,result}`.
  Ab Fassung 3 (#1215): Sandbox → vermittler `etl_open{id,integration,query_id,params?}`
  (höchstens 64 KiB), `etl_next{id,close?}`; vermittler → Sandbox `etl_chunk{id,data_b64}`
  (roh höchstens 256 KiB), `etl_end{id,status,code?,retry_after_s?}`. Der Wächter reicht sie nur
  in dieser Richtung durch (Pull: auf jedes `etl_next` genau eine Antwort).
  Für die optionale Erweiterung siehe [Objekt lesen](#objekt-lesen-2067-p4a).
  `libs` (#1041) ist der Lock-Hash (64 Hex) und fehlt ohne Bibliotheken; der
  job ist dann byte-gleich zu vorher.
- **Weg D** (plugin-intern): Volume `/var/lib/script-runner` mit `wanted/<sha>`
  und `repo_url` (schreibt der vermittler), `store.git`, `store.url`,
  `approved/<sha>` (Inhalt: geprüfte Repository-URL), `failed/<sha>` (Inhalt:
  Grund-Code), `known_hosts` (schreibt der abholer). Marken werden atomar ersetzt;
  Fehler haben Vorrang vor Freigaben. Alte leere Fehler-Marken bleiben
  `fetch_failed`; alte Store-Objekte ohne Freigabe bleiben bis zur Prüfung `pending`.
  Der vermittler veröffentlicht `repo_url` atomar, bevor er neue
  `wanted/<sha>`-Dateien anlegt. Scheitert das Schreiben oder Umbenennen der
  URL, legt dieser Abgleich keine neuen Wunschdateien an. Der abholer kann
  bereits auf die erste sichtbare Wunschdatei reagieren; eine noch leere
  oder alte URL würde sonst die Prüfung vor jedem Git-Aufruf scheitern lassen
  (#1085, `TestWantedWaitsForRepositoryURLPublication`).
- **LEAD Delta v2 / SEC L3 (#1083):** Ein Pin außerhalb der Abstammung des
  Remote-Standard-Zweigs meldet `invalid/not_on_default_branch`.
  Auflösungs-, Fetch- und Git-Prüffehler melden bei noch nicht freigegebenen
  Commits `invalid/fetch_failed`. Freigaben für dieselbe `repo_url` bleiben
  bei einem Ausfall erhalten, mit einer Warnung ohne URL oder Fehlertext.
  Nur ein negativer Vorfahren-Befund (Exit 1) widerruft die Zweigfreigabe;
  andere Git-Prüffehler liefern keine neue Erkenntnis. Ein Wechsel der
  `repo_url` leert die Freigaben weiterhin.
  Die Zweigprüfung änderte die Vertragskennung damals nicht; aktuell gilt
  Fassung 5 mit Kennung 2. Der Grund-Wert
  `not_on_default_branch` kam hinzu (`ReasonNotOnDefaultBranch`). Das Gateway
  reicht Gründe als Text durch und hat keine geschlossene Liste.
- **Platz im Git-Speicher (#2166, `internal/fetcher/space.go`):** Der Store hat
  keine Refs, jeder neue Kopf kommt mit ganzer Historie als weiteres Pack.
  Invarianten:
  - Der abholer ist der **einzige, serielle Schreiber** in `store.git`; der
    vermittler liest gleichzeitig. Deshalb nie den Ordner tauschen.
  - Ein Abbruch beendet die Prozessgruppe von git (ssh, index-pack),
    `WaitDelay` 5 s. Reste (`tmp_*`, `incoming-*`) fallen vor jedem Fetch und
    nach jedem gescheiterten.
  - Grenze `JNPT_SCRIPT_RUNNER_STORE_MAX_MB` (64..1048576, Standard 4096),
    geprüft jede Sekunde und nach dem Fetch. Darüber wird alles zurückgenommen,
    was dieser Versuch schrieb, einmal neu gepackt und genau einmal neu geholt.
    Danach `failed/<sha>` = `repo_too_large` (`ReasonRepoTooLarge`, der
    vermittler reicht ihn durch), bestehende Freigaben bleiben, und derselbe
    Kopf wird `RetryAfter` lang nicht geholt (Zustand im Speicher).
  - Neupacken ohne Netz (`pack-objects --revs --window=0 --threads=1`): letzter
    Kopf plus vorhandene `wanted/`-Commits. Alte Packs und lose Objekte fallen
    erst, wenn das neue Pack liegt; `.idx` zuerst. Beantwortet git die Frage
    nach den vorhandenen Commits nicht (Abbruch, Signal), fällt nichts.
  - Auslöser: Grenze erreicht oder mindestens 8 Packs nach einem Durchlauf; ein
    gescheitertes Neupacken wartet beim zweiten Auslöser `RetryAfter`.
  - `wanted/` enthält alle gültigen Skript- und Desktop-Pins, auch längst
    geladene (`mediator.refresh`). Was nicht darin steht und nicht am Kopf
    hängt, fällt beim Neupacken; kehrt ein solcher Pin zurück, holt ihn der
    nächste Durchlauf neu.

### Laufgrenzen und Kompatibilität (#1040 P3 / Schritt L)

Ohne Grenz-Header bleiben die Altgrenzen **25 s / 1 MiB / 50 Aufrufe**.
Mit Header gilt je Wert `min(Vorgabe, technische Decke)`; die Decken sind
**24 h / 16 MiB / 10 000** (`contract.MaxWallS`, `MaxOutputBytes`,
`MaxToolCalls`). SEC L8: Tests prüfen sie als Literale 86400 / 16777216 / 10000.
Eingabe weiterhin höchstens 256 KiB. Ausgabe und Werkzeugaufrufe misst der
vermittler selbst je Lauf; die festen Sätze nennen die Grenze dieses Laufs.

**SEC L6 / Schritt L:** Die eigene 25-s-Kappe entfällt. Wandzeit ist
`min(wall_s, manifest.timeout_s)`, wenn das Manifest den Vorschlag enthält;
ohne Vorschlag entscheidet der Header. Beide liegen unter der technischen
24-h-Decke. `manifest.Parse` setzt bei fehlendem `timeout_s` den
Metadaten-Ersatzwert `contract.DefaultWallS` (25 s); `HasTimeout` unterscheidet
ihn von einer ausdrücklich gesetzten Manifestgrenze. Nur diese begrenzt den
Lauf zusätzlich zur Kopfzeile und `JNPT_SCRIPT_RUNNER_MAX_WALL_S`.
Ohne `timeout_s` meldet der Läufer 25 s und `timeout_default: true`
(JanuaPort/januaport#2378, `ScriptMeta.TimeoutDefault` = `!HasTimeout`). Daran erkennt das Gateway, dass niemand
gewählt hat; eine gesetzte 25 trägt das Feld nicht. Längere Läufe im Chat wählt der Aufrufer mit
`start_script_run(wall_s=…)`. Der direkte Aufruf behandelt
das Werkzeug-Metadatum als ausdrückliche Wahl; die technische Decke als
Ersatzwert würde daher an Freigabe oder Anlagenobergrenze scheitern.
Das optionale Feld akzeptiert ausschließlich ganze Sekunden in 1..86400;
Null, negative Werte, Überdecke und andere YAML-Typen sind `manifest_invalid`.
Desktop-Manifeste behalten ihr Pflichtfeld (gemeinsame Bereichsprüfung).

`JNPT_SCRIPT_RUNNER_MAX_WALL_S` konfiguriert die zusätzlich selbst eingehaltene
Decke (1..86400, Standard 86400). Ungültige Werte verhindern den Start mit
festem Fehler ohne Wert. `tools/list` meldet sie auf Ergebnisebene als
`_meta["januaport.ai/runner"].max_wall_s`, auch ohne Pins/bei ungültiger Isolation.
Die Kennung blieb damals 2: additives Meldefeld, unveränderter Header-Vertrag;
eine neue Kennung würde der Kern sperren. Seit Fassung 6 (#1215) meldet der Läufer 3 **nur**, wenn der
Kern sie zulässt (Rückfallregel, „ETL-Rohstrom und Vertragsfassung 3“), sonst weiter 2. Der Kern liest die Meldung beim
Abgleich (`cmd/jnpt/script_runtime.go`, `parseRunnerMeta` in
`script_contract.go`) und glaubt ihr nur nach unten.
**Wirkung erst mit JanuaPort-Schritt F, bis dahin bleibt der Kern-Riegel bei 25 s.**
Die Freigabe braucht beide Schlüssel; die gehärtete Compose (#1069) erhält
den entfernten Internet-Ausgang.

Belege für L: `TestRunLimitsWallSelectionAtAdapter` (injizierter Lauf-Timer,
HTTP/MCP und echte Git-Senke), `TestRunLimitsInvalidManifestTimeoutAtAdapter`,
`TestMaxWallReportAtAdapter`, `TestToolsListWireMatchesGolden`
(`tools_list_wall.json`), `TestInvalidMaxWallConfig`,
`TestMediatorRejectsInvalidMaxWallEnv`. Vorhandene Goldens bleiben unverändert.

**Benannte Kompatibilitätsgrenze:** Ein Läufer mit `contract: 2` braucht ein
Gateway ab **0.77.0**. Ein älteres Gateway sperrt den Läufer ganz
(„andere Vertragsfassung“). **Update-Reihenfolge: erst das Gateway, dann der Läufer.**
Fassung 3 (ETL-Strom, #1215) meldet der Läufer nur an einem Kern ab **0.100.0**
(`contract.MinCoreVersion`, Rückfall auf 2 bei älterem oder unlesbarem Kern, E4); die
Update-Reihenfolge ist für den Strom Empfehlung statt Pflicht.

Belege: `TestParseRunLimits`, `TestRunHeadersGoldenV1AndV2`,
`TestRunnerContractTwoLiteral`, die `TestRunLimits*AtAdapter` sowie
`TestMalformedRunLimitsAtAdapterDoNotStartOrOccupySlot`.

## Manifest `jnpt-script.yaml` (Vertrag §10: P2 legt die Felder fest)

| Feld | Pflicht | Regel |
|---|---|---|
| `name` | ja | gleich dem Pin-Namen aus `pins.json` (`[a-z0-9_]{1,48}`) |
| `description` | ja | 1–1024 Zeichen; die KI wählt danach aus |
| `entry` | ja | relativer Pfad zu einer `.py`-Datei im Pin-Ordner |
| `input_schema` | ja | JSON-Schema als YAML, `type: object`, als JSON ausgebbar (JanuaPort/januaport#2165): kein `.nan`/`.inf`, keine Schlüssel wie `true`, `null` oder Kommazahlen, Verschachtelung auch innerhalb der Werkzeugliste in der Grenze des JSON-Schreibers; sonst `manifest_invalid`. Ganze Zahlen und Datumswerte als Schlüssel bleiben erlaubt (Ausgabe als Text), anders als beim Desktop-Manifest |
| `tools` | ja (darf leer sein) | qualifizierte Werkzeugnamen `^[a-z][a-z0-9_-]{0,127}$`, keine Dopplung, nie `etl_objekt_url` (auch mit Bindestrichen), `script_*`/`admin_*` (Vertrag F4: das Gateway registriert `script_<name>`); Basis-Werkzeuge (`catalog`, `memory_*` …) sind zulässig und müssen deklariert sein |
| `timeout_s` | nein | Vorschlag in 1–86400 ganzen Sekunden; fehlt er, entscheidet die Kopfzeile (ohne Kopfzeile 25 s) |
| `title`, `use_case` | nein (JanuaPort/januaport#1826, #1661) | Text; Beschreibung für den Kern (Skript-Verlauf, Use Case). Der Läufer nimmt sie an und verwirft sie: keine Wirkung auf Lauf, Pinprüfung, `tools/list` oder Draht. Ab script-runner 1.1.0; ein älterer Läufer weist sie als unbekannt ab (`manifest_invalid`). Nur `jnpt-script.yaml`: `jnpt-desktop.yaml` (`ParseDesktop`) bleibt ohne diese Felder streng |
| `requirements` | nein (#1041, #2224) | `requirements.lock` (der Pin-Ordner bringt dann Lock und `wheels/*.whl` mit, siehe „Python-Bibliotheken“) oder ein Paketverweis `pakete/<name>/<nummer>/requirements.lock` ([geteilte Pakete](doc/bibliothekspakete.md)). Ein anderer Inhalt (auch leer, `null`, Liste) ist `manifest_invalid`; ohne das Feld verhält sich der Pin byte-gleich wie bisher. Ein alter Läufer weist das Feld als unbekannt ab (`manifest_invalid`), also fail-closed |

Unbekannte Felder machen das Manifest ungültig (`manifest_invalid`). Ob ein
deklariertes Werkzeug existiert, prüft nur das Gateway (§2c); der vermittler
prüft die Form (`tool_not_qualified`) und lässt im Lauf nur deklarierte
Werkzeuge durch (M1, zweite Linie).

**Python-Seite:** Eingabe als JSON auf stdin und als `januaport.input`,
Ausgabe auf stdout, Werkzeuge per `januaport.call(name, arguments)` → dict
(`CallToolResult`), `januaport.ToolError` bei `isError`. `sys.path` = Pin-Ordner
und `vendor/` darin (reines Python, R12), dazu — mit `requirements` — hinten
angehängt `/libs/<lockhash>` (Wheels, auch native; nur lesend; mit Paketverweis
stammen sie aus dem Paketordner desselben Commits).

## Speicherpins (#1277 S4b)

Bote, Abholer und Senke binden die Speicherquelle an `tools/list` und die
Ausführung an. Der Git-Weg samt
`pins.json`, `desktop-pins.json`, `wanted/`, `approved/`, `failed/`, `repo_url`
und `store.git` bleibt unverändert; `initStore` lässt `speicher/` unberührt.
Desktop-/Geräte-/Testpins und Vertragskennung 2 ändern sich nicht (Stand der Speicherpins; die Kennung 3 aus #1215 ist unabhängig davon).

Unter `/var/lib/script-runner/speicher/` liest der Abholer `inbox/list.json`
(höchstens 1 MiB) und `inbox/pkg/<name>-<commit>.pkg` (128 MiB je Paket,
1 GiB Lesebudget je Durchlauf). Er schreibt nie in die Inbox. Seine eigene
Goroutine läuft alle 5 s, unabhängig von Git-`Once`. Kein Runtime-Key, kein
Gateway- oder sonstiger Netzaufruf ist Teil dieses Pfads. `runner-pins.pub`
kommt ausschließlich aus dem vorhandenen nur lesend eingehängten
`/run/jnpt/plugins/script-runner-git/`, wird je Durchlauf neu gelesen und
verlangt Standard-Base64 für genau 32 Byte plus ein LF. RFC-8032-Testschlüssel,
Kern-Golden-Testschlüssel und Punkte kleiner Ordnung werden abgewiesen.

Fehlt `inbox/list.json` (auch bei fehlendem Inbox-Ordner), gilt für das Log
„keine Speicherpins“: einmal INFO `storage_list_missing` beim ersten Fehlen,
danach genau einmal INFO je Wechsel (`storage_list_present` bei Rückkehr).
Unverändert fehlend erzeugt kein WARN; Freigaben werden weiterhin sofort
fail-closed entzogen. Signatur-, Hash- und Lesefehler einschließlich defekter
Symlinks warnen außerhalb der Sperre in jedem Durchlauf mit `storage_fetch_failed`. Die zusätzliche
Lstat-Abfrage wählt ausschließlich das Log-Level, niemals eine Freigabe.

Freigabe verlangt Schlüssel, frische signierte Liste und passenden Pakethash.
Die Liste prüft Zweck `skriptlaeufer-pins.v1`, exakte Feldschreibweise und
Pflichtfelder, Signatur, sortierte eindeutige Pins mit SHA-256-Commit und
`seq >= highest_seq`. Gleiche Sequenz darf nur mit gleichem oder neuerem
`issued_at` verlängern. Die Frist ist konstant 10 Minuten, die Zukunftstoleranz
2 Minuten. Eine unveränderte Pinmenge kann durch frisches `issued_at` weiterleben;
ein Replay derselben Liste verlängert nichts. Transportfehler werden nicht
zu Freigaben. Mit Paketverweis ist das Speicherbündel eine Hülle aus Skript- und
Paketordner ([doc/bibliothekspakete.md](doc/bibliothekspakete.md)). Paketstruktur und Hashfehler sind `invalid/hash_mismatch`,
Liste/Schlüssel/Transport `invalid/fetch_failed`; bis zur Senkenprüfung gilt
für freigegebene neue Pins `pending`, niemals allein deshalb `ready`.

`state.json` enthält `{version:1,key_fpr,highest_seq,accepted:{manifest,sig},
approved:[{name,commit,path,package_sha256}],failed:[{index,state,reason}]}`.
`accepted` ist bei Rücksetzung `null`, beide Listen sind dann leer (bei Fehlern
mit festem Fehlercode). Fehlerindex -1 gilt für den gesamten Abgleich, sonst
für den Index in `accepted.manifest.pins`. Sequenz, Liste und Freigaben werden
zusammen per zufälliger Temp-Datei mit `O_CREATE|O_EXCL`, Datei-fsync, Rename
und Ordner-fsync veröffentlicht. `package_sha256` ist der selbst berechnete
Hash der geprüften Paketbytes; die Senke prüft ihn vor jeder Codeübergabe nach.
Die Frist kommt ausschließlich aus `accepted.manifest.issued_at` im selben
Zustand (`State.Fresh`), nie aus einem separaten Fristfeld. Fehlt der Schlüssel,
bleiben `key_fpr`, `highest_seq` und `accepted` stehen, `approved` ist leer und
`failed` trägt Index -1.

**B2/H3:** Ist `highest_seq` beim Laden oder Rücksetzen 0, beginnt die Sperre
mit der eigenen Uhr (`time.Now`) ab Prozessstart bzw. Rücksetzung. Erst
`now > Start + 10 min + 2 min` öffnet sie; Gleichheit bleibt gesperrt.
Dies gilt bei fehlender/kaputter Datei, Schlüsselwechsel und jedem Neustart
während der Sperre. Zeitwerte aus dem Volume setzen die Sperruhr nie.
Bei kaputtem Zustand wird `storage_state_reset` geloggt, bei Schlüsselwechsel
`storage_key_changed`; alle Freigaben entfallen und der Höchststand wird 0.
Fehlender Schlüssel und Schlüsselwechsel schreiben `approved:[]` sofort im
selben Durchlauf, auch bei A → B → A. Die Sperre entscheidet nur in
`Journal.Check` (und damit in `Publish`). Solange sie läuft, steht **einmal je
Beginn** `storage_quarantine` (WARN) im Log, statt je Takt
`storage_fetch_failed` (SEC A3, reine Anzeige; `Fail()` läuft weiter).

**Fehlender Schlüssel (#2109, SEC A1/A2):** Er entzieht sofort jedes Recht,
verwirft aber weder Höchststand noch angenommene Liste und setzt die Sperruhr
nicht neu; `storage_key_missing` steht einmal je Wechsel im Log. Kommt ein
Schlüssel zurück, muss der Zustand **im Speicher** bei jeder Rückkehr den
Fingerabdruck **und** `validState` gegen den echten Schlüssel bestehen (Signatur
und Sequenz der angenommenen Liste). Sonst wird zurückgesetzt und neu gesperrt.
Die Neuprüfung ist tragend: Ohne Schlüssel lässt `validState` beim Laden jeden
Zustand mit 64-stelligem Fingerabdruck ohne Signaturprüfung durch. Eine
Freigabe entsteht auch danach nur aus einer frischen signierten Liste der Inbox
mit `seq >= highest_seq`; die gespeicherte Liste erteilt keine. Damit hängt der
Speicherweg nicht mehr an der Startreihenfolge von Gateway und Läufer.
**Bekannte Grenze:** Wer das Volume zurückdreht, kann Entzogenes höchstens bis
zum Fristende der alten Liste weiterlaufen lassen (10 + 2 Minuten); das geht bei
vorhandenem Schlüssel auch mit einem Neustart.

**B1:** Inbox und Zustand sind feindliche Eingaben. Der Dateiadapter öffnet
jede Datei und alle Verzeichniskomponenten ohne Linkverfolgung (`O_NOFOLLOW`),
verlangt per fstat reguläre Dateien und liest mit `LimitReader(N+1)`.
Überlauf wird verworfen; ein vorhandener Temp-Name wird nie beschrieben.
Ungeprüfte Inbox-Bytes, Bodies, URLs und Schlüssel gelangen weder in Zustand
noch Log. Nur verifizierte kanonische Listenmetadaten, selbst berechnete
Pakethashes und feste Fehlercodes werden gespeichert. Logs tragen feste Codes.
Die Prüfung schützt gegen Transport und Fehler im Vermittler, nicht gegen
seine Kompromittierung. Zugesagt ist nur, dass der Vermittler über den Abholer
weder an den Deploy-Key noch an den Ausgang kommt.

**B3:** Host-Mounts auf die Schlüsselordner, deren Eltern oder einzelne
Schlüsseldateien werden anhand von Pfadkomponenten gesperrt: Deploy-Key und
`runner-pins.pub` ausschließlich beim Abholer, Runtime-Key ausschließlich
beim Vermittler. **Keine Ausnahme (#2110):** Aus dem Ordner des Deploy-Keys
bekommt der Vermittler nichts, auch keine einzelne Datei; sein Probe-Schlüssel
liegt im eigenen Ordner (Abschnitt „Probelauf“). Auch `/run/jnpt/plugins:/p:ro` im Vermittler und `/run/jnpt:/p`
in der Sandbox sind Befunde. Ähnlich benannte Nachbarpfade sind keine Eltern.
**H6:** Nicht sicher auflösbare Bind-Quellen gelten für jeden nicht berechtigten
Dienst als möglicher Zugriff auf den jeweiligen Schlüsselordner. Dazu zählen
Elternkomponenten (`..`), unklare relative Pfade und Variablen (`$VAR`, `${VAR}`,
auch mit Default). Der Wächter interpoliert keine Prozessumgebung. Projektlokale
`./…`-Pfade ohne Elternkomponenten werden gegen den dokumentierten Ablageort
`/opt/jnpt/plugins/script-runner/` aufgelöst; `./seccomp:/x` bleibt beim
Vermittler und Abholer erlaubt. **Laufwerksquellen (#1246):** Genau ein
ASCII-Buchstabe (`a-z`, `A-Z`) vor dem ersten Doppelpunkt und direkt danach
`\` oder `/` gilt ebenfalls fail-closed als Host-Pfad, etwa `C:\x:/p`,
`c:/run/jnpt:/run/jnpt` und `D:\:/d`. Das erfasst bewusst auch einbuchstabige
Volumes wie `c:/x`. Mehrbuchstabige benannte Volumes und Linux-Pfade behalten
ihr Verhalten; `security_opt`-Profilpfade sind keine Bind-Quellen.
Die echte Compose bleibt unverändert und sauber.

| Invariante | Test am Adapter |
|---|---|
| Inbox allein erteilt keine Freigabe | `TestStorageInboxAloneNeverApproves` |
| Schlüssel, Frist, Hash und sofortiger Entzug bei Schlüsselverlust/-wechsel | `TestStorageApprovalRequiresKeyFreshnessAndHash` |
| Symlinks auf Schlüssel, signierte Liste, Paket und Inbox-Elternteil gesperrt; kein Echo | `TestStorageInboxSymlinksAtAdapter`, `TestHostileFileAdapter` |
| Vorhandene Temp-Namen werden nie beschrieben | `TestAtomicStateTempLinkNeverWritten`, `TestAtomicStateExistingRegularTempNeverWritten` |
| Fehlend, kaputt, Wechsel und Neustart sperren auch exakt bei 12 min | `TestZeroSequenceQuarantineAllResetPaths`, `TestKeyBackAndForthRestartsQuarantine` |
| Kurz fehlender Schlüssel: kein Recht, Höchststand bleibt, Rückkehr ohne Sperre, auch nach Neustart und 30 min (#2109) | `TestKeyAbsenceRevokesButKeepsSequence`, `TestKeyReturnContinuesWithoutQuarantine`, `TestStorageKeyAbsenceEndsWithoutQuarantineAtAdapter`, `TestStorageKeyAbsenceRefusesAtSinkAndRecovers` |
| Jede Rückkehr prüft Fingerabdruck und Signatur; A → fehlt → B sperrt; kurze Lücke in der Sperre ändert ihr Ende nicht | `TestKeyReturnVerifiesStateLoadedWithoutKey`, `TestAbsentKeyThenOtherKeyRestartsQuarantine`, `TestShortKeyAbsenceNeitherExtendsNorShortensQuarantine` |
| Log je Wechsel bzw. je Sperrbeginn | `TestKeyMissingLogsOncePerTransition`, `TestStorageQuarantineWarnsOncePerStartAtAdapter` |
| Gleiche Sequenz niemals mit älterem issued_at; Entzug und Neustart öffnen keinen Replay | `TestVerifySameSequenceNeverMovesIssuedAtBackwards`, `TestStorageRefreshRevocationAndRestartReplay` |
| Frist ausschließlich aus accepted | `TestExpiryDerivedOnlyFromAcceptedManifest` |
| Inbox und Git-Dateien bleiben bytegleich; Git-Reset erhält Speicher | `TestStorageNeverWritesInboxOrGitPaths`, `TestGitInitLeavesStorageUntouched` |
| Git kann die Speicherverlängerung nicht blockieren | `TestStorageLoopIndependentOfBlockedGitOnce` |
| Fehlende Liste: INFO nur bei Wechsel, weiter fail-closed; sonst WARN je Takt | `TestStorageMissingListLogsOnlyTransitionsAtAdapter`, `TestStorageErrorsWarnEveryTickAtAdapter` |
| Eltern-Mounts und Einzelschlüssel gesperrt | `TestKeyMountParentsAtComposeAdapter`, `TestKeyMountComparisonUsesComponents` |
| Unaufgelöste relative/variable Bind-Quellen gesperrt; projektlokale sichere Quelle bleibt erlaubt | `TestUnresolvedKeyMountSourcesAtComposeAdapter`, `TestSafeProjectRelativeMountAtAuthorizedServices`, `TestShippedComposeIsClean` |
| Laufwerksquellen und mehrdeutige einbuchstabige Volumes gesperrt, je Schlüssel mit Eigentümerausnahme; mehrbuchstabige Volumes und Linux-Pfade unverändert | `TestWindowsDriveKeyMountSourcesAtComposeAdapter` (vier Dienste, einschließlich Apphost-Schlüsselbefund) |

Der Vermittler holt als Bote in einer eigenen Goroutine alle 10 s die Liste
mit seinem vorhandenen Plugin-Runtime-Key über
`GET /api/plugin/script-runner/storage/pins` (ohne Query), fehlende Pakete über
`GET /api/plugin/script-runner/storage/packages/{name}/{commit}?path=<path>`.
Der Takt zählt ab Abrufbeginn. Fehlende Pakete holt der Bote im selben
Durchlauf. Dauert dieser länger als 10 s, startet direkt danach ein neuer,
ohne parallele Abrufe oder Nachholen verpasster Takte. Ein Timer wartet bis
zur Fälligkeit. Nach Fehlern gelten für Liste und jeweiliges Paket mindestens
60 s ab Fehler, nach 404 mindestens 5 Minuten. `Retry-After` gilt ab Antwort
auch bei 200. Der gemeinsame Warncode bleibt nach einer Meldung für die
Wartezeit plus eine Minute gesperrt (#1958).

Der Bote folgt keiner Umleitung und liest mit `LimitReader(N+1)` (1 MiB/128 MiB/1 GiB).
Für das Platzbudget zählt er vorhandene Pakete über die Größe der sicher
geöffneten Datei. Eine bytegleiche Liste bleibt liegen, auch dann prüft er
auf fehlende Pakete. Geänderte Rohbytes veröffentlicht er atomar mit
Temp-Datei, fsync, Rename und Ordner-fsync. Der Bote prüft weder Signatur
noch Inhalt. Sichere Routennamen sind keine
Freigabe. Er entfernt Pakete, die nicht mehr in der Liste stehen. Nur feste
Log-Codes, keine Bodies, Query-URLs oder Schlüssel. Der Netzweg ist neben
MCP und Taktgeber die einzige ausdrücklich erlaubte HTTP-Client-Stelle.

Die consumer-seitige `objectSource` in `internal/store` verbindet den bisherigen
Git-Batchleser und das Speicherpaket. `ReadState` liest einen zusammenhängenden
Snapshot über denselben B1-Dateiadapter. Der Vermittler hat für die Pinliste keinen Public-Key-
Mount; Signatur und Schlüsselbindung der Liste bleiben Aufgabe des Abholers (die Probe-Freigabe
prüft der Vermittler selbst, siehe „Probelauf“). Die Senke
verlangt eine passende Freigabe, `State.Fresh` mit eigener `time.Now` und den
exakten `package_sha256`, bevor sie Objekte öffnet; nach dem Lesen wird die
Freigabe nochmals geprüft. `run` prüft zusätzlich unmittelbar vor `frame.Job`,
auch nach dem Warten auf einen Sandbox-Platz. Das gilt ebenso für Wheels über
`ListWheels`/`CopyBlob`. Bei angehaltenem Abholer wirkt ein zurückgehaltener
Entzug damit spätestens nach 12 Minuten. Kein getrenntes Ablaufdatum (H5).
`pruneLibs` berücksichtigt Speicherpins; ehemals freigegebene, jetzt entzogene
oder abgelaufene Speicherpakete werden entfernt. Noch ungeprüfte neue Pakete
bleiben für den Abholer verfügbar. Fehler gehen vor Freigaben.
Git- und Speicherpins teilen einen Namensraum: Ein Git-Pin in `pins.json` und
Speicher-Pin mit gleichem Namen werden beide `invalid/manifest_invalid`;
`tools/call` wird ohne Sandbox-Job verweigert (SEC F1). Nur Namen aus dem
Abholer-Snapshot `state.json/accepted` lösen die Kollision aus. Ungeprüfte
Inbox-Kandidaten reservieren keinen Namen und sperren keinen Git-Pin (H4).
Das interne Merkmal `storageAccepted` verändert den Draht-Vertrag nicht.

| Invariante Lauf 2 | Test am Adapter |
|---|---|
| Keine Umleitung, kein Body/Key/Query im Log | `TestCourierRedirectNeverReachesSecondServer`, `TestCourierHTTPFailuresBackoffAndNoEcho` |
| Grenzen auch beim tatsächlichen HTTP-Lesen; 404/Retry-After | `TestCourierLimitReaderBoundsActualHTTPRead`, `TestCourierPackageLimitsAndRetry`, `TestCourierHTTPFailuresBackoffAndNoEcho` |
| Listentakt, Überlauf, Fehlerfristen und Log (#1958) | `TestCourierRunCadence`, `TestCourierResponseDeadlines` |
| Neue Pakete, unveränderte Liste und Platzbudget (#1958) | `TestCourierNewPackage`, `TestCourierPackageBackoffAndUnchangedList`, `TestCourierBudgetCountsExistingPackagesBeforeDownloading`, `TestHostileFileAdapter` |
| Inbox oder HTTP-Fehler allein erzeugen kein ready | `TestStorageInboxAndHTTPFailuresNeverReady`, `TestStorageSourceAtRealFetcherAdapter` |
| Frist, Freigabe und Hash vor Codeübergabe, auch nach Warten | `TestStorageRechecksAtCodeHandoffWithStoppedFetcher`, `TestStorageExpiryWhileWaitingForSandbox` |
| Entzogene Pakete werden abgeräumt | `TestStoragePruneRevokedPackages` |
| Echter Speicherlauf und R8 ohne Schlüsselmount im Vermittler | Docker: `TestStorageReadyRunAndRevocationWithStoppedFetcher` |
| Gleichnamige Git-/Speicherpins beide ungültig, kein Job; ungeprüfte Inbox sperrt Git nicht | `TestGitStorageNameCollisionAtMCP`, `TestUnsignedStorageNameDoesNotCollideAtMCP` |
| Fristablauf oder andere Freigabe zwischen den beiden Snapshots sperrt | `TestStorageExpiryBetweenApprovalReadsRefusesRun`, `TestStorageSourceAtRealFetcherAdapter/expires_during_read`, `…/approval_changes_during_read` |
| Globale/eigene Fehlermarke schlägt Freigabe; neuer Commit entzieht alten gecachten Pin | `TestStorageFailureOverridesApprovalAtMCP`, `TestStorageRenewalRejectsCachedOldCommit` |

Die Docker-Sonde erzeugt einen eigenen Wegwerf-Schlüssel und startet aus einem
signierten leeren Journal einer bereits initialisierten Installation. Sie
schwächt die B2-Sperre nicht ab (deren vier Fälle prüft der echte Dateiadapter).
Eine rückdatierte, noch frische Liste verkürzt nur die Wartezeit bis zum echten
Ablauf. Danach bleibt die Senke trotz gestopptem Abholer gesperrt. Kein echter
Kern, keine Änderung an Compose, Netzen oder UIDs.

## Probelauf (#1839)

Der Kern darf eine neue Skriptfassung vor dem Live-Schalten **einmal probeweise** laufen lassen. Der
Läufer führt dafür nur Pins aus der signierten Liste aus (`state.json`, `seq` monoton, Prüfung im
Abholer). Ein Probe-Pin nur im RAM geht deshalb über einen kleinen Zusatzweg: eine kurzlebige,
vom Kern signierte **Probe-Freigabe** für genau einen Lauf. Liste, `state.json`, Inbox und `tools/list`
bleiben unberührt. Spec: Schnitt P4-L, SEC-Auflagen L1–L8 (Ilka, Kommentar 7719432327 auf #1839).

**Freigabe** (`internal/probegrant`, Zweck `skriptlaeufer-probe.v1`, gleicher Ed25519-Schlüssel wie
die Pinliste, eigener Zweck): Felder `zweck`, `version` (1), `auftrag`, `name` (= `probe_<auftrag>`),
`base_name`, `commit` (64 Hex, die **neue** Fassung), `path`, `manifest_sha256`, `libs` (Lock-Hash oder
`""`), `run_id` (UUIDv4), `token_sha256`, `issued_at` (RFC 3339 mit `Z`). Frist 2 min, Zukunftstoleranz
wie die Liste (2 min). Sie reist als Kopfzeile `X-Jnpt-Probe-Grant` (base64 von `{manifest,sig}`) am
`tools/call` mit; Golden-Vektoren `contract/golden/probe_grant*.json` mit dem öffentlichen
Testschlüssel (Seed: 32 × ASCII `P`), die der Kern übernimmt (Neuerzeugung:
`JNPT_UPDATE_GOLDEN=1 go test ./internal/probegrant`).

**Eine Prüffunktion (L2):** `storagepins.VerifyDocument` prüft Umschlag, Größe, exaktes Schema,
Feldschreibweise, Zweck und Signatur für Liste **und** Freigabe; ein Zweck außerhalb der festen Liste
wird auch bei gültiger Signatur abgewiesen. Eine Liste ist nie eine Freigabe und umgekehrt
(`TestVerifyDocumentIsTheOneVerifierForBothPurposes`, `TestDomainSeparationBothWays`). `probe_` ist
reserviert (`gitref.ValidPinName` lehnt das Präfix ab, `storagepins.ReservedName`): Keine Liste,
kein Git-Pin, kein Zeitplan und kein Desktop-Pin darf so heißen.

**Ablauf im Vermittler** (`probe.go`, Zweig in `callTool` vor `findPin`; Reihenfolge ist Absicht):
1. Schlüssel `/run/jnpt/plugins/script-runner/probe-grant.pub` bei jedem Aufruf neu lesen
   (`storagepins.LoadKey`: 32 Byte + LF, RFC-8032-, S4b- und Probe-Testschlüssel und Punkte kleiner
   Ordnung abgewiesen). Ohne gültigen Schlüssel keine Probe und kein `probe` im `tools/list`; Skripte
   laufen trotzdem. `noteProbeKey` loggt im Abgleichtakt nur den Wechsel (WARN `probe_key_missing`,
   INFO `probe_key_present`), ohne Pfad oder Inhalt.
2. `probegrant.Verify` (Signatur, Zweck, Schema, Felder, Frist), dann **verbrauchen** (Einmal-Liste nur
   im RAM bis Fristende, `probegrant.Seen`): Eine Freigabe, die die Signatur bestanden hat, ist auch
   bei späterem Fehlschlag verbraucht.
3. Bindung an den Aufruf (L4): `name`, `run_id`, SHA-256 des Lauf-Tokens und `X-Jnpt-Pin-Commit` gleich
   der Freigabe → sonst `refused/pin`.
4. Basis-Pin `base_name` bekannt, `ready`, jetzt noch freigegeben, und `path`, `manifest_sha256` und
   `libs` gleich der Basis (mit Paketverweis zusätzlich die Baum-ID des
   Paketordners) → sonst `refused/state`. Der Commit der Probe unterscheidet sich von der
   Basis absichtlich (es ist die neue Fassung).
5. Höchstens eine Probe zugleich (`probeBusy`, sonst `busy`), dann das Paket über den Boten-Client
   (`fetchProbePackage`) mit dem **Lauf-Token** als Bearer an
   `…/storage/packages/probe_<auftrag>/{commit}?path=` (ohne Umleitung, 128-MiB-Deckel), nur in den
   Speicher. `gitobjects.Objects` prüft gegen Commit und Pfad, `store.OpenPackage` ist die RAM-Quelle der
   Senke, der Manifest-Hash wird aus dem geprüften Baum nachgerechnet und Manifest und Lock müssen der
   Freigabe und der Basis gleichen (sonst `refused/state`).
6. Lauf über dieselbe Platzvergabe, unter dem Namen des Basis-Pins (`run` mit einem Pin, dessen `probe`-Zweig die Frist der Freigabe statt
   `State.Fresh` und den RAM-Baum statt der Speichersenke nimmt), danach ist alles verworfen.

Nie berührt werden `m.pins`, `tools/list`, Inbox, `state.json` und `highest_seq` (L3,
`TestProbeRunsTheNewVersionOnceAndLeavesNoState`). Fehler sind feste Sätze ohne Feld-Echo; das
Lauf-Token und die Freigabe stehen in keinem Log. Ein Neustart vergisst die Einmal-Liste
(`TestProbeRestartForgetsTheOneShotList`); das Token ist dann widerrufen und der Kern liefert kein Paket aus.

**Fähigkeit (L7):** `RunnerMeta.Probe = 1` (`omitempty`) nur mit gültigem Schlüssel. Sie ist nie ein
Recht; jeder Lauf braucht seine Freigabe. Die Vertragsfassung bleibt unverändert; Golden
`tools_list_wall.json` trägt das Feld. Fehlt es, meldet der Kern „Probe nicht verfügbar“ und schaltet nie live.

**Ort des Schlüssels (#2110, SEC A5, A6):** Der Kern legt `probe-grant.pub` in den Schlüsselordner
des Vermittlers `/run/jnpt/plugins/script-runner/`, den dieser ohnehin ganz und nur lesend sieht
(`main.go` `probeKeyPath`). Damit braucht es keinen eigenen Mount: Die Datei darf nach dem Start
kommen, die Startreihenfolge ist gleich, und ein per Rename ersetzter Schlüssel gilt ab der nächsten
Probe ohne Neustart (der frühere Einzeldatei-Mount hielt den alten fest). Aus dem Ordner des
Deploy-Keys bekommt der Vermittler nichts; der Hygiene-Wächter meldet jeden Mount von dort, und von
den Langformen kennt er nur noch `volume`. Die Einzeldatei-Vorgabe (L1) und der Startabbruch bei
fehlender Datei (H3) sind damit für diesen Schlüssel abgelöst; der Rest von L1 gilt weiter.
**Voraussetzung:** Kern mit #2110 und die neue Compose (ein reiner Image-Wechsel reicht nicht). An
einem älteren Kern laufen die Skripte, die Probe wird abgewiesen. Belege:
`TestProbeKeyAppearingAfterStartNeedsNoRestart`, `TestProbeKeyReplacedByRenameAtMCP`,
`TestNothingFromTheGitKeyDirectoryReachesTheMediator`, `TestOnlyTheVolumeLongFormIsKnown`,
`TestShippedComposeHasNoProbeKeyMount`; Docker-Sonde `probe/probe_grant_test.go` (legt die Datei
erst nach `compose up` an).

## Objekt lesen (#2067 P4a)

Der [Rahmenvertrag](contract/README.md#objekt-lesen-2067-p4a) ergänzt
`objekt_open`, `objekt_next` und `objekt_close` zum Läufer und `objekt_bereit`, `objekt_chunk`
und `objekt_end` zum Job. Der Go-Wächter prüft diese in `pumpBootstrap`,
`pumpMediator` und `pumpStdio`. Rust beantwortet Öffnen lokal mit `nicht_verfuegbar` und beendet
den Lauf bei allen anderen Objektrahmen mit `limit/frame`. `vermittlerErweiterung`
antwortet auf Öffnen mit `nicht_verfuegbar`. Die Manifestprüfung übernimmt
die Sperre für den URL-Scope aus `laufkern.ValidToolName`.
`TestObjektPumpen`, `TestObjektStdio`, `TestObjektSDKStdio` und
`TestObjektVermittler` prüfen die Wege. Die [SDK-Anleitung](README.md#objekt-nach-work-lesen-2067-p4a)
beschreibt die Zielprüfung unter `/work` und die atomare Übernahme.
`objekt_close` beendet nur die passende aktive ID. Beim Abbruch liest das SDK
bis zum ersten Ende, bei Teilrahmen oder Aufräumfehler sperrt es den Kanal.
`TestObjektCloseNachENOSPC` prüft erneutes Lesen nach einem Werkzeugaufruf.
Die W7-Fälle aus `../laufkern/frame/testdata/objekt_schluessel.json` gelten
für beide Sprachen, einschließlich Doppelpunkt und der Grenzen 255 Byte
je Segment und 256 Byte je Schlüssel.

## ETL-Rohstrom und Vertragsfassung 3 (#1215 P2)

Stufe 1 „Sicher verbinden“, Gegenstelle im Kern: `internal/etlstream`, `POST /api/etl/stream`
(Kern-Paket K2 liest `stream` im Lauf-Ergebnis). Maßgeblich sind der [Vertrag, Fassung 6](contract/README.md#etl-rohstrom-und-rückfall-fassung-6-januaportjanuaport1215-p2)
und die Beschlüsse in JanuaPort/januaport#1215 (Schnitt c-6980487532, SEC E1–E6).

**Aufgabe.** Ein Skript in der Sandbox (ohne Netz) ruft `januaport.etl_stream(integration,
query_id, params=None)` und bekommt einen Iterator über Zeilen-Dicts, nie gesammelt. Den
HTTP-Aufruf macht der **vermittler** mit dem Lauf-Token (Weg B-Token, Weg C für den Strom).

| Stelle | Datei | Aufgabe |
|---|---|---|
| Rahmen | `../laufkern/frame/etl.go` | `etl_open`, `etl_next` (Sandbox → vermittler), `etl_chunk`, `etl_end` (vermittler → Sandbox); `MaxETLChunkRaw` 256 KiB, `MaxETLOpen` 64 KiB, Status-Konstanten |
| Wächter | `internal/guard/guard_linux.go` | `pumpBootstrap` reicht `etl_open`/`etl_next`, `pumpMediator` `etl_chunk`/`etl_end` durch, jeweils nur in dieser Richtung; er liest keinen Inhalt |
| vermittler | `internal/mediator/etl.go` | `etlOpener` mit Lauf-Token, HTTP-Client und Versionsabfrage |
| [Stromkern](../laufkern/CLAUDE.md#etl-rohstrom-2066-p1b) | `../laufkern/etl`, `../laufkern/stream.go` | `etl.Session` implementiert `laufkern.Erweiterung`, prüft Pull und Endsatz und liefert `laufkern.StreamReport` |
| Vertrag | `internal/contract/core.go`, `contract.go` | `Version` 3, `LegacyVersion` 2, `MinCoreVersion`, `ForCoreVersion`, Aliase für Stromstatus und `StreamReport`, `Run.Stream` |
| SDK | `sandbox/bootstrap.py` | `etl_stream` (Generator), `StreamEnded`, `StreamRefused`; `_make_module` und `if __name__ == "__main__"`, damit die Tests das Modul laden |

**Pull-Modell.** Auf jedes `etl_next` genau ein `etl_chunk` oder `etl_end`. Die HTTP-Anfrage geht erst
beim ersten `etl_next` hinaus; der Körper wird nur auf `etl_next` gelesen, je Anforderung
höchstens ein Stück (256 KiB, `readChunk`). Ein `etl_next` läuft in einem eigenen Lauf (`etlStream.next`),
Antwort und Stück-Schreiben inklusive, damit Wandzeit, verlorene Sandbox, Kontext und
Skriptende die Schleife nie blockieren. Ein zweites `etl_next` bei offener Anforderung ist ein
Protokollbruch (`vertrag`). Ein Skript, das die Antwort nie liest, hält den Lauf nicht über die
Wandzeit: Beim Ende setzt `detach` die Schreibfrist auf „jetzt“, kleine Rahmen der Schleife haben 10 s.

**Inhaltsblind.** Der vermittler parst keine Zeilen. Er zählt Zeilenumbrüche (`lineTracker`),
merkt die laufende Zeile bis 512 Byte und liest die **letzte vollständige Zeile** nur dann, wenn sie die Form
`{"t":"end"` hat, und dann nur `t` und `grund`. `fertig` meldet er nur bei Grund `fertig` als
letzter, vollständiger Zeile (kein Rest danach). `deckel`/`wandzeit` → `grenze`, jeder andere Grund oder
fehlender Endsatz → `abgebrochen`. Er loggt nur Zähler (`stream`, `stream_bytes`, `stream_zeilen` in
der Zeile `run`). Zeilen zählen weder in `r.out`/`bytes_out` noch in `tool_calls`.

**Kein Abbruch nach Budget (LEAD).** Der Deckel liegt allein im Gateway; der Zähler ist ein Beleg.

**Ein Strom je Lauf.** Jeder weitere `etl_open` (auch nach dem Ende des ersten) ist `abgewiesen` und
verhindert `fertig` (`etl.Session`). Die Sitzung merkt acht abgewiesene IDs. Auf weitere unbekannte IDs folgt `vertrag`. Der Strom entsteht auch bei einem lokal abgewiesenen
`etl_open` (Manifest ohne `etl_stream`, Größe, Form, Fassung 2); die Antwort kommt auf das erste `etl_next`.
`etl_stream` in einem `tool_call` geht nie an das Gateway (Strom-Recht, kein Werkzeug).

**Client (SEC E5), Quelltext-Pins in `TestETLClientSourceInvariants`.** Token nur im Header (der Test-Kanarienwert
darf in keinem Log, Fehler, Rahmen oder Ergebnisfeld erscheinen, `TestETLCanaries`); `CheckRedirect` gibt
`errRedirect` zurück (`TestETLRedirectNeverFollowed`: 301/302/303/307/308, der zweite Host sieht nichts);
fester Pfad; `Proxy: nil`; kein `ProxyFromEnvironment`; Fehlerklassen aus dem Statuscode
(`TestETLRejectionsFixedClasses`: 400/401/403/404/409/429/503 → `abgewiesen` mit Code und Zahl, alles
andere und falscher Inhaltstyp → `vertrag`, Transportfehler → `abgebrochen`), der Antworttext wird nie gelesen.
Vor der Rückgabe entfernt der Opener die Anfrage einschließlich Authorization und gibt nur Statuscode, Content-Type, Retry-After und Körper weiter (`TestETLOpenerGrenze`).
Die einzige Stelle mit HTTP-Client für den Strom ist `internal/mediator/etl.go` (`TestNoDownloadClientInSource`).

**Ausgang im Lauf-Ergebnis.** `Mediator.run` setzt mit `Session.Report` `Run.Stream` (nur wenn ein Strom geöffnet oder versucht wurde):
Ist der Ausgang nicht entschieden, gilt beim Skriptende (`ok`, `error`) der Endsatz, falls gelesen, sonst
`geschlossen`; jedes andere Ende (Wandzeit, Sandbox, Grenze, Kontext) ist `abgebrochen`. Der vermittler setzt
das Lauf-Ende selbst nicht um: `ok` bleibt `ok`, der Kern wertet `error/stream`.

**Rückfall (E4).** `coreProbe` fragt `GET <Gateway>/healthz` alle 30 s (`Config.CoreProbeInterval`),
liest `version` streng (`contract.ForCoreVersion`) und wählt 3 nur ab `MinCoreVersion` (**0.100.0**, die nächste
Minor nach dem Kern-Tag v0.99.0; das Gate bestätigt sie beim Kern-Release). Alles Unlesbare, jeder Fehler
und der Zustand vor der ersten Antwort ergibt 2. Die Wahl wird je Lauf bei Laufbeginn festgehalten
(`etl.New`); unter 2 antwortet der vermittler auf `etl_open` mit `vertrag`. Ein falsch hoher
Wert für `MinCoreVersion` kostet nur die Fähigkeit, ein zu niedriger würde bei einem Kern ohne 3 den Läufer
sperren: Der Wert ist ein Literal mit Test und im Gate-Bericht genannt.

**Stolperfallen.**
- Der Test-`stubGateway` und `fakeCore` müssen `/healthz` kennen; der Taktgeber-Test zählt `/healthz` nicht als Auslöse-Aufruf.
- `io.ReadFull` ist falsch für den Körper: Es meldet `io.ErrUnexpectedEOF` sowohl für „Körper kürzer als das Stück“ als auch für einen
  abgerissenen http-Körper. `readChunk` unterscheidet sauberes Ende (`io.EOF`) von Abbruch.
- Die Linux-Wächtertests (`etl_linux_test.go`) laufen unter Windows nicht; dort in einem Linux-Container ausführen.
- Der Python-Test lädt `bootstrap.py` als Modul (`sandbox/test_etl_sdk.py`, Aufruf aus `sandbox/sdk_test.go`, ohne
  Python übersprungen). Fd 3 öffnet erst `_main`.

| Invariante | Test |
|---|---|
| Rahmen als Goldens, volles Stück passt durch jede Leserschranke | `TestETLFramesGolden`, `TestETLFullChunkFitsEveryFrameLimit`, `TestETLChunkEndForwardedToBootstrapOnly` |
| Wächter reicht nur in der richtigen Richtung durch | `TestETLOpenNextForwardedToMediatorOnly`, `TestETLChunkEndForwardedToBootstrapOnly` (Linux) |
| Ohne `etl_next` kein Lesen, nicht einmal die Anfrage; nie mehr als ein Stück im Puffer | `TestETLNoReadWithoutNext`, `TestPullEinStueck` |
| Nur mit `etl_stream` im Manifest; ein Strom je Lauf; Form und 64 KiB | `TestETLRefusedWithoutManifestDeclaration`, `TestETLSecondStreamRefused`, `TestETLAchtAbweisungen`, `FuzzCheckOpen`, `TestETLOpenValidation`, `TestETLNextWithoutOpenOrWrongID` |
| Abbruch schließt die Anfrage: `close`, Skriptende, Wandzeit (auch beim Warten auf den Kern), Sandbox verloren, Kontext | `TestETLCloseClosesRequest`, `TestETLScriptEndClosesRequest`, `TestETLWallTimeClosesRequest`, `TestETLWallTimeWhileWaitingForKern`, `TestETLSandboxLostClosesRequest`, `TestETLAbbruch`, `TestKanalverlustMittenImStueck`, `TestETLRunContextClosesRequest`, `TestETLScriptThatNeverReadsCannotPastWall` |
| `fertig` nur beim Endsatz `fertig` als letzte Zeile; Zähler stimmen | `TestETLEndLineClassification`, `TestETLStreamFertigHappyPath`, `TestETLScriptEndAfterEndLineIsFertig`, `TestETLConnectionCutMidStream` |
| Strom-Bytes nicht in `bytes_out`, nicht als Werkzeugaufruf | `TestETLNotCountedAsToolCallNorOutput`, `TestETLStreamFertigHappyPath` |
| Fester Fehlersatz, Redirect, Kanarien (Token, Zeile, Fehlertext, Adresse) | `TestETLRejectionsFixedClasses`, `TestETLRedirectNeverFollowed`, `TestETLCanaries`, `TestETLKernUnreachable`, `TestETLClientSourceInvariants`, `TestETLSourceNeverLogsErrorsOrTokens` |
| Rückfall: alt → 2, unlesbar → 2, neu → 3, Wechsel zur Laufzeit; unter 2 kein Strom | `TestForCoreVersion`, `TestContractFollowsCoreVersion`, `TestContractAdaptsWhenCoreIsUpdated`, `TestETLUnavailableUnderContract2` |
| Alte Goldens unverändert, neue Goldens | `TestOldGoldensUnchanged`, `TestToolsListGolden` (`tools_list_v3.json`), `TestStreamResultGoldens` |
| SDK: Zusammensetzen über Stückgrenzen, `StreamEnded`, `StreamRefused`, `close`, kein Sammeln | `sandbox/test_etl_sdk.py` |
| Echter Wächter und echter Python-Bootstrap mit vollen Stücken (Linux, ohne Docker-Netz) | `TestETLRealGuardAndBootstrapFullChunks` |
| Docker-Sonde mit Compose-Stack, echtem Wächter und Python-SDK gegen einen Stub-Kern | `probe/etl_test.go` (Build-Tag `docker`; lokal nicht gelaufen, siehe Gate-Bericht) |

## Desktop-Pins (#1165 D2b, Epic #1163)

Der vermittler liefert die Beisteller-Seite für den **Desktop-Läufer**.
Maßgeblich sind [Weg A](contract/README.md#desktop-pins-und-paketabruf-auf-weg-a-1165-d2b)
und der [Desktop-Vertrag](../desktop-runner/contract/README.md), insbesondere
Paketformat und `jnpt-desktop.yaml`. Kern-/Geräteadapter liegen außerhalb
dieses Moduls. Der Kern schreibt `desktop-pins.json` atomar neben `pins.json`;
das alte Dateiformat und die Kennung 2 bleiben erhalten.

`internal/pins.ParseDesktop` liest einen separaten Version-1-Umschlag mit
`repo_url` und Pins `{name,commit,path,target_device,algo}` (höchstens 1 MiB).
Der gemeinsame `wanted/`-Satz ist die Vereinigung beider Listen, nicht der
zuletzt gelesenen Liste. Vor seiner Veröffentlichung steht `repo_url` atomar
bereit. Zwei verschiedene Repository-URLs ergeben keine Desktop-Freigabe.
`internal/manifest.ParseDesktop` prüft die sechs Basisfelder plus `python`,
Timeout 1–86400, optional `requirements.lock` oder ein Paketverweis, relative
Windows-kompatible Pfade, unbekannte Felder und weitere YAML-Dokumente.
YAML-Typen werden ausdrücklich geprüft: Text und Werkzeugnamen als Strings,
Timeout als Ganzzahl, ohne Bool-/Bruchzahl-Konvertierung durch yaml.v3.
`input_schema` verlangt String-Schlüssel auf jeder Ebene (`stringKeys`): Seit Go 1.27
serialisiert `json.Marshal` auch `map[any]any`, der Fehler trägt die Prüfung nicht mehr (#1837).
Zusätzlich gilt dieselbe Ausgabeprobe wie bei Skript-Pins (`asJSON`, #2165), auch für die
Verschachtelungstiefe.
Fehler bleiben feste Codes/Sätze ohne Echo. Eine Namensabweichung meldet
`ParseDesktop` als eigenen Grund `manifest_name` (#1555), geprüft direkt nach dem
YAML-Lesen und vor der Form, wie der Kern beim Speicher-Manifest; ein Name außerhalb
des Pin-Musters bleibt `manifest_invalid`. Lokale Skript-Pins sind davon nicht berührt.
Nur bei `ready` werden die
Manifestwerte in `_meta["januaport.ai/runner"].desktop_pins` veröffentlicht,
gebunden an die geprüfte Zweigfreigabe. Jeder Eintrag trägt in jedem Zustand
die Pflichtfelder `name`, `commit`, `path`, `algo` aus `desktop-pins.json`,
nicht aus dem Repository-Manifest. Der Kern ordnet Deklarationen nur bei
Übereinstimmung von Name, Commit **und** Pfad mit seinem eigenen Pin zu.
`description` und `input_schema` gehen je Pin nur bis zusammen 16 KiB in den Draht (`contract.DesktopEingabe`,
JanuaPort/januaport#2202), sonst fehlen beide; der Kern leitet daraus die Eingabefelder seines Fensters ab und prüft
die Eingabe damit. Die Werkzeugdeklaration hängt nicht daran.
Eine Neuanlage unter demselben Namen veröffentlicht die neue Identität und
deren Deklaration. Pinentzug beendet im Kern alle offenen Aufträge des Pins
mit `denied` und bricht einen laufenden Lauf ab; der script-runner bleibt
bei Paketen ausschließlich für aktuelle Pins.

`store.DesktopPackage` rechnet Commit, Vorfahrenbäume und den ganzen Pin neu
nach; Windows-Wheels und Python-ZIP sind dabei opake Blobs. Es gibt keine
Linux-4-MiB-Codegrenze für Desktop-Pakete, sondern 128 MiB für den gesamten
Drahtkörper. Zusätzlich gilt für Ordnerlisten `store.MaxListingBytes` (#2166):
je Liste 4 MiB, im Pin-Ordner zusammen 4 MiB, sonst `manifest_invalid` und am
Paketabruf 413. Gezählt wird jede Liste einmal, weil jeder Baum nur einmal
gelesen wird. Das interne `DesktopTree` hält einen Objektgraphen und löst
Dateien darin auf; geteilte Bäume werden nicht exponentiell in Pfadlisten
expandiert. Die Paketreihenfolge ist deterministisch (siehe Vertrag).

Mit Paketverweis (JanuaPort/januaport#2224) baut `mediator.loadDesktop` die Hülle
aus Skript- und Paketordner desselben Commits; Bewertung und Paketroute gehen
denselben Weg, die Abrufberechtigung wird weiter nach dem Lesen neu geprüft.
`desktop_pins[].package` steht wie bei Skript-Pins, sobald das Lock gelesen ist.
Regeln: [doc/bibliothekspakete.md](doc/bibliothekspakete.md).

| Invariante / zweiter Berechtigungsweg | Test am echten Adapter |
|---|---|
| Desktop-Meta trägt immer Name/Commit/Pfad/Algorithmus aus der Pin-Datei; Deklarationen nur mit Freigabe; Neuanlage übernimmt keine alte Identität oder Paketberechtigung | `TestDesktopPinIdentityAndApprovalAtMCP`, `TestDesktopPinRecreatedIdentityAtMCP`, `TestDesktopSHA256AtHTTP`; Pflichtfelder auch leer: `TestDesktopPinStatusRequiredIdentity` |
| V2/M7/L3 gelten auch für Desktop: nur Standard-Zweig-Abstammung; vorhandenes Objekt ist keine Freigabe | `TestDesktopPRCommitNoApprovalNoPackage`, `TestDesktopFetcherRechecksM7V2AtRealGitAdapter` |
| Beide Listen teilen `wanted/`; Freigaben bleiben URL-gebunden; abweichende URLs sperren | `TestDesktopSharedWantedAndRepositoryBinding`, `TestDesktopFailurePrecedesCachedApprovalAtHTTP`, `TestWantedWaitsForRepositoryURLPublication` |
| Paket ausschließlich für aktuellen Desktop-Pin und frische Freigabe, runtime-key auf Weg A; unbekannt/fremd byte-gleiche 404 | `TestDesktopPackageAuthorizationAtHTTP`, `TestDesktopRevocationDuringRealTreeWalkAtHTTP`, `TestDesktopPinFileFailsClosedAtHTTP`, `TestDesktopQueryRejectsMalformedAtHTTP` |
| M5 vor jedem Paket: kein Cache ersetzt Hashprüfung von Commit/Baum/Blob; nur benötigte Objekte, einmal je ID | `TestDesktopPackageRechecksEveryObjectAtHTTP`, `TestDesktopPackageExactObjectSet` |
| Symlink/Gitlink/falscher Modus, unsichere Windows-Namen, Faltungskollision und mehr als 256 Kanten werden abgewiesen | `TestDesktopPackageNoSymlinkAtHTTP`, `TestDesktopPackageRejectsUnsafeObjects`, `TestDesktopPackageCaseCollisionAndDepth`, `TestDesktopPackageUnicodeCollision` |
| ≤ 128 MiB einschließlich Kopf/Rahmen, darüber 413, vor Allokation prüfen | `TestDesktopPackageLimitAtHTTP`, `TestDesktopPackageLimitIncludesFraming` (exakt Grenze und Grenze + 1), `TestDesktopPackageSizeCheckedBeforeAllocation` (Allokationszähler) |
| Ungültiges Manifest/fehlende Pflichtdatei öffnet keinen Paketweg; Fehler ohne Echo; Namensabweichung meldet `manifest_name` (#1555) | `TestDesktopInvalidManifestAtHTTP`, `TestDesktopMissingRequiredFilesAtHTTP` |
| Paketverweis nur mit gültigem Paketordner und ohne eigenes Lock; Hülle nur auf genau einen Fähigkeitskopf, sonst 404; ohne Verweis bytegleich; 128 MiB samt Rahmen; Wheels bleiben undurchsichtig | `internal/mediator/paket_geraet_test.go` (`TestDevice*`) |
| Desktop-Pins sind keine MCP-Werkzeuge und senden keinen Sandbox-Job; auch ein gleichnamiger lokaler Pin öffnet keinen Weg | `TestDesktopMetadataAndNoSandboxOrWheelExtraction` (zählender Unix-Adapter: 0 Jobs) |
| Kein Aufruf des Bibliotheksadapters und kein Entpacken, auch nicht für Windows-Wheels | `TestDesktopWheelPreparationSeamZero` (Windows und `any`, 0 Vorbereitungen, leere Ready-/Staging-Ordner) |
| HTTP-Clients nur für MCP, Taktgeber, Speicherboten, den ETL-Strom (`internal/mediator/etl.go`) und den privaten Apphost-Gatewayadapter; kein Paketindex | `TestNoDownloadClientInSource` |
| Desktop-Pins zählen als bekannt; Zeitpläne werden lokal nur gemeldet, das Gerät taktet aus dem Manifest | `TestDesktopTickerNeverFiresAtHTTP` (keine HTTP-Auslösung und keine lokalen Lauf-/Missed-/Busy-Werte) |
| SHA-1 und SHA-256; unveränderte Goldens sind byte-gleich | `TestDesktopSHA256AtHTTP`, `TestDesktopPackageGolden` (direkter Import beider Golden-Pakete in echte Git-Objektdatenbanken) |

Die Trennung betrifft alle Kompositionsstellen: `refresh` vereinigt Wünsche,
prüft Namensüberschneidungen **vor** lokaler Bibliotheksaufbereitung und hält
Desktop-Zustände separat. `toolsList`, `findPin` und `readyPins` beachten die
reservierten Desktop-Namen. `tickSchedules` setzt ein ausschließlich internes
`Entry.External`; der JSON-Zeitplanvertrag bekommt kein neues Feld.
`ticker.advance` aktualisiert dafür nur den nächsten Termin und erzeugt
weder Auslösung noch lokale Verpasst-Zählung. Desktop-Bereitschaft hängt
nicht von `isolation` ab; `/healthz` behält seine lokale Sandbox-Bedeutung.

## Invarianten (die tragen die Sicherheit)

1. **V1 — höchstens eine Sandbox-Verbindung je Platz.** Jeder Platz hat seinen
   eigenen Halter und Socket. `sandboxes.accept` nimmt eine
   neue Verbindung erst, wenn die vorige EOF geliefert hat; jede weitere wird
   sofort geschlossen, ein laufender Lauf dieses Platzes endet `limit/sandbox_lost`. Der
   Wächter schließt erst, wenn der Prozessbaum tot ist (Reihenfolge `finish`:
   exited → kill(-1) → waitpid → Restprozesse? → close → Frist). Endet das Skript
   selbst, fällt ein erstes kill(-1) schon davor: erst dann liest der Wächter die
   Ausgabe bis EOF und sendet `exited`; schafft er das nicht in 10 s, gibt es
   keines, nie `ok` mit Rest (#2334, [Vertrag A.3](contract/waechter.md#a3-ende)). **Nie** eine
   Zeitgrenze einbauen, nach der der vermittler ohne EOF neu annimmt — das wäre
   genau das V1-Fenster.
   `TestNewConnectionOnlyAfterEOF` und
   `TestV1SecondConnectionLosesRunAndNextJobGoesToFreshInstance` prüfen die
   Ablehnung einer weiteren Verbindung. Vor der nächsten Instanz wartet
   die Testhilfe auf den EOF-Kanal und die Freigabe von `sandboxes.current`
   unter dessen Mutex, bevor sie die nächste Verbindung öffnet; das lokale
   Schließen des Fake-Wächters allein bestätigt die Freigabe noch nicht.
   `TestOversizedFrameLimitAndMediatorSurvives` wartet ebenso auf EOF und
   Platz-Freigabe, bevor er nach dem Rahmenfehler die nächste Instanz verbindet.
   Stirbt eine registrierte Instanz ohne Lauf (docker stop im Leerlauf), steckt
   sie noch im Leerlauf-Platz; `handshake` leert ihn vor dem Eintragen der
   neuen Instanz, sonst bliebe jeder Aufruf dauerhaft `busy` (#1923, Sonde T5,
   `TestIdleInstanceDiesWithoutRunNextInstanceServes`).
2. **M2 — der vermittler misst selbst.** Wandzeit mit eigener Uhr ab dem
   Senden des jobs; `exited` zählt nur für ok/error innerhalb der Wandzeit.
   Der Wächter setzt `PR_SET_DUMPABLE 0` als erste Handlung und bedient nur
   als PID 1. Gleich danach (`ignoreTermination`) fängt er SIGTERM, SIGINT und
   SIGHUP ab (#1785): Als PID 1 mit Go-Handler beendete ihn sonst ein `kill(1, 15)` aus
   dem Skript. Abgefangen per `signal.Notify` mit geleertem Kanal, nie `signal.Ignore`:
   SIG_IGN erbte das Skript über exec (Ilka A1). Folge: `docker stop` wartet die Frist ab
   und tötet dann mit SIGKILL; `TestIgnoreTerminationSignals`,
   `TestTerminationSignalsNotIgnoredInChild`.
3. **M4 — eine Verbindung = ein Lauf; Größen beim Lesen.** Rahmen ≤ 1 MiB +
   4 KiB je Nachricht (eigenständige Protokollgrenze), Ausgabe und Aufrufe nach
   den Laufgrenzen oben. Der Wächter streamt stdout in 64-KiB-Stücken, ohne
   Summen- oder Aufrufkappe; auch sechsfaches JSON-Escaping bleibt pro Stück
   unter der Rahmengrenze. `TestRunLimitsGuardStreamsBeyondV1` prüft 16 MiB
   Ausgabe und 61 Aufrufe am echten Wächter-Adapter; der MCP-Adapter prüft
   zusätzlich Ausgabe über der Altgrenze und 60 erfolgreiche Aufrufe.
   `guard.MaxJobFrame` (8 MiB) begrenzt Job-/Bootstrap-Nachrichten, nicht die
   Ausgabe eines Laufs. Dieselbe Grenze gilt für das, was der vermittler an den
   Wächter schreibt: Ein `tool_result` über `laufkern.MaxToolResultBytes`
   (`guard.MaxJobFrame` minus 4 KiB Umschlag, `../laufkern/run.go`) wird nie geschrieben, sondern
   zum festen Werkzeugfehler „Werkzeugergebnis zu groß (Grenze 8 MiB).“ ohne
   Inhalt; der Lauf geht weiter, kein `limit/sandbox_lost` (#1538; Auslöser: `get_file`
   einer Ablage ab etwa 6 MiB, Base64 4/3). Tests `TestToolResultFitsBoundary`,
   `TestToolResultJustUnderLimitIsDelivered`, `TestToolResultOverLimitBecomesToolError`.
   Ein volles Stück des ETL-Stroms (349 584 Byte) passt hindurch,
   Strom-Bytes zählen nie in die Ausgabe (16 MiB bleiben für stdout). Nach dem Ende hängt der Lauf
   ab (`detach`), jeder weitere Rahmen wird verworfen, der Wächter bekommt EOF.
   Socket-Ordner in der Sandbox read-only.
3a. **L1 — Abbruch heißt Platz frei (JanuaPort/januaport#1040, SEC L1).** Endet
   die POST-Anfrage des Gateways (es bricht den Relay ab, weil der Aufrufer
   seinen Zugang verloren hat), endet der Lauf sofort: `end=internal`,
   `detach`, der Wächter bekommt EOF, tötet alle Prozesse, die Instanz endet
   nach `MinLifetime` (10,5 s ab ihrem Start), eine neue meldet sich. Tragend
   ist `PropagateRequestCancellation` im zustandslosen Handler
   (`mediator.Handler`): Ohne die Option koppelt das SDK den Handler-Kontext
   von der Anfrage ab, und ein `notifications/cancelled` erreicht einen
   zustandslosen Server nicht — der Lauf liefe bis zur Wandzeit. Die Option
   wirkt nur ab Protokoll 2026-07-28 (das Gateway und die Sonden sprechen
   es). Ein innerer Aufruf (`toolCall`) erbt den Lauf-Kontext und endet mit
   ihm, ein eigenes `ctx.Done` im select ist nicht nötig (Sonde „haengen“:
   Lauf beendet nach 0,0 s). Belege: `TestAbbruchDesRelaysBeendetDenLauf`
   (Unit), Docker-Sonde `TestL1AbbruchGibtPlatzFrei` mit Schranken 18 s
   (Platz frei) und 22 s (zweiter Lauf fertig). Gemessen unter Docker Desktop
   (runc): Lauf beendet 0,0 s; Platz frei 3,0 s (schlafen) bzw. 10,1 s
   (haengen, Instanz gerade erst gestartet); zweiter Lauf fertig 3,0–3,1 s
   bzw. 10,6 s. Ohne die Option (rot): Platz frei erst nach 19,2 s bzw.
   24,7 s, der Lauf endete regulär bzw. an der Wandzeit.
4. **M5 / R6 — eine Senke.** Lokaler Code kommt nur aus `store.Load` (bzw.
   `LoadSkippingWheels`), Desktop-Pakete aus `store.DesktopPackage`:
   Tree-Walk aus der Objekt-DB, jeder Hash (Commit,
   Bäume, Blobs) selbst nachgerechnet, 120000 / 160000 / unzulässige Namen
   abgewiesen — vor **jeder** Übergabe neu, nicht aus dem Zustands-Cache. Ohne
   Pin kein Lauf. **Auch die Wheels** (#1041) kommen nur über die Senke:
   `ListWheels` aus dem nachgerechneten Baum, `CopyBlob` rechnet die Git-ID
   jedes Wheels beim Streamen nach; danach zusätzlich SHA-256 gegen das Lock.
   Die entpackten Bibliotheken werden **nicht** je Lauf nachgerechnet, sondern
   beim Entpacken und einmal beim Start (SEC B3, Abschnitt „Python-Bibliotheken“);
   je Lauf prüft der vermittler nur, dass das Lock im Baum das bereite ist und
   `libs/<hash>` noch da ist.
5. **M6 — Sandbox-Text nur über die festgelegten Ergebniskanäle.** stderr des
   Skripts geht nach `/dev/null`. Fehler liefern feste Sätze, `error_type`
   (Regex-geprüft) und `error_at` (nur `<Datei im Pin>:<Zeile>`, sonst weg).
   Im Socket-Betrieb erscheint stdout nur bei `ok`. Die M6-Ausnahme für
   `--kanal stdio` (#2065) betrifft allein stdout. Auch bei einem Fehler
   teilt es das 64-KiB-Log mit `januaport.log`. stderr bleibt bei `/dev/null`
   (`TestStdioAusnahmeOhneStderr`). Im Socket-Betrieb ist der einzige zusätzliche Textkanal
   `januaport.log`: begrenzt im Wächter auf 64 KiB, ausschließlich als `log`
   in `_meta["januaport.ai/run"]`, auch bei Fehlern nach dem Start. Er endet
   dort, nie in `content`, `structuredContent`, slog oder Fehlermeldungen des
   vermittlers. Dieser loggt nur Zählwerte und feste Codes — nie Argumente,
   Ausgabe, Lauf-Protokoll, Fehlertexte oder git-stderr; vom Lauf-Protokoll
   wäre ausschließlich die Länge zulässig (hier kein neuer Zähler). Auch bei den Bibliotheken (#1041):
   nur Zahlen (Wheels, Dateien, Bytes, Dauer) und feste Codes
   (`libs_hash_mismatch` …, `libs_io`, `libs_cleanup_failed`), nie
   Paketnamen, Hashes oder Pfade (`TestLibsPinBecomesReadyAndJobCarriesLockHash`).
6. **S2 / B2 — fail-closed.** Nur `hello` mit `seccomp: 2` **und**
   `profile: "jnpt"` und bekannter Isolation wird belegbar; die Gesamtsicht aller Plätze gilt (A2,
   [doc/plaetze.md](doc/plaetze.md)); sonst
   `isolation: invalid`, lokale Skript-Pins `pending`, kein Werkzeug, `/healthz` 503.
   Desktop-Metadaten und Paketabruf benötigen keine lokale Sandbox.
   `profile` ist der Selbsttest des Wächters vor `hello`:
   `process_vm_readv(0, NULL, 0, NULL, 0, 0)` → nur **genau EPERM** ergibt
   `jnpt` (EINVAL = Docker-Standard, der Aufruf erreicht den Kernel; Erfolg
   oder ENOSYS = kein bzw. fremder Filter). Es ist der eine Syscall, den unser
   Profil über den Standard hinaus sperrt (Messung S1). Modus 2 allein beweist
   nur irgendeinen Filter.
7. **V2 / M7 / L3 — der abholer vertraut niemandem.** Jede `wanted/`-Zeile
   und die `repo_url` prüft er selbst (Allowlist), bevor Git läuft. Jeder
   gewünschte Git-Commit muss Vorfahr (oder gleich) dem Kopf des
   Remote-Standard-Zweigs sein, für Pins von Menschen und KI gleichermaßen,
   einschließlich aller Desktop-Pins aus der zweiten Materialisierungsdatei.
   Bei jedem Durchlauf mit gewünschten Commits:
   `git ls-remote --symref origin HEAD` mit Deploy-Key frisch auflösen,
   exakt den angekündigten Kopf-Hash holen und
   `git merge-base --is-ancestor <sha> <kopf>` prüfen. Auch bereits gespeicherte
   und zuvor freigegebene Commits werden geprüft. Kein konfigurierbarer Zweig.
   Kein Vorfahr (Exit 1) → `invalid/not_on_default_branch`, Freigabe widerrufen.
   Ausfall widerruft nicht, nur ein negativer Vorfahren-Befund widerruft.
   Auflösungs-, Fetch- oder Prüffehler (einschließlich Timeout und zu großer
   HEAD-Antwort) → neue Commits `invalid/fetch_failed`, keine neue Freigabe;
   bereits geprüfte Freigaben für dieselbe `repo_url` bleiben erhalten.
   Warnungen tragen weder URLs noch Git-Fehlertexte. Ein Wechsel der
   `repo_url` leert die Freigaben weiterhin. Der Mediator verlangt
   die Freigabe vor seinem Cache und vor jeder Codeübergabe. Die gesamte
   `hardening`-Liste gilt für jeden Git-Aufruf: nur das erlaubte SSH-Protokoll,
   Objektprüfung, keine Hooks und Submodule, `-c gc.auto=0` und
   `-c maintenance.auto=false`. Die beiden Optionen verhindern automatische
   GC und Maintenance: Fetch darf keinen abgelösten Schreiber starten, der
   nach dem Git-Aufruf noch in `objects/` arbeitet und mit dem Entfernen des
   Stores (auch beim Test-Cleanup) konkurriert (#1085). Den Platz pflegt der
   abholer nur selbst und seriell (Weg D, „Platz im Git-Speicher“), nie über
   `git gc`. Fetches ohne Tags und ohne
   Schreiben von `FETCH_HEAD`; kein Checkout. Der Literal-Test
   `TestEveryGitCallDisablesAutomaticMaintenance` prüft die Optionen vor dem
   Unterbefehl für `init`, `config`, `fetch`, `ls-remote`, `cat-file` und
   `merge-base` über den Runner, für SHA-1 und SHA-256.
8. **R8 — kein Weg zurück.** Kein `push`, kein `receive-pack` im Code
   (Wächter `TestNoPushPathInSource`). Der Deploy-Key hängt nur im abholer.
   B3/H6 sperrt auch Eltern-Mounts, Einzelschlüssel und nicht sicher auflösbare
   relative/variable Bind-Quellen sowie Laufwerksquellen (Details oben);
   `runner-pins.pub` teilt diesen Ordner. Für Speicher gilt die unabhängige
   B1-Prüfung oben.
9. **Compose ist Vertrag §6, der Wächter prüft deny by default.**
   `internal/hygiene` dekodiert mit `KnownFields(true)`: Jeder Schlüssel, den
   das Struct nicht kennt, ist ein Verstoß — das Struct kennt genau die
   Schlüssel der ausgelieferten Compose. Zusätzlich sind ausdrücklich
   verboten, auch wenn jemand sie ins Struct aufnimmt: `volumes_from` (würde
   der Sandbox Schlüsselordner und Store einhängen), `userns_mode`/`pid`/`uts`/
   `cgroup` `host` bzw. `container:*`/`service:*`, `ipc` `host`/`shareable`/`container:*`/`service:*`,
   `network_mode` `host`/`container:*`/`service:*`, `devices`, `sysctls`, `extra_hosts`
   (SEC-Zweitprüfung, Bedingung vor dem Merge). Negativproben je Dienst in
   `TestComposeUnknownAndForbiddenKeysPerService`. **Ressourcengrenzen (#1785):**
   Jeder Dienst trägt `mem_limit` (Zahl mit `m`/`g`) und `pids_limit` (> 0);
   `checkResourceLimits` in `checkCommon` meldet Fehlendes und Unbegrenztes. Werte:
   vermittler 1536m/256 bis acht Plätze, `mem_limit` und `GOMEMLIMIT` wachsen ab neun mit n
   (#2346, [Formel und Messwerte](doc/plaetze.md#speicher-des-vermittlers)),
   abholer 512m/128, init 64m/32, apphost 256m/128, Sandbox
   512m/128 oder nach Speicherstufe 1024m/2048m (Höhe prüft `checkSandbox` gegen die Angabe beim vermittler). vermittler und abholer tragen
   dazu `GOMEMLIMIT` 600 (bis acht Plätze) bzw. 400 MiB (#2179, #2321, `TestPaketpruefungHatSpeicherziel`): Beide
   öffnen Pakete bis 128 MiB, und `gitobjects.Objects` hasht deshalb ohne Kopie.
   Der apphost trägt `GOMEMLIMIT: 200MiB` (#2245). Die Box- und die EBICS-Compose
   prüft `ressourcen_test.go` mit derselben Regel (Datei lesen, ohne Struct).
   Wer der Compose einen
   neuen Schlüssel gibt, nimmt ihn bewusst ins Struct auf — das ist eine
   Vertragsfrage. **Mounts jeder Sandbox (#1041, #2321):** genau der Socket-Ordner ihres Platzes und
   **ein** zusätzlicher Mount, Volume `libs` mit `subpath: ready` und
   `nocopy: true` unter `/libs` (read-only, ohne `noexec`). Der vermittler und
   ausschließlich der kurze Init-Dienst hängen `libs:/libs` vollständig
   beschreibbar ein. Die Sandbox wartet mit `service_completed_successfully`
   auf Init: Ohne vorhandenes `ready` kann Docker den Subpath nicht mounten.
   Init hat kein Netz, keinen Store oder Schlüssel (vom Volume `sockets` legt er
   nur die Platz-Ordner an) und endet vor dem Sandbox-Start; `internal/hygiene` prüft auch seine Härtung fail-closed.
   `/work` und `/tmp` bleiben `noexec`
   (`TestSandboxLibsMountIsTheOnlyExtraMount`, Mutationen in
   `TestComposeMutationsAreCaught`, Sonde `TestLibsExactlyOneExtraMountReadOnly`).
10. **Der vermittler hat keinen Netzweg außer zum Gateway** (JanuaPort/januaport#1069).
    Er hängt genau am Netz `plugins` = external `jnpt_plugins`, das die
    Kern-Compose mit `internal: true` anlegt und an dem sonst nur `jnpt` hängt.
    Weg A (`script-runner:8090`) und Weg B (`jnpt:8484`) laufen darüber; ins
    Internet und ins LAN gibt es keinen Weg, auch keine Namensauflösung nach
    außen. **Keine Host-Ports**, für keinen Dienst: Ein veröffentlichter Port
    eines Containers, der nur im internen Netz hängt, ist nicht erreichbar
    (SEC-Messung 14.10.), jeder andere wäre ein Weg hinein. Gesundheit deshalb
    über den Docker-Healthcheck (`python3 -I -c …urlopen('http://127.0.0.1:8091/healthz')`,
    alle 10 s, kein neuer Code), den der Aktuator mit `HEALTH_DOCKER=1` liest.
    **Ausgang hat nur der abholer** (eigenes Netz `egress`, git über ssh); er
    hängt nie an `jnpt_plugins` oder `jnpt_default`. Die Sandbox hat
    `network_mode: none`. Jeder andere Dienst hat kein Netz oder nur
    `jnpt_plugins`; der optionale Apphost hängt ausschließlich an `jnpt_apps`. Ohne Netzliste hinge er am Projekt-Default mit Ausgang.
    Mechanik: `internal/hygiene` (`checkNoEgress`, `checkMediator`,
    `checkFetcher`, Proben in `TestComposeMutationsAreCaught`,
    `TestNoServiceButFetcherHasEgress`), im Kern-Repo der Vorlagen-Wächter
    `cmd/jnpt/compose_plugin_netz_test.go`, und die Sonden
    `probe/network_test.go` (kein Ausgang mit Gegenprobe aus dem abholer,
    `jnpt:8484` erreichbar, genau ein Netz, kein Port, healthy).
    **Reihenfolge auf einer Anlage:** erst das Netz in der Kern-Compose, dann
    Aktuator-Fassung 3, dann diese Compose und der Deskriptor mit
    `HEALTH_DOCKER=1` (JanuaPort `docs/skript-laeufer.md`, „Vor der Einrichtung“).

11. **Bibliotheken (#1041), Invarianten 1–5 und 7 des Plans.** Details im
    Abschnitt „Python-Bibliotheken“; je Invariante die Tests:
    - **Kein pip, kein Paketindex:** `TestNoDownloadClientInSource` (HTTP-Clients
      ausschließlich in MCP, Taktgeber, Speicherboten, ETL-Strom (`mediator/etl.go`) und Apphost; `libs`/`store` und Abholer ohne HTTP-Client,
      kein pip, keine Index-Adresse; `http.*`-Client nur in Weg B, Apphost und
      Taktgeber). Weg B, Taktgeber und Speicherbote haben `Proxy: nil`, Weg B lehnt
      Umleitungen ab (#1538: `TestGatewayClientRejectsRedirectWithoutLeakingToken`,
      `TestOutboundTransportsIgnoreProxyEnvironment`), Sonden `TestLibsNoPip` und `TestR12ImageHasNoPipAndSha1dcGit`,
      `net_probe` unverändert.
    - **Hash-Abweichung ist fail-closed:** `TestEnsureTamperedWheelFailsClosed`,
      `TestLibsReasonsFailClosed` (manipuliertes Wheel, Wheel ohne Eintrag,
      Eintrag ohne Wheel, sdist, falsche Plattform, kaputtes Lock), Sonde
      `TestLibsTamperedWheelPinInvalid`; ein abgebrochenes Entpacken wird nie
      sichtbar (`TestOpenCleansTmpStraysAndTampered`).
    - **Entpacken:** die B4-Tabellen in `../laufkern/libs/extract_test.go`;
      `.pth` und Entry-Points laufen nie (Sonde `TestLibsReadOnlyEROFS`,
      `pth_ran`).
    - **Sandbox-Grenzen:** `libs` nur lesbar (`TestLibsReadOnlyEROFS`: EROFS),
      `/work` noexec, genau ein Zusatzmount, pandas unter `pids_limit` und
      512 MiB (`TestLibsNumpyPandasUnderLimits`).
    - **Pin-Wechsel und Cache:** `TestLibsSameLockTwoPinsPreparedOnce`,
      `TestLibsNewLockNewDirectoryAndPruneUnreferenced`,
      `TestLibsPruneWaitsForPendingPins`, `TestLibsRepositoryURLChangeClearsLibs`,
      `TestLibsRunWithoutReadyLibsRefusedState`; ein URL-Wechsel blockiert den
      Abgleich nicht, solange ein Lauf leiht (#1423):
      `TestLibsURLChangeWithHeldLeaseDoesNotBlockRefresh`,
      `TestBeginResetWhileDrainingJoinsRunningReset`.
    - **Altbestand:** `TestLibsLegacyPinWithWheelsDirectoryBehavesAsBefore`,
      `TestLibsLegacyPinWithOversizedWheelsDirectoryStaysInvalid`,
      `TestJobLibsFieldOnlyWhenSet`, `TestRequirementsFieldInvalidContent`.

12. **Probelauf (#1839) — keine B3-Ausnahme (#2110).** Der Vermittler prüft die Probe-Freigabe mit
    einem **öffentlichen** Schlüssel aus seinem eigenen, nur lesend eingehängten Ordner; das gibt ihm
    kein Geheimnis und keine neue Fähigkeit, wer nur den Runtime-Key hat, führt weiter keinen
    unsignierten Code aus. Die Alternative „nur Runtime-Key plus Kern-Zulassung“ wäre schwächer und
    ist abgelehnt (Ilka, c-7719432327). Es gibt eine Prüf-Implementierung
    (`storagepins.VerifyDocument`, keine zweite Kopie im Vermittler) und Domänentrennung per Test in
    beide Richtungen. Die Freigabe schreibt nie in `m.pins`, Inbox, `state.json` oder `highest_seq`
    (L3); Bindungen und feste Sätze siehe „Probelauf (#1839)“. **Nie** einen Mount aus
    `script-runner-git`, `runner-pins.pub` oder den Deploy-Key an den Vermittler hängen.

13. **Ein Lauf reißt die anderen nicht mit (#2321).** Ergebnisse passieren die
    Ausgabe-Schleuse (`internal/mediator/schleuse.go`): Belegt wird vor
    `contract.Result`, freigegeben erst von der HTTP-Hülle nach der Antwort.
    Wer die Ausgabe an anderer Stelle kopiert oder parst, umgeht sie;
    `contract.Result` parst sie deshalb nicht. **Ein Lauf zählt in der
    Platzvergabe, bis seine Antwort hinaus ist** (`ausgabeSchleuse.beiEnde` →
    `platzPool.geliefert`): Sonst sammeln sich fertige Ergebnisse ohne Grenze.
    Regeln und Messwerte:
    [doc/plaetze.md](doc/plaetze.md#speicher-des-vermittlers).

## Lauf-Protokoll (#1041 P2)

`januaport.log(*teile)` übernimmt Strings und wandelt andere Werte mit `str()`
um, trennt Teile durch ein Leerzeichen und hängt immer `\n` an (ohne Teile:
Leerzeile). Der Bootstrap zerlegt lange Texte in Rahmen `log{data}`; beide
Leser prüfen die Rahmenlänge vor der Allokation (M4). Der Wächter repariert
ungültiges UTF-8 mit U+FFFD und puffert **vor** dem Weiterreichen nur erlaubte
Bytes in einem festen 64-KiB-Array. Platz für `\n[gekürzt]\n` ist reserviert:
Bei Überschreitung der Nutztextkapazität erscheint die Marke genau einmal,
inklusive Marke bleibt der Puffer ≤ 64 KiB. Ein UTF-8-Zeichen wird nie geteilt.
Weitere Log-Rahmen werden gelesen und verworfen, ohne den Puffer zu erweitern.
Der vermittler begrenzt denselben Kanal nochmals, da er dem Wächter nicht vertraut.

Die akzeptierten Abschnitte werden sofort weitergereicht, nicht erst bei
`exited`. Deshalb bleibt das empfangene Protokoll bei **jedem** Ende nach dem
job erhalten: `ok`, Skriptfehler, Wandzeit, Speicher, Sandbox-Abbruch,
Größen-/Aufrufgrenzen und `internal` (abgebrochener Kontext). Es steht nur als
additives String-Feld `log` in `_meta["januaport.ai/run"]`; leer fehlt es
(`omitempty`), vor dem Start ebenso. Das Log-Feld bleibt additiv; der Läufer
meldet seit #1040 P3 Contract 2 und braucht Gateway 0.77.0 oder neuer.
Im Socket-Betrieb gilt M6 unverändert für stdout bei Fehlern und stderr. Das Lauf-Protokoll
erscheint nie im Dienstlog oder in dessen Fehlertexten. Nach `detach` wird
auch `log` verworfen (M4).

Belege: `TestLogBufferBoundedAtBootstrapAdapter` (1 MiB Rahmen, Speicher und
Weiterleitung), `TestLogInvalidUTF8AndBoundary`, `TestRunLogOnlyInMetaNeverInSlog`
(echter MCP-Adapter und slog-Senke), `TestRunLogInternalCancellation`,
`TestRunLogAbsentBeforeStart`, `TestRunLogGolden`, Docker-Pin `log_canary`.

## Python-Bibliotheken (#1041 P1 + #1096 Staging)

Dieser Abschnitt beschreibt ausschließlich lokale Skript-Pins. Desktop-Pins
erreichen diesen Aufbereitungspfad nicht; ihre Windows-Wheels und Python-ZIP
werden als hashgeprüfte Gitobjekte an das Gerät geliefert (Abschnitt Desktop-Pins).

Verbindlich: Plan-First v1 (JanuaPort/januaport#1041, Kommentar 6176737741),
SEC-Auflagen B1–B7 (6176765349) und die PO-Entscheide vom 15.10.2026
(6191014884). **Variante A:** Die Wheels liegen im Skript-Repo des Betreibers;
beim Pin wird nichts aus dem Internet geladen, im Image gibt es kein pip. Ein
Mensch pinnt den Commit, damit sind die Wheels über die Git-Hashes gesichert.
Seit #2224 dürfen Lock und Wheels auch in einem geteilten Paketordner desselben
Commits liegen: [doc/bibliothekspakete.md](doc/bibliothekspakete.md).

**Pin-Ordner:** `requirements.lock` (pip-Format, nur `name==version` mit
`--hash=sha256:`), `wheels/*.whl` (nur Wheels, flach) und im Manifest
`requirements: requirements.lock` (oder ein Paketverweis; jeder andere Wert ist
`manifest_invalid`). Ohne das Feld verhält sich der Pin byte-gleich wie
vorher — auch ein Ordner `wheels/` bleibt dann Teil des gepinnten Baums.

**Einbindung im Vermittler**

`libs/<hash>` bezeichnet im Folgenden den fertigen Cache aus Sandbox-Sicht;
im vermittler ist das seit #1096 `/libs/ready/<hash>`.

1. `store.LoadSkippingWheels` liest den Code ohne `wheels/` (4-MiB-Grenze nur
   für den Code); `store.ListWheels` liest die Namen in `wheels/` aus dem
   nachgerechneten Baum.
2. Der Vermittler übergibt Lock und Dateinamen an `libs.NewPlan` und den
   geprüften Plan mit `storeSource` an `Manager.Ensure`. `store.CopyBlob`
   prüft die Git-ID (M5). Bis zur Veröffentlichung bleibt der Pin `pending`.
   [Prüfregeln, Grenzen, Grundcodes und Cache](../laufkern/CLAUDE.md#python-bibliotheken-2066-p1a)
   gelten für alle Aufrufer. `internal/contract` übernimmt die Grundcodes als Aliase.
3. Der job trägt `libs` (Lock-Hash, 64 kleine Hexzeichen). Der Wächter prüft es als Hex und
   gibt es als vierten Wert (nach Bootstrap, Pin-Ordner und Einstieg) in argv weiter; der Bootstrap hängt
   `/libs/<hash>` per `sys.path.append` **hinter** Pin-Ordner und `vendor/`
   an. Nie `site`: keine `.pth`-Dateien, keine Entry-Points. `childEnv` setzt
   `OPENBLAS_NUM_THREADS=1` und `OMP_NUM_THREADS=1` (Messung P0).

**Benannte Grenze (SEC B3):** *Eigene, vertrauliche Pakete teilen sich die
Sichtbarkeit mit allen Skripten der Anlage.* Jede Sandbox sieht alle Locks
unter `/libs`, auch die eines anderen Pins.

**Lieferkette (SEC B1):** SHA-256 im Lock plus der Pin durch einen Menschen
binden einen Lauf an das, was im Repo liegt. Sie belegen nicht, dass ein
Wheel das echte PyPI-Artefakt ist. Der Vertrauensanker ist das Repo des
Betreibers; Schadpakete und Typosquatting fallen in seine Paketwahl. Keine
Herkunftsprüfung (PEP 740 erst mit einer späteren Variante B).

**Cache (Invariante 5 und SEC R4).** Die Regeln für Vorbereitung, Leihen
und Reset stehen im [Laufkern](../laufkern/CLAUDE.md#python-bibliotheken-2066-p1a).
Der Vermittler übergibt die Blob-IDs je Pin und meldet abweichende Wheels
auch bei geteiltem Lock (`TestLibsTamperedWheelWithSharedLockIsInvalidInAnyOrder`).
Er räumt erst nach lesbarer `pins.json` und vollständiger Pin-Bewertung auf.
Nur ein URL-Wechsel nach dem ersten gültigen Abgleich löst `BeginReset` aus.
Der Abgleich läuft währenddessen weiter (`TestLibsURLChangeWithHeldLeaseDoesNotBlockRefresh`).
Vor dem Job vergleicht der Vermittler den Lock erneut mit dem gespeicherten
Hash und leiht das Verzeichnis für den Lauf. Bei Abweichung oder fehlender
Leihe endet der Versuch mit `refused/state` (`TestLibsRunStartingDuringRemovalIsFailClosed`).
`TestLibsArg` prüft die Übergabe an Python. Die Sonde
`TestLibsStagingInvisibleAndImportPathOnlyFinished` prüft die Mount-Sicht.

**Compose und Sandbox (#1096):** Der vermittler mountet Volume `libs` als
`/libs` vollständig. Darin liegen `staging` (0700, vermittler und vorheriger Init) und
`ready` (fertige, geprüfte Locks). Die Sandbox mountet **ausschließlich**
`ready` desselben Volumes unter `/libs` (Compose-Langform `volume.subpath`,
zwingend `nocopy: true`).
Damit bleibt es bei genau **einem** zusätzlichen Sandbox-Mount, ohne
`noexec`, weil native `.so` mit `mmap(PROT_EXEC)` geladen werden. `/work` und
`/tmp` bleiben `noexec`. Die Bibliothekspfade des Skripts bleiben `/libs/<hash>`.
`internal/hygiene` prüft Subpath, nocopy, read-only und unbekannte Mount-Schlüssel
fail-closed; die Sonde prüft auch einen Rename mit identischer Inode.
Beim Verschieben zwischen Elternordnern benötigt Linux Schreibrecht am
Wurzelordner (Änderung von `..`). Nach der Manifestprüfung wird daher nur
dieser Ordner vorübergehend 0700, atomar umbenannt, am Ziel 0555 gesetzt und
mit beiden Elternordnern per fsync gesichert. Währenddessen ist der fertige
Inhalt für die Sandbox-UIDs (64000+n) unzugänglich; `ready` folgt erst danach. Bei
einem Fehler wird auch das bereits umbenannte Verzeichnis entfernt.

**Kaltstart:** Docker legt bei einem Subpath-Mount den Unterordner nicht aus
dem Image an. Der Init-Dienst `script-runner-init` mountet daher als 65532
das volle Volume, führt ausschließlich den kleinen Go-Unterbefehl `init-libs`
aus und endet. Dieser legt `ready` (0755) und `staging` (0700) idempotent an,
korrigiert ihre Modi und erhält vorhandene Inhalte; mit Plätzen auch
`platz-<n>` im Volume `sockets`. `network_mode: none`,
`read_only`, `cap_drop: [ALL]`, `no-new-privileges`, kein Store oder
Schlüssel sind verpflichtend. Die Sandbox hängt per
`depends_on: {script-runner-init: {condition: service_completed_successfully}}`
daran; der Betreiber-Einstieg `up -d script-runner` zieht diese Kette mit.
Der vermittler wartet nicht auf eine bereits gesunde Sandbox.

`nocopy: true` verhindert die zweite Docker-Falle: Bei leerem `ready` würde
Docker sonst den Image-Inhalt von `/libs` **in** `ready` kopieren und dort
zusätzliche Ordner `ready`/`staging` sichtbar machen. Der neue Docker-Fall
`TestFreshLibsVolumeStartup` verlangt zuerst `down -v` und ein nachweislich
fehlendes Volume. Er prüft Sandbox samt echten Abhängigkeiten **vor** einem
vermittler sowie separat den Betreiber-Einstieg: Init beendet mit 0, Sandbox
läuft, `/libs` ist exakt leer. Der alte Sondenaufbau mit `up` aller Dienste
konnte schon beim Anlegen des vermittlers vorbelegen; dessen `libs.Open`
entfernte die hineinkopierten Fremdordner später wieder und verdeckte den Fehler.

Engine ≥ 26 und Compose ≥ 2.35 bleiben Mindestversionen. Image und Compose
müssen gemeinsam aktualisiert werden. Bei bestehenden P1-Volumes: Stack
anhalten, Init aus der neuen Compose starten, die fertigen
64-Hex-Verzeichnisse nach `ready` verschieben; alte `.tmp`/`.wheel` verwerfen.
Alternativ das ableitbare Cache-Volume im Wartungsfenster neu anlegen.
Ein Image-Wechsel allein genügt nicht. `Open` entfernt beim Start private
Staging-Reste und prüft die fertigen Verzeichnisse wie bisher gegen ihr Manifest.
Es gibt keinen Kopierpfad zwischen Dateisystemen: Die ausgelieferte Compose
garantiert denselben Mount für Quelle und Ziel. Ein abweichender eigener
Aufbau mit EXDEV scheitert vor `ready`; niemals teilweise veröffentlichen.

**Bewusste Entscheidungen:**

- **Kein pyc vorab (B7 nicht gebaut):** pandas importiert ohne pyc in 1,2–1,4 s
  (Messung P0), weit unter 3 s. Siehe „Messung #1041 P0“.
- **Lock-Hash = SHA-256 der Datei-Bytes**, nicht eines normalisierten Inhalts:
  ein anderer Kommentar ergibt ein neues Verzeichnis, aber nie eine
  Verwechslung.
- **Fester Dateiname `requirements.lock`:** keine Pfad-Wahl, kein Suchen.
- **Prüfung des zentralen Zip-Verzeichnisses vor `zip.NewReader`:** Das
  Zip-Paket liest alle Verzeichniseinträge in den Speicher, bevor ein Eintrag
  geprüft ist; ohne diese Vorprüfung wäre der Speicher des vermittlers durch
  ein 256 MiB großes „Wheel“ nicht beschränkt.
- **`git cat-file` und große Blobs:** `batch.close` schließt zuerst die
  Standardausgabe; ein nicht gelesenes großes Objekt ließ git sonst auf einer
  vollen Pipe hängen.

**Stolperfallen:**

- Die Tests laufen auch als Nicht-Root (`--user 1000`): `libs/<hash>` ist
  0555, `t.TempDir` räumt das nicht auf; die Hilfen `tempDir`/`libsTempDir`
  tun es. Als root fällt eine fehlende Rechteprüfung nicht auf.
- `libs.Limits` ist in Tests absichtlich klein (Bytes); die Grenzen v1 stehen
  nur in `DefaultLimits`.
- Eine Änderung des Basis-Images braucht eine neue Messung der glibc
  (`TestLibsGlibcCeilingMatchesImage`).

## Taktgeber (#1039 Paket S1)

Verbindlich ist der Kernvertrag `docs/skript-zeitplaene.md` im Gateway-Repo
(Abschnitt „Vertrag zum S1-Beisteller“), dazu Plan v1, Delta v3 und SEC A1–A5
in JanuaPort/januaport#1039. Der Kern hält Zeitpläne, feste Eingabe und die
gewählte Identity; er entscheidet über Fälligkeit (eigene Uhr, 30 s Toleranz,
`last_fired_slot`) und pausiert selbst. Der Taktgeber im vermittler sagt nur
„Zeitplan X ist fällig, bitte prüfen“.

- **Eingang:** `schedules.json` neben `pins.json`, bei jedem Abgleich (2 s) neu
  gelesen: `{"version":1,"schedules":[{name,pin,commit,cron,timezone,enabled}]}`
  (Golden `contract/golden/script-runner-schedules.golden.json`, unverändert aus
  `cmd/jnpt/testdata/` des Gateway-Repos). Kein Token, keine Eingabe, kein
  Secret. Gelesen werden höchstens 1 MiB (`io.LimitReader`, SEC R4 H1; bis 1.7.0: 64 KiB).
  Fehlt die Datei → keine Zeitpläne. Ungültig (größer als 1 MiB, kaputtes JSON,
  unbekanntes oder fehlendes Feld, falsche Version, Daten danach, doppelter
  Name, eine ungültige Zeile) → **keine** Zeitpläne und einmal je Wechsel der
  Code `schedules_invalid`. Mehr als 1000 → die ersten 1000, Code
  `schedules_over_limit` mit `ignored=<n>`.
- **Zahl und Aufwand (#2371):** 1000 ist eine technische Decke (`contract.MaxSchedules`);
  der Läufer meldet sie als `max_schedules`, auch ohne Zeitpläne. Geparst wird nur bei
  geändertem Inhalt (Byte-Vergleich, `parseSchedules`): `Parse` lädt je Zeile die
  Zeitzone (1000 Zeilen: 20 bis 40 ms, 7 MB), der Abgleich danach kostet 3 bis 10 ms.
  `Parse` hängt nur vom Inhalt ab, deshalb kann der Zwischenstand nicht veralten; jeder
  Aufruf bekommt eine Kopie der Einträge. Fällige Termine lösen weiter je in einer
  Goroutine aus, ohne eigene Obergrenze: 1000 gleichzeitige Termine sind 1000
  gleichzeitige Aufrufe am Gateway (nicht unter Last gemessen). `tools/list` trägt die
  Zeitpläne mit; der Kern weist eine Antwort über 1 MiB ganz ab, Pins und Werkzeuge
  teilen sich diese Grenze mit ihnen (1000 längste Einträge: rund 300 KB).
- **Cron:** derselbe Parser wie der Kern (`robfig/cron/v3`, fünf Felder,
  Wochentags- und Monatsnamen), Pflicht-Zeitzone (IANA, nie `Local`),
  kleinster Abstand eine Minute (#2377, gemeldet als `min_interval_minutes: 1`) —
  dieselben Regeln wie `scriptschedule.parse`.
  `time/tzdata` ist eingebettet; das Image bringt keine Zonendateien mit.
- **Auslösen:** nur lokale Skript-Pins, `enabled:true` und Pin `ready` (wie in `tools/list`, also
  nie bei `isolation: invalid`) mit genau dem Commit des Zeitplans.
  `POST <JNPT_GATEWAY_URL>/api/plugin/script-runner/schedules/{name}/run`,
  kein Body, `Authorization: Bearer <runtime-key>` frisch aus der Datei
  (ohne Schlüssel kein Aufruf), Frist 35 s, keine Umleitung. Jeder Termin in
  einer eigenen Goroutine: Der Abgleich wartet nie auf das Gateway.
- **Antworten:** `200 {"end":…}` → `last_run` (der Termin, UTC) und `last_end`
  (feste Klasse, sonst `unknown`); `busy` zählt `skipped_busy`; `laeuft`
  (angenommen, wartet oder arbeitet noch, #2321) ist weder Fehler noch `busy`;
  `paused/token|pin` und `refused/pin|commit|state` spiegeln die Pause des
  Kerns (`state: paused`, `reason`). `409` → nur Code `schedule_refused` mit
  Zähler; Netzfehler, Frist, anderer Status → Code `schedule_failed`. Nie
  eine Wiederholung; der nächste Versuch ist der nächste Termin.
- **Ausgang:** `_meta["januaport.ai/runner"].schedules`, je Zeitplan genau
  `name`, `state` (`ready|paused|disabled`), `reason` (`token|pin|""`),
  `next_run` (nur bei `ready`), `last_run`, `last_end`, `missed`,
  `skipped_busy` — Golden `contract/golden/tools_list_schedules.json`, Form wie
  `scriptschedule.Observation` im Kern ohne das kerninterne `reported`.

**Invarianten (je eine Testzeile):**

1. **V1 bleibt.** Der Taktgeber öffnet keine Sandbox-Verbindung, belegt keinen
   Platz und schickt nie einen Job; `internal/ticker` kennt weder Netz noch
   Sandbox. Tests: `TestTickerHoldsNoSlotWhileGatewayRunsViaPathA` (der Kern
   ruft während des offenen Aufrufs Weg A — hielte der Taktgeber den Platz,
   käme `busy`), `TestTickerNeverSendsJobToSandbox` (wahrscheinlichste
   Verletzung: Job direkt über Weg C), `TestTriggerWithBusySlotDoesNotBlock`.
2. **Kein Nachholen im Läufer** (JanuaPort holt seit #2377 auf Wunsch selbst nach). Ausgelöst wird nur der jüngste Termin und nur in den
   ersten 25 s (unter der Kern-Toleranz von 30 s). Ältere zählen in `missed`.
   Termine vor dem ersten Abgleich eines Zeitplans (Neustart) kennt der
   Taktgeber nicht: weder Lauf noch Zählung. `TestNoCatchUpAfterGap`,
   `TestNoCatchUpAfterStart`.
3. **Je Termin höchstens ein Versuch.** Cursor (bis wohin bewertet) plus
   Merker `lastFired`; läuft die Uhr rückwärts, bleibt der Cursor stehen.
   `TestAtMostOneAttemptPerTermin`, `TestClockBackwardsDoesNotRefire`.
4. **Request ohne Body, Bearer = runtime-key, Schlüssel nie im Log.** Der
   Auslöser loggt gar nichts (Fehlertexte von `net/http` tragen die URL);
   geloggt werden nur feste Codes mit Zählern im Taktgeber. Keine Umleitung:
   `CheckRedirect` gibt die erste Antwort zurück, ein 307 ist ein Fehler, der
   Schlüssel erreicht kein zweites Ziel (SEC R4 H2).
   `TestTriggerRequestNoBodyBearerRuntimeKeyNeverLogged`, `TestTriggerFollowsNoRedirect`.
5. **fail-closed beim Lesen** (oben), auch über 1 MiB. `TestParseInvalidFailsClosed`,
   `TestInvalidSchedulesFileFailsClosedWithFixedCode`,
   `TestSchedulesFileOverOneMiBFailsClosed`, `TestThousandLongestRowsFitTheReadLimit`,
   `TestSchedulesParsedOnlyWhenContentChanges`.
6. **Nur lokal, bereit und aktiv löst aus.** `TestNotEnabledOrPinNotReadyNeverFires`,
   `TestCommitMismatchOrDisabledNeverTriggers`, `TestDesktopTickerNeverFiresAtHTTP`.
7. **Sommerzeit-Lücke:** Termine, die es an diesem Tag nicht gibt (Europe/Berlin,
   letzter Sonntag im März, 02:30), laufen nicht und zählen in `missed`.
   `TestDSTGapNoRunCounted`, `TestDSTGapEuropeBerlin`.
8. **`_meta.schedules` = Kernform, ≤ 1000, keine weiteren Felder**; die Antwort bleibt
   unter 1 MiB. `TestSchedulesGoldenMatchesCoreParser`,
   `TestReportAtMostThousandAndOnlyContractFields`,
   `TestToolsListWithThousandSchedulesFitsCoreResponseCap`, `TestMaxSchedulesReportedAtAdapter`.
9. **Frist 35 s, kein Wiederholen.** `TestTriggerDeadlineThirtyFiveSecondsNoRetry`.

**Bewusste Entscheidungen und Stolperfallen:**

- **Zustand nur im Speicher.** Kein Zeitplan-Zustand auf dem Volume: Nach einem
  Neustart beginnen `missed`, `skipped_busy`, `last_run` bei null; die
  Wahrheit über den letzten Lauf hält der Kern (`last_fired_slot`).
- **`reason` nur aus Antworten.** Ein Pin, der lokal nicht bereit ist oder
  einen anderen Commit trägt, ergibt `paused` mit leerem Grund — den
  Pausengrund bestimmt der Kern. Eine gespiegelte Pause bleibt, bis der Kern
  den Zeitplan deaktiviert und wieder aktiviert hat (Bestätigung); die
  Auslösung sperrt sie nicht (sonst bliebe sie nach einer schnellen
  Bestätigung hängen) — der Kern antwortet dann 409.
- **Sperr-Reihenfolge:** `toolsList` liest den Bericht des Taktgebers vor
  `m.mu`, `tickSchedules` liest die bereiten Pins vor `Tick`. Taktgeber-Mutex
  und `m.mu` werden nie verschachtelt.
- **Herbst-Rückstellung:** Ein Termin in der doppelten Stunde (02:30 am
  letzten Sonntag im Oktober) ist nach robfig zweimal fällig (00:30 und
  01:30 UTC), beim Kern ebenso. Der Taktgeber löst beide aus, jeden
  höchstens einmal (gemessen, kein eigener Test).
- **Uhr injizierbar** (`Config.Now`), Frist konfigurierbar
  (`Config.TriggerTimeout`, Standard 35 s); die Tests schlafen nicht auf
  Termine, sie setzen die Uhr.

## Ratifizierte Auslegungen (Vertrag Fassung 3)

Diese Auslegungen aus dem Bau von P2 hat LEAD in Fassung 3 bestätigt —
**ratifiziert (F3)**, damit Vertrag:

- `isolation: invalid` → sonst bereite lokale Skript-Pins werden als `pending` gemeldet
  (§5 „kein Pin ready“; das Gateway registriert nach §2(a) nichts). —
  ratifiziert (F3)
- `error_at` = `<pin-pfad>/<datei>:<zeile>`, relativ zum Repository. —
  ratifiziert (F3)
- Lauf-Token oder Lauf-ID fehlen oder sind falsch geformt → JSON-RPC-Fehler
  (Protokollverstoß). — ratifiziert (F3)
- `pins.json`: ungültiger Name oder Commit → `manifest_invalid`, ungültiger
  Pfad → `bad_path`. — ratifiziert (F3)
- Grenze v1 für lokale Skript-Pins: gepinnter Ordner ≤ 4 MiB und ≤ 1000 Dateien, sonst
  `manifest_invalid`. Mit `requirements` (#1041) gilt das für den Code ohne
  `wheels/`; die Wheels haben eigene Grenzen (`libs.DefaultLimits`). — ratifiziert (F3)
  Seit JanuaPort/januaport#2166 gelten auch höchstens 4096 besuchte Ordner (der
  Pin-Ordner zählt mit, ein mehrfach verwiesener Ordner je Besuch) und 64 Ebenen
  darunter, mit demselben Grund (`store.MaxDirs`, `store.MaxDepth`).
  Ordnerlisten (Baumobjekte, `store.MaxListingBytes` 4 MiB): Die Listen des
  Pin-Baums zählen **je Besuch** zusammen, jede Liste auf dem Weg zum Pin-Ordner
  gilt für sich, damit ein großes Wurzelverzeichnis keinen Pin sperrt (dort wird
  nur eine zur Zeit gehalten). Abgewiesen wird anhand der Größe im Kopf von
  `cat-file`, bevor der Inhalt gelesen ist; bei Paketen im Speicher an derselben
  Stelle (`objectSource.get`). `ListWheels` hält höchstens den Pin-Ordner und
  `wheels/`, je Liste begrenzt.
- OOM = SIGKILL, das nicht vom Wächter kam → `limit/memory`. — ratifiziert (F3)
- Fork-Bombe: runc → EAGAIN (`error/exception`, `BlockingIOError`), runsc →
  `limit/sandbox_lost`; beides zulässig. — ratifiziert (F3)
- `tools/list` trägt die Cache-Felder des SDK (`ttlMs`, `cacheScope`), das SDK
  setzt `resultType` und die Server-Info in `_meta`; P3 ignoriert sie im
  Abgleich wie der Draht-Test hier. — ratifiziert (F3)
- `/healthz` auf `0.0.0.0:8091` im Container, Host nur `127.0.0.1` — von SEC
  als Grenze angenommen (F3, SEC 5911712051). **Abgelöst durch
  JanuaPort/januaport#1069:** kein Host-Port mehr, `/healthz` nur im Container
  (Healthcheck) und aus dem internen Netz `jnpt_plugins`.

## Bewusste Design-Entscheidungen

- **Middleware statt registrierter Werkzeuge.** Das SDK beantwortet einen
  unbekannten Werkzeugnamen mit einem JSON-RPC-Fehler; der Vertrag verlangt
  `refused/pin` als Ergebnis. Die Middleware beantwortet `tools/list` und
  `tools/call` vollständig selbst; das SDK macht nur Transport und Protokoll.
- **Stateless-MCP.** Das Gateway öffnet je Aufruf eine frische Sitzung; der
  vermittler hält keinen Sitzungszustand.
- **`pins.json`, `desktop-pins.json` und Schlüssel bei jedem Abgleich lesen** (2 s). Das deckt „bei
  jeder Änderung“ und „alle 60 s“ ab und macht einen Neustart nach einem
  Schlüsselwechsel überflüssig. Die Prüfung an der Senke wird je
  (Name, Pfad, Commit) gecacht; vor jedem Lauf wird trotzdem neu gerechnet.
  Nicht gecacht werden vorübergehende Befunde (`verdict.transient`): ein Lesefehler
  von git, eine abgelaufene Frist, laufende Bibliotheksvorbereitung.
- **Frist je Pin im Abgleich** (JanuaPort/januaport#2166, `Config.PinLoadTimeout`,
  Standard 60 s, keine Umgebungsvariable). Gilt für Skript- und Desktop-Pins aus dem
  Git-Store. Ihr Ablauf beendet den `git`-Prozess; der Pin ist `pending`, wird nicht
  gecacht und im nächsten Abgleich neu geladen. Die Pins werden nacheinander geladen
  und erst zusammen veröffentlicht; die Frist begrenzt, wie lange ein Pin den
  Abgleich belegt. Speicher-Pins liest die Senke
  aus dem Paket im RAM; dort begrenzen die Ordner-, Tiefen- und Listengrenzen den Gang.
  Die Standard-Zweigfreigabe wird vor dem Cache und vor jeder Codeübergabe
  erneut gelesen, auch nach dem Warten auf eine Sandbox. Der Abholer prüft
  alle gewünschten Commits alle 5 s gegen einen frisch aufgelösten Kopf;
  ein Force-Push wird im nächsten erfolgreichen Prüfdurchlauf erkannt.
  Ein Ausfall erhält bisherige Freigaben für dieselbe Repository-URL;
  ausschließlich Exit 1 der Vorfahren-Prüfung widerruft diese Freigabe.
  Ein bereits laufendes Skript wird dadurch nicht nachträglich abgebrochen.
  `RetryAfter` verzögert
  nur fehlgeschlagene Downloads fehlender Wunsch-Objekte, nie die Auflösung
  oder den Fetch des Standard-Zweigkopfs oder die Prüfung gespeicherter Commits.
- **Eigene stdout-Pipe im Wächter** statt `StdoutPipe`: `cmd.Wait` schlösse
  sonst das Leseende, bevor die Ausgabe gelesen ist.
- **OOM = SIGKILL ohne Zutun.** Der vermittler sieht die cgroup der Sandbox
  nicht; ein Skript, das an SIGKILL stirbt, ohne dass der Wächter getötet hat,
  endet als `limit/memory`.
- **`error_at` repo-relativ** (`<pin-pfad>/<datei>:<zeile>`), damit die KI die
  Stelle im Repository direkt findet.
- **Health-Port 8091 im Container auf allen Adressen, ohne Host-Port**
  (seit JanuaPort/januaport#1069; vorher Host-Loopback nach dem Muster des
  Tunnel-Clients). Der Aktuator liest den Docker-Healthcheck statt einer
  Host-URL. **Grenze (von SEC angenommen, F3):** Aus `jnpt_plugins` (also vom
  Gateway) ist `/healthz` erreichbar und verrät nur bereit/nicht bereit —
  Antwort ausschließlich `ok` (200) oder `not ready` (503), jeder andere Pfad
  404 (Test `TestHealthBodiesAndOtherPaths404`).
- **Healthcheck mit `python3` aus dem Image** statt eines Health-Unterbefehls:
  kein neuer Code im vermittler, und das Image hat Python ohnehin (Sandbox).
  `-I` hält Umgebung und Arbeitsverzeichnis heraus. Er läuft als 65532 im
  read-only-Container; dass er kein `.pyc` ablegen kann, stört Python nicht.
- **Nutzer 65532 für vermittler und abholer:** Die Plugin-Ordner auf dem Host
  gehören 65532 mit 0750; `cap_drop: ALL` nimmt root die Leserechte. Die
  Sandboxen laufen als 64000+n (65533 nur noch für eine Compose vor #2321).
- **TOFU für den Host-Schlüssel** (`StrictHostKeyChecking=accept-new`,
  `known_hosts` im Store). Die Integrität hängt am Commit-Hash und an der
  Nachrechnung in der Senke, nicht am Kanal.

## Release (P4a)

- **Strecke:** `.github/workflows/script-runner-release.yml` im Repo-Root.
  Auslöser **nur** der Tag `script-runner-vX.Y.Z` (Schema im Job `unit`
  geprüft), den das Quality Gate setzt. Jobs: `unit` → `build` → `probes` und
  `scan` (parallel). Nach `probes` folgt `publish`, danach `basis`.
  Der Job `basis` zieht den geprüften Digest, sichert ihn mit Release-Tag und
  attestiert Archiv und `basis.json`. Nur dieser Job erhält `contents: write`
  für das GitHub-Release mit `--latest=false`. Siehe [Offline-Archiv](README.md#offline-archiv-für-den-linux-läufer)
  und `TestBasisRelease`.
- **Ein Build, per Digest, ohne Tag:** `build` pusht nur `linux/amd64` mit
  SBOM und Provenance `mode=max` nach `ghcr.io/januaport/script-runner`
  (`push-by-digest`). Im selben Job signiert `actions/attest-build-provenance`
  die Herkunft für den OCI-Index (`steps.build.outputs.digest`) und legt den
  Nachweis auch in GHCR ab. Nur `build` und `basis` erhalten dafür `id-token: write` und
  `attestations: write` ([Prüfung](README.md#build-provenance-prüfen)).
  Die Attestierung belegt nur die Herkunft (wer, welcher Ref), keine Freigabe:
  Sie entsteht vor den Sonden. Freigegeben ist nur ein Digest aus dem signierten
  Katalog oder mit Release-Tag; beide entstehen erst nach grünen Sonden.
  Erst `publish` setzt den Image-Tag `X.Y.Z` (kein
  `latest`) per `imagetools create` und prüft, dass er auf denselben Digest
  zeigt. Anlagen beziehen das Image nur per Digest aus dem signierten Katalog.
- **SEC C1 — geprüft = ausgeliefert:** `probes` zieht genau den gepushten
  Digest, vergleicht den Config-Digest des lokalen Images (aus `docker save`,
  unabhängig vom Image-Store des Runners — beim containerd-Store ist
  `docker inspect .Id` der Index-Digest, nicht die Config) mit `config.digest`
  der amd64-Plattform im Registry-Index und fährt dann `probe/run.sh` mit
  `P2_IMAGE=<repo>@<digest>`. Die Zusammenfassung des Laufs nennt Digest und
  Lauf-ID; beides gehört in den Kuratierungs-Nachweis (`CHANGELOG.md`).
  Gewählt statt „Build → Sonden → zweiter Build mit Push“, weil ein zweiter
  buildx-Lauf nicht zwingend dasselbe Image erzeugt.
- **SEC C2:** In `build` und `publish` (einzige Jobs mit `packages: write`)
  laufen nur `actions/*` und `docker/*`. Trivy läuft im Job `scan` ohne
  Schreibrecht als Binary mit gepinnter Version und SHA-256, bekommt das Image
  als Datei (kein Token) und legt den Bericht als Artefakt ab — **kein Gate**.
  Alle Aktionen sind per Commit-SHA gepinnt (Kommentar = Fassung).
- **Wächter:** `internal/hygiene/release_test.go` (Auslöser, Rechte je Job,
  Pinning, Build-Parameter, Reihenfolge, E6, Deskriptor, `.env.example`,
  gVisor-Pin). Er liest `.github/workflows/` im Repo-Root — die Unit-Tests
  brauchen deshalb den ganzen Checkout (siehe „Prüfen“).
- **CI-Auslöser (E6):** `script-runner.yml` läuft nur bei Push auf `main` und
  per `workflow_dispatch`; `secret-scan.yml` bleibt auf jedem Push und Pull
  Request (#787, öffentliches Repo).
- **Kuratierung:** Vorlage am Ende von `CHANGELOG.md`; je Image der benötigte
  Commit von Compose und Profil (E3) und die Lauf-ID der Sonden (C1).

## Messung #1041 P0 (Python-Bibliotheken: numpy und pandas)

Gemessen am 15.10.2026 mit `probe/measure-libs.sh` (Messkörper
`probe/p0/measure.py`; bleibt als Werkzeug im Repo, die Wheels werden zur
Laufzeit per `pip download` geladen und nie committet). Aufbau: das echte
Sandbox-Image (`python:3.12-slim` per Digest, Debian 13), die Grenzen der
Compose (512 MiB, 128 PIDs, 1 CPU, `read_only`, ohne Netz, unser Seccomp-Profil,
`/work` und `/tmp` `noexec`), die Bibliotheken als **Nur-Lese-Volume**. Wheels:
numpy 2.5.4, pandas 3.0.6, python-dateutil 2.9.0, six 1.17.0 (zusammen
27,8 MB als Wheels). Messhost: Docker Desktop/WSL2, Kernel 5.15, 32 CPUs, cgroup v1.

| Messwert | runc | runsc |
|---|---|---|
| glibc des Images | **2.41** (Debian 13) | nicht gemessen (kein gVisor lokal; `P0_RUNTIME=runsc-jnpt sh probe/measure-libs.sh` auf einem Host mit der Runtime) |
| Größe installiert (ohne pyc) | 95,8 MB (91,4 MiB), 2478 Dateien | nicht gemessen |
| Größe installiert (mit pyc) | 136,7 MB (130,4 MiB), 4325 Dateien | nicht gemessen |
| Import numpy, ohne pyc (5 Läufe) | Median 0,58 s (0,51–0,62) | nicht gemessen |
| Import numpy, mit pyc | Median 0,49 s | nicht gemessen |
| Import pandas, ohne pyc (5 Läufe) | Median 1,33 s (1,16–1,37) | nicht gemessen |
| Import pandas, mit pyc | Median 0,62 s (0,60–0,82) | nicht gemessen |
| `compileall` (65532) für alles | 5,5 s inkl. Container-Start | nicht gemessen |
| Maximaler RSS, Import pandas | 82 MiB ohne pyc, 71 MiB mit pyc | nicht gemessen |
| Maximaler RSS, Arbeitslast | 80 MiB (ohne pyc), 72–74 MiB (mit pyc) | nicht gemessen |
| Threads = cgroup-PIDs nach Import, ohne Deckel | **32** (= CPUs des Hosts: `cpus: 1` ist eine Quote, keine Zuordnung, OpenBLAS startet je Host-CPU einen Thread) | nicht gemessen |
| Threads = cgroup-PIDs mit `OPENBLAS_NUM_THREADS=1`, `OMP_NUM_THREADS=1` | **1** | nicht gemessen |
| Arbeitslast: 10 000 Zeilen, `groupby` (50 Gruppen), JSON | 6–8 ms; Lauf gesamt 0,91–0,96 s ohne pyc, 0,35 s mit pyc | nicht gemessen |

Messung im Prozess (`time.perf_counter`), ohne Interpreter-Start und
Container-Start. Der Seiten-Cache des Hosts wurde nicht geleert; „kalt“ heißt
hier: neuer Prozess, keine pyc-Datei (das Volume ist read-only, `sys.dont_write_bytecode`
gilt ohnehin), jeder Lauf übersetzt die Module neu. Der erste Lauf einer Reihe
unterscheidet sich nicht auffällig vom Median.

**Entscheidungen aus P0:**

- **Kein pyc vorab (B7 entfällt).** Der Import von pandas ohne pyc liegt bei
  1,2–1,4 s, weit unter der Schwelle von 3 s, und der Lauf gesamt bei unter
  1 s. Der 25-s-Rahmen ist nicht berührt. Ein `compileall` im vermittler wäre
  eine zusätzliche Ausführung von Python auf fremdem Archivinhalt und 41 MB
  mehr Platte für 0,7 s Gewinn. **Wiedervorlage:** Messen auf der Referenz-VM
  (langsamere CPU als der Messhost) und unter runsc; liegt dort pandas ohne pyc
  über 3 s, kommt B7 nachträglich (SEC-Auflage B7, privates `/libs/staging/<hash>.tmp`, Timeout,
  Nutzer 65532, danach `.jnpt-manifest` auch über die pyc).
- **`childEnv` setzt `OPENBLAS_NUM_THREADS=1` und `OMP_NUM_THREADS=1`.**
  Ohne Deckel startet schon `import numpy` so viele Threads wie der Host CPUs
  hat (hier 32 von 128 erlaubten PIDs); auf einem Host mit ≥ 120 CPUs ginge die
  Sandbox am `pids_limit` zugrunde. Mit Deckel ist es ein Thread.
- **glibc-Obergrenze für die Tags: 2.41** (`libs.MaxGlibcMinor`). Die
  manylinux-Tags der Wheels (`manylinux_2_28`, numpy 2.x: `2_27`/`2_28`) liegen
  darunter. Ein Wechsel des Basis-Images verlangt eine neue Messung; die Sonde
  `TestLibsGlibcCeilingMatchesImage` vergleicht die Konstante mit dem Image.
- **Grenzen v1 unverändert** (300 MiB und 30 000 Dateien je Lock, 2 GiB gesamt):
  numpy plus pandas belegen 91 MiB und 2478 Dateien, also rund ein Drittel
  der Größe und ein Zwölftel der Dateizahl. **Nicht nahe an einer Grenze.**
- **`libs` ohne `noexec`:** Native `.so`-Dateien werden mit `mmap(PROT_EXEC)`
  geladen; das geht nicht von einem `noexec`-Mount. `/work` und `/tmp` bleiben
  `noexec`. Das Volume ist read-only und für die Sandbox nicht beschreibbar.
- **Nicht gemessen:** runsc (kein gVisor lokal), Seccomp-Abweisungen unter
  Last (der Import löste keine Abweisung mit Folgen aus, ein Fehler wäre als
  `ImportError` aufgefallen), Messung auf der Referenz-VM.

## Stolperfallen (aus der Messung P0 und dieser Umsetzung)

- **S2:** runsc ignoriert das Seccomp-Profil ohne `--oci-seccomp` (Modus 0).
- **runsc braucht `--host-uds=open`** (gemessen in P2, Vertrag F3 B1): Ohne
  das Flag verweigert gVisor die Verbindung zu einem Unix-Socket, den ein
  Prozess außerhalb der Sandbox angelegt hat (`ECONNREFUSED`) — die Sandbox
  kommt nie in einen Platz. `open`, nicht `all`: nur Öffnen eingehängter Sockets,
  kein Anlegen; die Grenze ist die Mount-Liste (R9-Sonde: nur die erwarteten
  Mounts, seit #1041 Socket-Ordner und `/libs`; `/run/script-runner` enthält
  genau `sandbox.sock`, seit #2321 den des eigenen Platzes).
- **Eigener Runtime-Name `runsc-jnpt`** (SEC-Bedingung zu B1):
  `runtimeArgs` gelten für jeden Container, der den Runtime-Namen nutzt. Ein
  eigener Eintrag `runsc-jnpt` mit `["--oci-seccomp", "--host-uds=open"]`
  (`deploy/daemon.json.example`), `JNPT_SCRIPT_RUNNER_RUNTIME=runsc-jnpt`; ein
  vorhandenes `runsc` des Betreibers bleibt unberührt. Wächter:
  `TestDaemonJSONExample`, `TestDocsUseOwnRuntimeName`.
- **Seccomp 2 ist unter Docker Desktop kein Beweis für das eigene Profil:**
  Dort meldet auch `seccomp=unconfined` Modus 2 (der Container erbt einen
  Filter der VM); unter runsc ist unconfined = 0. Deshalb der
  Profil-Selbsttest (B2); die Sonden prüfen Standardprofil und unconfined →
  `invalid`, unser Profil → bedient.
- **G1:** gVisor verbraucht selbst Host-PIDs; eine Fork-Bombe endet dort als
  `limit/sandbox_lost`, unter runc als EAGAIN (`error/exception`,
  `BlockingIOError`). Deckel 128.
- **G2:** tmpfs ohne `mode/uid/gid` ist nach einem Neustart root:755.
- **B1:** dockerd verdoppelt den Restart-Backoff für Instanzen < 10 s; der
  Wächter hält jede Pool-Instanz ≥ 10,5 s ab Start. Folge: ≈ 6 Läufe je Minute und Platz in
  Folge; ist kein Platz frei, bekommen Aufrufe `busy`.
- **gVisor und `/proc/1/fd`:** Das Auflisten der fd-Nummern von PID 1 ist unter
  runsc trotz `PR_SET_DUMPABLE 0` möglich, das Öffnen nicht (M2 hält).
- **`restart: always` startet denselben Container neu** (M3): „frisch“ heißt
  „neu gestartet mit leerem tmpfs“.
- **CRLF:** `.gitattributes` erzwingt LF; `run.sh`, Dockerfiles und Golden-Dateien
  brechen sonst in einem Windows-Checkout.
- **Das Netz `jnpt_plugins` muss vor `up` existieren.** Es gehört der
  Kern-Compose (external hier). Fehlt es, scheitert `up`; der Aktuator prüft
  deshalb vor dem Pull jedes externe Netz und bucht `unprovisioned` (ab
  Fassung 3). Die Sonden legen ein eigenes `<prefix>-plugins` mit
  `--internal` an (`probe/run.sh`); der Test-Läufer hängt dort mit Alias
  `jnpt` und für den Modul-Download zusätzlich an `<prefix>-out`.
- **E1 — relativer Profilpfad:** Der Aktuator ruft
  `docker compose --env-file … -f /opt/jnpt/plugins/script-runner/docker-compose.yml`
  ohne `cd` auf, systemd mit cwd `/`. Compose (gemessen v2.33.0 und v5.5.1)
  liest `seccomp=./seccomp/…` beim Anlegen gegen das **Projektverzeichnis**,
  nicht gegen das cwd; `compose config` zeigt den Pfad trotzdem unaufgelöst
  (`./seccomp/…`) — `config` ist also kein Beleg. Die Sonde
  `TestE1SeccompProfileFromProjectDirWithCwdRoot` legt die Sandbox mit cwd `/`
  an und vergleicht das Profil im Container mit der Datei. Den Pfad deshalb
  **relativ** lassen: ein absoluter Pfad bräche Sonden und lokale Läufe.

## Prüfen

```sh
# Unit-Tests (in einem Linux-Container; auf Windows hängt lokales go test)
# aus dem Repo-Root: der Release-Wächter liest .github/workflows/
docker run --rm -v "$PWD":/repo -w /repo/script-runner golang:1.27.5 go test ./...
python3 script-runner/seccomp/derive.py --check
# Messung P0 (Python-Bibliotheken); P0_RUNTIME=runsc-jnpt auf einem Host mit gVisor
sh script-runner/probe/measure-libs.sh
# Fuzz am Lock-Parser (Seeds laufen schon in go test)
docker run --rm -v "$PWD":/repo -w /repo/laufkern golang:1.26.12 go test -run xxx -fuzz FuzzParseLock -fuzztime 60s ./libs/
# Docker-Sonden gegen den echten Stack (P2_PREFIX, Standard p2-928, räumt Stacks auf)
sh script-runner/probe/run.sh   # lädt numpy/pandas als Wheels per pip in einem Hilfscontainer; P2_WHEELS_DIR=<Ordner> nimmt vorab geladene Wheels
# mit eigenen Container- und Netznamen für parallele Prüfaufträge
P2_PREFIX=jnpt1083p2 sh script-runner/probe/run.sh
# gegen ein fertiges Image (so fährt es die Release-Strecke)
P2_IMAGE=ghcr.io/januaport/script-runner@sha256:… sh script-runner/probe/run.sh
# Workflows
docker run --rm -v "$PWD":/repo -w /repo rhysd/actionlint:latest
```

## Apphost: eigener Dienst und eigene Vertrauensgrenze

`internal/apphost` ist ein zusätzlicher HTTP-Adapter. Er verwendet die geprüfte
S4b-Bibliothek `gitobjects.Objects` (ruft `Verify` auf), verändert aber weder
Speicher-Abholer noch Vermittler oder Senke. Konfiguration, Paket-/Login-Vertrag
und Betriebsgrenzen stehen im README-Abschnitt „Browser-Apps mit apphost“.

Die Kernzusage wird am realen HTTP-Adapter mit unabhängig erzeugten
`gitobjects.v1`-Paketen geprüft: ein verändertes Blob oder ein fremder App-Pfad
liefert keine Datei. RAM-Sitzungen verhindern, dass beliebige Browser-Cookies
als Anmeldung gelten. Die Anmeldung ist zustandslos: Der Verifier liegt nur im
hostgebundenen Login-Cookie mit fünf Minuten Laufzeit, ohne serverseitige Login-Tabelle.
Vor Exchange werden Cookie-Pflicht und Verifier-Form geprüft. Der Kern prüft
App, S256(Verifier), Einmaligkeit und die 60 Sekunden Laufzeit des Codes.
App-Tokens werden separat geprüft: `jnptapp_<26>.<26>`, genau ein Punkt,
beide Hälften je genau 26 Zeichen aus `[A-Za-z0-9_-]` (Kern: zweimal
`crypto/rand.Text()`, Base32). Dieselbe Prüfung gilt im Callback vor Cookie und
RAM-Eintrag sowie in `session()` vor der RAM-Bindung, auch für `/mcp` und Logout.
`http.SetCookie`, Cookie-Lesen und MCP-Bearer erhalten das Token bytegleich.
`opaque` bleibt `[A-Za-z0-9_-]{43,256}` für `jnptapphost_` und Login-Verifier;
ein Punkt wird dort weiterhin abgewiesen.
Paketdaten und Sitzungen liegen ausschließlich im RAM; ein Neustart löscht die
Sitzungen, verhindert aber keinen Callback mit noch gültigem Code und Cookie.
Die ETag-Abfrage erfolgt je App frühestens fünf Sekunden nach Abrufabschluss;
404 und Fehler geben keine alte Fassung frei. Pro App läuft höchstens ein Abruf,
wartende Anfragen teilen das Ergebnis und können unabhängig abbrechen, auch der
erste Anfrager. Der Flight verwendet `context.WithoutCancel` plus eigene feste
30-Sekunden-Frist; Anfrageabbrüche schreiben kein Fehlerergebnis in den Cache. Während
Netzabruf und Paketprüfung bleibt der globale Mutex frei, andere Apps werden nicht
blockiert. Laufende Abrufe zählen zur Cache-Grenze und werden nicht verdrängt.
Die Sitzungstabelle bleibt auf 4096 Einträge begrenzt: zuerst abgelaufene entfernen,
bei weiter voller Tabelle den frühesten Ablauf verdrängen, statt Anmeldungen mit
503 zu sperren. Das Erneuern eines vorhandenen Tokens verdrängt keine andere Sitzung.
Der Widerruf beim Abmelden hängt nicht am Browser (#2307): `context.WithoutCancel` plus
eigene 10-Sekunden-Frist (`revokeTimeout`). Die lokale Sitzung ist vorher gelöscht, ein
abgebrochener Widerruf ließe sich deshalb nicht wiederholen.

**`/mcp`-Proxy ohne 30-s-Grenze (#1424):** Der Proxy hat einen eigenen `proxyClient`
ohne `Client.Timeout`; der 30-s-`client` bedient nur Paketabruf und Anmeldung.
Die Frist kommt über `context.WithTimeout(r.Context(), proxyTimeout)`: Standard
`defaultProxyTimeout` = Wandzeit-Decke des Vertrags (`max_wall_s` 86400) plus eine
Minute, überschreibbar über `Config.ProxyTimeout` (Tests). Ein Abbruch des Browsers
bricht den Upstream ab. `newProxyTransport` baut auf `newTransport` (kein
Umgebungs-Proxy, derselbe explizite TCP-Dialer, keine Redirects, Ziel nur
`Config.GatewayURL`) und setzt nur `ResponseHeaderTimeout` auf die Proxy-Frist —
kein zweiter, ungeprüfter Netzweg. Ein Kopierfehler von `io.Copy` nach dem
Header-Versand wird als `apphost_proxy_copy_failed` mit fester Ursache
(`browser_gone`, `deadline`, `upstream`) geloggt, nie mit Inhalt, Token oder
Query; der Status lässt sich dann nicht mehr ändern, der Browser sieht den bis
dahin gelieferten Teil. Der `/mcp`-Proxy flusht nicht je Ereignis (kein
Streaming-Versprechen über die Vollständigkeit hinaus).

**Geheimnisprüfung und Ablehnung (#1942):** `secretrules.go` führt sieben benannte Regeln in fester Reihenfolge:
`openai` (`sk-…{20,}`), `aws` (`AKIA|ASIA` + 16), `github` (`gh[pousr]_…{36,}` und `github_pat_…{60,}`),
`slack` (`xox[abprs]-…{10,}`), `jnpt` (`jnpt[a-z0-9]*_…{20,}`), `pem_key`, `pem_cert`. Jede Regel außer PEM
verlangt vorn eine **Wortgrenze** `(?:^|[^A-Za-z0-9_-])`: `mask-image`, `task-list`, `desk-top` treffen nicht
über ihr `sk-`. Bei `openai`, `slack` und `jnpt` muss der Treffer mindestens eine Ziffer **oder** einen
Großbuchstaben enthalten (A2, Nachprüfung im Code, RE2 hat keine Lookaheads), damit lange Bezeichner wie
`.sk-loading-spinner-container` oder `jnpt_app_config_loader_module` nicht treffen. Bewusst hingenommen: ein
rein kleingeschriebener Schlüssel ohne Ziffer fällt durch; echte Schlüssel sind Base62. Das Netz fängt Versehen,
kein absichtlich zerlegtes oder kodiertes Geheimnis. Ein abgewiesener Kandidat verdeckt spätere Treffer nicht.
Geprüft wird jede Datei des Pakets, **auch `jnpt.app.json`** (vor dem Ausschluss von der Auslieferung, A5), `.map` und `.json`.
`contract/golden/app_geheimnisregeln.json` (Eingabe in Teilen, damit kein geheimnisförmiges Literal im Repo liegt,
synthetische Werte) ist die Quelle; der Kern übernimmt sie bytegleich, in beiden Repos fährt ein Test sämtliche Vektoren.
Neue Regel oder Form gehört mit Positiv- und Negativ-Vektor in die Datei.

`loadPackage` gibt bei inhaltlicher Abweisung (Geheimnis, `active_markup`, `mime`, `mode`, `bytes`, `files`,
fehlende `index.html` als Regel `required`) `*RejectedError{Datei, Regel}` zurück, nie den Treffertext, keinen
Ausschnitt, keinen Offset. Integritätsfehler (`gitobjects.Objects`/`Verify`, fremder Pfad), Baumfehler, falscher
ETag und jeder Status außer 200 sind **kein** `RejectedError`. In `fetchPackage` gilt (A3): Nur bei
`RejectedError` und vorhandener alter Version (`old.files != nil`) liefert der Host die alte Version weiter aus
(200) und fragt beim nächsten Abruf (frühestens nach fünf Sekunden) erneut an; ohne alte Version und bei allen
anderen Fehlern bleibt es bei 503. Ein Paket über `maxPackageBytes` (20 MiB, #2245) gilt als inhaltliche
Abweisung mit der Regel `package_bytes` und leerem `file`: Es wird nicht geprüft, weil der Behälter nur 256 MB hat. Aus demselben Grund
lesen und prüfen höchstens `maxLoads` (2) Abrufe zugleich; weitere warten innerhalb von `packageFlightTimeout`, danach
503 wie bei jedem Abruffehler. Der Abruf selbst (Anfrage, 304, 404) wartet nicht. Eine gestoppte App (404) verliert ihre alte Version und bekommt sie nie zurück.
Log (A4): `app_package_rejected app= file= rule= serving=<alter Commit> wanted=<neuer Commit>`, nie der Wert;
je App und abgewiesenem Commit höchstens einmal je `rejectLogWindow` (eine Stunde), `Host.rejected` hält je App
den letzten geloggten Commit und wird bei erfolgreichem Laden geleert. Integritätsfehler loggen
`app_package_integrity app= wanted=` (ungedrosselt wie bisher). Folge: Der Host zeigt eine andere Version als der
Live-Zeiger des Kerns, bis jemand handelt; der Kern prüft deshalb früh (anderes Repo).

| Invariante | Adaptertest |
|---|---|
| Geheimnisregeln: Tabellen „trifft nicht“/„trifft“, Mindestlängen, Wortgrenze, A2, Golden-Vektoren (#1942) | `TestSecretRulesIgnoreOrdinaryNames`, `TestSecretRulesNeedDigitOrUppercaseForNamedPrefixes`, `TestSecretRulesBoundaryInFront`, `TestSecretRulesMatchRealShapesInEveryContext`, `TestSecretRulesMinimumLengths`, `TestSecretRulesRejectedCandidateDoesNotHideRealOne`, `TestSecretRulesGoldenVectors` |
| Paket über 20 MiB wird ungeprüft abgewiesen, die alte Version läuft weiter (#2245) | `TestOversizedPackageKeepsServingOldVersion`, `TestOversizedPackageWithoutOldVersionStays503`, `TestPackageLimitIsExact` |
| Höchstens zwei Pakete werden zugleich gelesen und geprüft, Wartende kommen danach dran oder enden mit der Frist (#2245) | `TestAtMostTwoPackagesLoadAtOnce`, `TestWaitingForLoadSlotEndsWithDeadline`, `TestLoadSlotCoversVerification` |
| Typisierte Abweisung ohne Wert, auch für `jnpt.app.json` (A5); Integritätsfehler ist ein anderer Fehler | `TestLoadPackageRejectionIsTypedAndCarriesNoValue`, `TestLoadPackageIntegrityFailureIsNotAContentRejection` |
| Alte Version bei inhaltlicher Abweisung, 503 bei Integrität und Abruf, 404 nie alt, Log ohne Wert und gedrosselt (A3, A4) | `TestContentRejectionKeepsServingOldVersionAndRetries`, `TestRejectionLogNeverContainsTheValue`, `TestRejectionWithoutOldVersionStays503`, `TestIntegrityAndFetchErrorsNeverServeOldVersion`, `TestStoppedAppNeverGetsTheOldVersion`, `TestRejectionLogIsThrottledPerAppAndCommit` |
| Hash und Pfad | `TestInvariant1VerifiedPackageAtHTTP` |
| Lade-Regeln einschließlich Grenzen und Geheimnis-Mustern | `TestInvariant2LoadRulesAtHTTP` |
| Exakter App-Host | `TestInvariant3HostAtHTTP` |
| Login-Cookie und Verifier-Form vor Exchange | `TestInvariant4BrowserBindingAtHTTP` |
| App-Token-Präfix, genau ein Punkt, Alphabet und 26/26-Grenzen im Callback sowie Sitzung, MCP und Logout; ungültige Form auch bei vorhandenem RAM-Eintrag abweisen | `TestAppTokenFormAtHTTP` |
| Echtes Base32-App-Token unverändert durch Callback → Set-Cookie → Cookie → Sitzung → MCP-Bearer | `TestAppTokenCallbackCookieSessionAndMCPAtHTTP` |
| Punkt bleibt für Apphost-Schlüssel und Login-Verifier gesperrt | `TestAppTokenDotDoesNotRelaxOtherFieldsAtHTTP` |
| Zustandsloser Callback, Code-Bindung und Einmaligkeit im Kern-Stub | `TestF2StatelessCallbackCoreBindingAtHTTP` |
| 5000 anonyme Navigationen sperren keine Anmeldung; frühesten Sitzungsablauf verdrängen | `TestF2AnonymousNavigationsCannotExhaustLoginAtHTTP`, `TestF2SessionCapacityEvictsEarliestAtHTTP` |
| Paketabrufe je App zusammenfassen, andere Apps nicht blockieren | `TestH2PackageFetchIsolationAndCoalescingAtHTTP` |
| Erster Anfrager bricht unabhängig ab, Cache bleibt nutzbar; eigene Flight-Frist 30 s | `TestFlightFirstCallerCancellationAtHTTP`, `TestFlightOwnDeadlineAtHTTP` |
| App ausschließlich aus dem Host | `TestInvariant5AppFromHostAtHTTP` |
| Cookie- und CSP-Literale, begrenzte Sitzungsdauer | `TestInvariant6CookiesAndCSPAtHTTP` |
| Origin, Headerfilter, Bodygrenze, 401 und Geheimnisfreiheit | `TestInvariant7ProxyAtHTTP`, `TestLogsNeverContainCredentialsOrQuery` |
| `/mcp` ohne 30-s-Grenze: langsame Header und verzögerter Körper kommen vollständig an; Frist ist die Obergrenze; Browser-Abbruch bricht den Upstream ab; Kopierfehler geloggt ohne Inhalt; gleiche Netz-Vorgaben wie der Paket-Client (#1424) | `TestProxySlowHeadersOutlastPackageClientDeadline`, `TestProxySlowBodyArrivesComplete`, `TestProxyDeadlineBoundsHeaderWait`, `TestProxyBrowserAbortCancelsUpstream`, `TestProxyCopyFailureIsLoggedWithoutContent`, `TestProxyCompleteCallLogsNoCopyFailure`, `TestProxyClientKeepsNetworkRestrictions`, `TestProxyDefaultDeadlineCoversContractMaxWall`, `TestProxyTransportExplicitTCPUnderMultipathEnvironment` |
| Getrennte Listener und Abmeldung | `TestStaticLogoutAndRelaySeparationAtHTTP` |
| Widerruf beim Abmelden kommt auch bei getrenntem Browser am Kern an; eigene Frist 10 s (#2307) | `TestLogoutRevokeSurvivesBrowserDisconnectAtHTTP`, `TestLogoutRevokeIsSentAfterEarlyDisconnect`, `TestLogoutRevokeOwnDeadlineAtHTTP` |
| ETag, Widerruf und Schlüsselrotation | `TestCacheETagRevocationAndKeyRotationAtHTTP` |
| Genau Apps-Netz, genau ein Schlüsselmount, Box-Gleichheit | `TestInvariant10ApphostNetworkAndMounts` |
| Wirkliche Netztrennung und Caddy | `TestInvariant10RealNetworkIsolation`, `TestInvariant11RealCaddy` (Docker-Probe) |

`probe/mutate_apphost.py --docker` führt für jede Mutation die **volle**
Apphost-Paketsuite aus und stellt die Originaldatei im `finally` wieder her.
Jede Probe muss durch einen ausgeführten Test scheitern; reine Buildfehler
zählen nicht. Die Caddy-Probe benötigt den echten Container `caddy:2.11.7`.

### SEC-Bedingungen für Apphost

C-1: SameSite ist nur zweite Schicht; App- und Gateway-Hosts können same-site
sein. Origin plus X-Jnpt-App plus CSP bilden die Grenze. Apphost erzeugt und
übernimmt nie Access-Control-Antwortheader (`TestC1NoCORSOnAnyResponse`).
C-2: Callback-Ziel ist das Literal `/`, der vollständige Kopfsatz einschließlich
no-referrer gilt auch dort (`TestC2CallbackHasLiteralRefreshAndSecurityHeaders`).
C-3: 32 Byte crypto/rand für den Cookie-Verifier, beide __Host-Cookies ohne Domain,
Path=/ und Secure (`TestC3VerifierEntropyAndHostCookies`).

I-1: exec-Form direkt auf das Binary. I-2: explizites TCP an beiden Listenern und
am Dialer, unabhängig von einem entgegenstehenden GODEBUG; Compose setzt
multipathtcp=0 (`TestI1ApphostExecAndI2Environment`,
`TestI2ExplicitTCPUnderMultipathEnvironment`). I-3: CI prüft mit gepinntem
Govulncheck das aus dem gebauten Image entnommene Binary (`TestI3BinaryVulnerabilityCheck`).
Die korrigierten Abhängigkeiten x/net und edwards25519 werden durch die vollständige
Suite einschließlich S4b-Vertragsprüfung abgesichert; S4b-Laufzeitcode bleibt unverändert.

H-1: Syntaxprüfung vor Relay-Aufruf; ungültig ergibt 403 ohne Body oder Gateway-Aufruf,
zulässig wird nur domain weitergereicht (`TestH1RelaySyntaxAndOnlyDomainAtHTTP`).
Öffentliche Zertifikate veröffentlichen App-Namen in CT-Logs: keine Kunden-,
Personen- oder Projektnamen; interne Box-Zertifikate sind ausgenommen.

Caddy wird über zwei optionale Imports aktiviert: apps-global.d im globalen Block,
apps.d auf Site-Ebene. Der benannte app_login_log filtert code auch am Callback;
Cookie-/Authorization-/Set-Cookie-Header werden nicht geloggt. Der explizite
Caddy-Fehlerhandler verhindert auch den Code-Abfluss bei unerreichbarem Apphost;
Entfernen dieses Handlers wird an der echten Caddy-Instanz rot geprüft. Die Box-Kopien sind
bis auf tls internal gleich. `probe/apphost.ps1` prüft die wirklichen Imports,
leere Verzeichnisse, Zertifikatsfreigabe über das Relay, Logfilter, Upstream und
Netztrennung mit Caddy 2.11.7. Die Mutation ohne delete code muss dabei die volle
Apphost-Suite rot machen; ein Syntaxfehler allein zählt nicht.
