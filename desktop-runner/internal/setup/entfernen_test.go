package setup

import (
	"path/filepath"
	"testing"
	"time"
)

// entfernt belegt, dass nichts von der Installation zurückbleibt.
func (w *welt) entfernt() {
	w.t.Helper()
	for _, p := range []string{w.ziel, w.ziel + ".neu", w.ziel + ".alt", w.fenster} {
		if gibtEs(p) {
			w.t.Error("bleibt liegen", p)
		}
	}
	if w.autostart != (AutostartStand{}) || w.linkNeu != "" || w.linkAlt != "" || w.eintrag != nil {
		w.t.Error("Autostart, Startmenü oder Eintrag bleiben", w.autostart, w.linkNeu, w.linkAlt, w.eintrag)
	}
	for _, p := range w.prozesse {
		if !p.tot {
			w.t.Error("läuft noch", p.exe)
		}
	}
	if w.gesperrt {
		w.t.Error("Sperre nicht frei")
	}
}

func zuEntfernen(t *testing.T) *welt {
	w := installierteWelt(t)
	w.schreibe(filepath.Join(w.fenster, "profil"), "x")
	w.schreibe(filepath.Join(w.zustandsOrdner, "credential"), "x")
	w.zugang = true
	return w
}

func TestEntfernen(t *testing.T) {
	for _, f := range []struct {
		name       string
		rechner    Rechner
		modus      Modus
		haken      bool
		widerrufen int
		ende       Dialog
	}{
		{"PC", Persoenlich, Entfernen, false, 1, dialogEntfernt(false)},
		{"Roboter mit Kopplung", Roboter, Entfernen, true, 1, dialogEntfernt(false)},
		{"Roboter, Kopplung bleibt", Roboter, Entfernen, false, 0, dialogEntfernt(true)},
		{"still, Roboter", Roboter, EntfernenStill, false, 0, Dialog{}},
		{"still, PC", Persoenlich, EntfernenStill, false, 1, Dialog{}},
		{"still mit Kopplung", Roboter, EntfernenStillKopplung, false, 1, Dialog{}},
	} {
		t.Run(f.name, func(t *testing.T) {
			w := zuEntfernen(t)
			w.rechner = f.rechner
			w.antworten = []Antwort{{Knopf: 0, Haekchen: f.haken}}
			for _, s := range []string{"autostart-weg", "widerrufen", "baum:fenster", "baum:Laeufer", "eintrag-weg"} {
				w.nachSchritt[s] = func() {
					if !w.gesperrt {
						t.Error("ohne Sperre:", s)
					}
				}
			}
			soll(t, w.lauf(f.modus), CodeFertig, "")
			w.entfernt()
			if w.widerrufen != f.widerrufen || gibtEs(w.zustandsOrdner) != (f.widerrufen == 0) {
				t.Error("Kopplung", w.widerrufen)
			}
			if d := w.letzter(); d.Kopf != f.ende.Kopf || d.Text != f.ende.Text {
				t.Error(d.Kopf, d.Text)
			}
			// Der Eintrag fällt zuletzt.
			letzter := ""
			for _, s := range w.schritte {
				letzter = s
			}
			if letzter != "eintrag-weg" {
				t.Error("Reihenfolge", w.schritte)
			}
		})
	}
}

func TestEntfernenAbbrechenIstVorbelegtUndAendertNichts(t *testing.T) {
	for _, rechner := range []Rechner{Persoenlich, Roboter} {
		for _, knopf := range []int{1, -1} {
			w := zuEntfernen(t)
			w.rechner = rechner
			vorher := w.stand()
			soll(t, w.lauf(Entfernen, knopf), CodeFertig, "")
			w.unveraendert(vorher)
			if len(w.schritte) != 0 || w.dialoge[0].Vorbelegt != 1 || w.dialoge[0].Knoepfe[1] != "Abbrechen" {
				t.Error(w.schritte, w.dialoge[0])
			}
		}
	}
}

