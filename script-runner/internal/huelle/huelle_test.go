package huelle

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"flag"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/januaport/januaport-plugins/script-runner/internal/gitobjects"
	"github.com/januaport/januaport-plugins/script-runner/internal/huelle/huelletest"
)

var update = flag.Bool("update", false, "Golden-Dateien neu schreiben")

const goldenDir = "../../contract/golden/paket-huelle"

func demoRepo() *huelletest.Repo { return huelletest.New(huelletest.DemoFiles()) }

func demoEnvelope(r *huelletest.Repo) []byte {
	return Write(r.Bundle(huelletest.DemoPath), r.Bundle(huelletest.DemoPackage))
}

// Die Golden-Hülle ist der Vertrag mit dem Kern: feste Eingaben, feste Bytes.
func TestGoldenEnvelope(t *testing.T) {
	r := demoRepo()
	got := demoEnvelope(r)
	path := filepath.Join(goldenDir, "huelle.bin")
	if *update {
		if err := os.MkdirAll(goldenDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("Golden-Datei fehlt: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("Golden-Hülle weicht ab (%d statt %d Bytes)", len(got), len(want))
	}
	// Die Lese-README nennt Commit und Prüfsumme der Datei.
	readme, err := os.ReadFile(filepath.Join(goldenDir, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(want)
	for _, s := range []string{r.Commit, hex.EncodeToString(sum[:]), huelletest.DemoPath, huelletest.DemoPackage, ContentType} {
		if !strings.Contains(string(readme), s) {
			t.Errorf("README nennt %q nicht", s)
		}
	}
	p, err := Open(want, huelletest.DemoName, r.Commit, huelletest.DemoPath)
	if err != nil || p.Dir != huelletest.DemoPackage {
		t.Fatalf("Open: %v, Dir=%q", err, p.Dir)
	}
}

func TestWireConstants(t *testing.T) {
	if Magic != "JNPTPKG2" || ContentType != "application/vnd.jnpt.gitobjects-paket.v2" || MaxBytes != 128<<20 {
		t.Fatalf("Vertragswerte: %q %q %d", Magic, ContentType, MaxBytes)
	}
}

// Der heutige Bündelprüfer lehnt eine Hülle schon an der ersten Rahmenlänge ab.
func TestGuardedValidatorRefusesTheEnvelope(t *testing.T) {
	r := demoRepo()
	b := demoEnvelope(r)
	if !Is(b) || Is(r.Bundle(huelletest.DemoPath)) {
		t.Fatal("Is")
	}
	if gitobjects.Verify(b, r.Commit, huelletest.DemoPath) == nil {
		t.Fatal("Hülle als Bündel angenommen")
	}
	if int(binary.BigEndian.Uint32(b[:4])) <= MaxBytes {
		t.Fatal("die ersten vier Bytes dürfen keine gültige Rahmenlänge sein")
	}
}

func TestSplitStrictFraming(t *testing.T) {
	a, b := []byte("erstes"), []byte("zweites")
	good := Write(a, b)
	x, y, err := Split(good)
	if err != nil || !bytes.Equal(x, a) || !bytes.Equal(y, b) {
		t.Fatalf("Split: %v %q %q", err, x, y)
	}
	frame := func(p []byte) []byte { return append(binary.BigEndian.AppendUint32(nil, uint32(len(p))), p...) }
	join := func(parts ...[]byte) []byte { return bytes.Join(parts, nil) }
	magic := []byte(Magic)
	for name, in := range map[string][]byte{
		"leer":               nil,
		"nur Kennung":        magic,
		"falsche Kennung":    join([]byte("JNPTPKG1"), frame(a), frame(b)),
		"ein Bündel":         join(magic, frame(a)),
		"drei Bündel":        join(magic, frame(a), frame(b), frame(a)),
		"Restbyte":           append(bytes.Clone(good), 0),
		"abgeschnitten":      good[:len(good)-1],
		"Länge null erstes":  join(magic, frame(nil), frame(b)),
		"Länge null zweites": join(magic, frame(a), frame(nil)),
		"Länge zu groß":      join(magic, []byte{0xff, 0xff, 0xff, 0xff}, a, frame(b)),
		"halbe Länge":        join(magic, frame(a), []byte{0, 0}),
		"nackt":              a,
	} {
		t.Run(name, func(t *testing.T) {
			if _, _, err := Split(in); err == nil {
				t.Fatal("angenommen")
			}
		})
	}
}

// A2: die Gesamtgrenze gilt vor dem Lesen. Die Rahmen sind sonst gültig.
func TestSplitLimitsTheTotalLength(t *testing.T) {
	over := Write([]byte("x"), make([]byte, MaxBytes))
	if _, _, err := Split(over); err == nil {
		t.Fatal("Hülle über 128 MiB angenommen")
	}
	at := Write([]byte("x"), make([]byte, MaxBytes-len(Magic)-9))
	if len(at) != MaxBytes {
		t.Fatalf("Testfehler: %d", len(at))
	}
	if _, _, err := Split(at); err != nil {
		t.Fatalf("genau 128 MiB: %v", err)
	}
}

// A2: Verweis und zweites Bündel gehören zusammen; alles andere wird verworfen.
func TestOpen(t *testing.T) {
	files := huelletest.DemoFiles()
	r := huelletest.New(files)
	script, pkg := r.Bundle(huelletest.DemoPath), r.Bundle(huelletest.DemoPackage)

	other := huelletest.DemoFiles()
	other["andere.txt"] = "x"
	o := huelletest.New(other)

	twin := huelletest.DemoFiles()
	twin["pakete/auswertung/4/requirements.lock"] = twin[huelletest.DemoPackage+"/requirements.lock"]
	tw := huelletest.New(twin)

	ownLock := huelletest.DemoFiles()
	ownLock[huelletest.DemoPath+"/jnpt-script.yaml"] = huelletest.DemoManifest("requirements.lock")
	ownLock[huelletest.DemoPath+"/requirements.lock"] = "x\n"
	ol := huelletest.New(ownLock)

	broken := huelletest.DemoFiles()
	broken[huelletest.DemoPath+"/jnpt-script.yaml"] = huelletest.DemoManifest(huelletest.DemoRef) + "unbekannt: 1\n"
	br := huelletest.New(broken)

	for name, tc := range map[string]struct {
		in           []byte
		commit, path string
		pin          string
		ok           bool
		dir          string
	}{
		"Verweis mit Paket":           {Write(script, pkg), r.Commit, huelletest.DemoPath, "demo", true, huelletest.DemoPackage},
		"ohne Verweis nackt":          {ol.Bundle(huelletest.DemoPath), ol.Commit, huelletest.DemoPath, "demo", true, ""},
		"Verweis ohne zweites Bündel": {script, r.Commit, huelletest.DemoPath, "demo", false, ""},
		"zweites Bündel ohne Verweis": {Write(ol.Bundle(huelletest.DemoPath), ol.Bundle(huelletest.DemoPackage)), ol.Commit, huelletest.DemoPath, "demo", false, ""},
		"anderer Commit im Paket":     {Write(script, o.Bundle(huelletest.DemoPackage)), r.Commit, huelletest.DemoPath, "demo", false, ""},
		"anderer Commit im Skript":    {Write(o.Bundle(huelletest.DemoPath), pkg), r.Commit, huelletest.DemoPath, "demo", false, ""},
		"anderer Paketpfad":           {Write(tw.Bundle(huelletest.DemoPath), tw.Bundle("pakete/auswertung/4")), tw.Commit, huelletest.DemoPath, "demo", false, ""},
		"Skriptbündel als Paket":      {Write(script, script), r.Commit, huelletest.DemoPath, "demo", false, ""},
		"vertauscht":                  {Write(pkg, script), r.Commit, huelletest.DemoPath, "demo", false, ""},
		"Restbyte":                    {append(Write(script, pkg), 'x'), r.Commit, huelletest.DemoPath, "demo", false, ""},
		"verschachtelt":               {Write(Write(script, pkg), pkg), r.Commit, huelletest.DemoPath, "demo", false, ""},
		"anderer Pin-Name":            {Write(script, pkg), r.Commit, huelletest.DemoPath, "other", false, ""},
		"Manifest ungültig mit Hülle": {Write(br.Bundle(huelletest.DemoPath), br.Bundle(huelletest.DemoPackage)), br.Commit, huelletest.DemoPath, "demo", false, ""},
		"Manifest ungültig nackt":     {br.Bundle(huelletest.DemoPath), br.Commit, huelletest.DemoPath, "demo", true, ""},
		"anderer Pin-Pfad":            {Write(script, pkg), r.Commit, "scripts/other", "demo", false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			p, err := Open(tc.in, tc.pin, tc.commit, tc.path)
			if (err == nil) != tc.ok {
				t.Fatalf("err = %v, ok = %v", err, tc.ok)
			}
			if tc.ok && (p.Dir != tc.dir || len(p.Objects) == 0) {
				t.Fatalf("Dir = %q, %d Objekte", p.Dir, len(p.Objects))
			}
			if !tc.ok && (err != gitobjects.ErrHash || p.Objects != nil) {
				t.Fatalf("Fehler muss fest sein und nichts liefern: %v", err)
			}
		})
	}
}

// Ein nacktes Bündel über der Grenze wird wie die Hülle vorab verworfen.
func TestOpenLimitsTheTotalLength(t *testing.T) {
	r := demoRepo()
	big := Write(r.Bundle(huelletest.DemoPath), make([]byte, MaxBytes))
	if _, err := Open(big, "demo", r.Commit, huelletest.DemoPath); err == nil {
		t.Fatal("angenommen")
	}
}

// Beim Öffnen kopiert nur die Prüfung eine große Datei (Rahmen und Hash). Jede
// weitere Kopie hebt den Spitzenspeicher über die Grenze des Behälters.
func TestOpenLegtNachDerPruefungKeineKopieAn(t *testing.T) {
	const size = 32 << 20
	r := huelletest.New(map[string]string{"apps/a/gross.bin": strings.Repeat("x", size)})
	b := r.Bundle("apps/a")
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if _, err := Open(b, "a", r.Commit, "apps/a"); err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&after)
	if got := after.TotalAlloc - before.TotalAlloc; got > 5*size/2 {
		t.Fatalf("Open legt %d MiB an, höchstens %d MiB erwartet", got>>20, 5*size/2>>20)
	}
}
