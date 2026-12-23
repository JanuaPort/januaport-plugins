// Package mediator ist der vermittler: MCP-Server für das Gateway (Weg A),
// Halter der Pins, einzige Senke für Code (R6) und Gegenstelle des Wächters
// (Weg C). Sein Dienstlog enthält nur Zählwerte (M6); explizites
// januaport.log wird ausschließlich im Lauf-Ergebnis unter _meta ausgegeben.
package mediator

import (
	"context"
	"crypto/subtle"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/januaport/januaport-plugins/laufkern/libs"
	"github.com/januaport/januaport-plugins/script-runner/internal/contract"
	"github.com/januaport/januaport-plugins/script-runner/internal/probegrant"
	"github.com/januaport/januaport-plugins/script-runner/internal/store"
	"github.com/januaport/januaport-plugins/script-runner/internal/ticker"
)

// Config des vermittlers. Leere Dauern bekommen die Standards aus dem
// Vertrag.
type Config struct {
	SocketPath        string       // Unix-Socket für den Wächter (Weg C)
	KeyDir            string       // Plugin-Ordner mit runtime-key, pins.json und desktop-pins.json
	StoreDir          string       // gemeinsames Volume mit dem abholer (Weg D)
	LibsDir           string       // Volume mit den entpackten Python-Bibliotheken (#1041); leer = keine Bibliotheken
	LibsStagingDir    string       // private sibling in the same volume, never mounted in sandbox (#1096)
	LibsLimits        *libs.Limits // Grenzen des Entpackens; nil = libs.DefaultLimits
	GatewayURL        string       // Basis für Weg B, ohne /mcp
	Logger            *slog.Logger
	BusyWait          time.Duration                   // Vertrag §5: 3 s
	PollInterval      time.Duration                   // Abstand für beide Pin-Dateien, runtime-key, Store
	Now               func() time.Time                // Uhr des Taktgebers (#1039); Standard time.Now
	TriggerTimeout    time.Duration                   // HTTP-Frist des Auslöse-Aufrufs; Standard 35 s
	CoreProbeInterval time.Duration                   // Abstand der Versionsabfrage am Kern (/healthz); Standard 30 s
	MaxWallS          int                             // gemeldete und eingehaltene Wandzeitdecke; 0 = contract.MaxWallS
	NewWallTimer      func(time.Duration) *time.Timer // Lauf-Uhr; Standard time.NewTimer
	ProbeKeyPath      string                          // öffentlicher Prüfschlüssel der Probe-Freigabe (#1839), nur lesend; leer = keine Probe
	PinLoadTimeout    time.Duration                   // Frist für das Laden eines Pins im Abgleich; Standard 60 s
}

// Mediator ist der vermittler.
type Mediator struct {
	cfg   Config
	store *store.Store
	log   *slog.Logger
	sb    *sandboxes
	libs  *libs.Manager // nil ohne LibsDir

	mu           sync.Mutex
	key          string
	pins         []pinState
	desktopPins  []desktopState
	desktopCache map[cacheKey]verdict
	repoURL      string
	isolation    string
	cache        map[cacheKey]verdict
	libsURL      string // zuletzt gelesene Repository-URL einer gültigen pins.json (#1041)

	ticker         *ticker.Ticker
	trigger        *gatewayTrigger
	storageCourier *storageCourier
	etl            *etlClient
	core           *coreProbe // gewählte Vertragsfassung (Rückfall auf 2, E4)
	schedState     string     // zuletzt geloggter Zustand von schedules.json

	probeSeen *probegrant.Seen // Einmal-Liste der Probe-Freigaben, nur im RAM (#1839)
	probeBusy chan struct{}    // höchstens eine Probe zugleich, auch während des Paket-Abrufs
	// Nur für die Log-Zeile je Wechsel des Probe-Schlüssels (#2110).
	probeKeyMu      sync.Mutex
	probeKeyMissing bool
}

