package fenster

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// JanuaPort/januaport#1649 A: Der fünfte Brückenbefehl `folgelauf` mit args {pin}.

func TestUmschlagFolgelauf(t *testing.T) {
	for _, tc := range []struct {
		name, raw string
		ok        bool
	}{
		{"pin", `{"id":"1","befehl":"folgelauf","args":{"pin":"demo_pin"}}`, true},
		{"pinMitPunktUndStrich", `{"id":"1","befehl":"folgelauf","args":{"pin":"a-b.c_9"}}`, true},
		{"pinFehlt", `{"id":"1","befehl":"folgelauf","args":{}}`, false},
		{"pinLeer", `{"id":"1","befehl":"folgelauf","args":{"pin":""}}`, false},
		{"pinZahl", `{"id":"1","befehl":"folgelauf","args":{"pin":7}}`, false},
		{"pinNull", `{"id":"1","befehl":"folgelauf","args":{"pin":null}}`, false},
		{"pinListe", `{"id":"1","befehl":"folgelauf","args":{"pin":["a"]}}`, false},
		{"pinSlash", `{"id":"1","befehl":"folgelauf","args":{"pin":"a/b"}}`, false},
		{"pinLeerzeichen", `{"id":"1","befehl":"folgelauf","args":{"pin":"a b"}}`, false},
		{"pinPunktPunkt", `{"id":"1","befehl":"folgelauf","args":{"pin":".."}}`, false},
		{"pinMitPunktPunkt", `{"id":"1","befehl":"folgelauf","args":{"pin":"a..b"}}`, false},
		{"pinZuLang", `{"id":"1","befehl":"folgelauf","args":{"pin":"` + strings.Repeat("a", 129) + `"}}`, false},
		{"pinGenauLang", `{"id":"1","befehl":"folgelauf","args":{"pin":"` + strings.Repeat("a", 128) + `"}}`, true},
		{"appInArgs", `{"id":"1","befehl":"folgelauf","args":{"pin":"demo","app":"andere"}}`, false},
		{"fremdesFeld", `{"id":"1","befehl":"folgelauf","args":{"pin":"demo","token":"x"}}`, false},
		{"doppelterPin", `{"id":"1","befehl":"folgelauf","args":{"pin":"a","pin":"b"}}`, false},
		{"argsNull", `{"id":"1","befehl":"folgelauf","args":null}`, false},
		{"argsListe", `{"id":"1","befehl":"folgelauf","args":[]}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u, err := ParseUmschlag([]byte(tc.raw))
			if (err == nil) != tc.ok {
				t.Fatalf("err = %v", err)
			}
			if err != nil {
				var f *Fehler
				if !errors.As(err, &f) || (f.Code != CodeArgs && f.Code != CodeUmschlag) {
					t.Fatalf("kein fester Code (args oder umschlag): %v", err)
				}
				return
			}
			pin, perr := u.Pin()
			if perr != nil || pin == "" {
				t.Fatal("Pin fehlt", pin, perr)
			}
		})
	}
	// Die anderen Befehle behalten ihre Argumentform: kein Pin am Status, kein Pin an den Werkzeugen.
	for _, raw := range []string{
		`{"id":"1","befehl":"status","args":{"pin":"demo"}}`,
		`{"id":"1","befehl":"anhalten","args":{"pin":"demo"}}`,
		`{"id":"1","befehl":"werkzeuge","args":{"pin":"demo"}}`,
	} {
		if _, err := ParseUmschlag([]byte(raw)); err == nil {
			t.Errorf("Pin an fremdem Befehl angenommen: %s", raw)
		}
	}
	u, _ := ParseUmschlag([]byte(`{"id":"1","befehl":"status","args":{}}`))
	if _, err := u.Pin(); err == nil {
		t.Fatal("Pin() an einem anderen Befehl")
	}
}

func TestBrueckeFolgelaufRuftLokalMitAppDerBruecke(t *testing.T) {
	b, v, g, l := setup(t)
	l.folgeBis = "2026-12-03T10:10:00Z"
	b.Empfangen(context.Background(), mainFrame, []byte(`{"id":"f1","befehl":"folgelauf","args":{"pin":"demo_pin"}}`))
	m := reply(t, v)
	if string(m["id"]) != `"f1"` || string(m["ok"]) != "true" || string(m["ergebnis"]) != `{"bis":"2026-12-03T10:10:00Z"}` || len(m) != 3 {
		t.Fatal(v.all())
	}
	// Die App kommt aus der Brücke (dem Fenster), nie aus der Seite.
	if l.folgelaufN != 1 || l.folgeApp != "demo" || l.folgePin != "demo_pin" || l.statusN != 0 || l.anhaltenN != 0 || g.lists != 0 || len(g.calls) != 0 {
		t.Fatal("falsche Ziele aufgerufen", l)
	}
}

func TestBrueckeFolgelaufFehlerNurAlsFesterCode(t *testing.T) {
	const spiegel = "pipe weg C:\\geheim"
	for _, tc := range []struct {
		name string
		err  error
		code string
	}{
		{"abgelehnt", ErrAbgelehnt, "abgelehnt"},
		{"nichtErreichbar", ErrNichtErreichbar, "nicht_erreichbar"},
		{"zuViele", ErrZuViele, "zu_viele"},
		{"fremderFehler", errors.New(spiegel), "fehler"},
		{"umhuellt", errors.Join(ErrAbgelehnt, errors.New(spiegel)), "abgelehnt"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, v, _, l := setup(t)
			l.err = tc.err
			b.Empfangen(context.Background(), mainFrame, []byte(`{"id":"1","befehl":"folgelauf","args":{"pin":"demo_pin"}}`))
			m := reply(t, v)
			if string(m["fehler"]) != `"`+tc.code+`"` || string(m["ok"]) != "false" || len(m) != 3 || strings.Contains(v.all(), "geheim") {
				t.Fatal(v.all())
			}
		})
	}
}

func TestBrueckeFolgelaufFormfehlerRuftNichtsAuf(t *testing.T) {
	for _, raw := range []string{
		`{"id":"1","befehl":"folgelauf","args":{}}`,
		`{"id":"1","befehl":"folgelauf","args":{"pin":"a/b"}}`,
		`{"id":"1","befehl":"folgelauf","args":{"pin":"demo","app":"x"}}`,
	} {
		b, v, _, l := setup(t)
		b.Empfangen(context.Background(), mainFrame, []byte(raw))
		m := reply(t, v)
		if string(m["fehler"]) != `"args"` || l.folgelaufN != 0 {
			t.Fatal(raw, v.all(), l.folgelaufN)
		}
	}
}

func TestBrueckeFolgelaufNurVomErstenRahmenDerEigenenApp(t *testing.T) {
	for name, src := range map[string]Source{
		"unterrahmen": {MainFrame: false, URL: mainFrame.URL},
		"fremdeSeite": {MainFrame: true, URL: "https://evil.example/"},
		"andereApp":   {MainFrame: true, URL: "https://app-andere-pc.jnpt.invalid/index.html"},
		"aboutBlank":  {MainFrame: true, URL: "about:blank"},
	} {
		t.Run(name, func(t *testing.T) {
			b, v, _, l := setup(t)
			b.Empfangen(context.Background(), src, []byte(`{"id":"1","befehl":"folgelauf","args":{"pin":"demo_pin"}}`))
			if v.count() != 0 || l.folgelaufN != 0 {
				t.Fatal("unerlaubte Quelle löste eine Freigabe aus")
			}
		})
	}
}

// Die Geste: Vordergrund, Alter der letzten echten Eingabe (höchstens 3 Sekunden, einschließlich) und die Eingabe
// liegt NACH der Aktivierung des App-Fensters (lastInput > activatedAt, SEC-Planreview A3). Das Alter der Eingabe
// muss also streng kleiner sein als die Zeit seit der Aktivierung.
func TestGesteScharf(t *testing.T) {
	var errEingabe = errors.New("GetLastInputInfo")
	const lang = time.Hour // das Fenster ist lange aktiv: die Aktivierung schränkt nicht ein
	for _, tc := range []struct {
		name        string
		vordergrund bool
		alter       time.Duration
		err         error
		seit        time.Duration // Zeit seit der Aktivierung des App-Fensters
		aktiviert   bool          // false: nie eine Aktivierung beobachtet
		scharf      bool
	}{
		{"vordergrund, Eingabe jetzt", true, 0, nil, lang, true, true},
		{"vordergrund, Eingabe vor 1 s", true, time.Second, nil, lang, true, true},
		{"vordergrund, Eingabe genau vor 3 s", true, 3 * time.Second, nil, lang, true, true},
		{"vordergrund, Eingabe vor 3,1 s", true, 3*time.Second + 100*time.Millisecond, nil, lang, true, false},
		{"vordergrund, Eingabe vor 3 s und 1 ns", true, 3*time.Second + 1, nil, lang, true, false},
		{"vordergrund, Eingabe vor einer Stunde", true, time.Hour, nil, 2 * time.Hour, true, false},
		{"vordergrund, negatives Alter", true, -time.Second, nil, lang, true, false},
		{"vordergrund, Eingabezeit nicht lesbar", true, 0, errEingabe, lang, true, false},
		{"hintergrund, Eingabe jetzt", false, 0, nil, lang, true, false},
		{"hintergrund, Eingabe genau vor 3 s", false, 3 * time.Second, nil, lang, true, false},
		{"hintergrund, Eingabe vor 3,1 s", false, 3*time.Second + 100*time.Millisecond, nil, lang, true, false},
		// A3: Die Eingabe muss nach der Aktivierung liegen. Streng: gleichzeitig zählt nicht (der Klick, der das
		// Fenster aktiviert, ist keine Absicht gegenüber dem Knopf).
		{"Eingabe 1 s alt, aktiviert vor 2 s", true, time.Second, nil, 2 * time.Second, true, true},
		{"Eingabe 1 s alt, aktiviert vor 1 s (gleichzeitig)", true, time.Second, nil, time.Second, true, false},
		{"Eingabe 2 s alt, aktiviert vor 1 s (davor)", true, 2 * time.Second, nil, time.Second, true, false},
		{"Eingabe jetzt, gerade aktiviert (gleichzeitig)", true, 0, nil, 0, true, false},
		{"Eingabe jetzt, aktiviert vor 1 ns", true, 0, nil, 1, true, true},
		{"Eingabe 3 s alt, aktiviert vor 3 s und 1 ns", true, 3 * time.Second, nil, 3*time.Second + 1, true, true},
		{"Eingabe 3 s alt, aktiviert vor 3 s", true, 3 * time.Second, nil, 3 * time.Second, true, false},
		{"Aktivierung nie beobachtet", true, 0, nil, lang, false, false},
		{"negative Zeit seit Aktivierung", true, 0, nil, -time.Second, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := Geste{
				Vordergrund:     func() bool { return tc.vordergrund },
				EingabeAlter:    func() (time.Duration, error) { return tc.alter, tc.err },
				SeitAktivierung: func() (time.Duration, bool) { return tc.seit, tc.aktiviert },
			}
			if got := g.Scharf(); got != tc.scharf {
				t.Fatalf("Scharf() = %v, erwartet %v", got, tc.scharf)
			}
		})
	}
}

func TestGesteFehlendeNaehteSindNieScharf(t *testing.T) {
	alter := func() (time.Duration, error) { return 0, nil }
	vorn := func() bool { return true }
	seit := func() (time.Duration, bool) { return time.Hour, true }
	for name, g := range map[string]Geste{
		"leer":                {},
		"ohne Vordergrund":    {EingabeAlter: alter, SeitAktivierung: seit},
		"ohne Eingabealter":   {Vordergrund: vorn, SeitAktivierung: seit},
		"ohne Aktivierung":    {Vordergrund: vorn, EingabeAlter: alter},
		"nur Vordergrund":     {Vordergrund: vorn},
		"nur Eingabealter":    {EingabeAlter: alter},
		"nur SeitAktivierung": {SeitAktivierung: seit},
	} {
		if g.Scharf() {
			t.Errorf("%s: scharf", name)
		}
	}
	// Gegenprobe: alle drei Nähte, alles in Ordnung.
	if !(Geste{Vordergrund: vorn, EingabeAlter: alter, SeitAktivierung: seit}).Scharf() {
		t.Fatal("vollständige Geste nicht scharf")
	}
}

// Der Vordergrund wird zuerst gefragt; ein Fenster im Hintergrund bekommt die Eingabezeit nie zu lesen.
func TestGesteFragtVordergrundZuerst(t *testing.T) {
	asked := false
	g := Geste{
		Vordergrund:     func() bool { return false },
		EingabeAlter:    func() (time.Duration, error) { asked = true; return 0, nil },
		SeitAktivierung: func() (time.Duration, bool) { asked = true; return time.Hour, true },
	}
	if g.Scharf() || asked {
		t.Fatal("Eingabezeit oder Aktivierung trotz Hintergrund gelesen", asked)
	}
}

func TestMaxEingabeAlterIstDreiSekunden(t *testing.T) {
	if MaxEingabeAlter != 3*time.Second {
		t.Fatal(MaxEingabeAlter)
	}
}
