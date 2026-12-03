//go:build !windows

package platform

import "testing"

// Fail-closed: Außerhalb von Windows gibt es keine Eingabezeit; die Geste ist dort nie scharf.
func TestInputAgeAusserhalbWindowsIstEinFehler(t *testing.T) {
	if _, err := InputAge(); err == nil {
		t.Fatal("InputAge ohne Windows lieferte kein Fehler")
	}
}
