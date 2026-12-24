package hauptfenster

import "embed"

// Die Oberfläche ist Teil der signierten EXE und wird nur aus dem Arbeitsspeicher ausgeliefert.
//
//go:embed seite/index.html seite/app.js seite/app.css
var seiteDateien embed.FS

// Breite und Hoehe sind die Entwurfsgröße des Hauptfensters bei 100 %.
const Breite, Hoehe = 760, 640

// Seite sind die Dateien der Oberfläche nach Namen.
func Seite() map[string][]byte {
	out := map[string][]byte{}
	for _, name := range []string{"index.html", "app.js", "app.css"} {
		body, err := seiteDateien.ReadFile("seite/" + name)
		if err == nil {
			out[name] = body
		}
	}
	return out
}
