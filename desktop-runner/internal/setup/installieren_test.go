package setup

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestNeuInstallation(t *testing.T) {
	w := leereWelt(t)
	soll(t, w.lauf(Sichtbar, 0, 0), CodeFertig, "")
	w.installiert()
	w.sollKoepfe("JanuaPort installieren?", "JanuaPort ist installiert.")
	if w.gezeigt != 1 {
		t.Error("„JanuaPort öffnen“ ruft zeigen genau einmal", w.gezeigt)
	}
	// Erst der Läufer über seine Aufgabe, dann das Bedienfeld.
	if len(w.starts) < 2 || !w.starts[0].UeberAufgabe || filepath.Base(w.starts[0].Exe) != LaeuferExe || filepath.Base(w.starts[1].Exe) != BedienfeldExe {
		t.Errorf("Startfolge %+v", w.starts)
	}
}

func TestRunRueckfallStartetDirekt(t *testing.T) {
	w := leereWelt(t)
	w.runRueckall = true
	soll(t, w.lauf(Still), CodeFertig, "")
	w.installiert()
	if w.starts[0].UeberAufgabe {
		t.Error("ohne Aufgabe wird direkt gestartet")
	}
}

func TestSchliessenUndEscZeigenNicht(t *testing.T) {
	for _, knopf := range []int{1, -1} {
		w := leereWelt(t)
		soll(t, w.lauf(Sichtbar, 0, knopf), CodeFertig, "")
		w.installiert()
		if w.gezeigt != 0 {
			t.Error("zeigen ohne „JanuaPort öffnen“", knopf)
		}
	}
}

func TestAbbrechenUndEscAendernNichts(t *testing.T) {
	for name, neu := range map[string]func(*testing.T) *welt{"neu": leereWelt, "update": installierteWelt} {
		for _, knopf := range []int{1, -1} {
			w := neu(t)
			vorher := w.stand()
			soll(t, w.lauf(Sichtbar, knopf), CodeFertig, "")
			w.unveraendert(vorher)
			if len(w.schritte) != 0 || len(w.dialoge) != 1 {
				t.Errorf("%s: Schritte %v, Dialoge %v", name, w.schritte, w.koepfe())
			}
		}
	}
}

func TestUpdate(t *testing.T) {
	for _, f := range []struct {
		rechner Rechner
		text    string
	}{
		{Roboter, "Installiert ist Version 1.1.0. JanuaPort wird dafür kurz beendet und startet danach wieder."},
		{Persoenlich, "Installiert ist Version 1.1.0. JanuaPort wird dafür kurz beendet und startet danach wieder. Danach melden Sie sich neu an."},
	} {
		w := installierteWelt(t)
		w.rechner = f.rechner
		soll(t, w.lauf(Sichtbar, 0, 0), CodeFertig, "")
		w.installiert()
		w.sollKoepfe("JanuaPort auf Version 1.2.0 aktualisieren?", "JanuaPort ist jetzt auf Version 1.2.0.")
		if w.dialoge[0].Text != f.text {
			t.Error(w.dialoge[0].Text)
		}
		if w.gezeigt != 0 {
			t.Error("nach einem Update nie zeigen")
		}
	}
}

func TestStandBestimmtDenDialog(t *testing.T) {
	for _, f := range []struct {
		name, installiert, kopf string
	}{
		{"älter", "1.1.0", "JanuaPort auf Version 1.2.0 aktualisieren?"},
		{"gleich", "1.2.0", "JanuaPort ist schon auf Version 1.2.0."},
		{"neuer", "1.3.0", "Auf diesem Rechner ist schon eine neuere Version."},
		{"unbekannt", "", "JanuaPort auf Version 1.2.0 aktualisieren?"},
	} {
		w := installierteWelt(t)
		if f.installiert == "" {
			w.eintrag = nil
		} else {
			w.eintrag.Version = f.installiert
		}
		vorher := w.stand()
		e := w.lauf(Sichtbar)
		if len(w.dialoge) != 1 || w.dialoge[0].Kopf != f.kopf {
			t.Errorf("%s: %q", f.name, w.koepfe())
		}
		if f.name == "neuer" {
			soll(t, e, CodeNeuereVersion, "")
		} else {
			soll(t, e, CodeFertig, "")
		}
		w.unveraendert(vorher)
	}
}

