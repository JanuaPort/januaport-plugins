package hauptfenster

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/pipe"
)

// Zeitpläne in Worten (#2136 A2): Termin, Eingabe, Werkzeuge und Quelle, wie sie die Person vor der Einwilligung
// sieht. Eingaben sind fremder Text: Sie bleiben Text ohne Steuer- und Richtungszeichen, gekürzt ist erkennbar.

const (
	maxWert        = 80
	maxAngaben     = 6
	gekuerzt       = "… (gekürzt)"
	weitereAngaben = "weitere Angaben " + gekuerzt
	zoneHier       = "Europe/Berlin"
)

var tage = [7]string{"sonntags", "montags", "dienstags", "mittwochs", "donnerstags", "freitags", "samstags"}

// regel macht aus dem Cron-Ausdruck (fünf Felder) die übliche Formulierung; alles andere steht wörtlich da.
func regel(cron string) string {
	sonst := "nach der Regel „" + sauber(cron) + "“"
	f := strings.Fields(cron)
	if len(f) != 5 || f[3] != "*" {
		return sonst
	}
	minute, stunde, monatstag, wochentag := f[0], f[1], f[2], f[4]
	if monatstag == "*" && wochentag == "*" {
		if n, ok := schritt(minute, 59); ok && stunde == "*" {
			return "alle " + strconv.Itoa(n) + " Minuten"
		}
		if n, ok := schritt(stunde, 23); ok && minute == "0" {
			return "alle " + strconv.Itoa(n) + " Stunden"
		}
	}
	m, ok := zahl(minute, 59)
	if !ok {
		return sonst
	}
	var zeiten []string
	for _, teil := range strings.Split(stunde, ",") {
		h, ok := zahl(teil, 23)
		if !ok {
			return sonst
		}
		zeiten = append(zeiten, fmt.Sprintf("%02d:%02d", h, m))
	}
	if len(zeiten) > 4 {
		return sonst
	}
	um := " um " + aufzaehlung(zeiten) + " Uhr"
	switch {
	case monatstag != "*":
		if d, ok := zahl(monatstag, 31); ok && d > 0 && wochentag == "*" {
			return "monatlich am " + strconv.Itoa(d) + "." + um
		}
	case wochentag == "*":
		return "täglich" + um
	case wochentag == "1-5":
		return "werktags" + um
	case wochentag == "0,6" || wochentag == "6,0" || wochentag == "6,7":
		return "am Wochenende" + um
	default:
		if von, bis, ok := strings.Cut(wochentag, "-"); ok {
			a, ok1 := zahl(von, 7)
			b, ok2 := zahl(bis, 7)
			if ok1 && ok2 && a < b {
				return tage[a%7] + " bis " + tage[b%7] + um
			}
			return sonst
		}
		var namen []string
		for _, teil := range strings.Split(wochentag, ",") {
			d, ok := zahl(teil, 7)
			if !ok {
				return sonst
			}
			namen = append(namen, tage[d%7])
		}
		return aufzaehlung(namen) + um
	}
	return sonst
}

func zahl(s string, bis int) (int, bool) {
	n, err := strconv.Atoi(s)
	return n, err == nil && n >= 0 && n <= bis && s != "" && s[0] != '+' && s[0] != '-'
}

func schritt(s string, bis int) (int, bool) {
	rest, ok := strings.CutPrefix(s, "*/")
	if !ok {
		return 0, false
	}
	n, ok := zahl(rest, bis)
	return n, ok && n > 1
}

func aufzaehlung(s []string) string {
	if len(s) < 2 {
		return strings.Join(s, "")
	}
	return strings.Join(s[:len(s)-1], ", ") + " und " + s[len(s)-1]
}

// terminWort nennt die Regel samt Zeitzone. lang nennt auch die hiesige; sonst steht nur eine fremde dabei.
func terminWort(cron, zone string, lang bool) string {
	switch {
	case zone != zoneHier:
		return regel(cron) + ", Zeitzone " + sauber(zone)
	case lang:
		return regel(cron) + ", deutsche Zeit"
	}
	return regel(cron)
}

// naechster nennt den Termin nach der Uhr dieses PCs; ohne Termin steht nichts da.
func naechster(at, jetzt time.Time) string {
	if at.IsZero() {
		return ""
	}
	at, jetzt = at.Local(), jetzt.Local()
	tag := func(t time.Time) string { return t.Format("2006-01-02") }
	wann := "am " + at.Format("02.01.") + ","
	switch tag(at) {
	case tag(jetzt):
		wann = "heute,"
	case tag(jetzt.AddDate(0, 0, 1)):
		wann = "morgen,"
	}
	return "nächster Termin " + wann + " " + uhr(at) + " Uhr"
}

// sauber macht aus fremdem Text eine Zeile ohne Steuer- und Richtungszeichen.
func sauber(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\r' || r == '\t' || r == '\u2028' || r == '\u2029':
			return ' '
		case unicode.IsControl(r) || unicode.Is(unicode.Cf, r):
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, ""))
}

func kurz(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + gekuerzt
}

// angaben macht aus der Eingabe (JSON-Objekt) Zeilen „Name: Wert“ in ihrer Reihenfolge, höchstens sechs.
func angaben(roh json.RawMessage) []string {
	zeilen, mehr := angabenBis(roh, maxWert, maxAngaben)
	if mehr {
		zeilen = append(zeilen, weitereAngaben)
	}
	return zeilen
}

