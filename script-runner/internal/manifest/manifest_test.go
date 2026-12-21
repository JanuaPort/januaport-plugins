package manifest

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/januaport/januaport-plugins/script-runner/internal/contract"
)

const valid = `name: invoice_check
description: Prüft offene Rechnungen gegen die Kartei.
entry: main.py
input_schema:
  type: object
  properties:
    limit: {type: integer}
tools:
  - kartei_find
  - memory_append
timeout_s: 20
`

func TestParseValid(t *testing.T) {
	m, err := Parse([]byte(valid), "invoice_check")
	if err != nil {
		t.Fatal(err)
	}
	if m.Entry != "main.py" || m.TimeoutS != 20 || len(m.Tools) != 2 {
		t.Fatalf("Manifest = %+v", m)
	}
	if m.InputSchema["type"] != "object" {
		t.Fatalf("InputSchema = %v", m.InputSchema)
	}
}

func TestParseRules(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(string) string
		reason string
	}{
		{"Name weicht vom Pin ab", repl("name: invoice_check", "name: other"), contract.ReasonManifestInvalid},
		{"Beschreibung leer", repl("description: Prüft offene Rechnungen gegen die Kartei.", "description: ''"), contract.ReasonManifestInvalid},
		{"Beschreibung zu lang", repl("description: Prüft offene Rechnungen gegen die Kartei.", "description: "+strings.Repeat("x", 1025)), contract.ReasonManifestInvalid},
		{"Einstieg absolut", repl("entry: main.py", "entry: /etc/passwd"), contract.ReasonManifestInvalid},
		{"Einstieg mit ..", repl("entry: main.py", "entry: ../x.py"), contract.ReasonManifestInvalid},
		{"Einstieg kein .py", repl("entry: main.py", "entry: main.sh"), contract.ReasonManifestInvalid},
		{"Schema kein Objekt", repl("  type: object", "  type: array"), contract.ReasonManifestInvalid},
		{"Timeout 0", repl("timeout_s: 20", "timeout_s: 0"), contract.ReasonManifestInvalid},
		{"Timeout negativ", repl("timeout_s: 20", "timeout_s: -1"), contract.ReasonManifestInvalid},
		{"Timeout zu groß", repl("timeout_s: 20", "timeout_s: 86401"), contract.ReasonManifestInvalid},
		{"Timeout null", repl("timeout_s: 20", "timeout_s: null"), contract.ReasonManifestInvalid},
		{"Timeout gebrochen", repl("timeout_s: 20", "timeout_s: 1.5"), contract.ReasonManifestInvalid},
		{"unbekanntes Feld", func(s string) string { return s + "network: true\n" }, contract.ReasonManifestInvalid},
		{"Werkzeug mit Punkt", repl("  - kartei_find", "  - kartei.find"), contract.ReasonToolNotQualified},
		{"Werkzeug groß", repl("  - kartei_find", "  - Kartei_Find"), contract.ReasonToolNotQualified},
		{"Werkzeug script_", repl("  - kartei_find", "  - script_other"), contract.ReasonToolNotQualified},
		{"Werkzeug admin_", repl("  - kartei_find", "  - admin_list_tokens"), contract.ReasonToolNotQualified},
		{"Werkzeug doppelt", repl("  - memory_append", "  - kartei_find"), contract.ReasonManifestInvalid},
		{"kein YAML", func(string) string { return "::: nope" }, contract.ReasonManifestInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse([]byte(tt.mutate(valid)), "invoice_check")
			var inv *Invalid
			if !errors.As(err, &inv) {
				t.Fatalf("err = %v, want *Invalid", err)
			}
			if inv.Reason != tt.reason {
				t.Fatalf("Reason = %q, want %q", inv.Reason, tt.reason)
			}
		})
	}
}

func TestParseAllowsBaseToolsAndEmptyList(t *testing.T) {
	for _, tools := range []string{"tools: []\n", "tools:\n  - catalog\n  - ping\n"} {
		src := strings.Replace(valid, "tools:\n  - kartei_find\n  - memory_append\n", tools, 1)
		if _, err := Parse([]byte(src), "invoice_check"); err != nil {
			t.Errorf("%q: %v", tools, err)
		}
	}
}

func TestValidToolName(t *testing.T) {
	tests := []struct {
		in   string
		want bool
	}{
		{"catalog", true},
		{"kartei_find", true},
		{"github_create-branch", true},
		{"a", true},
		{"", false},
		{"1abc", false},
		{"script_x", false},
		// F4: skript_ ist kein gesperrtes Präfix mehr, nur noch ein gewöhnlicher Name.
		{"skript_x", true},
		{"admin_x", false},
		{"x y", false},
		{strings.Repeat("a", 129), false},
	}
	for _, tt := range tests {
		if got := ValidToolName(tt.in); got != tt.want {
			t.Errorf("ValidToolName(%q) = %v, want %v", tt.in, got, tt.want)
		}
	}
}

func repl(old, new string) func(string) string {
	return func(s string) string {
		if !strings.Contains(s, old) {
			panic("Testfehler: " + old + " fehlt")
		}
		return strings.Replace(s, old, new, 1)
	}
}

// #1041: das Feld `requirements` ist optional. Ohne Feld verhält sich das
// Manifest wie bisher; mit ungültigem Inhalt ist es `manifest_invalid`.
func TestRequirementsFieldOptional(t *testing.T) {
	m, err := Parse([]byte(valid), "invoice_check")
	if err != nil || m.UsesLibs() {
		t.Fatalf("ohne Feld: UsesLibs = %v, err = %v", m.UsesLibs(), err)
	}
	m, err = Parse([]byte(valid+"requirements: requirements.lock\n"), "invoice_check")
	if err != nil || !m.UsesLibs() {
		t.Fatalf("mit Feld: UsesLibs = %v, err = %v", m.UsesLibs(), err)
	}
}

