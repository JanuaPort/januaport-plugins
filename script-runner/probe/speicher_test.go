//go:build docker

// Speicher des vermittlers unter acht größten Läufen (JanuaPort/januaport#2321,
// SEC A6): größter Pin-Ordner, größte Eingabe und Werkzeugantworten an der
// Grenze, alle acht zugleich und unter den Grenzen der ausgelieferten Compose.
// Die Sonde meldet den Höchstwert und verlangt, dass der vermittler durchhält
// und alle acht Ergebnisse ankommen. Ausgabe je 16 MiB (die größte Ausgabe
// eines Laufs) als schlichter Text und in den zwei ungünstigsten Formen: die
// Ausgabe-Schleuse liefert sie nacheinander aus (doc/plaetze.md).
package probe

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	grossAusgabe = 16 << 20
	grossAntwort = 8<<20 - 16<<10
	grossEingabe = 250_000
	grossLaeufe  = 8
)

// addGrossFixture füllt den Pin-Ordner "gross" bis knapp an die 4-MiB-Grenze;
// die Füllung entsteht erst hier, nicht im Repository.
func addGrossFixture(repo string) error {
	dir := filepath.Join(repo, "gross")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "fuellung.bin"), bytes.Repeat([]byte("jnpt-messung\n"), (4<<20-16<<10)/13), 0o644)
}

func addGrossTool(server *mcp.Server) {
	antwort := strings.Repeat("a", grossAntwort)
	server.AddTool(&mcp.Tool{Name: "gross_antwort", InputSchema: map[string]any{"type": "object"}},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: antwort}}}, nil
		})
}

func grosserLauf(marke, art string, ausgabe int) (string, int, error) {
	h := http.Header{}
	h.Set("Authorization", "Bearer "+runtimeKey)
	h.Set("X-Jnpt-Run-Token", runToken)
	h.Set("X-Jnpt-Run-Id", runID)
	h.Set("X-Jnpt-Pin-Commit", commit)
	h.Set("X-Jnpt-Run-Parallel", "1")
	h.Set("X-Jnpt-Run-Limits", "wall_s=300;output_bytes="+strconv.Itoa(ausgabe)+";tool_calls=10")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "probe-gateway", Version: "0"}, nil)
	s, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:   mediatorURL(project),
		HTTPClient: &http.Client{Transport: headerRT{h: h}},
	}, nil)
	if err != nil {
		return "", 0, err
	}
	defer s.Close()
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "gross", Arguments: map[string]any{
		"marke": marke, "art": art, "bytes": ausgabe, "fuell": strings.Repeat("e", grossEingabe),
	}})
	if err != nil {
		return "", 0, err
	}
	b, _ := json.Marshal(res.Meta["januaport.ai/run"])
	gekommen := 0
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			gekommen += len(tc.Text)
		}
	}
	var meta struct {
		End      string `json:"end"`
		Detail   string `json:"detail"`
		BytesOut int    `json:"bytes_out"`
	}
	_ = json.Unmarshal(b, &meta)
	// Gezählt wird, was beim Aufrufer ankommt, nicht was der vermittler meldet.
	return strings.TrimSuffix(meta.End+"/"+meta.Detail, "/"), min(meta.BytesOut, gekommen), nil
}

func speicherHoechstwert(t *testing.T, container string) int {
	t.Helper()
	out := must(t, "docker", "exec", container, "sh", "-c",
		"cat /sys/fs/cgroup/memory.peak 2>/dev/null || cat /sys/fs/cgroup/memory/memory.max_usage_in_bytes")
	n, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil {
		t.Fatalf("Höchstwert unlesbar: %q", out)
	}
	return n >> 20
}

func TestVermittlerSpeicherUnterAchtGroesstenLaeufen(t *testing.T) {
	container := project + "-script-runner-1"
	for _, art := range []string{"text", "escape", "zahlen"} {
		t.Run(art, func(t *testing.T) {
			// Frischer Container je Art: Der Höchstwert zählt ab hier.
			must(t, "docker", "restart", container)
			if err := waitAllReady(3 * time.Minute); err != nil {
				t.Fatal(err)
			}
			alleGeschlossen(t)
			type ergebnis struct {
				end   string
				bytes int
				err   error
			}
			fertig := make(chan ergebnis, grossLaeufe)
			for i := range grossLaeufe {
				go func() {
					var e ergebnis
					e.end, e.bytes, e.err = grosserLauf(isoMarke("gross"+strconv.Itoa(i)), art, grossAusgabe)
					fertig <- e
				}()
			}
			iso.sammeln(t, grossLaeufe)
			iso.freigeben()
			start := time.Now()
			var erstes time.Duration
			for i := range grossLaeufe {
				e := <-fertig
				if i == 0 {
					erstes = time.Since(start)
				}
				if e.err != nil || e.end != "ok" || e.bytes < grossAusgabe-128 {
					t.Errorf("Lauf: %s, %d Byte, %v", e.end, e.bytes, e.err)
				}
			}
			t.Logf("A6 %s, 8 × 16 MiB: erstes Ergebnis nach %.1f s, alle acht nach %.1f s; Höchstwert des vermittlers %d MiB",
				art, erstes.Seconds(), time.Since(start).Seconds(), speicherHoechstwert(t, container))
			state := strings.TrimSpace(must(t, "docker", "inspect", "-f", "{{.RestartCount}} {{.State.OOMKilled}}", container))
			if state != "0 false" {
				logs := must(t, "docker", "logs", "--tail", "60", container)
				t.Errorf("vermittler hat nicht durchgehalten: %s\n%.4000s", state, logs)
			}
		})
	}
}
