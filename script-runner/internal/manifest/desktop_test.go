package manifest

import (
	"strings"
	"testing"
)

const desktopBasis = `name: desk
description: Desktop-Test.
entry: main.py
python: python.zip
input_schema: {type: object}
tools: [kartei_find]
timeout_s: 60
`

// Go 1.27 serialisiert map[any]any, Go 1.26 nicht (#1837). Das Desktop-Manifest
// darf deshalb nicht auf den Fehler von json.Marshal bauen: Ein Schema mit
// Nicht-String-Schlüssel bleibt auf jeder Toolchain ungültig.
func TestDesktopSchemaNurStringSchluessel(t *testing.T) {
	cases := []struct {
		name   string
		schema string
		ok     bool
	}{
		{"flach", "{type: object}", true},
		{"verschachtelt", "{type: object, properties: {a: {type: string}}}", true},
		{"liste", "{type: object, required: [a], properties: {a: {enum: [1, x]}}}", true},
		{"zahl_schluessel", "{type: object, properties: {1: {type: string}}}", false},
		{"bool_schluessel", "{type: object, properties: {true: {type: string}}}", false},
		{"in_liste", "{type: object, anyOf: [{1: x}]}", false},
		// Wie bei Skript-Pins: auch unter den Ebenen der Werkzeugliste ausgebbar.
		{"zu_tief_verschachtelt", "{type: object, x: " + strings.Repeat("[", 9996) + strings.Repeat("]", 9996) + "}", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			man := strings.Replace(desktopBasis, "{type: object}", c.schema, 1)
			_, err := ParseDesktop([]byte(man), "desk")
			if (err == nil) != c.ok {
				t.Fatalf("ok=%v erwartet, Fehler: %v", c.ok, err)
			}
		})
	}
}
