package setup

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Die Fachlogik bleibt ohne Windows, ohne Netz und ohne die Pakete des Läufers: Alles kommt über Nähte. Deshalb eine
// Erlaubnisliste statt einer Verbotsliste. Außerdem löscht das Paket Ordnerbäume nur über die Naht Baum.
func TestImportWaechter(t *testing.T) {
	erlaubt := map[string]bool{
		"crypto/sha256": true, "encoding/hex": true, "errors": true, "io": true, "io/fs": true, "os": true,
		"path/filepath": true, "slices": true, "strconv": true, "strings": true, "time": true,
	}
	for _, verboten := range []string{"syscall", "unsafe", "os/exec", "net", "net/http", "golang.org/x/sys/windows",
		"github.com/januaport/januaport-plugins/desktop-runner/internal/platform",
		"github.com/januaport/januaport-plugins/desktop-runner/internal/client"} {
		if erlaubt[verboten] {
			t.Error("Erlaubnisliste enthält", verboten)
		}
	}
	dateien, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	geprueft := 0
	for _, datei := range dateien {
		if strings.HasSuffix(datei, "_test.go") {
			continue
		}
		geprueft++
		src, err := os.ReadFile(datei)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(src), "//go:build") || strings.HasSuffix(datei, "_windows.go") {
			t.Error("plattformabhängiger Code", datei)
		}
		if strings.Contains(string(src), "RemoveAll") {
			t.Error("Ordnerbäume nur über die Naht Baum", datei)
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), datei, src, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range parsed.Imports {
			pfad, _ := strconv.Unquote(imp.Path.Value)
			if !erlaubt[pfad] {
				t.Errorf("%s importiert %q", datei, pfad)
			}
		}
	}
	if geprueft < 4 {
		t.Fatal("zu wenige Quelldateien geprüft", geprueft)
	}
}
