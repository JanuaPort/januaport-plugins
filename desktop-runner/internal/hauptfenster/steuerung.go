package hauptfenster

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/anmeldung"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/pipe"
)

// Stände des Fensters. Jeder ist zugleich der Schlüssel seiner Texte (ansicht.go).
const (
	stLaden          = "laden"
	stErststart      = "erststart"
	stVerbinde       = "verbinde"
	stBrowser        = "browser"
	stAbschluss      = "abschluss"
	stAngemeldet     = "angemeldet"
	stAbmeldet       = "abmeldet"
	stAbgemeldet     = "abgemeldet"
	stAbgelaufen     = "abgelaufen"
	stGekoppelt      = "gekoppelt"
	stAus            = "aus"
	stUnerreichbar   = "unerreichbar"
	stZertifikat     = "zertifikat"
	stNichtUnterst   = "nicht_unterstuetzt"
	stZuViele        = "zu_viele"
	stFehlgeschlagen = "fehlgeschlagen"
	stNichtAbgeschl  = "nicht_abgeschlossen"
	stAbgebrochen    = "abgebrochen"
	stKeinZugriff    = "kein_zugriff"
	stPlatzGesperrt  = "platz_gesperrt"
)

// Phasen eines Anmeldeversuchs.
const (
	phAufraeumen  = iota + 1 // der Läufer beendet erst eine alte Sitzung
	phVorbereiten            // der Läufer erzeugt das Geheimnis
	phKern                   // Start bei der Anlage und Warten auf den Browser
	phFertig                 // der Läufer holt sein Zugangstoken
)

// versuch ist genau eine Anmeldung.
type versuch struct {
	phase    int
	zurueck  string
	adresse  string
	wechseln bool
	ctx      context.Context
	abbruch  context.CancelFunc
	url      string
	zahl     string
	sitz     *sitzung // steht erst in phFertig
}

// lauf ist der eine Skriptlauf, den dieses Fenster gestartet hat.
type lauf struct {
	name  string
	run   string
	seit  time.Time
	um    time.Time
	aktiv bool
	ende  string // fertig gelaufen: ok, cancelled, …
	code  string // nicht gestartet: belegt, restzeit, …
	// herkunft: leer beim Klick, sonst ki, verwaltung oder zeitplan.
	herkunft string
}

type sitzung struct {
	zugang  Zugang
	anlage  Anlage
	ctx     context.Context
	abbruch context.CancelFunc
	liste   Liste
	da      bool
	offline bool
	lauf    map[string]*lauf

	// Zeitpläne und Fernstart (angebot.go).
	person      string // Marke für den Läufer, nie ein Name
	keinAngebot bool   // die Anlage kennt die Route nicht
	gezeigt     *Angebot
	worte       *Rueckfrage     // die Frage zu gezeigt in Worten
	erledigt    map[string]bool // angenommene und abgelehnte Angebote
	fragen      map[string]bool // der Kern verlangt die Rückfrage
	zust        map[string]pipe.Zustimmung
	angefragt   map[string]bool
	gespeichert bool   // der Läufer hält irgendeine Auswahl
	blick       string // "", "fernstart", "einwilligung" oder "eingabe"
	wahl        *einwilligung
	form        *formular
	meldung     string
	meldungNr   int
	stellt      bool   // eine Stellung des Reglers ist unterwegs
	wunsch      string // die zuletzt gewählte Stellung, die noch folgt
	// warteBis: Vor diesem Augenblick wird ein abgewiesenes Angebot nicht wieder von allein angenommen.
	warteBis map[string]time.Time
}

func (s *sitzung) aktiv() *lauf {
	for _, l := range s.lauf {
		if l.aktiv {
			return l
		}
	}
	return nil
}

// abgelaufen prüft die Uhr vor jedem Aufruf: Nach dem Ablauf wird mit dem Geheimnis nicht mehr gefragt, auch wenn
// ein Zeitgeber im Ruhezustand nicht lief.
func (s *Steuerung) abgelaufen(sitz *sitzung) bool {
	if s.cfg.jetzt().Before(sitz.zugang.Ablauf) {
		return false
	}
	s.tu(func() []func() { return s.endeVonAussen(sitz) })
	return true
}

func (s *sitzung) schliessen() {
	s.abbruch()
	s.zugang.Sitzung.Close()
	s.anlage.Close()
}

