//go:build windows

package main

import (
	"syscall"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/panel"
)

// lauscheAufBeenden: Das Setup bittet das Bedienfeld vor einem Update zu enden (#2136, Paket B).
func (a *application) lauscheAufBeenden() {
	h := erzeugeEreignis(panel.BeendenName(currentSID()))
	if h == 0 {
		return
	}
	go func() {
		if r, err := syscall.WaitForSingleObject(syscall.Handle(h), syscall.INFINITE); err == nil && r == syscall.WAIT_OBJECT_0 {
			postMessage.Call(a.window, wmBeenden, 0, 0)
		}
	}()
}
