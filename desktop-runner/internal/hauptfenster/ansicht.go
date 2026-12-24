package hauptfenster

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/pipe"
)

// Ansicht ist alles, was die Seite zeigt. Alle Wörter stehen hier, die Seite baut nur das Bild. Anwender lesen nie
// „Client“, „Token“ oder „Pin“; die Oberfläche siezt.
type Ansicht struct {
	Typ   string `json:"typ"`
	Stand string `json:"stand"`
	Bild  string `json:"bild"` // laden, erststart, browser, meldung, startseite, einwilligung, fernstart, eingabe

	Titel     string  `json:"titel,omitempty"`
	Text      string  `json:"text,omitempty"`
	Fusszeile string  `json:"fusszeile,omitempty"`
	Knoepfe   []Knopf `json:"knoepfe,omitempty"`

	AdresseTitel    string `json:"adresse_titel,omitempty"`
	Adresse         string `json:"adresse,omitempty"`
	AdresseFest     bool   `json:"adresse_fest,omitempty"`
	AdresseBeispiel string `json:"adresse_beispiel,omitempty"`
	AdresseHinweis  string `json:"adresse_hinweis,omitempty"`
	AdresseFehler   bool   `json:"adresse_fehler,omitempty"`
	RoboterLink     string `json:"roboter_link,omitempty"`
	RoboterText     string `json:"roboter_text,omitempty"`

	Zahl string `json:"zahl,omitempty"`

	Person       string  `json:"person,omitempty"`
	Seit         string  `json:"seit,omitempty"`
	Hinweis      string  `json:"hinweis,omitempty"`
	HinweisKnopf *Knopf  `json:"hinweis_knopf,omitempty"`
	HinweisRuhig bool    `json:"hinweis_ruhig,omitempty"` // eine Auskunft, keine Warnung
	AppsTitel    string  `json:"apps_titel,omitempty"`
	Apps         []Zeile `json:"apps,omitempty"`
	SkripteTitel string  `json:"skripte_titel,omitempty"`
	SkripteText  string  `json:"skripte_text,omitempty"`
	Skripte      []Zeile `json:"skripte,omitempty"`
	Frage        *Frage  `json:"frage,omitempty"`
	ITText       *ITText `json:"it_text,omitempty"`

	// Rueckfrage zu Fernstart und Termin, zusätzlich zum nativen Fenster (Tastaturweg).
	Rueckfrage *FensterFrage `json:"rueckfrage,omitempty"`

	// Eingabeansicht (#2202); Technisch ist der Name an der Anlage, wenn der Titel ein anderer ist.
	Technisch  string        `json:"technisch,omitempty"`
	Felder     []FeldAnsicht `json:"felder,omitempty"`
	Fehlerfeld string        `json:"fehlerfeld,omitempty"`

	// Zeitpläne und Fernstart (#2136 A2).
	Fern     *Fern     `json:"fern,omitempty"`
	Wahl     []Wahl    `json:"wahl,omitempty"`
	Merkmale []Merkmal `json:"merkmale,omitempty"`
}

// FensterFrage ist die offene Rückfrage als Kasten über den Listen: dieselben Worte wie im nativen Fenster.
type FensterFrage struct {
	Nummer string `json:"nummer"`
	Skript string `json:"skript"`
	Titel  string `json:"titel"`
	Text   string `json:"text"`
	Ja     Knopf  `json:"ja"`
	Nein   Knopf  `json:"nein"`
}

// Fern ist die Fußzeile zum Fernstart.
type Fern struct {
	Text    string `json:"text"`
	Warn    bool   `json:"warn,omitempty"` // ohne Rückfrage
	Knopf   Knopf  `json:"knopf"`
	Meldung string `json:"meldung,omitempty"`
}

// Wahl ist eine Stellung des Reglers.
type Wahl struct {
	Knopf Knopf  `json:"knopf"`
	Info  string `json:"info"`
	An    bool   `json:"an,omitempty"`
}

type Merkmal struct {
	Titel string `json:"titel"`
	Wert  string `json:"wert"`
}

