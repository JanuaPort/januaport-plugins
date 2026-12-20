package main

import (
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
)

const probeCode = "0123456789abcdef.ABCD-EFGH-JKMN"

func TestFehlerCLI(t *testing.T) {
	if os.Getenv("JNPT_TEST_FEHLER_CLI") == "1" {
		os.Args = os.Args[2:]
		main()
		os.Exit(0)
	}
	if runtime.GOOS == "windows" {
		ausgabe := probeCLI(t, "", 1, "pair", "--url", "http://127.0.0.1:1", "--code", probeCode)
		if ausgabe != "Desktop-Läufer: Vorgang fehlgeschlagen (E1)." {
			t.Error("Windows-E1 verändert")
		}
	}
}

func probeCLI(t *testing.T, stdin string, status int, args ...string) string {
	t.Helper()
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return probeProgramm(t, bin, stdin, status, append([]string{"-test.run=^TestFehlerCLI$", "--"}, args...)...)
}

// Auch das fertige Release wird über stdin, argv und den Prozessstatus geprüft.
func probeProgramm(t *testing.T, bin, stdin string, status int, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), bin, args...)
	cmd.Env = append(os.Environ(), "JNPT_TEST_FEHLER_CLI=1", "LOCALAPPDATA="+t.TempDir())
	cmd.Stdin = strings.NewReader(stdin)
	b, err := cmd.CombinedOutput()
	if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != status {
		t.Fatalf("Exit %d erwartet, Fehler %v", status, err)
	}
	return strings.TrimSpace(string(b))
}
