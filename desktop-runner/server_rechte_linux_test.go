//go:build linux

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/client"
)

// Die geprüften Ordner entstehen im Test: Mit umask 002 wären sie gruppenschreibbar.
func init() { syscall.Umask(0o022) }

// JanuaPort/januaport#1785 Punkt 8: trustedFile prüft die Datei, die der Kernel
// wirklich öffnet, samt jedem Ordner bis / und jedem Symlink auf dem Weg dorthin.

type baum struct {
	t    *testing.T
	root string
}

func (b baum) p(name string) string { return b.root + "/" + name }

func (b baum) ordner(name string, mode os.FileMode) {
	b.t.Helper()
	if err := os.MkdirAll(b.p(name), 0o755); err != nil {
		b.t.Fatal(err)
	}
	if err := os.Chmod(b.p(name), mode); err != nil {
		b.t.Fatal(err)
	}
}

func (b baum) datei(name string) {
	b.t.Helper()
	b.ordner(filepath.Dir(name), 0o755)
	if err := os.WriteFile(b.p(name), []byte("#!/bin/sh\n"), 0o700); err != nil {
		b.t.Fatal(err)
	}
}

func (b baum) link(ziel, name string) {
	b.t.Helper()
	b.ordner(filepath.Dir(name), 0o755)
	if err := os.Symlink(ziel, b.p(name)); err != nil {
		b.t.Fatal(err)
	}
}

func (b baum) fremd(name string) {
	b.t.Helper()
	if err := os.Lchown(b.p(name), os.Geteuid()+12345, -1); err != nil {
		b.t.Skipf("chown nicht möglich: %v", err)
	}
}

func nurRoot(t *testing.T) {
	t.Helper()
	if os.Geteuid() != 0 {
		t.Skip("braucht root")
	}
}

