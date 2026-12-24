package hauptfenster

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/fenster"
)

// Die Oberfläche steckt in der EXE: genau drei Dateien, die das Fenster aus dem Speicher ausliefern kann.
func TestSeiteDateien(t *testing.T) {
	seite := Seite()
	var namen []string
	for name := range seite {
		namen = append(namen, name)
		if body, typ, ok := fenster.Speicher(seite).Antwort("https://" + fenster.SpeicherHost + "/" + name); !ok || typ == "" || len(body) == 0 {
			t.Error("nicht auslieferbar", name)
		}
	}
	slices.Sort(namen)
	if !slices.Equal(namen, []string{"app.css", "app.js", "index.html"}) {
		t.Fatal(namen)
	}
}

// Die Seite läuft unter der CSP des Fensters: nichts Eingebettetes, das sie verwürfe, und kein Weg, aus Namen der
// Anlage Markup zu machen. Kein Element holt sich beim Laden selbst den Fokus (F3).
func TestSeiteUnterDerRichtlinie(t *testing.T) {
	html, js, css := string(Seite()["index.html"]), string(Seite()["app.js"]), string(Seite()["app.css"])
	if !strings.Contains(html, "<head>"+"\n"+fenster.CharsetMeta()+"\n"+fenster.CSPMeta()) {
		t.Error("Zeichensatz und Richtlinie stehen nicht zuerst")
	}
	for _, m := range regexp.MustCompile(`(?i)<script\b[^>]*>[^<]*`).FindAllString(html, -1) {
		if !strings.Contains(m, `src="app.js"`) || !strings.HasSuffix(m, ">") {
			t.Error("eingebettetes Skript", m)
		}
	}
	for _, re := range []string{`(?i)<style\b`, `(?i)\sstyle\s*=`, `(?i)\son[a-z]+\s*=`, `(?i)\b(https?:)?//(?:fonts|cdn)\b`, `(?i)autofocus`, `(?i)javascript:`} {
		if regexp.MustCompile(re).MatchString(html) {
			t.Error("in der Seite:", re)
		}
	}
	for _, verboten := range []string{"innerHTML", "outerHTML", "insertAdjacentHTML", "document.write", "eval(", "Function(", "autofocus", "localStorage", "sessionStorage", "indexedDB", "cookie", "fetch(", "XMLHttpRequest", ".style."} {
		if strings.Contains(js, verboten) {
			t.Error("im Skript:", verboten)
		}
	}
	if strings.Contains(css, "url(") || strings.Contains(css, "@import") {
		t.Error("die Gestaltung lädt nach")
	}
	for _, wort := range regexp.MustCompile(`(?i)\b(client|token|pin|dein\w*|du)\b`).FindAllString(regexp.MustCompile(`<[^>]*>`).ReplaceAllString(html, " "), -1) {
		t.Error("Wort in der Seite:", wort)
	}
}

// Nele A4: Die Entwurfsgröße aus dem Klickbild; höher passte bei 150 % nicht auf Full HD.
func TestFenstergroesse(t *testing.T) {
	if Breite != 760 || Hoehe != 640 {
		t.Fatal(Breite, Hoehe)
	}
}

// Nele A5: Der Bereich für Ansagen steht schon beim Laden in der Seite, sonst sagt ein Vorleseprogramm nichts an.
func TestSeiteHatAnsagebereich(t *testing.T) {
	if !strings.Contains(string(Seite()["index.html"]), `<div id="ansage" class="nur-vorlesen" aria-live="polite"></div>`) {
		t.Fatal("kein Bereich für Ansagen")
	}
}

// Nele, Kleinigkeiten: Die Warnung an der Zeile hat die Farbe aus dem Klickbild.
func TestSeiteWarnfarbe(t *testing.T) {
	if !strings.Contains(string(Seite()["app.css"]), ".warn { color: #8f420a; }") {
		t.Fatal("Warnfarbe fehlt")
	}
}

// Nele B1 und B2: Der unsichtbare Ansagebereich macht die Seite nicht höher, und ein Knopf mit Fokus verschwindet
// nicht hinter der festen Fußzeile.
func TestSeiteOhneUeberhangUndVerdeckteKnoepfe(t *testing.T) {
	css := string(Seite()["app.css"])
	_, regel, ok := strings.Cut(css, ".nur-vorlesen {")
	regel, _, _ = strings.Cut(regel, "}")
	if !ok || !strings.Contains(regel, "top: 0;") || !strings.Contains(regel, "left: 0;") {
		t.Fatal(".nur-vorlesen ohne feste Lage:", regel)
	}
	if !strings.Contains(css, "html { scroll-padding-bottom: 64px; }") {
		t.Fatal("kein Abstand für die Fußzeile")
	}
}
