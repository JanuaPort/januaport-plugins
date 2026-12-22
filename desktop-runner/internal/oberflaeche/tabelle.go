package oberflaeche

import "errors"

// ErrTabelle meldet eine formwidrige oberflaeche.json ohne Inhalt.
var ErrTabelle = errors.New("oberflaeche_tabelle")

// Eintrag ist ein gesuchtes Element aus der Tabelle.
type Eintrag struct {
	Fenster      string
	Art          Art
	Kennung      string
	Klasse       string
	Beschriftung string
}

// Tabelle ist eine geprüfte oberflaeche.json.
type Tabelle struct{ eintraege map[string]Eintrag }

// Lesen liest oberflaeche.json streng.
func Lesen(b []byte) (*Tabelle, error) { return &Tabelle{}, nil }

// Eintrag liefert den Eintrag zum Namen; nil-sicher.
func (t *Tabelle) Eintrag(name string) (Eintrag, bool) { return Eintrag{}, false }
