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

	if laeuft, fehlt, err := beendeLaeufer(sid, ja, time.Second); laeuft || !fehlt || err != nil {
		t.Fatal("ohne Läufer", laeuft, fehlt, err)
	}
	// Das Ereignis fehlt, die Sperre ist belegt: ein Läufer ohne „beenden“. Beides meldet der Befund.
	if _, fehlt, err := beendeLaeufer(sid, nein, time.Second); !fehlt || err == nil {
		t.Fatal("ein Läufer ohne das Signal hält die Sperre, das ist kein Erfolg", fehlt, err)
	}
	stop, err := lauscheBeenden(sid, nein, func() { ende.Store(true) })
	if err != nil {
		t.Fatal(err)
	}
	laeuft, fehlt, err := beendeLaeufer(sid, frei, 5*time.Second)
	stop()
	if !laeuft || fehlt || err != nil || ende.Load() {
		t.Fatal("Skript läuft", laeuft, fehlt, err, ende.Load())
	}
	stop, err = lauscheBeenden(sid, ja, func() { ende.Store(true) })
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if laeuft, fehlt, err = beendeLaeufer(sid, frei, 5*time.Second); laeuft || fehlt || err != nil || !ende.Load() {
		t.Fatal("frei", laeuft, fehlt, err, ende.Load())
	}
}
