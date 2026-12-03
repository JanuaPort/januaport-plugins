package panel

import (
	"strings"
	"testing"
	"time"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/pipe"
)

// JanuaPort/januaport#1649 A: Liegt zustand.folgelauf vor, zeigt das Menü „Folgelauf <pin> freigegeben bis HH:MM“
// (lokale Zeit) und den Eintrag „Freigabe zurücknehmen“, der folgelauf_weg sendet. Der Tooltip nennt es ebenfalls.

func mitFolgelauf(t *testing.T, state string, f *pipe.Folge) *Model {
	t.Helper()
	m := New()
	m.Connection(Connected)
	receive(t, m, pipe.Message{Type: "zustand", Zustand: state, Netz: true, Folgelauf: f})
	return m
}

func lokalZeit(t *testing.T) {
	t.Helper()
	local := time.Local
	time.Local = time.FixedZone("test-lokal", 60*60)
	t.Cleanup(func() { time.Local = local })
}

func TestFolgelaufZeileUndTooltipInLokalerZeit(t *testing.T) {
	lokalZeit(t)
	m := mitFolgelauf(t, "arbeitet", &pipe.Folge{App: "kasse", Pin: "kasse_abschluss", Bis: "2026-12-03T10:10:00Z"})
	line := item(t, m, "folgelauf")
	if line.Text != "Folgelauf kasse_abschluss freigegeben bis 11:10" || line.Enabled {
		t.Fatalf("%+v", line)
	}
	if v := m.View(); !strings.Contains(v.Tooltip, "Folgelauf kasse_abschluss bis 11:10") || v.Color != "green" {
		t.Fatalf("%q %s", v.Tooltip, v.Color)
	}
	weg := item(t, m, "folgelauf_weg")
	if weg.Text != "Freigabe zurücknehmen" || !weg.Enabled {
		t.Fatalf("%+v", weg)
	}
}

func TestFolgelaufNurMitFreigabe(t *testing.T) {
	m := mitFolgelauf(t, "arbeitet", nil)
	for _, i := range m.View().Menu {
		if strings.HasPrefix(i.ID, "folgelauf") {
			t.Fatalf("Eintrag ohne Freigabe: %+v", i)
		}
	}
	if strings.Contains(m.View().Tooltip, "Folgelauf") {
		t.Fatal(m.View().Tooltip)
	}
	// Die Freigabe verschwindet mit dem nächsten Zustand ohne sie (Ablauf, Verbrauch, Rücknahme).
	receive(t, m, pipe.Message{Type: "zustand", Zustand: "arbeitet", Netz: true, Folgelauf: &pipe.Folge{App: "kasse", Pin: "p", Bis: "2026-12-03T10:10:00Z"}})
	item(t, m, "folgelauf")
	receive(t, m, pipe.Message{Type: "zustand", Zustand: "arbeitet", Netz: true})
	for _, i := range m.View().Menu {
		if strings.HasPrefix(i.ID, "folgelauf") {
			t.Fatalf("Eintrag blieb stehen: %+v", i)
		}
	}
}

func TestFolgelaufWegSendetFolgelaufWeg(t *testing.T) {
	m := mitFolgelauf(t, "arbeitet", &pipe.Folge{App: "kasse", Pin: "p", Bis: "2026-12-03T10:10:00Z"})
	e := m.Choose("folgelauf_weg", now)
	if len(e.Commands) != 1 || e.Commands[0].Type != "folgelauf_weg" || e.Quit || e.Reconnect || e.OpenApp != "" {
		t.Fatalf("%+v", e)
	}
	// Die Zeile selbst ist nie eine Aktion.
	if e := m.Choose("folgelauf", now); len(e.Commands) != 0 {
		t.Fatalf("Zeile löste aus: %+v", e)
	}
	// Ohne Freigabe oder ohne Verbindung geht nichts hinaus.
	if e := mitFolgelauf(t, "arbeitet", nil).Choose("folgelauf_weg", now); len(e.Commands) != 0 {
		t.Fatalf("ohne Freigabe: %+v", e)
	}
}

func TestFolgelaufWegNurBeiVerbindungUndOhneStoerung(t *testing.T) {
	m := mitFolgelauf(t, "arbeitet", &pipe.Folge{App: "kasse", Pin: "p", Bis: "2026-12-03T10:10:00Z"})
	m.Connection(Disconnected)
	if e := m.Choose("folgelauf_weg", now); len(e.Commands) != 0 {
		t.Fatalf("nach Trennung: %+v", e)
	}
	if v := m.View(); strings.Contains(v.Tooltip, "Folgelauf") || v.Color != "purple" {
		t.Fatalf("Störung zeigt Freigabe: %q %s", v.Tooltip, v.Color)
	}
}

func TestFolgelaufTooltipKuerztLangePins(t *testing.T) {
	m := mitFolgelauf(t, "arbeitet", &pipe.Folge{App: "kasse", Pin: strings.Repeat("p", 128), Bis: "2026-12-03T10:10:00Z"})
	// Der Tooltip des Infobereichs fasst 127 Zeichen; der Pin darf ihn nie sprengen.
	if n := len([]rune(m.View().Tooltip)); n > 100 {
		t.Fatalf("Tooltip zu lang: %d", n)
	}
	// Die Menüzeile nennt den Pin dagegen vollständig.
	if !strings.Contains(item(t, m, "folgelauf").Text, strings.Repeat("p", 128)) {
		t.Fatal("Menüzeile kürzt den Pin")
	}
}

func TestFolgelaufMitPauseUndAnhaltenBleibtSichtbarWieGemeldet(t *testing.T) {
	// Der Läufer löscht die Freigabe bei Halt und Pause selbst und meldet sie dann nicht mehr; das Modell zeigt
	// nur, was gemeldet wird, und rechnet nichts nach.
	for _, state := range []string{"pausiert", "angehalten"} {
		m := mitFolgelauf(t, state, nil)
		for _, i := range m.View().Menu {
			if strings.HasPrefix(i.ID, "folgelauf") {
				t.Fatalf("%s: %+v", state, i)
			}
		}
	}
}