func TestEntfernenWartetAufDasSkript(t *testing.T) {
	for name, alt := range map[string]bool{"neuer Läufer": false, "alter Läufer": true} {
		t.Run(name, func(t *testing.T) {
			vorbereiten := func() *welt {
				w := zuEntfernen(t)
				w.rechner = Persoenlich
				p := w.prozesse[0]
				if alt {
					w.altlaeufer()
				}
				p.kinder = func() bool { return w.jetzt < 5*time.Minute }
				return w
			}
			w := vorbereiten()
			soll(t, w.lauf(Entfernen, 0), CodeFertig, "")
			w.entfernt()
			w.sollKoepfe(dialogEntfernenPC(OffenNein).Kopf, "Gerade läuft ein Skript.", "JanuaPort ist entfernt.")
			if w.dialoge[1].Knoepfe[0] != "Entfernen abbrechen" {
				t.Error(w.dialoge[1])
			}

			w = vorbereiten()
			w.warteAbbruch = 20 * time.Second
			vorher := w.stand()
			soll(t, w.lauf(Entfernen, 0), CodeSkriptLaeuft, "")
			w.unveraendert(vorher)

			w = vorbereiten()
			vorher = w.stand()
			soll(t, w.lauf(EntfernenStill), CodeSkriptLaeuft, "")
			w.unveraendert(vorher)
		})
	}
}

func TestEntfernenOhneErkennbarenRechnerAendertNichts(t *testing.T) {
	w := zuEntfernen(t)
	w.rechnerFehl = true
	vorher := w.stand()
	soll(t, w.lauf(Entfernen, 0), CodeZurueck, FehlerStand)
	w.unveraendert(vorher)
	w.sollKoepfe("JanuaPort ließ sich nicht vollständig entfernen.")
}

func TestEntfernenFehlerUndZweiterVersuch(t *testing.T) {
	for _, f := range []struct {
		schritt string
		code    int
		fehler  Fehler
	}{
		{"sperren", CodeZurueck, FehlerSperre},
		{"schnappschuss-autostart", CodeZurueck, FehlerAutostart},
		{"autostart-weg", CodeZurueck, FehlerAutostart},
		{"alte-verknuepfung", CodeZurueck, FehlerAutostart},
		{"baum:fenster", CodeSteht, FehlerLoeschen},
		{"baum:Laeufer", CodeSteht, FehlerLoeschen},
		{"eintrag-weg", CodeSteht, FehlerEintrag},
	} {
		t.Run(f.schritt, func(t *testing.T) {
			w := zuEntfernen(t)
			w.scheitern[f.schritt] = 1
			vorher := w.stand()
			soll(t, w.lauf(EntfernenStillKopplung), f.code, f.fehler)
			if w.gesperrt {
				t.Error("Sperre nicht frei")
			}
			if f.code == CodeZurueck {
				w.unveraendert(vorher)
			} else if w.eintrag == nil {
				t.Error("Eintrag fehlt für den zweiten Versuch")
			}
			soll(t, w.lauf(EntfernenStillKopplung), CodeFertig, "")
			w.entfernt()
		})
	}
}

func TestEntfernenAbbruchNachJedemSchritt(t *testing.T) {
	probe := zuEntfernen(t)
	probe.lauf(EntfernenStillKopplung)
	if probe.zaehler < 6 {
		t.Fatal(probe.schritte)
	}
	for n := 1; n <= probe.zaehler; n++ {
		w := zuEntfernen(t)
		w.abbruchAt = n
		func() {
			defer func() {
				if r := recover(); r != nil {
					if _, ok := r.(abbruch); !ok {
						panic(r)
					}
				}
			}()
			w.lauf(EntfernenStillKopplung)
		}()
		w.tot, w.abbruchAt, w.gesperrt = false, 0, false
		soll(t, w.lauf(EntfernenStillKopplung), CodeFertig, "")
		w.entfernt()
		if t.Failed() {
			t.Fatalf("nach Schritt %d: %v", n, w.schritte)
		}
	}
}
