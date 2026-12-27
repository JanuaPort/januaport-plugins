package client

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/januaport/januaport-plugins/laufkern"
	"github.com/januaport/januaport-plugins/laufkern/frame"
)

const (
	serverLegacy   = 6
	ServerContract = 7
)

func serverContract(v int) bool { return v == serverLegacy || v == ServerContract }

type Sandbox struct {
	Image  string `json:"image"`
	Config string `json:"config,omitempty"`
}

// Nur der Kern ordnet einem Index die attestierte Config zu.
func (s Sandbox) configDigest(contract int) string {
	if contract < 7 {
		return ""
	}
	return s.Config
}

var sandboxDigest = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)

type LocalLimits struct {
	CPU    int   `json:"cpu_millis"`
	Memory int64 `json:"memory_bytes"`
	Wall   int   `json:"wall_s"`
	Disk   int64 `json:"platte_bytes"`
	Output int   `json:"output_bytes"`
}

func DefaultLimits() LocalLimits { return LocalLimits{1000, 256 << 20, 300, 64 << 20, 1 << 20} }
func (l LocalLimits) Valid() bool {
	return l.CPU >= 10 && l.CPU <= 16000 &&
		l.Memory >= 32<<20 && l.Memory <= 32<<30 &&
		l.Wall >= 1 && l.Wall <= 21600 &&
		l.Disk >= 1<<20 && l.Disk <= 8<<30 &&
		l.Output >= 1 && l.Output <= 8<<20
}

// Vor dem ersten Heartbeat setzen. Dieselben Werte gelten am Executor.
func (a *API) ServerLimits(l LocalLimits, probe func(context.Context) (string, error)) {
	a.limits = l
	a.runtimeProbe = nil
	if probe != nil {
		a.runtimeProbe = func(ctx context.Context, _ bool) (string, *plattenstand, error) {
			mode, err := probe(ctx)
			return mode, nil, err
		}
	}
}

func validPinForm(contract int, p Pin) bool {
	switch contract {
	case 2:
		return validContainerPin(p)
	case serverLegacy, ServerContract:
		if p.Setups != nil {
			return false
		}
		if p.Sandbox == nil {
			return validContainerPin(p)
		}
		return p.Container == nil && safePath(p.Path) && sandboxDigest.MatchString(p.Sandbox.Image)
	default:
		return p.Sandbox == nil && p.Container == nil && safePath(p.Path)
	}
}
func (a *API) validJobForm(j Job) bool {
	if serverContract(a.Contract()) && j.Path == "" {
		return j.Algo == "sha256" && secretNamesValid(j.AllowedSecretNames)
	}
	return safePath(j.Path) && j.AllowedSecretNames == nil
}

// Keine Referenz auf Engine, Dateisystem oder CLI. Die Methode bindet die
// Kernadresse und das Gerätecredential außerhalb der Laufkern-Schnittstelle.
type sandboxTools struct {
	objekt   *objektDienst
	opener   *streamOpener
	report   *laufkern.StreamReport
	mcp      func(context.Context, string, int64, string, json.RawMessage) (json.RawMessage, error)
	token    string
	declared []string
	id       int64
	gateway  atomic.Pointer[string] // Call kann bei Abbruch länger als der Lauf leben.
}

var errGatewayRPC = fmt.Errorf("%w: JSON-RPC-Fehler", ErrProtocol)

func gatewayReason(name string) string {
	if laufkern.ValidToolName(name) {
		return "Werkzeug " + name + ": Fehler vom Gateway"
	}
	return "Werkzeug: Fehler vom Gateway"
}

func (w *sandboxTools) denial(name string) string {
	const denied = "Werkzeug nicht freigegeben"
	switch {
	case w.token == "":
		return "Werkzeugaufruf ohne Lauf-Token"
	case !laufkern.ValidToolName(name):
		return denied
	case name == laufkern.ETLScope || !slices.Contains(w.declared, name):
		return denied + ": " + name
	}
	return ""
}

