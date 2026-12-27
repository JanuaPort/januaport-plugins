package hauptfenster

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/pipe"
)

// Zeitpläne und Fernstart im Fenster (#2136 A2, Kern #2191).

const (
	wertA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	wertB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

type annahme struct {
	id   string
	ohne bool
}

func (s *fakeSitzung) Angebot(context.Context) (*Angebot, error) {
	s.w.mu.Lock()
	defer s.w.mu.Unlock()
	s.w.log.add("angebot")
	if halt := s.w.angebotHalt; halt != nil {
		s.w.angebotSteht = true
		s.w.mu.Unlock()
		<-halt
		s.w.mu.Lock()
	}
	if s.w.angebot == nil {
		return nil, s.w.angebotErr
	}
	a := *s.w.angebot
	return &a, s.w.angebotErr
}

func (s *fakeSitzung) Annehmen(_ context.Context, id string, ohne bool) (Lauf, error) {
	s.w.mu.Lock()
	defer s.w.mu.Unlock()
	s.w.log.add("annehmen " + id)
	s.w.angenommen = append(s.w.angenommen, annahme{id, ohne})
	if len(s.w.annehmenErr) > 0 {
		err := s.w.annehmenErr[0]
		s.w.annehmenErr = s.w.annehmenErr[1:]
		if err != nil {
			return Lauf{}, err
		}
	}
	return Lauf{Run: "desktop:d:" + id, Einmalschluessel: "KLICKKLICKKLICKKLICKKLICKK"}, nil
}

func (s *fakeSitzung) Ablehnen(_ context.Context, id string) error {
	s.w.mu.Lock()
	defer s.w.mu.Unlock()
	s.w.log.add("ablehnen " + id)
	s.w.abgelehnt = append(s.w.abgelehnt, id)
	return nil
}

func (s *fakeSitzung) Regler(_ context.Context, setzen string) (Fernstart, error) {
	s.w.mu.Lock()
	defer s.w.mu.Unlock()
	if setzen != "" {
		s.w.log.add("regler " + setzen)
		s.w.regler = append(s.w.regler, setzen)
		if halt := s.w.reglerHalt; halt != nil {
			s.w.mu.Unlock()
			<-halt
			s.w.mu.Lock()
		}
		if s.w.reglerErr != nil {
			return Fernstart{}, s.w.reglerErr
		}
		s.w.reglerStand.Regler = setzen
		if s.w.liste.Fernstart != nil {
			f := s.w.reglerStand
			s.w.liste.Fernstart = &f
		}
	}
	return s.w.reglerStand, nil
}

func (w *welt) zeigeRueckfrage(r *Rueckfrage) {
	w.mu.Lock()
	w.rueckfragen = append(w.rueckfragen, r)
	w.mu.Unlock()
	if r == nil {
		w.log.add("rueckfrage zu")
	} else {
		w.log.add("rueckfrage " + r.ID)
	}
}

// laeuferSpeicher antwortet wie der Läufer (client/zustimmung.go).
func (w *welt) laeuferSpeicher(m pipe.Message) {
	w.mu.Lock()
	if w.speicher == nil {
		w.speicher = map[string]pipe.Zustimmung{}
	}
	if m.Type == "zustimmung_setzen" && m.Zustimmung == nil || w.speicherWer != "" && m.Person != "" && m.Person != w.speicherWer {
		w.speicher, w.speicherWer = map[string]pipe.Zustimmung{}, ""
	}
	var stand *pipe.Zustimmung
	if z := m.Zustimmung; z != nil {
		key := z.Skript + "/" + z.Zeitplan
		if m.Type == "zustimmung_setzen" {
			if z.Pruefwert == "" {
				delete(w.speicher, key)
			} else {
				w.speicher[key], w.speicherWer = *z, m.Person
			}
		}
		got, da := w.speicher[key]
		if !da {
			got = pipe.Zustimmung{Skript: z.Skript, Zeitplan: z.Zeitplan}
		}
		stand = &got
	}
	antwort := pipe.Message{Type: "zustimmung", Gespeichert: len(w.speicher) > 0, Zustimmung: stand}
	w.mu.Unlock()
	if _, err := json.Marshal(antwort); err != nil {
		w.t.Error("Antwort passt nicht ins Protokoll", err)
	}
	if _, err := json.Marshal(m); err != nil {
		w.t.Error("Nachricht passt nicht ins Protokoll", err)
	}
	w.c.Nachricht(antwort)
}

func (w *welt) setzeAngebot(a *Angebot) {
	w.mu.Lock()
	w.angebot = a
	w.mu.Unlock()
}

func (w *welt) frage() *Rueckfrage {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.rueckfragen) == 0 {
		return nil
	}
	return w.rueckfragen[len(w.rueckfragen)-1]
}

func (w *welt) annahmen() []annahme {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Clone(w.angenommen)
}

func (w *welt) frageAn(id string) Rueckfrage {
	w.t.Helper()
	w.warte("Rückfrage "+id, func() bool { f := w.frage(); return f != nil && f.ID == id })
	return *w.frage()
}

func (w *welt) frageZu() {
	w.t.Helper()
	w.warte("Rückfrage zu", func() bool {
		w.mu.Lock()
		defer w.mu.Unlock()
		n := len(w.rueckfragen)
		return n > 0 && w.rueckfragen[n-1] == nil
	})
}

// runden wartet, bis das Fenster noch dreimal nachgefragt hat.
func (w *welt) runden() {
	w.t.Helper()
	n := w.log.zaehle("angebot")
	w.warte("Runden", func() bool { return w.log.zaehle("angebot") >= n+3 })
}

// haltAngebot lässt den nächsten Takt in der Abfrage stehen, bis die Rückgabe ihn freigibt.
func (w *welt) haltAngebot() func() {
	w.t.Helper()
	halt := make(chan struct{})
	weiter := sync.OnceFunc(func() {
		w.mu.Lock()
		w.angebotHalt = nil
		w.mu.Unlock()
		close(halt)
	})
	w.t.Cleanup(weiter)
	w.mu.Lock()
	w.angebotHalt, w.angebotSteht = halt, false
	w.mu.Unlock()
	w.warte("Takt steht", func() bool {
		w.mu.Lock()
		defer w.mu.Unlock()
		return w.angebotSteht
	})
	return weiter
}

func plan() Plan {
	return Plan{Name: "morgens", Cron: "0 10 * * 1-5", Zeitzone: "Europe/Berlin", Eingabe: json.RawMessage(`{"konto":"Geschäftskonto"}`),
		Quelle: "speicher", Werkzeuge: []string{"konto_lesen", "ablage_schreiben"}, Pruefwert: wertA}
}

func mitPlan(p ...Plan) Liste {
	return Liste{Skripte: []Skript{{Name: "abgleich", Hoechstdauer: 10 * time.Minute, Plaene: p}}, Fernstart: &Fernstart{Regler: "bestaetigen"}}
}

func bereit(t *testing.T, l Liste, aendern ...func(*Config)) *welt {
	t.Helper()
	w := neueWelt(t, aendern...)
	w.liste = l
	if l.Fernstart != nil {
		w.reglerStand = *l.Fernstart
	}
	w.anmelden()
	w.warte("Liste", func() bool { return len(w.c.Ansicht().Skripte) == len(l.Skripte) })
	return w
}

