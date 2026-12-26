package mediator

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/januaport/januaport-plugins/laufkern/frame"
	"github.com/januaport/januaport-plugins/script-runner/internal/contract"
	"github.com/januaport/januaport-plugins/script-runner/internal/huelle"
	"github.com/januaport/januaport-plugins/script-runner/internal/huelle/huelletest"
	"github.com/januaport/januaport-plugins/script-runner/internal/probegrant"
	"github.com/januaport/januaport-plugins/script-runner/internal/storagepins"
)

// Bibliothekspakete (#2224): Lock und Wheels liegen im Paketordner desselben
// Commits; das Skript bekommt davon nur die entpackten Bibliotheken.

const paketDir = "pakete/auswertung/1"

var paketContent = libsPin{libs: []testLib{demoLib, helperLib}}

func paketPin(dir, name, ref string) libsPin {
	return libsPin{dir: dir, name: name, skipLock: true, manifestTail: "requirements: " + ref + "/requirements.lock\n"}
}

// writePaket schreibt den Paketordner dir mit Lock und Wheels.
func writePaket(t *testing.T, f *fixture, dir string, p libsPin) {
	t.Helper()
	f.write(dir+"/requirements.lock", p.lockText(t))
	for _, l := range p.libs {
		b := l.bytes(t)
		if l.tamper {
			b = append([]byte(nil), b...)
			b[len(b)/2] ^= 0xff
		}
		f.write(dir+"/wheels/"+l.fileName(), string(b))
	}
}

func paketEnv(t *testing.T, pinsDef []libsPin, extra func(f *fixture)) (*env, *fixture) {
	t.Helper()
	fx := newFixtureWith(t, func(f *fixture) {
		writePaket(t, f, paketDir, paketContent)
		for _, p := range pinsDef {
			p.write(t, f)
		}
		if extra != nil {
			extra(f)
		}
	})
	rows := make([]pinRow, 0, len(pinsDef))
	for _, p := range pinsDef {
		rows = append(rows, p.row(fx))
	}
	return newEnvFx(t, fx, rows), fx
}

// pinPackage liest das Feld `package` eines Pins aus tools/list.
func (e *env) pinPackage(name string) *contract.PinPackage {
	e.t.Helper()
	b, _ := json.Marshal(e.listTools().Meta[contract.MetaRunner])
	var meta contract.RunnerMeta
	if err := json.Unmarshal(b, &meta); err != nil {
		e.t.Fatal(err)
	}
	for _, p := range meta.Pins {
		if p.Name == name {
			return p.Package
		}
	}
	e.t.Fatalf("Pin %s nicht in tools/list", name)
	return nil
}

func jobNames(j frame.Job) []string {
	var names []string
	for _, f := range j.Files {
		names = append(names, f.Path)
	}
	sort.Strings(names)
	return names
}

// Zwei Pins mit demselben Paket: ein entpackter Baum, Job ohne Paketdateien.
func TestPackagePinsShareOnePreparedTree(t *testing.T) {
	a, b := paketPin("eins", "eins", paketDir), paketPin("zwei", "zwei", paketDir)
	e, _ := paketEnv(t, []libsPin{a, b}, nil)
	hash := paketContent.lockHash(t)
	for _, name := range []string{"eins", "zwei"} {
		var job frame.Job
		done := e.oneRun("i-"+name, func(g *fakeGuard, j frame.Job) { job = j; g.exited(0) })
		e.waitReady(name)
		res := e.mustCall(name, map[string]any{})
		<-done
		assertEnd(t, res, contract.EndOK, "")
		if job.Libs != hash {
			t.Fatalf("%s: job.Libs = %q, want %q", name, job.Libs, hash)
		}
		if got := strings.Join(jobNames(job), ","); got != "jnpt-script.yaml,main.py" {
			t.Fatalf("%s: Job-Dateien = %s", name, got)
		}
		want := contract.PinPackage{Name: "auswertung", Number: 1, LockSHA256: hash}
		if got := e.pinPackage(name); got == nil || *got != want {
			t.Fatalf("%s: package = %+v", name, got)
		}
	}
	if n := e.m.libs.PreparedCount(); n != 1 {
		t.Fatalf("PreparedCount = %d, want 1", n)
	}
	if got := dirNames(t, e.libs); len(got) != 1 || got[0] != hash {
		t.Fatalf("libs = %v", got)
	}
	// Die Pins fallen weg: Das Aufräumen rechnet mit dem Lock des Pakets.
	e.writePins([]pinRow{})
	waitFor(t, "libs geräumt", func() bool { return len(dirNames(t, e.libs)) == 0 })
}

