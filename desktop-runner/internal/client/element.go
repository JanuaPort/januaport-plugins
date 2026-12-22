package client

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/oberflaeche"
)

// jnpt.element (#1919 D1): Go liest das Fenster und sucht, Python fragt nur. Die Tabelle kommt aus dem geprüften
// Paket. Beim Fehlgriff entsteht der Fensteraufbau aus demselben Lesevorgang.

// elementLeseGrenze ist die Höchstdauer eines Lesevorgangs (#1919).
var elementLeseGrenze = 5 * time.Second

const (
	elementPause  = 250 * time.Millisecond // Abstand zwischen zwei Lesevorgängen bis zur Frist
	elementFrist  = 60                     // größte Frist des Skripts in Sekunden
	aufbauAblauf  = 10 * time.Minute       // SEC L3
	elementFehlt  = "element_fehlt"
	elementRahmen = "element"
)

// elementStand ist der Zustand von jnpt.element in einem Lauf.
type elementStand struct {
	tabelle   *oberflaeche.Tabelle // nil: Paket ohne oberflaeche.json
	lauf      Result
	pin       string
	konto     string // aus der Sitzung, nie aus der Umgebung des Kinds
	eingabe   json.RawMessage
	testlauf  bool
	fehlgriff bool   // nach dem ersten wird nicht mehr gelesen und der Lauf ist rot
	fehlt     string // Eintrag des ersten Fehlgriffs, leer wenn nicht in der Tabelle
}

type elementAnfrage struct {
	Type    string `json:"type"`
	Eintrag string `json:"eintrag"`
	Fenster uint64 `json:"fenster"`
	FristS  int    `json:"frist_s"`
}

type elementTreffer struct {
	Type     string   `json:"type"`
	OK       bool     `json:"ok"`
	HWND     uint64   `json:"hwnd"`
	Rechteck [4]int32 `json:"rechteck"`
}

// element beantwortet einen Rahmen des Skripts. Endet ctx, kommt keine Antwort: Der Lauf ist dann vorbei.
func (h *runHelpers) element(ctx context.Context, raw []byte, write func(any) error) error {
	var q elementAnfrage
	var felder map[string]json.RawMessage
	if strict(raw, &q) != nil || json.Unmarshal(raw, &felder) != nil || len(felder) != 4 ||
		q.Type != elementRahmen || q.FristS < 0 || q.FristS > elementFrist {
		return ErrProtocol
	}
	fehlt := struct {
		Type string `json:"type"`
		Code string `json:"code"`
	}{"fehler", elementFehlt}
	if h.stand.fehlgriff {
		return write(fehlt)
	}
	eintrag, bekannt := h.stand.tabelle.Eintrag(q.Eintrag)
	var ziel oberflaeche.Ziel // unbekannter Eintrag: beide Namen leer, der Text des Skripts bleibt hier
	var lesung *oberflaeche.Lesung
	if bekannt {
		ziel = oberflaeche.Ziel{Eintrag: q.Eintrag, Fenster: eintrag.Fenster}
		if h.engine.LiesFenster != nil {
			treffer, gelesen, err := h.suche(ctx, eintrag, q.Fenster, time.Duration(q.FristS)*time.Second)
			if err != nil {
				return nil
			}
			if treffer != nil {
				return write(elementTreffer{elementRahmen, true, treffer.Handle,
					[4]int32{treffer.Rechteck.Links, treffer.Rechteck.Oben, treffer.Rechteck.Rechts, treffer.Rechteck.Unten}})
			}
			lesung = gelesen
		}
	}
	h.stand.fehlgriff = true
	h.stand.fehlt = ziel.Eintrag
	// Scheitert das Schreiben, trägt noch das Ergebnis selbst das Signal.
	_ = h.engine.State.MerkeFehlgriff(h.stand.lauf.Key(), h.stand.fehlt)
	// Gefragt wird erst jetzt: Ein Treffer kostet keine Anfrage. Ohne Ja entsteht kein Aufbau.
	aufbauen := h.aufbauErlaubt(ctx)
	if ctx.Err() != nil {
		return nil
	}
	if aufbauen {
		if bekannt {
			eingabe, ok := oberflaeche.EingabeTexte(h.stand.eingabe)
			ziel.Vergleich, ziel.Unvollstaendig = append(eingabe, h.stand.konto), !ok || h.stand.konto == ""
		}
		h.engine.merkeAufbau(h.stand.pin, h.stand.lauf.Key(), oberflaeche.Aufbau(h.stand.tabelle, lesung, ziel))
	}
	return write(fehlt)
}

