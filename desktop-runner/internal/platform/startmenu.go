package platform

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// Startmenü-Eintrag des Bedienfelds (JanuaPort/januaport#1653): `install` legt für den Benutzer
// `<Startmenü>\Programme\JanuaPort\JanuaPort.lnk` an, `uninstall` entfernt ihn. Bis 1.1.0 hieß er „JanuaPort
// Bedienfeld“; diesen Eintrag entfernen beide ebenfalls (#2136). Das Ziel ist
// `jnpt-bedienfeld.exe` aus dem Ordner der Installation mit dem einen Argument „zeigen“. Wer das Bedienfeld über
// „Beenden“ geschlossen hat, findet es so wieder; am persönlichen Rechner öffnet der Eintrag das Hauptfenster, auch
// wenn das Bedienfeld schon läuft (#2136, cmd/bedienfeld, Invariante 16).
const (
	StartMenuFolder        = "JanuaPort"
	StartMenuLinkName      = "JanuaPort.lnk"
	alterStartMenuLinkName = "JanuaPort Bedienfeld.lnk"
)

// StartMenu ist die Naht von install/uninstall zum Benutzer-Startmenü (Consumer-seitig definiert).
type StartMenu interface {
	// Snapshot sichert den Stand vor der Installation; die Funktion stellt ihn wieder her.
	Snapshot() (func() error, error)
	// Create legt den Eintrag für das Bedienfeld an oder ersetzt ihn.
	Create(target string) error
	// Remove entfernt den eigenen Eintrag; ein fehlender Eintrag ist kein Fehler.
	Remove() error
}

// startMenuEntry ist der dateibasierte Teil; nur `link` (IShellLink) ist nativ und kommt von außen.
type startMenuEntry struct {
	dir  string                          // …\Start Menu\Programs\JanuaPort
	link func(path, target string) error // schreibt die Verknüpfung
}

func (e startMenuEntry) file() string { return filepath.Join(e.dir, StartMenuLinkName) }

func (e startMenuEntry) alt() string { return filepath.Join(e.dir, alterStartMenuLinkName) }

// Create legt den Eintrag an und entfernt erst danach den alten: Scheitert das Anlegen, bleibt einer stehen.
func (e startMenuEntry) Create(target string) error {
	if err := os.MkdirAll(e.dir, 0o750); err != nil {
		return err
	}
	if err := e.link(e.file(), target); err != nil {
		return err
	}
	return e.removeAlt()
}

func (e startMenuEntry) removeAlt() error { return removeIfPresent(e.alt()) }

func removeIfPresent(path string) error {
	err := os.Remove(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// Remove entfernt nur die eigenen Verknüpfungen und danach den Ordner, wenn er leer ist. Fremde Dateien im Ordner
// bleiben; dass der Ordner stehen bleibt, ist kein Fehler (os.Remove löscht kein gefülltes Verzeichnis).
func (e startMenuEntry) Remove() error {
	err := errors.Join(removeIfPresent(e.file()), e.removeAlt())
	_ = os.Remove(e.dir)
	return err
}

func (e startMenuEntry) Snapshot() (func() error, error) {
	_, err := os.Stat(e.dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	dirExisted := err == nil
	saved := map[string][]byte{}
	for _, p := range []string{e.file(), e.alt()} {
		b, err := os.ReadFile(p)
		switch {
		case err == nil:
			saved[p] = b
		case !errors.Is(err, fs.ErrNotExist):
			return nil, err
		}
	}
	return func() error {
		var out error
		for _, p := range []string{e.file(), e.alt()} {
			b, had := saved[p]
			if !had {
				out = errors.Join(out, removeIfPresent(p))
				continue
			}
			if err := os.MkdirAll(e.dir, 0o750); err != nil {
				return errors.Join(out, err)
			}
			out = errors.Join(out, os.WriteFile(p, b, 0o600))
		}
		if !dirExisted && len(saved) == 0 {
			_ = os.Remove(e.dir)
		}
		return out
	}, nil
}