// Ein Pin mit eigenem Lock meldet kein Paket.
func TestOwnLockPinReportsNoPackage(t *testing.T) {
	def := libsPin{dir: "libs-pin", name: "libs_pin", libs: []testLib{demoLib}}
	e, _ := libsEnv(t, []libsPin{def})
	dialGuard(t, e.sock, "bereit", 2)
	e.waitReady("libs_pin")
	if got := e.pinPackage("libs_pin"); got != nil {
		t.Fatalf("package = %+v", got)
	}
}

// A1/A3: jede Abweichung ist ein endgültiger invalid-Grund, nie ein Werkzeug.
func TestPackagePinReasonsFailClosed(t *testing.T) {
	const dir = "skript"
	pin := paketPin(dir, "paket_pin", paketDir)
	for name, tc := range map[string]struct {
		def    libsPin
		extra  func(t *testing.T, f *fixture)
		reason string
	}{
		"eigenes Lock daneben": {pin, func(t *testing.T, f *fixture) { f.write(dir+"/requirements.lock", paketContent.lockText(t)) }, contract.ReasonLibsInvalid},
		"wheels daneben":       {pin, func(_ *testing.T, f *fixture) { f.write(dir+"/wheels/x-1.0-py3-none-any.whl", "x") }, contract.ReasonLibsInvalid},
		"wheels als Datei":     {pin, func(_ *testing.T, f *fixture) { f.write(dir+"/wheels", "x") }, contract.ReasonLibsInvalid},
		"Zusatzdatei im Paket": {pin, func(_ *testing.T, f *fixture) { f.write(paketDir+"/README.md", "x") }, contract.ReasonLibsInvalid},
		"Paket fehlt":          {paketPin(dir, "paket_pin", "pakete/auswertung/2"), nil, contract.ReasonLibsInvalid},
		"Wheel abweichend": {paketPin(dir, "paket_pin", "pakete/kaputt/1"), func(t *testing.T, f *fixture) {
			l := demoLib
			l.tamper = true
			writePaket(t, f, "pakete/kaputt/1", libsPin{libs: []testLib{l}})
		}, contract.ReasonLibsHashMismatch},
		"falsche Plattform": {paketPin(dir, "paket_pin", "pakete/win/1"), func(t *testing.T, f *fixture) {
			writePaket(t, f, "pakete/win/1", libsPin{libs: []testLib{{dist: "win", version: "1.0", tag: "cp312-cp312-win_amd64", files: map[string]string{"win/__init__.py": ""}}}})
		}, contract.ReasonLibsPlatform},
	} {
		t.Run(name, func(t *testing.T) {
			var extra func(f *fixture)
			if tc.extra != nil {
				extra = func(f *fixture) { tc.extra(t, f) }
			}
			e, _ := paketEnv(t, []libsPin{tc.def}, extra)
			state, reason := e.waitPinSettled("paket_pin")
			if state != contract.StateInvalid || reason != tc.reason {
				t.Fatalf("Pin = %s/%s, want invalid/%s", state, reason, tc.reason)
			}
			for _, tool := range e.listTools().Tools {
				if tool.Name == "paket_pin" {
					t.Fatal("Werkzeug sichtbar")
				}
			}
		})
	}
}

// A3: liegt der Paketordner im Skriptordner, kämen Paketdateien in den
// Skriptbaum. Der Pin ist ungültig.
func TestPackageInsideScriptFolderIsRefused(t *testing.T) {
	for name, dir := range map[string]string{"darüber": "pakete/auswertung", "ganz oben": "pakete"} {
		t.Run(name, func(t *testing.T) {
			e, _ := paketEnv(t, []libsPin{paketPin(dir, "drin", paketDir)}, nil)
			state, reason := e.waitPinSettled("drin")
			if state != contract.StateInvalid || reason != contract.ReasonLibsInvalid {
				t.Fatalf("Pin = %s/%s", state, reason)
			}
		})
	}
}

// --- Speicher-Quelle: die Golden-Hülle vom Kern bis in den Job ---

type demoStore struct {
	repo   *huelletest.Repo
	bundle *bundleFor
}

func demoHull(files map[string]string) demoStore {
	r := huelletest.New(files)
	return demoStore{repo: r, bundle: &bundleFor{
		pin:         storagepins.Pin{Name: huelletest.DemoName, Commit: r.Commit, Path: huelletest.DemoPath, Algo: "sha256"},
		pkg:         huelle.Write(r.Bundle(huelletest.DemoPath), r.Bundle(huelletest.DemoPackage)),
		contentType: huelle.ContentType,
	}}
}

