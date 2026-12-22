package client

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// schalterKern ist ein Kern mit Konfiguration und Ergebnisannahme. config und bericht wählen je Aufruf (ab 0) die
// Antwort: ein Körper, oder ein Sonderfall.
type schalterKern struct {
	mu       sync.Mutex
	fragen   int
	berichte []string
	config   func(n int) string
	bericht  func(n int) int // 0: Verbindung abbrechen; nil: immer 204
}

const (
	kernBricht     = "!bricht"
	kernFehler     = "!500"
	kernHaengt     = "!haengt"
	kernWiderrufen = "!401"
)

func schalterBed(t *testing.T, config func(int) string, bericht func(int) int) (*bed, *schalterKern) {
	t.Helper()
	b := elBed(t, elTabelle, false)
	k := &schalterKern{config: config, bericht: bericht}
	ende := make(chan struct{})
	b.engine.Credential.DeviceID = "aaaaaaaaaaaaaaaa"
	b.engine.API = l1API(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Connection", "close") // sonst wiederholt net/http ein abgebrochenes GET von selbst
		k.mu.Lock()
		defer k.mu.Unlock()
		switch r.URL.Path {
		case "/api/device/v1/config":
			n := k.fragen
			k.fragen++
			switch v := k.config(n); v {
			case kernBricht:
				panic(http.ErrAbortHandler)
			case kernFehler:
				w.WriteHeader(500)
				io.WriteString(w, `{"error":{"class":"internal"}}`)
			case kernWiderrufen:
				w.WriteHeader(401)
				io.WriteString(w, `{"error":{"class":"revoked"}}`)
			case kernHaengt:
				k.mu.Unlock()
				select {
				case <-r.Context().Done():
				case <-ende:
				}
				k.mu.Lock()
			default:
				io.WriteString(w, v)
			}
		case "/api/device/v1/runs/result":
			body, _ := io.ReadAll(r.Body)
			n := len(k.berichte)
			k.berichte = append(k.berichte, string(body))
			code := 204
			if k.bericht != nil {
				code = k.bericht(n)
			}
			if code == 0 {
				panic(http.ErrAbortHandler)
			}
			w.WriteHeader(code)
		default:
			t.Error("unerwarteter Weg", r.URL.Path)
			w.WriteHeader(500)
		}
	})
	t.Cleanup(func() { close(ende) }) // vor dem Schließen des Servers
	b.engine.AufbauErlaubt = b.engine.OberflaecheErlaubt
	return b, k
}

func (k *schalterKern) stand() (int, []string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.fragen, slices.Clone(k.berichte)
}

func mitListe(liste string) string { return configJSON(`,"oberflaeche":` + liste) }

func folge(antworten ...string) func(int) string {
	return func(n int) string { return antworten[min(n, len(antworten)-1)] }
}

// Die Frage nach den Skripten ist streng: Eine Liste, die der Kern so nie schickt, ist ein Protokollfehler, nie ein Ja.
func TestOberflaecheSkripteStreng(t *testing.T) {
	for name, tc := range map[string]struct {
		body string
		want []string
		ok   bool
	}{
		"fehlt":                 {configJSON(""), nil, true},
		"eins":                  {mitListe(`["demo"]`), []string{"demo"}, true},
		"mehrere":               {mitListe(`["a","demo","z_9"]`), []string{"a", "demo", "z_9"}, true},
		"neben anderen Feldern": {configJSON(`,"folgelauf":true,"sofortstart":"fern","oberflaeche":["demo"]`), []string{"demo"}, true},
		"null":                  {mitListe(`null`), nil, false},
		"Wahrheitswert":         {mitListe(`true`), nil, false},
		"Text":                  {mitListe(`"demo"`), nil, false},
		"Objekt":                {mitListe(`{"demo":true}`), nil, false},
		"Eintrag null":          {mitListe(`[null]`), nil, false},
		"Eintrag Zahl":          {mitListe(`[1]`), nil, false},
		"leerer Name":           {mitListe(`[""]`), nil, false},
		"Großbuchstabe":         {mitListe(`["Demo"]`), nil, false},
		"Stern":                 {mitListe(`["*"]`), nil, false},
		"zu lang":               {mitListe(`["` + strings.Repeat("a", 49) + `"]`), nil, false},
		"unsortiert":            {mitListe(`["b","a"]`), nil, false},
		"doppelter Eintrag":     {mitListe(`["a","a"]`), nil, false},
		"doppeltes Feld":        {configJSON(`,"oberflaeche":["a"],"oberflaeche":["b"]`), nil, false},
		"andere Schreibweise":   {configJSON(`,"Oberflaeche":["a"]`), nil, false},
		"unbekanntes Feld":      {configJSON(`,"oberflaeche":["a"],"neu":1`), nil, false},
		"fremder Vertrag":       {strings.Replace(mitListe(`["a"]`), `"contract":5`, `"contract":7`, 1), nil, false},
		"kein Objekt":           {`[]`, nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			a := l1API(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, tc.body) })
			geraet, got, err := a.OberflaecheSkripte(context.Background())
			if tc.ok != (err == nil) || !slices.Equal(got, tc.want) || (!tc.ok && !errors.Is(err, ErrProtocol)) || (tc.ok && geraet != "aaaaaaaaaaaaaaaa") {
				t.Fatal(geraet, got, err)
			}
		})
	}
}

