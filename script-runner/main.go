// Command script-runner ist der Beisteller „Skript-Läufer“ für JanuaPort
// Ein Binary für vier dauerhafte Dienste (apphost optional) und Volume-Init.
//
//	script-runner mediator   vermittler: MCP-Server für das Gateway, Senke, Plätze
//	script-runner guard [--kanal stdio]  Wächter: PID 1 der Sandbox, genau ein Lauf je Instanz
//	script-runner sandbox go|rs  Wächter der Sandbox nach Schalter: go = guard, rs = Rust-Wächter (#1923)
//	script-runner fetcher    abholer: prüft Pins gegen den Standard-Zweig und holt Objekte per ssh in den Store
//
//	script-runner init-libs  bereitet Bibliotheks- und Socket-Ordner vor dem Sandbox-Start vor
//	script-runner apphost    geprüfte Browser-Apps und privates tls-ask-Relay
//	script-runner compose [--plaetze auto|<n>]  vollständige Compose für n Plätze nach stdout
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/januaport/januaport-plugins/script-runner/internal/apphost"
	"github.com/januaport/januaport-plugins/script-runner/internal/contract"
	"github.com/januaport/januaport-plugins/script-runner/internal/fetcher"
	"github.com/januaport/januaport-plugins/script-runner/internal/mediator"
)

// Feste Orte im Container; siehe docker-compose.yml.
const (
	keyDir     = "/run/jnpt/plugins/script-runner"
	gitKeyPath = "/run/jnpt/plugins/script-runner-git/runtime-key"
	// probeKeyPath: öffentlicher Prüfschlüssel der Probe-Freigabe (#1839). Er liegt
	// im nur lesend eingehängten Schlüsselordner des vermittlers (#2110): Er darf
	// nach dem Start kommen, ein ersetzter Schlüssel gilt ohne Neustart.
	probeKeyPath = "/run/jnpt/plugins/script-runner/probe-grant.pub"
	socketPath   = "/run/script-runner/sandbox.sock"
	storeDir     = "/var/lib/script-runner"
	libsDir      = "/libs/ready"
	socketsDir   = "/run/script-runner"
	// plaetzeEnv nennt die Zahl der Plätze (JanuaPort/januaport#2321). Sie steht
	// fest in der Compose; ohne sie gilt ein Platz am socketPath.
	plaetzeEnv = "JNPT_SCRIPT_RUNNER_PLAETZE"
	// speicherEnv nennt den Speicher je Platz in MiB (JanuaPort/januaport#2378).
	// `compose` setzt ihn nur, wenn er von der Vorgabe abweicht.
	speicherEnv = "JNPT_SCRIPT_RUNNER_SPEICHER_JE_PLATZ"
	mcpAddr     = ":8090"
	healthAddr  = ":8091"
)

func main() {
	if len(os.Args) >= 2 && os.Args[1] == "apphost" {
		if len(os.Args) == 3 && os.Args[2] == "--help" {
			fmt.Println("apphost: Browser :8080, tls-ask-Relay :8081; Schlüssel /run/secrets/jnpt/runtime-key; JNPT_APPS_DOMAIN, JNPT_APPS_GATEWAY_URL (privater Listener), JNPT_GATEWAY_PUBLIC_URL (HTTPS-Anmeldung)")
			return
		}
		if len(os.Args) != 2 {
			fmt.Fprintln(os.Stderr, "Aufruf: script-runner apphost [--help]")
			os.Exit(2)
		}
		os.Exit(runApphost())
	}
	if len(os.Args) >= 2 && os.Args[1] == "compose" {
		os.Exit(runCompose(os.Args[2:], "/proc", os.Stdout, os.Stderr))
	}
	// Vor jeder weiteren Prüfung: Als Sandbox-Befehl der Compose ist es die erste Handlung.
	if len(os.Args) >= 2 && os.Args[1] == "sandbox" {
		os.Exit(runSandbox(os.Args[2:], defaultSandboxStart()))
	}
	if len(os.Args) >= 2 && os.Args[1] == "guard" {
		os.Exit(runSandbox(append([]string{"go"}, os.Args[2:]...), defaultSandboxStart()))
	}
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "Aufruf: script-runner mediator|guard|sandbox|fetcher|init-libs|apphost|compose")
		os.Exit(2)
	}
	switch os.Args[1] {
	case "mediator":
		os.Exit(runMediator())
	case "fetcher":
		os.Exit(runFetcher())
	case "init-libs":
		if err := runInit("/libs", socketsDir); err != nil {
			fmt.Fprintln(os.Stderr, "Bibliotheks- oder Socket-Ordner nicht vorbereitet")
			os.Exit(1)
		}
		return
	}
	fmt.Fprintln(os.Stderr, "unbekannter Unterbefehl")
	os.Exit(2)
}