// settleOnCleanup vor dem Vermittler aufrufen: Serve wartet nicht auf seine
// Abgleichschleife, die sonst beim Löschen der Testordner noch schreiben kann.
func settleOnCleanup(t *testing.T) {
	t.Helper()
	t.TempDir() // meldet das Löschen an; es läuft damit nach der Pause
	t.Cleanup(func() { time.Sleep(200 * time.Millisecond) })
}

func demoLockHash(t *testing.T) string {
	t.Helper()
	return libsPin{lockOverride: huelletest.Lock("demo", "1.0", huelletest.DemoWheel())}.lockHash(t)
}

func TestStorageEnvelopeRunsWithPackageLibs(t *testing.T) {
	d := demoHull(huelletest.DemoFiles())
	settleOnCleanup(t)
	x := newStorageAdapterFor(t, d.bundle)
	x.approve()
	g := dialGuard(t, x.e.sock, "paket-run", 2)
	x.e.waitReady(huelletest.DemoName)
	want := contract.PinPackage{Name: "auswertung", Number: 3, LockSHA256: demoLockHash(t)}
	if got := x.e.pinPackage(huelletest.DemoName); got == nil || *got != want {
		t.Fatalf("package = %+v, want %+v", got, want)
	}
	jobs := make(chan frame.Job, 1)
	go func() { j := g.job(); jobs <- j; g.exited(0) }()
	res, err := x.e.call(huelletest.DemoName, map[string]any{}, d.repo.Commit)
	if err != nil {
		t.Fatal(err)
	}
	assertEnd(t, res, contract.EndOK, "")
	j := <-jobs
	if got := strings.Join(jobNames(j), ","); got != "jnpt-script.yaml,main.py" || j.Libs != want.LockSHA256 {
		t.Fatalf("Job: %s libs=%s", got, j.Libs)
	}
	// Fähigkeit: genau einmal mit genau diesem Wert, nur an den Paketrouten.
	x.mu.Lock()
	defer x.mu.Unlock()
	if len(x.packageHeaders) == 0 {
		t.Fatal("kein Paketabruf")
	}
	for _, h := range x.packageHeaders {
		if v := h.Values("X-Jnpt-Bibliothekspaket"); len(v) != 1 || v[0] != "1" {
			t.Fatalf("Fähigkeitskopf = %v", v)
		}
	}
}

// Kopf und Bytes müssen zueinander passen, sonst wird nichts abgelegt.
func TestCourierRefusesContentTypeMismatch(t *testing.T) {
	d := demoHull(huelletest.DemoFiles())
	plain := d.repo.Bundle(huelletest.DemoPath)
	for name, tc := range map[string]struct {
		body []byte
		ct   string
		ok   bool
	}{
		"Hülle mit ihrem Typ":     {d.bundle.pkg, huelle.ContentType, true},
		"Bündel ohne Typ":         {plain, "", true},
		"Bündel mit seinem Typ":   {plain, "application/vnd.jnpt.gitobjects.v1", true},
		"Hülle ohne den Typ":      {d.bundle.pkg, "application/vnd.jnpt.gitobjects.v1", false},
		"Hülle mit Zusatz im Typ": {d.bundle.pkg, huelle.ContentType + "; q=1", false},
		"Typ ohne Hülle":          {plain, huelle.ContentType, false},
	} {
		t.Run(name, func(t *testing.T) {
			b := *d.bundle
			b.pkg, b.contentType = tc.body, tc.ct
			x := newStorageAdapterFor(t, &b)
			_, err := storagepins.ReadFile(x.pkgPath(), storagepins.MaxPackageBytes)
			if (err == nil) != tc.ok {
				t.Fatalf("abgelegt = %v, want %v", err == nil, tc.ok)
			}
		})
	}
}

// --- Probelauf (A6) ---

func probeFiles(change func(map[string]string)) (*huelletest.Repo, []byte) {
	files := huelletest.DemoFiles()
	files[huelletest.DemoPath+"/main.py"] = probeMain
	if change != nil {
		change(files)
	}
	r := huelletest.New(files)
	return r, huelle.Write(r.Bundle(huelletest.DemoPath), r.Bundle(huelletest.DemoPackage))
}

func (r *probeRig) probeHull(t *testing.T, commit string, body []byte, ct string) *contract.Run {
	t.Helper()
	r.clock.Add(int64(1e9))
	r.commit = commit
	r.mu.Lock()
	r.servePk = body
	r.mu.Unlock()
	r.setProbeHandler(func(w http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.reqs = append(r.reqs, probeRequest{req.Method, req.URL.RequestURI(), req.Header.Get("Authorization"), strings.Join(req.Header.Values("X-Jnpt-Bibliothekspaket"), ",")})
		w.Header().Set("Content-Type", ct)
		_, _ = w.Write(r.servePk)
	})
	res := r.call(t, probeName, r.grantFor(t, func(g *probegrant.Grant) { g.Commit = commit }), nil)
	b, _ := json.Marshal(res.Meta[contract.MetaRun])
	var run contract.Run
	if err := json.Unmarshal(b, &run); err != nil {
		t.Fatal(err)
	}
	return &run
}

