package panel

import (
	"testing"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/pipe"
)

// JanuaPort/januaport#1726 S3 (Sofortstart, Modus „fern“): Das Bedienfeld zeigt dauerhaft eine deaktivierte Menüzeile
// „Fernstart an“, solange der Zustand des Läufers `fernstart` meldet, und je Start eine Sprechblase mit festem Text.
// Die Blase trägt weder Pin noch Titel; Halt und Anhalten bleiben erreichbar, es gibt kein Fenster und keinen Fokus.

func mitFernstart(t *testing.T, state string) *Model {
	t.Helper()
	m := New()
	m.Connection(Connected)
	receive(t, m, pipe.Message{Type: "zustand", Zustand: state, Netz: true, Fernstart: true})
	return m
}

func hinweisFernstart(t *testing.T, m *Model) {
	t.Helper()
	receive(t, m, pipe.Message{Type: "hinweis", Code: "fernstart"})
}

func TestFernstartFesterText(t *testing.T) {
	if FernstartNoticeText != "JanuaPort startet einen Fernlauf" {
		t.Fatalf("Hinweistext geändert: %q", FernstartNoticeText)
	}
	// Beide Hinweise teilen den festen Titel und tragen nie Pin oder Titel eines Laufs.
	if NoticeTitle != "JanuaPort" || NoticeText == FernstartNoticeText {
		t.Fatal(NoticeTitle, NoticeText)
	}
}

func TestFernstartMenuezeile(t *testing.T) {
	for _, state := range []string{"arbeitet", "pausiert", "angehalten"} {
		t.Run(state, func(t *testing.T) {
			m := mitFernstart(t, state)
			line := item(t, m, "fernstart")
			if line.Text != "Fernstart an" || line.Enabled {
				t.Fatalf("%+v", line)
			}
			if e := m.Choose("fernstart", now); len(e.Commands) != 0 || e.Quit || e.Reconnect || e.OpenApp != "" {
				t.Fatalf("Zeile löste aus: %+v", e)
			}
		})
	}
}

func TestFernstartZeileNurSolangeDerZustandEsMeldet(t *testing.T) {
	m := ready(t, "arbeitet")
	for _, i := range m.View().Menu {
		if i.ID == "fernstart" {
			t.Fatalf("Zeile ohne Fernstart: %+v", i)
		}
	}
	receive(t, m, pipe.Message{Type: "zustand", Zustand: "arbeitet", Netz: true, Fernstart: true})
	item(t, m, "fernstart")
	// Dauerhaft: viele Zustände später noch da, auch nach einem Hinweis und einem Tick.
	hinweisFernstart(t, m)
	m.TakeFernNotice()
	m.Tick(now)
	for range 5 {
		receive(t, m, pipe.Message{Type: "zustand", Zustand: "arbeitet", Netz: true, Fernstart: true})
	}
	item(t, m, "fernstart")
	// Sagt die Konfiguration wieder etwas anderes, verschwindet sie mit dem nächsten Zustand.
	receive(t, m, pipe.Message{Type: "zustand", Zustand: "arbeitet", Netz: true})
	for _, i := range m.View().Menu {
		if i.ID == "fernstart" {
			t.Fatalf("Zeile blieb stehen: %+v", i)
		}
	}
}

// Eine Störung überdeckt alles wie bei den anderen Zeilen: kein Menü ohne geprüften Zustand.
func TestFernstartKeineZeileBeiStoerung(t *testing.T) {
	m := mitFernstart(t, "arbeitet")
	m.Connection(Disconnected)
	for _, i := range m.View().Menu {
		if i.ID == "fernstart" {
			t.Fatalf("Zeile bei Störung: %+v", i)
		}
	}
}

func TestFernstartHaltBleibtErreichbar(t *testing.T) {
	m := mitFernstart(t, "arbeitet")
	for _, id := range []string{"anhalten", "pause15", "pause60", "pause0"} {
		if i := item(t, m, id); !i.Enabled {
			t.Errorf("%s gesperrt bei Fernstart", id)
		}
	}
	if e := m.Choose("anhalten", now); len(e.Commands) != 1 || e.Commands[0].Type != "anhalten" {
		t.Fatalf("%+v", e)
	}
	m = mitFernstart(t, "angehalten")
	if i := item(t, m, "fortsetzen"); !i.Enabled {
		t.Error("Fortsetzen gesperrt bei Fernstart")
	}
}

