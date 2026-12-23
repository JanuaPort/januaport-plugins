//go:build windows

package platform

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/oberflaeche"
	"golang.org/x/sys/windows"
)

// Native Proben für jnpt.element (#1919 D1) an echten Testfenstern, jeweils in einem eigenen Kindprozess. In CI ist
// JNPT_UIA_REQUIRED=1 gesetzt: Dort wird nie übersprungen.

const uiaKind = "JNPT_UIA_KIND"

var (
	tu32           = windows.NewLazySystemDLL("user32.dll")
	tk32           = windows.NewLazySystemDLL("kernel32.dll")
	tStation       = tu32.NewProc("GetProcessWindowStation")
	tStationInfo   = tu32.NewProc("GetUserObjectInformationW")
	tModule        = tk32.NewProc("GetModuleHandleW")
	tRegister      = tu32.NewProc("RegisterClassExW")
	tClassInfo     = tu32.NewProc("GetClassInfoExW")
	tCreate        = tu32.NewProc("CreateWindowExW")
	tDefProc       = tu32.NewProc("DefWindowProcW")
	tSend          = tu32.NewProc("SendMessageW")
	tSetLong       = tu32.NewProc("SetWindowLongPtrW")
	tEnable        = tu32.NewProc("EnableWindow")
	tGetMessage    = tu32.NewProc("GetMessageW")
	tPeek          = tu32.NewProc("PeekMessageW")
	tTranslate     = tu32.NewProc("TranslateMessage")
	tDispatch      = tu32.NewProc("DispatchMessageW")
	tCreateMenu    = tu32.NewProc("CreateMenu")
	tCreatePopup   = tu32.NewProc("CreatePopupMenu")
	tAppendMenu    = tu32.NewProc("AppendMenuW")
	tSetMenu       = tu32.NewProc("SetMenu")
	tForeground    = tu32.NewProc("SetForegroundWindow")
	tDestroyWindow = tu32.NewProc("DestroyWindow")
)

func uiaProbe(t *testing.T) {
	t.Helper()
	if os.Getenv("JNPT_UIA_REQUIRED") == "1" {
		return
	}
	station, _, _ := tStation.Call()
	var flags struct {
		inherit, reserved int32
		flags             uint32
	}
	var n uint32
	ok, _, _ := tStationInfo.Call(station, 1, uintptr(unsafe.Pointer(&flags)), unsafe.Sizeof(flags), uintptr(unsafe.Pointer(&n)))
	if ok == 0 || flags.flags&1 == 0 {
		t.Skip("keine interaktive Sitzung; in CI Pflicht (JNPT_UIA_REQUIRED=1)")
	}
}

func wide(s string) uintptr {
	p, err := windows.UTF16PtrFromString(s)
	if err != nil {
		panic(err)
	}
	return uintptr(unsafe.Pointer(p))
}

type wndClassEx struct {
	size, style                        uint32
	proc                               uintptr
	clsExtra, wndExtra                 int32
	instance, icon, cursor, background uintptr
	menu, name                         uintptr
	iconSm                             uintptr
}

type testWindows struct{ instance, main uintptr }

func neueFenster(t *testing.T, titel string) *testWindows {
	t.Helper()
	instance, _, _ := tModule.Call(0)
	name := wide("JNPTTest")
	proc := windows.NewCallback(func(h, m, w, l uintptr) uintptr {
		r, _, _ := tDefProc.Call(h, m, w, l)
		return r
	})
	class := wndClassEx{proc: proc, instance: instance, background: 6, name: name}
	class.size = uint32(unsafe.Sizeof(class))
	tRegister.Call(uintptr(unsafe.Pointer(&class)))
	main, _, err := tCreate.Call(0, name, wide(titel), 0x10CF0000, 40, 40, 720, 520, 0, 0, instance, 0)
	if main == 0 {
		t.Fatal("Fenster", err)
	}
	return &testWindows{instance, main}
}

