package hauptfenster

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/anmeldung"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/pipe"
)

const (
	testAdresse = "https://januaport.example.com"
	testZahl    = "042917"
	testKennung = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	testCode    = "rueckruf-code-synthetisch"
	testURL     = "https://login.example.com/authorize?x=1"
)

// protokoll hält die Reihenfolge aller Wirkungen nach außen (E8).
type protokoll struct {
	mu  sync.Mutex
	was []string
}

func (p *protokoll) add(s string) { p.mu.Lock(); p.was = append(p.was, s); p.mu.Unlock() }
func (p *protokoll) alle() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.was)
}
func (p *protokoll) leeren() { p.mu.Lock(); p.was = nil; p.mu.Unlock() }
func (p *protokoll) zaehle(s string) int {
	n := 0
	for _, w := range p.alle() {
		if w == s {
			n++
		}
	}
	return n
}

type fakeAnlage struct {
	w        *welt
	adresse  string
	startErr error
}

func (f *fakeAnlage) Start(_ context.Context, a Anfrage) (Start, error) {
	f.w.mu.Lock()
	f.w.anfragen = append(f.w.anfragen, a)
	err := f.w.startErr
	f.w.mu.Unlock()
	f.w.log.add("start")
	if err != nil {
		return Start{}, err
	}
	return Start{URL: testURL, Vergleichszahl: testZahl}, nil
}

func (f *fakeAnlage) Abschluss(_ context.Context, code, verifier string, beiEnde func()) (Zugang, error) {
	f.w.mu.Lock()
	defer f.w.mu.Unlock()
	f.w.codes = append(f.w.codes, [2]string{code, verifier})
	f.w.log.add("abschluss")
	if f.w.abschlussErr != nil {
		return Zugang{}, f.w.abschlussErr
	}
	f.w.beiEnde = beiEnde
	ablauf := f.w.ablauf
	if ablauf.IsZero() {
		ablauf = time.Now().Add(12 * time.Hour)
	}
	s := &fakeSitzung{w: f.w}
	f.w.sitzung = s
	return Zugang{Kennung: testKennung, Anzeigename: "Julia Brandt", Ablauf: ablauf, Sitzung: s}, nil
}

func (f *fakeAnlage) Close() {}

type fakeSitzung struct{ w *welt }

func (s *fakeSitzung) Liste(context.Context) (Liste, error) {
	s.w.mu.Lock()
	defer s.w.mu.Unlock()
	s.w.log.add("liste")
	return s.w.liste, s.w.listeErr
}
func (s *fakeSitzung) Starten(_ context.Context, name string, eingabe json.RawMessage) (Lauf, error) {
	s.w.mu.Lock()
	defer s.w.mu.Unlock()
	s.w.log.add("starten " + name)
	s.w.eingaben = append(s.w.eingaben, string(eingabe))
	if halt := s.w.startenHalt; halt != nil {
		s.w.mu.Unlock()
		<-halt
		s.w.mu.Lock()
	}
	if s.w.startenErr != nil {
		return Lauf{}, s.w.startenErr
	}
	return Lauf{Run: "desktop:d:" + name, Einmalschluessel: "KLICKKLICKKLICKKLICKKLICKK"}, nil
}
func (s *fakeSitzung) Stand(context.Context, string) (Stand, error) {
	s.w.mu.Lock()
	defer s.w.mu.Unlock()
	return s.w.stand, s.w.standErr
}
func (s *fakeSitzung) Abbrechen(_ context.Context, run string) error {
	s.w.log.add("abbrechen " + run)
	return nil
}
func (s *fakeSitzung) Ende(context.Context) error { s.w.log.add("ende"); return nil }
func (s *fakeSitzung) Close()                     {}

type fakeRueck struct {
	w      *welt
	result chan anmeldung.Result
}

func (r *fakeRueck) Port() int                         { return 50123 }
func (r *fakeRueck) Ergebnis() <-chan anmeldung.Result { return r.result }
func (r *fakeRueck) Close()                            { r.w.log.add("ruecksprung zu") }

type fakeApps struct{ w *welt }

func (a fakeApps) Oeffnen(name string, s Sitzung) {
	if s == nil {
		panic("ohne Sitzung")
	}
	a.w.log.add("app " + name)
}
func (a fakeApps) Schliessen(fertig func()) {
	a.w.log.add("apps schliessen")
	go fertig()
}

// welt ist alles außerhalb der Steuerung.
type welt struct {
	t            *testing.T
	log          protokoll
	c            *Steuerung
	mu           sync.Mutex
	gesendet     []pipe.Message
	anfragen     []Anfrage
	codes        [][2]string
	urls         []string
	rueck        *fakeRueck
	sitzung      *fakeSitzung
	beiEnde      func()
	startErr     error
	abschlussErr error
	liste        Liste
	listeErr     error
	startenErr   error
	eingaben     []string
	startenHalt  chan struct{} // solange offen, antwortet ein Start nicht
	stand        Stand
	standErr     error
	ablauf       time.Time
	adressen     []string

	// Zeitpläne und Fernstart (angebot_test.go).
	angebot      *Angebot
	angebotErr   error
	annehmenErr  []error
	angenommen   []annahme
	angebotHalt  chan struct{} // solange offen, antwortet die nächste Abfrage der Angebote nicht
	angebotSteht bool
	abgelehnt    []string
	regler       []string
	reglerStand  Fernstart
	reglerErr    error
	reglerHalt   chan struct{} // solange offen, antwortet ein Setzen nicht
	rueckfragen  []*Rueckfrage
	speicher     map[string]pipe.Zustimmung
	speicherWer  string
}

func neueWelt(t *testing.T, aendern ...func(*Config)) *welt {
	t.Helper()
	w := &welt{t: t, stand: Stand{Status: "running"}}
	cfg := Config{
		Anlage: func(adresse string) (Anlage, error) {
			w.mu.Lock()
			defer w.mu.Unlock()
			w.adressen = append(w.adressen, adresse)
			return &fakeAnlage{w: w, adresse: adresse}, nil
		},
		Ruecksprung: func(context.Context, anmeldung.Flow) (Ruecksprung, error) {
			w.mu.Lock()
			defer w.mu.Unlock()
			w.rueck = &fakeRueck{w: w, result: make(chan anmeldung.Result, 1)}
			return w.rueck, nil
		},
		Browser: func(u string) error {
			w.mu.Lock()
			w.urls = append(w.urls, u)
			w.mu.Unlock()
			w.log.add("browser")
			return nil
		},
		Laeufer: func(m pipe.Message) bool {
			w.mu.Lock()
			w.gesendet = append(w.gesendet, m)
			w.mu.Unlock()
			w.log.add("pipe " + m.Type)
			if strings.HasPrefix(m.Type, "zustimmung_") {
				go w.laeuferSpeicher(m)
			}
			return true
		},
		Apps:         fakeApps{w},
		Wake:         func() {},
		LaeuferFrist: 5 * time.Second,
		StandTakt:    10 * time.Millisecond,
		ListenTakt:   time.Hour,
		AngebotTakt:  10 * time.Millisecond,
		Rueckfrage:   w.zeigeRueckfrage,
	}
	for _, f := range aendern {
		f(&cfg)
	}
	w.c = Neu(cfg)
	t.Cleanup(w.c.Close)
	return w
}

