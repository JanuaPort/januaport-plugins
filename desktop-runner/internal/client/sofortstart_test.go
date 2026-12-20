package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/pipe"
)

// JanuaPort/januaport#1726 (Sofortstart, Läuferteil). Ein Sofort-Auftrag ist ein gewöhnlicher Auftrag mit einem
// Merkmal des Kerns; der Läufer holt ihn auch ab, obwohl jemand am Rechner arbeitet, wenn der Schalter des Geräts
// (Config `sofortstart`) es erlaubt. Draht (mit dem Kern vereinbart, nicht ändern):
//   - Header X-Jnpt-Desktop-Sofortstart: 1 auf jedem Geräte-Request bei Vertrag 5,
//   - Config.sofortstart "aus" | "bestaetigen" | "fern" (optional, streng),
//   - Claim-Body {"sofort":"fern"} oder {"sofort":"bestaetigen"} nur, wenn allein der Leerlauf fehlt,
//   - 400 sofort_ungueltig: kein Neuversuch in dieser Runde, Config neu laden, Logcode 12 n=1,
//   - ein Detail refused/nicht_bestaetigt für Ablehnen, Frist, Halt, Pause und Trennung (S6).

// --- Hilfen -------------------------------------------------------------------------------------------------------

// sessionBox macht die Sitzung des Prüfstands zwischen Goroutinen veränderbar.
type sessionBox struct {
	mu sync.Mutex
	s  Session
}

func (b *sessionBox) get() (Session, error) { b.mu.Lock(); defer b.mu.Unlock(); return b.s, nil }
func (b *sessionBox) set(s Session)         { b.mu.Lock(); b.s = s; b.mu.Unlock() }

type sofortSetup struct {
	*folgeSetup
	box *sessionBox
}

// sofortBed ist ein Windows-Gerät im Leerlaufmodus (10 min), dessen Config den Schalter `mode` trägt. Ist die
// Sitzung aktiv mit passendem Konto und Leerlauf 0, fehlt allein der Leerlauf.
func sofortBed(t *testing.T, s Session, mode string) *sofortSetup {
	t.Helper()
	f := folgeBed(t, s)
	box := &sessionBox{s: s}
	f.bed.engine.Session = box.get
	f.setSofortstart(mode)
	return &sofortSetup{f, box}
}

func (f *folgeSetup) setSofortstart(mode string) {
	f.bed.engine.mu.Lock()
	f.bed.engine.Config.Sofortstart = mode
	f.bed.engine.bundle.Config.Sofortstart = mode
	f.bed.engine.mu.Unlock()
}

// renamePin benennt den Pin im signierten Manifest um (für lange Namen im Titel der Rückfrage).
func (f *folgeSetup) renamePin(name string) {
	f.bed.t.Helper()
	m, err := ParseManifest(f.bed.engine.bundle.Manifest.Envelope.Manifest)
	if err != nil {
		f.bed.t.Fatal(err)
	}
	m.Pins[0].Pin = name
	signed, cred := l1Sign(f.bed.t, encode(m), m.DeviceID)
	f.bed.engine.Credential = cred
	f.bed.engine.bundle.Manifest.Envelope = signed
}

// fakePanel ist das angeschlossene Bedienfeld: Es nimmt Rückfragen und Hinweise entgegen und kann antworten.
type fakePanel struct {
	e        *Engine
	mu       sync.Mutex
	fragen   []pipe.Message
	hinweise []pipe.Message
	onFrage  func(q pipe.Message)
	arrived  chan struct{}
	detach   func()
}

func attachPanel(t *testing.T, e *Engine, onFrage func(q pipe.Message)) *fakePanel {
	t.Helper()
	events, detach, err := e.Questions.Attach()
	if err != nil {
		t.Fatal(err)
	}
	p := &fakePanel{e: e, onFrage: onFrage, arrived: make(chan struct{}, 8), detach: detach}
	stop := make(chan struct{})
	go func() {
		for {
			select {
			case m := <-events:
				p.mu.Lock()
				switch m.Type {
				case "frage":
					p.fragen = append(p.fragen, m)
				case "hinweis":
					p.hinweise = append(p.hinweise, m)
				}
				cb := p.onFrage
				p.mu.Unlock()
				if m.Type == "frage" {
					if cb != nil {
						cb(m)
					}
					p.arrived <- struct{}{}
				}
			case <-stop:
				return
			}
		}
	}()
	t.Cleanup(func() { detach(); close(stop) })
	return p
}

// antwortet beantwortet jede Rückfrage mit dieser Wahl.
func antwortet(e func() *Engine, wahl int) func(q pipe.Message) {
	return func(q pipe.Message) { e().Questions.Answer(q.ID, wahl) }
}

func (p *fakePanel) frageCount() int   { p.mu.Lock(); defer p.mu.Unlock(); return len(p.fragen) }
func (p *fakePanel) hinweisCount() int { p.mu.Lock(); defer p.mu.Unlock(); return len(p.hinweise) }
func (p *fakePanel) frage(t *testing.T) pipe.Message {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.fragen) != 1 {
		t.Fatalf("Rückfragen: %d", len(p.fragen))
	}
	return p.fragen[0]
}

// waitFrage wartet, bis die Rückfrage angekommen ist.
func (p *fakePanel) waitFrage(t *testing.T) {
	t.Helper()
	select {
	case <-p.arrived:
	case <-time.After(5 * time.Second):
		t.Fatal("keine Rückfrage")
	}
}

// sofortLauf ist eine Abholrunde samt Start, so wie die Schleife in Run sie fährt, in einer Goroutine.
type sofortLauf struct {
	out  claimOutcome
	err  error
	done chan struct{}
}

func (f *sofortSetup) start() *sofortLauf {
	l := &sofortLauf{done: make(chan struct{})}
	go func() {
		defer close(l.done)
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		l.out = f.bed.engine.claimRound(ctx)
		if l.out.Err == nil && l.out.Job != nil {
			l.err = f.bed.engine.adhocWith(ctx, *l.out.Job, l.out.Folgelauf, l.out.Sofort)
		}
	}()
	return l
}

func (l *sofortLauf) wait(t *testing.T) {
	t.Helper()
	select {
	case <-l.done:
	case <-time.After(15 * time.Second):
		t.Fatal("Abholrunde hängt")
	}
	if l.err != nil {
		t.Fatal(l.err)
	}
}

func (f *sofortSetup) engine() *Engine { return f.bed.engine }

// run holt und startet synchron (für Fälle ohne Rückfrage oder mit sofortiger Antwort).
func (f *sofortSetup) run(t *testing.T) claimOutcome {
	t.Helper()
	l := f.start()
	l.wait(t)
	return l.out
}

func (f *sofortSetup) job(t *testing.T) (*claimSrv, *Job) {
	c := f.claimServer(t)
	j := f.jobFor("demo")
	c.job = j
	return c, j
}

// --- Header, Config, Body ------------------------------------------------------------------------------------------

func TestSofortstartHeaderName(t *testing.T) {
	if SofortstartHeader != "X-Jnpt-Desktop-Sofortstart" {
		t.Fatal("Headername ist Vertrag mit dem Kern:", SofortstartHeader)
	}
}