// Steuerung ist nebenläufig sicher. Wirkungen nach außen laufen nie unter der Sperre.
type Steuerung struct {
	cfg     Config
	ctx     context.Context
	abbruch context.CancelFunc

	mu       sync.Mutex
	zu       bool
	st       string
	adresse  string
	fest     bool
	hinweis  string // Fehler zur Adresse
	frage    string // "abmelden" oder "wechseln"
	laeufer  pipe.Message
	versuch  *versuch
	sitz     *sitzung
	abschied string // Ziel, solange auf den Läufer gewartet wird
	rest     bool   // der Läufer konnte noch nicht alles löschen
	warten   uint64 // zählt die Wartezeiten auf den Läufer
	gesendet []byte
	// Der Kasten der Rückfrage, wie ihn die Seite zuletzt bekam: Nummer, Beginn seiner Sperre und der Augenblick, in
	// dem sich die Knöpfe darunter zuletzt verschoben haben.
	kastenID               string
	kastenSeit, verschoben time.Time
	vorn                   bool // das Fenster kam nach vorn: kein Knopf behält den Fokus (F3)
	// Seit wann die Seite den jetzigen Stand der Einwilligung zeigt.
	einwStand string
	einwSeit  time.Time

	zeigeMu  sync.Mutex // ordnet die Aufrufe der nativen Rückfrage
	gemeldet string     // Angebot, das sie gerade zeigt
}

func Neu(cfg Config) *Steuerung {
	s := &Steuerung{cfg: cfg, st: stLaden}
	s.ctx, s.abbruch = context.WithCancel(context.Background())
	return s
}

// Close bricht offene Aufrufe ab. Es meldet nicht ab: Die Sitzung des Läufers und ein laufendes Skript bleiben.
func (s *Steuerung) Close() {
	s.mu.Lock()
	s.zu = true
	sitz := s.sitz
	s.sitz, s.versuch = nil, nil
	s.mu.Unlock()
	s.abbruch()
	if sitz != nil {
		sitz.schliessen()
	}
}

// tu ändert den Stand unter der Sperre und führt die Wirkungen danach in ihrer Reihenfolge aus.
func (s *Steuerung) tu(f func() []func()) {
	s.mu.Lock()
	if s.zu {
		s.mu.Unlock()
		return
	}
	wirkungen := f()
	s.mu.Unlock()
	for _, w := range wirkungen {
		w()
	}
	s.wake()
}

func (s *Steuerung) wake() {
	if s.cfg.Wake != nil {
		s.cfg.Wake()
	}
}

// Bereit sagt, ob der Läufer schon seinen Zustand genannt hat; vorher kennt das Fenster kein Bild.
func (s *Steuerung) Bereit() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st != stLaden
}

// Persoenlich sagt, ob dieser Rechner ohne Kopplung läuft und das Fenster also gebraucht wird.
func (s *Steuerung) Persoenlich() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st != stLaden && s.st != stGekoppelt
}

// Beschaeftigt sagt, ob auf diesem Rechner gerade ein Skript läuft (auch für ein Update, Paket B).
func (s *Steuerung) Beschaeftigt() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.laeufer.Beschaeftigt || s.sitz != nil && s.sitz.aktiv() != nil
}

func (s *Steuerung) sende(m pipe.Message) func() {
	return func() { s.cfg.Laeufer(m) }
}

// frist meldet, wenn der Läufer auf die letzte Nachricht nicht antwortet.
func (s *Steuerung) frist() func() {
	s.warten++
	nr := s.warten
	return func() {
		time.AfterFunc(s.cfg.laeuferFrist(), func() {
			s.tu(func() []func() {
				if nr != s.warten {
					return nil
				}
				if s.abschied != "" {
					s.rest = true
					return s.abschiedFertig()
				}
				if v := s.versuch; v != nil && v.phase != phKern {
					return s.scheitere(v, stFehlgeschlagen)
				}
				return nil
			})
		})
	}
}

// Nachricht verarbeitet, was der Läufer über die Pipe schickt.
func (s *Steuerung) Nachricht(m pipe.Message) {
	switch m.Type {
	case "zustand":
		s.tu(func() []func() { return s.zustand(m) })
	case "anmeldung_bereit":
		s.tu(func() []func() {
			v := s.versuch
			if v == nil || v.phase != phVorbereiten {
				return nil
			}
			v.phase, v.adresse, s.adresse = phKern, m.Adresse, m.Adresse
			s.warten++
			return []func(){func() { go s.anmelden(v, m.Pruefwert) }}
		})
	case "fehler":
		s.tu(func() []func() { return s.abgewiesen(m.Code) })
	case "zustimmung":
		s.tu(func() []func() {
			if sitz := s.sitz; sitz != nil {
				sitz.gespeichert = m.Gespeichert
				if z := m.Zustimmung; z != nil {
					sitz.zust[planKey(z.Skript, z.Zeitplan)] = *z
				}
			}
			return nil
		})
	}
}

