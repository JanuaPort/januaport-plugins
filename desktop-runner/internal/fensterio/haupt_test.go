package fensterio

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/client"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/fenster"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/hauptfenster"
)

func zufall43() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// Der Adapter reicht die Routen der Anlage an die Steuerung des Hauptfensters; Fehler werden feste Klassen.
func TestAnlageAdapter(t *testing.T) {
	geheimnis := zufall43()
	var aus atomic.Bool
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		if aus.Load() {
			http.NotFound(w, r)
			return
		}
		switch strings.TrimPrefix(r.URL.Path, "/api/device/v1/anmeldung/") {
		case "start":
			io.WriteString(w, `{"authorize_url":"https://login.example.com/a","vergleichszahl":"000123"}`)
		case "abschluss":
			json.NewEncoder(w).Encode(map[string]any{"kennung": "ABCDEFGHIJKLMNOPQRSTUVWXYZ", "startgeheimnis": geheimnis, "expires_at": time.Now().Add(time.Hour).Format(time.RFC3339Nano), "anzeigename": "Erika"})
		case "liste":
			io.WriteString(w, `{"apps":[{"name":"rechnungen","mode":"a","commit":"c1"}],"skripte":[{"name":"abgleich","hoechstdauer_s":600}]}`)
		case "laeufe":
			io.WriteString(w, `{"run":"desktop:aaaaaaaaaaaaaaaa:j1","einmalschluessel":"KLICKKLICKKLICKKLICKKLICKK","gueltig_s":60}`)
		case "laeufe/stand":
			io.WriteString(w, `{"kind":"desktop","status":"ended","end":"ok","reason":"","log":null,"run":"desktop:aaaaaaaaaaaaaaaa:j1"}`)
		case "laeufe/abbrechen", "ende":
			w.WriteHeader(204)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	anlage, err := NewAnlage(client.Trust{URL: srv.URL, CA: ca})
	if err != nil {
		t.Fatal(err)
	}
	defer anlage.Close()
	ctx := context.Background()
	start, err := anlage.Start(ctx, hauptfenster.Anfrage{Challenge: zufall43(), Port: 50000, State: zufall43(), Pruefwert: zufall43()})
	if err != nil || start.URL != "https://login.example.com/a" || start.Vergleichszahl != "000123" {
		t.Fatal(start, err)
	}
	zugang, err := anlage.Abschluss(ctx, "code", "v"+strings.Repeat("a", 42), func() {})
	if err != nil || zugang.Anzeigename != "Erika" || zugang.Kennung == "" || time.Until(zugang.Ablauf) < time.Minute {
		t.Fatal(err)
	}
	s := zugang.Sitzung
	defer s.Close()
	liste, err := s.Liste(ctx)
	if err != nil || len(liste.Apps) != 1 || liste.Apps[0].Name != "rechnungen" || len(liste.Skripte) != 1 || liste.Skripte[0].Hoechstdauer != 10*time.Minute {
		t.Fatal(liste, err)
	}
	lauf, err := s.Starten(ctx, "abgleich", nil)
	if err != nil || lauf.Run == "" || lauf.Einmalschluessel == "" {
		t.Fatal(err)
	}
	if stand, err := s.Stand(ctx, lauf.Run); err != nil || stand.Status != "ended" || stand.Ende != "ok" {
		t.Fatal(stand, err)
	}
	if err := s.Abbrechen(ctx, lauf.Run); err != nil {
		t.Fatal(err)
	}
	if err := s.Ende(ctx); err != nil {
		t.Fatal(err)
	}
	if api, ok := SitzungsAPI(s); !ok || api == nil {
		t.Fatal("die Sitzung öffnet keine Apps")
	}
	if _, ok := SitzungsAPI(nil); ok {
		t.Fatal("ohne Sitzung")
	}
	aus.Store(true)
	if _, err = anlage.Start(ctx, hauptfenster.Anfrage{Challenge: zufall43(), Port: 50000, State: zufall43(), Pruefwert: zufall43()}); hauptfenster.Klasse(err) != "nicht_unterstuetzt" {
		t.Fatal(err)
	}
}

type festeSitzung struct{ aufrufe atomic.Int32 }

func (f *festeSitzung) AppToken(context.Context, string) (client.AppSession, error) {
	f.aufrufe.Add(1)
	return client.AppSession{}, hauptfenster.Fehler("abgemeldet")
}
func (f *festeSitzung) AppRPC(context.Context, client.AppSession, int64, string, any) (json.RawMessage, error) {
	return nil, hauptfenster.Fehler("abgemeldet")
}

// Mit der Sitzung aus der Anmeldung öffnet eine App über denselben geprüften Weg, aber ohne das Gerätetoken zu lesen
// und ohne eigene Anmeldeleiste.
func TestRuntimeOpenMitSitzung(t *testing.T) {
	b := newRuntimeBed(t)
	if err := os.Remove(filepath.Join(b.bed.Root, "credential")); err != nil {
		t.Fatal(err)
	}
	// Die Prüfung des Manifests braucht den Schlüssel der Anlage, also die Datei; ohne sie öffnet nichts.
	api := &festeSitzung{}
	if _, err := b.rt.OpenMit("demo", api); err == nil {
		t.Fatal("ohne geprüftes Manifest geöffnet")
	}
	if err := b.bed.St.Save("credential", b.bed.Cred); err != nil {
		t.Fatal(err)
	}
	o, err := b.rt.OpenMit("demo", api)
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	if o.UserDataDir != filepath.Join(b.bed.Root, "webview", "demo") || o.ShowLoginBar() {
		t.Fatalf("%+v", o)
	}
	o.Host.Receive(fenster.Source{MainFrame: true, URL: fenster.StartURL("demo")}, `{"id":"1","befehl":"werkzeuge","args":{}}`)
	o.Host.Wait()
	o.Host.Drain()
	if api.aufrufe.Load() == 0 || b.core.tokHits.Load() != 0 || b.core.mcpHits.Load() != 0 {
		t.Fatal("nicht mit der Sitzung gefragt", api.aufrufe.Load(), b.core.tokHits.Load())
	}
	for _, name := range []string{"", "Demo", "nicht_da"} {
		if _, err := b.rt.OpenMit(name, api); err == nil {
			t.Fatal("geöffnet", name)
		}
	}
	if _, err := b.rt.OpenMit("demo", nil); err == nil {
		t.Fatal("ohne Sitzung geöffnet")
	}
}

// Zeitpläne und Fernstart (#2136 A2): Felder der Liste, Angebot, Annahme, Ablehnung und Regler kommen unverändert bei
// der Steuerung an; ein Kern ohne die Route ist „nicht unterstützt“.
func TestAnlageAdapterZeitplaene(t *testing.T) {
	geheimnis, wert := zufall43(), strings.Repeat("4", 64)
	const angebot = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	bis := time.Now().Add(4 * time.Minute).UTC().Truncate(time.Second)
	var alt atomic.Bool
	var gesehen []string
	var mu sync.Mutex
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		pfad := strings.TrimPrefix(r.URL.Path, "/api/device/v1/anmeldung/")
		body, _ := io.ReadAll(r.Body)
		if pfad != "start" && pfad != "abschluss" && pfad != "liste" {
			mu.Lock()
			gesehen = append(gesehen, pfad+" "+string(body))
			mu.Unlock()
		}
		if alt.Load() && pfad == "angebote" {
			w.WriteHeader(404)
			io.WriteString(w, `{"error":{"class":"not_found","message":"x"}}`)
			return
		}
		switch pfad {
		case "start":
			io.WriteString(w, `{"authorize_url":"https://login.example.com/a","vergleichszahl":"000123"}`)
		case "abschluss":
			json.NewEncoder(w).Encode(map[string]any{"kennung": "ABCDEFGHIJKLMNOPQRSTUVWXYZ", "startgeheimnis": geheimnis, "expires_at": time.Now().Add(time.Hour).Format(time.RFC3339Nano), "anzeigename": "Erika"})
		case "liste":
			io.WriteString(w, `{"apps":[],"skripte":[{"name":"abgleich","hoechstdauer_s":600,"zeitplaene":[{"name":"morgens","cron":"0 10 * * 1-5","zeitzone":"Europe/Berlin","eingabe":{"konto":"Geschäftskonto"},"quelle":"speicher","werkzeuge":["konto_lesen"],"naechster":"2030-01-02T09:00:00Z","pruefwert":"`+wert+`"}]}],"fernstart":{"regler":"bestaetigen","ohne_rueckfrage_erlaubt":true}}`)
		case "angebote":
			io.WriteString(w, `{"angebot":{"id":"`+angebot+`","skript":"abgleich","herkunft":"zeitplan","eingabe":{"a":1},"ohne_rueckfrage":true,"gueltig_bis":"`+bis.Format(time.RFC3339)+`","zeitplan":"morgens","pruefwert":"`+wert+`"}}`)
		case "angebote/annehmen":
			io.WriteString(w, `{"run":"desktop:aaaaaaaaaaaaaaaa:j1","einmalschluessel":"KLICKKLICKKLICKKLICKKLICKK","gueltig_s":60}`)
		case "angebote/ablehnen":
			w.WriteHeader(204)
		case "fernstart":
			io.WriteString(w, `{"regler":"aus","ohne_rueckfrage_erlaubt":true}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	anlage, err := NewAnlage(client.Trust{URL: srv.URL, CA: ca})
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
	liste, err := s.Liste(ctx)
	if err != nil || liste.Fernstart == nil || *liste.Fernstart != (hauptfenster.Fernstart{Regler: "bestaetigen", OhneRueckfrageErlaubt: true}) {
		t.Fatalf("%+v %v", liste.Fernstart, err)
	}
	if len(liste.Skripte) != 1 || len(liste.Skripte[0].Plaene) != 1 {
		t.Fatalf("%+v", liste.Skripte)
	}
	if p := liste.Skripte[0].Plaene[0]; p.Name != "morgens" || p.Cron != "0 10 * * 1-5" || p.Zeitzone != "Europe/Berlin" || p.Quelle != "speicher" ||
		string(p.Eingabe) != `{"konto":"Geschäftskonto"}` || !slices.Equal(p.Werkzeuge, []string{"konto_lesen"}) || p.Pruefwert != wert || p.Naechster.IsZero() {
		t.Fatalf("%+v", p)
	}
	a, err := s.Angebot(ctx)
	if err != nil || a == nil || a.ID != angebot || a.Skript != "abgleich" || a.Herkunft != "zeitplan" || string(a.Eingabe) != `{"a":1}` ||
		!a.OhneRueckfrage || !a.GueltigBis.Equal(bis) || a.Zeitplan != "morgens" || a.Pruefwert != wert {
		t.Fatalf("%+v %v", a, err)
	}
	lauf, err := s.Annehmen(ctx, angebot, true)
	if err != nil || lauf.Run == "" || lauf.Einmalschluessel == "" {
		t.Fatal(err)
	}
	if err := s.Ablehnen(ctx, angebot); err != nil {
		t.Fatal(err)
	}
	if f, err := s.Regler(ctx, "aus"); err != nil || f.Regler != "aus" || !f.OhneRueckfrageErlaubt {
		t.Fatal(f, err)
	}
	mu.Lock()
	want := []string{"angebote ", `angebote/annehmen {"angebot":"` + angebot + `","ohne_rueckfrage":true}`, `angebote/ablehnen {"angebot":"` + angebot + `"}`, `fernstart {"regler":"aus"}`}
	for i, w := range want {
		if i >= len(gesehen) || !strings.HasPrefix(gesehen[i], w) {
			t.Fatalf("%q", gesehen)
		}
	}
	mu.Unlock()
	alt.Store(true)
	if a, err := s.Angebot(ctx); a != nil || hauptfenster.Klasse(err) != "nicht_unterstuetzt" {
		t.Fatal(a, err)
	}
}
