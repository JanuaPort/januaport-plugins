package panel

import (
	"strings"
	"testing"
)

// Ein geänderter Zeitplan steht im Tooltip und als Menüzeile (JanuaPort/januaport#2202, Entscheidung 10): ohne
// Sprechblase, ohne Fokus, ohne Befehl an den Läufer.
func TestPanelZeitplanPruefen(t *testing.T) {
	m := ready(t, "arbeitet")
	ohne := m.View()
	m.SetZeitplanPruefen(true)
	v := m.View()
	if !strings.HasSuffix(v.Tooltip, " · Zeitplan prüfen") || v.Color != ohne.Color {
		t.Fatalf("%+v", v)
	}
	i := item(t, m, "zeitplan_pruefen")
	// Die Zeile öffnet nichts: Das Hauptfenster kommt nur über Symbol und Startmenü nach vorn (Ilka F1).
	if i.Enabled || i.Text != "Zeitplan geändert: bitte auf das Symbol klicken" {
		t.Fatalf("%+v", i)
	}
	if e := m.Choose("zeitplan_pruefen", now); e.OpenApp != "" || len(e.Commands) != 0 || e.Quit || e.Reconnect {
		t.Fatalf("%+v", e)
	}
	if m.TakeNotice() || m.TakeFernNotice() {
		t.Fatal("Sprechblase")
	}
	menu := m.View().Menu
	if menu[len(menu)-1].ID != "exit" {
		t.Fatal("exit nicht zuletzt")
	}
	m.SetZeitplanPruefen(false)
	v = m.View()
	if v.Tooltip != ohne.Tooltip || len(v.Menu) != len(ohne.Menu) {
		t.Fatalf("%+v", v)
	}
}

// Eine Störung behält ihren festen Text.
func TestPanelZeitplanPruefenNichtBeiStoerung(t *testing.T) {
	m := New()
	m.SetZeitplanPruefen(true)
	v := m.View()
	if v.Tooltip != FaultText {
		t.Fatal(v.Tooltip)
	}
	for _, i := range v.Menu {
		if i.ID == "zeitplan_pruefen" {
			t.Fatal("Zeile bei Störung")
		}
	}
}
