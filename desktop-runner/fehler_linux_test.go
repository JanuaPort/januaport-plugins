package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/client"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/platform"
)

func probeDatei(t *testing.T, path, inhalt string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(inhalt), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func probeKonfiguration(t *testing.T, neben bool, mode os.FileMode) (string, string) {
	t.Helper()
	if os.Geteuid() == 0 || os.Geteuid() == 65532 {
		t.Skip("Server-CLI erfordert Läufer-UID")
	}
	dir := t.TempDir()
	docker := filepath.Join(dir, "docker")
	probeDatei(t, docker, "#!/bin/sh\necho '{\"SecurityOptions\":[],\"ApiVersion\":\"1.41\"}'\n", 0700)
	parent := filepath.Join(dir, "privat")
	if err := os.Mkdir(parent, 0700); err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(parent, "state")
	if neben {
		dir = parent
	}
	cfg := filepath.Join(dir, "runner.json")
	probeDatei(t, cfg, fmt.Sprintf(`{"mode":"container","docker_path":%q,"state_dir":%q}`, docker, state), mode)
	return cfg, state
}

func TestLinuxElternordner(t *testing.T) {
	for _, tc := range []struct {
		name string
		mode os.FileMode
		exit int
	}{
		{"lesbar", 0644, 1}, {"Gruppe", 0640, 1}, {"privat", 0600, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, state := probeKonfiguration(t, true, tc.mode)
			got := probeCLI(t, "", tc.exit, "status", "--config", cfg)
			want := fmt.Sprintf("Konfiguration %q liegt im Elternordner des Zustands %q, dort sind nur eigene Dateien mit 0600 und eigene Ordner mit 0700 erlaubt.", cfg, state)
			if tc.exit != 0 && got != want {
				t.Errorf("Meldung: %s", got)
			}
		})
	}
}

func TestLinuxKopplungsfehler(t *testing.T) {
	const unbekannt = "Desktop-Läufer: Vorgang fehlgeschlagen (E1). unbekannter Fehler"
	const ungueltig = "Kopplungscode ungültig oder abgelaufen"
	const httpHinweis = ungueltig + "\nKlartext-HTTP nimmt der Kern nur über Loopback an; Läufer und Kern auf einem Host: HTTPS oder Host-Netz verwenden."
	const netz = "Kern nicht erreichbar: 127.0.0.1"
	const tlsFehler = "TLS-Prüfung fehlgeschlagen: "
	for _, tc := range []struct {
		name         string
		status       int
		klasse, want string
	}{
		{"unbekannt", 401, "unauthorized", httpHinweis},
		{"abgelaufen", 401, "unauthorized", httpHinweis},
		{"Format", 0, "", httpHinweis},
		{"HTTPS", 401, "unauthorized", ungueltig},
		{"DNS", 0, "", "Kern nicht erreichbar: kern.invalid"},
		{"Verbindung", 0, "", netz},
		{"Timeout", 0, "", netz},
		{"CA", 0, "", tlsFehler + "unbekannte Zertifizierungsstelle, Host 127.0.0.1"},
		{"Pin", 0, "", tlsFehler + "Fingerabdruck, Host 127.0.0.1"},
		{"abgelaufenesZertifikat", 0, "", tlsFehler + "Zertifikat abgelaufen, Host 127.0.0.1"},
		{"Zukunft", 0, "", "Uhr des Servers weicht ab: +1h0m0s"},
		{"Datum", 400, "bad_request", "Uhr des Servers weicht ab: -1h0m0s"},
		{"ohneMessung", 400, "bad_request", unbekannt},
		{"falscherStatus", 400, "unauthorized", unbekannt},
		{"fremdeKlasse", 401, probeCode, unbekannt},
		{"Rest", 500, "internal", unbekannt},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name == "Timeout" {
				t.Parallel()
			}
			cfg, state := probeKonfiguration(t, false, 0644)
			code := probeCode
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				if tc.name == "Timeout" {
					<-r.Context().Done()
					return
				}
				if tc.status == 0 {
					t.Error("unerlaubter HTTP-Aufruf")
					return
				}
				w.Header().Set("Cache-Control", "no-store")
				w.Header().Set("X-Test", "geheimerHeader")
				if tc.name == "Datum" || tc.name == "abgelaufen" {
					w.Header().Set("Date", time.Now().UTC().Add(-time.Hour).Format(http.TimeFormat))
				}
				if tc.name == "ohneMessung" {
					w.Header().Set("Date", "geheimerHeader")
				}
				w.WriteHeader(tc.status)
				_, _ = fmt.Fprintf(w, `{"error":{"class":%q,"message":%q}}`, tc.klasse, tc.name+" "+probeCode+" jnpt_geheim")
			})
			s := httptest.NewUnstartedServer(handler)
			defer s.Close()
			args := []string{"pair", "--config", cfg}
			switch tc.name {
			case "HTTPS", "CA", "Pin", "Zukunft", "abgelaufenesZertifikat":
				switch tc.name {
				case "Zukunft":
					s.TLS = probeTLS(t, time.Hour)
				case "abgelaufenesZertifikat":
					s.TLS = probeTLS(t, -2*time.Hour)
				}
				s.StartTLS()
				if tc.name == "HTTPS" {
					args = append(args, "--fingerprint", fmt.Sprintf("%x", sha256.Sum256(s.Certificate().Raw)))
				}
				if tc.name == "Pin" {
					args = append(args, "--fingerprint", strings.Repeat("0", 64))
				}
			default:
				s.Start()
			}
			url := s.URL
			switch tc.name {
			case "Format":
				code = "geheimeFehleingabe"
			case "DNS":
				url = "https://kern.invalid"
			case "Verbindung":
				s.Close()
			}
			got := probeCLI(t, code+"\n", 1, append(args, "--url", url)...)
			pruefeGeheimnisse(t, got, code)
			logs, err := filepath.Glob(filepath.Join(state, "runner.log*"))
			if err != nil {
				t.Fatal(err)
			}
			for _, p := range logs {
				b, err := os.ReadFile(p)
				if err != nil {
					t.Fatal(err)
				}
				pruefeGeheimnisse(t, string(b), code)
			}
			if got != tc.want {
				t.Errorf("Meldung %q statt %q", got, tc.want)
			}
		})
	}
}

