//go:build windows

package platform

import (
	"os"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

// Paket B (#2136): Das Setup bittet den Läufer zu enden. Läuft ein Skript, wird nichts beendet.
func TestWindowsBeendenNurWennNichtsLaeuft(t *testing.T) {
	sid := "test-" + strconv.Itoa(os.Getpid())
	var ende atomic.Bool
	frei := func() bool { return ende.Load() }
	ja := func() bool { return true }
	nein := func() bool { return false }

	if laeuft, err := beendeLaeufer(sid, ja, time.Second); laeuft || err != nil {
		t.Fatal("ohne Läufer", laeuft, err)
	}
	if _, err := beendeLaeufer(sid, nein, time.Second); err == nil {
		t.Fatal("ein Läufer ohne das Signal hält die Sperre, das ist kein Erfolg")
	}
	stop, err := lauscheBeenden(sid, nein, func() { ende.Store(true) })
	if err != nil {
		t.Fatal(err)
	}
	laeuft, err := beendeLaeufer(sid, frei, 5*time.Second)
	stop()
	if !laeuft || err != nil || ende.Load() {
		t.Fatal("Skript läuft", laeuft, err, ende.Load())
	}
	stop, err = lauscheBeenden(sid, ja, func() { ende.Store(true) })
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if laeuft, err = beendeLaeufer(sid, frei, 5*time.Second); laeuft || err != nil || !ende.Load() {
		t.Fatal("frei", laeuft, err, ende.Load())
	}
}
