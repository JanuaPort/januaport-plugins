package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/pipe"
)

// Sofortstart (#1726, Läuferteil, Invariante 32). Ein Sofort-Auftrag ist ein gewöhnlicher Auftrag mit einem Merkmal des
// Kerns; neu ist nur, dass ein Arbeitsplatz ihn abholt, obwohl jemand am Rechner arbeitet. Ob und wie, sagt der Schalter
// des Geräts (Config `sofortstart`): aus (wie heute), bestaetigen (Rückfrage im Bedienfeld) oder fern (Start mit
// Hinweis). Der Läufer nennt dem Kern den Modus, den er anwenden wird (S1); der Kern prüft ihn gegen den Schalter.

const (
	sofortAus         = "aus"
	sofortBestaetigen = "bestaetigen"
	sofortFern        = "fern"

	// sofortUngueltig ist die Klasse, mit der der Kern den Claim ablehnt (HTTP 400).
	sofortUngueltig = "sofort_ungueltig"
	// sofortSperre ist die Zeit nach einem 400, in der kein Sofort-Claim mehr hinausgeht: Die Konfiguration wird neu
	// geladen, und ein Kern, der den Schalter weiter anders sieht, wird nicht jede Sekunde gefragt.
	sofortSperre = time.Minute
	// sofortFristMax und sofortFristMin begrenzen die Frist der Rückfrage in Sekunden.
	sofortFristMax = 600
	sofortFristMin = 5
	// sofortFrageText folgt dem Titel (Pinname); der Text ist fest und nimmt nie Eingabe auf.
	sofortFrageText = " soll jetzt auf diesem PC laufen."
)

// errSofortAbbruch: Zwischen Abholung und Start kam ein Halt oder eine Pause dazwischen; der Lauf endet cancelled.
var errSofortAbbruch = errors.New("sofort: abgebrochen")

// sofortRunKey und sofortPermit markieren einen Lauf, der über den Sofort-Claim abgeholt wurde; nur adhocWith setzt sie,
// nur im Kontext (Arbeitsspeicher, nie im Draht, Journal oder Zustand). Der Wert trägt den Modus, den der Läufer im Claim
// genannt hat, und die Halt-Version vor dem Claim; der Spawn prüft, dass kein Halt dazwischenkam.
type sofortRunKey struct{}
type sofortPermit struct {
	modus       string
	haltVersion uint64
}

// sofortClaim ist das Ergebnis eines Sofort-Claims für adhocWith.
type sofortClaim struct {
	Modus  string
	haltAt uint64
}

func isSofortRun(ctx context.Context) bool {
	_, ok := ctx.Value(sofortRunKey{}).(sofortPermit)
	return ok
}

// sofortPermitValidLocked läuft in der kritischen Sektion des Spawns (wie folgelaufPermitValidLocked).
func (e *Engine) sofortPermitValidLocked(ctx context.Context) bool {
	p, ok := ctx.Value(sofortRunKey{}).(sofortPermit)
	return !ok || p.haltVersion == e.haltVersion
}

// sofortstartValid prüft das Feld der Konfiguration: Fehlt es, gilt aus; steht es da, ist es genau eine der drei
// Zeichenketten (null, leer, andere Typen und Schreibweisen sind Protokollfehler).
func sofortstartValid(raw []byte) bool {
	var top map[string]json.RawMessage
	if json.Unmarshal(raw, &top) != nil {
		return false
	}
	v, ok := top["sofortstart"]
	if !ok {
		return true
	}
	var s string
	if bytes.Equal(bytes.TrimSpace(v), []byte("null")) || json.Unmarshal(v, &s) != nil {
		return false
	}
	return s == sofortAus || s == sofortBestaetigen || s == sofortFern
}

// sofortModus ist der Modus, mit dem ein Gerät, das allein wegen des Leerlaufs nicht bereit ist, einen Sofort-Auftrag
// abholen darf; leer, wenn es das nicht darf. Es ist neben claimBody die einzige Stelle mit readyWith(…, true). Dazu die
// Halt-Version vor dem Claim. Bedingungen: Schalter nicht aus (aus der zuletzt geladenen Konfiguration), keine scharfe
// Freigabe des Folgelaufs (sie hat Vorrang, nie beide Körper), kein Halt und keine Pause, kein eigener Auftrag, aktive
// und ungesperrte Sitzung mit dem erwarteten Konto, Umgebung bereit, nicht schon bereit. Bei bestaetigen muss ein
// Bedienfeld angeschlossen sein: Ohne dieses könnte niemand bestätigen, und der Auftrag bliebe besser liegen.
func (e *Engine) sofortModus() (string, uint64) {
	if e.Container != nil {
		return "", 0
	}
	b := e.view()
	modus := b.Config.Sofortstart
	if b.Config.Contract != WindowsContract || (modus != sofortBestaetigen && modus != sofortFern) {
		return "", 0
	}
	if f, _, _ := e.folgelaufGueltig(); f != nil {
		return "", 0
	}
	e.mu.Lock()
	gesperrt := e.now().Before(e.sofortBis)
	halted := e.haltedLocked(time.Now()) || e.panelPending
	version := e.haltVersion
	e.mu.Unlock()
	if gesperrt || halted || e.busy() {
		return "", 0
	}
	s, err := e.readSession()
	if err != nil || !folgelaufSitzungOK(s, b.Config) || !e.readyWith(b, s, true) || e.readyWith(b, s, false) {
		return "", 0
	}
	// Beide Modi brauchen ein angeschlossenes Bedienfeld: bestaetigen für die Rückfrage, fern für Blase, „Fernstart an“ und
	// den Halt-Knopf (SEC R4 B1, S3). Ohne es bleibt der Auftrag in der Schlange.
	if !e.Questions.Attached() {
		return "", 0
	}
	return modus, version
}