func pruefeGeheimnisse(t *testing.T, text, code string) {
	t.Helper()
	for _, s := range []string{code, probeCode, "jnpt_geheim", "geheimerHeader", "ABCD-EFGH-JKMN"} {
		if strings.Contains(text, s) {
			t.Fatal("Geheimnis in Ausgabe oder Log")
		}
	}
}

func probeTLS(t *testing.T, beginn time.Duration) *tls.Config {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	von := time.Now().Add(beginn)
	cert := &x509.Certificate{
		SerialNumber: big.NewInt(1), NotBefore: von, NotAfter: von.Add(time.Hour),
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, pub, priv)
	if err != nil {
		t.Fatal(err)
	}
	return &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: priv}}}
}

func TestLinuxDienstSperre(t *testing.T) {
	cfg, state := probeKonfiguration(t, false, 0644)
	unlock, err := platform.LockFile(filepath.Join(filepath.Dir(state), "runner.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	for _, cmd := range []string{"status", "run", "pair"} {
		got := probeCLI(t, probeCode, 1, cmd, "--config", cfg)
		if got != "Zustand gesperrt: Ein anderer Läufer ist aktiv." {
			t.Errorf("%s: %q", cmd, got)
		}
	}
}

func TestLinuxStartdiagnose(t *testing.T) {
	for _, tc := range []struct{ name, host, want string }{
		{"Ordner", "", "Laufzeitordner nicht beschreibbar (XDG_RUNTIME_DIR)."},
		{"Podman", "CONTAINER_HOST", "Laufzeit-Socket nicht erreichbar (CONTAINER_HOST)."},
		{"Docker", "DOCKER_HOST", "Laufzeit-Socket nicht erreichbar (DOCKER_HOST)."},
		{"Zugang", "", "Container-Laufzeit nicht verfügbar oder Version nicht unterstützt."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, _ := probeKonfiguration(t, false, 0644)
			dir := filepath.Dir(cfg)
			probeDatei(t, filepath.Join(dir, "docker"), "#!/bin/sh\necho jnpt_geheim >&2\nexit 125\n", 0700)
			t.Setenv("CONTAINER_HOST", "")
			t.Setenv("DOCKER_HOST", "")
			t.Setenv("XDG_RUNTIME_DIR", dir)
			switch tc.name {
			case "Ordner":
				d := filepath.Join(dir, probeCode)
				if err := os.Mkdir(d, 0500); err != nil {
					t.Fatal(err)
				}
				t.Setenv("XDG_RUNTIME_DIR", d)
			case "Zugang":
				t.Setenv("CONTAINER_HOST", "ssh://user:jnpt_geheim@host")
			default:
				t.Setenv(tc.host, "unix://"+filepath.Join(dir, probeCode))
			}
			got := probeCLI(t, "", 1, "run", "--config", cfg)
			pruefeGeheimnisse(t, got, probeCode)
			if got != tc.want {
				t.Errorf("Start: %q", got)
			}
		})
	}
}