// Der Kern meldet `sofortstart` nur, wenn der Läufer es mit dem Header anfragt. Der Windows-Läufer sendet ihn deshalb auf
// jedem Geräte-Request genau einmal (wie den Folgelauf-Header); der Server-Läufer (Verträge 6 und 7) nie.
func TestSofortstartHeaderAufJedemGeraeteRequest(t *testing.T) {
	for _, server := range []bool{false, true} {
		t.Run(fmt.Sprint("server=", server), func(t *testing.T) {
			var mu sync.Mutex
			gesehen := map[string][]string{}
			a := l1API(t, func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				gesehen[r.URL.Path+" "+r.Method] = r.Header.Values(SofortstartHeader)
				mu.Unlock()
				switch r.URL.Path {
				case "/api/device/v1/jobs/claim":
					w.WriteHeader(204)
				default:
					io.WriteString(w, `{}`)
				}
			})
			if server {
				if err := a.Server("rootless"); err != nil {
					t.Fatal(err)
				}
			}
			ctx := context.Background()
			a.Config(ctx)
			a.Claim(ctx)
			if !server {
				a.ClaimSofort(ctx, "fern")
				a.ClaimFolgelauf(ctx, ClaimFolgelauf{App: "demo", Pin: "demo", Seit: "2026-12-04T00:00:00Z"})
			}
			a.Manifest(ctx)
			mu.Lock()
			defer mu.Unlock()
			for _, pfad := range []string{"/api/device/v1/config GET", "/api/device/v1/jobs/claim POST", "/api/device/v1/manifest GET"} {
				werte, ok := gesehen[pfad]
				if !ok {
					t.Fatal("kein Request auf", pfad)
				}
				if server && len(werte) != 0 {
					t.Error("Server-Läufer sendet den Sofortstart-Header", pfad, werte)
				}
				if !server && (len(werte) != 1 || werte[0] != "1") {
					t.Error("Windows-Läufer ohne genau einen Sofortstart-Header", pfad, werte)
				}
			}
		})
	}
}

// Das Feld sofortstart ist optional und streng: genau eine der drei Zeichenketten. Fehlt es (alter Kern), gilt „aus“.
func TestConfigSofortstartOptionalUndStreng(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		ok   bool
		want string
	}{
		{"Feld fehlt (alter Kern)", configJSON(""), true, ""},
		{"aus", configJSON(`,"sofortstart":"aus"`), true, "aus"},
		{"bestaetigen", configJSON(`,"sofortstart":"bestaetigen"`), true, "bestaetigen"},
		{"fern", configJSON(`,"sofortstart":"fern"`), true, "fern"},
		{"zusammen mit folgelauf", configJSON(`,"folgelauf":true,"sofortstart":"fern"`), true, "fern"},
		{"leere Zeichenkette", configJSON(`,"sofortstart":""`), false, ""},
		{"Großschreibung", configJSON(`,"sofortstart":"Fern"`), false, ""},
		{"Umlaut statt ae", configJSON(`,"sofortstart":"bestätigen"`), false, ""},
		{"unbekannter Wert", configJSON(`,"sofortstart":"ein"`), false, ""},
		{"Leerzeichen", configJSON(`,"sofortstart":"fern "`), false, ""},
		{"null", configJSON(`,"sofortstart":null`), false, ""},
		{"Boolean", configJSON(`,"sofortstart":true`), false, ""},
		{"Zahl", configJSON(`,"sofortstart":1`), false, ""},
		{"Liste", configJSON(`,"sofortstart":["fern"]`), false, ""},
		{"Objekt", configJSON(`,"sofortstart":{}`), false, ""},
		{"doppelt", configJSON(`,"sofortstart":"aus","sofortstart":"fern"`), false, ""},
		{"unbekanntes Nachbarfeld", configJSON(`,"sofortstart":"fern","fernstart":true`), false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := l1API(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, tc.body) })
			c, err := a.Config(context.Background())
			if (err == nil) != tc.ok {
				t.Fatalf("err = %v", err)
			}
			if tc.ok && (c.Sofortstart != tc.want || c.Contract != 5) {
				t.Fatalf("%+v", c)
			}
			if !tc.ok && !errors.Is(err, ErrProtocol) {
				t.Fatalf("kein ErrProtocol: %v", err)
			}
		})
	}
}

// Ein Container-Läufer (Server, Vertrag 6) kennt den Schalter nicht: Jedes Feld dort ist ein Protokollfehler.
func TestConfigSofortstartNieAmServerLaeufer(t *testing.T) {
	for _, v := range []string{"aus", "bestaetigen", "fern"} {
		a := l1API(t, func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, `{"contract":6,"device":{"id":"aaaaaaaaaaaaaaaa","name":"S","kind":"server"},"expected_account":"","start_policy":{"mode":"always","idle_minutes":0},"heartbeat_s":60,"poll_hold_s":25,"sofortstart":"`+v+`"}`)
		})
		a.contract = 6
		if _, err := a.Config(context.Background()); !errors.Is(err, ErrProtocol) {
			t.Fatal(v, err)
		}
	}
}

// Ohne das Feld wird die Konfiguration bytegleich wie früher gespeichert (omitempty): kein neuer Schlüssel.
func TestConfigOhneSofortstartBleibtBytegleich(t *testing.T) {
	var c Config
	c.Contract = 5
	if strings.Contains(string(encode(c)), "sofort") {
		t.Fatal(string(encode(c)))
	}
	c.Sofortstart = "fern"
	if !strings.Contains(string(encode(c)), `"sofortstart":"fern"`) {
		t.Fatal(string(encode(c)))
	}
}

