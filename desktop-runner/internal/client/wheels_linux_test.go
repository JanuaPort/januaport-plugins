package client

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"github.com/januaport/januaport-plugins/laufkern/frame"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
)

const sampleWheel = "wheels/demo-1-cp312-cp312-manylinux_2_41_x86_64.whl"

func wheelFiles(t *testing.T) map[string][]byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, name := range []string{"demo/mod.py", "test.pth"} {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write([]byte("import sys\n")); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return map[string][]byte{sampleWheel: b.Bytes(), "requirements.lock": []byte("demo==1 --hash=sha256:" + sum(b.Bytes()) + "\n")}
}

func wheelRun(t *testing.T, dir, rt string, files map[string][]byte) Result {
	t.Helper()
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	t.Setenv("P4_CLI", dir)
	t.Setenv("P4_RUNTIME", rt)
	t.Setenv("P4_MODE", "ok")
	cli := ExecDocker{Path: os.Args[0], prefix: []string{"-test.run=^TestSandboxCLI$", "--"}}
	return sandboxProbe(t, cli, dir, "libs", probeDigest, []byte("pass"), files)
}

func TestWheelsAblehnung(t *testing.T) {
	for _, tc := range []struct{ name, why string }{
		{"demo-1-cp312-cp312-win_amd64.whl", "manylinux"},
		{"demo-1-cp312-cp312-manylinux_2_42_x86_64.whl", "manylinux"},
		{"demo.tar.gz", "kein Wheel"}, {"extra-1-py3-none-any.whl", "ohne Eintrag"},
		{"demo-1-py3-none-any.whl", "zwei Wheels"},
		{"hash", "SHA-256"}, {"lock", "requirements.lock"}, {"zip", "libs_invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := wheelFiles(t)
			name := strings.TrimPrefix(sampleWheel, "wheels/")
			switch tc.name {
			case "hash":
				files[sampleWheel] = []byte("falsch")
			case "lock":
				delete(files, "requirements.lock")
			case "zip":
				files[sampleWheel] = []byte("kein Zip")
				files["requirements.lock"] = []byte("demo==1 --hash=sha256:" + sum(files[sampleWheel]))
			default:
				name = tc.name
				files["wheels/"+name] = files[sampleWheel]
				if tc.why != "zwei Wheels" && tc.why != "ohne Eintrag" {
					delete(files, sampleWheel)
				}
			}
			dir := t.TempDir()
			r := wheelRun(t, dir, "Podman", files)
			if r.End != "refused" || r.Detail != "state" || !strings.Contains(r.Log, name) || !strings.Contains(r.Log, tc.why) {
				t.Fatalf("%s/%s %q", r.End, r.Detail, r.Log)
			}
			if _, err := os.Stat(dir + "/pull"); !os.IsNotExist(err) {
				t.Fatal("Pull trotz Ablehnung")
			}
		})
	}
}

func TestWheelsGolden(t *testing.T) {
	for _, rt := range []string{"Podman", "Docker"} {
		t.Run(rt, func(t *testing.T) {
			dir := t.TempDir()
			files := wheelFiles(t)
			hash := sum(files["requirements.lock"])
			r := wheelRun(t, dir, rt, files)
			if r.End != "ok" {
				t.Fatalf("%s/%s %s", r.End, r.Detail, r.Log)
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
			if json.Unmarshal(raw, &j) != nil || j.Libs != hash || len(j.Files) != 2 || j.Files[0].Path != "jnpt-desktop.yaml" || j.Files[1].Path != "main.py" || !bytes.Contains(j.Input, []byte(strings.Repeat("f", 64))) {
				t.Fatal(string(raw))
			}
			want := sandboxDockerGolden(dir + "/jnpt-seccomp.json")
			src := dir + "-libs/" + hash
			dst := "/libs/" + hash
			bind := []string{"--mount", "type=bind,src=" + src + ",dst=" + dst + ",readonly"}
			if rt == "Podman" {
				want[slices.Index(want, "--tmpfs")+1] = "/work:size=67108864,noexec,nosuid,nodev,mode=0700,U"
				bind = []string{"-v", src + ":" + dst + ":ro,nosuid,nodev"}
			}
			want = append(want[:len(want)-4], bind...)
			want = append(want, "--entrypoint", "/usr/local/bin/python3", probeRepo+"@"+probeDigest, "-I", "-S", "-B", "-c", "Prüfung", dst)
			args, err := os.ReadFile(dir + "/args")
			if err != nil || !bytes.Equal(args, encode(want)) {
				t.Fatal(string(args), err)
			}
		})
	}
}

func TestWheelsCache(t *testing.T) {
	dir := t.TempDir()
	files := wheelFiles(t)
	hash := sum(files["requirements.lock"])
	root := dir + "-libs"
	cache := wheelCache{dir: root, cipher: testCipher{}}
	tree := root + "/" + hash
	mod := tree + "/demo/mod.py"
	run := func() {
		t.Helper()
		if r := wheelRun(t, dir, "Podman", files); r.End != "ok" {
			t.Fatalf("%s/%s %s", r.End, r.Detail, r.Log)
		}
		b, err := os.ReadFile(mod)
		if err != nil || string(b) != "import sys\n" {
			t.Fatal("kein geprüfter Inhalt", err)
		}
	}
	run()
	if err := filepath.Walk(tree, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		mode := os.FileMode(0644)
		if info.IsDir() {
			mode = 0755
		}
		if info.Mode().Perm() != mode || int(info.Sys().(*syscall.Stat_t).Uid) != os.Geteuid() {
			t.Fatal(path, info.Mode())
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	before, _ := os.Stat(mod)
	run()
	after, _ := os.Stat(mod)
	if !os.SameFile(before, after) {
		t.Fatal("erneut entpackt")
	}
	release, err := cache.Acquire(hash)
	if err != nil {
		t.Fatal(err)
	}
	if cache.Prune() == nil {
		t.Fatal("Prune während Leihe")
	}
	release()
	if _, err = os.Stat(mod); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(mod, []byte("import os\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err = cache.Acquire(hash); err == nil {
		t.Fatal("Manipulation akzeptiert")
	}
	run()
	if err = os.Chmod(mod, 0666); err != nil {
		t.Fatal(err)
	}
	if _, err = cache.Acquire(hash); err == nil {
		t.Fatal("Schreibrecht akzeptiert")
	}
	if err = cache.Prune(); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(tree); !os.IsNotExist(err) {
		t.Fatal("Prune")
	}
	if err = os.MkdirAll(root+"/.build-crash/ready/"+hash, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err = cache.Acquire(hash); err == nil {
		t.Fatal("Staging akzeptiert")
	}
	run()
}

func TestWheelsAbbruch(t *testing.T) {
	files := wheelFiles(t)
	files["wheels/z-1-py3-none-any.whl"] = []byte("defekt")
	files["requirements.lock"] = append(files["requirements.lock"], "z==1 --hash=sha256:"+sum([]byte("defekt"))+"\n"...)
	dir := t.TempDir()
	r := wheelRun(t, dir, "Docker", files)
	if r.End != "refused" || r.Detail != "state" || !strings.Contains(r.Log, "z-1-py3-none-any.whl") {
		t.Fatal(r.End, r.Detail, r.Log)
	}
	if _, err := os.Stat(dir + "-libs/" + sum(files["requirements.lock"])); !os.IsNotExist(err) {
		t.Fatal("halber Baum")
	}
}
