package client

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/testfixture"
)

// Geteilte Bibliothekspakete (JanuaPort/januaport#2224, Lieferung B): Der
// Läufer meldet die Fähigkeit beim Abruf von Skript-Pins, öffnet die Hülle an
// einer Stelle und hält die Paketdateien vom Skript getrennt.

const (
	libsKopf      = "X-Jnpt-Bibliothekspaket"
	libsCT        = "application/vnd.jnpt.gitobjects-paket.v2"
	libsBuendelCT = "application/vnd.jnpt.gitobjects.v1"
	paketOrdner   = "pakete/auswertung/3"
	paketWheel    = "demo-1.0-py3-none-any.whl"
	goldenSkript  = "scripts/demo"
)

// goldenHuelle liest die Geräte-Golden und den Pin dazu.
func goldenHuelle(t *testing.T, algo string) ([]byte, Pin) {
	t.Helper()
	raw := readTestFile(t, "../../contract/golden-paket/huelle_"+algo+".bin")
	n := binary.BigEndian.Uint32(raw[12:])
	var h packageHead
	if err := json.Unmarshal(raw[16:16+n], &h); err != nil {
		t.Fatal(err)
	}
	return raw, Pin{Pin: "demo", Algo: algo, Commit: h.Commit, Path: goldenSkript, DeclaredTools: []string{}}
}

// goldenLaufzeit erlaubt die Python-Attrappe der Golden.
func goldenLaufzeit(t *testing.T) {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	w, err := z.CreateHeader(&zip.FileHeader{Name: "python.exe", Method: zip.Store})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte("stub\n"))
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	erlaube(t, b.Bytes())
}

func erlaube(t *testing.T, runtime []byte) {
	t.Helper()
	orig := pythonAllowlist
	t.Cleanup(func() { pythonAllowlist = orig })
	pythonAllowlist = []byte(`{"version":1,"entries":[{"version":"3.12.10","filename":"` + echtesPython + `","sha256":"` + sum(runtime) + `"}]}`)
}

func paketManifest(ref string) []byte {
	s := "name: demo\ndescription: test\nentry: main.py\npython: " + echtesPython + "\ninput_schema: {type: object}\ntools: []\ntimeout_s: 10\n"
	if ref != "" {
		s += "requirements: " + ref + "\n"
	}
	return []byte(s)
}

// paketDateien sind Skript- und Paketordner eines Commits; die Laufzeit ist
// eine Attrappe.
func paketDateien(t *testing.T) map[string][]byte {
	t.Helper()
	runtime := zipBytes(t, map[string]string{"python.exe": "x"}, "python.exe")
	erlaube(t, runtime)
	wheel := zipBytes(t, map[string]string{"demo/__init__.py": "A = 1\n"}, "demo/__init__.py")
	return map[string][]byte{
		"demo/jnpt-desktop.yaml":              paketManifest(paketOrdner + "/requirements.lock"),
		"demo/main.py":                        []byte("import demo\n"),
		"demo/" + echtesPython:                runtime,
		paketOrdner + "/requirements.lock":    []byte("demo==1.0 --hash=sha256:" + sum(wheel) + "\n"),
		paketOrdner + "/wheels/" + paketWheel: wheel,
	}
}

func paketHuelle(files map[string][]byte) ([]byte, Pin) {
	r := testfixture.NewRepo(files)
	return testfixture.Envelope(r.Bundle("demo"), r.Bundle(paketOrdner)), Pin{Pin: "demo", Algo: "sha256", Commit: r.Commit, Path: "demo", DeclaredTools: []string{}}
}

func dateinamen(env Environment) []string {
	var names []string
	for _, f := range env.Files {
		names = append(names, f.Path)
	}
	return names
}

