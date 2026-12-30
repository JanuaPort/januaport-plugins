package mediator

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/januaport/januaport-plugins/laufkern"
	"github.com/januaport/januaport-plugins/laufkern/etl"
	"github.com/januaport/januaport-plugins/laufkern/frame"
	"github.com/januaport/januaport-plugins/script-runner/internal/contract"
	"github.com/januaport/januaport-plugins/script-runner/internal/gitref"
	"github.com/januaport/januaport-plugins/script-runner/internal/store"
)

// Der zentrale Vermittler öffnet keine Objekte. Nur der Linux-Läufer
// erhält später eine Quelle. Die vorhandene ETL-Sitzung bleibt unabhängig.
type vermittlerErweiterung struct {
	*etl.Session
	conn *sbConn
}

var _ laufkern.ObjektErweiterung = vermittlerErweiterung{}

func (vermittlerErweiterung) Objekt(context.Context, frame.ObjektOpen) (io.ReadCloser, int64, string) {
	return nil, 0, frame.ObjektNichtVerfuegbar
}
func (v vermittlerErweiterung) ObjektAntwort(antwort any) error {
	c := v.conn.c
	if err := c.SetWriteDeadline(time.Now().Add(time.Second)); err != nil {
		return err
	}
	defer c.SetWriteDeadline(time.Time{})
	return frame.Write(c, antwort)
}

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
	// Nur ein gelungener Lauf trägt seine Ausgabe in die Antwort. Die Instanz
	// ist hier schon beendet; in der Platzzählung bleibt der Lauf bis zur
	// Auslieferung.
	if r.End == contract.EndOK {
		if err := m.ausgaben.belegen(ctx, len(out)); err != nil {
			return nil, err
		}
	}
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
	r, out := m.run(ctx, p, req.Params.Arguments, rh)
	return r, out, isolation
}

// run führt einen Lauf auf einer frischen Instanz aus. Ende und Dauer misst
// der vermittler selbst (M2); die Angaben des Wächters zählen nur für
// ok/error innerhalb der Wandzeit.
func (m *Mediator) run(ctx context.Context, p pinState, input json.RawMessage, rh contract.RunHeaders) (contract.Run, []byte) {
	runToken, limits := rh.RunToken, rh.Limits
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
	if !m.libsReady(ctx, p, tree) {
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
	sc, v := m.sb.acquire(ctx.Done(), p.laufName(), rh.Parallel, m.cfg.BusyWait)
	switch v {
	case vergabeBusy:
		return contract.Run{End: contract.EndBusy}, nil
	case vergabeGesperrt:
		return contract.Run{End: contract.EndRefused, Detail: contract.DetailState}, nil
	}
	// Der Lauf zählt, bis seine Antwort hinaus ist (R1, #2321).
	m.ausgaben.beiEnde(ctx, func() { m.sb.geliefert(sc) })
	if len(input) == 0 || string(input) == "null" {
		input = json.RawMessage(`{}`)
	}
	a := sc.attach()
	defer sc.detach(a)
	gw := &gatewayClient{url: m.cfg.GatewayURL + "/mcp", token: runToken}
	// Die Fassung gilt ab Laufbeginn; ein späterer Wechsel der Kern-Version
	// ändert diesen Lauf nicht.
	stream := etl.New(etlOpener{client: m.etl, token: runToken}, sc.c, m.contractVersion() == contract.Version, p.manifest.Tools)
	defer gw.close()
	defer stream.Shutdown()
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
	timer := m.cfg.NewWallTimer(time.Duration(wall) * time.Second)
	defer timer.Stop()
	spec := laufkern.Spec{Wall: timer.C, Tools: p.manifest.Tools, OutputBytes: limits.OutputBytes, ToolCalls: limits.ToolCalls}
	result := laufkern.Run(ctx, unixKanal{sc, a}, spec, gw, vermittlerErweiterung{stream, sc})
	run := contract.Run{Isolation: sc.isolation, End: result.End, Detail: result.Detail,
		ToolCalls: result.ToolCalls, BytesOut: len(result.Output), Log: result.Log,
		Stream: stream.Report(result.End == contract.EndOK || result.End == contract.EndError)}
	if result.ErrorType != "" {
		run.ErrorType = contract.SanitizeErrorType(result.ErrorType)
		run.ErrorAt = errorAt(p, tree, result.ErrorAt)
	}
	return run, result.Output
}

// laufName ist der Name, unter dem ein Lauf zählt: Ein Probelauf zählt als
// Lauf seines Basis-Skripts.
func (p pinState) laufName() string {
	if p.probe != nil {
		return p.probe.base
	}
	return p.pin.Name
}

func jobFiles(t store.Tree) []frame.File {
	files := make([]frame.File, 0, len(t.Files))
	for _, f := range t.Files {
		files = append(files, frame.File{Path: f.Path, DataB64: base64.StdEncoding.EncodeToString(f.Data)})
	}
	return files
}

// errorAt lässt nur `<datei im Pin>:<zeile>` durch und setzt den Pin-Pfad
// davor; alles andere fällt weg (Vertrag §4, M6).
func errorAt(p pinState, tree store.Tree, at string) string {
	i := strings.LastIndexByte(at, ':')
	if i <= 0 {
		return ""
	}
	rel, line := at[:i], at[i+1:]
	file := tree.File(rel)
	if n, err := strconv.Atoi(line); err != nil || n < 1 || len(line) > 9 || file == nil {
		return ""
	}
	return p.pin.Path + "/" + file.Path + ":" + line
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

func (g *gatewayClient) Call(ctx context.Context, name string, args json.RawMessage) (json.RawMessage, error) {
	// Weg B bildet auch Transportfehler auf ein MCP-Werkzeugergebnis ab.
	return g.call(ctx, name, args), nil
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
