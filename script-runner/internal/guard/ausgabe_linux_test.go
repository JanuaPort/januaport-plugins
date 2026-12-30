//go:build linux

// Vollständige Ausgabe nach dem Skriptende (JanuaPort/januaport#2334): Ein
// Lauf endet nur dann mit exited, wenn alles gesendet ist, was das Skript
// geschrieben hat. Läuft gegen beide Wächter (JNPT_GUARD_BIN).
package guard

import (
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/januaport/januaport-plugins/laufkern/frame"
)

const grossBytes = 900 << 10

// grossSkript vergrößert seine Ausgabe-Pipe: So endet es auch dann, wenn der
// vermittler noch nichts abholt, und der Rest liegt beim Wächter.
const grossSkript = `import fcntl, os
fcntl.fcntl(1, fcntl.F_SETPIPE_SZ, 1 << 20)
os.write(1, b"a" * (900 << 10))
`

// enkelSkript hinterlässt einen Prozess, der stdout offen hält.
const enkelSkript = `import subprocess, sys
subprocess.Popen([sys.executable, "-c", "import time; time.sleep(60)"])
print("fertig")
`

// startJob nimmt die Verbindung an und schickt den Auftrag.
func startJob(t *testing.T, g *guardProc, script string) net.Conn {
	t.Helper()
	c := g.accept()
	readHello(t, c)
	if err := frame.Write(c, jobFrame(t, script, `{}`)); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestConformanceAusgabe(t *testing.T) {
	t.Run("langsamer_leser_bekommt_alles", func(t *testing.T) {
		t.Parallel()
		g := startGuard(t, true)
		c := startJob(t, g, grossSkript)
		// Niemand liest; das Skript ist längst beendet.
		time.Sleep(2 * time.Second)
		o := collect(t, c)
		if o.exited.Code != 0 || o.exited.Signal != 0 || o.rest {
			t.Fatalf("exited = %+v, danach noch Rahmen: %v", o.exited, o.rest)
		}
		if len(o.output) != grossBytes {
			t.Fatalf("Ausgabe %d von %d Byte, trotzdem exited 0", len(o.output), grossBytes)
		}
		if code := g.waitExit(konfSchranke); code != 0 {
			t.Errorf("Exit-Code des Wächters = %d, want 0", code)
		}
	})

	t.Run("blockierter_leser_endet_ohne_exited", func(t *testing.T) {
		t.Parallel()
		g := startGuard(t, true)
		start := time.Now()
		c := startJob(t, g, grossSkript)
		// Der vermittler liest nie: Der Wächter gibt auf und endet.
		if code := g.waitExit(konfSchranke); code != 0 {
			t.Errorf("Exit-Code des Wächters = %d, want 0", code)
		}
		if d := time.Since(start); d < 9*time.Second {
			t.Errorf("aufgegeben schon nach %v", d)
		}
		// Was noch im Puffer liegt, endet ohne exited: beim vermittler nie ok.
		var bytes int
		for {
			p, err := readFrame(t, c, konfSchranke)
			if err != nil {
				break
			}
			switch typ, _ := frame.TypeOf(p); typ {
			case frame.TypeExited:
				t.Fatalf("exited trotz unvollständiger Ausgabe (%d Byte): %s", bytes, p)
			case frame.TypeOutput:
				var m frame.Output
				_ = json.Unmarshal(p, &m)
				bytes += len(m.Data)
			}
		}
		if bytes >= grossBytes {
			t.Fatalf("die Probe blockiert nicht: %d Byte kamen an", bytes)
		}
	})

	t.Run("enkel_mit_offenem_stdout_verlaengert_nicht", func(t *testing.T) {
		t.Parallel()
		g := startGuard(t, true)
		start := time.Now()
		c := startJob(t, g, enkelSkript)
		o := collect(t, c)
		if o.exited.Code != 0 || o.exited.Signal != 0 || strings.TrimSpace(o.output) != "fertig" {
			t.Fatalf("exited = %+v, Ausgabe %q", o.exited, o.output)
		}
		// o.eof liegt hinter der Mindestlebenszeit; weit unter den 60 s des Enkels.
		if d := o.eof.Sub(start); d > MinLifetime+5*time.Second {
			t.Errorf("Lauf endet erst nach %v", d)
		}
		if code := g.waitExit(konfSchranke); code != 0 {
			t.Errorf("Exit-Code des Wächters = %d, want 0", code)
		}
	})
}

// Kanal stdio: stdout des Skripts ist das Protokoll. Dieselbe Regel wie beim
// Socket; in-process, weil der Kanal nur beim Go-Wächter besteht.

// logSkript schreibt vier Stücke einzeln, zusammen 32 KiB.
const logSkript = `import os, time
for i in range(4):
    os.write(1, b"z" * 8192)
    time.sleep(0.2)
`

// langsamStdio startet einen stdio-Lauf, dessen Gegenstelle eine Pipe von
// 4 KiB hat und zunächst nichts liest.
func langsamStdio(t *testing.T) *stdioProbe {
	t.Helper()
	p := startStdio(t)
	raw, err := p.out.SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	// Nicht über Fd(): das nähme der Datei die Lesefrist.
	var fehler error
	if err := raw.Control(func(fd uintptr) {
		_, fehler = unix.FcntlInt(fd, unix.F_SETPIPE_SZ, 4096)
	}); err != nil || fehler != nil {
		t.Fatal(err, fehler)
	}
	p.send(t, jobFrame(t, logSkript, `{}`))
	return p
}

func TestStdioAusgabeLangsamerLeser(t *testing.T) {
	p := langsamStdio(t)
	time.Sleep(2 * time.Second)
	if err := p.out.SetReadDeadline(time.Now().Add(20 * time.Second)); err != nil {
		t.Fatal(err)
	}
	log := 0
	for {
		switch v := p.read(t).(type) {
		case *frame.Log:
			log += len(v.Data)
			continue
		case *frame.Exited:
			if v.Code != 0 || log != 32<<10 {
				t.Fatalf("Log %d von %d Byte, exited %+v", log, 32<<10, v)
			}
		default:
			t.Fatalf("Rahmen %T", v)
		}
		break
	}
	p.end(t, false, false)
}

func TestStdioAusgabeBlockiert(t *testing.T) {
	for _, tc := range []struct {
		name string
		// schliessen: die Gegenstelle gibt während des Wartens auf.
		schliessen   bool
		frueh, spaet time.Duration
	}{
		{"nie gelesen", false, 9 * time.Second, 20 * time.Second},
		{"Eingang geschlossen", true, 0, 5 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start := time.Now()
			p := langsamStdio(t)
			if tc.schliessen {
				time.Sleep(1500 * time.Millisecond)
				if err := p.in.Close(); err != nil {
					t.Fatal(err)
				}
			}
			select {
			case r := <-p.done:
				if !r.aborted {
					t.Fatalf("unvollständig und nicht abgebrochen: %+v", r.exited)
				}
				if d := time.Since(start); d < tc.frueh {
					t.Fatalf("aufgegeben schon nach %v", d)
				}
			case <-time.After(tc.spaet):
				t.Fatal("Wächter läuft weiter")
			}
		})
	}
}