func runApphost() int {
	// Check the materialized key before opening either listener.
	h, err := apphost.New(apphost.Config{Domain: os.Getenv("JNPT_APPS_DOMAIN"), GatewayURL: os.Getenv("JNPT_APPS_GATEWAY_URL"), LoginURL: os.Getenv("JNPT_GATEWAY_PUBLIC_URL"), Logger: logger()})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	browser := &http.Server{Addr: ":8080", Handler: h.Handler(), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second}
	relay := &http.Server{Addr: ":8081", Handler: h.RelayHandler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 35 * time.Second}
	browserListener, err := apphost.Listen(ctx, browser.Addr)
	if err != nil {
		fmt.Fprintln(os.Stderr, "apphost: Browser-Listener nicht verfügbar")
		return 1
	}
	defer func() { _ = browserListener.Close() }()
	relayListener, err := apphost.Listen(ctx, relay.Addr)
	if err != nil {
		fmt.Fprintln(os.Stderr, "apphost: Relay-Listener nicht verfügbar")
		return 1
	}
	defer func() { _ = relayListener.Close() }()
	errs := make(chan error, 2)
	go func() { errs <- browser.Serve(browserListener) }()
	go func() { errs <- relay.Serve(relayListener) }()
	code := 0
	select {
	case <-ctx.Done():
	case <-errs:
		fmt.Fprintln(os.Stderr, "apphost: Listener beendet")
		code = 1
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = browser.Shutdown(shutdown)
	_ = relay.Shutdown(shutdown)
	return code
}

// runInit bereitet vor den Sandboxen die Bibliotheks-Ordner vor und, mit
// Plätzen, je Platz den Ordner seines Sockets: vom vermittler beschreibbar, für
// die Sandbox nur zum Verbinden. Ohne Angabe (alte Compose) hat der Init keinen
// Socket-Mount und rührt ihn nicht an.
func runInit(libsRoot, socketsRoot string) error {
	plaetze, err := plaetzeFromEnv()
	if err != nil {
		return err
	}
	if err := initLibs(libsRoot); err != nil {
		return err
	}
	for n := 1; n <= plaetze; n++ {
		if err := ensureDir(filepath.Join(socketsRoot, "platz-"+strconv.Itoa(n)), 0o755); err != nil {
			return err
		}
	}
	return nil
}

func ensureDir(path string, mode os.FileMode) error {
	if err := os.MkdirAll(path, mode); err != nil {
		return err
	}
	return os.Chmod(path, mode)
}

// initLibs runs as 65532 on the full libs mount, before a subpath mount can
// resolve ready. It is idempotent and preserves existing prepared libraries.
func initLibs(root string) error {
	for _, dir := range []struct {
		name string
		mode os.FileMode
	}{{"ready", 0o755}, {"staging", 0o700}} {
		if err := ensureDir(filepath.Join(root, dir.name), dir.mode); err != nil {
			return err
		}
	}
	return nil
}

func logger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, nil))
}

