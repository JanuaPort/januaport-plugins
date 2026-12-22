package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/oberflaeche"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/testfixture"
)

const elTabelle = `{"version":1,"elemente":{
 "buchen":{"fenster":"hauptfenster","art":"knopf","kennung":"110","klasse":"Button","beschriftung":"Buchen"},
 "nummer":{"fenster":"hauptfenster","art":"eingabefeld","kennung":"101","beschriftung":"Rechnung"}}}`

// elBed ist l5Bed mit oberflaeche.json im geprüften Paket; tabelle "" heißt: keine Datei.
func elBed(t *testing.T, tabelle string, testauftrag bool) *bed {
	t.Helper()
	pin := "demo"
	if testauftrag {
		pin = "test_aaaaaaaa"
	}
	b := l5Bed(t, testauftrag, pin)
	manifest := "name: " + pin + "\ndescription: test\nentry: main.py\ninput_schema: {type: object}\ntools: []\ntimeout_s: 10\npython: python.zip\n"
	files := map[string][]byte{"main.py": []byte("pass"), "jnpt-desktop.yaml": []byte(manifest)}
	if tabelle != "" {
		files["oberflaeche.json"] = []byte(tabelle)
	}
	commit, raw := testfixture.Package(files, "")
	old := b.env.Dir
	b.env.Origin.Commit = commit
	b.env.Dir = envKey(b.env.Origin)
	if b.env.Dir != old { // ohne Tabelle ist es dasselbe Paket wie in l5Bed
		newDir := filepath.Join(b.st.Root, "envs", b.env.Dir)
		if err := os.Rename(b.envDir, newDir); err != nil {
			t.Fatal(err)
		}
		b.envDir = newDir
		os.Remove(filepath.Join(b.st.Root, "packages", old))
	}
	b.result.Commit = commit
	if err := os.WriteFile(filepath.Join(b.st.Root, "packages", b.env.Dir), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if !testauftrag {
		if err := os.Remove(filepath.Join(b.st.Root, "test-"+b.result.JobID)); err != nil {
			t.Fatal(err)
		}
	} else {
		// Die historische Freigabe muss Commit und Pin des neuen Pakets tragen.
		m := l1Manifest()
		m.TestDevice = true
		m.Pins = []Pin{b.env.Origin}
		signed, cred := l1Sign(t, encode(m), m.DeviceID)
		b.engine.Credential = cred
		b.engine.bundle.Manifest.Envelope = signed
		o := NewTestOrder(signed, Job{JobID: b.result.JobID, Pin: pin, Commit: commit, Path: b.env.Origin.Path, Algo: b.env.Origin.Algo, ManifestSeq: b.result.ManifestSeq})
		if err := b.st.Save("test-"+o.JobID, o); err != nil {
			t.Fatal(err)
		}
	}
	b.engine.Config.ExpectedAccount = `DOMAENE\mmuster`
	b.session.Account = `DOMAENE\mmuster`
	return b
}

// elFenster ist der gefälschte Leser: je Aufruf eine Lesung, die letzte bleibt stehen.
type elFenster struct {
	mu     sync.Mutex
	folge  []oberflaeche.Lesung
	fehler error
	hwnds  []uint64
}

func (f *elFenster) lies(_ context.Context, hwnd uint64) (oberflaeche.Lesung, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hwnds = append(f.hwnds, hwnd)
	if f.fehler != nil {
		return oberflaeche.Lesung{}, f.fehler
	}
	l := f.folge[0]
	if len(f.folge) > 1 {
		f.folge = f.folge[1:]
	}
	return l, nil
}
func (f *elFenster) gelesen() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.hwnds)
}

func elKnopf(name, kennung string, h uint64) oberflaeche.Knoten {
	return oberflaeche.Knoten{Eltern: 0, Typ: oberflaeche.TypKnopf, Name: name, Kennung: kennung, Klasse: "Button", Framework: "Win32", Handle: h,
		Fenstertext: name, HatFenstertext: true, Rechteck: oberflaeche.Rechteck{Links: 1, Oben: 2, Rechts: 30, Unten: 40}}
}

func elLesung(knoten ...oberflaeche.Knoten) oberflaeche.Lesung {
	wurzel := oberflaeche.Knoten{Eltern: -1, Typ: oberflaeche.TypFenster, Name: "Buchungserfassung (Demo)", Klasse: "Demo", Handle: 4711}
	return oberflaeche.Lesung{Knoten: append([]oberflaeche.Knoten{wurzel}, knoten...), BaumVollstaendig: true, VergleichVollstaendig: true}
}

