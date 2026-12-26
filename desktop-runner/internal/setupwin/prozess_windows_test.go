package setupwin

import (
	"path/filepath"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/setup"
)

func offen(t *testing.T, name string) []setup.Prozess {
	t.Helper()
	p, err := Prozesse{}.Offen(name)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, x := range p {
			x.Schliessen()
		}
	})
	return p
}

func befund(t *testing.T, p setup.Prozess) setup.Befund {
	t.Helper()
	b, err := p.Pruefen()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestWindowsProzessPruefenUndBeenden(t *testing.T) {
	exe := kopie(t, t.TempDir(), "jnpt-test-"+t.Name()+".exe")
	starte(t, exe, "warten")
	p := offen(t, filepath.Base(exe))
	if len(p) != 1 {
		t.Fatal("Prozesse", len(p))
	}
	real, err := (Dateien{}).Aufloesen(exe)
	if err != nil {
		t.Fatal(err)
	}
	b := befund(t, p[0])
	if b.Beendet || !b.SelbesKonto || !b.SelbeSitzung || b.Kinder || !strings.EqualFold(b.Pfad, real) {
		t.Fatalf("Befund %+v, erwartet Pfad %q", b, real)
	}
	if err := p[0].Beenden(); err != nil {
		t.Fatal(err)
	}
	if !befund(t, p[0]).Beendet {
		t.Error("läuft noch")
	}
	if err := p[0].Beenden(); err != nil {
		t.Error("ein beendeter ist kein Fehler", err)
	}
}

func TestWindowsProzessKinder(t *testing.T) {
	dir := t.TempDir()
	exe := kopie(t, dir, "jnpt-kinder.exe")
	meldung := filepath.Join(dir, "meldung")
	starte(t, exe, "kind", "SETUPWIN_MELDUNG="+meldung)
	warteAuf(t, meldung)
	beendeKind(t, meldung)
	for _, p := range offen(t, "jnpt-kinder.exe") {
		if b := befund(t, p); b.Kinder {
			return // der Elternprozess: genau er hat ein Kind
		}
	}
	t.Fatal("kein Prozess mit Kind")
}

// Gestartet über eine Junction meldet Windows den Weg über die Junction; der Befund nennt den aufgelösten.
func TestWindowsProzessPfadUeberJunction(t *testing.T) {
	basis := t.TempDir()
	exe := kopie(t, filepath.Join(basis, "echter Ordner"), "jnpt-junction.exe")
	link := filepath.Join(basis, "verweis")
	junction(t, link, filepath.Dir(exe))
	starte(t, filepath.Join(link, "jnpt-junction.exe"), "warten")
	p := offen(t, "jnpt-junction.exe")
	if len(p) != 1 {
		t.Fatal(len(p))
	}
	real, err := (Dateien{}).Aufloesen(exe)
	if err != nil {
		t.Fatal(err)
	}
	if b := befund(t, p[0]); !strings.EqualFold(b.Pfad, real) {
		t.Errorf("Pfad %q statt %q", b.Pfad, real)
	}
}

// X2: Ein Prozess dieses Namens in der eigenen Sitzung, der sich nicht öffnen lässt, ist ein Fehler.
func TestWindowsX2NichtOeffenbarInEigenerSitzung(t *testing.T) {
	ohneDebugRecht(t)
	exe := kopie(t, t.TempDir(), "jnpt-verschlossen.exe")
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;FA;;;SY)")
	if err != nil {
		t.Fatal(err)
	}
	sa := windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	pfad, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SETUPWIN_HELFER", "warten")
	si := windows.StartupInfo{Cb: uint32(unsafe.Sizeof(windows.StartupInfo{}))}
	var pi windows.ProcessInformation
	if err = windows.CreateProcess(pfad, nil, &sa, nil, false, windows.CREATE_NO_WINDOW, nil, nil, &si, &pi); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = windows.TerminateProcess(pi.Process, 0)
		_, _ = windows.WaitForSingleObject(pi.Process, 5000)
		windows.CloseHandle(pi.Thread)
		windows.CloseHandle(pi.Process)
	}()
	if h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, pi.ProcessId); err == nil {
		windows.CloseHandle(h)
		t.Fatal("Probe ohne Wirkung: der Prozess ließ sich öffnen")
	}
	p, err := Prozesse{}.Offen("jnpt-verschlossen.exe")
	for _, x := range p {
		x.Schliessen()
	}
	if err == nil {
		t.Fatal("kein Fehler", len(p))
	}
}
