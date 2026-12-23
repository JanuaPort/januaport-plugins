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
	if f.enthaeltWort(k, f.kennungVergleich) || f.enthaeltWort(k, eigen) {
		return Variabel
	}
	return k
}

// enthaeltWort findet ein Abgleichwort ab fünf Zeichen auch dort, wo die Kennung keine oder eine andere Wortgrenze hat
// ("btnmustermann", "btnMcDonald"). Kürzere Wörter träfen zu oft zufällig.
func (f *filter) enthaeltWort(k string, menge map[string]bool) bool {
	k = strings.ToLower(strings.Join(teile(k), ""))
	for w := range menge {
		if len([]rune(w)) >= 5 && !f.tabellenwoerter[w] && strings.Contains(k, w) {
			return true
		}
	}
	return false
}

// datennummer: vier Ziffern am Stück, außer die Kennung ist eine Win32-Steuerelementnummer (16 Bit).
func datennummer(k string) bool {
	_, err := strconv.ParseUint(k, 10, 16)
	return err != nil && ziffernfolge(k, 4)
}

// umlaute schreibt deutsche Umlaute aus; grundbuchstaben lässt bei jedem Buchstaben das Zeichen weg. Beide Formen
// kommen in Kennungen aus ASCII-Zeichen vor.
var (
	umlaute = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue",
		"a\u0308", "ae", "o\u0308", "oe", "u\u0308", "ue")
	grundbuchstaben = grundbuchstabenErsetzer()
)

var mitZeichen = map[string]string{
	"a": "àáâãäåāăąǎ",
	"c": "çćĉċč",
	"d": "ďđð",
	"e": "èéêëēĕėęě",
	"g": "ĝğġģ",
	"h": "ĥħ",
	"i": "ìíîïĩīĭįǐı",
	"j": "ĵ",
	"k": "ķ",
	"l": "ĺļľł",
	"n": "ñńņň",
	"o": "òóôõöōŏőǒø",
	"r": "ŕŗř",
	"s": "śŝşšș",
	"t": "ţťțŧ",
	"u": "ùúûüũūŭůűųǔ",
	"w": "ŵ",
	"y": "ýÿŷ",
	"z": "źżž",
}

func grundbuchstabenErsetzer() *strings.Replacer {
	paare := []string{"ß", "ss", "æ", "ae", "œ", "oe", "þ", "th"}
	for grund, zeichen := range mitZeichen {
		for _, z := range zeichen {
			paare = append(paare, string(z), grund)
		}
	}
	return strings.NewReplacer(paare...)
}

// grundform nimmt Zeichen von den Buchstaben, auch solche, die als eigenes Unicode-Zeichen folgen.
func grundform(w string) string {
	return grundbuchstaben.Replace(strings.Map(func(r rune) rune {
		if unicode.IsMark(r) {
			return -1
		}
		return r
	}, w))
}

// merkeGefaltet legt die Wörter von s samt ihren ASCII-Schreibweisen in menge ab.
func merkeGefaltet(menge map[string]bool, s string) {
	for _, w := range woerter(s) {
		menge[w] = true
		menge[grundform(w)] = true
		menge[grundform(umlaute.Replace(w))] = true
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
