package client

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"io/fs"
	"strings"
	"sync"
	"time"

	panel "github.com/januaport/januaport-plugins/desktop-runner/internal/pipe"
)

// Der Läufer ohne Kopplung (#2136): Er wartet, bis das Fenster eine Anmeldung mit Firmenkonto meldet, holt sein
// Gerätetoken selbst (E10) und läuft dann genau bis zum Ende der Sitzung. Danach fällt alles Personenbezogene weg (E8).

// Dateien im Zustand, die die Anmeldung überleben: Halt am Gerät, die Uhr, die zuletzt genutzte Adresse (keine
// Personendaten), die Auswahl „Automatisch ausführen“ (zustimmung.go) und das Log mit festen Codes. Dazu die
// Sperrdatei, die main nennt.
const anlageDatei = "anlage"

func ueberlebt(name, sperre string) bool {
	return name == sperre || name == "halt" || name == "clock" || name == anlageDatei || name == zustimmungDatei || name == "runner.log" || strings.HasPrefix(name, "runner.log.")
}

// abmeldeFrist begrenzt das Warten auf das Ende eines Laufs beim Abmelden.
const abmeldeFrist = 30 * time.Second

// ErrGekoppelt: Ein gekoppeltes Gerät wird nie als persönliches geöffnet (A12c).
var ErrGekoppelt = errors.New("gekoppelt")

// PersoenlichConfig verdrahtet den Läufer ohne Kopplung.
type PersoenlichConfig struct {
	Oeffnen  func() (*State, error)
	Behalten string                 // Sperrdatei der Instanz im Zustand
	Vorgabe  func() (string, error) // Adresse der IT, "" ohne
	Konto    func() (string, error) // Windows-Konto, für die Startregel
	Bau      func(*State, Credential) *Engine
	Version  string
	Log      *Logger
	CA       []byte // nur Tests; sonst gelten die Wurzeln des Systems
}

// Persoenlich hält höchstens eine Sitzung. Alle Felder unter mu.
type Persoenlich struct {
	cfg          PersoenlichConfig
	mu           sync.Mutex
	state        *State
	ruhe         *Engine // ohne Sitzung: nur Halt und Pause am Gerät
	vorbereitung *vorbereitung
	sitzung      *sitzung
	offen        bool // das Löschen nach der letzten Sitzung ist nicht vollständig gelungen
	start        chan *sitzung
	fragen       panel.Questions
}

// vorbereitung ist eine begonnene Anmeldung: Das Geheimnis lebt nur im Arbeitsspeicher.
type vorbereitung struct{ adresse, geheimnis string }

type sitzung struct {
	engine  *Engine
	adresse string
	ablauf  time.Time
	stop    chan struct{}
	einmal  sync.Once
	fertig  chan struct{} // zu, wenn alles Personenbezogene gelöscht ist
}

func (s *sitzung) beende() { s.einmal.Do(func() { close(s.stop) }) }

// NewPersoenlich räumt eine liegen gebliebene Anmeldung weg: Sie endet mit dem Prozess, der sie führte. Eine Kopplung
// (auch eine unlesbare Zugangsdatei) rührt er nie an.
func NewPersoenlich(cfg PersoenlichConfig) (*Persoenlich, error) {
	state, err := cfg.Oeffnen()
	if err != nil {
		return nil, err
	}
	var c Credential
	err = state.Load("credential", &c)
	switch {
	case err == nil && !c.Personal:
		return nil, ErrGekoppelt
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return nil, err
	}
	p := &Persoenlich{cfg: cfg, state: state, start: make(chan *sitzung, 1)}
	if err = p.aufraeumen(); err != nil {
		return nil, err
	}
	return p, nil
}

// aufraeumen löscht die Personendaten und öffnet den Zustand neu.
func (p *Persoenlich) aufraeumen() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	lerr := p.state.loeschePersonendaten(func(name string) bool { return ueberlebt(name, p.cfg.Behalten) })
	state, err := p.cfg.Oeffnen()
	if err == nil {
		p.state = state
		p.ruhe = &Engine{State: state, Log: p.cfg.Log}
	}
	p.offen = lerr != nil || err != nil
	return errors.Join(lerr, err)
}

// Run führt nacheinander die Sitzungen. Er endet nur mit dem Prozess.
func (p *Persoenlich) Run(ctx context.Context) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case s := <-p.start:
			p.fuehre(ctx, s)
		}
	}
}

