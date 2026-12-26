package mediator

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/januaport/januaport-plugins/script-runner/internal/contract"
	"github.com/januaport/januaport-plugins/script-runner/internal/huelle"
	"github.com/januaport/januaport-plugins/script-runner/internal/huelle/huelletest"
)

// Geräte-Pins mit Bibliothekspaket (#2224, Lieferung B): Ein Git-Pin wird
// bereit, und die Paketroute liefert die Hülle nur an einen Läufer, der die
// Fähigkeit meldet.

const (
	goldenDevice = "../../../desktop-runner/contract/golden-paket"
	libsHeader   = "X-Jnpt-Bibliothekspaket"
	hullType     = "application/vnd.jnpt.gitobjects-paket.v2"
	bundleType   = "application/vnd.jnpt.gitobjects.v1"
	runtimeName  = "python-3.12.10-embed-amd64.zip"
)

const deviceManifestText = "name: demo\ndescription: Skript mit Bibliothekspaket.\nentry: main.py\n" +
	"python: " + runtimeName + "\ninput_schema:\n  type: object\ntools: []\ntimeout_s: 10\n" +
	"requirements: " + huelletest.DemoRef + "\n"

// deviceFiles sind die festen Eingaben der Geräte-Golden.
func deviceFiles() map[string]string {
	wheel := huelletest.DemoWheel()
	return map[string]string{
		huelletest.DemoPath + "/jnpt-desktop.yaml":                     deviceManifestText,
		huelletest.DemoPath + "/main.py":                               "import demo\nprint(demo.A)\n",
		huelletest.DemoPath + "/" + runtimeName:                        string(huelletest.Wheel(map[string]string{"python.exe": "stub\n"}, []string{"python.exe"})),
		huelletest.DemoPackage + "/requirements.lock":                  huelletest.Lock("demo", "1.0", wheel),
		huelletest.DemoPackage + "/wheels/" + huelletest.DemoWheelName: string(wheel),
	}
}

// deviceRepo legt files in ein echtes Repo mit der Autorenzeile der Golden.
func deviceRepo(t *testing.T, format string, files map[string]string, links map[string]string) *fixture {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git fehlt")
	}
	for _, who := range []string{"AUTHOR", "COMMITTER"} {
		t.Setenv("GIT_"+who+"_NAME", "Test")
		t.Setenv("GIT_"+who+"_EMAIL", "test@example.invalid")
		t.Setenv("GIT_"+who+"_DATE", "1793620800 +0000")
	}
	f := &fixture{t: t, work: t.TempDir(), store: t.TempDir()}
	f.git(f.work, "init", "-q", "--object-format="+format, ".")
	for p, content := range files {
		f.write(p, content)
	}
	for p, target := range links {
		if err := os.Symlink(target, filepath.Join(f.work, p)); err != nil {
			t.Fatal(err)
		}
	}
	f.git(f.work, "add", "-A")
	f.git(f.work, "-c", "commit.gpgsign=false", "commit", "-q", "-m", "Fixture")
	f.commit = f.git(f.work, "rev-parse", "HEAD")
	f.git(f.store, "init", "-q", "--bare", "--object-format="+format, "store.git")
	f.git(f.work, "push", "-q", filepath.Join(f.store, "store.git"), "HEAD:refs/heads/main")
	if err := os.MkdirAll(filepath.Join(f.store, "approved"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.store, "approved", f.commit), []byte("ssh://git@git.example.com/org/scripts.git"), 0o644); err != nil {
		t.Fatal(err)
	}
	return f
}

// deviceEnv startet den Vermittler mit einem Geräte-Pin name auf path.
func deviceEnv(t *testing.T, fx *fixture, name, path string) *env {
	t.Helper()
	e := newEnvFx(t, fx, nil)
	algo := "sha1"
	if len(fx.commit) == 64 {
		algo = "sha256"
	}
	e.writeDesktopRaw(fmt.Sprintf(`{"version":1,"repo_url":"ssh://git@git.example.com/org/scripts.git","pins":[{"name":%q,"commit":%q,"path":%q,"target_device":%q,"algo":%q}]}`,
		name, fx.commit, path, desktopDevice, algo))
	return e
}

// devicePackage ruft die Paketroute mit genau diesen Werten des
// Fähigkeitskopfs auf, ohne dass HTTP sie unterwegs kürzt.
func (e *env) devicePackage(path string, header []string) (int, http.Header, []byte) {
	e.t.Helper()
	r := httptest.NewRequest(http.MethodGet, "/desktop/package?commit="+e.fx.commit+"&path="+path, nil)
	r.Header.Set("Authorization", "Bearer "+testKey)
	if header != nil {
		r.Header[libsHeader] = header
	}
	w := httptest.NewRecorder()
	e.m.Handler().ServeHTTP(w, r)
	return w.Code, w.Header(), w.Body.Bytes()
}

