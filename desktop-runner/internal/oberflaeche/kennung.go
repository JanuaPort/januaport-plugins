package oberflaeche

import (
	"strconv"
	"strings"
	"unicode"
)

// ausgabeKennung liefert die Kennung, die das Gerät verlassen darf. Die Suche läuft auf dem Gerät und nutzt sie
// nicht. eigenerName ist der nicht ausgegebene Name des Elements selbst (sonst leer). Wörter der Tabelle zählen nicht
// als Treffer: Der Kern kennt sie schon.
//
// Eine Kennung aus der Tabelle steht vor jeder anderen Regel, auch vor der Handle-Marke aus kennung(): Ersetzt,
// sähe der Kern das belegte Ziel nicht.
func (f *filter) ausgabeKennung(knoten Knoten, eigenerName string) string {
	if f.kennungen[knoten.Kennung] {
		return knoten.Kennung
	}
	k := kennung(knoten)
	if k == "" || k == Variabel {
		return k
	}
	if f.unvollstaendig || datennummer(k) {
		return Variabel
	}
	eigen := map[string]bool{}
	merkeGefaltet(eigen, eigenerName)
	for _, w := range kennungWoerter(k) {
		if !f.tabellenwoerter[w] && (f.kennungVergleich[w] || eigen[w]) {
			return Variabel
		}
	}
	return k
}

// datennummer: vier Ziffern am Stück, außer die Kennung ist eine Win32-Steuerelementnummer (16 Bit).
func datennummer(k string) bool {
	_, err := strconv.ParseUint(k, 10, 16)
	return err != nil && ziffernfolge(k, 4)
}

// gefaltet schreibt Umlaute so, wie sie in einer Kennung aus ASCII-Zeichen stehen.
var gefaltet = []*strings.Replacer{
	strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss"),
	strings.NewReplacer("ä", "a", "ö", "o", "ü", "u", "ß", "ss"),
}

// merkeGefaltet legt die Wörter von s samt ihren ASCII-Schreibweisen in menge ab.
func merkeGefaltet(menge map[string]bool, s string) {
	for _, w := range woerter(s) {
		menge[w] = true
		for _, r := range gefaltet {
			menge[r.Replace(w)] = true
		}
	}
}

// kennungWoerter liefert die Teile zwischen Trennzeichen und darin die Teile an Groß-/Klein- und
// Buchstabe/Ziffer-Grenzen, je wie woerter ab drei Zeichen und klein.
func kennungWoerter(s string) []string {
	var out []string
	for _, teil := range teile(s) {
		out = append(out, woerter(teil)...)
		r, von := []rune(teil), 0
		for i := 1; i <= len(r); i++ {
			if i == len(r) || wortgrenze(r, i) {
				out = append(out, woerter(string(r[von:i]))...)
				von = i
			}
		}
	}
	return out
}

// wortgrenze liegt vor r[i]: "btnOk", "XMLDatei" (vor D), "row7", "7row".
func wortgrenze(r []rune, i int) bool {
	a, b := r[i-1], r[i]
	return unicode.IsNumber(a) != unicode.IsNumber(b) ||
		unicode.IsLower(a) && unicode.IsUpper(b) ||
		unicode.IsUpper(a) && unicode.IsUpper(b) && i+1 < len(r) && unicode.IsLower(r[i+1])
}
