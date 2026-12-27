package setupwin

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/setup"
)

// Lässt sich der Systemordner nicht ermitteln, meldet der Adapter einen Fehler und löscht nichts (#2136).
func TestWindowsOhneSystemordnerKeinLoeschen(t *testing.T) {
	alt := systemordner
	t.Cleanup(func() { systemordner = alt })
	systemordner = func() (string, error) { return "", errors.New("aus") }
	baum := filepath.Join(t.TempDir(), "Laeufer")
	schreibe(t, filepath.Join(baum, "bleibt"), "x")
	if d, err := Arbeitsordner(); err == nil || d != "" {
		t.Error("Ordner", d, err)
	}
	if err := (Baum{Temp: t.TempDir()}).Loeschen(baum); err == nil {
		t.Error("ohne Fehler gelöscht")
	}
	if _, err := os.Stat(filepath.Join(baum, "bleibt")); err != nil {
		t.Error("Baum verändert", err)
	}
}

// Ein direkter Start ohne absoluten Arbeitsordner startet nichts, statt den eigenen zu vererben (#2136).
func TestWindowsStartenOhneArbeitsordner(t *testing.T) {
	dir := t.TempDir()
	exe := kopie(t, dir, "jnpt-ohne-ordner.exe")
	meldung := filepath.Join(dir, "meldung")
	t.Setenv("SETUPWIN_HELFER", "ordner")
	t.Setenv("SETUPWIN_MELDUNG", meldung)
	for _, ordner := range []string{"", "System32", "."} {
		if err := (Laeufer{}).Starten(setup.Start{Exe: exe, Ordner: ordner}); err == nil {
			t.Error("gestartet mit Ordner", ordner)
		}
	}
	time.Sleep(2 * time.Second)
	if _, err := os.Stat(meldung); !os.IsNotExist(err) {
		t.Error("ein Programm lief", err)
	}
}
