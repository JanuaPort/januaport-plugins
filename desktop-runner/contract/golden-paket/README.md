# Golden: Geräte-Hülle mit Bibliothekspaket (JanuaPort/januaport#2224)

Nutzt ein Skript für Windows- oder Linux-Läufer ein geteiltes
Bibliothekspaket, liefert `GET /api/device/v1/packages/<commit>?path=…` eine
Hülle mit zwei Bündeln. Dieser Ordner ist die Quelle dafür; script-runner und
Kern rechnen die Bytes nach oder spiegeln sie bytegleich. `golden/` und die
übrigen Vertragsordner bleiben unverändert.

## Draht

- Der Läufer sendet beim Abruf eines Skript-Pins genau einen Kopf
  `X-Jnpt-Bibliothekspaket: 1`. Jeder andere Wert und jede Wiederholung zählen
  nicht. PC-Apps senden den Kopf nie.
- Nennt `jnpt-desktop.yaml` ein Paket und ist der Kopf gültig:
  `Content-Type: application/vnd.jnpt.gitobjects-paket.v2`.
- Ohne Verweis bleibt `application/vnd.jnpt.gitobjects.v1`, bytegleich mit und
  ohne Kopf.
- Mit Verweis, ohne gültigen Kopf: `404 not_found`, nie ein Bündel ohne
  Bibliotheken.

## Aufbau

| Bytes | Inhalt |
|---|---|
| 8 | ASCII `JNPTPKG2` |
| 4 | Länge des Skriptbündels, uint32 big-endian |
| n | Bündel `gitobjects` zum Ordner `scripts/demo` |
| 4 | Länge des Paketbündels, uint32 big-endian |
| m | Bündel `gitobjects` zum Ordner `pakete/auswertung/3` |

Danach steht nichts. Beide Bündel haben das heutige Format und denselben Commit
und Algorithmus. Die ganze Hülle ist höchstens 128 MiB groß.

## Dateien

| Datei | `huelle_sha256.bin` | `huelle_sha1.bin` |
|---|---|---|
| Größe | 2271 Bytes | 2015 Bytes |
| SHA-256 | `eb462937e0e4c98dedcf3742f4be68e4569f6fff94d48e35948fd4a662c82393` | `afef27780d7846c61934dec16bf354c1834f8161f3fcac4267ec8d49cc5e2ea1` |
| Commit | `36886c47521a5662f15331dd698d307a19a32df776366deb97f8432863635a10` | `1962b5a96246ae2cfc0ad2b794c4e3246e4dc3a6` |
| Länge Skriptbündel | 1071 | 949 |
| Länge Paketbündel | 1184 | 1050 |
| Reihenfolge der Objekte | nach ID sortiert (Kern, aus seinem Speicher) | Commit, Vorfahren, Tiefensuche (script-runner, aus git) |

Beide Reihenfolgen sind für den Bündelprüfer gültig.

## Inhalt

Pin `demo`, Ordner `scripts/demo`, Paketordner `pakete/auswertung/3`.

- `scripts/demo/jnpt-desktop.yaml` mit
  `requirements: pakete/auswertung/3/requirements.lock`
- `scripts/demo/main.py`
- `scripts/demo/python-3.12.10-embed-amd64.zip`: eine Attrappe mit einer
  Datei `python.exe` (kein echtes Embed-ZIP; Tests setzen dafür die Allowlist)
- `pakete/auswertung/3/requirements.lock` (ein Eintrag `demo==1.0` mit SHA-256)
- `pakete/auswertung/3/wheels/demo-1.0-py3-none-any.whl` (reines Wheel,
  unkomprimiert)

Autor- und Committer-Zeile: `Test <test@example.invalid> 1793620800 +0000`,
Nachricht `Fixture`. Neu schreiben (nur bei einer Vertragsänderung):
`go test -run TestPaketGolden -update` im Ordner `contract`.
