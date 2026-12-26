package main

import (
	"encoding/binary"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/setup"
)

// Die Dialoge sind TaskDialogs (comctl32 6, aus dem Manifest). Titel und Texte kommen nur aus internal/setup.

const (
	tdfAbbruchErlaubt    = 0x0008 // Esc und Kreuz wirken
	tdfHaekchenGesetzt   = 0x0100
	tdfLaufbalken        = 0x0400
	tdfZeitgeber         = 0x0800
	tdnErzeugt           = 0
	tdnKnopf             = 2
	tdnZeitgeber         = 4
	wmUser               = 0x400
	tdmClickButton       = wmUser + 102
	tdmSetMarquee        = wmUser + 107
	tdmClickVerification = wmUser + 113

	knopfBasis      = 100 // eigene Knöpfe; darunter liegen die Kennungen von Windows
	fortschrittNach = 2 * time.Second
	swHide          = 0
)

var (
	comctl32        = windows.NewLazySystemDLL("comctl32.dll")
	dUser32         = windows.NewLazySystemDLL("user32.dll")
	procTaskDialog  = comctl32.NewProc("TaskDialogIndirect")
	procDialogSende = dUser32.NewProc("PostMessageW")
	procKinder      = dUser32.NewProc("EnumChildWindows")
	procKlasse      = dUser32.NewProc("GetClassNameW")
	procZeigen      = dUser32.NewProc("ShowWindow")
)

type art int

const (
	artFrage art = iota
	artWarten
	artFortschritt
)

// zustand gehört zu einem offenen Dialog.
type zustand struct {
	art         art
	erzeugt     func(windows.HWND) // nur Tests
	schliessen  atomic.Bool        // das Setup will ihn schließen
	abgebrochen atomic.Bool        // der Mensch hat Abbrechen, Esc oder das Kreuz benutzt
}

var (
	dialogSperre sync.Mutex
	offene       = map[uintptr]*zustand{}
	naechste     uintptr

	rueckruf = syscall.NewCallback(dialogNachricht)
	verbirgt = syscall.NewCallback(knopfVerbergen)
)

func dialogSenden(hwnd windows.HWND, msg uint32, w, l uintptr) {
	procDialogSende.Call(uintptr(hwnd), uintptr(msg), w, l)
}

func knopfVerbergen(hwnd windows.HWND, _ uintptr) uintptr {
	var name [16]uint16
	procKlasse.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)))
	if windows.UTF16ToString(name[:]) == "Button" {
		procZeigen.Call(uintptr(hwnd), swHide)
	}
	return 1
}

func dialogNachricht(hwnd windows.HWND, msg uint32, w, _, id uintptr) uintptr {
	dialogSperre.Lock()
	z := offene[id]
	dialogSperre.Unlock()
	if z == nil {
		return 0
	}
	switch msg {
	case tdnErzeugt:
		if z.art != artFrage {
			dialogSenden(hwnd, tdmSetMarquee, 1, 30)
		}
		if z.art == artFortschritt {
			procKinder.Call(uintptr(hwnd), verbirgt, 0)
		}
		if z.erzeugt != nil {
			z.erzeugt(hwnd)
		}
	case tdnZeitgeber:
		if z.schliessen.Load() {
			dialogSenden(hwnd, tdmClickButton, knopfBasis, 0)
		}
	case tdnKnopf:
		switch {
		case z.art == artFrage || z.schliessen.Load():
			return 0 // S_OK: schließen
		case z.art == artWarten:
			z.abgebrochen.Store(true)
			return 0
		}
		return 1 // S_FALSE: Der Fortschritt bleibt, bis das Setup ihn schließt.
	}
	return 0
}

// aufbau ist TASKDIALOGCONFIG. Die Struktur ist auf ein Byte gepackt, deshalb ein Feld nach dem anderen.
type aufbau struct {
	daten [160]byte
	pin   runtime.Pinner
}

func (a *aufbau) wort(off int, v uint32) { binary.LittleEndian.PutUint32(a.daten[off:], v) }
func (a *aufbau) zeiger(off int, v uintptr) {
	binary.LittleEndian.PutUint64(a.daten[off:], uint64(v))
}

func (a *aufbau) text(s string) (uintptr, error) {
	p, err := windows.UTF16PtrFromString(s)
	if err != nil {
		return 0, err
	}
	a.pin.Pin(p)
	return uintptr(unsafe.Pointer(p)), nil
}

func (a *aufbau) textIn(off int, s string) error {
	p, err := a.text(s)
	a.zeiger(off, p)
	return err
}

