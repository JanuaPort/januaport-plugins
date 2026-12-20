//go:build linux

package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/client"
)

func TestLinuxVersion(t *testing.T) {
	alt := version
	t.Cleanup(func() { version = alt })
	version = "0.91.73"
	var stdout strings.Builder
	if err := run([]string{"--version"}, &stdout); err != nil || stdout.String() != version+"\n" {
		t.Fatalf("--version: stdout=%q, Fehler=%v", stdout.String(), err)
	}
	for _, args := range [][]string{{"--version", "run"}, {"--version", "--config", "runner.json"}} {
		stdout.Reset()
		if err := run(args, &stdout); err != client.ErrProtocol || stdout.Len() != 0 {
			t.Fatalf("%v: stdout=%q, Fehler=%v", args, stdout.String(), err)
		}
	}
}

func TestLinuxKonfigurationUndDienst(t *testing.T) {
	// Ein echtes Programm im Temp-Ordner statt /usr/bin/docker: die Rechteprüfung (#1785) liest die Datei.
	docker := filepath.Join(t.TempDir(), "docker")
	if err := os.WriteFile(docker, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	good := `{"mode":"container","docker_path":"` + docker + `","state_dir":"/var/lib/jnpt-runner/state","secrets_dir":"/etc/jnpt-runner/secrets"}`
	for _, raw := range []string{good, strings.Replace(good, `"container"`, `"python"`, 1), strings.Replace(good, docker, `docker`, 1), strings.Replace(good, `/etc/jnpt-runner/secrets`, `/var/lib/jnpt-runner/state/secrets`, 1), strings.Replace(good, `/var/lib/jnpt-runner/state`, `/`, 1), strings.Replace(good, `"mode":`, `"unknown":1,"mode":`, 1), good + `{}`, strings.Replace(good, `/var/lib/jnpt-runner/state`, `/var/..`, 1)} {
		path := filepath.Join(t.TempDir(), "runner.json")
		os.WriteFile(path, []byte(raw), 0600)
		_, err := loadServerConfig(path)
		if (err == nil) != (raw == good) {
			t.Fatal(raw, err)
		}
	}
	b, e := os.ReadFile("systemd/jnpt-runner.service")
	if e != nil {
		t.Fatal(e)
	}
	for _, required := range []string{"MemoryMax=1G", "TasksMax=256", "User=jnpt-runner", "Group=jnpt-runner", "ProtectSystem=strict", "ProtectHome=read-only\n", "NoNewPrivileges=yes", "UMask=0077", "StateDirectoryMode=0700", "CapabilityBoundingSet=\n", "ReadWritePaths=/var/lib/jnpt-runner"} {
		if !strings.Contains(string(b), required) {
			t.Fatal("Diensthärtung fehlt", required)
		}
	}
	if os.Geteuid() == 0 {
		if runServer([]string{"run"}, io.Discard) != client.ErrProtocol {
			t.Fatal("Root-Läufer akzeptiert")
		}
	}
}

// runner.json und docker_path bestimmen, welches Programm der Läufer mit seinen
// Rechten startet (JanuaPort/januaport#1785): Sind sie für andere schreibbar oder
// gehören sie anderen als root oder dem Läufer, ist die Konfiguration abzuweisen.
func rechteKonfig(t *testing.T, dockerMode, configMode os.FileMode) (config, docker string) {
	t.Helper()
	dir := t.TempDir()
	docker = filepath.Join(dir, "docker")
	if err := os.WriteFile(docker, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(docker, dockerMode); err != nil {
		t.Fatal(err)
	}
	config = filepath.Join(dir, "runner.json")
	raw := `{"mode":"container","docker_path":"` + docker + `","state_dir":"/var/lib/jnpt-runner/state","secrets_dir":"/etc/jnpt-runner/secrets"}`
	if err := os.WriteFile(config, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(config, configMode); err != nil {
		t.Fatal(err)
	}
	return config, docker
}

func TestLinuxKonfigurationRechtepruefung(t *testing.T) {
	tests := []struct {
		name         string
		docker, conf os.FileMode
		wantErr      bool
	}{
		{"privat", 0o700, 0o600, false},
		{"lesbar für andere", 0o755, 0o644, false},
		{"runner.json gruppenschreibbar", 0o755, 0o620, true},
		{"runner.json weltschreibbar", 0o755, 0o666, true},
		{"docker gruppenschreibbar", 0o775, 0o600, true},
		{"docker weltschreibbar", 0o757, 0o600, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			conf, _ := rechteKonfig(t, tt.docker, tt.conf)
			_, err := loadServerConfig(conf)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestLinuxKonfigurationFremderEigentuemer(t *testing.T) {
	for _, welche := range []string{"runner.json", "docker"} {
		t.Run(welche, func(t *testing.T) {
			conf, docker := rechteKonfig(t, 0o755, 0o644)
			ziel := conf
			if welche == "docker" {
				ziel = docker
			}
			if err := os.Chown(ziel, os.Geteuid()+12345, -1); err != nil {
				t.Skipf("chown nicht möglich: %v", err)
			}
			if _, err := loadServerConfig(conf); err == nil {
				t.Fatal("fremder Eigentümer akzeptiert")
			}
		})
	}
}

func TestLinuxKonfigurationOrdnerFuerAndereSchreibbar(t *testing.T) {
	conf, _ := rechteKonfig(t, 0o755, 0o644)
	if err := os.Chmod(filepath.Dir(conf), 0o777); err != nil {
		t.Fatal(err)
	}
	if _, err := loadServerConfig(conf); err == nil {
		t.Fatal("schreibbarer Ordner akzeptiert: die Datei ließe sich ersetzen")
	}
}

func TestSandboxGrenzen(t *testing.T) {
	path, docker := rechteKonfig(t, 0700, 0600)
	b, err := os.ReadFile("systemd/runner.example.json")
	if err != nil {
		t.Fatal(err)
	}
	good := strings.Replace(string(b), "/usr/bin/docker", docker, 1)
	for _, key := range []string{"cpu_millis", "memory_bytes", "wall_s", "platte_bytes", "output_bytes"} {
		for _, v := range []string{"0", "-1", "null", "99999999999999"} {
			start := strings.Index(good, `"`+key+`": `)
			if start < 0 {
				t.Fatal(key)
			}
			start += len(key) + 4
			end := start + strings.IndexAny(good[start:], ",\n")
			if err := os.WriteFile(path, []byte(good[:start]+v+good[end:]), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := loadServerConfig(path); err == nil {
				t.Fatal(key, v)
			}
		}
	}
	if err := os.WriteFile(path, []byte(good), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadServerConfig(path); err != nil {
		t.Fatal(err)
	}
}

func TestWheelsKonfiguration(t *testing.T) {
	path, docker := rechteKonfig(t, 0700, 0600)
	for _, lib := range []string{"", "/srv/libs", "relativ", "/srv/private/state/libs", "/srv/private", "/srv/keys/libs", "/srv/x,y", "/srv/x:y", "/"} {
		data := "{\"mode\":\"container\",\"docker_path\":\"" + docker + "\",\"state_dir\":\"/srv/private/state\",\"secrets_dir\":\"/srv/keys\",\"libs_dir\":\"" + lib + "\"}"
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		c, err := loadServerConfig(path)
		switch lib {
		case "":
			if err != nil || c.LibsDir != "/srv/private-libs" {
				t.Fatal(c, err)
			}
		case "/srv/libs":
			if err != nil || c.LibsDir != lib {
				t.Fatal(c, err)
			}
		default:
			if err == nil {
				t.Fatal(lib)
			}
		}
	}
}