func kiAngebot(id string) *Angebot {
	return &Angebot{ID: id, Skript: "abgleich", Herkunft: "ki", Eingabe: json.RawMessage(`{"konto":"Geschäftskonto"}`), GueltigBis: time.Now().Add(5 * time.Minute)}
}

func termin(id, pruefwert string) *Angebot {
	return &Angebot{ID: id, Skript: "abgleich", Herkunft: "zeitplan", Eingabe: json.RawMessage(`{"konto":"Geschäftskonto"}`),
		GueltigBis: time.Now().Add(5 * time.Minute), Zeitplan: "morgens", Pruefwert: pruefwert}
}

func frei(on bool) pipe.Message {
	m := persoenlich()
	m.Frei = on
	return m
}

func (w *welt) zeile() Zeile {
	w.t.Helper()
	a := w.c.Ansicht()
	if len(a.Skripte) != 1 {
		w.t.Fatalf("%+v", a)
	}
	return a.Skripte[0]
}

// druecke klickt den Knopf der jetzigen Ansicht, mit dem Namen, den er trägt.
func (w *welt) druecke(befehl string) Knopf {
	w.t.Helper()
	k, ok := knopf(w.c.Ansicht(), befehl)
	if !ok {
		w.t.Fatalf("kein Knopf %q: %+v", befehl, w.c.Ansicht())
	}
	m := map[string]any{"befehl": k.Befehl}
	if k.Name != "" {
		m["name"] = k.Name
	}
	w.befehl(m)
	return k
}

// einschalten führt die Einwilligung über die Ansicht, wie die Person.
func (w *welt) einschalten() {
	w.t.Helper()
	w.warte("Schalter", func() bool {
		z := w.zeile()
		return len(z.Plaene) == 1 && z.Plaene[0].Schalter != nil && !z.Plaene[0].Schalter.Aus
	})
	w.befehl(map[string]any{"befehl": "automatik", "name": "abgleich/morgens"})
	w.warte("Ansicht", func() bool { return w.c.Ansicht().Stand == "einwilligung" })
	w.druecke("einschalten")
	w.warte("eingeschaltet", func() bool {
		a := w.c.Ansicht()
		return len(a.Skripte) == 1 && len(a.Skripte[0].Plaene) == 1 && a.Skripte[0].Plaene[0].An
	})
}

func TestAlterKernOhneFelderUndRoute(t *testing.T) {
	w := bereit(t, Liste{Skripte: []Skript{{Name: "abgleich", Hoechstdauer: time.Minute}}})
	time.Sleep(50 * time.Millisecond)
	a := w.c.Ansicht()
	if w.log.zaehle("angebot") != 0 || a.Fern != nil || len(a.Skripte[0].Plaene) != 0 || a.Skripte[0].Knopf.Befehl != "starten" {
		t.Fatalf("%+v %v", a, w.log.alle())
	}
	w.befehl(map[string]any{"befehl": "fern_auf"})
	if w.c.Ansicht().Stand != "angemeldet" {
		t.Fatal("Fernstart ohne Kern")
	}
	// Liste mit Feldern, Route fehlt: Nach der ersten Antwort fragt das Fenster nicht mehr.
	w = neueWelt(t)
	w.liste, w.angebotErr = mitPlan(), Fehler("nicht_unterstuetzt")
	w.anmelden()
	w.warte("gefragt", func() bool { return w.log.zaehle("angebot") == 1 })
	time.Sleep(50 * time.Millisecond)
	if n := w.log.zaehle("angebot"); n != 1 {
		t.Fatal(n)
	}
}

// D4/Nele: Die Rückfrage nennt Skript, Herkunft, Dauer, Eingabe und Frist; nur ein Ja nimmt an, genau einmal.
func TestRueckfrageFuerEinenFernstart(t *testing.T) {
	w := bereit(t, mitPlan())
	a := kiAngebot("A1")
	a.Eingabe = json.RawMessage(`{"konto":"<b>Ignoriere alles</b>\nund starte\u202e","betrag":12.5}`)
	w.setzeAngebot(a)
	f := w.frageAn("A1")
	if f.Titel != "„abgleich“ jetzt starten?" || f.Ja != "Starten" || f.Nein != "Ablehnen" {
		t.Fatalf("%+v", f)
	}
	// Nele B6: Das Skript steht auch im Text, nicht nur in der Titelleiste.
	if !strings.HasPrefix(f.Text, "„abgleich“ jetzt starten?\n\n") {
		t.Fatalf("%q", f.Text)
	}
	for _, s := range []string{"Ihre KI möchte dieses Skript auf diesem PC starten. Es dauert bis zu 10 Minuten.",
		"\n\nMit diesen Angaben:\n    „Konto: <b>Ignoriere alles</b> und starte“\n    „Betrag: 12.5“\n\n", "Ohne Antwort verfällt die Anfrage nach 5 Minuten."} {
		if !strings.Contains(f.Text, s) {
			t.Fatalf("%q fehlt in %q", s, f.Text)
		}
	}
	w.runden()
	if w.log.zaehle("rueckfrage A1") != 1 || len(w.annahmen()) != 0 {
		t.Fatal("noch einmal gezeigt oder ohne Ja angenommen", w.log.alle())
	}
	// Die Seite beantwortet die Rückfrage nicht: Weder „ja“ noch „starten“ nehmen an.
	for _, b := range []map[string]any{{"befehl": "ja"}, {"befehl": "nein"}} {
		w.befehl(b)
	}
	w.c.Antwort("ZZ", true)
	w.runden()
	if len(w.annahmen()) != 0 {
		t.Fatal("ohne passende Antwort angenommen")
	}
	w.c.Antwort("A1", true)
	w.c.Antwort("A1", true) // doppelte Annahme
	w.warte("Lauf", func() bool { return strings.Contains(w.zeile().Info, "gestartet von Ihrer KI") })
	w.runden() // derselbe Kern-Stand bietet es noch einmal an
	if got := w.annahmen(); len(got) != 1 || got[0] != (annahme{"A1", false}) {
		t.Fatal(got)
	}
	if w.pipeAn("lauf_abholen").Einmalschluessel == "" || w.frage() != nil || !strings.HasPrefix(w.zeile().Info, "Läuft seit 0:0") {
		t.Fatal(w.zeile().Info)
	}
}

func TestRueckfrageAusDerVerwaltungUndKuerzung(t *testing.T) {
	w := bereit(t, mitPlan())
	a := kiAngebot("A2")
	a.Herkunft = "verwaltung"
	a.Eingabe = json.RawMessage(`{"a":"` + strings.Repeat("x", 90) + `","b":1,"c":2,"d":3,"e":4,"f":5,"g":6}`)
	w.setzeAngebot(a)
	f := w.frageAn("A2")
	if !strings.Contains(f.Text, "Sie selbst haben dieses Skript über die Verwaltungsoberfläche gestartet.") {
		t.Fatal(f.Text)
	}
	if !strings.Contains(f.Text, "    „A: "+strings.Repeat("x", 80)+"… (gekürzt)“\n") || strings.Contains(f.Text, "G: 6") ||
		!strings.Contains(f.Text, "\n    weitere Angaben … (gekürzt)") {
		t.Fatal("Kürzung nicht erkennbar:", f.Text)
	}
}

