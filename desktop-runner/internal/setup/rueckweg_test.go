package setup

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// dauerhaft: Der Schritt gelingt nie. Umbenennen wird einige Sekunden lang wiederholt.
const dauerhaft = 1 << 20

// Jeder Schritt des Tauschs und des Starts scheitert einmal. Danach steht alles wie vorher: Ordnerinhalt, Autostart,
// Startmenü, Eintrag, die Sperre ist frei und der alte Läufer läuft.
func TestJederSchrittScheitertEinmal(t *testing.T) {
	schritte := map[string]Fehler{
		"schnappschuss-autostart":         FehlerAutostart,
		"schnappschuss-eintrag":           FehlerEintrag,
		"anlegen:Laeufer.neu":             FehlerSchreiben,
		"schreiben:desktop-runner.exe":    FehlerSchreiben,
		"schreiben:jnpt-bedienfeld.exe":   FehlerSchreiben,
		"schreiben:JanuaPort-Setup.exe":   FehlerSchreiben,
		"pruefsumme":                      FehlerPruefsumme,
		"umbenennen:Laeufer>Laeufer.alt":  FehlerTausch,
		"umbenennen:Laeufer.neu>Laeufer":  FehlerTausch,
		"autostart":                       FehlerAutostart,
		"alte-verknuepfung":               FehlerAutostart,
		"eintrag":                         FehlerEintrag,
		"start:desktop-runner.exe":        FehlerStart,
		"läuft nicht":                     FehlerStart,
		"start:jnpt-bedienfeld.exe":       FehlerStart,
		"sperren nach dem alten Beenden.": FehlerSperre,
	}
	for _, sz := range []struct {
		name  string
		neu   func(*testing.T) *welt
		text  func(code string) Dialog
		ohne  string
		rueck bool
	}{
		{"aus dem Zielordner", installierteWelt, func(c string) Dialog { return dialogFehlerLaeuft("1.1.0", c) }, "", false},
		{"aus eigenem Ordner", vonHandWelt, func(c string) Dialog { return dialogFehlerLaeuft("", c) }, "umbenennen:Laeufer>Laeufer.alt", false},
		{"Run-Eintrag", func(t *testing.T) *welt {
			w := installierteWelt(t)
			w.autostart.UeberAufgabe = false
			return w
		}, func(c string) Dialog { return dialogFehlerLaeuft("1.1.0", c) }, "", false},
	} {
		for schritt, code := range schritte {
			if schritt == sz.ohne {
				continue
			}
			t.Run(sz.name+"/"+schritt, func(t *testing.T) {
				w := sz.neu(t)
				switch schritt {
				case "pruefsumme":
					w.falscheSumme = LaeuferExe
				case "läuft nicht":
					w.neuStartetNicht = true
				case "sperren nach dem alten Beenden.":
					w.scheitern["sperren"] = 1
				default:
					w.scheitern[schritt] = 1
					if strings.HasPrefix(schritt, "umbenennen:") {
						w.scheitern[schritt] = dauerhaft
					}
				}
				vorher := w.stand()
				soll(t, w.lauf(Sichtbar, 0, 0), CodeZurueck, code)
				w.unveraendert(vorher)
				if d := w.letzter(); d.Kopf != sz.text(string(code)).Kopf || d.Text != sz.text(string(code)).Text {
					t.Errorf("Meldung %q %q", d.Kopf, d.Text)
				}
				for _, s := range w.starts {
					if s.Ordner != w.system() {
						t.Error("Start ohne festes Arbeitsverzeichnis", s.Ordner)
					}
				}
			})
		}
	}
}

func TestFehlerBeiNeuinstallation(t *testing.T) {
	for _, schritt := range []string{"anlegen:Laeufer.neu", "umbenennen:Laeufer.neu>Laeufer", "autostart", "eintrag", "start:desktop-runner.exe", "start:jnpt-bedienfeld.exe"} {
		w := leereWelt(t)
		w.scheitern[schritt] = 1
		if strings.HasPrefix(schritt, "umbenennen:") {
			w.scheitern[schritt] = dauerhaft
		}
		vorher := w.stand()
		e := w.lauf(Sichtbar, 0)
		if e.Code != CodeZurueck || e.Fehler == "" {
			t.Error(schritt, e)
		}
		w.unveraendert(vorher)
		w.sollKoepfe("JanuaPort installieren?", "Die Installation hat nicht geklappt.")
	}
}