// ClaimSofort sendet genau den Modus, den der Läufer anwenden wird, und sonst nichts.
func TestClaimSofortBodyIstGenauDerModus(t *testing.T) {
	var mu sync.Mutex
	var bodies, ctypes []string
	a := l1API(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(raw))
		ctypes = append(ctypes, r.Header.Get("Content-Type"))
		mu.Unlock()
		w.WriteHeader(204)
	})
	ctx := context.Background()
	for _, modus := range []string{"fern", "bestaetigen"} {
		if j, err := a.ClaimSofort(ctx, modus); err != nil || j != nil {
			t.Fatal(modus, j, err)
		}
	}
	mu.Lock()
	if len(bodies) != 2 || bodies[0] != `{"sofort":"fern"}` || bodies[1] != `{"sofort":"bestaetigen"}` || ctypes[0] != "application/json" {
		t.Fatalf("%q %q", bodies, ctypes)
	}
	mu.Unlock()
	for _, modus := range []string{"", "aus", "Fern", "true", "fern ", "folgelauf"} {
		if _, err := a.ClaimSofort(ctx, modus); !errors.Is(err, ErrProtocol) {
			t.Errorf("Modus %q gesendet: %v", modus, err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 2 {
		t.Fatalf("ungültiger Modus ging an den Kern: %q", bodies)
	}
}

// --- Claim je Zustand -----------------------------------------------------------------------------------------------

const (
	bodyFern        = `{"sofort":"fern"}`
	bodyBestaetigen = `{"sofort":"bestaetigen"}`
)

// Der Body geht nur hinaus, wenn das Gerät ALLEIN wegen des Leerlaufs nicht bereit ist und der Schalter es erlaubt.
// Jede andere Lage: kein Sofort-Body (bei bereitem Gerät bytegleich wie heute, sonst gar kein Claim).
func TestClaimSofortBodyJeZustand(t *testing.T) {
	for _, tc := range []struct {
		name  string
		s     Session
		mode  string
		panel bool // Bedienfeld angeschlossen
		setup func(f *sofortSetup)
		want  []string // Bodys der Claims; nil: kein Claim
	}{
		{"nur der Leerlauf fehlt, fern mit Bedienfeld", jetztAktiv, "fern", true, nil, []string{bodyFern}},
		// SEC R4 B1 (S3): Ohne Bedienfeld sähe der Mensch weder Blase noch „Fernstart an“ noch den Halt-Knopf.
		{"fern ohne Bedienfeld: kein Claim", jetztAktiv, "fern", false, nil, nil},
		{"nur der Leerlauf fehlt, bestaetigen mit Bedienfeld", jetztAktiv, "bestaetigen", true, nil, []string{bodyBestaetigen}},
		{"bestaetigen ohne Bedienfeld: niemand kann bestätigen", jetztAktiv, "bestaetigen", false, nil, nil},
		{"Schalter aus", jetztAktiv, "aus", true, nil, nil},
		{"Feld fehlt (alter Kern)", jetztAktiv, "", true, nil, nil},
		{"Halt", jetztAktiv, "fern", true, func(f *sofortSetup) { mustHalt(t, f.engine(), "angehalten", time.Time{}) }, nil},
		{"Pause", jetztAktiv, "fern", true, func(f *sofortSetup) { mustHalt(t, f.engine(), "pausiert", time.Time{}) }, nil},
		{"Setup läuft gerade", jetztAktiv, "fern", true, func(f *sofortSetup) {
			f.engine().mu.Lock()
			f.engine().panelPending = true
			f.engine().mu.Unlock()
		}, nil},
		{"eigener Lauf belegt die Zulassung", jetztAktiv, "fern", true, func(f *sofortSetup) { f.engine().admission.Lock(); t.Cleanup(f.engine().admission.Unlock) }, nil},
		{"eigener Lauf belegt die Laufsperre", jetztAktiv, "fern", true, func(f *sofortSetup) { f.engine().runMu.Lock(); t.Cleanup(f.engine().runMu.Unlock) }, nil},
		{"Konto passt nicht", Session{Active: true, Account: "fremd"}, "fern", true, nil, nil},
		{"keine aktive Sitzung", Session{Account: "own"}, "fern", true, nil, nil},
		{"Sitzung gesperrt", Session{Active: true, Account: "own", Locked: true}, "fern", true, nil, nil},
		{"Sitzung nicht lesbar", jetztAktiv, "fern", true, func(f *sofortSetup) {
			f.engine().Session = func() (Session, error) { return Session{}, errors.New("WTS") }
		}, nil},
		{"Umgebung manipuliert", jetztAktiv, "fern", true, func(f *sofortSetup) {
			if err := os.WriteFile(filepath.Join(f.bed.envDir, "runtime", "python.exe"), []byte("evil"), 0o600); err != nil {
				t.Fatal(err)
			}
		}, nil},
		{"Konfiguration ohne Vertrag 5", jetztAktiv, "fern", true, func(f *sofortSetup) { f.engine().bundle.Config.Contract = 3 }, nil},
		{"Manifest ohne Inhalt", jetztAktiv, "fern", true, func(f *sofortSetup) { f.engine().bundle.Manifest.Envelope.Manifest = nil }, nil},
		// Gegenproben: Das Gerät ist bereit, der Claim bleibt bytegleich wie heute.
		{"Gerät bereit (Leerlauf reicht): Claim ohne Body", Session{Active: true, Account: "own", Idle: 10 * time.Minute}, "fern", true, nil, []string{""}},
		{"Gerät bereit, bestaetigen: Claim ohne Body", Session{Active: true, Account: "own", Idle: 10 * time.Minute}, "bestaetigen", true, nil, []string{""}},
		{"Modus always: bereit, kein Body", jetztAktiv, "fern", true, func(f *sofortSetup) {
			f.engine().Config.StartPolicy.Mode = "always"
			f.engine().bundle.Config = f.engine().Config
		}, []string{""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := sofortBed(t, tc.s, tc.mode)
			c := f.claimServer(t)
			if tc.panel {
				attachPanel(t, f.engine(), nil)
			}
			if tc.setup != nil {
				tc.setup(f)
			}
			f.run(t)
			c.mu.Lock()
			defer c.mu.Unlock()
			if !reflect.DeepEqual(c.bodies, tc.want) && !(len(c.bodies) == 0 && tc.want == nil) {
				t.Fatalf("Bodys: %q, erwartet %q", c.bodies, tc.want)
			}
			if len(f.bed.launches) != 0 {
				t.Fatal("Start ohne Auftrag")
			}
			for i, b := range tc.want {
				if b == "" && (c.ctypes[i] != "" || c.lens[i] > 0) {
					t.Fatalf("Claim ohne Body ist nicht bytegleich: %q %v", c.ctypes[i], c.lens[i])
				}
			}
		})
	}
}

// Ein bereites Gerät sendet nie den Sofort-Body, auch wenn der Schalter fern sagt, und holt wie heute ab.
func TestClaimBereitesGeraetBleibtBytegleich(t *testing.T) {
	for _, mode := range []string{"", "aus", "bestaetigen", "fern"} {
		f := sofortBed(t, Session{Active: true, Account: "own", Idle: 10 * time.Minute}, mode)
		c := f.claimServer(t)
		attachPanel(t, f.engine(), nil)
		f.run(t)
		if c.count() != 1 || c.bodies[0] != "" || c.ctypes[0] != "" || c.lens[0] > 0 {
			t.Fatalf("Schalter %q: Body, Content-Type oder Länge vorhanden: %q %q %v", mode, c.bodies, c.ctypes, c.lens)
		}
	}
}

// Die Freigabe des Folgelaufs hat Vorrang; nie beide Bodys in einem Claim und nie ein Sofort-Body neben einer scharfen Freigabe.
func TestClaimFolgelaufHatVorrangVorSofort(t *testing.T) {
	t.Run("Freigabe scharf: nur der Folgelauf-Body", func(t *testing.T) {
		f := sofortBed(t, jetztAktiv, "fern")
		f.gib(t)
		attachPanel(t, f.engine(), nil) // fern braucht ein Bedienfeld (SEC R4 B1); erst nach der Freigabe über die Pipe
		c := f.claimServer(t)
		f.run(t)
		if c.count() != 1 || c.bodies[0] != folgeBody {
			t.Fatalf("%q", c.bodies)
		}
		if strings.Contains(c.bodies[0], "sofort") {
			t.Fatal("beide Bodys")
		}
	})
	t.Run("Freigabe scharf, aber Gerät belegt: gar kein Claim", func(t *testing.T) {
		f := sofortBed(t, jetztAktiv, "fern")
		f.gib(t)
		attachPanel(t, f.engine(), nil) // fern braucht ein Bedienfeld (SEC R4 B1); erst nach der Freigabe über die Pipe
		c := f.claimServer(t)
		f.engine().admission.Lock()
		t.Cleanup(f.engine().admission.Unlock)
		f.run(t)
		if c.count() != 0 {
			t.Fatalf("%q", c.bodies)
		}
	})
	t.Run("Freigabe abgelaufen: Sofort wieder erlaubt", func(t *testing.T) {
		f := sofortBed(t, jetztAktiv, "fern")
		f.gib(t)
		attachPanel(t, f.engine(), nil) // fern braucht ein Bedienfeld (SEC R4 B1); erst nach der Freigabe über die Pipe
		f.clock.Add(11 * time.Minute)
		c := f.claimServer(t)
		f.run(t)
		if c.count() != 1 || c.bodies[0] != bodyFern {
			t.Fatalf("%q", c.bodies)
		}
	})
	t.Run("claimWith lehnt beide Bodys ab", func(t *testing.T) {
		f := sofortBed(t, jetztAktiv, "fern")
		f.gib(t)
		attachPanel(t, f.engine(), nil) // fern braucht ein Bedienfeld (SEC R4 B1); erst nach der Freigabe über die Pipe
		c := f.claimServer(t)
		fr, _ := f.freigabe()
		if _, err := f.engine().claimWith(context.Background(), &fr, "fern"); !errors.Is(err, ErrProtocol) {
			t.Fatal(err)
		}
		if c.count() != 0 {
			t.Fatal("Claim mit beiden Bodys gesendet")
		}
	})
}

// --- 400 sofort_ungueltig ---------------------------------------------------------------------------------------

func TestClaim400SofortUngueltigKeinNeuversuch(t *testing.T) {
	f := sofortBed(t, jetztAktiv, "fern")
	attachPanel(t, f.engine(), nil) // fern braucht ein Bedienfeld (SEC R4 B1)
	c := f.claimServer(t)
	c.status, c.class = 400, "sofort_ungueltig"
	out := f.run(t)
	var he *HTTPError
	if !errors.As(out.Err, &he) || he.Status != 400 || he.Class != "sofort_ungueltig" || !out.SofortUngueltig {
		t.Fatalf("%+v", out)
	}
	if out.Job != nil || len(f.bed.launches) != 0 {
		t.Fatal("Auftrag trotz 400")
	}
	// Kein Neuversuch: weitere Runden senden nichts, bis die Sperre abgelaufen ist.
	for range 3 {
		f.run(t)
	}
	if c.count() != 1 {
		t.Fatalf("Neuversuch nach 400: %d Claims", c.count())
	}
	log, _ := os.ReadFile(filepath.Join(f.bed.st.Root, "runner.log"))
	if string(log) != "12 1\n" {
		t.Fatalf("Log: %q", log)
	}
	// Nach der Sperre darf der Läufer es mit (neu geladener) Config wieder versuchen.
	f.clock.Add(sofortSperre)
	f.run(t)
	if c.count() != 2 || c.bodies[1] != bodyFern {
		t.Fatalf("nach der Sperre: %q", c.bodies)
	}
}

// Andere Fehler (Netz, 503, 400 mit anderer Klasse) sperren nichts und schreiben nichts ins Log.
func TestClaimAndereFehlerSperrenSofortNicht(t *testing.T) {
	for _, tc := range []struct {
		status int
		class  string
	}{{503, "unavailable"}, {429, "rate_limited"}, {400, "invalid"}, {400, "folgelauf_ungueltig"}, {409, "busy"}} {
		f := sofortBed(t, jetztAktiv, "fern")
		attachPanel(t, f.engine(), nil) // fern braucht ein Bedienfeld (SEC R4 B1)
		c := f.claimServer(t)
		c.status, c.class = tc.status, tc.class
		out := f.run(t)
		if out.SofortUngueltig || out.Err == nil {
			t.Fatalf("%d %s: %+v", tc.status, tc.class, out)
		}
		f.run(t)
		if c.count() != 2 {
			t.Fatalf("%d %s: kein erneuter Versuch (%d)", tc.status, tc.class, c.count())
		}
		if log, _ := os.ReadFile(filepath.Join(f.bed.st.Root, "runner.log")); len(log) != 0 {
			t.Fatalf("%d %s: Log %q", tc.status, tc.class, log)
		}
	}
}

func TestLogSofortstartCodeIstFest(t *testing.T) {
	if LogSofortstart != 12 {
		t.Fatal(LogSofortstart)
	}
	l := &Logger{Root: t.TempDir()}
	if err := l.Write(LogSofortstart, 1); err != nil {
		t.Fatal(err)
	}
	if l.Write(LogSofortstart+1, 1) != ErrProtocol {
		t.Fatal("Logcode über LogSofortstart angenommen")
	}
	raw, _ := os.ReadFile(filepath.Join(l.Root, "runner.log"))
	if string(raw) != "12 1\n" {
		t.Fatalf("%q", raw)
	}
}

// Die Schleife selbst (Run): Der Claim geht mit dem Modus hinaus; ein 400 sofort_ungueltig lädt die Konfiguration neu
// (ein zweiter Abruf von /config), und danach folgt innerhalb der Sperre kein weiterer Sofort-Claim.
func TestRunSofortHoltMitModusUndLaedtNachDem400DieConfigNeu(t *testing.T) {
	f := sofortBed(t, jetztAktiv, "fern")
	b := f.bed
	attachPanel(t, f.engine(), nil) // fern braucht ein Bedienfeld (SEC R4 B1)
	if err := b.st.Save("manifest", b.engine.bundle); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var bodies []string
	configs := 0
	b.engine.API = l1API(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/heartbeat"):
			io.WriteString(w, `{"cancel":[],"manifest_seq_current":42}`)
		case strings.HasSuffix(r.URL.Path, "/config"):
			mu.Lock()
			configs++
			mu.Unlock()
			io.WriteString(w, configJSON(`,"sofortstart":"aus"`))
		case strings.HasSuffix(r.URL.Path, "/jobs/claim"):
			raw, _ := io.ReadAll(r.Body)
			mu.Lock()
			bodies = append(bodies, string(raw))
			mu.Unlock()
			w.WriteHeader(400)
			io.WriteString(w, `{"error":{"class":"sofort_ungueltig","message":"Fehler."}}`)
		default:
			w.WriteHeader(503)
			io.WriteString(w, `{"error":{"class":"unavailable","message":"unavailable"}}`)
		}
	})
	b.engine.Log = &Logger{Root: b.st.Root}
	b.engine.Version = "test"
	ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
	defer cancel()
	if err := b.engine.Run(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 1 || bodies[0] != bodyFern {
		t.Fatalf("Claims: %q", bodies)
	}
	if configs < 2 {
		t.Fatalf("Konfiguration nicht neu geladen: %d Abrufe", configs)
	}
}

func TestRunSchalterAusHoltNichtAb(t *testing.T) {
	f := sofortBed(t, jetztAktiv, "aus")
	b := f.bed
	if err := b.st.Save("manifest", b.engine.bundle); err != nil {
		t.Fatal(err)
	}
	var claims atomic.Int32
	b.engine.API = l1API(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/heartbeat"):
			io.WriteString(w, `{"cancel":[],"manifest_seq_current":42}`)
		case strings.HasSuffix(r.URL.Path, "/jobs/claim"):
			claims.Add(1)
			w.WriteHeader(204)
		default:
			w.WriteHeader(503)
			io.WriteString(w, `{"error":{"class":"unavailable","message":"unavailable"}}`)
		}
	})
	b.engine.Version = "test"
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	if err := b.engine.Run(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	if claims.Load() != 0 {
		t.Fatalf("Claim bei Schalter aus: %d", claims.Load())
	}
}