func TestRequirementsFieldInvalidContent(t *testing.T) {
	for name, line := range map[string]string{
		"andere Datei":       "requirements: other.lock",
		"Unterordner":        "requirements: sub/requirements.lock",
		"Elternordner":       "requirements: ../requirements.lock",
		"absolut":            "requirements: /requirements.lock",
		"leere Zeichenkette": "requirements: ''",
		"null":               "requirements:",
		"null explizit":      "requirements: null",
		"Zahl":               "requirements: 123",
		"Wahrheitswert":      "requirements: true",
		"Liste":              "requirements: [requirements.lock]",
		"Objekt":             "requirements: {file: requirements.lock}",
		"requirements.txt":   "requirements: requirements.txt",
		"Großschreibung":     "requirements: Requirements.lock",
		"mit Leerzeichen":    "requirements: 'requirements.lock '",
		"doppelt":            "requirements: requirements.lock\nrequirements: requirements.lock",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Parse([]byte(valid+line+"\n"), "invoice_check")
			var inv *Invalid
			if !errors.As(err, &inv) || inv.Reason != contract.ReasonManifestInvalid {
				t.Fatalf("err = %v, want manifest_invalid", err)
			}
		})
	}
}

// Altbestand: ein Manifest ohne `requirements` wird byte-gleich zu vorher
// gelesen — dieselben Felder, kein neuer Zustand.
func TestManifestWithoutRequirementsUnchanged(t *testing.T) {
	m, err := Parse([]byte(valid), "invoice_check")
	if err != nil {
		t.Fatal(err)
	}
	if m.Name != "invoice_check" || m.Entry != "main.py" || m.TimeoutS != 20 || len(m.Tools) != 2 || m.Requirements.Kind != 0 {
		t.Fatalf("Manifest = %+v", m)
	}
}

func TestOptionalTimeout(t *testing.T) {
	for _, value := range []string{"", "1", "25", "26", "300", "86400"} {
		t.Run(value, func(t *testing.T) {
			line, want := "", 25
			if value != "" {
				line = "timeout_s: " + value + "\n"
				want, _ = strconv.Atoi(value)
			}
			m, err := Parse([]byte(strings.Replace(valid, "timeout_s: 20\n", line, 1)), "invoice_check")
			if err != nil || m.TimeoutS != want {
				t.Fatalf("timeout=%d want=%d err=%v", m.TimeoutS, want, err)
			}
		})
	}
}

// #1826 (Unteraufgabe von JanuaPort/januaport#1661): title und use_case sind
// optionale Beschreibungsfelder des Kerns. Der Läufer nimmt sie an wie der
// Kern (Text) und lässt sie ohne Wirkung; ohne sie bleibt alles wie bisher.
func TestTitleUndUseCaseOptionalOhneWirkung(t *testing.T) {
	ohne, err := Parse([]byte(valid), "invoice_check")
	if err != nil {
		t.Fatal(err)
	}
	for _, zusatz := range []string{
		"title: Rechnungsprüfung\n",
		"use_case: uc-zahlungsabgleich\n",
		"title: Rechnungsprüfung\nuse_case: uc-zahlungsabgleich\n",
		"title: ''\nuse_case: ''\n",
	} {
		m, err := Parse([]byte(valid+zusatz), "invoice_check")
		if err != nil {
			t.Fatalf("%q: %v", zusatz, err)
		}
		if m.Name != ohne.Name || m.Entry != ohne.Entry || m.TimeoutS != ohne.TimeoutS ||
			m.HasTimeout != ohne.HasTimeout || len(m.Tools) != len(ohne.Tools) || m.UsesLibs() != ohne.UsesLibs() {
			t.Fatalf("%q ändert das Manifest: %+v", zusatz, m)
		}
	}
}

func TestTitleUndUseCaseKeinFreibriefFuerAndereFelder(t *testing.T) {
	for _, zusatz := range []string{
		"title: [a, b]\n",
		"use_case: {id: x}\n",
		"title: x\ntitel: y\n",
		"title: x\nnetwork: true\n",
	} {
		_, err := Parse([]byte(valid+zusatz), "invoice_check")
		var inv *Invalid
		if !errors.As(err, &inv) || inv.Reason != contract.ReasonManifestInvalid {
			t.Fatalf("%q: err = %v, erwartet manifest_invalid", zusatz, err)
		}
	}
}

func TestDesktopManifestBleibtStrengOhneTitle(t *testing.T) {
	for _, feld := range []string{"title: x\n", "use_case: x\n"} {
		_, err := ParseDesktop([]byte(validDesktopForTitle+feld), "desk_tool")
		var inv *Invalid
		if !errors.As(err, &inv) || inv.Reason != contract.ReasonManifestInvalid {
			t.Fatalf("%q: err = %v, erwartet manifest_invalid", feld, err)
		}
	}
	if _, err := ParseDesktop([]byte(validDesktopForTitle), "desk_tool"); err != nil {
		t.Fatalf("Gegenprobe ohne Zusatzfeld: %v", err)
	}
}

const validDesktopForTitle = `name: desk_tool
description: Desktop-Werkzeug.
entry: main.py
input_schema:
  type: object
tools: []
timeout_s: 60
python: runtime/python-3.12.10-embed-amd64.zip
`

func TestObjektScopeImManifest(t *testing.T) {
	for _, name := range []string{"etl_objekt_url", "etl-objekt_url"} {
		if _, err := Parse([]byte(strings.Replace(valid, "kartei_find", name, 1)), "invoice_check"); err == nil {
			t.Error(name)
		}
	}
}
