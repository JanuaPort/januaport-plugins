//go:build linux

package hygiene

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Sicherungsskripte der Box (JanuaPort/januaport#1785): Bricht ein Lauf ab,
// darf keine lokale Sicherung und kein halbes oder ungeprüftes Artefakt am
// Ziel liegen bleiben. Die Skripte laufen echt unter sh, nur ihre festen Orte
// und die Werkzeuge (docker, rclone, mountpoint) sind durch Attrappen ersetzt.

// sicherungLauf ist eine Testumgebung für ein Sicherungsskript.
type sicherungLauf struct {
	dir, lokal, bin string
}

func neuerSicherungLauf(t *testing.T) sicherungLauf {
	t.Helper()
	dir := t.TempDir()
	l := sicherungLauf{dir: dir, lokal: filepath.Join(dir, "lokal"), bin: filepath.Join(dir, "bin")}
	for _, d := range []string{l.lokal, l.bin} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// docker: legt die per --output genannte Sicherung (5 Bytes) im lokalen Ordner an.
	l.stub(t, "docker", `for a in "$@"; do last=$a; done
printf 'hallo' > "$STUB_LOKAL/$(basename "$last")"`)
	l.stub(t, "mountpoint", "exit 0")
	return l
}

func (l sicherungLauf) stub(t *testing.T, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(l.bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

// skript liest das Skript und ersetzt die festen Orte; fehlt einer, schlägt der Test fehl.
func (l sicherungLauf) skript(t *testing.T, pfad string, ersetze map[string]string) string {
	t.Helper()
	s := readFile(t, pfad)
	for alt, neu := range ersetze {
		if !strings.Contains(s, alt) {
			t.Fatalf("%s: %q nicht gefunden", pfad, alt)
		}
		s = strings.Replace(s, alt, neu, 1)
	}
	out := filepath.Join(l.dir, "skript.sh")
	if err := os.WriteFile(out, []byte(s), 0o700); err != nil {
		t.Fatal(err)
	}
	return out
}

func (l sicherungLauf) fuehreAus(t *testing.T, skript string, env ...string) (int, string) {
	t.Helper()
	cmd := exec.Command("sh", skript)
	cmd.Env = append([]string{"PATH=" + l.bin + ":/usr/bin:/bin", "STUB_LOKAL=" + l.lokal}, env...)
	out, err := cmd.CombinedOutput()
	if err == nil {
		return 0, string(out)
	}
	ee, ok := err.(*exec.ExitError)
	if !ok {
		t.Fatal(err)
	}
	return ee.ExitCode(), string(out)
}

// dateien listet die Namen in dir ohne die Markerdatei der Freigabe.
func dateien(t *testing.T, dir string) []string {
	t.Helper()
	es, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var namen []string
	for _, e := range es {
		if e.Name() != ".jnpt-freigabe" {
			namen = append(namen, e.Name())
		}
	}
	return namen
}

func TestSMBBackupCleansUpOnFailure(t *testing.T) {
	tests := []struct {
		name     string
		cp       string // Körper der cp-Attrappe
		wantExit int
		wantZiel int // Dateien auf der Freigabe danach
	}{
		{"Erfolg lässt das Artefakt auf der Freigabe", `/bin/cp "$@"`, 0, 1},
		{"Kopie bricht halb ab", `: > "$2"; exit 1`, 1, 0},
		{"Größe weicht ab", `: > "$2"`, 1, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := neuerSicherungLauf(t)
			freigabe := filepath.Join(l.dir, "freigabe")
			if err := os.MkdirAll(freigabe, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(freigabe, ".jnpt-freigabe"), nil, 0o644); err != nil {
				t.Fatal(err)
			}
			l.stub(t, "cp", tt.cp)
			s := l.skript(t, "../../../box/smb/jnpt-backup.sh", map[string]string{
				"ABLAGE=/srv/jnpt/sicherung":                                          "ABLAGE=" + freigabe,
				"LOKAL_AUF_HOST=/var/lib/docker/volumes/jnpt_jnpt-data/_data/backups": "LOKAL_AUF_HOST=" + l.lokal,
				`COMPOSE="docker compose -f /opt/jnpt/box/docker-compose.box.yml"`:    `COMPOSE="docker"`,
			})
			exit, out := l.fuehreAus(t, s)
			if exit != tt.wantExit {
				t.Fatalf("Exit %d, want %d; Ausgabe: %s", exit, tt.wantExit, out)
			}
			if got := dateien(t, freigabe); len(got) != tt.wantZiel {
				t.Errorf("Freigabe: %v, want %d Datei(en)", got, tt.wantZiel)
			}
			if got := dateien(t, l.lokal); len(got) != 0 {
				t.Errorf("lokal liegt noch: %v", got)
			}
		})
	}
}

func TestSharePointSicherungCleansUpOnFailure(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 fehlt")
	}
	if _, err := exec.LookPath("flock"); err != nil {
		t.Skip("flock fehlt")
	}
	tests := []struct {
		name       string
		copyto     string
		oben       string // Größe, die rclone lsjson meldet
		wantExit   int
		wantDelete string // Teilstring, der im rclone-deletefile-Protokoll stehen muss
	}{
		{"Erfolg", "ok", "5", 0, ""},
		{"Upload schlägt fehl", "fail", "5", 1, ".teil"},
		{"Größe oben weicht ab", "ok", "1", 1, ".jnpt-bkp"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := neuerSicherungLauf(t)
			conf := filepath.Join(l.dir, "rclone.conf")
			secret := filepath.Join(l.dir, "sicherung.secret")
			log := filepath.Join(l.dir, "deletefile.log")
			for p, inhalt := range map[string]string{conf: "[sicherung]\ntype = onedrive\n", secret: "geheim\n", log: ""} {
				if err := os.WriteFile(p, []byte(inhalt), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			l.stub(t, "rclone", `for a in "$@"; do last=$a; case $a in lsd|mkdir|copyto|moveto|lsjson|deletefile) sub=$a;; esac; done
case $sub in
copyto) [ "$STUB_COPYTO" = ok ] || exit 1 ;;
lsjson) case $last in *.jnpt-bkp) echo "[{\"Size\": $STUB_OBEN}]" ;; *) echo "[]" ;; esac ;;
deletefile) echo "$last" >> "$STUB_LOG" ;;
esac`)
			s := l.skript(t, "../../../box/sharepoint/jnpt-sicherung-sharepoint.sh", map[string]string{
				"export PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin": `export PATH="` + l.bin + `:/usr/bin:/bin"`,
				"CONF=/etc/jnpt/rclone/rclone-sicherung.conf":                              "CONF=" + conf,
				"SECRET=/etc/jnpt/rclone/sicherung.secret":                                 "SECRET=" + secret,
				"LOKAL_AUF_HOST=/var/lib/docker/volumes/jnpt_jnpt-data/_data/backups":      "LOKAL_AUF_HOST=" + l.lokal,
				`COMPOSE="docker compose -f /opt/jnpt/box/docker-compose.box.yml"`:         `COMPOSE="docker"`,
				"LOCK=/run/lock/jnpt-sicherung-sharepoint.lock":                            "LOCK=" + filepath.Join(l.dir, "lock"),
			})
			exit, out := l.fuehreAus(t, s, "STUB_COPYTO="+tt.copyto, "STUB_OBEN="+tt.oben, "STUB_LOG="+log)
			if exit != tt.wantExit {
				t.Fatalf("Exit %d, want %d; Ausgabe: %s", exit, tt.wantExit, out)
			}
			if got := dateien(t, l.lokal); len(got) != 0 {
				t.Errorf("lokal liegt noch: %v", got)
			}
			if got := readFile(t, log); !strings.Contains(got, tt.wantDelete) {
				t.Errorf("rclone deletefile-Protokoll %q enthält %q nicht", got, tt.wantDelete)
			}
		})
	}
}
