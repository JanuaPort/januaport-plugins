//go:build windows

// Package edge ist eine angepasste Kopie von github.com/wailsapp/go-webview2 (pkg/edge und internal/w32), MIT,
// Lizenztext in LICENSE, Urhebervermerke in NOTICE. Sie ist Sicherheitskern des Läufers: Wer sie ändert, ändert
// ein Stück, das fremde Seiten berührt.
//
// Herkunft (festgenagelt, in go.mod und go.sum dieselbe Fassung):
//
//	Repository  https://github.com/wailsapp/go-webview2
//	Tag         v1.0.19
//	Commit      11c6e567b916645d5fe6df006681f988ac52c13d
//	go.sum      h1:7U3QcDj1PrBPaxJNCui2k1SkWml+Q5kvFUFyTImA6NU=
//
// Abweichungen vom Original zeigt upstream-diff.sh reproduzierbar (nur Lesen):
//
//	docker run --rm -v "$PWD:/w" -w /w golang:1.26.12 sh internal/edge/upstream-diff.sh
//
// Sie sind gewollt und in desktop-runner/CLAUDE.md beschrieben: Importpfade, //go:build windows, gofmt; kein
// os.Exit und kein log.Fatal; Begin/Ready/Cancel/Close statt Embed (begrenzter Start, Aufrufer wartet);
// errorCallback merkt den ersten Fehler; der Controller-Rückruf kehrt bei jedem Fehler zurück und registriert
// nur Berechtigungen und Prozessabsturz; kein panic; ungenutzte Antwort-Erzeugung entfernt. Aus späteren
// Fassungen übernommen sind zwei Korrekturen (upstream 7f3bc71: kein PutRasterizationScale-Aufruf mit Zeiger statt
// double; upstream 9a5551d: PutShouldDetectMonitorScaleChanges mit BOOL als Wert). Seit #1628 übergibt PutRasterizationScale den double
// als Wert (math.Float64bits); fensterio setzt damit die Rasterung auf dpi/96, internal/edge ruft es weiter nicht auf.
//
// Prüfpunkt Upstream-Fixes, ausgeführt am 2026-11-05 für v1.0.19 bis v1.0.23 (diff -ru der Module): übernommen sind
// die beiden Korrekturen oben; nicht übernommen, weil ungenutzt oder nicht gebaut: GetSource-Methoden, Signatur von
// MessageCallback, CoInitializeEx statt OleInitialize im Paket-Init, PutBounds für 386. webviewloader ist nicht
// kopiert (Abhängigkeit v1.0.19, unverändert bis v1.0.23); er liegt außerhalb der Wächter und hat drei panic bei
// fehlgeschlagener Speicherzuteilung, das ist tragbar. Die Wächter
// stehen in internal/fensterio/wait_test.go und edge_test.go. Bei jedem Läufer-Release wird geprüft, ob
// upstream Sicherheitsfixes veröffentlicht hat (Prüfpunkt in desktop-runner/CLAUDE.md).
package edge
