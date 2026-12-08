package platform

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/go-ole/go-ole"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func l6WorkDirTemp(t *testing.T) string {
	t.Helper()
	// Credentialed CI children inherit TEMP, TMP and LOCALAPPDATA from the runner
	// account, and the shell lookup of the profile folder is denied there (run
	// 41851406475). The working directory is the one path task-standard-user.ps1
	// grants the temporary account.
	base, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir, err := os.MkdirTemp(base, "jnpt-l6-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	return dir
}

func TestWindowsL6TempIgnoriertGeerbtePfade(t *testing.T) {
	base, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	// A missing parent makes the inherited paths unusable for TempDir/MkdirTemp.
	inherited := filepath.Join(base, "jnpt-l6-missing-"+strconv.Itoa(os.Getpid()), "temp")
	for _, name := range []string{"TEMP", "TMP", "LOCALAPPDATA"} {
		t.Setenv(name, inherited)
	}
	var dir string
	t.Run("workdir", func(t *testing.T) {
		dir = l6WorkDirTemp(t)
		if !strings.EqualFold(filepath.Dir(dir), filepath.Clean(base)) {
			t.Fatal("Testverzeichnis liegt nicht im Arbeitsverzeichnis")
		}
		if err := os.WriteFile(filepath.Join(dir, "fixture"), []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	})
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("Testverzeichnis nach Cleanup vorhanden", err)
	}
}

// Called only by the existing explicit standard-account task probe. Never local.
func testWindowsL6Installation(t *testing.T) {
	dir := l6WorkDirTemp(t)
	exe := filepath.Join(dir, "desktop-runner.exe")
	panel := filepath.Join(dir, "jnpt-bedienfeld.exe")
	name := "JanuaPort-L6-Test-" + strconv.Itoa(os.Getpid())
	a := nativeAutostart{name: name, value: name}
	b := nativeAutostart{name: name + "-Panel", value: name + "-Panel", panel: true}
	// Echte IShellLink-Anlage, aber in einem Testordner statt im Startmenü des Kontos.
	menu := startMenuEntry{dir: filepath.Join(dir, "Programs", StartMenuFolder), link: writeShellLink}
	defer uninstallPair(a, b, menu)
	// Real adapter: absent panel must fail before either COM/Run registration.
	if _, err := installPair(a, b, menu, exe); err != ErrPanelMissing {
		t.Fatal(err)
	}
	for _, n := range []nativeAutostart{a, b} {
		if _, err := taskXML(n.name); comCode(err) != 0x80070002 {
			t.Fatal("Aufgabe trotz fehlender Exe", err)
		}
	}
	if err := os.WriteFile(panel, []byte("never executed fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := installPair(a, b, menu, exe); err != nil {
		t.Fatal(err)
	}
	if target, workdir, arguments, err := readShellLink(menu.file()); err != nil || !strings.EqualFold(target, panel) || !strings.EqualFold(workdir, dir) || arguments != "" {
		t.Fatal("Startmenü-Verknüpfung", target, workdir, arguments, err)
	}
	for _, n := range []nativeAutostart{a, b} {
		x, err := taskXML(n.name)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"LogonTrigger", "InteractiveToken"} {
			if !strings.Contains(x, want) {
				t.Fatal(want, x)
			}
		}
		// Windows omits the default level from exported XML, so ask the definition.
		if level, err := taskRunLevel(n.name); err != nil || level != 0 {
			t.Fatal("LeastPrivilege", level, err)
		}
		if n.panel && strings.Contains(x, "<Arguments>") && !strings.Contains(x, "<Arguments></Arguments>") {
			t.Fatal("Bedienfeld mit Argument", x)
		}
		// Real HKCU adapter, including no arguments and exact path.
		if err := n.SetRun(panel); err != nil {
			t.Fatal(err)
		}
		k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
		if err != nil {
			t.Fatal(err)
		}
		v, _, err := k.GetStringValue(n.value)
		k.Close()
		if err != nil || (n.panel && v != windows.EscapeArg(panel)) {
			t.Fatal("Run-Argument", v, err)
		}
	}
	// Snapshot/restore uses real COM and HKCU and must retain both old entries.
	for _, n := range []nativeAutostart{a, b} {
		restore, err := n.Snapshot()
		if err != nil {
			t.Fatal(err)
		}
		before, err := taskXML(n.name)
		if err != nil {
			t.Fatal(err)
		}
		if err = UninstallWith(n); err != nil {
			t.Fatal(err)
		}
		if err = restore(); err != nil {
			t.Fatal(err)
		}
		after, err := taskXML(n.name)
		if err != nil || after != before {
			t.Fatal("Aufgabe nicht wiederhergestellt", err)
		}
		k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
		if err != nil {
			t.Fatal(err)
		}
		v, _, err := k.GetStringValue(n.value)
		k.Close()
		if err != nil || v != commandLine(panel, n.panel) {
			t.Fatal("Run nicht wiederhergestellt", err)
		}
	}
	if err := uninstallPair(a, b, menu); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(menu.file()); !os.IsNotExist(err) {
		t.Fatal("Startmenü-Verknüpfung übrig", err)
	}
	for _, n := range []nativeAutostart{a, b} {
		if _, err := taskXML(n.name); comCode(err) != 0x80070002 {
			t.Fatal("Aufgabe übrig", err)
		}
		k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
		if err != nil {
			t.Fatal(err)
		}
		_, _, err = k.GetStringValue(n.value)
		k.Close()
		if err != registry.ErrNotExist {
			t.Fatal("Run übrig", err)
		}
	}
}

