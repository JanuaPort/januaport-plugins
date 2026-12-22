package client

import (
	"context"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/testfixture"
)

// JanuaPort/januaport#1649 A, Läuferteil: Ein Mensch gibt am Gerät genau EINEN nächsten Lauf eines Pins frei. Diesen
// holt der Läufer ohne Leerlaufbedingung ab, längstens 10 Minuten lang. Alle anderen Bedingungen bleiben: aktive
// Sitzung, Konto, Halt, Pause, Not-Aus und verifizierte Umgebung. Die Freigabe lebt nur im Arbeitsspeicher.
// SEC-Planreview: Claim-Körper mit `seit` (A1), kein Scharfschalten während eigener Läufe (A2), Sitzungswechsel löscht
// (A3), nur Pins aus dem Feld `folgelauf` des App-Manifests (A4), eigene Endklasse refused/folgelauf (H4/A5).

const folgeJSON = `{"type":"folgelauf","app":"kasse","pin":"demo"}`

var folgeStart = time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)

// folgeClock ist die injizierte Uhr des Läufers (Engine.uhr).
type folgeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *folgeClock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *folgeClock) Add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

type folgeSetup struct {
	bed    *bed
	clock  *folgeClock
	kasse  App // skripte demo, anderer_pin; folgelauf demo
	lager  App // skripte demo; kein Feld folgelauf (deny by default)
	kaputt App // folgelauf nennt einen Pin außerhalb von skripte: ungültiges Feld
}

func appManifestJSON(name, folgelauf string) []byte {
	m := `{"name":"` + name + `","fenster":"pc","modus":"b","teams":[],"werkzeuge":[],"skripte":["demo","anderer_pin"]`
	if folgelauf != "" {
		m += `,"folgelauf":` + folgelauf
	}
	return []byte(m + `}`)
}

func (f *folgeSetup) prepare(name, folgelauf string) App {
	f.bed.t.Helper()
	files := goodApp()
	files["jnpt.app.json"] = appManifestJSON(name, folgelauf)
	commit, raw := testfixture.PackageAt("apps/"+name, files, "")
	app := App{Name: name, Commit: commit, Path: "apps/" + name}
	if err := NewAppStore(f.bed.st).Prepare(raw, app); err != nil {
		f.bed.t.Fatal(err)
	}
	return app
}

// signApps signiert das Manifest neu, mit genau diesen Apps (nil: Feld apps fehlt, wie im alten Vertrag).
func (f *folgeSetup) signApps(apps []App, contract int) SignedManifest {
	f.bed.t.Helper()
	m, err := ParseManifest(f.bed.engine.bundle.Manifest.Envelope.Manifest)
	if err != nil {
		f.bed.t.Fatal(err)
	}
	if apps == nil {
		m.Apps = nil
	} else {
		// Das Manifest verlangt die Apps nach Namen sortiert (validApps).
		sorted := slices.SortedFunc(slices.Values(apps), func(a, b App) int { return strings.Compare(a.Name, b.Name) })
		m.Apps = &sorted
	}
	m.Contract = contract
	signed, cred := l1Sign(f.bed.t, encode(m), m.DeviceID)
	f.bed.engine.Credential = cred
	return signed
}

func (f *folgeSetup) useApps(apps ...App) {
	f.bed.t.Helper()
	f.bed.engine.bundle.Manifest.Envelope = f.signApps(apps, WindowsContract)
}

// folgeBed ist ein Windows-Gerät im Leerlaufmodus (10 min), dessen Kern den Body versteht (Config.Folgelauf) und
// dessen verifiziertes Manifest die Apps kasse und lager (mit versiegeltem Paket) und den Pin demo trägt.
func folgeBed(t *testing.T, s Session) *folgeSetup {
	t.Helper()
	b := pipeBed(t)
	b.engine.Config.StartPolicy.Mode = "idle"
	b.engine.Config.StartPolicy.IdleMinutes = 10
	b.engine.Config.Folgelauf = true
	b.engine.bundle.Config = b.engine.Config
	b.session = s
	c := &folgeClock{t: folgeStart}
	b.engine.uhr = c.Now
	f := &folgeSetup{bed: b, clock: c}
	f.kasse = f.prepare("kasse", `["demo"]`)
	f.lager = f.prepare("lager", "")
	f.kaputt = f.prepare("kaputt", `["fremd"]`)
	f.useApps(f.kasse, f.lager, f.kaputt)
	return f
}

func (f *folgeSetup) setCapability(on bool) {
	f.bed.engine.mu.Lock()
	f.bed.engine.Config.Folgelauf = on
	f.bed.engine.bundle.Config.Folgelauf = on
	f.bed.engine.mu.Unlock()
}

func (f *folgeSetup) freigabe() (folgelaufFreigabe, bool) {
	f.bed.engine.mu.Lock()
	defer f.bed.engine.mu.Unlock()
	if f.bed.engine.folge == nil {
		return folgelaufFreigabe{}, false
	}
	return *f.bed.engine.folge, true
}

func (f *folgeSetup) gib(t *testing.T) {
	t.Helper()
	if got := panelRaw(t, f.bed.engine, folgeJSON); got.Type != "zustand" || got.Folgelauf == nil {
		t.Fatal("Vorbedingung: Freigabe wird angenommen", got)
	}
}

var jetztAktiv = Session{Active: true, Account: "own"}

