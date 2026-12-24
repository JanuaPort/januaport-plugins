package mediator

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/januaport/januaport-plugins/script-runner/internal/contract"
)

func withPinLoadTimeout(d time.Duration) envOpt {
	return func(c *Config) { c.PinLoadTimeout = d }
}

func (f *fixture) mktree(entries string) string {
	f.t.Helper()
	cmd := exec.Command("git", "mktree")
	cmd.Dir = f.work
	cmd.Stdin = strings.NewReader(entries)
	out, err := cmd.CombinedOutput()
	if err != nil {
		f.t.Fatalf("git mktree: %v\n%s", err, out)
	}
	return strings.TrimSpace(string(out))
}

// addFolderTree hängt den Ordner name an: acht Ebenen zu je zehn Ordnern, mehr
// als die Grenze zulässt. f.commit ist danach der neue, freigegebene Commit.
func (f *fixture) addFolderTree(name string) {
	f.t.Helper()
	id := f.mktree("")
	for range 8 {
		var b strings.Builder
		for i := range 10 {
			fmt.Fprintf(&b, "040000 tree %s\td%d\n", id, i)
		}
		id = f.mktree(b.String())
	}
	root := f.mktree(f.git(f.work, "ls-tree", "HEAD") + "\n040000 tree " + id + "\t" + name + "\n")
	f.commit = f.git(f.work, "commit-tree", root, "-p", "HEAD", "-m", "c")
	f.approve()
}

// commitAll veröffentlicht die neuen Dateien als freigegebenen Commit.
func (f *fixture) commitAll() {
	f.t.Helper()
	f.git(f.work, "add", "-A")
	f.git(f.work, "commit", "-q", "-m", "c")
	f.commit = f.git(f.work, "rev-parse", "HEAD")
	f.approve()
}

