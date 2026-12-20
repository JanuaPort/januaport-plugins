//go:build linux

package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestStdioStart(t *testing.T) {
	if args := os.Getenv("JNPT_STDIO_TEST"); args != "" {
		os.Args = append([]string{"script-runner"}, strings.Fields(args)...)
		main()
		return
	}
	for args, want := range map[string]string{
		"sandbox rs --kanal stdio":       "Rust-Wächter unterstützt keinen Kanal stdio",
		"sandbox go --kanal stdio":       "guard: nicht PID 1",
		"guard --kanal stdio":            "guard: nicht PID 1",
		"sandbox go --kanal fremd":       "sandbox:",
		"sandbox go --kanal stdio extra": "sandbox:",
	} {
		t.Run(args, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestStdioStart$")
			cmd.Env = append(os.Environ(), "JNPT_STDIO_TEST="+args)
			out, err := cmd.CombinedOutput()
			if err == nil || cmd.ProcessState.ExitCode() != 1 || !strings.Contains(string(out), want) {
				t.Fatalf("%v: %s", err, out)
			}
		})
	}
}
