//go:build linux

package guard

// Protokolltest des Wächters (JanuaPort/januaport#1922, S0, SEC R1): Er startet
// ein Wächter-Binary als PID 1 eines eigenen PID-Namensraums und spielt den
// vermittler auf dem Socket. Das Binary kommt aus der Umgebung, damit der
// Rust-Wächter (#1923) denselben Test unverändert besteht:
//
//	JNPT_GUARD_BIN    Pfad des Wächter-Binaries (Pflicht)
//	JNPT_GUARD_ARGS   Argumente davor, Leerzeichen-getrennt (Go: "guard")
//
// Der Test hält das Verhalten des heutigen Go-Wächters fest und ändert es
// nicht. Er braucht Rechte für `unshare --pid --fork --mount-proc` (root oder
// `sudo -n`). Fehlen sie, überspringt er lokal; bei CI=true schlägt er fehl,
// damit er in der Pipeline nie still ausfällt (R1).

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/januaport/januaport-plugins/script-runner/internal/frame"
)

const (
	envGuardBin  = "JNPT_GUARD_BIN"
	envGuardArgs = "JNPT_GUARD_ARGS"

	// konfSchranke bündelt die Wartezeiten des Tests: großzügig, damit ein
	// langsamer Runner nicht flackert, und doch endlich.
	konfSchranke = 40 * time.Second
)

// unavailable ist die einzige Stelle, an der der Protokolltest ausfallen darf:
// lokal als Skip, in der Pipeline (CI=true) als Fehler (R1).
func unavailable(t *testing.T, why string) {
	t.Helper()
	if os.Getenv("CI") == "true" {
		t.Fatalf("Protokolltest nicht ausführbar, in CI kein Überspringen (R1): %s", why)
	}
	t.Skipf("Protokolltest übersprungen: %s", why)
}

// guardBinary liest Binary und Argumente aus der Umgebung.
func guardBinary(t *testing.T) (bin string, args []string) {
	t.Helper()
	bin = os.Getenv(envGuardBin)
	if bin == "" {
		unavailable(t, envGuardBin+" ist leer")
	}
	abs, err := filepath.Abs(bin)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(abs); err != nil {
		unavailable(t, envGuardBin+" zeigt auf keine Datei")
	}
	return abs, strings.Fields(os.Getenv(envGuardArgs))
}

// Der Wrapper richtet im privaten Mount-Namensraum die festen Orte des
// Wächters her (Socket-Ordner, /work, Python, Bootstrap), ohne das Host-Dateisystem
// zu verändern, und ersetzt sich dann durch den Wächter: der Wächter ist PID 1.
// Der Überlagerungs-Mount (overlay) legt Ordner nur im Namensraum an; seine Arbeitsordner liegen
// auf einem tmpfs, damit als root angelegte Dateien den Testordner nicht für den Aufrufer sperren.
const wrapperScript = `set -eu
T=$1 SOCK=$2 BOOT=$3 PY=$4
shift 4
mkdir -p "$T/ov"
mount -t tmpfs tmpfs "$T/ov"
ov() { mkdir -p "$T/ov/up$1" "$T/ov/wk$1"; mount -t overlay overlay -o "lowerdir=$1,upperdir=$T/ov/up$1,workdir=$T/ov/wk$1" "$1"; }
mount -t tmpfs tmpfs /work
ov /run
mkdir -p /run/script-runner
mount --bind "$SOCK" /run/script-runner
ov /usr/local/lib
mkdir -p /usr/local/lib/script-runner
cp "$BOOT" /usr/local/lib/script-runner/bootstrap.py
if [ ! -x /usr/local/bin/python3 ]; then ov /usr/local/bin; ln -s "$PY" /usr/local/bin/python3; fi
exec "$@"
`

