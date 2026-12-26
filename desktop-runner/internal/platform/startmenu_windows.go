package platform

import (
	"fmt"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"

	"github.com/go-ole/go-ole"
	"golang.org/x/sys/windows"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/panel"
)

// Die Verknüpfung entsteht über COM (IShellLink, IPersistFile), ohne CGO, ohne WScript und ohne Shell, im selben Muster
// wie der Taskplaner (go-ole für Anlage und Abfrage der Schnittstelle, die Methoden über die Vtable).
var (
	clsidShellLink  = ole.NewGUID("{00021401-0000-0000-C000-000000000046}")
	iidIShellLinkW  = ole.NewGUID("{000214F9-0000-0000-C000-000000000046}")
	iidIPersistFile = ole.NewGUID("{0000010B-0000-0000-C000-000000000046}")
)

// Positionen in den Vtables (shobjidl_core.h, objidl.h).
const (
	vtSetDescription      = 7
	vtSetWorkingDirectory = 9
	vtSetArguments        = 11
	vtSetPath             = 20
	vtPersistFileSave     = 6
)

//go:uintptrescapes
func comCall(obj *ole.IUnknown, index uintptr, op string, args ...uintptr) error {
	vtable := (*[32]uintptr)(unsafe.Pointer(obj.RawVTable))
	hr, _, _ := syscall.SyscallN(vtable[index], append([]uintptr{uintptr(unsafe.Pointer(obj))}, args...)...)
	if hr != 0 {
		return fmt.Errorf("startmenu %s: %#x", op, uint32(hr))
	}
	return nil
}

func utf16Arg(s string) (*uint16, error) { return syscall.UTF16PtrFromString(s) }

// writeShellLink schreibt `path` als Verknüpfung auf `target`, Arbeitsordner ist der Systemordner (nie der
// Programmordner, #2136), das einzige Argument ist panel.ZeigenArgument (#2136, Ilka F1: Nur dieser Start holt das Hauptfenster nach vorn).
func writeShellLink(path, target string) error {
	unlock := pinThread()
	defer unlock()
	if e := ole.CoInitializeEx(0, ole.COINIT_APARTMENTTHREADED); e != nil {
		if o, ok := e.(*ole.OleError); !ok || o.Code() != 1 {
			return e
		}
	}
	defer ole.CoUninitialize()
	link, err := ole.CreateInstance(clsidShellLink, iidIShellLinkW)
	if err != nil {
		return err
	}
	defer link.Release()
	targetPtr, err := utf16Arg(target)
	if err != nil {
		return err
	}
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return fmt.Errorf("startmenu system folder: %w", err)
	}
	dirPtr, err := utf16Arg(system)
	if err != nil {
		return err
	}
	descPtr, err := utf16Arg("JanuaPort Bedienfeld")
	if err != nil {
		return err
	}
	argPtr, err := utf16Arg(panel.ZeigenArgument)
	if err != nil {
		return err
	}
	pathPtr, err := utf16Arg(path)
	if err != nil {
		return err
	}
	if err := comCall(link, vtSetPath, "SetPath", uintptr(unsafe.Pointer(targetPtr))); err != nil {
		return err
	}
	if err := comCall(link, vtSetWorkingDirectory, "SetWorkingDirectory", uintptr(unsafe.Pointer(dirPtr))); err != nil {
		return err
	}
	if err := comCall(link, vtSetArguments, "SetArguments", uintptr(unsafe.Pointer(argPtr))); err != nil {
		return err
	}
	if err := comCall(link, vtSetDescription, "SetDescription", uintptr(unsafe.Pointer(descPtr))); err != nil {
		return err
	}
	file, err := link.QueryInterface(iidIPersistFile)
	if err != nil {
		return err
	}
	defer file.Release()
	saveErr := comCall((*ole.IUnknown)(unsafe.Pointer(file)), vtPersistFileSave, "Save", uintptr(unsafe.Pointer(pathPtr)), 1)
	// Die UTF-16-Zeichenketten müssen bis hierher leben: Sie gehen als uintptr in die Aufrufe.
	runtime.KeepAlive(targetPtr)
	runtime.KeepAlive(dirPtr)
	runtime.KeepAlive(argPtr)
	runtime.KeepAlive(descPtr)
	runtime.KeepAlive(pathPtr)
	return saveErr
}

// brokenStartMenu steht für ein Startmenü, dessen Ordner Windows nicht nennt: install ändert dann nichts, uninstall meldet den Fehler.
type brokenStartMenu struct{ err error }

func (b brokenStartMenu) Snapshot() (func() error, error) { return nil, b.err }
func (b brokenStartMenu) Create(string) error             { return b.err }
func (b brokenStartMenu) Remove() error                   { return b.err }

// userStartMenu ist das Benutzer-Startmenü (%APPDATA%\Microsoft\Windows\Start Menu\Programs, auch umgeleitet) mit dem Ordner JanuaPort.
func userStartMenu() StartMenu {
	programs, err := windows.KnownFolderPath(windows.FOLDERID_Programs, windows.KF_FLAG_DEFAULT)
	if err != nil {
		return brokenStartMenu{fmt.Errorf("startmenu folder: %w", err)}
	}
	return startMenuEntry{dir: filepath.Join(programs, StartMenuFolder), link: writeShellLink}
}
