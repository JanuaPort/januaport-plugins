package setupwin

import (
	"crypto/rand"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/client"
)

// Baum löscht Ordner samt Inhalt, ohne je einem Verweis zu folgen. Die Felder leer sind die laufende EXE, %TEMP% und
// %LOCALAPPDATA%\Temp.
type Baum struct {
	Selbst   func() (string, error)
	Temp     string
	Ausweich string
}

// baumFrist: So lange wird gelöscht, während Nachzügler (etwa die Prozesse eines Fensters) noch Dateien halten.
const baumFrist = 10 * time.Second

// baumZulaessig: nur ein absoluter Ordner unterhalb der Wurzel eines Laufwerks mit Buchstaben.
func baumZulaessig(pfad string) bool {
	vol := filepath.VolumeName(pfad)
	return filepath.IsAbs(pfad) && len(vol) == 2 && vol[1] == ':' && filepath.Clean(pfad) != vol+`\`
}

func (b Baum) Loeschen(pfad string) error {
	if !baumZulaessig(pfad) {
		return errPfad
	}
	if _, err := os.Lstat(pfad); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	// Das eigene Arbeitsverzeichnis hielte den Ordner fest.
	system, err := Arbeitsordner()
	if err != nil {
		return err
	}
	if err := os.Chdir(system); err != nil {
		return err
	}
	if err := b.auslagern(pfad); err != nil {
		return err
	}
	for ende := time.Now().Add(baumFrist); ; time.Sleep(250 * time.Millisecond) {
		if err = client.RemoveTree(pfad); err == nil || !time.Now().Before(ende) {
			return err
		}
	}
}

// auslagern verschiebt die laufende EXE nach TEMP, wenn sie im Baum liegt: Umbenennen geht, Löschen nicht. Sie
// bleibt dort liegen. Umbenennen geht nur auf demselben Laufwerk; liegt TEMP woanders, weicht sie in den Temp-Ordner
// unter %LOCALAPPDATA% aus, unter dem auch das Programm liegt.
func (b Baum) auslagern(pfad string) error {
	selbst := b.Selbst
	if selbst == nil {
		selbst = os.Executable
	}
	exe, err := selbst()
	if err != nil {
		return err
	}
	// Ein Ordner, der selbst ein Verweis ist, verliert nur sich; die EXE an seinem Ziel bleibt.
	if info, err := os.Lstat(pfad); err != nil || !info.IsDir() {
		return err
	}
	ordner, err := aufloesen(pfad)
	if err != nil {
		return err
	}
	echt, err := aufloesen(exe)
	if errors.Is(err, errNetz) {
		return nil // eine EXE auf einem Netzlaufwerk liegt in keinem Baum, der hier gelöscht wird
	}
	if err != nil {
		return err
	}
	if !strings.HasPrefix(strings.ToLower(echt), strings.ToLower(ordner)+`\`) {
		return nil
	}
	temp := b.Temp
	if temp == "" {
		temp = os.TempDir()
	}
	ausweich := b.Ausweich
	if ausweich == "" {
		lokal, err := os.UserCacheDir()
		if err != nil {
			return err
		}
		ausweich = filepath.Join(lokal, "Temp")
	}
	name := "JanuaPort-Setup-" + rand.Text() + ".exe"
	// Virenscanner halten ein eben gestartetes Programm kurz offen.
	for ende := time.Now().Add(baumFrist); ; time.Sleep(250 * time.Millisecond) {
		err = Dateien{}.Umbenennen(echt, filepath.Join(temp, name))
		if err == nil {
			return nil
		}
		if e := os.MkdirAll(ausweich, 0o700); e != nil {
			err = errors.Join(err, e)
		} else if e = (Dateien{}).Umbenennen(echt, filepath.Join(ausweich, name)); e == nil {
			return nil
		} else {
			err = errors.Join(err, e)
		}
		if !time.Now().Before(ende) {
			return err
		}
	}
}
