package client

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/fenster"
	panel "github.com/januaport/januaport-plugins/desktop-runner/internal/pipe"
)

// Folgelauf am Gerät freigeben (#1649 A). Ein Mensch klickt in einer PC-App; das gibt genau EINEN nächsten Lauf eines
// Pins frei, den der Läufer ohne Leerlaufbedingung abholt, längstens zehn Minuten lang. Alle anderen Bedingungen
// bleiben: aktive Sitzung ohne Sperre, Konto gleich expected_account, Halt, Pause, Not-Aus, verifizierte Umgebung.
// Die Freigabe lebt nur im Arbeitsspeicher unter e.mu: nichts davon geht auf die Platte oder überlebt einen Neustart.

const (
	// folgelaufDauer ist die Frist der Freigabe ab dem Scharfschalten.
	folgelaufDauer = 10 * time.Minute
	// folgelaufNachlauf ist die Schonzeit nach dem Ende eines eigenen Laufs: Dessen Eingabe (RPA) soll sich nicht
	// selbst freigeben.
	folgelaufNachlauf = 3 * time.Second
	// folgelaufUngueltig ist die Klasse, mit der der Kern die Freigabe im Claim ablehnt (HTTP 400).
	folgelaufUngueltig = "folgelauf_ungueltig"
)

// folgelaufFreigabe ist die eine, am Gerät scharfgeschaltete Freigabe. Seit ist der Zeitpunkt des Scharfschaltens nach
// der Uhr des Läufers (der Kern prüft ihn gegen seine eigene), Bis das Ende der Frist. haltAt trägt nur die verbrauchte
// Freigabe: die Halt-Version bei der Abholung.
type folgelaufFreigabe struct {
	App, Pin, Commit string
	Seit, Bis        time.Time
	haltAt           uint64
}

// folgelaufRunKey und folgelaufPermit markieren einen Lauf, der über die Freigabe abgeholt wurde; nur adhocWith setzt
// sie, nur im Kontext (Arbeitsspeicher). Der Spawn prüft, dass seit der Abholung kein Halt dazwischenkam.
type folgelaufRunKey struct{}
type folgelaufPermit struct{ haltVersion uint64 }

func isFolgelaufRun(ctx context.Context) bool {
	_, ok := ctx.Value(folgelaufRunKey{}).(folgelaufPermit)
	return ok
}

// folgelaufPermitValidLocked läuft in der kritischen Sektion des Spawns (wie panelPermitValidLocked).
func (e *Engine) folgelaufPermitValidLocked(ctx context.Context) bool {
	p, ok := ctx.Value(folgelaufRunKey{}).(folgelaufPermit)
	return !ok || p.haltVersion == e.haltVersion
}

// claimOutcome ist das Ergebnis einer Abholrunde. Tried: Es ging ein Claim an den Kern. Folgelauf: Der Auftrag kam über
// die verbrauchte Freigabe.
type claimOutcome struct {
	Job       *Job
	Folgelauf *folgelaufFreigabe
	// Sofort: Der Auftrag kam über den Sofort-Claim (#1726). SofortUngueltig: Der Kern lehnte ihn mit 400
	// sofort_ungueltig ab; die Schleife lädt die Konfiguration neu.
	Sofort          *sofortClaim
	SofortUngueltig bool
	Err             error
	Tried           bool
}

func (e *Engine) now() time.Time {
	if e.uhr != nil {
		return e.uhr()
	}
	return time.Now()
}

// markEigenEnde hält das Ende eines eigenen Laufs fest (Schonzeit der Freigabe). releaseAdmission und releaseRun
// geben die Sperren der Läufer frei und rufen es ein; nie unter e.mu aufrufen.
func (e *Engine) markEigenEnde() {
	e.mu.Lock()
	e.eigenEnde = e.now()
	e.mu.Unlock()
}

func (e *Engine) releaseAdmission() { e.markEigenEnde(); e.admission.Unlock() }
func (e *Engine) releaseRun()       { e.markEigenEnde(); e.runMu.Unlock() }

// folgelaufSitzungOK ist die Startregel ohne Leerlaufbedingung für die Freigabe, dazu keine Sperre der Sitzung. Es ist
// die einzige Stelle neben der Pipe-Zulassung und executeReserved, die den Leerlauf auslässt.
func folgelaufSitzungOK(s Session, c Config) bool {
	return localStartRefusal(s, c) == nil && !s.Locked
}