// Genau ein Header `1`, und nur an dieser Frage: Jede andere Anfrage bleibt, wie sie war, und die normale
// Konfiguration kennt das Feld nicht. Der Server-Läufer fragt nie.
func TestOberflaecheHeaderNurBeiDerFrage(t *testing.T) {
	var mu sync.Mutex
	var gesehen []string
	a := l1API(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		gesehen = append(gesehen, r.Method+" "+r.URL.Path+" "+strings.Join(r.Header.Values(OberflaecheHeader), "|"))
		io.WriteString(w, mitListe(`["demo"]`))
	})
	ctx := context.Background()
	if _, err := a.Config(ctx); !errors.Is(err, ErrProtocol) {
		t.Fatal("die normale Konfiguration nimmt das Feld an", err)
	}
	if _, _, err := a.OberflaecheSkripte(ctx); err != nil {
		t.Fatal(err)
	}
	a.Config(ctx)
	a.Manifest(ctx)
	a.Claim(ctx)
	a.Report(ctx, Result{})
	want := []string{"GET /api/device/v1/config ", "GET /api/device/v1/config 1", "GET /api/device/v1/config ",
		"GET /api/device/v1/manifest ", "POST /api/device/v1/jobs/claim ", "POST /api/device/v1/runs/result "}
	if !slices.Equal(gesehen, want) {
		t.Fatalf("%q", gesehen)
	}
	if err := a.Server("rootless"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.OberflaecheSkripte(ctx); !errors.Is(err, ErrProtocol) || len(gesehen) != len(want) {
		t.Fatal("der Server-Läufer fragt", err, gesehen[len(want):])
	}
}

// Der Schalter gilt so, wie er im Augenblick steht: beim Fehlgriff und noch einmal vor dem Senden. Das Ergebnis geht in
// jedem Fall beim ersten Versuch hinaus.
func TestSchalterFrischBeimFehlgriffUndVorDemSenden(t *testing.T) {
	an, aus := mitListe(`["andere","demo"]`), configJSON("")
	for name, tc := range map[string]struct {
		config func(int) string
		fragen int
		mit    bool
	}{
		"an":                        {folge(an), 2, true},
		"aus":                       {folge(aus), 1, false},
		"nur ein anderes Skript":    {folge(mitListe(`["andere","demo2"]`)), 1, false},
		"dazwischen aus":            {folge(an, aus), 2, false},
		"erst danach an":            {folge(aus, an), 1, false},
		"Fehler beim Fehlgriff":     {folge(kernFehler, an), 1, false},
		"Abbruch beim Fehlgriff":    {folge(kernBricht, an), 1, false},
		"kaputte Liste":             {folge(mitListe(`["demo",""]`)), 1, false},
		"fremdes Gerät":             {folge(strings.Replace(an, "aaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbb", 1)), 1, false},
		"Fehler vor dem Senden":     {folge(an, kernFehler), 2, false},
		"Abbruch vor dem Senden":    {folge(an, kernBricht), 2, false},
		"kaputt vor dem Senden":     {folge(an, `{}`), 2, false},
		"fremdes Gerät beim Senden": {folge(an, strings.Replace(an, "aaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbb", 1)), 2, false},
	} {
		t.Run(name, func(t *testing.T) {
			b, k := schalterBed(t, tc.config, nil)
			elMit(b, elGeaendert())
			l5PythonScript(t, b, elSkript)
			r := b.execute()
			if r.End != "error" {
				t.Fatal(r)
			}
			elZustellen(t, b, r)
			fragen, berichte := k.stand()
			if fragen != tc.fragen || len(berichte) != 1 || len(b.st.Journal().Results) != 0 {
				t.Fatal(fragen, berichte, b.st.Journal().Results)
			}
			if got := strings.Contains(berichte[0], elErwartet); got != tc.mit || (!tc.mit && strings.Contains(berichte[0], "oberflaeche")) {
				t.Fatal(berichte[0])
			}
			if b.engine.aufbau.roh != nil {
				t.Fatal("Aufbau nach der Zustellung im Speicher")
			}
		})
	}
}

