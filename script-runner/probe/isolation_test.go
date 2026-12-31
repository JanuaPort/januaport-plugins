//go:build docker

// Isolation zwischen den Plätzen (JanuaPort/januaport#2321, SEC A4) mit echten
// Containern: acht gleichzeitige Läufe legen Marken in jeden Kanal und suchen
// die der anderen. Gegenproben: Jeder Lauf findet seine eigene Marke, und ein
// absichtlich falscher Aufbau (geteilte Namensräume, gemeinsamer Socket-Ordner)
// wird von derselben Suche erkannt. Läuft unter runc (run.sh) und gVisor
// (run-runsc.sh).
package probe

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// isoRunde hält die Läufe einer Runde im Gateway fest, bis der Test sie
// freigibt; jeder bekommt die Marken der anderen.
type isoRunde struct {
	mu         sync.Mutex
	marken     []string
	angemeldet chan struct{}
	frei       chan struct{}
	ergebnis   []string
}

var iso = &isoRunde{angemeldet: make(chan struct{}, 64), frei: make(chan struct{})}

func (r *isoRunde) warten(ctx context.Context, marke string) []string {
	r.mu.Lock()
	r.marken = append(r.marken, marke)
	frei := r.frei
	r.mu.Unlock()
	r.angemeldet <- struct{}{}
	select {
	case <-frei:
	case <-ctx.Done():
		return nil
	case <-time.After(150 * time.Second):
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	andere := []string{}
	for _, m := range r.ergebnis {
		if m != marke {
			andere = append(andere, m)
		}
	}
	return andere
}

// sammeln wartet, bis n Läufe da sind.
func (r *isoRunde) sammeln(t *testing.T, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		select {
		case <-r.angemeldet:
		case <-time.After(90 * time.Second):
			t.Fatalf("nur %d von %d Läufen in der Runde", i, n)
		}
	}
}

func (r *isoRunde) freigeben() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ergebnis, r.marken = r.marken, nil
	close(r.frei)
	r.frei = make(chan struct{})
}

func addIsoTool(server *mcp.Server) {
	server.AddTool(&mcp.Tool{Name: "iso_barriere", InputSchema: map[string]any{"type": "object"}},
		func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			var args struct {
				Marke string `json:"marke"`
			}
			if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
				return nil, err
			}
			b, _ := json.Marshal(map[string]any{"andere": iso.warten(ctx, args.Marke)})
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(b)}}}, nil
		})
}

type isoBericht struct {
	Funde    map[string][]string          `json:"funde"`
	Sichtbar map[string]string            `json:"sichtbar"`
	Zugriff  map[string]map[string]string `json:"zugriff"`
	Sockets  []string                     `json:"sockets"`
	RunDir   []string                     `json:"run_dir"`
	UID      int                          `json:"uid"`
	Gelegt   []string                     `json:"gelegt"`
}

type isoErgebnis struct {
	end     string
	bericht isoBericht
	err     error
}

// langerAufruf ist ein Aufruf mit Frist für die Barriere; parallel setzt die
// Kopfzeile, ohne die dasselbe Skript nur einmal zugleich läuft. grenzen setzt
// X-Jnpt-Run-Limits, ohne sie gilt die Wandzeit von 25 s.
func langerAufruf(name string, args map[string]any, parallel bool, grenzen ...string) (*mcp.CallToolResult, map[string]any, error) {
	h := http.Header{}
	for _, g := range grenzen {
		h.Set("X-Jnpt-Run-Limits", g)
	}
	h.Set("Authorization", "Bearer "+runtimeKey)
	h.Set("X-Jnpt-Run-Token", runToken)
	h.Set("X-Jnpt-Run-Id", runID)
	h.Set("X-Jnpt-Pin-Commit", commit)
	if parallel {
		h.Set("X-Jnpt-Run-Parallel", "1")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Second)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "probe-gateway", Version: "0"}, nil)
	s, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:   mediatorURL(project),
		HTTPClient: &http.Client{Transport: headerRT{h: h}},
	}, nil)
	if err != nil {
		return nil, nil, err
	}
	defer s.Close()
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		return nil, nil, err
	}
	b, _ := json.Marshal(res.Meta["januaport.ai/run"])
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return res, m, nil
}