// angabenBis kürzt Namen und Werte auf wert Zeichen und zählt höchstens n Zeilen; mehr sagt, dass etwas fehlt.
func angabenBis(roh json.RawMessage, wert, n int) (out []string, mehr bool) {
	d := json.NewDecoder(bytes.NewReader(roh))
	d.UseNumber()
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return nil, false
	}
	for d.More() {
		k, err := d.Token()
		var roher json.RawMessage
		if err != nil || d.Decode(&roher) != nil {
			return out, false
		}
		if len(out) == n {
			return out, true
		}
		name, _ := k.(string)
		text := string(roher)
		var zeichen string
		if json.Unmarshal(roher, &zeichen) == nil {
			text = zeichen
		} else {
			var kompakt bytes.Buffer
			if json.Compact(&kompakt, roher) == nil {
				text = kompakt.String()
			}
		}
		out = append(out, kurz(gross(sauber(name)), wert)+": "+kurz(sauber(text), wert))
	}
	return out, false
}

func gross(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 {
		return s
	}
	return string(unicode.ToUpper(r)) + s[n:]
}

// inWorten sind Eingabe und Werkzeuge, wie die Person sie sieht: ohne die Grenze für das Gespeicherte.
func inWorten(p Plan) (eingabe, werkzeuge string) {
	eingabe = strings.Join(angaben(p.Eingabe), "; ")
	if eingabe == "" {
		eingabe = "keine"
	}
	w := slices.Clone(p.Werkzeuge)
	slices.Sort(w)
	werkzeuge = sauber(strings.Join(w, ", "))
	if werkzeuge == "" {
		werkzeuge = "keine"
	}
	return eingabe, werkzeuge
}

// merkmale sind die Angaben eines Zeitplans, wie der Läufer sie ablegt.
func merkmale(skript string, p Plan) pipe.Zustimmung {
	eingabe, werkzeuge := inWorten(p)
	return pipe.Zustimmung{Skript: skript, Zeitplan: p.Name, Pruefwert: p.Pruefwert, Cron: abschneiden(p.Cron, 64),
		Zeitzone: abschneiden(p.Zeitzone, 64), Eingabe: abschneiden(eingabe, pipe.MaxMerkmal), Quelle: p.Quelle,
		Werkzeuge: abschneiden(werkzeuge, pipe.MaxMerkmal)}
}

// abschneiden begrenzt auf n Bytes an einer Zeichengrenze; ein „…“ am Ende zeigt es.
func abschneiden(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n - len("…")
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}

func quelle(art string) string {
	if art == "git" {
		return "Git-Ablage der Firma"
	}
	return "Skripte der Firma"
}

// unterschied nennt „bisher, jetzt“ je Merkmal; der Prüfwert kann auch für Unsichtbares abweichen. Das Neue steht
// ganz da: eingabe und werkzeuge sind die ungekürzten Worte.
func unterschied(alt, neu pipe.Zustimmung, eingabe, werkzeuge string) string {
	var s []string
	if alt.Cron != neu.Cron || alt.Zeitzone != neu.Zeitzone {
		lang := alt.Zeitzone != neu.Zeitzone
		s = append(s, "Bisher "+terminWort(alt.Cron, alt.Zeitzone, lang)+", jetzt "+terminWort(neu.Cron, neu.Zeitzone, lang)+".")
	}
	switch {
	case alt.Eingabe != neu.Eingabe:
		s = append(s, "Eingabe bisher „"+alt.Eingabe+"“, jetzt „"+eingabe+"“.")
	case strings.Contains(neu.Eingabe, "…"): // gekürzt: Der Unterschied kann dahinter liegen.
		s = append(s, "Eingabe jetzt „"+eingabe+"“.")
	}
	if alt.Quelle != neu.Quelle {
		s = append(s, "Quelle bisher „"+quelle(alt.Quelle)+"“, jetzt „"+quelle(neu.Quelle)+"“.")
	}
	// Ist eine der Listen gekürzt, sagt der Vergleich nichts: Dann steht die neue ganz da.
	switch {
	case strings.HasSuffix(alt.Werkzeuge, "…") || strings.HasSuffix(neu.Werkzeuge, "…"):
		s = append(s, "Zugriff jetzt: "+werkzeuge+".")
	case alt.Werkzeuge != neu.Werkzeuge:
		s = append(s, zugriff(alt.Werkzeuge, neu.Werkzeuge)...)
	}
	if len(s) == 0 {
		s = []string{"Die Angaben dieses Zeitplans haben sich geändert."}
	}
	return strings.Join(s, " ")
}

func zugriff(alt, neu string) []string {
	liste := func(s string) []string {
		if s == "keine" || s == "" {
			return nil
		}
		return strings.Split(s, ", ")
	}
	a, n := liste(alt), liste(neu)
	ohne := func(x, y []string) []string {
		var out []string
		for _, w := range x {
			if !slices.Contains(y, w) {
				out = append(out, w)
			}
		}
		return out
	}
	var s []string
	if dazu := ohne(n, a); len(dazu) > 0 {
		s = append(s, "Neuer Zugriff: "+strings.Join(dazu, ", ")+".")
	}
	if weg := ohne(a, n); len(weg) > 0 {
		s = append(s, "Kein Zugriff mehr auf: "+strings.Join(weg, ", ")+".")
	}
	return s
}
