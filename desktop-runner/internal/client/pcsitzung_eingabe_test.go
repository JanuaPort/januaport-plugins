package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Eingabefelder am persönlichen Rechner (JanuaPort/januaport#2202): Die Liste trägt Titel, Beschreibung und Felder,
// die der Kern aus dem Schema ableitet; der Start schickt die Eingabe, eine Ablehnung nennt Feld und Grund.

func pcListeMit(t *testing.T, antwort string) PCListe {
	t.Helper()
	k, s, _ := pcAngemeldet(t, time.Now().Add(time.Hour), nil)
	k.setze(func(_ string, w http.ResponseWriter) bool { io.WriteString(w, antwort); return true })
	l, err := s.Liste(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestPCListeMitEingabefeldern(t *testing.T) {
	l := pcListeMit(t, `{"apps":[{"name":"rechnungen","titel":"Rechnungen","mode":"a","commit":"c1"}],"skripte":[
		{"name":"preisliste","hoechstdauer_s":60,"titel":"Preisliste erstellen","beschreibung":"Ab einem Stichtag.","felder":[
			{"name":"gueltig_ab","titel":"Gültig ab","hilfe":"Datum","art":"text","pflicht":true,"max_laenge":10},
			{"name":"gruppen","art":"auswahl","vorgabe":"A","werte":["alle","A"]},
			{"name":"stellen","art":"ganzzahl","vorgabe":2,"min":0,"max":4},
			{"name":"faktor","art":"zahl","min":0.5},
			{"name":"entwurf","art":"ja_nein","vorgabe":false}]},
		{"name":"gesperrt","hoechstdauer_s":60,"titel":"Gesperrt","nicht_startbar":"besondere_eingabe"}]}`)
	if len(l.Apps) != 1 || l.Apps[0].Titel != "Rechnungen" || len(l.Skripte) != 2 {
		t.Fatalf("%+v", l)
	}
	p := l.Skripte[0]
	if p.Titel != "Preisliste erstellen" || p.Beschreibung != "Ab einem Stichtag." || p.NichtStartbar || len(p.Felder) != 5 {
		t.Fatalf("%+v", p)
	}
	got := fmt.Sprintf("%s|%s|%s|%s|%v|%d", p.Felder[0].Name, p.Felder[0].Titel, p.Felder[0].Hilfe, p.Felder[0].Art, p.Felder[0].Pflicht, *p.Felder[0].MaxLaenge)
	if got != "gueltig_ab|Gültig ab|Datum|text|true|10" {
		t.Fatal(got)
	}
	if string(p.Felder[1].Vorgabe) != `"A"` || len(p.Felder[1].Werte) != 2 || string(p.Felder[1].Werte[1]) != `"A"` {
		t.Fatalf("%+v", p.Felder[1])
	}
	if string(p.Felder[2].Vorgabe) != "2" || p.Felder[2].Min != "0" || p.Felder[2].Max != "4" || p.Felder[3].Min != "0.5" || string(p.Felder[4].Vorgabe) != "false" {
		t.Fatalf("%+v", p.Felder)
	}
	if g := l.Skripte[1]; !g.NichtStartbar || len(g.Felder) != 0 || g.Titel != "Gesperrt" {
		t.Fatalf("%+v", g)
	}
}

// Ein älterer Kern nennt die Felder nicht: Alles bleibt wie bisher.
func TestPCListeOhneEingabefelder(t *testing.T) {
	l := pcListeMit(t, `{"apps":[{"name":"rechnungen","mode":"a"}],"skripte":[{"name":"abgleich","hoechstdauer_s":60}]}`)
	s := l.Skripte[0]
	if s.Titel != "" || s.Beschreibung != "" || s.NichtStartbar || len(s.Felder) != 0 || l.Apps[0].Titel != "" {
		t.Fatalf("%+v", l)
	}
}

// Was das Fenster nicht versteht, lässt es nicht aus: Ein unverständliches Pflichtfeld sperrt das Skript.
func TestPCListeUnverstandeneFelder(t *testing.T) {
	gross := `"` + strings.Repeat("x", 3000) + `"`
	feld := func(extra string) string { return `{"name":"a","art":"text"` + extra + `}` }
	viele := func(n int, pflicht bool) string {
		var f []string
		for i := range n {
			f = append(f, `{"name":"f`+strconv.Itoa(i)+`","art":"text","pflicht":`+strconv.FormatBool(pflicht)+`}`)
		}
		return strings.Join(f, ",")
	}
	werte := `[` + strings.Repeat(`"w",`, 50) + `"w"]`
	for name, c := range map[string]struct {
		felder string
		sperrt bool
		bleibt int
	}{
		"unbekannte Art Pflicht":      {`{"name":"a","art":"datei","pflicht":true}`, true, 0},
		"unbekannte Art freiwillig":   {`{"name":"a","art":"datei"},{"name":"b","art":"text"}`, false, 1},
		"ohne Namen":                  {`{"art":"text","pflicht":true}`, true, 0},
		"Name mit Richtungszeichen":   {`{"name":"a\u202e","art":"text","pflicht":true}`, true, 0},
		"Name mit Steuerzeichen":      {`{"name":"a\n","art":"text"}`, false, 0},
		"doppelt":                     {feld("") + "," + feld(`,"pflicht":true`), true, 0},
		"Vorgabe als Objekt":          {feld(`,"vorgabe":{"x":1}`), false, 0},
		"Vorgabe zu groß":             {feld(`,"vorgabe":` + gross + `,"pflicht":true`), true, 0},
		"Auswahl ohne Werte":          {`{"name":"a","art":"auswahl","pflicht":true}`, true, 0},
		"Auswahl zu viele Werte":      {`{"name":"a","art":"auswahl","pflicht":true,"werte":` + werte + `}`, true, 0},
		"Auswahl mit Objekt":          {`{"name":"a","art":"auswahl","werte":[{}]}`, false, 0},
		"zwanzig":                     {viele(20, true), false, 20},
		"einundzwanzig freiwillige":   {viele(21, false), false, 20},
		"einundzwanzig Pflichtfelder": {viele(21, true), true, 0},
		"max_laenge negativ":          {feld(`,"max_laenge":-1,"pflicht":true`), true, 0},
	} {
		s := pcListeMit(t, `{"skripte":[{"name":"abgleich","hoechstdauer_s":60,"felder":[`+c.felder+`]}]}`).Skripte[0]
		if s.NichtStartbar != c.sperrt || len(s.Felder) != c.bleibt {
			t.Errorf("%s: %v %d %+v", name, s.NichtStartbar, len(s.Felder), s.Felder)
		}
	}
	// Ein kaputtes Feld-Feld darf die übrige Liste nicht verlieren.
	l := pcListeMit(t, `{"skripte":[{"name":"a","hoechstdauer_s":60,"felder":"kaputt"},{"name":"b","hoechstdauer_s":60}]}`)
	if len(l.Skripte) != 2 || !l.Skripte[0].NichtStartbar || l.Skripte[1].NichtStartbar {
		t.Fatalf("%+v", l)
	}
}

func TestPCStartenMitEingabe(t *testing.T) {
	k, s, _ := pcAngemeldet(t, time.Now().Add(time.Hour), nil)
	for _, c := range []struct{ eingabe, body string }{
		{"", `{"skript":"abgleich","eingabe":{}}`},
		{`{"konto":"<b>Ge\"schäft","n":1.5,"ja":false}`, `{"skript":"abgleich","eingabe":{"konto":"<b>Ge\"schäft","n":1.5,"ja":false}}`},
	} {
		if _, err := s.Starten(context.Background(), "abgleich", json.RawMessage(c.eingabe)); err != nil {
			t.Fatal(err)
		}
		calls := k.anfragen("anmeldung/laeufe")
		var want, got any
		if json.Unmarshal([]byte(c.body), &want) != nil || json.Unmarshal([]byte(calls[len(calls)-1].body), &got) != nil || fmt.Sprint(want) != fmt.Sprint(got) {
			t.Fatal(calls[len(calls)-1].body)
		}
	}
	vorher := len(k.anfragen("anmeldung/laeufe"))
	for _, falsch := range []string{`[1]`, `"x"`, `{"a":1,"a":2}`, `{`, `{"a":"` + strings.Repeat("x", 256<<10) + `"}`} {
		if _, err := s.Starten(context.Background(), "abgleich", json.RawMessage(falsch)); err == nil {
			t.Error("gesendet", falsch[:min(len(falsch), 20)])
		}
	}
	if len(k.anfragen("anmeldung/laeufe")) != vorher {
		t.Fatal("unbrauchbare Eingabe gesendet")
	}
}

// Die Ablehnung nennt Feld und festen Grund; der Text der Anlage zählt nie.
func TestPCStartenAbgewiesen(t *testing.T) {
	k, s, _ := pcAngemeldet(t, time.Now().Add(time.Hour), nil)
	antwort := func(status int, koerper string) error {
		k.setze(func(_ string, w http.ResponseWriter) bool {
			w.WriteHeader(status)
			io.WriteString(w, koerper)
			return true
		})
		_, err := s.Starten(context.Background(), "abgleich", json.RawMessage(`{"n":0}`))
		return err
	}
	err := antwort(400, `{"error":{"class":"eingabe_ungueltig","message":"x","feld":"n","grund":"zu_klein"}}`)
	var he *HTTPError
	if PCKlasse(err) != "eingabe_ungueltig" || !errors.As(err, &he) || he.Feld != "n" || he.Grund != "zu_klein" {
		t.Fatal(PCKlasse(err), err)
	}
	if err = antwort(409, `{"error":{"class":"nicht_startbar","message":"x"}}`); PCKlasse(err) != "nicht_startbar" {
		t.Fatal(PCKlasse(err), err)
	}
}