func TestGleicheVersionNeuInstallieren(t *testing.T) {
	w := installierteWelt(t)
	w.eintrag.Version = "1.2.0"
	soll(t, w.lauf(Sichtbar, 0, 0), CodeFertig, "")
	w.installiert()
	w.sollKoepfe("JanuaPort ist schon auf Version 1.2.0.", "JanuaPort ist jetzt auf Version 1.2.0.")
	if w.gezeigt != 0 {
		t.Error("zeigen nur nach der ersten Installation")
	}
}

func TestOhneWebView2WirdTrotzdemInstalliert(t *testing.T) {
	for _, f := range []struct {
		neu  func(*testing.T) *welt
		kopf string
	}{
		{leereWelt, "JanuaPort ist installiert, das Fenster fehlt noch."},
		{installierteWelt, "JanuaPort ist aktualisiert, das Fenster fehlt noch."},
	} {
		w := f.neu(t)
		w.keinWebView = true
		soll(t, w.lauf(Sichtbar, 0, 0), CodeFertig, "")
		w.installiert()
		if w.letzter().Kopf != f.kopf || w.gezeigt != 0 {
			t.Error(w.koepfe(), w.gezeigt)
		}
	}
}

// still: kein Dialog (die Attrappe meldet jeden), nie zeigen, feste Rückgabewerte.
func TestStill(t *testing.T) {
	for _, f := range []struct {
		name string
		neu  func(*testing.T) *welt
		vor  func(*welt)
		code int
		neue bool
	}{
		{"neu", leereWelt, func(*welt) {}, CodeFertig, true},
		{"update", installierteWelt, func(*welt) {}, CodeFertig, true},
		{"gleiche Version", installierteWelt, func(w *welt) { w.eintrag.Version = "1.2.0" }, CodeFertig, true},
		{"neuere Version", installierteWelt, func(w *welt) { w.eintrag.Version = "2.0.0" }, CodeNeuereVersion, false},
		{"erhöht", installierteWelt, func(w *welt) { w.erhoeht = true }, CodeErhoeht, false},
		{"ohne WebView2", leereWelt, func(w *welt) { w.keinWebView = true }, CodeFertig, true},
		{"Skript endet nicht", installierteWelt, func(w *welt) { w.prozesse[0].kinder = func() bool { return true } }, CodeSkriptLaeuft, false},
		{"Skript am alten Läufer", installierteWelt, func(w *welt) { w.altlaeufer().kinder = func() bool { return true } }, CodeSkriptLaeuft, false},
		{"Skript endet", installierteWelt, func(w *welt) { w.prozesse[0].kinder = func() bool { return w.jetzt < 30*time.Second } }, CodeFertig, true},
	} {
		t.Run(f.name, func(t *testing.T) {
			w := f.neu(t)
			f.vor(w)
			vorher := w.stand()
			soll(t, w.lauf(Still), f.code, "")
			if w.gezeigt != 0 {
				t.Error("still ruft zeigen")
			}
			if f.neue {
				w.installiert()
			} else {
				w.unveraendert(vorher)
				if w.jetzt > 2*time.Minute {
					t.Error("länger als die Frist gewartet", w.jetzt)
				}
			}
		})
	}
}

func TestStillMitFehlerHatFesteRueckgabewerte(t *testing.T) {
	w := installierteWelt(t)
	w.scheitern["autostart"] = 1
	soll(t, w.lauf(Still), CodeZurueck, FehlerAutostart)
	w = installierteWelt(t)
	w.scheitern["autostart"] = 1
	w.scheitern["start:desktop-runner.exe"] = 1
	soll(t, w.lauf(Still), CodeSteht, FehlerAutostart)
}

