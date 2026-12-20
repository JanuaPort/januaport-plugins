# Laufkern

Das Go-Modul teilt Laufschleife, Rahmenprotokoll und Bibliotheksprüfung
zwischen JanuaPort-Läufern. Es verwendet ausschließlich die Standardbibliothek.

## Unveröffentlicht

Das Paket [libs](libs) prüft Locks und Wheels und verwaltet den Cache.
Aufrufer liefern Wheel-Inhalte über `Source` und halten während eines Laufs
eine Leihe über `Manager.Acquire`. Die [Moduldokumentation](CLAUDE.md)
beschreibt Sicherheitsgrenzen und Tests.
