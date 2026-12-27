package fensterio

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/client"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/hauptfenster"
)

// Der Anschluss des Hauptfensters an die Anlage (#2136). Er reicht nur die Routen der persönlichen Anmeldung durch
// und macht aus jedem Fehler eine feste Klasse; das Startgeheimnis bleibt in client.PCSitzung.

func fest(err error) error {
	if err == nil {
		return nil
	}
	return hauptfenster.Fehler(client.PCKlasse(err))
}

// Rueckfrage ist ein offenes Angebot in Worten; das Bedienfeld zeigt es, ohne die Steuerung zu kennen.
type Rueckfrage = hauptfenster.Rueckfrage

type pcAnlage struct{ a *client.PCAnlage }

// NewAnlage prüft Adresse und Vertrauen und liefert die Aufrufe ohne Sitzung.
func NewAnlage(trust client.Trust) (hauptfenster.Anlage, error) {
	a, err := client.NewPCAnlage(trust)
	if err != nil {
		return nil, fest(err)
	}
	return pcAnlage{a}, nil
}

func (p pcAnlage) Start(ctx context.Context, a hauptfenster.Anfrage) (hauptfenster.Start, error) {
	s, err := p.a.Start(ctx, client.PCAnfrage{Challenge: a.Challenge, Port: a.Port, State: a.State, Pruefwert: a.Pruefwert, PersonWechseln: a.PersonWechseln})
	if err != nil {
		return hauptfenster.Start{}, fest(err)
	}
	return hauptfenster.Start{URL: s.URL, Vergleichszahl: s.Vergleichszahl}, nil
}

func (p pcAnlage) Abschluss(ctx context.Context, code, verifier string, beiEnde func()) (hauptfenster.Zugang, error) {
	z, s, err := p.a.Abschluss(ctx, code, verifier, beiEnde)
	if err != nil {
		return hauptfenster.Zugang{}, fest(err)
	}
	return hauptfenster.Zugang{Kennung: z.Kennung, Anzeigename: z.Anzeigename, Ablauf: z.Ablauf, Sitzung: pcSitzung{s}}, nil
}

func (p pcAnlage) Close() { p.a.Close() }

type pcSitzung struct{ s *client.PCSitzung }

func (p pcSitzung) Liste(ctx context.Context) (hauptfenster.Liste, error) {
	l, err := p.s.Liste(ctx)
	if err != nil {
		return hauptfenster.Liste{}, fest(err)
	}
	var out hauptfenster.Liste
	for _, a := range l.Apps {
		out.Apps = append(out.Apps, hauptfenster.App{Name: a.Name, Mode: a.Mode, Commit: a.Commit, Titel: a.Titel})
	}
	for _, k := range l.Skripte {
		sk := hauptfenster.Skript{Name: k.Name, Titel: k.Titel, Beschreibung: k.Beschreibung, Hoechstdauer: k.Hoechstdauer, NichtStartbar: k.NichtStartbar}
		for _, f := range k.Felder {
			sk.Felder = append(sk.Felder, hauptfenster.Feld(f))
		}
		for _, z := range k.Zeitplaene {
			sk.Plaene = append(sk.Plaene, hauptfenster.Plan(z))
		}
		out.Skripte = append(out.Skripte, sk)
	}
	if f := l.Fernstart; f != nil {
		out.Fernstart = &hauptfenster.Fernstart{Regler: f.Regler, OhneRueckfrageErlaubt: f.OhneRueckfrageErlaubt}
	}
	return out, nil
}

func (p pcSitzung) Starten(ctx context.Context, skript string, eingabe json.RawMessage) (hauptfenster.Lauf, error) {
	l, err := p.s.Starten(ctx, skript, eingabe)
	if err != nil {
		// Von der Ablehnung einer Eingabe braucht das Fenster Feld und Grund, sonst nur die Klasse.
		var he *client.HTTPError
		if client.PCKlasse(err) == "eingabe_ungueltig" && errors.As(err, &he) {
			return hauptfenster.Lauf{}, &hauptfenster.EingabeFehler{Feld: he.Feld, Grund: he.Grund}
		}
		return hauptfenster.Lauf{}, fest(err)
	}
	return hauptfenster.Lauf{Run: l.Run, Einmalschluessel: l.Einmalschluessel}, nil
}

func (p pcSitzung) Angebot(ctx context.Context) (*hauptfenster.Angebot, error) {
	a, err := p.s.Angebot(ctx)
	if err != nil || a == nil {
		return nil, fest(err)
	}
	out := hauptfenster.Angebot(*a)
	return &out, nil
}

func (p pcSitzung) Annehmen(ctx context.Context, angebot string, ohneRueckfrage bool) (hauptfenster.Lauf, error) {
	l, err := p.s.Annehmen(ctx, angebot, ohneRueckfrage)
	if err != nil {
		return hauptfenster.Lauf{}, fest(err)
	}
	return hauptfenster.Lauf{Run: l.Run, Einmalschluessel: l.Einmalschluessel}, nil
}

func (p pcSitzung) Ablehnen(ctx context.Context, angebot string) error {
	return fest(p.s.Ablehnen(ctx, angebot))
}

func (p pcSitzung) Regler(ctx context.Context, setzen string) (hauptfenster.Fernstart, error) {
	f, err := p.s.Regler(ctx, setzen)
	if err != nil {
		return hauptfenster.Fernstart{}, fest(err)
	}
	return hauptfenster.Fernstart{Regler: f.Regler, OhneRueckfrageErlaubt: f.OhneRueckfrageErlaubt}, nil
}

func (p pcSitzung) Stand(ctx context.Context, run string) (hauptfenster.Stand, error) {
	s, err := p.s.Stand(ctx, run)
	if err != nil {
		return hauptfenster.Stand{}, fest(err)
	}
	return hauptfenster.Stand{Status: s.Status, Ende: s.Ende}, nil
}

func (p pcSitzung) Abbrechen(ctx context.Context, run string) error {
	return fest(p.s.Abbrechen(ctx, run))
}
func (p pcSitzung) Ende(ctx context.Context) error { return fest(p.s.Ende(ctx)) }
func (p pcSitzung) Close()                         { p.s.Close() }

// SitzungsAPI liefert den App-Weg einer Sitzung aus NewAnlage.
func SitzungsAPI(s hauptfenster.Sitzung) (AppAPI, bool) {
	p, ok := s.(pcSitzung)
	if !ok {
		return nil, false
	}
	return p.s, true
}