// claimSofortRound ist der Teil von claimRound für ein Gerät, das nur wegen des Leerlaufs nicht bereit ist und keine
// Freigabe des Folgelaufs hat. Ein 400 sofort_ungueltig heißt: kein Neuversuch in dieser Runde (Sperre), neuer fester
// Logcode 12 n=1, die Schleife lädt die Konfiguration neu.
func (e *Engine) claimSofortRound(ctx context.Context) claimOutcome {
	modus, version := e.sofortModus()
	if modus == "" {
		return claimOutcome{}
	}
	j, err := e.claimWith(ctx, nil, modus)
	out := claimOutcome{Job: j, Err: err, Tried: true}
	var he *HTTPError
	switch {
	case errors.As(err, &he) && he.Status == 400 && he.Class == sofortUngueltig:
		e.mu.Lock()
		e.sofortBis = e.now().Add(sofortSperre)
		e.mu.Unlock()
		e.logCode(LogSofortstart, 1)
		out.SofortUngueltig = true
	case err == nil && j != nil:
		out.Sofort = &sofortClaim{Modus: modus, haltAt: version}
	}
	return out
}

// sofortFrist ist die Frist der Rückfrage in Sekunden: der Rest der Startfrist des Auftrags, höchstens 600 s, abgerundet.
// Bleiben weniger als fünf Sekunden, gibt es keine Rückfrage (false): der Auftrag wird sofort abgelehnt.
func sofortFrist(rest time.Duration) (int, bool) {
	s := int(min(rest, sofortFristMax*time.Second) / time.Second)
	if s < sofortFristMin {
		return 0, false
	}
	return s, true
}

// sofortFreigeben ist der Schritt zwischen Abholung und Start (nur adhocWith, nur für einen Sofort-Auftrag): erst die
// Startregel (aktive, ungesperrte Sitzung mit dem erwarteten Konto, sonst account), dann je nach Modus Rückfrage oder
// Hinweis. Jeder Fehler endet ohne Start.
func (e *Engine) sofortFreigeben(ctx context.Context, j Job, pin Pin) error {
	p, _ := ctx.Value(sofortRunKey{}).(sofortPermit)
	s, err := e.readSession()
	e.mu.Lock()
	config := e.Config
	e.mu.Unlock()
	if err != nil || !folgelaufSitzungOK(s, config) {
		return ErrAccount
	}
	if p.modus == sofortFern {
		e.mu.Lock()
		weiter := e.sofortPermitValidLocked(ctx) && !e.haltedLocked(time.Now())
		e.mu.Unlock()
		if !weiter {
			return errSofortAbbruch
		}
		if !e.sofortFernHinweis() {
			return ErrNichtBestaetigt
		}
		return nil
	}
	return e.sofortBestaetigen(ctx, j, pin)
}

// sofortFernHinweis meldet dem Bedienfeld einen Start ohne Rückfrage (S3). Fester Code, kein Pin, kein Titel. Kommt er nicht
// durch (kein Bedienfeld, voller Puffer), meldet er false und der Lauf startet nicht (SEC R4 B1).
func (e *Engine) sofortFernHinweis() bool {
	return e.Questions.Notify(pipe.Message{Type: "hinweis", Code: "fernstart"})
}

// sofortBestaetigen fragt im Bedienfeld über den vorhandenen Fragenweg. Titel ist der Pinname aus dem geprüften
// Manifest (höchstens 40 Zeichen, nie Eingabe), der Text fest. Nur „Starten“ (Wahl 0) bestätigt; Ablehnen, Frist, keine
// Antwort, Halt, Pause, Trennung und ein Halt zwischen Abholung und Antwort enden alle mit ErrNichtBestaetigt (S6).
func (e *Engine) sofortBestaetigen(ctx context.Context, j Job, pin Pin) error {
	deadline, _ := time.Parse(time.RFC3339, j.StartBy)
	frist, ok := sofortFrist(time.Until(deadline))
	if !ok {
		return ErrNichtBestaetigt
	}
	askCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	e.mu.Lock()
	if !e.sofortPermitValidLocked(ctx) || e.haltedLocked(time.Now()) {
		e.mu.Unlock()
		return ErrNichtBestaetigt
	}
	e.sofortCancel = cancel // Halt und Pause (stopForHaltLocked) schließen die Rückfrage
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		e.sofortCancel = nil
		e.mu.Unlock()
	}()
	titel := questionTitle(pin)
	wahl, err := e.Questions.Ask(askCtx, pipe.Message{Type: "frage", ID: "sofort-" + j.JobID, Titel: titel, Text: titel + sofortFrageText, Optionen: []string{"Starten", "Ablehnen"}, FristS: frist})
	e.mu.Lock()
	weiter := e.sofortPermitValidLocked(ctx) && !e.haltedLocked(time.Now())
	e.mu.Unlock()
	if err != nil || wahl == nil || *wahl != 0 || !weiter || askCtx.Err() != nil {
		return ErrNichtBestaetigt
	}
	return nil
}
