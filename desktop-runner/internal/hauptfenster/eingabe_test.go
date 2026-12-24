package hauptfenster

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/fenster"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/pipe"
)

// Skripte mit Anzeigename, Beschreibung und Eingabefeldern (JanuaPort/januaport#2202).

func roh(s string) json.RawMessage { return json.RawMessage(s) }

func alsJSON(s string) json.RawMessage {
	b, _ := json.Marshal(s)
	return b
}

// atomicDauer verstellt die Uhr der Steuerung aus dem Test.
type atomicDauer struct{ d atomic.Int64 }

func (a *atomicDauer) setze(d time.Duration) { a.d.Store(int64(d)) }
func (a *atomicDauer) lies() time.Duration   { return time.Duration(a.d.Load()) }

func preisliste() Skript {
	zehn := 10
	return Skript{Name: "preisliste", Titel: "Preisliste erstellen", Beschreibung: "Erstellt die Liste ab einem Stichtag.", Hoechstdauer: 10 * time.Minute,
		Felder: []Feld{
			{Name: "gueltig_ab", Titel: "Gültig ab", Hilfe: "Zum Beispiel 01.01.2027", Art: "text", Pflicht: true, MaxLaenge: &zehn},
			{Name: "gruppen", Titel: "Artikelgruppen", Art: "auswahl", Vorgabe: roh(`"A"`), Werte: []json.RawMessage{roh(`"alle"`), roh(`"A"`), roh(`1.5`)}},
			{Name: "stellen", Art: "ganzzahl", Vorgabe: roh(`2`), Min: "0", Max: "4"},
			{Name: "faktor", Art: "zahl", Min: "0.5"},
			{Name: "entwurf", Titel: "Als Entwurf", Art: "ja_nein"},
		}}
}

func mitSkript(sk ...Skript) Liste {
	return Liste{Skripte: sk, Fernstart: &Fernstart{Regler: "bestaetigen"}}
}

// oeffne klickt „Starten“ an der Zeile und wartet auf die Ansicht.
func (w *welt) oeffneEingabe(name string) Ansicht {
	w.t.Helper()
	w.befehl(map[string]any{"befehl": "starten", "name": name})
	w.warte("Eingabeansicht", func() bool { return w.c.Ansicht().Stand == "eingabe" })
	return w.c.Ansicht()
}

// sende ist „Starten“ in der Ansicht mit den Werten der Seite.
func (w *welt) sende(werte map[string]string) {
	w.t.Helper()
	b, err := json.Marshal(werte)
	if err != nil {
		w.t.Fatal(err)
	}
	w.befehl(map[string]any{"befehl": "eingabe_starten", "name": "preisliste", "werte": string(b)})
}

func (w *welt) gesendeteEingaben() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Clone(w.eingaben)
}

func feldNach(t *testing.T, a Ansicht, name string) FeldAnsicht {
	t.Helper()
	for _, f := range a.Felder {
		if f.Name == name {
			return f
		}
	}
	t.Fatalf("Feld %q fehlt: %+v", name, a.Felder)
	return FeldAnsicht{}
}

func TestEingabeAnsichtZeigtFelder(t *testing.T) {
	w := bereit(t, mitSkript(preisliste()))
	a := w.oeffneEingabe("preisliste")
	if a.Bild != "eingabe" || a.Titel != "Preisliste erstellen" || a.Technisch != "preisliste" || a.Text != "Erstellt die Liste ab einem Stichtag." {
		t.Fatalf("%+v", a)
	}
	start, abbr := a.Knoepfe[0], a.Knoepfe[1]
	if start.Befehl != "eingabe_starten" || start.Name != "preisliste" || start.Text != "Starten" || start.Aus || abbr.Befehl != "eingabe_zu" || abbr.Text != "Abbrechen" {
		t.Fatalf("%+v", a.Knoepfe)
	}
	g := feldNach(t, a, "gueltig_ab")
	if g.Titel != "Gültig ab" || g.Hilfe != "Zum Beispiel 01.01.2027" || g.Art != "text" || !g.Pflicht || g.Wert != "" || g.Fehler != "" {
		t.Fatalf("%+v", g)
	}
	if st := feldNach(t, a, "stellen"); st.Titel != "stellen (freiwillig)" || st.Art != "zahl" || st.Wert != "2" {
		t.Fatalf("%+v", st)
	}
	gr := feldNach(t, a, "gruppen")
	want := []Option{{"", "Keine Angabe"}, {"0", "alle"}, {"1", "A"}, {"2", "1,5"}}
	if gr.Art != "auswahl" || gr.Wert != "1" || !slices.Equal(gr.Optionen, want) {
		t.Fatalf("%+v", gr)
	}
	e := feldNach(t, a, "entwurf")
	if e.Art != "auswahl" || e.Wert != "" || !slices.Equal(e.Optionen, []Option{{"", "Keine Angabe"}, {"true", "Ja"}, {"false", "Nein"}}) {
		t.Fatalf("%+v", e)
	}
	if w.log.zaehle("starten preisliste") != 0 {
		t.Fatal("ohne Klick in der Ansicht gestartet")
	}
	w.befehl(map[string]any{"befehl": "eingabe_zu"})
	w.stand_("angemeldet")
	if a = w.c.Ansicht(); len(a.Felder) != 0 {
		t.Fatalf("%+v", a)
	}
}

