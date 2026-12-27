package main

import (
	"bytes"
	"go/build"
	"os"
	"slices"
	"testing"
)

// Die Ressource der Setup-EXE: Manifest (asInvoker, Common Controls 6, DPI je Monitor) und das Zeichen.
func TestRessourceTraegtManifestUndSymbol(t *testing.T) {
	b, err := os.ReadFile("rsrc_windows_amd64.syso")
	if err != nil {
		t.Fatal(err)
	}
	for _, teil := range []string{
		`level="asInvoker"`, `uiAccess="false"`,
		`name="Microsoft.Windows.Common-Controls" version="6.0.0.0"`,
		`permonitorv2`,
		"\x89PNG",
	} {
		if !bytes.Contains(b, []byte(teil)) {
			t.Errorf("fehlt: %q", teil)
		}
	}
	for _, verboten := range []string{`requireAdministrator`, `highestAvailable`, `autoElevate`} {
		if bytes.Contains(b, []byte(verboten)) {
			t.Errorf("verboten: %q", verboten)
		}
	}
}

func TestRessourceNurImWindowsBau(t *testing.T) {
	for _, c := range []struct {
		goos, goarch string
		want         []string
	}{
		{"windows", "amd64", []string{"rsrc_windows_amd64.syso"}},
		{"linux", "amd64", nil},
		{"windows", "arm64", nil},
	} {
		ctx := build.Default
		ctx.GOOS, ctx.GOARCH, ctx.CgoEnabled = c.goos, c.goarch, false
		p, err := ctx.ImportDir(".", 0)
		if err != nil {
			t.Fatal(c.goos, err)
		}
		if !slices.Equal(p.SysoFiles, c.want) {
			t.Error(c.goos, c.goarch, p.SysoFiles)
		}
	}
}
