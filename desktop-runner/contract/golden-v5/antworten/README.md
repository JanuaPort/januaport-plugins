# Kernantworten Vertrag 5 (Decoder-Goldens des Läufers)

Läuferteil von JanuaPort/januaport#1735: Der Windows-Läufer liest diese echten Antworten des Kerns über seinen
echten API-Weg strikt (`internal/client/vertrag5_antworten_test.go`). Ein neues Pflichtfeld, ein unbekanntes Feld
ohne Opt-in-Header oder ein umbenanntes Feld macht den Test rot.

**Herkunft: Kern-Goldens.** Bytegleich gespiegelt (kopiert, nicht neu serialisiert) aus dem Kern,
`internal/desktop/testdata/golden-v5/` (Branch `claude/project-thread-8jijup` @ 5d99ef3). Die 15 Dateien der ersten
Fassung (aus `cmd/jnpt`, Kern main cd9101a8a) sind byte-gleich zu den Kern-Goldens; neu gespiegelt sind
`start_ohne_optin`, `manifest_bild_app_ohne_optin`, `manifest_bild_app_app_bilder`, `manifest_pc_app_ohne_optin` und
`manifest_pc_app_app_bilder`. Opt-in-Header je Datei: `ohne_optin` keiner; `folgelauf`, `sofortstart`, `app_bilder`
je einer; `alle_optin` alle drei. Eine Bild-App fehlt im Manifest ohne `X-Jnpt-Desktop-App-Bilder` und erscheint mit
ihm; eine PC-App ohne Bilder ist mit und ohne Header byte-gleich.

**Normalisiert** (sonst bytegleich zum Kern): Gerätekennung `0123456789abcdef`, Auftragskennung, alle Zeitpunkte
`2026-12-08T18:00:00Z`, `run_token` und `sig` (Platzhalter, keine echten Werte), App-Hashes (`commit` der Apps) auf
64 mal `a`. Die Signatur prüft dieser Test nicht; das tun die Manifest-Goldens daneben.

Ändert der Kern seine Goldens, werden die Dateien erneut bytegleich gespiegelt und `SHA256SUMS` neu geschrieben.