func (s *Steuerung) zustand(m pipe.Message) []func() {
	s.laeufer = m
	s.fest = m.AdresseFest
	if m.AdresseFest || s.adresse == "" {
		s.adresse = m.Adresse
	}
	switch {
	case s.st == stLaden:
		s.st = ersterStand(m)
		return nil
	case m.Modus == "":
		return s.gekoppelt()
	case s.st == stGekoppelt:
		s.st = ersterStand(m)
		return nil
	}
	v := s.versuch
	switch {
	case v != nil && v.phase == phAufraeumen && m.Modus == pipe.ModusWartet:
		return s.vorbereiten(v)
	case v != nil && v.phase == phFertig && m.Modus == pipe.ModusPersoenlich:
		return s.angemeldet(v)
	case s.abschied != "" && m.Modus == pipe.ModusWartet:
		return s.abschiedFertig()
	case s.sitz != nil && m.Modus == pipe.ModusWartet:
		return s.endeVonAussen(s.sitz)
	case s.sitz != nil && m.Zustand != "arbeitet":
		return s.ohneFrage(s.sitz)
	}
	return nil
}

func ersterStand(m pipe.Message) string {
	switch {
	case m.Modus == "":
		return stGekoppelt
	case m.Modus == pipe.ModusPersoenlich, m.Frueher:
		// Der Läufer hat eine Sitzung, dieses Fenster aber kein Startgeheimnis (mehr).
		return stAbgelaufen
	}
	return stErststart
}

func (s *Steuerung) gekoppelt() []func() {
	if s.st == stGekoppelt {
		return nil
	}
	var fx []func()
	if v := s.versuch; v != nil {
		fx = s.scheitere(v, stGekoppelt)
	}
	if sitz := s.sitz; sitz != nil {
		s.sitz = nil
		sitz.abbruch()
		fx = append(fx, func() { s.cfg.Apps.Schliessen(sitz.schliessen) }, s.abgleichFrage())
	}
	s.st, s.frage, s.abschied = stGekoppelt, "", ""
	return fx
}

func (s *Steuerung) abgewiesen(code string) []func() {
	if s.abschied != "" {
		s.rest = true
		return s.abschiedFertig()
	}
	v := s.versuch
	if v == nil || v.phase == phKern {
		return nil // eine Antwort auf einen anderen Befehl
	}
	switch code {
	case "gekoppelt":
		return s.gekoppelt()
	case "adresse":
		s.hinweis = "Diese Adresse ist nicht gültig. Bitte prüfen Sie sie mit Ihrer IT."
		if s.fest {
			s.hinweis = "Die Adresse, die Ihre IT vorgegeben hat, ist nicht gültig. Bitte wenden Sie sich an Ihre IT."
		}
		return s.scheitere(v, stErststart)
	}
	return s.scheitere(v, stFehlgeschlagen)
}

// scheitere beendet den Versuch mit einem Bild. Eine schon begonnene Sitzung endet bei der Anlage.
func (s *Steuerung) scheitere(v *versuch, stand string) []func() {
	if s.versuch != v {
		return nil
	}
	s.versuch, s.st = nil, stand
	s.warten++
	v.abbruch()
	sitz := v.sitz
	if sitz == nil {
		return nil
	}
	return []func(){func() {
		go func() {
			ctx, cancel := context.WithTimeout(s.ctx, aufrufFrist)
			defer cancel()
			_ = sitz.zugang.Sitzung.Ende(ctx)
			sitz.schliessen()
		}()
	}}
}

// beginne startet einen Versuch. Hat der Läufer noch eine Sitzung, beendet er sie zuerst.
func (s *Steuerung) beginne(adresse string, wechseln bool) []func() {
	v := &versuch{zurueck: s.st, adresse: adresse, wechseln: wechseln}
	v.ctx, v.abbruch = context.WithCancel(s.ctx)
	switch v.zurueck {
	case stErststart, stAbgemeldet, stAbgelaufen:
	case stAbmeldet:
		v.zurueck = stAbgemeldet
	default:
		v.zurueck = stErststart
	}
	s.versuch, s.st, s.hinweis, s.adresse = v, stVerbinde, "", adresse
	var fx []func()
	if wechseln {
		fx = append(fx, s.sende(vergiss))
	}
	if s.laeufer.Modus == pipe.ModusPersoenlich {
		v.phase = phAufraeumen
		return append(fx, s.sende(pipe.Message{Type: "abmelden"}), s.frist())
	}
	return append(fx, s.vorbereiten(v)...)
}

// vergiss löscht beim Läufer jede Auswahl „Automatisch ausführen“ („Person wechseln“).
var vergiss = pipe.Message{Type: "zustimmung_setzen"}

func (s *Steuerung) vorbereiten(v *versuch) []func() {
	v.phase = phVorbereiten
	return []func(){s.sende(pipe.Message{Type: "anmeldung_vorbereiten", Adresse: v.adresse}), s.frist()}
}

