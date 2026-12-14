package manifest

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
)

// Die Docker-Sonden lassen sich hier nicht ausführen; wenigstens ihre
// Manifeste müssen der Läufer-Prüfung genügen, und jede Sonde steht in
// probe_test.go in der Pin-Liste, sonst warten die Sonden vergeblich auf
// ein Werkzeug.
func TestProbeScriptManifestsParseAndAreListed(t *testing.T) {
	dirs, err := filepath.Glob("../../probe/scripts/*/jnpt-script.yaml")
	if err != nil || len(dirs) == 0 {
		t.Fatalf("keine Sonden-Manifeste: %v", err)
	}
	src, err := os.ReadFile("../../probe/probe_test.go")
	if err != nil {
		t.Fatal(err)
	}
	var listed []string
	for _, block := range regexp.MustCompile(`(?s)var (?:pinNames|invalidPinNames) = \[\]string\{(.*?)\}`).FindAllSubmatch(src, -1) {
		for _, n := range regexp.MustCompile(`"([a-z0-9_]+)"`).FindAllSubmatch(block[1], -1) {
			listed = append(listed, string(n[1]))
		}
	}
	for _, f := range dirs {
		name := filepath.Base(filepath.Dir(f))
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Parse(data, name); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if !slices.Contains(listed, name) {
			t.Errorf("%s steht nicht in pinNames/invalidPinNames", name)
		}
	}
}