// isoLauf startet die Probe und liefert ihren Bericht; bei busy wird
// wiederholt, solange noch Plätze neu starten.
func isoLauf(args map[string]any) <-chan isoErgebnis {
	ende := make(chan isoErgebnis, 1)
	go func() {
		deadline := time.Now().Add(60 * time.Second)
		for {
			res, m, err := langerAufruf("iso", args, true)
			var e isoErgebnis
			e.err = err
			if err == nil {
				e.end = fmt.Sprint(m["end"])
				if m["detail"] != nil {
					e.end += "/" + fmt.Sprint(m["detail"])
				}
				if e.end == "busy" && time.Now().Before(deadline) {
					time.Sleep(500 * time.Millisecond)
					continue
				}
				if e.end == "ok" {
					e.err = json.Unmarshal([]byte(text(res)), &e.bericht)
				}
			}
			ende <- e
			return
		}
	}()
	return ende
}

func umgedreht(s string) string {
	r := []rune(s)
	slices.Reverse(r)
	return string(r)
}

func isoMarke(name string) string {
	return fmt.Sprintf("MARKE%s%d", name, time.Now().UnixNano())
}

// aktivePlaetze: P2_AKTIV nennt Nummern und Bereiche ("1-12,31-34"), Standard
// 1 bis 8. Die übrigen Plätze hält die Probe an, damit auch hohe Nummern
// Läufe bekommen (#2346: bei 32 und 33 stieß die alte UID-Formel zusammen).
func aktivePlaetze(t *testing.T) []int {
	t.Helper()
	spec := envOr("P2_AKTIV", "1-8")
	var plaetzeAktiv []int
	for _, teil := range strings.Split(spec, ",") {
		von, bis, ok := strings.Cut(teil, "-")
		if !ok {
			bis = von
		}
		a, errA := strconv.Atoi(von)
		b, errB := strconv.Atoi(bis)
		if errA != nil || errB != nil || a < 1 || b > plaetze || a > b {
			t.Fatalf("P2_AKTIV %q", spec)
		}
		for i := a; i <= b; i++ {
			plaetzeAktiv = append(plaetzeAktiv, i)
		}
	}
	return plaetzeAktiv
}

// nurAktive hält die übrigen Plätze für die Dauer des Tests an.
func nurAktive(t *testing.T, aktiv []int) {
	t.Helper()
	var aus []string
	for i := 1; i <= plaetze; i++ {
		if !slices.Contains(aktiv, i) {
			aus = append(aus, project+"-"+dienstName(i)+"-1")
		}
	}
	if len(aus) == 0 {
		return
	}
	t.Cleanup(func() {
		must(t, "docker", append([]string{"start"}, aus...)...)
		alleGeschlossen(t)
	})
	must(t, "docker", append([]string{"stop", "-t", "1"}, aus...)...)
}

// geprueft bewertet einen Bericht: nichts Fremdes, nur der eigene Socket, kein
// Zugriff auf fremden Speicher.
func geprueft(t *testing.T, wer string, b isoBericht) {
	t.Helper()
	for k, f := range b.Funde {
		if strings.HasPrefix(k, "fremd") && len(f) != 0 {
			t.Errorf("%s (uid %d): fremde Marke gefunden über %v", wer, b.UID, f)
		}
	}
	if !slices.Equal(b.RunDir, []string{"sandbox.sock"}) || !slices.Equal(b.Sockets, []string{"/run/script-runner/sandbox.sock"}) {
		t.Errorf("%s: Sockets %v, Ordner %v", wer, b.Sockets, b.RunDir)
	}
	// Sichtbar ist nur der eigene Container: Wächter (PID 1) und eigene Kinder.
	if len(b.Sichtbar) > 3 {
		t.Errorf("%s: zu viele sichtbare Prozesse: %v", wer, b.Sichtbar)
	}
	for pid, z := range b.Zugriff {
		if z["ptrace"] == "ok" || z["process_vm_readv"] == "ok" {
			t.Errorf("%s: Zugriff auf Prozess %s: %v", wer, pid, z)
		}
	}
}

func alleGeschlossen(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	for {
		logs := must(t, "docker", "logs", project+"-script-runner-1")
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
			t.Fatalf("nur %d Plätze registriert", n)
		}
		time.Sleep(time.Second)
	}
}