type Knopf struct {
	Befehl string `json:"befehl"`
	Name   string `json:"name,omitempty"`
	Text   string `json:"text"`
	Haupt  bool   `json:"haupt,omitempty"`
	Aus    bool   `json:"aus,omitempty"`
}

// Zeile ist eine App oder ein Skript.
type Zeile struct {
	Name string `json:"name"`
	// Anzeige ist der Titel aus der Anlage; Befehle tragen weiter Name.
	Anzeige string `json:"anzeige,omitempty"`
	Info    string `json:"info,omitempty"`
	Knopf   Knopf  `json:"knopf"`
	// Beschreibung steht nur an einem Skript, das der erste Klick sofort startet; sonst zeigt sie die Eingabeansicht.
	Beschreibung string `json:"beschreibung,omitempty"`
	// OhneKnopf: Hier gibt es nichts zu starten.
	OhneKnopf bool `json:"ohne_knopf,omitempty"`
	// Ergebnis: Info nennt den Ausgang eines Laufs; die Seite sagt ihn einmal an.
	Ergebnis bool `json:"ergebnis,omitempty"`
	// Warnung hebt Info hervor: Sie erklärt, warum hier ein anderer Knopf steht.
	Warnung bool        `json:"warnung,omitempty"`
	Plaene  []PlanZeile `json:"plaene,omitempty"`
	Notiz   string      `json:"notiz,omitempty"`
}

// PlanZeile ist „Automatisch ausführen“ eines Zeitplans oder, nach einer Änderung, die Frage dazu.
type PlanZeile struct {
	Name     string  `json:"name"`
	Text     string  `json:"text"`
	Info     string  `json:"info,omitempty"`
	Schalter *Knopf  `json:"schalter,omitempty"`
	An       bool    `json:"an,omitempty"`
	Banner   *Banner `json:"banner,omitempty"`
}

type Banner struct {
	Titel string `json:"titel"`
	Text  string `json:"text"`
	Ja    Knopf  `json:"ja"`
	Nein  Knopf  `json:"nein"`
}

type Frage struct {
	Titel string `json:"titel"`
	Text  string `json:"text"`
	Ja    Knopf  `json:"ja"`
	Nein  Knopf  `json:"nein"`
}

// ITText ist die Nachricht, die der Anwender an seine IT weitergeben kann.
type ITText struct {
	Titel   string `json:"titel"`
	Text    string `json:"text"`
	Knopf   string `json:"knopf"`
	Kopiert string `json:"kopiert"`
}

type meldung struct {
	titel, text, fuss string
	knoepfe           []Knopf
}

var (
	erneutVersuchen = Knopf{Befehl: "erneut", Text: "Erneut versuchen", Haupt: true}
	erneutAnmelden  = Knopf{Befehl: "erneut", Text: "Erneut anmelden", Haupt: true}
	schliessen      = Knopf{Befehl: "schliessen", Text: "Schließen", Haupt: true}
	adresseAendern  = Knopf{Befehl: "adresse_aendern", Text: "Adresse ändern"}
	// „Erneut anmelden“ nimmt wieder das Konto des Browsers; wer das falsche hat, braucht diesen Weg (A13).
	personWechseln = Knopf{Befehl: "person_wechseln", Text: "Person wechseln"}
)

func aendern(text string) Knopf { return Knopf{Befehl: "adresse_aendern", Text: text} }

