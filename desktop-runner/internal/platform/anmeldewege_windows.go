package platform

import (
	"errors"

	"github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
	"golang.org/x/sys/windows/registry"
)

// Anmeldewege sind die Anmeldungen beider Programme (Aufgabe oder Run-Eintrag) und der Startmenü-Eintrag, so wie
// install, uninstall und das Setup (#2136) sie lesen und schreiben.
type Anmeldewege struct {
	laeufer, bedienfeld nativeAutostart
	menu                StartMenu
}

// NeueAnmeldewege sind die Wege dieses Windows-Kontos.
func NeueAnmeldewege() (Anmeldewege, error) {
	name, err := taskName()
	if err != nil {
		return Anmeldewege{}, err
	}
	return Anmeldewege{
		laeufer:    nativeAutostart{name: name, value: runValue},
		bedienfeld: nativeAutostart{name: panelTaskName(name), value: panelRunValue, panel: true},
		menu:       userStartMenu(),
	}, nil
}

// Stand nennt das Programm, das heute beim Anmelden startet; die Aufgabe geht vor. Ohne Anmeldung ist exe leer.
func (w Anmeldewege) Stand() (exe string, ueberAufgabe bool, err error) {
	definition, err := taskXML(w.laeufer.name)
	switch {
	case err == nil:
		exe, ok := befehlAusAufgabe(definition)
		if !ok {
			return "", false, errPlatform
		}
		return exe, true, nil
	case comCode(err) != 0x80070002:
		return "", false, err
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	defer k.Close()
	wert, _, err := k.GetStringValue(w.laeufer.value)
	if errors.Is(err, registry.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	exe, ok := befehlAusRun(wert)
	if !ok {
		return "", false, errPlatform
	}
	return exe, false, nil
}

// Schnappschuss sichert beide Aufgaben, beide Run-Werte und beide Startmenü-Namen.
func (w Anmeldewege) Schnappschuss() (func() error, error) {
	laeufer, err := w.laeufer.Snapshot()
	if err != nil {
		return nil, err
	}
	bedienfeld, err := w.bedienfeld.Snapshot()
	if err != nil {
		return nil, err
	}
	menu, err := w.menu.Snapshot()
	if err != nil {
		return nil, err
	}
	return func() error { return errors.Join(menu(), bedienfeld(), laeufer()) }, nil
}

// Eintragen meldet beide Programme an und legt den Startmenü-Eintrag an. runRueckfall gilt für den Läufer: Er startet
// dann nicht über eine Aufgabe.
func (w Anmeldewege) Eintragen(laeufer, bedienfeld string) (runRueckfall bool, err error) {
	runRueckfall, err = InstallWith(w.laeufer, laeufer)
	if err != nil {
		return runRueckfall, err
	}
	if _, err = InstallWith(w.bedienfeld, bedienfeld); err != nil {
		return runRueckfall, err
	}
	return runRueckfall, w.menu.Create(bedienfeld)
}

// Entfernen nimmt beide Anmeldungen beider Programme und den Startmenü-Eintrag weg.
func (w Anmeldewege) Entfernen() error { return uninstallPair(w.laeufer, w.bedienfeld, w.menu) }

// AlteVerknuepfungEntfernen nimmt den Eintrag „JanuaPort Bedienfeld“ früherer Versionen weg.
func (w Anmeldewege) AlteVerknuepfungEntfernen() error {
	switch m := w.menu.(type) {
	case startMenuEntry:
		return m.removeAlt()
	case brokenStartMenu:
		return m.err
	}
	return nil
}

// Starten führt die Aufgabe des Läufers jetzt aus.
func (w Anmeldewege) Starten() error {
	return withTaskFolder(func(folder *ole.IDispatch) error {
		task, err := oleutil.CallMethod(folder, "GetTask", w.laeufer.name)
		if err != nil {
			return err
		}
		defer task.Clear()
		lauf, err := oleutil.CallMethod(task.ToIDispatch(), "Run", nil)
		if lauf != nil {
			lauf.Clear()
		}
		return err
	})
}
