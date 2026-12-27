package client

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/anmeldung"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/fenster"
)

// Die HTTP-Seite des Fensterprogramms am persönlichen Rechner (#2136). PCAnlage ruft die Anmeldung ohne Träger,
// PCSitzung das Bedienfeld mit dem Startgeheimnis. Das Geheimnis hat keinen Getter, druckt sich nie und lebt nur im
// Arbeitsspeicher.

// pcMCP ist der App-Weg des persönlichen Rechners; der Kern nennt ihn mit jeder App-Sitzung.
const pcMCP = "anmeldung/mcp"

// ErrNichtUnterstuetzt: Die Anlage kennt die Anmeldung am PC nicht (älterer Kern, PostgreSQL).
var ErrNichtUnterstuetzt = errors.New("nicht_unterstuetzt")

var (
	vergleichszahlForm = regexp.MustCompile(`^[0-9]{6}$`)
	kennungForm        = regexp.MustCompile(`^[A-Z2-7]{26}$`)
	geheimnisForm      = regexp.MustCompile(`^[A-Za-z0-9_-]{1,256}$`)
)

// PCAnfrage beginnt eine Anmeldung. PersonWechseln setzt nur der Klick auf „Person wechseln“ (A13).
type PCAnfrage struct {
	Challenge      string
	Port           int
	State          string
	Pruefwert      string
	PersonWechseln bool
}

// PCStart ist die Antwort: die Adresse für den Browser und die Vergleichszahl (A4).
type PCStart struct{ URL, Vergleichszahl string }

// PCZugang beschreibt die Sitzung, ohne ihr Geheimnis.
type PCZugang struct {
	Kennung     string
	Anzeigename string
	Ablauf      time.Time
}

// PCAnlage ruft die Anlage ohne Träger.
type PCAnlage struct {
	trust Trust
	api   *API
}

// NewPCAnlage prüft Adresse und Vertrauen wie jeder Geräteclient.
func NewPCAnlage(trust Trust) (*PCAnlage, error) {
	api, err := NewAPI(trust, "", nil)
	if err != nil {
		return nil, err
	}
	return &PCAnlage{trust: trust, api: api}, nil
}

func (p *PCAnlage) Close() { p.api.Close() }

// Start beginnt die Anmeldung. Ein älterer Kern antwortet 401, eine Anlage ohne Geräteschnittstelle 404.
func (p *PCAnlage) Start(ctx context.Context, a PCAnfrage) (PCStart, error) {
	if !anmeldung.ValidChallenge(a.Challenge) || !anmeldung.ValidState(a.State) || !anmeldung.ValidChallenge(a.Pruefwert) || a.Port < 1024 || a.Port > 65535 {
		return PCStart{}, ErrProtocol
	}
	body := struct {
		Challenge      string `json:"challenge"`
		Port           int    `json:"port"`
		State          string `json:"state"`
		Pruefwert      string `json:"laeufer_pruefwert"`
		PersonWechseln bool   `json:"person_wechseln,omitempty"`
	}{a.Challenge, a.Port, a.State, a.Pruefwert, a.PersonWechseln}
	b, status, err := p.api.request(ctx, "POST", "anmeldung/start", body, 0, "", 16<<10)
	if err != nil {
		var he *HTTPError
		if status == 404 || (errors.As(err, &he) && he.Status == 401) {
			return PCStart{}, ErrNichtUnterstuetzt
		}
		return PCStart{}, err
	}
	var out struct {
		URL  string `json:"authorize_url"`
		Zahl string `json:"vergleichszahl"`
	}
	if status != 200 || strict(b, &out) != nil || !anmeldung.ValidAuthorizeURL(out.URL) || !vergleichszahlForm.MatchString(out.Zahl) {
		return PCStart{}, ErrProtocol
	}
	return PCStart{URL: out.URL, Vergleichszahl: out.Zahl}, nil
}

