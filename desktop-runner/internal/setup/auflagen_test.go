package setup

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// W1: Ein Fehler von „beenden“ heißt nicht „alter Läufer“. Hart beendet wird nur ohne Ereignis, bei gleichem Konto,
// gleicher Sitzung und dem Pfad aus dem Autostart.
func TestW1NichtsWirdBeendet(t *testing.T) {
	for _, f := range []struct {
		name  string
		vor   func(*welt)
		fehl  Fehler
		alsIT bool
	}{
		{"neuer Läufer endet nicht", func(w *welt) { w.prozesse[0].haengt = true }, FehlerBeenden, false},
		{"Läufer nicht mehr prüfbar", func(w *welt) {
			// Wer sich nicht prüfen lässt, gilt nicht als beendet.
			w.prozesse[0].haengt, w.prozesse[0].dateisperre, w.prozesse[0].blindAb = true, false, 3
		}, FehlerBeenden, false},
		{"andere Sitzung", func(w *welt) { w.prozesse[0].fremdeSitzung = true }, FehlerFremd, false},
		{"anderes Konto", func(w *welt) { w.prozesse[0].fremdesKonto = true }, FehlerFremd, false},
		{"eine von zwei in anderer Sitzung", func(w *welt) {
			w.altlaeufer()
			p := w.laeufer(w.autostart.Laeufer)
			p.ereignis, p.fremdeSitzung, p.dateisperre = false, true, false
		}, FehlerFremd, false},
		{"fremder Pfad", func(w *welt) {
			w.prozesse[0].tot = true
			p := w.laeufer(filepath.Join(w.root, "woanders", LaeuferExe))
			p.ereignis = false
		}, FehlerSperre, false},
	} {
		t.Run(f.name, func(t *testing.T) {
			w := installierteWelt(t)
			f.vor(w)
			vorher := w.stand()
			e := w.lauf(Still)
			code := CodeZurueck
			if f.name == "Läufer nicht mehr prüfbar" {
				code = CodeSteht // dass der alte Stand läuft, ist nicht belegbar
			}
			soll(t, e, code, f.fehl)
			if len(w.toeten) != 0 {
				t.Error("hart beendet", w.schritte)
			}
			// Bedienfeld und Läufer laufen weiter; der Neustart eines gestoppten Bedienfelds ist kein Unterschied.
			w.unveraendert(vorher)
		})
	}
}

// W2: Läufer bis 0.5.6 halten nicht die Sperrdatei; „beenden“ meldet 0, obwohl sie laufen.
func TestW2RueckgabeNullWirdGeprueft(t *testing.T) {
	w := installierteWelt(t)
	p := w.altlaeufer()
	p.dateisperre = false
	soll(t, w.lauf(Still), CodeFertig, "")
	if !p.tot || len(w.toeten) != 1 || w.toeten[0] < 10*time.Second {
		t.Error("alter Läufer nicht über den Altweg beendet", w.toeten)
	}
	w.installiert()
}

// W3: Zehn Sekunden am Stück kein Kind, jede Sichtung setzt die Frist zurück.
func TestW3KindSetztDieFristZurueck(t *testing.T) {
	w := installierteWelt(t)
	p := w.altlaeufer()
	p.kinder = func() bool { return w.jetzt >= 9*time.Second && w.jetzt < 12*time.Second }
	soll(t, w.lauf(Still), CodeFertig, "")
	if len(w.toeten) != 1 || w.toeten[0] < 21500*time.Millisecond {
		t.Error("zu früh beendet", w.toeten)
	}
	w.installiert()
}

// W3: Die letzte Prüfung liegt direkt vor dem Beenden.
func TestW3LetztePruefungVorDemBeenden(t *testing.T) {
	w := installierteWelt(t)
	p := w.altlaeufer()
	nach := 0
	p.kinder = func() bool {
		if w.jetzt < 10*time.Second {
			return false
		}
		nach++
		return nach == 2
	}
	soll(t, w.lauf(Still), CodeFertig, "")
	if len(w.toeten) != 1 || w.toeten[0] < 20*time.Second {
		t.Error("Kind bei der letzten Prüfung übersehen", w.toeten)
	}
}

