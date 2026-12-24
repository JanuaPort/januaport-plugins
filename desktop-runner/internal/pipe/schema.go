// Package pipe defines the local, closed control protocol. It has no credentials,
// HTTP adapter or script input types. The codec and question relay run on Linux.
package pipe

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"
	"unicode/utf8"
)

const MaxFrame = 4096

var ErrProtocol = errors.New("pipe_protocol")
var ErrDisturbance = errors.New("Störung")
var ErrOccupied = errors.New("pipe_occupied")

// hinweisFernstart ist der einzige Code der Nachricht hinweis (#1726): Der Läufer startet einen Lauf, den der Kern
// ohne Rückfrage am Gerät ausgelöst hat. Die Nachricht trägt weder Pin noch Titel.
const hinweisFernstart = "fernstart"

// Modus im Zustand (#2136): ohne Kopplung wartet der Läufer auf eine Anmeldung oder läuft in ihr. Gekoppelte
// Geräte nennen keinen Modus, ihr Zustand bleibt byte-gleich.
const (
	ModusWartet      = "wartet"
	ModusPersoenlich = "persoenlich"
)

// maxAdresse begrenzt die Adresse der Anlage in der Pipe; die Regeln prüft der Läufer (client.PruefeAnlage).
const maxAdresse = 256

type Setup struct {
	Pin            string `json:"pin"`
	Setup          string `json:"setup"`
	Label          string `json:"label"`
	Startbar       bool   `json:"startbar"`
	BrauchtEingabe bool   `json:"braucht_eingabe"`
	// Letzter Lauf (#1398): nur Zeitpunkt und Status, nur lesend. Ergebnis ist ok, fehler, nicht_bereit oder nie;
	// Zuletzt (UTC) gehört zu ok und fehler, Code (fester Laufcode) nur zu fehler. Leer = Läufer ohne Angabe.
	Zuletzt  string `json:"zuletzt,omitempty"`
	Ergebnis string `json:"ergebnis,omitempty"`
	Code     string `json:"code,omitempty"`
}

// Message is a closed union. Decode checks the exact required/allowed fields of
// each variant before decoding; MarshalJSON emits only that variant's fields.
// Wahl is a zero-based option index. IDs are opaque local correlation IDs.
type Message struct {
	Type            string   `json:"type"`
	Minuten         *int     `json:"minuten"`
	App             string   `json:"app"`
	Pin             string   `json:"pin"`
	Setup           string   `json:"setup"`
	ID              string   `json:"id"`
	Wahl            *int     `json:"wahl"`
	Zustand         string   `json:"zustand"`
	Bis             string   `json:"bis"`
	Test            bool     `json:"test"`
	Netz            bool     `json:"netz"`
	Beschaeftigt    bool     `json:"beschaeftigt"`
	FristAbgelaufen bool     `json:"frist_abgelaufen"`
	Setups          []Setup  `json:"setups"`
	Titel           string   `json:"titel"`
	Text            string   `json:"text"`
	Optionen        []string `json:"optionen"`
	FristS          int      `json:"frist_s"`
	Code            string   `json:"code"`
	// Folgelauf ist die am Gerät freigegebene Folge (#1649 A); nur im Zustand, nur solange sie gilt.
	Folgelauf *Folge `json:"folgelauf"`
	// Fernstart (#1726): Die geladene Konfiguration sagt „fern“; nur im Zustand, nur true (sonst fehlt das Feld).
	Fernstart bool `json:"fernstart"`
	// Anmeldung (#2136). Pipe-Inhalt ist nie ein Token; der Einmalschlüssel eines Klicks ist die einzige Ausnahme
	// (Regel B4): an Gerät und Auftrag gebunden, einmal gültig, höchstens 60 Sekunden.
	Adresse     string `json:"adresse"`
	AdresseFest bool   `json:"adresse_fest"`
	// Frueher: Auf diesem Rechner wurde schon einmal angemeldet; nur im Zustand ohne Sitzung, nur true.
	Frueher          bool   `json:"frueher"`
	Modus            string `json:"modus"`
	Kennung          string `json:"kennung"`
	Pruefwert        string `json:"pruefwert"`
	Einmalschluessel string `json:"einmalschluessel"`
	// „Automatisch ausführen“ (#2136 A2), siehe zustimmung.go. Person ist eine Marke ohne Namen.
	Person      string      `json:"person"`
	Zustimmung  *Zustimmung `json:"zustimmung"`
	Gespeichert bool        `json:"gespeichert"`
	// Frei: Am persönlichen Rechner kam seit der Frist des Läufers keine Eingabe; nur im Zustand, nur true.
	Frei bool `json:"frei"`
}