// New prüft die Konfiguration.
func New(cfg Config) (*Mediator, error) {
	if cfg.SocketPath == "" || cfg.KeyDir == "" || cfg.StoreDir == "" || cfg.GatewayURL == "" {
		return nil, errors.New("mediator: Konfiguration unvollständig")
	}
	if cfg.MaxWallS == 0 {
		cfg.MaxWallS = contract.MaxWallS
	}
	if cfg.MaxWallS < 1 || cfg.MaxWallS > contract.MaxWallS {
		return nil, errors.New("mediator: max_wall_s nicht in 1..86400")
	}
	if cfg.NewWallTimer == nil {
		cfg.NewWallTimer = time.NewTimer
	}
	if cfg.BusyWait == 0 {
		cfg.BusyWait = 3 * time.Second
	}
	if cfg.PollInterval == 0 {
		cfg.PollInterval = 2 * time.Second
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.TriggerTimeout == 0 {
		cfg.TriggerTimeout = triggerTimeout
	}
	if cfg.CoreProbeInterval == 0 {
		cfg.CoreProbeInterval = 30 * time.Second
	}
	if cfg.PinLoadTimeout == 0 {
		cfg.PinLoadTimeout = time.Minute
	}
	m := &Mediator{
		cfg:          cfg,
		store:        store.Open(filepath.Join(cfg.StoreDir, "store.git")),
		log:          cfg.Logger,
		isolation:    contract.IsolationInvalid,
		cache:        map[cacheKey]verdict{},
		desktopCache: map[cacheKey]verdict{},
		ticker:       ticker.New(cfg.Logger),
		probeSeen:    probegrant.NewSeen(),
		probeBusy:    make(chan struct{}, 1),
		trigger:      newGatewayTrigger(cfg.GatewayURL, filepath.Join(cfg.KeyDir, "runtime-key"), cfg.TriggerTimeout),
	}
	m.etl = newETLClient(cfg.GatewayURL)
	m.core = newCoreProbe(m.etl, cfg.CoreProbeInterval, cfg.Logger)
	m.sb = newSandboxes(m.onHello, m.log)
	m.storageCourier = newStorageCourier(cfg.GatewayURL, filepath.Join(cfg.KeyDir, "runtime-key"), cfg.StoreDir, cfg.Now, cfg.Logger)
	m.libs = openLibs(cfg)
	// Erster Abgleich vor dem ersten Request: kein Fenster, in dem ein
	// vorhandener Schlüssel noch nicht gilt.
	m.refresh(context.Background())
	return m, nil
}

// Serve betreibt den Socket für den Wächter und den Abgleich der Pins, bis
// ctx endet.
func (m *Mediator) Serve(ctx context.Context) error {
	_ = os.Remove(m.cfg.SocketPath)
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: m.cfg.SocketPath, Net: "unix"})
	if err != nil {
		return err
	}
	// Der Wächter läuft mit eigener UID und braucht Schreibrecht am Socket;
	// den Ordner sieht er nur read-only (M4).
	if err := os.Chmod(m.cfg.SocketPath, 0o666); err != nil {
		_ = ln.Close()
		return err
	}
	go func() { <-ctx.Done(); _ = ln.Close() }()
	if m.libs != nil {
		defer m.libs.Close()
	}
	go m.pollLoop(ctx)
	coreDone := make(chan struct{})
	go func() { defer close(coreDone); m.core.run(ctx) }()
	defer func() { <-coreDone }()
	storageCtx, cancelStorage := context.WithCancel(ctx)
	storageDone := make(chan struct{})
	go func() { defer close(storageDone); m.storageCourier.Run(storageCtx) }()
	defer func() { cancelStorage(); <-storageDone }()
	return m.sb.accept(ln)
}