// Die Zeile sagt vor dem Klick, was er tut: Felder folgen („Starten …“) oder das Skript läuft sofort, dann steht seine
// Beschreibung dabei.
func TestZeileSagtWasDerKlickTut(t *testing.T) {
	ohne := Skript{Name: "abgleich", Titel: "Abgleich", Beschreibung: "Überschreibt die alte Liste.", Hoechstdauer: time.Minute}
	w := bereit(t, mitSkript(preisliste(), ohne, Skript{Name: "roh", Hoechstdauer: time.Minute}))
	z := w.c.Ansicht().Skripte
	if z[0].Knopf.Text != "Starten …" || z[0].Beschreibung != "" || z[0].Info != "dauert bis zu 10 Minuten" {
		t.Errorf("%+v", z[0])
	}
	if z[1].Knopf.Text != "Starten" || z[1].Beschreibung != "Überschreibt die alte Liste." || z[1].Info != "dauert bis zu 1 Minute" {
		t.Errorf("%+v", z[1])
	}
	if z[2].Knopf.Text != "Starten" || z[2].Info != "Dauert bis zu 1 Minute" {
		t.Errorf("%+v", z[2])
	}
}

// Zwei Felder mit demselben Titel bleiben unterscheidbar.
func TestEingabeGleicheTitel(t *testing.T) {
	sk := preisliste()
	sk.Felder = []Feld{{Name: "von", Titel: "Datum", Art: "text", Pflicht: true}, {Name: "bis", Titel: "Datum", Art: "text", Pflicht: true}, {Name: "ort", Titel: "Ort", Art: "text", Pflicht: true}}
	f := bereit(t, mitSkript(sk)).oeffneEingabe("preisliste").Felder
	if f[0].Titel != "Datum · von" || f[1].Titel != "Datum · bis" || f[2].Titel != "Ort" {
		t.Fatalf("%+v", f)
	}
}

// Ohne Felder startet der Klick direkt und schickt ein leeres Objekt, auch mit Beschreibung.
func TestEingabeOhneFelderStartetDirekt(t *testing.T) {
	w := bereit(t, mitSkript(Skript{Name: "abgleich", Titel: "Abgleich", Beschreibung: "x", Hoechstdauer: time.Minute}))
	w.befehl(map[string]any{"befehl": "starten", "name": "abgleich"})
	w.warte("gestartet", func() bool { return w.log.zaehle("starten abgleich") == 1 })
	if w.c.Ansicht().Stand != "angemeldet" || !slices.Equal(w.gesendeteEingaben(), []string{""}) {
		t.Fatal(w.c.Ansicht().Stand, w.gesendeteEingaben())
	}
}