func TestFolgelaufAnnahmeTabelle(t *testing.T) {
	for _, tc := range []struct {
		name  string
		s     Session
		setup func(f *folgeSetup)
		raw   string // abweichender Rahmen
		ok    bool
	}{
		{"Mensch klickt eben (Eingabe vor 0 s, Leerlauf null)", jetztAktiv, nil, "", true},
		{"Eingabe vor genau 3 s", Session{Active: true, Account: "own", Idle: 3 * time.Second}, nil, "", true},
		{"Eingabe vor 3,1 s", Session{Active: true, Account: "own", Idle: 3100 * time.Millisecond}, nil, "", false},
		{"Eingabe vor 10 Minuten", Session{Active: true, Account: "own", Idle: 10 * time.Minute}, nil, "", false},
		{"Halt", jetztAktiv, func(f *folgeSetup) { mustHalt(t, f.bed.engine, "angehalten", time.Time{}) }, "", false},
		{"Pause", jetztAktiv, func(f *folgeSetup) { mustHalt(t, f.bed.engine, "pausiert", time.Time{}) }, "", false},
		{"belegt (Lauf)", jetztAktiv, func(f *folgeSetup) { f.bed.engine.runMu.Lock(); t.Cleanup(f.bed.engine.runMu.Unlock) }, "", false},
		{"reserviert (Zulassung, eigener Auftrag claimed)", jetztAktiv, func(f *folgeSetup) { f.bed.engine.admission.Lock(); t.Cleanup(f.bed.engine.admission.Unlock) }, "", false},
		{"Setup wird gerade gestartet", jetztAktiv, func(f *folgeSetup) {
			f.bed.engine.mu.Lock()
			f.bed.engine.panelPending = true
			f.bed.engine.mu.Unlock()
		}, "", false},
		{"fremdes Konto", Session{Active: true, Account: "fremd"}, nil, "", false},
		{"kein Konto", Session{Active: true}, nil, "", false},
		{"keine Sitzung", Session{Account: "own"}, nil, "", false},
		{"Sitzung gesperrt", Session{Active: true, Account: "own", Locked: true}, nil, "", false},
		{"Konto in anderer Schreibweise", Session{Active: true, Account: "OWN"}, nil, "", true},
		{"Fähigkeit des Kerns fehlt", jetztAktiv, func(f *folgeSetup) { f.setCapability(false) }, "", false},
		{"Sitzung nicht lesbar", jetztAktiv, func(f *folgeSetup) {
			f.bed.engine.Session = func() (Session, error) { return Session{}, errors.New("WTS") }
		}, "", false},
		// A4: nur Pins, die die App im Feld folgelauf ihres Manifests deklariert (deny by default)
		{"Pin steht in skripte, aber nicht in folgelauf", jetztAktiv, nil, `{"type":"folgelauf","app":"kasse","pin":"anderer_pin"}`, false},
		{"Pin unbekannt", jetztAktiv, nil, `{"type":"folgelauf","app":"kasse","pin":"gibt_es_nicht"}`, false},
		{"App ohne Feld folgelauf", jetztAktiv, nil, `{"type":"folgelauf","app":"lager","pin":"demo"}`, false},
		{"App mit ungültigem Feld folgelauf", jetztAktiv, nil, `{"type":"folgelauf","app":"kaputt","pin":"fremd"}`, false},
		{"App mit ungültigem Feld, Pin aus skripte", jetztAktiv, nil, `{"type":"folgelauf","app":"kaputt","pin":"demo"}`, false},
		{"App nicht im Manifest", jetztAktiv, nil, `{"type":"folgelauf","app":"unbekannt","pin":"demo"}`, false},
		{"App im Manifest entzogen", jetztAktiv, func(f *folgeSetup) { f.useApps(f.lager, f.kaputt) }, "", false},
		{"Manifest ohne Apps (alter Vertrag)", jetztAktiv, func(f *folgeSetup) { f.bed.engine.bundle.Manifest.Envelope = f.signApps(nil, 3) }, "", false},
		{"Manifest unverifiziert", jetztAktiv, func(f *folgeSetup) { f.bed.engine.bundle.Manifest.Envelope.Sig = "broken" }, "", false},
		{"Manifest leer", jetztAktiv, func(f *folgeSetup) { f.bed.engine.bundle.Manifest.Envelope = SignedManifest{} }, "", false},
		{"Siegel der App fehlt", jetztAktiv, func(f *folgeSetup) {
			if err := os.Remove(filepath.Join(f.bed.st.Root, sealName(f.kasse))); err != nil {
				t.Fatal(err)
			}
		}, "", false},
		{"Datei der App verändert", jetztAktiv, func(f *folgeSetup) {
			p := filepath.Join(f.bed.st.Root, "apps", "kasse", f.kasse.Commit, "app.js")
			if err := os.WriteFile(p, []byte("evil()"), 0o600); err != nil {
				t.Fatal(err)
			}
		}, "", false},
		{"Konfiguration ohne Vertrag 5", jetztAktiv, func(f *folgeSetup) { f.bed.engine.bundle.Config.Contract = 3 }, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := folgeBed(t, tc.s)
			if tc.setup != nil {
				tc.setup(f)
			}
			raw := folgeJSON
			if tc.raw != "" {
				raw = tc.raw
			}
			got := panelRaw(t, f.bed.engine, raw)
			fg, has := f.freigabe()
			if !tc.ok {
				if got.Type != "fehler" || got.Code != "abgewiesen" || has {
					t.Fatalf("Freigabe trotz Ablehnungsgrund: %+v %+v", got, fg)
				}
				return
			}
			if got.Type != "zustand" || got.Folgelauf == nil || got.Folgelauf.App != "kasse" || got.Folgelauf.Pin != "demo" || got.Folgelauf.Bis != "2026-12-03T10:10:00Z" {
				t.Fatalf("Freigabe fehlt im Zustand: %+v", got)
			}
			if !has || fg.App != "kasse" || fg.Pin != "demo" || fg.Commit != f.kasse.Commit || !fg.Seit.Equal(folgeStart) || !fg.Bis.Equal(folgeStart.Add(10*time.Minute)) {
				t.Fatalf("%+v %v", fg, has)
			}
		})
	}
}

// Der Pin darf nur das Namensmuster der Pins tragen; alles andere erreicht die Annahme nie.
func TestFolgelaufUngueltigeNamenSindProtokollfehler(t *testing.T) {
	for _, s := range []string{
		`{"type":"folgelauf","app":"kasse","pin":"../demo"}`,
		`{"type":"folgelauf","app":"kasse","pin":""}`,
		`{"type":"folgelauf","app":"kasse"}`,
		`{"type":"folgelauf","pin":"demo"}`,
		`{"type":"folgelauf","app":"kasse","pin":"demo","frei":{}}`,
		`{"type":"folgelauf_weg","pin":"demo"}`,
	} {
		f := folgeBed(t, jetztAktiv)
		if got := panelRaw(t, f.bed.engine, s); got.Type != "fehler" || got.Code != "protokoll" {
			t.Fatal(s, got)
		}
		if _, has := f.freigabe(); has {
			t.Fatal("Freigabe aus ungültigem Rahmen", s)
		}
	}
}

// Die Ablehnung ändert eine schon bestehende Freigabe nicht (nur Ablauf, Rücknahme, Halt usw. löschen).
func TestFolgelaufAblehnungLaesstBestehendeFreigabeUnberuehrt(t *testing.T) {
	f := folgeBed(t, jetztAktiv)
	f.gib(t)
	before, _ := f.freigabe()
	f.bed.session = Session{Active: true, Account: "own", Idle: time.Minute} // Eingabe zu alt
	f.clock.Add(time.Minute)
	if got := panelRaw(t, f.bed.engine, `{"type":"folgelauf","app":"kasse","pin":"anderer_pin"}`); got.Type != "fehler" {
		t.Fatal(got)
	}
	after, has := f.freigabe()
	if !has || after != before {
		t.Fatal("abgewiesene Freigabe hat die bestehende verändert", before, after)
	}
}

