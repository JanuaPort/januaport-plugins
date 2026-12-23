package oberflaeche

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode"
)

// Ziel benennt den gescheiterten Eintrag und bringt den Vergleichstext, der nicht aus dem Fenster kommt
// (Laufeingabe, Kontoname).
type Ziel struct {
	Eintrag        string
	Fenster        string
	Vergleich      []string
	Unvollstaendig bool // Vergleichstext von außen fehlt: Beschriftungen außerhalb der Tabelle entfallen
}

type aufbau struct {
	Version        int       `json:"version"`
	Eintrag        string    `json:"eintrag"`
	Fenster        string    `json:"fenster"`
	Hinweisfenster bool      `json:"hinweisfenster"`
	Elemente       []element `json:"elemente"`
}

type element struct {
	Nummer       int    `json:"nummer"`
	Art          Art    `json:"art"`
	Kennung      string `json:"kennung"`
	Klasse       string `json:"klasse"`
	Beschriftung string `json:"beschriftung,omitempty"`
}

// Aufbau bildet das Feld nach Vertrag (testdata/aufbau); l darf nil sein (dann ohne Elemente). Ein unvollständig
// gelesenes oder zu großes Fenster und eine gesuchte Art im Dokument- oder Webbereich liefern eine leere Liste: Ein
// Aufbau, in dem etwas fehlt, täuschte vor, das Element sei weg.
func Aufbau(t *Tabelle, l *Lesung, z Ziel) []byte {
	a := aufbau{Version: 1, Eintrag: z.Eintrag, Fenster: z.Fenster, Elemente: []element{}}
	if a.Eintrag == "" || a.Fenster == "" {
		a.Eintrag, a.Fenster = "", ""
	}
	if l != nil {
		a.Hinweisfenster = l.Hinweisfenster
		if e, ok := t.Eintrag(z.Eintrag); l.BaumVollstaendig && !(ok && imDokument(l, e.Art)) {
			if e := neuerFilter(t, l, z).elemente(l); len(e) <= MaxElemente {
				a.Elemente = e
			}
		}
	}
	raw, _ := json.Marshal(a)
	if len(raw) > MaxAufbauBytes {
		a.Elemente = []element{}
		raw, _ = json.Marshal(a)
	}
	return raw
}

// imDokument sagt, ob ein Element der Art in einem Dokument- oder Webbereich liegt: Die Suche sieht es, die Ausgabe
// nie (SEC P2).
func imDokument(l *Lesung, a Art) bool {
	wo := lagen(l.Knoten)
	for i, k := range l.Knoten {
		if wo[i].inDok && !wo[i].rahmen && art(k.Typ) == a {
			return true
		}
	}
	return false
}

// filter entscheidet, welcher Text das Gerät verlassen darf (SEC L2). Die Vergleichswörter bleiben in ihm.
type filter struct {
	texte, feldnamen map[string]bool // wörtlich in der Tabelle: aller Arten bzw. der Eingabefelder
	woerter          map[string]bool
	unvollstaendig   bool
	// Für Kennungen: wörtlich in der Tabelle, Wörter der Tabelle und woerter samt ASCII-Schreibweisen.
	kennungen, tabellenwoerter, kennungVergleich map[string]bool
}

func neuerFilter(t *Tabelle, l *Lesung, z Ziel) *filter {
	f := &filter{texte: map[string]bool{}, feldnamen: map[string]bool{}, woerter: map[string]bool{},
		unvollstaendig: z.Unvollstaendig || !l.VergleichVollstaendig,
		kennungen:      map[string]bool{}, tabellenwoerter: map[string]bool{}, kennungVergleich: map[string]bool{}}
	if t != nil {
		for _, e := range t.eintraege {
			for _, s := range []string{e.Kennung, e.Beschriftung, e.Fenster} {
				for _, w := range kennungWoerter(s) {
					f.tabellenwoerter[w] = true
				}
			}
			if e.Kennung != "" {
				f.kennungen[e.Kennung] = true
			}
			if e.Beschriftung == "" {
				continue
			}
			f.texte[e.Beschriftung] = true
			if e.Art == ArtEingabefeld {
				f.feldnamen[e.Beschriftung] = true
			}
		}
	}
	quellen := append(append([]string{}, l.Vergleich...), z.Vergleich...)
	wo := lagen(l.Knoten)
	for i, k := range l.Knoten {
		// Die Wurzel ist das gelesene Fenster: Ihr Name ist der Titel, welchen Typ Windows auch meldet (SEC P1).
		if i == 0 || NameZaehltZumAbgleich(k, wo[i].inDaten) {
			quellen = append(quellen, k.Name)
		}
	}
	for _, q := range quellen {
		for _, w := range woerter(q) {
			f.woerter[w] = true
		}
		merkeGefaltet(f.kennungVergleich, q)
	}
	return f
}