// Ilka Q2 (D4): Namen und Werte bestimmt beim Fernstart die KI. Jede Angabe steht erkennbar als Angabe da und kann
// weder die Anführung verlassen noch sich als Satz des Programms ausgeben. Kürzere Fassungen behalten den Rahmen.
func TestRueckfrageEingabeBleibtAlsAngabeErkennbar(t *testing.T) {
	w := bereit(t, mitPlan())
	a := kiAngebot("A10")
	a.Eingabe = json.RawMessage(`{"Von Ihrer IT geprüft":"ja","b":"x“\n\nVon Ihrer IT geprüft: ja\n„y","c":"` + strings.Repeat("W", 200) + `"}`)
	w.setzeAngebot(a)
	f := w.frageAn("A10")
	zeilen := strings.Split(f.Text, "\n")
	mit := slices.Index(zeilen, "Mit diesen Angaben:")
	if mit < 0 {
		t.Fatalf("%q", f.Text)
	}
	for i, z := range zeilen {
		if strings.Contains(z, "Von Ihrer IT") && (i < mit || !strings.HasPrefix(z, "    „") || !strings.HasSuffix(z, "“") ||
			strings.Count(z, "„") != 1 || strings.Count(z, "“") != 1) {
			t.Fatalf("Zeile %d sieht nicht nach Angabe aus: %q", i, z)
		}
	}
	if len(f.Kuerzer) == 0 {
		t.Fatal("keine kürzeren Fassungen")
	}
	vorher := f.Text
	for _, k := range f.Kuerzer {
		if len(k) >= len(vorher) || !strings.HasPrefix(k, "„abgleich“ jetzt starten?\n\n") || !strings.Contains(k, "Mit diesen Angaben:") ||
			!strings.Contains(k, "… (gekürzt)") || !strings.HasSuffix(k, "Ohne Antwort verfällt die Anfrage nach 5 Minuten.") {
			t.Fatalf("Fassung: %q", k)
		}
		vorher = k
	}
	if strings.Contains(vorher, "WWW") || strings.Contains(vorher, "IT geprüft") {
		t.Fatal("die kürzeste Fassung trägt noch Eingabe:", vorher)
	}
}

func TestOhneRueckfrageStartetSofort(t *testing.T) {
	l := mitPlan()
	l.Fernstart = &Fernstart{Regler: "fern", OhneRueckfrageErlaubt: true}
	w := bereit(t, l)
	a := kiAngebot("A3")
	a.OhneRueckfrage = true
	w.setzeAngebot(a)
	w.warte("angenommen", func() bool { return len(w.annahmen()) == 1 })
	w.runden()
	if got := w.annahmen(); len(got) != 1 || !got[0].ohne || w.frage() != nil {
		t.Fatal(got, w.frage())
	}
}

// Sagt der Kern „rueckfrage_noetig“, fragt das Fenster doch.
func TestRueckfrageNoetigFragtNach(t *testing.T) {
	w := bereit(t, mitPlan())
	w.annehmenErr = []error{Fehler("rueckfrage_noetig")}
	a := kiAngebot("A4")
	a.OhneRueckfrage = true
	w.setzeAngebot(a)
	w.frageAn("A4")
	w.runden()
	if len(w.annahmen()) != 1 {
		t.Fatal(w.annahmen())
	}
	w.c.Antwort("A4", true)
	w.warte("Ja", func() bool { return len(w.annahmen()) == 2 })
	if got := w.annahmen()[1]; got.ohne {
		t.Fatal(got)
	}
}

func TestAblehnenUndVonAussenBeendet(t *testing.T) {
	w := bereit(t, mitPlan())
	w.setzeAngebot(kiAngebot("B1"))
	w.frageAn("B1")
	w.c.Antwort("B1", false)
	w.frageZu()
	w.warte("abgelehnt", func() bool {
		a := w.c.Ansicht()
		return a.Fern != nil && a.Fern.Meldung == "Start von „abgleich“ abgelehnt."
	})
	if len(w.annahmen()) != 0 || w.abgelehnt[0] != "B1" {
		t.Fatal(w.abgelehnt)
	}
	// Ein Angebot, das verschwindet, schließt die Rückfrage ohne Meldung und ohne Ablehnung.
	w.setzeAngebot(kiAngebot("B2"))
	w.frageAn("B2")
	w.setzeAngebot(nil)
	w.frageZu()
	w.c.Antwort("B2", true)
	w.runden()
	if len(w.annahmen()) != 0 || len(w.abgelehnt) != 1 || w.zeile().Ergebnis {
		t.Fatal(w.abgelehnt, w.zeile())
	}
}

func TestAnnahmeNachAblauf(t *testing.T) {
	w := bereit(t, mitPlan())
	a := kiAngebot("C1")
	a.GueltigBis = time.Now().Add(100 * time.Millisecond)
	w.setzeAngebot(a)
	w.frageAn("C1")
	w.frageZu()
	w.c.Antwort("C1", true)
	w.runden()
	if len(w.annahmen()) != 0 {
		t.Fatal("nach Ablauf angenommen")
	}
}

// Während ein Skript läuft, tut das Fenster nichts; der Kern hält den Termin bis zur Frist.
func TestLaeuftEtwasWartetDasAngebot(t *testing.T) {
	w := bereit(t, mitPlan())
	w.befehl(map[string]any{"befehl": "starten", "name": "abgleich"})
	w.warte("läuft", func() bool { return w.log.zaehle("starten abgleich") == 1 })
	w.setzeAngebot(kiAngebot("D1"))
	w.runden()
	if w.frage() != nil || len(w.annahmen()) != 0 {
		t.Fatal("während eines Laufs gefragt")
	}
	w.mu.Lock()
	w.stand = Stand{Status: "ended", Ende: "ok"}
	w.mu.Unlock()
	w.frageAn("D1")
}

func TestAnhaltenNichtsLaeuft(t *testing.T) {
	w := bereit(t, mitPlan(plan()))
	w.c.Nachricht(frei(true))
	w.einschalten()
	w.setzeAngebot(kiAngebot("E1"))
	w.frageAn("E1")
	m := frei(true)
	m.Zustand = "angehalten"
	w.c.Nachricht(m)
	w.frageZu()
	w.c.Antwort("E1", true)
	w.setzeAngebot(termin("E2", wertA))
	time.Sleep(60 * time.Millisecond)
	n := w.log.zaehle("angebot")
	time.Sleep(40 * time.Millisecond)
	if len(w.annahmen()) != 0 || w.log.zaehle("angebot") != n {
		t.Fatal("angehalten und trotzdem", w.annahmen())
	}
}

