package main

import (
	"fmt"
	"os"
	"slices"
	"syscall"

	"github.com/januaport/januaport-plugins/script-runner/internal/guard"
)

// waechterRsPath ist der feste Ort des Rust-Wächters im Image
// (JanuaPort/januaport#1923). Pfad, argv und Umgebung kommen nie aus Job oder
// Umgebung.
const waechterRsPath = "/usr/local/bin/jnpt-waechter"

// sandboxStart trennt die beiden Wege vom Prozess, damit der Schalter ohne
// echten exec prüfbar ist.
type sandboxStart struct {
	guard func() int
	exec  func(path string, argv, env []string) error
}

func defaultSandboxStart() sandboxStart {
	return sandboxStart{
		guard: func() int { return guard.Run(guard.DefaultConfig()) },
		exec:  syscall.Exec,
	}
}

// runSandbox wählt den Wächter der Sandbox: `go` ist der Go-Wächter, `rs`
// ersetzt diesen Prozess durch den Rust-Wächter (PID 1 bleibt PID 1). Der Wert
// des ersten Arguments stammt aus der .env des Betreibers und ist nicht vertrauenswürdig: Alles
// andere, auch leer oder ein anderer gültiger Unterbefehl, endet mit Exit 1,
// ohne dass ein Wächter startet (fail-closed, SEC T1).
// Nur der feste Zusatz --kanal stdio wählt beim Go-Wächter die Pipes.
func runSandbox(args []string, start sandboxStart) int {
	if len(args) == 3 && args[1] == "--kanal" && args[2] == "stdio" {
		switch args[0] {
		case "rs":
			fmt.Fprintln(os.Stderr, "sandbox: Rust-Wächter unterstützt keinen Kanal stdio")
			return 1
		case "go":
			cfg := guard.DefaultConfig()
			cfg.Stdio = true
			return guard.Run(cfg)
		}
	}
	if len(args) != 1 || !slices.Contains([]string{"go", "rs"}, args[0]) {
		fmt.Fprintln(os.Stderr, "sandbox: Wächter muss go oder rs sein")
		return 1
	}
	if args[0] == "go" {
		return start.guard()
	}
	// Erste Handlung: nichts vor dem exec. Es kehrt nur bei einem Fehler zurück.
	_ = start.exec(waechterRsPath, []string{"jnpt-waechter"}, nil)
	fmt.Fprintln(os.Stderr, "sandbox: Rust-Wächter nicht startbar")
	return 1
}
