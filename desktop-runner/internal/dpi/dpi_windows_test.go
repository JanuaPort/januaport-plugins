//go:build windows

package dpi

import "testing"

// Echte Windows-API ohne Fenster. Der Test erklärt die DPI-Awareness des Testprozesses; das schadet nur diesem Paket.
func TestWindowsDeclareAwareness(t *testing.T) {
	if m := DeclareAwareness(); m == NotSet {
		t.Skip("keine DPI-API erreichbar oder Awareness schon gesetzt")
	}
	if d := ForSystem(); d < Base {
		t.Fatalf("ForSystem = %d, mindestens %d erwartet", d, Base)
	}
	if d := ForWindow(0); d < Base {
		t.Fatalf("ForWindow(0) fällt auf das System zurück, nicht auf %d", d)
	}
}

func TestWindowsFontSkaliertUndGecacht(t *testing.T) {
	f96, f144 := Font(96), Font(144)
	if f96 == 0 || f144 == 0 {
		t.Fatal("Font liefert nie 0 (Rückfall: Standardschrift)")
	}
	if Font(96) != f96 || Font(144) != f144 {
		t.Fatal("je DPI nur eine Schrift, kein Handle-Verlust")
	}
	if Font(0) != f96 {
		t.Fatal("DPI 0 gilt als 96")
	}
	if f96 == f144 {
		t.Fatal("bei 150 % eine andere, größere Schrift als bei 100 %")
	}
}
