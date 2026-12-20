# Laufkern

Das Go-Modul teilt Laufschleife, Rahmenprotokoll, ETL-Rohstrom und Bibliotheksprüfung
zwischen JanuaPort-Läufern. Es verwendet ausschließlich die Standardbibliothek.

## Unveröffentlicht

Das Paket [etl](etl) implementiert die Erweiterung für den ETL-Rohstrom.
Der Aufrufer liefert den authentifizierten Zugriff über `Opener`.

Das Paket [libs](libs) prüft Locks und Wheels und verwaltet den Cache.
Aufrufer liefern Wheel-Inhalte über `Source` und halten während eines Laufs
eine Leihe über `Manager.Acquire`. Die [Moduldokumentation](CLAUDE.md)
beschreibt Sicherheitsgrenzen und Tests.
