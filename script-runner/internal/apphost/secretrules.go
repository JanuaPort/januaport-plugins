package apphost

import (
	"fmt"
	"regexp"
)

// RejectedError meldet eine inhaltliche Abweisung des Pakets (Geheimnis, aktives
// Markup, Typ, Modus, Grenzen, fehlende index.html). Er trägt nur Pfad und
// Regelname, nie den Treffertext oder einen Ausschnitt (JanuaPort/januaport#1942, SEC A5).
// Integritäts- und Abruffehler sind bewusst ein anderer Fehlertyp.
type RejectedError struct {
	Datei, Regel string
}

func (e *RejectedError) Error() string {
	return fmt.Sprintf("Datei %s: abgewiesen (Regel %s)", e.Datei, e.Regel)
}

// lead verlangt vor einem Schlüsselpräfix eine Wortgrenze, damit `mask-image`,
// `task-list` oder `desk-top` nicht über ihr `sk-` treffen. `-` und `_` zählen zum Wort.
const lead = `(?m)(?:^|[^A-Za-z0-9_-])`

// secretRule ist eine benannte Regel. Gruppe 1 ist der Treffer ohne Grenzzeichen,
// bei needsMix ist Gruppe 2 der Teil nach dem festen Präfix.
// needsMix verlangt in diesem Teil mindestens eine Ziffer oder einen Großbuchstaben
// (nie im Präfix, sonst trifft `jnpt2_…` wieder, SEC R1):
// echte Schlüssel sind zufälliges Base62, Bezeichner in kebab- oder snake_case
// sind klein geschrieben (SEC A2; RE2 kennt keine Lookaheads).
type secretRule struct {
	name     string
	re       *regexp.Regexp
	needsMix bool
}

// Öffentliche, bewusst kleine Regelmenge; keine Kopie eines Gateway-Redaktors.
// Reihenfolge und Namen gelten gleich im Kern (contract/golden/app_geheimnisregeln.json).
var secretRules = []secretRule{
	{"openai", regexp.MustCompile(lead + `(sk-([A-Za-z0-9_-]{20,}))`), true},
	{"aws", regexp.MustCompile(lead + `((?:AKIA|ASIA)[A-Z0-9]{16})`), false},
	{"github", regexp.MustCompile(lead + `(gh[pousr]_[A-Za-z0-9]{36,}|github_pat_[A-Za-z0-9_]{60,})`), false},
	{"slack", regexp.MustCompile(lead + `(xox[abprs]-([A-Za-z0-9-]{10,}))`), true},
	{"jnpt", regexp.MustCompile(lead + `(jnpt[a-z0-9]*_([A-Za-z0-9_-]{20,}))`), true},
	{"pem_key", regexp.MustCompile(`()-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----`), false},
	{"pem_cert", regexp.MustCompile(`()-----BEGIN CERTIFICATE-----`), false},
}

func secretRuleNames() []string {
	names := make([]string, len(secretRules))
	for i, r := range secretRules {
		names[i] = r.name
	}
	return names
}

// scanSecret liefert den Namen der ersten Regel mit annehmbarem Treffer.
// Ein abgewiesener Kandidat verdeckt spätere Treffer nicht.
func scanSecret(content []byte) (string, bool) {
	for _, r := range secretRules {
		for _, m := range r.re.FindAllSubmatchIndex(content, -1) {
			if !r.needsMix || hasDigitOrUpper(content[m[4]:m[5]]) {
				return r.name, true
			}
		}
	}
	return "", false
}

func hasDigitOrUpper(b []byte) bool {
	for _, c := range b {
		if c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' {
			return true
		}
	}
	return false
}
