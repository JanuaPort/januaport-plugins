package client

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/oberflaeche"
	panel "github.com/januaport/januaport-plugins/desktop-runner/internal/pipe"
)

type Bundle struct {
	Manifest     ManifestState          `json:"manifest"`
	Config       Config                 `json:"config"`
	Environments map[string]Environment `json:"environments"`
}
type Engine struct {
	Container  ContainerExecutor
	State      *State
	API        *API
	Credential Credential
	Version    string
	Session    func() (Session, error)
	Spawn      Spawn
	Capture    func(context.Context) ([]byte, error) // platform GDI, only after Go authorization
	// LiesFenster liest genau das übergebene Fenster (platform UIA, #1919); nil: jeder jnpt.element ist ein Fehlgriff.
	LiesFenster func(context.Context, uint64) (oberflaeche.Lesung, error)
	// AufbauErlaubt ist die einzige Naht für den Fensteraufbau (#1919 SEC L1): nil heißt aus. main setzt im
	// Windows-Läufer OberflaecheErlaubt, der Server-Läufer nichts. pin ist der Skriptname; gefragt wird nach dem
	// Fehlgriff, bevor ein Aufbau entsteht, und noch einmal vor dem Senden. Ein Fehler heißt nie ja.
	AufbauErlaubt   func(ctx context.Context, pin string) (bool, error)
	ChildEnv        []string
	Temps           *RunTemps // nil: State.Root/tmp ohne OS-Schutz (Tests); main verdrahtet MkdirPrivate
	Log             *Logger   // optional, nur feste Codes
	Config          Config
	mu              sync.Mutex
	runMu           sync.Mutex
	imageUse        map[string]time.Time
	bundle          Bundle
	active          Process
	activeKey       string
	activeCancel    context.CancelFunc
	activeDone      chan struct{}
	cancel          context.CancelFunc
	widerrufe       []chan struct{} // guarded by mu; begonnene Widerrufe, auf die Run vor seinem Ende wartet
	syncErr         error
	envPruneFault   bool       // guarded by mu; wie pruneFault, für das Abräumen der Umgebungen (#1537)
	envSchutzFault  bool       // guarded by mu; wie pruneFault, für das Nachholen der Rechte beim Start (#1780)
	pruneFault      bool       // guarded by mu; letzter Aufräumversuch scheiterte (Log nur beim ersten Mal)
	pruneHook       func()     // nur Tests: läuft in pruneStored unter der Zustandssperre (#1421)
	useMu           sync.Mutex // Blattsperre: nimmt nie eine andere Sperre
	useEnv          string     // guarded by useMu; Umgebungsschlüssel des laufenden Jobs, vom Abräumen ausgenommen (#1537)
	halt            haltState
	haltLoaded      bool
	haltFault       bool
	haltPending     bool
	haltVersion     uint64
	haltThrough     time.Time
	haltAttempt     time.Time
	haltSendMu      sync.Mutex
	claimCancel     context.CancelFunc
	admission       sync.Mutex // Windows admission from request through completion, including setups
	panelRuns       sync.WaitGroup
	panelOnline     bool // guarded by mu; last sync/heartbeat observation, never guessed from a UI flag
	panelPending    bool
	panelGeneration uint64 // claim replies crossing a setup admission are discarded
	Questions       panel.Questions
	Konto           string             // nur PC-Anmeldung (#2136): das Windows-Konto der Sitzung
	klick           chan string        // nur PC-Anmeldung: Einmalschlüssel eines Klicks
	neu             chan struct{}      // nur PC-Anmeldung: Abgleich sofort
	fragenVon       *panel.Questions   // nur PC-Anmeldung: die Leitung des Läufers
	lastRuns        lastRuns           // letzter Setup-Lauf je Pin/Setup, nur im Arbeitsspeicher (#1398)
	uhr             func() time.Time   // nur Tests: Uhr der Freigabe (nil: time.Now)
	folge           *folgelaufFreigabe // guarded by mu; die eine Freigabe am Gerät (#1649 A), nur im Arbeitsspeicher
	eigenEnde       time.Time          // guarded by mu; Ende des letzten eigenen Laufs (Schonzeit der Freigabe)
	sofortCancel    context.CancelFunc // guarded by mu; schließt die offene Rückfrage eines Sofortstarts bei Halt oder Pause (#1726)
	sofortBis       time.Time          // guarded by mu; bis dahin kein Sofort-Claim nach 400 sofort_ungueltig (#1726)
	helferStop      context.CancelFunc // guarded by mu; bricht ein laufendes jnpt.element ab (#1919)
	aufbau          aufbauPlatz        // guarded by mu; der Fensteraufbau eines Fehlgriffs, nur im Arbeitsspeicher (#1919)
	signalAbgelehnt string             // guarded by mu; Ergebnis, dessen Signal element_fehlt der Kern mit 400 abwies (#1919 N3)
}

func envKey(p Pin) string      { return p.Commit + "-" + sum([]byte(p.Path)) }
func (e *Engine) view() Bundle { e.mu.Lock(); defer e.mu.Unlock(); return e.bundle }
func (e *Engine) Revoke() error {
	fertig := make(chan struct{})
	defer close(fertig)
	e.mu.Lock()
	e.widerrufe = append(e.widerrufe, fertig) // vor cancel: Run sieht den Widerruf, bevor er endet
	e.folge = nil
	e.leereAufbauLocked()
	if e.cancel != nil {
		e.cancel()
	}
	if e.helferStop != nil {
		e.helferStop()
	}
	p := e.active
	done := e.activeDone
	if e.Container != nil && e.activeCancel != nil {
		e.activeCancel()
	}
	e.mu.Unlock()
	if p != nil {
		p.Kill()
		p.Wait()
	}
	if done != nil {
		<-done
	}
	err := e.State.Revoke()
	if cache, ok := e.Container.(interface{ PruneLibs() error }); ok {
		err = errors.Join(err, cache.PruneLibs())
	}
	return err
}

// warteAufWiderrufe hält Run auf, bis begonnene Widerrufe fertig sind: Mit Run endet der Prozess, ein halb gelöschter
// Zustandsordner bliebe sonst liegen (JanuaPort/januaport#2130 P6).
func (e *Engine) warteAufWiderrufe() {
	e.mu.Lock()
	offen := e.widerrufe
	e.widerrufe = nil
	e.mu.Unlock()
	for _, fertig := range offen {
		<-fertig
	}
}

