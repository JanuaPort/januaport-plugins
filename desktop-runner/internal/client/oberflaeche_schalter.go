package client

import (
	"context"
	"encoding/json"
	"slices"
	"time"
)

// OberflaecheHeader fragt beim Kern an, für welche Skripte dieses Geräts der Fensteraufbau eingeschaltet ist (#1919
// K2). Er steht nur an dieser einen Frage: Die normale Konfiguration bleibt unverändert, und eine kaputte Liste hält
// nie einen Abgleich auf.
const OberflaecheHeader = "X-Jnpt-Desktop-Oberflaeche"

// ElementHeader fragt am Abruf der Konfiguration an, ob der Kern das Signal `element_fehlt` annimmt (#1919 N3).
const ElementHeader = "X-Jnpt-Desktop-Element"

// oberflaecheFrist hält die Frage kurz: Sie steht mitten im Lauf und vor der Zustellung (dort insgesamt 5 s).
const oberflaecheFrist = 2 * time.Second

// oberflaecheKey markiert im Kontext die eine Anfrage, die OberflaecheHeader trägt.
type oberflaecheKey struct{}

// OberflaecheSkripte fragt den Kern jetzt nach den Skripten dieses Geräts mit eingeschaltetem Fensteraufbau. Fehlt das
// Feld (alter Kern oder kein Schalter an), ist die Liste leer. Alles, was der Kern so nie schickt, ist ErrProtocol.
func (a *API) OberflaecheSkripte(ctx context.Context) (geraet string, skripte []string, err error) {
	if a.Contract() != WindowsContract {
		return "", nil, ErrProtocol
	}
	ctx, cancel := context.WithTimeout(context.WithValue(ctx, oberflaecheKey{}, true), oberflaecheFrist)
	defer cancel()
	b, _, err := a.request(ctx, "GET", "config", nil, 0, "", 64<<10)
	if err != nil {
		return "", nil, err
	}
	// Doppelte Felder vor dem Herauslösen erkennen, die Karte verschluckt sie.
	var felder map[string]json.RawMessage
	if _, err = canonical(b); err != nil || json.Unmarshal(b, &felder) != nil {
		return "", nil, ErrProtocol
	}
	liste, da := felder["oberflaeche"]
	delete(felder, "oberflaeche")
	rest, err := json.Marshal(felder)
	if err != nil {
		return "", nil, ErrProtocol
	}
	config, err := a.leseConfig(rest)
	if err != nil {
		return "", nil, err
	}
	if da && (json.Unmarshal(liste, &skripte) != nil || skripte == nil || !skriptnamenValid(skripte)) {
		return "", nil, ErrProtocol
	}
	return config.Device.ID, skripte, nil
}

// skriptnamenValid: gültige Namen, streng aufsteigend und damit ohne Doppelte.
func skriptnamenValid(namen []string) bool {
	for i, name := range namen {
		if !hotkeyName.MatchString(name) || (i > 0 && namen[i-1] >= name) {
			return false
		}
	}
	return true
}

// OberflaecheErlaubt sagt, ob der Schalter für das Skript pin im Augenblick an ist. Gefragt wird jedes Mal frisch und
// nichts gemerkt: Ein umgelegter Schalter hebt die Nummer des Manifests nicht, eine gemerkte Liste wäre also alt.
func (e *Engine) OberflaecheErlaubt(ctx context.Context, pin string) (bool, error) {
	geraet, skripte, err := e.API.OberflaecheSkripte(ctx)
	if err != nil {
		return false, err
	}
	if geraet != e.Credential.DeviceID {
		return false, ErrProtocol
	}
	return slices.Contains(skripte, pin), nil
}
