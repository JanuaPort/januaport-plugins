package store

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/januaport/januaport-plugins/script-runner/internal/contract"
	"github.com/januaport/januaport-plugins/script-runner/internal/fetcher"
	"github.com/januaport/januaport-plugins/script-runner/internal/gitobjects"
	"github.com/januaport/januaport-plugins/script-runner/internal/huelle"
	"github.com/januaport/januaport-plugins/script-runner/internal/huelle/huelletest"
	"github.com/januaport/januaport-plugins/script-runner/internal/storagepins"
)

const libsDir = "pakete/auswertung/3"

func libsRepo(t *testing.T, format string, change func(r *testRepo)) (*Store, *testRepo, string) {
	t.Helper()
	r := newRepo(t, format)
	r.write(libsDir+"/requirements.lock", "lock\n")
	r.write(libsDir+"/wheels/b-1.0-py3-none-any.whl", "WHEEL-B")
	r.write(libsDir+"/wheels/a-1.0-py3-none-any.whl", "WHEEL-A")
	if change != nil {
		change(r)
	}
	return Open(r.gitDir()), r, r.commit()
}

// #2224 (A1): aus (Commit, Paketordner) kommen Lock, Wheels und Baum-ID.
func TestLoadLibsPackage(t *testing.T) {
	for _, format := range []string{"sha1", "sha256"} {
		t.Run(format, func(t *testing.T) {
			s, r, commit := libsRepo(t, format, nil)
			p, err := s.LoadLibsPackage(context.Background(), commit, libsDir)
			if err != nil {
				t.Fatal(err)
			}
			if string(p.Lock) != "lock\n" {
				t.Fatalf("Lock = %q", p.Lock)
			}
			if len(p.Wheels) != 2 || p.Wheels[0].Name != "a-1.0-py3-none-any.whl" || p.Wheels[0].BlobID != r.git("rev-parse", commit+":"+libsDir+"/wheels/a-1.0-py3-none-any.whl") {
				t.Fatalf("Wheels = %+v", p.Wheels)
			}
			if p.TreeID != r.git("rev-parse", commit+":"+libsDir) {
				t.Fatalf("TreeID = %q", p.TreeID)
			}
		})
	}
}

// Ein Paket ohne wheels/ ist lesbar; ob das Lock dazu passt, entscheidet der Plan.
func TestLoadLibsPackageWithoutWheels(t *testing.T) {
	r := newRepo(t, "sha1")
	r.write(libsDir+"/requirements.lock", "lock\n")
	commit := r.commit()
	p, err := Open(r.gitDir()).LoadLibsPackage(context.Background(), commit, libsDir)
	if err != nil || len(p.Wheels) != 0 {
		t.Fatalf("%+v %v", p, err)
	}
}

// A1: im Paketordner stehen nur requirements.lock und wheels/*.whl.
func TestLoadLibsPackageRejects(t *testing.T) {
	remove := func(r *testRepo, p string) {
		if err := os.RemoveAll(filepath.Join(r.dir, p)); err != nil {
			t.Fatal(err)
		}
	}
	link := func(r *testRepo, p string) {
		if err := os.Symlink("x", filepath.Join(r.dir, p)); err != nil {
			t.Fatal(err)
		}
	}
	for name, tc := range map[string]struct {
		change func(r *testRepo)
		reason string
	}{
		"Zusatzdatei":     {func(r *testRepo) { r.write(libsDir+"/README.md", "x") }, contract.ReasonLibsInvalid},
		"Zusatzordner":    {func(r *testRepo) { r.write(libsDir+"/docs/a", "x") }, contract.ReasonLibsInvalid},
		"Skript im Paket": {func(r *testRepo) { r.write(libsDir+"/jnpt-script.yaml", "x") }, contract.ReasonLibsInvalid},
		"Lock fehlt":      {func(r *testRepo) { remove(r, libsDir+"/requirements.lock") }, contract.ReasonLibsInvalid},
		"Lock ist Ordner": {func(r *testRepo) {
			remove(r, libsDir+"/requirements.lock")
			r.write(libsDir+"/requirements.lock/x", "x")
		}, contract.ReasonLibsInvalid},
		"wheels ist Datei":      {func(r *testRepo) { remove(r, libsDir+"/wheels"); r.write(libsDir+"/wheels", "x") }, contract.ReasonLibsInvalid},
		"kein .whl":             {func(r *testRepo) { r.write(libsDir+"/wheels/a.txt", "x") }, contract.ReasonLibsInvalid},
		"Unterordner in wheels": {func(r *testRepo) { r.write(libsDir+"/wheels/sub/a.whl", "x") }, contract.ReasonLibsInvalid},
		"Paketordner fehlt":     {func(r *testRepo) { remove(r, libsDir); r.write("x", "x") }, contract.ReasonLibsInvalid},
		"Symlink als Lock":      {func(r *testRepo) { remove(r, libsDir+"/requirements.lock"); link(r, libsDir+"/requirements.lock") }, contract.ReasonSymlink},
		"Symlink im Paket":      {func(r *testRepo) { link(r, libsDir+"/extra") }, contract.ReasonSymlink},
		"Symlink in wheels":     {func(r *testRepo) { link(r, libsDir+"/wheels/c.whl") }, contract.ReasonSymlink},
	} {
		t.Run(name, func(t *testing.T) {
			s, _, commit := libsRepo(t, "sha1", tc.change)
			_, err := s.LoadLibsPackage(context.Background(), commit, libsDir)
			if got := invalidReason(t, err); got != tc.reason {
				t.Fatalf("Grund %q, want %q", got, tc.reason)
			}
		})
	}
}