// W4: Die Instanzsperre liegt beim Setup, bis der neue Stand da ist. Auch auf dem Rückweg.
func TestW4SperreUeberDenTausch(t *testing.T) {
	for name, fehl := range map[string]string{"Erfolg": "", "Rückweg": "eintrag"} {
		t.Run(name, func(t *testing.T) {
			w := installierteWelt(t)
			if fehl != "" {
				w.scheitern[fehl] = 1
			}
			geprueft := 0
			for _, s := range []string{"anlegen:Laeufer.neu", "umbenennen:Laeufer>Laeufer.alt", "umbenennen:Laeufer.neu>Laeufer",
				"autostart", "zurueck-autostart", "umbenennen:Laeufer>Laeufer.neu", "umbenennen:Laeufer.alt>Laeufer"} {
				w.nachSchritt[s] = func() {
					geprueft++
					if !w.sperreBelegt() || !w.gesperrt {
						t.Error("Start während des Tauschs möglich nach", s)
					}
				}
			}
			w.lauf(Still)
			if geprueft < 4 {
				t.Error("Probe ohne Wirkung", geprueft)
			}
			if w.gesperrt {
				t.Error("Sperre nicht frei")
			}
		})
	}
}

// W5: offene Ergebnisse und eine Zugangsdatei, die liegen bleibt.
func TestW5ZugangBleibtLiegen(t *testing.T) {
	for _, m := range []Modus{Entfernen, EntfernenStillKopplung} {
		for name, f := range map[string]struct {
			fehl   bool
			zugang bool
			code   Fehler
		}{
			"Löschfehler":            {true, true, FehlerZugang},
			"ohne Fehler, noch da":   {false, true, FehlerZugang},
			"Fehler, Zugang ist weg": {true, false, FehlerLoeschen},
		} {
			w := installierteWelt(t)
			w.rechner, w.widerrufFehl, w.zugang = Roboter, f.fehl, f.zugang
			if !f.fehl {
				w.nachSchritt["widerrufen"] = func() { w.zugang = true }
			}
			soll(t, w.lauf(m, 0), CodeSteht, f.code)
			for _, d := range w.dialoge {
				if d.Kopf == "JanuaPort ist entfernt." {
					t.Error(name, "Erfolg gemeldet")
				}
			}
			if m == Entfernen {
				want := dialogEntfernenFehler(string(f.code))
				if f.code == FehlerZugang {
					want = dialogZugang(string(f.code))
				}
				if d := w.letzter(); d.Text != want.Text || d.Kopf != want.Kopf {
					t.Error(name, d.Kopf, d.Text)
				}
			}
			if w.eintrag == nil || !gibtEs(w.ziel) || w.gesperrt {
				t.Error(name, "Eintrag und Programm bleiben für einen neuen Versuch")
			}
		}
	}
}

func TestW5OffeneErgebnisseWerdenGenannt(t *testing.T) {
	for _, f := range []struct {
		rechner Rechner
		offen   Offen
		want    Dialog
	}{
		{Roboter, OffenJa, dialogEntfernenRoboter(OffenJa)},
		{Roboter, OffenUnbekannt, dialogEntfernenRoboter(OffenUnbekannt)},
		{Persoenlich, OffenJa, dialogEntfernenPC(OffenJa)},
		{Persoenlich, OffenUnbekannt, dialogEntfernenPC(OffenUnbekannt)},
	} {
		w := installierteWelt(t)
		w.rechner, w.offen = f.rechner, f.offen
		soll(t, w.lauf(Entfernen, 0, 0), CodeFertig, "")
		w.sollKoepfe(f.want.Kopf, "JanuaPort ist entfernt.")
		if d := w.dialoge[0]; d.Text != f.want.Text || d.Vorbelegt != 1 || (f.want.Haekchen != nil && *d.Haekchen != *f.want.Haekchen) {
			t.Error(d.Text, d.Haekchen)
		}
	}
}

