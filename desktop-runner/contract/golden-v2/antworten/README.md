# Kernantworten Server-Vertrag 2 (Decoder-Goldens des Server-Läufers)

Läuferteil von JanuaPort/januaport#1735: Der Läufer im Server-Modus (Vertrag 2, Container) liest diese echten Antworten des
Kerns über seinen echten API-Weg strikt (`internal/client/vertrag2_antworten_test.go`).

**Herkunft: Kern-Goldens.** Bytegleich gespiegelt aus dem Kern, `internal/desktop/testdata/golden-v2/` (Branch
`claude/project-thread-8jijup` @ 5d99ef3): Config, Heartbeat, Claim mit Container-Auftrag und Start, je für ein
Server-Gerät mit Vertrag 2 und `container_runtime: rootless`. `ohne_optin`: keine Opt-in-Header; `fremde_optin`: alle
drei Desktop-Opt-in-Header (Folgelauf, Sofortstart, App-Bilder), die ein Server-Läufer nie sendet. Je Paar sind beide
byte-gleich: Der Kern gibt Vertrag 2 keine Desktop-Felder.

**Normalisiert:** Gerätekennung (`0123456789abcdef`), Auftragskennung, Zeitpunkte, `run_token` und der Image-Digest
(`commit`) auf 64 mal `a`. Das Manifest liegt als Kernbytes schon in `../manifest_container_canonical.bin`.
