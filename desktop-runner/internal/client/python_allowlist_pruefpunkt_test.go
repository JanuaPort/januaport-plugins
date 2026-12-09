package client

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// Die Python-Allowlist (python-allowlist.json) hat kein Verfallsdatum: 3.12.10 ist
// die letzte 3.12 mit Windows-Binärpaket, spätere 3.12.x gibt es nur als Quelle,
// ein Alterstest wäre also sofort und dauerhaft rot (JanuaPort/januaport#1785).
// Statt dessen steht der Prüfpunkt je Läufer-Release in desktop-runner/CLAUDE.md,
// und dieser Test bindet ihn an den Stand der Liste: Wer einen Eintrag ändert,
// muss die Stand-Zeile dort mit ändern und kommt am Prüfpunkt vorbei.
func TestPythonAllowlistPruefpunktDokumentiert(t *testing.T) {
	var a struct {
		Entries []struct {
			Version string `json:"version"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(pythonAllowlist, &a); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile("../../CLAUDE.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(b)
	if !strings.Contains(doc, "Prüfpunkt je Läufer-Release: Python-Allowlist") {
		t.Fatal("CLAUDE.md nennt den Prüfpunkt je Läufer-Release für die Python-Allowlist nicht")
	}
	var versions []string
	for _, e := range a.Entries {
		versions = append(versions, e.Version)
	}
	stand := "Stand der Allowlist: " + strings.Join(versions, ", ")
	if !strings.Contains(doc, stand) {
		t.Fatalf("CLAUDE.md: Zeile %q fehlt oder weicht von python-allowlist.json ab", stand)
	}
}