func TestTrustedFile(t *testing.T) {
	const offen = 0o777
	for _, tt := range []struct {
		name    string
		bauen   func(b baum) string
		wantErr bool
	}{
		{"Datei in privaten Ordnern", func(b baum) string {
			b.datei("bin/docker")
			return b.p("bin/docker")
		}, false},
		{"Symlink wie /usr/bin/docker, relatives Ziel", func(b baum) string {
			b.datei("lib/docker")
			b.link("../lib/docker", "bin/docker")
			return b.p("bin/docker")
		}, false},
		{"Symlink mit absolutem Ziel", func(b baum) string {
			b.datei("lib/docker")
			b.link(b.p("lib/docker"), "bin/docker")
			return b.p("bin/docker")
		}, false},
		{"Ordner-Symlink wie usrmerge", func(b baum) string {
			b.datei("usr/bin/docker")
			b.link("usr/bin", "bin")
			return b.p("bin/docker")
		}, false},
		{"Symlink-Kette wie /etc/alternatives", func(b baum) string {
			b.datei("opt/docker")
			b.link(b.p("opt/docker"), "alternatives/docker")
			b.link(b.p("alternatives/docker"), "bin/docker")
			return b.p("bin/docker")
		}, false},
		{"Ziel des Symlinks in schreibbarem Ordner", func(b baum) string {
			b.datei("welt/docker")
			b.ordner("welt", offen)
			b.link(b.p("welt/docker"), "bin/docker")
			return b.p("bin/docker")
		}, true},
		{"höherer Ordner weltschreibbar", func(b baum) string {
			b.datei("welt/bin/docker")
			b.ordner("welt", offen)
			return b.p("welt/bin/docker")
		}, true},
		{"höherer Ordner des Ziels gruppenschreibbar", func(b baum) string {
			b.datei("gruppe/lib/docker")
			b.ordner("gruppe", 0o775)
			b.link(b.p("gruppe/lib/docker"), "bin/docker")
			return b.p("bin/docker")
		}, true},
		{"Symlink selbst in schreibbarem Ordner", func(b baum) string {
			b.datei("lib/docker")
			b.link(b.p("lib/docker"), "welt/docker")
			b.ordner("welt", offen)
			return b.p("welt/docker")
		}, true},
		{"Zwischenglied der Kette in schreibbarem Ordner", func(b baum) string {
			b.datei("lib/docker")
			b.link(b.p("lib/docker"), "welt/docker")
			b.ordner("welt", offen)
			b.link(b.p("welt/docker"), "bin/docker")
			return b.p("bin/docker")
		}, true},
		{"Ordner-Symlink in schreibbarem Ordner", func(b baum) string {
			b.datei("lib/docker")
			b.link(b.p("lib"), "welt/lib")
			b.ordner("welt", offen)
			return b.p("welt/lib/docker")
		}, true},
		// Lexikalisch gekürzt wäre das bin/docker, geöffnet wird aber welt/docker.
		{".. nach Ordner-Symlink meint den Ordner über dem Ziel", func(b baum) string {
			b.datei("bin/docker")
			b.datei("welt/docker")
			b.ordner("welt/sub", 0o755)
			b.ordner("welt", offen)
			b.link(b.p("welt/sub"), "bin/link")
			return b.p("bin/link/../docker")
		}, true},
		{"Sticky-Ordner, der nicht root gehört", func(b baum) string {
			b.datei("ablage/docker")
			b.ordner("ablage", offen|os.ModeSticky)
			if os.Geteuid() == 0 {
				b.fremd("ablage")
			}
			return b.p("ablage/docker")
		}, true},
		{"Sticky-Ordner von root mit eigenem Eintrag", func(b baum) string {
			nurRoot(b.t)
			b.datei("ablage/docker")
			b.ordner("ablage", offen|os.ModeSticky)
			return b.p("ablage/docker")
		}, false},
		{"fremder Symlink in einem Sticky-Ordner von root", func(b baum) string {
			nurRoot(b.t)
			b.datei("lib/docker")
			b.link(b.p("lib/docker"), "ablage/docker")
			b.ordner("ablage", offen|os.ModeSticky)
			b.fremd("ablage/docker")
			return b.p("ablage/docker")
		}, true},
		{"höherer Ordner gehört einem Fremden", func(b baum) string {
			b.datei("fremd/bin/docker")
			b.fremd("fremd")
			return b.p("fremd/bin/docker")
		}, true},
		{"Symlink-Schleife", func(b baum) string {
			b.link(b.p("b"), "a")
			b.link(b.p("a"), "b")
			return b.p("a")
		}, true},
		{"fehlende Datei", func(b baum) string { return b.p("fehlt") }, true},
		{"Datei als Ordner", func(b baum) string {
			b.datei("bin/docker")
			return b.p("bin/docker/x")
		}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := tt.bauen(baum{t, t.TempDir()})
			if err := trustedFile(path); (err != nil) != tt.wantErr {
				t.Fatalf("trustedFile(%q) = %v, wantErr %v", path, err, tt.wantErr)
			}
		})
	}
}

// Die üblichen Pfade eines Servers, samt usrmerge (/bin nach usr/bin) und /bin/sh als Symlink.
func TestTrustedFileSystempfade(t *testing.T) {
	for _, path := range []string{"/bin/sh", "/etc/passwd", "/usr/bin/env"} {
		if err := trustedFile(path); err != nil {
			t.Errorf("trustedFile(%q) = %v", path, err)
		}
	}
}

func TestTrustedFileRelativerPfad(t *testing.T) {
	b := baum{t, t.TempDir()}
	b.datei("privat/runner.json")
	b.datei("welt/runner.json")
	b.ordner("welt", 0o777)
	for dir, wantErr := range map[string]bool{"privat": false, "welt": true} {
		t.Chdir(b.p(dir))
		if err := trustedFile("runner.json"); (err != nil) != wantErr {
			t.Errorf("%s: %v, wantErr %v", dir, err, wantErr)
		}
	}
}

