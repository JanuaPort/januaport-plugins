//go:build docker

package probe

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

// Probelauf (JanuaPort/januaport#1839, SEC L1, L8): Der Vermittler sieht den
// öffentlichen Prüfschlüssel der Probe-Freigabe als einzelne Datei, nur lesend,
// und sonst nichts aus dem Ordner des Deploy-Keys. Sandbox und Abholer-Ordner
// bekommen die Datei nicht.
//
// Die ausgelieferte Compose bindet einen festen Host-Pfad
// (/run/jnpt/plugins/script-runner-git/probe-grant.pub). Den gibt es auf einem
// Testrechner nicht; die Überlagerung compose.probe.yml ersetzt NUR die Quelle
// durch P2_PROBE_KEY_FILE (Standard /dev/null). Ziel und :ro bleiben die der
// Compose. setup() legt die Datei in einem Wegwerf-Volume an und setzt die Variable.

var probeKeyVolume = prefix + "-probe-grant"

// prepareProbeKey legt einen gültigen öffentlichen Schlüssel in einem Volume an
// und trägt dessen Host-Pfad als P2_PROBE_KEY_FILE ein (vor jedem compose up).
func prepareProbeKey() error {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	_, _ = run("docker", "volume", "rm", "-f", probeKeyVolume)
	if out, err := run("docker", "volume", "create", probeKeyVolume); err != nil {
		return fmt.Errorf("volume create: %v %s", err, out)
	}
	if err = seed(probeKeyVolume, "probe-grant.pub", base64.StdEncoding.EncodeToString(pub)+"\n"); err != nil {
		return err
	}
	out, err := run("docker", "volume", "inspect", "-f", "{{.Mountpoint}}", probeKeyVolume)
	if err != nil || strings.TrimSpace(out) == "" {
		return fmt.Errorf("volume inspect: %v %s", err, out)
	}
	return os.Setenv("P2_PROBE_KEY_FILE", strings.TrimSpace(out)+"/probe-grant.pub")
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

func TestProbeGrantKeyIsOneReadOnlyFileForTheMediatorOnly(t *testing.T) {
	const target = "/run/jnpt/probe-grant.pub"
	mediator := project + "-script-runner-1"
	var found []dockerMount
	for _, m := range mountsOf(t, mediator) {
		if m.Destination == target {
			found = append(found, m)
		}
		// Weder der Ordner des Deploy-Keys noch runner-pins.pub sind eingehängt (B3).
		if strings.HasPrefix(m.Destination, "/run/jnpt/plugins/script-runner-git") || strings.Contains(m.Destination, "runner-pins.pub") || strings.Contains(m.Source, "runner-pins.pub") {
			t.Fatalf("mediator mounts deploy-key material: %+v", m)
		}
	}
	if len(found) != 1 || found[0].Type != "bind" || found[0].RW {
		t.Fatalf("probe key mount: %+v (want exactly one read-only bind)", found)
	}
	sh := func(script string) error {
		_, err := run("docker", "exec", mediator, "sh", "-c", script)
		return err
	}
	// Der Vermittler liest die Datei, sieht aber den Ordner des Deploy-Keys nicht.
	if err := sh("test -s " + target + " && test ! -e /run/jnpt/plugins/script-runner-git && test ! -e /run/jnpt/plugins/script-runner-git/runner-pins.pub && test ! -e /run/jnpt/plugins/script-runner-git/runtime-key"); err != nil {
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
	// Sandbox und Abholer bekommen die Datei nicht.
	for _, svc := range []string{"-script-runner-sandbox-1", "-script-runner-fetcher-1"} {
		for _, m := range mountsOf(t, project+svc) {
			if m.Destination == target || strings.Contains(m.Source, "probe-grant") {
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
