package client

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/testfixture"
	"github.com/januaport/januaport-plugins/laufkern"
	"github.com/januaport/januaport-plugins/laufkern/frame"
)

func golden6(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("../../contract/golden-v6/manifest_sandbox_canonical.bin")
	if err != nil {
		t.Fatal(err)
	}
	return b
}
func TestSandboxGolden(t *testing.T) {
	b := golden6(t)
	m, err := ParseManifest(b)
	if err != nil || m.Contract != 6 || len(m.Pins) != 2 || !validContainerPin(m.Pins[1]) {
		t.Fatal(err)
	}
	for _, bad := range []string{strings.Replace(string(b), "sha256:b", "latest:b", 1), strings.Replace(string(b), `"contract":6`, `"contract":2`, 1), strings.Replace(string(b), `"path":"demo"`, `"path":"../demo"`, 1)} {
		if _, err := ParseManifest([]byte(bad)); err == nil {
			t.Fatal(bad)
		}
	}
}

const probeDigest = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
const probeRepo = "ghcr.io/januaport/script-runner"
const probeID = "11111111-1111-4111-8111-111111111111"

// Das Testprogramm ist die CLI am echten exec-Adapter. Es liest jeden
// stdin-Rahmen vollständig, bevor es den nächsten schreibt.
func TestSandboxCLI(t *testing.T) {
	dir := os.Getenv("P4_CLI")
	if dir == "" {
		return
	}
	mode := os.Getenv("P4_MODE")
	args := os.Args[slices.Index(os.Args, "--")+1:]
	switch args[0] {
	case "info":
		if mode == "rootful" {
			fmt.Print(`{"SecurityOptions":[]}`)
		} else {
			fmt.Print(`{"SecurityOptions":["name=rootless"]}`)
		}
	case "version":
		fmt.Print(`{"ApiVersion":"1.45"}`)
	case "pull":
		os.WriteFile(dir+"/pull", encode(args), 0600)
	case "image":
		fmt.Print(probeRepo + "@" + probeDigest)
	case "inspect":
		fmt.Print(mode == "oom")
	case "kill", "rm":
		os.WriteFile(dir+"/"+args[0], encode(args), 0600)
	case "run":
		os.WriteFile(dir+"/args", encode(args), 0600)
		hello := frame.Hello{Type: "hello", Instance: "probe", Isolation: "standard", Profile: "jnpt", Seccomp: 2}
		if mode == "profil" {
			hello.Profile = "other"
		}
		if mode == "seccomp" {
			hello.Seccomp = 1
		}
		frame.Write(os.Stdout, hello)
		f, _ := os.Create(dir + "/stdin")
		read := func() {
			if _, err := frame.Read(io.TeeReader(os.Stdin, f), frame.MaxJobFrame); err != nil {
				os.Exit(1)
			}
		}
		read()
		exit := frame.Exited{Type: "exited"}
		switch mode {
		case "wall":
			time.Sleep(10 * time.Second)
		case "oom", "eof":
			os.Exit(137)
		case "kind":
			exit.Signal = 9
			exit.Code = -1
		case "platte":
			exit.Code = 1
			exit.ErrorType = "OSError"
			frame.Write(os.Stdout, frame.Log{Type: "log", Data: "ENOSPC"})
		case "gross":
			binary.Write(os.Stdout, binary.BigEndian, uint32(frame.MaxFromSandbox+1))
			time.Sleep(10 * time.Second)
		case "output":
			frame.Write(os.Stdout, frame.Output{Type: "output", Data: strings.Repeat("x", 1<<20)})
			frame.Write(os.Stdout, frame.Output{Type: "output", Data: "!"})
		case "token", "job_id":
			frame.Write(os.Stdout, map[string]any{"type": "tool_call", "id": 1, "name": "erp_list", "arguments": map[string]any{}, mode: "fremd"})
		default:
			name, arg := "erp_list", "ok"
			switch mode {
			case "name":
				name = "--privileged"
			case "fremd":
				name = "other"
			case "pfad":
				arg = "../"
			case "flag":
				arg = "--privileged"
			}
			frame.Write(os.Stdout, frame.ToolCall{Type: "tool_call", ID: 1, Name: name, Arguments: encode(map[string]string{"x": arg})})
			read()
			frame.Write(os.Stdout, frame.Log{Type: "log", Data: strings.Repeat("a", 70000)})
		}
		frame.Write(os.Stdout, exit)
	}
	os.Exit(0)
}

