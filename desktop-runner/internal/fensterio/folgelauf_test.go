package fensterio

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/fenster"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/pipe"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/statefixture"
)

// JanuaPort/januaport#1649 A: Befehl folgelauf der Brücke. Das Bedienfeld (Host) prüft die Geste, der Wrapper
// (lokal) übersetzt in die Pipe-Nachricht folgelauf{app,pin} und liest die Freigabe aus dem Zustand zurück.

const bisJetzt = "2026-12-03T10:10:00Z"

func zustandMit(t *testing.T, f *pipe.Folge) []byte {
	t.Helper()
	return frame(t, pipe.Message{Type: "zustand", Zustand: "arbeitet", Netz: true, Folgelauf: f})
}

// scripted antwortet der Reihe nach; die letzte Antwort bleibt stehen (wie ein stehender Statusrahmen).
type scripted struct {
	mu      sync.Mutex
	replies [][]byte
	sent    []pipe.Message
	err     error
}

func (s *scripted) exchange(_ context.Context, m pipe.Message) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sent = append(s.sent, m)
	if s.err != nil {
		return nil, s.err
	}
	r := s.replies[0]
	if len(s.replies) > 1 {
		s.replies = s.replies[1:]
	}
	return r, nil
}

func (s *scripted) types() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, m := range s.sent {
		out = append(out, m.Type)
	}
	return out
}

func TestLokalFolgelauf(t *testing.T) {
	passt := &pipe.Folge{App: "kasse", Pin: "demo_pin", Bis: bisJetzt}
	andererPin := &pipe.Folge{App: "kasse", Pin: "anderer", Bis: bisJetzt}
	andereApp := &pipe.Folge{App: "lager", Pin: "demo_pin", Bis: bisJetzt}
	for _, tc := range []struct {
		name    string
		replies [][]byte
		err     error
		want    error
		bis     string
		sent    []string
	}{
		{"gleich bestätigt", [][]byte{zustandMit(t, passt)}, nil, nil, bisJetzt, []string{"folgelauf"}},
		{"veralteter Rahmen, dann bestätigt", [][]byte{zustandMit(t, nil), zustandMit(t, passt)}, nil, nil, bisJetzt, []string{"folgelauf", "status"}},
		{"zwei veraltete, dann bestätigt", [][]byte{zustandMit(t, nil), zustandMit(t, nil), zustandMit(t, passt)}, nil, nil, bisJetzt, []string{"folgelauf", "status", "status"}},
		{"nie bestätigt", [][]byte{zustandMit(t, nil)}, nil, fenster.ErrAbgelehnt, "", []string{"folgelauf", "status", "status", "status"}},
		{"fremder Pin bestätigt nichts", [][]byte{zustandMit(t, andererPin)}, nil, fenster.ErrAbgelehnt, "", []string{"folgelauf", "status", "status", "status"}},
		{"fremde App bestätigt nichts", [][]byte{zustandMit(t, andereApp)}, nil, fenster.ErrAbgelehnt, "", []string{"folgelauf", "status", "status", "status"}},
		{"abgewiesen", [][]byte{frame(t, pipe.Message{Type: "fehler", Code: "abgewiesen"})}, nil, fenster.ErrAbgelehnt, "", []string{"folgelauf"}},
		{"Störung", [][]byte{frame(t, pipe.Message{Type: "fehler", Code: "stoerung"})}, nil, fenster.ErrAbgelehnt, "", []string{"folgelauf"}},
		{"Zustand Störung", [][]byte{frame(t, pipe.Message{Type: "zustand", Zustand: "stoerung", Netz: true})}, nil, fenster.ErrAbgelehnt, "", []string{"folgelauf", "status", "status", "status"}},
		{"kaputter Rahmen", [][]byte{[]byte(`{"type":"zustand"}`)}, nil, fenster.ErrFehler, "", []string{"folgelauf"}},
		{"fremder Typ", [][]byte{[]byte(`{"type":"frage"}`)}, nil, fenster.ErrFehler, "", []string{"folgelauf"}},
		{"Verbindungsfehler", nil, errors.New("pipe weg: C:\\geheim"), fenster.ErrNichtErreichbar, "", []string{"folgelauf"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &scripted{replies: tc.replies, err: tc.err}
			bis, err := NewLokal(s.exchange).Folgelauf(context.Background(), "kasse", "demo_pin")
			if !errors.Is(err, tc.want) || (tc.want == nil && err != nil) {
				t.Fatalf("err = %v", err)
			}
			if bis != tc.bis {
				t.Fatalf("bis = %q", bis)
			}
			if err != nil && (len(err.Error()) > 40 || strings.Contains(err.Error(), "geheim")) {
				t.Fatalf("Fehlertext trägt Rohdaten: %q", err)
			}
			if got := s.types(); !reflect.DeepEqual(got, tc.sent) {
				t.Fatalf("gesendet: %v", got)
			}
			first := s.sent[0]
			if first.Type != "folgelauf" || first.App != "kasse" || first.Pin != "demo_pin" {
				t.Fatalf("erste Nachricht: %+v", first)
			}
		})
	}
}

