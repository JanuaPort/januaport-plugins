package fenster

import "time"

// Linkschutz entscheidet über die Linkfrage. Die Zeit kommt vom Aufrufer.
type Linkschutz struct{}

func (s *Linkschutz) DarfFragen(time.Time) bool  { return true }
func (s *Linkschutz) Gezeigt(time.Time)          {}
func (s *Linkschutz) DarfOeffnen(time.Time) bool { return true }
func (s *Linkschutz) Geschlossen(time.Time)      {}
