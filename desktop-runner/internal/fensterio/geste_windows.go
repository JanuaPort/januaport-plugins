//go:build windows

package fensterio

import "golang.org/x/sys/windows"

var procGetForegroundWindow = windows.NewLazySystemDLL("user32.dll").NewProc("GetForegroundWindow")

// foregroundWindow ist das Fenster im Vordergrund (0: keines).
func foregroundWindow() uintptr {
	h, _, _ := procGetForegroundWindow.Call()
	return h
}