func (w *welt) warte(was string, ok func() bool) {
	w.t.Helper()
	bis := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(bis) {
			w.t.Fatalf("Zeitüberschreitung: %s; Stand %+v; Log %v", was, w.c.Ansicht(), w.log.alle())
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func (w *welt) stand_(s string) {
	w.t.Helper()
	w.warte("Stand "+s, func() bool { return w.c.Ansicht().Stand == s })
}

func (w *welt) pipeAn(typ string) pipe.Message {
	w.t.Helper()
	var got pipe.Message
	w.warte("Pipe "+typ, func() bool {
		w.mu.Lock()
		defer w.mu.Unlock()
		for i := len(w.gesendet) - 1; i >= 0; i-- {
			if w.gesendet[i].Type == typ {
				got = w.gesendet[i]
				return true
			}
		}
		return false
	})
	return got
}

func (w *welt) befehl(v map[string]any) {
	w.t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		w.t.Fatal(err)
	}
	w.c.Befehl(string(b))
}

func wartend(adresse string, fest, frueher bool) pipe.Message {
	return pipe.Message{Type: "zustand", Zustand: "arbeitet", Modus: pipe.ModusWartet, Adresse: adresse, AdresseFest: fest, Frueher: frueher}
}

func persoenlich() pipe.Message {
	return pipe.Message{Type: "zustand", Zustand: "arbeitet", Modus: pipe.ModusPersoenlich, Adresse: testAdresse, Netz: true}
}

// bisBrowser führt vom Stand aus, auf dem der Befehl gilt, bis die Seite auf den Browser wartet.
func (w *welt) bisBrowser(befehl map[string]any) {
	w.t.Helper()
	w.befehl(befehl)
	vor := w.pipeAn("anmeldung_vorbereiten")
	w.c.Nachricht(pipe.Message{Type: "anmeldung_bereit", Pruefwert: strings.Repeat("P", 43), Adresse: vor.Adresse})
	w.stand_("browser")
}

func (w *welt) rueckruf(r anmeldung.Result) {
	w.warte("Rücksprung", func() bool { w.mu.Lock(); defer w.mu.Unlock(); return w.rueck != nil })
	w.mu.Lock()
	ch := w.rueck.result
	w.mu.Unlock()
	ch <- r
}

func (w *welt) anmelden() {
	w.t.Helper()
	w.c.Nachricht(wartend("", false, false))
	w.bisBrowser(map[string]any{"befehl": "anmelden", "adresse": "januaport.example.com"})
	w.rueckruf(anmeldung.Result{Code: testCode})
	w.pipeAn("anmeldung_fertig")
	w.c.Nachricht(persoenlich())
	w.stand_("angemeldet")
}

func knopf(a Ansicht, befehl string) (Knopf, bool) {
	for _, k := range a.Knoepfe {
		if k.Befehl == befehl {
			return k, true
		}
	}
	return Knopf{}, false
}

func TestErsterStand(t *testing.T) {
	for _, c := range []struct {
		name string
		m    pipe.Message
		want string
	}{
		{"neu", wartend("", false, false), "erststart"},
		{"neu mit Vorgabe", wartend(testAdresse, true, false), "erststart"},
		{"am Morgen", wartend(testAdresse, false, true), "abgelaufen"},
		{"am Morgen mit Vorgabe", wartend(testAdresse, true, true), "abgelaufen"},
		{"gekoppelt", pipe.Message{Type: "zustand", Zustand: "arbeitet"}, "gekoppelt"},
		{"Läufer hat noch eine Sitzung", persoenlich(), "abgelaufen"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := neueWelt(t)
			if w.c.Ansicht().Stand != "laden" {
				t.Fatal(w.c.Ansicht().Stand)
			}
			w.c.Nachricht(c.m)
			w.stand_(c.want)
			if !w.c.Bereit() {
				t.Fatal("mit dem ersten Zustand bereit")
			}
			if p := w.c.Persoenlich(); p != (c.want != "gekoppelt") {
				t.Fatal("persönlich", p)
			}
			time.Sleep(20 * time.Millisecond)
			for _, s := range w.log.alle() {
				if strings.HasPrefix(s, "pipe ") {
					t.Fatal("ungefragt an den Läufer", s)
				}
			}
		})
	}
}