// zeigen öffnet den Dialog und kehrt erst zurück, wenn er zu ist. Der Aufrufer hält den Thread fest.
func zeigen(d setup.Dialog, z *zustand) (knopf int32, haekchen bool, err error) {
	if err = procTaskDialog.Find(); err != nil {
		return 0, false, err
	}
	a := &aufbau{}
	defer a.pin.Unpin()

	dialogSperre.Lock()
	naechste++
	id := naechste
	offene[id] = z
	dialogSperre.Unlock()
	defer func() {
		dialogSperre.Lock()
		delete(offene, id)
		dialogSperre.Unlock()
	}()

	knoepfe := d.Knoepfe
	if len(knoepfe) == 0 {
		knoepfe = []string{" "} // Windows zeigt sonst „OK“; der Fortschritt verbirgt den Knopf
	}
	flags := uint32(tdfZeitgeber)
	if z.art != artFortschritt {
		flags |= tdfAbbruchErlaubt
	}
	if z.art != artFrage {
		flags |= tdfLaufbalken
	}
	liste := make([]byte, 12*len(knoepfe)) // TASKDIALOG_BUTTON, gepackt
	erster := &liste[0]
	a.pin.Pin(erster)
	for i, k := range knoepfe {
		p, err := a.text(k)
		if err != nil {
			return 0, false, err
		}
		binary.LittleEndian.PutUint32(liste[12*i:], uint32(knopfBasis+i))
		binary.LittleEndian.PutUint64(liste[12*i+4:], uint64(p))
	}
	a.wort(0, uint32(len(a.daten)))
	if h := d.Haekchen; h != nil {
		text := h.Text
		if h.Hinweis != "" {
			text += "\n" + h.Hinweis
		}
		if err := a.textIn(92, text); err != nil {
			return 0, false, err
		}
		if h.Gesetzt {
			flags |= tdfHaekchenGesetzt
		}
	}
	a.wort(20, flags)
	if err := a.textIn(28, setup.Titel); err != nil {
		return 0, false, err
	}
	if err := a.textIn(44, d.Kopf); err != nil {
		return 0, false, err
	}
	if err := a.textIn(52, d.Text); err != nil {
		return 0, false, err
	}
	a.wort(60, uint32(len(knoepfe)))
	a.zeiger(64, uintptr(unsafe.Pointer(erster)))
	a.wort(72, uint32(knopfBasis+d.Vorbelegt))
	a.zeiger(140, rueckruf)
	a.zeiger(148, id)

	var gewaehlt, gesetzt int32
	hr, _, _ := procTaskDialog.Call(uintptr(unsafe.Pointer(&a.daten[0])), uintptr(unsafe.Pointer(&gewaehlt)), 0,
		uintptr(unsafe.Pointer(&gesetzt)))
	if hr != 0 {
		return 0, false, fmt.Errorf("TaskDialogIndirect 0x%x", uint32(hr))
	}
	return gewaehlt, gesetzt != 0, nil
}

// dialoge sind die Fenster des sichtbaren Laufs.
type dialoge struct {
	erzeugt func(windows.HWND) // nur Tests
	nach    time.Duration      // bis zum Fortschritt; leer sind zwei Sekunden
}

func (d *dialoge) Fragen(dlg setup.Dialog) (setup.Antwort, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	knopf, haekchen, err := zeigen(dlg, &zustand{erzeugt: d.erzeugt})
	if err != nil {
		return setup.Antwort{}, err
	}
	i := int(knopf) - knopfBasis
	if i < 0 || i >= len(dlg.Knoepfe) {
		i = -1 // Esc oder Kreuz
	}
	return setup.Antwort{Knopf: i, Haekchen: dlg.Haekchen != nil && haekchen}, nil
}

// anzeige läuft in eigener Goroutine neben dem Ablauf.
type anzeige struct {
	z      zustand
	fertig chan struct{}
}

func (a *anzeige) oeffnen(dlg setup.Dialog) {
	defer close(a.fertig)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	// Ohne Fenster lässt sich nicht abbrechen; dann wird gar nicht erst gewartet.
	if _, _, err := zeigen(dlg, &a.z); err != nil && a.z.art == artWarten {
		a.z.abgebrochen.Store(true)
	}
}

func (a *anzeige) Abgebrochen() bool { return a.z.abgebrochen.Load() }

func (a *anzeige) Schliessen() {
	a.z.schliessen.Store(true)
	<-a.fertig
}

func (d *dialoge) Warten(dlg setup.Dialog) setup.Warteanzeige {
	a := &anzeige{fertig: make(chan struct{})}
	a.z.art, a.z.erzeugt = artWarten, d.erzeugt
	go a.oeffnen(dlg)
	return a
}

func (d *dialoge) Fortschritt(dlg setup.Dialog) func() {
	nach := d.nach
	if nach == 0 {
		nach = fortschrittNach
	}
	a := &anzeige{fertig: make(chan struct{})}
	a.z.art, a.z.erzeugt = artFortschritt, d.erzeugt
	stopp := make(chan struct{})
	go func() {
		uhr := time.NewTimer(nach)
		defer uhr.Stop()
		select {
		case <-stopp:
			close(a.fertig)
		case <-uhr.C:
			a.oeffnen(dlg)
		}
	}()
	var einmal sync.Once
	return func() {
		einmal.Do(func() {
			a.z.schliessen.Store(true)
			close(stopp)
			<-a.fertig
		})
	}
}
