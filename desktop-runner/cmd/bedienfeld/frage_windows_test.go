//go:build windows

package main

import (
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/fenster"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/fensterio"
)

// Die Rückfrage zu Fernstart und Termin (#2136 A2, Ilka F1 bis F3) an echten Fenstern: Sie aktiviert nichts, hat
// keinen Standardknopf und keinen Fokus, Enter und Leertaste bestätigen nichts, fremder Text bleibt Text.

var (
	probeUser          = syscall.NewLazyDLL("user32.dll")
	probeForeground    = probeUser.NewProc("GetForegroundWindow")
	probeFocus         = probeUser.NewProc("GetFocus")
	probeActive        = probeUser.NewProc("GetActiveWindow")
	probeDlgItem       = probeUser.NewProc("GetDlgItem")
	probeWindow        = probeUser.NewProc("GetWindow")
	probeWindowText    = probeUser.NewProc("GetWindowTextW")
	probeWindowLong    = probeUser.NewProc("GetWindowLongPtrW")
	probeIsWindow      = probeUser.NewProc("IsWindow")
	probeWindowVisible = probeUser.NewProc("IsWindowVisible")
)

func probeText(h uintptr) string {
	var buf [2048]uint16
	n, _, _ := probeWindowText.Call(h, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return string(utf16.Decode(buf[:n]))
}

// frageFenster baut den Teil des Bedienfelds, den ein echtes Rückfragefenster braucht.
func frageFenster(t *testing.T) (*application, *fakeHaupt) {
	t.Helper()
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	a := newOpening(t).a
	h := &fakeHaupt{persoenlich: true}
	mitHaupt(t, a, h)
	a.instance, _, _ = getModuleHandle.Call(0)
	class := wide("JanuaPortBedienfeld")
	wc := windowClass{Instance: a.instance, Proc: syscall.NewCallback(windowProc), Name: class, Background: 6}
	wc.Size = uint32(unsafe.Sizeof(wc))
	registerClass.Call(uintptr(unsafe.Pointer(&wc))) // schon angelegt ist kein Fehler
	a.window, _, _ = createWindowEx.Call(WS_EX_NOACTIVATE, uintptr(unsafe.Pointer(class)), 0, 0, 0, 0, 0, 0, 0, 0, a.instance, 0)
	if a.window == 0 {
		t.Fatal("kein Fenster")
	}
	t.Cleanup(func() {
		a.frageZu()
		w := a.window
		a.window = 0 // sonst beendet WM_DESTROY die Nachrichtenschleife des Tests
		destroyWindow.Call(w)
	})
	return a, h
}

func TestRueckfrageFensterAktiviertNichtsUndEnterBestaetigtNicht(t *testing.T) {
	a, h := frageFenster(t)
	text := "Ihre KI möchte dieses Skript auf diesem PC starten.\n\nBemerkung: <b>& Starten</b>\n\nOhne Antwort verfällt die Anfrage nach 5 Minuten."
	a.frageZeigen(&fensterio.Rueckfrage{ID: "R1", Titel: "„abgleich“ jetzt starten?", Text: text, Ja: "Starten", Nein: "Ablehnen"})
	if a.frage == 0 {
		t.Fatal("kein Rückfragefenster")
	}
	ja, _, _ := probeDlgItem.Call(a.frage, frageKnopfStarten)
	nein, _, _ := probeDlgItem.Call(a.frage, frageKnopfAblehnen)
	statisch, _, _ := probeWindow.Call(a.frage, 5) // GW_CHILD: der Text entsteht zuerst
	if ja == 0 || nein == 0 || statisch == 0 {
		t.Fatal("Teile fehlen")
	}
	if probeText(a.frage) != "„abgleich“ jetzt starten?" || probeText(ja) != "Starten" || probeText(nein) != "Ablehnen" {
		t.Fatal("Beschriftung", probeText(a.frage), probeText(ja), probeText(nein))
	}
	if got := probeText(statisch); got != text {
		t.Fatalf("der Text ist nicht nur Text: %q", got)
	}
	if ok, _, _ := probeWindowVisible.Call(a.frage); ok == 0 {
		t.Fatal("nicht sichtbar")
	}
	exstyle, _, _ := probeWindowLong.Call(a.frage, ^uintptr(19)) // GWL_EXSTYLE
	if exstyle&WS_EX_NOACTIVATE == 0 {
		t.Error("aktiviert beim Klick")
	}
	if statischStil, _, _ := probeWindowLong.Call(statisch, ^uintptr(15)); statischStil&0x80 == 0 {
		t.Error("& würde als Kürzel gelesen")
	}
	for _, knopf := range []uintptr{ja, nein} {
		if stil, _, _ := probeWindowLong.Call(knopf, ^uintptr(15)); stil&0xf != 0 { // GWL_STYLE: gewöhnlicher Knopf
			t.Error("Standardknopf")
		}
	}
	for name, proc := range map[string]*syscall.LazyProc{"Vordergrund": probeForeground, "aktiv": probeActive, "Fokus": probeFocus} {
		if got, _, _ := proc.Call(); got != 0 && (got == a.frage || got == ja || got == nein) {
			t.Error(name, "liegt auf der Rückfrage")
		}
	}
	for _, taste := range []uintptr{0x0D, 0x20} { // Enter, Leertaste
		sendMessage.Call(a.frage, 0x100, taste, 1)          // WM_KEYDOWN
		sendMessage.Call(a.frage, 0x102, taste, 1)          // WM_CHAR
		sendMessage.Call(a.frage, 0x101, taste, 0xc0000001) // WM_KEYUP
	}
	if len(h.antworten) != 0 || a.frage == 0 {
		t.Fatal("Enter oder Leertaste bestätigen", h.antworten)
	}
}

func TestRueckfrageFensterAntwortUndSchliessen(t *testing.T) {
	a, h := frageFenster(t)
	zeige := func(id string) uintptr {
		a.frageZeigen(&fensterio.Rueckfrage{ID: id, Titel: "„abgleich“ jetzt starten?", Text: "Text", Ja: "Starten", Nein: "Ablehnen"})
		if a.frage == 0 {
			t.Fatal("kein Rückfragefenster")
		}
		return a.frage
	}
	weg := func(f uintptr) bool { r, _, _ := probeIsWindow.Call(f); return r == 0 && a.frage == 0 }
	druecke := func(knopf uintptr) {
		time.Sleep(fenster.OeffnenWartezeit) // vorher wirkt kein Klick (TestRueckfrageFensterKlickSperre)
		klicke(a, knopf)
	}

	f := zeige("R1")
	druecke(frageKnopfStarten)
	if !weg(f) {
		t.Fatal("bleibt nach „Starten“")
	}
	f = zeige("R2")
	druecke(frageKnopfAblehnen)
	if !weg(f) {
		t.Fatal("bleibt nach „Ablehnen“")
	}
	// Von außen beendet oder vom Menschen nur weggeklickt: keine Antwort, keine Meldung.
	f = zeige("R3")
	a.frageZeigen(nil)
	if !weg(f) {
		t.Fatal("bleibt, obwohl das Angebot weg ist")
	}
	f = zeige("R4")
	sendMessage.Call(f, 0x10, 0, 0) // WM_CLOSE
	if !weg(f) || a.aux != 0 {
		t.Fatal("Schließen")
	}
	// Eine neue Frage ersetzt die alte.
	f = zeige("R5")
	g := zeige("R6")
	if r, _, _ := probeIsWindow.Call(f); r != 0 && f != g {
		t.Fatal("zwei Rückfragen")
	}
	druecke(frageKnopfStarten)
	if want := []string{"R1 true", "R2 false", "R6 true"}; !slices.Equal(h.antworten, want) {
		t.Fatal(h.antworten)
	}
}

func klicke(a *application, knopf uintptr) {
	b, _, _ := probeDlgItem.Call(a.frage, knopf)
	windowProc(a.frage, 0x111, knopf, b) // WM_COMMAND wie ein Mausklick
}

// Wie bei der Linkfrage (#2163): Kurz nach dem Anzeigen bewirken „Starten“ und „Ablehnen“ nichts, damit ein Klick,
// der gerade etwas anderem galt, weder startet noch ablehnt.
func TestRueckfrageFensterKlickSperre(t *testing.T) {
	a, h := frageFenster(t)
	zeige := func(id string) uintptr {
		a.frageZeigen(&fensterio.Rueckfrage{ID: id, Titel: "„abgleich“ jetzt starten?", Text: "Text", Ja: "Starten", Nein: "Ablehnen"})
		if a.frage == 0 {
			t.Fatal("kein Rückfragefenster")
		}
		return a.frage
	}
	f := zeige("R1")
	klicke(a, frageKnopfStarten)
	klicke(a, frageKnopfAblehnen)
	if a.frage != f || len(h.antworten) != 0 {
		t.Fatal("Klick sofort nach dem Anzeigen wirkt", h.antworten)
	}
	time.Sleep(fenster.OeffnenWartezeit)
	klicke(a, frageKnopfStarten)
	if a.frage != 0 || !slices.Equal(h.antworten, []string{"R1 true"}) {
		t.Fatal("Klick nach der Wartezeit", h.antworten)
	}
	// Jede neue Frage hat ihre eigene Sperre.
	g := zeige("R2")
	klicke(a, frageKnopfStarten)
	if a.frage != g || len(h.antworten) != 1 {
		t.Fatal("zweite Frage ohne Sperre", h.antworten)
	}
}

// Die Höhe folgt dem Text und bleibt auch bei langer Eingabe auf dem Bildschirm.
func TestRueckfrageHoehe(t *testing.T) {
	kurz, lang, riesig := frageHoehe("kurz"), frageHoehe(strings.Repeat("Zeile\n", 12)), frageHoehe(strings.Repeat("a", 20000))
	if kurz < 200 || lang <= kurz || riesig > 600 || riesig < lang {
		t.Fatal(kurz, lang, riesig)
	}
}