// Abschluss tauscht den Code gegen die Sitzung. beiEnde läuft, wenn die Sitzung endet (401 oder Ablauf).
func (p *PCAnlage) Abschluss(ctx context.Context, code, verifier string, beiEnde func()) (PCZugang, *PCSitzung, error) {
	if !anmeldung.ValidCode(code) || !anmeldung.ValidVerifier(verifier) {
		return PCZugang{}, nil, ErrProtocol
	}
	body := struct {
		Code     string `json:"code"`
		Verifier string `json:"verifier"`
	}{code, verifier}
	b, status, err := p.api.request(ctx, "POST", "anmeldung/abschluss", body, 0, "", 16<<10)
	if err != nil {
		return PCZugang{}, nil, err
	}
	var out struct {
		Kennung   string `json:"kennung"`
		Geheimnis string `json:"startgeheimnis"`
		Ablauf    string `json:"expires_at"`
		Name      string `json:"anzeigename"`
	}
	if status != 200 || strictUndLoeschen(b, &out) != nil {
		return PCZugang{}, nil, ErrProtocol
	}
	ablauf, err := time.Parse(time.RFC3339, out.Ablauf)
	if err != nil || !time.Now().Before(ablauf) || !kennungForm.MatchString(out.Kennung) || !geheimnisForm.MatchString(out.Geheimnis) {
		return PCZugang{}, nil, ErrProtocol
	}
	z := PCZugang{Kennung: out.Kennung, Anzeigename: anmeldung.DisplayName(out.Name), Ablauf: ablauf}
	api, err := NewAPI(p.trust, out.Geheimnis, func() error {
		if beiEnde != nil {
			beiEnde()
		}
		return nil
	})
	if err != nil {
		return PCZugang{}, nil, err
	}
	api.Persoenlich(ablauf)
	return z, &PCSitzung{anlage: p.api, api: api, geheimnis: out.Geheimnis}, nil
}

// PCSitzung ruft das Bedienfeld. „401 beendet die Sitzung sofort“, „429 wartet Retry-After“, nach dem Ablauf geht
// nichts mehr mit dem Geheimnis hinaus (http.go). Das Format verbirgt alles.
type PCSitzung struct {
	anlage    *API // ohne Träger, für das Ende
	api       *API
	geheimnis string
}

func (s PCSitzung) Format(f fmt.State, _ rune) { _, _ = fmt.Fprint(f, "PCSitzung(***)") }

func (s *PCSitzung) Close() { s.api.Close() }

// Beendet sagt, ob die Sitzung schon beendet ist (401, Ablauf).
func (s *PCSitzung) Beendet() bool { return s.api.revoked.Load() }

// Ende beendet die Sitzung im Kern (204 auch bei unbekanntem Geheimnis).
func (s *PCSitzung) Ende(ctx context.Context) error {
	body := struct {
		Geheimnis string `json:"startgeheimnis"`
	}{s.geheimnis}
	_, status, err := s.anlage.request(ctx, "POST", "anmeldung/ende", body, 0, "", 4<<10)
	if err != nil {
		return err
	}
	if status != 204 {
		return ErrProtocol
	}
	return nil
}

// ruf schickt einen Aufruf des Bedienfelds; Antworten werden nachsichtig gelesen, nur die genannten Felder zählen.
func (s *PCSitzung) ruf(ctx context.Context, endpoint string, body any, want int, out any) error {
	b, status, err := s.api.request(ctx, "POST", "anmeldung/"+endpoint, body, 0, "", 2<<20)
	if err != nil {
		return err
	}
	if status != want {
		return ErrProtocol
	}
	if out == nil {
		return nil
	}
	if _, err = canonical(b); err != nil || json.Unmarshal(b, out) != nil {
		return ErrProtocol
	}
	return nil
}