func TestAnmeldungGanzerWeg(t *testing.T) {
	w := neueWelt(t)
	w.c.Nachricht(wartend("", false, false))
	a := w.c.Ansicht()
	if a.Bild != "erststart" || a.RoboterLink == "" || a.AdresseFest {
		t.Fatalf("%+v", a)
	}
	w.befehl(map[string]any{"befehl": "anmelden", "adresse": " januaport.example.com/ "})
	vor := w.pipeAn("anmeldung_vorbereiten")
	if vor.Adresse != testAdresse+"/" && vor.Adresse != testAdresse {
		t.Fatal(vor.Adresse)
	}
	pruefwert := strings.Repeat("P", 43)
	w.c.Nachricht(pipe.Message{Type: "anmeldung_bereit", Pruefwert: pruefwert, Adresse: testAdresse})
	w.stand_("browser")
	a = w.c.Ansicht()
	if a.Zahl != testZahl || a.Titel != "Weiter im Browser" {
		t.Fatalf("%+v", a)
	}
	w.mu.Lock()
	anfrage := w.anfragen[0]
	urls, adressen := slices.Clone(w.urls), slices.Clone(w.adressen)
	w.mu.Unlock()
	if adressen[0] != testAdresse || anfrage.Port != 50123 || anfrage.Pruefwert != pruefwert || anfrage.PersonWechseln || !anmeldung.ValidChallenge(anfrage.Challenge) || !anmeldung.ValidState(anfrage.State) {
		t.Fatalf("%+v %v", anfrage, adressen)
	}
	if !slices.Equal(urls, []string{testURL}) {
		t.Fatal(urls)
	}
	w.befehl(map[string]any{"befehl": "browser_erneut"})
	w.warte("zweiter Browser", func() bool { w.mu.Lock(); defer w.mu.Unlock(); return len(w.urls) == 2 })
	w.rueckruf(anmeldung.Result{Code: testCode})
	fertig := w.pipeAn("anmeldung_fertig")
	if fertig.Kennung != testKennung {
		t.Fatal(fertig.Kennung)
	}
	w.mu.Lock()
	code := w.codes[0]
	w.mu.Unlock()
	if code[0] != testCode || !anmeldung.ValidVerifier(code[1]) {
		t.Fatal(code[0])
	}
	// Ein Status dazwischen ändert nichts.
	w.c.Nachricht(wartend("", false, false))
	w.c.Nachricht(persoenlich())
	w.stand_("angemeldet")
	a = w.c.Ansicht()
	if a.Bild != "startseite" || a.Person != "Julia Brandt" || !strings.Contains(a.Seit, "Angemeldet bis ") || !strings.Contains(a.Seit, "Uhr an januaport.example.com") {
		t.Fatalf("%+v", a)
	}
	if w.log.zaehle("ruecksprung zu") != 1 {
		t.Fatal("Rücksprung bleibt offen", w.log.alle())
	}
	// Weder Code noch Prüfwert, Verifier oder State gehen an den Läufer oder die Seite.
	w.mu.Lock()
	gesendet, _ := json.Marshal(w.gesendet)
	w.mu.Unlock()
	ansicht, _ := json.Marshal(w.c.Ansicht())
	for _, geheim := range []string{testCode, code[1], anfrage.State} {
		if strings.Contains(string(gesendet), geheim) || strings.Contains(string(ansicht), geheim) {
			t.Fatal("Geheimnis nach außen")
		}
	}
}

// A13: „Person wechseln“ setzt das Merkmal, die normale Anmeldung nie.
func TestPersonWechselnSetztMerkmal(t *testing.T) {
	for _, c := range []struct {
		befehl string
		want   bool
	}{{"anmelden", false}, {"person_wechseln", true}} {
		w := neueWelt(t)
		w.c.Nachricht(wartend(testAdresse, false, true))
		w.stand_("abgelaufen")
		if _, ok := knopf(w.c.Ansicht(), c.befehl); !ok {
			t.Fatal("Knopf fehlt", c.befehl)
		}
		w.bisBrowser(map[string]any{"befehl": c.befehl})
		w.mu.Lock()
		got := w.anfragen[0].PersonWechseln
		w.mu.Unlock()
		if got != c.want {
			t.Fatal(c.befehl, got)
		}
	}
}

// Nele A1: Wer mit dem falschen Konto im Browser angemeldet ist, kommt bei „nicht freigegeben“ und „gesperrt“ nur mit
// „Person wechseln“ weiter. Überall sonst bleibt der Befehl dort wirkungslos.
func TestPersonWechselnBeiFalschemKonto(t *testing.T) {
	for _, stand := range []string{"kein_zugriff", "platz_gesperrt"} {
		t.Run(stand, func(t *testing.T) {
			w := neueWelt(t)
			w.c.Nachricht(wartend(testAdresse, false, false))
			w.bisBrowser(map[string]any{"befehl": "anmelden", "adresse": testAdresse})
			w.rueckruf(anmeldung.Result{Fehler: stand})
			w.stand_(stand)
			k := w.c.Ansicht().Knoepfe
			if len(k) != 2 || k[0].Befehl != "erneut" || k[1] != (Knopf{Befehl: "person_wechseln", Text: "Person wechseln"}) {
				t.Fatalf("%+v", k)
			}
			w.bisBrowser(map[string]any{"befehl": "person_wechseln"})
			w.mu.Lock()
			defer w.mu.Unlock()
			if len(w.anfragen) != 2 || !w.anfragen[1].PersonWechseln {
				t.Fatalf("Merkmal kommt nicht bei der Anlage an: %+v", w.anfragen)
			}
		})
	}
	w := neueWelt(t)
	w.c.Nachricht(wartend(testAdresse, false, false))
	w.bisBrowser(map[string]any{"befehl": "anmelden", "adresse": testAdresse})
	w.rueckruf(anmeldung.Result{Fehler: "abgebrochen"})
	w.stand_("abgebrochen")
	w.befehl(map[string]any{"befehl": "person_wechseln"})
	if st := w.c.Ansicht().Stand; st != "abgebrochen" {
		t.Fatal("nicht angeboten und doch gewirkt", st)
	}
}

// Nele A2: Auf dem Roboter-Rechner liest sich das Fenster nicht wie ein Fehler und sagt, wo Pause und Apps sind.
func TestRoboterRechnerText(t *testing.T) {
	w := neueWelt(t)
	w.c.Nachricht(pipe.Message{Type: "zustand", Zustand: "arbeitet"})
	w.stand_("gekoppelt")
	a := w.c.Ansicht()
	if a.Titel != "Dieser Rechner ist als Roboter-Rechner eingerichtet" ||
		a.Text != "Er arbeitet ohne Anmeldung. Pause, Anhalten und Apps finden Sie über das JanuaPort-Symbol im Infobereich." ||
		a.Fusszeile != "Sie möchten sich hier mit Ihrem Firmenkonto anmelden? Das geht nur unter einem anderen Windows-Konto. Fragen Sie Ihre IT." {
		t.Fatalf("%q\n%q\n%q", a.Titel, a.Text, a.Fusszeile)
	}
}

