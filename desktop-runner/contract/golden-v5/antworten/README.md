# Kernantworten Vertrag 5 (Decoder-Goldens des Läufers)

Läuferteil von JanuaPort/januaport#1735: Der Windows-Läufer liest diese echten Antworten des Kerns über seinen
echten API-Weg strikt (`internal/client/vertrag5_antworten_test.go`). Ein neues Pflichtfeld, ein unbekanntes Feld
ohne Opt-in-Header oder ein umbenanntes Feld macht den Test rot.

**Herkunft:** Kern `main` cd9101a8a, `cmd/jnpt` mit der Testumgebung `newSofortEnv` (Gerät `dedicated`, Schalter
`fern`), Vertrag-Header `5`. Opt-in-Header je Datei: `ohne_optin` keiner; `folgelauf`, `sofortstart`, `app_bilder`
je einer; `alle_optin` alle drei. Der Kern kennt `X-Jnpt-Desktop-App-Bilder` noch nicht (#1729 Kernteil offen),
deshalb ist `config_app_bilder.json` byte-gleich zu `config_ohne_optin.json`.

**Normalisiert** (sonst bytegleich zum Kern): Gerätekennung `0123456789abcdef`, Auftragskennung, alle Zeitpunkte
`2026-12-08T18:00:00Z`, `run_token` und `sig` (Platzhalter, keine echten Werte). Die Signatur prüft dieser Test nicht;
das tun die Manifest-Goldens daneben.

Sobald der Kernteil von #1735 eigene Antwort-Goldens hat, werden diese Dateien aus ihnen gespiegelt (kopiert, nicht neu
serialisiert) und die Herkunft hier umgestellt.
