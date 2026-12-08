package main

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"go/build"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"unicode/utf16"
)

// #1654: Beide Exe tragen das JanuaPort-Symbol als Windows-Ressource. Es kommt als vorgebaute .syso in das jeweilige
// Hauptpaket; der Release-Bau (`go build` je Paket) braucht dafür keine Änderung. Die Dateien tragen Betriebssystem und
// Architektur im Namen, deshalb landen sie nur im Windows/amd64-Bau (go/build wertet das wie der Go-Befehl aus).

const sysoName = "rsrc_windows_amd64.syso"

// Beide Hauptpakete: der Läufer (Wurzel) und das Bedienfeld.
var iconPakete = []string{".", filepath.Join("cmd", "bedienfeld")}

var iconGroessen = []int{16, 24, 32, 48, 64, 128, 256}

func TestIconRessourceLiegtInBeidenHauptpaketen(t *testing.T) {
	for _, dir := range iconPakete {
		if _, err := os.Stat(filepath.Join(dir, sysoName)); err != nil {
			t.Errorf("%s: %v", dir, err)
		}
	}
}

// Nur Windows/amd64 bindet die Ressource ein; jeder andere Bau (Linux-Server, macOS, Windows/arm64) bleibt unverändert.
func TestIconRessourceNurImWindowsBau(t *testing.T) {
	for _, dir := range iconPakete {
		for _, c := range []struct {
			goos, goarch string
			want         []string
		}{
			{"windows", "amd64", []string{sysoName}},
			{"linux", "amd64", nil},
			{"linux", "arm64", nil},
			{"darwin", "arm64", nil},
			{"windows", "arm64", nil},
			{"windows", "386", nil},
		} {
			ctx := build.Default
			ctx.GOOS, ctx.GOARCH, ctx.CgoEnabled = c.goos, c.goarch, false
			p, err := ctx.ImportDir(dir, 0)
			if err != nil {
				// Ein Paket ohne Dateien für dieses System (Bedienfeld unter Linux) ist kein Fehler dieser Prüfung.
				if _, ok := err.(*build.NoGoError); !ok {
					t.Fatalf("%s %s/%s: %v", dir, c.goos, c.goarch, err)
				}
			}
			if !equalStrings(p.SysoFiles, c.want) {
				t.Errorf("%s %s/%s: SysoFiles %v, erwartet %v", dir, c.goos, c.goarch, p.SysoFiles, c.want)
			}
		}
	}
}

// Dieselben Bytes in beiden Paketen: ein Symbol, eine Quelle (tools/icon).
func TestIconRessourcenSindBytegleich(t *testing.T) {
	var first []byte
	for _, dir := range iconPakete {
		b, err := os.ReadFile(filepath.Join(dir, sysoName))
		if err != nil {
			t.Fatal(err)
		}
		if first == nil {
			first = b
		} else if !bytes.Equal(first, b) {
			t.Error("die beiden .syso-Dateien weichen ab")
		}
	}
}

func TestIconRessourceHatAlleGroessen(t *testing.T) {
	for _, dir := range iconPakete {
		res := leseRessourcen(t, filepath.Join(dir, sysoName))
		groups := res[14] // RT_GROUP_ICON
		icons := res[3]   // RT_ICON
		if len(groups) != 1 {
			t.Fatalf("%s: %d Symbolgruppen, erwartet genau eine", dir, len(groups))
		}
		var dirData []byte
		for _, d := range groups {
			dirData = d
		}
		if len(dirData) < 6 || binary.LittleEndian.Uint16(dirData[2:]) != 1 {
			t.Fatalf("%s: keine Symbolgruppe", dir)
		}
		n := int(binary.LittleEndian.Uint16(dirData[4:]))
		var sizes []int
		for i := 0; i < n; i++ {
			e := dirData[6+14*i:]
			w, h := int(e[0]), int(e[1])
			if w == 0 {
				w, h = 256, 256 // 0 steht im Eintrag für 256
			}
			if w != h {
				t.Errorf("%s: Symbol %dx%d nicht quadratisch", dir, w, h)
			}
			sizes = append(sizes, w)
			id := int(binary.LittleEndian.Uint16(e[12:]))
			data, ok := icons[id]
			if !ok || len(data) == 0 {
				t.Errorf("%s: Bild %d der Gruppe fehlt in RT_ICON", dir, id)
			}
		}
		sort.Ints(sizes)
		if !equalInts(sizes, iconGroessen) {
			t.Errorf("%s: Größen %v, erwartet %v", dir, sizes, iconGroessen)
		}
		if len(icons) != len(iconGroessen) {
			t.Errorf("%s: %d RT_ICON-Bilder, erwartet %d", dir, len(icons), len(iconGroessen))
		}
	}
}

