//go:build docker

// Speicher des vermittlers unter größten Läufen auf allen Plätzen
// (JanuaPort/januaport#2321 SEC A6, #2346 SEC N2): größter Pin-Ordner, größte
// Eingabe und Werkzeugantworten an der Grenze, alle zugleich und unter den
// Grenzen der Compose (ausgeliefert oder mit P2_PLAETZE erzeugt).
// Die Sonde verlangt, dass der vermittler durchhält, alle Ergebnisse ankommen
// und mindestens 15 % bis mem_limit frei bleiben (R2). Ausgabe je 16 MiB (die größte Ausgabe
// eines Laufs) als schlichter Text und in den zwei ungünstigsten Formen: die
// Ausgabe-Schleuse liefert sie nacheinander aus (doc/plaetze.md).
package probe

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	grossAusgabe = 16 << 20
	grossAntwort = 8<<20 - 16<<10
	grossEingabe = 250_000
)

// grossLaeufe sind die gleichzeitigen größten Läufe: P2_LAEUFE, sonst je Platz
// einer.
var grossLaeufe = envZahl("P2_LAEUFE", plaetze)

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

// abtaster läuft im Behälter des vermittlers und liest alle 10 ms, was seine
// cgroup außer Dateicache belegt (cgroup v1 und v2): Das kann der Kernel bei
// Knappheit nicht freimachen. Daneben die Zahl seiner Prozesse und Threads. Er
// zählt sich selbst mit (wenige MiB, vorsichtig) und endet mit seiner Eingabe.
const abtaster = `
import os, select, sys
v1 = "/sys/fs/cgroup/memory/"
if os.path.exists(v1 + "memory.usage_in_bytes"):
    stand, stat, felder = v1 + "memory.usage_in_bytes", v1 + "memory.stat", ("total_inactive_file", "total_active_file")
else:
    v2 = "/sys/fs/cgroup/"
    stand, stat, felder = v2 + "memory.current", v2 + "memory.stat", ("inactive_file", "active_file")
def lies():
    with open(stand) as f:
        belegt = int(f.read())
    with open(stat) as f:
        werte = dict(z.split() for z in f)
    return belegt - sum(int(werte[k]) for k in felder)
def pids():
    for p in ("/sys/fs/cgroup/pids/pids.current", "/sys/fs/cgroup/pids.current"):
        if os.path.exists(p):
            with open(p) as f:
                return int(f.read())
    return 0
hoechst, faeden = lies(), pids()
print("bereit", flush=True)
while not select.select([sys.stdin], [], [], 0.01)[0]:
    hoechst, faeden = max(hoechst, lies()), max(faeden, pids())
print(hoechst, faeden)
`

// abtasten startet den abtaster; der Aufruf der Rückgabe beendet ihn und
// liefert den Höchstwert in Byte und protokolliert die höchste Zahl der Threads.
func abtasten(t *testing.T, container string) func() int {
	t.Helper()
	cmd := exec.Command("docker", "exec", "-i", container, "python3", "-I", "-c", abtaster)
	ein, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	aus, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	zeilen := bufio.NewScanner(aus)
	if !zeilen.Scan() || zeilen.Text() != "bereit" {
		t.Fatalf("Abtaster startet nicht: %q", zeilen.Text())
	}
	return func() int {
		t.Helper()
		_ = ein.Close()
		defer func() { _ = cmd.Wait() }()
		if !zeilen.Scan() {
			// Mit dem vermittler gestorben; der Neustart wird eigens geprüft.
			t.Log("Abtaster ohne Wert")
			return 0
		}
		var n, faeden int
		if _, err := fmt.Sscan(zeilen.Text(), &n, &faeden); err != nil {
			t.Fatalf("Abtastwert unlesbar: %q", zeilen.Text())
		}
		t.Logf("höchstens %d Prozesse und Threads im vermittler", faeden)
		return n
	}
}

func zahl(t *testing.T, args ...string) int {
	t.Helper()
	out := must(t, "docker", args...)
	n, err := strconv.Atoi(strings.TrimSpace(out))
	if err != nil {
		t.Fatalf("Zahl unlesbar: %q", out)
	}
	return n
}

// pruefeSpeicher meldet den abgetasteten Höchstwert und den der cgroup (mit
// Dateicache) und verlangt 15 % Abstand bis mem_limit.
func pruefeSpeicher(t *testing.T, container, was string, ohneCache int) {
	t.Helper()
	grenze := zahl(t, "inspect", "-f", "{{.HostConfig.Memory}}", container)
	cgroup := zahl(t, "exec", container, "sh", "-c",
		"cat /sys/fs/cgroup/memory.peak 2>/dev/null || cat /sys/fs/cgroup/memory/memory.max_usage_in_bytes")
	t.Logf("%s: Höchstwert des vermittlers %d MiB ohne Dateicache (%d %% von %d MiB), cgroup %d MiB",
		was, ohneCache>>20, 100*ohneCache/grenze, grenze>>20, cgroup>>20)
	if ohneCache > grenze/100*85 {
		t.Errorf("%s: weniger als 15 %% frei: %d von %d MiB belegt", was, ohneCache>>20, grenze>>20)
	}
}