func TestEingabeWirdInWerteUmgesetzt(t *testing.T) {
	voll := map[string]string{"gueltig_ab": "01.01.2027", "gruppen": "0", "stellen": "3", "faktor": "1,5", "entwurf": "false"}
	mit := func(k, v string) map[string]string {
		m := map[string]string{}
		for a, b := range voll {
			m[a] = b
		}
		m[k] = v
		return m
	}
	for name, c := range map[string]struct {
		werte map[string]string
		want  string
	}{
		"alles":                {voll, `{"entwurf":false,"faktor":1.5,"gruppen":"alle","gueltig_ab":"01.01.2027","stellen":3}`},
		"nur Pflicht":          {map[string]string{"gueltig_ab": " x ", "gruppen": "", "stellen": "", "faktor": "", "entwurf": ""}, `{"gueltig_ab":" x "}`},
		"Zahl aus der Auswahl": {mit("gruppen", "2"), `{"entwurf":false,"faktor":1.5,"gruppen":1.5,"gueltig_ab":"01.01.2027","stellen":3}`},
		"führende Nullen":      {mit("stellen", "007"), `{"entwurf":false,"faktor":1.5,"gruppen":"alle","gueltig_ab":"01.01.2027","stellen":7}`},
		"Punkt als Komma":      {mit("faktor", " -0.125 "), `{"entwurf":false,"faktor":-0.125,"gruppen":"alle","gueltig_ab":"01.01.2027","stellen":3}`},
		"große Ganzzahl":       {mit("stellen", "123456789012345678901234567890"), `{"entwurf":false,"faktor":1.5,"gruppen":"alle","gueltig_ab":"01.01.2027","stellen":123456789012345678901234567890}`},
	} {
		t.Run(name, func(t *testing.T) {
			w := bereit(t, mitSkript(preisliste()))
			w.oeffneEingabe("preisliste")
			w.sende(c.werte)
			w.warte("gestartet", func() bool { return len(w.gesendeteEingaben()) == 1 })
			if got := w.gesendeteEingaben()[0]; got != c.want {
				t.Fatal(got)
			}
			w.stand_("angemeldet")
			w.warte("Lauf", func() bool { return strings.HasPrefix(w.zeile().Info, "Läuft seit ") })
		})
	}
}

// Was sich nicht umsetzen lässt, steht am Feld, ohne die Anlage zu fragen und ohne den Wert zu wiederholen.
func TestEingabeFehlerOhneAnfrage(t *testing.T) {
	for name, c := range map[string]struct {
		werte            map[string]string
		feld, satzBeginn string
	}{
		"Pflicht leer":       {map[string]string{"gueltig_ab": ""}, "gueltig_ab", "Bitte füllen Sie dieses Feld aus."},
		"Pflicht fehlt ganz": {map[string]string{}, "gueltig_ab", "Bitte füllen Sie dieses Feld aus."},
		"Ganzzahl mit Komma": {map[string]string{"gueltig_ab": "x", "stellen": "1,5"}, "stellen", "Bitte geben Sie eine ganze Zahl ein."},
		"keine Zahl":         {map[string]string{"gueltig_ab": "x", "faktor": "geheim-7"}, "faktor", "Bitte geben Sie eine Zahl ein"},
		"Tausenderpunkt":     {map[string]string{"gueltig_ab": "x", "faktor": "1.000"}, "faktor", "Bitte geben Sie eine Zahl ein"},
		"beide Zeichen":      {map[string]string{"gueltig_ab": "x", "faktor": "1.000,5"}, "faktor", "Bitte geben Sie eine Zahl ein"},
		"Ja/Nein fremd":      {map[string]string{"gueltig_ab": "x", "entwurf": "vielleicht"}, "entwurf", "Bitte wählen Sie einen der Werte."},
		"Auswahl fremd":      {map[string]string{"gueltig_ab": "x", "gruppen": "9"}, "gruppen", "Bitte wählen Sie einen der Werte."},
	} {
		t.Run(name, func(t *testing.T) {
			w := bereit(t, mitSkript(preisliste()))
			w.oeffneEingabe("preisliste")
			w.sende(c.werte)
			a := w.c.Ansicht()
			if a.Stand != "eingabe" || a.Fehlerfeld != c.feld || !strings.HasPrefix(feldNach(t, a, c.feld).Fehler, c.satzBeginn) {
				t.Fatalf("%+v", a)
			}
			b, _ := json.Marshal(a)
			if strings.Contains(string(b), "geheim-7") {
				t.Fatal("Wert in der Ansicht")
			}
			time.Sleep(20 * time.Millisecond)
			if w.log.zaehle("starten preisliste") != 0 {
				t.Fatal("trotzdem gefragt")
			}
		})
	}
}

