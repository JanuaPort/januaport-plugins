package runner

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// JanuaPort/januaport#2370: Speicher des Läufers bei 15 gleichzeitigen Läufen mit großen
// Antworten. Das ist die Zahl, die die Compose mit mem_limit 1g meldet. Nur ein
// Messwert, keine Prüfung; er läuft nicht mit `go test ./...`:
//
//	go test -run '^$' -bench Speicher -benchtime 1x ./internal/runner/
//
// Der Läufer läuft in einem eigenen Prozess (dieses Testbinary), damit der Ersatz-Kern
// nicht mitzählt. Gemessen wird der Höchstwert des belegten Arbeitsspeichers (VmHWM) und
// des Heaps, mit dem Speicherbereiniger in seiner Standardeinstellung wie im Container.

const (
	messKernEnv = "JNPT_SPEICHER_KERN"
	messKeyEnv  = "JNPT_SPEICHER_KEY"

	messLaeufe = 15
	// Je Lauf vier Werkzeugergebnisse und eine Schlussantwort, zusammen je knapp 4 MiB.
	messSchritte     = 4
	messErgebnisByte = 1000 << 10
	messAntwortByte  = 3900 << 10
)

func TestMain(m *testing.M) {
	if gateway := os.Getenv(messKernEnv); gateway != "" {
		messKind(gateway, os.Getenv(messKeyEnv))
		return
	}
	os.Exit(m.Run())
}

// messKind dient als Läufer, bis die Standardeingabe schließt, und meldet dann die Höchstwerte.
func messKind(gateway, keyFile string) {
	r, err := New(Config{GatewayURL: gateway, KeyFile: keyFile, Log: io.Discard})
	if err != nil {
		os.Exit(2)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		os.Exit(2)
	}
	var mu sync.Mutex
	var heapPeak uint64
	sample := func() {
		var stats runtime.MemStats
		runtime.ReadMemStats(&stats)
		mu.Lock()
		heapPeak = max(heapPeak, stats.HeapInuse)
		mu.Unlock()
	}
	go func() {
		for {
			sample()
			time.Sleep(2 * time.Millisecond)
		}
	}()
	go func() { _ = (&http.Server{Handler: r.Handler(), ReadHeaderTimeout: 10 * time.Second}).Serve(listener) }()
	fmt.Println(listener.Addr().String())
	_, _ = io.Copy(io.Discard, os.Stdin)
	sample()
	mu.Lock()
	defer mu.Unlock()
	fmt.Println(peakRSS(), heapPeak)
}

func peakRSS() uint64 {
	status, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(status), "\n") {
		if rest, ok := strings.CutPrefix(line, "VmHWM:"); ok {
			kib, _ := strconv.ParseUint(strings.Fields(rest)[0], 10, 64)
			return kib << 10
		}
	}
	return 0
}

// messGateway ist der Ersatz-Kern: große Werkzeugergebnisse, und die große Schlussantwort
// erst, wenn alle Läufe sie erwarten, damit alle Historien zugleich im Speicher liegen.
type messGateway struct {
	protocol string
	mu       sync.Mutex
	steps    map[string]int
	waiting  int
	all      chan struct{}
}

func (g *messGateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.URL.Path == ModelPath {
		_, _ = io.Copy(io.Discard, r.Body)
		g.model(w, r.Header.Get("Authorization"))
		return
	}
	var rpc struct {
		ID     json.RawMessage
		Method string
	}
	if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&rpc) != nil || len(rpc.ID) == 0 {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	result := `{}`
	switch rpc.Method {
	case "initialize":
		result = `{"protocolVersion":"2026-07-28","capabilities":{"tools":{}},"serverInfo":{"name":"fake-core","version":"1"}}`
	case "tools/list":
		result = `{"tools":[{"name":"erp_list_things","description":"Lists things.","inputSchema":{"type":"object"}}]}`
	case "tools/call":
		result = string(textResult(messErgebnisByte))
	}
	_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":%s}`, rpc.ID, result)
}

func (g *messGateway) model(w http.ResponseWriter, run string) {
	g.mu.Lock()
	g.steps[run]++
	step := g.steps[run]
	last := step > messSchritte
	if last {
		if g.waiting++; g.waiting == messLaeufe {
			close(g.all)
		}
	}
	g.mu.Unlock()
	id := fmt.Sprintf("call_%d", step)
	var text string
	if last {
		<-g.all
		text = strings.Repeat("y", messAntwortByte)
	}
	switch {
	case g.protocol == "openai" && last:
		openAIReply(w, `{"role":"assistant","content":"`+text+`"}`, "stop")
	case g.protocol == "openai":
		openAIReply(w, `{"role":"assistant","content":null,"tool_calls":[`+openAIUse(id, `{}`)+`]}`, "tool_calls")
	case g.protocol == protocolOpenAIResponses && last:
		responsesReply(w, "completed", "null", `{"id":"msg_1","type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"`+text+`","annotations":[]}]}`, 1)
	case g.protocol == protocolOpenAIResponses:
		responsesReply(w, "completed", "null", respCall(step, `{}`), 1)
	case last:
		modelReply(w, `[{"type":"text","text":"`+text+`"}]`, "end_turn")
	default:
		modelReply(w, `[{"type":"tool_use","id":"`+id+`","name":"erp_list_things","input":{}}]`, "tool_use")
	}
}

