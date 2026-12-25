// Package huelle ist das zweiteilige Speicherbündel für Skripte mit
// Bibliothekspaket (JanuaPort/januaport#2224): die Kennung JNPTPKG2, dann
// genau zwei Bündel im Format gitobjects (je uint32 big-endian Länge), erst
// der Skriptordner, dann der Paketordner, beide am selben Commit. Danach steht
// nichts. Jedes Bündel prüft der unveränderte Bündelprüfer.
//
// Open ist die eine Stelle, die ein Speicherbündel öffnet: Sie leitet den
// Paketpfad aus dem Manifest des ersten Bündels ab, nie aus der Hülle selbst.
package huelle

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"strings"

	"github.com/januaport/januaport-plugins/script-runner/internal/gitobjects"
	"github.com/januaport/januaport-plugins/script-runner/internal/manifest"
)

const (
	Magic       = "JNPTPKG2"
	ContentType = "application/vnd.jnpt.gitobjects-paket.v2"
	// MaxBytes ist die Grenze der ganzen Hülle, wie die eines Bündels.
	MaxBytes = 128 << 20
	// maxManifestBytes entspricht der Grenze eines Pin-Ordners.
	maxManifestBytes = 4 << 20
)

// Is sagt, ob b eine Hülle ist. Ein Bündel beginnt mit der Länge seines Kopfs;
// die Kennung wäre als Länge weit über der Grenze.
func Is(b []byte) bool { return bytes.HasPrefix(b, []byte(Magic)) }

// Fits sagt, ob die Hülle aus beiden Bündeln in MaxBytes passt.
func Fits(script, pkg []byte) bool { return len(Magic)+8+len(script)+len(pkg) <= MaxBytes }

// Write setzt die Hülle zusammen. Für Speicher-Pins schreibt sie der Kern, für
// Geräte-Pins aus git der Vermittler (nach Fits).
func Write(script, pkg []byte) []byte {
	out := make([]byte, 0, len(Magic)+8+len(script)+len(pkg))
	out = append(out, Magic...)
	for _, part := range [][]byte{script, pkg} {
		out = binary.BigEndian.AppendUint32(out, uint32(len(part))) //nolint:gosec // Teile liegen unter MaxBytes
		out = append(out, part...)
	}
	return out
}

// Split trennt die Hülle streng: Gesamtgrenze zuerst, dann genau zwei nicht
// leere Bündel, keine Restbytes.
func Split(b []byte) (script, pkg []byte, err error) {
	if len(b) > MaxBytes || !Is(b) {
		return nil, nil, gitobjects.ErrHash
	}
	rest := b[len(Magic):]
	var parts [2][]byte
	for i := range parts {
		if len(rest) < 4 {
			return nil, nil, gitobjects.ErrHash
		}
		n := uint64(binary.BigEndian.Uint32(rest))
		rest = rest[4:]
		if n == 0 || n > uint64(len(rest)) {
			return nil, nil, gitobjects.ErrHash
		}
		parts[i], rest = rest[:n], rest[n:]
	}
	if len(rest) != 0 {
		return nil, nil, gitobjects.ErrHash
	}
	return parts[0], parts[1], nil
}

// Package ist ein geöffnetes, vollständig geprüftes Speicherbündel.
type Package struct {
	// Objects sind die Objekte beider Bündel; gleiche Objekte sind eines.
	Objects map[string]gitobjects.Object
	// Dir ist der Paketordner aus dem Manifest; leer ohne Verweis.
	Dir string
}

// Open prüft ein Speicherbündel zum Pin (name, commit, path). Mit Verweis im
// Manifest ist nur die Hülle mit genau diesem Paketordner gültig, ohne Verweis
// nur das nackte Bündel. Jede Abweichung ist gitobjects.ErrHash.
func Open(b []byte, name, commit, path string) (Package, error) {
	fail := func() (Package, error) { return Package{}, gitobjects.ErrHash }
	if len(b) > MaxBytes {
		return fail()
	}
	script, pkg := b, []byte(nil)
	if Is(b) {
		var err error
		if script, pkg, err = Split(b); err != nil {
			return fail()
		}
	}
	objects, err := gitobjects.Objects(script, commit, path)
	if err != nil {
		return fail()
	}
	dir := packageDir(objects, name, commit, path)
	if (dir != "") != (pkg != nil) {
		return fail()
	}
	if pkg != nil {
		libs, err := gitobjects.Objects(pkg, commit, dir)
		if err != nil {
			return fail()
		}
		for id, o := range libs {
			objects[id] = o
		}
	}
	return Package{Objects: objects, Dir: dir}, nil
}

// packageDir liest den Verweis aus dem Manifest des Skriptordners. Ohne
// gültiges Manifest gibt es keinen: Der Vermittler weist den Pin dann selbst ab.
func packageDir(objects map[string]gitobjects.Object, name, commit, path string) string {
	data, ok := blob(objects, commit, path+"/"+manifest.FileName)
	if !ok || len(data) > maxManifestBytes {
		return ""
	}
	m, err := manifest.Parse(data, name)
	if err != nil {
		return ""
	}
	ref, _ := m.Package()
	return ref.Dir
}

// blob sucht eine Datei im geprüften Graphen (Form und Hashes sind geprüft).
func blob(objects map[string]gitobjects.Object, commit, path string) ([]byte, bool) {
	first, _, _ := strings.Cut(string(objects[commit].Data), "\n")
	id := strings.TrimPrefix(first, "tree ")
	for _, seg := range strings.Split(path, "/") {
		data, found := objects[id].Data, ""
		for len(data) > 0 && found == "" {
			zero := bytes.IndexByte(data, 0)
			if zero < 0 || len(data) < zero+33 {
				return nil, false
			}
			if _, entry, _ := strings.Cut(string(data[:zero]), " "); entry == seg {
				found = hex.EncodeToString(data[zero+1 : zero+33])
			}
			data = data[zero+33:]
		}
		if found == "" {
			return nil, false
		}
		id = found
	}
	o, ok := objects[id]
	if !ok || o.Type != "blob" {
		return nil, false
	}
	return o.Data, true
}
