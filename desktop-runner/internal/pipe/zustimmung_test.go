package pipe

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// „Automatisch ausführen“ (#2136 A2) liegt beim Läufer; das Fenster liest und setzt es über zwei geschlossene
// Nachrichten, der Läufer antwortet mit einer dritten. Dazu meldet der Zustand, ob der Rechner gerade frei ist.

const (
	testPerson    = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	testPruefwert = "4444444444444444444444444444444444444444444444444444444444444444"
)

func voll() *Zustimmung {
	return &Zustimmung{Skript: "kontoauszuege", Zeitplan: "morgens", Pruefwert: testPruefwert,
		Cron: "0 10 * * 1-5", Zeitzone: "Europe/Berlin", Eingabe: "Konto: Geschäftskonto", Quelle: "speicher", Werkzeuge: "a, b"}
}

func TestZustimmungNachrichtenGeschlossen(t *testing.T) {
	schluessel := &Zustimmung{Skript: "kontoauszuege", Zeitplan: "morgens"}
	client := []Message{
		{Type: "zustimmung_lesen", Person: testPerson},
		{Type: "zustimmung_lesen", Person: testPerson, Zustimmung: schluessel},
		{Type: "zustimmung_setzen", Person: testPerson, Zustimmung: voll()},
		{Type: "zustimmung_setzen", Person: testPerson, Zustimmung: schluessel}, // diese eine löschen
		{Type: "zustimmung_setzen"},                                             // alle löschen („Person wechseln“)
	}
	for _, m := range client {
		raw, err := json.Marshal(m)
		if err != nil {
			t.Fatal(m.Type, err)
		}
		back, err := DecodeClient(raw)
		if err != nil || back.Type != m.Type || back.Person != m.Person || !reflect.DeepEqual(back.Zustimmung, m.Zustimmung) {
			t.Fatal(string(raw), err)
		}
		if _, err = DecodeServer(raw); err == nil {
			t.Fatal("Client-Nachricht als Server-Antwort", string(raw))
		}
		extra := strings.Replace(string(raw), "{", `{"geheimnis":"x",`, 1)
		if _, err = DecodeClient([]byte(extra)); err == nil {
			t.Fatal("unbekanntes Feld angenommen", m.Type)
		}
	}
	server := []Message{
		{Type: "zustimmung"},
		{Type: "zustimmung", Gespeichert: true},
		{Type: "zustimmung", Gespeichert: true, Zustimmung: voll()},
		{Type: "zustimmung", Zustimmung: schluessel},
	}
	for _, m := range server {
		raw, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		back, err := DecodeServer(raw)
		if err != nil || back.Gespeichert != m.Gespeichert || !reflect.DeepEqual(back.Zustimmung, m.Zustimmung) {
			t.Fatal(string(raw), err)
		}
		if _, err = DecodeClient(raw); err == nil {
			t.Fatal("Antwort als Befehl angenommen", string(raw))
		}
	}
	lang := strings.Repeat("a", MaxMerkmal+1)
	z := func(feld, wert string) string {
		var m map[string]any
		b, _ := json.Marshal(voll())
		_ = json.Unmarshal(b, &m)
		m[feld] = wert
		b, _ = json.Marshal(m)
		return `{"type":"zustimmung_setzen","person":"` + testPerson + `","zustimmung":` + string(b) + `}`
	}
	for _, raw := range []string{
		`{"type":"zustimmung_lesen"}`,
		`{"type":"zustimmung_lesen","person":"kurz"}`,
		`{"type":"zustimmung_lesen","person":"` + testPerson + `","zustimmung":{"skript":"a"}}`,
		`{"type":"zustimmung_lesen","person":"` + testPerson + `","zustimmung":{"skript":"a","zeitplan":"b","pruefwert":"` + testPruefwert + `"}}`,
		`{"type":"zustimmung_setzen","person":"` + testPerson + `"}`,
		`{"type":"zustimmung_setzen","zustimmung":{"skript":"a","zeitplan":"b"}}`,
		`{"type":"zustimmung_setzen","person":"` + testPerson + `","zustimmung":null}`,
		z("skript", "../x"),
		z("zeitplan", ""),
		z("pruefwert", "XYZ"),
		z("eingabe", lang),
		z("werkzeuge", lang),
		z("cron", lang),
		z("quelle", lang),
		z("name", "Julia Brandt"),
	} {
		if _, err := DecodeClient([]byte(raw)); err == nil {
			t.Fatal("angenommen", raw)
		}
	}
	for _, raw := range []string{`{"type":"zustimmung"}`, `{"type":"zustimmung","gespeichert":true,"person":"` + testPerson + `"}`} {
		if _, err := DecodeServer([]byte(raw)); err == nil {
			t.Fatal("angenommen", raw)
		}
	}
}

// Die größte Zustimmung passt in einen Rahmen, auch wenn JSON jedes Zeichen der Merkmale sechsfach schreibt.
func TestZustimmungPasstInEinenRahmen(t *testing.T) {
	m := voll()
	m.Skript, m.Zeitplan = strings.Repeat("a", 128), strings.Repeat("b", 48)
	for _, f := range []*string{&m.Cron, &m.Zeitzone, &m.Eingabe, &m.Quelle, &m.Werkzeuge} {
		*f = strings.Repeat("<", MaxMerkmal)
	}
	m.Cron, m.Zeitzone, m.Quelle = strings.Repeat("<", 64), strings.Repeat("<", 64), strings.Repeat("<", 16)
	raw, err := json.Marshal(Message{Type: "zustimmung_setzen", Person: testPerson, Zustimmung: m})
	if err != nil || len(raw) > MaxFrame {
		t.Fatal(len(raw), err)
	}
}

// „Frei“ steht nur am persönlichen Rechner und nur als true im Zustand.
func TestZustandFrei(t *testing.T) {
	raw, err := json.Marshal(Message{Type: "zustand", Zustand: "arbeitet", Modus: ModusPersoenlich, Frei: true})
	if err != nil {
		t.Fatal(err)
	}
	m, err := DecodeServer(raw)
	if err != nil || !m.Frei {
		t.Fatal(string(raw), err)
	}
	for _, raw := range []string{
		`{"type":"zustand","zustand":"arbeitet","test":false,"netz":false,"beschaeftigt":false,"setups":[],"modus":"persoenlich","frei":false}`,
		`{"type":"zustand","zustand":"arbeitet","test":false,"netz":false,"beschaeftigt":false,"setups":[],"frei":true}`,
	} {
		if _, err := DecodeServer([]byte(raw)); err == nil {
			t.Fatal("angenommen", raw)
		}
	}
}
