package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/platform"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/setup"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/setupwin"
)

// stillFrist: So lange wartet ein stiller Lauf höchstens auf ein laufendes Skript.
const stillFrist = 10 * time.Minute

// Bibliotheken kommen nur aus System32, nie aus dem Ordner der EXE (etwa „Downloads“). Das gilt für alles, was ab hier
// geladen wird.
func init() { _ = windows.SetDefaultDllDirectories(windows.LOAD_LIBRARY_SEARCH_SYSTEM32) }

func main() { os.Exit(lauf(os.Args[1:])) }

// arbeitsordner ist nur für Tests ersetzbar.
var arbeitsordner = setupwin.Arbeitsordner

// imSystemordner: Auch das Setup selbst hält keinen anderen Ordner fest.
func imSystemordner() error {
	system, err := arbeitsordner()
	if err != nil {
		return err
	}
	return os.Chdir(system)
}

func lauf(args []string) int {
	if imSystemordner() != nil {
		fmt.Fprintln(os.Stderr, "Systemordner nicht verfügbar.")
		return setup.CodeZurueck
	}
	modus, ok := aufruf(args)
	if !ok {
		fmt.Fprintln(os.Stderr, "Unbekannter Aufruf.")
		return setup.CodeZurueck
	}
	s, e, err := zusammensetzen(modus)
	if err != nil {
		return setup.CodeZurueck
	}
	ergebnis := s.Run(e)
	if ergebnis.Fehler != "" {
		fmt.Fprintln(os.Stderr, ergebnis.Fehler) // für die IT: nur der feste Code
	}
	return ergebnis.Code
}

// erhoeht: Ist die Stufe nicht lesbar, gilt der Lauf als erhöht; dann wird nichts geändert.
func erhoeht() bool {
	ja, err := setupwin.Erhoeht()
	return ja || err != nil
}

func zusammensetzen(modus setup.Modus) (setup.Setup, setup.Eingabe, error) {
	var leer setup.Setup
	system, err := arbeitsordner()
	if err != nil {
		return leer, setup.Eingabe{}, err
	}
	lokal, err := os.UserCacheDir() // %LOCALAPPDATA%
	if err != nil {
		return leer, setup.Eingabe{}, err
	}
	root, err := platform.Root()
	if err != nil {
		return leer, setup.Eingabe{}, err
	}
	selbst, err := os.Executable()
	if err != nil {
		return leer, setup.Eingabe{}, err
	}
	kopie, err := os.ReadFile(selbst)
	if err != nil {
		return leer, setup.Eingabe{}, err
	}
	s := setup.Setup{
		Pfade: setup.Pfade{
			Ziel:    filepath.Join(lokal, "Programs", "JanuaPort", "Laeufer"),
			Fenster: filepath.Join(filepath.Dir(root), "fenster"),
		},
		Arbeitsordner: system,
		Frist:         stillFrist,
		Dateien:       setupwin.Dateien{},
		Baum:          setupwin.Baum{},
		Prozesse:      setupwin.Prozesse{},
		Laeufer:       setupwin.Laeufer{},
		Autostart:     setupwin.Autostart{},
		Eintrag:       setupwin.AppEintrag{},
		Zustand:       setupwin.Zustand{Root: root},
		Herkunft:      setupwin.Herkunft{},
		Dialoge:       &dialoge{},
		Uhr:           setupwin.Uhr{},
		Einzeln:       setupwin.Einzeln{},
	}
	return s, setup.Eingabe{
		Modus:    modus,
		Version:  version,
		Nutzlast: nutzlast(kopie),
		Erhoeht:  erhoeht(),
		WebView2: setupwin.WebView2Vorhanden(),
	}, nil
}