// Folge ist die Freigabe: Die App, der Pin und das Ende (UTC) der Frist. Sie trägt kein Geheimnis und keine Zeitpunkte
// des Scharfschaltens; die Pipe ist nur eine Anzeige.
type Folge struct {
	App string `json:"app"`
	Pin string `json:"pin"`
	Bis string `json:"bis"`
}

func ReadFrame(r io.Reader) ([]byte, error) {
	var head [4]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return nil, err
	}
	n := binary.BigEndian.Uint32(head[:])
	if n == 0 || n > MaxFrame {
		return nil, ErrProtocol
	}
	b := make([]byte, n)
	_, err := io.ReadFull(r, b)
	return b, err
}

func WriteFrame(w io.Writer, m Message) error {
	b, err := json.Marshal(m)
	if err != nil {
		return ErrProtocol
	}
	if len(b) == 0 || len(b) > MaxFrame {
		return ErrProtocol
	}
	var head [4]byte
	binary.BigEndian.PutUint32(head[:], uint32(len(b)))
	for _, part := range [][]byte{head[:], b} {
		n, err := w.Write(part)
		if err != nil {
			return err
		}
		if n != len(part) {
			return io.ErrShortWrite
		}
	}
	return nil
}

func DecodeClient(b []byte) (Message, error) { return decode(b, false) }
func DecodeServer(b []byte) (Message, error) { return decode(b, true) }

func fields(kind string, server bool) (required, optional string) {
	if !server {
		switch kind {
		case "status", "weiter", "anhalten", "fortsetzen":
			return "type", ""
		case "pause":
			return "type minuten", ""
		case "setup_start":
			return "type pin setup", ""
		case "folgelauf":
			return "type app pin", ""
		case "folgelauf_weg":
			return "type", ""
		case "antwort":
			return "type id wahl", ""
		case "anmeldung_vorbereiten":
			return "type adresse", ""
		case "anmeldung_fertig":
			return "type kennung", ""
		case "lauf_abholen":
			return "type einmalschluessel", ""
		case "neu_laden", "abmelden":
			return "type", ""
		case "zustimmung_lesen":
			return "type person", "zustimmung"
		case "zustimmung_setzen":
			return "type", "person zustimmung"
		}
	} else {
		switch kind {
		case "zustand":
			return "type zustand test netz beschaeftigt setups", "bis frist_abgelaufen folgelauf fernstart modus adresse adresse_fest frueher frei"
		case "anmeldung_bereit":
			return "type pruefwert adresse", ""
		case "zustimmung":
			return "type gespeichert", "zustimmung"
		case "hinweis":
			return "type code", ""
		case "frage":
			return "type id titel text optionen frist_s", ""
		case "frage_weg":
			return "type id", ""
		case "fehler":
			return "type code", ""
		}
	}
	return "", ""
}

