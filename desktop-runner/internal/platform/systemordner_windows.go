package platform

import (
	"errors"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// systemVerzeichnis ist die Naht zur Windows-API (nur Tests ersetzen sie).
var systemVerzeichnis = windows.GetSystemDirectory

// Systemordner ist das Arbeitsverzeichnis jedes Starts (#2136), erfragt über die Windows-API und nicht über die
// Umgebung. Lässt er sich nicht ermitteln, ist das ein Fehler; einen Ersatzordner gibt es nicht.
func Systemordner() (string, error) {
	d, err := systemVerzeichnis()
	if err != nil {
		return "", winError("GetSystemDirectory", err)
	}
	if !filepath.IsAbs(d) {
		return "", winError("GetSystemDirectory", errors.New("relativ"))
	}
	return d, nil
}