// elemente listet die Bedienelemente ohne Fensterrahmen, freien Text und den Inhalt von Listen, Tabellen und
// Dokumenten. Im Hinweisfenster behält nur ein Knopf Text und Kennung.
func (f *filter) elemente(l *Lesung) []element {
	out := []element{}
	wo := lagen(l.Knoten)
	for i, k := range l.Knoten {
		if i == 0 || wo[i].rahmen || wo[i].inDaten || wo[i].inDok || k.Typ == TypText || k.Typ == TypEintrag {
			continue
		}
		e := element{Nummer: len(out) + 1, Art: art(k.Typ), Kennung: kennung(k), Klasse: klasse(k)}
		stumm := l.Hinweisfenster && e.Art != ArtKnopf
		if stumm {
			e.Kennung = ""
		}
		e.Beschriftung = f.text(e.Art, beschriftung(l.Knoten, i), stumm)
		// Ein nicht ausgegebener eigener Name zählt für die Kennung mit. Felder, Listen und Ähnliches tragen den
		// Text davor als Namen; er ist freier Text und zählt wie überall nicht (Vertrag testdata/filter).
		eigen := ""
		if e.Beschriftung != k.Name && (mitBeschriftung(e.Art) || !vomTextDavor(l.Knoten, i)) {
			eigen = k.Name
		}
		e.Kennung = f.ausgabeKennung(e.Kennung, eigen)
		out = append(out, e)
	}
	return out
}

// text ist die einzige Stelle, an der eine Beschriftung das Gerät verlassen darf. Was wörtlich in der Tabelle steht,
// kennt der Kern schon und ist von Form-, Ziffern-, Adressregel und Abgleich ausgenommen. Ein Feldname ist nur
// so zulässig, weil Windows ihn vom Text davor nimmt.
func (f *filter) text(a Art, s string, stumm bool) string {
	bekannt := f.texte
	if a == ArtEingabefeld {
		bekannt = f.feldnamen
	}
	switch {
	case s == "":
		return ""
	case stumm:
		return Entfernt
	case suchbar(a) && bekannt[s]:
		return s
	case !mitBeschriftung(a) || !beschriftungForm(s) || ziffernfolge(s, 3) || adresse(s) || f.unvollstaendig || f.trifft(s):
		return Entfernt
	}
	return s
}

func (f *filter) trifft(s string) bool {
	for _, w := range woerter(s) {
		if f.woerter[w] {
			return true
		}
	}
	return false
}

// teile zerlegt s an allem, was weder Buchstabe noch Ziffer noch Markierung ist.
func teile(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.IsMark(r)
	})
}

// woerter liefert die Wörter ab drei Zeichen ohne Unterschied zwischen Groß und Klein.
func woerter(s string) []string {
	var out []string
	for _, w := range teile(s) {
		if len([]rune(w)) >= 3 {
			out = append(out, strings.ToLower(strings.ToUpper(w)))
		}
	}
	return out
}

// ziffernfolge: stellen Ziffern am Stück können eine Kunden- oder Belegnummer sein.
func ziffernfolge(s string, stellen int) bool {
	n := 0
	for _, r := range s {
		if !unicode.IsNumber(r) {
			n = 0
			continue
		}
		if n++; n == stellen {
			return true
		}
	}
	return false
}

var (
	// getarnt ersetzt ähnlich aussehende Zeichen, die Adressen verbergen (wie der Kern).
	getarnt = strings.NewReplacer("\uff0e", ".", "\u3002", ".", "\uff61", ".", "\u2024", ".", "\ufe52", ".",
		"\uff20", "@", "\uff0f", "/", "\uff1a", ":", "[.]", ".", "(.)", ".", "[dot]", ".", "(dot)", ".")
	// adressen: mindestens so streng wie der Kern; dazu jeder Klammeraffe und jeder Pfad mit Rückstrich.
	adressen = regexp.MustCompile(`(?i)@|://|\\|\bwww\.|\b(?:mailto|javascript|data|file|tel|vbscript):|` +
		`\b\d{1,3}(?:\.\d{1,3}){3}\b|[\p{L}\p{N}]\.\p{L}{2,}`)
)

func adresse(s string) bool { return adressen.MatchString(getarnt.Replace(s)) }

// EingabeTexte liefert alle Zeichenketten und Zahlen der Laufeingabe; false heißt: nicht lesbar.
func EingabeTexte(raw json.RawMessage) ([]string, bool) {
	if len(raw) == 0 {
		return nil, true
	}
	d := json.NewDecoder(strings.NewReader(string(raw)))
	d.UseNumber()
	var v any
	if d.Decode(&v) != nil {
		return nil, false
	}
	var out []string
	var lauf func(any)
	lauf = func(v any) {
		switch x := v.(type) {
		case string:
			out = append(out, x)
		case json.Number:
			out = append(out, x.String())
		case []any:
			for _, y := range x {
				lauf(y)
			}
		case map[string]any:
			for _, y := range x {
				lauf(y)
			}
		}
	}
	lauf(v)
	return out, true
}
