package guard

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/januaport/januaport-plugins/laufkern/frame"
	"github.com/januaport/januaport-plugins/laufkern/runlog"
)

type stdioProbe struct {
	in, out *os.File
	pipes   string
	work    string
	done    chan *runState
}

func startStdio(t *testing.T) *stdioProbe {
	t.Helper()
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 fehlt")
	}
	boot, err := filepath.Abs("../../sandbox/bootstrap.py")
	if err != nil {
		t.Fatal(err)
	}
	pipe := func() (*os.File, *os.File) {
		a, b, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = b.Close(); _ = a.Close() })
		return a, b
	}
	stdin, in := pipe()
	out, stdout := pipe()
	if err := out.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	link := func(f *os.File) string {
		s, err := os.Readlink(fmt.Sprintf("/proc/self/fd/%d", f.Fd()))
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	p := &stdioProbe{in: in, out: out, pipes: fmt.Sprintf("[%q,%q]", link(stdin), link(stdout)), work: t.TempDir(), done: make(chan *runState, 1)}
	cfg := Config{WorkDir: p.work, Python: py, Bootstrap: boot, Stdio: true}
	go func() {
		r := &runState{}
		r.runStdio(cfg, selfHello(), stdin, stdout)
		r.SendExited()
		// Ein später Pumpenschreibzugriff darf exited nicht überholen.
		if !r.aborted {
			_ = r.sendLog("verspätet")
		}
		_ = stdout.Close()
		p.done <- r
	}()
	h, ok := p.read(t).(*frame.Hello)
	if !ok || h.Seccomp != selfSeccomp() || h.Profile != selfProfile() || h.Instance == "" {
		t.Fatalf("hello: %+v", h)
	}
	return p
}

