package platform

import (
	"context"
	"errors"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/oberflaeche"
	"golang.org/x/sys/windows"
)

// jnpt.element (#1919 D1, SEC L3): UI Automation liest genau das übergebene Fenster. COM ohne CGO, je Lesevorgang
// ein eigener OS-Thread im MTA, Verbindungs- und Transaktionsfrist 2 s. Hier wird nichts gefiltert und nichts
// gemeldet; die Lesung geht allein an internal/oberflaeche. Fehler sind fest und ohne Fensterinhalt.

const (
	uiaFristMS = 2000                    // Verbindungs- und Transaktionsfrist
	uiaBudget  = 4500 * time.Millisecond // je Lesen; der Läufer wartet höchstens 5 s
	uiaKnoten  = 5000
	uiaTiefe   = 64
	uiaText    = 16 << 10 // längster Text je Eigenschaft in UTF-16-Zeichen
)

// Vtable-Positionen (samt IUnknown 0 bis 2) aus UIAutomationClient.h, Windows SDK 10.0.28000.
const (
	comQueryInterface = 0
	comAddRef         = 1
	comRelease        = 2
	// IUIAutomation2
	idxElementFromHandle     = 6
	idxControlViewWalker     = 14
	idxPutConnectionTimeout  = 61
	idxPutTransactionTimeout = 63
	// IUIAutomationTreeWalker
	idxFirstChild  = 4
	idxNextSibling = 6
	// IUIAutomationElement
	idxCurrentPattern  = 16
	idxControlType     = 21
	idxName            = 23
	idxAutomationID    = 29
	idxClassName       = 30
	idxIsPassword      = 35
	idxWindowHandle    = 36
	idxFrameworkID     = 40
	idxBoundingRect    = 43
	idxValue           = 4 // IUIAutomationValuePattern::get_CurrentValue
	uiaValuePatternID  = 10002
	ctSpinner          = 50016
	ctCustom           = 50025
	gaRoot             = 2
	gwEnabledPopup     = 6
	clsctxInprocServer = 1
)

var (
	clsidUIAutomation8  = windows.GUID{Data1: 0xe22ad333, Data2: 0xb25f, Data3: 0x460c, Data4: [8]byte{0x83, 0xd0, 0x05, 0x81, 0x10, 0x73, 0x95, 0xc9}}
	iidUIAutomation2    = windows.GUID{Data1: 0x34723aff, Data2: 0x0c9d, Data3: 0x49d0, Data4: [8]byte{0x98, 0x96, 0x7a, 0xb5, 0x2d, 0xf8, 0xcd, 0x8a}}
	iidUIAValuePattern  = windows.GUID{Data1: 0xa94cd8b1, Data2: 0x0844, Data3: 0x4cd6, Data4: [8]byte{0x9d, 0x2d, 0x64, 0x05, 0x37, 0xab, 0x39, 0xe9}}
	errFenster          = errors.New("fenster_nicht_lesbar")
	uiaUser             = windows.NewLazySystemDLL("user32.dll")
	uiaOle              = windows.NewLazySystemDLL("ole32.dll")
	uiaOleAut           = windows.NewLazySystemDLL("oleaut32.dll")
	uiaIsWindow         = uiaUser.NewProc("IsWindow")
	uiaVisible          = uiaUser.NewProc("IsWindowVisible")
	uiaEnabled          = uiaUser.NewProc("IsWindowEnabled")
	uiaAncestor         = uiaUser.NewProc("GetAncestor")
	uiaGetWindow        = uiaUser.NewProc("GetWindow")
	uiaWindowText       = uiaUser.NewProc("GetWindowTextW")
	uiaDPI              = uiaUser.NewProc("SetThreadDpiAwarenessContext")
	uiaCoCreate         = uiaOle.NewProc("CoCreateInstance")
	uiaSysStringLen     = uiaOleAut.NewProc("SysStringLen")
	uiaSysFreeString    = uiaOleAut.NewProc("SysFreeString")
	eigeneProgrammNamen = []string{"desktop-runner.exe", "jnpt-bedienfeld.exe"}
)

type uiaObj = unsafe.Pointer

// uiaCall ruft die Methode idx der Vtable. uintptrescapes hält Ausgabezeiger während des Aufrufs am Ort.
//
//go:uintptrescapes
func uiaCall(o uiaObj, idx int, args ...uintptr) bool {
	vt := *(*unsafe.Pointer)(o)
	fn := *(*uintptr)(unsafe.Add(vt, idx*int(unsafe.Sizeof(uintptr(0)))))
	hr, _, _ := syscall.SyscallN(fn, append([]uintptr{uintptr(o)}, args...)...)
	return int32(hr) >= 0
}