// Läuft der alte Stand nach dem Rückweg nicht oder ist er nicht ganz zurück, sagt das Setup nie, er laufe weiter.
// „läuft gerade nicht“ steht nur da, wenn wirklich kein alter Läufer läuft.
func TestRueckwegUnvollstaendig(t *testing.T) {
	for name, scheitern := range map[string][]string{
		"alter Start scheitert":  {"eintrag", "start:desktop-runner.exe"},
		"Autostart nicht zurück": {"eintrag", "zurueck-autostart"},
		"Eintrag nicht zurück":   {"start:jnpt-bedienfeld.exe", "zurueck-eintrag"},
		"Ordner nicht zurück":    {"eintrag", "umbenennen:Laeufer.alt>Laeufer"},
	} {
		w := installierteWelt(t)
		for _, s := range scheitern {
			w.scheitern[s] = 1
			if strings.HasPrefix(s, "umbenennen:") {
				w.scheitern[s] = dauerhaft
			}
		}
		e := w.lauf(Sichtbar, 0)
		if e.Code != CodeSteht {
			t.Error(name, e, w.schritte)
		}
		want := dialogFehlerSteht(string(e.Fehler))
		if w.lebend(filepath.Join(w.ziel, LaeuferExe)) > 0 {
			want = dialogFehlerOffen(string(e.Fehler))
		}
		if d := w.letzter(); d.Kopf != want.Kopf || d.Text != want.Text {
			t.Error(name, d.Kopf, d.Text)
		}
		if w.gesperrt {
			t.Error(name, "Sperre nicht frei")
		}
		// Die alten Dateien sind noch da, im Zielordner oder daneben.
		if inhalt(t, w.ziel)[LaeuferExe] != "laeufer 1.1.0" && inhalt(t, w.ziel+".alt")[LaeuferExe] != "laeufer 1.1.0" {
			t.Error(name, "alter Stand verloren", w.schritte)
		}
	}
}

// Lässt sich der neue Läufer nicht beenden (in ihm läuft schon ein Skript), bleibt die neue Installation stehen.
func TestRueckwegBrichtKeinSkriptAb(t *testing.T) {
	w := installierteWelt(t)
	w.neuerKinder = func() bool { return true }
	w.scheitern["start:jnpt-bedienfeld.exe"] = 1
	e := w.lauf(Sichtbar, 0)
	soll(t, e, CodeSteht, FehlerStart)
	if inhalt(t, w.ziel)[LaeuferExe] != "laeufer 1.2.0" || inhalt(t, w.ziel+".alt")[LaeuferExe] != "laeufer 1.1.0" || w.lebend(w.autostart.Laeufer) != 1 {
		t.Error("neuer Läufer nicht stehen gelassen", w.schritte)
	}
	if d := w.letzter(); d.Kopf != "Das Update ist nicht vollständig." {
		t.Error(d.Kopf)
	}
}

// Der gerade gestartete Läufer hört vielleicht noch nicht auf „beenden“: Der Rückweg bittet wieder.
func TestRueckwegWartetAufDenNeuenLaeufer(t *testing.T) {
	w := installierteWelt(t)
	var neu *prozess
	w.nachSchritt["start:desktop-runner.exe"] = func() {
		if neu == nil {
			neu = w.prozesse[len(w.prozesse)-1]
			neu.ereignis = false
		}
	}
	rufe := 0
	w.nachSchritt["beenden"] = func() {
		if rufe++; neu != nil && rufe > 2 {
			neu.ereignis = true
		}
	}
	w.scheitern["start:jnpt-bedienfeld.exe"] = 1
	vorher := w.stand()
	soll(t, w.lauf(Still), CodeZurueck, FehlerStart)
	w.unveraendert(vorher)
}

// Nach jedem einzelnen Schritt endet der Setup-Prozess. Ein neuer Lauf ergibt immer genau eine vollständige
// Installation.
func TestAbbruchNachJedemSchritt(t *testing.T) {
	for name, neu := range map[string]func(*testing.T) *welt{
		"neu": leereWelt, "aus dem Zielordner": installierteWelt, "aus eigenem Ordner": vonHandWelt,
		"alter Läufer": func(t *testing.T) *welt {
			w := installierteWelt(t)
			w.altlaeufer()
			return w
		},
		"mit Rest": func(t *testing.T) *welt {
			w := installierteWelt(t)
			w.schreibe(w.ziel+".alt/rest", "x")
			w.schreibe(w.ziel+".neu/halb", "x")
			return w
		},
		"mit Rückweg": func(t *testing.T) *welt {
			w := installierteWelt(t)
			w.neuStartetNicht = true
			return w
		},
	} {
		t.Run(name, func(t *testing.T) {
			probe := neu(t)
			probe.lauf(Still)
			schritte := probe.zaehler
			if schritte < 8 {
				t.Fatal("zu wenige Schritte", probe.schritte)
			}
			for n := 1; n <= schritte; n++ {
				w := neu(t)
				w.abbruchAt = n
				beendet := false
				func() {
					defer func() {
						if r := recover(); r != nil {
							if _, ok := r.(abbruch); !ok {
								panic(r)
							}
							beendet = true
						}
					}()
					w.lauf(Still)
				}()
				if !beendet {
					t.Fatal("Abbruch ohne Wirkung", n)
				}
				// Der Prozess ist weg und mit ihm seine Sperre.
				w.tot, w.abbruchAt, w.gesperrt, w.neuStartetNicht = false, 0, false, false
				zuletzt := w.schritte[len(w.schritte)-1]
				if e := w.lauf(Still); e.Code != CodeFertig {
					t.Errorf("nach Schritt %d (%s): %+v %v", n, zuletzt, e, w.schritte)
				}
				w.installiert()
				if t.Failed() {
					t.Fatalf("nach Schritt %d (%s): %v", n, zuletzt, w.schritte)
				}
			}
		})
	}
}