// A2: Kein Scharfschalten, solange ein eigener Auftrag des Läufers claimed oder running ist, und nicht in den 3
// Sekunden nach dessen Ende. Sonst gibt die eigene RPA-Eingabe sich selbst frei.
func TestFolgelaufNichtWaehrendEigenerLaeufe(t *testing.T) {
	for _, tc := range []struct {
		name string
		do   func(t *testing.T, f *folgeSetup)
	}{
		{"direkter Lauf (Execute)", func(t *testing.T, f *folgeSetup) {
			f.bed.session.Idle = 10 * time.Minute // der Lauf selbst folgt der vollen Startregel
			if r := f.bed.execute(); r.End != "ok" {
				t.Fatalf("Lauf: %+v", r)
			}
			f.bed.session.Idle = 0
		}},
		{"Ad-hoc-Auftrag", func(t *testing.T, f *folgeSetup) {
			f.claimServer(t) // Start und Bericht gehen an den Testserver
			f.bed.session.Idle = 10 * time.Minute
			if err := f.bed.engine.adhoc(context.Background(), *f.jobFor("demo")); err != nil {
				t.Fatal(err)
			}
			f.bed.session.Idle = 0
		}},
		{"abgelehnter Ad-hoc-Auftrag", func(t *testing.T, f *folgeSetup) {
			f.claimServer(t)
			if err := f.bed.engine.adhoc(context.Background(), *f.jobFor("demo")); err != nil { // Leerlauf null: refused/idle
				t.Fatal(err)
			}
		}},
	} {
		for _, step := range []struct {
			name string
			add  time.Duration
			ok   bool
		}{
			{"direkt nach dem Ende", 0, false},
			{"nach 1 s", time.Second, false},
			{"nach 3 s abzüglich 1 ns", 3*time.Second - 1, false},
			{"nach genau 3 s", 3 * time.Second, true},
			{"nach 10 s", 10 * time.Second, true},
		} {
			t.Run(tc.name+", "+step.name, func(t *testing.T) {
				f := folgeBed(t, jetztAktiv)
				tc.do(t, f)
				f.clock.Add(step.add)
				got := panelRaw(t, f.bed.engine, folgeJSON)
				_, has := f.freigabe()
				if step.ok != has || (step.ok && got.Folgelauf == nil) || (!step.ok && (got.Type != "fehler" || got.Code != "abgewiesen")) {
					t.Fatalf("ok=%v: %+v, Freigabe vorhanden = %v", step.ok, got, has)
				}
			})
		}
	}
	t.Run("ohne eigenen Lauf geht es sofort", func(t *testing.T) {
		f := folgeBed(t, jetztAktiv)
		f.gib(t)
	})
}

// Das Ende eines eigenen Laufs hebt eine bestehende Freigabe nicht auf, verhindert aber keine spätere Annahme.
func TestFolgelaufAnnahmeNachEigenemLaufEndeNurFuerNeueFreigaben(t *testing.T) {
	f := folgeBed(t, jetztAktiv)
	f.gib(t)
	f.bed.session.Idle = 10 * time.Minute
	f.bed.execute()
	f.bed.session.Idle = 0
	if _, has := f.freigabe(); !has {
		t.Fatal("ein eigener Lauf löscht die Freigabe nicht (sie wird nur verbraucht oder läuft ab)")
	}
	before, _ := f.freigabe()
	if got := panelRaw(t, f.bed.engine, folgeJSON); got.Type != "fehler" {
		t.Fatal(got)
	}
	if after, _ := f.freigabe(); after != before {
		t.Fatal("abgewiesene Neuannahme ersetzt die Freigabe", after)
	}
}

// A3: Sitzungssperre und Benutzerwechsel löschen eine bestehende Freigabe im Läufer. Gelöscht wird beim nächsten Blick
// (Zustand, Claim-Runde, Schleife), unabhängig davon, wann der Wechsel geschah.
func TestFolgelaufSitzungswechselLoeschtDieFreigabe(t *testing.T) {
	for _, tc := range []struct {
		name string
		s    Session
		err  error
		keep bool
	}{
		{"unverändert", jetztAktiv, nil, true},
		{"Sitzung gesperrt", Session{Active: true, Account: "own", Locked: true}, nil, false},
		{"Sitzung getrennt (Benutzerwechsel)", Session{Active: false, Account: "own"}, nil, false},
		{"anderes Konto", Session{Active: true, Account: "fremd"}, nil, false},
		{"kein Konto", Session{Active: true}, nil, false},
		{"Sitzung nicht lesbar", Session{}, errors.New("WTS"), false},
		{"Leerlauf läuft hoch (Mensch ging weg)", Session{Active: true, Account: "own", Idle: time.Hour}, nil, true},
	} {
		for _, via := range []string{"Zustand", "Claim-Runde"} {
			t.Run(tc.name+", "+via, func(t *testing.T) {
				f := folgeBed(t, jetztAktiv)
				f.gib(t)
				f.bed.engine.Session = func() (Session, error) { return tc.s, tc.err }
				c := f.claimServer(t)
				switch via {
				case "Zustand":
					st := panelRaw(t, f.bed.engine, `{"type":"status"}`)
					if (st.Folgelauf != nil) != tc.keep {
						t.Fatalf("Zustand: %+v", st.Folgelauf)
					}
				case "Claim-Runde":
					f.round(t)
					if !tc.keep && c.count() != 0 {
						t.Fatal("Claim trotz Sitzungswechsel", c.bodies)
					}
				}
				if _, has := f.freigabe(); has != tc.keep {
					t.Fatalf("Freigabe vorhanden = %v", has)
				}
			})
		}
	}
}

// Nach dem Wechsel kommt die Freigabe auch dann nicht zurück, wenn die Sitzung wieder passt.
func TestFolgelaufKommtNachSitzungswechselNichtZurueck(t *testing.T) {
	f := folgeBed(t, jetztAktiv)
	f.gib(t)
	f.bed.engine.Session = func() (Session, error) { return Session{Active: true, Account: "own", Locked: true}, nil }
	panelRaw(t, f.bed.engine, `{"type":"status"}`)
	f.bed.engine.Session = func() (Session, error) { return jetztAktiv, nil }
	if st := panelRaw(t, f.bed.engine, `{"type":"status"}`); st.Folgelauf != nil {
		t.Fatal("Freigabe kehrte zurück", st.Folgelauf)
	}
}

func TestFolgelaufLaeuftNachZehnMinutenAb(t *testing.T) {
	for _, tc := range []struct {
		name  string
		after time.Duration
		alive bool
	}{
		{"direkt danach", 0, true},
		{"nach 9 Minuten 59 Sekunden", 10*time.Minute - time.Second, true},
		{"eine Nanosekunde vor dem Ende", 10*time.Minute - time.Nanosecond, true},
		{"genau 10 Minuten", 10 * time.Minute, false},
		{"nach 10 Minuten 1 Sekunde", 10*time.Minute + time.Second, false},
		{"nach einer Stunde", time.Hour, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := folgeBed(t, jetztAktiv)
			f.gib(t)
			f.clock.Add(tc.after)
			st := panelRaw(t, f.bed.engine, `{"type":"status"}`)
			if (st.Folgelauf != nil) != tc.alive {
				t.Fatalf("Zustand: %+v", st.Folgelauf)
			}
			// Im Leerlauf-Modus mit aktivem Konto: Body nur, solange die Freigabe lebt.
			if plan := f.bed.engine.claimBody(); (plan != nil) != tc.alive {
				t.Fatalf("Claim-Body: %+v", plan)
			}
		})
	}
}

