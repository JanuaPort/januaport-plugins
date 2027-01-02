package mediator

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/januaport/januaport-plugins/script-runner/internal/contract"
)

// JanuaPort/januaport#2371: 1000 Zeitpläne je Läufer.

// Der Läufer meldet die Zahl immer, auch ohne Zeitpläne: Fehlt sie, hält der Kern ihn
// für einen Läufer, der nur 20 kennt.
func TestMaxSchedulesReportedAtAdapter(t *testing.T) {
	e := newEnv(t, nil)
	raw, _ := json.Marshal(e.listTools().Meta[contract.MetaRunner])
	var runner map[string]json.RawMessage
	if err := json.Unmarshal(raw, &runner); err != nil {
		t.Fatal(err)
	}
	if got := string(runner["max_schedules"]); got != "1000" {
		t.Fatalf("max_schedules = %q: %s", got, raw)
	}
	// JanuaPort/januaport#2377: Ohne diese Meldung weist der Kern Server-Pläne unter 5 Minuten ab.
	if got := string(runner["min_interval_minutes"]); got != "1" {
		t.Fatalf("min_interval_minutes = %q: %s", got, raw)
	}
}

// bodyCounter hält die größte Antwort fest, die über die Leitung kam.
type bodyCounter struct {
	base    http.RoundTripper
	mu      sync.Mutex
	largest int
}

func (c *bodyCounter) RoundTrip(r *http.Request) (*http.Response, error) {
	res, err := c.base.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}
	_ = res.Body.Close()
	c.mu.Lock()
	c.largest = max(c.largest, len(body))
	c.mu.Unlock()
	res.Body = io.NopCloser(bytes.NewReader(body))
	return res, nil
}

// Die ganze HTTP-Antwort mit 1000 Zeitplänen längster Namen bleibt unter 1 MiB.
func TestToolsListWithThousandSchedulesFitsCoreResponseCap(t *testing.T) {
	e := newEnv(t, nil)
	rows := make([]string, 0, 1000)
	for i := 0; i < 1000; i++ {
		rows = append(rows, scheduleRow(fmt.Sprintf("%048d", i), strings.Repeat("p", 48), strings.Repeat("a", 64), "0 8 * * *", "UTC", false))
	}
	e.writeSchedules(rows...)
	waitUntil(t, 10*time.Second, "1000 Zeitpläne gemeldet", func() bool {
		list, _ := e.schedules()
		return len(list) == 1000
	})
	counter := &bodyCounter{base: http.DefaultTransport}
	h := http.Header{}
	h.Set("Authorization", "Bearer "+testKey)
	client := mcp.NewClient(&mcp.Implementation{Name: "test-gateway", Version: "0"}, nil)
	session, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint: e.srv.URL + "/mcp", HTTPClient: &http.Client{Transport: headerRT{h: h, base: counter}},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close() }()
	if _, err := session.ListTools(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	t.Logf("größte Antwort: %d Byte", counter.largest)
	if counter.largest < 100<<10 || counter.largest >= 1<<20 {
		t.Fatalf("%d Byte", counter.largest)
	}
}

// Bei unverändertem Inhalt wird nicht neu geparst (die Datei wird alle 2 s gelesen). Ein
// erneutes Parsen gäbe neue Cron-Objekte, die Einträge wären dann ungleich.
func TestSchedulesParsedOnlyWhenContentChanges(t *testing.T) {
	var logs syncBuffer
	dir := t.TempDir()
	// Ohne Serve: readSchedules läuft hier nur aus dem Test, wie sonst nur aus pollLoop.
	m, err := New(Config{SocketPath: "unused", KeyDir: dir, StoreDir: t.TempDir(), GatewayURL: "http://jnpt:8484", Logger: slog.New(slog.NewTextHandler(&logs, nil))})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "schedules.json")
	row := func(name string) string {
		return scheduleRow(name, "quick", strings.Repeat("3", 40), "0 8 * * *", "UTC", true)
	}
	write := func(data string) {
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	valid := `{"version":1,"schedules":[` + row("a") + `]}`

	write(valid)
	first := m.readSchedules()
	again := m.readSchedules()
	if len(first) != 1 || len(again) != 1 || first[0] != again[0] {
		t.Fatalf("unveränderter Inhalt neu geparst oder verloren: %v %v", first, again)
	}
	// External setzt der Abgleich je Eintrag; das darf den Zwischenstand nicht verändern.
	again[0].External = true
	if third := m.readSchedules(); third[0].External {
		t.Fatal("Änderung am Ergebnis wirkt in den Zwischenstand")
	}

	write(`{"version":1,"schedules":[` + row("b") + `]}`)
	if got := m.readSchedules(); len(got) != 1 || got[0].Name != "b" {
		t.Fatalf("geänderter Inhalt: %v", got)
	}

	write(`{"version":1,`)
	for range 2 {
		if got := m.readSchedules(); len(got) != 0 {
			t.Fatalf("ungültig liefert %v", got)
		}
	}
	if n := strings.Count(logs.String(), codeSchedulesInvalid); n != 1 {
		t.Fatalf("Code %d-mal geloggt", n)
	}

	write(valid)
	if got := m.readSchedules(); len(got) != 1 || got[0].Name != "a" {
		t.Fatalf("nach dem Fehler: %v", got)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if got := m.readSchedules(); len(got) != 0 {
		t.Fatalf("ohne Datei: %v", got)
	}
	write(valid)
	if got := m.readSchedules(); len(got) != 1 {
		t.Fatalf("wieder da: %v", got)
	}
}
