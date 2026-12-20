package client

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/januaport/januaport-plugins/laufkern/frame"
	"golang.org/x/sys/unix"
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
		{"pip-1-py3-none-any.whl", "Paketinstallation"}, {"hash", "SHA-256"}, {"lock", "requirements.lock"}, {"zip", "libs_invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := wheelFiles(t)
			name := strings.TrimPrefix(sampleWheel, "wheels/")
			switch tc.name {
			case "pip-1-py3-none-any.whl":
				name = tc.name
				files["wheels/"+name] = files[sampleWheel]
				delete(files, sampleWheel)
				files["requirements.lock"] = bytes.Replace(files["requirements.lock"], []byte("demo"), []byte("pip"), 1)
			case "hash":
				files[sampleWheel] = []byte("falsch")
			case "lock":
				delete(files, "requirements.lock")
			case "zip":
				files[sampleWheel] = []byte("kein Zip")
				files["requirements.lock"] = []byte("demo==1 --hash=sha256:" + sum(files[sampleWheel]))
			default:
				name = tc.name
				files["wheels/"+name] = []byte(name)
				if tc.why != "zwei Wheels" && tc.why != "ohne Eintrag" {
					delete(files, sampleWheel)
				}
			}
			dir := t.TempDir()
			r := wheelRun(t, dir, "Podman", files)
			if r.End != "refused" || r.Detail != "state" || !strings.Contains(r.Log, name) || !strings.Contains(r.Log, tc.why) {
				t.Fatalf("%s/%s %q", r.End, r.Detail, r.Log)
			}
			if _, err := os.Stat(dir + "/image"); !os.IsNotExist(err) {
				t.Fatal("Image-Inspektion trotz Ablehnung")
			}
		})
	}
}

