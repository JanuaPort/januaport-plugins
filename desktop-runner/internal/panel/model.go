// Package panel contains the platform-independent display and command policy.
// It knows no credential, network adapter, filesystem or Windows API.
package panel

import (
	"regexp"
	"strings"
	"time"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/pipe"
)

const FaultText = "Störung. Anhalten: abmelden oder über den Admin halten lassen."

// Hinweis bei neuer Rückfrage (#1240): Er steht sichtbar auf dem Bildschirm und trägt deshalb weder Titel noch
// Text der Rückfrage noch den Pin-Namen. Der Inhalt bleibt in Menü und Dialog.
const (
	NoticeTitle = "JanuaPort"
	NoticeText  = "JanuaPort braucht eine Antwort"
	// FernstartNoticeText (#1726 S3) ist der zweite und letzte feste Hinweistext: je Start eines Fernlaufs, ohne Pin
	// und ohne Titel.
	FernstartNoticeText = "JanuaPort startet einen Fernlauf"
)

type ConnectionState int

const (
	Disconnected ConnectionState = iota
	Connected                    // Only after pipe.Dial has successfully checked the server.
	VerificationFailed
)

type Item struct {
	ID, Text string
	Enabled  bool
}
type Dialog struct {
	ID, Title, Text string
	Options         []string
	Deadline        time.Time
	Visible         bool
}
type Display struct {
	Color, Tooltip string
	Menu           []Item
	Dialog         *Dialog
}
type Effects struct {
	Commands        []pipe.Message
	Reconnect, Quit bool
	// OpenApp nennt die App, die der Mensch im Menü gewählt hat. Das Modell kennt nur den Namen.
	OpenApp string
}
type Model struct {
	connected, checked, ready, fault bool
	status                           pipe.Message
	dialog                           *Dialog
	// noticeFor merkt den Dialog, für den der Hinweis noch aussteht. Der Zeiger statt der Frage-ID: Skripte
	// zählen ihre IDs je Prozess ab "1", eine gleiche ID kann also eine neue Frage sein.
	noticeFor *Dialog
	// fernNotice steht an, bis das Bedienfeld die Blase für einen Fernstart gezeigt hat (#1726 S3).
	fernNotice bool
	// zeitplan: Ein eingeschalteter Zeitplan hat sich geändert (#2202); gemeldet vom Hauptfenster.
	zeitplan bool
	apps     []string
	hk       hotkeys // Tastenkürzel für Setups (#1240 F-T), siehe hotkey.go
}

func New() *Model { return &Model{fault: true} }

func RetryDelay(attempt int) time.Duration {
	d := 5 * time.Second
	for i := 0; i < attempt && d < 60*time.Second; i++ {
		d *= 2
	}
	return min(d, 60*time.Second)
}

func (m *Model) disturbance() Effects {
	m.fault = true
	m.checked = false
	m.ready = false
	m.dialog = nil
	m.fernNotice = false
	return Effects{Reconnect: true}
}
func (m *Model) Connection(state ConnectionState) Effects {
	m.connected = state == Connected
	m.ready = false
	m.dialog = nil
	m.fernNotice = false
	if !m.connected {
		return m.disturbance()
	}
	m.checked = true
	return Effects{Commands: []pipe.Message{{Type: "status"}}}
}

func (m *Model) Receive(raw []byte, now time.Time) Effects {
	if !m.connected {
		return Effects{}
	}
	v, err := pipe.DecodeServer(raw)
	if err != nil {
		return m.disturbance()
	}
	m.Tick(now)
	switch v.Type {
	case "zustand":
		if v.Zustand == "stoerung" {
			return m.disturbance()
		}
		m.status = v
		if m.checked {
			m.fault = false
			m.ready = true
		}
		if v.Zustand == "angehalten" {
			m.dialog = nil
		}
	case "fehler":
		if v.Code == "stoerung" || v.Code == "protokoll" {
			return m.disturbance()
		}
	case "frage":
		// A second question is not displayed. The runner also rejects it in Go.
		if m.ready && !m.fault && m.status.Zustand != "angehalten" && m.dialog == nil {
			m.dialog = &Dialog{ID: v.ID, Title: "JanuaPort – " + v.Titel, Text: v.Text, Options: append([]string(nil), v.Optionen...), Deadline: now.Add(time.Duration(v.FristS) * time.Second)}
			m.noticeFor = m.dialog
		}
	case "frage_weg":
		if m.dialog != nil && m.dialog.ID == v.ID {
			m.dialog = nil
		}
	case "hinweis":
		// Der Code ist im Schema geschlossen (fernstart); ein Hinweis ohne geprüften Zustand zeigt nichts.
		if m.ready && !m.fault {
			m.fernNotice = true
		}
	}
	return Effects{}
}

