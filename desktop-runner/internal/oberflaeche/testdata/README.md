# Kern-Beispiele zur Oberfläche (Spiegel)

Herkunft: `januaport/januaport`, Commit `4021e6a72e95b66b4351319fac2f04be7f5976be` (JanuaPort/januaport#1919, Paket K1,
noch nicht gemergt), Ordner `internal/heilung/testdata/oberflaeche/`. Die Regeln dazu stehen dort in
`internal/heilung/doc/oberflaeche.md`.

Bytegleich kopiert, nicht neu serialisiert; `SHA256SUMS` hält die Summen fest (`golden_test.go`). Ändert der Kern
seine Beispiele, werden die Dateien erneut bytegleich gespiegelt, `SHA256SUMS` neu geschrieben und der Commit oben
nachgezogen.

- `tabelle/`: was der Leser für `oberflaeche.json` annimmt (`gueltig`) und abweist (`ungueltig`), genau wie der Kern.
- `aufbau/`: die Form, die der Kern vom Läufer annimmt. Jede Ausgabe der Tests wird gegen diese Regeln geprüft.
- `filter/`: ein Aufbau, die Tabelle dazu und das Ergebnis des Kernfilters. Der Gerätefilter muss dasselbe liefern.