// Sync holt Konfiguration und Manifest, prüft sie und bereitet die Umgebungen der Pins vor. Fehler auf
// Manifest-Ebene (Konfiguration, Signatur, Seq, Gerät, Vertrag, ObserveTime, Speichern, Widerruf, Abbruch, offline)
// verwerfen alles und behalten den alten Stand. Jeder andere Fehler im Pin-Schritt trifft nur diesen Pin (#1391): Er
// bleibt ohne Umgebung (Start `refused/runtime`), das Manifest wird trotzdem gespeichert und angewendet, damit
// kein kaputter Pin einen Entzug oder die guten Pins aufhält. Versucht wird es wieder an den Sync-Punkten.
func (e *Engine) Sync(ctx context.Context) (err error) {
	defer func() {
		e.observePanelNetwork(err)
		e.logSyncFailed(ctx, err)
	}()
	config, err := e.API.Config(ctx)
	if err != nil {
		return err
	}
	if config.Device.ID != e.Credential.DeviceID {
		return ErrManifest
	}
	if e.persoenlich() {
		config.ExpectedAccount = e.Konto // Der Kern nennt am PC keines (#2134); es ist das der Sitzung.
	}
	signed, err := e.API.Manifest(ctx)
	if err != nil {
		return err
	}
	old := e.view()
	m, err := e.verifyCurrentManifest(signed, old)
	if err != nil {
		return err
	}
	envs := map[string]Environment{}
	for _, p := range m.Pins {
		if p.Container != nil || p.Sandbox != nil {
			continue
		}
		key := envKey(p)
		env, perr := e.pinEnvironment(ctx, old, p, key)
		if perr != nil {
			if manifestLevel(ctx, perr) {
				return perr
			}
			e.logCode(LogSyncFailed, syncFailClass(perr))
			continue
		}
		envs[key] = env
	}
	lastSync := time.Now().UTC()
	if e.Container == nil {
		lastSync, err = e.State.ObserveTime(lastSync)
		if err != nil {
			return err
		}
	}
	next := Bundle{ManifestState{signed, lastSync}, config, envs}
	if err = e.State.Save("manifest", next); err != nil {
		return err
	}
	e.mu.Lock()
	e.bundle = next
	e.Config = config
	e.mu.Unlock()
	e.withdrawnFolge(m)
	e.pruneStored()
	e.pruneEnvironments(m)
	e.ensureApps(ctx, m)
	return nil
}

// pinEnvironment liefert die versiegelte Umgebung des Pins: aus dem Cache (geprüft) oder frisch aus dem Paket. Eine
// abweichende Cache-Umgebung wird nie wiederverwendet, und die Umgebung einer älteren Version springt nie ein: Der
// Schlüssel enthält den Commit.
func (e *Engine) pinEnvironment(ctx context.Context, old Bundle, p Pin, key string) (Environment, error) {
	env, ok := old.Environments[key]
	if !ok {
		loadErr := e.State.Load("env-"+key, &env)
		ok = loadErr == nil
		if loadErr != nil && !os.IsNotExist(loadErr) {
			return Environment{}, loadErr
		}
	}
	if ok {
		if env.Origin.Pin != p.Pin || env.Origin.Algo != p.Algo {
			return Environment{}, ErrManifest
		}
		if err := VerifyEnvironment(filepath.Join(e.State.Root, "envs", env.Dir), env.Files); err != nil {
			return Environment{}, err
		}
		if !sameSet(env.Tools, p.DeclaredTools) {
			return Environment{}, ErrManifest
		}
		return env, nil
	}
	raw, err := e.API.Package(ctx, p)
	if err != nil {
		return Environment{}, err
	}
	env = Environment{}
	err = e.State.Use(func() error {
		var x error
		// Kein Siegel gespeichert: Ein vorhandenes Verzeichnis ist der Rest eines Abbruchs vor dem Speichern (#1425).
		var siegel Environment
		unfertig := os.IsNotExist(e.State.loadLocked("env-"+key, &siegel))
		envs := filepath.Join(e.State.Root, "envs")
		if unfertig {
			// Der Rest kann schon eingeschränkte Rechte tragen; vor dem Ersetzen lösen (#1780).
			if x = e.State.envSchutzAufheben(filepath.Join(envs, key)); x != nil {
				return x
			}
		}
		env, x = prepare(envs, raw, p, unfertig)
		if x != nil {
			return x
		}
		// Rechte erst am fertigen Ordner, weil Verschieben die alten mitnimmt, und vor dem Siegel (#1780): Ohne
		// Rechte gibt es keine Umgebung.
		if x = e.State.envSchutzSetzen(filepath.Join(envs, env.Dir)); x != nil {
			return x
		}
		dir := filepath.Join(e.State.Root, "packages")
		if x = os.MkdirAll(dir, 0700); x != nil {
			return x
		}
		return os.WriteFile(filepath.Join(dir, key), raw, 0600)
	})
	if err != nil {
		return Environment{}, err
	}
	if err = e.State.Save("env-"+key, env); err != nil {
		return Environment{}, err
	}
	return env, nil
}

// manifestLevel trennt die Fehler, die den ganzen Abgleich verwerfen, vom Fehler eines einzelnen Pins. Offline
// gehört dazu (SEC E1): Bei kurzem Netzausfall laufen die alten, versiegelten Umgebungen weiter, und ein Entzug
// wartet nur bis zum nächsten Abgleich mit Netz. Nur der Netzfehler zählt, nicht IsOffline: Ein 5xx beim Abruf des
// Pakets trifft diesen einen Pin und hält weder Entzug noch die übrigen Pins auf (#1391).
func manifestLevel(ctx context.Context, err error) bool {
	return errors.Is(err, ErrRevoked) || ctx.Err() != nil || isNetworkFailure(err)
}

// sameEnvelope: Dieselbe signierte Hülle (SEC E2). Verglichen werden die Signatur und die kanonischen Bytes, also
// genau das, was die Signatur deckt, nicht geparste Felder. Die kanonische Form hält auch nach einem Neustart, wenn
// der Speicher die Hülle neu serialisiert hat (HTML-Escapes in Texten mit & < >).
func sameEnvelope(a, b SignedManifest) bool {
	if a.Sig != b.Sig {
		return false
	}
	ca, errA := canonical(a.Manifest)
	cb, errB := canonical(b.Manifest)
	return errA == nil && errB == nil && bytes.Equal(ca, cb)
}

// logSyncFailed schreibt den festen Code 2 mit Klasse (1 hash, 2 runtime, 3 manifest, 4 sonst), nie einen Namen
// oder Text. Nach Widerruf (der Zustand wird gelöscht) und beim Abbruch des Prozesses bleibt das Log unberührt.
func (e *Engine) logSyncFailed(ctx context.Context, err error) {
	if err == nil || errors.Is(err, ErrRevoked) || ctx.Err() != nil {
		return
	}
	e.logCode(LogSyncFailed, syncFailClass(err))
}