func TestFolgelaufNeueFreigabeErsetztDieAlte(t *testing.T) {
	f := folgeBed(t, jetztAktiv)
	f.gib(t)
	f.clock.Add(4 * time.Minute)
	got := panelRaw(t, f.bed.engine, `{"type":"folgelauf","app":"kasse","pin":"demo"}`)
	if got.Type != "zustand" || got.Folgelauf == nil || got.Folgelauf.Bis != "2026-12-03T10:14:00Z" {
		t.Fatalf("%+v", got)
	}
	fg, _ := f.freigabe()
	if !fg.Seit.Equal(folgeStart.Add(4 * time.Minute)) {
		t.Fatalf("seit gilt ab dem neuen Scharfschalten: %v", fg.Seit)
	}
	// Dieselbe App und derselbe Pin: neue Frist ab jetzt, nicht 10 Minuten ab der ersten.
	f.clock.Add(time.Minute)
	got = panelRaw(t, f.bed.engine, `{"type":"folgelauf","app":"kasse","pin":"demo"}`)
	if got.Folgelauf == nil || got.Folgelauf.Bis != "2026-12-03T10:15:00Z" {
		t.Fatalf("%+v", got)
	}
	// Genau eine Freigabe: Eine zweite ersetzt, ergänzt nicht.
	if st := panelRaw(t, f.bed.engine, `{"type":"status"}`); st.Folgelauf == nil || st.Folgelauf.Pin != "demo" {
		t.Fatal(st)
	}
}

func TestFolgelaufWirdGeloescht(t *testing.T) {
	for _, tc := range []struct {
		name string
		do   func(t *testing.T, f *folgeSetup)
	}{
		{"folgelauf_weg", func(t *testing.T, f *folgeSetup) {
			if got := panelRaw(t, f.bed.engine, `{"type":"folgelauf_weg"}`); got.Type != "zustand" || got.Folgelauf != nil {
				t.Fatal(got)
			}
		}},
		{"Halt", func(t *testing.T, f *folgeSetup) { mustHalt(t, f.bed.engine, "angehalten", time.Time{}) }},
		{"Pause", func(t *testing.T, f *folgeSetup) {
			if err := f.bed.engine.Pause(15); err != nil {
				t.Fatal(err)
			}
		}},
		{"Pause bis Weiter", func(t *testing.T, f *folgeSetup) {
			if err := f.bed.engine.Pause(0); err != nil {
				t.Fatal(err)
			}
		}},
		{"Anhalten über die Pipe", func(t *testing.T, f *folgeSetup) { panelRaw(t, f.bed.engine, `{"type":"anhalten"}`) }},
		{"Pause über die Pipe", func(t *testing.T, f *folgeSetup) { panelRaw(t, f.bed.engine, `{"type":"pause","minuten":15}`) }},
		{"Widerruf und Entkoppeln", func(t *testing.T, f *folgeSetup) {
			if err := f.bed.engine.Revoke(); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := folgeBed(t, jetztAktiv)
			f.gib(t)
			tc.do(t, f)
			if fg, has := f.freigabe(); has {
				t.Fatalf("Freigabe blieb: %+v", fg)
			}
			if plan := f.bed.engine.claimBody(); plan != nil {
				t.Fatalf("Claim-Body trotz gelöschter Freigabe: %+v", plan)
			}
		})
	}
}

// Halt und Weiter: Auch nach dem Fortsetzen kommt die Freigabe nicht zurück.
func TestFolgelaufKommtNachHaltUndWeiterNichtZurueck(t *testing.T) {
	f := folgeBed(t, jetztAktiv)
	f.gib(t)
	mustHalt(t, f.bed.engine, "angehalten", time.Time{})
	mustHalt(t, f.bed.engine, "arbeitet", time.Time{})
	if _, has := f.freigabe(); has {
		t.Fatal("Freigabe nach Halt und Weiter")
	}
	if st := panelRaw(t, f.bed.engine, `{"type":"status"}`); st.Folgelauf != nil {
		t.Fatal(st)
	}
}

// Nach einem Entzug der App oder einem neuen Stand der App (anderer Commit) im Manifest (Sync) fällt die Freigabe
// dieser App weg; andere Apps bleiben unberührt.
func TestFolgelaufAppEntzugLoeschtDieFreigabe(t *testing.T) {
	for _, tc := range []struct {
		name   string
		apps   func(b *pruneBed) []App
		bleibt bool
	}{
		{"App bleibt zugewiesen", func(b *pruneBed) []App { return []App{b.demo, b.zweite} }, true},
		{"andere App entzogen", func(b *pruneBed) []App { return []App{b.zweite} }, true},
		{"die freigegebene App entzogen", func(b *pruneBed) []App { return []App{b.demo} }, false},
		{"alle Apps entzogen", func(b *pruneBed) []App { return nil }, false},
		{"die freigegebene App mit neuem Commit", func(b *pruneBed) []App {
			commit, raw := testfixture.PackageAt("apps/zweite", map[string][]byte{"index.html": appHTML("<p>neu</p>")}, "")
			b.pkgs[commit] = raw // der Fake-Kern liefert das Paket des neuen Standes aus
			return []App{b.demo, {Name: "zweite", Commit: commit, Path: "apps/zweite"}}
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := newPruneBed(t)
			if err := b.sync(1, b.demo, b.zweite); err != nil {
				t.Fatal(err)
			}
			b.e.mu.Lock()
			b.e.folge = &folgelaufFreigabe{App: b.zweite.Name, Pin: "demo", Commit: b.zweite.Commit, Seit: time.Now(), Bis: time.Now().Add(5 * time.Minute)}
			b.e.mu.Unlock()
			if err := b.sync(2, tc.apps(b)...); err != nil {
				t.Fatal(err)
			}
			b.e.mu.Lock()
			has := b.e.folge != nil
			b.e.mu.Unlock()
			if has != tc.bleibt {
				t.Fatalf("Freigabe vorhanden = %v", has)
			}
		})
	}
}