// anmelden führt den Versuch von der Anlage über den Browser bis zum Abschluss (außerhalb der Sperre).
func (s *Steuerung) anmelden(v *versuch, pruefwert string) {
	ende := func(stand string) {
		s.tu(func() []func() { return s.scheitere(v, stand) })
	}
	anlage, err := s.cfg.Anlage(v.adresse)
	if err != nil {
		ende(stFehlgeschlagen)
		return
	}
	behalten := false
	defer func() {
		if !behalten {
			anlage.Close()
		}
	}()
	flow, err := anmeldung.New()
	if err != nil {
		ende(stFehlgeschlagen)
		return
	}
	ctx, cancel := context.WithTimeout(v.ctx, s.cfg.anmeldeFrist())
	defer cancel()
	rueck, err := s.cfg.Ruecksprung(ctx, flow)
	if err != nil {
		ende(stFehlgeschlagen)
		return
	}
	zu := sync.OnceFunc(rueck.Close)
	defer zu()
	abgelaufen := func() bool { return ctx.Err() == context.DeadlineExceeded }
	start, err := anlage.Start(ctx, Anfrage{Challenge: flow.Challenge, Port: rueck.Port(), State: flow.State, Pruefwert: pruefwert, PersonWechseln: v.wechseln})
	switch {
	case err != nil && abgelaufen():
		ende(stNichtAbgeschl)
		return
	case err != nil:
		ende(standZu(Klasse(err)))
		return
	case !anmeldung.ValidAuthorizeURL(start.URL):
		ende(stFehlgeschlagen)
		return
	}
	_ = s.cfg.Browser(start.URL) // „Browser erneut öffnen“ steht auf der Seite
	s.tu(func() []func() {
		if s.versuch == v {
			s.st, v.url, v.zahl = stBrowser, start.URL, start.Vergleichszahl
		}
		return nil
	})
	var r anmeldung.Result
	select {
	case r = <-rueck.Ergebnis():
	case <-ctx.Done():
		if abgelaufen() {
			ende(stNichtAbgeschl)
		}
		return
	}
	zu()
	if r.Fehler != "" {
		ende(standZu(r.Fehler))
		return
	}
	weiter := false
	s.tu(func() []func() {
		if weiter = s.versuch == v; weiter {
			s.st = stAbschluss
		}
		return nil
	})
	if !weiter {
		return
	}
	sitz := &sitzung{anlage: anlage, lauf: map[string]*lauf{}, erledigt: map[string]bool{}, fragen: map[string]bool{},
		zust: map[string]pipe.Zustimmung{}, angefragt: map[string]bool{}, warteBis: map[string]time.Time{}}
	sitz.ctx, sitz.abbruch = context.WithCancel(s.ctx)
	actx, acancel := context.WithTimeout(s.ctx, aufrufFrist)
	defer acancel()
	zugang, err := anlage.Abschluss(actx, r.Code, flow.Verifier, func() {
		s.tu(func() []func() { return s.endeVonAussen(sitz) })
	})
	if err != nil {
		sitz.abbruch()
		stand := standZu(Klasse(err))
		if stand == stKeinZugriff {
			stand = stFehlgeschlagen // beim Abschluss heißt das Zeitablauf, nicht fehlendes Recht
		}
		ende(stand)
		return
	}
	sitz.zugang, behalten = zugang, true
	verworfen := false
	s.tu(func() []func() {
		if s.versuch != v {
			verworfen = true
			return nil
		}
		v.phase, v.sitz = phFertig, sitz
		return []func(){s.sende(pipe.Message{Type: "anmeldung_fertig", Kennung: zugang.Kennung}), s.frist()}
	})
	if verworfen {
		ectx, ecancel := context.WithTimeout(context.Background(), aufrufFrist)
		defer ecancel()
		_ = zugang.Sitzung.Ende(ectx)
		sitz.schliessen()
	}
}

func standZu(klasse string) string {
	switch klasse {
	case "anmeldung_aus":
		return stAus
	case "unerreichbar":
		return stUnerreichbar
	case "zertifikat":
		return stZertifikat
	case "nicht_unterstuetzt":
		return stNichtUnterst
	case "zu_viele":
		return stZuViele
	case "kein_zugriff":
		return stKeinZugriff
	case "platz_gesperrt":
		return stPlatzGesperrt
	case "abgebrochen":
		return stAbgebrochen
	}
	return stFehlgeschlagen
}

func (s *Steuerung) angemeldet(v *versuch) []func() {
	sitz := v.sitz
	s.versuch, s.sitz, s.st, s.rest = nil, sitz, stAngemeldet, false
	s.warten++
	v.abbruch()
	bis := sitz.zugang.Ablauf.Sub(s.cfg.jetzt())
	sitz.person = personMarke(s.adresse, sitz.zugang.Anzeigename)
	fx := s.frageZustimmung(sitz, "", "") // eine andere Person löscht die Auswahl der vorigen
	return append(fx, func() {
		go s.listen(sitz)
		go s.angebote(sitz)
		go func() {
			select {
			case <-sitz.ctx.Done():
			case <-time.After(bis):
				s.tu(func() []func() { return s.endeVonAussen(sitz) })
			}
		}()
	})
}

