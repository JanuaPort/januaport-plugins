package mediator

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/januaport/januaport-plugins/script-runner/internal/contract"
	"github.com/januaport/januaport-plugins/script-runner/internal/frame"
	"github.com/januaport/januaport-plugins/script-runner/internal/gitref"
	"github.com/januaport/januaport-plugins/script-runner/internal/guard"
	"github.com/januaport/januaport-plugins/script-runner/internal/runlog"
	"github.com/januaport/januaport-plugins/script-runner/internal/store"
)

// callTool ist tools/call (Vertrag §3, §4). Fachliches steht immer im
// Ergebnis; ein JSON-RPC-Fehler bei fehlenden oder falsch geformten Lauf-Headern.
func (m *Mediator) callTool(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	var header http.Header
	if req.Extra != nil {
		header = req.Extra.Header
	}
	rh, err := contract.ParseRunHeaders(header)
	if err != nil {
		return nil, err
	}
	start := time.Now()
	var r contract.Run
	var out []byte
	var isolation string
	// probe_ ist nie ein Pin (#1839): eigener Zweig vor findPin.
	isProbe := gitref.HasProbePrefix(req.Params.Name)
	if isProbe {
		isolation = m.currentIsolation()
		r, out = m.callProbe(ctx, req.Params.Name, req.Params.Arguments, rh, header)
	} else {
		r, out, isolation = m.callPinned(ctx, req, rh)
	}
	if r.Isolation == "" {
		r.Isolation = isolation
	}
	attrs := []any{"end", r.End, "detail", r.Detail, "duration_ms", time.Since(start).Milliseconds(),
		"bytes_out", r.BytesOut, "tool_calls", r.ToolCalls}
	if r.Stream != nil {
		// Nur Status und Zähler des Stroms, nie ein Inhalt (inhaltsblind).
		attrs = append(attrs, "stream", r.Stream.Status, "stream_bytes", r.Stream.Bytes, "stream_zeilen", r.Stream.Zeilen)
	}
	if isProbe {
		attrs = append(attrs, "probe", true)
	}
	m.log.Info("run", attrs...)
	return contract.Result(r, out), nil
}

// callPinned ist der Lauf eines Pins aus m.pins; es liefert auch die Isolation.
func (m *Mediator) callPinned(ctx context.Context, req *mcp.CallToolRequest, rh contract.RunHeaders) (contract.Run, []byte, string) {
	p, isolation, found := m.findPin(req.Params.Name)
	switch {
	case !found:
		return contract.Run{End: contract.EndRefused, Detail: contract.DetailPin}, nil, isolation
	case rh.PinCommit != p.pin.Commit:
		return contract.Run{End: contract.EndRefused, Detail: contract.DetailCommit}, nil, isolation
	case p.state != contract.StateReady || isolation == contract.IsolationInvalid:
		return contract.Run{End: contract.EndRefused, Detail: contract.DetailState}, nil, isolation
	case len(req.Params.Arguments) > contract.MaxInputBytes:
		return contract.Run{End: contract.EndRefused, Detail: contract.DetailInput}, nil, isolation
	}
	r, out := m.run(ctx, p, req.Params.Arguments, rh.RunToken, rh.Limits)
	return r, out, isolation
}

