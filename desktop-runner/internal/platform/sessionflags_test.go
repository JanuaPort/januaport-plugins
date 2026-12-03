package platform

import (
	"encoding/binary"
	"testing"
)

// JanuaPort/januaport#1649 A (SEC-Planreview A3): Die Sitzung meldet über WTSSessionInfoEx (WTSINFOEX_LEVEL1), ob sie
// gesperrt ist. WTSConnectState allein kennt „gesperrt“ nicht (WTSActive schließt gesperrte Sitzungen ein). Das Layout
// der Antwort: Level, SessionId, SessionState, SessionFlags, je 4 Byte; SessionFlags 0 = LOCK, 1 = UNLOCK,
// 0xFFFFFFFF = UNKNOWN.

func infoEx(level, id, state, flags uint32, tail int) []byte {
	b := make([]byte, 16+tail)
	binary.LittleEndian.PutUint32(b[0:], level)
	binary.LittleEndian.PutUint32(b[4:], id)
	binary.LittleEndian.PutUint32(b[8:], state)
	binary.LittleEndian.PutUint32(b[12:], flags)
	return b
}

func TestSessionGesperrtAusInfoEx(t *testing.T) {
	for _, tc := range []struct {
		name string
		buf  []byte
		want bool
	}{
		{"gesperrt", infoEx(1, 2, 0, 0, 100), true},
		{"entsperrt", infoEx(1, 2, 0, 1, 100), false},
		{"unbekannt", infoEx(1, 2, 0, 0xFFFFFFFF, 100), false},
		{"unbekannter Wert", infoEx(1, 2, 0, 7, 100), false},
		{"falsche Stufe", infoEx(0, 2, 0, 0, 100), false},
		{"andere Stufe", infoEx(2, 2, 0, 0, 100), false},
		{"genau 16 Byte", infoEx(1, 2, 0, 0, 0), true},
		{"zu kurz (15 Byte)", infoEx(1, 2, 0, 0, 0)[:15], false},
		{"leer", nil, false},
		{"nil-ähnlich", []byte{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := sessionLocked(tc.buf); got != tc.want {
				t.Fatalf("sessionLocked = %v", got)
			}
		})
	}
}