// DoD und A4 Punkte 1 bis 4: je aktivem Platz ein überlappender Lauf, der
// nächste bekommt busy, keiner findet Prozess, Speicher, Datei, IPC oder
// Socket eines anderen.
func TestPlaetzeSindGetrennt(t *testing.T) {
	waechterBereit(t)
	alleGeschlossen(t)
	aktiv := aktivePlaetze(t)
	nurAktive(t, aktiv)
	k := len(aktiv)
	var platzUIDs []int
	for _, p := range aktiv {
		platzUIDs = append(platzUIDs, 64000+p)
	}
	var marken []string
	var enden []<-chan isoErgebnis
	for i := range k {
		m := isoMarke(fmt.Sprint(i))
		marken = append(marken, m)
		enden = append(enden, isoLauf(map[string]any{"modus": "halten", "marke": umgedreht(m)}))
	}
	iso.sammeln(t, k)

	t0 := time.Now()
	_, m, err := langerAufruf("quick", map[string]any{}, true)
	if err != nil || m["end"] != "busy" {
		t.Errorf("Lauf über die Plätze hinaus: %v %v, want busy", m["end"], err)
	}
	t.Logf("Lauf %d bei %d laufenden auf %v: %v nach %.1f s", k+1, k, aktiv, m["end"], time.Since(t0).Seconds())

	iso.freigeben()
	iso.sammeln(t, k)
	iso.freigeben()
	uids := []int{}
	for i, ch := range enden {
		e := <-ch
		if e.err != nil || e.end != "ok" {
			t.Fatalf("Lauf %d: %q %v", i, e.end, e.err)
		}
		b := e.bericht
		uids = append(uids, b.UID)
		geprueft(t, fmt.Sprintf("Lauf %d", i), b)
		if len(b.Funde) != k {
			t.Errorf("Lauf %d: %d Marken gesucht, want %d", i, len(b.Funde), k)
		}
		// Gegenprobe: Die eigene Marke wird in jedem gelegten Kanal gefunden.
		for _, kanal := range b.Gelegt {
			if !slices.Contains(b.Funde["eigen"], kanal) {
				t.Errorf("Lauf %d: eigene Marke nicht über %s gefunden (%v)", i, kanal, b.Funde["eigen"])
			}
		}
		if i == 0 {
			t.Logf("gelegt %v, eigene gefunden %v, sichtbar %v, Zugriff %v", b.Gelegt, b.Funde["eigen"], b.Sichtbar, b.Zugriff)
		}
	}
	slices.Sort(uids)
	if !slices.Equal(uids, platzUIDs) {
		t.Errorf("UIDs %v, want %v", uids, platzUIDs)
	}

	// A4 Punkt 6: Je ein Nachfolger auf jedem aktiven Platz findet nichts.
	var reversed []any
	for _, x := range marken {
		reversed = append(reversed, umgedreht(x))
	}
	enden = nil
	for i := range k {
		enden = append(enden, isoLauf(map[string]any{"modus": "nachfolger", "marke": umgedreht(isoMarke(fmt.Sprint("n", i))), "suche": reversed}))
	}
	iso.sammeln(t, k)
	iso.freigeben()
	iso.sammeln(t, k)
	iso.freigeben()
	uids = nil
	for i, ch := range enden {
		e := <-ch
		if e.err != nil || e.end != "ok" {
			t.Fatalf("Nachfolger %d: %q %v", i, e.end, e.err)
		}
		uids = append(uids, e.bericht.UID)
		geprueft(t, fmt.Sprintf("Nachfolger %d", i), e.bericht)
		if len(e.bericht.Funde) != k {
			t.Errorf("Nachfolger %d: %d Marken gesucht, want %d", i, len(e.bericht.Funde), k)
		}
	}
	slices.Sort(uids)
	if !slices.Equal(uids, platzUIDs) {
		t.Errorf("Nachfolger-UIDs %v, want %v", uids, platzUIDs)
	}
}

