package main

import (
	"testing"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/setup"
)

// Die Aufrufe sind fest (JanuaPort/januaport#2136). Alles andere ist ein Fehler ohne Änderung.
func TestAufruf(t *testing.T) {
	for _, f := range []struct {
		args []string
		want setup.Modus
	}{
		{nil, setup.Sichtbar},
		{[]string{}, setup.Sichtbar},
		{[]string{"still"}, setup.Still},
		{[]string{"entfernen"}, setup.Entfernen},
		{[]string{"entfernen", "still"}, setup.EntfernenStill},
		{[]string{"entfernen", "still", "kopplung"}, setup.EntfernenStillKopplung},
		{[]string{""}, 0},
		{[]string{"Still"}, 0},
		{[]string{"/still"}, 0},
		{[]string{"--still"}, 0},
		{[]string{"still", "still"}, 0},
		{[]string{"still", "entfernen"}, 0},
		{[]string{"entfernen", "kopplung"}, 0},
		{[]string{"entfernen", "still", "kopplung", "x"}, 0},
		{[]string{"kopplung"}, 0},
		{[]string{"hilfe"}, 0},
	} {
		got, ok := aufruf(f.args)
		if ok != (f.want != 0) || ok && got != f.want {
			t.Errorf("%q: %v %v, erwartet %v", f.args, got, ok, f.want)
		}
	}
}
