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
	"github.com/januaport/januaport-plugins/laufkern/runlog"
	"golang.org/x/sys/unix"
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
	mustCLI := func(err error) {
		if err != nil {
			os.Exit(1)
		}
	}
	dir := os.Getenv("P4_CLI")
	if dir == "" {
		return
	}
	mode := os.Getenv("P4_MODE")
	args := os.Args[slices.Index(os.Args, "--")+1:]
	switch args[0] {
	case "ps":
		if slices.Equal(args, []string{"ps", "--all", "--quiet", "--filter", "label=ai.januaport.run"}) {
			fmt.Print("ab123")
		}
	case "info":
		if os.Getenv("P4_RUNTIME") == "Podman" {
			fmt.Print(`{"host":{"security":{"rootless":true}}}`)
		} else if mode == "rootful" {
			fmt.Print(`{"SecurityOptions":[]}`)
		} else {
			fmt.Print(`{"SecurityOptions":["name=rootless"]}`)
		}
	case "version":
		if os.Getenv("P4_RUNTIME") == "Podman" {
			fmt.Print(`{"Version":"4.9.3"}`)
		} else {
			fmt.Print(`{"ApiVersion":"1.45"}`)
		}
	case "pull":
		if mode == "basisFehlt" {
			mustCLI(os.WriteFile(dir+"/pull", encode(args), 0600))
			os.Exit(1)
		}
		mustCLI(os.WriteFile(dir+"/pull", encode(args), 0600))
	case "image":
		if mode == "basisFehlt" {
			os.Exit(1)
		}
		if mode == "digest" {
			fmt.Print(probeDigest + " [" + probeRepo + "@" + probeImageID + "]")
			os.Exit(0)
		}
		mustCLI(os.WriteFile(dir+"/image", encode(args), 0600))
		id := os.Getenv("P4_IMAGE_ID")
		if id == "" {
			id = probeDigest
		}
		fmt.Print(id + " [" + probeRepo + "@" + probeDigest + "]")
	case "inspect":
		mustCLI(os.WriteFile(dir+"/inspect", encode(args), 0600))
		if _, err := os.Stat(dir + "/rm"); err == nil {
			mustCLI(os.WriteFile(dir+"/zu-spaet", nil, 0600))
		}
		if mode == "inspectfehler" {
			os.Exit(1)
		}
		if mode == "oom" || mode == "eof" {
			state, err := os.ReadFile(dir + "/state")
			if err != nil {
				os.Exit(1)
			}
			fmt.Print(string(state))
		} else {
			fmt.Print("false 0")
		}
	case "kill", "rm":
		mustCLI(os.WriteFile(dir+"/"+args[0], encode(args), 0600))
	case "run":
		mustCLI(os.WriteFile(dir+"/args", encode(args), 0600))
		if mode == "mountfehler" {
			os.Exit(78)
		}
		hello := frame.Hello{Type: "hello", Instance: "probe", Isolation: "standard", Profile: "jnpt", Seccomp: 2}
		if mode == "profil" {
			hello.Profile = "other"
		}
		if mode == "seccomp" {
			hello.Seccomp = 1
		}
		mustCLI(frame.Write(os.Stdout, hello))
		f, err := os.Create(dir + "/stdin")
		mustCLI(err)
		read := func() {
			if _, err := frame.Read(io.TeeReader(os.Stdin, f), frame.MaxJobFrame); err != nil {
				os.Exit(1)
			}
		}
		read()
		exit := frame.Exited{Type: "exited"}
		switch mode {
		case "objekt", "objektOhne":
			mustCLI(frame.Write(os.Stdout, leseAuftrag))
			read()
		case "nichtDeklariert", "ohneToken", "pfadName", "flagName", "langName", "reserviert",
			"rpcFehler", "isError", "sseFehler", "falscheID":
			ziel, err := os.Readlink("/proc/self/fd/2")
			mustCLI(err)
			mustCLI(os.WriteFile(dir+"/stderr", []byte(ziel), 0600))
			_, _ = fmt.Fprint(os.Stderr, "STDERR_GEHEIM")
			name := map[string]string{
				"rpcFehler": "erp_list", "isError": "erp_list", "sseFehler": "erp_list", "falscheID": "erp_list",
				"nichtDeklariert": "erp_write", "ohneToken": "erp_list",
				"pfadName": "../x", "flagName": "--privileged",
				"langName": strings.Repeat("x", 129), "reserviert": "admin_test",
			}[mode]
			mustCLI(frame.Write(os.Stdout, frame.ToolCall{Type: "tool_call", ID: 1, Name: name, Arguments: json.RawMessage(`{"x":"ARGUMENT_GEHEIM"}`)}))
			read()
			if mode == "nichtDeklariert" {
				mustCLI(frame.Write(os.Stdout, frame.ToolCall{Type: "tool_call", ID: 2, Name: "anderes", Arguments: json.RawMessage(`{}`)}))
				read()
			}
			exit.Code = 1
			exit.ErrorType = "ToolError"
		case "strom", "stromPlan", "strom401", "strom403", "strom409", "strom429", "stromWiderruf", "stromWall", "stromLesen", "stromKanal", "stromUmlenkung", "stromOhne", "strom6", "stromTool":
			stromKind(mode, f, mustCLI)
		case "escape":
			mustCLI(frame.Write(os.Stdout, frame.Log{Type: "log", Data: strings.Repeat("<", 65536)}))
		case "wall":
			time.Sleep(3 * time.Second)
		case "oom", "eof", "inspectfehler":
			// EOF kann vor dem Ende der CLI eintreffen. Erst dann ist der
			// Exitstatus verfügbar, mit --rm wäre er bereits verloren.
			mustCLI(os.Stdout.Close())
			time.Sleep(100 * time.Millisecond)
			if !slices.Contains(args, "--rm") {
				mustCLI(os.WriteFile(dir+"/state", []byte(fmt.Sprintf("%t 137", mode == "oom")), 0600))
			}
			os.Exit(137)
		case "kind":
			exit.Signal = 9
			exit.Code = -1
		case "platte":
			exit.Code = 1
			exit.ErrorType = "OSError"
			mustCLI(frame.Write(os.Stdout, frame.Log{Type: "log", Data: "ENOSPC"}))
		case "gross":
			mustCLI(binary.Write(os.Stdout, binary.BigEndian, uint32(frame.MaxFromSandbox+1)))
			time.Sleep(10 * time.Second)
		case "lokal":
			mustCLI(frame.Write(os.Stdout, frame.Output{Type: "output", Data: "xx"}))
		case "output":
			mustCLI(frame.Write(os.Stdout, frame.Output{Type: "output", Data: strings.Repeat("x", 1<<20)}))
			mustCLI(frame.Write(os.Stdout, frame.Output{Type: "output", Data: "!"}))
		case "token", "job_id", "libs":
			mustCLI(frame.Write(os.Stdout, map[string]any{"type": "tool_call", "id": 1, "name": "other", "arguments": map[string]any{}, mode: "fremd"}))
		default:
			name, arg := "erp_list", "ok"
			switch mode {
			case "calls":
				name = "other"
			case "name":
				name = "--privileged"
			case "fremd":
				name = "other"
			case "pfad":
				arg = "../"
			case "flag":
				arg = "--privileged"
			}
			mustCLI(frame.Write(os.Stdout, frame.ToolCall{Type: "tool_call", ID: 1, Name: name, Arguments: encode(map[string]string{"x": arg})}))
			read()
			mustCLI(frame.Write(os.Stdout, frame.Log{Type: "log", Data: strings.Repeat("a", 70000)}))
		}
		mustCLI(frame.Write(os.Stdout, exit))
	}
	os.Exit(0)
}

