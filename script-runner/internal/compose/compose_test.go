package compose

import (
	"os"
	"strings"
	"testing"

	"github.com/januaport/januaport-plugins/script-runner/internal/hygiene"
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

// Die Auflagen je Platz gelten auch jenseits der acht ausgelieferten Plätze:
// Ein Fehler an einem hohen Platz einer erzeugten Datei wird gemeldet.
func TestHygienePrueftJedenPlatzEinerErzeugtenDatei(t *testing.T) {
	out, err := Erzeuge([]byte(vorlage(t)), Wahl{Plaetze: 100})
	if err != nil {
		t.Fatal(err)
	}
	datei := string(out)
	ersetze := func(alt, neu string) string {
		if !strings.Contains(datei, alt) {
			t.Fatalf("erzeugte Datei ohne %q", alt)
		}
		return strings.Replace(datei, alt, neu, 1)
	}
	for name, fall := range map[string]struct{ datei, meldung string }{
		"Dienst 57 fehlt":     {ersetze(dienst(57), ""), "script-runner-sandbox-57"},
		"Dienst 100 fehlt":    {ersetze(dienst(100), ""), "script-runner-sandbox-100"},
		"Dienst 101 zu viel":  {ersetze(abholer, dienst(101)+abholer), "script-runner-sandbox-101"},
		"UID an Platz 57":     {ersetze(`user: "64057:64057"`, `user: "64056:64056"`), "script-runner-sandbox-57"},
		"tmpfs an Platz 57":   {ersetze("uid=64057,", "uid=64001,"), "script-runner-sandbox-57"},
		"Ordner an Platz 57":  {ersetze("subpath: platz-57,", "subpath: platz-56,"), "script-runner-sandbox-57"},
		"Abhängigkeit zu 100": {ersetze("      - script-runner-sandbox-100\n", ""), "Abhängigkeit"},
	} {
		t.Run(name, func(t *testing.T) {
			v := hygiene.CheckCompose([]byte(fall.datei))
			if !strings.Contains(strings.Join(v, "\n"), fall.meldung) {
				t.Fatalf("nicht gemeldet: %q", v)
			}
		})
	}
}

// JanuaPort/januaport#2378: Die Hygiene prüft die Sandbox exakt gegen die Stufe,
// die der vermittler nennt; ohne Angabe gilt 512.
func TestHygienePruefDieSpeicherstufe(t *testing.T) {
	out, err := Erzeuge([]byte(vorlage(t)), Wahl{Plaetze: 3, Speicher: 1024})
	if err != nil {
		t.Fatal(err)
	}
	datei := string(out)
	const env = "      JNPT_SCRIPT_RUNNER_SPEICHER_JE_PLATZ: \"1024\"\n"
	ersetze := func(alt, neu string) string {
		if !strings.Contains(datei, alt) {
			t.Fatalf("erzeugte Datei ohne %q", alt)
		}
		return strings.Replace(datei, alt, neu, 1)
	}
	for name, fall := range map[string]struct{ datei, meldung string }{
		"Wert außerhalb der Liste": {ersetze(env, strings.Replace(env, "1024", "1536", 1)), "JNPT_SCRIPT_RUNNER_SPEICHER_JE_PLATZ"},
		"Angabe fehlt":             {ersetze(env, ""), "script-runner-sandbox: Grenzen"},
		"andere Stufe":             {ersetze(env, strings.Replace(env, "1024", "2048", 1)), "script-runner-sandbox: Grenzen"},
		"ein Platz klein":          {ersetze("    mem_limit: 1024m\n    memswap_limit: 1024m\n", "    mem_limit: 512m\n    memswap_limit: 512m\n"), "script-runner-sandbox: Grenzen"},
		"eine CPU":                 {ersetze("    cpus: 2\n", "    cpus: 1\n"), "script-runner-sandbox: Grenzen"},
		"Arbeitsplatz":             {ersetze("/work:size=128m,", "/work:size=64m,"), "tmpfs"},
	} {
		t.Run(name, func(t *testing.T) {
			v := hygiene.CheckCompose([]byte(fall.datei))
			if !strings.Contains(strings.Join(v, "\n"), fall.meldung) {
				t.Fatalf("nicht gemeldet: %q", v)
			}
		})
	}
}
