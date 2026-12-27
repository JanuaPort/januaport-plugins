package setupwin

import (
	"errors"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/pipe"
)

// firma ist der Name, auf den unsere Programme signiert sind.
const firma = "JanuaPort GmbH"

// Herkunft prüft alte Programme, bevor sie gelöscht werden.
type Herkunft struct{}

// UnsereSignatur: gültig signiert (WinVerifyTrust) und auf unsere Firma ausgestellt.
func (Herkunft) UnsereSignatur(datei string) (bool, error) {
	name, err := pipe.Unterzeichner(datei)
	if err != nil {
		return false, err
	}
	return unsereFirma(name), nil
}

// LokalesLaufwerk gilt nach dem Auflösen von Verweisen; auf einem Netzlaufwerk wird dafür nichts gelesen.
func (Herkunft) LokalesLaufwerk(pfad string) (bool, error) {
	_, err := aufloesen(pfad)
	if errors.Is(err, errNetz) {
		return false, nil
	}
	return err == nil, err
}

func unsereFirma(name string) bool { return name == firma }
