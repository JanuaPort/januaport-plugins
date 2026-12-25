package contract_test

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Golden der Geräte-Hülle mit Bibliothekspaket (JanuaPort/januaport#2224):
// Kennung JNPTPKG2, dann je Länge und Bündel, erst Skriptordner, dann
// Paketordner, beide am selben Commit. Quelle ist dieser Ordner; script-runner
// und Kern spiegeln bzw. rechnen die Bytes nach.
const (
	paketDir       = "golden-paket"
	paketMagic     = "JNPTPKG2"
	paketType      = "application/vnd.jnpt.gitobjects-paket.v2"
	paketPinName   = "demo"
	paketScriptDir = "scripts/demo"
	paketLibsDir   = "pakete/auswertung/3"
	paketRuntime   = "python-3.12.10-embed-amd64.zip"
	paketWheelName = "demo-1.0-py3-none-any.whl"
)

// storedZip ist ein ZIP ohne Kompression und Zeitstempel: feste Bytes.
func storedZip(t *testing.T, files ...[2]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range files {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: f[0], Method: zip.Store})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write([]byte(f[1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// paketFiles sind alle Dateien des Golden-Commits. Die Laufzeit ist eine
// Attrappe mit python.exe: Ein echtes Embed-ZIP gehört nicht in ein Golden.
func paketFiles(t *testing.T) map[string]string {
	t.Helper()
	wheel := storedZip(t,
		[2]string{"demo/__init__.py", "A = 1\n"},
		[2]string{"demo-1.0.dist-info/METADATA", "Metadata-Version: 2.1\nName: demo\nVersion: 1.0\n"})
	sum := sha256.Sum256(wheel)
	manifest := "name: " + paketPinName + "\ndescription: Skript mit Bibliothekspaket.\nentry: main.py\n" +
		"python: " + paketRuntime + "\ninput_schema:\n  type: object\ntools: []\ntimeout_s: 10\n" +
		"requirements: " + paketLibsDir + "/requirements.lock\n"
	return map[string]string{
		paketScriptDir + "/jnpt-desktop.yaml":      manifest,
		paketScriptDir + "/main.py":                "import demo\nprint(demo.A)\n",
		paketScriptDir + "/" + paketRuntime:        string(storedZip(t, [2]string{"python.exe", "stub\n"})),
		paketLibsDir + "/requirements.lock":        "demo==1.0 \\\n    --hash=sha256:" + hex.EncodeToString(sum[:]) + "\n",
		paketLibsDir + "/wheels/" + paketWheelName: string(wheel),
	}
}

type paketRepo struct {
	algo    string
	objects map[string]object
	commit  string
	root    string
}

func (r *paketRepo) put(t *testing.T, kind byte, data []byte) string {
	t.Helper()
	o := object{kind, data}
	id, err := objectID(r.algo, o)
	if err != nil {
		t.Fatal(err)
	}
	r.objects[id] = o
	return id
}

// tree legt den Baum unter prefix an; git sortiert Ordner mit Schrägstrich.
func (r *paketRepo) tree(t *testing.T, files map[string]string, prefix string) string {
	t.Helper()
	children := map[string]bool{} // Name → Ordner
	for p := range files {
		if rest, ok := strings.CutPrefix(p, prefix); ok {
			name, _, dir := strings.Cut(rest, "/")
			children[name] = dir
		}
	}
	key := func(n string) string {
		if children[n] {
			return n + "/"
		}
		return n
	}
	names := make([]string, 0, len(children))
	for name := range children {
		names = append(names, name)
	}
	slices.SortFunc(names, func(a, b string) int { return strings.Compare(key(a), key(b)) })
	var data []byte
	for _, name := range names {
		mode, id := "100644", ""
		if children[name] {
			mode, id = "40000", r.tree(t, files, prefix+name+"/")
		} else {
			id = r.put(t, 'b', []byte(files[prefix+name]))
		}
		raw, err := hex.DecodeString(id)
		if err != nil {
			t.Fatal(err)
		}
		data = append(append(data, mode+" "+name+"\x00"...), raw...)
	}
	return r.put(t, 't', data)
}

func newPaketRepo(t *testing.T, algo string, files map[string]string) *paketRepo {
	t.Helper()
	r := &paketRepo{algo: algo, objects: map[string]object{}}
	r.root = r.tree(t, files, "")
	r.commit = r.put(t, 'c', []byte("tree "+r.root+
		"\nauthor Test <test@example.invalid> 1793620800 +0000"+
		"\ncommitter Test <test@example.invalid> 1793620800 +0000\n\nFixture\n"))
	return r
}

type treeEntry struct {
	mode, name, id string
}

func (r *paketRepo) entries(id string) []treeEntry {
	data := r.objects[id].data
	width := len(r.commit) / 2
	var out []treeEntry
	for len(data) > 0 {
		zero := bytes.IndexByte(data, 0)
		mode, name, _ := strings.Cut(string(data[:zero]), " ")
		out = append(out, treeEntry{mode, name, hex.EncodeToString(data[zero+1 : zero+1+width])})
		data = data[zero+1+width:]
	}
	return out
}

// bundle ist das Bündel zum Ordner path. gitOrder ist die Reihenfolge des
// script-runner (Commit, Vorfahren, dann Tiefensuche in Baumreihenfolge);
// sonst die des Kerns aus seinem Speicher (Objekte nach ID sortiert).
func (r *paketRepo) bundle(t *testing.T, path string, gitOrder bool) []byte {
	t.Helper()
	var order []string
	seen := map[string]bool{}
	add := func(id string) {
		if !seen[id] {
			seen[id] = true
			order = append(order, id)
		}
	}
	add(r.commit)
	id := r.root
	for _, seg := range strings.Split(path, "/") {
		add(id)
		i := slices.IndexFunc(r.entries(id), func(e treeEntry) bool { return e.name == seg })
		if i < 0 {
			t.Fatal("Ordner fehlt: " + path)
		}
		id = r.entries(id)[i].id
	}
	var walk func(string)
	walk = func(dir string) {
		add(dir)
		for _, e := range r.entries(dir) {
			if e.mode == "40000" {
				walk(e.id)
			} else {
				add(e.id)
			}
		}
	}
	walk(id)
	if !gitOrder {
		slices.Sort(order)
	}
	objects := make([]object, len(order))
	for i, id := range order {
		objects[i] = r.objects[id]
	}
	return encodePackage(packageHead{"gitobjects", 1, r.algo, r.commit, path, len(objects)}, objects)
}

func envelope(script, libs []byte) []byte {
	out := []byte(paketMagic)
	for _, part := range [][]byte{script, libs} {
		out = binary.BigEndian.AppendUint32(out, uint32(len(part))) //nolint:gosec // Testdaten
		out = append(out, part...)
	}
	return out
}

// splitEnvelope liest die beiden Rahmen und duldet keine Restbytes.
func splitEnvelope(t *testing.T, b []byte) [2][]byte {
	t.Helper()
	rest, ok := bytes.CutPrefix(b, []byte(paketMagic))
	if !ok {
		t.Fatal("Kennung fehlt")
	}
	var parts [2][]byte
	for i := range parts {
		n := binary.BigEndian.Uint32(rest)
		parts[i], rest = rest[4:4+n], rest[4+n:]
	}
	if len(rest) != 0 {
		t.Fatal("Restbytes")
	}
	return parts
}

// sha256 in der Speicherform des Kerns, sha1 in der Form, die der
// script-runner aus git baut (sha1 kommt nie aus dem Speicher).
var paketGoldens = []struct {
	algo     string
	gitOrder bool
}{{"sha256", false}, {"sha1", true}}

func paketGolden(t *testing.T, algo string, gitOrder bool) (*paketRepo, []byte, [2][]byte) {
	t.Helper()
	r := newPaketRepo(t, algo, paketFiles(t))
	parts := [2][]byte{r.bundle(t, paketScriptDir, gitOrder), r.bundle(t, paketLibsDir, gitOrder)}
	return r, envelope(parts[0], parts[1]), parts
}

func TestPaketGoldenErzeugen(t *testing.T) {
	if !*update {
		return
	}
	var sums strings.Builder
	for _, g := range paketGoldens {
		_, b, _ := paketGolden(t, g.algo, g.gitOrder)
		name := "huelle_" + g.algo + ".bin"
		if err := os.WriteFile(filepath.Join(paketDir, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(b)
		sums.WriteString(hex.EncodeToString(sum[:]) + " *" + name + "\n")
	}
	// Nach Namen sortiert wie die übrigen SHA256SUMS.
	lines := strings.SplitAfter(sums.String(), "\n")
	slices.SortFunc(lines, func(a, b string) int {
		_, x, _ := strings.Cut(a, "*")
		_, y, _ := strings.Cut(b, "*")
		return strings.Compare(x, y)
	})
	if err := os.WriteFile(filepath.Join(paketDir, "SHA256SUMS"), []byte(strings.Join(lines, "")), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPaketGolden(t *testing.T) {
	readme, err := os.ReadFile(filepath.Join(paketDir, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	sums, err := os.ReadFile(filepath.Join(paketDir, "SHA256SUMS"))
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range paketGoldens {
		t.Run(g.algo, func(t *testing.T) {
			r, want, parts := paketGolden(t, g.algo, g.gitOrder)
			name := "huelle_" + g.algo + ".bin"
			got, err := os.ReadFile(filepath.Join(paketDir, name))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("Golden weicht ab (%d statt %d Bytes)", len(got), len(want))
			}
			sum := sha256.Sum256(got)
			hexSum := hex.EncodeToString(sum[:])
			if !strings.Contains(string(sums), hexSum+" *"+name+"\n") {
				t.Fatal("SHA256SUMS weicht ab")
			}
			for _, s := range []string{r.commit, hexSum, strconv.Itoa(len(got)), strconv.Itoa(len(parts[0])), strconv.Itoa(len(parts[1]))} {
				if !strings.Contains(string(readme), s) {
					t.Errorf("README nennt %q nicht", s)
				}
			}
			split := splitEnvelope(t, got)
			for i, dir := range []string{paketScriptDir, paketLibsDir} {
				if err := decodePackage(split[i], g.algo, r.commit, dir); err != nil {
					t.Fatalf("Bündel %d: %v", i, err)
				}
			}
			// Der heutige Bündelprüfer lehnt die Hülle schon an der ersten Rahmenlänge ab.
			if decodePackage(got, g.algo, r.commit, paketScriptDir) == nil {
				t.Fatal("Hülle als Bündel angenommen")
			}
		})
	}
	for _, s := range []string{paketType, paketScriptDir, paketLibsDir, paketPinName} {
		if !strings.Contains(string(readme), s) {
			t.Errorf("README nennt %q nicht", s)
		}
	}
}
