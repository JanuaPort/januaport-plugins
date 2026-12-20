package libs

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/januaport/januaport-plugins/laufkern/frame"
)

func TestCachePfadAusLock(t *testing.T) {
	f := newLibFixture(t, nil)
	const file = "demo-1.0-py3-none-any.whl"
	fremd := strings.Repeat("a", 64)
	for _, wert := range []string{"../fremd", fremd} {
		// Die Sandbox kann selbst einen formal gültigen Hash nicht vorgeben.
		payload := fmt.Sprintf(`{"type":"tool_call","id":1,"name":"demo","arguments":{},"libs":%q}`, wert)
		if _, err := frame.Decode([]byte(payload)); !errors.Is(err, frame.ErrInvalid) {
			t.Fatalf("libs im Sandbox-Rahmen %q: %v", wert, err)
		}
		lock := []byte("# " + wert + "\n" + lockLine("demo", "1.0", f.wheels[file]))
		plan, err := NewPlan(lock, []string{file})
		if err != nil {
			t.Fatal(err)
		}
		want := fmt.Sprintf("%x", sha256.Sum256(lock))
		if plan.Lock.Hash != want || f.m.Path(plan.Lock.Hash) != filepath.Join(f.dir, want) {
			t.Fatalf("Cache-Pfad %q, erwartet Lock-SHA-256 %s", f.m.Path(plan.Lock.Hash), want)
		}
		if st := ensureEventually(t, f.m, plan, f.src); st.Status != StatusReady {
			t.Fatal(st)
		}
		if _, err := os.Stat(filepath.Join(f.dir, want, manifestName)); err != nil {
			t.Fatal(err)
		}
	}
	// Auch ein zu seinem Manifest passender Fremdname darf beim Neustart
	// keine Leihe erhalten.
	dir := tempDir(t)
	namen := []string{fremd[:63], fremd + "a", strings.ToUpper(fremd), "g" + fremd[1:]}
	for _, name := range namen {
		if err := newExtractor(filepath.Join(dir, name), DefaultLimits, 0).seal(name); err != nil {
			t.Fatal(err)
		}
	}
	m := newManager(t, dir, nil)
	for _, name := range namen {
		if _, ok := m.Acquire(name); ok {
			t.Fatalf("Fremdname verliehen: %q", name)
		}
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("fremde Cache-Namen: %v, %v", entries, err)
	}
}