// fuehre läuft bis zum Abmelden, zu einem 401 oder zum Ablauf; dann werden die Personendaten gelöscht. Läufe enden mit
// dem Kontext.
func (p *Persoenlich) fuehre(ctx context.Context, s *sitzung) {
	sctx, cancel := context.WithDeadline(ctx, s.ablauf)
	defer cancel()
	go func() {
		select {
		case <-s.stop:
			cancel()
		case <-sctx.Done():
		}
	}()
	err := s.engine.Run(sctx)
	if err != nil && sctx.Err() == nil && !errors.Is(err, ErrRevoked) {
		s.engine.logCode(LogSyncFailed, syncFailClass(err))
	}
	cancel()
	s.engine.API.Close()
	if err = p.aufraeumen(); err != nil {
		s.engine.logCode(LogTempLeft, 1)
	}
	p.mu.Lock()
	p.sitzung = nil
	p.mu.Unlock()
	close(s.fertig)
}

func (p *Persoenlich) aktuell() (*sitzung, *Engine) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.sitzung, p.ruhe
}

// HandlePanel bedient das Fenster über die Pipe, mit und ohne Sitzung.
func (p *Persoenlich) HandlePanel(ctx context.Context, r io.Reader, w io.Writer) {
	bedienePanel(ctx, p, &p.fragen, r, w)
}

// StartPanel hält den einen Pipe-Listener über alle Sitzungen.
func (p *Persoenlich) StartPanel(ctx context.Context, listen func() (panel.Acceptor, error)) func() {
	return startePanel(ctx, listen, p.HandlePanel, func() {
		if p.cfg.Log != nil {
			_ = p.cfg.Log.Write(LogPipeFault, 1)
		}
	})
}

func (p *Persoenlich) panelStatus() panel.Message {
	s, ruhe := p.aktuell()
	vorgabe, err := p.cfg.Vorgabe()
	if err != nil {
		vorgabe = "?" // unlesbar zählt als gesetzt und kaputt: Es wird nichts geöffnet
	}
	var m panel.Message
	if s != nil {
		if m = s.engine.panelStatus(); m.Type != "zustand" {
			return m
		}
		m.Modus, m.Adresse = panel.ModusPersoenlich, s.adresse
		m.Frei = s.engine.frei()
		// Skripte starten hier nur aus dem Hauptfenster; „setup_start“ weist der Läufer ab, also nennt er keine.
		m.Setups = []panel.Setup{}
	} else {
		state, until, fault := ruhe.HaltStatus()
		m = panel.Message{Type: "zustand", Zustand: state, Setups: []panel.Setup{}, Modus: panel.ModusWartet}
		if fault {
			m.Zustand = "stoerung"
		}
		if !until.IsZero() {
			m.Bis = until.UTC().Format(time.RFC3339Nano)
		}
		var letzte string
		if ruhe.State.Load(anlageDatei, &letzte) == nil {
			m.Adresse, _ = PruefeAnlage(letzte)
			m.Frueher = true
		}
	}
	if vorgabe != "" {
		m.AdresseFest = true
		if s == nil {
			m.Adresse, _ = PruefeAnlage(vorgabe)
		}
	}
	return m
}

func abgewiesen(code string) panel.Message { return panel.Message{Type: "fehler", Code: code} }

func (p *Persoenlich) panelCommand(ctx context.Context, m panel.Message) panel.Message {
	s, ruhe := p.aktuell()
	switch m.Type {
	case "status":
	case "zustimmung_lesen", "zustimmung_setzen":
		return p.zustimmung(m)
	case "anmeldung_vorbereiten":
		return p.vorbereiten(m.Adresse)
	case "anmeldung_fertig":
		if code := p.fertig(ctx, m.Kennung); code != "" {
			return abgewiesen(code)
		}
	case "abmelden":
		if code := p.abmelden(); code != "" {
			return abgewiesen(code)
		}
	case "lauf_abholen":
		if s == nil {
			return abgewiesen("abgewiesen")
		}
		select {
		case s.engine.klick <- m.Einmalschluessel:
		default:
			return abgewiesen("abgewiesen")
		}
	case "neu_laden":
		if s == nil {
			return abgewiesen("abgewiesen")
		}
		select {
		case s.engine.neu <- struct{}{}:
		default:
		}
	case "pause", "weiter", "fortsetzen", "anhalten":
		ziel := ruhe
		if s != nil {
			ziel = s.engine
		}
		if r := ziel.panelCommand(ctx, m); r.Type == "fehler" && r.Code != "stoerung" {
			return r
		}
	case "antwort":
		if s == nil {
			return abgewiesen("abgewiesen")
		}
		if r := s.engine.panelCommand(ctx, m); r.Type == "fehler" {
			return r
		}
	default:
		return abgewiesen("abgewiesen")
	}
	return p.panelStatus()
}