// endeVonAussen: 401, Ablauf oder der Läufer haben die Sitzung beendet. Mit dem alten Geheimnis geht nichts mehr
// hinaus; hier wird nur aufgeräumt.
func (s *Steuerung) endeVonAussen(sitz *sitzung) []func() {
	if v := s.versuch; v != nil && v.sitz == sitz {
		v.sitz = nil
		fx := s.scheitere(v, stAbgelaufen)
		return append(fx, func() { sitz.schliessen() }, s.sende(pipe.Message{Type: "abmelden"}))
	}
	if s.sitz != sitz {
		return nil
	}
	s.sitz, s.st, s.frage = nil, stAbgelaufen, ""
	sitz.abbruch()
	return []func(){s.abgleichFrage(), func() {
		s.cfg.Apps.Schliessen(func() {
			sitz.schliessen()
			s.cfg.Laeufer(pipe.Message{Type: "abmelden"})
		})
	}}
}

// abschieden führt Abmelden und Personenwechsel in der Reihenfolge E8 aus: Läufe abbrechen, anmeldung/ende,
// App-Fenster schließen, dann löscht der Läufer die Personendaten.
func (s *Steuerung) abschieden(ziel string) []func() {
	sitz := s.sitz
	if sitz == nil {
		return nil
	}
	s.sitz, s.st, s.frage, s.rest = nil, stAbmeldet, "", false
	sitz.abbruch()
	laeuft := ""
	if l := sitz.aktiv(); l != nil {
		laeuft = l.run
	}
	return []func(){s.abgleichFrage(), func() {
		go func() {
			ctx, cancel := context.WithTimeout(s.ctx, aufrufFrist)
			defer cancel()
			if laeuft != "" {
				_ = sitz.zugang.Sitzung.Abbrechen(ctx, laeuft)
			}
			_ = sitz.zugang.Sitzung.Ende(ctx)
			zu := make(chan struct{})
			s.cfg.Apps.Schliessen(func() { close(zu) })
			select {
			case <-zu:
			case <-time.After(s.cfg.laeuferFrist()):
			case <-s.ctx.Done():
			}
			sitz.schliessen()
			s.tu(func() []func() {
				if s.st != stAbmeldet {
					return nil
				}
				s.abschied = ziel
				return []func(){s.sende(pipe.Message{Type: "abmelden"}), s.frist()}
			})
		}()
	}}
}

func (s *Steuerung) abschiedFertig() []func() {
	ziel := s.abschied
	s.abschied = ""
	s.warten++
	if !s.rest {
		s.laeufer.Modus = pipe.ModusWartet
	}
	if ziel == "abgemeldet" || s.rest {
		s.st = stAbgemeldet
		if ziel == "wechseln" {
			return []func(){s.sende(vergiss)}
		}
		return nil
	}
	return s.beginne(s.adresse, ziel == "wechseln")
}

const (
	maxBefehl = 1024
	// maxEingabeBefehl gilt nur für „Starten“ in der Eingabeansicht: Die Werte dürfen so groß sein, wie die Anlage
	// eine Eingabe annimmt, und stehen als Text in einem Text.
	maxEingabeBefehl = 512 << 10
)

// befehl liest die geschlossene Befehlsliste der Seite: ein flaches Objekt aus Zeichenketten ohne Doppelte.
func befehl(roh string) map[string]string {
	if len(roh) > maxEingabeBefehl {
		return nil
	}
	got := flachesObjekt(roh)
	if got == nil {
		return nil
	}
	mitWerten := got["befehl"] == "eingabe_starten"
	if _, da := got["werte"]; da != mitWerten || !mitWerten && len(roh) > maxBefehl {
		return nil
	}
	for k := range got {
		if k != "befehl" && k != "adresse" && k != "name" && k != "werte" {
			return nil
		}
	}
	return got
}

// flachesObjekt liest ein JSON-Objekt aus Zeichenketten ohne Doppelte; alles andere ist nil.
func flachesObjekt(roh string) map[string]string {
	d := json.NewDecoder(strings.NewReader(roh))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return nil
	}
	got := map[string]string{}
	for d.More() {
		k, err := d.Token()
		if err != nil {
			return nil
		}
		v, err := d.Token()
		if err != nil {
			return nil
		}
		key, _ := k.(string)
		wert, ok := v.(string)
		if _, doppelt := got[key]; doppelt || !ok {
			return nil
		}
		got[key] = wert
	}
	if t, err := d.Token(); err != nil || t != json.Delim('}') {
		return nil
	}
	if _, err := d.Token(); err != io.EOF {
		return nil
	}
	return got
}

