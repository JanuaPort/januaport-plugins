package laufkern

// Ausgang des ETL-Stroms (Fassung 3, Feld `stream`). Nur `fertig` heißt: Der
// Strom endete mit dem Endsatz `fertig` des Gateways.
const (
	StreamFertig      = "fertig"
	StreamAbgebrochen = "abgebrochen"
	StreamGeschlossen = "geschlossen"
	StreamGrenze      = "grenze"
	StreamVertrag     = "vertrag"
	StreamAbgewiesen  = "abgewiesen"
)

// StreamReport ist das Feld `stream` im Lauf-Ergebnis (Fassung 3): Status und
// Zähler des vermittlers, nie Inhalte. Es steht nur, wenn der Lauf einen Strom
// geöffnet oder versucht hat.
type StreamReport struct {
	Status string `json:"status"`
	Bytes  int64  `json:"bytes"`
	Zeilen int64  `json:"zeilen"`
}
