package setup

import (
	"path/filepath"
	"testing"
)

// Auch der eigene Programmordner kann über einen Verweis genannt sein (umgeleitetes Benutzerprofil). Windows meldet am
// Prozess den aufgelösten Namen; ohne Auflösen gälte der neue Läufer als nicht gestartet.
func TestZielUeberVerweisOberhalb(t *testing.T) {
	for name, neu := range map[string]func(*testing.T) *welt{"neu": leereWelt, "Update": installierteWelt, "aus eigenem Ordner": vonHandWelt} {
		t.Run(name, func(t *testing.T) {
			w := neu(t)
			w.schreibe(filepath.Join(filepath.Dir(filepath.Dir(w.ziel)), "da"), "x")
			alias := filepath.Join(w.root, "umgeleitet")
			verweis(t, filepath.Dir(filepath.Dir(w.ziel)), alias)
			s := w.setup()
			s.Pfade.Ziel = filepath.Join(alias, filepath.Base(filepath.Dir(w.ziel)), filepath.Base(w.ziel))
			w.still = true
			soll(t, s.Run(Eingabe{Modus: Still, Version: w.version, Nutzlast: w.nutzlast, WebView2: true}), CodeFertig, "")
			w.installiert()
		})
	}
}

// Ist der Programmordner selbst ein Verweis, bleibt es beim Abbruch: Aufgelöst wird nur, was darüber liegt.
func TestZielSelbstVerweisBleibtAbbruch(t *testing.T) {
	w := leereWelt(t)
	echt := filepath.Join(w.root, "echt")
	w.schreibe(filepath.Join(echt, "eigene"), "x")
	w.schreibe(filepath.Join(filepath.Dir(w.ziel), "da"), "x")
	verweis(t, echt, w.ziel)
	soll(t, w.lauf(Still), CodeZurueck, FehlerOrdner)
	if inhalt(t, echt)["eigene"] != "x" {
		t.Error("Ziel des Verweises angefasst")
	}
}

// Netzpfade werden nicht aufgelöst, damit das Setup dort nichts liest.
func TestNetzpfadWirdNichtAufgeloest(t *testing.T) {
	w := vonHandWelt(t)
	w.netz = true
	s := w.setup()
	s.Dateien = ohneAufloesen{fDateien{w: w}, t}
	w.still = true
	soll(t, s.Run(Eingabe{Modus: Still, Version: w.version, Nutzlast: w.nutzlast, WebView2: true}), CodeFertig, "")
}

type ohneAufloesen struct {
	fDateien
	t *testing.T
}

func (o ohneAufloesen) Aufloesen(p string) (string, error) {
	o.t.Error("Netzpfad aufgelöst", p)
	return p, nil
}
