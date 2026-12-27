package client

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"reflect"
	"testing"
)

func (im sandboxTestImage) manifest(t *testing.T) []byte {
	t.Helper()
	raw := golden6(t)
	if im.version == 7 {
		var err error
		raw, err = os.ReadFile("../../contract/golden-v7/manifest_sandbox_v7_canonical.bin")
		if err != nil {
			t.Fatal(err)
		}
	}
	start := bytes.Index(raw, []byte(`"sandbox":{`))
	if start < 0 {
		t.Fatal("Sandbox fehlt")
	}
	end := bytes.IndexByte(raw[start:], '}')
	if end < 0 {
		t.Fatal("Sandbox unvollständig")
	}
	pin := map[string]string{"image": im.index}
	if im.config != "" {
		pin["config"] = im.config
	}
	raw = bytes.Replace(raw, raw[start:start+end+1], append([]byte(`"sandbox":`), encode(pin)...), 1)
	return raw
}

func TestSandboxConfigGolden(t *testing.T) {
	raw, err := os.ReadFile("../../contract/golden-v7/manifest_sandbox_v7_canonical.bin")
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprintf("%x", sha256.Sum256(raw)); got != "f9511c1de0e7933c923be8b0f941b5d1c0b88b03b6e6d8ecc026b212990ab6f2" {
		t.Fatal(got)
	}
	m, err := ParseManifest(raw)
	if err != nil || !bytes.Contains(encode(m.Pins[0].Sandbox), []byte(`"config":"sha256:`)) {
		t.Fatal("Config fehlt", err)
	}
}

func TestOhneBaseDigest(t *testing.T) {
	if _, ok := reflect.TypeOf(DockerExecutor{}).FieldByName("BaseDigest"); ok {
		t.Fatal("BaseDigest am Executor")
	}
}

func TestSandboxConfigDigest(t *testing.T) {
	for _, tc := range []struct {
		name       string
		version    int
		config, id string
		refused    bool
	}{
		{"v7Config", 7, probeImageID, probeImageID, false},
		{"v7Index", 7, probeImageID, probeDigest, false},
		{"v7Fremd", 7, besenID("e"), probeImageID, true},
		// Podman nennt nie den Index als ID. Ohne signierte Config zählt der
		// freigegebene Digest in den RepoDigests (#2251).
		{"v7Ohne", 7, "", probeImageID, false},
		{"v7OhneIndex", 7, "", probeDigest, false},
		{"v6Config", 6, probeImageID, probeImageID, false},
		{"v6IndexMitConfig", 6, probeImageID, probeDigest, false},
		{"v6Ohne", 6, "", probeImageID, false},
		{"v6Index", 6, "", probeDigest, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("GORACE", "atexit_sleep_ms=0")
			t.Setenv("P4_CLI", dir)
			t.Setenv("P4_MODE", "ok")
			t.Setenv("P4_IMAGE_ID", tc.id)
			// Auch eine lokal passende Betreiberdatei darf keine ID freigeben.
			if err := os.WriteFile(dir+"/basis.json", fmt.Appendf(nil, `{"index":%q,"config":%q}`, probeDigest, tc.id), 0600); err != nil {
				t.Fatal(err)
			}
			cli := ExecDocker{Path: os.Args[0], prefix: []string{"-test.run=^TestSandboxCLI$", "--"}}
			im := sandboxTestImage{tc.version, probeDigest, tc.config, tc.id, tc.refused}
			r := sandboxProbeImage(t, &DockerExecutor{CLI: cli}, dir, "ok", im, []byte("pass"))
			inspect, err := os.ReadFile(dir + "/image")
			if err != nil || !bytes.Equal(inspect, encode([]string{"image", "inspect", "--format", "{{.Id}} {{.RepoDigests}}", probeRepo + "@" + probeDigest})) {
				t.Fatal("inspect", string(inspect), err)
			}
			args, err := os.ReadFile(dir + "/args")
			if tc.refused {
				if r.End != "refused" || r.Detail != "runtime" || r.Log != "Lokales Image passt nicht zum freigegebenen Digest" || !os.IsNotExist(err) {
					t.Fatalf("%s/%s run=%s", r.End, r.Detail, args)
				}
			} else if err != nil || r.End != "ok" || !bytes.Contains(args, fmt.Appendf(nil, `"--pull","never",%q,"guard"`, tc.id)) {
				t.Fatalf("%s/%s run=%s", r.End, r.Detail, args)
			}
		})
	}
}
