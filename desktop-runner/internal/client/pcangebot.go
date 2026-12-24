package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/fenster"
	panel "github.com/januaport/januaport-plugins/desktop-runner/internal/pipe"
)

// Zeitpläne und Fernstart am persönlichen Rechner (#2136 A2, Kern #2191): Der Kern taktet und bietet an, gestartet
// wird erst mit der Annahme durch das Fenster. Alles geht mit dem Startgeheimnis über PCSitzung.

// PCPlan ist ein Zeitplan eines Skripts mit den Merkmalen der Einwilligung; Pruefwert bildet der Kern.
type PCPlan struct {
	Name, Cron, Zeitzone string
	Eingabe              json.RawMessage
	Quelle               string // "git" oder "speicher"
	Werkzeuge            []string
	Naechster            time.Time // null: kein Termin in Sicht
	Pruefwert            string
}

// PCFernstart ist der Regler dieser Sitzung; den Stand führt der Kern.
type PCFernstart struct {
	Regler                string
	OhneRueckfrageErlaubt bool
}

// PCAngebot ist ein offener Start, den der Kern für diesen Rechner vorhält.
type PCAngebot struct {
	ID, Skript     string
	Herkunft       string // "ki", "verwaltung" oder "zeitplan"
	Eingabe        json.RawMessage
	OhneRueckfrage bool
	GueltigBis     time.Time
	Zeitplan       string
	Pruefwert      string
}

// ReglerGueltig sind die drei Stellungen des Fernstarts.
func ReglerGueltig(s string) bool { return s == "aus" || s == "bestaetigen" || s == "fern" }

type planKoerper struct {
	Name      string          `json:"name"`
	Cron      string          `json:"cron"`
	Zeitzone  string          `json:"zeitzone"`
	Eingabe   json.RawMessage `json:"eingabe"`
	Quelle    string          `json:"quelle"`
	Werkzeuge []string        `json:"werkzeuge"`
	Naechster string          `json:"naechster"`
	Pruefwert string          `json:"pruefwert"`
}

// pcPlan liest einen Zeitplan; ein unbrauchbarer fällt weg, denn ohne Merkmale gibt es keine Einwilligung.
func pcPlan(p planKoerper) (PCPlan, bool) {
	if !fenster.ValidAppName(p.Name) || !panel.Hexwert(p.Pruefwert) || p.Cron == "" || len(p.Cron) > 100 || len(p.Zeitzone) > 64 ||
		(p.Quelle != "git" && p.Quelle != "speicher") || !jsonObjekt(p.Eingabe) || len(p.Werkzeuge) > 200 {
		return PCPlan{}, false
	}
	for _, w := range p.Werkzeuge {
		if w == "" || len(w) > 128 {
			return PCPlan{}, false
		}
	}
	var naechster time.Time
	if p.Naechster != "" {
		var err error
		if naechster, err = time.Parse(time.RFC3339, p.Naechster); err != nil {
			return PCPlan{}, false
		}
	}
	return PCPlan{p.Name, p.Cron, p.Zeitzone, p.Eingabe, p.Quelle, p.Werkzeuge, naechster, p.Pruefwert}, true
}

func jsonObjekt(raw json.RawMessage) bool {
	return bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{"))
}

// Angebot fragt nach dem offenen Start; nil heißt, es gibt keinen. Ein Kern ohne die Route: ErrNichtUnterstuetzt.
func (s *PCSitzung) Angebot(ctx context.Context) (*PCAngebot, error) {
	var out struct {
		Angebot *struct {
			ID             string          `json:"id"`
			Skript         string          `json:"skript"`
			Herkunft       string          `json:"herkunft"`
			Eingabe        json.RawMessage `json:"eingabe"`
			OhneRueckfrage bool            `json:"ohne_rueckfrage"`
			GueltigBis     string          `json:"gueltig_bis"`
			Zeitplan       string          `json:"zeitplan"`
			Pruefwert      string          `json:"pruefwert"`
		} `json:"angebot"`
	}
	if err := s.ruf(ctx, "angebote", nil, 200, &out); err != nil {
		var he *HTTPError
		if errors.As(err, &he) && he.Status == 404 {
			return nil, ErrNichtUnterstuetzt
		}
		return nil, err
	}
	a := out.Angebot
	if a == nil {
		return nil, nil
	}
	bis, err := time.Parse(time.RFC3339, a.GueltigBis)
	zeitplan := a.Herkunft == "zeitplan"
	if err != nil || !kennungForm.MatchString(a.ID) || !fenster.ValidAppName(a.Skript) || !jsonObjekt(a.Eingabe) ||
		(!zeitplan && a.Herkunft != "ki" && a.Herkunft != "verwaltung") ||
		(zeitplan && (!fenster.ValidAppName(a.Zeitplan) || !panel.Hexwert(a.Pruefwert))) {
		return nil, ErrProtocol
	}
	got := &PCAngebot{ID: a.ID, Skript: a.Skript, Herkunft: a.Herkunft, Eingabe: a.Eingabe, OhneRueckfrage: a.OhneRueckfrage, GueltigBis: bis}
	if zeitplan {
		got.Zeitplan, got.Pruefwert = a.Zeitplan, a.Pruefwert
	}
	return got, nil
}

// Annehmen macht aus dem Angebot einen Lauf, wie ein Klick; ohneRueckfrage, wenn niemand gefragt wurde.
func (s *PCSitzung) Annehmen(ctx context.Context, angebot string, ohneRueckfrage bool) (PCLauf, error) {
	if !kennungForm.MatchString(angebot) {
		return PCLauf{}, ErrProtocol
	}
	body := struct {
		Angebot        string `json:"angebot"`
		OhneRueckfrage bool   `json:"ohne_rueckfrage"`
	}{angebot, ohneRueckfrage}
	return s.lauf(ctx, "angebote/annehmen", body)
}

func (s *PCSitzung) Ablehnen(ctx context.Context, angebot string) error {
	if !kennungForm.MatchString(angebot) {
		return ErrProtocol
	}
	body := struct {
		Angebot string `json:"angebot"`
	}{angebot}
	return s.ruf(ctx, "angebote/ablehnen", body, 204, nil)
}

// Regler setzt den Fernstart (leer: nur lesen) und nennt den Stand des Kerns.
func (s *PCSitzung) Regler(ctx context.Context, setzen string) (PCFernstart, error) {
	if setzen != "" && !ReglerGueltig(setzen) {
		return PCFernstart{}, ErrProtocol
	}
	body := struct {
		Regler string `json:"regler,omitempty"`
	}{setzen}
	var out struct {
		Regler  string `json:"regler"`
		Erlaubt bool   `json:"ohne_rueckfrage_erlaubt"`
	}
	if err := s.ruf(ctx, "fernstart", body, 200, &out); err != nil {
		return PCFernstart{}, err
	}
	if !ReglerGueltig(out.Regler) {
		return PCFernstart{}, ErrProtocol
	}
	return PCFernstart{out.Regler, out.Erlaubt}, nil
}