func (w *sandboxTools) Call(ctx context.Context, name string, args json.RawMessage) (json.RawMessage, error) {
	if w.denial(name) != "" {
		return nil, ErrProtocol
	}
	// Nur die Objektform prüfen. Die Werte gehen ausschließlich an MCP.
	var obj map[string]json.RawMessage
	if json.Unmarshal(args, &obj) != nil || obj == nil {
		return nil, ErrProtocol
	}
	w.id++
	result, err := w.mcp(ctx, w.token, w.id, name, args)
	var status struct {
		IsError bool `json:"isError"`
	}
	if err == errGatewayRPC || (err == nil && json.Unmarshal(result, &status) == nil && status.IsError) {
		reason := gatewayReason(name)
		w.gateway.CompareAndSwap(nil, &reason)
	}
	return result, err
}

var errMissingLock = errors.New("requirements.lock und Wheels fehlen")
var errSandboxSize = errors.New("Skriptordner zu groß: höchstens 1000 Dateien und zusammen 4 MiB, ohne Bibliotheken")
var errPackageTools = fmt.Errorf("%w: Werkzeugliste weicht ab", ErrManifest)

type sandboxPackage struct {
	frame.Job
	wheels map[string][]byte
}

func sandboxJob(raw []byte, p Pin, input json.RawMessage) (sandboxPackage, int, error) {
	d, err := openDelivery(raw, p)
	if err != nil {
		return sandboxPackage{}, 0, err
	}
	files, pm, wheels := d.files, d.manifest, d.libs
	if strings.HasPrefix(pm.Entry, "wheels/") {
		return sandboxPackage{}, 0, ErrManifest
	}
	// Lock und Wheels gehen nur in die Bibliotheksvorbereitung, nie in den Job.
	maps.DeleteFunc(files, func(name string, _ []byte) bool { return isLibsFile(name) })
	if pm.Requirements != "" && len(wheels) == 0 {
		return sandboxPackage{}, 0, errMissingLock
	}
	// Die Sandbox nimmt Python aus dem Image. Die ZIP für Windows allein läge
	// über der Grenze und schlösse einen Ordner für beide Plattformen aus.
	if strings.HasSuffix(pm.Python, ".zip") {
		delete(files, pm.Python)
	}
	if len(files) > 1000 {
		return sandboxPackage{}, 0, errSandboxSize
	}
	job := frame.Job{Type: frame.TypeJob, Entry: pm.Entry, Input: input}
	total := 0
	for _, path := range slices.Sorted(maps.Keys(files)) {
		total += len(files[path])
		if total > 4<<20 {
			return sandboxPackage{}, 0, errSandboxSize
		}
		job.Files = append(job.Files, frame.File{Path: path, DataB64: base64.StdEncoding.EncodeToString(files[path])})
	}

	return sandboxPackage{job, wheels}, pm.Timeout, nil
}