// testUhr ist die Uhr des Hosts (HostConfig.Jetzt): Die Zeit seit der Aktivierung des Fensters ist damit steuerbar.
type testUhr struct {
	mu sync.Mutex
	t  time.Time
}

func (u *testUhr) Now() time.Time { u.mu.Lock(); defer u.mu.Unlock(); return u.t }
func (u *testUhr) Add(d time.Duration) {
	u.mu.Lock()
	u.t = u.t.Add(d)
	u.mu.Unlock()
}

// gestenBett ist ein Hostbett mit den drei Nähten der Geste: Vordergrund (Host.SetVordergrund), Eingabealter
// (HostConfig.EingabeAlter) und Aktivierung des Fensters (Host.MarkAktiviert mit der Uhr HostConfig.Jetzt).
type gestenBett struct {
	*hostBed
	uhr *testUhr
}

func gestenBed(t *testing.T, alter func() (time.Duration, error)) *gestenBett {
	t.Helper()
	u := &testUhr{t: time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)}
	b := newHostBed(t, func(c *HostConfig) { c.EingabeAlter = alter; c.Jetzt = u.Now })
	return &gestenBett{hostBed: b, uhr: u}
}

// aktiviert merkt die Aktivierung des Fensters vor der angegebenen Zeit.
func (b *gestenBett) aktiviert(vor time.Duration) {
	b.h.MarkAktiviert()
	b.uhr.Add(vor)
}

func folgelaufMsg(pin string) string { return msg("f1", "folgelauf", `{"pin":"`+pin+`"}`) }

