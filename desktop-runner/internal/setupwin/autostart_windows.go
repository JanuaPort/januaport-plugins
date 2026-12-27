package setupwin

import (
	"github.com/januaport/januaport-plugins/desktop-runner/internal/platform"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/setup"
)

// Autostart sind die Anmeldewege von install und uninstall.
type Autostart struct{}

func (Autostart) Lesen() (setup.AutostartStand, error) {
	w, err := platform.NeueAnmeldewege()
	if err != nil {
		return setup.AutostartStand{}, err
	}
	exe, aufgabe, err := w.Stand()
	return setup.AutostartStand{Laeufer: exe, UeberAufgabe: aufgabe}, err
}

func (Autostart) Schnappschuss() (func() error, error) {
	w, err := platform.NeueAnmeldewege()
	if err != nil {
		return nil, err
	}
	return w.Schnappschuss()
}

func (Autostart) Eintragen(laeufer, bedienfeld string) (bool, error) {
	w, err := platform.NeueAnmeldewege()
	if err != nil {
		return false, err
	}
	return w.Eintragen(laeufer, bedienfeld)
}

func (Autostart) AlteVerknuepfungEntfernen() error {
	w, err := platform.NeueAnmeldewege()
	if err != nil {
		return err
	}
	return w.AlteVerknuepfungEntfernen()
}

func (Autostart) Entfernen() error {
	w, err := platform.NeueAnmeldewege()
	if err != nil {
		return err
	}
	return w.Entfernen()
}
