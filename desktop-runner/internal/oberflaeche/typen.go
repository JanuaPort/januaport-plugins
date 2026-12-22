// Package oberflaeche ist die reine Fachlogik zum Fensteraufbau (JanuaPort/januaport#1919 D1): Tabelle
// oberflaeche.json, Suche, Filter und Ausgabe nach Vertrag. Kein Windows, kein client, kein platform.
package oberflaeche

// Grenzen aus Vertrag und SEC L1–L3, L10.
const (
	MaxTabelleBytes = 64 << 10
	MaxEintraege    = 200
	MaxElemente     = 300
	MaxAufbauBytes  = 32 << 10
	MaxBeschriftung = 60
	MaxKennung      = 128
)

// Marken im Aufbau.
const (
	Variabel = "[variabel]"
	Entfernt = "[Beschriftung entfernt]"
)

// Art ist die Elementart in Tabelle und Aufbau.
type Art string

const (
	ArtKnopf             Art = "knopf"
	ArtMenuepunkt        Art = "menuepunkt"
	ArtKontrollkaestchen Art = "kontrollkaestchen"
	ArtOptionsfeld       Art = "optionsfeld"
	ArtRegisterkarte     Art = "registerkarte"
	ArtEingabefeld       Art = "eingabefeld"
	ArtAuswahlfeld       Art = "auswahlfeld"
	ArtListe             Art = "liste"
	ArtSonstiges         Art = "sonstiges"
)

// Typ ist die grobe Elementklasse eines gelesenen Knotens.
type Typ int

const (
	TypSonstiges Typ = iota
	TypFenster
	TypKnopf
	TypMenuepunkt
	TypKontrollkaestchen
	TypOptionsfeld
	TypRegisterkarte
	TypEingabefeld
	TypAuswahlfeld
	TypListe
	TypBaum
	TypTabelle
	TypEintrag
	TypText
	TypDokument
	TypTitelleiste
	TypBildlaufleiste
	TypMenueleiste
	TypGreifer
)

// Rechteck in Bildschirmkoordinaten (physische Pixel).
type Rechteck struct{ Links, Oben, Rechts, Unten int32 }

// Knoten ist ein roh gelesenes Element. Name ist der von Windows gemeldete Name, der geliehen sein kann.
type Knoten struct {
	Eltern         int // Index des Elternknotens, -1 für die Wurzel
	Typ            Typ
	Name           string
	Kennung        string
	Klasse         string
	Framework      string
	Handle         uint64
	Fenstertext    string // eigener Fenstertext, nie bei Eingabefeldern
	HatFenstertext bool
	Rechteck       Rechteck
}

// Lesung ist ein Lesevorgang eines Fensters. Vergleich verlässt die Fachlogik nie.
type Lesung struct {
	Knoten                []Knoten // Vorordnung, Wurzel zuerst
	Vergleich             []string // Feldwerte, Listen- und Tabellenzeilen, Fenstertitel
	BaumVollstaendig      bool
	VergleichVollstaendig bool
	Hinweisfenster        bool
}

// TypAusUIA ordnet einen UI-Automation-ControlType ein.
func TypAusUIA(controlType int32) Typ { return TypSonstiges }

// IstDatenbehaelter sagt, ob unter k nur Daten liegen (Listen, Tabellen, Bäume, Auswahlfelder, Einträge).
func IstDatenbehaelter(k Knoten) bool { return false }

// NameZaehltZumAbgleich sagt, ob der Name von k Vergleichstext ist.
func NameZaehltZumAbgleich(k Knoten, inDaten bool) bool { return false }