var meldungen = map[string]meldung{
	stAus: {"Die Anmeldung am PC ist ausgeschaltet",
		"Ihre Anlage ist erreichbar, erlaubt die Anmeldung über dieses Programm aber noch nicht. Einschalten kann das nur Ihre IT.", "",
		[]Knopf{erneutVersuchen, aendern("Andere Anlage")}},
	stUnerreichbar: {"Ihre Anlage antwortet nicht",
		"JanuaPort ist nur im Firmennetz erreichbar. Unterwegs oder im Homeoffice verbinden Sie zuerst das VPN.",
		"Klappt es im Firmennetz auch nicht? Dann ist die Adresse falsch oder die Anlage gerade aus. Fragen Sie Ihre IT.",
		[]Knopf{erneutVersuchen, adresseAendern}},
	stZertifikat: {"Diese Verbindung ist nicht sicher",
		"Das Zertifikat Ihrer Anlage ist ungültig. Aus Sicherheitsgründen ist keine Anmeldung möglich. Bitte wenden Sie sich an Ihre IT.", "",
		[]Knopf{erneutVersuchen, adresseAendern}},
	stNichtUnterst: {"Ihre Anlage unterstützt die Anmeldung am PC noch nicht",
		"Apps können Sie weiter im Browser öffnen, wenn Ihre IT das eingerichtet hat.", "",
		[]Knopf{schliessen, adresseAendern}},
	stZuViele: {"Zu viele Versuche", "Bitte warten Sie kurz und versuchen Sie es dann noch einmal.", "",
		[]Knopf{erneutVersuchen}},
	stFehlgeschlagen: {"Die Anmeldung hat nicht geklappt", "Es wurde nichts gestartet. Bitte versuchen Sie es noch einmal.", "",
		[]Knopf{erneutAnmelden}},
	stNichtAbgeschl: {"Die Anmeldung wurde nicht abgeschlossen",
		"Zeigt der Browser eine Fehlerseite von Microsoft? Dann fehlt Ihrer IT noch ein Eintrag für die Anmeldung am PC.", "",
		[]Knopf{erneutAnmelden}},
	stAbgebrochen: {"Die Anmeldung wurde abgebrochen", "Sie können es jederzeit noch einmal versuchen.", "",
		[]Knopf{erneutAnmelden}},
	stKeinZugriff: {"Für Sie ist die Anmeldung nicht freigegeben", "Bitte wenden Sie sich an Ihre IT.", "",
		[]Knopf{erneutAnmelden, personWechseln}},
	stPlatzGesperrt: {"Ihr Zugang ist gesperrt", "Bitte wenden Sie sich an Ihre IT.", "",
		[]Knopf{erneutAnmelden, personWechseln}},
	stGekoppelt: {"Dieser Rechner ist als Roboter-Rechner eingerichtet",
		"Er arbeitet ohne Anmeldung. Pause, Anhalten und Apps finden Sie über das JanuaPort-Symbol im Infobereich.",
		"Sie möchten sich hier mit Ihrem Firmenkonto anmelden? Das geht nur unter einem anderen Windows-Konto. Fragen Sie Ihre IT.",
		[]Knopf{schliessen}},
}

func host(adresse string) string {
	_, rest, mit := strings.Cut(adresse, "://")
	if !mit {
		rest = adresse
	}
	return strings.TrimSuffix(rest, "/")
}

