//go:build !nutzlast

package main

import "testing"

// Ohne den Build-Tag „nutzlast“ baut das Programm ohne die beiden EXE; das Setup endet dann mit S-16.
func TestNutzlastOhneTagIstUnvollstaendig(t *testing.T) {
	n := nutzlast([]byte("kopie"))
	if len(n.Laeufer.Inhalt) != 0 || len(n.Bedienfeld.Inhalt) != 0 || string(n.Setup) != "kopie" {
		t.Fatal("unerwartete Nutzlast", len(n.Laeufer.Inhalt), len(n.Bedienfeld.Inhalt), len(n.Setup))
	}
}

// Prüfsummen und Version stehen fest im Programm: B-3 setzt sie beim Binden mit -X.
func TestNutzlastTraegtDieGebundenenPruefsummen(t *testing.T) {
	alt, altL, altB := version, pruefsummeLaeufer, pruefsummeBedienfeld
	t.Cleanup(func() { version, pruefsummeLaeufer, pruefsummeBedienfeld = alt, altL, altB })
	pruefsummeLaeufer, pruefsummeBedienfeld = "aa", "bb"
	n := nutzlast(nil)
	if n.Laeufer.SHA256 != "aa" || n.Bedienfeld.SHA256 != "bb" {
		t.Fatal(n.Laeufer.SHA256, n.Bedienfeld.SHA256)
	}
}
