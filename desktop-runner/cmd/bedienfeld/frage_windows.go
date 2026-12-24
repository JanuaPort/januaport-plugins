//go:build windows

package main

import (
	"time"
	"unsafe"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/dpi"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/fenster"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/fensterio"
)

// Die Rückfrage zum Fernstart und zum Termin (#2136 A2) ist ein Fenster wie die Rückfrage eines Skripts: Es
// aktiviert nichts, holt nichts nach vorn, hat keinen Standardknopf und keinen Anfangsfokus. Wer es nur schließt,
// antwortet nicht; endet das Angebot von außen, geht es ohne Meldung. Wie bei der Linkfrage wirken die Knöpfe erst
// nach fenster.OeffnenWartezeit: Das Fenster kommt zu einem von außen bestimmten Zeitpunkt.

const (
	frageKnopfStarten  = 300
	frageKnopfAblehnen = 301

	// Maße bei 96 DPI: Breite und Grenzen des Textfelds, darunter Platz für die Knöpfe.
	frageBreite  = 590
	frageTextMin = 80
	frageTextMax = 470
	frageRand    = 130

	ssEditControl = 0x2000 // bricht auch ein langes Wort um und zeigt keine halbe Zeile
)

var (
	frageGetDC        = user.proc("GetDC")
	frageReleaseDC    = user.proc("ReleaseDC")
	frageDrawText     = user.proc("DrawTextW")
	frageSelectObject = systemDLL("gdi32.dll").proc("SelectObject")
)

// frageMass wählt die erste Fassung, die in die Höhe passt, und nennt die Fensterhöhe bei 96 DPI. Passt keine, bleibt
// die letzte; die Höhe ist begrenzt, damit die Knöpfe auf dem Bildschirm bleiben.
func (a *application) frageMass(texte []string, ppi int) (string, int) {
	text, hoehe := "", 0
	for _, t := range texte {
		text, hoehe = t, a.textHoehe(t, ppi)
		if hoehe <= frageTextMax {
			break
		}
	}
	return text, min(max(hoehe, frageTextMin), frageTextMax) + frageRand
}

// textHoehe misst, wie hoch der Text im Feld wird (in Maßen bei 96 DPI).
func (a *application) textHoehe(text string, ppi int) int {
	dc, _, _ := frageGetDC.Call(a.window)
	if dc == 0 {
		return frageTextMax
	}
	defer frageReleaseDC.Call(a.window, dc)
	alt, _, _ := frageSelectObject.Call(dc, dpi.Font(ppi))
	defer frageSelectObject.Call(dc, alt)
	r := winRect{Right: int32(dpi.Scale(frageBreite, ppi))}
	// DT_CALCRECT, DT_WORDBREAK, DT_NOPREFIX, DT_EDITCONTROL wie das Feld
	frageDrawText.Call(dc, uintptr(unsafe.Pointer(wide(text))), ^uintptr(0), uintptr(unsafe.Pointer(&r)), 0x400|0x10|0x800|0x2000)
	ppi = dpi.Normalize(ppi)
	return (int(r.Bottom-r.Top)*dpi.Base+ppi-1)/ppi + 4
}

// frageZeigen öffnet die Rückfrage anstelle einer früheren; nil schließt sie nur.
func (a *application) frageZeigen(r *fensterio.Rueckfrage) {
	a.frageZu()
	if r == nil {
		return
	}
	sw, _, _ := getSystemMetrics.Call(0)
	sh, _, _ := getSystemMetrics.Call(1)
	a.frageGeo.start(a.window)
	text, hoehe := a.frageMass(append([]string{r.Text}, r.Kuerzer...), a.frageGeo.dpi)
	win := dpi.Box{W: 640, H: hoehe}.Scaled(a.frageGeo.dpi)
	x, y := max(0, (int(sw)-win.W)/2), max(0, (int(sh)-win.H)/2)
	h := createWindow(dialogExStyle, "JanuaPortBedienfeld", r.Titel, 0x80000000|0x00c00000|0x00080000, x, y, win.W, win.H, a.window, 0)
	if h == 0 {
		return
	}
	a.frage, a.frageID = h, r.ID
	// SS_NOPREFIX: „&“ bleibt Text.
	a.frageGeo.create("STATIC", text, 0x40000000|0x10000000|ssEditControl|0x80, dpi.Box{X: 20, Y: 20, W: frageBreite, H: hoehe - frageRand}, h, 0)
	for i, text := range []string{r.Ja, r.Nein} {
		b := a.frageGeo.create("BUTTON", text, buttonStyle, dpi.Box{X: 20 + i*300, Y: hoehe - 100, W: 285, H: 40}, h, uintptr(frageKnopfStarten+i))
		if b == 0 {
			a.frageZu()
			return
		}
	}
	showWindow.Call(h, showNoActivate)
	a.frageSeit = time.Now()
}

func (a *application) frageZu() {
	h := a.frage
	a.frage, a.frageID = 0, ""
	if h != 0 {
		destroyWindow.Call(h)
	}
}

// frageCommand: ein Klick auf „Starten“ oder „Ablehnen“.
func (a *application) frageCommand(knopf int) {
	if time.Since(a.frageSeit) < fenster.OeffnenWartezeit {
		return
	}
	id := a.frageID
	a.frageZu()
	if a.haupt != nil && id != "" {
		a.haupt.Antwort(id, knopf == frageKnopfStarten)
	}
}
