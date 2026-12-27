package setupwin

import (
	"path/filepath"
	"testing"
)

func TestWindowsEinzeln(t *testing.T) {
	e := Einzeln{Ordner: filepath.Join(t.TempDir(), "setup")}
	frei, ok := e.Belegen()
	if !ok {
		t.Fatal("erstes Setup abgewiesen")
	}
	if _, ok := e.Belegen(); ok {
		t.Error("zweites Setup zugelassen")
	}
	frei()
	frei2, ok := e.Belegen()
	if !ok {
		t.Fatal("nach Ende abgewiesen")
	}
	frei2()
}
