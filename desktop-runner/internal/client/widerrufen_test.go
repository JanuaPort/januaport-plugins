package client

import (
	"os"
	"path/filepath"
	"testing"
)

// Das Setup (#2136) entfernt eine Kopplung auch aus einem beschädigten Zustand: ohne ihn zu öffnen und ohne etwas zu
// entschlüsseln. Alles hier liegt in Testordnern.
func TestWiderrufenOhneZustandZuOeffnen(t *testing.T) {
	root := filepath.Join(t.TempDir(), "desktop-runner")
	if err := os.MkdirAll(filepath.Join(root, "tmp"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"journal", "credential"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("kein gültiger Inhalt"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := OpenState(root, wrongCipher{}); err == nil {
		t.Fatal("Probe ohne Wirkung: der Zustand ließ sich öffnen")
	}
	if err := Widerrufen(root, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(root); !os.IsNotExist(err) {
		t.Error("Zustand übrig", err)
	}
	if err := Widerrufen(root, nil); err != nil {
		t.Error("ein fehlender Zustand ist kein Fehler", err)
	}
}

// Nur ein absoluter Ordner unterhalb einer Wurzel darf ein Zustandsordner sein. Die Prüfung löscht nichts.
func TestZustandsWurzel(t *testing.T) {
	sep := string(filepath.Separator)
	for root, want := range map[string]bool{
		filepath.Join(t.TempDir(), "desktop-runner"): true,
		"":                     false,
		".":                    false,
		"desktop-runner":       false,
		sep:                    false,
		sep + "a" + sep + "..": false,
	} {
		if got := zustandsWurzel(root); got != want {
			t.Errorf("%q: %v", root, got)
		}
	}
}

func TestRemoveTreeFolgtKeinemVerweis(t *testing.T) {
	wurzel, fremd := filepath.Join(t.TempDir(), "w"), t.TempDir()
	if err := os.MkdirAll(wurzel, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fremd, "d"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(fremd, filepath.Join(wurzel, "v")); err != nil {
		t.Skip("Verweis nicht möglich:", err)
	}
	if err := RemoveTree(wurzel); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(fremd, "d")); err != nil {
		t.Error("Ziel eines Verweises berührt", err)
	}
	if _, err := os.Lstat(wurzel); !os.IsNotExist(err) {
		t.Error("Ordner übrig", err)
	}
}
