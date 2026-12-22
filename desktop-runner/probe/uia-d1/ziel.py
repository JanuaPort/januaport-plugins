"""Testfenster zur Sonde #1919 D1. Aufruf: ziel.py <std|ableitung|selbst|haengt|tk>. Nur Testdaten."""
import ctypes as C
import sys
import time
from ctypes import wintypes as w

art = sys.argv[1]
TITEL = "D1-" + art

if art == "tk":
    import tkinter as tk
    r = tk.Tk(); r.title(TITEL); r.geometry("500x200")
    tk.Label(r, text="Rechnungsnummer").pack()
    e = tk.Entry(r); e.insert(0, "GEHEIM-FELD"); e.pack()
    tk.Button(r, text="Buchen").pack()
    r.mainloop(); sys.exit()

u = C.WinDLL("user32", use_last_error=True); g = C.WinDLL("gdi32")
k = C.WinDLL("kernel32"); k.GetModuleHandleW.restype = w.HMODULE
LR = C.c_ssize_t
PROC = C.WINFUNCTYPE(LR, w.HWND, w.UINT, w.WPARAM, w.LPARAM)
u.DefWindowProcW.argtypes = (w.HWND, w.UINT, w.WPARAM, w.LPARAM); u.DefWindowProcW.restype = LR
u.CreateWindowExW.argtypes = (w.DWORD, w.LPCWSTR, w.LPCWSTR, w.DWORD, C.c_int, C.c_int, C.c_int, C.c_int,
                              w.HWND, w.HMENU, w.HINSTANCE, w.LPVOID)
u.CreateWindowExW.restype = w.HWND
u.SendMessageW.argtypes = (w.HWND, w.UINT, w.WPARAM, C.c_void_p); u.SendMessageW.restype = LR
u.CreateMenu.restype = w.HMENU; u.CreatePopupMenu.restype = w.HMENU
u.AppendMenuW.argtypes = (w.HMENU, w.UINT, C.c_size_t, w.LPCWSTR)
u.SetMenu.argtypes = (w.HWND, w.HMENU)
g.TextOutW.argtypes = (w.HDC, C.c_int, C.c_int, w.LPCWSTR, C.c_int)


class WC(C.Structure):
    _fields_ = [("style", w.UINT), ("proc", C.c_void_p), ("a", C.c_int), ("b", C.c_int), ("inst", w.HINSTANCE),
                ("icon", w.HANDLE), ("cur", w.HANDLE), ("bg", w.HANDLE), ("menu", w.LPCWSTR), ("name", w.LPCWSTR)]


class PS(C.Structure):
    _fields_ = [("hdc", w.HDC), ("rest", C.c_byte * 100)]


u.GetClassInfoW.argtypes = (w.HINSTANCE, w.LPCWSTR, C.POINTER(WC))
u.BeginPaint.argtypes = (w.HWND, C.POINTER(PS)); u.BeginPaint.restype = w.HDC
u.EndPaint.argtypes = (w.HWND, C.POINTER(PS))
inst = k.GetModuleHandleW(None)


@PROC
def haupt(h, m, wp, lp):
    if m == 0x0F and art == "selbst":
        p = PS(); dc = u.BeginPaint(h, C.byref(p))
        g.TextOutW(dc, 20, 20, "Rechnungsnummer", 15); g.TextOutW(dc, 220, 60, "[ Buchen ]", 10)
        u.EndPaint(h, C.byref(p)); return 0
    return u.DefWindowProcW(h, m, wp, lp)


def klasse(name, proc):
    c = WC(proc=C.cast(proc, C.c_void_p), inst=inst, name=name, bg=6)
    assert u.RegisterClassW(C.byref(c))


klasse("D1Haupt", haupt)
namen = {"EDIT": "EDIT", "BUTTON": "BUTTON", "STATIC": "STATIC", "LISTBOX": "LISTBOX"}
if art in ("ableitung", "vcl"):  # so benennen Delphi und VB6 ihre abgeleiteten Standardklassen
    namen = {"EDIT": "TEdit", "BUTTON": "ThunderRT6CommandButton", "STATIC": "TStaticText", "LISTBOX": "TListBox"}
    for alt, neu in namen.items():
        c = WC(); assert u.GetClassInfoW(None, alt, C.byref(c))
        c.name = neu; c.inst = inst; c.style &= ~0x4000
        assert u.RegisterClassW(C.byref(c))

f = u.CreateWindowExW(0, "D1Haupt", TITEL, 0x10CF0000, 50, 50, 700, 420, None, None, inst, None)


u.SetWindowLongPtrW.argtypes = (w.HWND, C.c_int, C.c_ssize_t)


def kind(kl, text, stil, x, y, b, h, ident):
    if art == "vcl":  # Beschriftung ohne eigenes Fenster (TLabel, VB6-Label), Kennung = Fensterhandle
        if kl == "STATIC":
            return None
        neu = u.CreateWindowExW(0, namen[kl], text, 0x50000000 | stil, x, y, b, h, f, None, inst, None)
        u.SetWindowLongPtrW(neu, -12, neu)
        return neu
    return u.CreateWindowExW(0, namen.get(kl, kl), text, 0x50000000 | stil, x, y, b, h, f, ident, inst, None)


if art != "selbst":
    kind("STATIC", "Rechnungsnummer", 0, 20, 20, 150, 20, 200)
    kind("EDIT", "GEHEIM-FELD", 0x800000, 180, 20, 150, 24, 101)
    getippt = kind("EDIT", "", 0x800000, 350, 20, 150, 24, 103)
    for z in "GEHEIM-GETIPPT":
        u.SendMessageW(getippt, 0x102, ord(z), None)
    kind("STATIC", "GEHEIM-Kunde Muster", 0, 20, 60, 200, 20, 201)
    kind("EDIT", "GEHEIM-OHNE-FELDNAME", 0x800000, 400, 200, 150, 24, 102)
    kind("BUTTON", "Buchen", 0, 180, 100, 100, 30, 110)
    kind("BUTTON", "Speichern", 0x0B, 300, 100, 100, 30, 111)  # BS_OWNERDRAW
    lb = kind("LISTBOX", "", 0x800000, 20, 150, 300, 100, 120)
    for z in ("GEHEIM-ZEILE 1", "GEHEIM-ZEILE 2"):
        u.SendMessageW(lb, 0x180, 0, C.cast(C.c_wchar_p(z), C.c_void_p))
    m, sub = u.CreateMenu(), u.CreatePopupMenu()
    u.AppendMenuW(sub, 0, 301, "Storno"); u.AppendMenuW(m, 0x10, sub, "Vorgang"); u.SetMenu(f, m)

if art == "haengt":
    msg = w.MSG(); ende = time.time() + 2
    while time.time() < ende:
        while u.PeekMessageW(C.byref(msg), None, 0, 0, 1):
            u.DispatchMessageW(C.byref(msg))
        time.sleep(0.01)
    time.sleep(120)
msg = w.MSG()
while u.GetMessageW(C.byref(msg), None, 0, 0) > 0:
    u.TranslateMessage(C.byref(msg)); u.DispatchMessageW(C.byref(msg))
