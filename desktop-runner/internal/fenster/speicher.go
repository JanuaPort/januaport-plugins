package fenster

import "strings"

// Das Hauptfenster (#2136) zeigt eine Oberfläche, die in der signierten EXE steckt und nur aus dem Arbeitsspeicher
// ausgeliefert wird: kein Ordner, den jemand austauschen könnte, und kein Netz.

// SpeicherHost ist der eigene Host der Oberfläche. Ohne "app-" fällt er mit keinem AppHost zusammen; die TLD .invalid
// löst nie auf.
const SpeicherHost = "fenster.jnpt.invalid"

const speicherBasis = "https://" + SpeicherHost + "/"

// Speicher sind die Dateien der Oberfläche, nach Namen ohne Unterordner.
type Speicher map[string][]byte

var speicherTypen = map[string]string{
	".html": "text/html; charset=utf-8",
	".js":   "text/javascript; charset=utf-8",
	".css":  "text/css; charset=utf-8",
	".png":  "image/png",
}

// Antwort liefert Inhalt und Typ genau dann, wenn raw exakt die Adresse einer eingebetteten Datei ist: keine
// Normalisierung, keine Query, kein Fragment. Verglichen wird die ganze Adresse, nicht ihre Teile.
func (s Speicher) Antwort(raw string) ([]byte, string, bool) {
	name := raw[strings.LastIndex(raw, "/")+1:]
	typ, known := speicherTypen[name[max(0, strings.LastIndex(name, ".")):]]
	body, found := s[name]
	if !known || !found || raw != speicherBasis+name {
		return nil, "", false
	}
	return body, typ, true
}

// SpeicherStartURL ist die eine Seite der Oberfläche.
func SpeicherStartURL() string { return speicherBasis + "index.html" }

// SpeicherSeite gilt für Navigation und Nachrichtenquelle: nur die eine Seite, exakt.
func SpeicherSeite(raw string) bool { return raw == SpeicherStartURL() }

// SpeicherKopfzeilen sind die Antwortkopfzeilen jeder Datei. Die CSP steht zusätzlich als Meta in der Seite.
func SpeicherKopfzeilen(typ string) string {
	return "Content-Type: " + typ + "\r\nContent-Security-Policy: " + CSP + "; frame-ancestors 'none'\r\nCache-Control: no-store\r\nX-Content-Type-Options: nosniff"
}