// --- Frist der Rückfrage ----------------------------------------------------------------------------------------------

// Frist = min(Rest der Startfrist, 600 s), mindestens 5 s, sonst sofort ablehnen.
func TestSofortFristTabelle(t *testing.T) {
	for _, tc := range []struct {
		rest time.Duration
		s    int
		ok   bool
	}{
		{time.Hour, 600, true},
		{10*time.Minute + time.Second, 600, true},
		{10 * time.Minute, 600, true},
		{9*time.Minute + 59*time.Second, 599, true},
		{9*time.Minute + 59*time.Second + 900*time.Millisecond, 599, true}, // abgerundet, nie länger als die Startfrist
		{30 * time.Second, 30, true},
		{6 * time.Second, 6, true},
		{5*time.Second + 999*time.Millisecond, 5, true},
		{5 * time.Second, 5, true},
		{4*time.Second + 999*time.Millisecond, 0, false},
		{time.Second, 0, false},
		{0, 0, false},
		{-time.Second, 0, false},
	} {
		s, ok := sofortFrist(tc.rest)
		if s != tc.s || ok != tc.ok {
			t.Errorf("sofortFrist(%v) = %d, %t; erwartet %d, %t", tc.rest, s, ok, tc.s, tc.ok)
		}
	}
}

// --- bestaetigen --------------------------------------------------------------------------------------------------------