func TestErhoehtAendertNichts(t *testing.T) {
	for _, m := range []Modus{Sichtbar, Entfernen} {
		w := installierteWelt(t)
		w.erhoeht = true
		vorher := w.stand()
		soll(t, w.lauf(m), CodeErhoeht, "")
		w.sollKoepfe("Bitte ohne Adminrechte starten.")
		w.unveraendert(vorher)
		if len(w.schritte) != 0 {
			t.Error(w.schritte)
		}
	}
}

func TestUpdateWartetAufDasSkript(t *testing.T) {
	w := installierteWelt(t)
	w.prozesse[0].kinder = func() bool { return w.jetzt < 5*time.Minute }
	soll(t, w.lauf(Sichtbar, 0, 0), CodeFertig, "")
	w.installiert()
	w.sollKoepfe("JanuaPort auf Version 1.2.0 aktualisieren?", "Gerade läuft ein Skript.", "JanuaPort ist jetzt auf Version 1.2.0.")
	if w.jetzt < 5*time.Minute {
		t.Error("nicht gewartet", w.jetzt)
	}
}

func TestUpdateAbbrechenWaehrendDesWartens(t *testing.T) {
	for name, alt := range map[string]bool{"neuer Läufer": false, "alter Läufer": true} {
		t.Run(name, func(t *testing.T) {
			w := installierteWelt(t)
			p := w.prozesse[0]
			if alt {
				w.altlaeufer()
			}
			p.kinder = func() bool { return true }
			w.warteAbbruch = 20 * time.Second
			vorher := w.stand()
			soll(t, w.lauf(Sichtbar, 0), CodeSkriptLaeuft, "")
			w.unveraendert(vorher)
			w.sollKoepfe("JanuaPort auf Version 1.2.0 aktualisieren?", "Gerade läuft ein Skript.")
		})
	}
}

// Die Hashprüfung nach dem Schreiben: Eine abweichende Datei wird nie eingesetzt.
func TestPruefsummeNachDemSchreiben(t *testing.T) {
	for _, datei := range []string{LaeuferExe, BedienfeldExe, SetupExe} {
		w := installierteWelt(t)
		w.falscheSumme = datei
		vorher := w.stand()
		soll(t, w.lauf(Still), CodeZurueck, FehlerPruefsumme)
		w.unveraendert(vorher)
	}
}

func TestUnvollstaendigeNutzlastAendertNichts(t *testing.T) {
	for name, aendern := range map[string]func(*welt){
		"ohne Version":    func(w *welt) { w.version = "" },
		"ohne Summe":      func(w *welt) { w.nutzlast.Laeufer.SHA256 = "" },
		"ohne Programm":   func(w *welt) { w.nutzlast.Bedienfeld.Inhalt = nil },
		"ohne Setupkopie": func(w *welt) { w.nutzlast.Setup = nil },
	} {
		w := installierteWelt(t)
		aendern(w)
		vorher := w.stand()
		e := w.lauf(Still)
		if e.Fehler != FehlerEingabe || e.Code != CodeZurueck {
			t.Error(name, e)
		}
		w.unveraendert(vorher)
	}
}

