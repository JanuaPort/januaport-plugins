package fenster

import (
	"testing"
	"time"
)

// JanuaPort/januaport#2163: „Öffnen“ wirkt erst nach kurzer Anzeige, und nach dem Schließen folgt nicht sofort die
// nächste Linkfrage.
func TestLinkschutz(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	ms := func(n int) time.Time { return t0.Add(time.Duration(n) * time.Millisecond) }
	var s Linkschutz
	pruefe := func(schritt string, got, want bool) {
		t.Helper()
		if got != want {
			t.Error(schritt, got)
		}
	}

	pruefe("erste Frage", s.DarfFragen(ms(0)), true)
	pruefe("Öffnen ohne Anzeige", s.DarfOeffnen(ms(0)), false)
	s.Gezeigt(ms(0))
	pruefe("Öffnen sofort", s.DarfOeffnen(ms(0)), false)
	pruefe("Öffnen nach 699 ms", s.DarfOeffnen(ms(699)), false)
	pruefe("Öffnen nach 700 ms", s.DarfOeffnen(ms(700)), true)

	s.Geschlossen(ms(1000))
	pruefe("Öffnen nach dem Schließen", s.DarfOeffnen(ms(5000)), false)
	pruefe("Frage sofort danach", s.DarfFragen(ms(1000)), false)
	pruefe("Frage nach 1999 ms", s.DarfFragen(ms(2999)), false)
	pruefe("Frage nach 2 s", s.DarfFragen(ms(3000)), true)

	// Die nächste Anzeige beginnt die Wartezeit neu.
	s.Gezeigt(ms(4000))
	pruefe("zweite Anzeige, sofort", s.DarfOeffnen(ms(4100)), false)
	pruefe("zweite Anzeige, später", s.DarfOeffnen(ms(4700)), true)
}