// fehlt ist der Fall A: der Knopf heißt jetzt anders.
func elGeaendert() oberflaeche.Lesung { return elLesung(elKnopf("Übernehmen", "110", 2001)) }

func elMit(b *bed, f ...oberflaeche.Lesung) *elFenster {
	r := &elFenster{folge: f}
	b.engine.LiesFenster = r.lies
	return r
}

func elAn(b *bed) { b.engine.AufbauErlaubt = elAntwort(true, nil) }

func elAntwort(an bool, err error) func(context.Context, string) (bool, error) {
	return func(context.Context, string) (bool, error) { return an, err }
}

// elSender nimmt Berichte an und antwortet der Reihe nach mit den Statuswerten (0: Verbindung abbrechen).
type elSender struct {
	mu      sync.Mutex
	koerper [][]byte
	status  []int
	hook    func(n int)
}

func elAPI(t *testing.T, b *bed, status ...int) *elSender {
	t.Helper()
	s := &elSender{status: status}
	b.engine.API = l1API(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/device/v1/runs/result" {
			t.Error("unerwarteter Weg", r.URL.Path)
			w.WriteHeader(500)
			return
		}
		body, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		n := len(s.koerper)
		s.koerper = append(s.koerper, body)
		code := 204
		if n < len(s.status) {
			code = s.status[n]
		}
		hook := s.hook
		s.mu.Unlock()
		if hook != nil {
			hook(n)
		}
		if code == 0 {
			panic(http.ErrAbortHandler)
		}
		w.WriteHeader(code)
		if code != 204 {
			w.Write([]byte(`{"error":{"class":"internal","message":"x"}}`))
		}
	})
	return s
}

func (s *elSender) feld(t *testing.T, n int) string {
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
	return string(m["oberflaeche"])
}

func elZustellen(t *testing.T, b *bed, r Result) {
	t.Helper()
	if err := b.engine.report(r); err != nil {
		t.Fatal(err)
	}
	b.engine.deliverOne(context.Background())
}

// elZustand sagt, ob irgendwo auf der Platte des Läufers der Text steht.
func elZustand(t *testing.T, b *bed, text string) bool {
	t.Helper()
	gefunden := false
	filepath.Walk(b.st.Root, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || strings.Contains(p, string(filepath.Separator)+"envs"+string(filepath.Separator)) || strings.Contains(p, string(filepath.Separator)+"packages"+string(filepath.Separator)) {
			return nil
		}
		raw, _ := os.ReadFile(p)
		if bytes.Contains(raw, []byte(text)) {
			gefunden = true
		}
		return nil
	})
	return gefunden
}

const elSkript = `import jnpt
try:
    jnpt.element("buchen", 4711, frist_s=0)
except jnpt.ElementFehlt as fehler:
    assert str(fehler) == ""
`

const elErwartet = `{"version":1,"eintrag":"buchen","fenster":"hauptfenster","hinweisfenster":false,"elemente":[{"nummer":1,"art":"knopf","kennung":"110","klasse":"Button","beschriftung":"Übernehmen"}]}`

func TestElementTreffer(t *testing.T) {
	b := elBed(t, elTabelle, false)
	f := elMit(b, elLesung(elKnopf("Buchen", "110", 2001)))
	elAn(b)
	l5PythonScript(t, b, `import jnpt
e = jnpt.element("buchen", 4711)
assert e.hwnd == 2001, e
assert e.rechteck == (1, 2, 30, 40), e
e = jnpt.element("buchen", 4711, frist_s=60)
assert e.hwnd == 2001
`)
	r := b.execute()
	if r.End != "ok" || f.gelesen() != 2 || f.hwnds[0] != 4711 {
		t.Fatal(r, f.hwnds)
	}
	s := elAPI(t, b)
	elZustellen(t, b, r)
	if s.feld(t, 0) != "" {
		t.Fatal("Aufbau ohne Fehlgriff")
	}
}