// Wahl 0 „Starten“ startet den Lauf, mit fester Rückfrage: Titel aus dem Pin, fester Text, zwei feste Knöpfe, Frist 600 s.
func TestBestaetigenStartenStartetMitFesterRueckfrage(t *testing.T) {
	f := sofortBed(t, jetztAktiv, "bestaetigen")
	c, j := f.job(t)
	j.Input = json.RawMessage(`{"titel":"Fremd","text":"Böse","sofort":"fern","optionen":["Ja"]}`)
	p := attachPanel(t, f.engine(), antwortet(f.engine, 0))
	out := f.run(t)
	if out.Sofort == nil || out.Sofort.Modus != "bestaetigen" || out.Folgelauf != nil {
		t.Fatalf("%+v", out)
	}
	if r := f.lastResult(t); r.End != "ok" || len(f.bed.launches) != 1 || c.started.Load() != 1 {
		t.Fatalf("Lauf: %+v, Starts %d", r, len(f.bed.launches))
	}
	q := p.frage(t)
	if q.Titel != "demo" || q.Text != "demo soll jetzt auf diesem PC laufen." || !reflect.DeepEqual(q.Optionen, []string{"Starten", "Ablehnen"}) || q.FristS != 600 {
		t.Fatalf("Rückfrage: %+v", q)
	}
	if !strings.HasPrefix(q.ID, "sofort-") {
		t.Fatalf("ID: %q", q.ID)
	}
	if p.hinweisCount() != 0 {
		t.Fatal("Fernstart-Hinweis im Modus bestaetigen")
	}
}

// Der Titel kommt aus dem Manifest-Pin (höchstens 40 Zeichen), nie aus der Eingabe; der Text nennt genau diesen Titel.
func TestBestaetigenTitelAusDemPinBegrenzt(t *testing.T) {
	f := sofortBed(t, jetztAktiv, "bestaetigen")
	lang := strings.Repeat("abcdefghij", 5)
	f.renamePin(lang)
	_, j := f.job(t)
	j.Pin = lang
	p := attachPanel(t, f.engine(), antwortet(f.engine, 1))
	f.run(t)
	q := p.frage(t)
	if q.Titel != lang[:40] || q.Text != lang[:40]+" soll jetzt auf diesem PC laufen." {
		t.Fatalf("Rückfrage: %+v", q)
	}
	if len(f.bed.launches) != 0 {
		t.Fatal("Start nach Ablehnen")
	}
}

func TestBestaetigenKeinStartOhneBestaetigung(t *testing.T) {
	for _, tc := range []struct {
		name  string
		onQ   func(f *sofortSetup) func(q pipe.Message)
		after func(t *testing.T, f *sofortSetup, p *fakePanel) // nach Eintreffen der Frage, vor dem Warten
	}{
		{"Ablehnen", func(f *sofortSetup) func(q pipe.Message) { return antwortet(f.engine, 1) }, nil},
		{"Wahl null (Abbruch der Frage über die Pipe)", func(f *sofortSetup) func(q pipe.Message) {
			return func(pipe.Message) { f.engine().Questions.Cancel() }
		}, nil},
		{"Halt während der Frage", func(f *sofortSetup) func(q pipe.Message) {
			return func(pipe.Message) { mustHalt(t, f.engine(), "angehalten", time.Time{}) }
		}, nil},
		{"Pause während der Frage", func(f *sofortSetup) func(q pipe.Message) {
			return func(pipe.Message) { mustHalt(t, f.engine(), "pausiert", time.Time{}) }
		}, nil},
		{"Pause über die Pipe-Eingabe während der Frage", func(f *sofortSetup) func(q pipe.Message) {
			return func(pipe.Message) {
				if err := f.engine().Pause(15); err != nil {
					t.Error(err)
				}
			}
		}, nil},
		{"Trennung des Bedienfelds während der Frage", func(f *sofortSetup) func(q pipe.Message) { return nil }, func(t *testing.T, f *sofortSetup, p *fakePanel) { p.detach() }},
		{"Halt und gleich wieder Weiter während der Frage", func(f *sofortSetup) func(q pipe.Message) {
			return func(pipe.Message) {
				mustHalt(t, f.engine(), "angehalten", time.Time{})
				mustHalt(t, f.engine(), "arbeitet", time.Time{})
			}
		}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := sofortBed(t, jetztAktiv, "bestaetigen")
			c, _ := f.job(t)
			p := attachPanel(t, f.engine(), tc.onQ(f))
			l := f.start()
			p.waitFrage(t)
			if tc.after != nil {
				tc.after(t, f, p)
			}
			l.wait(t)
			r := f.lastResult(t)
			if r.End != "refused" || r.Detail != "nicht_bestaetigt" || len(f.bed.launches) != 0 || c.started.Load() != 0 {
				t.Fatalf("%+v, Starts %d, Start-Anfragen %d", r, len(f.bed.launches), c.started.Load())
			}
		})
	}
}

// Die Frist: Läuft die Rückfrage ohne Antwort ab, endet der Auftrag mit nicht_bestaetigt, ohne Start. Die Frist der
// Rückfrage ist der Rest der Startfrist des Auftrags (hier gut fünf Sekunden), nicht die vollen 600 s.
func TestBestaetigenFristAblaufEndetOhneStart(t *testing.T) {
	f := sofortBed(t, jetztAktiv, "bestaetigen")
	c, j := f.job(t)
	j.StartBy = time.Now().Add(7 * time.Second).Truncate(time.Second).UTC().Format(time.RFC3339)
	p := attachPanel(t, f.engine(), nil)
	l := f.start()
	p.waitFrage(t)
	if q := p.frage(t); q.FristS < 5 || q.FristS > 7 {
		t.Fatalf("Frist der Rückfrage: %d s", q.FristS)
	}
	l.wait(t)
	r := f.lastResult(t)
	if r.End != "refused" || r.Detail != "nicht_bestaetigt" || len(f.bed.launches) != 0 || c.started.Load() != 0 {
		t.Fatalf("%+v", r)
	}
}

// Bleibt weniger als fünf Sekunden Startfrist, wird sofort abgelehnt, ohne die Rückfrage zu zeigen.
func TestBestaetigenZuWenigFristLehntSofortAb(t *testing.T) {
	f := sofortBed(t, jetztAktiv, "bestaetigen")
	c, j := f.job(t)
	j.StartBy = time.Now().Add(4500 * time.Millisecond).Truncate(time.Second).UTC().Format(time.RFC3339)
	p := attachPanel(t, f.engine(), antwortet(f.engine, 0))
	f.run(t)
	if p.frageCount() != 0 {
		t.Fatal("Rückfrage trotz zu kurzer Frist")
	}
	if r := f.lastResult(t); r.End != "refused" || r.Detail != "nicht_bestaetigt" || len(f.bed.launches) != 0 || c.started.Load() != 0 {
		t.Fatalf("%+v", r)
	}
}

// Halt oder Pause vor der Rückfrage (zwischen Abholung und Start): keine Rückfrage, kein Start.
func TestBestaetigenHaltVorDerRueckfrage(t *testing.T) {
	for _, tc := range []struct {
		name  string
		steps func(t *testing.T, e *Engine)
		want  string // Ergebnis; leer: kein Ergebnis (Auftrag wird nicht angefasst)
	}{
		{"Halt", func(t *testing.T, e *Engine) { mustHalt(t, e, "angehalten", time.Time{}) }, ""},
		{"Pause", func(t *testing.T, e *Engine) { mustHalt(t, e, "pausiert", time.Time{}) }, ""},
		{"Halt und Weiter (Version geändert)", func(t *testing.T, e *Engine) {
			mustHalt(t, e, "angehalten", time.Time{})
			mustHalt(t, e, "arbeitet", time.Time{})
		}, "nicht_bestaetigt"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := sofortBed(t, jetztAktiv, "bestaetigen")
			c, _ := f.job(t)
			p := attachPanel(t, f.engine(), antwortet(f.engine, 0))
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			out := f.engine().claimRound(ctx)
			if out.Job == nil || out.Sofort == nil {
				t.Fatalf("%+v", out)
			}
			tc.steps(t, f.engine())
			if err := f.engine().adhocWith(ctx, *out.Job, out.Folgelauf, out.Sofort); err != nil {
				t.Fatal(err)
			}
			if p.frageCount() != 0 || len(f.bed.launches) != 0 || c.started.Load() != 0 {
				t.Fatalf("Rückfrage %d, Starts %d", p.frageCount(), len(f.bed.launches))
			}
			res := f.bed.st.Journal().Results
			if tc.want == "" {
				if len(res) != 0 {
					t.Fatalf("%+v", res)
				}
				return
			}
			if len(res) != 1 || res[0].End != "refused" || res[0].Detail != tc.want {
				t.Fatalf("%+v", res)
			}
		})
	}
}

