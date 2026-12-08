# Kernantworten Server-Vertrag 2 (Decoder-Goldens des Server-Läufers)

Läuferteil von JanuaPort/januaport#1735: Der Läufer im Server-Modus (Vertrag 2, Container) liest diese echten Antworten des
Kerns über seinen echten API-Weg strikt (`internal/client/vertrag2_antworten_test.go`).

**Herkunft:** Kern `main` cd9101a8a, `cmd/jnpt` mit `newDesktopEnv`, Gerät `server`, gekoppelt mit Vertrag 2 und
`container_runtime: rootless`, Vertrag-Header `2`. `ohne_optin`: keine Opt-in-Header; `fremde_optin`: alle drei
Desktop-Opt-in-Header (Folgelauf, Sofortstart, App-Bilder), die ein Server-Läufer nie sendet. Beide sind byte-gleich:
Der Kern gibt Vertrag 2 keine Desktop-Felder.

**Normalisiert:** nur die Gerätekennung (`0123456789abcdef`).

**Nicht hier, mit Grund:** Manifest (Kernbytes liegen schon als `../manifest_container_canonical.bin`), Claim mit
Container-Auftrag und Start: In dieser Testumgebung ist der Auftragsweg für Server-Geräte nicht verdrahtet (Manifest 503,
Claim 404). Diese Antworten kommen aus dem Kernteil von #1735 und werden dann bytegleich hierher gespiegelt.