func TestWindowsUninstallBeendetNurEigenesBedienfeld(t *testing.T) {
	// Test executables sleep without GUI. No task or Run entry is created.
	source, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bytes, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	var children []*exec.Cmd
	var paths []string
	for i := 0; i < 2; i++ {
		path := filepath.Join(l6WorkDirTemp(t), "jnpt-bedienfeld.exe")
		if err = os.WriteFile(path, bytes, 0700); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(path, "-test.run=^TestProcessHelper$", "--", "grandchild")
		if err = cmd.Start(); err != nil {
			t.Fatal(err)
		}
		defer cmd.Process.Kill()
		children = append(children, cmd)
		paths = append(paths, path)
	}
	hOther, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_TERMINATE|windows.SYNCHRONIZE, false, uint32(children[1].Process.Pid))
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(hOther)
	otherSID, err := windows.CreateWellKnownSid(windows.WinLocalSystemSid)
	if err != nil {
		t.Fatal(err)
	}
	if err = stopPanelHandle(hOther, paths[1], otherSID); err != nil {
		t.Fatal(err)
	}
	if state, err := windows.WaitForSingleObject(hOther, 0); err != nil || state != uint32(windows.WAIT_TIMEOUT) {
		t.Fatal("fremde Benutzerbindung beendet", state, err)
	}
	if err = stopPanel(paths[0]); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- children[0].Wait() }()
	select {
	case <-done:
	case <-time.After(6 * time.Second):
		t.Fatal("Bedienfeld überlebt uninstall")
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(children[1].Process.Pid))
	if err != nil {
		t.Fatal("anderer Bildpfad beendet", err)
	}
	defer windows.CloseHandle(h)
	if state, err := windows.WaitForSingleObject(h, 0); err != nil || state != uint32(windows.WAIT_TIMEOUT) {
		t.Fatal("anderer Bildpfad beendet", state, err)
	}
	children[1].Process.Kill()
	children[1].Wait()
}

// Echte IShellLink-Anlage ohne Aufgaben und Registry: Ziel, Arbeitsordner, keine Argumente, Überschreiben.
func TestWindowsStartmenuVerknuepfungZielOhneArgumente(t *testing.T) {
	dir := l6WorkDirTemp(t)
	panel := filepath.Join(dir, "jnpt-bedienfeld.exe")
	// Wie nach install liegt das Ziel wirklich da: Ohne Datei liefert GetPath auf dem
	// Windows-Runner einen leeren Pfad (S_FALSE), obwohl die Verknüpfung stimmt.
	if err := os.WriteFile(panel, []byte("MZ"), 0o644); err != nil {
		t.Fatal(err)
	}
	menu := startMenuEntry{dir: filepath.Join(dir, "Programs", StartMenuFolder), link: writeShellLink}
	for i := 0; i < 2; i++ { // zweiter Lauf überschreibt
		if err := menu.Create(panel); err != nil {
			t.Fatal(err)
		}
		target, workdir, arguments, err := readShellLink(menu.file())
		if err != nil || !strings.EqualFold(target, panel) || !strings.EqualFold(workdir, dir) || arguments != "" {
			t.Fatal("Verknüpfung", target, workdir, arguments, err)
		}
	}
	if err := menu.Remove(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(menu.dir); !os.IsNotExist(err) {
		t.Fatal("Ordner übrig", err)
	}
}

// readShellLink liest Ziel, Arbeitsordner und Argumente einer Verknüpfung zurück (IPersistFile.Load, IShellLinkW.Get…).
func readShellLink(path string) (target, workdir, arguments string, err error) {
	unlock := pinThread()
	defer unlock()
	if e := ole.CoInitializeEx(0, ole.COINIT_APARTMENTTHREADED); e != nil {
		if o, ok := e.(*ole.OleError); !ok || o.Code() != 1 {
			return "", "", "", e
		}
	}
	defer ole.CoUninitialize()
	link, err := ole.CreateInstance(clsidShellLink, iidIShellLinkW)
	if err != nil {
		return "", "", "", err
	}
	defer link.Release()
	file, err := link.QueryInterface(iidIPersistFile)
	if err != nil {
		return "", "", "", err
	}
	defer file.Release()
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return "", "", "", err
	}
	if err = comCall((*ole.IUnknown)(unsafe.Pointer(file)), 5, "Load", uintptr(unsafe.Pointer(p)), 0); err != nil {
		return "", "", "", err
	}
	get := func(index uintptr, op string, extra ...uintptr) (string, error) {
		buf := make([]uint16, 1024)
		args := append([]uintptr{uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf))}, extra...)
		if err := comCall(link, index, op, args...); err != nil {
			return "", err
		}
		return windows.UTF16ToString(buf), nil
	}
	if target, err = get(3, "GetPath", 0, 0); err != nil { // pfd=nil, fFlags=0
		return "", "", "", err
	}
	if workdir, err = get(8, "GetWorkingDirectory"); err != nil {
		return "", "", "", err
	}
	if arguments, err = get(10, "GetArguments"); err != nil {
		return "", "", "", err
	}
	runtime.KeepAlive(p)
	return target, workdir, arguments, nil
}
