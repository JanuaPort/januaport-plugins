package fenster

import "time"

const (
	// OeffnenWartezeit: So lange nach dem Anzeigen der Linkfrage wirkt „Öffnen“ nicht, damit ein Klick, der noch
	// der App galt (zweiter Klick eines Doppelklicks), nichts öffnet. Dieselbe Frist gilt für beide Knöpfe der
	// Rückfrage zu Fernstart und Termin.
	OeffnenWartezeit = 700 * time.Millisecond
	// LinkPause: So lange nach dem Schließen der Linkfrage erscheint keine neue.
	LinkPause = 2 * time.Second
)

// Linkschutz entscheidet über die Linkfrage. Die Zeit kommt vom Aufrufer; der Nullwert hat noch nichts gezeigt.
type Linkschutz struct{ gezeigt, geschlossen time.Time }

// DarfFragen sagt, ob eine neue Linkfrage erscheinen darf.
func (s *Linkschutz) DarfFragen(jetzt time.Time) bool {
	return s.geschlossen.IsZero() || jetzt.Sub(s.geschlossen) >= LinkPause
}

// Gezeigt merkt, wann die Linkfrage erschienen ist.
func (s *Linkschutz) Gezeigt(jetzt time.Time) { s.gezeigt = jetzt }

// DarfOeffnen sagt, ob „Öffnen“ schon wirkt. Ohne angezeigte Frage nie.
func (s *Linkschutz) DarfOeffnen(jetzt time.Time) bool {
	return !s.gezeigt.IsZero() && jetzt.Sub(s.gezeigt) >= OeffnenWartezeit
}

// Geschlossen beendet die angezeigte Frage, auf welchem Weg auch immer.
func (s *Linkschutz) Geschlossen(jetzt time.Time) { s.gezeigt, s.geschlossen = time.Time{}, jetzt }