// Nele A3: Ohne Verbindung ist „Öffnen“ gesperrt wie „Starten“, auch im Programm und nicht nur im Bild.
func TestOhneVerbindungKeinOeffnen(t *testing.T) {
	w := neueWelt(t)
	w.liste = Liste{Apps: []App{{Name: "kasse"}}, Skripte: []Skript{{Name: "bericht", Hoechstdauer: time.Minute}}}
	w.anmelden()
	w.warte("Liste", func() bool { return len(w.c.Ansicht().Apps) == 1 })
	if w.c.Ansicht().Apps[0].Knopf.Aus {
		t.Fatal("mit Verbindung gesperrt")
	}
	w.mu.Lock()
	w.listeErr = Fehler("unerreichbar")
	w.mu.Unlock()
	w.befehl(map[string]any{"befehl": "erneut"})
	w.warte("ohne Verbindung", func() bool { return w.c.Ansicht().Hinweis != "" && w.c.Ansicht().HinweisKnopf != nil })
	a := w.c.Ansicht()
	if a.Hinweis != "Keine Verbindung zu Ihrer Anlage. Öffnen und Starten geht erst wieder mit Verbindung." || !a.Apps[0].Knopf.Aus || !a.Skripte[0].Knopf.Aus {
		t.Fatalf("%q %+v %+v", a.Hinweis, a.Apps, a.Skripte)
	}
	w.befehl(map[string]any{"befehl": "app_oeffnen", "name": "kasse"})
	if n := w.log.zaehle("app kasse"); n != 0 {
		t.Fatal("ohne Verbindung geöffnet", n)
	}
	w.mu.Lock()
	w.listeErr = nil
	w.mu.Unlock()
	w.befehl(map[string]any{"befehl": "erneut"})
	w.warte("wieder verbunden", func() bool { return !w.c.Ansicht().Apps[0].Knopf.Aus })
	w.befehl(map[string]any{"befehl": "app_oeffnen", "name": "kasse"})
	if n := w.log.zaehle("app kasse"); n != 1 {
		t.Fatal("mit Verbindung nicht geöffnet", n)
	}
}

// Nele A5: Nur ein Ergebnis ist als solches gekennzeichnet; die Seite sagt es einmal an, nie den Sekundenzähler.
func TestErgebnisIstGekennzeichnet(t *testing.T) {
	w := neueWelt(t)
	w.liste = Liste{Skripte: []Skript{{Name: "bericht", Hoechstdauer: time.Minute}}}
	w.anmelden()
	w.warte("Liste", func() bool { return len(w.c.Ansicht().Skripte) == 1 })
	zeile := func() Zeile { return w.c.Ansicht().Skripte[0] }
	if zeile().Ergebnis {
		t.Fatalf("%+v", zeile())
	}
	w.befehl(map[string]any{"befehl": "starten", "name": "bericht"})
	w.warte("läuft", func() bool { return zeile().Knopf.Befehl == "lauf_abbrechen" && !zeile().Knopf.Aus })
	if zeile().Ergebnis {
		t.Fatalf("der Zähler ist kein Ergebnis: %+v", zeile())
	}
	w.mu.Lock()
	w.stand = Stand{Status: "ended", Ende: "ok"}
	w.mu.Unlock()
	w.warte("Ergebnis", func() bool { return zeile().Ergebnis })
	if !strings.HasPrefix(zeile().Info, "Fertig um ") {
		t.Fatalf("%+v", zeile())
	}
}

// Nele, Kleinigkeiten: Die Hinweise nennen JanuaPort beim Namen.
func TestHinweiseNennenJanuaPort(t *testing.T) {
	for zustand, want := range map[string]string{
		"pausiert":   "JanuaPort macht Pause. Beenden Sie die Pause über das Symbol im Infobereich.",
		"angehalten": "JanuaPort ist angehalten. Setzen Sie es über das Symbol im Infobereich fort.",
		"stoerung":   "JanuaPort meldet eine Störung. Bitte wenden Sie sich an Ihre IT.",
	} {
		w := neueWelt(t)
		w.anmelden()
		w.warte("Liste", func() bool { return w.log.zaehle("liste") > 0 && w.c.Ansicht().Hinweis == "" })
		m := persoenlich()
		m.Zustand = zustand
		w.c.Nachricht(m)
		if a := w.c.Ansicht(); a.Hinweis != want || a.HinweisRuhig {
			t.Errorf("%s: %q", zustand, a.Hinweis)
		}
	}
}

// Nele, Kleinigkeiten: „Wird geladen“ ist kein Warnhinweis; die endende Anmeldung an der Zeile schon.
func TestRuhigerHinweisUndWarnung(t *testing.T) {
	w := neueWelt(t)
	w.liste = Liste{Skripte: []Skript{{Name: "lang", Hoechstdauer: 13 * time.Hour}, {Name: "kurz", Hoechstdauer: time.Minute}}}
	w.anmelden()
	w.warte("Skripte", func() bool { return len(w.c.Ansicht().Skripte) == 2 })
	a := w.c.Ansicht()
	if a.HinweisRuhig || !a.Skripte[0].Warnung || a.Skripte[1].Warnung {
		t.Fatalf("%+v", a)
	}
	w = neueWelt(t)
	w.anmelden()
	w.warte("Liste", func() bool { return w.c.Ansicht().Hinweis == "" })
	w.c.mu.Lock()
	w.c.sitz.da, w.c.sitz.offline = false, false
	w.c.mu.Unlock()
	if a := w.c.Ansicht(); a.Hinweis != "Apps und Skripte werden geladen …" || !a.HinweisRuhig {
		t.Fatalf("%q %v", a.Hinweis, a.HinweisRuhig)
	}
}

func TestAdresseWirdVorherGeprueft(t *testing.T) {
	w := neueWelt(t)
	w.c.Nachricht(wartend("", false, false))
	for _, c := range []struct{ eingabe, hinweis string }{
		{"", "Bitte geben Sie die Adresse ein. Sie bekommen sie von Ihrer IT."},
		{"   ", "Bitte geben Sie die Adresse ein. Sie bekommen sie von Ihrer IT."},
		{"HTTP://januaport.example.com", "Diese Adresse ist nicht verschlüsselt. Erlaubt ist nur https://."},
	} {
		w.befehl(map[string]any{"befehl": "anmelden", "adresse": c.eingabe})
		a := w.c.Ansicht()
		if a.Stand != "erststart" || a.AdresseHinweis != c.hinweis || !a.AdresseFehler {
			t.Fatalf("%q %+v", c.eingabe, a)
		}
	}
	if len(w.log.alle()) != 0 {
		t.Fatal(w.log.alle())
	}
	// Eine Vorgabe der IT schlägt jede Eingabe.
	w.c.Nachricht(wartend(testAdresse, true, false))
	w.befehl(map[string]any{"befehl": "anmelden", "adresse": "boese.example.com"})
	if m := w.pipeAn("anmeldung_vorbereiten"); m.Adresse != testAdresse {
		t.Fatal(m.Adresse)
	}
}

