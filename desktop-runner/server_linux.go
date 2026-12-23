//go:build linux

package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/client"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/platform"
	"golang.org/x/sys/unix"
)

type serverConfig struct {
	client.LocalLimits
	Mode       string `json:"mode"`
	DockerPath string `json:"docker_path"`
	StateDir   string `json:"state_dir"`
	LibsDir    string `json:"libs_dir"`
	SecretsDir string `json:"secrets_dir"`
}

// trustedFile verlangt, dass nur root oder der Läufer ersetzen kann, was der
// Kernel unter path öffnet (JanuaPort/januaport#1785): Jeder Eintrag von / bis zum
// Ziel, auch jeder Symlink und der Weg zu dessen Ziel, gehört root oder dem
// Läufer, Ordner und Datei sind für Gruppe und andere nicht schreibbar.
// Aufgelöst wird Glied für Glied statt mit filepath.EvalSymlinks: So zählen auch
// die Zwischenglieder einer Kette, und ".." meint den Ordner über dem Linkziel.
func trustedFile(path string) error {
	if !filepath.IsAbs(path) {
		wd, err := os.Getwd()
		if err != nil {
			return err
		}
		path = wd + "/" + path // filepath.Join kürzte ".." vor der Auflösung
	}
	if _, err := trustedEntry("/", true); err != nil {
		return err
	}
	dir, rest, links := "/", strings.Split(path, "/"), 0
	for len(rest) > 0 {
		name := rest[0]
		rest = rest[1:]
		switch name {
		case "", ".":
			continue
		case "..":
			dir = filepath.Dir(dir) // dir ist schon aufgelöst und geprüft
			continue
		}
		entry := filepath.Join(dir, name)
		mode, err := trustedEntry(entry, len(rest) > 0)
		if err != nil {
			return err
		}
		if mode&os.ModeSymlink == 0 {
			dir = entry
			continue
		}
		if links++; links > 40 {
			return syscall.ELOOP
		}
		target, err := os.Readlink(entry)
		if err != nil {
			return err
		}
		if filepath.IsAbs(target) {
			dir = "/"
		}
		rest = append(strings.Split(target, "/"), rest...)
	}
	return nil
}

// trustedEntry prüft einen Eintrag der Kette, ohne einem Symlink zu folgen. Ein
// Sticky-Ordner von root (wie /tmp) ist als Durchgang erlaubt: Dort ersetzt nur
// der Eigentümer seinen Eintrag, und den prüft der nächste Aufruf.
func trustedEntry(path string, durchgang bool) (os.FileMode, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return 0, err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || (st.Uid != 0 && int(st.Uid) != os.Geteuid()) {
		grund := "Eigentümer ist weder root noch der Läufer"
		if ok {
			grund += fmt.Sprintf(" (uid %d)", st.Uid)
		}
		return 0, pfadFehler(path, grund)
	}
	mode := info.Mode()
	sticky := durchgang && mode.IsDir() && mode&os.ModeSticky != 0 && st.Uid == 0
	// Die Rechtebits eines Symlinks gelten nicht, ihn schützt sein Ordner.
	if mode&os.ModeSymlink == 0 && mode.Perm()&0o022 != 0 && !sticky {
		return 0, pfadFehler(path, fmt.Sprintf("Schreibrecht für Gruppe oder andere (Rechte %04o)", mode.Perm()))
	}
	return mode, nil
}

// pfadFehler nennt dem Betreiber Eintrag und Grund; ein Pfad ist kein Geheimnis.
func pfadFehler(path, grund string) error {
	meldung := serverMeldung(fmt.Sprintf("Pfad %q ist nicht vertrauenswürdig: %s.", path, grund))
	return fmt.Errorf("%w (%w)", meldung, client.ErrProtocol)
}

