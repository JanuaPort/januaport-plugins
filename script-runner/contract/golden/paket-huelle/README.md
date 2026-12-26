# Golden: Speicherbündel mit Bibliothekspaket (JanuaPort/januaport#2224)

`huelle.bin` ist eine kleine, gültige Hülle. Sie entsteht aus festen Eingaben
durch `TestGoldenEnvelope` in `script-runner/internal/huelle`; der Kern
spiegelt die Datei bytegleich. Neu schreiben (nur bei einer Vertragsänderung):
`go test ./internal/huelle/ -run TestGoldenEnvelope -update`.

| Feld | Wert |
|---|---|
| Größe | 2017 Bytes |
| SHA-256 | `c980b09b387c612a967722fb9d6a80d4542467f36053c6f7ee58fbb7b2f599a3` |
| Content-Type | `application/vnd.jnpt.gitobjects-paket.v2` |
| Algorithmus | sha256 |
| Commit | `de90a58f283fb254a641181d6480e30de7b65307213109e8f7c6d9c5bb941bbd` |
| Pin | `demo`, Ordner `scripts/demo` |
| Paketordner | `pakete/auswertung/3` |

## Aufbau

| Bytes | Inhalt |
|---|---|
| 8 | ASCII `JNPTPKG2` |
| 4 | Länge des Skriptbündels, uint32 big-endian (817) |
| 817 | Bündel `gitobjects` zum Ordner `scripts/demo` |
| 4 | Länge des Paketbündels (1184) |
| 1184 | Bündel `gitobjects` zum Ordner `pakete/auswertung/3` |

Danach steht nichts. Beide Bündel haben das heutige Format (Kopf, dann Objekte
nach ID sortiert) und denselben Commit.

## Inhalt

- `scripts/demo/jnpt-script.yaml` mit `requirements: pakete/auswertung/3/requirements.lock`
- `scripts/demo/main.py`
- `pakete/auswertung/3/requirements.lock` (ein Eintrag `demo==1.0` mit SHA-256)
- `pakete/auswertung/3/wheels/demo-1.0-py3-none-any.whl` (reines Wheel, unkomprimiert)
