//go:build windows

package main

import (
	"os"
	"strings"
	"syscall"
	"unsafe"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/panel"
)

// Das Signal „zeigen“ (#2136, Ilka F1 bis F4): Der Start über das Startmenü holt das Hauptfenster des laufenden
// Bedienfelds nach vorn. Übertragen wird nichts, nur ein Ereignis der Windows-Sitzung ohne Daten; jeder Prozess im
// selben Konto kann es setzen, und mehr als das Fenster zeigen kann es nicht.

var (
	kernelZeigen             = systemDLL("kernel32.dll")
	createEvent              = kernelZeigen.proc("CreateEventW")
	openEvent                = kernelZeigen.proc("OpenEventW")
	setEvent                 = kernelZeigen.proc("SetEvent")
	closeHandle              = kernelZeigen.proc("CloseHandle")
	openProcess              = kernelZeigen.proc("OpenProcess")
	queryImageName           = kernelZeigen.proc("QueryFullProcessImageNameW")
	findWindow               = user.proc("FindWindowW")
	windowProcessID          = user.proc("GetWindowThreadProcessId")
	allowSetForegroundWindow = user.proc("AllowSetForegroundWindow")
)

const (
	bedienfeldKlasse = "JanuaPortBedienfeld"
	eventModify      = 0x0002
	queryLimited     = 0x1000
)

// erzeugeEreignis legt das selbstzurücksetzende Ereignis an; 0, wenn es nicht geht.
func erzeugeEreignis(name string) uintptr {
	h, _, _ := createEvent.Call(0, 0, 0, uintptr(unsafe.Pointer(wide(name))))
	return h
}

// lauscheAufZeigen wartet in einer eigenen Goroutine und weckt den UI-Thread mit wmZeigen ohne Daten.
func (a *application) lauscheAufZeigen() {
	h := erzeugeEreignis(panel.ZeigenName(currentSID()))
	if h == 0 {
		return
	}
	go func() {
		for {
			if r, err := syscall.WaitForSingleObject(syscall.Handle(h), syscall.INFINITE); err != nil || r != syscall.WAIT_OBJECT_0 {
				return
			}
			postMessage.Call(a.window, wmZeigen, 0, 0)
		}
	}()
}

// zweiterStart läuft im zweiten Prozess: Nur der Start über das Startmenü (zeigen) meldet sich, und nur mit dem Signal.
// Weil dieser Prozess gerade die Eingabe des Menschen hat, gibt er das Recht, ein Fenster nach vorn zu holen, genau an
// den Prozess des laufenden Bedienfelds weiter.
func zweiterStart(zeigen bool) {
	if !zeigen {
		return
	}
	if pid := laufendesBedienfeld(); pid != 0 {
		allowSetForegroundWindow.Call(uintptr(pid))
	}
	h, _, _ := openEvent.Call(eventModify, 0, uintptr(unsafe.Pointer(wide(panel.ZeigenName(currentSID())))))
	if h == 0 {
		return
	}
	defer closeHandle.Call(h)
	setEvent.Call(h)
}

// laufendesBedienfeld liefert die Prozesskennung des Bedienfelds mit derselben Programmdatei, sonst 0.
func laufendesBedienfeld() uint32 {
	w, _, _ := findWindow.Call(uintptr(unsafe.Pointer(wide(bedienfeldKlasse))), 0)
	if w == 0 {
		return 0
	}
	var pid uint32
	windowProcessID.Call(w, uintptr(unsafe.Pointer(&pid)))
	eigen, err := os.Executable()
	if pid == 0 || err != nil {
		return 0
	}
	p, _, _ := openProcess.Call(queryLimited, 0, uintptr(pid))
	if p == 0 {
		return 0
	}
	defer closeHandle.Call(p)
	var buf [1024]uint16
	n := uint32(len(buf))
	ok, _, _ := queryImageName.Call(p, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)))
	if ok == 0 || !strings.EqualFold(syscall.UTF16ToString(buf[:n]), eigen) {
		return 0
	}
	return pid
}
