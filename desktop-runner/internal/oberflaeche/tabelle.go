package oberflaeche

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ErrTabelle meldet eine formwidrige oberflaeche.json ohne Inhalt.
var ErrTabelle = errors.New("oberflaeche_tabelle")

var (
	// name gilt für Eintrags- und Fensternamen. Ein Fenstername ist logisch, nie ein Fenstertitel.
	name = regexp.MustCompile(`^[a-z][a-z0-9_]{0,47}$`)
	// kennungZeichen ist die feste Zeichenmenge von Kennung und Klasse.
	kennungZeichen = regexp.MustCompile(`^[A-Za-z0-9_.:-]+$`)
)

// Eintrag ist ein gesuchtes Element aus der Tabelle.
type Eintrag struct {
	Fenster      string
	Art          Art
	Kennung      string
	Klasse       string
	Beschriftung string
}

// Tabelle ist eine geprüfte oberflaeche.json.
type Tabelle struct{ eintraege map[string]Eintrag }

// Eintrag liefert den Eintrag zum Namen; nil-sicher.
func (t *Tabelle) Eintrag(n string) (Eintrag, bool) {
	if t == nil {
		return Eintrag{}, false
	}
	e, ok := t.eintraege[n]
	return e, ok
}

// Lesen liest oberflaeche.json streng, mit denselben Regeln wie der Kern (testdata/tabelle): jeder Schlüssel
// bekannt und nur einmal, nichts nach dem Objekt, ein optionales Feld fehlt, statt leer oder null zu sein.
func Lesen(b []byte) (*Tabelle, error) {
	t := &Tabelle{eintraege: map[string]Eintrag{}}
	pflicht := 0
	ok := len(b) <= MaxTabelleBytes && utf8.Valid(b) && json.Valid(b) && objekt(b, func(k string, v json.RawMessage) bool {
		pflicht++
		switch k {
		case "version":
			return string(v) == "1"
		case "elemente":
			return t.eintraegeLesen(v)
		}
		return false
	})
	if !ok || pflicht != 2 {
		return nil, ErrTabelle
	}
	return t, nil
}

func (t *Tabelle) eintraegeLesen(raw json.RawMessage) bool {
	return objekt(raw, func(n string, v json.RawMessage) bool {
		if len(t.eintraege) >= MaxEintraege || !name.MatchString(n) {
			return false
		}
		e, ok := eintragLesen(v)
		t.eintraege[n] = e
		return ok
	})
}

func eintragLesen(raw json.RawMessage) (Eintrag, bool) {
	var e Eintrag
	ok := objekt(raw, func(k string, v json.RawMessage) bool {
		var s string
		if len(v) == 0 || v[0] != '"' || json.Unmarshal(v, &s) != nil || s == "" {
			return false
		}
		switch k {
		case "fenster":
			e.Fenster = s
			return name.MatchString(s)
		case "art":
			e.Art = Art(s)
			return suchbar(e.Art)
		case "kennung":
			e.Kennung = s
			return kennungOk(s)
		case "klasse":
			e.Klasse = s
			return kennungOk(s)
		case "beschriftung":
			e.Beschriftung = s
			return beschriftungForm(s)
		}
		return false
	})
	return e, ok && e.Fenster != "" && e.Art != "" && (e.Kennung != "" || e.Beschriftung != "")
}

// suchbar sind die sechs Arten der Tabelle; Auswahlfeld, Liste und Sonstiges stehen nur im Aufbau.
func suchbar(a Art) bool {
	return mitBeschriftung(a) || a == ArtEingabefeld
}

func kennungOk(s string) bool {
	return len(s) <= MaxKennung && kennungZeichen.MatchString(s)
}

// beschriftungForm: einzeilig, höchstens MaxBeschriftung Zeichen, ohne Steuer-, Format- und Bidi-Zeichen, nicht
// nur Leerraum. U+FFFD steht für kaputte Kodierung, und die Marke des Filters ist keine Beschriftung.
func beschriftungForm(s string) bool {
	if utf8.RuneCountInString(s) > MaxBeschriftung || strings.TrimSpace(s) == "" || s == Entfernt {
		return false
	}
	return !strings.ContainsFunc(s, func(r rune) bool {
		return r == utf8.RuneError || unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp)
	})
}

// objekt liest genau ein Objekt, jeden Schlüssel höchstens einmal; encoding/json allein nähme Doppelte an.
func objekt(raw []byte, feld func(string, json.RawMessage) bool) bool {
	d := json.NewDecoder(bytes.NewReader(raw))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return false
	}
	gesehen := map[string]bool{}
	for d.More() {
		t, err := d.Token()
		k, istText := t.(string)
		if err != nil || !istText || gesehen[k] {
			return false
		}
		gesehen[k] = true
		var v json.RawMessage
		if d.Decode(&v) != nil || !feld(k, v) {
			return false
		}
	}
	if t, err := d.Token(); err != nil || t != json.Delim('}') {
		return false
	}
	_, err := d.Token()
	return err == io.EOF
}