func uiaFrei(o uiaObj) {
	if o != nil {
		vt := *(*unsafe.Pointer)(o)
		syscall.SyscallN(*(*uintptr)(unsafe.Add(vt, comRelease*int(unsafe.Sizeof(uintptr(0))))), uintptr(o))
	}
}

// LiesFenster liest das Hauptfenster hwnd, nie ein anderes; steht ein Hinweisfenster davor, dieses. Ein
// unvollständig gelesenes Fenster wird als solches gemeldet, ein unzulässiges ist ein Fehler.
func LiesFenster(ctx context.Context, hwnd uint64) (oberflaeche.Lesung, error) {
	type antwort struct {
		l   oberflaeche.Lesung
		err error
	}
	fertig := make(chan antwort, 1)
	go func() {
		// Der Thread bleibt gesperrt und endet mit der Goroutine: COM und DPI-Kontext wandern nirgends mit.
		runtime.LockOSThread()
		l, err := liesAufThread(ctx, uintptr(hwnd))
		fertig <- antwort{l, err}
	}()
	select {
	case a := <-fertig:
		return a.l, a.err
	case <-ctx.Done():
		return oberflaeche.Lesung{}, ctx.Err()
	}
}

func liesAufThread(ctx context.Context, h uintptr) (oberflaeche.Lesung, error) {
	var leer oberflaeche.Lesung
	if ctx.Err() != nil {
		return leer, ctx.Err()
	}
	if uiaDPI.Find() == nil {
		uiaDPI.Call(^uintptr(3)) // PER_MONITOR_AWARE_V2: Rechtecke in physischen Pixeln
	}
	if !fensterZulaessig(h) {
		return leer, errFenster
	}
	ziel, besitzer := h, uintptr(0)
	if an, _, _ := uiaEnabled.Call(h); an == 0 {
		popup, _, _ := uiaGetWindow.Call(h, gwEnabledPopup)
		if popup != 0 && popup != h {
			if !fensterZulaessig(popup) {
				return leer, errFenster
			}
			ziel, besitzer = popup, h
		}
	}
	if err := windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED); err != nil && !errors.Is(err, syscall.Errno(windows.S_FALSE)) {
		return leer, errFenster
	}
	defer windows.CoUninitialize()
	r, err := neuerLeser(ctx)
	if err != nil {
		return leer, err
	}
	defer r.schliessen()
	if !r.lies(ziel) {
		return leer, errFenster
	}
	r.l.Hinweisfenster = besitzer != 0
	if besitzer != 0 && !r.vergleiche(besitzer) {
		r.l.VergleichVollstaendig = false
	}
	return r.l, nil
}

// fensterZulaessig (SEC L3): ein sichtbares Hauptfenster derselben Sitzung, nie ein eigenes Programm. Lässt sich
// der Prozess nicht prüfen, wird nicht gelesen.
func fensterZulaessig(h uintptr) bool {
	if ok, _, _ := uiaIsWindow.Call(h); ok == 0 {
		return false
	}
	if ok, _, _ := uiaVisible.Call(h); ok == 0 {
		return false
	}
	if root, _, _ := uiaAncestor.Call(h, gaRoot); root != h {
		return false
	}
	var pid uint32
	if _, err := windows.GetWindowThreadProcessId(windows.HWND(h), &pid); err != nil || pid == 0 || pid == windows.GetCurrentProcessId() {
		return false
	}
	var sitzung, eigene uint32
	if windows.ProcessIdToSessionId(pid, &sitzung) != nil || windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &eigene) != nil || sitzung != eigene {
		return false
	}
	p, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(p)
	buf := make([]uint16, 32<<10)
	n := uint32(len(buf))
	if windows.QueryFullProcessImageName(p, 0, &buf[0], &n) != nil {
		return false
	}
	name := filepath.Base(windows.UTF16ToString(buf[:n]))
	for _, eigen := range eigeneProgrammNamen {
		if strings.EqualFold(name, eigen) {
			return false
		}
	}
	return true
}

func fensterText(h uintptr) string {
	buf := make([]uint16, 512)
	uiaWindowText.Call(h, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return windows.UTF16ToString(buf)
}

// leser geht den Steuerelementbaum eines Fensters ab.
type leser struct {
	ctx              context.Context
	ende             time.Time
	automation, gang uiaObj
	knoten           int
	l                oberflaeche.Lesung
	spaeter          []offen // Datenbehälter, deren Inhalt erst nach dem Baum gelesen wird
}

type offen struct {
	el    uiaObj
	index int
}

func neuerLeser(ctx context.Context) (*leser, error) {
	r := &leser{ctx: ctx, ende: time.Now().Add(uiaBudget)}
	hr, _, _ := uiaCoCreate.Call(uintptr(unsafe.Pointer(&clsidUIAutomation8)), 0, clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidUIAutomation2)), uintptr(unsafe.Pointer(&r.automation)))
	if int32(hr) < 0 || r.automation == nil {
		return nil, errFenster
	}
	if !uiaCall(r.automation, idxPutConnectionTimeout, uiaFristMS) || !uiaCall(r.automation, idxPutTransactionTimeout, uiaFristMS) ||
		!uiaCall(r.automation, idxControlViewWalker, uintptr(unsafe.Pointer(&r.gang))) || r.gang == nil {
		r.schliessen()
		return nil, errFenster
	}
	return r, nil
}

