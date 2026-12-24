package manifest

import (
	"errors"
	"strings"
	"testing"

	"github.com/januaport/januaport-plugins/script-runner/internal/contract"
)

// JanuaPort/januaport#2165: Das Eingabeschema eines Server-Skripts muss sich als
// JSON ausgeben lassen. Ganze Zahlen als Schlüssel bleiben erlaubt, anders als
// beim Desktop-Manifest (stringKeys).
func TestSchemaMussSichAlsJSONAusgebenLassen(t *testing.T) {
	const tief = "{type: object, properties: {a: {anyOf: [{b: {c: %}}]}}}"
	type fall struct {
		name, schema string
		ok           bool
	}
	cases := []fall{
		{"gueltig", "{type: object, properties: {a: {type: string, enum: [x, 1, true, null, 1.5]}}}", true},
		{"zahl_schluessel", "{type: object, properties: {1: {type: string}}}", true},
		{"zahl_schluessel_tief", strings.Replace(tief, "%", "{1: x}", 1), true},
	}
	for name, wert := range map[string]string{
		"nan": ".nan", "inf": ".inf", "bool_schluessel": "{true: x}", "null_schluessel": "{null: x}",
	} {
		cases = append(cases,
			fall{name, "{type: object, default: " + wert + "}", false},
			fall{name + "_tief", strings.Replace(tief, "%", wert, 1), false})
	}
	// Die Werkzeugliste legt das Schema noch in eigene Ebenen: Was allein gerade
	// noch ausgegeben wird, muss es auch darin.
	const ebenen = 9996
	cases = append(cases, fall{"zu_tief_verschachtelt",
		"{type: object, default: " + strings.Repeat("[", ebenen) + strings.Repeat("]", ebenen) + "}", false})

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			src := repl("input_schema:\n  type: object\n  properties:\n    limit: {type: integer}\n",
				"input_schema: "+c.schema+"\n")(valid)
			_, err := Parse([]byte(src), "invoice_check")
			if c.ok {
				if err != nil {
					t.Fatalf("gültig erwartet: %v", err)
				}
				return
			}
			var inv *Invalid
			if !errors.As(err, &inv) || inv.Reason != contract.ReasonManifestInvalid {
				t.Fatalf("manifest_invalid erwartet, err = %v", err)
			}
		})
	}
}