// ansicht läuft unter der Sperre.
func (s *Steuerung) ansicht() Ansicht {
	a := Ansicht{Typ: "ansicht", Stand: s.st, Bild: "meldung"}
	switch s.st {
	case stLaden:
		a.Bild, a.Text = "laden", "Einen Moment …"
	case stAbmeldet:
		a.Bild, a.Text = "laden", "Sie werden abgemeldet …"
	case stAbschluss:
		a.Bild, a.Text = "laden", "Die Anmeldung wird abgeschlossen …"
	case stVerbinde:
		a.Bild, a.Text = "laden", "Die Anmeldung wird vorbereitet …"
		a.Knoepfe = []Knopf{{Befehl: "abbrechen", Text: "Abbrechen"}}
	case stErststart:
		s.erststart(&a)
	case stBrowser:
		a.Bild, a.Titel = "browser", "Weiter im Browser"
		a.Text = "Melden Sie sich dort an. Bestätigen Sie nur, wenn dieselbe Zahl erscheint:"
		if s.versuch != nil {
			a.Zahl = s.versuch.zahl
		}
		a.Knoepfe = []Knopf{{Befehl: "browser_erneut", Text: "Browser erneut öffnen"}, {Befehl: "abbrechen", Text: "Abbrechen"}}
	case stAbgelaufen:
		a.Titel, a.Text = "Bitte melden Sie sich neu an", "Ihre Anmeldung ist nicht mehr gültig. Sie gilt höchstens 12 Stunden."
		if s.laeufer.Modus == pipe.ModusPersoenlich && s.laeufer.Beschaeftigt {
			a.Hinweis = "Ein Skript läuft noch. Wenn Sie sich neu anmelden, wird es abgebrochen."
		}
		s.neuAnmeldung(&a)
	case stAbgemeldet:
		a.Titel, a.Text = "Sie sind hier abgemeldet", "Bei Microsoft sind Sie im Browser weiter angemeldet."
		a.Fusszeile = "Nutzen mehrere Personen diesen PC? Dann braucht jede ein eigenes Windows-Konto. Abmelden allein genügt nicht."
		if s.rest {
			a.Hinweis = "Die Daten auf diesem Rechner sind noch nicht vollständig gelöscht. JanuaPort holt das vor der nächsten Anmeldung nach."
		}
		s.neuAnmeldung(&a)
	case stAngemeldet:
		switch sitz := s.sitz; {
		case sitz == nil:
		case sitz.blick == "einwilligung" && sitz.wahl != nil:
			einwilligungsBild(&a, sitz)
		case sitz.blick == "fernstart" && sitz.liste.Fernstart != nil:
			fernstartBild(&a, sitz)
		case sitz.blick == "eingabe":
			sk, _ := sitz.skript(sitz.form.skript) // nachListe schließt die Ansicht, sobald das Skript fehlt
			s.eingabeBild(&a, sitz, sk)
		default:
			s.startseite(&a, sitz)
		}
	default:
		m := meldungen[s.st]
		a.Titel, a.Text, a.Fusszeile = m.titel, m.text, m.fuss
		for _, k := range m.knoepfe {
			if k.Befehl != "adresse_aendern" || !s.fest {
				a.Knoepfe = append(a.Knoepfe, k)
			}
		}
		if s.st == stAus {
			a.ITText = itText("Bitte schalten Sie in JanuaPort die Anmeldung am PC mit dem Firmenkonto ein. Unsere Anlage: " + host(s.adresse))
		}
	}
	return a
}

func itText(text string) *ITText {
	return &ITText{Titel: "Text für Ihre IT", Text: text, Knopf: "Text kopieren", Kopiert: "Kopiert"}
}

func (s *Steuerung) erststart(a *Ansicht) {
	a.Bild, a.Titel = "erststart", "Apps und Skripte Ihrer Firma auf diesem Rechner"
	a.Text = "Ihr Browser öffnet sich. Ein eigenes Passwort für JanuaPort brauchen Sie nicht."
	a.Adresse, a.AdresseFest = host(s.adresse), s.fest
	if s.fest {
		a.AdresseTitel, a.AdresseHinweis = "Ihre Anlage", "Von Ihrer IT vorgegeben."
	} else {
		a.AdresseTitel, a.AdresseBeispiel = "Adresse Ihrer Anlage", "januaport.ihre-firma.de"
		a.AdresseHinweis = "Sie bekommen sie von Ihrer IT. Nur beim ersten Mal nötig."
	}
	if s.hinweis != "" {
		a.AdresseHinweis, a.AdresseFehler = s.hinweis, true
	}
	a.Knoepfe = []Knopf{{Befehl: "anmelden", Text: "Mit Firmenkonto anmelden", Haupt: true}}
	a.RoboterLink = "Roboter-Rechner einrichten (mit Code)"
	a.RoboterText = "Nur für Rechner, die ohne Person arbeiten. Die Einrichtung läuft wie bisher mit einem Kopplungscode. Das macht Ihre IT."
}

func (s *Steuerung) neuAnmeldung(a *Ansicht) {
	a.AdresseTitel, a.Adresse, a.AdresseFest = "Ihre Anlage", host(s.adresse), s.fest
	a.Knoepfe = []Knopf{{Befehl: "anmelden", Text: "Mit Firmenkonto anmelden", Haupt: true}, {Befehl: "person_wechseln", Text: "Person wechseln"}}
	if !s.fest {
		a.Knoepfe = append(a.Knoepfe, aendern("Ändern"))
	}
}

