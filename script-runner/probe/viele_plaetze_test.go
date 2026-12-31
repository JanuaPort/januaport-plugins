//go:build docker

// Viele Plätze (JanuaPort/januaport#2346): Vorrang des Gateways unter Volllast
// (SEC N3), Lieferzeit vieler Ergebnisse und der Rückweg auf weniger Plätze.
package probe

import (
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ersatzGateway beantwortet jede Anfrage mit rund 20 ms Rechenzeit.
const ersatzGateway = `
import http.server, time
class H(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        ende = time.process_time() + 0.02
        while time.process_time() < ende:
            pass
        self.send_response(200)
        self.end_headers()
        self.wfile.write(b"ok")
    def log_message(self, *a):
        pass
http.server.ThreadingHTTPServer(("0.0.0.0", 8080), H).serve_forever()
`

// antwortzeiten misst die Anfragen an das Ersatz-Gateway über dauer, sortiert.
func antwortzeiten(t *testing.T, url string, dauer time.Duration) []time.Duration {
	t.Helper()
	client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	var zeiten []time.Duration
	for ende := time.Now().Add(dauer); time.Now().Before(ende); time.Sleep(50 * time.Millisecond) {
		start := time.Now()
		res, err := client.Get(url)
		if err != nil {
			t.Fatalf("Gateway antwortet nicht: %v", err)
		}
		_, _ = io.Copy(io.Discard, res.Body)
		_ = res.Body.Close()
		zeiten = append(zeiten, time.Since(start))
	}
	slices.Sort(zeiten)
	return zeiten
}

func stand(z []time.Duration) string {
	return fmt.Sprintf("%d Anfragen, Median %v, p95 %v, höchstens %v", len(z),
		z[len(z)/2].Round(time.Millisecond), z[len(z)*95/100].Round(time.Millisecond), z[len(z)-1].Round(time.Millisecond))
}

// solangeBusy wiederholt einen Aufruf, bis ein Platz frei ist: Nach einem Lauf
// startet eine Sandbox frühestens 10,5 s nach ihrem letzten Start neu.
func solangeBusy(aufruf func() (string, error)) error {
	for ende := time.Now().Add(2 * time.Minute); ; time.Sleep(200 * time.Millisecond) {
		end, err := aufruf()
		if err != nil || end != "busy" || time.Now().After(ende) {
			return err
		}
	}
}

// gleichzeitig: so viele Läufe hält dieser Rechner sicher zugleich (der
// Speicherschutz lässt nicht mehr zu).
func gleichzeitig() int { return envZahl("P2_LAEUFE", min(plaetze, 16)) }

// SEC N3: Rechnen alle Läufe, antwortet ein Dienst neben dem Läufer weiter.
func TestGatewayAntwortetUnterVollast(t *testing.T) {
	waechterBereit(t)
	alleGeschlossen(t)
	name := prefix + "-gateway"
	_, _ = run("docker", "rm", "-f", name)
	t.Cleanup(func() { _, _ = run("docker", "rm", "-f", name) })
	must(t, "docker", "run", "-d", "--name", name, "--network", prefix+"-plugins", "--entrypoint", "python3", image, "-I", "-c", ersatzGateway)
	url := "http://" + name + ":8080/"
	deadline := time.Now().Add(20 * time.Second)
	for {
		res, err := http.Get(url)
		if err == nil {
			_ = res.Body.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(err)
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Logf("ohne Last: %s", stand(antwortzeiten(t, url, 5*time.Second)))

	k := gleichzeitig()
	type ergebnis struct {
		end string
		err error
	}
	fertig := make(chan ergebnis, k)
	for i := range k {
		go func() {
			// 3 s Anlauf und 15 s Messung; die Wandzeit zählt auch das Warten
			// an der Barriere, deshalb höher als die Vorgabe.
			var res *mcp.CallToolResult
			var m map[string]any
			err := solangeBusy(func() (string, error) {
				var err error
				res, m, err = langerAufruf("rechnen", map[string]any{"marke": "r" + strconv.Itoa(i), "sekunden": 20}, true,
					"wall_s=60;output_bytes=1048576;tool_calls=10")
				return fmt.Sprint(m["end"]), err
			})
			e := ergebnis{err: err}
			if err == nil {
				e.end = fmt.Sprint(m["end"], " ", strings.TrimSpace(text(res)))
			}
			fertig <- e
		}()
	}
	iso.sammeln(t, k)
	iso.freigeben()
	time.Sleep(3 * time.Second)
	last := antwortzeiten(t, url, 15*time.Second)
	t.Logf("%d rechnende Läufe auf %d Plätzen: %s", k, plaetze, stand(last))
	if p95 := last[len(last)*95/100]; p95 > time.Second || last[len(last)-1] > 3*time.Second {
		t.Errorf("Gateway zu langsam: %s", stand(last))
	}
	for range k {
		if e := <-fertig; e.err != nil || e.end != "ok fertig" {
			t.Errorf("Lauf: %q %v", e.end, e.err)
		}
	}
}

// Ergebnisse gehen nacheinander hinaus: Mit der Vorgabe von 1 MiB Ausgabe
// kommen auch die letzten rasch an.
func TestLieferzeitVieleErgebnisse(t *testing.T) {
	waechterBereit(t)
	alleGeschlossen(t)
	k := gleichzeitig()
	for _, art := range []string{"text", "escape"} {
		t.Run(art, func(t *testing.T) {
			fertig := make(chan error, k)
			for i := range k {
				go func() {
					var end string
					var n int
					err := solangeBusy(func() (string, error) {
						var err error
						end, n, err = grosserLauf(isoMarke("liefer"+strconv.Itoa(i)), art, 1<<20)
						return end, err
					})
					if err == nil && (end != "ok" || n < 1<<20-128) {
						err = fmt.Errorf("%s, %d Byte", end, n)
					}
					fertig <- err
				}()
			}
			iso.sammeln(t, k)
			iso.freigeben()
			start := time.Now()
			for range k {
				if err := <-fertig; err != nil {
					t.Error(err)
				}
			}
			t.Logf("%d × 1 MiB %s: das letzte Ergebnis %.1f s nach Skriptende", k, art, time.Since(start).Seconds())
		})
	}
}

// Von vielen Plätzen zurück auf die ausgelieferten acht: Mit
// `up -d --remove-orphans` bleibt keine Sandbox übrig, die noch einen Auftrag
// annimmt (SEC zu #2346).
func TestZurueckAufWenigerPlaetze(t *testing.T) {
	if plaetze <= 8 {
		t.Skip("nur mit P2_PLAETZE über 8")
	}
	waechterBereit(t)
	alleGeschlossen(t)
	vorher := mainFiles
	t.Cleanup(func() {
		if out, err := compose(project, vorher, "up", "-d", "--remove-orphans"); err != nil {
			t.Fatalf("zurück: %v %s", err, out)
		}
		if err := waitAllReady(2 * time.Minute); err != nil {
			t.Fatal(err)
		}
	})
	if out, err := compose(project, []string{"../docker-compose.yml", "compose.probe.yml"}, "up", "-d", "--remove-orphans"); err != nil {
		t.Fatalf("up: %v %s", err, out)
	}
	var namen []string
	for _, n := range strings.Fields(must(t, "docker", "ps", "-a", "--filter", "label=com.docker.compose.project="+project,
		"--format", "{{.Label \"com.docker.compose.service\"}}")) {
		if strings.HasPrefix(n, "script-runner-sandbox") {
			namen = append(namen, n)
		}
	}
	if len(namen) != 8 {
		t.Fatalf("%d Sandbox-Container nach dem Rückweg: %v", len(namen), namen)
	}
	if err := waitAllReady(2 * time.Minute); err != nil {
		t.Fatal(err)
	}
	for range 10 {
		if _, m := callReady(t, "quick", nil); m["end"] != "ok" {
			t.Fatalf("Lauf nach dem Rückweg: %v", m)
		}
	}
}
