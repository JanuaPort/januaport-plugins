package setupwin

import (
	"errors"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/setup"
)

const (
	eintragSchluessel = `Software\Microsoft\Windows\CurrentVersion\Uninstall\JanuaPort`
	eintragName       = "JanuaPort"
)

// AppEintrag ist der Eintrag unter „Installierte Apps“ im Zweig des Benutzers. Schluessel leer ist der echte.
type AppEintrag struct{ Schluessel string }

func (a AppEintrag) pfad() string {
	if a.Schluessel == "" {
		return eintragSchluessel
	}
	return a.Schluessel
}

func (a AppEintrag) oeffnen() (registry.Key, bool, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, a.pfad(), registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return 0, false, nil
	}
	return k, err == nil, err
}

// text ist leer, wenn der Wert fehlt: Ein halber Eintrag bleibt ein Eintrag.
func text(k registry.Key, name string) (string, error) {
	v, _, err := k.GetStringValue(name)
	if errors.Is(err, registry.ErrNotExist) {
		return "", nil
	}
	return v, err
}

func (a AppEintrag) Lesen() (setup.Eintrag, bool, error) {
	var e setup.Eintrag
	k, da, err := a.oeffnen()
	if !da {
		return e, false, err
	}
	defer k.Close()
	if e.Version, err = text(k, "DisplayVersion"); err != nil {
		return e, false, err
	}
	ordner, err := text(k, "InstallLocation")
	if err != nil {
		return e, false, err
	}
	e.Ordner = strings.Trim(ordner, `"`)
	befehl, err := text(k, "UninstallString")
	if err != nil || befehl == "" {
		return e, err == nil, err
	}
	e.Entfernen, err = windows.DecomposeCommandLine(befehl)
	return e, err == nil, err
}

func inAnfuehrung(pfad string) string { return `"` + pfad + `"` }

func (a AppEintrag) Schreiben(e setup.Eintrag) error {
	if len(e.Entfernen) == 0 || strings.ContainsRune(e.Ordner+e.Entfernen[0], '"') {
		return errPfad
	}
	teile := []string{inAnfuehrung(e.Entfernen[0])}
	for _, arg := range e.Entfernen[1:] {
		teile = append(teile, windows.EscapeArg(arg))
	}
	befehl := strings.Join(teile, " ")
	k, _, err := registry.CreateKey(registry.CURRENT_USER, a.pfad(), registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	for _, w := range [][2]string{
		{"DisplayName", eintragName},
		{"DisplayVersion", e.Version},
		{"Publisher", firma},
		{"DisplayIcon", inAnfuehrung(filepath.Join(e.Ordner, setup.BedienfeldExe))},
		{"InstallLocation", inAnfuehrung(e.Ordner)},
		{"UninstallString", befehl},
		{"QuietUninstallString", befehl + " still"},
	} {
		if err := k.SetStringValue(w[0], w[1]); err != nil {
			return err
		}
	}
	return errors.Join(k.SetDWordValue("NoModify", 1), k.SetDWordValue("NoRepair", 1))
}

func (a AppEintrag) Entfernen() error {
	err := registry.DeleteKey(registry.CURRENT_USER, a.pfad())
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	return err
}

// Schnappschuss sichert alle Werte; ein Wert unbekannter Art ließe sich nicht zurückschreiben und ist ein Fehler.
func (a AppEintrag) Schnappschuss() (func() error, error) {
	k, da, err := a.oeffnen()
	if err != nil {
		return nil, err
	}
	if !da {
		return a.Entfernen, nil
	}
	defer k.Close()
	namen, err := k.ReadValueNames(-1)
	if err != nil {
		return nil, err
	}
	var werte []func(registry.Key) error
	for _, name := range namen {
		w, err := sichern(k, name)
		if err != nil {
			return nil, err
		}
		werte = append(werte, w)
	}
	return func() error {
		k, _, err := registry.CreateKey(registry.CURRENT_USER, a.pfad(), registry.QUERY_VALUE|registry.SET_VALUE)
		if err != nil {
			return err
		}
		defer k.Close()
		jetzt, err := k.ReadValueNames(-1)
		if err != nil {
			return err
		}
		for _, name := range jetzt {
			if err := k.DeleteValue(name); err != nil {
				return err
			}
		}
		for _, w := range werte {
			if err := w(k); err != nil {
				return err
			}
		}
		return nil
	}, nil
}

// sichern liest einen Wert und liefert, wie man ihn zurückschreibt.
func sichern(k registry.Key, name string) (func(registry.Key) error, error) {
	_, art, err := k.GetValue(name, nil)
	if err != nil {
		return nil, err
	}
	switch art {
	case registry.SZ, registry.EXPAND_SZ:
		v, _, err := k.GetStringValue(name)
		return func(z registry.Key) error {
			if art == registry.EXPAND_SZ {
				return z.SetExpandStringValue(name, v)
			}
			return z.SetStringValue(name, v)
		}, err
	case registry.DWORD, registry.QWORD:
		v, _, err := k.GetIntegerValue(name)
		return func(z registry.Key) error {
			if art == registry.QWORD {
				return z.SetQWordValue(name, v)
			}
			return z.SetDWordValue(name, uint32(v))
		}, err
	case registry.BINARY:
		v, _, err := k.GetBinaryValue(name)
		return func(z registry.Key) error { return z.SetBinaryValue(name, v) }, err
	case registry.MULTI_SZ:
		v, _, err := k.GetStringsValue(name)
		return func(z registry.Key) error { return z.SetStringsValue(name, v) }, err
	}
	return nil, errors.New("registry_art")
}