// busy: Ein eigener Auftrag ist claimed oder running (Zulassung oder Laufsperre belegt).
func (e *Engine) busy() bool {
	if !e.admission.TryLock() {
		return true
	}
	e.admission.Unlock()
	if !e.runMu.TryLock() {
		return true
	}
	e.runMu.Unlock()
	return false
}

func (e *Engine) readSession() (Session, error) {
	if e.Session == nil {
		return Session{}, ErrAccount
	}
	return e.Session()
}

// folgelaufApp sucht die App im verifizierten Manifest (Vertrag 5). Fehlt es, ist es unverifiziert oder trägt es die
// App nicht (oder mit anderem Commit), gibt es keine.
func (e *Engine) folgelaufApp(b Bundle, name string) (App, bool) {
	m, err := VerifyManifest(b.Manifest.Envelope, e.Credential.Pubkey, e.Credential.DeviceID, 0)
	if err != nil || m.Contract != WindowsContract || m.Apps == nil {
		return App{}, false
	}
	for _, a := range *m.Apps {
		if a.Name == name {
			return a, true
		}
	}
	return App{}, false
}

// armFolgelauf schaltet die Freigabe scharf. Jede Bedingung prüft der Läufer selbst, unabhängig vom Bedienfeld: Fähigkeit
// des Kerns, kein Halt, kein eigener Lauf (und 3 s danach), aktive ungesperrte Sitzung mit dem erwarteten Konto, eine
// Eingabe von höchstens 3 s Alter, die App im verifizierten Manifest, der Pin im Feld folgelauf der App. Eine neue
// ersetzt die alte; eine abgelehnte lässt die bestehende unberührt.
func (e *Engine) armFolgelauf(app, pin string) error {
	if e.Container != nil || e.State == nil {
		return panel.ErrProtocol
	}
	// Zulassung und Laufsperre halten: Während der Prüfung startet kein eigener Lauf, und keiner läuft schon.
	if !e.admission.TryLock() {
		return ErrBusy
	}
	defer e.admission.Unlock()
	if !e.runMu.TryLock() {
		return ErrBusy
	}
	defer e.runMu.Unlock()
	now := e.now()
	e.mu.Lock()
	b, version := e.bundle, e.haltVersion
	blocked := e.haltedLocked(time.Now()) || e.panelPending || (!e.eigenEnde.IsZero() && now.Sub(e.eigenEnde) < folgelaufNachlauf)
	e.mu.Unlock()
	if blocked || b.Config.Contract != WindowsContract || !b.Config.Folgelauf {
		return ErrFolgelauf
	}
	s, err := e.readSession()
	if err != nil || s.Idle < 0 || s.Idle > fenster.MaxEingabeAlter || !folgelaufSitzungOK(s, b.Config) {
		return ErrFolgelauf
	}
	a, ok := e.folgelaufApp(b, app)
	if !ok || !slices.Contains(NewAppStore(e.State).FolgelaufPins(a), pin) {
		return ErrFolgelauf
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.haltedLocked(time.Now()) || version != e.haltVersion {
		return ErrFolgelauf
	}
	e.folge = &folgelaufFreigabe{App: a.Name, Pin: pin, Commit: a.Commit, Seit: now, Bis: now.Add(folgelaufDauer)}
	return nil
}

// dropFolge nimmt die Freigabe zurück: mit nil jede, sonst nur genau diese (ein Ablauf oder eine Ablehnung darf keine
// neuere Freigabe löschen).
func (e *Engine) dropFolge(only *folgelaufFreigabe) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.folge != nil && (only == nil || *e.folge == *only) {
		e.folge = nil
	}
}