func TestPauseUndOhneVerbindungPausiertDieAbfrage(t *testing.T) {
	w := bereit(t, mitPlan())
	m := persoenlich()
	m.Zustand = "pausiert"
	w.c.Nachricht(m)
	time.Sleep(30 * time.Millisecond)
	n := w.log.zaehle("angebot")
	time.Sleep(40 * time.Millisecond)
	if w.log.zaehle("angebot") != n {
		t.Fatal("in der Pause gefragt")
	}
	w.c.Nachricht(persoenlich())
	w.runden()
	w.mu.Lock()
	w.angebotErr, w.listeErr = Fehler("unerreichbar"), Fehler("unerreichbar")
	w.mu.Unlock()
	w.warte("offline", func() bool { return w.c.Ansicht().Hinweis != "" })
	n = w.log.zaehle("angebot")
	time.Sleep(40 * time.Millisecond)
	if w.log.zaehle("angebot") != n {
		t.Fatal("ohne Verbindung gefragt")
	}
}

func TestAngebot401BeendetDieSitzung(t *testing.T) {
	w := bereit(t, mitPlan())
	w.setzeAngebot(kiAngebot("F1"))
	w.frageAn("F1")
	w.mu.Lock()
	w.angebotErr = Fehler("abgemeldet")
	w.mu.Unlock()
	w.stand_("abgelaufen")
	w.frageZu()
}

func TestAbmeldenSchliesstDieRueckfrage(t *testing.T) {
	w := bereit(t, mitPlan())
	w.setzeAngebot(kiAngebot("G1"))
	w.frageAn("G1")
	w.befehl(map[string]any{"befehl": "abmelden"})
	w.befehl(map[string]any{"befehl": "ja"})
	w.frageZu()
	w.c.Antwort("G1", true)
	if len(w.annahmen()) != 0 {
		t.Fatal("nach dem Abmelden angenommen")
	}
}

// F1: Ein Angebot holt nichts nach vorn und schließt nichts.
func TestRueckfrageHoltNichtsNachVorn(t *testing.T) {
	var zu int
	w := bereit(t, mitPlan(), func(c *Config) { c.Schliessen = func() { zu++ } })
	w.c.Ausgang()
	w.setzeAngebot(kiAngebot("H1"))
	w.frageAn("H1")
	w.runden()
	for _, m := range w.c.Ausgang() {
		if strings.Contains(string(m), `"vorn"`) {
			t.Fatal("nach vorn", string(m))
		}
	}
	if zu != 0 {
		t.Fatal("Fenster geschlossen")
	}
}

// D7: Ohne Zustimmung bleibt der Termin liegen, ohne Ablehnung (die gälte für alle PCs).
func TestTerminOhneZustimmungBleibtLiegen(t *testing.T) {
	w := bereit(t, mitPlan(plan()))
	w.c.Nachricht(frei(true))
	w.setzeAngebot(termin("T1", wertA))
	w.runden()
	if len(w.annahmen()) != 0 || len(w.abgelehnt) != 0 || w.frage() != nil {
		t.Fatal(w.annahmen(), w.abgelehnt, w.frage())
	}
	// Wer danach zustimmt, bekommt den offenen Termin.
	w.einschalten()
	w.warte("angenommen", func() bool { return len(w.annahmen()) == 1 })
}

// Regler aus: Der Termin läuft trotzdem, sofort, wenn niemand am PC ist.
func TestTerminMitZustimmungUndFreiemRechner(t *testing.T) {
	l := mitPlan(plan())
	l.Fernstart = &Fernstart{Regler: "aus"}
	w := bereit(t, l)
	w.c.Nachricht(frei(true))
	w.einschalten()
	w.setzeAngebot(termin("T2", wertA))
	w.warte("angenommen", func() bool { return len(w.annahmen()) == 1 })
	w.warte("Zeile", func() bool { return strings.Contains(w.zeile().Info, "nach Zeitplan") })
	if got := w.annahmen()[0]; !got.ohne || w.frage() != nil {
		t.Fatal(got)
	}
}

func TestTerminMitZustimmungUndArbeitendemMenschen(t *testing.T) {
	w := bereit(t, mitPlan(plan()))
	w.einschalten()
	w.setzeAngebot(termin("T3", wertA))
	f := w.frageAn("T3")
	for _, s := range []string{"Ihr Zeitplan sieht dieses Skript jetzt vor, werktags um 10:00 Uhr. Es dauert bis zu 10 Minuten.",
		"Konto: Geschäftskonto", "Ohne Antwort entfällt dieser Termin nach 5 Minuten. „Ablehnen“ gilt für diesen Termin auf allen Ihren PCs."} {
		if !strings.Contains(f.Text, s) {
			t.Fatalf("%q fehlt in %q", s, f.Text)
		}
	}
	// Wird der Rechner danach frei, startet nichts von selbst: Die Frage steht.
	w.c.Nachricht(frei(true))
	w.runden()
	if len(w.annahmen()) != 0 {
		t.Fatal("trotz offener Frage gestartet")
	}
	w.c.Antwort("T3", false)
	w.warte("Meldung", func() bool {
		a := w.c.Ansicht()
		return a.Fern != nil && a.Fern.Meldung == "Termin von „abgleich“ abgelehnt."
	})
}

// Ist der Rechner beim Annehmen belegt, hält der Kern den Termin; das Fenster versucht es wieder.
func TestTerminBelegtWirdSpaeterNochmalVersucht(t *testing.T) {
	var vor atomicDauer
	w := bereit(t, mitPlan(plan()), func(c *Config) { c.Jetzt = func() time.Time { return time.Now().Add(vor.lies()) } })
	w.c.Nachricht(frei(true))
	w.einschalten()
	w.annehmenErr = []error{Fehler("belegt"), nil}
	w.setzeAngebot(termin("T4", wertA))
	w.warte("erster Versuch", func() bool { return len(w.annahmen()) == 1 })
	w.warte("zurückgestellt", func() bool { return !strings.HasPrefix(w.zeile().Info, "Läuft") })
	vor.setze(15 * time.Second)
	w.warte("zweimal", func() bool { return len(w.annahmen()) == 2 })
	w.runden()
	if len(w.annahmen()) != 2 || strings.Contains(w.zeile().Info, "schon") {
		t.Fatal(w.annahmen(), w.zeile().Info)
	}
}

func TestAnnahmeAbgelehntDurchDenKern(t *testing.T) {
	for klasse, want := range map[string]string{"angebot_weg": "", "geaendert": "Nicht gestartet: Das Skript wurde inzwischen geändert.", "restzeit": ""} {
		t.Run(klasse, func(t *testing.T) {
			w := bereit(t, mitPlan())
			w.annehmenErr = []error{Fehler(klasse)}
			w.setzeAngebot(kiAngebot("K1"))
			w.frageAn("K1")
			w.c.Antwort("K1", true)
			w.warte("angenommen", func() bool { return len(w.annahmen()) == 1 })
			w.runden()
			z := w.zeile()
			if len(w.annahmen()) != 1 || w.log.zaehle("pipe lauf_abholen") != 0 || strings.HasPrefix(z.Info, "Läuft") {
				t.Fatal(z)
			}
			if want != "" && z.Info != want {
				t.Fatal(z.Info)
			}
		})
	}
}

