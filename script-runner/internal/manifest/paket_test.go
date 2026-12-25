package manifest

import (
	"errors"
	"strings"
	"testing"

	"github.com/januaport/januaport-plugins/script-runner/internal/contract"
)

// #2224 (A1): neben requirements.lock ist genau eine Verweisform erlaubt.
func TestPackageRefAccepted(t *testing.T) {
	long := "a" + strings.Repeat("b", 62)
	for name, tc := range map[string]struct {
		ref, dir, pkg string
		number        int
	}{
		"einfach":         {"pakete/auswertung/3/requirements.lock", "pakete/auswertung/3", "auswertung", 3},
		"ein Zeichen":     {"pakete/a/1/requirements.lock", "pakete/a/1", "a", 1},
		"Ziffer vorn":     {"pakete/9x_-/999999/requirements.lock", "pakete/9x_-/999999", "9x_-", 999999},
		"Name 63 Zeichen": {"pakete/" + long + "/10/requirements.lock", "pakete/" + long + "/10", long, 10},
	} {
		t.Run(name, func(t *testing.T) {
			m, err := Parse([]byte(valid+"requirements: "+tc.ref+"\n"), "invoice_check")
			if err != nil || !m.UsesLibs() {
				t.Fatalf("Parse: UsesLibs=%v err=%v", m.UsesLibs(), err)
			}
			ref, ok := m.Package()
			if !ok || ref.Dir != tc.dir || ref.Name != tc.pkg || ref.Number != tc.number {
				t.Fatalf("Package() = %+v, %v", ref, ok)
			}
		})
	}
}

// Ohne Verweis (eigenes Lock oder kein Feld) gibt es keinen Paketordner.
func TestPackageRefAbsent(t *testing.T) {
	for _, line := range []string{"", "requirements: requirements.lock\n"} {
		m, err := Parse([]byte(valid+line), "invoice_check")
		if err != nil {
			t.Fatal(err)
		}
		if ref, ok := m.Package(); ok || ref.Dir != "" {
			t.Fatalf("%q: Package() = %+v", line, ref)
		}
	}
}

func TestPackageRefRejected(t *testing.T) {
	for name, ref := range map[string]string{
		"führende Null":            "pakete/x/03/requirements.lock",
		"Nummer null":              "pakete/x/0/requirements.lock",
		"Nummer sieben":            "pakete/x/1234567/requirements.lock",
		"Nummer negativ":           "pakete/x/-1/requirements.lock",
		"Nummer Text":              "pakete/x/v1/requirements.lock",
		"Ordner groß":              "Pakete/x/1/requirements.lock",
		"Name groß":                "pakete/X/1/requirements.lock",
		"Name beginnt Strich":      "pakete/-x/1/requirements.lock",
		"Name beginnt Unterstrich": "pakete/_x/1/requirements.lock",
		"Name mit Punkt":           "pakete/x.y/1/requirements.lock",
		"Name 64 Zeichen":          "pakete/" + strings.Repeat("a", 64) + "/1/requirements.lock",
		"Name leer":                "pakete//1/requirements.lock",
		"Pfadflucht":               "pakete/x/1/../2/requirements.lock",
		"Name ist Elternordner":    "pakete/../1/requirements.lock",
		"absolut":                  "/pakete/x/1/requirements.lock",
		"Punkt vorn":               "./pakete/x/1/requirements.lock",
		"Unterordner davor":        "scripts/pakete/x/1/requirements.lock",
		"ohne Dateiname":           "pakete/x/1",
		"andere Datei":             "pakete/x/1/other.lock",
		"Datei groß":               "pakete/x/1/Requirements.lock",
		"Schrägstrich dahinter":    "pakete/x/1/requirements.lock/",
		"Zeilenumbruch":            `"pakete/x/1/requirements.lock\n"`,
		"Leerzeichen":              "'pakete/x/1/requirements.lock '",
		"Rückschrägstrich":         `'pakete\x\1\requirements.lock'`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Parse([]byte(valid+"requirements: "+ref+"\n"), "invoice_check")
			var inv *Invalid
			if !errors.As(err, &inv) || inv.Reason != contract.ReasonManifestInvalid {
				t.Fatalf("err = %v, want manifest_invalid", err)
			}
		})
	}
}

// Das Desktop-Manifest liest den Verweis ebenfalls; die Ablehnung für Geräte
// steht im Vermittler, damit sie einen eigenen Grund hat.
func TestDesktopManifestReadsPackageRef(t *testing.T) {
	m, err := ParseDesktop([]byte("name: desk\ndescription: D.\nentry: main.py\ninput_schema: {type: object}\ntools: []\ntimeout_s: 1\npython: python.zip\nrequirements: pakete/x/1/requirements.lock\n"), "desk")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := m.Package(); !ok {
		t.Fatal("Verweis fehlt")
	}
}
