package setupwin

import (
	"os"
	"path/filepath"
	"testing"
)

// W7: „gültig signiert“ reicht nicht; die Signatur muss auf unsere Firma ausgestellt sein.
func TestWindowsW7Herkunft(t *testing.T) {
	h := Herkunft{}
	if ok, err := h.UnsereSignatur(os.Args[0]); ok {
		t.Error("unsigniert angenommen", err)
	}
	fremd := filepath.Join(os.Getenv("ProgramFiles"), "PowerShell", "7", "pwsh.exe")
	if _, err := os.Stat(fremd); err == nil {
		if ok, err := h.UnsereSignatur(fremd); ok {
			t.Error("fremde Signatur angenommen", err)
		}
	} else {
		t.Log("keine fremd signierte Datei:", err)
	}
	for name, want := range map[string]bool{"JanuaPort GmbH": true, "Microsoft Corporation": false, "": false, "JanuaPort GmbH (Test)": false} {
		if unsereFirma(name) != want {
			t.Error(name)
		}
	}
}