func (e *Engine) executeSandbox(ctx context.Context, r Result, p Pin, input json.RawMessage, wall, calls int, deadline time.Time) Result {
	if !e.runMu.TryLock() {
		return finish(r, "interrupted", "")
	}
	defer e.runMu.Unlock()
	d, ok := e.Container.(*DockerExecutor)
	if !ok || d.blocked.Load() || !serverContract(e.API.Contract()) || !e.API.limits.Valid() {
		return refused(r, ErrRuntime)
	}
	if p.Sandbox == nil || !validPinForm(e.API.Contract(), p) || p.Commit != r.Commit {
		return finish(r, "refused", "state")
	}
	runtime, err := d.detectRuntime(ctx)
	if err != nil || runtime.mode != "rootless" {
		r = refused(r, ErrRuntime)
		r.Log = "Sandbox-Skripte benötigen rootless Docker oder Podman."
		return r
	}
	raw, err := e.API.Package(ctx, p)
	if err != nil {
		return refused(r, ErrRuntime)
	}
	pkg, timeout, err := sandboxJob(raw, p, input)
	if err != nil {
		logManifest("Sandbox-Paket")
		r = finish(r, "refused", "state")
		switch err {
		case errMissingLock, errSandboxSize:
			r.Log = err.Error()
		case errPackageTools:
			r.Log = "Werkzeugliste im Paket weicht vom Manifest-Pin ab"
		}
		return r
	}
	job := pkg.Job
	var mount wheelMount
	if len(pkg.wheels) > 0 {
		var releaseLibs func()
		err = e.State.Use(func() error {
			var buildErr error
			mount, releaseLibs, buildErr = d.prepareWheels(ctx, e.State.cipher, pkg.wheels)
			return buildErr
		})
		if err != nil {
			logManifest("Wheels")
			r = finish(r, "refused", "state")
			r.Log = err.Error()
			return r
		}
		defer func() {
			releaseLibs()
			// Ein Widerruf auf dem Startweg kann noch während der Leihe eintreffen.
			if e.State.Use(func() error { return nil }) == ErrRevoked {
				if cache, ok := e.Container.(interface{ PruneLibs() error }); ok {
					_ = cache.PruneLibs()
				}
			}
		}()
		if !d.libsMountOK() {
			r = refused(r, ErrRuntime)
			r.Log = "libs_dir muss mit nosuid,nodev eingehängt sein (Runbook Abschnitt Bibliotheken)"
			return r
		}
		job.Libs = mount.hash
	}
	if len(encode(job)) > frame.MaxJobFrame {
		return finish(r, "refused", "state")
	}
	l := e.API.limits
	l.Wall = min(l.Wall, timeout)
	if wall > 0 {
		l.Wall = min(l.Wall, wall)
	}
	image, err := d.prepareImage(ctx, sandboxRepository+"@"+p.Sandbox.Image, runtime.podman)
	// prepareImage hat den Index bereits in den RepoDigests gefunden. Podman nennt
	// als ID nie den Index; ohne signierte Config gibt es nichts Weiteres zu
	// vergleichen (#2251).
	config := p.Sandbox.configDigest(e.API.Contract())
	if err == nil && config != "" && image.id != p.Sandbox.Image && image.id != config {
		err = ErrHash
	}
	if err != nil {
		return preparationFailure(r, err)
	}
	defer func() { e.noteImageUse(image.id, time.Now()) }()
	if err = e.recheckStart(ctx, r, p, deadline); err != nil {
		return refused(r, err)
	}
	tools := &sandboxTools{declared: p.DeclaredTools, mcp: e.API.MCP}
	if r.JobID != "" || len(p.DeclaredTools) > 0 {
		start, err := e.API.Start(ctx, r)
		if err != nil {
			return refused(r, ErrRuntime)
		}
		tools.token = start.RunToken
		if e.API.Contract() == ServerContract && slices.Contains(p.DeclaredTools, "etl_objekt_url") {
			tools.objekt = &objektDienst{api: e.API, token: start.RunToken, bucket: bucketClient, idle: 30 * time.Second}
			defer func() {
				if tools.objekt.widerrufen && e.API.onRevoke != nil {
					_ = e.API.onRevoke()
				}
			}()
		}
		if e.API.Contract() == ServerContract && slices.Contains(p.DeclaredTools, laufkern.ETLScope) {
			tools.opener = &streamOpener{api: e.API, token: start.RunToken}
		}
		expiry, _ := time.Parse(time.RFC3339, start.ExpiresAt)
		var stop context.CancelFunc
		ctx, stop = context.WithDeadline(ctx, expiry)
		defer stop()
	}
	if err = e.State.Mark(r, "started"); err != nil {
		return finish(r, "interrupted", "")
	}
	ctx, release := e.activeContainer(ctx, r)
	defer release()
	ctx, cancel := context.WithTimeout(ctx, time.Duration(l.Wall)*time.Second)
	defer cancel()
	if tools.objekt != nil {
		tools.objekt.cancel = cancel
	}
	res := d.runSandbox(ctx, e.State, r.Key(), image.id, job, mount, l, min(calls, 10000), tools, runtime.podman)
	switch {
	case ctx.Err() == context.DeadlineExceeded || res.End == "timeout":
		res.End, res.Detail = "limit", "wall"
	case ctx.Err() != nil:
		res.End, res.Detail = "interrupted", ""
	case res.End == "error":
		res.Detail = ""
	}
	r = finish(r, res.End, res.Detail)
	r.Stream = tools.report
	r.Log = res.Log
	// JSON-Escapes können das 80-KiB-Limit auch bei 64 KiB Log überschreiten.
	for len(encode(r)) > 80<<10 && len(r.Log) > 0 {
		n := len(r.Log) * 3 / 4
		for n > 0 && !utf8.RuneStart(r.Log[n]) {
			n--
		}
		r.Log = r.Log[:n]
	}
	return r
}