func (s *Steuerung) startseite(a *Ansicht, sitz *sitzung) {
	a.Bild = "startseite"
	a.Person = sitz.zugang.Anzeigename
	a.Seit = "Angemeldet bis " + uhr(sitz.zugang.Ablauf) + " Uhr an " + host(s.adresse)
	a.Knoepfe = []Knopf{{Befehl: "person_wechseln", Text: "Person wechseln"}, {Befehl: "abmelden", Text: "Abmelden"}}
	if f := sitz.worte; sitz.gezeigt != nil && f != nil {
		a.Rueckfrage = &FensterFrage{Nummer: f.ID, Skript: sitz.anzeigeName(sitz.gezeigt.Skript), Titel: f.Titel, Text: strings.TrimPrefix(f.Text, f.Titel+"\n\n"),
			Ja:   Knopf{Befehl: "angebot_starten", Name: f.ID, Text: f.Ja, Haupt: true},
			Nein: Knopf{Befehl: "angebot_ablehnen", Name: f.ID, Text: f.Nein}}
	}
	aktiv := sitz.aktiv()
	a.Hinweis = s.sperrHinweis(sitz)
	switch {
	case sitz.offline:
		a.HinweisKnopf = &Knopf{Befehl: "erneut", Text: "Erneut versuchen"}
	case a.Hinweis == "" && !sitz.da:
		a.Hinweis, a.HinweisRuhig = "Apps und Skripte werden geladen …", true
	}
	if sitz.da && len(sitz.liste.Apps)+len(sitz.liste.Skripte) == 0 {
		a.Titel = "Für Sie ist noch nichts freigegeben"
		a.Text = "Die Anmeldung hat geklappt. Jetzt muss Ihre IT Ihnen noch Apps oder Skripte freigeben."
		a.ITText = itText("Ich bin im JanuaPort-Programm angemeldet, sehe aber keine Apps und Skripte. Bitte nehmen Sie mich in das passende Team auf. Konto: " + a.Person)
		a.Knoepfe = append(a.Knoepfe, Knopf{Befehl: "erneut", Text: "Erneut prüfen", Haupt: true})
	}
	if len(sitz.liste.Apps) > 0 {
		a.AppsTitel = "Apps"
		for _, app := range sitz.liste.Apps {
			a.Apps = append(a.Apps, Zeile{Name: app.Name, Anzeige: anzeigeTitel(app.Titel), Knopf: Knopf{Befehl: "app_oeffnen", Name: app.Name, Text: "Öffnen", Aus: sitz.offline}})
		}
	}
	if len(sitz.liste.Skripte) > 0 {
		a.SkripteTitel, a.SkripteText = "Skripte", "Laufen auf diesem Rechner"
		if aktiv != nil {
			a.SkripteText = "Es läuft immer nur eines. Die anderen sind danach wieder frei."
		}
		for _, sk := range sitz.liste.Skripte {
			z := s.skript(sitz, sk, aktiv)
			if sitz.liste.Fernstart != nil {
				s.plaene(&z, sitz, sk)
			}
			a.Skripte = append(a.Skripte, z)
		}
	}
	if f := sitz.liste.Fernstart; f != nil {
		a.Fern = &Fern{Text: "Fernstart: " + reglerWort[f.Regler], Warn: f.Regler == "fern", Meldung: sitz.meldung,
			Knopf: Knopf{Befehl: "fern_auf", Text: "Ändern", Aus: sitz.offline}}
	}
	laeuft := ""
	if aktiv != nil {
		laeuft = sitz.genannt(aktiv.name)
	}
	switch s.frage {
	case "abmelden":
		a.Frage = frage("Abmelden?", "Abmelden", a.Person, laeuft)
		if sitz.gespeichert {
			a.Frage.Text += " Ihre Auswahl „Automatisch ausführen“ bleibt für Ihre nächste Anmeldung gespeichert."
		}
	case "wechseln":
		a.Frage = frage("Person wechseln?", "Person wechseln", a.Person, laeuft)
		if sitz.gespeichert {
			a.Frage.Text += " Auch Ihre Auswahl „Automatisch ausführen“ wird gelöscht."
		}
	}
}