// TakeNotice meldet genau einmal je angezeigter neuer Rückfrage, dass ein Hinweis fällig ist. Ist die
// Frage vor dem Abholen weggefallen (Entfernung, Frist, Anhalten, Trennung), gibt es keinen Hinweis mehr.
func (m *Model) TakeNotice() bool {
	due := m.noticeFor != nil && m.noticeFor == m.dialog
	m.noticeFor = nil
	return due
}

// TakeFernNotice meldet genau einmal je Fernstart, dass die feste Blase fällig ist. Sie öffnet nie ein Fenster.
func (m *Model) TakeFernNotice() bool {
	due := m.fernNotice
	m.fernNotice = false
	return due
}

func (m *Model) Tick(now time.Time) Effects {
	if now.After(m.hk.now) {
		m.hk.now = now
	}
	if m.dialog != nil && !now.Before(m.dialog.Deadline) {
		m.dialog = nil
	}
	return Effects{}
}

// SetZeitplanPruefen meldet, ob die Person über einen geänderten Zeitplan entscheiden muss.
func (m *Model) SetZeitplanPruefen(an bool) { m.zeitplan = an }

func (m *Model) View() Display {
	v := Display{Color: "purple", Tooltip: FaultText}
	available := m.connected && m.ready && !m.fault
	if !m.fault {
		switch m.status.Zustand {
		case "arbeitet":
			v.Color = "green"
			v.Tooltip = "Arbeitet"
		case "pausiert":
			v.Color = "yellow"
			v.Tooltip = "Pausiert"
		case "angehalten":
			v.Color = "red"
			v.Tooltip = "Angehalten"
		}
		if m.status.Bis != "" {
			if at, err := time.Parse(time.RFC3339Nano, m.status.Bis); err == nil {
				v.Tooltip += " bis " + at.Local().Format("15:04")
			}
		}
		if !m.status.Netz {
			v.Tooltip += " · offline"
			if m.status.FristAbgelaufen {
				v.Tooltip += ", Frist abgelaufen"
			}
		}
		if f := m.status.Folgelauf; f != nil {
			if at, err := time.Parse(time.RFC3339Nano, f.Bis); err == nil {
				v.Tooltip += " · Folgelauf " + shortPin(f.Pin) + " bis " + at.Local().Format("15:04")
			}
		}
		if m.dialog != nil {
			v.Tooltip += " · Rückfrage wartet"
		}
		if m.zeitplan {
			v.Tooltip += " · Zeitplan prüfen"
		}
	}
	paused := m.status.Zustand == "pausiert"
	halted := m.status.Zustand == "angehalten"
	status := v.Tooltip
	v.Menu = []Item{
		{"status", status, false},
		{"pause15", "Pausieren 15 min", available && !halted},
		{"pause60", "Pausieren 1 h", available && !halted},
		{"pause0", "Pausieren bis Weiter", available && !halted},
		{"weiter", "Weiter", available && paused},
		{"anhalten", "Anhalten", available && !halted},
		{"fortsetzen", "Fortsetzen", available && halted},
	}
	if m.status.Fernstart && !m.fault {
		v.Menu = append(v.Menu, Item{"fernstart", "Fernstart an", false})
	}
	if f := m.status.Folgelauf; f != nil && !m.fault {
		if at, err := time.Parse(time.RFC3339Nano, f.Bis); err == nil {
			v.Menu = append(v.Menu, Item{"folgelauf", "Folgelauf " + f.Pin + " freigegeben bis " + at.Local().Format("15:04"), false},
				Item{"folgelauf_weg", "Freigabe zurücknehmen", available})
		}
	}
	for _, s := range m.status.Setups {
		text := s.Label
		if s.BrauchtEingabe {
			text += " (braucht Eingabe)"
		}
		v.Menu = append(v.Menu, Item{"setup:" + s.Pin + "/" + s.Setup, text, available && s.Startbar && !s.BrauchtEingabe && !halted && !paused && m.status.Netz && !m.status.Beschaeftigt})
		if line, ok := LastRunText(s, time.Local); ok {
			v.Menu = append(v.Menu, Item{"lauf:" + s.Pin + "/" + s.Setup, line, false})
		}
	}
	if m.status.Test {
		v.Menu = append(v.Menu, Item{"test", "Test", false})
	}
	if m.dialog != nil {
		d := *m.dialog
		d.Options = append([]string(nil), d.Options...)
		v.Dialog = &d
		v.Menu = append(v.Menu, Item{"frage", "Rückfrage anzeigen", available})
	}
	v.Menu = append(v.Menu, m.belegtItems()...)
	for _, n := range m.apps {
		v.Menu = append(v.Menu, Item{"app:" + n, "App öffnen: " + n, true})
	}
	if m.zeitplan && !m.fault {
		// Nur ein Hinweis: Das Hauptfenster kommt allein über Symbol und Startmenü nach vorn.
		v.Menu = append(v.Menu, Item{"zeitplan_pruefen", "Zeitplan geändert: bitte auf das Symbol klicken", false})
	}
	v.Menu = append(v.Menu, Item{"exit", "Bedienfeld schließen (Läufer arbeitet weiter)", true})
	// Eine Störung bleibt violett mit ihrem festen Text; die Abweisung eines Kürzels überdeckt sie nicht.
	if !m.fault && m.rejecting() {
		v.Color = "orange"
		v.Tooltip = "Kürzel abgewiesen (" + m.hk.rejectCode + "): " + m.hk.rejectText
	}
	return v
}