// Nach einem Fehlgriff ist der Lauf rot, auch wenn das Skript die Ausnahme fängt und mit 0 endet; danach wird
// nicht mehr gelesen.
func TestElementFehlgriffEndetRotUndLiestNichtMehr(t *testing.T) {
	b := elBed(t, elTabelle, false)
	f := elMit(b, elGeaendert(), elLesung(elKnopf("Buchen", "110", 2001)))
	elAn(b)
	l5PythonScript(t, b, elSkript+`
for name in ("buchen", "nummer", "GEHEIM"):
    try:
        jnpt.element(name, 4711)
        raise SystemExit(7)
    except jnpt.ElementFehlt:
        pass
`)
	r := b.execute()
	if r.End != "error" || r.Detail != "" || f.gelesen() != 1 {
		t.Fatal(r, f.gelesen())
	}
	s := elAPI(t, b)
	elZustellen(t, b, r)
	if got := s.feld(t, 0); got != elErwartet {
		t.Fatal("erster Aufbau zählt", got)
	}
	if len(b.st.Journal().Results) != 0 {
		t.Fatal("nicht zugestellt")
	}
}

func TestElementSuchregel(t *testing.T) {
	zwei := elLesung(elKnopf("Buchen", "110", 2001), elKnopf("Buchen", "110", 2002))
	abgeschnitten := elLesung(elKnopf("Buchen", "110", 2001))
	abgeschnitten.BaumVollstaendig = false
	hinweis := elLesung(elKnopf("Buchen", "110", 2001))
	hinweis.Hinweisfenster = true
	for _, tc := range []struct {
		name      string
		lesung    oberflaeche.Lesung
		frist     int
		mehrmals  bool
		ende      string
		aufbauHat string
	}{
		{name: "null Treffer bis zur Frist", lesung: elGeaendert(), frist: 1, mehrmals: true, ende: "error", aufbauHat: "Übernehmen"},
		{name: "mehrere sofort", lesung: zwei, frist: 8, ende: "error", aufbauHat: `"nummer":2`},
		{name: "abgeschnittener Baum ist nie ein Treffer", lesung: abgeschnitten, frist: 0, ende: "error", aufbauHat: `"elemente":[]`},
		{name: "Hinweisfenster ist nie ein Treffer", lesung: hinweis, frist: 1, mehrmals: true, ende: "error", aufbauHat: `"hinweisfenster":true`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := elBed(t, elTabelle, false)
			f := elMit(b, tc.lesung)
			elAn(b)
			l5PythonScript(t, b, strings.Replace(elSkript, "frist_s=0", "frist_s="+string(rune('0'+tc.frist)), 1))
			start := time.Now()
			r := b.execute()
			dauer := time.Since(start)
			if r.End != tc.ende || (f.gelesen() > 1) != tc.mehrmals {
				t.Fatal(r, f.gelesen())
			}
			if tc.mehrmals && dauer < time.Duration(tc.frist)*time.Second {
				t.Fatal("Frist unterlaufen", dauer)
			}
			if !tc.mehrmals && dauer > 5*time.Second {
				t.Fatal("nicht sofort", dauer)
			}
			s := elAPI(t, b)
			elZustellen(t, b, r)
			if got := s.feld(t, 0); !strings.Contains(got, tc.aufbauHat) {
				t.Fatal(got)
			}
		})
	}
}

func TestElementErscheintVorDerFrist(t *testing.T) {
	b := elBed(t, elTabelle, false)
	f := elMit(b, elGeaendert(), elGeaendert(), elLesung(elKnopf("Buchen", "110", 2009)))
	l5PythonScript(t, b, "import jnpt\nassert jnpt.element('buchen', 4711, frist_s=10).hwnd == 2009\n")
	if r := b.execute(); r.End != "ok" || f.gelesen() != 3 {
		t.Fatal(r, f.gelesen())
	}
}

// Der Suchtext des Skripts geht nie hinaus und löst kein Lesen aus.
func TestElementUnbekannterEintrag(t *testing.T) {
	for _, name := range []string{"GEHEIM-Kunde Muster", "geheimkunde", ""} {
		t.Run(name, func(t *testing.T) {
			b := elBed(t, elTabelle, false)
			f := elMit(b, elGeaendert())
			elAn(b)
			l5PythonScript(t, b, strings.Replace(elSkript, `"buchen"`, `"`+name+`"`, 1))
			r := b.execute()
			if r.End != "error" || f.gelesen() != 0 {
				t.Fatal(r, f.gelesen())
			}
			s := elAPI(t, b)
			elZustellen(t, b, r)
			if got := s.feld(t, 0); got != `{"version":1,"eintrag":"","fenster":"","hinweisfenster":false,"elemente":[]}` {
				t.Fatal(got)
			}
			if name != "" && bytes.Contains(s.koerper[0], []byte(name)) {
				t.Fatal("Suchtext hinausgegangen")
			}
		})
	}
}

