package pipe

import (
	"os"
	"path/filepath"
	"testing"
)

// Unterzeichner nennt den Namen aus der geprüften Kette; ohne gültige Signatur gibt es keinen.
func TestWindowsUnterzeichner(t *testing.T) {
	if _, err := Unterzeichner(os.Args[0]); err == nil {
		t.Error("unsignierte Test-EXE hat einen Unterzeichner")
	}
	signiert := filepath.Join(os.Getenv("ProgramFiles"), "PowerShell", "7", "pwsh.exe")
	if _, err := os.Stat(signiert); err != nil {
		t.Skip("keine eingebettet signierte Datei:", err)
	}
	name, err := Unterzeichner(signiert)
	if err != nil || name != "Microsoft Corporation" {
		t.Error(name, err)
	}
}