func loadServerConfig(path string) (serverConfig, error) {
	c := serverConfig{LocalLimits: client.DefaultLimits()}
	if err := trustedFile(path); err != nil {
		return c, err
	}
	f, err := os.Open(path)
	if err != nil {
		return c, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, (16<<10)+1))
	var fields map[string]json.RawMessage
	if err != nil || len(raw) > 16<<10 || json.Unmarshal(raw, &fields) != nil {
		return c, client.ErrProtocol
	}
	for _, value := range fields {
		if string(value) == "null" {
			return c, client.ErrProtocol
		}
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&c) != nil || d.Decode(new(any)) != io.EOF || !c.Valid() || c.Mode != "container" || !filepath.IsAbs(c.DockerPath) || !filepath.IsAbs(c.StateDir) || c.StateDir == "/" || strings.ContainsAny(c.DockerPath, "\r\n") {
		return c, client.ErrProtocol
	}
	if err := trustedFile(c.DockerPath); err != nil {
		return c, err
	}
	c.StateDir = filepath.Clean(c.StateDir)
	if c.StateDir == "/" {
		return c, client.ErrProtocol
	}
	if c.SecretsDir != "" {
		c.SecretsDir = filepath.Clean(c.SecretsDir)
		if !filepath.IsAbs(c.SecretsDir) || pathsOverlap(c.StateDir, c.SecretsDir) {
			return c, client.ErrProtocol
		}
	}
	parent := filepath.Dir(c.StateDir)
	if c.LibsDir == "" {
		c.LibsDir = parent + "-libs"
	}
	c.LibsDir = filepath.Clean(c.LibsDir)
	if !client.ValidLibsDir(c.LibsDir) || parent == "/" || pathsOverlap(parent, c.LibsDir) || c.SecretsDir != "" && (c.SecretsDir == "/" || pathsOverlap(c.SecretsDir, c.LibsDir)) {
		return c, client.ErrProtocol
	}
	return c, nil
}
func pathsOverlap(a, b string) bool {
	return a == b || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/")
}

// Nur nach fehlgeschlagener Laufzeitprüfung. Weder Prozessausgabe noch
// Umgebungswerte übernehmen, auch Socket-URLs können Zugangsdaten enthalten.
func laufzeitFehler() error {
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		if info, err := os.Stat(dir); err != nil || !info.IsDir() || unix.Access(dir, unix.W_OK|unix.X_OK) != nil {
			return serverMeldung("Laufzeitordner nicht beschreibbar (XDG_RUNTIME_DIR).")
		}
	}
	for _, key := range []string{"CONTAINER_HOST", "DOCKER_HOST"} {
		path, ok := strings.CutPrefix(os.Getenv(key), "unix://")
		if ok && filepath.IsAbs(path) {
			if info, err := os.Stat(path); err != nil || info.Mode()&os.ModeSocket == 0 || unix.Access(path, unix.W_OK) != nil {
				return serverMeldung("Laufzeit-Socket nicht erreichbar (" + key + ").")
			}
		}
	}
	return serverMeldung("Container-Laufzeit nicht verfügbar oder Version nicht unterstützt.")
}

