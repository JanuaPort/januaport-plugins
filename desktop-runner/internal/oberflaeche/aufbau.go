package oberflaeche

import "encoding/json"

// Ziel benennt den gescheiterten Eintrag und bringt den Vergleichstext, der nicht aus dem Fenster kommt
// (Laufeingabe, Kontoname).
type Ziel struct {
	Eintrag        string
	Fenster        string
	Vergleich      []string
	Unvollstaendig bool // Vergleichstext von außen fehlt: Beschriftungen außerhalb der Tabelle entfallen
}

// Aufbau bildet das Feld nach Vertrag; l darf nil sein (dann ohne Elemente).
func Aufbau(t *Tabelle, l *Lesung, z Ziel) []byte { return []byte("{}") }

// EingabeTexte liefert alle Zeichenketten und Zahlen der Laufeingabe.
func EingabeTexte(raw json.RawMessage) ([]string, bool) { return nil, true }