// kind legt ein sichtbares Kindfenster an.
func (w *testWindows) kind(parent uintptr, class, text string, stil uintptr, x, y, b, h, id uintptr) uintptr {
	c, _, _ := tCreate.Call(0, wide(class), wide(text), 0x50000000|stil, x, y, b, h, parent, id, w.instance, 0)
	return c
}

// ableiten benennt eine Standardklasse um, wie Delphi es tut (TEdit, TButton).
func (w *testWindows) ableiten(alt, neu string) {
	var class wndClassEx
	class.size = uint32(unsafe.Sizeof(class))
	tClassInfo.Call(0, wide(alt), uintptr(unsafe.Pointer(&class)))
	class.size, class.instance, class.name, class.style = uint32(unsafe.Sizeof(class)), w.instance, wide(neu), class.style&^0x4000
	tRegister.Call(uintptr(unsafe.Pointer(&class)))
}

func (w *testWindows) zeichenkette(h uintptr, msg uintptr, s string) {
	tSend.Call(h, msg, 0, wide(s))
}

const geheimText = "GEHEIM-Kunde Muster"

// win32Fenster baut die SEC-Fälle mit Standardelementen; Ausgabe: Hauptfenster und Knopf "Buchen".
func win32Fenster(t *testing.T) (uintptr, uintptr) {
	w := neueFenster(t, "Buchungserfassung (Demo)")
	m := w.main
	w.kind(m, "STATIC", "Rechnung", 0, 20, 20, 150, 20, 200)
	w.kind(m, "EDIT", "GEHEIM-FELD", 0x800000, 180, 20, 150, 24, 101)
	w.kind(m, "STATIC", geheimText, 0, 20, 60, 150, 20, 201)
	w.kind(m, "EDIT", "GEHEIM-OHNE-FELDNAME", 0x800000, 180, 60, 150, 24, 102)
	typed := w.kind(m, "EDIT", "", 0x800000, 340, 60, 150, 24, 103)
	for _, r := range "GEHEIM-GETIPPT" {
		tSend.Call(typed, 0x102, uintptr(r), 0)
	}
	w.kind(m, "EDIT", "GEHEIM-KENNWORT", 0x800000|0x20, 500, 60, 150, 24, 104)
	w.kind(m, "STATIC", geheimText, 0, 20, 100, 150, 20, 202)
	combo := w.kind(m, "COMBOBOX", "", 0x3|0x200000, 180, 100, 200, 120, 130)
	w.zeichenkette(combo, 0x143, "GEHEIM-Auswahl")
	tSend.Call(combo, 0x14E, 0, 0)
	w.kind(m, "STATIC", geheimText, 0, 20, 140, 150, 20, 203)
	list := w.kind(m, "LISTBOX", "", 0x800000|1, 180, 140, 250, 60, 120)
	w.zeichenkette(list, 0x180, "Müller, Hans")
	w.zeichenkette(list, 0x180, "GEHEIM-ZEILE")
	w.kind(m, "STATIC", geheimText, 0, 20, 210, 150, 20, 204)
	w.kind(m, "BUTTON", "", 0xB, 180, 210, 100, 28, 111)
	w.kind(m, "STATIC", geheimText, 0, 20, 245, 150, 20, 205)
	w.kind(m, "BUTTON", "", 0x3, 180, 245, 20, 20, 112)
	w.kind(m, "STATIC", geheimText, 0, 20, 275, 150, 20, 206)
	w.kind(m, "BUTTON", "", 0x9, 180, 275, 20, 20, 113)
	buchen := w.kind(m, "BUTTON", "Buchen", 0, 20, 320, 100, 30, 110)
	w.kind(m, "BUTTON", "Akte Müller öffnen", 0, 130, 320, 180, 30, 114)
	w.kind(m, "BUTTON", "Abmelden (MMuster)", 0, 320, 320, 180, 30, 115)
	w.kind(m, "BUTTON", "Kunde 10023 öffnen", 0, 510, 320, 180, 30, 116)
	menu, _, _ := tCreateMenu.Call()
	sub, _, _ := tCreatePopup.Call()
	tAppendMenu.Call(sub, 0, 301, wide("Storno"))
	tAppendMenu.Call(menu, 0x10, sub, wide("Vorgang"))
	tSetMenu.Call(m, menu)
	return m, buchen
}

