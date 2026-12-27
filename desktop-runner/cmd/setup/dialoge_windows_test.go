package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/oberflaeche"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/platform"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/setup"
)

func TestMain(m *testing.M) {
	if os.Getenv("SETUP_HELFER") == "dll" {
		os.Exit(dllHelfer())
	}
	if os.Getenv("SETUP_HELFER") == "uia" {
		os.Exit(uiaHelfer())
	}
	os.Exit(m.Run())
}

var (
	user32            = windows.NewLazySystemDLL("user32.dll")
	procPostMessage   = user32.NewProc("PostMessageW")
	procGetWindowText = user32.NewProc("GetWindowTextW")
	procEnumChildren  = user32.NewProc("EnumChildWindows")
	procIsWindow      = user32.NewProc("IsWindow")
	procIsVisible     = user32.NewProc("IsWindowVisible")
	procGUIThreadInfo = user32.NewProc("GetGUIThreadInfo")
	procGetClassName  = user32.NewProc("GetClassNameW")
)

const (
	wmClose   = 0x10
	wmKeydown = 0x100
	vkReturn  = 0x0D
	vkEscape  = 0x1B
)

func post(h windows.HWND, msg uint32, w, l uintptr) {
	procPostMessage.Call(uintptr(h), uintptr(msg), w, l)
}