// vorbereiten prüft die Adresse (A12b) und erzeugt das Geheimnis, dessen Prüfwert das Fenster an den Kern gibt. Während
// einer Sitzung nimmt der Läufer keine Adresse an.
func (p *Persoenlich) vorbereiten(angefragt string) panel.Message {
	p.mu.Lock()
	belegt, offen := p.sitzung != nil, p.offen
	p.mu.Unlock()
	if belegt {
		return abgewiesen("abgewiesen")
	}
	// Ohne vollständiges Löschen beginnt niemand: Die nächste Person sähe sonst die Daten der vorigen (E8).
	if offen && p.aufraeumen() != nil {
		return abgewiesen("stoerung")
	}
	vorgabe, err := p.cfg.Vorgabe()
	if err != nil {
		return abgewiesen("adresse")
	}
	adresse, err := WaehleAnlage(vorgabe, angefragt)
	if err != nil {
		return abgewiesen("adresse")
	}
	raw := make([]byte, 32)
	if _, err = rand.Read(raw); err != nil {
		return abgewiesen("stoerung")
	}
	geheimnis := base64.RawURLEncoding.EncodeToString(raw)
	p.mu.Lock()
	p.vorbereitung = &vorbereitung{adresse, geheimnis}
	p.mu.Unlock()
	sum := sha256.Sum256([]byte(geheimnis))
	return panel.Message{Type: "anmeldung_bereit", Pruefwert: base64.RawURLEncoding.EncodeToString(sum[:]), Adresse: adresse}
}

// fertig holt das Gerätetoken (E10) und beginnt die Sitzung. Das Geheimnis gilt genau einmal. Die Antwort ist ein
// Fehlercode der Pipe, leer bei Erfolg.
func (p *Persoenlich) fertig(ctx context.Context, kennung string) string {
	p.mu.Lock()
	v, belegt, state := p.vorbereitung, p.sitzung != nil, p.state
	p.vorbereitung = nil
	p.mu.Unlock()
	if v == nil || belegt {
		return "abgewiesen"
	}
	konto, err := p.cfg.Konto()
	if err != nil || konto == "" {
		return "abgewiesen"
	}
	trust := Trust{URL: v.adresse, CA: p.cfg.CA}
	abholer, err := NewAPI(trust, "", nil)
	if err != nil {
		return "abgewiesen"
	}
	defer abholer.Close()
	reply, ablauf, err := abholer.Abholen(ctx, kennung, v.geheimnis)
	if err != nil {
		return "abgewiesen"
	}
	key, err := base64.StdEncoding.Strict().DecodeString(reply.AnlagePubkey)
	if err != nil {
		return "abgewiesen"
	}
	cred := Credential{Trust: trust, DeviceID: reply.DeviceID, Token: reply.Token, ExpiresAt: reply.ExpiresAt, Pubkey: key, Personal: true}
	if err := p.beginne(state, cred, v.adresse, ablauf, konto); err != nil {
		// Was schon auf der Platte liegt, geht sofort (E8). Gelingt das nicht, holen es Abmelden und Vorbereiten nach.
		if p.aufraeumen() != nil {
			(&Engine{Log: p.cfg.Log}).logCode(LogTempLeft, 1)
		}
		return "stoerung"
	}
	return ""
}

// beginne legt Zugang und Adresse ab und startet die Sitzung.
func (p *Persoenlich) beginne(state *State, cred Credential, adresse string, ablauf time.Time, konto string) error {
	if err := state.Save("credential", cred); err != nil {
		return err
	}
	if err := state.Save(anlageDatei, adresse); err != nil {
		return err
	}
	s := &sitzung{adresse: adresse, ablauf: ablauf, stop: make(chan struct{}), fertig: make(chan struct{})}
	e := p.cfg.Bau(state, cred)
	e.State, e.Credential, e.Version, e.Log = state, cred, p.cfg.Version, p.cfg.Log
	e.Konto, e.klick, e.neu, e.fragenVon = konto, make(chan string, 1), make(chan struct{}, 1), &p.fragen
	api, err := NewAPI(cred.Trust, cred.Token, func() error { s.beende(); return nil })
	if err != nil {
		return err
	}
	api.Persoenlich(ablauf)
	e.API, s.engine = api, e
	p.mu.Lock()
	p.sitzung = s
	p.mu.Unlock()
	p.start <- s
	return nil
}

// abmelden beendet die Sitzung und kehrt erst zurück, wenn die Personendaten gelöscht sind.
func (p *Persoenlich) abmelden() string {
	p.mu.Lock()
	s, offen := p.sitzung, p.offen
	p.vorbereitung = nil
	p.mu.Unlock()
	if s != nil {
		s.beende()
		select {
		case <-s.fertig:
		case <-time.After(abmeldeFrist):
			return "stoerung"
		}
		p.mu.Lock()
		offen = p.offen
		p.mu.Unlock()
	}
	if offen && p.aufraeumen() != nil {
		return "stoerung"
	}
	return ""
}