// Reject duplicate keys (also nested), nulls, invalid UTF-8 and trailing values.
// encoding/json otherwise accepts case aliases and last-key-wins documents.
func uniqueValue(d *json.Decoder, depth int) error {
	if depth > 16 {
		return ErrProtocol
	}
	v, err := d.Token()
	if err != nil || v == nil {
		return ErrProtocol
	}
	if delim, ok := v.(json.Delim); ok {
		switch delim {
		case '{':
			seen := map[string]bool{}
			for d.More() {
				k, err := d.Token()
				if err != nil {
					return ErrProtocol
				}
				key, ok := k.(string)
				if !ok || seen[key] {
					return ErrProtocol
				}
				seen[key] = true
				if uniqueValue(d, depth+1) != nil {
					return ErrProtocol
				}
			}
			end, err := d.Token()
			if err != nil || end != json.Delim('}') {
				return ErrProtocol
			}
		case '[':
			for d.More() {
				if uniqueValue(d, depth+1) != nil {
					return ErrProtocol
				}
			}
			end, err := d.Token()
			if err != nil || end != json.Delim(']') {
				return ErrProtocol
			}
		default:
			return ErrProtocol
		}
	}
	return nil
}

func exactKeys(raw map[string]json.RawMessage, required, optional string) bool {
	allowed := map[string]bool{}
	for _, k := range strings.Fields(required + " " + optional) {
		allowed[k] = true
	}
	for k := range raw {
		if !allowed[k] {
			return false
		}
	}
	for _, k := range strings.Fields(required) {
		if _, ok := raw[k]; !ok {
			return false
		}
	}
	return true
}