func sandboxDockerGolden(profile string) []string {
	name := containerName(probeID)
	return []string{"run", "-i", "--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges", "--security-opt", "seccomp=" + profile, "--user", "65532:65532", "--network", "none", "--pids-limit", "128", "--cpus", "1.000", "--memory", "335544320", "--memory-swap", "335544320", "--tmpfs", "/work:size=67108864,noexec,nosuid,nodev,mode=0700,uid=65532,gid=65532", "--label", "ai.januaport.run=" + probeID, "--log-driver", "none", "--name", name, "--pull", "never", probeDigest, "guard", "--kanal", "stdio"}
}

func TestSandboxArgumenteLaufzeit(t *testing.T) {
	for _, tc := range []struct{ runtime, work string }{
		{"Docker", "/work:size=67108864,noexec,nosuid,nodev,mode=0700,uid=65532,gid=65532"},
		{"Podman", "/work:size=67108864,noexec,nosuid,nodev,mode=0700,U"},
	} {
		t.Run(tc.runtime, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("GORACE", "atexit_sleep_ms=0")
			t.Setenv("P4_CLI", dir)
			t.Setenv("P4_MODE", "ok")
			t.Setenv("P4_RUNTIME", tc.runtime)
			cli := ExecDocker{Path: os.Args[0], prefix: []string{"-test.run=^TestSandboxCLI$", "--"}}
			r := sandboxProbe(t, cli, dir, "ok", probeDigest, []byte("pass"))
			if r.End != "ok" {
				t.Fatalf("%s/%s", r.End, r.Detail)
			}
			args, err := os.ReadFile(dir + "/args")
			if err != nil {
				t.Fatal(err)
			}
			want := sandboxDockerGolden(filepath.Join(dir, "jnpt-seccomp.json"))
			want[slices.Index(want, "--tmpfs")+1] = tc.work
			if !bytes.Equal(args, encode(want)) {
				t.Fatalf("erwartet --tmpfs %s, erhalten %s", tc.work, args)
			}
		})
	}
}

