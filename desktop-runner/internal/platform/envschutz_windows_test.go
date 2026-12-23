package platform

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unsafe"

	"github.com/januaport/januaport-plugins/desktop-runner/internal/client"
	"github.com/januaport/januaport-plugins/desktop-runner/internal/testfixture"
	"golang.org/x/sys/windows"
)

// JanuaPort/januaport#1780: envs/<key> ist für die Person nicht beschreibbar. Lesen, Ausführen und Löschen bleiben,
// damit auch eine ältere Fassung des Läufers die Umgebung räumen kann.

var envKey = strings.Repeat("a", 64) + "-" + strings.Repeat("b", 64)

// geschuetzteUmgebung legt wie der Läufer root/envs/<key> an, mit einem Pfad über MAX_PATH wie in echten Wheels.
// Aufgehoben wird beim Aufräumen, sonst bliebe der Testordner liegen.
func geschuetzteUmgebung(t *testing.T) (root, dir, tief string) {
	t.Helper()
	root = l6WorkDirTemp(t)
	if err := SecureRoot(root); err != nil {
		t.Fatal(err)
	}
	dir = filepath.Join(root, "envs", envKey)
	tief = filepath.Join(dir, "libs", strings.Repeat("x", 100), strings.Repeat("y", 100), "tief.py")
	for _, file := range []string{filepath.Join(dir, "pin", "main.py"), filepath.Join(dir, "runtime", "bootstrap.py"), tief} {
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		if _, err := os.Lstat(dir); err == nil {
			if err = (EnvSchutz{}).Aufheben(dir); err != nil {
				t.Error(err)
			}
		}
	})
	return root, dir, tief
}

func verweigert(t *testing.T, was string, err error) {
	t.Helper()
	if !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		t.Errorf("%s: %v, erwartet ERROR_ACCESS_DENIED", was, err)
	}
}

func dacl(t *testing.T, path string) string {
	t.Helper()
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	return sd.String()
}