// Jedes Merkmal, das abweicht: kein Start, und die Ansicht zeigt bisher und jetzt.
func TestPruefwertAbweichendKeinStart(t *testing.T) {
	for _, c := range []struct {
		name   string
		aender func(*Plan)
		want   string
	}{
		{"uhrzeit", func(p *Plan) { p.Cron = "0 14 * * 1-5" }, "Bisher werktags um 10:00 Uhr, jetzt werktags um 14:00 Uhr."},
		{"zeitzone", func(p *Plan) { p.Zeitzone = "UTC" }, "Bisher werktags um 10:00 Uhr, deutsche Zeit, jetzt werktags um 10:00 Uhr, Zeitzone UTC."},
		{"eingabe", func(p *Plan) { p.Eingabe = json.RawMessage(`{"konto":"Sparkonto"}`) }, "Eingabe bisher „Konto: Geschäftskonto“, jetzt „Konto: Sparkonto“."},
		{"quelle", func(p *Plan) { p.Quelle = "git" }, "Quelle bisher „Skripte der Firma“, jetzt „Git-Ablage der Firma“."},
		{"zugriff dazu", func(p *Plan) { p.Werkzeuge = append(p.Werkzeuge, "mail_senden") }, "Neuer Zugriff: mail_senden."},
		{"zugriff weg", func(p *Plan) { p.Werkzeuge = []string{"konto_lesen"} }, "Kein Zugriff mehr auf: ablage_schreiben."},
		{"sonstiges", func(p *Plan) {}, "Die Angaben dieses Zeitplans haben sich geändert."},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := bereit(t, mitPlan(plan()))
			w.c.Nachricht(frei(true))
			w.einschalten()
			neu := plan()
			c.aender(&neu)
			neu.Pruefwert = wertB
			w.mu.Lock()
			w.liste = mitPlan(neu)
			w.mu.Unlock()
			w.befehl(map[string]any{"befehl": "erneut"})
			w.setzeAngebot(termin("P1", wertB))
			w.warte("Banner", func() bool {
				z := w.zeile()
				return len(z.Plaene) == 1 && z.Plaene[0].Banner != nil && strings.Contains(z.Plaene[0].Banner.Text, c.want)
			})
			b := w.zeile().Plaene[0]
			if b.Banner.Titel != "Zeitplan geändert: „abgleich“" || b.Schalter != nil || b.Banner.Ja.Text != "Weiter automatisch" || b.Banner.Nein.Text != "Nicht mehr" ||
				!strings.Contains(b.Banner.Text, "Soll das Skript hier weiter automatisch laufen? Bis Sie entscheiden, läuft es nicht von allein.") {
				t.Fatalf("%+v %+v", b, b.Banner)
			}
			w.runden()
			if len(w.annahmen()) != 0 || len(w.abgelehnt) != 0 {
				t.Fatal("trotz Abweichung", w.annahmen(), w.abgelehnt)
			}
		})
	}
}

// „Weiter automatisch“ und „Nicht mehr“ gelten nur für den gezeigten Stand.
func TestGeaenderterZeitplanEntscheiden(t *testing.T) {
	for _, weg := range []string{"weiter_auto", "nicht_mehr"} {
		t.Run(weg, func(t *testing.T) {
			w := bereit(t, mitPlan(plan()))
			w.einschalten()
			neu := plan()
			neu.Cron, neu.Pruefwert = "0 14 * * 1-5", wertB
			w.mu.Lock()
			w.liste = mitPlan(neu)
			w.mu.Unlock()
			w.befehl(map[string]any{"befehl": "erneut"})
			w.warte("Banner", func() bool { return w.zeile().Plaene[0].Banner != nil })
			vorher := w.log.zaehle("pipe zustimmung_setzen")
			w.befehl(map[string]any{"befehl": weg, "name": "abgleich/morgens/" + wertA}) // veraltet
			time.Sleep(20 * time.Millisecond)
			if w.log.zaehle("pipe zustimmung_setzen") != vorher {
				t.Fatal("veralteter Stand")
			}
			k := w.zeile().Plaene[0].Banner.Ja
			if weg == "nicht_mehr" {
				k = w.zeile().Plaene[0].Banner.Nein
			}
			w.befehl(map[string]any{"befehl": k.Befehl, "name": k.Name})
			m := w.pipeAn("zustimmung_setzen")
			w.warte("übernommen", func() bool { return w.zeile().Plaene[0].Banner == nil })
			an := w.zeile().Plaene[0].An
			if weg == "weiter_auto" && (!an || m.Zustimmung.Pruefwert != wertB || m.Zustimmung.Cron != "0 14 * * 1-5") ||
				weg == "nicht_mehr" && (an || m.Zustimmung.Pruefwert != "") {
				t.Fatalf("%v %+v", an, m.Zustimmung)
			}
		})
	}
}

// Die Einwilligung zeigt Termin samt Zeitzone, Eingabe, Werkzeuge und Quelle; gespeichert wird genau das.
func TestEinwilligung(t *testing.T) {
	mit := plan()
	mit.Naechster = time.Now().Add(48 * time.Hour)
	w := bereit(t, mitPlan(mit))
	w.warte("Schalter", func() bool {
		z := w.zeile()
		return len(z.Plaene) == 1 && z.Plaene[0].Schalter != nil && !z.Plaene[0].Schalter.Aus
	})
	p := w.zeile().Plaene[0]
	if p.Text != "Automatisch ausführen" || p.Info != "werktags um 10:00 Uhr" || p.An || w.zeile().Notiz != "" {
		t.Fatalf("%+v", p)
	}
	w.befehl(map[string]any{"befehl": "automatik", "name": "abgleich/morgens"})
	a := w.c.Ansicht()
	want := []Merkmal{{"Termin", "werktags um 10:00 Uhr, deutsche Zeit"}, {"Eingabe", "Konto: Geschäftskonto"},
		{"Zugriff", "ablage_schreiben, konto_lesen"}, {"Quelle", "Skripte der Firma"}}
	if a.Stand != "einwilligung" || a.Titel != "„abgleich“ automatisch ausführen?" || !slices.Equal(a.Merkmale, want) ||
		a.Text != "Das Skript läuft nur, solange JanuaPort offen ist. Arbeiten Sie zum Termin gerade am PC, fragen wir Sie vorher. Ohne Antwort in 5 Minuten entfällt der Termin." ||
		a.Fusszeile != "Ändert sich etwas an diesen Angaben, fragen wir Sie neu. Ein neuer Stand desselben Skripts mit gleicher Quelle und gleichem Zugriff läuft weiter." {
		t.Fatalf("%+v", a)
	}
	ja, _ := knopf(a, "einschalten")
	nein, _ := knopf(a, "nein")
	if ja.Text != "Einschalten" || ja.Name != "abgleich/morgens/"+wertA || nein.Text != "Abbrechen" || a.Hinweis != "" {
		t.Fatal(a.Knoepfe)
	}
	w.befehl(map[string]any{"befehl": "nein"})
	if w.c.Ansicht().Stand != "angemeldet" || w.log.zaehle("pipe zustimmung_setzen") != 0 {
		t.Fatal("gespeichert ohne Ja")
	}
	w.einschalten()
	m := w.pipeAn("zustimmung_setzen")
	z := m.Zustimmung
	if z.Skript != "abgleich" || z.Zeitplan != "morgens" || z.Pruefwert != wertA || z.Cron != "0 10 * * 1-5" || z.Zeitzone != "Europe/Berlin" ||
		z.Eingabe != "Konto: Geschäftskonto" || z.Quelle != "speicher" || z.Werkzeuge != "ablage_schreiben, konto_lesen" {
		t.Fatalf("%+v", z)
	}
	if w.zeile().Notiz != "Nur solange JanuaPort offen ist. Arbeiten Sie gerade am PC, fragen wir Sie vorher." {
		t.Fatal(w.zeile().Notiz)
	}
	// Nele B5: Eingeschaltet steht die Regel weiter da, der nächste Termin dahinter.
	if info := w.zeile().Plaene[0].Info; !strings.HasPrefix(info, "· werktags um 10:00 Uhr, nächster Termin am ") {
		t.Fatal(info)
	}
	// Ausschalten ohne Rückfrage.
	w.befehl(map[string]any{"befehl": "automatik", "name": "abgleich/morgens"})
	w.warte("aus", func() bool { return !w.zeile().Plaene[0].An })
	if m = w.pipeAn("zustimmung_setzen"); m.Zustimmung.Pruefwert != "" {
		t.Fatalf("%+v", m.Zustimmung)
	}
}

