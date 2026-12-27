package panel

import "testing"

// #2136 F1: Nur der Startmenü-Eintrag ruft mit dem festen Kennzeichen „zeigen“ auf und holt das Fenster nach vorn.
// Der Autostart ruft ohne Argument und bleibt still; alles andere beendet den Start.
func TestStartArt(t *testing.T) {
	for _, tc := range []struct {
		args    []string
		zeigen  bool
		gueltig bool
	}{
		{nil, false, true},
		{[]string{}, false, true},
		{[]string{"zeigen"}, true, true},
		{[]string{"Zeigen"}, false, false},
		{[]string{"zeigen", "x"}, false, false},
		{[]string{"--zeigen"}, false, false},
		{[]string{"https://boese.example"}, false, false},
		{[]string{""}, false, false},
	} {
		if z, g := StartArt(tc.args); z != tc.zeigen || g != tc.gueltig {
			t.Errorf("%q: zeigen=%v gueltig=%v", tc.args, z, g)
		}
	}
	if ZeigenName("S-1-5-21") != `Local\JanuaPort-Bedienfeld-Zeigen-S-1-5-21` || ZeigenName("") != `Local\JanuaPort-Bedienfeld-Zeigen` {
		t.Fatal(ZeigenName("S-1-5-21"), ZeigenName(""))
	}
}
