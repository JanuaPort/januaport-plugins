package contract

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