func syncFailClass(err error) uint64 {
	switch {
	case errors.Is(err, ErrHash):
		return 1
	case errors.Is(err, ErrRuntime):
		return 2
	case errors.Is(err, ErrManifest):
		return 3
	}
	return 4
}
func sameSet(a, b []string) bool {
	a = slices.Clone(a)
	b = slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}
func (e *Engine) isReady() bool {
	b := e.view()
	if len(b.Manifest.Envelope.Manifest) == 0 {
		return false
	}
	if e.Container != nil {
		// #2074: Ein gesperrter Läufer lehnt jeden Lauf ab; „bereit“ würde den Alarm verdecken.
		if s, ok := e.Container.(interface{ Blocked() bool }); ok && s.Blocked() {
			return false
		}
		return serverContract(b.Config.Contract) && b.Config.Contract == e.API.Contract() && b.Config.Device.Kind == "server" && b.Config.StartPolicy.Mode == "always"
	}
	if b.Config.Contract != WindowsContract {
		return false
	}
	s, err := e.Session()
	if err != nil {
		return false
	}
	return e.readyWith(b, s, false)
}

// readyWith ist die Bereitschaft eines Windows-Geräts für die gelesene Sitzung. ohneLeerlauf lässt allein die
// Leerlaufbedingung aus (Freigabe des Folgelaufs, #1649 A); alles andere gilt unverändert.
func (e *Engine) readyWith(b Bundle, s Session, ohneLeerlauf bool) bool {
	if len(b.Manifest.Envelope.Manifest) == 0 || b.Config.Contract != WindowsContract {
		return false
	}
	for _, env := range b.Environments {
		if VerifyEnvironment(filepath.Join(e.State.Root, "envs", env.Dir), env.Files) != nil {
			return false
		}
	}
	cfg := b.Config
	if ohneLeerlauf {
		cfg.StartPolicy.Mode = "always"
	}
	return Ready(s, cfg, len(b.Environments) > 0)
}

func ReadFrame(r io.Reader) ([]byte, error) {
	var head [4]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return nil, err
	}
	n := binary.BigEndian.Uint32(head[:])
	if n == 0 || n > 8<<20 {
		return nil, ErrProtocol
	}
	b := make([]byte, n)
	_, err := io.ReadFull(r, b)
	return b, err
}
func WriteFrame(w io.Writer, v any) error {
	b := encode(v)
	if len(b) == 0 || len(b) > 8<<20 {
		return ErrProtocol
	}
	var head [4]byte
	binary.BigEndian.PutUint32(head[:], uint32(len(b)))
	if _, err := w.Write(head[:]); err != nil {
		return err
	}
	n, err := w.Write(b)
	if err == nil && n != len(b) {
		return io.ErrShortWrite
	}
	return err
}
func finish(r Result, end, detail string) Result {
	r.End = end
	r.Detail = detail
	r.Log = ""
	r.FinishedAt = time.Now().UTC().Format(time.RFC3339)
	return r
}

// Nur der Laufweg protokolliert die Abweisung. Parser und Cache-Prüfungen
// laufen auch ohne Auftrag und können sich während eines Starts wiederholen.
// Die Aufrufer übergeben ausschließlich feste Klassen, keine Fehlertexte.
func logManifest(class string) {
	log.Print("Manifest: ", class)
}

// Die Abweisung eines Abrufs erlaubt keinen autonomen Offline-Start.
func manifestFetchError(stage string, err error) error {
	var httpErr *HTTPError
	switch {
	case errors.As(err, &httpErr) && httpErr.Status == 429:
		log.Print(stage, ": Drosselung")
		return ErrOffline
	case IsOffline(err):
		log.Print(stage, ": Netz- oder Serverfehler")
		return ErrOffline
	default:
		log.Print(stage, ": Prüfung fehlgeschlagen")
		return ErrManifest
	}
}

func refused(r Result, err error) Result {
	detail := "hash"
	switch {
	case errors.Is(err, ErrSecret):
		detail = "secret"
	case errors.Is(err, ErrRuntime):
		detail = "runtime"
	case errors.Is(err, ErrAccount):
		detail = "account"
	case errors.Is(err, ErrIdle):
		detail = "idle"
	case errors.Is(err, ErrFolgelauf):
		detail = "folgelauf"
	case errors.Is(err, ErrNichtBestaetigt):
		detail = "nicht_bestaetigt"
	case errors.Is(err, ErrManifest):
		detail = "manifest"
	case errors.Is(err, ErrOffline):
		detail = "offline"
	}
	return finish(r, "refused", detail)
}
func (e *Engine) Execute(ctx context.Context, r Result, env Environment, input json.RawMessage, runToken string, wall, calls int) Result {
	if e.workHalted() {
		return finish(r, "cancelled", "")
	}
	if !e.runMu.TryLock() {
		return finish(r, "internal", "")
	}
	defer e.releaseRun()
	return e.executeReserved(ctx, r, env, input, runToken, wall, calls)
}

