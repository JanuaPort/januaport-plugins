//go:build linux

package guard

import (
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

var terminationSignals = []syscall.Signal{syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP}

func resetTermination(t *testing.T) {
	t.Cleanup(func() {
		for _, s := range terminationSignals {
			signal.Reset(s)
		}
	})
}

// Als PID 1 mit Go-Handler stirbt der Wächter an SIGTERM, wenn ein Skript
// kill(1, 15) ruft (SEC-Audit 09.12., JanuaPort/januaport#1785). Der Test
// schickt die Signale an den eigenen Prozess: überlebt er, sind sie abgefangen.
func TestIgnoreTerminationSignals(t *testing.T) {
	resetTermination(t)
	ignoreTermination()

	for _, s := range terminationSignals {
		if err := syscall.Kill(os.Getpid(), s); err != nil {
			t.Fatalf("kill %v: %v", s, err)
		}
	}
	time.Sleep(100 * time.Millisecond) // Zustellung abwarten; ohne Handler endet der Test-Prozess
}

// SIG_IGN erbt ein Kind über exec, ein abgefangenes Signal fällt dort auf den
// Standard zurück (Ilka A1, #1785). Das Skript muss auf SIGTERM wie gewohnt enden.
func TestTerminationSignalsNotIgnoredInChild(t *testing.T) {
	resetTermination(t)
	ignoreTermination()

	out, err := exec.Command("cat", "/proc/self/status").Output()
	if err != nil {
		t.Fatalf("Kindprozess: %v", err)
	}
	var mask uint64
	for _, line := range strings.Split(string(out), "\n") {
		if v, ok := strings.CutPrefix(line, "SigIgn:"); ok {
			mask, err = strconv.ParseUint(strings.TrimSpace(v), 16, 64)
			if err != nil {
				t.Fatalf("SigIgn: %v", err)
			}
		}
	}
	for _, s := range terminationSignals {
		if mask&(1<<(uint(s)-1)) != 0 {
			t.Errorf("%v wird im Kindprozess ignoriert (SigIgn %x)", s, mask)
		}
	}
}
