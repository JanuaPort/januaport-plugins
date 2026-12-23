# Änderungen — Bing Webmaster

## 0.1.3 — unveröffentlicht

- Sicherheits-Update des Basis-Abbilds (JanuaPort/januaport#2125): `python:3.12-slim` von Debian 13.7 auf 13.8.
  Schließt die behebbaren hohen Meldungen in openssl, libc6, zlib1g, libzstd1, apt und passwd. Programm,
  Python-Abhängigkeiten und Konfiguration bleiben gleich.

## 0.1.2 — 2026-11-21

- Audit-Befund JanuaPort/januaport#1432: `bing/submit_urls` sperrt Quotenlesung, Prüfung und Batch
  mit einer gemeinsamen `asyncio.Lock` je Adapterinstanz (eine konfigurierte Site). Gleichzeitige
  Aufrufe lesen die Restquote nacheinander; bei zu wenig Rest bleibt es bei 429
  `source_quota_exceeded` ohne Batch. Die Grenze von 100 Adressen gilt weiterhin je Aufruf.
- Regression am echten HTTP-Dienst/Adapter mit zustandsbehaftetem Hersteller-Fake: Restquote 150,
  zweimal 100 Adressen gleichzeitig; nur der erste Batch wird eingereicht, der zweite abgewiesen.
  Mutationsproben entfernen die Sperre bzw. verschieben den Batch aus dem geschützten Abschnitt.
- Quotenvertrag in README, Modulvertrag und SETUP um Parallelität und Sperrumfang präzisiert;
  die offene Herstellerannahme zur aktualisierten Restquote bleibt dokumentiert.

## 0.1.1 — 2026-11-18

**Korrektur von `bing/url_info`** (JanuaPort/januaport#1303, Befunde aus dem Live-Betrieb von 0.1.0).
Nur die Projektion; Routen, Quote, Schreibwege und Vorlagen bleiben unverändert.

- `http_status`: Bings Wert `0` (kein Code bekannt) wird als `null` ausgegeben, jeder andere Wert bleibt.
- `state`: Hat Bing für eine Adresse weder Entdeckungs- noch Crawl-Datum (beide `null`, auch Bings
  „nie“), ist die Antwort `no_data` mit `item: null` statt `ok` mit Nullen. Eine entdeckte oder
  gecrawlte Adresse bleibt `ok`.
- README: `quota_before` ist bei `bing/submit_urls` mit `dry_run` `null`, weil die Vorschau Bing nicht
  aufruft (Verhalten unverändert).
- Mutanten `http-status-zero-kept`, `unknown-url-not-no-data`, `crawled-url-turned-no-data` in
  `tests/mutations.py`.

## 0.1.0 — 2026-11-02

**Erste Fassung** (JanuaPort/januaport#1292, Stufe 1, gebaut/synthetisch geprüft, Live-Abnahme offen).
Privater Python-Beisteller für Bing Webmaster (JSON-Endpunkt `ssl.bing.com`) und IndexNow
(`api.indexnow.org`): drei lesende Routen (`bing/url_info`, `bing/sitemaps`, `bing/submission_quota`)
und drei schreibende (`bing/submit_urls`, `bing/submit_sitemap`, `indexnow/submit_urls`).

- Grund für den Beisteller: Bing nimmt den API-Schlüssel nur als `?apikey=` in der URL; die
  Connector-Specs setzen Credentials nur in Header. Der Schlüssel steht nur in der ausgehenden
  Verbindung des Beistellers.
- Zwei Schlüsselstellen: `plugin-bing-webmaster` (Bridge-Key, zugleich Connector-Credential) und
  `plugin-bing-webmaster-bing` (Bing-Schlüssel), je ein Ordner-Mount und ein eigenes
  Unit-Paar für den Neustart.
- SEC A1: Ausnahmen werden nur als feste Codes weitergegeben (nie Ausnahmetext, nie Body), keine
  Umleitungen, `trust_env=False`, keine Retries, Log nur `route/code/duration_ms`, Bibliotheks-Logger
  auf `CRITICAL`. Tests mit einem lauten synthetischen Schlüssel auf allen Fehlerpfaden.
- SEC A2: Host-Prüfung (https, exakter Host aus der Allowlist, kein Port, keine Zugangsdaten, kein
  Fragment) auch für `url_info`; Antworten bestehen nur aus einer festen Feldliste.
- Schreibrouten: höchstens 100 Adressen je Aufruf, nie über der gemeldeten Bing-Tagesquote,
  `dry_run` ohne Herstelleraufruf, Tagesdeckel 20 je Route und UTC-Tag (nach unten konfigurierbar).
  IndexNow ohne Konfiguration: `not_configured`.
- Release-Strecke `.github/workflows/bing-webmaster-release.yml` (Tag `bing-webmaster-vX.Y.Z`, Image
  `ghcr.io/januaport/bing-webmaster`) und CI `bing-webmaster.yml`, nach dem Muster von
  `google-reporting`. Kein Katalogeintrag (VENDOR, nach Live-Beleg).
- Offen (live zu belegen): Anführungszeichen um `url` bei `GetUrlInfo`, Bedeutung von
  `DailyQuota`/`MonthlyQuota`, Bings Datumswert für „nie“.

## Kuratierung

Noch keine veröffentlichte Fassung. Je Digest trägt GATE hier Scan und Prüfstand ein.