func decode(b []byte, server bool) (Message, error) {
	var m Message
	if len(b) == 0 || len(b) > MaxFrame || !utf8.Valid(b) {
		return m, ErrProtocol
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	if uniqueValue(d, 0) != nil {
		return m, ErrProtocol
	}
	if _, err := d.Token(); err != io.EOF {
		return m, ErrProtocol
	}
	var raw map[string]json.RawMessage
	if json.Unmarshal(b, &raw) != nil || json.Unmarshal(raw["type"], &m.Type) != nil {
		return Message{}, ErrProtocol
	}
	req, opt := fields(m.Type, server)
	if req == "" || !exactKeys(raw, req, opt) {
		return Message{}, ErrProtocol
	}
	d = json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if d.Decode(&m) != nil {
		return Message{}, ErrProtocol
	}
	valid := true
	switch m.Type {
	case "pause":
		valid = m.Minuten != nil && (*m.Minuten == 0 || *m.Minuten == 15 || *m.Minuten == 60)
	case "setup_start":
		valid = name(m.Pin) && name(m.Setup)
	case "folgelauf":
		valid = name(m.App) && name(m.Pin)
	case "antwort":
		valid = name(m.ID) && m.Wahl != nil && *m.Wahl >= 0 && *m.Wahl < 4
	case "frage":
		valid = name(m.ID) && bounded(m.Titel, 40) && bounded(m.Text, 500) && len(m.Optionen) >= 2 && len(m.Optionen) <= 4 && m.FristS >= 5 && m.FristS <= 3600
		for _, s := range m.Optionen {
			valid = valid && bounded(s, 40)
		}
	case "frage_weg":
		valid = name(m.ID)
	case "anmeldung_vorbereiten":
		valid = bounded(m.Adresse, maxAdresse)
	case "anmeldung_fertig":
		valid = name(m.Kennung)
	case "lauf_abholen":
		valid = name(m.Einmalschluessel)
	case "zustimmung_lesen":
		valid = Hexwert(m.Person) && zustimmungValid(raw["zustimmung"], m.Zustimmung) &&
			(m.Zustimmung == nil || m.Zustimmung.nurSchluessel())
	case "zustimmung_setzen":
		_, person := raw["person"]
		valid = zustimmungValid(raw["zustimmung"], m.Zustimmung) && person == (m.Zustimmung != nil) &&
			(!person || Hexwert(m.Person))
	case "zustimmung":
		valid = zustimmungValid(raw["zustimmung"], m.Zustimmung)
	case "anmeldung_bereit":
		valid = pruefwert(m.Pruefwert) && bounded(m.Adresse, maxAdresse)
	case "fehler":
		valid = m.Code == "protokoll" || m.Code == "stoerung" || m.Code == "abgewiesen" || m.Code == "gekoppelt" || m.Code == "adresse"
	case "hinweis":
		valid = m.Code == hinweisFernstart
	case "zustand":
		valid = m.Zustand == "arbeitet" || m.Zustand == "pausiert" || m.Zustand == "angehalten" || m.Zustand == "stoerung"
		if m.Bis != "" {
			at, err := time.Parse(time.RFC3339Nano, m.Bis)
			valid = valid && err == nil && at.Location() == time.UTC && strings.HasSuffix(m.Bis, "Z")
		}
		var rows []map[string]json.RawMessage
		if json.Unmarshal(raw["setups"], &rows) != nil {
			return Message{}, ErrProtocol
		}
		for _, r := range rows {
			valid = valid && exactKeys(r, "pin setup label startbar braucht_eingabe", "zuletzt ergebnis code")
		}
		for _, s := range m.Setups {
			valid = valid && name(s.Pin) && name(s.Setup) && bounded(s.Label, 40) && lastRunValid(s)
		}
		if _, ok := raw["folgelauf"]; ok {
			valid = valid && folgeValid(raw["folgelauf"], m.Folgelauf)
		}
		// Kanonisch nur true: false oder jeder andere Wert ist ein Protokollfehler, fehlt das Feld, gilt false.
		if v, ok := raw["fernstart"]; ok {
			valid = valid && string(bytes.TrimSpace(v)) == "true"
		}
		if v, ok := raw["adresse_fest"]; ok {
			valid = valid && string(bytes.TrimSpace(v)) == "true"
		}
		if _, ok := raw["modus"]; ok {
			valid = valid && (m.Modus == ModusWartet || m.Modus == ModusPersoenlich)
		}
		if v, ok := raw["frueher"]; ok {
			valid = valid && m.Modus == ModusWartet && string(bytes.TrimSpace(v)) == "true"
		}
		if v, ok := raw["frei"]; ok {
			valid = valid && m.Modus == ModusPersoenlich && string(bytes.TrimSpace(v)) == "true"
		}
		if _, ok := raw["adresse"]; ok {
			valid = valid && bounded(m.Adresse, maxAdresse)
		}
	}
	if !valid {
		return Message{}, ErrProtocol
	}
	return m, nil
}

// lastRunValid hält die Kombinationen der Felder zum letzten Lauf geschlossen: Ohne Ergebnis steht nichts da,
// ok und fehler tragen einen UTC-Zeitpunkt, nur fehler trägt einen Code, nicht_bereit und nie tragen nichts.
func lastRunValid(s Setup) bool {
	switch s.Ergebnis {
	case "":
		return s.Zuletzt == "" && s.Code == ""
	case "ok":
		return utcStamp(s.Zuletzt) && s.Code == ""
	case "fehler":
		return utcStamp(s.Zuletzt) && runCode(s.Code)
	case "nicht_bereit", "nie":
		return s.Zuletzt == "" && s.Code == ""
	}
	return false
}

func utcStamp(s string) bool {
	at, err := time.Parse(time.RFC3339Nano, s)
	return err == nil && at.Location() == time.UTC && strings.HasSuffix(s, "Z")
}

// runCode ist ein fester Laufcode: ein oder zwei Teile aus kleinen Buchstaben, etwa "timeout" oder "refused/runtime".
func runCode(s string) bool {
	parts := strings.Split(s, "/")
	if len(parts) > 2 {
		return false
	}
	for _, p := range parts {
		if len(p) < 1 || len(p) > 16 {
			return false
		}
		for _, c := range p {
			if c < 'a' || c > 'z' {
				return false
			}
		}
	}
	return true
}

// pruefwert ist die Form eines S256-Werts: 43 Zeichen base64url.
func pruefwert(s string) bool {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	return len(s) == 43 && err == nil && len(raw) == 32
}

func name(s string) bool {
	if len(s) < 1 || len(s) > 128 || strings.Contains(s, "..") {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-' || c == '.') {
			return false
		}
	}
	return true
}
func bounded(s string, n int) bool {
	return s != "" && utf8.ValidString(s) && utf8.RuneCountInString(s) <= n && !strings.ContainsRune(s, 0)
}