func TestAnmeldungBrichtNachFuenfMinutenAb(t *testing.T) {
	w := neueWelt(t, func(c *Config) { c.AnmeldeFrist = 80 * time.Millisecond })
	w.c.Nachricht(wartend("", false, false))
	w.bisBrowser(map[string]any{"befehl": "anmelden", "adresse": testAdresse})
	w.stand_("nicht_abgeschlossen")
	a := w.c.Ansicht()
	if a.Titel != "Die Anmeldung wurde nicht abgeschlossen" || !strings.Contains(a.Text, "Fehlerseite von Microsoft") {
		t.Fatalf("%+v", a)
	}
	if k, ok := knopf(a, "erneut"); !ok || k.Text != "Erneut anmelden" {
		t.Fatalf("%+v", a.Knoepfe)
	}
	w.warte("Rücksprung zu", func() bool { return w.log.zaehle("ruecksprung zu") == 1 })
	if w.log.zaehle("pipe anmeldung_fertig") != 0 {
		t.Fatal("nach Abbruch abgeholt")
	}
	if (Config{}).anmeldeFrist() != 5*time.Minute {
		t.Fatal("Frist")
	}
	w.befehl(map[string]any{"befehl": "erneut"})
	w.warte("zweiter Versuch", func() bool { return w.log.zaehle("pipe anmeldung_vorbereiten") == 2 })
}

func TestAnmeldungAbbrechenUndRueckrufFehler(t *testing.T) {
	w := neueWelt(t)
	w.c.Nachricht(wartend("", false, false))
	w.bisBrowser(map[string]any{"befehl": "anmelden", "adresse": testAdresse})
	w.befehl(map[string]any{"befehl": "abbrechen"})
	w.stand_("erststart")
	w.warte("Rücksprung zu", func() bool { return w.log.zaehle("ruecksprung zu") == 1 })
	for fehler, stand := range map[string]string{"abgebrochen": "abgebrochen", "kein_zugriff": "kein_zugriff", "platz_gesperrt": "platz_gesperrt"} {
		w := neueWelt(t)
		w.c.Nachricht(wartend("", false, false))
		w.bisBrowser(map[string]any{"befehl": "anmelden", "adresse": testAdresse})
		w.rueckruf(anmeldung.Result{Fehler: fehler})
		w.stand_(stand)
		if _, ok := knopf(w.c.Ansicht(), "erneut"); !ok {
			t.Fatal(fehler, "kein erneuter Versuch")
		}
		if w.log.zaehle("abschluss") != 0 {
			t.Fatal(fehler, "Abschluss")
		}
	}
}

func TestAblehnungenDerAnlage(t *testing.T) {
	for _, c := range []struct {
		fehler          Fehler
		stand, titel    string
		knoepfe         []string
		fest, festeOhne bool
	}{
		{fehler: "anmeldung_aus", stand: "aus", titel: "Die Anmeldung am PC ist ausgeschaltet", knoepfe: []string{"erneut", "adresse_aendern"}},
		{fehler: "unerreichbar", stand: "unerreichbar", titel: "Ihre Anlage antwortet nicht", knoepfe: []string{"erneut", "adresse_aendern"}},
		{fehler: "zertifikat", stand: "zertifikat", titel: "Diese Verbindung ist nicht sicher", knoepfe: []string{"erneut", "adresse_aendern"}},
		{fehler: "nicht_unterstuetzt", stand: "nicht_unterstuetzt", titel: "Ihre Anlage unterstützt die Anmeldung am PC noch nicht", knoepfe: []string{"schliessen", "adresse_aendern"}},
		{fehler: "zu_viele", stand: "zu_viele", titel: "Zu viele Versuche", knoepfe: []string{"erneut"}},
		{fehler: "fehler", stand: "fehlgeschlagen", titel: "Die Anmeldung hat nicht geklappt", knoepfe: []string{"erneut"}},
		{fehler: "anmeldung_aus", stand: "aus", titel: "Die Anmeldung am PC ist ausgeschaltet", knoepfe: []string{"erneut"}, fest: true},
		{fehler: "unerreichbar", stand: "unerreichbar", titel: "Ihre Anlage antwortet nicht", knoepfe: []string{"erneut"}, fest: true},
	} {
		w := neueWelt(t)
		w.startErr = c.fehler
		w.c.Nachricht(wartend("", c.fest, false))
		if c.fest {
			w.c.Nachricht(wartend(testAdresse, true, false))
		}
		w.befehl(map[string]any{"befehl": "anmelden", "adresse": testAdresse})
		vor := w.pipeAn("anmeldung_vorbereiten")
		w.c.Nachricht(pipe.Message{Type: "anmeldung_bereit", Pruefwert: strings.Repeat("P", 43), Adresse: vor.Adresse})
		w.stand_(c.stand)
		a := w.c.Ansicht()
		var got []string
		for _, k := range a.Knoepfe {
			got = append(got, k.Befehl)
		}
		if a.Titel != c.titel || !slices.Equal(got, c.knoepfe) {
			t.Errorf("%s: %q %v", c.fehler, a.Titel, got)
		}
		if w.log.zaehle("browser") != 0 {
			t.Error(c.fehler, "Browser geöffnet")
		}
		w.warte("Rücksprung zu", func() bool { return w.log.zaehle("ruecksprung zu") == 1 })
		if c.stand == "aus" && (a.ITText == nil || a.ITText.Text != "Bitte schalten Sie in JanuaPort die Anmeldung am PC mit dem Firmenkonto ein. Unsere Anlage: januaport.example.com") {
			t.Errorf("IT-Text %+v", a.ITText)
		}
		if _, ok := knopf(a, "adresse_aendern"); ok {
			w.befehl(map[string]any{"befehl": "adresse_aendern"})
			if got := w.c.Ansicht(); got.Stand != "erststart" || got.Adresse != "januaport.example.com" {
				t.Errorf("Adresse ändern %+v", got)
			}
		}
	}
}

func TestLaeuferWeistAb(t *testing.T) {
	for code, stand := range map[string]string{"gekoppelt": "gekoppelt", "abgewiesen": "fehlgeschlagen", "stoerung": "fehlgeschlagen"} {
		w := neueWelt(t)
		w.c.Nachricht(wartend("", false, false))
		w.befehl(map[string]any{"befehl": "anmelden", "adresse": testAdresse})
		w.pipeAn("anmeldung_vorbereiten")
		w.c.Nachricht(pipe.Message{Type: "fehler", Code: code})
		w.stand_(stand)
		if w.log.zaehle("start") != 0 {
			t.Fatal(code)
		}
	}
	w := neueWelt(t)
	w.c.Nachricht(wartend("", false, false))
	w.befehl(map[string]any{"befehl": "anmelden", "adresse": testAdresse})
	w.pipeAn("anmeldung_vorbereiten")
	w.c.Nachricht(pipe.Message{Type: "fehler", Code: "adresse"})
	w.stand_("erststart")
	if a := w.c.Ansicht(); !a.AdresseFehler || a.Adresse != "januaport.example.com" {
		t.Fatalf("%+v", a)
	}
	// Der Läufer holt das Token nicht: nichts gestartet, die Sitzung im Kern endet.
	w = neueWelt(t)
	w.c.Nachricht(wartend("", false, false))
	w.bisBrowser(map[string]any{"befehl": "anmelden", "adresse": testAdresse})
	w.rueckruf(anmeldung.Result{Code: testCode})
	w.pipeAn("anmeldung_fertig")
	w.c.Nachricht(pipe.Message{Type: "fehler", Code: "abgewiesen"})
	w.stand_("fehlgeschlagen")
	if a := w.c.Ansicht(); a.Text != "Es wurde nichts gestartet. Bitte versuchen Sie es noch einmal." {
		t.Fatal(a.Text)
	}
	w.warte("Ende", func() bool { return w.log.zaehle("ende") == 1 })
}

