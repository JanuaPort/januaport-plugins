// Wegwerf-Sonde zu JanuaPort/januaport#1919 D1: liest den Fensteraufbau eines Testfensters aus Go,
// einmal über UI Automation (COM ohne CGO) und einmal nur über Win32. Kein Produktcode.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type obj = unsafe.Pointer

var beginn time.Time
var filtern bool

// Filterregel der Sonde: Beschriftung nur bei Bedienelementen, Listen und Tabellen ohne Inhalt, Text nie.
var mitName = map[int32]bool{50000: true, 50002: true, 50011: true, 50013: true, 50019: true}
var ohneInhalt = map[int32]bool{50008: true, 50023: true, 50028: true, 50030: true, 50036: true, 50037: true}

type knoten struct {
	Tiefe  int    `json:"t"`
	Art    int32  `json:"art,omitempty"`
	ID     string `json:"id,omitempty"`
	Klasse string `json:"kl,omitempty"`
	Echt   string `json:"echt,omitempty"`
	Name   string `json:"name,omitempty"`
	FW     string `json:"fw,omitempty"`
}

var (
	u32      = windows.NewLazySystemDLL("user32.dll")
	ole      = windows.NewLazySystemDLL("ole32.dll")
	oleaut   = windows.NewLazySystemDLL("oleaut32.dll")
	freeStr  = oleaut.NewProc("SysFreeString")
	coCreate = ole.NewProc("CoCreateInstance")
	coInit   = ole.NewProc("CoInitializeEx")
)

func call(o obj, idx int, a ...uintptr) uintptr {
	vt := *(*unsafe.Pointer)(o)
	fn := *(*uintptr)(unsafe.Add(vt, idx*8))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{uintptr(o)}, a...)...)
	return r
}
func bad(hr uintptr) bool { return int32(hr) < 0 }
func release(o obj) {
	if o != nil {
		call(o, 2)
	}
}
func bstr(o obj, idx int) string {
	var p *uint16
	if bad(call(o, idx, uintptr(unsafe.Pointer(&p)))) || p == nil {
		return ""
	}
	s := windows.UTF16PtrToString(p)
	freeStr.Call(uintptr(unsafe.Pointer(p)))
	return s
}
func must(what string, hr uintptr) {
	if bad(hr) {
		fmt.Printf("FEHLER %s hr=0x%08x nach %d ms\n", what, uint32(hr), time.Since(beginn).Milliseconds())
		os.Exit(3)
	}
}

func uia(hwnd uintptr, roh bool, grenze int, frist uint32) (out []knoten) {
	runtime.LockOSThread()
	coInit.Call(0, 0) // MTA, wie Microsoft es für UIA-Klienten ohne eigenes Fenster empfiehlt
	clsid, _ := windows.GUIDFromString("{e22ad333-b25f-460c-83d0-0581107395c9}") // CUIAutomation8
	iid, _ := windows.GUIDFromString("{34723aff-0c9d-49d0-9896-7ab52df8cd8a}")   // IUIAutomation2
	var a obj
	hr, _, _ := coCreate.Call(uintptr(unsafe.Pointer(&clsid)), 0, 1, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&a)))
	must("CoCreateInstance", hr)
	defer release(a)
	if frist > 0 {
		must("ConnectionTimeout", call(a, 61, uintptr(frist)))
		must("TransactionTimeout", call(a, 63, uintptr(frist)))
		var ist uint32
		call(a, 62, uintptr(unsafe.Pointer(&ist)))
		fmt.Println("transaction_timeout_ms", ist)
	}
	var el, w obj
	must("ElementFromHandle", call(a, 6, hwnd, uintptr(unsafe.Pointer(&el))))
	idx := 14
	if roh {
		idx = 16
	}
	must("Walker", call(a, idx, uintptr(unsafe.Pointer(&w))))
	defer release(w)
	var geh func(e obj, t int)
	geh = func(e obj, t int) {
		if len(out) >= grenze || t > 32 {
			return
		}
		k := knoten{Tiefe: t}
		call(e, 21, uintptr(unsafe.Pointer(&k.Art)))
		if filtern && k.Art == 50020 {
			return
		}
		if !filtern || mitName[k.Art] {
			k.Name = bstr(e, 23)
		}
		k.ID, k.Klasse, k.FW = bstr(e, 29), bstr(e, 30), bstr(e, 40)
		if filtern {
			var h uintptr
			call(e, 36, uintptr(unsafe.Pointer(&h)))
			if k.ID != "" && k.ID == strconv.Itoa(int(int32(h))) {
				k.ID = "" // Kennung ist nur das Fensterhandle und wechselt bei jedem Start
			}
		}
		out = append(out, k)
		if filtern && ohneInhalt[k.Art] {
			return
		}
		var c obj
		if bad(call(w, 4, uintptr(e), uintptr(unsafe.Pointer(&c)))) {
			return
		}
		for c != nil {
			geh(c, t+1)
			var n obj
			hr := call(w, 6, uintptr(c), uintptr(unsafe.Pointer(&n)))
			release(c)
			if bad(hr) {
				return
			}
			c = n
		}
	}
	geh(el, 0)
	release(el)
	return
}

