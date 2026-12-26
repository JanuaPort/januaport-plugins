package platform

import (
	"errors"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/panel"
)

// beendenFrist ist die längste Wartezeit, bis der Läufer seine Sperre freigibt (er löscht dabei die Personendaten).
const beendenFrist = 30 * time.Second

// LauscheBeenden wartet im Läufer auf „beenden“: Läuft kein Skript (stilllegen), endet er; sonst antwortet er nur,
// dass eines läuft. Die Ereignisse gehören dem Windows-Konto; ein Programm desselben Kontos könnte den Läufer auch so
// beenden.
func LauscheBeenden(stilllegen func() bool, ende func()) (func(), error) {
	sid, err := userSID()
	if err != nil {
		return nil, err
	}
	return lauscheBeenden(sid.String(), stilllegen, ende)
}

func lauscheBeenden(sid string, stilllegen func() bool, ende func()) (func(), error) {
	frage, err := neuesEreignis(panel.LaeuferBeendenName(sid), false)
	if err != nil {
		return nil, err
	}
	antwort, err := neuesEreignis(panel.SkriptLaeuftName(sid), true)
	if err != nil {
		windows.CloseHandle(frage)
		return nil, err
	}
	schluss, err := windows.CreateEvent(nil, 0, 0, nil)
	if err != nil {
		windows.CloseHandle(frage)
		windows.CloseHandle(antwort)
		return nil, winError("CreateEvent", err)
	}
	fertig := make(chan struct{})
	go func() {
		defer close(fertig)
		for {
			n, err := windows.WaitForMultipleObjects([]windows.Handle{schluss, frage}, false, windows.INFINITE)
			if err != nil || n != windows.WAIT_OBJECT_0+1 {
				return
			}
			if !stilllegen() {
				_ = windows.SetEvent(antwort)
				continue
			}
			ende()
			return
		}
	}()
	return func() {
		_ = windows.SetEvent(schluss)
		<-fertig
		for _, h := range []windows.Handle{frage, antwort, schluss} {
			windows.CloseHandle(h)
		}
	}, nil
}

func neuesEreignis(name string, manuell bool) (windows.Handle, error) {
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return 0, err
	}
	var m uint32
	if manuell {
		m = 1
	}
	h, err := windows.CreateEvent(nil, m, 0, n)
	// Ein vorhandenes Ereignis (zweite Instanz) ist kein Fehler; die Instanzsperre lässt ohnehin nur eine zu.
	if h == 0 {
		return 0, winError("CreateEvent", err)
	}
	return h, nil
}

func oeffneEreignis(name string) (windows.Handle, error) {
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return 0, err
	}
	return windows.OpenEvent(windows.EVENT_MODIFY_STATE|windows.SYNCHRONIZE, false, n)
}

// Beenden beendet Läufer und Bedienfeld dieses Windows-Kontos. laeuft: Ein Skript läuft, nichts wurde beendet.
func Beenden() (bool, error) {
	exe, err := os.Executable()
	if err != nil {
		return false, err
	}
	laeuft, _, err := LaeuferBeenden()
	if laeuft || err != nil {
		return laeuft, err
	}
	sid, err := userSID()
	if err != nil {
		return false, err
	}
	return false, beendeBedienfeld(sid.String(), filepath.Join(filepath.Dir(exe), "jnpt-bedienfeld.exe"))
}

// LaeuferBeenden bittet nur den Läufer dieses Kontos in dieser Sitzung zu enden. skript: Ein Skript läuft, nichts
// wurde beendet. ereignisFehlt: In dieser Sitzung hört kein Läufer auf „beenden“ (das Ereignis gibt es nicht), auch
// wenn ein Fehler danebensteht.
func LaeuferBeenden() (skript, ereignisFehlt bool, err error) {
	sid, err := userSID()
	if err != nil {
		return false, false, err
	}
	return beendeLaeufer(sid.String(), sperreFrei, beendenFrist)
}

// sperreFrei: Kein Läufer hält die Instanzsperre.
func sperreFrei() bool {
	unlock, err := Lock()
	if err != nil {
		return false
	}
	unlock()
	return true
}

func beendeLaeufer(sid string, frei func() bool, frist time.Duration) (skript, ereignisFehlt bool, err error) {
	frage, err := oeffneEreignis(panel.LaeuferBeendenName(sid))
	if err != nil {
		// Nur „gibt es nicht“ belegt, dass keiner hört; etwa ein verweigerter Zugriff belegt nichts.
		ereignisFehlt = errors.Is(err, windows.ERROR_FILE_NOT_FOUND)
		if frei() {
			return false, ereignisFehlt, nil // es läuft keiner
		}
		return false, ereignisFehlt, errors.New("laeufer_ohne_beenden")
	}
	defer windows.CloseHandle(frage)
	antwort, err := oeffneEreignis(panel.SkriptLaeuftName(sid))
	if err != nil {
		return false, false, winError("OpenEvent", err)
	}
	defer windows.CloseHandle(antwort)
	if err = windows.ResetEvent(antwort); err != nil {
		return false, false, winError("ResetEvent", err)
	}
	if err = windows.SetEvent(frage); err != nil {
		return false, false, winError("SetEvent", err)
	}
	for ende := time.Now().Add(frist); time.Now().Before(ende); {
		if n, err := windows.WaitForSingleObject(antwort, 100); err == nil && n == windows.WAIT_OBJECT_0 {
			return true, false, nil
		}
		if frei() {
			return false, false, nil
		}
	}
	return false, false, errors.New("laeufer_endet_nicht")
}

// beendeBedienfeld bittet das Bedienfeld, sich wie über sein Menü zu schließen, und beendet es notfalls.
func beendeBedienfeld(sid, exe string) error {
	if err := bitteBedienfeld(sid); err != nil {
		return err
	}
	return stopPanel(exe)
}

// BedienfeldBitten bittet das Bedienfeld dieser Sitzung, sich wie über sein Menü zu schließen, und wartet kurz darauf.
// Hört keines, geschieht nichts.
func BedienfeldBitten() error {
	sid, err := userSID()
	if err != nil {
		return err
	}
	return bitteBedienfeld(sid.String())
}

func bitteBedienfeld(sid string) error {
	if h, err := oeffneEreignis(panel.BeendenName(sid)); err == nil {
		_ = windows.SetEvent(h)
		windows.CloseHandle(h)
		name, err := windows.UTF16PtrFromString(panel.InstanceName(sid))
		if err != nil {
			return err
		}
		for ende := time.Now().Add(10 * time.Second); time.Now().Before(ende); time.Sleep(100 * time.Millisecond) {
			m, err := windows.OpenMutex(windows.SYNCHRONIZE, false, name)
			if err != nil {
				break
			}
			windows.CloseHandle(m)
		}
	}
	return nil
}
