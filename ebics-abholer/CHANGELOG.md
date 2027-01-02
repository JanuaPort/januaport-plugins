# Changelog — EBICS-Abholer, Katalog-Eintrag `ebics`

Das Image `ghcr.io/januaport/ebics` baut der Workflow
`.github/workflows/ebics-abholer.yml` aus diesem Ordner, ausgelöst durch einen Tag
`ebics-abholer/vX.Y.Z`. Jeder Eintrag hier hält eine Fassung fest: welcher Digest,
was gescannt wurde, mit welcher JanuaPort-Fassung sie geprüft ist und an welchem Tag.

Ein Eintrag sagt nicht, dass das Image frei von bekannten Schwachstellen ist. Er sagt,
dass genau dieser Digest gebaut, gescannt und mit der genannten JanuaPort-Fassung
gesehen wurde.

**K-Scan (Regel, verbindlich):** je Plattform
`trivy image --platform <p> --severity CRITICAL,HIGH --ignore-unfixed --exit-code 1`.
Ein Befund mit Fix wird durch Neubau behoben (Basis oder Abhängigkeit anheben), nicht
weggeschrieben. Ausnahmen nur in `.trivyignore`, je Zeile mit CVE, Grund und `exp:`
höchstens 90 Tage. CRITICAL- und HIGH-Befunde ohne Fix blocken nicht, stehen aber hier.

## Unveröffentlicht

Nichts.

## 2.0.1 — 2027-01-02