// Befehl verarbeitet eine Nachricht der Seite. Alles Unbekannte oder gerade nicht Angebotene bleibt ohne Wirkung.
func (s *Steuerung) Befehl(roh string) {
	m := befehl(roh)
	if m == nil {
		return
	}
	adresse, mitAdresse := m["adresse"]
	name, mitName := m["name"]
	b := m["befehl"]
	brauchtName := b == "app_oeffnen" || b == "starten" || b == "lauf_abbrechen" ||
		b == "automatik" || b == "einschalten" || b == "weiter_auto" || b == "nicht_mehr" || b == "fern" ||
		b == "angebot_starten" || b == "angebot_ablehnen" || b == "eingabe_starten"
	if mitName != brauchtName || mitAdresse && b != "anmelden" {
		return
	}
	s.tu(func() []func() {
		// In der Einwilligung und beim Fernstart wirken nur deren eigene Knöpfe.
		if sitz := s.sitz; sitz != nil && sitz.blick != "" {
			return s.imBlick(sitz, b, name, m["werte"])
		}
		if s.st == stAngemeldet && darunter[b] && s.cfg.jetzt().Sub(s.verschoben) < s.cfg.klickSperre() {
			return nil
		}
		switch b {
		case "bereit":
			s.neuGeladen()
		case "angebot_starten", "angebot_ablehnen":
			// Nur, was die Seite seit mindestens der Sperre zeigt.
			if name == s.kastenID && s.cfg.jetzt().Sub(s.kastenSeit) >= s.cfg.klickSperre() {
				return s.antworte(name, b == "angebot_starten")
			}
		case "anmelden", "person_wechseln":
			return s.klickAnmelden(b == "person_wechseln", adresse)
		case "erneut":
			return s.erneut()
		case "browser_erneut":
			if v := s.versuch; v != nil && s.st == stBrowser {
				url := v.url
				return []func(){func() { _ = s.cfg.Browser(url) }}
			}
		case "abbrechen":
			if v := s.versuch; v != nil && v.phase != phFertig {
				zurueck := v.zurueck
				return s.scheitere(v, zurueck)
			}
		case "adresse_aendern":
			if !s.fest && darfAdresseAendern(s.st) {
				s.st, s.hinweis = stErststart, ""
			}
		case "abmelden", "neu_anmelden":
			switch {
			case s.sitz == nil:
			case b == "neu_anmelden" && s.restzeit(s.sitz):
				return s.abschieden("neu")
			case b == "abmelden":
				s.frage = "abmelden"
			}
		case "ja":
			switch s.frage {
			case "abmelden":
				return s.abschieden("abgemeldet")
			case "wechseln":
				return s.abschieden("wechseln")
			}
		case "nein":
			s.frage = ""
		case "app_oeffnen":
			return s.oeffne(name)
		case "starten":
			return s.starte(name)
		case "lauf_abbrechen":
			return s.breche(name)
		case "automatik":
			if s.sitz != nil {
				return s.automatik(s.sitz, name)
			}
		case "weiter_auto", "nicht_mehr":
			if s.sitz != nil {
				return s.entscheide(s.sitz, name, b == "weiter_auto")
			}
		case "fern_auf":
			if sitz := s.sitz; sitz != nil && sitz.liste.Fernstart != nil {
				sitz.blick, sitz.meldung, s.frage = "fernstart", "", ""
			}
		case "schliessen":
			if (s.st == stGekoppelt || s.st == stNichtUnterst) && s.cfg.Schliessen != nil {
				return []func(){s.cfg.Schliessen}
			}
		}
		return nil
	})
}

// darunter sind die Befehle der Knöpfe, die sich verschieben, wenn die Rückfrage oben erscheint oder verschwindet.
var darunter = map[string]bool{"app_oeffnen": true, "starten": true, "lauf_abbrechen": true, "neu_anmelden": true,
	"automatik": true, "weiter_auto": true, "nicht_mehr": true, "erneut": true}

// neuGeladen: Die Seite ist neu und hat noch nichts; die Sperre des Kastens beginnt mit der nächsten Ansicht.
func (s *Steuerung) neuGeladen() {
	s.gesendet, s.kastenID = nil, ""
}

// imBlick verarbeitet die Befehle der Einwilligung, der Fernstart-Ansicht und der Eingabeansicht.
func (s *Steuerung) imBlick(sitz *sitzung, b, name, werte string) []func() {
	switch {
	case b == "bereit":
		s.neuGeladen()
	case sitz.blick == "einwilligung" && b == "einschalten":
		return s.bestaetige(sitz, name)
	case sitz.blick == "einwilligung" && b == "nein":
		sitz.blick, sitz.wahl = "", nil
	case sitz.blick == "fernstart" && b == "fern_zu":
		sitz.blick = ""
	case sitz.blick == "fernstart" && b == "fern":
		return s.stelle(sitz, name, false)
	case sitz.blick == "eingabe" && b == "eingabe_starten":
		return s.sendeEingabe(sitz, name, werte)
	case sitz.blick == "eingabe" && b == "eingabe_zu" && sitz.form.lauf == nil:
		schliesseFormular(sitz)
	}
	return nil
}

func darfAdresseAendern(st string) bool {
	switch st {
	case stAus, stUnerreichbar, stZertifikat, stNichtUnterst, stAbgemeldet, stAbgelaufen:
		return true
	}
	return false
}

