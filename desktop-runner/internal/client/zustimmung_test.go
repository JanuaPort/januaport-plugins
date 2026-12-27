package client

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	panel "github.com/januaport/januaport-plugins/desktop-runner/internal/pipe"
)

// „Automatisch ausführen“ (#2136 A2) liegt nur auf dem PC im Zustand des Läufers. Es überlebt Abmelden, 401,
// Ablauf und Neustart; „Person wechseln“ und eine andere Person löschen es.

const (
	julia  = "1111111111111111111111111111111111111111111111111111111111111111"
	tobias = "2222222222222222222222222222222222222222222222222222222222222222"
	wert   = "3333333333333333333333333333333333333333333333333333333333333333"
)

func zust(skript, plan string) *panel.Zustimmung {
	return &panel.Zustimmung{Skript: skript, Zeitplan: plan, Pruefwert: wert, Cron: "0 10 * * 1-5", Zeitzone: "Europe/Berlin",
		Eingabe: "Konto: Geschäftskonto", Quelle: "speicher", Werkzeuge: "konto_lesen"}
}

func schluessel(skript, plan string) *panel.Zustimmung {
	return &panel.Zustimmung{Skript: skript, Zeitplan: plan}
}

func (b *persBed) lies(person, skript, plan string) panel.Message {
	b.t.Helper()
	m := panel.Message{Type: "zustimmung_lesen", Person: person}
	if skript != "" {
		m.Zustimmung = schluessel(skript, plan)
	}
	got, _ := b.sage(m)
	if got.Type != "zustimmung" {
		b.t.Fatal("lesen", got.Type, got.Code)
	}
	return got
}

func (b *persBed) setze(person string, z *panel.Zustimmung) panel.Message {
	b.t.Helper()
	got, _ := b.sage(panel.Message{Type: "zustimmung_setzen", Person: person, Zustimmung: z})
	if got.Type != "zustimmung" {
		b.t.Fatal("setzen", got.Type, got.Code)
	}
	return got
}

func TestZustimmungUeberDiePipe(t *testing.T) {
	b := neuesPersBed(t)
	if m := b.lies(julia, "konto", "morgens"); m.Gespeichert || m.Zustimmung == nil || m.Zustimmung.Pruefwert != "" || m.Zustimmung.Skript != "konto" {
		t.Fatalf("%+v %+v", m, m.Zustimmung)
	}
	if m := b.setze(julia, zust("konto", "morgens")); !m.Gespeichert || *m.Zustimmung != *zust("konto", "morgens") {
		t.Fatalf("%+v", m.Zustimmung)
	}
	b.setze(julia, zust("konto", "abends"))
	if m := b.lies(julia, "konto", "morgens"); m.Zustimmung == nil || *m.Zustimmung != *zust("konto", "morgens") {
		t.Fatalf("%+v", m.Zustimmung)
	}
	// Eine zurücknehmen: die andere bleibt.
	if m := b.setze(julia, schluessel("konto", "morgens")); !m.Gespeichert || m.Zustimmung.Pruefwert != "" {
		t.Fatalf("%+v", m)
	}
	if m := b.lies(julia, "konto", "abends"); m.Zustimmung.Pruefwert != wert {
		t.Fatal("die zweite ist weg")
	}
	// Alles löschen („Person wechseln“).
	if m, _ := b.sage(panel.Message{Type: "zustimmung_setzen"}); m.Type != "zustimmung" || m.Gespeichert {
		t.Fatalf("%+v", m)
	}
	if m := b.lies(julia, "konto", "abends"); m.Gespeichert || m.Zustimmung.Pruefwert != "" {
		t.Fatalf("%+v", m)
	}
}

