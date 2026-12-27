package pipe

import (
	"bytes"
	"encoding/json"
)

// „Automatisch ausführen“ je Zeitplan (#2136 A2) liegt beim Läufer im geschützten Zustand. Das Fenster liest mit
// zustimmung_lesen und setzt mit zustimmung_setzen, der Läufer antwortet mit zustimmung. Für Skripte ist der Weg über
// die Pipe nicht vorgesehen: Sie prüft das Programm am anderen Ende, gegen Schadcode im selben Windows-Konto ist das
// keine Grenze. Die Nachrichten tragen kein Token und keinen Namen einer Person.

// MaxMerkmal begrenzt Eingabe und Werkzeuge in Bytes; so passt die Nachricht auch dann in einen Rahmen, wenn JSON
// jedes Zeichen als \uXXXX schreibt.
const MaxMerkmal = 200

const (
	maxRegel  = 64 // Cron und Zeitzone
	maxQuelle = 16
)

// Zustimmung nennt den Zeitplan und, wenn eine erteilt ist, den Prüfwert des Kerns samt den gezeigten Merkmalen.
// Ohne Prüfwert steht nur der Schlüssel da: abfragen, löschen oder „keine Zustimmung“.
type Zustimmung struct {
	Skript    string `json:"skript"`
	Zeitplan  string `json:"zeitplan"`
	Pruefwert string `json:"pruefwert,omitempty"`
	Cron      string `json:"cron,omitempty"`
	Zeitzone  string `json:"zeitzone,omitempty"`
	Eingabe   string `json:"eingabe,omitempty"`
	Quelle    string `json:"quelle,omitempty"`
	Werkzeuge string `json:"werkzeuge,omitempty"`
}

// nurSchluessel: Die Nachricht nennt nur den Zeitplan.
func (z Zustimmung) nurSchluessel() bool {
	return z == Zustimmung{Skript: z.Skript, Zeitplan: z.Zeitplan}
}

func (z Zustimmung) gueltig() bool {
	if !name(z.Skript) || !name(z.Zeitplan) {
		return false
	}
	if z.Pruefwert == "" {
		return z.nurSchluessel()
	}
	return Hexwert(z.Pruefwert) && len(z.Cron) <= maxRegel && len(z.Zeitzone) <= maxRegel &&
		len(z.Eingabe) <= MaxMerkmal && len(z.Quelle) <= maxQuelle && len(z.Werkzeuge) <= MaxMerkmal
}

// Hexwert ist ein SHA-256 in 64 kleinen Hex-Zeichen (Prüfwert eines Zeitplans, Marke der Person).
func Hexwert(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// zustimmungValid hält die verschachtelte Nachricht geschlossen; fehlt sie, ist sie gültig.
func zustimmungValid(raw json.RawMessage, z *Zustimmung) bool {
	if raw == nil {
		return z == nil
	}
	var row map[string]json.RawMessage
	if z == nil || json.Unmarshal(bytes.TrimSpace(raw), &row) != nil ||
		!exactKeys(row, "skript zeitplan", "pruefwert cron zeitzone eingabe quelle werkzeuge") {
		return false
	}
	return z.gueltig()
}
