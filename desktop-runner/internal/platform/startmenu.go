package platform

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// Startmenü-Eintrag des Bedienfelds (JanuaPort/januaport#1653): `install` legt für den Benutzer
// `<Startmenü>\Programme\JanuaPort\JanuaPort Bedienfeld.lnk` an, `uninstall` entfernt ihn. Das Ziel ist
// `jnpt-bedienfeld.exe` aus dem Ordner der Installation, ohne Argumente. Wer das Bedienfeld über „Beenden“ geschlossen hat,
// findet es so wieder. Ein laufendes Bedienfeld desselben Benutzers beendet sich bei einem zweiten Start still
// (cmd/bedienfeld, Invariante 16), der Eintrag holt also nichts nach vorn.
const (
	StartMenuFolder   = "JanuaPort"
	StartMenuLinkName = "JanuaPort Bedienfeld.lnk"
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

func (e startMenuEntry) Create(target string) error {
	if err := os.MkdirAll(e.dir, 0o750); err != nil {
		return err
	}
	return e.link(e.file(), target)
}

// Remove entfernt nur die eigene Verknüpfung und danach den Ordner, wenn er leer ist. Fremde Dateien im Ordner bleiben;
// dass der Ordner stehen bleibt, ist kein Fehler (os.Remove löscht kein gefülltes Verzeichnis).
func (e startMenuEntry) Remove() error {
	err := os.Remove(e.file())
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	_ = os.Remove(e.dir)
	return err
}

func (e startMenuEntry) Snapshot() (func() error, error) {
	_, err := os.Stat(e.dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	dirExisted := err == nil
	old, err := os.ReadFile(e.file())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	had := err == nil
	return func() error {
		switch {
		case had:
			if err := os.MkdirAll(e.dir, 0o750); err != nil {
				return err
			}
			return os.WriteFile(e.file(), old, 0o600)
		case dirExisted:
			if err := os.Remove(e.file()); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			return nil
		default:
			return e.Remove()
		}
	}, nil
}