// The caller owns runMu. Setup admission holds it before runs/start, so no
// direct Execute can slip between HTTP authorization and process preparation.
func (e *Engine) executeReserved(ctx context.Context, r Result, env Environment, input json.RawMessage, runToken string, wall, calls int) (out Result) {
	s, err := e.Session()
	e.mu.Lock()
	config := e.Config
	e.mu.Unlock()
	if err != nil {
		return refused(r, ErrAccount)
	}
	// Nur der Pipe-Weg setzt das Merkmal im Kontext (nie im Draht oder Zustand); Zeitplan, Ad hoc
	// und jeder Lauf nach einem Neustart bleiben unter der vollen Startregel einschließlich idle.
	var why error
	if isPanelRun(ctx) || isFolgelaufRun(ctx) || isSofortRun(ctx) {
		why = localStartRefusal(s, config)
		if why == nil && s.Locked && (isFolgelaufRun(ctx) || isSofortRun(ctx)) {
			why = ErrAccount
		}
	} else {
		why = startRefusal(s, config)
	}
	if why != nil {
		return refused(r, why)
	}
	release, err := e.holdEnv(env.Dir)
	if err != nil {
		return finish(r, "internal", "")
	}
	defer release()
	if !safeName(env.Dir) || env.Dir != envKey(env.Origin) || env.Origin.Commit != r.Commit {
		return refused(r, ErrHash)
	}
	raw, err := os.ReadFile(filepath.Join(e.State.Root, "packages", env.Dir))
	if err != nil {
		return refused(r, ErrHash)
	}
	d, err := openDelivery(raw, env.Origin)
	if err != nil {
		if errors.Is(err, ErrManifest) {
			logManifest("Paketmanifest")
		}
		return refused(r, err)
	}
	files, pm := d.files, d.manifest
	if pm.Entry != env.Entry || pm.Timeout != env.Timeout || !sameSet(pm.Tools, env.Tools) {
		logManifest("Umgebung")
		return refused(r, ErrManifest)
	}

	// Die Tabelle für jnpt.element kommt aus dem geprüften Paket, nie aus dem Arbeitsordner (#1919).
	var tabelle *oberflaeche.Tabelle
	if roh, da := files["oberflaeche.json"]; da {
		if tabelle, err = oberflaeche.Lesen(roh); err != nil {
			logManifest("Oberfläche")
			return refused(r, ErrManifest)
		}
	}

	dir := filepath.Join(e.State.Root, "envs", env.Dir)
	if VerifyEnvironment(dir, env.Files) != nil {
		return refused(r, ErrHash)
	}
	if !inputOK(input) || wall < 1 || env.Timeout < 1 {
		return finish(r, "internal", "")
	}
	if len(env.Tools) > 0 && runToken == "" {
		return refused(r, ErrOffline)
	}
	tmp, err := e.temps().Create(RunID(r.Key()))
	if err != nil {
		return finish(r, "internal", "")
	}
	// Erst nach p.Close() (Job-Teardown) und cancel: LIFO der defers.
	defer e.removeRunTemp(tmp)
	if err = e.State.Mark(r, "started"); err != nil {
		return finish(r, "internal", "")
	}
	runCtx, cancel := context.WithTimeout(ctx, time.Duration(min(wall, env.Timeout))*time.Second)
	defer cancel()
	runtime := filepath.Join(dir, "runtime")
	launch := Launch{Dir: tmp, Exe: filepath.Join(runtime, "python.exe"), Args: []string{"-I", "-B", filepath.Join(runtime, "bootstrap.py")}, Env: childEnv(e.ChildEnv, tmp)}
	e.mu.Lock()
	// L2-1: this check and Spawn must remain in the same critical section.
	if e.haltedLocked(time.Now()) {
		e.mu.Unlock()
		return finish(r, "cancelled", "")
	}
	if !e.panelPermitValidLocked(ctx) || !e.folgelaufPermitValidLocked(ctx) || !e.sofortPermitValidLocked(ctx) {
		e.mu.Unlock()
		return finish(r, "cancelled", "")
	}
	p, err := e.Spawn(runCtx, launch)
	if err != nil {
		e.mu.Unlock()
		return finish(r, "internal", "")
	}
	e.active = p
	e.activeKey = r.Key()
	e.activeCancel = cancel
	// Ein eigener Abbruch für jnpt.element: Der Widerruf muss auch durchkommen, während das Fenster nicht antwortet.
	helferCtx, helferStop := context.WithCancel(runCtx)
	e.helferStop = helferStop
	e.leereAufbauLocked() // der neue Lauf ersetzt den Aufbau des vorigen
	e.mu.Unlock()
	questions := newRunQuestions(e.fragen(), env.Origin)
	helpers := e.newRunHelpers(r, env.Origin)
	helpers.stand.tabelle, helpers.stand.konto, helpers.stand.eingabe = tabelle, s.Account, input
	var readerDone chan struct{}
	defer func() {
		cancel()
		p.Close()
		if readerDone != nil {
			<-readerDone
		}
		questions.wait()
		// Nach einem Fehlgriff ist der Lauf rot, auch wenn das Skript ihn fängt (#1919).
		if helpers.stand.fehlgriff && out.End != "cancelled" {
			out = finish(r, "error", "")
		}
		if helpers.stand.fehlgriff {
			out.ElementFehlt = &helpers.stand.fehlt
		}
		out.Result = helpers.result // reader has stopped; last value, including null
		// Completion capture shares the five-attempt budget. Its own bounded
		// context permits an end capture after the script's wall deadline.
		captureCtx, captureCancel := context.WithTimeout(ctx, 10*time.Second)
		// F1: local Halt cancels runCtx, not ctx. Check L2 state at the
		// capture boundary under its mutex; GDI and HTTP must run unlocked.
		e.mu.Lock()
		captureBlocked := e.haltedLocked(time.Now())
		e.mu.Unlock()
		if !captureBlocked {
			_ = helpers.screenshot(captureCtx, true)
		}
		captureCancel()
		e.mu.Lock()
		e.active = nil
		e.activeKey = ""
		e.activeCancel = nil
		e.helferStop = nil
		if out.End != "error" {
			e.leereAufbauLocked()
		}
		e.mu.Unlock()
	}()
	if err = WriteFrame(p.Input(), struct {
		Entry string          `json:"entry"`
		Input json.RawMessage `json:"input"`
	}{env.Entry, input}); err != nil {
		if runCtx.Err() != nil {
			return finish(r, "cancelled", "")
		}
		return finish(r, "internal", "")
	}
	exited := make(chan Result, 1)
	exitResult := func(out Result) {
		select {
		case exited <- out:
		default:
		}
	}
	var inputMu sync.Mutex
	writeScript := func(v any) error {
		inputMu.Lock()
		defer inputMu.Unlock()
		return WriteFrame(p.Input(), v)
	}
	readerDone = make(chan struct{})
	go func() {
		defer close(readerDone)
		used := 0
		var lastID int64
		for {
			b, err := ReadFrame(p.Output())
			if err != nil {
				exitResult(finish(r, "internal", ""))
				return
			}
			var kind struct {
				Type string `json:"type"`
			}
			if json.Unmarshal(b, &kind) != nil {
				exitResult(finish(r, "internal", ""))
				return
			}
			switch kind.Type {
			case "ergebnis", "screenshot", elementRahmen:
				ctx := runCtx
				if kind.Type == elementRahmen {
					ctx = helferCtx
				}
				if helpers.handle(ctx, kind.Type, b, writeScript) != nil {
					writeScript(panel.Message{Type: "fehler", Code: "abgewiesen"})
					exitResult(finish(r, "internal", ""))
					return
				}
			case "frage":
				if questions.start(runCtx, b, func(v any) error {
					err := writeScript(v)
					if err != nil {
						exitResult(finish(r, "internal", ""))
					}
					return err
				}) != nil {
					writeScript(panel.Message{Type: "fehler", Code: "abgewiesen"})
					exitResult(finish(r, "internal", ""))
					return // Reject a second pending raw question at the runner.
				}
			case "exited":
				var v struct {
					Type string `json:"type"`
					Code int    `json:"code"`
				}
				if strict(b, &v) != nil {
					exitResult(finish(r, "internal", ""))
					return
				}
				if v.Code == 0 {
					exitResult(finish(r, "ok", ""))
				} else {
					exitResult(finish(r, "error", ""))
				}
				return
			case "tool_call":
				var v struct {
					Type      string          `json:"type"`
					ID        int64           `json:"id"`
					Name      string          `json:"name"`
					Arguments json.RawMessage `json:"arguments"`
				}
				if strict(b, &v) != nil || v.ID <= lastID || !slices.Contains(env.Tools, v.Name) || !inputOK(v.Arguments) || runToken == "" {
					exitResult(finish(r, "internal", ""))
					return
				}
				lastID = v.ID
				if used >= calls {
					exitResult(finish(r, "limit", "tool_calls"))
					return
				}
				used++
				result, err := e.API.MCP(runCtx, runToken, v.ID, v.Name, v.Arguments)
				if err != nil {
					exitResult(finish(r, "internal", ""))
					return
				}
				if err = writeScript(struct {
					Type   string          `json:"type"`
					ID     int64           `json:"id"`
					Result json.RawMessage `json:"result"`
				}{"tool_result", v.ID, result}); err != nil {
					exitResult(finish(r, "internal", ""))
					return
				}
			default:
				exitResult(finish(r, "internal", ""))
				return // stdout/log are not accepted frames.
			}
		}
	}()
	select {
	case out := <-exited:
		if runCtx.Err() != nil {
			if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
				out = finish(r, "timeout", "")
			} else {
				out = finish(r, "cancelled", "")
			}
		}
		p.Kill()
		p.Wait()
		return out
	case <-runCtx.Done():
		p.Kill()
		p.Wait()
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			return finish(r, "timeout", "")
		}
		return finish(r, "cancelled", "")
	}
}

