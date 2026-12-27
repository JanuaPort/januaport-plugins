package setupwin

import (
	"os"
	"path/filepath"
	"time"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/platform"
)

// Einzeln sperrt eine Datei in einem privaten Ordner des Benutzers: je Windows-Konto ein Setup, über Sitzungen
// hinweg. Ein benanntes Objekt im globalen Namensraum könnte ein anderes Konto vorab belegen.
type Einzeln struct{ Ordner string }

func (e Einzeln) Belegen() (func(), bool) {
	ordner := e.Ordner
	if ordner == "" {
		lokal, err := os.UserCacheDir()
		if err != nil {
			return nil, false
		}
		ordner = filepath.Join(lokal, "JanuaPort", "setup")
	}
	frei, err := platform.SperreIn(ordner)
	if err != nil {
		return nil, false
	}
	return frei, true
}

// Uhr ist die Uhr des Rechners.
type Uhr struct{}

func (Uhr) Jetzt() time.Time         { return time.Now() }
func (Uhr) Schlafen(d time.Duration) { time.Sleep(d) }
