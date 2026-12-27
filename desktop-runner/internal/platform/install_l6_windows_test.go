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

	panelmodell "github.com/januaport/januaport-plugins/desktop-runner/internal/panel"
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
	// Mit Punkt: Go-Befehl und Wächter lassen solche Ordner beim Lesen des Quellbaums aus. Ohne ihn brachen sie ab,
	// wenn der Ordner während ihres Gangs verschwand.
	dir, err := os.MkdirTemp(base, ".jnpt-l6-")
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
		// Ein Punkt am Anfang: Die Wächter und der Go-Befehl lesen den Quellbaum, während dieser Ordner kommt und geht.
		if !strings.HasPrefix(filepath.Base(dir), ".") {
			t.Fatal("Testverzeichnis gehört zum Quellbaum")
		}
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
	if target, workdir, arguments, err := readShellLink(menu.file()); err != nil || !strings.EqualFold(target, panel) || !strings.EqualFold(workdir, systemOrdner(t)) || arguments != panelmodell.ZeigenArgument {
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

// Echte IShellLink-Anlage ohne Aufgaben und Registry: Ziel, Arbeitsordner, das eine Argument „zeigen“ (#2136),
// Überschreiben.
func TestWindowsStartmenuVerknuepfungZielMitZeigen(t *testing.T) {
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
		if err != nil || !strings.EqualFold(workdir, systemOrdner(t)) || arguments != panelmodell.ZeigenArgument {
			t.Fatal("Verknüpfung", target, workdir, arguments, err)
		}
		// Das Ziel steht in der Datei (MS-SHLLINK LinkInfo). GetPath löst über den Shell-Namensraum auf und
		// liefert in der Dienstsitzung des gehosteten Runners ein leeres Ziel; es wird nur protokolliert.
		stored, flags, err := lnkLocalTarget(menu.file())
		if err != nil || !strings.EqualFold(stored, panel) {
			t.Fatalf("Verknüpfung Ziel in der Datei %q (Flags %#x, GetPath %q): %v", stored, flags, target, err)
		}
		if !strings.EqualFold(target, panel) {
			t.Logf("GetPath liefert %q statt des gespeicherten Ziels (Sitzung ohne Shell-Auflösung)", target)
		}
	}
	if err := menu.Remove(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(menu.dir); !os.IsNotExist(err) {
		t.Fatal("Ordner übrig", err)
	}
}

// lnkLocalTarget liest das lokale Ziel aus der LinkInfo einer .lnk-Datei (MS-SHLLINK 2.1, 2.3), ohne Shell.
func lnkLocalTarget(path string) (string, uint32, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", 0, err
	}
	u32 := func(o int) (uint32, bool) {
		if o < 0 || o+4 > len(b) {
			return 0, false
		}
		return uint32(b[o]) | uint32(b[o+1])<<8 | uint32(b[o+2])<<16 | uint32(b[o+3])<<24, true
	}
	if h, ok := u32(0); !ok || h != 0x4c {
		return "", 0, syscall.EINVAL
	}
	flags, _ := u32(20)
	o := 0x4c
	if flags&0x1 != 0 { // HasLinkTargetIDList
		if o+2 > len(b) {
			return "", flags, syscall.EINVAL
		}
		o += 2 + int(uint16(b[o])|uint16(b[o+1])<<8)
	}
	if flags&0x2 == 0 { // HasLinkInfo
		return "", flags, syscall.ENOENT
	}
	headerSize, ok1 := u32(o + 4)
	infoFlags, ok2 := u32(o + 8)
	if !ok1 || !ok2 || infoFlags&0x1 == 0 {
		return "", flags, syscall.ENOENT
	}
	ansi := func(off uint32) string {
		start := o + int(off)
		end := start
		for end < len(b) && b[end] != 0 {
			end++
		}
		if start >= len(b) {
			return ""
		}
		return string(b[start:end])
	}
	wide := func(off uint32) string {
		var u []uint16
		for i := o + int(off); i+1 < len(b); i += 2 {
			c := uint16(b[i]) | uint16(b[i+1])<<8
			if c == 0 {
				break
			}
			u = append(u, c)
		}
		return windows.UTF16ToString(u)
	}
	if headerSize >= 0x24 {
		baseU, _ := u32(o + 28)
		suffixU, _ := u32(o + 32)
		return wide(baseU) + wide(suffixU), flags, nil
	}
	base, _ := u32(o + 16)
	suffix, _ := u32(o + 24)
	return ansi(base) + ansi(suffix), flags, nil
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

func systemOrdner(t *testing.T) string {
	t.Helper()
	s, err := windows.GetSystemDirectory()
	if err != nil {
		t.Fatal(err)
	}
	return s
}