func (s *Steuerung) klickAnmelden(wechseln bool, eingabe string) []func() {
	switch s.st {
	case stAngemeldet:
		if wechseln && s.sitz != nil {
			s.frage = "wechseln"
		}
		return nil
	case stErststart:
		if wechseln {
			return nil
		}
		if !s.fest {
			adresse, hinweis := pruefeEingabe(eingabe)
			if hinweis != "" {
				s.hinweis = hinweis
				return nil
			}
			return s.beginne(adresse, false)
		}
	case stAbgemeldet, stAbgelaufen:
	case stKeinZugriff, stPlatzGesperrt:
		if !wechseln {
			return nil
		}
	default:
		return nil
	}
	if s.adresse == "" {
		s.hinweis, s.st = "Die Adresse, die Ihre IT vorgegeben hat, ist nicht gültig. Bitte wenden Sie sich an Ihre IT.", stErststart
		return nil
	}
	return s.beginne(s.adresse, wechseln)
}

// pruefeEingabe ergänzt https:// und weist Unverschlüsseltes schon vor dem Läufer ab; er prüft die Adresse selbst.
func pruefeEingabe(roh string) (adresse, hinweis string) {
	t := strings.TrimSpace(roh)
	if t == "" {
		return "", "Bitte geben Sie die Adresse ein. Sie bekommen sie von Ihrer IT."
	}
	schema, _, mit := strings.Cut(t, "://")
	switch {
	case !mit:
		return "https://" + t, ""
	case strings.EqualFold(schema, "https"):
		return t, ""
	}
	return "", "Diese Adresse ist nicht verschlüsselt. Erlaubt ist nur https://."
}

func (s *Steuerung) erneut() []func() {
	if sitz := s.sitz; sitz != nil {
		return []func(){s.sende(pipe.Message{Type: "neu_laden"}), func() { go s.lade(sitz) }}
	}
	switch s.st {
	case stAus, stUnerreichbar, stZertifikat, stZuViele, stFehlgeschlagen, stNichtAbgeschl, stAbgebrochen, stKeinZugriff, stPlatzGesperrt:
		return s.beginne(s.adresse, false)
	}
	return nil
}

func (s *Steuerung) listen(sitz *sitzung) {
	for {
		s.lade(sitz)
		select {
		case <-sitz.ctx.Done():
			return
		case <-time.After(s.cfg.listenTakt()):
		}
	}
}

func (s *Steuerung) lade(sitz *sitzung) {
	if sitz.ctx.Err() != nil || s.abgelaufen(sitz) {
		return
	}
	ctx, cancel := context.WithTimeout(sitz.ctx, aufrufFrist)
	defer cancel()
	liste, err := sitz.zugang.Sitzung.Liste(ctx)
	s.tu(func() []func() {
		if s.sitz != sitz {
			return nil
		}
		switch Klasse(err) {
		case "":
			alt := sitz.liste.Fernstart
			sitz.liste, sitz.da, sitz.offline = liste, true, false
			return s.nachListe(sitz, alt)
		case "abgemeldet":
			return s.endeVonAussen(sitz)
		default:
			sitz.offline = true
			return s.ohneFrage(sitz)
		}
	})
}

func (s *Steuerung) oeffne(name string) []func() {
	sitz := s.sitz
	if sitz == nil || sitz.offline {
		return nil
	}
	for _, a := range sitz.liste.Apps {
		if a.Name == name {
			return []func(){func() { s.cfg.Apps.Oeffnen(name, sitz.zugang.Sitzung) }}
		}
	}
	return nil
}

// starte ist „Starten“ an der Zeile: Ohne Eingabefelder beginnt genau ein Lauf, sonst öffnet die Eingabeansicht.
// Der Einmalschlüssel geht sofort an den Läufer und wird nicht gehalten.
func (s *Steuerung) starte(name string) []func() {
	sitz := s.sitz
	if sitz == nil {
		return nil
	}
	sk, ok := sitz.skript(name)
	if !ok || !s.darfStarten(sitz, sk) {
		return nil
	}
	if len(sk.Felder) > 0 {
		sitz.blick, sitz.form, s.frage = "eingabe", &formular{skript: name}, ""
		return nil
	}
	l := &lauf{name: name, aktiv: true, seit: s.cfg.jetzt()}
	sitz.lauf[name] = l
	starten := func(ctx context.Context) (Lauf, error) { return sitz.zugang.Sitzung.Starten(ctx, name, nil) }
	abgelehnt := func(klasse string) []func() {
		if klasse == "unerreichbar" {
			sitz.offline = true
			delete(sitz.lauf, name)
		} else {
			l.aktiv, l.code = false, klasse
		}
		return nil
	}
	return []func(){func() { go s.laufe(sitz, l, starten, abgelehnt) }}
}

