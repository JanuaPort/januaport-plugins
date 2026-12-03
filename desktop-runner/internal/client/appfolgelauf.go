package client

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
)

// Das App-Manifest (jnpt.app.json) trägt das Feld folgelauf (#1649 A4): die Pins, deren nächsten Lauf ein Mensch am
// Gerät freigeben darf. Es ist eine Teilmenge von skripte und steht neben tasten. Fehlt das Feld, ist kein Pin
// erlaubt (deny by default). Der Läufer liest es beim Ablegen des geprüften Pakets, parst es streng und legt es
// versiegelt im verschlüsselten Zustand ab, nie im Ordner der WebView (AppStore.FolgelaufPins).

// maxFolgelaufPins begrenzt die Liste; das Feld ist eine Whitelist, keine Sammlung.
const maxFolgelaufPins = 32

var (
	folgelaufPinMuster = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)
	errFolgelaufForm   = errors.New("folgelauf: ungültig")
)

// validFolgelaufPin gilt für Pins im Namensmuster der Pipe und der Brücke: ohne "..", höchstens 128 Zeichen.
func validFolgelaufPin(pin string) bool {
	return folgelaufPinMuster.MatchString(pin) && !bytes.Contains([]byte(pin), []byte(".."))
}

// validFolgelaufPins prüft die Liste: begrenzt, jeder Pin im Muster, keiner doppelt.
func validFolgelaufPins(pins []string) bool {
	if len(pins) > maxFolgelaufPins {
		return false
	}
	seen := make(map[string]bool, len(pins))
	for _, p := range pins {
		if !validFolgelaufPin(p) || seen[p] {
			return false
		}
		seen[p] = true
	}
	return true
}

// parseFolgelaufPins liest das Feld folgelauf aus den Bytes einer jnpt.app.json. Ein fehlendes Feld, null oder eine
// leere Liste ergibt keine Pins ohne Fehler. Alles Ungültige ist ein Fehler und ergibt nie eine Teilmenge; ein Pin
// außerhalb von skripte ist ungültig.
func parseFolgelaufPins(manifest []byte) ([]string, error) {
	if _, err := canonical(manifest); err != nil {
		return nil, errFolgelaufForm
	}
	var top struct {
		Skripte   json.RawMessage `json:"skripte"`
		Folgelauf json.RawMessage `json:"folgelauf"`
	}
	if json.Unmarshal(manifest, &top) != nil {
		return nil, errFolgelaufForm
	}
	if len(top.Folgelauf) == 0 || string(bytes.TrimSpace(top.Folgelauf)) == "null" {
		return nil, nil
	}
	var pins []string
	if json.Unmarshal(top.Folgelauf, &pins) != nil || !validFolgelaufPins(pins) {
		return nil, errFolgelaufForm
	}
	if len(pins) == 0 {
		return nil, nil
	}
	var skripte []string
	if json.Unmarshal(top.Skripte, &skripte) != nil {
		return nil, errFolgelaufForm
	}
	for _, p := range pins {
		if !slices.Contains(skripte, p) {
			return nil, errFolgelaufForm
		}
	}
	return pins, nil
}

// FolgelaufPins liefert die Pins, die die App für den Folgelauf deklariert, nur bei gültigem Siegel (Siegel lesbar
// und passend zu Name und Commit, Dateien unverändert). Sonst keine: Eine veränderte oder fremde Ablage gibt nie
// einen Pin frei.
func (s *AppStore) FolgelaufPins(app App) []string {
	if _, err := s.Open(app); err != nil {
		return nil
	}
	var seal appSeal
	if err := s.state.Load(sealName(app), &seal); err != nil || seal.Name != app.Name || seal.Commit != app.Commit || !validFolgelaufPins(seal.Folgelauf) {
		return nil
	}
	return slices.Clone(seal.Folgelauf)
}
