package contract

import "strconv"

// Plätze für gleichzeitige Läufe (JanuaPort/januaport#2321, #2346). Die Werte
// teilen vermittler, Init, Generator und Compose-Prüfung.

// MaxPlaetze ist die technische Decke; die Zahl setzt die Compose.
const MaxPlaetze = 1000

// Der vermittler hält je Lauf Auftrag, Werkzeugantworten und Ausgabe (SEC N2):
// Sein mem_limit wächst um VermittlerJePlatz je Platz. Die ersten
// PlaetzeImSockel Läufe deckt die Reserve des Speicherschutzes wie bisher, ab
// dem nächsten zählt dort auch dieser Anteil.
const (
	VermittlerJePlatz = 128 << 20
	PlaetzeImSockel   = 8
)

// DefaultSpeicherMiB ist das mem_limit einer Sandbox ohne andere Angabe.
const DefaultSpeicherMiB = 512

// Speicherstufe nennt CPU und Arbeitsplatz zu einem Speicher je Platz
// (JanuaPort/januaport#2378). Die Liste ist fest: Generator und Hygiene prüfen
// gegen sie, freie Werte gibt es nicht.
func Speicherstufe(mib int) (cpus, workMiB int, ok bool) {
	switch mib {
	case DefaultSpeicherMiB:
		return 1, 64, true
	case 1024:
		return 2, 128, true
	case 2048:
		return 2, 256, true
	}
	return 0, 0, false
}

// ParseSpeicher nimmt genau die drei Werte in ihrer Schreibweise.
func ParseSpeicher(wert string) (int, bool) {
	n, err := strconv.Atoi(wert)
	if err != nil || strconv.Itoa(n) != wert {
		return 0, false
	}
	_, _, ok := Speicherstufe(n)
	return n, ok
}