// delphiFenster: abgeleitete Klassen, Kennung gleich Fensterhandle.
func delphiFenster(t *testing.T) (uintptr, uintptr) {
	w := neueFenster(t, "Kundenverwaltung")
	w.ableiten("EDIT", "TEdit")
	w.ableiten("BUTTON", "TButton")
	w.ableiten("STATIC", "TStaticText")
	kind := func(class, text string, stil, x, y, b, h uintptr) uintptr {
		c := w.kind(w.main, class, text, stil, x, y, b, h, 0)
		tSetLong.Call(c, ^uintptr(11), c) // GWLP_ID = Handle
		return c
	}
	kind("TStaticText", geheimText, 0, 20, 20, 150, 20)
	kind("TEdit", "GEHEIM-FELD", 0x800000, 180, 20, 150, 24)
	return w.main, kind("TButton", "Buchen", 0, 20, 60, 100, 30)
}

// popupFenster: gesperrtes Hauptfenster mit Hinweisfenster davor.
func popupFenster(t *testing.T) (uintptr, uintptr) {
	w := neueFenster(t, "Buchungserfassung (Demo)")
	list := w.kind(w.main, "LISTBOX", "", 0x800000|1, 20, 20, 250, 60, 120)
	w.zeichenkette(list, 0x180, "Zeppelin, Hans")
	w.kind(w.main, "BUTTON", "Buchen", 0, 20, 100, 100, 30, 110)
	popup, _, _ := tCreate.Call(0, wide("JNPTTest"), wide("Hinweis"), 0x80000000|0x00C00000|0x10000000, 80, 80, 360, 200, w.main, 0, w.instance, 0)
	w.kind(popup, "STATIC", "Datensatz Zeppelin ist gesperrt", 0, 20, 20, 300, 20, 210)
	ok := w.kind(popup, "BUTTON", "OK", 0, 20, 60, 90, 30, 2)
	w.kind(popup, "BUTTON", "Zeppelin entsperren", 0, 130, 60, 160, 30, 3)
	tEnable.Call(w.main, 0)
	return w.main, ok
}

// TestUIAFensterKind ist der Kindprozess: Er baut das Testfenster, meldet die Handles und verteilt Nachrichten.
func TestUIAFensterKind(t *testing.T) {
	art := os.Getenv(uiaKind)
	if art == "" {
		return
	}
	runtime.LockOSThread()
	var main, button uintptr
	switch art {
	case "delphi":
		main, button = delphiFenster(t)
	case "popup":
		main, button = popupFenster(t)
	default:
		main, button = win32Fenster(t)
	}
	fmt.Fprintf(os.Stdout, "JNPT-HWND %d %d\n", main, button)
	var msg struct {
		hwnd    uintptr
		message uint32
		w, l    uintptr
		time    uint32
		x, y    int32
		private uint32
	}
	if art == "haengt" {
		for end := time.Now().Add(time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			for {
				if r, _, _ := tPeek.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 1); r == 0 {
					break
				}
				tDispatch.Call(uintptr(unsafe.Pointer(&msg)))
			}
		}
		fmt.Fprintln(os.Stdout, "JNPT-HAENGT")
		time.Sleep(time.Minute) // verteilt keine Nachrichten mehr
		return
	}
	for {
		r, _, _ := tGetMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		tTranslate.Call(uintptr(unsafe.Pointer(&msg)))
		tDispatch.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

// starten startet cmd und liefert die Zahlen der ersten Zeile "JNPT-HWND …" und den Leser für weitere Zeilen.
func starten(t *testing.T, cmd *exec.Cmd) ([]uint64, *bufio.Scanner) {
	t.Helper()
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	timer := time.AfterFunc(30*time.Second, func() { cmd.Process.Kill() })
	t.Cleanup(func() {
		timer.Stop()
		cmd.Process.Kill()
		cmd.Wait()
	})
	lines := bufio.NewScanner(out)
	for lines.Scan() {
		rest, ok := strings.CutPrefix(lines.Text(), "JNPT-HWND ")
		if !ok {
			continue
		}
		var handles []uint64
		for _, f := range strings.Fields(rest) {
			n, err := strconv.ParseUint(f, 10, 64)
			if err != nil {
				t.Fatal(err)
			}
			handles = append(handles, n)
		}
		return handles, lines
	}
	t.Fatal("Testfenster hat sich nicht gemeldet")
	return nil, nil
}

func fensterStarten(t *testing.T, art string) ([]uint64, *bufio.Scanner) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestUIAFensterKind$", "-test.v")
	cmd.Env = append(os.Environ(), uiaKind+"="+art)
	h, lines := starten(t, cmd)
	time.Sleep(500 * time.Millisecond)
	return h, lines
}

