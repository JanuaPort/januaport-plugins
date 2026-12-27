package hauptfenster

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Eingabeansicht eines Skripts (JanuaPort/januaport#2202). Die Felder leitet die Anlage aus dem Schema ab und prüft
// sie; hier werden nur die Texte der Seite in JSON-Werte übersetzt. Eingaben leben in der Seite und für die Dauer des
// Starts im Aufruf; das Fenster hält keine davon.

const (
	maxTitel        = 80
	maxBeschreibung = 300
	maxHilfe        = 200
	maxAuswahl      = 200 // wie der Kern: Verschiedene Werte sehen nie gleich aus

	nichtStartbarSatz = "Dieses Skript lässt sich hier noch nicht starten, weil es eine besondere Eingabe braucht. Bitte wenden Sie sich an Ihre IT."
	geaendertSatz     = "Das Skript hat sich geändert. Bitte prüfen Sie die Angaben noch einmal."
)

var (
	ganzzahlForm = regexp.MustCompile(`^-?[0-9]+$`)
	zahlForm     = regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?$`)
	// Ein Punkt mit genau drei Ziffern dahinter liest sich auf Deutsch als Tausenderpunkt und wird nicht geraten.
	tausenderForm = regexp.MustCompile(`^-?[1-9][0-9]{0,2}(\.[0-9]{3})+$`)
	fuehrendeNull = regexp.MustCompile(`^(-?)0+([0-9])`)
)

// formular ist die offene Eingabeansicht.
type formular struct {
	skript      string
	lauf        *lauf // der Start, der gerade unterwegs ist
	fehlerFeld  string
	fehlerGrund string
	hinweis     string
	// Die Felder, die die Seite zuletzt bekam, und seit wann, wenn sie sich unter der offenen Ansicht geändert haben.
	gezeigt    []Feld
	gewechselt time.Time
}

// zeigtEingabe merkt sich, was die Seite jetzt zeigt. Läuft unter der Sperre.
func (s *Steuerung) zeigtEingabe() {
	if s.sitz == nil || s.sitz.form == nil {
		return
	}
	f := s.sitz.form
	sk, ok := s.sitz.skript(f.skript)
	if !ok || reflect.DeepEqual(f.gezeigt, sk.Felder) {
		return
	}
	if f.gezeigt != nil {
		f.gewechselt = s.cfg.jetzt()
	}
	f.gezeigt = sk.Felder
}

// veraltet: Der Klick galt womöglich noch den alten Feldern. Eine Auswahl kommt als Position; sie träfe sonst einen
// anderen Wert als den gesehenen.
func (s *Steuerung) veraltet(f *formular, sk Skript) bool {
	return f.gezeigt != nil && (!reflect.DeepEqual(f.gezeigt, sk.Felder) || s.cfg.jetzt().Sub(f.gewechselt) < s.cfg.klickSperre())
}

// FeldAnsicht ist ein Eingabefeld, wie die Seite es zeigt. Art ist text, zahl oder auswahl.
type FeldAnsicht struct {
	Name     string   `json:"name"`
	Titel    string   `json:"titel"`
	Hilfe    string   `json:"hilfe,omitempty"`
	Art      string   `json:"art"`
	Pflicht  bool     `json:"pflicht,omitempty"`
	Wert     string   `json:"wert,omitempty"` // Vorgabe
	Optionen []Option `json:"optionen,omitempty"`
	Fehler   string   `json:"fehler,omitempty"`
}

// Option ist eine Auswahl; Wert ist, was die Seite zurückschickt.
type Option struct {
	Wert string `json:"wert"`
	Text string `json:"text"`
}

// anzeigeTitel ist der fremde Titel als eine kurze Zeile.
func anzeigeTitel(titel string) string {
	return kurz(strings.TrimSpace(sauber(titel)), maxTitel)
}

// anzeigeName ist der Titel des Skripts, ohne Titel sein technischer Name.
func (s *sitzung) anzeigeName(skript string) string {
	if sk, ok := s.skript(skript); ok {
		if t := anzeigeTitel(sk.Titel); t != "" {
			return t
		}
	}
	return skript
}

// genannt ist der Anzeigename in Anführungszeichen; der fremde Text kann sie nicht schließen.
func (s *sitzung) genannt(skript string) string {
	return "„" + ohneAnfuehrung.Replace(s.anzeigeName(skript)) + "“"
}

// technisch ist die Zeile, die in Rückfrage und Hinweis neben einem Titel steht: Er stammt aus dem Manifest und
// könnte täuschen.
func (s *sitzung) technisch(skript string) string {
	if s.anzeigeName(skript) == skript {
		return ""
	}
	return "Technischer Name: " + skript
}

func (s *sitzung) skript(name string) (Skript, bool) {
	i := slices.IndexFunc(s.liste.Skripte, func(sk Skript) bool { return sk.Name == name })
	if i < 0 {
		return Skript{}, false
	}
	return s.liste.Skripte[i], true
}

// darfStarten: Läuft unter der Sperre.
func (s *Steuerung) darfStarten(sitz *sitzung, sk Skript) bool {
	return !sk.NichtStartbar && !sitz.offline && sitz.aktiv() == nil && s.laeufer.Zustand == "arbeitet" &&
		sitz.zugang.Ablauf.Sub(s.cfg.jetzt()) >= sk.Hoechstdauer
}

func schliesseFormular(sitz *sitzung) {
	sitz.blick, sitz.form = "", nil
}

// sendeEingabe ist „Starten“ in der Ansicht. werte ist ein Objekt aus Feldname und Text. Läuft unter der Sperre.
func (s *Steuerung) sendeEingabe(sitz *sitzung, name, werte string) []func() {
	f := sitz.form
	if f == nil || f.skript != name || f.lauf != nil {
		return nil
	}
	sk, ok := sitz.skript(name)
	texte := flachesObjekt(werte)
	if !ok || texte == nil || !s.darfStarten(sitz, sk) {
		return nil
	}
	f.fehlerFeld, f.fehlerGrund, f.hinweis = "", "", ""
	if s.veraltet(f, sk) {
		f.hinweis = geaendertSatz
		return nil
	}
	eingabe, fehler := baueEingabe(sk.Felder, texte)
	if fehler != nil {
		f.zeige(sk, fehler)
		return nil
	}
	vorher := sitz.lauf[name]
	l := &lauf{name: name, aktiv: true, seit: s.cfg.jetzt()}
	sitz.lauf[name], f.lauf = l, l
	var abgewiesen *EingabeFehler
	starten := func(ctx context.Context) (Lauf, error) {
		lauf, err := sitz.zugang.Sitzung.Starten(ctx, name, eingabe)
		errors.As(err, &abgewiesen)
		return lauf, err
	}
	abgelehnt := func(klasse string) []func() {
		if vorher == nil {
			delete(sitz.lauf, name)
		} else {
			sitz.lauf[name] = vorher
		}
		if sitz.form != f {
			return nil
		}
		f.lauf = nil
		switch klasse {
		case "eingabe_ungueltig":
			if abgewiesen != nil {
				f.zeige(sk, abgewiesen)
				return []func(){func() { go s.lade(sitz) }}
			}
		case "restzeit", "kein_zugriff", "nicht_startbar":
			// Das steht an der Zeile: Hier lässt es sich nicht beheben.
			l.aktiv, l.code, sitz.lauf[name] = false, klasse, l
			schliesseFormular(sitz)
			return []func(){func() { go s.lade(sitz) }}
		case "unerreichbar":
			f.hinweis = "Keine Verbindung zu Ihrer Anlage. Bitte versuchen Sie es noch einmal."
			return nil
		}
		f.hinweis = ablehnung(klasse)
		return nil
	}
	return []func(){func() { go s.laufe(sitz, l, starten, abgelehnt) }}
}

// zeige stellt den Fehler an sein Feld. Nennt er keines, das hier steht, hat sich das Skript geändert.
func (f *formular) zeige(sk Skript, fehler *EingabeFehler) {
	if fehler.Grund == "unbekannt" || !slices.ContainsFunc(sk.Felder, func(x Feld) bool { return x.Name == fehler.Feld }) {
		f.hinweis = geaendertSatz
		return
	}
	f.fehlerFeld, f.fehlerGrund = fehler.Feld, fehler.Grund
}

// baueEingabe übersetzt die Texte der Seite in das Objekt für die Anlage. Ein leeres Feld fehlt darin.
func baueEingabe(felder []Feld, texte map[string]string) (json.RawMessage, *EingabeFehler) {
	for name := range texte {
		if !slices.ContainsFunc(felder, func(f Feld) bool { return f.Name == name }) {
			return nil, &EingabeFehler{Grund: "unbekannt"}
		}
	}
	out := map[string]json.RawMessage{}
	for _, f := range felder {
		wert, grund := feldWert(f, texte[f.Name])
		switch {
		case grund != "":
			return nil, &EingabeFehler{Feld: f.Name, Grund: grund}
		case wert != nil:
			out[f.Name] = wert
		case f.Pflicht:
			return nil, &EingabeFehler{Feld: f.Name, Grund: "fehlt"}
		}
	}
	b, err := json.Marshal(out)
	if err != nil {
		return nil, &EingabeFehler{Grund: "unbekannt"}
	}
	return b, nil
}

// feldWert ist der JSON-Wert zu einem Text; nil ohne Fehler heißt: nicht ausgefüllt.
func feldWert(f Feld, text string) (json.RawMessage, string) {
	switch f.Art {
	case "zahl", "ganzzahl":
		return zahlWert(f.Art, strings.TrimSpace(text))
	}
	if text == "" {
		return nil, ""
	}
	switch f.Art {
	case "text":
		b, err := json.Marshal(text)
		if err != nil {
			return nil, "typ"
		}
		return b, ""
	case "ja_nein":
		if text == "true" || text == "false" {
			return json.RawMessage(text), ""
		}
	case "auswahl":
		if i, err := strconv.Atoi(text); err == nil && i >= 0 && i < len(f.Werte) && strconv.Itoa(i) == text {
			return f.Werte[i], ""
		}
	}
	return nil, "auswahl"
}

// zahlWert nimmt Komma oder Punkt als Dezimalzeichen.
func zahlWert(art, text string) (json.RawMessage, string) {
	if text == "" {
		return nil, ""
	}
	if tausenderForm.MatchString(text) {
		return nil, "typ"
	}
	text = strings.Replace(text, ",", ".", 1)
	form := zahlForm
	if art == "ganzzahl" {
		form = ganzzahlForm
	}
	if !form.MatchString(text) {
		return nil, "typ"
	}
	return json.RawMessage(fuehrendeNull.ReplaceAllString(text, "$1$2")), ""
}

// eingabeBild ist die Ansicht „Skript starten“ mit Titel, Beschreibung und Feldern.
func (s *Steuerung) eingabeBild(a *Ansicht, sitz *sitzung, sk Skript) {
	f := sitz.form
	a.Stand, a.Bild = "eingabe", "eingabe"
	a.Titel = sitz.anzeigeName(sk.Name)
	if a.Titel != sk.Name {
		a.Technisch = sk.Name
	}
	a.Text = kurz(sauber(sk.Beschreibung), maxBeschreibung)
	a.Fehlerfeld = f.fehlerFeld
	for _, x := range sk.Felder {
		v := feldAnsicht(x)
		if x.Name == f.fehlerFeld {
			v.Fehler = fehlerSatz(x, f.fehlerGrund)
		}
		a.Felder = append(a.Felder, v)
	}
	unterscheide(a.Felder)
	a.Hinweis = f.hinweis
	if a.Hinweis == "" {
		a.Hinweis = s.sperrHinweis(sitz)
	}
	wartet := f.lauf != nil
	if aktiv := sitz.aktiv(); a.Hinweis == "" && aktiv != nil && !wartet {
		a.Hinweis = sitz.genannt(aktiv.name) + " läuft gerade. Danach können Sie starten."
	}
	rest := sitz.zugang.Ablauf.Sub(s.cfg.jetzt())
	if a.Hinweis == "" && rest < sk.Hoechstdauer {
		a.Hinweis = "Ihre Anmeldung endet in " + spanne(rest+time.Minute-time.Second) + ". So lange kann das Skript nicht mehr laufen."
	}
	a.Knoepfe = []Knopf{
		{Befehl: "eingabe_starten", Name: sk.Name, Text: "Starten", Haupt: true, Aus: wartet || !s.darfStarten(sitz, sk)},
		{Befehl: "eingabe_zu", Text: "Abbrechen", Aus: wartet},
	}
}

func feldAnsicht(f Feld) FeldAnsicht {
	v := FeldAnsicht{Name: f.Name, Titel: anzeigeTitel(f.Titel), Hilfe: kurz(sauber(f.Hilfe), maxHilfe), Pflicht: f.Pflicht, Art: f.Art}
	if v.Titel == "" {
		v.Titel = f.Name
	}
	if !f.Pflicht {
		v.Titel += " (freiwillig)"
	}
	switch f.Art {
	case "text":
		v.Wert = vorgabeText(f.Vorgabe)
	case "zahl", "ganzzahl":
		v.Art, v.Wert = "zahl", zahlText(string(f.Vorgabe))
	case "ja_nein":
		v.Art = "auswahl"
		v.Optionen = []Option{leereOption(f.Pflicht), {"true", "Ja"}, {"false", "Nein"}}
		if w := string(f.Vorgabe); w == "true" || w == "false" {
			v.Wert = w
		}
	case "auswahl":
		v.Optionen = []Option{leereOption(f.Pflicht)}
		for i, w := range f.Werte {
			var text string
			if json.Unmarshal(w, &text) != nil {
				text = zahlText(string(w))
			}
			v.Optionen = append(v.Optionen, Option{strconv.Itoa(i), kurz(sauber(text), maxAuswahl)})
			if len(f.Vorgabe) > 0 && bytes.Equal(w, f.Vorgabe) {
				v.Wert = strconv.Itoa(i)
			}
		}
	}
	return v
}

// unterscheide setzt den technischen Namen nur an Felder mit demselben Titel.
func unterscheide(felder []FeldAnsicht) {
	zahl := map[string]int{}
	for _, f := range felder {
		zahl[f.Titel]++
	}
	for i, f := range felder {
		if zahl[f.Titel] > 1 {
			felder[i].Titel += " · " + f.Name
		}
	}
}

func leereOption(pflicht bool) Option {
	if pflicht {
		return Option{"", "Bitte wählen"}
	}
	return Option{"", "Keine Angabe"}
}

// vorgabeText zeigt eine Vorgabe nur, wenn das Gezeigte auch das ist, was gesendet würde.
func vorgabeText(roh json.RawMessage) string {
	var s string
	if json.Unmarshal(roh, &s) != nil || sauber(s) != s {
		return ""
	}
	return s
}

// zahlText schreibt eine Zahl der Anlage mit Komma.
func zahlText(s string) string { return strings.Replace(s, ".", ",", 1) }

func fehlerSatz(f Feld, grund string) string {
	switch grund {
	case "fehlt":
		return "Bitte füllen Sie dieses Feld aus."
	case "typ":
		switch f.Art {
		case "zahl":
			return "Bitte geben Sie eine Zahl ein, ohne Tausenderpunkt und mit Komma für Nachkommastellen."
		case "ganzzahl":
			return "Bitte geben Sie eine ganze Zahl ein. Ohne Tausenderpunkt."
		}
		return "Bitte geben Sie hier einen gültigen Wert ein."
	case "auswahl":
		return "Bitte wählen Sie einen der Werte."
	case "zu_klein":
		return "Der Wert ist zu klein." + grenzen(f)
	case "zu_gross":
		return "Der Wert ist zu groß." + grenzen(f)
	case "zu_kurz":
		return "Der Text ist zu kurz."
	case "zu_lang":
		if f.MaxLaenge != nil {
			return "Der Text ist zu lang. Höchstens " + strconv.Itoa(*f.MaxLaenge) + " Zeichen."
		}
		return "Der Text ist zu lang."
	}
	return "Bitte prüfen Sie diese Angabe."
}

func grenzen(f Feld) string {
	min, max := kurz(zahlText(sauber(f.Min)), maxTitel), kurz(zahlText(sauber(f.Max)), maxTitel)
	switch {
	case min != "" && max != "":
		return " Mindestens " + min + ", höchstens " + max + "."
	case min != "":
		return " Mindestens " + min + "."
	case max != "":
		return " Höchstens " + max + "."
	}
	return ""
}
