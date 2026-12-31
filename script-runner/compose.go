package main

import (
	_ "embed"
	"flag"
	"fmt"
	"io"

	"github.com/januaport/januaport-plugins/script-runner/internal/compose"
)

// Die ausgelieferte Compose ist die Vorlage des Unterbefehls; sie reist im
// Abbild mit (JanuaPort/januaport#2346).
//
//go:embed docker-compose.yml
var composeVorlage []byte

const composeAufruf = "Aufruf: script-runner compose [--plaetze auto|<n>]"

// runCompose schreibt die vollständige Compose nach stdout, sonst nirgendwohin
// (SEC N6). Bei jedem Fehler bleibt stdout leer.
func runCompose(args []string, proc string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("compose", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	wunsch := fs.String("plaetze", "auto", "")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		_, _ = fmt.Fprintln(stderr, composeAufruf)
		return 1
	}
	wahl, err := compose.Waehle(*wunsch, compose.Lies(proc))
	var out []byte
	if err == nil {
		out, err = compose.Erzeuge(composeVorlage, wahl)
	}
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "compose:", err)
		return 1
	}
	_, _ = fmt.Fprintf(stderr, "compose: %d Plätze\n", wahl.Plaetze)
	for _, h := range wahl.Hinweise {
		_, _ = fmt.Fprintln(stderr, "compose:", h)
	}
	if _, err := stdout.Write(out); err != nil {
		_, _ = fmt.Fprintln(stderr, "compose: Ausgabe nicht geschrieben")
		return 1
	}
	return 0
}
