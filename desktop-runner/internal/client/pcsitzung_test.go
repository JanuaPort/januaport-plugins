package client

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// Die HTTP-Seite des Fensterprogramms (#2136): Anmeldung ohne Träger, Bedienfeld mit dem Startgeheimnis.

const (
	pcStartgeheimnis = "AAAAAAAAAAAAAAAAAAAAAAAAAABBBBBBBBBBBBBBBBBBBBBBBBBB"
	pcAppToken       = "jnptpc_synthetisch-app"
	pcVergleich      = "042917"
)

var (
	pcChallenge = base64.RawURLEncoding.EncodeToString(bytesVon(1))
	pcState     = base64.RawURLEncoding.EncodeToString(bytesVon(2))
	pcPruefwert = base64.RawURLEncoding.EncodeToString(bytesVon(3))
)

func bytesVon(b byte) []byte {
	s := sha256.Sum256([]byte{b})
	return s[:]
}

// pcKern ergänzt den Testkern um die Routen des Fensters.
func pcKern(t *testing.T, ablauf time.Time) (*kern, *PCAnlage) {
	t.Helper()
	k := neuerKern(t)
	k.setze(pcRouten(ablauf))
	p, err := NewPCAnlage(Trust{URL: k.s.URL, CA: k.ca()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return k, p
}

func pcRouten(ablauf time.Time) func(string, http.ResponseWriter) bool {
	return func(path string, w http.ResponseWriter) bool {
		switch path {
		case "anmeldung/start":
			io.WriteString(w, `{"authorize_url":"https://login.example.com/authorize?state=x","vergleichszahl":"`+pcVergleich+`"}`)
		case "anmeldung/abschluss":
			json.NewEncoder(w).Encode(map[string]any{"kennung": persKennung, "startgeheimnis": pcStartgeheimnis, "expires_at": ablauf.Format(time.RFC3339Nano), "anzeigename": "Erika Muster\u0007"})
		case "anmeldung/ende":
			w.WriteHeader(204)
		case "anmeldung/liste":
			io.WriteString(w, `{"apps":[{"name":"rechnungen","mode":"a","commit":"c1"}],"skripte":[{"name":"abgleich","hoechstdauer_s":600}]}`)
		case "anmeldung/apps/rechnungen/sitzung":
			io.WriteString(w, `{"app_token":"`+pcAppToken+`","expires_at":"`+ablauf.UTC().Format(time.RFC3339)+`","mcp_path":"/api/device/v1/anmeldung/mcp","anzeigename":"Erika Muster"}`)
		case "anmeldung/mcp":
			io.WriteString(w, `{"jsonrpc":"2.0","id":7,"result":{"tools":[]}}`)
		case "anmeldung/laeufe":
			io.WriteString(w, `{"run":"desktop:aaaaaaaaaaaaaaaa:j1","einmalschluessel":"`+persKlick+`","gueltig_s":60}`)
		case "anmeldung/laeufe/stand":
			io.WriteString(w, `{"kind":"desktop","status":"ended","end":"ok","reason":"","log":null,"run":"desktop:aaaaaaaaaaaaaaaa:j1"}`)
		case "anmeldung/laeufe/abbrechen":
			w.WriteHeader(204)
		default:
			return false
		}
		return true
	}
}

func pcAnfrage() PCAnfrage {
	return PCAnfrage{Challenge: pcChallenge, Port: 51234, State: pcState, Pruefwert: pcPruefwert}
}

func pcAngemeldet(t *testing.T, ablauf time.Time, beiEnde func()) (*kern, *PCSitzung, PCZugang) {
	t.Helper()
	k, p := pcKern(t, ablauf)
	z, s, err := p.Abschluss(context.Background(), "code-1", "v"+strings.Repeat("a", 42), beiEnde)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return k, s, z
}

func TestPCStartOhneTraeger(t *testing.T) {
	k, p := pcKern(t, time.Now().Add(time.Hour))
	for _, wechseln := range []bool{false, true} {
		a := pcAnfrage()
		a.PersonWechseln = wechseln
		got, err := p.Start(context.Background(), a)
		if err != nil {
			t.Fatal(err)
		}
		if got.URL != "https://login.example.com/authorize?state=x" || got.Vergleichszahl != pcVergleich {
			t.Fatalf("%+v", got)
		}
	}
	calls := k.anfragen("anmeldung/start")
	if len(calls) != 2 {
		t.Fatal(len(calls))
	}
	for i, c := range calls {
		var body map[string]any
		if c.method != "POST" || c.auth != "" || json.Unmarshal([]byte(c.body), &body) != nil {
			t.Fatalf("%+v", c)
		}
		want := map[string]any{"challenge": pcChallenge, "port": float64(51234), "state": pcState, "laeufer_pruefwert": pcPruefwert}
		if i == 1 {
			want["person_wechseln"] = true // A13: nur beim Klick auf „Person wechseln“
		}
		if fmt.Sprint(body) != fmt.Sprint(want) {
			t.Fatal("Körper", c.body)
		}
	}
	for _, a := range []PCAnfrage{{Challenge: "x", Port: 51234, State: pcState, Pruefwert: pcPruefwert}, {Challenge: pcChallenge, Port: 80, State: pcState, Pruefwert: pcPruefwert}, {Challenge: pcChallenge, Port: 51234, State: "x", Pruefwert: pcPruefwert}, {Challenge: pcChallenge, Port: 51234, State: pcState, Pruefwert: "x"}} {
		if _, err := p.Start(context.Background(), a); err == nil {
			t.Fatal("kaputte Anfrage gesendet", a)
		}
	}
	if len(k.anfragen("anmeldung/start")) != 2 {
		t.Fatal("kaputte Anfrage gesendet")
	}
}

func TestPCStartAntwortStreng(t *testing.T) {
	k, p := pcKern(t, time.Now().Add(time.Hour))
	for _, antwort := range []string{
		`{"authorize_url":"http://login.example.com/","vergleichszahl":"042917"}`,
		`{"authorize_url":"https://login.example.com/","vergleichszahl":"42917"}`,
		`{"authorize_url":"https://login.example.com/","vergleichszahl":"04291a"}`,
		`{"authorize_url":"https://login.example.com/","vergleichszahl":"042917","x":1}`,
	} {
		k.setze(func(_ string, w http.ResponseWriter) bool { io.WriteString(w, antwort); return true })
		if _, err := p.Start(context.Background(), pcAnfrage()); err == nil {
			t.Fatal("angenommen", antwort)
		}
	}
}

// Jede Ablehnung wird zu genau einer Klasse, aus der das Fenster seinen Satz wählt.
func TestPCKlasse(t *testing.T) {
	k, p := pcKern(t, time.Now().Add(time.Hour))
	fehler := func(status int, class string) {
		k.setze(func(_ string, w http.ResponseWriter) bool {
			w.WriteHeader(status)
			io.WriteString(w, `{"error":{"class":"`+class+`","message":"x"}}`)
			return true
		})
	}
	start := func() string {
		_, err := p.Start(context.Background(), pcAnfrage())
		return PCKlasse(err)
	}
	for _, c := range []struct {
		status      int
		class, want string
	}{
		{401, "unauthorized", "nicht_unterstuetzt"}, // älterer Kern
		{404, "not_found", "nicht_unterstuetzt"},
		{403, "anmeldung_aus", "anmeldung_aus"},
		{403, "kein_zugriff", "kein_zugriff"},
		{403, "platz_gesperrt", "platz_gesperrt"},
		{429, "rate_limited", "zu_viele"},
		{503, "unavailable", "unerreichbar"},
		{400, "invalid", "fehler"},
	} {
		fehler(c.status, c.class)
		if got := start(); got != c.want {
			t.Error(c.status, c.class, got)
		}
	}
	// Die Anlage mit PostgreSQL kennt die Geräteschnittstelle nicht: 404 ohne no-store.
	roh := httptest.NewTLSServer(http.NotFoundHandler())
	defer roh.Close()
	ohne, err := NewPCAnlage(Trust{URL: roh.URL, CA: pemVon(roh)})
	if err != nil {
		t.Fatal(err)
	}
	defer ohne.Close()
	if _, err = ohne.Start(context.Background(), pcAnfrage()); PCKlasse(err) != "nicht_unterstuetzt" {
		t.Error("PostgreSQL", PCKlasse(err), err)
	}
	// Ein fremdes Zertifikat ist nie „nicht erreichbar“.
	fremd, err := NewPCAnlage(Trust{URL: roh.URL})
	if err != nil {
		t.Fatal(err)
	}
	defer fremd.Close()
	if _, err = fremd.Start(context.Background(), pcAnfrage()); PCKlasse(err) != "zertifikat" {
		t.Error("Zertifikat", PCKlasse(err), err)
	}
	tot, err := NewPCAnlage(Trust{URL: "https://127.0.0.1:1"})
	if err != nil {
		t.Fatal(err)
	}
	defer tot.Close()
	if _, err = tot.Start(context.Background(), pcAnfrage()); PCKlasse(err) != "unerreichbar" {
		t.Error("tot", PCKlasse(err), err)
	}
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	if _, err = p.Start(ctx, pcAnfrage()); PCKlasse(err) != "unerreichbar" {
		t.Error("Frist", PCKlasse(err), err)
	}
	if PCKlasse(nil) != "" || PCKlasse(ErrRevoked) != "abgemeldet" {
		t.Error("Grundfälle")
	}
}

func TestPCAbschlussUndBedienfeld(t *testing.T) {
	ablauf := time.Now().Add(12 * time.Hour).Truncate(time.Second)
	k, s, z := pcAngemeldet(t, ablauf.In(time.FixedZone("x", 3600)), nil)
	if z.Kennung != persKennung || z.Anzeigename != "Erika Muster" || !z.Ablauf.Equal(ablauf) {
		t.Fatalf("%q %q %v", z.Kennung, z.Anzeigename, z.Ablauf)
	}
	if c := k.anfragen("anmeldung/abschluss"); len(c) != 1 || c[0].auth != "" || c[0].body != `{"code":"code-1","verifier":"v`+strings.Repeat("a", 42)+`"}` {
		t.Fatalf("%+v", c)
	}
	// Das Startgeheimnis steht nie in einem Druck.
	for _, text := range []string{fmt.Sprintf("%v %+v %#v", z, z, z), fmt.Sprintf("%v %+v %#v", s, s, *s), fmt.Sprintf("%v", &z)} {
		if strings.Contains(text, pcStartgeheimnis[:26]) {
			t.Fatal("Startgeheimnis im Druck", text)
		}
	}
	liste, err := s.Liste(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(liste.Apps) != 1 || liste.Apps[0].Name != "rechnungen" || len(liste.Skripte) != 1 || liste.Skripte[0].Name != "abgleich" || liste.Skripte[0].Hoechstdauer != 10*time.Minute {
		t.Fatalf("%+v", liste)
	}
	lauf, err := s.Starten(context.Background(), "abgleich", nil)
	if err != nil || lauf.Run != "desktop:aaaaaaaaaaaaaaaa:j1" || lauf.Einmalschluessel != persKlick {
		t.Fatal(err)
	}
	if strings.Contains(fmt.Sprintf("%v %+v %#v", lauf, lauf, lauf), persKlick) {
		t.Fatal("Einmalschlüssel im Druck")
	}
	stand, err := s.Stand(context.Background(), lauf.Run)
	if err != nil || stand.Status != "ended" || stand.Ende != "ok" {
		t.Fatal(stand, err)
	}
	if err = s.Abbrechen(context.Background(), lauf.Run); err != nil {
		t.Fatal(err)
	}
	app, err := s.AppToken(context.Background(), "rechnungen")
	if err != nil || app.IsZero() {
		t.Fatal(err)
	}
	if _, err = s.AppRPC(context.Background(), app, 7, "tools/list", nil); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"anmeldung/liste", "anmeldung/laeufe", "anmeldung/laeufe/stand", "anmeldung/laeufe/abbrechen", "anmeldung/apps/rechnungen/sitzung", "anmeldung/mcp"} {
		c := k.anfragen(p)
		if len(c) != 1 || c[0].auth != "Bearer "+pcStartgeheimnis || c[0].method != "POST" {
			t.Fatal(p, len(c))
		}
	}
	if b := k.anfragen("anmeldung/liste")[0].body; b != "" {
		t.Fatal("Liste mit Körper", b)
	}
	if b := k.anfragen("anmeldung/laeufe")[0].body; b != `{"skript":"abgleich","eingabe":{}}` {
		t.Fatal("Start", b)
	}
	if err = s.Ende(context.Background()); err != nil {
		t.Fatal(err)
	}
	if c := k.anfragen("anmeldung/ende"); len(c) != 1 || c[0].auth != "" || c[0].body != `{"startgeheimnis":"`+pcStartgeheimnis+`"}` {
		t.Fatalf("%+v", c)
	}
}

func TestPCAbschlussStreng(t *testing.T) {
	gut := map[string]any{"kennung": persKennung, "startgeheimnis": pcStartgeheimnis, "expires_at": time.Now().Add(time.Hour).Format(time.RFC3339), "anzeigename": "E"}
	k, p := pcKern(t, time.Now().Add(time.Hour))
	for name, aender := range map[string]map[string]any{
		"kennung":    {"kennung": "kurz"},
		"geheimnis":  {"startgeheimnis": "mit leer"},
		"leer":       {"startgeheimnis": ""},
		"abgelaufen": {"expires_at": time.Now().Add(-time.Minute).Format(time.RFC3339)},
		"ablauf":     {"expires_at": "bald"},
		"fremd":      {"x": 1},
	} {
		m := map[string]any{}
		for key, v := range gut {
			m[key] = v
		}
		for key, v := range aender {
			m[key] = v
		}
		k.setze(func(_ string, w http.ResponseWriter) bool { json.NewEncoder(w).Encode(m); return true })
		if _, _, err := p.Abschluss(context.Background(), "c", "v"+strings.Repeat("a", 42), nil); err == nil {
			t.Error("angenommen", name)
		}
	}
}

// „401 beendet die Sitzung sofort“, „429 wartet Retry-After“, nach dem Ablauf kein Ruf mit dem alten Geheimnis.
func TestPCSitzungEndet(t *testing.T) {
	var mu sync.Mutex
	beendet := 0
	zaehle := func() { mu.Lock(); beendet++; mu.Unlock() }
	k, s, _ := pcAngemeldet(t, time.Now().Add(time.Hour), zaehle)
	k.setze(func(path string, w http.ResponseWriter) bool {
		w.WriteHeader(401)
		io.WriteString(w, `{"error":{"class":"unauthorized","message":"x"}}`)
		return true
	})
	if _, err := s.Liste(context.Background()); PCKlasse(err) != "abgemeldet" || beendet != 1 || !s.Beendet() {
		t.Fatal(PCKlasse(err), beendet, s.Beendet())
	}
	vorher := len(k.anfragen(""))
	if _, err := s.Starten(context.Background(), "abgleich", nil); PCKlasse(err) != "abgemeldet" {
		t.Fatal(err)
	}
	if len(k.anfragen("")) != vorher {
		t.Fatal("Anfrage nach 401")
	}

	abgelaufen := 0
	k2, s2, _ := pcAngemeldet(t, time.Now().Add(1100*time.Millisecond), func() { abgelaufen++ })
	time.Sleep(1200 * time.Millisecond)
	vorher = len(k2.anfragen(""))
	if _, err := s2.Liste(context.Background()); PCKlasse(err) != "abgemeldet" || len(k2.anfragen("")) != vorher || abgelaufen != 1 {
		t.Fatal(err, abgelaufen)
	}
}

// Am App-Aufruf heißt 401 auch „App-Sitzung abgelaufen“ (15 Minuten Leerlauf, Halt, neue Fassung). Erst die
// Ablehnung einer neuen App-Sitzung beendet die Anmeldung.
func TestPC401AmAppAufrufBeendetErstMitDerSitzung(t *testing.T) {
	beendet := 0
	k, s, _ := pcAngemeldet(t, time.Now().Add(time.Hour), func() { beendet++ })
	app, err := s.AppToken(context.Background(), "rechnungen")
	if err != nil {
		t.Fatal(err)
	}
	k.setze(func(path string, w http.ResponseWriter) bool {
		w.WriteHeader(401)
		io.WriteString(w, `{"error":{"class":"unauthorized","message":"x"}}`)
		return true
	})
	var he *HTTPError
	if _, err = s.AppRPC(context.Background(), app, 1, "tools/list", nil); !errors.As(err, &he) || he.Status != 401 || beendet != 0 || s.Beendet() {
		t.Fatal(err, beendet)
	}
	if _, err = s.AppToken(context.Background(), "rechnungen"); PCKlasse(err) != "abgemeldet" || beendet != 1 {
		t.Fatal(err, beendet)
	}
}

// Ein abgelaufener Lauf-Token beendet nicht die Anmeldung des Läufers.
func TestPersoenlich401MitLaufTokenBeendetSitzungNicht(t *testing.T) {
	k := neuerKern(t)
	beendet := 0
	a := persAPI(t, k, time.Now().Add(time.Hour), func() error { beendet++; return nil })
	k.setze(func(path string, w http.ResponseWriter) bool {
		w.WriteHeader(401)
		io.WriteString(w, `{"error":{"class":"unauthorized","message":"x"}}`)
		return true
	})
	var he *HTTPError
	if _, _, err := a.requestApp(context.Background(), "POST", "mcp", map[string]any{}, 0, "lauf-synthetisch", "", 1024); !errors.As(err, &he) || he.Status != 401 || beendet != 0 {
		t.Fatal(err, beendet)
	}
	if _, err := a.Config(context.Background()); err != ErrRevoked || beendet != 1 {
		t.Fatal(err, beendet)
	}
}

func pemVon(s *httptest.Server) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: s.Certificate().Raw})
}
