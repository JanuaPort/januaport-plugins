// Desktop-Läufer, JanuaPort #1167. Windows/amd64, CGO disabled.
package main

import (
	"context"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/client"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/pipe"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/platform"
)

var version = "0.3.0"

const fehlerE1 = "Desktop-Läufer: Vorgang fehlgeschlagen (E1)."

// „beenden“ (Setup, Paket B): Läuft ein Skript, wird nichts beendet; das Setup wartet und fragt erneut.
const (
	meldungSkriptLaeuft = "Desktop-Läufer: Ein Skript läuft. Es wurde nichts beendet."
	codeSkriptLaeuft    = 3
)

var errSkriptLaeuft = errors.New("skript_laeuft")

// Nur explizit freigegebene Diagnosen dürfen auf stderr.
type serverMeldung string

func (m serverMeldung) Error() string { return string(m) }

func main() {
	attachConsole()
	if err := run(os.Args[1:], os.Stdout); err != nil {
		if errors.Is(err, errSkriptLaeuft) {
			fmt.Fprintln(os.Stderr, meldungSkriptLaeuft)
			os.Exit(codeSkriptLaeuft)
		}
		meldung := fehlerE1
		var m serverMeldung
		if errors.As(err, &m) {
			meldung = string(m)
		} else if runtime.GOOS == "linux" && len(os.Args) > 1 && os.Args[1] == "pair" {
			meldung += " unbekannter Fehler"
		}
		fmt.Fprintln(os.Stderr, meldung)
		os.Exit(1)
	}
}

// openState öffnet den Zustand des Windows-Läufers samt Rechteschutz der Umgebungen (#1780): Widerruf und
// Neukopplung lösen ihn vor dem Löschen, der Dauerbetrieb setzt ihn.
func openState(root string) (*client.State, error) {
	state, err := client.OpenState(root, platform.DPAPI{})
	if err != nil {
		return nil, err
	}
	state.Envs = platform.EnvSchutz{}
	return state, nil
}

