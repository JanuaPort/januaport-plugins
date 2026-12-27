package client

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"strings"
	"testing"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/testfixture"
	"github.com/januaport/januaport-plugins/laufkern/frame"
)

// sandboxHuelle legt Lock und Wheels in den Paketordner pakete/a/1 desselben
// Commits und baut die Hülle (JanuaPort/januaport#2224).
func sandboxHuelle(files map[string][]byte) (string, []byte) {
	repo := map[string][]byte{}
	for name, data := range files {
		if name == "requirements.lock" || strings.HasPrefix(name, "wheels/") {
			repo["pakete/a/1/"+name] = data
			continue
		}
		if name == "jnpt-desktop.yaml" {
			data = bytes.Replace(data, []byte("requirements: requirements.lock"), []byte("requirements: pakete/a/1/requirements.lock"), 1)
		}
		repo["demo/"+name] = data
	}
	r := testfixture.NewRepo(repo)
	return r.Commit, testfixture.Envelope(r.Bundle("demo"), r.Bundle("pakete/a/1"))
}

// Der ganze Linux-Weg: Fähigkeit melden, Hülle öffnen, Bibliotheken
// vorbereiten, Job ohne Paketdateien.
func TestPaketSandboxLauf(t *testing.T) {
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	dir := t.TempDir()
	t.Setenv("P4_CLI", dir)
	t.Setenv("P4_RUNTIME", "Podman")
	t.Setenv("P4_MODE", "ok")
	files := wheelFiles(t)
	hash := sum(files["requirements.lock"])
	cli := ExecDocker{Path: os.Args[0], prefix: []string{"-test.run=^TestSandboxCLI$", "--"}}
	r := sandboxProbe(t, cli, dir, "huelle", probeDigest, []byte("pass"), maps.Clone(files))
	if r.End != "ok" {
		t.Fatalf("%s/%s %q", r.End, r.Detail, r.Log)
	}
	data, err := os.ReadFile(dir + "/stdin")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := frame.Read(bytes.NewReader(data), frame.MaxJobFrame)
	if err != nil {
		t.Fatal(err)
	}
	var j frame.Job
	if json.Unmarshal(raw, &j) != nil || j.Libs != hash || len(j.Files) != 2 || j.Files[0].Path != "jnpt-desktop.yaml" || j.Files[1].Path != "main.py" {
		t.Fatal(string(raw))
	}
	if _, err = os.Stat(dir + "-libs/" + hash + "/demo/mod.py"); err != nil {
		t.Fatal("Bibliothek fehlt:", err)
	}
}

// Zwei Skripte auf demselben Paket nutzen denselben Eintrag im
// Bibliotheksspeicher; entpackt wird einmal.
func TestPaketGemeinsamerBibliothekseintrag(t *testing.T) {
	libsDir := t.TempDir() + "-libs"
	d := &DockerExecutor{LibsDir: libsDir}
	files := wheelFiles(t)
	var mounts []wheelMount
	var infos []os.FileInfo
	for _, script := range []string{"eins", "zwei"} {
		all := maps.Clone(files)
		all["main.py"] = []byte(script)
		all["jnpt-desktop.yaml"] = []byte("name: demo\ndescription: d\nentry: main.py\npython: python.zip\ninput_schema: {type: object}\ntools: []\ntimeout_s: 30\nrequirements: requirements.lock\n")
		commit, raw := sandboxHuelle(all)
		p := Pin{Pin: "demo", Algo: "sha256", Commit: commit, Path: "demo", DeclaredTools: []string{}, Sandbox: &Sandbox{Image: libsImage}}
		pkg, _, err := sandboxJob(raw, p, json.RawMessage(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		mount, release, err := d.prepareWheels(t.Context(), testCipher{}, pkg.wheels)
		if err != nil {
			t.Fatal(err)
		}
		release()
		mounts = append(mounts, mount)
		info, err := os.Stat(libsDir + "/" + mount.hash + "/demo/mod.py")
		if err != nil {
			t.Fatal(err)
		}
		infos = append(infos, info)
	}
	if mounts[0] != mounts[1] || !os.SameFile(infos[0], infos[1]) {
		t.Fatalf("zwei Einträge: %+v", mounts)
	}
	entries, err := os.ReadDir(libsDir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if len(names) != 2 || names[0] != mounts[0].hash || names[1] != mounts[0].hash+".seal" {
		t.Fatalf("libs: %v", names)
	}
}
