package gitobjects

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"testing"
)

// Ordnerlisten zählen je Besuch: Ein gleicher Unterordner ist ein Objekt, aber zwei Listen.
func TestPaketOrdnerlisten(t *testing.T) {
	const grenze = 4 << 20
	objects := map[string]object{}
	lege := func(kind byte, data []byte) string {
		id, err := objectID("sha256", object{kind, data})
		if err != nil {
			t.Fatal(err)
		}
		objects[id] = object{kind, data}
		return id
	}
	eintrag := func(mode, name, id string) string {
		raw, err := hex.DecodeString(id)
		if err != nil {
			t.Fatal(err)
		}
		return mode + " " + name + "\x00" + string(raw)
	}
	// baum ist eine Ordnerliste mit genau size Byte.
	baum := func(size int) string {
		blob := lege('b', []byte("x"))
		var b strings.Builder
		for i := 0; b.Len() < size; i++ {
			n := min(size-b.Len(), 64<<10)
			if rest := size - b.Len() - n; rest > 0 && rest < 100 {
				n -= 100
			}
			name := fmt.Sprintf("%06d", i)
			b.WriteString(eintrag("100644", name+strings.Repeat("n", n-40-len(name)), blob))
		}
		return lege('t', []byte(b.String()))
	}
	ordner := func(eintraege ...string) string { return lege('t', []byte(strings.Join(eintraege, ""))) }
	for _, tc := range []struct {
		name string
		path string
		root func() string
		ok   bool
	}{
		{"genau an der Grenze", "p", func() string { return ordner(eintrag("40000", "p", baum(grenze))) }, true},
		{"ein Byte darüber", "p", func() string { return ordner(eintrag("40000", "p", baum(grenze+1))) }, false},
		{"gleicher Unterordner zweimal", "p", func() string {
			halb := baum(2200 << 10)
			return ordner(eintrag("40000", "p", ordner(eintrag("40000", "a", halb), eintrag("40000", "b", halb))))
		}, false},
		{"Liste auf dem Weg darüber", "p", func() string {
			klein := baum(100)
			return ordner(eintrag("40000", "p", klein), eintrag("40000", "q"+strings.Repeat("n", grenze), klein))
		}, false},
		{"Listen auf dem Weg zählen einzeln", "p/q", func() string {
			klein := baum(100)
			breit := func(name string) string { return name + strings.Repeat("n", 3<<20) }
			mitte := ordner(eintrag("40000", "q", klein), eintrag("40000", breit("r"), klein))
			return ordner(eintrag("40000", "p", mitte), eintrag("40000", breit("s"), klein))
		}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clear(objects)
			commit := lege('c', []byte("tree "+tc.root()+"\n\nx\n"))
			ids := make([]string, 0, len(objects))
			for id := range objects {
				ids = append(ids, id)
			}
			sort.Strings(ids)
			head, err := json.Marshal(packageHead{"gitobjects", 1, "sha256", commit, tc.path, len(ids)})
			if err != nil {
				t.Fatal(err)
			}
			var paket bytes.Buffer
			frame := func(parts ...[]byte) {
				b := bytes.Join(parts, nil)
				_ = binary.Write(&paket, binary.BigEndian, uint32(len(b)))
				paket.Write(b)
			}
			frame(head)
			for _, id := range ids {
				frame([]byte{objects[id].kind}, objects[id].data)
			}
			err = decodePackage(paket.Bytes(), "sha256", commit, tc.path)
			if tc.ok && err != nil {
				t.Fatalf("Paket abgelehnt: %v", err)
			}
			if !tc.ok && (err == nil || err.Error() != "Ordnerlisten") {
				t.Fatalf("Ablehnung wegen Ordnerlisten erwartet, err = %v", err)
			}
		})
	}
}
