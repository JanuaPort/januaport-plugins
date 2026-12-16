package openairesponses

import (
	"errors"
	"strings"
	"testing"
)

func TestParseResponseNamesRejectedItemAndKeyNeverValue(t *testing.T) {
	const canary = "KANARIE-wert-1846"
	for name, tc := range map[string]struct{ item, typ, key string }{
		"message.phase Wert":   {`{"type":"message","id":"m","role":"assistant","status":"completed","phase":"` + canary + `","content":[{"type":"output_text","text":"x"}]}`, "message", ""},
		"message.mood":         {`{"type":"message","id":"m","role":"assistant","status":"completed","mood":"` + canary + `","content":[{"type":"output_text","text":"x"}]}`, "message", "mood"},
		"Teil mit Zusatz":      {`{"type":"message","role":"assistant","content":[{"type":"output_text","text":"x","extra":"` + canary + `"}]}`, "message", "content.extra"},
		"unbekannter Typ":      {`{"type":"web_search_call","id":"ws_1","status":"completed"}`, "web_search_call", ""},
		"Schlüssel unsicher":   {`{"type":"message","role":"assistant","Böse Zeile ` + canary + `":1,"content":[]}`, "message", "?"},
		"Typ unsicher":         {`{"type":"` + canary + `"}`, "?", ""},
		"Wert falsch":          {`{"type":"function_call","call_id":"","name":"t","arguments":"{}"}`, "function_call", ""},
		"Aufruf mit namespace": {`{"type":"function_call","call_id":"c","name":"t","arguments":"{}","namespace":"n"}`, "function_call", "namespace"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseResponse([]byte(`{"status":"completed","output":[` + tc.item + `]}`))
			var ie *ItemError
			if !errors.Is(err, ErrItem) || !errors.As(err, &ie) {
				t.Fatalf("err = %v", err)
			}
			if ie.Typ != tc.typ || ie.Schluessel != tc.key {
				t.Fatalf("Typ=%q Schluessel=%q, erwartet %q %q", ie.Typ, ie.Schluessel, tc.typ, tc.key)
			}
			if strings.Contains(ie.Typ+ie.Schluessel+err.Error(), "KANARIE") {
				t.Fatal("Wert in der Diagnose")
			}
		})
	}
}