// Ergebnisse, die erst nach der Zustimmung dazukamen: Das Setup fragt, „Abbrechen“ startet JanuaPort wieder.
func TestW5SpaeteErgebnisse(t *testing.T) {
	for _, spaet := range []Offen{OffenJa, OffenUnbekannt} {
		for _, knopf := range []int{1, -1} {
			w := installierteWelt(t)
			w.rechner, w.offenSpaeter = Roboter, &spaet
			vorher := w.stand()
			soll(t, w.lauf(Entfernen, 0, knopf), CodeFertig, "")
			w.sollKoepfe("JanuaPort von diesem Roboter-Rechner entfernen?", dialogSpaet(spaet).Kopf)
			w.unveraendert(vorher)
			if w.widerrufen != 0 || w.lebend(w.autostart.Laeufer) != 1 {
				t.Error("JanuaPort startet wieder", w.schritte)
			}
		}
		w := installierteWelt(t)
		w.rechner, w.offenSpaeter = Roboter, &spaet
		soll(t, w.lauf(Entfernen, 0, 0, 0), CodeFertig, "")
		w.entfernt()
		if w.widerrufen != 1 {
			t.Error("nicht widerrufen")
		}
	}
	// Bleibt die Kopplung, geht nichts verloren: keine Frage.
	spaet := OffenJa
	w := installierteWelt(t)
	w.rechner, w.offenSpaeter = Roboter, &spaet
	w.antworten = []Antwort{{Knopf: 0, Haekchen: false}}
	soll(t, w.lauf(Entfernen), CodeFertig, "")
	w.sollKoepfe("JanuaPort von diesem Roboter-Rechner entfernen?", "JanuaPort ist entfernt.")
}

// W6: Verweise in allem, was gelöscht wird, bleiben Verweise; ihr Ziel bleibt unberührt.
func TestW6VerweiseBeimUpdateUndEntfernen(t *testing.T) {
	aussen := func(w *welt) string {
		d := filepath.Join(w.root, "aussen")
		w.schreibe(filepath.Join(d, "wichtig"), "bleibt")
		return d
	}
	heil := func(t *testing.T, d string) {
		t.Helper()
		if inhalt(t, d)["wichtig"] != "bleibt" {
			t.Error("Ziel eines Verweises gelöscht")
		}
	}
	t.Run("Update", func(t *testing.T) {
		w := installierteWelt(t)
		d := aussen(w)
		for _, o := range []string{w.ziel, w.ziel + ".neu", w.ziel + ".alt"} {
			w.schreibe(filepath.Join(o, "x", "y"), "y")
			verweis(t, d, filepath.Join(o, "x", "verweis"))
		}
		soll(t, w.lauf(Still), CodeFertig, "")
		w.installiert()
		heil(t, d)
	})
	t.Run("Entfernen", func(t *testing.T) {
		w := installierteWelt(t)
		d := aussen(w)
		for _, o := range []string{w.ziel, w.ziel + ".neu", w.ziel + ".alt", w.fenster, w.zustandsOrdner} {
			w.schreibe(filepath.Join(o, "x", "y"), "y")
			verweis(t, d, filepath.Join(o, "x", "verweis"))
		}
		soll(t, w.lauf(EntfernenStillKopplung), CodeFertig, "")
		w.entfernt()
		if gibtEs(w.zustandsOrdner) {
			t.Error("Zustand bleibt")
		}
		heil(t, d)
	})
}