func powershellFenster(t *testing.T, script string) uint64 {
	t.Helper()
	path := filepath.Join(t.TempDir(), "fenster.ps1")
	// BOM: Windows PowerShell liest die Datei sonst nicht als UTF-8.
	if err := os.WriteFile(path, append([]byte{0xEF, 0xBB, 0xBF}, script...), 0600); err != nil {
		t.Fatal(err)
	}
	h, _ := starten(t, exec.Command("powershell.exe", "-NoProfile", "-ExecutionPolicy", "Bypass", "-STA", "-File", path))
	time.Sleep(time.Second)
	return h[0]
}

func lies(t *testing.T, hwnd uint64) oberflaeche.Lesung {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	start := time.Now()
	l, err := LiesFenster(ctx, hwnd)
	if err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatal("zu langsam", d)
	}
	if !l.BaumVollstaendig || !l.VergleichVollstaendig || len(l.Knoten) == 0 {
		t.Fatal("unvollständig", l.BaumVollstaendig, l.VergleichVollstaendig, len(l.Knoten))
	}
	return l
}

func tabelle(t *testing.T, entries string) *oberflaeche.Tabelle {
	t.Helper()
	tab, err := oberflaeche.Lesen([]byte(`{"version":1,"elemente":{` + entries + `}}`))
	if err != nil {
		t.Fatal(err)
	}
	return tab
}

func suche(t *testing.T, l oberflaeche.Lesung, tab *oberflaeche.Tabelle, name string) []oberflaeche.Treffer {
	t.Helper()
	e, ok := tab.Eintrag(name)
	if !ok {
		t.Fatal(name)
	}
	return oberflaeche.Suche(l, e)
}

type nativeElement struct{ Art, Kennung, Klasse, Beschriftung string }

func aufbau(t *testing.T, l oberflaeche.Lesung, tab *oberflaeche.Tabelle) (bool, []nativeElement, string) {
	t.Helper()
	hint, elements, raw := aufbauFuer(t, l, tab, "buchen")
	if len(elements) == 0 {
		t.Fatal(raw)
	}
	return hint, elements, raw
}

func aufbauFuer(t *testing.T, l oberflaeche.Lesung, tab *oberflaeche.Tabelle, eintrag string) (bool, []nativeElement, string) {
	t.Helper()
	raw := oberflaeche.Aufbau(tab, &l, oberflaeche.Ziel{Eintrag: eintrag, Fenster: "hauptfenster", Vergleich: []string{`DOMAENE\mmuster`}})
	var a struct {
		Hinweisfenster bool
		Elemente       []nativeElement
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		t.Fatal(err, string(raw))
	}
	return a.Hinweisfenster, a.Elemente, string(raw)
}

func ohne(t *testing.T, raw string, words ...string) {
	t.Helper()
	for _, w := range words {
		if strings.Contains(raw, w) {
			t.Error("Text ist hinausgegangen:", w, raw)
		}
	}
}

func mitKennung(t *testing.T, elements []nativeElement, kennung string) nativeElement {
	t.Helper()
	i := slices.IndexFunc(elements, func(e nativeElement) bool { return e.Kennung == kennung })
	if i < 0 {
		t.Fatal("Element fehlt", kennung, elements)
	}
	return elements[i]
}

