//go:build windows

package platform

import (
	"testing"
	"time"
)

// Nur nativ unter Windows (kein Docker/Linux): GetLastInputInfo und GetTickCount echt aufrufen.
func TestWindowsInputAgeIstPlausibel(t *testing.T) {
	age, err := InputAge()
	if err != nil {
		t.Fatal(err)
	}
	if age < 0 || age > 49*24*time.Hour {
		t.Fatal("unplausibles Alter", age)
	}
}

// Session.Idle und InputAge lesen dieselbe Quelle; sie dürfen nur um die Zeit zwischen den Aufrufen abweichen.
func TestWindowsInputAgeGleichSessionIdle(t *testing.T) {
	s, err := Session()
	if err != nil {
		t.Skip("keine Sitzung:", err)
	}
	age, err := InputAge()
	if err != nil {
		t.Fatal(err)
	}
	if d := age - s.Idle; d < -time.Second || d > 5*time.Second {
		t.Fatal("Quellen weichen ab", age, s.Idle)
	}
}