// stopNamespace beendet den Namensraum sicher. Der Wächter fängt SIGTERM ab (#1785), und
// sudo kann SIGKILL nicht weiterreichen: Als Nicht-root tötet deshalb `sudo -n pkill` das
// unshare (erkennbar am eindeutigen Testordner in seiner Befehlszeile); --kill-child
// nimmt den Wächter als PID 1 und damit den ganzen Namensraum mit.
func stopNamespace(cmd *exec.Cmd, tmp string) {
	if os.Geteuid() != 0 {
		_ = exec.Command("sudo", "-n", "pkill", "-KILL", "-f", "--", "unshare .*"+regexp.QuoteMeta(tmp)).Run()
	}
	_ = cmd.Process.Kill()
}

// namespaceCommand baut den Aufruf; ohne root über `sudo -n`.
func namespaceCommand(t *testing.T, tmp, sockDir, bootstrap, python string, guard ...string) *exec.Cmd {
	t.Helper()
	argv := []string{"unshare", "--pid", "--fork", "--kill-child", "--mount-proc", "sh", "-c", wrapperScript, "sh", tmp, sockDir, bootstrap, python}
	argv = append(argv, guard...)
	if os.Geteuid() != 0 {
		argv = append([]string{"sudo", "-n"}, argv...)
	}
	return exec.Command(argv[0], argv[1:]...)
}

var (
	capOnce sync.Once
	capErr  error
)

// capability prüft einmal, ob der Namensraum samt Wrapper hier möglich ist.
func capability(t *testing.T) {
	t.Helper()
	capOnce.Do(func() {
		for _, tool := range []string{"unshare", "sh"} {
			if _, err := exec.LookPath(tool); err != nil {
				capErr = fmt.Errorf("%s fehlt", tool)
				return
			}
		}
		if os.Geteuid() != 0 {
			if _, err := exec.LookPath("sudo"); err != nil {
				capErr = errors.New("weder root noch sudo")
				return
			}
		}
		if err := os.MkdirAll("/work", 0o755); err != nil {
			if os.Geteuid() != 0 {
				if out, err := exec.Command("sudo", "-n", "mkdir", "-p", "/work").CombinedOutput(); err != nil {
					capErr = fmt.Errorf("/work nicht anlegbar: %v %s", err, bytes.TrimSpace(out))
					return
				}
			} else {
				capErr = fmt.Errorf("/work nicht anlegbar: %v", err)
				return
			}
		}
		tmp, err := os.MkdirTemp("", "jnpt-guard-cap")
		if err != nil {
			capErr = err
			return
		}
		defer func() { _ = os.RemoveAll(tmp) }()
		py, _ := exec.LookPath("python3")
		boot := filepath.Join(tmp, "b.py")
		_ = os.WriteFile(boot, nil, 0o600)
		out, err := namespaceCommand(t, tmp, tmp, boot, py, "true").CombinedOutput()
		if err != nil {
			capErr = fmt.Errorf("unshare/mount nicht möglich: %v %s", err, bytes.TrimSpace(out))
		}
	})
	if capErr != nil {
		unavailable(t, capErr.Error())
	}
}

// guardProc ist ein laufender Wächter samt Fake-vermittler.
type guardProc struct {
	t       *testing.T
	ln      net.Listener
	cmd     *exec.Cmd
	started time.Time
	done    chan struct{}
	exit    int
	conns   chan net.Conn
}