func TestHostFolgelaufGeste(t *testing.T) {
	const lang = time.Hour
	for _, tc := range []struct {
		name        string
		vordergrund bool
		alter       time.Duration
		seit        time.Duration
		aktiviert   bool
		scharf      bool
	}{
		{"vordergrund, Eingabe jetzt", true, 0, lang, true, true},
		{"vordergrund, Eingabe genau vor 3 s", true, 3 * time.Second, lang, true, true},
		{"vordergrund, Eingabe vor 3,1 s", true, 3*time.Second + 100*time.Millisecond, lang, true, false},
		{"hintergrund, Eingabe jetzt", false, 0, lang, true, false},
		{"hintergrund, Eingabe vor 3 s", false, 3 * time.Second, lang, true, false},
		{"hintergrund, Eingabe vor 3,1 s", false, 3*time.Second + 100*time.Millisecond, lang, true, false},
		{"Eingabe nach der Aktivierung", true, time.Second, 2 * time.Second, true, true},
		{"Eingabe gleichzeitig mit der Aktivierung", true, time.Second, time.Second, true, false},
		{"Eingabe vor der Aktivierung", true, 2 * time.Second, time.Second, true, false},
		{"Fenster nie aktiviert beobachtet", true, 0, lang, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := gestenBed(t, func() (time.Duration, error) { return tc.alter, nil })
			b.h.SetVordergrund(func() bool { return tc.vordergrund })
			if tc.aktiviert {
				b.aktiviert(tc.seit)
			}
			b.h.Receive(page, folgelaufMsg("demo_pin"))
			b.h.Wait()
			got := replies(t, b.h)
			if len(got) != 1 {
				t.Fatal(got)
			}
			if tc.scharf {
				if string(got[0]["ok"]) != "true" || string(got[0]["ergebnis"]) != `{"bis":"2026-12-03T10:10:00Z"}` || b.l.folgelaufN.Load() != 1 {
					t.Fatalf("%s %d", got[0], b.l.folgelaufN.Load())
				}
				if b.l.folgeApp.Load() != "demo" || b.l.folgePin.Load() != "demo_pin" {
					t.Fatal("App oder Pin falsch", b.l.folgeApp.Load(), b.l.folgePin.Load())
				}
				return
			}
			if string(got[0]["ok"]) != "false" || string(got[0]["fehler"]) != `"abgelehnt"` || b.l.folgelaufN.Load() != 0 {
				t.Fatalf("Geste nicht scharf, trotzdem durchgereicht: %s %d", got[0], b.l.folgelaufN.Load())
			}
		})
	}
}

func TestHostFolgelaufOhneNaehteIstNieScharf(t *testing.T) {
	ok := func() (time.Duration, error) { return 0, nil }
	for name, tc := range map[string]struct {
		alter func() (time.Duration, error)
		setup func(b *gestenBett)
	}{
		"ohne Vordergrund-Naht":    {ok, func(b *gestenBett) { b.aktiviert(time.Minute) }},
		"ohne Eingabealter-Naht":   {nil, func(b *gestenBett) { b.h.SetVordergrund(func() bool { return true }); b.aktiviert(time.Minute) }},
		"Eingabezeit nicht lesbar": {func() (time.Duration, error) { return 0, errors.New("GetLastInputInfo") }, func(b *gestenBett) { b.h.SetVordergrund(func() bool { return true }); b.aktiviert(time.Minute) }},
		"Vordergrund-Naht entfernt": {ok, func(b *gestenBett) {
			b.h.SetVordergrund(func() bool { return true })
			b.h.SetVordergrund(nil)
			b.aktiviert(time.Minute)
		}},
		"ohne Aktivierung": {ok, func(b *gestenBett) { b.h.SetVordergrund(func() bool { return true }) }},
	} {
		t.Run(name, func(t *testing.T) {
			b := gestenBed(t, tc.alter)
			tc.setup(b)
			b.h.Receive(page, folgelaufMsg("demo_pin"))
			b.h.Wait()
			got := replies(t, b.h)
			if len(got) != 1 || string(got[0]["fehler"]) != `"abgelehnt"` || b.l.folgelaufN.Load() != 0 {
				t.Fatalf("%v %d", got, b.l.folgelaufN.Load())
			}
		})
	}
}

// Die Geste gilt nur für folgelauf: Status und Anhalten gehen weiter ohne Vordergrund, ohne Aktivierung, ohne Eingabe.
func TestHostGesteBindetNurFolgelauf(t *testing.T) {
	b := gestenBed(t, func() (time.Duration, error) { return time.Hour, nil })
	b.h.Receive(page, msg("s", "status", `{}`))
	b.h.Receive(page, msg("a", "anhalten", `{}`))
	b.h.Wait()
	if got := replies(t, b.h); len(got) != 2 || b.l.statusN.Load() != 1 || b.l.anhaltenN.Load() != 1 {
		t.Fatal(got, b.l.statusN.Load(), b.l.anhaltenN.Load())
	}
}