// Ohne Fehlgriff, offline und im Testauftrag geht keine Frage an den Kern.
func TestSchalterKeineFrageOhneAnlass(t *testing.T) {
	for name, tc := range map[string]struct {
		treffer, offline, test bool
	}{"Treffer": {treffer: true}, "offline": {offline: true}, "Testauftrag": {test: true}} {
		t.Run(name, func(t *testing.T) {
			b := elBed(t, elTabelle, tc.test)
			b.engine.AufbauErlaubt = func(context.Context, string) (bool, error) {
				t.Error("gefragt")
				return true, nil
			}
			b.result.RanOffline = tc.offline
			skript, ende := elSkript, "error"
			elMit(b, elGeaendert())
			if tc.treffer {
				elMit(b, elLesung(elKnopf("Buchen", "110", 2001)))
				skript, ende = "import jnpt\njnpt.element('buchen', 4711)\n", "ok"
			}
			l5PythonScript(t, b, skript)
			if r := b.execute(); r.End != ende {
				t.Fatal(r)
			}
		})
	}
}

// Ist der Kern bei Frage und Bericht nicht erreichbar, bleiben Ergebnis und Aufbau für den nächsten Versuch; der fragt
// wieder frisch.
func TestSchalterNetzfehlerBehaeltDenAufbau(t *testing.T) {
	an := mitListe(`["demo"]`)
	for name, tc := range map[string]struct {
		dann string
		mit  bool
	}{"weiter an": {an, true}, "inzwischen aus": {configJSON(""), false}} {
		t.Run(name, func(t *testing.T) {
			b, k := schalterBed(t, folge(an, kernBricht, tc.dann), func(n int) int { return []int{0, 204}[n] })
			elMit(b, elGeaendert())
			l5PythonScript(t, b, elSkript)
			elZustellen(t, b, b.execute())
			if len(b.st.Journal().Results) != 1 {
				t.Fatal("Ergebnis verloren")
			}
			b.engine.deliverOne(context.Background())
			fragen, berichte := k.stand()
			if fragen != 3 || len(berichte) != 2 || strings.Contains(berichte[0], "oberflaeche") ||
				strings.Contains(berichte[1], elErwartet) != tc.mit || len(b.st.Journal().Results) != 0 {
				t.Fatal(fragen, berichte)
			}
		})
	}
}

// Antwortet der Kern auf die Frage nicht, hält das weder den Lauf noch das Ergebnis lange auf.
func TestSchalterHaengenderKern(t *testing.T) {
	for name, tc := range map[string]struct {
		config func(int) string
		fragen int
	}{"beim Fehlgriff": {folge(kernHaengt), 1}, "vor dem Senden": {folge(mitListe(`["demo"]`), kernHaengt), 2}} {
		t.Run(name, func(t *testing.T) {
			b, k := schalterBed(t, tc.config, nil)
			elMit(b, elGeaendert())
			l5PythonScript(t, b, elSkript)
			start := time.Now()
			r := b.execute()
			if err := b.engine.report(r); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second) // wie die Zustellschleife
			defer cancel()
			b.engine.deliverOne(ctx)
			fragen, berichte := k.stand()
			if r.End != "error" || fragen != tc.fragen || len(berichte) != 1 || strings.Contains(berichte[0], "oberflaeche") || time.Since(start) > 8*time.Second {
				t.Fatal(r, fragen, berichte, time.Since(start))
			}
		})
	}
}

// Meldet der Kern auf die Frage den Widerruf, endet der Lauf sofort, der Zustand ist geräumt und nichts bleibt liegen.
func TestSchalterWiderrufBeimFehlgriff(t *testing.T) {
	b, _ := schalterBed(t, folge(kernWiderrufen), nil)
	b.engine.API.onRevoke = b.engine.Revoke
	elMit(b, elGeaendert())
	l5PythonScript(t, b, elSkript+"import time\ntime.sleep(30)\n")
	fertig := make(chan Result, 1)
	go func() { fertig <- b.execute() }()
	select {
	case <-fertig:
	case <-time.After(15 * time.Second):
		t.Fatal("der Widerruf hängt")
	}
	b.engine.mu.Lock()
	defer b.engine.mu.Unlock()
	if b.engine.aufbau.roh != nil {
		t.Fatal("Aufbau nach Widerruf im Speicher")
	}
	var c Credential
	if err := b.st.Load("credential", &c); !errors.Is(err, ErrRevoked) {
		t.Fatal("Zustand nicht geräumt", err)
	}
}