// Die Ablehnung des Kerns steht am Feld, mit eigenen Worten und den Grenzen; die Ansicht bleibt.
func TestEingabeAblehnungDesKerns(t *testing.T) {
	for _, c := range []struct{ feld, grund, satz string }{
		{"gueltig_ab", "fehlt", "Bitte füllen Sie dieses Feld aus."},
		{"gueltig_ab", "typ", "Bitte geben Sie hier einen gültigen Wert ein."},
		{"gruppen", "auswahl", "Bitte wählen Sie einen der Werte."},
		{"stellen", "zu_klein", "Der Wert ist zu klein. Mindestens 0, höchstens 4."},
		{"faktor", "zu_klein", "Der Wert ist zu klein. Mindestens 0,5."},
		{"stellen", "zu_gross", "Der Wert ist zu groß. Mindestens 0, höchstens 4."},
		{"gueltig_ab", "zu_kurz", "Der Text ist zu kurz."},
		{"gueltig_ab", "zu_lang", "Der Text ist zu lang. Höchstens 10 Zeichen."},
		{"gueltig_ab", "frisch erfunden", "Bitte prüfen Sie diese Angabe."},
	} {
		t.Run(c.grund+" "+c.feld, func(t *testing.T) {
			w := bereit(t, mitSkript(preisliste()))
			w.startenErr = &EingabeFehler{Feld: c.feld, Grund: c.grund}
			w.oeffneEingabe("preisliste")
			w.sende(map[string]string{"gueltig_ab": "x"})
			w.warte("am Feld", func() bool { return w.c.Ansicht().Fehlerfeld == c.feld })
			a := w.c.Ansicht()
			if a.Stand != "eingabe" || feldNach(t, a, c.feld).Fehler != c.satz || a.Knoepfe[0].Aus || a.Knoepfe[1].Aus {
				t.Fatalf("%q %+v", feldNach(t, a, c.feld).Fehler, a)
			}
		})
	}
}

// Unbekannte Felder kommen nur von einer veralteten Ansicht; andere Ablehnungen stehen als Hinweis in der Ansicht.
func TestEingabeAndereAblehnungen(t *testing.T) {
	for name, c := range map[string]struct {
		err           error
		stand, info   string
		hinweisBeginn string
		knopf         string
	}{
		"unbekannt":       {&EingabeFehler{Feld: "neu", Grund: "unbekannt"}, "eingabe", "", "Das Skript hat sich geändert.", ""},
		"belegt":          {Fehler("belegt"), "eingabe", "", "Es läuft schon etwas.", ""},
		"zu viele":        {Fehler("zu_viele"), "eingabe", "", "Zu viele Versuche.", ""},
		"nicht startbar":  {Fehler("nicht_startbar"), "angemeldet", "Dieses Skript lässt sich hier noch nicht starten, weil es eine besondere Eingabe braucht. Bitte wenden Sie sich an Ihre IT.", "", ""},
		"Restzeit":        {Fehler("restzeit"), "angemeldet", "", "", "neu_anmelden"},
		"kein Zugriff":    {Fehler("kein_zugriff"), "angemeldet", "Dafür haben Sie keine Freigabe mehr.", "", "starten"},
		"ohne Verbindung": {Fehler("unerreichbar"), "eingabe", "", "Keine Verbindung zu Ihrer Anlage.", ""},
	} {
		t.Run(name, func(t *testing.T) {
			w := bereit(t, mitSkript(preisliste()))
			w.startenErr = c.err
			w.oeffneEingabe("preisliste")
			w.sende(map[string]string{"gueltig_ab": "x"})
			w.warte("Ergebnis", func() bool {
				a := w.c.Ansicht()
				if a.Stand != c.stand {
					return false
				}
				if c.stand == "eingabe" {
					return strings.HasPrefix(a.Hinweis, c.hinweisBeginn)
				}
				z := a.Skripte[0]
				return (c.info == "" || z.Info == c.info) && (c.knopf == "" || z.Knopf.Befehl == c.knopf)
			})
			if w.log.zaehle("pipe lauf_abholen") != 0 {
				t.Fatal("Lauf trotz Ablehnung")
			}
		})
	}
}

