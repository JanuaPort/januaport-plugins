package contract

import (
	"encoding/json"
	"strings"
	"testing"
)

// kodiert ist die Größe, die der Läufer je Pin für Beschreibung und Schema rechnet: beide so, wie sie auf dem Draht stehen.
func kodiert(t *testing.T, description string, schema map[string]any) int {
	t.Helper()
	a, err := json.Marshal(description)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(schema)
	if err != nil {
		t.Fatal(err)
	}
	return len(a) + len(b)
}

func schemaMitTitel(n int) map[string]any {
	return map[string]any{"type": "object", "title": strings.Repeat("a", n)}
}

// JanuaPort/januaport#2202: Höchstens 16 KiB Beschreibung und Schema je Desktop-Pin, darüber fehlen beide.
func TestDesktopEingabeGrenze(t *testing.T) {
	if MaxDesktopEingabeBytes != 16<<10 {
		t.Fatalf("Grenze = %d, will 16 KiB", MaxDesktopEingabeBytes)
	}
	leer := kodiert(t, "d", schemaMitTitel(0))
	for name, c := range map[string]struct {
		n     int
		bleib bool
	}{
		"klein":         {10, true},
		"genau_grenze":  {MaxDesktopEingabeBytes - leer, true},
		"ein_byte_mehr": {MaxDesktopEingabeBytes - leer + 1, false},
		"weit_darueber": {MaxDesktopEingabeBytes * 4, false},
	} {
		t.Run(name, func(t *testing.T) {
			schema := schemaMitTitel(c.n)
			description, out := DesktopEingabe("d", schema)
			if c.bleib {
				if description != "d" || out == nil || kodiert(t, description, out) > MaxDesktopEingabeBytes {
					t.Fatalf("fiel weg: %q %v", description, out != nil)
				}
				return
			}
			if description != "" || out != nil {
				t.Fatalf("blieb: %q %v", description, out != nil)
			}
		})
	}
}

// Die Zeichen <, > und & schreibt der JSON-Schreiber länger; die Grenze zählt, was auf dem Draht steht.
func TestDesktopEingabeZaehltDenDraht(t *testing.T) {
	schema := map[string]any{"type": "object", "title": strings.Repeat("<", MaxDesktopEingabeBytes/3)}
	if description, out := DesktopEingabe("d", schema); description != "" || out != nil {
		t.Fatalf("Ausweitung nicht gezählt: %d", kodiert(t, "d", schema))
	}
}

// Ohne Schema (nicht bereiter Pin) bleibt alles leer; die Form auf dem Draht ändert sich nicht.
func TestDesktopEingabeOhneSchema(t *testing.T) {
	if description, out := DesktopEingabe("", nil); description != "" || out != nil {
		t.Fatalf("%q %v", description, out)
	}
}

// Das Golden ist Vertragsgegenstand: Der Kern liest es unverändert aus seiner Testablage
// (cmd/jnpt/testdata/script-runner-contract/desktop_pins_eingabe.json) und leitet daraus die Eingabefelder ab.
func TestDesktopPinsEingabeGolden(t *testing.T) {
	description, schema := DesktopEingabe("Liest die offenen Posten und schreibt eine Übersicht.", map[string]any{
		"$schema": "https://json-schema.org/draft/2020-12/schema", "type": "object", "title": "Offene Posten <prüfen>",
		"additionalProperties": false, "required": []any{"kunde", "monat"},
		"properties": map[string]any{
			"kunde":    map[string]any{"type": "string", "title": "Kundennummer", "description": "Wie in der Rechnung.", "minLength": 1, "maxLength": 20},
			"monat":    map[string]any{"type": "integer", "title": "Monat", "minimum": 1, "maximum": 12, "default": 1},
			"art":      map[string]any{"type": "string", "enum": []any{"alle", "überfällig"}, "default": "alle"},
			"schwelle": map[string]any{"type": "number", "minimum": 0.5},
			"mail":     map[string]any{"type": "boolean", "default": false},
		},
	})
	zuGross, leer := DesktopEingabe("Text", schemaMitTitel(MaxDesktopEingabeBytes))
	golden(t, "desktop_pins_eingabe.json", RunnerMeta{Contract: Version, Isolation: "standard", Pins: []PinStatus{}, DesktopPins: []DesktopPinStatus{
		{Name: "offene_posten", Commit: strings.Repeat("a", 40), Path: "offene_posten", Algo: "sha1", State: StateReady,
			DeclaredTools: []string{}, TimeoutS: 600, InputSchema: schema, Description: description},
		{Name: "zu_gross", Commit: strings.Repeat("b", 40), Path: "zu_gross", Algo: "sha1", State: StateReady,
			DeclaredTools: []string{}, TimeoutS: 600, InputSchema: leer, Description: zuGross},
	}})
}
