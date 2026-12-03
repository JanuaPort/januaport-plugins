package platform

import (
	"errors"
	"testing"
	"time"
)

// JanuaPort/januaport#1649 A: Alter der letzten echten Eingabe aus GetLastInputInfo (dwTime) und GetTickCount.
// Beide zählen Millisekunden als uint32 und laufen nach rund 49 Tagen über; die Differenz rechnet modulo 2^32.

func TestInputAgeFromTabelle(t *testing.T) {
	errLast := errors.New("GetLastInputInfo")
	for _, tc := range []struct {
		name      string
		now, last uint32
		lastErr   error
		want      time.Duration
		wantErr   bool
	}{
		{"jetzt", 10_000, 10_000, nil, 0, false},
		{"vor 3 Sekunden", 13_000, 10_000, nil, 3 * time.Second, false},
		{"vor 3,1 Sekunden", 13_100, 10_000, nil, 3100 * time.Millisecond, false},
		{"Zähler läuft über", 500, 0xFFFFFF00, nil, 756 * time.Millisecond, false},
		{"Eingabezeit nicht lesbar", 13_000, 0, errLast, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := InputAgeFrom(func() uint32 { return tc.now }, func() (uint32, error) { return tc.last, tc.lastErr })
			if (err != nil) != tc.wantErr || got != tc.want {
				t.Fatalf("InputAgeFrom = %v, %v", got, err)
			}
			if tc.wantErr && !errors.Is(err, errLast) {
				t.Fatal("Ursache fehlt", err)
			}
		})
	}
}

// Erst die Eingabezeit, dann die Uhr: So ist die Uhr nie älter als die Eingabe und das Alter nie negativ
// (sonst läge es durch den Überlauf bei rund 49 Tagen und käme als „uralt“ heraus, also fail-closed, aber falsch).
func TestInputAgeFromLiestZuerstDieEingabe(t *testing.T) {
	var order []string
	_, err := InputAgeFrom(func() uint32 { order = append(order, "uhr"); return 1000 }, func() (uint32, error) { order = append(order, "eingabe"); return 900, nil })
	if err != nil || len(order) != 2 || order[0] != "eingabe" || order[1] != "uhr" {
		t.Fatal(order, err)
	}
	// Bei einem Lesefehler wird die Uhr gar nicht erst gefragt.
	order = nil
	InputAgeFrom(func() uint32 { order = append(order, "uhr"); return 1000 }, func() (uint32, error) { order = append(order, "eingabe"); return 0, errors.New("x") })
	if len(order) != 1 || order[0] != "eingabe" {
		t.Fatal(order)
	}
}

func TestInputAgeFromOhneNaehteIstEinFehler(t *testing.T) {
	if _, err := InputAgeFrom(nil, func() (uint32, error) { return 0, nil }); err == nil {
		t.Fatal("ohne Uhr")
	}
	if _, err := InputAgeFrom(func() uint32 { return 0 }, nil); err == nil {
		t.Fatal("ohne Eingabezeit")
	}
}
