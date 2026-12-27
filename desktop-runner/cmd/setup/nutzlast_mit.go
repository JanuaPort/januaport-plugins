//go:build nutzlast

package main

import _ "embed"

// Der Release-Bau legt beide signierten EXE vor dem Binden nach nutzlast/ (siehe CLAUDE.md).

//go:embed nutzlast/desktop-runner.exe
var laeuferExe []byte

//go:embed nutzlast/jnpt-bedienfeld.exe
var bedienfeldExe []byte