// Solange die Anlage nicht antwortet, gehen weder ein zweiter Start noch „Abbrechen“.
func TestEingabeWaehrendDesStarts(t *testing.T) {
	w := bereit(t, mitSkript(preisliste()))
	halt := make(chan struct{})
	w.mu.Lock()
	w.startenHalt = halt
	w.mu.Unlock()
	w.oeffneEingabe("preisliste")
	w.sende(map[string]string{"gueltig_ab": "x"})
	w.warte("unterwegs", func() bool { return w.log.zaehle("starten preisliste") == 1 })
	a := w.c.Ansicht()
	if !a.Knoepfe[0].Aus || !a.Knoepfe[1].Aus {
		t.Fatalf("%+v", a.Knoepfe)
	}
	w.sende(map[string]string{"gueltig_ab": "y"})
	w.befehl(map[string]any{"befehl": "eingabe_zu"})
	if w.c.Ansicht().Stand != "eingabe" {
		t.Fatal("während des Starts geschlossen")
	}
	close(halt)
	w.stand_("angemeldet")
	if len(w.gesendeteEingaben()) != 1 {
		t.Fatal(w.gesendeteEingaben())
	}
}

// Nach dem Abmelden ist nichts mehr da, und ein alter Knopf bewirkt nichts.
func TestEingabeNachAbmeldenWeg(t *testing.T) {
	w := bereit(t, mitSkript(preisliste()))
	w.startenErr = &EingabeFehler{Feld: "gueltig_ab", Grund: "typ"}
	w.oeffneEingabe("preisliste")
	w.sende(map[string]string{"gueltig_ab": "vertraulich-42"})
	w.warte("Fehler", func() bool { return w.c.Ansicht().Fehlerfeld == "gueltig_ab" })
	w.mu.Lock()
	ende := w.beiEnde
	w.mu.Unlock()
	ende()
	w.stand_("abgelaufen")
	w.sende(map[string]string{"gueltig_ab": "vertraulich-42"})
	time.Sleep(20 * time.Millisecond)
	b, _ := json.Marshal(w.c.Ansicht())
	if strings.Contains(string(b), "vertraulich-42") || strings.Contains(string(b), "felder") || w.log.zaehle("starten preisliste") != 1 {
		t.Fatal(string(b))
	}
}

// Ändert sich die Liste unter der offenen Ansicht, folgt sie ihr oder schließt.
func TestEingabeListeAendertSich(t *testing.T) {
	w := bereit(t, mitSkript(preisliste()))
	w.oeffneEingabe("preisliste")
	neu := preisliste()
	neu.Felder = neu.Felder[:1]
	setze := func(l Liste) {
		w.mu.Lock()
		w.liste = l
		w.mu.Unlock()
		w.c.tu(func() []func() { sitz := w.c.sitz; return []func(){func() { go w.c.lade(sitz) }} })
	}
	setze(mitSkript(neu))
	w.warte("ein Feld", func() bool { return len(w.c.Ansicht().Felder) == 1 })
	w.sende(map[string]string{"gueltig_ab": "x", "faktor": "1"})
	if a := w.c.Ansicht(); a.Stand != "eingabe" || !strings.HasPrefix(a.Hinweis, "Das Skript hat sich geändert.") {
		t.Fatalf("%+v", a)
	}
	neu.NichtStartbar, neu.Felder = true, nil
	setze(mitSkript(neu))
	w.stand_("angemeldet")
}

// Die Ansicht startet nichts, was gerade nicht gestartet werden darf.
func TestEingabeSperren(t *testing.T) {
	w := bereit(t, mitSkript(preisliste()))
	w.oeffneEingabe("preisliste")
	w.c.Nachricht(pipe.Message{Type: "zustand", Zustand: "pausiert", Modus: pipe.ModusPersoenlich, Adresse: testAdresse, Netz: true})
	a := w.c.Ansicht()
	if !a.Knoepfe[0].Aus || a.Hinweis == "" {
		t.Fatalf("%+v", a)
	}
	w.sende(map[string]string{"gueltig_ab": "x"})
	time.Sleep(20 * time.Millisecond)
	if w.log.zaehle("starten preisliste") != 0 {
		t.Fatal("trotz Pause")
	}
	// Ein anderer Name als der offene bleibt ohne Wirkung.
	w.c.Nachricht(persoenlich())
	w.befehl(map[string]any{"befehl": "eingabe_starten", "name": "andere", "werte": "{}"})
	time.Sleep(20 * time.Millisecond)
	if w.log.zaehle("starten preisliste") != 0 || w.log.zaehle("starten andere") != 0 {
		t.Fatal("fremder Name")
	}
}