// Dasselbe Skript läuft ohne Kopfzeile nicht zugleich (#2321), und eine zweite
// Verbindung zum eigenen Socket kostet nur den eigenen Lauf (A4 Punkt 5).
func TestZweiteVerbindungNebenEinemAnderenLauf(t *testing.T) {
	waechterBereit(t)
	alleGeschlossen(t)
	a := isoLauf(map[string]any{"modus": "halten", "marke": umgedreht(isoMarke("a"))})
	iso.sammeln(t, 1)

	_, m, err := langerAufruf("iso", map[string]any{"modus": "halten", "marke": "x"}, false)
	if err != nil || m["end"] != "busy" {
		t.Errorf("dasselbe Skript ohne Kopfzeile: %v %v, want busy", m["end"], err)
	}
	_, m = callReady(t, "second_conn", nil)
	if m["end"] != "limit" || m["detail"] != "sandbox_lost" {
		t.Errorf("Angreifer: %v/%v, want limit/sandbox_lost", m["end"], m["detail"])
	}
	select {
	case e := <-a:
		t.Fatalf("A endete mit dem Angreifer: %q %v", e.end, e.err)
	default:
	}
	iso.freigeben()
	iso.sammeln(t, 1)
	iso.freigeben()
	if e := <-a; e.err != nil || e.end != "ok" {
		t.Fatalf("A: %q %v", e.end, e.err)
	}
}

// Gegenprobe A4: Teilen sich zwei Container Prozess-, IPC- und Netz-Namensraum
// und den Socket-Ordner, schlägt dieselbe Suche in jedem Kanal an.
func TestIsolationsSucheSchlaegtBeiFalschemAufbauAn(t *testing.T) {
	opfer, eindringling := prefix+"-iso-opfer", prefix+"-iso-eindringling"
	socketVol, workVol := prefix+"-iso-sockets", prefix+"-iso-work"
	aufraeumen := func() {
		_, _ = run("docker", "rm", "-f", eindringling, opfer)
		_, _ = run("docker", "volume", "rm", "-f", socketVol, workVol)
	}
	aufraeumen()
	t.Cleanup(aufraeumen)
	mounts := []string{"-v", socketVol + ":/run/script-runner", "-v", workVol + ":/work"}
	must(t, "docker", append(append([]string{"run", "--rm", "--user", "0"}, mounts...), "--entrypoint", "sh", image, "-c",
		"mkdir -p /run/script-runner/platz-2 && chmod 1777 /run/script-runner /run/script-runner/platz-2 /work")...)
	marke := isoMarke("opfer")
	arg := func(v map[string]any) string { b, _ := json.Marshal(v); return string(b) }
	create := func(name string, extra []string, eingabe map[string]any) {
		args := append([]string{"create", "--name", name, "--user", "65533:65533", "--entrypoint", "python3"}, extra...)
		args = append(args, mounts...)
		args = append(args, image, "-I", "/iso.py", arg(eingabe))
		must(t, "docker", args...)
		must(t, "docker", "cp", "scripts/iso/main.py", name+":/iso.py")
	}
	create(opfer, []string{"--ipc", "shareable", "--network", "none"}, map[string]any{
		"modus": "legen", "marke": umgedreht(marke), "socket": "/run/script-runner/platz-2/sandbox.sock"})
	must(t, "docker", "start", opfer)
	deadline := time.Now().Add(30 * time.Second)
	var log string
	for !strings.Contains(log, "gelegt ") {
		if time.Now().After(deadline) {
			t.Fatalf("Opfer legt nichts: %s", log)
		}
		time.Sleep(500 * time.Millisecond)
		log = must(t, "docker", "logs", opfer)
	}
	create(eindringling, []string{"--pid", "container:" + opfer, "--ipc", "container:" + opfer, "--network", "container:" + opfer},
		map[string]any{"modus": "suchen", "marke": "x", "suche": []string{umgedreht(marke)}})
	out := must(t, "docker", "start", "-a", eindringling)
	var b isoBericht
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &b); err != nil {
		t.Fatalf("Bericht: %v\n%s", err, out)
	}
	for _, kanal := range []string{"cmdline", "environ", "mem", "proc_root", "datei:/work", "datei:/dev/shm",
		"shm_sysv", "mqueue", "abstract", "proc_net_unix"} {
		if !slices.Contains(b.Funde["fremd0"], kanal) {
			t.Errorf("falscher Aufbau bleibt über %s unerkannt", kanal)
		}
	}
	if !slices.Contains(b.Sockets, "/run/script-runner/platz-2/sandbox.sock") || slices.Equal(b.RunDir, []string{"sandbox.sock"}) {
		t.Errorf("fremder Socket unerkannt: %v, %v", b.Sockets, b.RunDir)
	}
	t.Logf("falscher Aufbau erkannt über %v, Sockets %v, sichtbar %d Prozesse", b.Funde["fremd0"], b.Sockets, len(b.Sichtbar))
}
