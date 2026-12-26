package setupwin

import (
	"os/exec"
	"strings"
	"testing"
)

// Der Vergleich kommt von außen: whoami nennt die Integritätsstufe des Prozesses. Hoch oder System heißt erhöht, auch
// bei abgeschalteter Benutzerkontensteuerung.
func TestWindowsErhoeht(t *testing.T) {
	out, err := exec.Command("whoami", "/groups").CombinedOutput()
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Contains(string(out), "S-1-16-12288") || strings.Contains(string(out), "S-1-16-16384")
	got, err := Erhoeht()
	if err != nil || got != want {
		t.Fatal(got, want, err)
	}
}

func TestWindowsErhoehtTabelle(t *testing.T) {
	for _, f := range []struct {
		elevation, admin bool
		stufe            uint32
		want             bool
	}{
		{false, false, 0x2000, false},
		{true, false, 0x2000, true},
		{false, true, 0x2000, true},
		{false, false, 0x3000, true},
		{false, false, 0x4000, true},
		{false, false, 0x1000, false},
	} {
		if got := erhoeht(f.elevation, f.admin, f.stufe); got != f.want {
			t.Errorf("%+v: %v", f, got)
		}
	}
}

func TestWindowsWebView2(t *testing.T) {
	// Die CI-Maschine bringt die Komponente mit.
	if !WebView2Vorhanden() {
		t.Error("WebView2 nicht gefunden")
	}
	for v, want := range map[string]bool{"": false, "0.0.0.0": false, "120.0.2210.91": true} {
		if webview2Fassung(v) != want {
			t.Error(v)
		}
	}
}