// Keine zweite Ressource: weder Manifest noch Versionsinfo (Invariante 30: kein Manifest; die Version kommt aus -X).
func TestIconRessourceEnthaeltNurSymbole(t *testing.T) {
	for _, dir := range iconPakete {
		for typ := range leseRessourcen(t, filepath.Join(dir, sysoName)) {
			if typ != 3 && typ != 14 {
				t.Errorf("%s: unerwarteter Ressourcentyp %d", dir, typ)
			}
		}
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// leseRessourcen liest den Ressourcenbaum der .syso (COFF-Objekt, Abschnitt .rsrc, AMD64) und liefert je Typ die Daten
// nach Namen- oder Nummernschlüssel. Die Datenadressen sind im Objekt Abschnittsoffsets (die Verschiebung kommt beim Linken).
func leseRessourcen(t *testing.T, path string) map[uint32]map[int][]byte {
	t.Helper()
	f, err := pe.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if f.Machine != pe.IMAGE_FILE_MACHINE_AMD64 {
		t.Fatalf("%s: Maschine %#x, erwartet AMD64", path, f.Machine)
	}
	var data []byte
	for _, s := range f.Sections {
		if s.Name == ".rsrc" {
			if data != nil {
				t.Fatal("zwei .rsrc-Abschnitte")
			}
			if data, err = s.Data(); err != nil {
				t.Fatal(err)
			}
		}
	}
	if data == nil {
		t.Fatalf("%s: kein .rsrc-Abschnitt", path)
	}
	u16 := func(o int) int { return int(binary.LittleEndian.Uint16(data[o:])) }
	u32 := func(o int) uint32 { return binary.LittleEndian.Uint32(data[o:]) }
	type entry struct {
		name   uint32
		offset uint32
	}
	entries := func(dir int) []entry {
		n := u16(dir+12) + u16(dir+14)
		var out []entry
		for i := 0; i < n; i++ {
			out = append(out, entry{u32(dir + 16 + 8*i), u32(dir + 20 + 8*i)})
		}
		return out
	}
	// Name oder Nummer zu einem Schlüssel: Namen werden zu einer Nummer ab 1<<20 (nur Unterscheidung nötig).
	names := map[string]int{}
	key := func(e entry) int {
		if e.name&0x80000000 == 0 {
			return int(e.name)
		}
		o := int(e.name & 0x7fffffff)
		n := u16(o)
		w := make([]uint16, n)
		for i := range w {
			w[i] = uint16(u16(o + 2 + 2*i))
		}
		s := string(utf16.Decode(w))
		if _, ok := names[s]; !ok {
			names[s] = 1<<20 + len(names)
		}
		return names[s]
	}
	out := map[uint32]map[int][]byte{}
	for _, typ := range entries(0) {
		if typ.name&0x80000000 != 0 || typ.offset&0x80000000 == 0 {
			t.Fatal("Ressourcenbaum: Typ nicht als Nummer mit Unterverzeichnis")
		}
		out[typ.name] = map[int][]byte{}
		for _, id := range entries(int(typ.offset & 0x7fffffff)) {
			if id.offset&0x80000000 == 0 {
				t.Fatal("Ressourcenbaum: Sprachebene fehlt")
			}
			langs := entries(int(id.offset & 0x7fffffff))
			if len(langs) != 1 || langs[0].offset&0x80000000 != 0 {
				t.Fatal("Ressourcenbaum: genau eine Sprache je Ressource erwartet")
			}
			de := int(langs[0].offset)
			start, size := int(u32(de)), int(u32(de+4))
			if start < 0 || size < 0 || start+size > len(data) {
				t.Fatal("Ressourcenbaum: Daten außerhalb des Abschnitts")
			}
			out[typ.name][key(id)] = data[start : start+size]
		}
	}
	return out
}
