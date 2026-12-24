// Package hauptfenster steuert das Hauptfenster des Desktop-Programms für die Anmeldung mit dem Firmenkonto
// (#2136): Anmeldung im Browser, Liste der Apps und Skripte, Abmelden und Personenwechsel. Es ist reine Logik ohne
// Netz und Windows; alles Äußere kommt über die Nähte in Config. Das Startgeheimnis sieht es nie: Es steckt in der
// Sitzung, die die Anlage liefert.
package hauptfenster

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/anmeldung"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/fenster"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/pipe"
)

// Fehler ist die feste Klasse einer Ablehnung (client.PCKlasse); nie ein Text der Gegenseite.
type Fehler string

func (f Fehler) Error() string { return string(f) }

// Klasse liefert die feste Klasse eines Fehlers.
func Klasse(err error) string {
	if err == nil {
		return ""
	}
	var f Fehler
	if errors.As(err, &f) {
		return string(f)
	}
	var e *EingabeFehler
	if errors.As(err, &e) {
		return e.Error()
	}
	return "fehler"
}

type Anfrage struct {
	Challenge      string
	Port           int
	State          string
	Pruefwert      string
	PersonWechseln bool
}

type Start struct{ URL, Vergleichszahl string }

type Zugang struct {
	Kennung     string
	Anzeigename string
	Ablauf      time.Time
	Sitzung     Sitzung
}

type App struct {
	Name, Mode, Commit, Titel string
}

type Skript struct {
	Name, Titel, Beschreibung string
	Hoechstdauer              time.Duration
	Felder                    []Feld
	// NichtStartbar: Das Skript braucht eine Eingabe, die dieses Fenster nicht zeigen kann.
	NichtStartbar bool
	Plaene        []Plan
}

// Feld ist ein Eingabefeld, wie die Anlage es aus dem Schema ableitet (#2202). Art: text, zahl, ganzzahl, ja_nein
// oder auswahl.
type Feld struct {
	Name, Titel, Hilfe, Art string
	Pflicht                 bool
	Vorgabe                 json.RawMessage
	Werte                   []json.RawMessage
	Min, Max                string
	MaxLaenge               *int
}

// EingabeFehler ist die Ablehnung einer Eingabe: das Feld und ein fester Grund, nie der Wert.
type EingabeFehler struct{ Feld, Grund string }

func (f *EingabeFehler) Error() string { return "eingabe_ungueltig" }

// Plan ist ein Zeitplan mit den Merkmalen der Einwilligung; Pruefwert bildet der Kern.
type Plan struct {
	Name, Cron, Zeitzone string
	Eingabe              json.RawMessage
	Quelle               string
	Werkzeuge            []string
	Naechster            time.Time
	Pruefwert            string
}

// Fernstart ist der Regler, wie ihn der Kern führt: aus, bestaetigen oder fern.
type Fernstart struct {
	Regler                string
	OhneRueckfrageErlaubt bool
}

// Angebot ist ein offener Start aus Fernstart oder Zeitplan.
type Angebot struct {
	ID, Skript, Herkunft string
	Eingabe              json.RawMessage
	OhneRueckfrage       bool
	GueltigBis           time.Time
	Zeitplan, Pruefwert  string
}

type Liste struct {
	Apps    []App
	Skripte []Skript
	// Fernstart ist nil, wenn die Anlage Zeitpläne und Fernstart nicht kennt.
	Fernstart *Fernstart
}

type Lauf struct{ Run, Einmalschluessel string }

type Stand struct{ Status, Ende string }

// Anlage sind die Aufrufe ohne Sitzung.
type Anlage interface {
	Start(context.Context, Anfrage) (Start, error)
	Abschluss(ctx context.Context, code, verifier string, beiEnde func()) (Zugang, error)
	Close()
}

// Sitzung sind die Aufrufe mit dem Startgeheimnis.
type Sitzung interface {
	Liste(context.Context) (Liste, error)
	Starten(ctx context.Context, skript string, eingabe json.RawMessage) (Lauf, error)
	Stand(context.Context, string) (Stand, error)
	Abbrechen(context.Context, string) error
	Angebot(context.Context) (*Angebot, error)
	Annehmen(ctx context.Context, angebot string, ohneRueckfrage bool) (Lauf, error)
	Ablehnen(ctx context.Context, angebot string) error
	Regler(ctx context.Context, setzen string) (Fernstart, error)
	Ende(context.Context) error
	Close()
}

// Ruecksprung ist der Loopback-Empfänger des Browsers (internal/fensterio).
type Ruecksprung interface {
	Port() int
	Ergebnis() <-chan anmeldung.Result
	Close()
}

// Apps öffnet App-Fenster mit der Sitzung. Schliessen ruft fertig, sobald alle Fenster zu sind.
type Apps interface {
	Oeffnen(name string, s Sitzung)
	Schliessen(fertig func())
}

// Config sind die Nähte. Laeufer sendet eine Nachricht über die Pipe und blockiert nicht.
type Config struct {
	Anlage      func(adresse string) (Anlage, error)
	Ruecksprung func(context.Context, anmeldung.Flow) (Ruecksprung, error)
	Browser     func(url string) error
	Laeufer     func(pipe.Message) bool
	Apps        Apps
	Wake        func() // die Ansicht hat sich geändert
	Schliessen  func() // das Hauptfenster soll zugehen
	Jetzt       func() time.Time
	// Rueckfrage zeigt die Frage zu einem Angebot; nil schließt sie. Die Antwort kommt über Steuerung.Antwort.
	Rueckfrage func(*Rueckfrage)

	AnmeldeFrist, LaeuferFrist, StandTakt, ListenTakt, AngebotTakt, KlickSperre time.Duration
}

const (
	anmeldeFrist = 5 * time.Minute
	laeuferFrist = 45 * time.Second // abmelden darf beim Läufer bis 30 s dauern
	aufrufFrist  = 30 * time.Second
	standTakt    = 2 * time.Second
	listenTakt   = time.Minute
	angebotTakt  = 3 * time.Second
)

func oder(d, vorgabe time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return vorgabe
}

func (c Config) anmeldeFrist() time.Duration { return oder(c.AnmeldeFrist, anmeldeFrist) }
func (c Config) laeuferFrist() time.Duration { return oder(c.LaeuferFrist, laeuferFrist) }
func (c Config) standTakt() time.Duration    { return oder(c.StandTakt, standTakt) }
func (c Config) listenTakt() time.Duration   { return oder(c.ListenTakt, listenTakt) }
func (c Config) angebotTakt() time.Duration  { return oder(c.AngebotTakt, angebotTakt) }
func (c Config) klickSperre() time.Duration  { return oder(c.KlickSperre, fenster.OeffnenWartezeit) }

func (c Config) jetzt() time.Time {
	if c.Jetzt != nil {
		return c.Jetzt()
	}
	return time.Now()
}
