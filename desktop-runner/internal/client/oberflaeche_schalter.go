package client

import "context"

// OberflaecheHeader fragt beim Kern an, für welche Skripte dieses Geräts der Fensteraufbau eingeschaltet ist (#1919 K2).
const OberflaecheHeader = "X-Jnpt-Desktop-Oberflaeche"

// OberflaecheSkripte: noch nicht gebaut.
func (a *API) OberflaecheSkripte(context.Context) ([]string, error) { return nil, ErrProtocol }

// OberflaecheErlaubt: noch nicht gebaut.
func (e *Engine) OberflaecheErlaubt(context.Context, string) (bool, error) { return false, nil }
