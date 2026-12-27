package client

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"testing"
	"time"
)

// Zeitpläne und Fernstart an der HTTP-Seite des Fensters (#2136 A2, Kern #2191).

const (
	pcAngebotID = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	pcPlanWert  = "4444444444444444444444444444444444444444444444444444444444444444"
)

func antworte(pfad, koerper string, status int) func(string, http.ResponseWriter) bool {
	return func(path string, w http.ResponseWriter) bool {
		if path != pfad {
			return false
		}
		if status != 0 {
			w.WriteHeader(status)
		}
		io.WriteString(w, koerper)
		return true
	}
}

func TestPCListeZeitplaeneUndFernstart(t *testing.T) {
	k, s, _ := pcAngemeldet(t, time.Now().Add(time.Hour), nil)
	k.setze(antworte("anmeldung/liste", `{"apps":[],"skripte":[{"name":"abgleich","hoechstdauer_s":600,"zeitplaene":[
		{"name":"morgens","cron":"0 10 * * 1-5","zeitzone":"Europe/Berlin","eingabe":{"konto":"Geschäftskonto"},"quelle":"speicher","werkzeuge":["konto_lesen"],"naechster":"2030-01-02T09:00:00Z","pruefwert":"`+pcPlanWert+`"},
		{"name":"ohne_termin","cron":"0 0 30 2 *","zeitzone":"UTC","eingabe":{},"quelle":"git","werkzeuge":[],"naechster":"","pruefwert":"`+pcPlanWert+`"},
		{"name":"../x","cron":"0 1 * * *","zeitzone":"UTC","eingabe":{},"quelle":"git","werkzeuge":[],"naechster":"","pruefwert":"`+pcPlanWert+`"},
		{"name":"ohne_wert","cron":"0 1 * * *","zeitzone":"UTC","eingabe":{},"quelle":"git","werkzeuge":[],"naechster":"","pruefwert":"kurz"}
	]}],"fernstart":{"regler":"bestaetigen","ohne_rueckfrage_erlaubt":true}}`, 0))
	l, err := s.Liste(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if l.Fernstart == nil || *l.Fernstart != (PCFernstart{Regler: "bestaetigen", OhneRueckfrageErlaubt: true}) {
		t.Fatalf("%+v", l.Fernstart)
	}
	p := l.Skripte[0].Zeitplaene
	if len(p) != 2 {
		t.Fatalf("unbrauchbare Zeitpläne nicht ausgelassen: %+v", p)
	}
	if p[0].Name != "morgens" || p[0].Cron != "0 10 * * 1-5" || p[0].Zeitzone != "Europe/Berlin" || p[0].Quelle != "speicher" ||
		string(p[0].Eingabe) != `{"konto":"Geschäftskonto"}` || len(p[0].Werkzeuge) != 1 || p[0].Pruefwert != pcPlanWert ||
		!p[0].Naechster.Equal(time.Date(2030, 1, 2, 9, 0, 0, 0, time.UTC)) || !p[1].Naechster.IsZero() {
		t.Fatalf("%+v", p)
	}
}

// Ein älterer Kern nennt weder Felder noch Routen: Die Funktion fehlt still.
func TestPCAlterKernOhneFelderUndRouten(t *testing.T) {
	k, s, _ := pcAngemeldet(t, time.Now().Add(time.Hour), nil)
	l, err := s.Liste(context.Background())
	if err != nil || l.Fernstart != nil || len(l.Skripte) != 1 || len(l.Skripte[0].Zeitplaene) != 0 {
		t.Fatalf("%+v %v", l, err)
	}
	k.setze(antworte("anmeldung/angebote", `{"error":{"class":"not_found","message":"x"}}`, 404))
	if _, err = s.Angebot(context.Background()); !errors.Is(err, ErrNichtUnterstuetzt) {
		t.Fatal(err)
	}
}

func TestPCAngebot(t *testing.T) {
	k, s, _ := pcAngemeldet(t, time.Now().Add(time.Hour), nil)
	bis := time.Now().Add(4 * time.Minute).UTC().Truncate(time.Second)
	k.setze(antworte("anmeldung/angebote", `{"angebot":null}`, 0))
	a, err := s.Angebot(context.Background())
	if err != nil || a != nil {
		t.Fatal(a, err)
	}
	k.setze(antworte("anmeldung/angebote", `{"angebot":{"id":"`+pcAngebotID+`","skript":"abgleich","herkunft":"zeitplan","eingabe":{"a":1},"ohne_rueckfrage":false,"gueltig_bis":"`+bis.Format(time.RFC3339)+`","zeitplan":"morgens","pruefwert":"`+pcPlanWert+`"}}`, 0))
	a, err = s.Angebot(context.Background())
	if err != nil || a.ID != pcAngebotID || a.Skript != "abgleich" || a.Herkunft != "zeitplan" || string(a.Eingabe) != `{"a":1}` ||
		a.OhneRueckfrage || !a.GueltigBis.Equal(bis) || a.Zeitplan != "morgens" || a.Pruefwert != pcPlanWert {
		t.Fatalf("%+v %v", a, err)
	}
	basis := map[string]any{"id": pcAngebotID, "skript": "abgleich", "herkunft": "ki", "eingabe": map[string]any{}, "ohne_rueckfrage": true, "gueltig_bis": bis.Format(time.RFC3339)}
	for feld, wert := range map[string]any{"id": "x", "skript": "../x", "herkunft": "anderswo", "eingabe": "text", "gueltig_bis": "bald"} {
		m := map[string]any{}
		for k, v := range basis {
			m[k] = v
		}
		m[feld] = wert
		b, _ := json.Marshal(map[string]any{"angebot": m})
		k.setze(antworte("anmeldung/angebote", string(b), 0))
		if _, err = s.Angebot(context.Background()); err == nil {
			t.Fatal("angenommen", feld)
		}
	}
	// Ein Termin ohne Prüfwert ist unbrauchbar.
	basis["herkunft"] = "zeitplan"
	b, _ := json.Marshal(map[string]any{"angebot": basis})
	k.setze(antworte("anmeldung/angebote", string(b), 0))
	if _, err = s.Angebot(context.Background()); err == nil {
		t.Fatal("Termin ohne Prüfwert")
	}
}

func TestPCAnnehmenAblehnenRegler(t *testing.T) {
	k, s, _ := pcAngemeldet(t, time.Now().Add(time.Hour), nil)
	ctx := context.Background()
	var gesehen []string
	routen := pcRouten(time.Now().Add(time.Hour))
	k.setze(func(path string, w http.ResponseWriter) bool {
		switch path {
		case "anmeldung/angebote/annehmen":
			io.WriteString(w, `{"run":"desktop:aaaaaaaaaaaaaaaa:j2","einmalschluessel":"`+persKlick+`","gueltig_s":60}`)
		case "anmeldung/angebote/ablehnen":
			w.WriteHeader(204)
		case "anmeldung/fernstart":
			io.WriteString(w, `{"regler":"aus","ohne_rueckfrage_erlaubt":false}`)
		default:
			return routen(path, w)
		}
		gesehen = append(gesehen, path)
		return true
	})
	l, err := s.Annehmen(ctx, pcAngebotID, true)
	if err != nil || l.Run != "desktop:aaaaaaaaaaaaaaaa:j2" || l.Einmalschluessel != persKlick {
		t.Fatal(err)
	}
	if err = s.Ablehnen(ctx, pcAngebotID); err != nil {
		t.Fatal(err)
	}
	f, err := s.Regler(ctx, "aus")
	if err != nil || f != (PCFernstart{Regler: "aus"}) {
		t.Fatal(f, err)
	}
	for pfad, want := range map[string]string{
		"anmeldung/angebote/annehmen": `{"angebot":"` + pcAngebotID + `","ohne_rueckfrage":true}`,
		"anmeldung/angebote/ablehnen": `{"angebot":"` + pcAngebotID + `"}`,
		"anmeldung/fernstart":         `{"regler":"aus"}`,
	} {
		calls := k.anfragen(pfad)
		if len(calls) != 1 || calls[0].auth != "Bearer "+pcStartgeheimnis || calls[0].body != want {
			t.Fatal(pfad, calls)
		}
	}
	// Ungültiges geht nicht hinaus.
	if _, err = s.Annehmen(ctx, "x", false); err == nil {
		t.Fatal("kaputte Kennung")
	}
	if err = s.Ablehnen(ctx, ""); err == nil {
		t.Fatal("kaputte Kennung")
	}
	if _, err = s.Regler(ctx, "sofort"); err == nil {
		t.Fatal("unbekannter Regler")
	}
	if len(gesehen) != 3 {
		t.Fatal(gesehen)
	}
}

func TestPCKlasseAngebote(t *testing.T) {
	for class, status := range map[string]int{"rueckfrage_noetig": 409, "angebot_weg": 409, "geaendert": 409, "nicht_erlaubt": 403} {
		k, s, _ := pcAngemeldet(t, time.Now().Add(time.Hour), nil)
		k.setze(antworte("anmeldung/angebote/annehmen", `{"error":{"class":"`+class+`","message":"x"}}`, status))
		_, err := s.Annehmen(context.Background(), pcAngebotID, false)
		if got := PCKlasse(err); got != class {
			t.Fatal(class, got)
		}
	}
}
