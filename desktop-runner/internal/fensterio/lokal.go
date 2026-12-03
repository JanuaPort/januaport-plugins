// Package fensterio hängt die reine Fenster-Policy (internal/fenster) an die
// vorhandenen Adapter: den HTTP-Adapter des Kerns (Gateway) und die lokale Pipe
// (Lokal). Es enthält keine Entscheidung, die nicht schon in fenster steht.
package fensterio

import (
	"context"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/fenster"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/pipe"
)

// Exchange sendet genau einen Befehl über die bereits geprüfte Pipe des
// Bedienfelds und liefert den rohen Antwortrahmen. Eine zweite Pipe-Verbindung
// gibt es nicht: Der Läufer bedient je Benutzer nur ein Bedienfeld.
type Exchange func(ctx context.Context, cmd pipe.Message) ([]byte, error)

// NewLokal ist der Wrapper mit genau drei Operationen. Er kann ausschließlich die Befehle "status", "anhalten" und
// "folgelauf" senden; Pause, Fortsetzen, Setups und Antworten auf Rückfragen sind über ihn nicht erreichbar.
// Die Geste des Menschen prüft der Host davor (limitedLokal), nicht dieser Wrapper.
func NewLokal(ex Exchange) fenster.Lokal { return &lokal{exchange: ex} }

type lokal struct{ exchange Exchange }

func (l *lokal) Status(ctx context.Context) (fenster.Status, error) {
	m, err := l.ask(ctx, pipe.Message{Type: "status"})
	if err != nil {
		return fenster.Status{}, err
	}
	return fenster.Status{Zustand: m.Zustand, Bis: m.Bis, Netz: m.Netz}, nil
}

// Anhalten sendet "anhalten" und gilt erst, wenn der Läufer "angehalten" meldet. Neben der Antwort sendet
// der Läufer jede Sekunde einen Statusrahmen; ein veralteter Rahmen vor der Antwort zeigt noch den alten
// Zustand. Deshalb fragt der Wrapper höchstens dreimal mit dem erlaubten Befehl "status" nach, aber nur,
// solange der Läufer arbeitet oder pausiert. Störung und Fehler gelten sofort als abgelehnt.
func (l *lokal) Anhalten(ctx context.Context) error {
	m, err := l.ask(ctx, pipe.Message{Type: "anhalten"})
	for i := 0; err == nil && i < 3 && (m.Zustand == "arbeitet" || m.Zustand == "pausiert"); i++ {
		m, err = l.ask(ctx, pipe.Message{Type: "status"})
	}
	if err != nil {
		return err
	}
	if m.Zustand != "angehalten" {
		return fenster.ErrAbgelehnt
	}
	return nil
}

// Folgelauf sendet "folgelauf" mit der App der Brücke und gilt erst, wenn der Läufer genau diese Freigabe im Zustand
// meldet. Wie bei Anhalten kann der erste Zustandsrahmen noch alt sein; deshalb fragt der Wrapper höchstens dreimal mit
// "status" nach. Abgewiesen, Störung und ein Rahmen ohne diese Freigabe gelten als abgelehnt. Liefert das Ende (UTC).
func (l *lokal) Folgelauf(ctx context.Context, app, pin string) (string, error) {
	m, err := l.ask(ctx, pipe.Message{Type: "folgelauf", App: app, Pin: pin})
	for i := 0; err == nil && i < 3 && !bestaetigt(m, app, pin); i++ {
		m, err = l.ask(ctx, pipe.Message{Type: "status"})
	}
	if err != nil {
		return "", err
	}
	if !bestaetigt(m, app, pin) {
		return "", fenster.ErrAbgelehnt
	}
	return m.Folgelauf.Bis, nil
}

func bestaetigt(m pipe.Message, app, pin string) bool {
	return m.Folgelauf != nil && m.Folgelauf.App == app && m.Folgelauf.Pin == pin
}

// ask liefert nur einen gültigen zustand-Rahmen; fehler und alles andere sind
// feste Codes, nie der Rahmentext.
func (l *lokal) ask(ctx context.Context, cmd pipe.Message) (pipe.Message, error) {
	raw, err := l.exchange(ctx, cmd)
	if err != nil {
		return pipe.Message{}, fenster.ErrNichtErreichbar
	}
	m, err := pipe.DecodeServer(raw)
	switch {
	case err != nil:
		return pipe.Message{}, fenster.ErrFehler
	case m.Type == "fehler":
		return pipe.Message{}, fenster.ErrAbgelehnt
	case m.Type != "zustand":
		return pipe.Message{}, fenster.ErrFehler
	}
	return m, nil
}