// Nichts davon geht auf die Platte, nichts überlebt einen Neustart.
func TestFolgelaufUeberlebtKeinenNeustart(t *testing.T) {
	f := folgeBed(t, jetztAktiv)
	f.gib(t)
	root := f.bed.st.Root
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, rerr := os.ReadFile(p)
		if rerr != nil {
			return rerr
		}
		// Die App-Siegel dürfen das Feld folgelauf tragen (Manifest der App), sonst nichts.
		if strings.Contains(strings.ToLower(string(raw)), "folgelauf") && !strings.HasPrefix(filepath.Base(p), "app-") {
			t.Errorf("Freigabe auf der Platte: %s", p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	st, err := OpenState(root, testCipher{})
	if err != nil {
		t.Fatal(err)
	}
	restarted := &Engine{State: st, Config: f.bed.engine.Config, Credential: f.bed.engine.Credential, bundle: f.bed.engine.bundle,
		Session: func() (Session, error) { return f.bed.session, nil }, Spawn: f.bed.spawn, uhr: f.clock.Now}
	restarted.panelOnline = true
	if got := restarted.panelStatus(); got.Folgelauf != nil {
		t.Fatal("Freigabe nach Neustart", got.Folgelauf)
	}
}

// Der Zustand ohne Freigabe trägt das Feld nicht (bytegleich zu früher, nur nach dem Draht geprüft).
func TestFolgelaufZustandOhneFreigabeTraegtKeinFeld(t *testing.T) {
	f := folgeBed(t, jetztAktiv)
	st := panelRaw(t, f.bed.engine, `{"type":"status"}`)
	if st.Folgelauf != nil {
		t.Fatal(st)
	}
}

// --- Claim-Schleife ---------------------------------------------------------------------------------------------

type claimSrv struct {
	mu      sync.Mutex
	bodies  []string
	ctypes  []string
	lens    []int64
	job     *Job
	status  int    // 0: 204 oder Auftrag
	class   string // Klasse im Fehlerkörper bei status != 0
	hook    func() // läuft vor der Antwort (innerhalb des Claim)
	onStart func() // läuft in der Anfrage runs/start (zwischen Abholung und Spawn)
	started atomic.Int32
}

func (c *claimSrv) handler(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/jobs/claim"):
			raw, _ := io.ReadAll(r.Body)
			c.mu.Lock()
			c.bodies = append(c.bodies, string(raw))
			c.ctypes = append(c.ctypes, r.Header.Get("Content-Type"))
			c.lens = append(c.lens, r.ContentLength)
			job, status, class, hook := c.job, c.status, c.class, c.hook
			c.mu.Unlock()
			if hook != nil {
				hook()
			}
			switch {
			case status != 0:
				w.WriteHeader(status)
				json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"class": class, "message": "Fehler."}})
			case job != nil:
				json.NewEncoder(w).Encode(map[string]any{"job": job})
			default:
				w.WriteHeader(204)
			}
		case strings.HasSuffix(r.URL.Path, "/runs/start") || strings.HasSuffix(r.URL.Path, "/start"):
			c.started.Add(1)
			c.mu.Lock()
			onStart := c.onStart
			c.mu.Unlock()
			if onStart != nil {
				onStart()
			}
			json.NewEncoder(w).Encode(StartReply{"token", time.Now().Add(time.Hour).UTC().Format(time.RFC3339), "/api/device/v1/mcp"})
		case strings.HasSuffix(r.URL.Path, "/runs/finish") || strings.HasSuffix(r.URL.Path, "/runs/result"):
			w.WriteHeader(204)
		default:
			t.Error("unerwarteter Weg", r.URL.Path)
			w.WriteHeader(500)
		}
	}
}

func (c *claimSrv) count() int { c.mu.Lock(); defer c.mu.Unlock(); return len(c.bodies) }

func (c *claimSrv) set(fn func(*claimSrv)) { c.mu.Lock(); fn(c); c.mu.Unlock() }

func (f *folgeSetup) jobFor(pin string) *Job {
	o := f.bed.env.Origin
	j := Job{JobID: "11111111-1111-4111-8111-111111111111", Pin: pin, Commit: o.Commit, Path: o.Path, Algo: o.Algo, ManifestSeq: 42,
		StartBy: time.Now().Add(time.Hour).UTC().Format(time.RFC3339), Input: json.RawMessage(`{}`)}
	j.Limits.WallS = 10
	return &j
}

func (f *folgeSetup) claimServer(t *testing.T) *claimSrv {
	c := &claimSrv{}
	f.bed.engine.API = l1API(t, c.handler(t))
	f.bed.engine.Log = &Logger{Root: f.bed.st.Root}
	return c
}