func (e *Engine) temps() RunTemps {
	if e.Temps != nil {
		return *e.Temps
	}
	return RunTemps{Base: filepath.Join(e.State.Root, "tmp")}
}
func (e *Engine) logCode(code LogCode, n uint64) {
	if e.Log != nil {
		_ = e.Log.Write(code, n)
	}
}

// removeRunTemp läuft nach dem Prozessbaum. Bleibt etwas gesperrt, räumt der
// Besen beim nächsten Start auf; der nächste Lauf bekommt ohnehin ein neues.
func (e *Engine) removeRunTemp(dir string) {
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			time.Sleep(200 * time.Millisecond)
		}
		if e.temps().Remove(dir) == nil {
			return
		}
	}
	e.logCode(LogTempLeft, 1)
}

// deliverOne stellt höchstens ein Ergebnis zu. Verwirft der Journal ein vom
// Kern dauerhaft abgelehntes Ergebnis, bleibt davon nur eine feste Logzeile.
func (e *Engine) deliverOne(ctx context.Context) {
	before := e.State.Dropped()
	var reported string // Testauftrag, dessen Ergebnis der Kern bestätigt hat
	err := e.State.DeliverOne(func(r Result) error {
		reported = ""
		r = e.mitSignal(r)
		if len(r.Result) > 0 {
			var order TestOrder
			if !uuidRE.MatchString(r.JobID) {
				return ErrProtocol
			}
			if err := e.State.Load("test-"+r.JobID, &order); err != nil {
				return err
			}
			if err := e.nachSignal(r, e.API.ReportTest(ctx, r, e.Credential, order)); err != nil {
				return err
			}
			reported = r.JobID
			return nil
		}
		return e.meldeErgebnis(ctx, r)
	})
	e.raeumeAufbau() // auch ohne Ergebnis im Rückstau
	// Erst nach dem Journal: Scheitert dessen Speichern, wiederholt sich die Zustellung und braucht das Siegel noch.
	if err == nil && reported != "" {
		e.dropTestSeal(reported)
	}
	if after := e.State.Dropped(); after > before {
		e.logCode(LogResultDropped, after)
	}
}

// dropTestSeal löscht die Freigabebindung test-<job_id> eines bestätigten Testergebnisses (#1537). Scheitert das, bleibt
// sie liegen; die Zustellung ist davon nicht berührt.
func (e *Engine) dropTestSeal(jobID string) {
	_ = e.State.Use(func() error { return removeTree(filepath.Join(e.State.Root, "test-"+jobID)) })
}

// holdEnv nimmt den Umgebungsschlüssel des Jobs vom Abräumen aus (#1537). Das Eintragen läuft unter der
// Zustandssperre wie das Abräumen: Es liegt entweder ganz davor (der Job prüft danach, was übrig ist) oder ganz danach
// (das Abräumen sieht den Schlüssel). Genau ein Job läuft zugleich (runMu).
func (e *Engine) holdEnv(key string) (release func(), err error) {
	err = e.State.Use(func() error {
		e.useMu.Lock()
		e.useEnv = key
		e.useMu.Unlock()
		return nil
	})
	if err != nil {
		return nil, err
	}
	return func() {
		e.useMu.Lock()
		e.useEnv = ""
		e.useMu.Unlock()
	}, nil
}

func (e *Engine) heldEnv() string {
	e.useMu.Lock()
	defer e.useMu.Unlock()
	return e.useEnv
}

// abschluss beendet einen Lauf, dessen Marker schon steht, nach einem internen Fehler (Speichern, Uhr): Ohne
// Abschluss bliebe der Marker bis zum Neustart stehen und jeder weitere Auftrag endete mit ErrBusy (#1434).
// Nach gesetztem Marker gibt es keinen Rückweg ohne report; ein Fehler des Abschlusses selbst (Widerruf, Platte)
// geht an den Aufrufer.
func (e *Engine) abschluss(r Result) error { return e.report(finish(r, "internal", "")) }