func TestSandboxAdapter(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	for _, tc := range []struct{ mode, end, detail string }{
		{"ok", "ok", ""},
		{"digest", "refused", "runtime"},
		{"wheel", "refused", "state"},
		{"anzahl", "refused", "state"},
		{"paket", "refused", "state"},
		{"frist", "limit", "wall"},
		{"lokal", "limit", "output"},
		{"escape", "ok", ""},
		{"calls", "limit", "tool_calls"},
		{"baum", "refused", "state"},
		{"profil", "refused", "runtime"},
		{"seccomp", "refused", "runtime"},
		{"rootful", "refused", "runtime"},
		{"hash", "refused", "state"},
		{"gross", "limit", "frame"},
		{"output", "limit", "output"},
		{"oom", "limit", "memory"},
		{"kind", "limit", "memory"},
		{"eof", "limit", "sandbox_lost"},
		{"inspectfehler", "limit", "sandbox_lost"},
		{"platte", "error", ""},
		{"wall", "limit", "wall"},
		{"token", "limit", "frame"},
		{"job_id", "limit", "frame"},
		{"libs", "limit", "frame"},
		{"name", "ok", ""},
		{"pfad", "ok", ""},
		{"flag", "ok", ""},
		{"fremd", "ok", ""},
		{"redirect", "ok", ""},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("GORACE", "atexit_sleep_ms=0")
			t.Setenv("P4_CLI", dir)
			t.Setenv("P4_MODE", tc.mode)
			cli := ExecDocker{Path: os.Args[0], prefix: []string{"-test.run=^TestSandboxCLI$", "--"}}
			r := sandboxProbe(t, cli, dir, tc.mode, probeDigest, []byte("pass"))
			if (tc.mode == "calls" || tc.mode == "token" || tc.mode == "job_id") && r.Log != "" {
				t.Error("Werkzeuggrund trotz Aufrufgrenze oder ungültigem Rahmen")
			}
			if tc.mode == "ok" && r.Log != strings.Repeat("a", 64<<10-len(runlog.Marker))+runlog.Marker {
				t.Error("Log bei freigegebenem Werkzeug verändert")
			}
			if r.End != tc.end || r.Detail != tc.detail {
				t.Fatalf("%s/%s", r.End, r.Detail)
			}
			args, _ := os.ReadFile(dir + "/args")
			if slices.Contains([]string{"hash", "baum", "digest", "rootful", "wheel", "anzahl", "paket", "frist"}, tc.mode) {
				if tc.mode == "wheel" && !strings.Contains(r.Log, "requirements.lock") {
					t.Fatal("fehlender Lock ohne Hinweis")
				}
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
			inspect, _ := os.ReadFile(dir + "/inspect")
			rm, _ := os.ReadFile(dir + "/rm")
			name := containerName(probeID)
			if !bytes.Equal(inspect, encode([]string{"inspect", "--format", "{{.State.OOMKilled}} {{.State.ExitCode}}", name})) || !bytes.Equal(rm, encode([]string{"rm", "-f", name})) {
				t.Fatalf("inspect=%s rm=%s", inspect, rm)
			}
			if _, err := os.Stat(dir + "/zu-spaet"); !os.IsNotExist(err) {
				t.Fatal("rm vor inspect")
			}
			if tc.mode == "wall" {
				if _, err := os.Stat(dir + "/kill"); err != nil {
					t.Fatal(err)
				}
			}
			want := sandboxDockerGolden(profile)
			pull, _ := os.ReadFile(dir + "/pull")
			if !bytes.Equal(args, encode(want)) || len(pull) != 0 {
				t.Fatal(string(args), string(pull))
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
			if tc.mode == "escape" {
				if len(r.Log) == 0 || len(encode(r)) > 80<<10 {
					t.Fatal("Escapes")
				}
				return
			}
			if tc.end == "ok" {
				if tc.mode == "fremd" && !strings.HasPrefix(r.Log, "Werkzeug nicht freigegeben: other\naaaa") {
					t.Error("Grund oder Skriptlog fehlt bei vollem Log")
				}
				if len(r.Log) != 64<<10 {
					t.Fatal(len(r.Log))
				}
				// Alle drei Aufrufe müssen das identische Docker-Golden oben
				// erfüllen und eine erfolgreiche Werkzeugantwort erhalten.
				if tc.mode == "ok" {
					if !bytes.Contains(stdin, []byte(`"isError":false,"content":[{"type":"text","text":"antwort"}],"structuredContent":{"isError":true}`)) {
						t.Error("Erfolgreiches Ergebnis verändert")
					}
					return
				}
				success := slices.Contains([]string{"pfad", "flag"}, tc.mode)
				if success && (!bytes.Contains(stdin, []byte("antwort")) || bytes.Contains(stdin, []byte("isError"))) || !success && !bytes.Contains(stdin, []byte("isError")) {
					t.Fatal("Werkzeugantwort")
				}
			}
		})
	}
}

func sandboxProbe(t *testing.T, cli ExecDocker, dir, mode, digest string, script []byte, extra ...map[string][]byte) Result {
	t.Helper()
	d := &DockerExecutor{CLI: cli, LibsDir: dir + "-libs"}
	if mode == "libs" || mode == "huelle" {
		d.statfs = func(string) (uint64, error) { return unix.ST_NOSUID | unix.ST_NODEV, nil }
	}
	return sandboxProbeExecutor(t, d, dir, mode, digest, script, extra...)
}

func sandboxProbeExecutor(t *testing.T, d *DockerExecutor, dir, mode, digest string, script []byte, extra ...map[string][]byte) Result {
	t.Helper()
	image := sandboxTestImage{version: 6, index: digest, id: digest}
	if strings.HasPrefix(mode, "strom") && mode != "strom6" || strings.HasPrefix(mode, "objekt") {
		image.version = 7
	}
	if mode == "s2" {
		// Die Live-Sonde stellt ihren eigenen signierenden Testkern.
		raw, err := d.CLI.Call(t.Context(), nil, "image", "inspect", "--format", "{{.Id}}", probeRepo+"@"+digest)
		if err != nil {
			t.Fatal(err)
		}
		image.version = 7
		image.id = "sha256:" + strings.TrimPrefix(strings.TrimSpace(string(raw)), "sha256:")
		image.config = image.id
	}
	return sandboxProbeImage(t, d, dir, mode, image, script, extra...)
}

type sandboxTestImage struct {
	version           int
	index, config, id string
	refused           bool
}