// run führt einen Lauf auf einer frischen Instanz aus. Ende und Dauer misst
// der vermittler selbst (M2); die Angaben des Wächters zählen nur für
// ok/error innerhalb der Wandzeit.
func (m *Mediator) run(ctx context.Context, p pinState, input json.RawMessage, runToken string, limits contract.RunLimits) (contract.Run, []byte) {
	// Der Zustand aus tools/list darf eine inzwischen widerrufene Freigabe
	// nicht ausführbar halten (L3); die Zweigprüfung selbst macht der abholer.
	if m.pinApproval(p).state != contract.StateReady {
		m.forget(p.pin)
		return contract.Run{End: contract.EndRefused, Detail: contract.DetailState}, nil
	}
	// Die Senke rechnet vor jeder Übergabe nach (R6, M5).
	tree, err := m.loadTree(ctx, p)
	if err != nil {
		m.forget(p.pin)
		return contract.Run{End: contract.EndRefused, Detail: contract.DetailState}, nil
	}
	// Mit Bibliotheken: das Lock im Baum ist das geprüfte und libs/<hash> ist
	// fertig; sonst gibt es keinen Lauf (refused/state, nie still neu bauen).
	if !m.libsReady(p, tree) {
		m.forget(p.pin)
		return contract.Run{End: contract.EndRefused, Detail: contract.DetailState}, nil
	}
	if p.libs != "" {
		// Leihe auf libs/<hash> für die Dauer des Laufs: Aufräumen und Reset
		// warten darauf (SEC R4). Ohne Leihe startet der Lauf nicht.
		release, ok := m.libs.Acquire(p.libs)
		if !ok {
			m.forget(p.pin)
			return contract.Run{End: contract.EndRefused, Detail: contract.DetailState}, nil
		}
		defer release()
	}
	sc, ok := m.sb.acquire(ctx.Done(), m.cfg.BusyWait)
	if !ok {
		return contract.Run{End: contract.EndBusy}, nil
	}
	if len(input) == 0 || string(input) == "null" {
		input = json.RawMessage(`{}`)
	}
	a := sc.attach()
	defer sc.detach(a)
	r := &runner{
		m: m, sc: sc, a: a, pin: p, tree: tree,
		run:     contract.Run{Isolation: sc.isolation},
		gw:      &gatewayClient{url: m.cfg.GatewayURL + "/mcp", token: runToken},
		limits:  limits,
		etlDone: make(chan error, 1),
	}
	// Die Fassung gilt ab Laufbeginn; ein späterer Wechsel der Kern-Version
	// ändert diesen Lauf nicht.
	r.etl.enabled = m.contractVersion() == contract.Version
	defer r.gw.close()
	defer r.etl.shutdown()
	// acquire kann warten: direkt vor der Übergabe die Freigabe erneut lesen.
	if m.pinApproval(p).state != contract.StateReady {
		m.forget(p.pin)
		return contract.Run{End: contract.EndRefused, Detail: contract.DetailState}, nil
	}
	if err := frame.Write(sc.c, frame.Job{Type: frame.TypeJob, Files: jobFiles(tree), Entry: p.manifest.Entry, Input: input, Libs: p.libs}); err != nil {
		return contract.Run{End: contract.EndLimit, Detail: contract.DetailSandboxLost, Isolation: sc.isolation}, nil
	}
	// Der Metadaten-Ersatzwert ohne Manifest-Vorschlag ist keine Laufgrenze.
	// Ohne Header liefert ParseRunHeaders weiterhin contract.DefaultWallS.
	wall := min(limits.WallS, m.cfg.MaxWallS)
	if p.manifest.HasTimeout {
		wall = min(wall, p.manifest.TimeoutS)
	}
	return r.loop(ctx, m.cfg.NewWallTimer(time.Duration(wall)*time.Second))
}

func jobFiles(t store.Tree) []frame.File {
	files := make([]frame.File, 0, len(t.Files))
	for _, f := range t.Files {
		files = append(files, frame.File{Path: f.Path, DataB64: base64.StdEncoding.EncodeToString(f.Data)})
	}
	return files
}

type runner struct {
	m      *Mediator
	sc     *sbConn
	a      *attachment
	pin    pinState
	tree   store.Tree
	run    contract.Run
	out    []byte
	log    runlog.Buffer
	gw     *gatewayClient
	limits contract.RunLimits

	// ETL-Rohstrom (Fassung 3): Der Strom gehört dem Lauf; etlDone meldet das
	// Ende eines etl_next, das in einem eigenen Lauf antwortet.
	etl     etlSession
	etlDone chan error
}

func (r *runner) end(end, detail string) (contract.Run, []byte) {
	r.run.End, r.run.Detail = end, detail
	// Das Ende des Skripts (ok, error) lässt einen offenen Strom als verlassen
	// gelten; jedes andere Ende (Wandzeit, Sandbox, Grenze, Kontext) bricht ihn ab.
	r.run.Stream = r.etl.report(end == contract.EndOK || end == contract.EndError)
	r.etl.shutdown()
	r.run.Log = r.log.String() // every end after job: never pass this to slog
	if end != contract.EndOK {
		return r.run, nil
	}
	r.run.BytesOut = len(r.out)
	return r.run, r.out
}

func (r *runner) loop(ctx context.Context, wall *time.Timer) (contract.Run, []byte) {
	defer wall.Stop()
	for {
		select {
		case f := <-r.a.frames:
			if res, out, done := r.handle(ctx, f, wall); done {
				return res, out
			}
		case err := <-r.etlDone:
			r.etl.pending = false
			if err != nil {
				return r.end(contract.EndLimit, contract.DetailSandboxLost)
			}
		case <-wall.C:
			return r.end(contract.EndTimeout, "")
		case <-r.sc.lost:
			return r.end(contract.EndLimit, contract.DetailSandboxLost)
		case <-ctx.Done():
			return r.end(contract.EndInternal, "")
		}
	}
}

