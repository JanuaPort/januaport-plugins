package platform

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// Skript-Kinder starten mit einem gefilterten Token (#1780): LOCAL (S-1-2-0) kann nur noch verweigern, alle
// Privilegien außer SeChangeNotify fehlen. Keine einschränkenden SIDs und unveränderte Integrität, sonst bräche die
// Fenstersteuerung. Enkel erben das Token.

// CreateRestrictedToken fehlt in x/sys/windows.
var procCreateRestrictedToken = windows.NewLazySystemDLL("advapi32.dll").NewProc("CreateRestrictedToken")

const disableMaxPrivilege = 0x1

// newChildToken ist die Naht der Windows-Tests (Kontrolle ohne Filter, Fehlerfall); Spawn kennt keinen anderen Weg.
var newChildToken = childToken

func childToken() (windows.Token, error) {
	own, err := processToken()
	if err != nil {
		return 0, err
	}
	defer own.Close()
	local, err := windows.CreateWellKnownSid(windows.WinLocalSid)
	if err != nil {
		return 0, winError("CreateWellKnownSid", err)
	}
	return restrictedToken(own, disableMaxPrivilege, local)
}

// processToken öffnet das eigene Token mit den Rechten, die CreateProcessAsUser am abgeleiteten Token braucht.
func processToken() (windows.Token, error) {
	var token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_DUPLICATE|windows.TOKEN_QUERY|windows.TOKEN_ASSIGN_PRIMARY, &token); err != nil {
		return 0, winError("OpenProcessToken", err)
	}
	return token, nil
}

// restrictedToken leitet aus src ein primäres Token ab, in dem die Gruppen deny nur noch verweigern können. Eine
// Gruppe, die src nicht trägt, ist kein Fehler.
func restrictedToken(src windows.Token, flags uint32, deny ...*windows.SID) (windows.Token, error) {
	disable := make([]windows.SIDAndAttributes, len(deny))
	for i, sid := range deny {
		disable[i] = windows.SIDAndAttributes{Sid: sid}
	}
	var first *windows.SIDAndAttributes
	if len(disable) > 0 {
		first = &disable[0]
	}
	var out windows.Token
	r, _, err := procCreateRestrictedToken.Call(uintptr(src), uintptr(flags),
		uintptr(len(disable)), uintptr(unsafe.Pointer(first)),
		0, 0, // keine Privilegienliste
		0, 0, // keine einschränkenden SIDs
		uintptr(unsafe.Pointer(&out)))
	if r == 0 {
		return 0, winError("CreateRestrictedToken", err)
	}
	return out, nil
}