func TestLaeuferSchweigt(t *testing.T) {
	w := neueWelt(t, func(c *Config) { c.LaeuferFrist = 50 * time.Millisecond })
	w.c.Nachricht(wartend("", false, false))
	w.befehl(map[string]any{"befehl": "anmelden", "adresse": testAdresse})
	w.stand_("fehlgeschlagen")
}

// E8: laufende Läufe abbrechen, anmeldung/ende, App-Fenster schließen, dann abmelden.
func TestAbmeldenInDerReihenfolgeE8(t *testing.T) {
	w := neueWelt(t)
	w.liste = Liste{Skripte: []Skript{{Name: "abgleich", Hoechstdauer: time.Minute}}}
	w.anmelden()
	w.warte("Liste", func() bool { return len(w.c.Ansicht().Skripte) == 1 })
	w.befehl(map[string]any{"befehl": "starten", "name": "abgleich"})
	w.pipeAn("lauf_abholen")
	w.befehl(map[string]any{"befehl": "abmelden"})
	a := w.c.Ansicht()
	if a.Frage == nil || a.Frage.Titel != "Abmelden?" || a.Frage.Text != "„abgleich“ läuft noch und wird abgebrochen. Danach sind die App-Daten und Ergebnisse von Julia Brandt auf diesem Rechner gelöscht." || a.Frage.Nein.Text != "Angemeldet bleiben" {
		t.Fatalf("%+v", a.Frage)
	}
	w.befehl(map[string]any{"befehl": "nein"})
	if w.c.Ansicht().Frage != nil || w.log.zaehle("ende") != 0 {
		t.Fatal("Nein wirkt")
	}
	w.log.leeren()
	w.befehl(map[string]any{"befehl": "abmelden"})
	w.befehl(map[string]any{"befehl": "ja"})
	w.pipeAn("abmelden")
	var folge []string
	for _, s := range w.log.alle() {
		if strings.HasPrefix(s, "abbrechen ") || s == "ende" || s == "apps schliessen" || s == "pipe abmelden" {
			folge = append(folge, s)
		}
	}
	if !slices.Equal(folge, []string{"abbrechen desktop:d:abgleich", "ende", "apps schliessen", "pipe abmelden"}) {
		t.Fatal(folge)
	}
	w.c.Nachricht(wartend(testAdresse, false, true))
	w.stand_("abgemeldet")
	a = w.c.Ansicht()
	if a.Titel != "Sie sind hier abgemeldet" || a.Text != "Bei Microsoft sind Sie im Browser weiter angemeldet." || !strings.Contains(a.Fusszeile, "eigenes Windows-Konto") {
		t.Fatalf("%+v", a)
	}
	for _, b := range []string{"anmelden", "person_wechseln"} {
		if _, ok := knopf(a, b); !ok {
			t.Fatal("fehlt", b)
		}
	}
	if len(a.Apps)+len(a.Skripte) != 0 || a.Person != "" {
		t.Fatal("Reste der Person", a)
	}
}

func TestPersonWechselnAusDerSitzung(t *testing.T) {
	w := neueWelt(t)
	w.anmelden()
	w.befehl(map[string]any{"befehl": "person_wechseln"})
	a := w.c.Ansicht()
	if a.Frage == nil || a.Frage.Titel != "Person wechseln?" || a.Frage.Text != "Danach sind die App-Daten und Ergebnisse von Julia Brandt auf diesem Rechner gelöscht." {
		t.Fatalf("%+v", a.Frage)
	}
	w.log.leeren()
	w.befehl(map[string]any{"befehl": "ja"})
	w.pipeAn("abmelden")
	w.c.Nachricht(wartend(testAdresse, false, true))
	vor := w.pipeAn("anmeldung_vorbereiten")
	w.c.Nachricht(pipe.Message{Type: "anmeldung_bereit", Pruefwert: strings.Repeat("P", 43), Adresse: vor.Adresse})
	w.stand_("browser")
	w.mu.Lock()
	wechseln := w.anfragen[len(w.anfragen)-1].PersonWechseln
	w.mu.Unlock()
	if !wechseln {
		t.Fatal("Merkmal fehlt")
	}
	folge := w.log.alle()
	if slices.Index(folge, "ende") > slices.Index(folge, "apps schliessen") || slices.Index(folge, "apps schliessen") > slices.Index(folge, "pipe abmelden") || slices.Index(folge, "pipe abmelden") > slices.Index(folge, "pipe anmeldung_vorbereiten") {
		t.Fatal(folge)
	}
}

// Das Ende kommt von außen: 401 im Fenster, Ablauf oder der Läufer. Danach geht nichts mehr mit dem Geheimnis hinaus.
func TestSitzungEndetVonAussen(t *testing.T) {
	for _, weg := range []string{"401", "ablauf", "laeufer"} {
		t.Run(weg, func(t *testing.T) {
			w := neueWelt(t)
			if weg == "ablauf" {
				w.ablauf = time.Now().Add(150 * time.Millisecond)
			}
			w.anmelden()
			w.warte("Liste", func() bool { return w.log.zaehle("liste") > 0 })
			w.log.leeren()
			switch weg {
			case "401":
				w.mu.Lock()
				ende := w.beiEnde
				w.mu.Unlock()
				ende()
			case "laeufer":
				w.c.Nachricht(wartend(testAdresse, false, true))
			}
			w.stand_("abgelaufen")
			a := w.c.Ansicht()
			if a.Titel != "Bitte melden Sie sich neu an" || a.Text != "Ihre Anmeldung ist nicht mehr gültig. Sie gilt höchstens 12 Stunden." {
				t.Fatalf("%+v", a)
			}
			w.warte("aufgeräumt", func() bool { return w.log.zaehle("apps schliessen") == 1 && w.log.zaehle("pipe abmelden") == 1 })
			time.Sleep(30 * time.Millisecond)
			for _, s := range w.log.alle() {
				if s == "ende" || s == "liste" || strings.HasPrefix(s, "abbrechen ") {
					t.Fatal("Aufruf mit beendeter Sitzung", s)
				}
			}
		})
	}
}

