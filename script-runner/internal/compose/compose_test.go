package compose

import (
	"os"
	"strings"
	"testing"
)

func vorlage(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("../../docker-compose.yml")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// SEC N6.2 (JanuaPort/januaport#2346): Der Generator prüft seine eigene Ausgabe
// mit internal/hygiene; bei einem Verstoß gibt er nichts aus.
func TestErzeugePrueftSichSelbst(t *testing.T) {
	kaputt := strings.Replace(vorlage(t), "    ipc: none\n", "", 1)
	out, err := Erzeuge([]byte(kaputt), Wahl{Plaetze: 3})
	if err == nil || out != nil || !strings.Contains(err.Error(), "ipc") {
		t.Fatalf("Ausgabe %d Byte, Fehler %v", len(out), err)
	}
}

// Fehlt der Vorlage eine Stelle, die der Generator ersetzt, gibt er nichts aus.
func TestErzeugeVerlangtJedeStelle(t *testing.T) {
	for _, stelle := range []string{
		"# Plätze in dieser Datei: 8\n", "    mem_limit: 1536m\n", "      GOMEMLIMIT: 600MiB\n",
		"      JNPT_SCRIPT_RUNNER_PLAETZE: \"8\"\n", "    cpu_shares: 512\n",
		"      - script-runner-sandbox-8\n      - script-runner-fetcher\n", "  script-runner-sandbox-2:\n",
	} {
		t.Run(stelle, func(t *testing.T) {
			if !strings.Contains(vorlage(t), stelle) {
				t.Fatalf("Vorlage ohne %q", stelle)
			}
			out, err := Erzeuge([]byte(strings.Replace(vorlage(t), stelle, "\n", 1)), Wahl{Plaetze: 3})
			if err == nil || out != nil {
				t.Fatalf("Ausgabe %d Byte, Fehler %v", len(out), err)
			}
		})
	}
}
