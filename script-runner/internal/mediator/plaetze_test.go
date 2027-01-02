package mediator

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/januaport/januaport-plugins/laufkern/frame"
	"github.com/januaport/januaport-plugins/script-runner/internal/contract"
	"github.com/januaport/januaport-plugins/script-runner/internal/probegrant"
)

// Mehrere Plätze (JanuaPort/januaport#2321 P1): je Platz ein eigener Halter mit
// eigenem Socket, atomare Platzvergabe, Zustand je Platz (A2), keine
// Verwechslung zwischen gleichzeitigen Läufen (A5), Speicherschutz (A7).

func withPlaetze(n int) envOpt { return func(c *Config) { c.Plaetze = n } }

func withSpeicher(frei func() (int64, bool)) envOpt {
	return func(c *Config) { c.MemAvailable = frei }
}

func speicher(bytes int64) func() (int64, bool) {
	return func() (int64, bool) { return bytes, true }
}

const mib = int64(1 << 20)

// platzSock ist der Socket des Platzes n neben dem alten Socket.
func (e *env) platzSock(n int) string {
	return filepath.Join(filepath.Dir(e.sock), fmt.Sprintf("platz-%d", n), "sandbox.sock")
}

// ersterSocket ist der Socket, an dem sich in diesem Aufbau Platz 1 meldet.
func (e *env) ersterSocket() string {
	if e.m.cfg.Plaetze > 0 {
		return e.platzSock(1)
	}
	return e.sock
}

func dialGuardIsolation(t *testing.T, sock, instance string, seccomp int, profile, isolation string) *fakeGuard {
	t.Helper()
	g := dialRoh(t, sock, instance)
	g.send(frame.Hello{Type: frame.TypeHello, Instance: instance, Isolation: isolation, Seccomp: seccomp, Profile: profile})
	return g
}

// gehalten ist ein Wächter, der seinen Job meldet und erst auf Zuruf endet.
// Bekommt er nie einen Job, endet er still mit der Verbindung.
type gehalten struct {
	g    *fakeGuard
	jobs chan frame.Job
	ende chan func(*fakeGuard, frame.Job)
}

func (e *env) halte(t *testing.T, sock, instance string) *gehalten {
	t.Helper()
	h := &gehalten{g: dialGuard(t, sock, instance, 2), jobs: make(chan frame.Job, 1), ende: make(chan func(*fakeGuard, frame.Job), 1)}
	stop := t.Context().Done()
	go func() {
		b, err := frame.Read(h.g.conn, 64<<20)
		if err != nil {
			return
		}
		var j frame.Job
		if json.Unmarshal(b, &j) != nil || j.Type != frame.TypeJob {
			return
		}
		h.jobs <- j
		select {
		case fn := <-h.ende:
			fn(h.g, j)
		case <-stop:
		}
	}()
	return h
}

func (h *gehalten) job(t *testing.T) frame.Job {
	t.Helper()
	select {
	case j := <-h.jobs:
		return j
	case <-time.After(5 * time.Second):
		t.Fatalf("%s: kein Job", h.g.instance)
		return frame.Job{}
	}
}

// beende liefert eine Ausgabe und schließt die Instanz ordentlich.
func (h *gehalten) beende() {
	h.ende <- func(g *fakeGuard, _ frame.Job) {
		g.send(frame.Output{Type: frame.TypeOutput, Data: "ok"})
		g.exited(0)
		_ = g.conn.Close()
	}
}

type antwort struct {
	res *mcp.CallToolResult
	err error
}

// rufe startet einen Aufruf im Hintergrund, mit zusätzlichen Köpfen.
func (e *env) rufe(ctx context.Context, name string, args any, commit string, extra http.Header) <-chan antwort {
	out := make(chan antwort, 1)
	h := runHeaders(commit)
	for k, v := range extra {
		h[k] = v
	}
	go func() {
		s, err := e.session(h)
		if err != nil {
			out <- antwort{err: err}
			return
		}
		defer func() { _ = s.Close() }()
		res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
		out <- antwort{res, err}
	}()
	return out
}

func warte(t *testing.T, ch <-chan antwort) *mcp.CallToolResult {
	t.Helper()
	select {
	case a := <-ch:
		if a.err != nil {
			t.Fatalf("CallTool: %v", a.err)
		}
		return a.res
	case <-time.After(15 * time.Second):
		t.Fatal("keine Antwort")
		return nil
	}
}

func parallel() http.Header {
	return http.Header{http.CanonicalHeaderKey(contract.HeaderRunParallel): {"1"}}
}