// approve schiebt f.commit in den Store und gibt ihn frei.
func (f *fixture) approve() {
	f.t.Helper()
	f.git(f.work, "push", "-q", filepath.Join(f.store, "store.git"), f.commit+":refs/heads/main")
	if err := os.WriteFile(filepath.Join(f.store, "approved", f.commit), []byte("ssh://git@git.example.com/org/scripts.git"), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) looseObject(path string) string {
	f.t.Helper()
	id := f.blob(path)
	return filepath.Join(f.store, "store.git", "objects", id[:2], id[2:])
}

// stallBlob ersetzt das lose Objekt von path durch eine Pipe ohne Schreiber:
// git wartet beim Lesen, bis jemand den Prozess beendet. Die Rückgabe stellt
// das Objekt wieder her.
func (f *fixture) stallBlob(path string) (restore func()) {
	f.t.Helper()
	obj := f.looseObject(path)
	data, err := os.ReadFile(obj)
	if err != nil {
		f.t.Fatal(err)
	}
	if err := os.Remove(obj); err != nil {
		f.t.Fatal(err)
	}
	if err := syscall.Mkfifo(obj, 0o644); err != nil {
		// In der CI darf der Nachweis nicht unbemerkt ausfallen.
		if os.Getenv("CI") != "" {
			f.t.Fatal("Pipes nicht verfügbar:", err)
		}
		f.t.Skip("Pipes nicht verfügbar:", err)
	}
	return func() {
		f.t.Helper()
		if err := os.Remove(obj); err != nil {
			f.t.Fatal(err)
		}
		if err := os.WriteFile(obj, data, 0o444); err != nil {
			f.t.Fatal(err)
		}
	}
}

func (e *env) waitTools(want string, ohne string) {
	e.t.Helper()
	waitUntil(e.t, 5*time.Second, "Werkzeug "+want+" ohne "+ohne, func() bool {
		var names []string
		for _, tool := range e.listTools().Tools {
			names = append(names, tool.Name)
		}
		return slices.Contains(names, want) && !slices.Contains(names, ohne)
	})
}

// Der Ablauf der Frist ist vorübergehend: Sobald der Pin lädt, gilt er.
func TestAbgelaufeneFristWirdNichtGemerkt(t *testing.T) {
	fx := newFixture(t)
	fx.write("slow/jnpt-script.yaml", strings.Replace(quickManifest, "name: quick", "name: slow", 1))
	fx.write("slow/main.py", "print('slow')\n")
	fx.commitAll()
	restore := fx.stallBlob("slow/main.py")
	e := newEnvFx(t, fx, []pinRow{{Name: "slow", Path: "slow", Commit: fx.commit}}, withPinLoadTimeout(300*time.Millisecond))
	dialGuard(t, e.sock, "i1", 2)
	if s, r := e.pinState("slow"); s != contract.StatePending || r != "" {
		t.Fatalf("Pin = %s/%s, erwartet pending", s, r)
	}
	restore()
	e.waitTools("slow", "")
}

// Ein Lesefehler von git ist vorübergehend: Der nächste Abgleich lädt den Pin.
func TestLesefehlerWirdNichtGemerkt(t *testing.T) {
	fx := newFixture(t)
	noise := make([]byte, 8<<10)
	if _, err := rand.Read(noise); err != nil {
		t.Fatal(err)
	}
	fx.write("big/jnpt-script.yaml", strings.Replace(quickManifest, "name: quick", "name: big", 1))
	fx.write("big/main.py", "# "+hex.EncodeToString(noise)+"\n")
	fx.commitAll()
	// Ein abgeschnittenes Objekt: git nennt noch die Größe und bricht dann ab.
	obj := fx.looseObject("big/main.py")
	data, err := os.ReadFile(obj)
	if err != nil {
		t.Fatal(err)
	}
	replace := func(content []byte) {
		if err := os.Remove(obj); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(obj, content, 0o444); err != nil {
			t.Fatal(err)
		}
	}
	replace(data[:len(data)/2])
	e := newEnvFx(t, fx, []pinRow{{Name: "big", Path: "big", Commit: fx.commit}})
	dialGuard(t, e.sock, "i1", 2)
	if s, r := e.pinState("big"); s != contract.StatePending || r != "" {
		t.Fatalf("Pin = %s/%s, erwartet pending", s, r)
	}
	replace(data)
	e.waitTools("big", "")
}

// JanuaPort/januaport#2166: Grenzen und Frist gelten je Pin; die übrigen Pins
// werden wie gewohnt abgeglichen.
func TestGrenzenUndFristJePin(t *testing.T) {
	for _, c := range []struct {
		name  string
		setup func(f *fixture)
		// pins schreibt den auffälligen Pin neben die Zeilen rest.
		pins  func(e *env, rest pinRow)
		check func(e *env)
	}{
		{
			name:  "ordner_ueber_der_grenze",
			setup: func(f *fixture) { f.addFolderTree("viele") },
			pins: func(e *env, rest pinRow) {
				e.writePins([]pinRow{{Name: "viele", Path: "viele", Commit: e.fx.commit}, rest})
			},
			check: func(e *env) {
				if s, r := e.pinState("viele"); s != contract.StateInvalid || r != contract.ReasonManifestInvalid {
					e.t.Fatalf("Pin = %s/%s, erwartet invalid/%s", s, r, contract.ReasonManifestInvalid)
				}
			},
		},
		{
			name: "skript_pin_wartet",
			setup: func(f *fixture) {
				f.write("slow/jnpt-script.yaml", strings.Replace(quickManifest, "name: quick", "name: slow", 1))
				f.write("slow/main.py", "print('slow')\n")
				f.commitAll()
				f.stallBlob("slow/main.py")
			},
			pins: func(e *env, rest pinRow) {
				e.writePins([]pinRow{{Name: "slow", Path: "slow", Commit: e.fx.commit}, rest})
			},
			check: func(e *env) {
				if s, r := e.pinState("slow"); s != contract.StatePending || r != "" {
					e.t.Fatalf("Pin = %s/%s, erwartet pending", s, r)
				}
			},
		},
		{
			name: "desktop_pin_wartet",
			setup: func(f *fixture) {
				f.write("desk/jnpt-desktop.yaml", desktopManifest)
				f.write("desk/main.py", "print('desktop')\n")
				f.write("desk/python.zip", "runtime bytes")
				f.write("desk/requirements.lock", "lock")
				f.commitAll()
				f.stallBlob("desk/python.zip")
			},
			pins: func(e *env, rest pinRow) {
				e.writePins([]pinRow{rest})
				e.writeDesktop(e.fx.commit, "desk")
			},
			check: func(e *env) { e.waitDesktop(contract.StatePending, "") },
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			fx := newFixture(t)
			c.setup(fx)
			e := newEnvFx(t, fx, nil, withPinLoadTimeout(300*time.Millisecond))
			dialGuard(t, e.sock, "i1", 2)

			c.pins(e, pinRow{Name: "quick", Path: "quick", Commit: fx.commit})
			e.waitTools("quick", "")
			c.check(e)

			c.pins(e, pinRow{Name: "invoice_check", Path: "invoice-check", Commit: fx.commit})
			e.waitTools("invoice_check", "quick")
		})
	}
}
