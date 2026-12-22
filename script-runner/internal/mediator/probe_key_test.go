package mediator

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/januaport/januaport-plugins/script-runner/internal/contract"
)

// Der Probe-Schlüssel liegt im Schlüsselordner des Vermittlers und darf später
// kommen, fehlen oder wechseln (JanuaPort/januaport#2110).

// replaceKeyFile ersetzt die Datei so, wie das Gateway es tut: per Rename.
func replaceKeyFile(t *testing.T, path string, content []byte) {
	t.Helper()
	if err := os.WriteFile(path+".tmp", content, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".tmp", path); err != nil {
		t.Fatal(err)
	}
}

func publicKeyFile(pub ed25519.PublicKey) []byte {
	return []byte(base64.StdEncoding.EncodeToString(pub) + "\n")
}

// Der Vermittler läuft auch ohne Datei; sie wirkt ohne Neustart, sobald sie da ist.
func TestProbeKeyAppearingAfterStartNeedsNoRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "probe-grant.pub")
	e := newEnv(t, nil, func(c *Config) { c.ProbeKeyPath = path })
	count := func(line string) int { return strings.Count(e.logs.String(), line) }
	expect := func(missing, present, probe int) {
		t.Helper()
		for range 3 {
			e.m.refresh(context.Background())
		}
		if count("level=WARN msg=probe_key_missing") != missing || count("level=INFO msg=probe_key_present") != present {
			t.Fatalf("want %d missing and %d present lines: %s", missing, present, e.logs.String())
		}
		if got := storageMeta(t, e).Probe; got != probe {
			t.Fatalf("probe capability %d, want %d", got, probe)
		}
	}
	pub, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	expect(1, 0, 0)
	replaceKeyFile(t, path, publicKeyFile(pub))
	expect(1, 1, 1)
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	expect(2, 1, 0)
	// Eine ungültige Datei zählt wie eine fehlende: keine weitere Zeile.
	replaceKeyFile(t, path, []byte("secret-canary\n"))
	expect(2, 1, 0)
	replaceKeyFile(t, path, publicKeyFile(pub))
	expect(2, 2, 1)
	for _, leak := range []string{path, "secret-canary", strings.TrimSpace(string(publicKeyFile(pub)))} {
		if strings.Contains(e.logs.String(), leak) {
			t.Fatal("log echoes path or content")
		}
	}
}

// SEC A6: Schlüsselwechsel per Rename im laufenden Container. Die Freigabe des
// alten Schlüssels wird abgewiesen, die des neuen angenommen.
func TestProbeKeyReplacedByRenameAtMCP(t *testing.T) {
	r := newProbeRig(t)
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	replaceKeyFile(t, r.probeKeyPath, publicKeyFile(pub))
	assertEnd(t, r.call(t, probeName, r.grantFor(t, nil), nil), contract.EndRefused, contract.DetailPin)
	if len(r.requests()) != 0 {
		t.Fatal("old key still fetched a package")
	}
	r.answerOnce(t, "rotated", nil)
	assertEnd(t, r.call(t, probeName, r.signedGrant(t, priv, nil), nil), contract.EndOK, "")
}