func TestWindowsUIAWin32(t *testing.T) {
	uiaProbe(t)
	h, _ := fensterStarten(t, "win32")
	other, _ := fensterStarten(t, "delphi")
	tForeground.Call(uintptr(other[0])) // ein fremdes Fenster im Vordergrund ändert nichts
	l := lies(t, h[0])
	if l.Hinweisfenster {
		t.Fatal("Hinweisfenster")
	}
	// Feldwerte gehören zum Abgleich, ein Kennwortfeld wird nie gelesen.
	if werte := strings.Join(l.Vergleich, " "); !strings.Contains(werte, "GEHEIM-FELD") || strings.Contains(werte, "KENNWORT") {
		t.Fatal("Abgleichwerte")
	}
	// Der Titel des gelesenen Fensters gehört immer zum Abgleich, auch ohne den Typ der Wurzel (SEC P1).
	if titel := l.Knoten[0].Name; titel == "" || !slices.Contains(l.Vergleich, titel) {
		t.Fatal("Titel fehlt im Abgleich")
	}
	tab := tabelle(t, `"buchen":{"fenster":"hauptfenster","art":"knopf","kennung":"110","klasse":"Button","beschriftung":"Buchen"},
		"rechnung":{"fenster":"hauptfenster","art":"eingabefeld","kennung":"101","beschriftung":"Rechnung"}`)
	got := suche(t, l, tab, "buchen")
	if len(got) != 1 || got[0].Handle != h[1] || got[0].Rechteck.Rechts <= got[0].Rechteck.Links || got[0].Rechteck.Unten <= got[0].Rechteck.Oben {
		t.Fatal("Knopf", got, h)
	}
	if got := suche(t, l, tab, "rechnung"); len(got) != 1 || got[0].Handle == 0 {
		t.Fatal("Feld", got)
	}
	// Der Kundenname vor einem Knopf ohne eigene Beschriftung findet nichts.
	named := tabelle(t, `"kunde":{"fenster":"hauptfenster","art":"knopf","beschriftung":"`+geheimText+`"},
		"haken":{"fenster":"hauptfenster","art":"kontrollkaestchen","beschriftung":"`+geheimText+`"},
		"wahl":{"fenster":"hauptfenster","art":"optionsfeld","beschriftung":"`+geheimText+`"}`)
	for _, name := range []string{"kunde", "haken", "wahl"} {
		if got := suche(t, l, named, name); len(got) != 0 {
			t.Error("geliehener Name getroffen", name, got)
		}
	}
	_, elements, raw := aufbau(t, l, tab)
	ohne(t, raw, "GEHEIM", "Müller", "MMuster", "10023")
	if e := mitKennung(t, elements, "110"); e != (nativeElement{"knopf", "110", "Button", "Buchen"}) {
		t.Error("Buchen", e)
	}
	if e := mitKennung(t, elements, "101"); e.Art != "eingabefeld" || e.Beschriftung != "Rechnung" {
		t.Error("Feld", e)
	}
	for _, id := range []string{"114", "115", "116"} {
		if e := mitKennung(t, elements, id); e.Beschriftung != oberflaeche.Entfernt {
			t.Error(id, e)
		}
	}
	if !slices.ContainsFunc(elements, func(e nativeElement) bool { return e.Art == "menuepunkt" && e.Beschriftung == "Vorgang" }) {
		t.Error("Menü fehlt", elements)
	}
}

func TestWindowsUIADelphi(t *testing.T) {
	uiaProbe(t)
	h, _ := fensterStarten(t, "delphi")
	l := lies(t, h[0])
	tab := tabelle(t, `"buchen":{"fenster":"hauptfenster","art":"knopf","klasse":"TButton","beschriftung":"Buchen"}`)
	if got := suche(t, l, tab, "buchen"); len(got) != 1 || got[0].Handle != h[1] {
		t.Fatal(got, h)
	}
	_, elements, raw := aufbau(t, l, tab)
	ohne(t, raw, "GEHEIM", strconv.FormatUint(h[1], 10))
	if !slices.Contains(elements, nativeElement{"knopf", oberflaeche.Variabel, "TButton", "Buchen"}) {
		t.Error(elements)
	}
}

