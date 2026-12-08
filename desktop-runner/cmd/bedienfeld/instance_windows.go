//go:build windows

package main

import (
	"syscall"
	"unsafe"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/panel"
)

var createMutex = systemDLL("kernel32.dll").proc("CreateMutexW")

// instanceMutex hält das Handle bis zum Prozessende; das Betriebssystem schließt es dann. Geschlossen wird es nie früher.
var instanceMutex uintptr

// anotherInstance sagt, ob für diesen Benutzer schon ein Bedienfeld läuft (#1653). Der Aufrufer beendet sich dann ohne
// jede Ausgabe: kein Fenster, kein Vordergrund, keine Sprechblase (TestEinzelinstanzBeendetStill). Fehlt die API oder
// scheitert die Anlage, läuft das Bedienfeld weiter (panel.Duplicate).
func anotherInstance() bool {
	duplicate, handle := acquireInstance(panel.InstanceName(currentSID()))
	if !duplicate {
		instanceMutex = handle
	}
	return duplicate
}

func acquireInstance(name string) (duplicate bool, handle uintptr) {
	h, _, err := createMutex.Call(0, 0, uintptr(unsafe.Pointer(wide(name))))
	errno, _ := err.(syscall.Errno)
	return panel.Duplicate(h != 0, uint32(errno)), h
}

// currentSID liest die SID des Benutzers aus dem eigenen Token; bei jedem Fehler leer.
func currentSID() string {
	token, err := syscall.OpenCurrentProcessToken()
	if err != nil {
		return ""
	}
	defer token.Close()
	user, err := token.GetTokenUser()
	if err != nil {
		return ""
	}
	sid, err := user.User.Sid.String()
	if err != nil {
		return ""
	}
	return sid
}