func sandboxProbeImage(t *testing.T, d *DockerExecutor, dir, mode string, image sandboxTestImage, script []byte, extra ...map[string][]byte) Result {
	t.Helper()
	files := map[string][]byte{"main.py": script, "jnpt-desktop.yaml": []byte("name: demo\ndescription: Demo\nentry: main.py\npython: python.zip\ninput_schema: {type: object}\ntools: [erp_list]\ntimeout_s: 30\n")}
	switch mode {
	case "ohneToken":
		files["jnpt-desktop.yaml"] = bytes.ReplaceAll(files["jnpt-desktop.yaml"], []byte("erp_list"), nil)
	case "abweichendeTools":
		files["jnpt-desktop.yaml"] = bytes.ReplaceAll(files["jnpt-desktop.yaml"], []byte("erp_list"), []byte("paket_geheim"))
	case "wheel":
		files["jnpt-desktop.yaml"] = append(files["jnpt-desktop.yaml"], []byte("requirements: requirements.lock\n")...)
	case "anzahl":
		for i := 0; i < 999; i++ {
			files[fmt.Sprintf("a%d", i)] = []byte(fmt.Sprint(i))
		}
	case "paket":
		files["data"] = make([]byte, 4<<20)
	}
	if len(extra) > 0 {
		files["jnpt-desktop.yaml"] = append(files["jnpt-desktop.yaml"], "requirements: requirements.lock\n"...)
		for k, v := range extra[0] {
			files[k] = v
		}
	}
	strom := strings.HasPrefix(mode, "strom")
	if mode == "objekt" {
		files["jnpt-desktop.yaml"] = bytes.ReplaceAll(files["jnpt-desktop.yaml"], []byte("erp_list"), []byte("etl_objekt_url"))
	}
	if strom && mode != "stromOhne" {
		files["jnpt-desktop.yaml"] = bytes.ReplaceAll(files["jnpt-desktop.yaml"], []byte("erp_list"), []byte("etl_stream"))
	}
	commit, pkg := testfixture.Package(files, "")
	contentType := "application/vnd.jnpt.gitobjects.v1"
	if mode == "huelle" {
		commit, pkg = sandboxHuelle(files)
		contentType = "application/vnd.jnpt.gitobjects-paket.v2"
	}
	if mode == "baum" {
		pkg = bytes.Replace(pkg, []byte("pass"), []byte("evil"), 1)
	}
	if mode == "hash" {
		files["main.py"] = []byte("evil")
		_, pkg = testfixture.Package(files, "")
	}
	version := image.version
	raw := image.manifest(t)
	if mode == "objekt" {
		raw = bytes.ReplaceAll(raw, []byte("erp_list"), []byte("etl_objekt_url"))
	}
	raw = bytes.ReplaceAll(raw, []byte(strings.Repeat("a", 64)), []byte(commit))
	if strom && mode != "stromOhne" && mode != "stromPaket" {
		raw = bytes.ReplaceAll(raw, []byte("erp_list"), []byte("etl_stream"))
	}
	plan := mode == "plan" || mode == "stromPlan" || mode == "tausch" || mode == "eingabe" || mode == "ohneToken"
	if plan {
		m, err := ParseManifest(raw)
		if err != nil {
			t.Fatal(err)
		}
		if mode == "ohneToken" {
			m.Pins[0].DeclaredTools = []string{}
		}
		m.Pins[0].Schedules = []Schedule{{Name: "minute", Cron: "* * * * *", TZ: "UTC", Input: json.RawMessage(`{}`)}}
		raw, err = canonical(encode(m))
		if err != nil {
			t.Fatal(err)
		}
	}
	pub, key, _ := ed25519.GenerateKey(nil)
	env := SignedManifest{raw, base64.StdEncoding.EncodeToString(ed25519.Sign(key, raw))}
	// #2076 H1: Der erste Sync erhält immer die gültige Hülle. Erst nach
	// der lokalen Image-Prüfung antwortet der Kern mit dem zweiten Stand.
	zweiterStand := env
	switch mode {
	case "zweiterSignatur":
		zweiterStand.Sig = base64.StdEncoding.EncodeToString(make([]byte, ed25519.SignatureSize))
	case "zweiterRollback", "entzug", "zweiterPin":
		m, err := ParseManifest(raw)
		if err != nil {
			t.Fatal(err)
		}
		switch mode {
		case "zweiterRollback":
			m.Seq--
		case "entzug":
			m.Seq++
			m.Pins = []Pin{}
		case "zweiterPin":
			m.Seq++
			m.Pins[0].Sandbox.Image = "sha256:" + strings.Repeat("c", 64)
		}
		b, err := canonical(encode(m))
		if err != nil {
			t.Fatal(err)
		}
		zweiterStand = SignedManifest{b, base64.StdEncoding.EncodeToString(ed25519.Sign(key, b))}
	}
	j := Job{JobID: probeID, Pin: "demo", Commit: commit, Path: "demo", Algo: "sha256", ManifestSeq: 42, Input: json.RawMessage(`{}`), StartBy: time.Now().UTC().Add(time.Minute).Format(time.RFC3339)}
	j.Limits.WallS = 30
	j.Limits.ToolCalls = 2
	if mode == "calls" {
		j.Limits.ToolCalls = 0
	}
	if mode == "wall" || mode == "stromWall" || mode == "stromLesen" {
		j.Limits.WallS = 1
	}
	var calls atomic.Int32
	var reportedLog atomic.Pointer[string]
	api := l1API(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/device/v1/heartbeat" {
			var h struct{ Contract int }
			if json.NewDecoder(r.Body).Decode(&h) != nil || fmt.Sprint(h.Contract) != r.Header.Get("X-Jnpt-Desktop-Contract") {
				t.Error("Heartbeat-Vertrag")
			}
			if version == 6 && r.Header.Get("X-Jnpt-Desktop-Contract") == "7" {
				w.WriteHeader(400)
				_, _ = io.WriteString(w, `{"error":{"class":"contract","message":"alt"}}`)
				return
			}
			if mode == "zweiterStand" && exists(dir+"/image") {
				// Die unveränderte Hülle ist gültig, aber für den Heartbeat zu alt.
				_, _ = io.WriteString(w, `{"cancel":[],"manifest_seq_current":43}`)
				return
			}
			_, _ = io.WriteString(w, `{"cancel":[],"manifest_seq_current":42}`)
			return
		}
		if r.Header.Get("X-Jnpt-Desktop-Contract") != fmt.Sprint(version) {
			t.Error("Vertrag")
		}
		switch r.URL.Path {
		case "/api/device/v1/config":
			_, _ = fmt.Fprintf(w, `{"contract":%d,"device":{"id":"aaaaaaaaaaaaaaaa","kind":"server","name":"demo"},"expected_account":"","start_policy":{"mode":"always","idle_minutes":0},"heartbeat_s":60,"poll_hold_s":25}`, version)
		case "/api/device/v1/manifest":
			zweitePruefung := strings.HasPrefix(mode, "zweiter") || mode == "entzug"
			if !zweitePruefung || !exists(dir+"/image") {
				_ = json.NewEncoder(w).Encode(env)
				return
			}
			w.Header().Set("X-Test-Fehler", "https://intern/?token=GEHEIM")
			switch mode {
			case "zweiterNetz":
				panic(http.ErrAbortHandler)
			case "zweiter429", "zweiter503", "zweiter400":
				status := map[string]int{"zweiter429": 429, "zweiter503": 503, "zweiter400": 400}[mode]
				w.WriteHeader(status)
				_, _ = io.WriteString(w, `{"error":{"class":"GEHEIM","message":"https://intern/?token=GEHEIM"}}`)
			default:
				_ = json.NewEncoder(w).Encode(zweiterStand)
			}
		case "/api/device/v1/jobs/claim":
			_ = json.NewEncoder(w).Encode(map[string]Job{"job": j})
		case "/api/device/v1/packages/" + commit:
			if mode == "paketFehlt" {
				w.WriteHeader(503)
				return
			}
			if r.URL.Query().Get("path") != "demo" {
				t.Error("Pfad")
			}
			if mode == "huelle" && !slices.Equal(r.Header.Values("X-Jnpt-Bibliothekspaket"), []string{"1"}) {
				t.Error("Fähigkeit nicht gemeldet")
			}
			w.Header().Set("Content-Type", contentType)
			_, _ = w.Write(pkg)
		case "/api/device/v1/runs/start":
			if !plan || mode == "ohneToken" || r.Header.Get("X-Jnpt-Manifest-Seq") != "42" {
				t.Error("Zeitplan")
			}
			_ = json.NewEncoder(w).Encode(StartReply{"RUN_SECRET", "2099-01-01T00:00:00Z", "/api/device/v1/mcp"})
		case "/api/device/v1/jobs/" + probeID + "/start":
			if mode == "abweichendeTools" {
				t.Error("Start trotz abweichender Werkzeuge")
			}
			if image.refused || mode == "entzug" || mode == "digest" {
				t.Error("Token angefordert")
			}
			if mode == "frist" {
				_ = json.NewEncoder(w).Encode(StartReply{"RUN_SECRET", "2001-01-01T00:00:00Z", "/api/device/v1/mcp"})
				return
			}
			_ = json.NewEncoder(w).Encode(StartReply{"RUN_SECRET", "2099-01-01T00:00:00Z", "/api/device/v1/mcp"})
		case "/api/device/v1/etl/stream":
			stromKern(t, mode, w, r)
		case "/api/device/v1/objekt-url":
			if mode != "objekt" || r.Header.Get("X-Jnpt-Run-Token") != "RUN_SECRET" {
				t.Error("Objekt ohne Freigabe")
			}
			_, _ = io.WriteString(w, leseURL("https://127.0.0.2/a?X-Amz-Signature=GEHEIM"))
		case "/api/device/v1/objekt-url/ergebnis":
			b, _ := io.ReadAll(r.Body)
			if mode != "objekt" || !bytes.Contains(b, []byte(`"status":"abgebrochen"`)) {
				t.Error("Abbruch")
			}
			w.WriteHeader(204)
		case "/api/device/v1/mcp":
			calls.Add(1)
			if mode == "libs" && (&DockerExecutor{LibsDir: dir + "-libs"}).PruneLibs() == nil {
				t.Error("Prune während des Jobs")
			}
			if mode == "s2" {
				data, err := d.CLI.Call(r.Context(), nil, "inspect", "--format", "{{json .Config}}", containerName(probeID))
				if err != nil || len(data) == 0 || bytes.Contains(data, []byte("RUN_SECRET")) || bytes.Contains(data, []byte("jnpt_synthetic")) {
					t.Error("S2 inspect", err)
				}
			}
			var req struct {
				ID     int64
				Params struct {
					Name      string
					Arguments struct{ X string }
				}
			}
			if json.NewDecoder(r.Body).Decode(&req) != nil || req.Params.Name != "erp_list" || r.Header.Get("X-Jnpt-Run-Token") != "RUN_SECRET" {
				t.Error("Bindung")
			}
			if want, check := map[string]string{"ok": "ok", "pfad": "../", "flag": "--privileged"}[mode]; check && req.Params.Arguments.X != want {
				t.Errorf("MCP-Argument %q statt %q", req.Params.Arguments.X, want)
			}
			if gatewayProbe(mode) && req.Params.Arguments.X != "ARGUMENT_GEHEIM" {
				t.Error("Argument fehlt am Gateway")
			}
			switch mode {
			case "rpcFehler", "sseFehler", "falscheID":
				if mode == "falscheID" {
					req.ID++
				}
				reply := fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"error":{"code":-32000,"message":"RPC_GEHEIM"}}`, req.ID)
				if mode == "sseFehler" {
					w.Header().Set("Content-Type", "text/event-stream")
					w.Header().Set("Cache-Control", "no-cache, no-transform")
					reply = "data: " + reply + "\n\n"
				}
				_, _ = io.WriteString(w, reply)
				return
			case "isError":
				_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{"isError":true,"content":[{"type":"text","text":"ERGEBNIS_GEHEIM"}]}}`, req.ID)
				return
			case "redirect":
				http.Redirect(w, r, "/umleitung", http.StatusTemporaryRedirect)
				return
			case "ok":
				_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{"isError":false,"content":[{"type":"text","text":"antwort"}],"structuredContent":{"isError":true}}}`, req.ID)
				return
			}
			_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{"content":[{"type":"text","text":"antwort"}]}}`, req.ID)
		case "/api/device/v1/runs/result":
			b, _ := io.ReadAll(r.Body)
			if strings.HasPrefix(mode, "objekt") {
				ohneSignatur(t, b)
			}
			if strom {
				pruefeStromErgebnis(t, mode, b)
			}
			var result Result
			if len(b) > 80<<10 || strict(b, &result) != nil || result.MountedSecretNames != nil || len(result.Log) > 64<<10 || !image.refused && mode == "ok" && len(result.Log) == 0 {
				t.Error("Bericht")
			}
			reportedLog.Store(&result.Log)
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
	if _, err := api.Heartbeat(t.Context(), Heartbeat{Contract: api.Contract()}); err != nil {
		t.Fatal(err)
	}
	if mode == "lokal" {
		l := DefaultLimits()
		l.Output = 1
		api.ServerLimits(l, nil)
	}
	state, err := OpenState(dir, testCipher{})
	if err != nil {
		t.Fatal(err)
	}
	e := Engine{State: state, API: api, Credential: Credential{DeviceID: "aaaaaaaaaaaaaaaa", Pubkey: pub}, Container: d}
	ctx := context.Background()
	if strings.HasPrefix(mode, "zweiter") && e.claimRound(ctx).Tried {
		t.Fatal("Claim ohne ersten Sync")
	}
	if err = e.Sync(ctx); err != nil {
		t.Fatal("sync", err)
	}
	if plan {
		m, err := ParseManifest(raw)
		if err != nil {
			t.Fatal(err)
		}
		p := m.Pins[0]
		s := p.Schedules[0]
		if mode == "tausch" {
			p.Sandbox.Image = "sha256:" + strings.Repeat("c", 64)
		}
		if mode == "eingabe" {
			s.Input = json.RawMessage(`{"evil":true}`)
		}
		if err = e.scheduled(ctx, p, s, time.Now().UTC().Truncate(time.Minute)); err != nil {
			t.Fatal(err)
		}
	} else {
		j.Input = encode(map[string]string{"core": api.base})
		if strom {
			j.Input = json.RawMessage(`{"declared_tools":["etl_stream"]}`)
		}
		if len(extra) > 0 && mode != "s2" {
			j.Input = encode(map[string]string{"libs": strings.Repeat("f", 64), "path": "../,--privileged" + os.Getenv("P3A_FUZZ")})
		}
		job, err := api.Claim(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err = e.adhoc(ctx, *job); err != nil {
			t.Fatal(err)
		}
	}
	r := state.Journal().Results[0]
	if r.End == "ok" && e.imageUse[image.id].IsZero() {
		t.Fatal("Sandbox-Nutzung fehlt")
	}
	if err = state.Deliver(func(r Result) error { return api.Report(ctx, r) }); err != nil {
		t.Fatal(err)
	}
	if log := reportedLog.Load(); log == nil || *log != r.Log {
		t.Error("Lauf-Log im HTTP-Bericht fehlt oder weicht ab")
	}
	wantCalls := int32(0)
	if !image.refused && (gatewayProbe(mode) || slices.Contains([]string{"ok", "flag", "pfad", "redirect", "s2", "plan"}, mode)) {
		wantCalls = 1
	}
	if (mode == "libs" || mode == "huelle") && r.End == "ok" {
		wantCalls = 1
	}
	if calls.Load() != wantCalls {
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
	var extras []map[string][]byte
	if root := os.Getenv("JNPT_S2_LIBS"); root != "" {
		data, err := os.ReadFile("../../probe/s2_wheels.py")
		if err != nil {
			t.Fatal(err)
		}
		script = append(append(data, '\n'), script...)
		extras = append(extras, s2Wheels(t, root))
	}
	r := sandboxProbe(t, ExecDocker{Path: path}, t.TempDir(), "s2", os.Getenv("JNPT_S2_DIGEST"), script, extras...)
	if len(extras) > 0 && !strings.Contains(r.Log, "S2 LIBS OK") {
		t.Fatalf("%s/%s %s", r.End, r.Detail, r.Log)
	}
	if r.End != "ok" || !strings.Contains(r.Log, "S2 OK") {
		t.Fatalf("%s/%s %s", r.End, r.Detail, r.Log)
	}
	t.Log(r.Log)
}

func TestSandboxNeustart(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	t.Setenv("P4_CLI", dir)
	cli := ExecDocker{Path: os.Args[0], prefix: []string{"-test.run=^TestSandboxCLI$", "--"}}
	state, err := OpenState(dir, testCipher{})
	if err != nil {
		t.Fatal(err)
	}
	if err = state.Mark(Result{JobID: probeID, Commit: strings.Repeat("a", 64), ManifestSeq: 42}, "started"); err != nil {
		t.Fatal(err)
	}
	e := Engine{State: state, Container: &DockerExecutor{CLI: cli}}
	if err = e.recoverContainers(t.Context()); err != nil {
		t.Fatal(err)
	}
	rm, err := os.ReadFile(dir + "/rm")
	if err != nil || string(rm) != `["rm","--force","ab123"]` {
		t.Fatal(string(rm), err)
	}
	r := state.Journal().Results[0]
	if r.End != "interrupted" || r.MountedSecretNames != nil {
		t.Fatal(r)
	}
}

func gatewayProbe(mode string) bool {
	return slices.Contains([]string{"rpcFehler", "isError", "sseFehler", "falscheID"}, mode)
}

func TestSandboxGatewayProtokoll(t *testing.T) {
	for mode, fields := range map[string]string{
		"windows":    `"error":{"code":-32000,"message":"RPC_GEHEIM"}`,
		"beides":     `"result":{},"error":{"code":-32000,"message":"RPC_GEHEIM"}`,
		"keinObjekt": `"error":"RPC_GEHEIM"`,
	} {
		t.Run(mode, func(t *testing.T) {
			a := l1API(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":1,%s}`, fields)
			})
			if mode != "windows" {
				if err := a.Server("rootless"); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := a.MCP(t.Context(), "RUN_SECRET", 1, "erp_list", json.RawMessage(`{}`)); err != ErrProtocol {
				t.Errorf("Erwartet unverändertes ErrProtocol, erhalten %v", err)
			}
		})
	}
}

func TestSandboxGatewayName(t *testing.T) {
	for _, name := range []string{"../x", "--privileged", strings.Repeat("x", 129), "admin_test", ""} {
		if got := gatewayReason(name); got != "Werkzeug: Fehler vom Gateway" {
			t.Errorf("Ungültiger Name %q, Grund %q", name, got)
		}
	}
}

func TestSandboxWerkzeuggrund(t *testing.T) {
	for mode, want := range map[string]string{
		"rpcFehler":        "Werkzeug erp_list: Fehler vom Gateway",
		"sseFehler":        "Werkzeug erp_list: Fehler vom Gateway",
		"isError":          "Werkzeug erp_list: Fehler vom Gateway",
		"falscheID":        "",
		"nichtDeklariert":  "Werkzeug nicht freigegeben: erp_write",
		"pfadName":         "Werkzeug nicht freigegeben",
		"flagName":         "Werkzeug nicht freigegeben",
		"langName":         "Werkzeug nicht freigegeben",
		"reserviert":       "Werkzeug nicht freigegeben",
		"ohneToken":        "Werkzeugaufruf ohne Lauf-Token",
		"abweichendeTools": "Werkzeugliste im Paket weicht vom Manifest-Pin ab",
		"anzahl":           "Skriptordner zu groß: höchstens 1000 Dateien und zusammen 4 MiB, ohne Bibliotheken",
		"paket":            "Skriptordner zu groß: höchstens 1000 Dateien und zusammen 4 MiB, ohne Bibliotheken",
	} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("GORACE", "atexit_sleep_ms=0")
			t.Setenv("P4_CLI", dir)
			t.Setenv("P4_MODE", mode)
			cli := ExecDocker{Path: os.Args[0], prefix: []string{"-test.run=^TestSandboxCLI$", "--"}}
			r := sandboxProbe(t, cli, dir, mode, probeDigest, []byte("raise Exception('SKRIPT_GEHEIM')"))
			if r.Log != want {
				t.Errorf("Log %q, erwartet %q", r.Log, want)
			}
			if slices.Contains([]string{"abweichendeTools", "anzahl", "paket"}, mode) {
				if _, err := os.Stat(dir + "/args"); !os.IsNotExist(err) || r.End != "refused" || r.Detail != "state" {
					t.Fatal("Paket nicht vor dem Start abgewiesen", r.End, r.Detail)
				}
				return
			}
			stderr, err := os.ReadFile(dir + "/stderr")
			if err != nil || string(stderr) != "/dev/null" {
				t.Error("stderr", string(stderr), err)
			}
			stdin, err := os.ReadFile(dir + "/stdin")
			if gatewayProbe(mode) && (bytes.Contains(stdin, []byte("RPC_GEHEIM")) || bytes.Contains(stdin, []byte("ERGEBNIS_GEHEIM")) != (mode == "isError")) {
				t.Error("Werkzeugantwort an das Skript verändert")
			}
			if err != nil || !bytes.Contains(stdin, []byte(`"isError":true`)) || r.End != "error" || r.Detail != "" {
				t.Fatal("Werkzeug nicht abgewiesen", r.End, r.Detail, err)
			}
		})
	}
}