func pruefeDurchgehalten(t *testing.T, container string) {
	t.Helper()
	state := strings.TrimSpace(must(t, "docker", "inspect", "-f", "{{.RestartCount}} {{.State.OOMKilled}}", container))
	if state != "0 false" {
		logs := must(t, "docker", "logs", "--tail", "60", container)
		t.Errorf("vermittler hat nicht durchgehalten: %s\n%.4000s", state, logs)
	}
}

// frischerVermittler startet ihn neu (die Höchstwerte zählen ab hier) und
// wartet, bis sich alle Plätze beim neuen Prozess gemeldet haben.
func frischerVermittler(t *testing.T, container string) {
	t.Helper()
	must(t, "docker", "restart", container)
	seit := strings.TrimSpace(must(t, "docker", "inspect", "-f", "{{.State.StartedAt}}", container))
	if err := waitAllReady(3 * time.Minute); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(90 * time.Second)
	for {
		logs := must(t, "docker", "logs", "--since", seit, container)
		n := 0
		for i := 1; i <= plaetze; i++ {
			if strings.Contains(logs, fmt.Sprintf("platz=%d ", i)) {
				n++
			}
		}
		if n == plaetze {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("nach dem Neustart nur %d Plätze gemeldet", n)
		}
		time.Sleep(time.Second)
	}
}

func TestVermittlerSpeicherUnterGroesstenLaeufen(t *testing.T) {
	container := project + "-script-runner-1"
	for _, art := range []string{"text", "escape", "zahlen"} {
		t.Run(art, func(t *testing.T) {
			// Die Probe selbst hält die Ergebnisse der vorigen Runde; der
			// Speicherschutz zählt sie mit, bis sie an den Rechner zurückgehen.
			debug.FreeOSMemory()
			frischerVermittler(t, container)
			hoechst := abtasten(t, container)
			type ergebnis struct {
				end   string
				bytes int
				err   error
			}
			fertig := make(chan ergebnis, grossLaeufe)
			for i := range grossLaeufe {
				go func() {
					var e ergebnis
					var busy int
					err := solangeBusy(func() (string, error) {
						var err error
						e.end, e.bytes, err = grosserLauf(isoMarke("gross"+strconv.Itoa(i)), art, grossAusgabe)
						if e.end == "busy" {
							if busy++; busy == 1 {
								t.Logf("busy, der Rechner hat %d MiB verfügbar", verfuegbarMiB())
							}
						}
						return e.end, err
					})
					e.err = err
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
			t.Logf("A6 %s, %d × 16 MiB: erstes Ergebnis nach %.1f s, alle nach %.1f s",
				art, grossLaeufe, erstes.Seconds(), time.Since(start).Seconds())
			pruefeSpeicher(t, container, "A6 "+art, hoechst())
			pruefeDurchgehalten(t, container)
		})
	}
}

// R1: Wellen größter Ergebnisse, während die vorigen noch auf die Auslieferung
// warten. Der vermittler hält durch, kein Aufruf verliert die Verbindung; busy
// ist erlaubt und wird wiederholt.
func TestVermittlerSpeicherUnterWellen(t *testing.T) {
	const wellen = 5
	container := project + "-script-runner-1"
	frischerVermittler(t, container)
	// Kein Lauf wartet im Gateway: jeder wird sofort freigegeben.
	ende := make(chan struct{})
	defer close(ende)
	go func() {
		for {
			select {
			case <-iso.angemeldet:
				iso.freigeben()
			case <-ende:
				return
			}
		}
	}()
	hoechst := abtasten(t, container)
	start := time.Now()
	var busy atomic.Int64
	var offen sync.WaitGroup
	for welle := range wellen {
		for i := range grossLaeufe {
			offen.Add(1)
			go func() {
				defer offen.Done()
				for {
					end, n, err := grosserLauf(isoMarke(fmt.Sprintf("welle%d-%d", welle, i)), "escape", grossAusgabe)
					if err == nil && end == "busy" && time.Since(start) < 10*time.Minute {
						busy.Add(1)
						time.Sleep(200 * time.Millisecond)
						continue
					}
					if err != nil || end != "ok" || n < grossAusgabe-128 {
						t.Errorf("Welle %d, Lauf %d: %q, %d Byte, %v", welle+1, i+1, end, n, err)
					}
					return
				}
			}()
		}
		time.Sleep(3 * time.Second)
	}
	offen.Wait()
	t.Logf("R1: %d Wellen zu %d, escape je 16 MiB, in %.0f s, %d-mal busy",
		wellen, grossLaeufe, time.Since(start).Seconds(), busy.Load())
	pruefeSpeicher(t, container, "R1 Wellen", hoechst())
	pruefeDurchgehalten(t, container)
}

// verfuegbarMiB ist MemAvailable des Rechners, wie es der Speicherschutz liest.
func verfuegbarMiB() int {
	b, _ := os.ReadFile("/proc/meminfo")
	for line := range strings.Lines(string(b)) {
		if f := strings.Fields(line); len(f) == 3 && f[0] == "MemAvailable:" {
			kb, _ := strconv.Atoi(f[1])
			return kb / 1024
		}
	}
	return 0
}
