package contract

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// #2321: structuredContent ist die Ausgabe selbst, nicht ein geparstes Abbild.
// Wann es erscheint, bleibt gleich: nur bei einem JSON-Objekt, das der
// Empfänger ganz lesen kann.

// empfangen liest das Ergebnis so, wie es beim Aufrufer ankommt.
func empfangen(t *testing.T, output string) (*mcp.CallToolResult, string) {
	t.Helper()
	wire, err := json.Marshal(Result(Run{End: EndOK}, []byte(output)))
	if err != nil {
		t.Fatalf("Ergebnis nicht kodierbar: %v", err)
	}
	var got mcp.CallToolResult
	if err := json.Unmarshal(wire, &got); err != nil {
		t.Fatalf("Ergebnis nicht lesbar: %v", err)
	}
	return &got, string(wire)
}

func TestStructuredContentNurBeiLesbaremObjekt(t *testing.T) {
	tiefe := func(n int) string {
		return `{"a":` + strings.Repeat("[", n-1) + strings.Repeat("]", n-1) + `}`
	}
	for _, tc := range []struct {
		name, output string
		// will ist das gelesene Objekt als JSON; leer heißt: kein structuredContent
		will string
	}{
		{"Objekt", `{"a":1,"b":[true,null,"x"]}`, `{"a":1,"b":[true,null,"x"]}`},
		{"leeres Objekt", `{}`, `{}`},
		{"Leerraum außen", " \r\n\t{\"a\":1}\n", `{"a":1}`},
		{"Zahl jenseits von float64 als Text", `{"a":"1e400","1e400":-1.5e3}`, `{"a":"1e400","1e400":-1500}`},
		{"Anführungszeichen im Text", `{"a":"x\"1e400\\","b":2}`, `{"a":"x\"1e400\\","b":2}`},
		{"doppelter Schlüssel: der letzte gilt", `{"a":1,"a":2}`, `{"a":2}`},
		{"ungültiges UTF-8 im Text", "{\"a\":\"\xff\"}", `{"a":"�"}`},
		{"tief verschachtelt", tiefe(9000), tiefe(9000)},

		{"Liste", `[1]`, ""},
		{"Text", `"x"`, ""},
		{"Zahl", `1`, ""},
		{"null", `null`, ""},
		{"kein JSON", `hallo {`, ""},
		{"leer", ``, ""},
		{"Rest dahinter", `{"a":1} x`, ""},
		{"zwei Objekte", `{"a":1}{"b":2}`, ""},
		{"ungültiges UTF-8 außen", "{\"a\":1}\xff", ""},
		{"Zahl zu groß", `{"a":1e400}`, ""},
		{"Zahl zu klein", `{"a":[0,-1e999]}`, ""},
		{"Zahl mit 400 Stellen", `{"a":1` + strings.Repeat("0", 400) + `}`, ""},
		{"zu tief", tiefe(10001), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, _ := empfangen(t, tc.output)
			if tc.will == "" {
				if got.StructuredContent != nil {
					t.Fatalf("structuredContent = %.80v", got.StructuredContent)
				}
				return
			}
			var will any
			if err := json.Unmarshal([]byte(tc.will), &will); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got.StructuredContent, will) {
				t.Fatalf("structuredContent = %.80v, will %.80s", got.StructuredContent, tc.will)
			}
		})
	}
}

// Die Folge des Durchreichens: Schreibweise der Zahlen, Reihenfolge und
// doppelte Schlüssel stehen auf dem Draht wie vom Skript geschrieben.
func TestStructuredContentBehaeltDieSchreibweise(t *testing.T) {
	out := `{"z":12345678901234567890,"a":1.50,"a":1E2}`
	_, wire := empfangen(t, out)
	if !strings.Contains(wire, `"structuredContent":`+out) {
		t.Fatalf("Draht = %s", wire)
	}
}

// Viele kleine Werte kosten als geparstes Abbild ein Vielfaches ihrer Länge.
func TestResultParstDieAusgabeNicht(t *testing.T) {
	out := []byte(`{"x":[` + strings.Repeat("0,", 500_000) + `0]}`)
	if n := testing.AllocsPerRun(1, func() { Result(Run{End: EndOK}, out) }); n > 100 {
		t.Fatalf("%.0f Allokationen für ein Ergebnis", n)
	}
}