// Virenscanner halten frisch geschriebene Programme kurz offen: Umbenennen wird wiederholt, hin und zurück.
func TestUmbenennenWartetAufKurzGesperrteDateien(t *testing.T) {
	w := installierteWelt(t)
	w.scheitern["umbenennen:Laeufer>Laeufer.alt"] = 3
	w.scheitern["umbenennen:Laeufer.neu>Laeufer"] = 3
	soll(t, w.lauf(Still), CodeFertig, "")
	w.installiert()

	w = installierteWelt(t)
	w.scheitern["eintrag"] = 1
	w.scheitern["umbenennen:Laeufer>Laeufer.neu"] = 3
	w.scheitern["umbenennen:Laeufer.alt>Laeufer"] = 3
	vorher := w.stand()
	soll(t, w.lauf(Still), CodeZurueck, FehlerEintrag)
	w.unveraendert(vorher)
}

// Liegen die zwei Programme schon richtig im Zielordner, aber ohne die Kopie des Setups, wird neu getauscht: Sonst
// zeigte „Installierte Apps“ auf eine fehlende Datei.
func TestOhneSetupKopieWirdNeuGetauscht(t *testing.T) {
	w := installierteWelt(t)
	w.schreibe(filepath.Join(w.ziel, LaeuferExe), "laeufer 1.2.0")
	w.schreibe(filepath.Join(w.ziel, BedienfeldExe), "bedienfeld 1.2.0")
	w.schreibe(filepath.Join(w.ziel+".alt", "rest"), "x")
	soll(t, w.lauf(Still), CodeFertig, "")
	w.installiert()
}

// Ein zweites Setup ändert nichts und sagt es, wenn jemand zusieht, sonst räumte es dem ersten den neuen Ordner weg.
func TestZweitesSetupAendertNichts(t *testing.T) {
	for _, m := range []Modus{Sichtbar, Still, Entfernen, EntfernenStill, EntfernenStillKopplung} {
		w := installierteWelt(t)
		w.schreibe(filepath.Join(w.ziel+".neu", "halb"), "x")
		w.zweites = true
		vorher := w.stand()
		soll(t, w.lauf(m, 0, 0), CodeSetupLaeuft, "")
		w.unveraendert(vorher)
		if m == Sichtbar || m == Entfernen {
			w.sollKoepfe("Das Setup läuft schon.")
		} else {
			w.sollKoepfe()
		}

		w = installierteWelt(t)
		w.nachSchritt["beenden"] = func() {
			if !w.belegt {
				t.Error("ohne Belegung gearbeitet")
			}
		}
		w.lauf(m, 0, 0)
		if w.belegt {
			t.Error("Belegung nicht frei")
		}
	}
}

// „JanuaPort läuft“ steht nur da, wenn es belegt ist: Lässt sich der Läufer nach dem Fehler nicht mehr prüfen, sagt
// die Meldung dazu nichts.
func TestNichtPruefbarBehauptetNichts(t *testing.T) {
	w := installierteWelt(t)
	w.scheitern["eintrag"] = 1
	w.scheitern["zurueck-autostart"] = 1
	w.nachSchritt["start:desktop-runner.exe"] = func() { w.prozesse[len(w.prozesse)-1].blindAb = 1 }
	e := w.lauf(Sichtbar, 0)
	soll(t, e, CodeSteht, FehlerEintrag)
	w.sollKoepfe("JanuaPort auf Version 1.2.0 aktualisieren?", "Das Update hat nicht geklappt.")
	if d := w.letzter(); d.Text != dialogFehlerUnklar("S-11").Text {
		t.Error(d.Text)
	}
}

func TestNeuInstallierenNenntDieNeueAnmeldung(t *testing.T) {
	for r, want := range map[Rechner]bool{Persoenlich: true, Roboter: false} {
		w := installierteWelt(t)
		w.rechner = r
		w.eintrag.Version = "1.2.0"
		w.lauf(Sichtbar, 1)
		if got := strings.Contains(w.letzter().Text, "melden Sie sich neu an"); got != want {
			t.Error(r, w.letzter().Text)
		}
	}
}

// Ein Läufer, der startet und gleich wieder endet, ist nicht gestartet: Das Setup geht zurück, statt ihn stehen zu
// lassen. Ein einzelner Blick kann genau in die kurze Laufzeit fallen.
func TestKurzLaufenderLaeuferGiltNichtAlsGestartet(t *testing.T) {
	for _, nach := range []time.Duration{time.Millisecond, 200 * time.Millisecond, 2 * time.Second} {
		w := installierteWelt(t)
		vorher := w.stand()
		w.neuEndetNach = nach
		soll(t, w.lauf(Still), CodeZurueck, FehlerStart)
		w.unveraendert(vorher)
	}
}