func TestWindowsUIAHinweisfenster(t *testing.T) {
	uiaProbe(t)
	h, _ := fensterStarten(t, "popup")
	l := lies(t, h[0])
	if !l.Hinweisfenster {
		t.Fatal("kein Hinweisfenster")
	}
	hint, elements, raw := aufbau(t, l, tabelle(t, ``))
	ohne(t, raw, "Zeppelin", "Buchen")
	if e := mitKennung(t, elements, "2"); !hint || e.Beschriftung != "OK" {
		t.Error(hint, elements)
	}
	if e := mitKennung(t, elements, "3"); e.Beschriftung != oberflaeche.Entfernt {
		t.Error("Wort aus dem gesperrten Fenster", e)
	}
}

func TestWindowsUIAAbgewiesen(t *testing.T) {
	uiaProbe(t)
	h, _ := fensterStarten(t, "win32")
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	own := neueFenster(t, "eigenes Fenster")
	defer tDestroyWindow.Call(own.main)
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	for name, fall := range map[string]struct {
		ctx  context.Context
		hwnd uint64
	}{
		"null":        {context.Background(), 0},
		"Kindfenster": {context.Background(), h[1]},
		"eigenes":     {context.Background(), uint64(own.main)},
		"unbekannt":   {context.Background(), 0x7ffffff0},
		"abgebrochen": {cancelled, h[0]},
	} {
		if l, err := LiesFenster(fall.ctx, fall.hwnd); err == nil {
			t.Error(name, "gelesen", len(l.Knoten))
		}
	}
}

func TestWindowsUIAHaengendesFenster(t *testing.T) {
	uiaProbe(t)
	h, lines := fensterStarten(t, "haengt")
	for lines.Scan() && lines.Text() != "JNPT-HAENGT" {
	}
	time.Sleep(6 * time.Second) // danach gilt das Fenster auch Windows als hängend
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	start := time.Now()
	l, err := LiesFenster(ctx, h[0])
	if d := time.Since(start); d > 6*time.Second {
		t.Fatal("hängt", d)
	}
	if err == nil && l.BaumVollstaendig {
		t.Fatal("hängendes Fenster gilt als gelesen", len(l.Knoten))
	}
}

const winFormsFenster = `$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Windows.Forms
$f = New-Object Windows.Forms.Form; $f.Text = 'Buchungserfassung (Demo)'; $f.Width = 760; $f.Height = 560
function neu($typ, $text, $x, $y, $b) { $c = New-Object "Windows.Forms.$typ"; if ($text) { $c.Text = $text }; $c.Left = $x; $c.Top = $y; $c.Width = $b; $f.Controls.Add($c); $c }
$null = neu 'Label' 'Rechnung' 20 20 150
$t = neu 'TextBox' 'GEHEIM-FELD' 180 20 150
$null = neu 'Label' 'GEHEIM-Kunde Muster' 20 60 150
$null = neu 'CheckBox' '' 180 60 20
$b = neu 'Button' 'Buchen' 20 100 100; $b.Name = 'btnBuchen'
$l = neu 'ListBox' '' 20 140 300; $l.Height = 60; [void]$l.Items.Add('Müller, Hans')
$null = neu 'Button' 'Akte Müller öffnen' 340 100 200
$g = neu 'DataGridView' '' 20 220 600; $g.Height = 100; $g.AllowUserToAddRows = $false
[void]$g.Columns.Add('kunde', 'Kunde')
$k = New-Object Windows.Forms.DataGridViewButtonColumn; $k.Text = 'Öffnen'; $k.UseColumnTextForButtonValue = $true; [void]$g.Columns.Add($k)
[void]$g.Rows.Add('GEHEIM-ZEILE')
$w = neu 'WebBrowser' '' 20 340 600; $w.Height = 150
$w.DocumentText = '<html><body><button>GEHEIM-Webknopf</button></body></html>'
$f.Add_Shown({ $script:uhr = New-Object Windows.Forms.Timer; $script:uhr.Interval = 1500
  $script:uhr.Add_Tick({ $script:uhr.Stop(); [Console]::Out.WriteLine("JNPT-HWND $($f.Handle)"); [Console]::Out.Flush() }); $script:uhr.Start() })
[void]$f.ShowDialog()
`