// Läuft inzwischen ein Termin an, sagt die Ansicht, warum „Starten“ ruht.
func TestEingabeNenntLaufendesSkript(t *testing.T) {
	w := bereit(t, mitSkript(preisliste(), Skript{Name: "abgleich", Titel: "Abgleich", Hoechstdauer: time.Minute}))
	w.oeffneEingabe("preisliste")
	w.c.mu.Lock()
	w.c.sitz.lauf["abgleich"] = &lauf{name: "abgleich", aktiv: true, seit: w.c.cfg.jetzt()}
	w.c.mu.Unlock()
	if a := w.c.Ansicht(); !a.Knoepfe[0].Aus || a.Hinweis != "„Abgleich“ läuft gerade. Danach können Sie starten." {
		t.Fatalf("%+v", a)
	}
}

func TestEingabeNichtStartbar(t *testing.T) {
	sk := preisliste()
	sk.Felder, sk.NichtStartbar = nil, true
	sk.Hoechstdauer = 48 * time.Hour // länger als die Anmeldung: trotzdem kein „Neu anmelden“
	w := bereit(t, mitSkript(sk))
	z := w.zeile()
	if !z.OhneKnopf || z.Info != "Dieses Skript lässt sich hier noch nicht starten, weil es eine besondere Eingabe braucht. Bitte wenden Sie sich an Ihre IT." || z.Anzeige != "Preisliste erstellen" {
		t.Fatalf("%+v", z)
	}
	for _, b := range []string{"starten", "neu_anmelden"} {
		w.befehl(map[string]any{"befehl": b, "name": "preisliste"})
	}
	w.befehl(map[string]any{"befehl": "neu_anmelden"})
	time.Sleep(20 * time.Millisecond)
	if w.c.Ansicht().Stand != "angemeldet" || w.log.zaehle("starten preisliste") != 0 || w.log.zaehle("ende") != 0 {
		t.Fatal(w.c.Ansicht().Stand, w.log.alle())
	}
}

// Fremder Text bleibt Text, ohne Steuer- und Richtungszeichen und gekürzt.
func TestEingabeFremderText(t *testing.T) {
	boese := "<img src=x onerror=alert(1)>\u202e\u0007\nweiter"
	lang := strings.Repeat("ü", 500)
	sk := Skript{Name: "preisliste", Titel: boese, Beschreibung: lang, Hoechstdauer: time.Minute,
		Felder: []Feld{{Name: "n", Titel: boese, Hilfe: lang, Art: "auswahl", Werte: []json.RawMessage{alsJSON(boese)}}}}
	w := bereit(t, mitSkript(sk))
	a := w.oeffneEingabe("preisliste")
	b, _ := json.Marshal(a)
	for _, weg := range []string{"\\u202e", "\u202e", "\\u0007", "\\n"} {
		if strings.Contains(string(b), weg) {
			t.Fatal("Zeichen", weg, string(b))
		}
	}
	f := a.Felder[0]
	if a.Titel != "<img src=x onerror=alert(1)> weiter" || len([]rune(a.Text)) > 320 || len([]rune(f.Hilfe)) > 220 || f.Optionen[1].Text != "<img src=x onerror=alert(1)> weiter" {
		t.Fatalf("%+v", a)
	}
	// Gesendet wird der Wert der Anlage, nicht der bereinigte Anzeigetext. Feldnamen mit solchen Zeichen weist schon
	// die Verbindung zur Anlage ab (internal/client).
	w.sende(map[string]string{"n": "0"})
	w.warte("gestartet", func() bool { return len(w.gesendeteEingaben()) == 1 })
	var got map[string]string
	if json.Unmarshal([]byte(w.gesendeteEingaben()[0]), &got) != nil || !reflect.DeepEqual(got, map[string]string{"n": boese}) {
		t.Fatalf("%q", w.gesendeteEingaben())
	}
}

// Die geschlossene Befehlsliste nimmt „werte“ nur beim Start der Ansicht und bleibt sonst klein.
func TestEingabeBefehlsliste(t *testing.T) {
	gross := strings.Repeat("x", 4000)
	for _, c := range []struct {
		roh string
		ok  bool
	}{
		{`{"befehl":"eingabe_starten","name":"a","werte":"{\"x\":\"` + gross + `\"}"}`, true},
		{`{"befehl":"starten","name":"a","werte":"{}"}`, false},
		{`{"befehl":"anmelden","adresse":"` + gross + `"}`, false},
		{`{"befehl":"eingabe_starten","name":"a","werte":{}}`, false},
		{`{"befehl":"eingabe_starten","name":"a","werte":"` + strings.Repeat("x", 600<<10) + `"}`, false},
	} {
		got := befehl(c.roh) != nil
		if got != c.ok {
			t.Error(len(c.roh), c.roh[:40], got)
		}
	}
	w := bereit(t, mitSkript(preisliste()))
	w.oeffneEingabe("preisliste")
	for _, werte := range []string{"[]", "{", `{"a":1}`, `"x"`, ""} {
		w.befehl(map[string]any{"befehl": "eingabe_starten", "name": "preisliste", "werte": werte})
	}
	time.Sleep(20 * time.Millisecond)
	if w.log.zaehle("starten preisliste") != 0 || w.c.Ansicht().Stand != "eingabe" {
		t.Fatal(w.log.alle())
	}
}

