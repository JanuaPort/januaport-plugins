package pipe

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// JanuaPort/januaport#1649 A: neue Nachrichten folgelauf{app,pin} und folgelauf_weg{} (Client → Läufer) und das
// optionale Feld folgelauf{app,pin,bis} im Zustand (Läufer → Client). Die bestehenden Goldens bleiben bytegleich
// (TestPipeGolden unverändert); die neuen Fälle haben ein eigenes Golden.

func TestPipeFolgelaufGolden(t *testing.T) {
	b, err := os.ReadFile("testdata/folgelauf.json")
	if err != nil {
		t.Fatal(err)
	}
	var rows []struct {
		Direction string          `json:"direction"`
		Message   json.RawMessage `json:"message"`
	}
	if err = json.Unmarshal(b, &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 6 {
		t.Fatalf("Golden-Nachrichten: %d", len(rows))
	}
	for _, row := range rows {
		decode := DecodeClient
		if row.Direction == "server" {
			decode = DecodeServer
		}
		m, err := decode(row.Message)
		if err != nil {
			t.Fatalf("%s: %v", row.Message, err)
		}
		var w bytes.Buffer
		if err = WriteFrame(&w, m); err != nil {
			t.Fatal(err)
		}
		raw, err := ReadFrame(&w)
		if err != nil {
			t.Fatal(err)
		}
		var want, got any
		json.Unmarshal(row.Message, &want)
		json.Unmarshal(raw, &got)
		a, _ := json.Marshal(want)
		c, _ := json.Marshal(got)
		if !bytes.Equal(a, c) {
			t.Fatalf("Golden: %s != %s", a, c)
		}
	}
}

func TestPipeFolgelaufFelderUndWerte(t *testing.T) {
	m, err := DecodeClient([]byte(`{"type":"folgelauf","app":"kasse","pin":"demo_pin"}`))
	if err != nil || m.Type != "folgelauf" || m.App != "kasse" || m.Pin != "demo_pin" {
		t.Fatal(m, err)
	}
	m, err = DecodeServer([]byte(`{"type":"zustand","zustand":"arbeitet","test":false,"netz":true,"beschaeftigt":false,"setups":[],"folgelauf":{"app":"kasse","pin":"demo_pin","bis":"2026-12-03T10:10:00Z"}}`))
	if err != nil || m.Folgelauf == nil || *m.Folgelauf != (Folge{App: "kasse", Pin: "demo_pin", Bis: "2026-12-03T10:10:00Z"}) {
		t.Fatal(m, err)
	}
	m, err = DecodeServer([]byte(`{"type":"zustand","zustand":"arbeitet","test":false,"netz":true,"beschaeftigt":false,"setups":[]}`))
	if err != nil || m.Folgelauf != nil {
		t.Fatal("Zustand ohne Freigabe trägt eine", m, err)
	}
}

// Ohne Freigabe bleibt der Zustand bytegleich zu früher: kein neuer Schlüssel im Draht.
func TestPipeZustandOhneFolgelaufBleibtBytegleich(t *testing.T) {
	var w bytes.Buffer
	if err := WriteFrame(&w, Message{Type: "zustand", Zustand: "arbeitet", Netz: true}); err != nil {
		t.Fatal(err)
	}
	raw, _ := ReadFrame(&w)
	const want = `{"beschaeftigt":false,"netz":true,"setups":[],"test":false,"type":"zustand","zustand":"arbeitet"}`
	if string(raw) != want {
		t.Fatalf("%s", raw)
	}
	w.Reset()
	if err := WriteFrame(&w, Message{Type: "zustand", Zustand: "arbeitet", Netz: true, Folgelauf: &Folge{App: "kasse", Pin: "p", Bis: "2026-12-03T10:10:00Z"}}); err != nil {
		t.Fatal(err)
	}
	raw, _ = ReadFrame(&w)
	if !strings.Contains(string(raw), `"folgelauf":{"app":"kasse","pin":"p","bis":"2026-12-03T10:10:00Z"}`) {
		t.Fatalf("%s", raw)
	}
}

func TestPipeFolgelaufClientStreng(t *testing.T) {
	for name, s := range map[string]string{
		"pinFehlt":          `{"type":"folgelauf","app":"kasse"}`,
		"appFehlt":          `{"type":"folgelauf","pin":"demo"}`,
		"nurTyp":            `{"type":"folgelauf"}`,
		"fremdesFeld":       `{"type":"folgelauf","app":"kasse","pin":"demo","bis":"2026-12-03T10:10:00Z"}`,
		"setupFeld":         `{"type":"folgelauf","app":"kasse","pin":"demo","setup":"raum"}`,
		"tokenFeld":         `{"type":"folgelauf","app":"kasse","pin":"demo","token":"x"}`,
		"pinLeer":           `{"type":"folgelauf","app":"kasse","pin":""}`,
		"appLeer":           `{"type":"folgelauf","app":"","pin":"demo"}`,
		"pinPunktPunkt":     `{"type":"folgelauf","app":"kasse","pin":"../demo"}`,
		"pinMitSlash":       `{"type":"folgelauf","app":"kasse","pin":"a/b"}`,
		"pinMitLeerzeichen": `{"type":"folgelauf","app":"kasse","pin":"a b"}`,
		"pinZuLang":         `{"type":"folgelauf","app":"kasse","pin":"` + strings.Repeat("a", 129) + `"}`,
		"appZuLang":         `{"type":"folgelauf","app":"` + strings.Repeat("a", 129) + `","pin":"demo"}`,
		"appMitSlash":       `{"type":"folgelauf","app":"a/b","pin":"demo"}`,
		"pinNull":           `{"type":"folgelauf","app":"kasse","pin":null}`,
		"pinZahl":           `{"type":"folgelauf","app":"kasse","pin":7}`,
		"doppelterPin":      `{"type":"folgelauf","app":"kasse","pin":"a","pin":"b"}`,
		"grossgeschrieben":  `{"type":"folgelauf","App":"kasse","pin":"demo"}`,
		"folgedokument":     `{"type":"folgelauf","app":"kasse","pin":"demo"} {}`,
		"wegMitFeld":        `{"type":"folgelauf_weg","pin":"demo"}`,
		"wegMitApp":         `{"type":"folgelauf_weg","app":"kasse"}`,
		"wegGross":          `{"type":"Folgelauf_weg"}`,
		"wegDoppelterTyp":   `{"type":"folgelauf_weg","type":"status"}`,
		"zustandVomClient":  `{"type":"zustand","zustand":"arbeitet","test":false,"netz":true,"beschaeftigt":false,"setups":[],"folgelauf":{"app":"kasse","pin":"demo","bis":"2026-12-03T10:10:00Z"}}`,
	} {
		if _, err := DecodeClient([]byte(s)); err == nil {
			t.Errorf("%s: angenommen: %s", name, s)
		}
	}
	for _, s := range []string{`{"type":"folgelauf","app":"kasse","pin":"demo"}`, `{"type":"folgelauf_weg"}`} {
		if _, err := DecodeServer([]byte(s)); err == nil {
			t.Errorf("Client-Nachricht in Serverrichtung angenommen: %s", s)
		}
	}
}

func TestPipeFolgelaufImZustandStreng(t *testing.T) {
	const head = `{"type":"zustand","zustand":"arbeitet","test":false,"netz":true,"beschaeftigt":false,"setups":[],"folgelauf":`
	for name, v := range map[string]string{
		"null":          `null`,
		"zeichenkette":  `"kasse"`,
		"liste":         `[]`,
		"leer":          `{}`,
		"bisFehlt":      `{"app":"kasse","pin":"demo"}`,
		"pinFehlt":      `{"app":"kasse","bis":"2026-12-03T10:10:00Z"}`,
		"appFehlt":      `{"pin":"demo","bis":"2026-12-03T10:10:00Z"}`,
		"fremdesFeld":   `{"app":"kasse","pin":"demo","bis":"2026-12-03T10:10:00Z","setup":"raum"}`,
		"bisLokal":      `{"app":"kasse","pin":"demo","bis":"2026-12-03T11:10:00+01:00"}`,
		"bisOhneZone":   `{"app":"kasse","pin":"demo","bis":"2026-12-03T10:10:00"}`,
		"bisKaputt":     `{"app":"kasse","pin":"demo","bis":"morgen"}`,
		"bisLeer":       `{"app":"kasse","pin":"demo","bis":""}`,
		"pinUngueltig":  `{"app":"kasse","pin":"../x","bis":"2026-12-03T10:10:00Z"}`,
		"appUngueltig":  `{"app":"a b","pin":"demo","bis":"2026-12-03T10:10:00Z"}`,
		"doppelterPin":  `{"app":"kasse","pin":"a","pin":"b","bis":"2026-12-03T10:10:00Z"}`,
		"pinLeer":       `{"app":"kasse","pin":"","bis":"2026-12-03T10:10:00Z"}`,
		"bisKleinesZ":   `{"app":"kasse","pin":"demo","bis":"2026-12-03T10:10:00z"}`,
		"grossgeschrFN": `{"App":"kasse","pin":"demo","bis":"2026-12-03T10:10:00Z"}`,
	} {
		if _, err := DecodeServer([]byte(head + v + `}`)); err == nil {
			t.Errorf("%s: angenommen: %s", name, v)
		}
	}
	// Das Feld gehört nur zum Zustand, an keiner anderen Server-Nachricht.
	for _, s := range []string{
		`{"type":"fehler","code":"abgewiesen","folgelauf":{"app":"kasse","pin":"demo","bis":"2026-12-03T10:10:00Z"}}`,
		`{"type":"frage_weg","id":"x","folgelauf":{"app":"kasse","pin":"demo","bis":"2026-12-03T10:10:00Z"}}`,
	} {
		if _, err := DecodeServer([]byte(s)); err == nil {
			t.Errorf("Folgelauf an fremder Nachricht: %s", s)
		}
	}
}

func TestPipeFolgelaufSchreibenPrueftDasSchema(t *testing.T) {
	for name, m := range map[string]Message{
		"clientOhnePin":      {Type: "folgelauf", App: "kasse"},
		"clientOhneApp":      {Type: "folgelauf", Pin: "demo"},
		"clientPinUngueltig": {Type: "folgelauf", App: "kasse", Pin: "../x"},
		"zustandBisLokal":    {Type: "zustand", Zustand: "arbeitet", Folgelauf: &Folge{App: "kasse", Pin: "demo", Bis: "2026-12-03T11:10:00+01:00"}},
		"zustandOhneBis":     {Type: "zustand", Zustand: "arbeitet", Folgelauf: &Folge{App: "kasse", Pin: "demo"}},
	} {
		var w bytes.Buffer
		if err := WriteFrame(&w, m); err == nil {
			t.Errorf("%s: geschrieben: %s", name, w.String())
		}
	}
	var w bytes.Buffer
	if err := WriteFrame(&w, Message{Type: "folgelauf_weg"}); err != nil {
		t.Fatal(err)
	}
	raw, _ := ReadFrame(&w)
	if string(raw) != `{"type":"folgelauf_weg"}` {
		t.Fatalf("%s", raw)
	}
}
