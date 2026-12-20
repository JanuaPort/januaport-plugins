package client

import (
	"bytes"
	"encoding/json"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
)

// vars liefert den formatierten Text der Variablendeklarationen einer Datei.
func vars(t *testing.T, path string) map[string]string {
	t.Helper()
	set := token.NewFileSet()
	f, err := parser.ParseFile(set, path, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, d := range f.Decls {
		gen, ok := d.(*ast.GenDecl)
		if !ok || gen.Tok != token.VAR {
			continue
		}
		for _, spec := range gen.Specs {
			vs := spec.(*ast.ValueSpec)
			var b bytes.Buffer
			format.Node(&b, set, vs)
			out[vs.Names[0].Name] = b.String()
		}
	}
	return out
}

// Wächter für die markierte Kopie aus script-runner/internal/apphost/package.go:
// Markup-, Geheimnis- und MIME-Regeln bleiben wortgleich; die CSP der apphost
// (HTTP-Header) wird nicht übernommen, der Läufer prüft stattdessen das Meta-Literal.
func TestCopiedApphostFunctions(t *testing.T) {
	const source = "../../../script-runner/internal/apphost/package.go"
	srcFuncs, copyFuncs := functions(t, source), functions(t, "copied_apphost.go")
	if srcFuncs["safeMarkup"] == "" || copyFuncs["safeMarkup"] != srcFuncs["safeMarkup"] {
		t.Fatal("safeMarkup weicht von der Quelle ab")
	}
	// loadPackage ist angepasst (Läufer-Pakete, Fenster-CSP); die Funktionsmenge ist geschlossen.
	if len(copyFuncs) != 4 || copyFuncs["loadAppPackage"] == "" {
		t.Fatal("Funktionsmenge der Kopie geändert", len(copyFuncs))
	}
	srcVars, copyVars := vars(t, source), vars(t, "copied_apphost.go")
	if srcVars["mimeTypes"] == "" || srcVars["mimeTypes"] != copyVars["mimeTypes"] {
		t.Fatal("mimeTypes weicht von der Quelle ab")
	}
	const rules = "../../../script-runner/internal/apphost/secretrules.go"
	srcRules := functions(t, rules)
	for _, name := range []string{"scanSecret", "hasDigitOrUpper"} {
		if srcRules[name] == "" || srcRules[name] != copyFuncs[name] {
			t.Fatalf("%s weicht von der Quelle ab", name)
		}
	}
	head, err := os.ReadFile("copied_apphost.go")
	if err != nil || !strings.HasPrefix(string(head), "// Kopie aus script-runner/internal/apphost/package.go") {
		t.Fatal("Kopfzeile der Kopie fehlt")
	}
	// Auch Wortgrenze, Regeltyp und Reihenfolge der Muster müssen gleich bleiben.
	raw, err := os.ReadFile(rules)
	if err != nil {
		t.Fatal(err)
	}
	_, tail, start := strings.Cut(string(raw), "const lead =")
	block, _, end := strings.Cut(tail, "func secretRuleNames")
	if !start || !end || !strings.Contains(string(head), "const lead ="+block) {
		t.Fatal("Geheimnisregeln weichen von der Quelle ab")
	}
	// Die apphost-CSP darf nie in den Läufer wandern.
	if strings.Contains(string(head), "frame-ancestors") || strings.Contains(string(head), "form-action 'self'") {
		t.Fatal("apphost-CSP in der Kopie")
	}
}

func TestAppPaketGeheimnisregeln(t *testing.T) {
	raw, err := os.ReadFile("../../../script-runner/contract/golden/app_geheimnisregeln.json")
	if err != nil {
		t.Fatal(err)
	}
	var golden struct {
		Vektoren []struct {
			Fall  string
			Teile []string `json:"eingabe_teile"`
			Regel string
		}
	}
	if err := json.Unmarshal(raw, &golden); err != nil || len(golden.Vektoren) == 0 {
		t.Fatal("Geheimnisvektoren fehlen", err)
	}
	for _, v := range golden.Vektoren {
		t.Run(v.Fall, func(t *testing.T) {
			content := strings.Join(v.Teile, "")
			if rule, found := scanSecret([]byte(content)); rule != v.Regel || found != (v.Regel != "") {
				t.Fatalf("Regel %q, erwartet %q", rule, v.Regel)
			}
			app, pkg := buildApp(t, with1(goodApp(), "probe.txt", content), "")
			_, err := loadAppPackage(pkg, app)
			if v.Regel == "" && err != nil || v.Regel != "" && (err == nil || err.Error() != "probe.txt: secret") {
				t.Fatalf("Paketprüfung für Regel %q: %v", v.Regel, err)
			}
		})
	}
}