// bundleObjects sind die Objektrahmen eines Bündels, ohne Reihenfolge.
func bundleObjects(t *testing.T, b []byte) []string {
	t.Helper()
	var frames []string
	for off := 4 + int(binary.BigEndian.Uint32(b)); off < len(b); {
		n := int(binary.BigEndian.Uint32(b[off:]))
		frames = append(frames, string(b[off+4:off+4+n]))
		off += 4 + n
	}
	slices.Sort(frames)
	return frames
}

// Die Hülle aus echtem git ist bei sha1 bytegleich zur Golden; bei sha256
// (Golden in der Speicherreihenfolge des Kerns) trägt sie dieselben Objekte.
func TestDevicePackagePinDeliversGoldenEnvelope(t *testing.T) {
	for _, format := range []string{"sha1", "sha256"} {
		t.Run(format, func(t *testing.T) {
			golden, err := os.ReadFile(filepath.Join(goldenDevice, "huelle_"+format+".bin"))
			if err != nil {
				t.Fatal(err)
			}
			e := deviceEnv(t, deviceRepo(t, format, deviceFiles(), nil), "demo", huelletest.DemoPath)
			e.waitDesktop("ready", "")
			p := e.desktopMeta()[0]
			if p["timeout_s"] != float64(10) || p["description"] != "Skript mit Bibliothekspaket." {
				t.Fatalf("Deklaration: %v", p)
			}
			status, header, body := e.devicePackage(huelletest.DemoPath, []string{"1"})
			if status != http.StatusOK || header.Get("Content-Type") != hullType || header.Get("Cache-Control") != "no-store" {
				t.Fatalf("%d %q", status, header.Get("Content-Type"))
			}
			if format == "sha1" && !bytes.Equal(body, golden) {
				t.Fatalf("Hülle weicht von der Golden ab (%d statt %d Bytes)", len(body), len(golden))
			}
			script, libs, err := huelle.Split(body)
			if err != nil {
				t.Fatal(err)
			}
			goldenScript, goldenLibs, err := huelle.Split(golden)
			if err != nil {
				t.Fatal(err)
			}
			for i, pair := range [][2][]byte{{script, goldenScript}, {libs, goldenLibs}} {
				if !slices.Equal(bundleObjects(t, pair[0]), bundleObjects(t, pair[1])) {
					t.Fatalf("Bündel %d: andere Objekte als die Golden", i)
				}
			}
			// Der Linux-Bibliotheksbau wird für Geräte nie aufgerufen.
			if n := e.m.libs.PreparedCount(); n != 0 || len(dirNames(t, e.libs)) != 0 {
				t.Fatalf("Bibliotheksbau: %d", n)
			}
		})
	}
}

// Genau ein Kopf mit dem Wert 1. Sonst gibt es für einen Verweis nichts,
// nie ein Bündel ohne Bibliotheken.
func TestDevicePackageCapabilityHeader(t *testing.T) {
	e := deviceEnv(t, deviceRepo(t, "sha1", deviceFiles(), nil), "demo", huelletest.DemoPath)
	e.waitDesktop("ready", "")
	for name, header := range map[string][]string{
		"fehlt": nil, "leer": {""}, "null": {"0"}, "Leerzeichen": {" 1"}, "doppelt": {"1", "1"},
		"zwei Werte": {"1", "0"}, "Liste": {"1, 1"}, "true": {"true"},
	} {
		t.Run(name, func(t *testing.T) {
			status, h, body := e.devicePackage(huelletest.DemoPath, header)
			if status != http.StatusNotFound || h.Get("Content-Type") != "application/json" || bytes.Contains(body, []byte("gitobjects")) {
				t.Fatalf("%d %q", status, h.Get("Content-Type"))
			}
		})
	}
	// Über echtes HTTP ohne Kopf, wie ein älterer Kern fragt.
	if status, _, _ := e.packageGet(e.fx.commit, huelletest.DemoPath, testKey); status != http.StatusNotFound {
		t.Fatalf("ohne Kopf: %d", status)
	}
}

// Ohne Verweis bleibt die Antwort bytegleich, mit und ohne Kopf.
func TestDevicePackageWithoutRefUnchanged(t *testing.T) {
	files := deviceFiles()
	files[huelletest.DemoPath+"/jnpt-desktop.yaml"] = strings.Replace(deviceManifestText, "requirements: "+huelletest.DemoRef+"\n", "", 1)
	e := deviceEnv(t, deviceRepo(t, "sha1", files, nil), "demo", huelletest.DemoPath)
	e.waitDesktop("ready", "")
	want, _, err := e.m.store.DesktopPackage(t.Context(), e.fx.commit, huelletest.DemoPath, "sha1")
	if err != nil {
		t.Fatal(err)
	}
	for _, header := range [][]string{nil, {"1"}, {"0"}, {"1", "1"}} {
		status, h, body := e.devicePackage(huelletest.DemoPath, header)
		if status != http.StatusOK || h.Get("Content-Type") != bundleType || !bytes.Equal(body, want) {
			t.Fatalf("Kopf %q: %d %q", header, status, h.Get("Content-Type"))
		}
	}
}

