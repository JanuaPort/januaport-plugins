package setupwin

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Die Test-EXE dient unter anderem Namen als „Programm“: Sie wartet, startet ein Kind oder meldet ihren Arbeitsordner.
func TestMain(m *testing.M) {
	switch os.Getenv("SETUPWIN_HELFER") {
	case "warten":
		time.Sleep(time.Minute)
		os.Exit(0)
	case "kind":
		kind := exec.Command(os.Args[0])
		kind.Env = append(os.Environ(), "SETUPWIN_HELFER=warten")
		if err := kind.Start(); err != nil {
			os.Exit(1)
		}
		_ = os.WriteFile(os.Getenv("SETUPWIN_MELDUNG"), []byte(strconv.Itoa(kind.Process.Pid)), 0o600)
		time.Sleep(20 * time.Second)
		_ = kind.Process.Kill()
		os.Exit(0)
	case "ordner":
		wd, _ := os.Getwd()
		_ = os.WriteFile(os.Getenv("SETUPWIN_MELDUNG"), []byte(wd), 0o600)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// kopie legt die Test-EXE unter name in dir ab.
func kopie(t *testing.T, dir, name string) string {
	t.Helper()
	ziel := filepath.Join(dir, name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	in, err := os.Open(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out, err := os.OpenFile(ziel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o700)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = io.Copy(out, in); err != nil {
		t.Fatal(err)
	}
	if err = out.Close(); err != nil {
		t.Fatal(err)
	}
	return ziel
}

// starte beginnt den Helfer und beendet ihn am Ende des Tests (nur diesen).
func starte(t *testing.T, exe, art string, env ...string) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(exe)
	cmd.Env = append(append(os.Environ(), "SETUPWIN_HELFER="+art), env...)
	cmd.Dir = os.TempDir()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	})
	return cmd
}

func warteAuf(t *testing.T, datei string) {
	t.Helper()
	for ende := time.Now().Add(20 * time.Second); time.Now().Before(ende); time.Sleep(50 * time.Millisecond) {
		if b, err := os.ReadFile(datei); err == nil && len(b) > 0 {
			return
		}
	}
	t.Fatal("keine Meldung des Helfers")
}

func junction(t *testing.T, link, ziel string) {
	t.Helper()
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, ziel).CombinedOutput(); err != nil {
		t.Fatal("mklink", string(out), err)
	}
}

// beendeKind räumt den Enkel ab: Er hielte sonst seine EXE im Ordner des Tests fest.
func beendeKind(t *testing.T, meldung string) {
	t.Helper()
	b, err := os.ReadFile(meldung)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(string(b))
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE|windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = windows.TerminateProcess(h, 0)
		_, _ = windows.WaitForSingleObject(h, 5000)
		_ = windows.CloseHandle(h)
	})
}

// ohneDebugRecht: Auf den Rechnern der Prüfung ist das Debug-Recht an und öffnet jeden Prozess; ein Standardkonto hat
// es nicht.
func ohneDebugRecht(t *testing.T) {
	t.Helper()
	var token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY, &token); err != nil {
		t.Fatal(err)
	}
	name, err := windows.UTF16PtrFromString("SeDebugPrivilege")
	if err != nil {
		t.Fatal(err)
	}
	neu := windows.Tokenprivileges{PrivilegeCount: 1}
	if err := windows.LookupPrivilegeValue(nil, name, &neu.Privileges[0].Luid); err != nil {
		t.Fatal(err)
	}
	var alt windows.Tokenprivileges
	var n uint32
	if err := windows.AdjustTokenPrivileges(token, false, &neu, uint32(unsafe.Sizeof(alt)), &alt, &n); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if alt.PrivilegeCount > 0 {
			_ = windows.AdjustTokenPrivileges(token, false, &alt, 0, nil, nil)
		}
		_ = token.Close()
	})
}
