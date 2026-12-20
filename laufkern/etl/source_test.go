package etl

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

// Die Logprüfung gilt auch für den ausgelagerten Stromkern.
func TestETLSourceNeverLogsErrorsOrTokens(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "etl.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || !map[string]bool{"Debug": true, "Info": true, "Warn": true, "Error": true}[sel.Sel.Name] {
			return true
		}
		for _, a := range call.Args {
			ast.Inspect(a, func(m ast.Node) bool {
				if id, ok := m.(*ast.Ident); ok && (id.Name == "err" || strings.Contains(strings.ToLower(id.Name), "token") || strings.Contains(strings.ToLower(id.Name), "body")) {
					t.Errorf("etl.go: Logeintrag mit %q", id.Name)
				}
				return true
			})
		}
		return true
	})
}
