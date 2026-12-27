package fensterio

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/client"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/hauptfenster"
)

// Titel, Beschreibung und Felder kommen bis zur Steuerung, die Eingabe bis zur Anlage, die Ablehnung mit Feld und
// Grund zurück (JanuaPort/januaport#2202).
func TestAnlageAdapterEingabefelder(t *testing.T) {
	var gesendet string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		switch strings.TrimPrefix(r.URL.Path, "/api/device/v1/anmeldung/") {
		case "abschluss":
			json.NewEncoder(w).Encode(map[string]any{"kennung": "ABCDEFGHIJKLMNOPQRSTUVWXYZ", "startgeheimnis": zufall43(), "expires_at": time.Now().Add(time.Hour).Format(time.RFC3339Nano), "anzeigename": "Erika"})
		case "liste":
			io.WriteString(w, `{"apps":[{"name":"rechnungen","titel":"Rechnungen","mode":"a","commit":"c1"}],"skripte":[
				{"name":"preisliste","hoechstdauer_s":60,"titel":"Preisliste","beschreibung":"Text","felder":[
					{"name":"g","titel":"Gruppe","hilfe":"h","art":"auswahl","pflicht":true,"vorgabe":"A","werte":["A",2]},
					{"name":"n","art":"ganzzahl","min":0,"max":4,"max_laenge":3}]},
				{"name":"zu","hoechstdauer_s":60,"nicht_startbar":"besondere_eingabe"}]}`)
		case "laeufe":
			b, _ := io.ReadAll(r.Body)
			gesendet = string(b)
			w.WriteHeader(400)
			io.WriteString(w, `{"error":{"class":"eingabe_ungueltig","message":"x","feld":"n","grund":"zu_gross"}}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	anlage, err := NewAnlage(client.Trust{URL: srv.URL, CA: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})})
	if err != nil {
		t.Fatal(err)
	}
	defer anlage.Close()
	ctx := context.Background()
	zugang, err := anlage.Abschluss(ctx, "code", "v"+strings.Repeat("a", 42), func() {})
	if err != nil {
		t.Fatal(err)
	}
	s := zugang.Sitzung
	defer s.Close()
	l, err := s.Liste(ctx)
	if err != nil || len(l.Skripte) != 2 || l.Apps[0].Titel != "Rechnungen" {
		t.Fatal(l, err)
	}
	p := l.Skripte[0]
	if p.Titel != "Preisliste" || p.Beschreibung != "Text" || len(p.Felder) != 2 || p.NichtStartbar || !l.Skripte[1].NichtStartbar {
		t.Fatalf("%+v", l)
	}
	g, n := p.Felder[0], p.Felder[1]
	if g.Name != "g" || g.Titel != "Gruppe" || g.Hilfe != "h" || g.Art != "auswahl" || !g.Pflicht || string(g.Vorgabe) != `"A"` || len(g.Werte) != 2 || string(g.Werte[1]) != "2" {
		t.Fatalf("%+v", g)
	}
	if n.Min != "0" || n.Max != "4" || n.MaxLaenge == nil || *n.MaxLaenge != 3 {
		t.Fatalf("%+v", n)
	}
	_, err = s.Starten(ctx, "preisliste", json.RawMessage(`{"n":5}`))
	var ef *hauptfenster.EingabeFehler
	if hauptfenster.Klasse(err) != "eingabe_ungueltig" || !errors.As(err, &ef) || ef.Feld != "n" || ef.Grund != "zu_gross" {
		t.Fatal(err)
	}
	if !strings.Contains(gesendet, `"eingabe":{"n":5}`) {
		t.Fatal(gesendet)
	}
}