func FuzzWheelsArgumente(f *testing.F) {
	f.Add("--mount=type=bind,src=/,dst=/libs")
	f.Add("../" + strings.Repeat("a", 64) + ":rw")
	f.Fuzz(func(t *testing.T, input string) {
		if len(input) > 1024 || strings.ContainsRune(input, 0) {
			t.Skip()
		}
		t.Setenv("P3A_FUZZ", input)
		testWheelArguments(t)
	})
}
func TestWheelsGolden(t *testing.T) { testWheelArguments(t) }
func testWheelArguments(t *testing.T) {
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
			want = append(want, "--entrypoint", "/usr/local/bin/python3", probeImageID, "-I", "-S", "-B", "-c", mountCheck, dst)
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
	_, binding, _ := wheelPlan(files)
	cache := wheelCache{dir: root, cipher: testCipher{}, binding: binding}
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
	wrong := cache
	wrong.binding = sum([]byte("andere Wheel-Auswahl"))
	if _, err := wrong.Acquire(hash); err == nil {
		t.Fatal("andere Wheel-Auswahl akzeptiert")
	}
	for _, bad := range []string{"../" + filepath.Base(root) + "/" + hash, strings.ToUpper(hash), hash[:63]} {
		if _, err := cache.Acquire(bad); err == nil {
			t.Fatal("falscher Pfad", bad)
		}
	}
	before, _ := os.Stat(mod)
	run()
	after, _ := os.Stat(mod)
	if !os.SameFile(before, after) {
		t.Fatal("erneut entpackt")
	}
	// Nur Nlink ändert sich. Inhalt, Modus und versiegelter Baum bleiben gleich.
	outside := filepath.Join(t.TempDir(), "alias.py")
	if err := os.Link(mod, outside); err != nil {
		t.Fatal(err)
	}
	linked, err := os.Stat(outside)
	if err != nil || linked.Sys().(*syscall.Stat_t).Nlink != 2 || !os.SameFile(after, linked) {
		t.Fatal("Hardlink außerhalb des Cache-Baums fehlt", err)
	}
	if release, err := cache.Acquire(hash); err == nil {
		release()
		t.Fatal("Leihe trotz Hardlink außerhalb des Cache-Baums")
	}
	run()
	rebuilt, err := os.Stat(mod)
	if err != nil || os.SameFile(linked, rebuilt) || rebuilt.Sys().(*syscall.Stat_t).Nlink != 1 {
		t.Fatal("kein unabhängiger Neubau aus den Paketbytes", err)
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

func TestWheelsMountFehler(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	t.Setenv("P4_CLI", dir)
	t.Setenv("P4_MODE", "mountfehler")
	cli := ExecDocker{Path: os.Args[0], prefix: []string{"-test.run=^TestSandboxCLI$", "--"}}
	r := sandboxProbe(t, cli, dir, "libs", probeDigest, []byte("pass"), wheelFiles(t))
	if r.End != "refused" || r.Detail != "runtime" || !strings.Contains(r.Log, "nosuid,nodev") {
		t.Fatal(r.End, r.Detail, r.Log)
	}
	if _, err := os.Stat(dir + "/stdin"); !os.IsNotExist(err) {
		t.Fatal("Job trotz Mountfehler")
	}
}

func TestWheelsCacheTreffer(t *testing.T) {
	dir := t.TempDir()
	files := wheelFiles(t)
	if r := wheelRun(t, dir, "Docker", files); r.End != "ok" {
		t.Fatal(r.End, r.Detail, r.Log)
	}
	files[sampleWheel] = []byte("andere Bytes bei gleichem Lock")
	r := wheelRun(t, dir, "Docker", files)
	if r.End != "refused" || r.Detail != "state" || !strings.Contains(r.Log, "SHA-256") {
		t.Fatal(r.End, r.Detail, r.Log)
	}
}

func TestWheelsCachePfad(t *testing.T) {
	for _, mode := range []string{"link", "schreibbar", "eltern"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			root := dir + "-libs"
			want := "libs: Bibliothekscache nicht verfügbar oder ungültig"
			switch mode {
			case "eltern":
				want = "Elternordner " + filepath.Dir(root) + " ist für die Gruppe oder andere beschreibbar"
				if err := os.Chmod(filepath.Dir(dir), 0777); err != nil {
					t.Fatal(err)
				}
			case "link":
				target := t.TempDir()
				if err := os.Chmod(target, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, root); err != nil {
					t.Fatal(err)
				}
			default:
				if err := os.Mkdir(root, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.Chmod(root, 0777); err != nil {
					t.Fatal(err)
				}
			}
			r := wheelRun(t, dir, "Docker", wheelFiles(t))
			if r.End != "refused" || r.Detail != "state" || r.Log != want {
				t.Fatalf("%s/%s, Meldung %q, erwartet %q", r.End, r.Detail, r.Log, want)
			}
		})
	}
}

func s2Wheels(t *testing.T, root string) map[string][]byte {
	t.Helper()
	lock, err := os.ReadFile(filepath.Join(root, "requirements.lock"))
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(root, "wheels"))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for _, entry := range entries {
		data, err := os.ReadFile(filepath.Join(root, "wheels", entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		files["wheels/"+entry.Name()] = data
	}
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	w, err := z.Create("kanarie.pth")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.Write([]byte("import os; os.environ['JNPT_PTH']='aktiv'\n")); err != nil {
		t.Fatal(err)
	}
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	files["wheels/kanarie-1-py3-none-any.whl"] = b.Bytes()
	files["requirements.lock"] = append(lock, "\nkanarie==1 --hash=sha256:"+sum(b.Bytes())+"\n"...)
	return files
}

func TestWheelsWiderruf(t *testing.T) {
	dir := t.TempDir()
	files := wheelFiles(t)
	if r := wheelRun(t, dir, "Podman", files); r.End != "ok" {
		t.Fatal(r.End, r.Detail, r.Log)
	}
	state, err := OpenState(dir, testCipher{})
	if err != nil {
		t.Fatal(err)
	}
	e := Engine{State: state, Container: &DockerExecutor{LibsDir: dir + "-libs"}}
	if err = e.Revoke(); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(dir + "-libs/" + sum(files["requirements.lock"])); !os.IsNotExist(err) {
		t.Fatal("Cache nach Widerruf")
	}
}

type crashSource struct{ wheelSource }

func (s crashSource) Fetch(ctx context.Context, file string, dst io.Writer, max int64) error {
	if strings.HasPrefix(file, "z-") {
		os.Exit(73)
	}
	return s.wheelSource.Fetch(ctx, file, dst, max)
}

// Ein echter Prozessabbruch nach dem ersten entpackten Wheel umgeht alle defers.
func TestWheelsAbsturz(t *testing.T) {
	files := wheelFiles(t)
	files["wheels/z-1-py3-none-any.whl"] = []byte("zweites")
	files["requirements.lock"] = append(files["requirements.lock"], "z==1 --hash=sha256:"+sum([]byte("zweites"))+"\n"...)
	plan, binding, err := wheelPlan(files)
	if err != nil {
		t.Fatal(err)
	}
	root := os.Getenv("JNPT_CRASH_LIBS")
	if root != "" {
		cache := wheelCache{dir: root, cipher: testCipher{}, binding: binding}
		t.Fatal(cache.Ensure(t.Context(), plan, crashSource{files}))
	}
	root = filepath.Join(t.TempDir(), "libs")
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestWheelsAbsturz$")
	cmd.Env = append(os.Environ(), "JNPT_CRASH_LIBS="+root)
	var exit *exec.ExitError
	if err = cmd.Run(); !errors.As(err, &exit) || exit.ExitCode() != 73 {
		t.Fatal(err)
	}
	staged, err := filepath.Glob(root + "/.build-*/stage/*/demo/mod.py")
	if err != nil || len(staged) != 1 {
		t.Fatal(staged, err)
	}
	if _, err = os.Stat(filepath.Join(root, plan.Lock.Hash)); !os.IsNotExist(err) {
		t.Fatal("unfertiger Stand sichtbar")
	}
	cache := wheelCache{dir: root, cipher: testCipher{}, binding: binding}
	if _, err = cache.Acquire(plan.Lock.Hash); err == nil {
		t.Fatal("Leihe nach Absturz")
	}
	if err = cache.Prune(); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(staged[0]); !os.IsNotExist(err) {
		t.Fatal("Absturzrest")
	}
}

func TestWheelsHashVorPlattenzugriff(t *testing.T) {
	for _, hash := range []string{"../test", strings.Repeat("a", 63), strings.Repeat("A", 64)} {
		dir := filepath.Join(t.TempDir(), "cache")
		c := wheelCache{dir: dir}
		if _, err := c.Acquire(hash); err == nil {
			t.Fatal(hash)
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Fatal("Plattenzugriff trotz falschem Hash")
		}
	}
}

func TestWheelsHostMount(t *testing.T) {
	const both = unix.ST_NOSUID | unix.ST_NODEV
	const want = "libs_dir muss mit nosuid,nodev eingehängt sein (Runbook Abschnitt Bibliotheken)"
	for _, rt := range []string{"Docker", "Podman"} {
		t.Run(rt, func(t *testing.T) {
			for _, tc := range []struct {
				name  string
				flags uint64
				err   error
			}{
				{"ohne", 0, nil}, {"nur-nosuid", unix.ST_NOSUID, nil}, {"nur-nodev", unix.ST_NODEV, nil}, {"Lesefehler", both, unix.EIO},
			} {
				t.Run(tc.name, func(t *testing.T) {
					dir := t.TempDir()
					t.Setenv("GORACE", "atexit_sleep_ms=0")
					t.Setenv("P4_CLI", dir)
					t.Setenv("P4_RUNTIME", rt)
					t.Setenv("P4_MODE", "ok")
					d := &DockerExecutor{CLI: ExecDocker{Path: os.Args[0], prefix: []string{"-test.run=^TestSandboxCLI$", "--"}}, LibsDir: dir + "-libs"}
					flags := uint64(both | unix.ST_RELATIME)
					var readErr error
					calls := 0
					d.statfs = func(path string) (uint64, error) {
						calls++
						if path != dir+"-libs" {
							t.Fatalf("statfs auf %q", path)
						}
						return flags, readErr
					}
					files := wheelFiles(t)
					run := func() Result { return sandboxProbeExecutor(t, d, dir, "libs", probeDigest, []byte("pass"), files) }
					if r := run(); r.End != "ok" {
						t.Fatalf("gültiger Mount: %s/%s %s", r.End, r.Detail, r.Log)
					}
					for _, name := range []string{"image", "args"} {
						if err := os.Remove(dir + "/" + name); err != nil {
							t.Fatal(err)
						}
					}
					flags, readErr = tc.flags, tc.err
					r := run()
					if r.End != "refused" || r.Detail != "runtime" || r.Log != want {
						t.Fatalf("Cache-Treffer: %s/%s, %.96q, statfs-Aufrufe %d", r.End, r.Detail, r.Log, calls)
					}
					if calls != 2 {
						t.Fatalf("statfs-Aufrufe %d", calls)
					}
					for _, name := range []string{"image", "pull", "args"} {
						if _, err := os.Stat(dir + "/" + name); !os.IsNotExist(err) {
							t.Fatal("Containeraufruf trotz unsicherem Mount", name)
						}
					}
					if r = sandboxProbeExecutor(t, d, dir, "ok", probeDigest, []byte("pass")); r.End != "ok" || calls != 2 {
						t.Fatalf("Lauf ohne Libs: %s, statfs-Aufrufe %d", r.End, calls)
					}
				})
			}
		})
	}
}
