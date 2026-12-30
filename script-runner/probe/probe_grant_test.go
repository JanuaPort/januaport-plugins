//go:build docker

package probe

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
)

// Probelauf (JanuaPort/januaport#1839, #2110): Der Vermittler liest den
// öffentlichen Prüfschlüssel der Probe-Freigabe aus seinem eigenen, nur lesend
// eingehängten Schlüsselordner. Aus dem Ordner des Deploy-Keys bekommt er
// nichts, Sandbox und Abholer sehen die Datei nicht.

// seedProbeKey legt einen gültigen öffentlichen Schlüssel in den laufenden
// Stack, so wie der Materialisierer des Gateways.
func seedProbeKey() error {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	return seed(project+"_probe-keys", "probe-grant.pub", base64.StdEncoding.EncodeToString(pub)+"\n")
}

type dockerMount struct {
	Type        string
	Source      string
	Destination string
	RW          bool
}

func mountsOf(t *testing.T, container string) []dockerMount {
	t.Helper()
	var ms []dockerMount
	if err := json.Unmarshal([]byte(must(t, "docker", "inspect", "--format", "{{json .Mounts}}", container)), &ms); err != nil {
		t.Fatal(err)
	}
	return ms
}

func TestProbeGrantKeyComesFromTheMediatorKeyFolder(t *testing.T) {
	const (
		dir    = "/run/jnpt/plugins/script-runner"
		target = dir + "/probe-grant.pub"
	)
	mediator := project + "-script-runner-1"
	var found []dockerMount
	for _, m := range mountsOf(t, mediator) {
		if m.Destination == dir {
			found = append(found, m)
		}
		// Weder der Ordner des Deploy-Keys noch eine Datei daraus ist eingehängt.
		if strings.HasPrefix(m.Destination, "/run/jnpt/plugins/script-runner-git") || strings.Contains(m.Source, "runner-pins.pub") || strings.Contains(m.Source, "probe-grant") {
			t.Fatalf("mediator mounts deploy-key material or a single key file: %+v", m)
		}
	}
	if len(found) != 1 || found[0].RW {
		t.Fatalf("key folder mount: %+v (want exactly one read-only mount)", found)
	}
	sh := func(script string) error {
		_, err := run("docker", "exec", mediator, "sh", "-c", script)
		return err
	}
	if err := sh("test -s " + target + " && test ! -e /run/jnpt/plugins/script-runner-git"); err != nil {
		t.Fatalf("mediator view of the key files: %v", err)
	}
	// Nur lesend: Anhängen, Überschreiben, Löschen und Umbenennen scheitern.
	for _, script := range []string{": >> " + target, "echo x > " + target, "rm -f " + target, "mv " + target + " " + target + ".x"} {
		if err := sh(script); err == nil {
			t.Fatalf("write access to the probe key succeeded: %s", script)
		}
	}
	if err := sh("test -s " + target); err != nil {
		t.Fatal("probe key changed or vanished")
	}
	// Sandbox und Abholer bekommen den Ordner nicht.
	for _, svc := range append([]string{"script-runner-fetcher"}, sandboxDienste...) {
		for _, m := range mountsOf(t, project+"-"+svc+"-1") {
			if m.Destination == dir || strings.Contains(m.Source, "probe-grant") {
				t.Fatalf("%s mounts the probe key: %+v", svc, m)
			}
		}
	}
	// Mit gültigem Schlüssel meldet der Läufer die Fähigkeit (L7).
	res, err := listTools(project)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(res.Meta)
	if !strings.Contains(string(b), `"probe":1`) {
		t.Fatalf("probe capability missing: %s", b)
	}
}