// handle verarbeitet einen Rahmen; done heißt: der Lauf ist zu Ende.
func (r *runner) handle(ctx context.Context, f inFrame, wall *time.Timer) (contract.Run, []byte, bool) {
	if f.err != nil {
		if errors.Is(f.err, frame.ErrTooLarge) {
			res, out := r.end(contract.EndLimit, contract.DetailFrame)
			return res, out, true
		}
		res, out := r.end(contract.EndLimit, contract.DetailSandboxLost)
		return res, out, true
	}
	typ, err := frame.TypeOf(f.payload)
	if err != nil {
		return contract.Run{}, nil, false
	}
	switch typ {
	case frame.TypeLog:
		if !r.log.Truncated() {
			var msg frame.Log
			if json.Unmarshal(f.payload, &msg) == nil {
				r.log.Collect(msg.Data) // defense against an untrusted guard, M4
			}
		}
	case frame.TypeOutput:
		var o frame.Output
		if json.Unmarshal(f.payload, &o) != nil {
			return contract.Run{}, nil, false
		}
		r.out = append(r.out, o.Data...)
		if len(r.out) > r.limits.OutputBytes {
			res, out := r.end(contract.EndLimit, contract.DetailOutput)
			return res, out, true
		}
	case frame.TypeToolCall:
		if r.run.ToolCalls >= r.limits.ToolCalls {
			res, out := r.end(contract.EndLimit, contract.DetailToolCalls)
			return res, out, true
		}
		r.run.ToolCalls++
		if res, out, done := r.toolCall(ctx, f.payload, wall); done {
			return res, out, true
		}
	case frame.TypeETLOpen:
		// Kein Werkzeugaufruf: zählt nicht in tool_calls.
		r.etlOpen(ctx, f.payload)
	case frame.TypeETLNext:
		if r.etlNext(f.payload) {
			res, out := r.end(contract.EndLimit, contract.DetailSandboxLost)
			return res, out, true
		}
	case frame.TypeExited:
		var ex frame.Exited
		if json.Unmarshal(f.payload, &ex) != nil {
			res, out := r.end(contract.EndLimit, contract.DetailSandboxLost)
			return res, out, true
		}
		res, out := r.exited(ex)
		return res, out, true
	}
	return contract.Run{}, nil, false
}

// toolCall prüft die Manifest-Liste (M1, zweite Linie) und ruft sonst das
// Gateway mit dem Lauf-Token (Weg B). Die Wandzeit läuft weiter.
func (r *runner) toolCall(ctx context.Context, payload []byte, wall *time.Timer) (contract.Run, []byte, bool) {
	var tc frame.ToolCall
	if json.Unmarshal(payload, &tc) != nil {
		return contract.Run{}, nil, false
	}
	var result json.RawMessage
	if tc.Name == etlScope {
		// Strom-Recht, nie ein Werkzeug (E2 im Kern): kein Weg B für diesen Namen.
		result = errorResult("etl_stream ist ein Strom, kein Werkzeug.")
	} else if !slices.Contains(r.pin.manifest.Tools, tc.Name) {
		result = errorResult("Werkzeug nicht im Manifest deklariert.")
	} else {
		callCtx, cancel := context.WithCancel(ctx)
		done := make(chan json.RawMessage, 1)
		go func() { done <- r.gw.call(callCtx, tc.Name, tc.Arguments) }()
		select {
		case result = <-done:
			cancel()
		case <-wall.C:
			cancel()
			res, out := r.end(contract.EndTimeout, "")
			return res, out, true
		case <-r.sc.lost:
			cancel()
			res, out := r.end(contract.EndLimit, contract.DetailSandboxLost)
			return res, out, true
		}
	}
	if !toolResultFits(result) {
		result = errorResult(toolResultTooLarge)
	}
	if err := frame.Write(r.sc.c, frame.ToolResult{Type: frame.TypeToolResult, ID: tc.ID, Result: result}); err != nil {
		res, out := r.end(contract.EndLimit, contract.DetailSandboxLost)
		return res, out, true
	}
	return contract.Run{}, nil, false
}

// toolResultEnvelope reserviert Platz für den Umschlag des tool_result-Rahmens
// (type, id, Feldnamen; gemessen unter 100 Byte, wie MaxFromSandbox großzügig
// auf 4 KiB gerundet).
const toolResultEnvelope = 4 << 10