// Der Anzeigename steht überall; in Rückfrage, Einwilligung und Hinweis steht der technische Name dabei. Prüfwert und
// Zustimmung hängen am technischen Namen.
func TestAnzeigenameUeberall(t *testing.T) {
	l := mitPlan(plan())
	l.Skripte[0].Titel = "Konto „abgleichen“"
	l.Apps = []App{{Name: "rechnungen", Titel: "Rechnungen"}}
	w := bereit(t, l)
	z := w.zeile()
	const titel = "Konto „abgleichen“"
	if z.Name != "abgleich" || z.Anzeige != titel || z.Knopf.Name != "abgleich" {
		t.Fatalf("%+v", z)
	}
	if a := w.c.Ansicht().Apps[0]; a.Name != "rechnungen" || a.Anzeige != "Rechnungen" {
		t.Fatalf("%+v", a)
	}
	// Einwilligung
	w.warte("Schalter", func() bool { p := w.zeile().Plaene; return len(p) == 1 && p[0].Schalter != nil && !p[0].Schalter.Aus })
	w.befehl(map[string]any{"befehl": "automatik", "name": "abgleich/morgens"})
	a := w.c.Ansicht()
	if a.Titel != "„Konto 'abgleichen'“ automatisch ausführen?" || a.Merkmale[0] != (Merkmal{"Skript", "abgleich"}) {
		t.Fatalf("%q %+v", a.Titel, a.Merkmale)
	}
	w.druecke("einschalten")
	if m := w.pipeAn("zustimmung_setzen"); m.Zustimmung.Skript != "abgleich" || m.Zustimmung.Pruefwert != wertA {
		t.Fatalf("%+v", m.Zustimmung)
	}
	// Rückfrage
	w.setzeAngebot(kiAngebot("K1"))
	r := w.frageAn("K1")
	if r.Titel != "„Konto 'abgleichen'“ jetzt starten?" || !strings.Contains(r.Text, "Technischer Name: abgleich") {
		t.Fatalf("%+v", r)
	}
	w.c.Antwort("K1", false)
	w.warte("abgelehnt", func() bool {
		f := w.c.Ansicht().Fern
		return f != nil && f.Meldung == "Start von „Konto 'abgleichen'“ abgelehnt."
	})
	// Laufzeile und Abmelden
	w.befehl(map[string]any{"befehl": "starten", "name": "abgleich"})
	w.warte("läuft", func() bool { return strings.HasPrefix(w.zeile().Info, "Läuft") })
	w.befehl(map[string]any{"befehl": "abmelden"})
	if f := w.c.Ansicht().Frage; f == nil || !strings.HasPrefix(f.Text, "„Konto 'abgleichen'“ läuft noch") {
		t.Fatalf("%+v", f)
	}
}

func TestAnzeigenameImHinweisZurAenderung(t *testing.T) {
	l := mitPlan(plan())
	l.Skripte[0].Titel = "Abgleich"
	w := bereit(t, l)
	w.einschalten()
	neu := plan()
	neu.Cron, neu.Pruefwert = "0 14 * * 1-5", wertB
	nl := mitPlan(neu)
	nl.Skripte[0].Titel = "Abgleich"
	w.mu.Lock()
	w.liste = nl
	w.mu.Unlock()
	w.befehl(map[string]any{"befehl": "erneut"})
	w.warte("Banner", func() bool { z := w.zeile(); return len(z.Plaene) == 1 && z.Plaene[0].Banner != nil })
	b := w.zeile().Plaene[0].Banner
	if b.Titel != "Zeitplan geändert: „Abgleich“" || !strings.Contains(b.Text, "Technischer Name: abgleich.") || b.Ja.Name != "abgleich/morgens/"+wertB {
		t.Fatalf("%+v", b)
	}
}