// Windows: Lock und Wheels des Pakets werden geprüft und nach libs entpackt,
// nie in den Ordner pin.
func TestPaketPrepareAusGolden(t *testing.T) {
	for _, algo := range []string{"sha1", "sha256"} {
		t.Run(algo, func(t *testing.T) {
			goldenLaufzeit(t)
			raw, p := goldenHuelle(t, algo)
			root := t.TempDir()
			env, err := Prepare(root, raw, p)
			if err != nil {
				t.Fatal(err)
			}
			names := dateinamen(env)
			for _, want := range []string{"libs/demo/__init__.py", "pin/main.py", "pin/jnpt-desktop.yaml", "pin/" + echtesPython, "runtime/python.exe"} {
				if !slices.Contains(names, want) {
					t.Errorf("%s fehlt in %v", want, names)
				}
			}
			for _, n := range names {
				if strings.HasPrefix(n, "pin/wheels/") || n == "pin/requirements.lock" || strings.HasPrefix(n, "pin/pakete/") {
					t.Errorf("Paketdatei im Skriptbaum: %s", n)
				}
			}
			if env.Entry != "main.py" || env.Timeout != 10 {
				t.Fatalf("%+v", env)
			}
			if err = VerifyEnvironment(filepath.Join(root, env.Dir), env.Files); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// Linux: Lock und Wheels gehen an die Bibliotheksvorbereitung, nie in den Job.
func TestPaketSandboxJobAusGolden(t *testing.T) {
	for _, algo := range []string{"sha1", "sha256"} {
		t.Run(algo, func(t *testing.T) {
			raw, p := goldenHuelle(t, algo)
			p.Sandbox = &Sandbox{Image: libsImage}
			pkg, timeout, err := sandboxJob(raw, p, json.RawMessage(`{}`))
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, f := range pkg.Files {
				names = append(names, f.Path)
			}
			if got := strings.Join(names, ","); got != "jnpt-desktop.yaml,main.py,"+echtesPython || timeout != 10 || pkg.Entry != "main.py" {
				t.Fatalf("Job %s, %d", got, timeout)
			}
			var libs []string
			for k := range pkg.wheels {
				libs = append(libs, k)
			}
			slices.Sort(libs)
			if got := strings.Join(libs, ","); got != "requirements.lock,wheels/"+paketWheel {
				t.Fatalf("Bibliotheken %s", got)
			}
		})
	}
}

const libsImage = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

// Jede Abweichung wird verworfen, auf beiden Plattformen an derselben Stelle.
func TestPaketAblehnung(t *testing.T) {
	ordner := paketOrdner
	bauen := func(t *testing.T, change func(map[string][]byte)) (*testfixture.Repo, Pin) {
		files := paketDateien(t)
		if change != nil {
			change(files)
		}
		r := testfixture.NewRepo(files)
		return r, Pin{Pin: "demo", Algo: "sha256", Commit: r.Commit, Path: "demo", DeclaredTools: []string{}}
	}
	gut := func(r *testfixture.Repo) []byte { return testfixture.Envelope(r.Bundle("demo"), r.Bundle(ordner)) }
	for name, tc := range map[string]struct {
		change func(map[string][]byte)
		raw    func(t *testing.T, r *testfixture.Repo) []byte
		want   error
	}{
		"Verweis ohne Hülle": {raw: func(_ *testing.T, r *testfixture.Repo) []byte { return r.Bundle("demo") }, want: ErrManifest},
		"Hülle ohne Verweis": {change: func(f map[string][]byte) { f["demo/jnpt-desktop.yaml"] = paketManifest("") }, want: ErrManifest},
		"Hülle zu eigenem Lock": {change: func(f map[string][]byte) {
			f["demo/jnpt-desktop.yaml"] = paketManifest("requirements.lock")
		}, want: ErrManifest},
		"eigenes Lock daneben": {change: func(f map[string][]byte) { f["demo/requirements.lock"] = f[paketOrdner+"/requirements.lock"] }, want: ErrManifest},
		"wheels daneben":       {change: func(f map[string][]byte) { f["demo/wheels/"+paketWheel] = f[paketOrdner+"/wheels/"+paketWheel] }, want: ErrManifest},
		"wheels Datei":         {change: func(f map[string][]byte) { f["demo/wheels"] = []byte("x") }, want: ErrManifest},
		"falscher Ordner": {change: func(f map[string][]byte) {
			f["pakete/auswertung/4/requirements.lock"] = f[paketOrdner+"/requirements.lock"]
		},
			raw: func(_ *testing.T, r *testfixture.Repo) []byte {
				return testfixture.Envelope(r.Bundle("demo"), r.Bundle("pakete/auswertung/4"))
			}, want: ErrHash},
		"anderer Commit im Paket": {raw: func(t *testing.T, r *testfixture.Repo) []byte {
			other, _ := bauen(t, func(f map[string][]byte) { f["andere.txt"] = []byte("x") })
			return testfixture.Envelope(r.Bundle("demo"), other.Bundle(ordner))
		}, want: ErrHash},
		"anderer Commit im Skript": {raw: func(t *testing.T, r *testfixture.Repo) []byte {
			other, _ := bauen(t, func(f map[string][]byte) { f["andere.txt"] = []byte("x") })
			return testfixture.Envelope(other.Bundle("demo"), r.Bundle(ordner))
		}, want: ErrHash},
		"Skriptbündel als Paket": {raw: func(_ *testing.T, r *testfixture.Repo) []byte {
			return testfixture.Envelope(r.Bundle("demo"), r.Bundle("demo"))
		}, want: ErrHash},
		"vertauscht": {raw: func(_ *testing.T, r *testfixture.Repo) []byte {
			return testfixture.Envelope(r.Bundle(ordner), r.Bundle("demo"))
		}, want: ErrHash},
		"Restbyte": {raw: func(_ *testing.T, r *testfixture.Repo) []byte { return append(gut(r), 0) }, want: ErrHash},
		"drittes Bündel": {raw: func(_ *testing.T, r *testfixture.Repo) []byte {
			return testfixture.Envelope(r.Bundle("demo"), r.Bundle(ordner), r.Bundle(ordner))
		}, want: ErrHash},
		"ein Bündel":    {raw: func(_ *testing.T, r *testfixture.Repo) []byte { return testfixture.Envelope(r.Bundle("demo")) }, want: ErrHash},
		"leeres Bündel": {raw: func(_ *testing.T, r *testfixture.Repo) []byte { return testfixture.Envelope(r.Bundle("demo"), nil) }, want: ErrHash},
		"abgeschnitten": {raw: func(_ *testing.T, r *testfixture.Repo) []byte { b := gut(r); return b[:len(b)-1] }, want: ErrHash},
		"Länge zu groß": {raw: func(_ *testing.T, _ *testfixture.Repo) []byte {
			return append([]byte("JNPTPKG2"), 0xff, 0xff, 0xff, 0xff, 1)
		}, want: ErrHash},
		"verschachtelt": {raw: func(_ *testing.T, r *testfixture.Repo) []byte {
			return testfixture.Envelope(gut(r), r.Bundle(ordner))
		}, want: ErrHash},
		"über 128 MiB": {raw: func(_ *testing.T, r *testfixture.Repo) []byte {
			return testfixture.Envelope(r.Bundle("demo"), make([]byte, 128<<20))
		}, want: ErrHash},
		"fremde Datei im Paket": {change: func(f map[string][]byte) { f[paketOrdner+"/README.md"] = []byte("x") }, want: ErrHash},
		"Unterordner in wheels": {change: func(f map[string][]byte) { f[paketOrdner+"/wheels/a/b.whl"] = []byte("x") }, want: ErrHash},
		"kein Wheel in wheels":  {change: func(f map[string][]byte) { f[paketOrdner+"/wheels/a.tar.gz"] = []byte("x") }, want: ErrHash},
		"Paket ohne Lock":       {change: func(f map[string][]byte) { delete(f, paketOrdner+"/requirements.lock") }, want: ErrHash},
		// Die Gesamtzahl und die entpackte Größe zählen über beide Bündel.
		"Dateizahl über beide": {change: func(f map[string][]byte) {
			for i := range 16000 {
				f["demo/d/"+strings.Repeat("a", i%200+1)+"_"+strconv.Itoa(i)] = []byte("x")
				f[paketOrdner+"/wheels/p"+strconv.Itoa(i)+"-1.0-py3-none-any.whl"] = []byte("x")
			}
		}, want: ErrHash},
		"Größe über beide": {change: func(f map[string][]byte) {
			a, b := bytes.Repeat([]byte("a"), 40<<20), bytes.Repeat([]byte("b"), 30<<20)
			f["demo/gross1"], f["demo/gross2"] = a, a
			f[paketOrdner+"/wheels/g1-1.0-py3-none-any.whl"], f[paketOrdner+"/wheels/g2-1.0-py3-none-any.whl"] = b, b
		}, want: ErrHash},
	} {
		t.Run(name, func(t *testing.T) {
			r, p := bauen(t, tc.change)
			raw := gut(r)
			if tc.raw != nil {
				raw = tc.raw(t, r)
			}
			root := t.TempDir()
			if _, err := Prepare(root, raw, p); !errors.Is(err, tc.want) {
				t.Errorf("Windows: %v, erwartet %v", err, tc.want)
			}
			if entries, _ := os.ReadDir(root); len(entries) != 0 {
				t.Errorf("Rest im Ziel: %v", entries)
			}
			p.Sandbox = &Sandbox{Image: libsImage}
			pkg, _, err := sandboxJob(raw, p, json.RawMessage(`{}`))
			if !errors.Is(err, tc.want) || pkg.Files != nil || pkg.wheels != nil {
				t.Errorf("Linux: %v, erwartet %v", err, tc.want)
			}
		})
	}
}

// Ohne Rahmenfehler wird die gute Hülle angenommen (Gegenstück zur Tabelle),
// und CheckWheels gilt für die Wheels des Pakets.
func TestPaketPruefungDerWheels(t *testing.T) {
	files := paketDateien(t)
	raw, p := paketHuelle(files)
	if _, err := Prepare(t.TempDir(), raw, p); err != nil {
		t.Fatal(err)
	}
	files[paketOrdner+"/wheels/"+paketWheel] = zipBytes(t, map[string]string{"demo/__init__.py": "B = 2\n"}, "demo/__init__.py")
	raw, p = paketHuelle(files)
	if _, err := Prepare(t.TempDir(), raw, p); !errors.Is(err, ErrHash) {
		t.Fatalf("Wheel ohne passenden Hash: %v", err)
	}
}

// Nur die feste Verweisform; die Schlüsselmenge bleibt geschlossen.
func TestPaketManifestVerweisform(t *testing.T) {
	p := Pin{Pin: "demo", DeclaredTools: []string{}}
	lese := func(yaml []byte) error {
		_, err := readPackageManifest(map[string][]byte{"jnpt-desktop.yaml": yaml, "main.py": nil}, p)
		return err
	}
	for _, ref := range []string{
		"requirements.lock", paketOrdner + "/requirements.lock", "pakete/a_b-c/999999/requirements.lock",
		"pakete/" + strings.Repeat("a", 63) + "/1/requirements.lock",
	} {
		if err := lese(paketManifest(ref)); err != nil {
			t.Errorf("%s: %v", ref, err)
		}
	}
	for _, ref := range []string{
		"pakete/x/03/requirements.lock", "pakete/x/0/requirements.lock", "pakete/x/1000000/requirements.lock",
		"Pakete/x/1/requirements.lock", "pakete/X/1/requirements.lock", "pakete/-x/1/requirements.lock",
		"pakete/../1/requirements.lock", "./pakete/x/1/requirements.lock", "/pakete/x/1/requirements.lock",
		"pakete/x/1/requirements.lock/", "pakete/x/1/wheels", "pakete/x/requirements.lock",
		"pakete/x/1/y/requirements.lock", "a/pakete/x/1/requirements.lock",
		"pakete/" + strings.Repeat("a", 64) + "/1/requirements.lock", "[requirements.lock]", "1",
	} {
		if err := lese(paketManifest(ref)); !errors.Is(err, ErrManifest) {
			t.Errorf("%s angenommen: %v", ref, err)
		}
	}
	if err := lese(append(paketManifest(paketOrdner+"/requirements.lock"), "paket: x\n"...)); !errors.Is(err, ErrManifest) {
		t.Errorf("fremder Schlüssel: %v", err)
	}
}

// paketKern liefert Pakete mit frei wählbarem Content-Type und merkt sich den
// Fähigkeitskopf je Anfrage.
type paketKern struct {
	mu     sync.Mutex
	koepfe [][]string
	ct     string
	body   []byte
}

func (k *paketKern) api(t *testing.T) *API {
	return l1API(t, func(w http.ResponseWriter, r *http.Request) {
		k.mu.Lock()
		defer k.mu.Unlock()
		k.koepfe = append(k.koepfe, r.Header.Values(libsKopf))
		w.Header().Set("Content-Type", k.ct)
		_, _ = w.Write(k.body)
	})
}

// A9: genau ein Kopf mit dem Wert 1 bei Skript-Pins, keiner bei Apps, in jedem
// Vertrag.
func TestPaketKopfNurBeiSkriptPins(t *testing.T) {
	raw, p := goldenHuelle(t, "sha256")
	app, appRaw := buildApp(t, goodApp(), "")
	k := &paketKern{ct: libsCT, body: raw}
	api := k.api(t)
	for _, contract := range []int{WindowsContract, serverLegacy, ServerContract} {
		api.contract = contract
		k.koepfe, k.ct, k.body = nil, libsCT, raw
		got, err := api.Package(context.Background(), p)
		if err != nil || !bytes.Equal(got, raw) {
			t.Fatalf("Vertrag %d: %v", contract, err)
		}
		k.ct, k.body = libsBuendelCT, appRaw
		store, _ := newStore(t)
		if err = store.Ensure(context.Background(), api, app); err != nil {
			t.Fatalf("Vertrag %d App: %v", contract, err)
		}
		if len(k.koepfe) != 2 || !slices.Equal(k.koepfe[0], []string{"1"}) || k.koepfe[1] != nil {
			t.Fatalf("Vertrag %d: Köpfe %q", contract, k.koepfe)
		}
	}
}

// Hülle ungefragt und falsche Angaben zum Typ werden verworfen.
func TestPaketContentType(t *testing.T) {
	raw, p := goldenHuelle(t, "sha256")
	bundle := testfixture.NewRepo(map[string][]byte{"demo/x": nil}).Bundle("demo")
	app, appRaw := buildApp(t, goodApp(), "")
	for name, tc := range map[string]struct {
		ct   string
		body []byte
	}{
		"Typ Paket, Bündel": {libsCT, bundle},
		"Typ Bündel, Hülle": {libsBuendelCT, raw},
		"fremder Typ":       {"application/octet-stream", raw},
		"Typ mit Zusatz":    {libsCT + "; charset=utf-8", raw},
	} {
		t.Run(name, func(t *testing.T) {
			k := &paketKern{ct: tc.ct, body: tc.body}
			if b, err := k.api(t).Package(context.Background(), p); err == nil || b != nil {
				t.Fatal("angenommen")
			}
		})
	}
	// Ein App-Abruf nimmt nie eine Hülle an, weder als Typ noch als Inhalt.
	for name, tc := range map[string]struct {
		ct   string
		body []byte
	}{
		"Hülle mit Pakettyp":      {libsCT, testfixture.Envelope(appRaw, appRaw)},
		"App-Bündel mit Pakettyp": {libsCT, appRaw},
		"Hülle mit Bündeltyp":     {libsBuendelCT, testfixture.Envelope(appRaw, appRaw)},
	} {
		t.Run("App "+name, func(t *testing.T) {
			k := &paketKern{ct: tc.ct, body: tc.body}
			store, st := newStore(t)
			if err := store.Ensure(context.Background(), k.api(t), app); err == nil {
				t.Fatal("angenommen")
			}
			if _, err := os.Lstat(filepath.Join(st.Root, "apps", "demo", app.Commit)); !os.IsNotExist(err) {
				t.Fatal("App abgelegt")
			}
		})
	}
}

// Ein Pin ohne Verweis bekommt wie heute das nackte Bündel.
func TestPaketOhneVerweisUnveraendert(t *testing.T) {
	files := paketDateien(t)
	files["demo/jnpt-desktop.yaml"] = paketManifest("")
	r := testfixture.NewRepo(files)
	p := Pin{Pin: "demo", Algo: "sha256", Commit: r.Commit, Path: "demo", DeclaredTools: []string{}}
	k := &paketKern{ct: libsBuendelCT, body: r.Bundle("demo")}
	raw, err := k.api(t).Package(context.Background(), p)
	if err != nil || !bytes.Equal(raw, k.body) {
		t.Fatal(err)
	}
	if _, err = Prepare(t.TempDir(), raw, p); err != nil {
		t.Fatal(err)
	}
}

// Abgleich und Lauf über den echten Adapter: Die Hülle wird versiegelt
// abgelegt, die Umgebung enthält die Bibliotheken des Pakets, und der Lauf
// nach einem Neustart braucht kein Netz.
func TestPaketAbgleichUndLaufOhneNetz(t *testing.T) {
	b := newSyncBed(t)
	goldenLaufzeit(t)
	raw, p := goldenHuelle(t, "sha256")
	p.Schedules = []Schedule{{Name: "daily", Cron: "* * * * *", TZ: "UTC", Input: json.RawMessage(`{}`)}}
	b.pkgs[p.Commit] = raw
	b.serve(b.manifest(1, nil, b.gut, p))
	if err := b.sync(); err != nil {
		t.Fatal(err)
	}
	if !b.hatUmgebung(p) {
		t.Fatalf("Pin nicht bereit, runner.log %q", b.log())
	}
	if _, err := os.Stat(filepath.Join(b.envDir(p), "libs", "demo", "__init__.py")); err != nil {
		t.Fatal("Bibliothek fehlt:", err)
	}
	stored, err := os.ReadFile(filepath.Join(b.st.Root, "packages", envKey(p)))
	if err != nil || !bytes.Equal(stored, raw) {
		t.Fatal("Lieferung nicht unverändert abgelegt:", err)
	}
	b.neustart()
	b.pkgMode.Store("offline")
	fetched := b.fetched.Load()
	if r := b.slot(p); r.End != "ok" || b.spawns.Load() != 1 || b.fetched.Load() != fetched {
		t.Fatalf("Lauf: %+v, Starts %d, runner.log %q", r, b.spawns.Load(), b.log())
	}
}
