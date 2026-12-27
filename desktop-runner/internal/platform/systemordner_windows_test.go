package platform

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// Lässt sich der Systemordner nicht ermitteln, entsteht weder Aufgabe noch Verknüpfung; es gibt keinen Ersatz (#2136).
func TestWindowsOhneSystemordnerKeinEintrag(t *testing.T) {
	alt := systemVerzeichnis
	t.Cleanup(func() { systemVerzeichnis = alt })
	name := "JanuaPort-Setup-Test-ohne-" + strconv.Itoa(os.Getpid())
	t.Cleanup(func() { _ = removeTask(name) })
	for fall, f := range map[string]func() (string, error){
		"Fehler":  func() (string, error) { return "", errors.New("aus") },
		"leer":    func() (string, error) { return "", nil },
		"relativ": func() (string, error) { return "System32", nil },
	} {
		systemVerzeichnis = f
		if d, err := Systemordner(); err == nil || d != "" {
			t.Error(fall, "Ordner", d, err)
		}
		dir := t.TempDir()
		for _, panel := range []bool{false, true} {
			if err := registerAutostartTask(name, filepath.Join(dir, "a.exe"), panel); err == nil {
				t.Error(fall, "Aufgabe angelegt")
			}
			if _, err := taskXML(name); err == nil {
				t.Error(fall, "Aufgabe vorhanden")
			}
		}
		link := filepath.Join(dir, "a.lnk")
		if err := writeShellLink(link, filepath.Join(dir, "a.exe")); err == nil {
			t.Error(fall, "Verknüpfung ohne Fehler")
		}
		if _, err := os.Lstat(link); !os.IsNotExist(err) {
			t.Error(fall, "Verknüpfung vorhanden", err)
		}
	}
}