// Ein geänderter, eingeschalteter Zeitplan meldet sich für den Infobereich (Entscheidung 10).
func TestZeitplanPruefen(t *testing.T) {
	w := bereit(t, mitPlan(plan()))
	if w.c.ZeitplanPruefen() {
		t.Fatal("ohne Änderung")
	}
	w.einschalten()
	neu := plan()
	neu.Cron, neu.Pruefwert = "0 14 * * 1-5", wertB
	w.mu.Lock()
	w.liste = mitPlan(neu)
	w.mu.Unlock()
	w.befehl(map[string]any{"befehl": "erneut"})
	w.warte("Hinweis", w.c.ZeitplanPruefen)
	k := w.zeile().Plaene[0].Banner.Nein
	w.befehl(map[string]any{"befehl": k.Befehl, "name": k.Name})
	w.warte("entschieden", func() bool { return !w.c.ZeitplanPruefen() })
}

// Nach einem Wechsel des Stands unter der offenen Einwilligung wirkt „Einschalten“ erst nach der Sperre.
func TestEinschaltenNachWechselGesperrt(t *testing.T) {
	var vor atomicDauer
	w := bereit(t, mitPlan(plan()), func(c *Config) {
		c.Jetzt = func() time.Time { return time.Now().Add(vor.lies()) }
		c.KlickSperre = fenster.OeffnenWartezeit
	})
	w.warte("Schalter", func() bool { p := w.zeile().Plaene; return len(p) == 1 && p[0].Schalter != nil && !p[0].Schalter.Aus })
	w.befehl(map[string]any{"befehl": "automatik", "name": "abgleich/morgens"})
	w.warte("Ansicht", func() bool { return w.c.Ansicht().Stand == "einwilligung" })
	neu := plan()
	neu.Cron, neu.Pruefwert = "0 14 * * 1-5", wertB
	w.mu.Lock()
	w.liste = mitPlan(neu)
	w.mu.Unlock()
	w.c.tu(func() []func() { sitz := w.c.sitz; return []func(){func() { go w.c.lade(sitz) }} })
	w.warte("neuer Stand", func() bool { return w.c.Ansicht().Hinweis != "" })
	w.c.Ausgang() // die Seite bekommt den neuen Stand
	w.druecke("einschalten")
	time.Sleep(20 * time.Millisecond)
	if w.log.zaehle("pipe zustimmung_setzen") != 0 || w.c.Ansicht().Stand != "einwilligung" {
		t.Fatal("sofort eingeschaltet")
	}
	vor.setze(fenster.OeffnenWartezeit)
	w.druecke("einschalten")
	if m := w.pipeAn("zustimmung_setzen"); m.Zustimmung.Pruefwert != wertB {
		t.Fatalf("%+v", m.Zustimmung)
	}
}

// Der Kern bremst Annahmen; „belegt“ und „zu viele“ lassen den Termin offen, der nächste Versuch kommt frühestens
// nach 15 Sekunden.
func TestTerminNachAblehnungWartet(t *testing.T) {
	for _, klasse := range []string{"belegt", "zu_viele"} {
		t.Run(klasse, func(t *testing.T) {
			var vor atomicDauer
			w := bereit(t, mitPlan(plan()), func(c *Config) { c.Jetzt = func() time.Time { return time.Now().Add(vor.lies()) } })
			w.c.Nachricht(frei(true))
			w.einschalten()
			w.annehmenErr = []error{Fehler(klasse), nil}
			w.setzeAngebot(termin("T9", wertA))
			w.warte("erster Versuch", func() bool { return len(w.annahmen()) == 1 })
			w.warte("zurückgestellt", func() bool { return !strings.HasPrefix(w.zeile().Info, "Läuft") })
			w.runden()
			vor.setze(14 * time.Second)
			w.runden()
			if len(w.annahmen()) != 1 || w.zeile().Info != "Dauert bis zu 10 Minuten" || w.frage() != nil {
				t.Fatal(len(w.annahmen()), w.zeile().Info, w.frage())
			}
			vor.setze(15 * time.Second)
			w.warte("zweiter Versuch", func() bool { return len(w.annahmen()) == 2 })
			w.warte("läuft", func() bool { return w.log.zaehle("pipe lauf_abholen") == 1 })
		})
	}
}
