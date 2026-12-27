package platform

import (
	"errors"
	"io/fs"
	"testing"
)

// Die Adresse der IT (#2136): nur aus den Richtlinien-Schlüsseln, die der Rechner vor dem HKCU-Schlüssel nennt. Eine
// unlesbare oder leere Angabe öffnet nichts.
func TestWaehleVorgabe(t *testing.T) {
	boese := errors.New("kaputt")
	for name, tc := range map[string]struct {
		rechner, benutzer func() (string, error)
		want              string
		fehler            bool
	}{
		"ohne":            {fehlt, fehlt, "", false},
		"rechner":         {wert("https://a.example"), wert("https://b.example"), "https://a.example", false},
		"benutzer":        {fehlt, wert("https://b.example"), "https://b.example", false},
		"leer":            {wert(""), fehlt, "", true},
		"rechner kaputt":  {func() (string, error) { return "", boese }, wert("https://b.example"), "", true},
		"benutzer kaputt": {fehlt, func() (string, error) { return "", boese }, "", true},
	} {
		got, err := waehleVorgabe(tc.rechner, tc.benutzer)
		if got != tc.want || (err != nil) != tc.fehler {
			t.Fatal(name, got, err)
		}
	}
}

func fehlt() (string, error) { return "", fs.ErrNotExist }

func wert(v string) func() (string, error) { return func() (string, error) { return v, nil } }
