package setupwin

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Läuft die Setup-Kopie aus dem Baum, lagert der Adapter sie vorher aus und gibt den Ordner als Arbeitsverzeichnis
// auf; Verweise im Baum werden nie verfolgt (W6).
func TestWindowsBaumMitLaufenderKopie(t *testing.T) {
	basis, temp, fremd := t.TempDir(), t.TempDir(), t.TempDir()
	baum := filepath.Join(basis, "Laeufer")
	exe := kopie(t, baum, "JanuaPort-Setup.exe")
	schreibe(t, filepath.Join(fremd, "bleibt"), "x")
	junction(t, filepath.Join(baum, "verweis"), fremd)
	starte(t, exe, "warten")
	t.Chdir(baum) // das Setup arbeitet selbst im Baum
	b := Baum{Selbst: func() (string, error) { return exe, nil }, Temp: temp}
	if err := b.Loeschen(baum); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(baum); !os.IsNotExist(err) {
		t.Fatal("Baum übrig", err)
	}
	// Die ausgelagerte Kopie arbeitet im Systemordner.
	system, err := Arbeitsordner()
	if jetzt, _ := os.Getwd(); err != nil || !strings.EqualFold(jetzt, system) {
		t.Error("Arbeitsverzeichnis", jetzt, err)
	}
	if _, err := os.Stat(filepath.Join(fremd, "bleibt")); err != nil {
		t.Error("Ziel eines Verweises berührt", err)
	}
	if e, err := os.ReadDir(temp); err != nil || len(e) != 1 {
		t.Error("die laufende Kopie liegt nicht in TEMP", e, err)
	}
	if err := b.Loeschen(baum); err != nil {
		t.Error("ein fehlender Ordner ist kein Fehler", err)
	}
}

// Nur ein absoluter Ordner unterhalb einer Laufwerkswurzel ist ein Baum. Die Prüfung löscht nichts.
func TestWindowsBaumZulaessig(t *testing.T) {
	for pfad, want := range map[string]bool{
		`C:\Users\x\AppData\Local\Programs\JanuaPort\Laeufer`: true,
		``: false, `.`: false, `Laeufer`: false, `C:\`: false, `C:`: false, `\\server\freigabe`: false,
	} {
		if got := baumZulaessig(pfad); got != want {
			t.Error(pfad, got)
		}
	}
}