// sperrHinweis nennt, warum gerade nichts gestartet werden kann.
func (s *Steuerung) sperrHinweis(sitz *sitzung) string {
	switch {
	case sitz.offline:
		return "Keine Verbindung zu Ihrer Anlage. Öffnen und Starten geht erst wieder mit Verbindung."
	case s.laeufer.Zustand == "pausiert":
		return "JanuaPort macht Pause. Beenden Sie die Pause über das Symbol im Infobereich."
	case s.laeufer.Zustand == "angehalten":
		return "JanuaPort ist angehalten. Setzen Sie es über das Symbol im Infobereich fort."
	case s.laeufer.Zustand == "stoerung":
		return "JanuaPort meldet eine Störung. Bitte wenden Sie sich an Ihre IT."
	}
	return ""
}

func frage(titel, ja, person, aktiv string) *Frage {
	text := "Danach sind die App-Daten und Ergebnisse von " + person + " auf diesem Rechner gelöscht."
	if aktiv != "" {
		text = aktiv + " läuft noch und wird abgebrochen. " + text
	}
	return &Frage{Titel: titel, Text: text, Ja: Knopf{Befehl: "ja", Text: ja}, Nein: Knopf{Befehl: "nein", Text: "Angemeldet bleiben", Haupt: true}}
}

func (s *Steuerung) skript(sitz *sitzung, sk Skript, aktiv *lauf) Zeile {
	z := Zeile{Name: sk.Name, Anzeige: anzeigeTitel(sk.Titel), Knopf: Knopf{Befehl: "starten", Name: sk.Name, Text: "Starten"}}
	if len(sk.Felder) > 0 {
		z.Knopf.Text = "Starten …"
	} else if !sk.NichtStartbar {
		z.Beschreibung = kurz(sauber(sk.Beschreibung), maxBeschreibung)
	}
	z.Knopf.Aus = aktiv != nil || sitz.offline || s.laeufer.Zustand != "arbeitet"
	dauer := ""
	if sk.Hoechstdauer > 0 {
		dauer = "Dauert bis zu " + spanne(sk.Hoechstdauer+time.Minute-time.Second)
	}
	z.Info = dauer
	if z.Anzeige != "" {
		z.Info = strings.Replace(dauer, "Dauert", "dauert", 1) // steht hinter dem technischen Namen
	}
	l := sitz.lauf[sk.Name]
	if l != nil && l.aktiv {
		z.Info = "Läuft seit " + verstrichen(s.cfg.jetzt().Sub(l.seit)) + herkunftWort[l.herkunft]
		z.Knopf = Knopf{Befehl: "lauf_abbrechen", Name: sk.Name, Text: "Abbrechen", Aus: l.run == ""}
		return z
	}
	rest := sitz.zugang.Ablauf.Sub(s.cfg.jetzt())
	switch {
	case l != nil && l.ende != "":
		z.Info, z.Ergebnis = ergebnis(l.ende)+" um "+uhr(l.um)+" Uhr", true
	case l != nil && l.code != "" && l.code != "restzeit":
		z.Info, z.Ergebnis = ablehnung(l.code), true
	}
	if sk.NichtStartbar {
		if !z.Ergebnis {
			z.Info = nichtStartbarSatz
		}
		z.OhneKnopf = true
		return z
	}
	if s.zuKurz(sitz, sk) {
		z.Info, z.Ergebnis, z.Warnung = dauer+", Ihre Anmeldung endet aber in "+spanne(rest)+".", false, true
		z.Knopf = Knopf{Befehl: "neu_anmelden", Text: "Neu anmelden", Aus: aktiv != nil}
	}
	return z
}

// zuKurz: Die Anmeldung endet vor der Höchstlaufzeit, nach der Uhr hier oder nach dem Urteil der Anlage.
func (s *Steuerung) zuKurz(sitz *sitzung, sk Skript) bool {
	l := sitz.lauf[sk.Name]
	return !sk.NichtStartbar && (sitz.zugang.Ablauf.Sub(s.cfg.jetzt()) < sk.Hoechstdauer || l != nil && !l.aktiv && l.code == "restzeit")
}