func TestSandboxZweitePruefung(t *testing.T) {
	a := l1API(t, func(w http.ResponseWriter, r *http.Request) { t.Error("Unzulässiger MCP-Aufruf") })
	if err := a.Server("rootless"); err != nil {
		t.Fatal(err)
	}
	tools := sandboxTools{mcp: a.MCP, declared: []string{"erp_list", "admin_test", "script_run", "etl_stream"}, token: "RUN_SECRET"}
	for _, name := range []string{"fremd", "admin_test", "script_run", "etl_stream"} {
		if _, err := tools.Call(t.Context(), name, json.RawMessage(`{}`)); err == nil {
			t.Fatal(name)
		}
	}
	tools.token = ""
	if _, err := tools.Call(t.Context(), "erp_list", json.RawMessage(`{}`)); err == nil {
		t.Fatal("ohne Token")
	}
}

func TestSandboxHeartbeat(t *testing.T) {
	l := LocalLimits{550, 128 << 20, 25, 32 << 20, 17}
	a := l1API(t, func(w http.ResponseWriter, r *http.Request) {
		var h struct {
			Limits  LocalLimits `json:"local_limits"`
			Runtime string      `json:"container_runtime"`
		}
		if json.NewDecoder(r.Body).Decode(&h) != nil || h.Runtime != "rootful" || h.Limits != l {
			t.Error(h)
		}
		_, _ = io.WriteString(w, `{"cancel":[],"manifest_seq_current":42}`)
	})
	if err := a.Server("rootless"); err != nil {
		t.Fatal(err)
	}
	a.ServerLimits(l, func(context.Context) (string, error) { return "rootful", nil })
	if _, err := a.Heartbeat(t.Context(), Heartbeat{Contract: 7}); err != nil {
		t.Fatal(err)
	}
}

