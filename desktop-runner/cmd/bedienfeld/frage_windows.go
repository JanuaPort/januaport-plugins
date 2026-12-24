//go:build windows

package main

import (
	"strings"
	"time"
	"unicode/utf8"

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
)

// frageHoehe ist die Fensterhöhe bei 96 DPI: nach den Zeilen des Textes, begrenzt, damit die Knöpfe auch bei langer
// Eingabe auf dem Bildschirm bleiben.
func frageHoehe(text string) int {
	zeilen := 0
	for _, z := range strings.Split(text, "\n") {
		zeilen += 1 + utf8.RuneCountInString(z)/70
	}
	return min(max(zeilen*20+10, 80), 470) + 130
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
	hoehe := frageHoehe(r.Text)
	win := dpi.Box{W: 640, H: hoehe}.Scaled(a.frageGeo.dpi)
	x, y := max(0, (int(sw)-win.W)/2), max(0, (int(sh)-win.H)/2)
	h := createWindow(dialogExStyle, "JanuaPortBedienfeld", r.Titel, 0x80000000|0x00c00000|0x00080000, x, y, win.W, win.H, a.window, 0)
	if h == 0 {
		return
	}
	a.frage, a.frageID = h, r.ID
	a.frageGeo.create("STATIC", r.Text, 0x40000000|0x10000000|0x80, dpi.Box{X: 20, Y: 20, W: 590, H: hoehe - 130}, h, 0) // SS_NOPREFIX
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
