package huelletest

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
)

// Die feste Hülle der Golden-Datei (#2224): Skript `demo` im Ordner
// scripts/demo mit dem Paket pakete/auswertung/3 und einem winzigen reinen
// Wheel.
const (
	DemoName      = "demo"
	DemoPath      = "scripts/demo"
	DemoPackage   = "pakete/auswertung/3"
	DemoWheelName = "demo-1.0-py3-none-any.whl"
	DemoRef       = DemoPackage + "/requirements.lock"
)

// DemoManifest ist das Manifest mit dem Verweis ref; leer heißt ohne
// `requirements`.
func DemoManifest(ref string) string {
	s := "name: " + DemoName + "\ndescription: Skript mit Bibliothekspaket.\nentry: main.py\n" +
		"input_schema:\n  type: object\ntools: []\ntimeout_s: 10\n"
	if ref != "" {
		s += "requirements: " + ref + "\n"
	}
	return s
}

// Wheel baut ein reines Wheel aus Name → Inhalt, ohne Kompression und ohne
// Zeitstempel, damit die Bytes fest sind.
func Wheel(files map[string]string, order []string) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, name := range order {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if err != nil {
			panic(err)
		}
		if _, err := w.Write([]byte(files[name])); err != nil {
			panic(err)
		}
	}
	if err := zw.Close(); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

// DemoWheel ist das Wheel der Golden-Hülle.
func DemoWheel() []byte {
	return Wheel(map[string]string{
		"demo/__init__.py":            "A = 1\n",
		"demo-1.0.dist-info/METADATA": "Metadata-Version: 2.1\nName: demo\nVersion: 1.0\n",
	}, []string{"demo/__init__.py", "demo-1.0.dist-info/METADATA"})
}

// Lock ist das requirements.lock zu einem Wheel des Pakets name==version.
func Lock(name, version string, wheel []byte) string {
	h := sha256.Sum256(wheel)
	return name + "==" + version + " \\\n    --hash=sha256:" + hex.EncodeToString(h[:]) + "\n"
}

// DemoFiles sind alle Dateien des Golden-Commits.
func DemoFiles() map[string]string {
	wheel := DemoWheel()
	return map[string]string{
		DemoPath + "/jnpt-script.yaml":           DemoManifest(DemoRef),
		DemoPath + "/main.py":                    "import demo\nprint(demo.A)\n",
		DemoPackage + "/requirements.lock":       Lock("demo", "1.0", wheel),
		DemoPackage + "/wheels/" + DemoWheelName: string(wheel),
	}
}
