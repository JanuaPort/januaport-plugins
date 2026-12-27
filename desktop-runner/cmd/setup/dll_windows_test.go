package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

var attrappen = []string{"version.dll", "comctl32.dll", "uxtheme.dll", "dwmapi.dll"}

// dllHelfer lädt die Bibliotheken nur mit ihrem Namen, wie es fremder Code täte, und nennt, woher sie kamen.
func dllHelfer() int {
	for _, name := range attrappen {
		h, err := windows.LoadLibrary(name)
		if err != nil {
			fmt.Println(name, "Fehler", err)
			return 1
		}
		buf := make([]uint16, 1024)
		n, err := windows.GetModuleFileName(h, &buf[0], uint32(len(buf)))
		if err != nil {
			fmt.Println(name, "Fehler", err)
			return 1
		}
		fmt.Println(name, windows.UTF16ToString(buf[:n]))
	}
	return 0
}

// Attrappen neben der EXE werden nicht geladen: Die Suche geht nur nach System32.
func TestWindowsAttrappenNebenDerExeWerdenNichtGeladen(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "setup.exe")
	in, err := os.Open(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out, err := os.OpenFile(exe, os.O_WRONLY|os.O_CREATE, 0o700)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = io.Copy(out, in); err != nil {
		t.Fatal(err)
	}
	if err = out.Close(); err != nil {
		t.Fatal(err)
	}
	for _, name := range attrappen {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("keine Bibliothek"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), "SETUP_HELFER=dll")
	ausgabe, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatal(string(ausgabe), err)
	}
	windir, err := windows.GetWindowsDirectory()
	if err != nil {
		t.Fatal(err)
	}
	zeilen := strings.Split(strings.TrimSpace(string(ausgabe)), "\n")
	if len(zeilen) != len(attrappen) {
		t.Fatal(string(ausgabe))
	}
	for _, z := range zeilen {
		_, pfad, ok := strings.Cut(strings.TrimSpace(z), " ")
		if !ok || !strings.HasPrefix(strings.ToLower(pfad), strings.ToLower(windir)+`\`) {
			t.Error(z)
		}
	}
}
