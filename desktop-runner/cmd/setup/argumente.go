// Das Setup des Läufers (JanuaPort/januaport#2136, Paket B): installiert, aktualisiert und entfernt ihn für ein
// Windows-Konto ohne Adminrechte. Der Ablauf liegt in internal/setup, die Windows-Seite in internal/setupwin.
package main

import "github.com/januaport/januaport-plugins/desktop-runner/internal/setup"

// aufruf ordnet die Argumente einer Aufrufart zu; alles andere ist ein Fehler.
func aufruf(args []string) (setup.Modus, bool) {
	switch {
	case len(args) == 0:
		return setup.Sichtbar, true
	case len(args) == 1 && args[0] == "still":
		return setup.Still, true
	case args[0] != setup.ArgumentEntfernen:
	case len(args) == 1:
		return setup.Entfernen, true
	case len(args) == 2 && args[1] == "still":
		return setup.EntfernenStill, true
	case len(args) == 3 && args[1] == "still" && args[2] == "kopplung":
		return setup.EntfernenStillKopplung, true
	}
	return 0, false
}
