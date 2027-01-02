package main

import (
	"os"
	"path/filepath"
	"testing"
)

// JanuaPort/januaport#2321 P1: Die Betriebsart steht ausdrücklich in der
// Compose. Fehlt die Angabe, gilt ein Platz (0 = alter Socket); jeder andere
// Wert als 1..1000 (#2346) beendet den Dienst.
func TestPlaetzeEnv(t *testing.T) {
	t.Run("fehlt", func(t *testing.T) {
		t.Setenv("JNPT_SCRIPT_RUNNER_PLAETZE", "")
		if err := os.Unsetenv("JNPT_SCRIPT_RUNNER_PLAETZE"); err != nil {
			t.Fatal(err)
		}
		if n, err := plaetzeFromEnv(); n != 0 || err != nil {
			t.Fatalf("got=%d err=%v", n, err)
		}
	})
	for value, want := range map[string]int{"1": 1, "2": 2, "8": 8, "9": 9, "1000": 1000} {
		t.Run(value, func(t *testing.T) {
			t.Setenv("JNPT_SCRIPT_RUNNER_PLAETZE", value)
			if n, err := plaetzeFromEnv(); n != want || err != nil {
				t.Fatalf("got=%d err=%v", n, err)
			}
		})
	}
	for _, value := range []string{"", "0", "1001", "-1", "+3", "03", " 3", "3 ", "acht", "1.5", "999999999999999999999"} {
		t.Run("ungueltig/"+value, func(t *testing.T) {
			t.Setenv("JNPT_SCRIPT_RUNNER_PLAETZE", value)
			if _, err := plaetzeFromEnv(); err == nil || err.Error() != "JNPT_SCRIPT_RUNNER_PLAETZE nicht in 1..1000" {
				t.Fatal(err)
			}
			if code := runMediator(); code != 1 {
				t.Fatalf("ungültige Angabe startete den vermittler: %d", code)
			}
		})
	}
}

// Der Init-Dienst legt die Ordner je Platz an, bevor eine Sandbox startet.
// Ohne Angabe (alte Compose ohne Socket-Mount) rührt er nichts an.
func TestRunInitSocketOrdner(t *testing.T) {
	t.Run("ohne Angabe", func(t *testing.T) {
		t.Setenv("JNPT_SCRIPT_RUNNER_PLAETZE", "")
		if err := os.Unsetenv("JNPT_SCRIPT_RUNNER_PLAETZE"); err != nil {
			t.Fatal(err)
		}
		libs, socks := t.TempDir(), t.TempDir()
		if err := runInit(libs, socks); err != nil {
			t.Fatal(err)
		}
		if entries, _ := os.ReadDir(socks); len(entries) != 0 {
			t.Fatalf("Socket-Ordner angefasst: %v", entries)
		}
		if _, err := os.Stat(filepath.Join(libs, "ready")); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("acht", func(t *testing.T) {
		t.Setenv("JNPT_SCRIPT_RUNNER_PLAETZE", "8")
		libs, socks := t.TempDir(), t.TempDir()
		for range 2 { // idempotent, auch bei falschen Rechten vom letzten Mal
			if err := runInit(libs, socks); err != nil {
				t.Fatal(err)
			}
			entries, err := os.ReadDir(socks)
			if err != nil || len(entries) != 8 {
				t.Fatalf("Ordner: %v %v", entries, err)
			}
			for _, name := range []string{"platz-1", "platz-8"} {
				info, err := os.Stat(filepath.Join(socks, name))
				if err != nil || !info.IsDir() || info.Mode().Perm() != 0o755 {
					t.Fatalf("%s: %v %v", name, info, err)
				}
				if err := os.Chmod(filepath.Join(socks, name), 0o700); err != nil {
					t.Fatal(err)
				}
			}
		}
	})
	t.Run("ungueltig", func(t *testing.T) {
		t.Setenv("JNPT_SCRIPT_RUNNER_PLAETZE", "0")
		if err := runInit(t.TempDir(), t.TempDir()); err == nil {
			t.Fatal("ungültige Angabe angenommen")
		}
	})
	t.Run("blockiert", func(t *testing.T) {
		t.Setenv("JNPT_SCRIPT_RUNNER_PLAETZE", "2")
		socks := t.TempDir()
		if err := os.WriteFile(filepath.Join(socks, "platz-2"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := runInit(t.TempDir(), socks); err == nil {
			t.Fatal("blockierter Ordner angenommen")
		}
	})
}

// JanuaPort/januaport#2378: Der Speicher je Platz steht in der Compose. Fehlt
// die Angabe, gilt 512; nur die drei Werte der Liste sind erlaubt.
func TestSpeicherJePlatzEnv(t *testing.T) {
	const env = "JNPT_SCRIPT_RUNNER_SPEICHER_JE_PLATZ"
	t.Run("fehlt", func(t *testing.T) {
		t.Setenv(env, "")
		if err := os.Unsetenv(env); err != nil {
			t.Fatal(err)
		}
		if n, err := speicherJePlatzFromEnv(); n != 512 || err != nil {
			t.Fatalf("got=%d err=%v", n, err)
		}
	})
	for value, want := range map[string]int{"512": 512, "1024": 1024, "2048": 2048} {
		t.Run(value, func(t *testing.T) {
			t.Setenv(env, value)
			if n, err := speicherJePlatzFromEnv(); n != want || err != nil {
				t.Fatalf("got=%d err=%v", n, err)
			}
		})
	}
	for _, value := range []string{"", "0", "256", "4096", "01024", "1024m", "acht"} {
		t.Run("ungueltig/"+value, func(t *testing.T) {
			t.Setenv(env, value)
			if _, err := speicherJePlatzFromEnv(); err == nil || err.Error() != env+" ist nicht 512, 1024 oder 2048" {
				t.Fatal(err)
			}
			if code := runMediator(); code != 1 {
				t.Fatalf("ungültige Angabe startete den vermittler: %d", code)
			}
		})
	}
}