func TestLinuxReleaseVersion(t *testing.T) {
	cli := probeCLI
	soll := version
	if bin := os.Getenv("JNPT_RELEASE_BIN"); bin != "" {
		soll = os.Getenv("JNPT_RELEASE_VERSION")
		if soll == "" || os.Geteuid() == 0 || os.Geteuid() == 65532 {
			t.Fatal("Release-Version und Läufer-UID erforderlich")
		}
		cli = func(t *testing.T, stdin string, status int, args ...string) string {
			return probeProgramm(t, bin, stdin, status, args...)
		}
	}
	cfg, state := probeKonfiguration(t, false, 0644)
	probeDatei(t, filepath.Join(filepath.Dir(cfg), "docker"), `#!/bin/sh
[ "$1" = ps ] && exit 0
echo '{"SecurityOptions":[],"ApiVersion":"1.41"}'
`, 0700)
	wege := make(chan string, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wege <- r.URL.Path
		var body struct {
			Version string `json:"runner_version"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Version != soll {
			t.Errorf("%s: Version %q, erwartet %q (%v)", r.URL.Path, body.Version, soll, err)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(401)
		_, _ = io.WriteString(w, `{"error":{"class":"revoked"}}`)
	}))
	defer srv.Close()
	if got := cli(t, "", 0, "--version"); got != soll {
		t.Fatal(got)
	}
	cli(t, probeCode, 1, "pair", "--config", cfg, "--url", srv.URL)
	cipher, err := platform.NewFileIntegrity(state)
	if err != nil {
		t.Fatal(err)
	}
	st, err := client.OpenState(state, cipher)
	if err != nil {
		t.Fatal(err)
	}
	if err = st.Save("credential", client.Credential{Trust: client.Trust{URL: srv.URL}, Pubkey: make([]byte, 32), Token: "jnpt_test"}); err != nil {
		t.Fatal(err)
	}
	cli(t, "", 1, "run", "--config", cfg)
	if len(wege) != 2 || <-wege != "/api/device/v1/pair" || <-wege != "/api/device/v1/heartbeat" {
		t.Fatal("Pair oder Heartbeat fehlt")
	}
}

func TestBasisMeldung(t *testing.T) {
	cfg, _ := probeKonfiguration(t, false, 0644)
	dir := filepath.Dir(cfg)
	id := "sha256:" + strings.Repeat("a", 64)
	t.Setenv("BASIS_ID", id)
	probeDatei(t, filepath.Join(dir, "docker"), `#!/bin/sh
set -eu
case "$1 ${2-}" in
 "load ") cat >/dev/null; echo "$BASIS_ID" > "$0.tag" ;;
 "info "*|"version "*) echo '{"SecurityOptions":[],"ApiVersion":"1.41"}' ;;
 "image ls") if [ -f "$0.tag" ]; then cat "$0.tag"; fi ;;
 "image inspect") cat "$0.tag" ;;
 *) exit 1 ;;
esac
`, 0700)
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	data := `[{"RepoTags":["ghcr.io/januaport/script-runner:1.4.1"]}]`
	if err := tw.WriteHeader(&tar.Header{Name: "manifest.json", Size: int64(len(data)), Mode: 0600}); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(tw, data); err != nil || tw.Close() != nil || gz.Close() != nil {
		t.Fatal("Archiv")
	}
	probeDatei(t, dir+"/archiv", buf.String(), 0600)
	probeDatei(t, dir+"/basis", fmt.Sprintf(`{"index":%q,"config":%q,"tar_sha256":"%x","script_runner_version":"1.4.1","erstellt":"2026-12-20T00:00:00Z"}`, id, "sha256:"+strings.Repeat("b", 64), sha256.Sum256(buf.Bytes())), 0600)
	for _, want := range []string{"Basis-Image geladen und geprüft.", "Basis bereits vorhanden und geprüft, Archiv nicht geladen."} {
		got := probeCLI(t, "", 0, "image", "laden", dir+"/archiv", "--basis", dir+"/basis", "--config", cfg)
		if got != want {
			t.Fatalf("Ausgabe %q statt %q", got, want)
		}
	}
}