// laufe startet (Klick oder angenommenes Angebot), reicht den Schlüssel an den Läufer und verfolgt den Lauf.
// abgelehnt läuft unter der Sperre.
func (s *Steuerung) laufe(sitz *sitzung, l *lauf, starten func(context.Context) (Lauf, error), abgelehnt func(string) []func()) {
	ctx, cancel := context.WithTimeout(sitz.ctx, aufrufFrist)
	gestartet, err := starten(ctx)
	cancel()
	weiter := false
	s.tu(func() []func() {
		if s.sitz != sitz {
			return nil
		}
		switch klasse := Klasse(err); klasse {
		case "":
			l.run, weiter = gestartet.Run, true
			if sitz.form != nil && sitz.form.lauf == l {
				schliesseFormular(sitz)
			}
			fx := []func(){s.sende(pipe.Message{Type: "lauf_abholen", Einmalschluessel: gestartet.Einmalschluessel})}
			if l.herkunft != "" {
				fx = append(fx, func() { go s.lade(sitz) }) // der nächste Termin steht in der Liste
			}
			return fx
		case "abgemeldet":
			return s.endeVonAussen(sitz)
		default:
			return abgelehnt(klasse)
		}
	})
	if !weiter {
		return
	}
	abfrage, sekunde := time.NewTicker(s.cfg.standTakt()), time.NewTicker(time.Second)
	defer abfrage.Stop()
	defer sekunde.Stop()
	for fehler := 0; ; {
		select {
		case <-sitz.ctx.Done():
			return
		case <-sekunde.C:
			s.wake()
		case <-abfrage.C:
			if s.abgelaufen(sitz) {
				return
			}
			ctx, cancel := context.WithTimeout(sitz.ctx, aufrufFrist)
			stand, err := sitz.zugang.Sitzung.Stand(ctx, l.run)
			cancel()
			klasse := Klasse(err)
			if klasse == "" {
				fehler = 0
				if stand.Status != "ended" {
					continue
				}
			} else if klasse != "unerreichbar" && klasse != "zu_viele" && klasse != "abgemeldet" {
				fehler++
			}
			if klasse != "abgemeldet" && klasse != "" && fehler < 3 {
				continue
			}
			s.tu(func() []func() {
				if s.sitz != sitz {
					return nil
				}
				switch klasse {
				case "abgemeldet":
					return s.endeVonAussen(sitz)
				case "":
					l.ende = stand.Ende
				default:
					l.ende = "internal"
				}
				l.aktiv, l.um = false, s.cfg.jetzt()
				return nil
			})
			return
		}
	}
}

func (s *Steuerung) breche(name string) []func() {
	sitz := s.sitz
	if sitz == nil {
		return nil
	}
	l := sitz.lauf[name]
	if l == nil || !l.aktiv || l.run == "" {
		return nil
	}
	run := l.run
	return []func(){func() {
		go func() {
			ctx, cancel := context.WithTimeout(sitz.ctx, aufrufFrist)
			defer cancel()
			_ = sitz.zugang.Sitzung.Abbrechen(ctx, run)
		}()
	}}
}

// Vorn sagt der Seite, dass jemand das Fenster nach vorn geholt hat.
func (s *Steuerung) Vorn() {
	s.mu.Lock()
	s.vorn, s.kastenSeit = true, s.cfg.jetzt()
	s.mu.Unlock()
	s.wake()
}

// Ausgang liefert die Nachrichten an die Seite: die Ansicht, wenn sie sich geändert hat, danach das Signal „vorn“.
func (s *Steuerung) Ausgang() (out [][]byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.ansicht()
	s.zeigtEingabe()
	if b, err := json.Marshal(a); err == nil && !bytes.Equal(b, s.gesendet) {
		s.gesendet = b
		out = append(out, b)
		s.zeigtEinwilligung(a)
		id := ""
		if a.Rueckfrage != nil {
			id = a.Rueckfrage.Nummer
		}
		if id != s.kastenID {
			s.kastenID, s.kastenSeit, s.verschoben = id, s.cfg.jetzt(), s.cfg.jetzt()
		}
	}
	if s.vorn {
		s.vorn = false
		out = append(out, []byte(`{"typ":"vorn"}`))
	}
	return out
}

// zeigtEinwilligung merkt, seit wann die Seite diesen Stand der Einwilligung zeigt; „Einschalten“ trägt ihn als
// Namen. Läuft unter der Sperre.
func (s *Steuerung) zeigtEinwilligung(a Ansicht) {
	stand := ""
	if a.Stand == "einwilligung" && len(a.Knoepfe) > 0 {
		stand = a.Knoepfe[0].Name
	}
	if stand != s.einwStand {
		s.einwStand, s.einwSeit = stand, s.cfg.jetzt()
	}
}

// Ansicht ist der aktuelle Stand in Worten.
func (s *Steuerung) Ansicht() Ansicht {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ansicht()
}