// Ein Auftrag nach Abholung und Antwort startet nicht, wenn Halt oder Pause dazwischen lagen: Halt-Prüfung direkt
// vor dem Spawn (wie beim Folgelauf).
func TestSofortHaltZwischenAntwortUndSpawnGilt(t *testing.T) {
	for _, mode := range []string{"bestaetigen", "fern"} {
		for _, steps := range []string{"Halt", "Halt und Weiter"} {
			t.Run(mode+"/"+steps, func(t *testing.T) {
				f := sofortBed(t, jetztAktiv, mode)
				c, _ := f.job(t)
				var p *fakePanel
				if mode == "bestaetigen" {
					p = attachPanel(t, f.engine(), func(q pipe.Message) {
						f.engine().Questions.Answer(q.ID, 0)
					})
				} else {
					p = attachPanel(t, f.engine(), nil)
				}
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				out := f.engine().claimRound(ctx)
				if out.Job == nil || out.Sofort == nil {
					t.Fatalf("%+v", out)
				}
				mustHalt(t, f.engine(), "angehalten", time.Time{})
				if steps == "Halt und Weiter" {
					mustHalt(t, f.engine(), "arbeitet", time.Time{})
				}
				if err := f.engine().adhocWith(ctx, *out.Job, out.Folgelauf, out.Sofort); err != nil {
					t.Fatal(err)
				}
				if len(f.bed.launches) != 0 || c.started.Load() != 0 {
					t.Fatal("Start nach Halt")
				}
				if p != nil && p.frageCount() != 0 {
					t.Fatal("Rückfrage nach Halt")
				}
			})
		}
	}
}

// Die letzte Halt-Prüfung liegt direkt vor dem Spawn: Ein Halt mit Weiter, der erst während der Start-Anfrage an den
// Kern kommt (also nach Rückfrage und Hinweis), verhindert den Start trotzdem.
func TestSofortHaltWaehrendDerStartAnfrageVerhindertDenSpawn(t *testing.T) {
	for _, mode := range []string{"bestaetigen", "fern"} {
		t.Run(mode, func(t *testing.T) {
			f := sofortBed(t, jetztAktiv, mode)
			c, _ := f.job(t)
			c.set(func(c *claimSrv) {
				c.onStart = func() {
					mustHalt(t, f.engine(), "angehalten", time.Time{})
					mustHalt(t, f.engine(), "arbeitet", time.Time{})
				}
			})
			attachPanel(t, f.engine(), antwortet(f.engine, 0))
			f.run(t)
			if c.started.Load() != 1 {
				t.Fatalf("Start-Anfragen: %d", c.started.Load())
			}
			if r := f.lastResult(t); r.End != "cancelled" || len(f.bed.launches) != 0 {
				t.Fatalf("%+v, Starts %d", r, len(f.bed.launches))
			}
		})
	}
}

// sofortModus gilt nur für ein Gerät, das allein wegen des Leerlaufs nicht bereit ist: nie für ein bereites, nie bei
// anderen Gründen, auch wenn die Schleife es schon geprüft hat (Sitzung kann sich zwischen den Blicken ändern).
func TestSofortModusNurWennAlleinDerLeerlaufFehlt(t *testing.T) {
	for _, tc := range []struct {
		name  string
		s     Session
		setup func(f *sofortSetup)
		want  string
	}{
		{"nur der Leerlauf fehlt", jetztAktiv, nil, "fern"},
		{"Gerät bereit", Session{Active: true, Account: "own", Idle: 10 * time.Minute}, nil, ""},
		{"Umgebung manipuliert", jetztAktiv, func(f *sofortSetup) {
			if err := os.WriteFile(filepath.Join(f.bed.envDir, "runtime", "python.exe"), []byte("evil"), 0o600); err != nil {
				t.Fatal(err)
			}
		}, ""},
		{"Sitzung gesperrt", Session{Active: true, Account: "own", Locked: true}, nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := sofortBed(t, tc.s, "fern")
			attachPanel(t, f.engine(), nil) // fern braucht ein Bedienfeld (SEC R4 B1)
			if tc.setup != nil {
				tc.setup(f)
			}
			if got, _ := f.engine().sofortModus(); got != tc.want {
				t.Fatalf("sofortModus = %q, erwartet %q", got, tc.want)
			}
		})
	}
}

// Ohne gültige Sitzung kein Start und keine Rückfrage: nach Abholung gilt localStartRefusal mit Sperre.
func TestSofortSitzungNachAbholungIstAccount(t *testing.T) {
	for _, mode := range []string{"bestaetigen", "fern"} {
		for name, s := range map[string]Session{
			"Konto wechselt":     {Active: true, Account: "fremd"},
			"Sitzung endet":      {Account: "own"},
			"Sitzung gesperrt":   {Active: true, Account: "own", Locked: true},
			"Sitzung ohne Konto": {Active: true},
		} {
			t.Run(mode+"/"+name, func(t *testing.T) {
				f := sofortBed(t, jetztAktiv, mode)
				c, _ := f.job(t)
				p := attachPanel(t, f.engine(), antwortet(f.engine, 0))
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				out := f.engine().claimRound(ctx)
				if out.Job == nil || out.Sofort == nil {
					t.Fatalf("%+v", out)
				}
				f.box.set(s)
				if err := f.engine().adhocWith(ctx, *out.Job, out.Folgelauf, out.Sofort); err != nil {
					t.Fatal(err)
				}
				if r := f.lastResult(t); r.End != "refused" || r.Detail != "account" || len(f.bed.launches) != 0 || c.started.Load() != 0 {
					t.Fatalf("%+v", r)
				}
				if p.frageCount() != 0 || p.hinweisCount() != 0 {
					t.Fatal("Rückfrage oder Hinweis ohne gültige Sitzung")
				}
			})
		}
	}
}

// Wechselt die Sitzung WÄHREND der Rückfrage, gilt trotz „Starten“ die Startregel beim Spawn: account, kein Start.
func TestBestaetigenSitzungWechseltWaehrendDerFrage(t *testing.T) {
	for name, s := range map[string]Session{
		"Konto wechselt":   {Active: true, Account: "fremd"},
		"Sitzung gesperrt": {Active: true, Account: "own", Locked: true},
	} {
		t.Run(name, func(t *testing.T) {
			f := sofortBed(t, jetztAktiv, "bestaetigen")
			f.job(t)
			attachPanel(t, f.engine(), func(q pipe.Message) {
				f.box.set(s)
				f.engine().Questions.Answer(q.ID, 0)
			})
			f.run(t)
			if r := f.lastResult(t); r.End != "refused" || r.Detail != "account" || len(f.bed.launches) != 0 {
				t.Fatalf("%+v", r)
			}
		})
	}
}

// Ohne Merkmal bleibt derselbe Auftrag unter der vollen Startregel (Gegenprobe zur Ausnahme).
func TestSofortMerkmalNurFuerDenGeholtenAuftrag(t *testing.T) {
	f := sofortBed(t, jetztAktiv, "fern")
	_, j := f.job(t)
	if err := f.engine().adhoc(context.Background(), *j); err != nil {
		t.Fatal(err)
	}
	if r := f.lastResult(t); r.End != "refused" || r.Detail != "idle" || len(f.bed.launches) != 0 {
		t.Fatalf("%+v", r)
	}
}

// --- fern ---------------------------------------------------------------------------------------------------------------

