package client

import (
	"bytes"
	"encoding/json"
	"strings"
	"unicode"
)

// Die Eingabefelder eines Skripts, wie der Kern sie aus dem Schema ableitet (JanuaPort/januaport#2202). Gelesen wird
// nachsichtig, aber nie so, dass ein unverstandenes Pflichtfeld stillschweigend fehlt: Dann ist das Skript hier nicht
// startbar.

const (
	maxFelder        = 20
	maxFeldWerte     = 50
	maxFeldWert      = 2048      // Bytes einer Vorgabe oder eines Auswahlwerts
	maxEingabeBytes  = 256 << 10 // wie der Kern
	maxFeldNameBytes = 256
)

// PCFeld ist ein Eingabefeld. Vorgabe und Werte bleiben rohes JSON, damit eine Zahl als Zahl zurückgeht.
type PCFeld struct {
	Name, Titel, Hilfe, Art string
	Pflicht                 bool
	Vorgabe                 json.RawMessage
	Werte                   []json.RawMessage
	Min, Max                string
	MaxLaenge               *int
}

type feldKoerper struct {
	Name      string            `json:"name"`
	Titel     string            `json:"titel"`
	Hilfe     string            `json:"hilfe"`
	Art       string            `json:"art"`
	Pflicht   bool              `json:"pflicht"`
	Vorgabe   json.RawMessage   `json:"vorgabe"`
	Werte     []json.RawMessage `json:"werte"`
	Min       json.Number       `json:"min"`
	Max       json.Number       `json:"max"`
	MaxLaenge *int              `json:"max_laenge"`
}

// pcFelder liest die Felder. sperrt: Ein Pflichtfeld ist unverständlich, das Skript startet hier nicht. Ein
// unverständliches freiwilliges Feld fällt weg.
func pcFelder(roh json.RawMessage) (felder []PCFeld, sperrt bool) {
	if len(roh) == 0 || string(roh) == "null" {
		return nil, false
	}
	var liste []json.RawMessage
	if json.Unmarshal(roh, &liste) != nil {
		return nil, true
	}
	namen := map[string]bool{}
	pflicht := 0
	for _, r := range liste {
		f, gueltig := pcFeld(r)
		switch {
		case gueltig && namen[f.Name]:
			return nil, true
		case gueltig:
			namen[f.Name] = true
			felder = append(felder, f)
			if f.Pflicht {
				pflicht++
			}
		case feldPflicht(r):
			return nil, true
		}
	}
	if pflicht > maxFelder {
		return nil, true
	}
	return ohneUeberzaehlige(felder, maxFelder-pflicht), false
}

// ohneUeberzaehlige lässt höchstens frei freiwillige Felder stehen, in ihrer Reihenfolge.
func ohneUeberzaehlige(felder []PCFeld, frei int) []PCFeld {
	var out []PCFeld
	for _, f := range felder {
		if !f.Pflicht {
			if frei == 0 {
				continue
			}
			frei--
		}
		out = append(out, f)
	}
	return out
}

// feldPflicht: Ist nicht einmal das zu lesen, gilt das Feld als Pflichtfeld.
func feldPflicht(roh json.RawMessage) bool {
	var f struct {
		Pflicht bool `json:"pflicht"`
	}
	return json.Unmarshal(roh, &f) != nil || f.Pflicht
}

func pcFeld(roh json.RawMessage) (PCFeld, bool) {
	var k feldKoerper
	if json.Unmarshal(roh, &k) != nil || !feldName(k.Name) || k.MaxLaenge != nil && *k.MaxLaenge < 0 {
		return PCFeld{}, false
	}
	f := PCFeld{Name: k.Name, Titel: k.Titel, Hilfe: k.Hilfe, Art: k.Art, Pflicht: k.Pflicht,
		Min: string(k.Min), Max: string(k.Max), MaxLaenge: k.MaxLaenge}
	if len(k.Vorgabe) > 0 && string(k.Vorgabe) != "null" {
		if !einfacherWert(k.Vorgabe) {
			return PCFeld{}, false
		}
		f.Vorgabe = k.Vorgabe
	}
	switch k.Art {
	case "text", "zahl", "ganzzahl", "ja_nein":
		return f, true
	case "auswahl":
		if len(k.Werte) == 0 || len(k.Werte) > maxFeldWerte {
			return PCFeld{}, false
		}
		for _, w := range k.Werte {
			if !einfacherWert(w) || string(w) == "true" || string(w) == "false" {
				return PCFeld{}, false
			}
		}
		f.Werte = k.Werte
		return f, true
	}
	return PCFeld{}, false
}

// feldName: Der Name ist zugleich Schlüssel und Anzeige. Wie der Kern nimmt das Fenster keinen mit Steuer- oder
// Richtungszeichen.
func feldName(n string) bool {
	return n != "" && len(n) <= maxFeldNameBytes && !strings.ContainsFunc(n, func(r rune) bool {
		return unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Bidi_Control, unicode.Zl, unicode.Zp)
	})
}

// einfacherWert: Text, Zahl oder Wahrheitswert in der Größengrenze.
func einfacherWert(roh json.RawMessage) bool {
	t := bytes.TrimSpace(roh)
	return len(t) > 0 && len(t) <= maxFeldWert && t[0] != '{' && t[0] != '[' && string(t) != "null"
}

// pcEingabe: ein JSON-Objekt ohne doppelte Schlüssel, höchstens so groß, wie der Kern es annimmt.
func pcEingabe(roh json.RawMessage) bool {
	if len(roh) > maxEingabeBytes {
		return false
	}
	c, err := canonical(roh)
	return err == nil && len(c) > 0 && c[0] == '{'
}
