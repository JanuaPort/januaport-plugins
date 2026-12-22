package client

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// signalBed ist ein Läufer, dessen gespeicherte Konfiguration das Signal kennt (an) oder nicht; die Skripttabelle
// kennt „buchen“ und „nummer“. Der Schalter für den Fensteraufbau ist aus.
func signalBed(t *testing.T, an, test bool) *bed {
	t.Helper()
	b := elBed(t, elTabelle, test)
	b.engine.bundle.Config.ElementFehlt = an
	elMit(b, elGeaendert())
	return b
}

func (s *elSender) signal(t *testing.T, n int) string {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if n >= len(s.koerper) {
		t.Fatal("kein Bericht", n, len(s.koerper))
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(s.koerper[n], &m); err != nil {
		t.Fatal(err)
	}
	return string(m["element_fehlt"])
}

func TestElementSignalGehtMitDemErgebnis(t *testing.T) {
	for name, tc := range map[string]struct {
		an, offline, test bool
		skript            string
		want              string
	}{
		"bekannter Eintrag":     {an: true, skript: elSkript, want: `"buchen"`},
		"offline gelaufen":      {an: true, offline: true, skript: elSkript, want: `"buchen"`},
		"unbekannter Eintrag":   {an: true, skript: strings.Replace(elSkript, `"buchen"`, `"geheimkunde"`, 1), want: `""`},
		"erster Fehlgriff gilt": {an: true, skript: elSkript + "try:\n    jnpt.element('nummer', 4711, frist_s=0)\nexcept jnpt.ElementFehlt:\n    pass\n", want: `"buchen"`},
		"Testauftrag":           {an: true, test: true, skript: "import jnpt\njnpt.ergebnis({'a': 1})\n" + elSkript, want: `"buchen"`},
		"ohne Fehlgriff":        {an: true, skript: "raise SystemExit(3)\n"},
		"Kern kennt es nicht":   {skript: elSkript},
	} {
		t.Run(name, func(t *testing.T) {
			b := signalBed(t, tc.an, tc.test)
			b.result.RanOffline = tc.offline
			l5PythonScript(t, b, tc.skript)
			r := b.execute()
			s := elAPI(t, b)
			elZustellen(t, b, r)
			if r.End != "error" || s.signal(t, 0) != tc.want || s.feld(t, 0) != "" || len(b.st.Journal().Results) != 0 {
				t.Fatal(r, s.signal(t, 0), s.feld(t, 0))
			}
			if strings.Contains(string(s.koerper[0]), "geheimkunde") {
				t.Fatal("Text des Skripts geht hinaus")
			}
		})
	}
}

// Das Signal hängt nicht am Ende des Laufs: Ein Halt nach dem Fehlgriff lässt den Ablauf genauso halb fertig zurück.
func TestElementSignalAuchNachAbbruch(t *testing.T) {
	b := signalBed(t, true, false)
	l5PythonScript(t, b, elSkript+"import time\ntime.sleep(30)\n")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	time.AfterFunc(1500*time.Millisecond, cancel)
	r := b.engine.Execute(ctx, b.result, b.env, json.RawMessage(`{}`), "", 20, 0)
	s := elAPI(t, b)
	elZustellen(t, b, r)
	if r.End != "cancelled" || s.signal(t, 0) != `"buchen"` {
		t.Fatal(r, s.signal(t, 0))
	}
}

// Jeder Versuch trägt das Signal, auch nach Netzfehler, Serverfehler und Neustart des Läufers.
func TestElementSignalBeiJedemVersuch(t *testing.T) {
	b := signalBed(t, true, false)
	l5PythonScript(t, b, elSkript)
	r := b.execute()
	s := elAPI(t, b, 0, 503, 503, 204)
	elZustellen(t, b, r)
	b.engine.deliverOne(context.Background())
	b.engine.deliverOne(context.Background())
	st, err := OpenState(b.st.Root, testCipher{})
	if err != nil {
		t.Fatal(err)
	}
	neu := &Engine{State: st, API: b.engine.API, Credential: b.engine.Credential, bundle: Bundle{Config: Config{ElementFehlt: true}}}
	neu.deliverOne(context.Background())
	for n := range 4 {
		if s.signal(t, n) != `"buchen"` {
			t.Fatal(n, s.signal(t, n))
		}
	}
	if len(st.Journal().Results) != 0 {
		t.Fatal("nicht zugestellt")
	}
}

// Ein Kern, der das Signal nicht mehr kennt (zurückgesetzt nach dem letzten Abgleich), weist den ganzen Bericht mit 400
// ab. Der nächste Versuch geht ohne; das Ergebnis geht nie verloren. Andere Antworten nehmen das Signal nicht weg.
func TestElementSignalKostetNieDasErgebnis(t *testing.T) {
	b := signalBed(t, true, false)
	l5PythonScript(t, b, elSkript)
	r := b.execute()
	s := elAPI(t, b, 400, 503, 204)
	elZustellen(t, b, r)
	b.engine.deliverOne(context.Background())
	b.engine.deliverOne(context.Background())
	if s.signal(t, 0) != `"buchen"` || s.signal(t, 1) != "" || s.signal(t, 2) != "" || len(b.st.Journal().Results) != 0 || b.st.Dropped() != 0 {
		t.Fatal(s.signal(t, 0), s.signal(t, 1), s.signal(t, 2), b.st.Journal().Results)
	}
	// Das nächste Ergebnis trägt es wieder.
	r.JobID = "22345678-1234-4234-8234-123456789abc"
	elZustellen(t, b, r)
	if s.signal(t, 3) != `"buchen"` {
		t.Fatal(s.signal(t, 3))
	}
}

// Stirbt der Läufer nach dem Fehlgriff, trägt das Ergebnis „interrupted“ das Signal: Es steht schon am Marker.
func TestElementSignalUeberlebtDenAbsturz(t *testing.T) {
	b := signalBed(t, true, false)
	if err := b.st.Mark(b.result, "started"); err != nil {
		t.Fatal(err)
	}
	l5PythonScript(t, b, elSkript)
	b.execute() // kein report: der Läufer endet vorher
	st, err := OpenState(b.st.Root, testCipher{})
	if err != nil {
		t.Fatal(err)
	}
	if err = st.Recover(time.Now()); err != nil {
		t.Fatal(err)
	}
	j := st.Journal()
	if len(j.Results) != 1 || j.Results[0].End != "interrupted" || j.Results[0].ElementFehlt == nil || *j.Results[0].ElementFehlt != "buchen" || j.Marker != nil {
		t.Fatalf("%+v", j)
	}
}

// Ein Fehlgriff legt nie einen Marker an und ändert nie einen fremden.
func TestElementSignalNurAmEigenenMarker(t *testing.T) {
	b := signalBed(t, true, false)
	if err := b.st.MerkeFehlgriff(b.result.Key(), "buchen"); err != nil || b.st.Journal().Marker != nil {
		t.Fatal(err, b.st.Journal().Marker)
	}
	fremd := b.result
	fremd.JobID = "22345678-1234-4234-8234-123456789abc"
	if err := b.st.Mark(fremd, "started"); err != nil {
		t.Fatal(err)
	}
	if err := b.st.MerkeFehlgriff(b.result.Key(), "buchen"); err != nil || b.st.Journal().Marker.Result.ElementFehlt != nil {
		t.Fatal(err, b.st.Journal().Marker)
	}
}

func TestConfigElementFehltOptionalUndStreng(t *testing.T) {
	for name, tc := range map[string]struct {
		body     string
		ok, want bool
	}{
		"fehlt":        {configJSON(""), true, false},
		"true":         {configJSON(`,"element_fehlt":true`), true, true},
		"false":        {configJSON(`,"element_fehlt":false`), true, false},
		"null":         {configJSON(`,"element_fehlt":null`), false, false},
		"Zeichenkette": {configJSON(`,"element_fehlt":"true"`), false, false},
		"doppelt":      {configJSON(`,"element_fehlt":true,"element_fehlt":false`), false, false},
	} {
		t.Run(name, func(t *testing.T) {
			a := l1API(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, tc.body) })
			c, err := a.Config(context.Background())
			if (err == nil) != tc.ok || (tc.ok && c.ElementFehlt != tc.want) || (!tc.ok && !errors.Is(err, ErrProtocol)) {
				t.Fatal(c.ElementFehlt, err)
			}
		})
	}
	a := l1API(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"contract":6,"device":{"id":"aaaaaaaaaaaaaaaa","name":"S","kind":"server"},"expected_account":"","start_policy":{"mode":"always","idle_minutes":0},"heartbeat_s":60,"poll_hold_s":25,"element_fehlt":true}`)
	})
	a.contract = 6
	if _, err := a.Config(context.Background()); !errors.Is(err, ErrProtocol) {
		t.Fatal("der Server-Läufer nimmt das Feld an", err)
	}
}

// Der Header steht genau einmal am Abruf der Konfiguration, auch an der Frage nach dem Fensteraufbau, sonst nirgends;
// der Server-Läufer sendet ihn nie.
func TestElementHeaderNurAnDerKonfiguration(t *testing.T) {
	var gesehen []string
	a := l1API(t, func(w http.ResponseWriter, r *http.Request) {
		gesehen = append(gesehen, r.URL.Path+" "+strings.Join(r.Header.Values(ElementHeader), "|"))
		io.WriteString(w, `{}`)
	})
	ctx := context.Background()
	a.Config(ctx)
	a.OberflaecheSkripte(ctx)
	a.Manifest(ctx)
	a.Claim(ctx)
	a.Report(ctx, Result{})
	if err := a.Server("rootless"); err != nil {
		t.Fatal(err)
	}
	a.Config(ctx)
	const v1 = "/api/device/v1/"
	want := []string{v1 + "config 1", v1 + "config 1", v1 + "manifest ", v1 + "jobs/claim ", v1 + "runs/result ", v1 + "config "}
	if !slices.Equal(gesehen, want) {
		t.Fatalf("%q", gesehen)
	}
}

// SEC V1: Das Signal geht nie still verloren. Trug der abgewiesene Versuch einen Aufbau, fällt zuerst nur der weg; erst
// ein 400 ohne Aufbau nimmt das Signal weg, und das steht genau einmal und ohne Namen im Protokoll.
func TestElementSignalFaelltErstNachDemAufbau(t *testing.T) {
	b := signalBed(t, true, false)
	elAn(b)
	b.engine.Log = &Logger{Root: t.TempDir()}
	protokoll := func() string {
		raw, err := os.ReadFile(filepath.Join(b.engine.Log.Root, "runner.log"))
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		return string(raw)
	}
	l5PythonScript(t, b, elSkript)
	r := b.execute()
	s := elAPI(t, b, 400, 400, 204)
	elZustellen(t, b, r)
	if got := protokoll(); got != "" {
		t.Fatalf("Protokoll, obwohl nur der Aufbau wegfiel: %q", got)
	}
	b.engine.deliverOne(context.Background())
	b.engine.deliverOne(context.Background())
	if s.feld(t, 0) != elErwartet || s.signal(t, 0) != `"buchen"` ||
		s.feld(t, 1) != "" || s.signal(t, 1) != `"buchen"` ||
		s.feld(t, 2) != "" || s.signal(t, 2) != "" || len(b.st.Journal().Results) != 0 {
		t.Fatalf("%q", s.koerper)
	}
	if got := protokoll(); got != "13 1\n" {
		t.Fatalf("Protokoll %q", got)
	}
}

// Sagt der Kern vor dem Senden nein zum Aufbau und weist dann den Bericht ab, war kein Aufbau dabei: Das Signal fällt.
func TestElementSignalNachNeinDesKerns(t *testing.T) {
	b := signalBed(t, true, false)
	elAn(b)
	l5PythonScript(t, b, elSkript)
	r := b.execute()
	b.engine.AufbauErlaubt = elAntwort(false, nil)
	s := elAPI(t, b, 400, 204)
	elZustellen(t, b, r)
	b.engine.deliverOne(context.Background())
	if s.feld(t, 0) != "" || s.signal(t, 0) != `"buchen"` || s.signal(t, 1) != "" || len(b.st.Journal().Results) != 0 {
		t.Fatalf("%q", s.koerper)
	}
}
