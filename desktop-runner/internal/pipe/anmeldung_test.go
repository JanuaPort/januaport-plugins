package pipe

import (
	"encoding/json"
	"strings"
	"testing"
)

// Die Nachrichten der Anmeldung (#2136) bleiben eine geschlossene Menge: genau die genannten Felder, nichts sonst.
func TestAnmeldungNachrichtenGeschlossen(t *testing.T) {
	client := []Message{
		{Type: "anmeldung_vorbereiten", Adresse: "https://anlage.example"},
		{Type: "anmeldung_fertig", Kennung: "ABCDEFGHIJKLMNOPQRSTUVWXYZ"},
		{Type: "lauf_abholen", Einmalschluessel: "ABCDEFGHIJKLMNOPQRSTUVWXY2"},
		{Type: "neu_laden"},
		{Type: "abmelden"},
	}
	for _, m := range client {
		raw, err := json.Marshal(m)
		if err != nil {
			t.Fatal(m.Type, err)
		}
		back, err := DecodeClient(raw)
		if err != nil || back.Type != m.Type || back.Adresse != m.Adresse || back.Kennung != m.Kennung || back.Einmalschluessel != m.Einmalschluessel {
			t.Fatal(m.Type, string(raw), err)
		}
		if _, err = DecodeServer(raw); err == nil {
			t.Fatal("Client-Nachricht als Server-Antwort", m.Type)
		}
		extra := strings.Replace(string(raw), "{", `{"geheimnis":"x",`, 1)
		if _, err = DecodeClient([]byte(extra)); err == nil {
			t.Fatal("unbekanntes Feld angenommen", m.Type)
		}
	}
	server := []Message{
		{Type: "anmeldung_bereit", Pruefwert: strings.Repeat("A", 43), Adresse: "https://anlage.example"},
		{Type: "zustand", Zustand: "arbeitet", Modus: ModusWartet},
		{Type: "zustand", Zustand: "arbeitet", Modus: ModusWartet, Adresse: "https://anlage.example", Frueher: true},
		{Type: "zustand", Zustand: "arbeitet", Modus: ModusPersoenlich, Adresse: "https://anlage.example", AdresseFest: true},
		{Type: "fehler", Code: "gekoppelt"},
		{Type: "fehler", Code: "adresse"},
	}
	for _, m := range server {
		raw, err := json.Marshal(m)
		if err != nil {
			t.Fatal(m.Type, m.Code, err)
		}
		back, err := DecodeServer(raw)
		if err != nil || back.Modus != m.Modus || back.Adresse != m.Adresse || back.AdresseFest != m.AdresseFest || back.Frueher != m.Frueher || back.Pruefwert != m.Pruefwert || back.Code != m.Code {
			t.Fatal(string(raw), err)
		}
	}
	for _, raw := range []string{
		`{"type":"anmeldung_vorbereiten"}`,
		`{"type":"anmeldung_vorbereiten","adresse":""}`,
		`{"type":"anmeldung_vorbereiten","adresse":"` + strings.Repeat("a", 300) + `"}`,
		`{"type":"anmeldung_fertig","kennung":"../x"}`,
		`{"type":"lauf_abholen","einmalschluessel":""}`,
		`{"type":"lauf_abholen","einmalschluessel":"a b"}`,
		`{"type":"neu_laden","adresse":"https://x.example"}`,
		`{"type":"abmelden","kennung":"x"}`,
	} {
		if _, err := DecodeClient([]byte(raw)); err == nil {
			t.Fatal("angenommen", raw)
		}
	}
	for _, raw := range []string{
		`{"type":"anmeldung_bereit","pruefwert":"kurz","adresse":"https://a.example"}`,
		`{"type":"zustand","zustand":"arbeitet","test":false,"netz":false,"beschaeftigt":false,"setups":[],"modus":"anders"}`,
		`{"type":"zustand","zustand":"arbeitet","test":false,"netz":false,"beschaeftigt":false,"setups":[],"modus":""}`,
		`{"type":"zustand","zustand":"arbeitet","test":false,"netz":false,"beschaeftigt":false,"setups":[],"adresse_fest":false}`,
		`{"type":"zustand","zustand":"arbeitet","test":false,"netz":false,"beschaeftigt":false,"setups":[],"modus":"wartet","frueher":false}`,
		`{"type":"zustand","zustand":"arbeitet","test":false,"netz":false,"beschaeftigt":false,"setups":[],"modus":"persoenlich","frueher":true}`,
		`{"type":"zustand","zustand":"arbeitet","test":false,"netz":false,"beschaeftigt":false,"setups":[],"frueher":true}`,
	} {
		if _, err := DecodeServer([]byte(raw)); err == nil {
			t.Fatal("angenommen", raw)
		}
	}
}

// Gekoppelte Geräte bekommen den Zustand byte-gleich wie bisher: Die neuen Felder fehlen dort ganz.
func TestZustandOhneModusByteGleich(t *testing.T) {
	raw, err := json.Marshal(Message{Type: "zustand", Zustand: "arbeitet", Netz: true})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"beschaeftigt":false,"netz":true,"setups":[],"test":false,"type":"zustand","zustand":"arbeitet"}`; string(raw) != want {
		t.Fatal(string(raw))
	}
}
