package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/setup"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/setupwin"
)

// Lässt sich der Systemordner nicht ermitteln oder nicht betreten, endet das Setup mit Fehler, ohne Ersatz (#2136).
func TestWindowsOhneSystemordnerKeinLauf(t *testing.T) {
	alt := arbeitsordner
	t.Cleanup(func() { arbeitsordner = alt })
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(wd)
	for fall, f := range map[string]func() (string, error){
		"Fehler":          func() (string, error) { return "", errors.New("aus") },
		"nicht betretbar": func() (string, error) { return filepath.Join(wd, "gibt-es-nicht"), nil },
	} {
		arbeitsordner = f
		if err := imSystemordner(); err == nil {
			t.Error(fall, "ohne Fehler")
		}
		if jetzt, _ := os.Getwd(); !strings.EqualFold(jetzt, wd) {
			t.Error(fall, "Arbeitsverzeichnis gewechselt", jetzt)
		}
	}
	arbeitsordner = func() (string, error) { return "", errors.New("aus") }
	if code := lauf([]string{"still"}); code != setup.CodeZurueck {
		t.Error("Lauf", code)
	}
	arbeitsordner = setupwin.Arbeitsordner
	if err := imSystemordner(); err != nil {
		t.Fatal(err)
	}
	system, err := setupwin.Arbeitsordner()
	if jetzt, _ := os.Getwd(); err != nil || !strings.EqualFold(jetzt, system) {
		t.Error("Arbeitsverzeichnis", jetzt, err)
	}
}