// Abweichungen sind ein invalid-Grund, nie eine Lieferung.
func TestDevicePackageRefReasons(t *testing.T) {
	lock := huelletest.Lock("demo", "1.0", huelletest.DemoWheel())
	const script, pkg = huelletest.DemoPath, huelletest.DemoPackage
	ref := func(to string) string { return strings.Replace(deviceManifestText, huelletest.DemoRef, to, 1) }
	for name, tc := range map[string]struct {
		change func(map[string]string)
		links  map[string]string
		reason string
	}{
		"eigenes Lock":  {change: func(f map[string]string) { f[script+"/requirements.lock"] = lock }, reason: contract.ReasonLibsInvalid},
		"wheels Ordner": {change: func(f map[string]string) { f[script+"/wheels/x-1.0-py3-none-any.whl"] = "x" }, reason: contract.ReasonLibsInvalid},
		"wheels Datei":  {change: func(f map[string]string) { f[script+"/wheels"] = "x" }, reason: contract.ReasonLibsInvalid},
		"Zusatzdatei":   {change: func(f map[string]string) { f[pkg+"/README.md"] = "x" }, reason: contract.ReasonLibsInvalid},
		"Unterordner":   {change: func(f map[string]string) { f[pkg+"/wheels/a/b.whl"] = "x" }, reason: contract.ReasonLibsInvalid},
		"kein Wheel":    {change: func(f map[string]string) { f[pkg+"/wheels/a.tar.gz"] = "x" }, reason: contract.ReasonLibsInvalid},
		"ohne Lock":     {change: func(f map[string]string) { delete(f, pkg+"/requirements.lock") }, reason: contract.ReasonLibsInvalid},
		"Paket fehlt": {change: func(f map[string]string) {
			f[script+"/jnpt-desktop.yaml"] = ref("pakete/auswertung/4/requirements.lock")
		}, reason: contract.ReasonLibsInvalid},
		"führende Null": {change: func(f map[string]string) {
			f[script+"/jnpt-desktop.yaml"] = ref("pakete/auswertung/03/requirements.lock")
		}, reason: contract.ReasonManifestInvalid},
		"Großschreibung": {change: func(f map[string]string) {
			f[script+"/jnpt-desktop.yaml"] = ref("Pakete/auswertung/3/requirements.lock")
		}, reason: contract.ReasonManifestInvalid},
		"Symlink im Paket":   {links: map[string]string{pkg + "/wheels/link-1.0-py3-none-any.whl": "/etc/passwd"}, reason: contract.ReasonSymlink},
		"Kollision im Paket": {change: func(f map[string]string) { f[pkg+"/wheels/DEMO-1.0-py3-none-any.whl"] = "x" }, reason: contract.ReasonBadPath},
	} {
		t.Run(name, func(t *testing.T) {
			files := deviceFiles()
			if tc.change != nil {
				tc.change(files)
			}
			e := deviceEnv(t, deviceRepo(t, "sha1", files, tc.links), "demo", script)
			e.waitDesktop(contract.StateInvalid, tc.reason)
			if got := mustJSON(e.desktopMeta()[0]["declared_tools"]); got != "[]" {
				t.Fatalf("ungültiger Pin deklariert %s", got)
			}
			for _, header := range [][]string{nil, {"1"}} {
				if status, _, _ := e.devicePackage(script, header); status != http.StatusNotFound {
					t.Fatalf("Kopf %q: %d", header, status)
				}
			}
		})
	}
}

// Liegt der Paketordner im Skriptordner, kämen Paketdateien in den
// Skriptbaum.
func TestDevicePackageInsideScriptFolderIsRefused(t *testing.T) {
	files := deviceFiles()
	for _, name := range []string{"jnpt-desktop.yaml", "main.py", runtimeName} {
		files["pakete/"+name] = files[huelletest.DemoPath+"/"+name]
	}
	e := deviceEnv(t, deviceRepo(t, "sha1", files, nil), "demo", "pakete")
	e.waitDesktop(contract.StateInvalid, contract.ReasonLibsInvalid)
	if status, _, _ := e.devicePackage("pakete", []string{"1"}); status != http.StatusNotFound {
		t.Fatalf("%d", status)
	}
}