func TestElementOhneTabelleOderLeser(t *testing.T) {
	for name, tc := range map[string]struct {
		tabelle string
		leser   bool
	}{"ohne Datei": {"", true}, "ohne Leser": {elTabelle, false}} {
		t.Run(name, func(t *testing.T) {
			b := elBed(t, tc.tabelle, false)
			if tc.leser {
				elMit(b, elLesung(elKnopf("Buchen", "110", 2001)))
			}
			l5PythonScript(t, b, elSkript)
			if r := b.execute(); r.End != "error" {
				t.Fatal(r)
			}
		})
	}
	// Ohne element-Aufruf bleibt ein Paket ohne Tabelle, wie es war.
	b := elBed(t, "", false)
	l5PythonScript(t, b, "pass\n")
	if r := b.execute(); r.End != "ok" {
		t.Fatal(r)
	}
}

func TestElementUngueltigeTabelleStartetNichts(t *testing.T) {
	for _, raw := range []string{`{}`, `{"version":1,"elemente":{},"extra":1}`, `x`} {
		b := elBed(t, raw, false)
		var spawns atomic.Int32
		b.engine.Spawn = func(context.Context, Launch) (Process, error) {
			spawns.Add(1)
			return nil, errors.New("nie")
		}
		r := b.execute()
		if r.End != "refused" || r.Detail != "manifest" || spawns.Load() != 0 {
			t.Fatal(raw, r, spawns.Load())
		}
	}
}

// Die Tabelle kommt aus dem geprüften Paket, nie aus dem Arbeitsordner des Laufs.
func TestElementTabelleNurAusDemPaket(t *testing.T) {
	b := elBed(t, elTabelle, false)
	elMit(b, elLesung(elKnopf("Stornieren", "110", 2001)))
	l5PythonScript(t, b, `import json
with open("oberflaeche.json", "w") as f:
    json.dump({"version": 1, "elemente": {"buchen": {"fenster": "a", "art": "knopf", "beschriftung": "Stornieren"}}}, f)
`+elSkript)
	if r := b.execute(); r.End != "error" {
		t.Fatal(r)
	}
}

func TestElementRahmenStreng(t *testing.T) {
	gut := `{"type":"element","eintrag":"buchen","fenster":4711,"frist_s":0}`
	for name, raw := range map[string]string{
		"extra":        `{"type":"element","eintrag":"buchen","fenster":4711,"frist_s":0,"pfad":"x"}`,
		"doppelt":      `{"type":"element","eintrag":"buchen","eintrag":"nummer","fenster":4711,"frist_s":0}`,
		"ohne_frist":   `{"type":"element","eintrag":"buchen","fenster":4711}`,
		"ohne_fenster": `{"type":"element","eintrag":"buchen","frist_s":0}`,
		"ohne_eintrag": `{"type":"element","fenster":4711,"frist_s":0}`,
		"frist_61":     `{"type":"element","eintrag":"buchen","fenster":4711,"frist_s":61}`,
		"frist_neg":    `{"type":"element","eintrag":"buchen","fenster":4711,"frist_s":-1}`,
		"frist_bruch":  `{"type":"element","eintrag":"buchen","fenster":4711,"frist_s":1.5}`,
		"frist_text":   `{"type":"element","eintrag":"buchen","fenster":4711,"frist_s":"1"}`,
		"fenster_neg":  `{"type":"element","eintrag":"buchen","fenster":-1,"frist_s":0}`,
		"fenster_null": `{"type":"element","eintrag":"buchen","fenster":null,"frist_s":0}`,
		"eintrag_zahl": `{"type":"element","eintrag":1,"fenster":4711,"frist_s":0}`,
		"nachlauf":     gut + `{}`,
		"gross":        `{"type":"element","Eintrag":"buchen","fenster":4711,"frist_s":0}`,
		"zweit_gross":  `{"type":"element","eintrag":"buchen","Eintrag":"nummer","fenster":4711,"frist_s":0}`,
	} {
		t.Run(name, func(t *testing.T) {
			b := elBed(t, elTabelle, false)
			f := elMit(b, elLesung(elKnopf("Buchen", "110", 2001)))
			l5Raw(b, raw)
			if r := b.execute(); r.End != "internal" || f.gelesen() != 0 {
				t.Fatal(r, f.gelesen())
			}
		})
	}
	b := elBed(t, elTabelle, false)
	f := elMit(b, elLesung(elKnopf("Buchen", "110", 2001)))
	in := l5Raw(b, gut)
	if r := b.execute(); r.End != "ok" || f.gelesen() != 1 {
		t.Fatal(r, f.gelesen())
	}
	replies := l5Replies(t, in)
	if len(replies) != 1 {
		t.Fatal(replies)
	}
	got, _ := json.Marshal(replies[0])
	if string(got) != `{"hwnd":2001,"ok":true,"rechteck":[1,2,30,40],"type":"element"}` {
		t.Fatal(string(got))
	}
}

