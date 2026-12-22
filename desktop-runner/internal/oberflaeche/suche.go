package oberflaeche

// Treffer ist ein gefundenes Element.
type Treffer struct {
	Handle   uint64
	Rechteck Rechteck
}

// Suche liefert alle Elemente, auf die jedes gesetzte Feld des Eintrags exakt passt (SEC L10). Gesucht wird nicht
// im Fensterrahmen und nicht in den Daten von Listen und Tabellen; die Marke für eine wechselnde Kennung trifft nie.
func Suche(l Lesung, e Eintrag) []Treffer {
	var out []Treffer
	wo := lagen(l.Knoten)
	for i, k := range l.Knoten {
		if i == 0 || wo[i].rahmen || wo[i].inDaten || art(k.Typ) != e.Art {
			continue
		}
		if e.Kennung != "" && (kennung(k) != e.Kennung || e.Kennung == Variabel) {
			continue
		}
		if (e.Klasse != "" && k.Klasse != e.Klasse) || (e.Beschriftung != "" && beschriftung(l.Knoten, i) != e.Beschriftung) {
			continue
		}
		out = append(out, Treffer{Handle: k.Handle, Rechteck: k.Rechteck})
	}
	return out
}
