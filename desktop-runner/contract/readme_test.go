package contract_test

import (
	"os"
	"strings"
	"testing"
)

// JanuaPort/januaport#1777 Punkt 5: Der Kern löscht die Zeile des Kopplungscodes bei
// Erfolg, beim Verbrennen und bei einem Versuch nach Ablauf
// (internal/store/sqlite/desktop.go, AttemptDevicePairCode). Der Vertragstext sagt
// dasselbe und verspricht nicht, dass etwas vermerkt bleibt.
func TestReadmeKopplungscodeWirdGeloescht(t *testing.T) {
	b, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := strings.Join(strings.Fields(string(b)), " ")
	if strings.Contains(doc, "bleiben bis zum ursprünglichen Ablauf vermerkt") {
		t.Fatal("README behauptet, verbrauchte Codes blieben vermerkt; der Kern löscht die Zeile")
	}
	const want = "Erfolg, Verbrennen und ein Versuch nach Ablauf löschen den Code in der Anlage."
	if !strings.Contains(doc, want) {
		t.Fatalf("README: Satz %q fehlt", want)
	}
}
