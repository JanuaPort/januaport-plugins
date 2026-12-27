//go:build !windows

package main

import (
	"fmt"
	"os"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/setup"
)

func main() {
	fmt.Fprintln(os.Stderr, "Das Setup läuft nur unter Windows.")
	os.Exit(setup.CodeZurueck)
}