func (r *leser) schliessen() {
	for _, o := range r.spaeter {
		uiaFrei(o.el)
	}
	r.spaeter = nil
	uiaFrei(r.gang)
	uiaFrei(r.automation)
}

func (r *leser) weiter() bool {
	return r.ctx.Err() == nil && time.Now().Before(r.ende) && r.knoten < uiaKnoten
}

func (r *leser) wurzel(h uintptr) (uiaObj, bool) {
	var el uiaObj
	ok := r.weiter() && uiaCall(r.automation, idxElementFromHandle, h, uintptr(unsafe.Pointer(&el)))
	return el, ok && el != nil
}

// lies füllt die Lesung: erst den Baum ohne den Inhalt von Datenbehältern (er trägt Suche und Ausgabe), dann die
// Daten, die nur dem Abgleich dienen. Ein abgebrochener zweiter Teil lässt den Baum vollständig.
func (r *leser) lies(h uintptr) bool {
	el, ok := r.wurzel(h)
	if !ok {
		return false
	}
	defer uiaFrei(el)
	r.l.VergleichVollstaendig = true
	root, ok := r.element(el, -1, false)
	if !ok {
		return false
	}
	r.l.Knoten = []oberflaeche.Knoten{root}
	r.l.Vergleich = append(r.l.Vergleich, fensterText(h)) // der Titel zählt bei jedem Typ der Wurzel (SEC P1)
	r.l.BaumVollstaendig = r.ab(el, 0, 1, false, true)
	for _, o := range r.spaeter {
		if !r.l.BaumVollstaendig || !r.ab(o.el, o.index, 1, true, false) {
			r.l.VergleichVollstaendig = false
			break
		}
	}
	r.l.VergleichVollstaendig = r.l.VergleichVollstaendig && r.l.BaumVollstaendig
	return true
}

// vergleiche sammelt aus dem gesperrten Hauptfenster nur Vergleichstext, keine Knoten.
func (r *leser) vergleiche(h uintptr) bool {
	el, ok := r.wurzel(h)
	if !ok {
		return false
	}
	defer uiaFrei(el)
	r.l.Vergleich = append(r.l.Vergleich, fensterText(h))
	return r.ab(el, -1, 1, false, false)
}

// ab liest die Kinder von el. eltern ist dessen Index in der Lesung, -1 heißt: nur Vergleichstext sammeln.
// aufschieben merkt Datenbehälter vor, statt hinabzusteigen. false: nicht alles gelesen.
func (r *leser) ab(el uiaObj, eltern, tiefe int, inDaten, aufschieben bool) bool {
	var c uiaObj
	if !r.weiter() || !uiaCall(r.gang, idxFirstChild, uintptr(el), uintptr(unsafe.Pointer(&c))) {
		return false
	}
	for c != nil {
		if !r.weiter() || tiefe >= uiaTiefe || !r.kind(c, eltern, tiefe, inDaten, aufschieben) {
			uiaFrei(c)
			return false
		}
		var next uiaObj
		ok := uiaCall(r.gang, idxNextSibling, uintptr(c), uintptr(unsafe.Pointer(&next)))
		uiaFrei(c)
		if !ok {
			return false
		}
		c = next
	}
	return true
}

func (r *leser) kind(c uiaObj, eltern, tiefe int, inDaten, aufschieben bool) bool {
	k, ok := r.element(c, eltern, inDaten)
	if !ok {
		return false
	}
	index := -1
	if eltern >= 0 {
		r.l.Knoten = append(r.l.Knoten, k)
		index = len(r.l.Knoten) - 1
	} else if oberflaeche.NameZaehltZumAbgleich(k, inDaten) {
		r.l.Vergleich = append(r.l.Vergleich, k.Name)
	}
	daten := oberflaeche.IstDatenbehaelter(k)
	if daten && aufschieben {
		uiaCall(c, comAddRef)
		r.spaeter = append(r.spaeter, offen{c, index})
		return true
	}
	return r.ab(c, index, tiefe+1, inDaten || daten, aufschieben)
}

