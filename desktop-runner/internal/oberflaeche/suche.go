package oberflaeche

// Treffer ist ein gefundenes Element.
type Treffer struct {
	Handle   uint64
	Rechteck Rechteck
}

// Suche liefert alle Elemente, auf die jedes gesetzte Feld des Eintrags exakt passt.
func Suche(l Lesung, e Eintrag) []Treffer { return nil }
