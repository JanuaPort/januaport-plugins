package main

import "testing"

// Ein Tippfehler im dritten Argument darf die Kopplung nicht entfernen.
func TestAufrufFalschesDrittesArgument(t *testing.T) {
	if m, ok := aufruf([]string{"entfernen", "still", "koplung"}); ok {
		t.Error("angenommen", m)
	}
}
