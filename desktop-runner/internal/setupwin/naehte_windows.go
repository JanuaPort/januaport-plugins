package setupwin

import "github.com/januaport/januaport-plugins/desktop-runner/internal/setup"

// Jeder Adapter erfüllt seine Naht.
var (
	_ setup.Dateien    = Dateien{}
	_ setup.Baum       = Baum{}
	_ setup.Prozesse   = Prozesse{}
	_ setup.Laeufer    = Laeufer{}
	_ setup.Autostart  = Autostart{}
	_ setup.AppEintrag = AppEintrag{}
	_ setup.Zustand    = Zustand{}
	_ setup.Herkunft   = Herkunft{}
	_ setup.Einzeln    = Einzeln{}
	_ setup.Uhr        = Uhr{}
)
