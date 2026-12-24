package setup

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// OSDateien erfüllt die Naht Dateien mit dem Dateisystem.
type OSDateien struct{}

var errVorhanden = errors.New("vorhanden")

func (OSDateien) Art(pfad string) (Art, error) {
	info, err := os.Lstat(pfad)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return Fehlt, nil
	case err != nil:
		return Anderes, err
	case info.Mode().Type() == fs.ModeDir:
		return Ordner, nil
	case info.Mode().IsRegular():
		return Datei, nil
	}
	return Anderes, nil
}

func (OSDateien) OrdnerAnlegen(pfad string) error {
	if err := os.MkdirAll(filepath.Dir(pfad), 0o700); err != nil {
		return err
	}
	return os.Mkdir(pfad, 0o700)
}

func (OSDateien) Schreiben(pfad string, inhalt []byte) error {
	f, err := os.OpenFile(pfad, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o700)
	if err != nil {
		return err
	}
	_, err = f.Write(inhalt)
	if err == nil {
		err = f.Sync()
	}
	return errors.Join(err, f.Close())
}

func (OSDateien) Hash(pfad string) (string, error) {
	f, err := os.Open(pfad)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Aufloesen folgt Verweisen. Go wertet Junctions seit 1.23 nicht mehr aus; der Windows-Adapter muss den Pfad deshalb am
// geöffneten Ordner erfragen.
func (OSDateien) Aufloesen(pfad string) (string, error) { return filepath.EvalSymlinks(pfad) }

func (OSDateien) Umbenennen(von, nach string) error {
	if _, err := os.Lstat(nach); !errors.Is(err, fs.ErrNotExist) {
		return errors.Join(errVorhanden, err)
	}
	return os.Rename(von, nach)
}

func (OSDateien) Loeschen(pfad string) error {
	info, err := os.Lstat(pfad)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.IsDir() {
		return errVorhanden
	}
	return os.Remove(pfad)
}
