package setupwin

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/setup"
)

// Dateien sind setup.OSDateien mit den zwei Antworten, die Windows selbst geben muss.
type Dateien struct{ setup.OSDateien }

var (
	errNetz     = errors.New("netzpfad")
	errPfad     = errors.New("pfad")
	errVerweise = errors.New("verweise")
)

// verweisTiefe begrenzt Ketten und Kreise von Verweisen.
const verweisTiefe = 32

// Aufloesen liefert den Namen, den Windows am Prozess meldet: lang und ohne Verweise. Ein Netzpfad ist ein Fehler
// und wird nicht geöffnet.
func (Dateien) Aufloesen(pfad string) (string, error) { return aufloesen(pfad) }

// Umbenennen ersetzt nie etwas Vorhandenes.
func (Dateien) Umbenennen(von, nach string) error {
	v, err := windows.UTF16PtrFromString(von)
	if err != nil {
		return err
	}
	n, err := windows.UTF16PtrFromString(nach)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(v, n, 0)
}

// aufloesen geht den Pfad Glied für Glied ab. Ein Verweis wird gelesen und sein Ziel erst geprüft, bevor etwas darin
// angefasst wird: So wird auch hinter einem Verweis kein Netzlaufwerk geöffnet. Was fehlt, behält seinen Namen unter
// dem aufgelösten Ordner.
func aufloesen(pfad string) (string, error) {
	rest := strings.TrimPrefix(filepath.Clean(pfad), `\\?\`)
	for range verweisTiefe {
		if err := lokal(rest); err != nil {
			return "", err
		}
		weiter, da, fehlend, err := schritt(rest)
		if err != nil {
			return "", err
		}
		if weiter != "" {
			rest = weiter
			continue
		}
		name, err := endgueltig(da)
		if err != nil {
			return "", err
		}
		return filepath.Join(name, fehlend), nil
	}
	return "", errVerweise
}

// lokal prüft allein am Namen und am Laufwerksbuchstaben, ohne etwas zu öffnen.
func lokal(pfad string) error {
	vol := filepath.VolumeName(pfad)
	if strings.HasPrefix(vol, `\\`) {
		return errNetz
	}
	if len(vol) != 2 || vol[1] != ':' || !filepath.IsAbs(pfad) {
		return errPfad
	}
	wurzel, err := windows.UTF16PtrFromString(vol + `\`)
	if err != nil {
		return err
	}
	switch windows.GetDriveType(wurzel) {
	case windows.DRIVE_REMOTE:
		return errNetz
	case windows.DRIVE_UNKNOWN, windows.DRIVE_NO_ROOT_DIR:
		return errPfad
	}
	// Ein zugewiesener Buchstabe (subst) kann selbst ins Netz zeigen.
	geraet, err := windows.UTF16PtrFromString(vol)
	if err != nil {
		return err
	}
	buf := make([]uint16, windows.MAX_LONG_PATH)
	if _, err = windows.QueryDosDevice(geraet, &buf[0], uint32(len(buf))); err != nil {
		return err
	}
	if strings.HasPrefix(strings.ToUpper(windows.UTF16ToString(buf)), `\??\UNC\`) {
		return errNetz
	}
	return nil
}

// schritt sucht das erste Glied, das ein Verweis ist. Dann ist weiter der umgeschriebene Pfad. Sonst ist da der
// tiefste vorhandene Teil und fehlend der Rest.
func schritt(pfad string) (weiter, da, fehlend string, err error) {
	vol := filepath.VolumeName(pfad)
	teile := strings.Split(strings.Trim(pfad[len(vol):], `\`), `\`)
	da = vol + `\`
	for i, teil := range teile {
		if teil == "" {
			continue
		}
		glied := filepath.Join(da, teil)
		p, err := windows.UTF16PtrFromString(glied)
		if err != nil {
			return "", "", "", err
		}
		attr, err := windows.GetFileAttributes(p)
		if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND) {
			return "", da, filepath.Join(teile[i:]...), nil
		}
		if err != nil {
			return "", "", "", err
		}
		if attr&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			ziel, err := verweisZiel(glied)
			if err != nil {
				return "", "", "", err
			}
			if ziel != "" {
				return filepath.Join(append([]string{ziel}, teile[i+1:]...)...), "", "", nil
			}
		}
		da = glied
	}
	return "", da, "", nil
}

// verweisZiel ist leer, wenn der Reparse-Punkt nirgendwohin umleitet (etwa eine Datei eines Cloud-Speichers).
func verweisZiel(glied string) (string, error) {
	ziel, err := os.Readlink(glied)
	if err != nil {
		info, e := os.Lstat(glied)
		if e != nil {
			return "", e
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return "", err
		}
		return "", nil
	}
	ziel = strings.TrimPrefix(ziel, `\\?\`)
	switch {
	case strings.HasPrefix(strings.ToUpper(ziel), `UNC\`):
		return "", errNetz
	case strings.HasPrefix(strings.ToUpper(ziel), `VOLUME{`):
		return "", nil // ein eingehängtes lokales Laufwerk; GetFinalPathNameByHandle nennt seinen Namen
	case strings.HasPrefix(ziel, `\\`):
		return "", errNetz
	case filepath.VolumeName(ziel) != "":
		return ziel, nil
	case strings.HasPrefix(ziel, `\`):
		return filepath.VolumeName(glied) + ziel, nil
	}
	return filepath.Join(filepath.Dir(glied), ziel), nil
}

// endgueltig fragt den Namen am geöffneten Objekt ab.
func endgueltig(pfad string) (string, error) {
	p, err := windows.UTF16PtrFromString(pfad)
	if err != nil {
		return "", err
	}
	h, err := windows.CreateFile(p, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n, err := windows.GetFinalPathNameByHandle(h, &buf[0], uint32(len(buf)), 0)
	if err != nil {
		return "", err
	}
	if n == 0 || n >= uint32(len(buf)) {
		return "", errPfad
	}
	name := windows.UTF16ToString(buf[:n])
	if strings.HasPrefix(name, `\\?\UNC\`) {
		return "", errNetz
	}
	return strings.TrimPrefix(name, `\\?\`), nil
}