func runMediator() int {
	log := logger()
	maxWallS, err := maxWallFromEnv()
	if err != nil {
		log.Error(err.Error())
		return 1
	}
	plaetze, err := plaetzeFromEnv()
	if err != nil {
		log.Error(err.Error())
		return 1
	}
	speicher, err := speicherJePlatzFromEnv()
	if err != nil {
		log.Error(err.Error())
		return 1
	}
	gateway := os.Getenv("JNPT_GATEWAY_URL")
	if gateway == "" {
		gateway = "http://jnpt:8484"
	}
	m, err := mediator.New(mediator.Config{
		SocketPath: socketPath, KeyDir: keyDir, StoreDir: storeDir, LibsDir: libsDir, LibsStagingDir: "/libs/staging", GatewayURL: gateway, Logger: log,
		MaxWallS: maxWallS, ProbeKeyPath: probeKeyPath, Plaetze: plaetze, SpeicherJePlatzMiB: speicher,
	})
	if err != nil {
		log.Error("Start gescheitert")
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	mcpSrv := &http.Server{Addr: mcpAddr, Handler: m.Handler(), ReadHeaderTimeout: 10 * time.Second}
	healthSrv := &http.Server{Addr: healthAddr, Handler: m.HealthHandler(), ReadHeaderTimeout: 5 * time.Second}
	errs := make(chan error, 3)
	go func() { errs <- m.Serve(ctx) }()
	go func() { errs <- mcpSrv.ListenAndServe() }()
	go func() { errs <- healthSrv.ListenAndServe() }()
	log.Info("vermittler bereit")
	select {
	case <-ctx.Done():
	case err := <-errs:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("Dienst beendet")
			return 1
		}
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = mcpSrv.Shutdown(shutdown)
	_ = healthSrv.Shutdown(shutdown)
	return 0
}

// storeMaxFromEnv liest die Grenze des Git-Stores in Bytes.
func storeMaxFromEnv() (int64, error) {
	value := os.Getenv("JNPT_SCRIPT_RUNNER_STORE_MAX_MB")
	if value == "" {
		return fetcher.DefaultStoreMaxBytes, nil
	}
	mb, err := strconv.ParseInt(value, 10, 64)
	if err != nil || mb < 64 || mb > 1<<20 {
		return 0, errors.New("JNPT_SCRIPT_RUNNER_STORE_MAX_MB nicht in 64..1048576")
	}
	return mb << 20, nil
}

func maxWallFromEnv() (int, error) {
	value := os.Getenv("JNPT_SCRIPT_RUNNER_MAX_WALL_S")
	if value == "" {
		return contract.MaxWallS, nil
	}
	seconds, err := strconv.Atoi(value)
	if err != nil || seconds < 1 || seconds > contract.MaxWallS {
		return 0, errors.New("JNPT_SCRIPT_RUNNER_MAX_WALL_S nicht in 1..86400")
	}
	return seconds, nil
}

// speicherJePlatzFromEnv: fehlt die Angabe, gilt die Vorgabe; sonst genau ein
// Wert der festen Liste.
func speicherJePlatzFromEnv() (int, error) {
	value, ok := os.LookupEnv(speicherEnv)
	if !ok {
		return contract.DefaultSpeicherMiB, nil
	}
	n, ok := contract.ParseSpeicher(value)
	if !ok {
		return 0, fmt.Errorf("%s ist nicht 512, 1024 oder 2048", speicherEnv)
	}
	return n, nil
}

// plaetzeFromEnv: fehlt die Angabe, 0 (ein Platz am alten Socket); sonst genau
// "1" bis contract.MaxPlaetze. Jeder andere Wert beendet den Dienst, nie wird geraten oder aus
// vorhandenen Ordnern abgeleitet.
func plaetzeFromEnv() (int, error) {
	value, ok := os.LookupEnv(plaetzeEnv)
	if !ok {
		return 0, nil
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 1 || n > contract.MaxPlaetze || strconv.Itoa(n) != value {
		return 0, fmt.Errorf("%s nicht in 1..%d", plaetzeEnv, contract.MaxPlaetze)
	}
	return n, nil
}

func runFetcher() int {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	log := logger()
	storeMax, err := storeMaxFromEnv()
	if err != nil {
		log.Error(err.Error())
		return 1
	}
	f := fetcher.New(fetcher.Config{StoreDir: storeDir, KeyPath: gitKeyPath, TmpDir: os.TempDir(), Logger: log, StoreMaxBytes: storeMax})
	if err := f.Run(ctx); err != nil {
		return 1
	}
	return 0
}