func (p *stdioProbe) read(t *testing.T) any {
	t.Helper()
	b, err := frame.Read(p.out, frame.MaxFromSandbox)
	if err != nil {
		t.Fatal(err)
	}
	v, err := frame.Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func (p *stdioProbe) send(t *testing.T, v any) {
	t.Helper()
	if err := frame.Write(p.in, v); err != nil {
		t.Fatal(err)
	}
}

func (p *stdioProbe) end(t *testing.T, aborted, killed bool) {
	t.Helper()
	select {
	case r := <-p.done:
		if r.aborted != aborted || killed && (r.exited == nil || r.exited.Signal != 9) {
			t.Fatalf("Abbruch=%v Status=%+v", r.aborted, r.exited)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Wächter läuft weiter")
	}
	if b, err := io.ReadAll(p.out); err != nil || len(b) != 0 {
		t.Fatalf("Rest nach Ende: %d Byte, %v", len(b), err)
	}
}

// Unter dem JNPT-Profil gezielt mit -run Stdio ausführen. Die übrigen
// Wächtertests erwarten ausdrücklich das Docker-Standardprofil.
func TestStdioProfil(t *testing.T) {
	if selfProfile() != "jnpt" {
		t.Skip("benötigt jnpt-sandbox-seccomp.json")
	}
	p := startStdio(t)
	if selfSeccomp() != 2 {
		t.Fatal("Seccomp nicht aktiv")
	}
	_ = p.in.Close()
	p.end(t, true, false)
}

func TestStdioFD(t *testing.T) {
	p := startStdio(t)
	p.send(t, jobFrame(t, `import os,januaport
fds={os.readlink("/proc/self/fd/"+n) for n in os.listdir("/proc/self/fd") if os.path.exists("/proc/self/fd/"+n)}
assert len(januaport.input)==2 and not fds.intersection(januaport.input),fds
assert os.readlink("/proc/self/fd/3").startswith("socket:")
assert januaport.call("probe")["ok"]
os.write(1,b"stdout")
os.write(2,b"stderr")
os.write(1,b"x"*100000)
`, p.pipes))
	c, ok := p.read(t).(*frame.ToolCall)
	if !ok {
		t.Fatal("Kind meldet keinen Werkzeugaufruf")
	}
	p.send(t, frame.ToolResult{Type: "tool_result", ID: c.ID, Result: json.RawMessage(`{"ok":true}`)})
	var log strings.Builder
	for {
		switch v := p.read(t).(type) {
		case *frame.Log:
			log.WriteString(v.Data)
		case *frame.Exited:
			if v.Code != 0 || !strings.HasPrefix(log.String(), "stdoutx") || strings.Contains(log.String(), "stderr") || log.Len() > runlog.MaxBytes || !strings.HasSuffix(log.String(), runlog.Marker) {
				t.Fatalf("Ende %+v, Log %d", v, log.Len())
			}
			p.end(t, false, false)
			return
		default:
			t.Fatalf("unerwarteter Rahmen %T", v)
		}
	}
}

func TestStdioAusnahmeOhneStderr(t *testing.T) {
	p := startStdio(t)
	// Den Traceback ausdrücklich nach fd 2 schreiben. Der Bootstrap fängt
	// die erneut ausgelöste Ausnahme selbst ab und meldet nur Typ und Ort.
	p.send(t, jobFrame(t, `import traceback
print("sichtbar", flush=True)
try:
    raise ValueError("M6-KANARIE")
except ValueError:
    traceback.print_exc()
    raise
`, "{}"))
	var log strings.Builder
	for {
		switch v := p.read(t).(type) {
		case *frame.Log:
			log.WriteString(v.Data)
		case *frame.Exited:
			p.end(t, false, false)
			if v.Code != 1 || v.ErrorType != "ValueError" || v.ErrorAt != "main.py:4" {
				t.Fatalf("Fehlermetadaten: %+v", v)
			}
			if log.String() != "sichtbar\n" {
				t.Fatalf("stdout oder stderr im Log falsch, Kanarie enthalten: %v", strings.Contains(log.String(), "M6-KANARIE"))
			}
			return
		default:
			t.Fatalf("unerwarteter Rahmen %T", v)
		}
	}
}

func TestStdioAbbruch(t *testing.T) {
	for name, msg := range map[string]string{
		"EOF": "", "EOFBlockiert": "", "Laenge": "", "Zweitjob": `{"type":"job"}`, "Art": `{"type":"fremd"}`,
		"Feld":    `{"type":"tool_result","token":"x"}`,
		"Doppelt": `{"type":"tool_result","id":1,"id":2}`,
	} {
		t.Run(name, func(t *testing.T) {
			p := startStdio(t)
			p.send(t, jobFrame(t, "import time,januaport\njanuaport.log('bereit')\ntime.sleep(8)", "{}"))
			if _, ok := p.read(t).(*frame.Log); !ok {
				t.Fatal("Kind fehlt")
			}
			if name == "EOFBlockiert" {
				p.send(t, frame.ToolResult{Type: "tool_result", Result: json.RawMessage(`"` + strings.Repeat("x", 2<<20) + `"`)})
			}
			if name == "Laenge" {
				if _, err := p.in.Write([]byte{0, 128, 0, 1}); err != nil {
					t.Fatal(err)
				}
			} else if msg == "" {
				_ = p.in.Close()
			} else {
				p.send(t, json.RawMessage(msg))
			}
			p.end(t, true, true)
		})
	}
}

func TestStdioStau(t *testing.T) {
	p := startStdio(t)
	p.send(t, jobFrame(t, "import time,januaport\njanuaport.log('bereit')\ntime.sleep(8)", "{}"))
	if _, ok := p.read(t).(*frame.Log); !ok {
		t.Fatal("Kind fehlt")
	}
	p.send(t, frame.ToolResult{Type: "tool_result", Result: json.RawMessage(`"` + strings.Repeat("x", 2<<20) + `"`)})
	for range 2 {
		p.send(t, frame.ToolResult{Type: "tool_result"})
	}
	p.end(t, true, true)
}

func TestStdioJob(t *testing.T) {
	for name, msg := range map[string]string{
		"Art":        `{"type":"fremd","entry":"main.py"}`,
		"Feld":       `{"type":"job","token":"x","entry":"main.py"}`,
		"Dateifeld":  `{"type":"job","entry":"main.py","files":[{"path":"main.py","extra":1}]}`,
		"Schreibung": `{"type":"job","entry":"main.py","Entry":"main.py"}`,
		"Pfad":       `{"type":"job","entry":"main.py","files":[{"path":"../main.py"}]}`,
		"Base64":     `{"type":"job","entry":"main.py","files":[{"path":"main.py","data_b64":"!"}]}`,
		"Phase":      `{"type":"tool_result","id":1}`,
		"Einstieg":   `{"type":"job","entry":"../main.py"}`,
		"Laenge":     "",
	} {
		t.Run(name, func(t *testing.T) {
			p := startStdio(t)
			if msg == "" {
				// 8 MiB + 1, ohne Körper, stdin bleibt offen.
				if _, err := p.in.Write([]byte{0, 128, 0, 1}); err != nil {
					t.Fatal(err)
				}
			} else {
				p.send(t, json.RawMessage(msg))
			}
			p.end(t, true, false)
		})
	}
	t.Run("Libs", func(t *testing.T) {
		p := startStdio(t)
		job := jobFrame(t, "pass", "{}")
		job.Libs = "../fremd"
		p.send(t, job)
		if ex, ok := p.read(t).(*frame.Exited); !ok || ex.Code != 1 || ex.ErrorType != "" {
			t.Fatalf("libs: %+v", ex)
		}
		p.end(t, false, false)
		if _, err := os.Stat(filepath.Join(p.work, "pin")); !os.IsNotExist(err) {
			t.Fatalf("libs vor dem Schreiben prüfen: %v", err)
		}
	})
	t.Run("Dateizahl", func(t *testing.T) {
		p := startStdio(t)
		job := jobFrame(t, "pass", "{}")
		for i := range 1000 {
			job.Files = append(job.Files, frame.File{Path: fmt.Sprintf("f%d", i)})
		}
		p.send(t, job)
		p.end(t, true, false)
	})
	t.Run("Baum", func(t *testing.T) {
		p := startStdio(t)
		job := jobFrame(t, "pass", "{}")
		job.Files = append(job.Files, frame.File{Path: "daten", DataB64: base64.StdEncoding.EncodeToString(make([]byte, 4<<20))})
		p.send(t, job)
		p.end(t, true, false)
	})
}