func runServer(args []string, out io.Writer) error {
	if len(args) > 0 && args[0] == "--version" {
		if len(args) != 1 {
			return client.ErrProtocol
		}
		_, err := fmt.Fprintln(out, version)
		return err
	}
	if len(args) == 0 || os.Geteuid() == 0 || os.Geteuid() == 65532 {
		return client.ErrProtocol
	}
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	path := fs.String("config", "/etc/jnpt-runner/runner.json", "")
	address := fs.String("url", "", "")
	ca := fs.String("ca", "", "")
	fingerprint := fs.String("fingerprint", "", "")
	options := args[1:]
	if args[0] == "image" {
		if len(args) < 5 || args[1] != "laden" || args[3] != "--basis" {
			return client.ErrProtocol
		}
		options = args[5:]
	}
	if fs.Parse(options) != nil || fs.NArg() != 0 || (*ca != "" && *fingerprint != "") {
		return client.ErrProtocol
	}
	cfg, err := loadServerConfig(*path)
	if err != nil {
		return err
	}
	// Dedicated daemon per runner: recovery removes all ai.januaport.run labels.
	parent := filepath.Dir(cfg.StateDir)
	if err = platform.SecureRoot(parent); err != nil {
		if abs, e := filepath.Abs(*path); e == nil && filepath.Dir(abs) == parent {
			return serverMeldung(fmt.Sprintf("Konfiguration %q liegt im Elternordner des Zustands %q, dort sind nur eigene Dateien mit 0600 und eigene Ordner mit 0700 erlaubt.", *path, cfg.StateDir))
		}
		return err
	}
	unlock, err := platform.LockFile(filepath.Join(parent, "runner.lock"))
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return serverMeldung("Zustand gesperrt: Ein anderer Läufer ist aktiv.")
	}
	if err != nil {
		return err
	}
	defer unlock()
	cipher, err := platform.NewFileIntegrity(cfg.StateDir)
	if err != nil {
		return err
	}
	state, err := client.OpenState(cfg.StateDir, cipher)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	executor := &client.DockerExecutor{CLI: client.ExecDocker{Path: cfg.DockerPath}, SecretsDir: cfg.SecretsDir, LibsDir: cfg.LibsDir}
	if args[0] == "image" {
		geladen, err := executor.LoadBasis(ctx, cfg.StateDir, args[2], args[4])
		if err != nil {
			return serverMeldung("Basis-Image konnte nicht geprüft oder geladen werden.")
		}
		if geladen {
			_, err = fmt.Fprintln(out, "Basis-Image geladen und geprüft.")
		} else {
			_, err = fmt.Fprintln(out, "Basis bereits vorhanden und geprüft, Archiv nicht geladen.")
		}
		return err
	}
	if args[0] == "prune-libs" {
		return executor.PruneLibs()
	}
	runtime, err := executor.Runtime(ctx)
	if err != nil {
		return laufzeitFehler()
	}
	switch args[0] {
	case "pair":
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
		if err = api.Server(runtime); err != nil {
			return err
		}
		// Pairing codes are read once from stdin, never persisted or placed in argv.
		code, err := io.ReadAll(io.LimitReader(os.Stdin, 128))
		if err != nil {
			return err
		}
		reply, err := api.Pair(ctx, strings.TrimSpace(string(code)), version)
		if err != nil {
			return kopplungsfehler(err, trust.URL)
		}
		key, err := base64.StdEncoding.Strict().DecodeString(reply.AnlagePubkey)
		if err != nil {
			return err
		}
		if err = executor.Recover(ctx); err != nil {
			return err
		}
		if err = errors.Join(state.Revoke(), executor.PruneLibs()); err != nil {
			return err
		}
		cipher, err = platform.NewFileIntegrity(cfg.StateDir)
		if err != nil {
			return err
		}
		state, err = client.OpenState(cfg.StateDir, cipher)
		if err != nil {
			return err
		}
		if err = state.Save("credential", client.Credential{Trust: trust, DeviceID: reply.DeviceID, Token: reply.Token, ExpiresAt: reply.ExpiresAt, Pubkey: key}); err != nil {
			return err
		}
		fmt.Fprintln(out, "Server-Läufer: gekoppelt.")
		return nil
	case "run":
		var credential client.Credential
		if err = state.Load("credential", &credential); err != nil {
			return err
		}
		engine := &client.Engine{State: state, Credential: credential, Version: version, Container: executor}
		api, err := client.NewAPI(credential.Trust, credential.Token, engine.Revoke)
		if err != nil {
			return err
		}
		defer api.Close()
		if err = api.Server(runtime); err != nil {
			return err
		}
		api.ServerHeartbeat(cfg.LocalLimits, executor, cfg.StateDir)
		engine.API = api
		err = engine.Run(ctx)
		if err == context.Canceled {
			return nil
		}
		return err
	case "status":
		_, err := os.Stat(filepath.Join(cfg.StateDir, "credential"))
		fmt.Fprintf(out, "Server-Läufer: gekoppelt=%t container_runtime=%s\n", err == nil, runtime)
		return nil
	}
	return client.ErrProtocol
}
