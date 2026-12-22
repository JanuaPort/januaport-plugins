package client

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"
)

type LogCode uint8

const (
	LogStarted LogCode = iota + 1
	// LogSyncFailed (#1391): n = Klasse des Fehlers, 1 hash, 2 runtime, 3 manifest, 4 sonst/IO.
	LogSyncFailed
	LogRefused
	LogCompleted
	LogResultDropped  // n = bisher verworfene Ergebnisse (Verdrängung und abgelehnte)
	LogTempLeft       // Rest eines Laufverzeichnisses blieb liegen, der Besen räumt beim Start
	LogOfflineExpired // K8: Offline-Start verweigert (Frist oder Werkzeugbindung)
	LogHaltFault      // L2-2: Halt-Datei unlesbar/ungültig oder Speicherung fehlgeschlagen
	LogPipeFault      // L3 B2: Pipe fehlt/besetzt; Läufer läuft weiter ohne Ausweichnamen
	LogAppFault       // K6b-2: n=1 App-Paket nicht abgelegt oder geprüft, n=2 (#1342) Aufräumen entzogener Apps unvollständig; Sync läuft weiter
	// LogFolgelauf (#1649 A): n=1 der Kern lehnte die Freigabe mit 400 folgelauf_ungueltig ab; sie ist verworfen, kein Neuversuch
	LogFolgelauf
	// LogSofortstart (#1726): n=1 der Kern lehnte den Sofort-Claim mit 400 sofort_ungueltig ab; kein Neuversuch in dieser Runde, die Konfiguration wird neu geladen
	LogSofortstart
	// LogElementSignal (#1919 N3, SEC V1): n=1 der Kern lehnte ein Ergebnis mit dem Signal element_fehlt mit 400 ab; es geht
	// ohne das Signal hinaus, der Kern hält die Zeitpläne dann nicht an
	LogElementSignal
)

type Logger struct {
	Root string
	mu   sync.Mutex
}

func (l *Logger) Write(code LogCode, n uint64) error {
	if code < LogStarted || code > LogElementSignal {
		return ErrProtocol
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	line := []byte(fmt.Sprintf("%d %d\n", code, n))
	p := filepath.Join(l.Root, "runner.log")
	if info, e := os.Stat(p); e == nil && info.Size()+int64(len(line)) > 1<<20 {
		for i := 4; i >= 1; i-- {
			to := p + "." + strconv.Itoa(i)
			from := p
			if i > 1 {
				from = p + "." + strconv.Itoa(i-1)
			}
			if i == 4 {
				if e = os.Remove(to); e != nil && !os.IsNotExist(e) {
					return e
				}
			}
			if e = os.Rename(from, to); e != nil && !os.IsNotExist(e) {
				return e
			}
		}
	}
	f, e := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	_, e = f.Write(line)
	ce := f.Close()
	if e != nil {
		return e
	}
	return ce
}