func TestSandboxAdapter(t *testing.T) {
	for _, tc := range []struct{ mode, end, detail string }{
		{"ok", "ok", ""}, {"profil", "refused", "runtime"}, {"seccomp", "refused", "runtime"}, {"rootful", "refused", "runtime"}, {"hash", "refused", "state"}, {"gross", "limit", "frame"}, {"output", "limit", "output"}, {"oom", "limit", "memory"}, {"kind", "limit", "memory"}, {"eof", "limit", "sandbox_lost"}, {"platte", "error", ""}, {"wall", "limit", "wall"}, {"token", "limit", "frame"}, {"job_id", "limit", "frame"}, {"name", "ok", ""}, {"pfad", "ok", ""}, {"flag", "ok", ""}, {"fremd", "ok", ""}, {"redirect", "ok", ""},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("P4_CLI", dir)
			t.Setenv("P4_MODE", tc.mode)
			cli := ExecDocker{Path: os.Args[0], prefix: []string{"-test.run=^TestSandboxCLI$", "--"}}
			r := sandboxProbe(t, cli, dir, tc.mode, probeDigest, []byte("pass"))
			if r.End != tc.end || r.Detail != tc.detail {
				t.Fatalf("%s/%s", r.End, r.Detail)
			}
			args, _ := os.ReadFile(dir + "/args")
			if tc.mode == "hash" || tc.mode == "rootful" {
				if len(args) != 0 || tc.mode == "rootful" && !strings.Contains(r.Log, "rootless") {
					t.Fatal("Start oder fehlender Hinweis")
				}
				return
			}
			profile := filepath.Join(dir, "jnpt-seccomp.json")
			b, err := os.ReadFile(profile)
			fi, _ := os.Stat(profile)
			if err != nil || string(b) != laufkern.JNPT() || fi.Mode().Perm() != 0600 {
				t.Fatal("Profil", err)
			}
			name := containerName(probeID)
			want := []string{"run", "--rm", "-i", "--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges", "--security-opt", "seccomp=" + profile, "--user", "65532", "--network", "none", "--pids-limit", "128", "--cpus", "1.000", "--memory", "335544320", "--memory-swap", "335544320", "--tmpfs", "/work:size=67108864,noexec,nosuid,nodev,mode=0700,uid=65532,gid=65532", "--label", "ai.januaport.run=" + probeID, "--log-driver", "none", "--name", name, "--pull", "never", probeRepo + "@" + probeDigest, "guard", "--kanal", "stdio"}
			pull, _ := os.ReadFile(dir + "/pull")
			if !bytes.Equal(args, encode(want)) || !bytes.Equal(pull, encode([]string{"pull", probeRepo + "@" + probeDigest})) {
				t.Fatal(string(args), string(pull))
			}
			for _, op := range []string{"kill", "rm"} {
				if _, err := os.Stat(dir + "/" + op); err != nil {
					t.Fatal(err)
				}
			}
			stdin, _ := os.ReadFile(dir + "/stdin")
			if bytes.Contains(stdin, []byte("RUN_SECRET")) || bytes.Contains(stdin, []byte("jnpt_synthetic")) {
				t.Fatal("Token auf stdin")
			}
			if tc.mode == "profil" || tc.mode == "seccomp" {
				if len(stdin) > 0 {
					t.Fatal("Job trotz hello")
				}
				return
			}
			if !bytes.Contains(stdin, []byte(`"type":"job"`)) {
				t.Fatal("kein Job")
			}
			if tc.end == "ok" {
				if len(r.Log) != 64<<10 {
					t.Fatal(len(r.Log))
				}
				if tc.mode == "ok" && !bytes.Contains(stdin, []byte("antwort")) || tc.mode != "ok" && !bytes.Contains(stdin, []byte("isError")) {
					t.Fatal("Werkzeugantwort")
				}
			}
		})
	}
}