// Die Geste wird bei jedem Befehl frisch gelesen: Wer vorn war und dann wegklickt, hat sie beim zweiten Mal nicht mehr.
func TestHostFolgelaufGesteIstProBefehl(t *testing.T) {
	vorn := true
	var mu sync.Mutex
	b := gestenBed(t, func() (time.Duration, error) { return 0, nil })
	b.h.SetVordergrund(func() bool { mu.Lock(); defer mu.Unlock(); return vorn })
	b.aktiviert(time.Minute)
	b.h.Receive(page, folgelaufMsg("demo_pin"))
	b.h.Wait()
	mu.Lock()
	vorn = false
	mu.Unlock()
	b.h.Receive(page, msg("f2", "folgelauf", `{"pin":"demo_pin"}`))
	b.h.Wait()
	got := replies(t, b.h)
	if len(got) != 2 || string(got[0]["ok"]) != "true" || string(got[1]["fehler"]) != `"abgelehnt"` || b.l.folgelaufN.Load() != 1 {
		t.Fatal(got, b.l.folgelaufN.Load())
	}
}

// Jede neue Aktivierung setzt die Zeit neu: Wer das Fenster nach der Freigabe erneut aktiviert, braucht danach wieder
// eine frische Eingabe (eine Eingabe von vor der neuen Aktivierung zählt nicht).
func TestHostFolgelaufNeueAktivierungSetztDieZeitNeu(t *testing.T) {
	alter := time.Duration(5 * time.Second)
	var mu sync.Mutex
	b := gestenBed(t, func() (time.Duration, error) { mu.Lock(); defer mu.Unlock(); return alter, nil })
	b.h.SetVordergrund(func() bool { return true })
	b.aktiviert(time.Minute)
	mu.Lock()
	alter = time.Second // Eingabe vor 1 s, Aktivierung vor 1 min: scharf
	mu.Unlock()
	b.h.Receive(page, folgelaufMsg("demo_pin"))
	b.h.Wait()
	b.aktiviert(500 * time.Millisecond) // neue Aktivierung vor 0,5 s, Eingabe vor 1 s liegt davor
	b.h.Receive(page, msg("f2", "folgelauf", `{"pin":"demo_pin"}`))
	b.h.Wait()
	got := replies(t, b.h)
	if len(got) != 2 || string(got[0]["ok"]) != "true" || string(got[1]["fehler"]) != `"abgelehnt"` || b.l.folgelaufN.Load() != 1 {
		t.Fatal(got, b.l.folgelaufN.Load())
	}
}

// Nach Suspend/Resume (Personenwechsel) baut der Host die Brücke neu auf; die Geste bleibt scharf prüfend, und die
// Aktivierung von vorher zählt nicht mehr: Erst eine neue Aktivierung macht sie wieder möglich.
func TestHostFolgelaufGesteUeberlebtResume(t *testing.T) {
	b := gestenBed(t, func() (time.Duration, error) { return 0, nil })
	b.h.SetVordergrund(func() bool { return true })
	b.aktiviert(time.Minute)
	b.h.Suspend()
	b.h.Resume()
	b.h.Receive(page, folgelaufMsg("demo_pin"))
	b.h.Wait()
	if got := replies(t, b.h); len(got) != 1 || string(got[0]["fehler"]) != `"abgelehnt"` || b.l.folgelaufN.Load() != 0 {
		t.Fatal("Aktivierung vor dem Wechsel zählt noch", got)
	}
	b.aktiviert(time.Minute)
	b.h.Receive(page, msg("f2", "folgelauf", `{"pin":"demo_pin"}`))
	b.h.Wait()
	if got := replies(t, b.h); len(got) != 1 || string(got[0]["ok"]) != "true" || b.l.folgelaufN.Load() != 1 {
		t.Fatal(got)
	}
	b2 := gestenBed(t, func() (time.Duration, error) { return 0, nil })
	b2.h.Suspend()
	b2.h.Resume()
	b2.aktiviert(time.Minute)
	b2.h.Receive(page, folgelaufMsg("demo_pin"))
	b2.h.Wait()
	if got := replies(t, b2.h); len(got) != 1 || string(got[0]["fehler"]) != `"abgelehnt"` || b2.l.folgelaufN.Load() != 0 {
		t.Fatal("ohne Vordergrund nach Resume trotzdem scharf", got)
	}
}