func (m *Model) Choose(id string, now time.Time) Effects {
	m.Tick(now)
	if id == "exit" {
		return Effects{Quit: true}
	}
	if name, ok := strings.CutPrefix(id, "app:"); ok {
		for _, n := range m.apps {
			if n == name {
				return Effects{OpenApp: n}
			}
		}
		return Effects{}
	}
	allowed := false
	for _, i := range m.View().Menu {
		if i.ID == id && i.Enabled {
			allowed = true
		}
	}
	if !allowed {
		return Effects{}
	}
	var command pipe.Message
	switch id {
	case "frage":
		m.dialog.Visible = true
		return Effects{}
	case "pause15", "pause60", "pause0":
		minutes := map[string]int{"pause15": 15, "pause60": 60, "pause0": 0}[id]
		command = pipe.Message{Type: "pause", Minuten: &minutes}
	case "weiter", "anhalten", "fortsetzen":
		command = pipe.Message{Type: id}
		if id == "anhalten" {
			m.dialog = nil
		}
	case "folgelauf_weg":
		command = pipe.Message{Type: id}
	default:
		for _, s := range m.status.Setups {
			if "setup:"+s.Pin+"/"+s.Setup == id {
				command = pipe.Message{Type: "setup_start", Pin: s.Pin, Setup: s.Setup}
			}
		}
	}
	if command.Type == "" {
		return Effects{}
	}
	return Effects{Commands: []pipe.Message{command}}
}
func (m *Model) Answer(choice int, now time.Time) Effects {
	m.Tick(now)
	if !m.connected || !m.ready || m.fault || m.dialog == nil || !m.dialog.Visible || choice < 0 || choice >= len(m.dialog.Options) {
		return Effects{}
	}
	id := m.dialog.ID
	m.dialog = nil
	return Effects{Commands: []pipe.Message{{Type: "antwort", ID: id, Wahl: &choice}}}
}

// Closing the window is not an answer; it can be reopened until expiry.
func (m *Model) HideDialog() {
	if m.dialog != nil {
		m.dialog.Visible = false
	}
}

var appName = regexp.MustCompile(`^[a-z0-9_]{1,48}$`)

// SetApps ersetzt die Liste der öffnenden Apps. Ungültige und doppelte Namen werden verworfen; das
// Modell hält keinen Pfad, kein Token und keinen Netzweg.
func (m *Model) SetApps(names []string) {
	m.apps = m.apps[:0:0]
	seen := map[string]bool{}
	for _, n := range names {
		if appName.MatchString(n) && !seen[n] {
			seen[n] = true
			m.apps = append(m.apps, n)
		}
	}
}

// shortPin kürzt einen langen Pin für den Tooltip des Infobereichs (der fasst 127 Zeichen); die Menüzeile nennt ihn voll.
func shortPin(pin string) string {
	const max = 24
	r := []rune(pin)
	if len(r) <= max {
		return pin
	}
	return string(r[:max]) + "…"
}