// warteRegistriert wartet, bis n Instanzen ihr hello abgegeben haben.
func (e *env) warteRegistriert(n int) {
	e.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for strings.Count(e.logs.String(), "sandbox registered") < n {
		if time.Now().After(deadline) {
			e.t.Fatalf("weniger als %d Anmeldungen:\n%s", n, e.logs.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// wartePlatzFrei wartet, bis der vermittler das EOF am Platz n gelesen hat.
func (e *env) wartePlatzFrei(n int) {
	e.t.Helper()
	h := e.m.sb.halter[n-1]
	deadline := time.Now().Add(5 * time.Second)
	for {
		h.mu.Lock()
		frei := h.current == nil
		h.mu.Unlock()
		if frei {
			return
		}
		if time.Now().After(deadline) {
			e.t.Fatalf("Platz %d nicht frei", n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func achtPlaetze(t *testing.T, opts ...envOpt) (*env, []*gehalten) {
	t.Helper()
	e := newEnv(t, nil, append([]envOpt{withPlaetze(8)}, opts...)...)
	e.writePins(e.quickPin())
	hs := make([]*gehalten, 8)
	for i := range hs {
		hs[i] = e.halte(t, e.platzSock(i+1), fmt.Sprintf("a%d", i+1))
	}
	e.warteRegistriert(8)
	e.waitReady("invoice_check")
	return e, hs
}

// DoD: Acht Läufe überlappen nachweislich, der neunte bekommt busy.
func TestAchtLaeufeUeberlappenDerNeunteBekommtBusy(t *testing.T) {
	e, hs := achtPlaetze(t, withBusyWait(300*time.Millisecond))
	var calls []<-chan antwort
	for range 8 {
		calls = append(calls, e.rufe(context.Background(), "invoice_check", map[string]any{}, e.fx.commit, parallel()))
	}
	for _, h := range hs {
		h.job(t) // alle acht Jobs stehen gleichzeitig an, keiner ist beendet
	}
	start := time.Now()
	neunter := warte(t, e.rufe(context.Background(), "invoice_check", map[string]any{}, e.fx.commit, parallel()))
	assertEnd(t, neunter, contract.EndBusy, "")
	if d := time.Since(start); d < 250*time.Millisecond {
		t.Fatalf("busy schon nach %v, ohne auf einen Platz zu warten", d)
	}
	for _, h := range hs {
		h.beende()
	}
	for _, c := range calls {
		assertEnd(t, warte(t, c), contract.EndOK, "")
	}
}

// Ein frei werdender Platz wird an einen Wartenden vergeben.
func TestWartenderBekommtDenFreiGewordenenPlatz(t *testing.T) {
	e := newEnv(t, nil, withPlaetze(2))
	e.writePins(e.quickPin())
	a := e.halte(t, e.platzSock(1), "a1")
	e.warteRegistriert(1)
	e.waitReady("invoice_check")
	erster := e.rufe(context.Background(), "invoice_check", map[string]any{}, e.fx.commit, parallel())
	a.job(t)
	zweiter := e.rufe(context.Background(), "invoice_check", map[string]any{}, e.fx.commit, parallel())
	time.Sleep(200 * time.Millisecond)
	b := e.halte(t, e.platzSock(2), "a2")
	b.job(t)
	b.beende()
	assertEnd(t, warte(t, zweiter), contract.EndOK, "")
	a.beende()
	assertEnd(t, warte(t, erster), contract.EndOK, "")
}

// Verschiedene Skripte laufen sofort nebeneinander, ohne Kopfzeile.
func TestVerschiedeneSkripteLaufenNebeneinander(t *testing.T) {
	e := newEnv(t, nil, withPlaetze(2))
	e.writePins(e.quickPin())
	a, b := e.halte(t, e.platzSock(1), "a1"), e.halte(t, e.platzSock(2), "a2")
	e.warteRegistriert(2)
	e.waitReady("quick")
	eins := e.rufe(context.Background(), "invoice_check", map[string]any{}, e.fx.commit, nil)
	a.job(t)
	zwei := e.rufe(context.Background(), "quick", map[string]any{}, e.fx.commit, nil)
	b.job(t)
	b.beende()
	a.beende()
	assertEnd(t, warte(t, eins), contract.EndOK, "")
	assertEnd(t, warte(t, zwei), contract.EndOK, "")
}

// LEAD-Entscheid: Dasselbe Skript läuft nur mit X-Jnpt-Run-Parallel: 1 neben
// sich selbst. Fehlt die Kopfzeile oder trägt sie etwas anderes, ist es busy.
func TestGleichesSkriptNurMitKopfzeileZugleich(t *testing.T) {
	e := newEnv(t, nil, withPlaetze(3), withBusyWait(150*time.Millisecond))
	e.writePins(e.quickPin())
	hs := []*gehalten{e.halte(t, e.platzSock(1), "a1"), e.halte(t, e.platzSock(2), "a2"), e.halte(t, e.platzSock(3), "a3")}
	e.warteRegistriert(3)
	e.waitReady("invoice_check")
	erster := e.rufe(context.Background(), "invoice_check", map[string]any{}, e.fx.commit, nil)
	hs[0].job(t)
	key := http.CanonicalHeaderKey(contract.HeaderRunParallel)
	for name, h := range map[string]http.Header{
		"ohne":     nil,
		"null":     {key: {"0"}},
		"wahr":     {key: {"true"}},
		"leer":     {key: {""}},
		"doppelt":  {key: {"1", "1"}},
		"gemischt": {key: {"1", "0"}},
	} {
		res := warte(t, e.rufe(context.Background(), "invoice_check", map[string]any{}, e.fx.commit, h))
		if m := runMeta(t, res); m["end"] != contract.EndBusy {
			t.Errorf("%s: %v, want busy", name, m["end"])
		}
	}
	for _, h := range hs[1:] {
		if len(h.jobs) != 0 {
			t.Fatal("ein zweiter Lauf desselben Skripts bekam ohne Kopfzeile einen Platz")
		}
	}
	mit := e.rufe(context.Background(), "invoice_check", map[string]any{}, e.fx.commit, parallel())
	select {
	case <-hs[1].jobs:
		hs[1].beende()
	case <-hs[2].jobs:
		hs[2].beende()
	case <-time.After(5 * time.Second):
		t.Fatal("mit Kopfzeile kein zweiter Lauf")
	}
	assertEnd(t, warte(t, mit), contract.EndOK, "")
	hs[0].beende()
	assertEnd(t, warte(t, erster), contract.EndOK, "")
}

// Nach dem Ende ist der Name wieder frei.
func TestNameIstNachDemEndeWiederFrei(t *testing.T) {
	e := newEnv(t, nil, withPlaetze(2), withBusyWait(2*time.Second))
	e.writePins(e.quickPin())
	a, b := e.halte(t, e.platzSock(1), "a1"), e.halte(t, e.platzSock(2), "a2")
	e.warteRegistriert(2)
	e.waitReady("invoice_check")
	eins := e.rufe(context.Background(), "invoice_check", map[string]any{}, e.fx.commit, nil)
	a.job(t)
	a.beende()
	assertEnd(t, warte(t, eins), contract.EndOK, "")
	zwei := e.rufe(context.Background(), "invoice_check", map[string]any{}, e.fx.commit, nil)
	b.job(t)
	b.beende()
	assertEnd(t, warte(t, zwei), contract.EndOK, "")
}

// Ein Probelauf zählt unter dem Namen seines Basis-Skripts, in beide Richtungen.
func TestProbelaufZaehltUnterDemBasisSkript(t *testing.T) {
	x := newStorageAdapterFor(t, nil, withPlaetze(2))
	r := newProbeRigOn(t, x)
	r.e.m.cfg.BusyWait = 150 * time.Millisecond
	zweiter := r.e.halte(t, r.e.platzSock(2), "basis")
	r.e.warteRegistriert(2)
	freigabe := func() string {
		r.clock.Add(int64(time.Second))
		return r.grantFor(t, func(g *probegrant.Grant) { g.IssuedAt = r.now().Format(time.RFC3339) })
	}
	jobs := make(chan frame.Job, 1)
	release := make(chan struct{})
	erster := r.g
	r.gUsed = true
	go func() {
		jobs <- erster.job()
		<-release
		erster.exited(0)
		_ = erster.conn.Close()
	}()
	probe := make(chan *mcp.CallToolResult, 1)
	grant := freigabe()
	go func() { probe <- r.call(t, probeName, grant, nil) }()
	<-jobs
	// Basis ohne Kopfzeile, während die Probe läuft: busy trotz freiem Platz.
	assertEnd(t, warte(t, r.e.rufe(context.Background(), r.pin.Name, map[string]any{}, r.pin.Commit, nil)), contract.EndBusy, "")
	// Mit Kopfzeile darf die Basis daneben laufen.
	basis := r.e.rufe(context.Background(), r.pin.Name, map[string]any{}, r.pin.Commit, parallel())
	zweiter.job(t)
	close(release)
	assertEnd(t, <-probe, contract.EndOK, "")
	r.e.wartePlatzFrei(1)
	// Umgekehrt: Die Basis läuft, die Probe ohne Kopfzeile ist busy, obwohl
	// der erste Platz wieder frei wird.
	r.g = dialGuard(t, r.e.platzSock(1), "probe-2", 2)
	r.e.warteRegistriert(3)
	assertEnd(t, r.call(t, probeName, freigabe(), nil), contract.EndBusy, "")
	assertNoSandboxJob(t, r.g)
	zweiter.beende()
	assertEnd(t, warte(t, basis), contract.EndOK, "")
}

// A7: Zählen und Belegen geschieht in einem Schritt. Am Grenzwert vergeben
// gleichzeitige Starts nie einen Platz zu viel.
func TestSpeicherschutzBeiGleichzeitigenStarts(t *testing.T) {
	cases := []struct {
		name string
		frei func() (int64, bool)
		want int
	}{
		{"für zwei genau", speicher(1280 * mib), 2},
		{"ein Byte zu wenig für zwei", speicher(1280*mib - 1), 1},
		{"für drei genau", speicher(1792 * mib), 3},
		{"gar nichts frei", speicher(0), 1},
		{"unlesbar", func() (int64, bool) { return 0, false }, 1},
		{"genug für alle", speicher(8*512*mib + 256*mib), 8},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			e, hs := achtPlaetze(t, withBusyWait(400*time.Millisecond), withSpeicher(tt.frei))
			var calls []<-chan antwort
			for range 8 {
				calls = append(calls, e.rufe(context.Background(), "invoice_check", map[string]any{}, e.fx.commit, parallel()))
			}
			// Alle abgewiesenen Aufrufe sind zurück, die angenommenen laufen noch.
			offen := calls
			busy, laufend := 0, func() (n int) {
				for _, h := range hs {
					n += len(h.jobs)
				}
				return n
			}
			deadline := time.Now().Add(10 * time.Second)
			for busy < 8-tt.want || laufend() < tt.want {
				for i := 0; i < len(offen); i++ {
					select {
					case a := <-offen[i]:
						if a.err != nil {
							t.Fatal(a.err)
						}
						assertEnd(t, a.res, contract.EndBusy, "")
						busy++
						offen = append(offen[:i:i], offen[i+1:]...)
						i--
					default:
					}
				}
				if time.Now().After(deadline) {
					t.Fatalf("%d busy und %d Läufe, want %d und %d", busy, laufend(), 8-tt.want, tt.want)
				}
				time.Sleep(5 * time.Millisecond)
			}
			laeufe := 0
			for _, h := range hs {
				select {
				case <-h.jobs:
					laeufe++
					h.beende()
				default:
				}
			}
			if laeufe != tt.want {
				t.Fatalf("%d Läufe gleichzeitig, want %d", laeufe, tt.want)
			}
			for _, c := range offen {
				assertEnd(t, warte(t, c), contract.EndOK, "")
			}
		})
	}
}

// Wartet ein Aufruf auf Speicher, startet er, sobald genug frei ist.
func TestSpeicherschutzPrueftErneut(t *testing.T) {
	var mu sync.Mutex
	frei := int64(0)
	e := newEnv(t, nil, withPlaetze(2), withSpeicher(func() (int64, bool) {
		mu.Lock()
		defer mu.Unlock()
		return frei, true
	}))
	e.writePins(e.quickPin())
	a, b := e.halte(t, e.platzSock(1), "a1"), e.halte(t, e.platzSock(2), "a2")
	e.warteRegistriert(2)
	e.waitReady("invoice_check")
	eins := e.rufe(context.Background(), "invoice_check", map[string]any{}, e.fx.commit, parallel())
	a.job(t)
	zwei := e.rufe(context.Background(), "invoice_check", map[string]any{}, e.fx.commit, parallel())
	time.Sleep(200 * time.Millisecond)
	if len(b.jobs) != 0 {
		t.Fatal("zweiter Lauf trotz fehlendem Speicher")
	}
	mu.Lock()
	frei = 4096 * mib
	mu.Unlock()
	b.job(t)
	b.beende()
	a.beende()
	assertEnd(t, warte(t, eins), contract.EndOK, "")
	assertEnd(t, warte(t, zwei), contract.EndOK, "")
}

func TestSpeicherReicht(t *testing.T) {
	gib := 1024 * mib
	for _, tt := range []struct {
		laufende int
		frei     int64
		ok       bool
		want     bool
	}{
		{0, 0, true, true},
		{0, 0, false, true},
		{1, 1280 * mib, true, true},
		{1, 1280*mib - 1, true, false},
		{1, 64 * gib, false, false},
		{2, 1792 * mib, true, true},
		{2, 1792*mib - 1, true, false},
		{7, 4352 * mib, true, true},
		{7, 4352*mib - 1, true, false},
		// Ab dem neunten Lauf zählt der Anteil des vermittlers mit (#2346, SEC N2):
		// 9*512 + 256 + 128 und 16*512 + 256 + 8*128.
		{8, 4992 * mib, true, true},
		{8, 4992*mib - 1, true, false},
		{15, 9472 * mib, true, true},
		{15, 9472*mib - 1, true, false},
	} {
		got := speicherReicht(tt.laufende, 512*mib, func() (int64, bool) { return tt.frei, tt.ok })
		if got != tt.want {
			t.Errorf("speicherReicht(%d, %d, %v) = %v, want %v", tt.laufende, tt.frei, tt.ok, got, tt.want)
		}
	}
}

func TestParseMemAvailable(t *testing.T) {
	for _, tt := range []struct {
		name, src string
		want      int64
		ok        bool
	}{
		{"echt", "MemTotal:       16000000 kB\nMemFree:          100 kB\nMemAvailable:    2097152 kB\n", 2048 * mib, true},
		{"null", "MemAvailable: 0 kB\n", 0, true},
		{"fehlt", "MemTotal: 1 kB\nMemFree: 1 kB\n", 0, false},
		{"leer", "", 0, false},
		{"keine Zahl", "MemAvailable: viel kB\n", 0, false},
		{"negativ", "MemAvailable: -5 kB\n", 0, false},
		{"andere Einheit", "MemAvailable: 5 MB\n", 0, false},
		{"Überlauf", "MemAvailable: 9223372036854775807 kB\n", 0, false},
	} {
		got, ok := parseMemAvailable([]byte(tt.src))
		if got != tt.want || ok != tt.ok {
			t.Errorf("%s: %d/%v, want %d/%v", tt.name, got, ok, tt.want, tt.ok)
		}
	}
}

// A2: Jeder Platz hat seinen Zustand. Ein schlechter sperrt den ganzen Läufer,
// auch wenn sich danach sieben gute melden.
func TestEinSchlechterPlatzSperrtDenGanzenLaeufer(t *testing.T) {
	std := contract.IsolationStandard
	for _, tt := range []struct {
		name      string
		seccomp   int
		profile   string
		isolation string
	}{
		{"falsches Seccomp", 0, contract.ProfileJnpt, std},
		{"falsches Profil", 2, contract.ProfileOther, std},
		{"unbekannte Isolation", 2, contract.ProfileJnpt, "kata"},
		{"andere Isolation als die übrigen", 2, contract.ProfileJnpt, contract.IsolationGVisor},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := newEnv(t, nil, withPlaetze(8), withBusyWait(100*time.Millisecond))
			e.writePins(e.quickPin())
			schlecht := dialGuardIsolation(t, e.platzSock(1), "bad", tt.seccomp, tt.profile, tt.isolation)
			e.warteRegistriert(1)
			var gute []*gehalten
			for n := 2; n <= 8; n++ {
				gute = append(gute, e.halte(t, e.platzSock(n), fmt.Sprintf("a%d", n)))
			}
			e.warteRegistriert(8)
			pruefeGesperrt(t, e)
			for _, h := range gute {
				if len(h.jobs) != 0 {
					t.Fatal("guter Platz bekam trotz gesperrtem Läufer einen job")
				}
			}
			assertNoSandboxJob(t, schlecht)
			// Verschwindet der schlechte Platz nur, bleibt die Sperre.
			_ = schlecht.conn.Close()
			e.wartePlatzFrei(1)
			pruefeGesperrt(t, e)
			// Erst seine richtige Meldung hebt sie auf.
			richtig := e.halte(t, e.platzSock(1), "good")
			e.warteRegistriert(9)
			e.waitReady("invoice_check")
			if status := health(t, e); status != http.StatusOK {
				t.Fatalf("/healthz = %d nach richtiger Meldung", status)
			}
			call := e.rufe(context.Background(), "invoice_check", map[string]any{}, e.fx.commit, nil)
			select {
			case <-richtig.jobs:
				richtig.beende()
			case <-gute[0].jobs:
				gute[0].beende()
			case <-time.After(5 * time.Second):
				t.Fatal("kein Lauf nach Aufheben der Sperre")
			}
			assertEnd(t, warte(t, call), contract.EndOK, "")
		})
	}
}

// Erst gut, dann schlecht: ebenfalls gesperrt.
func TestGuterDannSchlechterPlatzSperrt(t *testing.T) {
	e := newEnv(t, nil, withPlaetze(2))
	e.writePins(e.quickPin())
	gut := e.halte(t, e.platzSock(1), "a1")
	e.warteRegistriert(1)
	e.waitReady("invoice_check")
	_ = dialGuard(t, e.platzSock(2), "a2", 0)
	e.warteRegistriert(2)
	pruefeGesperrt(t, e)
	if len(gut.jobs) != 0 {
		t.Fatal("job trotz Sperre")
	}
}

// Ein Platz, der sich gar nicht meldet, fehlt nur.
func TestFehlenderPlatzSperrtNicht(t *testing.T) {
	e := newEnv(t, nil, withPlaetze(8))
	e.writePins(e.quickPin())
	h := e.halte(t, e.platzSock(5), "a5")
	e.warteRegistriert(1)
	e.waitReady("invoice_check")
	if status := health(t, e); status != http.StatusOK {
		t.Fatalf("/healthz = %d", status)
	}
	call := e.rufe(context.Background(), "invoice_check", map[string]any{}, e.fx.commit, nil)
	h.job(t)
	h.beende()
	assertEnd(t, warte(t, call), contract.EndOK, "")
}

func health(t *testing.T, e *env) int {
	t.Helper()
	srv := httptest.NewServer(e.m.HealthHandler())
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

func runnerMeta(t *testing.T, e *env) map[string]any {
	t.Helper()
	raw, _ := json.Marshal(e.listTools().Meta[contract.MetaRunner])
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func pruefeGesperrt(t *testing.T, e *env) {
	t.Helper()
	// Erst wenn der Abgleich die Pins kennt, heißt die Abweisung refused/state.
	deadline := time.Now().Add(5 * time.Second)
	for pins, _ := runnerMeta(t, e)["pins"].([]any); len(pins) < 2; pins, _ = runnerMeta(t, e)["pins"].([]any) {
		if time.Now().After(deadline) {
			t.Fatal("Pins nicht geladen")
		}
		time.Sleep(10 * time.Millisecond)
	}
	res := e.listTools()
	if len(res.Tools) != 0 {
		t.Fatalf("Werkzeuge trotz Sperre: %d", len(res.Tools))
	}
	if iso := runnerMeta(t, e)["isolation"]; iso != contract.IsolationInvalid {
		t.Fatalf("isolation = %v, want invalid", iso)
	}
	if status := health(t, e); status != http.StatusServiceUnavailable {
		t.Fatalf("/healthz = %d, want 503", status)
	}
	assertEnd(t, warte(t, e.rufe(context.Background(), "invoice_check", map[string]any{}, e.fx.commit, nil)),
		contract.EndRefused, contract.DetailState)
}

// A5: Acht gleichzeitige Läufe mit eigener Marke in Eingabe, Werkzeugantwort,
// Ausgabe, Log und Token. Jeder Aufrufer bekommt genau seine.
func TestAchtGleichzeitigeLaeufeBleibenGetrennt(t *testing.T) {
	e := newEnv(t, nil, withPlaetze(8))
	e.gw.echo.Store(true)
	e.writePins(e.quickPin())
	marke := func(i int) string { return fmt.Sprintf("MARKE-%d-ende", i) }
	token := func(i int) string { return "jnptrun_" + strings.Repeat(fmt.Sprint(i), 43) }
	alle := make(chan struct{})
	var bereit sync.WaitGroup
	bereit.Add(8)
	go func() { bereit.Wait(); close(alle) }()
	for n := 1; n <= 8; n++ {
		g := dialGuard(t, e.platzSock(n), fmt.Sprintf("a%d", n), 2)
		go func() {
			j := g.job()
			var in struct{ Marke string }
			_ = json.Unmarshal(j.Input, &in)
			bereit.Done()
			select {
			case <-alle:
			case <-time.After(5 * time.Second):
				t.Error("nicht alle acht Läufe gleichzeitig")
			}
			g.send(frame.Log{Type: frame.TypeLog, Data: "log " + in.Marke})
			g.send(frame.ToolCall{Type: frame.TypeToolCall, ID: 1, Name: "kartei_find", Arguments: json.RawMessage(`{"marke":"` + in.Marke + `"}`)})
			_, b, err := g.read()
			if err != nil {
				t.Error(err)
				return
			}
			var tr frame.ToolResult
			_ = json.Unmarshal(b, &tr)
			g.send(frame.Output{Type: frame.TypeOutput, Data: "out " + in.Marke + " tool " + string(tr.Result)})
			g.exited(0)
			_ = g.conn.Close()
		}()
	}
	e.warteRegistriert(8)
	e.waitReady("invoice_check")
	calls := make([]<-chan antwort, 8)
	for i := range calls {
		h := parallel()
		h.Set(contract.HeaderRunToken, token(i))
		calls[i] = e.rufe(context.Background(), "invoice_check", map[string]any{"marke": marke(i)}, e.fx.commit, h)
	}
	for i, c := range calls {
		res := warte(t, c)
		assertEnd(t, res, contract.EndOK, "")
		text := res.Content[0].(*mcp.TextContent).Text
		log, _ := runMeta(t, res)["log"].(string)
		for k := range 8 {
			own := k == i
			if strings.Contains(text, marke(k)) != own {
				t.Errorf("Lauf %d: Ausgabe mit Marke %d = %v", i, k, !own)
			}
			if strings.Contains(log, marke(k)) != own {
				t.Errorf("Lauf %d: Log mit Marke %d = %v", i, k, !own)
			}
		}
		if !strings.Contains(text, "tool ") || strings.Count(text, marke(i)) < 2 {
			t.Errorf("Lauf %d: Werkzeugantwort ohne eigene Marke: %s", i, text)
		}
	}
	e.gw.mu.Lock()
	paare := append([]toolPaar(nil), e.gw.paare...)
	e.gw.mu.Unlock()
	if len(paare) != 8 {
		t.Fatalf("%d Werkzeugaufrufe", len(paare))
	}
	for _, p := range paare {
		for i := range 8 {
			if strings.Contains(p.args, marke(i)) && p.auth != "Bearer "+token(i) {
				t.Errorf("Werkzeugaufruf mit Marke %d trug ein fremdes Token", i)
			}
		}
	}
	for i := range 8 {
		if strings.Contains(e.logs.String(), marke(i)) {
			t.Errorf("Marke %d im Dienstlog", i)
		}
	}
}

// dreiLaeufe startet drei parallele Läufe und ordnet Wächter und Aufrufe zu.
func dreiLaeufe(t *testing.T, ctxs [3]context.Context) (*env, [3]*gehalten, [3]<-chan antwort) {
	t.Helper()
	e := newEnv(t, nil, withPlaetze(3))
	e.writePins(e.quickPin())
	var hs [3]*gehalten
	for i := range hs {
		hs[i] = e.halte(t, e.platzSock(i+1), fmt.Sprintf("a%d", i+1))
	}
	e.warteRegistriert(3)
	e.waitReady("invoice_check")
	var calls [3]<-chan antwort
	for i := range calls {
		calls[i] = e.rufe(ctxs[i], "invoice_check", map[string]any{"nr": i}, e.fx.commit, parallel())
	}
	// Die Zuordnung Aufruf → Wächter folgt aus der Eingabe im Job.
	var byCall [3]*gehalten
	for _, h := range hs {
		j := h.job(t)
		var in struct{ Nr int }
		if err := json.Unmarshal(j.Input, &in); err != nil {
			t.Fatal(err)
		}
		byCall[in.Nr] = h
	}
	return e, byCall, calls
}

func hintergrund() [3]context.Context {
	return [3]context.Context{context.Background(), context.Background(), context.Background()}
}

// DoD: Eine zweite Verbindung an einem Platz kostet nur den eigenen Lauf.
func TestZweiteVerbindungKostetNurDenEigenenLauf(t *testing.T) {
	e, hs, calls := dreiLaeufe(t, hintergrund())
	opfer := 1
	sock := ""
	for n := 1; n <= 3; n++ {
		if hs[opfer].g.instance == fmt.Sprintf("a%d", n) {
			sock = e.platzSock(n)
		}
	}
	_ = dialRoh(t, sock, "eindringling")
	assertEnd(t, warte(t, calls[opfer]), contract.EndLimit, contract.DetailSandboxLost)
	for i := range 3 {
		if i == opfer {
			continue
		}
		hs[i].beende()
		assertEnd(t, warte(t, calls[i]), contract.EndOK, "")
	}
}

// DoD: Abbruch, Absturz und Wandzeit eines Laufs lassen die übrigen unberührt.
func TestAbbruchUndAbsturzLassenDieAnderenLaufen(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ctxs := hintergrund()
	ctxs[0] = ctx
	_, hs, calls := dreiLaeufe(t, ctxs)
	cancel() // Abbruch durch das Gateway
	eof := make(chan error, 1)
	hs[0].ende <- func(g *fakeGuard, _ frame.Job) { eof <- g.waitEOF() }
	if err := <-eof; err != nil {
		t.Fatal(err)
	}
	_ = hs[1].g.conn.Close() // Absturz der Sandbox
	assertEnd(t, warte(t, calls[1]), contract.EndLimit, contract.DetailSandboxLost)
	hs[2].beende()
	assertEnd(t, warte(t, calls[2]), contract.EndOK, "")
}

func TestWandzeitEinesLaufsLaesstDieAnderenLaufen(t *testing.T) {
	e := newEnv(t, nil, withPlaetze(2))
	e.writePins(e.quickPin())
	a, b := e.halte(t, e.platzSock(1), "a1"), e.halte(t, e.platzSock(2), "a2")
	e.warteRegistriert(2)
	e.waitReady("quick")
	lang := e.rufe(context.Background(), "invoice_check", map[string]any{}, e.fx.commit, nil)
	a.job(t)
	kurz := e.rufe(context.Background(), "quick", map[string]any{}, e.fx.commit, nil)
	b.job(t)
	assertEnd(t, warte(t, kurz), contract.EndTimeout, "")
	a.beende()
	assertEnd(t, warte(t, lang), contract.EndOK, "")
}

// Ohne Angabe genau ein Platz am bisherigen Socket; vorhandene Platz-Ordner
// zählen nicht (A3).
func TestOhneAngabeEinPlatzAmAltenSocket(t *testing.T) {
	alteOrdner := func(c *Config) {
		for n := 1; n <= 2; n++ {
			if err := os.MkdirAll(filepath.Join(filepath.Dir(c.SocketPath), fmt.Sprintf("platz-%d", n)), 0o755); err != nil {
				panic(err)
			}
		}
	}
	e := newEnv(t, nil, alteOrdner, withBusyWait(150*time.Millisecond))
	e.writePins(e.quickPin())
	a := e.halte(t, e.sock, "alt")
	e.warteRegistriert(1)
	e.waitReady("invoice_check")
	for n := 1; n <= 2; n++ {
		if _, err := os.Stat(e.platzSock(n)); !os.IsNotExist(err) {
			t.Fatalf("Platz-Socket %d offen: %v", n, err)
		}
	}
	eins := e.rufe(context.Background(), "invoice_check", map[string]any{}, e.fx.commit, parallel())
	a.job(t)
	assertEnd(t, warte(t, e.rufe(context.Background(), "invoice_check", map[string]any{}, e.fx.commit, parallel())), contract.EndBusy, "")
	a.beende()
	assertEnd(t, warte(t, eins), contract.EndOK, "")
}

// Mit Angabe nie der alte Socket und nie mehr Plätze als angegeben (A3).
func TestPlatzBetriebOeffnetDenAltenSocketNicht(t *testing.T) {
	dritter := func(c *Config) {
		if err := os.MkdirAll(filepath.Join(filepath.Dir(c.SocketPath), "platz-3"), 0o755); err != nil {
			panic(err)
		}
	}
	e := newEnv(t, nil, withPlaetze(2), dritter)
	_ = e.halte(t, e.platzSock(1), "a1")
	_ = e.halte(t, e.platzSock(2), "a2")
	e.warteRegistriert(2)
	for _, p := range []string{e.sock, e.platzSock(3)} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("%s ist offen: %v", p, err)
		}
	}
}

func TestPlaetzeAusserhalbDerGrenzen(t *testing.T) {
	for _, n := range []int{-1, 1001, 1 << 20} {
		_, err := New(Config{SocketPath: "/nope/sandbox.sock", KeyDir: t.TempDir(), StoreDir: t.TempDir(), GatewayURL: "http://127.0.0.1:1", Plaetze: n})
		if err == nil {
			t.Errorf("Plaetze %d angenommen", n)
		}
	}
}

// #2346: 1000 Plätze melden sich alle an und bedienen; nichts davon wächst
// quadratisch oder stößt an eine feste Zahl.
func TestTausendPlaetze(t *testing.T) {
	e := newEnv(t, nil, withPlaetze(1000))
	e.writePins(e.quickPin())
	start := time.Now()
	hs := make([]*gehalten, 1000)
	for i := range hs {
		hs[i] = e.halte(t, e.platzSock(i+1), fmt.Sprintf("t%d", i+1))
	}
	deadline := time.Now().Add(30 * time.Second)
	for i := range hs {
		for h := e.m.sb.halter[i]; ; time.Sleep(5 * time.Millisecond) {
			h.mu.Lock()
			da := h.current != nil
			h.mu.Unlock()
			if da {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("Platz %d nicht angemeldet", i+1)
			}
		}
	}
	t.Logf("1000 Anmeldungen in %v", time.Since(start))
	e.waitReady("invoice_check")
	start = time.Now()
	call := e.rufe(context.Background(), "invoice_check", map[string]any{}, e.fx.commit, nil)
	hs[0].job(t)
	t.Logf("Vergabe bei 1000 Plätzen in %v", time.Since(start))
	hs[0].beende()
	assertEnd(t, warte(t, call), contract.EndOK, "")
}

// tools/list meldet die Zahl der Plätze nur, wenn es mehr als einen gibt.
func TestToolsListMeldetPlaetzeNurAbZwei(t *testing.T) {
	for n, want := range map[int]any{0: nil, 1: nil, 2: float64(2), 8: float64(8)} {
		e := newEnv(t, nil, withPlaetze(n))
		if got := runnerMeta(t, e)["plaetze"]; got != want {
			t.Errorf("Plaetze %d: plaetze = %v, want %v", n, got, want)
		}
	}
}

// R1 (SEC, #2321): Ein Lauf zählt, bis sein Ergebnis ausgeliefert ist. Sonst
// sammeln sich fertige Ergebnisse ohne Grenze im Speicher des vermittlers.

// zurueckgehalten lässt das erste Schreiben einer Antwort auf abholen warten:
// Das Ergebnis ist fertig und noch nicht ausgeliefert.
type zurueckgehalten struct {
	http.ResponseWriter
	fertig  chan<- struct{}
	abholen <-chan struct{}
	einmal  sync.Once
}

func (z *zurueckgehalten) Write(p []byte) (int, error) {
	z.einmal.Do(func() {
		z.fertig <- struct{}{}
		<-z.abholen
	})
	return z.ResponseWriter.Write(p)
}

func (z *zurueckgehalten) Unwrap() http.ResponseWriter { return z.ResponseWriter }

// rohInvoice nimmt den Pin mit 20 s Wandzeit; "quick" endet schon nach 1 s.
const rohInvoice = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"invoice_check","arguments":{}}}`

// jobAn meldet den ersten Wächter aus hs, der einen Auftrag bekommt.
func jobAn(t *testing.T, hs []*gehalten) <-chan *gehalten {
	t.Helper()
	an := make(chan *gehalten, len(hs))
	stop := t.Context().Done()
	for _, h := range hs {
		go func() {
			select {
			case <-h.jobs:
				an <- h
			case <-stop:
			}
		}()
	}
	return an
}

func TestNichtAusgelieferteErgebnisseSperrenDenNeuntenLauf(t *testing.T) {
	e, hs := achtPlaetze(t, withBusyWait(time.Second))
	fertig := make(chan struct{}, 8)
	abholen := make(chan struct{})
	inner := e.m.Handler()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		inner.ServeHTTP(&zurueckgehalten{ResponseWriter: w, fertig: fertig, abholen: abholen}, r)
	}))
	t.Cleanup(srv.Close)
	alle := sync.OnceFunc(func() { close(abholen) })
	defer alle()

	antworten := make(chan string, 8)
	for range 8 {
		req := rohAufruf(t.Context(), srv.URL, e.fx.commit, rohInvoice)
		req.Header.Set(contract.HeaderRunParallel, "1")
		go func() {
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				antworten <- err.Error()
				return
			}
			defer func() { _ = res.Body.Close() }()
			body, _ := io.ReadAll(res.Body)
			antworten <- string(body)
		}()
	}
	for _, h := range hs {
		h.job(t)
	}
	for i, h := range hs {
		h.beende()
		e.wartePlatzFrei(i + 1)
	}
	for i := range 8 {
		select {
		case <-fertig:
		case <-time.After(10 * time.Second):
			t.Fatalf("nur %d von 8 Ergebnissen fertig", i)
		}
	}
	// Alle acht Instanzen sind neu angemeldet: Frei wäre jeder Platz.
	neu := make([]*gehalten, 8)
	for i := range neu {
		neu[i] = e.halte(t, e.platzSock(i+1), fmt.Sprintf("b%d", i+1))
	}
	e.warteRegistriert(16)
	an := jobAn(t, neu)

	assertEnd(t, warte(t, e.rufe(context.Background(), "invoice_check", map[string]any{}, e.fx.commit, parallel())), contract.EndBusy, "")

	wartender := e.rufe(context.Background(), "invoice_check", map[string]any{}, e.fx.commit, parallel())
	select {
	case <-an:
		t.Fatal("neunter Lauf beginnt trotz acht offener Ergebnisse")
	case <-time.After(200 * time.Millisecond):
	}
	abholen <- struct{}{} // genau ein Ergebnis geht hinaus
	select {
	case h := <-an:
		h.beende()
	case a := <-wartender:
		t.Fatalf("nach einer Auslieferung kein Lauf: %+v %v", a.res, a.err)
	}
	// Seine Antwort geht über den normalen Server und wird nicht zurückgehalten.
	assertEnd(t, warte(t, wartender), contract.EndOK, "")

	alle()
	for range 8 {
		select {
		case body := <-antworten:
			if !strings.Contains(body, `"end":"ok"`) {
				t.Fatalf("Antwort = %.300s", body)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("zurückgehaltenes Ergebnis kommt nicht an")
		}
	}
}

// Jedes Ende ohne ausgelieferte Ausgabe gibt den Platz für die Zählung frei.
func TestJedesEndeGibtDiePlatzzaehlungFrei(t *testing.T) {
	e := newEnv(t, nil, withBusyWait(2*time.Second))
	e.writePins(e.quickPin())
	lauf := func(instance string, ende func(*fakeGuard), erwartet, detail string) {
		t.Helper()
		done := e.oneRun(instance, func(g *fakeGuard, _ frame.Job) { ende(g) })
		e.waitReady("invoice_check")
		assertEnd(t, e.mustCall("invoice_check", map[string]any{}), erwartet, detail)
		<-done
		e.wartePlatzFrei(1)
	}
	lauf("c1", func(g *fakeGuard) { g.exited(1) }, contract.EndError, contract.DetailExit)
	lauf("c2", func(*fakeGuard) {}, contract.EndLimit, contract.DetailSandboxLost)

	// Abbruch der Anfrage, während der Lauf arbeitet.
	ctx, abbrechen := context.WithCancel(context.Background())
	defer abbrechen()
	h := e.halte(t, e.sock, "c3")
	ch := e.rufe(ctx, "invoice_check", map[string]any{}, e.fx.commit, nil)
	h.job(t)
	abbrechen()
	<-ch
	h.beende()
	e.wartePlatzFrei(1)

	lauf("c4", func(g *fakeGuard) { g.exited(0) }, contract.EndOK, "")
}

// Die Zählung: laufende und fertige, nicht ausgelieferte Läufe, jeder einmal.
func TestPlatzZaehltBisEOFUndAuslieferung(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	neuerPool := func() (*platzPool, func(int) *sbConn) {
		p := newPlatzPool(2, speicher(1<<40), func(string) {}, log)
		p.stand[0], p.stand[1] = contract.IsolationStandard, contract.IsolationStandard
		return p, func(i int) *sbConn {
			sc := &sbConn{eof: make(chan struct{}), lost: make(chan struct{})}
			p.halter[i].idle <- sc
			return sc
		}
	}
	nimm := func(t *testing.T, p *platzPool, soll vergabe) *sbConn {
		t.Helper()
		sc, v, _ := p.versuche("quick", true)
		if v != soll {
			t.Fatalf("Vergabe = %v, want %v", v, soll)
		}
		return sc
	}
	for _, tt := range []struct {
		name           string
		eof, geliefert bool
		soll           vergabe
	}{
		{"arbeitet", false, false, vergabeBusy},
		{"fertig, nicht ausgeliefert", true, false, vergabeBusy},
		{"Anfrage zu Ende, Instanz lebt noch", false, true, vergabeBusy},
		{"EOF und ausgeliefert", true, true, vergabeOK},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p, anmelden := neuerPool()
			anmelden(0)
			anmelden(1)
			erster, zweiter := nimm(t, p, vergabeOK), nimm(t, p, vergabeOK)
			for _, sc := range []*sbConn{erster, zweiter} {
				if tt.eof {
					close(sc.eof)
				}
				if tt.geliefert {
					p.geliefert(sc)
					p.geliefert(sc) // doppelt schadet nicht
				}
			}
			// Frische Instanzen: Allein die Zählung entscheidet.
			anmelden(0)
			anmelden(1)
			nimm(t, p, tt.soll)
		})
	}
}

// JanuaPort/januaport#2378: Die Platzvergabe rechnet mit dem gewählten Speicher
// je Platz.
func TestSpeicherReichtMitGroesseremPlatz(t *testing.T) {
	for _, tt := range []struct {
		laufende     int
		jeLauf, frei int64
		want         bool
	}{
		{0, 2048 * mib, 0, true},
		{1, 1024 * mib, 2304 * mib, true},
		{1, 1024 * mib, 2304*mib - 1, false},
		{1, 2048 * mib, 4352 * mib, true},
		{1, 2048 * mib, 4352*mib - 1, false},
		// Ab dem neunten Lauf samt Anteil des vermittlers: 9*2048 + 256 + 128.
		{8, 2048 * mib, 18816 * mib, true},
		{8, 2048 * mib, 18816*mib - 1, false},
	} {
		got := speicherReicht(tt.laufende, tt.jeLauf, func() (int64, bool) { return tt.frei, true })
		if got != tt.want {
			t.Errorf("speicherReicht(%d, %d MiB, %d) = %v, want %v", tt.laufende, tt.jeLauf/mib, tt.frei, got, tt.want)
		}
	}
}

// Die Angabe aus der Compose erreicht die Platzvergabe; ohne Angabe gilt 512.
func TestSpeicherJePlatzErreichtDiePlatzvergabe(t *testing.T) {
	for angabe, want := range map[int]int64{0: 512 * mib, 2048: 2048 * mib} {
		m, err := New(Config{SocketPath: "x", KeyDir: t.TempDir(), StoreDir: t.TempDir(), GatewayURL: "http://jnpt:8484", SpeicherJePlatzMiB: angabe})
		if err != nil {
			t.Fatal(err)
		}
		if m.sb.jeLauf != want {
			t.Errorf("Angabe %d: je Lauf %d MiB, want %d", angabe, m.sb.jeLauf/mib, want/mib)
		}
	}
}