// maxToolResultBytes ist das größte Werkzeugergebnis, das noch in einen Rahmen
// passt, den der Wächter liest (guard.MaxJobFrame). Alles darüber ließe den
// Wächter den Strom abbrechen und kostete die Instanz (limit/sandbox_lost).
const maxToolResultBytes = guard.MaxJobFrame - toolResultEnvelope

// toolResultTooLarge ist fest und enthält nichts aus dem Ergebnis.
const toolResultTooLarge = "Werkzeugergebnis zu groß (Grenze 8 MiB)."

func toolResultFits(result json.RawMessage) bool {
	return len(result) <= maxToolResultBytes
}

// exited ordnet das Ende des Skripts einer Klasse zu. Ein SIGKILL, den der
// vermittler nicht ausgelöst hat, kommt vom OOM-Killer.
func (r *runner) exited(ex frame.Exited) (contract.Run, []byte) {
	switch {
	case ex.Signal == 9:
		return r.end(contract.EndLimit, contract.DetailMemory)
	case ex.Signal == 0 && ex.Code == 0:
		return r.end(contract.EndOK, "")
	case ex.ErrorType != "":
		r.run.ErrorType = contract.SanitizeErrorType(ex.ErrorType)
		r.run.ErrorAt = r.errorAt(ex.ErrorAt)
		return r.end(contract.EndError, contract.DetailException)
	}
	return r.end(contract.EndError, contract.DetailExit)
}

// errorAt lässt nur `<datei im Pin>:<zeile>` durch und setzt den Pin-Pfad
// davor; alles andere fällt weg (Vertrag §4, M6).
func (r *runner) errorAt(at string) string {
	i := strings.LastIndexByte(at, ':')
	if i <= 0 {
		return ""
	}
	rel, line := at[:i], at[i+1:]
	if n, err := strconv.Atoi(line); err != nil || n < 1 || len(line) > 9 || r.tree.File(rel) == nil {
		return ""
	}
	return r.pin.pin.Path + "/" + rel + ":" + line
}

func errorResult(text string) json.RawMessage {
	b, _ := json.Marshal(&mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: text}}})
	return b
}

// gatewayClient ist Weg B: eine MCP-Sitzung je Lauf mit dem Lauf-Token.
type gatewayClient struct {
	url   string
	token string
	sess  *mcp.ClientSession
	http  *http.Client
}

// bearer setzt das Lauf-Token auf jeden Request über base, der keine
// Proxy-Umgebung kennt (directTransport).
type bearer struct {
	token string
	base  http.RoundTripper
}

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return b.base.RoundTrip(r)
}

func (b bearer) CloseIdleConnections() {
	if c, ok := b.base.(interface{ CloseIdleConnections() }); ok {
		c.CloseIdleConnections()
	}
}

// directTransport ist der Transport für jeden ausgehenden Weg zum Gateway:
// die Standardwerte, aber nie über eine Proxy-Umgebung (SEC E5, wie etl.go).
func directTransport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	return t
}

var errGatewayRedirect = errors.New("gateway: Umleitung abgewiesen")

// newGatewayHTTPClient ist der Client von Weg B. Das Lauf-Token geht an genau
// die eine Gateway-Adresse; eine Umleitung wird abgelehnt, nicht verfolgt.
func newGatewayHTTPClient(token string) *http.Client {
	return &http.Client{
		Transport:     bearer{token: token, base: directTransport()},
		CheckRedirect: func(*http.Request, []*http.Request) error { return errGatewayRedirect },
	}
}

func (g *gatewayClient) call(ctx context.Context, name string, args json.RawMessage) json.RawMessage {
	if g.sess == nil {
		g.http = newGatewayHTTPClient(g.token)
		client := mcp.NewClient(&mcp.Implementation{Name: "januaport-script-runner", Version: "1"}, nil)
		sess, err := client.Connect(ctx, &mcp.StreamableClientTransport{
			Endpoint:   g.url,
			HTTPClient: g.http,
		}, nil)
		if err != nil {
			return errorResult("Werkzeugaufruf gescheitert.")
		}
		g.sess = sess
	}
	if len(args) == 0 {
		args = json.RawMessage(`{}`)
	}
	res, err := g.sess.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		return errorResult("Werkzeugaufruf gescheitert.")
	}
	b, err := json.Marshal(res)
	if err != nil {
		return errorResult("Werkzeugaufruf gescheitert.")
	}
	return b
}

func (g *gatewayClient) close() {
	if g.sess != nil {
		_ = g.sess.Close()
	}
	if g.http != nil {
		g.http.CloseIdleConnections()
	}
}