// folgelaufGueltig liefert die Freigabe samt Sitzung und Stand, wenn sie noch gilt, und löscht sie sonst: Ablauf,
// Sitzung gesperrt, getrennt, anderes Konto oder nicht lesbar (Sperre und Benutzerwechsel), Fähigkeit des Kerns oder App
// nicht mehr im verifizierten Manifest. Der Blick ist lazy (Zustand, Abholrunde, Schleife) und braucht kein Ereignis.
func (e *Engine) folgelaufGueltig() (f *folgelaufFreigabe, s Session, b Bundle) {
	if e.Container != nil {
		return nil, s, b
	}
	e.mu.Lock()
	cur := e.folge
	if cur == nil {
		e.mu.Unlock()
		return nil, s, b
	}
	snap := *cur
	b = e.bundle
	e.mu.Unlock()
	s, err := e.readSession()
	a, appOK := e.folgelaufApp(b, snap.App)
	appOK = appOK && a.Commit == snap.Commit
	if err != nil || !e.now().Before(snap.Bis) || !b.Config.Folgelauf || b.Config.Contract != WindowsContract || !folgelaufSitzungOK(s, b.Config) || !appOK {
		e.dropFolge(&snap)
		return nil, s, b
	}
	return &snap, s, b
}

// claimBody ist die Freigabe, mit der ein Gerät, das nur wegen des Leerlaufs nicht bereit ist, abholen darf; nil, wenn
// es keine gibt oder das Gerät aus einem anderen Grund nicht bereit ist (Halt, Pause, belegt, Umgebung).
func (e *Engine) claimBody() *folgelaufFreigabe {
	f, s, b := e.folgelaufGueltig()
	if f == nil {
		return nil
	}
	e.mu.Lock()
	halted := e.haltedLocked(time.Now()) || e.panelPending
	e.mu.Unlock()
	if halted || e.busy() || !e.readyWith(b, s, true) {
		return nil
	}
	return f
}

// consumeFolge verbraucht die Freigabe bei der Abholung. Nur wenn sie noch genau dieselbe und gültig ist (nicht
// zurückgenommen, ersetzt oder abgelaufen, kein Halt dazwischen), gilt der Auftrag als über sie geholt.
func (e *Engine) consumeFolge(f folgelaufFreigabe) *folgelaufFreigabe {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.folge == nil || *e.folge != f {
		return nil
	}
	e.folge = nil
	if !e.now().Before(f.Bis) || e.haltedLocked(time.Now()) {
		return nil
	}
	f.haltAt = e.haltVersion
	return &f
}

// claimRound ist eine Abholrunde der Schleife. Ein bereites Gerät holt wie bisher ab, ohne Körper. Ein Gerät, das nur
// wegen des Leerlaufs nicht bereit ist, holt nur mit gültiger Freigabe ab, mit genau dem Körper der Freigabe, sonst nur
// über den Sofort-Claim (claimSofortRound, #1726). Ein 400 folgelauf_ungueltig verwirft die Freigabe ohne Neuversuch und
// steht als fester Code im Log.
func (e *Engine) claimRound(ctx context.Context) claimOutcome {
	if e.isReady() {
		j, err := e.claim(ctx)
		return claimOutcome{Job: j, Err: err, Tried: true}
	}
	f := e.claimBody()
	if f == nil {
		return e.claimSofortRound(ctx)
	}
	j, err := e.claimWith(ctx, f, "")
	out := claimOutcome{Job: j, Err: err, Tried: true}
	var he *HTTPError
	switch {
	case errors.As(err, &he) && he.Status == 400 && he.Class == folgelaufUngueltig:
		e.dropFolge(f)
		e.logCode(LogFolgelauf, 1)
	case err == nil && j != nil:
		out.Folgelauf = e.consumeFolge(*f)
	}
	return out
}

// folgelaufZustand ist das Zustandsfeld der Pipe: die geltende Freigabe oder nil.
func (e *Engine) folgelaufZustand() *panel.Folge {
	f, _, _ := e.folgelaufGueltig()
	if f == nil {
		return nil
	}
	return &panel.Folge{App: f.App, Pin: f.Pin, Bis: f.Bis.UTC().Format(time.RFC3339)}
}

// withdrawnFolge löscht die Freigabe einer App, die nach einem Abgleich nicht mehr (oder mit anderem Commit) im
// Manifest steht.
func (e *Engine) withdrawnFolge(m Manifest) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.folge == nil {
		return
	}
	if m.Apps != nil {
		for _, a := range *m.Apps {
			if a.Name == e.folge.App && a.Commit == e.folge.Commit {
				return
			}
		}
	}
	e.folge = nil
}