// storageBundle ist ein freigegebener Speicher-Pin auf den Bytes pkg.
type storageBundle struct {
	t    *testing.T
	root string
	pin  storagepins.Pin
	now  time.Time
}

// approveBundle geht den echten Weg: signierte Liste, Abholer, Karenz.
func approveBundle(t *testing.T, pin storagepins.Pin, pkg []byte) *storageBundle {
	t.Helper()
	x := &storageBundle{t: t, root: t.TempDir(), pin: pin, now: time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)}
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	keys := t.TempDir()
	write := func(p string, b []byte) {
		t.Helper()
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(keys, "runner-pins.pub"), []byte(base64.StdEncoding.EncodeToString(pub)+"\n"))
	if err := os.MkdirAll(filepath.Join(x.root, "speicher/inbox/pkg"), 0o700); err != nil {
		t.Fatal(err)
	}
	publish := func() {
		m := storagepins.Manifest{Purpose: storagepins.Purpose, Version: 1, Source: "speicher", Seq: 1, IssuedAt: x.now.Format(time.RFC3339), Pins: []storagepins.Pin{pin}}
		b, _ := json.Marshal(m)
		b, err := gitobjects.Canonical(b)
		if err != nil {
			t.Fatal(err)
		}
		b, _ = json.Marshal(storagepins.Signed{Manifest: b, Sig: base64.StdEncoding.EncodeToString(ed25519.Sign(key, b))})
		write(filepath.Join(x.root, "speicher/inbox/list.json"), b)
	}
	f := fetcher.New(fetcher.Config{StoreDir: x.root, KeyPath: filepath.Join(keys, "runtime-key"), StorageNow: func() time.Time { return x.now }})
	f.StorageOnce()
	x.now = x.now.Add(13 * time.Minute)
	publish()
	write(x.packagePath(), pkg)
	f.StorageOnce()
	state, _, err := storagepins.ReadState(filepath.Join(x.root, "speicher"))
	if err != nil || len(state.Approved) != 1 {
		t.Fatalf("keine Freigabe: %+v %v", state, err)
	}
	return x
}

func (x *storageBundle) packagePath() string {
	return filepath.Join(x.root, "speicher/inbox/pkg", x.pin.Name+"-"+x.pin.Commit+".pkg")
}

func (x *storageBundle) store() *Store {
	return OpenStorage(filepath.Join(x.root, "speicher"), x.pin, func() time.Time { return x.now })
}

// replace legt andere Bytes ab und trägt ihre Prüfsumme in die Freigabe ein:
// So prüft allein das erneute Lesen.
func (x *storageBundle) replace(pkg []byte) {
	x.t.Helper()
	state, _, err := storagepins.ReadState(filepath.Join(x.root, "speicher"))
	if err != nil {
		x.t.Fatal(err)
	}
	h := sha256.Sum256(pkg)
	state.Approved[0].PackageSHA256 = hex.EncodeToString(h[:])
	b, _ := json.Marshal(state)
	if err = storagepins.WriteFile(filepath.Join(x.root, "speicher/state.json"), b, storagepins.MaxListBytes); err != nil {
		x.t.Fatal(err)
	}
	if err = os.WriteFile(x.packagePath(), pkg, 0o600); err != nil {
		x.t.Fatal(err)
	}
}

