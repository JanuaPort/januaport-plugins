//go:build linux

package guard

import (
	"os"
	"os/signal"
	"syscall"
	"testing"
	"time"
)

// Als PID 1 mit Go-Handler stirbt der Wächter an SIGTERM, wenn ein Skript
// kill(1, 15) ruft (SEC-Audit 09.12., JanuaPort/januaport#1785). Der Test
// schickt die Signale an den eigenen Prozess: überlebt er, sind sie ignoriert.
func TestIgnoreTerminationSignals(t *testing.T) {
	sigs := []syscall.Signal{syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP}
	t.Cleanup(func() {
		for _, s := range sigs {
			signal.Reset(s)
		}
	})

	ignoreTermination()

	for _, s := range sigs {
		if !signal.Ignored(s) {
			t.Fatalf("%v wird nicht ignoriert", s)
		}
		if err := syscall.Kill(os.Getpid(), s); err != nil {
			t.Fatalf("kill %v: %v", s, err)
		}
	}
	time.Sleep(100 * time.Millisecond) // Zustellung abwarten; ohne Ignorieren endet der Test-Prozess
}