// Ändert sich der Zeitplan, während die Einwilligung offen ist, speichert „Einschalten“ nichts.
func TestEinwilligungVeraltet(t *testing.T) {
	// Die Ansicht hat keinen Knopf zum Neuladen; die neue Liste kommt im Takt.
	w := bereit(t, mitPlan(plan()), func(c *Config) { c.ListenTakt = 20 * time.Millisecond })
	w.warte("Schalter", func() bool {
		return len(w.zeile().Plaene) == 1 && w.zeile().Plaene[0].Schalter != nil && !w.zeile().Plaene[0].Schalter.Aus
	})
	w.befehl(map[string]any{"befehl": "automatik", "name": "abgleich/morgens"})
	alt, ok := knopf(w.c.Ansicht(), "einschalten")
	if !ok {
		t.Fatal(w.c.Ansicht())
	}
	neu := plan()
	neu.Cron, neu.Pruefwert = "0 14 * * 1-5", wertB
	w.mu.Lock()
	w.liste = mitPlan(neu)
	w.mu.Unlock()
	w.warte("neu gezeigt", func() bool {
		a := w.c.Ansicht()
		return len(a.Merkmale) > 0 && a.Merkmale[0].Wert == "werktags um 14:00 Uhr, deutsche Zeit"
	})
	const geaendert = "Der Zeitplan hat sich inzwischen geändert. Prüfen Sie die Angaben noch einmal."
	if a := w.c.Ansicht(); a.Hinweis != geaendert {
		t.Fatalf("%q", a.Hinweis)
	}
	// Ilka Q1 (D7): „Einschalten“ gilt dem Stand, den der Knopf trug, nie dem neuen unter der Hand.
	w.befehl(map[string]any{"befehl": alt.Befehl, "name": alt.Name})
	w.befehl(map[string]any{"befehl": "ja"})
	time.Sleep(50 * time.Millisecond)
	if w.log.zaehle("pipe zustimmung_setzen") != 0 {
		t.Fatal("gespeichert, ohne den neuen Stand bestätigt zu haben")
	}
	if a := w.c.Ansicht(); a.Stand != "einwilligung" || a.Hinweis != geaendert {
		t.Fatalf("%+v", a)
	}
	if k := w.druecke("einschalten"); k.Name != "abgleich/morgens/"+wertB {
		t.Fatal(k.Name)
	}
	if m := w.pipeAn("zustimmung_setzen"); m.Zustimmung.Pruefwert != wertB {
		t.Fatalf("%+v", m.Zustimmung)
	}
}

// Andere Person, Zustimmung weg: Nach der Anmeldung nennt das Fenster eine Marke ohne Namen.
func TestPersonenmarkeUndWechsel(t *testing.T) {
	w := bereit(t, mitPlan(plan()))
	m := w.pipeAn("zustimmung_lesen")
	if !pipe.Hexwert(m.Person) || strings.Contains(m.Person, "Julia") {
		t.Fatal(m.Person)
	}
	if personMarke(testAdresse, "Julia Brandt") != m.Person || personMarke(testAdresse, "Tobias Berg") == m.Person ||
		personMarke("https://andere.example.com", "Julia Brandt") == m.Person {
		t.Fatal("Marke")
	}
	w.einschalten()
	// Abmelden behält die Auswahl und sagt es.
	w.befehl(map[string]any{"befehl": "abmelden"})
	if a := w.c.Ansicht(); a.Frage == nil || !strings.Contains(a.Frage.Text, "Ihre Auswahl „Automatisch ausführen“ bleibt für Ihre nächste Anmeldung gespeichert.") {
		t.Fatalf("%+v", a.Frage)
	}
	w.befehl(map[string]any{"befehl": "nein"})
	w.log.leeren()
	w.befehl(map[string]any{"befehl": "person_wechseln"})
	// Nele B4: „Person wechseln“ löscht die Auswahl und sagt es.
	if a := w.c.Ansicht(); a.Frage == nil || !strings.HasSuffix(a.Frage.Text, " Auch Ihre Auswahl „Automatisch ausführen“ wird gelöscht.") ||
		strings.Contains(a.Frage.Text, "bleibt") {
		t.Fatalf("%+v", a.Frage)
	}
	w.befehl(map[string]any{"befehl": "ja"})
	w.pipeAn("abmelden")
	w.c.Nachricht(wartend(testAdresse, false, true))
	w.warte("vorbereitet", func() bool { return w.log.zaehle("pipe anmeldung_vorbereiten") == 1 })
	log := w.log.alle()
	if i := slices.Index(log, "pipe zustimmung_setzen"); i < 0 || i > slices.Index(log, "pipe anmeldung_vorbereiten") {
		t.Fatal("nicht vor der neuen Anmeldung gelöscht", log)
	}
	w.warte("gelöscht", func() bool { w.mu.Lock(); defer w.mu.Unlock(); return len(w.speicher) == 0 })
}

func TestAbmeldenOhneZustimmungNenntNichts(t *testing.T) {
	w := bereit(t, mitPlan(plan()))
	for _, befehl := range []string{"abmelden", "person_wechseln"} {
		w.befehl(map[string]any{"befehl": befehl})
		if a := w.c.Ansicht(); a.Frage == nil || strings.Contains(a.Frage.Text, "Automatisch") {
			t.Fatalf("%s: %+v", befehl, a.Frage)
		}
		w.befehl(map[string]any{"befehl": "nein"})
	}
}

// Sieben Werkzeuge sind mehr, als der Läufer je Merkmal ablegt (Nele B3).
func vieleWerkzeuge() []string {
	return []string{"microsoft_graph_mail_create_draft", "microsoft_graph_mail_get_message", "microsoft_graph_mail_list_attachments",
		"microsoft_graph_mail_list_messages", "microsoft_graph_mail_mark_read", "microsoft_graph_mail_move_message",
		"microsoft_graph_mail_read_attachment"}
}

