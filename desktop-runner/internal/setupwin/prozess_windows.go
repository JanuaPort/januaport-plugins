package setupwin

import (
	"errors"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/setup"
)

// Prozesse öffnet alle Prozesse mit einem Dateinamen.
type Prozesse struct{}

// prozess hält das Objekt offen: Solange vergibt Windows seine Nummer nicht neu.
type prozess struct {
	h   windows.Handle
	pid uint32
}

const prozessRechte = windows.PROCESS_QUERY_LIMITED_INFORMATION | windows.PROCESS_TERMINATE | windows.SYNCHRONIZE

// endeWarten: So lange darf ein beendeter Prozess brauchen, bis er weg ist.
const endeWarten = 5 * time.Second

var errEndetNicht = errors.New("prozess endet nicht")

// Offen: Einer aus der eigenen Sitzung, der sich nicht öffnen lässt, ist ein Fehler; aus anderen Sitzungen darf er
// fehlen. Lässt sich auch die Sitzung nicht erfragen, gilt er als eigener.
func (Prozesse) Offen(name string) ([]setup.Prozess, error) {
	eigene, err := sitzung(windows.GetCurrentProcessId())
	if err != nil {
		return nil, err
	}
	alle, err := schnappschuss()
	if err != nil {
		return nil, err
	}
	var out []setup.Prozess
	for _, e := range alle {
		if !strings.EqualFold(windows.UTF16ToString(e.ExeFile[:]), name) {
			continue
		}
		h, err := windows.OpenProcess(prozessRechte, false, e.ProcessID)
		if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
			continue // schon beendet
		}
		if err != nil {
			if s, e := sitzung(e.ProcessID); e == nil && s != eigene {
				continue
			}
			for _, p := range out {
				p.Schliessen()
			}
			return nil, err
		}
		out = append(out, &prozess{h: h, pid: e.ProcessID})
	}
	return out, nil
}

func sitzung(pid uint32) (uint32, error) {
	var s uint32
	err := windows.ProcessIdToSessionId(pid, &s)
	return s, err
}

func schnappschuss() ([]windows.ProcessEntry32, error) {
	s, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(s)
	e := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	var out []windows.ProcessEntry32
	for err = windows.Process32First(s, &e); err == nil; err = windows.Process32Next(s, &e) {
		out = append(out, e)
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return nil, err
	}
	return out, nil
}

func beendet(h windows.Handle) (bool, error) {
	n, err := windows.WaitForSingleObject(h, 0)
	if err != nil {
		return false, err
	}
	return n == windows.WAIT_OBJECT_0, nil
}

// Pruefen liest alles am offenen Objekt. Was sich nicht belegen lässt, gilt nicht als „selbes Konto“.
func (p *prozess) Pruefen() (setup.Befund, error) {
	b, err := p.lesen()
	// Er kann mitten im Lesen enden; dann ist das die Antwort.
	if weg, e := beendet(p.h); e != nil {
		return setup.Befund{}, e
	} else if weg {
		return setup.Befund{Beendet: true}, nil
	}
	return b, err
}

func (p *prozess) lesen() (setup.Befund, error) {
	var b setup.Befund
	eigene, err := sitzung(windows.GetCurrentProcessId())
	if err != nil {
		return b, err
	}
	s, err := sitzung(p.pid)
	if err != nil {
		return b, err
	}
	b.SelbeSitzung = s == eigene
	b.SelbesKonto = selbesKonto(p.h)
	if b.Pfad, err = bildPfad(p.h); err != nil {
		return b, err
	}
	b.Kinder, err = hatKinder(p.h, p.pid)
	return b, err
}

func selbesKonto(h windows.Handle) bool {
	var fremd windows.Token
	if windows.OpenProcessToken(h, windows.TOKEN_QUERY, &fremd) != nil {
		return false
	}
	defer fremd.Close()
	a, err := fremd.GetTokenUser()
	if err != nil {
		return false
	}
	b, err := windows.GetCurrentProcessToken().GetTokenUser()
	return err == nil && a.User.Sid.Equals(b.User.Sid)
}

// bildPfad ist der gemeldete Pfad, aufgelöst wie jeder Pfad, mit dem er verglichen wird. Er bleibt der des Starts,
// auch wenn die EXE seither verschoben wurde.
func bildPfad(h windows.Handle) (string, error) {
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
		return "", err
	}
	roh := windows.UTF16ToString(buf[:n])
	if name, err := aufloesen(roh); err == nil {
		return name, nil
	}
	return roh, nil
}

// hatKinder zählt laufende Prozesse, die dieser gestartet hat. Ein Eintrag mit derselben Elternnummer, der älter ist
// als er, stammt von einem früheren Träger der Nummer. Was sich nicht prüfen lässt, zählt als Kind.
func hatKinder(h windows.Handle, pid uint32) (bool, error) {
	geboren, err := start(h)
	if err != nil {
		return false, err
	}
	alle, err := schnappschuss()
	if err != nil {
		return false, err
	}
	for _, e := range alle {
		if e.ParentProcessID != pid || e.ProcessID == pid {
			continue
		}
		kind, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, e.ProcessID)
		if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
			continue
		}
		if err != nil {
			return true, nil
		}
		weg, e1 := beendet(kind)
		seit, e2 := start(kind)
		windows.CloseHandle(kind)
		if e1 != nil || e2 != nil || !weg && seit >= geboren {
			return true, nil
		}
	}
	return false, nil
}

func start(h windows.Handle) (int64, error) {
	var geboren, ende, kern, nutzer windows.Filetime
	if err := windows.GetProcessTimes(h, &geboren, &ende, &kern, &nutzer); err != nil {
		return 0, err
	}
	return geboren.Nanoseconds(), nil
}

// Beenden mit Code 0; kehrt erst zurück, wenn der Prozess weg ist.
func (p *prozess) Beenden() error {
	err := windows.TerminateProcess(p.h, 0)
	if err != nil {
		if weg, e := beendet(p.h); e == nil && weg {
			return nil
		}
	}
	n, e := windows.WaitForSingleObject(p.h, uint32(endeWarten/time.Millisecond))
	if e == nil && n == windows.WAIT_OBJECT_0 {
		return nil
	}
	return errors.Join(errEndetNicht, err, e)
}

func (p *prozess) Schliessen() { _ = windows.CloseHandle(p.h) }