// restzeit sagt, ob „Neu anmelden“ gerade angeboten ist.
func (s *Steuerung) restzeit(sitz *sitzung) bool {
	if sitz.aktiv() != nil {
		return false
	}
	return slices.ContainsFunc(sitz.liste.Skripte, func(sk Skript) bool { return s.zuKurz(sitz, sk) })
}

var (
	reglerWort    = map[string]string{"aus": "aus", "bestaetigen": "mit Rückfrage", "fern": "ohne Rückfrage"}
	herkunftWort  = map[string]string{"ki": ", gestartet von Ihrer KI", "verwaltung": ", gestartet über die Verwaltungsoberfläche", "zeitplan": ", nach Zeitplan"}
	automatikWort = "Automatisch ausführen"
)

// plaene hängt je Zeitplan „Automatisch ausführen“ an die Zeile; nach einer Änderung statt dessen die Frage.
func (s *Steuerung) plaene(z *Zeile, sitz *sitzung, sk Skript) {
	for _, p := range sk.Plaene {
		key := planKey(sk.Name, p.Name)
		stand, geladen := sitz.zust[key]
		pz := PlanZeile{Name: key, Text: automatikWort, Info: terminWort(p.Cron, p.Zeitzone, false)}
		if geladen && stand.Pruefwert != "" && stand.Pruefwert != p.Pruefwert {
			name := key + "/" + p.Pruefwert
			eingabe, werkzeuge := inWorten(p)
			text := unterschied(stand, merkmale(sk.Name, p), eingabe, werkzeuge)
			if t := sitz.technisch(sk.Name); t != "" {
				text += " " + t + "."
			}
			pz.Banner = &Banner{Titel: "Zeitplan geändert: " + sitz.genannt(sk.Name),
				Text: text + " Soll das Skript hier weiter automatisch laufen? Bis Sie entscheiden, läuft es nicht von allein.",
				Ja:   Knopf{Befehl: "weiter_auto", Name: name, Text: "Weiter automatisch"},
				Nein: Knopf{Befehl: "nicht_mehr", Name: name, Text: "Nicht mehr"}}
		} else {
			pz.An = sitz.zugestimmt(key, p.Pruefwert)
			pz.Schalter = &Knopf{Befehl: "automatik", Name: key, Text: automatikWort, Aus: !geladen}
			if pz.An {
				z.Notiz = "Nur solange JanuaPort offen ist. Arbeiten Sie gerade am PC, fragen wir Sie vorher."
				pz.Info = "· " + pz.Info
				if n := naechster(p.Naechster, s.cfg.jetzt()); n != "" {
					pz.Info += ", " + n
				}
			}
		}
		z.Plaene = append(z.Plaene, pz)
	}
}

// einwilligungsBild zeigt, worauf sich „Einschalten“ bezieht (D7).
func einwilligungsBild(a *Ansicht, sitz *sitzung) {
	w := sitz.wahl
	eingabe, werkzeuge := inWorten(w.plan)
	a.Stand, a.Bild = "einwilligung", "einwilligung"
	a.Titel = sitz.genannt(w.skript) + " automatisch ausführen?"
	if sitz.technisch(w.skript) != "" {
		a.Merkmale = []Merkmal{{"Skript", w.skript}}
	}
	a.Merkmale = append(a.Merkmale, []Merkmal{{"Termin", terminWort(w.plan.Cron, w.plan.Zeitzone, true)}, {"Eingabe", eingabe},
		{"Zugriff", werkzeuge}, {"Quelle", quelle(w.plan.Quelle)}}...)
	a.Text = "Das Skript läuft nur, solange JanuaPort offen ist. Arbeiten Sie zum Termin gerade am PC, fragen wir Sie vorher. Ohne Antwort in 5 Minuten entfällt der Termin."
	a.Fusszeile = "Ändert sich etwas an diesen Angaben, fragen wir Sie neu. Ein neuer Stand desselben Skripts mit gleicher Quelle und gleichem Zugriff läuft weiter."
	if w.neu {
		a.Hinweis = "Der Zeitplan hat sich inzwischen geändert. Prüfen Sie die Angaben noch einmal."
	}
	a.Knoepfe = []Knopf{{Befehl: "einschalten", Name: w.stand(), Text: "Einschalten", Haupt: true}, {Befehl: "nein", Text: "Abbrechen"}}
}