// aufbauErlaubt: nie offline, nie im Testauftrag, und nur wenn der Kern jetzt ja sagt (SEC L1, L3).
func (h *runHelpers) aufbauErlaubt(ctx context.Context) bool {
	if h.stand.lauf.RanOffline || h.stand.testlauf || h.engine.AufbauErlaubt == nil {
		return false
	}
	ok, err := h.engine.AufbauErlaubt(ctx, h.stand.pin)
	return ok && err == nil
}

// suche liest bis zur Frist. Ein Treffer ist genau ein passendes Element in einem ganz gelesenen Fenster ohne
// Hinweisfenster; mehrere sind sofort ein Fehlgriff. lesung ist der letzte Lesevorgang, nil wenn er scheiterte.
// Ein Fehler heißt: der Lauf wurde abgebrochen.
func (h *runHelpers) suche(ctx context.Context, e oberflaeche.Eintrag, fenster uint64, frist time.Duration) (*oberflaeche.Treffer, *oberflaeche.Lesung, error) {
	ende := time.Now().Add(frist)
	for {
		l, err := h.liesFenster(ctx, fenster)
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		var lesung *oberflaeche.Lesung
		var treffer []oberflaeche.Treffer
		if err == nil {
			lesung = &l
			if !l.Hinweisfenster {
				treffer = oberflaeche.Suche(l, e)
			}
		}
		if len(treffer) == 1 && l.BaumVollstaendig {
			return &treffer[0], lesung, nil
		}
		rest := time.Until(ende)
		if len(treffer) > 1 || rest <= 0 {
			return nil, lesung, nil
		}
		select {
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		case <-time.After(min(elementPause, rest)):
		}
	}
}

// liesFenster wartet höchstens elementLeseGrenze und nie länger als der Lauf, auch wenn der Adapter nicht auf den
// Kontext hört: UI Automation kann in einem fremden Programm hängen.
func (h *runHelpers) liesFenster(ctx context.Context, fenster uint64) (oberflaeche.Lesung, error) {
	ctx, cancel := context.WithTimeout(ctx, elementLeseGrenze)
	defer cancel()
	type antwort struct {
		l   oberflaeche.Lesung
		err error
	}
	fertig := make(chan antwort, 1)
	lies := h.engine.LiesFenster
	go func() {
		l, err := lies(ctx, fenster)
		fertig <- antwort{l, err}
	}()
	select {
	case a := <-fertig:
		return a.l, a.err
	case <-ctx.Done():
		return oberflaeche.Lesung{}, ctx.Err()
	}
}

// aufbauPlatz ist der eine Ort, an dem ein Fensteraufbau liegt: im Arbeitsspeicher, an den Lauf gebunden (SEC L3).
// Er steht nie in Result, Journal, Log, Zustandsdatei oder Bedienfeld.
type aufbauPlatz struct {
	nr       uint64 // unterscheidet Belegungen, damit das Verwerfen nur die eigene trifft
	pin, key string
	roh      []byte
	bis      time.Time
}

// merkeAufbau belegt den Platz neu.
func (e *Engine) merkeAufbau(pin, key string, aufbau []byte) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.aufbau = aufbauPlatz{nr: e.aufbau.nr + 1, pin: pin, key: key, roh: aufbau, bis: e.now().Add(aufbauAblauf)}
}

