package fenster

import "time"

// MaxEingabeAlter ist das höchste Alter der letzten echten Eingabe (Maus, Tastatur), bei dem ein Klick als Geste
// des Menschen gilt (#1649 A). Der Läufer prüft denselben Wert noch einmal selbst.
const MaxEingabeAlter = 3 * time.Second

// Geste ist der Nachweis, dass ein Mensch eben vor dem Fenster der App etwas bedient hat. Sie hat drei Nähte, damit
// der Nachweis ohne Windows prüfbar bleibt: Vordergrund (das Fenster dieser App hat den Fokus des Benutzers), Alter
// der letzten Eingabe (GetLastInputInfo) und die Zeit seit der Aktivierung des Fensters. Eine fehlende Naht ist nie
// scharf (deny by default).
type Geste struct {
	Vordergrund  func() bool
	EingabeAlter func() (time.Duration, error)
	// SeitAktivierung ist die Zeit seit der letzten Aktivierung des App-Fensters; false: keine beobachtet.
	SeitAktivierung func() (time.Duration, bool)
}

// Scharf gilt nur, wenn das Fenster im Vordergrund ist, die letzte Eingabe höchstens MaxEingabeAlter alt und nicht
// negativ ist und NACH der Aktivierung des Fensters lag (lastInput > activatedAt, also Alter streng kleiner als die
// Zeit seit der Aktivierung). Den Vordergrund prüft sie zuerst: Ein Fenster im Hintergrund liest nie die Eingabezeit.
// Die Eingabe, die das Fenster erst aktiviert hat, zählt nicht als Absicht gegenüber dem Knopf.
func (g Geste) Scharf() bool {
	if g.Vordergrund == nil || g.EingabeAlter == nil || g.SeitAktivierung == nil || !g.Vordergrund() {
		return false
	}
	alter, err := g.EingabeAlter()
	if err != nil || alter < 0 || alter > MaxEingabeAlter {
		return false
	}
	seit, ok := g.SeitAktivierung()
	return ok && seit >= 0 && alter < seit
}
