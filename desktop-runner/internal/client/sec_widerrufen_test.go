package client

import (
	"os"
	"testing"
)

// Ein relativer Pfad wird abgelehnt, bevor etwas gelöscht wird.
func TestWiderrufenRelativerPfadLoeschtNichts(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("desktop-runner", 0o700); err != nil {
		t.Fatal(err)
	}
	if Widerrufen("desktop-runner", nil) == nil {
		t.Error("relativer Pfad angenommen")
	}
	if _, err := os.Lstat("desktop-runner"); err != nil {
		t.Error("gelöscht", err)
	}
}
