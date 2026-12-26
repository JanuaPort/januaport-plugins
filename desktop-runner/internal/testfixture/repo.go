package testfixture

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
)

// Repo ist ein sha256-Commit über mehrere Ordner, für Lieferungen mit
// Bibliothekspaket. Gleiche Inhalte sind ein Objekt.
type Repo struct {
	objects map[string]obj
	root    string
	Commit  string
}

func (r *Repo) put(kind byte, data []byte) string {
	typ := map[byte]string{'b': "blob", 'c': "commit", 't': "tree"}[kind]
	h := sha256.Sum256(append(fmt.Appendf(nil, "%s %d\x00", typ, len(data)), data...))
	id := hex.EncodeToString(h[:])
	r.objects[id] = obj{kind, data}
	return id
}

// NewRepo baut den Commit aus vollen Pfaden.
func NewRepo(files map[string][]byte) *Repo {
	r := &Repo{objects: map[string]obj{}}
	var tree func(string) string
	tree = func(prefix string) string {
		names := map[string]bool{}
		for file := range files {
			if rest, ok := strings.CutPrefix(file, prefix); ok {
				name, _, _ := strings.Cut(rest, "/")
				names[name] = true
			}
		}
		sorted := make([]string, 0, len(names))
		for n := range names {
			sorted = append(sorted, n)
		}
		sort.Strings(sorted)
		var raw bytes.Buffer
		for _, name := range sorted {
			data, ok := files[prefix+name]
			mode, id := "40000", ""
			if ok {
				mode, id = "100644", r.put('b', data)
			} else {
				id = tree(prefix + name + "/")
			}
			raw.WriteString(mode + " " + name + "\x00")
			b, _ := hex.DecodeString(id)
			raw.Write(b)
		}
		return r.put('t', raw.Bytes())
	}
	r.root = tree("")
	r.Commit = r.put('c', []byte("tree "+r.root+"\n\ntest\n"))
	return r
}

func (r *Repo) entries(id string, visit func(name, child string)) {
	data := r.objects[id].data
	for len(data) > 0 {
		zero := bytes.IndexByte(data, 0)
		_, name, _ := strings.Cut(string(data[:zero]), " ")
		visit(name, hex.EncodeToString(data[zero+1:zero+33]))
		data = data[zero+33:]
	}
}

// Bundle ist das Bündel zum Ordner dir: Commit, Vorfahren und Unterbaum.
func (r *Repo) Bundle(dir string) []byte {
	keep := map[string]bool{r.Commit: true}
	cur := r.root
	for _, seg := range strings.Split(dir, "/") {
		keep[cur] = true
		next := ""
		r.entries(cur, func(name, child string) {
			if name == seg {
				next = child
			}
		})
		if next == "" {
			panic("testfixture: Ordner fehlt: " + dir)
		}
		cur = next
	}
	var walk func(string)
	walk = func(id string) {
		keep[id] = true
		if r.objects[id].kind == 't' {
			r.entries(id, func(_, child string) { walk(child) })
		}
	}
	walk(cur)
	ids := make([]string, 0, len(keep))
	for id := range keep {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	head, _ := json.Marshal(map[string]any{"format": "gitobjects", "version": 1, "algo": "sha256", "commit": r.Commit, "path": dir, "objects": len(ids)})
	out := frame(nil, head)
	for _, id := range ids {
		o := r.objects[id]
		out = frame(out, append([]byte{o.kind}, o.data...))
	}
	return out
}

func frame(out, b []byte) []byte {
	out = binary.BigEndian.AppendUint32(out, uint32(len(b))) //nolint:gosec // Testdaten
	return append(out, b...)
}

// Envelope setzt die Hülle aus den Bündeln zusammen; gültig sind genau zwei.
func Envelope(bundles ...[]byte) []byte {
	out := []byte("JNPTPKG2")
	for _, b := range bundles {
		out = frame(out, b)
	}
	return out
}
