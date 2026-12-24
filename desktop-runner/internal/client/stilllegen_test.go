package client

import "testing"

// Paket B (#2136): „beenden“ greift nur, wenn kein Skript läuft, und danach beginnt keines mehr.
func TestStilllegenNurOhneLaufendesSkript(t *testing.T) {
	e := &Engine{}
	for name, sperre := range map[string]struct{ an, aus func() }{
		"Zulassung": {func() { e.admission.Lock() }, func() { e.admission.Unlock() }},
		"Lauf":      {func() { e.runMu.Lock() }, func() { e.runMu.Unlock() }},
	} {
		sperre.an()
		if e.Stilllegen() {
			t.Fatalf("%s belegt, trotzdem stillgelegt", name)
		}
		sperre.aus()
		if e.busy() {
			t.Fatalf("%s: die Ablehnung hat einen Platz behalten", name)
		}
	}
	if !e.Stilllegen() {
		t.Fatal("frei, aber nicht stillgelegt")
	}
	if !e.busy() {
		t.Fatal("nach dem Stilllegen kann noch ein Lauf beginnen")
	}
	if !(&Persoenlich{}).Stilllegen() {
		t.Fatal("ohne Anmeldung läuft nichts")
	}
	s := &Persoenlich{sitzung: &sitzung{engine: &Engine{}}}
	s.sitzung.engine.runMu.Lock()
	if s.Stilllegen() {
		t.Fatal("Skript der Sitzung läuft")
	}
}
