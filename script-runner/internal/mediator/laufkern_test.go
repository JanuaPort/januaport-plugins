package mediator

import (
	"crypto/sha256"
	"io"
	"net"
	"os"
	"testing"
	"time"

	"github.com/januaport/januaport-plugins/laufkern"
	"github.com/januaport/januaport-plugins/laufkern/frame"
)

func TestProfilJNPT(t *testing.T) {
	b, err := os.ReadFile("../../seccomp/jnpt-sandbox-seccomp.json")
	if err != nil {
		t.Fatal(err)
	}
	if sha256.Sum256(b) != sha256.Sum256([]byte(laufkern.JNPT())) {
		t.Fatal("Seccomp-Profile weichen ab")
	}
}

func TestUnixFremdfeldHello(t *testing.T) {
	e := newEnv(t, nil)
	var c net.Conn
	var err error
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
		c, err = net.Dial("unix", e.sock)
		if err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	if err := frame.Write(c, map[string]any{"type": "hello", "seccomp": 2, "instance": "abc", "profile": "jnpt", "isolation": "standard", "job_id": "fremd"}); err != nil {
		t.Fatal(err)
	}
	_ = c.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := frame.Read(c, frame.MaxFromSandbox); err != io.EOF {
		t.Fatal(err)
	}
}

func TestUnixRahmenAbweisung(t *testing.T) {
	for _, typ := range []string{"tool_call", "etl_open", "exited", "hello", "unbekannt"} {
		t.Run(typ, func(t *testing.T) {
			e := newEnv(t, nil)
			e.writePins(e.quickPin())
			done := e.oneRun("abc", func(g *fakeGuard, _ frame.Job) {
				m := map[string]any{"type": typ}
				if typ == "tool_call" || typ == "etl_open" || typ == "exited" {
					m["token"] = "fremd"
				}
				g.send(m)
				_ = g.waitEOF()
			})
			e.waitReady("quick")
			meta := runMeta(t, e.mustCall("quick", map[string]any{}))
			<-done
			if meta["end"] != "limit" || meta["detail"] != "frame" {
				t.Fatal(meta)
			}
		})
	}
}