func (e *Engine) report(r Result) error {
	if err := e.State.Append(r); err != nil {
		return err
	}
	return nil
}
func (e *Engine) scheduled(ctx context.Context, p Pin, s Schedule, slot time.Time) error {
	if e.Container == nil {
		if !e.admission.TryLock() {
			return nil
		}
		defer e.releaseAdmission()
	}
	// B3/B6: skipped slots have no marker and no result; resume never catches up.
	if e.scheduleHalted(slot) {
		return nil
	}
	b := e.view()
	m, err := ParseManifest(b.Manifest.Envelope.Manifest)
	if err != nil {
		logManifest("Zeitplan Bestand")
		return err
	}
	r := Result{RunKey: RunKey(p, s, slot), ManifestSeq: m.Seq, Commit: p.Commit}
	if p.Container != nil {
		r = containerResult(r)
	}
	ok, err := e.reserveScheduled(p.Pin+"/"+s.Name, r, slot)
	if err != nil || !ok {
		return err
	}
	// #1792 (Ilka c-7556483242, Bedingung 3): Der Not-Aus nimmt einen Pin aus dem Manifest. Gestartet wird nur, was
	// das aktuelle, geprüfte Manifest für diesen Slot trägt, auch wenn der Aufrufer einen älteren Pin in der Hand hält.
	if !pinCurrent(m, p) || ((p.Sandbox != nil || p.Container != nil) && !slices.ContainsFunc(p.Schedules, func(signed Schedule) bool { return slices.Equal(encode(signed), encode(s)) })) {
		logManifest("Zeitplan Pin")
		return e.report(refused(r, ErrManifest))
	}
	if e.syncErr != nil {
		if !IsOffline(e.syncErr) {
			if errors.Is(e.syncErr, ErrManifest) {
				logManifest("Zeitplan Sync")
			}
			return e.report(refused(r, e.syncErr))
		}
		now := time.Now()
		if e.Container == nil {
			now, err = e.State.ObserveTime(now)
			if err != nil {
				return e.abschluss(r)
			}
		}
		// Windows K8 also marks refusals for the core's offline counters.
		if e.Container == nil {
			r.RanOffline = true
		}
		if !OfflineAllowed(p, m.GraceHours, b.Manifest.LastSync, now) {
			if e.Container == nil {
				e.logCode(LogOfflineExpired, 1)
			}
			return e.report(refused(r, ErrOffline))
		}
		r.RanOffline = true
	}
	if p.Container != nil {
		return e.scheduledContainer(ctx, r, p, s)
	}
	if p.Sandbox != nil {
		return e.report(e.executeSandbox(ctx, r, p, s.Input, 0, 10000, time.Time{}))
	}
	env, ok := b.Environments[envKey(p)]
	if !ok {
		return e.report(refused(r, ErrRuntime))
	}
	var token string
	if len(p.DeclaredTools) > 0 {
		start, err := e.API.Start(ctx, r)
		var httpErr *HTTPError
		if errors.As(err, &httpErr) && httpErr.Status == 409 && httpErr.Class == "manifest" {
			// A stale start has not consumed a token. Re-sync once, bind the
			// same slot to the newly signed pin, then retry at most once.
			e.syncErr = e.Sync(ctx)
			if e.syncErr != nil {
				return e.report(refused(r, manifestFetchError("Zeitplan-Abgleich", e.syncErr)))
			}
			b = e.view()
			m, err = ParseManifest(b.Manifest.Envelope.Manifest)
			if err != nil {
				logManifest("Zeitplan nach Abgleich")
				return e.report(refused(r, ErrManifest))
			}
			p, s, err = resolveSlot(m, p.Pin, s.Name, slot)
			if err != nil {
				logManifest("Zeitplan Slot")
				return e.report(refused(r, ErrManifest))
			}
			r.ManifestSeq, r.Commit = m.Seq, p.Commit
			env, ok = b.Environments[envKey(p)]
			if !ok {
				return e.report(refused(r, ErrRuntime))
			}
			if err = e.State.Mark(r, "claimed"); err != nil {
				return e.abschluss(r)
			}
			if len(p.DeclaredTools) > 0 {
				start, err = e.API.Start(ctx, r)
			} else {
				start, err = StartReply{}, nil
			}
		}
		if err != nil {
			if errors.Is(err, ErrRevoked) {
				return err
			}
			if IsOffline(err) {
				return e.report(refused(r, ErrOffline))
			}
			if errors.As(err, &httpErr) && httpErr.Class == "manifest" {
				logManifest("Zeitplan Start")
				return e.report(refused(r, ErrManifest))
			}
			return e.report(finish(r, "internal", ""))
		}
		token = start.RunToken
	}
	return e.report(e.Execute(ctx, r, env, s.Input, token, env.Timeout, 10000))
}

// pinCurrent sagt, ob das geprüfte Manifest denselben Pin (Name, Commit, Pfad) trägt (#1792). Den Zeitplan und den
// Slot bindet der Takt, der die Pins aus genau diesem Manifest liest.
func pinCurrent(m Manifest, p Pin) bool {
	return slices.ContainsFunc(m.Pins, func(q Pin) bool {
		if q.Sandbox != nil || p.Sandbox != nil || q.Container != nil || p.Container != nil {
			return slices.Equal(encode(p), encode(q))
		}
		return q.Pin == p.Pin && q.Commit == p.Commit && q.Path == p.Path
	})
}

func resolveSlot(m Manifest, pin, name string, slot time.Time) (Pin, Schedule, error) {
	if !time.Now().UTC().Truncate(time.Minute).Equal(slot) {
		return Pin{}, Schedule{}, ErrManifest
	}
	for _, p := range m.Pins {
		if p.Pin == pin {
			for _, s := range p.Schedules {
				if s.Name == name {
					c, err := parseSchedule(s)
					if err == nil && c.Next(slot.Add(-time.Nanosecond)).Equal(slot) {
						return p, s, nil
					}
				}
			}
		}
	}
	return Pin{}, Schedule{}, ErrManifest
}
func (e *Engine) adhoc(ctx context.Context, j Job) error { return e.adhocWith(ctx, j, nil, nil) }