func TestSandboxZeitplan(t *testing.T) {
	for _, mode := range []string{"plan", "tausch", "eingabe"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("GORACE", "atexit_sleep_ms=0")
			t.Setenv("P4_CLI", dir)
			t.Setenv("P4_MODE", mode)
			cli := ExecDocker{Path: os.Args[0], prefix: []string{"-test.run=^TestSandboxCLI$", "--"}}
			r := sandboxProbe(t, cli, dir, mode, probeDigest, []byte("pass"))
			if mode == "plan" {
				if r.End != "ok" || r.RunKey == "" {
					t.Fatal(r.End, r.Detail)
				}
				return
			}
			if r.End != "refused" || r.Detail != "manifest" {
				t.Fatal(r.End, r.Detail)
			}
			if _, err := os.Stat(dir + "/args"); !os.IsNotExist(err) {
				t.Fatal("Start trotz Austausch")
			}
		})
	}
}

func TestBereitstellungSandboxEntzug(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	t.Setenv("P4_CLI", dir)
	t.Setenv("P4_MODE", "entzug")
	cli := ExecDocker{Path: os.Args[0], prefix: []string{"-test.run=^TestSandboxCLI$", "--"}}
	r := sandboxProbe(t, cli, dir, "entzug", probeDigest, []byte("pass"))
	inspect, _ := os.ReadFile(dir + "/image")
	if !bytes.Equal(inspect, encode([]string{"image", "inspect", "--format", "{{.Id}} {{.RepoDigests}}", probeRepo + "@" + probeDigest})) {
		t.Fatal(string(inspect))
	}
	if _, err := os.Stat(dir + "/args"); !os.IsNotExist(err) || r.End != "refused" {
		t.Fatal(r, err)
	}
}