func text(proc string, h uintptr) string {
	b := make([]uint16, 256)
	u32.NewProc(proc).Call(h, uintptr(unsafe.Pointer(&b[0])), 256)
	return windows.UTF16ToString(b)
}

func win32(hwnd uintptr) (out []knoten) {
	add := func(h uintptr, t int) {
		b := make([]uint16, 256)
		u32.NewProc("RealGetWindowClassW").Call(h, uintptr(unsafe.Pointer(&b[0])), 256)
		id, _, _ := u32.NewProc("GetDlgCtrlID").Call(h)
		out = append(out, knoten{Tiefe: t, ID: strconv.Itoa(int(int32(id))), Klasse: text("GetClassNameW", h), Echt: windows.UTF16ToString(b), Name: text("GetWindowTextW", h)})
	}
	add(hwnd, 0)
	cb := syscall.NewCallback(func(h, _ uintptr) uintptr { add(h, 1); return 1 })
	u32.NewProc("EnumChildWindows").Call(hwnd, cb, 0)
	var menue func(m uintptr, t int)
	menue = func(m uintptr, t int) {
		n, _, _ := u32.NewProc("GetMenuItemCount").Call(m)
		for i := 0; i < int(int32(n)); i++ {
			b := make([]uint16, 256)
			u32.NewProc("GetMenuStringW").Call(m, uintptr(i), uintptr(unsafe.Pointer(&b[0])), 256, 0x400)
			id, _, _ := u32.NewProc("GetMenuItemID").Call(m, uintptr(i))
			out = append(out, knoten{Tiefe: t, ID: strconv.Itoa(int(int32(id))), Klasse: "MENUE", Name: windows.UTF16ToString(b)})
			if s, _, _ := u32.NewProc("GetSubMenu").Call(m, uintptr(i)); s != 0 {
				menue(s, t+1)
			}
		}
	}
	if m, _, _ := u32.NewProc("GetMenu").Call(hwnd); m != 0 {
		menue(m, 1)
	}
	return
}

// Aufruf: uia-d1 <titel> <uia|uia-roh|win32> [frist_ms]
func main() {
	t, _ := windows.UTF16PtrFromString(os.Args[1])
	var h uintptr
	for i := 0; i < 150 && h == 0; i++ {
		h, _, _ = u32.NewProc("FindWindowW").Call(0, uintptr(unsafe.Pointer(t)))
		if h == 0 {
			time.Sleep(200 * time.Millisecond)
		}
	}
	if h == 0 {
		fmt.Println("FEHLER fenster_fehlt")
		os.Exit(2)
	}
	time.Sleep(time.Second)
	var frist uint64
	if len(os.Args) > 3 {
		frist, _ = strconv.ParseUint(os.Args[3], 10, 32)
	}
	filtern = os.Args[2] == "filter"
	start := time.Now()
	beginn = start
	var ks []knoten
	if os.Args[2] == "win32" {
		ks = win32(h)
	} else {
		ks = uia(h, os.Args[2] == "uia-roh", 2000, uint32(frist))
	}
	fmt.Printf("## %s %s: %d Knoten in %d ms\n", os.Args[1], os.Args[2], len(ks), time.Since(start).Milliseconds())
	for i, k := range ks {
		if i == 60 {
			fmt.Println("...")
			break
		}
		b, _ := json.Marshal(k)
		fmt.Println(string(b))
	}
}