func BenchmarkSpeicherGleichzeitigeLaeufe(b *testing.B) {
	if runtime.GOOS != "linux" {
		b.Skip("liest /proc/self/status")
	}
	for _, protocol := range []string{"anthropic", "openai", protocolOpenAIResponses} {
		b.Run(protocol, func(b *testing.B) {
			var rss, heap uint64
			for b.Loop() {
				r, h := messeLaeufe(b, protocol)
				rss, heap = max(rss, r), max(heap, h)
			}
			b.ReportMetric(float64(rss)/(1<<20), "MiB-RSS")
			b.ReportMetric(float64(heap)/(1<<20), "MiB-Heap")
		})
	}
}

// messeLaeufe startet den Läufer als Kindprozess, ruft messLaeufe-mal zugleich run_agent
// und liefert den Höchstwert von Arbeitsspeicher und Heap.
func messeLaeufe(b *testing.B, protocol string) (uint64, uint64) {
	b.Helper()
	gateway := &messGateway{protocol: protocol, steps: map[string]int{}, all: make(chan struct{})}
	server := httptest.NewServer(gateway)
	defer server.Close()
	key := filepath.Join(b.TempDir(), "runtime-key")
	if err := os.WriteFile(key, []byte("test-runtime-key\n"), 0o600); err != nil {
		b.Fatal(err)
	}
	child := exec.Command(os.Args[0])
	child.Env = append(os.Environ(), messKernEnv+"="+server.URL, messKeyEnv+"="+key)
	stdin, err := child.StdinPipe()
	if err != nil {
		b.Fatal(err)
	}
	stdout, err := child.StdoutPipe()
	if err != nil {
		b.Fatal(err)
	}
	if err := child.Start(); err != nil {
		b.Fatal(err)
	}
	defer func() { _ = child.Process.Kill(); _, _ = child.Process.Wait() }()
	lines := bufio.NewReader(stdout)
	address, err := lines.ReadString('\n')
	if err != nil {
		b.Fatal(err)
	}
	endpoint := "http://" + strings.TrimSpace(address) + "/mcp"

	var wg sync.WaitGroup
	for i := range messLaeufe {
		wg.Go(func() {
			if err := messLauf(endpoint, protocol, i); err != nil {
				b.Error(err)
			}
		})
	}
	wg.Wait()
	if err := stdin.Close(); err != nil {
		b.Fatal(err)
	}
	var rss, heap uint64
	if _, err := fmt.Fscan(lines, &rss, &heap); err != nil {
		b.Fatal(err)
	}
	return rss, heap
}

func messLauf(endpoint, protocol string, i int) error {
	arguments := Arguments{Contract: 1, Input: "Messlauf", Instructions: "Messen."}
	arguments.Gateway.MCPPath, arguments.Gateway.ModelPath = MCPPath, ModelPath
	arguments.Limits.Steps, arguments.Limits.ToolCalls, arguments.Limits.WallS = 20, 50, 600
	arguments.Limits.TokensIn, arguments.Limits.TokensOut = 200000, 20000
	arguments.Model.Binding, arguments.Model.ModelID, arguments.Model.Protocol = "mess", "mess", modelProtocol(protocol)
	arguments.Run.ID, arguments.Run.Profile, arguments.Run.Revision = fmt.Sprintf("lauf-%d", i), "mess", 1
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"_meta": map[string]any{"io.modelcontextprotocol/protocolVersion": "2026-07-28", "io.modelcontextprotocol/clientCapabilities": map[string]any{}}, "name": "run_agent", "arguments": arguments}})
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	for name, value := range map[string]string{"Authorization": "Bearer test-runtime-key", "Content-Type": "application/json", "Accept": "application/json, text/event-stream", "MCP-Protocol-Version": "2026-07-28", "Mcp-Method": "tools/call", "Mcp-Name": "run_agent", "X-Jnpt-Run-Id": arguments.Run.ID, "X-Jnpt-Run-Token": fmt.Sprintf("token-%d", i)} {
		req.Header.Set(name, value)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	answer, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	if !bytes.Contains(answer, []byte(`"end":"ok"`)) || len(answer) < messAntwortByte {
		return fmt.Errorf("lauf %d: Status %d, %d Byte: %.300s", i, res.StatusCode, len(answer), answer)
	}
	return nil
}