func run(args []string, out io.Writer) error {
	if runtime.GOOS == "linux" {
		return runServer(args, out)
	}
	if len(args) == 0 {
		return client.ErrProtocol
	}
	root, err := platform.Root()
	if err != nil {
		return err
	}
	if args[0] == "status" && len(args) == 1 {
		_, err := os.Stat(filepath.Join(root, "credential"))
		fmt.Fprintf(out, "Desktop-Läufer: gekoppelt=%t installiert=%t\n", err == nil, platform.Installed())
		return nil
	}
	if args[0] == "uninstall" && len(args) == 1 {
		// Auch die Rechte der Umgebungen lösen (#1780): Nach der Deinstallation bleibt keine Sonderregel liegen.
		if err = errors.Join(platform.Uninstall(), client.SchutzAufheben(root, platform.EnvSchutz{})); err != nil {
			return err
		}
		fmt.Fprintln(out, "Desktop-Läufer: Autostart entfernt.")
		return nil
	}
	if args[0] == "beenden" && len(args) == 1 {
		laeuft, err := platform.Beenden()
		if err != nil {
			return err
		}
		if laeuft {
			return errSkriptLaeuft
		}
		fmt.Fprintln(out, "Desktop-Läufer: beendet.")
		return nil
	}
	if args[0] == "install" && len(args) == 1 {
		fallback, err := platform.Install()
		if err != nil {
			return err
		}
		if fallback {
			fmt.Fprintln(out, "Desktop-Läufer: Aufgabenplanung verweigert den Benutzerzugriff. Rückfall auf HKCU Run; keine automatische Wiederaufnahme nach Absturz.")
		} else {
			fmt.Fprintln(out, "Desktop-Läufer: Benutzeraufgabe eingerichtet.")
		}
		return nil
	}
	unlock, err := platform.Lock()
	if err != nil {
		return err
	}
	defer unlock()
	if err = platform.SecureRoot(root); err != nil {
		return err
	}
	state, err := openState(root)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	ctx, ende := context.WithCancel(ctx)
	defer ende()
	switch args[0] {
	case "pair":
		fs := flag.NewFlagSet("pair", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		address := fs.String("url", "", "")
		code := fs.String("code", "", "")
		ca := fs.String("ca", "", "")
		fingerprint := fs.String("fingerprint", "", "")
		if fs.Parse(args[1:]) != nil || fs.NArg() != 0 || (*ca != "" && *fingerprint != "") {
			return client.ErrProtocol
		}
		trust := client.Trust{URL: *address, Fingerprint: *fingerprint}
		if *ca != "" {
			trust.CA, err = os.ReadFile(*ca)
			if err != nil {
				return err
			}
		}
		api, err := client.NewAPI(trust, "", nil)
		if err != nil {
			return err
		}
		defer api.Close()
		reply, err := api.Pair(ctx, *code, version)
		if err != nil {
			return err
		}
		key, err := base64.StdEncoding.Strict().DecodeString(reply.AnlagePubkey)
		if err != nil {
			return err
		}
		// A successful re-pair starts a new trust domain, never mixing old state.
		if err = state.Revoke(); err != nil {
			return err
		}
		if err = platform.SecureRoot(root); err != nil {
			return err
		}
		state, err = openState(root)
		if err != nil {
			return err
		}
		if err = state.Save("credential", client.Credential{Trust: trust, DeviceID: reply.DeviceID, Token: reply.Token, ExpiresAt: reply.ExpiresAt, Pubkey: key}); err != nil {
			return err
		}
		fmt.Fprintln(out, "Desktop-Läufer: gekoppelt.")
		return nil
	case "run":
		if len(args) != 1 {
			return client.ErrProtocol
		}
		log := client.Logger{Root: root}
		var credential client.Credential
		err = state.Load("credential", &credential)
		// Ohne Kopplung wartet der Läufer auf eine Anmeldung mit Firmenkonto (#2136).
		if errors.Is(err, fs.ErrNotExist) || (err == nil && credential.Personal) {
			return persoenlich(ctx, ende, root, &log)
		}
		if err != nil {
			return err
		}
		engine := neueEngine(root)
		engine.State, engine.Credential, engine.Version, engine.Log = state, credential, version, &log
		api, err := client.NewAPI(credential.Trust, credential.Token, engine.Revoke)
		if err != nil {
			return err
		}
		defer api.Close()
		engine.API = api
		defer beendenLauschen(engine.Stilllegen, ende, &log)()
		closePanel := engine.StartPanel(ctx, func() (pipe.Acceptor, error) { return pipe.Listen() })
		defer closePanel()
		_ = log.Write(client.LogStarted, 1)
		err = engine.Run(ctx)
		if err == context.Canceled {
			return nil
		}
		return err
	default:
		return client.ErrProtocol
	}
}

// neueEngine verdrahtet die Windows-Adapter, für das gekoppelte Gerät und jede Sitzung gleich.
func neueEngine(root string) *client.Engine {
	engine := &client.Engine{Session: platform.Session, Spawn: platform.Spawn, ChildEnv: platform.WindowsEnv(),
		Capture: platform.CaptureScreenshot, LiesFenster: platform.LiesFenster, Temps: &client.RunTemps{Base: filepath.Join(root, "tmp"), Mkdir: platform.MkdirPrivate}}
	// Der Fensteraufbau geht nur hinaus, wenn der Kern den Schalter des Skripts jetzt als an meldet (#1919).
	engine.AufbauErlaubt = engine.OberflaecheErlaubt
	return engine
}

// persoenlich führt den Läufer ohne Kopplung: Er wartet, meldet sich an und läuft bis zum Ende der Sitzung.
func persoenlich(ctx context.Context, ende func(), root string, log *client.Logger) error {
	laeufer, err := client.NewPersoenlich(client.PersoenlichConfig{
		Oeffnen:  func() (*client.State, error) { return openState(root) },
		Behalten: platform.LockDatei,
		Vorgabe:  platform.AnlagenVorgabe,
		Konto: func() (string, error) {
			s, err := platform.Session()
			return s.Account, err
		},
		Bau:     func(*client.State, client.Credential) *client.Engine { return neueEngine(root) },
		Version: version,
		Log:     log,
	})
	if err != nil {
		return err
	}
	defer beendenLauschen(laeufer.Stilllegen, ende, log)()
	closePanel := laeufer.StartPanel(ctx, func() (pipe.Acceptor, error) { return pipe.Listen() })
	defer closePanel()
	_ = log.Write(client.LogStarted, 1)
	if err = laeufer.Run(ctx); errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}

// beendenLauschen lässt „beenden“ den Läufer erreichen. Scheitert das, läuft er weiter; das Setup meldet dann einen
// Fehler.
func beendenLauschen(stilllegen func() bool, ende func(), log *client.Logger) func() {
	stop, err := platform.LauscheBeenden(stilllegen, ende)
	if err != nil {
		_ = log.Write(client.LogPipeFault, 3)
		return func() {}
	}
	return stop
}
