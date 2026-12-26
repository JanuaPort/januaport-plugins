package setupwin

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/setup"
)

// W8: Ein gestarteter Prozess bekommt genau den verlangten Arbeitsordner, den Systemordner.
func TestWindowsStartenImSystemordner(t *testing.T) {
	system, err := Arbeitsordner()
	if err != nil || !strings.EqualFold(filepath.Base(system), "System32") || !filepath.IsAbs(system) {
		t.Fatal(system, err)
	}
	dir := t.TempDir()
	exe := kopie(t, dir, "jnpt-ordner.exe")
	meldung := filepath.Join(dir, "meldung")
	t.Setenv("SETUPWIN_HELFER", "ordner")
	t.Setenv("SETUPWIN_MELDUNG", meldung)
	if err := (Laeufer{}).Starten(setup.Start{Exe: exe, Ordner: system}); err != nil {
		t.Fatal(err)
	}
	warteAuf(t, meldung)
	got, err := os.ReadFile(meldung)
	if err != nil || !strings.EqualFold(string(got), system) {
		t.Fatal(string(got), err)
	}
}

// „dieses Konto, diese EXE“: Ein gleichnamiges Programm aus einem anderen Ordner läuft weiter.
func TestWindowsBedienfeldBeendenNurDieseExe(t *testing.T) {
	eins := kopie(t, filepath.Join(t.TempDir(), "eins"), "jnpt-bedienfeld-test.exe")
	zwei := kopie(t, filepath.Join(t.TempDir(), "zwei"), "jnpt-bedienfeld-test.exe")
	starte(t, eins, "warten")
	starte(t, zwei, "warten")
	real, err := (Dateien{}).Aufloesen(eins)
	if err != nil {
		t.Fatal(err)
	}
	if err := (Laeufer{}).BedienfeldBeenden(real); err != nil {
		t.Fatal(err)
	}
	laufen := 0
	for _, p := range offen(t, "jnpt-bedienfeld-test.exe") {
		if b := befund(t, p); !b.Beendet {
			laufen++
			if strings.EqualFold(b.Pfad, real) {
				t.Error("diese EXE läuft noch")
			}
		}
	}
	if laufen != 1 {
		t.Error("die andere EXE läuft nicht mehr", laufen)
	}
	if err := (Laeufer{}).BedienfeldBeenden(real); err != nil {
		t.Error("läuft keines, ist das kein Fehler", err)
	}
}
