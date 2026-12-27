package main

import "github.com/januaport/januaport-plugins/desktop-runner/internal/setup"

// Version und Prüfsummen (SHA-256, hex) stehen fest im Programm: Der Release-Bau bindet sie mit -X.
var version, pruefsummeLaeufer, pruefsummeBedienfeld string

// nutzlast sind die beiden eingebetteten EXE und die Kopie dieses Setups.
func nutzlast(kopie []byte) setup.Nutzlast {
	return setup.Nutzlast{
		Laeufer:    setup.Programm{Inhalt: laeuferExe, SHA256: pruefsummeLaeufer},
		Bedienfeld: setup.Programm{Inhalt: bedienfeldExe, SHA256: pruefsummeBedienfeld},
		Setup:      kopie,
	}
}