func newPackageProbeRig(t *testing.T) *probeRig {
	t.Helper()
	settleOnCleanup(t)
	x := newStorageAdapterFor(t, demoHull(huelletest.DemoFiles()).bundle)
	r := newProbeRigOn(t, x)
	r.e.waitReady(huelletest.DemoName)
	return r
}

func TestProbeWithPackageRunsOnTheBaseLibs(t *testing.T) {
	r := newPackageProbeRig(t)
	repo, body := probeFiles(nil)
	jobs := make(chan frame.Job, 1)
	r.answerOnce(t, "paket-probe", jobs)
	run := r.probeHull(t, repo.Commit, body, huelle.ContentType)
	if run.End != contract.EndOK {
		t.Fatalf("run = %+v", run)
	}
	j := <-jobs
	var main string
	for _, f := range j.Files {
		if f.Path == "main.py" {
			b, _ := base64.StdEncoding.DecodeString(f.DataB64)
			main = string(b)
		}
	}
	if got := strings.Join(jobNames(j), ","); got != "jnpt-script.yaml,main.py" || j.Libs != demoLockHash(t) || main != probeMain {
		t.Fatalf("Job: %s libs=%s main=%q", got, j.Libs, main)
	}
	reqs := r.requests()
	if len(reqs) != 1 || reqs[0].Libs != "1" {
		t.Fatalf("Fähigkeitskopf der Probe: %+v", reqs)
	}
}

// Gleicher Verweis, anderer Paketinhalt: abgewiesen, auch bei gleichem Lock.
func TestProbeRefusesAnotherPackageContent(t *testing.T) {
	r := newPackageProbeRig(t)
	sameLock, sameLockBody := probeFiles(func(f map[string]string) {
		f[huelletest.DemoPackage+"/wheels/"+huelletest.DemoWheelName] = "andere Bytes"
	})
	otherLock, otherLockBody := probeFiles(func(f map[string]string) {
		f[huelletest.DemoPackage+"/requirements.lock"] += "# neu\n"
	})
	ownLock, _ := probeFiles(func(f map[string]string) {
		f[huelletest.DemoPath+"/requirements.lock"] = f[huelletest.DemoPackage+"/requirements.lock"]
	})
	ownBody := huelle.Write(ownLock.Bundle(huelletest.DemoPath), ownLock.Bundle(huelletest.DemoPackage))
	plain, _ := probeFiles(nil)
	for name, tc := range map[string]struct {
		commit string
		body   []byte
		ct     string
	}{
		"gleiches Lock, anderes Wheel": {sameLock.Commit, sameLockBody, huelle.ContentType},
		"anderes Lock":                 {otherLock.Commit, otherLockBody, huelle.ContentType},
		"eigenes Lock daneben":         {ownLock.Commit, ownBody, huelle.ContentType},
		"ohne zweites Bündel":          {plain.Commit, plain.Bundle(huelletest.DemoPath), "application/vnd.jnpt.gitobjects.v1"},
	} {
		t.Run(name, func(t *testing.T) {
			run := r.probeHull(t, tc.commit, tc.body, tc.ct)
			if run.End != contract.EndRefused || run.Detail != contract.DetailState {
				t.Fatalf("run = %+v", run)
			}
		})
	}
	assertNoSandboxJob(t, r.g)
}

// --- Geräte (Lieferung A): Git-Pins mit Verweis werden abgelehnt ---

func TestDesktopPinWithPackageRefIsRefused(t *testing.T) {
	for name, keepOwnLock := range map[string]bool{"nur Verweis": false, "eigenes Lock daneben": true} {
		t.Run(name, func(t *testing.T) {
			fx := desktopFixture(t, func(f *fixture) {
				writePaket(t, f, paketDir, paketContent)
				f.write("desk/jnpt-desktop.yaml", strings.Replace(desktopManifest, "requirements: requirements.lock", "requirements: "+paketDir+"/requirements.lock", 1))
				if !keepOwnLock {
					f.remove("desk/requirements.lock")
				}
			})
			e := newEnvFx(t, fx, nil)
			e.writeDesktop(fx.commit, "desk")
			e.waitDesktop(contract.StateInvalid, "libs_package_unsupported")
			if status, _, _ := e.packageGet(fx.commit, "desk", testKey); status != http.StatusNotFound {
				t.Fatalf("Paketroute: %d, ein Bündel ohne Bibliotheken darf nie entstehen", status)
			}
		})
	}
}