func (m Message) MarshalJSON() ([]byte, error) {
	v := map[string]any{"type": m.Type}
	server := false
	switch m.Type {
	case "status", "weiter", "anhalten", "fortsetzen":
	case "pause":
		v["minuten"] = m.Minuten
	case "setup_start":
		v["pin"] = m.Pin
		v["setup"] = m.Setup
	case "folgelauf":
		v["app"] = m.App
		v["pin"] = m.Pin
	case "folgelauf_weg":
	case "anmeldung_vorbereiten":
		v["adresse"] = m.Adresse
	case "anmeldung_fertig":
		v["kennung"] = m.Kennung
	case "lauf_abholen":
		v["einmalschluessel"] = m.Einmalschluessel
	case "neu_laden", "abmelden":
	case "zustimmung_lesen", "zustimmung_setzen":
		if m.Person != "" {
			v["person"] = m.Person
		}
		if m.Zustimmung != nil {
			v["zustimmung"] = m.Zustimmung
		}
	case "zustimmung":
		server = true
		v["gespeichert"] = m.Gespeichert
		if m.Zustimmung != nil {
			v["zustimmung"] = m.Zustimmung
		}
	case "anmeldung_bereit":
		server = true
		v["pruefwert"] = m.Pruefwert
		v["adresse"] = m.Adresse
	case "antwort":
		v["id"] = m.ID
		v["wahl"] = m.Wahl
	case "zustand":
		server = true
		v["zustand"] = m.Zustand
		v["test"] = m.Test
		v["netz"] = m.Netz
		v["beschaeftigt"] = m.Beschaeftigt
		if m.Setups == nil {
			m.Setups = []Setup{}
		}
		v["setups"] = m.Setups
		if m.Bis != "" {
			v["bis"] = m.Bis
		}
		if m.FristAbgelaufen {
			v["frist_abgelaufen"] = true
		}
		if m.Folgelauf != nil {
			v["folgelauf"] = m.Folgelauf
		}
		if m.Fernstart {
			v["fernstart"] = true
		}
		if m.Modus != "" {
			v["modus"] = m.Modus
		}
		if m.Adresse != "" {
			v["adresse"] = m.Adresse
		}
		if m.AdresseFest {
			v["adresse_fest"] = true
		}
		if m.Frueher {
			v["frueher"] = true
		}
		if m.Frei {
			v["frei"] = true
		}
	case "hinweis":
		server = true
		v["code"] = m.Code
	case "frage":
		server = true
		v["id"] = m.ID
		v["titel"] = m.Titel
		v["text"] = m.Text
		v["optionen"] = m.Optionen
		v["frist_s"] = m.FristS
	case "frage_weg":
		server = true
		v["id"] = m.ID
	case "fehler":
		server = true
		v["code"] = m.Code
	default:
		return nil, ErrProtocol
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	if _, err = decode(b, server); err != nil {
		return nil, err
	}
	return b, nil
}

// folgeValid hält die Freigabe im Zustand geschlossen: genau app, pin, bis (die Groß- und Kleinschreibung der Namen
// zählt), gültige Namen und ein UTC-Zeitpunkt.
func folgeValid(raw json.RawMessage, f *Folge) bool {
	var row map[string]json.RawMessage
	if json.Unmarshal(raw, &row) != nil || row == nil || !exactKeys(row, "app pin bis", "") {
		return false
	}
	return f != nil && name(f.App) && name(f.Pin) && utcStamp(f.Bis)
}
