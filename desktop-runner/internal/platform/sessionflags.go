package platform

import "encoding/binary"

// wtsInfoExLevel1 und wtsSessionStateLock stammen aus WTSINFOEX_LEVEL1 (wtsapi32.h).
const (
	wtsInfoExLevel1     = 1
	wtsSessionStateLock = 0
)

// sessionLocked liest aus der Antwort von WTSQuerySessionInformation(WTSSessionInfoEx) (Level, SessionId,
// SessionState, SessionFlags, je 4 Byte), ob die Sitzung gesperrt ist. WTSConnectState kennt „gesperrt“ nicht
// (WTSActive schließt gesperrte Sitzungen ein). Nur ein ausdrücklich gemeldetes LOCK zählt; unbekannt oder unlesbar
// heißt hier „nicht gesperrt“, weil die übrigen Bedingungen der Startregel gelten.
func sessionLocked(buf []byte) bool {
	if len(buf) < 16 || binary.LittleEndian.Uint32(buf[0:]) != wtsInfoExLevel1 {
		return false
	}
	return binary.LittleEndian.Uint32(buf[12:]) == wtsSessionStateLock
}