func demoBundle(t *testing.T) (*storageBundle, *huelletest.Repo) {
	r := huelletest.New(huelletest.DemoFiles())
	pin := storagepins.Pin{Name: huelletest.DemoName, Commit: r.Commit, Path: huelletest.DemoPath, Algo: "sha256"}
	return approveBundle(t, pin, huelle.Write(r.Bundle(huelletest.DemoPath), r.Bundle(huelletest.DemoPackage))), r
}

// A3: neben dem Pin-Pfad öffnet die Quelle nur den abgeleiteten Paketpfad.
func TestStorageSourceOpensPinAndDerivedPackageOnly(t *testing.T) {
	x, r := demoBundle(t)
	s, ctx := x.store(), context.Background()
	tree, err := s.LoadSkippingWheels(ctx, r.Commit, huelletest.DemoPath)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(paths(tree), ","); got != "jnpt-script.yaml,main.py" {
		t.Fatalf("Skriptbaum = %s", got)
	}
	p, err := s.LoadLibsPackage(ctx, r.Commit, huelletest.DemoPackage)
	if err != nil || len(p.Wheels) != 1 || p.Wheels[0].Name != huelletest.DemoWheelName {
		t.Fatalf("Paket: %+v %v", p, err)
	}
	var out strings.Builder
	if _, err = s.CopyBlob(ctx, p.Wheels[0].BlobID, &out, 1<<20); err != nil || out.String() != string(huelletest.DemoWheel()) {
		t.Fatalf("Wheel: %v", err)
	}
	for _, path := range []string{"pakete/auswertung", "pakete", "scripts", "pakete/auswertung/3/wheels"} {
		if _, err := s.Load(ctx, r.Commit, path); err == nil {
			t.Errorf("fremder Pfad %q geöffnet", path)
		}
	}
	if err := s.CheckStorage(); err != nil {
		t.Fatal(err)
	}
}

// A2: das erneute Lesen vor dem Lauf verwirft jede Abweichung der Hülle.
func TestStorageRereadRefusesBrokenEnvelope(t *testing.T) {
	x, r := demoBundle(t)
	script, pkg := r.Bundle(huelletest.DemoPath), r.Bundle(huelletest.DemoPackage)
	other := huelletest.DemoFiles()
	other["x"] = "x"
	o := huelletest.New(other)
	good := huelle.Write(script, pkg)
	for name, b := range map[string][]byte{
		"ohne zweites Bündel": script,
		"Restbyte":            append(append([]byte(nil), good...), 'x'),
		"anderer Commit":      huelle.Write(script, o.Bundle(huelletest.DemoPackage)),
		"anderer Pfad":        huelle.Write(script, script),
		"abgeschnitten":       good[:len(good)-1],
	} {
		t.Run(name, func(t *testing.T) {
			x.replace(good)
			if err := x.store().CheckStorage(); err != nil {
				t.Fatalf("Gegenstück: %v", err)
			}
			x.replace(b)
			err := x.store().CheckStorage()
			if err == nil || invalidReason(t, err) != contract.ReasonHashMismatch {
				t.Fatalf("err = %v", err)
			}
			if _, err := x.store().Load(context.Background(), r.Commit, huelletest.DemoPath); err == nil {
				t.Fatal("Skriptbaum geliefert")
			}
		})
	}
}

// Probelauf: das geöffnete Paket im RAM, mit dem abgeleiteten Paketpfad.
func TestOpenPackageWithLibsDir(t *testing.T) {
	r := huelletest.New(huelletest.DemoFiles())
	b := huelle.Write(r.Bundle(huelletest.DemoPath), r.Bundle(huelletest.DemoPackage))
	p, err := huelle.Open(b, huelletest.DemoName, r.Commit, huelletest.DemoPath)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	s := OpenPackage(p.Objects, r.Commit, huelletest.DemoPath).WithLibsDir(p.Dir)
	if _, err := s.LoadLibsPackage(ctx, r.Commit, huelletest.DemoPackage); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load(ctx, r.Commit, "pakete/auswertung"); err == nil {
		t.Fatal("fremder Pfad geöffnet")
	}
	if _, err := OpenPackage(p.Objects, r.Commit, huelletest.DemoPath).LoadLibsPackage(ctx, r.Commit, huelletest.DemoPackage); err == nil {
		t.Fatal("ohne Freigabe des Paketpfads geöffnet")
	}
}