// startGuard startet einen Wächter in eigenem Namensraum. needsPython meldet
// Tests an, die ein Skript laufen lassen.
func startGuard(t *testing.T, needsPython bool) *guardProc {
	t.Helper()
	bin, args := guardBinary(t)
	capability(t)
	py, err := exec.LookPath("python3")
	if err != nil && needsPython {
		unavailable(t, "kein python3")
	}
	boot, err := filepath.Abs("../../sandbox/bootstrap.py")
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	sockDir := filepath.Join(tmp, "sock")
	if err := os.Mkdir(sockDir, 0o755); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("unix", filepath.Join(sockDir, "sandbox.sock"))
	if err != nil {
		t.Fatal(err)
	}
	g := &guardProc{t: t, ln: ln, done: make(chan struct{}), conns: make(chan net.Conn, 8)}
	g.cmd = namespaceCommand(t, tmp, sockDir, boot, py, append([]string{bin}, args...)...)
	var out bytes.Buffer
	g.cmd.Stdout, g.cmd.Stderr = &out, &out
	// Enkel im Namensraum könnten die Ausgabe-Pipe offen halten; Wait soll trotzdem enden.
	g.cmd.WaitDelay = 5 * time.Second
	if err := g.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	g.started = time.Now()
	go g.acceptLoop()
	go func() {
		err := g.cmd.Wait()
		var ee *exec.ExitError
		switch {
		case err == nil:
			g.exit = 0
		case errors.As(err, &ee):
			g.exit = ee.ExitCode()
		default:
			g.exit = -2
		}
		close(g.done)
	}()
	t.Cleanup(func() {
		_ = ln.Close()
		select {
		case <-g.done:
		default:
			stopNamespace(g.cmd, tmp)
			<-g.done
		}
		if t.Failed() {
			t.Logf("Ausgabe des Wächters: %q", out.String())
		}
	})
	return g
}

func (g *guardProc) acceptLoop() {
	for {
		c, err := g.ln.Accept()
		if err != nil {
			return
		}
		g.conns <- c
	}
}

// accept wartet auf die nächste Verbindung des Wächters.
func (g *guardProc) accept() net.Conn {
	g.t.Helper()
	select {
	case c := <-g.conns:
		g.t.Cleanup(func() { _ = c.Close() })
		return c
	case <-time.After(konfSchranke):
		g.t.Fatal("der Wächter hat sich nicht mit dem Socket verbunden")
		return nil
	}
}

// noConn sagt, dass der Wächter innerhalb d keine weitere Verbindung öffnet.
func (g *guardProc) noConn(d time.Duration) bool {
	select {
	case c := <-g.conns:
		_ = c.Close()
		return false
	case <-time.After(d):
		return true
	}
}

// waitExit wartet auf das Ende des Wächters und liefert seinen Exit-Code.
func (g *guardProc) waitExit(d time.Duration) int {
	g.t.Helper()
	select {
	case <-g.done:
		return g.exit
	case <-time.After(d):
		g.t.Fatalf("der Wächter endet nicht innerhalb von %v", d)
		return -1
	}
}

// readFrame liest einen Rahmen mit Frist.
func readFrame(t *testing.T, c net.Conn, d time.Duration) ([]byte, error) {
	t.Helper()
	_ = c.SetReadDeadline(time.Now().Add(d))
	return frame.Read(c, 64<<20)
}

// readHello liest und prüft das hello.
func readHello(t *testing.T, c net.Conn) frame.Hello {
	t.Helper()
	p, err := readFrame(t, c, konfSchranke)
	if err != nil {
		t.Fatalf("kein hello: %v", err)
	}
	var raw map[string]any
	if err := json.Unmarshal(p, &raw); err != nil {
		t.Fatal(err)
	}
	keys := make([]string, 0, len(raw))
	for k := range raw {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	if want := []string{"instance", "isolation", "profile", "seccomp", "type"}; !slices.Equal(keys, want) {
		t.Fatalf("hello-Felder %v, want %v", keys, want)
	}
	var h frame.Hello
	if err := json.Unmarshal(p, &h); err != nil {
		t.Fatal(err)
	}
	return h
}

var instanceRe = regexp.MustCompile(`^[0-9a-f]{32}$`)

// expectClosedByGuard sagt, dass der Wächter die Verbindung von sich aus
// schließt (EOF), ohne dass der Test den Rahmen vervollständigt.
func expectClosedByGuard(t *testing.T, c net.Conn, d time.Duration) {
	t.Helper()
	_ = c.SetReadDeadline(time.Now().Add(d))
	if n, err := c.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Fatalf("Wächter schließt nicht (n=%d, err=%v) innerhalb von %v", n, err, d)
	}
}