// PCApp und PCSkript sind, was die Person an diesem Rechner jetzt darf.
type PCApp struct{ Name, Mode, Commit, Titel string }
type PCSkript struct {
	Name, Titel, Beschreibung string
	Hoechstdauer              time.Duration
	Felder                    []PCFeld
	// NichtStartbar: Das Skript braucht eine Eingabe, die dieses Fenster nicht zeigen kann.
	NichtStartbar bool
	Zeitplaene    []PCPlan
}
type PCListe struct {
	Apps    []PCApp
	Skripte []PCSkript
	// Fernstart ist nil, wenn die Anlage ihn nicht kennt (älterer Kern).
	Fernstart *PCFernstart
}

func (s *PCSitzung) Liste(ctx context.Context) (PCListe, error) {
	var out struct {
		Apps []struct {
			Name   string `json:"name"`
			Mode   string `json:"mode"`
			Commit string `json:"commit"`
			Titel  string `json:"titel"`
		} `json:"apps"`
		Skripte []struct {
			Name          string          `json:"name"`
			Titel         string          `json:"titel"`
			Beschreibung  string          `json:"beschreibung"`
			Sekunden      int             `json:"hoechstdauer_s"`
			Felder        json.RawMessage `json:"felder"`
			NichtStartbar string          `json:"nicht_startbar"`
			Plaene        []planKoerper   `json:"zeitplaene"`
		} `json:"skripte"`
		Fernstart *struct {
			Regler  string `json:"regler"`
			Erlaubt bool   `json:"ohne_rueckfrage_erlaubt"`
		} `json:"fernstart"`
	}
	if err := s.ruf(ctx, "liste", nil, 200, &out); err != nil {
		return PCListe{}, err
	}
	var l PCListe
	for _, a := range out.Apps {
		if fenster.ValidAppName(a.Name) {
			l.Apps = append(l.Apps, PCApp{a.Name, a.Mode, a.Commit, a.Titel})
		}
	}
	for _, k := range out.Skripte {
		if fenster.ValidAppName(k.Name) && k.Sekunden >= 0 && k.Sekunden <= 86400 {
			skript := PCSkript{Name: k.Name, Titel: k.Titel, Beschreibung: k.Beschreibung, Hoechstdauer: time.Duration(k.Sekunden) * time.Second}
			felder, sperrt := pcFelder(k.Felder)
			if skript.NichtStartbar = sperrt || k.NichtStartbar != ""; !skript.NichtStartbar {
				skript.Felder = felder
			}
			for _, p := range k.Plaene {
				if plan, ok := pcPlan(p); ok {
					skript.Zeitplaene = append(skript.Zeitplaene, plan)
				}
			}
			l.Skripte = append(l.Skripte, skript)
		}
	}
	if f := out.Fernstart; f != nil && ReglerGueltig(f.Regler) {
		l.Fernstart = &PCFernstart{f.Regler, f.Erlaubt}
	}
	return l, nil
}

// PCLauf ist ein gestarteter Lauf. Der Einmalschlüssel geht nur an den Läufer und druckt sich nie.
type PCLauf struct {
	Run              string
	Einmalschluessel string
}

func (l PCLauf) Format(f fmt.State, _ rune) { _, _ = fmt.Fprint(f, "PCLauf(***)") }

// Starten startet ein Skript auf diesem Rechner; ohne Eingabe mit einem leeren Objekt. Geprüft wird die Eingabe von
// der Anlage, hier nur, dass sie ein Objekt in ihrer Größengrenze ist.
func (s *PCSitzung) Starten(ctx context.Context, skript string, eingabe json.RawMessage) (PCLauf, error) {
	if len(eingabe) == 0 {
		eingabe = json.RawMessage("{}")
	}
	if !fenster.ValidAppName(skript) || !pcEingabe(eingabe) {
		return PCLauf{}, ErrProtocol
	}
	body := struct {
		Skript  string          `json:"skript"`
		Eingabe json.RawMessage `json:"eingabe"`
	}{skript, eingabe}
	return s.lauf(ctx, "laeufe", body)
}

