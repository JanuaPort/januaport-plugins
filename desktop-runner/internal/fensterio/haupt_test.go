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
	"strings"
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
	lauf, err := s.Starten(ctx, "abgleich")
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