Fassung 2.0.1 (JanuaPort/januaport#2386): neue Versuche nach einem Verbindungsabbruch.

| Feld | Wert |
|---|---|
| Image | `ghcr.io/januaport/ebics` |
| Version | `2.0.1` (Tag `ebics-abholer/v2.0.1` → `96bbcbc`, Release-Lauf 53305679917) |
| Digest (OCI-Index) | `sha256:d891f81f5bc8857854fc7534b6f2750e979e43baf6bcec0d11a259d2580f8019` |
| Plattformen | `linux/amd64`, `linux/arm64` |
| Art | Job (einmaliger Lauf per systemd-Timer), kein Dienst |
| Basis | `php:8.5.14-cli-alpine3.24` (per Digest gepinnt), Composer nur in der Bau-Stufe |
| Geprüft mit | Teststrecke im Image ohne Netz (128 Fälle) und sieben Abläufe gegen eine nachgestellte Bank mit TLS und echten Verbindungsabbrüchen; Showcase: HPB-Prüfung „UNVERAENDERT“ und ein Abruf gegen die echte Bank am 2. Januar 2027 um 13:56 UTC, grün mit 0 neuen Dateien; **ein Abruf mit neuen Auszügen und ein echter Verbindungsabbruch mit dieser Fassung stehen noch aus** |
| Datum | 2. Januar 2027 |

**Bindender Scan (2. Januar 2027, Release-Lauf 53305679917):** Trivy 0.75.0 in den Prüf-Jobs je Plattform (`linux/amd64`, `linux/arm64`), CRITICAL/HIGH mit Fix, `--exit-code 1`: bestanden, also **0 behebbare Befunde**. Gescannt wurde das im Lauf gebaute Image; den gepushten Digest hat GATE nicht getrennt nachgescannt. Ausnahmen in `.trivyignore`: keine.

- **Neue Versuche nach einem Verbindungsabbruch (JanuaPort/januaport#2386).** Reißt die
  Verbindung zur Bank ab oder kommt sie nicht zustande, versucht es derselbe Lauf nach
  15, 60 und 180 Sekunden neu, jedes Mal mit einem frischen Auftrag. Bei einem
  Antwortcode der Bank, einem HTTP-Fehlerstatus oder einem ungültigen Zertifikat gibt es
  keinen neuen Versuch.
- Bricht die Verbindung erst bei der Quittung ab, nennt der Lauf die abgelegten Dateien
  (Exit 2) und holt sie nicht im selben Lauf ein zweites Mal.
- Exit-Codes, Zeitgeber und Konfiguration bleiben unverändert.
- Ein Lauf kann dadurch einige Minuten dauern. Vor einem Abruf von Hand mit
  `systemctl status ebics-abholer` nachsehen, ob er noch läuft.

**Umstieg von 2.0.0:** nur das Image tauschen.

## 2.0.0 — 2026-12-31

Fassung 2.0.0 (JanuaPort/januaport#2341), Major, weil der blanke Erstabruf wegfällt (siehe „Kompatibilität“).

| Feld | Wert |
|---|---|
| Image | `ghcr.io/januaport/ebics` |
| Version | `2.0.0` (Tag `ebics-abholer/v2.0.0` → `3abaf0e`, Release-Lauf 52920594248) |
| Digest (OCI-Index) | `sha256:4b1829bd17e1b43cf176732510c68918d26585a74dc04b785646fc70c462434d` |
| Plattformen | `linux/amd64`, `linux/arm64` |
| Art | Job (einmaliger Lauf per systemd-Timer), kein Dienst |
| Basis | `php:8.5.14-cli-alpine3.24` (per Digest gepinnt), Composer nur in der Bau-Stufe |
| Geprüft mit | Teststrecke im Image ohne Netz (Release-Lauf, je Plattform); **kein Abruf gegen eine Bank mit dieser Fassung**, die Pilot-Anlage läuft weiter mit 1.0.1 |
| Datum | 31. Dezember 2026 |

**Bindender Scan (31. Dezember 2026, Release-Lauf 52920594248):** Trivy 0.75.0 gegen
genau `ghcr.io/januaport/ebics@sha256:4b1829bd17e1…` je Plattform, CRITICAL/HIGH mit Fix:
**0 Befunde** für `linux/amd64` und `linux/arm64` (Alpine 3.24.4 und
`composer/installed.json`). Ausnahmen in `.trivyignore`: keine.

**Sicherheit — Neubau gegen bekannte Schwachstellen (JanuaPort/januaport#2341).** Das
Image 1.0.1 trägt nach heutigem Stand (Trivy 0.77.0, 31.12.2026) 18 behebbare Befunde der
Stufe HIGH in openssl, libxml2, sqlite-libs und busybox. Der Neubau spielt die
Alpine-Korrekturen ein.

**Betrieb — Speicher- und Prozessgrenze in der Compose (JanuaPort/januaport#1785).**
`docker-compose.ebics-abholer.yml` setzt `mem_limit: 512m` und `pids_limit: 64`. Das Image
bleibt unverändert; die Grenze wirkt mit der Compose, nicht im Image.

**Sicherheit — der Fehlertext der Bank landet nicht im Journal
(JanuaPort/januaport#1785).** Bei einer `EbicsResponseException` schrieb `fetch.php` den
Bibliothekstext nach `stderr`, und der führt den Report-Text der Bank mit. Jetzt steht nur
der EBICS-Code (sechs Ziffern, sonst „unbekannt") mit einem festen Satz im Protokoll.
Exit-Codes und die Meldung zu Exit `4` bleiben unverändert.

**Sicherheit — der Erstabruf speichert Bankschlüssel nur nach Prüfsummen-Abgleich
(JanuaPort/januaport#1783).** `hpb.php` speicherte beim Erstabruf die Bankschlüssel und
zeigte die Prüfsummen erst danach; der Abgleich war nur ein Texthinweis. Stand `host_url`
bei der Ersteinrichtung falsch, landeten fremde Schlüssel in der Schlüsseldatei, und
gefälschte camt.053 wären als echt durchgegangen. Jetzt verlangt der Erstabruf wie
`--uebernehmen` beide Prüfsummen aus dem Schreiben der Bank
(`php /app/hpb.php --x002=… --e002=…`) und prüft sie vor dem Schreiben mit demselben
Abgleich. Ohne Prüfsummen endet der Lauf vor dem Netzzugriff mit Exit `1`, bei Abweichung
mit Exit `5`; beide Male wird nichts gespeichert. Zum Ansehen der Werte vor dem Erstabruf
dient `hpb.php --pruefen` (zeigt nur an, Exit `0`, kein Schlüsselwechsel-Text). Der Weg mit
`--uebernehmen` ist unverändert.

**Für Bestandsinstallationen (Betreiber-Hinweis, Pflicht im Release-Text und in der
Betreiber-Mail):** Wer den Erstabruf mit einer älteren Fassung gemacht hat, hat die
gespeicherten Bankschlüssel nie maschinell gegen das Schreiben der Bank geprüft. Einmal
`php /app/hpb.php --pruefen` laufen lassen und die angezeigten Prüfsummen von X002 und
E002 Zeichen für Zeichen mit dem Schreiben der Bank vergleichen. Bei einer Abweichung:
keine Auszüge mehr abholen, Bank anrufen.

**Basis angehoben auf `php:8.5.14-cli-alpine3.24` (per Digest gepinnt), vorher 8.5.12.**
PHP 8.5.14 vom 17.12.2026 bringt eigene Sicherheitskorrekturen mit. Das offizielle
Image enthält noch nicht alle Alpine-Korrekturen (am 31.12. offen: sqlite-libs und busybox);
die Laufzeit-Stufe zieht sie per `apk upgrade --no-cache` nach.

**Kompatibilität:** Der blanke Aufruf `php /app/hpb.php` ohne Argumente wird abgewiesen.
Betreiber-Skripte und Runbooks, die ihn für den Erstabruf nutzen, müssen die beiden
Prüfsummen ergänzen. Die Spiegelkopie `deploy/ebics-abholer` im Kern-Repo (#876) ist
nachzuziehen.

## 1.0.1 — 2026-11-18

| Feld | Wert |
|---|---|
| Image | `ghcr.io/januaport/ebics` |
| Version | `1.0.1` (Tag `ebics-abholer/v1.0.1` → `95aad4f`, Release-Lauf 44347623555) |
| Digest (OCI-Index) | `sha256:82648f8715e8a73634a064684fb306eed1e1729c28f88f4ebd8247e09afbaa87` |
| Plattformen | `linux/amd64`, `linux/arm64` |
| Art | Job (einmaliger Lauf per systemd-Timer), kein Dienst |
| Basis | `php:8.5.12-cli-alpine3.24` (per Digest gepinnt), Composer 2.10.3 nur in der Bau-Stufe |
| Bibliothek | unverändert gegenüber 1.0.0 (`composer.lock`) |
| Geprüft mit | Teststrecke `tests/run.php` (104 Fälle, lokal im Image, ohne Netz, auch auf der Pilot-Anlage); Laufbeleg an der Pilot-Anlage am 19.11.2026: Lauf von Hand mit genau diesem Digest, Exit 0 („die Bank hatte nichts Neues“) |
| Datum | 18. November 2026 |

**Bindender Scan (18. November 2026, Release-Lauf 44347623555):** Trivy 0.75.0 gegen
genau `ghcr.io/januaport/ebics@sha256:82648f8715e8…` je Plattform, CRITICAL/HIGH mit Fix:
**0 Befunde** für `linux/amd64` und `linux/arm64` (Alpine 3.24.4 und
`composer/installed.json`). Ausnahmen in `.trivyignore`: keine. Die Tags `1.0.1`,
`ebics-abholer-v1.0.1` und `latest` zeigen auf denselben Index.

**Fehlerbehebung — nicht lesbarer ZIP-Eintrag wird nicht mehr still quittiert
(JanuaPort/januaport#1422).** Lieferte die Bibliothek für einen Eintrag im
ZIP-Container der Bank `false` (CRC- oder Lesefehler), übersprang `ebicsInhalte` ihn;
der Lauf legte den Rest ab, quittierte positiv und endete mit Exit 0 — die Bank strich
den nicht lesbaren Auszug aus dem Vorrat, obwohl er nie abgelegt wurde. Jetzt ist ein
nicht lesbarer Eintrag ein Ablagefehler: Es wird nichts abgelegt, der Empfang wird
negativ quittiert, der Lauf endet mit Exit 3, und der nächste Lauf holt den Auszug
erneut. Ebenso ein Container, aus dem nach dem Übergehen leerer Einträge nichts übrig
bleibt. Leere Einträge werden weiter übergangen; Nicht-ZIP-Antworten (H004) und leere
Rohdaten verhalten sich wie bisher. Die Meldung enthält weder Inhalt noch
Eintragsnamen.

**Basis angehoben auf `php:8.5.12-cli-alpine3.24` (per Digest gepinnt).** Der K-Scan der
alten Basis 8.5.11 vom 27.09. meldete behebbare Befunde in musl, zlib und libcurl
(1 CRITICAL, 5 HIGH); nach der K-Scan-Regel behebt sie ein Neubau, nicht ein Eintrag in
`.trivyignore`.

## 1.0.0 — 2026-10-07

| Feld | Wert |
|---|---|
| Image | `ghcr.io/januaport/ebics` |
| Version | `1.0.0` (Tag `ebics-abholer/v1.0.0` → `07a96be`, Release-Lauf 37677075032) |
| Digest (OCI-Index) | `sha256:c6f43220230616ed4685eb5710c7e096aab3165173fa7ba49fec91a92ed8f370` |
| Plattformen | `linux/amd64`, `linux/arm64` |
| Art | Job (einmaliger Lauf per systemd-Timer), kein Dienst |
| Basis | `php:8.5.11-cli-alpine3.24` (per Digest gepinnt), Composer 2.10.3 nur in der Bau-Stufe |
| Bibliothek | `ebics-api/ebics-client-php` 3.2.0, `setasign/fpdf` 1.8.2 (aus der `composer.lock`) |
| Geprüft mit | JanuaPort 0.71.6 |
| Datum | 7. Oktober 2026 (Bau und Scan vor dem Release) |

**Was sich gegenüber dem bisherigen Selbstbau ändert:** Das Image kommt per Digest aus
der Registry statt aus `docker compose build` auf der Anlage. Es ist mehrstufig gebaut
(Composer und Compiler bleiben in den Bau-Stufen) und auf Alpine umgestellt: entpackt
144 MB (amd64) bzw. 127 MB (arm64) statt 601 MB. Abruflogik, Schlüsselbehandlung,
Nutzer (65532), Mounts (`/ablage`, `/geheim`) und Befehle sind unverändert; die
Teststrecke `tests/run.php` läuft im Image in beiden Architekturen grün (95 Fälle,
ohne Netz). Der Compose-Projektname heißt jetzt `jnpt-plugin-ebics`.

**Scan vor dem Release** (lokal gebautes Image, nicht der Release-Digest): Trivy
0.75.0, Schwachstellen-Datenbank v2 vom 7. Oktober 2026, Scanner `vuln`, Alpine 3.24.2.
Beide Plattformen gleich: **0 kritisch · 0 hoch** · 2 mittel · 0 niedrig; die
Composer-Pakete ohne Befund. K-Scan nach Regel: **grün** für `linux/amd64` und
`linux/arm64`. CRITICAL/HIGH ohne Fix: keine. Ausnahmen in `.trivyignore`: keine.
Die beiden mittleren Befunde haben einen Fix in Alpine und verschwinden mit dem
nächsten Anheben der Basis:

- `nghttp2-libs` 1.69.0-r0: CVE-2026-58055 (behoben in 1.70.0-r0)
- `zlib` 1.3.2-r0: CVE-2026-85091 (behoben in 1.3.2-r1)

**Bindender Scan (7. Oktober 2026, Release-Lauf 37677075032):** Trivy 0.75.0 gegen
genau `ghcr.io/januaport/ebics@sha256:c6f432202306…` je Plattform, CRITICAL/HIGH mit Fix:
**0 Befunde** für `linux/amd64` und `linux/arm64` (Alpine 3.24.2 und
`composer/installed.json`). Der Versions-Tag `1.0.0` wurde erst danach gesetzt und zeigt
nachweislich auf denselben Index. Attestationen am Index: SBOM (SPDX, 349 bzw. 346
Einträge je Plattform) und SLSA-Provenance. Das Paket ist bis zum GHCR-Flip **privat**.
Die beiden mittleren Befunde aus dem Vorab-Scan oben bleiben bis zum nächsten Anheben
der Basis.

**Laufbeleg:** steht aus — ein Lauf mit genau diesem Digest am Showcase (Start,
Konfig-Prüfung, sauberer Abbruch ohne Schlüssel) und ein Lauf von Hand auf der
Pilot-Anlage mit Exit 0 (JanuaPort/januaport#1005, Schritte 2 und 4).

Quelle: JanuaPort/januaport#1005.
