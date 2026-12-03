package fensterio

// istVordergrund: Das Fenster dieser App ist im Vordergrund, wenn GetForegroundWindow genau sein Top-Level-Fenster
// meldet. Ein Handle 0 (kein Fenster) ist nie der Vordergrund, auch wenn Windows 0 meldet.
func istVordergrund(hwnd uintptr, foreground func() uintptr) bool {
	return hwnd != 0 && foreground() == hwnd
}

// istAktivierung liest WM_ACTIVATE: Im Low-Word von wParam steht der Zustand; WA_INACTIVE (0) ist keine Aktivierung,
// WA_ACTIVE (1) und WA_CLICKACTIVE (2) sind eine.
func istAktivierung(wParam uintptr) bool { return wParam&0xffff != 0 }