func (m *Mediator) pollLoop(ctx context.Context) {
	t := time.NewTicker(m.cfg.PollInterval)
	defer t.Stop()
	for {
		m.refresh(ctx)
		m.tickSchedules(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// onHello übernimmt die Selbstauskunft einer frischen Instanz. Nutzbar ist
// sie nur mit Seccomp-Modus 2 UND unserem Profil (S2, Fassung 3 B2,
// fail-closed).
func (m *Mediator) onHello(isolation string, seccomp int, profile string) bool {
	ok := seccomp == 2 && profile == contract.ProfileJnpt && (isolation == contract.IsolationGVisor || isolation == contract.IsolationStandard)
	m.mu.Lock()
	if ok {
		m.isolation = isolation
	} else {
		m.isolation = contract.IsolationInvalid
	}
	m.mu.Unlock()
	return ok
}

// Handler ist Weg A: POST /mcp und GET /desktop/package mit Bearer runtime-key (R13).
func (m *Mediator) Handler() http.Handler {
	server := mcp.NewServer(&mcp.Implementation{Name: "januaport-script-runner", Version: "1"},
		&mcp.ServerOptions{Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}}})
	server.AddReceivingMiddleware(m.middleware)
	// PropagateRequestCancellation (JanuaPort/januaport#1040, SEC L1): Endet
	// die POST-Anfrage des Gateways (Entzug beim Aufrufer, Relay
	// abgebrochen), endet auch der Lauf — sonst liefe er bis zur Wandzeit und
	// hielte den einzigen Platz. Ohne die Option koppelt der zustandslose
	// Server den Handler-Kontext von der Anfrage ab; ein
	// notifications/cancelled erreicht ihn zustandslos nicht.
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server },
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true, PropagateRequestCancellation: true})
	mux := http.NewServeMux()
	mux.Handle("/mcp", m.auth(h))
	mux.Handle("GET /desktop/package", m.auth(http.HandlerFunc(m.desktopPackage)))
	return mux
}

// HealthHandler ist der eigene Listener für /healthz. 200 heißt: Schlüssel
// da und eine Sandbox mit Seccomp 2 hat sich gemeldet.
func (m *Mediator) HealthHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		m.mu.Lock()
		ok := m.key != "" && m.isolation != contract.IsolationInvalid
		m.mu.Unlock()
		if !ok {
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}
		_, _ = io.WriteString(w, "ok\n")
	})
	return mux
}

func (m *Mediator) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		key := m.key
		m.mu.Unlock()
		got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if key == "" || !ok || subtle.ConstantTimeCompare([]byte(got), []byte(key)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (m *Mediator) middleware(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		switch method {
		case "tools/list":
			return m.toolsList(), nil
		case "tools/call":
			call, ok := req.(*mcp.CallToolRequest)
			if !ok {
				return nil, errors.New("tools/call ohne Parameter")
			}
			return m.callTool(ctx, call)
		}
		return next(ctx, method, req)
	}
}

func (m *Mediator) toolsList() *mcp.ListToolsResult {
	// Außerhalb von m.mu: Taktgeber und m.mu werden nie verschachtelt gesperrt.
	sched := m.ticker.Report()
	m.mu.Lock()
	defer m.mu.Unlock()
	listed := make([]contract.ListedPin, 0, len(m.pins))
	for _, p := range m.pins {
		lp := p.listed()
		if m.desktopNameLocked(p.pin.Name) {
			lp.State, lp.Reason, lp.Script = contract.StateInvalid, contract.ReasonManifestInvalid, nil
		}
		listed = append(listed, lp)
	}
	res := contract.ToolsList(m.contractVersion(), listed, m.isolation, sched)
	meta := res.Meta[contract.MetaRunner].(contract.RunnerMeta)
	meta.MaxWallS = m.cfg.MaxWallS
	if _, ok := m.probeKey(); ok {
		meta.Probe = 1
	}
	for _, p := range m.desktopPins {
		meta.DesktopPins = append(meta.DesktopPins, p.listed())
	}
	res.Meta[contract.MetaRunner] = meta
	return res
}

// openLibs öffnet libs/ und prüft dabei jedes Verzeichnis gegen sein Manifest
// (SEC B3). Ohne LibsDir oder bei einem Fehler gibt es keine Bibliotheken:
// Pins mit `requirements` sind dann libs_invalid, alle anderen laufen wie
// bisher.
func openLibs(cfg Config) *libs.Manager {
	if cfg.LibsDir == "" {
		return nil
	}
	lim := libs.DefaultLimits
	if cfg.LibsLimits != nil {
		lim = *cfg.LibsLimits
	}
	lm, err := libs.Open(cfg.LibsDir, cfg.LibsStagingDir, lim, cfg.Logger)
	if err != nil {
		cfg.Logger.Error("libs nicht verfügbar", "code", "libs_unavailable")
		return nil
	}
	return lm
}
