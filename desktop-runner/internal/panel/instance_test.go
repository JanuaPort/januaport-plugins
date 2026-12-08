package panel

import "testing"

// #1653: Ein zweites Bedienfeld desselben Benutzers beendet sich sofort und still. Das Urteil darüber ist rein.

func TestInstanzNameJeBenutzer(t *testing.T) {
	for _, c := range []struct{ sid, want string }{
		{"S-1-5-21-111-222-333-1001", `Local\JanuaPort-Bedienfeld-S-1-5-21-111-222-333-1001`},
		{"S-1-5-21-111-222-333-1002", `Local\JanuaPort-Bedienfeld-S-1-5-21-111-222-333-1002`},
		{"", `Local\JanuaPort-Bedienfeld`}, // SID nicht lesbar: eine Sperre je Sitzung statt gar keiner
	} {
		if got := InstanceName(c.sid); got != c.want {
			t.Errorf("InstanceName(%q) = %q, erwartet %q", c.sid, got, c.want)
		}
	}
}

// Nur ein eindeutiges „gibt es schon“ beendet den Prozess. Jeder andere Ausgang lässt das Bedienfeld laufen:
// Es ist die Bedienfläche für Pause und Anhalten, ein doppeltes Symbol ist besser als keines (Fail-open, Invariante 16).
func TestInstanzDuplikatNurBeiEindeutigemBefund(t *testing.T) {
	const alreadyExists, accessDenied = 183, 5
	for _, c := range []struct {
		name      string
		created   bool
		lastError uint32
		want      bool
	}{
		{"erste Instanz", true, 0, false},
		{"zweite Instanz", true, alreadyExists, true},
		{"Name von fremdem Konto belegt (Zugriff verweigert)", false, accessDenied, false},
		{"Anlage scheitert aus anderem Grund", false, 8, false},
		{"Aufruf nicht verfügbar", false, 0, false},
		{"Handle da, anderer Restfehler", true, 1, false},
	} {
		if got := Duplicate(c.created, c.lastError); got != c.want {
			t.Errorf("%s: Duplicate = %v, erwartet %v", c.name, got, c.want)
		}
	}
}