func jobFrame(t *testing.T, script string, input string) frame.Job {
	t.Helper()
	return frame.Job{Type: frame.TypeJob, Entry: "main.py", Input: json.RawMessage(input),
		Files: []frame.File{{Path: "main.py", DataB64: base64.StdEncoding.EncodeToString([]byte(script))}}}
}

// outcome ist, was der vermittler von einem Lauf sieht.
type outcome struct {
	output string
	log    string
	exited *frame.Exited
	types  []string
	rest   bool // nach exited noch weitere Rahmen
	eof    time.Time
}

// collect liest bis zum exited und danach bis zum EOF des Wächters.
func collect(t *testing.T, c net.Conn) outcome {
	t.Helper()
	var o outcome
	for o.exited == nil {
		p, err := readFrame(t, c, konfSchranke)
		if err != nil {
			t.Fatalf("Lauf endet ohne exited: %v (bisher %v)", err, o.types)
		}
		typ, _ := frame.TypeOf(p)
		o.types = append(o.types, typ)
		switch typ {
		case frame.TypeOutput:
			var m frame.Output
			_ = json.Unmarshal(p, &m)
			o.output += m.Data
		case frame.TypeLog:
			var m frame.Log
			_ = json.Unmarshal(p, &m)
			o.log += m.Data
		case frame.TypeExited:
			var m frame.Exited
			if err := json.Unmarshal(p, &m); err != nil {
				t.Fatal(err)
			}
			o.exited = &m
		}
	}
	// Nach exited kommt nichts mehr, der Wächter schließt (V1: erst wenn der Baum tot ist).
	for {
		_ = c.SetReadDeadline(time.Now().Add(konfSchranke))
		p, err := frame.Read(c, 64<<20)
		if err != nil {
			if !errors.Is(err, io.EOF) {
				t.Fatalf("nach exited: %v", err)
			}
			o.eof = time.Now()
			return o
		}
		o.rest = true
		typ, _ := frame.TypeOf(p)
		o.types = append(o.types, typ)
	}
}

// runJob nimmt die Verbindung an, liest hello, schickt den job und sammelt den Lauf.
func runJob(t *testing.T, g *guardProc, job frame.Job) (outcome, time.Time) {
	t.Helper()
	c := g.accept()
	readHello(t, c)
	if err := frame.Write(c, job); err != nil {
		t.Fatal(err)
	}
	return collect(t, c), time.Now()
}

