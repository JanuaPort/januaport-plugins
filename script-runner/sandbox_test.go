package main

import (
	"bytes"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// T1 (SEC-Planprüfung #1923): Der Unterbefehl `sandbox` nimmt genau `go` oder
// `rs`; alles andere, auch leer, endet mit Exit 1, ohne dass ein Wächter
// startet. Der Wert kommt aus der .env des Betreibers und ist nicht
// vertrauenswürdig.

type aufruf struct {
	guard       int
	execPath    string
	execArgv    []string
	execEnv     []string
	execGerufen int
}

func (a *aufruf) start(guardCode int, execErr error) sandboxStart {
	return sandboxStart{
		guard: func() int { a.guard++; return guardCode },
		exec: func(path string, argv, env []string) error {
			a.execGerufen++
			a.execPath, a.execArgv, a.execEnv = path, argv, env
			return execErr
		},
	}
}

func TestSandboxGoStartetDenGoWaechter(t *testing.T) {
	var a aufruf
	if code := runSandbox([]string{"go"}, a.start(7, nil)); code != 7 {
		t.Fatalf("Exit-Code = %d, want 7 (der des Go-Wächters)", code)
	}
	if a.guard != 1 || a.execGerufen != 0 {
		t.Fatalf("guard %d×, exec %d×", a.guard, a.execGerufen)
	}
}

func TestSandboxRsTauschtDenProzessGegenDenRustWaechter(t *testing.T) {
	var a aufruf
	// exec kehrt nur bei einem Fehler zurück: fail-closed mit Exit 1.
	if code := runSandbox([]string{"rs"}, a.start(0, os.ErrNotExist)); code != 1 {
		t.Fatalf("Exit-Code = %d, want 1 (exec gescheitert)", code)
	}
	if a.guard != 0 || a.execGerufen != 1 {
		t.Fatalf("guard %d×, exec %d×", a.guard, a.execGerufen)
	}
	if a.execPath != "/usr/local/bin/jnpt-waechter" {
		t.Errorf("Pfad = %q, want der feste Pfad", a.execPath)
	}
	if !slices.Equal(a.execArgv, []string{"jnpt-waechter"}) {
		t.Errorf("argv = %q, want genau den Programmnamen", a.execArgv)
	}
	if len(a.execEnv) != 0 {
		t.Errorf("Umgebung = %q, want leer", a.execEnv)
	}
}

func TestSandboxLehntAllesAndereAb(t *testing.T) {
	for _, args := range [][]string{
		nil, {}, {""}, {" go"}, {"go "}, {"GO"}, {"Rs"}, {"unbekannt"}, {"guard"}, {"guard-rs"},
		{"mediator"}, {"fetcher"}, {"init-libs"}, {"apphost"}, {"sandbox"}, {"--help"}, {"-"},
		{"go", "rs"}, {"go", ""}, {"rs", "extra"}, {"go;rs"}, {"/usr/local/bin/jnpt-waechter"},
	} {
		t.Run(strings.Join(args, "|"), func(t *testing.T) {
			var a aufruf
			if code := runSandbox(args, a.start(0, nil)); code != 1 {
				t.Fatalf("Exit-Code = %d, want 1", code)
			}
			if a.guard != 0 || a.execGerufen != 0 {
				t.Fatalf("es startete etwas: guard %d×, exec %d×", a.guard, a.execGerufen)
			}
		})
	}
}

// Über main(): Der Unterbefehl ist verdrahtet, und ein falscher Wert endet mit
// Exit 1 statt mit dem Aufruf-Fehler 2 oder dem Start einer fremden Rolle.
// Das Test-Binary ruft sich selbst als Kindprozess auf.
func TestMainSandboxUnbekannterWertEndetMitExit1(t *testing.T) {
	if os.Getenv("JNPT_TEST_MAIN_ARGS") != "" {
		os.Args = append([]string{"script-runner"}, strings.Fields(os.Getenv("JNPT_TEST_MAIN_ARGS"))...)
		main()
		return
	}
	for _, args := range []string{"sandbox", "sandbox unbekannt", "sandbox mediator", "sandbox apphost", "sandbox go rs"} {
		t.Run(args, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestMainSandboxUnbekannterWertEndetMitExit1$")
			cmd.Env = append(os.Environ(), "JNPT_TEST_MAIN_ARGS="+args)
			var out bytes.Buffer
			cmd.Stdout, cmd.Stderr = &out, &out
			err := cmd.Run()
			ee, ok := err.(*exec.ExitError)
			if !ok || ee.ExitCode() != 1 {
				t.Fatalf("err = %v, want Exit 1\n%s", err, out.String())
			}
		})
	}
}
