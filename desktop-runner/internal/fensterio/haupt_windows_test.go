//go:build windows

package fensterio

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/anmeldung"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/pipe"
)

// Nach der Anmeldung am PC liest die Person die Rückkehrseite in der Sie-Form (#2136).
func TestRuecksprungDerAnmeldungSprichtSie(t *testing.T) {
	f, err := anmeldung.New()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r, err := ruecksprung(ctx, f)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	c := &http.Client{Timeout: time.Second}
	res, err := c.Get(fmt.Sprintf("http://127.0.0.1:%d/jnpt/callback?state=%s&code=synthetic-code", r.Port(), f.State))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if !strings.Contains(string(body), "Sie können") || strings.Contains(string(body), "Du ") {
		t.Fatalf("%s", body)
	}
	select {
	case got := <-r.Ergebnis():
		if got.Code != "synthetic-code" {
			t.Fatal("falscher Code")
		}
	case <-time.After(time.Second):
		t.Fatal("kein Ergebnis")
	}
}

// Die Aufträge der Steuerung an die Fenster laufen erst beim nächsten Pumpen auf dem UI-Thread, in ihrer Reihenfolge.
func TestHauptFensterAuftraegeUndNachrichten(t *testing.T) {
	var geweckt int
	var spur []string
	h, err := NewHaupt(HauptConfig{
		Senden:         func(pipe.Message) bool { return true },
		Wake:           func() { geweckt++ },
		AppOeffnen:     func(name string, _ func() (*Opened, error)) { spur = append(spur, "oeffnen "+name) },
		AppsSchliessen: func() { spur = append(spur, "schliessen") },
		Dialog:         func(string, string, func()) { spur = append(spur, "dialog") },
	})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Ende()
	if h.Persoenlich() {
		t.Fatal("vor dem ersten Zustand persönlich")
	}
	h.Nachricht([]byte("kein json"))
	h.Nachricht([]byte(`{"type":"zustand","zustand":"arbeitet","test":false,"netz":true,"beschaeftigt":false,"setups":[],"modus":"wartet"}`))
	if !h.Persoenlich() || geweckt == 0 {
		t.Fatal("Zustand kam nicht an", geweckt)
	}
	a := hauptApps{h}
	a.Oeffnen("demo", nil)
	a.Schliessen(func() { spur = append(spur, "fertig") })
	if len(spur) != 0 {
		t.Fatal("vor dem Pumpen ausgeführt", spur)
	}
	h.Pumpen()
	if !slices.Equal(spur, []string{"schliessen", "fertig"}) {
		t.Fatal(spur)
	}
	h.Pumpen()
	if len(spur) != 2 {
		t.Fatal("zweimal ausgeführt", spur)
	}
}

// Nele, Kleinigkeiten: Auch die Rückkehrseite der App-Anmeldung siezt.
func TestRueckkehrZurAppSprichtSie(t *testing.T) {
	f, err := anmeldung.New()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	l, err := newLoopback(ctx, f)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	c := &http.Client{Timeout: time.Second}
	res, err := c.Get(fmt.Sprintf("http://127.0.0.1:%d/jnpt/callback?state=%s&code=synthetic-code", l.Port(), f.State))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if !strings.Contains(string(body), "<p>Sie können dieses Fenster schließen und zur App zurückkehren.</p>") {
		t.Fatalf("%s", body)
	}
}

// Die Rückfrage zu Fernstart und Termin (#2136 A2) erreicht den UI-Thread erst beim Pumpen; eine Antwort auf eine
// unbekannte Frage bleibt ohne Wirkung.
func TestHauptFensterRueckfrage(t *testing.T) {
	var spur []string
	h, err := NewHaupt(HauptConfig{
		Senden: func(pipe.Message) bool { return true },
		Wake:   func() {},
		Rueckfrage: func(r *Rueckfrage) {
			if r == nil {
				spur = append(spur, "zu")
				return
			}
			spur = append(spur, r.ID)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Ende()
	h.rueckfrage(&Rueckfrage{ID: "R1"})
	h.rueckfrage(nil)
	if len(spur) != 0 {
		t.Fatal("vor dem Pumpen ausgeführt", spur)
	}
	h.Pumpen()
	h.Antwort("unbekannt", true)
	if !slices.Equal(spur, []string{"R1", "zu"}) {
		t.Fatal(spur)
	}
}