// element liest die Eigenschaften eines Elements. Feldwerte gehen nur in den Abgleich, Kennwörter nirgendhin.
func (r *leser) element(el uiaObj, eltern int, inDaten bool) (oberflaeche.Knoten, bool) {
	r.knoten++
	k := oberflaeche.Knoten{Eltern: eltern}
	var ct int32
	if !uiaCall(el, idxControlType, uintptr(unsafe.Pointer(&ct))) {
		return k, false
	}
	k.Typ = oberflaeche.TypAusUIA(ct)
	var handle uintptr
	var rect struct{ l, t, r, b int32 }
	var ok1, ok2, ok3, ok4 bool
	k.Name, ok1 = r.eigenschaft(el, idxName)
	k.Kennung, ok2 = r.eigenschaft(el, idxAutomationID)
	k.Klasse, ok3 = r.eigenschaft(el, idxClassName)
	k.Framework, ok4 = r.eigenschaft(el, idxFrameworkID)
	if !ok1 || !ok2 || !ok3 || !ok4 || !uiaCall(el, idxWindowHandle, uintptr(unsafe.Pointer(&handle))) ||
		!uiaCall(el, idxBoundingRect, uintptr(unsafe.Pointer(&rect))) {
		return k, false
	}
	k.Handle = uint64(handle)
	k.Rechteck = oberflaeche.Rechteck{Links: rect.l, Oben: rect.t, Rechts: rect.r, Unten: rect.b}
	switch k.Typ {
	case oberflaeche.TypKnopf, oberflaeche.TypMenuepunkt, oberflaeche.TypKontrollkaestchen, oberflaeche.TypOptionsfeld,
		oberflaeche.TypRegisterkarte:
		// Der eigene Fenstertext entlarvt einen vom Text davor geliehenen Namen (SEC L2). Nie bei Feldern:
		// Dort liefert Windows den Anfangsinhalt.
		if handle != 0 {
			k.Fenstertext, k.HatFenstertext = fensterText(handle), true
		}
	}
	switch {
	case inDaten, k.Typ == oberflaeche.TypEingabefeld, k.Typ == oberflaeche.TypAuswahlfeld, k.Typ == oberflaeche.TypDokument,
		k.Typ == oberflaeche.TypEintrag, ct == ctSpinner, ct == ctCustom:
		r.wert(el, k)
	}
	return k, true
}

// eigenschaft liest einen BSTR-Zugriff; ein zu langer Text macht den Abgleich unvollständig.
func (r *leser) eigenschaft(el uiaObj, idx int) (string, bool) {
	var p *uint16
	if !uiaCall(el, idx, uintptr(unsafe.Pointer(&p))) {
		return "", false
	}
	return r.bstr(p), true
}

func (r *leser) bstr(p *uint16) string {
	if p == nil {
		return ""
	}
	defer uiaSysFreeString.Call(uintptr(unsafe.Pointer(p)))
	n, _, _ := uiaSysStringLen.Call(uintptr(unsafe.Pointer(p)))
	if n > uiaText {
		n, r.l.VergleichVollstaendig = uiaText, false
	}
	return windows.UTF16ToString(unsafe.Slice(p, n))
}

// wert sammelt den Feldwert. Was sich nicht lesen lässt, macht den Abgleich unvollständig.
func (r *leser) wert(el uiaObj, k oberflaeche.Knoten) {
	var geheim int32
	if !uiaCall(el, idxIsPassword, uintptr(unsafe.Pointer(&geheim))) {
		r.l.VergleichVollstaendig = false
		return
	}
	if geheim != 0 {
		return // Kennwortfelder werden nie gelesen
	}
	var unk, muster uiaObj
	if !uiaCall(el, idxCurrentPattern, uiaValuePatternID, uintptr(unsafe.Pointer(&unk))) {
		r.l.VergleichVollstaendig = false
		return
	}
	if unk == nil {
		// Ein Feld oder formatiertes Textfeld ohne Wert lässt sich nicht abgleichen.
		if k.Typ == oberflaeche.TypEingabefeld || (k.Typ == oberflaeche.TypDokument && strings.Contains(strings.ToLower(k.Klasse), "richedit")) {
			r.l.VergleichVollstaendig = false
		}
		return
	}
	defer uiaFrei(unk)
	var p *uint16
	if !uiaCall(unk, comQueryInterface, uintptr(unsafe.Pointer(&iidUIAValuePattern)), uintptr(unsafe.Pointer(&muster))) || muster == nil {
		r.l.VergleichVollstaendig = false
		return
	}
	defer uiaFrei(muster)
	if !uiaCall(muster, idxValue, uintptr(unsafe.Pointer(&p))) {
		r.l.VergleichVollstaendig = false
		return
	}
	if v := r.bstr(p); v != "" {
		r.l.Vergleich = append(r.l.Vergleich, v)
	}
}