func sandboxProbe(t *testing.T, cli ExecDocker, dir, mode, digest string, script []byte) Result {
	t.Helper()
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	files := map[string][]byte{"main.py": script, "jnpt-desktop.yaml": []byte("name: demo\ndescription: Demo\nentry: main.py\npython: python.zip\ninput_schema: {type: object}\ntools: [erp_list]\ntimeout_s: 30\n")}
	commit, pkg := testfixture.Package(files, "")
	if mode == "hash" {
		files["main.py"] = []byte("evil")
		_, pkg = testfixture.Package(files, "")
	}
	raw := bytes.ReplaceAll(golden6(t), []byte(strings.Repeat("a", 64)), []byte(commit))
	raw = bytes.ReplaceAll(raw, []byte(probeDigest), []byte(digest))
	pub, key, _ := ed25519.GenerateKey(nil)
	env := SignedManifest{raw, base64.StdEncoding.EncodeToString(ed25519.Sign(key, raw))}
	j := Job{JobID: probeID, Pin: "demo", Commit: commit, Path: "demo", Algo: "sha256", ManifestSeq: 42, Input: json.RawMessage(`{}`), StartBy: time.Now().UTC().Add(time.Minute).Format(time.RFC3339)}
	j.Limits.WallS = 30
	j.Limits.ToolCalls = 2
	if mode == "wall" {
		j.Limits.WallS = 1
	}
	var calls atomic.Int32
	api := l1API(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Jnpt-Desktop-Contract") != "6" {
			t.Error("Vertrag")
		}
		switch r.URL.Path {
		case "/api/device/v1/config":
			fmt.Fprint(w, `{"contract":6,"device":{"id":"aaaaaaaaaaaaaaaa","kind":"server","name":"demo"},"expected_account":"","start_policy":{"mode":"always","idle_minutes":0},"heartbeat_s":60,"poll_hold_s":25}`)
		case "/api/device/v1/manifest":
			json.NewEncoder(w).Encode(env)
		case "/api/device/v1/jobs/claim":
			json.NewEncoder(w).Encode(map[string]Job{"job": j})
		case "/api/device/v1/packages/" + commit:
			if r.URL.Query().Get("path") != "demo" {
				t.Error("Pfad")
			}
			w.Write(pkg)
		case "/api/device/v1/jobs/" + probeID + "/start":
			json.NewEncoder(w).Encode(StartReply{"RUN_SECRET", "2099-01-01T00:00:00Z", "/api/device/v1/mcp"})
		case "/api/device/v1/mcp":
			calls.Add(1)
			var req struct {
				ID     int64
				Params struct{ Name string }
			}
			if json.NewDecoder(r.Body).Decode(&req) != nil || req.Params.Name != "erp_list" || r.Header.Get("X-Jnpt-Run-Token") != "RUN_SECRET" {
				t.Error("Bindung")
			}
			if mode == "redirect" {
				http.Redirect(w, r, "/umleitung", 307)
				return
			}
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{"content":[{"type":"text","text":"antwort"}]}}`, req.ID)
		case "/api/device/v1/runs/result":
			b, _ := io.ReadAll(r.Body)
			var result Result
			if len(b) > 80<<10 || strict(b, &result) != nil || result.MountedSecretNames != nil || len(result.Log) > 64<<10 || mode == "ok" && len(result.Log) == 0 {
				t.Error("Bericht")
			}
			w.WriteHeader(204)
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(404)
		}
	})
	if api.http.Transport.(*http.Transport).Proxy != nil {
		t.Fatal("Proxy")
	}
	if err := api.Server("rootless"); err != nil {
		t.Fatal(err)
	}
	state, err := OpenState(dir, testCipher{})
	if err != nil {
		t.Fatal(err)
	}
	e := Engine{State: state, API: api, Credential: Credential{DeviceID: "aaaaaaaaaaaaaaaa", Pubkey: pub}, Container: &DockerExecutor{CLI: cli}}
	ctx := context.Background()
	if err = e.Sync(ctx); err != nil {
		t.Fatal("sync", err)
	}
	j.Input = encode(map[string]string{"core": api.base})
	job, err := api.Claim(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = e.adhoc(ctx, *job); err != nil {
		t.Fatal(err)
	}
	r := state.Journal().Results[0]
	if err = state.Deliver(func(r Result) error { return api.Report(ctx, r) }); err != nil {
		t.Fatal(err)
	}
	if (mode == "ok" || mode == "redirect" || mode == "s2") != (calls.Load() == 1) || calls.Load() > 1 {
		t.Errorf("MCP %d", calls.Load())
	}
	return r
}

func TestSandboxS2(t *testing.T) {
	path := os.Getenv("JNPT_S2_CLI")
	if path == "" {
		t.Skip("probe/s2.sh")
	}
	script, err := os.ReadFile("../../probe/s2.py")
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("JNPT_S2_SMOKE") == "1" {
		script = bytes.ReplaceAll(script, []byte("ROOTLESS = True"), []byte("ROOTLESS = False"))
	}
	r := sandboxProbe(t, ExecDocker{Path: path}, t.TempDir(), "s2", os.Getenv("JNPT_S2_DIGEST"), script)
	if r.End != "ok" || !strings.Contains(r.Log, "S2 OK") {
		t.Fatalf("%s/%s %s", r.End, r.Detail, r.Log)
	}
	t.Log(r.Log)
}
