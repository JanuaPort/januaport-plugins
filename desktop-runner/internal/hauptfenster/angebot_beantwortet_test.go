package hauptfenster

import (
	"testing"
	"time"
)

// D8/D4 (#2136 A2, SEC-R4 Q4): Liefert der Kern ein schon beantwortetes Angebot noch einmal, wird nicht neu gefragt.
func TestBeantwortetesAngebotFragtNichtNochmal(t *testing.T) {
	w := bereit(t, mitPlan())
	a := kiAngebot("A9")
	w.setzeAngebot(a)
	w.frageAn("A9")
	w.c.Antwort("A9", false)
	w.setzeAngebot(a)
	time.Sleep(300 * time.Millisecond)
	w.c.mu.Lock()
	offen := w.c.sitz.gezeigt
	w.c.mu.Unlock()
	if offen != nil {
		t.Fatal("abgelehntes Angebot steht wieder da")
	}
}