// Läuft beim Start des Fensters noch eine Sitzung des Läufers, beendet erst die neue Anmeldung sie.
func TestNeuesFensterWaehrendEinerSitzung(t *testing.T) {
	w := neueWelt(t)
	m := persoenlich()
	m.Beschaeftigt = true
	w.c.Nachricht(m)
	w.stand_("abgelaufen")
	if a := w.c.Ansicht(); !strings.Contains(a.Hinweis, "Ein Skript läuft noch") {
		t.Fatalf("%+v", a)
	}
	w.befehl(map[string]any{"befehl": "anmelden"})
	w.pipeAn("abmelden")
	if w.log.zaehle("pipe anmeldung_vorbereiten") != 0 {
		t.Fatal("während der Sitzung vorbereitet")
	}
	w.c.Nachricht(wartend(testAdresse, false, true))
	w.pipeAn("anmeldung_vorbereiten")
}

// Die Befehlsliste der Seite ist geschlossen.
func TestBefehlsListeGeschlossen(t *testing.T) {
	w := neueWelt(t)
	w.c.Nachricht(wartend("", false, false))
	for _, roh := range []string{
		`{"befehl":"anmelden"`, `{}`, `[]`, `"anmelden"`,
		`{"befehl":"anmelden","adresse":"a.example.com","x":1}`,
		`{"befehl":"anmelden","befehl":"abmelden","adresse":"a.example.com"}`,
		`{"befehl":"ja"}`, `{"befehl":"abmelden"}`, `{"befehl":"starten","name":"abgleich"}`,
		`{"befehl":"app_oeffnen","name":"rechnungen"}`, `{"befehl":"unbekannt"}`,
		`{"befehl":"anmelden","adresse":1}`,
		`{"befehl":"anmelden","adresse":"` + strings.Repeat("a", 4000) + `"}`,
	} {
		w.c.Befehl(roh)
	}
	time.Sleep(20 * time.Millisecond)
	if len(w.log.alle()) != 0 || w.c.Ansicht().Stand != "erststart" {
		t.Fatal(w.log.alle(), w.c.Ansicht().Stand)
	}
}

func TestAusgang(t *testing.T) {
	w := neueWelt(t)
	if len(w.c.Ausgang()) != 1 {
		t.Fatal("erste Ansicht fehlt")
	}
	if len(w.c.Ausgang()) != 0 {
		t.Fatal("unverändert erneut gesendet")
	}
	w.befehl(map[string]any{"befehl": "bereit"})
	out := w.c.Ausgang()
	if len(out) != 1 {
		t.Fatal("bereit sendet nicht")
	}
	var a Ansicht
	if err := json.Unmarshal(out[0], &a); err != nil || a.Typ != "ansicht" || a.Stand != "laden" {
		t.Fatal(string(out[0]), err)
	}
}

