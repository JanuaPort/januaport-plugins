package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/setup"
)

func TestWindowsZusammensetzen(t *testing.T) {
	s, e, err := zusammensetzen(setup.Still)
	if err != nil {
		t.Fatal(err)
	}
	system, err := windows.GetSystemDirectory()
	if err != nil {
		t.Fatal(err)
	}
	lokal := os.Getenv("LocalAppData")
	if !strings.EqualFold(s.Pfade.Ziel, filepath.Join(lokal, "Programs", "JanuaPort", "Laeufer")) ||
		!strings.EqualFold(s.Pfade.Fenster, filepath.Join(lokal, "JanuaPort", "fenster")) {
		t.Error("Pfade", s.Pfade)
	}
	if s.Arbeitsordner != system || s.Frist != 10*time.Minute || e.Modus != setup.Still {
		t.Error(s.Arbeitsordner, s.Frist, e.Modus)
	}
	for name, naht := range map[string]any{
		"Dateien": s.Dateien, "Baum": s.Baum, "Prozesse": s.Prozesse, "Laeufer": s.Laeufer, "Autostart": s.Autostart,
		"Eintrag": s.Eintrag, "Zustand": s.Zustand, "Herkunft": s.Herkunft, "Dialoge": s.Dialoge, "Uhr": s.Uhr, "Einzeln": s.Einzeln,
	} {
		if naht == nil {
			t.Error("Naht fehlt:", name)
		}
	}
}

// Unbekannte Argumente ändern nichts; ohne Nutzlast endet auch der stille Lauf ohne Änderung (erhöht schon davor).
func TestWindowsLaufOhneAenderung(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(wd) // lauf wechselt in den Systemordner; danach wieder zurück
	if code := lauf([]string{"quatsch"}); code != setup.CodeZurueck {
		t.Error("unbekannt", code)
	}
	want := setup.CodeZurueck
	if erhoeht() {
		want = setup.CodeErhoeht
	}
	if code := lauf([]string{"still"}); code != want {
		t.Error("still", code, want)
	}
	system, _ := windows.GetSystemDirectory()
	if jetzt, _ := os.Getwd(); !strings.EqualFold(jetzt, system) {
		t.Error("Arbeitsverzeichnis", jetzt)
	}
}