// Beide Aufrufer: runner.json und docker_path dürfen nicht über einen Symlink in
// einen Ordner zeigen, den andere beschreiben können.
func TestLinuxKonfigurationSymlinkZiel(t *testing.T) {
	for _, welche := range []string{"runner.json", "docker"} {
		t.Run(welche, func(t *testing.T) {
			conf, docker := rechteKonfig(t, 0o755, 0o644)
			ziel := conf
			if welche == "docker" {
				ziel = docker
			}
			b := baum{t, t.TempDir()}
			b.ordner("welt", 0o777)
			verlegt := b.p("welt/" + welche)
			if err := os.Rename(ziel, verlegt); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(verlegt, ziel); err != nil {
				t.Fatal(err)
			}
			if _, err := loadServerConfig(conf); err == nil {
				t.Fatal("Ziel in schreibbarem Ordner akzeptiert")
			}
		})
	}
}

// Der Betreiber muss sehen, welcher Eintrag die Regel verletzt und warum.
func TestTrustedFileMeldung(t *testing.T) {
	for _, tt := range []struct {
		name  string
		bauen func(b baum) (path, schuld string)
		grund string
	}{
		{"höherer Ordner weltschreibbar", func(b baum) (string, string) {
			b.datei("welt/bin/docker")
			b.ordner("welt", 0o777)
			return b.p("welt/bin/docker"), b.p("welt")
		}, "Schreibrecht"},
		{"Datei gruppenschreibbar", func(b baum) (string, string) {
			b.datei("bin/docker")
			if err := os.Chmod(b.p("bin/docker"), 0o720); err != nil {
				b.t.Fatal(err)
			}
			return b.p("bin/docker"), b.p("bin/docker")
		}, "Schreibrecht"},
		{"Ziel des Symlinks in schreibbarem Ordner", func(b baum) (string, string) {
			b.datei("welt/docker")
			b.ordner("welt", 0o777)
			b.link(b.p("welt/docker"), "bin/docker")
			return b.p("bin/docker"), b.p("welt")
		}, "Schreibrecht"},
		{"höherer Ordner gehört einem Fremden", func(b baum) (string, string) {
			b.datei("fremd/bin/docker")
			b.fremd("fremd")
			return b.p("fremd/bin/docker"), b.p("fremd")
		}, "Eigentümer"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path, schuld := tt.bauen(baum{t, t.TempDir()})
			err := trustedFile(path)
			if !errors.Is(err, client.ErrProtocol) {
				t.Fatalf("errors.Is(%v, ErrProtocol) = false", err)
			}
			for _, teil := range []string{strconv.Quote(schuld), tt.grund} {
				if !strings.Contains(err.Error(), teil) {
					t.Errorf("Meldung %q ohne %s", err, teil)
				}
			}
		})
	}
}

// Die Meldung muss den Betreiber erreichen: main() im Kindprozess, gelesen wird stderr.
func TestLinuxStartmeldungNenntPfad(t *testing.T) {
	if conf := os.Getenv("JNPT_TEST_KONFIG"); conf != "" {
		os.Args = []string{"jnpt-runner", os.Getenv("JNPT_TEST_BEFEHL"), "--config", conf}
		main()
		os.Exit(0)
	}
	if os.Geteuid() == 0 || os.Geteuid() == 65532 {
		t.Skip("der Läufer startet nicht als root")
	}
	conf, docker := rechteKonfig(t, 0o775, 0o644)
	for _, befehl := range []string{"run", "status", "pair"} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestLinuxStartmeldungNenntPfad$")
		cmd.Env = append(os.Environ(), "JNPT_TEST_KONFIG="+conf, "JNPT_TEST_BEFEHL="+befehl)
		var stderr strings.Builder
		cmd.Stderr = &stderr
		var exit *exec.ExitError
		if err := cmd.Run(); !errors.As(err, &exit) || exit.ExitCode() != 1 {
			t.Fatalf("%s: %v, stderr %q", befehl, err, stderr.String())
		}
		for _, teil := range []string{strconv.Quote(docker), "Schreibrecht"} {
			if !strings.Contains(stderr.String(), teil) {
				t.Errorf("%s: Startmeldung %q ohne %s", befehl, stderr.String(), teil)
			}
		}
	}
}