// Anwender lesen nie „Client“, „Token“ oder „Pin“, und die Oberfläche siezt.
func TestTexteSiezenUndOhneFachwoerter(t *testing.T) {
	for name, a := range alleAnsichten(t) {
		b, err := json.Marshal(a)
		if err != nil {
			t.Fatal(err)
		}
		var roh map[string]any
		if err := json.Unmarshal(b, &roh); err != nil {
			t.Fatal(err)
		}
		var texte []string
		var sammle func(any)
		sammle = func(v any) {
			switch x := v.(type) {
			case string:
				texte = append(texte, x)
			case []any:
				for _, e := range x {
					sammle(e)
				}
			case map[string]any:
				for k, e := range x {
					if k != "befehl" && k != "stand" && k != "bild" && k != "typ" && k != "name" {
						sammle(e)
					}
				}
			}
		}
		sammle(roh)
		for _, text := range texte {
			for _, wort := range strings.FieldsFunc(text, func(r rune) bool {
				return !('a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || strings.ContainsRune("äöüÄÖÜß", r))
			}) {
				switch strings.ToLower(wort) {
				case "client", "token", "pin", "du", "dein", "deine", "deinem", "deinen", "dich", "dir", "bitten", "läufer":
					t.Errorf("%s: %q in %q", name, wort, text)
				}
			}
		}
	}
}

var errTest = errors.New("test")

func TestKlasse(t *testing.T) {
	if Klasse(nil) != "" || Klasse(errTest) != "fehler" || Klasse(Fehler("belegt")) != "belegt" || Klasse(errors.Join(errTest, Fehler("aus"))) != "aus" {
		t.Fatal("Klasse")
	}
}

// alleAnsichten führt die Steuerung durch jeden Stand und sammelt, was die Seite zeigt.
func alleAnsichten(t *testing.T) map[string]Ansicht {
	t.Helper()
	got := map[string]Ansicht{}
	merke := func(name string, w *welt) { got[name] = w.c.Ansicht() }

	w := neueWelt(t)
	merke("laden", w)
	w.c.Nachricht(wartend("", false, false))
	merke("erststart", w)
	w.befehl(map[string]any{"befehl": "anmelden", "adresse": ""})
	merke("adresse leer", w)
	w.bisBrowser(map[string]any{"befehl": "anmelden", "adresse": testAdresse})
	merke("browser", w)

	for _, f := range []Fehler{"anmeldung_aus", "unerreichbar", "zertifikat", "nicht_unterstuetzt", "zu_viele", "kein_zugriff", "platz_gesperrt", "fehler"} {
		w := neueWelt(t)
		w.startErr = f
		w.c.Nachricht(wartend("", false, false))
		w.befehl(map[string]any{"befehl": "anmelden", "adresse": testAdresse})
		vor := w.pipeAn("anmeldung_vorbereiten")
		w.c.Nachricht(pipe.Message{Type: "anmeldung_bereit", Pruefwert: strings.Repeat("P", 43), Adresse: vor.Adresse})
		w.warte(string(f), func() bool { return w.c.Ansicht().Bild == "meldung" })
		merke(string(f), w)
	}
	w = neueWelt(t, func(c *Config) { c.AnmeldeFrist = 50 * time.Millisecond })
	w.c.Nachricht(wartend("", false, false))
	w.bisBrowser(map[string]any{"befehl": "anmelden", "adresse": testAdresse})
	w.stand_("nicht_abgeschlossen")
	merke("nicht_abgeschlossen", w)

	w = neueWelt(t)
	w.anmelden()
	w.warte("Liste", func() bool { return w.log.zaehle("liste") > 0 })
	merke("leer", w)
	w.befehl(map[string]any{"befehl": "abmelden"})
	merke("frage abmelden", w)
	w.befehl(map[string]any{"befehl": "nein"})
	w.befehl(map[string]any{"befehl": "person_wechseln"})
	merke("frage wechseln", w)
	w.befehl(map[string]any{"befehl": "nein"})
	w.befehl(map[string]any{"befehl": "abmelden"})
	w.befehl(map[string]any{"befehl": "ja"})
	w.pipeAn("abmelden")
	w.c.Nachricht(wartend(testAdresse, false, true))
	w.stand_("abgemeldet")
	merke("abgemeldet", w)

	w = neueWelt(t)
	w.liste = Liste{Apps: []App{{Name: "rechnungen"}}, Skripte: []Skript{{Name: "abgleich", Hoechstdauer: 13 * time.Hour}, {Name: "kurz", Hoechstdauer: time.Minute}}}
	w.anmelden()
	w.warte("Liste", func() bool { return len(w.c.Ansicht().Skripte) == 2 })
	merke("startseite", w)

	// Zeitpläne und Fernstart: Zeile, Einwilligung, Banner, Regler, Rückfrage.
	w = bereit(t, mitPlan(plan()))
	w.einschalten()
	merke("zeile eingeschaltet", w)
	neu := plan()
	neu.Cron, neu.Pruefwert = "0 14 * * 1-5", wertB
	w.mu.Lock()
	w.liste = mitPlan(neu)
	w.mu.Unlock()
	w.befehl(map[string]any{"befehl": "erneut"})
	w.warte("Banner", func() bool { return w.zeile().Plaene[0].Banner != nil })
	merke("banner", w)
	w.befehl(map[string]any{"befehl": "fern_auf"})
	merke("fernstart", w)
	w.befehl(map[string]any{"befehl": "fern_zu"})
	w.setzeAngebot(kiAngebot("R1"))
	f := w.frageAn("R1")
	got["rueckfrage"] = Ansicht{Titel: f.Titel, Text: f.Text, Frage: &Frage{Ja: Knopf{Text: f.Ja}, Nein: Knopf{Text: f.Nein}}}
	w = bereit(t, mitPlan(plan()))
	w.warte("Schalter", func() bool {
		z := w.zeile()
		return len(z.Plaene) == 1 && z.Plaene[0].Schalter != nil && !z.Plaene[0].Schalter.Aus
	})
	w.befehl(map[string]any{"befehl": "automatik", "name": "abgleich/morgens"})
	merke("einwilligung", w)

	w = neueWelt(t)
	w.c.Nachricht(wartend(testAdresse, false, true))
	merke("abgelaufen", w)
	w = neueWelt(t)
	w.c.Nachricht(pipe.Message{Type: "zustand", Zustand: "arbeitet"})
	merke("gekoppelt", w)
	return got
}

// Nach dem Ruhezustand läuft kein Zeitgeber; vor jedem Aufruf zählt die Uhr, nicht erst die Ablehnung der Anlage.
func TestNachAblaufKeinAufrufMehr(t *testing.T) {
	var spaeter atomic.Int64
	w := neueWelt(t, func(c *Config) {
		c.Jetzt = func() time.Time { return time.Now().Add(time.Duration(spaeter.Load())) }
	})
	w.anmelden()
	w.warte("Liste", func() bool { return w.log.zaehle("liste") > 0 })
	w.log.leeren()
	spaeter.Store(int64(13 * time.Hour))
	w.befehl(map[string]any{"befehl": "erneut"})
	w.stand_("abgelaufen")
	if n := w.log.zaehle("liste"); n != 0 {
		t.Fatal("nach Ablauf gefragt", n)
	}
}

// „Neu anmelden“ meldet ohne Rückfrage ab. Deshalb wirkt es nur, wo es angeboten ist.
func TestNeuAnmeldenNurWennAngeboten(t *testing.T) {
	w := neueWelt(t)
	w.liste = Liste{Skripte: []Skript{{Name: "kurz", Hoechstdauer: time.Minute}}}
	w.anmelden()
	w.warte("Liste", func() bool { return len(w.c.Ansicht().Skripte) == 1 })
	w.log.leeren()
	w.befehl(map[string]any{"befehl": "neu_anmelden"})
	time.Sleep(20 * time.Millisecond)
	if w.c.Ansicht().Stand != "angemeldet" || w.log.zaehle("ende") != 0 {
		t.Fatal("ohne Angebot abgemeldet", w.log.alle())
	}
	w = neueWelt(t)
	w.liste = Liste{Skripte: []Skript{{Name: "lang", Hoechstdauer: 13 * time.Hour}}}
	w.anmelden()
	w.warte("Liste", func() bool { return len(w.c.Ansicht().Skripte) == 1 })
	z := w.c.Ansicht().Skripte[0]
	if z.Knopf.Befehl != "neu_anmelden" || !strings.Contains(z.Info, "Ihre Anmeldung endet aber in 11 Stunden") {
		t.Fatalf("%+v", z)
	}
	w.befehl(map[string]any{"befehl": "neu_anmelden"})
	w.pipeAn("abmelden")
	w.c.Nachricht(wartend(testAdresse, false, true))
	w.warte("neu vorbereitet", func() bool { return w.log.zaehle("pipe anmeldung_vorbereiten") == 2 })
}

// F3: Holt jemand das Fenster nach vorn, sagt die Steuerung der Seite, dass kein Knopf den Fokus behalten darf.
func TestVornNimmtDenFokusWeg(t *testing.T) {
	w := neueWelt(t)
	w.c.Ausgang()
	w.c.Vorn()
	out := w.c.Ausgang()
	if len(out) != 1 || string(out[0]) != `{"typ":"vorn"}` {
		t.Fatalf("%q", out)
	}
	if len(w.c.Ausgang()) != 0 {
		t.Fatal("zweimal")
	}
	// Mit neuer Ansicht kommt erst sie, dann das Signal, damit es für die neu gebauten Knöpfe gilt.
	w.c.Nachricht(wartend("", false, false))
	w.c.Vorn()
	out = w.c.Ausgang()
	if len(out) != 2 || !strings.Contains(string(out[0]), `"stand":"erststart"`) || string(out[1]) != `{"typ":"vorn"}` {
		t.Fatalf("%q", out)
	}
	if len(w.log.alle()) != 0 {
		t.Fatal("Vorn löst etwas aus", w.log.alle())
	}
}
