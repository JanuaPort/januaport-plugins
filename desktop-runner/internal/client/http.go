package client

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/januaport/januaport-plugins/laufkern/etl"
	"github.com/januaport/januaport-plugins/laufkern/frame"
)

type Trust struct {
	URL         string `json:"url"`
	CA          []byte `json:"ca,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
}
type Credential struct {
	Trust     Trust  `json:"trust"`
	DeviceID  string `json:"device_id"`
	Token     string `json:"token"`
	ExpiresAt string `json:"expires_at"`
	Pubkey    []byte `json:"pubkey"`
	// Personal kennzeichnet die Zugangsdaten einer PC-Anmeldung (#2136); bei der Kopplung fehlt das Feld.
	Personal bool `json:"personal,omitempty"`
}
type PairReply struct {
	DeviceID     string `json:"device_id"`
	Token        string `json:"token"`
	ExpiresAt    string `json:"expires_at"`
	AnlagePubkey string `json:"anlage_pubkey"`
}

// Public RFC-8032 test vector 1, never an installation trust anchor.
// The fixture equality and rejection are exercised by TestPairRFC8032Pubkey.
const rfc8032TestPublicKey = "11qYAYKxCrfVS/7TyWQHOg7hcvPapiMlrwIaaPcHURo="

type StartReply struct {
	RunToken  string `json:"run_token"`
	ExpiresAt string `json:"expires_at"`
	MCPPath   string `json:"mcp_path"`
}
type HTTPError struct {
	Status int
	Class  string
	// Feld und Grund nennt nur die Ablehnung einer Skript-Eingabe (#2202); der Text der Anlage zählt nie.
	Feld, Grund string
}

func (e *HTTPError) Error() string { return "http_error" }

// fristen sind die Zeitgrenzen des Geräteclients (JanuaPort/januaport#1426). Tests verkürzen sie.
type fristen struct {
	kurzKopf     time.Duration // Heartbeat, Claim, Report u. a.: bis zum Antwortkopf
	kurzGesamt   time.Duration // dieselben Aufrufe: Kopf und Körper zusammen
	werkzeugKopf time.Duration // App-Gateway: bis zum Antwortkopf; die Gesamtzeit trägt der Kontext (60 s je Befehl)
	stillstand   time.Duration // Paketabruf: so lange ohne ein einziges empfangenes Byte
	laufGrenze   time.Duration // Werkzeugaufrufe des Laufs: Obergrenze ohne Deadline im Kontext, zugleich Kopf-Frist
}

var standardFristen = fristen{kurzKopf: 30 * time.Second, kurzGesamt: 40 * time.Second, werkzeugKopf: 60 * time.Second, stillstand: 30 * time.Second, laufGrenze: 24 * time.Hour}

// grenzen ist die Frist eines einzelnen Aufrufs. gesamt 0: keine Gesamtfrist, der Kontext begrenzt. stillstand:
// kopf gilt auch im Körper als Frist ohne neues Byte, eine Gesamtfrist gibt es nicht.
type grenzen struct {
	kopf, gesamt time.Duration
	stillstand   bool
}

func (a *API) grenzen(ctx context.Context, endpoint, runToken, appToken string) grenzen {
	switch {
	case runToken != "":
		// Die Zeitgrenze des Laufs trägt dessen Kontext (WithTimeout aus Wandzeit und Pin-Frist, höchstens 86400 s). Die Kopf-
		// Frist unterschreitet sie nie; ohne Deadline im Kontext begrenzt die Laufzeitgrenze, damit nichts unbegrenzt hängt.
		g := grenzen{kopf: a.fristen.laufGrenze}
		if _, ok := ctx.Deadline(); !ok {
			g.gesamt = a.fristen.laufGrenze
		}
		return g
	case strings.HasPrefix(endpoint, "packages/"):
		return grenzen{kopf: a.fristen.stillstand, stillstand: true}
	case appToken != "":
		return grenzen{kopf: a.fristen.werkzeugKopf}
	default:
		return grenzen{kopf: a.fristen.kurzKopf, gesamt: a.fristen.kurzGesamt}
	}
}

var errStillstand = errors.New("stillstand")

// netzFehler: Der Antwortkörper des Paketabrufs brach ab (Stillstand, Verbindungsabbruch). Das ist ein Netzfehler
// (IsOffline), kein Protokollfehler. Der Text nennt nie URL oder Pfad.
type netzFehler struct{ err error }

func (e *netzFehler) Error() string   { return "netzwerk" }
func (e *netzFehler) Unwrap() error   { return e.err }
func (e *netzFehler) Timeout() bool   { return errors.Is(e.err, errStillstand) }
func (e *netzFehler) Temporary() bool { return true }

// regungsLeser setzt die Stillstandsuhr bei jedem empfangenen Byte zurück.
type regungsLeser struct {
	r     io.Reader
	uhr   *time.Timer
	frist time.Duration
}

func (l *regungsLeser) Read(p []byte) (int, error) {
	n, err := l.r.Read(p)
	if n > 0 {
		l.uhr.Reset(l.frist)
	}
	return n, err
}

type API struct {
	fristen          fristen
	contract         int
	containerRuntime string
	limits           LocalLimits
	runtimeProbe     func(context.Context, bool) (string, *plattenstand, error)
	platteOK         atomic.Bool
	base             string
	token            string
	http             *http.Client
	revoked          atomic.Bool
	onRevoke         func() error
	person           *persoenlicheFrist // nur PC-Anmeldung (#2136)
}

func NewAPI(trust Trust, token string, onRevoke func() error) (*API, error) {
	u, e := url.Parse(trust.URL)
	if e != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") || (u.Scheme != "https" && u.Scheme != "http") || strings.ContainsAny(token, "\r\n") {
		return nil, ErrProtocol
	}
	host := u.Hostname()
	plain := u.Scheme == "http"
	if plain {
		ip := net.ParseIP(host)
		if ip == nil || !ip.IsLoopback() {
			return nil, ErrProtocol
		}
	}
	if len(trust.CA) > 0 && trust.Fingerprint != "" {
		return nil, ErrProtocol
	}
	api := &API{fristen: standardFristen, base: strings.TrimSuffix(trust.URL, "/") + "/api/device/v1/", token: token, onRevoke: onRevoke}
	cfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if len(trust.CA) > 0 {
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(trust.CA) {
			return nil, ErrProtocol
		}
		cfg.RootCAs = pool
	}
	if trust.Fingerprint != "" {
		expected, e := hex.DecodeString(trust.Fingerprint)
		if e != nil || len(expected) != 32 {
			return nil, ErrProtocol
		}
		// Only pin mode bypasses the CA chain; VerifyConnection is mandatory and
		// checks the exact DER digest BEFORE HTTP can transmit a code or credential.
		cfg.InsecureSkipVerify = true
		cfg.VerifyConnection = func(s tls.ConnectionState) error {
			if len(s.PeerCertificates) == 0 {
				return ErrProtocol
			}
			cert := s.PeerCertificates[0]
			actual := sha256.Sum256(cert.Raw)
			if subtle.ConstantTimeCompare(actual[:], expected) != 1 {
				if api.containerRuntime != "" && api.token == "" {
					return ErrFingerprint
				}
				return ErrProtocol
			}
			return nil
		}
	}
	port := u.Port()
	if port == "" {
		port = "443"
		if plain {
			port = "80"
		}
	}
	target := net.JoinHostPort(host, port)
	dialer := net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{Proxy: nil, TLSClientConfig: cfg, ForceAttemptHTTP2: false, TLSHandshakeTimeout: 10 * time.Second, MaxResponseHeaderBytes: 32 << 10,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if api.containerRuntime != "" && addr != target {
				return nil, ErrProtocol
			}
			c, e := dialer.DialContext(ctx, network, addr)
			if e != nil {
				return nil, e
			}
			if plain {
				remote, _, e := net.SplitHostPort(c.RemoteAddr().String())
				if e != nil || !net.ParseIP(remote).IsLoopback() {
					c.Close()
					return nil, ErrProtocol
				}
			}
			return c, nil
		}}
	api.http = &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return ErrProtocol }}
	return api, nil
}
func (a *API) Close() { a.http.CloseIdleConnections() }
func (a *API) request(ctx context.Context, method, endpoint string, body any, seq uint64, runToken string, max int) ([]byte, int, error) {
	return a.requestApp(ctx, method, endpoint, body, seq, runToken, "", max)
}

// requestApp trägt höchstens einen zweiten Träger: Lauf-Token oder App-Token, nie beide.
func (a *API) requestApp(ctx context.Context, method, endpoint string, body any, seq uint64, runToken, appToken string, max int) ([]byte, int, error) {
	b, status, _, e := a.exchange(ctx, method, endpoint, body, seq, runToken, appToken, max)
	return b, status, e
}

const (
	// Der Lauf-Zweig von mcp (Lauf-Token) wird vom go-sdk stateless und ohne JSON-Antwort
	// als SSE bedient und verlangt beide Accept-Werte (#1340). Nur dort, und nur für
	// text/event-stream, gilt sdkStreamCache statt no-store.
	laufAccept     = "application/json, text/event-stream"
	eventStreamCT  = "text/event-stream"
	sdkStreamCache = "no-cache, no-transform"
)

func anmeldungOhneTraeger(endpoint string) bool {
	switch endpoint {
	case "anmeldung/start", "anmeldung/abschluss", "anmeldung/laeufer", "anmeldung/ende":
		return true
	}
	return false
}

// exchange bedient alle Geräteaufrufe außer dem ETL-Rohstrom. Der dritte Rückgabewert ist der geprüfte Inhaltstyp der
// 200-Antwort; nur API.MCP wertet ihn aus.
func (a *API) exchange(ctx context.Context, method, endpoint string, body any, seq uint64, runToken, appToken string, max int) ([]byte, int, string, error) {
	return a.exchangeWithRevoke(ctx, method, endpoint, body, seq, runToken, appToken, max, a.onRevoke)
}

func (a *API) exchangeWithRevoke(ctx context.Context, method, endpoint string, body any, seq uint64, runToken, appToken string, max int, revoke func() error) ([]byte, int, string, error) {
	objekt := endpoint == "objekt-url" || endpoint == "objekt-url/ergebnis"
	if objekt && (method != "POST" || runToken == "" || a.Contract() != ServerContract) {
		return nil, 0, "", ErrProtocol
	}
	if a.revoked.Load() {
		return nil, 0, "", ErrRevoked
	}
	if a.person != nil {
		if e := a.wartePersoenlich(ctx, revoke); e != nil {
			return nil, 0, "", e
		}
	}
	// Die vier Routen vor und nach der Sitzung tragen keinen Träger (#2134 A2); das Bedienfeld trägt das Startgeheimnis.
	ohneToken := endpoint == "pair" || anmeldungOhneTraeger(endpoint)
	var reader io.Reader
	server, isServerBeat := body.(serverHeartbeat)
	if body != nil {
		raw, binary := body.([]byte)
		var e error
		if !binary {
			raw, e = json.Marshal(body)
		}
		if isServerBeat && len(raw) > 1024 {
			// Passt nur der bisherige Körper, entfällt das gesamte Opt-in.
			server.Stand = nil
			raw, e = json.Marshal(server)
			if len(raw) > 1024 {
				return nil, 0, "", ErrProtocol
			}
		}
		if e != nil || len(raw) > 8<<20 {
			return nil, 0, "", ErrProtocol
		}
		reader = bytes.NewReader(raw)
	}
	// Jeder Aufruf trägt seine eigene Frist (grenzen). Der Client selbst hat weder Gesamtfrist noch Kopf-Frist.
	lim := a.grenzen(ctx, endpoint, runToken, appToken)
	parent := ctx
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	if lim.gesamt > 0 {
		var stop context.CancelFunc
		ctx, stop = context.WithTimeout(ctx, lim.gesamt)
		defer stop()
	}
	req, e := http.NewRequestWithContext(ctx, method, a.base+endpoint, reader)
	if e != nil {
		return nil, 0, "", ErrProtocol
	}
	req.Header.Set("X-Jnpt-Desktop-Contract", strconv.Itoa(a.Contract()))
	if serverContract(a.Contract()) && (endpoint == "config" || (endpoint == "heartbeat" && server.Stand != nil)) {
		req.Header.Set("X-Jnpt-Desktop-Platte", "1")
	}
	if a.Contract() == WindowsContract {
		req.Header.Set(FolgelaufHeader, "1")
		req.Header.Set(SofortstartHeader, "1")
		req.Header.Set(AppBilderHeader, "1")
		if endpoint == "config" {
			req.Header.Set(ElementHeader, "1")
		}
		if ctx.Value(oberflaecheKey{}) != nil {
			req.Header.Set(OberflaecheHeader, "1")
		}
	}
	libs := strings.HasPrefix(endpoint, "packages/") && ctx.Value(libsKey{}) != nil
	if libs {
		req.Header.Set(BibliothekHeader, "1")
	}
	if !ohneToken {
		if a.token == "" {
			return nil, 0, "", ErrProtocol
		}
		req.Header.Set("Authorization", "Bearer "+a.token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
		if _, binary := body.([]byte); binary {
			req.Header.Set("Content-Type", "image/png")
		}
	}
	if seq != 0 {
		req.Header.Set("X-Jnpt-Manifest-Seq", strconv.FormatUint(seq, 10))
	}
	if runToken != "" {
		if (!objekt && endpoint != "mcp") || appToken != "" || strings.ContainsAny(runToken, "\r\n") {
			return nil, 0, "", ErrProtocol
		}
		req.Header.Set("X-Jnpt-Run-Token", runToken)
		if !objekt {
			req.Header.Set("Accept", laufAccept)
		}
	}
	if appToken != "" {
		if (endpoint != "mcp" && endpoint != pcMCP) || !strings.HasPrefix(appToken, appTokenPrefix) || strings.ContainsAny(appToken, "\r\n") {
			return nil, 0, "", ErrProtocol
		}
		req.Header.Set(appTokenHeader, appToken)
	}
	uhr := time.AfterFunc(lim.kopf, func() { cancel(errStillstand) })
	defer uhr.Stop()
	serverPair := endpoint == "pair" && serverContract(a.Contract())
	res, e := a.http.Do(req)
	if e != nil {
		if serverPair && errors.Is(e, errStillstand) {
			return nil, 0, "", context.DeadlineExceeded
		}
		return nil, 0, "", e
	}
	defer res.Body.Close()
	var offset time.Duration
	// Nur einen eindeutigen Date-Wert beim Empfang messen, vor dem Lesen des Körpers.
	// 401 bleibt unabhängig von der Uhrzeit für alle abgewiesenen Codes gleich.
	if serverPair && res.StatusCode >= 400 && res.StatusCode != 401 && len(res.Header.Values("Date")) == 1 {
		if datum, err := http.ParseTime(res.Header.Get("Date")); err == nil {
			offset = time.Until(datum)
		}
	}
	var antwort io.Reader = res.Body
	if lim.stillstand {
		uhr.Reset(lim.kopf)
		antwort = &regungsLeser{r: res.Body, uhr: uhr, frist: lim.kopf}
	} else {
		uhr.Stop()
	}
	if res.StatusCode >= 400 {
		max = 80 << 10
	}
	b, e := io.ReadAll(io.LimitReader(antwort, int64(max)+1))
	if e != nil && lim.stillstand {
		if parent.Err() != nil {
			return nil, res.StatusCode, "", parent.Err()
		}
		if cause := context.Cause(ctx); cause != nil {
			e = cause
		}
		return nil, res.StatusCode, "", &netzFehler{e}
	}
	if serverPair && e != nil && ctx.Err() != nil {
		return nil, res.StatusCode, "", ctx.Err()
	}
	if e != nil || len(b) > max {
		return nil, res.StatusCode, "", ErrProtocol
	}
	if a.person != nil {
		// „401 beendet die Sitzung sofort“ und „429 wartet Retry-After“ (#2136), gleich welcher Klasse.
		// Ausnahmen: Ein abgelaufener Lauf-Token ist eine Sache des Laufs, und am App-Weg heißt 401 auch „App-Sitzung
		// abgelaufen“. Dort entscheidet der nächste Aufruf mit dem Träger der Anmeldung.
		switch {
		case res.StatusCode == http.StatusUnauthorized && runToken == "" && endpoint != pcMCP:
			return nil, 401, "", a.beendePersoenlich(revoke)
		case res.StatusCode == http.StatusTooManyRequests:
			a.person.sperre(res.Header.Get("Retry-After"))
		}
	}
	// Revocation is handled before all ordinary response-shape checks.
	if res.StatusCode == 401 && !ohneToken {
		var v struct {
			Error struct {
				Class   string `json:"class"`
				Message string `json:"message,omitempty"`
			} `json:"error"`
		}
		if strict(b, &v) == nil && v.Error.Class == "revoked" {
			a.revoked.Store(true)
			if revoke != nil {
				if e = revoke(); e != nil {
					return nil, 401, "", e
				}
			}
			return nil, 401, "", ErrRevoked
		}
	}
	stream := runToken != "" && endpoint == "mcp" && res.StatusCode == 200 && res.Header.Get("Content-Type") == eventStreamCT
	cache := "no-store"
	if stream {
		cache = sdkStreamCache
	}
	if res.Header.Get("Cache-Control") != cache || res.Header.Get("Mcp-Session-Id") != "" {
		return nil, res.StatusCode, "", ErrProtocol
	}
	if res.StatusCode == 204 {
		if len(b) != 0 {
			return nil, 204, "", ErrProtocol
		}
		return b, 204, "", nil
	}
	if res.StatusCode >= 400 {
		var v struct {
			Error struct {
				Class   string `json:"class"`
				Message string `json:"message"`
				Feld    string `json:"feld,omitempty"`
				Grund   string `json:"grund,omitempty"`
			} `json:"error"`
		}
		if strict(b, &v) != nil {
			return nil, res.StatusCode, "", ErrProtocol
		}
		// Sekundenauflösung und kurze Übertragungsverzögerungen ausblenden.
		if offset.Abs() >= time.Minute {
			return nil, res.StatusCode, "", PairClockOffset(offset)
		}
		return nil, res.StatusCode, "", &HTTPError{Status: res.StatusCode, Class: v.Error.Class, Feld: v.Error.Feld, Grund: v.Error.Grund}
	}
	if res.StatusCode != 200 {
		return nil, res.StatusCode, "", ErrProtocol
	}
	expectedType := "application/json"
	if strings.HasPrefix(endpoint, "packages/") {
		expectedType = "application/vnd.jnpt.gitobjects.v1"
		if libs && res.Header.Get("Content-Type") == envelopeType {
			expectedType = envelopeType
		}
	}
	if !stream && res.Header.Get("Content-Type") != expectedType {
		return nil, 200, "", ErrProtocol
	}
	return b, 200, res.Header.Get("Content-Type"), nil
}

// Lokale Diagnosen für den Server-Vertrag. Keine zusätzlichen Fehlerklassen auf der Leitung.
var ErrFingerprint = errors.New("fingerprint")
var ErrPairCode = errors.New("pair_code")

type PairClockOffset time.Duration

func (PairClockOffset) Error() string { return "pair_clock" }

// Nur die ausdrückliche Vertragsabweisung eines alten Kerns erlaubt
// genau einen zweiten Versuch vor Freigabe der API für parallele Aufrufe.
func (a *API) fallback(err error) bool {
	var he *HTTPError
	if a.Contract() != ServerContract || !errors.As(err, &he) || he.Status != http.StatusBadRequest || he.Class != "contract" {
		return false
	}
	a.contract = serverLegacy
	return true
}

func (a *API) Pair(ctx context.Context, code, version string) (PairReply, error) {
	var out PairReply
	if !regexp.MustCompile(`^[0-9a-f]{16}\.[0-9A-HJKMNP-TV-Z]{4}(-[0-9A-HJKMNP-TV-Z]{4}){2}$`).MatchString(code) {
		if serverContract(a.Contract()) {
			return out, ErrPairCode
		}
		return out, ErrProtocol
	}
	b, status, e := a.request(ctx, "POST", "pair", struct {
		Contract int    `json:"contract"`
		Code     string `json:"code"`
		Version  string `json:"runner_version"`
		Runtime  string `json:"container_runtime,omitempty"`
	}{a.Contract(), code, version, a.containerRuntime}, 0, "", 16<<10)
	if a.fallback(e) {
		return a.Pair(ctx, code, version)
	}
	if e != nil {
		return out, e
	}
	if status != 200 || strict(b, &out) != nil {
		return out, ErrProtocol
	}
	if !pairFelder(out) || !utc(out.ExpiresAt) {
		return PairReply{}, ErrProtocol
	}
	return out, nil
}

// hatTokenForm: Gerätetoken der Anlage, nie mit Zeilenumbruch.
func hatTokenForm(t string) bool {
	return strings.HasPrefix(t, "jnpt_") && !strings.ContainsAny(t, "\r\n")
}

func (a *API) Config(ctx context.Context) (Config, error) {
	var out Config
	a.platteOK.Store(false)
	b, _, e := a.request(ctx, "GET", "config", nil, 0, "", 64<<10)
	if e != nil {
		return out, e
	}
	var confirmed bool
	if serverContract(a.Contract()) {
		b, confirmed, e = serverPlatteConfig(b)
		if e != nil {
			return out, e
		}
	}
	if a.person != nil {
		if b, e = persoenlicheConfig(b); e != nil {
			return out, e
		}
	}
	if out, e = a.leseConfig(b); e != nil {
		return out, e
	}
	a.platteOK.Store(confirmed)
	return out, nil
}

// leseConfig dekodiert die Konfiguration streng: Ein unbekanntes Feld ist ein Protokollfehler.
func (a *API) leseConfig(b []byte) (Config, error) {
	var out Config
	if strict(b, &out) != nil || !sofortstartValid(b) || out.Contract != a.Contract() || out.Device.ID == "" || !a.validDeviceConfig(out) || (out.StartPolicy.Mode != "always" && out.StartPolicy.Mode != "idle") || out.StartPolicy.IdleMinutes < 0 || out.StartPolicy.IdleMinutes > 525600 || out.HeartbeatS != 60 || out.PollHoldS != 25 {
		return out, ErrProtocol
	}
	return out, nil
}
func (a *API) Manifest(ctx context.Context) (SignedManifest, error) {
	var out SignedManifest
	b, _, e := a.request(ctx, "GET", "manifest", nil, 0, "", 4<<20)
	if e != nil {
		return out, e
	}
	if strict(b, &out) != nil {
		return out, ErrManifest
	}
	return out, nil
}
func (a *API) Heartbeat(ctx context.Context, h Heartbeat) (HeartbeatReply, error) {
	return a.heartbeat(ctx, h, true)
}
func (a *API) heartbeat(ctx context.Context, h Heartbeat, negotiate bool) (HeartbeatReply, error) {
	var out HeartbeatReply
	if h.Contract != a.Contract() {
		return out, ErrProtocol
	}
	var body any = h
	if serverContract(a.Contract()) {
		runtime := a.containerRuntime
		var stand *plattenstand
		if a.runtimeProbe != nil {
			var err error
			runtime, stand, err = a.runtimeProbe(ctx, a.platteOK.Load())
			if err != nil {
				return out, err
			}
		}
		body = serverHeartbeat{h, a.limits, runtime, stand}
	}
	b, _, e := a.request(ctx, "POST", "heartbeat", body, 0, "", 64<<10)
	if negotiate && a.fallback(e) {
		h.Contract = a.Contract()
		return a.heartbeat(ctx, h, false)
	}
	if e != nil {
		return out, e
	}
	if strict(b, &out) != nil || out.Cancel == nil {
		return out, ErrProtocol
	}
	return out, nil
}

// Package holt die Lieferung eines Skript-Pins und meldet dabei die Fähigkeit
// „Bibliothekspaket“. Typ und Inhalt müssen zueinander passen.
func (a *API) Package(ctx context.Context, p Pin) ([]byte, error) {
	if !validID(p.Algo, p.Commit) || !safePath(p.Path) {
		return nil, ErrHash
	}
	b, contentType, e := a.fetchPackage(context.WithValue(ctx, libsKey{}, true), p.Commit, p.Path)
	if e != nil {
		return nil, e
	}
	if isEnvelope(b) != (contentType == envelopeType) {
		return nil, ErrProtocol
	}
	return b, nil
}

// AppPackage holt das Bündel einer PC-App: ohne Fähigkeitskopf, nie eine Hülle.
func (a *API) AppPackage(ctx context.Context, app App) ([]byte, error) {
	if !validAppEntry(app) {
		return nil, ErrHash
	}
	b, _, e := a.fetchPackage(ctx, app.Commit, app.Path)
	return b, e
}

func (a *API) fetchPackage(ctx context.Context, commit, path string) ([]byte, string, error) {
	b, _, contentType, e := a.exchange(ctx, "GET", "packages/"+commit+"?path="+url.QueryEscape(path), nil, 0, "", "", packageMaxBytes)
	return b, contentType, e
}

// BibliothekHeader meldet dem Kern, dass der Läufer Lieferungen mit
// Bibliothekspaket öffnet (JanuaPort/januaport#2224).
const BibliothekHeader = "X-Jnpt-Bibliothekspaket"

// libsKey markiert im Kontext die Anfrage, die BibliothekHeader trägt.
type libsKey struct{}

var uuidRE = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

// FolgelaufHeader fragt die Folgelauf-Fähigkeit beim Kern an (#1649, ab Kern 0.113.1). Nur mit ihm meldet der Kern
// `folgelauf` in der Konfiguration und nimmt den Claim-Körper an; Läufer vor 0.6.1 senden ihn nie und bekommen das
// Feld nie, denn ihr strikter Decoder verwarf es (Regression 0.113.0: kein Abgleich mehr).
const FolgelaufHeader = "X-Jnpt-Desktop-Folgelauf"

// SofortstartHeader fragt den Schalter für Sofort-Aufträge beim Kern an (#1726). Nur mit ihm meldet der Kern `sofortstart`
// in der Konfiguration und nimmt den Claim-Körper `{"sofort":"<modus>"}` an; Läufer bis 0.6.x senden ihn nie und merken
// nichts (ihre Sofort-Aufträge warten wie heute auf den Leerlauf).
const SofortstartHeader = "X-Jnpt-Desktop-Sofortstart"

// ClaimSofort holt den nächsten Auftrag mit dem Körper `{"sofort":"fern"}` oder `{"sofort":"bestaetigen"}` (#1726 S1): Der
// Läufer nennt den Modus, den er anwenden wird; der Kern gibt nur einen Sofort-Auftrag aus und prüft den Modus gegen den
// Schalter des Geräts. Ein 400 sofort_ungueltig kommt als *HTTPError zurück.
func (a *API) ClaimSofort(ctx context.Context, modus string) (*Job, error) {
	if modus != sofortFern && modus != sofortBestaetigen {
		return nil, ErrProtocol
	}
	return a.claim(ctx, claimSofortBody{Sofort: modus})
}

type claimSofortBody struct {
	Sofort string `json:"sofort"`
}

func (a *API) Claim(ctx context.Context) (*Job, error) { return a.claim(ctx, nil) }

// ClaimFolgelauf holt den nächsten Auftrag mit dem Körper `{"folgelauf":{"app","pin","seit"}}` (#1649 A): Der Kern gibt nur
// einen Kettenauftrag dieses Pins heraus, der ab seit minus 30 s eingereiht wurde, und prüft seit gegen seine eigene Uhr.
// Ein 400 folgelauf_ungueltig kommt als *HTTPError zurück.
func (a *API) ClaimFolgelauf(ctx context.Context, f ClaimFolgelauf) (*Job, error) {
	return a.claim(ctx, claimBody{Folgelauf: f})
}

// ClaimFolgelauf ist der Inhalt des Körpers; seit ist der Zeitpunkt des Scharfschaltens nach der Uhr des Läufers (UTC).
type ClaimFolgelauf struct {
	App  string `json:"app"`
	Pin  string `json:"pin"`
	Seit string `json:"seit"`
}

type claimBody struct {
	Folgelauf ClaimFolgelauf `json:"folgelauf"`
}

func (a *API) claim(ctx context.Context, body any) (*Job, error) {
	b, s, e := a.request(ctx, "POST", "jobs/claim", body, 0, "", 300<<10)
	if e != nil {
		return nil, e
	}
	if s == 204 {
		return nil, nil
	}
	var out struct {
		Job Job `json:"job"`
	}
	if strict(b, &out) != nil {
		return nil, ErrProtocol
	}
	j := out.Job
	if !uuidRE.MatchString(j.JobID) || !safeName(j.Pin) || !validID(j.Algo, j.Commit) || !a.validJobForm(j) || j.ManifestSeq == 0 || !inputOK(j.Input) || !utc(j.StartBy) || j.Limits.WallS < 1 || j.Limits.WallS > 86400 || j.Limits.ToolCalls < 0 {
		return nil, ErrProtocol
	}
	return &j, nil
}
func (a *API) Start(ctx context.Context, r Result) (StartReply, error) {
	var out StartReply
	ep := "runs/start"
	var body any = struct {
		RunKey string `json:"run_key"`
	}{r.RunKey}
	seq := r.ManifestSeq
	if r.JobID != "" {
		if !uuidRE.MatchString(r.JobID) {
			return out, ErrProtocol
		}
		ep = "jobs/" + r.JobID + "/start"
		body = nil
		seq = 0
	}
	b, _, e := a.request(ctx, "POST", ep, body, seq, "", 16<<10)
	if e != nil {
		return out, e
	}
	if strict(b, &out) != nil || out.RunToken == "" || !utc(out.ExpiresAt) || out.MCPPath != "/api/device/v1/mcp" {
		return out, ErrProtocol
	}
	return out, nil
}
func (a *API) MCP(ctx context.Context, token string, id int64, name string, args json.RawMessage) (json.RawMessage, error) {
	body := struct {
		JSONRPC string `json:"jsonrpc"`
		ID      int64  `json:"id"`
		Method  string `json:"method"`
		Params  any    `json:"params"`
	}{"2.0", id, "tools/call", struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}{name, args}}
	b, _, ctype, e := a.exchange(ctx, "POST", "mcp", body, 0, token, "", 8<<20)
	if e != nil {
		return nil, e
	}
	if ctype == eventStreamCT {
		if b, e = firstSSEReply(b); e != nil {
			return nil, e
		}
	}
	var reply struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      int64           `json:"id"`
		Result  json.RawMessage `json:"result,omitempty"`
		Error   json.RawMessage `json:"error,omitempty"`
	}
	if strict(b, &reply) != nil || reply.JSONRPC != "2.0" || reply.ID != id {
		return nil, ErrProtocol
	}
	if len(reply.Result) == 0 && len(reply.Error) > 0 && reply.Error[0] == '{' && serverContract(a.Contract()) {
		return nil, errGatewayRPC
	}
	if len(reply.Result) == 0 || len(reply.Error) != 0 {
		return nil, ErrProtocol
	}
	return reply.Result, nil
}
func (a *API) Report(ctx context.Context, r Result) error {
	if len(r.Result) != 0 {
		return ErrProtocol
	}
	return a.report(ctx, r)
}

// ReportMitOberflaeche sendet ein Ergebnis mit dem Fensteraufbau im Feld oberflaeche (#1919, nur Windows). Der
// Aufbau ist kein Feld von Result, damit er nie ins Journal gerät.
func (a *API) ReportMitOberflaeche(ctx context.Context, r Result, aufbau []byte) error {
	if len(r.Result) != 0 || serverContract(a.Contract()) {
		return ErrProtocol
	}
	return a.sende(ctx, r, struct {
		Result
		Oberflaeche json.RawMessage `json:"oberflaeche"`
	}{r, aufbau})
}
func (a *API) report(ctx context.Context, r Result) error { return a.sende(ctx, r, r) }

// sende prüft r und schickt body, der r ist oder r mit Zusatzfeld.
func (a *API) sende(ctx context.Context, r Result, body any) error {
	if r.Stream != nil && (a.Contract() != ServerContract || r.MountedSecretNames != nil) {
		return ErrProtocol
	}
	if serverContract(a.Contract()) {
		if r.Key() == "" || len(r.Log) > 64<<10 || len(encode(r)) > 80<<10 || (r.MountedSecretNames != nil && (r.Log != "" || *r.MountedSecretNames == nil || !secretNamesValid(*r.MountedSecretNames))) {
			return ErrProtocol
		}
	} else if r.Log != "" || r.MountedSecretNames != nil {
		return ErrProtocol
	}
	_, s, e := a.request(ctx, "POST", "runs/result", body, 0, "", 80<<10)
	if e != nil {
		return e
	}
	if s != 204 {
		return ErrProtocol
	}
	return nil
}

// IsOffline: Der Kern ist nicht erreichbar oder antwortet mit einem Serverfehler (HTTP 5xx, #1537). Beides ist eine
// Störung auf der Gegenseite, kein Prüffehler des Geräts: Es greift die Offline-Kulanz, und refused() bucht dafür kein
// `hash`. Ein 5xx sagt nichts über das Token (401 `revoked` bleibt der einzige Widerruf) und nichts über die Kopplung.
func IsOffline(err error) bool {
	var he *HTTPError
	return isNetworkFailure(err) || (errors.As(err, &he) && he.Status >= 500)
}

// isNetworkFailure ist nur der Netzfehler (Verbindung, Frist, abgebrochener Körper), nie eine Antwort des Kerns.
func isNetworkFailure(err error) bool { var ne net.Error; return errors.As(err, &ne) }

// Server mode is fixed before the API is shared by heartbeat and execution.
func (a *API) Server(runtime string) error {
	if runtime != "rootless" && runtime != "rootful" {
		return ErrRuntime
	}
	a.contract = ServerContract
	a.limits = DefaultLimits()
	a.containerRuntime = runtime
	return nil
}
func (a *API) Contract() int {
	if serverContract(a.contract) {
		return a.contract
	}
	return WindowsContract
}
func (a *API) validDeviceConfig(c Config) bool {
	if serverContract(a.Contract()) {
		return c.Device.Kind == "server" && c.StartPolicy.Mode == "always" && !c.Folgelauf && c.Sofortstart == "" && !c.ElementFehlt
	}
	if a.person != nil {
		// Am persönlichen Rechner nennt der Kern kein Konto (persoenlicheConfig); der Läufer setzt das der Sitzung.
		return c.Device.Kind == "workstation"
	}
	return c.ExpectedAccount != "" && (c.Device.Kind == "dedicated" || c.Device.Kind == "workstation")
}

type SetupStartReply struct {
	RunKey    string          `json:"run_key"`
	Input     json.RawMessage `json:"input"`
	RunToken  string          `json:"run_token"`
	ExpiresAt string          `json:"expires_at"`
	MCPPath   string          `json:"mcp_path"`
}

// StartSetup only accepts an entry of the verified manifest. L3's runner-side
// pipe adapter additionally checks readiness, reserves the shared run slot and
// rejects free-input setups in Go; authorization never depends on the UI.
func (a *API) StartSetup(ctx context.Context, signed SignedManifest, c Credential, pin, setup string, frei json.RawMessage) (SetupStartReply, error) {
	var out SetupStartReply
	m, err := VerifyManifest(signed, c.Pubkey, c.DeviceID, 0)
	if err != nil || a.Contract() != WindowsContract || m.Contract != WindowsContract {
		return out, ErrManifest
	}
	found := false
	for _, p := range m.Pins {
		if p.Pin == pin {
			for _, s := range p.Setups {
				if s.Name == setup {
					found = true
				}
			}
		}
	}
	if !found {
		return out, ErrManifest
	}
	if len(frei) == 0 {
		frei = json.RawMessage(`{}`)
	}
	if !inputOK(frei) {
		return out, ErrProtocol
	}
	var random [16]byte
	if _, err = rand.Read(random[:]); err != nil {
		return out, err
	}
	nonce := base64.RawURLEncoding.EncodeToString(random[:])
	body := struct {
		Pin     string          `json:"pin"`
		SetupID string          `json:"setup_id"`
		Nonce   string          `json:"nonce"`
		Frei    json.RawMessage `json:"frei"`
	}{pin, setup, nonce, frei}
	b, status, err := a.request(ctx, "POST", "runs/start", body, m.Seq, "", (256<<10)+16<<10)
	if err != nil {
		return out, err
	}
	if status != 200 || strict(b, &out) != nil || out.RunKey != "setup/"+pin+"/"+setup+"/"+nonce || !inputOK(out.Input) || out.RunToken == "" || !utc(out.ExpiresAt) || out.MCPPath != "/api/device/v1/mcp" {
		return SetupStartReply{}, ErrProtocol
	}
	return out, nil
}

// Halt reports local state; it never changes engine state or starts a run.
func (a *API) Halt(ctx context.Context, state, until string) error {
	if a.Contract() != WindowsContract || (state != "arbeitet" && state != "pausiert" && state != "angehalten") || (until != "" && (state != "pausiert" || !utc(until))) {
		return ErrProtocol
	}
	body := struct {
		Contract int    `json:"contract"`
		State    string `json:"state"`
		Until    string `json:"until,omitempty"`
	}{a.Contract(), state, until}
	_, status, err := a.request(ctx, "POST", "halt", body, 0, "", 16<<10)
	if err != nil {
		return err
	}
	if status != 204 {
		return ErrProtocol
	}
	return nil
}

// TestOrder keeps the signed authorization separately from the journal. Claims
// have no test bit. Never authorize from the pin name or an unsigned bool alone.
type TestOrder struct {
	Envelope    SignedManifest `json:"envelope"`
	JobID       string         `json:"job_id"`
	Pin         string         `json:"pin"`
	Commit      string         `json:"commit"`
	Path        string         `json:"path"`
	Algo        string         `json:"algo"`
	ManifestSeq uint64         `json:"manifest_seq"`
}

// NewTestOrder retains binding fields only, never the claim input or limits.
func NewTestOrder(envelope SignedManifest, j Job) TestOrder {
	return TestOrder{envelope, j.JobID, j.Pin, j.Commit, j.Path, j.Algo, j.ManifestSeq}
}

func (o TestOrder) verified(c Credential) bool {
	m, err := VerifyManifest(o.Envelope, c.Pubkey, c.DeviceID, 0)
	j := o
	if err != nil || !m.TestDevice || len(c.DeviceID) < 8 || j.Pin != "test_"+c.DeviceID[:8] || !uuidRE.MatchString(j.JobID) || j.ManifestSeq == 0 || j.ManifestSeq > m.Seq {
		return false
	}
	for _, p := range m.Pins {
		if p.Pin == j.Pin && p.Commit == j.Commit && p.Path == j.Path && p.Algo == j.Algo && p.Container == nil {
			return true
		}
	}
	return false
}

// ReportTest is the only result-bearing report path. Ordinary Report refuses
// result, including journal replay without a verified historical TestOrder.
func (a *API) ReportTest(ctx context.Context, r Result, c Credential, o TestOrder) error {
	if a.Contract() != WindowsContract || !o.verified(c) || r.JobID != o.JobID || r.RunKey != "" || r.ManifestSeq != o.ManifestSeq || r.Commit != o.Commit || r.RanOffline || len(r.Result) > 64<<10 {
		return ErrProtocol
	}
	return a.report(ctx, r)
}

// Screenshot uploads existing bytes. Capture and the per-run count belong to
// L5; the core also enforces the five-image limit and its two-minute deadline.
func (a *API) Screenshot(ctx context.Context, c Credential, o TestOrder, png []byte) error {
	if a.Contract() != WindowsContract || !o.verified(c) || len(png) > 4<<20 || !bytes.HasPrefix(png, []byte{137, 80, 78, 71, 13, 10, 26, 10}) {
		return ErrProtocol
	}
	_, status, err := a.request(ctx, "POST", "jobs/"+o.JobID+"/screenshot", png, 0, "", 16<<10)
	if err != nil {
		return err
	}
	if status != 204 {
		return ErrProtocol
	}
	return nil
}

// streamOpener lebt nur im aktuellen Sandbox-Lauf. Die Laufwandzeit und
// Tokenfrist stecken im Kontext. Der Geräteclient hat keine Gesamtfrist.
type streamOpener struct {
	api   *API
	token string
}

func (o *streamOpener) Open(ctx context.Context, body []byte) (*http.Response, error) {
	a := o.api
	if a.Contract() != ServerContract || a.revoked.Load() || a.token == "" || o.token == "" {
		return nil, ErrProtocol
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.base+"etl/stream", bytes.NewReader(body))
	if err != nil {
		return nil, ErrProtocol
	}
	req.Header.Set("Authorization", "Bearer "+a.token)
	req.Header.Set("X-Jnpt-Run-Token", o.token)
	req.Header.Set("X-Jnpt-Desktop-Contract", strconv.Itoa(a.Contract()))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/x-ndjson")
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := a.http.Do(req)
	if err != nil {
		if resp != nil && resp.StatusCode/100 == 3 {
			return nil, etl.ErrRedirect
		}
		return nil, ErrProtocol
	}
	// Response.Request und fremde Header bleiben beim Adapter.
	h := make(http.Header)
	for _, key := range []string{"Content-Type", "Retry-After"} {
		h.Set(key, resp.Header.Get(key))
	}
	return &http.Response{StatusCode: resp.StatusCode, Header: h, Body: resp.Body}, nil
}

// Separater Speichertransport für den Linux-Läufer (#2067).
var errBucketZiel = errors.New("Speicherziel gesperrt")

// Control sieht nach der Auflösung jeden einzelnen Verbindungsversuch.
func bucketControl(_, address string, _ syscall.RawConn) error {
	a, err := netip.ParseAddrPort(address)
	ip := a.Addr().Unmap().WithZone("")
	if err != nil || ip.IsLoopback() ||
		netip.MustParsePrefix("0.0.0.0/8").Contains(ip) ||
		netip.MustParsePrefix("169.254.0.0/16").Contains(ip) ||
		netip.MustParsePrefix("224.0.0.0/4").Contains(ip) ||
		// Unspezifiziert und die alte IPv4-kompatible Schreibweise ::127.0.0.1.
		netip.MustParsePrefix("::/96").Contains(ip) ||
		netip.MustParsePrefix("fe80::/10").Contains(ip) ||
		netip.MustParsePrefix("ff00::/8").Contains(ip) ||
		ip == netip.MustParseAddr("fd00:ec2::254") || ip == netip.MustParseAddr("100.100.100.200") {
		return errBucketZiel
	}
	return nil
}

type bucketFactory func(string) *http.Client

// *url.Error enthält die Signatur. Den Text schon an der HTTP-Grenze
// ersetzen und die Ursache nur für errors.Is/As erhalten.
func bucketDo(client *http.Client, req *http.Request) (*http.Response, error) {
	resp, err := client.Do(req)
	if err != nil {
		// net/http lässt angefangene Dials für weitere Requests laufen.
		// Dieser Transport gehört ausschließlich dem abgebrochenen GET.
		client.CloseIdleConnections()
		return nil, &netzFehler{err}
	}
	return resp, nil
}

func bucketClient(target string) *http.Client {
	d := net.Dialer{Timeout: 10 * time.Second, Control: bucketControl}
	tr := &http.Transport{
		DisableKeepAlives: true, DisableCompression: true,
		TLSHandshakeTimeout: 10 * time.Second, ResponseHeaderTimeout: 15 * time.Second,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if addr != target {
				return nil, errBucketZiel
			}
			return d.DialContext(ctx, network, addr)
		},
	}
	return &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func bucketBereich(r *http.Response, size int64) bool {
	want := "bytes 0-" + strconv.FormatInt(size-1, 10) + "/" + strconv.FormatInt(size, 10)
	return r.StatusCode == http.StatusPartialContent && len(r.Header.Values("Content-Range")) == 1 &&
		r.Header.Get("Content-Range") == want && (r.ContentLength < 0 || r.ContentLength == size)
}

func hostKey(h string) string {
	if ip, e := netip.ParseAddr(h); e == nil {
		return ip.Unmap().String()
	}
	return strings.ToLower(strings.TrimRight(h, "."))
}

func (f bucketFactory) get(ctx context.Context, gateway string, v objektURL, idle time.Duration) (io.ReadCloser, int64, string) {
	u, err := url.Parse(v.URL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || hostKey(u.Hostname()) == hostKey(gateway) {
		return nil, 0, frame.ObjektVertrag
	}
	rng := v.Kopf["Range"]
	if rng != "bytes=0-"+strconv.FormatInt(v.Laenge-1, 10) {
		return nil, 0, frame.ObjektVertrag
	}
	port := u.Port()
	if port == "" {
		port = "443"
	}
	ctx, cancel := context.WithCancel(ctx)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.URL, nil)
	if err != nil {
		cancel()
		return nil, 0, frame.ObjektVertrag
	}
	req.Header.Set("Range", rng)
	req.Header.Set("If-Match", v.Kopf["If-Match"])
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := bucketDo(f(net.JoinHostPort(u.Hostname(), port)), req)
	if err != nil {
		cancel()
		return nil, 0, frame.ObjektAbgebrochen
	}
	if !bucketBereich(resp, v.Laenge) {
		cancel()
		resp.Body.Close()
		return nil, 0, frame.ObjektAbgebrochen
	}
	return &bucketBody{resp.Body, ctx, cancel, time.AfterFunc(idle, cancel), idle, v.Laenge}, v.Laenge, frame.ObjektOK
}

// Die Pause bis zum nächsten objekt_next zählt ebenfalls als Stillstand.
type bucketBody struct {
	body   io.ReadCloser
	ctx    context.Context
	cancel context.CancelFunc
	timer  *time.Timer
	idle   time.Duration
	rest   int64
}

func (b *bucketBody) Read(p []byte) (int, error) {
	if b.ctx.Err() != nil {
		return 0, io.ErrClosedPipe
	}
	n, err := b.body.Read(p)
	// Bei fester Content-Length meldet net/http ein vorzeitiges Ende
	// als UnexpectedEOF. Nur solange noch Bytes fehlen, darf der
	// Laufkern das wie ein zu kurzes Ende eines Chunked-Streams prüfen.
	if err == io.ErrUnexpectedEOF && int64(n) < b.rest {
		err = io.EOF
	}
	if b.ctx.Err() != nil || err != nil && err != io.EOF || int64(n) > b.rest {
		return 0, io.ErrClosedPipe
	}
	if n > 0 {
		b.rest -= int64(n)
		b.timer.Reset(b.idle)
	}
	return n, err
}

func (b *bucketBody) Close() error {
	b.timer.Stop()
	b.cancel()
	return b.body.Close()
}