// Aufsetzen nach einem Abbruch.
func TestAufsetzen(t *testing.T) {
	t.Run("neu liegen geblieben", func(t *testing.T) {
		w := installierteWelt(t)
		w.schreibe(filepath.Join(w.ziel+".neu", "halb"), "x")
		soll(t, w.lauf(Still), CodeFertig, "")
		w.installiert()
	})
	t.Run("Ziel fehlt, alt ist da", func(t *testing.T) {
		w := installierteWelt(t)
		w.prozesse = nil
		if err := os.Rename(w.ziel, w.ziel+".alt"); err != nil {
			t.Fatal(err)
		}
		soll(t, w.lauf(Sichtbar), CodeFertig, "")
		if gibtEs(w.ziel+".alt") || inhalt(t, w.ziel)[LaeuferExe] != "laeufer 1.1.0" {
			t.Error("alter Ordner nicht zurückbenannt")
		}
	})
	// Unterbrochenes Update: Ziel trägt genau die neue Nutzlast, .alt den alten Stand.
	unterbrochen := func(t *testing.T) *welt {
		w := installierteWelt(t)
		w.prozesse = nil
		if err := os.Rename(w.ziel, w.ziel+".alt"); err != nil {
			t.Fatal(err)
		}
		w.schreibe(filepath.Join(w.ziel, LaeuferExe), "laeufer 1.2.0")
		w.schreibe(filepath.Join(w.ziel, BedienfeldExe), "bedienfeld 1.2.0")
		w.schreibe(filepath.Join(w.ziel, SetupExe), "setup 1.2.0")
		return w
	}
	t.Run("unterbrochen, fortsetzen", func(t *testing.T) {
		w := unterbrochen(t)
		soll(t, w.lauf(Still), CodeFertig, "")
		w.installiert()
	})
	t.Run("unterbrochen, alt ist der Rückweg", func(t *testing.T) {
		w := unterbrochen(t)
		w.scheitern["autostart"] = 1
		soll(t, w.lauf(Still), CodeZurueck, FehlerAutostart)
		if inhalt(t, w.ziel)[LaeuferExe] != "laeufer 1.1.0" || gibtEs(w.ziel+".alt") || gibtEs(w.ziel+".neu") {
			t.Error("Rückweg fehlt", inhalt(t, w.ziel))
		}
	})
	// Trägt der Eintrag schon die neue Version, war der Tausch fertig: Dann ersetzt kein Rückweg die neuen Dateien
	// durch ältere.
	t.Run("Eintrag schon neu: kein Zurückstufen", func(t *testing.T) {
		w := unterbrochen(t)
		w.eintrag.Version = "1.2.0"
		w.scheitern["autostart"] = 1
		e := w.lauf(Still)
		if e.Fehler != FehlerAutostart {
			t.Error(e)
		}
		if inhalt(t, w.ziel)[LaeuferExe] != "laeufer 1.2.0" || inhalt(t, w.ziel+".alt")[LaeuferExe] != "laeufer 1.1.0" {
			t.Error("neue oder alte Dateien verloren")
		}
	})
	t.Run("halbes alt ist kein Rückweg", func(t *testing.T) {
		w := unterbrochen(t)
		if err := os.Remove(filepath.Join(w.ziel+".alt", BedienfeldExe)); err != nil {
			t.Fatal(err)
		}
		w.scheitern["autostart"] = 1
		w.lauf(Still)
		if inhalt(t, w.ziel)[LaeuferExe] != "laeufer 1.2.0" {
			t.Error("unvollständiger Ordner eingesetzt")
		}
	})
	// .alt ist ein Rest: Weggeräumt wird er erst, wenn wirklich getauscht wird.
	t.Run("Rest, Mensch bricht ab", func(t *testing.T) {
		w := installierteWelt(t)
		w.schreibe(filepath.Join(w.ziel+".alt", "rest"), "x")
		soll(t, w.lauf(Sichtbar, 1), CodeFertig, "")
		if !gibtEs(w.ziel + ".alt") {
			t.Error("vor der Zustimmung gelöscht")
		}
	})
	t.Run("Rest, Update", func(t *testing.T) {
		w := installierteWelt(t)
		w.schreibe(filepath.Join(w.ziel+".alt", "rest"), "x")
		soll(t, w.lauf(Still), CodeFertig, "")
		w.installiert()
	})
}

func TestAufraeumenNachErfolgDarfScheitern(t *testing.T) {
	w := installierteWelt(t)
	w.scheitern["baum:Laeufer.alt"] = 1
	soll(t, w.lauf(Still), CodeFertig, "")
	if !gibtEs(w.ziel + ".alt") {
		t.Fatal("Probe ohne Wirkung")
	}
	// Beim nächsten Lauf wird nachgeräumt.
	soll(t, w.lauf(Still), CodeFertig, "")
	w.installiert()
}