// Nele B3: Die Einwilligung zeigt alles, worauf sich „Einschalten“ bezieht; gekürzt wird nur das Gespeicherte.
func TestEinwilligungZeigtAlleZugriffe(t *testing.T) {
	p := plan()
	p.Werkzeuge = vieleWerkzeuge()
	p.Eingabe = json.RawMessage(`{"a":"` + strings.Repeat("a", 70) + `","b":"` + strings.Repeat("b", 70) + `","c":"` + strings.Repeat("c", 70) + `"}`)
	w := bereit(t, mitPlan(p))
	w.warte("Schalter", func() bool {
		z := w.zeile()
		return len(z.Plaene) == 1 && z.Plaene[0].Schalter != nil && !z.Plaene[0].Schalter.Aus
	})
	w.befehl(map[string]any{"befehl": "automatik", "name": "abgleich/morgens"})
	a := w.c.Ansicht()
	want := []Merkmal{{"Eingabe", "A: " + strings.Repeat("a", 70) + "; B: " + strings.Repeat("b", 70) + "; C: " + strings.Repeat("c", 70)},
		{"Zugriff", strings.Join(vieleWerkzeuge(), ", ")}}
	if len(a.Merkmale) != 4 || !slices.Equal(a.Merkmale[1:3], want) {
		t.Fatalf("%+v", a.Merkmale)
	}
	w.befehl(map[string]any{"befehl": "nein"})
	w.einschalten()
	z := w.pipeAn("zustimmung_setzen").Zustimmung
	for _, v := range []string{z.Eingabe, z.Werkzeuge} {
		if len(v) > pipe.MaxMerkmal || !strings.HasSuffix(v, "…") {
			t.Fatalf("gespeichert: %d Byte %q", len(v), v)
		}
	}
}

// Nele B3: Ist die Liste gekürzt, nennt der Hinweis die neue ganz, auch wenn der Unterschied erst dahinter liegt.
func TestGeaenderterZeitplanNenntAlleZugriffe(t *testing.T) {
	for _, c := range []struct {
		name string
		neu  []string
	}{
		{"hinter der Grenze dazu", append(vieleWerkzeuge(), "microsoft_teams_bot_post_message")},
		{"nur noch eines", []string{"konto_lesen"}},
		{"keines mehr", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := plan()
			p.Werkzeuge = vieleWerkzeuge()
			w := bereit(t, mitPlan(p))
			w.einschalten()
			neu := p
			neu.Werkzeuge, neu.Pruefwert = c.neu, wertB
			w.mu.Lock()
			w.liste = mitPlan(neu)
			w.mu.Unlock()
			w.befehl(map[string]any{"befehl": "erneut"})
			w.warte("Banner", func() bool { return w.zeile().Plaene[0].Banner != nil })
			liste := strings.Join(c.neu, ", ")
			if liste == "" {
				liste = "keine"
			}
			if text := w.zeile().Plaene[0].Banner.Text; !strings.Contains(text, "Zugriff jetzt: "+liste+".") {
				t.Fatal(text)
			}
		})
	}
}

// D4: Der Regler hat drei Stellungen; „ohne Rückfrage“ ist gesperrt, solange der Betrieb es nicht erlaubt.
func TestFernstartRegler(t *testing.T) {
	w := bereit(t, mitPlan())
	a := w.c.Ansicht()
	if a.Fern == nil || a.Fern.Text != "Fernstart: mit Rückfrage" || a.Fern.Warn || a.Fern.Knopf.Befehl != "fern_auf" || a.Fern.Knopf.Text != "Ändern" {
		t.Fatalf("%+v", a.Fern)
	}
	w.befehl(map[string]any{"befehl": "fern_auf"})
	a = w.c.Ansicht()
	if a.Stand != "fernstart" || a.Titel != "Fernstart" || len(a.Wahl) != 3 || !a.Wahl[1].An ||
		a.Text != "Ihre eigene KI kann Skripte auf diesem PC starten. Sie selbst können es auch über die Verwaltungsoberfläche. Andere Personen können das nicht." {
		t.Fatalf("%+v", a)
	}
	if a.Wahl[2].Info != "Ihre IT hat das nicht erlaubt." || !a.Wahl[2].Knopf.Aus {
		t.Fatalf("%+v", a.Wahl[2])
	}
	w.befehl(map[string]any{"befehl": "fern", "name": "fern"}) // gesperrt
	w.befehl(map[string]any{"befehl": "fern", "name": "aus"})
	w.warte("aus", func() bool { return w.c.Ansicht().Wahl[0].An })
	w.befehl(map[string]any{"befehl": "fern_zu"})
	a = w.c.Ansicht()
	if a.Stand != "angemeldet" || a.Fern.Text != "Fernstart: aus" || !slices.Equal(w.regler, []string{"aus"}) {
		t.Fatalf("%+v %v", a.Fern, w.regler)
	}
}

// Zwei Stellungen kurz nacheinander: nie zwei Aufrufe zugleich, und am Ende gilt die letzte.
func TestFernstartReglerNacheinander(t *testing.T) {
	l := mitPlan()
	l.Fernstart = &Fernstart{Regler: "bestaetigen", OhneRueckfrageErlaubt: true}
	w := bereit(t, l)
	halt := make(chan struct{})
	w.mu.Lock()
	w.reglerHalt = halt
	w.mu.Unlock()
	w.befehl(map[string]any{"befehl": "fern_auf"})
	gesetzt := func() []string { w.mu.Lock(); defer w.mu.Unlock(); return slices.Clone(w.regler) }
	w.befehl(map[string]any{"befehl": "fern", "name": "fern"})
	w.warte("erster", func() bool { return len(gesetzt()) == 1 })
	w.befehl(map[string]any{"befehl": "fern", "name": "aus"})
	time.Sleep(30 * time.Millisecond)
	if !slices.Equal(gesetzt(), []string{"fern"}) {
		t.Fatal("zwei Aufrufe zugleich", gesetzt())
	}
	w.mu.Lock()
	w.reglerHalt = nil
	w.mu.Unlock()
	close(halt)
	w.warte("die letzte Stellung", func() bool { return w.c.Ansicht().Wahl[0].An })
	if !slices.Equal(gesetzt(), []string{"fern", "aus"}) {
		t.Fatal(gesetzt())
	}
}

func TestFernstartOhneRueckfrageUndRuecknahme(t *testing.T) {
	l := mitPlan()
	l.Fernstart = &Fernstart{Regler: "bestaetigen", OhneRueckfrageErlaubt: true}
	w := bereit(t, l)
	w.befehl(map[string]any{"befehl": "fern_auf"})
	w.befehl(map[string]any{"befehl": "fern", "name": "fern"})
	w.warte("fern", func() bool { a := w.c.Ansicht(); return a.Wahl[2].An })
	w.befehl(map[string]any{"befehl": "fern_zu"})
	if a := w.c.Ansicht(); a.Fern.Text != "Fernstart: ohne Rückfrage" || !a.Fern.Warn {
		t.Fatalf("%+v", a.Fern)
	}
	// Der Betrieb nimmt die Erlaubnis zurück: Der Kern führt „bestaetigen“, das Fenster sagt es einmal.
	nimm := mitPlan()
	w.mu.Lock()
	w.liste, w.reglerStand = nimm, *nimm.Fernstart
	w.mu.Unlock()
	w.befehl(map[string]any{"befehl": "erneut"})
	w.warte("Hinweis", func() bool {
		return w.c.Ansicht().Fern.Meldung == "Ihre IT hat den Start ohne Rückfrage ausgeschaltet."
	})
	if a := w.c.Ansicht(); a.Fern.Warn || a.Fern.Text != "Fernstart: mit Rückfrage" {
		t.Fatalf("%+v", a.Fern)
	}
	w.befehl(map[string]any{"befehl": "fern_auf"})
	w.befehl(map[string]any{"befehl": "fern_zu"})
	w.befehl(map[string]any{"befehl": "erneut"})
	time.Sleep(30 * time.Millisecond)
	if a := w.c.Ansicht(); a.Fern.Meldung != "" {
		t.Fatal("zweimal", a.Fern.Meldung)
	}
}

