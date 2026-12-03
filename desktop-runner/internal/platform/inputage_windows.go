//go:build windows

package platform

import (
	"time"
	"unsafe"
)

// InputAge ist das Alter der letzten echten Eingabe dieser Sitzung (GetLastInputInfo und GetTickCount, dieselbe
// Quelle wie Session.Idle).
func InputAge() (time.Duration, error) { return InputAgeFrom(tickNow, lastInputTick) }

func tickNow() uint32 {
	ticks, _, _ := tickCount.Call()
	return uint32(ticks)
}

func lastInputTick() (uint32, error) {
	input := struct {
		Size uint32
		Tick uint32
	}{Size: 8}
	ok, _, callErr := lastInput.Call(uintptr(unsafe.Pointer(&input)))
	if ok == 0 {
		return 0, winError("GetLastInputInfo", callErr)
	}
	return input.Tick, nil
}