// Eine andere Person am selben Windows-Konto: Schon die Abfrage nach der Anmeldung löscht alles.
func TestZustimmungAnderePersonLoescht(t *testing.T) {
	b := neuesPersBed(t)
	b.setze(julia, zust("konto", "morgens"))
	if m := b.lies(tobias, "", ""); m.Gespeichert {
		t.Fatal("fremde Zustimmung blieb")
	}
	if m := b.lies(julia, "konto", "morgens"); m.Gespeichert || m.Zustimmung.Pruefwert != "" {
		t.Fatalf("zurück bei der ersten Person: %+v", m.Zustimmung)
	}
	// Auch ein Setzen der anderen Person nimmt nichts mit.
	b.setze(julia, zust("konto", "morgens"))
	b.setze(tobias, zust("konto", "abends"))
	if m := b.lies(tobias, "konto", "morgens"); m.Zustimmung.Pruefwert != "" {
		t.Fatal("übernommen")
	}
}

// Abmelden, 401, Ablauf und Neustart lassen die Auswahl stehen.
func TestZustimmungUeberlebtSitzungUndNeustart(t *testing.T) {
	b := neuesPersBed(t)
	b.anmelden()
	b.setze(julia, zust("konto", "morgens"))
	if m, _ := b.sage(panel.Message{Type: "abmelden"}); m.Type != "zustand" || m.Modus != panel.ModusWartet {
		t.Fatal(m.Type, m.Code)
	}
	bleibt := func(wann string) {
		t.Helper()
		if m := b.lies(julia, "konto", "morgens"); m.Zustimmung.Pruefwert != wert {
			t.Fatal("weg nach", wann)
		}
	}
	bleibt("Abmelden")
	b.kern.setze(func(path string, w http.ResponseWriter) bool {
		if path != "heartbeat" {
			return false
		}
		w.WriteHeader(401)
		io.WriteString(w, `{"error":{"class":"unauthorized","message":"x"}}`)
		return true
	})
	b.anmelden()
	b.warte("401", func() bool { return b.status().Modus == panel.ModusWartet })
	bleibt("401")
	b.kern.setze(nil)
	b.kern.ablauf = time.Now().Add(2 * time.Second).UTC().Truncate(time.Second).Add(time.Second)
	b.anmelden()
	b.warte("Ablauf", func() bool { return b.status().Modus == panel.ModusWartet })
	bleibt("Ablauf")
	b.stop()
	b.p = b.neu() // Neustart des Läufers
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = b.p.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	bleibt("Neustart")
}

// Ein Skript erreicht die Zustimmung nicht: Über seinen Rahmenweg ist die Nachricht ein Protokollfehler, und ein
// gekoppelter Läufer kennt sie nicht.
func TestZustimmungNichtFuerSkripteOderGekoppelte(t *testing.T) {
	h := &runHelpers{allowed: true}
	raw := []byte(`{"type":"zustimmung_setzen","person":"` + julia + `","zustimmung":{"skript":"konto","zeitplan":"morgens","pruefwert":"` + wert + `"}}`)
	var geschrieben []any
	if err := h.handle(context.Background(), "zustimmung_setzen", raw, func(v any) error { geschrieben = append(geschrieben, v); return nil }); err != ErrProtocol || len(geschrieben) != 0 {
		t.Fatal(err, geschrieben)
	}
	e := &Engine{}
	for _, m := range []panel.Message{{Type: "zustimmung_lesen", Person: julia}, {Type: "zustimmung_setzen", Person: julia, Zustimmung: zust("konto", "morgens")}} {
		if got := e.panelCommand(context.Background(), m); got.Type != "fehler" || got.Code != "abgewiesen" {
			t.Fatal(m.Type, got.Type, got.Code)
		}
	}
}

// „Rechner frei“ ist die Leerlaufprüfung des Läufers mit der Frist aus der Konfiguration (am PC 10 Minuten).
func TestPersoenlichFreiNachLeerlauf(t *testing.T) {
	b := neuesPersBed(t)
	b.idle.Store(int64(9 * time.Minute))
	b.anmelden()
	b.warte("Sync", func() bool { m := b.status(); return !m.Beschaeftigt && m.Zustand == "arbeitet" })
	if m := b.status(); m.Frei {
		t.Fatal("nach 9 Minuten schon frei")
	}
	b.idle.Store(int64(10 * time.Minute))
	m, raw := b.sage(panel.Message{Type: "status"})
	if !m.Frei || !strings.Contains(raw, `"frei":true`) {
		t.Fatal(raw)
	}
}
