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
	Knoten                []Knoten // Wurzel zuerst, Eltern vor Kindern, Geschwister in Fensterreihenfolge
	Vergleich             []string // Feldwerte, Listen- und Tabellenzeilen, Fenstertitel
	BaumVollstaendig      bool
	VergleichVollstaendig bool
	Hinweisfenster        bool
}

// uiaTypen ordnet die ControlType-Nummern von UI Automation (UIA_*ControlTypeId) ein.
var uiaTypen = map[int32]Typ{
	50000: TypKnopf, 50031: TypKnopf, 50011: TypMenuepunkt, 50002: TypKontrollkaestchen, 50013: TypOptionsfeld,
	50019: TypRegisterkarte, 50004: TypEingabefeld, 50003: TypAuswahlfeld, 50008: TypListe, 50023: TypBaum,
	50028: TypTabelle, 50036: TypTabelle, 50007: TypEintrag, 50024: TypEintrag, 50029: TypEintrag, 50035: TypEintrag,
	50020: TypText, 50030: TypDokument, 50032: TypFenster, 50037: TypTitelleiste, 50014: TypBildlaufleiste,
	50010: TypMenueleiste, 50027: TypGreifer,
}

// TypAusUIA ordnet einen UI-Automation-ControlType ein.
func TypAusUIA(controlType int32) Typ { return uiaTypen[controlType] }

// IstDatenbehaelter sagt, ob unter k nur Daten liegen (Listen, Tabellen, Bäume, Auswahlfelder, Einträge). Für
// Suche und Ausgabe wird darunter nicht hinabgestiegen.
func IstDatenbehaelter(k Knoten) bool {
	switch k.Typ {
	case TypListe, TypBaum, TypTabelle, TypAuswahlfeld, TypEintrag:
		return true
	}
	return false
}

// NameZaehltZumAbgleich sagt, ob der Name von k Vergleichstext ist: Fenstertitel und alles in Datenbehältern.
func NameZaehltZumAbgleich(k Knoten, inDaten bool) bool {
	return inDaten || k.Typ == TypFenster || k.Typ == TypTitelleiste
}
