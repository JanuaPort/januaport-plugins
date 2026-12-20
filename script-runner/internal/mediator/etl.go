package mediator

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/januaport/januaport-plugins/laufkern/etl"
	"github.com/januaport/januaport-plugins/script-runner/internal/contract"
)

// ETL-Rohstrom (Vertragsfassung 3, JanuaPort/januaport#1215 P2).
//
// Ein Skript in der Sandbox (ohne Netz) ruft januaport.etl_stream() auf. Der
// vermittler macht den HTTP-Aufruf POST /api/etl/stream des Kerns mit dem
// Lauf-Token und reicht den Körper stückweise (Pull) über Weg C weiter.
//
// Die Pull-Sitzung und die Auswertung des Endsatzes liegen in laufkern/etl.

const (
	// etlPath ist fest; er kommt nie aus der Eingabe (SEC E5).
	etlPath        = "/api/etl/stream"
	healthPath     = "/healthz"
	healthMaxBytes = 4 << 10 // /healthz ist knapp
	etlHeaderWait  = 60 * time.Second
)

var errRedirect = etl.ErrRedirect

// etlClient ist der einzige HTTP-Client für den Strom und die Versionsabfrage
// (Hygiene: TestNoDownloadClientInSource). SEC E5: keine Umleitung, keine
// Proxy-Umgebung, fester Pfad, das Token nur im Authorization-Header.
type etlClient struct {
	base string
	http *http.Client
}

func newETLClient(base string) *etlClient {
	transport := &http.Transport{
		Proxy:                 nil,
		DisableCompression:    true,
		DialContext:           (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
		ResponseHeaderTimeout: etlHeaderWait,
		MaxIdleConns:          2,
		IdleConnTimeout:       30 * time.Second,
	}
	return &etlClient{
		base: strings.TrimRight(base, "/"),
		http: &http.Client{
			Transport:     transport,
			CheckRedirect: func(*http.Request, []*http.Request) error { return errRedirect },
		},
	}
}

// etlOpener bindet das Token an genau einen Lauf.
type etlOpener struct {
	client *etlClient
	token  string
}

func (o etlOpener) Open(ctx context.Context, body []byte) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.client.base+etlPath, bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("etl: ungültige Anfrage")
	}
	req.Header.Set("Authorization", "Bearer "+o.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/x-ndjson")
	resp, err := o.client.http.Do(req)
	if errors.Is(err, errRedirect) {
		return nil, errRedirect
	}
	if err != nil {
		return nil, errors.New("etl: Anfrage fehlgeschlagen")
	}
	// Response.Request enthält den Bearer. Nur die beiden benötigten Header
	// und den Lesestrom an den Laufkern weitergeben.
	h := make(http.Header)
	for _, key := range []string{"Content-Type", "Retry-After"} {
		h.Set(key, resp.Header.Get(key))
	}
	return &http.Response{StatusCode: resp.StatusCode, Header: h, Body: resp.Body}, nil
}

// coreVersion liest `version` aus /healthz des Kerns. Alles, was nicht eindeutig
// ein Text ist, gilt als unlesbar (ok=false); die Versionsfassung wählt dann
// contract.ForCoreVersion (Rückfall, E4).
func (c *etlClient) coreVersion(ctx context.Context) (string, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+healthPath, nil)
	if err != nil {
		return "", false
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return "", false
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", false
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, healthMaxBytes))
	if err != nil {
		return "", false
	}
	var h struct {
		Version json.RawMessage `json:"version"`
	}
	if json.Unmarshal(body, &h) != nil {
		return "", false
	}
	var v string
	if json.Unmarshal(h.Version, &v) != nil {
		return "", false
	}
	return v, true
}

// coreProbe hält die gewählte Vertragsfassung. Er fragt den Kern regelmäßig;
// bis zur ersten lesbaren Antwort und bei jedem Fehler gilt Fassung 2.
type coreProbe struct {
	client   *etlClient
	interval time.Duration
	log      *slog.Logger

	mu       sync.Mutex
	selected int
}

func newCoreProbe(client *etlClient, interval time.Duration, log *slog.Logger) *coreProbe {
	return &coreProbe{client: client, interval: interval, log: log, selected: contract.LegacyVersion}
}

func (p *coreProbe) version() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.selected
}

func (p *coreProbe) probe(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	want := contract.LegacyVersion
	if v, ok := p.client.coreVersion(ctx); ok {
		want = contract.ForCoreVersion(v)
	}
	p.mu.Lock()
	changed := p.selected != want
	p.selected = want
	p.mu.Unlock()
	if changed {
		// Nur die gewählte Fassung, nie der Text des Kerns.
		p.log.Info("vertragsfassung", "contract", want)
	}
}

func (p *coreProbe) run(ctx context.Context) {
	t := time.NewTicker(p.interval)
	defer t.Stop()
	for {
		p.probe(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (m *Mediator) contractVersion() int { return m.core.version() }
