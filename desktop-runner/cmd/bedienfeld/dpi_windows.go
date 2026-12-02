//go:build windows

package main

import (
	"unsafe"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/dpi"
)

// Das Bedienfeld ist DPI-aware (internal/dpi, #1628): Windows skaliert die Fenster nicht mehr als Bitmap, also
// rechnen die nativen Dialoge ihre festen Maße selbst auf die DPI des Fensters um. Die Maße im Code gelten bei 96 DPI.

const (
	wmDpiChanged = 0x02E0
	wmSetFont    = 0x0030
	swpQuiet     = 0x0004 | 0x0010 // SWP_NOZORDER | SWP_NOACTIVATE
)

var (
	setWindowPos  = user.proc("SetWindowPos")
	getWindowRect = user.proc("GetWindowRect")
)

type winRect struct{ Left, Top, Right, Bottom int32 }

// dialogKid ist ein Kindfenster eines Dialogs mit seinem Maß bei 96 DPI.
type dialogKid struct {
	h   uintptr
	box dpi.Box
}

// dialogLayout hält die DPI eines Dialogs und seine Kinder, damit ein Monitorwechsel sie neu anordnen kann.
type dialogLayout struct {
	dpi  int
	kids []dialogKid
}

// start beginnt ein neues Layout für ein Fenster auf dem Monitor des Bedienfelds.
func (l *dialogLayout) start(window uintptr) {
	*l = dialogLayout{dpi: dpi.ForWindow(window)}
}

// create legt ein Kindfenster mit skaliertem Maß und skalierter Schrift an. 0 heißt: nicht entstanden.
func (l *dialogLayout) create(class, text string, style uintptr, box dpi.Box, parent, id uintptr) uintptr {
	b := box.Scaled(l.dpi)
	h := createWindow(0, class, text, style, b.X, b.Y, b.W, b.H, parent, id)
	if h != 0 {
		sendMessage.Call(h, wmSetFont, dpi.Font(l.dpi), 0)
		l.kids = append(l.kids, dialogKid{h, box})
	}
	return h
}

// follow folgt dem Fenster auf einen Monitor mit anderer DPI (WM_DPICHANGED): Fenster, Kinder, Schrift.
func (l *dialogLayout) follow(hwnd uintptr, newDPI int) {
	newDPI = dpi.Normalize(newDPI)
	old := dpi.Normalize(l.dpi)
	if newDPI == old {
		return
	}
	l.dpi = newDPI
	var r winRect
	if ok, _, _ := getWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r))); ok != 0 {
		w, h := dpi.Rescale(int(r.Right-r.Left), old, newDPI), dpi.Rescale(int(r.Bottom-r.Top), old, newDPI)
		setWindowPos.Call(hwnd, 0, uintptr(r.Left), uintptr(r.Top), uintptr(w), uintptr(h), swpQuiet)
	}
	font := dpi.Font(newDPI)
	for _, k := range l.kids {
		b := k.box.Scaled(newDPI)
		setWindowPos.Call(k.h, 0, uintptr(b.X), uintptr(b.Y), uintptr(b.W), uintptr(b.H), swpQuiet)
		sendMessage.Call(k.h, wmSetFont, font, 1)
	}
}
