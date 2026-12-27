package client

import (
	panel "github.com/januaport/januaport-plugins/desktop-runner/internal/pipe"
)

// „Automatisch ausführen“ je Zeitplan (#2136 A2) liegt nur auf diesem PC, geschützt wie der übrige Zustand. Das
// Fenster liest und setzt über die Pipe; für Skripte ist kein Weg dorthin vorgesehen. Die Pipe prüft das Programm am
// anderen Ende; gegen Schadcode im selben Windows-Konto ist das keine Grenze. Die Auswahl überlebt Abmelden, 401, Ablauf
// und Neustart. „Person wechseln“ löscht sie, ebenso eine andere Person, die sich anmeldet.

const (
	zustimmungDatei = "zustimmung"
	// maxZustimmungen begrenzt, was ein Programm desselben Benutzers über die Pipe ablegen kann.
	maxZustimmungen = 200
)

// zustimmungen gehören genau einer Person; Person ist die Marke des Fensters, nie ein Name.
type zustimmungen struct {
	Person string                      `json:"person"`
	Plaene map[string]panel.Zustimmung `json:"plaene"`
}

func (p *Persoenlich) zustimmung(m panel.Message) panel.Message {
	p.mu.Lock() // wie aufraeumen: Der Zustand wechselt nicht unter den Füßen
	defer p.mu.Unlock()
	var z zustimmungen
	if p.state.Load(zustimmungDatei, &z) != nil {
		z = zustimmungen{} // fehlt oder unlesbar: keine Zustimmung
	}
	loeschen := m.Type == "zustimmung_setzen" && m.Zustimmung == nil
	geaendert := loeschen || (z.Person != "" && z.Person != m.Person)
	if geaendert {
		z = zustimmungen{}
	}
	var antwort *panel.Zustimmung
	if m.Zustimmung != nil {
		key := m.Zustimmung.Skript + "/" + m.Zustimmung.Zeitplan
		if m.Type == "zustimmung_setzen" {
			if m.Zustimmung.Pruefwert == "" {
				delete(z.Plaene, key)
			} else {
				if _, da := z.Plaene[key]; !da && len(z.Plaene) >= maxZustimmungen {
					return abgewiesen("abgewiesen")
				}
				if z.Plaene == nil {
					z.Plaene = map[string]panel.Zustimmung{}
				}
				z.Person = m.Person
				z.Plaene[key] = *m.Zustimmung
			}
			geaendert = true
		}
		stand, da := z.Plaene[key]
		if !da {
			stand = panel.Zustimmung{Skript: m.Zustimmung.Skript, Zeitplan: m.Zustimmung.Zeitplan}
		}
		antwort = &stand
	}
	if geaendert && p.state.Save(zustimmungDatei, z) != nil {
		return abgewiesen("stoerung")
	}
	return panel.Message{Type: "zustimmung", Gespeichert: len(z.Plaene) > 0, Zustimmung: antwort}
}

// frei ist die Leerlaufprüfung des Läufers mit der Frist aus der Konfiguration; ohne Frist nie.
func (e *Engine) frei() bool {
	e.mu.Lock()
	cfg := e.bundle.Config
	e.mu.Unlock()
	if cfg.StartPolicy.IdleMinutes <= 0 || e.Session == nil {
		return false
	}
	session, err := e.Session()
	cfg.StartPolicy.Mode = "idle"
	return err == nil && Ready(session, cfg, true)
}