// lauf liest die Antwort eines Starts, ob aus einem Klick oder einem angenommenen Angebot.
func (s *PCSitzung) lauf(ctx context.Context, endpoint string, body any) (PCLauf, error) {
	var out struct {
		Run        string `json:"run"`
		Schluessel string `json:"einmalschluessel"`
	}
	if err := s.ruf(ctx, endpoint, body, 200, &out); err != nil {
		return PCLauf{}, err
	}
	if !strings.HasPrefix(out.Run, "desktop:") || out.Schluessel == "" {
		return PCLauf{}, ErrProtocol
	}
	return PCLauf{Run: out.Run, Einmalschluessel: out.Schluessel}, nil
}

// PCStand ist der Stand eines Laufs; das Protokoll bleibt ungelesen.
type PCStand struct{ Status, Ende string }

type runKoerper struct {
	Run string `json:"run"`
}

func (s *PCSitzung) Stand(ctx context.Context, run string) (PCStand, error) {
	var out struct {
		Status string `json:"status"`
		Ende   string `json:"end"`
	}
	if err := s.ruf(ctx, "laeufe/stand", runKoerper{run}, 200, &out); err != nil {
		return PCStand{}, err
	}
	if out.Status == "" {
		return PCStand{}, ErrProtocol
	}
	return PCStand{out.Status, out.Ende}, nil
}

func (s *PCSitzung) Abbrechen(ctx context.Context, run string) error {
	return s.ruf(ctx, "laeufe/abbrechen", runKoerper{run}, 204, nil)
}

// AppToken holt die App-Sitzung der angemeldeten Person (in beiden Modi).
func (s *PCSitzung) AppToken(ctx context.Context, name string) (AppSession, error) {
	if !fenster.ValidAppName(name) {
		return AppSession{}, ErrProtocol
	}
	var out struct {
		appTokenReply
		Name string `json:"anzeigename"`
	}
	if err := s.ruf(ctx, "apps/"+name+"/sitzung", nil, 200, &out); err != nil {
		return AppSession{}, err
	}
	expires, err := time.Parse(time.RFC3339, out.ExpiresAt)
	if err != nil || !strings.HasPrefix(out.AppToken, appTokenPrefix) || len(out.AppToken) == len(appTokenPrefix) ||
		strings.ContainsAny(out.AppToken, " \r\n\t") || out.MCPPath != "/api/device/v1/"+pcMCP {
		return AppSession{}, ErrProtocol
	}
	return AppSession{token: out.AppToken, expires: expires}, nil
}

// AppRPC sendet tools/list oder tools/call mit Startgeheimnis und App-Sitzung.
func (s *PCSitzung) AppRPC(ctx context.Context, app AppSession, id int64, method string, params any) (json.RawMessage, error) {
	return s.api.appRPC(ctx, pcMCP, app, id, method, params)
}

// PCKlasse macht aus jedem Fehler dieser Datei eine feste Klasse, aus der das Fenster seinen Satz wählt. Kein Text
// der Anlage, keine Adresse.
func PCKlasse(err error) string {
	var he *HTTPError
	var zert *tls.CertificateVerificationError
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrRevoked):
		return "abgemeldet"
	case errors.Is(err, ErrNichtUnterstuetzt):
		return "nicht_unterstuetzt"
	case errors.As(err, &he):
		switch {
		case he.Status == 401:
			return "abgemeldet"
		case he.Status == 404 && he.Class == "not_found":
			return "nicht_unterstuetzt"
		case he.Status == 429:
			return "zu_viele"
		case he.Status >= 500:
			return "unerreichbar"
		}
		switch he.Class {
		case "anmeldung_aus", "kein_zugriff", "platz_gesperrt", "belegt", "restzeit", "nicht_bereit", "nicht_verbunden", "angehalten",
			"rueckfrage_noetig", "angebot_weg", "geaendert", "nicht_erlaubt", "eingabe_ungueltig", "nicht_startbar":
			return he.Class
		}
		return "fehler"
	case errors.As(err, &zert):
		return "zertifikat"
	case IsOffline(err), errors.Is(err, context.DeadlineExceeded):
		return "unerreichbar"
	}
	return "fehler"
}
