package oberflaeche

import (
	"math"
	"strconv"
	"strings"
)

// Die Regeln, die Suche und Ausgabe teilen: was zum Fensterrahmen gehört, wo Daten beginnen, welche Art ein
// Element hat und welche Beschriftung und Kennung wirklich die eigenen sind (SEC L2, L10).

// lage ordnet einen Knoten nach seinen Vorfahren ein.
type lage struct {
	rahmen  bool // Titelleiste, Systemmenü oder Bildlaufleiste, samt Inhalt
	inDaten bool // unter einer Liste, Tabelle, einem Baum oder Auswahlfeld
	inDok   bool // unter einem Dokument- oder Webbereich
}

// lagen setzt die Vorordnung der Lesung voraus: Ein Elternknoten steht vor seinen Kindern.
func lagen(knoten []Knoten) []lage {
	out := make([]lage, len(knoten))
	for i, k := range knoten {
		out[i].rahmen = istRahmen(k)
		if p := k.Eltern; p >= 0 && p < i {
			eltern, l := knoten[p], out[p]
			out[i].rahmen = out[i].rahmen || l.rahmen
			out[i].inDaten = l.inDaten || IstDatenbehaelter(eltern)
			out[i].inDok = l.inDok || istDokument(eltern)
		}
	}
	return out
}

func istRahmen(k Knoten) bool {
	switch k.Typ {
	case TypTitelleiste, TypBildlaufleiste, TypGreifer:
		return true
	case TypMenueleiste:
		return k.Kennung == "SystemMenuBar"
	}
	return false
}

func istDokument(k Knoten) bool {
	return k.Typ == TypDokument || k.Klasse == "Internet Explorer_Server" || strings.HasPrefix(k.Klasse, "Chrome_RenderWidgetHostHWND")
}

func art(t Typ) Art {
	switch t {
	case TypKnopf:
		return ArtKnopf
	case TypMenuepunkt:
		return ArtMenuepunkt
	case TypKontrollkaestchen:
		return ArtKontrollkaestchen
	case TypOptionsfeld:
		return ArtOptionsfeld
	case TypRegisterkarte:
		return ArtRegisterkarte
	case TypEingabefeld:
		return ArtEingabefeld
	case TypAuswahlfeld:
		return ArtAuswahlfeld
	case TypListe, TypBaum, TypTabelle:
		return ArtListe
	}
	return ArtSonstiges
}

// mitBeschriftung sind die Arten, deren Beschriftung zum Element selbst gehört.
func mitBeschriftung(a Art) bool {
	switch a {
	case ArtKnopf, ArtMenuepunkt, ArtKontrollkaestchen, ArtOptionsfeld, ArtRegisterkarte:
		return true
	}
	return false
}

// beschriftung liefert den Namen des Knotens i, soweit er ihm gehört. Windows leiht Namen vom Text davor: Ein
// Knopf, Haken oder Reiter hat keinen, wenn sein Name dem Text davor gleicht oder, bei eigenem Fensterhandle,
// nicht sein Fenstertext ist. Ein Feld trägt immer den Namen vom Text davor; ihn schützt die Tabelle.
func beschriftung(knoten []Knoten, i int) string {
	k := knoten[i]
	if !mitBeschriftung(art(k.Typ)) || k.Name == "" {
		return k.Name
	}
	if vomTextDavor(knoten, i) {
		return ""
	}
	if k.Handle != 0 && (!k.HatFenstertext || ohneUnd(k.Fenstertext) != k.Name) {
		return ""
	}
	return k.Name
}

// vomTextDavor sagt, ob der Name von i dem letzten freien Text davor im selben Elternknoten gleicht.
func vomTextDavor(knoten []Knoten, i int) bool {
	for j := i - 1; j >= 0; j-- {
		if knoten[j].Eltern == knoten[i].Eltern && knoten[j].Typ == TypText {
			return knoten[j].Name == knoten[i].Name
		}
	}
	return false
}

// ohneUnd entfernt die Kurzwahlzeichen eines Win32-Fenstertexts; "&&" steht für ein Und.
func ohneUnd(s string) string {
	teile := strings.Split(s, "&&")
	for i := range teile {
		teile[i] = strings.ReplaceAll(teile[i], "&", "")
	}
	return strings.Join(teile, "&")
}

// kennung liefert die Kennung in zulässiger Form. Eine Kennung, die nur das Fensterhandle ist (WinForms, Delphi),
// wechselt bei jedem Start und wird zur Marke.
func kennung(k Knoten) string {
	if k.Kennung == "" {
		return ""
	}
	if !kennungOk(k.Kennung) || istHandle(k.Kennung, k.Handle) {
		return Variabel
	}
	return k.Kennung
}

func istHandle(s string, h uint64) bool {
	if h == 0 {
		return false
	}
	if u, err := strconv.ParseUint(s, 10, 64); err == nil && u == h {
		return true
	}
	// Handles sind 32 Bit breit und kommen mit oder ohne Vorzeichen.
	n, err := strconv.ParseInt(s, 10, 64)
	return err == nil && n >= math.MinInt32 && n <= math.MaxUint32 && uint32(n) == uint32(h)
}

func klasse(k Knoten) string {
	if k.Klasse == "" || kennungOk(k.Klasse) {
		return k.Klasse
	}
	return Variabel
}
