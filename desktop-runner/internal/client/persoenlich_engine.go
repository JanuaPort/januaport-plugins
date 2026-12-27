package client

import (
	"context"
	"errors"
	"time"

	panel "github.com/januaport/januaport-plugins/desktop-runner/internal/pipe"
)

// Die Regeln der Engine am persönlichen Rechner (#2136): kein Zeitplan, kein eigener Claim, kein Offline-Start, kein
// Folgelauf, kein Setup. Ein Lauf kommt nur mit dem Einmalschlüssel eines Klicks.

func (e *Engine) persoenlich() bool { return e.Credential.Personal }

// fragen ist die Rückfrage-Leitung zum Fenster; über Sitzungen hinweg gehört sie dem Läufer.
func (e *Engine) fragen() *panel.Questions {
	if e.fragenVon != nil {
		return e.fragenVon
	}
	return &e.Questions
}

// persoenlicheRunde wartet auf den Klick oder den Wunsch, neu zu laden.
func (e *Engine) persoenlicheRunde(ctx context.Context) error {
	select {
	case <-ctx.Done():
	case <-e.neu:
		e.syncErr = e.Sync(ctx)
	case schluessel := <-e.klick:
		return e.holeKlick(ctx, schluessel)
	case <-time.After(time.Second):
	}
	return nil
}

// holeKlick holt genau den Lauf dieses Klicks und führt ihn aus. Ein abgewiesener Schlüssel endet still: Der Kern
// beendet den Auftrag selbst.
func (e *Engine) holeKlick(ctx context.Context, schluessel string) error {
	if e.workHalted() {
		return nil
	}
	claimCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	j, err := e.API.ClaimKlick(claimCtx, schluessel)
	cancel()
	if errors.Is(err, ErrRevoked) {
		return err
	}
	if err != nil || j == nil {
		return nil
	}
	if err = e.adhocWith(ctx, *j, nil, nil); errors.Is(err, ErrRevoked) {
		return err
	}
	return nil
}
