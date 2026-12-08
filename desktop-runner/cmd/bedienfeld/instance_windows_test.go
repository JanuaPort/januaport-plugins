//go:build windows

package main

import (
	"strings"
	"testing"
)

// Echtes CreateMutexW mit eigenem Namen (nicht dem des laufenden Bedienfelds). Nativ, nur Windows-CI.
func TestWindowsEinzelinstanzZweiteBeendet(t *testing.T) {
	name := `Local\JanuaPort-Bedienfeld-Test-` + strings.ReplaceAll(t.Name(), "/", "_")
	first, h1 := acquireInstance(name)
	if first || h1 == 0 {
		t.Fatalf("erste Instanz: duplicate=%v handle=%#x", first, h1)
	}
	second, h2 := acquireInstance(name)
	if !second || h2 == 0 {
		t.Fatalf("zweite Instanz nicht erkannt: duplicate=%v handle=%#x", second, h2)
	}
	other, h3 := acquireInstance(name + "-anderer-Benutzer")
	if other || h3 == 0 {
		t.Fatal("anderer Name darf nicht kollidieren")
	}
}

func TestWindowsAktuelleSIDLesbar(t *testing.T) {
	if sid := currentSID(); !strings.HasPrefix(sid, "S-1-") {
		t.Fatalf("SID %q", sid)
	}
}