// leereAufbauLocked (mit e.mu) räumt den Platz; die Zählung läuft weiter.
func (e *Engine) leereAufbauLocked() { e.aufbau = aufbauPlatz{nr: e.aufbau.nr} }

// verwirfAufbau räumt die Belegung nr, nie eine neuere.
func (e *Engine) verwirfAufbau(nr uint64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.aufbau.nr == nr {
		e.leereAufbauLocked()
	}
}

// raeumeAufbau wirft einen abgelaufenen Aufbau weg; die Zustellung ruft es in jedem Takt.
func (e *Engine) raeumeAufbau() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.aufbau.roh != nil && !e.now().Before(e.aufbau.bis) {
		e.leereAufbauLocked()
	}
}

// aufbauFuer liefert den Aufbau, der mit r hinausgehen soll.
func (e *Engine) aufbauFuer(r Result) (aufbauPlatz, bool) {
	e.raeumeAufbau()
	e.mu.Lock()
	defer e.mu.Unlock()
	p := e.aufbau
	return p, p.roh != nil && p.key == r.Key() && r.End == "error" && !r.RanOffline
}

// meldeErgebnis sendet r, mit dem Fensteraufbau seines Laufs, wenn der Kern in diesem Augenblick ja sagt. Nach jeder
// Antwort des Kerns ist der Aufbau weg: Weist er den Bericht ab, geht der nächste Versuch ohne ihn, damit das
// Ergebnis nie an ihm hängt. Nur wenn der Kern gar nicht erreichbar ist, bleibt er für den nächsten Versuch liegen.
func (e *Engine) meldeErgebnis(ctx context.Context, r Result) error {
	p, ok := e.aufbauFuer(r)
	if !ok {
		return e.nachSignal(r, e.API.Report(ctx, r))
	}
	erlaubt, frage := false, error(nil)
	if e.AufbauErlaubt != nil {
		erlaubt, frage = e.AufbauErlaubt(ctx, p.pin)
	}
	var err error
	if erlaubt && frage == nil {
		// Ein 400 trifft hier zuerst nur den Aufbau; das Signal geht mit dem nächsten Versuch noch einmal hinaus.
		err = e.API.ReportMitOberflaeche(ctx, r, p.roh)
	} else {
		if frage == nil || !isNetworkFailure(frage) {
			e.verwirfAufbau(p.nr)
		}
		err = e.nachSignal(r, e.API.Report(ctx, r))
	}
	if err == nil || !isNetworkFailure(err) {
		e.verwirfAufbau(p.nr)
	}
	return err
}

// mitSignal liefert r so, wie es hinausgehen darf: das Signal `element_fehlt` nur, wenn der Kern es laut letztem
// Abgleich kennt und es an diesem Ergebnis nicht schon abgewiesen hat (#1919 N3). Es hängt weder am Schalter für den
// Fensteraufbau noch am Ende des Laufs.
func (e *Engine) mitSignal(r Result) Result {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.bundle.Config.ElementFehlt || e.signalAbgelehnt == r.Key() {
		r.ElementFehlt = nil
	}
	return r
}

// nachSignal merkt ein 400 auf ein Ergebnis mit Signal und ohne Aufbau: Ein zurückgesetzter Kern kennt das Feld nicht
// und wiese den Bericht jedes Mal ab. Der nächste Versuch geht ohne, damit das Ergebnis nie am Signal hängt; das steht
// im Protokoll, denn der Kern hält die Zeitpläne dann nicht an (SEC V1).
func (e *Engine) nachSignal(r Result, err error) error {
	var he *HTTPError
	if r.ElementFehlt != nil && errors.As(err, &he) && he.Status == 400 {
		e.mu.Lock()
		e.signalAbgelehnt = r.Key()
		e.mu.Unlock()
		e.logCode(LogElementSignal, 1)
	}
	return err
}