// Ein Ziel-, Neu-, Alt- oder Profilordner, der selbst ein Verweis ist, führt zum Abbruch ohne Löschen.
func TestW6VerweisStattOrdnerBrichtAb(t *testing.T) {
	for _, m := range []Modus{Still, EntfernenStillKopplung} {
		for _, welcher := range []string{"ziel", "neu", "alt", "fenster"} {
			if m == Still && welcher == "fenster" {
				continue
			}
			t.Run(welcher, func(t *testing.T) {
				w := installierteWelt(t)
				d := filepath.Join(w.root, "aussen")
				w.altOrdner(d)
				pfad := map[string]string{"ziel": w.ziel, "neu": w.ziel + ".neu", "alt": w.ziel + ".alt", "fenster": w.fenster}[welcher]
				if welcher == "ziel" {
					w.prozesse = nil
					if err := os.Rename(w.ziel, w.ziel+".weg"); err != nil {
						t.Fatal(err)
					}
				}
				if err := os.MkdirAll(filepath.Dir(pfad), 0o700); err != nil {
					t.Fatal(err)
				}
				verweis(t, d, pfad)
				autostart, eintrag := w.autostart, w.eintrag
				soll(t, w.lauf(m), CodeZurueck, FehlerOrdner)
				if len(w.schritte) != 0 || w.autostart != autostart || w.eintrag != eintrag {
					t.Error("etwas verändert", w.schritte)
				}
				if !gibtEs(pfad) || len(inhalt(t, d)) != 2 {
					t.Error("gelöscht")
				}
			})
		}
	}
}

// W7: Im eigenen Ordner von früher fallen nur die zwei EXE, nur mit unserer Signatur und nur auf lokalem Laufwerk.
func TestW7AlteProgramme(t *testing.T) {
	for _, f := range []struct {
		name  string
		vor   func(*welt)
		bleib []string
	}{
		{"signiert, lokal", func(*welt) {}, []string{"notiz.txt"}},
		{"fremd signiert", func(w *welt) { w.signiert = map[string]bool{} }, []string{"notiz.txt", LaeuferExe, BedienfeldExe}},
		{"eine fremd", func(w *welt) { delete(w.signiert, filepath.Join(w.fremd, BedienfeldExe)) }, []string{"notiz.txt", BedienfeldExe}},
		{"Netzpfad", func(w *welt) { w.netz = true }, []string{"notiz.txt", LaeuferExe, BedienfeldExe}},
		{"Löschen scheitert", func(w *welt) { w.scheitern["loeschen:"+LaeuferExe] = 1 }, []string{"notiz.txt", LaeuferExe}},
	} {
		t.Run(f.name, func(t *testing.T) {
			w := vonHandWelt(t)
			f.vor(w)
			soll(t, w.lauf(Still), CodeFertig, "")
			w.installiert()
			ist := inhalt(t, w.fremd)
			if len(ist) != len(f.bleib) {
				t.Error(ist)
			}
			for _, n := range f.bleib {
				if _, ok := ist[n]; !ok {
					t.Error("gelöscht:", n)
				}
			}
		})
	}
}

// W8: Jeder Start hat den Systemordner als Arbeitsverzeichnis, nie den Programmordner. Ein Arbeitsverzeichnis sperrt
// seinen Ordner gegen Umbenennen und Löschen.
func TestW8Arbeitsverzeichnis(t *testing.T) {
	neu := leereWelt(t)
	neu.lauf(Sichtbar, 0, 0)
	rueck := vonHandWelt(t)
	rueck.scheitern["start:jnpt-bedienfeld.exe"] = 1
	rueck.lauf(Still)
	for _, w := range []*welt{neu, rueck} {
		if len(w.starts) < 3 {
			t.Error("Probe ohne Wirkung", w.starts)
		}
		for _, s := range w.starts {
			if s.Ordner != w.system() {
				t.Errorf("Start %s in %q", s.Exe, s.Ordner)
			}
		}
	}
}

// Ohne absoluten Arbeitsordner ändert das Setup nichts.
func TestArbeitsordnerFehltOderIstRelativ(t *testing.T) {
	for _, ordner := range []string{"", "System32"} {
		w := leereWelt(t)
		s := w.setup()
		s.Arbeitsordner = ordner
		e := s.Run(Eingabe{Modus: Still, Version: w.version, Nutzlast: w.nutzlast, WebView2: true})
		if e != (Ergebnis{CodeZurueck, FehlerEingabe}) || len(w.starts) != 0 || len(w.schritte) != 0 {
			t.Error(ordner, e, w.starts, w.schritte)
		}
	}
}