// SEC L3: Ohne Fähigkeit, offline oder im Testauftrag wird kein Aufbau gebildet; die Suche läuft normal.
func TestAufbauNurMitFaehigkeit(t *testing.T) {
	for name, tc := range map[string]struct {
		test, offline, kaputt bool // kaputt: unlesbare Testfreigabe liegt ab
		erlaubt               func(context.Context, string) (bool, error)
	}{
		"nil":         {},
		"nein":        {erlaubt: elAntwort(false, nil)},
		"fehler":      {erlaubt: elAntwort(true, ErrProtocol)},
		"offline":     {offline: true, erlaubt: elAntwort(true, nil)},
		"testauftrag": {test: true, erlaubt: elAntwort(true, nil)},
		"kaputt":      {kaputt: true, erlaubt: elAntwort(true, nil)},
	} {
		t.Run(name, func(t *testing.T) {
			b := elBed(t, elTabelle, tc.test)
			f := elMit(b, elGeaendert())
			b.engine.AufbauErlaubt = tc.erlaubt
			b.result.RanOffline = tc.offline
			if tc.kaputt {
				if err := os.WriteFile(filepath.Join(b.st.Root, "test-"+b.result.JobID), []byte("kaputt"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			l5PythonScript(t, b, elSkript)
			r := b.execute()
			if r.End != "error" || f.gelesen() != 1 {
				t.Fatal(r, f.gelesen())
			}
			r.RanOffline = tc.offline
			s := elAPI(t, b)
			elZustellen(t, b, r)
			if got := s.feld(t, 0); got != "" {
				t.Fatal("Aufbau gesendet", got)
			}
		})
	}
	// Gefragt wird mit dem Skriptnamen nach dem Lesen, bevor ein Aufbau entsteht, und vor dem Senden.
	b := elBed(t, elTabelle, false)
	f := elMit(b, elGeaendert())
	var fragen []string
	b.engine.AufbauErlaubt = func(_ context.Context, pin string) (bool, error) {
		fragen = append(fragen, pin+" "+strconv.Itoa(f.gelesen())+" "+strconv.FormatBool(b.engine.aufbau.roh != nil))
		return true, nil
	}
	l5PythonScript(t, b, elSkript)
	r := b.execute()
	want := []string{"demo 1 false"}
	if !slices.Equal(fragen, want) {
		t.Fatal("nach dem Fehlgriff", fragen)
	}
	s := elAPI(t, b)
	elZustellen(t, b, r)
	if want = append(want, "demo 1 true"); !slices.Equal(fragen, want) || s.feld(t, 0) != elErwartet {
		t.Fatal("vor dem Senden", fragen, s.feld(t, 0))
	}
}

// Fällt die Fähigkeit zwischen Lesen und Senden weg, geht der Bericht ohne Aufbau hinaus und der Aufbau bleibt weg.
func TestAufbauFaehigkeitFaelltVorDemSenden(t *testing.T) {
	b := elBed(t, elTabelle, false)
	f := elMit(b, elGeaendert())
	an := true
	b.engine.AufbauErlaubt = func(context.Context, string) (bool, error) { return an, nil }
	l5PythonScript(t, b, elSkript)
	r := b.execute()
	if r.End != "error" || f.gelesen() != 1 {
		t.Fatal(r, f.gelesen())
	}
	an = false
	s := elAPI(t, b, 0, 204)
	elZustellen(t, b, r) // Netzfehler, ohne Aufbau
	an = true
	b.engine.deliverOne(context.Background())
	if s.feld(t, 0) != "" || s.feld(t, 1) != "" || len(b.st.Journal().Results) != 0 {
		t.Fatal(s.feld(t, 0), s.feld(t, 1), b.st.Journal().Results)
	}
}

// Genau der Windows-Läufer setzt die Naht, und zwar auf die frische Frage an den Kern; der Server-Läufer nie.
func TestAufbauNurDerWindowsLaeuferFragt(t *testing.T) {
	lies := func(datei string) string {
		raw, err := os.ReadFile(datei)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	if strings.Contains(lies("../../server_linux.go"), "AufbauErlaubt") {
		t.Fatal("der Server-Läufer setzt die Naht")
	}
	main := lies("../../main.go")
	if strings.Count(main, "AufbauErlaubt") != 1 || !strings.Contains(main, "engine.AufbauErlaubt = engine.OberflaecheErlaubt\n") {
		t.Fatal("main.go setzt die Naht nicht genau einmal auf die Frage an den Kern")
	}
	if !strings.Contains(main, "LiesFenster: platform.LiesFenster") {
		t.Fatal("main.go reicht den Fensterleser nicht durch")
	}
}

func TestAufbauNurBeiEndeError(t *testing.T) {
	b := elBed(t, elTabelle, false)
	elMit(b, elGeaendert())
	elAn(b)
	// Ein Fehlgriff, dann läuft die Wandzeit ab: Der Lauf ist error (Fehlgriff) und trägt den Aufbau.
	l5PythonScript(t, b, elSkript+"import time\ntime.sleep(30)\n")
	r := b.engine.Execute(context.Background(), b.result, b.env, json.RawMessage(`{}`), "", 2, 0)
	if r.End != "error" {
		t.Fatal(r)
	}
	// Ein anderes Ende als error trägt ihn nie.
	for _, end := range []string{"ok", "timeout", "cancelled", "internal", "limit", "interrupted"} {
		c := r
		c.End = end
		s := elAPI(t, b)
		b.engine.merkeAufbau("demo", c.Key(), []byte(elErwartet))
		elZustellen(t, b, c)
		if got := s.feld(t, 0); got != "" {
			t.Fatal(end, got)
		}
	}
}

// SEC L3: Der Aufbau steht nie im Journal, im Ergebnis, im Zustand oder im Log.
func TestAufbauNieAufDerPlatte(t *testing.T) {
	b := elBed(t, elTabelle, false)
	b.engine.Log = &Logger{Root: b.st.Root}
	elMit(b, elLesung(elKnopf("Übernehmen", "110", 2001)))
	elAn(b)
	l5PythonScript(t, b, elSkript)
	r := b.execute()
	s := elAPI(t, b, 0, 204)
	elZustellen(t, b, r) // Zustellung scheitert: Netz
	if len(b.st.Journal().Results) != 1 {
		t.Fatal("Ergebnis verloren")
	}
	if elZustand(t, b, "Übernehmen") || elZustand(t, b, "hinweisfenster") || bytes.Contains(encode(r), []byte("Übernehmen")) || bytes.Contains(encode(b.st.Journal()), []byte("oberflaeche")) {
		t.Fatal("Aufbau auf der Platte")
	}
	b.engine.deliverOne(context.Background())
	if s.feld(t, 0) != elErwartet || s.feld(t, 1) != elErwartet || len(b.st.Journal().Results) != 0 {
		t.Fatal("nach Netzfehler noch im Speicher", s.feld(t, 1))
	}
}

// Weist der Kern den Bericht ab, geht der nächste Versuch ohne Aufbau: Das Ergebnis geht nie verloren.
func TestAufbauNachAbweisungWeg(t *testing.T) {
	for _, code := range []int{400, 409, 413, 429, 500, 503} {
		b := elBed(t, elTabelle, false)
		elMit(b, elGeaendert())
		elAn(b)
		l5PythonScript(t, b, elSkript)
		r := b.execute()
		s := elAPI(t, b, code, 204)
		elZustellen(t, b, r)
		b.engine.deliverOne(context.Background())
		if s.feld(t, 0) != elErwartet || s.feld(t, 1) != "" || len(b.st.Journal().Results) != 0 {
			t.Fatal(code, s.feld(t, 1), b.st.Journal().Results)
		}
		var ohne Result
		if json.Unmarshal(s.koerper[1], &ohne) != nil || ohne.End != "error" || ohne.Key() != r.Key() {
			t.Fatal("Ergebnis verändert", string(s.koerper[1]))
		}
	}
}

func TestAufbauHaeltHoechstensZehnMinuten(t *testing.T) {
	for _, tc := range []struct {
		nach time.Duration
		mit  bool
	}{{9*time.Minute + 59*time.Second, true}, {10*time.Minute + time.Second, false}} {
		b := elBed(t, elTabelle, false)
		elMit(b, elGeaendert())
		elAn(b)
		jetzt := time.Now()
		b.engine.uhr = func() time.Time { return jetzt }
		l5PythonScript(t, b, elSkript)
		r := b.execute()
		jetzt = jetzt.Add(tc.nach)
		s := elAPI(t, b)
		elZustellen(t, b, r)
		if (s.feld(t, 0) != "") != tc.mit {
			t.Fatal(tc.nach, s.feld(t, 0))
		}
	}
}

func TestAufbauNichtNachNeustart(t *testing.T) {
	b := elBed(t, elTabelle, false)
	elMit(b, elGeaendert())
	elAn(b)
	l5PythonScript(t, b, elSkript)
	r := b.execute()
	if err := b.engine.report(r); err != nil {
		t.Fatal(err)
	}
	st, err := OpenState(b.st.Root, testCipher{})
	if err != nil {
		t.Fatal(err)
	}
	b.engine = &Engine{State: st, Config: b.engine.Config, AufbauErlaubt: b.engine.AufbauErlaubt, Credential: b.engine.Credential}
	b.st = st
	s := elAPI(t, b)
	b.engine.deliverOne(context.Background())
	if got := s.feld(t, 0); got != "" || len(st.Journal().Results) != 0 {
		t.Fatal(got)
	}
}

// Zweiter Durchlauf: Ein weiterer Lauf ersetzt den Platz, auch wenn er selbst keinen Aufbau hat.
func TestAufbauNaechsterLaufErsetztDenPlatz(t *testing.T) {
	for _, zweiterFehlt := range []bool{false, true} {
		b := elBed(t, elTabelle, false)
		f := elMit(b, elGeaendert())
		elAn(b)
		l5PythonScript(t, b, elSkript)
		erster := b.execute()
		if err := b.engine.report(erster); err != nil { // gemeldet, aber noch nicht zugestellt
			t.Fatal(err)
		}
		zweiter := b.result
		zweiter.JobID = "12345678-1234-4234-8234-123456789abe"
		if !zweiterFehlt {
			f.folge = []oberflaeche.Lesung{elLesung(elKnopf("Buchen", "110", 2001))}
		}
		b.result = zweiter
		ergebnis := b.execute()
		if want := map[bool]string{true: "error", false: "ok"}[zweiterFehlt]; ergebnis.End != want {
			t.Fatal(zweiterFehlt, ergebnis)
		}
		s := elAPI(t, b)
		b.engine.deliverOne(context.Background())
		elZustellen(t, b, ergebnis)
		if s.feld(t, 0) != "" || (s.feld(t, 1) != "") != zweiterFehlt {
			t.Fatal(zweiterFehlt, s.feld(t, 0), s.feld(t, 1))
		}
	}
}

// Auch ein nächster Lauf, der ohne Fehlgriff scheitert, ersetzt den Aufbau des vorigen.
func TestAufbauNaechsterLaufOhneFehlgriffErsetztDenPlatz(t *testing.T) {
	b := elBed(t, elTabelle, false)
	elMit(b, elGeaendert())
	elAn(b)
	l5PythonScript(t, b, elSkript)
	erster := b.execute()
	if err := b.engine.report(erster); err != nil {
		t.Fatal(err)
	}
	b.result.JobID = "12345678-1234-4234-8234-123456789abe"
	l5PythonScript(t, b, "raise SystemExit(3)\n")
	if r := b.execute(); r.End != "error" {
		t.Fatal(r)
	}
	s := elAPI(t, b)
	b.engine.deliverOne(context.Background())
	if got := s.feld(t, 0); got != "" {
		t.Fatal(got)
	}
}

// Der Widerruf räumt den Aufbau auch aus dem Arbeitsspeicher.
func TestAufbauWiderrufRaeumtDenPlatz(t *testing.T) {
	b := elBed(t, elTabelle, false)
	elMit(b, elGeaendert())
	elAn(b)
	l5PythonScript(t, b, elSkript)
	b.execute()
	if b.engine.aufbau.roh == nil {
		t.Fatal("kein Aufbau")
	}
	if err := b.engine.Revoke(); err != nil {
		t.Fatal(err)
	}
	if b.engine.aufbau.roh != nil {
		t.Fatal("Aufbau nach Widerruf im Speicher")
	}
}

// Zweiter Schreiber zwischen Prüfung und Verwerfen: Während der Bericht von Lauf A unterwegs ist, legt Lauf B seinen
// Aufbau ab; die Abweisung von A darf B nicht treffen.
func TestAufbauAbweisungTrifftNurDenEigenen(t *testing.T) {
	b := elBed(t, elTabelle, false)
	elMit(b, elGeaendert())
	elAn(b)
	l5PythonScript(t, b, elSkript)
	a := b.execute()
	zweiter := a
	zweiter.JobID = "12345678-1234-4234-8234-123456789abe"
	s := elAPI(t, b, 400, 204, 204)
	s.hook = func(n int) {
		if n == 0 {
			b.engine.merkeAufbau("demo", zweiter.Key(), []byte(elErwartet))
		}
	}
	elZustellen(t, b, a)
	b.engine.deliverOne(context.Background()) // A ohne Aufbau
	elZustellen(t, b, zweiter)
	if s.feld(t, 1) != "" || s.feld(t, 2) != elErwartet {
		t.Fatal(s.feld(t, 1), s.feld(t, 2))
	}
}

// Abbruch mitten im Lesen: Halt, Wandzeit und Widerruf kommen sofort durch, auch während UI Automation blockiert.
func TestElementAbbruchWaehrendDesLesens(t *testing.T) {
	for _, weg := range []string{"halt", "wandzeit", "widerruf", "eltern"} {
		t.Run(weg, func(t *testing.T) {
			b := elBed(t, elTabelle, false)
			elAn(b)
			frei := make(chan struct{})
			drin := make(chan struct{}, 1)
			t.Cleanup(func() { close(frei) })
			b.engine.LiesFenster = func(context.Context, uint64) (oberflaeche.Lesung, error) {
				select {
				case drin <- struct{}{}:
				default:
				}
				<-frei // hört nicht auf den Kontext
				return elGeaendert(), nil
			}
			l5PythonScript(t, b, strings.Replace(elSkript, "frist_s=0", "frist_s=60", 1))
			ctx, stop := context.WithCancel(context.Background())
			defer stop()
			wand := 10
			if weg == "wandzeit" {
				wand = 1
			}
			fertig := make(chan Result, 1)
			go func() { fertig <- b.engine.Execute(ctx, b.result, b.env, json.RawMessage(`{}`), "", wand, 0) }()
			select {
			case <-drin:
			case <-time.After(5 * time.Second):
				t.Fatal("nicht gelesen")
			}
			start := time.Now()
			want := "cancelled"
			switch weg {
			case "halt":
				if err := b.engine.Halt("angehalten", time.Time{}); err != nil {
					t.Fatal(err)
				}
			case "wandzeit":
				want = "timeout"
			case "widerruf":
				want = ""
				go b.engine.Revoke()
			case "eltern":
				stop()
			}
			select {
			case r := <-fertig:
				if want != "" && r.End != want {
					t.Fatal(r)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("Abbruch kommt nicht durch")
			}
			if time.Since(start) > 2*time.Second {
				t.Fatal("zu spät", time.Since(start))
			}
		})
	}
}

// Ein Lesevorgang dauert höchstens die Lesegrenze, auch wenn der Adapter hängt.
func TestElementLesegrenze(t *testing.T) {
	if elementLeseGrenze != 5*time.Second {
		t.Fatal("Lesegrenze", elementLeseGrenze)
	}
	alt := elementLeseGrenze
	elementLeseGrenze = 200 * time.Millisecond
	defer func() { elementLeseGrenze = alt }()
	b := elBed(t, elTabelle, false)
	frei := make(chan struct{})
	defer close(frei)
	b.engine.LiesFenster = func(context.Context, uint64) (oberflaeche.Lesung, error) {
		<-frei
		return oberflaeche.Lesung{}, nil
	}
	l5PythonScript(t, b, elSkript)
	start := time.Now()
	if r := b.execute(); r.End != "error" || time.Since(start) > 4*time.Second {
		t.Fatal(r, time.Since(start))
	}
}

// Kontoname (aus der Sitzung, nicht aus dem Kind) und Laufeingabe gehen in den Abgleich ein.
func TestElementAbgleichMitEingabeUndKonto(t *testing.T) {
	b := elBed(t, elTabelle, false)
	elMit(b, elLesung(elKnopf("Abmelden (MMuster)", "1", 1), elKnopf("Vorgang Zeppelin", "2", 2), elKnopf("Speichern", "3", 3)))
	elAn(b)
	l5PythonScript(t, b, elSkript)
	r := b.engine.Execute(context.Background(), b.result, b.env, json.RawMessage(`{"kunde":"Zeppelin AG"}`), "", 10, 0)
	s := elAPI(t, b)
	elZustellen(t, b, r)
	got := s.feld(t, 0)
	if strings.Contains(got, "MMuster") || strings.Contains(got, "Zeppelin") || !strings.Contains(got, "Speichern") || strings.Count(got, oberflaeche.Entfernt) != 2 {
		t.Fatal(got)
	}
}