func fernstartBild(a *Ansicht, sitz *sitzung) {
	f := sitz.liste.Fernstart
	a.Stand, a.Bild, a.Titel = "fernstart", "fernstart", "Fernstart"
	a.Text = "Ihre eigene KI kann Skripte auf diesem PC starten. Sie selbst können es auch über die Verwaltungsoberfläche. Andere Personen können das nicht."
	wahl := func(wert, text, info string, aus bool) Wahl {
		return Wahl{Knopf: Knopf{Befehl: "fern", Name: wert, Text: text, Aus: aus || sitz.offline}, Info: info, An: f.Regler == wert}
	}
	ohne := "Ihre KI startet Skripte sofort, auch während Sie arbeiten."
	if !f.OhneRueckfrageErlaubt {
		ohne = "Ihre IT hat das nicht erlaubt."
	}
	a.Wahl = []Wahl{
		wahl("aus", "Aus", "Nur Sie starten Skripte, hier in diesem Fenster. Eingeschaltete Zeitpläne laufen weiter.", false),
		wahl("bestaetigen", "Mit Rückfrage", "Sie entscheiden bei jedem Start.", false),
		wahl("fern", "Ohne Rückfrage", ohne, !f.OhneRueckfrageErlaubt),
	}
	a.Fusszeile = "Gilt, bis Ihre Anmeldung endet. Danach steht der Fernstart wieder auf „Mit Rückfrage“."
	a.Knoepfe = []Knopf{{Befehl: "fern_zu", Text: "Fertig", Haupt: true}}
}

func ergebnis(ende string) string {
	switch ende {
	case "ok":
		return "Fertig"
	case "cancelled":
		return "Abgebrochen"
	case "limit", "timeout":
		return "Zu lange gelaufen, beendet"
	case "refused", "denied":
		return "Nicht gestartet"
	}
	return "Nicht geklappt"
}

func ablehnung(code string) string {
	switch code {
	case "belegt":
		return "Es läuft schon etwas. Bitte warten Sie, bis es fertig ist."
	case "nicht_bereit":
		return "Noch nicht bereit. Bitte versuchen Sie es in ein paar Minuten noch einmal."
	case "nicht_verbunden":
		return "JanuaPort ist auf diesem Rechner noch nicht verbunden. Bitte versuchen Sie es gleich noch einmal."
	case "kein_zugriff":
		return "Dafür haben Sie keine Freigabe mehr."
	case "angehalten":
		return "Ihre IT hat das angehalten."
	case "zu_viele":
		return "Zu viele Versuche. Bitte warten Sie kurz."
	case "geaendert":
		return "Nicht gestartet: Das Skript wurde inzwischen geändert."
	case "nicht_startbar":
		return nichtStartbarSatz
	}
	return "Nicht geklappt. Bitte versuchen Sie es noch einmal."
}

func uhr(t time.Time) string { return t.Local().Format("15:04") }

// spanne nennt volle Stunden und Minuten.
func spanne(d time.Duration) string {
	minuten := max(int(d/time.Minute), 0)
	stunden := minuten / 60
	minuten %= 60
	wort := func(n int, eins, viele string) string {
		if n == 1 {
			return "1 " + eins
		}
		return fmt.Sprintf("%d %s", n, viele)
	}
	switch {
	case stunden == 0:
		return wort(minuten, "Minute", "Minuten")
	case minuten == 0:
		return wort(stunden, "Stunde", "Stunden")
	}
	return wort(stunden, "Stunde", "Stunden") + " " + wort(minuten, "Minute", "Minuten")
}

func verstrichen(d time.Duration) string {
	sek := max(int(d/time.Second), 0)
	if sek >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", sek/3600, sek/60%60, sek%60)
	}
	return fmt.Sprintf("%d:%02d", sek/60, sek%60)
}