func fensterText(h windows.HWND) string {
	buf := make([]uint16, 512)
	procGetWindowText.Call(uintptr(h), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return windows.UTF16ToString(buf)
}

type kindFenster struct {
	h        windows.HWND
	klasse   string
	text     string
	sichtbar bool
}

var (
	gesammelt []kindFenster
	sammler   = syscall.NewCallback(func(h windows.HWND, _ uintptr) uintptr {
		buf := make([]uint16, 128)
		procGetClassName.Call(uintptr(h), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		v, _, _ := procIsVisible.Call(uintptr(h))
		gesammelt = append(gesammelt, kindFenster{h, windows.UTF16ToString(buf), fensterText(h), v != 0})
		return 1
	})
)

func knoepfe(h windows.HWND) (texte []string, sichtbar int) {
	gesammelt = nil
	procEnumChildren.Call(uintptr(h), sammler, 0)
	for _, k := range gesammelt {
		if k.klasse == "Button" {
			texte = append(texte, k.text)
			if k.sichtbar {
				sichtbar++
			}
		}
	}
	return texte, sichtbar
}

// fokus ist das Fenster mit der Tastatur im Thread des Dialogs.
func fokus(thread uint32) windows.HWND {
	var info struct {
		Size                                      uint32
		Flags                                     uint32
		Active, Focus, Capture, Menu, Move, Caret windows.HWND
		Rect                                      windows.Rect
	}
	info.Size = uint32(unsafe.Sizeof(info))
	procGUIThreadInfo.Call(uintptr(thread), uintptr(unsafe.Pointer(&info)))
	return info.Focus
}

func mitFrist(t *testing.T, f func()) {
	t.Helper()
	fertig := make(chan struct{})
	go func() {
		defer close(fertig)
		f()
	}()
	select {
	case <-fertig:
	case <-time.After(30 * time.Second):
		t.Fatal("der Dialog hängt")
	}
}

func frage() setup.Dialog {
	return setup.Dialog{Kopf: "Kopf?", Text: "Text.", Knoepfe: []string{"Eins", "Zwei"}, Vorbelegt: 1}
}

// nachErzeugen handelt kurz nach dem Erscheinen, außerhalb des Dialog-Threads.
func nachErzeugen(f func(h windows.HWND, thread uint32)) func(windows.HWND) {
	return func(h windows.HWND) {
		thread := windows.GetCurrentThreadId()
		go func() {
			time.Sleep(500 * time.Millisecond)
			f(h, thread)
		}()
	}
}

func fragen(t *testing.T, d setup.Dialog, handeln func(windows.HWND, uint32)) setup.Antwort {
	t.Helper()
	var a setup.Antwort
	var err error
	mitFrist(t, func() { a, err = (&dialoge{erzeugt: nachErzeugen(handeln)}).Fragen(d) })
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// kontrollkaestchen liest den Namen des Häkchens über UI Automation; Windows zeichnet seinen Text selbst. Ein zweiter
// Prozess liest, weil der Fensterleser das eigene Fenster nie liest.
func kontrollkaestchen(h windows.HWND) string {
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), "SETUP_HELFER=uia", "SETUP_FENSTER="+strconv.FormatUint(uint64(h), 10))
	ausgabe, err := cmd.Output()
	if err != nil {
		return err.Error()
	}
	return string(ausgabe)
}

func uiaHelfer() int {
	h, err := strconv.ParseUint(os.Getenv("SETUP_FENSTER"), 10, 64)
	if err != nil {
		return 1
	}
	fmt.Print(haekchenName(h))
	return 0
}

func haekchenName(h uint64) string {
	ctx, ende := context.WithTimeout(context.Background(), 10*time.Second)
	defer ende()
	l, err := platform.LiesFenster(ctx, h)
	if err != nil {
		return err.Error()
	}
	for _, k := range l.Knoten {
		if k.Typ == oberflaeche.TypKontrollkaestchen {
			return k.Name
		}
	}
	return "kein Häkchen"
}

func TestWindowsDialogTitelKnoepfeUndVorbelegung(t *testing.T) {
	var titel string
	var texte []string
	a := fragen(t, frage(), func(h windows.HWND, thread uint32) {
		titel = fensterText(h)
		texte, _ = knoepfe(h)
		post(fokus(thread), wmKeydown, vkReturn, 0)
	})
	if titel != setup.Titel || !slices.Contains(texte, "Eins") || !slices.Contains(texte, "Zwei") || a.Knopf != 1 {
		t.Error(titel, texte, a)
	}
}

func TestWindowsDialogEscUndKreuz(t *testing.T) {
	for name, handeln := range map[string]func(windows.HWND, uint32){
		"Esc":   func(_ windows.HWND, thread uint32) { post(fokus(thread), wmKeydown, vkEscape, 0) },
		"Kreuz": func(h windows.HWND, _ uint32) { post(h, wmClose, 0, 0) },
	} {
		if a := fragen(t, frage(), handeln); a.Knopf != -1 {
			t.Error(name, a)
		}
	}
}

func TestWindowsDialogHaekchen(t *testing.T) {
	d := frage()
	d.Haekchen = &setup.Haekchen{Text: "Haken", Hinweis: "Hinweis darunter"}
	var kaestchen string
	a := fragen(t, d, func(h windows.HWND, _ uint32) {
		kaestchen = kontrollkaestchen(h)
		post(h, tdmClickVerification, 1, 0)
		post(h, tdmClickButton, knopfBasis, 0)
	})
	// Text und Hinweis stehen am Häkchen selbst.
	if a.Knopf != 0 || !a.Haekchen || !strings.Contains(kaestchen, "Haken") || !strings.Contains(kaestchen, "Hinweis darunter") {
		t.Errorf("%+v %q", a, kaestchen)
	}
	d.Haekchen.Gesetzt = true
	if a := fragen(t, d, func(h windows.HWND, _ uint32) { post(h, tdmClickButton, knopfBasis+1, 0) }); a.Knopf != 1 || !a.Haekchen {
		t.Error("vorbelegt", a)
	}
}

func TestWindowsWarteanzeige(t *testing.T) {
	warten := setup.Dialog{Kopf: "Wartet", Text: "t", Knoepfe: []string{"Abbrechen"}}
	mitFrist(t, func() {
		w := (&dialoge{erzeugt: nachErzeugen(func(h windows.HWND, _ uint32) { post(h, tdmClickButton, knopfBasis, 0) })}).Warten(warten)
		for ende := time.Now().Add(10 * time.Second); !w.Abgebrochen() && time.Now().Before(ende); time.Sleep(50 * time.Millisecond) {
		}
		if !w.Abgebrochen() {
			t.Error("Knopf meldet nicht Abgebrochen")
		}
		w.Schliessen()

		w = (&dialoge{erzeugt: nachErzeugen(func(h windows.HWND, _ uint32) { post(h, wmClose, 0, 0) })}).Warten(warten)
		for ende := time.Now().Add(10 * time.Second); !w.Abgebrochen() && time.Now().Before(ende); time.Sleep(50 * time.Millisecond) {
		}
		if !w.Abgebrochen() {
			t.Error("Kreuz meldet nicht Abgebrochen")
		}
		w.Schliessen()

		w = (&dialoge{}).Warten(warten)
		w.Schliessen() // sofort, auch vor dem Erscheinen
		if w.Abgebrochen() {
			t.Error("selbst geschlossen ist nicht abgebrochen")
		}
		w.Schliessen()
	})
}

func TestWindowsFortschritt(t *testing.T) {
	d := setup.Dialog{Kopf: "Läuft …"}
	var erschienen atomic.Int32
	mitFrist(t, func() {
		kurz := &dialoge{erzeugt: func(windows.HWND) { erschienen.Add(1) }}
		schliessen := kurz.Fortschritt(d)
		time.Sleep(1200 * time.Millisecond) // vor zwei Sekunden
		schliessen()
		if erschienen.Load() != 0 {
			t.Error("zu früh erschienen")
		}

		var sichtbar atomic.Int32
		var offen atomic.Bool
		sichtbar.Store(-1)
		lang := &dialoge{nach: 100 * time.Millisecond, erzeugt: nachErzeugen(func(h windows.HWND, thread uint32) {
			_, n := knoepfe(h)
			sichtbar.Store(int32(n))
			post(h, wmClose, 0, 0)
			post(fokus(thread), wmKeydown, vkEscape, 0)
			time.Sleep(500 * time.Millisecond)
			v, _, _ := procIsWindow.Call(uintptr(h))
			offen.Store(v != 0)
		})}
		schliessen = lang.Fortschritt(d)
		time.Sleep(2 * time.Second)
		schliessen()
		schliessen()
		if sichtbar.Load() != 0 {
			t.Error("Knöpfe sichtbar", sichtbar.Load())
		}
		if !offen.Load() {
			t.Error("der Fortschritt ließ sich vom Menschen schließen")
		}
	})
}
