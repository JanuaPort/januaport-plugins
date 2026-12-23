//go:build windows

package dpi

import (
	"sync"
	"syscall"
	"unsafe"
)

// Alle Einsprünge laden lazy und fehlertolerant: GetDpiForWindow gibt es erst ab Windows 10 1607, shcore ab 8.1.
// Eine fehlende Funktion ist nie ein Startfehler und setzt nicht die Störung des Bedienfelds.
// Bewusst syscall statt golang.org/x/sys/windows: Das Bedienfeld darf net nicht erreichen (TestPanelImportWaechter),
// und x/sys/windows zieht net nach. Geladen wird wie in cmd/bedienfeld nur aus System32.
var (
	setContext  = &sysProc{dll: "user32.dll", name: "SetProcessDpiAwarenessContext"}
	setShcore   = &sysProc{dll: "shcore.dll", name: "SetProcessDpiAwareness"}
	setLegacy   = &sysProc{dll: "user32.dll", name: "SetProcessDPIAware"}
	forWindow   = &sysProc{dll: "user32.dll", name: "GetDpiForWindow"}
	forSystem   = &sysProc{dll: "user32.dll", name: "GetDpiForSystem"}
	getStock    = &sysProc{dll: "gdi32.dll", name: "GetStockObject"}
	getObject   = &sysProc{dll: "gdi32.dll", name: "GetObjectW"}
	createFonts = &sysProc{dll: "gdi32.dll", name: "CreateFontIndirectW"}

	loadLibraryEx = syscall.NewLazyDLL("kernel32.dll").NewProc("LoadLibraryExW")
)

// sysProc löst eine Funktion einer System-DLL beim ersten Gebrauch auf; das Ergebnis (auch ein Fehler) bleibt.
type sysProc struct {
	dll, name string
	once      sync.Once
	proc      *syscall.Proc
	err       error
}

func (p *sysProc) Find() error {
	p.once.Do(func() {
		if p.err = loadLibraryEx.Find(); p.err != nil {
			return
		}
		h, _, err := loadLibraryEx.Call(uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr(p.dll))), 0, 0x00000800) // LOAD_LIBRARY_SEARCH_SYSTEM32
		if h == 0 {
			p.err = err
			return
		}
		p.proc, p.err = (&syscall.DLL{Name: p.dll, Handle: syscall.Handle(h)}).FindProc(p.name)
	})
	return p.err
}

// Call reicht an syscall weiter. uintptrescapes hält Zeiger der Aufrufer während des Aufrufs am Ort.
//
//go:uintptrescapes
func (p *sysProc) Call(a ...uintptr) (uintptr, uintptr, error) {
	if err := p.Find(); err != nil {
		return 0, 0, err
	}
	return p.proc.Call(a...)
}

// DeclareAwareness erklärt den Prozess als DPI-aware. Sie muss laufen, bevor das erste Fenster entsteht;
// danach ändert Windows die Awareness nicht mehr. Ein Fehler bricht nie den Start ab.
func DeclareAwareness() Method { return Declare(setContext, setShcore, setLegacy) }

// ForWindow ist die DPI des Fensters; Rückfall ist die DPI des Systems, zuletzt Base.
func ForWindow(hwnd uintptr) int {
	if hwnd != 0 && forWindow.Find() == nil {
		if r, _, _ := forWindow.Call(hwnd); r != 0 {
			return int(r)
		}
	}
	return ForSystem()
}

// ForSystem ist die DPI des Systems (Hauptmonitor bei der Anmeldung), Rückfall Base.
func ForSystem() int {
	if forSystem.Find() == nil {
		if r, _, _ := forSystem.Call(); r != 0 {
			return int(r)
		}
	}
	return Base
}

const defaultGUIFont = 17 // DEFAULT_GUI_FONT

type logFont struct {
	Height, Width, Escapement, Orientation, Weight                     int32
	Italic, Underline, StrikeOut, CharSet, OutPrecision, ClipPrecision byte
	Quality, PitchAndFamily                                            byte
	FaceName                                                           [32]uint16
}

var (
	fontMu sync.Mutex
	fonts  = map[int]uintptr{}
)

// Font ist die Standardschrift der Fenster (die von DEFAULT_GUI_FONT) auf dpi skaliert. Die Schrift gehört dem
// Paket: Sie wird je DPI einmal angelegt und bleibt bis zum Prozessende (es gibt nur eine Handvoll DPI-Stufen).
// Das Ergebnis ist nie 0, wenn das System eine Standardschrift hat; scheitert das Skalieren, bleibt es die
// unskalierte Standardschrift.
func Font(dpi int) uintptr {
	dpi = Normalize(dpi)
	fontMu.Lock()
	defer fontMu.Unlock()
	if f, ok := fonts[dpi]; ok {
		return f
	}
	f := scaledDefaultFont(dpi)
	fonts[dpi] = f
	return f
}

func scaledDefaultFont(dpi int) uintptr {
	if getStock.Find() != nil {
		return 0
	}
	stock, _, _ := getStock.Call(defaultGUIFont)
	if stock == 0 || dpi == Base || getObject.Find() != nil || createFonts.Find() != nil {
		return stock
	}
	var lf logFont
	if n, _, _ := getObject.Call(stock, unsafe.Sizeof(lf), uintptr(unsafe.Pointer(&lf))); n == 0 {
		return stock
	}
	lf.Height = int32(Scale(int(lf.Height), dpi))
	lf.Width = 0 // sonst bliebe die Breite des 96-DPI-Zeichens und die Schrift würde gestaucht
	if f, _, _ := createFonts.Call(uintptr(unsafe.Pointer(&lf))); f != 0 {
		return f
	}
	return stock
}