func TestFernstartHinweisEinmalJeStart(t *testing.T) {
	for _, tc := range []struct {
		name  string
		model func(t *testing.T) *Model
		steps func(t *testing.T, m *Model)
		want  bool // Hinweis steht danach an
	}{
		{"ein Start meldet", func(t *testing.T) *Model { return ready(t, "arbeitet") }, func(t *testing.T, m *Model) { hinweisFernstart(t, m) }, true},
		{"Zustand und View verbrauchen ihn nicht", func(t *testing.T) *Model { return ready(t, "arbeitet") }, func(t *testing.T, m *Model) {
			hinweisFernstart(t, m)
			for range 5 {
				m.View()
				receive(t, m, pipe.Message{Type: "zustand", Zustand: "arbeitet", Netz: true, Fernstart: true})
			}
			m.Tick(now)
		}, true},
		{"nach dem Abholen steht nichts mehr an", func(t *testing.T) *Model { return ready(t, "arbeitet") }, func(t *testing.T, m *Model) {
			hinweisFernstart(t, m)
			if !m.TakeFernNotice() {
				t.Fatal("erster Start ohne Hinweis")
			}
		}, false},
		{"ein zweiter Start meldet erneut", func(t *testing.T) *Model { return ready(t, "arbeitet") }, func(t *testing.T, m *Model) {
			hinweisFernstart(t, m)
			m.TakeFernNotice()
			hinweisFernstart(t, m)
		}, true},
		{"ohne Hinweis nichts", func(t *testing.T) *Model { return ready(t, "arbeitet") }, func(t *testing.T, m *Model) {}, false},
		{"nicht verbunden", func(t *testing.T) *Model { return New() }, func(t *testing.T, m *Model) { hinweisFernstart(t, m) }, false},
		{"verbunden ohne Zustand", func(t *testing.T) *Model {
			m := New()
			m.Connection(Connected)
			return m
		}, func(t *testing.T, m *Model) { hinweisFernstart(t, m) }, false},
		{"nach Verbindungsverlust vor dem Abholen", func(t *testing.T) *Model { return ready(t, "arbeitet") }, func(t *testing.T, m *Model) {
			hinweisFernstart(t, m)
			m.Connection(Disconnected)
		}, false},
		{"Störung", func(t *testing.T) *Model { return ready(t, "stoerung") }, func(t *testing.T, m *Model) { hinweisFernstart(t, m) }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := tc.model(t)
			tc.steps(t, m)
			if got := m.TakeFernNotice(); got != tc.want {
				t.Fatalf("TakeFernNotice = %t, erwartet %t", got, tc.want)
			}
			if m.TakeFernNotice() {
				t.Fatal("Hinweis zweimal abholbar")
			}
		})
	}
}

// Die zwei Hinweise sind getrennt: Eine Rückfrage löst nie den Fernstart-Hinweis aus und umgekehrt.
func TestFernstartUndRueckfrageHinweiseSindGetrennt(t *testing.T) {
	m := ready(t, "arbeitet")
	hinweisFernstart(t, m)
	if m.TakeNotice() {
		t.Fatal("Fernstart löste den Hinweis der Rückfrage aus")
	}
	if !m.TakeFernNotice() {
		t.Fatal("Fernstart ohne Hinweis")
	}
	receive(t, m, question())
	if m.TakeFernNotice() {
		t.Fatal("Rückfrage löste den Fernstart-Hinweis aus")
	}
	if !m.TakeNotice() {
		t.Fatal("Rückfrage ohne Hinweis")
	}
}

// Der Hinweis öffnet nie ein Fenster und ändert nichts am Dialog.
func TestFernstartHinweisOeffnetKeinFenster(t *testing.T) {
	m := mitFernstart(t, "arbeitet")
	hinweisFernstart(t, m)
	if v := m.View(); v.Dialog != nil {
		t.Fatalf("Dialog durch Hinweis: %+v", v.Dialog)
	}
	receive(t, m, question())
	hinweisFernstart(t, m)
	if v := m.View(); v.Dialog == nil || v.Dialog.Visible || v.Dialog.ID != "q1" {
		t.Fatalf("Hinweis berührt den Dialog: %+v", v.Dialog)
	}
}

// Ein ungültiger Hinweis (anderer Code) ist ein Protokollfehler wie jede ungültige Nachricht.
func TestFernstartUngueltigerHinweisIstStoerung(t *testing.T) {
	m := mitFernstart(t, "arbeitet")
	if e := m.Receive([]byte(`{"type":"hinweis","code":"anderer"}`), now); !e.Reconnect {
		t.Fatal("ungültiger Hinweis ohne Neuverbindung")
	}
	if m.TakeFernNotice() {
		t.Fatal("Hinweis aus ungültiger Nachricht")
	}
}