// adhocWith führt einen abgeholten Auftrag aus. Kam er über die verbrauchte Freigabe des Folgelaufs (f), gilt für den
// Start die Regel ohne Leerlauf (localStartRefusal) und nur für den freigegebenen Pin; jeder andere endet
// refused/folgelauf, ohne zu starten. Kam er über den Sofort-Claim (s, #1726), gilt dieselbe Regel (mit Sperre der
// Sitzung) für jeden Pin, den der Kern ausgegeben hat; bei „bestaetigen“ geht eine Rückfrage voraus, bei „fern“ ein
// Hinweis am Gerät (sofortFreigeben). f und s gibt es nie zugleich.
func (e *Engine) adhocWith(ctx context.Context, j Job, f *folgelaufFreigabe, s *sofortClaim) error {
	if e.Container == nil {
		if !e.admission.TryLock() {
			return nil
		}
		defer e.releaseAdmission()
	}
	if e.workHalted() {
		return nil
	}
	r := Result{JobID: j.JobID, ManifestSeq: j.ManifestSeq, Commit: j.Commit}
	if e.Container != nil && j.Path == "" {
		r = containerResult(r)
	}
	if err := e.State.Mark(r, "claimed"); err != nil {
		return err
	}
	if f != nil {
		if j.Pin != f.Pin {
			return e.report(refused(r, ErrFolgelauf))
		}
		ctx = context.WithValue(ctx, folgelaufRunKey{}, folgelaufPermit{haltVersion: f.haltAt})
	}
	if s != nil {
		ctx = context.WithValue(ctx, sofortRunKey{}, sofortPermit{modus: s.Modus, haltVersion: s.haltAt})
	}
	deadline, _ := time.Parse(time.RFC3339, j.StartBy)
	if !time.Now().Before(deadline) {
		return e.report(finish(r, "internal", ""))
	}
	b := e.view()
	m, err := ParseManifest(b.Manifest.Envelope.Manifest)
	if err != nil {
		logManifest("Ad-hoc Bestand")
		return e.report(refused(r, ErrManifest))
	}
	if m.Seq < j.ManifestSeq {
		// Der Auftrag trägt eine neuere Sequenz als der lokale Stand: einmal nachholen (#1343), nie in einer
		// Schleife. Ohne das wäre ein frisch vergebener Pin abgelehnt, bis der Takt aufholt.
		e.syncErr = e.Sync(ctx)
		if e.syncErr != nil {
			if errors.Is(e.syncErr, ErrRevoked) {
				return e.syncErr
			}
			return e.report(refused(r, manifestFetchError("Nachhol-Sync", e.syncErr)))
		}
		if !time.Now().Before(deadline) {
			return e.report(finish(r, "internal", ""))
		}
		b = e.view()
		if m, err = ParseManifest(b.Manifest.Envelope.Manifest); err != nil {
			logManifest("Ad-hoc nach Abgleich")
			return e.report(refused(r, ErrManifest))
		}
	}
	if m.Seq < j.ManifestSeq {
		logManifest("Ad-hoc Sequenz")
		return e.report(refused(r, ErrManifest))
	}
	pin := findJobPin(m, j)
	if pin == nil {
		logManifest("Ad-hoc Pin")
		return e.report(refused(r, ErrManifest))
	}
	if s != nil {
		if err = e.sofortFreigeben(ctx, j, *pin); err != nil {
			if errors.Is(err, errSofortAbbruch) {
				return e.report(finish(r, "cancelled", ""))
			}
			return e.report(refused(r, err))
		}
	}
	order := NewTestOrder(b.Manifest.Envelope, j)
	if e.Container == nil && order.verified(e.Credential) {
		if err = e.State.Save("test-"+j.JobID, order); err != nil {
			return e.abschluss(r)
		}
	}
	if pin.Sandbox != nil {
		return e.report(e.executeSandbox(ctx, r, *pin, j.Input, j.Limits.WallS, j.Limits.ToolCalls, deadline))
	}
	if pin.Container != nil {
		return e.report(e.executeContainer(ctx, r, *pin, j.AllowedSecretNames, j.Input, deadline, j.Limits.WallS))
	}
	env, ok := b.Environments[envKey(*pin)]
	if !ok {
		return e.report(refused(r, ErrRuntime))
	}
	start, err := e.API.Start(ctx, r)
	if err != nil {
		return e.report(finish(r, "internal", ""))
	}
	return e.report(e.Execute(ctx, r, env, j.Input, start.RunToken, j.Limits.WallS, j.Limits.ToolCalls))
}