func TestWindowsUIAWinForms(t *testing.T) {
	uiaProbe(t)
	l := lies(t, powershellFenster(t, winFormsFenster))
	tab := tabelle(t, `"buchen":{"fenster":"hauptfenster","art":"knopf","beschriftung":"Buchen"},
		"oeffnen":{"fenster":"hauptfenster","art":"knopf","beschriftung":"Öffnen"},
		"feld":{"fenster":"hauptfenster","art":"eingabefeld","kennung":"feld"}`)
	if got := suche(t, l, tab, "buchen"); len(got) != 1 || got[0].Handle == 0 {
		t.Fatal("Knopf", got)
	}
	if got := suche(t, l, tab, "oeffnen"); len(got) != 0 {
		t.Error("Knopf in der Tabellenzeile getroffen", got)
	}
	// Im Webbereich liegt ein Knopf: Wird ein Knopf gesucht, bleibt der Aufbau leer (SEC P2), bei einem Feld nicht.
	if _, elements, raw := aufbauFuer(t, l, tab, "buchen"); len(elements) != 0 {
		t.Error("Knopf im Webbereich", raw)
	}
	_, elements, raw := aufbauFuer(t, l, tab, "feld")
	ohne(t, raw, "GEHEIM", "Müller")
	if !slices.ContainsFunc(elements, func(e nativeElement) bool { return e.Art == "knopf" && e.Beschriftung == "Buchen" }) {
		t.Error(elements)
	}
}

const wpfFenster = `$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName PresentationFramework
[xml]$x = @"
<Window xmlns="http://schemas.microsoft.com/winfx/2006/xaml/presentation" xmlns:x="http://schemas.microsoft.com/winfx/2006/xaml"
 Title="Buchungserfassung (Demo)" Width="500" Height="400"><StackPanel>
<TextBlock Text="GEHEIM-Kunde Muster"/><TextBox Text="GEHEIM-FELD"/>
<TextBlock Text="GEHEIM-Kunde Muster"/><CheckBox/>
<ListBox><ListBoxItem>Müller, Hans</ListBoxItem></ListBox>
<Button x:Name="btnBuchen" Content="Buchen"/><Button x:Name="btnAkte" Content="Akte Müller öffnen"/>
</StackPanel></Window>
"@
$w = [Windows.Markup.XamlReader]::Load((New-Object Xml.XmlNodeReader $x))
$w.Add_ContentRendered({ [Console]::Out.WriteLine("JNPT-HWND $((New-Object Windows.Interop.WindowInteropHelper($w)).Handle)"); [Console]::Out.Flush() })
[void]$w.ShowDialog()
`

func TestWindowsUIAWPF(t *testing.T) {
	uiaProbe(t)
	l := lies(t, powershellFenster(t, wpfFenster))
	tab := tabelle(t, `"buchen":{"fenster":"hauptfenster","art":"knopf","kennung":"btnBuchen","beschriftung":"Buchen"}`)
	if got := suche(t, l, tab, "buchen"); len(got) != 1 || got[0].Rechteck.Rechts <= got[0].Rechteck.Links {
		t.Fatal("Knopf", got)
	}
	_, elements, raw := aufbau(t, l, tab)
	ohne(t, raw, "GEHEIM", "Müller")
	// Die Beschriftung geht nicht hinaus, deshalb zählen ihre Wörter auch für die Kennung ("Akte" in btnAkte, #2163).
	ohne(t, raw, "btnAkte")
	if e := mitKennung(t, elements, oberflaeche.Variabel); e.Art != "knopf" || e.Beschriftung != oberflaeche.Entfernt {
		t.Error(e)
	}
}