// Jedes Bündel für sich passt, die Hülle nicht: nie mehr als 128 MiB.
func TestDevicePackageEnvelopeLimit(t *testing.T) {
	files := deviceFiles()
	files[huelletest.DemoPackage+"/wheels/"+huelletest.DemoWheelName] = strings.Repeat("x", huelle.MaxBytes-1200)
	e := deviceEnv(t, deviceRepo(t, "sha1", files, nil), "demo", huelletest.DemoPath)
	waitUntil(t, 60*time.Second, "Pin bewertet", func() bool {
		p := e.desktopMeta()
		return len(p) == 1 && p[0]["state"] != "pending"
	})
	if p := e.desktopMeta()[0]; p["state"] != contract.StateInvalid || p["reason"] != contract.ReasonLibsTooLarge {
		t.Fatalf("%v/%v", p["state"], p["reason"])
	}
	// Das Lock ist gelesen, also nennt auch der zu große Pin sein Paket.
	if p := e.desktopMeta()[0]; p["package"] == nil {
		t.Fatalf("package fehlt: %v", p)
	}
	status, _, body := e.devicePackage(huelletest.DemoPath, []string{"1"})
	if status != http.StatusRequestEntityTooLarge || len(body) > 1024 {
		t.Fatalf("%d (%d Bytes)", status, len(body))
	}
}

// Die Freigabe wird nach dem Lesen beider Ordner noch einmal geprüft.
func TestDevicePackageRevocationDuringPackageRead(t *testing.T) {
	e := deviceEnv(t, deviceRepo(t, "sha1", deviceFiles(), nil), "demo", huelletest.DemoPath)
	e.waitDesktop("ready", "")
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	gate := t.TempDir()
	count, entered, proceed := filepath.Join(gate, "count"), filepath.Join(gate, "entered"), filepath.Join(gate, "proceed")
	// Der dritte Objektleser der Anfrage liest das Paketbündel.
	wrapper := "#!/bin/sh\ncase \"$*\" in *\"cat-file --batch\"*) echo x >> '" + count + "'; if [ $(wc -l < '" + count + "') -ge 3 ]; then touch '" + entered + "'; while [ ! -e '" + proceed + "' ]; do sleep 0.01; done; fi;; esac\nexec '" + realGit + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(gate, "git"), []byte(wrapper), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", gate+string(os.PathListSeparator)+os.Getenv("PATH"))
	done := make(chan int, 1)
	go func() {
		r, _ := http.NewRequest("GET", e.srv.URL+"/desktop/package?commit="+e.fx.commit+"&path="+huelletest.DemoPath, nil)
		r.Header.Set("Authorization", "Bearer "+testKey)
		r.Header.Set(libsHeader, "1")
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			done <- 0
			return
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		done <- resp.StatusCode
	}()
	defer func() { _ = os.WriteFile(proceed, nil, 0o600) }()
	waitUntil(t, 5*time.Second, "Paket wird gelesen", func() bool { _, err := os.Stat(entered); return err == nil })
	if err := os.Remove(filepath.Join(e.fx.store, "approved", e.fx.commit)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(proceed, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	select {
	case status := <-done:
		if status != http.StatusNotFound {
			t.Fatalf("Entzug während des Lesens: %d", status)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Anfrage endet nicht")
	}
}

// Mit Verweis meldet der Geräte-Pin dieselben Paketangaben wie ein Skript-Pin,
// sobald das Lock gelesen ist; ohne Verweis fehlt das Feld.
func TestDevicePackagePinMetadataPackage(t *testing.T) {
	lock := huelletest.Lock("demo", "1.0", huelletest.DemoWheel())
	want := map[string]any{"name": "auswertung", "number": float64(3), "lock_sha256": fmt.Sprintf("%x", sha256.Sum256([]byte(lock)))}
	without := strings.Replace(deviceManifestText, "requirements: "+huelletest.DemoRef+"\n", "", 1)
	for _, tc := range []struct {
		name, path, content, state string
		fields                     int
	}{
		{name: "mit Verweis", state: contract.StateReady, fields: 11},
		{name: "ohne Verweis", path: huelletest.DemoPath + "/jnpt-desktop.yaml", content: without, state: contract.StateReady, fields: 10},
		{name: "Lock nicht gelesen", path: huelletest.DemoPackage + "/zusatz.txt", content: "x", state: contract.StateInvalid, fields: 10},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := deviceFiles()
			if tc.path != "" {
				files[tc.path] = tc.content
			}
			e := deviceEnv(t, deviceRepo(t, "sha1", files, nil), "demo", huelletest.DemoPath)
			e.waitDesktop(tc.state, "")
			meta := e.desktopMeta()[0]
			if len(meta) != tc.fields {
				t.Fatalf("%d Felder: %v", len(meta), meta)
			}
			if got := meta["package"]; tc.fields == 11 && !reflect.DeepEqual(got, want) || tc.fields == 10 && got != nil {
				t.Fatalf("package = %v", got)
			}
		})
	}
}