func TestWindowsEnvSchutzOhneSchreibrecht(t *testing.T) {
	_, dir, tief := geschuetzteUmgebung(t)
	if err := (EnvSchutz{}).Setzen(dir); err != nil {
		t.Fatal(err)
	}
	// Wiederholbar (Nachholen beim Start).
	if err := (EnvSchutz{}).Setzen(dir); err != nil {
		t.Fatal(err)
	}
	sd, err := windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	control, _, err := sd.Control()
	if err != nil || control&windows.SE_DACL_PROTECTED == 0 {
		t.Fatal("DACL erbt weiter:", err, sd.String())
	}
	acl, _, err := sd.DACL()
	if err != nil || acl == nil || acl.AceCount != 1 {
		t.Fatal("genau eine Eintragung erwartet:", err, sd.String())
	}
	var ace *windows.ACCESS_ALLOWED_ACE
	if err = windows.GetAce(acl, 0, &ace); err != nil {
		t.Fatal(err)
	}
	own, err := userSID()
	if err != nil {
		t.Fatal(err)
	}
	// FILE_GENERIC_READ | FILE_GENERIC_EXECUTE | DELETE | WRITE_DAC: kein Schreiben, Anhängen oder Anlegen und kein
	// FILE_DELETE_CHILD.
	if ace.Mask != 0x001700a9 || !own.Equals((*windows.SID)(unsafe.Pointer(&ace.SidStart))) {
		t.Fatalf("Eintragung %#x: %s", ace.Mask, sd.String())
	}

	main := filepath.Join(dir, "pin", "main.py")
	fremd := filepath.Join(l6WorkDirTemp(t), "fremd.py")
	if err = os.WriteFile(fremd, []byte("boese"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{main, tief} {
		if _, err = os.ReadFile(file); err != nil {
			t.Error("lesen:", err)
		}
		verweigert(t, "überschreiben", os.WriteFile(file, []byte("boese"), 0o600))
		verweigert(t, "anhängen", anhaengen(file))
		verweigert(t, "neu anlegen", os.WriteFile(file+".neu", []byte("x"), 0o600))
		verweigert(t, "umbenennen", os.Rename(file, file+".alt"))
		verweigert(t, "hineinschieben", os.Rename(fremd, file+".fremd"))
	}
	if _, err = os.ReadDir(filepath.Join(dir, "pin")); err != nil {
		t.Error("auflisten:", err)
	}
	verweigert(t, "Ordner anlegen", os.Mkdir(filepath.Join(dir, "neu"), 0o700))

	if err = (EnvSchutz{}).Aufheben(dir); err != nil {
		t.Fatal(err)
	}
	if err = CheckPrivateACL(dir); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(tief, []byte("y"), 0o600); err != nil {
		t.Fatal("nach dem Aufheben nicht schreibbar:", err)
	}
	if err = os.RemoveAll(dir); err != nil {
		t.Fatal("nach dem Aufheben nicht löschbar:", err)
	}
}

// anhaengen öffnet nur zum Anhängen; ein gelungenes Öffnen ist schon der Fehlschlag der Prüfung.
func anhaengen(path string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		return err
	}
	return f.Close()
}

func TestWindowsEnvSchutzKindSchreibtNicht(t *testing.T) {
	_, dir, _ := geschuetzteUmgebung(t)
	if err := (EnvSchutz{}).Setzen(dir); err != nil {
		t.Fatal(err)
	}
	got := sonde(t, "schreiben", "SONDE_ZIEL="+dir)
	if got["tmp"] != "ok" || got["lesen"] != "ok" {
		t.Fatalf("Kind: %v", got)
	}
	for _, was := range []string{"schreiben", "anlegen", "ordner"} {
		if got[was] != zugriffVerweigert {
			t.Errorf("%s=%q, erwartet %s", was, got[was], zugriffVerweigert)
		}
	}
	// Löschen ist erlaubt: Es legt die Umgebung still (Siegel), tauscht aber nichts aus.
	if got["loeschen"] != "ok" {
		t.Errorf("loeschen=%q, erwartet ok", got["loeschen"])
	}
}

// Rechte werden nie durch einen Verweis hindurch gesetzt oder gelöst: Das Ziel außerhalb bleibt, wie es ist.
func TestWindowsEnvSchutzVerweise(t *testing.T) {
	_, dir, _ := geschuetzteUmgebung(t)
	outside := l6WorkDirTemp(t)
	canary := filepath.Join(outside, "kanarienvogel.txt")
	if err := os.WriteFile(canary, []byte("lebt"), 0o600); err != nil {
		t.Fatal(err)
	}
	vorherOrdner, vorherDatei := dacl(t, outside), dacl(t, canary)
	unveraendert := func(schritt string) {
		t.Helper()
		if dacl(t, outside) != vorherOrdner || dacl(t, canary) != vorherDatei {
			t.Fatalf("%s: Rechte außerhalb verändert: %s / %s", schritt, dacl(t, outside), dacl(t, canary))
		}
	}

	link := filepath.Join(dir, "libs", "verweis")
	junction(t, link, outside)
	if err := (EnvSchutz{}).Setzen(dir); err == nil {
		t.Error("Umgebung mit Verweis angenommen")
	}
	unveraendert("Setzen mit Verweis darin")
	if err := (EnvSchutz{}).Aufheben(dir); err != nil {
		t.Fatal(err)
	}
	unveraendert("Aufheben mit Verweis darin")

	wurzel := filepath.Join(filepath.Dir(dir), "verweis")
	junction(t, wurzel, outside)
	if err := (EnvSchutz{}).Setzen(wurzel); err == nil {
		t.Error("Verweis als Umgebung angenommen")
	}
	if err := (EnvSchutz{}).Aufheben(wurzel); err == nil {
		t.Error("Verweis als Umgebung aufgehoben")
	}
	unveraendert("Verweis als Umgebung")
}

// Widerruf und Neukopplung der neuen Fassung.
func TestWindowsEnvSchutzWiderruf(t *testing.T) {
	root, dir, _ := geschuetzteUmgebung(t)
	st, err := client.OpenState(root, DPAPI{})
	if err != nil {
		t.Fatal(err)
	}
	st.Envs = EnvSchutz{}
	if err = st.Envs.Setzen(dir); err != nil {
		t.Fatal(err)
	}
	err = st.Revoke()
	if _, serr := os.Stat(root); err != nil || !os.IsNotExist(serr) {
		t.Fatal("Zustand nicht gelöscht:", err, serr)
	}
}

// Rückweg auf die vorige Fassung: Sie kennt den Schutz nicht und löst nichts, muss die Umgebung aber aufräumen,
// widerrufen und neu koppeln können. Die Kontrolle ohne DELETE zeigt, dass die Rechte hier wirklich greifen.
func TestWindowsEnvSchutzAlteFassungRaeumtAuf(t *testing.T) {
	for name, fall := range map[string]func(root, dir string) (weg string, err error){
		"os.RemoveAll": func(_, dir string) (string, error) { return dir, os.RemoveAll(dir) },
		// Das alte Abräumen ist removeTree je Umgebung; Revoke ohne Envs ist genau das, hier mit dir als Wurzel.
		"Abräumen je Umgebung": func(_, dir string) (string, error) { return dir, (&client.State{Root: dir}).Revoke() },
		"Widerruf und Neukopplung": func(root, _ string) (string, error) {
			st, err := client.OpenState(root, DPAPI{})
			if err != nil {
				return root, err
			}
			return root, st.Revoke()
		},
	} {
		t.Run(name, func(t *testing.T) {
			root, dir, _ := geschuetzteUmgebung(t)
			if err := (EnvSchutz{}).Setzen(dir); err != nil {
				t.Fatal(err)
			}
			verweigert(t, "überschreiben", os.WriteFile(filepath.Join(dir, "pin", "main.py"), []byte("boese"), 0o600))
			weg, err := fall(root, dir)
			if err != nil {
				t.Fatal("alte Fassung:", err)
			}
			if _, err = os.Lstat(weg); !os.IsNotExist(err) {
				t.Fatal("nicht gelöscht:", weg, err)
			}
		})
	}
	t.Run("Kontrolle ohne DELETE", func(t *testing.T) {
		_, dir, _ := geschuetzteUmgebung(t)
		if err := setzeEnvRechte(dir, "FRFXWD"); err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(dir); !errors.Is(err, fs.ErrPermission) {
			t.Fatal("Löschen ohne DELETE erwartet verweigert, ist", err)
		}
		if _, err := os.Stat(filepath.Join(dir, "pin", "main.py")); err != nil {
			t.Fatal("Datei trotz fehlendem DELETE gelöscht:", err)
		}
	})
}

// Ein echtes Python läuft aus der geschützten Umgebung: kein __pycache__ nötig, das Lauf-TEMP bleibt beschreibbar.
func TestWindowsPythonInGeschuetzterUmgebung(t *testing.T) {
	py, e := os.ReadFile("../../.probe/python-3.12.10-embed-amd64.zip")
	if os.IsNotExist(e) {
		t.Skip("kuratierte ZIP in .probe erforderlich")
	}
	if e != nil {
		t.Fatal(e)
	}
	// Kurzer Pfad wie in den übrigen Python-Proben (MAX_PATH im Lader).
	tmp, e := os.MkdirTemp("../../.probe", "ro-")
	if e != nil {
		t.Fatal(e)
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	root, _ := filepath.Abs(tmp)
	if e = SecureRoot(root); e != nil {
		t.Fatal(e)
	}
	st, e := client.OpenState(root, DPAPI{})
	if e != nil {
		t.Fatal(e)
	}
	st.Envs = EnvSchutz{}
	script := []byte(`import os, sys, tempfile, helfer
assert helfer.WERT == 42
assert sys.dont_write_bytecode
pin = os.path.dirname(os.path.abspath(__file__))
boot = os.path.join(pin, "..", "runtime", "bootstrap.py")
for path, mode in ((os.path.join(pin, "neu.txt"), "w"), (__file__, "a"), (boot, "a")):
    try:
        open(path, mode).close()
    except PermissionError:
        pass
    else:
        raise AssertionError(path)
with open(os.path.join(tempfile.gettempdir(), "ok.txt"), "w") as f:
    f.write("x")
`)
	manifest := []byte("name: demo\ndescription: test\nentry: main.py\ninput_schema: {type: object}\ntools: []\ntimeout_s: 20\npython: python-3.12.10-embed-amd64.zip\n")
	commit, raw := testfixture.Package(map[string][]byte{"main.py": script, "helfer.py": []byte("WERT = 42\n"), "jnpt-desktop.yaml": manifest, "python-3.12.10-embed-amd64.zip": py}, "")
	pin := client.Pin{Pin: "demo", Commit: commit, Path: "demo", Algo: "sha256", DeclaredTools: []string{}, Schedules: []client.Schedule{}}
	env, e := client.Prepare(filepath.Join(root, "envs"), raw, pin)
	if e != nil {
		t.Fatal(e)
	}
	dir := filepath.Join(root, "envs", env.Dir)
	if e = (EnvSchutz{}).Setzen(dir); e != nil {
		t.Fatal(e)
	}
	defer func() { _ = (EnvSchutz{}).Aufheben(dir) }()
	if e = os.Mkdir(filepath.Join(root, "packages"), 0o700); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(root, "packages", env.Dir), raw, 0o600); e != nil {
		t.Fatal(e)
	}
	cfg := client.Config{ExpectedAccount: "test"}
	cfg.StartPolicy.Mode = "always"
	engine := client.Engine{State: st, Config: cfg, Session: func() (client.Session, error) { return client.Session{Active: true, Account: "test"}, nil },
		ChildEnv: WindowsEnv(), Spawn: Spawn, Temps: &client.RunTemps{Base: filepath.Join(root, "tmp"), Mkdir: MkdirPrivate}}
	got := engine.Execute(context.Background(), client.Result{RunKey: "demo/daily/2026-12-23T10:00:00Z", ManifestSeq: 1, Commit: commit}, env, json.RawMessage(`{}`), "", 20, 0)
	if got.End != "ok" {
		t.Fatalf("Lauf: %+v", got)
	}

	// Auch ohne -B scheitert Python nicht daran, dass es keinen Bytecode ablegen kann.
	cmd := exec.Command(filepath.Join(dir, "runtime", "python.exe"), "-I", "-c",
		"import sys; sys.path.insert(0, sys.argv[1]); import helfer; print(helfer.WERT, sys.dont_write_bytecode)", filepath.Join(dir, "pin"))
	cmd.Dir = l6WorkDirTemp(t)
	out, err := cmd.CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "42 False" {
		t.Fatalf("Python ohne -B: %v %q", err, out)
	}
	if e = client.VerifyEnvironment(dir, env.Files); e != nil {
		t.Fatal("Umgebung verändert oder __pycache__ entstanden:", e)
	}
}
