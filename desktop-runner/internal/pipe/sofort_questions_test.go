package pipe

import (
	"context"
	"testing"
	"time"
)

// JanuaPort/januaport#1726: Das Bedienfeld erfährt einen Fernstart über einen lokalen Hinweis. Er läuft über denselben
// einen Anschluss wie die Rückfragen (kein zweiter Weg), blockiert nie und gibt es nur bei angeschlossenem Bedienfeld.

func TestAttachedFolgtDemAnschluss(t *testing.T) {
	var h Questions
	if h.Attached() {
		t.Fatal("ohne Bedienfeld")
	}
	_, detach, err := h.Attach()
	if err != nil || !h.Attached() {
		t.Fatal("mit Bedienfeld", err)
	}
	detach()
	if h.Attached() {
		t.Fatal("nach dem Trennen")
	}
}

func TestNotifyLiefertDenHinweisAnsBedienfeld(t *testing.T) {
	var h Questions
	hinweis := Message{Type: "hinweis", Code: "fernstart"}
	if h.Notify(hinweis) {
		t.Fatal("ohne Bedienfeld zugestellt")
	}
	events, detach, _ := h.Attach()
	defer detach()
	if !h.Notify(hinweis) {
		t.Fatal("nicht zugestellt")
	}
	select {
	case m := <-events:
		if m.Type != "hinweis" || m.Code != "fernstart" {
			t.Fatal(m)
		}
	case <-time.After(time.Second):
		t.Fatal("Hinweis fehlt")
	}
}

func TestNotifyNurHinweise(t *testing.T) {
	var h Questions
	events, detach, _ := h.Attach()
	defer detach()
	for _, m := range []Message{
		{Type: "frage", ID: "q1", Titel: "Demo", Text: "Fortfahren?", Optionen: []string{"Ja", "Nein"}, FristS: 5},
		{Type: "zustand", Zustand: "arbeitet"},
		{Type: "fehler", Code: "abgewiesen"},
		{Type: "hinweis", Code: "ablehnung"},
		{Type: "status"},
	} {
		if h.Notify(m) {
			t.Errorf("%s zugestellt", m.Type)
		}
	}
	select {
	case m := <-events:
		t.Fatal("fremde Nachricht angekommen", m)
	default:
	}
}

// Ein volles oder stehendes Bedienfeld hält den Läufer nie auf, und der Platz für das Ende einer offenen Rückfrage
// (frage_weg) bleibt frei.
func TestNotifyBlockiertNieUndLaesstPlatzFuerFrageWeg(t *testing.T) {
	var h Questions
	events, detach, _ := h.Attach()
	defer detach()
	hinweis := Message{Type: "hinweis", Code: "fernstart"}
	done := make(chan int)
	go func() {
		n := 0
		for range 50 {
			if h.Notify(hinweis) {
				n++
			}
		}
		done <- n
	}()
	var delivered int
	select {
	case delivered = <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Notify blockiert")
	}
	if delivered == 0 || delivered > cap(events)-2 {
		t.Fatalf("zugestellt: %d bei Kapazität %d (zwei Plätze für frage_weg bleiben frei)", delivered, cap(events))
	}
	// Mit stehendem Bedienfeld kann eine Rückfrage trotzdem enden: frage_weg findet Platz.
	for len(events) > 0 {
		<-events
	}
	q := Message{Type: "frage", ID: "q1", Titel: "Demo", Text: "Fortfahren?", Optionen: []string{"Ja", "Nein"}, FristS: 5}
	for range 50 {
		h.Notify(hinweis)
	}
	ctx, cancel := context.WithCancel(context.Background())
	res := make(chan struct{})
	go func() { h.Ask(ctx, q); close(res) }()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case <-res:
	case <-time.After(2 * time.Second):
		t.Fatal("Rückfrage hängt hinter vollem Bedienfeld")
	}
}
