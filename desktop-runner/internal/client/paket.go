package client

// Geteilte Bibliothekspakete (JanuaPort/januaport#2224). Die Lieferung eines
// Skript-Pins ist ohne Verweis ein Bündel, mit Verweis die Hülle JNPTPKG2:
// genau zwei Bündel (je uint32 big-endian Länge), erst der Skriptordner, dann
// der Paketordner, beide am selben Commit. openDelivery ist die eine Stelle,
// die eine Lieferung öffnet; PC-Apps gehen nie durch sie.

import (
	"bytes"
	"encoding/binary"
	"regexp"
	"strings"
)

const (
	envelopeMagic = "JNPTPKG2"
	envelopeType  = "application/vnd.jnpt.gitobjects-paket.v2"
	libsLockFile  = "requirements.lock"
	wheelsPrefix  = "wheels/"
)

// packageRef ist die einzige Form eines Verweises; Gruppe 1 ist der Paketordner.
var packageRef = regexp.MustCompile(`^(pakete/[a-z0-9][a-z0-9_-]{0,62}/[1-9][0-9]{0,5})/requirements\.lock$`)

// packageDir ist der Paketordner zu requirements; leer ohne Verweis.
func packageDir(requirements string) string {
	if g := packageRef.FindStringSubmatch(requirements); g != nil {
		return g[1]
	}
	return ""
}

func isEnvelope(b []byte) bool { return bytes.HasPrefix(b, []byte(envelopeMagic)) }

// splitEnvelope trennt streng: genau zwei nicht leere Bündel, keine Restbytes.
func splitEnvelope(b []byte) (script, libs []byte, err error) {
	rest := b[len(envelopeMagic):]
	var parts [2][]byte
	for i := range parts {
		if len(rest) < 4 {
			return nil, nil, ErrHash
		}
		n := uint64(binary.BigEndian.Uint32(rest))
		rest = rest[4:]
		if n == 0 || n > uint64(len(rest)) {
			return nil, nil, ErrHash
		}
		parts[i], rest = rest[:n], rest[n:]
	}
	if len(rest) != 0 {
		return nil, nil, ErrHash
	}
	return parts[0], parts[1], nil
}

func isLibsFile(name string) bool {
	return name == libsLockFile || strings.HasPrefix(name, wheelsPrefix)
}

// delivery ist eine vollständig geprüfte Lieferung.
type delivery struct {
	manifest PackageManifest
	// files ist der Skriptordner.
	files map[string][]byte
	// libs sind Lock und Wheels: aus dem Paketordner, ohne Verweis aus dem
	// Skriptordner.
	libs map[string][]byte
}

// openDelivery prüft die Lieferung zum Pin. Den Paketordner nennt allein das
// Manifest der ersten Hälfte, nie die Hülle; Verweis und Hülle gehören
// zusammen. Die Gesamtgrenze gilt vor dem Lesen, die entpackte Größe und die
// Dateizahl zählen über beide Hälften.
func openDelivery(raw []byte, p Pin) (delivery, error) {
	fail := func(err error) (delivery, error) { return delivery{}, err }
	if len(raw) > packageMaxBytes {
		return fail(ErrHash)
	}
	script, pkg := raw, []byte(nil)
	if isEnvelope(raw) {
		var err error
		if script, pkg, err = splitEnvelope(raw); err != nil {
			return fail(err)
		}
	}
	var budget packageBudget
	files, err := packageFiles(script, p, &budget)
	if err != nil {
		return fail(err)
	}
	m, err := readPackageManifest(files, p)
	if err != nil {
		return fail(err)
	}
	dir := packageDir(m.Requirements)
	if (dir != "") != (pkg != nil) {
		return fail(ErrManifest)
	}
	d := delivery{manifest: m, files: files, libs: map[string][]byte{}}
	if dir == "" {
		for name, data := range files {
			if isLibsFile(name) {
				d.libs[name] = data
			}
		}
		return d, nil
	}
	// Neben dem Verweis gibt es kein eigenes Lock und kein wheels.
	for name := range files {
		if isLibsFile(name) || name == strings.TrimSuffix(wheelsPrefix, "/") {
			return fail(ErrManifest)
		}
	}
	folder := p
	folder.Path = dir
	if d.libs, err = packageFiles(pkg, folder, &budget); err != nil {
		return fail(err)
	}
	// Im Paketordner liegen nur requirements.lock und wheels/*.whl.
	for name := range d.libs {
		wheel, ok := strings.CutPrefix(name, wheelsPrefix)
		if name != libsLockFile && (!ok || strings.Contains(wheel, "/") || !strings.HasSuffix(wheel, ".whl")) {
			return fail(ErrHash)
		}
	}
	if _, ok := d.libs[libsLockFile]; !ok {
		return fail(ErrHash)
	}
	return d, nil
}
