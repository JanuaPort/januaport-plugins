package openairesponses

import (
	"encoding/json"
	"regexp"
	"sort"
)

// Schlüssellisten der Positivliste (SEC S1/S2); validateItem und diagnose lesen dieselben Listen.
var (
	messageKeys            = []string{"type", "id", "role", "status", "content", "phase"}
	outputTextKeys         = []string{"type", "text", "annotations", "logprobs"}
	functionCallKeys       = []string{"type", "id", "call_id", "name", "arguments", "status", "caller"}
	functionCallOutputKeys = []string{"type", "call_id", "output"}
	reasoningKeys          = []string{"type", "id", "status", "encrypted_content", "summary", "content"}
)

var itemKeys = map[string][]string{
	"message":              messageKeys,
	"function_call":        functionCallKeys,
	"function_call_output": functionCallOutputKeys,
	"reasoning":            reasoningKeys,
}

// ItemError ist ErrItem mit Diagnose für die Container-Zeile (Befund #1846 c-7727677262): der
// Item-Typ und der erste unbekannte Schlüsselname, nie ein Wert. Beide Namen sind auf
// safeName beschränkt, sonst "?"; ein Anbieter kann über einen Schlüssel keinen Text einschleusen.
type ItemError struct {
	Typ, Schluessel string
}

func (e *ItemError) Error() string { return ErrItem.Error() }
func (e *ItemError) Unwrap() error { return ErrItem }

var safeName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)

func safe(s string) string {
	if safeName.MatchString(s) {
		return s
	}
	return "?"
}

// diagnose wird nur für ein bereits abgewiesenes Item aufgerufen und entscheidet nichts.
// Schluessel ist leer, wenn alle Schlüssel bekannt sind und ein Wert die Prüfung nicht bestand.
func diagnose(raw json.RawMessage) error {
	m, ok := object(raw)
	if !ok {
		return &ItemError{Typ: "?"}
	}
	typ, _ := str(m["type"])
	e := &ItemError{Typ: safe(typ)}
	allowed, known := itemKeys[typ]
	if !known {
		return e
	}
	if k := firstUnknown(m, allowed); k != "" {
		e.Schluessel = safe(k)
		return e
	}
	if typ == "message" {
		parts, _ := list(m["content"])
		for _, p := range parts {
			part, ok := object(p)
			if !ok {
				continue
			}
			if k := firstUnknown(part, outputTextKeys); k != "" && k != "refusal" {
				e.Schluessel = "content." + safe(k)
				return e
			}
		}
	}
	return e
}

func firstUnknown(m map[string]json.RawMessage, allowed []string) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if !only(map[string]json.RawMessage{k: nil}, allowed...) {
			return k
		}
	}
	return ""
}
