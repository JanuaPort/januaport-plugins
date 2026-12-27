package hauptfenster

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/fenster"
)

// Die Rückfrage zusätzlich im Hauptfenster (#2136 A2, Ilka T1 bis T4, Nele): derselbe Text, eine Antwort, eine
// Nummer, und die Klick-Sperre zählt hier im Go-Teil ab dem, was die Seite wirklich bekommen hat.

// zeige holt ab, was an die Seite geht: Erst damit steht die Ansicht im Fenster.
func (w *welt) zeige() { w.c.Ausgang() }

// entsperrt wartet die Klick-Sperre ab.
func entsperrt() { time.Sleep(fenster.OeffnenWartezeit + 20*time.Millisecond) }

func (w *welt) kasten(id string) FensterFrage {
	w.t.Helper()
	w.frageAn(id)
	w.warte("Kasten "+id, func() bool { a := w.c.Ansicht(); return a.Rueckfrage != nil && a.Rueckfrage.Nummer == id })
	return *w.c.Ansicht().Rueckfrage
}

func (w *welt) antworteImFenster(befehl, id string) {
	w.befehl(map[string]any{"befehl": befehl, "name": id})
}

// T4: Der Kasten trägt die Worte der nativen Rückfrage; in Einwilligung und Fernstart steht er nicht.
func TestKastenTraegtDieselbeFrage(t *testing.T) {
	w := bereit(t, mitPlan(plan()))
	w.setzeAngebot(kiAngebot("A1"))
	f := w.frageAn("A1")
	k := w.kasten("A1")
	if k.Titel != f.Titel || k.Titel+"\n\n"+k.Text != f.Text || k.Skript != "abgleich" {
		t.Fatalf("%+v\n%q", k, f.Text)
	}
	if k.Ja != (Knopf{Befehl: "angebot_starten", Name: "A1", Text: "Starten", Haupt: true}) ||
		k.Nein != (Knopf{Befehl: "angebot_ablehnen", Name: "A1", Text: "Ablehnen"}) {
		t.Fatalf("%+v", k)
	}
	for _, blick := range [][2]string{{"fern_auf", "fern_zu"}, {"automatik", "nein"}} {
		m := map[string]any{"befehl": blick[0]}
		if blick[0] == "automatik" {
			w.warte("Schalter", func() bool { p := w.zeile().Plaene; return len(p) == 1 && p[0].Schalter != nil && !p[0].Schalter.Aus })
			m["name"] = "abgleich/morgens"
		}
		w.befehl(m)
		a := w.c.Ansicht()
		if a.Stand == "angemeldet" || a.Rueckfrage != nil {
			t.Fatalf("%s: %+v", blick[0], a)
		}
		// Was dort nicht steht, lässt sich dort auch nicht beantworten.
		w.zeige()
		entsperrt()
		w.antworteImFenster("angebot_starten", "A1")
		w.befehl(map[string]any{"befehl": blick[1]})
		if w.kasten("A1") != k {
			t.Fatal("Kasten nach der Rückkehr")
		}
	}
	w.runden()
	if len(w.annahmen()) != 0 {
		t.Fatal(w.annahmen())
	}
}

// T2: Die Sperre zählt ab dem Erscheinen im Fenster und beginnt neu, wenn es geöffnet wird oder nach vorn kommt.
func TestKastenKlickSperre(t *testing.T) {
	w := bereit(t, mitPlan())
	w.setzeAngebot(kiAngebot("A1"))
	w.kasten("A1")
	entsperrt()
	w.antworteImFenster("angebot_starten", "A1") // Fenster zu: Die Seite hat die Frage nie bekommen.
	w.zeige()
	w.antworteImFenster("angebot_starten", "A1")
	w.antworteImFenster("angebot_ablehnen", "A1")
	entsperrt()
	w.c.Vorn()
	w.zeige()
	w.antworteImFenster("angebot_starten", "A1")
	entsperrt()
	w.befehl(map[string]any{"befehl": "bereit"}) // die Seite wurde neu geöffnet
	w.zeige()
	w.antworteImFenster("angebot_starten", "A1")
	w.runden()
	if len(w.annahmen()) != 0 || len(w.abgelehnt) != 0 {
		t.Fatal("in der Sperre angenommen", w.annahmen(), w.abgelehnt)
	}
	entsperrt()
	w.antworteImFenster("angebot_starten", "A1")
	w.warte("angenommen", func() bool { return len(w.annahmen()) == 1 })
}