// fern startet ohne Rückfrage und ohne Geste; je Start genau ein Hinweis an das Bedienfeld.
func TestFernStartetOhneFrageMitGenauEinemHinweis(t *testing.T) {
	f := sofortBed(t, jetztAktiv, "fern")
	c, _ := f.job(t)
	p := attachPanel(t, f.engine(), antwortet(f.engine, 1))
	out := f.run(t)
	if out.Sofort == nil || out.Sofort.Modus != "fern" {
		t.Fatalf("%+v", out)
	}
	if r := f.lastResult(t); r.End != "ok" || len(f.bed.launches) != 1 || c.started.Load() != 1 {
		t.Fatalf("Lauf: %+v", r)
	}
	if p.frageCount() != 0 {
		t.Fatal("Rückfrage bei fern")
	}
	if p.hinweisCount() != 1 {
		t.Fatalf("Hinweise: %d", p.hinweisCount())
	}
	if h := p.hinweise[0]; h.Type != "hinweis" || h.Code != "fernstart" || h.Titel != "" || h.Text != "" || h.Pin != "" || h.ID != "" {
		t.Fatalf("Hinweis trägt mehr als den festen Code: %+v", h)
	}
	// Ein zweiter Start meldet erneut: je Start eine Blase.
	j2 := f.jobFor("demo")
	j2.JobID = "22222222-2222-4222-8222-222222222222"
	c.set(func(c *claimSrv) { c.job = j2 })
	f.run(t)
	if p.hinweisCount() != 2 || len(f.bed.launches) != 2 {
		t.Fatalf("zweiter Start: Hinweise %d, Starts %d", p.hinweisCount(), len(f.bed.launches))
	}
}

// SEC R4 B1 (S3): Ohne Bedienfeld holt der Läufer bei fern nichts ab. War es bei der Abholung da und ist vor dem Start
// weg, kommt der Hinweis nicht durch: Der Auftrag endet refused/nicht_bestaetigt, ohne Start und ohne runs/start.
func TestFernOhneBedienfeldStartetNicht(t *testing.T) {
	t.Run("kein Bedienfeld", func(t *testing.T) {
		f := sofortBed(t, jetztAktiv, "fern")
		c, _ := f.job(t)
		out := f.run(t)
		if out.Tried || out.Sofort != nil || len(f.bed.launches) != 0 || c.started.Load() != 0 {
			t.Fatalf("abgeholt oder gestartet ohne Bedienfeld: %+v", out)
		}
	})
	t.Run("Bedienfeld zwischen Abholung und Start getrennt", func(t *testing.T) {
		f := sofortBed(t, jetztAktiv, "fern")
		c, _ := f.job(t)
		p := attachPanel(t, f.engine(), nil)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		out := f.engine().claimRound(ctx)
		if out.Sofort == nil || out.Job == nil {
			t.Fatalf("keine Abholung: %+v", out)
		}
		p.detach()
		if err := f.engine().adhocWith(ctx, *out.Job, out.Folgelauf, out.Sofort); err != nil {
			t.Fatal(err)
		}
		r := f.lastResult(t)
		if r.End != "refused" || r.Detail != "nicht_bestaetigt" || len(f.bed.launches) != 0 || c.started.Load() != 0 {
			t.Fatalf("Lauf ohne Hinweis: %+v, Starts %d", r, len(f.bed.launches))
		}
	})
}

// Ohne Start kein Hinweis: Halt vor dem Start und Ablehnung wegen der Sitzung melden nichts.
func TestFernHinweisNurBeiEinemStart(t *testing.T) {
	t.Run("Halt vor dem Start", func(t *testing.T) {
		f := sofortBed(t, jetztAktiv, "fern")
		f.job(t)
		p := attachPanel(t, f.engine(), nil)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		out := f.engine().claimRound(ctx)
		mustHalt(t, f.engine(), "angehalten", time.Time{})
		if err := f.engine().adhocWith(ctx, *out.Job, out.Folgelauf, out.Sofort); err != nil {
			t.Fatal(err)
		}
		if p.hinweisCount() != 0 || len(f.bed.launches) != 0 {
			t.Fatalf("Hinweis %d, Starts %d", p.hinweisCount(), len(f.bed.launches))
		}
	})
	t.Run("Halt und Weiter vor dem Start", func(t *testing.T) {
		f := sofortBed(t, jetztAktiv, "fern")
		f.job(t)
		p := attachPanel(t, f.engine(), nil)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		out := f.engine().claimRound(ctx)
		mustHalt(t, f.engine(), "angehalten", time.Time{})
		mustHalt(t, f.engine(), "arbeitet", time.Time{})
		if err := f.engine().adhocWith(ctx, *out.Job, out.Folgelauf, out.Sofort); err != nil {
			t.Fatal(err)
		}
		if r := f.lastResult(t); r.End != "cancelled" || p.hinweisCount() != 0 || len(f.bed.launches) != 0 {
			t.Fatalf("%+v, Hinweis %d", r, p.hinweisCount())
		}
	})
}

// Halt und Anhalten bleiben bei fern erreichbar: Ein laufender Fernlauf endet mit dem Halt.
func TestFernHaltBeendetDenLaufendenLauf(t *testing.T) {
	f := sofortBed(t, jetztAktiv, "fern")
	f.job(t)
	attachPanel(t, f.engine(), nil) // fern braucht ein Bedienfeld (SEC R4 B1)
	started := make(chan struct{})
	f.bed.exit = func(w *io.PipeWriter) { close(started) } // Ausgabe bleibt offen: der Lauf hängt, bis Halt ihn beendet
	l := f.start()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("kein Start")
	}
	mustHalt(t, f.engine(), "angehalten", time.Time{})
	l.wait(t)
	if r := f.lastResult(t); r.End != "cancelled" {
		t.Fatalf("%+v", r)
	}
}

// Das Bedienfeld erfährt den Schalter dauerhaft über den Zustand: nur bei „fern“ trägt er `fernstart`.
func TestZustandTraegtFernstartNurBeiFern(t *testing.T) {
	for _, tc := range []struct {
		mode string
		want bool
	}{{"fern", true}, {"bestaetigen", false}, {"aus", false}, {"", false}} {
		f := sofortBed(t, jetztAktiv, tc.mode)
		got := panelRaw(t, f.engine(), `{"type":"status"}`)
		if got.Type != "zustand" || got.Fernstart != tc.want {
			t.Fatalf("Schalter %q: %+v", tc.mode, got)
		}
	}
}

func TestZustandMitFernstartBleibtOhneFeldBytegleich(t *testing.T) {
	f := sofortBed(t, jetztAktiv, "bestaetigen")
	raw, err := json.Marshal(f.engine().panelStatus())
	if err != nil || strings.Contains(string(raw), "fernstart") {
		t.Fatalf("%s %v", raw, err)
	}
	f.setSofortstart("fern")
	raw, err = json.Marshal(f.engine().panelStatus())
	if err != nil || !strings.Contains(string(raw), `"fernstart":true`) {
		t.Fatalf("%s %v", raw, err)
	}
}

// --- Ergebnisvokabular -------------------------------------------------------------------------------------------------

func TestRefusedNichtBestaetigtImVokabular(t *testing.T) {
	if ErrNichtBestaetigt.Error() != "refused/nicht_bestaetigt" {
		t.Fatal(ErrNichtBestaetigt)
	}
	r := refused(Result{}, ErrNichtBestaetigt)
	if r.End != "refused" || r.Detail != "nicht_bestaetigt" {
		t.Fatalf("%+v", r)
	}
	// Die Ursachen bleiben getrennt: nie als idle, account oder folgelauf melden.
	for _, other := range []error{ErrIdle, ErrAccount, ErrFolgelauf} {
		if refused(Result{}, other).Detail == "nicht_bestaetigt" {
			t.Fatalf("%v wird als nicht_bestaetigt gemeldet", other)
		}
	}
	// Der Läufer meldet am Draht nur `refused` mit diesem einen Detail: kein Feld des Ergebnisses ändert sich.
	raw := string(encode(r))
	if !strings.Contains(raw, `"detail":"nicht_bestaetigt"`) || strings.Contains(raw, "sofort") {
		t.Fatal(raw)
	}
}

