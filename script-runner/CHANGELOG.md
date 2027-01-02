# Changelog — script-runner

## Unveröffentlicht

- **JanuaPort/januaport#2377** — Zeitpläne ab einer Minute Abstand. Der Läufer meldet
  `min_interval_minutes: 1`; JanuaPort legt Server-Pläne unter fünf Minuten erst mit dieser Meldung an.
  Reihenfolge: zuerst den Läufer, dann das Gateway. **Vor einem Rückschritt** die Abstände auf mindestens
  fünf Minuten setzen, sonst verwirft der alte Läufer die ganze `schedules.json`.

- **JanuaPort/januaport#2378** — Nennt das Manifest kein `timeout_s`, meldet der Läufer neben der 25 jetzt
  `timeout_default: true`. Ein Gateway mit #2378 gibt Zeitplänen und Kettenschritten dann 1 Stunde statt 25 Sekunden;
  ein älteres Gateway überliest das Feld. Eine gesetzte 25 bleibt 25.

- **JanuaPort/januaport#2378** — `script-runner compose --speicher-je-platz 512|1024|2048`: Speicher je Skript in
  festen Stufen (CPU 1/2/2, `/work` 64/128/256 MiB). Platzzahl und Speicherschutz rechnen mit; ohne Angabe ist
  die Datei byte-gleich wie bisher. 1024 und 2048 brauchen mindestens 2 CPU-Kerne
  ([README](README.md#speicher-je-platz)). Nur zusammen mit dem Abbild, das die Datei erzeugt hat.

## 1.8.0 — 2027-01-02 (JanuaPort/januaport#2371)

- **JanuaPort/januaport#2371** — Der Läufer nimmt 1000 Zeitpläne statt 20 und liest `schedules.json` bis 1 MiB statt
  64 KiB. Er meldet die Zahl als `max_schedules`; mehr als 20 legt erst ein Gateway mit #2371 an, ein älteres
  Gateway überliest den Schlüssel. Bei unverändertem Inhalt wird die Datei nicht neu geparst.
  **Vor einem Rückschritt auf 1.7.0 oder älter** die Zeitpläne auf höchstens 20 verringern: Ein alter Läufer
  verwirft eine Datei über 64 KiB ganz, dann läuft kein Zeitplan ([README](README.md#betrieb)).

## 1.7.0 — 2026-12-31 (JanuaPort/januaport#2321, #2334, #2346, #2202, #2307, #2339)

**Reihenfolge:** zuerst das Gateway ab 1.26.0, dann diesen Skript-Läufer mit Image und Compose zusammen. Die Plätze vergibt erst das Gateway ab 1.26.0 (JanuaPort/januaport#2321).

**Beim Update: Die neue `docker-compose.yml` muss mit ausgerollt werden, ein
neues Image allein genügt nicht.** Mit alter Compose läuft der Läufer wie bisher
mit einem Platz. Zurück auf eine ältere Fassung geht nur mit Image und Compose
zusammen, und mit `up -d --remove-orphans`.

- **JanuaPort/januaport#2346** — Die Zahl der Plätze ist wählbar, 1 bis 1000. `script-runner compose
  [--plaetze auto|<n>]` schreibt die vollständige `docker-compose.yml`; `auto` rechnet aus dem
  Arbeitsspeicher. Die ausgelieferte Datei hat weiter acht Plätze. Alle Sandboxen laufen als
  Nutzer 64001 aufwärts (in veröffentlichten Fassungen: 65533). `mem_limit` und `GOMEMLIMIT` des
  Vermittlers wachsen ab neun Plätzen mit der Zahl (512 MiB plus 128 MiB je Platz), `cpu_shares` je Platz sinkt ab
  neun Plätzen. Ab dem neunten gleichzeitigen Lauf verlangt der Speicherschutz je Lauf 128 MiB
  zusätzlich. Wirkung beim Betreiber: nur, wer eine andere Zahl will, erzeugt die Datei neu, und
  dann nach jedem Update ([README](README.md#zahl-der-plätze)).

- **JanuaPort/januaport#2334** — Unter Last konnte einem Ergebnis das Ende fehlen, und der Lauf
  meldete trotzdem `ok`. Beide Wächter beenden jetzt nach dem Skript erst alle übrigen Prozesse und
  liefern dann die Ausgabe vollständig aus (höchstens 10 s). Gelingt das nicht, endet der Lauf als
  `limit/sandbox_lost`. Wirkung beim Betreiber: keine; Kindprozesse, die ein Skript laufen lässt,
  enden jetzt sofort mit ihm statt bis zu 200 ms später.

- **JanuaPort/januaport#2321** — Skripte laufen gleichzeitig: je Platz ein getrennter
  Container mit eigener Nutzerkennung und eigenem Socket. Dasselbe Skript läuft nur dann neben sich
  selbst, wenn der Aufruf die Kopfzeile `X-Jnpt-Run-Parallel: 1` trägt (Gateway-Teil im Bau). Ein
  weiterer Lauf startet nur bei genug freiem Speicher. Wirkung beim Betreiber: ausgeliefert acht Sandboxen
  statt einer, dann im schlimmsten Fall 4 GiB Arbeitsspeicher für die Skripte und bis 1,5 GiB für den
  Vermittler (`mem_limit` 1536m, `GOMEMLIMIT` 600 MiB, vorher 512m und 400 MiB); Docker Engine ab 26
  und Compose ab 2.35 wie bisher. Große Ergebnisse liefert der Vermittler nacheinander aus, damit
  ein Lauf die anderen nicht mitreißt; bis ein Ergebnis abgeholt ist, belegt sein Lauf weiter seinen Platz in der Zählung. `structuredContent` ist jetzt die Ausgabe selbst: gleiche
  Werte, Schreibweise der Zahlen und Reihenfolge wie vom Skript. Anfragen mit mehreren Aufrufen
  auf einmal weist der Vermittler ab; das Gateway stellt keine.

- **JanuaPort/januaport#2202** — `description` und `input_schema` eines Desktop-Pins stehen in `desktop_pins`
  nur noch bis zusammen 16 KiB. Größere Angaben fehlen (`""` und `null`); der Pin bleibt bereit. Der Kern zeigt
  daraus im Fenster Anzeigename, Beschreibung und Eingabefelder. Wirkung beim Betreiber: keine; ein Manifest mit
  sehr großem Schema startet im Fenster ohne Eingabefelder wie bisher.

- **JanuaPort/januaport#2307** — App-Dienst: Wer sich an einer App abmeldet und den Tab sofort schließt, ist
  jetzt auch am Gateway abgemeldet. Bisher konnte die Sitzung dort bis zu 15 Minuten Leerlauf stehen bleiben;
  der App-Dienst nahm sie schon vorher nicht mehr an. Wirkung beim Betreiber: keine, nichts umzustellen.

- **JanuaPort/januaport#2339** — Abhängigkeit `golang.org/x/sync` auf 0.25.0. Wirkung beim Betreiber: keine.

## 1.6.0 — 2026-12-27 (JanuaPort/januaport#2224, #2179, #2245)

**Beim Update: Die neue `docker-compose.yml` muss mit ausgerollt werden, ein
neues Image allein genügt nicht.** Sie setzt `GOMEMLIMIT` für Vermittler,
Abholer (je 400 MiB) und App-Dienst (200 MiB). Ohne diese Werte kann ein
Container bei großen Paketen an seine Speichergrenze stoßen und beendet werden.

**Reihenfolge für Bibliothekspakete auf Geräten:** zuerst das Gateway (ab
1.22.0), dann diesen Skript-Läufer, danach die Geräte (desktop-runner ab 1.2.0,
linux-runner ab 0.3.0). Erst dann einen Desktop-Pin mit Paketverweis anlegen.

- **JanuaPort/januaport#2224** — Bibliothekspakete gehen auch für Desktop-Pins:
  `/desktop/package` liefert auf den Kopf `X-Jnpt-Bibliothekspaket: 1` Skript-
  und Paketordner in einer Antwort. Das braucht ein Gateway und einen
  Desktop-Läufer mit Paketunterstützung. Auch die Liste der Desktop-Pins nennt
  Paketname, Nummer und SHA-256 des Locks.

- **JanuaPort/januaport#2179** — Pakete aus dem Speicher in JanuaPort: Die
  Ordnerlisten dürfen zusammen höchstens 4 MiB groß sein, wie schon bei Paketen
  aus Git. Ein aktueller Kern liefert solche Pakete gar nicht erst aus.

- **JanuaPort/januaport#2179** — Große Pakete brauchen beim Prüfen weniger
  Arbeitsspeicher. Dazu setzt die neue `docker-compose.yml` bei vermittler und
  abholer `GOMEMLIMIT: 400MiB`; bitte die Datei beim Aktualisieren mitnehmen.

- **JanuaPort/januaport#2245** — App-Dienst: Pakete über 20 MiB werden sofort
  abgewiesen, die bisherige Version läuft weiter. Im Log steht dann
  `app_package_rejected` mit `rule=package_bytes`. Die Grenze von 4 MiB je App
  bleibt unverändert. Er lädt höchstens zwei Pakete zugleich, weitere warten
  kurz. Die neue `docker-compose.yml` setzt dafür `GOMEMLIMIT: 200MiB`.

## 1.5.0 — 2026-12-26 (JanuaPort/januaport#2224, #2165, #2166, #2067)

- **JanuaPort/januaport#2224** — Mehrere Skripte können ein Bibliothekspaket
  teilen: `requirements: pakete/<name>/<nummer>/requirements.lock` verweist auf
  einen Paketordner desselben Commits mit Lock und `wheels/`. Speicher-Pins
  kommen dafür als ein Bündel aus Skript- und Paketordner; das braucht ein
  Gateway mit Paketunterstützung (erst das Gateway aktualisieren, dann den Pin
  anlegen). Die Pin-Liste nennt Paketname, Nummer und SHA-256 des Locks.
  Desktop-Pins mit Verweis werden mit `libs_package_unsupported` abgewiesen.
  Pins ohne Verweis bleiben unverändert.

- **JanuaPort/januaport#2166** — Der Git-Speicher des Abholers wächst nicht mehr
  mit jedem neuen Zweigkopf: Er packt selbst neu und hält eine Grenze ein
  (`JNPT_SCRIPT_RUNNER_STORE_MAX_MB`, 64..1048576, Standard 4096, in der
  Compose beim Abholer). Passt ein Repository nicht hinein, melden neue Pins
  `repo_too_large`, bestehende Freigaben bleiben. Ein Abbruch beendet auch die
  Unterprozesse von git, liegengebliebene Teildateien werden entfernt.

- **JanuaPort/januaport#2166** — Grenzen für Ordnerzahl und Tiefe: Ein gepinnter
  Ordner darf höchstens 4096 Ordner (er selbst mitgezählt) und 64 Ebenen haben,
  sonst `manifest_invalid` wie bei den übrigen Grenzen v1. Ebenso begrenzt sind
  die Ordnerlisten: zusammen höchstens 4 MiB je Pin-Ordner (auch bei
  Desktop-Paketen), jede Liste auf dem Weg dorthin höchstens 4 MiB. Das Laden eines Pins
  hat im Abgleich eine Frist von 60 s; läuft sie ab, bleibt der Pin `pending` und
  wird erneut geladen. Auch ein
  Lesefehler von git wird nicht mehr gemerkt: Der nächste Abgleich lädt neu.

- **JanuaPort/januaport#2165** — Das Eingabeschema wird strenger geprüft: Es
  muss sich als JSON ausgeben lassen. `.nan`, `.inf`, Schlüssel wie `true`,
  `null` oder Kommazahlen und eine übermäßig tiefe Verschachtelung machen den
  Pin `invalid` (`manifest_invalid`). Ganze Zahlen und Datumswerte als
  Schlüssel laufen wie bisher. Die Grenze der Verschachtelung gilt ebenso für
  `jnpt-desktop.yaml`.

- **JanuaPort/januaport#2067** — Das SDK im Sandbox-Image kennt
  `januaport.objekt_lesen(ablage, schluessel, ziel)` für Läufe auf dem
  Linux-Läufer mit Go-Wächter. Im zentralen Skript-Läufer meldet der Aufruf
  `nicht_verfuegbar`, ebenso beim Rust-Wächter.

**Beim Update:** Zuerst das Gateway aktualisieren (für Bibliothekspakete ab
1.22.0), dann den Skript-Läufer. Die neue `docker-compose.yml` mit übernehmen:
Ohne sie erreicht ein eigener Wert für `JNPT_SCRIPT_RUNNER_STORE_MAX_MB` den
Abholer nicht, es gilt der Standard 4096.

## 1.4.2 — 2026-12-22 (JanuaPort/januaport#2109, #2110)

- **JanuaPort/januaport#2109** — Ein kurz fehlender Prüfschlüssel (etwa weil der
  Läufer beim Booten vor dem Gateway startet) sperrt die Speicherpins nicht mehr
  12 Minuten. Die Freigaben entfallen weiterhin sofort, Höchststand und
  angenommene Liste bleiben; kommt derselbe Schlüssel zurück und besteht der
  Zustand die Signaturprüfung, geht es sofort weiter. Ein anderer Schlüssel oder
  ein fehlender oder kaputter Zustand sperrt wie bisher. Im Log steht in der
  Sperre einmal `storage_quarantine` statt je Takt `storage_fetch_failed`,
  `storage_key_missing` nur noch je Wechsel.
- **JanuaPort/januaport#2110** — Der öffentliche Prüfschlüssel des Probelaufs
  kommt aus dem Schlüsselordner des Vermittlers
  (`/run/jnpt/plugins/script-runner/probe-grant.pub`). Der Einzeldatei-Mount aus
  `script-runner-git` entfällt: Die Startreihenfolge ist gleich, ein ersetzter
  Schlüssel gilt ohne Neustart, und der Vermittler bekommt nichts mehr aus dem
  Ordner des Deploy-Keys. Fehlt die Datei, laufen die Skripte, die Probe wird
  abgewiesen (`probe_key_missing`).
  **Beim Update:** Die `docker-compose.yml` muss mit ausgetauscht werden, ein
  neues Image allein genügt nicht. Zuerst braucht es den Kern mit
  JanuaPort/januaport#2110; an einem älteren Kern laufen die Skripte, aber es
  gibt keine Probe.

## 1.4.1 — 2026-12-20 (JanuaPort/januaport#2066, #2068)

- JanuaPort/januaport#2068 — Der Release-Build attestiert den OCI-Index
  und veröffentlicht die signierte Build-Provenance auch in GHCR.
  Nach grünen Sonden und gesetztem Image-Tag liefert der Job `basis`
  das attestierte Offline-Archiv und `basis.json` als Release-Assets.

- #2066 P1b nutzt `laufkern/etl` für die Stromsitzung. HTTP-Zugriff, Lauf-Token
  und Wahl der Vertragsfassung bleiben im Vermittler. Der Drahtvertrag bleibt gleich.

## 1.4.0 — 2026-12-20 (JanuaPort/januaport#2065)

- **JanuaPort/januaport#2065** — Der Wächter läuft auf Wunsch als PID 1 eines
  Wegwerf-Containers und spricht mit dem Linux-Läufer über stdin/stdout
  (`guard --kanal stdio`). Der Kindprozess erbt diese Kanäle nicht, sein stderr
  geht nach /dev/null, und bricht der Kanal ab, endet der Lauf sofort. Rahmen,
  Laufprotokoll und Lauf kommen aus dem gemeinsamen Modul `laufkern`. Der
  bisherige Socket-Betrieb bleibt der Standard und ändert sich nicht.

- **JanuaPort/januaport#2065** — Der Go-Wächter unterstützt mit
  `--kanal stdio` einen einzelnen Lauf über stdin und stdout. Bei EOF
  tötet er das Kind sofort. Der Socket bleibt Standard.

## 1.3.1 — 2026-12-16 (JanuaPort/januaport#1958)

- **JanuaPort/januaport#1958** — Neue Live-Versionen aus dem
  Speicher kommen meist nach gut 10 statt nach bis zu 120 Sekunden an.
  Der Vermittler holt die Liste alle 10 Sekunden und fehlende Pakete gleich
  mit. Die Wartezeiten nach Fehlern bleiben bestehen.

## 1.3.0 — 2026-12-15 (JanuaPort/januaport#1839, #1942, #1888, #1890, #1891)

- **JanuaPort/januaport#1942 (Apphost): Geheimnisprüfung ohne Fehltreffer, Ablehnung sichtbar, alte Version bleibt.**
  Die Regeln heißen jetzt `openai`, `aws`, `github`, `slack`, `jnpt`, `pem_key`, `pem_cert` und verlangen vorn eine Wortgrenze
  und Mindestlängen; `mask-image`, `task-list` oder `.sk-loading-spinner-container` weisen kein Paket mehr ab. Neu: AWS `ASIA`,
  GitHub `github_pat_`; bei `sk-`, `jnpt…_` und Slack muss der Treffer eine Ziffer oder einen Großbuchstaben enthalten.
  Wird ein neues Paket inhaltlich abgewiesen und liegt eine geprüfte alte Version vor, liefert der Host sie weiter aus (200) und
  versucht es beim nächsten Abruf erneut. Integritäts- und Abruffehler bleiben 503, eine gestoppte App (404) bekommt nie die
  alte Version. Neu im Log: `app_package_rejected` mit App, Datei, Regel, altem und neuem Commit (nie der Wert, je App und Commit
  höchstens einmal je Stunde), Integritätsfehler als `app_package_integrity`. Neu: `contract/golden/app_geheimnisregeln.json`
  (Golden-Vektoren, der Kern übernimmt sie bytegleich). Wirkung beim Betreiber: Pakete mit kurzen oder kleingeschriebenen
  Treffern passieren jetzt; eine abgewiesene neue Version zeigt sich im Log statt als Ausfall.
- **Abhängigkeiten:** `filippo.io/edwards25519` v1.1.1 → v1.2.0 (JanuaPort/januaport#1888), `golang.org/x/net` v0.64.0 → v0.65.0
  (#1890), `golang.org/x/sys` v0.50.0 → v0.51.0 (#1891); Fund des Update-Wächters. Keine Änderung an Rechten, Hosts oder
  Mounts; `go-sdk` bleibt v1.7.0.
- **JanuaPort/januaport#1839 (W2 P4-L): Probelauf im Server-Läufer.** Der Kern kann eine neue Skriptfassung vor dem
  Live-Schalten einmal probeweise laufen lassen. Dafür prüft der Vermittler eine vom Kern signierte, 2 Minuten gültige
  **Probe-Freigabe** (Zweck `skriptlaeufer-probe.v1`, Kopfzeile `X-Jnpt-Probe-Grant`), bindet sie an Lauf-ID, Lauf-Token und
  Basis-Pin, holt das Paket der neuen Fassung mit dem Lauf-Token nur in den Speicher, führt es einmal über den einen Slot aus
  und verwirft alles. Pinliste, `state.json`, Inbox und `tools/list` bleiben unberührt. Neue Fähigkeit `probe: 1` in
  `_meta["januaport.ai/runner"]` (nur mit gültigem Schlüssel; die Vertragsfassung bleibt). `probe_` ist als Pin-Name reserviert
  (Pinlisten, Git-Pins, Zeitpläne und Desktop-Pins mit diesem Präfix werden abgewiesen). **Wirkung beim Betreiber:** Compose
  hängt zusätzlich `/run/jnpt/plugins/script-runner-git/probe-grant.pub` als einzelne Datei nur lesend in den Vermittler
  (die einzige B3-Ausnahme, SEC L1) und zwar in der Langform `type: bind` mit `read_only: true` und
  `bind.create_host_path: false` (H3): Fehlt die Datei, bricht der Start laut ab, Docker legt keinen Ordner an. Die Datei legt
  der Kern an; Kern zuerst aktualisieren, dann diesen Läufer. Der Hygiene-Wächter liest die Langform und kennt die Kurzform
  nicht mehr als Ausnahme. Mit vorhandener Datei, aber ohne
  Probe-Fähigkeit des Kerns ist der neue Läufer unschädlich: ohne gültigen Schlüssel kein `probe`, keine Probe. Compose und
  Image gemeinsam aktualisieren.

## 1.2.0 — 2026-12-14 (JanuaPort/januaport#1923, #1922, Epic #1921)

- **Behoben (auch im Go-Betrieb):** Eine tote Leerlauf-Instanz blockierte den Slot dauerhaft (`busy`); der Vermittler gibt ihn jetzt frei (2aad285).

- **JanuaPort/januaport#1923 (S1, Epic #1921): zweiter Wächter in Rust, wählbar über `JNPT_SANDBOX_WAECHTER`. Standard bleibt `go`.**
  Das Image trägt ein zweites Binary, `/usr/local/bin/jnpt-waechter` (statisch gegen musl, nur `serde`, `serde_json` und `libc`,
  eigener Build-Stage mit gepinntem `rust:1.97.0`). Der Sandbox-Dienst startet jetzt `["sandbox", "${JNPT_SANDBOX_WAECHTER:-go}"]`:
  `go` ist der bisherige Wächter, `rs` ersetzt sich per `exec` durch den Rust-Wächter; jeder andere Wert beendet den Start mit Exit 1.
  `rs` ist eine **Vorschau bis zur SEC-Abnahme**, nicht für den Betrieb empfohlen. Ohne Einstellung ändert sich nichts. CI und Release
  fahren Protokolltest und Docker-Sonden gegen beide Wächter, die Release-Strecke zusätzlich `cargo fmt`, `clippy`, `cargo test` und
  `cargo deny` (SEC T4). Wirkung beim Betreiber: keine, solange `JNPT_SANDBOX_WAECHTER` ungesetzt bleibt; die Compose-Datei ändert sich
  (neuer Befehl), Image und Compose gemeinsam aktualisieren.

- **JanuaPort/januaport#1922 (S0, Epic #1921): Wächter-Vertrag, Sonden und leeres Rust-Gerüst. Kein Laufzeitverhalten geändert.**
  Nur Tests, Doku und CI: `contract/waechter.md` hält den Wächter als austauschbares Bauteil fest (Draht, Prozess, Ende, gemessene
  Ende-Klassen); Docker-Sonden W1–W8 (`probe/waechter_test.go`) und ein Protokolltest ohne Docker
  (`internal/guard/conformance_linux_test.go`, Binary aus `JNPT_GUARD_BIN`) halten das heutige Verhalten fest; `waechter-rs/` ist ein
  leeres Gerüst (damals nicht im Image) mit eigenem CI-Job `rust` (exakt gepinnte Toolchain, `cargo deny`).
  Wirkung beim Betreiber: keine.

## 1.1.0 — 2026-12-11 (JanuaPort/januaport#1826, #1785, #1835, #1837)

- **Sicherheit:** Go 1.27.5 (GO-2026-7038, #1837) und aktuelle `golang.org/x`-Abhängigkeiten (#1835); Bau-Images per Digest.

- **JanuaPort/januaport#1826 (zu #1661): `jnpt-script.yaml` nimmt `title` und `use_case` an.** Beide Felder
  sind optional, Text und ohne Wirkung im Läufer (kein Einfluss auf Lauf, Pinprüfung, `tools/list` oder Draht);
  sie beschreiben das Skript im Kern. Bisher machte jedes der beiden Felder einen lokalen Skript-Pin
  `invalid/manifest_invalid`. Andere unbekannte Felder bleiben `manifest_invalid`; `jnpt-desktop.yaml` bleibt
  unverändert streng. Wirkung beim Betreiber: Skripte mit diesen Feldern laufen erst ab dieser Version.

- **JanuaPort/januaport#1785: Speicher- und Prozessgrenzen je Dienst.** `docker-compose.yml` setzt
  `mem_limit`/`pids_limit` auch für vermittler (512m/256), abholer (512m/128), init (64m/32) und
  apphost (256m/128); die Sandbox behielt ihre Grenzen. `internal/hygiene` verlangt beide
  Schlüssel in jedem Dienst (fehlend, `0`, `unlimited` und `-1` sind Verstöße). Wirkung beim
  Betreiber: ein Dienst, der über seine Grenze wächst, wird vom Kernel beendet und von
  `restart` neu gestartet, statt dem Host den Speicher zu nehmen.
- **JanuaPort/januaport#1785: Der Wächter fängt SIGTERM, SIGINT und SIGHUP ab und verwirft sie.** Als PID 1 mit
  Go-Handler endete der Wächter, wenn ein Skript `kill(1, 15)` schickte; der Lauf war dann als
  `sandbox_lost` verloren. Jetzt fängt er die drei Signale ab (`signal.Notify`, nicht SIG_IGN: das
  erbte das Python-Skript über exec, abgefangene Signale fallen dort auf den Standard zurück); beenden tut ihn nur er selbst nach dem
  Lauf oder SIGKILL. Folge: `docker stop` auf die Sandbox wartet die Docker-Frist (Standard 10 s)
  ab und beendet sie dann mit SIGKILL. Wirkung beim Betreiber: nur ein etwas langsameres Herunterfahren.

## 1.0.0 — 2026-12-09 (JanuaPort/januaport#1656, #1059)

Erste Hauptversion des Skript-Läufers (PO 03.12., #1656 Frage 1: alle Läufer auf 1.0.0). Erscheint statt eines
Neubaus 0.5.2. Der Draht-Vertrag (Weg A mit Kennung 2 bzw. 3, Lauf-Header, `tools/list`-Meta, Ende-Klassen, Rahmen
auf Weg C, `pins.json`/`desktop-pins.json`/`schedules.json`, Goldens unter `contract/golden/`) ist für 1.x
festgeschrieben: Neues nur additiv, Brüche erst in 2.0.

- **JanuaPort/januaport#1059: Neubau gegen sechs HIGH-Funde mit Fix** (Scan Vera 08.12., c-7525547566): openssl,
  libssl3t64 und openssl-provider-legacy 3.5.9-1~deb13u1 → 3.5.10-1~deb13u1 (CVE-2026-107494, CVE-2026-124709) über das
  bestehende `apt-get upgrade` im Bau, kein Code geändert. Die HIGH- und CRITICAL-Funde ohne Upstream-Fix bleiben wie in
  #1059 eingeordnet. Kuratierungs-Nachweis mit Digest folgt aus dem Release-Lauf.

**Kompatibilität:** wie 0.5.1, dazu der additive Grund `manifest_name` (#1555, unten; das Gateway reicht Gründe als Text durch). Kennung 2 braucht einen Kern ab 0.77.0, der ETL-Strom (Kennung 3) einen Kern
ab 0.100.0 (`contract.MinCoreVersion`, Rückfall auf 2). Update-Reihenfolge: erst der Kern, dann der Läufer.

- **JanuaPort/januaport#1555: Desktop-Pin mit falschem Manifestnamen nennt den Grund.**
  Weicht `name` in `jnpt-desktop.yaml` vom Pin-Namen ab, meldet `desktop_pins` jetzt
  `invalid/manifest_name` statt `invalid/manifest_invalid`; der Kern zeigt dafür einen
  festen Satz. Ein Name außerhalb des Pin-Musters bleibt `manifest_invalid`, der
  Manifestname steht nie im Draht. Lokale Skript-Pins unverändert. Vertragskennung bleibt.

## 0.5.1 — 2026-12-03 (JanuaPort/januaport#1059, #1538)

- **JanuaPort/januaport#1059: Neubau auf frischer Basis, keine HIGH/CRITICAL-Lücke mit Fix.**
  `python:3.12-slim` springt per Digest von 3.12.15 auf 3.12.16
  (`sha256:5b5fe805d367f8f5a359ded6ab2652b7f9a206453ee6ee789c0045ba6ec15016`, Debian 13.8);
  `apt-get upgrade` zieht wie bisher die Sicherheitsfixes der Basisschicht. Lokaler
  Vorab-Scan am 2026-12-03 (Neubau ohne Cache, Trivy 0.74.0, Scanner `vuln`): 1 critical ·
  74 high · 130 medium · 163 low · 16 unknown, **kein Fund mit Fix-Fassung, gleich welcher
  Schwere**. Die 29 hohen CVEs ohne Fix (darunter openssh-client CVE-2026-60002) sind mit
  Begründung je CVE in JanuaPort/januaport#1059 eingeordnet. Der Kuratierungs-Nachweis mit
  Digest folgt aus dem Release-Lauf.

- **JanuaPort/januaport#1538: Werkzeugergebnis über der Rahmengrenze ist ein Werkzeugfehler,
  Weg B ohne Proxy und Umleitung.**
  - Ein Ergebnis des Gateways, das mit Umschlag nicht in `guard.MaxJobFrame` (8 MiB) passt
    (etwa `get_file` einer Ablage mit einem PDF ab 6 MiB), wurde bisher in einen Rahmen
    geschrieben, den der Wächter nicht liest, und kostete den Lauf als `limit/sandbox_lost`.
    Jetzt prüft der Vermittler vorher und liefert den festen Werkzeugfehler „Werkzeugergebnis zu
    groß (Grenze 8 MiB).“ ohne Inhalt; der Lauf geht weiter. Die Grenzen des Wächters sind
    unverändert.
  - Härtung: Der Client von Weg B hat einen eigenen Transport mit `Proxy: nil` und lehnt
    Umleitungen ab; Taktgeber und Speicherbote nutzen ebenfalls keinen Proxy aus der Umgebung.

## 0.5.0 — 2026-11-22 (JanuaPort/januaport#1215 P2)

- **JanuaPort/januaport#1215 (P2): ETL-Rohstrom über den Vermittler, Vertragsfassung 3.**
  Ein Skript mit `etl_stream` im Manifest ruft `januaport.etl_stream(integration, query_id,
  params=None)` und bekommt einen Iterator über Zeilen-Dicts (nie gesammelt, höchstens ein
  Stück von 256 KiB gehalten). Den HTTP-Aufruf `POST /api/etl/stream` macht der Vermittler mit
  dem Lauf-Token, die Sandbox bleibt ohne Netz.
  - Rahmen `etl_open`, `etl_next`, `etl_chunk`, `etl_end` (Pull: auf jedes `etl_next` genau eine
    Antwort); der Wächter reicht sie nur in ihrer Richtung durch. Ein volles Stück (349 584 Byte
    Nutzlast) passt durch jede Leserschranke.
  - Der Vermittler öffnet nur bei `etl_stream` im Manifest, ein Strom je Lauf, liest nur auf
    `etl_next`, ist inhaltsblind (Zeilenumbrüche, nur der Endsatz `fertig`) und bricht nie selbst
    nach Budget ab; der Deckel liegt allein im Gateway. Strom-Bytes zählen nicht in `bytes_out`,
    `etl_open` nicht als Werkzeugaufruf. Das Lauf-Ergebnis trägt `stream: {status, bytes, zeilen}`.
  - HTTP-Client nach SEC E5: Lauf-Token nur im Header, keine Umleitung, keine Proxy-Umgebung, fester
    Pfad, feste Fehlerklassen (409/429/503 nur Code und Wartezeit), Kanarientests.
  - **Vertragsfassung 3 mit Rückfall (E4):** Der Läufer liest die Kern-Version über `/healthz` und
    meldet `contract: 3` erst ab Kern **0.100.0** (`contract.MinCoreVersion`, das Gate bestätigt
    den Wert beim Release); an einem älteren oder unlesbaren Kern bleibt es bei `contract: 2`. Ein
    alter Kern sperrt den Läufer damit nicht; die Update-Reihenfolge ist Empfehlung. Die Goldens der
    Fassungen 1 bis 5 bleiben bytegleich; neu sind `tools_list_v3.json`, `frame_etl_*.json` und
    `end_ok_stream_*.json`. Contract-README Textfassung 6.
  - SDK: `januaport.etl_stream` (Generator), `StreamEnded(grund, zeilen, bytes)`,
    `StreamRefused(code, retry_after)`; `close()` schließt den Strom. Regeln: Stromzeilen nie
    drucken, erst in ein Zwischenziel schreiben und nach `fertig` übernehmen, nicht in einer
    Schleife wiederholen.
  - Test-first; Linux-Wächtertests, Python-SDK-Tests und Docker-Sonde `probe/etl_test.go`.

## 0.4.3 — 2026-11-22 (JanuaPort/januaport#1423, JanuaPort/januaport#1424)

- **Image:** `sha256:c3b9a328d1d7bedb711efea5bae46752f54585777075aa5fbf348870bcb9e04d` (Index, nur `linux/amd64` `sha256:621e15a943035dbe3103c117654609fc9efa821163d88372f5f98dbde56f2f57`; arm64-Ausnahme siehe 0.3.1, JanuaPort/januaport#928; Release-Lauf 45017831296)
- **Geprüft mit JanuaPort:** Kern 0.104.0 auf der Showcase seit 22.11. 11:50Z (`script_echo` nach dem Tausch `end=ok`, Audit 11:51:06Z, Python 3.12.15). Apphost läuft auf dem neuen Digest (Start nur mit `--profile apps`), antwortet ohne registrierte App mit 404; ein App-Aufruf durch den `/mcp`-Proxy (#1424) ist mangels App noch nicht live belegt
- **Scan:** Trivy 0.74.0 vom 22.11.2026, 0 Funde mit Fix; 1 CRITICAL und 126 HIGH ohne Fix (0.4.2: 59 HIGH, Zuwachs aus Upstream-Einträgen des Basis-Images) fallen unter die Ausnahme JanuaPort/januaport#1059 bis 2027-01-08

- JanuaPort/januaport#1423: Ein Wechsel der Repository-URL blockiert die Abgleichschleife des Vermittlers nicht mehr, solange ein Skript mit Bibliotheken läuft. `refresh` stößt das Entwässern von `libs` an und kehrt zurück; Warten auf die Leihen und Aufräumen laufen im Hintergrund (neue Leihen bleiben bis dahin gesperrt, ein zweiter Wechsel räumt nicht doppelt auf). Zeitplan-Takte und das Neulesen des runtime-key laufen weiter.
- JanuaPort/januaport#1424: Der `/mcp`-Proxy des Apphost schneidet Werkzeugaufrufe nicht mehr nach 30 Sekunden ab. Eigener HTTP-Client ohne Gesamtfrist, die Frist läuft über den Anfrage-Kontext (Obergrenze: Wandzeit-Decke 86400 s plus eine Minute; Abbruch des Browsers bricht den Upstream ab), `ResponseHeaderTimeout` folgt der Proxy-Frist. Kopierfehler nach dem Header-Versand werden ohne Inhalt geloggt. Paketabruf und Anmeldung behalten ihre 30 Sekunden; gleiche Netz-Vorgaben (kein Umgebungs-Proxy, kein Redirect, expliziter TCP-Dialer).

- **Go 1.26.11** (GO-2026-6859, `net/http`, behoben in 1.26.11): `go.mod` und Build-Image `golang:1.26.11` per Digest `sha256:4165ee6b…` gepinnt, wie der Kern mit JanuaPort/januaport#1372. Ohne diesen Sprung schlägt `govulncheck` auf dem ausgelieferten Binary fehl.
- JanuaPort/januaport#1246: Die Hygiene-Prüfung erkennt Windows-Laufwerksquellen
  (`C:\…:/ziel`, `c:/…`) als Host-Pfad und meldet sie fail-closed, statt sie
  als benanntes Volume `C` durchzulassen. Tabellentest über alle vier Dienste.

## 0.4.2 — 2026-11-05 (JanuaPort/januaport#1317)

- **Image:** `sha256:72f1b40524fc6939fbd94c5674de4da24cd8c9ac621c0e19b0129fd10ab30da7` (Index, nur `linux/amd64`; arm64-Ausnahme siehe 0.3.1, JanuaPort/januaport#928; Release-Lauf 41995354612)
- **Geprüft mit JanuaPort:** Kern 0.94.2 auf der Showcase seit 05.11. (`script_echo` nach dem Tausch `end=ok`, Apphost mit `monitor` und `steuer`, App-Anmeldung und Aufruf im Audit belegt)
- **Scan:** Trivy 0.74.0 vom 05.11.2026, 0 Funde mit Fix; 1 CRITICAL und 59 HIGH ohne Fix fallen unter die Ausnahme JanuaPort/januaport#1059 bis 2027-01-08

- #1317: Apphost akzeptiert die vom Kern ausgegebene App-Token-Form
  `jnptapp_<26>.<26>` mit genau einem Punkt und je 26 Zeichen aus
  `[A-Za-z0-9_-]`. Eigene Prüfung in Callback und Sitzung, unverändertes Cookie
  und MCP-Bearer; `opaque` für Apphost-Schlüssel und Login-Verifier unverändert.
  Test-first mit echter Base32-Form in allen bestehenden Apphost-Tests,
  Form-/Grenztests am HTTP-Adapter und vollständigem Callback-Cookie-MCP-Ablauf.

## 0.4.1 — 2026-11-04 (JanuaPort/januaport#1299, #1296)

- **Image:** `sha256:76ec4f8f517ad01243195927fda924e264408c56409cb5b8e5573127bda822e5` (Index, nur `linux/amd64`; arm64-Ausnahme siehe 0.3.1, JanuaPort/januaport#928; Release-Lauf 41869076813)
- **Geprüft mit JanuaPort:** Kern 0.92.1 auf der Showcase seit 04.11. (`script_echo` vor und nach dem Tausch ok, Zeitplan `dauerlauf_1313` erster Slot `end=ok`); Speicherpins und App-Host weiter ohne Live-Lauf
- **Scan:** Trivy 0.74.0 vom 04.11.2026, 0 Funde mit Fix; 1 CRITICAL und 58 HIGH ohne Fix fallen unter die Ausnahme JanuaPort/januaport#1059 bis 2027-01-08

- #1299: Eine fehlende Speicher-Pinliste erzeugt INFO nur beim ersten Fehlen
  und bei Zustandswechseln. Andere Lese-, Signatur- und Hashfehler warnen je
  Durchlauf; Entzug der Freigaben und Fünf-Sekunden-Takt bleiben unverändert.

- #1296: Apphost-Lade-Flights sind vom Kontext des ersten Anfragers entkoppelt
  und haben eine eigene feste Frist von 30 Sekunden. Anfrageabbrüche treffen
  weder andere Wartende noch schreiben sie Fehlerergebnisse in den Cache.

## 0.4.0 — 2026-11-03 (JanuaPort/januaport#1277 S4b, #1048 K4b)

- **Image:** `sha256:a1c7105bcf9979e1466bbe4c0ba5b91d2f50935f541fb402267538106c744365` (Index, nur `linux/amd64`; arm64-Ausnahme siehe 0.3.1, JanuaPort/januaport#928; Release-Lauf 41558177704)
- **Geprüft mit JanuaPort:** Kern 0.91.0 auf der Showcase seit 03.11. (Git-Pins 4/4 geholt, gVisor-Sandbox registriert); Speicherpins und App-Host noch ohne Live-Lauf
- **Scan:** Trivy 0.74.0 vom 03.11.2026, 0 Funde mit Fix; 1 CRITICAL und 57 HIGH ohne Fix fallen unter die Ausnahme JanuaPort/januaport#1059 bis 2027-01-08

Speicherquelle für Server-Skripte (S4b) und App-Host `apphost` für Browser-Apps (K4b). Vertragskennung bleibt 2.

### #1277 SEC F1 (2026-11-02)

- Apphost: zustandslose Anmeldung ohne füllbare Login-Tabelle; Code-Bindung und
  Einmaligkeit prüft der Kern. Eine volle Sitzungstabelle verdrängt den frühesten
  Ablauf statt Anmeldungen zu sperren. Paketabrufe laufen je App zusammengefasst
  ohne globalen Mutex über Netzabruf oder Prüfung; andere Apps bleiben erreichbar.

- Apphost: getrennte optionale Caddy-Imports einschließlich Box-Kopien,
  Callback-Logfilter auch bei Upstream-Ausfall und CT-Hinweis; keine CORS-Header, explizit deaktiviertes MPTCP.
  CI prüft das Image-Binary mit Govulncheck 1.9.0. x/net auf 0.62.0 und
  edwards25519 auf 1.1.1 aktualisiert, um die beim Binaryscan gemeldeten
  Schwachstellen zu schließen; S4b-Laufzeitcode unverändert.

- Optionaler Unterbefehl `apphost`: verifizierte Browser-Apps aus gitobjects.v1,
  Anmeldung mit hostgebundenem Verifier-Cookie, privater MCP-Proxy und tls-ask-Relay.
  Eigener nur lesbarer Runtime-Key, ausschließlich Apps-Netz, kein Store oder Socket.
  Compose-Profil `apps` und Box-Kopie; Lade- und HTTP-Sicherheitsregeln mit Adaptertests.

- Git-/Speicher-Namenskollision am MCP-Adapter abgesichert und im Vertrag
  festgehalten: beide Pins `invalid/manifest_invalid`, kein Sandbox-Job.
  Nur Namen aus `state.json/accepted` lösen die Kollision aus; ungeprüfte
  Inbox-Namen können Git-Pins nicht sperren (H4).
- Tests für Ablauf/Änderung zwischen Freigabe-Snapshots, Freigabe plus
  globaler/eigener Fehlermarke und alten gecachten Pin nach Commit-Erneuerung.

### #1277 SEC H6 (2026-11-02)

- Hygiene-Wächter meldet nicht sicher auflösbare relative und variable
  Bind-Quellen für jeden nicht berechtigten Dienst als möglichen Schlüsselzugriff.
  Projektlokale Quellen ohne Elternkomponenten bleiben auf den dokumentierten
  Ablageort begrenzt; benannte Volumes und die echte Compose bleiben unverändert.
- Adaptertests für beide Schlüsselordner, alle Dienste und den erlaubten
  `./seccomp`-Fall; Mutation „relative Quelle ignorieren“ wird rot.

### #1277 S4b Lauf 2 (2026-11-02)

- Speicherbote im Vermittler: eigener 60-s-Takt, Runtime-Key, rohe atomare
  Inbox-Veröffentlichung, keine Redirects, begrenzte Antworten, Retry-After
  und 5-min-Backoff nach 404; feste Log-Codes ohne Bodies oder Schlüssel.
- Senke mit consumer-seitiger Objektquelle: Freigabe, Frist aus accepted und
  Pakethash vor jeder Codeübergabe erneut geprüft, auch nach Sandbox-Wartezeit.
  Speicherpins und Bibliotheken nutzen Vertrag 2 ohne neues Wire-Feld;
  abgelaufene/entzogene Pakete und nicht referenzierte Bibliotheken werden entfernt.
- Docker-Sonde mit eigenem Wegwerf-Schlüssel: ready, echter Lauf, Ablauf bei
  gestopptem Abholer und R8 ohne Deploy-/Public-Key-Mount im Vermittler.
  Git-/Desktop-Goldens, Compose, Netze und UIDs unverändert.

### #1277 S4b Lauf 1 (2026-11-02)

- Abholer prüft Speicherpins unabhängig von Git alle 5 s: signierte exakte
  Pinliste, vertrauenswürdiger Public-Key, 10-Minuten-Frist, SHA-256-Paketgraph
  und Hashsortierung. Kern-Goldens aus `a28a2376` unverändert samt SHA256SUMS.
- Atomarer `speicher/state.json` mit Sequenz und Freigaben; bei Höchststand 0
  Sperre bis streng nach 12 Minuten ab eigener Prozessuhr, auch bei fehlender
  Datei, Schlüsselwechsel und Neustart. Fehlender/gewechselter Schlüssel
  entfernt Freigaben sofort. Kein Inbox-Schreibweg und kein Runtime-Key im Abholer.
- Gehärteter Dateiadapter: keine Symlinks einschließlich Elternkomponenten,
  nur reguläre Dateien, begrenztes Lesen, exklusive zufällige Temp-Dateien,
  fsync/Rename/Ordner-fsync. Fehler und Logs ohne fremde Bodies oder Schlüssel.
- Hygiene-Wächter sperrt Schlüsselordner auch über Eltern-Mounts; Vergleich
  nach Pfadkomponenten. Test-first für P1, P2, P3 und B3 mit roten Mutationen.
- Bote, Senke, `tools/list`-Anbindung und Docker-Sonden folgen in Lauf 2;
  Speicherpins sind noch nicht ausführbar. Vertragskennung 2, Git-/Desktop-
  Goldens, Compose, Netze, UIDs und Profile unverändert. SEC-R4 bleibt extern.

## 0.3.1 — 2026-10-26 (Go 1.26.10, CVE-2026-111943)

- **Image:** `sha256:65bb4697333cc6a69185fb00a35f59a08d2702bb2d9348d0a307f522eb93cf43` (Index, nur `linux/amd64`; arm64-Ausnahme bis zur ersten Nachfrage, JanuaPort/januaport#928)
- **Geprüft mit JanuaPort:** noch kein Live-Lauf; der Beleg folgt mit Schritt F auf der Showcase
- **Scan:** Trivy 0.74.0 vom 26.10.2026, 0 Funde mit Fix; 1 CRITICAL und 54 HIGH ohne Fix fallen unter die Ausnahme JanuaPort/januaport#1059 bis 2027-01-08

- Build mit Go 1.26.10, Build-Image per Digest gepinnt wie beim agent-runner 0.1.2
  (`golang:1.26.10@sha256:672c944c…`). Behebt CVE-2026-111943 (stdlib
  `crypto/x509`, HIGH), den der Trivy-Scan von 0.3.0 als einzigen Fund mit Fix
  meldet. Sonst keine Änderung, Vertragskennung 2.
- arm64: Die Ausnahme gilt weiter bis zur ersten Nachfrage (JanuaPort/januaport#928);
  die Bindung an 0.3.0 entfällt.

## 0.3.0 — 2026-10-26 (JanuaPort/januaport#1040 Schritt L, Epic #1191)

- **Image:** `sha256:67d1fd68ca0986f2fdf4e05daba179e3fc8e534f0a858fb0a2338d34fbf7a8d8` (Index, nur `linux/amd64`; arm64-Ausnahme siehe 0.3.1, JanuaPort/januaport#928)
- **Geprüft mit JanuaPort:** noch kein Live-Lauf; der Beleg folgt mit Schritt F auf der Showcase (Showcase bleibt bis dahin auf 0.2.0)
- **Scan:** Trivy 0.74.0 vom 26.10.2026: 1 HIGH mit Fix (CVE-2026-111943, Go-stdlib 1.26.9, behoben in 0.3.1); 1 CRITICAL und 54 HIGH ohne Fix fallen unter die Ausnahme JanuaPort/januaport#1059 bis 2027-01-08. **Statt 0.3.0 bitte 0.3.1 einsetzen.**

- Die eigene 25-s-Kappe entfällt. Die Kopfzeile entscheidet, begrenzt durch
  den optionalen Manifest-Vorschlag `timeout_s` in 1..86400 ganzen Sekunden.
  Ohne Kopfzeile bleiben 25 s / 1 MiB / 50 Aufrufe; bisherige Goldens unverändert.
- Ohne `timeout_s` meldet der Läufer 25 s; längere Läufe wählt der Aufrufer ausdrücklich.
  Werkzeug-Metadaten verwenden `contract.DefaultWallS`; der Lauf folgt bei
  fehlendem Manifest-Vorschlag dem Header unter der konfigurierten Decke.
  Lange Läufe über `start_script_run(wall_s=…)`; Mutationsprobe „Ersatzwert 86400“.
- `JNPT_SCRIPT_RUNNER_MAX_WALL_S` konfiguriert die gemeldete und selbst
  eingehaltene Decke, Standard 86400. `tools/list` meldet `max_wall_s` in
  `_meta["januaport.ai/runner"]`; Vertragskennung bleibt 2.
- Wirkung erst mit JanuaPort-Schritt F, bis dahin bleibt der Kern-Riegel bei 25 s.
- **Kompatibilität:** `timeout_s` über 25 erst ab Gateway 0.79.0. Ein älteres
  Gateway verwirft einen solchen Pin stumm (SEC R4 H2).
- Test-first: Adaptertests mit injiziertem Lauf-Timer, feste Fehler für
  ungültige Manifest-/Konfigurationswerte, neue Golden-Datei `tools_list_wall.json`
  und Mutationsproben für Kappe, Manifest, Meldung und Sperren.

## 0.2.0 — 2026-10-16 (JanuaPort/januaport#1040 P3, #1041 P1/P2, #1096, #1069)

- **Image:** `sha256:a1e55aa3228e2eb21af2921d78bc4ad507877a53465f9a42b65b2b295dac698c` (Index, nur `linux/amd64`; arm64-Ausnahme bis zur ersten Nachfrage oder 0.3.0, JanuaPort/januaport#928)
- **Geprüft mit JanuaPort 0.78.0** (Showcase, Live-Beleg JanuaPort/januaport#1040 6205593013)
- **Scan:** Trivy 0.74.0 vom 16.10.2026, 0 Funde mit Fix; 1 CRITICAL und 59 HIGH ohne Fix fallen unter die Ausnahme JanuaPort/januaport#1059 bis 2027-01-08

- **Vertragsfassung 5, `contract: 2`:** Das Gateway gibt Wandzeit, Ausgabebytes
  und Werkzeugaufrufe je Lauf über `X-Jnpt-Run-Limits` vor. Strenges Format,
  feste Fehler ohne Headerwert und Ablehnung vor Lauf/Slot bei Formfehlern.
  Ohne Header bleiben die Altgrenzen 25 s / 1 MiB / 50 Aufrufe; höhere Vorgaben
  werden auf die technischen Decken 24 h / 16 MiB / 10 000 gekürzt.
- **SEC L6:** Die eigenständige 25-s-Kappe bleibt in P3 wirksam:
  Minimum aus Kopfzeile, Manifest und Kappe. Manifest weiterhin Pflichtfeld
  `timeout_s` in 1..25; Eingabe unverändert höchstens 256 KiB. Ausgabe und
  Aufrufe nutzen die Grenze dieses Laufs, auch im festen Fehlertext wie im
  Gateway 0.77.0. Wächter streamt ohne kleinere Summengrenze.
- **Benannte Kompatibilitätsgrenze (Minor-Version):** Ein Läufer mit
  `contract: 2` braucht ein Gateway ab **0.77.0**. Ein älteres Gateway sperrt
  den Läufer ganz („andere Vertragsfassung“).
  **Update-Reihenfolge: erst das Gateway, dann der Läufer.** Neues Image nötig.
- Test-first, Golden-Dateien für Kennung 2 und Altgrenzen ohne Header,
  Adaptertests und 19 wirksame Mutationsproben. Nachweis:
  [P3-Abschlussbericht](https://github.com/JanuaPort/januaport/issues/1040#issuecomment-6205261051).

### Ebenfalls in 0.2.0 (seit 0.1.4)

- **Unit-Test für unsichtbares Staging (#1041, SEC H1):** Prüft leeres `ready` während `build` und Veröffentlichung des fertigen Locks per atomarem Rename.

- **Kaltstart des Bibliotheks-Volumes abgesichert (JanuaPort/januaport#1041,
  #1096, LEAD-Review).** Der kurze Dienst `script-runner-init` führt als
  65532 ohne Netz ausschließlich `init-libs` aus. Die Sandbox wartet auf
  `service_completed_successfully` und mountet `ready` mit `nocopy: true`:
  fehlende Subpaths verhindern den ersten Start nicht mehr; Docker kopiert
  keine Image-Unterordner in die Sandbox-Sicht. Weiter genau ein zusätzlicher
  Sandbox-Mount. Hygiene prüft Init und Abhängigkeit; eine Sonde startet nach
  `down -v` frisch über Sandbox- und Betreiber-Einstieg und verlangt `/libs=[]`.

- **Lauf-Protokoll (JanuaPort/januaport#1041 P2).** `januaport.log(*teile)`
  liefert Text ausschließlich als additives `_meta["januaport.ai/run"].log`,
  auch bei Fehler, Wandzeit, Speicher und Abbruch nach dem Start; leer fehlt
  das Feld. Das Log bleibt additiv; aktuelle Vertragskennung siehe 0.2.0.
  Fester 64-KiB-Puffer bereits im Wächter,
  UTF-8-Ersatz und einmalige Kürzungsmarke innerhalb der Grenze; nie im
  Dienstlog. Golden-Dateien, Docker-Pin `log_canary` und Mutationsprüfungen.
- **Privates Wheel-Staging (JanuaPort/januaport#1096).** Ein Volume, zwei
  Unterordner: nur der vermittler und der vorgeschaltete Init sehen `staging`; die Sandbox mountet nur
  `ready` (weiter genau ein Zusatzmount). Veröffentlichung nach Manifestprüfung
  durch atomaren Rename im selben Mount. Bestehende P1-Caches brauchen eine
  Migration im Wartungsfenster (README); Engine ≥ 26, Compose ≥ 2.35.
  SEC H1/H2: Tests gegen Zentralverzeichnis-Anhang und Ensure während Reset.

- **Abbruch durch das Gateway gibt den Platz frei (JanuaPort/januaport#1040, SEC L1).**
  Bricht das Gateway einen laufenden Lauf ab (Entzug beim Aufrufer), endet er
  jetzt sofort mit `end=internal`; die Sandbox räumt ab und meldet nach
  `MinLifetime` eine neue Instanz. Vorher lief ein abgebrochener Lauf bis zu
  seiner Wandzeit weiter und hielt den einzigen Platz. Gemessen mit der neuen
  Docker-Sonde `TestL1AbbruchGibtPlatzFrei`: Platz frei nach 3,0 s bzw. 10,1 s,
  zweiter Lauf fertig nach 3,1 s bzw. 10,6 s (Schranken 18 s / 22 s).
  **Neues Image nötig**, keine Compose-Änderung.

- **Python-Bibliotheken als Wheels im Skript-Repo (JanuaPort/januaport#1041,
  P0 + P1; Variante A, kein Download, kein pip).** Ein Pin-Ordner kann
  `requirements.lock` (pip-Format, `--hash=sha256:`, nur Wheels) und
  `wheels/*.whl` mitbringen; das Manifest trägt dann `requirements:
  requirements.lock` (neues optionales Feld, nur dieser Wert; ohne das Feld
  verhält sich der Pin byte-gleich wie bisher, ein alter Läufer weist es als
  `manifest_invalid` ab). Der vermittler prüft Lock und Plattform-Tags
  (`cp312`/`abi3`/`py3`/`none` × `manylinux*_x86_64`/`any`, glibc bis 2.41),
  gleicht Wheel-Dateien und Lock-Einträge 1:1 ab, rechnet jedes Wheel gegen
  den Git-Hash (M5) und das Lock (SHA-256) nach und entpackt es gehärtet
  (SEC B4: Größen beim Streamen, Pfad- und Namensprüfung inkl. Case-Folding,
  keine Symlinks und Geräte, Modi 0444/0555, kein Zip64, Bomben-Test mit
  Spitzen-Heap) **asynchron** nach `libs/<Lock-Hash>/`; der Pin bleibt bis
  dahin `pending`. Neue Gründe `libs_invalid`, `libs_hash_mismatch`,
  `libs_platform`, `libs_too_large`. Jedes Verzeichnis trägt
  `.jnpt-manifest` (Pfad, Größe, SHA-256 je Datei, SEC B3) und wird beim Start
  einmal dagegen geprüft; Abweichungen werden verworfen. Ein Lock wird einmal
  vorbereitet, Nicht-mehr-Referenziertes aufgeräumt, ein URL-Wechsel leert
  `libs`. Der job trägt `libs` (Lock-Hash, 64 Hex); der Wächter prüft es als
  Hex, der Bootstrap hängt `/libs/<hash>` per `sys.path.append` an (kein
  `site`, keine `.pth`, keine Entry-Points); `childEnv` setzt
  `OPENBLAS_NUM_THREADS=1` und `OMP_NUM_THREADS=1`. **Compose:** neues Volume
  `libs` (beim vermittler beschreibbar, in der Sandbox read-only als der eine
  zusätzliche Mount, ohne `noexec`; `/work` und `/tmp` bleiben `noexec`) —
  **neue Compose und neues Image, ein Wartungsschritt mit Runbook-Eintrag**
  (P5). Das Bibliotheksformat bleibt unverändert. **Benannte Grenze:** Eigene,
  vertrauliche Pakete teilen sich die Sichtbarkeit mit allen Skripten der
  Anlage. **Messung P0** (numpy 2.5.4, pandas 3.0.6, runc): 91 MiB und 2478
  Dateien installiert, pandas-Import ohne pyc 1,2–1,4 s, RSS 82 MiB, ohne
  Thread-Deckel so viele Threads wie der Host CPUs hat; deshalb kein pyc vorab
  (SEC B7 nicht gebaut). Sonden `numpy_ok`, `libs_readonly`, `libs_tampered`,
  `no_pip`, `probe/measure-libs.sh`; runsc nicht gemessen. Nicht in diesem
  Paket: `januaport.log` (P2), Kern-Doku und Anleitung für die KI (P4),
  Release und Kuratierung (P5).

- **vermittler nur im internen Netz `jnpt_plugins` (JanuaPort/januaport#1069).**
  Der Dienst `script-runner` hängt nur noch am externen Netz `jnpt_plugins`, das
  die Kern-Compose mit `internal: true` anlegt (statt `jnpt_default`): kein Weg
  ins Internet oder ins LAN, Weg A und Weg B bleiben. Kein Host-Port mehr (vorher
  `127.0.0.1:8091`); Gesundheit über einen Docker-Healthcheck (`python3` des
  Images gegen `/healthz`, alle 10 s). Deskriptor-Vorlage `HEALTH_DOCKER=1`.
  Hygiene: keine Host-Ports, kein Dienst außer dem abholer mit Ausgang. Neue
  Sonden `probe/network_test.go`. **Neue Compose, kein neues Image nötig.**
  Voraussetzung auf der Anlage, in dieser Reihenfolge: Netz `jnpt_plugins` in
  der Kern-Compose, Aktuator-Fassung 3, dann diese Compose und der Deskriptor.

## 0.1.4 — 2026-10-14 (JanuaPort/januaport#1039 S1, #1057)

Getaggt als `script-runner-v0.1.4`. Taktgeber für Zeitpläne (S1) und
Sicherheitsfixes der Basisschicht. Funde ohne Fix: Ausnahme bis 2027-01-08 in
JanuaPort/januaport#1059. Der Kuratierungs-Nachweis:

| Feld | Wert |
|---|---|
| Image | `ghcr.io/januaport/script-runner` |
| Tag | `script-runner-v0.1.4` (Image-Tag `0.1.4`) |
| Digest (OCI-Index) | `sha256:c7bdbaa80b806dd300f1f5ae2fc578e674914b1dec799718c02fab0eeeb3b7ba` |
| Plattform | `linux/amd64` (`sha256:2d9d19e1d6f5bceeab556e98079823c651b70251ee14caa8003cc8d12a81b44f`), sonst keine (der zweite Eintrag ist die Attestation) |
| Art | `service`, eigener Build (Plugins-Repo) |
| Geprüft mit | Sonden der Release-Strecke; der Zeitplan-Lauf gegen JanuaPort folgt mit dem Live-Durchstich JanuaPort/januaport#1039 |
| Benötigter Commit von Compose und Profil | `d3dca37` (`docker-compose.yml`, `seccomp/jnpt-sandbox-seccomp.json`); die Compose mit internem Netz aus JanuaPort/januaport#1069 setzt das Netz `jnpt_plugins` der Kern-Compose voraus und ist ein eigener Schritt |
| Lauf der Sonden | Release-Lauf `38641095822`: hat genau diesen Digest geprüft (SEC C1) |

**Digest** zweimal gemessen am 2026-10-14: Log des Release-Laufs
(`exporting manifest list sha256:c7bdbaa8…`, `digest.txt` im Trivy-Artefakt)
und `docker buildx imagetools inspect`. Beide stimmen überein.

**Sonden:** grün im Lauf `38641095822` gegen genau diesen Digest.

**Scan:** Trivy 0.74.0 (Artefakt `trivy-script-runner-v0.1.4`, erstellt
2026-10-14T21:34Z), Scanner `vuln`: **1 critical · 59 high** · 94 medium ·
138 low · 6 unknown. **Kein Fund mit Fix-Fassung, gleich welcher Schwere**
(0.1.3: 3 UNKNOWN mit Fix; vor #1057 lokal 7 mit Fix, darunter 2 HIGH). Alle
60 hohen Funde (1 CRITICAL, openssh-client CVE-2026-60002, und 59 HIGH) sind
ohne Fix und laufen als Ausnahme in JanuaPort/januaport#1059.

- **Taktgeber für Zeitpläne (JanuaPort/januaport#1039, Paket S1):** Der
  vermittler liest `schedules.json` aus dem Plugin-Ordner (streng, fail-closed,
  höchstens 64 KiB und 20 Zeitpläne) und meldet fällige Termine per
  `POST /api/plugin/script-runner/schedules/{name}/run` an das Gateway — ohne
  Body, mit dem runtime-key, Frist 35 s, ohne Umleitung, ohne Wiederholung. Den Lauf startet
  das Gateway über Weg A; der Taktgeber hält keinen Slot (V1). Kein Nachholen;
  verpasste und in die Sommerzeit-Lücke fallende Termine zählen in `missed`,
  belegte in `skipped_busy`. Zustand je Zeitplan in `tools/list` unter
  `_meta["januaport.ai/runner"].schedules` (Golden
  `contract/golden/tools_list_schedules.json`); ohne Zeitpläne bleibt
  `tools/list` unverändert. Neue Abhängigkeit `github.com/robfig/cron/v3`
  v3.0.1 (MIT, derselbe Parser wie im Gateway), `time/tzdata` eingebettet.
  Das Golden `script-runner-schedules.golden.json` ist unverändert aus dem
  Gateway-Repo übernommen.
- **Sicherheitsfixes der Basisschicht (JanuaPort/januaport#1057, SEC):** Der
  Build ruft nach `apt-get update` jetzt `apt-get upgrade` auf. Der gepinnte
  Digest von `python:3.12-slim` fror bisher alle Pakete der Basisschicht ein.
  Ein Neubau nach einem Trivy-Fund mit Fix holte deshalb weder liblzma5
  (DSA-6549-1, 5.8.1-1+deb13u2) noch libcurl3t64-gnutls (8.14.1-2+deb13u7,
  darunter zwei HIGH). Die Regel „Fund mit Fix erzwingt Neubau“ greift damit
  erst jetzt auch für diese Pakete.
- `golang.org/x/sys` v0.41.0 → v0.49.0 (CVE-2026-39824 / GO-2026-5024).
  Hygiene: Die Lücke liegt nur in `x/sys/windows`, der Läufer baut nur für
  Linux.
- **Beleg (SEC, 14.10.2026, Trivy 0.74.0, lokal gebaut):** vorher 7 Funde mit
  Fix (2 HIGH, 1 MEDIUM, 4 UNKNOWN), nachher **keiner**. HIGH 61 → 59,
  CRITICAL bleibt 1 (openssh CVE-2026-60002 ohne Fix, Ausnahme #1059). Tests
  und `go vet` grün in `golang:1.26.9`.

## 0.1.3 — 2026-10-11 (JanuaPort/januaport#1085; enthält 0.1.2)

Getaggt als `script-runner-v0.1.3`. Enthält alles aus 0.1.2 (#1083 P2, nur
Vorfahren des Standard-Zweigs) und die folgenden Korrekturen. Funde ohne Fix wie
in 0.1.2: Ausnahme bis 2027-01-08 in JanuaPort/januaport#1059. Der
Kuratierungs-Nachweis unten.

| Feld | Wert |
|---|---|
| Image | `ghcr.io/januaport/script-runner` |
| Tag | `script-runner-v0.1.3` (Image-Tag `0.1.3`) |
| Digest (OCI-Index) | `sha256:47e2f63730edb02e4037cddf91d8f632d8822d39cae40ab24edf2e47b84eb568` |
| Plattform | `linux/amd64` (`sha256:113d393ca308e877528635453756b65d2aecf9cc09516a7eaf76a3508bb87513`), sonst keine (der zweite Eintrag ist die Attestation) |
| Art | `service`, eigener Build (Plugins-Repo) |
| Geprüft mit | Sonden der Release-Strecke; der Lauf gegen JanuaPort folgt mit der Belegfahrt JanuaPort/januaport#928 P4c |
| Benötigter Commit von Compose und Profil | `98752f7` (`docker-compose.yml`, `seccomp/jnpt-sandbox-seccomp.json`) |
| Lauf der Sonden | Release-Lauf `38124655517`: hat genau diesen Digest geprüft (SEC C1) |

**Digest** zweimal gemessen am 2026-10-11: Zusammenfassung des Release-Laufs
(`Tag 0.1.3 → sha256:47e2f637…`) und `docker buildx imagetools inspect`. Beide
stimmen überein. SBOM (136 Pakete) und Provenance hängen als Attestation am
Index; die Provenance nennt den Release-Lauf `38124655517`.

**Sonden:** grün im Lauf `38124655517` gegen genau diesen Digest.

**Scan:** Trivy 0.74.0 (Artefakt `trivy-script-runner-v0.1.3`, erstellt
2026-10-11T08:25Z), Scanner `vuln`: **1 critical · 60 high** · 94 medium ·
117 low · 15 unknown. **Kein HIGH oder CRITICAL mit Fix-Fassung.** Alle 61 hohen
Funde sind ohne Fix und dieselben wie in 0.1.1 (openssh-client CVE-2026-60002
CRITICAL, dazu util-linux, libcurl/gnutls, libgnutls, libexpat, ncurses, Perl,
libsystemd/libudev, libacl). Sie laufen als Ausnahme bis 2027-01-08 in
JanuaPort/januaport#1059, eingeordnet von SEC: fremde Eingabe nur vom Git-Server
über ssh und aus dem Pin-Python in der Sandbox ohne Netz; curl/gnutls nicht
erreichbar. Mit Fix nur 3 UNKNOWN.

- LEAD-Nachtrag zu #1085: Der vermittler veröffentlicht `repo_url` atomar
  vor neuen `wanted/<sha>`-Dateien und legt bei einem Schreib- oder
  Rename-Fehler der URL keine neuen Wunschdateien an. Zuvor konnte der
  Abholer bereits die Wunschdatei sehen, aber noch eine leere URL lesen:
  `TestPRCommitNeverExecutable` meldete dann `fetch_failed`, ohne dass Git
  oder die Vorfahren-Prüfung überhaupt liefen. `Once` war bereits synchron;
  kein Rennen in der Zustandsabfrage und kein negativer Git-Befund, der
  falsch zugeordnet wurde. Die Zusicherung `not_on_default_branch` bleibt
  unverändert, ohne zusätzliche Sleeps oder Zusicherungs-Retries.
- Tests zuerst im eigenen Commit `ec7653b`: Zwei deterministische Unterfälle
  verhindern die Veröffentlichung einer Wunschdatei bei Schreib- bzw.
  Rename-Fehlern der URL und prüfen die Veröffentlichung nach Behebung des
  Dateifehlers. Die vollständige Basismessung fand außerdem ein bestehendes
  Test-Rennen in `TestV1SecondConnectionLosesRunAndNextJobGoesToFreshInstance`:
  Die nächste Fake-Sandbox verband vor gelesenem EOF und Slot-Freigabe der
  vorigen. Auch dieser Test nutzt jetzt die vorhandene EOF-Testhilfe; V1
  und alle Zusicherungen bleiben unverändert.
- Die Basismessung mit `-cpu 1` zeigte dasselbe Test-Rennen nach übergroßen
  Rahmen in `TestOversizedFrameLimitAndMediatorSurvives`. Test-Commit
  `3c3c538` wartet auch dort auf EOF und Slot-Freigabe, bevor die nächste
  Fake-Sandbox verbindet. Die Rahmen-Limit- und Folgejob-Zusicherungen
  bleiben unverändert.
- Abholer (#1085): `-c gc.auto=0` und `-c maintenance.auto=false` gehören
  zur Härtung jedes Git-Aufrufs, einschließlich `init`, `config`, `fetch`,
  `ls-remote`, `cat-file` und `merge-base`. Damit startet Fetch keine
  automatische GC oder abgelöste Maintenance, die nach dem Git-Aufruf noch
  in `objects/` arbeitet und mit dem Entfernen des Stores konkurriert.
  Keine eigene GC und keine Store-Pflege im Abholer.
- Tests zuerst im eigenen Commit `5194fb0`: Literal-Prüfung beider Optionen
  vor jedem Unterbefehl über den Git-Runner-Fake, für SHA-1 und SHA-256;
  die vorhandene Härtungsprüfung zieht beide Optionen nach. Der Ausfall-Test
  und sein Cleanup bleiben unverändert.

**Verifikation des LEAD-Nachtrags am 11.10.2026:** Container
`jnpt1085-followup`, Image `golang:1.25.13`, Git 2.47.3, über
`GOTOOLCHAIN=auto` Go 1.26.9. Der unveränderte PR-Test wurde mit
`GOMAXPROCS=1` und per strace um 100 ms verzögertem `renameat` gezielt rot:
Der Trace zeigt die sichtbare Wunschdatei, das Lesen von `repo_url = "\n"`
vor deren Umbenennung und das Schreiben von `fetch_failed`, ohne Git-Aufruf.
Mit dem Fix ist dieselbe Probe grün und erreicht die Vorfahren-Prüfung.
Die neue Veröffentlichungsregression war vor dem Fix in beiden Unterfällen
rot und ist danach grün.

Vollständige Paketserien, jeweils `go test -count=50 -v` auf
`./internal/mediator/ ./internal/fetcher/`, zusätzlich mit `-cpu 1`.
Zahlen sind fehlgeschlagene **Testausführungen**; jeder Tabellenlauf enthält
50 Wiederholungen je Paket:

| Stand | CPU | Mediator-Fehler | Fetcher-Fehler |
|---|---|---|---|
| Vorher (`9d75462`) | Standard | 1 (V1-Test) | 0 |
| Vorher (`9d75462`) | `-cpu 1` | 89 (48 V1, 41 übergroße Rahmen) | 0 |
| Zwischenstand: Produkt-Fix und V1-Testhilfe | Standard | 0 | 0 |
| Zwischenstand: Produkt-Fix und V1-Testhilfe | `-cpu 1` | 34 (übergroße Rahmen) | 0 |
| Endstand: beide Sandbox-Übergänge synchronisiert | Standard | 0 | 0 |
| Endstand: beide Sandbox-Übergänge synchronisiert | `-cpu 1` | 0 | 0 |

Die 89 Fehler der CPU-Basismessung verteilen sich auf 49 von 50
Paketwiederholungen. Der PR-Test selbst war in allen regulären Serien grün;
sein Fehler wurde gezielt durch die verzögerte Veröffentlichung reproduziert.
Fetcher: in allen sechs Serien grün. Keine Cleanup-Fehler und keine
`--- SKIP`-Zeile. Zusätzlich jeweils 50 grüne Wiederholungen mit `-race`
und `-cpu 1` für PR-/Veröffentlichungsregression, beide V1-Tests und den
Test für übergroße Rahmen. `go build ./...`, `go test -count=1 -v ./...`
(alle zehn internen Pakete grün, Root ohne Tests) und `golangci-lint run`
v2.9.0 erfolgreich, 0 Befunde. `CLAUDE.md` und Codekommentar beschreiben
die Veröffentlichungsreihenfolge; die V1-Testhilfe ist ebenfalls nachgezogen.

**Lokale Verifikation am 11.10.2026 (#1085):** Container
`jnpt1085-validation`, Image `golang:1.25.13`, Git 2.47.3;
`GOTOOLCHAIN=auto` lädt wegen `go.mod` Go 1.26.9. Die Literal-Tests waren
vor dem Fix rot und danach grün. Stabilitätsprüfung jeweils dreimal
`go test -count=30 -run TestOutagePreservesOnlyApprovalsForSameRepository ./internal/fetcher/`:
vorher **90 Wiederholungen, 0 Fehlschläge**, nachher **90 Wiederholungen,
0 Fehlschläge** (je 810 Unterfälle). Der gemeldete Cleanup-Fehler wurde
lokal nicht reproduziert.

Ein zusätzlicher Prozess-Trace je Zustand bestätigt den verdächtigten
Mechanismus, nicht die konkrete CI-Fehlerursache: Vorher startet Fetch
`git maintenance run --auto --no-quiet --detach`, mit `setsid()` und
15 Anlageversuchen für `store.git/objects/maintenance.lock`; nachher gibt
es im Store weder Maintenance-Prozesse noch solche Zugriffe. Fünf weitere
automatische Maintenance-Aufrufe betreffen in beiden Traces nur den Aufbau
des Test-Remotes, vor den Ausfall-Unterfällen. Der lokale Runner-Adapter
startet echtes Git und reicht die Härtung weiter. Beide Trace-Läufe sind grün.

`go build ./...`, `go test -count=1 -v ./...` (alle zehn internen Pakete
grün, Root ohne Tests) und `golangci-lint run` v2.9.0 (mit Go 1.26.9 gebaut,
0 Befunde) erfolgreich. Keine `--- SKIP`-Zeile im ausführlichen Testlog.

## 0.1.2 — 2026-10-11 (JanuaPort/januaport#1083, P2) — getaggt, nicht veröffentlicht

Getaggt als `script-runner-v0.1.2`, **nicht veröffentlicht:** Die Unit-Tests der
Release-Strecke (Lauf `38121476095`, zwei Versuche) scheiterten am Test-Rennen
nach `git gc --auto`/Maintenance (#1085). Es wurde kein Image gebaut. Ausgeliefert
wird 0.1.3. Funde ohne Fix (openssh-client CVE-2026-60002
CRITICAL und 60 HIGH aus 0.1.1, unverändert) laufen als Ausnahme bis 2027-01-08 in
JanuaPort/januaport#1059. Der Kuratierungs-Nachweis mit dem Digest folgt nach dem
Release-Lauf.

- SEC L3 / LEAD Delta v2: Jeder Pin muss Vorfahr (oder gleich) dem Kopf des
  Remote-Standard-Zweigs sein, unabhängig davon, wer pinnt. Jeder Durchlauf
  mit gewünschten Commits löst `git ls-remote --symref origin HEAD` frisch
  auf, holt exakt den angekündigten Kopf-Hash und prüft
  `git merge-base --is-ancestor <sha> <kopf>`. Kein konfigurierbarer Zweig.
- Commits nur auf Seitenzweigen oder unter `refs/pull/*` werden als
  `invalid/not_on_default_branch` abgewiesen. Das ist der einzige zusätzliche
  Grund-Wert im Gateway-Vertrag; Auflösungs-, Fetch- und Git-Prüffehler
  verwenden bei noch nicht freigegebenen Commits `fetch_failed` und erteilen
  keine neue Freigabe.
- LEAD-Nachbesserung: Ausfall widerruft nicht, nur ein negativer
  Vorfahren-Befund widerruft. Bereits geprüfte Freigaben für dieselbe
  `repo_url` bleiben bei Auflösungs-/Fetch-Fehlern, Timeout, zu großer
  HEAD-Antwort und anderen Git-Prüffehlern erhalten; eine Warnung enthält
  weder URL noch Git-Fehlertext. Nur Exit 1 der Vorfahren-Prüfung widerruft
  mit `not_on_default_branch`. Ein Repository-Wechsel leert weiter alle
  Freigaben. Regressionstests zuerst im eigenen Commit `f2ece44`, einschließlich
  Fetcher → Mediator → weiterhin `ready` und angebotener Werkzeuge.
- Gespeicherte und früher gültige Commits werden erneut geprüft: Entfernt
  ein Force-Push einen Pin aus der Abstammung, verliert er seine Freigabe.
  Der Mediator prüft die an die Repository-URL gebundene Freigabe vor seinem
  Cache und vor jeder Codeübergabe. Alte Store-Objekte ohne Freigabe bleiben
  zunächst `pending`; laufende Skripte werden nicht abgebrochen.
- Dieselbe Härtung für jeden Git-Aufruf; `ls-remote` nutzt dieselbe temporäre
  Deploy-Key-Kopie und denselben TOFU-Weg wie `fetch`. Keine Tags, kein
  `FETCH_HEAD`, keine zusätzlichen Protokolle oder Netz-Ziele.
- Tests zuerst in eigenem Commit: echte lokale Bare-Remotes für Standard- und
  Seitenzweig, PR-Referenz, `trunk`, Auflösungsfehler und Force-Push. Die
  Regression `TestPRCommitNeverExecutable` prüft Fetcher → Mediator →
  verweigerten Aufruf ohne Sandbox-Job.
- Docker-Sonden erlauben `P2_PREFIX` für getrennte Container- und Netznamen;
  auch kurzlebige Hilfscontainer werden benannt. Bestehende, zuvor ignorierte
  Rückgabewerte beim Schließen und Schreiben in Hashes sind ausdrücklich
  ignoriert, damit `golangci-lint` 2.9.0 ohne Befunde läuft.
- Keine Veröffentlichung, kein Tag und kein Release- oder Scan-Nachweis
  aus der Release-Strecke.

**Lokale Erstverifikation am 11.10.2026:** Test-Commit `6aaa745` vor der Umsetzung.
`go build ./...`, `go test -count=1 -v ./...` (alle zehn internen Pakete grün,
Root ohne Tests) und `golangci-lint run` 2.9.0 (0 Befunde) im Container
`golang:1.25.13`. Wegen `go.mod` lädt `GOTOOLCHAIN=auto` darin Go 1.26.9;
der Linter wurde mit dieser Toolchain gebaut. 20 Docker-Sonden unter runc
gegen das endgültige lokale Image grün (219,485 s, Exit 0). Keine
`--- SKIP`-Zeile in Unit-Tests oder Sonden.

**Lokaler Erstscan:** Trivy 0.74.0, Image als Datei, Scanner `vuln`:
1 CRITICAL, 60 HIGH, 94 MEDIUM, 117 LOW, 15 UNKNOWN.
Kein HIGH/CRITICAL mit verfügbarer Fix-Fassung. Der CRITICAL-Fund bleibt
`openssh-client` / CVE-2026-60002 ohne Fix (siehe 0.1.1). Config-Digest des
gescannten und durch die Sonden geprüften Images:
`sha256:524836bb1baa5ca1d0483eba0b24b85d0f1dc17e24c063997c728b28683cb089`.
Dies ist kein Kuratierungs-Nachweis aus der Release-Strecke.

**LEAD-Nachbesserung, erneut verifiziert am 11.10.2026:** Test-Commit
`f2ece44` enthält ausschließlich Tests; die Ausfall-Regressionen scheiterten
vor der Umsetzung gezielt. Danach `go build ./...` und
`go test -count=1 -v ./...` im Container `golang:1.25.13` mit
`GOTOOLCHAIN=auto` (effektiv Go 1.26.9): alle zehn internen Pakete grün,
Root ohne Tests. `golangci-lint run` 2.9.0: 0 Befunde;
`seccomp/derive.py --check`: unverändert. Alle 20 Docker-Sonden unter runc
gegen das neu gebaute Image grün (218,700 s, Exit 0). Keine
`--- SKIP`-Zeile in Unit-Tests oder Sonden. Trivy 0.74.0, Scanner `vuln`,
erneut gegen dieses Image: unverändert 1 CRITICAL, 60 HIGH, 94 MEDIUM,
117 LOW, 15 UNKNOWN; kein HIGH/CRITICAL mit verfügbarer Fix-Fassung.
Docker-Image-ID des geprüften und gescannten Images:
`sha256:4691ea16a8eb5cee49887c1b157b1ef3ba486f7a6f4e99934582c819d9369dcc`.
Fassung bleibt 0.1.2, unveröffentlicht; kein Nachweis aus der Release-Strecke.

## Nur Test nach 0.1.1, ohne eigenes Release (JanuaPort/januaport#1056)

- Nur Test: `TestNewConnectionOnlyAfterEOF` wartet nach dem Schließen des
  Fake-Wächters auf das vom Mediator gelesene EOF und die Freigabe des Slots.
  Die V1-Prüfung vor EOF bleibt erhalten; kein Produktcode geändert, kein
  Release (JanuaPort/januaport#1056).

## 0.1.1 — Neubau gegen Trivy-Funde mit Fix (JanuaPort/januaport#928)

Getaggt als `script-runner-v0.1.1` (Release-Lauf `38051307623`).
**0.1.0 wird nicht katalogisiert:** Der Trivy-Bericht des Release-Laufs
`38044703224` (Digest `sha256:ee9ae6b07472aeb42271c75f4e0703a251e4dcb272b4c2602ed38e94c7c1c0ef`)
zeigt hohe Funde, für die es einen Fix gibt; nach der K-Scan-Regel wird ein
solcher Fund durch einen Neubau behoben. Kein Verhalten des Läufers ist
geändert.

- Go-Builder `golang:1.25.13` → `golang:1.26.9`
  (`sha256:d7722066f0b60ceccb6c0643cbed1f5f9e15506ac237146c95333504d7805d89`),
  `go.mod` `go 1.26.9` (die CI testet mit `go-version-file: go.mod`), der
  Test-Läufer der Sonden ebenso. Behebt in der Go-Standardbibliothek
  CVE-2026-78667, CVE-2026-78669 und CVE-2026-97031 (HIGH).
- Laufzeit-Basis `python:3.12-slim` neu gepinnt auf
  `sha256:a6e34c598f2467ed0e9a8d349809fcd8b5c603269512df273a0bb1784edc11b1`
  (Debian 13.7, Python 3.12.15). Darin `openssl`/`libssl3t64`
  `3.5.7-1~deb13u3` (CVE-2026-84782) und `libpcre2-8-0` `10.46-1~deb13u3`
  (CVE-2026-103111). Ein eigenes `apt-get install --only-upgrade` ist dafür
  nicht nötig.
- Wächter `TestDockerfile`: Go-Builder 1.26 per Digest, und `go.mod` nennt
  dieselbe Go-Fassung wie der Builder.
- **openssh-client CVE-2026-60002 (CRITICAL):** Use-after-free im Client,
  nicht blockierend, kein Fix verfügbar; Neubau, sobald Debian 13 openssh
  ≥ 10.4p1 liefert. Der abholer nutzt den Client für git über ssh.

**Scan** mit Trivy 0.74.0 (wie die Release-Strecke: Image als Datei,
`--scanners vuln`), Zählung HIGH und CRITICAL:

| | mit Fix | ohne Fix |
|---|---|---|
| 0.1.0, Release-Lauf `38044703224`, Datenbank vom 10.10.2026 | 7 HIGH (stdlib ×3, openssl ×3 Pakete, libpcre2) | 1 CRITICAL, 60 HIGH |
| 0.1.1, lokaler Build `linux/amd64`, Datenbank vom 10.10.2026 | **0** | 1 CRITICAL, 60 HIGH |

Die 61 Funde ohne Fix (Status `affected`, bei Perl `fix_deferred`) liegen in
Debian-Paketen der Basis: openssh-client (CVE-2026-60002 CRITICAL,
CVE-2026-59999, CVE-2026-60000), util-linux und seine Bibliotheken, libcurl
(gnutls), libgnutls, libexpat, ncurses, Perl, libsystemd/libudev, libacl. Die
Funde mit Fix in MEDIUM und LOW sind ebenfalls weg (0.1.0: 35 bzw. 7, 0.1.1:
0). Offen mit Fix, nur UNKNOWN: `liblzma5` `5.8.1-1+deb13u2` (DSA-6549-1) und
`golang.org/x/sys` v0.44.0 (CVE-2026-39824). Der Kuratierungs-Nachweis folgt
nach dem Release-Lauf mit dem Digest aus der Strecke.

## 0.1.0 — 2026-10-10 (getaggt, nicht katalogisiert; JanuaPort/januaport#928, P2)

Tag `script-runner-v0.1.0` → `db298d2`, Release-Lauf `38044703224`. Abgelöst durch 0.1.1 (Funde mit Fix, siehe oben).

### Auslieferung (P4a)

- Release-Strecke `.github/workflows/script-runner-release.yml`, Auslöser nur
  der Tag `script-runner-vX.Y.Z`: Unit-Tests → Seccomp-Herleitung → ein Build
  (nur `linux/amd64`, SBOM, Provenance `mode=max`) per Digest nach
  `ghcr.io/januaport/script-runner` ohne Tag → Docker-Sonden gegen genau
  diesen Digest mit Vergleich des Config-Digests (SEC C1) → Tag `X.Y.Z`.
  Trivy-Bericht als Artefakt im Job ohne Schreibrecht (SEC C2), kein Gate.
- CI: `script-runner.yml` und `kartei-rpa.yml` laufen nur noch bei Push auf
  `main` und per Hand; `secret-scan.yml` unverändert auf jedem Push.
- Deploy-Beispiele: Deskriptor mit echtem `IMAGE_REPO` und dem runtime-key in
  `REQUIRE` (ohne Schlüssel `unprovisioned` statt `failed`); neues
  `deploy/.env.example` mit `runc` als Standard.
- runsc-Sonde mit gepinnter gVisor-Fassung `release-20260928.0` und SHA-512
  statt `release/latest`.
- E1 belegt: Compose löst den relativen Profilpfad gegen das
  Projektverzeichnis auf, auch mit cwd `/` (Sonde
  `TestE1SeccompProfileFromProjectDirWithCwdRoot`). Die Compose bleibt
  unverändert.

### Nachzug Vertrag Fassung 4 (englische Namen)

- Der Manifest-Prüfer sperrt das Werkzeugpräfix `script_` statt `skript_`: Das
  Gateway registriert je Pin `script_<name>`, ein Skript darf also kein
  Skript-Werkzeug deklarieren (keine Rekursion). `skript_` hat keine
  Sonderrolle mehr. Golden-Dateien unverändert.

### Nachzug SEC-Zweitprüfung (Bedingung vor dem Merge)

- Compose-Wächter deny by default: `KnownFields(true)`, dazu ausdrückliche
  Verbote für `volumes_from`, `userns_mode`/`pid`/`uts`/`cgroup` `host`,
  `ipc` `host`/`shareable`, `network_mode` `host`/`container:*`, `devices`,
  `sysctls`, `extra_hosts`; Negativproben je Dienst.
- `ipc`, `pid` und `network_mode`: neben `container:<name>` ist auch
  `service:<name>` verboten (SEC-Abnahme, Nachzug).
- Symlink im Pin-Pfad meldet `symlink` — mit Tabellenfällen (SHA-1/SHA-256,
  jeder Pfadbestandteil, auch im vermittler) belegt; der bisherige Code tat
  das bereits.

### Nachzug Vertrag Fassung 3 (B1, B2, SEC-Auflagen)

- **B2:** Der Wächter prüft vor `hello` selbst, dass unser Seccomp-Profil
  greift (`process_vm_readv` → genau EPERM), und meldet `"profile": "jnpt"`
  oder `"other"`. Der vermittler bedient nur bei Seccomp-Modus 2 **und**
  `profile: "jnpt"`; sonst `isolation: invalid`. Sonden: Docker-Standardprofil
  und `unconfined` → invalid, unser Profil → bedient.
- **B1:** gVisor als eigener Runtime-Eintrag `runsc-jnpt` mit
  `runtimeArgs: ["--oci-seccomp", "--host-uds=open"]`
  (`deploy/daemon.json.example`, `JNPT_SCRIPT_RUNNER_RUNTIME=runsc-jnpt`);
  Rezept der runsc-Sonde in `probe/run-runsc.sh`.
- `/healthz`: nur `ok`/`not ready`, jeder andere Pfad 404; Grenze in
  `CLAUDE.md` benannt. Ratifizierte Auslegungen in `CLAUDE.md` markiert.

### Erste Fassung

Erste Fassung, **im Bau**; noch nicht auf einer Anlage gelaufen, kein
Katalogeintrag, kein veröffentlichtes Image.

- Ein Go-Binary mit drei Unterbefehlen: `mediator` (vermittler), `guard`
  (Wächter, PID 1 der Sandbox), `fetcher` (abholer); MCP über
  `github.com/modelcontextprotocol/go-sdk` v1.7.0.
- Draht-Vertrag Fassung 1 + 2 + Nachtrag 2a; Golden-JSON für `tools/list`, die
  Aufruf-Header und jede Ende-Klasse unter `contract/golden/`.
- Image: `python:3.12-slim` und `golang:1.25.13` per Digest gepinnt, git
  (Debian 2.47.3, sha1dc) und ssh-Client, pip und ensurepip entfernt.
- Seccomp-Profil `seccomp/jnpt-sandbox-seccomp.json`, hergeleitet aus dem
  Docker-Standardprofil (moby/profiles @ a2187282) per `seccomp/derive.py`.
- Compose `jnpt-plugin-script-runner` nach Vertrag §6, Beispiele für
  tmpfiles-Zeilen und Host-Deskriptor unter `deploy/`.
- Verifiziert: Unit-Tests und 15 Docker-Sonden unter runc (Docker Desktop,
  WSL2-Kernel 5.15) und unter runsc (gVisor release latest, Wegwerf-dind).

## Vorlage: Kuratierungs-Nachweis je Release

Je Release ein Abschnitt nach diesem Muster, **über** „Unveröffentlicht“,
geschrieben nach dem grünen Lauf der Release-Strecke und vor dem
Katalogeintrag. Ein Katalogeintrag ist keine Aussage, dass das Image frei von
bekannten Schwachstellen ist; er sagt, dass genau dieser Digest gemessen,
gescannt und mit der genannten JanuaPort-Fassung gelaufen ist.

```markdown
## vX.Y.Z — <Datum>

| Feld | Wert |
|---|---|
| Image | `ghcr.io/januaport/script-runner` |
| Tag | `script-runner-vX.Y.Z` (Image-Tag `X.Y.Z`) |
| Digest (OCI-Index) | `sha256:…` |
| Plattform | `linux/amd64` (`sha256:…`), sonst keine |
| Art | `service`, eigener Build (Plugins-Repo) |
| Geprüft mit | JanuaPort x.y |
| Benötigter Commit von Compose und Profil | `<Commit im Plugins-Repo>` (`docker-compose.yml`, `seccomp/jnpt-sandbox-seccomp.json`) |
| Lauf der Sonden | Release-Lauf `<Lauf-ID>` — hat genau diesen Digest geprüft (SEC C1) |

**Digest** zweimal gemessen am <Datum>: Zusammenfassung des Release-Laufs und
`docker buildx imagetools inspect`. Beide stimmen überein. SBOM und Provenance
hängen als Attestation am Index.
[Signierte Build-Provenance](README.md#build-provenance-prüfen) für diesen
Index und Release-Tag geprüft am <Datum>, Negativprobe <Ergebnis>.

**Sonden:** grün im Lauf `<Lauf-ID>` gegen genau diesen Digest, darunter R12
(kein pip), sha1dc und B2 (fail-closed). Der Config-Digest des geprüften
Images ist gleich dem der amd64-Plattform des gepushten.

**Scan:** Trivy <Fassung> (Artefakt des Laufs), Datenbank vom <Datum>, Scanner
`vuln`: **<n> critical · <n> high** · <n> medium · <n> low · <n> unknown.
Hohe Funde einzeln, je mit behobener Fassung oder Begründung.

**Inhalt:** git <Fassung> (Debian-Build mit sha1dc), ssh-Client, Perl (als
Abhängigkeit von git), Python <Fassung> ohne pip und ensurepip, das
Go-Binary `script-runner`.

**Isolation:** Unter runc begrenzen das Seccomp-Profil, AppArmor
`docker-default` und `cap_drop: ALL` die Sandbox. Unter runsc ist der
gVisor-Kern die Grenze. Den Sandbox-Prozess auf dem Host begrenzt runsc mit
seinem eigenen Seccomp-Filter. AppArmor wirkt nur unter runc.

**Grenzen v1:** etwa 30 Prozesse unter gVisor (runsc); aus bei PostgreSQL
(`JNPT_DB_DRIVER=postgres`), auch bei nur einer Gateway-Instanz; die Ausgabe
des Skripts selbst wird nicht pseudonymisiert; nur `linux/amd64`; ein Image,
das eine neue Compose oder ein neues Profil braucht, ist ein Wartungsschritt
mit Runbook-Eintrag, kein stilles Katalog-Update.

**Entscheid:** <katalogisiert / nicht katalogisiert>, weil <Begründung>.

Quelle: JanuaPort/januaport#928.
```