// Der lokale Pfad bleibt begrenzt: Folgelauf nimmt einen der MaxLokal-Plätze.
func TestHostFolgelaufZaehltZumLokalenLimit(t *testing.T) {
	u := &testUhr{t: time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)}
	b := newHostBed(t, func(c *HostConfig) {
		c.MaxLokal = 1
		c.EingabeAlter = func() (time.Duration, error) { return 0, nil }
		c.Jetzt = u.Now
	})
	hang := make(chan struct{})
	b.l.hang = hang
	b.h.SetVordergrund(func() bool { return true })
	b.h.MarkAktiviert()
	u.Add(time.Minute)
	b.h.Receive(page, msg("s", "status", `{}`))
	waitFor(t, "Status läuft", func() bool { return b.l.statusN.Load() == 1 })
	b.h.Receive(page, folgelaufMsg("demo_pin"))
	waitFor(t, "Antwort", func() bool { b.h.mu.Lock(); defer b.h.mu.Unlock(); return len(b.h.out) == 1 })
	close(hang)
	b.h.Wait()
	got := replies(t, b.h)
	if len(got) < 1 || string(got[0]["fehler"]) != `"zu_viele"` || b.l.folgelaufN.Load() != 0 {
		t.Fatal(got)
	}
}

// Runtime.Open reicht die Eingabezeit-Naht an den Host; Vordergrund und Aktivierung setzt später das Fenster.
func TestRuntimeOeffnenReichtDieEingabezeitAnDenHost(t *testing.T) {
	b := newRuntimeBed(t)
	s := &scripted{replies: [][]byte{zustandMit(t, &pipe.Folge{App: "demo", Pin: "demo_pin", Bis: bisJetzt})}}
	rt, err := NewRuntime(RuntimeConfig{Root: b.bed.Root, Cipher: statefixture.Cipher{}, Exchange: s.exchange, Wake: func() {},
		EingabeAlter: func() (time.Duration, error) { return time.Second, nil }})
	if err != nil {
		t.Fatal(err)
	}
	o, err := rt.Open("demo")
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	// Ohne Fenster (Vordergrund- und Aktivierungs-Naht) ist die Geste nie scharf: fest abgelehnt, nichts an den Läufer.
	o.Host.Receive(page, folgelaufMsg("demo_pin"))
	o.Host.Wait()
	got := o.Host.Drain()
	if len(got) != 1 || !strings.Contains(string(got[0]), `"fehler":"abgelehnt"`) || len(s.types()) != 0 {
		t.Fatalf("%q %v", got, s.types())
	}
	o.Host.SetVordergrund(func() bool { return true })
	o.Host.Receive(page, folgelaufMsg("demo_pin"))
	o.Host.Wait()
	if got = o.Host.Drain(); len(got) != 1 || !strings.Contains(string(got[0]), `"fehler":"abgelehnt"`) || len(s.types()) != 0 {
		t.Fatalf("ohne Aktivierung scharf: %q %v", got, s.types())
	}
	// Die Aktivierung lag mehr als eine Sekunde zurück: Die Eingabe von vor 1 s liegt danach.
	o.Host.MarkAktiviert()
	time.Sleep(1100 * time.Millisecond)
	o.Host.Receive(page, folgelaufMsg("demo_pin"))
	o.Host.Wait()
	got = o.Host.Drain()
	if len(got) != 1 || !strings.Contains(string(got[0]), `"ok":true`) || !strings.Contains(string(got[0]), bisJetzt) || !reflect.DeepEqual(s.types(), []string{"folgelauf"}) {
		t.Fatalf("%q %v", got, s.types())
	}
	if s.sent[0].App != "demo" || s.sent[0].Pin != "demo_pin" {
		t.Fatal("App kommt nicht aus dem Fenster", s.sent[0])
	}
}