// round holt eine Runde und führt einen geholten Auftrag aus, so wie es die Schleife in Run tut.
func (f *folgeSetup) round(t *testing.T) claimOutcome {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out := f.bed.engine.claimRound(ctx)
	if out.Err == nil && out.Job != nil {
		if err := f.bed.engine.adhocWith(ctx, *out.Job, out.Folgelauf, out.Sofort); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func (f *folgeSetup) lastResult(t *testing.T) Result {
	t.Helper()
	j := f.bed.st.Journal()
	if len(j.Results) != 1 {
		t.Fatalf("Journal: %+v", j)
	}
	return j.Results[0]
}

const folgeBody = `{"folgelauf":{"app":"kasse","pin":"demo","seit":"2026-12-03T10:00:00Z"}}`

// Gegenprobe, bytegleich wie heute: Ohne Freigabe geht kein Body hinaus, und ein Gerät im Leerlauf-Modus, dessen
// Leerlauf noch nicht reicht, holt gar nicht erst ab.
func TestClaimOhneFreigabeBleibtWieHeute(t *testing.T) {
	t.Run("Gerät bereit: Claim ohne Body", func(t *testing.T) {
		f := folgeBed(t, Session{Active: true, Account: "own", Idle: 10 * time.Minute})
		c := f.claimServer(t)
		f.round(t)
		if c.count() != 1 || c.bodies[0] != "" || c.ctypes[0] != "" || c.lens[0] > 0 {
			t.Fatalf("Body, Content-Type oder Länge vorhanden: %q %q %v", c.bodies, c.ctypes, c.lens)
		}
	})
	t.Run("Leerlauf-Gerät ohne Freigabe holt nicht ab", func(t *testing.T) {
		f := folgeBed(t, Session{Active: true, Account: "own", Idle: 9 * time.Minute})
		c := f.claimServer(t)
		out := f.round(t)
		if c.count() != 0 || out.Tried {
			t.Fatal("Claim ohne Leerlauf und ohne Freigabe", c.bodies)
		}
	})
	t.Run("Gerät bereit und Freigabe: Claim ohne Body (Freigabe bleibt für später)", func(t *testing.T) {
		f := folgeBed(t, jetztAktiv)
		f.gib(t)
		f.bed.session.Idle = 10 * time.Minute // inzwischen im Leerlauf: normaler Claim
		c := f.claimServer(t)
		f.round(t)
		if c.count() != 1 || c.bodies[0] != "" {
			t.Fatalf("%q", c.bodies)
		}
	})
	t.Run("Modus always: unverändert, kein Body auch mit Freigabe", func(t *testing.T) {
		f := folgeBed(t, jetztAktiv)
		f.bed.engine.Config.StartPolicy.Mode = "always"
		f.bed.engine.bundle.Config = f.bed.engine.Config
		f.gib(t)
		c := f.claimServer(t)
		f.round(t)
		if c.count() != 1 || c.bodies[0] != "" {
			t.Fatalf("%q", c.bodies)
		}
	})
}

func TestClaimMitFreigabeSendetGenauDenBodyMitSeit(t *testing.T) {
	f := folgeBed(t, jetztAktiv)
	f.gib(t)
	c := f.claimServer(t)
	f.clock.Add(90 * time.Second) // seit ist der Zeitpunkt des Scharfschaltens, nicht der des Claims
	out := f.round(t)
	if c.count() != 1 || !out.Tried {
		t.Fatal("kein Claim trotz Freigabe", c.count())
	}
	if c.bodies[0] != folgeBody || c.ctypes[0] != "application/json" {
		t.Fatalf("Body %q, Content-Type %q", c.bodies[0], c.ctypes[0])
	}
	// 204: nichts abgeholt, die Freigabe bleibt bis zum Ablauf, seit bleibt gleich.
	if _, has := f.freigabe(); !has {
		t.Fatal("Freigabe ohne Abholung verbraucht")
	}
	f.round(t)
	if c.count() != 2 || c.bodies[1] != folgeBody {
		t.Fatalf("zweite Runde: %q", c.bodies)
	}
}

func TestClaimMitFreigabeNurWennDasGeraetOhneLeerlaufBereitWaere(t *testing.T) {
	for _, tc := range []struct {
		name  string
		s     Session
		setup func(f *folgeSetup)
	}{
		{"Konto wechselt nach der Freigabe", jetztAktiv, func(f *folgeSetup) { f.bed.session = Session{Active: true, Account: "fremd"} }},
		{"Sitzung endet nach der Freigabe", jetztAktiv, func(f *folgeSetup) { f.bed.session = Session{Account: "own"} }},
		{"Sitzung wird gesperrt", jetztAktiv, func(f *folgeSetup) { f.bed.session = Session{Active: true, Account: "own", Locked: true} }},
		{"Fähigkeit des Kerns fällt nach einem Sync weg", jetztAktiv, func(f *folgeSetup) { f.setCapability(false) }},
		{"Umgebung manipuliert", jetztAktiv, func(f *folgeSetup) {
			if err := os.WriteFile(filepath.Join(f.bed.envDir, "runtime", "python.exe"), []byte("evil"), 0o600); err != nil {
				t.Fatal(err)
			}
		}},
		{"Konfiguration ohne Vertrag 5", jetztAktiv, func(f *folgeSetup) { f.bed.engine.bundle.Config.Contract = 3 }},
		{"Sitzung nicht lesbar", jetztAktiv, func(f *folgeSetup) {
			f.bed.engine.Session = func() (Session, error) { return Session{}, errors.New("WTS") }
		}},
		{"Halt", jetztAktiv, func(f *folgeSetup) { mustHalt(t, f.bed.engine, "angehalten", time.Time{}) }},
		{"Pause", jetztAktiv, func(f *folgeSetup) { mustHalt(t, f.bed.engine, "pausiert", time.Time{}) }},
		{"Ablauf", jetztAktiv, func(f *folgeSetup) { f.clock.Add(10 * time.Minute) }},
		{"App aus dem Manifest entzogen", jetztAktiv, func(f *folgeSetup) { f.useApps(f.lager) }},
		{"Setup läuft gerade", jetztAktiv, func(f *folgeSetup) {
			f.bed.engine.mu.Lock()
			f.bed.engine.panelPending = true
			f.bed.engine.mu.Unlock()
		}},
		{"eigener Lauf belegt das Gerät", jetztAktiv, func(f *folgeSetup) { f.bed.engine.admission.Lock(); t.Cleanup(f.bed.engine.admission.Unlock) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := folgeBed(t, tc.s)
			f.gib(t)
			c := f.claimServer(t)
			tc.setup(f)
			f.round(t)
			if c.count() != 0 || len(f.bed.launches) != 0 {
				t.Fatalf("Claim trotz fehlender Bedingung: %q", c.bodies)
			}
		})
	}
}

// Der geholte Auftrag startet trotz Leerlauf-Modus, verbraucht die Freigabe, und danach holt der Läufer ohne
// Leerlauf nicht mehr ab.
func TestClaimEigenerPinStartetUndVerbrauchtDieFreigabe(t *testing.T) {
	f := folgeBed(t, jetztAktiv)
	f.gib(t)
	c := f.claimServer(t)
	c.job = f.jobFor("demo")
	out := f.round(t)
	if out.Job == nil || out.Folgelauf == nil {
		t.Fatalf("kein Auftrag über die Freigabe: %+v", out)
	}
	r := f.lastResult(t)
	if r.End != "ok" || len(f.bed.launches) != 1 || c.started.Load() != 1 {
		t.Fatalf("Lauf: %+v Starts %d", r, len(f.bed.launches))
	}
	if _, has := f.freigabe(); has {
		t.Fatal("Freigabe nach der Abholung nicht verbraucht")
	}
	c.set(func(c *claimSrv) { c.job = nil })
	f.bed.session.Idle = 0
	out = f.round(t)
	if out.Tried || c.count() != 1 {
		t.Fatalf("zweite Abholung ohne Leerlauf: %d Claims", c.count())
	}
}

// Dasselbe Gerät bleibt für Zeitplan und Ad hoc ohne Freigabe unter idle (Gegenprobe zur Ausnahme).
func TestClaimOhneFreigabeBleibtIdleFuerAdHoc(t *testing.T) {
	f := folgeBed(t, jetztAktiv)
	f.claimServer(t)
	j := f.jobFor("demo")
	if err := f.bed.engine.adhoc(context.Background(), *j); err != nil {
		t.Fatal(err)
	}
	if r := f.lastResult(t); r.End != "refused" || r.Detail != "idle" || len(f.bed.launches) != 0 {
		t.Fatalf("%+v", r)
	}
}

// H4/A5: Ein abgeholter Auftrag mit fremdem Pin startet nie und endet mit dem eigenen Code refused/folgelauf, nicht
// mit account (das wäre eine andere Ursache). Die Freigabe ist verbraucht.
func TestClaimFremderPinStartetNichtUndEndetMitFolgelauf(t *testing.T) {
	f := folgeBed(t, jetztAktiv)
	f.gib(t)
	c := f.claimServer(t)
	c.job = f.jobFor("anderer_pin")
	out := f.round(t)
	if out.Job == nil || out.Folgelauf == nil {
		t.Fatalf("%+v", out)
	}
	r := f.lastResult(t)
	if r.End != "refused" || r.Detail != "folgelauf" || len(f.bed.launches) != 0 || c.started.Load() != 0 {
		t.Fatalf("fremder Pin: %+v, Starts %d", r, len(f.bed.launches))
	}
	if _, has := f.freigabe(); has {
		t.Fatal("Freigabe nach dem fremden Pin nicht verbraucht")
	}
}

// Die Endklasse ist Teil des geschlossenen Vokabulars der Anzeige: refused/folgelauf wird als solche gemeldet.
func TestRefusedFolgelaufImVokabularDerAnzeige(t *testing.T) {
	zuletzt, ergebnis, code := describeLastRun(&lastRun{At: folgeStart, End: "refused", Detail: "folgelauf"}, true)
	if ergebnis != "fehler" || code != "refused/folgelauf" || zuletzt == "" {
		t.Fatal(zuletzt, ergebnis, code)
	}
	if _, _, code = describeLastRun(&lastRun{At: folgeStart, End: "refused", Detail: "unbekannt"}, true); code != "refused" {
		t.Fatal("unbekannte Ursache muss auf refused fallen", code)
	}
}

// 400 folgelauf_ungueltig: kein Neuversuch, die Freigabe verfällt, der feste Logcode steht im Log des Läufers.
func TestClaim400FolgelaufUngueltigKeinNeuversuch(t *testing.T) {
	f := folgeBed(t, jetztAktiv)
	f.gib(t)
	c := f.claimServer(t)
	c.status, c.class = 400, "folgelauf_ungueltig"
	out := f.round(t)
	var he *HTTPError
	if !errors.As(out.Err, &he) || he.Status != 400 || he.Class != "folgelauf_ungueltig" {
		t.Fatalf("%+v", out.Err)
	}
	if _, has := f.freigabe(); has {
		t.Fatal("Freigabe nach 400 folgelauf_ungueltig nicht verfallen")
	}
	for i := 0; i < 3; i++ {
		f.round(t)
	}
	if c.count() != 1 {
		t.Fatalf("Neuversuch nach 400: %d Claims", c.count())
	}
	log, _ := os.ReadFile(filepath.Join(f.bed.st.Root, "runner.log"))
	if string(log) != "11 1\n" {
		t.Fatalf("Log: %q", log)
	}
}

// Andere Fehler (Netz, 503, 400 mit anderer Klasse) verwerfen die Freigabe nicht: Sie läuft nur ab.
func TestClaimAndereFehlerBehaltenDieFreigabe(t *testing.T) {
	for _, tc := range []struct {
		status int
		class  string
	}{{503, "unavailable"}, {429, "rate_limited"}, {400, "invalid"}, {409, "busy"}} {
		f := folgeBed(t, jetztAktiv)
		f.gib(t)
		c := f.claimServer(t)
		c.status, c.class = tc.status, tc.class
		f.round(t)
		if _, has := f.freigabe(); !has {
			t.Fatalf("%d %s: Freigabe verworfen", tc.status, tc.class)
		}
		f.round(t)
		if c.count() != 2 {
			t.Fatalf("%d %s: kein erneuter Versuch (%d)", tc.status, tc.class, c.count())
		}
	}
}

// Wird die Freigabe zurückgenommen oder läuft sie ab, während der Claim unterwegs ist, startet ein trotzdem
// eintreffender Auftrag nicht unter der Ausnahme: Es gilt wieder die volle Startregel (idle).
func TestClaimAuftragNachRuecknahmeStartetNichtOhneLeerlauf(t *testing.T) {
	for name, change := range map[string]func(t *testing.T, f *folgeSetup){
		"zurückgenommen": func(t *testing.T, f *folgeSetup) { panelRaw(t, f.bed.engine, `{"type":"folgelauf_weg"}`) },
		"abgelaufen":     func(t *testing.T, f *folgeSetup) { f.clock.Add(11 * time.Minute) },
	} {
		t.Run(name, func(t *testing.T) {
			f := folgeBed(t, jetztAktiv)
			f.gib(t)
			c := f.claimServer(t)
			c.job = f.jobFor("demo")
			c.hook = func() { change(t, f) }
			f.round(t)
			if len(f.bed.launches) != 0 {
				t.Fatal("Lauf ohne gültige Freigabe gestartet")
			}
			for _, r := range f.bed.st.Journal().Results {
				if r.End != "refused" || r.Detail != "idle" {
					t.Fatalf("%+v", r)
				}
			}
		})
	}
}

// Halt, Pause und Not-Aus gelten für einen über die Freigabe geholten Auftrag weiter.
func TestClaimHaltZwischenClaimUndSpawnGiltFuerFolgelauf(t *testing.T) {
	f := folgeBed(t, jetztAktiv)
	f.gib(t)
	c := f.claimServer(t)
	c.job = f.jobFor("demo")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out := f.bed.engine.claimRound(ctx)
	if out.Job == nil || out.Folgelauf == nil {
		t.Fatalf("%+v", out)
	}
	mustHalt(t, f.bed.engine, "angehalten", time.Time{})
	if err := f.bed.engine.adhocWith(ctx, *out.Job, out.Folgelauf, out.Sofort); err != nil {
		t.Fatal(err)
	}
	if len(f.bed.launches) != 0 {
		t.Fatal("Start nach Halt")
	}
}

// Wechselt das Konto zwischen Abholung und Spawn, lautet die Ablehnung account, nie idle (localStartRefusal).
func TestClaimKontoWechselNachAbholungIstAccount(t *testing.T) {
	f := folgeBed(t, jetztAktiv)
	f.gib(t)
	c := f.claimServer(t)
	c.job = f.jobFor("demo")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out := f.bed.engine.claimRound(ctx)
	f.bed.session = Session{Active: true, Account: "fremd"}
	if err := f.bed.engine.adhocWith(ctx, *out.Job, out.Folgelauf, out.Sofort); err != nil {
		t.Fatal(err)
	}
	if r := f.lastResult(t); r.End != "refused" || r.Detail != "account" || len(f.bed.launches) != 0 {
		t.Fatalf("%+v", r)
	}
}

// Die Schleife selbst (Run): Ohne Freigabe holt ein Gerät mit zu kurzem Leerlauf nicht ab, mit Freigabe genau
// mit dem Body.
func TestRunHoltMitFreigabeAbUndOhneFreigabeNicht(t *testing.T) {
	for _, mitFreigabe := range []bool{false, true} {
		name := "ohne Freigabe"
		if mitFreigabe {
			name = "mit Freigabe"
		}
		t.Run(name, func(t *testing.T) {
			f := folgeBed(t, jetztAktiv)
			b := f.bed
			if err := b.st.Save("manifest", b.engine.bundle); err != nil {
				t.Fatal(err)
			}
			if mitFreigabe {
				f.gib(t)
			}
			var mu sync.Mutex
			var bodies []string
			b.engine.API = l1API(t, func(w http.ResponseWriter, r *http.Request) {
				switch {
				case strings.HasSuffix(r.URL.Path, "/heartbeat"):
					io.WriteString(w, `{"cancel":[],"manifest_seq_current":42}`)
				case strings.HasSuffix(r.URL.Path, "/jobs/claim"):
					raw, _ := io.ReadAll(r.Body)
					mu.Lock()
					bodies = append(bodies, string(raw))
					mu.Unlock()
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
			mu.Lock()
			defer mu.Unlock()
			if !mitFreigabe {
				if len(bodies) != 0 {
					t.Fatalf("Claim ohne Freigabe und ohne Leerlauf: %q", bodies)
				}
				return
			}
			if len(bodies) == 0 {
				t.Fatal("kein Claim trotz Freigabe")
			}
			for _, body := range bodies {
				if body != folgeBody {
					t.Fatalf("Body: %q", body)
				}
			}
		})
	}
}

// --- Konfiguration --------------------------------------------------------------------------------------------

func configJSON(extra string) string {
	return `{"contract":5,"device":{"id":"aaaaaaaaaaaaaaaa","name":"PC","kind":"workstation"},"expected_account":"own","start_policy":{"mode":"idle","idle_minutes":10},"heartbeat_s":60,"poll_hold_s":25` + extra + `}`
}

// Das Feld folgelauf ist optional und streng: nur ein Boolean. Eine alte Konfiguration ohne Feld bleibt gültig, die
// Vertragsnummer bleibt 5.
func TestConfigFolgelaufOptionalUndStreng(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		ok   bool
		want bool
	}{
		{"Feld fehlt (alte Konfiguration)", configJSON(""), true, false},
		{"true", configJSON(`,"folgelauf":true`), true, true},
		{"false", configJSON(`,"folgelauf":false`), true, false},
		{"null", configJSON(`,"folgelauf":null`), false, false},
		{"Zeichenkette", configJSON(`,"folgelauf":"true"`), false, false},
		{"Zahl", configJSON(`,"folgelauf":1`), false, false},
		{"Objekt", configJSON(`,"folgelauf":{}`), false, false},
		{"doppelt", configJSON(`,"folgelauf":true,"folgelauf":false`), false, false},
		{"unbekanntes Nachbarfeld", configJSON(`,"folgelauf":true,"fern":true`), false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := l1API(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, tc.body) })
			c, err := a.Config(context.Background())
			if (err == nil) != tc.ok {
				t.Fatalf("err = %v", err)
			}
			if tc.ok && (c.Folgelauf != tc.want || c.Contract != 5) {
				t.Fatalf("%+v", c)
			}
			if !tc.ok && !errors.Is(err, ErrProtocol) {
				t.Fatalf("kein ErrProtocol: %v", err)
			}
		})
	}
}

// Ein Container-Läufer (Server, Vertrag 6) kennt die Fähigkeit nicht: true dort ist ein Protokollfehler.
func TestConfigFolgelaufNieAmServerLaeufer(t *testing.T) {
	a := l1API(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"contract":6,"device":{"id":"aaaaaaaaaaaaaaaa","name":"S","kind":"server"},"expected_account":"","start_policy":{"mode":"always","idle_minutes":0},"heartbeat_s":60,"poll_hold_s":25,"folgelauf":true}`)
	})
	a.contract = 6
	if _, err := a.Config(context.Background()); !errors.Is(err, ErrProtocol) {
		t.Fatal(err)
	}
}

// Ohne das Feld wird die Konfiguration bytegleich wie früher gespeichert (omitempty): kein neuer Schlüssel.
func TestConfigOhneFolgelaufBleibtBytegleich(t *testing.T) {
	var c Config
	c.Contract = 5
	if strings.Contains(string(encode(c)), "folgelauf") {
		t.Fatal(string(encode(c)))
	}
	c.Folgelauf = true
	if !strings.Contains(string(encode(c)), `"folgelauf":true`) {
		t.Fatal(string(encode(c)))
	}
}

// --- Wächter --------------------------------------------------------------------------------------------------

func TestLogFolgelaufCodeIstFest(t *testing.T) {
	if LogFolgelauf != 11 {
		t.Fatal(LogFolgelauf)
	}
	l := &Logger{Root: t.TempDir()}
	if err := l.Write(LogFolgelauf, 1); err != nil {
		t.Fatal(err)
	}
	// Seit #1726 folgt Code 12 (LogSofortstart); über ihn hinaus bleibt die Menge geschlossen.
	if LogSofortstart != LogFolgelauf+1 || l.Write(LogElementSignal+1, 1) != ErrProtocol {
		t.Fatal("Logcode über LogSofortstart angenommen")
	}
	raw, _ := os.ReadFile(filepath.Join(l.Root, "runner.log"))
	if string(raw) != "11 1\n" {
		t.Fatalf("%q", raw)
	}
}

// Wächter (wie beim Bedienfeld-Merkmal): Das Merkmal „über die Freigabe abgeholt“ (folgelaufRunKey im Kontext) setzt
// allein adhocWith in engine.go, und das nur mit einer verbrauchten Freigabe. Es lebt nur im Arbeitsspeicher: Kein
// Typ trägt es als Feld, und folgelaufPermit hat weder exportierte Felder noch Tags.
func TestWaechterNurAdhocWithSetztFolgelaufMerkmal(t *testing.T) {
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", func(fi fs.FileInfo) bool { return !strings.HasSuffix(fi.Name(), "_test.go") }, 0)
	if err != nil {
		t.Fatal(err)
	}
	setters := map[string]int{}
	seen := false
	mentions := func(n ast.Node) bool {
		found := false
		ast.Inspect(n, func(x ast.Node) bool {
			if id, ok := x.(*ast.Ident); ok && (id.Name == "folgelaufPermit" || id.Name == "folgelaufRunKey") {
				found = true
			}
			return !found
		})
		return found
	}
	for _, pkg := range pkgs {
		for fname, f := range pkg.Files {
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
								if id, ok := lit.Type.(*ast.Ident); ok && id.Name == "folgelaufRunKey" {
									setters[fname+":"+x.Name.Name]++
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
					if x.Name.Name == "folgelaufPermit" {
						seen = true
					}
					for _, fld := range st.Fields.List {
						if x.Name.Name == "folgelaufPermit" {
							if fld.Tag != nil {
								t.Errorf("folgelaufPermit trägt ein Tag: %s", fld.Tag.Value)
							}
							for _, name := range fld.Names {
								if name.IsExported() {
									t.Errorf("folgelaufPermit hat ein exportiertes Feld: %s", name.Name)
								}
							}
							continue
						}
						if mentions(fld.Type) {
							t.Errorf("Typ %s trägt das Folgelauf-Merkmal als Feld", x.Name.Name)
						}
					}
				}
				return true
			})
		}
	}
	if len(setters) != 1 || setters["engine.go:adhocWith"] != 1 {
		t.Fatalf("Folgelauf-Merkmal wird außerhalb von adhocWith gesetzt: %v", setters)
	}
	if !seen {
		t.Fatal("folgelaufPermit nicht gefunden")
	}
}

// Die Freigabe selbst ist kein Zustand der Platte: Kein Typ mit json-Tag trägt sie, und der Engine-Wert ist nicht
// serialisierbar angelegt (kein Feld des Bundles, des Journals oder des Halt-Zustands).
func TestWaechterFreigabeNieSerialisierbar(t *testing.T) {
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", func(fi fs.FileInfo) bool { return !strings.HasSuffix(fi.Name(), "_test.go") }, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, pkg := range pkgs {
		for _, f := range pkg.Files {
			ast.Inspect(f, func(n ast.Node) bool {
				ts, ok := n.(*ast.TypeSpec)
				if !ok || ts.Name.Name != "folgelaufFreigabe" {
					return true
				}
				found = true
				st := ts.Type.(*ast.StructType)
				for _, fld := range st.Fields.List {
					if fld.Tag != nil {
						t.Errorf("folgelaufFreigabe trägt ein Tag: %s", fld.Tag.Value)
					}
				}
				return true
			})
		}
	}
	if !found {
		t.Fatal("folgelaufFreigabe nicht gefunden")
	}
	for _, name := range []string{"Bundle", "Journal", "haltState"} {
		for _, pkg := range pkgs {
			for _, f := range pkg.Files {
				ast.Inspect(f, func(n ast.Node) bool {
					ts, ok := n.(*ast.TypeSpec)
					if !ok || ts.Name.Name != name {
						return true
					}
					if st, ok := ts.Type.(*ast.StructType); ok {
						for _, fld := range st.Fields.List {
							if id, ok := fld.Type.(*ast.Ident); ok && id.Name == "folgelaufFreigabe" {
								t.Errorf("%s trägt die Freigabe als Feld", name)
							}
							if star, ok := fld.Type.(*ast.StarExpr); ok {
								if id, ok := star.X.(*ast.Ident); ok && id.Name == "folgelaufFreigabe" {
									t.Errorf("%s trägt die Freigabe als Feld", name)
								}
							}
						}
					}
					return true
				})
			}
		}
	}
}