func scriptSource(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "probe", "scripts", name, "main.py"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// rawFrame schreibt Länge und Rest so, wie der Test sie vorgibt.
func rawHeader(n uint32) []byte {
	var h [4]byte
	binary.BigEndian.PutUint32(h[:], n)
	return h[:]
}

// TestConformance ist die Familie der Protokollproben. Jede Probe startet einen
// eigenen Wächter; sie laufen nebeneinander, weil jede Instanz mindestens
// MinLifetime (10,5 s) lebt.
func TestConformance(t *testing.T) {
	t.Run("hello", func(t *testing.T) {
		t.Parallel()
		g := startGuard(t, false)
		c := g.accept()
		h := readHello(t, c)
		if h.Type != frame.TypeHello || !instanceRe.MatchString(h.Instance) {
			t.Fatalf("hello = %+v", h)
		}
		if h.Isolation != "standard" && h.Isolation != "gvisor" {
			t.Errorf("isolation = %q", h.Isolation)
		}
		if h.Profile != "jnpt" && h.Profile != "other" {
			t.Errorf("profile = %q", h.Profile)
		}
		if h.Seccomp < 0 || h.Seccomp > 2 {
			t.Errorf("seccomp = %d", h.Seccomp)
		}
		// Genau ein hello je Verbindung; danach wartet der Wächter still auf den job.
		if p, err := readFrame(t, c, 1500*time.Millisecond); err == nil {
			t.Errorf("unaufgeforderter Rahmen nach hello: %s", p)
		}
		// Ohne job bleibt es bei einer Verbindung.
		if !g.noConn(500 * time.Millisecond) {
			t.Error("zweite Verbindung ohne Anlass")
		}
	})

	// Ein ungültiger job-Rahmen schließt die Verbindung, ohne dass etwas läuft.
	// Der Wächter verbindet sich neu und meldet dieselbe Instanz noch einmal;
	// die Überlänge wird am Längenpräfix erkannt, bevor Speicher belegt oder
	// ein Körper gelesen würde: der Test schickt nie einen Körper.
	for _, tc := range []struct {
		name string
		send func(c net.Conn)
	}{
		{"ueberlaenge_8MiB_plus_1", func(c net.Conn) { _, _ = c.Write(rawHeader(MaxJobFrame + 1)) }},
		{"ueberlaenge_4GiB", func(c net.Conn) { _, _ = c.Write(rawHeader(0xFFFFFFFF)) }},
		{"laenge_null", func(c net.Conn) { _, _ = c.Write(rawHeader(0)) }},
		{"kein_job", func(c net.Conn) { _ = frame.Write(c, map[string]string{"type": "hello"}) }},
		{"kein_json", func(c net.Conn) {
			_, _ = c.Write(append(rawHeader(5), "nope!"...))
		}},
	} {
		t.Run("job_abgelehnt/"+tc.name, func(t *testing.T) {
			t.Parallel()
			g := startGuard(t, false)
			c := g.accept()
			first := readHello(t, c)
			tc.send(c)
			expectClosedByGuard(t, c, 10*time.Second)
			c2 := g.accept()
			if second := readHello(t, c2); second.Instance != first.Instance {
				t.Errorf("Instanz wechselt nach abgelehntem job: %s → %s", first.Instance, second.Instance)
			}
		})
	}

	// Ein abgeschnittener job-Rahmen (der vermittler stirbt mitten im Senden)
	// startet nichts; der Wächter verbindet sich neu.
	for _, tc := range []struct {
		name string
		send func(c net.Conn)
	}{
		{"kopf_2_von_4_Byte", func(c net.Conn) { _, _ = c.Write(rawHeader(100)[:2]) }},
		{"koerper_10_von_100_Byte", func(c net.Conn) { _, _ = c.Write(append(rawHeader(100), "0123456789"...)) }},
	} {
		t.Run("job_abgeschnitten/"+tc.name, func(t *testing.T) {
			t.Parallel()
			g := startGuard(t, false)
			c := g.accept()
			first := readHello(t, c)
			tc.send(c)
			_ = c.Close()
			c2 := g.accept()
			if second := readHello(t, c2); second.Instance != first.Instance {
				t.Errorf("Instanz wechselt: %s → %s", first.Instance, second.Instance)
			}
			if !g.noConn(500 * time.Millisecond) {
				t.Error("weitere Verbindung ohne Anlass")
			}
		})
	}

	t.Run("lauf_ok_und_reihenfolge", func(t *testing.T) {
		t.Parallel()
		g := startGuard(t, true)
		o, _ := runJob(t, g, jobFrame(t, "print('ok')", `{}`))
		if o.exited == nil || o.exited.Code != 0 || o.exited.Signal != 0 || o.output != "ok\n" {
			t.Fatalf("Lauf: %+v output=%q", o.exited, o.output)
		}
		if o.rest {
			t.Errorf("Rahmen nach exited: %v", o.types)
		}
		if code := g.waitExit(konfSchranke); code != 0 {
			t.Errorf("Exit-Code des Wächters = %d, want 0", code)
		}
		// Mindestlebenszeit B1: nie früher als 10,5 s nach dem Start.
		if lived := time.Since(g.started); lived < MinLifetime-300*time.Millisecond {
			t.Errorf("Instanz lebte nur %v, want >= %v", lived, MinLifetime)
		}
	})

	// Die Grenze des job-Rahmens liegt bei genau 8 MiB: so groß wird er noch
	// gelesen, einen Byte mehr lehnt der Wächter ab (siehe oben).
	t.Run("job_genau_8MiB_wird_angenommen", func(t *testing.T) {
		t.Parallel()
		g := startGuard(t, true)
		job := jobFrame(t, "import januaport\nprint(len(januaport.input['p']))", `{"p":""}`)
		base, _ := json.Marshal(job)
		pad := MaxJobFrame - len(base)
		job.Input = json.RawMessage(`{"p":"` + strings.Repeat("x", pad) + `"}`)
		if body, _ := json.Marshal(job); len(body) != MaxJobFrame {
			t.Fatalf("Testrahmen %d Byte, want %d", len(body), MaxJobFrame)
		}
		o, _ := runJob(t, g, job)
		if o.exited == nil || o.exited.Code != 0 || o.output != fmt.Sprintf("%d\n", pad) {
			t.Fatalf("Lauf: %+v output=%q", o.exited, o.output)
		}
	})

	// V1 auf Seiten des Wächters: eine Verbindung, ein job. Ein zweiter job auf
	// derselben Verbindung startet nichts, und der Wächter öffnet keine zweite
	// Verbindung. (Die Ablehnung einer zweiten Sandbox-Verbindung ist Sache des vermittlers.)
	t.Run("zweiter_job_und_zweite_verbindung", func(t *testing.T) {
		t.Parallel()
		g := startGuard(t, true)
		c := g.accept()
		readHello(t, c)
		if err := frame.Write(c, jobFrame(t, "import time\nprint('A', flush=True)\ntime.sleep(2)", `{}`)); err != nil {
			t.Fatal(err)
		}
		if err := frame.Write(c, jobFrame(t, "print('B')", `{}`)); err != nil {
			t.Fatal(err)
		}
		if !g.noConn(2500 * time.Millisecond) {
			t.Error("der Wächter öffnet während des Laufs eine zweite Verbindung")
		}
		o := collect(t, c)
		if o.output != "A\n" || o.exited == nil || o.exited.Code != 0 {
			t.Fatalf("Ausgabe %q exited %+v: der zweite job lief mit", o.output, o.exited)
		}
		if code := g.waitExit(konfSchranke); code != 0 {
			t.Errorf("Exit-Code des Wächters = %d", code)
		}
	})

	// EOF mitten im Lauf (der vermittler ist weg, Wandzeit, Grenze): der Wächter
	// bricht ab, sendet kein exited, räumt alles ab und endet mit 0, frühestens
	// nach MinLifetime.
	t.Run("eof_mitten_im_lauf", func(t *testing.T) {
		t.Parallel()
		g := startGuard(t, true)
		c := g.accept()
		readHello(t, c)
		script := "import subprocess, sys, time\nsubprocess.Popen(['sleep', '300'])\nprint('lauf', flush=True)\ntime.sleep(300)"
		if err := frame.Write(c, jobFrame(t, script, `{}`)); err != nil {
			t.Fatal(err)
		}
		for {
			p, err := readFrame(t, c, konfSchranke)
			if err != nil {
				t.Fatalf("Lauf startet nicht: %v", err)
			}
			if typ, _ := frame.TypeOf(p); typ == frame.TypeOutput {
				break
			}
		}
		closedAt := time.Now()
		_ = c.Close()
		code := g.waitExit(konfSchranke)
		if code != 0 {
			t.Errorf("Exit-Code des Wächters = %d, want 0 (Prozessbaum ohne Rest)", code)
		}
		if lived := time.Since(g.started); lived < MinLifetime-300*time.Millisecond {
			t.Errorf("Instanz lebte nur %v, want >= %v", lived, MinLifetime)
		}
		t.Logf("EOF mitten im Lauf: Wächter endete %.1f s nach dem Schließen, Exit 0", time.Since(closedAt).Seconds())
	})
}

// TestConformanceSkipPolicy ist die Mutationsprobe zu R1: Ohne Binary schlägt
// der Protokolltest bei CI=true fehl und überspringt lokal.
func TestConformanceSkipPolicy(t *testing.T) {
	run := func(ci string) (string, error) {
		cmd := exec.Command(os.Args[0], "-test.run", "^TestConformance$/^hello$", "-test.v")
		cmd.Env = append(os.Environ(), envGuardBin+"=", "CI="+ci)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	out, err := run("true")
	if err == nil || !strings.Contains(out, "kein Überspringen (R1)") {
		t.Fatalf("CI=true ohne %s muss fehlschlagen, war: err=%v\n%s", envGuardBin, err, out)
	}
	out, err = run("")
	if err != nil || !strings.Contains(out, "SKIP") {
		t.Fatalf("lokal ohne %s muss überspringen, war: err=%v\n%s", envGuardBin, err, out)
	}
}

// Die feste Umgebungstabelle des Wächters (Vertrag A.2). Der Test des
// Skripts unten vergleicht gegen dieses Literal, nicht gegen childEnv(), damit
// ein zweiter Wächter denselben Wortlaut erfüllen muss.
var vertragUmgebung = map[string]string{
	"PATH":                 "/usr/local/bin:/usr/bin:/bin",
	"HOME":                 "/work",
	"TMPDIR":               "/tmp",
	"LANG":                 "C.UTF-8",
	"OPENBLAS_NUM_THREADS": "1",
	"OMP_NUM_THREADS":      "1",
}

func TestChildEnvEntsprichtVertragsTabelle(t *testing.T) {
	got := map[string]string{}
	for _, kv := range childEnv() {
		k, v, _ := strings.Cut(kv, "=")
		got[k] = v
	}
	if fmt.Sprint(got) != fmt.Sprint(vertragUmgebung) {
		t.Fatalf("childEnv() = %v, Vertrag = %v", got, vertragUmgebung)
	}
}

// TestConformanceProbeScripts lässt die Sonden-Skripte W1 bis W6 der
// Docker-Sonden (probe/waechter_test.go) ohne Docker gegen das Wächter-Binary
// laufen und prüft die rohen Rahmen. Gemessen wird damit das, was der Wächter
// dem vermittler meldet (exited-Rahmen, Ausgabe), nicht die Klasse danach.
func TestConformanceProbeScripts(t *testing.T) {
	type check func(t *testing.T, o outcome)
	okJSON := func(t *testing.T, o outcome) map[string]any {
		t.Helper()
		if o.exited == nil || o.exited.Code != 0 || o.exited.Signal != 0 {
			t.Fatalf("Skript endet nicht sauber: %+v", o.exited)
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(o.output), &m); err != nil {
			t.Fatalf("Ausgabe kein JSON: %q", o.output)
		}
		return m
	}
	cases := []struct {
		name, script, input string
		check               check
	}{
		{"W1_fds", "waechter_fds", `{}`, func(t *testing.T, o outcome) {
			m := okJSON(t, o)
			if fmt.Sprint(m["offen"]) != "[0 1 2 3]" {
				t.Errorf("offene fds = %v, want [0 1 2 3]", m["offen"])
			}
			arten, _ := m["arten"].(map[string]any)
			if arten["3"] != "socket" || arten["2"] != "chr" || m["fd2"] != "/dev/null" {
				t.Errorf("fd3=%v fd2=%v → %v", arten["3"], arten["2"], m["fd2"])
			}
			t.Logf("W1: fds %v, Arten %v", m["offen"], arten)
		}},
		{"W2_signale", "waechter_signale", `{}`, func(t *testing.T, o outcome) {
			m := okJSON(t, o)
			selbst, _ := m["selbst"].(map[string]any)
			kind, _ := m["kind"].(map[string]any)
			for _, k := range []string{"SigBlk", "SigIgn", "SigCgt"} {
				if kind[k] != "0000000000000000" {
					t.Errorf("Kind: %s = %v, want leer", k, kind[k])
				}
			}
			if selbst["SigBlk"] != "0000000000000000" {
				t.Errorf("Skript: SigBlk = %v, want leer", selbst["SigBlk"])
			}
			// Python ignoriert selbst SIGPIPE (13) und SIGXFSZ (25).
			if ign, _ := selbst["SigIgn"].(string); ign != "0000000001001000" {
				t.Errorf("Skript: SigIgn = %v, want nur SIGPIPE und SIGXFSZ (Python)", selbst["SigIgn"])
			}
			t.Logf("W2: Skript %v, Kind %v", selbst, kind)
		}},
		{"W3_env", "waechter_env", `{}`, func(t *testing.T, o outcome) {
			m := okJSON(t, o)
			got := map[string]string{}
			for k, v := range m {
				got[k], _ = v.(string)
			}
			if fmt.Sprint(got) != fmt.Sprint(vertragUmgebung) {
				t.Errorf("Umgebung = %v, Vertrag = %v", got, vertragUmgebung)
			}
		}},
		{"W4_zombies", "waechter_zombies", `{"modus":"erzeugen"}`, func(t *testing.T, o outcome) {
			m := okJSON(t, o)
			t.Logf("W4: Zombies während des Laufs (nur Messwert): %v von %v", m["zombies_waehrend"], m["erzeugt"])
		}},
		{"W5_exit0", "waechter_ende", `{"modus":"exit0"}`, exitedIs(0, 0)},
		{"W5_exit1", "waechter_ende", `{"modus":"exit1"}`, exitedIs(1, 0)},
		{"W5_exit3", "waechter_ende", `{"modus":"exit3"}`, exitedIs(3, 0)},
		// H1 (Ilka, #1923): Waisen beim Wächter dürfen den Status des direkten Kindes nicht verschlucken.
		{"W5_exit3_waisen", "waechter_ende", `{"modus":"exit3_waisen"}`, exitedIs(3, 0)},
		{"W5_sigkill", "waechter_ende", `{"modus":"sigkill"}`, exitedIs(-1, 9)},
		{"W5_sigsegv", "waechter_ende", `{"modus":"sigsegv"}`, exitedIs(-1, 11)},
		// Der Kanal bricht mitten im Rahmen ab, das Skript endet regulär: der
		// Wächter meldet das Skriptende, nicht den Kanalfehler.
		{"W6_kopf", "waechter_rahmen", `{"modus":"kopf"}`, exitedIs(0, 0)},
		{"W6_koerper", "waechter_rahmen", `{"modus":"koerper"}`, exitedIs(0, 0)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			g := startGuard(t, true)
			o, _ := runJob(t, g, jobFrame(t, scriptSource(t, tc.script), tc.input))
			tc.check(t, o)
			if code := g.waitExit(konfSchranke); code != 0 {
				t.Errorf("Exit-Code des Wächters = %d, want 0 (kein Rest im Prozessbaum)", code)
			}
		})
	}
}

// exitedIs prüft den rohen exited-Rahmen: Code und Signal.
func exitedIs(code, signal int) func(*testing.T, outcome) {
	return func(t *testing.T, o outcome) {
		t.Helper()
		if o.exited == nil || o.exited.Code != code || o.exited.Signal != signal {
			t.Fatalf("exited = %+v, want code=%d signal=%d", o.exited, code, signal)
		}
		if o.exited.ErrorType != "" {
			t.Errorf("error_type %q ohne Ausnahme", o.exited.ErrorType)
		}
	}
}