// findJobPin sucht den Pin, den der Auftrag nach Name, Commit, Pfad und Algorithmus meint.
func findJobPin(m Manifest, j Job) *Pin {
	for _, p := range m.Pins {
		if p.Pin == j.Pin && p.Commit == j.Commit && p.Path == j.Path && p.Algo == j.Algo {
			return &p
		}
	}
	return nil
}
func (e *Engine) Run(ctx context.Context) error {
	defer e.warteAufWiderrufe()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	e.mu.Lock()
	e.cancel = cancel
	e.loadHaltLocked(time.Now()) // L2-2: before heartbeat, sync, claim or any tick
	e.mu.Unlock()
	// Die persönliche Route des Kerns kennt keine Halt-Meldung (#2134 A2); der Halt am Gerät gilt lokal.
	if e.Container == nil && !e.persoenlich() {
		done := make(chan struct{})
		go func() { defer close(done); e.runHalt(ctx) }()
		defer func() { cancel(); <-done }()
	}
	if err := e.recoverContainers(ctx); err != nil {
		return err
	}
	if e.Container == nil && e.temps().Sweep() != nil {
		e.logCode(LogTempLeft, 1)
	}
	if e.Container == nil {
		e.schuetzeUmgebungen()
	}
	var cached Bundle
	if err := e.State.Load("manifest", &cached); err == nil {
		// Older verified caches supply the sequence for the upgrade sync;
		// they cannot authorize a claim or scheduled execution under the current contract.
		m, verifyErr := VerifyManifest(cached.Manifest.Envelope, e.Credential.Pubkey, e.Credential.DeviceID, 0)
		if verifyErr != nil {
			logManifest("Dienststart Signatur oder Inhalt")
			return verifyErr
		}
		oldServer := e.Container != nil && (m.Contract == 2 || serverContract(m.Contract))
		oldWindows := e.Container == nil && (m.Contract == 1 || m.Contract == 3 || m.Contract == 4)
		if m.Contract != e.API.Contract() && !oldServer && !oldWindows {
			logManifest("Dienststart Vertrag")
			return ErrManifest
		}
		e.mu.Lock()
		e.bundle = cached
		e.Config = cached.Config
		e.mu.Unlock()
	} else if !os.IsNotExist(err) {
		return err
	}
	// Der Kern schaltet bestehende Geräte beim Heartbeat um. Erst danach
	// dürfen Sync und Journal mit dem ausgehandelten Header starten.
	if e.Container != nil {
		var seq uint64
		if m, err := ParseManifest(cached.Manifest.Envelope.Manifest); err == nil {
			seq = m.Seq
		}
		for {
			h, err := e.API.Heartbeat(ctx, Heartbeat{e.API.Contract(), false, e.Version, seq})
			if err == nil {
				e.applyCancellations(h)
				break
			}
			if errors.Is(err, ErrRevoked) {
				return err
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Minute):
			}
		}
	}
	syncNeeded := make(chan struct{}, 1)
	herzschlag := make(chan struct{})
	defer func() { cancel(); <-herzschlag }()
	go func() {
		defer close(herzschlag)
		ticker := time.NewTicker(60 * time.Second)
		defer ticker.Stop()
		// Der Server hat seinen ersten Heartbeat bereits gesendet.
		if e.Container != nil {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
		for {
			b := e.view()
			var seq uint64
			if m, err := ParseManifest(b.Manifest.Envelope.Manifest); err == nil {
				seq = m.Seq
			}
			h, err := e.API.heartbeat(ctx, Heartbeat{e.API.Contract(), e.isReady(), e.Version, seq}, false)
			e.observePanelNetwork(err)
			e.pruneStored() // lokal, auch offline: räumt entzogene Apps nach, deren Ordner beim Sync noch gesperrt war
			if err == nil {
				e.applyCancellations(h)
				if h.ManifestSeqCurrent > seq {
					select {
					case syncNeeded <- struct{}{}:
					default:
					}
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	e.syncErr = e.Sync(ctx)
	var presynced, nextSweep time.Time
	for ctx.Err() == nil {
		if e.Container == nil {
			if _, err := e.State.ObserveTime(time.Now()); err != nil {
				return err
			}
		}
		select {
		case <-syncNeeded:
			e.syncErr = e.Sync(ctx)
		default:
		}
		reportDeadline := min(5*time.Second, time.Until(time.Now().UTC().Truncate(time.Minute).Add(time.Minute)))
		reportCtx, reportStop := context.WithTimeout(ctx, reportDeadline)
		e.deliverOne(reportCtx)
		reportStop()
		if e.persoenlich() {
			// Kein Zeitplan und kein eigener Claim am persönlichen Rechner (#2136, E3): nur der Klick.
			if err := e.persoenlicheRunde(ctx); err != nil {
				return err
			}
			continue
		}
		now := time.Now()
		minute := now.UTC().Truncate(time.Minute)
		b := e.view()
		m, err := ParseManifest(b.Manifest.Envelope.Manifest)
		if err == nil && m.Contract == e.API.Contract() {
			// The same minute boundary drives pre-sync (slot - 1 minute) and due work.
			canRun := presynced.Equal(minute.Add(-time.Minute))
			presync := false
			for _, p := range m.Pins {
				for _, s := range p.Schedules {
					cron, _ := parseSchedule(s)
					if cron.Next(minute).Equal(minute.Add(time.Minute)) {
						presync = true
					}
				}
			}
			if presync && !presynced.Equal(minute) {
				e.syncErr = e.Sync(ctx)
				presynced = minute
				b = e.view()
				m, _ = ParseManifest(b.Manifest.Envelope.Manifest)
			}
			for _, p := range m.Pins {
				for _, s := range p.Schedules {
					cron, _ := parseSchedule(s)
					if canRun && time.Now().UTC().Truncate(time.Minute).Equal(minute) && cron.Next(minute.Add(-time.Nanosecond)).Equal(minute) {
						if err = e.scheduled(ctx, p, s, minute); err != nil && errors.Is(err, ErrRevoked) {
							return err
						}
					}
				}
			}
			// Zeitpläne haben Vorrang. Den nächsten Minutentakt freihalten.
			if e.Container != nil && e.syncErr == nil && !now.Before(nextSweep) && time.Until(minute.Add(time.Minute)) > 32*time.Second {
				e.sweepImages(ctx, m, time.Now())
				nextSweep = now.Add(time.Hour)
			}
		}
		// Claim only in the same serial loop as scheduled execution. Its deadline
		// wakes the loop for the next local minute, independent of the box timer.
		wait := min(26*time.Second, time.Until(minute.Add(time.Minute)))
		if wait <= 0 {
			continue
		}
		pollCtx, stop := context.WithTimeout(ctx, wait)
		out := e.claimRound(pollCtx)
		stop()
		if out.SofortUngueltig {
			e.syncErr = e.Sync(ctx) // #1726: Der Kern sieht den Schalter anders; Konfiguration neu laden
		}
		if out.Err == nil && out.Job != nil {
			if err = e.adhocWith(ctx, *out.Job, out.Folgelauf, out.Sofort); err != nil && errors.Is(err, ErrRevoked) {
				return err
			}
			continue
		}
		if out.Err != nil && !IsOffline(out.Err) && !errors.Is(out.Err, context.DeadlineExceeded) {
			wait = min(wait, 5*time.Second)
		}
		timer := time.NewTimer(min(wait, time.Second))
		select {
		case <-ctx.Done():
			timer.Stop()
		case <-timer.C:
		}
	}
	return ctx.Err()
}

// Use serializes cache writes against revocation; no writer can resurrect data.
func (s *State) Use(fn func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dead {
		return ErrRevoked
	}
	return fn()
}

func (e *Engine) applyCancellations(h HeartbeatReply) {
	e.mu.Lock()
	p, key, cancel := e.active, e.activeKey, e.activeCancel
	e.mu.Unlock()
	if key != "" && slices.Contains(h.Cancel, key) {
		if cancel != nil {
			cancel()
		}
		if p != nil {
			p.Kill()
		}
	}
}

// ensureApps legt die Apps des geprüften Manifests ab (K6b-2). Das ist best effort: Ein Fehler wird nur als
// fester Logcode vermerkt und bricht den Sync nie ab; ein Widerruf oder Abbruch ist kein App-Fehler. Der
// nächste Sync versucht es erneut, bereits versiegelte Apps werden nicht noch einmal geholt.
func (e *Engine) ensureApps(ctx context.Context, m Manifest) {
	if m.Apps == nil || e.Container != nil {
		return
	}
	store := NewAppStore(e.State)
	for _, app := range *m.Apps {
		if err := store.Ensure(ctx, e.API, app); err != nil && ctx.Err() == nil && !errors.Is(err, ErrRevoked) {
			e.logCode(LogAppFault, 1)
		}
	}
}

func (e *Engine) verifyCurrentManifest(signed SignedManifest, old Bundle) (Manifest, error) {
	var seq uint64
	if len(old.Manifest.Envelope.Manifest) > 0 {
		m, err := ParseManifest(old.Manifest.Envelope.Manifest)
		if err != nil {
			return Manifest{}, err
		}
		seq = m.Seq
	}
	minSeq := seq
	if seq > 0 && sameEnvelope(signed, old.Manifest.Envelope) {
		// SEC E2: Nur die Seq-Prüfung entfällt. Dieser Stand ist bereits verifiziert gespeichert; Signatur, Gerät,
		// Vertrag, Uhrmarke und Speichern laufen unverändert.
		minSeq = seq - 1
	}
	m, err := VerifyManifest(signed, e.Credential.Pubkey, e.Credential.DeviceID, minSeq)
	if err != nil {
		return Manifest{}, err
	}
	if m.Contract != e.API.Contract() || serverContract(m.Contract) != (e.Container != nil) {
		return Manifest{}, ErrManifest
	}
	return m, nil
}