// --- Wächter -----------------------------------------------------------------------------------------------------------

func parseNonTest(t *testing.T) map[string]*ast.File {
	t.Helper()
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", func(fi fs.FileInfo) bool { return !strings.HasSuffix(fi.Name(), "_test.go") }, 0)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]*ast.File{}
	for _, pkg := range pkgs {
		for name, f := range pkg.Files {
			files[filepath.Base(name)] = f
		}
	}
	if len(files) == 0 {
		t.Fatal("keine Quellen")
	}
	return files
}

// callsOf liefert je Aufruf von `.<name>(` oder `<name>(` die Fundstelle "datei:Funktion".
func callsOf(files map[string]*ast.File, name string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(s string) {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for fname, f := range files {
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			ast.Inspect(fn, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				switch fun := call.Fun.(type) {
				case *ast.SelectorExpr:
					if fun.Sel.Name == name {
						add(fname + ":" + fn.Name.Name)
					}
				case *ast.Ident:
					if fun.Name == name {
						add(fname + ":" + fn.Name.Name)
					}
				}
				return true
			})
		}
	}
	return out
}

func gleicheMenge(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	seen := map[string]int{}
	for _, g := range got {
		seen[g]++
	}
	for _, w := range want {
		seen[w]--
	}
	for _, n := range seen {
		if n != 0 {
			return false
		}
	}
	return true
}

// Wächter (wie bei Invariante 31): Das Merkmal „über den Sofort-Claim abgeholt“ (sofortRunKey im Kontext, Wert = Modus)
// setzt allein adhocWith in engine.go. Es lebt nur im Arbeitsspeicher: Kein persistierter oder gesendeter Typ trägt es.
func TestWaechterNurAdhocWithSetztSofortMerkmal(t *testing.T) {
	files := parseNonTest(t)
	setters := []string{}
	permitSeen := false
	mentions := func(n ast.Node) bool {
		found := false
		ast.Inspect(n, func(x ast.Node) bool {
			if id, ok := x.(*ast.Ident); ok && (id.Name == "sofortPermit" || id.Name == "sofortRunKey" || id.Name == "sofortClaim") {
				found = true
			}
			return !found
		})
		return found
	}
	for fname, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.FuncDecl:
				ast.Inspect(x, func(y ast.Node) bool {
					call, ok := y.(*ast.CallExpr)
					if !ok {
						return true
					}
					if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "WithValue" && len(call.Args) == 3 {
						if lit, ok := call.Args[1].(*ast.CompositeLit); ok {
							if id, ok := lit.Type.(*ast.Ident); ok && id.Name == "sofortRunKey" {
								setters = append(setters, fname+":"+x.Name.Name)
							}
						}
					}
					return true
				})
			case *ast.TypeSpec:
				st, ok := x.Type.(*ast.StructType)
				if !ok {
					return true
				}
				persisted := map[string]bool{"Bundle": true, "Journal": true, "haltState": true, "Result": true, "Job": true, "Config": true, "folgelaufFreigabe": true, "Manifest": true, "Pin": true}
				for _, fld := range st.Fields.List {
					if x.Name.Name == "sofortPermit" || x.Name.Name == "sofortClaim" {
						if x.Name.Name == "sofortPermit" {
							permitSeen = true
						}
						if fld.Tag != nil {
							t.Errorf("%s trägt ein Tag: %s", x.Name.Name, fld.Tag.Value)
						}
						for _, name := range fld.Names {
							if x.Name.Name == "sofortPermit" && name.IsExported() {
								t.Errorf("sofortPermit hat ein exportiertes Feld: %s", name.Name)
							}
						}
						continue
					}
					if persisted[x.Name.Name] && mentions(fld.Type) {
						t.Errorf("Typ %s trägt das Sofort-Merkmal als Feld", x.Name.Name)
					}
				}
			}
			return true
		})
	}
	if !gleicheMenge(setters, []string{"engine.go:adhocWith"}) {
		t.Fatalf("Sofort-Merkmal wird außerhalb von adhocWith gesetzt: %v", setters)
	}
	if !permitSeen {
		t.Fatal("sofortPermit nicht gefunden")
	}
	// Der Wert ist der Modus; sofortRunKey selbst hat keinen Inhalt.
	for _, name := range []string{"sofortRunKey"} {
		found := false
		for _, f := range files {
			ast.Inspect(f, func(n ast.Node) bool {
				if ts, ok := n.(*ast.TypeSpec); ok && ts.Name.Name == name {
					st, ok := ts.Type.(*ast.StructType)
					found = ok && len(st.Fields.List) == 0
				}
				return true
			})
		}
		if !found {
			t.Errorf("%s ist kein leerer Strukturtyp", name)
		}
	}
}

// Am Draht gibt es nur zwei Stellen mit „sofort“: den Claim-Body (`sofort`) und das Config-Feld (`sofortstart`). Kein Feld
// des Auftrags, des Ergebnisses, des Journals oder des Zustands trägt es (Punkt 8 der Vereinbarung mit dem Kern).
func TestWaechterSofortNurAnZweiStellenAmDraht(t *testing.T) {
	files := parseNonTest(t)
	allowed := map[string]string{"claimSofortBody.Sofort": `json:"sofort"`, "Config.Sofortstart": `json:"sofortstart,omitempty"`}
	got := map[string]string{}
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			ts, ok := n.(*ast.TypeSpec)
			if !ok {
				return true
			}
			st, ok := ts.Type.(*ast.StructType)
			if !ok {
				return true
			}
			for _, fld := range st.Fields.List {
				if fld.Tag != nil && strings.Contains(strings.ToLower(fld.Tag.Value), "sofort") {
					for _, name := range fld.Names {
						got[ts.Name.Name+"."+name.Name] = strings.Trim(fld.Tag.Value, "`")
					}
				}
			}
			return true
		})
	}
	if !reflect.DeepEqual(got, allowed) {
		t.Fatalf("json-Felder mit „sofort“: %v", got)
	}
}

// Wer den Sofort-Claim sendet und den Hinweis meldet, steht fest; neue Aufrufer oder Setzer sind ein Gate-Befund.
func TestWaechterSofortAufrufer(t *testing.T) {
	files := parseNonTest(t)
	for name, want := range map[string][]string{
		"ClaimSofort":      {"halt.go:apiClaim"},
		"claimWith":        {"halt.go:claim", "folgelauf.go:claimRound", "sofortstart.go:claimSofortRound"},
		"Notify":           {"sofortstart.go:sofortFernHinweis"},
		"isSofortRun":      {"engine.go:executeReserved"},
		"claimSofortRound": {"folgelauf.go:claimRound"},
		"sofortModus":      {"sofortstart.go:claimSofortRound"},
		"sofortFrist":      {"sofortstart.go:sofortBestaetigen"},
	} {
		if got := callsOf(files, name); !gleicheMenge(got, want) {
			t.Errorf("Aufrufer von %s: %v, erlaubt %v", name, got, want)
		}
	}
	// readyWith(…, true) lässt allein den Leerlauf aus: genau der Folgelauf und der Sofort-Claim dürfen es.
	var calls []string
	for fname, f := range files {
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			ast.Inspect(fn, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || sel.Sel.Name != "readyWith" || len(call.Args) != 3 {
					return true
				}
				if id, ok := call.Args[2].(*ast.Ident); ok && id.Name == "true" {
					calls = append(calls, fname+":"+fn.Name.Name)
				}
				return true
			})
		}
	}
	if !gleicheMenge(calls, []string{"folgelauf.go:claimBody", "sofortstart.go:sofortModus"}) {
		t.Errorf("readyWith(…, true) in %v", calls)
	}
}