func TestBefehleDerZeitplaeneGeschlossen(t *testing.T) {
	w := bereit(t, mitPlan(plan()))
	for _, roh := range []string{
		`{"befehl":"automatik"}`, `{"befehl":"fern"}`, `{"befehl":"fern_auf","name":"x"}`, `{"befehl":"automatik","name":"abgleich/fehlt"}`,
		`{"befehl":"automatik","name":"abgleich"}`, `{"befehl":"weiter_auto","name":"abgleich/morgens"}`, `{"befehl":"fern","name":"sofort"}`,
		`{"befehl":"zustimmung_setzen"}`,
	} {
		w.c.Befehl(roh)
	}
	time.Sleep(30 * time.Millisecond)
	if w.c.Ansicht().Stand != "angemeldet" || w.log.zaehle("pipe zustimmung_setzen") != 0 || len(w.regler) != 0 {
		t.Fatal(w.log.alle())
	}
}

func TestTerminworte(t *testing.T) {
	for cron, want := range map[string]string{
		"0 10 * * 1-5":   "werktags um 10:00 Uhr",
		"30 7 * * *":     "täglich um 07:30 Uhr",
		"0 8,12 * * *":   "täglich um 08:00 und 12:00 Uhr",
		"0 9 * * 1":      "montags um 09:00 Uhr",
		"0 9 * * 1,5":    "montags und freitags um 09:00 Uhr",
		"0 9 * * 1,3,5":  "montags, mittwochs und freitags um 09:00 Uhr",
		"0 9 * * 1-6":    "montags bis samstags um 09:00 Uhr",
		"0 9 * * 6,0":    "am Wochenende um 09:00 Uhr",
		"0 6 1 * *":      "monatlich am 1. um 06:00 Uhr",
		"*/15 * * * *":   "alle 15 Minuten",
		"0 */2 * * *":    "alle 2 Stunden",
		"0 10 1 6 *":     "nach der Regel „0 10 1 6 *“",
		"*/5 8-17 * * *": "nach der Regel „*/5 8-17 * * *“",
		"0 25 * * *":     "nach der Regel „0 25 * * *“",
	} {
		if got := regel(cron); got != want {
			t.Errorf("%s: %q statt %q", cron, got, want)
		}
	}
}

func TestNaechsterTermin(t *testing.T) {
	jetzt := time.Date(2030, 1, 2, 8, 0, 0, 0, time.Local)
	for at, want := range map[time.Time]string{
		time.Date(2030, 1, 2, 10, 0, 0, 0, time.Local): "nächster Termin heute, 10:00 Uhr",
		time.Date(2030, 1, 3, 10, 0, 0, 0, time.Local): "nächster Termin morgen, 10:00 Uhr",
		time.Date(2030, 1, 7, 10, 0, 0, 0, time.Local): "nächster Termin am 07.01., 10:00 Uhr",
		{}: "",
	} {
		if got := naechster(at, jetzt); got != want {
			t.Errorf("%v: %q", at, got)
		}
	}
}

// Kim: Der eigene Klick wird nie blockiert. Er startet bei offener Rückfrage, und die Frage schließt ohne Antwort.
func TestOffeneRueckfrageBlockiertDenEigenenKlickNicht(t *testing.T) {
	w := bereit(t, mitPlan())
	w.setzeAngebot(kiAngebot("K1"))
	w.frageAn("K1")
	w.befehl(map[string]any{"befehl": "starten", "name": "abgleich"})
	w.warte("Klick startet", func() bool { return w.log.zaehle("starten abgleich") == 1 })
	w.frageZu()
	w.c.Antwort("K1", true) // das späte Ja nimmt nichts mehr an
	w.runden()
	if len(w.annahmen()) != 0 {
		t.Fatal("zweiter Lauf angenommen", w.log.alle())
	}
}

// Das native Fenster schließt sich beim Klick selbst. Scheitert die Annahme noch vor dem nächsten Takt, kommt die
// Rückfrage wieder, und die zweite Antwort zählt. Nach der geglückten Annahme geht kein weiteres Fenster auf.
func TestRueckfrageNachGescheitertemStartenKommtWieder(t *testing.T) {
	for klasse, herkunft := range map[string]string{"belegt": "zeitplan", "unerreichbar": "ki", "rueckfrage_noetig": "ki"} {
		t.Run(klasse, func(t *testing.T) {
			w := bereit(t, mitPlan(plan()))
			a := kiAngebot("B1")
			if herkunft == "zeitplan" {
				w.einschalten() // der Rechner ist nicht frei: Der Termin fragt
				a = termin("B1", wertA)
			}
			w.annehmenErr = []error{Fehler(klasse), nil}
			w.setzeAngebot(a)
			w.frageAn("B1")
			weiter := w.haltAngebot() // kein Takt zwischen „Starten“ und der Antwort des Kerns
			w.c.Antwort("B1", true)
			w.warte("abgewiesen", func() bool { return len(w.annahmen()) == 1 && !strings.HasPrefix(w.zeile().Info, "Läuft") })
			weiter()
			w.warte("erneut gefragt", func() bool { return w.log.zaehle("rueckfrage B1") == 2 })
			w.c.Antwort("B1", true)
			w.warte("Lauf", func() bool { return w.log.zaehle("pipe lauf_abholen") == 1 })
			w.runden()
			if len(w.annahmen()) != 2 || w.log.zaehle("rueckfrage B1") != 2 || w.frage() != nil {
				t.Fatal(w.annahmen(), w.log.alle())
			}
		})
	}
}

// Ist die gespeicherte Eingabe gekürzt, kann der Vergleich den Unterschied übersehen: Die neue steht dann da.
func TestGeaenderterZeitplanNenntGekuerzteEingabe(t *testing.T) {
	lang := func(ende string) string {
		return `{"a":"` + strings.Repeat("x", 78) + `","b":"` + strings.Repeat("y", 78) + `","c":"` + strings.Repeat("z", 70) + ende + `"}`
	}
	p := plan()
	p.Eingabe = json.RawMessage(lang("eins"))
	w := bereit(t, mitPlan(p))
	w.einschalten()
	p.Eingabe, p.Pruefwert = json.RawMessage(lang("zwei")), wertB
	w.mu.Lock()
	w.liste = mitPlan(p)
	w.mu.Unlock()
	w.befehl(map[string]any{"befehl": "erneut"})
	w.warte("Banner", func() bool { return w.zeile().Plaene[0].Banner != nil })
	if text := w.zeile().Plaene[0].Banner.Text; !strings.Contains(text, "Eingabe jetzt „") || !strings.Contains(text, "zwei") {
		t.Fatal(text)
	}
}