func TestManifestJournalBasis(t *testing.T) {
	for _, runtime := range []string{"Docker", "Podman"} {
		for _, tc := range []struct{ mode, detail, line string }{
			{"zweiterNetz", "offline", "Startprüfung: Netz- oder Serverfehler"},
			{"zweiter429", "offline", "Startprüfung: Drosselung"},
			{"zweiter503", "offline", "Startprüfung: Netz- oder Serverfehler"},
			{"zweiter400", "manifest", "Startprüfung: Prüfung fehlgeschlagen"},
			{"zweiterSignatur", "manifest", "Manifest: Startprüfung Signatur oder Inhalt"},
			{"zweiterRollback", "manifest", "Manifest: Startprüfung Signatur oder Inhalt"},
			{"zweiterStand", "manifest", "Manifest: Startprüfung Sequenz"},
			{"entzug", "manifest", "Manifest: Startprüfung Pin"},
			{"zweiterPin", "manifest", "Manifest: Startprüfung Pin"},
			{"abweichendeTools", "state", "Manifest: Sandbox-Paket"},
			{"anzahl", "state", "Manifest: Sandbox-Paket"},
			{"paket", "state", "Manifest: Sandbox-Paket"},
			{"wheel", "state", "Manifest: Sandbox-Paket"},
			{"libs", "state", "Manifest: Wheels"},
			{"basisFehlt", "runtime", ""}, {"paketFehlt", "runtime", ""},
		} {
			t.Run(runtime+"/"+tc.mode, func(t *testing.T) {
				dir := t.TempDir()
				t.Setenv("GORACE", "atexit_sleep_ms=0")
				t.Setenv("P4_CLI", dir)
				t.Setenv("P4_MODE", tc.mode)
				t.Setenv("P4_RUNTIME", runtime)
				t.Setenv("P4_IMAGE_ID", probeImageID)
				cli := ExecDocker{Path: os.Args[0], prefix: []string{"-test.run=^TestSandboxCLI$", "--"}}
				im := sandboxTestImage{7, probeDigest, probeImageID, probeImageID, true}
				var extra []map[string][]byte
				if tc.mode == "libs" {
					files := wheelFiles(t)
					files[sampleWheel] = []byte("GEHEIM")
					extra = append(extra, files)
				}
				journal := pruefeJournal(t, tc.line)
				r := sandboxProbeImage(t, &DockerExecutor{CLI: cli, LibsDir: dir + "-libs"}, dir, tc.mode, im, []byte("pass"), extra...)
				journal()
				if r.End != "refused" || r.Detail != tc.detail || exists(dir+"/args") || exists(dir+"/pull") != (tc.mode == "basisFehlt") {
					t.Fatalf("%s/%s, erwartet refused/%s", r.End, r.Detail, tc.detail)
				}
				if strings.HasPrefix(tc.mode, "zweiter") || tc.mode == "entzug" {
					inspect, err := os.ReadFile(dir + "/image")
					if err != nil || !bytes.Equal(inspect, encode([]string{"image", "inspect", "--format", "{{.Id}} {{.RepoDigests}}", probeRepo + "@" + probeDigest})) {
						t.Fatalf("Lokale Basis nicht per Digest geprüft: %s (%v)", inspect, err)
					}
				}
			})
		}
	}
}

func TestManifestJournalKalterCache(t *testing.T) {
	for _, runtime := range []string{"Docker", "Podman"} {
		t.Run(runtime, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("GORACE", "atexit_sleep_ms=0")
			t.Setenv("P4_CLI", dir)
			t.Setenv("P4_MODE", "ok")
			t.Setenv("P4_RUNTIME", runtime)
			t.Setenv("P4_IMAGE_ID", probeImageID)
			d := &DockerExecutor{CLI: ExecDocker{Path: os.Args[0], prefix: []string{"-test.run=^TestSandboxCLI$", "--"}}, LibsDir: dir + "-libs", statfs: func(string) (uint64, error) { return unix.ST_NOSUID | unix.ST_NODEV, nil }}
			defer pruefeJournal(t, "")()
			im := sandboxTestImage{7, probeDigest, probeImageID, probeImageID, false}
			r := sandboxProbeImage(t, d, dir, "libs", im, []byte("pass"), wheelFiles(t))
			if r.End != "ok" || exists(dir+"/pull") {
				t.Fatalf("Kalter Cache: %s/%s", r.End, r.Detail)
			}
		})
	}
}
