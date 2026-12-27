package setupwin

import (
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/platform"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/setup"
)

// Arbeitsordner ist der Systemordner, erfragt über die Windows-API und nicht über die Umgebung. Dort arbeitet jeder
// Prozess, den das Setup startet, und das Setup selbst: Ein Arbeitsverzeichnis sperrt seinen Ordner gegen Umbenennen
// und Löschen.
func Arbeitsordner() (string, error) { return systemordner() }

// systemordner ist nur für Tests ersetzbar.
var systemordner = platform.Systemordner

// Laeufer steuert die laufenden Programme.
type Laeufer struct{}

// bedienfeldFrist: Nachlauf eines Bedienfelds, das um sein Ende gebeten wurde, vor dem harten Beenden.
const bedienfeldFrist = 3 * time.Second

// Beenden ist „desktop-runner beenden“ ohne das Bedienfeld.
func (Laeufer) Beenden() (setup.BeendenBefund, error) {
	skript, fehlt, err := platform.LaeuferBeenden()
	return setup.BeendenBefund{SkriptLaeuft: skript, EreignisFehlt: fehlt}, err
}

// BedienfeldBeenden bittet zuerst und beendet, was dann noch aus genau dieser EXE in diesem Konto läuft.
func (Laeufer) BedienfeldBeenden(exe string) error {
	alle, err := Prozesse{}.Offen(filepath.Base(exe))
	if err != nil {
		return err
	}
	defer func() {
		for _, p := range alle {
			p.Schliessen()
		}
	}()
	var diese []setup.Prozess
	hier := false
	for _, p := range alle {
		b, err := p.Pruefen()
		if err != nil {
			return err
		}
		if !b.Beendet && b.SelbesKonto && strings.EqualFold(b.Pfad, exe) {
			diese = append(diese, p)
			hier = hier || b.SelbeSitzung
		}
	}
	// Die Bitte erreicht nur das Bedienfeld dieser Sitzung.
	if hier && platform.BedienfeldBitten() == nil {
		for ende := time.Now().Add(bedienfeldFrist); time.Now().Before(ende) && laeuftNoch(diese); {
			time.Sleep(100 * time.Millisecond)
		}
	}
	for _, p := range diese {
		if err := p.Beenden(); err != nil {
			return err
		}
	}
	return nil
}

func laeuftNoch(p []setup.Prozess) bool {
	for _, x := range p {
		if b, err := x.Pruefen(); err != nil || !b.Beendet {
			return true
		}
	}
	return false
}

// Sperren nimmt die Instanzsperre des Läufers.
func (Laeufer) Sperren() (func(), error) { return platform.Lock() }

// Starten führt die Aufgabe des Läufers aus oder startet das Programm selbst.
func (Laeufer) Starten(s setup.Start) error {
	if s.UeberAufgabe {
		w, err := platform.NeueAnmeldewege()
		if err != nil {
			return err
		}
		return w.Starten()
	}
	// Ein leerer oder relativer Ordner würde den eigenen vererben.
	if !filepath.IsAbs(s.Ordner) {
		return errPfad
	}
	cmd := exec.Command(s.Exe, s.Argumente...)
	cmd.Dir = s.Ordner
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