// T1: Falsche, alte und fehlende Nummer bleiben ohne Wirkung; die erste Antwort schließt beide Anzeigen.
func TestKastenEineAntwortEineNummer(t *testing.T) {
	w := bereit(t, mitPlan())
	w.setzeAngebot(kiAngebot("A1"))
	w.kasten("A1")
	w.zeige()
	entsperrt()
	w.c.Antwort("A1", false) // zuerst das native Fenster
	w.antworteImFenster("angebot_starten", "A1")
	w.warte("Kasten zu", func() bool { return w.c.Ansicht().Rueckfrage == nil })
	w.zeige()
	w.setzeAngebot(kiAngebot("A2"))
	w.kasten("A2")
	w.zeige()
	entsperrt()
	w.antworteImFenster("angebot_starten", "A1") // alt
	w.antworteImFenster("angebot_starten", "ZZ") // falsch
	w.befehl(map[string]any{"befehl": "angebot_starten"})
	w.befehl(map[string]any{"befehl": "ja"})
	w.runden()
	if len(w.annahmen()) != 0 || w.c.Ansicht().Rueckfrage == nil {
		t.Fatal("ohne passende Nummer", w.annahmen())
	}
	w.antworteImFenster("angebot_starten", "A2") // zuerst das Hauptfenster
	w.c.Antwort("A2", true)
	w.warte("Lauf", func() bool { return strings.Contains(w.zeile().Info, "gestartet von Ihrer KI") })
	w.runden()
	if got := w.annahmen(); !slices.Equal(got, []annahme{{"A2", false}}) {
		t.Fatal(got)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if !slices.Equal(w.abgelehnt, []string{"A1"}) || w.rueckfragen[len(w.rueckfragen)-1] != nil {
		t.Fatal("native Frage steht noch", w.abgelehnt, w.rueckfragen)
	}
}

// Nele: Erscheint oder verschwindet der Kasten, verschieben sich die Listen; dieselbe Sperre gilt darunter.
func TestKastenSperrtDieKnoepfeDarunter(t *testing.T) {
	w := bereit(t, mitPlan(plan()))
	w.warte("Schalter", func() bool { p := w.zeile().Plaene; return len(p) == 1 && p[0].Schalter != nil && !p[0].Schalter.Aus })
	w.zeige()
	darunter := func() {
		w.befehl(map[string]any{"befehl": "starten", "name": "abgleich"})
		w.befehl(map[string]any{"befehl": "automatik", "name": "abgleich/morgens"})
	}
	unberuehrt := func(wann string) {
		t.Helper()
		if a := w.c.Ansicht(); a.Stand != "angemeldet" || a.Skripte[0].Knopf.Befehl != "starten" || strings.Contains(a.Skripte[0].Info, "Läuft") {
			t.Fatalf("%s: %+v", wann, a)
		}
	}
	w.setzeAngebot(kiAngebot("A1"))
	w.kasten("A1")
	w.zeige()
	darunter()
	unberuehrt("beim Erscheinen")
	entsperrt()
	w.c.Antwort("A1", false)
	w.warte("Kasten zu", func() bool { return w.c.Ansicht().Rueckfrage == nil })
	w.zeige()
	darunter()
	unberuehrt("beim Verschwinden")
	entsperrt()
	w.befehl(map[string]any{"befehl": "starten", "name": "abgleich"})
	w.warte("Lauf", func() bool { return strings.Contains(w.zeile().Info, "Läuft seit") })
}
